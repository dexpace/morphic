// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// compositionEdges is what a type composes, read here apart from
// ir.ComposedOf so the oracle shares no code with the index: a model's Base and
// Mixins, and an alias scalar's Base. Implements is no edge.
func compositionEdges(typeDef ir.TypeDef) []ir.TypeID {
	var out []ir.TypeID
	switch node := typeDef.(type) {
	case *ir.Model:
		if node == nil {
			return nil
		}
		if node.Base != nil {
			out = append(out, node.Base.Target)
		}
		for _, mixin := range node.Mixins {
			out = append(out, mixin.Target)
		}
	case *ir.Scalar:
		if node != nil && node.Base != nil {
			out = append(out, node.Base.Target)
		}
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return out
}

// composesByWalk is the reference answer: whether a path of one edge or more
// leads from from to to.
func composesByWalk(types ir.TypeRegistry, from, to ir.TypeID) bool {
	seen := map[ir.TypeID]bool{}
	queue := compositionEdges(types[from])
	for len(queue) > 0 {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if next == to {
			return true
		}
		if !seen[next] {
			seen[next] = true
			queue = append(queue, compositionEdges(types[next])...)
		}
	}
	return false
}

// compositionRandom builds a registry of up to thirty types: models naming any
// type, an undeclared ID or an alias as Base, Implements and Mixins; alias
// scalars in chains and cycles; opaque scalars; enums; and one typed nil. It
// returns the document and every declared type ID.
func compositionRandom(rng *rand.Rand) (*ir.Document, []ir.TypeID) {
	n := 1 + rng.IntN(30)
	declared := make([]ir.TypeID, 0, n+1)
	for i := range n {
		declared = append(declared, ir.TypeID(fmt.Sprintf("type/t%02d", i)))
	}
	targets := append(slices.Clone(declared), "type/ghost", "type/nil")
	pick := func() ir.TypeID { return targets[rng.IntN(len(targets))] }
	doc := irtest.DocOf()
	for _, id := range declared {
		switch r := rng.IntN(10); {
		case r < 6:
			model := irtest.ModelOf(id, nil)
			if rng.IntN(2) == 0 {
				model.Base = &ir.TypeRef{Target: pick()}
			}
			for range rng.IntN(2) {
				model.Implements = append(model.Implements, ir.TypeRef{Target: pick()})
			}
			for range rng.IntN(3) {
				model.Mixins = append(model.Mixins, ir.TypeRef{Target: pick()})
			}
			doc.Types[id] = model
		case r < 8:
			doc.Types[id] = irtest.ScalarOf(id, pick())
		case r == 8:
			doc.Types[id] = irtest.ScalarOf(id, "")
		default:
			doc.Types[id] = &ir.Enum{ID: id}
		}
	}
	doc.Types["type/nil"] = (*ir.Model)(nil)
	return doc, append(declared, "type/nil")
}

// TestDocumentFacts_CompositionReachesAsTheReferenceWalkDoes holds the reach
// index to a walk over Base, Mixins and an alias's Base on random registries,
// cycles and dangling references among them: every pair of declared types
// answers alike, a type reaching itself only along a cycle.
func TestDocumentFacts_CompositionReachesAsTheReferenceWalkDoes(t *testing.T) {
	t.Parallel()
	var reached, cyclic int
	for seed := range uint64(300) {
		doc, ids := compositionRandom(rand.New(rand.NewPCG(seed, seed+11)))
		facts := irfacts.New(doc)
		for _, from := range ids {
			for _, to := range ids {
				want := composesByWalk(doc.Types, from, to)
				require.Equal(t, want, facts.CompositionReaches(from, to), "seed %d: CompositionReaches(%q, %q)", seed, from, to)
				if want {
					reached++
				}
				if want && from == to {
					cyclic++
				}
			}
		}
	}
	require.Positive(t, reached, "no random registry composed anything, so this compared nothing")
	require.Positive(t, cyclic, "no random registry held a cycle, so reaching oneself went unasked")
}

// TestDocumentFacts_CompositionReachesNoInterfaceAndNothingOutside pins the
// edges the index reads: an interface a model implements is no part of its
// composition, and an ID the document does not hold reaches nothing.
func TestDocumentFacts_CompositionReachesNoInterfaceAndNothingOutside(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ModelOf("type/m", func(model *ir.Model) {
			model.Implements = irtest.RefsTo("type/i")
			model.Mixins = irtest.RefsTo("type/alias")
		}),
		irtest.ModelOf("type/i", nil),
		irtest.ScalarOf("type/alias", "type/end"),
		irtest.ModelOf("type/end", nil),
	)
	facts := irfacts.New(doc)

	assert.False(t, facts.CompositionReaches("type/m", "type/i"), "an interface is no part")
	assert.True(t, facts.CompositionReaches("type/m", "type/alias"))
	assert.True(t, facts.CompositionReaches("type/m", "type/end"), "through the alias")
	assert.False(t, facts.CompositionReaches("type/end", "type/m"))
	assert.False(t, facts.CompositionReaches("type/m", "type/m"), "no cycle leads back")
	assert.False(t, facts.CompositionReaches("type/ghost", "type/end"), "an ID outside the index")
}

