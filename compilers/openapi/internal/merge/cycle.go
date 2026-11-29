// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"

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
	brought, inherited := componentBrought(members, merger, tables, inComponent)
	own := componentOwn(members)
	diags := make([]ir.Diagnostic, 0, len(own))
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
// each name its parts leave one of.
func componentBrought(members []*ModelPropertyDeclarations, merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable,
	inComponent map[ir.TypeID]bool,
) (map[string][]declaration, RedeclaredWireNameTable) {
	type broughtCandidate struct {
		candidate
		parts []composedEntry
	}
	byWire := map[string][]broughtCandidate{}
	for _, member := range members {
		parts := member.parts()
		for i, part := range parts {
			for wire, declared := range tables[part.target] {
				if !inComponent[declared.Owner] {
					byWire[wire] = append(byWire[wire], broughtCandidate{decl: declared, part: i, parts: parts})
				}
			}
		}
	}
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		candidates := make([]candidate, len(byWire[wire]))
		for i, cd := range byWire[wire] {
			candidates[i] = cd.candidate
			candidates[i].part = i
		}
		left := leftOf(merger.Walk, candidates)
		for _, cd := range left {
			from := byWire[wire][cd.part]
			out[wire] = append(out[wire], broughtDeclaration(cd.decl, &from.parts[from.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited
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
// holds, where at least two are: a chain of pairwise folds in the order they
// are written, each folding what the ones before it gave, as a hierarchy folds
// what the level below it settled (foldedSoFar), every member taking the last
// at an identity of its own (take). Each report lists every member's field as
// decided.
func settleAcross(members []*ModelPropertyDeclarations, merger Merger, decls []declaration) []ir.Diagnostic {
	if len(decls) < 2 {
		return nil
	}
	written := inWrittenOrder(&merger, decls)
	wire := written[0].property.WireName
	field := composedMember(merger.IDs, members[0].m, wire)
	var diags []ir.Diagnostic
	var merged ir.Property
	var valueSites map[string]ir.Provenance
	so := written[0]
	for _, next := range written[1:] {
		pair := []declaration{so, next}
		valueSites = map[string]ir.Provenance{}
		merger.valueSites = valueSites
		var stepDiags []ir.Diagnostic
		merged, stepDiags = merger.foldAt(pair, field, assembledFrom(pair))
		merger.discardDropped(pair, merged)
		diags = append(diags, stepDiags...)
		so = foldedSoFar(merger, merged, pair, valueSites)
	}
	assembled := assembledFrom(written)
	for _, member := range members {
		id := member.take(merger, merged, assembled)
		member.typeAt[wire], member.valueAt[wire] = merger.typeSites(merged, written), valueSites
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

// foldedSoFar is merged, what a pair of a chain folded to, as the next pair
// reads it: a declaration the model declaring the pair's first brings, as a
// part settled below a hierarchy's level is, its type and values written where
// the pair's fold says.
func foldedSoFar(merger Merger, merged ir.Property, pair []declaration, valueSites map[string]ir.Provenance) declaration {
	owner := pair[0].owner
	held := merged
	declared := Declared{Owner: owner, Property: &held, TypeAt: merger.typeSites(merged, pair), ValueAt: valueSites}
	return broughtDeclaration(declared, &composedEntry{target: owner, at: held.Provenance.Pointer})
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
	if len(own) > 0 && idx.heldAlone(merger, own[0]) {
		merged.ID, merged.Provenance = own[0].property.ID, own[0].property.Provenance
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
