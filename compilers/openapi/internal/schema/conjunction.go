// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// conjunctionUnion is one union a position's conjunction writes: the oneOf or
// anyOf keyword holder writes, holder being the position's schema or an
// inline entry of its flattened allOf, written rel below the position.
type conjunctionUnion struct {
	holder  *statement.Schema
	rel     jsontext.Pointer
	keyword string
}

// branches returns the branches u's keyword lists.
func (u conjunctionUnion) branches() []statement.Subschema {
	choice := u.holder.ChoiceKeywords()
	if u.keyword == "oneOf" {
		return choice.OneOf
	}
	return choice.AnyOf
}

// conjunctionOf keys what readConjunction read of one schema.
type conjunctionOf struct {
	schema *statement.Schema
}

// conjunction is what one position's schema says beside its unions, read once
// per run (docs/compilers/openapi.md#union-beside-structure): every union its
// conjuncts write, in the order the statement lists them, the position's own
// first, and the one the pair election elects among them, -1 where none is:
// where none is written, or more than a oneOf and an anyOf, which no rule
// ranks.
type conjunction struct {
	unions  []conjunctionUnion
	elected int
}

// electedUnion returns the union c elects, and false where it elects none.
func (c conjunction) electedUnion() (conjunctionUnion, bool) {
	if c.elected < 0 {
		return conjunctionUnion{}, false
	}
	return c.unions[c.elected], true
}

// passed returns the unions c's election passes over, in order: none where it
// elects none.
func (c conjunction) passed() []conjunctionUnion {
	if c.elected < 0 {
		return nil
	}
	return slices.Delete(slices.Clone(c.unions), c.elected, c.elected+1)
}

// readConjunction is schema's conjunction, read once a run as every reader
// of the position asks: the position's own unions, then each inline entry's
// of its flattened allOf, but for an entry writing an unevaluated keyword,
// whose union holds the instance to what that entry alone evaluates, an entry
// nested past the flattening depth, whose conjuncts are not read, and an entry
// written alike an earlier one writing a union, which is that one conjunct
// written twice (sameText). A $ref entry is a conjunct, and its target's
// unions its own.
func readConjunction(loweringContext lowering.Ctx, schema *statement.Schema) conjunction {
	return lowering.ReadOncePerRun(loweringContext, conjunctionOf{schema}, func() conjunction {
		c := conjunction{unions: unionsOf(schema, ""), elected: -1}
		var holders []*statement.Statement
		for _, entry := range loweringContext.Statements().Read(schema).Entries {
			if entry.Ref != nil || entry.Capped || !stated(entry.Schema) || writesUnevaluated(entry.Schema) || !declaresUnion(entry.Schema) {
				continue
			}
			st := loweringContext.Statements().Read(entry.Schema)
			if slices.ContainsFunc(holders, func(holder *statement.Statement) bool { return sameText(loweringContext, holder, st) }) {
				continue
			}
			holders = append(holders, st)
			c.unions = append(c.unions, unionsOf(entry.Schema, entry.Rel)...)
		}
		c.elected = electUnion(loweringContext, schema, c.unions)
		return c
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
		out = append(out, conjunctionUnion{holder: holder, rel: rel, keyword: "oneOf"})
	}
	if len(choice.AnyOf) > 0 {
		out = append(out, conjunctionUnion{holder: holder, rel: rel, keyword: "anyOf"})
	}
	return out
}

// writesUnevaluated reports whether schema writes unevaluatedProperties or
// unevaluatedItems.
func writesUnevaluated(schema *statement.Schema) bool {
	return hasKey(schema, "unevaluatedProperties") || hasKey(schema, "unevaluatedItems")
}

// electUnion returns the index of the union of unions the position schema
// writes is: the one there is; of a oneOf and an anyOf, wherever each is
// written, the oneOf, unless only the anyOf's branches declare shape against
// the position's body, so the oneOf narrows what it declares and types
// nothing (docs/compilers/openapi.md#competing-keywords); the one oneOf beside
// several anyOfs; and -1 for none, or for several of one keyword alone.
func electUnion(loweringContext lowering.Ctx, schema *statement.Schema, unions []conjunctionUnion) int {
	oneOf, anyOf, oneOfs := -1, -1, 0
	for i, u := range unions {
		if u.keyword == "oneOf" {
			oneOf, oneOfs = i, oneOfs+1
		} else {
			anyOf = i
		}
	}
	switch {
	case len(unions) == 1:
		return 0
	case oneOfs != 1:
		return -1
	case len(unions) > 2:
		return oneOf
	}
	if !setsDeclareShape(loweringContext, schema, unions[oneOf].branches()) && setsDeclareShape(loweringContext, schema, unions[anyOf].branches()) {
		return anyOf
	}
	return oneOf
}

// conjunctionUnionAt is the union u of the conjunction of schema, written at
// pointer, as a lowering reads it, with the discriminator standing with it:
// the one written beside it, else the one beside the allOf, else the first an
// inline entry of the allOf writes.
func conjunctionUnionAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, u conjunctionUnion) unionAt {
	out := unionAt{holder: u.holder, at: pointer + u.rel, schema: schema, entry: u.holder != schema}
	out.disc, out.discAt = standingDiscriminator(loweringContext, schema, pointer, u)
	return out
}

