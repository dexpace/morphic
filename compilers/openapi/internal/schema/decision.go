// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"math/bits"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// maxRefinedConjuncts bounds the conjuncts one election compares, every pair of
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
	// votes is how each entry of comp stood in the election, by index: a
	// $ref the position's kinds outvoted, or one another conjunct beat.
	votes []refCandidacy
	// joint is what the conjuncts admit together.
	joint admitted
	// held is what the position lowers to admits, which decides what a keyword
	// left unread loses.
	held admitted
	// contradicts marks conjuncts sharing no value: a value set was elected
	// before the composition they would otherwise lower to, or, for value sets
	// sharing no member, no conjunct was (decide).
	contradicts bool
	// cutBy names the bound that cut the read of a refinement electing no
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
	// emptyEnumType types the `enum: []` elected beside consts sharing a
	// value, by what they share (emptyEnumBeside), "" for no such election.
	emptyEnumType ir.PrimitiveKind
}

// principalIs reports whether e is the entry the position lowers from: its
// schema at its pointer, as an entry writing a $ref beside other keys is two
// entries at one pointer (statement.Entry).
func (r refinement) principalIs(allOfEntryValue allOfEntry) bool {
	return r.principal != nil && r.principal.pointer == allOfEntryValue.pointer && r.principal.schema == allOfEntryValue.schema
}

// refCandidacy is how a $ref conjunct stood in the election of a principal.
type refCandidacy uint8

const (
	// refCandidateForDecidingConjunct marks a $ref that could be the principal,
	// and is, or lost to a value set.
	refCandidateForDecidingConjunct refCandidacy = iota
	// refNarrowed marks one another $ref beat, lying within more conjuncts.
	refNarrowed
	// refInferredApart marks one whose target the kind-inference policy reads
	// as a kind the position's declarations exclude.
	refInferredApart
	// refAdmitsEvery marks one whose target admits every kind beside a
	// position declaring its kinds.
	refAdmitsEvery
	// refOutsideSet marks one whose target admits none of the value set
	// elected before the composition the conjuncts would lower to.
	refOutsideSet
	// refApart marks one of conjuncts whose value sets share no member, of
	// which none is the principal (decide).
	refApart
	// refNamesNothing marks one landing on no schema, which admits every kind
	// and cuts nothing beside it (refConjunct).
	refNamesNothing
	// refAround marks one leading round a loop of references back to the
	// position: it admits every kind there, so the other conjuncts decide
	// (refConjunct).
	refAround
	// refCut marks one kept by a read a bound cut short, which elected no
	// entry (cutRead).
	refCut
	// refFormatNarrows marks one beside a format that, read over its target's
	// type, selects a primitive narrower than the target's (besideRefElects).
	refFormatNarrows
	// refNullJoint marks one of conjuncts admitting null alone together: the
	// position is the null type, a use of no target (nullJointDecision).
	refNullJoint
)

// conjunct is one conjunct's reading, for the election.
type conjunct struct {
	// entry is nil for the keywords written beside the allOf, and at is its
	// index among the composition's entries.
	entry *allOfEntry
	at    int
	read  admitted
	// schema writes the conjunct's keywords: the entry's, or the position's
	// for the keywords beside the allOf.
	schema *statement.Schema
	// says marks an inline conjunct writing what kind of value this is, and
	// form how it names it.
	says bool
	form conjunctForm
	// neutral is how a $ref conjunct admitting every kind stands, a $ref
	// naming nothing or leading round a loop of references, and zero for any
	// other conjunct (refConjunct).
	neutral refCandidacy
}

// conjunctForm is how an inline conjunct names its kinds, ranked for a tie
// between two lying within as many conjuncts: a union before the words, which
// then bound it, and a oneOf before an anyOf, as the one Union a schema
// writing both lowers to is its oneOf's
// (docs/compilers/openapi.md#competing-keywords).
type conjunctForm uint8

const (
	// formWords marks a conjunct naming its kinds by `type`, `enum` or `const`.
	formWords conjunctForm = iota
	// formAnyOf marks one writing an anyOf and no oneOf.
	formAnyOf
	// formOneOf marks one writing a oneOf.
	formOneOf
)

// unionForm is the form of a conjunct whose keywords schema writes, its unions
// among them.
func unionForm(schema *statement.Schema) conjunctForm {
	switch choice := schema.ChoiceKeywords(); {
	case len(choice.OneOf) > 0:
		return formOneOf
	case len(choice.AnyOf) > 0:
		return formAnyOf
	default:
		return formWords
	}
}

// decisionAt keys a schema's decision: nothing decide reads turns on where the
// schema is written, which only prefixes its entries' pointers.
type decisionAt struct {
	schema *statement.Schema
}

// decision is what a position's readers share: a refinement, where it is one,
// its composition, principal and ref left for refinementOf to read at the
// pointer asked; the indices of that principal and ref among the entries, -1
// for none and the principal for the keywords beside the allOf; whether a
// union written beside the allOf shares no kind with the rest, which the
// position leaves out and keeps (unionAside); apart, what each conjunct
// states where the election found they share no value (apartNames).
type decision struct {
	r           refinement
	apart       []string
	principalAt int
	refAt       int
	refines     bool
	aside       bool
	// keepsAllOfWhole marks an allOf nesting past the flattening depth: the
	// position is the top type keeping the allOf whole (entriesCut).
	keepsAllOfWhole bool
	// bottom marks conjuncts whose kinds share none as the election reads
	// them, which bottomAt reads with the null the policy adds: the closed
	// Model with no member keeping each (composeBottom).
	bottom bool
	// inferred marks a composition whose kinds the kind-inference policy read
	// off its conjuncts (conjunctionKinds), as the Model they compose names.
	inferred bool
	// nullJoint marks conjuncts admitting null alone together: the position
	// is the node `{type: 'null'}` lowers to (nullJointDecision).
	nullJoint bool
}

// refinementOf decides whether schema, written at pointer, refines rather than
// composes (docs/compilers/openapi.md#allof-refinement). It reads the source and
// the bindings, never the registry, so a decision turns on no lowering order, and
// the many readers of a schema share one reading wherever it is written.
func refinementOf(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) (refinement, bool) {
	decision := decisionOf(loweringContext, schema)
	if !decision.refines {
		return refinement{}, false
	}
	refinementValue := decision.r
	refinementValue.comp = allOfEntries(loweringContext, schema, pointer)
	refinementValue.principal, refinementValue.ref = entryAt(refinementValue.comp, decision.principalAt), entryAt(refinementValue.comp, decision.refAt)
	return refinementValue, true
}

// entryAt returns the entry of comp at index i, nil for -1.
func entryAt(comp allOfComposition, i int) *allOfEntry {
	if i < 0 {
		return nil
	}
	return &comp.entries[i]
}

