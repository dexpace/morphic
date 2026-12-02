// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// SettleCompositionCycle settles the members of a cyclic composition component
// as one unit: one fold per wire name over every member's declarations, own and
// carried, each member taking its result, the reports said once with each
// member's field as decided. tables holds the settled table of each type a
// member composes outside the component. It returns each member's table.
//
// merger is built for the member of least type ID, and a fold mints at that
// member's carried form, <member>/allOf/properties/<name> (composedMember): one
// model belongs to one component. The declarations fold in the order they are
// written (settleAcross).
func SettleCompositionCycle(cycleModels []*ModelPropertyDeclarations, merger Merger,
	tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool,
) ([]ir.Diagnostic, map[ir.TypeID]RedeclaredWireNameTable) {
	cycleModels = slices.SortedFunc(slices.Values(cycleModels), func(a, b *ModelPropertyDeclarations) int { return cmp.Compare(a.m.ID, b.m.ID) })
	inCycle := make(map[ir.TypeID]bool, len(cycleModels))
	for _, member := range cycleModels {
		inCycle[member.m.ID] = true
	}
	entryDeclarations, inherited, diags := cycleEntryDeclarations(cycleModels, merger, tables, inCycle)
	own := cycleOwnDeclarations(cycleModels)
	for _, wire := range slices.Sorted(maps.Keys(own)) {
		diags = append(diags, settleAcross(cycleModels, merger, slices.Concat(own[wire], entryDeclarations[wire]))...)
		delete(entryDeclarations, wire)
	}
	for _, wire := range slices.Sorted(maps.Keys(entryDeclarations)) {
		diags = append(diags, settleAcross(cycleModels, merger, entryDeclarations[wire])...)
	}
	return diags, cycleTables(cycleModels, own, inherited, shared)
}

