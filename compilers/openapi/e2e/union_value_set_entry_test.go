// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// TestUnionBesideBody_AValueSetBesideThePositionsUnionLowersAsFlat holds that
// a value set, type, format or content keyword beside the union the position
// is lowers as written flat in every spelling, at 3.0 and 3.1, at a component
// and a property, in either order of the components: read by the closed
// empty Enum of a union leaving null alone, kept by the Union of formats, and
// kept beside a union collapsing to the nullable reference to its one
// non-null branch where that reference has no home for it
// (docs/compilers/openapi.md#allof-inline-residue).
func TestUnionBesideBody_AValueSetBesideThePositionsUnionLowersAsFlat(t *testing.T) {
	t.Parallel()
	const kstr = "{$ref: '#/components/schemas/Kstr'}"
	cases := map[string]map[string][2]string{
		"3.0.3": {
			"NullBody":     {"type: object, enum: [null], nullable: true", "anyOf: [{type: string}, {type: integer}]"},
			"NullBranch":   {"type: object, enum: [null], nullable: true", "oneOf: [{type: object, enum: [null], nullable: true}, {type: integer}]"},
			"NullableSet":  {"type: string, enum: [a], nullable: true", "oneOf: [{type: integer}, {type: boolean}]"},
			"SetOfFormats": {"type: string, enum: [a, b], nullable: true", "oneOf: [{format: uuid}, {format: date}]"},
		},
		"3.1.0": {
			"NullType":        {"type: 'null'", "anyOf: [{type: string}, {type: 'null'}]"},
			"NullEnum":        {"enum: [null]", "anyOf: [{type: string}, {type: 'null'}]"},
			"NullConst":       {"const: null", "anyOf: [{type: string}, {const: null}]"},
			"SetOfFormats":    {"type: string, enum: [a, b], maxLength: 3", "oneOf: [{format: uuid}, {format: date}]"},
			"CollapsedSet":    {"type: [string, 'null'], enum: [a, null]", "anyOf: [{type: 'null'}, {format: uuid}]"},
			"CollapsedType":   {"description: d, type: [string, 'null'], minLength: 1", "anyOf: [{type: 'null'}, {format: uuid}]"},
			"CollapsedFormat": {"type: [string, 'null'], format: email", "anyOf: [{type: 'null'}, " + kstr + "]"},
			"CollapsedItems":  {"type: [string, 'null'], items: {type: string}", "anyOf: [{type: 'null'}, " + kstr + "]"},
			"TypedSet":        {"type: string, enum: [a, b]", "oneOf: [{type: string, format: uuid}, {type: string, format: email}]"},
			"TypedContent":    {"type: string, contentMediaType: application/zip", "oneOf: [{type: string, format: uuid}, {type: string, format: email}]"},
			"SetSaysUnion":    {"type: string, format: email, enum: [a]", "anyOf: [{type: 'null'}, " + kstr + "]"},
		},
	}
	for version, written := range cases {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			rows := openapitest.Rows(written)
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"Kstr: {type: string}"}, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
		})
	}
}