// standingDiscriminator returns the discriminator standing with u, a union of
// schema's conjunction written at pointer, and where it is written, nil where
// none is (conjunctionUnionAt).
func standingDiscriminator(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, u conjunctionUnion) (*statement.Discriminator, jsontext.Pointer) {
	if disc := u.holder.Discriminator(); disc != nil {
		return disc, pointer + u.rel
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
				// Entries disagreeing on it, none stands with the union: each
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
// same JSON in one document, read against one base (readAlikeAt), so either
// says what the other does.
func sameDiscriminator(loweringContext lowering.Ctx, a, b *statement.Discriminator) bool {
	if a == b {
		return true
	}
	text, _ := renderedWhole(a.Node)
	other, _ := renderedWhole(b.Node)
	return text != nil && bytes.Equal(text, other) && readAlikeAt(loweringContext, a.At, b.At, text)
}

// electedUnionAt is the union the conjunction of schema, written at pointer,
// elects, as conjunctionUnionAt reads it, and false where it elects none.
func electedUnionAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (unionAt, bool) {
	elected, ok := readConjunction(loweringContext, schema).electedUnion()
	if !ok {
		return unionAt{}, false
	}
	return conjunctionUnionAt(loweringContext, schema, pointer, elected), true
}

// unionStanding is how the union a conjunction elects stands with the rest of
// it, in the order docs/compilers/openapi.md#union-beside-structure decides:
// dead branches read, then null alone, then no live branch, then whether the
// body says anything the union does not, and what kind of body says it.
type unionStanding uint8

const (
	// unionNoneElected marks a conjunction electing no union.
	unionNoneElected unionStanding = iota
	// unionStandsAlone marks a union that is the position: the body writes
	// nothing a variant would carry that every branch does not say.
	unionStandsAlone
	// unionLeavesNullAlone marks a union no branch of which shares a value
	// with the rest of the conjunction but null, which every conjunct admits:
	// the position admits null alone (docs/compilers/openapi.md#union-null-only).
	unionLeavesNullAlone
	// unionLeavesNoBranch marks a union every branch of which is dead: no
	// choice among shapes, so the position lowers as the rest of it.
	unionLeavesNoBranch
	// unionBesideAModel marks a union beside a body that is a Model, which
	// classifyUnionSiblings lowers.
	unionBesideAModel
	// unionByKind marks a union of an object and another kind beside a body
	// that is no Model: each branch takes the body's keywords of its kinds.
	unionByKind
	// unionConjoined marks a union beside a body of one kind that is no
	// object, a live branch declaring shape against it: the Union of the live
	// branches, each conjoined with that kind.
	unionConjoined
	// unionKeptByBody marks a union beside a body that is no object, no live
	// branch declaring shape against it, or one no other standing takes: the
	// body's node keeps it.
	unionKeptByBody
	// unionSaysNothing marks a union of value sets every member of the rest's
	// value set satisfies: the position is the rest, the union neither kept
	// nor reported (readValueSetUnion).
	unionSaysNothing
	// unionLiftsNull marks a union of null branches alone beside an object
	// body keeping null out, which the nullable-inference policy lifts: the
	// position is the body behind a reference admitting null, the union said.
	unionLiftsNull
)

// unionReadingOf keys what readElectedUnion read of one schema.
type unionReadingOf struct {
	schema *statement.Schema
}

// unionReading is what a conjunction decides of the union it elects, read once
// a run: how it stands, by branch which are dead, sharing no value with the
// rest of the conjunction (branchFate), whether the rest holds an object,
// which keeps each dead branch apart rather than the whole union, whether a
// closure refused every dead branch, and the one kind a conjoined branch is
// read as.
type unionReading struct {
	dead     []bool
	kind     statement.JSONSchemaTypeName
	standing unionStanding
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
	// admitting null while no branch lives (policyWidens): the position is
	// null alone, its dead branches reported at the union. lifted is the
	// index of the null branch whose null the policy lifts, -1 for none.
	widened bool
	lifted  int
	// setMeet is what the rest's value set and a union of value sets share,
	// where meets marks it the members the body's node holds
	// (readValueSetUnion).
	setMeet admitted
	meets   bool
}

// readElectedUnion is schema's unionReading, read once a run.
func readElectedUnion(loweringContext lowering.Ctx, schema *statement.Schema) unionReading {
	return lowering.ReadOncePerRun(loweringContext, unionReadingOf{schema}, func() unionReading {
		c := readConjunction(loweringContext, schema)
		elected, ok := c.electedUnion()
		if !ok {
			return unionReading{}
		}
		rest := restOfConjunction(loweringContext, schema, c)
		if reading, ok := readValueSetUnion(loweringContext, c, elected, rest); ok {
			return reading
		}
		out := unionReading{dead: make([]bool, len(elected.branches())), restKinds: rest.kinds}
		// A union nothing conjoins with is read against no rest: each branch
		// is a variant, a null one its null.
		alone := len(c.passed()) == 0 && !bodySaysMore(loweringContext, schema, c, elected) &&
			(rest.kinds&kindNull != 0 || !slices.ContainsFunc(elected.branches(), func(b statement.Subschema) bool {
				return nullBranch(loweringContext, loweringContext.Statements().Subschema(b))
			}))
		closer := closerOf(schema, allOfEntries(loweringContext, schema, ""))
		var fates branchFates
		out.lifted = -1
		for i, b := range elected.branches() {
			st := loweringContext.Statements().Subschema(b)
			fate, refused := electedBranchFate(loweringContext, schema, st, rest, alone, closer)
			out.refused = out.refused || refused
			fates.note(loweringContext, st, fate, rest)
			out.dead[i] = fate == branchIsDead
			if fate == branchLifted && out.lifted < 0 {
				out.lifted = i
			}
		}
		out.widened = !fates.live && !alone && policyWidens(loweringContext, schema, fates)
		out.standing, out.nullTwice = deadStanding(fates, out, elected.keyword, alone, rest)
		switch {
		case out.standing != unionNoneElected:
		case alone || !bodySaysMore(loweringContext, schema, c, elected):
			out.standing = unionStandsAlone
		default:
			out.standing, out.kind = bodyStanding(loweringContext, schema, elected, fates, out.dead)
		}
		out.widened = out.widened && (out.standing == unionLeavesNullAlone || out.standing == unionLiftsNull)
		// A union distributed over a body holds null on its variants, each
		// as its branch does, so it refuses none on the reference.
		out.refusesNull = elected.keyword == "oneOf" && !holdsNullOnVariants(out.standing) && !out.nullTwice &&
			rest.kinds&kindNull != 0 && rest.kinds&^kindNull != anyInstance && len(oneOfLeavesNullTwice(loweringContext, elected.branches(), out.dead)) > 1
		return out
	})
}

// unionSaid reports whether a union standing so says nothing the node its
// position lowers to does not: the members of the rest's value set all
// satisfy it, or its null branches lift onto the reference to the body.
func unionSaid(standing unionStanding) bool {
	return standing == unionSaysNothing || standing == unionLiftsNull
}

// holdsNullOnVariants reports whether a union standing so holds null on its
// variants rather than the reference: one distributed over a body
// (unionBesideAModel, unionByKind), and one leaving null alone, which is it.
func holdsNullOnVariants(standing unionStanding) bool {
	return standing == unionBesideAModel || standing == unionByKind || standing == unionLeavesNullAlone
}

// oneOfLeavesNullTwice returns the indexes of the branches of a oneOf, those
// dead marks aside, that leave null in, each read as the variants reader
// reads it under the policy's reading, and none where the read is cut short:
// where two or more do, null matches each, which the oneOf refuses.
func oneOfLeavesNullTwice(loweringContext lowering.Ctx, branches []statement.Subschema, dead []bool) []int {
	nullsValue := newNulls(loweringContext)
	nullsValue.variants, nullsValue.apart = true, true
	var out []int
	for i, b := range branches {
		if !dead[i] && !nullsValue.conjunct(loweringContext.Statements().Subschema(b), nullSite{}).forbids(loweringContext) {
			out = append(out, i)
		}
	}
	if nullsValue.conjuncts.Exhausted() {
		return nil
	}
	return out
}

// deadStanding returns how a union of keyword whose branches are fates stands
// where no branch of it lives, out holding its dead branches and whether the
// policy widens the conjunction, alone whether nothing conjoins with it and
// rest what does, and unionNoneElected where a branch lives. A union leaving
// null alone is the null type, as one the policy widens to admit null is,
// but for one of null branches alone it lifts onto the body; a null two
// branches of a oneOf admit matches both, so the oneOf refuses it.
func deadStanding(fates branchFates, out unionReading, keyword string, alone bool, rest conjunctionRest) (unionStanding, bool) {
	switch {
	case fates.live:
		return unionNoneElected, false
	case fates.nullOnly && (fates.nulls == 1 || keyword == "anyOf" || alone):
		return unionLeavesNullAlone, false
	case fates.nullOnly:
		return unionLeavesNoBranch, true
	case rest.bodyKinds == kindNull:
		// A body admitting null alone is no object, so the body keeps the
		// union and its dead branches are reported at it.
		return unionKeptByBody, false
	case out.widened && fates.lifted && !slices.Contains(out.dead, true):
		// Every branch is a null the policy lifts, so none narrows the body:
		// the position is the body, its null the reference's.
		return unionLiftsNull, false
	case out.widened:
		return unionLeavesNullAlone, false
	default:
		// No branch lives, shares null or is lifted: each is dead.
		return unionLeavesNoBranch, false
	}
}

// policyWidens reports whether the nullable-inference policy reads the
// conjunction of schema, whose elected union's branches are fates, as
// admitting null: a null branch beside a body keeping null out lifts its null
// onto the reference, and a `nullable: true` schema or an inline entry of its
// allOf writing no properties writes admits null for the whole of it
// (nulls.widen, foldsNullable). The entries are read without the decision,
// which reads this.
func policyWidens(loweringContext lowering.Ctx, schema *statement.Schema, fates branchFates) bool {
	if !loweringContext.NullableInference.Honours() {
		return false
	}
	return fates.lifted || nullableTrue(schema) || slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries,
		func(entry statement.AllOfConjunct) bool {
			return entry.Ref == nil && stated(entry.Schema) && nullableTrue(entry.Schema) && foldsNullable(entry.Schema)
		})
}

// electedBranchFate is the fate of st, a branch of the union schema's
// conjunction elects, read against rest, and whether the closure closer
// refuses it. Of a union lowered alone, a null branch shares its null, as does
// one admitting null alone beside a type naming null; another such branch, a
// union or a $ref of it the reference does not lift, stays a variant. A rest
// admitting no value is reported as its conjuncts sharing none, and kills no
// branch for its own sake.
func electedBranchFate(loweringContext lowering.Ctx, schema *statement.Schema, st *statement.Statement, rest conjunctionRest, alone bool,
	closer closure,
) (branchFateKind, bool) {
	fate := branchFate(loweringContext, st, rest)
	switch {
	case alone && (nullBranch(loweringContext, st) || fate == branchSharesNull && typesNull(loweringContext, schema)):
		return branchSharesNull, false
	case alone || rest.bodyKinds == 0:
		return branchLives, false
	case fate != branchIsDead && closureRefuses(loweringContext, closer, st):
		return branchIsDead, true
	case fate == branchLifted && !loweringContext.NullableInference.Honours():
		// Only the policy lifts a null the body keeps out; read as written,
		// the branch shares no value with it.
		return branchIsDead, false
	default:
		return fate, false
	}
}

// branchFates is what the branches of an elected union are, together: whether
// one lives, one shares only null with the rest, one is a null the policy
// lifts beside a body keeping it out, and among the live, whether
// one shares an object with the rest and not every kind, one every kind, and
// one another kind than an object.
type branchFates struct {
	live, nullOnly, lifted, object, every, other bool
	// nulls counts the branches sharing only null with the rest.
	nulls int
}

// note adds b, a branch of fate, to f, rest being what the conjunction admits
// outside the union.
func (f *branchFates) note(loweringContext lowering.Ctx, b *statement.Statement, fate branchFateKind, rest conjunctionRest) {
	switch fate {
	case branchSharesNull:
		f.nullOnly = true
		f.nulls++
	case branchLives:
		f.live = true
		kinds, inferred := lowersTo(loweringContext, b)
		if kinds&^kindNull == anyInstance || inferred && kinds&rest.kinds&^kindNull == 0 {
			// A branch admitting every kind declares none, nor does one the
			// policy alone reads as a kind the rest admits none of: it takes
			// the body whole.
			f.every = true
			return
		}
		shared := kinds & rest.kinds &^ kindNull
		f.object = f.object || shared&kindObject != 0
		f.other = f.other || shared&^kindObject != 0
	case branchLifted:
		f.lifted = true
	case branchIsDead:
	}
}

// bodyStanding returns how the elected union of schema's conjunction stands
// beside a body saying more, its branches being fates: by kind where a live
// branch admits an object and another another kind, or the body is no Model;
// beside a Model where the body, or the live branches where it names no kind,
// admit objects alone, null aside, and no value set, and a live branch admits
// objects or every kind; conjoined with the body's one kind where it declares
// one, no object, and a live branch declares shape; else kept by the body.
func bodyStanding(loweringContext lowering.Ctx, schema *statement.Schema, elected conjunctionUnion, fates branchFates, dead []bool,
) (unionStanding, statement.JSONSchemaTypeName) {
	var live []statement.Subschema
	for i, b := range elected.branches() {
		if !dead[i] {
			live = append(live, b)
		}
	}
	kinds, inferred := restKinds(loweringContext, schema, allOfEntries(loweringContext, schema, ""))
	var liveKinds kindSet
	for _, b := range live {
		branchKinds, _ := lowersTo(loweringContext, loweringContext.Statements().Subschema(b))
		liveKinds |= branchKinds
	}
	namesNone := inferred || kinds&^kindNull == anyInstance
	if kinds&^kindNull == anyInstance {
		// A body naming no kind lowers to what the live branches admit
		// (docs/compilers/openapi.md#shape-applicator).
		kinds = liveKinds
	}
	model := kinds&^kindNull == kindObject && !bodyWritesValueSet(loweringContext, schema)
	switch {
	case fates.object && (fates.other || !model):
		return unionByKind, ""
	case namesNone && !fates.object && !fates.every && liveKinds&kindObject == 0 && severalKinds(liveKinds) &&
		bodyKeywordsApplyTo(loweringContext, schema, liveKinds&primitiveKinds):
		// Beside branches of several kinds and no object, a body naming none
		// and writing a bound a scalar one of them takes goes to each by the
		// kinds its keywords apply to.
		return unionByKind, ""
	case (fates.object || fates.every) && model:
		// A branch of another kind beside one admitting every kind lives
		// only where the policy made the body an object; its variant keeps it.
		return unionBesideAModel, ""
	}
	kind, one := bodyKind(loweringContext, schema)
	if one && setsDeclareShape(loweringContext, schema, live) {
		return unionConjoined, kind
	}
	return unionKeptByBody, ""
}

// bodyKeywordsApplyTo reports whether schema or an inline entry of its
// flattened allOf writes a keyword applying to one of kinds and not to every
// kind (keywordAppliesTo).
func bodyKeywordsApplyTo(loweringContext lowering.Ctx, schema *statement.Schema, kinds kindSet) bool {
	writes := func(writer *statement.Schema) bool {
		return slices.ContainsFunc(writer.Keys, func(key statement.Key) bool {
			applies := keywordAppliesTo(key.Name, nil)
			return applies&^kindNull != anyInstance && applies&kinds != 0
		})
	}
	return writes(schema) || slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries, func(entry statement.AllOfConjunct) bool {
		return entry.Ref == nil && stated(entry.Schema) && writes(entry.Schema)
	})
}

