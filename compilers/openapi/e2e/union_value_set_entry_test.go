// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// TestUnionBesideBody_AnEntryWritingAValueSetAndThePositionsUnionLowersAsFlat
// holds that a value set and the union the position is, written on the one
// entry of an allOf, lower as the two written flat do, at 3.0 and 3.1, at a
// component and a property, in either order of the components: beside a body
// of null alone, the closed empty Enum keeping the union, its dead branches
// named in one warning at the union keyword, and beside a set conjoined with
// its kind, the Union of the branches keeping the set
// (docs/compilers/openapi.md#union-beside-structure).
func TestUnionBesideBody_AnEntryWritingAValueSetAndThePositionsUnionLowersAsFlat(t *testing.T) {
	t.Parallel()
	cases := map[string]map[string][2]string{
		"3.0.3": {
			"NullBody":     {"type: object, enum: [null], nullable: true", "anyOf: [{type: string}, {type: integer}]"},
			"NullBranch":   {"type: object, enum: [null], nullable: true", "oneOf: [{type: object, enum: [null], nullable: true}, {type: integer}]"},
			"NullableSet":  {"type: string, enum: [a], nullable: true", "oneOf: [{type: integer}, {type: boolean}]"},
			"SetOfFormats": {"type: string, enum: [a, b], nullable: true", "oneOf: [{format: uuid}, {format: date}]"},
		},
		"3.1.0": {
			"NullType":     {"type: 'null'", "anyOf: [{type: string}, {type: 'null'}]"},
			"NullEnum":     {"enum: [null]", "anyOf: [{type: string}, {type: 'null'}]"},
			"NullConst":    {"const: null", "anyOf: [{type: string}, {const: null}]"},
			"SetOfFormats": {"type: string, enum: [a, b]", "oneOf: [{format: uuid}, {format: date}]"},
		},
	}
	for version, written := range cases {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			rows := openapitest.Rows(written)
			for i := range rows {
				rows[i].Spellings = only(rows[i].Spellings, "Flat", "OneEntry")
			}
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, nil, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
		})
	}
}
