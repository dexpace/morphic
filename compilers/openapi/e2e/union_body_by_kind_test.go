// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// byKindShared are the components the by-kind cases name.
var byKindShared = []string{"A: {type: object, properties: {a: {type: string}}}"}

// TestUnionBesideRest_ARestDistributesByKind holds that a body beside a union
// of an object and another kind splits by kind, in every spelling: the object
// branch's variant composes the body's object keywords over the branch, a
// string branch's is a Scalar over the branch holding the body's string
// bounds, a branch no body keyword applies to is the branch's own node, and a
// branch admitting two kinds is the Union of its kinds, each holding the
// body's keywords of its kind (GitHub #2046).
func TestUnionBesideRest_ARestDistributesByKind(t *testing.T) {
	t.Parallel()
	const members = "properties: {c: {type: string}}, minProperties: 1"
	ref := "{$ref: '#/components/schemas/A'}"
	rows := openapitest.Rows(map[string][2]string{
		"Split":    {members + ", minLength: 2", "oneOf: [" + ref + ", {type: string}]"},
		"OwnNode":  {members, "oneOf: [" + ref + ", {type: integer}]"},
		"TwoKinds": {members + ", minLength: 2", "oneOf: [" + ref + ", {type: [string, integer]}]"},
	})
	readings := compileSpellingRows(t, byKindShared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	view := func(row string) restView { return readings[false][row]["Flat"]["component"].View }

	for _, row := range []string{"Split", "OwnNode", "TwoKinds"} {
		require.Equal(t, ir.KindUnion, view(row).Kind, row)
		require.Len(t, view(row).Variants, 2, row)
		object := view(row).Variants[0]
		assert.Equal(t, ir.KindModel, object.Kind, "%s: the object branch composes the body", row)
		require.NotNil(t, object.Base, row)
		assert.Equal(t, "component A", object.Base.Ref, row)
		assert.Equal(t, []string{"c"}, object.Properties, row)
		assert.Contains(t, object.Constraints, `"minProperties":1`, row)
		assert.NotContains(t, object.Constraints, "minLength", "%s: no string bound on the object", row)
		assert.Empty(t, view(row).Kept, "%s: nothing is kept", row)
	}
	text := view("Split").Variants[1]
	assert.Equal(t, ir.KindScalar, text.Kind, "the string branch is a Scalar")
	require.NotNil(t, text.Base)
	assert.Equal(t, "string", text.Base.Ref)
	assert.Contains(t, text.Constraints, `"minLength":2`)
	assert.NotContains(t, text.Constraints, "minProps")

	assert.Equal(t, "integer", view("OwnNode").Variants[1].Ref, "no body keyword applies to an integer")

	kinds := view("TwoKinds").Variants[1]
	require.Equal(t, ir.KindUnion, kinds.Kind, "a type list is the Union of its kinds")
	require.Len(t, kinds.Variants, 2)
	assert.Contains(t, kinds.Variants[0].Constraints, `"minLength":2`, "the string kind holds the string bound")
	assert.Equal(t, "integer", kinds.Variants[1].Ref, "the integer kind holds nothing")
}
