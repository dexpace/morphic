// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/stronglyconnected"
)

// closedComponent is a strongly connected component a walk has closed, handed
// to the function settling it.
type closedComponent[Vertex comparable] struct {
	// members are the component's vertices in the order the walk met them, the
	// first its root. The slice is the walk's own once the settling function
	// returns.
	members []Vertex
	// edges holds the edges of each member, read once, those to settled vertices
	// included. The map is the walk's own once the settling function returns.
	edges map[Vertex][]Vertex
	// cyclic reports that a vertex of the component is reached from itself: it
	// holds more than one, or its root has an edge to the root.
	cyclic bool
}

// componentWalkPool holds idle componentWalk sessions so repeated walks in one
// run reuse stronglyconnected.Search buffers and edge maps while staying safe
// across re-entrant walks.
type componentWalkPool[Vertex comparable] struct {
	idle []*componentWalk[Vertex]
}

// schemaRunStoresKey keys the run's consolidated schema stores.
type schemaRunStoresKey struct{}

// schemaRunStores consolidates all per-run schema memo tables and walk pools
// behind a single Memoize lookup to avoid extra cross-package closures
// and interface boxing.
type schemaRunStores struct {
	reachedRoots       map[*schemaast.NormalizedSchema]boundRoot
	deprecatedBase     map[*schemaast.NormalizedSchema]bool
	nullIdiom          map[*schemaast.Schema]bool
	idiomTargetForbids map[*schemaast.NormalizedSchema]bool
	patternCache       *ir.PatternCache
	enumBoundsReader   *ir.ValueChecker
	leadsGraph         *funcReachGraph
	refersGraph        *funcReachGraph
	statementWalks     componentWalkPool[*schemaast.NormalizedSchema]
	memberSummaries    memberSummaryIndex
	fallback           fallbackStore
}

// schemaRunStoresOf returns the run's consolidated schema stores, allocated once
// per run.
func schemaRunStoresOf(loweringContext schemactx.Context) *schemaRunStores {
	return schemactx.Memoize(loweringContext, schemaRunStoresKey{}, func() *schemaRunStores {
		return &schemaRunStores{
			memberSummaries:    memberSummaryIndex{of: map[*schemaast.Schema]memberSummary{}},
			fallback:           fallbackStore{of: map[*schemaast.Schema]PositionAnnotationSources{}},
			reachedRoots:       map[*schemaast.NormalizedSchema]boundRoot{},
			deprecatedBase:     map[*schemaast.NormalizedSchema]bool{},
			nullIdiom:          map[*schemaast.Schema]bool{},
			idiomTargetForbids: map[*schemaast.NormalizedSchema]bool{},
		}
	})
}

// statementWalkPool returns the run's reusable componentWalkPool for statement
// graphs, shared across admission, nullability, deprecated-base, and
// referent-root walks.
func statementWalkPool(loweringContext schemactx.Context) *componentWalkPool[*schemaast.NormalizedSchema] {
	return &schemaRunStoresOf(loweringContext).statementWalks
}

// maxPooledWalkEdges caps the peak size of a pooled componentWalk edge map
// kept across walks so a single large graph cannot pin oversized hash buckets
// for later small walks.
const maxPooledWalkEdges = 4096

// componentWalk walks a graph by Tarjan's strongly connected components on
// stronglyconnected.Search's stacks, so it recurses nowhere. It reads each
// vertex's edges once and follows none to a vertex settled already.
type componentWalk[Vertex comparable] struct {
	search  *stronglyconnected.Search[Vertex]
	edgesOf func(Vertex) []Vertex
	settled func(Vertex) bool
	settle  func(closedComponent[Vertex])
	// edges holds the edges of each vertex met whose component is not closed.
	edges     map[Vertex][]Vertex
	peakEdges int
}

// walkComponentsIn walks the graph edgesOf reads from root using an idle
// session from pool when available, handing settle each closed component after
// every component its edges reach. A settled vertex is skipped.
func walkComponentsIn[Vertex comparable](pool *componentWalkPool[Vertex], root Vertex, edgesOf func(Vertex) []Vertex,
	settled func(Vertex) bool, settle func(closedComponent[Vertex]),
) {
	var walk *componentWalk[Vertex]
	if idleCount := len(pool.idle); idleCount > 0 {
		walk = pool.idle[idleCount-1]
		pool.idle = pool.idle[:idleCount-1]
	} else {
		walk = &componentWalk[Vertex]{edges: map[Vertex][]Vertex{}}
		walk.search = stronglyconnected.NewSearch[Vertex](walk)
	}
	walk.edgesOf, walk.settled, walk.settle = edgesOf, settled, settle
	walk.search.From(root)
	walk.search.Reset()
	if walk.peakEdges > maxPooledWalkEdges {
		walk.edges = map[Vertex][]Vertex{}
		walk.peakEdges = 0
	} else {
		clear(walk.edges)
	}
	walk.edgesOf, walk.settled, walk.settle = nil, nil, nil
	pool.idle = append(pool.idle, walk)
}

// settledIn returns root's value in store, reading the one value the members of
// each component share by read, once every component its edges reach has its
// own in store, which holds each vertex walked once it returns.
func settledIn[Vertex comparable, Value any](pool *componentWalkPool[Vertex], store map[Vertex]Value, root Vertex,
	edgesOf func(Vertex) []Vertex, read func(closedComponent[Vertex]) Value,
) Value {
	if value, settled := store[root]; settled {
		return value
	}
	walkComponentsIn(pool, root, edgesOf,
		func(vertex Vertex) bool { _, settled := store[vertex]; return settled },
		func(component closedComponent[Vertex]) {
			value := read(component)
			for _, member := range component.members {
				store[member] = value
			}
		})
	return store[root]
}

// Edge returns the vertex from's edge at index, followed unless it is settled,
// reading from's edges the first time it is asked of it.
func (walk *componentWalk[Vertex]) Edge(from Vertex, index int) (to Vertex, follow, more bool) {
	if index == 0 {
		walk.edges[from] = walk.edgesOf(from)
		walk.peakEdges = max(walk.peakEdges, len(walk.edges))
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
	walk.settle(closedComponent[Vertex]{
		members: members, edges: walk.edges,
		cyclic: len(members) > 1 || slices.Contains(walk.edges[members[0]], members[0]),
	})
	for _, member := range members {
		delete(walk.edges, member)
	}
}
