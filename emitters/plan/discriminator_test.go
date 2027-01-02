// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// namedModel builds the model id under the source name name.
func namedModel(id ir.TypeID, name string) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) { model.Name = ir.NamingFor(name) })
}

// variantsOf builds a variant referencing each of ids.
func variantsOf(ids ...ir.TypeID) []ir.Variant {
	variants := make([]ir.Variant, 0, len(ids))
	for _, id := range ids {
		variants = append(variants, ir.Variant{Type: ir.TypeRef{Target: id}})
	}
	return variants
}

// variantDocument builds a document holding the union type/union, over the
// variants a case names, beside the types those variants can reference: two
// named models, a second model sharing the name Cat, an anonymous one, and an
// entry holding no model.
func variantDocument(union *ir.Union) *ir.Document {
	anonymous := irtest.ModelOf("type/anonymous", func(model *ir.Model) {
		model.Anonymous = true
		model.Name = ir.Naming{Hint: "inline_pet"}
	})
	doc := irtest.DocOf(
		namedModel("type/cat", "Cat"),
		namedModel("type/cat-twin", "Cat"),
		namedModel("type/dog", "Dog"),
		anonymous,
	)
	doc.Types["type/nil"] = (*ir.Model)(nil)
	union.ID = "type/union"
	union.WireTagged = true
	doc.Types[union.ID] = union
	return doc
}

