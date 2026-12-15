// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import "github.com/dexpace/morphic/compilers/openapi/internal/statement"

// unionBesideRest is how the union a conjunction lowers relates to the rest
// of it, and so how its position lowers it, in the order
// docs/compilers/openapi.md#union-beside-structure decides: dead branches
// read, then null alone, then no live branch, then whether the rest says
// anything the union does not and what kind of rest says it, then the shape
// judgment of a union the rest would keep or compose (judgeShape). Each
// concrete variant carries only the data its outcome defines (GitHub #2426);
// moving these conjunction readings into a package of their own is tracked in
// GitHub #2423. The union reading decides it once (readLoweredUnion).
type unionBesideRest interface {
	unionBesideRest()
}

// unionNoneLowered marks a conjunction choosing no union.
type unionNoneLowered struct{}

// unionAlone marks a union that is the position: the rest writes nothing a
// variant would carry that every branch does not say.
type unionAlone struct{}

// unionLeavesNullAlone marks a union no branch of which shares a value with
// the rest of the conjunction other than null, which every conjunct admits:
// the position admits null alone, the closed empty Enum behind a nullable
// reference (docs/compilers/openapi.md#union-null-only). widened marks a
// conjunction the nullable-inference policy reads as admitting null while no
// branch lives; lifted names the first null branch the policy lifts, nil when
// none is lifted.
type unionLeavesNullAlone struct {
	lifted  *int
	widened bool
}

// unionLiftsNull marks a union of null branches alone beside an object rest
// keeping null out, which the nullable-inference policy lifts: the position is
// the rest behind a reference admitting null, with lifted naming the first
// null branch the policy lifts.
type unionLiftsNull struct {
	lifted int
}

// unionLeavesNoBranch marks a union every branch of which is dead: no choice
// among shapes, so the position lowers as the rest of it, keeping the union.
// nullTwice marks a oneOf two branches of which share the rest's null and no
// other value, so the oneOf refuses that null too.
type unionLeavesNoBranch struct {
	nullTwice bool
}

// unionConjoined marks a union beside a rest of one kind that is no object, a
// live branch declaring shape against it: the Union of the live branches, each
// conjoined with kind.
type unionConjoined struct {
	kind statement.JSONSchemaTypeName
}

// unionMembersFilteredByRest marks a union of value sets beside a rest stating
// no value set: the position is the Enum of admittedMembers the rest admits
// (readMembersFilteredByRest).
type unionMembersFilteredByRest struct {
	admittedMembers *unionAdmittedMembers
}

// unionSaysNothing marks a union beside the rest's value set that says nothing
// the position's node does not hold: every member of the set satisfies it, or
// the node holds the members it shares with the set, each holding what its
// branch says of it (setHoldsUnion). The union is neither kept nor reported.
type unionSaysNothing struct {
	judgedBesideSet bool
}

// unionKeptShape distinguishes how a non-object rest keeps a union verbatim.
type unionKeptShape uint8

const (
	// keptRestDegraded keeps a union beside a non-object rest degraded, as the
	// rest is no model to distribute into.
	keptRestDegraded unionKeptShape = iota + 1
	// keptRestWithDeadBranch keeps a union beside a non-object rest degraded
	// with its dead branches reported.
	keptRestWithDeadBranch
	// keptRestAsValidation keeps a union beside a non-object rest whose live
	// branches declare no shape against it as validation logic.
	keptRestAsValidation
)

// unionKeptByRest marks a union kept by the node of a rest that is no object.
// judgedBesideSet marks a union whose members were judged against the value
// set the rest states (readValueSetUnion, judgeSetMembers).
type unionKeptByRest struct {
	shape           unionKeptShape
	judgedBesideSet bool
}

// unionComposedShape distinguishes how a union beside a composable rest lowers
// or is refused after judgeShape.
type unionComposedShape uint8

const (
	// composedDistributed distributes a union across a Model rest: one Model
	// per branch carrying the rest conjoined with that branch.
	composedDistributed unionComposedShape = iota + 1
	// composedSplitByKind splits a union of an object and another kind beside a
	// rest that is no Model: each branch takes the rest's keywords of its kinds.
	composedSplitByKind
	// composedValidationOnly keeps a union beside a composable rest whose
	// branches only narrow what the rest accepts under ReasonValidationOnly.
	composedValidationOnly
	// composedUnresolvedBranch keeps a union beside a composable rest with a
	// $ref branch naming nothing this compilation resolves.
	composedUnresolvedBranch
	// composedHierarchyBase keeps a union beside a discriminator routing to
	// branches composing the rest through allOf, its subtypes.
	composedHierarchyBase
	// composedRoutedSubtype keeps a rest routed by an ancestor's discriminator
	// as a Model composing the union as a mixin (lowerSubtypeUnion).
	composedRoutedSubtype
)

// unionComposedWithRest marks a union beside a rest it would distribute across,
// a Model or one split by kind, whether or not judgeShape permits distribution.
type unionComposedWithRest struct {
	shape unionComposedShape
}

func (unionNoneLowered) unionBesideRest()           {}
func (unionAlone) unionBesideRest()                 {}
func (unionLeavesNullAlone) unionBesideRest()       {}
func (unionLiftsNull) unionBesideRest()             {}
func (unionLeavesNoBranch) unionBesideRest()        {}
func (unionConjoined) unionBesideRest()             {}
func (unionMembersFilteredByRest) unionBesideRest() {}
func (unionSaysNothing) unionBesideRest()           {}
func (unionKeptByRest) unionBesideRest()            {}
func (unionComposedWithRest) unionBesideRest()      {}

