// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// keptEntry is what one inline allOf entry keeps verbatim beside what its
// position lowered to (docs/compilers/openapi.md#allof-inline-residue): each
// keyword nothing read, added as a pending keep under the key and reason it has
// beside the allOf, the entry whole where a keyword of it is read against the
// rest of it, and the node's pending keeps settling what another conjunct
// writes alike or otherwise (annotation.PendingKeeps).
type keptEntry struct {
	entry allOfEntry
	// unreadKeywords is what the entry writes that nothing read, in the order
	// written.
	unreadKeywords []string
	// own is what of unreadKeywords the entry keeps: unreadKeywords less what a
	// rule consumes.
	own []string
	// validation is what of own is a union of validation logic
	// (keptUnionReason).
	validation []string
	// whole is why the entry is kept whole for a cause read before lowering,
	// keptApart where none is.
	whole wholeCause
	// folded says the entry folds what its conjuncts agree on, beside what it
	// keeps (allOfEntryFolding).
	folded bool
	// reason is what the entry kept whole is kept as, the reason its pending keeps
	// share once the node settles, for its report.
	reason ir.UnmodeledReason
	// text is the value bounds the position's own node or holder keeps
	// verbatim, its value of another kind, root saying which, whose
	// Constraints hold none of them own keeps (keepTextBounds).
	text keySet
	root boundRoot
	// carried keeps each keyword the carrier holding the position has no field
	// for, as it keeps its own, nil at a node.
	carried CarrierKeywordKeeps
	// unionWhy says why a union the entry keeps is no variant's, as the same
	// union written beside the allOf says it (lowerCoDeclaredUnion), "" where
	// the entry's position composes.
	unionWhy string
	// contentKeptBeside says the entry's content vocabulary is kept beside a
	// $ref to a target carrying an Encoding of another name, reported as a
	// kept format is (keywordBesideRef.keepsContentOf).
	contentKeptBeside bool
	// setsApart says the position's value sets share no member, which its one
	// warning reports, so the entry's own reports name none of them.
	setsApart bool
	// passedOverAt is the position whose chosen const passes over an enum the
	// entry writes, reported there as the same enum written beside it is, ""
	// where no const is chosen.
	passedOverAt jsontext.Pointer
}

