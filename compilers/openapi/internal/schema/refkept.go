// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// outcomeKeeps is what a position that lowered to a reference keeps verbatim: the
// unread keywords it wrote, described by shape where no refinement decided it,
// the value bounds of those text of another kind holds none of (text), the
// $ref entries of its allOf its lowering left unread, what its inline entries
// keep (entryKeeps), the null branches a collapsed union lifts that say more
// than their null (nullBranchKeeps), and the union keywords beside the allOf it
// keeps as validation logic, their branches declaring no shape (keptUnion).
type outcomeKeeps struct {
	keywords   []string
	text       []string
	shape      string
	comp       allOfComposition
	refEntries []keptRefEntry
	entries    []keptEntry
	nulls      []keptNullBranch
	validation []string
	// refined marks a refinement deciding the position, which choosing
	// principal, nil for none, describes it (refinedShape).
	refined   bool
	principal *allOfEntry
	// allOfWhole marks an allOf kept whole, past the flattening depth, each
	// entry nesting past it reported where written (entriesCut).
	allOfWhole bool
	// cutBy names the bound that cut the reading of a refinement choosing no
	// entry, reported once at the position for every conjunct kept (cutRead).
	cutBy string
	// textIntersection is what the conjuncts of the bounds of the node carrying
	// text of another kind the position lowers to intersect in
	// (boundHomes.textIntersection), and root what that text is of.
	textIntersection textBoundIntersection
	root             boundRoot
	// setsApart marks a refinement whose value sets share no member, which its
	// one warning reports, so no conjunct keeping one reports it apart, and
	// setsBesideEmpty one whose `enum: []` is the one fact beside sets sharing
	// a value, each kept as written under the empty enum's one warning
	// (emptyEnumBeside).
	setsApart, setsBesideEmpty bool
}

// keptRefEntry is one $ref entry of an allOf a refinement keeps whole, the
// position having lost it, and how it fared in the choice (refChoiceReasonOf).
type keptRefEntry struct {
	entry        allOfEntry
	choiceReason refChoiceReason
}

// holdsAny reports whether k keeps anything.
func (k outcomeKeeps) holdsAny() bool {
	return len(k.keywords) > 0 || len(k.text) > 0 || len(k.refEntries) > 0 || len(k.nulls) > 0 || len(k.validation) > 0 ||
		slices.ContainsFunc(k.entries, keptEntry.keeps)
}

// keepsAtOutcome returns what the position schema is written at keeps, having
// lowered to target: what a refinement keeps (refinedKeeps), or what any
// other outcome lowering to a reference keeps unread (referenceOutcomeKeeps).
func keepsAtOutcome(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) outcomeKeeps {
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if !refined {
		return referenceOutcomeKeeps(loweringContext, schema, target, pointer)
	}
	return refinedKeeps(loweringContext, schema, refinement, target, pointer)
}

// refinedKeeps returns what the position schema, written at pointer and
// lowered to target, keeps where refinement decides it: the allOf whole past
// the flattening depth, else the keywords and unions written beside the allOf
// it leaves unread, the null branches a collapsed principal lifts, and what
// each entry keeps (entryUnreadKeywords).
func refinedKeeps(loweringContext lowering.Ctx, schema *statement.Schema, refinement refinement, target ir.TypeRef, pointer jsontext.Pointer,
) outcomeKeeps {
	keeps := outcomeKeeps{comp: refinement.comp, refined: true, principal: refinement.principal, cutBy: refinement.cutBy,
		setsApart: refinement.sharesNoMember, setsBesideEmpty: refinement.emptyEnumType != ""}
	if decisionOf(loweringContext, schema).outcome == decisionRefinesKeepingAllOfWhole {
		keeps.keywords, keeps.allOfWhole = []string{"allOf"}, true
		return keeps
	}
	typed := refinedValueType(loweringContext, refinement, schema, pointer)
	homes := homesAt(loweringContext, schema, target, pointer)
	keeps.textIntersection, keeps.root = homes.textIntersection, homes.root
	principalBuiltPositionNode := inlinePrincipalBuiltPositionNode(loweringContext, refinement, target, pointer)
	admissionReader := newAdmissionReader(loweringContext)
	position := refinedPosition{loweringContext: loweringContext, admissionReader: &admissionReader, schema: schema, pointer: pointer,
		refinement: refinement, homes: homes, typed: typed, flattenedEntries: allOfEntryFoldingOf(loweringContext, schema), principalBuiltPositionNode: principalBuiltPositionNode,
		collapsed: collapsedPrincipal(loweringContext, refinement, schema), constChosen: chosenSetKeyword(refinement, schema) == "const"}
	if refinement.principal != nil {
		degraded, validation := keptUnion(loweringContext, schema)
		if principalBuiltPositionNode {
			// A union the position writes as the principal building its node
			// does is one writing, the principal's (refinedUnread).
			principalSchema := refinement.principal.schema.Schema
			alike := func(key string) bool { return keyWrittenAlike(schema, principalSchema, key) }
			degraded, validation = slices.DeleteFunc(degraded, alike), slices.DeleteFunc(validation, alike)
		}
		keeps.text, keeps.keywords = textBoundsOf(refinedUnread(loweringContext, refinement, schema, typed, homes, principalBuiltPositionNode), homes.otherText)
		keeps.keywords = append(keeps.keywords, refinement.besideRef.keptContent(schema)...)
		keeps.keywords, keeps.validation = append(keeps.keywords, degraded...), validation
	} else {
		// The keywords beside the allOf decide, and its own unions, which no
		// lowering of them reads, are kept as beside a principal.
		keeps.keywords, keeps.validation = keptUnion(loweringContext, schema)
	}
	if position.collapsed {
		keeps.nulls = nullBranchKeeps(loweringContext, schema, refinement.principal.schema.Schema, refinement.principal.pointer)
	}
	unreadKeywordsByEntry, refEntries := entryUnreadKeywords(position)
	keeps.refEntries = refEntries
	keeps.entries = entryKeeps(loweringContext, schema, refinement.comp, func(i int) []string { return unreadKeywordsByEntry[i] }, position.flattenedEntries,
		isAdditionalProperties)
	finishEntryKeeps(position, keeps.entries)
	return keeps
}

// entryUnreadKeywords returns, by index, what each inline entry of position's
// refinement writes that is read nowhere it lowered (unreadKeywordRead), and
// the $ref entries it keeps whole (keepsRef), each with how it was weighed as a
// candidate for the principal (refChoiceReason).
func entryUnreadKeywords(position refinedPosition) (unreadKeywordsByEntry [][]string, refEntries []keptRefEntry) {
	loweringContext, schema, refinement := position.loweringContext, position.schema, position.refinement
	loopHop := hopsALoopAlone(loweringContext, schema, refinement.comp)
	undecided := undecidedKinds(loweringContext, refinement, schema)
	unreadKeywordsByEntry = make([][]string, len(refinement.comp.entries))
	for i, entry := range refinement.comp.entries {
		// A $ref principal keeps what is written beside it on its alias. An
		// entry written as the principal is says nothing it does not. An inline
		// principal at the position had its unread keywords kept on
		// the node, which keeps the rest as any conjunct's.
		if refinement.principalIs(entry) && entry.schema.Ref != nil || principalWrittenTwice(position.admissionReader, refinement, entry) {
			continue
		}
		switch {
		case conjoinedEntry(loweringContext, schema, entry):
			// Each variant of the union conjoins it, as an allOf of the two.
		case keepsRef(refinement, entry, loopHop):
			refEntries = append(refEntries, keptRefEntry{entry: entry, choiceReason: refinement.refChoiceReasons[i]})
		case entry.schema.Ref != nil:
			// The empty enum within its target is the one fact: the target says
			// its own (emptyEnumBeside).
		case stated(entry.schema.Schema):
			unreadKeywordsByEntry[i] = inlineEntryUnreadKeywords(position, entry, i, undecided)
		}
	}
	return unreadKeywordsByEntry, refEntries
}

