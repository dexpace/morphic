// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import "github.com/dexpace/morphic/ir"

// TypePlan holds what the plan derives of one type
// (docs/emitters/plan/types.md). It picks no target type and cases nothing,
// and it copies no fact the type states outright: the IR keeps Base,
// Implements and Mixins distinct beside the flattening held here. Each field
// is exposed by an SDK and by the docs, which must agree on it.
type TypePlan struct {
	// Flattened are a model's members across its composition, each the
	// declaration it takes, in layout order ([ir.FlattenedProperties]).
	Flattened []ir.PropertyID `json:"flattened,omitempty"`
	// Required are the flattened members an instance must carry: each one a
	// declaration marks Required or a Requires along the composition names.
	Required []ir.PropertyID `json:"required,omitempty"`
	// Undeclared are the names a Requires lists that no flattened member
	// declares, in order: members only a catch-all governs.
	Undeclared []string `json:"undeclared,omitempty"`
	// Redacted are the flattened members a value is redacted at: each with a
	// declaration that is Secret or of a sensitive type.
	Redacted []ir.PropertyID `json:"redacted,omitempty"`
	// Unflattened are a model's composition entries that name no model, which
	// Flattened cannot hold, in walk order.
	Unflattened []ir.TypeID `json:"unflattened,omitempty"`
	// Union is a union's wire shape, read off its Exclusive, WireTagged and
	// Discriminator together; "" = not a union.
	Union UnionShape `json:"union,omitempty"`
	// Alias is the type every reference to this one is emitted as, this one
	// emitting nothing: the end of a decorator's Base chain
	// (docs/emitters/refine/decorators.md); "" = itself.
	Alias ir.TypeID `json:"alias,omitempty"`
	// Deprecated maps each flattened member a declaration deprecates, by the
	// declaration it takes, to that deprecation: an overridden declaration's
	// where the taken one states none.
	Deprecated map[ir.PropertyID]*ir.Deprecation `json:"deprecated,omitempty"`
	// Inferred maps each field a heuristic of the plan decided, by its path,
	// "Strict" so far, to the type's provenance marked with that heuristic;
	// the SDK and the docs say the field was inferred.
	Inferred map[string]ir.Provenance `json:"inferred,omitempty"`
	// Sensitive reports that the type, or one its Base chain reaches, is
	// Sensitive.
	Sensitive bool `json:"sensitive,omitzero"`
	// Strict reports a one_of union that refuses a value two of its variants
	// admit unless its constraints single one out, as [Policy.StrictExclusive]
	// asks; when set, [TypePlan.Inferred] marks it at "Strict".
	Strict bool `json:"strict,omitzero"`
}

const (
	// strictPath is the path [TypePlan.Inferred] marks Strict at.
	strictPath = "Strict"
	// inferredStrictExclusive names [Policy.StrictExclusive] in the mark it
	// sets.
	inferredStrictExclusive ir.Inferred = "strict-exclusive"
)

// UnionShape is the wire shape a union's serializer reads
// (docs/ir/unions.md#tag-modes).
type UnionShape string

// Wire shapes a union can take on the wire.
const (
	// UnionOneOf is an untagged union exactly one of whose variants holds a
	// value.
	UnionOneOf UnionShape = "one_of"
	// UnionAnyOf is an untagged union one or more of whose variants hold a
	// value.
	UnionAnyOf UnionShape = "any_of"
	// UnionDiscriminated is a union whose payload carries a tag its
	// discriminator locates.
	UnionDiscriminated UnionShape = "discriminated"
	// UnionKeyTagged is a union whose payload is a single-key object, the key
	// naming the variant.
	UnionKeyTagged UnionShape = "key_tagged"
)

// typePlans returns the plan of every type in types under policy. An entry that
// holds no type, a nil one, plans as the zero TypePlan. No flattening is
// bounded: each model holds its own, so the plan grows with the square of a
// composition's depth (GitHub #2206).
func typePlans(types ir.TypeRegistry, policy Policy) map[ir.TypeID]TypePlan {
	if len(types) == 0 {
		return nil
	}
	plans := make(map[ir.TypeID]TypePlan, len(types))
	sensitivity := ir.NewSensitivityReader(types)
	flattenings := ir.NewFlatteningReader(types)
	aliases := newDecoratorAliases(types)
	for id, typeDef := range types {
		if ir.IsNilTypeDef(typeDef) {
			plans[id] = TypePlan{}
			continue
		}
		typePlan := TypePlan{Sensitive: sensitivity.Sensitive(id), Alias: aliases.alias(id)}
		switch typed := typeDef.(type) {
		case *ir.Model:
			typePlan.flatten(flattenings.Flatten(id))
		case *ir.Union:
			typePlan.Union = unionShape(typed)
			if typePlan.Union == UnionOneOf && policy.StrictExclusive {
				typePlan.Strict = true
				marked := typed.Provenance
				marked.Inferred = inferredStrictExclusive
				typePlan.Inferred = map[string]ir.Provenance{strictPath: marked}
			}
		case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
			// No other kind composes members or has a wire shape to classify.
		default:
		}
		plans[id] = typePlan
	}
	return plans
}

// flatten fills the fields read off flattening, the flattening of p's model:
// its members, and which of them are required, redacted and deprecated.
func (p *TypePlan) flatten(flattening ir.Flattening) {
	p.Undeclared = flattening.Undeclared
	p.Unflattened = flattening.Unflattened
	if len(flattening.Properties) > 0 {
		p.Flattened = make([]ir.PropertyID, len(flattening.Properties))
	}
	for i := range flattening.Properties {
		member := &flattening.Properties[i]
		id := member.Property.ID
		p.Flattened[i] = id
		if member.Required {
			p.Required = append(p.Required, id)
		}
		if member.Secret {
			p.Redacted = append(p.Redacted, id)
		}
		if member.Deprecation == nil {
			continue
		}
		if p.Deprecated == nil {
			p.Deprecated = map[ir.PropertyID]*ir.Deprecation{}
		}
		p.Deprecated[id] = member.Deprecation
	}
}

// unionShape classifies union's wire shape by the tag-mode conventions
// (docs/ir/unions.md#tag-modes): a payload naming its variant is discriminated
// where a discriminator locates the tag and key-tagged where none does, and
// any other union is untagged, whatever discriminator it carries.
func unionShape(union *ir.Union) UnionShape {
	switch {
	case union.WireTagged && union.Discriminator != nil:
		return UnionDiscriminated
	case union.WireTagged:
		return UnionKeyTagged
	case union.Exclusive:
		return UnionOneOf
	default:
		return UnionAnyOf
	}
}
