// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest

import (
	"math"
	"runtime"
	"testing"
)

// allocationRuns is how many times FewestBytesAllocated runs its work: a
// collection or another goroutine can only raise one run's count, so the
// fewest is the work's own.
const allocationRuns = 3

// FewestBytesAllocated returns the fewest bytes one of allocationRuns runs of
// work allocates, read from the runtime's totals around each run. The totals
// are the process's, so a test reading them runs alone, on one processor as
// UseOneProcessor sets.
func FewestBytesAllocated(work func()) uint64 {
	fewest := uint64(math.MaxUint64)
	for range allocationRuns {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		work()
		runtime.ReadMemStats(&after)
		fewest = min(fewest, after.TotalAlloc-before.TotalAlloc)
	}
	return fewest
}

// UseOneProcessor runs the rest of t on one processor, as the runtime's
// allocation totals are the process's, and restores the processors t found
// when it ends.
func UseOneProcessor(t *testing.T) {
	t.Helper()
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
}