// inlineEntryUnreadKeywords returns what entry, the inline allOf entry of
// position at index at, writes that is read nowhere the position lowered
// (unreadKeywordRead), undecided being the kinds the node of an allOf choosing
// no entry is typed by (undecidedKinds).
func inlineEntryUnreadKeywords(position refinedPosition, entry allOfEntry, at int, undecided kindSet) []string {
	entrySchema := entry.schema.Schema
	entryBuiltPositionNode := position.principalBuiltPositionNode && position.refinement.principalIs(entry)
	read := unreadKeywordRead(position, entry, at)
	if !entryBuiltPositionNode && (passesOverEnum(entrySchema) || position.constChosen && !position.refinement.principalIs(entry)) {
		// The principal's node keeps what it passes over (keepUnusedCombinatorReports).
		// An enum a const passes over, the conjunct's own or one chosen
		// elsewhere, is kept as the same schema written alone keeps it,
		// whatever the value set says.
		read = read.without("enum")
	}
	if undecided != 0 && writesType(entrySchema) && writtenKinds(entrySchema, position.admissionReader.nullable)&^kindNull == undecided {
		// A type naming exactly the kinds the node is typed by, null aside,
		// says nothing beyond it: the node is what the type names. A type
		// naming more is kept.
		read = read.also("type")
	}
	if entryBuiltPositionNode && patternBeside(position.schema, entrySchema, position.homes) {
		// One field holds one pattern, the position's, so the principal's is
		// an unread keyword where the two disagree (ConstraintsOf).
		read = read.without("pattern")
	}
	return unmergedEntryKeys(entrySchema, read)
}

// refinedPosition is the position schema, written at pointer, that refinement
// decides, as what it keeps is read: the type of the value set its principal
// lowered to (refinedValueType), the homes its node holds (homesAt), what its
// entries fold, whether an inline principal built the node the position owns
// (inlinePrincipalBuiltPositionNode) or collapsed to a reference
// (collapsedPrincipal), whether a const chosen passes an enum over, and the
// reader of what conjuncts admit.
type refinedPosition struct {
	loweringContext                                    lowering.Ctx
	admissionReader                                    *admissionReader
	schema                                             *statement.Schema
	pointer                                            jsontext.Pointer
	refinement                                         refinement
	homes                                              boundHomes
	typed                                              setType
	flattenedEntries                                   allOfEntryFolding
	principalBuiltPositionNode, collapsed, constChosen bool
}

// keepsRef reports whether the refinement refinementValue keeps the $ref
// entry allOfEntryValue writes: every one it does not lower from, but beside
// an empty enum lying within its target, the one fact (emptyEnumBeside), and
// on a loop's hop saying nothing more, loopHop (hopsALoopAlone).
func keepsRef(refinementValue refinement, allOfEntryValue allOfEntry, loopHop bool) bool {
	return allOfEntryValue.schema.Ref != nil && refinementValue.emptyEnumType == "" && !loopHop
}

// hopsALoopAlone reports whether schema, whose flattened conjuncts are comp,
// is a hop of a loop of references saying nothing more: each conjunct a $ref
// lying on the loop, and schema stating nothing beside them. It keeps none of
// them, as a bare $ref on a loop keeps none
// (docs/compilers/openapi.md#reference-cycles).
func hopsALoopAlone(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) bool {
	return holdsNothing(schema, besideOneRef{nullableDeclares: nullableDeclares(loweringContext, schema, nullIdiomConjunction(loweringContext, schema))}) &&
		!slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool { return !onLoop(entry.schema) })
}

// finishEntryKeeps says of each of entries, what the refinement of position
// keeps of its conjuncts, the value bounds the position's node or holder,
// holding its homes, keeps verbatim, its value text of another kind, whether
// its content vocabulary is kept beside a $ref as a format is
// (keepsContentOf), why a union it keeps is no variant's, and where a const
// chosen passes its enum over, the position's pointer.
func finishEntryKeeps(position refinedPosition, entries []keptEntry) {
	homes := position.homes
	pair := writesUnionPair(position.schema, position.refinement.comp)
	for i := range entries {
		entries[i].text, entries[i].root = homes.otherText|homes.heldText, homes.root
		entries[i].contentKeptBeside = position.refinement.besideRef.keepsContentOf(entries[i].entry.schema.Schema)
		entries[i].unionWhy = entryUnionWhy(position.loweringContext, position.schema, position.refinement, entries[i], pair)
		if position.constChosen {
			entries[i].passedOverAt = position.pointer
		}
	}
}

// entryUnionWhy says why a union keptEntryValue, an entry of the
// allOf schema writes, keeps is no variant's, where the entry is the value set
// refinementValue lowers to: the same union written beside the allOf with
// that set is co-declared with it, and says so (lowerCoDeclaredUnion). It is
// "" where the entry is no such set, its union kept as any keyword its node has
// no home for, as written beside the allOf, or where a pair's choice passes
// it over (pair), which is reported as what the position lowered to
// (refinedShape); where no branch of the chosen union lives, foldedUnionWhy.
func entryUnionWhy(loweringContext lowering.Ctx, schema *statement.Schema, refinementValue refinement, keptEntryValue keptEntry, pair bool) string {
	set, isSet := valueSetPrincipal(refinementValue)
	switch {
	case readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNoBranch:
		return foldedUnionWhy(loweringContext, schema, keptEntryValue.entry.schema.Schema)
	case pair || !slices.ContainsFunc(keptEntryValue.own, isUnionKeyword), !isSet || set.pointer != keptEntryValue.entry.pointer:
		return ""
	default:
		return "the body is not a model, so it carries no composition to distribute into"
	}
}

// referenceOutcomeKeeps is keepsAtOutcome for a position no allOf refines:
// where it lowers to a reference (referenceOutcome), what its alias or
// carrier, holding the homes homesAt gives it, reads none of
// (unreadByReference), and a collapsed union's null branches.
func referenceOutcomeKeeps(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) outcomeKeeps {
	shape, handled := referenceOutcome(loweringContext, schema, pointer)
	outcomeKeepsValue := outcomeKeeps{shape: shape}
	if shape != "" {
		outcomeKeepsValue.keywords = unreadByReference(schema, homesAt(loweringContext, schema, target, pointer), handled)
	}
	if shape == collapsedShape {
		outcomeKeepsValue.nulls = nullBranchKeeps(loweringContext, schema, schema, pointer)
	}
	return outcomeKeepsValue
}

// keywordRead reports whether a keyword an allOf entry writes is read where
// its position lowered, so the entry does not keep it (unmergedEntryKeys).
type keywordRead func(keyword string) bool

// without returns r reading keyword no more, so the entry keeps it.
func (r keywordRead) without(keyword string) keywordRead {
	return func(key string) bool { return key != keyword && r(key) }
}

