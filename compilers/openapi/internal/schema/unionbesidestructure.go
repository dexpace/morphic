// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
)

// conjunctionUnion is one union a position's conjunction writes: the oneOf or
// anyOf keyword holder writes, holder being the position's schema or an
// inline entry of its flattened allOf, written rel below the position.
type conjunctionUnion struct {
	holder  *statement.Schema
	rel     jsontext.Pointer
	keyword unionKeyword
}

// branches returns the branches u's keyword lists.
func (u conjunctionUnion) branches() []statement.Subschema {
	return u.keyword.branchesOf(u.holder)
}

// conjunctionKey keys what readConjunction read of one schema.
type conjunctionKey struct {
	schema *statement.Schema
}

// conjunction is what one position's schema says beside its unions, read once
// per run (docs/compilers/openapi.md#union-beside-structure): the unions its
// conjuncts write that readConjunction lists, the position's own first; where
// lowersUnion says the choice chooses one (chooseLoweredUnion), lowered, the
// one the position lowers, and keptBeside, the others in order, which it passes
// over and keeps. Where it chooses none, each union is a conjunct of the schema
// writing it.
type conjunction struct {
	unions     []conjunctionUnion
	keptBeside []conjunctionUnion
	// written are the conjuncts the body writes itself (inlineConjuncts).
	written     []*statement.Schema
	lowered     conjunctionUnion
	lowersUnion bool
}

// loweredUnion returns the union c chooses, and false where it chooses none.
func (c conjunction) loweredUnion() (conjunctionUnion, bool) {
	return c.lowered, c.lowersUnion
}

// passed returns the unions c's choice passes over, in order: none where it
// chooses none.
func (c conjunction) passed() []conjunctionUnion {
	return c.keptBeside
}

// readConjunction is schema's conjunction, read once a run: the position's own
// unions, then each inline entry's of its flattened allOf, but for an entry
// writing an unevaluated keyword, whose union holds the instance to what that
// entry alone evaluates, an entry nested past the flattening depth, whose
// conjuncts are not read, and an entry written alike an earlier one writing a
// union, which is that one conjunct written twice (sameText). A $ref entry is a
// conjunct, and its target's unions its own.
func readConjunction(loweringContext lowering.Ctx, schema *statement.Schema) conjunction {
	return lowering.ReadOncePerRun(loweringContext, conjunctionKey{schema}, func() conjunction {
		conjunctionRead := conjunction{unions: unionsOf(schema, ""), written: inlineConjuncts(loweringContext, schema)}
		var holders []*statement.Statement
		for _, entry := range loweringContext.Statements().Read(schema).Entries {
			if entry.Ref != nil || entry.Capped || !stated(entry.Schema) || writesUnevaluated(entry.Schema) || !declaresUnion(entry.Schema) {
				continue
			}
			schemaStatement := loweringContext.Statements().Read(entry.Schema)
			if slices.ContainsFunc(holders, func(holder *statement.Statement) bool { return sameText(loweringContext, holder, schemaStatement) }) {
				continue
			}
			holders = append(holders, schemaStatement)
			conjunctionRead.unions = append(conjunctionRead.unions, unionsOf(entry.Schema, entry.Rel)...)
		}
		if at, lowersUnion := chooseLoweredUnion(loweringContext, schema, conjunctionRead.unions); lowersUnion {
			conjunctionRead.lowered, conjunctionRead.lowersUnion = conjunctionRead.unions[at], true
			conjunctionRead.keptBeside = slices.Delete(slices.Clone(conjunctionRead.unions), at, at+1)
		}
		return conjunctionRead
	})
}

// unionsOf returns the oneOf and the anyOf holder writes, in that order, at rel.
func unionsOf(holder *statement.Schema, rel jsontext.Pointer) []conjunctionUnion {
	if !stated(holder) {
		return nil
	}
	choice := holder.ChoiceKeywords()
	var out []conjunctionUnion
	if len(choice.OneOf) > 0 {
		out = append(out, conjunctionUnion{holder: holder, rel: rel, keyword: oneOfKeyword})
	}
	if len(choice.AnyOf) > 0 {
		out = append(out, conjunctionUnion{holder: holder, rel: rel, keyword: anyOfKeyword})
	}
	return out
}

// writesUnevaluated reports whether schema writes unevaluatedProperties or
// unevaluatedItems.
func writesUnevaluated(schema *statement.Schema) bool {
	return hasKey(schema, "unevaluatedProperties") || hasKey(schema, "unevaluatedItems")
}

// chooseLoweredUnion returns the index among unions, those the position
// schema's conjunction writes, of the one the position lowers: the one there
// is; of a oneOf and an anyOf, wherever each is written, the oneOf, unless only
// the anyOf's branches declare shape against the position's body, so the oneOf
// narrows what it declares and types nothing
// (docs/compilers/openapi.md#competing-keywords); and the one oneOf beside
// several anyOfs. It is the one choice: false for none, several oneOfs, or
// several anyOfs and no oneOf, which no rule ranks.
func chooseLoweredUnion(loweringContext lowering.Ctx, schema *statement.Schema, unions []conjunctionUnion) (int, bool) {
	var oneOf, anyOf, oneOfs int
	for i, union := range unions {
		if union.keyword == oneOfKeyword {
			oneOf, oneOfs = i, oneOfs+1
		} else {
			anyOf = i
		}
	}
	switch {
	case len(unions) == 1:
		return 0, true
	case oneOfs != 1:
		return 0, false
	case len(unions) > 2:
		return oneOf, true
	}
	if !setsDeclareShape(loweringContext, schema, unions[oneOf].branches()) && setsDeclareShape(loweringContext, schema, unions[anyOf].branches()) {
		return anyOf, true
	}
	return oneOf, true
}