// CarrierKeywordKeeps holds, by keyword, the function keeping what a carrier
// has no field for, written by schema at pointer, on unmodeled, as the carrier
// keeps its schema's own.
type CarrierKeywordKeeps map[string]func(unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic

// keeps reports whether k keeps anything.
func (k keptEntry) keeps() bool { return k.keptWhole() || len(k.own) > 0 }

// keptWhole reports whether k is kept whole for a cause read before lowering,
// holding what its entry writes (annotation.KeptAllOfEntry.KeptWhole).
func (k keptEntry) keptWhole() bool { return k.whole != keptApart }

// wholeCause is why an inline allOf entry is kept whole.
type wholeCause uint8

const (
	// keptApart marks an entry keeping each keyword under its own key.
	keptApart wholeCause = iota
	// keptWholeBecauseOfClosure marks one writing a closure the position does
	// not type, or an unevaluated keyword: each reads the keywords beside it in
	// the entry.
	keptWholeBecauseOfClosure
	// keptWholeBecauseAllOfNotFlattened marks one whose own allOf is not
	// flattened: past the flattening depth, or empty.
	keptWholeBecauseAllOfNotFlattened
	// keptWholeBecauseReadAgainstAnotherBase marks one reading a relative
	// reference against another base than the position does.
	keptWholeBecauseReadAgainstAnotherBase
	// keptWholeBecauseConjunctsDisagree marks one writing what folds, which
	// another conjunct writes otherwise (foldingAllOfEntries).
	keptWholeBecauseConjunctsDisagree
	// keptWholeBecauseKeywordCannotShareEntry marks one keeping a keyword
	// another conjunct writes otherwise, which one entry under that keyword
	// cannot hold.
	keptWholeBecauseKeywordCannotShareEntry
)

// entryKeeps decides what each inline entry of comp, the allOf schema writes,
// keeps of what unionKeyOutcomeOf says it left unread, by index: nothing where
// that is nothing a rule does not consume, else each keyword, the entry whole
// where wholeCauseOf names a cause, closure naming a keyword the position types
// no closure from. allOfEntryFoldingValue is schema's folding, nil where its
// allOf does not decide. What another conjunct of the node writes otherwise the
// node's pending keeps settle (annotation.PendingKeeps).
func entryKeeps(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, unreadKeywordsOf func(int) []string,
	allOfEntryFoldingValue allOfEntryFolding, closure func(string) bool,
) []keptEntry {
	out := make([]keptEntry, len(comp.entries))
	for i := range comp.entries {
		out[i] = keptEntry{entry: comp.entries[i], unreadKeywords: withDraftDependencies(loweringContext, schema, comp, i, unreadKeywordsOf(i))}
		kept := keptOf(loweringContext, out[i])
		if len(kept) == 0 {
			continue
		}
		out[i].whole = wholeCauseOf(loweringContext, comp, i, out[i].unreadKeywords, allOfEntryFoldingValue, closure, kept)
		out[i].folded = allOfEntryFoldingValue.entryFoldsIntoPosition != nil && allOfEntryFoldingValue.entryFoldsIntoPosition[i]
		out[i].own, out[i].unionWhy = kept, foldedUnionWhy(loweringContext, schema, comp.entries[i].schema.Schema)
		for _, key := range kept {
			if isUnionKeyword(key) && comp.entries[i].schema.Ref == nil &&
				keptUnionReason(loweringContext, schema, conjunctionUnion{holder: comp.entries[i].schema.Schema, keyword: unionKeyword(key)}) == ir.ReasonValidationOnly {
				out[i].validation = append(out[i].validation, key)
			}
		}
	}
	return out
}

// withDraftDependencies returns unreadKeywords, what the entry at index i of
// comp leaves unread, with the `dependencies` it writes where
// foldsNoDependencies says that does not fold: kept, it is held against the
// position's as any keyword two conjuncts keep is.
func withDraftDependencies(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, i int, unreadKeywords []string) []string {
	entrySchema := comp.entries[i].schema.Schema
	if !hasKey(entrySchema, "dependencies") || slices.Contains(unreadKeywords, "dependencies") || !foldsNoDependencies(loweringContext, schema, comp.pointer) {
		return unreadKeywords
	}
	return unmergedEntryKeys(entrySchema, func(key string) bool { return key != "dependencies" && !slices.Contains(unreadKeywords, key) })
}

// foldsNoDependencies reports whether schema, written at pointer, writes a
// `dependencies` its own dialect does not define, kept as a key no dialect
// defines under openapi:dependencies. An allOf entry naming a draft that
// defines the keyword keeps its own under that same key, so the entry's does
// not fold beside it: one key of one node holds one value
// (docs/compilers/openapi.md#allof-inline-residue).
func foldsNoDependencies(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	return hasKey(schema, "dependencies") && writesUnknown(loweringContext, schema, "dependencies", pointer)
}

// keptOf is what of keptEntryValue's unreadKeywords a rule does not consume
// (consumedByRule): what the entry keeps, whole or apart.
func keptOf(loweringContext lowering.Ctx, keptEntryValue keptEntry) []string {
	if len(keptEntryValue.unreadKeywords) == 0 {
		return nil
	}
	entrySchema := keptEntryValue.entry.schema.Schema
	return slices.DeleteFunc(slices.Clone(keptEntryValue.unreadKeywords), func(key string) bool {
		return consumedByRule(loweringContext, entrySchema, key, keptEntryValue.entry.pointer)
	})
}

// consumedByRule reports whether key, a key entrySchema writes at pointer, is
// one the dialect reads as a target or drops, beside an allOf and on its entry
// alike: one scoped to its own object (specrules.KeywordScopeOf) that says
// nothing of the instance (statement.ReadBeside), a comment, an anchor or the
// schemas a reference reaches, but where the dialect entrySchema is read in
// defines no such keyword (docs/compilers/openapi.md#dialect-keywords).
func consumedByRule(loweringContext lowering.Ctx, entrySchema *statement.Schema, key string, pointer jsontext.Pointer) bool {
	written, ok := entrySchema.Key(key)
	if !ok || rulesOf(loweringContext, entrySchema).KeywordScopeOf(key) != specrules.KeywordScopeOwnObject || statement.ReadBeside(written, "") {
		return false
	}
	return !writesUnknown(loweringContext, entrySchema, key, pointer)
}

// wholeCauseOf returns why the inline entry at index i of comp, leaving
// unreadKeywords unread, of which it keeps kept, is kept whole for a cause read
// before lowering, and keptApart where none is: a keyword another conjunct
// keeps otherwise the node's pending keeps settle.
func wholeCauseOf(loweringContext lowering.Ctx, comp allOfComposition, i int, unreadKeywords []string, allOfEntryFoldingValue allOfEntryFolding,
	closure func(string) bool, kept []string,
) wholeCause {
	entry := comp.entries[i]
	switch {
	case slices.ContainsFunc(unreadKeywords, closure) || slices.ContainsFunc(unreadKeywords, scopedConstraint(rulesOf(loweringContext, entry.schema.Schema))):
		return keptWholeBecauseOfClosure
	case entry.capped || slices.Contains(unreadKeywords, "allOf"):
		return keptWholeBecauseAllOfNotFlattened
	case allOfEntryFoldingValue.rebased != nil && allOfEntryFoldingValue.rebased[i] || readsElsewhere(loweringContext, comp, entry, kept):
		return keptWholeBecauseReadAgainstAnotherBase
	case entry.schema.Ref == nil && !allOfEntryFoldingValue.foldsWhole(i) && disagreed(loweringContext, entry.schema.Schema, unreadKeywords):
		return keptWholeBecauseConjunctsDisagree
	default:
		return keptApart
	}
}

// failedRef reports whether allOfEntryValue is a $ref entry whose reference
// lands on no schema, as resolveSchemaRef finds, a loop of $refs among them: no
// node names it, so nothing reads what it writes.
func failedRef(loweringContext lowering.Ctx, allOfEntryValue allOfEntry) bool {
	return allOfEntryValue.schema.Ref != nil && !namesReferent(loweringContext, allOfEntryValue.schema)
}

// failedRefUnreadKeywords is what the $ref entry e writes that nothing reads,
// in the order written, where its reference names nothing, else nil: every
// keyword beside the reference but `required`, which the composition's members
// read (compositionRequired). Where the reference resolves, its target's alias
// homes the keywords beside it (fillRefEntry).
func failedRefUnreadKeywords(loweringContext lowering.Ctx, allOfEntryValue allOfEntry) []string {
	if !failedRef(loweringContext, allOfEntryValue) {
		return nil
	}
	keyword, _ := refSpelling(allOfEntryValue.schema)
	return unmergedEntryKeys(allOfEntryValue.schema.Schema, func(key string) bool { return key == keyword || key == "required" })
}

// scopedConstraint returns whether a keyword, read with rules, constrains the
// instance and is scoped to its own object (specrules.KeywordScopeOf): an
// unevaluated one, which on an entry holds the instance to what that entry
// alone evaluates. Identifiers and comments are scoped so too and constrain
// nothing, and a key the rows do not define is kept where written.
func scopedConstraint(rules specrules.SchemaRules) func(string) bool {
	return func(keyword string) bool {
		switch specrules.SlotOf(keyword) {
		case specrules.SlotResource, specrules.SlotNotes, specrules.SlotUnknown:
			return false
		default:
			return (rules.Defines(keyword) || rules.Later(keyword)) && rules.KeywordScopeOf(keyword) == specrules.KeywordScopeOwnObject
		}
	}
}

// readsElsewhere reports whether a keyword the inline entry allOfEntryValue of
// comp keeps, of unreadKeywords, writes a relative reference at any depth, read
// against another base than the position's: an identifier at or above the entry
// names another URI (underID, readsAtPosition), so the reference, kept apart
// from that identifier, would name another schema. What the entry merges in
// place is lowered where it is written, against its own base.
func readsElsewhere(loweringContext lowering.Ctx, comp allOfComposition, allOfEntryValue allOfEntry, unreadKeywords []string) bool {
	entrySchema := allOfEntryValue.schema.Schema
	if !underID(allOfEntryValue, entrySchema, idWrappers(comp)) {
		return false
	}
	return slices.ContainsFunc(unreadKeywords, func(key string) bool {
		raw, err := annotation.RawFromNode(keyNode(entrySchema, key))
		return err != nil || annotation.WritesReference(raw)
	}) && !readsAtPosition(loweringContext, allOfEntryValue)
}

// keptUnionReason is the reason union, a union the conjunction of schema writes
// that a node keeps verbatim, is kept under, as one written beside the allOf
// would be (docs/compilers/openapi.md#union-beside-structure): where the union
// the conjunction chooses is kept beside its body, every union is kept as that
// one is (loweredUnionKeptReason); otherwise a union passed over, or of a
// conjunction choosing none, is validation logic where its branches declare no
// shape against the body, and degraded where they do
// (docs/compilers/openapi.md#competing-keywords).
func keptUnionReason(loweringContext lowering.Ctx, schema *statement.Schema, union conjunctionUnion) ir.UnmodeledReason {
	if reason, kept := loweredUnionKeptReason(loweringContext, schema); kept {
		return reason
	}
	if setsDeclareShape(loweringContext, schema, union.branches()) {
		return ir.ReasonDegradedLowering
	}
	return ir.ReasonValidationOnly
}

// loweredUnionKeptReason returns the reason the union schema's conjunction
// chooses is kept under beside its body, and false where it is not kept but
// lowered: validation logic where its branches declare no shape against the
// body and none is dead, else degraded.
func loweredUnionKeptReason(loweringContext lowering.Ctx, schema *statement.Schema) (ir.UnmodeledReason, bool) {
	switch readLoweredUnion(loweringContext, schema).besideRest {
	case unionLeavesNoBranch, unionLeavesNullAlone, unionKeptByRest, unionKeptWithDeadBranch, unionUnresolvedBranch, unionHierarchyBase:
		return ir.ReasonDegradedLowering, true
	case unionKeptAsValidation, unionValidationOnly:
		return ir.ReasonValidationOnly, true
	default:
		return "", false
	}
}

// addKeptEntryPendingKeeps adds as pending keeps what keptEntryValue, an inline
// entry of comp written as role says it relates to the position, keeps beside
// what the allOf lowered to, shape: the entry, kept whole where its cause or
// the node's pending keeps say, reported by report, and each keyword it keeps,
// as written flat (addOwnKeywordPendingKeeps), warn turning the report of what
// has no home into a warning.
func addKeptEntryPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, comp allOfComposition,
	keptEntryValue keptEntry, role annotation.ConjunctRole, shape string, warn bool, report func(keptEntry) ir.Diagnostic,
) []ir.Diagnostic {
	if !keptEntryValue.keeps() {
		return nil
	}
	site := entrySiteAt(comp, keptEntryValue.entry.pointer, role)
	pendingKeeps.AddEntry(keptEntrySite(loweringContext, comp, keptEntryValue, site, report))
	var own annotation.PendingKeeps
	diags := addOwnKeywordPendingKeeps(loweringContext, &own, site, keptEntryValue, shape, warn)
	own.AsOneReading()
	pendingKeeps.AddAll(own)
	return diags
}

