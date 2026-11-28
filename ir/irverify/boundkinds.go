// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// checkBoundKinds asserts each structural node and each enum holds only the
// bounds of its kind (docs/ir/constraints.md#constraints): a Model or a MapT
// the property counts, a List or a Tuple the item counts and uniqueness, an
// Enum those of the values its ValueType holds. Any other bound bounds nothing
// such a node admits, and a consumer reading it would hold a value to a rule
// its source does not state. A Scalar's, a Union's and a carrier's bounds turn
// on an encoding, variants or what is named, which only a compiler judges.
func checkBoundKinds(doc *ir.Document) []Violation {
	var vs []Violation
	for id, td := range doc.Types {
		kind, foreign := foreignBounds(td)
		if !foreign {
			continue
		}
		vs = append(vs, Violation{
			Code:    "ir/bound-of-another-kind",
			Message: kind + " holds a bound that applies to instances of another kind",
			Path:    typePath(id) + ".Constraints",
		})
	}
	return vs
}

// foreignBounds reports whether td, a Model, a MapT, a List, a Tuple or an
// Enum, holds a bound its kind does not take, and the kind's name. Any other
// node, a nil one among them, which checkRegistryKeys reports, is not asked.
func foreignBounds(td ir.TypeDef) (string, bool) {
	switch n := td.(type) {
	case *ir.Model:
		return "model", n != nil && beyondProperties(n.Constraints)
	case *ir.MapT:
		return "map", n != nil && beyondProperties(n.Constraints)
	case *ir.List:
		return "list", n != nil && beyondItems(n.Constraints)
	case *ir.Tuple:
		return "tuple", n != nil && beyondItems(n.Constraints)
	case *ir.Enum:
		return "enum", n != nil && beyondMemberValues(n.ValueType, n.Constraints)
	default:
		return "", false
	}
}

// beyondProperties reports whether constraints holds a bound other than the
// property counts.
func beyondProperties(constraints *ir.Constraints) bool {
	if constraints == nil {
		return false
	}
	rest := *constraints
	rest.MinProperties, rest.MaxProperties = nil, nil
	return rest != ir.Constraints{}
}

// beyondItems reports whether constraints holds a bound other than the item
// counts and uniqueness. A false UniqueItems states nothing, as it is the
// field's zero.
func beyondItems(constraints *ir.Constraints) bool {
	if constraints == nil {
		return false
	}
	rest := *constraints
	rest.MinItems, rest.MaxItems, rest.UniqueItems = nil, nil, false
	return rest != ir.Constraints{}
}

// beyondMemberValues reports whether constraints holds a bound that applies to
// no kind of value memberKinds lets an enum of valueType hold: the length and
// pattern bounds apply to text and bytes, the numeric ones to numbers, and none
// to a bool or a null. An undeclared valueType is not asked, as
// checkPrimitiveKinds reports it.
func beyondMemberValues(valueType ir.PrimitiveKind, constraints *ir.Constraints) bool {
	if constraints == nil || !valueType.Valid() {
		return false
	}
	admitted, rest := memberKinds[valueType], *constraints
	if slices.ContainsFunc(admitted, isTextKind) {
		rest.MinLength, rest.MaxLength, rest.Pattern, rest.PatternMessage = nil, nil, "", ""
	}
	if slices.Contains(admitted, ir.ValueNumber) {
		rest.Min, rest.Max, rest.ExclusiveMin, rest.ExclusiveMax = nil, nil, nil, nil
		rest.MultipleOf, rest.Precision, rest.Scale = nil, nil, nil
	}
	return rest != ir.Constraints{}
}

// isTextKind reports whether kind is a value the length and pattern bounds
// apply to: a string, a symbol or bytes.
func isTextKind(kind ir.ValueKind) bool {
	return kind == ir.ValueString || kind == ir.ValueSymbol || kind == ir.ValueBytes
}
