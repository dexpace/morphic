// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// missing names a type no registry chainOf builds holds.
const missing ir.TypeID = "type/missing"

// chainOf builds a registry of n anonymous scalars, each decorating the next
// and the last decorating end, which the registry holds unless it is missing.
func chainOf(n int, end ir.TypeID) ir.TypeRegistry {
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
	return types
}

// link names the i-th scalar of a chain.
func link(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/link-%d", i)) }

// TestDecoratorAliases_AnswerAlikeInEveryOrder asks one registry's aliases the
// same questions from each end. Build asks in the order a map ranges, which no
// test controls, and a walk settles the decorators it passes, so the second
// question of each order is answered from what the first left behind.
func TestDecoratorAliases_AnswerAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		types     ir.TypeRegistry
		wantAlias ir.TypeID
	}{
		{"a chain ending at a type", chainOf(4, "type/end"), "type/end"},
		{"a chain ending at a type the registry lacks", chainOf(4, missing), ""},
		{"a chain returning to its first decorator", chainOf(4, link(0)), ""},
		{"a chain returning to its last decorator", chainOf(4, link(3)), ""},
	}
	for _, tc := range tests {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}} {
			t.Run(fmt.Sprintf("%s, asked as %v", tc.name, order), func(t *testing.T) {
				t.Parallel()
				aliases := newDecoratorAliases(tc.types)
				for _, i := range order {
					assert.Equal(t, tc.wantAlias, aliases.alias(link(i)), "alias of link %d", i)
				}
				assert.Empty(t, aliases.passed, "no decorator stays marked as on a chain between walks")
			})
		}
	}
}

// TestDecoratorAliases_AWalkSettlesEveryDecoratorItPassed holds what keeps the
// walks of one registry to a step for each decorator: one question of a long
// chain's first decorator settles every decorator of the chain, so a later
// question of any of them is answered from the record and walks nothing.
func TestDecoratorAliases_AWalkSettlesEveryDecoratorItPassed(t *testing.T) {
	t.Parallel()
	const n = 2_000
	aliases := newDecoratorAliases(chainOf(n, "type/end"))

	assert.Equal(t, ir.TypeID("type/end"), aliases.alias(link(0)))

	assert.Len(t, aliases.aliases, n)
	for i := range n {
		assert.Equal(t, ir.TypeID("type/end"), aliases.aliases[link(i)], "link %d", i)
	}
}

// TestDecoratorAliases_CostGrowsWithTheRegistry counts the turns the walks
// take over a chain of n decorators, asked of each from either end, at n, 2n
// and 4n, and holds their growth to the registry's: a question stops at the
// first decorator an earlier walk settled, where walking each chain to its end
// would take the square of n from the far end.
func TestDecoratorAliases_CostGrowsWithTheRegistry(t *testing.T) {
	t.Parallel()
	const n = 400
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
	for name, order := range orders {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := func(size int) int {
				aliases := newDecoratorAliases(chainOf(size, "type/end"))
				for _, i := range order(size) {
					require.Equal(t, ir.TypeID("type/end"), aliases.alias(link(i)))
				}
				return aliases.steps
			}
			small, double, large := steps(n), steps(2*n), steps(4*n)

			require.Positive(t, double-small, "the walks take more turns over a longer chain")
			assert.LessOrEqual(t, float64(large-double), 2.5*float64(double-small),
				"%d, %d and %d turns at %d, %d and %d decorators", small, double, large, n, 2*n, 4*n)
		})
	}
}
