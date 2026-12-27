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
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// keptEntry is what one inline allOf entry keeps verbatim beside what its
// position lowered to (docs/compilers/openapi.md#allof-inline-residue): each
// keyword nothing read, under the key and reason it has beside the allOf, or
// the entry whole where a keyword of it is read against the rest of it. The
// node's pending keeps settle what another conjunct writes alike or otherwise.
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
	// carried keeps each keyword the carrier holding the position has no field
	// for, as it keeps its own, nil at a node.
	carried UseSiteKeywordPreserver
	// reason is what the entry kept whole is kept as, the reason its pending keeps
	// share once the node settles, for its report.
	reason ir.UnmodeledReason
	// unionWhy says why a union the entry keeps is no variant's, as the same
	// union written beside the allOf says it (lowerCoDeclaredUnion), "" where
	// the entry's position composes.
	unionWhy string
	// passedOverAt is the position whose chosen const passes over an enum the
	// entry writes, reported there as the same enum written beside it is, ""
	// where no const is chosen.
	passedOverAt jsontext.Pointer
	// text is the value bounds the position's own node or holder keeps
	// verbatim, its value of another kind, root saying which, whose
	// Constraints hold none of them own keeps (keepTextBounds).
	text keySet
	// whole is why the entry is kept whole for a cause read before lowering,
	// keptApart where none is.
	whole wholeCause
	root  boundRoot
	// folded says the entry folds what its conjuncts agree on, beside what it
	// keeps (allOfEntryFolding).
	folded bool
	// contentKeptBeside says the entry's content vocabulary is kept beside a
	// $ref to a target carrying an Encoding of another name, reported as a
	// kept format is (keywordBesideRef.keepsContentOf).
	contentKeptBeside bool
	// setsApart says the position's value sets share no member, which its one
	// warning reports, so the entry's own reports name none of them.
	setsApart bool
}

// UseSiteKeywordPreserver keeps a keyword a carrier has no field for, written by
// schema at pointer, onto unmodeled, reporting whether it handled the keyword.
type UseSiteKeywordPreserver interface {
	KeepCarrierKeyword(keyword string, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) (diags []ir.Diagnostic, handled bool)
}

// keeps reports whether k keeps anything.
func (k keptEntry) keeps() bool { return k.keptWhole() || len(k.own) > 0 }

// keptWhole reports whether k is kept whole for a cause read before lowering,
// holding what its entry writes (unmodeled.KeptAllOfEntry.KeptWhole).
func (k keptEntry) keptWhole() bool { return k.whole != keptApart }

// wholeCause is why an inline allOf entry is kept whole.
type wholeCause uint8

const (
	// keptApart is the zero value: an entry keeping each keyword under its own key.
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
	// another conjunct writes otherwise (allOfEntryFoldingOf).
	keptWholeBecauseConjunctsDisagree
	// keptWholeBecauseKeywordCannotShareEntry marks one keeping a keyword
	// another conjunct keeps otherwise, which one Unmodeled entry under that
	// keyword cannot hold.
	keptWholeBecauseKeywordCannotShareEntry
	// keptWholeBecauseNodeHoldsKeyword marks one keeping a keyword the lowered
	// node already holds in a typed field with another value.
	keptWholeBecauseNodeHoldsKeyword
)

