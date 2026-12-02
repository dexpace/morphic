// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
)

// writtenBefore reports whether a is written before b (compareSourceOrder).
func writtenBefore(a, b ir.Provenance) bool {
	return compareSourceOrder(a, b) < 0
}

// writtenOrder returns the indices of decls in the order their places are
// written (fieldPlace, compareSourceOrder), one written before another
// first and two written at one place as decls holds them: the one order a
// fold's cut and a cycle's fold read declarations in.
func writtenOrder(merger *Merger, decls []declaration) []int {
	places, order := make([]ir.Provenance, len(decls)), make([]int, len(decls))
	for i, declarationValue := range decls {
		places[i], order[i] = fieldPlace(merger, declarationValue, fieldGivenTogether), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareSourceOrder(places[a], places[b]) })
	return order
}

// compareSourceOrder orders two places as a document set is written: by the
// document listed first, which the load phase orders by name, not as
// declarations reach it, then by pointer (provenance.ComparePointers). Two
// files each holding one schema write the same pointers.
func compareSourceOrder(a, b ir.Provenance) int {
	return cmp.Or(cmp.Compare(a.Source, b.Source), provenance.ComparePointers(a.Pointer, b.Pointer))
}

// compareWrittenTargets orders two nodes, a written at aAt and b at bAt, as a
// fold names the least of nodes alike: by where each is written
// (compareSourceOrder), then by ID, which orders two written at one place.
func compareWrittenTargets(a ir.TypeID, aAt ir.Provenance, b ir.TypeID, bAt ir.Provenance) int {
	return cmp.Or(compareSourceOrder(aAt, bAt), strings.Compare(string(a), string(b)))
}