// severalKinds reports whether kinds, null aside, hold more than one of an
// object, an array, a string, a number and a boolean.
func severalKinds(kinds kindSet) bool {
	count := 0
	for _, kind := range []kindSet{kindObject, kindArray, kindString, kindNumber, kindBoolean} {
		if kinds&kind != 0 {
			count++
		}
	}
	return count > 1
}

// bodyWritesValueSet reports whether schema or an inline entry of its
// flattened allOf writes an enum or a const.
func bodyWritesValueSet(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	writes := func(written *statement.Schema) bool { return enumWritten(written) || written.Const() != nil }
	return writes(schema) || slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries, func(entry statement.AllOfConjunct) bool {
		return entry.Ref == nil && stated(entry.Schema) && writes(entry.Schema)
	})
}

// bodyKind returns the one kind, null aside, the body of schema's conjunction
// declares where it declares one a primitive is: the types schema and its
// inline entries write, together, and false where they write none, several,
// an object or an array, or a $ref entry writes the body. A branch is
// conjoined with that kind (conjoinedVariant).
func bodyKind(loweringContext lowering.Ctx, schema *statement.Schema) (statement.JSONSchemaTypeName, bool) {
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
		if declared&^kindNull == kindOfType(kind) {
			return kind, true
		}
	}
	return "", false
}