// TestBuild_RoutesAUnionsDiscriminator holds the whole of a discriminated
// union's DiscriminatorFacts: a Mapping holding an entry is the routes, one
// holding none routes each variant by its type's source name (first in variant
// order), and DecodeOnlyRoutes are preserved beside it
// (docs/emitters/plan/types.md#a-discriminators-routes). Each row also runs
// with its variants reversed, giving the same facts but where wantReversed
// names those the other order gives.
func TestBuild_RoutesAUnionsDiscriminator(t *testing.T) {
	t.Parallel()
	index := 1
	tests := []struct {
		name  string
		union *ir.Union
		want  *plan.DiscriminatorFacts
	}{
		{"a mapping routing two tags to one variant, decode-only routes, and a default", &ir.Union{
			Variants: variantsOf("type/cat", "type/dog"),
			Discriminator: &ir.Discriminator{
				PropertyName:     "kind",
				Default:          "type/dog",
				Mapping:          map[string]ir.TypeID{"cat": "type/cat", "kitty": "type/cat", "dog": "type/dog"},
				DecodeOnlyRoutes: map[string]ir.TypeID{"Cat": "type/cat", "Dog": "type/dog"},
			},
		}, &plan.DiscriminatorFacts{
			Locator:          plan.DiscriminatorPropertyName,
			WireKey:          "kind",
			Default:          "type/dog",
			Mapping:          map[string]ir.TypeID{"cat": "type/cat", "kitty": "type/cat", "dog": "type/dog"},
			DecodeOnlyRoutes: map[string]ir.TypeID{"Cat": "type/cat", "Dog": "type/dog"},
		}},
		{"no mapping, over named variants", &ir.Union{
			Variants:      variantsOf("type/cat", "type/dog"),
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat", "Dog": "type/dog"},
		}},
		{"an empty mapping and empty decode-only routes", &ir.Union{
			Variants: variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{
				PropertyName:     "kind",
				Mapping:          map[string]ir.TypeID{},
				DecodeOnlyRoutes: map[string]ir.TypeID{},
			},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"no mapping, with decode-only routes preserved", &ir.Union{
			Variants: variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{
				PropertyName:     "kind",
				DecodeOnlyRoutes: map[string]ir.TypeID{"legacy": "type/cat"},
			},
		}, &plan.DiscriminatorFacts{
			Locator:          plan.DiscriminatorPropertyName,
			WireKey:          "kind",
			Mapping:          map[string]ir.TypeID{"Cat": "type/cat"},
			DecodeOnlyRoutes: map[string]ir.TypeID{"legacy": "type/cat"},
		}},
		{"no mapping, over an anonymous variant with a hint alone", &ir.Union{
			Variants:      variantsOf("type/anonymous", "type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"no mapping, over variants naming nothing, a missing type or no model", &ir.Union{
			Variants:      variantsOf("", "type/missing", "type/nil", "type/dog"),
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Mapping: map[string]ir.TypeID{"Dog": "type/dog"},
		}},
		{"no mapping, over anonymous variants alone", &ir.Union{
			Variants:      variantsOf("type/anonymous"),
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
		}, &plan.DiscriminatorFacts{Locator: plan.DiscriminatorPropertyName, WireKey: "kind"}},
		{"no mapping, over variants sharing a source name takes the first", &ir.Union{
			Variants:      variantsOf("type/cat-twin", "type/dog", "type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat-twin", "Dog": "type/dog"},
		}},
		{"a mapping leaving a variant out, which it routes nothing to", &ir.Union{
			Variants:      variantsOf("type/cat", "type/dog"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"kitty": "type/cat"}},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Mapping: map[string]ir.TypeID{"kitty": "type/cat"},
		}},
		{"a tag at a tuple element", &ir.Union{
			Variants:      variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{TupleElementIndex: &index},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorIndex, TupleElementIndex: &index, Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"an object envelope naming no value property", &ir.Union{
			Variants:      variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", Envelope: "object"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Envelope: "object", EnvelopeValueName: "value",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"an object envelope naming its value property", &ir.Union{
			Variants:      variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", Envelope: "object", EnvelopeValueName: "data"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Envelope: "object", EnvelopeValueName: "data",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"a value property named with no envelope, which names nothing", &ir.Union{
			Variants:      variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", EnvelopeValueName: "data"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
		{"a value property named in an envelope that is no object, which names nothing", &ir.Union{
			Variants:      variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", Envelope: "array", EnvelopeValueName: "data"},
		}, &plan.DiscriminatorFacts{
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Envelope: "array",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat"},
		}},
	}
	wantReversed := map[string]*plan.DiscriminatorFacts{
		"no mapping, over variants sharing a source name takes the first": {
			Locator: plan.DiscriminatorPropertyName, WireKey: "kind",
			Mapping: map[string]ir.TypeID{"Cat": "type/cat", "Dog": "type/dog"},
		},
	}
	for _, tc := range tests {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, variants reversed %t", tc.name, reversed), func(t *testing.T) {
				t.Parallel()
				union := *tc.union
				union.Variants = slices.Clone(tc.union.Variants)
				want := tc.want
				if reversed {
					slices.Reverse(union.Variants)
					if other, ordered := wantReversed[tc.name]; ordered {
						want = other
					}
				}
				doc := variantDocument(&union)

				built := build(t, doc, plan.Policy{})
				got := built.Types["type/union"].Discriminator

				assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
				require.NotNil(t, got)
				if tc.union.Discriminator.TupleElementIndex != nil {
					assert.Same(t, tc.union.Discriminator.TupleElementIndex, got.TupleElementIndex,
						"the plan points into the document")
				}

				raw, err := json.Marshal(built)
				require.NoError(t, err)
				var decoded plan.Plan
				require.NoError(t, json.Unmarshal(raw, &decoded))
				assert.Empty(t, cmp.Diff(built, &decoded), "round-trip (-built +decoded)")
			})
		}
	}
	rows := map[string]bool{}
	for _, tc := range tests {
		rows[tc.name] = true
	}
	for name := range wantReversed {
		assert.True(t, rows[name], "wantReversed names no row %q", name)
	}
}

// TestBuild_RoutesAHierarchysDiscriminator holds a polymorphic base's routes
// to its Mapping and DecodeOnlyRoutes alone — never reading subtypes'
// DiscriminatorValue — and holds the plan's tag key to the wire name of the
// property it names (docs/ir/models.md#discriminator). A base's tuple element
// and envelope are carried as a union's, since no verifier refuses either on
// a model yet (GitHub #2524).
func TestBuild_RoutesAHierarchysDiscriminator(t *testing.T) {
	t.Parallel()
	pet := irtest.ModelOf("type/pet", func(model *ir.Model) {
		model.Properties = []ir.Property{property(model.ID, "petType", func(member *ir.Property) { member.WireName = "pet_type" })}
		model.Discriminator = &ir.Discriminator{
			Property:         "type/pet/petType",
			Mapping:          map[string]ir.TypeID{"Pet": "type/pet", "cat": "type/cat"},
			DecodeOnlyRoutes: map[string]ir.TypeID{"Cat": "type/cat", "Kitten": "type/kitten"},
			Default:          "type/pet",
		}
	})
	cat := irtest.ModelOf("type/cat", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: pet.ID}
		model.DiscriminatorValue = "cat"
	})
	kitten := irtest.ModelOf("type/kitten", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: cat.ID}
		model.DiscriminatorValue = "cat"
	})
	unmapped := irtest.ModelOf("type/dog", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: pet.ID}
		model.DiscriminatorValue = "dog"
	})
	index := 0
	indexed := irtest.ModelOf("type/indexed", func(model *ir.Model) {
		model.Discriminator = &ir.Discriminator{TupleElementIndex: &index}
	})
	enveloped := irtest.ModelOf("type/enveloped", func(model *ir.Model) {
		model.Discriminator = &ir.Discriminator{PropertyName: "kind", Envelope: "object"}
	})
	emptyRoutes := irtest.ModelOf("type/empty", func(model *ir.Model) {
		model.Discriminator = &ir.Discriminator{
			PropertyName:     "kind",
			Mapping:          map[string]ir.TypeID{},
			DecodeOnlyRoutes: map[string]ir.TypeID{},
		}
	})
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		pet, cat, kitten, unmapped, emptyRoutes, indexed, enveloped,
	)

	built := build(t, doc, plan.Policy{})

	wantPet := &plan.DiscriminatorFacts{
		Locator:          plan.DiscriminatorProperty,
		WireKey:          "pet_type",
		Mapping:          map[string]ir.TypeID{"Pet": "type/pet", "cat": "type/cat"},
		DecodeOnlyRoutes: map[string]ir.TypeID{"Cat": "type/cat", "Kitten": "type/kitten"},
		Default:          "type/pet",
	}
	assert.Empty(t, cmp.Diff(wantPet, built.Types[pet.ID].Discriminator), "(-want +got)")
	assert.Empty(t, cmp.Diff(&plan.DiscriminatorFacts{Locator: plan.DiscriminatorPropertyName, WireKey: "kind"},
		built.Types[emptyRoutes.ID].Discriminator), "empty maps normalize to nil (-want +got)")
	assert.Empty(t, cmp.Diff(&plan.DiscriminatorFacts{Locator: plan.DiscriminatorIndex, TupleElementIndex: &index},
		built.Types[indexed.ID].Discriminator), "a tuple element (-want +got)")
	assert.Empty(t, cmp.Diff(&plan.DiscriminatorFacts{
		Locator: plan.DiscriminatorPropertyName, WireKey: "kind", Envelope: "object", EnvelopeValueName: "value",
	}, built.Types[enveloped.ID].Discriminator), "an envelope (-want +got)")
	for _, id := range []ir.TypeID{cat.ID, kitten.ID, unmapped.ID} {
		assert.Nil(t, built.Types[id].Discriminator, "%s holds no discriminator", id)
	}
}

