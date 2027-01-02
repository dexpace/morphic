// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// Type holds what the plan derives of one type
// (docs/emitters/plan/types.md). It picks no target type and cases nothing,
// and it copies no fact the type states outright: the IR keeps Base,
// Implements and Mixins distinct beside the flattening held here. Each field
// is exposed by an SDK and by the docs, which must agree on it.
type Type struct {
	// FlattenedProperties are a model's members across its composition, each
	// the declaration it takes, in layout order ([ir.FlattenedProperties]).
	FlattenedProperties []ir.PropertyID `json:"flattenedProperties,omitempty"`
	// RequiredProperties are the flattened members an instance must carry, by
	// ID: each one a declaration marks Required or an
	// [ir.Model.RequiredProperties] along the composition names.
	RequiredProperties []ir.PropertyID `json:"requiredProperties,omitempty"`
	// UndeclaredRequired are the wire names an [ir.Model.RequiredProperties]
	// lists that no flattened member declares, in order: members only a
	// catch-all governs.
	UndeclaredRequired []string `json:"undeclaredRequired,omitempty"`
	// Redacted are the flattened members a value is redacted at: each with a
	// declaration that is Secret or of a sensitive type.
	Redacted []ir.PropertyID `json:"redacted,omitempty"`
	// Unflattened are a model's composition entries that name no model, which
	// FlattenedProperties cannot hold, in walk order.
	Unflattened []ir.TypeID `json:"unflattened,omitempty"`
	// Union is a union's wire shape, read off its Exclusive, WireTagged and
	// Discriminator together; "" = not a union.
	Union UnionShape `json:"union,omitempty"`
	// Alias is the type every reference to this one is emitted as, this one
	// emitting nothing: the end of a decorator's Base chain
	// (docs/emitters/refine/decorators.md); "" = itself.
	Alias ir.TypeID `json:"alias,omitempty"`
	// Discriminator is the discriminator of a discriminated union or of the
	// model holding one, routes resolved to type IDs; nil for any other type
	// and where no one locator places the tag, which the plan reports as
	// emitters/plan/invalid-discriminator-locator.
	Discriminator *DiscriminatorFacts `json:"discriminator,omitzero"`
	// Scalar is a scalar's Base chain, walked to its root once with its
	// constraints intersected and its encodings merged; nil = not a scalar.
	Scalar *ScalarChain `json:"scalar,omitzero"`
	// Deprecated maps each flattened member a declaration deprecates, by the
	// declaration it takes, to that deprecation: an overridden declaration's
	// where the taken one states none.
	Deprecated map[ir.PropertyID]*ir.Deprecation `json:"deprecated,omitempty"`
	// Inferred maps each field a heuristic of the plan decided, by its path,
	// "AllowsUnknown" and "StrictOneOf" so far, to the type's provenance marked
	// with that heuristic; the SDK and the docs say the field was inferred.
	Inferred map[string]ir.Provenance `json:"inferred,omitempty"`
	// Sensitive reports that the type, or one its Base chain reaches, is
	// Sensitive.
	Sensitive bool `json:"sensitive,omitzero"`
	// AllowsUnknown reports a union, polymorphic base or enum that keeps a value
	// no variant or member recognizes rather than refusing it: each the IR
	// declares open, and each [Policy.OpenUnions] or [Policy.OpenEnums] opens,
	// marked at "AllowsUnknown" in [Type.Inferred]
	// (docs/emitters/plan/policy.md). A model narrowing a union is not read
	// yet, landing with Composed.
	AllowsUnknown bool `json:"allowsUnknown,omitzero"`
	// StrictOneOf reports a one_of union that refuses a value two of its
	// variants admit unless its constraints single one out, as
	// [Policy.StrictExclusive] asks; when set, [Type.Inferred] marks it at
	// "StrictOneOf".
	StrictOneOf bool `json:"strictOneOf,omitzero"`
}

