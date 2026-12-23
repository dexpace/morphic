// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/internal/costtest"
)

// reportBytes returns the fewest bytes the report allocates reading raw's
// encoding twice, as two decodes of a configuration setting all of it hold it,
// and comparing the two.
func reportBytes(t *testing.T, raw string) uint64 {
	t.Helper()
	return reportBytesBetween(t, raw, raw, 0)
}

// reportBytesBetween returns the fewest bytes the report allocates comparing
// two configurations whose raw members are beforeRaw and afterRaw and writing
// the findings for the wantMoved defaults they hold differently. The encodings
// are made before, since the codec's pooled buffers, which the race detector
// drops at random, would make the count so.
func reportBytesBetween(t *testing.T, beforeRaw, afterRaw string, wantMoved int) uint64 {
	t.Helper()
	before, err := options.Encode(ordered{Rows: map[string]string{"k": "v"}, Raw: jsontext.Value(beforeRaw)})
	require.NoError(t, err)
	after := before
	if afterRaw != beforeRaw {
		after, err = options.Encode(ordered{Rows: map[string]string{"k": "v"}, Raw: jsontext.Value(afterRaw)})
		require.NoError(t, err)
	}
	return costtest.FewestBytesAllocated(func() {
		report, reportErr := options.ReportBetween(before, after, 1, 2, behindCode)
		require.NoError(t, reportErr)
		require.Len(t, report, wantMoved)
	})
}

// TestUpgradeReport_CostIsLinearInTheDepth holds the bytes the report allocates
// for a configuration whose member is nested n, 2n and 4n objects deep to
// linear growth: reading each object's text again at each level grows with the
// square. Not parallel: the count is the process's.
func TestUpgradeReport_CostIsLinearInTheDepth(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, depth := range sizes {
		counts[i] = reportBytes(t, strings.Repeat(`{"a":`, depth)+"1"+strings.Repeat("}", depth))
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestUpgradeReport_CostIsLinearInTheDepthWithAMovedDefault holds the bytes
// the report allocates when a default moves at depth n, 2n and 4n to linear
// growth: spelling the leaf's pointer by appending one token at a time grows
// with the square of the depth. Not parallel: the count is the process's.
func TestUpgradeReport_CostIsLinearInTheDepthWithAMovedDefault(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, depth := range sizes {
		open, closeBraces := strings.Repeat(`{"a":`, depth), strings.Repeat("}", depth)
		counts[i] = reportBytesBetween(t, open+"1"+closeBraces, open+"2"+closeBraces, 1)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestUpgradeReport_CostIsLinearInWidthAndDepthTogether holds the bytes the
// report allocates to linear growth as the configuration's member nests n, 2n
// and 4n objects deep with a leaf at every level and as many leaves again at
// the bottom: spelling each leaf's pointer whole grows with their product. Not
// parallel: the count is the process's.
func TestUpgradeReport_CostIsLinearInWidthAndDepthTogether(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		leaves := make([]string, size)
		for leaf := range leaves {
			leaves[leaf] = `"l` + strconv.Itoa(leaf) + `":1`
		}
		counts[i] = reportBytes(t, strings.Repeat(`{"leaf":1,"a":`, size)+"{"+strings.Join(leaves, ",")+"}"+strings.Repeat("}", size))
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
