// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// maxRefinedConjuncts bounds the conjuncts one choice compares, every pair of
// them: an allOf past it stays a composition, which loses nothing.
const maxRefinedConjuncts = 64

// refinement is an allOf whose kinds are not an object alone: one use of the
// conjunct that decides it, its principal, rather than a composition
// (docs/compilers/openapi.md#allof-refinement).
type refinement struct {
	// principal is the entry the position is a use of, nil where the keywords
	// written beside the allOf decide it or nothing does.
	principal *allOfEntry
	// ref is the $ref entry a use reads on through: the principal where it is
	// one, else the one $ref written, nil where none or several are.
	ref  *allOfEntry
	comp allOfComposition
	// admittedTogether is what the conjuncts admit together.
	admittedTogether admitted
	// loweredAdmits is what the position lowers to admits, which decides what a
	// keyword left unread loses.
	loweredAdmits admitted
	// besideRef is how a format or content keyword written beside the one
	// $ref to a scalar reads (besideRefOf), the zero reading for none.
	besideRef keywordBesideRef
	// refChoiceReasons is how each entry of comp fared in the choice, by index: a
	// $ref the position's kinds outvoted, or one another conjunct was chosen over.
	refChoiceReasons []refChoiceReason
	// cutBy names the bound that cut the read of a refinement choosing no
	// entry, and kindsNamed marks such a refinement, whose position is what
	// its kinds name, objects and arrays among them.
	cutBy string
	// emptyEnumType types the `enum: []` chosen beside consts sharing a
	// value, by what they share (emptyEnumBeside), "" for no such choice.
	emptyEnumType ir.PrimitiveKind
	// contradicts marks conjuncts sharing no value: a value set was chosen
	// before the composition they would otherwise lower to, or, for value sets
	// sharing no member, no conjunct was (decideRefinement).
	contradicts bool
	kindsNamed  bool
	// sharesNoMember marks value sets the read shows share no member, of one
	// value type: the node is the closed empty Enum of that type (lowerEnum).
	sharesNoMember bool
	// setsIntersect marks value sets that share members, none lying within every
	// other: the node is the Enum of what they share, as a flat enum of
	// those members lowers, every set kept (valueSetsIntersect).
	setsIntersect bool
	// unionPrincipal marks a principal writing the union the position is
	// (unionPrincipal), which no value set it writes beside it decides.
	unionPrincipal bool
}

// principalIs reports whether entry is the entry the position lowers
// from: its schema at its pointer, as an entry writing a $ref beside other
// keys is two entries at one pointer.
func (r refinement) principalIs(entry allOfEntry) bool {
	return r.principal != nil && r.principal.pointer == entry.pointer && r.principal.schema == entry.schema
}

// refChoiceReason is how a $ref conjunct fared in the choice of a principal.
type refChoiceReason uint8

const (
	// refMayBePrincipal is the zero value: a $ref that could be the principal,
	// and is, or is passed over for a value set.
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
	// refDisjoint marks one of conjuncts whose value sets share no member, of
	// which none is the principal (decideRefinement).
	refDisjoint
	// refUnresolved marks one landing on no schema, which admits every kind
	// and cuts nothing beside it (refConjunct).
	refUnresolved
	// refCyclic marks one leading round a loop of references back to the
	// position: it admits every kind there, so the other conjuncts decide
	// (refConjunct).
	refCyclic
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
	// where the conjunct is among the conjuncts: unmodeled.BesideAllOf for
	// those keywords, else its entry's index among the composition's entries.
	entry      *allOfEntry
	entryIndex unmodeled.ConjunctIndex
	read       admitted
	// schema writes the conjunct's keywords: the entry's, or the position's
	// for the keywords beside the allOf.
	schema *schemaast.Schema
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
	schema *schemaast.Schema
}

// refinementDecision is what a position's allOf readers share wherever the
// schema is written: refinementOf fills in the composition, principal and ref
// at the pointer asked. Each concrete variant carries only the fields its
// outcome defines (GitHub #2426); moving these conjunction readings into a
// package of their own is tracked in GitHub #2423.
type refinementDecision interface {
	refinementDecision()
}

// composedDecision composes the conjuncts rather than refining them. apart
// holds what each conjunct states where the choice found they share no value;
// inferred marks a composition whose kinds the kind-inference policy read off
// its conjuncts (conjunctionKinds).
type composedDecision struct {
	apart    []string
	inferred bool
}

// composedBottomDecision composes conjuncts whose kinds share none as the
// choice reads them, which bottomAt reads with the null the policy adds: the
// closed Model with no member keeping each (composeBottom).
type composedBottomDecision struct {
	apart []string
}

// refinedDecision refines: the position is a use of one conjunct, or of what
// the keywords beside the allOf say. principal is nil when a bound cut chose
// no entry; ref is nil when a use reads through no $ref entry.
type refinedDecision struct {
	refinement refinement
	apart      []string
	principal  *unmodeled.ConjunctIndex
	ref        *unmodeled.ConjunctIndex
}

// refinedKeepingAllOfWholeDecision refines an allOf nesting past the
// flattening depth: the position is the top type keeping the allOf whole
// (entriesCut).
type refinedKeepingAllOfWholeDecision struct {
	refinement refinement
}

// refinedNullIntersectionDecision refines conjuncts admitting null alone
// together: the position is the node `{type: 'null'}` lowers to
// (nullIntersectionDecision).
type refinedNullIntersectionDecision struct {
	refinement refinement
}

func (composedDecision) refinementDecision()                 {}
func (composedBottomDecision) refinementDecision()           {}
func (refinedDecision) refinementDecision()                  {}
func (refinedKeepingAllOfWholeDecision) refinementDecision() {}
func (refinedNullIntersectionDecision) refinementDecision()  {}

// decisionRefines returns the refinement of d and true when d refines rather
// than composes.
func decisionRefines(decision refinementDecision) (refinement, bool) {
	switch decided := decision.(type) {
	case refinedDecision:
		return decided.refinement, true
	case refinedKeepingAllOfWholeDecision:
		return decided.refinement, true
	case refinedNullIntersectionDecision:
		return decided.refinement, true
	case composedDecision, composedBottomDecision:
	default:
	}
	return refinement{}, false
}

// decisionPrincipal returns where the principal is among the conjuncts, and
// false where the decision chooses none.
func decisionPrincipal(decision refinementDecision) (unmodeled.ConjunctIndex, bool) {
	switch decided := decision.(type) {
	case refinedDecision:
		if decided.principal != nil {
			return *decided.principal, true
		}
	case composedDecision, composedBottomDecision, refinedKeepingAllOfWholeDecision, refinedNullIntersectionDecision:
	default:
	}
	return 0, false
}

// decisionRef returns where the $ref entry a use of the position reads on
// through is among the conjuncts, and false where none is (readThrough).
func decisionRef(decision refinementDecision) (unmodeled.ConjunctIndex, bool) {
	switch decided := decision.(type) {
	case refinedDecision:
		if decided.ref != nil {
			return *decided.ref, true
		}
	case composedDecision, composedBottomDecision, refinedKeepingAllOfWholeDecision, refinedNullIntersectionDecision:
	default:
	}
	return 0, false
}

