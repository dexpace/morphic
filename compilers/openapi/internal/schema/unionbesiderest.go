// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

// unionBesideRest is how the union a conjunction lowers relates to the rest
// of it, and so how its position lowers it, in the order
// docs/compilers/openapi.md#union-beside-structure decides: dead branches
// read, then null alone, then no live branch, then whether the body says
// anything the union does not and what kind of body says it, then the shape
// judgment of a union the body would keep or compose (judgeShape). The union
// reading decides it once (readLoweredUnion).
type unionBesideRest uint8

const (
	// unionNoneLowered marks a conjunction electing no union.
	unionNoneLowered unionBesideRest = iota
	// unionAlone marks a union that is the position: the body writes
	// nothing a variant would carry that every branch does not say.
	unionAlone
	// unionLeavesNullAlone marks a union no branch of which shares a value
	// with the rest of the conjunction but null, which every conjunct admits:
	// the position admits null alone, the closed empty Enum behind a nullable
	// reference (docs/compilers/openapi.md#union-null-only).
	unionLeavesNullAlone
	// unionLeavesNoBranch marks a union every branch of which is dead: no
	// choice among shapes, so the position lowers as the rest of it, keeping
	// it.
	unionLeavesNoBranch
	// unionConjoined marks a union beside a body of one kind that is no
	// object, a live branch declaring shape against it: the Union of the live
	// branches, each conjoined with that kind.
	unionConjoined
	// unionSaysNothing marks a union of value sets every member of the rest's
	// value set satisfies: the position is the rest, the union neither kept
	// nor reported (readValueSetUnion).
	unionSaysNothing
	// unionMembersFilteredByRest marks a union of value sets beside a body stating
	// no value set: the position is the Enum of its members the body admits
	// (readMembersFilteredByRest).
	unionMembersFilteredByRest
	// unionLiftsNull marks a union of null branches alone beside an object
	// body keeping null out, which the nullable-inference policy lifts: the
	// position is the body behind a reference admitting null, the union said.
	unionLiftsNull
	// unionKeptByRest marks a union beside a body that is no object, a live
	// branch declaring shape against it and none dead, or one no other
	// value takes: the body's node keeps it, degraded, as the body is no
	// model to distribute into. The value-set judgments read it before the
	// shape judgment tells the kept unions apart.
	unionKeptByRest
	// unionKeptWithDeadBranch marks a union kept by a body that is no object some
	// branch of which is dead: kept degraded, its dead branches reported.
	unionKeptWithDeadBranch
	// unionKeptAsValidation marks a union kept by a body that is no object no
	// live branch of which declares shape against it: kept as validation
	// logic.
	unionKeptAsValidation
	// unionDistributed marks a union beside a body that is a Model, distributed
	// across the variants: one Model per branch carrying the body conjoined
	// with that branch, the ∧-of-∨ the source wrote.
	unionDistributed
	// unionSplitByKind marks a union of an object and another kind beside a
	// body that is no Model: each branch takes the body's keywords of its
	// kinds (composedVariant).
	unionSplitByKind
	// unionValidationOnly marks a union a body it would compose is beside,
	// whose branches only narrow what that body accepts: kept verbatim under
	// ReasonValidationOnly.
	unionValidationOnly
	// unionUnresolvedBranch marks a union a body would compose with a $ref
	// branch naming nothing this compilation can resolve: a target in a
	// document it did not read, an undeclared component, a pointer addressing
	// no schema.
	unionUnresolvedBranch
	// unionHierarchyBase marks a union beside a discriminator routing to
	// branches that compose the body through allOf, its subtypes, which a
	// union of composed variants would no longer have for a base
	// (composedByBranch).
	unionHierarchyBase
	// unionRoutedSubtype marks a body a discriminator on an ancestor routes to
	// (routedSubtype). The route names the type the body lowers to, which as a
	// union would be no subtype of that ancestor, so it stays a Model
	// composing the union as a mixin (lowerSubtypeUnion).
	unionRoutedSubtype
)

// loweredAlone reports whether a union so beside its rest is the position, its
// union lowered as written alone: alone, leaving null alone, or the
// Union of its live branches conjoined with the body's kind.
func (s unionBesideRest) loweredAlone() bool {
	switch s {
	case unionAlone, unionLeavesNullAlone, unionConjoined:
		return true
	default:
		return false
	}
}

// besideComposedRest reports whether a union so beside its rest is beside a
// body it would be distributed across, a Model or one split by kind, whether
// or not the shape judgment lets it.
func (s unionBesideRest) besideComposedRest() bool {
	switch s {
	case unionDistributed, unionSplitByKind, unionValidationOnly, unionUnresolvedBranch, unionHierarchyBase, unionRoutedSubtype:
		return true
	default:
		return false
	}
}

// keptByRest reports whether a union so beside its rest is kept by the node of
// a body that is no object.
func (s unionBesideRest) keptByRest() bool {
	switch s {
	case unionKeptByRest, unionKeptWithDeadBranch, unionKeptAsValidation:
		return true
	default:
		return false
	}
}

// takesWidenedNull reports whether a union so beside its rest takes the null
// the nullable-inference policy reads its conjunction as admitting: one leaving
// null alone, and one lifting its null branches onto the body.
func (s unionBesideRest) takesWidenedNull() bool {
	return s == unionLeavesNullAlone || s == unionLiftsNull
}

// addsNothing reports whether a union so beside its rest says nothing the node
// its position lowers to does not: the members of the rest's value set all
// satisfy it, or its null branches lift onto the reference to the body.
func (s unionBesideRest) addsNothing() bool {
	return s == unionSaysNothing || s == unionLiftsNull
}

// holdsNullOnVariants reports whether a union so beside its rest holds null on
// its variants rather than the reference: one beside a body it is distributed
// across, and one leaving null alone, which is it.
func (s unionBesideRest) holdsNullOnVariants() bool {
	return s.besideComposedRest() || s == unionLeavesNullAlone
}

// readsType reports whether a union so beside its rest is lowered with the
// body's kinds, as the position itself, its live branches conjoined with them,
// distributed across them or the null they leave alone: then a `type` the body
// writes is read wherever it is written, as beside the union
// (docs/compilers/openapi.md#union-beside-structure).
func (s unionBesideRest) readsType() bool {
	return s.loweredAlone() || s.besideComposedRest()
}
