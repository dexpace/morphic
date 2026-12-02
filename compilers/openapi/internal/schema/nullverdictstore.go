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

// nullVerdictCache is the run's null verdicts, by statement, each settled once
// a run (nullVerdictReadingsOf), with the count of readings settling them made
// and of those reading a reference that lands on another, which only the tests
// read.
type nullVerdictCache struct {
	of         map[*statement.Statement]nullVerdictReadings
	reads      int
	aliasReads int
	// overran holds the members of a cycle whose fixpoint passed its bound
	// (fixpointReadLimit), which no component can, so their verdicts are not
	// to be trusted (nullBoundFindings).
	overran map[*statement.Statement]bool
	// readingUnionNull marks a union reading under way for a verdict
	// (settleUnionNull), which reads only verdicts already settled;
	// askedDuringUnionReading
	// holds each statement whose reading was asked inside one, which none is,
	// so its verdict is not to be trusted either.
	readingUnionNull        bool
	askedDuringUnionReading map[*statement.Statement]bool
}

// nullVerdictCacheKey keys the run's nullVerdictCache.
type nullVerdictCacheKey struct{}

// nullVerdictStore returns the run's nullVerdictCache, made on the first ask.
func nullVerdictStore(loweringContext lowering.Ctx) *nullVerdictCache {
	return lowering.ReadOncePerRun(loweringContext, nullVerdictCacheKey{}, func() *nullVerdictCache {
		return &nullVerdictCache{of: map[*statement.Statement]nullVerdictReadings{}, overran: map[*statement.Statement]bool{},
			askedDuringUnionReading: map[*statement.Statement]bool{}}
	})
}

// nullVerdictReadingsOf returns what schemaStatement says of null, settled once
// a run in dependency order (walkComponents): a function of schemaStatement's
// own keywords, read in the dialect of the document holding it, and of the
// verdicts of the schemas it reads for null (nullReadsOf), so it is the same
// whichever site asks first. No depth cuts it, and the walk recurses only
// through a union reading, once (settleUnionNull). A nil schemaStatement says
// nothing.
func nullVerdictReadingsOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) nullVerdictReadings {
	if schemaStatement == nil {
		return nullVerdictReadingsAlike(nullSaysNothing)
	}
	store := nullVerdictStore(loweringContext)
	if verdict, ok := store.of[schemaStatement]; ok {
		return verdict
	}
	walkComponents(schemaStatement,
		func(next *statement.Statement) []*statement.Statement { return nullReadsOf(loweringContext, next) },
		func(next *statement.Statement) bool { _, settled := store.of[next]; return settled },
		func(component closedComponent[*statement.Statement]) {
			settleNullComponent(loweringContext, store, component)
		})
	return store.of[schemaStatement]
}

// nullConjuncts returns the conjuncts of schemaStatement's conjunction:
// schemaStatement itself where it writes a reference alone, and otherwise its
// own keywords, then the entries of its inline allOf as the statement flattens
// them, the reference it writes beside its keywords first among them
// (statement.Statement).
func nullConjuncts(schemaStatement *statement.Statement) []statement.AllOfConjunct {
	own := statement.AllOfConjunct{Schema: schemaStatement.Schema}
	if schemaStatement.Ref != nil {
		return []statement.AllOfConjunct{own}
	}
	return slices.Concat([]statement.AllOfConjunct{own}, schemaStatement.Entries)
}

// nullTargetOf returns the statement the reference schema writes lands on at
// its first hop (declaredOf), nil where the chain it starts resolves to no
// schema, which says nothing of null.
func nullTargetOf(loweringContext lowering.Ctx, schema *statement.Schema) *statement.Statement {
	schemaStatement := loweringContext.Statements().Read(schema)
	if schemaStatement.Ref == nil || !schemaStatement.Ref.Bound || schemaStatement.Ref.Entry.Chain.Status != reftable.Resolved {
		return nil
	}
	target, _ := declaredOf(loweringContext, schemaStatement)
	return target
}

