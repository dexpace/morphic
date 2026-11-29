// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_ALoopBesideAnUntypedUnionComposesAsItsTwin holds a schema whose
// allOf names itself beside properties and a oneOf whose branches name no
// kind: the kinds beside a loop of references are read outside every union,
// so it composes itself as its twin without the oneOf does, marked as the
// kind-inference policy's reading, and keeps and reports no $ref.
func TestAllOf_ALoopBesideAnUntypedUnionComposesAsItsTwin(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Self:
      allOf: [{$ref: '#/components/schemas/Self'}]
      properties: {html: {type: string}, url: {type: string}}
      oneOf: [{required: [html], properties: {html: {type: string}}}, {required: [url]}]
    Bare:
      allOf: [{$ref: '#/components/schemas/Bare'}]
      properties: {html: {type: string}}
`))
	for _, name := range []string{"Self", "Bare"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID(name), model.Base.Target, "%s composes itself", name)
		assert.NotContains(t, model.Unmodeled, "openapi:$ref", name)
		assert.Equal(t, ir.Inferred("kind-inference"), model.Provenance.Inferred, name)
		assert.Empty(t, reportsAt(diags, "/components/schemas/"+name+"/allOf/0"), name)
	}
}

// TestAllOf_ATypeNoDialectDefinesLowersAsItsFlatTwin holds a `type` word no
// dialect defines, which load reports and a schema writing it alone lowers to
// a Scalar over string: written on an allOf entry, alone or not, or beside the
// allOf, it admits that string, so the conjunction lowers as its flat twin
// does, and beside an object it shares no value with it, as a string does.
func TestAllOf_ATypeNoDialectDefinesLowersAsItsFlatTwin(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Obj: {type: object, properties: {a: {type: string}}}
    Flat: {type: file, description: d}
    Entry: {allOf: [{type: file}, {description: d}]}
    Alone: {allOf: [{type: file}], description: d}
    Beside: {allOf: [{description: d}], type: file}
    Apart: {type: widget, allOf: [{$ref: '#/components/schemas/Obj'}]}
`))
	flat, ok := typeByName(doc, "Flat").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "Flat"))
	for _, name := range []string{"Entry", "Alone", "Beside"} {
		scalar, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Equal(t, flat.Base, scalar.Base, name)
		assert.Equal(t, "d", scalar.Docs.Description, name)
		assert.Empty(t, scalar.Unmodeled, name)
	}
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Apart"}, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
}
