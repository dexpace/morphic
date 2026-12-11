// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
)

// settledAdopter records the least-ID cycle member that adopted a settled wire
// name and its index in that member's Properties slice, read post-loop by
// cycleTables once no further slice appends can reallocate Properties.
type settledAdopter struct {
	member *ModelPropertyDeclarations
	pos    int
}

// SettleCompositionCycle settles the members of a cyclic composition component
// as one unit: one fold per wire name over every member's declarations, own and
// carried, selectively adopted onto each member that declares, requires,
// discriminates on, or directly composes an outside part bringing that wire
// name, with each past-bound declaration kept only on its owning model. It
// stops cleanly if ctx is cancelled, returning the tables synced so far.
//
// merger is built for the member of least type ID, and a fold mints at that
// member's carried form, <member>/allOf/properties/<name> (composedMember): one
// model belongs to one component.
func SettleCompositionCycle(ctx context.Context, cycleModels []*ModelPropertyDeclarations, merger Merger,
	tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool,
) ([]ir.Diagnostic, map[ir.TypeID]RedeclaredWireNameTable) {
	cycleModels = slices.SortedFunc(slices.Values(cycleModels), func(first, second *ModelPropertyDeclarations) int {
		return cmp.Compare(first.model.ID, second.model.ID)
	})
	inCycle := make(map[ir.TypeID]bool, len(cycleModels))
	for _, member := range cycleModels {
		inCycle[member.model.ID] = true
	}
	entryDeclarations, inherited, broughtBy, diags := cycleEntryDeclarations(cycleModels, merger, tables, inCycle)
	own := cycleOwnDeclarations(cycleModels)
	settledBy := map[string]settledAdopter{}
	for _, wire := range slices.Sorted(maps.Keys(own)) {
		if ctx.Err() != nil {
			return diags, cycleTables(cycleModels, own, inherited, settledBy, shared)
		}
		decls := slices.Concat(own[wire], entryDeclarations[wire])
		delete(entryDeclarations, wire)
		wireDiags, adopter, adopted := settleAcross(cycleModels, merger, decls, broughtBy[wire])
		diags = append(diags, wireDiags...)
		if adopted {
			settledBy[wire] = adopter
		}
	}
	for _, wire := range slices.Sorted(maps.Keys(entryDeclarations)) {
		if ctx.Err() != nil {
			return diags, cycleTables(cycleModels, own, inherited, settledBy, shared)
		}
		wireDiags, adopter, adopted := settleAcross(cycleModels, merger, entryDeclarations[wire], broughtBy[wire])
		diags = append(diags, wireDiags...)
		if adopted {
			settledBy[wire] = adopter
		}
	}
	return diags, cycleTables(cycleModels, own, inherited, settledBy, shared)
}