// nullExpansionOf returns the statement the $dynamicRef or $recursiveRef
// schemaStatement writes expands to (dynamicExpansionOf), read for null as a
// $ref to it is (GitHub #1967), and nil where schemaStatement expands none.
func nullExpansionOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) *statement.Statement {
	at, ok := dynamicExpansionOf(loweringContext, schemaStatement)
	if !ok {
		return nil
	}
	return loweringContext.Statements().At(at)
}

// nullReadsOf returns the statements schemaStatement's verdict reads, as
// readNull asks them, in that order: each reference's target, each union branch
// and each allOf entry a conjunct writes past the flattening depth, by
// conjunct, and the target of a dynamic reference schemaStatement expands. The
// walk's edges are the reading's own, so the union reading that lifts a verdict
// (settleUnionNull), which reads schemaStatement's conjunction and the branches
// of its union, finds each settled.
func nullReadsOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) []*statement.Statement {
	var out []*statement.Statement
	readNull(loweringContext, schemaStatement, nullSkip{}, func(read *statement.Statement) nullVerdictReadings {
		out = append(out, read)
		return nullVerdictReadingsAlike(nullSaysNothing)
	})
	return out
}

// settleNullComponent records the verdict of each member of component, a
// component nullVerdictReadingsOf's walk closed: one holding more than one
// statement, or one reading itself, is a cycle (settleNullCycle); any other is
// read once over its edges, each settled. Each member's union is read last.
func settleNullComponent(loweringContext lowering.Ctx, store *nullVerdictCache, component closedComponent[*statement.Statement]) {
	if component.cyclic {
		settleNullCycle(loweringContext, store, component.members)
	} else {
		root := component.members[0]
		store.of[root] = readNullCounted(loweringContext, store, root, store.settled)
	}
	for _, schemaStatement := range component.members {
		settleUnionNull(loweringContext, store, schemaStatement)
	}
}

// settleUnionNull reads into the verdict of schemaStatement, settled in store,
// what the union schemaStatement's conjunction elects says of null beyond its
// branches': one value-set conjunct with the body says what the flat enum of
// its members does (filteredMembersNull); a null branch the nullable-inference
// policy lifts beside a rest keeping null out, no branch living, makes
// schemaStatement null alone
// (docs/compilers/openapi.md#union-beside-structure); a oneOf refusing the null
// two live branches leave in leaves schemaStatement none the policy does not
// widen it by (docs/compilers/openapi.md#union-null-only). The union reading
// reads only settled verdicts, so one asked inside another is recorded
// unlifted.
func settleUnionNull(loweringContext lowering.Ctx, store *nullVerdictCache, schemaStatement *statement.Statement) {
	verdict := store.of[schemaStatement]
	lifts := loweringContext.NullableInference.Honours() && verdict.underInference != nullAdmittedByReference && holdsNullBranch(loweringContext, schemaStatement)
	refuses := verdict != nullVerdictReadingsAlike(nullForbidden) && holdsOneOf(schemaStatement)
	if !lifts && !refuses && !holdsValueSetUnion(loweringContext, schemaStatement) {
		return
	}
	if store.readingUnionNull {
		store.askedDuringUnionReading[schemaStatement] = true
		return
	}
	store.readingUnionNull = true
	union := readLoweredUnion(loweringContext, schemaStatement.Schema)
	store.readingUnionNull = false
	_, liftsBranch := union.liftedBranch()
	switch {
	case union.besideRest == unionMembersFilteredByRest:
		verdict = filteredMembersNull(loweringContext, schemaStatement, union.admittedMembers.members, store.settled)
	case lifts && liftsBranch:
		verdict.underInference = nullAdmittedByReference
	case refuses && union.refusesNull:
		verdict = nullVerdictReadingsAlike(nullForbidden)
		if readNull(loweringContext, schemaStatement, nullSkip{}, store.settled).widens() {
			verdict.underInference = nullAdmittedByReference
		}
	}
	store.of[schemaStatement] = verdict
}

