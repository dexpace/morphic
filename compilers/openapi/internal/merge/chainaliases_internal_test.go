// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// integerPrimitive is the primitive the chains of these tests end on.
var integerPrimitive = ir.PrimitiveTypeID(ir.PrimitiveInteger)

// TestChainContains_ContainsItsAliasesAlone pins chainContains: what a chain
// contains is a Base target on it, the primitive end among them, the alias
// asked not on its own chain, and a cyclic chain contains nothing.
func TestChainContains_ContainsItsAliasesAlone(t *testing.T) {
	t.Parallel()
	index := ir.NewAliasChainIndex(irtest.AliasChain(200).Lookup)
	for _, tc := range []struct {
		from, to ir.TypeID
		want     bool
	}{
		{irtest.ChainAlias(5), irtest.ChainAlias(4), true},
		{irtest.ChainAlias(5), irtest.ChainAlias(3), true},
		{irtest.ChainAlias(5), irtest.ChainAlias(0), true},
		{irtest.ChainAlias(5), integerPrimitive, true},
		{irtest.ChainAlias(199), irtest.ChainAlias(0), true},
		{irtest.ChainAlias(199), irtest.ChainAlias(198), true},
		{irtest.ChainAlias(5), irtest.ChainAlias(5), false},
		{irtest.ChainAlias(3), irtest.ChainAlias(5), false},
		{irtest.ChainAlias(5), "type/m", false},
		{"type/P", "type/m", true},
		{"type/m", "type/m", false},
		{"type/m", irtest.ChainAlias(0), false},
		{"type/dangling", "type/ghost", true},
		{"type/A", "type/B", false},
		{"type/X", "type/A", false},
		{"type/self", "type/self", false},
		{"type/never", irtest.ChainAlias(0), false},
	} {
		assert.Equal(t, tc.want, chainContains(index, tc.from, tc.to), "%s to %s", tc.from, tc.to)
	}
}

// TestSharedAliasBelow_CountsNoPrimitiveEnd pins the node two chains share
// first below their aliases: I2 for I5 and I3 over I0 and integer, a branch's
// own head where it branches off, a model two scalars name, and none for two
// scalars directly over integer, a type that is no alias, or a cyclic chain.
func TestSharedAliasBelow_CountsNoPrimitiveEnd(t *testing.T) {
	t.Parallel()
	types := irtest.AliasChain(200)
	types["type/branch"] = irtest.ScalarOf("type/branch", irtest.ChainAlias(3))
	types["type/overInteger"] = irtest.ScalarOf("type/overInteger", integerPrimitive)
	index := ir.NewAliasChainIndex(types.Lookup)
	for _, tc := range []struct {
		a, b ir.TypeID
		want ir.TypeID // "" where they share none
	}{
		{irtest.ChainAlias(5), irtest.ChainAlias(3), irtest.ChainAlias(2)},
		{irtest.ChainAlias(3), irtest.ChainAlias(5), irtest.ChainAlias(2)},
		{irtest.ChainAlias(5), irtest.ChainAlias(5), irtest.ChainAlias(4)},
		{irtest.ChainAlias(199), irtest.ChainAlias(1), irtest.ChainAlias(0)},
		{"type/branch", irtest.ChainAlias(5), irtest.ChainAlias(3)},
		{irtest.ChainAlias(5), "type/branch", irtest.ChainAlias(3)},
		{"type/P", "type/Q", "type/m"},
		{irtest.ChainAlias(0), "type/overInteger", ""},
		{irtest.ChainAlias(1), irtest.ChainAlias(0), ""},
		{"type/m", irtest.ChainAlias(5), ""},
		{irtest.ChainAlias(5), "type/m", ""},
		{"type/A", "type/B", ""},
		{"type/X", "type/A", ""},
		{"type/never", irtest.ChainAlias(5), ""},
	} {
		got, shared := sharedAliasBelow(index, types.Lookup, tc.a, tc.b)
		assert.Equal(t, tc.want != "", shared, "%s and %s", tc.a, tc.b)
		assert.Equal(t, tc.want, got, "%s and %s", tc.a, tc.b)
	}
}

// listedSummaries is segment summaries over index that list the aliases they
// cover, nearest first.
func listedSummaries(index *ir.AliasChainIndex, types ir.TypeRegistry) *aliasRunSummaries[[]ir.TypeID] {
	return newAliasRunSummaries(index, types.Lookup,
		func(scalar *ir.Scalar) []ir.TypeID { return []ir.TypeID{scalar.ID} },
		func(near, far []ir.TypeID) []ir.TypeID { return slices.Concat(near, far) })
}

