// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// maxRefinedConjuncts bounds the conjuncts one choice compares, every pair of
// them: an allOf past it stays a composition, which loses nothing.
const maxRefinedConjuncts = 64

// refinement is an allOf whose kinds are not an object alone: one use of the
// conjunct that decides it, its principal, rather than a composition
// (docs/compilers/openapi.md#allof-refinement).
type refinement struct {
	comp allOfComposition
	// principal is the entry the position is a use of, nil where the keywords
	// written beside the allOf decide it or nothing does.
	principal *allOfEntry
	// ref is the $ref entry a use reads on through: the principal where it is
	// one, else the one $ref written, nil where none or several are.
	ref *allOfEntry
	// refChoiceReasons is how each entry of comp fared in the choice, by index: a
	// $ref the position's kinds outvoted, or one another conjunct was chosen over.
	refChoiceReasons []refChoiceReason
	// admittedTogether is what the conjuncts admit together.
	admittedTogether admitted
	// loweredAdmits is what the position lowers to admits, which decides what a
	// keyword left unread loses.
	loweredAdmits admitted
	// contradicts marks conjuncts sharing no value: a value set was chosen
	// before the composition they would otherwise lower to, or, for value sets
	// sharing no member, no conjunct was (decideRefinement).
	contradicts bool
	// cutBy names the bound that cut the read of a refinement choosing no
	// entry, which keeps every conjunct saying something (cutRead), and
	// kindsNamed marks such a refinement, whose position is what its kinds
	// name, objects and arrays among them (undecidedTypes).
	cutBy      string
	kindsNamed bool
	// sharesNoMember marks value sets the read shows share no member, of one
	// value type: the node is the closed empty Enum of that type (lowerEnum).
	sharesNoMember bool
	// besideRef is how a format or content keyword written beside the one
	// $ref to a scalar reads (besideRefOf), the zero reading for none.
	besideRef keywordBesideRef
	// emptyEnumType types the `enum: []` chosen beside consts sharing a
	// value, by what they share (emptyEnumBeside), "" for no such choice.
	emptyEnumType ir.PrimitiveKind
	// setsIntersect marks value sets that share members, none lying within every
	// other: the node is the Enum of what they share, as a flat enum of
	// those members lowers, every set kept (valueSetsIntersect).
	setsIntersect bool
	// unionPrincipal marks a principal writing the union the position is
	// (unionPrincipal), which no value set it writes beside it decides.
	unionPrincipal bool
}

// principalIs reports whether e is the entry the position lowers from: its
// schema at its pointer, as an entry writing a $ref beside other keys is two
// entries at one pointer (statement.Entry).
func (r refinement) principalIs(allOfEntryValue allOfEntry) bool {
	return r.principal != nil && r.principal.pointer == allOfEntryValue.pointer && r.principal.schema == allOfEntryValue.schema
}

// refChoiceReason is how a $ref conjunct fared in the choice of a principal.
type refChoiceReason uint8

const (
	// refMayBePrincipal marks a $ref that could be the principal,
	// and is, or lost to a value set.
	refMayBePrincipal refChoiceReason = iota
	// refNarrowed marks one another $ref was chosen over, lying within more
	// conjuncts.
	refNarrowed
	// refInferredApart marks one whose target the kind-inference policy reads
	// as a kind the position's declarations exclude.
	refInferredApart
	// refAdmitsEvery marks one whose target admits every kind beside a
	// position declaring its kinds.
	refAdmitsEvery
	// refOutsideSet marks one whose target admits none of the value set
	// chosen before the composition the conjuncts would lower to.
	refOutsideSet
	// refApart marks one of conjuncts whose value sets share no member, of
	// which none is the principal (decideRefinement).
	refApart
	// refNamesNothing marks one landing on no schema, which admits every kind
	// and cuts nothing beside it (refConjunct).
	refNamesNothing
	// refAround marks one leading round a loop of references back to the
	// position: it admits every kind there, so the other conjuncts decide
	// (refConjunct).
	refAround
	// refCut marks one kept by a read a bound cut short, which chose no
	// entry (cutRead).
	refCut
	// refFormatNarrows marks one beside a format that, read over its target's
	// type, selects a primitive narrower than the target's
	// (besideRefConjunctIsPrincipal).
	refFormatNarrows
	// refContentEncodesText marks one beside a contentEncoding that makes
	// the string its target's root is read from that encoding's text
	// (besideRefConjunctIsPrincipal).
	refContentEncodesText
	// refNullIntersection marks one of conjuncts admitting null alone together: the
	// position is the null type, a use of no target (nullIntersectionDecision).
	refNullIntersection
)

// conjunct is one conjunct's reading, for the choice.
type conjunct struct {
	// entry is nil for the keywords written beside the allOf, and entryIndex is
	// where the conjunct is among the conjuncts: annotation.BesideAllOf for
	// those keywords, else its entry's index among the composition's entries.
	entry      *allOfEntry
	entryIndex annotation.ConjunctIndex
	read       admitted
	// schema writes the conjunct's keywords: the entry's, or the position's
	// for the keywords beside the allOf.
	schema *statement.Schema
	// declaresKind marks an inline conjunct writing what kind of value this is.
	declaresKind bool
	// everyKindReason is how a $ref conjunct admitting every kind fares, a $ref
	// naming nothing or leading round a loop of references, and zero for any
	// other conjunct (refConjunct).
	everyKindReason refChoiceReason
}

// writesRef reports whether cj is a $ref entry of the allOf.
func (cj conjunct) writesRef() bool { return cj.entry != nil && cj.entry.schema.Ref != nil }

// refinementDecisionKey keys a schema's decision: nothing decideRefinement
// reads turns on where the schema is written, which only prefixes its entries'
// pointers.
type refinementDecisionKey struct {
	schema *statement.Schema
}

// refinementDecision is what a position's readers share: a refinement, where it
// is one, its composition, principal and ref left for refinementOf to read at
// the pointer asked; where that principal and ref are among the conjuncts, each
// read through its accessor (principal, ref), which says whether there is one;
// apart, what each conjunct states where the choice found they share no value
// (apartNames).
type refinementDecision struct {
	refinement  refinement
	apart       []string
	principalAt annotation.ConjunctIndex
	refAt       annotation.ConjunctIndex
	outcome     decisionOutcome
	// hasPrincipal marks a decision choosing a principal, at principalAt, and
	// readsThrough one naming the $ref entry a use reads on through, at refAt.
	hasPrincipal, readsThrough bool
	// inferred marks a composition whose kinds the kind-inference policy read
	// off its conjuncts (conjunctionKinds), as the Model they compose names.
	inferred bool
}

// decisionOutcome is what a decision makes of a position's allOf.
type decisionOutcome uint8

const (
	// decisionComposes composes the conjuncts.
	decisionComposes decisionOutcome = iota
	// decisionComposesBottom composes conjuncts whose kinds share none as the
	// choice reads them, which bottomAt reads with the null the policy
	// adds: the closed Model with no member keeping each (composeBottom).
	decisionComposesBottom
	// decisionRefines refines: the position is a use of one conjunct, or of
	// what the keywords beside the allOf say.
	decisionRefines
	// decisionRefinesKeepingAllOfWhole refines an allOf nesting past the
	// flattening depth: the position is the top type keeping the allOf whole
	// (entriesCut).
	decisionRefinesKeepingAllOfWhole
	// decisionRefinesNullIntersection refines conjuncts admitting null alone
	// together: the position is the node `{type: 'null'}` lowers to
	// (nullIntersectionDecision).
	decisionRefinesNullIntersection
)

// refines reports whether d refines rather than composes.
func (d refinementDecision) refines() bool {
	switch d.outcome {
	case decisionRefines, decisionRefinesKeepingAllOfWhole, decisionRefinesNullIntersection:
		return true
	default:
		return false
	}
}

// principal returns where the principal is among the conjuncts, and false
// where the decision chooses none.
func (d refinementDecision) principal() (annotation.ConjunctIndex, bool) {
	return d.principalAt, d.hasPrincipal
}

// ref returns where the $ref entry a use of the position reads on through is
// among the conjuncts, and false where none is (readThrough).
func (d refinementDecision) ref() (annotation.ConjunctIndex, bool) {
	return d.refAt, d.readsThrough
}

// namedEntry returns the index among the flattened entries of the conjunct at,
// where named marks one, and false where none is named or at is
// annotation.BesideAllOf: every reader of a decision's entries reads a
// principal the keywords beside the allOf are as choosing no entry, as
// refinement.principal is nil for both.
func namedEntry(at annotation.ConjunctIndex, named bool) (int, bool) {
	if !named {
		return 0, false
	}
	return at.Entry()
}

