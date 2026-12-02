// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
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

// beneathAVariant matches a pointer or an ID naming a place beneath a type
// list's variant, which addresses nothing the source writes.
var beneathAVariant = regexp.MustCompile(`/type/[0-9]+/`)

// TestTypeList_AVariantReadsItsSchemaWhereItIsWritten holds GitHub #1888's and
// #2103's reproductions to one reading: a variant's node sits at
// <pointer>/type/<i>, and what it reads of its schema is read where the schema
// writes it, in that schema's dialect: the nodes and properties beneath it,
// what it keeps and what it reports. No ID, pointer or finding in the document
// names a place beneath a variant, in either order of the components.
func TestTypeList_AVariantReadsItsSchemaWhereItIsWritten(t *testing.T) {
	t.Parallel()
	inBothOrders(t, typeListVariantSchemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		assert.Empty(t, placesBeneathAVariant(doc, diags), "nothing names a place beneath a variant")

		for _, name := range []string{"Obj", "Inf"} {
			variant := variantModel(t, doc, name)
			assert.Equal(t, []ir.PropertyID{"property/openapi/components/schemas/" + ir.PropertyID(name) + "/properties/a"},
				propertyIDs(variant), "%s: a property is the declaration where it is written", name)
			entry, kept := variant.Unmodeled["openapi:minProperties"]
			require.True(t, kept, "%s keeps the count past 64 bits", name)
			assert.Equal(t, "/components/schemas/"+name+"/minProperties", string(entry.Provenance.Pointer), name)
			assert.Equal(t, []string{diag.DegradedConstruct}, infoCodesAt(diags, "/components/schemas/"+name),
				"%s: the count is reported where it is written", name)
		}

		pet := variantModel(t, doc, "Pet")
		assert.Equal(t, []ir.PropertyID{"property/openapi/components/schemas/Pet/properties/kind", "property/openapi/components/schemas/Pet/properties/name"},
			propertyIDs(pet))
		cat := requireModelOf(t, doc, "Cat")
		require.NotNil(t, cat.Base)
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Pet/type/1"), cat.Base.Target, "a variant's own ID does not move")

		content := ir.TypeID("type/anonymous/components/schemas/Enc/contentSchema")
		scalar, ok := kindNode(t, doc, "type/anonymous/components/schemas/Enc/type/0").(*ir.Scalar)
		require.True(t, ok)
		require.NotNil(t, scalar.Encoding)
		require.NotNil(t, scalar.Encoding.Schema)
		assert.Equal(t, content, scalar.Encoding.Schema.Target, "the variant reads the content schema where it is written")
		reference, ok := kindNode(t, doc, componentID("R")).(*ir.Model)
		require.True(t, ok)
		require.NotNil(t, reference.Base)
		assert.Equal(t, content, reference.Base.Target, "the $ref to it reads the same node")

		tuple, ok := kindNode(t, doc, "type/anonymous/components/schemas/Listed/items").(*ir.Tuple)
		require.True(t, ok, "a draft 7 items list is a tuple where it is written")
		require.Len(t, tuple.ElementTypes, 1)

		for _, name := range []string{"VDep", "PDep"} {
			items := kindNode(t, doc, ir.TypeID("type/anonymous/components/schemas/"+name+"/items"))
			assert.Equal(t, ir.ReasonValidationOnly, items.Common().Unmodeled["openapi:dependencies"].Reason,
				"%s: a draft 7 dependencies is read in its own dialect", name)
			assert.Equal(t, []string{diag.ValidationOnlyKeyword}, codesAt(diags, "/components/schemas/"+name+"/items"), name)
		}
	})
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
			model, ok := kindNode(t, doc, id).(*ir.Model)
			require.True(t, ok, "%s is the object variant", id)
			require.Len(t, model.Properties, 1, id)
			assert.Equal(t, ir.PropertyID(declaration), model.Properties[0].ID, id)
			assert.Equal(t, "/components/schemas/X/allOf/0/properties/a", string(model.Properties[0].Provenance.Pointer), id)
		}
	})
}

// variantModel returns the object variant of the union the component named
// lowers to.
func variantModel(t *testing.T, doc *ir.Document, name string) *ir.Model {
	t.Helper()
	union, ok := kindNode(t, doc, componentID(name)).(*ir.Union)
	require.True(t, ok, "%s is a union", name)
	for _, variant := range union.Variants {
		if model, isModel := doc.Types[variant.Type.Target].(*ir.Model); isModel {
			return model
		}
	}
	require.Fail(t, "no object variant", name)
	return nil
}

// propertyIDs returns the IDs of a model's own properties, in order.
func propertyIDs(model *ir.Model) []ir.PropertyID {
	ids := make([]ir.PropertyID, 0, len(model.Properties))
	for _, property := range model.Properties {
		ids = append(ids, property.ID)
	}
	return ids
}

// placesBeneathAVariant lists every type ID, property ID and pointer, kept
// entry's pointer and finding's pointer in doc and diags naming a place beneath
// a variant. A variant's own pointer names the type list's entry, which the
// source writes.
func placesBeneathAVariant(doc *ir.Document, diags []ir.Diagnostic) []string {
	var out []string
	note := func(place string) {
		if beneathAVariant.MatchString(place) && !slices.Contains(out, place) {
			out = append(out, place)
		}
	}
	for id, td := range doc.Types {
		note(string(id))
		for _, entry := range td.Common().Unmodeled {
			note(string(entry.Provenance.Pointer))
		}
		if model, ok := td.(*ir.Model); ok {
			for _, property := range model.Properties {
				note(string(property.ID))
				note(string(property.Provenance.Pointer))
			}
		}
	}
	for _, diagnostic := range diags {
		note(string(diagnostic.Provenance.Pointer))
	}
	slices.Sort(out)
	return out
}
