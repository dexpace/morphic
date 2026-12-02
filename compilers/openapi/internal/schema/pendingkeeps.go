// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// The claimant: every writer of a node claims what it keeps on the node's
// ledger (annotation.KeptKeywordClaims), and the frame owning the node settles
// it once (docs/compilers/openapi.md#allof-inline-residue). What a claim
// carries that the pending keeps do not decide is decided here: where its
// writer stands, the bound a boolean exclusive flag modifies, and whether the
// promotion policy reads its key, which keeps it at every writer.

// positionSite is the conjunct site of the schema written at pointer, the
// outermost writer of the node standing there.
func positionSite(pointer jsontext.Pointer) annotation.ConjunctSite {
	return annotation.ConjunctSite{Pointer: pointer, Role: annotation.WritesAtPosition, Order: annotation.BesideAllOf}
}

// entrySiteAt is the conjunct site of the entry of comp written at pointer, as
// role says it stands to the position, keyed by its path from comp's schema.
func entrySiteAt(comp allOfComposition, pointer jsontext.Pointer, role annotation.ConjunctRole) annotation.ConjunctSite {
	order := annotation.UnlistedEntry
	if i, found := comp.entryIndex(pointer); found {
		order = annotation.ConjunctIndex(i)
	}
	return annotation.ConjunctSite{Pointer: pointer, EntryKey: comp.entryKey(pointer), Role: role, Order: order}
}

// addPendingKeeping records on pendingKeeps, as site's, a pending keep of each
// of keepingValue's keys that schema writes, by the YAML node it is written as,
// which the node renders when it settles. A key schema does not write is
// skipped, so keepingValue never keeps it. The keys that settle under their own
// key are handed to keepingValue's keep together, or to its keepAtPosition,
// where it has one and the node reports them at its position
// (annotation.KeptKeywordKeeping).
func addPendingKeeping(loweringContext lowering.Ctx, pendingKeeps *annotation.KeptKeywordClaims, site annotation.ConjunctSite, schema *statement.Schema,
	keepingValue keeping,
) {
	if len(keepingValue.keys) == 0 {
		return
	}
	chosenKeeping := &annotation.KeptKeywordKeeping{Keep: keepingValue.keep, KeepAtPosition: keepingValue.keepAtPosition}
	for _, keyword := range keepingValue.keys {
		node := keyNode(schema, keyword)
		if node == nil {
			continue
		}
		pendingKeep := pendingKeepOf(loweringContext, site, annotation.EntryKey("", keyword), keyword, nil, keepingValue.reason, chosenKeeping)
		pendingKeep.Written, pendingKeep.Modifies = node, boundModifiedBy(keyword, node)
		pendingKeeps.Add(pendingKeep)
	}
}

// pendingKeepOf is the pending keep of what site keeps of keyword under key,
// kept by chosenKeeping, a reader's keep (annotation.KeptByReader).
func pendingKeepOf(loweringContext lowering.Ctx, site annotation.ConjunctSite, key, keyword string, value ir.RawValue, reason ir.UnmodeledReason,
	chosenKeeping *annotation.KeptKeywordKeeping,
) annotation.KeptKeywordClaim {
	return annotation.KeptKeywordClaim{
		Key:                     key,
		Keyword:                 keyword,
		Modifies:                boundModified(key, keyword, value),
		Value:                   value,
		Reason:                  reason,
		WrittenBy:               site,
		Source:                  annotation.KeptByReader{},
		KeptBy:                  chosenKeeping,
		KeptAtEveryConjunctSite: loweringContext.Promoter().Reads(key),
	}
}

