// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// unionEdges returns the edges to the variants of union, the node at id, read
// once for the reader's life: each variant's reference, what it keeps beside
// it, and the members the model its alias chain ends on requires (requiredBy).
func (reader *ValueAdmissionReader) unionEdges(id TypeID, union *Union) []admissionEdge {
	if edges, read := reader.unions[id]; read {
		return edges
	}
	edges := make([]admissionEdge, len(union.Variants))
	for i := range union.Variants {
		variant := &union.Variants[i]
		edges[i] = admissionEdge{ref: variant.Type, unmodeled: variant.Unmodeled, requires: reader.requiredBy(variant.Type.Target)}
	}
	reader.unions[id] = edges
	return edges
}

// requiredBy returns the members the model the alias chain from target ends
// on requires, where that model has no edges of its own, no unflattened
// composition entry: an object lacking one is refused there whatever else
// holds. It returns nil for any other type and for a model requiring none.
func (reader *ValueAdmissionReader) requiredBy(target TypeID) []string {
	if _, held := reader.chains.AnswerFor(target); !held {
		return nil
	}
	end, _, _ := reader.aliasChains.ChainEnd(target)
	if _, isModel := reader.nodeOf(end).(*Model); !isModel {
		return nil
	}
	facts := reader.modelFactsOf(end)
	if len(facts.flat.Unflattened) > 0 {
		return nil
	}
	return facts.required
}