// conjunctionUnionAt is the union union of the conjunction of schema, written
// at pointer, as a lowering reads it, with the discriminator beside it:
// the one written beside it, else the one beside the allOf, else the first an
// inline entry of the allOf writes.
func conjunctionUnionAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, union conjunctionUnion) loweredUnionSite {
	out := loweredUnionSite{holder: union.holder, pointer: pointer + union.rel, schema: schema, holderIsAllOfEntry: union.holder != schema}
	out.discriminator, out.discriminatorPointer = discriminatorBesideUnion(loweringContext, schema, pointer, union)
	return out
}

// discriminatorBesideUnion returns the discriminator beside union, a
// union of schema's conjunction written at pointer, and where it is written,
// nil where none is (conjunctionUnionAt).
func discriminatorBesideUnion(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, union conjunctionUnion) (*statement.Discriminator, jsontext.Pointer) {
	if disc := union.holder.Discriminator(); disc != nil {
		return disc, pointer + union.rel
	}
	if disc := schema.Discriminator(); disc != nil {
		return disc, pointer
	}
	var found *statement.Discriminator
	var at jsontext.Pointer
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil && stated(entry.Schema) && entry.Discriminator() != nil {
			disc := entry.Discriminator()
			if found != nil && !sameDiscriminator(loweringContext, found, disc) {
				// Entries disagreeing on it, none sits with the union: each
				// keeps its own, whatever order they are written in.
				return nil, ""
			}
			if found == nil {
				found, at = disc, pointer+entry.Rel
			}
		}
	}
	return found, at
}

// sameDiscriminator reports whether a and b, two discriminators, write the
// same JSON in one document, read against one base (sameMeaning.text), so either
// says what the other does.
func sameDiscriminator(loweringContext lowering.Ctx, a, b *statement.Discriminator) bool {
	if a == b {
		return true
	}
	text, _ := renderedWhole(a.Node)
	other, _ := renderedWhole(b.Node)
	return text != nil && bytes.Equal(text, other) && newSameMeaning(loweringContext, noneLowered()).text(a.At, b.At, text)
}

// loweredUnionWrittenBy reports whether holder, position's schema or an inline
// entry of its flattened allOf, writes the union position's conjunction
// chooses.
func loweredUnionWrittenBy(loweringContext lowering.Ctx, position, holder *statement.Schema) bool {
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	return ok && loweredUnion.holder == holder
}

// loweredUnionAt is the union the conjunction of schema, written at pointer,
// chooses, as conjunctionUnionAt reads it, and false where it chooses none.
func loweredUnionAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (loweredUnionSite, bool) {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok {
		return loweredUnionSite{}, false
	}
	return conjunctionUnionAt(loweringContext, schema, pointer, loweredUnion), true
}

// unionReadingKey keys what readLoweredUnion read of one schema.
type unionReadingKey struct {
	schema *statement.Schema
}

// unionReading is what a conjunction decides of the union it chooses, read once
// a run: how it is beside the rest (besideRest), by branch which are dead,
// sharing no value with the rest of the conjunction (branchOverlapOf), whether
// the rest holds an object, which keeps each dead branch apart rather than the
// whole union, whether a closure refused every dead branch, and the one kind a
// conjoined branch is read as. What a value-set unionBesideRest holds is apart,
// held by pointer, nil for any other.
type unionReading struct {
	dead       []bool
	kind       statement.JSONSchemaTypeName
	besideRest unionBesideRest
	// restKinds is what the rest of the conjunction admits beside the union.
	restKinds kindSet
	refused   bool
	// nullTwice marks a oneOf two branches of which share the rest's null
	// and no other value, so it refuses that null too.
	nullTwice bool
	// refusesNull marks a oneOf beside a rest naming a kind and admitting
	// null, more than one live branch of which leaves that null in, so null
	// matches each and the oneOf refuses it (oneOfLeavesNullTwice), where the
	// reference holds the union's null.
	refusesNull bool
	// widened marks a conjunction the nullable-inference policy reads as
	// admitting null while no branch lives (conjunctionRest.widened, or a
	// lifted null branch): the position is null alone, its dead branches
	// reported at the union. lifted is the index of the first null branch the
	// policy lifts, where lifts marks one, which liftedBranch reads.
	widened bool
	lifts   bool
	lifted  int
	// sharedMembers is what the rest's value set and the union share, the members
	// the body's node holds, and nil where the node holds the set whole.
	sharedMembers *unionSharedMembers
	// admittedMembers is what a union of value sets intersects a body stating none
	// in, for unionMembersFilteredByRest alone, and nil for every other value.
	admittedMembers *unionAdmittedMembers
	// judgedBesideSet marks a union whose members were judged against the
	// value set the rest states (readValueSetUnion, judgeSetMembers): the
	// node's members hold what its branches say of each (unionNotesBesideSet).
	judgedBesideSet bool
}