// entryKeeps decides what each inline entry of comp, the allOf schema writes,
// keeps of what unreadKeywordsOf says it left unread, by index. closure names
// a keyword the position types no closure from, and folding is
// schema's folding, nil where its allOf does not decide. What another conjunct
// of the node writes otherwise the node's pending keeps settle.
func entryKeeps(loweringContext schemactx.Context, schema *schemaast.Schema, comp allOfComposition, unreadKeywordsOf func(int) []string,
	folding allOfEntryFolding, closure func(string) bool,
) []keptEntry {
	out := make([]keptEntry, len(comp.entries))
	for i := range comp.entries {
		out[i] = keptEntry{entry: comp.entries[i], unreadKeywords: withDraftDependencies(loweringContext, schema, comp.pointer, comp.entries[i].schema.Schema, unreadKeywordsOf(i))}
		kept := keptOf(loweringContext, out[i])
		if len(kept) == 0 {
			continue
		}
		out[i].whole = wholeCauseOf(loweringContext, comp.entries, i, out[i].unreadKeywords, folding, closure, kept)
		out[i].folded = folding.entryFoldsIntoPosition != nil && folding.entryFoldsIntoPosition[i]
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

// withDraftDependencies returns unreadKeywords, what entrySchema leaves
// unread, with the `dependencies` it writes where foldsNoDependencies says
// that does not fold: kept, it is held against the position's as any keyword
// two conjuncts keep is.
func withDraftDependencies(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, entrySchema *schemaast.Schema, unreadKeywords []string) []string {
	if !hasKey(entrySchema, "dependencies") || slices.Contains(unreadKeywords, "dependencies") || !foldsNoDependencies(loweringContext, schema, pointer) {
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
func foldsNoDependencies(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	return hasKey(schema, "dependencies") && writesUnknown(loweringContext, schema, "dependencies", pointer)
}

// keptOf is what of kept's unreadKeywords a rule does not consume
// (consumedByRule): what the entry keeps, whole or apart.
func keptOf(loweringContext schemactx.Context, kept keptEntry) []string {
	if len(kept.unreadKeywords) == 0 {
		return nil
	}
	entrySchema := kept.entry.schema.Schema
	return slices.DeleteFunc(slices.Clone(kept.unreadKeywords), func(key string) bool {
		return consumedByRule(loweringContext, entrySchema, key, kept.entry.pointer)
	})
}

// consumedByRule reports whether key, a key entrySchema writes at pointer, is
// one the dialect reads as a target or drops, beside an allOf and on its entry
// alike: one scoped to its own object that says nothing of the instance, as a
// comment or an anchor, where the dialect entrySchema is read in defines it
// (docs/compilers/openapi.md#dialect-keywords).
func consumedByRule(loweringContext schemactx.Context, entrySchema *schemaast.Schema, key string, pointer jsontext.Pointer) bool {
	written, ok := entrySchema.Key(key)
	if !ok || rulesOf(loweringContext, entrySchema).KeywordScopeOf(key) != specrules.KeywordScopeOwnObject || schemaast.ReadBeside(written, "") {
		return false
	}
	return !writesUnknown(loweringContext, entrySchema, key, pointer)
}

// wholeCauseOf returns why the inline entry at index i of comp, leaving
// unreadKeywords unread, of which it keeps kept, is kept whole for a cause read
// before lowering, and keptApart where none is: a keyword another conjunct
// keeps otherwise the node's pending keeps settle.
func wholeCauseOf(loweringContext schemactx.Context, entries []allOfEntry, i int, unreadKeywords []string, folding allOfEntryFolding,
	closure func(string) bool, kept []string,
) wholeCause {
	entry := entries[i]
	switch {
	case slices.ContainsFunc(unreadKeywords, closure) || slices.ContainsFunc(unreadKeywords, scopedConstraint(rulesOf(loweringContext, entry.schema.Schema))):
		return keptWholeBecauseOfClosure
	case entry.capped || slices.Contains(unreadKeywords, "allOf"):
		return keptWholeBecauseAllOfNotFlattened
	case folding.rebased != nil && folding.rebased[i] || readsElsewhere(loweringContext, entries, entry, kept):
		return keptWholeBecauseReadAgainstAnotherBase
	case entry.schema.Ref == nil && !folding.foldsWhole(i) && disagreed(loweringContext, entry.schema.Schema, unreadKeywords):
		return keptWholeBecauseConjunctsDisagree
	default:
		return keptApart
	}
}

// failedRef reports whether entryStatement is a $ref entry whose reference
// lands on no schema, as resolveSchemaRef finds, a loop of $refs among them: no
// node names it, so nothing reads what it writes.
func failedRef(loweringContext schemactx.Context, entryStatement *schemaast.NormalizedSchema) bool {
	return entryStatement.Ref != nil && !namesReferent(loweringContext, entryStatement)
}

// failedRefUnreadKeywords is what the $ref entry entryStatement writes that
// nothing reads, in the order written, where its reference names nothing, else
// nil: every keyword beside the reference but `required`, which the
// composition's members read (compositionRequired). Where the reference
// resolves, its target's alias homes the keywords beside it (fillRefEntry).
func failedRefUnreadKeywords(loweringContext schemactx.Context, entryStatement *schemaast.NormalizedSchema) []string {
	if !failedRef(loweringContext, entryStatement) {
		return nil
	}
	keyword, _ := refSpelling(entryStatement)
	return unmergedEntryKeys(entryStatement.Schema, func(key string) bool { return key == keyword || key == "required" })
}

// scopedConstraint returns whether a keyword, read with rules, constrains the
// instance and is scoped to its own object (specrules.KeywordScopeOf): an
// unevaluated one, which on an entry holds the instance to what that entry
// alone evaluates. Identifiers and comments are scoped so too and constrain
// nothing, and a key the rows do not define is kept where written.
func scopedConstraint(rules specrules.SchemaRules) func(string) bool {
	return func(keyword string) bool {
		switch specrules.ParamKeyOf(keyword) {
		case specrules.SlotResource, specrules.SlotNotes, specrules.SlotUnknown:
			return false
		default:
			return (rules.Defines(keyword) || rules.Later(keyword)) && rules.KeywordScopeOf(keyword) == specrules.KeywordScopeOwnObject
		}
	}
}

// readsElsewhere reports whether a keyword the inline entry entry of
// comp keeps, of unreadKeywords, writes a relative reference at any depth, read
// against another base than the position's: an identifier at or above the entry
// names another URI (underID, readsAtPosition), so the reference, kept apart
// from that identifier, would name another schema. What the entry merges in
// place is lowered where it is written, against its own base.
func readsElsewhere(loweringContext schemactx.Context, entries []allOfEntry, entry allOfEntry, unreadKeywords []string) bool {
	entrySchema := entry.schema.Schema
	if !underID(entry, entrySchema, idWrappers(entries)) {
		return false
	}
	return slices.ContainsFunc(unreadKeywords, func(key string) bool {
		raw, err := unmodeled.RawFromNode(keyNode(entrySchema, key))
		return err != nil || unmodeled.WritesReference(raw)
	}) && !readsAtPosition(loweringContext, entrySchema, entry.pointer)
}

// keptUnionReason is the reason union, a union the conjunction of schema writes
// that a node keeps verbatim, is kept under, as one written beside the allOf
// would be (docs/compilers/openapi.md#union-beside-structure): where the union
// the conjunction chooses is kept beside its rest, every union is kept as that
// one is; otherwise degraded where its branches declare a shape against the
// rest (docs/compilers/openapi.md#competing-keywords).
func keptUnionReason(loweringContext schemactx.Context, schema *schemaast.Schema, union conjunctionUnion) ir.UnmodeledReason {
	if reason, kept := loweredUnionKeptReason(loweringContext, schema); kept {
		return reason
	}
	if setsDeclareShape(loweringContext, schema, union.branches()) {
		return ir.ReasonDegradedLowering
	}
	return ir.ReasonValidationOnly
}

// loweredUnionKeptReason returns the reason the union schema's conjunction
// chooses is kept under beside its rest, and false where it is not kept but
// lowered.
func loweredUnionKeptReason(loweringContext schemactx.Context, schema *schemaast.Schema) (ir.UnmodeledReason, bool) {
	switch outcome := readLoweredUnion(loweringContext, schema).besideRest.(type) {
	case unionLeavesNoBranch, unionLeavesNullAlone:
		return ir.ReasonDegradedLowering, true
	case unionKeptByRest:
		if outcome.shape == keptRestAsValidation {
			return ir.ReasonValidationOnly, true
		}
		return ir.ReasonDegradedLowering, true
	case unionComposedWithRest:
		switch outcome.shape {
		case composedUnresolvedBranch, composedHierarchyBase:
			return ir.ReasonDegradedLowering, true
		case composedValidationOnly:
			return ir.ReasonValidationOnly, true
		case composedDistributed, composedSplitByKind, composedRoutedSubtype:
		default:
		}
	case unionNoneLowered, unionAlone, unionLiftsNull, unionConjoined, unionMembersFilteredByRest, unionSaysNothing:
	default:
	}
	return "", false
}

// addKeptEntryPendingKeeps adds as pending keeps what kept, an inline
// entry of comp related to the position as role says, keeps beside shape, what
// the allOf lowered to: the entry, reported by report where kept whole, and
// each keyword it keeps as written flat, warn turning the report of what has
// no home into a warning.
func addKeptEntryPendingKeeps(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, comp allOfComposition,
	kept keptEntry, role unmodeled.ConjunctRole, shape string, warn bool, report func(keptEntry) ir.Diagnostic,
) []ir.Diagnostic {
	if !kept.keeps() {
		return nil
	}
	site := entrySiteAt(comp, kept.entry.pointer, role)
	pendingKeeps.AddEntry(keptEntrySite(loweringContext, comp.pointer, comp.subject(), kept, site, report))
	var own unmodeled.Collector
	diags := addOwnKeywordPendingKeeps(loweringContext, &own, site, kept, shape, warn)
	own.AsOneReading()
	pendingKeeps.AddAll(own)
	return diags
}

// keptEntrySite is the entry kept of an allOf at compPointer with
// subject, written at site, as the node's pending keeps hold it, with the
// reports of what its key holds, whole (report) or apart (otherwiseReport).
func keptEntrySite(loweringContext schemactx.Context, compPointer jsontext.Pointer, subject string, kept keptEntry, site unmodeled.ConjunctSite,
	report func(keptEntry) ir.Diagnostic,
) unmodeled.KeptAllOfEntry {
	entry := kept.entry
	whole, dropped := renderedWhole(entry.schema.Node)
	handlers := &runTrackersOf(loweringContext).settlementHandlers
	wholeReport := handlers.addWholeReport(func(held []string, reason ir.UnmodeledReason, collidedWithNode bool) []ir.Diagnostic {
		told := kept
		told.unreadKeywords = slices.DeleteFunc(heldOf(kept, held), func(keyword string) bool {
			target := jsonpointer.Append("", keyword)
			return slices.ContainsFunc(dropped, func(drop unmodeled.DroppedExtension) bool {
				return drop.Pointer == target
			})
		})
		if !told.keptWhole() {
			if kept.setsApart {
				// What collides is a value set, which the one warning reports.
				return nil
			}
			if collidedWithNode {
				told.whole = keptWholeBecauseNodeHoldsKeyword
			} else {
				told.whole = keptWholeBecauseKeywordCannotShareEntry
			}
		}
		told.reason = reason
		return append([]ir.Diagnostic{report(told)}, KeepDiscriminatorsWithin(loweringContext, nil, entry.pointer)...)
	})
	apartReport := handlers.addApartReport(func(apart []string) []ir.Diagnostic {
		return append([]ir.Diagnostic{otherwiseReport(loweringContext, compPointer, subject, apart, entry.pointer)},
			discriminatorsKept(loweringContext, apart, entry.pointer)...)
	})
	return unmodeled.KeptAllOfEntry{
		Site:        site,
		Whole:       whole,
		Dropped:     dropped,
		Provenance:  loweringContext.Place().At(entry.pointer),
		WholeReport: wholeReport,
		ApartReport: apartReport,
		KeptWhole:   kept.keptWhole(),
		AgainstKept: failedRef(loweringContext, entry.schema),
	}
}

// renderedWhole renders node, an entry kept whole, but each vendor extension
// no JSON holds, which it leaves out, returning their drops from node: nil
// where no JSON holds the rest, or nothing is left of it.
func renderedWhole(node *yaml.Node) (ir.RawValue, []unmodeled.DroppedExtension) {
	whole, dropped, err := unmodeled.RenderDroppingExtensions(node)
	if err != nil || len(dropped) > 0 && bytes.Equal(whole, []byte("{}")) {
		return nil, dropped
	}
	return whole, dropped
}

// heldOf returns the keywords an entry kept whole holds, what kept
// leaves unread and the keywords its conjuncts added as pending keeps, in the
// order written.
func heldOf(kept keptEntry, held []string) []string {
	out := slices.Clone(kept.unreadKeywords)
	order := kept.entry.schema.Schema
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
func keyIndex(schema *schemaast.Schema, keyword string) int {
	if i := slices.IndexFunc(schema.Keys, func(key schemaast.Key) bool { return key.Name == keyword }); i >= 0 {
		return i
	}
	return len(schema.Keys)
}

// otherwiseReport reports the keywords apart, which an inline entry of comp
// the position lowers from, written at pointer, writes otherwise than another
// conjunct keeps them, kept under its entry's key, which every carrier's key
// ends in, so the report names the entry's path.
func otherwiseReport(loweringContext schemactx.Context, compPointer jsontext.Pointer, subject string, apart []string, pointer jsontext.Pointer) ir.Diagnostic {
	position, entry := heldAt(loweringContext, compPointer).Schema, heldAt(loweringContext, pointer).Schema
	written := func(key string) bool { return hasKey(position, boundFoldKey(entry, key)) }
	beside := slices.ContainsFunc(apart, written)
	elsewhere := slices.ContainsFunc(apart, func(key string) bool { return !written(key) })
	othersText, differ := "the keywords beside "+subject, "otherwise than"
	switch {
	case !beside:
		othersText, differ = "the other entries of "+subject, "differently from"
	case elsewhere:
		othersText += " and its other entries"
	}
	return loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s write %s %s this inline entry, and one Unmodeled entry under a keyword holds one value; the entry's are "+
			"kept verbatim under Unmodeled under the key naming it, %s, the rest of it lowered",
		othersText, strings.Join(apart, ", "), differ, allOfEntryPath(compPointer, pointer))
}

// boundFoldKey returns the keyword key, written on schema, settles with: the
// bound a boolean exclusive flag modifies (boundModifiedBy), which writes it
// as one unit, and key itself for any other.
func boundFoldKey(schema *schemaast.Schema, key string) string {
	if node := keyNode(schema, key); node != nil {
		if bound := boundModifiedBy(key, node); bound != "" {
			keyword, _ := unmodeled.EntryKeyword(bound)
			return keyword
		}
	}
	return key
}

// addOwnKeywordPendingKeeps adds a pending keep of each keyword of
// entryKept.own, written at site, under its own key and the reason its
// slot gives, reported as the same keyword written beside the allOf is.
func addOwnKeywordPendingKeeps(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, site unmodeled.ConjunctSite,
	entryKept keptEntry, shape string, warn bool,
) []ir.Diagnostic {
	entrySchema, at := entryKept.entry.schema.Schema, entryKept.entry.pointer
	var kept ir.Unmodeled
	var reports unmodeled.KeptReports
	var unknown, unhomed, textBounds, logic []string
	dialect := dialectIn(loweringContext.Rules().RulesAt(loweringContext.DocPointer(at)), entrySchema)
	logical := validationOnlyKeys(loweringContext, entrySchema, at, dialect)
	for _, key := range entryKept.own {
		ownKey := unmodeled.EntryKey("", key)
		switch canonicalKeyword := CanonicalKeyword(loweringContext, entrySchema, key); {
		case entryKept.text.has(key):
			textBounds = append(textBounds, key)
		case annotation.DialectKeyword(canonicalKeyword):
			reports = append(reports, unmodeled.ReportsOf(ownKey, annotation.KeepDialectKeyword(&kept, entrySchema, key, at, loweringContext.Place(), dialect)...)...)
		case strings.HasPrefix(key, "x-"):
			_, keptDiags := keepSchemaKeyword(loweringContext, &kept, entrySchema, key, ir.ReasonVendorExtension, at)
			reports = append(reports, unmodeled.ReportsOf(ownKey, keptDiags...)...)
		case logical[key]:
			logic = append(logic, key)
		default:
			if entryKept.carried != nil {
				if carriedDiags, handled := entryKept.carried.KeepCarrierKeyword(key, &kept, entrySchema, at); handled {
					reports = append(reports, unmodeled.ReportsOf(ownKey, carriedDiags...)...)
					continue
				}
			}
			switch {
			case slices.Contains(useBoundKeywords, key):
				reports = append(reports, unmodeled.ReportsOf(ownKey, recordUseBoundKeyword(loweringContext, &kept, entrySchema, key, at)...)...)
			case entryKept.setsApart && (key == "enum" || key == "const"):
				_, apartDiags := keepSchemaKeyword(loweringContext, &kept, entrySchema, key, ir.ReasonDegradedLowering, at)
				reports = append(reports, unmodeled.ReportsOf(ownKey, apartDiags...)...)
			case writesUnknown(loweringContext, entrySchema, key, at):
				unknown = append(unknown, key)
			default:
				unhomed = append(unhomed, entryKept.addPendingKeepElsewhere(loweringContext, &kept, &reports, key)...)
			}
		}
	}
	reports = append(reports, keepUnknownOf(loweringContext, &kept, entrySchema, unknown, at)...)
	reports = append(reports, keepValidationOnly(loweringContext, &kept, entrySchema, logic, at, dialect)...)
	diags := addPendingKeepsKeptAs(loweringContext, pendingKeeps, site, kept, reports, unmodeled.KeptByReader, entrySchema, true)
	addPendingKeeping(loweringContext, pendingKeeps, site, entrySchema, keeping{keys: textBounds, reason: ir.ReasonUnimplemented,
		keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return keepTextBounds(loweringContext, keptMap, entrySchema, keys, at, entryKept.root)
		}})
	where := namesOf(entryKept.entry.schema).where
	unhomedKeeping := keeping{keys: unhomed, reason: ir.ReasonDegradedLowering, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordEntryUnhomed(loweringContext, keptMap, entryKept.entry, keys, shape, where, warn)
	}}
	if !warn {
		unhomedKeeping.keepAtPosition = func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return recordEntryUnhomed(loweringContext, keptMap, entryKept.entry, keys, shape, "", false)
		}
	}
	addPendingKeeping(loweringContext, pendingKeeps, site, entrySchema, unhomedKeeping)
	return diags
}

// addPendingKeepElsewhere keeps on kept key, a keyword k keeps, where a
// dedicated keeping keeps it, appending its reports, paired with key, to
// reports, and returns key where none does, for the report of what has no home.
// An enum a const chosen elsewhere passes over is reported at that position,
// paired with no key.
func (k keptEntry) addPendingKeepElsewhere(loweringContext schemactx.Context, kept *ir.Unmodeled, reports *unmodeled.KeptReports, key string) []string {
	entrySchema, at, ownKey := k.entry.schema.Schema, k.entry.pointer, unmodeled.EntryKey("", key)
	switch {
	case key == "enum" && passesOverEnum(entrySchema):
		*reports = append(*reports, unmodeled.ReportsOf(ownKey,
			recordSkippedFamilies(loweringContext, nil, kept, entrySchema, dispatch{lowered: "const", skipped: []string{"enum"}}, at).Diagnostics()...)...)
	case key == "enum" && k.passedOverAt != "":
		passedOver := recordSkippedFamilies(loweringContext, nil, kept, entrySchema, dispatch{lowered: "const", skipped: []string{"enum"}}, at).Diagnostics()
		for i := range passedOver {
			if passedOver[i].Provenance.Pointer == at {
				passedOver[i].Provenance = loweringContext.Place().At(k.passedOverAt)
			}
		}
		*reports = append(*reports, unmodeled.ReportsOf("", passedOver...)...)
	case slices.Contains(contentKeywords, key) && !k.contentKeptBeside:
		*reports = append(*reports, unmodeled.ReportsOf(ownKey, keepContentKeyword(loweringContext, kept, entrySchema, key, at, noEncodingField)...)...)
	case slices.Contains(k.validation, key):
		*reports = append(*reports, unmodeled.ReportsOf(ownKey, keepValidationOnlyKeyword(loweringContext, kept, entrySchema, key, at)...)...)
	case isUnionKeyword(key) && k.unionWhy != "":
		*reports = append(*reports, unmodeled.ReportsOf(ownKey, keepEntryUnion(loweringContext, kept, entrySchema, key, at, k.unionWhy)...)...)
	case key == "$dynamicRef" || key == "$recursiveRef":
		*reports = append(*reports, unmodeled.ReportsOf(ownKey, keepEntryDynamicRef(loweringContext, kept, entrySchema, key, at)...)...)
	default:
		return []string{key}
	}
	return nil
}

// validationOnlyKeys returns the keywords the validation-only reader keeps of
// entrySchema, written at pointer in dialect, as written beside an allOf.
func validationOnlyKeys(loweringContext schemactx.Context, entrySchema *schemaast.Schema, pointer jsontext.Pointer, dialect unmodeled.Dialect) map[string]bool {
	written := make([]string, 0, len(entrySchema.Keys))
	for _, key := range entrySchema.Keys {
		written = append(written, key.Name)
	}
	kept, _, _ := unmodeled.ValidationOnlyOf(entrySchema, written, pointer, loweringContext.Place(), dialect)
	out := map[string]bool{}
	for key := range kept {
		for _, keyword := range unmodeled.ValidationOnlyKeywordsOf(key) {
			out[keyword] = true
		}
	}
	return out
}

// keepValidationOnly keeps on kept the validation logic of logic, keywords
// entrySchema writes at pointer in dialect, as the validation-only reader keeps
// it beside an allOf, recording what no JSON holds as a discarded site, and
// keeps whole each discriminator within what it keeps.
func keepValidationOnly(loweringContext schemactx.Context, kept *ir.Unmodeled, entrySchema *schemaast.Schema, logic []string, pointer jsontext.Pointer,
	dialect unmodeled.Dialect,
) unmodeled.KeptReports {
	if len(logic) == 0 {
		return nil
	}
	logical, unpreserved, reports := unmodeled.ValidationOnlyOf(entrySchema, logic, pointer, loweringContext.Place(), dialect)
	recordDiscardedSites(loweringContext, unpreserved)
	*kept = unmodeled.MergeUnmodeled(*kept, logical)
	return append(reports, keepValidationOnlyDiscriminators(loweringContext, logical)...)
}

// besideRef reports whether entryStatement is what an allOf entry writing a
// $ref beside other keys writes beside it (schemaast.Schema.EntrySiblingRef): a
// conjunct of its own, kept as an inline entry's is
// (docs/compilers/openapi.md#allof-classification), though no inline entry.
func besideRef(entryStatement *schemaast.NormalizedSchema) bool {
	return entryStatement.EntrySiblingRef != nil
}

// entryNames is how a report names an allOf entry: at the head of a sentence
// (lead), as the entry it is about (this), as what it keeps (kept), and as
// where a keyword it keeps is written (where).
type entryNames struct{ lead, this, kept, where string }

// namesOf returns how a report names entryStatement: as an inline entry, or as
// the conjunct written beside its $ref where it is one (besideRef), which holds
// every keyword an entry writes beside a $ref, one naming nothing included.
func namesOf(entryStatement *schemaast.NormalizedSchema) entryNames {
	if besideRef(entryStatement) {
		return entryNames{lead: "conjunct beside this allOf entry's $ref", this: "the conjunct beside this $ref",
			kept: "the conjunct", where: "beside this $ref"}
	}
	return entryNames{lead: "inline allOf entry", this: "this inline entry", kept: "the entry", where: "on this inline entry"}
}

// keepEntryUnion keeps the union keyword an inline entry entrySchema at pointer
// writes verbatim on unmodeled, as degraded_lowering, and reports it as the
// same union written beside the allOf is reported, why saying why it is no
// variant's.
func keepEntryUnion(loweringContext schemactx.Context, keptMap *ir.Unmodeled, entrySchema *schemaast.Schema, keyword string, pointer jsontext.Pointer, why string) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, entrySchema, keyword, ir.ReasonDegradedLowering, pointer)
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
func keepEntryDynamicRef(loweringContext schemactx.Context, keptMap *ir.Unmodeled, entrySchema *schemaast.Schema, keyword string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, entrySchema, keyword, ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(pointer, keyword),
		"%s, read as an entry of this allOf, was not expanded because it is written beside another conjunct, which "+
			"the IR cannot intersect with it; it is kept verbatim under Unmodeled", keyword))
}

