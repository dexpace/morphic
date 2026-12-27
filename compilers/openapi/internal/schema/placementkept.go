// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// keeping is what one reader keeps verbatim of a schema on the node it lowered
// to: keys, for reason, each under its own key by keep, which reports them as
// the same keywords written flat are reported, naming the node shape where the
// reader names one, and by keepAtPosition where the node reports them at its
// position, worded as written beside the allOf, nil where keep words them so.
type keeping struct {
	keep           func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
	keepAtPosition func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
	reason         ir.UnmodeledReason
	shape          string
	keys           []string
}

// keepAround records keepSpec for one reader of schema, written at pointer,
// on built. On the schema's own node it keeps immediately. On the node set up
// for position at positionPointer the reader adds what it keeps as pending
// keeps, which the frame owning that node settles with what every other
// conjunct of it adds (docs/compilers/openapi.md#allof-inline-residue).
func keepAround(loweringContext schemactx.Context, position *schemaast.Schema, positionPointer jsontext.Pointer, built *builtPosition, schema *schemaast.Schema, pointer jsontext.Pointer, keepSpec keeping) []ir.Diagnostic {
	if position == nil {
		return keepSpec.keep(&built.node.Common().Unmodeled, keepSpec.keys)
	}
	built.shape = cmp.Or(keepSpec.shape, built.shape)
	if len(keepSpec.keys) == 0 {
		return nil
	}
	addPendingKeeping(loweringContext, &built.pendingKeeps, principalSite(loweringContext, position, positionPointer, &built.pendingKeeps, pointer), schema, keepSpec)
	return nil
}

// principalSite is the conjunct site of the inline principal written at pointer
// of the allOf position writes at positionPointer, an entry the position lowers
// from, recorded on pendingKeeps with the report of what it keeps apart.
func principalSite(loweringContext schemactx.Context, position *schemaast.Schema, positionPointer jsontext.Pointer, pendingKeeps *unmodeled.Collector, pointer jsontext.Pointer) unmodeled.ConjunctSite {
	comp := allOfEntries(loweringContext, position, positionPointer)
	site := entrySiteAt(comp, pointer, unmodeled.WritesLoweredFrom)
	if i, listed := site.Order.Entry(); listed {
		pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp.pointer, comp.subject(), comp.entries[i], site))
	}
	return site
}

// loweredEntrySite is entry, an entry of the allOf at compPointer
// with subject that the position lowers from, written at site, as the node's
// pending keeps hold it before the position says whether it keeps it whole.
func loweredEntrySite(loweringContext schemactx.Context, compPointer jsontext.Pointer, subject string, entry allOfEntry, site unmodeled.ConjunctSite) unmodeled.KeptAllOfEntry {
	whole, _ := renderedWhole(entry.schema.Node)
	apartReport := runTrackersOf(loweringContext).settlementHandlers.addApartReport(func(apart []string) []ir.Diagnostic {
		return append([]ir.Diagnostic{otherwiseReport(loweringContext, compPointer, subject, apart, entry.pointer)},
			discriminatorsKept(loweringContext, apart, entry.pointer)...)
	})
	return unmodeled.KeptAllOfEntry{
		Site:        site,
		Whole:       whole,
		Provenance:  loweringContext.Place().At(entry.pointer),
		ApartReport: apartReport,
	}
}

// addBuiltPendingKeeps adds to pendingKeeps, those of the node placed at
// position/positionPointer, each entry of kept, what the build of the schema
// written at pointer keeps there, with the reports paired with its key, and
// returns the reports paired with none. The build reports what it kept wherever
// it is kept, so the report of an entry kept whole names it not again
// (docs/compilers/openapi.md#allof-inline-residue).
func addBuiltPendingKeeps(loweringContext schemactx.Context, position *schemaast.Schema, positionPointer jsontext.Pointer, pendingKeeps *unmodeled.Collector, pointer jsontext.Pointer, kept ir.Unmodeled,
	keptReports unmodeled.KeptReports,
) []ir.Diagnostic {
	reports, rest := keyedReports(kept, keptReports)
	diags := keptReports.Diagnostics()
	var comp allOfComposition
	if position != nil {
		comp = allOfEntries(loweringContext, position, positionPointer)
	}
	for _, key := range reportOrder(kept, reports, len(diags)) {
		entry := kept[key]
		site := positionSite(placedPointer(positionPointer, pointer))
		if position != nil {
			site = conjunctSiteAt(comp.pointer, comp.entries, entry.Provenance.Pointer, pointer)
		}
		if i, listed := site.Order.Entry(); listed {
			pendingKeeps.AddEntry(loweredEntrySite(loweringContext, comp.pointer, comp.subject(), comp.entries[i], site))
		}
		pendingKeep := pendingKeepOf(loweringContext, site, key, writtenKeyword(key), entry.Value, entry.Reason, 0)
		pendingKeep.Provenance, pendingKeep.Source = entry.Provenance, unmodeled.KeptByBuild
		for _, i := range reports[key] {
			pendingKeep.Report = append(pendingKeep.Report, diags[i])
		}
		pendingKeeps.Add(pendingKeep)
	}
	return rest
}