// keptEntrySite is the entry keptEntryValue of comp, written at site, as the
// node's pending keeps hold it: the entry as written, no entry where no JSON
// holds it, the extensions that leaves out, which no reading of the entry
// reports, and the reports of what its key holds, whole (report, naming every
// keyword it holds) or apart (otherwiseReport).
func keptEntrySite(loweringContext lowering.Ctx, comp allOfComposition, keptEntryValue keptEntry, site annotation.ConjunctSite,
	report func(keptEntry) ir.Diagnostic,
) annotation.KeptAllOfEntry {
	entry := keptEntryValue.entry
	whole, dropped := renderedWhole(entry.schema.Node)
	return annotation.KeptAllOfEntry{
		Site: site, Whole: whole, Dropped: dropped, Provenance: loweringContext.Place().At(entry.pointer), KeptWhole: keptEntryValue.keptWhole(),
		AgainstKept: failedRef(loweringContext, entry),
		ReportWhole: func(held []string, reason ir.UnmodeledReason) []ir.Diagnostic {
			told := keptEntryValue
			told.unreadKeywords = slices.DeleteFunc(heldOf(keptEntryValue, held), func(keyword string) bool {
				return slices.Contains(dropped, jsontext.Pointer("").AppendToken(keyword))
			})
			if !told.keptWhole() {
				if keptEntryValue.setsApart {
					// What collides is a value set, which the one warning reports.
					return nil
				}
				told.whole = keptWholeBecauseKeywordCannotShareEntry
			}
			told.reason = reason
			return append([]ir.Diagnostic{report(told)}, KeepDiscriminatorsWithin(loweringContext, nil, entry.pointer)...)
		},
		ReportApart: func(apart []string) []ir.Diagnostic {
			return append([]ir.Diagnostic{otherwiseReport(loweringContext, comp, apart, entry.pointer)},
				discriminatorsKept(loweringContext, apart, entry.pointer)...)
		},
	}
}

