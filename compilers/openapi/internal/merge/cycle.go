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
// brought, each member taking its result, the reports said once with each
// member's field as decided. tables holds the settled table of each type a
// member composes outside the component. It returns each member's table.
//
// merger is built for the member of least type ID, and a fold mints at that
// member's brought form, <member>/allOf/properties/<name> (composedMember): one
// model belongs to one component. The declarations fold in the order they are
// written (settleAcross).
func SettleCompositionCycle(members []*ModelPropertyDeclarations, merger Merger,
	tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool,
) ([]ir.Diagnostic, map[ir.TypeID]RedeclaredWireNameTable) {
	members = slices.SortedFunc(slices.Values(members), func(a, b *ModelPropertyDeclarations) int { return cmp.Compare(a.m.ID, b.m.ID) })
	inComponent := make(map[ir.TypeID]bool, len(members))
	for _, member := range members {
		inComponent[member.m.ID] = true
	}
	brought, inherited, diags := componentBrought(members, merger, tables, inComponent)
	own := componentOwn(members)
	for _, wire := range slices.Sorted(maps.Keys(own)) {
		diags = append(diags, settleAcross(members, merger, slices.Concat(own[wire], brought[wire]))...)
		delete(brought, wire)
	}
	for _, wire := range slices.Sorted(maps.Keys(brought)) {
		diags = append(diags, settleAcross(members, merger, brought[wire])...)
	}
	return diags, componentTables(members, own, inherited, shared)
}

// componentBrought returns, by wire name, the declarations the parts of the
// component's members outside it bring, each brought once (leftOf) through the
// entry naming its part in the member composing it, and the one declaration
// each name its parts leave one of. A part outside the component brings no
// declaration a member makes, since a part composing a member is in the
// component: one that does is an internal error, and is not brought.
func componentBrought(members []*ModelPropertyDeclarations, merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable,
	inComponent map[ir.TypeID]bool,
) (map[string][]declaration, RedeclaredWireNameTable, []ir.Diagnostic) {
	type broughtCandidate struct {
		candidate
		parts []composedEntry
	}
	byWire := map[string][]broughtCandidate{}
	var diags []ir.Diagnostic
	for _, member := range members {
		parts := member.parts()
		for i, part := range parts {
			for _, wire := range slices.Sorted(maps.Keys(tables[part.target])) {
				declared := tables[part.target][wire]
				if inComponent[declared.Owner] {
					diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, merger.Doc.At(part.at),
						"internal: %s, outside a cycle of compositions, brings %q as %s declares it, a model of the cycle", part.target,
						wire, declared.Owner))
					continue
				}
				byWire[wire] = append(byWire[wire], broughtCandidate{decl: declared, part: i, parts: parts})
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
		left := leftOf(merger.Walk, candidates)
		for _, leftValue := range left {
			from := byWire[wire][leftValue.listed]
			out[wire] = append(out[wire], broughtDeclaration(leftValue.decl, &from.parts[from.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited, diags
}

// componentOwn returns, by wire name, every declaration the component's
// members make themselves, the first of each member's read off its model, each
// naming the member as its owner (foldedSoFar).
func componentOwn(members []*ModelPropertyDeclarations) map[string][]declaration {
	out := map[string][]declaration{}
	for _, member := range members {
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
func settleAcross(members []*ModelPropertyDeclarations, merger Merger, decls []declaration) []ir.Diagnostic {
	if len(decls) < 2 {
		return nil
	}
	written := inWrittenOrder(&merger, decls)
	wire := written[0].property.WireName
	field := composedMember(merger.IDs, members[0].m, wire)
	valueSites := map[string]ir.Provenance{}
	merger.valueSites = valueSites
	merged, diags := merger.foldAt(written, field, assembledFrom(written))
	merger.discardDropped(written, merged)
	assembled, typeSites := assembledFrom(written), merger.typeSites(merged, written)
	for _, member := range members {
		id := member.take(merger, merged, assembled)
		member.typeAt[wire], member.valueAt[wire] = typeSites, valueSites
		diags = deciding(diags, id)
	}
	return diags
}

// inWrittenOrder returns decls in the order their places are written
// (compareSourceOrder), one written before another first.
func inWrittenOrder(merger *Merger, decls []declaration) []declaration {
	places, order := make([]ir.Provenance, len(decls)), make([]int, len(decls))
	for i := range decls {
		places[i], order[i] = declarationPlace(merger, decls[i]), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareSourceOrder(places[a], places[b]) })
	out := make([]declaration, len(decls))
	for i, at := range order {
		out[i] = decls[at]
	}
	return out
}

// take places merged, the member a component's fold settled, on the model at
// the identity its own declarations give it (settleAcross), and returns that
// identity.
func (idx *ModelPropertyDeclarations) take(merger Merger, merged ir.Property, assembled []jsontext.Pointer) ir.PropertyID {
	wire := merged.WireName
	pos := -1
	var own []declaration
	if fieldValue, declares := idx.byWire[wire]; declares {
		pos, own = fieldValue.pos, fieldValue.decls
	}
	inferred := merged.Provenance.Inferred
	var elected ir.Property
	if len(own) > 0 {
		judged, _ := judgedFirst(&merger, own)
		elected = identityDeclaration(judged).property
	}
	if len(own) > 0 && idx.heldAlone(merger, elected) {
		merged.ID, merged.Provenance = elected.ID, elected.Provenance
	} else {
		field := composedMember(merger.IDs, idx.m, wire)
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(field), merger.Doc.At(field, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(idx.m.Requires, wire); i >= 0 {
		idx.m.Requires = slices.Delete(idx.m.Requires, i, i+1)
		merged.Required = true
	}
	idx.place(pos, merged)
	return merged.ID
}

// componentTables returns each member's table once the component settled: every
// shared name a member declares, at its own, and every other the component
// holds one declaration of, the one a member declares or a part brings.
func componentTables(members []*ModelPropertyDeclarations, own map[string][]declaration, inherited RedeclaredWireNameTable,
	shared map[string]bool,
) map[ir.TypeID]RedeclaredWireNameTable {
	single := maps.Clone(inherited)
	for _, member := range members {
		for wire, decls := range own {
			if fieldValue, declares := member.byWire[wire]; declares && len(decls) == 1 && shared[wire] {
				single[wire] = DeclaredAt(ir.PropertyDecl{Owner: member.m.ID, Property: &member.m.Properties[fieldValue.pos]})
			}
		}
	}
	out := make(map[ir.TypeID]RedeclaredWireNameTable, len(members))
	for _, member := range members {
		out[member.m.ID] = member.members(shared, single)
	}
	return out
}
