// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// AliasChainStep computes a per-alias value over an [AliasChainIndex]: AtEnd
// reads the type a chain ends on, and FromNext steps an alias from its scalar
// and its Base target's value.
type AliasChainStep[T any] interface {
	AtEnd(TypeID, TypeDef) T
	FromNext(*Scalar, T) T
}

// AliasChainValues holds a per-alias value over an [AliasChainIndex]: each
// alias steps once through an [AliasChainStep], and each chain end evaluates
// once, however many queries reach them. A nil or zero value answers false for
// every ID. It is not safe for concurrent use.
type AliasChainValues[T any] struct {
	index *AliasChainIndex
	step  AliasChainStep[T]
	// values holds each entry's value once settled, by its place in the index.
	values map[int]T
}

// NewAliasChainValues returns a memo computing values over index with step.
// Each value is held for the life of the memo, so step must read only facts
// that stay unchanged while queried. A nil index or nil step yields a memo
// whose ValueFor always returns false.
func NewAliasChainValues[T any](index *AliasChainIndex, step AliasChainStep[T]) *AliasChainValues[T] {
	return &AliasChainValues[T]{index: index, step: step}
}

// ValueFor returns id's value, and false where memo, index, or step is nil, or
// where id's chain is cyclic or ends on a type the registry does not hold, a
// typed nil among them. An id naming no alias evaluates as an end.
func (memo *AliasChainValues[T]) ValueFor(id TypeID) (T, bool) {
	var none T
	if memo == nil || memo.index == nil || memo.step == nil {
		return none, false
	}
	start, read := memo.index.at[id]
	if !read {
		typeDef, held := memo.index.lookupNode(id)
		if !held {
			return none, false
		}
		start = memo.index.settledNode(id, typeDef)
	}
	entry := &memo.index.entries[start]
	end := start
	if entry.scalar != nil {
		end = entry.end
	}
	if entry.cyclic || memo.index.entries[end].typeDef == nil {
		return none, false
	}
	if value, settled := memo.values[start]; settled {
		return value, true
	}
	if memo.values == nil {
		memo.values = map[int]T{}
	}
	var path []int
	at := start
	for at != end {
		if _, settled := memo.values[at]; settled {
			break
		}
		path = append(path, at)
		at = memo.index.entries[at].jumps[0]
	}
	value, settled := memo.values[at]
	if !settled {
		value = memo.step.AtEnd(memo.index.entries[end].id, memo.index.entries[end].typeDef)
		memo.values[end] = value
	}
	for _, entryIndex := range slices.Backward(path) {
		value = memo.step.FromNext(memo.index.entries[entryIndex].scalar, value)
		memo.values[entryIndex] = value
	}
	return value, true
}
