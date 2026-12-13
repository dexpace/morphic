// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/stronglyconnected"
)

// CompositionReaches reports whether a path of one edge or more along the
// edges ir.ComposedOf returns leads from from to to, so a type reaches itself
// only along a cycle, and an interface a model implements is no part. It is
// false for an ID the document neither declares nor composes.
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
// name, each type's edges those ir.ComposedOf returns, and each vertex's
// composers are the vertices with an edge to it.
type composition struct {
	vertex    map[ir.TypeID]int
	reach     *intervals
	edges     [][]int
	composers [][]int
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
	index.composers = make([][]int, len(index.edges))
	for from, out := range index.edges {
		for _, to := range out {
			index.composers[to] = append(index.composers[to], from)
		}
	}
	index.reach = newIntervals(index.edges)
	return index
}

// vertexOf returns id's vertex, numbering it the first time it is named.
func (c *composition) vertexOf(id ir.TypeID) int {
	if index, named := c.vertex[id]; named {
		return index
	}
	index := len(c.edges)
	c.vertex[id] = index
	c.edges = append(c.edges, nil)
	return index
}

// reaches answers [DocumentFacts.CompositionReaches] from the intervals, and
// searches the pair they leave open (searchBetween).
func (c *composition) reaches(from, to ir.TypeID) bool {
	fromIndex, fromNamed := c.vertex[from]
	toIndex, toNamed := c.vertex[to]
	if !fromNamed || !toNamed {
		return false
	}
	if reached, settled := c.reach.below(fromIndex, toIndex); settled {
		return reached
	}
	return c.searchBetween(fromIndex, toIndex)
}

// searchBetween searches a pair the intervals leave open from both ends in
// turn, down from source along the edges and up from destination along the
// composers, until the sides meet or either runs out: a pair where source
// reaches few vertices, or few reach destination, costs that few steps.
func (c *composition) searchBetween(source, destination int) bool {
	down := frontier{met: map[int]bool{source: true}, stack: []int{source}}
	up := frontier{met: map[int]bool{destination: true}, stack: []int{destination}}
	reachesDestination := func(vertex int) (bool, bool) { return c.reach.below(vertex, destination) }
	reachedFromSource := func(vertex int) (bool, bool) { return c.reach.below(source, vertex) }
	for len(down.stack) > 0 && len(up.stack) > 0 {
		if down.step(c.edges, up.met, reachesDestination) || up.step(c.composers, down.met, reachedFromSource) {
			return true
		}
	}
	return false
}

// frontier is one side of searchBetween: the vertices it has met, each on its
// side of a path, and those it has yet to step from.
type frontier struct {
	met   map[int]bool
	stack []int
}

// step steps from the last vertex queued to its neighbours along adjacency,
// and reports true at one the other side met or onPath settles as on a path.
func (s *frontier) step(adjacency [][]int, other map[int]bool, onPath func(int) (reached, settled bool)) bool {
	vertex := s.stack[len(s.stack)-1]
	s.stack = s.stack[:len(s.stack)-1]
	for _, neighbour := range adjacency[vertex] {
		if other[neighbour] {
			return true
		}
		reached, settled := onPath(neighbour)
		if settled && reached {
			return true
		}
		if settled || s.met[neighbour] {
			continue
		}
		s.met[neighbour] = true
		s.stack = append(s.stack, neighbour)
	}
	return false
}

// CompositionStronglyConnectedComponents returns the strongly connected
// components of the composition among ids, in Tarjan's order: a component
// after every one its edges reach. An edge is one ir.ComposedOf returns, read
// through alias scalars (aliasTargets), and leads nowhere where the type it
// names is not among ids.
func CompositionStronglyConnectedComponents(types ir.TypeRegistry, ids []ir.TypeID) [][]ir.TypeID {
	vertex := make(map[ir.TypeID]int, len(ids))
	for i, id := range ids {
		vertex[id] = i
	}
	aliases := lazyAliasTargets(types)
	edges := make([][]int, len(ids))
	for i, id := range ids {
		for _, part := range ir.ComposedOf(types[id]) {
			if to, among := vertex[aliases.target(part)]; among {
				edges[i] = append(edges[i], to)
			}
		}
	}
	components := stronglyconnected.Components(edges)
	out := make([][]ir.TypeID, len(components))
	for component, members := range components {
		out[component] = make([]ir.TypeID, len(members))
		for k, memberVertex := range members {
			out[component][k] = ids[memberVertex]
		}
	}
	return out
}