// unionLoweredAloneOutcome reports whether besideRest is the position, its
// union lowered as written alone.
func unionLoweredAloneOutcome(besideRest unionBesideRest) bool {
	switch besideRest.(type) {
	case unionAlone, unionLeavesNullAlone, unionConjoined:
		return true
	case unionNoneLowered, unionLiftsNull, unionLeavesNoBranch, unionMembersFilteredByRest,
		unionSaysNothing, unionKeptByRest, unionComposedWithRest:
	default:
	}
	return false
}

// unionBesideComposedRest reports whether besideRest is beside a rest it would
// be distributed across, a Model or one split by kind, whether or not the
// shape judgment lets it.
func unionBesideComposedRest(besideRest unionBesideRest) bool {
	switch besideRest.(type) {
	case unionComposedWithRest:
		return true
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLiftsNull, unionLeavesNoBranch,
		unionConjoined, unionMembersFilteredByRest, unionSaysNothing, unionKeptByRest:
	default:
	}
	return false
}

// unionKeptByNonObjectRest reports whether besideRest is kept by the node of a
// rest that is no object.
func unionKeptByNonObjectRest(besideRest unionBesideRest) bool {
	switch besideRest.(type) {
	case unionKeptByRest:
		return true
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLiftsNull, unionLeavesNoBranch,
		unionConjoined, unionMembersFilteredByRest, unionSaysNothing, unionComposedWithRest:
	default:
	}
	return false
}

// unionAddsNothing reports whether besideRest says nothing the node its
// position lowers to does not.
func unionAddsNothing(besideRest unionBesideRest) bool {
	switch besideRest.(type) {
	case unionSaysNothing, unionLiftsNull:
		return true
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLeavesNoBranch,
		unionConjoined, unionMembersFilteredByRest, unionKeptByRest, unionComposedWithRest:
	default:
	}
	return false
}

// unionHoldsNullOnVariants reports whether besideRest holds null on its
// variants rather than the reference: one beside a rest it is distributed
// across, and one leaving null alone, which is it.
func unionHoldsNullOnVariants(besideRest unionBesideRest) bool {
	switch besideRest.(type) {
	case unionComposedWithRest, unionLeavesNullAlone:
		return true
	case unionNoneLowered, unionAlone, unionLiftsNull, unionLeavesNoBranch,
		unionConjoined, unionMembersFilteredByRest, unionSaysNothing, unionKeptByRest:
	default:
	}
	return false
}

// unionReadsType reports whether besideRest is lowered with the rest's kinds,
// so a `type` the rest writes is read wherever it is written, as beside the
// union (docs/compilers/openapi.md#union-beside-structure).
func unionReadsType(besideRest unionBesideRest) bool {
	return unionLoweredAloneOutcome(besideRest) || unionBesideComposedRest(besideRest)
}

// unionIsComposed reports whether besideRest is a composed-rest outcome with
// the given shape.
func unionIsComposed(besideRest unionBesideRest, shape unionComposedShape) bool {
	composed, ok := besideRest.(unionComposedWithRest)
	return ok && composed.shape == shape
}

// unionWidened reports whether besideRest takes the null the nullable-inference
// policy reads its conjunction as admitting while no branch lives.
func unionWidened(besideRest unionBesideRest) bool {
	switch outcome := besideRest.(type) {
	case unionLiftsNull:
		return true
	case unionLeavesNullAlone:
		return outcome.widened
	case unionNoneLowered, unionAlone, unionLeavesNoBranch, unionConjoined,
		unionMembersFilteredByRest, unionSaysNothing, unionKeptByRest, unionComposedWithRest:
	default:
	}
	return false
}

// unionLiftedBranch returns the index of the null branch whose null the
// nullable-inference policy lifts for the whole position, and false where it
// lifts none.
func unionLiftedBranch(besideRest unionBesideRest) (int, bool) {
	switch outcome := besideRest.(type) {
	case unionLiftsNull:
		return outcome.lifted, true
	case unionLeavesNullAlone:
		if outcome.widened && outcome.lifted != nil {
			return *outcome.lifted, true
		}
	case unionNoneLowered, unionAlone, unionLeavesNoBranch, unionConjoined,
		unionMembersFilteredByRest, unionSaysNothing, unionKeptByRest, unionComposedWithRest:
	default:
	}
	return 0, false
}

// unionNullTwice reports whether besideRest is a oneOf two branches of which
// share the rest's null and no other value, so the oneOf refuses that null.
func unionNullTwice(besideRest unionBesideRest) bool {
	noBranch, ok := besideRest.(unionLeavesNoBranch)
	return ok && noBranch.nullTwice
}

// unionConjoinedKind returns the rest's single non-object kind conjoined with
// live branches when besideRest is unionConjoined, or empty otherwise.
func unionConjoinedKind(besideRest unionBesideRest) statement.JSONSchemaTypeName {
	conjoined, ok := besideRest.(unionConjoined)
	if !ok {
		return ""
	}
	return conjoined.kind
}

// unionJudgedBesideSet reports whether besideRest's union members were judged
// against the value set the rest states.
func unionJudgedBesideSet(besideRest unionBesideRest) bool {
	switch outcome := besideRest.(type) {
	case unionSaysNothing:
		return outcome.judgedBesideSet
	case unionKeptByRest:
		return outcome.judgedBesideSet
	case unionNoneLowered, unionAlone, unionLeavesNullAlone, unionLiftsNull, unionLeavesNoBranch,
		unionConjoined, unionMembersFilteredByRest, unionComposedWithRest:
	default:
	}
	return false
}