// refinementOf decides whether schema, written at pointer, refines rather than
// composes (docs/compilers/openapi.md#allof-refinement). It reads the source and
// the bindings, never the registry, so a decision turns on no lowering order, and
// the many readers of a schema share one reading wherever it is written.
func refinementOf(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (refinement, bool) {
	decision := decisionOf(loweringContext, schema)
	if !decision.refines() {
		return refinement{}, false
	}
	refinementValue := decision.refinement
	refinementValue.comp = allOfEntries(loweringContext, schema, pointer)
	if i, isEntry := namedEntry(decision.principal()); isEntry {
		refinementValue.principal = &refinementValue.comp.entries[i]
	}
	if i, isEntry := namedEntry(decision.ref()); isEntry {
		refinementValue.ref = &refinementValue.comp.entries[i]
	}
	refinementValue.unionPrincipal = refinementValue.principal != nil && refinementValue.principal.schema.Schema == unionPrincipal(loweringContext, schema)
	return refinementValue, true
}

// entryStatement returns the statement of the entry of s's allOf at index i,
// as allOfEntries reads it: a reader of the decision with no pointer builds no
// entry list.
func entryStatement(loweringContext lowering.Ctx, schema *statement.Schema, i int) *statement.Statement {
	return loweringContext.Statements().Read(loweringContext.Statements().Read(schema).Entries[i].Schema)
}

// decisionOf returns the decision on schema, read once a run, and none where
// its allOf may not refine.
func decisionOf(loweringContext lowering.Ctx, schema *statement.Schema) refinementDecision {
	if !allOfMayRefine(schema) || expandsInPlace(loweringContext, schema) {
		return refinementDecision{}
	}
	return lowering.ReadOncePerRun(loweringContext, refinementDecisionKey{schema}, func() refinementDecision { return decideRefinement(loweringContext, schema) })
}

// usesOneRef reports whether schema, whose flattened conjuncts are comp, is a
// use of one target saying nothing of it: one conjunct is a $ref writing
// nothing read beside it (oneQuietRef), and schema and every other conjunct
// hold nothing (holdsNothing), a type naming what the target admits among
// that nothing, or, where a carrier holds schema's position (carriedAt),
// nothing but what binds the use (bindsUseOnly), which the carrier holds. It
// is the reference, as the $ref alone is
// (docs/compilers/openapi.md#allof-classification).
func usesOneRef(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) bool {
	ref := oneQuietRef(comp)
	if ref == nil {
		return false
	}
	// A $ref whose loop leads back to schema, or lies on a loop of $refs,
	// admits every kind there, so nothing written beside it restates its
	// target: the kinds a loop reads hold what schema itself writes.
	loopsBack := refersBackTo(loweringContext, ref, schema) || onLoop(ref)
	widened := nullIdiomConjunction(loweringContext, schema)
	if loopsBack && !holdsNothing(schema, besideOneRef{nullableDeclares: nullableDeclares(loweringContext, schema, widened)}) {
		return false
	}
	carried := carriedAt(loweringContext, schema)
	var refKinds kindSet
	if !loopsBack {
		refKinds = declaredKinds(loweringContext, ref)
	}
	quiet := func(statementSchema *statement.Schema, restated bool) bool {
		beside := besideOneRef{refKinds: refKinds, restatesProperties: restated, nullableDeclares: nullableDeclares(loweringContext, statementSchema, widened)}
		return holdsNothing(statementSchema, beside) || carried && bindsUseOnly(loweringContext, statementSchema, beside)
	}
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil && !quiet(entry.schema.Schema, restatesReferentProperties(loweringContext, ref, entry.schema.Schema)) {
			return false
		}
	}
	return quiet(schema, restatesReferentProperties(loweringContext, ref, schema))
}

// oneQuietRef returns the statement of comp's one $ref entry, and nil where
// it writes none or several, or one writing something read beside its $ref, as
// an entry read whole may (statement.ReadBeside).
func oneQuietRef(comp allOfComposition) *statement.Statement {
	var ref *statement.Statement
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil {
			continue
		}
		if ref != nil || slices.ContainsFunc(entry.schema.Keys, func(key statement.Key) bool {
			return statement.ReadBeside(key, entry.schema.Ref.Keyword)
		}) {
			return nil
		}
		ref = entry.schema
	}
	return ref
}

// declaredKinds returns the kinds the referent of the $ref statement ref
// declares it lowers to (lowersTo), null aside: none where only the
// kind-inference policy reads them, which are no kinds the referent states.
func declaredKinds(loweringContext lowering.Ctx, ref *statement.Statement) kindSet {
	kinds, inferred := lowersTo(loweringContext, ref)
	if inferred {
		return 0
	}
	return kinds &^ kindNull
}

// besideOneRef is how a conjunct of a use of one $ref is read beside it
// (usesOneRef): refKinds, the kinds its referent declares; whether its
// `properties` restates the referent's (restatesReferentProperties); and
// whether its `nullable` says something of the instance (nullableDeclares).
type besideOneRef struct {
	refKinds           kindSet
	restatesProperties bool
	nullableDeclares   bool
}

// declaresBeside reports whether key, which schema writes, says something of
// the instance beside the $ref, as b reads it: a key read beside a reference as
// saying nothing (statement.ReadBeside) and the allOf the statement flattens do
// not, nor does a `type` naming refKinds alone (typeNamesOnly), restated
// `properties`, or a `nullable` saying nothing.
func (b besideOneRef) declaresBeside(schema *statement.Schema, key statement.Key) bool {
	switch {
	case key.Name == "allOf" && len(schema.AllOf) > 0, !statement.ReadBeside(key, ""):
		return false
	case key.Name == "type":
		return !typeNamesOnly(schema, b.refKinds)
	case key.Name == "properties":
		return !b.restatesProperties
	case key.Name == "nullable":
		return b.nullableDeclares
	default:
		return true
	}
}

// bindsUseOnly reports whether every key schema writes that says something of
// the instance beside the $ref, as beside reads it, binds a use of the type
// rather than the type: one of useBoundKeywords, or a `nullable: true` the
// nullable-inference policy reads as widening the reference
// (docs/compilers/openapi.md#nullable), each of which a carrier holds and a
// node cannot (docs/compilers/openapi.md#use-bound-annotations).
func bindsUseOnly(loweringContext lowering.Ctx, schema *statement.Schema, beside besideOneRef) bool {
	beside.nullableDeclares = !loweringContext.NullableInference.Honours() || !nullableTrue(schema)
	return schema.Truth == statement.Stated && !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		return !slices.Contains(useBoundKeywords, key.Name) && beside.declaresBeside(schema, key)
	})
}

// typeNamesOnly reports whether schema's `type` names exactly kinds, what the
// referent of a $ref declares it lowers to (lowersTo): then it narrows nothing
// that $ref admits. A kind the kind-inference policy reads is not among them,
// so a type naming it is the position's own. Nor is null, so a type naming
// null says something of its own, and so does a word no dialect defines.
func typeNamesOnly(schema *statement.Schema, kinds kindSet) bool {
	var named kindSet
	for _, typeName := range schema.Types() {
		kind := kindsOfTypeName(typeName)
		if kind == 0 {
			return false
		}
		named |= kind
	}
	return named == kinds
}

// carriedAt reports whether a carrier holds the position the bindings place
// schema at: a property a schema lists, or the schema of a parameter or a
// header, its content's included. It reads the placement, never the lowering
// that reaches schema, so every reader of schema's decision, the carrier's and
// a $ref's naming the position alike, reads one answer.
func carriedAt(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	at, placed := siteOf(schema)
	if !placed {
		return false
	}
	pointer := at.Pointer
	if pointer.Parent().LastToken() == "properties" {
		owner := loweringContext.Statements().At(reftable.DocumentPointer{Doc: at.Doc, Pointer: pointer.Parent().Parent()})
		return owner.Truth == statement.Stated && slices.ContainsFunc(owner.ObjectKeywords().Properties, func(sub statement.Subschema) bool {
			return sub.Name == pointer.LastToken() && loweringContext.Statements().Subschema(sub).Schema == schema
		})
	}
	if pointer.LastToken() != "schema" {
		return false
	}
	holder := reftable.DocumentPointer{Doc: at.Doc, Pointer: pointer.Parent()}
	if holder.Pointer.Parent().LastToken() == "content" {
		holder.Pointer = holder.Pointer.Parent().Parent()
	}
	return loweringContext.Bindings().ObjectAt(holder, reftable.RefParameter) != nil || loweringContext.Bindings().ObjectAt(holder, reftable.RefHeader) != nil
}

