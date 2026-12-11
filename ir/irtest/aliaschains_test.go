// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestChainAliasAndChainUse_FormatHopIDs pins the naming convention shared
// between alias-chain fixtures and their callers.
func TestChainAliasAndChainUse_FormatHopIDs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.TypeID("type/I0"), irtest.ChainAlias(0))
	assert.Equal(t, ir.TypeID("type/I42"), irtest.ChainAlias(42))
	assert.Equal(t, ir.TypeID("type/use0"), irtest.ChainUse(0))
	assert.Equal(t, ir.TypeID("type/use42"), irtest.ChainUse(42))
}

// TestAliasChain_BuildsChainAndFixtureEdges pins every fixed fixture node and
// the linked alias chain from ChainAlias(0) over integer through
// ChainAlias(count-1), as well as non-positive counts.
func TestAliasChain_BuildsChainAndFixtureEdges(t *testing.T) {
	t.Parallel()
	integerID := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	types := irtest.AliasChain(5)

	assert.Len(t, types, 15)
	assert.Equal(t, &ir.Primitive{ID: integerID, PrimitiveKind: ir.PrimitiveInteger}, types[integerID])
	assert.Equal(t, irtest.ModelOf("type/m", nil), types["type/m"])
	assert.Equal(t, irtest.ScalarOf("type/opaque", ""), types["type/opaque"])
	assert.Equal(t, irtest.ScalarOf("type/A", "type/B"), types["type/A"])
	assert.Equal(t, irtest.ScalarOf("type/B", "type/A"), types["type/B"])
	assert.Equal(t, irtest.ScalarOf("type/X", "type/A"), types["type/X"])
	assert.Equal(t, irtest.ScalarOf("type/self", "type/self"), types["type/self"])
	assert.Equal(t, irtest.ScalarOf("type/dangling", "type/ghost"), types["type/dangling"])
	assert.Equal(t, irtest.ScalarOf("type/P", "type/m"), types["type/P"])
	assert.Equal(t, irtest.ScalarOf("type/Q", "type/m"), types["type/Q"])

	below := integerID
	for hop := range 5 {
		aliasID := irtest.ChainAlias(hop)
		assert.Equal(t, irtest.ScalarOf(aliasID, below), types[aliasID], "hop %d", hop)
		below = aliasID
	}

	for _, count := range []int{0, -3} {
		empty := irtest.AliasChain(count)
		assert.Len(t, empty, 10, "count %d", count)
		assert.NotContains(t, empty, irtest.ChainAlias(0), "count %d", count)
	}
}

// TestManyUsesOfOneChain_AddsOneUsePerChainAlias pins that each ChainUse(hop)
// targets ChainAlias(hop) beside all nodes of AliasChain.
func TestManyUsesOfOneChain_AddsOneUsePerChainAlias(t *testing.T) {
	t.Parallel()
	types := irtest.ManyUsesOfOneChain(4)
	assert.Len(t, types, 18)
	for hop := range 4 {
		useID := irtest.ChainUse(hop)
		assert.Equal(t, irtest.ScalarOf(useID, irtest.ChainAlias(hop)), types[useID], "hop %d", hop)
	}

	empty := irtest.ManyUsesOfOneChain(0)
	assert.Len(t, empty, 10)
	assert.NotContains(t, empty, irtest.ChainUse(0))
}

// TestAliasForest_BuildsDeterministicForestWithBranchesAndCycles pins
// AliasForest's determinism, nil-source fallback, terminal nodes, and coverage
// of acyclic multi-hop chains as well as cyclic forward edges.
func TestAliasForest_BuildsDeterministicForestWithBranchesAndCycles(t *testing.T) {
	t.Parallel()
	firstTypes, firstIDs := irtest.AliasForest(rand.New(rand.NewPCG(7, 14)))
	secondTypes, secondIDs := irtest.AliasForest(rand.New(rand.NewPCG(7, 14)))
	assert.Equal(t, firstTypes, secondTypes)
	assert.Equal(t, firstIDs, secondIDs)

	nilTypes, nilIDs := irtest.AliasForest(nil)
	zeroTypes, zeroIDs := irtest.AliasForest(rand.New(rand.NewPCG(0, 0)))
	assert.Equal(t, zeroTypes, nilTypes)
	assert.Equal(t, zeroIDs, nilIDs)

	integerID := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	terminals := []ir.TypeID{integerID, "type/m1", "type/m2", "type/opaque", "type/ghost"}
	var sawCycle, sawMultiHop bool
	for seed := range uint64(40) {
		types, ids := irtest.AliasForest(rand.New(rand.NewPCG(seed, seed+7)))
		require.GreaterOrEqual(t, len(ids), len(terminals)+1)
		assert.Equal(t, terminals, ids[len(ids)-len(terminals):])
		assert.NotContains(t, types, ir.TypeID("type/ghost"))
		for _, id := range ids {
			aliases, bases, cyclic := irtest.WalkedChain(types, id)
			if cyclic {
				sawCycle = true
			} else if len(aliases) > 2 {
				sawMultiHop = true
			}
			for _, base := range bases {
				assert.True(t, slices.Contains(ids, base), "seed %d: base %s in returned ids", seed, base)
			}
		}
	}
	assert.True(t, sawCycle, "forest seeds include at least one cyclic chain")
	assert.True(t, sawMultiHop, "forest seeds include at least one multi-hop acyclic chain")
}

