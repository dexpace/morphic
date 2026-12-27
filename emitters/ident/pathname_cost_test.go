// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/internal/costtest"
)

// TestRenderPathSegment_CostIsLinearInTheWords holds the bytes naming a path
// segment of n, 2n and 4n words past its byte limit allocates, each word
// holding a character written by its name, to linear growth: joining the words
// by concatenation grows with the square. It counts bytes, so work that
// allocates nothing passes it. Not parallel: the count is the process's.
func TestRenderPathSegment_CostIsLinearInTheWords(t *testing.T) {
	costtest.UseOneProcessor(t)
	tables := tablesOf(t)
	role := pathRole(t, "type", 110)
	const n = 256
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		name := nameOf(slices.Repeat([]string{"cafe\u0301", "1", "2"}, size/3+1)[:size]...)
		counts[i] = costtest.FewestBytesAllocated(func() {
			_, err := ident.RenderPathSegment(name, role, tables)
			require.NoError(t, err)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
