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

	"github.com/dexpace/morphic/ir"
)

// missing names a type no registry chainOf builds holds.
const missing ir.TypeID = "type/missing"

// chainOf builds a registry of n anonymous scalars, each decorating the next
// and the last decorating end, which the registry holds unless it is missing,
// with the type sensitive marked Sensitive where it names one.
func chainOf(n int, end, sensitive ir.TypeID) ir.TypeRegistry {
	types := ir.TypeRegistry{}
	for i := range n {
		next := end
		if i+1 < n {
			next = link(i + 1)
		}
		types[link(i)] = &ir.Scalar{
			ID: link(i), Anonymous: true,
			Base: &ir.TypeRef{Target: next},
		}
	}
	if end != missing && types[end] == nil {
		types[end] = &ir.Any{ID: end}
	}
	if sensitive != "" {
		types[sensitive].Common().Sensitive = true
	}
	return types
}

// link names the i-th scalar of a chain.
func link(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/link-%d", i)) }

// TestBaseChains_AnswerAlikeInEveryOrder asks one registry's chains the same
// questions from each end. Build asks in the order a map ranges, which no
// test controls, and a walk settles the types it passes, so the second
// question of each order is answered from what the first left behind.
func TestBaseChains_AnswerAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		types         ir.TypeRegistry
		wantAlias     ir.TypeID
		wantSensitive bool
	}{
		{"a chain ending at a type", chainOf(4, "type/end", ""), "type/end", false},
		{"a chain ending at a sensitive type", chainOf(4, "type/end", "type/end"), "type/end", true},
		{"a chain ending at a type the registry lacks", chainOf(4, missing, ""), "", false},
		{"a chain returning to its first decorator", chainOf(4, link(0), ""), "", false},
		{"a chain returning to its last decorator", chainOf(4, link(3), ""), "", false},
	}
	for _, tt := range tests {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}} {
			t.Run(fmt.Sprintf("%s, asked as %v", tt.name, order), func(t *testing.T) {
				t.Parallel()
				chains := newBaseChains(tt.types)
				for _, i := range order {
					assert.Equal(t, tt.wantAlias, chains.alias(link(i)), "alias of link %d", i)
					assert.Equal(t, tt.wantSensitive, chains.sensitive(link(i)), "sensitivity of link %d", i)
					chain := chains.scalar(link(i))
					require.NotNil(t, chain, "link %d is a scalar", i)
					assert.Equal(t, tt.wantAlias, chain.Root, "root of link %d, every link being a scalar", i)
				}
				assert.Empty(t, chains.passed, "no decorator stays marked as on a chain between walks")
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
		Constraints: &ir.Constraints{Pattern: pattern, Min: new(ir.BigVal(minimum))},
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

// TestBaseChains_ScalarAnswersAlikeInEveryOrder asks the chains of a run and
// of a cycle with a scalar leading into it, each scalar stating a pattern of
// its own and a floor, in orders starting at each scalar, and holds each to
// the answers of the first, each floor parsed once: settling a cycle from
// whichever scalar a walk meets first, and a run from where an earlier walk
// stopped, changes no chain.
func TestBaseChains_ScalarAnswersAlikeInEveryOrder(t *testing.T) {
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
		chains := newBaseChains(types)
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
	// once each way, so each scalar of the cycle is the one a walk meets first.
	reversed := slices.Clone(ids)
	slices.Reverse(reversed)
	for _, base := range [][]ir.TypeID{ids, reversed} {
		for i := range base {
			order := slices.Concat(base[i:], base[:i])
			assert.Empty(t, cmp.Diff(first, ask(order)), "asked as %v (-first +asked)", order)
		}
	}
}

// TestBaseChains_NoChainForATypeThatIsNoScalar asks the scalar chain of a
// type that is no scalar and of one the registry does not hold, which Build
// never asks: each has none, and asking settles nothing.
func TestBaseChains_NoChainForATypeThatIsNoScalar(t *testing.T) {
	t.Parallel()
	chains := newBaseChains(chainOf(2, "type/end", ""))
	for _, id := range []ir.TypeID{"type/end", missing} {
		assert.Nil(t, chains.scalar(id), "%s is no scalar", id)
	}
	assert.Empty(t, chains.scalars)
}

// TestBaseChains_ASensitiveLinkMarksOnlyWhatLeadsToIt holds a sensitive type
// in the middle of a chain to marking the types whose chain reaches it, in
// either order of asking.
func TestBaseChains_ASensitiveLinkMarksOnlyWhatLeadsToIt(t *testing.T) {
	t.Parallel()
	want := []bool{true, true, true, false}
	for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}} {
		chains := newBaseChains(chainOf(4, "type/end", link(2)))
		for _, i := range order {
			assert.Equal(t, want[i], chains.sensitive(link(i)), "link %d, asked as %v", i, order)
		}
	}
}

// TestBaseChains_AWalkSettlesEveryTypeItPassed holds what keeps the walks of
// one registry to a step for each type: one question of a long chain's first
// decorator settles every decorator of the chain, so a later question of any
// of them is answered from the record and walks nothing.
func TestBaseChains_AWalkSettlesEveryTypeItPassed(t *testing.T) {
	t.Parallel()
	const n = 2_000
	chains := newBaseChains(chainOf(n, "type/end", "type/end"))

	assert.Equal(t, ir.TypeID("type/end"), chains.alias(link(0)))
	assert.True(t, chains.sensitive(link(0)))

	assert.Len(t, chains.aliases, n)
	assert.Len(t, chains.sensitivity, n)
	for i := range n {
		assert.Equal(t, ir.TypeID("type/end"), chains.aliases[link(i)], "link %d", i)
		assert.True(t, chains.sensitivity[link(i)], "link %d", i)
	}
}

// longBoundChain builds a registry of n scalars, each stating the floor 0
// over the next, the last over a scalar stating a floor of 100n digits over
// an integer, so the far floor wins every join, and returns that floor.
func longBoundChain(n int) (ir.TypeRegistry, ir.BigVal) {
	types := chainOf(n, "type/end", "")
	for i := range n {
		types[link(i)].(*ir.Scalar).Constraints = &ir.Constraints{Min: new(ir.BigVal("0"))}
	}
	floor := ir.BigVal("1." + strings.Repeat("0", 100*n-3) + "1")
	types["type/end"] = &ir.Scalar{
		ID: "type/end", Base: &ir.TypeRef{Target: "type/integer"}, Constraints: &ir.Constraints{Min: &floor},
	}
	types["type/integer"] = &ir.Primitive{ID: "type/integer", PrimitiveKind: ir.PrimitiveInteger}
	return types, floor
}

// TestBaseChains_CostGrowsWithTheRegistry asks each question of a chain or
// ring of n types, from either end, at n, 2n and 4n, and holds the cost to the
// registry's growth. A walk stops at the first type an earlier one settled, a
// join parses no bound text read before, and a ring settles in 2n - 1 joins:
// walking each chain to its end, or joining the ring whole for each scalar,
// takes the square of n, and parsing the far floor at each join the square of
// the spec. It runs alone, no subtest parallel, as the bytes counted are the
// process's.
func TestBaseChains_CostGrowsWithTheRegistry(t *testing.T) {
	const n = 400
	questions := []struct {
		name string
		// ask asks the question of the i-th type of a chain built of size,
		// and returns what answering all of them cost.
		ask func(t *testing.T, size int, order []int) int
	}{
		{"alias and sensitive, in turns", func(t *testing.T, size int, order []int) int {
			chains := newBaseChains(chainOf(size, "type/end", "type/end"))
			for _, i := range order {
				require.Equal(t, ir.TypeID("type/end"), chains.alias(link(i)))
				require.True(t, chains.sensitive(link(i)))
			}
			return chains.steps
		}},
		{"scalar, in turns", func(t *testing.T, size int, order []int) int {
			chains := newBaseChains(chainOf(size, "type/end", ""))
			for _, i := range order {
				chain := chains.scalar(link(i))
				require.NotNil(t, chain)
				require.Equal(t, ir.TypeID("type/end"), chain.Root)
			}
			return chains.steps
		}},
		{"scalar of a ring, in joins", func(t *testing.T, size int, order []int) int {
			chains := newBaseChains(chainOf(size, link(0), ""))
			for _, i := range order {
				chain := chains.scalar(link(i))
				require.NotNil(t, chain)
				require.Empty(t, chain.Root, "a ring ends at no root")
			}
			require.Equal(t, 2*size-1, chains.joins, "a ring of %d scalars settles in 2n - 1 joins", size)
			return chains.joins
		}},
		{"scalar over a far floor growing with it, in bytes allocated", func(t *testing.T, size int, order []int) int {
			types, floor := longBoundChain(size)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			chains := newBaseChains(types)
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
				cost := func(size int) int { return question.ask(t, size, order(size)) }
				small, double, large := cost(n), cost(2*n), cost(4*n)
				t.Logf("%d, %d and %d at %d, %d and %d types", small, double, large, n, 2*n, 4*n)

				require.Positive(t, double-small, "answering costs more over a longer chain")
				assert.LessOrEqual(t, float64(large-double), 2.5*float64(double-small),
					"%d, %d and %d at %d, %d and %d types", small, double, large, n, 2*n, 4*n)
			})
		}
	}
}