// TestBuild_ReadsAHierarchysTagKey holds WireKey to the effective wire name of
// the flattened member one of whose declarations the discriminator's Property
// names, its source name where it declares no wire name, and to PropertyName
// where that locates the tag instead.
func TestBuild_ReadsAHierarchysTagKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		discriminator ir.Discriminator
		wireName      string
		want          string
	}{
		{"the declaration the flattening takes",
			ir.Discriminator{Property: "type/kennel/kind"}, "kennel_kind", "kennel_kind"},
		{"a declaration the flattening overrides",
			ir.Discriminator{Property: "type/shelter/kind"}, "kennel_kind", "kennel_kind"},
		{"a declaration naming no wire name", ir.Discriminator{Property: "type/kennel/kind"}, "", "kind"},
		{"an overridden declaration naming no wire name, nor the one taken",
			ir.Discriminator{Property: "type/shelter/kind"}, "", "kind"},
		{"a declaration no member has", ir.Discriminator{Property: "type/kennel/missing"}, "kennel_kind", ""},
		{"a wire name", ir.Discriminator{PropertyName: "tag"}, "kennel_kind", "tag"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wireName := func(member *ir.Property) { member.WireName = tc.wireName }
			shelter := irtest.ModelOf("type/shelter", func(model *ir.Model) {
				model.Properties = []ir.Property{property(model.ID, "kind", wireName)}
			})
			discriminator := tc.discriminator
			kennel := irtest.ModelOf("type/kennel", func(model *ir.Model) {
				model.Mixins = irtest.RefsTo(shelter.ID)
				model.Properties = []ir.Property{property(model.ID, "kind", wireName)}
				model.Discriminator = &discriminator
			})

			built := build(t, irtest.DocOf(shelter, kennel), plan.Policy{})

			require.NotNil(t, built.Types[kennel.ID].Discriminator)
			assert.Equal(t, tc.want, built.Types[kennel.ID].Discriminator.WireKey)
		})
	}
}

