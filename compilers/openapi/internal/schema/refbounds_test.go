// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// refBoundSchemas are the targets the tests below reach by a $ref, each
// writing a length of 3 its own way, and the positions naming them beside a
// value set: through an alias, a $ref with the bound beside it, an allOf
// entry, and, beside a union of value sets, the bounded string.
var refBoundSchemas = []string{
	"T: {type: string, maxLength: 3}",
	"Alias: {$ref: '#/components/schemas/T'}",
	"U: {type: string}",
	"Chain: {$ref: '#/components/schemas/U', maxLength: 3}",
	"Entries: {allOf: [{type: string}, {maxLength: 3}]}",
	"ByAlias: {$ref: '#/components/schemas/Alias', enum: [a, abcd]}",
	"ByChain: {allOf: [{$ref: '#/components/schemas/Chain'}, {enum: [a, abcd]}]}",
	"ByEntries: {$ref: '#/components/schemas/Entries', minLength: 2, enum: [a, ab, abcd]}",
	"Filtered: {$ref: '#/components/schemas/T', oneOf: [{const: a}, {const: abcd}]}",
}

// TestRefBounds_AValueSetHoldsTheBoundsItsRefsReach pins that a value set
// beside a $ref holds the bounds the $ref reaches, along an alias, a $ref
// with the bound beside it and an allOf's entries, intersected with its own, in
// either order of the components: the Enum's Constraints hold them, each $ref
// kept verbatim, and a union of value sets beside the $ref leaves out the
// member they refuse, reported where it is written.
func TestRefBounds_AValueSetHoldsTheBoundsItsRefsReach(t *testing.T) {
	t.Parallel()
	for _, schemas := range [][]string{refBoundSchemas, reversedEntries(refBoundSchemas)} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    "+strings.Join(schemas, "\n    ")+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		enums := map[string]*ir.Enum{}
		for _, name := range []string{"ByAlias", "ByChain", "ByEntries", "Filtered"} {
			enum, ok := typeByName(doc, name).(*ir.Enum)
			require.True(t, ok, name)
			require.NotNil(t, enum.Constraints, name)
			assert.Equal(t, int64(3), *enum.Constraints.MaxLength, name)
			assert.Contains(t, enum.Unmodeled, "openapi:$ref", name)
			enums[name] = enum
		}
		assert.Equal(t, new(int64(2)), enums["ByEntries"].Constraints.MinLength, "the set's own bound intersects the target's")
		assert.Len(t, enums["Filtered"].Members, 1, "the member the target's length refuses is left out")
		refused := withCode(diags, diag.UnsatisfiableSchema)
		require.Len(t, refused, 1)
		assert.Equal(t, "/components/schemas/Filtered/oneOf/1/const", string(refused[0].Provenance.Pointer))
	}
}

// TestRefBounds_ATextBoundReachesTheEnumWhereOneConjunctWritesIt pins a length
// beside an instant, which the Enum keeps verbatim: reached from a $ref's
// target alone, it is kept where it is written, with one info at the
// position; beside the set's own, the Enum keeps that one; and where two
// targets write it, neither, as two allOf entries writing it are each kept
// whole. Each $ref stays kept verbatim, in either order of the components.
func TestRefBounds_ATextBoundReachesTheEnumWhereOneConjunctWritesIt(t *testing.T) {
	t.Parallel()
	const instant = "enum: ['2020-01-01T00:00:00Z']"
	schemas := []string{
		"Instant: {type: string, format: date-time, maxLength: 30}",
		"Shorter: {type: string, format: date-time, maxLength: 25}",
		"Alone: {$ref: '#/components/schemas/Instant', " + instant + "}",
		"Own: {$ref: '#/components/schemas/Instant', maxLength: 25, " + instant + "}",
		"Two: {allOf: [{$ref: '#/components/schemas/Instant'}, {$ref: '#/components/schemas/Shorter'}, {" + instant + "}]}",
	}
	for _, order := range [][]string{schemas, reversedEntries(schemas)} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    "+strings.Join(order, "\n    ")+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		kept := func(name string) map[string]string {
			out := map[string]string{}
			for key, entry := range typeByName(doc, name).Common().Unmodeled {
				out[key] = string(entry.Value) + " " + string(entry.Provenance.Pointer)
			}
			return out
		}
		assert.Equal(t, "30 /components/schemas/Instant/maxLength", kept("Alone")["openapi:maxLength"])
		assert.Equal(t, "25 /components/schemas/Own/maxLength", kept("Own")["openapi:maxLength"])
		assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, slices.Sorted(maps.Keys(kept("Two"))))
		unhomed := withCode(diags, diag.UnhomedConstruct)
		at := make([]string, 0, len(unhomed))
		for _, diagnostic := range unhomed {
			at = append(at, string(diagnostic.Provenance.Pointer))
		}
		slices.Sort(at)
		assert.Equal(t, []string{"/components/schemas/Alone", "/components/schemas/Instant/maxLength",
			"/components/schemas/Own/maxLength", "/components/schemas/Shorter/maxLength"}, at)
	}
}

