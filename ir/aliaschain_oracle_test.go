// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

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

// walkedChain is the reference reading of id's chain, apart from the index:
// the links its walk names, each alias's Base target in turn, until a type that
// is no alias or the first ID met twice, and whether it met one twice.
func walkedChain(types ir.TypeRegistry, id ir.TypeID) (aliases, links []ir.TypeID, cyclic bool) {
	seen := map[ir.TypeID]bool{}
	for {
		base, alias := ir.AliasBase(types, id)
		if !alias {
			return aliases, links, false
		}
		if seen[id] {
			return aliases, links, true
		}
		seen[id] = true
		aliases = append(aliases, id)
		links = append(links, base)
		id = base
	}
}

// randomAliasForest is a registry of up to sixty aliases over two models, a
// primitive, an opaque scalar and an ID it does not hold, each alias's Base an
// earlier alias or one of those, so its chains branch at every depth, and a few
// aliases naming a later one, which closes cycles.
func randomAliasForest(rng *rand.Rand) (ir.TypeRegistry, []ir.TypeID) {
	types := irtest.DocOf(
		&ir.Primitive{ID: integerID, PrimitiveKind: ir.PrimitiveInteger},
		irtest.ModelOf("type/m1", nil), irtest.ModelOf("type/m2", nil), irtest.ScalarOf("type/opaque", ""),
	).Types
	ends := []ir.TypeID{integerID, "type/m1", "type/m2", "type/opaque", "type/ghost"}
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

// TestAliasChainIndex_AnswersAsTheReferenceWalkDoes holds the index's depths
// and links at a distance to a walk of each chain on random forests of
// aliases, branching at every depth, with cycles, dangling Bases and every
// kind of end, each question asked of a fresh index and of one asked
// everything before.
func TestAliasChainIndex_AnswersAsTheReferenceWalkDoes(t *testing.T) {
	t.Parallel()
	deep := 0
	for seed := range uint64(200) {
		types, ids := randomAliasForest(rand.New(rand.NewPCG(seed, seed+7)))
		warm := ir.NewAliasChainIndex(types.Lookup)
		for _, a := range ids {
			_, links, cyclic := walkedChain(types, a)
			for _, index := range []*ir.AliasChainIndex{warm, ir.NewAliasChainIndex(types.Lookup)} {
				at := fmt.Sprintf("seed %d: %s", seed, a)
				depth, acyclic := index.Depth(a)
				require.Equal(t, !cyclic, acyclic, at)
				if cyclic {
					_, ok := index.Ancestor(a, 0)
					require.False(t, ok, at)
					continue
				}
				require.Equal(t, len(links), depth, at)
				for distance := range depth + 2 {
					want, wantOK := slices.Concat([]ir.TypeID{a}, links), distance <= depth
					got, ok := index.Ancestor(a, distance)
					require.Equal(t, wantOK, ok, "%s at %d", at, distance)
					if wantOK {
						require.Equal(t, want[distance], got, "%s at %d", at, distance)
					}
				}
				deep = max(deep, depth)
			}
		}
	}
	require.Greater(t, deep, 4, "no chain was deep enough to read a jump link past the first")
}

// TestComposedOf_ATypedNilComposesNothing pins a typed nil, which a registry
// may hold: whatever its kind, it names no edge.
func TestComposedOf_ATypedNilComposesNothing(t *testing.T) {
	t.Parallel()
	assert.Nil(t, ir.ComposedOf((*ir.Model)(nil)))
	assert.Nil(t, ir.ComposedOf((*ir.Scalar)(nil)))
}
