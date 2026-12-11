// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// checkDiscriminatorRoutes asserts no decode-only route spells a tag the
// discriminator already routes: by a Mapping entry or, on a union whose Mapping
// is empty, by a variant's type name (docs/ir/models.md#discriminator). A
// decoder takes the first spelling, so the second is dead, and a lowering
// wrote it.
func checkDiscriminatorRoutes(doc *ir.Document) []Violation {
	var vs []Violation
	var names scratchstate.Map[string, bool]
	for id, typeDef := range doc.Types {
		discriminator, union := discriminatorOf(typeDef)
		if discriminator == nil || len(discriminator.DecodeOnlyRoutes) == 0 {
			continue
		}
		var typeNames map[string]bool
		if union != nil {
			typeNames = variantTypeNames(doc, union, names.Emptied())
		}
		for key := range discriminator.DecodeOnlyRoutes {
			first, repeated := firstSpelling(discriminator, typeNames, key)
			if !repeated {
				continue
			}
			vs = append(vs, Violation{
				Code: "ir/discriminator-route-duplicate",
				Message: "discriminator routes the tag " + strconv.Quote(key) +
					" in DecodeOnlyRoutes, a second spelling of the route " + first,
				Path: typePath(id) + ".Discriminator.DecodeOnlyRoutes[" + key + "]",
			})
		}
	}
	return vs
}

// discriminatorOf returns typeDef's discriminator, and typeDef itself where it
// is a union, whose empty Mapping routes by type name.
func discriminatorOf(typeDef ir.TypeDef) (*ir.Discriminator, *ir.Union) {
	switch node := typeDef.(type) {
	case *ir.Union:
		if node == nil {
			return nil, nil
		}
		return node.Discriminator, node
	case *ir.Model:
		if node == nil {
			return nil, nil
		}
		return node.Discriminator, nil
	case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil, nil
}

// variantTypeNames fills names, empty, with the tags union routes a variant by
// its type's name (ir.VariantNameRoute), and returns it.
func variantTypeNames(doc *ir.Document, union *ir.Union, names map[string]bool) map[string]bool {
	for _, variant := range union.Variants {
		if name, byName := ir.VariantNameRoute(union, doc.Types[variant.Type.Target]); byName {
			names[name] = true
		}
	}
	return names
}

// firstSpelling reports whether discriminator already routes key before its
// DecodeOnlyRoutes do, and says by what: a Mapping entry, or one of typeNames,
// the variants' type names an empty Mapping on a union routes by.
func firstSpelling(discriminator *ir.Discriminator, typeNames map[string]bool, key string) (string, bool) {
	if _, mapped := discriminator.Mapping[key]; mapped {
		return "Mapping gives it", true
	}
	if typeNames[key] {
		return "a variant's type name gives it beside an empty Mapping", true
	}
	return "", false
}
