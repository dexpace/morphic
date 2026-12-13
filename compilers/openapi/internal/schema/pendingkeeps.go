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
		order = annotation.EntryConjunct(i)
	}
	return annotation.ConjunctSite{Pointer: pointer, EntryKey: comp.entryKey(pointer), Role: role, Order: order}
}

// addPendingKeeping records on pendingKeeps, as site's, a pending keep of each
// of keepSpec's keys schema writes, by the YAML node the node renders when
// it settles; a key schema does not write is never kept.
func addPendingKeeping(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, site annotation.ConjunctSite, schema *statement.Schema,
	keepSpec keeping,
) {
	if len(keepSpec.keys) == 0 {
		return
	}
	keepingID := runTrackersOf(loweringContext).settlementHandlers.addKeeping(keepSpec)
	for _, keyword := range keepSpec.keys {
		node := keyNode(schema, keyword)
		if node == nil {
			continue
		}
		pendingKeep := pendingKeepOf(loweringContext, site, annotation.EntryKey("", keyword), keyword, nil, keepSpec.reason, keepingID)
		pendingKeep.Written, pendingKeep.Modifies = node, boundModifiedBy(keyword, node)
		pendingKeeps.Add(pendingKeep)
	}
}

// pendingKeepOf is the pending keep of what site keeps of keyword under key,
// kept by keepingID, a reader's keep (annotation.KeptByReader).
func pendingKeepOf(loweringContext lowering.Ctx, site annotation.ConjunctSite, key, keyword string, value ir.RawValue, reason ir.UnmodeledReason,
	keepingID annotation.KeepingID,
) annotation.PendingKeep {
	return annotation.PendingKeep{
		Key:                     key,
		Keyword:                 keyword,
		Modifies:                boundModified(key, keyword, value),
		Value:                   value,
		Reason:                  reason,
		WrittenBy:               site,
		Source:                  annotation.KeptByReader,
		Keeping:                 keepingID,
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
		pendingKeep := pendingKeepOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, 0)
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
	for _, entryKept := range kept {
		for _, key := range entryKept.own {
			keywords[key] = true
		}
	}
	if len(keywords) == 0 {
		return
	}
	addWrittenPendingKeeps(loweringContext, pendingKeeps, positionSite(comp.pointer), schema, keywords, textIntersection.consumedFrom(schema))
	principalAt, inline := inlinePrincipal(principal)
	for _, entry := range comp.entries {
		if !stated(entry.schema.Schema) || entry.schema.Ref != nil && !failedRef(loweringContext, entry.schema) {
			continue
		}
		role := annotation.WritesBeside
		if inline && lowersFrom(principalAt, entry) {
			role = annotation.WritesLoweredFrom
		}
		site := entrySiteAt(comp, entry.pointer, role)
		if addWrittenPendingKeeps(loweringContext, pendingKeeps, site, entry.schema.Schema, keywords, textIntersection.consumedFrom(entry.schema.Schema)) {
			pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp.pointer, comp.subject(), entry, site))
		}
	}
}

// recordFlattenedEntry records on pendingKeeps the flattened entry of comp
// written at site, as written, so of entries keeping a value alike the
// settlement reports it at the one sorting first and their order decides
// nothing (docs/compilers/openapi.md#allof-inline-residue). Its record carries
// no report: a flattened entry keeps nothing another conjunct writes otherwise.
// An entry comp does not hold is not recorded.
func recordFlattenedEntry(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, entries []allOfEntry, site annotation.ConjunctSite) {
	if i, listed := site.Order.Entry(); listed {
		entry := entries[i]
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
		raw, _, err := annotation.RenderKeywordDroppingExtensions(key.Name, key.Node)
		if err != nil || len(raw) == 0 {
			continue
		}
		pendingKeep := pendingKeepOf(loweringContext, site, annotation.EntryKey("", key.Name), key.Name, raw, ir.ReasonDegradedLowering, 0)
		pendingKeep.Source = annotation.ConsumedIntoNode
		pendingKeeps.Add(pendingKeep)
		pending = true
	}
	return pending
}