// unionSharedMembers is what a union beside a rest stating a value set shares
// with it (readValueSetUnion, judgeSetMembers, judgeReferencedUnions): members,
// those of the set the body's node holds, and refused, those a union of typed
// branches beside it or a $ref names refuses.
type unionSharedMembers struct {
	members admitted
	refused []refusedMember
}

// unionAdmittedMembers is what a union of value sets beside a body stating none
// intersects it in (readMembersFilteredByRest): members, those of its branches
// the body admits, refused, those it refuses, and pastBudget, how many its
// branches write where the enum budget admits fewer, none read, and zero
// otherwise. unheld marks a branch saying of its members what none of them
// holds (filteredMemberNotes).
type unionAdmittedMembers struct {
	members    []unionMember
	refused    []unionMember
	pastBudget int
	unheld     bool
}

// heldWhole reports whether r is a union of value sets whose members the body
// filters and the node holds whole: no branch dead, nor saying of its members
// what none holds, so it is kept nowhere (keepFilteredUnion).
func (r unionReading) heldWhole() bool {
	return r.besideRest == unionMembersFilteredByRest && r.admittedMembers.pastBudget == 0 && !r.admittedMembers.unheld && !slices.Contains(r.dead, true)
}

// liftedBranch returns the index of the null branch whose null the
// nullable-inference policy lifts for the whole position, where it reads the
// conjunction as admitting null (widened), and false where it lifts none.
func (r unionReading) liftedBranch() (int, bool) {
	return r.lifted, r.widened && r.lifts
}

// membersPastBudget is how many members a union of value sets beside a body
// stating none writes where the enum budget admits fewer
// (unionAdmittedMembers), and zero for any other union.
func (r unionReading) membersPastBudget() int {
	if r.admittedMembers == nil {
		return 0
	}
	return r.admittedMembers.pastBudget
}

// readLoweredUnion is schema's unionReading, read once a run: how the union
// its conjunction chooses sits, its shape judged last (judgeShape).
func readLoweredUnion(loweringContext lowering.Ctx, schema *statement.Schema) unionReading {
	return lowering.ReadOncePerRun(loweringContext, unionReadingKey{schema}, func() unionReading {
		return judgeShape(loweringContext, schema, readUnionBesideRest(loweringContext, schema))
	})
}

// readUnionBesideRest is how the union schema's conjunction chooses sits with
// the rest of it, as each value set of the conjunction judges it
// (judgeSetMembers, judgeReferencedUnions), before its shape is judged.
func readUnionBesideRest(loweringContext lowering.Ctx, schema *statement.Schema) unionReading {
	conjunctionRead := readConjunction(loweringContext, schema)
	loweredUnion, ok := conjunctionRead.loweredUnion()
	if !ok {
		return judgeReferencedUnions(loweringContext, schema, unionReading{})
	}
	rest := readConjunctionRest(loweringContext, schema)
	if reading, ok := readValueSetUnion(loweringContext, schema, conjunctionRead, loweredUnion, rest); ok {
		return judgeReferencedUnions(loweringContext, schema, reading)
	}
	if len(conjunctionRead.passed()) > 0 && rest.set.fixed && rest.set.size() == 0 {
		// A union passed over leaves the rest's value set no member, so no
		// branch shares a value with the rest, as of a union of value sets
		// (readValueSetUnion): the node holds none, every branch dead.
		dead := make([]bool, len(loweredUnion.branches()))
		for i := range dead {
			dead[i] = true
		}
		return unionReading{dead: dead, besideRest: unionKeptByRest, sharedMembers: &unionSharedMembers{members: rest.set}}
	}
	restAddsToBranches := restAddsToBranches(loweringContext, schema, conjunctionRead, loweredUnion)
	// A union nothing conjoins with is read against no rest: each branch is a
	// variant, a null one its null.
	alone := len(conjunctionRead.passed()) == 0 && !restAddsToBranches &&
		(rest.kinds&kindNull != 0 || !slices.ContainsFunc(loweredUnion.branches(), func(branch statement.Subschema) bool {
			return nullBranch(loweringContext, loweringContext.Statements().Subschema(branch))
		}))
	out, overlaps := readBranchOverlaps(loweringContext, schema, loweredUnion, rest, alone)
	out.besideRest, out.nullTwice = noLiveBranchBesideRest(overlaps, out, loweredUnion.keyword, alone, rest)
	switch {
	case out.besideRest != unionNoneLowered:
	case alone || !restAddsToBranches:
		out.besideRest = unionAlone
	default:
		out.besideRest, out.kind = besideRestAddingToBranches(loweringContext, schema, loweredUnion, rest, overlaps, out.dead)
	}
	out.widened = out.widened && out.besideRest.takesWidenedNull()
	// A union distributed over a body holds null on its variants, each as its
	// branch does, so it refuses none on the reference.
	out.refusesNull = loweredUnion.keyword.Exclusive() && !out.besideRest.holdsNullOnVariants() && !out.nullTwice &&
		rest.kinds&kindNull != 0 && rest.kinds&^kindNull != everyKindButNull && len(oneOfLeavesNullTwice(loweringContext, loweredUnion.branches(), out.dead)) > 1
	return judgeReferencedUnions(loweringContext, schema, judgeSetMembers(loweringContext, schema, conjunctionRead, loweredUnion, rest, out))
}