// TestRefBounds_AWalkPastItsBoundIsReported pins that the walk of the schemas
// a value set's $refs reach stops past maxAdmissionReads, 256, with one info
// at the position saying so, where a walk within it draws none: the $ref
// reaches an allOf of 257 $refs, or of 255. A deep chain is valid, so the
// cut draws no error.
func TestRefBounds_AWalkPastItsBoundIsReported(t *testing.T) {
	t.Parallel()
	for _, wide := range []int{255, 257} {
		schemas := []string{"Set: {$ref: '#/components/schemas/Wide', enum: [a, abcd]}"}
		entries := make([]string, 0, wide)
		for i := range wide {
			schemas = append(schemas, "W"+strconv.Itoa(i)+": {type: string, maxLength: 3}")
			entries = append(entries, "{$ref: '#/components/schemas/W"+strconv.Itoa(i)+"'}")
		}
		schemas = append(schemas, "Wide: {allOf: ["+strings.Join(entries, ", ")+"]}")
		_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    "+strings.Join(schemas, "\n    ")+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		cut := slices.DeleteFunc(withCode(diags, diag.DegradedConstruct), func(diagnostic ir.Diagnostic) bool {
			return !strings.Contains(diagnostic.Message, "this schema's $refs reach passed the 256 schemas")
		})
		if wide < 256 {
			assert.Empty(t, cut, "a walk of %d schemas", wide+1)
			continue
		}
		require.Len(t, cut, 1, "a walk past its bound")
		assert.Equal(t, "/components/schemas/Set", string(cut[0].Provenance.Pointer))
		assert.Equal(t, ir.SeverityInfo, cut[0].Severity)
	}
}

// TestRefBounds_DisagreeingPatternsAreOmittedInEitherOrder pins that
// Constraints on an Enum narrowing multiple $refs omit disagreeing patterns
// while keeping agreeing bounds regardless of allOf order, while preserving a
// position's own inline pattern beside a disagreeing $ref pattern across enums
// and filtered value-set unions.
func TestRefBounds_DisagreeingPatternsAreOmittedInEitherOrder(t *testing.T) {
	t.Parallel()
	const targets = "    RefA: {type: string, minLength: 2, pattern: '^a'}\n" +
		"    RefB: {type: string, maxLength: 5, pattern: '^b'}\n"
	for name, entryOrder := range map[string]string{
		"RefA then RefB": "[{$ref: '#/components/schemas/RefA'}, {$ref: '#/components/schemas/RefB'}]",
		"RefB then RefA": "[{$ref: '#/components/schemas/RefB'}, {$ref: '#/components/schemas/RefA'}]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+
				"    Both: {allOf: "+entryOrder+", enum: [ab, a1, bc]}\n"+
				"    OwnDisagree: {$ref: '#/components/schemas/RefA', pattern: '^b', enum: [ab, a1, bc]}\n"+
				"    OwnAgree: {$ref: '#/components/schemas/RefA', pattern: '^a', enum: [ab, a1]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			both, ok := typeByName(doc, "Both").(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(5))}, both.Constraints)

			ownDisagree, ok := typeByName(doc, "OwnDisagree").(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), Pattern: "^b"}, ownDisagree.Constraints)

			ownAgree, ok := typeByName(doc, "OwnAgree").(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), Pattern: "^a"}, ownAgree.Constraints)
		})
	}
}