// addPendingKeepsKeptAs adds a pending keep of each entry of kept, what site
// wrote, as from source, with the reports its keeping paired with its key, and
// returns the reports of none. written, where it is not nil, is the schema site
// writes, whose keyword an entry kept at that keyword's node renders from
// (annotation.KeptKeywordClaim.Written). entryUnread says kept is what an allOf
// entry leaves unread, which that entry kept whole holds, so no key of it is
// kept at every conjunct site, not even an extension the promotion policy reads.
func addPendingKeepsKeptAs(loweringContext lowering.Ctx, pendingKeeps *annotation.KeptKeywordClaims, site annotation.ConjunctSite, kept ir.Unmodeled,
	keptReports annotation.KeptReports, source annotation.KeptKeywordSource, written *statement.Schema, entryUnread bool,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		pendingKeep := pendingKeepOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		if written != nil && entry.Provenance.Pointer == site.Pointer+ids.Ptr(pendingKeep.Keyword) {
			pendingKeep.Written = keyNode(written, pendingKeep.Keyword)
		}
		for _, i := range reports[key] {
			pendingKeep.Report = append(pendingKeep.Report, diags[i])
		}
		pendingKeep.Provenance = entry.Provenance
		pendingKeep.KeptAtEveryConjunctSite = pendingKeep.KeptAtEveryConjunctSite && !entryUnread
		pendingKeep.Source = source
		pendingKeeps.Add(pendingKeep)
	}
	return rest
}

// keyedReports returns, by index, the reports among reports paired with a key
// kept holds, by key, and the rest, in order: those paired with none, or with
// a key kept holds no entry under, which stand where they are drawn.
func keyedReports(kept ir.Unmodeled, reports annotation.KeptReports) (map[string][]int, []ir.Diagnostic) {
	out := make(map[string][]int, len(kept))
	var rest []ir.Diagnostic
	for i, report := range reports {
		if _, held := kept[report.Key]; held {
			out[report.Key] = append(out[report.Key], i)
			continue
		}
		rest = append(rest, report.Diagnostic)
	}
	return out, rest
}

// addWritingPendingKeeps adds as pending keeps what each writer of the node of
// comp, the allOf schema writes, writes of a keyword an entry of kept or
// another writer keeps (pendingKept) and reads into the node, as the one value
// its key holds (annotation.ConsumedIntoNode): the position and each inline
// entry, as principal, the inline principal or nil, says it stands. Each writer
// is read once, but for a writing of a bound the value its writers meet in
// replaces (textBoundIntersection.consumedFrom), which the node holds as no
// value of its own.
func addWritingPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.KeptKeywordClaims, schema *statement.Schema, comp allOfComposition, kept []keptEntry,
	principal *allOfEntry, textIntersection textBoundIntersection, pendingKept ...string,
) {
	keywords := map[string]bool{}
	for _, keyword := range pendingKept {
		keywords[keyword] = true
	}
	for _, keptEntryValue := range kept {
		for _, key := range keptEntryValue.own {
			keywords[key] = true
		}
	}
	if len(keywords) == 0 {
		return
	}
	addWrittenPendingKeeps(loweringContext, pendingKeeps, positionSite(comp.pointer), schema, keywords, textIntersection.consumedFrom(schema))
	principalAt, inline := inlinePrincipal(principal)
	for _, entry := range comp.entries {
		if !stated(entry.schema.Schema) || entry.schema.Ref != nil && !failedRef(loweringContext, entry) {
			continue
		}
		role := annotation.WritesBeside
		if inline && lowersFrom(principalAt, entry) {
			role = annotation.WritesLoweredFrom
		}
		site := entrySiteAt(comp, entry.pointer, role)
		if addWrittenPendingKeeps(loweringContext, pendingKeeps, site, entry.schema.Schema, keywords, textIntersection.consumedFrom(entry.schema.Schema)) {
			pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp, entry, site))
		}
	}
}

// recordFoldedEntry records on pendingKeeps the entry of comp written at site,
// a folded entry claiming what its fold keeps, as written: of several entries
// keeping a value alike, the settlement reports it at the one whose entry as
// written sorts first, so the order of entries written otherwise decides
// nothing (docs/compilers/openapi.md#allof-inline-residue). A folded entry
// keeps nothing another writer writes otherwise, which keeps its entry, so its
// record words no apart report. An entry comp does not hold is recorded by no
// one.
func recordFoldedEntry(loweringContext lowering.Ctx, pendingKeeps *annotation.KeptKeywordClaims, comp allOfComposition, site annotation.ConjunctSite) {
	if i, listed := site.Order.Entry(); listed {
		entry := comp.entries[i]
		whole, _ := renderedWhole(entry.schema.Node)
		pendingKeeps.AddEntry(annotation.KeptEntry{Site: site, Whole: whole, Provenance: loweringContext.Place().At(entry.pointer)})
	}
}

