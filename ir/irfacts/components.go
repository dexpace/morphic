// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/stronglyconnected"
)

// Recursive reports whether a value of exactly the type id names can hold, at
// any depth, a value of the same shape (docs/ir/derived-facts.md): its shape
// lies on a cycle of the type graph. A reference to a polymorphic model counts
// every subtype it may hold, so a subtype holding its own polymorphic base is
// recursive, while a subtype that only composes its base is not. A type the
// document does not declare is not recursive.
func (x *DocumentFacts) Recursive(id ir.TypeID) bool {
	return x.componentIndex().recursive[id]
}

// Component returns the sorted types whose shapes share a strongly connected
// component of the type graph with id's, as a slice the caller owns: id alone
// when no other type's shape lies on a cycle with it. It is nil when id is not
// in the document.
func (x *DocumentFacts) Component(id ir.TypeID) []ir.TypeID {
	return slices.Clone(x.componentIndex().of[id])
}

// components holds the strongly connected components of a type graph, read per
// type through its shape.
type components struct {
	of        map[ir.TypeID][]ir.TypeID // the sorted types sharing each declared type's component
	recursive map[ir.TypeID]bool        // types whose shape lies on a cycle
}

// newComponents condenses typeGraphValue. A shape lies on a cycle when its
// component has another vertex, or it has an edge to itself.
func newComponents(typeGraphValue *typeGraph) *components {
	componentsValue := &components{of: make(map[ir.TypeID][]ir.TypeID, len(typeGraphValue.ids)), recursive: map[ir.TypeID]bool{}}
	for _, vertices := range stronglyconnected.Components(typeGraphValue.next) {
		var shapes []int
		for _, v := range vertices {
			if v%2 == 0 {
				shapes = append(shapes, v)
			}
		}
		slices.Sort(shapes) // shape order is ID order.
		members := make([]ir.TypeID, len(shapes))
		for k, v := range shapes {
			members[k] = typeGraphValue.typeOf(v)
		}
		for k, v := range shapes {
			componentsValue.of[members[k]] = members
			if len(vertices) > 1 || typeGraphValue.loops[v] {
				componentsValue.recursive[members[k]] = true
			}
		}
	}
	return componentsValue
}