// TestDocumentFacts_CompositionReachesAnyDepth pins that the index keeps no
// walk's cap: a model 1,000 levels above a base and an alias 1,000 links above
// a model each reach the far end, where the walk it replaces stopped at 64.
func TestDocumentFacts_CompositionReachesAnyDepth(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(irtest.ModelOf("type/C0", nil), irtest.ModelOf("type/end", nil))
	for i := 1; i <= 1000; i++ {
		id := ir.TypeID(fmt.Sprintf("type/C%d", i))
		doc.Types[id] = irtest.ModelOf(id, func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/C%d", i-1))}
		})
	}
	below := ir.TypeID("type/end")
	for i := range 1000 {
		id := ir.TypeID(fmt.Sprintf("type/S%d", i))
		doc.Types[id] = irtest.ScalarOf(id, below)
		below = id
	}
	facts := irfacts.New(doc)

	for _, depth := range []int{64, 65, 1000} {
		assert.True(t, facts.CompositionReaches(ir.TypeID(fmt.Sprintf("type/C%d", depth)), "type/C0"), "a hierarchy %d deep", depth)
		assert.True(t, facts.CompositionReaches(ir.TypeID(fmt.Sprintf("type/S%d", depth-1)), "type/end"), "%d aliases", depth)
	}
	assert.False(t, facts.CompositionReaches("type/C0", "type/C1000"))
}

// componentOf indexes each ID by the component holding it.
func componentOf(components [][]ir.TypeID) map[ir.TypeID]int {
	out := map[ir.TypeID]int{}
	for k, component := range components {
		for _, id := range component {
			out[id] = k
		}
	}
	return out
}

// sortedComponents is components with each one's IDs sorted and the
// components sorted by their first ID: the partition, order apart.
func sortedComponents(components [][]ir.TypeID) [][]ir.TypeID {
	out := make([][]ir.TypeID, 0, len(components))
	for _, component := range components {
		out = append(out, slices.Sorted(slices.Values(component)))
	}
	slices.SortFunc(out, slices.Compare[[]ir.TypeID])
	return out
}

// assertCondensationOrder holds components to Tarjan's order: every ID of ids
// in exactly one, and a component after every other one an edge among ids
// leads to.
func assertCondensationOrder(t *testing.T, types ir.TypeRegistry, ids []ir.TypeID, components [][]ir.TypeID, msg string) {
	t.Helper()
	at := componentOf(components)
	var count int
	for _, component := range components {
		count += len(component)
	}
	require.Equal(t, len(ids), count, "%s: each ID in one component", msg)
	for _, id := range ids {
		require.Contains(t, at, id, msg)
		for _, part := range compositionEdges(types[id]) {
			if partAt, among := at[part]; among {
				assert.LessOrEqual(t, partAt, at[id], "%s: %s composes %s, whose component closes first", msg, id, part)
			}
		}
	}
}