// conjunctionRest is what the conjunction of a position admits outside the
// union it elects, as a dead branch is read against it: its kinds, and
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
	inferred   bool
	// set is what the rest admits outside every union, a value set where it
	// states one (readValueSetUnion).
	set admitted
}

// restOfConjunction is what the conjunction c of schema admits outside the
// union it elects: schema's own keywords and each inline entry's, by what they
// write, each $ref entry by what its target admits, and each union c passes
// over by what its branches admit (docs/compilers/openapi.md#union-beside-structure).
// A read cut short admits every kind there.
func restOfConjunction(loweringContext lowering.Ctx, schema *statement.Schema, c conjunction) conjunctionRest {
	admissionReader := newAdmissionReader(loweringContext)
	read := admissionReader.written(schema, admissionReader.nullable)
	inline := read
	inferred := false
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch st := loweringContext.Statements().Read(entry.Schema); {
		case entry.Capped:
			// An allOf nested past the flattening depth is read no further,
			// and a rest cut short decides nothing.
			return conjunctionRest{kinds: kindAny, bodyKinds: kindAny, bodyNull: true, passedNull: true, inferred: inferred}
		case !stated(entry.Schema):
		case entry.Ref != nil:
			_, targetInferred := lowersTo(loweringContext, st)
			inferred = inferred || targetInferred
			read = read.and(admissionReader.of(st))
		default:
			written := admissionReader.written(entry.Schema, admissionReader.nullable)
			read, inline = read.and(written), inline.and(written)
		}
	}
	if leniencyAdmitsNull(loweringContext, schema) {
		read.kinds, inline.kinds = read.kinds|kindNull, inline.kinds|kindNull
	}
	// What the body writes inline keeps null out however deep its $refs run.
	bodyNull := read.kinds&kindNull != 0 || inline.kinds&kindNull != 0 && nullReadCut(loweringContext, schema, c)
	bodyKinds, set := read.kinds, read
	passedNull := true
	for _, passed := range c.passed() {
		union := admissionReader.union(passed.branches())
		passedNull = passedNull && union.kinds&kindNull != 0
		read = read.and(union)
	}
	if admissionReader.incomplete() {
		return cutRest(loweringContext, schema, inline, inferred)
	}
	kinds := read.kinds
	if bodyNull && len(c.passed()) == 0 {
		kinds |= kindNull
	}
	return conjunctionRest{kinds: kinds, bodyKinds: bodyKinds, bodyNull: bodyNull, passedNull: passedNull, inferred: inferred, set: set}
}