// cycleEntryDeclarations returns, by wire name, the declarations the parts of the
// component's members outside it bring, each carried once (candidatesNotReadElsewhere) through the
// entry naming its part in the member composing it, and the one declaration
// each name its parts leave one of. A part outside the component brings no
// declaration a member makes, since a part composing a member is in the
// component: one that does is an internal error, and is not carried.
func cycleEntryDeclarations(cycleModels []*ModelPropertyDeclarations, merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable,
	inCycle map[ir.TypeID]bool,
) (map[string][]declaration, RedeclaredWireNameTable, []ir.Diagnostic) {
	type entryCandidate struct {
		candidate
		parts []composedEntry
	}
	byWire := map[string][]entryCandidate{}
	var diags []ir.Diagnostic
	for _, member := range cycleModels {
		parts := member.parts()
		for i, part := range parts {
			for _, wire := range slices.Sorted(maps.Keys(tables[part.target])) {
				declared := tables[part.target][wire]
				if inCycle[declared.Owner] {
					diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, merger.Doc.At(part.at),
						"internal: %s, outside a cycle of compositions, brings %q as %s declares it, a model of the cycle", part.target,
						wire, declared.Owner))
					continue
				}
				byWire[wire] = append(byWire[wire], entryCandidate{decl: declared, part: i, parts: parts})
			}
		}
	}
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		candidates := make([]candidate, len(byWire[wire]))
		for i, broughtValue := range byWire[wire] {
			candidates[i] = broughtValue.candidate
			candidates[i].listed = i
		}
		left := candidatesNotReadElsewhere(merger.Walk, candidates)
		for _, leftValue := range left {
			from := byWire[wire][leftValue.listed]
			out[wire] = append(out[wire], declarationFromEntry(leftValue.decl, &from.parts[from.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited, diags
}

// cycleOwnDeclarations returns, by wire name, every declaration the component's
// members make themselves, the first of each member's read off its model, each
// naming the member as its owner (foldedSoFar).
func cycleOwnDeclarations(cycleModels []*ModelPropertyDeclarations) map[string][]declaration {
	out := map[string][]declaration{}
	for _, member := range cycleModels {
		for _, fieldValue := range member.byWire {
			decls := slices.Clone(fieldValue.decls)
			decls[0].property = member.m.Properties[fieldValue.pos]
			for i := range decls {
				decls[i].owner = member.m.ID
			}
			wire := decls[0].property.WireName
			out[wire] = append(out[wire], decls...)
		}
	}
	return out
}

// settleAcross folds decls, every declaration of one wire name the component
// holds, where at least two are, every member taking the result at an identity
// of its own (take), each report listing every member's field as decided. They
// fold in one flat fold, as a model's own do, in the order they are written:
// the cycle keeps and reports what that fold keeps and reports, the fold's
// bound (maxFoldDeclarations) cutting the declarations written after it alike.
func settleAcross(cycleModels []*ModelPropertyDeclarations, merger Merger, decls []declaration) []ir.Diagnostic {
	if len(decls) < 2 {
		return nil
	}
	written := inWrittenOrder(&merger, decls)
	wire := written[0].property.WireName
	fieldPointer := composedMember(merger.IDs, cycleModels[0].m, wire)
	merged, valueWrittenAt, diags := merger.foldAt(written, fieldPointer, assembledFrom(written))
	merger.discardDropped(written, merged)
	assembled, typeSites := assembledFrom(written), merger.typeSites(merged, written)
	for _, member := range cycleModels {
		id := member.adoptSettled(merger, merged, assembled)
		member.typeAt[wire], member.valueWrittenAt[wire] = typeSites, valueWrittenAt
		diags = deciding(diags, id, member.m.Provenance)
	}
	return diags
}

// inWrittenOrder returns decls in the order they are written (writtenOrder).
func inWrittenOrder(merger *Merger, decls []declaration) []declaration {
	out := make([]declaration, len(decls))
	for i, at := range writtenOrder(merger, decls) {
		out[i] = decls[at]
	}
	return out
}

// adoptSettled places merged, the member a component's fold settled, on the model at
// the identity its own declarations give it (settleAcross), and returns that
// identity.
func (idx *ModelPropertyDeclarations) adoptSettled(merger Merger, merged ir.Property, assembled []jsontext.Pointer) ir.PropertyID {
	wire := merged.WireName
	pos := -1
	var own []declaration
	if fieldValue, declares := idx.byWire[wire]; declares {
		pos, own = fieldValue.pos, fieldValue.decls
	}
	inferred := merged.Provenance.Inferred
	var chosenIdentity ir.Property
	if len(own) > 0 {
		judged, _ := judgedFirst(&merger, own)
		chosenIdentity = identityDeclaration(judged).property
	}
	if len(own) > 0 && idx.heldAlone(merger, chosenIdentity) {
		merged.ID, merged.Provenance = chosenIdentity.ID, chosenIdentity.Provenance
	} else {
		fieldPointer := composedMember(merger.IDs, idx.m, wire)
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(fieldPointer), merger.Doc.At(fieldPointer, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(idx.m.Requires, wire); i >= 0 {
		idx.m.Requires = slices.Delete(idx.m.Requires, i, i+1)
		merged.Required = true
	}
	idx.place(pos, merged)
	return merged.ID
}

// cycleTables returns each member's table once the component settled: every
// shared name a member declares, at its own, and every other the component
// holds one declaration of, the one a member declares or a part brings.
func cycleTables(cycleModels []*ModelPropertyDeclarations, own map[string][]declaration, inherited RedeclaredWireNameTable,
	shared map[string]bool,
) map[ir.TypeID]RedeclaredWireNameTable {
	single := maps.Clone(inherited)
	for _, member := range cycleModels {
		for wire, decls := range own {
			if fieldValue, declares := member.byWire[wire]; declares && len(decls) == 1 && shared[wire] {
				single[wire] = DeclaredAt(ir.PropertyDecl{Owner: member.m.ID, Property: &member.m.Properties[fieldValue.pos]})
			}
		}
	}
	out := make(map[ir.TypeID]RedeclaredWireNameTable, len(cycleModels))
	for _, member := range cycleModels {
		out[member.m.ID] = member.members(shared, single)
	}
	return out
}
