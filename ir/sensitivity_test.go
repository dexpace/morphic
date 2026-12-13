// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// sensitivityChain builds a registry of n scalars, each based on the next and
// the last based on end, which the registry holds unless end is "type/missing",
// with the type sensitive marked Sensitive where it names one.
func sensitivityChain(n int, end, sensitive ir.TypeID) ir.TypeRegistry {
	types := ir.TypeRegistry{}
	for i := range n {
		next := end
		if i+1 < n {
			next = scalarAt(i + 1)
		}
		types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), next)
	}
	if end != "type/missing" && types[end] == nil {
		types[end] = &ir.Any{ID: end}
	}
	if sensitive != "" {
		types[sensitive].Common().Sensitive = true
	}
	return types
}

// TestSensitivityReader_FollowsTheBaseChain holds SensitivityReader to every
// relation a Base chain or composition can form, and to the non-base kinds,
// nil entries and cycles, matching the independent reachesSensitive oracle.
func TestSensitivityReader_FollowsTheBaseChain(t *testing.T) {
	t.Parallel()
	secret := irtest.ScalarOf("type/secret", "type/string")
	secret.Sensitive = true
	list := &ir.List{ID: "type/list", Sensitive: true, ElementType: ir.TypeRef{Target: "type/string"}}
	loopSensitive := irtest.ScalarOf("type/sens-loop-b", "type/sens-loop-a")
	loopSensitive.Sensitive = true
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		secret,
		list,
		irtest.ScalarOf("type/over-secret", secret.ID),
		irtest.ScalarOf("type/twice-over-secret", "type/over-secret"),
		irtest.ModelOf("type/over-sensitive-list", func(m *ir.Model) { m.Base = &ir.TypeRef{Target: list.ID} }),
		irtest.ModelOf("type/plain-model", nil),
		irtest.ScalarOf("type/plain", "type/string"),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/dangling", "type/missing"),
		irtest.ScalarOf("type/loop-a", "type/loop-b"),
		irtest.ScalarOf("type/loop-b", "type/loop-a"),
		irtest.ScalarOf("type/into-loop", "type/loop-a"),
		irtest.ScalarOf("type/sens-loop-a", "type/sens-loop-b"),
		loopSensitive,
		irtest.ScalarOf("type/into-sens-loop", "type/sens-loop-a"),
		irtest.ModelOf("type/mixes-sensitive-list", func(m *ir.Model) { m.Mixins = irtest.RefsTo(list.ID) }),
		irtest.ModelOf("type/implements-secret", func(m *ir.Model) { m.Implements = irtest.RefsTo(secret.ID) }),
		&ir.Union{ID: "type/union"},
		&ir.Enum{ID: "type/enum"},
		&ir.MapT{ID: "type/map"},
		&ir.Tuple{ID: "type/tuple"},
		&ir.Literal{ID: "type/literal"},
		&ir.External{ID: "type/external"},
		&ir.Any{ID: "type/any"},
	)
	doc.Types["type/nil"] = nil
	doc.Types["type/typed-nil-scalar"] = (*ir.Scalar)(nil)
	doc.Types["type/typed-nil-model"] = (*ir.Model)(nil)

	want := map[ir.TypeID]bool{
		"type/string":               false,
		"type/secret":               true,
		"type/list":                 true,
		"type/over-secret":          true,
		"type/twice-over-secret":    true,
		"type/over-sensitive-list":  true,
		"type/plain-model":          false,
		"type/plain":                false,
		"type/opaque":               false,
		"type/dangling":             false,
		"type/loop-a":               false,
		"type/loop-b":               false,
		"type/into-loop":            false,
		"type/sens-loop-a":          true,
		"type/sens-loop-b":          true,
		"type/into-sens-loop":       true,
		"type/mixes-sensitive-list": false,
		"type/implements-secret":    false,
		"type/union":                false,
		"type/enum":                 false,
		"type/map":                  false,
		"type/tuple":                false,
		"type/literal":              false,
		"type/external":             false,
		"type/any":                  false,
		"type/nil":                  false,
		"type/typed-nil-scalar":     false,
		"type/typed-nil-model":      false,
		"type/missing":              false,
	}

	reader := ir.NewSensitivityReader(doc.Types)
	got := make(map[ir.TypeID]bool, len(want))
	for id := range want {
		got[id] = reader.Sensitive(id)
		assert.Equal(t, reachesSensitive(doc.Types, id), got[id], "agrees with reachesSensitive on %s", id)
	}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
	assert.False(t, ir.NewSensitivityReader(nil).Sensitive("type/anything"), "a nil registry reports false")
	var zero ir.SensitivityReader
	assert.False(t, zero.Sensitive("type/anything"), "a zero reader reports false")
}

