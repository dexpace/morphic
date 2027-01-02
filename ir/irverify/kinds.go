// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// checkPrimitiveKinds asserts every primitive names a kind ir declares, as do
// every enum's ValueType and every literal stating one.
//
// checkPrimitiveIDs cannot reach this: it asks the ID to agree with the kind,
// and an invented kind agrees with itself (GitHub #240). An emitter switches on
// PrimitiveKind to pick a target type, so an undeclared kind is one it can
// neither lower nor report usefully.
//
// Nothing rejects it earlier: PrimitiveKind is a plain string type with no
// UnmarshalJSONFrom, so a decoded or foreign document carries an invented kind
// in unchallenged. checkPrimitiveIDs also reports an empty kind at the wrong
// ID.
func checkPrimitiveKinds(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		if ir.IsNilTypeDef(typeDef) {
			continue // checkRegistryKeys reports the nil entry itself
		}
		switch node := typeDef.(type) {
		case *ir.Primitive:
			vs = append(vs, undeclaredKind(node.PrimitiveKind, "primitive carries", id, "")...)
		case *ir.Enum:
			vs = append(vs, undeclaredKind(node.ValueType, "enum's value type is", id, ".ValueType")...)
		case *ir.Literal:
			if node.ValueType != "" { // a list or an object has no primitive
				vs = append(vs, undeclaredKind(node.ValueType, "literal's value type is", id, ".ValueType")...)
			}
		case *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
			// No other node names a PrimitiveKind.
		default:
		}
	}
	return vs
}

// undeclaredKind reports kind, said of by what, at field of the type id names,
// unless ir declares it. It builds nothing for a declared kind, so a clean node
// costs no allocation.
func undeclaredKind(kind ir.PrimitiveKind, what string, id ir.TypeID, field string) []Violation {
	if kind.Valid() {
		return nil
	}
	return []Violation{{
		Code:    "ir/unknown-primitive-kind",
		Message: what + " undeclared kind " + strconv.Quote(string(kind)),
		Path:    typePath(id) + field,
	}}
}

// checkAuthKinds asserts every interned auth scheme has a kind ir declares.
//
// Nothing else looks at what a scheme says (checkRegistryKeys and checkIDs hold
// only its key and ID shape), so an empty or misspelled kind verifies like
// oauth2 (GitHub #295). Kind is the only AuthScheme field backed by a declared
// constant set.
//
// This is the class-level guard for a defect one compiler already reports at
// the source (GitHub #294, #296): that report covers a spec spelling the shape,
// and this covers a compiler that mints it from a clean spec.
func checkAuthKinds(doc *ir.Document) []Violation {
	var vs []Violation
	for id, scheme := range doc.Auth {
		if scheme.Kind.Valid() {
			continue
		}
		vs = append(vs, Violation{
			Code:    "ir/unknown-auth-kind",
			Message: "auth scheme names undeclared mechanism " + strconv.Quote(string(scheme.Kind)),
			Path:    "auth[" + string(id) + "]",
		})
	}
	return vs
}