// TestCompositionStronglyConnectedComponents_CondensesTheNotedModels pins the
// condensation a settlement takes in order: a two-model cycle is one
// component, a model composing itself one of its own, and each component
// closes after every one it composes, whatever order the IDs are given in.
func TestCompositionStronglyConnectedComponents_CondensesTheNotedModels(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ModelOf("type/A", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/B"} }),
		irtest.ModelOf("type/B", func(model *ir.Model) { model.Mixins = irtest.RefsTo("type/C") }),
		irtest.ModelOf("type/C", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/B"} }),
		irtest.ModelOf("type/D", func(model *ir.Model) { model.Mixins = irtest.RefsTo("type/A", "type/E") }),
		irtest.ModelOf("type/E", nil),
		irtest.ModelOf("type/S", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/S"} }),
	)
	want := [][]ir.TypeID{{"type/A"}, {"type/B", "type/C"}, {"type/D"}, {"type/E"}, {"type/S"}}
	ids := []ir.TypeID{"type/A", "type/B", "type/C", "type/D", "type/E", "type/S"}
	reversed := slices.Clone(ids)
	slices.Reverse(reversed)
	for _, order := range [][]ir.TypeID{ids, reversed} {
		components := irfacts.CompositionStronglyConnectedComponents(doc.Types, order)

		assert.Equal(t, want, sortedComponents(components), "ids %v", order)
		assertCondensationOrder(t, doc.Types, order, components, fmt.Sprintf("ids %v", order))
	}
}

// TestCompositionStronglyConnectedComponents_HoldsToMutualReach holds the
// components to their definition on random registries of models naming one
// another: two IDs share a component exactly where each reaches the other.
func TestCompositionStronglyConnectedComponents_HoldsToMutualReach(t *testing.T) {
	t.Parallel()
	var cycles int
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, seed+13))
		n := 1 + rng.IntN(20)
		ids := make([]ir.TypeID, n)
		for i := range ids {
			ids[i] = ir.TypeID(fmt.Sprintf("type/m%02d", i))
		}
		doc := irtest.DocOf()
		for _, id := range ids {
			doc.Types[id] = irtest.ModelOf(id, func(model *ir.Model) {
				if rng.IntN(3) == 0 {
					model.Base = &ir.TypeRef{Target: ids[rng.IntN(n)]}
				}
				for range rng.IntN(2) {
					model.Mixins = append(model.Mixins, ir.TypeRef{Target: ids[rng.IntN(n)]})
				}
			})
		}

		components := irfacts.CompositionStronglyConnectedComponents(doc.Types, ids)

		assertCondensationOrder(t, doc.Types, ids, components, fmt.Sprintf("seed %d", seed))
		at := componentOf(components)
		for _, a := range ids {
			for _, b := range ids {
				mutual := a == b || (composesByWalk(doc.Types, a, b) && composesByWalk(doc.Types, b, a))
				require.Equal(t, mutual, at[a] == at[b], "seed %d: %s and %s", seed, a, b)
				if mutual && a != b {
					cycles++
				}
			}
		}
	}
	require.Positive(t, cycles, "no random registry held a cycle of two models")
}

// TestCompositionStronglyConnectedComponents_ReadsThroughAliasesAlone pins the
// edges among the IDs given: a model composing another through an alias
// scalar the IDs leave out composes it, as the settlement's own reading of a
// part does, while a model outside the IDs leads nowhere.
func TestCompositionStronglyConnectedComponents_ReadsThroughAliasesAlone(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ModelOf("type/A", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/alias"} }),
		irtest.ScalarOf("type/alias", "type/B"),
		irtest.ModelOf("type/B", func(model *ir.Model) { model.Mixins = irtest.RefsTo("type/A") }),
		irtest.ModelOf("type/C", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/outside"} }),
		irtest.ModelOf("type/outside", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/C"} }),
	)

	components := irfacts.CompositionStronglyConnectedComponents(doc.Types, []ir.TypeID{"type/A", "type/B", "type/C"})

	assert.Equal(t, [][]ir.TypeID{{"type/A", "type/B"}, {"type/C"}}, sortedComponents(components))
}

// TestCompositionStronglyConnectedComponents_CondensesALongCycle pins the
// explicit stack: a cycle of 20,000 models, as long as a document may write,
// is one component, found without exhausting the goroutine stack.
func TestCompositionStronglyConnectedComponents_CondensesALongCycle(t *testing.T) {
	t.Parallel()
	const n = 20_000
	doc := irtest.DocOf()
	ids := make([]ir.TypeID, n)
	for i := range ids {
		ids[i] = ir.TypeID(fmt.Sprintf("type/m%05d", i))
	}
	for i, id := range ids {
		doc.Types[id] = irtest.ModelOf(id, func(model *ir.Model) { model.Base = &ir.TypeRef{Target: ids[(i+1)%n]} })
	}

	components := irfacts.CompositionStronglyConnectedComponents(doc.Types, ids)

	require.Len(t, components, 1)
	assert.Len(t, components[0], n)
}
