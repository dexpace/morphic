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
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// conjunctionSpellings writes union beside body in the four places a
// conjunction holds them: flat, the union on an allOf entry beside the body,
// the body on one beside the union, and each on an entry of its own.
func conjunctionSpellings(body, union string) map[string]string {
	return map[string]string{
		"Flat":        "{" + body + ", " + union + "}",
		"UnionEntry":  "{" + body + ", allOf: [{" + union + "}]}",
		"BodyEntry":   "{allOf: [{" + body + "}], " + union + "}",
		"BothEntries": "{allOf: [{" + body + "}, {" + union + "}]}",
	}
}

// conjunctionRows writes each named body and union in every spelling
// conjunctionSpellings gives.
func conjunctionRows(cases map[string][2]string) []spellingRow {
	rows := make([]spellingRow, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, spellingRow{name, conjunctionSpellings(cases[name][0], cases[name][1])})
	}
	return rows
}

// policies are the nullable-inference policy on and off, by name.
var policies = map[string]openapi.Options{
	"on":  {},
	"off": {NullableInference: openapi.NullableInference{Disabled: true}},
}

// stringOrNull is a string admitting null as version spells it.
func stringOrNull(version string) string {
	if version == "3.0.3" {
		return "type: string, nullable: true"
	}
	return "type: [string, 'null']"
}

// TestUnionBesideBody_OneLiveBranchIsThePosition holds that a union beside a
// string body, one branch of which alone lives, lowers to that branch
// conjoined with the string, not a Union of one variant, in every spelling, at
// 3.0 and 3.1, under either policy where the body admits null: a format is its
// primitive, a branch writing a bound its own node beneath the body's bound,
// and a $ref the node it names. The union is kept once, as degraded_lowering,
// with the one warning naming its dead branch.
func TestUnionBesideBody_OneLiveBranchIsThePosition(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		rows := conjunctionRows(map[string][2]string{
			"Format":  {"type: string", "oneOf: [{type: integer}, {format: uuid}]"},
			"Bounded": {"type: string, maxLength: 9", "oneOf: [{type: integer}, {format: uuid, minLength: 2}]"},
			"Ref":     {"type: string", "anyOf: [{type: boolean}, {$ref: '#/components/schemas/S'}]"},
			"Null":    {stringOrNull(version), "oneOf: [{type: integer}, {format: uuid}]"},
		})
		for policy, options := range policies {
			t.Run(version+"/"+policy, func(t *testing.T) {
				t.Parallel()
				readings := compileSpellingRowsWith(t, options, version, []string{"S: {type: string, description: s}"}, rows)
				requireSpellingsAlike(t, readings, rows, "Flat")
				for row, base := range map[string]string{"Format": "uuid", "Ref": "component S", "Null": "uuid"} {
					view := readings[false][row]["Flat"]["component"].View
					require.Equal(t, ir.KindScalar, view.Kind, "%s is its one live branch's node, no Union", row)
					require.NotNil(t, view.Base, row)
					assert.Equal(t, base, view.Base.Ref, row)
					assert.Len(t, view.Kept, 1, "%s keeps its union once", row)
					assert.Equal(t, row == "Null", view.Nullable, "%s admits null as its body does", row)
				}
				bounded := readings[false]["Bounded"]["Flat"]["component"].View
				require.Equal(t, ir.KindScalar, bounded.Kind)
				assert.JSONEq(t, `{"maxLength":9,"uniqueItems":false}`, bounded.Constraints, "the body's bound is the position's")
				require.NotNil(t, bounded.Base)
				assert.JSONEq(t, `{"minLength":2,"uniqueItems":false}`, bounded.Base.Constraints, "the branch's is its own node's")
				for _, row := range rows {
					findings := readings[false][row.name]["Flat"]["component"].Findings
					assert.Contains(t, findings, "warning "+diag.UnsatisfiableSchema, "%s names its dead branch", row.name)
				}
			})
		}
	}
}
