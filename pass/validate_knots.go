// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// edgeKind says what a type needs another for, so a finding can name it.
type edgeKind uint8

const (
	edgeBase edgeKind = iota
	edgeMixin
	edgeRequired
	edgeElement
	edgeValue
	edgeElementOf // an element of a tuple
	edgeVariant
)

// edgeSet picks which of a type's edges a graph holds.
type edgeSet uint8

const (
	// compositionOnly holds a model's base and mixins and a scalar's base.
	compositionOnly edgeSet = iota
	// needsWithComposition holds everything a type needs for a value.
	needsWithComposition
	// needsExcludingComposition holds what a type needs but for its
	// composition, which is told as a cycle of its own where it is one.
	needsExcludingComposition
)

// edge is one need of a type: the vertex it needs, and what for.
type edge struct {
	target int32
	kind   edgeKind
	index  int
}

// typeIndex numbers the live types, which liveTypeIDs sorts, so a reference
// finds its vertex by search and no map is built. composed marks the unions and
// the alias scalars leading to one, which a composition entry naming them
// composes.
type typeIndex struct {
	ids      []ir.TypeID
	composed []bool
}

// of returns the vertex a reference to a live type that is not nullable names.
func (x typeIndex) of(ref *ir.TypeRef) (int32, bool) {
	if ref.Nullable {
		return 0, false
	}
	i, ok := slices.BinarySearch(x.ids, ref.Target)
	return int32(i), ok
}

// isUnion reports whether ref names a live union, or an alias scalar of one.
func (x typeIndex) isUnion(ref *ir.TypeRef) bool {
	i, ok := slices.BinarySearch(x.ids, ref.Target)
	return ok && x.composed[i]
}

// leadsToUnion reports whether td is a union, or an alias scalar whose bases
// reach one within maxAliasHops.
func leadsToUnion(doc *ir.Document, td ir.TypeDef) bool {
	for range maxAliasHops {
		switch t := td.(type) {
		case *ir.Union:
			return true
		case *ir.Scalar:
			if t == nil || t.Base == nil {
				return false
			}
			td = doc.Types[t.Base.Target]
			continue
		case *ir.Primitive, *ir.Model, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		default:
		}
		return false
	}
	return false
}

// edgeSink takes the edges eachEdge reads: it counts them, then fills a list
// of their targets, or remembers the first into a set of vertices, so no
// function value is made for a type.
type edgeSink struct {
	count   int32
	targets []int32
	into    []bool
	first   edge
	found   bool
}

func (s *edgeSink) add(edgeValue edge) {
	if s.into != nil {
		if !s.found && s.into[edgeValue.target] {
			s.first, s.found = edgeValue, true
		}
		return
	}
	if s.targets != nil {
		s.targets[s.count] = edgeValue.target
	}
	s.count++
}

// emit adds the edge to the type ref names, if it is a live one a value of
// which is needed: a nullable reference leaves a value without it.
func (s *edgeSink) emit(ix typeIndex, ref *ir.TypeRef, kind edgeKind, index int) {
	if i, ok := ix.of(ref); ok {
		s.add(edge{target: i, kind: kind, index: index})
	}
}

// eachEdge adds to sink the edges of td that set picks, in the order a finding
// names the first of: a model's base, its mixins, then its required properties.
// A scalar needs its base, a list its element once it must hold one, a map its
// value likewise, a tuple each position it must fill, and a union each
// variant, none where one is nullable or names no live type, since that is a
// value needing no other. docs/ir/models.md lists what is not read.
func eachEdge(td ir.TypeDef, ix typeIndex, set edgeSet, sink *edgeSink) {
	switch t := td.(type) {
	case *ir.Model:
		sink.model(ix, t, set)
	case *ir.Scalar:
		if t.Base != nil {
			sink.emit(ix, t.Base, edgeBase, 0)
		}
	case *ir.List:
		if set != compositionOnly && atLeastOne(t.Constraints, func(constraints *ir.Constraints) *int64 { return constraints.MinItems }) {
			sink.emit(ix, &t.ElementType, edgeElement, 0)
		}
	case *ir.MapT:
		if set != compositionOnly && atLeastOne(t.Constraints, func(constraints *ir.Constraints) *int64 { return constraints.MinProperties }) {
			sink.emit(ix, &t.Value, edgeValue, 0)
		}
	case *ir.Tuple:
		if set != compositionOnly {
			sink.tuple(ix, t)
		}
	case *ir.Union:
		if set != compositionOnly && everyVariantNeeded(t, ix) {
			for j := range t.Variants {
				sink.emit(ix, &t.Variants[j].Type, edgeVariant, j)
			}
		}
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// no other type needs another for a value
	default:
	}
}

// model adds the edges of model that set picks.
func (s *edgeSink) model(ix typeIndex, model *ir.Model, set edgeSet) {
	if set != needsExcludingComposition {
		s.composition(ix, model, set == needsWithComposition)
	}
	if set == compositionOnly {
		return
	}
	for j := range model.Properties {
		if model.Properties[j].Required {
			s.emit(ix, &model.Properties[j].Type, edgeRequired, j)
		}
	}
}