// renderedWhole renders node, an entry kept whole, but each vendor extension
// no JSON holds, which it leaves out, returning their pointers from node: nil
// where no JSON holds the rest, or nothing is left of it.
func renderedWhole(node *yaml.Node) (ir.RawValue, []jsontext.Pointer) {
	whole, dropped, err := annotation.RenderDroppingExtensions(node)
	if err != nil || len(dropped) > 0 && bytes.Equal(whole, []byte("{}")) {
		return nil, dropped
	}
	return whole, dropped
}

// heldOf returns the keywords an entry kept whole holds, what keptEntryValue
// leaves unread and the keywords its conjuncts added as pending keeps, in the
// order written.
func heldOf(keptEntryValue keptEntry, held []string) []string {
	out := slices.Clone(keptEntryValue.unreadKeywords)
	order := keptEntryValue.entry.schema.Schema
	for _, keyword := range held {
		if !slices.Contains(out, keyword) && keyIndex(order, keyword) < len(order.Keys) {
			out = append(out, keyword)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return keyIndex(order, a) - keyIndex(order, b) })
	return out
}

// keyIndex is the index of keyword among the keys schema writes, past every
// one where it writes none.
func keyIndex(schema *statement.Schema, keyword string) int {
	if i := slices.IndexFunc(schema.Keys, func(key statement.Key) bool { return key.Name == keyword }); i >= 0 {
		return i
	}
	return len(schema.Keys)
}

