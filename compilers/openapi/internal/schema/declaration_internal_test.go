// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestDeclarationOn_WritesTheDeclarationOnTheNodeInHand pins the finishing of
// a position's node: its annotations wherever it sits, and what binds a use
// only where the node is its home, a carrier keeping that itself. A schema that
// is no object writes nothing, and its node promotes nothing it holds.
func TestDeclarationOn_WritesTheDeclarationOnTheNodeInHand(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	target := ir.TypeRef{Target: lowerer.Ctx.IDs().ForPointer(at)}

	carried := &ir.Model{ID: target.Target}
	carriedBuilt := &builtPosition{node: carried, id: target.Target}
	assert.Empty(t, declarationOn(lowerer.Ctx, schema, target, at, annotation.OwnerUseSite, carriedBuilt))
	assert.Empty(t, settleNode(lowerer.Ctx, schema, target, at, carriedBuilt))
	assert.Equal(t, "kept", carried.Docs.Description, "a carrier's node takes the annotations")
	assert.NotContains(t, carried.Unmodeled, "openapi:readOnly", "and no use-bound keyword, which the carrier holds")

	owned := &ir.Model{ID: target.Target}
	ownedBuilt := &builtPosition{node: owned, id: target.Target}
	assert.NotEmpty(t, append(declarationOn(lowerer.Ctx, schema, target, at, annotation.OwnerTypeNode, ownedBuilt),
		settleNode(lowerer.Ctx, schema, target, at, ownedBuilt)...), "what it keeps is reported")
	assert.Equal(t, "kept", owned.Docs.Description)
	assert.Contains(t, owned.Unmodeled, "openapi:readOnly", "the node it is home to keeps the use-bound keyword")

	none := &ir.Model{ID: target.Target}
	assert.Empty(t, declarationOn(lowerer.Ctx, &schemaast.Schema{Form: schemaast.FormTrue}, target, at,
		annotation.OwnerTypeNode, &builtPosition{node: none, id: target.Target}))
	assert.Equal(t, &ir.Model{ID: target.Target}, none, "a schema that is no object writes nothing")

	sensitive := ir.Unmodeled{"openapi:x-sensitive": {Value: ir.RawValue("true"), Reason: ir.ReasonVendorExtension}}
	unstated := &ir.Model{ID: target.Target}
	unstated.Unmodeled = sensitive
	assert.Empty(t, settleNode(lowerer.Ctx, &schemaast.Schema{Form: schemaast.FormTrue}, target, at,
		&builtPosition{node: unstated, id: target.Target}))
	assert.False(t, unstated.Sensitive, "a schema that is no object promotes nothing")
}

// TestHomeDeclaration_HoistsAHomeFinishedWithTheDeclaration pins the alias a
// declaration needing a node of its own takes over a target it does not own:
// built once, the declaration written on it, and returned in hand for outer
// frames to finish. A $ref site, its one caller lowering a reference, writes
// nothing beside it to need one, so no source reaches this.
func TestHomeDeclaration_HoistsAHomeFinishedWithTheDeclaration(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	built, ref, diags := homeDeclaration(lowerer.Ctx, lowerer.Types, schema, lowerer.Types.PrimitiveRef(ir.PrimitiveString), at, annotation.OwnerTypeNode, false)

	assert.Equal(t, lowerer.Ctx.IDs().ForPointer(at), ref.Target, "the position resolves to its own alias")
	assert.NotEmpty(t, diags, "what the alias keeps is reported")
	typeDef, ok := lowerer.Types.Node(ref.Target)
	require.True(t, ok)
	assert.Equal(t, "kept", typeDef.Common().Docs.Description, "the declaration is written on the alias")
	assert.Contains(t, typeDef.Common().Unmodeled, "openapi:readOnly")
	assert.Same(t, typeDef, built.node, "the built node is returned in hand for outer frames")
}

// TestLowerSchemaNode_ALaterVisitWritesNothing pins that only the visit
// building a position's node finishes it: a second lowering of the position
// resolves to the node the first built and keeps nothing on it a second time.
func TestLowerSchemaNode_ALaterVisitWritesNothing(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	schemaStatement := lowerer.Ctx.Statements().Read(schema)
	first, firstDiags := LowerTypeRef(lowerer.Ctx, lowerer.Types, TopLevelDepth, schemaStatement, at)
	require.NotEmpty(t, firstDiags, "the first visit keeps readOnly and reports it")
	typeDef, ok := lowerer.Types.Node(first.Target)
	require.True(t, ok, "the first visit built S")
	before := maps.Clone(typeDef.Common().Unmodeled)

	ref, diags := LowerTypeRef(lowerer.Ctx, lowerer.Types, TopLevelDepth, schemaStatement, at)

	assert.Equal(t, first.Target, ref.Target, "the position resolves to the node the first visit built")
	assert.Empty(t, diags, "and reports nothing again")
	assert.Equal(t, before, typeDef.Common().Unmodeled, "nor keeps anything a second time")
}

// lowererDeclaringS returns a lowerer over a component S that declares a
// description and readOnly, with S's schema as the run reads it and its
// pointer, for driving a reader
// at S while its node is still being built and again once the build returns.
func lowererDeclaringS(t *testing.T) (*Lowerer, *schemaast.Schema, jsontext.Pointer) {
	t.Helper()
	lowerer, diags := LoweredFor(t, openapitest.ComponentSpec(
		"    S: {type: object, description: kept, readOnly: true}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	decl, ok := lowerer.Doc.Components.Schemas.Get("S")
	require.True(t, ok)
	return lowerer, lowerer.Ctx.Statements().Of(decl).Schema, "/components/schemas/S"
}