// holdsNothing reports whether a node of schema would hold nothing beside its
// reference: `true`, a value written as no schema
// (docs/compilers/openapi.md#null-schema), or a schema object writing nothing
// that says something of the instance beside the $ref, as beside reads it. It
// is no keySaysNothing, which asks whether a key bounds an instance: a $id
// says nothing of one, yet the node holds it, and the $dynamicRef it scopes
// stays kept there (schema.TestDynamicRef_NamingNoDynamicAnchorIsTheRefItSpells).
func holdsNothing(schema *statement.Schema, beside besideOneRef) bool {
	if schema.Truth == statement.Anything || schema.Truth == statement.Unwritten {
		return true
	}
	return schema.Truth == statement.Stated && !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		return beside.declaresBeside(schema, key)
	})
}

// nullableDeclares reports whether the `nullable` schema writes, in a
// conjunction the nullable-inference policy widens by it where widened says,
// states something of the instance: a key no reader reads, kept verbatim, does;
// a value but `true` its dialect reads says nothing, as the keyword left out;
// and a `true` the policy reads says only the null it widens the reference by,
// as the null answer reads it, the declared `true` a conjunct of its own with
// the policy off (docs/compilers/openapi.md#nullable).
func nullableDeclares(loweringContext lowering.Ctx, schema *statement.Schema, widened bool) bool {
	honours := loweringContext.NullableInference.Honours()
	switch {
	case !definesNullableFor(loweringContext, schema) && (!honours || !nullableTrue(schema)):
		return true
	case !nullableTrue(schema):
		return false
	case honours:
		return widened
	default:
		return true
	}
}

// decideBeforeIntersecting returns the decision on schema that its conjuncts,
// comp's as admissionReaderValue read them, take before what they admit
// together is read: a format or content keyword beside one $ref to a scalar
// (besideRefDecision), and a read a bound cut (cutRead), unless it weighs one
// $ref alone (pastAlone); and false where neither decides.
func decideBeforeIntersecting(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, conjuncts []conjunct,
	admissionReaderValue *admissionReader, one bool,
) (refinementDecision, bool) {
	if decision, ok := besideRefDecision(loweringContext, schema, comp, conjuncts); ok {
		return decision, true
	}
	if !one && admissionReaderValue.incomplete() && !pastAlone(loweringContext, conjuncts) {
		return cutRead(loweringContext, schema, conjuncts, len(comp.entries), budgetCut(admissionReaderValue)), true
	}
	return refinementDecision{}, false
}

// decideRefinement reads what refinementOf remembers. The union a conjunction
// chooses alone on an inline entry is the principal (unionPrincipal);
// one $ref with notes beside it is the reference (notedRef). Else conjuncts
// sharing no value, or admitting an object alone, null aside, compose, unless
// it first chooses a value set (docs/compilers/openapi.md#competing-keywords),
// as does a read past a cap weighing one $ref (pastAlone); another read a bound
// cuts decides by what its conjuncts say (cutRead), and conjuncts admitting
// null alone together are the null type (intersectionIsNullAlone). Anything
// else uses its principal. Every other union is read apart (readLoweredUnion).
func decideRefinement(loweringContext lowering.Ctx, schema *statement.Schema) refinementDecision {
	comp := allOfEntries(loweringContext, schema, "")
	one := usesOneRef(loweringContext, schema, comp)
	if !refinableEntries(comp) {
		return entriesCut(loweringContext, schema, comp, one)
	}
	if readLoweredUnion(loweringContext, schema).besideRest == unionSplitByKind {
		// The body is split across the union's branches by kind, each
		// variant composing what it takes of it (docs/compilers/openapi.md#union-beside-structure).
		return refinementDecision{}
	}
	admissionReader := newAdmissionReader(loweringContext)
	// The decision is remembered by schema alone, so schema is read in its own
	// document's dialect, never in that of the reader asking first, and with
	// the null the nullable-inference policy reads, which the readers after
	// the choice share, so a conjunct whose null only the policy admits
	// shares it as one whose dialect defines nullable does.
	admissionReader.nullable = definesNullableFor(loweringContext, schema) || loweringContext.NullableInference.Honours()
	conjuncts, principal := admissionReader.conjuncts(schema, comp, one)
	if early, decided := decideBeforeIntersecting(loweringContext, schema, comp, conjuncts, &admissionReader, one); decided {
		return early
	}
	admittedTogether := conjuncts[0].read
	for _, conjunct := range conjuncts[1:] {
		admittedTogether = admittedTogether.and(conjunct.read)
	}
	kinds, inferred := positionKinds(loweringContext, schema, admittedTogether, conjuncts)
	// A use of one target (usesOneRef), or a union no branch of which lives,
	// which the reading puts aside, decides otherwise.
	if !one && readLoweredUnion(loweringContext, schema).besideRest != unionLeavesNoBranch && intersectionIsNullAlone(schema, admittedTogether, conjuncts) {
		return nullIntersectionDecision(loweringContext, conjuncts, admittedTogether, kinds, inferred, len(comp.entries))
	}
	emptyEnumType := emptyEnumBeside(conjuncts)
	contradicts := !one && principal == nil && emptyEnumType == "" && disjoint(admittedTogether, conjuncts)
	if ref := notedRef(conjuncts); contradicts && ref != nil {
		// One reference with notes beside it is the reference, whatever its
		// target admits, which the target reports.
		principal, contradicts = ref, false
	}
	apart := contradicts && admittedTogether.fixed && admittedTogether.kinds&^kindNull != 0 && kinds != kindObject
	var names []string
	if contradicts {
		names = apartNames(loweringContext, schema, comp, conjuncts, admittedTogether, emptySetApart(admittedTogether, conjuncts))
	}
	read := refinementInputs{schema: schema, comp: comp, conjuncts: conjuncts, admittedTogether: admittedTogether, kinds: kinds, inferred: inferred,
		one: one, contradicts: contradicts, apart: apart, names: names, emptyEnumType: emptyEnumType}
	if principal == nil && (contradicts || kinds == kindObject && !one) {
		chosen, settled, done := read.composing(loweringContext, &admissionReader)
		if done {
			return settled
		}
		principal = chosen
	}
	return read.choosePrincipal(loweringContext, &admissionReader, principal)
}

// positionKinds is the kinds the position of schema lowers to, as its conjuncts
// admit them together (admittedTogether): beside a union its conjunction
// chooses, the body's, outside the unions, as written beside the union
// (conjunctionRest.ownKinds), and the union's where the body names none.
func positionKinds(loweringContext lowering.Ctx, schema *statement.Schema, admittedTogether admitted, conjuncts []conjunct) (kindSet, bool) {
	kinds, inferred := conjunctionKinds(loweringContext, schema, admittedTogether, conjuncts)
	if _, lowersUnion := readConjunction(loweringContext, schema).loweredUnion(); !lowersUnion {
		return kinds, inferred
	}
	if rest := readConjunctionRest(loweringContext, schema); rest.ownKinds&^kindNull != everyKindButNull || kinds&^kindNull == 0 {
		return rest.ownKinds, rest.ownInferred
	}
	return kinds, inferred
}

// intersectionIsNullAlone reports whether admittedTogether, what the conjuncts
// of schema admit together, is null alone and no value set, where no conjunct
// admits null alone, which the choice makes the position, and none writes a
// union, whose branches the union's own rules weigh: the null type, as `{type:
// 'null'}` is, which no conjunct contradicts and no Model composes
// (docs/compilers/openapi.md#allof-refinement).
func intersectionIsNullAlone(schema *statement.Schema, admittedTogether admitted, conjuncts []conjunct) bool {
	if admittedTogether.fixed || admittedTogether.kinds != kindNull || declaresUnion(schema) {
		return false
	}
	return !slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return conjunct.read.kinds == kindNull || conjunct.entry != nil && conjunct.entry.schema.Ref == nil && declaresUnion(conjunct.schema)
	})
}

