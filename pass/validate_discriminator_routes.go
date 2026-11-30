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
// for the run: the targets its routes reach, and, made at the first model
// holding a discriminator, the index of the hierarchy and the walk below a
// base.
type routeReads struct {
	routed  scratchstate.Map[ir.TypeID, bool]
	index   *subtypeIndex
	pending []int32
	below   []int32
	walked  visits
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

// checkUnroutedSubtypes reports, as an info, each subtype of model, a model
// below it along ir.Supertypes, that no route of its discriminator reaches: no
// Mapping entry, decode-only route or Default names it. live is the run's
// sorted live types, which the hierarchy's index numbers, and base is model's
// place among them.
func checkUnroutedSubtypes(doc *ir.Document, live []ir.TypeID, base int, model *ir.Model, read *routeReads) []ir.Diagnostic {
	if model.Discriminator == nil {
		return nil
	}
	if read.index == nil {
		read.index = newSubtypeIndex(doc.Types, live)
	}
	var diags []ir.Diagnostic
	routed := read.routedBy(model.Discriminator)
	for _, subtype := range read.subtypesOf(int32(base), len(live)) {
		if id := live[subtype]; !routed[id] {
			diags = append(diags, unroutedVariant("model", model.ID, "subtype", id))
		}
	}
	return diags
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

// subtypesOf returns the vertices below base along its children, in sorted
// order, base itself left out where a cycle leads back, of the index's
// vertices, which number the run's live types. The walk visits each vertex
// once.
func (read *routeReads) subtypesOf(base int32, vertices int) []int32 {
	read.walked.start(vertices)
	read.below, read.pending = read.below[:0], append(read.pending[:0], base)
	for len(read.pending) > 0 {
		vertex := read.pending[len(read.pending)-1]
		read.pending = read.pending[:len(read.pending)-1]
		for _, child := range read.index.childrenOf(vertex) {
			if !read.walked.first(int(child)) {
				continue
			}
			read.pending = append(read.pending, child)
			if child != base {
				read.below = append(read.below, child)
			}
		}
	}
	slices.Sort(read.below)
	return read.below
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
