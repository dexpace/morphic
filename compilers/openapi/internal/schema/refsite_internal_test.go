// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/ir"
)

// TestRefTypeRef_SaysWhyAnUnboundRefIsUnresolved pins the reasons refTypeRef
// gives for a $ref the bindings hold no answer of their own for: none for one
// they never read where nothing stopped the reading, why the table never read
// one past the merge bound, and none for one landing where the bindings hold
// no schema, as when building one failed, which the load phase reports.
func TestRefTypeRef_SaysWhyAnUnboundRefIsUnresolved(t *testing.T) {
	t.Parallel()
	message := func(t *testing.T, lowerer *Lowerer, jsonSchema *oas3.JSONSchema[oas3.Referenceable]) string {
		t.Helper()
		ref, diags := refTypeRef(lowerer.Ctx, lowerer.Types, lowerer.Ctx.Statements().Of(jsonSchema), "/components/schemas/A")
		assert.Equal(t, ir.TypeID("type/primitive/any"), ref.Target)
		require.Len(t, diags, 1)
		return diags[0].Message
	}

	loaded, _ := LoweredFor(t, openapitest.EmptySpec)
	assert.Equal(t, `unresolved $ref "#/x"`, message(t, loaded, oas3.NewJSONSchemaFromReference("#/x")))

	var deep strings.Builder
	deep.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\nx-c0: &c0 {$ref: '#/components/schemas/T'}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&deep, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	deep.WriteString("components:\n  schemas:\n    T: {type: string}\n    A: {<<: *c70}\n")
	past, _ := LoweredFor(t, deep.String())
	a, ok := past.Doc.Components.GetSchemas().Get("A")
	require.True(t, ok)
	assert.Equal(t, `unresolved $ref "#/components/schemas/T": it is past a `+"`<<`"+` merge chain deeper than `+
		"the 64 levels the compiler expands", message(t, past, a))

	unheld := unheldLowerer(t)
	a, ok = unheld.Doc.Components.GetSchemas().Get("A")
	require.True(t, ok)
	assert.Equal(t, `unresolved $ref "#/components/schemas/H/properties/p"`, message(t, unheld, a))
}

// TestResolvePointer_PromisesWhatItNames pins that a $ref never builds what it
// names: it takes the ID the target's pointer derives and promises the node,
// which Finish builds only where no lowering interned one, and a target it
// cannot hoist resolves to nothing.
func TestResolvePointer_PromisesWhatItNames(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	object := oas3.NewJSONSchemaFromSchema[oas3.Referenceable](
		&oas3.Schema{Type: oas3.NewTypeFromString(oas3.SchemaTypeObject)})

	id, ok := resolvePointer(lowerer.Ctx, lowerer.Types, deepPointer, Standalone(object))
	require.True(t, ok)
	assert.Equal(t, ids.DocumentIDNamespace{}.AnonymousType(deepPointer), id)
	_, built := lowerer.Types.Lookup(deepPointer)
	assert.False(t, built, "the reference builds nothing itself")

	_, finished := lowerer.Types.Finish(t.Context())
	assert.Empty(t, finished, "an object body hoists cleanly, and nothing is refused")
	seeded, built := lowerer.Types.Lookup(deepPointer)
	require.True(t, built, "Finish builds what no lowering interned")
	assert.Equal(t, id, seeded)

	_, ok = resolvePointer(lowerer.Ctx, lowerer.Types, deepPointer, nil)
	assert.False(t, ok, "a target the bindings hold no schema at cannot be hoisted")
}

func TestResolveSchemaRef_UnboundDeepRefDropped(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	// A same-file $ref to a deep pointer no binding read: no interned node and
	// nothing the bindings know it lands on, so the reference is dropped.
	jsonSchema := oas3.NewJSONSchemaFromReference("#" + deepPointer)

	_, ok := resolveSchemaRef(lowerer.Ctx, lowerer.Types, Standalone(jsonSchema))
	assert.False(t, ok, "an unresolved deep sub-schema $ref is dropped, not synthesized")
}

func TestHoistSubSchema_BodyInternsAtPointer(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	// An object body interns a node at the sub-schema's own pointer, so the
	// pointer-owns-a-node branch keeps that node rather than aliasing it.
	object := oas3.NewJSONSchemaFromSchema[oas3.Referenceable](
		&oas3.Schema{Type: oas3.NewTypeFromString(oas3.SchemaTypeObject)})

	assert.Empty(t, hoistSubSchema(lowerer.Ctx, lowerer.Types, Standalone(object), deepPointer), "an object body hoists cleanly")
	seeded, _ := lowerer.Types.Lookup(deepPointer)
	assert.Equal(t, ids.DocumentIDNamespace{}.AnonymousType(deepPointer), seeded)
	typeDef, ok := lowerer.Types.NodeAt(deepPointer)
	require.True(t, ok)
	assert.Equal(t, ir.KindModel, typeDef.Kind(), "the body's own node, not an alias over it")
}

// unheldLowerer is a lowerer over bindings that know where A's $ref lands but
// hold no schema there: only A was recorded.
func unheldLowerer(t *testing.T) *Lowerer {
	t.Helper()
	const spec = "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
		"    A: {$ref: '#/components/schemas/H/properties/p'}\n    H: {properties: {p: {type: object}}}\n"
	doc, _, err := soa.Unmarshal(t.Context(), strings.NewReader(spec))
	require.NoError(t, err)
	bd := typed.NewBuilder(reftable.Bind(t.Context(), doc.GetRootNode(), reftable.Config{Self: "spec.yaml"}))
	a, ok := doc.Components.GetSchemas().Get("A")
	require.True(t, ok)
	bd.Schema(a, reftable.DocumentPointer{Pointer: "/components/schemas/A"})
	return LowererOver(service.New(0, &load.LoadedOpenAPIDocument{Doc: doc, Bindings: bd.Bindings()}, service.Policy{}))
}

// TestRefSpelling_ASchemaWritingNoReferenceSpellsAnEmptyOne pins refSpelling's
// reading of a schema writing no reference, which no caller hands it: the
// empty $ref the model's reading of it gave.
func TestRefSpelling_ASchemaWritingNoReferenceSpellsAnEmptyOne(t *testing.T) {
	t.Parallel()
	keyword, ref := refSpelling(Standalone(oas3.NewJSONSchemaFromSchema[oas3.Referenceable](&oas3.Schema{})))
	assert.Equal(t, "$ref", keyword)
	assert.Empty(t, ref)
}
