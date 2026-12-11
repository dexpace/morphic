// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/stronglyconnected"
)

// TestComponents_CondensesASmallGraph pins one graph's components and their
// order: a two-vertex cycle is one component, a vertex with an edge to itself
// one of its own, each component closes after every one its edges reach, and
// each holds its members in the order the search met them.
func TestComponents_CondensesASmallGraph(t *testing.T) {
	t.Parallel()
	adjacency := [][]int{
		0: {1},
		1: {2},
		2: {1, 3},
		3: {3},
		4: {0, 3},
	}

	assert.Equal(t, [][]int{{3}, {1, 2}, {0}, {4}}, stronglyconnected.Components(adjacency))
}

// TestComponents_CondensesNoGraph pins the empty graph, which has no
// component.
func TestComponents_CondensesNoGraph(t *testing.T) {
	t.Parallel()
	assert.Empty(t, stronglyconnected.Components(nil))
}

// TestComponents_IgnoresOutOfRangeEdges pins edges whose target is negative or
// at least len(adjacency): each leads to nothing while valid edges beside it
// still form components.
func TestComponents_IgnoresOutOfRangeEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		adjacency [][]int
		want      [][]int
	}{
		{
			name: "negative edge target",
			adjacency: [][]int{
				0: {-1, 1},
				1: {-100, 0},
			},
			want: [][]int{{0, 1}},
		},
		{
			name: "edge target equal to len(adjacency)",
			adjacency: [][]int{
				0: {2, 1},
				1: {2},
			},
			want: [][]int{{1}, {0}},
		},
		{
			name: "edge targets below zero and above len(adjacency)",
			adjacency: [][]int{
				0: {-5, 1, 99},
				1: {0, 3, -1},
				2: {3, 2, -2, 10},
			},
			want: [][]int{{0, 1}, {2}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, stronglyconnected.Components(tc.adjacency))
		})
	}
}

// TestComponents_HoldsToMutualReach holds the components to their definition on
// random graphs: two vertices share a component exactly where each reaches the
// other, and a component closes after every other one an edge leads to.
func TestComponents_HoldsToMutualReach(t *testing.T) {
	t.Parallel()
	var shared int
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, seed+7))
		adjacency := randomGraph(rng, 1+rng.IntN(20))

		components := stronglyconnected.Components(adjacency)

		at := componentOf(t, len(adjacency), components)
		reach := closure(adjacency)
		for a := range adjacency {
			for _, b := range adjacency[a] {
				assert.LessOrEqual(t, at[b], at[a], "seed %d: %d leads to %d, whose component closes first", seed, a, b)
			}
			for b := range adjacency {
				mutual := a == b || reach[a][b] && reach[b][a]
				require.Equal(t, mutual, at[a] == at[b], "seed %d: %d and %d", seed, a, b)
				if mutual && a != b {
					shared++
				}
			}
		}
	}
	require.Positive(t, shared, "no random graph held a cycle of two vertices")
}

// TestComponents_CondensesADeepGraph pins the explicit stacks: a cycle and a
// chain each a million vertices long are condensed without exhausting the
// goroutine stack.
func TestComponents_CondensesADeepGraph(t *testing.T) {
	t.Parallel()
	const n = 1_000_000
	cycle, chain := make([][]int, n), make([][]int, n)
	for v := range n {
		cycle[v] = []int{(v + 1) % n}
		if v+1 < n {
			chain[v] = []int{v + 1}
		}
	}

	assert.Len(t, stronglyconnected.Components(cycle), 1, "a cycle is one component")
	assert.Len(t, stronglyconnected.Components(chain), n, "a chain is a component a vertex")
}

// TestComponents_AllocatesPerVertexNotPerComponent holds the components to one
// backing array: a graph of a thousand components costs no more allocations
// than one of the same size holding a single component. It is not run in
// parallel: AllocsPerRun measures the process.
func TestComponents_AllocatesPerVertexNotPerComponent(t *testing.T) {
	const n = 1000
	cycle, singles := make([][]int, n), make([][]int, n)
	for v := range n {
		cycle[v] = []int{(v + 1) % n}
		singles[v] = []int{v}
	}
	one := testing.AllocsPerRun(5, func() { _ = stronglyconnected.Components(cycle) })
	many := testing.AllocsPerRun(5, func() { _ = stronglyconnected.Components(singles) })

	assert.LessOrEqual(t, many, one+16, "a thousand components against one: %v allocations against %v", many, one)
}

// randomGraph returns a graph of n vertices, each with up to three edges to
// vertices rng picks, itself among them.
func randomGraph(rng *rand.Rand, n int) [][]int {
	adjacency := make([][]int, n)
	for v := range adjacency {
		for range rng.IntN(4) {
			adjacency[v] = append(adjacency[v], rng.IntN(n))
		}
	}
	return adjacency
}

// componentOf returns the index of each vertex's component, requiring each of
// the n vertices in exactly one.
func componentOf(t *testing.T, n int, components [][]int) []int {
	t.Helper()
	at := slices.Repeat([]int{-1}, n)
	for c, members := range components {
		for _, v := range members {
			require.Equal(t, -1, at[v], "vertex %d in two components", v)
			at[v] = c
		}
	}
	require.NotContains(t, at, -1, "a vertex in no component")
	return at
}

// closure returns, for each pair of vertices, whether a path of one edge or
// more leads from the first to the second, by Floyd and Warshall's closure.
func closure(adjacency [][]int) [][]bool {
	reach := make([][]bool, len(adjacency))
	for v, out := range adjacency {
		reach[v] = make([]bool, len(adjacency))
		for _, w := range out {
			reach[v][w] = true
		}
	}
	for k := range adjacency {
		for i := range adjacency {
			for j := range adjacency {
				reach[i][j] = reach[i][j] || reach[i][k] && reach[k][j]
			}
		}
	}
	return reach
}