// also returns r reading keyword too, so the entry does not keep it.
func (r keywordRead) also(keyword string) keywordRead {
	return func(key string) bool { return key == keyword || r(key) }
}

// unreadKeywordRead returns which keys entry, the allOf entry of position at
// index at, writes are read where the position lowered: a wrapper's allOf, what
// the entry folds (allOfEntryFolding.folds), what the principal restates
// (principalRestates) but a union it does not lower, the type and the
// discriminator the position's union reads (unionBesideRest.readsType, routesUnion), and a
// key of readDomain an inline principal building the node the position owns
// (inlinePrincipalBuiltPositionNode) reads or keeps (keepUnread), where entry
// is that principal. A value set's union and content vocabulary are kept;
// another principal's union is its node's, or the collapsed reference's
// (collapsedPrincipal), its content its own (unplacedContent).
func unreadKeywordRead(position refinedPosition, entry allOfEntry, at int) keywordRead {
	loweringContext, refinementValue, schema := position.loweringContext, position.refinement, position.schema
	entrySchema := entry.schema.Schema
	speaks := position.flattenedEntries.folds(loweringContext, entrySchema, at)
	entryBuiltPositionNode := position.principalBuiltPositionNode && refinementValue.principalIs(entry)
	collapsed := position.collapsed && refinementValue.principalIs(entry)
	typeRead := readLoweredUnion(loweringContext, schema).besideRest.readsType()
	_, set := valueSetPrincipal(refinementValue)
	return func(key string) bool {
		switch {
		case readUnionKeyOutcome(loweringContext, schema, entrySchema, position.homes, key) != unionKeyByRefinement:
			return readUnionKeyOutcome(loweringContext, schema, entrySchema, position.homes, key) == unionKeyRead
		case key == "allOf" && entry.wrapper, speaks(key) && folds(loweringContext, entrySchema, key, position.homes), collapsed && isUnionKeyword(key):
			return true
		case typeRead && key == "type", key == "discriminator" && routesUnion(loweringContext, schema, entrySchema),
			listComposesMembers(loweringContext, refinementValue, schema, key):
			return true
		case isUnionKeyword(key) && readLoweredUnion(loweringContext, schema).besideRest.addsNothing():
			// A union the rest's members all satisfy says nothing, whichever
			// conjunct writes it.
			return true
		case entryBuiltPositionNode && isUnionKeyword(key):
			return !set
		case isUnionKeyword(key) && readLoweredUnion(loweringContext, schema).membersPastBudget() > 0:
			// One listing more members than the enum budget admits is refused
			// whole, as an enum past it is (lowerFilteredMembersPastBudget).
			return true
		case isUnionKeyword(key):
			// A union the position does not lower from is kept, as the
			// union reading decides it (keptUnionReason), whatever the
			// principal says.
			return false
		case entryBuiltPositionNode && slices.Contains(contentKeywords, key):
			// The principal's own reading keeps what its node holds no
			// Encoding for (lowerPrincipal), so the entry keeps none again.
			return !set
		case entryBuiltPositionNode:
			return keyBit(key) != 0 || principalRestates(position.admissionReader, refinementValue, position.typed, schema, entrySchema, key)
		default:
			return principalRestates(position.admissionReader, refinementValue, position.typed, schema, entrySchema, key)
		}
	}
}

// undecidedKinds returns the kinds the node of schema, whose allOf refinement
// chooses no entry, is typed by where its conjuncts type it (undecidedTypes),
// and none where an entry is chosen, the keywords beside the allOf type it,
// or it is the top type.
func undecidedKinds(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema) kindSet {
	if refinementValue.principal != nil {
		return 0
	}
	typingValue := typingOf(loweringContext, schema)
	if typingValue.by != byConjuncts {
		return 0
	}
	var kinds kindSet
	for _, typeName := range typingValue.types {
		kinds |= kindsOfTypeNameOrAny(typeName)
	}
	return kinds
}

// passesOverEnum reports whether schema's own choice lowers its const and
// passes over the enum it writes beside it (recordSkippedFamilies).
func passesOverEnum(schema *statement.Schema) bool {
	dispatchValue := dispatchOf(schema)
	return dispatchValue.lowered == "const" && slices.Contains(dispatchValue.skipped, "enum")
}

// lowersFrom reports whether allOfEntryValue is an entry the position lowers
// from, principal being the pointer its inline principal is written at: that
// principal, or a wrapper it is an entry of at any depth, out of whose allOf it
// is flattened. Each is lowered, the principal as the node and a wrapper as the
// keywords beside the principal's allOf, so what it keeps that another conjunct
// writes otherwise is kept under its entry's key and never keeps it whole
// (annotation.WritesLoweredFrom).
func lowersFrom(principal jsontext.Pointer, allOfEntryValue allOfEntry) bool {
	return allOfEntryValue.pointer == principal || allOfEntryValue.wrapper && allOfEntryValue.pointer.Contains(principal)
}

// inlinePrincipal returns the pointer principal, the principal a refinement
// chooses, is written at, and whether it is an inline entry, the one kind the
// position lowers from (lowersFrom): nil and a $ref are none.
func inlinePrincipal(principal *allOfEntry) (jsontext.Pointer, bool) {
	if principal == nil || principal.schema.Ref != nil {
		return "", false
	}
	return principal.pointer, true
}

// patternBeside reports whether schema writes a pattern beside its allOf
// otherwise than entrySchema, the inline principal whose node, holding what
// homes says, takes a string's bounds: one field holds one pattern, the
// position's.
func patternBeside(schema, entrySchema *statement.Schema, homes boundHomes) bool {
	if !hasKey(schema, "pattern") || !hasKey(entrySchema, "pattern") || !taken(homes.value, "pattern") {
		return false
	}
	return schema.TextKeywords().Pattern != entrySchema.TextKeywords().Pattern
}

// writesUnionPair reports whether schema and the inline entries of comp, the
// allOf it writes, write a oneOf and an anyOf between them: two unions
// competing keywords chooses between
// (docs/compilers/openapi.md#competing-keywords), of which a refinement folds
// neither into its principal as said, as one schema writing both keeps the one
// it passes over whatever the other says.
func writesUnionPair(schema *statement.Schema, comp allOfComposition) bool {
	oneOf, anyOf := false, false
	note := func(statementSchema *statement.Schema) {
		choice := statementSchema.ChoiceKeywords()
		oneOf, anyOf = oneOf || len(choice.OneOf) > 0, anyOf || len(choice.AnyOf) > 0
	}
	note(schema)
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil {
			note(entry.schema.Schema)
		}
	}
	return oneOf && anyOf
}

// collapsedPrincipal reports whether refinementValue's principal is an inline
// union that lowered as the nullable reference to its one non-null branch, the
// outcome the same union written alone at a position has
// (referenceOutcome): the reference says the union, its target the
// branch and its Nullable the null branches, of which one saying more is kept
// apart (nullBranchKeeps). A union schema chooses over the other of a pair,
// or one its conjunction leaves null alone or with a dead branch, does not
// collapse (unionCollapses).
func collapsedPrincipal(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema) bool {
	if refinementValue.principal == nil || refinementValue.principal.schema.Ref != nil || !declaresUnion(refinementValue.principal.schema.Schema) ||
		!unionCollapses(loweringContext, schema, refinementValue.principal.schema.Schema) {
		return false
	}
	shape, _ := referenceOutcome(loweringContext, refinementValue.principal.schema.Schema, refinementValue.principal.pointer)
	return shape == collapsedShape
}

