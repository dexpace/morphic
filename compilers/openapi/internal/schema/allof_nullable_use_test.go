// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_ANullableSayingNothingLeavesTheUseOfOneRef holds an allOf of one
// $ref beside a 3.0 `nullable`, at a property and at items, to what the null
// answer reads it as: `false` says nothing, nor does a `true` the
// nullable-inference policy widens nothing by, an entry beside the $ref
// writing structure, so each position is the $ref alone, no Model of its own
// there. A `true` the policy widens the lone $ref by says that null: the
// property's carrier holds it on the use, and items compose a node of their
// own, each use admitting the null.
func TestAllOf_ANullableSayingNothingLeavesTheUseOfOneRef(t *testing.T) {
	t.Parallel()
	const obj = "{$ref: '#/components/schemas/Obj'}"
	for name, testCase := range map[string]struct {
		schema          string
		itemsAlone, nul bool
	}{
		"false":        {"{allOf: [" + obj + "], nullable: false}", true, false},
		"says nothing": {"{allOf: [{type: object, properties: {a: {type: string}}, nullable: true}, " + obj + "]}", true, false},
		"widened":      {"{allOf: [" + obj + "], nullable: true}", false, true},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.0.3", `    Obj: {type: object, properties: {a: {type: string}}}
    H: {type: object, properties: {p: `+testCase.schema+`}}
    L: {type: array, items: `+testCase.schema+`}
`))
		openapitest.RequireNoErrorDiags(t, diags)
		holder, ok := typeByName(doc, "H").(*ir.Model)
		require.True(t, ok, name)
		list, ok := typeByName(doc, "L").(*ir.List)
		require.True(t, ok, name)
		property := openapitest.PropertiesByWire(holder.Properties)["p"].Type
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Obj"), property.Target, "%s at the property", name)
		assert.Equal(t, testCase.itemsAlone, list.ElementType.Target == "type/openapi/components/schemas/Obj", "%s at items: %v", name, list.ElementType.Target)
		assert.Equal(t, testCase.nul, property.Nullable, "%s at the property", name)
		assert.Equal(t, testCase.nul, list.ElementType.Nullable, "%s at items", name)
	}
}
