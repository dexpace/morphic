// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
)

// TestScalarChains_RootIsTheAliasOfAChainOfScalars asks, from each end, the
// chain of each scalar of chains ending at a type, at a type the registry
// lacks, at an unset Base target, and returning to their first or last
// scalar: every link being a scalar, each Root is the alias, whichever
// question a walk settles first.
func TestScalarChains_RootIsTheAliasOfAChainOfScalars(t *testing.T) {
	t.Parallel()
	emptyBase := chainOf(4, "")
	emptyBase[""] = &ir.Scalar{Anonymous: true, Base: &ir.TypeRef{Target: "type/end"}}
	emptyBase["type/end"] = &ir.Any{ID: "type/end"}
	tests := []struct {
		name     string
		types    ir.TypeRegistry
		wantRoot ir.TypeID
	}{
		{"a chain ending at a type", chainOf(4, "type/end"), "type/end"},
		{"a chain ending at a type the registry lacks", chainOf(4, missing), ""},
		{"a chain ending at an unset Base target", emptyBase, ""},
		{"a chain returning to its first scalar", chainOf(4, link(0)), ""},
		{"a chain returning to its last scalar", chainOf(4, link(3)), ""},
	}
	for _, tc := range tests {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}} {
			t.Run(fmt.Sprintf("%s, asked as %v", tc.name, order), func(t *testing.T) {
				t.Parallel()
				aliases := newDecoratorAliases(tc.types)
				chains := newScalarChains(tc.types)
				for _, index := range order {
					chain := chains.scalar(link(index))
					require.NotNil(t, chain, "link %d is a scalar", index)
					assert.Equal(t, tc.wantRoot, chain.Root, "root of link %d", index)
					assert.Equal(t, aliases.alias(link(index)), chain.Root, "alias of link %d", index)
				}
				assert.Empty(t, chains.passed, "no scalar stays marked as on a chain between walks")
			})
		}
	}
}

// patterned builds the scalar id over base, stating pattern and the floor
// minimum, and an encoding named for it where encoded.
func patterned(id, base ir.TypeID, pattern, minimum string, encoded bool) *ir.Scalar {
	scalar := &ir.Scalar{
		ID:          id,
		Base:        &ir.TypeRef{Target: base},
		Constraints: &ir.Constraints{Pattern: pattern, Min: new(ir.DecimalLiteral(minimum))},
	}
	if encoded {
		scalar.Encoding = &ir.Encoding{Name: string(id)}
	}
	return scalar
}

// patternsOf returns the Pattern of each entry of chain's constraints that
// states one, in order.
func patternsOf(chain ScalarChain) []string {
	var patterns []string
	for _, entry := range chain.Constraints {
		if entry.Pattern != "" {
			patterns = append(patterns, entry.Pattern)
		}
	}
	return patterns
}

