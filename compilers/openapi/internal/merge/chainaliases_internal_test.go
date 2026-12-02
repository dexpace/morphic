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

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// integerPrimitive is the primitive the chains of these tests end on.
var integerPrimitive = ir.PrimitiveTypeID(ir.PrimitiveInteger)

// aliasChainRegistry returns a registry holding the integer primitive and the aliases
// I0 to I(n-1), each over the one below it and I0 over integer, and the model
// type/m, the opaque scalar type/opaque, the cycle type/A ⇄ type/B entered from
// type/X, the self-naming type/self, type/dangling naming no type, and the
// scalars type/P and type/Q over type/m.
func aliasChainRegistry(count int) ir.TypeRegistry {
	types := irtest.DocOf(
		&ir.Primitive{ID: integerPrimitive, PrimitiveKind: ir.PrimitiveInteger},
		irtest.ModelOf("type/m", nil),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/A", "type/B"), irtest.ScalarOf("type/B", "type/A"), irtest.ScalarOf("type/X", "type/A"),
		irtest.ScalarOf("type/self", "type/self"),
		irtest.ScalarOf("type/dangling", "type/ghost"),
		irtest.ScalarOf("type/P", "type/m"), irtest.ScalarOf("type/Q", "type/m"),
	).Types
	below := integerPrimitive
	for i := range count {
		types[chainAlias(i)] = irtest.ScalarOf(chainAlias(i), below)
		below = chainAlias(i)
	}
	return types
}

// TestChainContains_ContainsItsAliasesAlone pins chainContains: what a chain
// contains is a Base target on it, the primitive end among them, the alias
// asked not on its own chain, and a cyclic chain contains nothing.
func TestChainContains_ContainsItsAliasesAlone(t *testing.T) {
	t.Parallel()
	index := ir.NewAliasChainIndex(aliasChainRegistry(200).Lookup)
	for _, tc := range []struct {
		from, to ir.TypeID
		want     bool
	}{
		{chainAlias(5), chainAlias(4), true},
		{chainAlias(5), chainAlias(3), true},
		{chainAlias(5), chainAlias(0), true},
		{chainAlias(5), integerPrimitive, true},
		{chainAlias(199), chainAlias(0), true},
		{chainAlias(199), chainAlias(198), true},
		{chainAlias(5), chainAlias(5), false},
		{chainAlias(3), chainAlias(5), false},
		{chainAlias(5), "type/m", false},
		{"type/P", "type/m", true},
		{"type/m", "type/m", false},
		{"type/m", chainAlias(0), false},
		{"type/dangling", "type/ghost", true},
		{"type/A", "type/B", false},
		{"type/X", "type/A", false},
		{"type/self", "type/self", false},
		{"type/never", chainAlias(0), false},
	} {
		assert.Equal(t, tc.want, chainContains(index, tc.from, tc.to), "%s to %s", tc.from, tc.to)
	}
}