// leniencyAdmitsNull reports whether the nullable-inference policy reads null
// into schema's body: schema or an inline entry of its allOf writes `nullable:
// true` the dialect defines no keyword for (docs/compilers/openapi.md#nullable).
func leniencyAdmitsNull(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !loweringContext.NullableInference.Honours() || loweringContext.SchemaRules().Defines("nullable") {
		return false
	}
	return nullableTrue(schema) || slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries, func(entry statement.AllOfConjunct) bool {
		return entry.Ref == nil && nullableTrue(entry.Schema)
	})
}

// cutRest is the rest of schema's conjunction where its read is cut short: the
// kinds its own and inline entries' types declare and each $ref entry's target
// lowers to, and null where inline, what its inline keywords admit, admits it,
// which no target read past the cut keeps out.
func cutRest(loweringContext lowering.Ctx, schema *statement.Schema, inline admitted, inferred bool) conjunctionRest {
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
	bodyNull := inline.kinds&kindNull != 0
	if bodyNull {
		kinds |= kindNull
	}
	return conjunctionRest{kinds: kinds, bodyKinds: kinds, bodyNull: bodyNull, passedNull: true, inferred: inferred}
}

// nullReadCut reports whether the null reading of a $ref entry of schema's
// body, whose union c elects, passes its walk's budget with nothing it read
// keeping null out: such a body may admit null
// (docs/compilers/openapi.md#union-beside-structure). The walk reads unions as
// their branches, and one begun inside another reads nothing, so no reading
// of a union waits on its own.
func nullReadCut(loweringContext lowering.Ctx, schema *statement.Schema, c conjunction) bool {
	if _, ok := c.electedUnion(); !ok {
		return false
	}
	open := lowering.ReadOncePerRun(loweringContext, nullCutsOpen{}, func() *nullCutWalks { return &nullCutWalks{} })
	if open.reading {
		return false
	}
	open.reading = true
	defer func() { open.reading = false }()
	nulls := newNulls(loweringContext)
	nulls.variants = true
	// The walk reads schema itself first, as a read of its body does.
	nulls.conjuncts.Spend(1)
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Ref == nil {
			continue
		}
		reading := nulls.conjunct(loweringContext.Statements().Read(entry.Schema), nullSite{})
		if reading.forbids(loweringContext) && !nulls.conjuncts.Exhausted() {
			return false
		}
	}
	return nulls.conjuncts.Exhausted()
}

