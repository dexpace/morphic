// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected

// Components returns the strongly connected components of the graph whose
// vertex v has an edge to each vertex adjacency[v] names, every one of them
// below len(adjacency). It searches from each vertex in turn and returns the
// components in the order they close, which puts a component after every one
// its edges reach, each holding its members in the order the search met them.
// Every vertex is met once and every edge followed once. The components are
// slices of one backing array, so the search allocates per vertex and not per
// component.
func Components(adjacency [][]int) [][]int {
	visitor := &adjacencyVisitor{adjacency: adjacency, members: make([]int, 0, len(adjacency)),
		ends: make([]int, 0, len(adjacency))}
	search := Search[int]{visitor: visitor, numbers: denseNumbers(make([]int, len(adjacency))),
		met: make([]metVertex[int], 0, len(adjacency))}
	for root := range adjacency {
		search.From(root)
	}
	out := make([][]int, len(visitor.ends))
	start := 0
	for c, end := range visitor.ends {
		out[c] = visitor.members[start:end:end]
		start = end
	}
	return out
}

// adjacencyVisitor reads a graph given as adjacency lists and keeps the
// components a search closes over it: their members back to back, and where
// each ends among them.
type adjacencyVisitor struct {
	adjacency [][]int
	members   []int
	ends      []int
}

// Edge returns from's edge at index, every edge being one the search walks.
func (visitor *adjacencyVisitor) Edge(from, index int) (to int, follow, more bool) {
	if index == len(visitor.adjacency[from]) {
		return 0, false, false
	}
	return visitor.adjacency[from][index], true, true
}

// LeaveVertex keeps nothing of a vertex left.
func (*adjacencyVisitor) LeaveVertex(int) {}

// CloseComponent keeps members after the components closed before them.
func (visitor *adjacencyVisitor) CloseComponent(members []int) {
	visitor.members = append(visitor.members, members...)
	visitor.ends = append(visitor.ends, len(visitor.members))
}

// denseNumbers finds the number of a vertex of a graph of vertices 0 to its
// length less one by a slice. It holds each vertex's number plus one, so its
// zero value says the vertex is not met.
type denseNumbers []int

// numberOf returns vertex's number, and false where it has none.
func (numbers denseNumbers) numberOf(vertex int) (int, bool) {
	return numbers[vertex] - 1, numbers[vertex] != 0
}

// give records number as vertex's.
func (numbers denseNumbers) give(vertex, number int) { numbers[vertex] = number + 1 }