// entryStatement returns the statement of the entry of s's allOf at index i, as
// allOfEntries reads it, nil for -1: a reader of the decision with no pointer
// builds no entry list.
func entryStatement(loweringContext lowering.Ctx, schema *statement.Schema, i int) *statement.Statement {
	if i < 0 {
		return nil
	}
	return loweringContext.Statements().Read(loweringContext.Statements().Read(schema).Entries[i].Schema)
}

// decisionOf returns the decision on schema, read once a run, and none where
// its allOf may not refine.
func decisionOf(loweringContext lowering.Ctx, schema *statement.Schema) decision {
	if !allOfMayRefine(schema) || expandsInPlace(loweringContext, schema) {
		return decision{}
	}
	return lowering.ReadOncePerRun(loweringContext, decisionAt{schema}, func() decision { return decide(loweringContext, schema) })
}

// unionAside reports whether the oneOf or anyOf schema writes beside its allOf
// shares no kind with what the rest of schema admits: no instance satisfies
// them together, so the position lowers as the rest does and keeps the union
// (docs/compilers/openapi.md#union-beside-structure).
func unionAside(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return decisionOf(loweringContext, schema).aside
}

// usesOneRef reports whether schema, whose flattened conjuncts are comp, is a
// use of one target saying nothing of it: one conjunct is a $ref writing
// nothing read beside it (oneQuietRef), and schema and every other conjunct
// state nothing (statesNothing), a type naming what the target admits among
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
	if loopsBack && !statesNothing(schema, 0, false) {
		return false
	}
	carried := carriedAt(loweringContext, schema)
	var refKinds kindSet
	if !loopsBack {
		refKinds = declaredKinds(loweringContext, ref)
	}
	quiet := func(statementSchema *statement.Schema, restated bool) bool {
		return statesNothing(statementSchema, refKinds, restated) || carried && bindsUseOnly(loweringContext, statementSchema, refKinds, restated)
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

// bindsUseOnly reports whether every key schema writes that says something of
// the instance binds a use of the type rather than the type: one of
// residueKeywords, or a `nullable: true` the nullable-inference policy reads as
// widening the reference (docs/compilers/openapi.md#nullable), each of which a
// carrier holds and a node cannot
// (docs/compilers/openapi.md#use-bound-annotations), a `type` naming
// refKinds alone, the kinds the referent of the $ref beside it declares
// (typeNamesOnly), or `properties` restating that referent's, as restated
// says (restatesReferentProperties).
func bindsUseOnly(loweringContext lowering.Ctx, schema *statement.Schema, refKinds kindSet, restated bool) bool {
	return schema.Truth == statement.Stated && !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case key.Name == "allOf" && len(schema.AllOf) > 0, !statement.ReadBeside(key, ""),
			slices.Contains(residueKeywords, key.Name):
			return false
		case key.Name == "nullable":
			return !loweringContext.NullableInference.Honours() || !nullableTrue(schema)
		case key.Name == "type":
			return !typeNamesOnly(schema, refKinds)
		case key.Name == "properties":
			return !restated
		default:
			return true
		}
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
		kind := kindOfType(typeName)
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

// statesNothing reports whether schema states nothing of the instance: `true`,
// a value written as no schema (docs/compilers/openapi.md#null-schema), or a
// schema object writing nothing but the allOf its statement flattens, a list
// holding an entry, and keys that say nothing of the instance
// (statement.ReadBeside): a comment, an anchor, schemas a reference reaches, a
// keyword left out, a `type` naming refKinds alone, the kinds a $ref beside
// it declares, none where no $ref stands beside it (typeNamesOnly), and
// `properties` restating that $ref's referent's, as restated says.
func statesNothing(schema *statement.Schema, refKinds kindSet, restated bool) bool {
	if schema.Truth == statement.Anything || schema.Truth == statement.Unwritten {
		return true
	}
	return schema.Truth == statement.Stated && !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case key.Name == "allOf" && len(schema.AllOf) > 0, !statement.ReadBeside(key, ""):
			return false
		case key.Name == "type":
			return !typeNamesOnly(schema, refKinds)
		case key.Name == "properties":
			return !restated
		default:
			return true
		}
	})
}

// decideBeforeTheJoint returns the decision on schema that its conjuncts, comp's
// as admissionReaderValue read them, take before what they admit together is
// read: a format or content keyword beside one $ref to a scalar
// (besideRefDecision), and a read a bound cut (cutRead), unless it weighs one
// $ref alone (pastAlone); and false where neither decides.
func decideBeforeTheJoint(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, conjuncts []conjunct,
	admissionReaderValue *admissionReader, one bool,
) (decision, bool) {
	if besideRefValue, ok := besideRefDecision(loweringContext, schema, comp, conjuncts); ok {
		return besideRefValue, true
	}
	if !one && admissionReaderValue.incomplete() && !pastAlone(loweringContext, conjuncts, one) {
		return cutRead(loweringContext, schema, conjuncts, len(comp.entries), budgetCut(admissionReaderValue)), true
	}
	return decision{}, false
}

// decide reads what refinementOf remembers. Two unions standing alone elect
// one (unionPair); one $ref with notes beside it is the reference (notedRef).
// Else conjuncts sharing no value, or whose kinds, null aside, are an object
// alone, compose, unless it first elects a conjunct's value set
// (docs/compilers/openapi.md#competing-keywords) or, where they share one, a
// union standing alone (soleUnion); so does a read past a cap weighing one
// $ref alone (pastAlone). Any other read a bound cuts decides by what its
// conjuncts say (cutRead). Anything else, a use of one target saying nothing
// more (usesOneRef) included, uses its principal.
func decide(loweringContext lowering.Ctx, schema *statement.Schema) decision {
	comp := allOfEntries(loweringContext, schema, "")
	one := usesOneRef(loweringContext, schema, comp)
	if !refinableEntries(comp) {
		return entriesCut(loweringContext, schema, comp, one)
	}
	admissionReader := newAdmissionReader(loweringContext)
	// The decision is remembered by schema alone, so schema is read in its own
	// document's dialect, never in that of the reader asking first, and with
	// the null the nullable-inference policy reads, which the readers after
	// the election share, so a conjunct whose null only the policy admits
	// shares it as one whose dialect defines nullable does.
	admissionReader.nullable = definesNullableAt(loweringContext, loweringContext.Statements().Read(schema)) || loweringContext.NullableInference.Honours()
	conjuncts, aside := admissionReader.conjuncts(schema, comp, one)
	if early, decided := decideBeforeTheJoint(loweringContext, schema, comp, conjuncts, &admissionReader, one); decided {
		return early
	}
	joint := conjuncts[0].read
	for _, cj := range conjuncts[1:] {
		joint = joint.and(cj.read)
	}
	if composesNullPair(loweringContext, schema, conjuncts, joint, aside) {
		return decision{}
	}
	kinds, inferred := conjunctionKinds(loweringContext, schema, joint, conjuncts)
	if aside {
		kinds, inferred = restKinds(loweringContext, schema, comp)
	}
	if nullJoint(schema, joint, conjuncts, one, aside) {
		return nullJointDecision(loweringContext, conjuncts, joint, kinds, inferred, len(comp.entries))
	}
	var principal *conjunct
	if !aside {
		// A pair the reading puts aside lowers as the rest, standing alone or not.
		principal = unionPair(loweringContext, schema, conjuncts)
	}
	emptyEnumType := emptyEnumBeside(conjuncts)
	contradicts := !one && emptyEnumType == "" && disjoint(joint, conjuncts, pairEntries(schema, conjuncts))
	if ref := notedRef(conjuncts); contradicts && principal == nil && ref != nil {
		// One reference with notes beside it is the reference, whatever its
		// target admits, which the target reports.
		principal, contradicts = ref, false
	}
	apart := contradicts && joint.fixed && joint.kinds&^kindNull != 0 && kinds != kindObject
	var names []string
	if contradicts {
		names = apartNames(schema, comp, conjuncts, joint, emptySetApart(joint, conjuncts))
	}
	read := electionRead{schema: schema, comp: comp, conjuncts: conjuncts, joint: joint, kinds: kinds, inferred: inferred,
		one: one, aside: aside, contradicts: contradicts, apart: apart, names: names, emptyEnumType: emptyEnumType}
	if principal == nil && (contradicts || kinds == kindObject && !one) {
		elected, settled, done := read.composing(loweringContext, &admissionReader)
		if done {
			return settled
		}
		principal = elected
	}
	return read.elect(loweringContext, &admissionReader, principal)
}