// nullCutsOpen keys the run's nullCutWalks.
type nullCutsOpen struct{}

// nullCutWalks marks a run reading a body's null for a union (nullReadCut),
// within which another such reading reads nothing.
type nullCutWalks struct {
	reading bool
}

// branchFateKind is how one branch of an elected union stands with the rest of
// its conjunction.
type branchFateKind uint8

const (
	// branchLives marks a branch sharing a kind but null with the rest.
	branchLives branchFateKind = iota
	// branchSharesNull marks one sharing only null with the rest, a null
	// branch among them, where the rest admits null.
	branchSharesNull
	// branchIsDead marks one sharing no value with the rest, which no
	// instance satisfies together with it.
	branchIsDead
	// branchLifted marks a null branch beside a body keeping null out, which
	// is no variant and lifts nothing (docs/compilers/openapi.md#union-null-variant).
	branchLifted
)

// branchFate returns how b, a branch of a conjunction's elected union, stands
// with rest, what the conjunction admits outside it: by the kinds b lowers to
// (lowersTo), null among them. Kinds the kind-inference policy read, on either
// side, decide nothing, so such a branch lives; so does one whose read is
// past the admission's caps where the rest admits null, its own null unread.
// A null branch shares the rest's null, is dead where a passed union or a body
// that is no object keeps it out, and is lifted where an object body does.
func branchFate(loweringContext lowering.Ctx, b *statement.Statement, rest conjunctionRest) branchFateKind {
	if nullBranch(loweringContext, b) {
		switch {
		case rest.kinds&kindNull != 0:
			return branchSharesNull
		case rest.bodyNull || !rest.passedNull || rest.kinds&kindObject == 0:
			// A union passed over keeps the null out, or a body that is no
			// object shares no kind with it.
			return branchIsDead
		default:
			return branchLifted
		}
	}
	kinds, inferred := lowersTo(loweringContext, b)
	if inferred || rest.inferred || kinds&rest.kinds&^kindNull != 0 {
		return branchLives
	}
	if rest.kinds&kindNull == 0 {
		return branchIsDead
	}
	if !admissionOf(loweringContext, b).within() || mayAdmitNull(loweringContext, b, nil) {
		return branchSharesNull
	}
	return branchIsDead
}

