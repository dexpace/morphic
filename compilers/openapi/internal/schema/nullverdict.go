// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// nullVerdicts is the run's null verdicts, by statement, each settled once a
// run (nullVerdictOf), with the count of readings settling them made and of
// those reading a reference that lands on another, which only the tests read.
type nullVerdicts struct {
	of         map[*statement.Statement]nullReading
	reads      int
	aliasReads int
	// overran holds the members of a cycle whose fixpoint passed its bound
	// (fixpointReadLimit), which no component can, so their verdicts are not
	// to be trusted (nullBoundFindings).
	overran map[*statement.Statement]bool
	// lifting marks a union reading under way for a verdict
	// (settleUnionNull), which reads only verdicts already settled; unlifted
	// holds each statement whose reading was asked inside one, which none is,
	// so its verdict is not to be trusted either.
	lifting  bool
	unlifted map[*statement.Statement]bool
}

// nullVerdictsKey keys the run's nullVerdicts.
type nullVerdictsKey struct{}

// nullVerdictStore returns the run's nullVerdicts, made on the first ask.
func nullVerdictStore(loweringContext lowering.Ctx) *nullVerdicts {
	return lowering.ReadOncePerRun(loweringContext, nullVerdictsKey{}, func() *nullVerdicts {
		return &nullVerdicts{of: map[*statement.Statement]nullReading{}, overran: map[*statement.Statement]bool{},
			unlifted: map[*statement.Statement]bool{}}
	})
}

// nullVerdictOf returns what st says of null, settled once a run in dependency
// order (nullWalk): a function of st's own keywords, read in the dialect of the
// document holding it, and of the verdicts of the schemas it reads for null
// (nullReadsOf), so it is the same whichever site asks first. No depth cuts
// it. A nil st says nothing.
func nullVerdictOf(loweringContext lowering.Ctx, st *statement.Statement) nullReading {
	if st == nil {
		return nullReadingAlike(nullSilent)
	}
	store := nullVerdictStore(loweringContext)
	if verdict, ok := store.of[st]; ok {
		return verdict
	}
	walk := nullWalk{c: loweringContext, store: store, index: map[*statement.Statement]int{}}
	walk.run(st)
	return store.of[st]
}

// nullConjuncts returns the conjuncts of st's conjunction: st itself where it
// writes a reference alone, and otherwise its own keywords, then the entries
// of its inline allOf as the statement flattens them, the reference it writes
// beside its keywords first among them (statement.Statement).
func nullConjuncts(st *statement.Statement) []statement.AllOfConjunct {
	own := statement.AllOfConjunct{Schema: st.Schema}
	if st.Ref != nil {
		return []statement.AllOfConjunct{own}
	}
	return slices.Concat([]statement.AllOfConjunct{own}, st.Entries)
}

// nullTargetOf returns the statement the reference schema writes lands on at
// its first hop (declaredOf), nil where the chain it starts resolves to no
// schema, which says nothing of null.
func nullTargetOf(loweringContext lowering.Ctx, schema *statement.Schema) *statement.Statement {
	st := loweringContext.Statements().Read(schema)
	if st.Ref == nil || !st.Ref.Bound || st.Ref.Entry.Chain.Status != reftable.Resolved {
		return nil
	}
	target, _ := declaredOf(loweringContext, st)
	return target
}

// nullExpansionOf returns the statement the $dynamicRef or $recursiveRef st
// writes expands to (dynamicExpansionOf), read for null as a $ref to it is
// (GitHub #1967), and nil where st expands none.
func nullExpansionOf(loweringContext lowering.Ctx, st *statement.Statement) *statement.Statement {
	at, ok := dynamicExpansionOf(loweringContext, st)
	if !ok {
		return nil
	}
	return loweringContext.Statements().At(at)
}

// nullReadsOf returns the statements st's verdict reads, in the order
// readNull reads them: each reference's target, each union branch and each
// allOf entry a conjunct writes past the flattening depth, by conjunct, and
// the target of a dynamic reference st expands.
func nullReadsOf(loweringContext lowering.Ctx, st *statement.Statement) []*statement.Statement {
	if st.Truth != statement.Stated {
		return nil
	}
	var out []*statement.Statement
	for _, conjunctValue := range nullConjuncts(st) {
		switch {
		case conjunctValue.Ref != nil:
			if target := nullTargetOf(loweringContext, conjunctValue.Schema); target != nil {
				out = append(out, target)
			}
		case stated(conjunctValue.Schema):
			choice := conjunctValue.ChoiceKeywords()
			for _, branch := range slices.Concat(choice.OneOf, choice.AnyOf) {
				out = append(out, loweringContext.Statements().Subschema(branch))
			}
			if conjunctValue.Capped {
				for _, entry := range conjunctValue.AllOf {
					out = append(out, loweringContext.Statements().Subschema(entry))
				}
			}
		}
	}
	if expansion := nullExpansionOf(loweringContext, st); expansion != nil {
		out = append(out, expansion)
	}
	return out
}

