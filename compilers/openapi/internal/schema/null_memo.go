// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"iter"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// nullAnswerMemo is the run's null answers by statement (nullAnswerReadingsOf).
// reads counts the readings settling them, and aliasReads those landing on
// another reference, which only the tests read.
type nullAnswerMemo struct {
	of map[*schemaast.NormalizedSchema]nullAnswerReadings
	// overran holds the members of a cycle whose fixpoint passed its bound
	// (fixpointReadLimit), which no component can, so their answers are not
	// to be trusted (nullBoundFindings).
	overran map[*schemaast.NormalizedSchema]bool
	// askedDuringUnionReading holds each statement whose reading was asked
	// inside a union reading, which none is, so its answer is not to be
	// trusted either.
	askedDuringUnionReading map[*schemaast.NormalizedSchema]bool
	reads                   int
	aliasReads              int
	// readingUnionNull marks a union reading under way for an answer
	// (settleUnionNull), which reads only answers already settled.
	readingUnionNull bool
}

// nullAnswerMemoKey keys the run's nullAnswerMemo.
type nullAnswerMemoKey struct{}

// nullAnswerMemoOf returns the run's nullAnswerMemo, made on the first ask.
func nullAnswerMemoOf(loweringContext schemactx.Context) *nullAnswerMemo {
	return schemactx.Memoize(loweringContext, nullAnswerMemoKey{}, func() *nullAnswerMemo {
		return &nullAnswerMemo{of: map[*schemaast.NormalizedSchema]nullAnswerReadings{}, overran: map[*schemaast.NormalizedSchema]bool{},
			askedDuringUnionReading: map[*schemaast.NormalizedSchema]bool{}}
	})
}

// nullAnswerReadingsOf returns what schemaStatement says of null, settled once
// a run in dependency order (walkComponents) from its own keywords and the
// answers of the schemas it reads for null, so it is the same whichever site
// asks first. No depth cuts it: the walk recurses only through a union
// reading, once (settleUnionNull).
func nullAnswerReadingsOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) nullAnswerReadings {
	if schemaStatement == nil {
		return nullAnswerReadingsAlike(nullUnconstrained)
	}
	store := nullAnswerMemoOf(loweringContext)
	if answer, ok := store.of[schemaStatement]; ok {
		return answer
	}
	if hasNoNullEdges(schemaStatement) {
		store.reads++
		answer := readNull(loweringContext, schemaStatement, nullSkip{}, nil).answer()
		store.of[schemaStatement] = answer
		return answer
	}
	walkComponentsIn(statementWalkPool(loweringContext), schemaStatement,
		func(next *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
			return nullReadsOf(loweringContext, next)
		},
		func(next *schemaast.NormalizedSchema) bool { _, settled := store.of[next]; return settled },
		func(component closedComponent[*schemaast.NormalizedSchema]) {
			settleNullComponent(loweringContext, store, component)
		})
	return store.of[schemaStatement]
}

// hasNoNullEdges reports whether readNull on schemaStatement reads no other
// statement, allowing leaf schemas to settle without a graph walk or closure.
func hasNoNullEdges(schemaStatement *schemaast.NormalizedSchema) bool {
	return schemaStatement.Form != schemaast.FormObject ||
		schemaStatement.Ref == nil && len(schemaStatement.Entries) == 0 && len(schemaStatement.AllOf) == 0 &&
			!declaresUnion(schemaStatement.Schema) && !declaresDynamicRef(schemaStatement.Schema)
}

// eachNullConjunct yields the conjuncts of schemaStatement's conjunction:
// itself where it writes a reference alone, else its own keywords then its
// flattened entries, a reference beside its keywords first.
func eachNullConjunct(schemaStatement *schemaast.NormalizedSchema) iter.Seq[schemaast.AllOfConjunct] {
	return func(yield func(schemaast.AllOfConjunct) bool) {
		if !yield(schemaast.AllOfConjunct{Schema: schemaStatement.Schema}) || schemaStatement.Ref != nil {
			return
		}
		for _, entry := range schemaStatement.Entries {
			if !yield(entry) {
				return
			}
		}
	}
}

// nullTargetOf returns the statement the reference schema writes lands on at
// its first hop (declaredOf), nil where the chain it starts resolves to no
// schema, which says nothing of null.
func nullTargetOf(loweringContext schemactx.Context, schema *schemaast.Schema) *schemaast.NormalizedSchema {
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
func nullExpansionOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) *schemaast.NormalizedSchema {
	at, ok := dynamicExpansionOf(loweringContext, schemaStatement)
	if !ok {
		return nil
	}
	return loweringContext.Statements().At(at)
}