// tuple adds the positions a value of tuple must fill, its first MinItems:
// ElementTypes types positions without requiring them (docs/ir/containers.md),
// so a tuple with no minimum needs nothing, and Rest types those past
// ElementTypes.
func (s *edgeSink) tuple(ix typeIndex, tuple *ir.Tuple) {
	if tuple.Constraints == nil || tuple.Constraints.MinItems == nil {
		return
	}
	filled := *tuple.Constraints.MinItems
	for j := range tuple.ElementTypes {
		if int64(j) >= filled {
			return
		}
		s.emit(ix, &tuple.ElementTypes[j], edgeElementOf, j)
	}
	if tuple.Rest != nil && filled > int64(len(tuple.ElementTypes)) {
		s.emit(ix, tuple.Rest, edgeElementOf, len(tuple.ElementTypes))
	}
}

// composition adds the base and the mixins of model. A model composing a union
// is its conjunct and no construction of it: Shape's oneOf of Circle beside
// Circle's allOf of Shape narrows nothing, each instance of the union being a
// variant (docs/ir/models.md), so for the needs of a value, which forNeeds says
// the edges are for, an entry that names a union, or an alias of one, is not
// one.
func (s *edgeSink) composition(ix typeIndex, model *ir.Model, forNeeds bool) {
	if model.Base != nil {
		s.compose(ix, model.Base, forNeeds, edgeBase, 0)
	}
	for j := range model.Mixins {
		s.compose(ix, &model.Mixins[j], forNeeds, edgeMixin, j)
	}
}

// compose adds the edge to a composition entry, unless it is a union and the
// edges are for needs.
func (s *edgeSink) compose(ix typeIndex, ref *ir.TypeRef, forNeeds bool, kind edgeKind, index int) {
	if forNeeds && ix.isUnion(ref) {
		return
	}
	s.emit(ix, ref, kind, index)
}

// atLeastOne reports whether the bound pick reads from constraints is set and
// at least 1.
func atLeastOne(constraints *ir.Constraints, pick func(*ir.Constraints) *int64) bool {
	if constraints == nil {
		return false
	}
	n := pick(constraints)
	return n != nil && *n >= 1
}

// everyVariantNeeded reports whether each variant of union is a live type that
// is not nullable: otherwise that variant is a value that needs nothing. A
// union of no variant has none to need, and no edge.
func everyVariantNeeded(union *ir.Union, ix typeIndex) bool {
	for j := range union.Variants {
		if _, ok := ix.of(&union.Variants[j].Type); !ok {
			return false
		}
	}
	return true
}

// typesWithNoFiniteValue returns the vertices of a graph that no finite
// construction reaches. Vertex i needs targets[starts[i]:starts[i+1]], all of
// them where every[i] and any one where not. A vertex is founded when it has no
// need, when every of its needs is, or when one is. The unfounded vertices that
// no other unfounded vertex needs are then dropped, one at a time, so what
// remains lies on a cycle of needs, or between two, and not merely before one.
// Each edge is read a constant number of times and the lists are made once.
func typesWithNoFiniteValue(n int, starts, targets []int32, every []bool) []bool {
	reverse, from := reversed(n, starts, targets)
	founded := make([]bool, n)
	left := make([]int32, n)
	work := make([]int32, 0, n)
	for i := range n {
		left[i] = starts[i+1] - starts[i]
		if left[i] == 0 {
			founded[i] = true
			work = append(work, int32(i))
		}
	}
	for len(work) > 0 {
		t := work[len(work)-1]
		work = work[:len(work)-1]
		for _, u := range from[reverse[t]:reverse[t+1]] {
			if founded[u] {
				continue
			}
			if left[u]--; !every[u] || left[u] == 0 {
				founded[u] = true
				work = append(work, u)
			}
		}
	}
	return peel(n, starts, targets, founded, work[:0])
}

// reversed returns the edges of the graph turned around: the users of vertex t
// are from[reverse[t]:reverse[t+1]].
func reversed(n int, starts, targets []int32) (reverse, from []int32) {
	reverse = make([]int32, n+1)
	for _, t := range targets {
		reverse[t+1]++
	}
	for i := range n {
		reverse[i+1] += reverse[i]
	}
	from = make([]int32, len(targets))
	next := make([]int32, n)
	copy(next, reverse)
	for i := range n {
		for _, t := range targets[starts[i]:starts[i+1]] {
			from[next[t]] = int32(i)
			next[t]++
		}
	}
	return reverse, from
}

// peel returns the unfounded vertices that remain once each one no remaining
// unfounded vertex needs is dropped. work is scratch for it, empty.
func peel(n int, starts, targets []int32, founded []bool, work []int32) []bool {
	needed := make([]int32, n)
	for i := range n {
		if founded[i] {
			continue
		}
		for _, t := range targets[starts[i]:starts[i+1]] {
			if !founded[t] {
				needed[t]++
			}
		}
	}
	remains := make([]bool, n)
	for i := range n {
		remains[i] = !founded[i]
		if remains[i] && needed[i] == 0 {
			work = append(work, int32(i))
		}
	}
	for len(work) > 0 {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		remains[i] = false
		work = release(work, targets[starts[i]:starts[i+1]], founded, needed)
	}
	return remains
}