// TestSummaryBetween_CombinesTheAliasesBetweenTwo pins summaryBetween: the
// aliases from the first itself through the one whose Base names the second,
// nearest first, past 64 aliases; none where the second is not on the first's
// chain, the alias itself among them, or the chain is cyclic.
func TestSummaryBetween_CombinesTheAliasesBetweenTwo(t *testing.T) {
	t.Parallel()
	types := irtest.AliasChain(200)
	runSummaries := listedSummaries(ir.NewAliasChainIndex(types.Lookup), types)

	for _, tc := range []struct {
		from, to ir.TypeID
		want     []ir.TypeID
	}{
		{irtest.ChainAlias(5), irtest.ChainAlias(4), []ir.TypeID{irtest.ChainAlias(5)}},
		{irtest.ChainAlias(5), irtest.ChainAlias(3), []ir.TypeID{irtest.ChainAlias(5), irtest.ChainAlias(4)}},
		{irtest.ChainAlias(5), integerPrimitive, []ir.TypeID{
			irtest.ChainAlias(5), irtest.ChainAlias(4), irtest.ChainAlias(3), irtest.ChainAlias(2), irtest.ChainAlias(1), irtest.ChainAlias(0),
		}},
		{"type/P", "type/m", []ir.TypeID{"type/P"}},
	} {
		got, ok := runSummaries.summaryBetween(tc.from, tc.to)
		assert.True(t, ok, "%s to %s", tc.from, tc.to)
		assert.Equal(t, tc.want, got, "%s to %s", tc.from, tc.to)
	}

	deep, ok := runSummaries.summaryBetween(irtest.ChainAlias(199), irtest.ChainAlias(0))
	require.True(t, ok)
	want := make([]ir.TypeID, 0, 199)
	for i := 199; i >= 1; i-- {
		want = append(want, irtest.ChainAlias(i))
	}
	assert.Equal(t, want, deep, "199 aliases, nearest first, whatever jump aliases group them")

	for _, tc := range [][2]ir.TypeID{
		{irtest.ChainAlias(5), irtest.ChainAlias(5)}, {irtest.ChainAlias(3), irtest.ChainAlias(5)}, {irtest.ChainAlias(5), "type/m"},
		{"type/m", irtest.ChainAlias(0)}, {"type/A", "type/B"}, {"type/X", "type/A"}, {"type/self", "type/self"},
	} {
		_, ok := runSummaries.summaryBetween(tc[0], tc[1])
		assert.False(t, ok, "%s to %s", tc[0], tc[1])
	}
}

// patternChain is irtest.AliasChain(count) with every alias writing a pattern
// of its own, the far one a maxLength of 2 beside it.
func patternChain(t *testing.T, count int) ir.TypeRegistry {
	t.Helper()
	types := irtest.AliasChain(count)
	for i := range count {
		scalar := openapitest.RequireKind[*ir.Scalar](t, types[irtest.ChainAlias(i)])
		scalar.Constraints = &ir.Constraints{Pattern: fmt.Sprintf("^p%d", i)}
	}
	far := openapitest.RequireKind[*ir.Scalar](t, types[irtest.ChainAlias(0)])
	far.Constraints.MaxLength = new(int64(2))
	return types
}

// TestSummaryBetween_IntersectsAChainOfDistinctPatternsToOneDisagreement pins
// the bounds intersection view reads over ConstraintIntersection: a chain each
// alias of which writes its own pattern intersects to one disagreeing keyword
// holding the nearest's pattern, beside the bound its far alias writes.
func TestSummaryBetween_IntersectsAChainOfDistinctPatternsToOneDisagreement(t *testing.T) {
	t.Parallel()
	types := patternChain(t, 120)
	runSummaries := newAliasRunSummaries(ir.NewAliasChainIndex(types.Lookup), types.Lookup,
		func(scalar *ir.Scalar) ir.ConstraintIntersection {
			return ir.ConstraintIntersectionOf(scalar.Constraints)
		},
		ir.ConstraintIntersection.Intersect)

	combined, ok := runSummaries.summaryBetween(irtest.ChainAlias(119), integerPrimitive)

	require.True(t, ok)
	assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, combined.ConflictingKeywords())
	constraints := combined.ConstraintsPreferringReceiver()
	require.NotNil(t, constraints)
	assert.Equal(t, "^p119", constraints.Pattern, "the nearest alias's")
	assert.Equal(t, new(int64(2)), constraints.MaxLength, "the far alias's bound combines beside")
}

