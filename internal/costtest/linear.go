// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testingT is the subset of *testing.T that assertMarginalGrowth relies on, so
// tests can exercise failure paths with a recording stub instead of aborting
// the real test.
type testingT interface {
	Helper()
	Errorf(format string, args ...any)
	FailNow()
}

// AssertMarginalGrowth holds three work counts measured at doubling sizes
// (n, 2n and 4n) to linear growth: the first step must grow
// (counts[0] < counts[1]), and the second step adds at most 2.5 times what the
// first does, where linear work adds twice and quadratic work four times.
func AssertMarginalGrowth[N ~int | ~int64 | ~uint64 | ~float64](t *testing.T, sizes [3]int, counts [3]N, what string) {
	t.Helper()
	assertMarginalGrowth(t, sizes, counts, what)
}

// assertMarginalGrowth checks the marginal growth invariant against t.
func assertMarginalGrowth[N ~int | ~int64 | ~uint64 | ~float64](t testingT, sizes [3]int, counts [3]N, what string) {
	t.Helper()
	require.Less(t, counts[0], counts[1], "%s grows from %d to %d: %v", what, sizes[0], sizes[1], counts)
	assert.LessOrEqual(t, float64(counts[2])-float64(counts[1]), 2.5*(float64(counts[1])-float64(counts[0])),
		"%s at %v: %v", what, sizes, counts)
}
