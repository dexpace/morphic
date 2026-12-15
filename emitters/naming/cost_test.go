// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/internal/costtest"
)

// allocatedBytes returns the fewest bytes three runs of work allocate, read
// from the runtime's totals around each run.
func allocatedBytes(work func()) float64 {
	fewest := math.Inf(1)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		work()
		runtime.ReadMemStats(&after)
		fewest = min(fewest, float64(after.TotalAlloc-before.TotalAlloc))
	}
	return fewest
}

// serially runs the test on one processor, as the byte counts are the process's.
func serially(t *testing.T) {
	t.Helper()
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
}

// TestCompose_CostIsLinearInTheWords holds the bytes composing n, 2n and 4n
// words allocates to linear growth: building the identifier by concatenation,
// or copying it at each word, grows with the square. It counts bytes, so work
// that allocates nothing, such as reading the identifier again at each word,
// passes it. Not parallel: the count is the process's.
func TestCompose_CostIsLinearInTheWords(t *testing.T) {
	serially(t)
	tables := tablesOf(t)
	const n = 256
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]float64
	for i, size := range sizes {
		words := unspelled(slices.Repeat([]string{"word", "1", "2"}, size/3+1)[:size]...)
		counts[i] = allocatedBytes(func() { naming.Compose("", words, pascal, tables) })
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestRender_CostIsLinearInTheWords holds the bytes rendering a name of n, 2n
// and 4n words past its cap allocates, each word written by its name, to
// linear growth. Not parallel: the count is the process's.
func TestRender_CostIsLinearInTheWords(t *testing.T) {
	serially(t)
	tables := tablesOf(t)
	role := goField(t)
	role.PathCap = capAt(t, 110)
	const n = 256
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]float64
	for i, size := range sizes {
		name := nameOf(slices.Repeat([]string{"cafe\u0301", "1", "2"}, size/3+1)[:size]...)
		counts[i] = allocatedBytes(func() {
			_, err := naming.Render("", name, role, tables)
			require.NoError(t, err)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestResolve_CostIsLinearInMembersSharingAName holds the keys Resolve computes
// for n, 2n and 4n members all rendered Response to linear growth, each member
// one key for its name and the duplicates one for the suffix the counter gives
// them: a search for a suffix from 2 each time computes n(n-1)/2.
func TestResolve_CostIsLinearInMembersSharingAName(t *testing.T) {
	t.Parallel()
	for _, comparison := range []naming.Comparison{naming.Exact, naming.Folded} {
		scope, err := naming.NewScope(comparison, nil)
		require.NoError(t, err)
		const n = 100
		sizes := [3]int{n, 2 * n, 4 * n}
		var counts [3]int
		for i, size := range sizes {
			members := make([]naming.Member, size)
			for j := range members {
				members[j] = naming.Member{ID: fmt.Sprintf("type/%04d", j), Name: naming.Name{Neutral: "response"},
					Rendered: naming.Rendered{Identifier: "Response"}}
			}
			_, _, err := naming.Resolve(naming.CountingScope(scope, &counts[i]), tablesOf(t), members)
			require.NoError(t, err)
			require.Equal(t, 2*size-1, counts[i], "comparison %d: a key per name and one per suffix", comparison)
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "keys computed")
	}
}
