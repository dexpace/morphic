// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"github.com/dexpace/morphic/ir"
)

// checkMaps asserts no model in the type registry is a map and nothing else
// (docs/ir/containers.md). Such a shape is a Map whichever format spelled it,
// so a compiler keeping one a Model gives one construct two shapes, and every
// emitter would have to recognize the map itself. ir.AsMap states the rule, and
// it is the same reading a compiler converts by, so the two cannot disagree.
func checkMaps(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		model, isModel := typeDef.(*ir.Model)
		if !isModel {
			continue // a nil entry is checkRegistryKeys's to report
		}
		if _, isMap := ir.AsMap(model); !isMap {
			continue
		}
		vs = append(vs, Violation{
			Code:    "ir/map-as-model",
			Message: "model is a map and nothing else, which is a Map",
			Path:    typePath(id),
		})
	}
	return vs
}

// checkMapKeys asserts no map or catch-all names the string primitive as its
// key. A nil Key is how both state string keys (docs/ir/containers.md), and
// naming the primitive spells that one key type a second way, which every
// consumer comparing keys would have to know. A nullable string key is another
// type and stays. checkPrimitiveIDs holds the primitive to its one ID, so the
// ID decides.
func checkMapKeys(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		key, field := catchAllKey(typeDef)
		if key == nil || key.Nullable || key.Target != ir.PrimitiveTypeID(ir.PrimitiveString) {
			continue
		}
		vs = append(vs, Violation{
			Code:    "ir/map-key-string",
			Message: "key names the string primitive, which a nil key already states",
			Path:    typePath(id) + "." + field,
		})
	}
	return vs
}

// checkCatchAlls asserts each model's catch-all says one thing about the keys no
// pattern matches (docs/ir/models.md#catch-alls). A Value of nil means no such
// key is allowed, so one with no pattern beside it admits nothing and should be
// no catch-all at all (ir/catch-all-empty). A closed model allows no such key, so
// a Value beside it types keys its closure forbids, and two readers would admit
// different payloads (ir/catch-all-closed).
func checkCatchAlls(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		model, isModel := typeDef.(*ir.Model)
		if !isModel || model == nil || model.AdditionalProperties == nil {
			continue
		}
		extra := model.AdditionalProperties
		switch {
		case extra.Value == nil && len(extra.Patterns) == 0:
			vs = append(vs, Violation{
				Code:    "ir/catch-all-empty",
				Message: "catch-all types no key: it has neither a value nor a pattern",
				Path:    typePath(id) + ".AdditionalProperties",
			})
		case extra.Value != nil && model.AdditionalPropertiesMode == ir.AdditionalClosed:
			vs = append(vs, Violation{
				Code:    "ir/catch-all-closed",
				Message: "closed model types keys beyond its declared members and patterns, which its closure forbids",
				Path:    typePath(id) + ".AdditionalProperties.Value",
			})
		}
	}
	return vs
}

// catchAllKey returns the key typeDef types its members under and the field
// holding it, or nil when typeDef types none: a Map's Key, or the Key of a
// Model's AdditionalProperties.
func catchAllKey(typeDef ir.TypeDef) (*ir.TypeRef, string) {
	switch node := typeDef.(type) {
	case *ir.Map:
		if node != nil {
			return node.Key, "Key"
		}
	case *ir.Model:
		if node != nil && node.AdditionalProperties != nil {
			return node.AdditionalProperties.Key, "AdditionalProperties.Key"
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// No other kind types its members under a key.
	default:
	}
	return nil, ""
}