// release counts a dropped vertex's needs out of the vertices that are
// unfounded, and adds to work each that nothing needs then.
func release(work, needs []int32, founded []bool, needed []int32) []int32 {
	for _, t := range needs {
		if founded[t] {
			continue
		}
		if needed[t]--; needed[t] == 0 {
			work = append(work, t)
		}
	}
	return work
}

// graph is the edges the types of a document hold, in the form type cycle
// reads.
type graph struct {
	starts, targets []int32
}

// edgesOf picks the edges vertex i holds: its composition alone in the graph
// of composition, and in the graph of needs all it needs but, for a type in
// cyclic, its composition: a type in a cycle of composition tells it as one and
// is not told again as lacking a value.
func edgesOf(composition bool, cyclic []bool, i int) edgeSet {
	switch {
	case composition:
		return compositionOnly
	case cyclic[i]:
		return needsExcludingComposition
	default:
		return needsWithComposition
	}
}

// buildGraph reads the edges of each of ix's types that edgesOf picks.
func buildGraph(doc *ir.Document, ix typeIndex, composition bool, cyclic []bool) graph {
	n := len(ix.ids)
	graphValue := graph{starts: make([]int32, n+1)}
	var count edgeSink
	for i, id := range ix.ids {
		eachEdge(doc.Types[id], ix, edgesOf(composition, cyclic, i), &count)
		graphValue.starts[i+1] = count.count
	}
	graphValue.targets = make([]int32, count.count)
	fill := edgeSink{targets: graphValue.targets}
	for i, id := range ix.ids {
		eachEdge(doc.Types[id], ix, edgesOf(composition, cyclic, i), &fill)
	}
	return graphValue
}

// checkCompositionCyclesAndInfiniteTypes reports each type that lies on a cycle
// of bases and mixins (pass/composition-cycle), and each that has no finite
// value, since each of what it needs for one needs it in turn
// (pass/no-finite-value). Both are warnings: the IR permits a composition cycle
// and a target reads it to its fixpoint, so no target is refused
// (docs/ir/models.md). Each is told at every type of the type cycle, naming the
// entry that leads on, the composition ones first.
func checkCompositionCyclesAndInfiniteTypes(doc *ir.Document, ids []ir.TypeID) []ir.Diagnostic {
	if len(ids) == 0 {
		return nil
	}
	ix := typeIndex{ids: ids, composed: make([]bool, len(ids))}
	every := make([]bool, len(ids))
	for i, id := range ids {
		_, union := doc.Types[id].(*ir.Union)
		ix.composed[i] = leadsToUnion(doc, doc.Types[id])
		every[i] = !union
	}
	comp := buildGraph(doc, ix, true, nil)
	cyclic := typesWithNoFiniteValue(len(ids), comp.starts, comp.targets, every)
	needs := buildGraph(doc, ix, false, cyclic)
	empty := typesWithNoFiniteValue(len(ids), needs.starts, needs.targets, every)

	diags := appendTypeCycleFindings(nil, doc, ix, cyclic, true, nil, "pass/composition-cycle")
	return appendTypeCycleFindings(diags, doc, ix, empty, false, cyclic, "pass/no-finite-value")
}

// appendTypeCycleFindings reports each type in type cycle, naming the first
// edge leading into the type cycle of those edgesOf picks for it, so a type of
// the composition type cycle is read without its composition, as the graph of
// needs was built.
func appendTypeCycleFindings(diags []ir.Diagnostic, doc *ir.Document, ix typeIndex, infiniteGroupOf []bool, composition bool, cyclic []bool,
	code string,
) []ir.Diagnostic {
	for i, id := range ix.ids {
		if !infiniteGroupOf[i] {
			continue
		}
		td := doc.Types[id]
		sink := edgeSink{into: infiniteGroupOf}
		eachEdge(td, ix, edgesOf(composition, cyclic, i), &sink)
		var message string
		if composition {
			message = "composition never ends: " + entryWords(sink.first) + " " + string(ix.ids[sink.first.target]) +
				" leads back into a cycle of bases and mixins"
		} else {
			message = "no finite value: each needs its " + entryWords(sink.first) + ", " + string(ix.ids[sink.first.target]) +
				", which has none either"
		}
		diags = append(diags, diagAt(code, message, string(id), td.Common().Provenance))
	}
	return diags
}

// entryWords names what an edge is a need for.
func entryWords(otherEdge edge) string {
	switch otherEdge.kind {
	case edgeBase:
		return "base"
	case edgeMixin:
		return "mixin " + strconv.Itoa(otherEdge.index)
	case edgeRequired:
		return "required property " + strconv.Itoa(otherEdge.index)
	case edgeElement:
		return "element"
	case edgeValue:
		return "value"
	case edgeElementOf:
		return "element " + strconv.Itoa(otherEdge.index)
	default:
		return "variant " + strconv.Itoa(otherEdge.index)
	}
}