// TestSummaryBetween_CombinationsGrowAsTheLogarithmPerQuestion pins the
// combinations' cost: the combination between every use of one chain and the
// chain's far alias, as view reads one per field, and the node each shares
// with the head, summarize each alias once and combine O(log n) summaries per
// question, where combining alias by alias is quadratic, and read the
// registry linearly.
func TestSummaryBetween_CombinationsGrowAsTheLogarithmPerQuestion(t *testing.T) {
	t.Parallel()
	var reads, summaries, combinations [3]int
	for k, n := range chainSizes {
		types := irtest.ManyUsesOfOneChain(n)
		lookup := irtest.CountingLookup(types, &reads[k])
		index := ir.NewAliasChainIndex(lookup)
		runSummaries := newAliasRunSummaries(index, lookup,
			func(*ir.Scalar) int { summaries[k]++; return 1 },
			func(near, far int) int { combinations[k]++; return near + far })
		for i := range n {
			use := irtest.ChainUse(i)
			count, ok := runSummaries.summaryBetween(use, integerPrimitive)
			require.True(t, ok)
			require.Equal(t, i+2, count, "the use and every alias below it")
			_, shared := sharedAliasBelow(index, lookup, use, irtest.ChainAlias(n-1))
			require.True(t, shared, "use%d shares an alias with the head", i)
		}
		assert.LessOrEqual(t, summaries[k], 2*n, "each of the %d aliases is summarized once", 2*n)
	}
	costtest.AssertLinearScaling(t, chainSizes, reads, "the lookups")
	costtest.AssertLinearScaling(t, chainSizes, combinations, "the combinations")
}

// walkedSharedAlias is the reference sharedAliasBelow: the first alias of a's
// chain that b's chain names too, no primitive counted.
func walkedSharedAlias(types ir.TypeRegistry, a, b ir.TypeID) (ir.TypeID, bool) {
	_, basesA, cyclicA := irtest.WalkedChain(types, a)
	_, basesB, cyclicB := irtest.WalkedChain(types, b)
	if cyclicA || cyclicB {
		return "", false
	}
	for _, base := range basesA {
		if _, primitive := types[base].(*ir.Primitive); !primitive && slices.Contains(basesB, base) {
			return base, true
		}
	}
	return "", false
}

// TestChainAliases_AnswerAsTheReferenceWalkDoes holds chainContains,
// sharedAliasBelow and the combinations to a walk of each chain on random
// forests of aliases, branching at every depth, with cycles, dangling Bases
// and every kind of end, each question asked over a fresh index and over one
// asked everything before.
func TestChainAliases_AnswerAsTheReferenceWalkDoes(t *testing.T) {
	t.Parallel()
	var shared, branched int
	for seed := range uint64(200) {
		types, ids := irtest.AliasForest(rand.New(rand.NewPCG(seed, seed+7)))
		warm := ir.NewAliasChainIndex(types.Lookup)
		runSummaries := listedSummaries(warm, types)
		for _, a := range ids {
			aliases, bases, cyclic := irtest.WalkedChain(types, a)
			for _, b := range ids {
				at := fmt.Sprintf("seed %d: %s and %s", seed, a, b)
				for _, index := range []*ir.AliasChainIndex{warm, ir.NewAliasChainIndex(types.Lookup)} {
					want, wantShared := walkedSharedAlias(types, a, b)
					got, gotShared := sharedAliasBelow(index, types.Lookup, a, b)
					require.Equal(t, wantShared, gotShared, at)
					require.Equal(t, want, got, at)
					reaches := !cyclic && slices.Contains(bases, b)
					require.Equal(t, reaches, chainContains(index, a, b), at)
					if gotShared && len(bases) > 1 && !slices.Contains(bases, b) && got != bases[0] {
						branched++
					}
					shared += len(want)
				}
				combined, ok := runSummaries.summaryBetween(a, b)
				reaches := !cyclic && slices.Contains(bases, b)
				require.Equal(t, reaches, ok, at)
				if reaches {
					require.Equal(t, aliases[:slices.Index(bases, b)+1], combined, at)
				}
			}
		}
	}
	require.Positive(t, shared, "no pair shared an alias, so sharedAliasBelow was never asked a real question")
	require.Positive(t, branched, "no pair met below two branches")
}
