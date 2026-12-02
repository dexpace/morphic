// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// crossedCompositionCycles reports, once each, the cycles of live models
// composing one another along Base and Mixins, read through alias scalars,
// whose intersected member counts admit no object (crossedCycle). Every model
// of such a cycle is held to the one intersection and composes a crossed part,
// so modelUnsatisfiable tells it at none; it is told at the model of least
// provenance (leastProvenance). A document no model of which writes a count
// holds no such cycle, and its composition is not read.
func (chains *aliasChains) crossedCompositionCycles(live []ir.TypeID) []ir.Diagnostic {
	if !chains.writesMemberCount {
		return nil
	}
	var composing []ir.TypeID
	for _, id := range live {
		if model, isModel := chains.types[id].(*ir.Model); isModel && (model.Base != nil || len(model.Mixins) > 0) {
			composing = append(composing, id)
		}
	}
	var diags []ir.Diagnostic
	for _, component := range irfacts.CompositionStronglyConnectedComponents(chains.types, composing) {
		if why := chains.crossedCycle(component); why != "" {
			site := leastProvenance(chains.types, component)
			diags = append(diags, diagAt("pass/bounds-admit-no-value", why, string(site), chains.types[site].Common().Provenance))
		}
	}
	return diags
}

// crossedCycle returns what the intersected member counts of component, a
// strongly connected component of the composition, leave no object of, or ""
// where it is no cycle, where they leave one, or where a model it composes
// outside it already leaves none, which that model tells, as a chain's first
// part is left to the type holding it.
func (chains *aliasChains) crossedCycle(component []ir.TypeID) string {
	if !chains.isCycle(component) {
		return ""
	}
	bounds := boundsOf(chains.propertyCounts.Of(component[0]))
	if !bounds.empty(shapeObject) || chains.composesCrossedOutside(component) {
		return ""
	}
	return fmt.Sprintf("composes itself, alone or through other models, and the intersected member counts of that "+
		"cycle admit no object: none has at least %d members and at most %d", *bounds.minProperties, *bounds.maxProperties)
}

// isCycle reports whether component holds two models or more, or one
// composing itself, an entry of its read through alias scalars naming it.
func (chains *aliasChains) isCycle(component []ir.TypeID) bool {
	if len(component) > 1 {
		return true
	}
	return slices.ContainsFunc(ir.ComposedOf(chains.types[component[0]]), func(part ir.TypeID) bool {
		return chains.end(part) == component[0]
	})
}

// composesCrossedOutside reports whether a model of component composes one
// outside it whose member counts (partCounts) already admit no object.
func (chains *aliasChains) composesCrossedOutside(component []ir.TypeID) bool {
	inside := make(map[ir.TypeID]bool, len(component))
	for _, id := range component {
		inside[id] = true
	}
	for _, id := range component {
		for _, part := range ir.ComposedOf(chains.types[id]) {
			if inside[chains.end(part)] {
				continue
			}
			if composed := boundsOf(chains.partCounts(part)); composed.empty(shapeObject) {
				return true
			}
		}
	}
	return false
}

// leastProvenance returns the type of ids, which holds one at least, whose
// provenance is least: by Source, then by Pointer compared as bytes, then by
// ID, an order no declaration order moves.
func leastProvenance(types ir.TypeRegistry, ids []ir.TypeID) ir.TypeID {
	return slices.MinFunc(ids, func(a, b ir.TypeID) int {
		at, bt := types[a].Common().Provenance, types[b].Common().Provenance
		return cmp.Or(cmp.Compare(at.Source, bt.Source), cmp.Compare(at.Pointer, bt.Pointer), cmp.Compare(a, b))
	})
}
