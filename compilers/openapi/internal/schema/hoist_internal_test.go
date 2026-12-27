// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strconv"
	"strings"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaname"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/ir"
)

// TestCommonFor_NamesOnlyAComponent pins the split every hoisted node carries.
// A top-level component schema is named from the source; any deeper position is
// anonymous and carries only the hint its coordinate names it by. Getting this backwards
// gives an emitter a name to render where the source declared none, or drops the
// one it did declare.
func TestCommonFor_NamesOnlyAComponent(t *testing.T) {
	t.Parallel()
	serviceContext := servicectx.New(2, &load.Document{Doc: &soa.OpenAPI{}}, servicectx.Policy{})

	named := commonFor(serviceContext.Context, "type/x", "/components/schemas/User")
	assert.False(t, named.Anonymous, "a component schema is a declaration")
	assert.Equal(t, "User", named.Name.Source)
	assert.Equal(t, "user", named.Name.Canonical, "the framework supplies the neutral words")
	assert.Empty(t, named.Name.Hint, "a named node needs no hint")

	anonymous := commonFor(serviceContext.Context, "type/y", "/components/schemas/User/properties/id")
	assert.True(t, anonymous.Anonymous, "an inline position declares no name")
	assert.Empty(t, anonymous.Name.Source)
	assert.Equal(t, "id", anonymous.Name.Hint, "only the hint survives: the property's key")
}

// TestCommonFor_StampsTheDeclaringPointer pins that the node records where it
// was written, with the compile's own source index — the pair every consumer
// traces a type back through.
func TestCommonFor_StampsTheDeclaringPointer(t *testing.T) {
	t.Parallel()
	serviceContext := servicectx.New(5, &load.Document{Doc: &soa.OpenAPI{}}, servicectx.Policy{})
	got := commonFor(serviceContext.Context, "type/x", "/components/schemas/User")

	assert.Equal(t, ir.TypeID("type/x"), got.ID)
	assert.Equal(t, ir.Provenance{Source: 5, Pointer: "/components/schemas/User"}, got.Provenance)
}

// TestInternNode_DerivesTheIDAndInternsOnce pins the single hoisting entry
// point: the ID comes from the pointer, and a pointer visited twice yields the
// same node rather than a second one. Re-entering build is what a recursive
// schema would do forever.
func TestInternNode_DerivesTheIDAndInternsOnce(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	types := compilerkit.NewTypeInterner()
	const at = "/components/schemas/User"

	var built int
	build := func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		built++
		return &ir.Model{TypeCommon: common}, 0
	}

	first := internNode(serviceContext.Context, types, at, build)
	second := internNode(serviceContext.Context, types, at, build)

	assert.Equal(t, ids.DocNamespace{}.ForPointer(at), first.id, "the ID is derived from the pointer")
	assert.Equal(t, first.id, second.id, "a second visit returns the interned ID")
	assert.Equal(t, 1, built, "and does not build the node again")

	typeDef, ok := types.Node(first.id)
	require.True(t, ok, "the node is registered under the ID it returned")
	assert.Equal(t, first.id, typeDef.Common().ID, "and carries that same ID")
}

// TestInternNode_FinishesTheNodeBeforeAnyOtherLoweringReadsIt pins that
// internNode returns the node it built in hand on the first visit, with what
// its build read and whether it closes after composition, and nil on every
// later visit, so frames finish the node as the stack unwinds and a later
// visit writes nothing. That no other lowering reads the node before then is
// held by TestRegistryReads_HeldToTheBaseline (internal/archtest): this
// package's one read of the registry returns an ID, never a node.
func TestInternNode_FinishesTheNodeBeforeAnyOtherLoweringReadsIt(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	types := compilerkit.NewTypeInterner()
	const at = "/components/schemas/User"

	build := func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		return &ir.Model{TypeCommon: common, AdditionalPropertiesMode: ir.AdditionalClosedAfterComposition}, keyBit("properties")
	}
	first := internNode(serviceContext.Context, types, at, build)
	second := internNode(serviceContext.Context, types, at, build)

	require.NotNil(t, first.node, "the visit building the node gets it in hand to finish")
	assert.Equal(t, keyBit("properties"), first.read)
	assert.True(t, first.closesAfterComposition)
	assert.Nil(t, second.node, "a revisit finds the node built and writes nothing")
	assert.Equal(t, first.id, second.id)
	typeDef, ok := types.Node(first.id)
	require.True(t, ok)
	assert.Same(t, typeDef, first.node, "the node in hand is the node stored")
}

// TestUnionVariant_StopsAtTheHopCap pins schemaname.MaxHops through a compile.
// Each branch holds a $ref to the next and the last to T. A variant naming the
// first branch is named after T while T is within the cap, and keeps its own
// name once it is not. The node that variant holds is T's, so past the cap the
// two are named apart, as the cap's doc says.
func TestUnionVariant_StopsAtTheHopCap(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name     string
		branches int
		variant  string
	}{
		{"T within reach", schemaname.MaxHops - 1, "t"},
		{"T one hop past the cap", schemaname.MaxHops, "variant_0"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var spec strings.Builder
			spec.WriteString("    Choice: {oneOf: [{$ref: '#/components/schemas/S0/oneOf/0'}, {type: integer}]}\n")
			for i := range testCase.branches {
				next := "#/components/schemas/T"
				if i+1 < testCase.branches {
					next = "#/components/schemas/S" + strconv.Itoa(i+1) + "/oneOf/0"
				}
				spec.WriteString("    S" + strconv.Itoa(i) + ": {oneOf: [{$ref: '" + next + "'}, {type: integer}]}\n")
			}
			spec.WriteString("    T: {type: object, properties: {t: {type: string}}}\n")
			doc, diags := LowerSpec(t, openapitest.ComponentSpec(spec.String()))
			openapitest.RequireNoErrorDiags(t, diags)

			choice, ok := doc.Types[ids.DocNamespace{}.ForPointer(jsonpointer.Append("", "components", "schemas", "Choice"))].(*ir.Union)
			require.True(t, ok, "Choice should be a union")
			variant := choice.Variants[0]
			assert.Equal(t, testCase.variant, variant.Name.Hint)
			node, ok := doc.Types[variant.Type.Target]
			require.True(t, ok, "the variant's target %s is interned", variant.Type.Target)
			assert.Equal(t, "t", node.Common().Name.Hint, "the node the variant holds reaches T either way")
		})
	}
}

// TestMarkKindInferred_CombinesWhatTheNodeNames pins that the kind-inference
// marker adds to what a node's provenance already names, once however often it
// is written.
func TestMarkKindInferred_CombinesWhatTheNodeNames(t *testing.T) {
	t.Parallel()
	node := &ir.Model{Provenance: ir.Provenance{Inferred: schemactx.NullableInferenceHeuristic}}
	markKindInferred(node)
	markKindInferred(node)
	assert.Equal(t, ir.JoinInferred(schemactx.NullableInferenceHeuristic, schemactx.KindInferenceHeuristic),
		node.Provenance.Inferred)
}
