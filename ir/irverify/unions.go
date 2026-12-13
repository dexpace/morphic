// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"github.com/dexpace/morphic/ir"
)

// checkUnions asserts every union in the type registry has a variant and is
// in a tag mode docs/ir/unions.md defines. A union of none is a type no value
// inhabits, so a lowering dropped every variant it meant to add; one carrying a
// Discriminator without WireTagged reads under docs/ir/unions.md#tag-modes as
// untagged, so a consumer ignores its tag. Both are a lowering's defects: a
// Violation, not an ir.Diagnostic.
//
// Two shapes pass, since valid documents produce them: one variant, which
// `oneOf: [{$ref: X}]` lowers to and invariant #2 keeps; and two variants
// naming one target, degenerate rather than impossible.
func checkUnions(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		if ir.IsNilTypeDef(typeDef) {
			continue // checkRegistryKeys reports the nil entry itself
		}
		union, isUnion := typeDef.(*ir.Union)
		if !isUnion {
			continue
		}
		if len(union.Variants) == 0 {
			vs = append(vs, Violation{
				Code:    "ir/union-no-variants",
				Message: "union declares no variants, so no value inhabits it",
				Path:    typePath(id),
			})
		}
		if union.Discriminator != nil && !union.WireTagged {
			vs = append(vs, Violation{
				Code:    "ir/union-discriminator-untagged",
				Message: "union carries a discriminator but is not WireTagged, a tag mode docs/ir/unions.md does not define",
				Path:    typePath(id),
			})
		}
	}
	return vs
}