// TestScalarChains_AnswerAlikeInEveryOrder asks the chains of a run and
// of a cycle with a scalar leading into it, each scalar stating a pattern of
// its own and a floor, in orders starting at each scalar, and holds each to
// the answers of the first, each floor parsed once: settling a cycle from
// whichever scalar a walk reads first, and a run from where an earlier walk
// stopped, changes no chain.
func TestScalarChains_AnswerAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	types := ir.TypeRegistry{
		"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		"type/run-a":  patterned("type/run-a", "type/run-b", "^a", "1", false),
		"type/run-b":  patterned("type/run-b", "type/run-c", "^b", "3", true),
		"type/run-c":  patterned("type/run-c", "type/string", "^c", "2", true),
		"type/lead":   patterned("type/lead", "type/ring-b", "^l", "0", false),
		"type/ring-a": patterned("type/ring-a", "type/ring-b", "^x", "5", true),
		"type/ring-b": patterned("type/ring-b", "type/ring-c", "^y", "4", true),
		"type/ring-c": patterned("type/ring-c", "type/ring-a", "^z", "5.0", false),
	}
	ids := []ir.TypeID{"type/lead", "type/ring-a", "type/ring-b", "type/ring-c", "type/run-a", "type/run-b", "type/run-c"}
	floorBytes := 0
	for _, id := range ids {
		floorBytes += len(*types[id].(*ir.Scalar).Constraints.Min)
	}
	ask := func(order []ir.TypeID) map[ir.TypeID]ScalarChain {
		chains := newScalarChains(types)
		answers := map[ir.TypeID]ScalarChain{}
		for _, id := range order {
			chain := chains.scalar(id)
			require.NotNil(t, chain)
			answers[id] = *chain
		}
		assert.Empty(t, chains.passed, "no scalar stays marked as on a chain between walks")
		assert.Equal(t, floorBytes, chains.parsedBytes, "each floor is parsed once, asked as %v", order)
		return answers
	}
	first := ask(ids)
	for _, id := range []ir.TypeID{"type/ring-a", "type/ring-c"} {
		require.NotEmpty(t, first[id].Constraints, "the chain of %s states constraints", id)
		require.NotNil(t, first[id].Constraints[0].Min, "the chain of %s states a floor", id)
	}
	for _, id := range []ir.TypeID{"type/lead", "type/ring-c", "type/run-a"} {
		require.NotNil(t, first[id].Encoding, "the chain of %s declares an encoding", id)
	}

	assert.Equal(t, "5", string(*first["type/ring-a"].Constraints[0].Min), "the cycle's floor, the nearest text")
	assert.Equal(t, "5.0", string(*first["type/ring-c"].Constraints[0].Min), "the cycle's floor, the nearest text")
	wantPatterns := map[ir.TypeID][]string{
		"type/lead":   {"^l", "^y", "^z", "^x"},
		"type/ring-a": {"^x", "^y", "^z"},
		"type/ring-b": {"^y", "^z", "^x"},
		"type/ring-c": {"^z", "^x", "^y"},
		"type/run-a":  {"^a", "^b", "^c"},
		"type/run-b":  {"^b", "^c"},
		"type/run-c":  {"^c"},
	}
	for id, want := range wantPatterns {
		assert.Equal(t, want, patternsOf(first[id]), "every pattern on the chain of %s, nearest first", id)
	}
	assert.Equal(t, "type/ring-b", first["type/lead"].Encoding.Name, "the encoding nearest, past the lead")
	assert.Equal(t, "type/ring-a", first["type/ring-c"].Encoding.Name, "the encoding nearest, round the cycle")
	assert.Equal(t, "type/run-b", first["type/run-a"].Encoding.Name)
	// Each rotation of ids and of ids reversed: every scalar is asked first
	// once each way, so each scalar of the cycle is the one a walk reads first.
	reversed := slices.Clone(ids)
	slices.Reverse(reversed)
	for _, base := range [][]ir.TypeID{ids, reversed} {
		for i := range base {
			order := slices.Concat(base[i:], base[:i])
			assert.Empty(t, cmp.Diff(first, ask(order)), "asked as %v (-first +asked)", order)
		}
	}
}

// TestScalarChains_NoChainForATypeThatIsNoScalar asks the scalar chain of a
// type that is no scalar and of one the registry does not hold, which Build
// never asks: each has none, and asking settles nothing.
func TestScalarChains_NoChainForATypeThatIsNoScalar(t *testing.T) {
	t.Parallel()
	chains := newScalarChains(chainOf(2, "type/end"))
	for _, id := range []ir.TypeID{"type/end", missing} {
		assert.Nil(t, chains.scalar(id), "%s is no scalar", id)
	}
	assert.Empty(t, chains.scalars)
}

// TestScalarChains_ExtendsAlikeInEveryGrouping extends a chain of three
// scalars, the first and the last sharing one Constraints and one Encoding,
// grouped both ways, and holds both to one chain: extending is associative,
// as settleCycle relies on, so the nearer side's several is read though every
// walk passes one scalar's own there.
func TestScalarChains_ExtendsAlikeInEveryGrouping(t *testing.T) {
	t.Parallel()
	shared := &ir.Constraints{Pattern: "^a", MinLength: new(int64(1))}
	encoding := &ir.Encoding{Name: "base64"}
	first := &ir.Scalar{ID: "type/first", Constraints: shared, Encoding: encoding}
	second := &ir.Scalar{
		ID: "type/second", Constraints: &ir.Constraints{Pattern: "^b"}, Encoding: &ir.Encoding{MediaType: "text/plain"},
	}
	last := &ir.Scalar{ID: "type/last", Constraints: shared, Encoding: encoding}
	chains := newScalarChains(ir.TypeRegistry{})

	nearerFirst := chains.extendChain(chains.extendChain(chains.ownChain(first), chains.ownChain(second)), chains.ownChain(last))
	fartherFirst := chains.extendChain(chains.ownChain(first), chains.extendChain(chains.ownChain(second), chains.ownChain(last)))

	want := &ScalarChain{
		Encoding:    &ir.Encoding{Name: "base64", MediaType: "text/plain"},
		Constraints: []*ir.Constraints{{Pattern: "^a", MinLength: new(int64(1))}, {Pattern: "^b"}},
	}
	assert.Empty(t, cmp.Diff(want, nearerFirst.scalarChain()), "the first two, then the last (-want +got)")
	assert.Empty(t, cmp.Diff(want, fartherFirst.scalarChain()), "the first, then the last two (-want +got)")
}