// nullWalk is one walk settling the verdicts a first ask needs, by Tarjan's
// strongly connected components over the edges nullReadsOf gives, on stacks of
// its own: it recurses only through a union reading, once (settleUnionNull),
// and visits each statement it has not settled and each of its edges once, so
// the schemas the run reads bound it. A component is settled when its root
// closes, every component it reads settled before it.
type nullWalk struct {
	c      lowering.Ctx
	store  *nullVerdicts
	index  map[*statement.Statement]int
	low    []int
	open   []*statement.Statement
	frames []nullFrame
}

// nullFrame is one statement the walk is inside: its place in the order
// visited, its edges, and the next one to follow.
type nullFrame struct {
	st    *statement.Statement
	at    int
	edges []*statement.Statement
	next  int
}

// run walks from root. Each pass of the loop follows one edge or leaves one
// statement, so it ends after the statements and edges reached, twice over.
func (w *nullWalk) run(root *statement.Statement) {
	w.enter(root)
	for len(w.frames) > 0 {
		top := len(w.frames) - 1
		if frame := &w.frames[top]; frame.next < len(frame.edges) {
			next := frame.edges[frame.next]
			frame.next++
			w.follow(frame.at, next)
			continue
		}
		frame := w.frames[top]
		w.frames = w.frames[:top]
		if top > 0 {
			parent := w.frames[top-1].at
			w.low[parent] = min(w.low[parent], w.low[frame.at])
		}
		if w.low[frame.at] == frame.at {
			w.settle(&frame)
		}
	}
}

// enter visits st: it is given the next place in the order, pushed open, and
// its edges read.
func (w *nullWalk) enter(st *statement.Statement) {
	at := len(w.low)
	w.index[st] = at
	w.low = append(w.low, at)
	w.open = append(w.open, st)
	w.frames = append(w.frames, nullFrame{st: st, at: at, edges: nullReadsOf(w.c, st)})
}

// follow takes the edge from the statement at place from to next: settled
// already, there is nothing to walk; unvisited, it is entered; still open, it
// is on from's component.
func (w *nullWalk) follow(from int, next *statement.Statement) {
	if _, settled := w.store.of[next]; settled {
		return
	}
	at, seen := w.index[next]
	if !seen {
		w.enter(next)
		return
	}
	w.low[from] = min(w.low[from], at)
}

// settle pops the component whose root is frame's statement and records each
// member's verdict: one holding more than one statement, or one reading
// itself, is a cycle (settleNullCycle); any other is read once over its edges,
// each settled.
func (w *nullWalk) settle(frame *nullFrame) {
	from := len(w.open) - 1
	for w.open[from] != frame.st {
		from--
	}
	members := w.open[from:]
	if len(members) > 1 || slices.Contains(frame.edges, frame.st) {
		settleNullCycle(w.c, w.store, members)
	} else {
		w.store.of[frame.st] = readNullCounted(w.c, w.store, frame.st, w.store.settled)
	}
	for _, st := range members {
		settleUnionNull(w.c, w.store, st)
	}
	w.open = w.open[:from]
}

// settleUnionNull reads into the verdict of st, settled in store, what the
// union st's conjunction elects says of null beyond its branches': one
// value-set conjunct with the body says what the flat enum of its members does
// (meetNull); a null branch the nullable-inference policy lifts beside a rest
// keeping null out, no branch living, makes st null alone
// (docs/compilers/openapi.md#union-beside-structure); a oneOf refusing the null
// two live branches leave in leaves st none the policy does not widen it by
// (docs/compilers/openapi.md#union-null-only). The union reading reads only
// settled verdicts, so one asked inside another is recorded unlifted.
func settleUnionNull(loweringContext lowering.Ctx, store *nullVerdicts, st *statement.Statement) {
	verdict := store.of[st]
	lifts := loweringContext.NullableInference.Honours() && verdict.lenient != nullAdmittedByReference && holdsNullBranch(loweringContext, st)
	refuses := verdict != nullReadingAlike(nullForbidden) && holdsOneOf(st)
	if !lifts && !refuses && !holdsValueSetUnion(loweringContext, st) {
		return
	}
	if store.lifting {
		store.unlifted[st] = true
		return
	}
	store.lifting = true
	union := readElectedUnion(loweringContext, st.Schema)
	store.lifting = false
	switch {
	case union.standing == unionMeetsBody:
		verdict = meetNull(loweringContext, st, union.meetMembers, store.settled)
	case lifts && union.widened && union.lifted >= 0:
		verdict.lenient = nullAdmittedByReference
	case refuses && union.refusesNull:
		verdict = nullReadingAlike(nullForbidden)
		if readNull(loweringContext, st, nullSkip{}, store.settled).widens() {
			verdict.lenient = nullAdmittedByReference
		}
	}
	store.of[st] = verdict
}

