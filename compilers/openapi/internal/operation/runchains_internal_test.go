// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"fmt"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// chainsOver is the readings of reg's alias chains a test reads, reading reg
// through its own lookup.
func chainsOver(reg ir.TypeRegistry) *runChains {
	return chainsThrough(reg, reg.Lookup)
}

// chainsThrough is the readings of reg's alias chains a test reads, reading
// every type through lookup, which the test may count.
func chainsThrough(reg ir.TypeRegistry, lookup func(ir.TypeID) (ir.TypeDef, bool)) *runChains {
	return newRunChains(reg, lookup, ir.NewAliasChainIndex(lookup))
}

// bytesDownAChain is a chain of n aliases over bytes, the one at encoded,
// where encoded is below n, naming base64, and a list of each alias.
func bytesDownAChain(n, encoded int) ir.TypeRegistry {
	bytes := ir.PrimitiveTypeID(ir.PrimitiveBytes)
	reg := ir.TypeRegistry{bytes: &ir.Primitive{ID: bytes, PrimitiveKind: ir.PrimitiveBytes}}
	base := bytes
	for i := range n {
		id := ir.TypeID(fmt.Sprintf("type/B%d", i))
		alias := &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: base}}
		if i == encoded {
			alias.Encoding = &ir.Encoding{Name: "base64"}
		}
		reg[id], base = alias, id
		list := ir.TypeID(fmt.Sprintf("type/L%d", i))
		reg[list] = &ir.List{ID: list, ElementType: ir.TypeRef{Target: id}}
	}
	return reg
}

// TestRunChains_ReadEachChainOncePerRun pins what a run's settlements read of
// one long chain many parts reach: a part on every link of a chain of 1,000,
// 2,000 and 4,000 aliases over bytes, as a list, reads in lookups growing
// linearly, each link read once for the run, and travels raw only below the
// alias naming an encoding.
func TestRunChains_ReadEachChainOncePerRun(t *testing.T) {
	t.Parallel()
	var counts [3]int
	for i, n := range []int{1000, 2000, 4000} {
		reg := bytesDownAChain(n, n/2)
		reads := 0
		chains := chainsThrough(reg, func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, found := reg[id]
			return typeDef, found
		})
		for link := range n {
			multi, file, decided := memberFlags(chains, ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/L%d", link))}, true)
			require.True(t, multi && decided, "%d links: L%d repeats", n, link)
			require.Equal(t, link < n/2, file, "%d links: B%d is raw bytes below the encoded alias alone", n, link)
		}
		counts[i] = reads
	}
	assert.LessOrEqual(t, float64(counts[2]-counts[1]), 2.5*float64(counts[1]-counts[0]),
		"lookups at 1,000, 2,000 and 4,000 links: %v", counts)
}

// TestRunChains_ReadAChainToItsEnd pins the answers of the run's readings at
// a chain's two ends: a cycle of aliases is decided as no file, and reads no
// value or list; a chain naming no node is undecided and reads no value.
func TestRunChains_ReadAChainToItsEnd(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{
		"type/A":    &ir.Scalar{ID: "type/A", Base: &ir.TypeRef{Target: "type/B"}},
		"type/B":    &ir.Scalar{ID: "type/B", Base: &ir.TypeRef{Target: "type/A"}},
		"type/Gone": &ir.Scalar{ID: "type/Gone", Base: &ir.TypeRef{Target: "type/absent"}},
	}
	chains := chainsOver(reg)

	multi, file, decided := memberFlags(chains, ir.TypeRef{Target: "type/A"}, true)
	assert.Equal(t, [3]bool{false, false, true}, [3]bool{multi, file, decided}, "a cycle is decided as no file")
	multi, file, decided = memberFlags(chains, ir.TypeRef{Target: "type/Gone"}, true)
	assert.Equal(t, [3]bool{false, false, false}, [3]bool{multi, file, decided}, "a chain naming no node is undecided")
	assert.Nil(t, bodyNode(chains, "type/A"), "a cycle stands for no node")
	_, listed := listBehind(chains, "type/A")
	assert.False(t, listed)
	assert.Equal(t, valueReading{}, readValue(newPartUnions(), chains, specrules.Table().EncodingRules("3.1.0"), ir.TypeRef{Target: "type/A"}, unencoded))
	assert.Equal(t, valueReading{}, readValue(newPartUnions(), chains, specrules.Table().EncodingRules("3.1.0"), ir.TypeRef{Target: "type/Gone"}, unencoded))
	assert.Empty(t, chains.firstEncoding("type/A"))
}

// TestRunChainsOf_ReadsOneIndexOncePerRun pins the run's store: every
// settlement of a run handed one index reads one set of readings, and an index
// other than the one they were built over is read by readings of its own,
// which read its registry.
func TestRunChainsOf_ReadsOneIndexOncePerRun(t *testing.T) {
	t.Parallel()
	lowerer := newRawLowerer(&soa.OpenAPI{})
	first := ir.TypeRegistry{"type/L": &ir.List{ID: "type/L"}}
	other := ir.TypeRegistry{"type/L": &ir.Scalar{ID: "type/L"}}
	firstIndex := ir.NewAliasChainIndex(first.Lookup)

	chains := runChainsOf(lowerer.ctx, first, firstIndex)
	assert.Same(t, chains, runChainsOf(lowerer.ctx, first, firstIndex), "one index, one set of readings")
	apart := runChainsOf(lowerer.ctx, other, ir.NewAliasChainIndex(other.Lookup))
	assert.NotSame(t, chains, apart)
	_, listed := listBehind(apart, "type/L")
	assert.False(t, listed, "the other registry's node is read")
	_, listed = listBehind(chains, "type/L")
	assert.True(t, listed)
}
