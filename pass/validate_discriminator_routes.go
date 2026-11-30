// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// routeReads is what the route checks read every discriminator through, kept
// for the run: the targets a union's routes reach, and, made at the first
// model holding a discriminator, the index of the hierarchy and the walk down
// it.
type routeReads struct {
	routed scratchstate.Map[ir.TypeID, bool]
	index  *subtypeIndex
	walk   hierarchyWalk
}

// hierarchyWalk is the breadth-first walk down a run's hierarchy from every
// model holding a discriminator, over the index's vertices: whether each
// holds one, and for each vertex the walk reaches, the nearest holder above
// it, the parent it was reached through, whether that holder's discriminator
// routes it, and whether it routes a vertex reached through it below the same
// holder, with the vertices in the order reached.
type hierarchyWalk struct {
	holds   []bool
	nearest []int32
	through []int32
	routed  []bool
	below   []bool
	order   []int32
}

// checkUnroutedVariants reports, as an info, each variant of union no route
// of its discriminator reaches: no Mapping entry, decode-only route or Default
// names its type, nor does the name an empty Mapping routes it by
// (ir.VariantNameRoute), which a type with no name lacks
// (docs/ir/models.md#discriminator). A decoder reaches such a variant only by
// recognizing it. A variant admitting null alone carries no tag, and is left
// alone.
func checkUnroutedVariants(doc *ir.Document, union *ir.Union, read *routeReads) []ir.Diagnostic {
	if union.Discriminator == nil {
		return nil
	}
	var diags []ir.Diagnostic
	routed := read.routedBy(union.Discriminator)
	for _, variant := range union.Variants {
		target := variant.Type.Target
		if routed[target] || admitsNullAlone(doc.Types, variant.Type) {
			continue
		}
		routed[target] = true // a type two variants name is reported once
		if _, byName := ir.VariantNameRoute(union, doc.Types[target]); !byName {
			diags = append(diags, unroutedVariant("union", union.ID, "variant", target))
		}
	}
	return diags
}

// checkUnroutedSubtypes reports, as an info, each subtype, a model below one
// holding a discriminator along ir.Supertypes, that no route of the
// discriminator on its nearest such ancestor reaches: no Mapping entry,
// decode-only route or Default of it names the subtype. Each is judged once,
// by the holder a breadth-first walk down from every holder, in ID order,
// reaches it from first, so a chain of discriminators costs one walk. One
// whose holder routes a model reached through it is worded as routing only
// through its subtypes. live is the run's sorted live types.
func checkUnroutedSubtypes(doc *ir.Document, live []ir.TypeID, read *routeReads) []ir.Diagnostic {
	walk := &read.walk
	walk.start(len(live))
	for vertex, id := range live {
		walk.holds[vertex] = discriminatorOfModel(doc.Types[id]) != nil
	}
	if !slices.Contains(walk.holds, true) {
		return nil
	}
	if read.index == nil {
		read.index = newSubtypeIndex(doc.Types, live)
	}
	walk.down(read.index)
	walk.markRouted(doc.Types, live)
	walk.markRoutedBelow()
	var diags []ir.Diagnostic
	for vertex, holder := range walk.nearest {
		switch {
		case holder < 0 || walk.routed[vertex]:
		case walk.below[vertex]:
			diags = append(diags, routedThroughSubtypes(live[holder], live[vertex]))
		default:
			diags = append(diags, unroutedVariant("model", live[holder], "subtype", live[vertex]))
		}
	}
	return diags
}

// discriminatorOfModel returns the discriminator td holds where it is a
// model, nil where it holds none or is no model.
func discriminatorOfModel(td ir.TypeDef) *ir.Discriminator {
	if model, isModel := td.(*ir.Model); isModel && model != nil {
		return model.Discriminator
	}
	return nil
}

// start readies the walk for a run of n vertices, none reached.
func (walk *hierarchyWalk) start(n int) {
	walk.holds = filled(walk.holds, n, false)
	walk.routed = filled(walk.routed, n, false)
	walk.below = filled(walk.below, n, false)
	walk.nearest = filled(walk.nearest, n, -1)
	walk.through = filled(walk.through, n, -1)
	walk.order = walk.order[:0]
}

