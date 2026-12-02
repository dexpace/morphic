// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected

// Visitor is what a Search reads of a directed graph and tells of it.
type Visitor[V comparable] interface {
	// Edge returns the vertex from's edge at index leads to, follow false where
	// it leads to none the search walks, and more false past from's last edge.
	// A search asks for each of from's indices once, in order, up to and
	// including the first past its last edge.
	Edge(from V, index int) (to V, follow, more bool)
	// LeaveVertex is told each vertex once the search has followed every one of
	// its edges, in the order the search leaves them.
	LeaveVertex(vertex V)
	// CloseComponent is told each strongly connected component as it closes,
	// after every component its edges reach and after its last member is left,
	// with its members in the order the search met them. The slice is the
	// search's own once CloseComponent returns, so a visitor copies what it
	// keeps.
	CloseComponent(members []V)
}

// Search walks a graph its Visitor reads, from each root it is handed, and
// tells the Visitor of each component it closes. A vertex is met once across
// every walk, so a later walk skips what an earlier one met. It is not safe
// for concurrent use, and its zero value is not ready: NewSearch returns one.
type Search[V comparable] struct {
	visitor Visitor[V]
	numbers vertexNumbers[V]
	// met holds each vertex met, by the number the search gave it: the order it
	// met them in.
	met []metVertex[V]
	// stack holds the numbers of the vertices met whose component has not
	// closed, in the order met.
	stack []int
	// path is the depth-first path, innermost last.
	path []pathStep
	// members is the scratch a closing component's vertices are read into.
	members []V
}

// metVertex is one vertex a search has met: the vertex, the least number it
// reaches through its own edges and those of the vertices it opened, among the
// vertices on the stack, and whether it is still on the stack.
type metVertex[V comparable] struct {
	vertex  V
	low     int
	onStack bool
}

// pathStep is one vertex on the depth-first path, by its number, and the index
// of the next of its edges to follow.
type pathStep struct {
	number int
	next   int
}

// vertexNumbers is how a search finds the number it gave a vertex.
type vertexNumbers[V comparable] interface {
	numberOf(vertex V) (int, bool)
	give(vertex V, number int)
}

// NewSearch returns a search over the graph visitor reads, which has met
// nothing.
func NewSearch[V comparable](visitor Visitor[V]) *Search[V] {
	return &Search[V]{visitor: visitor, numbers: mapNumbers[V]{}}
}

// From walks every vertex root reaches that no walk of the search has met, each
// edge once, closing each component whose first vertex met it leaves. It does
// nothing where root was met already.
func (s *Search[V]) From(root V) {
	if _, met := s.numbers.numberOf(root); met {
		return
	}
	s.open(root)
	for len(s.path) > 0 {
		top := &s.path[len(s.path)-1]
		from := top.number
		to, follow, more := s.visitor.Edge(s.met[from].vertex, top.next)
		if !more {
			s.leave()
			continue
		}
		top.next++
		if follow {
			s.follow(from, to)
		}
	}
}

// follow takes the edge from the vertex numbered from to to: a vertex not met
// is opened, and one still on the stack lowers from's low link.
func (s *Search[V]) follow(from int, to V) {
	number, met := s.numbers.numberOf(to)
	switch {
	case !met:
		s.open(to)
	case s.met[number].onStack:
		s.met[from].low = min(s.met[from].low, number)
	}
}

// open gives vertex the next number and pushes it on the path and the stack.
func (s *Search[V]) open(vertex V) {
	number := len(s.met)
	s.numbers.give(vertex, number)
	s.met = append(s.met, metVertex[V]{vertex: vertex, low: number, onStack: true})
	s.stack = append(s.stack, number)
	s.path = append(s.path, pathStep{number: number})
}

// leave takes the innermost vertex off the path once its edges are followed,
// closes the component it was met first in, and hands its low link to the
// vertex that opened it.
func (s *Search[V]) leave() {
	number := s.path[len(s.path)-1].number
	s.path = s.path[:len(s.path)-1]
	s.visitor.LeaveVertex(s.met[number].vertex)
	if s.met[number].low == number {
		s.closeComponent(number)
	}
	if len(s.path) > 0 {
		parent := s.path[len(s.path)-1].number
		s.met[parent].low = min(s.met[parent].low, s.met[number].low)
	}
}

// closeComponent takes the component whose first vertex met is numbered root
// off the stack, every vertex above it there, and tells the visitor of it.
func (s *Search[V]) closeComponent(root int) {
	at := len(s.stack) - 1
	for s.stack[at] != root {
		at--
	}
	s.members = s.members[:0]
	for _, number := range s.stack[at:] {
		s.met[number].onStack = false
		s.members = append(s.members, s.met[number].vertex)
	}
	s.stack = s.stack[:at]
	s.visitor.CloseComponent(s.members)
}

// mapNumbers finds the number of any comparable vertex by a map.
type mapNumbers[V comparable] map[V]int

// numberOf returns vertex's number, and false where it has none.
func (numbers mapNumbers[V]) numberOf(vertex V) (int, bool) {
	number, met := numbers[vertex]
	return number, met
}

// give records number as vertex's.
func (numbers mapNumbers[V]) give(vertex V, number int) { numbers[vertex] = number }
