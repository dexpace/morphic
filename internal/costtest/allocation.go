// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest

import (
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"testing"
)

// AllocationRuns returns how many times FewestBytesAllocated runs its work in
// this build, for work that takes an input of its own each time.
func AllocationRuns() int {
	var settings []debug.BuildSetting
	if info, ok := debug.ReadBuildInfo(); ok {
		settings = info.Settings
	}
	return allocationRuns(settings)
}

// allocationRuns is AllocationRuns in a build of settings: a collection or
// another goroutine can only raise one run's count, so the fewest is the
// work's own. Under the race detector a sync.Pool drops one Put in four at
// random, and what is dropped is allocated again, so work passing through a
// pool a few times, as encoding JSON does, needs more runs for one to drop
// nothing.
func allocationRuns(settings []debug.BuildSetting) int {
	if slices.Contains(settings, debug.BuildSetting{Key: "-race", Value: "true"}) {
		return 12
	}
	return 3
}

// FewestBytesAllocated returns the fewest bytes one of AllocationRuns runs of
// work allocates, read from the runtime's totals around each run. The totals
// are the process's, so a test reading them runs alone, on one processor as
// UseOneProcessor sets.
func FewestBytesAllocated(work func()) uint64 {
	fewest := uint64(math.MaxUint64)
	for range AllocationRuns() {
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
