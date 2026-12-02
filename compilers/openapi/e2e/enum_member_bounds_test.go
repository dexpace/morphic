// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// TestEnumMemberBounds_OneDefectDrawsOneFinding holds an enum beside bounds of
// its kind to one finding per defect, in either order of the components and in
// every placement openapitest.Spellings gives the enum and the bound, each held
// to the flat one: where the bounds refuse some members,
// pass/enum-member-outside-bounds at the enum names each with the bound
// refusing it; where they refuse every member, one openapi/unsatisfiable-schema
// at the position and nothing from pass, a pattern ir reads alike; crossed
// bounds, the cause, pass/bounds-admit-no-value alone; and a member only a
// pattern ir does not read may refuse draws nothing. The Enum keeps every
// member and its bounds as written.
func TestEnumMemberBounds_OneDefectDrawsOneFinding(t *testing.T) {
	t.Parallel()
	rows := []openapitest.Row{
		{Name: "One", Spellings: openapitest.Spellings("type: string, enum: [a, abcd]", "maxLength: 3")},
		{Name: "All", Spellings: openapitest.Spellings("type: string, enum: [abcd, abcde]", "maxLength: 3")},
		{Name: "CrossedOne", Spellings: openapitest.Spellings("type: string, enum: [a, abcd]", "maxLength: 3", "minLength: 5")},
		{Name: "CrossedAll", Spellings: openapitest.Spellings("type: string, enum: [abcd, abcde]", "maxLength: 3", "minLength: 5")},
		{Name: "Unknown", Spellings: openapitest.Spellings("type: string, enum: [a, b]", "pattern: '^(?!b)'")},
		{Name: "UnknownAll", Spellings: openapitest.Spellings("type: string, enum: [b, bb]", "pattern: '^(?!b)'")},
		{Name: "Pattern", Spellings: openapitest.Spellings("type: string, enum: [a, b]", "pattern: '^a'")},
		{Name: "PatternAll", Spellings: openapitest.Spellings("type: string, enum: [b, bb]", "pattern: '^a'")},
	}
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", nil, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for name, members := range map[string][]string{
		"One": stringMembers("a", "abcd"), "All": stringMembers("abcd", "abcde"),
		"CrossedOne": stringMembers("a", "abcd"), "CrossedAll": stringMembers("abcd", "abcde"),
		"Unknown": stringMembers("a", "b"), "UnknownAll": stringMembers("b", "bb"),
		"Pattern": stringMembers("a", "b"), "PatternAll": stringMembers("b", "bb"),
	} {
		at := readings[false][name]["Flat"]["component"]
		require.Equal(t, ir.KindEnum, at.View.Kind, name)
		assert.Equal(t, members, at.View.Members, "%s keeps its members as written", name)
		assert.NotEmpty(t, at.View.Constraints, "%s holds its bound", name)
	}
	const at = "/components/schemas/"
	var schemas []string
	var want []wantFinding
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
			name := row.Name + "_" + spelling
			schemas = append(schemas, name+": "+row.Spellings[spelling])
			switch row.Name {
			case "One":
				want = append(want, wantFinding{code: "pass/enum-member-outside-bounds", pointer: at + name,
					contains: []string{`"abcd" by its maxLength`}})
			case "Pattern":
				want = append(want, wantFinding{code: "pass/enum-member-outside-bounds", pointer: at + name,
					contains: []string{`"b" by its pattern`}})
			case "All", "PatternAll":
				want = append(want, wantFinding{code: "openapi/unsatisfiable-schema", pointer: at + name,
					contains: []string{"each member lying outside the bounds"}})
			case "CrossedOne", "CrossedAll":
				want = append(want, wantFinding{code: "pass/bounds-admit-no-value", pointer: at + name,
					contains: []string{"none has at least 5 characters and at most 3"}})
			}
		}
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		found, err := pass.Validate(t.Context(), doc)
		require.NoError(t, err)
		requireErrorsAndWarnings(t, slices.Concat(diags, found), want)
	})
}