// otherwiseReport reports the keywords apart, which an inline entry of comp
// the position lowers from, written at pointer, writes otherwise than another
// conjunct keeps them, kept under its entry's key, which every carrier's key
// ends in, so the report names the entry's path. It names those conjuncts as
// written: the keywords beside the allOf, where they write one, else its
// other entries.
func otherwiseReport(loweringContext lowering.Ctx, comp allOfComposition, apart []string, pointer jsontext.Pointer) ir.Diagnostic {
	position, entry := heldAt(loweringContext, comp.pointer).Schema, heldAt(loweringContext, pointer).Schema
	written := func(key string) bool { return hasKey(position, boundFoldKey(entry, key)) }
	beside := slices.ContainsFunc(apart, written)
	elsewhere := slices.ContainsFunc(apart, func(key string) bool { return !written(key) })
	othersText, differ := "the keywords beside "+comp.subject(), "otherwise than"
	switch {
	case !beside:
		othersText, differ = "the other entries of "+comp.subject(), "differently from"
	case elsewhere:
		othersText += " and its other entries"
	}
	return loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s write %s %s this inline entry, and one Unmodeled entry under a keyword holds one value; the entry's are "+
			"kept verbatim under Unmodeled under the key naming it, %s, the rest of it lowered",
		othersText, strings.Join(apart, ", "), differ, comp.entryPath(pointer))
}

// boundFoldKey returns the keyword key, written on schema, settles with: the
// bound a boolean exclusive flag modifies (boundModifiedBy), which writes it
// as one unit, and key itself for any other.
func boundFoldKey(schema *statement.Schema, key string) string {
	if node := keyNode(schema, key); node != nil {
		if bound := boundModifiedBy(key, node); bound != "" {
			keyword, _ := annotation.EntryKeyword(bound)
			return keyword
		}
	}
	return key
}

// addOwnKeywordPendingKeeps adds a pending keep of each keyword of k.own,
// written at site, under its own key and the reason its slot gives, reported as
// beside the allOf: an unknown, content, dialect, unread or dynamic reference
// keyword at the keyword, a vendor extension in no finding, validation logic as
// the validation-only reader keeps it, and the rest in one finding at the entry
// (recordEntryUnhomed).
func addOwnKeywordPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, site annotation.ConjunctSite,
	keptEntryValue keptEntry, shape string, warn bool,
) []ir.Diagnostic {
	entrySchema, at := keptEntryValue.entry.schema.Schema, keptEntryValue.entry.pointer
	var kept ir.Unmodeled
	var reports annotation.KeptReports
	var unknown, unhomed, text, logic []string
	dialect := dialectIn(loweringContext.Rules().At(loweringContext.Position(at)), entrySchema)
	logical := validationOnlyKeys(loweringContext, entrySchema, at, dialect)
	for _, key := range keptEntryValue.own {
		ownKey := annotation.EntryKey("", key)
		switch canonicalKeyword := TwinKeyword(loweringContext, entrySchema, key); {
		case keptEntryValue.text.has(key):
			text = append(text, key)
		case annotation.DialectKeyword(canonicalKeyword):
			reports = append(reports, annotation.ReportsOf(ownKey, annotation.KeepDialectKeyword(&kept, entrySchema, key, at, loweringContext.Place(), dialect)...)...)
		case strings.HasPrefix(key, "x-"):
			_, keptDiags := keepSchemaKeyword(loweringContext, &kept, entrySchema, key, ir.ReasonVendorExtension, at)
			reports = append(reports, annotation.ReportsOf(ownKey, keptDiags...)...)
		case logical[key]:
			logic = append(logic, key)
		case keptEntryValue.carried[key] != nil:
			reports = append(reports, annotation.ReportsOf(ownKey, keptEntryValue.carried[key](&kept, entrySchema, at)...)...)
		case slices.Contains(useBoundKeywords, key):
			reports = append(reports, annotation.ReportsOf(ownKey, recordUseBoundKeyword(loweringContext, &kept, entrySchema, key, at)...)...)
		case keptEntryValue.setsApart && (key == "enum" || key == "const"):
			_, keptDiags := keepSchemaKeyword(loweringContext, &kept, entrySchema, key, ir.ReasonDegradedLowering, at)
			reports = append(reports, annotation.ReportsOf(ownKey, keptDiags...)...)
		case writesUnknown(loweringContext, entrySchema, key, at):
			unknown = append(unknown, key)
		default:
			unhomed = append(unhomed, keptEntryValue.addPendingKeepElsewhere(loweringContext, &kept, &reports, key)...)
		}
	}
	reports = append(reports, keepUnknownOf(loweringContext, &kept, entrySchema, unknown, at)...)
	reports = append(reports, keepValidationOnly(loweringContext, &kept, entrySchema, logic, at, dialect)...)
	diags := addPendingKeepsKeptAs(loweringContext, pendingKeeps, site, kept, reports, annotation.KeptByReader{}, entrySchema, true)
	addPendingKeeping(loweringContext, pendingKeeps, site, entrySchema, keeping{keys: text, reason: ir.ReasonNoIRHome,
		keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return keepTextBounds(loweringContext, unmodeled, entrySchema, keys, at, keptEntryValue.root)
		}})
	where := namesOf(keptEntryValue.entry).where
	unhomedKeeping := keeping{keys: unhomed, reason: ir.ReasonDegradedLowering, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordEntryUnhomed(loweringContext, unmodeled, keptEntryValue.entry, keys, shape, where, warn)
	}}
	if !warn {
		unhomedKeeping.keepAtPosition = func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return recordEntryUnhomed(loweringContext, unmodeled, keptEntryValue.entry, keys, shape, "", false)
		}
	}
	addPendingKeeping(loweringContext, pendingKeeps, site, entrySchema, unhomedKeeping)
	return diags
}