// addWrittenPendingKeeps adds a pending keep of each of keywords schema,
// written at site, writes, as read into the node (addWritingPendingKeeps): a
// value written as the keyword left out says nothing, and claims none, nor does
// one of replaced.
func addWrittenPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.KeptKeywordClaims, site annotation.ConjunctSite, schema *statement.Schema,
	keywords map[string]bool, replaced keySet,
) bool {
	pending := false
	for _, key := range schema.Keys {
		if !keywords[key.Name] || !hasKey(schema, key.Name) || annotation.WritesKeywordLeftOut(schema, key.Name) || replaced&keyBit(key.Name) != 0 {
			continue
		}
		raw, _, err := annotation.RenderDroppingExtensions(key.Node)
		if err != nil || len(raw) == 0 {
			continue
		}
		pendingKeep := pendingKeepOf(loweringContext, site, annotation.EntryKey("", key.Name), key.Name, raw, ir.ReasonDegradedLowering, nil)
		pendingKeep.Source = annotation.ConsumedIntoNode{}
		pendingKeeps.Add(pendingKeep)
		pending = true
	}
	return pending
}

// reportOrder returns the keys of kept in the order their reports, indices
// into a list of n, are drawn, so a node settled reports what it keeps as its
// keepers did, those reported by none last, by key.
func reportOrder(kept ir.Unmodeled, reports map[string][]int, n int) []string {
	keys := slices.Sorted(maps.Keys(kept))
	first := func(key string) int {
		if len(reports[key]) == 0 {
			return n
		}
		return reports[key][0]
	}
	slices.SortStableFunc(keys, func(a, b string) int { return first(a) - first(b) })
	return keys
}

// writtenKeyword is the keyword of the schema the entry under key holds: the
// first of those a validation-only entry combines, else the one it is kept
// for (annotation.EntryKeyword), "" for an allOf entry kept whole.
func writtenKeyword(key string) string {
	if combined := annotation.ValidationOnlyKeywordsOf(key); len(combined) > 1 {
		return combined[0]
	}
	keyword, _ := annotation.EntryKeyword(key)
	return keyword
}

// boundModifiedBy is boundModified for a flag written as node: a scalar
// rendering to a boolean.
func boundModifiedBy(keyword string, node *yaml.Node) string {
	if keyword != "exclusiveMinimum" && keyword != "exclusiveMaximum" || nodeview.Deref(node).Kind != yaml.ScalarNode {
		return ""
	}
	raw, err := annotation.RawFromNode(node)
	if err != nil {
		return ""
	}
	return boundModified(annotation.EntryKey("", keyword), keyword, raw)
}

// boundModified returns the key of the bound a boolean exclusive flag, one
// draft 4 and OpenAPI 3.0 write, modifies, so the two settle as one unit, and
// "" for any other keyword or value.
func boundModified(key, keyword string, value ir.RawValue) string {
	if !bytes.Equal(value, []byte("true")) && !bytes.Equal(value, []byte("false")) {
		return ""
	}
	scope := strings.TrimSuffix(key, keyword)
	switch keyword {
	case "exclusiveMinimum":
		return scope + "minimum"
	case "exclusiveMaximum":
		return scope + "maximum"
	default:
		return ""
	}
}

// settleOn settles pendingKeeps onto unmodeled, a node's or a carrier's
// Unmodeled, what it holds already standing as written by its position, whose
// reports were drawn as it kept them, provenance the position's.
func settleOn(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, pendingKeeps *annotation.KeptKeywordClaims, at jsontext.Pointer) []ir.Diagnostic {
	if pendingKeeps.Empty() {
		return nil
	}
	var settled annotation.KeptKeywordClaims
	position := positionSite(at)
	for _, key := range slices.Sorted(maps.Keys(*unmodeled)) {
		entry := (*unmodeled)[key]
		pendingKeep := pendingKeepOf(loweringContext, position, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		pendingKeep.Provenance = entry.Provenance
		settled.Add(pendingKeep)
	}
	settled.AddAll(*pendingKeeps)
	*pendingKeeps = annotation.KeptKeywordClaims{}
	kept, diags := settled.Settle(loweringContext.Place().At(at))
	*unmodeled = kept
	if len(kept) == 0 {
		*unmodeled = nil
	}
	return diags
}