// TestScalarChains_ComparesAFartherEntryWithTheNearerAlone asks, from the far
// end, the chain of each scalar of a chain whose scalars each state a pattern
// of their own, and holds the comparisons to one for each entry a chain takes
// from its base's: a farther entry is compared with the nearer scalar's own
// alone, never with another farther one, which would take the cube of the
// chain's length.
func TestScalarChains_ComparesAFartherEntryWithTheNearerAlone(t *testing.T) {
	t.Parallel()
	const size = 200
	types := chainOf(size, "type/end")
	for i := range size {
		types[link(i)].(*ir.Scalar).Constraints = &ir.Constraints{Pattern: fmt.Sprintf("^%d", i)}
	}
	chains := newScalarChains(types)
	taken := 0
	for i := size - 1; i >= 0; i-- {
		chain := chains.scalar(link(i))
		require.NotNil(t, chain)
		require.Len(t, chain.Constraints, size-i, "every pattern of the chain of link %d", i)
		taken += size - i - 1
	}
	assert.Equal(t, taken, chains.comparisons)
}

// longBoundChain builds a registry of size scalars, each stating the floor 0
// over the next, the last over a scalar stating a floor of 100 digits per
// scalar over an integer, so the far floor is the tighter at every step, and
// returns that floor.
func longBoundChain(size int) (ir.TypeRegistry, ir.DecimalLiteral) {
	types := chainOf(size, "type/end")
	for i := range size {
		types[link(i)].(*ir.Scalar).Constraints = &ir.Constraints{Min: new(ir.DecimalLiteral("0"))}
	}
	floor := ir.DecimalLiteral("1." + strings.Repeat("0", 100*size-3) + "1")
	types["type/end"] = &ir.Scalar{
		ID: "type/end", Base: &ir.TypeRef{Target: "type/integer"}, Constraints: &ir.Constraints{Min: &floor},
	}
	types["type/integer"] = &ir.Primitive{ID: "type/integer", PrimitiveKind: ir.PrimitiveInteger}
	return types, floor
}

// TestScalarChains_CostGrowsWithTheRegistry asks each question of a chain or
// ring of n scalars, from either end, at n, 2n and 4n, and holds the cost to
// the registry's growth. A walk stops at the first scalar an earlier one
// settled, an intersection parses no bound text read before, and a ring
// settles in 2n - 1 extensions: walking each chain to its end, or extending
// the whole ring for each scalar, takes the square of n, and parsing the far
// floor at each step the square of the spec. It runs alone, no subtest
// parallel, as the bytes counted are the process's.
func TestScalarChains_CostGrowsWithTheRegistry(t *testing.T) {
	const baseSize = 400
	questions := []struct {
		name string
		// ask asks the question of the i-th scalar of a chain built of size,
		// and returns what answering all of them cost.
		ask func(t *testing.T, size int, order []int) int
	}{
		{"in turns", func(t *testing.T, size int, order []int) int {
			chains := newScalarChains(chainOf(size, "type/end"))
			for _, i := range order {
				chain := chains.scalar(link(i))
				require.NotNil(t, chain)
				require.Equal(t, ir.TypeID("type/end"), chain.Root)
			}
			return chains.steps
		}},
		{"of a ring, in extensions", func(t *testing.T, size int, order []int) int {
			chains := newScalarChains(chainOf(size, link(0)))
			for _, i := range order {
				chain := chains.scalar(link(i))
				require.NotNil(t, chain)
				require.Empty(t, chain.Root, "a ring ends at no root")
			}
			require.Equal(t, 2*size-1, chains.extensions, "a ring of %d scalars settles in 2n - 1 extensions", size)
			return chains.extensions
		}},
		{"over a far floor growing with it, in bytes allocated", func(t *testing.T, size int, order []int) int {
			types, floor := longBoundChain(size)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			chains := newScalarChains(types)
			for _, i := range order {
				chains.scalar(link(i))
			}
			runtime.ReadMemStats(&after)
			chain := chains.scalar(link(0))
			require.NotNil(t, chain)
			require.Len(t, chain.Constraints, 1)
			require.NotNil(t, chain.Constraints[0].Min)
			require.Equal(t, floor, *chain.Constraints[0].Min)
			return int(after.TotalAlloc - before.TotalAlloc)
		}},
	}
	orders := map[string]func(size int) []int{
		"from the far end": func(size int) []int {
			order := make([]int, 0, size)
			for i := size - 1; i >= 0; i-- {
				order = append(order, i)
			}
			return order
		},
		"from the near end": func(size int) []int {
			order := make([]int, 0, size)
			for i := range size {
				order = append(order, i)
			}
			return order
		},
	}
	for _, question := range questions {
		for name, order := range orders {
			t.Run(question.name+" "+name, func(t *testing.T) {
				sizes := [3]int{baseSize, 2 * baseSize, 4 * baseSize}
				var counts [3]int
				for i, size := range sizes {
					counts[i] = question.ask(t, size, order(size))
				}
				costtest.AssertMarginalGrowth(t, sizes, counts, question.name)
			})
		}
	}
}