// keepUnknownOf keeps the keywords of keys, each one entrySchema, the schema at
// pointer, writes that KeepUnknownKeywords keeps (writesUnknown), as it
// keeps them, and none of the others entrySchema writes.
func keepUnknownOf(loweringContext schemactx.Context, keptMap *ir.Unmodeled, entrySchema *schemaast.Schema, keys []string, pointer jsontext.Pointer) unmodeled.KeptReports {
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
	unpreserved, reports := unmodeled.UnknownKeywordsIn(keptMap, entrySchema, pointer, loweringContext.Place(), others...)
	recordDiscardedSites(loweringContext, unpreserved)
	return append(reports, unmodeled.UndefinedKeywordsIn(keptMap, entrySchema, undefined, pointer, loweringContext.Place())...)
}

// recordEntryUnhomed keeps each of unhomed, keywords entry writes
// that no home the position lowered to, shape, holds, as degraded_lowering, and
// reports them in one finding at the entry, where saying how they are written:
// a warning where warn says the entry declares a type no object is, which the
// composed model asserts it is. A where of "" words them as written beside the
// allOf, for keywords several entries keep alike.
func recordEntryUnhomed(loweringContext schemactx.Context, keptMap *ir.Unmodeled, entry allOfEntry, unhomed []string,
	shape, where string, warn bool,
) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, keptMap, entry.schema.Schema, unhomed, entry.pointer)
	if len(kept) == 0 {
		return diags
	}
	if where == "" {
		return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, entry.pointer, unreadReport, shape, strings.Join(kept, ", ")))
	}
	if warn {
		verb := "is"
		if len(kept) > 1 {
			verb = "are"
		}
		return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, entry.pointer,
			"%s declares a type that is not an object, which the composed model asserts it is; "+
				"%s, written on it, %s kept verbatim under Unmodeled — align the conflicting type or split the schema",
			namesOf(entry.schema).lead, strings.Join(kept, ", "), verb))
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, entry.pointer,
		"this allOf lowered to %s, which has no home for %s written %s; kept verbatim under Unmodeled",
		shape, strings.Join(kept, ", "), where))
}

