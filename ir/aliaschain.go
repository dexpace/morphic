// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"math/bits"
	"slices"
)

// AliasChainIndex answers, for every alias a run reads, the type its chain
// names, how deep the alias sits above it, and the node at a distance up it.
// It reads each alias once and settles it once, keeping jumps to its ancestors
// at powers of two: a chain end costs O(1), and a node at a distance O(log n).
// A nil index, zero value, or nil lookup treats the registry as empty. It is
// not safe for concurrent use.
type AliasChainIndex struct {
	lookup TypeLookup
	// at places each type read in entries.
	at      map[TypeID]int
	entries []aliasChainEntry
}

// aliasChainEntry is one type an index has read: an alias scalar, or a type
// that is none, which ends every chain reaching it.
type aliasChainEntry struct {
	id TypeID
	// scalar is the alias, nil for a type that is none.
	scalar *Scalar
	// typeDef is a type that is no alias, nil where the registry holds no node
	// at id, a typed nil among them.
	typeDef TypeDef
	// jumps holds, for a settled alias on no cycle, the entry 2^k hops up its
	// chain at k: its Base target at 0, and nothing past the chain's end.
	jumps []int
	// end is, for a settled alias, the entry of the type its chain names, or on
	// a cyclic chain the first one its walk meets twice.
	end int
	// depth is how many aliases a settled alias on no cycle is above its end:
	// 1 for one whose Base names the end. It is 0 for a type that is no alias.
	depth int
	state aliasChainState
	// cyclic reports that a settled alias's chain meets one ID twice.
	cyclic bool
}

// aliasChainState is how far an index has read one entry. Its zero value is
// chainUnsettled.
type aliasChainState uint8

const (
	// chainUnsettled is the zero default: an alias no walk has settled.
	chainUnsettled aliasChainState = iota
	// chainOnPath is an alias on the path the walk is settling.
	chainOnPath
	// chainSettled is an alias whose chain is read, or a type that is no
	// alias.
	chainSettled
)

// NewAliasChainIndex returns an index over the types lookup finds. It reads
// nothing until asked, and a nil lookup treats the registry as empty.
func NewAliasChainIndex(lookup TypeLookup) *AliasChainIndex {
	return &AliasChainIndex{lookup: lookup}
}

// End returns the type id's chain names: id itself where id names no alias,
// else its chain end, which a Base naming a type the registry does not hold
// ends at that ID. A cyclic chain has no end: cyclic is true, and the ID
// returned is the first its walk from id meets twice.
func (index *AliasChainIndex) End(id TypeID) (end TypeID, cyclic bool) {
	at, isAlias := index.settledIfAlias(id)
	if !isAlias {
		return id, false
	}
	entry := &index.entries[at]
	return index.entries[entry.end].id, entry.cyclic
}

// Depth returns how many aliases lie from id to its chain's end, 1 for an
// alias whose Base names the end and 0 for a type that is no alias, and false
// for an alias whose chain is cyclic, which has no end to count to.
func (index *AliasChainIndex) Depth(id TypeID) (int, bool) {
	at, isAlias := index.settledIfAlias(id)
	if !isAlias {
		return 0, true
	}
	entry := &index.entries[at]
	return entry.depth, !entry.cyclic
}

// Ancestor returns the node distance Bases up id's chain: id itself at 0, its
// Base target at 1, its chain's end at its depth (Depth). It is false where
// distance is negative or past the depth, or the chain is cyclic. It follows
// one jump per bit of distance, so a power of two costs one step.
func (index *AliasChainIndex) Ancestor(id TypeID, distance int) (TypeID, bool) {
	at, isAlias := index.settledIfAlias(id)
	if !isAlias {
		if distance == 0 {
			return id, true
		}
		return "", false
	}
	entry := &index.entries[at]
	if entry.cyclic || distance < 0 || distance > entry.depth {
		return "", false
	}
	return index.entries[index.ancestor(at, distance)].id, true
}

// AdmitsNullAlone reports whether ref admits null and nothing else: ref is
// nullable and its target, read through alias scalars, resolves cleanly to a
// closed empty [Enum] ([IsEmptyEnum]). A nil index or lookup returns false.
func (index *AliasChainIndex) AdmitsNullAlone(ref TypeRef) bool {
	if !ref.Nullable || index == nil {
		return false
	}
	if at, read := index.at[ref.Target]; read {
		entry := &index.entries[at]
		if entry.cyclic {
			return false
		}
		if entry.scalar != nil {
			entry = &index.entries[entry.end]
		}
		return IsEmptyEnum(entry.typeDef)
	}
	typeDef, held := index.lookupNode(ref.Target)
	if !held {
		return false
	}
	scalar, isScalar := typeDef.(*Scalar)
	if !isScalar || scalar.Base == nil {
		return IsEmptyEnum(typeDef)
	}
	entry := &index.entries[index.settledAlias(ref.Target, scalar)]
	return !entry.cyclic && IsEmptyEnum(index.entries[entry.end].typeDef)
}