// nullIntersectionDecision is the decision on conjuncts whose intersection is
// null alone (intersectionIsNullAlone): a refinement choosing no entry, holding
// what they admit together, so each conjunct's type says nothing the position
// does not, which lowers to the node of null alone (lowerNullIntersection).
func nullIntersectionDecision(loweringContext lowering.Ctx, conjuncts []conjunct, admittedTogether admitted, kinds kindSet, inferred bool, entries int) refinementDecision {
	refChoiceReasons, possiblePrincipals := refChoiceReasonsOf(loweringContext, conjuncts, kinds, inferred, entries)
	for _, conjunct := range possiblePrincipals {
		refChoiceReasons[conjunct.entryIndex] = refNullIntersection
	}
	return refinementDecision{refinement: refinement{refChoiceReasons: refChoiceReasons, admittedTogether: admittedTogether, loweredAdmits: admittedTogether}, outcome: decisionRefinesNullIntersection}
}

// composing returns the conjunct read chooses where its conjuncts would
// otherwise compose (chosenSetConjunct), and, with done, the decision where the
// read settles there: the bottom where value sets typing no Enum share no
// member (setsTypeNoEnum, pairsBottom), wherever a set is written, and, where
// none is chosen and the conjuncts are not apart (refinementInputs.apart), the
// bottom of kinds sharing none or the composition.
func (read refinementInputs) composing(loweringContext lowering.Ctx, admissionReaderValue *admissionReader) (*conjunct, refinementDecision, bool) {
	emptySet := statesEmptySet(read.conjuncts)
	if read.contradicts && !emptySet && (setsTypeNoEnum(read.admittedTogether) || pairsBottom(loweringContext, read.conjuncts)) {
		return nil, refinementDecision{apart: apartNames(loweringContext, read.schema, read.comp, read.conjuncts, read.admittedTogether, true), outcome: decisionComposesBottom}, true
	}
	principal := chosenSetConjunct(admissionReaderValue, read.schema, read.conjuncts)
	if principal != nil || read.apart {
		return principal, refinementDecision{}, false
	}
	out := refinementDecision{apart: read.names, inferred: read.inferred, outcome: decisionComposes}
	if read.contradicts && bodyKinds(admissionReaderValue, read.conjuncts) == 0 && !emptySet {
		out.outcome = decisionComposesBottom
	}
	return nil, out, true
}

// refinementInputs is what decideRefinement read of a position before it
// chooses the conjunct the position lowers from: its composition and conjuncts,
// what they admit together and lower to, and how they contradict one another.
type refinementInputs struct {
	schema                            *statement.Schema
	comp                              allOfComposition
	conjuncts                         []conjunct
	admittedTogether                  admitted
	names                             []string
	emptyEnumType                     ir.PrimitiveKind
	kinds                             kindSet
	inferred, one, contradicts, apart bool
}

// choosePrincipal returns the refinement read decides, principal being the
// conjunct an earlier step chose, nil for none: the conjunct the choice
// picks, or, for value sets sharing no member, the set the position lowers to
// (leastSet). A read the choice cuts short is decided by what the conjuncts
// say (cutRead).
func (read refinementInputs) choosePrincipal(loweringContext lowering.Ctx, admissionReader *admissionReader, principal *conjunct) refinementDecision {
	conjuncts := read.conjuncts
	refChoiceReasons, possiblePrincipals := refChoiceReasonsOf(loweringContext, conjuncts, read.kinds, read.inferred, len(read.comp.entries))
	undecided, empty := principal == nil && read.apart, read.contradicts && (sharesNoMember(read.admittedTogether) || emptySetApart(read.admittedTogether, conjuncts))
	switch {
	case undecided && empty && leastSet(conjuncts) != nil:
		principal, undecided = leastSet(conjuncts), false
	case undecided:
		principal = &conjuncts[0]
	case principal == nil:
		// Conjuncts intersecting in null alone are the null type the one saying so
		// is, whatever a $ref beside it admits besides.
		var nullAlone bool
		if principal, nullAlone = nullAloneConjunct(conjuncts, read.admittedTogether); !nullAlone {
			principal = admissionReader.chooseConjunctToLowerFrom(conjuncts, possiblePrincipals)
		}
	}
	setsIntersect := !read.contradicts && valueSetsIntersect(admissionReader, conjuncts, read.admittedTogether, principal)
	if setsIntersect {
		// The members the sets share appear in the order the least of them
		// writes, so no order of the conjuncts decides it.
		principal = leastSet(conjuncts)
	}
	refinementValue := refinement{refChoiceReasons: refChoiceReasons, admittedTogether: read.admittedTogether, loweredAdmits: loweredAdmitsOf(loweringContext, read.schema, principal),
		contradicts: read.contradicts, sharesNoMember: empty, emptyEnumType: read.emptyEnumType, setsIntersect: setsIntersect}
	refAt, readsThrough := readThrough(conjuncts, principal)
	agreement := conjunctsAgree
	switch {
	case undecided:
		agreement = conjunctsUndecided
	case read.contradicts:
		agreement = conjunctsContradict
	}
	markOutranked(admissionReader, refinementValue.refChoiceReasons, possiblePrincipals, principal, agreement)
	markNullAlone(admissionReader.loweringContext, read.schema, refinementValue.refChoiceReasons, possiblePrincipals, principal)
	if admissionReader.incomplete() && !read.one && !pastAlone(loweringContext, conjuncts) {
		return cutRead(loweringContext, read.schema, conjuncts, len(read.comp.entries), budgetCut(admissionReader))
	}
	return refinementDecision{refinement: refinementValue, apart: read.names, principalAt: principal.entryIndex, refAt: refAt, outcome: decisionRefines, hasPrincipal: true,
		readsThrough: readsThrough}
}

// nullAloneConjunct returns, where admittedTogether, what conjuncts admit
// together, is null alone, the first of them whose own read admits null alone,
// and false where none does.
func nullAloneConjunct(conjuncts []conjunct, admittedTogether admitted) (*conjunct, bool) {
	nullAlone := func(read admitted) bool { return read.reachable() && read.kinds == kindNull }
	for i := range conjuncts {
		if conjunct := &conjuncts[i]; nullAlone(admittedTogether) && nullAlone(conjunct.read) {
			return conjunct, true
		}
	}
	return nil, false
}

// conjunctionKinds returns the kinds schema lowers to, null aside, and whether
// the kind-inference policy read them (lowersTo). A conjunct leading round a
// loop of references or naming nothing admits every kind (refConjunct), so
// beside one the kinds are those admittedTogether, what the other conjuncts
// admit together, declares, else what the policy reads off them
// (conjunctionRest.ownKinds), as for the same schema without it. What the
// policy reads off schema's own keywords lowersTo already gives.
func conjunctionKinds(loweringContext lowering.Ctx, schema *statement.Schema, admittedTogether admitted, conjuncts []conjunct) (kindSet, bool) {
	schemaStatement := loweringContext.Statements().Read(schema)
	kinds, inferred := lowersTo(loweringContext, schemaStatement)
	if !slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.everyKindReason != 0 }) {
		return kinds, inferred
	}
	if declared := admittedTogether.kinds &^ kindNull; declared != everyKindButNull {
		return declared, false
	}
	if kinds != everyKindButNull {
		return kinds, inferred
	}
	if rest := readConjunctionRest(loweringContext, schema); rest.ownKinds != everyKindButNull {
		return rest.ownKinds, rest.ownInferred
	}
	return kinds, inferred
}

// bodyKinds returns the kinds conjuncts admit together outside every union,
// null among them, a conjunct writing one read by its own keywords: where
// they share none, the position is the bottom (composeBottom), and where they
// share one beside a union with no live branch, the union decides.
func bodyKinds(admissionReaderValue *admissionReader, conjuncts []conjunct) kindSet {
	kinds := kindAny
	for _, conjunct := range conjuncts {
		read := conjunct.read
		if conjunct.schema != nil && declaresUnion(conjunct.schema) && !conjunct.writesRef() {
			read = admissionReaderValue.written(conjunct.schema, admissionReaderValue.nullable)
		}
		kinds &= read.kinds
	}
	return kinds
}

// bottomAt reports whether the allOf schema writes is the bottom
// (composeBottom): its conjuncts' kinds share none as the choice reads
// them (decision.bottom), and they share no null the nullable-inference
// policy reads (nullShared), which composes as the null a dialect's nullable
// adds does. nullShared reads the decision, so it is asked here, after it.
func bottomAt(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return decisionOf(loweringContext, schema).outcome == decisionComposesBottom && !nullShared(loweringContext, schema)
}