// readBranchOverlaps reads the overlap of each branch of loweredUnion, the
// union schema's conjunction chooses, against rest, alone marking a union
// nothing conjoins with (loweredUnionBranchOverlap): the reading of which are
// dead, which null branch the policy lifts and whether the policy widens the
// conjunction, and the overlaps together.
func readBranchOverlaps(loweringContext lowering.Ctx, schema *statement.Schema, loweredUnion conjunctionUnion, rest conjunctionRest, alone bool,
) (unionReading, branchOverlapTally) {
	out := unionReading{dead: make([]bool, len(loweredUnion.branches())), restKinds: rest.kinds}
	catchAll := catchAllSourceOf(schema, allOfEntries(loweringContext, schema, ""))
	var overlaps branchOverlapTally
	for i, branch := range loweredUnion.branches() {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		overlap, refused := loweredUnionBranchOverlap(loweringContext, schema, schemaStatement, rest, alone, catchAll)
		out.refused = out.refused || refused
		overlaps.note(loweringContext, schemaStatement, overlap, rest)
		out.dead[i] = overlap == branchDisjoint
		if overlap == branchNullForPolicy && !out.lifts {
			out.lifted, out.lifts = i, true
		}
	}
	out.widened = !overlaps.sharesKind && !alone && (rest.widened || overlaps.nullForPolicy)
	return out, overlaps
}

// judgeShape judges the shape of the union schema's conjunction chooses where
// its body would keep or compose it (docs/compilers/openapi.md#union-beside-structure),
// out being how it sits: one a body that is no object keeps is kept with its
// dead branches reported, as validation logic where no branch declares shape
// against the body, and else degraded; distribution refuses one whose branches
// declare no shape, whose $ref branch names nothing resolved, at the base of a
// hierarchy its discriminator routes, or at a subtype an ancestor's routes.
func judgeShape(loweringContext lowering.Ctx, schema *statement.Schema, out unionReading) unionReading {
	loweredUnion, _ := readConjunction(loweringContext, schema).loweredUnion()
	switch out.besideRest {
	case unionKeptByRest:
		switch {
		case slices.Contains(out.dead, true):
			out.besideRest = unionKeptWithDeadBranch
		case !setsDeclareShape(loweringContext, schema, loweredUnion.branches()):
			out.besideRest = unionKeptAsValidation
		}
	case unionDistributed, unionSplitByKind:
		unionSite := loweredUnionSite{holder: loweredUnion.holder, schema: schema}
		switch {
		case !setsDeclareShape(loweringContext, schema, loweredUnion.branches()):
			out.besideRest = unionValidationOnly
		case !branchesNameReferents(loweringContext, schema, loweredUnion.holder):
			out.besideRest = unionUnresolvedBranch
		case composedByBranch(loweringContext, schema, unionSite):
			out.besideRest = unionHierarchyBase
		case routedAtItsSite(loweringContext, schema):
			out.besideRest = unionRoutedSubtype
		}
	}
	return out
}

// routedAtItsSite reports whether a discriminator on an ancestor of schema
// routes to it as its subtype (routedSubtype), read where the bindings place
// schema, in its own document, whoever asks.
func routedAtItsSite(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	at, placed := siteOf(schema)
	in, found := lowering.InDocument(loweringContext, at.Doc)
	return placed && found && routedSubtype(in, schema, at.Pointer)
}

// oneOfLeavesNullTwice returns the indexes of the branches of a oneOf, those
// dead marks aside, that leave null in, each by its null answer under the
// policy's reading: where two or more do, null matches each, which the oneOf
// refuses.
func oneOfLeavesNullTwice(loweringContext lowering.Ctx, branches []statement.Subschema, dead []bool) []int {
	var out []int
	for i, branch := range branches {
		if !dead[i] && !nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Subschema(branch)).forbids(loweringContext) {
			out = append(out, i)
		}
	}
	return out
}

// noLiveBranchBesideRest returns how a union of keyword whose branches overlap
// the rest as overlaps say sits where no branch of it lives, out holding its
// dead branches and whether the policy widens the conjunction, alone whether
// nothing conjoins with it and rest what does, and unionNoneLowered where a
// branch lives. A union the policy widens to admit null, and one leaving null
// alone, is the null type, but for one of null branches alone, which lifts onto
// the body; a null two branches of a oneOf admit matches both, so the oneOf
// refuses it.
func noLiveBranchBesideRest(overlaps branchOverlapTally, out unionReading, keyword unionKeyword, alone bool, rest conjunctionRest) (unionBesideRest, bool) {
	switch {
	case overlaps.sharesKind:
		return unionNoneLowered, false
	case out.widened && overlaps.nullForPolicy && !slices.Contains(out.dead, true):
		// Every branch is a null the policy lifts, so none narrows the body:
		// the position is the body, its null the reference's.
		return unionLiftsNull, false
	case out.widened:
		// The policy reads the whole conjunction or null, so no live branch
		// leaves that null alone, a oneOf's too.
		return unionLeavesNullAlone, false
	case overlaps.sharesOnlyNull && (overlaps.sharingOnlyNull == 1 || !keyword.Exclusive() || alone):
		return unionLeavesNullAlone, false
	case overlaps.sharesOnlyNull:
		return unionLeavesNoBranch, true
	case rest.bodyKinds == kindNull:
		// A body admitting null alone is no object, so the body keeps the
		// union and its dead branches are reported at it.
		return unionKeptByRest, false
	default:
		// No branch lives, shares null or is lifted: each is dead.
		return unionLeavesNoBranch, false
	}
}

