// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "github.com/dexpace/morphic/stronglyconnected"

// admissionFrame is one type a value node's walk has opened: its edges to the
// types judged against the same value node (a union's variants, a model's
// unflattened composition entries), and what is read off them so far.
type admissionFrame struct {
	node  TypeDef
	edges []admissionEdge
	// outcomes holds each edge's answer as it was judged before the type it
	// ends on, one for each edge followed.
	outcomes []edgeOutcome
	// opened lists, in order, the types the edges that open one end on, whose
	// answers the type reads once each is judged.
	opened []TypeID
	// local is what the type itself decides, beside its edges.
	local admissionAnswer
	// selfEdge reports that an edge ends on the type itself.
	selfEdge bool
}

// edgeOutcome is what one edge of a frame decided before the type it ends on
// was judged, and whether that type is judged through it.
type edgeOutcome struct {
	judged admissionAnswer
	// opens reports that the edge's end is judged beside it, whose answer
	// joins judged once it is.
	opens bool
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

// admissionSearch is the state of one value node's walk, the visitor of a
// stronglyconnected.Search over the types its edges reach, each answer
// committed once its component closes.
type admissionSearch struct {
	call  *admissionCall
	value *Value
	// members answers which members value holds, where it is an object.
	members objectMembers
	depth   int
	// frames holds each type met whose component is not closed.
	frames map[TypeID]*admissionFrame
}

// judgeNode judges value against the type id names, an end no alias chain
// passes, by a walk over the types its edges reach at the same value node,
// committing answers by strongly connected component in Tarjan's order. Every
// edge is judged, with no early exit, no answer is read before its component
// closes, every member of a component holding a cycle answers unknown, and
// each closed one is kept for the call. Each type it opens takes a judgment,
// and one it has none left for answers unknown.
func (call *admissionCall) judgeNode(id TypeID, value *Value, depth int) admissionAnswer {
	if judged, settled := call.memo[admissionKey{id, value}]; settled {
		return judged
	}
	if !call.take() {
		return undecided()
	}
	search := &admissionSearch{call: call, value: value, members: objectMembers{value: value}, depth: depth,
		frames: map[TypeID]*admissionFrame{}}
	stronglyconnected.NewSearch[TypeID](search).From(id)
	return call.memo[admissionKey{id, value}]
}

// Edge returns the type from's edge at index ends on, which the search follows
// where it is judged beside the edge, and false past from's last edge. The
// first ask of a type opens it: its own answer and its edges.
func (search *admissionSearch) Edge(from TypeID, index int) (to TypeID, follow, more bool) {
	frame := search.frames[from]
	if index == 0 {
		frame = search.openFrame(from)
	}
	if index == len(frame.edges) {
		return "", false, false
	}
	to, follow = search.followEdge(from, frame, &frame.edges[index])
	return to, follow, true
}

// openFrame meets the type id: its own answer and its edges.
func (search *admissionSearch) openFrame(id TypeID) *admissionFrame {
	node := search.call.reader.nodeOf(id)
	local, edges := search.call.localAnswer(id, node, search.value, search.depth)
	frame := &admissionFrame{node: node, edges: edges, outcomes: make([]edgeOutcome, 0, len(edges)), local: local}
	search.frames[id] = frame
	return frame
}

// followEdge judges edge of the frame of the type from, records what it
// decides, and returns the type it ends on and whether the search is to follow
// it: a type opened for the first time, which takes a judgment, or one on the
// stack, which joins the cycle and is unknown meanwhile.
func (search *admissionSearch) followEdge(from TypeID, frame *admissionFrame, edge *admissionEdge) (TypeID, bool) {
	if search.lacksRequired(edge) {
		search.call.take() // spent as opening the model would; a call past its limit answers unknown
		frame.record(refused(), false)
		return "", false
	}
	judged, end, endLeftToJudge := search.call.throughChain(edge.ref, search.value, search.depth)
	if edge.unmodeled != nil {
		judged = judged.and(keptEntryAnswer(edge.unmodeled, search.call.reader.sourceFormats, search.value))
	}
	if !endLeftToJudge {
		frame.record(judged, false)
		return "", false
	}
	if settled, closed := search.call.memo[admissionKey{end, search.value}]; closed {
		frame.record(judged.and(settled), false)
		return "", false
	}
	if _, onStack := search.frames[end]; onStack {
		frame.selfEdge = frame.selfEdge || end == from
		frame.record(undecided(), false)
		return end, true
	}
	if !search.call.take() {
		frame.record(undecided(), false)
		return "", false
	}
	frame.record(judged, true)
	frame.opened = append(frame.opened, end)
	return end, true
}

// record keeps what an edge decided, and whether its end is judged beside it.
func (frame *admissionFrame) record(judged admissionAnswer, opens bool) {
	frame.outcomes = append(frame.outcomes, edgeOutcome{judged: judged, opens: opens})
}

// lacksRequired reports whether the value, an object, lacks a member edge
// requires: opening the model the edge ends on would judge it no whatever else
// holds, its required members unmet and no edge of its own able to place it
// in a cycle, so the edge's answer is a plain no. A frame is open only within
// the depth a walk judges at (throughChain).
func (search *admissionSearch) lacksRequired(edge *admissionEdge) bool {
	switch {
	case search.value.Kind != ValueObject:
		return false
	case edge.alone != nil:
		return lacksOwnRequired(edge.alone, &search.members)
	default:
		return edge.requires != nil && requiredAnswer(edge.requires, &search.members).admission == AdmitsNo
	}
}

// LeaveVertex has nothing to keep of a type left: its component's answer is
// committed as the component closes.
func (*admissionSearch) LeaveVertex(TypeID) {}

// CloseComponent commits the answers of the component whose first member is
// members[0]: that type's own, where it is alone and reaches itself by no edge,
// and unknown for every member of one holding a cycle.
func (search *admissionSearch) CloseComponent(members []TypeID) {
	root := search.frames[members[0]]
	if len(members) > 1 || root.selfEdge {
		for _, id := range members {
			search.call.memo[admissionKey{id, search.value}] = undecided()
		}
	} else {
		search.call.memo[admissionKey{members[0], search.value}] = search.combineEdges(root)
	}
	for _, id := range members {
		delete(search.frames, id)
	}
}

// edgeAnswers returns the answer of each edge of frame, a type its edge
// opened joined by what that type was judged. A component alone has judged
// each type its edges opened before it closes; an answer not held is the zero
// one, which is unknown.
func (search *admissionSearch) edgeAnswers(frame *admissionFrame) []admissionAnswer {
	answers := make([]admissionAnswer, len(frame.outcomes))
	opened := frame.opened
	for i, outcome := range frame.outcomes {
		answers[i] = outcome.judged
		if !outcome.opens {
			continue
		}
		answers[i] = outcome.judged.and(search.call.memo[admissionKey{opened[0], search.value}])
		opened = opened[1:]
	}
	return answers
}

// combineEdges is a closed frame's answer from its own and its edges': a
// union counts its variants (unionAnswer), and any other node holds each edge
// beside its own.
func (search *admissionSearch) combineEdges(done *admissionFrame) admissionAnswer {
	edgeAnswers := search.edgeAnswers(done)
	if union, isUnion := done.node.(*Union); isUnion {
		return done.local.and(unionAnswer(union, edgeAnswers))
	}
	judged := done.local
	for _, edge := range edgeAnswers {
		judged = judged.and(edge)
	}
	return judged
}

// unionAnswer counts a union's variants: an anyOf admits on any yes and
// refuses where every variant refuses, but where one refuses only members it
// leaves unevaluated, which another matching variant may evaluate; a oneOf
// admits where exactly one says yes and every other no, and refuses where two
// say yes or none does.
// An open union may hold a variant it does not list, so refusing everywhere it
// lists is unknown.
func unionAnswer(union *Union, variants []admissionAnswer) admissionAnswer {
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
