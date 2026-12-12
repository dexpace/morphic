// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/scratchstate"
)

// routeReads is what the route checks read every discriminator through, kept
// for the run: the targets a union's routes reach, and the walk down the
// hierarchy.
type routeReads struct {
	routed scratchstate.Map[ir.TypeID, bool]
	walk   hierarchyWalk
}

// hierarchyWalk is the breadth-first walk down a run's hierarchy from every
// model holding a discriminator, over the run's live types: whether each
// holds one, the nearest holder above each visited vertex, whether that
// holder's discriminator routes it, whether it routes a vertex below it under
// the same holder, the vertices in BFS order, and all same-holder parent links
// stored in a flat pool (parentHead holds 1-based indices into parentNodes,
// with 0 marking none).
type hierarchyWalk struct {
	holds       []bool
	arrivals    []arrival
	routed      []bool
	below       []bool
	order       []int32
	parentHead  []int32
	parentNodes []parentLink
}

// arrival records the nearest discriminator holder above a visited vertex.
// The zero arrival is a vertex the walk has not visited.
type arrival struct {
	nearest int32
	visited bool
}

// parentLink is one same-holder parent edge in a vertex's linked list.
type parentLink struct {
	parent int32
	next   int32
}

// checkUnroutedVariants reports, as an info, each variant of union no route
// of its discriminator names: no Mapping entry, decode-only route or Default
// names its type, nor does the name an empty Mapping routes it by
// (ir.VariantNameRoute, docs/ir/models.md#discriminator). A variant admitting
// null alone carries no tag, and is left alone.
func checkUnroutedVariants(types ir.TypeRegistry, chains *aliasChains, union *ir.Union, read *routeReads) []ir.Diagnostic {
	if union.Discriminator == nil {
		return nil
	}
	var diags []ir.Diagnostic
	routed := read.routedBy(union.Discriminator)
	for _, variant := range union.Variants {
		target := variant.Type.Target
		if routed[target] || chains.index.AdmitsNullAlone(variant.Type) {
			continue
		}
		routed[target] = true // a type two variants name is reported once
		if _, byName := ir.VariantNameRoute(union, types[target]); !byName {
			diags = append(diags, unroutedVariant("union", union.ID, union.Provenance, "variant", target))
		}
	}
	return diags
}

// checkUnroutedSubtypes reports, as an info, each subtype, a model below one
// holding a discriminator along ir.Supertypes, that no route of the
// discriminator on its nearest such ancestor names. Each is judged once, by
// the holder a breadth-first walk down from every holder, in ID order, visits
// it from first, so a chain of discriminators costs one walk. live is the
// run's sorted live types, and facts indexes the same document.
func checkUnroutedSubtypes(types ir.TypeRegistry, live []ir.TypeID, facts *irfacts.DocumentFacts, read *routeReads) []ir.Diagnostic {
	walk := &read.walk
	walk.start(len(live))
	for vertex, id := range live {
		walk.holds[vertex] = discriminatorOfModel(types[id]) != nil
	}
	if !slices.Contains(walk.holds, true) {
		return nil
	}
	walk.down(facts, live)
	walk.markRouted(types, live)
	walk.markRoutedBelow()
	var diags []ir.Diagnostic
	for vertex, arrived := range walk.arrivals {
		if !arrived.visited || walk.routed[vertex] {
			continue
		}
		holder := live[arrived.nearest]
		from := types[holder].Common().Provenance
		if walk.below[vertex] {
			diags = append(diags, routedThroughSubtypes(holder, from, live[vertex]))
		} else {
			diags = append(diags, unroutedVariant("model", holder, from, "subtype", live[vertex]))
		}
	}
	return diags
}

// discriminatorOfModel returns the discriminator typeDef holds where it is a
// model, and nil otherwise.
func discriminatorOfModel(typeDef ir.TypeDef) *ir.Discriminator {
	if model, isModel := typeDef.(*ir.Model); isModel && model != nil {
		return model.Discriminator
	}
	return nil
}

// start readies the walk for count vertices, none visited.
func (walk *hierarchyWalk) start(count int) {
	walk.holds = filled(walk.holds, count, false)
	walk.routed = filled(walk.routed, count, false)
	walk.below = filled(walk.below, count, false)
	walk.arrivals = filled(walk.arrivals, count, arrival{})
	walk.parentHead = filled(walk.parentHead, count, 0)
	walk.parentNodes = walk.parentNodes[:0]
	walk.order = walk.order[:0]
}

// filled returns values holding length copies of value, reusing its array.
func filled[T any](values []T, length int, value T) []T {
	values = slices.Grow(values[:0], length)[:length]
	for i := range values {
		values[i] = value
	}
	return values
}

// down walks the hierarchy breadth-first from every vertex holding a
// discriminator, in vertex order: each holder's children first, then each
// visited vertex hands its nearest holder on to its own children, except a
// holder, whose children are its own. No holder is its own nearest, so a
// cycle back to one ends there.
func (walk *hierarchyWalk) down(facts *irfacts.DocumentFacts, live []ir.TypeID) {
	for vertex, holds := range walk.holds {
		if holds {
			walk.visitChildren(facts, live, int32(vertex), int32(vertex))
		}
	}
	// order grows as the walk visits more vertices, so it is read as a queue.
	for head := 0; head < len(walk.order); {
		vertex := walk.order[head]
		head++
		if !walk.holds[vertex] {
			walk.visitChildren(facts, live, vertex, walk.arrivals[vertex].nearest)
		}
	}
}

