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
// carries that the ledger does not decide is decided here: where its writer
// stands, the bound a boolean exclusive flag modifies, and whether the
// promotion policy reads its key, which keeps it at every writer.

// positionSite is the writing site of the schema written at pointer, the
// outermost writer of the node standing there.
func positionSite(pointer jsontext.Pointer) annotation.WritingSite {
	return annotation.WritingSite{Pointer: pointer, Role: annotation.WritesAtPosition, Order: -1}
}

// entrySiteAt is the writing site of the entry of comp written at pointer, as
// role says it stands to the position, keyed by its path from comp's schema.
func entrySiteAt(comp allOfComposition, pointer jsontext.Pointer, role annotation.WritingRole) annotation.WritingSite {
	order, found := comp.entryIndex(pointer)
	if !found {
		order = -1
	}
	return annotation.WritingSite{Pointer: pointer, EntryKey: comp.entryKey(pointer), Role: role, Order: order}
}

// claimKeeping claims each keyword keepingValue keeps of schema, written at
// site, the node it renders from, to be kept by keepingValue's keeper with the
// others it settles plain, where a vendor extension no JSON holds is left out
// and a value no JSON holds otherwise refused, as written flat.
func claimKeeping(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, schema *statement.Schema,
	keepingValue keeping,
) []ir.Diagnostic {
	if len(keepingValue.keys) == 0 {
		return nil
	}
	keeper := &annotation.KeptKeywordKeeping{Keep: keepingValue.keep, KeepAtPosition: keepingValue.keepAtPosition}
	for _, keyword := range keepingValue.keys {
		node := keyNode(schema, keyword)
		if node == nil {
			continue
		}
		claim := claimOf(loweringContext, site, annotation.EntryKey("", keyword), keyword, nil, keepingValue.reason, keeper)
		claim.Written, claim.Modifies = node, boundModifiedBy(keyword, node)
		claims.Add(claim)
	}
	return nil
}

// claimOf is the claim of what site keeps of keyword under key, kept by keeper.
func claimOf(loweringContext lowering.Ctx, site annotation.WritingSite, key, keyword string, value ir.RawValue, reason ir.UnmodeledReason,
	keeper *annotation.KeptKeywordKeeping,
) annotation.KeptKeywordClaim {
	return annotation.KeptKeywordClaim{
		Key:                    key,
		Keyword:                keyword,
		Modifies:               boundModified(key, keyword, value),
		Value:                  value,
		Reason:                 reason,
		WrittenBy:              site,
		KeptBy:                 keeper,
		KeptAtEveryWritingSite: loweringContext.Promoter().Reads(key),
	}
}

// claimEntry claims entry, what site wrote under key, of keyword, with
// reports, the keeper's reports of it, as kept.
func claimEntry(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, key, keyword string,
	entry ir.UnmodeledEntry, reports []ir.Diagnostic,
) {
	claim := claimOf(loweringContext, site, key, keyword, entry.Value, entry.Reason, nil)
	claim.Provenance = entry.Provenance
	claim.Report = reports
	claims.Add(claim)
}

// claimBuilt is claimEntry for what a build kept on its node, reported by
// reports wherever it is kept, an entry kept whole naming it not again
// (docs/compilers/openapi.md#allof-inline-residue).
func claimBuilt(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, key, keyword string,
	entry ir.UnmodeledEntry, reports []ir.Diagnostic,
) {
	claim := claimOf(loweringContext, site, key, keyword, entry.Value, entry.Reason, nil)
	claim.Provenance = entry.Provenance
	claim.Report = reports
	claim.ReportedWhereKept = true
	claims.Add(claim)
}

// claimKept claims each entry of kept, what site wrote, with the reports its
// keeping paired with its key, and returns the reports of none.
func claimKept(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, kept ir.Unmodeled,
	reports annotation.KeptReports,
) []ir.Diagnostic {
	return claimKeptAs(loweringContext, claims, site, kept, reports, keptByWriter, nil)
}

// keptAs is how a writer keeps what it claims: as the position's own, as what
// an entry leaves unread, or by the fold of an entry, which reads it as
// written beside the allOf.
type keptAs uint8

const (
	// keptByWriter is a position's or a carrier's own keeping.
	keptByWriter keptAs = iota
	// keptAsResidue is an entry's keeping of what nothing read: an entry kept
	// whole holds an extension the promotion policy reads alone.
	keptAsResidue
	// keptByFold is an entry's fold's keeping, which an entry kept whole
	// holds and reads no reason from.
	keptByFold
)

