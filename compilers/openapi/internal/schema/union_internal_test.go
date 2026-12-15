// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// TestNullBranch_NoSchemaIsNoNullBranch covers the guard's own contract: no
// branch, and an either holding no schema, which no lowering reaches as a
// branch, are no union's null.
func TestNullBranch_NoSchemaIsNoNullBranch(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	assert.False(t, nullBranch(lowerer.Ctx, nil), "no branch is no null")
	assert.False(t, nullBranch(lowerer.Ctx, Standalone(openapitest.EmptyEitherSchema())), "empty either is not a null schema")
}

// TestAllNullUnion_NoBranchesFalse covers the guard's own contract rather than
// its one caller: lowerOneOfAnyOf never reaches allNullUnion without a
// non-empty oneOf or anyOf, so a schema declaring neither is a case only a
// direct call can drive.
func TestAllNullUnion_NoBranchesFalse(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	empty := StandaloneSchema(&oas3.Schema{})
	assert.False(t, allNullUnion(lowerer.Ctx, empty, empty), "no oneOf/anyOf branches admits nothing to be null-only")
}

// TestKeywordsBranchesRestate_NoBranchesRestateNothing covers the guard's own
// contract rather than its callers', which ask only of a schema writing a
// union: over no branches, "every branch says it" holds of each keyword the
// schema writes, which a reader consuming what the branches say would then
// drop.
func TestKeywordsBranchesRestate_NoBranchesRestateNothing(t *testing.T) {
	t.Parallel()
	jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader("{type: string, format: uuid, enum: [a]}"), jsonSchema)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	schema := StandaloneSchema(jsonSchema.GetSchema())
	assert.Empty(t, keywordsBranchesRestate(lowerer.Ctx, schema, schema), "no branch says a keyword the schema writes")
}

// TestKeepNullOnlyUnion_NothingToKeep covers a node whose
// schema declares neither oneOf nor anyOf: keepBranchSets keeps nothing,
// so nothing announces a keeping that never happened. lowerNullOnlyUnion never
// reaches this — its caller always has one of the two — so only a direct call
// drives it, the same way TestAllNullUnion_NoBranchesFalse drives its sibling
// guard.
func TestKeepNullOnlyUnion_NothingToKeep(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	var unmodeled ir.Unmodeled
	reports := keepNullOnlyUnion(lowerer.Ctx, &unmodeled, StandaloneSchema(&oas3.Schema{}), StandaloneSchema(&oas3.Schema{}), "/components/schemas/S")
	assert.Empty(t, reports, "nothing was kept, so nothing is announced")
	assert.Empty(t, unmodeled)
}

// TestComposeMixin_NeedsAModel drives the state its callers cannot produce, a
// routed subtype whose build made a node of another kind, which has no Mixins
// to compose the union into, and the position composing none.
func TestComposeMixin_NeedsAModel(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	scalar := &ir.Scalar{ID: "type/anonymous/scalar"}

	assert.Empty(t, composeMixin(lowerer.Ctx, lowerer.Types, 0, scalar, nil, "/p"), "no union to compose")
	assertInternalInvariant(t, composeMixin(lowerer.Ctx, lowerer.Types, 0, scalar, &loweredUnionSite{holder: &statement.Schema{}, pointer: "/p"}, "/p"))
}

// TestLowerSubtypeUnion_NeedsItsAllOf drives the state a routed subtype never
// reaches, as a discriminator routes to a schema through the allOf naming its
// ancestor: one choosing no allOf lowers, and composes no union.
func TestLowerSubtypeUnion_NeedsItsAllOf(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	schema := &statement.Schema{}
	_, diags := lowerSubtypeUnion(lowerer.Ctx, lowerer.Types, TopLevelDepth, schema, loweredUnionSite{holder: schema, pointer: "/components/schemas/S"}, "/components/schemas/S")
	assertInternalInvariant(t, diags)
}
