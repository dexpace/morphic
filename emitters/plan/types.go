// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"encoding/base64"
	"maps"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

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
	// Discrim is the discriminator of a discriminated union or of the model
	// holding one, routes resolved to type IDs; nil for any other type and
	// where no one locator places the tag, which the plan reports as
	// emitters/plan/discriminator-unlocated.
	Discrim *DiscrimFacts `json:"discrim,omitzero"`
	// Deprecated maps each flattened member a declaration deprecates, by the
	// declaration it takes, to that deprecation: an overridden declaration's
	// where the taken one states none.
	Deprecated map[ir.PropertyID]*ir.Deprecation `json:"deprecated,omitempty"`
	// Inferred maps each field a heuristic of the plan decided, by its path,
	// "Open" and "Strict" so far, to the type's provenance marked with that
	// heuristic; the SDK and the docs say the field was inferred.
	Inferred map[string]ir.Provenance `json:"inferred,omitempty"`
	// Sensitive reports that the type, or one its Base chain reaches, is
	// Sensitive.
	Sensitive bool `json:"sensitive,omitzero"`
	// Open reports a union, polymorphic base or enum that keeps a value no
	// variant or member recognizes rather than refusing it: each the IR
	// declares open, and each [Policy.OpenUnions] or [Policy.OpenEnums] opens,
	// marked at "Open" in [TypePlan.Inferred] (docs/emitters/plan/policy.md).
	// A model narrowing a union is not read yet, landing with Composed.
	Open bool `json:"open,omitzero"`
	// Strict reports a one_of union that refuses a value two of its variants
	// admit unless its constraints single one out, as [Policy.StrictExclusive]
	// asks; when set, [TypePlan.Inferred] marks it at "Strict".
	Strict bool `json:"strict,omitzero"`
}

const (
	// openPath is the path [TypePlan.Inferred] marks Open at.
	openPath = "Open"
	// strictPath is the path [TypePlan.Inferred] marks Strict at.
	strictPath = "Strict"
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
// type, a nil one, plans as the zero TypePlan. No flattening is bounded: each
// model holds its own, so the plan grows with the square of a composition's
// depth (GitHub #2206). Its admission reader pre-admits no pattern, as
// pass.Validate does every pattern of the document, so where those spend the
// compile budget the plan can judge an enum's pattern pass leaves unjudged
// (GitHub #2526).
func typePlans(types ir.TypeRegistry, policy Policy) (map[ir.TypeID]TypePlan, []ir.Diagnostic) {
	if len(types) == 0 {
		return nil, nil
	}
	plans := make(map[ir.TypeID]TypePlan, len(types))
	readers := typePlanReaders{
		types:       types,
		sensitivity: ir.NewSensitivityReader(types),
		flattenings: ir.NewFlatteningReader(types),
		aliases:     newDecoratorAliases(types),
		admission:   ir.NewValueAdmissionReader(nil, nil, nil, nil),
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
	types       ir.TypeRegistry
	sensitivity *ir.SensitivityReader
	flattenings *ir.FlatteningReader
	aliases     *decoratorAliases
	admission   *ir.ValueAdmissionReader
}

// planType returns the plan of the type r.types holds at id under policy, the
// zero TypePlan for a nil one, and what planning it finds.
func (r *typePlanReaders) planType(id ir.TypeID, policy Policy) (TypePlan, []ir.Diagnostic) {
	typeDef := r.types[id]
	if ir.IsNilTypeDef(typeDef) {
		return TypePlan{}, nil
	}
	typePlan := TypePlan{Sensitive: r.sensitivity.Sensitive(id), Alias: r.aliases.alias(id)}
	var diags []ir.Diagnostic
	switch typed := typeDef.(type) {
	case *ir.Model:
		flattening := r.flattenings.Flatten(id)
		typePlan.flatten(flattening)
		typePlan.Discrim, diags = hierarchyDiscrim(typed, flattening)
		// A model narrowing a union is open where its union is: not read yet,
		// landing with Composed (GitHub #2136).
		if baseOpen(typed, policy) {
			typePlan.Open = true
			typePlan.markInferred(openPath, typed.Provenance, inferredOpenUnions)
		}
	case *ir.Union:
		typePlan.Union = unionShape(typed)
		typePlan.Discrim, diags = unionDiscrim(r.types, typed)
		if open, inferred := unionOpen(typed, policy); open {
			typePlan.Open = true
			if inferred {
				typePlan.markInferred(openPath, typed.Provenance, inferredOpenUnions)
			}
		}
		if typePlan.Union == UnionOneOf && policy.StrictExclusive {
			typePlan.Strict = true
			typePlan.markInferred(strictPath, typed.Provenance, inferredStrictExclusive)
		}
	case *ir.Enum:
		if open, inferred := enumOpen(typed, policy, r.admission); open {
			typePlan.Open = true
			if inferred {
				typePlan.markInferred(openPath, typed.Provenance, inferredOpenEnums)
			}
		}
	case *ir.Primitive, *ir.Scalar, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// No other kind composes members, has a wire shape to classify or
		// keeps a value it does not list.
	default:
	}
	return typePlan, diags
}

// markInferred records path in p.Inferred at provenance marked with heuristic,
// replacing any heuristic provenance carried from the compiler.
func (p *TypePlan) markInferred(path string, provenance ir.Provenance, heuristic ir.Inferred) {
	marked := provenance
	marked.Inferred = heuristic
	if p.Inferred == nil {
		p.Inferred = map[string]ir.Provenance{}
	}
	p.Inferred[path] = marked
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
// filters a non-flags enum's members through admission.ConstraintsAdmit.
func enumOpen(enum *ir.Enum, policy Policy, admission *ir.ValueAdmissionReader) (open, inferred bool) {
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
// (keeping ir.AdmitsYes and ir.AdmitsUnknown) and reports whether enum carries
// an effective FallbackMember: one naming, by wire name, a member
// enum.Constraints does not refuse, or naming no member, which no verifier
// refuses yet (GitHub #2527).
func survivingEnumFacts(enum *ir.Enum, admission *ir.ValueAdmissionReader) (surviving int, hasFallback bool) {
	fallbackNamed := false
	fallbackSurvives := false
	for i := range enum.Members {
		member := &enum.Members[i]
		refused := admission.ConstraintsAdmit(enum.Constraints, member.Value) == ir.AdmitsNo
		if !refused {
			surviving++
		}
		if enum.FallbackMember != "" && enumMemberWireName(member) == enum.FallbackMember {
			fallbackNamed = true
			if !refused {
				fallbackSurvives = true
			}
		}
	}
	return surviving, enum.FallbackMember != "" && (!fallbackNamed || fallbackSurvives)
}

// enumMemberWireName returns member's wire name: WireName when set, else the
// wire text of member.Value (docs/emitters/refine/enums.md#a-member-on-the-wire),
// or "" for a null, list, object, reference, constructor or non-finite value,
// which has none. The compiler reads the same text apart (GitHub #2529).
func enumMemberWireName(member *ir.EnumMember) string {
	if member.WireName != "" {
		return member.WireName
	}
	switch member.Value.Kind {
	case ir.ValueString, ir.ValueSymbol:
		return member.Value.String
	case ir.ValueNumber:
		return string(member.Value.Number)
	case ir.ValueBool:
		return strconv.FormatBool(member.Value.Bool)
	case ir.ValueBytes:
		return base64.StdEncoding.EncodeToString(member.Value.Bytes)
	case ir.ValueNull, ir.ValueList, ir.ValueObject, ir.ValueRefKind,
		ir.ValueConstructor, ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN:
	default:
	}
	return ""
}