// statesEmptySet reports whether an inline conjunct states a value set with
// no member, `enum: []`, which is the closed empty Enum rather than the bottom:
// a const and an enum sharing no member state none (constEnumOverlapOf).
func statesEmptySet(conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return !conjunct.writesRef() && writesEmptyEnum(conjunct.schema)
	})
}

// emptySetApart reports whether admittedTogether, what conjuncts admit
// together, is value sets sharing no member where one is `enum: []`, which
// shares none with any set (statesEmptySet): the closed empty Enum keeping
// every set, as sets of one value type sharing none lower (sharesNoMember),
// whatever the others hold. One set alone shares no member with nothing.
func emptySetApart(admittedTogether admitted, conjuncts []conjunct) bool {
	return setsStated(conjuncts) > 1 && admittedTogether.fixed && admittedTogether.size() == 0 && statesEmptySet(conjuncts)
}

// setsStated counts the conjuncts stating a value set, a $ref's target's
// among them.
func setsStated(conjuncts []conjunct) int {
	sets := 0
	for _, conjunct := range conjuncts {
		if conjunct.read.fixed {
			sets++
		}
	}
	return sets
}

// emptyEnumBeside returns the ValueType of the closed empty Enum the conjuncts
// lower to where they share no value only for an inline `enum: []` among them:
// the others, each an inline const or enum, a $ref to a schema stating a type
// or a set, or notes, share a value, so the empty enum, within each, is the one
// fact, typed by the kinds of what they share (setsPrimitive), as
// `{type: string, enum: []}` is by its type, an inline set kept as written and
// a $ref's target left to say its own. It returns "" for any other conjuncts
// (docs/compilers/openapi.md#enum-const).
func emptyEnumBeside(conjuncts []conjunct) ir.PrimitiveKind {
	if !statesEmptySet(conjuncts) {
		return ""
	}
	rest, others := admitted{kinds: kindAny}, 0
	for _, conjunct := range conjuncts {
		switch inline := !conjunct.writesRef(); {
		case inline && declaresUnion(conjunct.schema):
			// A union's branches its own rules weigh.
			return ""
		case inline && writesEmptyEnum(conjunct.schema):
			continue
		case !inline && !conjunct.read.fixed && conjunct.read.kinds == kindAny:
			// A $ref to a schema stating no kind, one naming nothing or leading
			// round a loop among them, says nothing the empty enum lies within.
			return ""
		case !inline, conjunct.read.fixed:
			others++
		case !writesNotesOnly(conjunct.schema):
			return ""
		}
		rest = rest.and(conjunct.read)
	}
	if others == 0 || !rest.reachable() {
		return ""
	}
	return setsPrimitive(sharedKinds(rest) & rest.kinds)
}

// writesNotesOnly reports whether schema writes nothing an instance is held
// to but the allOf its statement flattens: keys that say nothing of a value
// (keySaysNothing).
func writesNotesOnly(schema *statement.Schema) bool {
	return !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		return !keySaysNothing(schema, key) && (key.Name != "allOf" || len(schema.AllOf) == 0)
	})
}

// setsPrimitive is the primitive an Enum of members of kinds takes, as
// enumMemberForm classifies a member: a string, a boolean, a number whatever
// its kind, and the top type for kinds no one primitive names.
func setsPrimitive(kinds kindSet) ir.PrimitiveKind {
	switch {
	case kinds == kindString:
		return ir.PrimitiveString
	case kinds == kindBoolean:
		return ir.PrimitiveBool
	case kinds != 0 && kinds&^kindNumber == 0:
		return ir.PrimitiveNumber
	default:
		return ir.PrimitiveAny
	}
}

// writesEmptyEnum reports whether schema writes `enum: []`.
func writesEmptyEnum(schema *statement.Schema) bool {
	return enumWritten(schema) && len(schema.Enum()) == 0
}

// pairsBottom reports whether an inline conjunct writes a const and an enum
// sharing no member that type no Enum (constEnumBottom), which the position is
// the bottom of, as that schema written flat is.
func pairsBottom(loweringContext lowering.Ctx, conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return !conjunct.writesRef() && constEnumOverlapOf(loweringContext, conjunct.schema) == constEnumBottom
	})
}

// sharesNoMember reports whether admittedTogether, what the conjuncts admit
// together, is value sets sharing no member, whose members are of one value
// type a primitive names: a list or an object types no Enum.
func sharesNoMember(admittedTogether admitted) bool {
	kinds := admittedTogether.kinds &^ kindNull
	return admittedTogether.fixed && len(admittedTogether.values) == 0 && len(admittedTogether.unionedSets) == 0 && kinds&(kindArray|kindObject) == 0 &&
		kindCount(kinds) == 1
}

// setsTypeNoEnum reports whether admittedTogether, what the conjuncts admit
// together, is value sets sharing no member that type no Enum: of lists, of
// objects or of more than one value type, where those of one a primitive names
// are the closed empty Enum of it (sharesNoMember). The position is the bottom
// (composeBottom).
func setsTypeNoEnum(admittedTogether admitted) bool {
	return admittedTogether.fixed && admittedTogether.size() == 0 && admittedTogether.kinds&^kindNull != 0 && !sharesNoMember(admittedTogether)
}

// leastSet returns the conjunct whose value set the position lowers to where
// the conjuncts' sets share no member and none lies within the others: the
// keywords beside the allOf where they state one, as competing keywords choose
// it there, else the entry whose set renders least, so no order of the
// entries decides, and nil where only a $ref's target states one.
func leastSet(conjuncts []conjunct) *conjunct {
	var least *conjunct
	var leastText string
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		if !conjunct.read.fixed || conjunct.writesRef() {
			continue
		}
		if conjunct.entry == nil {
			return conjunct
		}
		text, err := annotation.RawFromNode(conjunct.schema.Node)
		if least == nil || err == nil && string(text) < leastText {
			least, leastText = conjunct, string(text)
		}
	}
	return least
}

// pastAlone reports whether conjuncts, read past a cap, still refine: the
// choice weighs one $ref and nothing else (soleRef), so it compares no two
// readings, which is all a cap stops. What it leaves open is whether the
// conjunction admits a value, read through the target's kinds, whole past a
// cap, null aside, as within the caps
// (docs/compilers/openapi.md#allof-refinement). A use saying nothing more
// (usesOneRef) refines before it is asked.
func pastAlone(loweringContext lowering.Ctx, conjuncts []conjunct) bool {
	ref := soleRef(conjuncts)
	if ref == nil {
		return false
	}
	kinds, _ := lowersTo(loweringContext, ref.entry.schema)
	return kinds != 0
}

// notedRef returns soleRef's $ref where every other conjunct writes nothing
// past its kinds but notes and extensions (declaringPastKinds), as a cut read's
// one conjunct left is the position (cutRead), and nil otherwise.
func notedRef(conjuncts []conjunct) *conjunct {
	ref := soleRef(conjuncts)
	if ref == nil || len(declaringPastKinds(conjuncts)) != 1 {
		return nil
	}
	return ref
}

// soleRef returns the one $ref of conjuncts where every other conjunct names
// no kind and holds an instance to nothing a reading compares
// (admitsEverything), and nil where none or several are, or another conjunct
// is weighed.
func soleRef(conjuncts []conjunct) *conjunct {
	var ref *conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		isRef := conjunct.writesRef()
		switch {
		case isRef && ref == nil:
			ref = conjunct
		case isRef || conjunct.declaresKind || !conjunct.read.admitsEverything():
			return nil
		}
	}
	return ref
}

// conjunctAgreement is how the conjuncts a choice weighs relate to one
// another, for marking the $refs its principal was chosen over (markOutranked).
type conjunctAgreement uint8

const (
	// conjunctsAgree marks conjuncts sharing a value.
	conjunctsAgree conjunctAgreement = iota
	// conjunctsContradict marks conjuncts sharing no value, a principal
	// chosen for them.
	conjunctsContradict
	// conjunctsUndecided marks value sets sharing no member that leave no
	// conjunct the principal.
	conjunctsUndecided
)

// markOutranked marks in refChoiceReasons how each $ref of possiblePrincipals
// fared once principal was chosen, the conjuncts being as agreement says:
// apart where no conjunct is the principal, beaten by a $ref principal, or
// outside the value set chosen for conjuncts that contradict one another.
func markOutranked(admissionReaderValue *admissionReader, refChoiceReasons []refChoiceReason, possiblePrincipals []*conjunct, principal *conjunct, agreement conjunctAgreement) {
	for _, conjunct := range possiblePrincipals {
		switch {
		case agreement == conjunctsUndecided:
			refChoiceReasons[conjunct.entryIndex] = refApart
		case conjunct != principal && principal.writesRef():
			refChoiceReasons[conjunct.entryIndex] = refNarrowed
		case agreement == conjunctsContradict && !admissionReaderValue.within(principal.read, conjunct.read):
			refChoiceReasons[conjunct.entryIndex] = refOutsideSet
		}
	}
}