// decisionApart returns what each conjunct states where the choice found they
// share no value, or nil otherwise.
func decisionApart(decision refinementDecision) []string {
	switch decided := decision.(type) {
	case composedDecision:
		return decided.apart
	case composedBottomDecision:
		return decided.apart
	case refinedDecision:
		return decided.apart
	case refinedKeepingAllOfWholeDecision, refinedNullIntersectionDecision:
	default:
	}
	return nil
}

// decisionCutBy returns the bound name that cut a refined decision's read, or
// empty when no bound cut it.
func decisionCutBy(decision refinementDecision) string {
	switch decided := decision.(type) {
	case refinedDecision:
		return decided.refinement.cutBy
	case composedDecision, composedBottomDecision, refinedKeepingAllOfWholeDecision, refinedNullIntersectionDecision:
	default:
	}
	return ""
}

// namedEntry returns the flattened entry index of the conjunct at, false where
// named is false or at is unmodeled.BesideAllOf: a principal the keywords
// beside the allOf are reads as choosing no entry.
func namedEntry(at unmodeled.ConjunctIndex, named bool) (int, bool) {
	if !named {
		return 0, false
	}
	return at.Entry()
}

// refinementOf decides whether schema, written at pointer, refines rather than
// composes (docs/compilers/openapi.md#allof-refinement). It reads the source and
// the bindings, never the registry, so a decision turns on no lowering order, and
// the many readers of a schema share one reading wherever it is written.
func refinementOf(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (refinement, bool) {
	decision := decisionOf(loweringContext, schema)
	refined, refines := decisionRefines(decision)
	if !refines {
		return refinement{}, false
	}
	refined.comp = allOfEntries(loweringContext, schema, pointer)
	if i, isEntry := namedEntry(decisionPrincipal(decision)); isEntry {
		refined.principal = &refined.comp.entries[i]
	}
	if i, isEntry := namedEntry(decisionRef(decision)); isEntry {
		refined.ref = &refined.comp.entries[i]
	}
	refined.unionPrincipal = refined.principal != nil && refined.principal.schema.Schema == unionPrincipal(loweringContext, schema)
	return refined, true
}

// decisionOf returns the decision on schema, read once a run, and
// composedDecision{} where its allOf may not refine.
func decisionOf(loweringContext schemactx.Context, schema *schemaast.Schema) refinementDecision {
	if !writesConjuncts(schema) || expandsInPlace(loweringContext, schema) {
		return composedDecision{}
	}
	return schemactx.Memoize(loweringContext, refinementDecisionKey{schema}, func() refinementDecision { return decideRefinement(loweringContext, schema) })
}

// usesOneRef reports whether schema, whose flattened conjuncts are comp, is a
// use of one $ref saying nothing of its target, so it is the reference, as the
// $ref alone is (docs/compilers/openapi.md#allof-classification). Where a
// carrier holds the position, what binds the use says nothing of the target.
func usesOneRef(loweringContext schemactx.Context, schema *schemaast.Schema, entries []allOfEntry) bool {
	ref := oneQuietRef(entries)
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
	quiet := func(statementSchema *schemaast.Schema, restated bool) bool {
		beside := besideOneRef{refKinds: refKinds, restatesProperties: restated, nullableDeclares: nullableDeclares(loweringContext, statementSchema, widened)}
		return holdsNothing(statementSchema, beside) || carried && bindsUseOnly(loweringContext, statementSchema, beside)
	}
	for _, entry := range entries {
		if entry.schema.Ref == nil && !quiet(entry.schema.Schema, restatesReferentProperties(loweringContext, ref, entry.schema.Schema)) {
			return false
		}
	}
	return quiet(schema, restatesReferentProperties(loweringContext, ref, schema))
}

// oneQuietRef returns the statement of entries' one $ref entry, and nil where
// it writes none or several, or one writing something read beside its $ref, as
// an entry read whole may (schemaast.ReadBeside).
func oneQuietRef(entries []allOfEntry) *schemaast.NormalizedSchema {
	var ref *schemaast.NormalizedSchema
	for _, entry := range entries {
		if entry.schema.Ref == nil {
			continue
		}
		if ref != nil || slices.ContainsFunc(entry.schema.Keys, func(key schemaast.Key) bool {
			return schemaast.ReadBeside(key, entry.schema.Ref.Keyword)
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
func declaredKinds(loweringContext schemactx.Context, ref *schemaast.NormalizedSchema) kindSet {
	kinds, inferred := lowersTo(loweringContext, ref)
	if inferred {
		return 0
	}
	return kinds &^ kindNull
}

// besideOneRef is how a conjunct of a use of one $ref is read beside it:
// refKinds, the kinds its referent declares, and whether its `properties`
// restate the referent's and its `nullable` says something of the instance.
type besideOneRef struct {
	refKinds           kindSet
	restatesProperties bool
	nullableDeclares   bool
}

// declaresBeside reports whether key, which schema writes, says something of
// the instance beside the $ref, as b reads it.
func (b besideOneRef) declaresBeside(schema *schemaast.Schema, key schemaast.Key) bool {
	switch {
	case key.Name == "allOf" && len(schema.AllOf) > 0, !schemaast.ReadBeside(key, ""):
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

// bindsUseOnly reports whether every key schema writes that says something
// beside the $ref binds the use, which a carrier holds and a node cannot
// (docs/compilers/openapi.md#use-bound-annotations), a `nullable: true` the
// policy reads as widening the reference among them
// (docs/compilers/openapi.md#nullable).
func bindsUseOnly(loweringContext schemactx.Context, schema *schemaast.Schema, beside besideOneRef) bool {
	beside.nullableDeclares = !loweringContext.NullableInference.Enabled() || !nullableTrue(schema)
	return schema.Form == schemaast.FormObject && !slices.ContainsFunc(schema.Keys, func(key schemaast.Key) bool {
		return !slices.Contains(useBoundKeywords, key.Name) && beside.declaresBeside(schema, key)
	})
}

// typeNamesOnly reports whether schema's `type` names exactly kinds, what a
// $ref's referent declares, so it narrows nothing the $ref admits. Null, an
// inferred kind and a word no dialect defines are never among kinds, so a type
// naming one says something of its own.
func typeNamesOnly(schema *schemaast.Schema, kinds kindSet) bool {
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

// carriedAt reports whether a carrier, a listed property or a parameter's or
// header's schema, holds the position the bindings place schema at. It reads
// the placement, never the lowering reaching schema, so every reader of
// schema's decision reads one answer.
func carriedAt(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	at, placed := siteOf(schema)
	if !placed {
		return false
	}
	pointer := at.Pointer
	if pointer.Parent().LastToken() == "properties" {
		owner := loweringContext.Statements().At(reftable.DocumentPointer{Doc: at.Doc, Pointer: pointer.Parent().Parent()})
		return owner.Form == schemaast.FormObject && slices.ContainsFunc(owner.ObjectKeywords().Properties, func(sub schemaast.Subschema) bool {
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
// (docs/compilers/openapi.md#null-schema), or a schema object none of whose
// keys declares something beside the $ref. It is no keySaysNothing: a $id
// bounds no instance, yet the node holds it.
func holdsNothing(schema *schemaast.Schema, beside besideOneRef) bool {
	if schema.Form == schemaast.FormTrue || schema.Form == schemaast.FormAbsent {
		return true
	}
	return schema.Form == schemaast.FormObject && !slices.ContainsFunc(schema.Keys, func(key schemaast.Key) bool {
		return beside.declaresBeside(schema, key)
	})
}

// nullableDeclares reports whether the `nullable` schema writes states
// something of the instance (docs/compilers/openapi.md#nullable). A value but
// `true` its dialect reads says nothing; a `true` the nullable-inference
// policy reads says something only where widened marks the conjunction
// widened by it; any other, kept verbatim or a conjunct of its own, does.
func nullableDeclares(loweringContext schemactx.Context, schema *schemaast.Schema, widened bool) bool {
	honours := loweringContext.NullableInference.Enabled()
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

// decideBeforeIntersecting returns the decision on schema taken before what
// its conjuncts admit together is read, and false where none is.
func decideBeforeIntersecting(loweringContext schemactx.Context, schema *schemaast.Schema, entryCount int, conjuncts []conjunct,
	incomplete, membersExhausted, one bool,
) (refinementDecision, bool) {
	if decision, ok := besideRefDecision(loweringContext, schema, entryCount, conjuncts); ok {
		return decision, true
	}
	if !one && incomplete && !pastAlone(loweringContext, conjuncts) {
		return cutRead(loweringContext, schema, conjuncts, entryCount, budgetCut(membersExhausted)), true
	}
	return nil, false
}

// decideRefinement reads what refinementOf remembers: conjuncts sharing no
// value, or admitting an object alone, null aside, compose unless a value set
// is chosen first (docs/compilers/openapi.md#competing-keywords), and anything
// else uses its principal.
func decideRefinement(loweringContext schemactx.Context, schema *schemaast.Schema) refinementDecision {
	comp := allOfEntries(loweringContext, schema, "")
	one := usesOneRef(loweringContext, schema, comp.entries)
	if !refinableEntries(comp.entries) {
		return entriesCut(loweringContext, schema, comp.entries, one)
	}
	if unionIsComposed(readLoweredUnion(loweringContext, schema).besideRest, composedSplitByKind) {
		// The rest is split across the union's branches by kind, each
		// variant composing what it takes of it (docs/compilers/openapi.md#union-beside-structure).
		return composedDecision{}
	}
	admissionReader := newAdmissionReader(loweringContext)
	// The decision is remembered by schema alone, so it reads schema's own
	// dialect, and the null the nullable-inference policy reads, which the
	// readers after the choice share.
	admissionReader.nullable = definesNullableFor(loweringContext, schema) || loweringContext.NullableInference.Enabled()
	chooser := conjunctChooser{reader: &admissionReader}
	conjuncts, principal := chooser.conjuncts(schema, comp.entries, one)
	if early, decided := decideBeforeIntersecting(loweringContext, schema, len(comp.entries), conjuncts, admissionReader.incomplete(), admissionReader.members.Exhausted(), one); decided {
		return early
	}
	admittedTogether := conjuncts[0].read
	for _, conjunct := range conjuncts[1:] {
		admittedTogether = admittedTogether.and(conjunct.read)
	}
	kinds, inferred := positionKinds(loweringContext, schema, admittedTogether.kinds, conjuncts)
	// A use of one target (usesOneRef), or a union no branch of which lives,
	// which the reading puts aside, decides otherwise.
	if _, leavesNoBranch := readLoweredUnion(loweringContext, schema).besideRest.(unionLeavesNoBranch); !one && !leavesNoBranch && intersectionIsNullAlone(loweringContext, admissionReader.of, schema, admittedTogether.fixed, admittedTogether.kinds, conjuncts) {
		return nullIntersectionDecision(loweringContext, conjuncts, admittedTogether, kinds, inferred, len(comp.entries))
	}
	emptyEnumType := emptyEnumBeside(conjuncts)
	contradicts := !one && principal == nil && emptyEnumType == "" && disjoint(admittedTogether.reachable(), admittedTogether.kinds, conjuncts)
	if ref := notedRef(conjuncts); contradicts && ref != nil {
		// One reference with notes beside it is the reference, whatever its
		// target admits, which the target reports.
		principal, contradicts = ref, false
	}
	apart := contradicts && admittedTogether.fixed && admittedTogether.kinds&^kindNull != 0 && kinds != kindObject
	var names []string
	if contradicts {
		names = apartNames(loweringContext, schema, comp.pointer, comp.entries, conjuncts, admittedTogether.reachable(), emptySetApart(admittedTogether.fixed, admittedTogether.size(), conjuncts))
	}
	read := refinementInputs{schema: schema, comp: comp, conjuncts: conjuncts, admittedTogether: admittedTogether, kinds: kinds, inferred: inferred,
		one: one, contradicts: contradicts, apart: apart, names: names, emptyEnumType: emptyEnumType}
	if principal == nil && (contradicts || kinds == kindObject && !one) {
		chosen, settled, done := read.composing(loweringContext, chooser)
		if done {
			return settled
		}
		principal = chosen
	}
	return read.choosePrincipal(loweringContext, chooser, principal)
}

// positionKinds is the kinds the position of schema lowers to: beside a union
// its conjunction chooses, the rest's outside the union, else the union's
// where the rest names none.
func positionKinds(loweringContext schemactx.Context, schema *schemaast.Schema, admittedKinds kindSet, conjuncts []conjunct) (kindSet, bool) {
	kinds, inferred := conjunctionKinds(loweringContext, schema, admittedKinds, conjuncts)
	if _, lowersUnion := readConjunction(loweringContext, schema).loweredUnion(); !lowersUnion {
		return kinds, inferred
	}
	if rest := readConjunctionRest(loweringContext, schema); rest.ownKinds&^kindNull != everyKindButNull || kinds&^kindNull == 0 {
		return rest.ownKinds, rest.ownInferred
	}
	return kinds, inferred
}

// intersectionIsNullAlone reports whether the conjuncts of schema admit null
// alone together, where no chosen union handles it and no individual conjunct
// already lowers to null alone: the null type, which no conjunct contradicts
// and no Model composes (docs/compilers/openapi.md#allof-refinement). When
// unchosen unions appear (e.g. two anyOfs or two oneOfs), any oneOf with two
// or more branches admitting null refuses null and returns false.
func intersectionIsNullAlone(loweringContext schemactx.Context, admitsOf func(*schemaast.NormalizedSchema) admitted, schema *schemaast.Schema,
	fixed bool, kinds kindSet, conjuncts []conjunct,
) bool {
	if fixed || kinds != kindNull {
		return false
	}
	conjunctionRead := readConjunction(loweringContext, schema)
	if _, lowersUnion := conjunctionRead.loweredUnion(); lowersUnion {
		return false
	}
	if slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return conjunct.read.kinds == kindNull &&
			(conjunct.writesRef() || !declaresUnion(conjunct.schema) || schemaDeclaresKind(conjunct.schema))
	}) {
		return false
	}
	return !slices.ContainsFunc(conjunctionRead.unions, func(union conjunctionUnion) bool {
		return union.keyword.Exclusive() && oneOfAdmitsNullTwice(loweringContext, admitsOf, union.branches())
	})
}

// oneOfAdmitsNullTwice reports whether two or more branches of an exclusive
// union admit null, in which case the oneOf refuses null.
func oneOfAdmitsNullTwice(loweringContext schemactx.Context, admitsOf func(*schemaast.NormalizedSchema) admitted, branches []schemaast.Subschema) bool {
	admitting := 0
	for _, branch := range branches {
		if admitsOf(loweringContext.Statements().Subschema(branch)).kinds&kindNull != 0 {
			admitting++
			if admitting > 1 {
				return true
			}
		}
	}
	return false
}

// nullIntersectionDecision is the decision on conjuncts whose intersection is
// null alone: a refinement choosing no entry, lowering to the node of null.
func nullIntersectionDecision(loweringContext schemactx.Context, conjuncts []conjunct, admittedTogether admitted, kinds kindSet, inferred bool, entries int) refinementDecision {
	refChoiceReasons, possiblePrincipals := refChoiceReasonsOf(loweringContext, conjuncts, kinds, inferred, entries)
	for _, conjunct := range possiblePrincipals {
		entryOffset, _ := conjunct.entryIndex.Entry()
		refChoiceReasons[entryOffset] = refNullIntersection
	}
	return refinedNullIntersectionDecision{
		refinement: refinement{refChoiceReasons: refChoiceReasons, admittedTogether: admittedTogether, loweredAdmits: admittedTogether},
	}
}

// composing returns the value set read chooses where its conjuncts would
// otherwise compose, and, with done, the decision where the read settles
// there instead: a bottom or the composition.
func (read refinementInputs) composing(loweringContext schemactx.Context, chooser conjunctChooser) (*conjunct, refinementDecision, bool) {
	emptySet := statesEmptySet(read.conjuncts)
	if read.contradicts && !emptySet && (setsTypeNoEnum(read.admittedTogether.fixed, read.admittedTogether.size(), read.admittedTogether.kinds) || pairsBottom(loweringContext, read.conjuncts)) {
		return nil, composedBottomDecision{apart: apartNames(loweringContext, read.schema, read.comp.pointer, read.comp.entries, read.conjuncts, read.admittedTogether.reachable(), true)}, true
	}
	principal := chooser.chosenSetConjunct(read.schema, read.conjuncts)
	if principal != nil || read.apart {
		return principal, nil, false
	}
	if read.contradicts && chooser.restKinds(read.conjuncts) == 0 && !emptySet {
		return nil, composedBottomDecision{apart: read.names}, true
	}
	return nil, composedDecision{apart: read.names, inferred: read.inferred}, true
}

// refinementInputs is what decideRefinement read of a position before it
// chooses the conjunct the position lowers from: its composition and conjuncts,
// what they admit together and lower to, and how they contradict one another.
type refinementInputs struct {
	schema                            *schemaast.Schema
	comp                              allOfComposition
	conjuncts                         []conjunct
	admittedTogether                  admitted
	names                             []string
	emptyEnumType                     ir.PrimitiveKind
	kinds                             kindSet
	inferred, one, contradicts, apart bool
}

// choosePrincipal returns the refinement read decides, principal being the
// conjunct an earlier step chose, nil for none. A read the choice cuts short
// is decided by what the conjuncts say.
func (read refinementInputs) choosePrincipal(loweringContext schemactx.Context, chooser conjunctChooser, principal *conjunct) refinementDecision {
	conjuncts := read.conjuncts
	refChoiceReasons, possiblePrincipals := refChoiceReasonsOf(loweringContext, conjuncts, read.kinds, read.inferred, len(read.comp.entries))
	undecided, empty := principal == nil && read.apart, read.contradicts && (sharesNoMember(read.admittedTogether.fixed, read.admittedTogether.size(), read.admittedTogether.kinds) || emptySetApart(read.admittedTogether.fixed, read.admittedTogether.size(), conjuncts))
	switch {
	case undecided && empty && leastSet(conjuncts) != nil:
		principal, undecided = leastSet(conjuncts), false
	case undecided:
		principal = &conjuncts[0]
	case principal == nil:
		// Conjuncts intersecting in null alone are the null type the one saying so
		// is, whatever a $ref beside it admits besides.
		var nullAlone bool
		if principal, nullAlone = nullAloneConjunct(conjuncts, read.admittedTogether.reachable(), read.admittedTogether.kinds); !nullAlone {
			principal = chooser.chooseConjunctToLowerFrom(conjuncts, possiblePrincipals)
		}
	}
	setsIntersect := !read.contradicts && chooser.valueSetsIntersect(conjuncts, read.admittedTogether, principal)
	if setsIntersect {
		// The members the sets share appear in the order the least of them
		// writes, so no order of the conjuncts decides it.
		principal = leastSet(conjuncts)
	}
	refined := refinement{refChoiceReasons: refChoiceReasons, admittedTogether: read.admittedTogether, loweredAdmits: loweredAdmitsOf(loweringContext, read.schema, principal),
		contradicts: read.contradicts, sharesNoMember: empty, emptyEnumType: read.emptyEnumType, setsIntersect: setsIntersect}
	refAt, readsThrough := readThrough(conjuncts, principal)
	agreement := conjunctsAgree
	switch {
	case undecided:
		agreement = conjunctsUndecided
	case read.contradicts:
		agreement = conjunctsContradict
	}
	chooser.markOutranked(refined.refChoiceReasons, possiblePrincipals, principal, agreement)
	markNullAlone(loweringContext, read.schema, refined.refChoiceReasons, possiblePrincipals, principal)
	if chooser.reader.incomplete() && !read.one && !pastAlone(loweringContext, conjuncts) {
		return cutRead(loweringContext, read.schema, conjuncts, len(read.comp.entries), budgetCut(chooser.reader.members.Exhausted()))
	}
	out := refinedDecision{refinement: refined, apart: read.names, principal: new(principal.entryIndex)}
	if readsThrough {
		out.ref = new(refAt)
	}
	return out
}

// nullAloneConjunct returns, where what conjuncts admit together is reachable
// and null alone, the first of them whose own read admits null alone, and
// false where none does.
func nullAloneConjunct(conjuncts []conjunct, admittedReachable bool, admittedKinds kindSet) (*conjunct, bool) {
	if admittedReachable && admittedKinds == kindNull {
		for i := range conjuncts {
			if conjunct := &conjuncts[i]; conjunct.read.reachable() && conjunct.read.kinds == kindNull {
				return conjunct, true
			}
		}
	}
	return nil, false
}

// conjunctionKinds returns the kinds schema lowers to, null aside, and whether
// the kind-inference policy read them. Beside a conjunct admitting every kind,
// a loop or a $ref naming nothing, they are what the others declare or the
// policy reads off them, as for schema without it.
func conjunctionKinds(loweringContext schemactx.Context, schema *schemaast.Schema, admittedKinds kindSet, conjuncts []conjunct) (kindSet, bool) {
	schemaStatement := loweringContext.Statements().Read(schema)
	kinds, inferred := lowersTo(loweringContext, schemaStatement)
	if !slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.everyKindReason != 0 }) {
		return kinds, inferred
	}
	if declared := admittedKinds &^ kindNull; declared != everyKindButNull {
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

// restKinds returns the kinds conjuncts admit together outside every union,
// null among them: where they share none, the position is the bottom.
func (chooser conjunctChooser) restKinds(conjuncts []conjunct) kindSet {
	kinds := kindAny
	for _, conjunct := range conjuncts {
		read := conjunct.read
		if conjunct.schema != nil && declaresUnion(conjunct.schema) && !conjunct.writesRef() {
			read = chooser.reader.written(conjunct.schema, chooser.reader.nullable)
		}
		kinds &= read.kinds
	}
	return kinds
}

// bottomAt reports whether the allOf schema writes is the bottom: its
// conjuncts share no kind, nor a null the nullable-inference policy reads.
// That null answer reads the decision, so it is asked here, after it.
func bottomAt(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	_, isBottom := decisionOf(loweringContext, schema).(composedBottomDecision)
	return isBottom && !nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).mayAdmit(loweringContext)
}

// statesEmptySet reports whether an inline conjunct states a value set with
// no member, `enum: []`, which is the closed empty Enum rather than the bottom:
// a const and an enum sharing no member state none (constEnumOverlapOf).
func statesEmptySet(conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return !conjunct.writesRef() && writesEmptyEnum(conjunct.schema)
	})
}

// emptySetApart reports whether conjuncts state several value sets, one of
// them `enum: []`, so they share no member: the closed empty Enum keeping
// every set, whatever the others hold.
func emptySetApart(fixed bool, setSize int, conjuncts []conjunct) bool {
	return setsStated(conjuncts) > 1 && fixed && setSize == 0 && statesEmptySet(conjuncts)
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

// emptyEnumBeside returns the ValueType of the closed empty Enum conjuncts
// lower to where only an inline `enum: []` among them leaves no shared value:
// typed by the kinds the others share, as `{type: string, enum: []}` is by its
// type (docs/compilers/openapi.md#enum-const). It returns "" otherwise.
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
func writesNotesOnly(schema *schemaast.Schema) bool {
	return !slices.ContainsFunc(schema.Keys, func(key schemaast.Key) bool {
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
func writesEmptyEnum(schema *schemaast.Schema) bool {
	return enumWritten(schema) && len(schema.Enum()) == 0
}

// pairsBottom reports whether an inline conjunct writes a const and an enum
// sharing no member that type no Enum (constEnumBottom), which the position is
// the bottom of, as that schema written flat is.
func pairsBottom(loweringContext schemactx.Context, conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool {
		return !conjunct.writesRef() && constEnumOverlapOf(loweringContext, conjunct.schema) == constEnumBottom
	})
}

// sharesNoMember reports whether what the conjuncts admit together is value
// sets sharing no member, whose members are of one value type a primitive
// names: a list or an object types no Enum.
func sharesNoMember(fixed bool, setSize int, admittedKinds kindSet) bool {
	kinds := admittedKinds &^ kindNull
	return fixed && setSize == 0 && kinds&(kindArray|kindObject) == 0 &&
		kindCount(kinds) == 1
}

// setsTypeNoEnum reports whether what the conjuncts admit together is value
// sets sharing no member that type no Enum, being lists, objects or of several
// value types: the position is then the bottom.
func setsTypeNoEnum(fixed bool, setSize int, admittedKinds kindSet) bool {
	return fixed && setSize == 0 && admittedKinds&^kindNull != 0 && !sharesNoMember(fixed, setSize, admittedKinds)
}

// leastSet returns the conjunct whose value set the position lowers to where
// the sets share no member and none lies within the others: the keywords
// beside the allOf, as competing keywords choose there, else the entry whose
// set renders least, so no order decides; nil where only a $ref states one.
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
		text, err := unmodeled.RawFromNode(conjunct.schema.Node)
		if least == nil || err == nil && string(text) < leastText {
			least, leastText = conjunct, string(text)
		}
	}
	return least
}

// pastAlone reports whether conjuncts, read past a cap, still refine: the
// choice weighs one $ref to a target of some kind and nothing else, so it
// compares no two readings, which is all a cap stops
// (docs/compilers/openapi.md#allof-refinement).
func pastAlone(loweringContext schemactx.Context, conjuncts []conjunct) bool {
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

// soleRef returns the one $ref of conjuncts where every other names no kind
// and admits everything, nil otherwise.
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
	conjunctsAgree conjunctAgreement = iota + 1
	// conjunctsContradict marks conjuncts sharing no value, a principal
	// chosen for them.
	conjunctsContradict
	// conjunctsUndecided marks value sets sharing no member that leave no
	// conjunct the principal.
	conjunctsUndecided
)

// markOutranked marks in refChoiceReasons how each $ref of possiblePrincipals
// fared once principal was chosen.
func (chooser conjunctChooser) markOutranked(refChoiceReasons []refChoiceReason, possiblePrincipals []*conjunct, principal *conjunct, agreement conjunctAgreement) {
	for _, conjunct := range possiblePrincipals {
		entryOffset, _ := conjunct.entryIndex.Entry()
		switch {
		case agreement == conjunctsUndecided:
			refChoiceReasons[entryOffset] = refDisjoint
		case conjunct != principal && principal.writesRef():
			refChoiceReasons[entryOffset] = refNarrowed
		case agreement == conjunctsContradict && !chooser.reader.within(principal.read, conjunct.read):
			refChoiceReasons[entryOffset] = refOutsideSet
		}
	}
}

// valueSetsIntersect reports whether conjuncts state inline value sets that
// share members, none within every other, and no $ref states one or is
// principal: the position is then the Enum of what they share, as a flat enum
// lowers (docs/compilers/openapi.md#allof-refinement).
func (chooser conjunctChooser) valueSetsIntersect(conjuncts []conjunct, admittedTogether admitted, principal *conjunct) bool {
	if admittedTogether.size() == 0 || principal.writesRef() {
		// Sets sharing no member contradict, which decideRefinement reads
		// before asking; none is left here but no set or an `enum: []`, which
		// lies within every other.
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
		return !slices.ContainsFunc(sets, func(other admitted) bool { return !chooser.reader.setWithin(set, other) })
	})
}

// markNullAlone marks each of possiblePrincipals refNullIntersection where
// principal writes the union schema's conjunction leaves null alone: the
// position is the null type, a use of no target.
func markNullAlone(loweringContext schemactx.Context, schema *schemaast.Schema, refChoiceReasons []refChoiceReason, possiblePrincipals []*conjunct, principal *conjunct) {
	_, leavesNull := readLoweredUnion(loweringContext, schema).besideRest.(unionLeavesNullAlone)
	if principal.entry == nil || principal.schema != unionPrincipal(loweringContext, schema) || !leavesNull {
		return
	}
	for _, conjunct := range possiblePrincipals {
		entryOffset, _ := conjunct.entryIndex.Entry()
		refChoiceReasons[entryOffset] = refNullIntersection
	}
}

// chosenSetConjunct returns the inline conjunct stating a value set chosen
// before a composition, one within every other set, nil for none. A set its
// own keywords leave no value is read as competing keywords pick it, so it
// lowers alike beside the allOf and on an entry.
func (chooser conjunctChooser) chosenSetConjunct(schema *schemaast.Schema, conjuncts []conjunct) *conjunct {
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
			conjunct.read = chooser.competingSet(conjunctSchema)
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
			return other != candidate && !chooser.reader.setWithin(candidate.read, other.read)
		})
	})
	if len(within) == 0 {
		return nil
	}
	if chosen := untie(chooser.reader.loweringContext, conjuncts, within); slices.Contains(within, chosen) {
		return chosen
	}
	return nil
}

// competingSet is what the value set schema writes admits read as the dispatch
// of competing keywords lowers it, its `const` before its `enum`, each alone
// (docs/compilers/openapi.md#competing-keywords).
func (chooser conjunctChooser) competingSet(schema *schemaast.Schema) admitted {
	if constant := schema.Const(); constant != nil {
		return chooser.reader.valueSet(valueSetOf{schema, "const"}, []*yaml.Node{constant})
	}
	return chooser.reader.valueSet(valueSetOf{schema, "enum"}, schema.Enum())
}

// restKinds returns the kinds schema lowers to with every union its
// conjunction writes left out, and whether the kind-inference policy read
// them, settled as the run's admission settles a statement's. It reads
// conjunction inputs directly rather than predicting a lowering (#2083).
func restKinds(loweringContext schemactx.Context, schema *schemaast.Schema) (kindSet, bool) {
	var rest admission
	rest.firm, rest.inferredKinds = ownKinds(loweringContext, schema)
	for _, entry := range allOfEntries(loweringContext, schema, "").entries {
		entrySchema := entry.schema.Schema
		if entry.schema.Ref == nil && (declaresUnion(entrySchema) || entry.wrapper) {
			// An entry's union is the one left out, as schema's own, and a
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
// lowers to kinds, declared unless inferred, indexed by entry, and the $refs
// that may be the principal.
func refChoiceReasonsOf(loweringContext schemactx.Context, conjuncts []conjunct, kinds kindSet, inferred bool, entries int) ([]refChoiceReason, []*conjunct) {
	says := !inferred && kinds != everyKindButNull || slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.declaresKind })
	refChoiceReasons := make([]refChoiceReason, entries)
	var possiblePrincipals []*conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		if !conjunct.writesRef() {
			continue
		}
		entryOffset, _ := conjunct.entryIndex.Entry()
		refChoiceReasons[entryOffset] = conjunct.everyKindReason
		if conjunct.everyKindReason == 0 {
			refChoiceReasons[entryOffset] = refChoiceReasonOf(loweringContext, kinds, says, conjunct)
		}
		if refChoiceReasons[entryOffset] == refMayBePrincipal {
			possiblePrincipals = append(possiblePrincipals, conjunct)
		}
	}
	return refChoiceReasons, possiblePrincipals
}

// refChoiceReasonOf returns how the $ref conjunct ref fares where the position
// lowers to kinds and says, or not, what it is. What the document declares
// outranks a kind the policy infers for the target and a target admitting
// every kind (docs/compilers/openapi.md#policies).
func refChoiceReasonOf(loweringContext schemactx.Context, kinds kindSet, says bool, ref *conjunct) refChoiceReason {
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
func readThrough(conjuncts []conjunct, principal *conjunct) (unmodeled.ConjunctIndex, bool) {
	if principal.writesRef() {
		return principal.entryIndex, true
	}
	var ref unmodeled.ConjunctIndex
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

// loweredAdmitsOf returns what the position schema admits lowering to the
// conjunct principal, an entry's node read as schema's allOf reads it.
func loweredAdmitsOf(loweringContext schemactx.Context, schema *schemaast.Schema, principal *conjunct) admitted {
	if principal.entry == nil {
		return principal.read
	}
	read := principal.read
	read.kinds = narrowedLoweredKinds(composedEntryAdmission(loweringContext, schema, principal.entry.schema), read.kinds)
	return read
}

// refinableEntries reports whether every entry of comp can be read as a
// conjunct of a refinement: none nests past the flattening depth or is
// `false`, and at most maxRefinedConjuncts state something.
func refinableEntries(entries []allOfEntry) bool {
	if writing := slices.DeleteFunc(slices.Clone(entries), func(entry allOfEntry) bool { return !stated(entry.schema.Schema) }); len(writing) > maxRefinedConjuncts {
		return false
	}
	return !slices.ContainsFunc(entries, func(allOfEnt allOfEntry) bool {
		return allOfEnt.capped || allOfEnt.schema.Form.IsFalseSchema()
	})
}

// conjuncts reads schema's own keywords, then each entry of entries but a `true`.
// A union chosen alone on an inline entry is that entry's conjunct, returned
// second as the principal; where none is chosen, each union is a conjunct of
// the schema writing it. alone marks a use of one $ref saying nothing more.
func (chooser conjunctChooser) conjuncts(schema *schemaast.Schema, entries []allOfEntry, alone bool) ([]conjunct, *conjunct) {
	reader := chooser.reader
	out := make([]conjunct, 0, 1+len(entries))
	inferredKinds := inferredConjunctKinds(reader.loweringContext, schema)
	// A union the position writes itself says what it is, as its union
	// reading lowers it there; one the rest's node keeps says nothing of the
	// kind, which a conjunct writing it may.
	own := conjunct{read: reader.written(schema, reader.nullable), schema: schema, entryIndex: unmodeled.BesideAllOf,
		declaresKind: declaresReadKind(reader.loweringContext, schema) || writesEveryInferredKind(reader.loweringContext, schema, inferredKinds) || declaresUnion(schema) && !unionKeptByNonObjectRest(readLoweredUnion(reader.loweringContext, schema).besideRest)}
	if nullIdiomConsumes(reader.loweringContext, schema, schema) {
		// The null is the reference's, which the policy widens (nullIdiomConsumes).
		own.read, own.declaresKind = admitted{kinds: kindAny}, false
	}
	_, lowersUnion := readConjunction(reader.loweringContext, schema).loweredUnion()
	if !lowersUnion && declaresUnion(schema) {
		// No union chosen, none is read apart: each is a conjunct.
		own.read = own.read.and(chooser.unionsIn(schema))
	}
	out = append(out, own)
	holder := unionPrincipal(reader.loweringContext, schema)
	principal := -1
	for i := range entries {
		entry, at := &entries[i], unmodeled.EntryConjunct(i)
		entrySchema := entry.schema.Schema
		switch {
		case !stated(entrySchema):
		case entry.schema.Ref != nil:
			read, neutral := chooser.refConjunct(schema, entry.schema, alone)
			out = append(out, conjunct{entry: entry, entryIndex: at, read: read, schema: entrySchema, everyKindReason: neutral})
		case nullIdiomConsumes(reader.loweringContext, schema, entrySchema):
			out = append(out, conjunct{entry: entry, entryIndex: at, read: admitted{kinds: kindAny}, schema: entrySchema})
		case entrySchema == holder:
			// A union conjoined with the rest's kind admits that kind alone.
			principal = len(out)
			read := chooser.inlineConjunct(entrySchema)
			if kind := unionConjoinedKind(readLoweredUnion(reader.loweringContext, schema).besideRest); kind != "" {
				read = read.and(admitted{kinds: kindsOfTypeName(kind)})
			}
			out = append(out, conjunct{entry: entry, entryIndex: at, read: read, schema: entrySchema, declaresKind: true})
		case !lowersUnion:
			out = append(out, conjunct{entry: entry, entryIndex: at, read: chooser.inlineConjunct(entrySchema), schema: entrySchema,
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

// unionPrincipal returns the inline allOf entry writing the union schema's
// conjunction chooses where that union is the position, nil otherwise or where
// schema writes it itself (docs/compilers/openapi.md#union-beside-structure).
func unionPrincipal(loweringContext schemactx.Context, schema *schemaast.Schema) *schemaast.Schema {
	loweredUnion, ok := readConjunction(loweringContext, schema).loweredUnion()
	if !ok || loweredUnion.holder == schema || !unionLoweredAlone(loweringContext, schema, loweredUnion.holder) {
		return nil
	}
	return loweredUnion.holder
}

// inferredConjunctKinds returns the kinds schema lowers to, null aside, where
// the kind-inference policy read them off the statements of its conjuncts, and
// none where schema or a conjunct declares a kind.
func inferredConjunctKinds(loweringContext schemactx.Context, schema *schemaast.Schema) kindSet {
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	if !inferred {
		return 0
	}
	return kinds &^ kindNull
}

// writesEveryInferredKind reports whether schema's own keywords name every
// kind of inferredKinds, so it says what the position is as a `type` would:
// `{allOf: [{items: X}]}` is a use of its entry's list
// (docs/compilers/openapi.md#shape-applicator).
func writesEveryInferredKind(loweringContext schemactx.Context, schema *schemaast.Schema, inferredKinds kindSet) bool {
	return inferredKinds != 0 && inferredKinds&^kindsInferredFromShape(loweringContext, schema) == 0
}

// inlineConjunct is what entrySchema, an inline entry, admits as chooser reads
// it: its own keywords and its unions. Its allOf is read apart, its entries
// being conjuncts of their own.
func (chooser conjunctChooser) inlineConjunct(entrySchema *schemaast.Schema) admitted {
	read := chooser.reader.written(entrySchema, chooser.reader.nullable)
	if declaresUnion(entrySchema) {
		read = read.and(chooser.unionsIn(entrySchema))
	}
	return read
}

// refConjunct is what the $ref conjunct schemaStatement of position admits in
// a choice: what its target does, or every kind where it loops back to
// position or, not alone, names nothing, since such a $ref cuts nothing
// (docs/compilers/openapi.md#allof-refinement). The second result says which.
func (chooser conjunctChooser) refConjunct(position *schemaast.Schema, schemaStatement *schemaast.NormalizedSchema, alone bool) (admitted, refChoiceReason) {
	reader := chooser.reader
	switch {
	case !namesReferent(reader.loweringContext, schemaStatement):
		if !alone {
			return admitted{kinds: kindAny}, refUnresolved
		}
	case leadsBackTo(reader.loweringContext, schemaStatement, position):
		return admitted{kinds: kindAny}, refCyclic
	}
	return reader.of(schemaStatement), 0
}

// leadsBackTo reports whether schemaStatement's $ref, followed through uses of
// one $ref and hops, lands back on position: a loop admitting, by kind, what
// position writes alone.
func leadsBackTo(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, position *schemaast.Schema) bool {
	start, _ := declaredOf(loweringContext, schemaStatement)
	if start == nil {
		return false
	}
	stores := schemaRunStoresOf(loweringContext)
	if stores.leadsGraph == nil {
		stores.leadsGraph = newFuncReachGraph(func(target *schemaast.NormalizedSchema) *schemaast.NormalizedSchema {
			next := oneRefOf(loweringContext, target)
			if next == nil {
				next = hopRefOf(loweringContext, target)
			}
			if next == nil {
				return nil
			}
			dest, _ := declaredOf(loweringContext, next)
			return dest
		})
	}
	return stores.leadsGraph.reaches(start, loweringContext.Statements().Read(position))
}

// refersBackTo reports whether schemaStatement's $ref, followed through each
// target writing a $ref or a hop of one, lands back on position. Unlike
// leadsBackTo it asks no target whether it is a use, since usesOneRef asks it.
func refersBackTo(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, position *schemaast.Schema) bool {
	start, _ := declaredOf(loweringContext, schemaStatement)
	if start == nil {
		return false
	}
	stores := schemaRunStoresOf(loweringContext)
	if stores.refersGraph == nil {
		stores.refersGraph = newFuncReachGraph(func(target *schemaast.NormalizedSchema) *schemaast.NormalizedSchema {
			var next *schemaast.NormalizedSchema
			switch hopRef := hopRefOf(loweringContext, target); {
			case target.Ref != nil:
				next = target
			case target.PositionRef != nil:
				next = loweringContext.Statements().Read(target.PositionRef)
			case hopRef != nil:
				next = hopRef
			default:
				return nil
			}
			dest, _ := declaredOf(loweringContext, next)
			return dest
		})
	}
	return stores.refersGraph.reaches(start, loweringContext.Statements().Read(position))
}

// funcNodeInfo records a vertex's component ID, whether it lies on that
// component's cycle, and its hop distance to the sink or cycle entry.
type funcNodeInfo struct {
	comp    int
	dist    int
	onCycle bool
}

// funcReachGraph answers reachability queries on a functional graph (outdegree
// <= 1 per statement), settling each vertex once per run in O(1) amortized.
type funcReachGraph struct {
	step     func(*schemaast.NormalizedSchema) *schemaast.NormalizedSchema
	nextOf   map[*schemaast.NormalizedSchema]*schemaast.NormalizedSchema
	infoOf   map[*schemaast.NormalizedSchema]funcNodeInfo
	nextComp int
}

// newFuncReachGraph constructs a functional-graph reachability memo over step.
func newFuncReachGraph(step func(*schemaast.NormalizedSchema) *schemaast.NormalizedSchema) *funcReachGraph {
	return &funcReachGraph{
		step:   step,
		nextOf: map[*schemaast.NormalizedSchema]*schemaast.NormalizedSchema{},
		infoOf: map[*schemaast.NormalizedSchema]funcNodeInfo{},
	}
}

// reaches reports whether start reaches goal along step edges.
func (g *funcReachGraph) reaches(start, goal *schemaast.NormalizedSchema) bool {
	if start == goal {
		return true
	}
	startInfo := g.settle(start)
	goalInfo := g.settle(goal)
	if startInfo.comp != goalInfo.comp {
		return false
	}
	if goalInfo.onCycle || goalInfo.dist == 0 {
		return true
	}
	if startInfo.onCycle || startInfo.dist < goalInfo.dist {
		return false
	}
	current := start
	for range startInfo.dist - goalInfo.dist {
		current = g.nextOf[current]
	}
	return current == goal
}

// settle computes and caches funcNodeInfo for start and every unsettled vertex
// along its outgoing functional path without recursion.
func (g *funcReachGraph) settle(start *schemaast.NormalizedSchema) funcNodeInfo {
	if info, settled := g.infoOf[start]; settled {
		return info
	}
	var path []*schemaast.NormalizedSchema
	index := map[*schemaast.NormalizedSchema]int{}
	current := start
	for current != nil {
		if info, settled := g.infoOf[current]; settled {
			g.backfillTail(path, info.comp, info.dist+1)
			return g.infoOf[start]
		}
		if cycAt, seen := index[current]; seen {
			g.nextComp++
			comp := g.nextComp
			for _, node := range path[cycAt:] {
				g.infoOf[node] = funcNodeInfo{comp: comp, onCycle: true}
			}
			g.backfillTail(path[:cycAt], comp, 1)
			return g.infoOf[start]
		}
		index[current] = len(path)
		path = append(path, current)
		next := g.step(current)
		g.nextOf[current] = next
		current = next
	}
	g.nextComp++
	g.backfillTail(path, g.nextComp, 0)
	return g.infoOf[start]
}

// backfillTail records funcNodeInfo for tail nodes in comp, starting at
// firstDist for the last node in tail and increasing backward.
func (g *funcReachGraph) backfillTail(tail []*schemaast.NormalizedSchema, comp, firstDist int) {
	dist := firstDist
	for _, node := range slices.Backward(tail) {
		g.infoOf[node] = funcNodeInfo{comp: comp, dist: dist}
		dist++
	}
}

// oneRefOf returns the statement of the $ref schemaStatement is a use of,
// saying nothing more, nil for none. It is read once a run, since a chain of
// such uses asks it of each hop once per position reading the chain.
func oneRefOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) *schemaast.NormalizedSchema {
	if schemaStatement.Ref != nil {
		return schemaStatement
	}
	return schemactx.Memoize(loweringContext, oneRefOfKey{schemaStatement}, func() *schemaast.NormalizedSchema {
		comp := allOfEntries(loweringContext, schemaStatement.Schema, "")
		if !usesOneRef(loweringContext, schemaStatement.Schema, comp.entries) {
			return nil
		}
		return oneQuietRef(comp.entries)
	})
}

// oneRefOfKey keys what oneRefOf read of one normalized schema.
type oneRefOfKey struct{ schemaStatement *schemaast.NormalizedSchema }

// declaresReadKind reports whether schema says what kind of value its instance
// is (schemaDeclaresKind) by what the reading reads: a value set no reading
// converts says nothing (admissionReader.valueSet).
func declaresReadKind(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	if writesUnreadValueSet(loweringContext, schema) {
		return writesType(schema)
	}
	return schemaDeclaresKind(schema)
}

// writesUnreadValueSet reports whether schema writes an enum or a const that
// no reading converts (memberSetOf).
func writesUnreadValueSet(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	if enumWritten(schema) && memberSetOf(loweringContext, valueSetOf{schema, "enum"}, schema.Enum()).unread {
		return true
	}
	constant := schema.Const()
	return constant != nil && memberSetOf(loweringContext, valueSetOf{schema, "const"}, []*yaml.Node{constant}).unread
}

// unionsIn is what an instance of each oneOf and anyOf schema writes admits
// together, any of a union's branches, as chooser.reader reads them.
func (chooser conjunctChooser) unionsIn(schema *schemaast.Schema) admitted {
	read := admitted{kinds: kindAny}
	choice := schema.ChoiceKeywords()
	for _, branches := range [][]schemaast.Subschema{choice.OneOf, choice.AnyOf} {
		if len(branches) > 0 {
			read = read.and(chooser.reader.union(branches))
		}
	}
	return read
}

// nullIdiomConjunction reports whether the nullable-inference policy reads
// schema's conjunction as one reference or null, whichever of its objects
// writes the null (docs/compilers/openapi.md#nullable), memoized once a run.
func nullIdiomConjunction(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	if !loweringContext.NullableInference.Enabled() {
		return false
	}
	cache := schemaRunStoresOf(loweringContext).nullIdiom
	if got, cached := cache[schema]; cached {
		return got
	}
	schemaStatement := loweringContext.Statements().Read(schema)
	got := idiomWidens(loweringContext, schemaStatement, nullExpansionOf(loweringContext, schemaStatement) != nil)
	cache[schema] = got
	return got
}

// idiomWidens reports whether the policy reads schemaStatement's conjunction
// as one reference or null by the answer's rule (nullConjunctionRead.widens),
// read from the schemas alone, so it asks no answer. expands marks a dynamic
// reference it expands, a reference of its own.
func idiomWidens(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, expands bool) bool {
	if !loweringContext.NullableInference.Enabled() {
		return false
	}
	read := nullConjunctionRead{own: nullAnswerReadingsAlike(nullUnconstrained)}
	if expands {
		read.references++
	}
	for conj := range eachNullConjunct(schemaStatement) {
		switch {
		case conj.Ref != nil:
			read.references++
		case conj.Form.IsFalseSchema() || stated(conj.Schema) && conj.Capped:
			return false
		case stated(conj.Schema):
			read.own = read.own.conjoin(writtenNull(loweringContext, conj.Schema))
			read.union = read.union || declaresUnion(conj.Schema)
			read.structure = read.structure || hasAnyKey(conj.Schema, structureKeywords)
		}
	}
	return read.widens()
}

// nullIdiomConsumes reports whether the value keywords schema, a conjunct of
// position's conjunction, writes say nothing but the null the policy widens
// position's one reference by. Beside a target admitting null they narrow it
// to null, as written.
func nullIdiomConsumes(loweringContext schemactx.Context, position, schema *schemaast.Schema) bool {
	return nullIdiomConjunction(loweringContext, position) && declaresNullAlone(loweringContext, schema) &&
		idiomTargetForbidsNull(loweringContext, loweringContext.Statements().Read(position))
}

// idiomTargetForbidsNullKey keys memoized idiomTargetForbidsNull results.
type idiomTargetForbidsNullKey struct {
	schemaStatement *schemaast.NormalizedSchema
	honours         bool
}

// idiomTargetForbidsNull reports whether what schemaStatement's one reference
// lands on, a $ref's target or the position its dynamic reference expands to,
// excludes null as the policy reads it, memoized once a run.
func idiomTargetForbidsNull(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) bool {
	key := idiomTargetForbidsNullKey{
		schemaStatement: schemaStatement,
		honours:         loweringContext.NullableInference.Enabled(),
	}
	cache := schemaRunStoresOf(loweringContext).idiomTargetForbids
	if got, cached := cache[key]; cached {
		return got
	}
	target := nullExpansionOf(loweringContext, schemaStatement)
	for conj := range eachNullConjunct(schemaStatement) {
		if conj.Ref != nil {
			target = nullTargetOf(loweringContext, conj.Schema)
		}
	}
	got := target != nil && nullAnswerReadingsOf(loweringContext, target).forbids(loweringContext)
	cache[key] = got
	return got
}

// declaresNullAlone reports whether schema's own value keywords admit null and
// no other value, as the policy reads them.
func declaresNullAlone(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return stated(schema) && (typedNull(loweringContext, schema).underInference == nullAdmittedByReference || nullableTrue(schema)) &&
		writesNullAlone(loweringContext, schema)
}

// schemaDeclaresKind reports whether schema writes what kind of value it
// admits.
func schemaDeclaresKind(schema *schemaast.Schema) bool {
	return writesType(schema) || enumWritten(schema) || schema.Const() != nil
}

// disjoint reports whether the conjuncts share no value, a null they all admit
// counting as none unless a conjunct admits nothing else. Such an allOf stays
// a composition, and docs/compilers/openapi.md#allof-refinement says which
// report each contradiction gets.
func disjoint(reachable bool, kinds kindSet, conjuncts []conjunct) bool {
	if !reachable {
		return true
	}
	if kinds != kindNull {
		return false
	}
	return !slices.ContainsFunc(conjuncts, func(conjunct conjunct) bool { return conjunct.read.kinds == kindNull })
}
