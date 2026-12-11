// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// chainSizes are the lengths a cost row reads a chain at: each past the 64
// hops a walk once stopped at, and doubling, so the marginal growth shows a
// quadratic term apart from what every size spends alike.
var chainSizes = [3]int{100, 200, 400}

// assertMarginalGrowth holds three counts taken at n, 2n and 4n to linear
// growth: the third step adds at most two and a half times what the second
// does, where a linear count adds twice and a quadratic one four times.
func assertMarginalGrowth(t *testing.T, counts [3]int, what string) {
	t.Helper()
	require.Less(t, counts[0], counts[1], "%s grows with the chain: %v", what, counts)
	assert.LessOrEqual(t, float64(counts[2]-counts[1]), 2.5*float64(counts[1]-counts[0]),
		"%s at %v: %v", what, chainSizes, counts)
}

// manyUsesOfOneChain is aliasChain(n) with n uses of its head: an alias over
// each node, as the fields of many models typed by one chain read it.
func manyUsesOfOneChain(count int) ir.TypeRegistry {
	types := aliasChain(count)
	for i := range count {
		use := ir.TypeID(fmt.Sprintf("type/use%d", i))
		types[use] = irtest.ScalarOf(use, aliasAbove(i))
	}
	return types
}

// countingDepthStep computes chain depth while counting FromNext evaluations.
type countingDepthStep struct {
	steps *int
}

// AtEnd returns depth 0 at a chain end.
func (countingDepthStep) AtEnd(ir.TypeID, ir.TypeDef) int { return 0 }

// FromNext increments the step counter and returns next + 1.
func (step countingDepthStep) FromNext(_ *ir.Scalar, next int) int {
	*step.steps++
	return next + 1
}

// TestAliasChainIndex_ReadsGrowLinearlyInTheAliasesAsked pins the index's cost:
// asking every use of one chain its end, its depth and the node above its end
// reads each alias a bounded number of times, so the reads grow linearly where
// a walk per question would read n²/2.
func TestAliasChainIndex_ReadsGrowLinearlyInTheAliasesAsked(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range chainSizes {
		index := ir.NewAliasChainIndex(countingLookupOf(manyUsesOfOneChain(n), &reads[k]))
		for i := range n {
			use := ir.TypeID(fmt.Sprintf("type/use%d", i))
			end, _ := index.End(use)
			require.Equal(t, integerID, end)
			depth, acyclic := index.Depth(use)
			require.True(t, acyclic)
			far, ok := index.Ancestor(use, depth-1)
			require.True(t, ok)
			require.Equal(t, aliasAbove(0), far, "use%d reaches the far alias", i)
		}
	}
	assertMarginalGrowth(t, reads, "the lookups")
}

// TestAliasChainValues_ReadsGrowLinearlyInTheAliasesAsked pins the memo's
// cost: a value for every use of one chain steps each alias once and reads a
// bounded number of nodes per alias.
func TestAliasChainValues_ReadsGrowLinearlyInTheAliasesAsked(t *testing.T) {
	t.Parallel()
	var reads, steps [3]int
	for k, n := range chainSizes {
		index := ir.NewAliasChainIndex(countingLookupOf(manyUsesOfOneChain(n), &reads[k]))
		values := ir.NewAliasChainValues[int](index, countingDepthStep{steps: &steps[k]})
		for i := range n {
			depth, ok := values.ValueFor(ir.TypeID(fmt.Sprintf("type/use%d", i)))
			require.True(t, ok)
			require.Equal(t, i+2, depth)
		}
		assert.Equal(t, 2*n, steps[k], "each of the %d aliases steps once", 2*n)
	}
	assertMarginalGrowth(t, reads, "the lookups")
}
