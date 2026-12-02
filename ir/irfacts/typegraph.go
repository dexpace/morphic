// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// typeGraph is the graph [DocumentFacts.Usage] spreads along and
// [DocumentFacts.Recursive] reads cycles in (docs/ir/derived-facts.md). Each
// declared type has two vertices: its shape, what a value of exactly that type
// holds, and its range, every shape a value declared as that type may take. A
// held part reaches its target's range when the target is polymorphic, and its
// shape otherwise. A composed part reaches a shape, never a range, so a subtype
// including its base's members does not reach the base's other subtypes through
// it.
type typeGraph struct {
	ids   []ir.TypeID       // declared types, sorted: type i has shape 2i and range 2i+1
	index map[ir.TypeID]int // each declared type's position in ids
	poly  []bool            // a reference to type i reaches its range
	next  [][]int           // each vertex's edges to what a value there holds or may be
	args  [][]int           // each shape's edges to its field arguments, which usage alone follows
	loops []bool            // vertices with an edge to themselves
}

// newTypeGraph builds the graph over types, reading subtypes and alias targets
// from hierarchyValue, which indexes the same registry.
func newTypeGraph(types ir.TypeRegistry, hierarchy *hierarchy) *typeGraph {
	ids := slices.Sorted(maps.Keys(types))
	typeGraph := &typeGraph{
		ids:   ids,
		index: make(map[ir.TypeID]int, len(ids)),
		poly:  make([]bool, len(ids)),
		next:  make([][]int, 2*len(ids)),
		args:  make([][]int, 2*len(ids)),
		loops: make([]bool, 2*len(ids)),
	}
	for i, id := range ids {
		typeGraph.index[id] = i
		typeGraph.poly[i] = polymorphic(types, hierarchy.aliases.target(id))
	}
	var typeParts typeParts
	for i, id := range ids {
		typeParts.read(types[id])
		typeGraph.addType(i, &typeParts, hierarchy.childrenOf(id))
	}
	return typeGraph
}

// polymorphic reports whether a value declared as the type id names may hold
// any of its subtypes: id names a model with a discriminator, or an abstract
// one. A plain model names values of exactly its own shape.
func polymorphic(types ir.TypeRegistry, id ir.TypeID) bool {
	model, ok := types[id].(*ir.Model)
	return id != "" && ok && model != nil && (model.Discriminator != nil || model.Abstract)
}

// addType adds the edges out of type i's two vertices. Its shape reaches what
// it holds, the shapes it composes and the shape it aliases; its range reaches
// its own shape, the range it aliases and its direct subtypes' ranges.
func (g *typeGraph) addType(i int, typeParts *typeParts, children []ir.TypeID) {
	shape, whole := 2*i, 2*i+1
	for _, id := range typeParts.held {
		g.linkReference(shape, id)
	}
	for _, id := range typeParts.composed {
		g.linkTo(shape, id, false)
	}
	g.linkTo(shape, typeParts.alias, false)
	g.linkTo(whole, typeParts.alias, true)
	g.link(whole, shape)
	for _, id := range children {
		g.linkTo(whole, id, true)
	}
	for _, id := range typeParts.args {
		if vertex, ok := g.reference(id); ok {
			g.args[shape] = append(g.args[shape], vertex)
		}
	}
}

// linkTo adds an edge from one vertex to the shape of the type id, or its
// range when whole is set, and none where the registry declares no such type.
func (g *typeGraph) linkTo(from int, id ir.TypeID, whole bool) {
	if to, ok := g.vertex(id, whole); ok {
		g.link(from, to)
	}
}

// linkReference adds an edge from one vertex to the vertex a reference to id
// reaches, and none where the registry declares no such type.
func (g *typeGraph) linkReference(from int, id ir.TypeID) {
	if to, ok := g.reference(id); ok {
		g.link(from, to)
	}
}

// vertex returns the shape of the declared type id, or its range when whole is
// set, and false when the registry declares no such type.
func (g *typeGraph) vertex(id ir.TypeID, whole bool) (int, bool) {
	i, declared := g.index[id]
	switch {
	case !declared || id == "":
		return 0, false
	case whole:
		return 2*i + 1, true
	default:
		return 2 * i, true
	}
}

// reference returns the vertex a reference to id reaches: its range when it is
// polymorphic, its shape otherwise, and false when id is not declared.
func (g *typeGraph) reference(id ir.TypeID) (int, bool) {
	i, declared := g.index[id]
	if !declared {
		return 0, false
	}
	return g.vertex(id, g.poly[i])
}

// typeOf returns the type vertex v belongs to.
func (g *typeGraph) typeOf(vertex int) ir.TypeID {
	return g.ids[vertex/2]
}

// link adds an edge from one vertex to another.
func (g *typeGraph) link(from, to int) {
	if from == to {
		g.loops[from] = true
	}
	g.next[from] = append(g.next[from], to)
}
