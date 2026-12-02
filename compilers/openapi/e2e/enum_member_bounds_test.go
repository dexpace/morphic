// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// TestEnumMemberBounds_OneDefectDrawsOneFinding holds an enum beside bounds of
// its kind to one finding per defect, in either order of the components, the
// bound written flat, on an allOf entry or beside the allOf: where the bounds
// refuse some members, pass/enum-member-outside-bounds at the enum names each
// with the bound refusing it; where they refuse every member, one
// openapi/unsatisfiable-schema at the position and nothing from pass; and a
// member only a pattern may refuse draws nothing, some members or all, as ir
// evaluates no pattern. The Enum keeps every member and its bounds as written.
func TestEnumMemberBounds_OneDefectDrawsOneFinding(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"One: {type: string, enum: [a, abcd], maxLength: 3}",
		"All: {type: string, enum: [abcd, abcde], maxLength: 3}",
		"Unknown: {type: string, pattern: '^(?!b)', enum: [a, b]}",
		"UnknownAll: {type: string, pattern: '^(?!b)', enum: [b, bb]}",
		"EntryOne: {allOf: [{maxLength: 3}, {type: string, enum: [a, abcd]}]}",
		"EntryAll: {allOf: [{maxLength: 3}, {type: string, enum: [abcd, abcde]}]}",
		"BesideOne: {type: string, enum: [a, abcd], allOf: [{maxLength: 3}]}",
		"BesideAll: {type: string, enum: [abcd, abcde], allOf: [{maxLength: 3}]}",
	}
	const at = "/components/schemas/"
	member := func(name string) wantFinding {
		return wantFinding{code: "pass/enum-member-outside-bounds", pointer: at + name, contains: []string{`"abcd" by its maxLength`}}
	}
	every := func(name string) wantFinding {
		return wantFinding{code: "openapi/unsatisfiable-schema", pointer: at + name, contains: []string{"each member lying outside the bounds"}}
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		found, err := pass.Validate(t.Context(), doc)
		require.NoError(t, err)
		requireErrorsAndWarnings(t, slices.Concat(diags, found), []wantFinding{
			member("One"), member("EntryOne"), member("BesideOne"), every("All"), every("EntryAll"), every("BesideAll"),
		})
		for name, members := range map[string][]string{
			"One": {"a", "abcd"}, "All": {"abcd", "abcde"}, "EntryOne": {"a", "abcd"}, "EntryAll": {"abcd", "abcde"},
			"BesideOne": {"a", "abcd"}, "BesideAll": {"abcd", "abcde"},
		} {
			enum, ok := kindNode(t, doc, componentID(name)).(*ir.Enum)
			require.True(t, ok, name)
			var kept []string
			for _, enumMember := range enum.Members {
				kept = append(kept, enumMember.Value.String)
			}
			assert.Equal(t, members, kept, "%s keeps its members as written", name)
			assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, enum.Constraints, "%s holds its bound", name)
		}
	})
}