// TestSensitivityReader_AnswersAlikeInEveryOrder asks one reader every link of
// a chain, cycle or lasso in three orders so settled cache entries serve later
// questions and must agree with reachesSensitive.
func TestSensitivityReader_AnswersAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		types ir.TypeRegistry
		want  []bool
	}{
		{"a plain chain", sensitivityChain(4, "type/end", ""), []bool{false, false, false, false}},
		{"a chain ending at a sensitive type", sensitivityChain(4, "type/end", "type/end"), []bool{true, true, true, true}},
		{"a sensitive type in the middle", sensitivityChain(4, "type/end", scalarAt(2)), []bool{true, true, true, false}},
		{"a chain ending at a missing type", sensitivityChain(4, "type/missing", ""), []bool{false, false, false, false}},
		{"a plain cycle", sensitivityChain(4, scalarAt(0), ""), []bool{false, false, false, false}},
		{"a cycle with a sensitive type", sensitivityChain(4, scalarAt(0), scalarAt(2)), []bool{true, true, true, true}},
		{"a lasso into a plain cycle", sensitivityChain(4, scalarAt(2), ""), []bool{false, false, false, false}},
		{"a lasso into a sensitive cycle", sensitivityChain(4, scalarAt(2), scalarAt(3)), []bool{true, true, true, true}},
	}
	for _, tc := range tests {
		for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}} {
			t.Run(fmt.Sprintf("%s, asked as %v", tc.name, order), func(t *testing.T) {
				t.Parallel()
				reader := ir.NewSensitivityReader(tc.types)
				for _, i := range order {
					got := reader.Sensitive(scalarAt(i))
					assert.Equal(t, tc.want[i], got, "link %d", i)
					assert.Equal(t, reachesSensitive(tc.types, scalarAt(i)), got, "agrees with oracle on link %d", i)
				}
			})
		}
	}
}

// TestSensitivityReader_CostGrowsWithTheRegistry counts the turns Sensitive
// takes over a chain of n scalars, asked of each from either end, at n, 2n and
// 4n, and holds their growth to linear: a question stops at the first type an
// earlier walk settled, where walking each chain to its end would take the
// square of n from the far end.
func TestSensitivityReader_CostGrowsWithTheRegistry(t *testing.T) {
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
				reader := ir.NewSensitivityReader(sensitivityChain(size, "type/end", "type/end"))
				for _, i := range order(size) {
					require.True(t, reader.Sensitive(scalarAt(i)))
				}
				return reader.Steps()
			}
			small, double, large := steps(n), steps(2*n), steps(4*n)

			require.Positive(t, double-small, "the walks take more turns over a longer chain")
			assert.LessOrEqual(t, float64(large-double), 2.5*float64(double-small),
				"%d, %d and %d turns at %d, %d and %d scalars", small, double, large, n, 2*n, 4*n)
		})
	}
}

// TestSensitivityReader_AWalkSettlesEveryTypeItPassed holds that asking for
// the head of a long chain settles every link along it, so each later question
// on the chain takes one step from the cache.
func TestSensitivityReader_AWalkSettlesEveryTypeItPassed(t *testing.T) {
	t.Parallel()
	const n = 1_000
	reader := ir.NewSensitivityReader(sensitivityChain(n, "type/end", "type/end"))

	require.True(t, reader.Sensitive(scalarAt(0)))
	afterFirst := reader.Steps()
	require.Equal(t, n+1, afterFirst, "one turn per link and the end")

	for i := range n {
		before := reader.Steps()
		assert.True(t, reader.Sensitive(scalarAt(i)), "link %d", i)
		assert.Equal(t, 1, reader.Steps()-before, "link %d is answered from the cache in one step", i)
	}
}