// claimKeptAs is claimKept, as saying how site keeps kept, written, where it
// is not nil, the schema site writes, whose keyword an entry kept at that
// keyword's node renders from (annotation.KeptKeywordClaim.Written).
func claimKeptAs(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, kept ir.Unmodeled,
	keptReports annotation.KeptReports, as keptAs, written *statement.Schema,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		claim := claimOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		if written != nil && entry.Provenance.Pointer == site.Pointer+ids.Ptr(claim.Keyword) {
			claim.Written = keyNode(written, claim.Keyword)
		}
		for _, i := range reports[key] {
			claim.Report = append(claim.Report, diags[i])
		}
		claim.Provenance = entry.Provenance
		claim.KeptAtEveryWritingSite = claim.KeptAtEveryWritingSite && as != keptAsResidue
		claim.Folded = as == keptByFold
		claims.Add(claim)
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

// reportsByKey attributes each of diags to the keys of kept it reports
// (reportsKept), by index, the first key claiming one taking it, and returns
// the reports of none, for what a build writes onto its node's Unmodeled
// directly, whose writers pair no report with a key (holdBuiltAround). The
// diagnostics are indexed by where they are drawn, so each key asks only those
// at its entry or its writer.
func reportsByKey(kept ir.Unmodeled, diags []ir.Diagnostic) (map[string][]int, []ir.Diagnostic) {
	at := make(map[jsontext.Pointer][]int, len(diags))
	for i, diagnostic := range diags {
		at[diagnostic.Provenance.Pointer] = append(at[diagnostic.Provenance.Pointer], i)
	}
	taken := make([]bool, len(diags))
	out := make(map[string][]int, len(kept))
	for _, key := range slices.Sorted(maps.Keys(kept)) {
		where, keyword := kept[key].Provenance.Pointer, writtenKeyword(key)
		for _, i := range slices.Concat(at[where], at[where.Parent()]) {
			if !taken[i] && reportsKept(diags[i], where, keyword) {
				taken[i] = true
				out[key] = append(out[key], i)
			}
		}
		slices.Sort(out[key])
	}
	var rest []ir.Diagnostic
	for i, diagnostic := range diags {
		if !taken[i] {
			rest = append(rest, diagnostic)
		}
	}
	return out, rest
}

// claimWritings claims what each writer of the node of comp, the allOf schema
// writes, writes of a keyword an entry of kept or another writer keeps
// (claimed) and reads into the node,
// as the one value its key holds (annotation.KeptKeywordClaim.Read): the
// position and each inline entry, as principal, the inline principal or nil,
// says it stands. Each writer is read once, but for a writing of a bound the
// value its writers meet in replaces (textVoices.consumedFrom), which the node
// holds as no value of its own.
func claimWritings(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, schema *statement.Schema, comp allOfComposition, kept []keptEntry,
	principal *allOfEntry, met textVoices, claimed ...string,
) {
	keywords := map[string]bool{}
	for _, keyword := range claimed {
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
	claimWritten(loweringContext, claims, positionSite(comp.pointer), schema, keywords, met.consumedFrom(schema))
	for _, entry := range comp.entries {
		if !stated(entry.schema.Schema) || entry.schema.Ref != nil && !failedRef(loweringContext, entry) {
			continue
		}
		role := annotation.WritesBeside
		if lowersFrom(principal, entry) {
			role = annotation.WritesLoweredFrom
		}
		site := entrySiteAt(comp, entry.pointer, role)
		if claimWritten(loweringContext, claims, site, entry.schema.Schema, keywords, met.consumedFrom(entry.schema.Schema)) {
			claims.AddEntry(loweredEntrySite(loweringContext, comp, entry, site))
		}
	}
}

// recordFoldedEntry records on claims the entry of comp written at site, a
// folded entry claiming what its fold keeps, as written: of several entries
// keeping a value alike, the settlement reports it at the one whose entry as
// written sorts first, so the order of entries written otherwise decides
// nothing (docs/compilers/openapi.md#allof-inline-residue). A folded entry
// keeps nothing another writer writes otherwise, which keeps its entry, so
// its record words no apart report. An entry comp does not hold is recorded
// by no one.
func recordFoldedEntry(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, comp allOfComposition, site annotation.WritingSite) {
	if site.Order >= 0 {
		entry := comp.entries[site.Order]
		whole, _ := renderedWhole(entry.schema.Node)
		claims.AddEntry(annotation.KeptEntry{Site: site, Whole: whole, Provenance: loweringContext.Place().At(entry.pointer)})
	}
}

// claimWritten claims each of keywords schema, written at site, writes, as
// read into the node (claimWritings): a value written as the keyword left out
// says nothing, and claims none, nor does one of replaced.
func claimWritten(loweringContext lowering.Ctx, claims *annotation.KeptKeywordClaims, site annotation.WritingSite, schema *statement.Schema,
	keywords map[string]bool, replaced keySet,
) bool {
	claimed := false
	for _, key := range schema.Keys {
		if !keywords[key.Name] || !hasKey(schema, key.Name) || annotation.WritesKeywordLeftOut(schema, key.Name) || replaced&keyBit(key.Name) != 0 {
			continue
		}
		raw, _, err := annotation.RenderDroppingExtensions(key.Node)
		if err != nil || len(raw) == 0 {
			continue
		}
		claim := claimOf(loweringContext, site, annotation.EntryKey("", key.Name), key.Name, raw, ir.ReasonDegradedLowering, nil)
		claim.Read = true
		claims.Add(claim)
		claimed = true
	}
	return claimed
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

// settleOn settles claims onto unmodeled, a node's or a carrier's Unmodeled,
// what it holds already standing as written by its position, whose reports
// were drawn as it kept them, provenance the position's.
func settleOn(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, claims *annotation.KeptKeywordClaims, at jsontext.Pointer) []ir.Diagnostic {
	if claims.Empty() {
		return nil
	}
	if claims.OnlyAt(at) {
		// The position alone writes the node, so what it holds stands beside
		// what it claims.
		kept, diags := claims.Settle(loweringContext.Place().At(at))
		*claims = annotation.KeptKeywordClaims{}
		*unmodeled = annotation.MergeUnmodeled(*unmodeled, kept)
		return diags
	}
	var settled annotation.KeptKeywordClaims
	position := positionSite(at)
	for _, key := range slices.Sorted(maps.Keys(*unmodeled)) {
		claimEntry(loweringContext, &settled, position, key, writtenKeyword(key), (*unmodeled)[key], nil)
	}
	settled.Join(*claims)
	*claims = annotation.KeptKeywordClaims{}
	kept, diags := settled.Settle(loweringContext.Place().At(at))
	*unmodeled = kept
	if len(kept) == 0 {
		*unmodeled = nil
	}
	return diags
}
