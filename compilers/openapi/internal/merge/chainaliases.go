// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"math/bits"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// aliasDistance returns how many aliases lie from from itself through the one
// whose Base names to, and false where to is not on from's chain or either
// chain is cyclic.
func aliasDistance(index *ir.AliasChainIndex, from, to ir.TypeID) (int, bool) {
	fromDepth, fromAcyclic := index.Depth(from)
	toDepth, toAcyclic := index.Depth(to)
	distance := fromDepth - toDepth
	if !fromAcyclic || !toAcyclic || distance <= 0 {
		return 0, false
	}
	ancestor, _ := index.Ancestor(from, distance)
	return distance, ancestor == to
}

// chainContains reports whether to is on from's chain: a Base target on it,
// the type it ends on among them. A cyclic chain contains none.
func chainContains(index *ir.AliasChainIndex, from, to ir.TypeID) bool {
	_, contains := aliasDistance(index, from, to)
	return contains
}

// sharedAliasBelow returns the first node the chains of first and second, two
// aliases, both name below themselves, nearest first, and false where they
// share none or it is a primitive.
func sharedAliasBelow(index *ir.AliasChainIndex, lookup ir.TypeLookup, first, second ir.TypeID) (ir.TypeID, bool) {
	firstDepth, firstAcyclic := index.Depth(first)
	secondDepth, secondAcyclic := index.Depth(second)
	firstEnd, _ := index.End(first)
	secondEnd, _ := index.End(second)
	if !firstAcyclic || !secondAcyclic || firstDepth == 0 || secondDepth == 0 || firstEnd != secondEnd {
		return "", false
	}
	firstBase, _ := index.Ancestor(first, 1)
	secondBase, _ := index.Ancestor(second, 1)
	shared := lowestCommonAlias(index, firstBase, firstDepth-1, secondBase, secondDepth-1)
	if typeDef, _ := lookup(shared); isPrimitive(typeDef) {
		return "", false
	}
	return shared, true
}

// lowestCommonAlias returns the nearest type first and second, at depths
// firstDepth and secondDepth on chains ending on one acyclic end, both are or
// lie above: the deeper lifted to the other's depth, then both lifted by each
// power of two, greatest first, that leaves them apart.
func lowestCommonAlias(index *ir.AliasChainIndex, first ir.TypeID, firstDepth int, second ir.TypeID, secondDepth int) ir.TypeID {
	if firstDepth < secondDepth {
		first, firstDepth, second, secondDepth = second, secondDepth, first, firstDepth
	}
	first, _ = index.Ancestor(first, firstDepth-secondDepth)
	if first == second {
		return first
	}
	for bit := bits.Len(uint(secondDepth)) - 1; bit >= 0; bit-- {
		upFirst, firstOK := index.Ancestor(first, 1<<bit)
		upSecond, secondOK := index.Ancestor(second, 1<<bit)
		if firstOK && secondOK && upFirst != upSecond {
			first, second = upFirst, upSecond
		}
	}
	up, _ := index.Ancestor(first, 1)
	return up
}

// isPrimitive reports whether typeDef is a primitive.
func isPrimitive(typeDef ir.TypeDef) bool {
	_, primitive := typeDef.(*ir.Primitive)
	return primitive
}

// aliasRunSummaries holds, for each alias of an index's acyclic chains and each
// power of two up to its depth, the combination of what that many aliases from
// it up its chain add, so the combination over the aliases between two costs
// O(log n) combinations. combineRuns must be associative; it takes the nearer
// summary first. Like its index, it is not safe for concurrent use.
type aliasRunSummaries[T any] struct {
	index        *ir.AliasChainIndex
	lookup       ir.TypeLookup
	aliasSummary func(*ir.Scalar) T
	combineRuns  func(T, T) T
	// segments holds, for each alias summarized, the combination of the 2^k
	// aliases from it up its chain at k.
	segments map[ir.TypeID][]T
}

// newAliasRunSummaries summarizes each alias lookup reads by aliasSummary and
// combines two adjacent runs of aliases by combineRuns, the nearer first.
func newAliasRunSummaries[T any](index *ir.AliasChainIndex, lookup ir.TypeLookup, aliasSummary func(*ir.Scalar) T,
	combineRuns func(T, T) T,
) *aliasRunSummaries[T] {
	return &aliasRunSummaries[T]{index: index, lookup: lookup, aliasSummary: aliasSummary, combineRuns: combineRuns, segments: map[ir.TypeID][]T{}}
}

// summaryBetween is the combination over the aliases from from itself through
// the alias whose Base names to, both included, nearest first; false where to
// is not on from's chain or the chain is cyclic.
func (summaries *aliasRunSummaries[T]) summaryBetween(from, to ir.TypeID) (T, bool) {
	var combined T
	distance, contains := aliasDistance(summaries.index, from, to)
	if !contains {
		return combined, false
	}
	at, first := from, true
	for k := 0; distance > 0; k++ {
		if distance&1 != 0 {
			segment := summaries.segment(at, k)
			if first {
				combined, first = segment, false
			} else {
				combined = summaries.combineRuns(combined, segment)
			}
			at, _ = summaries.index.Ancestor(at, 1<<k)
		}
		distance >>= 1
	}
	return combined, true
}

// segment returns the combination of the 2^step aliases from the acyclic alias
// at up its chain, summarizing first, from the top, every alias between it and
// the nearest one above it already summarized, so each is built once.
func (summaries *aliasRunSummaries[T]) segment(at ir.TypeID, step int) T {
	if segments, built := summaries.segments[at]; built {
		return segments[step]
	}
	var path []ir.TypeID
	for cursor := at; ; {
		if depth, _ := summaries.index.Depth(cursor); depth == 0 {
			break
		}
		if _, built := summaries.segments[cursor]; built {
			break
		}
		path = append(path, cursor)
		cursor, _ = summaries.index.Ancestor(cursor, 1)
	}
	for _, alias := range slices.Backward(path) {
		summaries.summarize(alias)
	}
	return summaries.segments[at][step]
}

// summarize builds the segments of the alias at, every alias above it
// summarized already: one for each power of two up to its depth.
func (summaries *aliasRunSummaries[T]) summarize(at ir.TypeID) {
	depth, _ := summaries.index.Depth(at)
	typeDef, _ := summaries.lookup(at)
	scalar, _ := typeDef.(*ir.Scalar)
	segments := make([]T, bits.Len(uint(depth)))
	segments[0] = summaries.aliasSummary(scalar)
	for k := 1; k < len(segments); k++ {
		half, _ := summaries.index.Ancestor(at, 1<<(k-1))
		segments[k] = summaries.combineRuns(segments[k-1], summaries.segments[half][k-1])
	}
	summaries.segments[at] = segments
}
