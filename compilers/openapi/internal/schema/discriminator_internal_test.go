// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

func TestPropertyIDByName_NotFound(t *testing.T) {
	t.Parallel()
	model := &ir.Model{Properties: []ir.Property{{ID: "p1", Name: ir.Naming{Source: "a"}}}}
	_, ok := propertyIDByName(model, "missing")
	assert.False(t, ok)
	id, ok := propertyIDByName(model, "a")
	assert.True(t, ok)
	assert.Equal(t, ir.PropertyID("p1"), id)
}

// TestDiscriminatorMapping_DefsValueNamesItsOwnInternedSibling drives the
// success path end to end: Pet's discriminator mapping values are
// "#/$defs/..." pointers naming Pet's own sibling definitions — the same
// definitions its oneOf branches name — so the mapping and the oneOf branch it
// tags promise the same pointer-derived ID, one node is built for both, and
// each tag keeps its own shape (GitHub #557).
func TestDiscriminatorMapping_DefsValueNamesItsOwnInternedSibling(t *testing.T) {
	t.Parallel()
	doc, diags := LowerSpec(t, openapitest.ComponentSpec(defsSiblingMappingSchemas))
	for _, diagnostic := range diags {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, "unexpected error diagnostic: %+v", diagnostic)
	}

	petID := ids.DocNamespace{}.NamedType(jsonpointer.Append("", "components", "schemas", "Pet"))
	union := openapitest.RequireKind[*ir.Union](t, doc.Types[petID], "a discriminated oneOf lowers to a Union")
	require.NotNil(t, union.Discriminator)

	catID := openapitest.RequireEntry(t, union.Discriminator.Mapping, "cat")
	dogID := openapitest.RequireEntry(t, union.Discriminator.Mapping, "dog")
	assert.NotEqual(t, catID, dogID, "each mapping value names its own definition, not a shared one")

	catModel := openapitest.RequireKind[*ir.Model](t, doc.Types[catID])
	_, hasMeow := propertyIDByName(catModel, "meow")
	assert.True(t, hasMeow, "cat's own property, not dog's")

	dogModel := openapitest.RequireKind[*ir.Model](t, doc.Types[dogID])
	_, hasBark := propertyIDByName(dogModel, "bark")
	assert.True(t, hasBark, "dog's own property, not cat's")

	require.Len(t, union.Variants, 2)
	variantTargets := []ir.TypeID{union.Variants[0].Type.Target, union.Variants[1].Type.Target}
	assert.Contains(t, variantTargets, catID, "the mapping names the node its oneOf branch names")
	assert.Contains(t, variantTargets, dogID)
}

// TestDiscriminatorMapping_DefsValueNothingInternedIsHoistedAtItsOwnPosition
// pins how a "#/$defs/..." mapping value resolves when its definition is not
// interned yet: hoisted where it is written, as any mapping to a sub-schema is
// (GitHub #530), not at the document-rooted /$defs/cat the value spells, which
// this document does not hold (GitHub #557, #910). Each component's tag names
// its own definition, a subtype of it, beside the route its own name gives,
// in either declaration order.
func TestDiscriminatorMapping_DefsValueNothingInternedIsHoistedAtItsOwnPosition(t *testing.T) {
	t.Parallel()
	for name, blocks := range map[string]string{
		"Pet declared first": defsMappingPet + defsMappingToy,
		"Toy declared first": defsMappingToy + defsMappingPet,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := LowerSpec(t, openapitest.ComponentSpec(blocks))
			openapitest.RequireNoErrorDiags(t, diags)

			for _, owner := range []string{"Pet", "Toy"} {
				model := openapitest.RequireKind[*ir.Model](t, doc.Types[ids.DocNamespace{}.NamedType(jsonpointer.Append("", "components", "schemas", owner))],
					owner)
				require.NotNil(t, model.Discriminator, owner)

				want := ids.DocNamespace{}.ForPointer(jsonpointer.Append("", "components", "schemas", owner, "$defs", "cat"))
				ownerID := ids.DocNamespace{}.NamedType(jsonpointer.Append("", "components", "schemas", owner))
				assert.Equal(t, map[string]ir.TypeID{"cat": want, owner: ownerID}, model.Discriminator.Mapping, owner)
				_, interned := doc.Types[want]
				assert.True(t, interned, "%s's definition is interned where it is written", owner)
			}
		})
	}
}

// TestModelRouteSettlement_ReportsWhatItCannotSettle pins that a stored
// discriminator whose model the registry does not hold as the store does, or
// which lost its discriminator, is announced rather than skipped: its routes
// would otherwise be settled nowhere, unremarked. A nil map is no settled one.
func TestModelRouteSettlement_ReportsWhatItCannotSettle(t *testing.T) {
	t.Parallel()
	ghostModel := &ir.Model{ID: "type/ghost"}
	for name, reg := range map[string]ir.TypeRegistry{
		"model missing":          {"type/other": &ir.Model{ID: "type/other"}},
		"another model":          {"type/ghost": &ir.Model{ID: "type/ghost", Discriminator: &ir.Discriminator{PropertyName: "k"}}},
		"no model":               {"type/ghost": &ir.Scalar{ID: "type/ghost"}},
		"nil map":                {"type/ghost": (*ir.Map)(nil)},
		"the discriminator gone": {"type/ghost": ghostModel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
			stored := &storedDiscriminator{loweringContext: serviceContext.Context, model: ghostModel, pointer: "/components/schemas/Ghost",
				discriminator: &schemaast.Discriminator{PropertyName: "k"}}

			diags, asMap := stored.settle(t.Context(), irfacts.New(&ir.Document{Types: reg}), reg, ir.NewAliasChainIndex(reg.Lookup))

			assert.Nil(t, asMap)
			require.Len(t, diags, 1)
			assert.Equal(t, diag.InternalInvariant, diags[0].Code)
			assert.Equal(t, ir.SeverityError, diags[0].Severity)
		})
	}
}