// addPendingKeepElsewhere keeps on kept what key, a keyword k keeps, is
// kept as by a keeper of its own, its reports, paired with key's, appended to
// reports: content vocabulary, an enum its own choice passes over, a union
// of validation logic and a dynamic reference. The reports of an enum a const
// chosen elsewhere passes over are the position's, drawn there, and paired
// with no key. It returns key where no such keeper keeps it, for the report of
// what has no home.
func (k keptEntry) addPendingKeepElsewhere(loweringContext lowering.Ctx, kept *ir.Unmodeled, reports *annotation.KeptReports, key string) []string {
	entrySchema, at, ownKey := k.entry.schema.Schema, k.entry.pointer, annotation.EntryKey("", key)
	switch {
	case key == "enum" && passesOverEnum(entrySchema):
		*reports = append(*reports, annotation.ReportsOf(ownKey,
			recordSkippedFamilies(loweringContext, nil, kept, entrySchema, dispatch{lowered: "const", skipped: []string{"enum"}}, at).Diagnostics()...)...)
	case key == "enum" && k.passedOverAt != "":
		passedOver := recordSkippedFamilies(loweringContext, nil, kept, entrySchema, dispatch{lowered: "const", skipped: []string{"enum"}}, at).Diagnostics()
		for i := range passedOver {
			if passedOver[i].Provenance.Pointer == at {
				passedOver[i].Provenance = loweringContext.Place().At(k.passedOverAt)
			}
		}
		*reports = append(*reports, annotation.ReportsOf("", passedOver...)...)
	case slices.Contains(contentKeywords, key) && !k.contentKeptBeside:
		*reports = append(*reports, annotation.ReportsOf(ownKey, keepContentKeyword(loweringContext, kept, entrySchema, key, at, noEncodingField)...)...)
	case slices.Contains(k.validation, key):
		*reports = append(*reports, annotation.ReportsOf(ownKey, keepValidationOnlyKeyword(loweringContext, kept, entrySchema, key, at)...)...)
	case isUnionKeyword(key) && k.unionWhy != "":
		*reports = append(*reports, annotation.ReportsOf(ownKey, keepEntryUnion(loweringContext, kept, entrySchema, key, at, k.unionWhy)...)...)
	case key == "$dynamicRef" || key == "$recursiveRef":
		*reports = append(*reports, annotation.ReportsOf(ownKey, keepEntryDynamicRef(loweringContext, kept, entrySchema, key, at)...)...)
	default:
		return []string{key}
	}
	return nil
}

// validationOnlyKeys returns the keywords the validation-only reader keeps of
// entrySchema, written at pointer in dialect, as written beside an allOf.
func validationOnlyKeys(loweringContext lowering.Ctx, entrySchema *statement.Schema, pointer jsontext.Pointer, dialect annotation.Dialect) map[string]bool {
	written := make([]string, 0, len(entrySchema.Keys))
	for _, key := range entrySchema.Keys {
		written = append(written, key.Name)
	}
	kept, _, _ := annotation.ValidationOnlyOf(entrySchema, written, pointer, loweringContext.Place(), dialect)
	out := map[string]bool{}
	for key := range kept {
		for _, keyword := range annotation.ValidationOnlyKeywordsOf(key) {
			out[keyword] = true
		}
	}
	return out
}

