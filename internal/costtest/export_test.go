// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest

import "runtime/debug"

// AllocationRunsIn is allocationRuns, for the external tests.
func AllocationRunsIn(settings []debug.BuildSetting) int { return allocationRuns(settings) }

// AssertLinearScalingOn is assertLinearScaling, for the external tests.
func AssertLinearScalingOn[N ~int | ~int64 | ~uint64 | ~float64](t testingT, sizes [3]int, counts [3]N, what string) {
	t.Helper()
	assertLinearScaling(t, sizes, counts, what)
}