// isUnionKeyword reports whether keyword is oneOf or anyOf.
func isUnionKeyword(keyword string) bool { return specrules.SlotOf(keyword) == specrules.SlotChoice }

// isAdditionalProperties reports whether keyword is additionalProperties: the
// closure no use of a conjunct types, which reads the keywords beside it.
func isAdditionalProperties(keyword string) bool { return keyword == "additionalProperties" }

// principalWrittenTwice reports whether e, an entry of r other than its
// principal, is written as the principal is (sameText): one schema written
// twice, whose first copy the choice takes for both.
func principalWrittenTwice(admissionReaderValue *admissionReader, refinementValue refinement, allOfEntryValue allOfEntry) bool {
	return refinementValue.principal != nil && !refinementValue.principalIs(allOfEntryValue) && sameText(admissionReaderValue.loweringContext, refinementValue.principal.schema, allOfEntryValue.schema)
}

// textBoundsOf splits unhomed, the keywords a position keeps, into the value
// bounds of keys, those a node carrying text of another kind keeps verbatim,
// which it keeps as it keeps them written beside its own keywords
// (keepTextBounds), and the rest. A type list's are kept on its Union, where
// the flat spelling keeps them on the variant carrying the text.
func textBoundsOf(unhomed []string, keys keySet) (text, rest []string) {
	if keys == 0 {
		return nil, unhomed
	}
	for _, key := range unhomed {
		if keys.has(key) {
			text = append(text, key)
		} else {
			rest = append(rest, key)
		}
	}
	return text, rest
}

// refinedUnread returns the readDomain keywords s writes beside an allOf that
// lowered to its principal, but for those the principal already says and the
// bounds the node the position lowered to reads, which homes says
// (boundHomes.reads), where a $ref site reads no target and keeps them all
// (GitHub #1067). typed is the type of the value set the principal lowered to,
// if any (refinedValueType): a value set keeps them in its build
// (lowerPrincipalValueSet). Where principalBuiltPositionNode says an inline
// principal's node is the position's, a keyword s writes as it does is the
// principal's writing, which its node read or keeps.
func refinedUnread(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, typed setType, homes boundHomes, principalBuiltPositionNode bool) []string {
	if _, atPosition := valueSetPrincipal(refinementValue); atPosition {
		return nil
	}
	admissionReader := newAdmissionReader(loweringContext)
	var held keySet
	for _, key := range nodeKeywords {
		if unreadKeywords := readUnionKeyOutcome(loweringContext, schema, schema, homes, key); unreadKeywords == unionKeyRead ||
			unreadKeywords == unionKeyByRefinement && principalRestates(&admissionReader, refinementValue, typed, schema, schema, key) {
			held |= keyBit(key)
		}
	}
	if routesUnion(loweringContext, schema, schema) {
		held |= keyBit("discriminator")
	}
	if readLoweredUnion(loweringContext, schema).besideRest == unionLeavesNullAlone {
		// The position is null alone, which a type beside the union admits
		// or the policy reads it as admitting: it says nothing more.
		held |= keySetOf("type", "nullable")
	}
	for _, key := range []string{"properties", "required"} {
		if listComposesMembers(loweringContext, refinementValue, schema, key) {
			held |= keyBit(key)
		}
	}
	if principal := refinementValue.principal; principal.schema.Ref == nil && !collapsedPrincipal(loweringContext, refinementValue, schema) {
		if homes.format && writesNone(principal.schema.Schema, "format") {
			held |= keyBit("format")
		}
		if homes.elements && writesNone(principal.schema.Schema, itemsGroup...) {
			held |= keySetOf(itemsGroup...)
		}
	}
	held |= homes.textKeeps | homes.textIntersection.consumedFrom(schema)
	unread := unreadKeys(schema, homes.reads(schema)|readElsewhere(schema)|held)
	if !principalBuiltPositionNode {
		return unread
	}
	principalSchema := refinementValue.principal.schema.Schema
	return slices.DeleteFunc(unread, func(key string) bool { return keyWrittenAlike(schema, principalSchema, key) })
}

// writesNone reports whether schema writes none of keywords, one keyword or one
// group: an inline principal writing none of them builds a node taking them off
// the conjuncts it is read beside (formatConjunct,
// elementConjunct), the keywords beside the allOf among them.
func writesNone(schema *statement.Schema, keywords ...string) bool {
	return !slices.ContainsFunc(keywords, func(keyword string) bool { return hasKey(schema, keyword) })
}

// keptUnion returns the union keywords schema writes beside an allOf that
// lowered to its principal, a keyword beside a refinement, that the position
// keeps: each, where the union its conjunction chooses is written on an entry,
// under the reason the union reading gives it (keptUnionReason), and none
// where schema writes that union itself, which its union lowering keeps or
// lowers (docs/compilers/openapi.md#union-beside-structure).
func keptUnion(loweringContext lowering.Ctx, schema *statement.Schema) (degraded, validation []string) {
	if !declaresUnion(schema) {
		return nil, nil
	}
	if loweredUnionWrittenBy(loweringContext, schema, schema) {
		return nil, nil
	}
	for _, union := range unionKeywords {
		key := string(union)
		switch {
		case !hasKey(schema, key):
		case keptUnionReason(loweringContext, schema, conjunctionUnion{holder: schema, keyword: union}) == ir.ReasonValidationOnly:
			validation = append(validation, key)
		default:
			degraded = append(degraded, key)
		}
	}
	return degraded, validation
}

// principalRestates reports whether the principal of refinementValue already
// restates what
// schema's keyword key, written in position's conjunction, does: what it
// admits holds it, it is the null the policy widens the position's reference
// by (declaresTheIdiomsNull), the referent of a $ref principal writes it alike
// (restatedByReferent), or it is a format or redaction its value set's
// ValueType, typed, holds. A node of null alone says a read `nullable`. Sets
// sharing no member or intersecting, and a set beside a principal admitting no
// value, are kept as written; a union is the union reading's to keep
// (docs/compilers/openapi.md#allof-refinement).
func principalRestates(admissionReaderValue *admissionReader, refinementValue refinement, typed setType, position, schema *statement.Schema, key string) bool {
	if refinementValue.besideRef.consumes(schema, key) {
		return true
	}
	if (refinementValue.sharesNoMember || refinementValue.setsIntersect || !refinementValue.loweredAdmits.reachable()) && (key == "enum" || key == "const") {
		// Sets sharing no member are each kept, though an empty one, within
		// every set, says them all.
		return false
	}
	if key == "nullable" {
		loweredAdmits := refinementValue.loweredAdmits
		return !loweredAdmits.fixed && loweredAdmits.kinds == kindNull && nullableRead(admissionReaderValue.loweringContext, schema)
	}
	if admissionReaderValue.holds(refinementValue.loweredAdmits, schema, key) || declaresTheIdiomsNull(admissionReaderValue.loweringContext, position, schema, key) {
		return true
	}
	if restatedByReferent(admissionReaderValue.loweringContext, refinementValue, schema, key) || restatesReferentKinds(admissionReaderValue.loweringContext, refinementValue, schema, key) {
		return true
	}
	primitive, typesSet := typed.valueType()
	if !typesSet || key != "format" {
		return false
	}
	if paired, ok := typelessFormatPrimitive(schema, func(ir.PrimitiveKind) bool { return true }); ok && narrowsOrIs(primitive, paired) {
		return true
	}
	return annotation.DeclaresRedaction(schema) || valueTypeHoldsFormat(primitive, schema)
}

