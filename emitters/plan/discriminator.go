// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// codeInvalidDiscriminatorLocator reports a discriminator that no one locator
// places. Of these, irverify and passes.Validate report only one setting no
// locator, as ir/empty-property-ref, so a plan built from a document they
// passed can still draw it (GitHub #2524).
const codeInvalidDiscriminatorLocator = "emitters/plan/invalid-discriminator-locator"

// The envelope a tag can sit in (ir.Discriminator.Envelope).
const (
	// envelopeObject is a {kind, value} wrapper around the variant's value.
	envelopeObject = "object"
	// defaultEnvelopeValueName is the wire name of an object envelope's value
	// property where the IR names none (ir.Discriminator.EnvelopeValueName).
	defaultEnvelopeValueName = "value"
)

// DiscriminatorFacts is a union's or a polymorphic base's discriminator with
// every route resolved to type IDs, never names
// (docs/emitters/plan/types.md#a-discriminators-routes).
type DiscriminatorFacts struct {
	// Mapping maps each wire tag to the type it routes to for every route an
	// encoder may write, those a union's empty Mapping leaves to its variants'
	// type names written out; nil = none.
	Mapping map[string]ir.TypeID `json:"mapping,omitempty"`
	// DecodeOnlyRoutes maps each wire tag to the type a decoder routes to after
	// Mapping that an encoder never writes; nil = none.
	DecodeOnlyRoutes map[string]ir.TypeID `json:"decodeOnlyRoutes,omitempty"`
	// TupleElementIndex is the IR's: the 0-based tuple element carrying the
	// tag where Locator is DiscriminatorIndex, nil otherwise.
	TupleElementIndex *int `json:"tupleElementIndex,omitzero"`
	// Locator says which of the IR's fields locates the tag.
	Locator DiscriminatorLocator `json:"locator"`
	// WireKey is the wire name of the tag's property; "" where Locator is
	// DiscriminatorIndex, or where no flattened member declares the property.
	WireKey string `json:"wireKey,omitempty"`
	// Default is the type an absent or unrecognized tag routes to; "" = none.
	Default ir.TypeID `json:"default,omitempty"`
	// Envelope is "" for a tag inline in the value, or "object" for a
	// {kind, value} wrapper.
	Envelope string `json:"envelope,omitempty"`
	// EnvelopeValueName is the wire name of an object envelope's value
	// property, "value" where the IR names none; "" without an envelope.
	EnvelopeValueName string `json:"envelopeValueName,omitempty"`
}

// DiscriminatorLocator says which field of an ir.Discriminator locates the tag.
type DiscriminatorLocator string

// The three locators of a tag.
const (
	// DiscriminatorProperty is a model hierarchy's tag, at the property
	// ir.Discriminator.Property names.
	DiscriminatorProperty DiscriminatorLocator = "property"
	// DiscriminatorPropertyName is a tag at the wire name
	// ir.Discriminator.PropertyName holds.
	DiscriminatorPropertyName DiscriminatorLocator = "property_name"
	// DiscriminatorIndex is a positional tag, at the tuple element
	// ir.Discriminator.TupleElementIndex holds.
	DiscriminatorIndex DiscriminatorLocator = "index"
)

// unionDiscriminator returns the discriminator facts of union, nil unless its
// shape is discriminated and one locator places its tag: its Mapping is the
// IR's, or where that holds none each variant under its type's source name
// ([ir.VariantNameRoute]), and what it finds. Of variants whose types share a
// name, which no verifier refuses yet (GitHub #2528), the first in variant
// order takes it.
func unionDiscriminator(types ir.TypeRegistry, union *ir.Union) (*DiscriminatorFacts, []ir.Diagnostic) {
	if unionShape(union) != UnionDiscriminated {
		return nil, nil
	}
	discriminator := union.Discriminator
	set := locators(discriminator)
	locator, located := locate(set)
	if !located || locator == DiscriminatorProperty {
		return nil, []ir.Diagnostic{unlocated(union, set)}
	}

	built := newDiscriminator(discriminator, locator)
	if len(discriminator.Mapping) > 0 {
		built.Mapping = discriminator.Mapping
		return built, nil
	}
	var routes map[string]ir.TypeID
	for _, variant := range union.Variants {
		target := variant.Type.Target
		name, byName := ir.VariantNameRoute(union, types[target])
		if !byName {
			continue
		}
		if routes == nil {
			routes = map[string]ir.TypeID{}
		}
		if _, exists := routes[name]; !exists {
			routes[name] = target
		}
	}
	built.Mapping = routes
	return built, nil
}