// wholeWhy words why entryKept is kept whole where its cause says so
// whatever the position lowered to, and is "" where the caller's own wording
// says it.
func wholeWhy(entryKept keptEntry) string {
	names := namesOf(entryKept.entry.schema)
	switch entryKept.whole {
	case keptWholeBecauseReadAgainstAnotherBase:
		return "this " + names.lead + " reads its $refs against another base than the position does, as an " +
			"identifier at or above it names another URI, so nothing it writes folds or is kept apart; " + names.kept +
			" (" + strings.Join(entryKept.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
	case keptWholeBecauseConjunctsDisagree:
		return disagreedWhy(entryKept.unreadKeywords, names, entryKept.folded)
	case keptWholeBecauseKeywordCannotShareEntry:
		return "another conjunct of this allOf writes a keyword " + names.this + " keeps otherwise, and one Unmodeled entry " +
			"under that keyword holds one value; " + names.kept + " (" + strings.Join(entryKept.unreadKeywords, ", ") +
			") is kept verbatim under Unmodeled"
	case keptWholeBecauseNodeHoldsKeyword:
		return "the node this allOf lowered to already holds a keyword " + names.this + " writes otherwise; " +
			names.kept + " (" + strings.Join(entryKept.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
	default:
		return ""
	}
}

// wholeCode is the code a report of kept, kept whole, takes: the one
// a validation-only keyword's takes where its reason is that, as each of its
// keywords would draw, else the one of a degraded schemactx.
func wholeCode(kept keptEntry) string {
	if kept.reason == ir.ReasonValidationOnly {
		return diag.ValidationOnlyKeyword
	}
	return diag.DegradedConstruct
}

// keepFailedRefs adds to pendingKeeps, the composed model's, what the $ref
// entries of comp at the indices failed, each reference of which names nothing,
// write beside the reference: each keyword as an inline entry's is kept
// (entryKeeps), or the entry whole where one is. It returns the entries kept
// apart, whose references keepUncomposedRefs keeps. The failure itself is
// reported where the reference is written (fillRefEntry), so nothing here
// reports it again.
func keepFailedRefs(loweringContext schemactx.Context, pendingKeeps *unmodeled.Collector, comp allOfComposition, failed []int,
) ([]keptRefEntry, []ir.Diagnostic) {
	diags := make([]ir.Diagnostic, 0, len(failed))
	var apart []keptRefEntry
	for _, i := range failed {
		entryKept := comp.kept[i]
		if !entryKept.keptWhole() {
			apart = append(apart, keptRefEntry{entry: entryKept.entry})
		}
		diags = append(diags, addKeptEntryPendingKeeps(loweringContext, pendingKeeps, comp, entryKept, unmodeled.WritesBeside, nodeShape(ir.KindModel), false,
			func(otherKeptEntry keptEntry) ir.Diagnostic {
				return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(otherKeptEntry), otherKeptEntry.entry.pointer, "%s", failedRefWholeWhy(otherKeptEntry))
			})...)
	}
	return apart, diags
}

// failedRefWholeWhy words why the $ref entry kept, naming nothing, is
// kept whole.
func failedRefWholeWhy(kept keptEntry) string {
	return "this allOf entry's $ref names nothing, so nothing reads what it writes, and a keyword that reads the " +
		"others beside it, or that another conjunct writes otherwise, cannot be kept apart; the entry (" +
		strings.Join(kept.unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
}
