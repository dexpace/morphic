// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// admissionFrame is one type a value node's walk has opened: its edges to the
// types judged against the same value node (a union's variants, a model's
// unflattened composition entries), the verdicts read off them so far, and
// its place in Tarjan's search.
type admissionFrame struct {
	id    TypeID
	node  TypeDef
	edges []admissionEdge
	// edgeVerdicts holds each edge's verdict once its end is judged.
	edgeVerdicts []verdict
	// local is what the type itself decides, beside its edges.
	local verdict
	// waiting is the verdict of the edge being followed before the type it
	// ends on is judged, held while that type's frame is open.
	waiting   verdict
	next      int
	discovery int
	low       int
	// selfEdge reports that an edge ends on the type itself.
	selfEdge bool
}

// admissionEdge is one edge of a frame: the reference it follows, and what a
// union's variant keeps beside it.
type admissionEdge struct {
	ref       TypeRef
	unmodeled Unmodeled
	// requires lists the members the model the edge's alias chain ends on
	// requires, where that model composes models and has no edges of its own,
	// and alone is that model where it composes nothing (requiredBy); both are
	// nil where the edge reads none.
	requires []string
	alone    *Model
}

// admissionSearch is the state of one value node's walk: Tarjan's search over
// the types its edges reach, each answer committed once its component closes.
type admissionSearch struct {
	call  *admissionCall
	value *Value
	// members answers which members value holds, where it is an object.
	members objectMembers
	depth   int
	frames  []admissionFrame
	// open holds the discovery number of each type on the component stack,
	// and components that stack.
	open       map[TypeID]int
	components []TypeID
	found      int
}

// judgeNode judges value against the type id names, an end no alias chain
// passes, by an iterative walk over the types its edges reach at the same
// value node, committing answers by strongly connected component in Tarjan's
// order. Every edge is judged, with no early exit, no answer is read before
// its component closes, every member of a component holding a cycle answers
// unknown, and each closed one is kept for the call. Each type it opens takes
// a judgment, and one it has none left for answers unknown.
func (call *admissionCall) judgeNode(id TypeID, value *Value, depth int) verdict {
	if judged, settled := call.memo[admissionKey{id, value}]; settled {
		return judged
	}
	if !call.take() {
		return undecided()
	}
	search := admissionSearch{call: call, value: value, members: objectMembers{value: value}, depth: depth, open: map[TypeID]int{}}
	search.push(id)
	for len(search.frames) > 0 {
		search.step()
	}
	return call.memo[admissionKey{id, value}]
}

// push opens the type id: its own verdict and its edges.
func (search *admissionSearch) push(id TypeID) {
	node := search.call.reader.nodeOf(id)
	local, edges := search.call.localVerdict(id, node, search.value, search.depth)
	search.frames = append(search.frames, admissionFrame{
		id: id, node: node, edges: edges, edgeVerdicts: make([]verdict, 0, len(edges)), local: local,
		discovery: search.found, low: search.found,
	})
	search.open[id] = search.found
	search.components = append(search.components, id)
	search.found++
}

// step follows the innermost frame's next edge, or closes the frame once its
// edges are judged.
func (search *admissionSearch) step() {
	top := &search.frames[len(search.frames)-1]
	if top.next == len(top.edges) {
		search.finish()
		return
	}
	edge := &top.edges[top.next]
	top.next++
	if search.lacksRequired(edge) {
		search.call.take() // spent as opening the model would; a call past its limit answers unknown
		top.edgeVerdicts = append(top.edgeVerdicts, refused())
		return
	}
	judged, end, open := search.call.throughChain(edge.ref, search.value, search.depth)
	if edge.unmodeled != nil {
		judged = judged.and(keptEntryVerdict(edge.unmodeled, search.call.reader.sourceFormats, search.value))
	}
	if !open {
		top.edgeVerdicts = append(top.edgeVerdicts, judged)
		return
	}
	if settled, closed := search.call.memo[admissionKey{end, search.value}]; closed {
		top.edgeVerdicts = append(top.edgeVerdicts, judged.and(settled))
		return
	}
	if discovery, onStack := search.open[end]; onStack {
		top.low = min(top.low, discovery)
		top.selfEdge = top.selfEdge || end == top.id
		top.edgeVerdicts = append(top.edgeVerdicts, undecided())
		return
	}
	if !search.call.take() {
		top.edgeVerdicts = append(top.edgeVerdicts, undecided())
		return
	}
	top.waiting = judged
	search.push(end)
}