// TestRefBounds_InlinePatternPreservedBesideDisagreeingRef pins that an inline
// pattern beside a disagreeing $ref pattern stays on Constraints in either
// allOf order, letting pass/enum-member-outside-bounds and compiler
// unsatisfiable-schema checks see it, and also stays on filtered value-set
// oneOf enums while multi-$ref positions without an inline pattern remain
// order-invariant with Pattern empty.
func TestRefBounds_InlinePatternPreservedBesideDisagreeingRef(t *testing.T) {
	t.Parallel()
	const targets = "    PatA: {type: string, pattern: '^a'}\n" +
		"    PatC: {type: string, pattern: '^c'}\n"
	for name, orders := range map[string][3]string{
		"ref first": {
			"[{$ref: '#/components/schemas/PatA'}, {enum: [ab, bc], pattern: '^b'}]",
			"[{$ref: '#/components/schemas/PatA'}, {enum: [ab, cd], pattern: '^b'}]",
			"[{$ref: '#/components/schemas/PatA'}, {$ref: '#/components/schemas/PatC'}]",
		},
		"inline first": {
			"[{enum: [ab, bc], pattern: '^b'}, {$ref: '#/components/schemas/PatA'}]",
			"[{enum: [ab, cd], pattern: '^b'}, {$ref: '#/components/schemas/PatA'}]",
			"[{$ref: '#/components/schemas/PatC'}, {$ref: '#/components/schemas/PatA'}]",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+
				"    PartialOutside: {allOf: "+orders[0]+"}\n"+
				"    AllOutside: {allOf: "+orders[1]+"}\n"+
				"    MultiRefOnly: {allOf: "+orders[2]+", enum: [ab, cd]}\n"+
				"    FilteredDisagree: {$ref: '#/components/schemas/PatA', pattern: '^b', oneOf: [{const: ab}, {const: ba}]}\n"+
				"    FilteredOverlap: {$ref: '#/components/schemas/PatA', pattern: 'b$', oneOf: [{const: ab}, {const: ac}, {const: cb}]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			partial, ok := typeByName(doc, "PartialOutside").(*ir.Enum)
			require.True(t, ok)
			require.NotNil(t, partial.Constraints)
			assert.Equal(t, "^b", partial.Constraints.Pattern)

			allOutside, ok := typeByName(doc, "AllOutside").(*ir.Enum)
			require.True(t, ok)
			require.NotNil(t, allOutside.Constraints)
			assert.Equal(t, "^b", allOutside.Constraints.Pattern)
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/AllOutside"))

			passDiags := validated(t, doc)
			assert.True(t, openapitest.HasDiagCodeAt(passDiags, "pass/enum-member-outside-bounds", "/components/schemas/PartialOutside"),
				"inline pattern preserved on Constraints must trigger pass/enum-member-outside-bounds")

			multiRef, ok := typeByName(doc, "MultiRefOnly").(*ir.Enum)
			require.True(t, ok)
			if multiRef.Constraints != nil {
				assert.Empty(t, multiRef.Constraints.Pattern)
			}

			filteredDisagree, ok := typeByName(doc, "FilteredDisagree").(*ir.Enum)
			require.True(t, ok)
			require.NotNil(t, filteredDisagree.Constraints)
			assert.Equal(t, "^b", filteredDisagree.Constraints.Pattern)
			assert.Empty(t, filteredDisagree.Members)

			filteredOverlap, ok := typeByName(doc, "FilteredOverlap").(*ir.Enum)
			require.True(t, ok)
			require.NotNil(t, filteredOverlap.Constraints)
			assert.Equal(t, "b$", filteredOverlap.Constraints.Pattern)
			require.Len(t, filteredOverlap.Members, 1)
			assert.Equal(t, "ab", filteredOverlap.Members[0].Value.String)
		})
	}
}