// TestSharedAliasBelow_CountsNoPrimitiveEnd pins the node two chains share
// first below their aliases: I2 for I5 and I3 over I0 and integer, a branch's
// own head where it branches off, a model two scalars name, and none for two scalars
// directly over integer, a type that is no alias, or a cyclic chain.
func TestSharedAliasBelow_CountsNoPrimitiveEnd(t *testing.T) {
	t.Parallel()
	types := aliasChainRegistry(200)
	types["type/branch"] = irtest.ScalarOf("type/branch", chainAlias(3))
	types["type/overInteger"] = irtest.ScalarOf("type/overInteger", integerPrimitive)
	index := ir.NewAliasChainIndex(types.Lookup)
	for _, tc := range []struct {
		a, b ir.TypeID
		want ir.TypeID // "" where they share none
	}{
		{chainAlias(5), chainAlias(3), chainAlias(2)},
		{chainAlias(3), chainAlias(5), chainAlias(2)},
		{chainAlias(5), chainAlias(5), chainAlias(4)},
		{chainAlias(199), chainAlias(1), chainAlias(0)},
		{"type/branch", chainAlias(5), chainAlias(3)},
		{chainAlias(5), "type/branch", chainAlias(3)},
		{"type/P", "type/Q", "type/m"},
		{chainAlias(0), "type/overInteger", ""},
		{chainAlias(1), chainAlias(0), ""},
		{"type/m", chainAlias(5), ""},
		{chainAlias(5), "type/m", ""},
		{"type/A", "type/B", ""},
		{"type/X", "type/A", ""},
		{"type/never", chainAlias(5), ""},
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
	types := aliasChainRegistry(200)
	runSummaries := listedSummaries(ir.NewAliasChainIndex(types.Lookup), types)

	for _, tc := range []struct {
		from, to ir.TypeID
		want     []ir.TypeID
	}{
		{chainAlias(5), chainAlias(4), []ir.TypeID{chainAlias(5)}},
		{chainAlias(5), chainAlias(3), []ir.TypeID{chainAlias(5), chainAlias(4)}},
		{chainAlias(5), integerPrimitive, []ir.TypeID{chainAlias(5), chainAlias(4), chainAlias(3), chainAlias(2), chainAlias(1), chainAlias(0)}},
		{"type/P", "type/m", []ir.TypeID{"type/P"}},
	} {
		got, ok := runSummaries.summaryBetween(tc.from, tc.to)
		assert.True(t, ok, "%s to %s", tc.from, tc.to)
		assert.Equal(t, tc.want, got, "%s to %s", tc.from, tc.to)
	}

	deep, ok := runSummaries.summaryBetween(chainAlias(199), chainAlias(0))
	require.True(t, ok)
	want := make([]ir.TypeID, 0, 199)
	for i := 199; i >= 1; i-- {
		want = append(want, chainAlias(i))
	}
	assert.Equal(t, want, deep, "199 aliases, nearest first, whatever jump aliases group them")

	for _, tc := range [][2]ir.TypeID{
		{chainAlias(5), chainAlias(5)}, {chainAlias(3), chainAlias(5)}, {chainAlias(5), "type/m"},
		{"type/m", chainAlias(0)}, {"type/A", "type/B"}, {"type/X", "type/A"}, {"type/self", "type/self"},
	} {
		_, ok := runSummaries.summaryBetween(tc[0], tc[1])
		assert.False(t, ok, "%s to %s", tc[0], tc[1])
	}
}

// patternChain is aliasChainRegistry(n) with every alias writing a pattern of its own,
// the far one a maxLength of 2 beside it.
func patternChain(t *testing.T, count int) ir.TypeRegistry {
	t.Helper()
	types := aliasChainRegistry(count)
	for i := range count {
		scalar, ok := types[chainAlias(i)].(*ir.Scalar)
		require.True(t, ok)
		scalar.Constraints = &ir.Constraints{Pattern: fmt.Sprintf("^p%d", i)}
	}
	far, ok := types[chainAlias(0)].(*ir.Scalar)
	require.True(t, ok)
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

	combined, ok := runSummaries.summaryBetween(chainAlias(119), integerPrimitive)

	require.True(t, ok)
	assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, combined.DisagreeingKeywords())
	constraints := combined.ConstraintsKeepingReceiverOnDisagreement()
	require.NotNil(t, constraints)
	assert.Equal(t, "^p119", constraints.Pattern, "the nearest alias's")
	assert.Equal(t, new(int64(2)), constraints.MaxLength, "the far alias's bound combines beside")
}

// usesOfAliasChain is aliasChainRegistry(n) with n uses of its head: an alias
// over each alias, as the fields of many models typed by one chain read it.
func usesOfAliasChain(count int) ir.TypeRegistry {
	types := aliasChainRegistry(count)
	for i := range count {
		use := ir.TypeID(fmt.Sprintf("type/use%d", i))
		types[use] = irtest.ScalarOf(use, chainAlias(i))
	}
	return types
}

