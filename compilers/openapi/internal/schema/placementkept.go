// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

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
// on built. On the schema's own node it keeps immediately. On the node set up
// for placement's position the reader adds what it keeps as pending keeps,
// which the frame owning that node settles with what every other conjunct of it
// adds (docs/compilers/openapi.md#allof-inline-residue).
func keepAround(loweringContext lowering.Ctx, placement nodePlacement, built *builtPosition, schema *statement.Schema, pointer jsontext.Pointer, keepingValue keeping) []ir.Diagnostic {
	if placement.position == nil {
		return keepingValue.keep(&built.node.Common().Unmodeled, keepingValue.keys)
	}
	built.shape = cmp.Or(keepingValue.shape, built.shape)
	if len(keepingValue.keys) == 0 {
		return nil
	}
	addPendingKeeping(loweringContext, &built.pendingKeeps, principalSite(loweringContext, placement, &built.pendingKeeps, pointer), schema, keepingValue)
	return nil
}

// principalSite is the conjunct site of the inline principal written at pointer
// of the allOf placement's position writes, an entry the position lowers from,
// recorded on pendingKeeps with the report of what it keeps apart.
func principalSite(loweringContext lowering.Ctx, placement nodePlacement, pendingKeeps *annotation.PendingKeeps, pointer jsontext.Pointer) annotation.ConjunctSite {
	comp := allOfEntries(loweringContext, placement.position, placement.positionPointer)
	site := entrySiteAt(comp, pointer, annotation.WritesLoweredFrom)
	if i, listed := site.Order.Entry(); listed {
		pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp, comp.entries[i], site))
	}
	return site
}

// loweredEntrySite is the entry allOfEntryValue of comp, one the position
// lowers from, written at site, as the node's pending keeps hold it before the
// position says whether it keeps it whole: the entry as written and the report
// of what it keeps apart.
func loweredEntrySite(loweringContext lowering.Ctx, comp allOfComposition, allOfEntryValue allOfEntry, site annotation.ConjunctSite) annotation.KeptAllOfEntry {
	whole, _ := renderedWhole(allOfEntryValue.schema.Node)
	return annotation.KeptAllOfEntry{
		Site: site, Whole: whole, Provenance: loweringContext.Place().At(allOfEntryValue.pointer),
		ReportApart: func(apart []string) []ir.Diagnostic {
			return append([]ir.Diagnostic{otherwiseReport(loweringContext, comp, apart, allOfEntryValue.pointer)},
				discriminatorsKept(loweringContext, apart, allOfEntryValue.pointer)...)
		},
	}
}

// addBuiltPendingKeeps adds to pendingKeeps, the pending keeps of the node
// placed where placement says, each entry of kept, what the build of the schema
// written at pointer keeps on that node, with the reports its keeping paired
// with its key, and returns the reports of none. Each entry's conjunct adds it:
// on an inline principal's node, the allOf entry written at or above it, else
// the position (conjunctSiteAt); on the schema's own node, the position. The
// build reports what it kept wherever it is kept, so the report of an entry
// kept whole names it not again
// (docs/compilers/openapi.md#allof-inline-residue).
func addBuiltPendingKeeps(loweringContext lowering.Ctx, placement nodePlacement, pendingKeeps *annotation.PendingKeeps, pointer jsontext.Pointer, kept ir.Unmodeled,
	keptReports annotation.KeptReports,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	var comp allOfComposition
	if placement.position != nil {
		comp = allOfEntries(loweringContext, placement.position, placement.positionPointer)
	}
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		site := positionSite(placement.pointer(pointer))
		if placement.position != nil {
			site = conjunctSiteAt(comp, entry.Provenance.Pointer, pointer)
		}
		if i, listed := site.Order.Entry(); listed {
			pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp, comp.entries[i], site))
		}
		pendingKeep := pendingKeepOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, nil)
		pendingKeep.Provenance, pendingKeep.Source = entry.Provenance, annotation.KeptByBuild{}
		for _, i := range reports[key] {
			pendingKeep.Report = append(pendingKeep.Report, diags[i])
		}
		pendingKeeps.Add(pendingKeep)
	}
	return rest
}

// builtKeeps is where the build of the schema written at pointer keeps what no
// field of the node placed where placement says holds: on the node itself where
// it names its own schema, which keeps immediately as keepAround does,
// else added to pendingKeeps, the pending keeps the frame owning the node
// settles.
type builtKeeps struct {
	pendingKeeps *annotation.PendingKeeps
	pointer      jsontext.Pointer
	placement    nodePlacement
}

// keep runs write, one keeping of the build, on unmodeled, the node's own
// Unmodeled, or on a scratch it adds to (addBuiltPendingKeeps), and returns the
// reports it added with no entry.
func (k builtKeeps) keep(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, write func(*ir.Unmodeled) annotation.KeptReports) []ir.Diagnostic {
	if k.placement.position == nil {
		return write(unmodeled).Diagnostics()
	}
	var kept ir.Unmodeled
	reports := write(&kept)
	return addBuiltPendingKeeps(loweringContext, k.placement, k.pendingKeeps, k.pointer, kept, reports)
}

// conjunctSiteAt returns the conjunct site of what is written at at, among the
// entries of comp, principal being the inline principal's pointer: the entry
// written at or above at, else the position.
func conjunctSiteAt(comp allOfComposition, at, principal jsontext.Pointer) annotation.ConjunctSite {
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

// keyWrittenAlike reports whether a and b write key with one value, as the a
// pending keep compares two writings (annotation.RenderedAlike); one that
// cannot render is alike to nothing.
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

// outcome returns what placement's position keeps, having lowered to the node
// it owns.
func (placement nodePlacement) outcome(loweringContext lowering.Ctx) outcomeKeeps {
	return keepsAtOutcome(loweringContext, placement.position, ir.TypeRef{Target: loweringContext.IDs().ForPointer(placement.positionPointer)}, placement.positionPointer)
}

// keptWhole reports whether placement's position keeps the inline principal
// written at pointer whole, under its entry's key, for a cause read before
// lowering. A type list asks before it builds its variants, before the union
// node exists.
func (placement nodePlacement) keptWhole(loweringContext lowering.Ctx, pointer jsontext.Pointer) bool {
	return placement.position != nil && placement.outcome(loweringContext).holdsWhole(pointer)
}

// holdsWhole reports whether k keeps the entry written at pointer whole.
func (k outcomeKeeps) holdsWhole(pointer jsontext.Pointer) bool {
	return slices.ContainsFunc(k.entries, func(keptEntryValue keptEntry) bool {
		return keptEntryValue.entry.pointer == pointer && keptEntryValue.keptWhole()
	})
}
