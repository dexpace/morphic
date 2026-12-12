// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "github.com/dexpace/morphic/stronglyconnected"

// PropertyCountBounds reads the property counts an instance of a model is held
// to (docs/ir/models.md#the-flattening): the intersection of the MinProperties
// and MaxProperties of the model, of every model it composes ([ComposedOf]) at
// any distance, and of alias scalars reaching them. It reads each strongly
// connected component of the composition once, so reading every model of a
// registry costs time linear in its models and entries. A nil or zero value,
// or one built with a nil lookup, finds no models. It is not safe for
// concurrent use.
type PropertyCountBounds struct {
	components *countedComponents
	search     *stronglyconnected.Search[frame]
}

// countedComponents is what a [PropertyCountBounds] has read of the
// composition: its components, closed by the search it visits.
type countedComponents struct {
	lookup       TypeLookup
	aliases      *AliasChainIndex
	scalarCounts *AliasChainValues[ConstraintIntersection]
	// of holds, for each model whose component has closed, that component's
	// place in intersections and in agreed.
	of map[TypeID]int
	// intersections holds each closed component's intersection, and agreed what
	// it holds an instance to (ConstraintIntersection.AgreedConstraints): nil
	// where no model or composed alias chain it brings writes a count.
	intersections []ConstraintIntersection
	agreed        []*Constraints
}

// scalarPropertyCountsStep intersects MinProperties and MaxProperties along
// alias scalars without inspecting the chain end, preventing re-entrancy when
// a model composes itself through an alias scalar.
type scalarPropertyCountsStep struct{}

// AtEnd returns the zero intersection so chain ends contribute only through
// component closure.
func (scalarPropertyCountsStep) AtEnd(TypeID, TypeDef) ConstraintIntersection {
	return ConstraintIntersection{}
}

// FromNext intersects scalar's property-count bounds onto next.
func (scalarPropertyCountsStep) FromNext(scalar *Scalar, next ConstraintIntersection) ConstraintIntersection {
	return propertyCountsOnly(scalar.Constraints).Intersect(next)
}

// propertyCountsOnly returns constraints' MinProperties and MaxProperties as an
// intersection, or the zero intersection when neither is set.
func propertyCountsOnly(constraints *Constraints) ConstraintIntersection {
	if constraints == nil || (constraints.MinProperties == nil && constraints.MaxProperties == nil) {
		return ConstraintIntersection{}
	}
	return ConstraintIntersectionOf(&Constraints{
		MinProperties: constraints.MinProperties,
		MaxProperties: constraints.MaxProperties,
	})
}

// NewPropertyCountBounds returns a reader of the models lookup finds, reading
// each reference through aliases, an index over the same types. A nil aliases
// builds one over lookup, and a nil lookup yields a reader that finds no
// models. It reads nothing until asked.
func NewPropertyCountBounds(lookup TypeLookup, aliases *AliasChainIndex) *PropertyCountBounds {
	if lookup == nil {
		return &PropertyCountBounds{}
	}
	if aliases == nil {
		aliases = NewAliasChainIndex(lookup)
	}
	components := &countedComponents{
		lookup:       lookup,
		aliases:      aliases,
		scalarCounts: NewAliasChainValues[ConstraintIntersection](aliases, scalarPropertyCountsStep{}),
		of:           map[TypeID]int{},
	}
	return &PropertyCountBounds{components: components, search: stronglyconnected.NewSearch[frame](components)}
}

// Of returns the property counts an instance of the model root names is held
// to, root read through alias scalars: nil where root names no model, or no
// model or alias chain its composition brings writes a count. For a shape
// [NarrowedShapes] lists, over is its Over, and the counts intersect too those
// of each variant reaching a model and of every model it composes. A union, or
// another type an entry names that reaches no model, intersects none. A caller
// writes nothing to the value returned, which later calls share.
func (bounds *PropertyCountBounds) Of(root TypeID, over ...TypeID) *Constraints {
	if bounds == nil || bounds.components == nil {
		return nil
	}
	component, scalarCounts, isModel := bounds.componentOf(root)
	if !isModel {
		return nil
	}
	if scalarCounts.constraints == nil && len(over) == 0 {
		return bounds.components.agreed[component]
	}
	intersection := bounds.components.intersections[component].Intersect(scalarCounts)
	for _, variant := range over {
		if variantComponent, variantScalarCounts, variantIsModel := bounds.componentOf(variant); variantIsModel {
			intersection = intersection.Intersect(bounds.components.intersections[variantComponent]).Intersect(variantScalarCounts)
			continue
		}
		intersection = intersection.Intersect(bounds.components.mapCountsAt(variant))
	}
	return intersection.AgreedConstraints()
}

