// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// typedSetRow is a schema writing a union of typed branches beside a value
// set, and what judging the set's members against the union leaves: the
// members the Enum holds, nil where the node is no Enum, whether the union is
// kept, and the member refused, as the report at the position names it, ""
// for none.
type typedSetRow struct {
	schema  string
	members []string
	kept    bool
	refused string
}

// TestTypedBranches_EachBranchIsReadOrLeftUnjudged holds what judging a value
// set's members against a union of typed branches reads: `true`, `false`, a
// $ref chain, a const, a member two oneOf branches admit and mixed kinds are
// judged. Inferred kinds, an enum beside a const, a value no JSON holds, a $ref
// loop or landing nowhere, a null branch, a list or null member, a second union
// and judgments past their bound leave members unjudged; a `not`, a format, a
// content keyword, a 3.0 flag and a const 3.0 lacks leave unjudged only what
// the branch's other keywords admit. A satisfied union stays kept where a
// branch notes more, or its branches' read is cut.
func TestTypedBranches_EachBranchIsReadOrLeftUnjudged(t *testing.T) {
	t.Parallel()
	// The judgments are a member against a branch each: 16 by 256 take the
	// whole bound, and 17 by 241 one past it.
	members := func(count int) []string {
		out := make([]string, 0, count)
		for i := range count {
			out = append(out, "m"+strings.Repeat("x", i))
		}
		return out
	}
	branches := func(count int) string {
		return strings.Repeat("{type: string}, ", count-1) + "{type: string}"
	}
	both := []string{"a", "b"}
	for version, rows := range map[string]map[string]typedSetRow{
		"3.1.0": {
			"TrueBranch":  {"{enum: [a, b], oneOf: [true, {type: integer}]}", both, false, ""},
			"FalseBranch": {"{enum: [a, b], anyOf: [false, {type: string}]}", both, false, ""},
			"RefChain":    {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/StrRef'}, {type: integer}]}", both, false, ""},
			"RefTrue":     {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/Anything'}, {type: integer}]}", both, false, ""},
			"ConstBranch": {"{enum: [a, b], oneOf: [{const: a}, {type: string, maxLength: 0}]}", []string{"a"}, true, `"b"`},
			"TwoBranches": {"{enum: [a, b], oneOf: [{type: string}, {enum: [a]}]}", []string{"b"}, true, `"a"`},
			"Inferred":    {"{enum: [a, b], oneOf: [{properties: {p: {}}}, {type: string}]}", both, true, ""},
			"Not":         {"{enum: [a, b], oneOf: [{type: string, not: {const: b}}, {type: integer}]}", both, true, ""},
			"NotBeside":   {"{enum: [a, bb], oneOf: [{type: string, maxLength: 1, not: {const: b}}, {type: integer}]}", []string{"a"}, true, `"bb"`},
			"Format":      {"{enum: [a, b], anyOf: [{type: string, format: uuid}, {type: integer}]}", both, true, ""},
			"Content":     {"{enum: [a, b], anyOf: [{type: string, contentMediaType: text/plain}, {type: integer}]}", both, true, ""},
			"BothSets":    {"{enum: [a, b], oneOf: [{enum: [a], const: a}, {type: integer}]}", both, true, ""},
			"NanBranch":   {"{enum: [a, b], oneOf: [{enum: [a, .nan]}, {type: integer}]}", both, false, ""},
			"NanEntry":    {"{enum: [a, b], allOf: [{enum: [.nan]}], oneOf: [{type: string}, {type: integer}]}", both, true, ""},
			"NanConst":    {"{enum: [a, b], allOf: [{const: .nan}], oneOf: [{type: string}, {type: integer}]}", both, true, ""},
			"RefLoop":     {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/LoopA'}, {type: string}]}", both, true, ""},
			"Unresolved":  {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/Missing'}, {type: string}]}", both, true, ""},
			"NullBranch":  {"{enum: [a, b], oneOf: [null, {type: string}]}", both, true, ""},
			"Mixed":       {"{enum: [a, 1, true], anyOf: [{type: string}, {type: integer}]}", nil, true, "true"},
			"ArrayMember": {"{enum: [a, [1]], oneOf: [{type: string}, {type: integer}]}", nil, true, ""},
			"NullMember":  {"{enum: [a, null], oneOf: [{type: [string, 'null']}, {type: integer}]}", []string{"a"}, true, ""},
			"Passed":      {"{enum: [a, b], oneOf: [{type: string}, {type: integer}], anyOf: [{type: string}]}", both, true, ""},
			"AtBound":     {"{enum: [" + strings.Join(members(16), ", ") + "], anyOf: [" + branches(256) + "]}", members(16), false, ""},
			"PastBound":   {"{enum: [" + strings.Join(members(17), ", ") + "], anyOf: [" + branches(241) + "]}", members(17), true, ""},
			"Noted":       {"{enum: [a, b], oneOf: [{type: string, description: d}, {type: integer}]}", both, true, ""},
			"Anchored":    {"{enum: [a, b], oneOf: [{type: string, $anchor: s}, {type: integer}]}", both, false, ""},
			"PastSchemas": {"{enum: [a], anyOf: [" + branches(257) + "]}", []string{"a"}, true, ""},
		},
		"3.0.3": {
			"Later":          {"{enum: [a, b], oneOf: [{const: a}, {type: integer}]}", both, true, ""},
			"LaterBeside":    {"{enum: [abc, d], oneOf: [{type: string, maxLength: 2, const: d}, {type: integer}]}", []string{"d"}, true, `"abc"`},
			"UnreadKeywords": {"{enum: [1, 2], oneOf: [{type: number, exclusiveMinimum: true}, {type: string}]}", nil, true, ""},
		},
	} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			var written strings.Builder
			written.WriteString("    StrRef: {$ref: '#/components/schemas/Str'}\n    Str: {type: string}\n")
			written.WriteString("    LoopA: {$ref: '#/components/schemas/LoopB'}\n    LoopB: {$ref: '#/components/schemas/LoopA'}\n")
			if version == "3.1.0" {
				written.WriteString("    Anything: true\n")
			}
			for name, row := range rows {
				written.WriteString("    " + name + ": " + row.schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, written.String()))
			for name, row := range rows {
				typeDef := typeByName(doc, name)
				require.NotNil(t, typeDef, name)
				if row.members != nil {
					assert.Equal(t, row.members, enumStrings(t, typeDef, name), name)
				}
				_, keptOneOf := typeDef.Common().Unmodeled["openapi:oneOf"]
				_, keptAnyOf := typeDef.Common().Unmodeled["openapi:anyOf"]
				assert.Equal(t, row.kept, keptOneOf || keptAnyOf, "%s: the union is kept", name)
				_, narrowed := typeDef.Common().Unmodeled["openapi:enum"]
				assert.Equal(t, row.refused != "", narrowed, "%s: the enum is kept where the node narrows it", name)
				refused := refusedMembersOf(diags, name)
				if row.refused == "" {
					assert.Empty(t, refused, name)
					continue
				}
				require.Len(t, refused, 1, name)
				assert.Contains(t, refused[0].Message, row.refused+" satisfies", name)
			}
		})
	}
}

// refusedMembersOf returns the unsatisfiable-schema warnings at the component
// name itself, where the members of its value set a union refuses are
// reported, and at a member of its enum or its const, where none is.
func refusedMembersOf(diags []ir.Diagnostic, name string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range warningsUnder(diags, name) {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Code == diag.UnsatisfiableSchema && (at == "/components/schemas/"+name ||
			strings.Contains(at, "/enum/") || strings.HasSuffix(at, "/const")) {
			out = append(out, diagnostic)
		}
	}
	return out
}

// TestTypedBranches_AMemberTwoBranchesOfAOneOfAdmitIsReportedSo holds the
// report of a member a oneOf refuses for satisfying two of its branches to
// that count, and that of one satisfying none to its keyword, and the one
// report of a set the oneOf refuses whole to each member's count.
func TestTypedBranches_AMemberTwoBranchesOfAOneOfAdmitIsReportedSo(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Two: {enum: [a, b], oneOf: [{type: string}, {enum: [a]}]}\n"+
			"    None: {enum: [a, b], anyOf: [{enum: [a]}, {type: integer}]}\n"+
			"    Every: {enum: [a, bb], oneOf: [{type: string, maxLength: 1}, {maxLength: 1}]}\n"))
	two, none := refusedMembersOf(diags, "Two"), refusedMembersOf(diags, "None")
	require.Len(t, two, 1)
	require.Len(t, none, 1)
	assert.Equal(t, "/components/schemas/Two", string(two[0].Provenance.Pointer))
	assert.Contains(t, two[0].Message, `the oneOf beside it, which JSON Schema conjoins with it and which admits a value `+
		`satisfying exactly one of its branches ("a" satisfies 2)`)
	assert.Contains(t, none[0].Message, `the anyOf beside it, which JSON Schema conjoins with it and which admits a value `+
		`satisfying one of its branches ("b" satisfies none)`)
	every := warningsUnder(diags, "Every")
	require.Len(t, every, 1)
	assert.Equal(t, "/components/schemas/Every", string(every[0].Provenance.Pointer))
	assert.Contains(t, every[0].Message, `exactly one of its branches ("a" satisfies 2, "bb" satisfies none)`)
}

