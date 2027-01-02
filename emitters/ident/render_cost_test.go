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

// TestRender_CostIsLinearInTheWords holds the bytes rendering a name of n, 2n
// and 4n words past its cap allocates, each word written by its name, to
// linear growth. It counts bytes, so work that allocates nothing, such as
// reading the identifier again at each word, passes it. Not parallel: the
// count is the process's.
func TestRender_CostIsLinearInTheWords(t *testing.T) {
	costtest.UseOneProcessor(t)
	tables := tablesOf(t)
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 110)
	const n = 256
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		name := nameOf(slices.Repeat([]string{"cafe\u0301", "1", "2"}, size/3+1)[:size]...)
		counts[i] = costtest.FewestBytesAllocated(func() {
			_, err := ident.Render("", name, role, tables)
			require.NoError(t, err)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