// nullReadsOf returns the statements readNull reads for schemaStatement's
// answer, in its order. The walk's edges are the reading's own, so the union
// reading (settleUnionNull) finds each it reads settled.
func nullReadsOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	var out []*schemaast.NormalizedSchema
	readNull(loweringContext, schemaStatement, nullSkip{}, func(read *schemaast.NormalizedSchema) nullAnswerReadings {
		out = append(out, read)
		return nullAnswerReadingsAlike(nullUnconstrained)
	})
	return out
}

// settleNullComponent records the answer of each member of component, which
// nullAnswerReadingsOf's walk closed, then reads each member's union over the
// settled answers.
func settleNullComponent(loweringContext schemactx.Context, store *nullAnswerMemo, component closedComponent[*schemaast.NormalizedSchema]) {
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

// settleUnionNull reads into schemaStatement's settled answer what the union
// its conjunction chooses says of null beyond its branches': a filtered value
// set as its members' flat enum, a lifted null branch
// (docs/compilers/openapi.md#union-beside-structure), a oneOf's refusal
// (docs/compilers/openapi.md#union-null-only). It reads only settled answers,
// so one asked inside another union reading is recorded unlifted.
func settleUnionNull(loweringContext schemactx.Context, store *nullAnswerMemo, schemaStatement *schemaast.NormalizedSchema) {
	answer := store.of[schemaStatement]
	lifts := loweringContext.NullableInference.Enabled() && answer.underInference != nullAdmittedByReference && holdsNullBranch(loweringContext, schemaStatement)
	refuses := answer != nullAnswerReadingsAlike(nullForbidden) && holdsOneOf(schemaStatement)
	variantsNull := answer.asDeclared == nullAdmittedByVariants || answer.underInference == nullAdmittedByVariants
	if !lifts && !refuses && !variantsNull && !holdsValueSetUnion(loweringContext, schemaStatement) {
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
	filtered, isFiltered := union.besideRest.(unionMembersFilteredByRest)
	_, leavesNull := union.besideRest.(unionLeavesNullAlone)
	switch {
	case isFiltered:
		answer = filteredMembersNull(loweringContext, schemaStatement, filtered.admittedMembers.members, store.settled)
	case lifts && liftsBranch:
		answer.underInference = nullAdmittedByReference
	case refuses && union.refusesNull:
		answer = refusedUnionNull(loweringContext, schemaStatement, store.settled)
	case variantsNull && leavesNull:
		answer = promoteVariantsNull(answer)
	case (variantsNull || refuses) && stated(schemaStatement.Schema):
		conjunctionRead := readConjunction(loweringContext, schemaStatement.Schema)
		_, lowersUnion := conjunctionRead.loweredUnion()
		if len(conjunctionRead.unions) > 1 && !lowersUnion && admissionOf(loweringContext, schemaStatement).admits == 0 {
			if unchosenOneOfRefusesNull(loweringContext, conjunctionRead.unions, store.settled) {
				answer = refusedUnionNull(loweringContext, schemaStatement, store.settled)
			} else if variantsNull {
				answer = promoteVariantsNull(answer)
			}
		}
	}
	store.of[schemaStatement] = answer
}

// refusedUnionNull returns the null reading when a oneOf refuses null,
// preserving lenient widening where the policy widens the conjunction.
func refusedUnionNull(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, answerOf nullAnswerLookup) nullAnswerReadings {
	answer := nullAnswerReadingsAlike(nullForbidden)
	if readNull(loweringContext, schemaStatement, nullSkip{}, answerOf).widens() {
		answer.underInference = nullAdmittedByReference
	}
	return answer
}

// promoteVariantsNull promotes variant-held null readings to reference-held
// when a union conjunction lowers to a closed empty Enum (which has no
// variants to hold null).
func promoteVariantsNull(answer nullAnswerReadings) nullAnswerReadings {
	if answer.asDeclared == nullAdmittedByVariants {
		answer.asDeclared = nullAdmittedByReference
	}
	if answer.underInference == nullAdmittedByVariants {
		answer.underInference = nullAdmittedByReference
	}
	if answer.asLowered == nullAdmittedByVariants {
		answer.asLowered = nullAdmittedByReference
	}
	return answer
}

// unchosenOneOfRefusesNull reports whether any exclusive union in unions has
// more than one branch leaving null in under settled answers.
func unchosenOneOfRefusesNull(loweringContext schemactx.Context, unions []conjunctionUnion, answerOf nullAnswerLookup) bool {
	for _, union := range unions {
		if !union.keyword.Exclusive() {
			continue
		}
		nullBranches := 0
		for _, branch := range union.branches() {
			if !answerOf(loweringContext.Statements().Subschema(branch)).forbids(loweringContext) {
				nullBranches++
				if nullBranches > 1 {
					return true
				}
			}
		}
	}
	return false
}

// filteredMembersNull is what schemaStatement, whose union of value sets its
// rest filters (unionMembersFilteredByRest), says of null: what the rest says
// beside a flat enum of members, those it admits, read as that enum's schema
// is (nullConjunctionRead.answer).
func filteredMembersNull(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, members []unionMember, answerOf nullAnswerLookup) nullAnswerReadings {
	loweredUnion, _ := readConjunction(loweringContext, schemaStatement.Schema).loweredUnion()
	read := readNull(loweringContext, schemaStatement, nullSkip{schema: loweredUnion.holder, keyword: loweredUnion.keyword}, answerOf)
	listed := nullAnswerReadingsAlike(membersNull(members))
	read.total, read.own = read.total.conjoin(listed), read.own.conjoin(listed)
	return read.answer()
}

// membersNull is what an enum listing members says of null, as enumNullAnswer
// reads one.
func membersNull(members []unionMember) nullabilityState {
	switch {
	case len(members) == 0:
		return nullUnconstrained
	case slices.ContainsFunc(members, func(member unionMember) bool { return member.value.Kind == ir.ValueNull }):
		return nullAdmittedByReference
	default:
		return nullForbidden
	}
}

// conjunctWritesUnion reports whether a conjunct of schemaStatement's
// conjunction but a reference writes a union match holds for, by its keyword
// and the branches it lists.
func conjunctWritesUnion(schemaStatement *schemaast.NormalizedSchema, match func(unionKeyword, []schemaast.Subschema) bool) bool {
	if schemaStatement.Form != schemaast.FormObject {
		return false
	}
	for conj := range eachNullConjunct(schemaStatement) {
		if conj.Ref != nil || !stated(conj.Schema) {
			continue
		}
		for _, union := range unionKeywords {
			if branches := union.branchesOf(conj.Schema); len(branches) > 0 && match(union, branches) {
				return true
			}
		}
	}
	return false
}

// holdsValueSetUnion reports whether a conjunct of schemaStatement but a
// reference writes a union of value sets, the one kind a rest filters as a set.
func holdsValueSetUnion(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) bool {
	return conjunctWritesUnion(schemaStatement, func(_ unionKeyword, branches []schemaast.Subschema) bool {
		return pureValueSets(loweringContext, branches)
	})
}

// holdsOneOf reports whether a conjunct of schemaStatement's conjunction but a
// reference writes a oneOf of more than one branch, the one kind of union that
// refuses a null two of its branches leave in.
func holdsOneOf(schemaStatement *schemaast.NormalizedSchema) bool {
	return conjunctWritesUnion(schemaStatement, func(union unionKeyword, branches []schemaast.Subschema) bool {
		return union.Exclusive() && len(branches) > 1
	})
}

// holdsNullBranch reports whether a conjunct of schemaStatement's conjunction
// but a reference writes a union a branch of which is written in place and
// leaves no value but null (leavesOnlyNull), the one kind of branch the policy
// lifts.
func holdsNullBranch(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) bool {
	return conjunctWritesUnion(schemaStatement, func(_ unionKeyword, branches []schemaast.Subschema) bool {
		return slices.ContainsFunc(branches, func(branch schemaast.Subschema) bool {
			branchStatement := loweringContext.Statements().Subschema(branch)
			return inlineBranch(branchStatement) && leavesOnlyNull(loweringContext, branchStatement.Schema)
		})
	})
}

// settled is the answer of schemaStatement, which the walk settled before
// reading what reads it.
func (n *nullAnswerMemo) settled(schemaStatement *schemaast.NormalizedSchema) nullAnswerReadings {
	return n.of[schemaStatement]
}

// readNullCounted is readNull's answer on schemaStatement over answerOf,
// counted in store.
func readNullCounted(loweringContext schemactx.Context, store *nullAnswerMemo, schemaStatement *schemaast.NormalizedSchema, answerOf nullAnswerLookup) nullAnswerReadings {
	store.reads++
	read := readNull(loweringContext, schemaStatement, nullSkip{}, answerOf)
	if read.landsOnReference {
		store.aliasReads++
	}
	return read.answer()
}

// settleNullCycle records the answer of each of members, a strongly connected
// component, as two least fixpoints over answers that only grow: first which
// members forbid null, then how far each admits it, those forbidding it
// staying so. Re-reading only the readers of a changed member settles the
// component in time linear in its edges, the same wherever the walk entered it.
func settleNullCycle(loweringContext schemactx.Context, store *nullAnswerMemo, members []*schemaast.NormalizedSchema) {
	cycle := newNullCycle(loweringContext, members)
	limit := cycle.fixpointReadLimit()
	forbidden := cycle.fixpoint(loweringContext, store, limit, func(int) nullAnswerReadings { return nullAnswerReadingsAlike(nullUnconstrained) }, keepingForbidden)
	admitted := cycle.fixpoint(loweringContext, store, limit, func(i int) nullAnswerReadings { return keepingForbidden(forbidden[i]) },
		func(read nullAnswerReadings) nullAnswerReadings { return read })
	for i, schemaStatement := range members {
		store.of[schemaStatement] = admitted[i]
	}
}

// nullCycle is a component being settled: its members, their places, and the
// members reading each.
type nullCycle struct {
	members []*schemaast.NormalizedSchema
	place   map[*schemaast.NormalizedSchema]int
	readers [][]int
}

// newNullCycle indexes members and, for each, the members that read it.
func newNullCycle(loweringContext schemactx.Context, members []*schemaast.NormalizedSchema) nullCycle {
	cycle := nullCycle{members: members, place: make(map[*schemaast.NormalizedSchema]int, len(members)), readers: make([][]int, len(members))}
	for i, schemaStatement := range members {
		cycle.place[schemaStatement] = i
	}
	for i, schemaStatement := range members {
		for _, edge := range nullReadsOf(loweringContext, schemaStatement) {
			if at, in := cycle.place[edge]; in {
				readers := cycle.readers[at]
				if len(readers) == 0 || readers[len(readers)-1] != i {
					cycle.readers[at] = append(readers, i)
				}
			}
		}
	}
	return cycle
}

// nullAnswerReadingsHeight is how often one member's answer changes in a
// fixpoint at most: each of a reading's three answers only grows, through the
// four values an answer takes, three steps each.
const nullAnswerReadingsHeight = 9

// fixpointReadLimit is the most reads one fixpoint over c makes: each member
// once, and once per edge for each of at most nullAnswerReadingsHeight changes.
func (c nullCycle) fixpointReadLimit() int {
	edges := 0
	for _, readers := range c.readers {
		edges += len(readers)
	}
	return len(c.members) + nullAnswerReadingsHeight*edges
}

// keepingForbidden is read with each reading kept where it forbids null and
// saying nothing otherwise: the first fixpoint's answer.
func keepingForbidden(read nullAnswerReadings) nullAnswerReadings {
	return nullAnswerReadings{asDeclared: keepForbidden(read.asDeclared), underInference: keepForbidden(read.underInference), asLowered: keepForbidden(read.asLowered)}
}

// keepForbidden is answer where it forbids null, and says nothing otherwise.
func keepForbidden(answer nullabilityState) nullabilityState {
	if answer == nullForbidden {
		return nullForbidden
	}
	return nullUnconstrained
}

// fixpoint returns the members' least fixpoint of answer over readNull, each
// starting at start and re-read where one it reads changed. The second
// fixpoint starts the members the first found forbidding null there, so every
// answer only grows. It reads limit times at most (fixpointReadLimit), which
// no component reaches; one that would is recorded as overrun.
func (c nullCycle) fixpoint(loweringContext schemactx.Context, store *nullAnswerMemo, limit int, start func(int) nullAnswerReadings,
	answer func(nullAnswerReadings) nullAnswerReadings,
) []nullAnswerReadings {
	answers := make([]nullAnswerReadings, len(c.members))
	pending := make([]bool, len(c.members))
	work := make([]int, 0, len(c.members))
	for i := range c.members {
		answers[i], pending[i] = start(i), true
		work = append(work, i)
	}
	answerOf := func(schemaStatement *schemaast.NormalizedSchema) nullAnswerReadings {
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
		next := answer(readNullCounted(loweringContext, store, c.members[i], answerOf))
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