// holderProvenance returns where each holder of a discriminator in these
// tests is declared, so a finding placed at no holder differs from it.
func holderProvenance() ir.Provenance {
	return ir.Provenance{Source: 1, Pointer: "/components/schemas/Pet"}
}

// TestBuild_ReportsADiscriminatorNoLocatorPlaces holds a discriminator that
// sets no locator, or several, or on a union only Property, which locates a
// model's tag alone: the plan reports it at the holder and routes nothing.
func TestBuild_ReportsADiscriminatorNoLocatorPlaces(t *testing.T) {
	t.Parallel()
	index := 0
	tests := []struct {
		name          string
		model         bool
		discriminator ir.Discriminator
		message       string
	}{
		{"a union's, with no locator", false, ir.Discriminator{}, "located by no locator"},
		{"a union's, with two", false, ir.Discriminator{PropertyName: "kind", TupleElementIndex: &index},
			"located by property_name and index"},
		{"a union's, located by a property", false, ir.Discriminator{Property: "type/holder/kind"},
			"located by property,"},
		{"a model's, with no locator", true, ir.Discriminator{}, "located by no locator"},
		{"a model's, with two", true, ir.Discriminator{Property: "type/holder/kind", PropertyName: "kind"},
			"located by property and property_name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			discriminator := tc.discriminator
			var holder ir.TypeDef = &ir.Union{ID: "type/holder", WireTagged: true, Discriminator: &discriminator}
			if tc.model {
				holder = irtest.ModelOf("type/holder", func(model *ir.Model) {
					model.Properties = []ir.Property{property(model.ID, "kind", nil)}
					model.Discriminator = &discriminator
				})
			}
			holder.Common().Provenance = holderProvenance()
			doc := irtest.DocOf(holder)

			built, diags := plan.Build(doc, irfacts.New(doc), plan.Policy{})

			require.Len(t, diags, 1)
			require.NotNil(t, built, "an unlocated discriminator still leaves a plan")
			assert.Equal(t, ir.SeverityError, diags[0].Severity)
			assert.Equal(t, "emitters/plan/invalid-discriminator-locator", diags[0].Code)
			assert.Equal(t, holderProvenance(), diags[0].Provenance)
			assert.Contains(t, diags[0].Message, "type/holder")
			assert.Contains(t, diags[0].Message, tc.message)
			assert.Nil(t, built.Types["type/holder"].Discriminator)
		})
	}
}

// TestBuild_ReportsInTypeOrder holds the plan's findings to one order, by the
// ID of the type each is about, however the registry's map is ranged, and
// ahead of the finding that the document does not encode.
func TestBuild_ReportsInTypeOrder(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Name: "not UTF-8: \xff", Types: ir.TypeRegistry{}}
	letters := []string{"a", "b", "c", "d", "e", "f"}
	want := make([]string, 0, len(letters)+1)
	for _, letter := range letters {
		union := &ir.Union{ID: ir.TypeID("type/" + letter), WireTagged: true, Discriminator: &ir.Discriminator{}}
		union.Provenance.Pointer = jsontext.Pointer("/" + letter)
		doc.Types[union.ID] = union
		want = append(want, "emitters/plan/invalid-discriminator-locator /"+letter)
	}
	want = append(want, "emitters/plan/json-marshal-failed ")

	for range 20 {
		_, diags := plan.Build(doc, irfacts.New(doc), plan.Policy{})

		got := make([]string, 0, len(diags))
		for _, finding := range diags {
			got = append(got, finding.Code+" "+string(finding.Provenance.Pointer))
		}
		require.Equal(t, want, got)
	}
}