// visitChildren records each direct subtype of parent, except holder itself,
// under holder when first visited, and records every same-holder non-holder
// parent edge so diamond and cyclic hierarchies propagate routes upward.
func (walk *hierarchyWalk) visitChildren(facts *irfacts.DocumentFacts, live []ir.TypeID, parent, holder int32) {
	for _, subtype := range facts.DirectSubtypes(live[parent]) {
		found, isLive := slices.BinarySearch(live, subtype)
		if !isLive {
			continue
		}
		child := int32(found)
		if child == holder {
			continue
		}
		if !walk.arrivals[child].visited {
			walk.arrivals[child] = arrival{nearest: holder, visited: true}
			walk.order = append(walk.order, child)
		} else if walk.arrivals[child].nearest != holder {
			continue
		}
		if parent != holder {
			walk.parentNodes = append(walk.parentNodes, parentLink{parent: parent, next: walk.parentHead[child]})
			walk.parentHead[child] = int32(len(walk.parentNodes))
		}
	}
}

// markRouted marks each visited vertex that a route of its nearest holder's
// discriminator names: a Mapping entry, a decode-only route or its Default.
func (walk *hierarchyWalk) markRouted(types ir.TypeRegistry, live []ir.TypeID) {
	for vertex, holds := range walk.holds {
		if !holds {
			continue
		}
		discriminator := discriminatorOfModel(types[live[vertex]])
		for _, target := range discriminator.Mapping {
			walk.markRoute(live, int32(vertex), target)
		}
		for _, target := range discriminator.DecodeOnlyRoutes {
			walk.markRoute(live, int32(vertex), target)
		}
		if discriminator.Default != "" {
			walk.markRoute(live, int32(vertex), discriminator.Default)
		}
	}
}

// markRoute marks target routed where it is a live vertex whose nearest holder
// is holder.
func (walk *hierarchyWalk) markRoute(live []ir.TypeID, holder int32, target ir.TypeID) {
	vertex, isLive := slices.BinarySearch(live, target)
	if !isLive {
		return
	}
	if arrived := walk.arrivals[vertex]; arrived.visited && arrived.nearest == holder {
		walk.routed[vertex] = true
	}
}

// markRoutedBelow runs an O(V+E) reverse-edge BFS from every routed vertex
// across all recorded same-holder parent links, marking every intermediate
// ancestor below the same holder in diamond and cyclic hierarchies.
func (walk *hierarchyWalk) markRoutedBelow() {
	queue := walk.order[:0]
	for vertex, routed := range walk.routed {
		if routed {
			queue = append(queue, int32(vertex))
		}
	}
	for head := 0; head < len(queue); head++ {
		vertex := queue[head]
		for link := walk.parentHead[vertex]; link > 0; link = walk.parentNodes[link-1].next {
			parent := walk.parentNodes[link-1].parent
			if !walk.below[parent] {
				walk.below[parent] = true
				queue = append(queue, parent)
			}
		}
	}
	walk.order = queue
}

// routedBy returns the set of the types a route of discriminator names: a
// Mapping entry, a decode-only route or its Default.
func (read *routeReads) routedBy(discriminator *ir.Discriminator) map[ir.TypeID]bool {
	routed := read.routed.Emptied()
	for _, target := range discriminator.Mapping {
		routed[target] = true
	}
	for _, target := range discriminator.DecodeOnlyRoutes {
		routed[target] = true
	}
	if discriminator.Default != "" {
		routed[discriminator.Default] = true
	}
	return routed
}

// routedThroughSubtypes reports that the discriminator on the model at id
// routes no tag to its subtype, whose own subtypes it routes: an abstract
// subtype, which has no route of its own.
func routedThroughSubtypes(id ir.TypeID, from ir.Provenance, subtype ir.TypeID) ir.Diagnostic {
	return diagAtSeverity(ir.SeverityInfo, "pass/discriminator-unrouted-variant",
		fmt.Sprintf("discriminator on model %s routes no tag to its subtype %s itself, which routes only through "+
			"its subtypes: no mapping entry, decode-only route or default names it, so a decoder reaches it only "+
			"as one of them or by recognizing it", id, subtype),
		string(id), from)
}

// unroutedVariant reports that the discriminator on the holder at id, a
// union or model, routes no tag to its part target, a variant or subtype.
func unroutedVariant(holder string, id ir.TypeID, from ir.Provenance, part string, target ir.TypeID) ir.Diagnostic {
	return diagAtSeverity(ir.SeverityInfo, "pass/discriminator-unrouted-variant",
		fmt.Sprintf("discriminator on %s %s routes no tag to its %s %s: no mapping entry, decode-only route "+
			"or default names it, so a decoder reaches it only by recognizing it", holder, id, part, target),
		string(id), from)
}
