// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/stronglyconnected"
)

// closedComponent is a strongly connected component a walk has closed, handed
// to the function settling it.
type closedComponent[Vertex comparable] struct {
	// members are the component's vertices in the order the walk met them, the
	// first its root. The slice is the walk's own once the settling function
	// returns.
	members []Vertex
	// rootEdges are the edges of the root, read once.
	rootEdges []Vertex
	// cyclic reports that a vertex of the component is reached from itself: it
	// holds more than one, or its root has an edge to the root.
	cyclic bool
}

// componentWalk walks a graph by Tarjan's strongly connected components, one
// edge at a time, on stacks of its own (stronglyconnected.Search): it recurses
// nowhere, reads each vertex's edges once, and follows none to a vertex
// settled already. It is the one walk of the null, admission, tag and
// ancestor readings, each settling a component once every component its
// edges reach is settled.
type componentWalk[Vertex comparable] struct {
	edgesOf func(Vertex) []Vertex
	settled func(Vertex) bool
	settle  func(closedComponent[Vertex])
	// edges holds the edges of each vertex met whose component is not closed.
	edges map[Vertex][]Vertex
}

// walkComponents walks the graph edgesOf reads from root, and hands settle each
// component it closes, in an order that puts a component after every one its
// edges reach. A vertex settled (settled) is no part of the walk.
func walkComponents[Vertex comparable](root Vertex, edgesOf func(Vertex) []Vertex, settled func(Vertex) bool,
	settle func(closedComponent[Vertex]),
) {
	walk := &componentWalk[Vertex]{edgesOf: edgesOf, settled: settled, settle: settle, edges: map[Vertex][]Vertex{}}
	stronglyconnected.NewSearch[Vertex](walk).From(root)
}

// Edge returns the vertex from's edge at index, followed unless it is settled,
// reading from's edges the first time it is asked of it.
func (walk *componentWalk[Vertex]) Edge(from Vertex, index int) (to Vertex, follow, more bool) {
	if index == 0 {
		walk.edges[from] = walk.edgesOf(from)
	}
	edges := walk.edges[from]
	if index == len(edges) {
		return to, false, false
	}
	return edges[index], !walk.settled(edges[index]), true
}

// LeaveVertex keeps nothing of a vertex left.
func (*componentWalk[Vertex]) LeaveVertex(Vertex) {}

// CloseComponent settles the component members holds and forgets its edges.
func (walk *componentWalk[Vertex]) CloseComponent(members []Vertex) {
	rootEdges := walk.edges[members[0]]
	walk.settle(closedComponent[Vertex]{
		members: members, rootEdges: rootEdges,
		cyclic: len(members) > 1 || slices.Contains(rootEdges, members[0]),
	})
	for _, member := range members {
		delete(walk.edges, member)
	}
}