// meetNull is what st, whose conjunction's union of value sets is one
// value-set conjunct with the body (unionMeetsBody), says of null over
// verdictOf: what a flat enum listing members, those the body admits, says
// beside the body, the union left out, the policy widening the two as it
// widens that enum's schema (nullConjunctionRead.verdict).
func meetNull(loweringContext lowering.Ctx, st *statement.Statement, members []unionMember, verdictOf func(*statement.Statement) nullReading) nullReading {
	elected, _ := readConjunction(loweringContext, st.Schema).electedUnion()
	read := readNull(loweringContext, st, nullSkip{schema: elected.holder, keyword: elected.keyword}, verdictOf)
	listed := nullReadingAlike(membersNull(members))
	read.total, read.own = read.total.conjoin(listed), read.own.conjoin(listed)
	return read.verdict()
}

// membersNull is what an enum listing members says of null, as enumNullVerdict
// reads one: silent where it lists none, admitted by the reference where it
// lists null, and forbidden otherwise.
func membersNull(members []unionMember) nullVerdict {
	switch {
	case len(members) == 0:
		return nullSilent
	case slices.ContainsFunc(members, func(member unionMember) bool { return member.value.Kind == ir.ValueNull }):
		return nullAdmittedByReference
	default:
		return nullForbidden
	}
}

// holdsValueSetUnion reports whether a conjunct of st's conjunction but a
// reference writes a union every branch of which is a value set
// (pureValueSets), the one kind of union a body meets as a value set.
func holdsValueSetUnion(loweringContext lowering.Ctx, st *statement.Statement) bool {
	if st.Truth != statement.Stated {
		return false
	}
	return slices.ContainsFunc(nullConjuncts(st), func(conjunctValue statement.AllOfConjunct) bool {
		if conjunctValue.Ref != nil || !stated(conjunctValue.Schema) {
			return false
		}
		choice := conjunctValue.ChoiceKeywords()
		return len(choice.OneOf) > 0 && pureValueSets(loweringContext, choice.OneOf) || len(choice.AnyOf) > 0 && pureValueSets(loweringContext, choice.AnyOf)
	})
}

// holdsOneOf reports whether a conjunct of st's conjunction but a reference
// writes a oneOf of more than one branch, the one kind of union that refuses
// a null two of its branches leave in.
func holdsOneOf(st *statement.Statement) bool {
	return st.Truth == statement.Stated && slices.ContainsFunc(nullConjuncts(st), func(conjunctValue statement.AllOfConjunct) bool {
		return conjunctValue.Ref == nil && stated(conjunctValue.Schema) && len(conjunctValue.ChoiceKeywords().OneOf) > 1
	})
}

// holdsNullBranch reports whether a conjunct of st's conjunction but a
// reference writes a union a branch of which is written in place and leaves
// no value but null (leavesOnlyNull), the one kind of branch the policy lifts.
func holdsNullBranch(loweringContext lowering.Ctx, st *statement.Statement) bool {
	if st.Truth != statement.Stated {
		return false
	}
	return slices.ContainsFunc(nullConjuncts(st), func(conjunctValue statement.AllOfConjunct) bool {
		if conjunctValue.Ref != nil || !stated(conjunctValue.Schema) {
			return false
		}
		choice := conjunctValue.ChoiceKeywords()
		return slices.ContainsFunc(slices.Concat(choice.OneOf, choice.AnyOf), func(branch statement.Subschema) bool {
			branchStatement := loweringContext.Statements().Subschema(branch)
			return inlineBranch(branchStatement) && leavesOnlyNull(loweringContext, branchStatement.Schema)
		})
	})
}

// settled is the verdict of st, which the walk settled before reading what
// reads it.
func (n *nullVerdicts) settled(st *statement.Statement) nullReading {
	return n.of[st]
}

// readNullCounted is readNull's verdict on st over verdictOf, counted in store.
func readNullCounted(loweringContext lowering.Ctx, store *nullVerdicts, st *statement.Statement, verdictOf func(*statement.Statement) nullReading) nullReading {
	store.reads++
	read := readNull(loweringContext, st, nullSkip{}, verdictOf)
	if read.landsOnReference {
		store.aliasReads++
	}
	return read.verdict()
}

