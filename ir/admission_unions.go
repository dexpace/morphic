// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// unionEdges returns the edges to the variants of union, the node at id, read
// once for the reader's life: each variant's reference, what it keeps beside
// it, and what the model its alias chain ends on requires (requiredBy).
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
// requires, where that model has no edges of its own, no unflattened
// composition entry: an object lacking a member it requires is refused there
// whatever else holds. A model composing nothing is returned alone, its
// members read at each judgment (lacksOwnRequired) rather than flattened, and
// any other model's flattening lists them. Only an alias scalar is read
// through its chain. Both are nil for any other type and for a model
// requiring none.
func (reader *ValueAdmissionReader) requiredBy(target TypeID) (requires []string, alone *Model) {
	end := target
	typeDef, held := reader.node(target)
	if _, alias := typeDef.(*Scalar); alias {
		if _, read := reader.chains.AnswerFor(target); !read {
			return nil, nil
		}
		end, _ = reader.aliasChains.End(target)
		typeDef, held = reader.node(end)
	}
	model, isModel := typeDef.(*Model)
	if !held || !isModel || model == nil {
		return nil, nil
	}
	if len(ComposedOf(model)) == 0 {
		return nil, model
	}
	facts := reader.modelFactsOf(end)
	if len(facts.flat.Unflattened) > 0 {
		return nil, nil
	}
	return facts.required, nil
}

// lacksOwnRequired reports whether an object, whose members are members, lacks
// a member a model composing nothing requires, as its flattening reads them
// (modelFacts.required): a property a declaration of it requires, or a name
// its Requires lists.
func lacksOwnRequired(model *Model, members *objectMembers) bool {
	for i := range model.Properties {
		if model.Properties[i].Required && !members.holds(model.Properties[i].EffectiveWireName()) {
			return true
		}
	}
	return slices.ContainsFunc(model.Requires, func(name string) bool { return !members.holds(name) })
}
