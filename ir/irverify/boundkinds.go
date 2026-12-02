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
	for id, typeDef := range doc.Types {
		kind, foreign := foreignBounds(typeDef)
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
func foreignBounds(typeDef ir.TypeDef) (string, bool) {
	switch node := typeDef.(type) {
	case *ir.Model:
		return "model", node != nil && beyondProperties(node.Constraints)
	case *ir.MapT:
		return "map", node != nil && beyondProperties(node.Constraints)
	case *ir.List:
		return "list", node != nil && beyondItems(node.Constraints)
	case *ir.Tuple:
		return "tuple", node != nil && beyondItems(node.Constraints)
	case *ir.Enum:
		return "enum", node != nil && hasBoundBeyondMemberValues(node.ValueType, node.Constraints)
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

// hasBoundBeyondMemberValues reports whether constraints holds a bound that applies to
// no kind of value memberKinds lets an enum of valueType hold
// (ir.ConstraintKeyword.Binds): the length and pattern bounds apply to text and
// bytes, the numeric ones to numbers, and none to a bool or a null, and an
// enum holds no list or object. An undeclared valueType is not asked, as
// checkPrimitiveKinds reports it.
func hasBoundBeyondMemberValues(valueType ir.PrimitiveKind, constraints *ir.Constraints) bool {
	if constraints == nil || !valueType.Valid() {
		return false
	}
	admitted := memberKinds[valueType]
	for keyword := range ir.ConstraintKeywords() {
		if constraints.SetsKeyword(keyword) && !slices.ContainsFunc(admitted, keyword.Binds) {
			return true
		}
	}
	return constraints.UniqueItems
}
