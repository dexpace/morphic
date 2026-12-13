// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// unionEdges returns the edges to the variants of union, the node at id, read
// once for the reader's life.
func (reader *ValueAdmissionReader) unionEdges(id TypeID, union *Union) []admissionEdge {
	if edges, read := reader.unions[id]; read {
		return edges
	}
	edges := make([]admissionEdge, len(union.Variants))
	for i := range union.Variants {
		variant := &union.Variants[i]
		edges[i] = admissionEdge{ref: variant.Type, unmodeled: variant.Unmodeled}
		edges[i].requires, edges[i].alone = reader.requiredBy(variant.Type.Target)
	}
	reader.unions[id] = edges
	return edges
}

// requiredBy returns what the model the alias chain from target ends on
// requires, where that model has no unflattened composition entry, so an
// object lacking a member it requires is refused there whatever else holds.
// A model composing nothing is returned alone, read at each judgment
// (lacksOwnRequired) rather than flattened. Both are nil otherwise.
func (reader *ValueAdmissionReader) requiredBy(target TypeID) (requires *factNode[string], alone *Model) {
	end := target
	typeDef := reader.read(target)
	if _, alias := typeDef.(*Scalar); alias {
		if _, read := reader.chains.ValueFor(target); !read {
			return nil, nil
		}
		end, _ = reader.aliasChains.End(target)
		typeDef = reader.read(end)
	}
	model, isModel := typeDef.(*Model)
	if !isModel {
		return nil, nil
	}
	if len(ComposedOf(model)) == 0 {
		return nil, model
	}
	flattening := reader.modelFlatteningFactsOf(end)
	if flattening.unflattened != nil {
		return nil, nil
	}
	return flattening.required, nil
}

// lacksOwnRequired reports whether an object, whose members are members, lacks
// a member a model composing nothing requires, read as its flattening reads
// them (modelFlatteningFacts.required).
func lacksOwnRequired(model *Model, members *objectMembers) bool {
	for i := range model.Properties {
		if model.Properties[i].Required && !members.holds(model.Properties[i].EffectiveWireName()) {
			return true
		}
	}
	return slices.ContainsFunc(model.Requires, func(name string) bool { return !members.holds(name) })
}