// nullJoint reports whether joint, what the conjuncts of schema admit
// together, is null alone and no value set, where no conjunct admits null
// alone, which the election makes the position, and none writes a union,
// whose branches the union's own rules weigh: the null type, as
// `{type: 'null'}` is, which no conjunct contradicts and no Model composes
// (docs/compilers/openapi.md#allof-refinement). A use of one target, as one
// says (usesOneRef), or a union the reading puts aside, as aside says, decides
// otherwise.
func nullJoint(schema *statement.Schema, joint admitted, conjuncts []conjunct, one, aside bool) bool {
	if one || aside || joint.fixed || joint.kinds != kindNull || declaresUnion(schema) {
		return false
	}
	return !slices.ContainsFunc(conjuncts, func(cj conjunct) bool {
		return cj.read.kinds == kindNull || cj.entry != nil && cj.entry.schema.Ref == nil && declaresUnion(cj.schema)
	})
}

// nullJointDecision is the decision on conjuncts whose joint is null alone
// (nullJoint): a refinement electing no entry, holding what they admit
// together, so each conjunct's type says nothing the position does not, which
// lowers to the node of null alone (lowerNullJoint).
func nullJointDecision(loweringContext lowering.Ctx, conjuncts []conjunct, joint admitted, kinds kindSet, inferred bool, entries int) decision {
	votes, electable := voteRefs(loweringContext, conjuncts, kinds, inferred, entries)
	for _, cj := range electable {
		votes[cj.at] = refNullJoint
	}
	return decision{r: refinement{votes: votes, joint: joint, held: joint}, principalAt: -1, refAt: -1, refines: true,
		nullJoint: true}
}

// composing returns the conjunct read elects where its conjuncts would
// otherwise compose (composingElected), and, with done, the decision where the
// read settles there: the bottom where value sets typing no Enum share no
// member (setsTypeNoEnum, pairsBottom), wherever a set is written, and, where none
// is elected and the conjuncts are not apart (electionRead.apart), the bottom
// of kinds sharing none or the composition.
func (read electionRead) composing(loweringContext lowering.Ctx, admissionReaderValue *admissionReader) (*conjunct, decision, bool) {
	emptySet := statesEmptySet(read.conjuncts)
	if read.contradicts && !emptySet && (setsTypeNoEnum(read.joint) || pairsBottom(loweringContext, read.conjuncts)) {
		return nil, decision{aside: read.aside, apart: apartNames(read.schema, read.comp, read.conjuncts, read.joint, true), bottom: true}, true
	}
	principal := composingElected(loweringContext, admissionReaderValue, read.schema, read.conjuncts, read.contradicts)
	if principal != nil || read.apart {
		return principal, decision{}, false
	}
	bottom := read.contradicts && bodyKinds(admissionReaderValue, read.conjuncts) == 0 && !emptySet
	return nil, decision{aside: read.aside, apart: read.names, bottom: bottom, inferred: read.inferred}, true
}

// electionRead is what decide read of a position before it elects the
// conjunct the position lowers from: its composition and conjuncts, what they
// admit together and lower to, and how they contradict one another.
type electionRead struct {
	schema                                   *statement.Schema
	comp                                     allOfComposition
	conjuncts                                []conjunct
	joint                                    admitted
	names                                    []string
	emptyEnumType                            ir.PrimitiveKind
	kinds                                    kindSet
	inferred, one, aside, contradicts, apart bool
}

// elect returns the refinement read decides, principal being the conjunct an
// earlier step elected, nil for none: the conjunct the election picks, or, for
// value sets sharing no member, the set the position lowers to (leastSet).
// A read the election cuts short is decided by what the conjuncts say
// (cutRead).
func (read electionRead) elect(loweringContext lowering.Ctx, admissionReader *admissionReader, principal *conjunct) decision {
	conjuncts := read.conjuncts
	votes, electable := voteRefs(loweringContext, conjuncts, read.kinds, read.inferred, len(read.comp.entries))
	undecided, empty := principal == nil && read.apart, read.contradicts && (sharesNoMember(read.joint) || emptySetApart(read.joint, conjuncts))
	switch {
	case undecided && empty && leastSet(conjuncts) != nil:
		principal, undecided = leastSet(conjuncts), false
	case undecided:
		principal = &conjuncts[0]
	case principal == nil:
		principal = pairedWith(loweringContext, read.schema, conjuncts, admissionReader.chooseConjunctToLowerFrom(conjuncts, electable))
	}
	principal = nullPairBody(loweringContext, read.schema, conjuncts, read.joint, principal)
	refinementValue := refinement{votes: votes, joint: read.joint, held: pairHeld(loweringContext, read.schema, conjuncts, principal),
		contradicts: read.contradicts, sharesNoMember: empty, emptyEnumType: read.emptyEnumType}
	refAt := readThrough(conjuncts, principal)
	markBeaten(admissionReader, refinementValue.votes, electable, principal, read.contradicts, undecided)
	refines := !admissionReader.incomplete() || read.one || pastAlone(loweringContext, conjuncts, read.one)
	if !refines {
		return cutRead(loweringContext, read.schema, conjuncts, len(read.comp.entries), budgetCut(admissionReader))
	}
	return decision{r: refinementValue, apart: read.names, principalAt: principal.at, refAt: refAt, refines: refines, aside: read.aside}
}

