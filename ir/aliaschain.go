// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// AliasChainIndex answers, for every alias a run reads, what its chain gives:
// the type it stands for, whether a Base on the way admits null, and the links
// it shares with another chain. A link is a Base target on the chain, so an
// alias is no link of its own. It reads each type once, through its lookup,
// and settles each alias once, by path settling, keeping jump links to its
// ancestors at powers of two: a chain end costs O(1), and a question between
// two links O(log n). It is not safe for concurrent use.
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
	// nullable reports that a Base on a settled alias's chain admits null.
	nullable bool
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

// ChainEnd is the type id's chain stands for, from the settled index: id itself
// where it names no alias, else the type at the end of its chain, nullable
// where a Base on the way admits null, and cyclic where an ID repeated. A
// chain stopping on an alias stands for that link's Base target: on a cycle
// the first ID met twice, past a Base naming nothing that ID.
func (index *AliasChainIndex) ChainEnd(id TypeID) (end TypeID, nullable bool, cyclic bool) {
	entry := &index.entries[index.settled(id)]
	if entry.scalar == nil {
		return id, false, false
	}
	return index.entries[entry.end].id, entry.nullable, entry.cyclic
}

// ChainReaches reports whether to is a link of from's chain: a Base target on
// it, the type it ends on among them. A cyclic chain reaches none.
func (index *AliasChainIndex) ChainReaches(from, to TypeID) bool {
	_, reaches := index.linkDistance(from, to)
	return reaches
}

// NearestSharedLink returns the first link both chains name, nearest the
// first, no primitive end counted, and false where they share none, a type
// that is no alias or a cyclic chain among them.
func (index *AliasChainIndex) NearestSharedLink(a, b TypeID) (TypeID, bool) {
	x, y := index.settled(a), index.settled(b)
	if !index.acyclicAlias(x) || !index.acyclicAlias(y) || index.entries[x].end != index.entries[y].end {
		return "", false
	}
	shared := index.lowestCommonLink(index.entries[x].jumps[0], index.entries[y].jumps[0])
	if _, primitive := index.entries[shared].typeDef.(*Primitive); primitive {
		return "", false
	}
	return index.entries[shared].id, true
}

// linkDistance returns how many aliases lie from from itself through the one
// whose Base names to, and false where to is no link of from's chain.
func (index *AliasChainIndex) linkDistance(from, to TypeID) (int, bool) {
	x, y := index.settled(from), index.settled(to)
	if !index.acyclicAlias(x) || index.entries[y].cyclic {
		return 0, false
	}
	distance := index.entries[x].depth - index.entries[y].depth
	if distance <= 0 || index.ancestor(x, distance) != y {
		return 0, false
	}
	return distance, true
}

// acyclicAlias reports whether entry at is an alias whose chain repeats no ID.
func (index *AliasChainIndex) acyclicAlias(at int) bool {
	entry := &index.entries[at]
	return entry.scalar != nil && !entry.cyclic
}

// ancestor returns the entry distance links up the chain of the acyclic alias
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

// lowestCommonLink returns the nearest type both x and y are, or lie below on
// their chains, two entries of one chain end.
func (index *AliasChainIndex) lowestCommonLink(x, y int) int {
	if index.entries[x].depth < index.entries[y].depth {
		x, y = y, x
	}
	x = index.ancestor(x, index.entries[x].depth-index.entries[y].depth)
	if x == y {
		return x
	}
	for k := range slices.Backward(index.entries[x].jumps) {
		if k < len(index.entries[x].jumps) && index.entries[x].jumps[k] != index.entries[y].jumps[k] {
			x, y = index.entries[x].jumps[k], index.entries[y].jumps[k]
		}
	}
	return index.entries[x].jumps[0]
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
// walk meets twice, so it stands for itself, its chain nullable where a Base
// on the cycle admits null. It returns the aliases before the cycle, left for
// settleAbove.
func (index *AliasChainIndex) settleCycle(path []int, closing int) []int {
	first := len(path) - 1
	for path[first] != closing {
		first--
	}
	nullable := false
	for _, at := range path[first:] {
		nullable = nullable || index.entries[at].scalar.Base.Nullable
	}
	for _, at := range path[first:] {
		entry := &index.entries[at]
		entry.state, entry.end, entry.nullable, entry.cyclic = chainSettled, at, nullable, true
	}
	return path[:first]
}

// settleAbove settles the alias at from the settled entry its Base names.
func (index *AliasChainIndex) settleAbove(at, next int) {
	entry, below := &index.entries[at], index.entries[next]
	entry.state = chainSettled
	entry.nullable = entry.scalar.Base.Nullable || below.nullable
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
func bitLength(n int) int {
	length := 0
	for ; n > 0; n >>= 1 {
		length++
	}
	return length
}
