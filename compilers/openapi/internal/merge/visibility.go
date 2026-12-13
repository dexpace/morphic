// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// mergeVisibility folds src's lifecycle visibility into dst under allOf
// intersection semantics (docs/compilers/openapi.md#disjoint-visibility): the
// merged property is visible only in a lifecycle both entries admit.
//
// An empty Only (InvisibleInEveryLifecycle false) means visible in every
// lifecycle, not none, so each side is read as the set it admits before
// intersecting. Disjoint sets (readOnly with writeOnly) intersect to none,
// recorded as InvisibleInEveryLifecycle rather than a conflict because nothing
// is discarded; the fold adds a warning (foldUse).
//
// The result is the same whichever entry arrives as dst, down to the order of
// Only, since allOf gives entry order no meaning (intersectLifecycles).
func mergeVisibility(dst, src ir.Visibility) ir.Visibility {
	switch {
	case dst.InvisibleInEveryLifecycle || src.InvisibleInEveryLifecycle:
		return ir.Visibility{InvisibleInEveryLifecycle: true}
	case len(dst.Only) == 0:
		return src
	case len(src.Only) == 0:
		return dst
	default:
		if only := intersectLifecycles(dst.Only, src.Only); len(only) > 0 {
			return ir.Visibility{Only: only}
		}
		return ir.Visibility{InvisibleInEveryLifecycle: true}
	}
}

// intersectLifecycles returns the lifecycles present in both a and b, or nil
// when they share none; mergeVisibility maps nil to InvisibleInEveryLifecycle,
// not to an empty-but-unrestricted Only.
//
// Both operands are in source order, so the result takes its order from
// whichever sorts first by value, not from which entry was declared first, or
// two spellings of the same lifecycles would intersect to different slices. No
// OpenAPI document reaches a partial overlap today, since
// annotation.EffectiveVisibility yields only identical or disjoint sets, but a
// second visibility source would inherit this contract.
func intersectLifecycles(a, b []ir.Lifecycle) []ir.Lifecycle {
	if slices.Compare(a, b) > 0 {
		a, b = b, a
	}
	inB := make(map[ir.Lifecycle]bool, len(b))
	for _, lifecycle := range b {
		inB[lifecycle] = true
	}
	var out []ir.Lifecycle
	for _, lifecycle := range a {
		if inB[lifecycle] {
			out = append(out, lifecycle)
		}
	}
	return out
}