// componentOf returns the place of the component of the model id names, read
// through alias scalars, any property counts declared on alias scalars from id
// to that model, searching the composition from it where no search has met it,
// and false where it names no model.
func (bounds *PropertyCountBounds) componentOf(id TypeID) (int, ConstraintIntersection, bool) {
	if component, closed := bounds.components.of[id]; closed {
		return component, ConstraintIntersection{}, true
	}
	model, isModel := bounds.components.modelAt(id)
	if !isModel {
		return 0, ConstraintIntersection{}, false
	}
	var scalarCounts ConstraintIntersection
	if id != model.id {
		scalarCounts, _ = bounds.components.scalarCounts.ValueFor(id)
	}
	// An alias whose target model closed under an earlier query misses the
	// direct cache check above and hits here.
	if component, closed := bounds.components.of[model.id]; closed {
		return component, scalarCounts, true
	}
	bounds.search.From(model)
	return bounds.components.of[model.id], scalarCounts, true
}

// modelAt returns the model target names, read through alias scalars, and
// false where it names none: a cyclic chain ends at a scalar.
func (components *countedComponents) modelAt(target TypeID) (frame, bool) {
	end, _ := components.aliases.End(target)
	typeDef, _ := components.lookup(end)
	model, isModel := typeDef.(*Model)
	if !isModel || model == nil {
		return frame{}, false
	}
	return frame{id: end, model: model}, true
}

// mapCountsAt returns the property counts of the MapT target names, read
// through alias scalars, intersected with any counts declared on those alias
// scalars, or the zero intersection where target names no MapT.
func (components *countedComponents) mapCountsAt(target TypeID) ConstraintIntersection {
	end, _ := components.aliases.End(target)
	typeDef, _ := components.lookup(end)
	mapType, isMap := typeDef.(*MapT)
	if !isMap || mapType == nil {
		return ConstraintIntersection{}
	}
	intersection := propertyCountsOnly(mapType.Constraints)
	if target != end {
		scalarCounts, _ := components.scalarCounts.ValueFor(target)
		intersection = intersection.Intersect(scalarCounts)
	}
	return intersection
}

// Edge returns the model from's part at index names, read through alias
// scalars, which the search follows, a part naming no model leading to none,
// and false past from's last part.
func (components *countedComponents) Edge(from frame, index int) (to frame, follow, more bool) {
	target, more := composedPart(from.model, index)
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
// write, the counts on alias scalars leading to any composed model or map, the
// counts of any composed map, and the intersection of each component a part of
// theirs names, which has closed before it, the component's own aside.
func (components *countedComponents) CloseComponent(members []frame) {
	component := len(components.intersections)
	for _, member := range members {
		components.of[member.id] = component
	}
	var intersection ConstraintIntersection
	for _, member := range members {
		intersection = intersection.Intersect(propertyCountsOnly(member.model.Constraints))
		for index := range len(member.model.Mixins) + 1 {
			target, more := composedPart(member.model, index)
			if !more {
				break
			}
			reached, isModel := components.modelAt(target)
			if !isModel {
				intersection = intersection.Intersect(components.mapCountsAt(target))
				continue
			}
			if target != reached.id {
				scalarCounts, _ := components.scalarCounts.ValueFor(target)
				intersection = intersection.Intersect(scalarCounts)
			}
			if other, closed := components.of[reached.id]; closed && other != component {
				intersection = intersection.Intersect(components.intersections[other])
			}
		}
	}
	components.intersections = append(components.intersections, intersection)
	components.agreed = append(components.agreed, intersection.AgreedConstraints())
}
