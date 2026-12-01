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
// kept, and the member refused, "" for none.
type typedSetRow struct {
	schema  string
	members []string
	kept    bool
	refused string
}

// TestTypedBranches_EachBranchIsReadOrLeftUnjudged holds what judging a value
// set's members against a union of typed branches reads: `true`, `false`, a
// $ref chain, a const, a member two oneOf branches admit and mixed kinds are
// judged. Inferred kinds, a `not`, a format, a content keyword, an enum beside
// a const, a value no JSON holds, a $ref loop or landing nowhere, a null
// branch, a 3.0 flag, a list or null member, a second union, a const 3.0 lacks
// and judgments past their bound leave members unjudged. A satisfied union
// stays kept where a branch notes more, or its branches' read is cut.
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
			"ConstBranch": {"{enum: [a, b], oneOf: [{const: a}, {type: string, maxLength: 0}]}", []string{"a"}, true, "/enum/1"},
			"TwoBranches": {"{enum: [a, b], oneOf: [{type: string}, {enum: [a]}]}", []string{"b"}, true, "/enum/0"},
			"Inferred":    {"{enum: [a, b], oneOf: [{properties: {p: {}}}, {type: string}]}", both, true, ""},
			"Not":         {"{enum: [a, b], oneOf: [{type: string, not: {const: b}}, {type: integer}]}", both, true, ""},
			"Format":      {"{enum: [a, b], anyOf: [{type: string, format: uuid}, {type: integer}]}", both, true, ""},
			"Content":     {"{enum: [a, b], anyOf: [{type: string, contentMediaType: text/plain}, {type: integer}]}", both, true, ""},
			"BothSets":    {"{enum: [a, b], oneOf: [{enum: [a], const: a}, {type: integer}]}", both, true, ""},
			"NanBranch":   {"{enum: [a, b], oneOf: [{enum: [a, .nan]}, {type: integer}]}", both, false, ""},
			"NanEntry":    {"{enum: [a, b], allOf: [{enum: [.nan]}], oneOf: [{type: string}, {type: integer}]}", both, true, ""},
			"NanConst":    {"{enum: [a, b], allOf: [{const: .nan}], oneOf: [{type: string}, {type: integer}]}", both, true, ""},
			"RefLoop":     {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/LoopA'}, {type: string}]}", both, true, ""},
			"Unresolved":  {"{enum: [a, b], oneOf: [{$ref: '#/components/schemas/Missing'}, {type: string}]}", both, true, ""},
			"NullBranch":  {"{enum: [a, b], oneOf: [null, {type: string}]}", both, true, ""},
			"Mixed":       {"{enum: [a, 1, true], anyOf: [{type: string}, {type: integer}]}", nil, true, "/enum/2"},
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
			"Later":   {"{enum: [a, b], oneOf: [{const: a}, {type: integer}]}", both, true, ""},
			"Residue": {"{enum: [1, 2], oneOf: [{type: number, exclusiveMinimum: true}, {type: string}]}", nil, true, ""},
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
				td := typeByName(doc, name)
				require.NotNil(t, td, name)
				if row.members != nil {
					assert.Equal(t, row.members, enumStrings(t, td, name), name)
				}
				_, keptOneOf := td.Common().Unmodeled["openapi:oneOf"]
				_, keptAnyOf := td.Common().Unmodeled["openapi:anyOf"]
				assert.Equal(t, row.kept, keptOneOf || keptAnyOf, "%s: the union is kept", name)
				_, narrowed := td.Common().Unmodeled["openapi:enum"]
				assert.Equal(t, row.refused != "", narrowed, "%s: the enum is kept where the node narrows it", name)
				refused := refusedMembersOf(diags, name)
				if row.refused == "" {
					assert.Empty(t, refused, name)
					continue
				}
				require.Len(t, refused, 1, name)
				assert.Equal(t, "/components/schemas/"+name+row.refused, string(refused[0].Provenance.Pointer), name)
			}
		})
	}
}

// refusedMembersOf returns the warnings at a member of the component name's
// value set, at its enum or its const.
func refusedMembersOf(diags []ir.Diagnostic, name string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range warningsUnder(diags, name) {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Code == diag.UnsatisfiableSchema && (strings.Contains(at, "/enum/") || strings.HasSuffix(at, "/const")) {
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
	assert.Contains(t, two[0].Message, "satisfies 2 branches of the oneOf")
	assert.Contains(t, none[0].Message, "satisfies no branch of the anyOf")
	every := warningsUnder(diags, "Every")
	require.Len(t, every, 1)
	assert.Equal(t, "/components/schemas/Every", string(every[0].Provenance.Pointer))
	assert.Contains(t, every[0].Message, `exactly one of its branches ("a" satisfies 2, "bb" satisfies none)`)
}