// unionReadsType reports whether the union schema's conjunction elects is
// lowered with the body's kinds, as the position itself, its live branches
// conjoined with them, distributed across them or the null they leave alone:
// then a `type` the body writes is read wherever it is written, as beside the
// union (docs/compilers/openapi.md#union-beside-structure).
func unionReadsType(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	switch readElectedUnion(loweringContext, schema).standing {
	case unionStandsAlone, unionLeavesNullAlone, unionConjoined, unionBesideAModel, unionByKind:
		return true
	default:
		return false
	}
}

// routesUnion reports whether writer, schema or an inline entry of its allOf,
// writes the discriminator standing with the union schema's conjunction
// elects (standingDiscriminator), which the union's lowering reads where it
// lowers the union (unionReadsType).
func routesUnion(loweringContext lowering.Ctx, schema, writer *statement.Schema) bool {
	elected, ok := readConjunction(loweringContext, schema).electedUnion()
	if !ok || writer.Discriminator() == nil || !unionReadsType(loweringContext, schema) || unionCollapses(loweringContext, schema, elected.holder) {
		return false
	}
	disc, _ := standingDiscriminator(loweringContext, schema, "", elected)
	return disc != nil && sameDiscriminator(loweringContext, disc, writer.Discriminator())
}

// unionCollapses reports whether the union holder writes, elected by the
// conjunction of position, lowers as the nullable reference to its one
// non-null branch (nullUnionCollapse): it passes over no other union, and no
// branch of it is dead.
func unionCollapses(loweringContext lowering.Ctx, position, holder *statement.Schema) bool {
	_, _, collapses := nullUnionCollapse(loweringContext, holder, "")
	return collapses && !electsOneOfPair(loweringContext, position) && !leavesDead(loweringContext, position, holder) &&
		!leavesNullAlone(loweringContext, position, holder)
}