// keepValidationOnly keeps on kept the validation logic of logic, keywords
// entrySchema writes at pointer in dialect, as the validation-only reader keeps
// it beside an allOf, recording what no JSON holds as a discarded site, and
// keeps whole each discriminator within what it keeps.
func keepValidationOnly(loweringContext lowering.Ctx, kept *ir.Unmodeled, entrySchema *statement.Schema, logic []string, pointer jsontext.Pointer,
	dialect annotation.Dialect,
) annotation.KeptReports {
	if len(logic) == 0 {
		return nil
	}
	logical, unpreserved, reports := annotation.ValidationOnlyOf(entrySchema, logic, pointer, loweringContext.Place(), dialect)
	recordDiscardedSites(loweringContext, unpreserved)
	*kept = annotation.MergeUnmodeled(*kept, logical)
	return append(reports, keepValidationOnlyDiscriminators(loweringContext, logical)...)
}

// besideRef reports whether allOfEntryValue is what an allOf entry writing a
// $ref beside other keys writes beside it (statement.Schema.WrittenBeside): a
// conjunct of its own, kept as an inline entry's is
// (docs/compilers/openapi.md#allof-classification), though no inline entry.
func besideRef(allOfEntryValue allOfEntry) bool {
	return allOfEntryValue.schema.WrittenBeside != nil
}

// entryNames is how a report names an allOf entry: at the head of a sentence
// (lead), as the entry it is about (this), as what it keeps (kept), and as
// where a keyword it keeps is written (where).
type entryNames struct{ lead, this, kept, where string }

// namesOf returns how a report names e: as an inline entry, or as the
// conjunct written beside its $ref where it is one (besideRef), which holds
// every keyword an entry writes beside a $ref, one naming nothing included.
func namesOf(allOfEntryValue allOfEntry) entryNames {
	if besideRef(allOfEntryValue) {
		return entryNames{lead: "conjunct beside this allOf entry's $ref", this: "the conjunct beside this $ref",
			kept: "the conjunct", where: "beside this $ref"}
	}
	return entryNames{lead: "inline allOf entry", this: "this inline entry", kept: "the entry", where: "on this inline entry"}
}

// keepEntryUnion keeps the union keyword an inline entry entrySchema at pointer
// writes verbatim on unmodeled, as degraded_lowering, and reports it as the
// same union written beside the allOf is reported, why saying why it is no
// variant's.
func keepEntryUnion(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, entrySchema *statement.Schema, keyword string, pointer jsontext.Pointer, why string) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, unmodeled, entrySchema, keyword, ir.ReasonDegradedLowering, pointer)
	if !kept || why == unionKeptInReport {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s%s; union branches kept verbatim under Unmodeled", coDeclaredUnionWhyPrefix, why))
}

// keepEntryDynamicRef keeps the dynamic reference keyword the inline entry
// entrySchema at pointer writes verbatim on unmodeled, as degraded_lowering,
// and reports it at the keyword, as recordUnexpandedDynamicRef reports one
// beside the allOf: no entry expands one, as it is a conjunct the IR cannot
// intersect with the rest.
func keepEntryDynamicRef(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, entrySchema *statement.Schema, keyword string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, unmodeled, entrySchema, keyword, ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer+ids.Ptr(keyword),
		"%s, read as an entry of this allOf, was not expanded because it is written beside another conjunct, which "+
			"the IR cannot intersect with it; it is kept verbatim under Unmodeled", keyword))
}

// keepUnknownOf keeps the keywords of keys, each one entrySchema, the schema at
// pointer, writes that KeepUnknownKeywords keeps (writesUnknown), as it
// keeps them, and none of the others entrySchema writes.
func keepUnknownOf(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, entrySchema *statement.Schema, keys []string, pointer jsontext.Pointer) annotation.KeptReports {
	if len(keys) == 0 {
		return nil
	}
	var others []string
	for _, key := range entrySchema.Keys {
		if !slices.Contains(keys, key.Name) {
			others = append(others, key.Name)
		}
	}
	undefined := slices.DeleteFunc(undefinedKeywords(loweringContext, entrySchema), func(key string) bool { return !slices.Contains(keys, key) })
	unpreserved, reports := annotation.UnknownKeywordsIn(unmodeled, entrySchema, pointer, loweringContext.Place(), others...)
	recordDiscardedSites(loweringContext, unpreserved)
	return append(reports, annotation.UndefinedKeywordsIn(unmodeled, entrySchema, undefined, pointer, loweringContext.Place())...)
}