// loweredUnionBranchOverlap is the overlap of schemaStatement, a branch of the
// union schema's conjunction chooses, read against rest, and whether the
// catch-all source catchAll rejects it. Of a union lowered alone, a null branch
// shares its null, as does one admitting null alone beside a type naming null;
// another such branch, a union or a $ref of it the reference does not lift,
// stays a variant. A rest admitting no value is reported as its conjuncts
// sharing none, and kills no branch for its own sake.
func loweredUnionBranchOverlap(loweringContext lowering.Ctx, schema *statement.Schema, schemaStatement *statement.Statement, rest conjunctionRest, alone bool,
	catchAll catchAllSource,
) (branchOverlap, bool) {
	overlap := branchOverlapOf(loweringContext, schemaStatement, rest)
	switch {
	case alone && (nullBranch(loweringContext, schemaStatement) || overlap == branchSharesOnlyNull && typesNull(loweringContext, schema)):
		return branchSharesOnlyNull, false
	case alone || rest.bodyKinds == 0:
		return branchSharesKind, false
	case overlap != branchDisjoint && catchAllRejects(loweringContext, catchAll, schemaStatement):
		return branchDisjoint, true
	case overlap == branchNullForPolicy && !loweringContext.NullableInference.Honours():
		// Only the policy lifts a null the body keeps out; read as written,
		// the branch shares no value with it.
		return branchDisjoint, false
	default:
		return overlap, false
	}
}

// branchOverlapTally is what the branches of a chosen union are, together:
// whether one shares a kind, one shares only null with the rest, one is a null
// the policy lifts beside a body keeping it out, and among the live, whether
// one shares an object with the rest and not every kind, one every kind, and
// one another kind than an object.
type branchOverlapTally struct {
	sharesKind, sharesOnlyNull, nullForPolicy, object, every, other bool
	// sharingOnlyNull counts the branches sharing only null with the rest.
	sharingOnlyNull int
}

// note adds branch, a branch of overlap, to f, rest being what the conjunction
// admits outside the union.
func (f *branchOverlapTally) note(loweringContext lowering.Ctx, branch *statement.Statement, overlap branchOverlap, rest conjunctionRest) {
	switch overlap {
	case branchSharesOnlyNull:
		f.sharesOnlyNull = true
		f.sharingOnlyNull++
	case branchSharesKind:
		f.sharesKind = true
		kinds, inferred := lowersTo(loweringContext, branch)
		if kinds&^kindNull == everyKindButNull || inferred && kinds&rest.kinds&^kindNull == 0 {
			// A branch admitting every kind declares none, nor does one the
			// policy alone reads as a kind the rest admits none of: it takes
			// the body whole.
			f.every = true
			return
		}
		shared := kinds & rest.kinds &^ kindNull
		f.object = f.object || shared&kindObject != 0
		f.other = f.other || shared&^kindObject != 0
	case branchNullForPolicy:
		f.nullForPolicy = true
	case branchDisjoint:
	}
}

// besideRestAddingToBranches returns how the chosen union of schema's
// conjunction sits beside a body saying more, its branches overlapping as
// overlaps say: by kind where a live branch admits an object and another
// another kind, or the body is no Model; beside a Model where the body, or the
// live branches where it names no kind, admit objects alone, null aside, and no
// value set, and a live branch admits objects or every kind; conjoined with the
// body's one kind where it declares one, no object, and a live branch declares
// shape; else kept by the body.
func besideRestAddingToBranches(loweringContext lowering.Ctx, schema *statement.Schema, loweredUnion conjunctionUnion, rest conjunctionRest, overlaps branchOverlapTally,
	dead []bool,
) (unionBesideRest, statement.JSONSchemaTypeName) {
	var live []statement.Subschema
	for i, branch := range loweredUnion.branches() {
		if !dead[i] {
			live = append(live, branch)
		}
	}
	kinds, inferred := rest.ownKinds, rest.ownInferred
	var liveKinds kindSet
	for _, branch := range live {
		branchKinds, _ := lowersTo(loweringContext, loweringContext.Statements().Subschema(branch))
		liveKinds |= branchKinds
	}
	namesNone := inferred || kinds&^kindNull == everyKindButNull
	if kinds&^kindNull == everyKindButNull {
		// A body naming no kind lowers to what the live branches admit
		// (docs/compilers/openapi.md#shape-applicator).
		kinds = liveKinds
	}
	model := kinds&^kindNull == kindObject && !bodyWritesValueSet(loweringContext, schema)
	switch {
	case overlaps.object && (overlaps.other || !model):
		return unionSplitByKind, ""
	case namesNone && !overlaps.object && !overlaps.every && liveKinds&kindObject == 0 && kindCount(liveKinds) > 1 &&
		bodyKeywordsApplyTo(loweringContext, schema, liveKinds&primitiveKinds):
		// Beside branches of several kinds and no object, a body naming none
		// and writing a bound a scalar one of them takes goes to each by the
		// kinds its keywords apply to.
		return unionSplitByKind, ""
	case (overlaps.object || overlaps.every) && model:
		// A branch of another kind beside one admitting every kind lives
		// only where the policy made the body an object; its variant keeps it.
		return unionDistributed, ""
	}
	kind, one := bodyKind(loweringContext, schema)
	if one && setsDeclareShape(loweringContext, schema, live) {
		return unionConjoined, kind
	}
	return unionKeptByRest, ""
}