// splitTakes is the kinds the branches of the union schema's conjunction
// elects split off by kind take the body's bounds of (splitsOff), none where
// the body is not split by kind.
func splitTakes(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	elected, ok := readConjunction(loweringContext, schema).electedUnion()
	if !ok || readElectedUnion(loweringContext, schema).standing != unionByKind {
		return 0
	}
	var out kindSet
	for _, b := range elected.branches() {
		if st := loweringContext.Statements().Subschema(b); splitsOff(loweringContext, st) {
			kinds, _ := lowersTo(loweringContext, st)
			out |= kinds &^ kindNull
		}
	}
	return out
}

// closureRefuses reports whether closer, the closure the model of a position
// takes, refuses a member the branch b requires, b's own or a $ref target's:
// no instance satisfies the two, so b is dead
// (docs/compilers/openapi.md#additional-properties).
func closureRefuses(loweringContext lowering.Ctx, closer closure, b *statement.Statement) bool {
	if closer.schema == nil {
		return false
	}
	members := newComposedMembers()
	members.add(loweringContext, b, map[*statement.Schema]bool{})
	return len(reachOf(loweringContext, closer, members).refused) > 0
}

// typesNull reports whether schema or an inline entry of its allOf writes a
// type naming null, which the reference to the position reads as admitting it.
func typesNull(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	names := func(writer *statement.Schema) bool { return slices.Contains(writer.Types(), statement.KindNull) }
	return names(schema) || slices.ContainsFunc(loweringContext.Statements().Read(schema).Entries, func(entry statement.AllOfConjunct) bool {
		return entry.Ref == nil && stated(entry.Schema) && names(entry.Schema)
	})
}

// bodySaysMore reports whether the body of schema's conjunction c, outside
// every union, writes what a variant would carry that a branch of the union
// elected, or one passed over, does not say (branchesSay): a sibling keyword
// of schema or of an inline entry, or a $ref entry to a schema writing one or a
// union. A body every branch says all of is no body, where the elected
// union's branches declare shape against it; one declaring none narrows it
// (docs/compilers/openapi.md#union-beside-structure).
func bodySaysMore(loweringContext lowering.Ctx, schema *statement.Schema, c conjunction, elected conjunctionUnion) bool {
	if composedByBranch(loweringContext, schema, unionAt{holder: elected.holder, schema: schema}) {
		// A discriminator routing to branches composing the body keeps it,
		// their base, whatever they say.
		return writesSiblingKeyword(schema)
	}
	writers := []*statement.Schema{schema}
	wrote := false
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		switch {
		case !stated(entry.Schema):
		case entry.Ref != nil:
			// A target is read as an inline writer is: by its shape keywords,
			// notes and bounds alone naming no body.
			target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(entry.Schema))
			if target == nil || !stated(target.Schema) || writesSiblingKeyword(target.Schema) || declaresUnion(target.Schema) {
				return true
			}
		default:
			writers = append(writers, entry.Schema)
		}
	}
	for _, writer := range writers {
		siblings := slices.DeleteFunc(siblingKeywords(writer), func(keyword string) bool { return keyword == "allOf" })
		if writesType(writer) && !slices.Contains(siblings, "type") {
			// A type naming null alone is a body keeping every other kind out.
			siblings = append(siblings, "type")
		}
		if len(siblings) == 0 {
			continue
		}
		wrote = true
		for _, u := range c.unions {
			said := branchesSay(loweringContext, u.holder, writer)
			if slices.ContainsFunc(siblings, func(keyword string) bool { return !slices.Contains(said, keyword) }) {
				return true
			}
		}
	}
	return wrote && !setsDeclareShape(loweringContext, schema, elected.branches())
}