// valueSetsIntersect reports whether conjuncts, admitting admittedTogether,
// state value sets inline that share members, none lying within every other,
// and no $ref target states one or is principal: the position is then the Enum
// of the members they share, as a flat enum of them lowers
// (docs/compilers/openapi.md#allof-refinement).
func valueSetsIntersect(admissionReaderValue *admissionReader, conjuncts []conjunct, admittedTogether admitted, principal *conjunct) bool {
	if !admittedTogether.fixed || admittedTogether.size() == 0 || principal.writesRef() {
		return false
	}
	var sets []admitted
	for _, conjunct := range conjuncts {
		switch {
		case !conjunct.read.fixed:
		case conjunct.writesRef():
			return false
		default:
			sets = append(sets, conjunct.read)
		}
	}
	return len(sets) > 1 && !slices.ContainsFunc(sets, func(set admitted) bool {
		return !slices.ContainsFunc(sets, func(other admitted) bool { return !admissionReaderValue.setWithin(set, other) })
	})
}

// markNullAlone marks each of possiblePrincipals, the $ref conjuncts of schema,
// as of conjuncts admitting null alone together where principal is the entry
// writing the union schema's conjunction leaves null alone
// (unionLeavesNullAlone): the position is the null type, a use of no target.
func markNullAlone(loweringContext lowering.Ctx, schema *statement.Schema, refChoiceReasons []refChoiceReason, possiblePrincipals []*conjunct, principal *conjunct) {
	if principal.entry == nil || principal.schema != unionPrincipal(loweringContext, schema) ||
		readLoweredUnion(loweringContext, schema).besideRest != unionLeavesNullAlone {
		return
	}
	for _, conjunct := range possiblePrincipals {
		refChoiceReasons[conjunct.entryIndex] = refNullIntersection
	}
}

// chosenSetConjunct returns the conjunct stating a value set that is chosen
// before a composition: of the sets lying within every other stated, the one
// untie picks among sets alike, and nil where none states one, none lies within
// the rest, or untie chooses none. A $ref's target is no statement of the
// position's. A set its own keywords leave no value is read as the keyword
// competing keywords pick (competingSet), so it lowers alike beside the allOf
// and on an entry, `enum: []` on an entry included, the closed empty Enum the
// competing keywords choose beside the allOf.
func chosenSetConjunct(admissionReaderValue *admissionReader, schema *statement.Schema, conjuncts []conjunct) *conjunct {
	var sets []*conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		conjunctSchema := schema
		if conjunct.entry != nil {
			conjunctSchema = conjunct.entry.schema.Schema
		}
		inline := !conjunct.writesRef()
		if !inline || !enumWritten(conjunctSchema) && conjunctSchema.Const() == nil {
			continue
		}
		if !conjunct.read.reachable() {
			conjunct.read = competingSet(admissionReaderValue, conjunctSchema)
		}
		// `enum: []` beside the allOf is a set only beside another set
		// (emptySetApart); alone it is the dispatch's (competing keywords).
		besideEmpty := conjunct.entry == nil && writesEmptyEnum(conjunctSchema) && setsStated(conjuncts) > 1
		if conjunct.read.fixed && (conjunct.read.reachable() || (conjunct.entry != nil || besideEmpty) && len(conjunct.read.values) == 0) {
			sets = append(sets, conjunct)
		}
	}
	within := slices.DeleteFunc(slices.Clone(sets), func(candidate *conjunct) bool {
		return slices.ContainsFunc(sets, func(other *conjunct) bool {
			return other != candidate && !admissionReaderValue.setWithin(candidate.read, other.read)
		})
	})
	if len(within) == 0 {
		return nil
	}
	if chosen := untie(admissionReaderValue, conjuncts, within); slices.Contains(within, chosen) {
		return chosen
	}
	return nil
}

// competingSet is what the value set s writes admits read as the dispatch of
// competing keywords lowers it, its `const` before its `enum`, each alone
// (docs/compilers/openapi.md#competing-keywords).
func competingSet(admissionReaderValue *admissionReader, schema *statement.Schema) admitted {
	if constant := schema.Const(); constant != nil {
		return admissionReaderValue.valueSet(valueSetOf{schema, "const"}, []*yaml.Node{constant})
	}
	return admissionReaderValue.valueSet(valueSetOf{schema, "enum"}, schema.Enum())
}

// restKinds returns the kinds schema lowers to with every union its
// conjunction writes left out, and whether the kind-inference policy read
// them: what its own keywords (ownKinds) and its flattened entries declare,
// else claim, as the run's admission settles a statement's (settleKinds). No
// build computes the kinds of a schema less its unions, so none can return
// them; the rest of its conjunction holds them (readConjunctionRest).
func restKinds(loweringContext lowering.Ctx, schema *statement.Schema) (kindSet, bool) {
	var rest admission
	rest.firm, rest.inferredKinds = ownKinds(loweringContext, schema)
	for _, entry := range allOfEntries(loweringContext, schema, "").entries {
		entrySchema := entry.schema.Schema
		if entry.schema.Ref == nil && (declaresUnion(entrySchema) || entry.wrapper) {
			// An entry's union is the one left out, as s's own, and a
			// wrapper's own keywords are its conjunct, its entries listed apart.
			var own admission
			own.firm, own.inferredKinds = ownKinds(loweringContext, entrySchema)
			rest.conjoinKinds(&own)
			continue
		}
		rest.conjoinKinds(composedEntryAdmission(loweringContext, schema, entry.schema))
	}
	rest.settleKinds()
	return rest.kinds, rest.inferred
}

// refChoiceReasonsOf returns how each $ref conjunct fares where the position
// lowers to kinds, declared unless inferred, indexed by entry, and the
// conjuncts of those that may be the principal. The position says what it is
// where those kinds are declared, or where a conjunct names a kind, a union
// beside the allOf among them. A $ref admitting every kind beside other
// conjuncts is refConjunct read it.
func refChoiceReasonsOf(loweringContext lowering.Ctx, conjuncts []conjunct, kinds kindSet, inferred bool, entries int) ([]refChoiceReason, []*conjunct) {
	says := !inferred && kinds != everyKindButNull || slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.declaresKind })
	refChoiceReasons := make([]refChoiceReason, entries)
	var possiblePrincipals []*conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		if !conjunct.writesRef() {
			continue
		}
		refChoiceReasons[conjunct.entryIndex] = conjunct.everyKindReason
		if conjunct.everyKindReason == 0 {
			refChoiceReasons[conjunct.entryIndex] = refChoiceReasonOf(loweringContext, kinds, says, conjunct)
		}
		if refChoiceReasons[conjunct.entryIndex] == refMayBePrincipal {
			possiblePrincipals = append(possiblePrincipals, conjunct)
		}
	}
	return refChoiceReasons, possiblePrincipals
}

// refChoiceReasonOf returns how the $ref conjunct ref fares where the position
// lowers to kinds and says, or not, what it is. What the document declares
// decides first (docs/compilers/openapi.md#policies): before a kind the policy
// reads off the target's shape keywords where kinds hold one, null aside, that
// it leaves out, as the target then admits that kind whole, and before a target
// admitting every kind, which says nothing of what the position is.
func refChoiceReasonOf(loweringContext lowering.Ctx, kinds kindSet, says bool, ref *conjunct) refChoiceReason {
	target, targetInferred := lowersTo(loweringContext, ref.entry.schema)
	switch {
	case targetInferred && (kinds&^kindNull&^target != 0 || kinds&target == 0):
		return refInferredApart
	case !targetInferred && target == everyKindButNull && says:
		return refAdmitsEvery
	default:
		return refMayBePrincipal
	}
}

// readThrough returns where the $ref entry a use of the position reads on
// through is among the conjuncts: the principal where it is a $ref, else the
// one $ref written; and false where none or several are.
func readThrough(conjuncts []conjunct, principal *conjunct) (annotation.ConjunctIndex, bool) {
	if principal.writesRef() {
		return principal.entryIndex, true
	}
	var ref annotation.ConjunctIndex
	found := false
	for _, conjunct := range conjuncts {
		if !conjunct.writesRef() {
			continue
		}
		if found {
			return 0, false
		}
		ref, found = conjunct.entryIndex, true
	}
	return ref, found
}

