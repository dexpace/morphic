// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// checkCatchAllEncodings asserts each entry of a content's CatchAllEncoding
// states something (docs/ir/payloads.md#a-catch-alls-parts): a value, or a
// pattern, since a holder of whose parts the source states nothing has no key
// (ir/catch-all-encoding-empty). Whether a key names a holder among the body's
// shapes is passes.Validate's, and an empty key checkEmptyRefs's.
func checkCatchAllEncodings(*ir.Document) walkCheck {
	return nodeCheck(contentHolders, appendEmptyCatchAlls)
}

// appendEmptyCatchAlls reports each entry of the CatchAllEncoding of content, at
// at, stating neither member, in the order of its keys.
func appendEmptyCatchAlls(vs []Violation, content *ir.Content, at ir.WalkPath) []Violation {
	var empty []ir.TypeID
	for holder, parts := range content.CatchAllEncoding {
		if parts.Value == nil && len(parts.Patterns) == 0 {
			empty = append(empty, holder)
		}
	}
	slices.Sort(empty)
	for _, holder := range empty {
		vs = append(vs, Violation{
			Code:    "ir/catch-all-encoding-empty",
			Message: "catch-all encoding of " + strconv.Quote(string(holder)) + " states neither a value nor a pattern",
			Path:    at.String() + ".CatchAllEncoding[" + string(holder) + "]",
		})
	}
	return vs
}
