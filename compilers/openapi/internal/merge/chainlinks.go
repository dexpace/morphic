// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"math/bits"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// aliasDistance returns how many aliases lie from from itself through the one
// whose Base names to, read off index's depths and links (ir.AliasChainIndex),
// and false where to is no link of from's chain or either chain is cyclic.
func aliasDistance(index *ir.AliasChainIndex, from, to ir.TypeID) (int, bool) {
	fromDepth, fromAcyclic := index.Depth(from)
	toDepth, toAcyclic := index.Depth(to)
	distance := fromDepth - toDepth
	if !fromAcyclic || !toAcyclic || distance <= 0 {
		return 0, false
	}
	link, _ := index.Ancestor(from, distance)
	return distance, link == to
}

// chainReaches reports whether to is a link of from's chain: a Base target on
// it, the type it ends on among them. A cyclic chain reaches none.
func chainReaches(index *ir.AliasChainIndex, from, to ir.TypeID) bool {
	_, reaches := aliasDistance(index, from, to)
	return reaches
}

// sharedAliasBelow returns the first link the chains of a and b, two aliases,
// both name below themselves, nearest a, and false where they share none:
// either chain cyclic, or the two ending apart. node reads the link, which no
// primitive may be.
func sharedAliasBelow(index *ir.AliasChainIndex, node func(ir.TypeID) (ir.TypeDef, bool), a, b ir.TypeID) (ir.TypeID, bool) {
	aDepth, aAcyclic := index.Depth(a)
	bDepth, bAcyclic := index.Depth(b)
	aEnd, _ := index.End(a)
	bEnd, _ := index.End(b)
	if !aAcyclic || !bAcyclic || aDepth == 0 || bDepth == 0 || aEnd != bEnd {
		return "", false
	}
	x, _ := index.Ancestor(a, 1)
	y, _ := index.Ancestor(b, 1)
	shared := lowestCommonAlias(index, x, aDepth-1, y, bDepth-1)
	if typeDef, _ := node(shared); isPrimitive(typeDef) {
		return "", false
	}
	return shared, true
}

// lowestCommonAlias returns the nearest type x and y, links of one acyclic
// chain end at depths xDepth and yDepth, both are or lie above on their
// chains: the deeper lifted to the other's depth, then both lifted by each
// power of two, greatest first, that leaves them apart.
func lowestCommonAlias(index *ir.AliasChainIndex, x ir.TypeID, xDepth int, y ir.TypeID, yDepth int) ir.TypeID {
	if xDepth < yDepth {
		x, xDepth, y, yDepth = y, yDepth, x, xDepth
	}
	x, _ = index.Ancestor(x, xDepth-yDepth)
	if x == y {
		return x
	}
	for k := bits.Len(uint(yDepth)) - 1; k >= 0; k-- {
		upX, xOK := index.Ancestor(x, 1<<k)
		upY, yOK := index.Ancestor(y, 1<<k)
		if xOK && yOK && upX != upY {
			x, y = upX, upY
		}
	}
	up, _ := index.Ancestor(x, 1)
	return up
}

// isPrimitive reports whether typeDef is a primitive.
func isPrimitive(typeDef ir.TypeDef) bool {
	_, primitive := typeDef.(*ir.Primitive)
	return primitive
}

// aliasRunSummaries holds, for each alias of an index's acyclic chains and each
// power of two up to its depth, the join of what that many aliases from it up
// its chain add, so the join over the aliases between two costs O(log n)
// joins. joinSummaries must be associative; it takes the nearer summary
// first. Each alias is summarized once, read through node. Like its index, it
// is not safe for concurrent use.
type aliasRunSummaries[T any] struct {
	index        *ir.AliasChainIndex
	node         func(ir.TypeID) (ir.TypeDef, bool)
	aliasSummary func(*ir.Scalar) T
	combineRuns  func(T, T) T
	// segments holds, for each alias summarized, the join of the 2^k aliases
	// from it up its chain at k.
	segments map[ir.TypeID][]T
}

// newAliasRunSummaries summarizes each alias node reads by linkSummary and joins
// two adjacent runs of aliases by joinSummaries, the nearer first.
func newAliasRunSummaries[T any](index *ir.AliasChainIndex, node func(ir.TypeID) (ir.TypeDef, bool), aliasSummary func(*ir.Scalar) T,
	combineRuns func(T, T) T,
) *aliasRunSummaries[T] {
	return &aliasRunSummaries[T]{index: index, node: node, aliasSummary: aliasSummary, combineRuns: combineRuns, segments: map[ir.TypeID][]T{}}
}

// summaryBetween is the join over the aliases from from itself through the alias
// whose Base names to, both included, nearest first; false where to is no link
// of from's chain or the chain is cyclic.
func (joins *aliasRunSummaries[T]) summaryBetween(from, to ir.TypeID) (T, bool) {
	var joined T
	distance, reaches := aliasDistance(joins.index, from, to)
	if !reaches {
		return joined, false
	}
	at, first := from, true
	for k := 0; distance > 0; k++ {
		if distance&1 != 0 {
			segment := joins.segment(at, k)
			if first {
				joined, first = segment, false
			} else {
				joined = joins.combineRuns(joined, segment)
			}
			at, _ = joins.index.Ancestor(at, 1<<k)
		}
		distance >>= 1
	}
	return joined, true
}

// segment returns the join of the 2^k aliases from the acyclic alias at up
// its chain, summarizing first every alias between it and the nearest alias
// above it already summarized, from the top: an alias's segments join its own
// with those of aliases above it, so each is built once.
func (joins *aliasRunSummaries[T]) segment(at ir.TypeID, k int) T {
	if segments, built := joins.segments[at]; built {
		return segments[k]
	}
	var path []ir.TypeID
	for cursor := at; ; {
		if depth, _ := joins.index.Depth(cursor); depth == 0 {
			break
		}
		if _, built := joins.segments[cursor]; built {
			break
		}
		path = append(path, cursor)
		cursor, _ = joins.index.Ancestor(cursor, 1)
	}
	for _, alias := range slices.Backward(path) {
		joins.summarize(alias)
	}
	return joins.segments[at][k]
}

// summarize builds the segments of the alias at, every alias above it
// summarized already: one for each power of two up to its depth.
func (joins *aliasRunSummaries[T]) summarize(at ir.TypeID) {
	depth, _ := joins.index.Depth(at)
	typeDef, _ := joins.node(at)
	scalar, _ := typeDef.(*ir.Scalar)
	segments := make([]T, bits.Len(uint(depth)))
	segments[0] = joins.aliasSummary(scalar)
	for k := 1; k < len(segments); k++ {
		half, _ := joins.index.Ancestor(at, 1<<(k-1))
		segments[k] = joins.combineRuns(segments[k-1], joins.segments[half][k-1])
	}
	joins.segments[at] = segments
}