// builtKeeps is where the build of the schema written at pointer keeps what no
// field of the node holds: on the schema's own node immediately, else in
// pendingKeeps for position at positionPointer, which the frame owning the node
// settles.
type builtKeeps struct {
	pendingKeeps    *unmodeled.Collector
	pointer         jsontext.Pointer
	position        *schemaast.Schema
	positionPointer jsontext.Pointer
}

// keep runs write, one keeping of the build, on unmodeled, the node's own
// Unmodeled, or on a scratch it adds to (addBuiltPendingKeeps), and returns the
// reports it added with no entry.
func (k builtKeeps) keep(loweringContext schemactx.Context, keptMap *ir.Unmodeled, write func(*ir.Unmodeled) unmodeled.KeptReports) []ir.Diagnostic {
	if k.position == nil {
		return write(keptMap).Diagnostics()
	}
	var kept ir.Unmodeled
	reports := write(&kept)
	return addBuiltPendingKeeps(loweringContext, k.position, k.positionPointer, k.pendingKeeps, k.pointer, kept, reports)
}

// conjunctSiteAt returns the conjunct site of what is written at at, among
// entries at compPointer, principal being the inline principal's pointer: the
// entry written at or above at, else the position.
func conjunctSiteAt(compPointer jsontext.Pointer, entries []allOfEntry, at, principal jsontext.Pointer) unmodeled.ConjunctSite {
	best := -1
	for i, entry := range entries {
		if entry.pointer.Contains(at) && (best < 0 || len(entry.pointer) > len(entries[best].pointer)) {
			best = i
		}
	}
	switch {
	case best < 0:
		return positionSite(compPointer)
	case lowersFrom(principal, entries[best]):
		return unmodeled.ConjunctSite{Pointer: entries[best].pointer, EntryKey: allOfEntryKey(compPointer, entries[best].pointer), Role: unmodeled.WritesLoweredFrom, Order: unmodeled.EntryConjunct(best)}
	default:
		return unmodeled.ConjunctSite{Pointer: entries[best].pointer, EntryKey: allOfEntryKey(compPointer, entries[best].pointer), Role: unmodeled.WritesBeside, Order: unmodeled.EntryConjunct(best)}
	}
}

// keyWrittenAlike reports whether a and b write key with one value, as a
// pending keep compares two writings (unmodeled.CanonicalJSONEqual); one that
// cannot render is alike to nothing.
func keyWrittenAlike(a, b *schemaast.Schema, key string) bool {
	if !hasKey(a, key) || !hasKey(b, key) {
		return false
	}
	x, errA := unmodeled.RawFromNode(keyNode(a, key))
	y, errB := unmodeled.RawFromNode(keyNode(b, key))
	return errA == nil && errB == nil && unmodeled.CanonicalJSONEqual(x, y)
}

// discriminatorsKept keeps whole each discriminator within kept, the keywords
// an allOf entry written at pointer keeps apart under its entry's key
// (KeepDiscriminatorsWithin): one kept verbatim is read wherever it is kept.
func discriminatorsKept(loweringContext schemactx.Context, kept []string, pointer jsontext.Pointer) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(kept))
	for _, keyword := range kept {
		diags = append(diags, KeepDiscriminatorsWithin(loweringContext, nil, jsonpointer.Append(pointer, keyword))...)
	}
	return diags
}

// outcome returns what placement's position keeps, having lowered to the node
// it owns.
func (placement nodePlacement) outcome(loweringContext schemactx.Context) outcomeKeeps {
	return keepsAtOutcome(loweringContext, placement.position, ir.TypeRef{Target: loweringContext.IDs().ForPointer(placement.positionPointer)}, placement.positionPointer)
}

// keptWhole reports whether placement's position keeps the inline principal
// written at pointer whole, under its entry's key, for a cause read before
// schemactx. A type list asks before it builds its variants, before the union
// node exists.
func (placement nodePlacement) keptWhole(loweringContext schemactx.Context, pointer jsontext.Pointer) bool {
	return placement.position != nil && placement.outcome(loweringContext).holdsWhole(pointer)
}

// holdsWhole reports whether k keeps the entry written at pointer whole.
func (k outcomeKeeps) holdsWhole(pointer jsontext.Pointer) bool {
	return slices.ContainsFunc(k.entries, func(kept keptEntry) bool {
		return kept.entry.pointer == pointer && kept.keptWhole()
	})
}