// conjunctionKinds returns the kinds schema lowers to, null aside, and
// whether the kind-inference policy read them (lowersTo). A conjunct leading
// round a loop of references or naming nothing admits every kind
// (refConjunct), so beside one the kinds are those joint, what the other
// conjuncts admit together, declares, else what the policy reads off them
// (restKinds), as for the same schema without it. What the policy reads off
// schema's own keywords lowersTo already gives.
func conjunctionKinds(loweringContext lowering.Ctx, schema *statement.Schema, joint admitted, conjuncts []conjunct) (kindSet, bool) {
	st := loweringContext.Statements().Read(schema)
	kinds, inferred := lowersTo(loweringContext, st)
	if !slices.ContainsFunc(conjuncts, func(cj conjunct) bool { return cj.neutral != 0 }) {
		return kinds, inferred
	}
	if declared := joint.kinds &^ kindNull; declared != anyInstance {
		return declared, false
	}
	if kinds != anyInstance {
		return kinds, inferred
	}
	if rest, restInferred := restKinds(loweringContext, schema, allOfEntries(loweringContext, schema, "")); rest != anyInstance {
		return rest, restInferred
	}
	return kinds, inferred
}

// bodyKinds returns the kinds conjuncts admit together outside every union,
// null among them, a conjunct writing one read by its own keywords: where
// they share none, the position is the bottom (composeBottom), and where they
// share one beside a union with no live branch, the union decides.
func bodyKinds(admissionReaderValue *admissionReader, conjuncts []conjunct) kindSet {
	kinds := kindAny
	for _, cj := range conjuncts {
		read := cj.read
		if cj.schema != nil && declaresUnion(cj.schema) && (cj.entry == nil || cj.entry.schema.Ref == nil) {
			read = admissionReaderValue.written(cj.schema, admissionReaderValue.nullable)
		}
		kinds &= read.kinds
	}
	return kinds
}

// bottomAt reports whether the allOf schema writes is the bottom
// (composeBottom): its conjuncts' kinds share none as the election reads
// them (decision.bottom), and they share no null the nullable-inference
// policy reads (nullShared), which composes as the null a dialect's nullable
// adds does. nullShared reads the decision, so it is asked here, after it.
func bottomAt(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return decisionOf(loweringContext, schema).bottom && !nullShared(loweringContext, schema)
}

// statesEmptySet reports whether an inline conjunct states a value set with
// no member, `enum: []`, which is the closed empty Enum rather than the bottom:
// a const and an enum sharing no member state none (ownSetsApart).
func statesEmptySet(conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(cj conjunct) bool {
		return (cj.entry == nil || cj.entry.schema.Ref == nil) && writesEmptyEnum(cj.schema)
	})
}

// emptySetApart reports whether joint, what conjuncts admit together, is value
// sets sharing no member where one is `enum: []`, which shares none with any
// set (statesEmptySet): the closed empty Enum keeping every set, as sets of
// one value type sharing none lower (sharesNoMember), whatever the others
// hold. One set alone shares no member with nothing.
func emptySetApart(joint admitted, conjuncts []conjunct) bool {
	return setsStated(conjuncts) > 1 && joint.fixed && joint.size() == 0 && statesEmptySet(conjuncts)
}