// settleNullCycle records the verdict of each of members, a strongly
// connected component, as two least fixpoints taken in turn over answers that
// only grow: first whether each member forbids null, every member starting
// not to, then how far each admits it, every member starting silent but one
// forbidding it, which stays so. A worklist re-reads the readers of a member
// whose answer changed, so each changes a few times at most and the component
// settles in time linear in its edges, the same wherever the walk entered it.
func settleNullCycle(loweringContext lowering.Ctx, store *nullVerdicts, members []*statement.Statement) {
	cycle := newNullCycle(loweringContext, members)
	limit := cycle.fixpointReadLimit()
	forbidden := cycle.fixpoint(loweringContext, store, limit, func(int) nullReading { return nullReadingAlike(nullSilent) }, keepingForbidden)
	admitted := cycle.fixpoint(loweringContext, store, limit, func(i int) nullReading { return keepingForbidden(forbidden[i]) },
		func(read nullReading) nullReading { return read })
	for i, st := range members {
		store.of[st] = admitted[i]
	}
}

// nullCycle is a component being settled: its members, their places, and the
// members reading each.
type nullCycle struct {
	members []*statement.Statement
	place   map[*statement.Statement]int
	readers [][]int
}

// newNullCycle indexes members and, for each, the members that read it.
func newNullCycle(loweringContext lowering.Ctx, members []*statement.Statement) nullCycle {
	cycle := nullCycle{members: members, place: make(map[*statement.Statement]int, len(members)), readers: make([][]int, len(members))}
	for i, st := range members {
		cycle.place[st] = i
	}
	for i, st := range members {
		for _, edge := range nullReadsOf(loweringContext, st) {
			if at, in := cycle.place[edge]; in && !slices.Contains(cycle.readers[at], i) {
				cycle.readers[at] = append(cycle.readers[at], i)
			}
		}
	}
	return cycle
}

// nullReadingHeight is how often one member's answer changes in a fixpoint
// at most: each of a reading's three verdicts only grows, through the four
// values a verdict takes, three steps each.
const nullReadingHeight = 9

// fixpointReadLimit is the most reads one fixpoint over c makes: each member
// once, and each member once more for each change a member it reads makes,
// which nullReadingHeight bounds per member, so once per edge per change.
func (c nullCycle) fixpointReadLimit() int {
	edges := 0
	for _, readers := range c.readers {
		edges += len(readers)
	}
	return len(c.members) + nullReadingHeight*edges
}

// keepingForbidden is read where it forbids null, under each reading, and
// silent otherwise: the first fixpoint's answer, which only a forbidding
// verdict passes on.
func keepingForbidden(read nullReading) nullReading {
	return nullReading{declared: keepForbidden(read.declared), lenient: keepForbidden(read.lenient), held: keepForbidden(read.held)}
}

// keepForbidden is verdict where it forbids null, and silent otherwise.
func keepForbidden(verdict nullVerdict) nullVerdict {
	if verdict == nullForbidden {
		return nullForbidden
	}
	return nullSilent
}

// fixpoint returns the members' least fixpoint of answer over readNull,
// starting each at start: each member is read over the component's answers so
// far and the settled verdicts outside it, and re-read where one it reads
// changed, until none changes. The second fixpoint starts each member the
// first found forbidding null forbidding it, so its readNull answers forbid
// exactly there, and every answer only grows. It reads limit times at most
// (fixpointReadLimit), which no component reaches; one that would is recorded
// as overrun.
func (c nullCycle) fixpoint(loweringContext lowering.Ctx, store *nullVerdicts, limit int, start func(int) nullReading,
	answer func(nullReading) nullReading,
) []nullReading {
	answers := make([]nullReading, len(c.members))
	pending := make([]bool, len(c.members))
	work := make([]int, 0, len(c.members))
	for i := range c.members {
		answers[i], pending[i] = start(i), true
		work = append(work, i)
	}
	verdictOf := func(st *statement.Statement) nullReading {
		if at, in := c.place[st]; in {
			return answers[at]
		}
		return store.of[st]
	}
	for reads := 0; len(work) > 0; reads++ {
		if reads == limit {
			for _, st := range c.members {
				store.overran[st] = true
			}
			break
		}
		i := work[len(work)-1]
		work, pending[i] = work[:len(work)-1], false
		next := answer(readNullCounted(loweringContext, store, c.members[i], verdictOf))
		if next == answers[i] {
			continue
		}
		answers[i] = next
		for _, reader := range c.readers[i] {
			if !pending[reader] {
				pending[reader], work = true, append(work, reader)
			}
		}
	}
	return answers
}
