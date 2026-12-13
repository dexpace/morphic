// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected

// Components returns the strongly connected components of the graph whose
// vertex v has an edge to each vertex w that adjacency[v] names with
// 0 <= w < len(adjacency); an edge outside that range leads to nothing. A
// component comes after every one its edges reach, its members in the order
// the search met them.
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
	for component, end := range visitor.ends {
		out[component] = visitor.members[start:end:end]
		start = end
	}
	return out
}

// adjacencyVisitor keeps the closed components' members back to back, ends
// marking where each stops, so a search allocates per vertex, not per
// component.
type adjacencyVisitor struct {
	adjacency [][]int
	members   []int
	ends      []int
}

// Edge returns from's edge at index, followed where it names a vertex in
// 0 <= to < len(visitor.adjacency).
func (visitor *adjacencyVisitor) Edge(from, index int) (to int, follow, more bool) {
	if index == len(visitor.adjacency[from]) {
		return 0, false, false
	}
	to = visitor.adjacency[from][index]
	return to, to >= 0 && to < len(visitor.adjacency), true
}

// LeaveVertex keeps nothing of a vertex left.
func (*adjacencyVisitor) LeaveVertex(int) {}

// CloseComponent keeps members after the components closed before them.
func (visitor *adjacencyVisitor) CloseComponent(members []int) {
	visitor.members = append(visitor.members, members...)
	visitor.ends = append(visitor.ends, len(visitor.members))
}

// denseNumbers holds each vertex's number plus one, indexed by vertex, so a
// zero says the vertex is not met.
type denseNumbers []int

// numberOf returns vertex's number, and false where it has none.
func (numbers denseNumbers) numberOf(vertex int) (int, bool) {
	return numbers[vertex] - 1, numbers[vertex] != 0
}

// give records number as vertex's.
func (numbers denseNumbers) give(vertex, number int) { numbers[vertex] = number + 1 }
