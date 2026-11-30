// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestLiteralUnion_ATypeEveryMemberHasLowersAsTheEnumAlone holds a type
// written beside an enum lowering to a union of literals, every member a
// value of a kind the type names, to the enum written alone, at every site and
// in every spelling: the type restates the union, so it is kept nowhere and
// reported nowhere. Lists are written at 3.1 alone, as 3.0 warns of an array
// type writing no items whatever its enum says.
func TestLiteralUnion_ATypeEveryMemberHasLowersAsTheEnumAlone(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"lists", "{enum: [[1, 2], [3]]}", onlyDialect, []string{
			"{type: array, enum: [[1, 2], [3]]}",
			"{allOf: [{enum: [[1, 2], [3]]}], type: array}",
			"{allOf: [{type: array}, {enum: [[1, 2], [3]]}]}",
			"{allOf: [{enum: [[1, 2], [3]]}, {type: array}]}",
		}},
		{"objects", "{enum: [{a: 1}, {b: 2}]}", bothVersions, []string{
			"{type: object, enum: [{a: 1}, {b: 2}]}",
			"{allOf: [{enum: [{a: 1}, {b: 2}]}], type: object}",
		}},
		{"a list and an object", "{enum: [[1], {a: 1}]}", onlyDialect, []string{
			"{type: [array, object], enum: [[1], {a: 1}]}",
			"{type: [array, object, string], enum: [[1], {a: 1}]}",
		}},
	}, reachSites())
}

// TestLiteralUnion_ATypeAMemberLacksIsKept holds a type beside an enum
// lowering to a union of literals one member of which is no value of it: the
// type says what the union does not, so it is kept verbatim with its info.
func TestLiteralUnion_ATypeAMemberLacksIsKept(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", "Count: {type: integer, enum: [1, two]}"))
	union, ok := kindNode(t, doc, componentID("Count")).(*ir.Union)
	require.True(t, ok)
	assert.Equal(t, degradedKept("openapi:type"), keptOn(union))
	assert.Contains(t, infoCodesAt(diags, "/components/schemas/Count"), diag.DegradedConstruct)
}

// TestLiteralUnion_ANullableTypeAt30LowersAsItsTypeListAt31 holds a 3.0 type
// beside nullable: true and an enum lowering to a union of literals, a null
// among its members, to its 3.1 twin, the type list naming null: nullable
// admits the null member, so the type restates the union there too and is
// kept nowhere, the union and its nullable use alike in both.
func TestLiteralUnion_ANullableTypeAt30LowersAsItsTypeListAt31(t *testing.T) {
	t.Parallel()
	unions := map[string]*ir.Union{}
	for version, schema := range map[string]string{
		"3.0.3": "{type: array, nullable: true, enum: [[1], null]}",
		"3.1.0": "{type: [array, 'null'], enum: [[1], null]}",
	} {
		doc, _ := compileUnrefused(t, admissionSpec(version, "", "N: "+schema))
		union, ok := kindNode(t, doc, componentID("N")).(*ir.Union)
		require.True(t, ok, version)
		assert.Empty(t, keptOn(union), "%s keeps no type", version)
		unions[version] = union
	}
	assert.Empty(t, cmp.Diff(unions["3.1.0"], unions["3.0.3"]), "the 3.0 union is its 3.1 twin's")
}