// lacksRequired reports whether the value, an object, lacks a member edge
// requires: opening the model the edge ends on would judge it no whatever else
// holds, its required members unmet and no edge of its own able to place it
// in a cycle, so the edge's verdict is a plain no. A frame is open only within
// the depth a walk judges at (throughChain).
func (search *admissionSearch) lacksRequired(edge *admissionEdge) bool {
	switch {
	case search.value.Kind != ValueObject:
		return false
	case edge.alone != nil:
		return lacksOwnRequired(edge.alone, &search.members)
	default:
		return edge.requires != nil && requiredVerdict(edge.requires, &search.members).admission == AdmitsNo
	}
}

// finish closes the innermost frame: it hands its low link to the frame that
// opened it, which reads its verdict off the memo once its component closes,
// and it closes that component where it roots one.
func (search *admissionSearch) finish() {
	done := search.frames[len(search.frames)-1]
	search.frames = search.frames[:len(search.frames)-1]
	if done.low == done.discovery {
		search.closeComponent(done)
	}
	if len(search.frames) == 0 {
		return
	}
	parent := &search.frames[len(search.frames)-1]
	parent.low = min(parent.low, done.low)
	settled, closed := search.call.memo[admissionKey{done.id, search.value}]
	if !closed {
		settled = undecided()
	}
	parent.edgeVerdicts = append(parent.edgeVerdicts, parent.waiting.and(settled))
}

// closeComponent commits the answers of the component done roots: done's own,
// where it is alone and reaches itself by no edge, and unknown for every member
// of one holding a cycle.
func (search *admissionSearch) closeComponent(done admissionFrame) {
	at := len(search.components) - 1
	for search.components[at] != done.id {
		at--
	}
	members := search.components[at:]
	search.components = search.components[:at]
	for _, id := range members {
		delete(search.open, id)
	}
	if len(members) > 1 || done.selfEdge {
		for _, id := range members {
			search.call.memo[admissionKey{id, search.value}] = undecided()
		}
		return
	}
	search.call.memo[admissionKey{done.id, search.value}] = combineEdges(done)
}

// combineEdges is a closed frame's verdict from its own and its edges': a
// union counts its variants (unionVerdict), and any other node holds each edge
// beside its own.
func combineEdges(done admissionFrame) verdict {
	if union, isUnion := done.node.(*Union); isUnion {
		return done.local.and(unionVerdict(union, done.edgeVerdicts))
	}
	judged := done.local
	for _, edge := range done.edgeVerdicts {
		judged = judged.and(edge)
	}
	return judged
}

// unionVerdict counts a union's variants: an anyOf admits on any yes and
// refuses where every variant refuses, but where one refuses only members it
// leaves unevaluated, which another matching variant may evaluate; a oneOf
// admits where exactly one says yes and every other no, and refuses where two
// say yes or none does.
// An open union may hold a variant it does not list, so refusing everywhere it
// lists is unknown.
func unionVerdict(union *Union, variants []verdict) verdict {
	var yes, no int
	unevaluated := false
	for _, judged := range variants {
		switch judged.admission {
		case AdmitsYes:
			yes++
		case AdmitsNo:
			no++
			unevaluated = unevaluated || judged.unevaluatedOnly
		case AdmitsUnknown:
		}
	}
	switch {
	case no == len(variants) && union.Closed && (!unevaluated || union.Exclusive):
		return refused()
	case !union.Exclusive && yes > 0:
		return admitted()
	case union.Exclusive && yes > 1:
		return refused()
	case union.Exclusive && yes == 1 && no == len(variants)-1:
		return admitted()
	default:
		return undecided()
	}
}