const (
	// allowsUnknownPath is the path [Type.Inferred] marks AllowsUnknown at.
	allowsUnknownPath = "AllowsUnknown"
	// strictOneOfPath is the path [Type.Inferred] marks StrictOneOf at.
	strictOneOfPath = "StrictOneOf"
	// inferredOpenUnions names [Policy.OpenUnions] in the mark it sets.
	inferredOpenUnions ir.Inferred = "open-unions"
	// inferredOpenEnums names [Policy.OpenEnums] in the mark it sets.
	inferredOpenEnums ir.Inferred = "open-enums"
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

// typePlans returns the plan of every type in types under policy, and the
// findings planning them reports, in type-ID order. An entry that holds no
// type, a nil one, plans as the zero Type. No flattening is bounded: each
// model holds its own, so the plan grows with the square of a composition's
// depth (GitHub #2206). Its admission reader pre-admits no pattern, where
// passes.Validate pre-admits every pattern of the document, so where those
// spend the compile budget the plan can judge an enum's pattern that
// passes.Validate leaves unjudged (GitHub #2526).
func typePlans(types ir.TypeRegistry, policy Policy) (map[ir.TypeID]Type, []ir.Diagnostic) {
	if len(types) == 0 {
		return nil, nil
	}
	plans := make(map[ir.TypeID]Type, len(types))
	readers := typePlanReaders{
		types:        types,
		sensitivity:  ir.NewSensitivityLookup(types),
		flattenings:  ir.NewFlattenedView(types),
		aliases:      newDecoratorAliases(types),
		scalarChains: newScalarChains(types),
		admission:    ir.NewValueChecker(nil, nil, nil, nil),
	}
	var diags []ir.Diagnostic
	for _, id := range slices.Sorted(maps.Keys(types)) {
		typePlan, found := readers.planType(id, policy)
		plans[id] = typePlan
		diags = append(diags, found...)
	}
	return plans, diags
}

// typePlanReaders holds the readers [typePlans] shares across the types of one
// document.
type typePlanReaders struct {
	types        ir.TypeRegistry
	sensitivity  *ir.SensitivityLookup
	flattenings  *ir.FlattenedView
	aliases      *decoratorAliases
	scalarChains *scalarChains
	admission    *ir.ValueChecker
}

// planType returns the plan of the type r.types holds at id under policy, the
// zero Type for a nil one, and what planning it finds.
func (r *typePlanReaders) planType(id ir.TypeID, policy Policy) (Type, []ir.Diagnostic) {
	typeDef := r.types[id]
	if ir.IsNilTypeDef(typeDef) {
		return Type{}, nil
	}
	typePlan := Type{Sensitive: r.sensitivity.Sensitive(id), Alias: r.aliases.alias(id)}
	var diags []ir.Diagnostic
	switch typed := typeDef.(type) {
	case *ir.Model:
		flattening := r.flattenings.Flatten(id)
		typePlan.flatten(flattening)
		typePlan.Discriminator, diags = hierarchyDiscriminator(typed, flattening)
		// A model narrowing a union is open where its union is: not read yet,
		// landing with Composed (GitHub #2136).
		if baseOpen(typed, policy) {
			typePlan.AllowsUnknown = true
			typePlan.markInferred(allowsUnknownPath, typed.Provenance, inferredOpenUnions)
		}
	case *ir.Union:
		typePlan.Union = unionShape(typed)
		typePlan.Discriminator, diags = unionDiscriminator(r.types, typed)
		if open, inferred := unionOpen(typed, policy); open {
			typePlan.AllowsUnknown = true
			if inferred {
				typePlan.markInferred(allowsUnknownPath, typed.Provenance, inferredOpenUnions)
			}
		}
		if typePlan.Union == UnionOneOf && policy.StrictExclusive {
			typePlan.StrictOneOf = true
			typePlan.markInferred(strictOneOfPath, typed.Provenance, inferredStrictExclusive)
		}
	case *ir.Enum:
		if open, inferred := enumOpen(typed, policy, r.admission); open {
			typePlan.AllowsUnknown = true
			if inferred {
				typePlan.markInferred(allowsUnknownPath, typed.Provenance, inferredOpenEnums)
			}
		}
	case *ir.Scalar:
		typePlan.Scalar = r.scalarChains.scalar(id)
	case *ir.Primitive, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// No other kind composes members, has a wire shape to classify, keeps
		// a value it does not list or restricts a base chain.
	default:
	}
	return typePlan, diags
}

// markInferred records path in p.Inferred at provenance marked with heuristic,
// replacing any heuristic provenance carried from the compiler.
func (p *Type) markInferred(path string, provenance ir.Provenance, heuristic ir.Inferred) {
	marked := provenance
	marked.Inferred = heuristic
	if p.Inferred == nil {
		p.Inferred = map[string]ir.Provenance{}
	}
	p.Inferred[path] = marked
}

// flatten fills the fields read off flattening, the flattening of p's model:
// its members, and which of them are required, redacted and deprecated.
func (p *Type) flatten(flattening ir.FlattenedModel) {
	p.UndeclaredRequired = flattening.Undeclared
	p.Unflattened = flattening.Unflattened
	if len(flattening.Properties) > 0 {
		p.FlattenedProperties = make([]ir.PropertyID, len(flattening.Properties))
	}
	for i := range flattening.Properties {
		member := &flattening.Properties[i]
		id := member.Property.ID
		p.FlattenedProperties[i] = id
		if member.Required {
			p.RequiredProperties = append(p.RequiredProperties, id)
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

// unionOpen reports whether union keeps a variant it does not list and whether
// Policy.OpenUnions decided it
// (docs/emitters/plan/policy.md#a-union-keeps-a-variant-it-does-not-know):
// where the IR declares it open (unmarked), and under OpenUnions where no
// request alone carries it (marked).
func unionOpen(union *ir.Union, policy Policy) (open, inferred bool) {
	if !union.Closed {
		return true, false
	}
	if policy.OpenUnions && !union.InputOnly {
		return true, true
	}
	return false, false
}

// baseOpen reports whether model, a polymorphic base where it holds a
// Discriminator or is Abstract, keeps a subtype it does not know: only under
// OpenUnions, where no request alone carries it, since the IR declares no base
// open (docs/emitters/plan/policy.md#a-union-keeps-a-variant-it-does-not-know).
func baseOpen(model *ir.Model, policy Policy) bool {
	polymorphic := model.Discriminator != nil || model.Abstract
	return polymorphic && policy.OpenUnions && !model.InputOnly
}

// enumOpen reports whether enum keeps a value it does not list and whether
// Policy.OpenEnums decided it
// (docs/emitters/plan/policy.md#an-enum-keeps-a-value-it-does-not-list): where
// the IR declares it open (unmarked), and under OpenEnums unless it has an
// effective FallbackMember or no surviving members after Enum.Constraints
// filters a non-flags enum's members through admission.CheckConstraints.
func enumOpen(enum *ir.Enum, policy Policy, admission *ir.ValueChecker) (open, inferred bool) {
	if !enum.Closed {
		return true, false
	}
	if !policy.OpenEnums || len(enum.Members) == 0 {
		return false, false
	}
	if enum.Flags || enum.Constraints == nil {
		return enum.FallbackMember == "", enum.FallbackMember == ""
	}
	surviving, hasFallback := survivingEnumFacts(enum, admission)
	if surviving == 0 || hasFallback {
		return false, false
	}
	return true, true
}

// survivingEnumFacts counts the members of enum not refused by enum.Constraints
// (keeping ir.MatchValid and ir.MatchUnknown) and reports whether enum carries
// an effective FallbackMember: one naming a member enum.Constraints does not
// refuse, as ir.EnumMemberNamed reads a wire name, or naming no member, which
// no verifier refuses yet (GitHub #2527). It judges every member, each match
// capped but no budget kept for the document, as passes.Validate keeps one
// (GitHub #2533).
func survivingEnumFacts(enum *ir.Enum, admission *ir.ValueChecker) (surviving int, hasFallback bool) {
	fallbackNamed := false
	fallbackSurvives := false
	for i := range enum.Members {
		member := &enum.Members[i]
		refused := admission.CheckConstraints(enum.Constraints, member.Value) == ir.MatchInvalid
		if !refused {
			surviving++
		}
		if ir.EnumMemberNamed(member, enum.FallbackMember) {
			fallbackNamed = true
			if !refused {
				fallbackSurvives = true
			}
		}
	}
	return surviving, enum.FallbackMember != "" && (!fallbackNamed || fallbackSurvives)
}