// bodyKeywordsApplyTo reports whether schema or an inline entry of its
// flattened allOf writes a keyword applying to one of kinds and not to every
// kind (typeformat.InstanceKindsKeywordAppliesTo).
func bodyKeywordsApplyTo(loweringContext lowering.Ctx, schema *statement.Schema, kinds kindSet) bool {
	return slices.ContainsFunc(readConjunction(loweringContext, schema).written, func(written *statement.Schema) bool {
		return slices.ContainsFunc(written.Keys, func(key statement.Key) bool {
			applies := typeformat.InstanceKindsKeywordAppliesTo(key.Name, nil)
			return applies&^kindNull != everyKindButNull && applies&kinds != 0
		})
	})
}

// bodyWritesValueSet reports whether schema or an inline entry of its
// flattened allOf writes an enum or a const.
func bodyWritesValueSet(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return slices.ContainsFunc(readConjunction(loweringContext, schema).written, func(written *statement.Schema) bool { return enumWritten(written) || written.Const() != nil })
}

// bodyKind returns the one kind, null aside, the body of schema's conjunction
// declares where it declares one a primitive is: the type of the scalar its one
// $ref names, where it is that $ref (oneRefRestOf), else the types schema and
// its inline entries write, together, and false where they write none, several,
// an object or an array, or a $ref entry writes the body beside them. A branch
// is conjoined with that kind (conjoinedVariant).
func bodyKind(loweringContext lowering.Ctx, schema *statement.Schema) (statement.JSONSchemaTypeName, bool) {
	if rest, isRef := oneRefRestOf(loweringContext, schema); isRef {
		return rest.root.jsonType, true
	}
	declared := declaredInstanceTypes(schema)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil:
			return "", false
		default:
			declared &= declaredInstanceTypes(entry.Schema)
		}
	}
	for _, kind := range []statement.JSONSchemaTypeName{statement.KindString, statement.KindNumber, statement.KindInteger, statement.KindBoolean} {
		if declared&^kindNull == kindsOfTypeName(kind) {
			return kind, true
		}
	}
	return "", false
}

// conjunctionRest is what the conjunction of a position admits outside the
// union it chooses, as a dead branch is read against it: its kinds, and
// whether the kind-inference policy read any of them, which then decide
// nothing.
type conjunctionRest struct {
	kinds kindSet
	// bodyKinds is what the rest admits outside every union.
	bodyKinds kindSet
	// bodyNull marks a rest whose keywords, outside every union, admit null:
	// one keeping null out alone lifts a null branch beside it, which no
	// passed union keeps out.
	bodyNull bool
	// passedNull marks unions passed over each admitting null, as no union
	// passed over does.
	passedNull bool
	// widened marks a conjunction the nullable-inference policy reads as
	// admitting null whatever its unions say (policyWidens).
	widened  bool
	inferred bool
	// set is what the rest admits outside every union, a value set where it
	// states one, which each union passed over narrows (readValueSetUnion).
	set admitted
	// ownKinds is what the conjunction's own keywords and entries declare,
	// every union it writes left out, and ownInferred whether the
	// kind-inference policy read them (restKinds).
	ownKinds    kindSet
	ownInferred bool
}

// conjunctionRestOf keys what readConjunctionRest read of one schema.
type conjunctionRestOf struct {
	schema *statement.Schema
}

// readConjunctionRest is the rest of schema's conjunction, read once a run as
// every reader of its union asks: what it admits (restOfConjunction) and what
// it declares (restKinds).
func readConjunctionRest(loweringContext lowering.Ctx, schema *statement.Schema) conjunctionRest {
	return lowering.ReadOncePerRun(loweringContext, conjunctionRestOf{schema}, func() conjunctionRest {
		rest := restOfConjunction(loweringContext, schema, readConjunction(loweringContext, schema))
		rest.ownKinds, rest.ownInferred = restKinds(loweringContext, schema)
		return rest
	})
}

