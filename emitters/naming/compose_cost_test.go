// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"math"
	"runtime"
	"slices"
	"testing"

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