// hierarchyDiscriminator returns the discriminator facts of model, whose
// flattening is flattening, nil unless it holds a discriminator one locator
// places: its routes are its Mapping and DecodeOnlyRoutes alone, as
// DiscriminatorValue routes nothing (docs/ir/models.md#discriminator), and
// what it finds.
func hierarchyDiscriminator(model *ir.Model, flattening ir.FlattenedModel) (*DiscriminatorFacts, []ir.Diagnostic) {
	discriminator := model.Discriminator
	if discriminator == nil {
		return nil, nil
	}
	set := locators(discriminator)
	locator, located := locate(set)
	if !located {
		return nil, []ir.Diagnostic{unlocated(model, set)}
	}

	built := newDiscriminator(discriminator, locator)
	if locator == DiscriminatorProperty {
		built.WireKey = wireKeyOf(flattening, discriminator.Property)
	}
	if len(discriminator.Mapping) > 0 {
		built.Mapping = discriminator.Mapping
	}
	return built, nil
}

// locators returns the locators discriminator sets, in the order the IR
// declares their fields.
func locators(discriminator *ir.Discriminator) []DiscriminatorLocator {
	var set []DiscriminatorLocator
	if discriminator.Property != "" {
		set = append(set, DiscriminatorProperty)
	}
	if discriminator.PropertyName != "" {
		set = append(set, DiscriminatorPropertyName)
	}
	if discriminator.TupleElementIndex != nil {
		set = append(set, DiscriminatorIndex)
	}
	return set
}

// locate returns the one locator of set, false where set holds none or
// several. A union's caller also refuses Property, which only a model
// declares.
func locate(set []DiscriminatorLocator) (DiscriminatorLocator, bool) {
	if len(set) != 1 {
		return "", false
	}
	return set[0], true
}

// newDiscriminator returns the facts of discriminator, located by locator, with
// every field set but its Mapping and a property's wire key, and an envelope's
// value name only where an object envelope is.
func newDiscriminator(discriminator *ir.Discriminator, locator DiscriminatorLocator) *DiscriminatorFacts {
	built := &DiscriminatorFacts{
		Locator:           locator,
		TupleElementIndex: discriminator.TupleElementIndex,
		Default:           discriminator.Default,
		Envelope:          discriminator.Envelope,
	}
	if len(discriminator.DecodeOnlyRoutes) > 0 {
		built.DecodeOnlyRoutes = discriminator.DecodeOnlyRoutes
	}
	if locator == DiscriminatorPropertyName {
		built.WireKey = discriminator.PropertyName
	}
	if built.Envelope == envelopeObject {
		built.EnvelopeValueName = cmp.Or(discriminator.EnvelopeValueName, defaultEnvelopeValueName)
	}
	return built
}

// wireKeyOf returns the wire name of the member of flattening one of whose
// declarations is property, "" where none is: passes.Validate reports that
// discriminator as pass/discriminator-unknown-property.
func wireKeyOf(flattening ir.FlattenedModel, property ir.PropertyID) string {
	for i := range flattening.Properties {
		member := &flattening.Properties[i]
		if member.Property.ID == property {
			return member.Property.EffectiveWireName()
		}
		for _, overridden := range member.Overridden {
			if overridden.Property.ID == property {
				return member.Property.EffectiveWireName()
			}
		}
	}
	return ""
}

// unlocated reports that holder's discriminator sets the locators in set:
// none, several, or, on a union, Property alone.
func unlocated(holder ir.TypeDef, set []DiscriminatorLocator) ir.Diagnostic {
	located := "no locator"
	if len(set) > 0 {
		names := make([]string, len(set))
		for i, locator := range set {
			names[i] = string(locator)
		}
		located = strings.Join(names, " and ")
	}
	common := holder.Common()
	return ir.NewDiagnostic(ir.SeverityError, codeInvalidDiscriminatorLocator,
		fmt.Sprintf("the discriminator of %s is located by %s, where exactly one locator must place its tag, "+
			"a union's by property_name or index, so the plan routes nothing by it", common.ID, located),
		common.Provenance)
}