// filteredMembersNull is what schemaStatement, whose conjunction's union of
// value sets is one value-set conjunct with the body
// (unionMembersFilteredByRest), says of null over verdictOf: what a flat enum
// listing members, those the body admits, says beside the body, the union left
// out, the policy widening the two as it widens that enum's schema
// (nullConjunctionRead.verdict).
func filteredMembersNull(loweringContext lowering.Ctx, schemaStatement *statement.Statement, members []unionMember, verdictOf func(*statement.Statement) nullVerdictReadings) nullVerdictReadings {
	loweredUnion, _ := readConjunction(loweringContext, schemaStatement.Schema).loweredUnion()
	read := readNull(loweringContext, schemaStatement, nullSkip{schema: loweredUnion.holder, keyword: loweredUnion.keyword}, verdictOf)
	listed := nullVerdictReadingsAlike(membersNull(members))
	read.total, read.own = read.total.conjoin(listed), read.own.conjoin(listed)
	return read.verdict()
}

// membersNull is what an enum listing members says of null, as enumNullVerdict
// reads one: silent where it lists none, admitted by the reference where it
// lists null, and forbidden otherwise.
func membersNull(members []unionMember) nullVerdict {
	switch {
	case len(members) == 0:
		return nullSaysNothing
	case slices.ContainsFunc(members, func(member unionMember) bool { return member.value.Kind == ir.ValueNull }):
		return nullAdmittedByReference
	default:
		return nullForbidden
	}
}

// holdsValueSetUnion reports whether a conjunct of schemaStatement's
// conjunction but a reference writes a union every branch of which is a value
// set (pureValueSets), the one kind of union a body meets as a value set.
func holdsValueSetUnion(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	if schemaStatement.Truth != statement.Stated {
		return false
	}
	return slices.ContainsFunc(nullConjuncts(schemaStatement), func(conjunctValue statement.AllOfConjunct) bool {
		if conjunctValue.Ref != nil || !stated(conjunctValue.Schema) {
			return false
		}
		choice := conjunctValue.ChoiceKeywords()
		return len(choice.OneOf) > 0 && pureValueSets(loweringContext, choice.OneOf) || len(choice.AnyOf) > 0 && pureValueSets(loweringContext, choice.AnyOf)
	})
}

// holdsOneOf reports whether a conjunct of schemaStatement's conjunction but a
// reference writes a oneOf of more than one branch, the one kind of union that
// refuses a null two of its branches leave in.
func holdsOneOf(schemaStatement *statement.Statement) bool {
	return schemaStatement.Truth == statement.Stated && slices.ContainsFunc(nullConjuncts(schemaStatement), func(conjunctValue statement.AllOfConjunct) bool {
		return conjunctValue.Ref == nil && stated(conjunctValue.Schema) && len(conjunctValue.ChoiceKeywords().OneOf) > 1
	})
}