// declaresTheIdiomsNull reports whether key, a value keyword schema writes in
// the conjunction of position, says the null the nullable-inference policy
// widens position's one reference by (nullIdiomConsumes), which the reference
// holds.
func declaresTheIdiomsNull(loweringContext lowering.Ctx, position, schema *statement.Schema, key string) bool {
	return (key == "type" || key == "enum" || key == "const") && nullIdiomConsumes(loweringContext, position, schema)
}

// restatedByReferent reports whether key, a keyword schema writes as a mapping
// on an entry beside the $ref principal of refinementValue, restates the
// referent's same keyword, its own $ref there resolved once: every key schema's
// writes the referent's writes alike, a list compared whole, and every other
// the referent's writes is a note or an extension, so the two validate alike
// (docs/compilers/openapi.md#allof-refinement). The two are compared as two
// copies are (sameMeaning.text), so a copy in another document says something.
func restatedByReferent(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, key string) bool {
	principal := refinementValue.principal
	if key == "properties" && principal != nil && principal.schema.Ref != nil {
		// A key of properties names a property, no keyword.
		return restatesReferentProperties(loweringContext, principal.schema, schema)
	}
	written := nodeview.Deref(keyNode(schema, key))
	writtenAt, placed := siteOf(schema)
	if principal == nil || principal.schema.Ref == nil || written == nil || written.Kind != yaml.MappingNode || !placed {
		return false
	}
	referent, at := declaredOf(loweringContext, principal.schema)
	if referent == nil || referent.Truth != statement.Stated || !hasKey(referent.Schema, key) {
		return false
	}
	target := loweringContext.Statements().At(reftable.DocumentPointer{Doc: at.Doc, Pointer: at.Pointer + ids.Ptr(key)})
	if target.Ref != nil && len(target.Keys) == 1 {
		if target, _ = declaredOf(loweringContext, target); target == nil {
			return false
		}
	}
	targetAt, targetPlaced := siteOf(target.Schema)
	keywordAt := reftable.DocumentPointer{Doc: writtenAt.Doc, Pointer: writtenAt.Pointer + ids.Ptr(key)}
	writtenSchema := loweringContext.Statements().At(keywordAt).Schema
	if target.Truth != statement.Stated || !targetPlaced || !restates(nodeview.New().MappingPairs(written), writtenSchema, target.Schema) {
		return false
	}
	text, err := annotation.RawFromNode(written)
	return err == nil && newSameMeaning(loweringContext, noneLowered()).text(keywordAt, targetAt, text)
}

// restatesReferentProperties reports whether the properties schema writes, on
// an allOf entry or beside it, restate those of the schema the $ref statement
// ref lands on, so they say nothing beside it: each names a property the
// referent's name, written alike, notes included, and read against one base,
// as two copies are (sameText), a property the referent alone names left as
// it says (docs/compilers/openapi.md#allof-refinement).
func restatesReferentProperties(loweringContext lowering.Ctx, ref *statement.Statement, schema *statement.Schema) bool {
	written := schema.ObjectKeywords().Properties
	if len(written) == 0 {
		return false
	}
	referent, _ := declaredOf(loweringContext, ref)
	if referent == nil || referent.Truth != statement.Stated || referent.Schema == schema {
		// A schema naming itself restates nothing beside it.
		return false
	}
	held := referent.ObjectKeywords().Properties
	byName := make(map[string]statement.Subschema, len(held))
	for _, sub := range held {
		byName[sub.Name] = sub
	}
	statements := loweringContext.Statements()
	return !slices.ContainsFunc(written, func(sub statement.Subschema) bool {
		other, named := byName[sub.Name]
		return !named || !sameText(loweringContext, statements.Subschema(sub), statements.Subschema(other))
	})
}

// restatesReferentKinds reports whether key is a type schema writes naming
// exactly the kinds the referent of refinementValue's $ref principal declares
// (typeNamesOnly), which narrows nothing that reference admits, however far
// its read went.
func restatesReferentKinds(loweringContext lowering.Ctx, refinementValue refinement, schema *statement.Schema, key string) bool {
	principal := refinementValue.principal
	if key != "type" || principal == nil || principal.schema.Ref == nil {
		return false
	}
	return typeNamesOnly(schema, declaredKinds(loweringContext, principal.schema))
}

// restates reports whether pairs, what a keyword's mapping writes as the
// schema written, say what target does: target writes each alike, and each
// other key it writes says nothing (keySaysNothing). A key either writes as
// the keyword left out says nothing, so it is no pair and no other key.
func restates(pairs []nodeview.Pair, written, target *statement.Schema) bool {
	seen := make(map[string]bool, len(pairs))
	for _, pair := range pairs {
		if annotation.WritesKeywordLeftOut(written, pair.Key) {
			continue
		}
		seen[pair.Key] = true
		raw, err := annotation.RawFromNode(pair.Val)
		held, heldErr := annotation.RawFromNode(keyNode(target, pair.Key))
		if err != nil || heldErr != nil || !hasKey(target, pair.Key) || !bytes.Equal(raw, held) {
			return false
		}
	}
	return !slices.ContainsFunc(target.Keys, func(key statement.Key) bool {
		return !seen[key.Name] && !keySaysNothing(target, key)
	})
}

// noteKeywords are the keywords a schema writes to document its instance,
// which no validation reads.
var noteKeywords = []string{"title", "description", "example", "examples", "deprecated", "externalDocs", "$comment"}

// record adds to pendingKeeps what k keeps, positionNode being the node the
// position owns, nil where it owns none (refinedShape), named how the builder
// of an inline principal building positionNode names it, and carried how the
// carrier holding the position keeps what it has no field for, nil at a node. A
// branch the IR cannot hold is reported by the keeper, and nothing here claims
// it was kept.
func (k outcomeKeeps) record(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema, pointer jsontext.Pointer,
	positionNode ir.TypeDef, named string, carried CarrierKeywordKeeps,
) []ir.Diagnostic {
	shape := k.shape
	if k.refined {
		shape = refinedShape(loweringContext, schema, k.comp, k.principal, positionNode, named)
	}
	diags := k.addPositionPendingKeeps(loweringContext, pendingKeeps, schema, pointer, positionNode, shape)
	diags = append(diags, k.reportCapped(loweringContext)...)
	report := func(keptEntryValue keptEntry) ir.Diagnostic {
		return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(keptEntryValue), keptEntryValue.entry.pointer, "%s",
			keptEntryWhy(k.comp, keptEntryValue, shape == undecidedShape, shape))
	}
	var entries annotation.PendingKeeps
	principal, inline := inlinePrincipal(k.principal)
	for _, keptEntryValue := range k.entries {
		keptEntryValue.carried, keptEntryValue.setsApart = carried, k.setsApart || k.setsBesideEmpty
		role := annotation.WritesBeside
		if inline && lowersFrom(principal, keptEntryValue.entry) {
			role = annotation.WritesLoweredFrom
		}
		diags = append(diags, addKeptEntryPendingKeeps(loweringContext, &entries, k.comp, keptEntryValue, role, shape, false, report)...)
	}
	if k.cutBy != "" {
		entries.DropReports(k.isCutConjunctReport(pointer))
	}
	k.keepPastWholePrincipal(loweringContext, &entries, schema, pointer, report)
	addWritingPendingKeeps(loweringContext, &entries, schema, k.comp, k.entries, k.principal, k.textIntersection, slices.Concat(pendingKeeps.Keywords(), entries.Keywords())...)
	pendingKeeps.AddAll(entries)
	return k.reportCutRead(loweringContext, diags, pointer, keptBeside(pendingKeeps, positionNode, pointer))
}

