// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servicectx_test

import (
	"fmt"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
)

// chainedParameter returns a path using a parameter through aliases aliases, one
// of which writes the description, and the end they name, which weighs 25: a
// mapping (1), name (5), q (2), in (3), query (6), schema (7) and the schema (1).
func chainedParameter(aliases int, description string) string {
	var b strings.Builder
	b.WriteString(`openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    get:
      parameters: [{$ref: '#/components/parameters/A0'}]
      responses: {"200": {description: ok}}
components:
  parameters:
`)
	for i := range aliases {
		fmt.Fprintf(&b, "    A%d: {$ref: '#/components/parameters/A%d'%s}\n", i, i+1, description)
	}
	fmt.Fprintf(&b, "    A%d: {name: q, in: query, schema: {type: string, maxLength: 3}}\n", aliases)
	return b.String()
}

// admittedUnder reports whether the use of the parameter through src's aliases
// resolves with its $refs' copies held to limit.
func admittedUnder(t *testing.T, src string, limit int) bool {
	t.Helper()
	serviceContext := loaded(t, src, budget.AtMost(limit))
	a, ok := serviceContext.Doc.Paths.Get("/a")
	require.True(t, ok)
	p, _, _ := servicectx.ResolveObjectRef[soa.Parameter](serviceContext, a.GetObject().Get().GetParameters()[0], "/paths/~1a/get/parameters/0")
	_, refused := serviceContext.ExpansionBudgetDiagnostic()
	require.Equal(t, p == nil, refused, "a copy resolves exactly when it is not refused, under %d", limit)
	return p != nil
}

// leastLimit returns the smallest budget under which src's use resolves, found
// by bisection: admission only ever grows with the budget.
func leastLimit(t *testing.T, src string) int {
	t.Helper()
	low, high := 0, 1000
	require.True(t, admittedUnder(t, src, high), "a budget of %d admits it", high)
	for low < high {
		mid := (low + high) / 2
		if admittedUnder(t, src, mid) {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return low
}

// TestDeclared_ChargesEachAliasWhatItWritesBesideItsRef pins the charge of one
// alias more or less in a chain, which is what the use copies of it: a mapping,
// and nothing for its $ref, whatever the $ref's length, where it writes nothing
// else; a mapping, description (12) and its value (3) where it writes a
// description. The end is charged the same at every length of the chain, so the
// least budget admitting the use grows by exactly that much for each alias.
func TestDeclared_ChargesEachAliasWhatItWritesBesideItsRef(t *testing.T) {
	t.Parallel()
	for name, hop := range map[string]struct {
		beside string
		weight int
	}{
		"a bare alias":                {"", 1},
		"an alias with a description": {", description: dd", 1 + 12 + 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			none := leastLimit(t, chainedParameter(0, hop.beside))
			assert.Equal(t, 25+1, none, "the end alone, weighing 25, and one for the use's own mapping")
			for _, aliases := range []int{1, 2, 10} {
				assert.Equal(t, none+aliases*hop.weight, leastLimit(t, chainedParameter(aliases, hop.beside)),
					"%d aliases", aliases)
			}
		})
	}
}

// TestDeclared_ReadsItsChainOnce pins what a use through a chain of aliases
// allocates: the chain's hops read once, into a slice of their count, and the
// nodes they copy. A use through sixteen times the aliases makes as many
// allocations, which growing the hops one at a time would not, and each alias
// more costs less than two hops, which reading the chain again for the copies
// it charges would. Not parallel: both counts are the process's.
func TestDeclared_ReadsItsChainOnce(t *testing.T) {
	type cost struct{ allocations, bytes float64 }
	costOf := func(aliases int) cost {
		serviceContext := loaded(t, chainedParameter(aliases, ""), budget.Unbounded())
		a, ok := serviceContext.Doc.Paths.Get("/a")
		require.True(t, ok)
		use := a.GetObject().Get().GetParameters()[0]
		var declared *soa.Parameter
		declare := func() {
			declared, _, _ = servicectx.ResolveObjectRef[soa.Parameter](serviceContext, use, "/paths/~1a/get/parameters/0")
		}
		allocations := testing.AllocsPerRun(20, declare)
		require.NotNil(t, declared, "%d aliases", aliases)
		var stats runtime.MemStats
		least := uint64(math.MaxUint64)
		for range 3 {
			runtime.ReadMemStats(&stats)
			before := stats.TotalAlloc
			declare()
			runtime.ReadMemStats(&stats)
			least = min(least, stats.TotalAlloc-before)
		}
		return cost{allocations: allocations, bytes: float64(least)}
	}
	short, long := costOf(16), costOf(256)
	assert.Equal(t, short.allocations, long.allocations, "allocations at 16 and 256 aliases")
	hop := reflect.TypeFor[refmodel.Hop[*soa.ReferencedParameter]]().Size()
	assert.Less(t, (long.bytes-short.bytes)/(256-16), float64(2*hop), "bytes at 16 and 256 aliases: %v, %v", short.bytes, long.bytes)
}