// TestModelRouteSettlement_AsksTheContextBetweenModels pins that the run's one
// settlement of model discriminators asks its context before each model, so a
// cancelled run settles none: each model keeps the entry routing to no subtype
// typed, reported nowhere.
func TestModelRouteSettlement_AsksTheContextBetweenModels(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	reg := ir.TypeRegistry{"type/other": &ir.Model{ID: "type/other"}}
	store := &modelDiscriminators{stored: map[ir.TypeID]*storedDiscriminator{}}
	for _, id := range []ir.TypeID{"type/a", "type/b"} {
		model := &ir.Model{ID: id, Discriminator: &ir.Discriminator{PropertyName: "k", Mapping: map[string]ir.TypeID{"o": "type/other"}}}
		reg[id] = model
		store.stored[id] = &storedDiscriminator{loweringContext: serviceContext.Context, model: model, pointer: "/components/schemas/" + jsontext.Pointer(id),
			discriminator: &schemaast.Discriminator{PropertyName: "k", Mapping: []schemaast.MappingEntry{{Value: "o", Target: "Other"}}}}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	assert.Empty(t, modelRouteSettlement{loweringContext: serviceContext.Context, store: store}.Apply(ctx, reg, ir.NewAliasChainIndex(reg.Lookup)))
	for _, id := range []ir.TypeID{"type/a", "type/b"} {
		assert.Equal(t, map[string]ir.TypeID{"o": "type/other"}, reg[id].(*ir.Model).Discriminator.Mapping, "%s is not settled", id)
	}
}

// TestModelDiscriminators_ForgetsOnlyTheNodeItWasHanded pins forget: a model
// a dry run built and discarded drops out of the store, and one that only
// shares its ID, the node the registry holds, stays.
func TestModelDiscriminators_ForgetsOnlyTheNodeItWasHanded(t *testing.T) {
	t.Parallel()
	held := &ir.Model{ID: "type/pet"}
	store := &modelDiscriminators{stored: map[ir.TypeID]*storedDiscriminator{"type/pet": {model: held}}}
	store.forget(&ir.Model{ID: "type/pet"})
	assert.Contains(t, store.stored, ir.TypeID("type/pet"), "another node of the ID leaves it held")
	store.forget(held)
	assert.NotContains(t, store.stored, ir.TypeID("type/pet"), "the node it was handed is forgotten")
}

// TestModelRouteSettlement_LeavesASettledMapAlone pins a model a settlement
// already swapped for its Map: nothing is left to settle, and nothing is
// reported.
func TestModelRouteSettlement_LeavesASettledMapAlone(t *testing.T) {
	t.Parallel()
	mt := &ir.Map{ID: "type/pet", Value: ir.TypeRef{Target: "type/primitive/string"}}
	reg := ir.TypeRegistry{"type/pet": mt}
	serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
	stored := &storedDiscriminator{loweringContext: serviceContext.Context, model: &ir.Model{ID: "type/pet"}, pointer: "/components/schemas/Pet",
		discriminator: &schemaast.Discriminator{PropertyName: "k"}}

	diags, asMap := stored.settle(t.Context(), irfacts.New(&ir.Document{Types: reg}), reg, ir.NewAliasChainIndex(reg.Lookup))
	assert.Empty(t, diags)
	assert.Nil(t, asMap, "nothing is swapped again")
	assert.Same(t, mt, reg["type/pet"], "the map is left in place")
}

// petDiscriminator returns the discriminator the component schema Pet holds
// in lowerer's document.
func petDiscriminator(t *testing.T, lowerer *Lowerer) *schemaast.Discriminator {
	t.Helper()
	jsonSchema, ok := lowerer.Doc.Components.GetSchemas().Get("Pet")
	require.True(t, ok)
	discriminator := (lowerer.Ctx.Statements().Of(jsonSchema).Schema).Discriminator()
	require.NotNil(t, discriminator)
	return discriminator
}

// defsSiblingMappingSchemas is the discriminator-mapping shape of GitHub #557:
// Pet's own discriminator maps each tag to a "#/$defs/..." pointer naming its
// own sibling definition, the same one its oneOf branch for that tag already
// $refs.
const defsSiblingMappingSchemas = `    Pet:
      oneOf: [{$ref: "#/$defs/cat"}, {$ref: "#/$defs/dog"}]
      discriminator: {propertyName: kind, mapping: {cat: "#/$defs/cat", dog: "#/$defs/dog"}}
      $defs:
        cat: {type: object, required: [kind], properties: {kind: {type: string}, meow: {type: string}}}
        dog: {type: object, required: [kind], properties: {kind: {type: string}, bark: {type: string}}}
`

// defsMappingPet and defsMappingToy each map a tag to a "#/$defs/cat" definition
// that nothing else in the schema references, so no oneOf branch has interned
// it when the mapping asks, each definition a subtype of its owner. They spell
// the same pointer for different definitions, GitHub #557's shape.
const (
	defsMappingPet = `    Pet:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind, mapping: {cat: "#/$defs/cat"}}
      $defs:
        cat: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {meow: {type: string}}}
`
	defsMappingToy = `    Toy:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind, mapping: {cat: "#/$defs/cat"}}
      $defs:
        cat: {allOf: [{$ref: '#/components/schemas/Toy'}], type: object, properties: {squeak: {type: string}}}
`
)