// setsStated counts the conjuncts stating a value set, a $ref's target's
// among them.
func setsStated(conjuncts []conjunct) int {
	sets := 0
	for _, cj := range conjuncts {
		if cj.read.fixed {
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
	for _, cj := range conjuncts {
		switch inline := cj.entry == nil || cj.entry.schema.Ref == nil; {
		case inline && declaresUnion(cj.schema):
			// A union's branches its own rules weigh.
			return ""
		case inline && writesEmptyEnum(cj.schema):
			continue
		case !inline && !cj.read.fixed && cj.read.kinds == kindAny:
			// A $ref to a schema stating no kind, one naming nothing or leading
			// round a loop among them, says nothing the empty enum lies within.
			return ""
		case !inline, cj.read.fixed:
			others++
		case !writesNotesOnly(cj.schema):
			return ""
		}
		rest = rest.and(cj.read)
	}
	if others == 0 || !rest.reachable() {
		return ""
	}
	return setsPrimitive(sharedKinds(rest) & rest.kinds)
}

// writesNotesOnly reports whether schema writes nothing an instance is held
// to but the allOf its statement flattens: notes, extensions and keys that say
// nothing of the instance (statement.ReadBeside).
func writesNotesOnly(schema *statement.Schema) bool {
	return !slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		return statement.ReadBeside(key, "") && (key.Name != "allOf" || len(schema.AllOf) == 0) &&
			!slices.Contains(noteKeywords, key.Name) && !strings.HasPrefix(key.Name, "x-")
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
// sharing no member that type no Enum (setsBottom), which the position is the
// bottom of, as that schema written flat is.
func pairsBottom(loweringContext lowering.Ctx, conjuncts []conjunct) bool {
	return slices.ContainsFunc(conjuncts, func(cj conjunct) bool {
		return (cj.entry == nil || cj.entry.schema.Ref == nil) && ownSetsApart(loweringContext, cj.schema) == setsBottom
	})
}

// sharesNoMember reports whether joint, what the conjuncts admit together, is
// value sets sharing no member, whose members are of one value type a
// primitive names: a list or an object types no Enum.
func sharesNoMember(joint admitted) bool {
	kinds := joint.kinds &^ kindNull
	return joint.fixed && len(joint.values) == 0 && len(joint.joined) == 0 && kinds&(kindArray|kindObject) == 0 &&
		(bits.OnesCount8(uint8(kinds)) == 1 || kinds == kindNumber)
}

// setsTypeNoEnum reports whether joint, what the conjuncts admit together, is
// value sets sharing no member that type no Enum: of lists, of objects or of
// more than one value type, where those of one a primitive names are the
// closed empty Enum of it (sharesNoMember). The position is the bottom
// (composeBottom).
func setsTypeNoEnum(joint admitted) bool {
	return joint.fixed && joint.size() == 0 && joint.kinds&^kindNull != 0 && !sharesNoMember(joint)
}

// leastSet returns the conjunct whose value set the position lowers to where
// the conjuncts' sets share no member and none lies within the others: the
// keywords beside the allOf where they state one, as competing keywords elect
// it there, else the entry whose set renders least, so no order of the
// entries decides, and nil where only a $ref's target states one.
func leastSet(conjuncts []conjunct) *conjunct {
	var least *conjunct
	var leastText string
	for i := range conjuncts {
		cj := &conjuncts[i]
		if !cj.read.fixed || cj.entry != nil && cj.entry.schema.Ref != nil {
			continue
		}
		if cj.entry == nil {
			return cj
		}
		text, err := annotation.RawFromNode(cj.schema.Node)
		if least == nil || err == nil && string(text) < leastText {
			least, leastText = cj, string(text)
		}
	}
	return least
}

// composingElected returns the conjunct elected where the conjuncts of schema
// would otherwise compose: a value set one states (setElected), else, where
// they share a value (contradicts says not), a union standing alone
// (soleUnion), and nil where neither is.
func composingElected(loweringContext lowering.Ctx, admissionReaderValue *admissionReader, schema *statement.Schema, conjuncts []conjunct, contradicts bool) *conjunct {
	if set := setElected(admissionReaderValue, schema, conjuncts); set != nil || contradicts {
		return set
	}
	return soleUnion(loweringContext, schema, conjuncts)
}

// soleUnion returns the inline conjunct writing the union the position is,
// nothing beside it conjoining with it, as hasUnionSiblings reads one written
// at the position (docs/compilers/openapi.md#union-beside-structure): one
// conjunct writes a union (unionEntries) and nothing else conjoins with it
// (standsAlone).
func soleUnion(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct) *conjunct {
	unions := unionEntries(schema, conjuncts)
	if len(unions) != 1 || !standsAlone(loweringContext, schema, conjuncts, unions, unions[0]) {
		return nil
	}
	return unions[0]
}

// unionPair returns the conjunct writing the union the position elects where
// its conjuncts write a oneOf and an anyOf, on one inline entry or one each on
// two, and nothing else conjoining with them (standsAlone): the
// position is then one schema writing both
// (docs/compilers/openapi.md#competing-keywords), whatever the kinds their
// branches admit.
func unionPair(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct) *conjunct {
	unions := unionEntries(schema, conjuncts)
	elected := pairElected(loweringContext, schema, unions)
	if elected == nil || !standsAlone(loweringContext, schema, conjuncts, unions, elected) {
		return nil
	}
	return elected
}

// pairElected returns the conjunct of unions whose union the position elects
// where they write one oneOf and one anyOf between them: the one entry
// writing both, which elects within itself (unionBranches), or of two entries
// the one whose branches declare shape against the position, the oneOf's where
// both or neither do, as anyOfElected reads one schema; else nil.
func pairElected(loweringContext lowering.Ctx, schema *statement.Schema, unions []*conjunct) *conjunct {
	if len(unions) == 1 {
		if choice := unions[0].schema.ChoiceKeywords(); len(choice.OneOf) > 0 && len(choice.AnyOf) > 0 {
			return unions[0]
		}
		return nil
	}
	if len(unions) != 2 {
		return nil
	}
	one, other := unions[0], unions[1]
	if len(one.schema.ChoiceKeywords().OneOf) == 0 {
		one, other = other, one
	}
	oneOf, anyOf := one.schema.ChoiceKeywords(), other.schema.ChoiceKeywords()
	if len(oneOf.AnyOf) > 0 || len(oneOf.OneOf) == 0 || len(anyOf.OneOf) > 0 || len(anyOf.AnyOf) == 0 {
		return nil
	}
	if !setsDeclareShape(loweringContext, schema, one.schema, oneOf.OneOf) && setsDeclareShape(loweringContext, schema, other.schema, anyOf.AnyOf) {
		return other
	}
	return one
}

// pairedWith returns the conjunct the refinement elects where elected writes
// one union of a oneOf and an anyOf written one each on two inline entries
// (pairEntries): of the two, the one competing keywords prefer at schema
// (pairElected), as one schema writing both elects, not the one the kinds of
// the conjuncts favour (docs/compilers/openapi.md#competing-keywords). Else it
// is elected. pairEntries finds one oneOf and one anyOf, so pairElected
// returns one of them.
func pairedWith(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, elected *conjunct) *conjunct {
	unions := pairEntries(schema, conjuncts)
	if !slices.Contains(unions, elected) {
		return elected
	}
	return pairElected(loweringContext, schema, unions)
}

// nullPairBody returns the conjunct a position elects where the oneOf and the
// anyOf written for it admit null alone (pairNullAlone) and its conjuncts
// share that null: the first entry writing no union that says what the
// position is, so the position is a use of that body keeping both, as a $ref
// body is elected by its vote (docs/compilers/openapi.md#allof-refinement).
// It is elected, the conjunct elected without it, where none is.
func nullPairBody(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, joint admitted, elected *conjunct) *conjunct {
	if !joint.reachable() || !pairNullAlone(loweringContext, schema) {
		return elected
	}
	for i := range conjuncts {
		if cj := &conjuncts[i]; cj.entry != nil && cj.says && !declaresUnion(cj.schema) {
			return cj
		}
	}
	return elected
}

// composesNullPair reports whether the body nullPairBody finds for a position
// not setting its unions aside admits objects alone, null aside: the allOf
// then composes it keeping both, its Model standing at the position as the
// schema writing all three flat does
// (docs/compilers/openapi.md#union-beside-structure).
func composesNullPair(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, joint admitted, aside bool) bool {
	body := nullPairBody(loweringContext, schema, conjuncts, joint, nil)
	return !aside && body != nil && body.read.kinds&^kindNull == kindObject
}

// pairEntries returns the two inline entries writing a union, one a oneOf
// and the other an anyOf, where they are the only conjuncts writing one, and
// nil otherwise.
func pairEntries(schema *statement.Schema, conjuncts []conjunct) []*conjunct {
	if declaresUnion(schema) {
		return nil
	}
	var unions []*conjunct
	for i := range conjuncts {
		cj := &conjuncts[i]
		if cj.entry != nil && cj.entry.schema.Ref == nil && !cj.entry.wrapper && declaresUnion(cj.schema) {
			unions = append(unions, cj)
		}
	}
	if len(unions) != 2 || writesBothUnions(unions[0].schema) || writesBothUnions(unions[1].schema) ||
		(len(unions[0].schema.ChoiceKeywords().OneOf) > 0) == (len(unions[1].schema.ChoiceKeywords().OneOf) > 0) {
		return nil
	}
	return unions
}

// pairHeld is what the position lowering to principal admits: what principal
// does, and where it writes one union of a pair on two entries (pairEntries,
// pairElected), what the union passed over admits too, as one schema writing
// both holds both.
func pairHeld(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, principal *conjunct) admitted {
	held := heldBy(loweringContext, schema, principal)
	unions := pairEntries(schema, conjuncts)
	if !slices.Contains(unions, principal) || pairElected(loweringContext, schema, unions) != principal {
		return held
	}
	other := unions[0]
	if other == principal {
		other = unions[1]
	}
	return held.and(heldBy(loweringContext, schema, other))
}

// unionEntries returns the conjuncts writing a union where each is an inline
// entry writing no allOf of its own, schema writes no union and no conjunct is
// a $ref, and nil otherwise. The unions are looked for first, as most composing
// allOfs write none.
func unionEntries(schema *statement.Schema, conjuncts []conjunct) []*conjunct {
	if declaresUnion(schema) {
		return nil
	}
	var unions []*conjunct
	for i := range conjuncts {
		cj := &conjuncts[i]
		switch {
		case cj.entry == nil || cj.entry.schema.Ref == nil && !declaresUnion(cj.schema):
		case cj.entry.schema.Ref != nil || cj.entry.wrapper:
			return nil
		default:
			unions = append(unions, cj)
		}
	}
	return unions
}

// standsAlone reports whether nothing beside unions, the conjuncts
// writing them, conjoins with them, elected writing the one the position is: no
// other conjunct writes a discriminator, which routes that union, and each
// keyword a conjunct writes that a variant would carry (siblingKeywords), an
// allOf aside, every branch of each union says (branchesSay), a union declaring
// shape against the rest where one is written.
func standsAlone(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, unions []*conjunct, elected *conjunct) bool {
	written := false
	for i := range conjuncts {
		cj := &conjuncts[i]
		if cj != elected && cj.schema.Discriminator() != nil {
			return false
		}
		keys := slices.DeleteFunc(siblingKeywords(cj.schema), func(k string) bool { return k == "allOf" })
		if len(keys) == 0 {
			continue
		}
		for _, conjunct := range unions {
			said := branchesSay(loweringContext, conjunct.schema, cj.schema)
			if slices.ContainsFunc(keys, func(k string) bool { return !slices.Contains(said, k) }) {
				return false
			}
		}
		written = true
	}
	return !written || slices.ContainsFunc(unions, func(conjunctValue *conjunct) bool {
		choice := conjunctValue.schema.ChoiceKeywords()
		return setsDeclareShape(loweringContext, schema, conjunctValue.schema, choice.OneOf, choice.AnyOf)
	})
}

// pastAlone reports whether conjuncts, read past a cap, still refine: the
// election weighs one $ref and nothing else (soleRef), so it compares no two
// readings, which is all a cap stops. What it leaves open is whether the
// conjunction admits a value, read through the target's kinds, whole past a
// cap, null aside, and not asked of a use saying nothing more (one), as within
// the caps (docs/compilers/openapi.md#allof-refinement).
func pastAlone(loweringContext lowering.Ctx, conjuncts []conjunct, one bool) bool {
	ref := soleRef(conjuncts)
	if ref == nil {
		return false
	}
	kinds, _ := lowersTo(loweringContext, ref.entry.schema)
	return one || kinds != 0
}

// notedRef returns soleRef's $ref where every other conjunct writes nothing
// past its kinds but notes and extensions (saying), as a cut read's one
// conjunct left is the position (cutRead), and nil otherwise.
func notedRef(conjuncts []conjunct) *conjunct {
	ref := soleRef(conjuncts)
	if ref == nil || len(saying(conjuncts)) != 1 {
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
		cj := &conjuncts[i]
		isRef := cj.entry != nil && cj.entry.schema.Ref != nil
		switch {
		case isRef && ref == nil:
			ref = cj
		case isRef || cj.says || !cj.read.admitsEverything():
			return nil
		}
	}
	return ref
}

// markBeaten marks in votes how each $ref of electable stood once principal
// was elected: beaten by a $ref principal, outside the value set elected for
// conjuncts that contradict one another, or, where value sets sharing no
// member leave no conjunct the principal (undecided), apart.
func markBeaten(admissionReaderValue *admissionReader, votes []refCandidacy, electable []*conjunct, principal *conjunct, contradicts, undecided bool) {
	for _, cj := range electable {
		switch {
		case undecided:
			votes[cj.at] = refApart
		case cj != principal && principal.entry != nil && principal.entry.schema.Ref != nil:
			votes[cj.at] = refNarrowed
		case contradicts && !admissionReaderValue.within(principal.read, cj.read):
			votes[cj.at] = refOutsideSet
		}
	}
}

// setElected returns the conjunct stating a value set that is elected before
// a composition: of the sets lying within every other stated, the one untie
// picks among sets alike, and nil where none states one, none lies within the
// rest, or untie elects none. A $ref's target is no statement of the
// position's. A set its own keywords leave no value is read as the keyword
// competing keywords pick (competingSet), so it lowers alike beside the allOf
// and on an entry, `enum: []` on an entry included, the closed empty Enum the
// competing keywords elect beside the allOf.
func setElected(admissionReaderValue *admissionReader, schema *statement.Schema, conjuncts []conjunct) *conjunct {
	var sets []*conjunct
	for i := range conjuncts {
		cj := &conjuncts[i]
		bs := schema
		if cj.entry != nil {
			bs = cj.entry.schema.Schema
		}
		inline := cj.entry == nil || cj.entry.schema.Ref == nil
		if !inline || !enumWritten(bs) && bs.Const() == nil {
			continue
		}
		if !cj.read.reachable() {
			cj.read = competingSet(admissionReaderValue, bs)
		}
		// `enum: []` beside the allOf is a set only beside another set
		// (emptySetApart); alone it is the dispatch's (competing keywords).
		besideEmpty := cj.entry == nil && writesEmptyEnum(bs) && setsStated(conjuncts) > 1
		if cj.read.fixed && (cj.read.reachable() || (cj.entry != nil || besideEmpty) && len(cj.read.values) == 0) {
			sets = append(sets, cj)
		}
	}
	within := slices.DeleteFunc(slices.Clone(sets), func(cj *conjunct) bool {
		return slices.ContainsFunc(sets, func(conjunctValue *conjunct) bool {
			return conjunctValue != cj && !admissionReaderValue.setWithin(cj.read, conjunctValue.read)
		})
	})
	if len(within) == 0 {
		return nil
	}
	if elected := untie(admissionReaderValue, conjuncts, strongest(within)); slices.Contains(within, elected) {
		return elected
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

// restKinds returns the kinds s lowers to with the union it writes beside
// its allOf left out, and whether the kind-inference policy read them: what
// its own keywords (ownKinds) and comp's entries declare, else claim, as the
// run's admission settles a statement's (settleKinds). No build computes the
// kinds of a schema less its union, so none can return them.
func restKinds(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) (kindSet, bool) {
	var rest admission
	rest.firm, rest.claims = ownKinds(loweringContext, schema)
	for _, entry := range comp.entries {
		bs := entry.schema.Schema
		if entry.schema.Ref == nil && declaresUnion(bs) {
			// An entry's union is the one left out, as s's own (entryUnionsApart).
			var own admission
			own.firm, own.claims = ownKinds(loweringContext, bs)
			rest.conjoinKinds(&own)
			continue
		}
		rest.conjoinKinds(composedEntryAdmission(loweringContext, schema, entry.schema))
	}
	rest.settleKinds()
	return rest.kinds, rest.inferred
}

// voteRefs returns how each $ref conjunct stands where the position lowers to
// kinds, declared unless inferred, indexed by entry, and the conjuncts of
// those that may be the principal. The position says what it is where those
// kinds are declared, or where a conjunct names a kind, a union beside the
// allOf among them. A $ref admitting every kind beside other conjuncts stands
// as refConjunct read it.
func voteRefs(loweringContext lowering.Ctx, conjuncts []conjunct, kinds kindSet, inferred bool, entries int) ([]refCandidacy, []*conjunct) {
	says := !inferred && kinds != anyInstance || slices.ContainsFunc(conjuncts, func(cj conjunct) bool { return cj.says })
	votes := make([]refCandidacy, entries)
	var electable []*conjunct
	for i := range conjuncts {
		cj := &conjuncts[i]
		if cj.entry == nil || cj.entry.schema.Ref == nil {
			continue
		}
		votes[cj.at] = cj.neutral
		if cj.neutral == 0 {
			votes[cj.at] = voteOf(loweringContext, kinds, says, cj)
		}
		if votes[cj.at] == refCandidateForDecidingConjunct {
			electable = append(electable, cj)
		}
	}
	return votes, electable
}

// voteOf returns how the $ref conjunct ref stands where the position lowers
// to kinds and says, or not, what it is. What the document declares decides
// first (docs/compilers/openapi.md#policies): before a kind the policy reads
// off the target's shape keywords where kinds hold one, null aside, that it
// leaves out, as the target then admits that kind whole, and before a target
// admitting every kind, which says nothing of what the position is.
func voteOf(loweringContext lowering.Ctx, kinds kindSet, says bool, ref *conjunct) refCandidacy {
	target, targetInferred := lowersTo(loweringContext, ref.entry.schema)
	switch {
	case targetInferred && (kinds&^kindNull&^target != 0 || kinds&target == 0):
		return refInferredApart
	case !targetInferred && target == anyInstance && says:
		return refAdmitsEvery
	default:
		return refCandidateForDecidingConjunct
	}
}

// readThrough returns the index of the $ref entry a use of the position reads
// on through: the principal where it is a $ref, else the one $ref written, -1
// where none or several are.
func readThrough(conjuncts []conjunct, principal *conjunct) int {
	if principal.entry != nil && principal.entry.schema.Ref != nil {
		return principal.at
	}
	ref := -1
	for _, cj := range conjuncts {
		if cj.entry == nil || cj.entry.schema.Ref == nil {
			continue
		}
		if ref >= 0 {
			return -1
		}
		ref = cj.at
	}
	return ref
}

// heldBy returns what the position schema, lowering to the conjunct
// principal, admits: what the node an entry lowers to admits as schema's allOf
// reads it (asLowered, composedEntryAdmission), and what the keywords beside
// the allOf admit where none is the principal.
func heldBy(loweringContext lowering.Ctx, schema *statement.Schema, principal *conjunct) admitted {
	if principal.entry == nil {
		return principal.read
	}
	return asLowered(composedEntryAdmission(loweringContext, schema, principal.entry.schema), principal.read)
}

// refinableEntries reports whether every entry of comp can be read as a
// conjunct of a refinement: none nests past the flattening depth or is
// `false`, and no more state something than the election compares, a `true`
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

// conjuncts reads s's own keywords, then each entry of comp but a `true`,
// which says nothing, then a union s writes beside the allOf as part of its
// own keywords, as on an inline entry. A union sharing no kind with the rest,
// one of null alone beside a rest admitting no null among them, is left out,
// which the second result reports. A wrapper's own keywords are
// read alone: its entries are conjuncts of their own. alone marks a use of
// one $ref saying nothing more (usesOneRef), whose read is the target's.
func (w *admissionReader) conjuncts(schema *statement.Schema, comp allOfComposition, alone bool) ([]conjunct, bool) {
	out := make([]conjunct, 0, 1+len(comp.entries))
	claims := inferredClaims(w.c, schema)
	own := conjunct{read: w.written(schema, w.nullable), schema: schema, says: saysReadKind(w.c, schema) || claimsAll(w.c, schema, claims), at: -1}
	if nullIdiom(w.c, schema) {
		// The null is the reference's, which the policy widens (nulls.widenRef).
		own.read.kinds, own.says = kindAny, false
	}
	out = append(out, own)
	for i := range comp.entries {
		entry := &comp.entries[i]
		bs := entry.schema.Schema
		switch {
		case !stated(bs):
		case entry.schema.Ref != nil:
			read, neutral := w.refConjunct(schema, entry.schema, alone)
			out = append(out, conjunct{entry: entry, at: i, read: read, schema: bs, neutral: neutral})
		default:
			out = append(out, conjunct{entry: entry, at: i, read: inlineConjunct(w, bs), schema: bs,
				says: saysReadKind(w.c, bs) || declaresUnion(bs) || claimsAll(w.c, bs, claims), form: unionForm(bs)})
		}
	}
	if !declaresUnion(schema) {
		return out, w.entryUnionsApart(schema, comp, out)
	}
	union, rest := unionsIn(w, schema), out[0].read
	for _, cj := range out[1:] {
		rest = rest.and(cj.read)
	}
	if rest.reachable() && (pairSharesNoValue(w.c, schema) && pairApartBeside(rest) || union.kinds != 0 && rest.kinds&union.kinds == 0) {
		return out, true
	}
	out[0].read, out[0].says, out[0].form = out[0].read.and(union), true, unionForm(schema)
	return out, false
}

// entryUnionsApart reports whether the unions comp's inline entries write
// leave nothing beside a rest that admits a value and is no object: a oneOf
// and an anyOf sharing no value (pairApart), or unions sharing no kind with
// that rest. No instance satisfies them, so the position lowers as the rest
// does, as beside the allOf (unionAside); each such entry of out is then read
// by its own keywords alone. Beside a rest of objects alone, null aside, the
// allOf composes as it would anyway.
func (w *admissionReader) entryUnionsApart(schema *statement.Schema, comp allOfComposition, out []conjunct) bool {
	rest, unions := out[0].read, admitted{kinds: kindAny}
	var holders []int
	for i := 1; i < len(out); i++ {
		cj := &out[i]
		if cj.entry == nil || cj.entry.schema.Ref != nil || !declaresUnion(cj.schema) {
			rest = rest.and(cj.read)
			continue
		}
		rest = rest.and(w.written(cj.schema, w.nullable))
		unions = unions.and(unionsIn(w, cj.schema))
		holders = append(holders, i)
	}
	if len(holders) == 0 || w.incomplete() || !rest.reachable() || !pairApartBeside(rest) {
		return false
	}
	noKind := unions.kinds != 0 && rest.kinds&unions.kinds == 0
	if !noKind && (!writesUnionPair(schema, comp) || pairApart(w.c, schema) == nil) {
		return false
	}
	for _, i := range holders {
		bs := out[i].schema
		out[i].read, out[i].says, out[i].form = w.written(bs, w.nullable), saysKind(bs), formWords
	}
	return true
}

// pairApartBeside reports whether a oneOf and an anyOf sharing no value
// (pairApart) lower apart from a rest admitting rest: one neither every kind,
// where the two stand alone (unionPair), nor objects alone, null aside, where
// the allOf composes the Model keeping both.
func pairApartBeside(rest admitted) bool {
	return rest.kinds != kindAny && rest.kinds&^kindNull != kindObject
}

// inferredClaims returns the kinds schema lowers to, null aside, where the
// kind-inference policy read them off the claims of its conjuncts, and none
// where schema or a conjunct declares a kind.
func inferredClaims(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	if !inferred {
		return 0
	}
	return kinds &^ kindNull
}

// claimsAll reports whether the keywords schema writes itself claim every kind of
// claims, the kinds the position lowers to by the kind-inference policy
// (inferredClaims): schema then says what kind of value the position is, as one
// writing that `type` would, so `{allOf: [{items: X}]}` is a use of the list
// its entry is, as `{items: X}` is one (docs/compilers/openapi.md#shape-applicator).
func claimsAll(loweringContext lowering.Ctx, schema *statement.Schema, claims kindSet) bool {
	return claims != 0 && claims&^claimedKinds(loweringContext, schema) == 0
}

// inlineConjunct is what bs, an inline entry, admits as w reads it: its own
// keywords and the oneOf and anyOf it writes, whose branches name the kinds it
// admits. Its allOf is read apart, since its entries are conjuncts of their
// own.
func inlineConjunct(admissionReaderValue *admissionReader, bs *statement.Schema) admitted {
	read := admissionReaderValue.written(bs, admissionReaderValue.nullable)
	if declaresUnion(bs) {
		read = read.and(unionsIn(admissionReaderValue, bs))
	}
	return read
}

// refConjunct is what the $ref conjunct st of position admits in an
// election: what its target does (admissionReader.of), and every kind where
// it leads round a loop of references back to position, or, beside other
// conjuncts, alone being false, names nothing: such a $ref cuts nothing, so
// the rest decides (docs/compilers/openapi.md#allof-refinement). The second
// result is how such a $ref stands, and zero for any other.
func (w *admissionReader) refConjunct(position *statement.Schema, st *statement.Statement, alone bool) (admitted, refCandidacy) {
	switch {
	case !namesReferent(w.c, st):
		if !alone {
			return admitted{kinds: kindAny}, refNamesNothing
		}
	case leadsBackTo(w.c, st, position):
		return admitted{kinds: kindAny}, refAround
	}
	return w.of(st), 0
}

// leadsBackTo reports whether st's $ref, followed through each target that is
// a use of one $ref saying nothing more (oneRefOf) or a link of one
// (linkRefOf), lands back on position: a loop of references admitting, by
// kind, what position writes alone. Each statement is followed once.
func leadsBackTo(loweringContext lowering.Ctx, st *statement.Statement, position *statement.Schema) bool {
	seen := map[*statement.Statement]bool{}
	for target, _ := declaredOf(loweringContext, st); target != nil && !seen[target]; target, _ = declaredOf(loweringContext, target) {
		if target.Schema == position {
			return true
		}
		seen[target] = true
		next := oneRefOf(loweringContext, target)
		if next == nil {
			next = linkRefOf(loweringContext, target)
		}
		if target = next; target == nil {
			return false
		}
	}
	return false
}

// refersBackTo reports whether st's $ref, followed through each target
// writing a $ref, beside other keys or alone, or a link of one (linkRefOf),
// lands back on position. It asks no target whether it is a use
// (leadsBackTo), as usesOneRef reads it. Each statement is followed once.
func refersBackTo(loweringContext lowering.Ctx, st *statement.Statement, position *statement.Schema) bool {
	seen := map[*statement.Statement]bool{}
	for target, _ := declaredOf(loweringContext, st); target != nil && !seen[target]; target, _ = declaredOf(loweringContext, target) {
		if target.Schema == position {
			return true
		}
		seen[target] = true
		switch link := linkRefOf(loweringContext, target); {
		case target.Ref != nil:
		case target.BesideRef != nil:
			target = loweringContext.Statements().Read(target.BesideRef)
		case link != nil:
			target = link
		default:
			return false
		}
	}
	return false
}

// oneRefOf returns the statement of the $ref st is a use of, saying nothing
// more: st itself where it writes one, else the one $ref entry of an allOf it
// writes with nothing else (usesOneRef), and nil otherwise.
func oneRefOf(loweringContext lowering.Ctx, st *statement.Statement) *statement.Statement {
	if st.Ref != nil {
		return st
	}
	comp := allOfEntries(loweringContext, st.Schema, "")
	if !usesOneRef(loweringContext, st.Schema, comp) {
		return nil
	}
	return oneQuietRef(comp)
}

// saysReadKind reports whether schema says what kind of value its instance is
// (saysKind) by what the reading reads: a value set no reading converts says
// nothing (admissionReader.valueSet).
func saysReadKind(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if writesUnreadValueSet(loweringContext, schema) {
		return writesType(schema)
	}
	return saysKind(schema)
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

// nullIdiom reports whether schema writes beside its $ref a type naming null
// alone, which the nullable-inference policy reads as that reference or null
// (docs/compilers/openapi.md#nullable): the null widens the reference rather
// than conjoining with it, so the type says nothing else of the position.
func nullIdiom(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return schema.BesideRef != nil && loweringContext.NullableInference.Honours() && writesType(schema) && len(effectiveTypes(schema)) == 0
}

// saysKind reports whether schema writes what kind of value it admits.
func saysKind(schema *statement.Schema) bool {
	return writesType(schema) || enumWritten(schema) || schema.Const() != nil
}

// disjoint reports whether the conjuncts share no value. Where one writes a
// union or states a value set, a null they all admit is no value a type is
// left to describe, unless a conjunct admits nothing else, the two entries of
// a pair (pairEntries) read together as one schema writing both is; any other
// conjuncts admitting null alone together are the null type, decided before
// (nullJoint). Such an allOf stays a composition, and
// docs/compilers/openapi.md#allof-refinement says which report each
// contradiction gets.
func disjoint(joint admitted, conjuncts []conjunct, pair []*conjunct) bool {
	if !joint.reachable() {
		return true
	}
	if joint.kinds != kindNull || len(pair) == 2 && pair[0].read.and(pair[1].read).kinds == kindNull {
		return false
	}
	return !slices.ContainsFunc(conjuncts, func(cj conjunct) bool { return cj.read.kinds == kindNull })
}