// countedLookup is types.Lookup, counting each read in reads.
func countedLookup(types ir.TypeRegistry, reads *int) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		*reads++
		typeDef, ok := types[id]
		return typeDef, ok
	}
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
		types := usesOfAliasChain(n)
		lookup := countedLookup(types, &reads[k])
		index := ir.NewAliasChainIndex(lookup)
		runSummaries := newAliasRunSummaries(index, lookup,
			func(*ir.Scalar) int { summaries[k]++; return 1 },
			func(near, far int) int { combinations[k]++; return near + far })
		for i := range n {
			use := ir.TypeID(fmt.Sprintf("type/use%d", i))
			count, ok := runSummaries.summaryBetween(use, integerPrimitive)
			require.True(t, ok)
			require.Equal(t, i+2, count, "the use and every alias below it")
			_, shared := sharedAliasBelow(index, lookup, use, chainAlias(n-1))
			require.True(t, shared, "use%d shares an alias with the head", i)
		}
		assert.LessOrEqual(t, summaries[k], 2*n, "each of the %d aliases is summarized once", 2*n)
	}
	assertMarginalGrowth(t, reads, "the lookups")
	assertMarginalGrowth(t, combinations, "the combinations")
}

// walkedBases is the reference reading of id's chain, apart from the index: the
// aliases it walks and the bases they name, each alias's Base target in turn,
// until a type that is no alias or the first ID met twice, and whether it met
// one twice.
func walkedBases(types ir.TypeRegistry, id ir.TypeID) (aliases, bases []ir.TypeID, cyclic bool) {
	seen := map[ir.TypeID]bool{}
	for {
		base, alias := ir.AliasBase(types, id)
		if !alias {
			return aliases, bases, false
		}
		if seen[id] {
			return aliases, bases, true
		}
		seen[id] = true
		aliases = append(aliases, id)
		bases = append(bases, base)
		id = base
	}
}

// walkedSharedAlias is the reference sharedAliasBelow: the first alias of a's
// chain that b's chain names too, no primitive counted.
func walkedSharedAlias(types ir.TypeRegistry, a, b ir.TypeID) (ir.TypeID, bool) {
	_, basesA, cyclicA := walkedBases(types, a)
	_, basesB, cyclicB := walkedBases(types, b)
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

// aliasForest is a registry of up to sixty aliases over two models, a
// primitive, an opaque scalar and an ID it does not hold, each alias's Base an
// earlier alias or one of those, so its chains branch at every depth, and a few
// aliases naming a later one, which closes cycles.
func aliasForest(rng *rand.Rand) (ir.TypeRegistry, []ir.TypeID) {
	types := irtest.DocOf(
		&ir.Primitive{ID: integerPrimitive, PrimitiveKind: ir.PrimitiveInteger},
		irtest.ModelOf("type/m1", nil), irtest.ModelOf("type/m2", nil), irtest.ScalarOf("type/opaque", ""),
	).Types
	ends := []ir.TypeID{integerPrimitive, "type/m1", "type/m2", "type/opaque", "type/ghost"}
	n := 1 + rng.IntN(60)
	ids := make([]ir.TypeID, n, n+len(ends))
	for i := range ids {
		ids[i] = ir.TypeID(fmt.Sprintf("type/a%02d", i))
	}
	for i, id := range ids {
		var base ir.TypeID
		switch r := rng.IntN(20); {
		case r == 0 && i+1 < n:
			base = ids[i+1+rng.IntN(n-i-1)]
		case r < 4 || i == 0:
			base = ends[rng.IntN(len(ends))]
		default:
			base = ids[rng.IntN(i)]
		}
		types[id] = irtest.ScalarOf(id, base)
	}
	return types, append(ids, ends...)
}

// TestChainAliases_AnswerAsTheReferenceWalkDoes holds chainContains,
// sharedAliasBelow and the combinations to a walk of each chain on random forests of
// aliases, branching at every depth, with cycles, dangling Bases and every
// kind of end, each question asked over a fresh index and over one asked
// everything before.
func TestChainAliases_AnswerAsTheReferenceWalkDoes(t *testing.T) {
	t.Parallel()
	var shared, branched int
	for seed := range uint64(200) {
		types, ids := aliasForest(rand.New(rand.NewPCG(seed, seed+7)))
		warm := ir.NewAliasChainIndex(types.Lookup)
		runSummaries := listedSummaries(warm, types)
		for _, a := range ids {
			aliases, bases, cyclic := walkedBases(types, a)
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