// reportOrder returns the keys of kept in the order their reports, indices
// into a list of reportCount, are drawn, so a node settled reports what it
// keeps as its keeping steps did, those reported by none last, by key.
func reportOrder(kept ir.Unmodeled, reports map[string][]int, reportCount int) []string {
	keys := slices.Sorted(maps.Keys(kept))
	first := func(key string) int {
		if len(reports[key]) == 0 {
			return reportCount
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

// pendingSettlementHandlers holds run-scoped callback tables indexed by pure
// opaque IDs carried in annotation.PendingKeeps and annotation.SettlementPlan.
type pendingSettlementHandlers struct {
	keepings     []keeping
	wholeReports []func(held []string, reason ir.UnmodeledReason, collidedWithNode bool) []ir.Diagnostic
	apartReports []func(apart []string) []ir.Diagnostic
	muteFilters  []func(ir.Diagnostic) bool
}

func (handlers *pendingSettlementHandlers) addKeeping(keepSpec keeping) annotation.KeepingID {
	handlers.keepings = append(handlers.keepings, keepSpec)
	return annotation.KeepingID(len(handlers.keepings))
}

func (handlers *pendingSettlementHandlers) addWholeReport(report func(held []string, reason ir.UnmodeledReason, collidedWithNode bool) []ir.Diagnostic) annotation.EntryID {
	handlers.wholeReports = append(handlers.wholeReports, report)
	return annotation.EntryID(len(handlers.wholeReports))
}

func (handlers *pendingSettlementHandlers) addApartReport(report func(apart []string) []ir.Diagnostic) annotation.EntryID {
	handlers.apartReports = append(handlers.apartReports, report)
	return annotation.EntryID(len(handlers.apartReports))
}

func (handlers *pendingSettlementHandlers) addMute(filter func(ir.Diagnostic) bool) annotation.MuteGroup {
	handlers.muteFilters = append(handlers.muteFilters, filter)
	return annotation.MuteGroup(len(handlers.muteFilters))
}

// SettleOn settles pendingKeeps onto unmodeled, a node's or a carrier's,
// reading what unmodeled already holds as written at the position at, its
// reports already drawn.
func SettleOn(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, pendingKeeps *annotation.PendingKeeps, at jsontext.Pointer) []ir.Diagnostic {
	if pendingKeeps.Empty() {
		return nil
	}
	var settled annotation.PendingKeeps
	position := positionSite(at)
	for _, key := range slices.Sorted(maps.Keys(*unmodeled)) {
		entry := (*unmodeled)[key]
		pendingKeep := pendingKeepOf(loweringContext, position, key, writtenKeyword(key), entry.Value, entry.Reason, 0)
		pendingKeep.Provenance = entry.Provenance
		settled.Add(pendingKeep)
	}
	settled.AddAll(*pendingKeeps)
	*pendingKeeps = annotation.PendingKeeps{}
	plan := settled.Settle(loweringContext.Place().At(at))
	kept := plan.Unmodeled
	if kept == nil {
		kept = ir.Unmodeled{}
	}
	handlers := &runTrackersOf(loweringContext).settlementHandlers
	var diags []ir.Diagnostic
	for _, step := range plan.Steps {
		diags = append(diags, runSettlementStep(handlers, &kept, plan.Position, step)...)
	}
	for _, key := range plan.RelocatedKeys {
		if entry, ok := kept[key]; ok {
			entry.Provenance = plan.Position
			kept[key] = entry
		}
	}
	*unmodeled = kept
	if len(kept) == 0 {
		*unmodeled = nil
	}
	return diags
}

// runSettlementStep executes one ordered step of an annotation.SettlementPlan
// against kept and returns its filtered diagnostics, applying Mute before
// relocating provenance when AtPosition is set.
func runSettlementStep(handlers *pendingSettlementHandlers, kept *ir.Unmodeled, position ir.Provenance, step annotation.SettlementStep) []ir.Diagnostic {
	var stepDiags []ir.Diagnostic
	switch step.Kind {
	case annotation.SettlementDiagnostics:
		stepDiags = step.Diagnostics
	case annotation.SettlementKeeping:
		chosen := handlers.keepings[step.Keeping-1]
		keep := chosen.keep
		if step.AtPosition && chosen.keepAtPosition != nil {
			keep = chosen.keepAtPosition
		}
		stepDiags = keep(kept, step.Keywords)
	case annotation.SettlementReportWhole:
		stepDiags = handlers.wholeReports[step.Entry-1](step.Keywords, step.Reason, step.CollidedWithNode)
	case annotation.SettlementReportApart:
		stepDiags = handlers.apartReports[step.Entry-1](step.Keywords)
	}
	if step.Mute != 0 {
		stepDiags = slices.DeleteFunc(slices.Clone(stepDiags), handlers.muteFilters[step.Mute-1])
	}
	if step.AtPosition {
		stepDiags = annotation.ReportedAt(stepDiags, position)
	}
	return stepDiags
}