// loweredAdmitsOf returns what the position schema, lowering to the conjunct
// principal, admits: what the node an entry lowers to admits as schema's allOf
// reads it (asLowered, composedEntryAdmission), and what the keywords beside
// the allOf admit where none is the principal.
func loweredAdmitsOf(loweringContext lowering.Ctx, schema *statement.Schema, principal *conjunct) admitted {
	if principal.entry == nil {
		return principal.read
	}
	return asLowered(composedEntryAdmission(loweringContext, schema, principal.entry.schema), principal.read)
}

// refinableEntries reports whether every entry of comp can be read as a
// conjunct of a refinement: none nests past the flattening depth or is
// `false`, and no more state something than the choice compares, a `true`
// saying nothing (conjuncts). A union on an
// entry is a conjunct admitting what its branches do (inlineConjunct).
func refinableEntries(comp allOfComposition) bool {
	if writing := slices.DeleteFunc(slices.Clone(comp.entries), func(entry allOfEntry) bool { return !stated(entry.schema.Schema) }); len(writing) > maxRefinedConjuncts {
		return false
	}
	return !slices.ContainsFunc(comp.entries, func(allOfEntryValue allOfEntry) bool {
		return allOfEntryValue.capped || allOfEntryValue.schema.Truth.ReadsFalse()
	})
}

// restKeepsLoweredUnion reports whether the union schema's conjunction chooses
// is kept by the body's node (unionBesideRest.keptByRest) rather than lowered
// at the position.
func restKeepsLoweredUnion(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return readLoweredUnion(loweringContext, schema).besideRest.keptByRest()
}

// conjuncts reads s's own keywords, then each entry of comp but a `true`,
// every union read apart, by the keywords beside it, as readLoweredUnion
// decides it: but for the union chosen alone on an inline entry,
// which that entry's conjunct holds, returned second, the principal
// (unionPrincipal). Where none is chosen, each union is a conjunct of the
// schema writing it. A wrapper's own keywords are read alone, its entries
// apart. alone marks a use of one $ref saying nothing more (usesOneRef),
// whose read is the target's.
func (reader *admissionReader) conjuncts(schema *statement.Schema, comp allOfComposition, alone bool) ([]conjunct, *conjunct) {
	out := make([]conjunct, 0, 1+len(comp.entries))
	inferredKinds := inferredConjunctKinds(reader.loweringContext, schema)
	// A union the position writes itself says what it is, as its union
	// reading lowers it there; one the body's node keeps says nothing of the
	// kind, which a conjunct writing it may.
	own := conjunct{read: reader.written(schema, reader.nullable), schema: schema, entryIndex: annotation.BesideAllOf,
		declaresKind: declaresReadKind(reader.loweringContext, schema) || writesEveryInferredKind(reader.loweringContext, schema, inferredKinds) || declaresUnion(schema) && !restKeepsLoweredUnion(reader.loweringContext, schema)}
	if nullIdiomConsumes(reader.loweringContext, schema, schema) {
		// The null is the reference's, which the policy widens (nullIdiomConsumes).
		own.read, own.declaresKind = admitted{kinds: kindAny}, false
	}
	_, lowersUnion := readConjunction(reader.loweringContext, schema).loweredUnion()
	if !lowersUnion && declaresUnion(schema) {
		// No union chosen, none is read apart: each is a conjunct.
		own.read = own.read.and(unionsIn(reader, schema))
	}
	out = append(out, own)
	holder := unionPrincipal(reader.loweringContext, schema)
	principal := -1
	for i := range comp.entries {
		entry, at := &comp.entries[i], annotation.ConjunctIndex(i)
		entrySchema := entry.schema.Schema
		switch {
		case !stated(entrySchema):
		case entry.schema.Ref != nil:
			read, neutral := reader.refConjunct(schema, entry.schema, alone)
			out = append(out, conjunct{entry: entry, entryIndex: at, read: read, schema: entrySchema, everyKindReason: neutral})
		case nullIdiomConsumes(reader.loweringContext, schema, entrySchema):
			out = append(out, conjunct{entry: entry, entryIndex: at, read: admitted{kinds: kindAny}, schema: entrySchema})
		case entrySchema == holder:
			// A union conjoined with the body's kind admits that kind alone.
			principal = len(out)
			read := inlineConjunct(reader, entrySchema)
			if kind := readLoweredUnion(reader.loweringContext, schema).kind; kind != "" {
				read = read.and(admitted{kinds: kindsOfTypeName(kind)})
			}
			out = append(out, conjunct{entry: entry, entryIndex: at, read: read, schema: entrySchema, declaresKind: true})
		case !lowersUnion:
			out = append(out, conjunct{entry: entry, entryIndex: at, read: inlineConjunct(reader, entrySchema), schema: entrySchema,
				declaresKind: declaresReadKind(reader.loweringContext, entrySchema) || writesEveryInferredKind(reader.loweringContext, entrySchema, inferredKinds)})
		default:
			out = append(out, conjunct{entry: entry, entryIndex: at, read: reader.written(entrySchema, reader.nullable), schema: entrySchema,
				declaresKind: declaresReadKind(reader.loweringContext, entrySchema) || writesEveryInferredKind(reader.loweringContext, entrySchema, inferredKinds)})
		}
	}
	if principal < 0 {
		return out, nil
	}
	return out, &out[principal]
}

// unionPrincipal returns the inline entry of schema's allOf writing the union
// its conjunction chooses where that union is the position, alone,
// leaving null alone or conjoined with the body's kind (readLoweredUnion), and
// nil where it is not, or schema writes it itself, which then lowers it beside
// its allOf (docs/compilers/openapi.md#union-beside-structure).
func unionPrincipal(loweringContext lowering.Ctx, schema *statement.Schema) *statement.Schema {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || loweredUnion.holder == schema || !unionLoweredAlone(loweringContext, schema, loweredUnion.holder) {
		return nil
	}
	return loweredUnion.holder
}

// inferredConjunctKinds returns the kinds schema lowers to, null aside, where
// the kind-inference policy read them off the claims of its conjuncts, and none
// where schema or a conjunct declares a kind.
func inferredConjunctKinds(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	if !inferred {
		return 0
	}
	return kinds &^ kindNull
}

// writesEveryInferredKind reports whether the keywords schema writes itself
// name every kind of inferredKinds, the kinds the position lowers to by the
// kind-inference policy (inferredConjunctKinds): schema then says what kind of
// value the position is, as one writing that `type` would, so `{allOf: [{items:
// X}]}` is a use of the list its entry is, as `{items: X}` is one
// (docs/compilers/openapi.md#shape-applicator).
func writesEveryInferredKind(loweringContext lowering.Ctx, schema *statement.Schema, inferredKinds kindSet) bool {
	return inferredKinds != 0 && inferredKinds&^kindsInferredFromShape(loweringContext, schema) == 0
}

// inlineConjunct is what entrySchema, an inline entry, admits as w reads it:
// its own keywords and the oneOf and anyOf it writes, whose branches name the
// kinds it admits. Its allOf is read apart, since its entries are conjuncts of
// their own.
func inlineConjunct(admissionReaderValue *admissionReader, entrySchema *statement.Schema) admitted {
	read := admissionReaderValue.written(entrySchema, admissionReaderValue.nullable)
	if declaresUnion(entrySchema) {
		read = read.and(unionsIn(admissionReaderValue, entrySchema))
	}
	return read
}

// refConjunct is what the $ref conjunct schemaStatement of position admits in
// a choice: what its target does (admissionReader.of), and every kind where
// it leads round a loop of references back to position, or, beside other
// conjuncts, alone being false, names nothing: such a $ref cuts nothing, so the
// rest decides (docs/compilers/openapi.md#allof-refinement). The second result
// is how such a $ref fares, and zero for any other.
func (reader *admissionReader) refConjunct(position *statement.Schema, schemaStatement *statement.Statement, alone bool) (admitted, refChoiceReason) {
	switch {
	case !namesReferent(reader.loweringContext, schemaStatement):
		if !alone {
			return admitted{kinds: kindAny}, refNamesNothing
		}
	case leadsBackTo(reader.loweringContext, schemaStatement, position):
		return admitted{kinds: kindAny}, refAround
	}
	return reader.of(schemaStatement), 0
}