// referencedUnionComponents are the components the referenced-union tests name:
// a oneOf refusing a single character, which both its branches admit, a
// string, the top type and an anyOf of 241 branches.
func referencedUnionComponents(t *testing.T) string {
	t.Helper()
	return "    U: {oneOf: [{type: string, maxLength: 1}, {type: string, minLength: 1}]}\n" +
		"    Str: {type: string}\n    Anything: true\n" +
		"    Wide: {anyOf: [" + strings.Repeat("{type: string}, ", 240) + "{type: string}]}\n"
}

// TestReferencedUnions_JudgeASetAsOneWrittenBesideIt holds that the members of
// a value set are judged against the union a $ref it is conjoined with lands
// on, beside it or as an allOf entry: one it refuses is left out and reported.
// None is where every member satisfies it, the $ref lands on no union, on the
// top type or nowhere, a member is no scalar, a second union is passed over,
// or the judgments pass their bound.
func TestReferencedUnions_JudgeASetAsOneWrittenBesideIt(t *testing.T) {
	t.Parallel()
	refU := "allOf: [{$ref: '#/components/schemas/U'}]"
	seventeen := make([]string, 0, 17)
	for i := range 17 {
		seventeen = append(seventeen, "m"+strings.Repeat("x", i))
	}
	rows := map[string]typedSetRow{
		"Beside":     {"{$ref: '#/components/schemas/U', enum: [a, bb]}", []string{"bb"}, false, `"a"`},
		"Entry":      {"{enum: [a, bb], " + refU + "}", []string{"bb"}, false, `"a"`},
		"Satisfied":  {"{enum: [bb], " + refU + "}", []string{"bb"}, false, ""},
		"NoUnion":    {"{enum: [a, bb], allOf: [{$ref: '#/components/schemas/Str'}]}", []string{"a", "bb"}, false, ""},
		"Anything":   {"{enum: [a, bb], allOf: [{$ref: '#/components/schemas/Anything'}]}", []string{"a", "bb"}, false, ""},
		"Unresolved": {"{enum: [a, bb], allOf: [{$ref: '#/components/schemas/Missing'}]}", []string{"a", "bb"}, false, ""},
		"NotScalar":  {"{enum: [a, [1]], " + refU + "}", nil, false, ""},
		"Passed": {"{enum: [a, bb], oneOf: [{type: string}, {type: integer}], anyOf: [{type: string}], " + refU + "}",
			[]string{"a", "bb"}, true, ""},
		"PastBound": {"{enum: [" + strings.Join(seventeen, ", ") + "], allOf: [{$ref: '#/components/schemas/Wide'}]}",
			seventeen, false, ""},
	}
	var written strings.Builder
	written.WriteString(referencedUnionComponents(t))
	for name, row := range rows {
		written.WriteString("    " + name + ": " + row.schema + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	for name, row := range rows {
		typeDef := typeByName(doc, name)
		require.NotNil(t, typeDef, name)
		if row.members != nil {
			assert.Equal(t, row.members, enumStrings(t, typeDef, name), name)
		}
		_, keptOneOf := typeDef.Common().Unmodeled["openapi:oneOf"]
		assert.Equal(t, row.kept, keptOneOf, "%s: the union is kept", name)
		refused := refusedMembersOf(diags, name)
		if row.refused == "" {
			assert.Empty(t, refused, name)
			continue
		}
		require.Len(t, refused, 1, name)
		assert.Equal(t, "/components/schemas/"+name, string(refused[0].Provenance.Pointer), name)
		assert.Contains(t, refused[0].Message, row.refused+" satisfies", name)
		assert.Contains(t, refused[0].Message, "the oneOf a $ref it is conjoined with names", name)
		assert.Equal(t, ir.ReasonValidationOnly, typeDef.Common().Unmodeled["openapi:enum"].Reason, name)
	}
}

// TestReferencedUnions_AWholeRefusalNamesEachRefusingUnion holds the one
// report of a value set refused whole to the union refusing it, one a $ref
// names among them, and, where several refuse its members, to each member's.
// Conjuncts sharing no kind draw their own report and no second.
func TestReferencedUnions_AWholeRefusalNamesEachRefusingUnion(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", referencedUnionComponents(t)+
		"    Whole: {$ref: '#/components/schemas/U', enum: [a]}\n"+
		"    Several: {enum: [a, ccc], oneOf: [{type: string, maxLength: 2}, {type: integer}], "+
		"allOf: [{$ref: '#/components/schemas/U'}]}\n"+
		"    Disjoint: {enum: [a, bb], allOf: [{$ref: '#/components/schemas/U'}, {type: integer}]}\n"))
	at := func(name string) []string {
		var out []string
		for _, diagnostic := range diags {
			if diagnostic.Code == diag.UnsatisfiableSchema && string(diagnostic.Provenance.Pointer) == "/components/schemas/"+name {
				out = append(out, diagnostic.Message)
			}
		}
		return out
	}
	whole := at("Whole")
	require.Len(t, whole, 1)
	assert.Contains(t, whole[0], `satisfies the oneOf a $ref it is conjoined with names, which`)
	assert.Contains(t, whole[0], `("a" satisfies 2)`)
	assert.Contains(t, whole[0], "the $ref is kept verbatim under Unmodeled")
	several := at("Several")
	require.Len(t, several, 1)
	assert.Contains(t, several[0], `"a" satisfies 2 of the branches of the oneOf a $ref it is conjoined with names`)
	assert.Contains(t, several[0], `"ccc" satisfies none of the branches of the oneOf beside it`)
	disjoint := at("Disjoint")
	require.Len(t, disjoint, 1, "conjuncts sharing no kind draw their own report alone")
	assert.Contains(t, disjoint[0], "no value satisfies")
}

// TestReferencedUnions_ARefusalNamesOneUnionInEitherOrder holds the union a
// member's report names, where two unions $refs name both refuse it, to the
// one written first, whichever $ref the allOf writes first.
func TestReferencedUnions_ARefusalNamesOneUnionInEitherOrder(t *testing.T) {
	t.Parallel()
	refU, refW := "{$ref: '#/components/schemas/U'}", "{$ref: '#/components/schemas/W'}"
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", referencedUnionComponents(t)+
		"    W: {anyOf: [{type: string, minLength: 3}, {type: boolean}]}\n"+
		"    Written: {enum: [a, bb, ccc], allOf: ["+refU+", "+refW+"]}\n"+
		"    Reversed: {enum: [a, bb, ccc], allOf: ["+refW+", "+refU+"]}\n"))
	written, reversed := refusedMembersOf(diags, "Written"), refusedMembersOf(diags, "Reversed")
	require.Len(t, written, 1)
	require.Len(t, reversed, 1)
	assert.Equal(t, written[0].Message, reversed[0].Message)
	assert.Contains(t, written[0].Message, `"a" satisfies 2 of the branches of the oneOf`)
}
