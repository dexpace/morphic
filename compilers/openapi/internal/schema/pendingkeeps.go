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
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// Every conjunct writing a node adds what it keeps to the node's pending keeps
// (annotation.PendingKeeps), and the frame owning the node settles them once
// (docs/compilers/openapi.md#allof-inline-residue). What a pending keep
// carries that the settlement does not decide is decided here: where its
// conjunct lies, the bound a boolean exclusive flag modifies, and whether the
// promotion policy reads its key, which keeps it at every conjunct.

// positionSite is the conjunct site of the schema written at pointer, the
// outermost conjunct of the node lowered there.
func positionSite(pointer jsontext.Pointer) annotation.ConjunctSite {
	return annotation.ConjunctSite{Pointer: pointer, Role: annotation.WritesAtPosition, Order: annotation.BesideAllOf}
}

// entrySiteAt is the conjunct site of the entry of comp written at pointer, as
// role says it relates to the position, keyed by its path from comp's schema.
func entrySiteAt(comp allOfComposition, pointer jsontext.Pointer, role annotation.ConjunctRole) annotation.ConjunctSite {
	order := annotation.UnlistedEntry
	if i, found := comp.entryIndex(pointer); found {
		order = annotation.ConjunctIndex(i)
	}
	return annotation.ConjunctSite{Pointer: pointer, EntryKey: comp.entryKey(pointer), Role: role, Order: order}
}

// addPendingKeeping records on pendingKeeps, as site's, a pending keep of each
// of keepingValue's keys schema writes, by the YAML node the node renders when
// it settles; a key schema does not write is never kept.
func addPendingKeeping(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, site annotation.ConjunctSite, schema *statement.Schema,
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
) annotation.PendingKeep {
	return annotation.PendingKeep{
		Key:                     key,
		Keyword:                 keyword,
		Modifies:                boundModified(key, keyword, value),
		Value:                   value,
		Reason:                  reason,
		WrittenBy:               site,
		Source:                  annotation.KeptByReader,
		KeptBy:                  chosenKeeping,
		KeptAtEveryConjunctSite: loweringContext.Promoter().Reads(key),
	}
}

// addPendingKeepsKeptAs adds a pending keep of each entry of kept, what site
// wrote, with the reports paired with its key, and returns the unpaired ones.
// written, where not nil, is the schema an entry kept at its keyword's node
// renders from. entryUnread marks what an allOf entry leaves unread, which the
// entry kept whole holds, so none of it is kept at every conjunct site.
func addPendingKeepsKeptAs(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, site annotation.ConjunctSite, kept ir.Unmodeled,
	keptReports annotation.KeptReports, source annotation.KeptKeywordSource, written *statement.Schema, entryUnread bool,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		pendingKeep := pendingKeepOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		if written != nil && entry.Provenance.Pointer == jsonpointer.Append(site.Pointer, pendingKeep.Keyword) {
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

// keyedReports returns, by key, the indices of the reports paired with a key
// kept holds, and the rest in order, which remain where they are drawn.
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

// addWritingPendingKeeps adds as pending keeps what each conjunct of comp's
// node writes of a keyword an entry of kept or another conjunct keeps
// (pendingKept) and the node reads in (annotation.ConsumedIntoNode), in the
// role principal gives it. A bound the conjuncts' intersection replaces
// (textBoundIntersection.consumedFrom) is no value of the node's, so adds none.
func addWritingPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema, comp allOfComposition, kept []keptEntry,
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

// recordFlattenedEntry records on pendingKeeps the flattened entry of comp
// written at site, as written, so of entries keeping a value alike the
// settlement reports it at the one sorting first and their order decides
// nothing (docs/compilers/openapi.md#allof-inline-residue). Its record carries
// no report: a flattened entry keeps nothing another conjunct writes otherwise.
// An entry comp does not hold is not recorded.
func recordFlattenedEntry(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, comp allOfComposition, site annotation.ConjunctSite) {
	if i, listed := site.Order.Entry(); listed {
		entry := comp.entries[i]
		whole, _ := renderedWhole(entry.schema.Node)
		pendingKeeps.AddEntry(annotation.KeptAllOfEntry{Site: site, Whole: whole, Provenance: loweringContext.Place().At(entry.pointer)})
	}
}

// addWrittenPendingKeeps adds a pending keep of each of keywords schema,
// written at site, writes, as read into the node, and reports whether it added
// one. A value spelling the keyword left out, or one of replaced, adds none.
func addWrittenPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, site annotation.ConjunctSite, schema *statement.Schema,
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
		pendingKeep.Source = annotation.ConsumedIntoNode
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

// settleOn settles pendingKeeps onto unmodeled, a node's or a carrier's,
// reading what unmodeled already holds as written at the position at, its
// reports already drawn.
func settleOn(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, pendingKeeps *annotation.PendingKeeps, at jsontext.Pointer) []ir.Diagnostic {
	if pendingKeeps.Empty() {
		return nil
	}
	var settled annotation.PendingKeeps
	position := positionSite(at)
	for _, key := range slices.Sorted(maps.Keys(*unmodeled)) {
		entry := (*unmodeled)[key]
		pendingKeep := pendingKeepOf(loweringContext, position, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		pendingKeep.Provenance = entry.Provenance
		settled.Add(pendingKeep)
	}
	settled.AddAll(*pendingKeeps)
	*pendingKeeps = annotation.PendingKeeps{}
	kept, diags := settled.Settle(loweringContext.Place().At(at))
	*unmodeled = kept
	if len(kept) == 0 {
		*unmodeled = nil
	}
	return diags
}