// cycleEntryDeclarations returns, by wire name, the declarations the parts of
// the component's members outside it bring, each carried once through the
// entry naming its part, the one declaration each name its parts leave one of,
// which members directly compose an outside part bringing each wire name, and
// an internal error for any part naming a member's declaration.
func cycleEntryDeclarations(cycleModels []*ModelPropertyDeclarations, merger Merger,
	tables map[ir.TypeID]RedeclaredWireNameTable, inCycle map[ir.TypeID]bool,
) (map[string][]declaration, RedeclaredWireNameTable, map[string]map[ir.TypeID]bool, []ir.Diagnostic) {
	var parts []composedEntry
	byWire := map[string][]candidate{}
	broughtBy := map[string]map[ir.TypeID]bool{}
	var diags []ir.Diagnostic
	for _, member := range cycleModels {
		for _, part := range member.parts() {
			if inCycle[part.target] {
				continue
			}
			partIndex := len(parts)
			parts = append(parts, part)
			diags = collectOutsidePartDeclarations(member.model.ID, part, partIndex, merger.Doc, tables[part.target], inCycle, byWire, broughtBy, diags)
		}
	}
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		left := candidatesNotReadElsewhere(merger.Walk, byWire[wire])
		for _, item := range left {
			out[wire] = append(out[wire], declarationFromEntry(item.decl, &parts[item.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited, broughtBy, diags
}

// collectOutsidePartDeclarations records the declarations brought by one
// outside part composed by memberID, reporting an internal invariant error if
// that part names a declaration owned inside the cycle.
func collectOutsidePartDeclarations(memberID ir.TypeID, part composedEntry, partIndex int, doc provenance.Doc,
	partTable RedeclaredWireNameTable, inCycle map[ir.TypeID]bool,
	byWire map[string][]candidate, broughtBy map[string]map[ir.TypeID]bool, diags []ir.Diagnostic,
) []ir.Diagnostic {
	for _, wire := range slices.Sorted(maps.Keys(partTable)) {
		declared := partTable[wire]
		if inCycle[declared.Owner] {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, doc.At(part.at),
				"composition cycle: outside part %s brings %q as %s declares it, which is in the cycle",
				part.target, wire, declared.Owner))
			continue
		}
		if broughtBy[wire] == nil {
			broughtBy[wire] = map[ir.TypeID]bool{}
		}
		broughtBy[wire][memberID] = true
		byWire[wire] = append(byWire[wire], candidate{decl: declared, part: partIndex})
	}
	return diags
}

// cycleOwnDeclarations returns, by wire name, every declaration written on the
// members of cycleModels, tagged with its owning model ID so past-bound keeps
// stay on the owning model.
func cycleOwnDeclarations(cycleModels []*ModelPropertyDeclarations) map[string][]declaration {
	out := map[string][]declaration{}
	for _, member := range cycleModels {
		for _, fld := range slices.SortedFunc(maps.Values(member.byWire), func(first, second *field) int {
			return cmp.Compare(first.pos, second.pos)
		}) {
			decls := slices.Clone(fld.decls)
			decls[0].property = member.model.Properties[fld.pos]
			for i := range decls {
				decls[i].owner = member.model.ID
			}
			wire := decls[0].property.WireName
			out[wire] = append(out[wire], decls...)
		}
	}
	return out
}

// settleAcross folds decls, one wire name's declarations across cycleModels in
// written order, into each cycle member that declares, requires, discriminates
// on, or directly composes an outside part bringing the wire name. Each
// past-bound declaration is kept verbatim only on its owning model so output
// stays O(n), and merged.Unmodeled is cloned per adopter so no two models
// alias one map.
func settleAcross(cycleModels []*ModelPropertyDeclarations, merger Merger, decls []declaration,
	brought map[ir.TypeID]bool,
) ([]ir.Diagnostic, settledAdopter, bool) {
	if len(decls) < 2 {
		return nil, settledAdopter{}, false
	}
	places := merger.places()
	written := inWrittenOrder(places, decls)
	wire := written[0].property.WireName
	fieldPointer := composedMember(merger.IDs, cycleModels[0].model, wire)
	assembled := assembledFrom(written)
	judged, past := judgedFirst(places, written)
	merged, valueWrittenAt, diags := merger.foldJudged(judged, fieldPointer, assembled)
	discardDropped(merger.Discarded, written, merged)
	typeSites := typeSites(merger.resolve, merged, written)
	var pastByOwner map[ir.TypeID][]declaration
	if len(past) > 0 {
		diags = append(diags, merger.budgetExceededDiag(merged.WireName, past))
		pastByOwner = map[ir.TypeID][]declaration{}
		for _, decl := range past {
			if decl.via == nil {
				pastByOwner[decl.owner] = append(pastByOwner[decl.owner], decl)
			}
		}
	}
	var firstAdopter settledAdopter
	adopted := false
	var ownerDiags []ir.Diagnostic
	for _, member := range cycleModels {
		if !memberNeedsSettled(member, wire, merged.Name.Source, brought) {
			continue
		}
		memberMerged := merged
		memberMerged.Unmodeled = maps.Clone(merged.Unmodeled)
		var unpreservable []ir.Diagnostic
		for _, decl := range pastByOwner[member.model.ID] {
			unpreservable = append(unpreservable, merger.keepPassedOverDeclaration(&memberMerged, decl.property.Provenance, decl.source)...)
		}
		id, pos := member.adoptSettled(merger, memberMerged, assembled)
		member.typeAt[wire], member.valueWrittenAt[wire] = typeSites, valueWrittenAt
		diags = deciding(diags, id, member.model.Provenance)
		if len(unpreservable) > 0 {
			ownerDiags = append(ownerDiags, deciding(unpreservable, id, member.model.Provenance)...)
		}
		if !adopted {
			firstAdopter, adopted = settledAdopter{member: member, pos: pos}, true
		}
	}
	return append(diags, ownerDiags...), firstAdopter, adopted
}

// memberNeedsSettled reports whether member must place wire on its own
// Properties: it declares wire itself, directly composes an outside part
// bringing wire, lists wire in Requires, or has a discriminator naming it.
func memberNeedsSettled(member *ModelPropertyDeclarations, wire, sourceName string, brought map[ir.TypeID]bool) bool {
	if _, declares := member.byWire[wire]; declares || brought[member.model.ID] || slices.Contains(member.model.Requires, wire) {
		return true
	}
	disc := member.model.Discriminator
	return disc != nil && disc.Property == "" && disc.PropertyName != "" && disc.PropertyName == sourceName
}

// adoptSettled places merged, the member a component's fold settled, on the
// model: keeping the identity of the model's own declaration where it holds
// one alone, and otherwise taking one in its composed namespace. It returns
// the property's ID and its index in model.Properties.
func (idx *ModelPropertyDeclarations) adoptSettled(merger Merger, merged ir.Property, assembled []jsontext.Pointer) (ir.PropertyID, int) {
	wire, pos := merged.WireName, -1
	var own ir.Property
	hasOwn := false
	if fld, declares := idx.byWire[wire]; declares {
		pos = fld.pos
		judged, _ := judgedFirst(merger.places(), fld.decls)
		own, hasOwn = identityDeclaration(judged).property, true
	}
	inferred := merged.Provenance.Inferred
	if hasOwn && idx.heldAlone(merger, own) {
		merged.ID, merged.Provenance = own.ID, own.Provenance
	} else {
		at := composedMember(merger.IDs, idx.model, wire)
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(at), merger.Doc.At(at, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(idx.model.Requires, wire); i >= 0 {
		idx.model.Requires = slices.Delete(idx.model.Requires, i, i+1)
		merged.Required = true
	}
	if pos < 0 {
		pos = len(idx.model.Properties)
		idx.place(-1, merged)
	} else {
		idx.place(pos, merged)
	}
	return merged.ID, pos
}

// cycleTables returns each member's table once the component settled: every
// member declares its own properties and shares every settled cycle property
// (resolved post-loop so slice pointers are final) plus every single-declaration
// name declared by one member or carried by one outside part.
func cycleTables(cycleModels []*ModelPropertyDeclarations, own map[string][]declaration, inherited RedeclaredWireNameTable,
	settledBy map[string]settledAdopter, shared map[string]bool,
) map[ir.TypeID]RedeclaredWireNameTable {
	single := maps.Clone(inherited)
	for _, wire := range slices.Sorted(maps.Keys(settledBy)) {
		if !shared[wire] {
			continue
		}
		adopter := settledBy[wire]
		declared := DeclaredAt(ir.PropertyDecl{Owner: adopter.member.model.ID, Property: &adopter.member.model.Properties[adopter.pos]})
		declared.TypeAt, declared.ValueAt = adopter.member.typeAt[wire], adopter.member.valueWrittenAt[wire]
		single[wire] = declared
	}
	for _, member := range cycleModels {
		for _, wire := range slices.Sorted(maps.Keys(own)) {
			if fld, declares := member.byWire[wire]; declares && len(own[wire]) == 1 && shared[wire] {
				if _, alreadySettled := settledBy[wire]; !alreadySettled {
					single[wire] = DeclaredAt(ir.PropertyDecl{Owner: member.model.ID, Property: &member.model.Properties[fld.pos]})
				}
			}
		}
	}
	out := make(map[ir.TypeID]RedeclaredWireNameTable, len(cycleModels))
	for _, member := range cycleModels {
		out[member.model.ID] = member.members(shared, single)
	}
	return out
}