// keepPastWholePrincipal adds pending keeps, where the inline principal's entry
// is kept whole, each other writing of a bound whose conjuncts intersect in a
// value none of them writes (textBoundIntersection.values): that value, added
// as a pending keep on the principal, is held whole with it, so each writing it
// replaced is kept as written, the position's at the position and an entry's
// under that entry, as the pending keeps keeps conjuncts that part, report
// wording an entry's as it does.
func (k outcomeKeeps) keepPastWholePrincipal(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema,
	pointer jsontext.Pointer, report func(keptEntry) ir.Diagnostic,
) {
	whole := k.principal != nil && slices.ContainsFunc(k.entries, func(keptEntryValue keptEntry) bool {
		return keptEntryValue.entry.pointer == k.principal.pointer && keptEntryValue.keptWhole()
	})
	if !whole {
		return
	}
	principal, inline := inlinePrincipal(k.principal)
	for _, keyword := range slices.Sorted(maps.Keys(k.textIntersection.values)) {
		for _, conjunctSchema := range k.textIntersection.consumed[keyword] {
			if conjunctSchema == schema {
				addPendingKeeping(loweringContext, pendingKeeps, positionSite(k.comp.pointer), schema, textBounds(loweringContext, schema, []string{keyword}, pointer, k.root))
				continue
			}
			at := slices.IndexFunc(k.comp.entries, func(allOfEntryValue allOfEntry) bool {
				return allOfEntryValue.schema.Schema == conjunctSchema && (!inline || !lowersFrom(principal, allOfEntryValue))
			})
			if at < 0 {
				continue
			}
			entry := k.comp.entries[at]
			site := entrySiteAt(k.comp, entry.pointer, annotation.WritesBeside)
			kept := keptEntry{entry: entry, unreadKeywords: []string{keyword}, own: []string{keyword}, text: keyBit(keyword), root: k.root}
			pendingKeeps.AddEntry(keptEntrySite(loweringContext, k.comp, kept, site, report))
			addPendingKeeping(loweringContext, pendingKeeps, site, conjunctSchema, textBounds(loweringContext, conjunctSchema, []string{keyword}, entry.pointer, k.root))
		}
	}
}

// keptBeside returns the keywords written beside the allOf at pointer that the
// position keeps, each under its own key, sorted: those pendingKeeps hold of
// its writing and those positionNode, the node it owns, nil where it owns none,
// holds already.
func keptBeside(pendingKeeps *annotation.PendingKeeps, positionNode ir.TypeDef, pointer jsontext.Pointer) []string {
	out := pendingKeeps.KeptUnderOwnKeyAt(pointer)
	if positionNode != nil {
		for key, entry := range positionNode.Common().Unmodeled {
			if keyword, kept := annotation.EntryKeyword(key); kept && entry.Provenance.Pointer == pointer+ids.Ptr(keyword) && !slices.Contains(out, keyword) {
				out = append(out, keyword)
			}
		}
	}
	slices.Sort(out)
	return out
}

// addPositionPendingKeeps adds as pending keeps what the position schema,
// written at pointer, keeps of its own beside what it lowered to, shape: its
// unread keywords, a discriminator beside one the node positionNode holds, the
// bounds text of another kind holds none of, the unions it keeps as validation
// logic, the null branches a collapsed union lifts and the $ref conjuncts it
// leaves unlowered, the last reported where written.
func (k outcomeKeeps) addPositionPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema,
	pointer jsontext.Pointer, positionNode ir.TypeDef, shape string,
) []ir.Diagnostic {
	position := positionSite(pointer)
	keywords, tagged := k.besideTag(positionNode)
	keepings := []keeping{
		{keys: keywords, reason: ir.ReasonDegradedLowering, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return recordUnread(loweringContext, unmodeled, schema, keys, shape, pointer)
		}},
		{keys: tagged, reason: ir.ReasonDegradedLowering, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return keepTagBeside(loweringContext, unmodeled, schema, keys, pointer)
		}},
		{keys: k.text, reason: ir.ReasonNoIRHome, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return keepTextBounds(loweringContext, unmodeled, schema, keys, pointer, k.root)
		}},
		{keys: k.validation, reason: ir.ReasonValidationOnly, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			diags := make([]ir.Diagnostic, 0, len(keys))
			for _, key := range keys {
				diags = append(diags, keepValidationOnlyKeyword(loweringContext, unmodeled, schema, key, pointer)...)
			}
			return diags
		}},
	}
	for _, keepingValue := range keepings {
		addPendingKeeping(loweringContext, pendingKeeps, position, schema, keepingValue)
	}
	kept, reports := nullBranchesKept(loweringContext, k.nulls)
	// A $ref kept writes only its text, which every JSON holds: what keeping it
	// reports is of no entry it keeps.
	refKept, refDiags := keepRefConjuncts(loweringContext, &kept, k.refEntries, pointer)
	reports = append(reports, annotation.ReportsOf("", refDiags...)...)
	diags := addPendingKeepsKeptAs(loweringContext, pendingKeeps, position, kept, reports, annotation.KeptByReader, nil, false)
	alone := usesOneRef(loweringContext, schema, k.comp)
	for _, refEntry := range k.refEntries {
		// A $ref naming nothing is reported where the reference is resolved,
		// and one a cut read kept once at the position (reportCutRead).
		if refKept[refEntry.entry.pointer] && refEntry.choiceReason != refNamesNothing && refEntry.choiceReason != refCut && refEntry.choiceReason != refApart && !k.setsApart {
			diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, refEntry.entry.pointer, "%s",
				keptWhy(loweringContext, schema, k.comp, refEntry, alone)))
		}
	}
	return diags
}

// reportCutRead reports the conjuncts a refinement whose read a bound cut
// keeps, diags their reports where written, as one info at pointer naming the
// bound and beside, the keywords kept beside the allOf: each is kept because
// the bound stopped their comparison, which is one fact of the position
// (docs/compilers/openapi.md#allof-refinement).
func (k outcomeKeeps) reportCutRead(loweringContext lowering.Ctx, diags []ir.Diagnostic, pointer jsontext.Pointer, beside []string) []ir.Diagnostic {
	if k.cutBy == "" {
		return diags
	}
	diags = slices.DeleteFunc(diags, k.isCutConjunctReport(pointer))
	message := "the reading of this allOf's conjuncts passed " + k.cutBy + ", so none is the one it lowers from: it lowered to " +
		"what their kinds name, and each conjunct saying more is kept verbatim under Unmodeled"
	if len(beside) > 0 {
		message += ", " + strings.Join(beside, ", ") + " declared beside it among them"
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer, "%s", message))
}

// isCutConjunctReport reports whether a report is one of what a conjunct of the
// refinement written at pointer keeps, which reportCutRead's one report is
// drawn for.
func (k outcomeKeeps) isCutConjunctReport(pointer jsontext.Pointer) func(ir.Diagnostic) bool {
	entries := string(pointer) + "/allOf/"
	return func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Severity == ir.SeverityInfo && diagnostic.Code == diag.DegradedConstruct && strings.HasPrefix(string(diagnostic.Provenance.Pointer), entries)
	}
}

