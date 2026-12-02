// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// AliasChainIndex answers, for every alias a run reads, what its chain gives:
// the type it stands for, how deep the alias sits above it, and each link
// above it at a distance. A link is a Base target on the chain, so an alias
// is no link of its own. It reads each type once, through its lookup, and
// settles each alias once, by path settling, keeping jump links to its
// ancestors at powers of two: a chain end costs O(1), and a link at a
// distance O(log n). It is not safe for concurrent use.
type AliasChainIndex struct {
	node func(TypeID) (TypeDef, bool)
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
	// jumps holds, for a settled alias on no cycle, the entry 2^k links up its
	// chain at k: its Base target at 0, and nothing past the chain's end.
	jumps []int
	// end is, for a settled alias, the entry of the type its chain stands for,
	// or on a cyclic chain the first one its walk meets twice.
	end int
	// depth is how many aliases a settled alias on no cycle is above its end:
	// 1 for one whose Base names the end. It is 0 for a type that is no alias.
	depth int
	state aliasChainState
	// cyclic reports that a settled alias's chain meets one ID twice.
	cyclic bool
}

// aliasChainState is how far an index has read one entry.
type aliasChainState uint8

const (
	// chainUnsettled is an alias no walk has settled.
	chainUnsettled aliasChainState = iota
	// chainOnPath is an alias on the path the walk is settling.
	chainOnPath
	// chainSettled is an alias whose chain is read, or a type that is no
	// alias.
	chainSettled
)

// NewAliasChainIndex returns an index over the types node finds. It reads
// nothing until asked.
func NewAliasChainIndex(node func(TypeID) (TypeDef, bool)) *AliasChainIndex {
	return &AliasChainIndex{node: node, at: map[TypeID]int{}}
}

// End returns the type id's chain stands for: id itself where id names no
// alias, else its chain end, which a Base naming a type the registry does not
// hold ends at that ID. A cyclic chain has no end: cyclic is true, and the ID
// returned is the first its walk from id meets twice.
func (index *AliasChainIndex) End(id TypeID) (end TypeID, cyclic bool) {
	entry := &index.entries[index.settled(id)]
	if entry.scalar == nil {
		return id, false
	}
	return index.entries[entry.end].id, entry.cyclic
}

// Depth returns how many aliases lie from id to its chain's end, 1 for an
// alias whose Base names the end and 0 for a type that is no alias, and false
// for an alias whose chain is cyclic, which has no end to count to.
func (index *AliasChainIndex) Depth(id TypeID) (int, bool) {
	entry := &index.entries[index.settled(id)]
	return entry.depth, !entry.cyclic
}

// Ancestor returns the link distance Bases up id's chain: id itself at 0, its
// Base target at 1, its chain's end at its depth (Depth). It is false where
// distance is negative or past the depth, or the chain is cyclic. It follows
// one jump link per bit of distance, so a power of two costs one step.
func (index *AliasChainIndex) Ancestor(id TypeID, distance int) (TypeID, bool) {
	at := index.settled(id)
	entry := &index.entries[at]
	if entry.cyclic || distance < 0 || distance > entry.depth {
		return "", false
	}
	return index.entries[index.ancestor(at, distance)].id, true
}

// ancestor returns the entry distance links up the chain of the acyclic entry
// at, distance at most its depth.
func (index *AliasChainIndex) ancestor(at, distance int) int {
	for k := 0; distance > 0; k++ {
		if distance&1 != 0 {
			at = index.entries[at].jumps[k]
		}
		distance >>= 1
	}
	return at
}

// entryOf returns the entry of id, reading id's node the first time it is
// asked.
func (index *AliasChainIndex) entryOf(id TypeID) int {
	if at, read := index.at[id]; read {
		return at
	}
	entry := aliasChainEntry{id: id}
	if typeDef, held := index.node(id); held && !IsNilTypeDef(typeDef) {
		if scalar, alias := typeDef.(*Scalar); alias && scalar.Base != nil {
			entry.scalar = scalar
		} else {
			entry.typeDef = typeDef
		}
	}
	if entry.scalar == nil {
		entry.state = chainSettled
	}
	at := len(index.entries)
	index.at[id] = at
	index.entries = append(index.entries, entry)
	return at
}

// settled returns the entry of id with its chain settled: every alias on the
// way to the first type that is no alias, one settled already, or one the walk
// met before, which closes a cycle, is settled from the one above it.
func (index *AliasChainIndex) settled(id TypeID) int {
	start := index.entryOf(id)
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
// walk meets twice, so it stands for itself. It returns the aliases before the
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

// settleAbove settles the alias at from the settled entry its Base names.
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
	entry.jumps = append(make([]int, 0, bitLength(entry.depth)), next)
	for k := 0; 2<<k <= entry.depth; k++ {
		entry.jumps = append(entry.jumps, index.entries[entry.jumps[k]].jumps[k])
	}
}

// bitLength returns how many binary digits n takes, n positive.
func bitLength(value int) int {
	length := 0
	for ; value > 0; value >>= 1 {
		length++
	}
	return length
}
