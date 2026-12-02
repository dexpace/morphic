// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "github.com/dexpace/morphic/stronglyconnected"

// PropertyCountBounds reads the property counts an instance of a model is held
// to (docs/ir/models.md#the-flattening): the intersection of the MinProperties
// and MaxProperties of the model and of every model it composes along Base and
// Mixins ([ComposedOf]), at any distance, each entry read through alias
// scalars. It reads the composition's strongly connected components as they
// close, each once for its life, every model of one sharing one intersection,
// so reading every model of a registry costs time linear in its models and
// entries. It reads each node as its lookup first finds it, and is not safe for
// concurrent use.
type PropertyCountBounds struct {
	components *countedComponents
	search     *stronglyconnected.Search[frame]
}

// countedComponents is what a [PropertyCountBounds] has read of the
// composition: its components, closed by the search it visits.
type countedComponents struct {
	node    func(TypeID) (TypeDef, bool)
	aliases *AliasChainIndex
	// of holds, for each model whose component has closed, that component's
	// place in intersections and in agreed.
	of map[TypeID]int
	// intersections holds each closed component's intersection, and agreed what
	// it holds an instance to (ConstraintIntersection.AgreedConstraints): nil
	// where no model it brings writes a count.
	intersections []ConstraintIntersection
	agreed        []*Constraints
}

// NewPropertyCountBounds returns a reader of the models node finds, reading
// each reference through aliases, an index over the same types. It has read
// none of them.
func NewPropertyCountBounds(node func(TypeID) (TypeDef, bool), aliases *AliasChainIndex) *PropertyCountBounds {
	components := &countedComponents{node: node, aliases: aliases, of: map[TypeID]int{}}
	return &PropertyCountBounds{components: components, search: stronglyconnected.NewSearch[frame](components)}
}

// Of returns the property counts an instance of the model root names is held
// to, root read through alias scalars: nil where root names no model, or no
// model its composition brings writes a count. For a shape [NarrowedShapes]
// lists, over is its Over, and the counts intersect too those of each variant
// read in a union's place and of every model it composes. A union, or another
// type an entry names that is no model, intersects none. A caller writes
// nothing to the value returned, which later calls share.
func (bounds *PropertyCountBounds) Of(root TypeID, over ...TypeID) *Constraints {
	component, isModel := bounds.componentOf(root)
	if !isModel {
		return nil
	}
	if len(over) == 0 {
		return bounds.components.agreed[component]
	}
	intersection := bounds.components.intersections[component]
	for _, variant := range over {
		if variantComponent, variantIsModel := bounds.componentOf(variant); variantIsModel {
			intersection = intersection.Intersect(bounds.components.intersections[variantComponent])
		}
	}
	return intersection.AgreedConstraints()
}

// componentOf returns the place of the component of the model id names, read
// through alias scalars, searching the composition from it where no search
// has met it, and false where it names no model.
func (bounds *PropertyCountBounds) componentOf(id TypeID) (int, bool) {
	model, isModel := bounds.components.modelAt(id)
	if !isModel {
		return 0, false
	}
	if component, closed := bounds.components.of[model.id]; closed {
		return component, true
	}
	bounds.search.From(model)
	return bounds.components.of[model.id], true
}

// modelAt returns the model target names, read through alias scalars, and
// false where it names none: a cyclic chain ends at a scalar.
func (components *countedComponents) modelAt(target TypeID) (frame, bool) {
	end, _ := components.aliases.End(target)
	typeDef, _ := components.node(end)
	model, isModel := typeDef.(*Model)
	if !isModel || model == nil {
		return frame{}, false
	}
	return frame{id: end, m: model}, true
}

// Edge returns the model from's part at index names, read through alias
// scalars, which the search follows, a part naming no model leading to none,
// and false past from's last part.
func (components *countedComponents) Edge(from frame, index int) (to frame, follow, more bool) {
	target, more := composedPart(from.m, index)
	if !more {
		return frame{}, false, false
	}
	to, follow = components.modelAt(target)
	return to, follow, true
}

// LeaveVertex keeps nothing of a model left: its component is read as it
// closes.
func (*countedComponents) LeaveVertex(frame) {}

// CloseComponent intersects, as a component closes, the counts its models
// write and the intersection of each component a part of theirs names, which
// has closed before it, the component's own aside.
func (components *countedComponents) CloseComponent(members []frame) {
	component := len(components.intersections)
	for _, member := range members {
		components.of[member.id] = component
	}
	var intersection ConstraintIntersection
	for _, member := range members {
		if own := member.m.Constraints; own != nil {
			intersection = intersection.Intersect(ConstraintIntersectionOf(&Constraints{
				MinProperties: own.MinProperties, MaxProperties: own.MaxProperties,
			}))
		}
		for index := range len(member.m.Mixins) + 1 {
			target, more := composedPart(member.m, index)
			if !more {
				break
			}
			reached, isModel := components.modelAt(target)
			if other, closed := components.of[reached.id]; isModel && closed && other != component {
				intersection = intersection.Intersect(components.intersections[other])
			}
		}
	}
	components.intersections = append(components.intersections, intersection)
	components.agreed = append(components.agreed, intersection.AgreedConstraints())
}
