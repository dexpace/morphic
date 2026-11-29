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
// each link, as the fields of many models typed by one chain read it.
func manyUsesOfOneChain(n int) ir.TypeRegistry {
	types := aliasChain(n)
	for i := range n {
		use := ir.TypeID(fmt.Sprintf("type/use%d", i))
		types[use] = irtest.ScalarOf(use, linkAt(i))
	}
	return types
}

// TestAliasChainIndex_ReadsGrowLinearlyInTheAliasesAsked pins the index's
// cost: asking every use of one chain its end, whether it reaches the far
// alias, and the link it shares with the head reads each alias a bounded
// number of times, so the reads grow linearly where a walk per question would
// read n²/2.
func TestAliasChainIndex_ReadsGrowLinearlyInTheAliasesAsked(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range chainSizes {
		index := ir.NewAliasChainIndex(countingLookupOf(manyUsesOfOneChain(n), &reads[k]))
		for i := range n {
			use := ir.TypeID(fmt.Sprintf("type/use%d", i))
			end, _, _ := index.ChainEnd(use)
			require.Equal(t, integerID, end)
			require.True(t, index.ChainReaches(use, linkAt(0)))
			_, shared := index.NearestSharedLink(use, linkAt(n-1))
			require.True(t, shared, "use%d shares a link with the head", i)
		}
	}
	assertMarginalGrowth(t, reads, "the lookups")
}

// TestAliasChainAnswers_ReadsGrowLinearlyInTheAliasesAsked pins the memo's
// cost: an answer for every use of one chain steps each alias once and reads
// a bounded number of nodes per alias.
func TestAliasChainAnswers_ReadsGrowLinearlyInTheAliasesAsked(t *testing.T) {
	t.Parallel()
	var reads, steps [3]int
	for k, n := range chainSizes {
		index := ir.NewAliasChainIndex(countingLookupOf(manyUsesOfOneChain(n), &reads[k]))
		answers := ir.NewAliasChainAnswers(index,
			func(ir.TypeID, ir.TypeDef) int { return 0 },
			func(_ *ir.Scalar, next int) int { steps[k]++; return next + 1 })
		for i := range n {
			depth, ok := answers.AnswerFor(ir.TypeID(fmt.Sprintf("type/use%d", i)))
			require.True(t, ok)
			require.Equal(t, i+2, depth)
		}
		assert.Equal(t, 2*n, steps[k], "each of the %d aliases steps once", 2*n)
	}
	assertMarginalGrowth(t, reads, "the lookups")
}

// TestAliasChainSegmentJoins_JoinsGrowAsTheLogarithmPerQuestion pins the
// range's cost: the join between every use of one chain and the chain's far
// alias, as view reads one per field, summarizes each alias once and joins
// O(log n) summaries per question, where joining link by link is quadratic.
func TestAliasChainSegmentJoins_JoinsGrowAsTheLogarithmPerQuestion(t *testing.T) {
	t.Parallel()
	var reads, summaries, joined [3]int
	for k, n := range chainSizes {
		index := ir.NewAliasChainIndex(countingLookupOf(manyUsesOfOneChain(n), &reads[k]))
		joins := ir.NewAliasChainSegmentJoins(index,
			func(*ir.Scalar) int { summaries[k]++; return 1 },
			func(near, far int) int { joined[k]++; return near + far })
		for i := range n {
			count, ok := joins.JoinBetween(ir.TypeID(fmt.Sprintf("type/use%d", i)), integerID)
			require.True(t, ok)
			require.Equal(t, i+2, count, "the use and every alias below it")
		}
		assert.LessOrEqual(t, summaries[k], 2*n, "each of the %d aliases is summarized once", 2*n)
	}
	assertMarginalGrowth(t, reads, "the lookups")
	assertMarginalGrowth(t, joined, "the joins")
}

// TestAliasChainSegmentJoins_AChainOfDistinctPatternsKeepsOneSummary pins a
// chain each alias of which writes its own pattern: its join reads linearly
// and its summary lists one conflicting keyword at every length.
func TestAliasChainSegmentJoins_AChainOfDistinctPatternsKeepsOneSummary(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range chainSizes {
		types := manyUsesOfOneChain(n)
		for i := range n {
			scalar, ok := types[linkAt(i)].(*ir.Scalar)
			require.True(t, ok)
			scalar.Constraints = &ir.Constraints{Pattern: fmt.Sprintf("^p%d", i)}
		}
		joins := ir.NewAliasChainSegmentJoins(ir.NewAliasChainIndex(countingLookupOf(types, &reads[k])),
			func(scalar *ir.Scalar) ir.ConstraintIntersection {
				return ir.ConstraintIntersectionOf(scalar.Constraints)
			},
			ir.ConstraintIntersection.Intersect)
		for i := range n {
			joined, ok := joins.JoinBetween(ir.TypeID(fmt.Sprintf("type/use%d", i)), integerID)
			require.True(t, ok)
			if i == 0 {
				require.Empty(t, joined.ConflictingKeywords(), "use0 reads one pattern")
				continue
			}
			require.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, joined.ConflictingKeywords(),
				"use%d at %d links", i, n)
		}
	}
	assertMarginalGrowth(t, reads, "the lookups")
}