// recordEntryUnhomed keeps each of unhomed, keywords the entry e writes that
// no home the position lowered to, shape, holds, as degraded_lowering
// (keepUnreadKeys), and reports them in one finding at the entry, where says how
// they are written: a warning where warn says e declares a type no object is,
// which the composed model asserts it is. A where of "" words them as written
// beside the allOf (recordUnread), for keywords several entries keep alike,
// which the node reports at its position.
func recordEntryUnhomed(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, allOfEntryValue allOfEntry, unhomed []string,
	shape, where string, warn bool,
) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, unmodeled, allOfEntryValue.schema.Schema, unhomed, allOfEntryValue.pointer)
	if len(kept) == 0 {
		return diags
	}
	if where == "" {
		return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, allOfEntryValue.pointer, unreadReport, shape, strings.Join(kept, ", ")))
	}
	if warn {
		return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, allOfEntryValue.pointer,
			"%s declares a type that is not an object, which the composed model asserts it is; "+
				"%s, written on it, kept verbatim under Unmodeled", namesOf(allOfEntryValue).lead, strings.Join(kept, ", ")))
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, allOfEntryValue.pointer,
		"this allOf lowered to %s, which has no home for %s written %s; kept verbatim under Unmodeled",
		shape, strings.Join(kept, ", "), where))
}

// wholeWhy words why keptEntryValue is kept whole where its cause says so
// whatever the position lowered to, and is "" where the caller's own wording
// says it.
func wholeWhy(keptEntryValue keptEntry) string {
	names := namesOf(keptEntryValue.entry)
	switch keptEntryValue.whole {
	case keptWholeBecauseReadAgainstAnotherBase:
		return "this " + names.lead + " reads its $refs against another base than the position does, as an " +
			"identifier at or above it names another URI, so nothing it writes folds or is kept apart; " + names.kept +
			" (" + strings.Join(keptEntryValue.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
	case keptWholeBecauseConjunctsDisagree:
		return disagreedWhy(keptEntryValue.unreadKeywords, names, keptEntryValue.folded)
	case keptWholeBecauseKeywordCannotShareEntry:
		return "another conjunct of this allOf writes a keyword " + names.this + " keeps otherwise, and one Unmodeled entry " +
			"under that keyword holds one value; " + names.kept + " (" + strings.Join(keptEntryValue.unreadKeywords, ", ") +
			") is kept verbatim under Unmodeled"
	default:
		return ""
	}
}

// wholeCode is the code a report of keptEntryValue, kept whole, takes: the one
// a validation-only keyword's takes where its reason is that, as each of its
// keywords would draw, else the one of a degraded lowering.
func wholeCode(keptEntryValue keptEntry) string {
	if keptEntryValue.reason == ir.ReasonValidationOnly {
		return diag.ValidationOnlyKeyword
	}
	return diag.DegradedConstruct
}

// keepFailedRefs keeps beside the composed model m what the $ref entries of
// comp at the indices failed, each reference of which names nothing, write
// beside the reference: each keyword as an inline entry's is kept
// (entryKeeps), or the entry whole where one is. It returns the entries kept
// apart, whose references keepUncomposedRefs keeps. The failure itself is
// reported where the reference is written (fillRefEntry), so nothing here
// reports it again.
func keepFailedRefs(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, comp allOfComposition, failed []int,
) ([]keptRefEntry, []ir.Diagnostic) {
	diags := make([]ir.Diagnostic, 0, len(failed))
	var apart []keptRefEntry
	for _, i := range failed {
		keptEntryValue := comp.kept[i]
		if !keptEntryValue.keptWhole() {
			apart = append(apart, keptRefEntry{entry: keptEntryValue.entry})
		}
		diags = append(diags, addKeptEntryPendingKeeps(loweringContext, pendingKeeps, comp, keptEntryValue, annotation.WritesBeside, nodeShape(ir.KindModel), false,
			func(otherKeptEntry keptEntry) ir.Diagnostic {
				return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(otherKeptEntry), otherKeptEntry.entry.pointer, "%s", failedRefWholeWhy(otherKeptEntry))
			})...)
	}
	return apart, diags
}

// failedRefWholeWhy words why the $ref entry keptEntryValue, naming nothing, is
// kept whole.
func failedRefWholeWhy(keptEntryValue keptEntry) string {
	return "this allOf entry's $ref names nothing, so nothing reads what it writes, and a keyword that reads the " +
		"others beside it, or that another conjunct writes otherwise, cannot be kept apart; the entry (" +
		strings.Join(keptEntryValue.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
}
