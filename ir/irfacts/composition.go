// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// CompositionReaches reports whether from's composition reaches to: a path of
// one edge or more along the edges ir.ComposedOf reads (a model's Base and
// Mixins, an alias scalar's Base) leads from from to to, so a type reaches
// itself only along a cycle, and an interface a model implements is no part.
// It is answered from an index over those edges, built once beside the
// exposure index, which keeps its own. An ID outside the index reaches
// nothing.
func (x *DocumentFacts) CompositionReaches(from, to ir.TypeID) bool {
	return x.compositionIndex().reaches(from, to)
}

// compositionIndex returns the index of composition reach, built once.
func (x *DocumentFacts) compositionIndex() *composition {
	x.compositionOnce.Do(func() { x.composition = newComposition(x.registry()) })
	return x.composition
}

// composition indexes the relation [DocumentFacts.CompositionReaches] answers.
// Its vertices are the types the registry holds and every ID their edges
// name, each type's edges those ir.ComposedOf returns.
type composition struct {
	vertex map[ir.TypeID]int
	edges  [][]int
	reach  *intervals
}

// newComposition indexes the composition edges of the types in types.
func newComposition(types ir.TypeRegistry) *composition {
	ids := slices.Sorted(maps.Keys(types))
	index := &composition{vertex: make(map[ir.TypeID]int, len(ids))}
	for _, id := range ids {
		index.vertexOf(id)
	}
	for _, id := range ids {
		from := index.vertex[id]
		for _, part := range ir.ComposedOf(types[id]) {
			to := index.vertexOf(part)
			index.edges[from] = append(index.edges[from], to)
		}
	}
	index.reach = newIntervals(index.edges)
	return index
}

// vertexOf returns id's vertex, numbering it the first time it is named.
func (c *composition) vertexOf(id ir.TypeID) int {
	if v, named := c.vertex[id]; named {
		return v
	}
	v := len(c.edges)
	c.vertex[id] = v
	c.edges = append(c.edges, nil)
	return v
}

// reaches answers [DocumentFacts.CompositionReaches] from the intervals, and
// walks the pair they leave open, skipping every vertex they settle as
// reaching no path to to.
func (c *composition) reaches(from, to ir.TypeID) bool {
	f, fromNamed := c.vertex[from]
	t, toNamed := c.vertex[to]
	if !fromNamed || !toNamed {
		return false
	}
	if reached, settled := c.reach.below(f, t); settled {
		return reached
	}
	seen := map[int]bool{f: true}
	stack := []int{f}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, w := range c.edges[v] {
			if w == t {
				return true
			}
			if reached, settled := c.reach.below(w, t); seen[w] || settled && !reached {
				continue
			}
			seen[w] = true
			stack = append(stack, w)
		}
	}
	return false
}

// CompositionStronglyConnectedComponents returns the strongly connected
// components of the composition among ids, each in Tarjan's order: a component
// after every one its edges reach. An edge of a type in ids is one ir.ComposedOf
// returns, read through the alias scalars ids leave out to the first type ids
// holds, and leads nowhere where it reaches none first: through a type outside
// ids that is no alias, or a cycle of aliases.
func CompositionStronglyConnectedComponents(types ir.TypeRegistry, ids []ir.TypeID) [][]ir.TypeID {
	vertex := make(map[ir.TypeID]int, len(ids))
	for i, id := range ids {
		vertex[id] = i
	}
	through := aliasesOutside{types: types, vertex: vertex, reached: map[ir.TypeID]int{}}
	edges := make([][]int, len(ids))
	for i, id := range ids {
		for _, part := range ir.ComposedOf(types[id]) {
			if to, among := through.vertexReached(part); among {
				edges[i] = append(edges[i], to)
			}
		}
	}
	components := newTarjan(edges).run()
	out := make([][]ir.TypeID, len(components))
	for c, members := range components {
		out[c] = make([]ir.TypeID, len(members))
		for k, v := range members {
			out[c][k] = ids[v]
		}
	}
	return out
}

// noVertex is what aliasesOutside holds for an alias whose chain reaches no
// type among the IDs, and for one on the chain being read.
const noVertex = -1

// aliasesOutside reads a composition edge through the alias scalars outside a
// set of vertices, settling each alias once.
type aliasesOutside struct {
	types   ir.TypeRegistry
	vertex  map[ir.TypeID]int
	reached map[ir.TypeID]int
}

// vertexReached returns the vertex of the first type among the IDs that part
// is or its alias chain reaches, and false where it reaches none. Every alias
// it reads through is settled to that answer, so a chain many edges name is
// read once.
func (a aliasesOutside) vertexReached(part ir.TypeID) (int, bool) {
	var path []ir.TypeID
	answer := noVertex
	for cursor := part; ; {
		if v, among := a.vertex[cursor]; among {
			answer = v
			break
		}
		if v, settled := a.reached[cursor]; settled {
			answer = v
			break
		}
		base, alias := ir.AliasBase(a.types, cursor)
		if !alias {
			break
		}
		a.reached[cursor] = noVertex
		path = append(path, cursor)
		cursor = base
	}
	for _, id := range path {
		a.reached[id] = answer
	}
	return answer, answer != noVertex
}