// leadsBackTo reports whether schemaStatement's $ref, followed through each
// target that is a use of one $ref saying nothing more (oneRefOf) or a hop of
// one (hopRefOf), lands back on position: a loop of references admitting, by
// kind, what position writes alone. Each statement is followed once.
func leadsBackTo(loweringContext lowering.Ctx, schemaStatement *statement.Statement, position *statement.Schema) bool {
	seen := map[*statement.Statement]bool{}
	for target, _ := declaredOf(loweringContext, schemaStatement); target != nil && !seen[target]; target, _ = declaredOf(loweringContext, target) {
		if target.Schema == position {
			return true
		}
		seen[target] = true
		next := oneRefOf(loweringContext, target)
		if next == nil {
			next = hopRefOf(loweringContext, target)
		}
		if target = next; target == nil {
			return false
		}
	}
	return false
}

// refersBackTo reports whether schemaStatement's $ref, followed through each
// target writing a $ref, beside other keys or alone, or a hop of one
// (hopRefOf), lands back on position. It asks no target whether it is a use
// (leadsBackTo), as usesOneRef reads it. Each statement is followed once.
func refersBackTo(loweringContext lowering.Ctx, schemaStatement *statement.Statement, position *statement.Schema) bool {
	seen := map[*statement.Statement]bool{}
	for target, _ := declaredOf(loweringContext, schemaStatement); target != nil && !seen[target]; target, _ = declaredOf(loweringContext, target) {
		if target.Schema == position {
			return true
		}
		seen[target] = true
		switch hopRef := hopRefOf(loweringContext, target); {
		case target.Ref != nil:
		case target.BesideRef != nil:
			target = loweringContext.Statements().Read(target.BesideRef)
		case hopRef != nil:
			target = hopRef
		default:
			return false
		}
	}
	return false
}

// oneRefOf returns the statement of the $ref schemaStatement is a use of,
// saying nothing more: schemaStatement itself where it writes one, else the one
// $ref entry of an allOf it writes with nothing else (usesOneRef), and nil
// otherwise. It is read once a run: a chain of such uses asks it of each hop
// once per position reading the chain (leadsBackTo), and each answer walks the
// chain below its hop.
func oneRefOf(loweringContext lowering.Ctx, schemaStatement *statement.Statement) *statement.Statement {
	if schemaStatement.Ref != nil {
		return schemaStatement
	}
	return lowering.ReadOncePerRun(loweringContext, oneRefOfKey{schemaStatement}, func() *statement.Statement {
		comp := allOfEntries(loweringContext, schemaStatement.Schema, "")
		if !usesOneRef(loweringContext, schemaStatement.Schema, comp) {
			return nil
		}
		return oneQuietRef(comp)
	})
}

// oneRefOfKey keys what oneRefOf read of one statement.
type oneRefOfKey struct{ schemaStatement *statement.Statement }

// declaresReadKind reports whether schema says what kind of value its instance
// is (schemaDeclaresKind) by what the reading reads: a value set no reading
// converts says nothing (admissionReader.valueSet).
func declaresReadKind(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if writesUnreadValueSet(loweringContext, schema) {
		return writesType(schema)
	}
	return schemaDeclaresKind(schema)
}

// writesUnreadValueSet reports whether schema writes an enum or a const that
// no reading converts (memberSetOf).
func writesUnreadValueSet(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if enumWritten(schema) && memberSetOf(loweringContext, valueSetOf{schema, "enum"}, schema.Enum()).unread {
		return true
	}
	constant := schema.Const()
	return constant != nil && memberSetOf(loweringContext, valueSetOf{schema, "const"}, []*yaml.Node{constant}).unread
}

// unionsIn is what an instance of each oneOf and anyOf schema writes admits
// together, any of a union's branches, as admissionReaderValue reads them.
func unionsIn(admissionReaderValue *admissionReader, schema *statement.Schema) admitted {
	read := admitted{kinds: kindAny}
	choice := schema.ChoiceKeywords()
	for _, branches := range [][]statement.Subschema{choice.OneOf, choice.AnyOf} {
		if len(branches) > 0 {
			read = read.and(admissionReaderValue.union(branches))
		}
	}
	return read
}

// nullIdiomConjunction reports whether the nullable-inference policy reads
// schema's conjunction as one reference or null, whatever object of it writes
// the null (docs/compilers/openapi.md#nullable), by the answer's rule
// (nullConjunctionRead.widens) read from the schemas alone (idiomWidens): the
// one reference a $ref or the dynamic reference it expands.
func nullIdiomConjunction(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	schemaStatement := loweringContext.Statements().Read(schema)
	return idiomWidens(loweringContext, schemaStatement, nullExpansionOf(loweringContext, schemaStatement) != nil)
}

// idiomWidens reports whether the policy, on, reads schemaStatement's
// conjunction as one reference or null by the answer's rule
// (nullConjunctionRead.widens), read from the schemas alone: its references are
// its $refs and the expansion expands says it holds, and its other conjuncts'
// own null their value keywords (writtenNull), each read from itself, a `false`
// keeping null out and an allOf nested past the flattening depth stopping it.
// It asks no answer.
func idiomWidens(loweringContext lowering.Ctx, schemaStatement *statement.Statement, expands bool) bool {
	if !loweringContext.NullableInference.Honours() {
		return false
	}
	read := nullConjunctionRead{own: nullAnswerReadingsAlike(nullSaysNothing)}
	if expands {
		read.references++
	}
	for _, conjunctValue := range nullConjuncts(schemaStatement) {
		switch {
		case conjunctValue.Ref != nil:
			read.references++
		case conjunctValue.Truth.ReadsFalse() || stated(conjunctValue.Schema) && conjunctValue.Capped:
			return false
		case stated(conjunctValue.Schema):
			read.own = read.own.conjoin(writtenNull(loweringContext, conjunctValue.Schema))
			read.union = read.union || declaresUnion(conjunctValue.Schema)
			read.structure = read.structure || writesStructure(conjunctValue.Schema)
		}
	}
	return read.widens()
}

// nullIdiomConsumes reports whether the value keywords schema, a conjunct of
// position's conjunction, writes say nothing but the null the policy widens
// position's one reference by: the policy reads it so (nullIdiomConjunction),
// they admit null alone (declaresNullAlone), and what the reference lands on
// keeps null out. Beside a target admitting null they narrow it to null, as
// written.
func nullIdiomConsumes(loweringContext lowering.Ctx, position, schema *statement.Schema) bool {
	return nullIdiomConjunction(loweringContext, position) && declaresNullAlone(loweringContext, schema) &&
		idiomTargetForbidsNull(loweringContext, loweringContext.Statements().Read(position))
}

// idiomTargetForbidsNull reports whether what schemaStatement's one reference
// lands on, a $ref's target or the position its dynamic reference expands to,
// keeps null out as the policy reads it.
func idiomTargetForbidsNull(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	target := nullExpansionOf(loweringContext, schemaStatement)
	for _, conjunctValue := range nullConjuncts(schemaStatement) {
		if conjunctValue.Ref != nil {
			target = nullTargetOf(loweringContext, conjunctValue.Schema)
		}
	}
	return target != nil && nullAnswerReadingsOf(loweringContext, target).forbids(loweringContext)
}

// declaresNullAlone reports whether schema's own value keywords admit null and
// no other value, as the policy reads them (writesNullAlone). In a conjunction
// the policy reads as one reference or null (nullIdiomConjunction), such a
// schema says nothing but that null.
func declaresNullAlone(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return stated(schema) && (typedNull(loweringContext, schema).underInference == nullAdmittedByReference || nullableTrue(schema)) &&
		writesNullAlone(loweringContext, schema)
}

// schemaDeclaresKind reports whether schema writes what kind of value it
// admits.
func schemaDeclaresKind(schema *statement.Schema) bool {
	return writesType(schema) || enumWritten(schema) || schema.Const() != nil
}

// disjoint reports whether the conjuncts share no value. Where one writes a
// union or states a value set, a null they all admit is no value a type is
// left to describe, unless a conjunct admits nothing else; any other
// conjuncts admitting null alone together are the null type, decided before
// (intersectionIsNullAlone). Such an allOf stays a composition, and
// docs/compilers/openapi.md#allof-refinement says which report each
// contradiction gets.
func disjoint(admittedTogether admitted, conjuncts []conjunct) bool {
	if !admittedTogether.reachable() {
		return true
	}
	if admittedTogether.kinds != kindNull {
		return false
	}
	return !slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.read.kinds == kindNull })
}