// filled returns values holding n copies of value, reusing its array.
func filled[T any](values []T, n int, value T) []T {
	values = slices.Grow(values[:0], n)[:n]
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
func (walk *hierarchyWalk) down(index *subtypeIndex) {
	for vertex, holds := range walk.holds {
		if holds {
			walk.reach(index, int32(vertex), int32(vertex))
		}
	}
	// order grows as the walk reaches more, so it is read as a queue.
	for head := 0; head < len(walk.order); {
		vertex := walk.order[head]
		head++
		if !walk.holds[vertex] {
			walk.reach(index, vertex, walk.nearest[vertex])
		}
	}
}

// reach records each child of parent the walk has not reached, but holder
// itself, as reached through parent, holder the nearest above it.
func (walk *hierarchyWalk) reach(index *subtypeIndex, parent, holder int32) {
	for _, child := range index.childrenOf(parent) {
		if child == holder || walk.nearest[child] >= 0 {
			continue
		}
		walk.nearest[child], walk.through[child] = holder, parent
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
	if vertex, isLive := slices.BinarySearch(live, target); isLive && walk.nearest[vertex] == holder {
		walk.routed[vertex] = true
	}
}

// markRoutedBelow marks each vertex the walk reached another through, below
// the same holder, where that other is routed or itself so marked. It reads
// the vertices in reverse of the order reached, so each is read after every
// vertex reached through it.
func (walk *hierarchyWalk) markRoutedBelow() {
	for _, vertex := range slices.Backward(walk.order) {
		parent := walk.through[vertex]
		if parent != walk.nearest[vertex] && (walk.routed[vertex] || walk.below[vertex]) {
			walk.below[parent] = true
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
func admitsNullAlone(types ir.TypeRegistry, ref ir.TypeRef) bool {
	if !ref.Nullable {
		return false
	}
	enum, isEnum := types[aliasEnd(types, ref.Target)].(*ir.Enum)
	return isEnum && enum != nil && enum.Closed && len(enum.Members) == 0
}

// subtypeIndex numbers a run's live types in sorted order and lists, for each,
// the models naming it among their supertypes, as ir.Supertypes reads them,
// in one list it slices, so a walk below a base allocates nothing.
type subtypeIndex struct {
	// first places the children of vertex v at children[first[v]:first[v+1]].
	first    []int32
	children []int32
}

// supertypeEdge is a live model, child, naming the live type parent among its
// supertypes.
type supertypeEdge struct {
	parent, child int32
}

// newSubtypeIndex indexes the supertype edges of the models among live, the
// sorted live types of types. A supertype a model names that is no live type
// is left out, as no discriminator sits on it.
func newSubtypeIndex(types ir.TypeRegistry, live []ir.TypeID) *subtypeIndex {
	var edges []supertypeEdge
	for child, id := range live {
		model, isModel := types[id].(*ir.Model)
		if !isModel || model == nil {
			continue
		}
		if model.Base != nil {
			edges = appendSupertypeEdge(edges, types, live, model.Base.Target, int32(child))
		}
		for _, conformance := range model.Implements {
			edges = appendSupertypeEdge(edges, types, live, conformance.Target, int32(child))
		}
	}
	slices.SortFunc(edges, func(a, b supertypeEdge) int {
		return cmp.Or(cmp.Compare(a.parent, b.parent), cmp.Compare(a.child, b.child))
	})
	index := &subtypeIndex{first: make([]int32, len(live)+1), children: make([]int32, len(edges))}
	for i, edge := range edges {
		index.first[edge.parent+1]++
		index.children[i] = edge.child
	}
	for vertex := range live {
		index.first[vertex+1] += index.first[vertex]
	}
	return index
}

// appendSupertypeEdge appends the edge from the type target stands for,
// aliasEnd's, to child, where that type is live.
func appendSupertypeEdge(edges []supertypeEdge, types ir.TypeRegistry, live []ir.TypeID, target ir.TypeID, child int32) []supertypeEdge {
	parent, held := slices.BinarySearch(live, aliasEnd(types, target))
	if !held {
		return edges
	}
	return append(edges, supertypeEdge{parent: int32(parent), child: child})
}

// childrenOf returns the models naming the type at vertex among their
// supertypes.
func (index *subtypeIndex) childrenOf(vertex int32) []int32 {
	return index.children[index.first[vertex]:index.first[vertex+1]]
}

// aliasEnd returns the type target stands for, read through at most
// maxAliasHops alias scalars, so a cycle of aliases ends.
func aliasEnd(types ir.TypeRegistry, target ir.TypeID) ir.TypeID {
	for range maxAliasHops {
		base, alias := ir.AliasBase(types, target)
		if !alias {
			return target
		}
		target = base
	}
	return target
}