// holdsNullBranch reports whether a conjunct of schemaStatement's conjunction
// but a reference writes a union a branch of which is written in place and
// leaves no value but null (leavesOnlyNull), the one kind of branch the policy
// lifts.
func holdsNullBranch(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	if schemaStatement.Truth != statement.Stated {
		return false
	}
	return slices.ContainsFunc(nullConjuncts(schemaStatement), func(conjunctValue statement.AllOfConjunct) bool {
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

// settled is the verdict of schemaStatement, which the walk settled before
// reading what reads it.
func (n *nullVerdictCache) settled(schemaStatement *statement.Statement) nullVerdictReadings {
	return n.of[schemaStatement]
}

// readNullCounted is readNull's verdict on schemaStatement over verdictOf,
// counted in store.
func readNullCounted(loweringContext lowering.Ctx, store *nullVerdictCache, schemaStatement *statement.Statement, verdictOf func(*statement.Statement) nullVerdictReadings) nullVerdictReadings {
	store.reads++
	read := readNull(loweringContext, schemaStatement, nullSkip{}, verdictOf)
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
func settleNullCycle(loweringContext lowering.Ctx, store *nullVerdictCache, members []*statement.Statement) {
	cycle := newNullCycle(loweringContext, members)
	limit := cycle.fixpointReadLimit()
	forbidden := cycle.fixpoint(loweringContext, store, limit, func(int) nullVerdictReadings { return nullVerdictReadingsAlike(nullSaysNothing) }, keepingForbidden)
	admitted := cycle.fixpoint(loweringContext, store, limit, func(i int) nullVerdictReadings { return keepingForbidden(forbidden[i]) },
		func(read nullVerdictReadings) nullVerdictReadings { return read })
	for i, schemaStatement := range members {
		store.of[schemaStatement] = admitted[i]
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
	for i, schemaStatement := range members {
		cycle.place[schemaStatement] = i
	}
	for i, schemaStatement := range members {
		for _, edge := range nullReadsOf(loweringContext, schemaStatement) {
			if at, in := cycle.place[edge]; in && !slices.Contains(cycle.readers[at], i) {
				cycle.readers[at] = append(cycle.readers[at], i)
			}
		}
	}
	return cycle
}

// nullVerdictReadingsHeight is how often one member's answer changes in a
// fixpoint at most: each of a reading's three verdicts only grows, through the
// four values a verdict takes, three steps each.
const nullVerdictReadingsHeight = 9

// fixpointReadLimit is the most reads one fixpoint over c makes: each member
// once, and each member once more for each change a member it reads makes,
// which nullVerdictReadingsHeight bounds per member, so once per edge per
// change.
func (c nullCycle) fixpointReadLimit() int {
	edges := 0
	for _, readers := range c.readers {
		edges += len(readers)
	}
	return len(c.members) + nullVerdictReadingsHeight*edges
}

// keepingForbidden is read where it forbids null, under each reading, and
// silent otherwise: the first fixpoint's answer, which only a forbidding
// verdict passes on.
func keepingForbidden(read nullVerdictReadings) nullVerdictReadings {
	return nullVerdictReadings{asDeclared: keepForbidden(read.asDeclared), underInference: keepForbidden(read.underInference), asLowered: keepForbidden(read.asLowered)}
}

// keepForbidden is verdict where it forbids null, and silent otherwise.
func keepForbidden(verdict nullVerdict) nullVerdict {
	if verdict == nullForbidden {
		return nullForbidden
	}
	return nullSaysNothing
}

// fixpoint returns the members' least fixpoint of answer over readNull,
// starting each at start: each member is read over the component's answers so
// far and the settled verdicts outside it, and re-read where one it reads
// changed, until none changes. The second fixpoint starts each member the
// first found forbidding null forbidding it, so its readNull answers forbid
// exactly there, and every answer only grows. It reads limit times at most
// (fixpointReadLimit), which no component reaches; one that would is recorded
// as overrun.
func (c nullCycle) fixpoint(loweringContext lowering.Ctx, store *nullVerdictCache, limit int, start func(int) nullVerdictReadings,
	answer func(nullVerdictReadings) nullVerdictReadings,
) []nullVerdictReadings {
	answers := make([]nullVerdictReadings, len(c.members))
	pending := make([]bool, len(c.members))
	work := make([]int, 0, len(c.members))
	for i := range c.members {
		answers[i], pending[i] = start(i), true
		work = append(work, i)
	}
	verdictOf := func(schemaStatement *statement.Statement) nullVerdictReadings {
		if at, in := c.place[schemaStatement]; in {
			return answers[at]
		}
		return store.of[schemaStatement]
	}
	for reads := 0; len(work) > 0; reads++ {
		if reads == limit {
			for _, schemaStatement := range c.members {
				store.overran[schemaStatement] = true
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
