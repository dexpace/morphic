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

// ReconcileCompositionCycle settles a cyclic composition component as one unit:
// one fold per wire name over every member's own and carried declarations,
// adopted only onto members that declare, require, discriminate on, or compose
// an outside part bringing that wire name, keeping past-bound declarations on
// their owning model. Returns collected diagnostics and nil tables if ctx is
// cancelled; returned tables share one read-only map across cycle members.
//
// merger belongs to the least-ID member, where folds mint
// <member>/allOf/properties/<name> (composedMember).
func ReconcileCompositionCycle(ctx context.Context, cycleModels []*ModelPropertyDeclarations, merger Merger,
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
			return diags, nil
		}
		wireDeclarations := slices.Concat(own[wire], entryDeclarations[wire])
		delete(entryDeclarations, wire)
		wireDiags, adopter, adopted := settleAcross(cycleModels, merger, wireDeclarations, broughtBy[wire])
		diags = append(diags, wireDiags...)
		if adopted {
			settledBy[wire] = adopter
		}
	}
	for _, wire := range slices.Sorted(maps.Keys(entryDeclarations)) {
		if ctx.Err() != nil {
			return diags, nil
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
	out, inherited := resolveWireCandidates(merger.Context, parts, byWire)
	return out, inherited, broughtBy, diags
}

// collectOutsidePartDeclarations records the declarations brought by one
// outside part composed by memberID, reporting an internal invariant error if
// that part names a declaration owned inside the cycle.
func collectOutsidePartDeclarations(memberID ir.TypeID, part composedEntry, partIndex int, doc provenance.DocLocator,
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
		for _, memberField := range slices.SortedFunc(maps.Values(member.byWire), func(first, second *field) int {
			return cmp.Compare(first.pos, second.pos)
		}) {
			fieldDeclarations := slices.Clone(memberField.decls)
			fieldDeclarations[0].property = member.model.Properties[memberField.pos]
			for i := range fieldDeclarations {
				fieldDeclarations[i].owner = member.model.ID
			}
			wire := fieldDeclarations[0].property.WireName
			out[wire] = append(out[wire], fieldDeclarations...)
		}
	}
	return out
}

// settleAcross folds declarations, one wire name's declarations across
// cycleModels in written order, into each cycle member that declares, requires,
// discriminates on, or directly composes an outside part bringing the wire
// name. Each past-bound declaration is kept verbatim only on its owning model
// so output stays O(n), and merged.Unmodeled is cloned per adopter so no two
// models alias one map.
func settleAcross(cycleModels []*ModelPropertyDeclarations, merger Merger, declarations []declaration,
	brought map[ir.TypeID]bool,
) ([]ir.Diagnostic, settledAdopter, bool) {
	if len(declarations) < 2 {
		return nil, settledAdopter{}, false
	}
	places := merger.places()
	written := inWrittenOrder(places, declarations)
	wire := written[0].property.WireName
	fieldPointer := composedMember(merger.IDs, cycleModels[0].model, wire)
	assembled := assembledFrom(written)
	judged, past := judgedFirst(places, written)
	merged, valueWrittenAt, diags := merger.foldJudged(judged, fieldPointer, assembled)
	discardDropped(merger.Discarded, written, merged)
	memberTypeSites := typeSites(merger.resolve, merged, written)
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
		member.typeAt[wire], member.valueWrittenAt[wire] = memberTypeSites, valueWrittenAt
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
// bringing wire, lists wire in RequiredProperties, or has a discriminator naming it.
func memberNeedsSettled(member *ModelPropertyDeclarations, wire, sourceName string, brought map[ir.TypeID]bool) bool {
	if _, declares := member.byWire[wire]; declares || brought[member.model.ID] || slices.Contains(member.model.RequiredProperties, wire) {
		return true
	}
	discriminator := member.model.Discriminator
	return discriminator != nil && discriminator.Property == "" && discriminator.PropertyName != "" && discriminator.PropertyName == sourceName
}

// adoptSettled places merged, the member a component's fold settled, on the
// model: keeping the identity of the model's own declaration where it holds
// one alone, and otherwise taking one in its composed namespace. It returns
// the property's ID and its index in model.Properties.
func (declarations *ModelPropertyDeclarations) adoptSettled(merger Merger, merged ir.Property, assembled []jsontext.Pointer) (ir.PropertyID, int) {
	wire := merged.WireName
	var slot propertySlot
	var own ir.Property
	hasOwn := false
	if memberField, declares := declarations.byWire[wire]; declares {
		slot = propertySlot{index: memberField.pos, existing: true}
		judged, _ := judgedFirst(merger.places(), memberField.decls)
		own, hasOwn = identityDeclaration(judged).property, true
	}
	inferred := merged.Provenance.Inferred
	if hasOwn && declarations.heldAlone(merger, own) {
		merged.ID, merged.Provenance = own.ID, own.Provenance
	} else {
		at := composedMember(merger.IDs, declarations.model, wire)
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(at), merger.Doc.At(at, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(declarations.model.RequiredProperties, wire); i >= 0 {
		declarations.model.RequiredProperties = slices.Delete(declarations.model.RequiredProperties, i, i+1)
		merged.Required = true
	}
	pos := slot.index
	if !slot.existing {
		pos = len(declarations.model.Properties)
	}
	declarations.place(slot, merged)
	return merged.ID, pos
}

// cycleTables returns each member's table once the component settled: every
// member shares one read-only table holding every settled cycle property
// (resolved post-loop so slice pointers are final), every single-declaration
// name declared by one member, and every inherited single-declaration name
// carried by one outside part.
func cycleTables(cycleModels []*ModelPropertyDeclarations, own map[string][]declaration, inherited RedeclaredWireNameTable,
	settledBy map[string]settledAdopter, shared map[string]bool,
) map[ir.TypeID]RedeclaredWireNameTable {
	single := make(RedeclaredWireNameTable, len(inherited)+len(settledBy))
	maps.Copy(single, inherited)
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
		for wire, memberField := range member.byWire {
			if len(own[wire]) == 1 && shared[wire] {
				if _, alreadySettled := settledBy[wire]; !alreadySettled {
					single[wire] = DeclaredAt(ir.PropertyDecl{Owner: member.model.ID, Property: &member.model.Properties[memberField.pos]})
				}
			}
		}
	}
	out := make(map[ir.TypeID]RedeclaredWireNameTable, len(cycleModels))
	for _, member := range cycleModels {
		out[member.model.ID] = single
	}
	return out
}
