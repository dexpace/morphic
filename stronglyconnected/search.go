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
	// LeaveVertex is told each vertex once the search has followed all its
	// edges.
	LeaveVertex(vertex V)
	// CloseComponent is told each component as it closes, after every
	// component its edges reach and after its last member is left, with its
	// members in the order met. The search reuses the slice, so a visitor
	// copies what it keeps.
	CloseComponent(members []V)
}

// Search walks the graph its Visitor reads from each root it is handed,
// meeting a vertex once across every walk. It is not safe for concurrent use.
// A nil *Search, its zero value, or one built with a nil Visitor does nothing.
type Search[V comparable] struct {
	visitor Visitor[V]
	numbers vertexNumbers[V]
	// met holds each vertex met, indexed by its number.
	met []metVertex[V]
	// stack holds the numbers of the vertices met whose component has not
	// closed, in the order met.
	stack []int
	// path is the depth-first path, innermost last.
	path []pathStep
	// members is the scratch a closing component's vertices are read into.
	members []V
}

// metVertex is a vertex the search has met. Its low link is the least number
// on the stack that it reaches through its edges or those of the vertices it
// opened.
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

// NewSearch returns a search over the graph visitor reads. A nil visitor
// produces a search whose methods do nothing.
func NewSearch[V comparable](visitor Visitor[V]) *Search[V] {
	return &Search[V]{visitor: visitor, numbers: mapNumbers[V]{}}
}

// maxRetainedMapSize is the most entries a Search's mapNumbers or slice
// capacities retain across Reset: clearing much larger storage scans empty
// buckets or pins peak backing arrays across later small walks, so anything
// larger is released instead.
const maxRetainedMapSize = 4096

// Reset clears the vertices met so s can walk another graph on the same
// Visitor while reusing its backing storage. A nil *Search or zero Search does
// nothing.
func (s *Search[V]) Reset() {
	if s == nil {
		return
	}
	s.met = resetSlice(s.met)
	s.stack = resetSlice(s.stack)
	s.path = resetSlice(s.path)
	s.members = resetSlice(s.members)
	if numbers, ok := s.numbers.(mapNumbers[V]); ok {
		if len(numbers) > maxRetainedMapSize {
			s.numbers = mapNumbers[V]{}
		} else {
			clear(numbers)
		}
	}
}

// resetSlice clears and truncates slice for reuse, or returns nil when its
// capacity exceeds maxRetainedMapSize so peak backing arrays are released.
func resetSlice[E any](slice []E) []E {
	if cap(slice) > maxRetainedMapSize {
		return nil
	}
	clear(slice)
	return slice[:0]
}

// From walks every vertex root reaches that no earlier walk met, following
// each edge once. A nil *Search, a zero Search, or one built with a nil
// Visitor does nothing.
func (s *Search[V]) From(root V) {
	if s == nil || s.visitor == nil || s.numbers == nil {
		return
	}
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

// follow takes the edge from the vertex numbered from to to. A vertex met but
// off the stack is in a closed component and changes nothing.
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
// closing its component where it is the component's first vertex met.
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

// closeComponent pops root and every vertex above it off the stack as one
// component and tells the visitor of it.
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
