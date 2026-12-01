// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// valueSetUnionSpellings writes union, a union of value sets, beside set
// flat, beside an allOf of the set, on an entry before and after it, and with
// it on one entry beside a string.
func valueSetUnionSpellings(union, set string) map[string]string {
	return map[string]string{
		"Flat":      "{" + union + ", " + set + "}",
		"Beside":    "{allOf: [{" + set + "}], " + union + "}",
		"Entry":     "{allOf: [{" + union + "}, {" + set + "}]}",
		"EntryRev":  "{allOf: [{" + set + "}, {" + union + "}]}",
		"EntryBoth": "{allOf: [{type: string}, {" + set + ", " + union + "}]}",
	}
}

// enumStrings returns the string members of the Enum td is, failing where td
// is no Enum.
func enumStrings(t *testing.T, td ir.TypeDef, label string) []string {
	t.Helper()
	enum, ok := td.(*ir.Enum)
	require.True(t, ok, "%s: got %T", label, td)
	out := make([]string, 0, len(enum.Members))
	for _, member := range enum.Members {
		out = append(out, member.Value.String)
	}
	return out
}

// TestValueSetUnion_IsOneSetConjunctInEverySpelling holds a union whose
// branches are value sets beside a value set, flat, beside an allOf and on an
// entry in either order, to one set conjunct, its branches' members, a oneOf's
// those one branch alone holds: every member of the set within the union,
// the union says nothing and is neither kept nor reported, but where a branch
// writes a note or an extension, which keeps it; some, the Enum of
// those, the union kept with its branches sharing none named dead at it; none,
// the closed empty Enum (docs/compilers/openapi.md#allof-refinement).
func TestValueSetUnion_IsOneSetConjunctInEverySpelling(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		union, set string
		want       []string
		kept, dead bool
	}{
		"Some":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, x]", []string{"b"}, true, false},
		"Every":      {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, a]", []string{"b", "a"}, false, false},
		"None":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [x, y]", []string{}, true, true},
		"OneDead":    {"oneOf: [{enum: [a]}, {const: b}, {enum: [c]}]", "enum: [a, z]", []string{"a"}, true, true},
		"OneTwice":   {"oneOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, c]", []string{"c"}, true, false},
		"NestedSays": {"anyOf: [{enum: [s1, s2]}, {anyOf: [{enum: [p]}, {const: s1}]}]", "enum: [s1, p]", []string{"s1", "p"}, false, false},
		"EveryNoted": {"anyOf: [{enum: [a, b], description: d}, {enum: [b, c]}]", "enum: [b, a]", []string{"b", "a"}, true, false},
		"NestedExtended": {"anyOf: [{enum: [s1, s2]}, {anyOf: [{enum: [p], x-n: 1}, {const: s1}]}]", "enum: [s1, p]",
			[]string{"s1", "p"}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := valueSetUnionSpellings(tc.union, tc.set)
			var written strings.Builder
			for spelling, schema := range spellings {
				written.WriteString("    " + spelling + ": " + schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			keyword, _, _ := strings.Cut(tc.union, ":")
			for spelling := range spellings {
				td := typeByName(doc, spelling)
				assert.Equal(t, tc.want, enumStrings(t, td, spelling), spelling)
				_, kept := td.Common().Unmodeled["openapi:"+keyword]
				if strings.HasPrefix(spelling, "Entry") {
					_, kept = keptUnder(td.Common().Unmodeled, keyword)
				}
				assert.Equal(t, tc.kept, kept, "%s: the union is kept where it says something", spelling)
				warned := warningsUnder(diags, spelling)
				if !tc.dead {
					assert.Empty(t, warned, spelling)
					continue
				}
				require.Len(t, warned, 1, spelling)
				assert.Equal(t, diag.UnsatisfiableSchema, warned[0].Code, spelling)
				assert.True(t, strings.HasSuffix(string(warned[0].Provenance.Pointer), "/"+keyword), "%s: at the union, %s", spelling, warned[0].Provenance.Pointer)
			}
		})
	}
}

// TestValueSetUnion_AMeetOfSeveralKindsKeepsTheSet holds that a union of
// value sets sharing members of several kinds with the enum beside it lowers
// to the Union of the literals of those, keeping the enum, as the Enum of a
// meet of one kind keeps it, so the member left out stays in the IR.
func TestValueSetUnion_AMeetOfSeveralKindsKeepsTheSet(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Mixed: {enum: [a, 1, true], anyOf: [{enum: [a, 1]}, {enum: [x]}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "Mixed").(*ir.Union)
	require.True(t, ok, "got %T", typeByName(doc, "Mixed"))
	values := make([]string, 0, len(union.Variants))
	for _, variant := range union.Variants {
		literal, isLiteral := doc.Types[variant.Type.Target].(*ir.Literal)
		require.True(t, isLiteral, "%s", variant.Type.Target)
		values = append(values, literal.Value.String+string(literal.Value.Number))
	}
	assert.Equal(t, []string{"a", "1"}, values)
	assert.Equal(t, ir.ReasonDegradedLowering, union.Unmodeled["openapi:enum"].Reason)
	assert.Equal(t, ir.ReasonDegradedLowering, union.Unmodeled["openapi:anyOf"].Reason)
}

// keptUnder reports whether unmodeled keeps keyword under its own key or
// within an entry kept whole.
func keptUnder(unmodeled ir.Unmodeled, keyword string) (string, bool) {
	for key, entry := range unmodeled {
		if key == "openapi:"+keyword || strings.Contains(string(entry.Value), `"`+keyword+`"`) {
			return key, true
		}
	}
	return "", false
}

// TestValueSetUnion_PastItsBoundsIsWeighedByKind holds a union of value sets
// read past what the admission reads, its members or its schemas, to the
// reading of its branches' kinds: no set conjunct, so the body's set stands
// as written beside the union kept, and a const beside a union of sets
// sharing none of its value to the closed empty Enum keeping the const.
func TestValueSetUnion_PastItsBoundsIsWeighedByKind(t *testing.T) {
	t.Parallel()
	many := make([]string, 0, 4200)
	for i := range 4200 {
		many = append(many, "m"+strconv.Itoa(i))
	}
	branches := make([]string, 0, 300)
	for i := range 300 {
		branches = append(branches, "{const: b"+strconv.Itoa(i)+"}")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Members: {enum: [m1, x], anyOf: [{enum: ["+strings.Join(many, ", ")+"]}, {const: y}]}\n"+
		"    Schemas: {enum: [b1, x], anyOf: ["+strings.Join(branches, ", ")+"]}\n"+
		"    Const: {const: x, anyOf: [{enum: [a]}, {const: b}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Members", "Schemas"} {
		members := enumStrings(t, typeByName(doc, name), name)
		assert.Len(t, members, 2, "%s: the set stands as written past the bounds", name)
		assert.Contains(t, typeByName(doc, name).Common().Unmodeled, "openapi:anyOf", name)
	}
	assert.Empty(t, enumStrings(t, typeByName(doc, "Const"), "Const"), "no member of the union is the const's")
	assert.Contains(t, typeByName(doc, "Const").Common().Unmodeled, "openapi:const")
}