// TestWalkedChain_FollowsAliasesAndDetectsCycles pins WalkedChain across
// acyclic chains, dangling aliases, non-aliases, nil registries, and cycles.
func TestWalkedChain_FollowsAliasesAndDetectsCycles(t *testing.T) {
	t.Parallel()
	integerID := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	types := irtest.AliasChain(4)

	for _, tc := range []struct {
		name        string
		registry    ir.TypeRegistry
		id          ir.TypeID
		wantAliases []ir.TypeID
		wantBases   []ir.TypeID
		wantCyclic  bool
	}{
		{
			name:        "multi-hop chain to integer",
			registry:    types,
			id:          irtest.ChainAlias(3),
			wantAliases: []ir.TypeID{irtest.ChainAlias(3), irtest.ChainAlias(2), irtest.ChainAlias(1), irtest.ChainAlias(0)},
			wantBases:   []ir.TypeID{irtest.ChainAlias(2), irtest.ChainAlias(1), irtest.ChainAlias(0), integerID},
		},
		{
			name:        "dangling alias",
			registry:    types,
			id:          "type/dangling",
			wantAliases: []ir.TypeID{"type/dangling"},
			wantBases:   []ir.TypeID{"type/ghost"},
		},
		{
			name:     "non-alias model",
			registry: types,
			id:       "type/m",
		},
		{
			name:     "opaque scalar",
			registry: types,
			id:       "type/opaque",
		},
		{
			name:     "absent id",
			registry: types,
			id:       "type/ghost",
		},
		{
			name:     "nil registry",
			registry: nil,
			id:       irtest.ChainAlias(0),
		},
		{
			name:        "two-node cycle",
			registry:    types,
			id:          "type/A",
			wantAliases: []ir.TypeID{"type/A", "type/B"},
			wantBases:   []ir.TypeID{"type/B", "type/A"},
			wantCyclic:  true,
		},
		{
			name:        "entry into cycle",
			registry:    types,
			id:          "type/X",
			wantAliases: []ir.TypeID{"type/X", "type/A", "type/B"},
			wantBases:   []ir.TypeID{"type/A", "type/B", "type/A"},
			wantCyclic:  true,
		},
		{
			name:        "self cycle",
			registry:    types,
			id:          "type/self",
			wantAliases: []ir.TypeID{"type/self"},
			wantBases:   []ir.TypeID{"type/self"},
			wantCyclic:  true,
		},
	} {
		aliases, bases, cyclic := irtest.WalkedChain(tc.registry, tc.id)
		assert.Equal(t, tc.wantAliases, aliases, tc.name)
		assert.Equal(t, tc.wantBases, bases, tc.name)
		assert.Equal(t, tc.wantCyclic, cyclic, tc.name)
	}
}

// TestCountingLookup_CountsPresentAndAbsentReads pins that CountingLookup
// increments reads on hits and misses alike, and handles a nil counter safely.
func TestCountingLookup_CountsPresentAndAbsentReads(t *testing.T) {
	t.Parallel()
	types := irtest.AliasChain(1)
	reads := 0
	lookup := irtest.CountingLookup(types, &reads)

	got, ok := lookup("type/m")
	assert.True(t, ok)
	assert.Equal(t, types["type/m"], got)

	missing, ok := lookup("type/ghost")
	assert.False(t, ok)
	assert.Nil(t, missing)
	assert.Equal(t, 2, reads)

	uncounted := irtest.CountingLookup(types, nil)
	got, ok = uncounted("type/m")
	assert.True(t, ok)
	assert.Equal(t, types["type/m"], got)
}
