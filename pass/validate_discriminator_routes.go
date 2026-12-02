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
// holds one, how the walk reached each vertex, whether the nearest holder's
// discriminator routes it, and whether it routes a vertex reached through it
// below the same holder, with the vertices in the order reached.
type hierarchyWalk struct {
	holds    []bool
	arrivals []arrival
	routed   []bool
	below    []bool
	order    []int32
}

// arrival is how the walk reached a vertex: the nearest holder above it and
// the parent it was reached through. The zero arrival is a vertex the walk
// has not reached.
type arrival struct {
	nearest, through int32
	reached          bool
}

// checkUnroutedVariants reports, as an info, each variant of union no route
// of its discriminator reaches: no Mapping entry, decode-only route or Default
// names its type, nor does the name an empty Mapping routes it by
// (ir.VariantNameRoute, docs/ir/models.md#discriminator). A decoder reaches
// such a variant only by recognizing it. A variant admitting null alone
// carries no tag, and is left alone.
func checkUnroutedVariants(chains *aliasChains, union *ir.Union, read *routeReads) []ir.Diagnostic {
	if union.Discriminator == nil {
		return nil
	}
	var diags []ir.Diagnostic
	routed := read.routedBy(union.Discriminator)
	for _, variant := range union.Variants {
		target := variant.Type.Target
		if routed[target] || admitsNullAlone(chains, variant.Type) {
			continue
		}
		routed[target] = true // a type two variants name is reported once
		if _, byName := ir.VariantNameRoute(union, chains.types[target]); !byName {
			diags = append(diags, unroutedVariant("union", union.ID, "variant", target))
		}
	}
	return diags
}

// checkUnroutedSubtypes reports, as an info, each subtype, a model below one
// holding a discriminator along ir.Supertypes, that no route of the
// discriminator on its nearest such ancestor names. Each is judged once, by
// the holder a breadth-first walk down from every holder, in ID order,
// reaches it from first, so a chain of discriminators costs one walk. live is
// the run's sorted live types, and facts indexes the same document.
func checkUnroutedSubtypes(chains *aliasChains, live []ir.TypeID, facts *irfacts.DocumentFacts, read *routeReads) []ir.Diagnostic {
	walk := &read.walk
	walk.start(len(live))
	for vertex, id := range live {
		walk.holds[vertex] = discriminatorOfModel(chains.types[id]) != nil
	}
	if !slices.Contains(walk.holds, true) {
		return nil
	}
	walk.down(facts, live)
	walk.markRouted(chains.types, live)
	walk.markRoutedBelow()
	var diags []ir.Diagnostic
	for vertex, arrived := range walk.arrivals {
		switch {
		case !arrived.reached || walk.routed[vertex]:
		case walk.below[vertex]:
			diags = append(diags, routedThroughSubtypes(live[arrived.nearest], live[vertex]))
		default:
			diags = append(diags, unroutedVariant("model", live[arrived.nearest], "subtype", live[vertex]))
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

// start readies the walk for count vertices, none reached.
func (walk *hierarchyWalk) start(count int) {
	walk.holds = filled(walk.holds, count, false)
	walk.routed = filled(walk.routed, count, false)
	walk.below = filled(walk.below, count, false)
	walk.arrivals = filled(walk.arrivals, count, arrival{})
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
// vertex reached hands its nearest holder on to its own children, but a
// holder, whose children are its own. No holder is its own nearest, so a
// cycle back to one ends there. Each vertex is reached once.
func (walk *hierarchyWalk) down(facts *irfacts.DocumentFacts, live []ir.TypeID) {
	for vertex, holds := range walk.holds {
		if holds {
			walk.reach(facts, live, int32(vertex), int32(vertex))
		}
	}
	// order grows as the walk reaches more, so it is read as a queue.
	for head := 0; head < len(walk.order); {
		vertex := walk.order[head]
		head++
		if !walk.holds[vertex] {
			walk.reach(facts, live, vertex, walk.arrivals[vertex].nearest)
		}
	}
}

// reach records each direct subtype of parent the walk has not reached, but
// holder itself, as reached through parent, holder the nearest above it. A
// direct subtype is a declared model, so a live vertex.
func (walk *hierarchyWalk) reach(facts *irfacts.DocumentFacts, live []ir.TypeID, parent, holder int32) {
	for _, subtype := range facts.DirectSubtypes(live[parent]) {
		found, _ := slices.BinarySearch(live, subtype)
		child := int32(found)
		if child == holder || walk.arrivals[child].reached {
			continue
		}
		walk.arrivals[child] = arrival{nearest: holder, through: parent, reached: true}
		walk.order = append(walk.order, child)
	}
}

// markRouted marks each vertex the walk reached that a route of its nearest
// holder's discriminator names: a Mapping entry, a decode-only route or its
// Default.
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
	if arrived := walk.arrivals[vertex]; arrived.reached && arrived.nearest == holder {
		walk.routed[vertex] = true
	}
}

// markRoutedBelow marks each vertex the walk reached another through, below
// the same holder, where that other is routed or itself so marked. It reads
// the vertices in reverse of the order reached, so each is read after every
// vertex reached through it.
func (walk *hierarchyWalk) markRoutedBelow() {
	for _, vertex := range slices.Backward(walk.order) {
		arrived := walk.arrivals[vertex]
		if arrived.through != arrived.nearest && (walk.routed[vertex] || walk.below[vertex]) {
			walk.below[arrived.through] = true
		}
	}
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
func routedThroughSubtypes(id, subtype ir.TypeID) ir.Diagnostic {
	return diag(ir.SeverityInfo, "pass/discriminator-unrouted-variant",
		fmt.Sprintf("discriminator on model %s routes no tag to its subtype %s itself, which routes only through "+
			"its subtypes: no mapping entry, decode-only route or default names it, so a decoder reaches it only "+
			"as one of them or by recognizing it", id, subtype),
		string(id))
}

// unroutedVariant reports that the discriminator on the holder at id, a
// union or model, routes no tag to its part target, a variant or subtype.
func unroutedVariant(holder string, id ir.TypeID, part string, target ir.TypeID) ir.Diagnostic {
	return diag(ir.SeverityInfo, "pass/discriminator-unrouted-variant",
		fmt.Sprintf("discriminator on %s %s routes no tag to its %s %s: no mapping entry, decode-only route "+
			"or default names it, so a decoder reaches it only by recognizing it", holder, id, part, target),
		string(id))
}

// admitsNullAlone reports whether ref admits null and nothing else: a
// nullable reference to a closed Enum with no member, read through its alias
// scalars, which is how the IR spells such a position
// (docs/ir/enums.md#the-empty-enum).
func admitsNullAlone(chains *aliasChains, ref ir.TypeRef) bool {
	if !ref.Nullable {
		return false
	}
	enum, isEnum := chains.types[chains.end(ref.Target)].(*ir.Enum)
	return isEnum && enum != nil && enum.Closed && len(enum.Members) == 0
}