// reportCapped reports each entry of an allOf k keeps whole that nests past
// the flattening depth, where written, as a composition reports it
// (unmergedWhy), naming what else it writes, which the allOf kept holds.
func (k outcomeKeeps) reportCapped(loweringContext lowering.Ctx) []ir.Diagnostic {
	if !k.allOfWhole {
		return nil
	}
	var diags []ir.Diagnostic
	for _, entry := range k.comp.entries {
		if entry.capped {
			written := unmergedEntryKeys(entry.schema.Schema, func(string) bool { return false })
			diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, entry.pointer, "%s", unmergedWhy(written, entry)))
		}
	}
	return diags
}

// besideTag splits k's unread keywords where positionNode, the node the
// position owns, is the Union its inline principal built holding that
// principal's discriminator: the position's own discriminator is kept beside
// one the node holds, never for want of a home, so it is reported apart
// (keepTagBeside).
func (k outcomeKeeps) besideTag(positionNode ir.TypeDef) (keywords, tagged []string) {
	union, ok := positionNode.(*ir.Union)
	if !ok || union.Discriminator == nil || !slices.Contains(k.keywords, "discriminator") {
		return k.keywords, nil
	}
	return slices.DeleteFunc(slices.Clone(k.keywords), func(key string) bool { return key == "discriminator" }), []string{"discriminator"}
}

// keepTagBeside keeps on p the discriminator s, written at pointer, writes
// beside an allOf whose inline principal's Union holds its own, tagged naming
// it or nothing: verbatim, its routes resolved, as keepUnreadKeys keeps one, with
// a report saying whose discriminator the Union holds.
func keepTagBeside(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, tagged []string, pointer jsontext.Pointer,
) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, unmodeled, schema, tagged, pointer)
	if len(kept) == 0 {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"the Union this position lowered to holds the discriminator its inline allOf entry writes, and one "+
			"Union is routed by one; the discriminator declared beside the allOf is kept verbatim under Unmodeled"))
}

// keptRef is the key a kept $ref conjunct is kept under, and where the entry
// is said to be written.
type keptRef struct {
	key string
	at  jsontext.Pointer
}

// keptRefKeys returns, by its pointer, the key each reference of refEntries is
// kept under, named by the keyword it is written with (refKey): openapi:$ref
// where one $ref is kept, else openapi:$ref/<i>, i its rank among those of its
// keyword by reference text, then by the entry as written, so no order of the
// entries decides (docs/compilers/openapi.md#allof-refinement). texts holds
// each entry's text as written, the keywords beside its reference among them
// (entryText), nil where it cannot render; entries written alike are one
// entry, at pointer, the position writing them.
func keptRefKeys(refEntries []keptRefEntry, texts []ir.RawValue, pointer jsontext.Pointer) map[jsontext.Pointer]keptRef {
	alike := map[[3]string][]jsontext.Pointer{}
	for i, refEntry := range refEntries {
		raw := texts[i]
		if raw == nil {
			// An entry that cannot render is alike to no other: its pointer,
			// which no JSON text spells, ranks it.
			raw = ir.RawValue(refEntry.entry.pointer)
		}
		keyword, text := refSpelling(refEntry.entry.schema)
		spelt := [3]string{keyword, text, string(raw)}
		alike[spelt] = append(alike[spelt], refEntry.entry.pointer)
	}
	written := slices.SortedFunc(maps.Keys(alike), func(a, b [3]string) int {
		return cmp.Or(strings.Compare(a[0], b[0]), strings.Compare(a[1], b[1]), strings.Compare(a[2], b[2]))
	})
	ofKeyword := map[string]int{}
	for _, w := range written {
		ofKeyword[w[0]]++
	}
	out := make(map[jsontext.Pointer]keptRef, len(refEntries))
	rank := map[string]int{}
	for _, w := range written {
		key := refKey(w[0])
		if ofKeyword[w[0]] > 1 {
			key += "/" + strconv.Itoa(rank[w[0]])
		}
		rank[w[0]]++
		for _, at := range alike[w] {
			out[at] = keptRef{key: key, at: at}
			if len(alike[w]) > 1 {
				out[at] = keptRef{key: key, at: pointer}
			}
		}
	}
	return out
}

// refKey is the Unmodeled key a reference written with keyword is kept under,
// a $dynamicRef resolving as the $ref it spells or naming nothing among them:
// verbatim, so under the keyword written, not under openapi:$ref, which
// annotation.KeptReferenceKey reads back.
func refKey(keyword string) string {
	return annotation.EntryKey("", keyword)
}

