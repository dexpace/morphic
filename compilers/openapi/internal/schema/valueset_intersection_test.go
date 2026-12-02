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

// valueSetUnionSpellings writes union, a union of value sets, beside set in
// every placement openapitest.Spellings gives, and with it on one entry beside
// a string.
func valueSetUnionSpellings(union, set string) map[string]string {
	spellings := openapitest.Spellings(set, union)
	spellings["EntryBoth"] = "{allOf: [{type: string}, {" + set + ", " + union + "}]}"
	return spellings
}

// enumStrings returns the string members of the Enum typeDef is, failing where
// typeDef is no Enum.
func enumStrings(t *testing.T, typeDef ir.TypeDef, label string) []string {
	t.Helper()
	enum, ok := typeDef.(*ir.Enum)
	require.True(t, ok, "%s: got %T", label, typeDef)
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
// those, the union kept only where a branch shares none, named dead at it;
// none, the closed empty Enum (docs/compilers/openapi.md#allof-refinement).
func TestValueSetUnion_IsOneSetConjunctInEverySpelling(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		union, set string
		want       []string
		kept, dead bool
	}{
		"Some":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, x]", []string{"b"}, false, false},
		"Every":      {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, a]", []string{"b", "a"}, false, false},
		"None":       {"anyOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [x, y]", []string{}, true, true},
		"OneDead":    {"oneOf: [{enum: [a]}, {const: b}, {enum: [c]}]", "enum: [a, z]", []string{"a"}, true, true},
		"OneTwice":   {"oneOf: [{enum: [a, b]}, {enum: [b, c]}]", "enum: [b, c]", []string{"c"}, false, false},
		"NestedSays": {"anyOf: [{enum: [s1, s2]}, {anyOf: [{enum: [p]}, {const: s1}]}]", "enum: [s1, p]", []string{"s1", "p"}, false, false},
		"EveryNoted": {"anyOf: [{enum: [a, b], description: d}, {enum: [b, c]}]", "enum: [b, a]", []string{"b", "a"}, true, false},
		"NestedExtended": {"anyOf: [{enum: [s1, s2]}, {anyOf: [{enum: [p], x-n: 1}, {const: s1}]}]", "enum: [s1, p]",
			[]string{"s1", "p"}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := valueSetUnionSpellings(testCase.union, testCase.set)
			var written strings.Builder
			for spelling, schema := range spellings {
				written.WriteString("    " + spelling + ": " + schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			keyword, _, _ := strings.Cut(testCase.union, ":")
			for spelling := range spellings {
				typeDef := typeByName(doc, spelling)
				assert.Equal(t, testCase.want, enumStrings(t, typeDef, spelling), spelling)
				_, kept := typeDef.Common().Unmodeled["openapi:"+keyword]
				if strings.HasPrefix(spelling, "Entry") || openapitest.PartsOnEntry(spelling) {
					kept = keptUnder(typeDef.Common().Unmodeled, keyword)
				}
				assert.Equal(t, testCase.kept, kept, "%s: the union is kept where it says something", spelling)
				warned := warningsUnder(diags, spelling)
				if !testCase.dead {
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

// TestValueSetUnion_AnIntersectionOfSeveralKindsKeepsTheSet holds that a union
// of value sets sharing members of several kinds with the enum beside it lowers
// to the Union of the literals of those, keeping the enum, as the Enum of a
// intersection of one kind keeps it, so the member left out stays in the IR.
func TestValueSetUnion_AnIntersectionOfSeveralKindsKeepsTheSet(t *testing.T) {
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
func keptUnder(unmodeled ir.Unmodeled, keyword string) bool {
	for key, entry := range unmodeled {
		if key == "openapi:"+keyword || strings.Contains(string(entry.Value), `"`+keyword+`"`) {
			return true
		}
	}
	return false
}

// TestValueSetUnion_PastItsBoundsIsWeighedByKind holds a union of value sets
// read past what the admission reads, its members or its schemas, to the
// reading of its branches' kinds: no set conjunct, so the body's set is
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
		assert.Len(t, members, 2, "%s: the set is as written past the bounds", name)
		assert.Contains(t, typeByName(doc, name).Common().Unmodeled, "openapi:anyOf", name)
	}
	assert.Empty(t, enumStrings(t, typeByName(doc, "Const"), "Const"), "no member of the union is the const's")
	assert.Contains(t, typeByName(doc, "Const").Common().Unmodeled, "openapi:const")
}

// TestValueSetUnion_BesideAUnionPassedOverIsReadAgainstTheSet holds a union
// of value sets, or one some branch of which is no value set, chosen over a
// second union, to the reading it takes alone beside the value set the rest
// states, which that second union narrows: in every spelling and in either
// order, the Enum of the members they share, none where no instance satisfies
// them, warned once, as its twin written without the union passed over
// lowers, a typed union too where that one leaves the set no member. A union
// every member satisfies is kept, as the one passed over is beside it.
func TestValueSetUnion_BesideAUnionPassedOverIsReadAgainstTheSet(t *testing.T) {
	t.Parallel()
	const anyOfB, oneOfAC = "anyOf: [{enum: [b]}, {enum: [c, a]}]", "oneOf: [{const: a}, {const: c}]"
	for name, testCase := range map[string]struct {
		parts  []string
		want   []string
		warned int
	}{
		"TwoEntryTwin":      {[]string{"const: b", oneOfAC}, []string{}, 1},
		"ConstTyped":        {[]string{"const: b", "type: string", anyOfB, oneOfAC}, []string{}, 1},
		"EnumTyped":         {[]string{"enum: [b]", "type: string", anyOfB, oneOfAC}, []string{}, 1},
		"ConstUntyped":      {[]string{"const: b", anyOfB, oneOfAC}, []string{}, 1},
		"TypedBranch":       {[]string{"const: b", "type: string", anyOfB, "oneOf: [{const: a, minLength: 1}, {const: c}]"}, []string{}, 1},
		"NarrowedToOne":     {[]string{"enum: [a, b, c]", "anyOf: [{enum: [a]}, {enum: [c]}]", "oneOf: [{const: a}, {const: b}]"}, []string{"a"}, 1},
		"PassedOverApart":   {[]string{"const: b", "anyOf: [{enum: [c]}, {enum: [d]}]", "oneOf: [{const: c}, {const: d}]"}, []string{}, 1},
		"PassedOverEmpties": {[]string{"const: b", "anyOf: [{enum: [c]}, {enum: [d]}]", "oneOf: [{const: c}, {const: b}]"}, []string{}, 1},
		"TypedEmptied":      {[]string{"const: b", "type: string", "anyOf: [{enum: [c]}, {enum: [d]}]", "oneOf: [{const: c, minLength: 1}, {const: b}]"}, []string{}, 1},
		"EveryMember":       {[]string{"enum: [a, b]", "anyOf: [{enum: [a]}, {enum: [b, c]}]", "oneOf: [{const: a}, {const: b}]"}, []string{"a", "b"}, 0},
		"EveryMemberTyped":  {[]string{"enum: [a, b]", "anyOf: [{minLength: 1}, {maxLength: 3}]", "oneOf: [{type: string}, {maxLength: 0}]"}, []string{"a", "b"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := openapitest.Spellings("", testCase.parts...)
			for spelling, schema := range openapitest.Reversed("", testCase.parts...) {
				spellings[spelling+"Reversed"] = schema
			}
			var written strings.Builder
			for spelling, schema := range spellings {
				written.WriteString("    " + spelling + ": " + schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			for spelling := range spellings {
				typeDef := typeByName(doc, spelling)
				assert.Equal(t, testCase.want, enumStrings(t, typeDef, spelling), spelling)
				for _, part := range testCase.parts {
					if keyword, _, _ := strings.Cut(part, ":"); keyword == "anyOf" || keyword == "oneOf" {
						kept := keptUnder(typeDef.Common().Unmodeled, keyword)
						assert.True(t, kept, "%s: the %s is kept", spelling, keyword)
					}
				}
				warned := warningsUnder(diags, spelling)
				require.Len(t, warned, testCase.warned, spelling)
				for _, warning := range warned {
					assert.Equal(t, diag.UnsatisfiableSchema, warning.Code, spelling)
				}
			}
		})
	}
}

// TestValueSetUnion_BesideAnEnumAMemberHoldsWhatItsBranchSaysOfIt holds a
// union beside an enum, in every spelling and in either order, to the node of
// the members they share, each holding what the branch writing it alone says
// of it, as the union written alone gives it, and the union kept nowhere where
// the node holds all it writes, the members it narrows the enum to among it,
// but once where a branch says of several members what none holds.
func TestValueSetUnion_BesideAnEnumAMemberHoldsWhatItsBranchSaysOfIt(t *testing.T) {
	t.Parallel()
	const noted = "oneOf: [{const: a, title: A, description: dA, deprecated: true}, {const: b, description: dB}]"
	const typed = "oneOf: [{const: a, title: A, description: dA, deprecated: true}, {type: string, minLength: 9}, {const: b, description: dB}]"
	for name, row := range map[string]struct {
		rest, union         string
		want                []string
		enumKept, unionKept bool
	}{
		"Same":       {rest: "enum: [a, b]", union: noted, want: []string{"a", "b"}},
		"Narrowed":   {rest: "enum: [a, b, c]", union: noted, want: []string{"a", "b"}, enumKept: true},
		"Typed":      {rest: "enum: [a, b]", union: typed, want: []string{"a", "b"}},
		"TypedNoted": {rest: "enum: [a, b]", union: strings.Replace(typed, "minLength: 9", "minLength: 9, description: long", 1), want: []string{"a", "b"}, unionKept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := openapitest.Spellings(row.rest, row.union)
			for spelling, text := range openapitest.Reversed(row.rest, row.union) {
				spellings[spelling+"Reversed"] = text
			}
			var written strings.Builder
			for spelling, text := range spellings {
				written.WriteString("    " + spelling + ": " + text + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			docs := map[string]ir.Docs{"a": {Summary: "A", Description: "dA"}, "b": {Description: "dB"}}
			for spelling := range spellings {
				enum, ok := typeByName(doc, spelling).(*ir.Enum)
				require.True(t, ok, "%s: got %T", spelling, typeByName(doc, spelling))
				assert.Equal(t, row.want, enumStrings(t, enum, spelling), spelling)
				for _, member := range enum.Members {
					assert.Equal(t, docs[member.Value.String], member.Docs, "%s: %s", spelling, member.Value.String)
					assert.Equal(t, member.Value.String == "a", member.Deprecation != nil, "%s: %s", spelling, member.Value.String)
				}
				assert.Equal(t, row.unionKept, keptUnder(enum.Unmodeled, "oneOf"), "%s: the union is kept where the node does not hold it whole", spelling)
				_, enumKept := enum.Unmodeled["openapi:enum"]
				assert.Equal(t, row.enumKept, enumKept, "%s: the enum is kept where the node narrows it", spelling)
				assert.Empty(t, warningsUnder(diags, spelling), spelling)
			}
		})
	}
}

// TestValueSetUnion_BesideASetNoEnumWritesTheUnionKeepsItsNotes holds a union
// whose branch says something of the one member it writes, beside a value
// set no inline enum writes, a const or the enum a $ref names, in every
// spelling: no member of the position's own holds the note, so the union is
// kept with it.
func TestValueSetUnion_BesideASetNoEnumWritesTheUnionKeepsItsNotes(t *testing.T) {
	t.Parallel()
	const union = "anyOf: [{const: a, description: dA}]"
	spellings := map[string]string{}
	for name, rest := range map[string]string{"Const": "const: a", "Ref": "$ref: '#/components/schemas/E'"} {
		for spelling, text := range openapitest.Spellings(rest, union) {
			spellings[name+spelling] = text
		}
	}
	var written strings.Builder
	written.WriteString("    E: {enum: [a, b]}\n")
	for spelling, text := range spellings {
		written.WriteString("    " + spelling + ": " + text + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for spelling := range spellings {
		var kept bool
		for _, entry := range typeByName(doc, spelling).Common().Unmodeled {
			kept = kept || strings.Contains(string(entry.Value), "dA")
		}
		assert.True(t, kept, "%s: the note is kept with its union", spelling)
	}
}

// TestValueSetUnion_BesideAnEnumOfTwoKindsALiteralHoldsWhatItsBranchSaysOfIt
// holds a union beside an enum of two kinds, in every spelling, to the Union
// of the enum's literals, each holding what the branch writing it alone says
// of it, the union kept nowhere.
func TestValueSetUnion_BesideAnEnumOfTwoKindsALiteralHoldsWhatItsBranchSaysOfIt(t *testing.T) {
	t.Parallel()
	const rest, union = "enum: [a, 1]", "oneOf: [{const: a, description: dA}, {type: integer}]"
	spellings := openapitest.Spellings(rest, union)
	var written strings.Builder
	for spelling, text := range spellings {
		written.WriteString("    " + spelling + ": " + text + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for spelling := range spellings {
		node, ok := typeByName(doc, spelling).(*ir.Union)
		require.True(t, ok, "%s: got %T", spelling, typeByName(doc, spelling))
		var described []string
		for _, variant := range node.Variants {
			described = append(described, doc.Types[variant.Type.Target].Common().Docs.Description)
		}
		assert.Equal(t, []string{"dA", ""}, described, spelling)
		assert.False(t, keptUnder(node.Unmodeled, "oneOf"), spelling)
	}
}