// ancestor returns the entry distance hops up the chain of the acyclic entry
// at, distance at most its depth.
func (index *AliasChainIndex) ancestor(at, distance int) int {
	for bit := 0; distance > 0; bit++ {
		if distance&1 != 0 {
			at = index.entries[at].jumps[bit]
		}
		distance >>= 1
	}
	return at
}

// lookupNode returns the non-nil node lookup holds at id, or false when index
// or lookup is nil, id is absent, or the stored entry is a typed nil.
func (index *AliasChainIndex) lookupNode(id TypeID) (TypeDef, bool) {
	if index == nil || index.lookup == nil {
		return nil, false
	}
	typeDef, held := index.lookup(id)
	if !held || IsNilTypeDef(typeDef) {
		return nil, false
	}
	return typeDef, true
}

// settledIfAlias returns the settled entry index for id when id names an alias
// scalar, and false when id is missing or names a non-alias node without
// allocating an entry for uncached non-aliases.
func (index *AliasChainIndex) settledIfAlias(id TypeID) (int, bool) {
	if index == nil {
		return 0, false
	}
	if at, read := index.at[id]; read {
		return at, index.entries[at].scalar != nil
	}
	typeDef, held := index.lookupNode(id)
	if !held {
		return 0, false
	}
	scalar, isScalar := typeDef.(*Scalar)
	if !isScalar || scalar.Base == nil {
		return 0, false
	}
	return index.settledAlias(id, scalar), true
}

// settledNode records typeDef for an uncached id, settling its chain if it is
// an alias scalar, and returns its entry index.
func (index *AliasChainIndex) settledNode(id TypeID, typeDef TypeDef) int {
	if scalar, isScalar := typeDef.(*Scalar); isScalar && scalar.Base != nil {
		return index.settledAlias(id, scalar)
	}
	return index.appendEntry(aliasChainEntry{id: id, typeDef: typeDef, state: chainSettled})
}

// appendEntry appends entry to index.entries, lazily initializing index.at,
// and returns its index.
func (index *AliasChainIndex) appendEntry(entry aliasChainEntry) int {
	if index.at == nil {
		index.at = map[TypeID]int{}
	}
	at := len(index.entries)
	index.at[entry.id] = at
	index.entries = append(index.entries, entry)
	return at
}

// entryOf returns the entry of id, reading id's node the first time it is
// asked along a chain walk.
func (index *AliasChainIndex) entryOf(id TypeID) int {
	if at, read := index.at[id]; read {
		return at
	}
	entry := aliasChainEntry{id: id}
	if typeDef, held := index.lookupNode(id); held {
		if scalar, alias := typeDef.(*Scalar); alias && scalar.Base != nil {
			entry.scalar = scalar
		} else {
			entry.typeDef = typeDef
		}
	}
	if entry.scalar == nil {
		entry.state = chainSettled
	}
	return index.appendEntry(entry)
}

// settledAlias inserts the uncached alias scalar at id and settles its chain:
// every alias on the way to the first type that is no alias, one settled
// already, or one the walk met before, which closes a cycle, is settled from
// the one above it.
func (index *AliasChainIndex) settledAlias(id TypeID, scalar *Scalar) int {
	start := index.appendEntry(aliasChainEntry{id: id, scalar: scalar})
	var path []int
	at := start
	for index.entries[at].state == chainUnsettled {
		index.entries[at].state = chainOnPath
		path = append(path, at)
		at = index.entryOf(index.entries[at].scalar.Base.Target)
	}
	if index.entries[at].state == chainOnPath {
		path = index.settleCycle(path, at)
	}
	for _, above := range slices.Backward(path) {
		index.settleAbove(above, at)
		at = above
	}
	return start
}

// settleCycle settles the aliases of path from closing, which path holds and
// the last of path names again, to path's end: each is the first ID its own
// walk meets twice, so it names itself. It returns the aliases before the
// cycle, left for settleAbove.
func (index *AliasChainIndex) settleCycle(path []int, closing int) []int {
	first := len(path) - 1
	for path[first] != closing {
		first--
	}
	for _, at := range path[first:] {
		entry := &index.entries[at]
		entry.state, entry.end, entry.cyclic = chainSettled, at, true
	}
	return path[:first]
}

// settleAbove settles the alias at from next, the settled entry its Base
// names.
func (index *AliasChainIndex) settleAbove(at, next int) {
	entry, below := &index.entries[at], index.entries[next]
	entry.state = chainSettled
	if below.scalar == nil {
		entry.end, entry.depth, entry.jumps = next, 1, []int{next}
		return
	}
	entry.end, entry.cyclic = below.end, below.cyclic
	if below.cyclic {
		return
	}
	entry.depth = below.depth + 1
	entry.jumps = append(make([]int, 0, bits.Len(uint(entry.depth))), next)
	for bit := 0; 2<<bit <= entry.depth; bit++ {
		entry.jumps = append(entry.jumps, index.entries[entry.jumps[bit]].jumps[bit])
	}
}