// keptEntryWhy words why a refinement keeps an entry whole, undecided
// saying it chose no entry, naming the schema writing its conjuncts as comp's
// subject does and what it lowered to as shape (refinedShape).
func keptEntryWhy(comp allOfComposition, keptEntryValue keptEntry, undecided bool, shape string) string {
	if why := wholeWhy(keptEntryValue); why != "" {
		return why
	}
	of, names := comp.subject(), namesOf(keptEntryValue.entry)
	if undecided {
		return "no conjunct of " + of + " is the one it lowers from, so it lowered by the keywords beside them, " +
			"where those name no kind by the primitive kinds its entries admit together, else to the top type, and " +
			"nothing there homes what " + names.this + " adds; " + names.kept + " (" +
			strings.Join(keptEntryValue.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
	}
	return of + " lowered to " + shape + ", which has no home for what " + names.this + " " +
		"adds; " + names.kept + " (" + strings.Join(keptEntryValue.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
}

// keepRefConjuncts keeps on p each $ref conjunct of refEntries, one a
// refinement, a composition or a failed read leaves unlowered: the reference
// as written, its text alone, under the key keptRefKeys ranks it by, at the
// entry writing it. What an entry writes beside its $ref is kept apart, as an
// inline entry's keywords are. It reports which it kept, by pointer.
func keepRefConjuncts(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, refEntries []keptRefEntry, pointer jsontext.Pointer,
) (map[jsontext.Pointer]bool, []ir.Diagnostic) {
	var keys map[jsontext.Pointer]keptRef
	if len(refEntries) == 1 {
		// One kept reference is keyed by its keyword at its entry, as
		// keptRefKeys ranks it.
		keyword, _ := refSpelling(refEntries[0].entry.schema)
		keys = map[jsontext.Pointer]keptRef{refEntries[0].entry.pointer: {key: refKey(keyword), at: refEntries[0].entry.pointer}}
	} else {
		texts := make([]ir.RawValue, len(refEntries))
		for i, refEntry := range refEntries {
			texts[i] = entryText(loweringContext, refEntry.entry.schema)
		}
		keys = keptRefKeys(refEntries, texts, pointer)
	}
	kept := make(map[jsontext.Pointer]bool, len(refEntries))
	var diags []ir.Diagnostic
	for _, refEntry := range refEntries {
		_, text := refSpelling(refEntry.entry.schema)
		ref := keys[refEntry.entry.pointer]
		ok, keptDiags := keepNode(loweringContext, unmodeled, ref.key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text},
			ir.ReasonDegradedLowering, ref.at)
		diags = append(diags, keptDiags...)
		kept[refEntry.entry.pointer] = ok
	}
	return kept, diags
}

// keptWhy words why a refinement keeps a $ref entry, naming schema, which
// writes its conjuncts, as comp's subject does; alone marks a use of that one
// $ref saying nothing more (usesOneRef).
func keptWhy(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, refEntry keptRefEntry, alone bool) string {
	of := comp.subject()
	if refEntry.choiceReason == refAround && alone {
		return "this $ref leads round a loop of references back to " + of + ", which admits every kind there, and " +
			"nothing beside it says more, so the position is the top type; the $ref is kept verbatim under Unmodeled"
	}
	switch refEntry.choiceReason {
	case refInferredApart:
		return "the kind-inference policy reads this $ref's target as kinds leaving out one the rest of " + of +
			" admits, so the $ref is kept verbatim under Unmodeled"
	case refAdmitsEvery:
		return "this $ref's target admits every kind, and what the other conjuncts of " + of + " name, a kind " +
			"or a union, decides first, so the $ref is kept verbatim under Unmodeled"
	case refNarrowed:
		return "another $ref of " + of + " lies within as many of its conjuncts or more, a tie going to the " +
			"least reference text, then to the least text of its entry, and a use names one target, so this " +
			"$ref is kept verbatim under Unmodeled"
	case refOutsideSet:
		return "the conjuncts of " + of + " share no value, and its value set is elected before the rest, " +
			"holding values this $ref's target does not, so the $ref is kept verbatim under Unmodeled"
	case refAround:
		return "this $ref leads round a loop of references back to " + of + ", which admits every kind there, so " +
			"what its other conjuncts say decides; the $ref is kept verbatim under Unmodeled"
	case refFormatNarrows:
		return formatNarrowsWhy(loweringContext, schema, comp, refEntry)
	case refContentEncodesText:
		return "the contentEncoding another conjunct of " + of + " writes makes the string this $ref's target " +
			"reads a value from that encoding's text, its content once decoded binary data, so the position is the " +
			"string under the encoding, and the $ref is kept verbatim under Unmodeled"
	case refNullIntersection:
		return "the conjuncts of " + of + " admit null alone together, so the position is the enum with no member " +
			"a schema of null alone lowers to, a use of no target; the $ref is kept verbatim under Unmodeled"
	default:
		return "the value set of " + of + " narrows this $ref, and one node holds one value set, so the $ref is " +
			"kept verbatim under Unmodeled; what its target says of the position still reaches it"
	}
}

// formatNarrowsWhy words why a refinement keeps refEntry, the $ref entry of
// comp, the allOf schema writes, beside a format that, read over the target's
// type as its flat twin reads it (besideRefOf), narrows what the target is
// rooted at (scalarChainOf): the format and where it is written, what it makes
// the position, and what the target is.
func formatNarrowsWhy(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, refEntry keptRefEntry) string {
	read := besideRefOf(loweringContext, schema)
	target, _ := scalarChainOf(loweringContext, refEntry.entry.schema)
	keyword, text := refSpelling(refEntry.entry.schema)
	lowered := primitiveNoun(read.flatShape.base)
	return "format: " + writtenFormat(read.conjunctSchema) + " " + writtenOn(comp, read.conjunctAt, keyword) + " makes " + comp.subject() + " " +
		lowered + ", while the " + keyword + " target " + strconv.Quote(text) + " is " + rootNoun(target.root) + "; lowered as " +
		lowered + " with the " + keyword + " kept under Unmodeled"
}

// writtenOn names where the conjunct at at among comp's conjuncts is written,
// from the schema writing them: on its entry, by its path, or, for
// annotation.BesideAllOf, the schema's own keywords, beside its allOf or the
// reference it writes with keyword.
func writtenOn(comp allOfComposition, at annotation.ConjunctIndex, keyword string) string {
	i, isEntry := at.Entry()
	switch {
	case isEntry:
		return "on " + comp.entryPath(comp.entries[i].pointer)
	case comp.subject() == "this schema":
		return "beside its " + keyword
	default:
		return "beside the allOf"
	}
}

// rootNoun words what root, the scalar a chain of $refs ends on, is: a plain
// value of its JSON type where that type's own primitive roots it, else the
// primitive it is rooted at (primitiveNoun).
func rootNoun(root scalarRoot) string {
	if root.root == baseForType(root.jsonType) {
		return "a plain " + string(root.jsonType)
	}
	return primitiveNoun(root.root)
}

// primitiveNoun words primitive as a noun a report reads, with its article:
// an before a vowel sound, which no u begins among the primitives, and none
// for bytes, a mass noun.
func primitiveNoun(primitive ir.PrimitiveKind) string {
	switch {
	case primitive == ir.PrimitiveBytes:
		return string(primitive)
	case strings.IndexAny(string(primitive), "aeio") == 0:
		return "an " + string(primitive)
	default:
		return "a " + string(primitive)
	}
}

// keepConjuncts keeps on unmodeled the conjuncts schema, written at pointer,
// writes beside its own keywords, which a choice passed over: where they are
// references alone, beside them or on its allOf's entries, each as a refinement
// keeps a $ref it passes over (keepRefConjuncts), so `{allOf: [{$ref: T}], K}`
// keeps what `{$ref: T, K}` does; else the $ref written beside them so, and the
// allOf whole. It returns the keywords it kept, `$ref` and `allOf`, in that
// order, and how a report names what unmodeled holds of each: an allOf of
// references as its entries' $refs.
func keepConjuncts(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer,
) (written, named []string, diags []ir.Diagnostic) {
	if refs, ok := refConjuncts(loweringContext, schema, pointer); ok {
		kept, keptDiags := keepRefConjuncts(loweringContext, unmodeled, refs, pointer)
		if kept[pointer] {
			written, named = append(written, "$ref"), append(named, "$ref")
		}
		entries := 0
		for _, refEntry := range refs {
			if refEntry.entry.pointer != pointer && kept[refEntry.entry.pointer] {
				entries++
			}
		}
		if entries > 0 {
			as := "the $ref of its allOf"
			if entries > 1 {
				as = "the $refs of its allOf"
			}
			written, named = append(written, "allOf"), append(named, as)
		}
		return written, named, keptDiags
	}
	if schema.BesideRef != nil {
		allOfEntryValue := allOfEntry{schema: loweringContext.Statements().Read(schema.BesideRef), pointer: pointer}
		kept, keptDiags := keepRefConjuncts(loweringContext, unmodeled, []keptRefEntry{{entry: allOfEntryValue}}, pointer)
		diags = append(diags, keptDiags...)
		if kept[pointer] {
			written, named = append(written, "$ref"), append(named, "$ref")
		}
	}
	kept, keptDiags := keepSchemaKeyword(loweringContext, unmodeled, schema, "allOf", ir.ReasonDegradedLowering, pointer)
	diags = append(diags, keptDiags...)
	if kept {
		written, named = append(written, "allOf"), append(named, "allOf")
	}
	return written, named, diags
}

// refConjuncts returns the conjuncts schema, written at pointer, writes beside
// its own keywords, each a $ref, and false where one is not.
func refConjuncts(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) ([]keptRefEntry, bool) {
	entries := allOfEntries(loweringContext, schema, pointer).entries
	refs := make([]keptRefEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.schema.Ref == nil {
			return nil, false
		}
		refs = append(refs, keptRefEntry{entry: entry})
	}
	return refs, len(refs) > 0
}