// restOfConjunction is what the conjunction conjunctionRead of schema admits
// outside the union it chooses: schema's own keywords and each inline entry's,
// by what they write, each $ref entry by what its target admits, and each union
// conjunctionRead passes over by what its branches admit, the value set the
// rest states among it (docs/compilers/openapi.md#union-beside-structure). A
// read cut short admits every kind there.
func restOfConjunction(loweringContext lowering.Ctx, schema *statement.Schema, conjunctionRead conjunction) conjunctionRest {
	admissionReader := newAdmissionReader(loweringContext)
	read := admissionReader.written(schema, admissionReader.nullable)
	inferred := false
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch schemaStatement := loweringContext.Statements().Read(entry.Schema); {
		case entry.Capped:
			// An allOf nested past the flattening depth is read no further,
			// and a rest cut short decides nothing.
			return conjunctionRest{kinds: kindAny, bodyKinds: kindAny, bodyNull: true, passedNull: true, inferred: inferred}
		case !stated(entry.Schema):
		case entry.Ref != nil:
			_, targetInferred := lowersTo(loweringContext, schemaStatement)
			inferred = inferred || targetInferred
			read = read.and(admissionReader.of(schemaStatement))
		default:
			read = read.and(admissionReader.written(entry.Schema, admissionReader.nullable))
		}
	}
	// The body's null is its answer, which no read's cap cuts (bodyNull).
	bodyAdmitsNull := admitsBodyNull(loweringContext, schema, read.kinds&kindNull != 0)
	read.kinds &^= kindNull
	if bodyAdmitsNull {
		read.kinds |= kindNull
	}
	bodyKinds, set := read.kinds, read
	passedNull := true
	for _, passed := range conjunctionRead.passed() {
		union := admissionReader.union(passed.branches())
		passedNull = passedNull && union.kinds&kindNull != 0
		read = read.and(union)
		if set.fixed {
			set = set.and(union)
		}
	}
	if admissionReader.incomplete() {
		return cutRest(loweringContext, schema, bodyAdmitsNull, inferred)
	}
	kinds := read.kinds
	if bodyAdmitsNull && len(conjunctionRead.passed()) == 0 {
		kinds |= kindNull
	}
	return conjunctionRest{kinds: kinds, bodyKinds: bodyKinds, bodyNull: bodyAdmitsNull, passedNull: passedNull,
		widened: policyWidens(loweringContext, schema), inferred: inferred, set: set}
}

// admitsBodyNull reports whether schema's body, outside every union, admits
// null as its answer says (bodyNull), and, where that says nothing of null,
// as read says, what the body's keywords admit: an empty enum admits nothing,
// and a schema writing no type admits null.
func admitsBodyNull(loweringContext lowering.Ctx, schema *statement.Schema, read bool) bool {
	switch answer := bodyNull(loweringContext, schema).selected(loweringContext); {
	case answer == nullForbidden:
		return false
	case answer.admits():
		return true
	default:
		return read
	}
}

// cutRest is the rest of schema's conjunction where its read is cut short: the
// kinds its conjuncts declare, and null where the body admits it (bodyNull),
// which no cut reaches.
func cutRest(loweringContext lowering.Ctx, schema *statement.Schema, bodyAdmitsNull, inferred bool) conjunctionRest {
	kinds := declaredInstanceTypes(schema)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil:
			target, _ := lowersTo(loweringContext, loweringContext.Statements().Read(entry.Schema))
			kinds &= target
		default:
			kinds &= declaredInstanceTypes(entry.Schema)
		}
	}
	if bodyAdmitsNull {
		kinds |= kindNull
	}
	return conjunctionRest{kinds: kinds, bodyKinds: kinds, bodyNull: bodyAdmitsNull, passedNull: true,
		widened: policyWidens(loweringContext, schema), inferred: inferred}
}

// branchOverlap is how one branch of a lowered union overlaps the rest of its
// conjunction.
type branchOverlap uint8

const (
	// branchSharesKind marks a branch sharing a kind but null with the rest.
	branchSharesKind branchOverlap = iota
	// branchSharesOnlyNull marks one sharing only null with the rest, a null
	// branch among them, where the rest admits null.
	branchSharesOnlyNull
	// branchDisjoint marks one sharing no value with the rest, which no
	// instance satisfies together with it.
	branchDisjoint
	// branchNullForPolicy marks a null branch beside a body keeping null out, which
	// is no variant and lifts nothing
	// (docs/compilers/openapi.md#union-null-variant).
	branchNullForPolicy
)

// branchOverlapOf returns how branch, a branch of a conjunction's lowered
// union, overlaps rest, what the conjunction admits outside it: by the kinds
// branch lowers to (lowersTo), null among them. Kinds the kind-inference policy
// read, on either side, decide nothing, so such a branch lives; so does one
// whose read is past the admission's caps where the rest admits null, its own
// null unread. A null branch shares the rest's null, is dead where a passed
// union or a body that is no object keeps it out, and is lifted where an object
// body does.
func branchOverlapOf(loweringContext lowering.Ctx, branch *statement.Statement, rest conjunctionRest) branchOverlap {
	if nullBranch(loweringContext, branch) {
		switch {
		case rest.kinds&kindNull != 0:
			return branchSharesOnlyNull
		case rest.bodyNull || !rest.passedNull || rest.kinds&kindObject == 0:
			// A union passed over keeps the null out, or a body that is no
			// object shares no kind with it.
			return branchDisjoint
		default:
			return branchNullForPolicy
		}
	}
	kinds, inferred := lowersTo(loweringContext, branch)
	if inferred || rest.inferred || kinds&rest.kinds&^kindNull != 0 {
		return branchSharesKind
	}
	if rest.kinds&kindNull == 0 {
		return branchDisjoint
	}
	if !admissionOf(loweringContext, branch).within() || nullAnswerReadingsOf(loweringContext, branch).mayAdmit(loweringContext) {
		return branchSharesOnlyNull
	}
	return branchDisjoint
}

