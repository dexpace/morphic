// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// keeping is what one reader keeps verbatim of a schema on the node it lowered
// to: keys, for reason, each under its own key by keep, which reports them as
// the same keywords written flat are reported, naming the node shape where the
// reader names one, and by keepAtPosition where the node reports them at its
// position, worded as written beside the allOf, nil where keep words them so.
type keeping struct {
	keys           []string
	reason         ir.UnmodeledReason
	shape          string
	keep           func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
	keepAtPosition func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
}

// keepAround records keepingValue for one reader of schema, written at pointer,
// on built. On the schema's own node it keeps immediately. On the node standing
// for st's position the reader claims what it keeps, which the frame owning
// that node settles with what every other writer of it claims
// (docs/compilers/openapi.md#allof-inline-residue).
func keepAround(loweringContext lowering.Ctx, st stand, built *builtPosition, schema *statement.Schema, pointer jsontext.Pointer, keepingValue keeping) []ir.Diagnostic {
	if st.of == nil {
		return keepingValue.keep(&built.node.Common().Unmodeled, keepingValue.keys)
	}
	built.shape = cmp.Or(keepingValue.shape, built.shape)
	if len(keepingValue.keys) == 0 {
		return nil
	}
	claimKeeping(loweringContext, &built.claims, principalSite(loweringContext, st, &built.claims, pointer), schema, keepingValue)
	return nil
}

// principalSite is the writing site of the inline principal written at
// pointer of the allOf st's position writes, an entry the position lowers
// from, recorded on claims with the report of what it keeps apart.
func principalSite(loweringContext lowering.Ctx, st stand, claims *annotation.KeptKeywordClaims, pointer jsontext.Pointer) annotation.WritingSite {
	comp := allOfEntries(loweringContext, st.of, st.at)
	site := entrySiteAt(comp, pointer, annotation.WritesLoweredFrom)
	if i, listed := site.Order.Entry(); listed {
		claims.AddEntry(loweredEntrySite(loweringContext, comp, comp.entries[i], site))
	}
	return site
}

// loweredEntrySite is the entry allOfEntryValue of comp, one the position
// lowers from, written at site, as the node's ledger holds it before the
// position says whether it keeps it whole: the entry as written and the report
// of what it keeps apart.
func loweredEntrySite(loweringContext lowering.Ctx, comp allOfComposition, allOfEntryValue allOfEntry, site annotation.WritingSite) annotation.KeptEntry {
	whole, _ := renderedWhole(allOfEntryValue.schema.Node)
	return annotation.KeptEntry{
		Site: site, Whole: whole, Provenance: loweringContext.Place().At(allOfEntryValue.pointer),
		ReportApart: func(apart []string) []ir.Diagnostic {
			return append([]ir.Diagnostic{otherwiseReport(loweringContext, comp, apart, allOfEntryValue.pointer)},
				discriminatorsKept(loweringContext, apart, allOfEntryValue.pointer)...)
		},
	}
}

// holdBuiltAround takes off built.node what the build of the inline principal
// schema, written at pointer, wrote on it directly, and claims it (claimBuilt)
// with the reports reportsKept finds of it in diags, taken out of diags: those
// writers pair no report with the key they keep.
func holdBuiltAround(loweringContext lowering.Ctx, st stand, built *builtPosition, pointer jsontext.Pointer, diags []ir.Diagnostic) []ir.Diagnostic {
	unmodeled := &built.node.Common().Unmodeled
	if len(*unmodeled) == 0 {
		return diags
	}
	reports, rest := reportsByKey(*unmodeled, diags)
	claimBuilt(loweringContext, st, &built.claims, pointer, *unmodeled, reports)
	*unmodeled = nil
	return rest
}

// claimBuilt claims on claims, the ledger of the node standing where st says,
// each entry of kept, what the build of the schema written at pointer keeps on
// that node, with the reports its keeping paired with its key, and returns the
// reports of none. Each entry's writer claims it: on an inline principal's
// node, the allOf entry written at or above it, else the position (writerOf);
// on the schema's own node, the position. The build reports what it kept
// wherever it is kept, so the report of an entry kept whole names it not again
// (docs/compilers/openapi.md#allof-inline-residue).
func claimBuilt(loweringContext lowering.Ctx, st stand, claims *annotation.KeptKeywordClaims, pointer jsontext.Pointer, kept ir.Unmodeled,
	keptReports annotation.KeptReports,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	var comp allOfComposition
	if st.of != nil {
		comp = allOfEntries(loweringContext, st.of, st.at)
	}
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		site := positionSite(st.pointer(pointer))
		if st.of != nil {
			site = writerOf(comp, entry.Provenance.Pointer, pointer)
		}
		if i, listed := site.Order.Entry(); listed {
			claims.AddEntry(loweredEntrySite(loweringContext, comp, comp.entries[i], site))
		}
		claim := claimOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		claim.Provenance, claim.Source = entry.Provenance, annotation.KeptByBuild{}
		for _, i := range reports[key] {
			claim.Report = append(claim.Report, diags[i])
		}
		claims.Add(claim)
	}
	return rest
}

