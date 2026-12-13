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

// chainOf builds a registry of size anonymous scalars, each decorating the
// next and the last decorating end, which the registry holds unless it is
// missing or empty.
func chainOf(size int, end ir.TypeID) ir.TypeRegistry {
	types := ir.TypeRegistry{}
	for i := range size {
		next := end
		if i+1 < size {
			next = link(i + 1)
		}
		types[link(i)] = &ir.Scalar{
			ID: link(i), Anonymous: true,
			Base: &ir.TypeRef{Target: next},
		}
	}
	if end != "" && end != missing && types[end] == nil {
		types[end] = &ir.Any{ID: end}
	}
	return types
}

// link names the index-th scalar of a chain.
func link(index int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/link-%d", index)) }

// TestDecoratorAliases_AnswerAlikeInEveryOrder asks one registry's aliases the
// same questions from each end. Build asks in the order a map ranges, which no
// test controls, and a walk settles the decorators it passes, so the second
// question of each order is answered from what the first left behind.
func TestDecoratorAliases_AnswerAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	emptyBase := chainOf(4, "")
	emptyBase[""] = &ir.Scalar{Anonymous: true, Base: &ir.TypeRef{Target: "type/end"}}
	emptyBase["type/end"] = &ir.Any{ID: "type/end"}
	tests := []struct {
		name      string
		types     ir.TypeRegistry
		wantAlias ir.TypeID
	}{
		{"a chain ending at a type", chainOf(4, "type/end"), "type/end"},
		{"a chain ending at a type the registry lacks", chainOf(4, missing), ""},
		{"a chain ending at an unset Base target", emptyBase, ""},
		{"a chain returning to its first decorator", chainOf(4, link(0)), ""},
		{"a chain returning to its last decorator", chainOf(4, link(3)), ""},
	}
	for _, tc := range tests {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}} {
			t.Run(fmt.Sprintf("%s, asked as %v", tc.name, order), func(t *testing.T) {
				t.Parallel()
				aliases := newDecoratorAliases(tc.types)
				for _, index := range order {
					assert.Equal(t, tc.wantAlias, aliases.alias(link(index)), "alias of link %d", index)
				}
			})
		}
	}
}

// TestDecoratorAliases_AWalkSettlesEveryDecoratorItPassed holds what keeps the
// walks of one registry to a step for each decorator: one question of a long
// chain's first decorator settles every decorator of the chain, whether the
// chain resolves, dangles, or cycles, so later questions hit the record.
func TestDecoratorAliases_AWalkSettlesEveryDecoratorItPassed(t *testing.T) {
	t.Parallel()
	const chainSize = 2_000
	cases := []struct {
		name      string
		end       ir.TypeID
		wantAlias ir.TypeID
	}{
		{"resolved chain", "type/end", "type/end"},
		{"dangling chain", missing, ""},
		{"cyclic chain", link(0), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			aliases := newDecoratorAliases(chainOf(chainSize, tc.end))

			assert.Equal(t, tc.wantAlias, aliases.alias(link(0)))
			assert.Len(t, aliases.aliases, chainSize)
			for i := range chainSize {
				settled, recorded := aliases.aliases[link(i)]
				require.True(t, recorded, "link %d must be recorded", i)
				assert.Equal(t, tc.wantAlias, settled, "link %d", i)
			}
		})
	}
	nonDecorators := newDecoratorAliases(ir.TypeRegistry{"type/end": &ir.Any{ID: "type/end"}})
	assert.Empty(t, nonDecorators.alias("type/end"))
	assert.Nil(t, nonDecorators.aliases, "non-decorators allocate no alias cache")
}

// TestDecoratorAliases_CostGrowsWithTheRegistry counts the turns the walks
// take over a chain of decorators, asked of each from either end across
// resolved, dangling and cyclic chains, at size, 2*size and 4*size, and holds
// their growth to the registry's.
func TestDecoratorAliases_CostGrowsWithTheRegistry(t *testing.T) {
	t.Parallel()
	const baseSize = 400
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
	chains := []struct {
		name      string
		end       ir.TypeID
		wantAlias ir.TypeID
	}{
		{"resolved chain", "type/end", "type/end"},
		{"dangling chain", missing, ""},
		{"cyclic chain", link(0), ""},
	}
	for _, chain := range chains {
		for name, order := range orders {
			t.Run(chain.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				steps := func(size int) int {
					aliases := newDecoratorAliases(chainOf(size, chain.end))
					for _, index := range order(size) {
						require.Equal(t, chain.wantAlias, aliases.alias(link(index)))
					}
					return aliases.steps
				}
				small, double, large := steps(baseSize), steps(2*baseSize), steps(4*baseSize)

				require.Positive(t, double-small, "the walks take more turns over a longer chain")
				assert.LessOrEqual(t, float64(large-double), 2.5*float64(double-small),
					"%d, %d and %d turns at %d, %d and %d decorators", small, double, large, baseSize, 2*baseSize, 4*baseSize)
			})
		}
	}
}