// routesUnion reports whether conjunct, schema or an inline entry of its allOf,
// writes the discriminator beside the union schema's conjunction
// chooses (discriminatorBesideUnion), which the union's lowering reads where it
// lowers the union (unionBesideRest.readsType).
func routesUnion(loweringContext lowering.Ctx, schema, conjunctSchema *statement.Schema) bool {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || conjunctSchema.Discriminator() == nil || !readLoweredUnion(loweringContext, schema).besideRest.readsType() || unionCollapses(loweringContext, schema, loweredUnion.holder) {
		return false
	}
	disc, _ := discriminatorBesideUnion(loweringContext, schema, "", loweredUnion)
	return disc != nil && sameDiscriminator(loweringContext, disc, conjunctSchema.Discriminator())
}

// unionCollapses reports whether the union holder writes, chosen by the
// conjunction of position, lowers as the nullable reference to its one
// non-null branch (nullUnionCollapse): it passes over no union another schema
// writes (passesOverAnother), no branch of it is dead (leavesDead), and it does
// not leave null alone against the rest of the conjunction (leavesNullAlone).
func unionCollapses(loweringContext lowering.Ctx, position, holder *statement.Schema) bool {
	_, _, collapses := nullUnionCollapse(loweringContext, holder, "")
	return collapses && !passesOverAnother(loweringContext, position, holder) && !leavesDead(loweringContext, position, holder) &&
		!leavesNullAlone(loweringContext, position, holder)
}

// splitTakes is the kinds the branches of the union schema's conjunction
// chooses split off by kind take the body's bounds of (splitsOff), none where
// the body is not split by kind.
func splitTakes(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || readLoweredUnion(loweringContext, schema).besideRest != unionSplitByKind {
		return 0
	}
	var out kindSet
	for _, branch := range loweredUnion.branches() {
		if schemaStatement := loweringContext.Statements().Subschema(branch); splitsOff(loweringContext, schemaStatement) {
			kinds, _ := lowersTo(loweringContext, schemaStatement)
			out |= kinds &^ kindNull
		}
	}
	return out
}

// catchAllRejects reports whether catchAll, the catch-all source the model of a
// position takes, rejects a member the branch requires, branch's own or a $ref
// target's: no instance satisfies the two, so branch is dead
// (docs/compilers/openapi.md#additional-properties).
func catchAllRejects(loweringContext lowering.Ctx, catchAll catchAllSource, branch *statement.Statement) bool {
	if catchAll.schema == nil {
		return false
	}
	members := newComposedMembers()
	members.add(loweringContext, branch, map[*statement.Schema]bool{})
	return len(catchAllScopeOf(loweringContext, catchAll, members).rejected) > 0
}

// typesNull reports whether schema or an inline entry of its allOf writes a
// type naming null, which the reference to the position reads as admitting it.
func typesNull(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return slices.ContainsFunc(readConjunction(loweringContext, schema).written, func(written *statement.Schema) bool { return slices.Contains(written.Types(), statement.KindNull) })
}

// restAddsToBranches reports whether the body of schema's conjunction
// conjunctionRead, outside every union, writes what a variant would carry that
// a branch of the union loweredUnion, or one passed over, does not say
// (keywordsBranchesRestate): a sibling keyword of schema or of an inline entry,
// or a $ref entry to a schema writing one or a union. A body every branch says
// all of is no body, where the chosen union's branches declare shape against
// it; one declaring none narrows it
// (docs/compilers/openapi.md#union-beside-structure).
func restAddsToBranches(loweringContext lowering.Ctx, schema *statement.Schema, conjunctionRead conjunction, loweredUnion conjunctionUnion) bool {
	if composedByBranch(loweringContext, schema, loweredUnionSite{holder: loweredUnion.holder, schema: schema}) {
		// A discriminator routing to branches composing the body keeps it,
		// their base, whatever they say.
		return writesSiblingKeyword(schema)
	}
	for ref := range allOfRefEntries(loweringContext, schema) {
		// A target is read as an inline conjunct is: by its shape keywords,
		// notes and bounds alone naming no body.
		target, _ := declaredOf(loweringContext, ref)
		if target == nil || !stated(target.Schema) || writesSiblingKeyword(target.Schema) || declaresUnion(target.Schema) {
			return true
		}
	}
	wrote := false
	for _, conjunctSchema := range conjunctionRead.written {
		siblings := slices.DeleteFunc(siblingKeywords(conjunctSchema), func(keyword string) bool { return keyword == "allOf" })
		if writesType(conjunctSchema) && !slices.Contains(siblings, "type") {
			// A type naming null alone is a body keeping every other kind out.
			siblings = append(siblings, "type")
		}
		if len(siblings) == 0 {
			continue
		}
		wrote = true
		for _, union := range conjunctionRead.unions {
			restated := keywordsBranchesRestate(loweringContext, union.holder, conjunctSchema)
			if slices.ContainsFunc(siblings, func(keyword string) bool { return !slices.Contains(restated, keyword) }) {
				return true
			}
		}
	}
	return wrote && !setsDeclareShape(loweringContext, schema, loweredUnion.branches())
}