// builtKeeps is where the build of the schema written at pointer keeps what
// no field of the node standing where st says holds: on the node itself where
// it stands for its own schema, which keeps immediately as keepAround does,
// else claimed on claims, the ledger the frame owning the node settles.
type builtKeeps struct {
	claims  *annotation.KeptKeywordClaims
	pointer jsontext.Pointer
	st      stand
}

// keep runs write, one keeping of the build, on unmodeled, the node's own
// Unmodeled, or on a scratch it claims (claimBuilt), and returns the reports
// it claimed with no entry.
func (k builtKeeps) keep(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, write func(*ir.Unmodeled) annotation.KeptReports) []ir.Diagnostic {
	if k.st.of == nil {
		return write(unmodeled).Diagnostics()
	}
	var kept ir.Unmodeled
	reports := write(&kept)
	return claimBuilt(loweringContext, k.st, k.claims, k.pointer, kept, reports)
}

// writerOf returns the writing site of what is written at at, among the
// entries of comp, principal being the inline principal's pointer: the entry
// written at or above at, else the position.
func writerOf(comp allOfComposition, at, principal jsontext.Pointer) annotation.WritingSite {
	best := -1
	for i, entry := range comp.entries {
		if entry.pointer.Contains(at) && (best < 0 || len(entry.pointer) > len(comp.entries[best].pointer)) {
			best = i
		}
	}
	switch {
	case best < 0:
		return positionSite(comp.pointer)
	case lowersFrom(principal, comp.entries[best]):
		return entrySiteAt(comp, comp.entries[best].pointer, annotation.WritesLoweredFrom)
	default:
		return entrySiteAt(comp, comp.entries[best].pointer, annotation.WritesBeside)
	}
}

// reportsKept reports whether diagnostic reports what is kept at at under
// keyword: it is drawn there, or at the schema writing it naming keyword.
func reportsKept(diagnostic ir.Diagnostic, at jsontext.Pointer, keyword string) bool {
	where := diagnostic.Provenance.Pointer
	return where == at || where == at.Parent() && namesWord(diagnostic.Message, keyword)
}

// namesWord reports whether message names word whole, bounded by no letter,
// digit or keyword character.
func namesWord(message, word string) bool {
	if word == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(message[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		if (start == 0 || !wordByte(message[start-1])) && (end == len(message) || !wordByte(message[end])) {
			return true
		}
		from = start + 1
	}
}

// wordByte reports whether b may be part of a keyword.
func wordByte(b byte) bool {
	return b == '$' || b == '-' || b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// keyWrittenAlike reports whether a and b write key with one value, as the
// ledger compares two writings (annotation.RenderedAlike); one that cannot
// render is alike to nothing.
func keyWrittenAlike(a, b *statement.Schema, key string) bool {
	if !hasKey(a, key) || !hasKey(b, key) {
		return false
	}
	x, errA := annotation.RawFromNode(keyNode(a, key))
	y, errB := annotation.RawFromNode(keyNode(b, key))
	return errA == nil && errB == nil && annotation.RenderedAlike(x, y)
}

// discriminatorsKept keeps whole each discriminator within kept, the keywords
// an allOf entry written at pointer keeps apart under its entry's key
// (KeepDiscriminatorsWithin): one kept verbatim is read wherever it is kept.
func discriminatorsKept(loweringContext lowering.Ctx, kept []string, pointer jsontext.Pointer) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(kept))
	for _, keyword := range kept {
		diags = append(diags, KeepDiscriminatorsWithin(loweringContext, nil, pointer+ids.Ptr(keyword))...)
	}
	return diags
}

// outcome returns what st's position keeps, having lowered to the node it owns.
func (st stand) outcome(loweringContext lowering.Ctx) outcomeKeeps {
	return keepsAtOutcome(loweringContext, st.of, ir.TypeRef{Target: loweringContext.IDs().ForPointer(st.at)}, st.at)
}

// heldWhole reports whether st's position keeps the inline principal written at
// pointer whole, under its entry's key, for a cause read before lowering. A
// type list asks before it builds its variants, before the union node exists.
func (st stand) heldWhole(loweringContext lowering.Ctx, pointer jsontext.Pointer) bool {
	return st.of != nil && st.outcome(loweringContext).holdsWhole(pointer)
}

// holdsWhole reports whether k keeps the entry written at pointer whole.
func (k outcomeKeeps) holdsWhole(pointer jsontext.Pointer) bool {
	return slices.ContainsFunc(k.entries, func(keptEntryValue keptEntry) bool {
		return keptEntryValue.entry.pointer == pointer && keptEntryValue.keptWhole()
	})
}
