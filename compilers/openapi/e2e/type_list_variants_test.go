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

// draft07Items is the items of a type list's array variant, a draft 7 resource
// of its own, named by its $id's last segment.
func draft07Items(name, body string) string {
	return "items: {$id: 'https://example.com/" + name + "', $schema: 'http://json-schema.org/draft-07/schema#', " + body + "}"
}

// typeListVariantSchemas are GitHub #1888's and #2103's reproductions: a type
// list's object, scalar and array variants, one a kind inference infers, one a
// subtype composes, and one a $ref to its entry reads beside its own.
var typeListVariantSchemas = []string{
	"Obj: {type: [string, object], properties: {a: {type: string}}, minProperties: 99999999999999999999}",
	"Enc: {type: [string, integer], format: x-mine, contentSchema: {type: object, properties: {a: {type: string}}}, contentMediaType: application/json}",
	"R: {$ref: '#/components/schemas/Enc/contentSchema'}",
	"Inf: {items: {type: string}, properties: {a: {type: string}}, minProperties: 99999999999999999999}",
	"Cat: {allOf: [{$ref: '#/components/schemas/Pet'}, {type: object, properties: {meow: {type: boolean}}}]}",
	"Pet: {type: [string, 'null', object], properties: {kind: {type: string}, name: {type: string}}, required: [kind], " +
		"discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}}",
	"Listed: {type: [string, array], " + draft07Items("a", "type: array, items: [{type: string}]") + "}",
	"VDep: {type: [string, array], " + draft07Items("vd", "type: object, properties: {a: {type: string}}, dependencies: {a: [b]}") + "}",
	"PDep: {type: array, " + draft07Items("pd", "type: object, properties: {a: {type: string}}, dependencies: {a: [b]}") + "}",
	"X: {allOf: [{type: [string, object], properties: {a: {type: string}}, minLength: 2}], description: d}",
	"RX: {$ref: '#/components/schemas/X/allOf/0'}",
}

// TestTypeList_TwoVariantsOfOneSchemaShareItsDeclarations holds two variants
// reading one schema object, a type list on an allOf entry and a $ref to that
// entry, to one declaration: each model holds the property the schema writes,
// under the one ID its written pointer names, as a model and its entry's
// model share one at the base.
func TestTypeList_TwoVariantsOfOneSchemaShareItsDeclarations(t *testing.T) {
	t.Parallel()
	inBothOrders(t, typeListVariantSchemas, func(t *testing.T, schemas []string) {
		doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		const declaration = "property/openapi/components/schemas/X/allOf/0/properties/a"
		for _, id := range []ir.TypeID{"type/anonymous/components/schemas/X/type/1", "type/anonymous/components/schemas/X/allOf/0/type/1"} {
			model := openapitest.RequireKind[*ir.Model](t, kindNode(t, doc, id), "%s is the object variant", id)
			require.Len(t, model.Properties, 1, id)
			assert.Equal(t, ir.PropertyID(declaration), model.Properties[0].ID, id)
			assert.Equal(t, "/components/schemas/X/allOf/0/properties/a", string(model.Properties[0].Provenance.Pointer), id)
		}
	})
}
