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

// TestUpgradeReport_CostIsLinearInWidthAndDepthWithMovedDefaults holds the
// bytes the report allocates when a default moves at every level of a nested
// chain and at as many leaves at the bottom (2*size findings) to linear growth:
// building a full root-to-leaf pointer per finding grows with their product.
// Not parallel: the count is the process's.
func TestUpgradeReport_CostIsLinearInWidthAndDepthWithMovedDefaults(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		beforeLeaves := make([]string, size)
		afterLeaves := make([]string, size)
		for leaf := range size {
			prefix := `"l` + strconv.Itoa(leaf) + `":`
			beforeLeaves[leaf] = prefix + "1"
			afterLeaves[leaf] = prefix + "2"
		}
		closing := strings.Repeat("}", size)
		beforeRaw := strings.Repeat(`{"leaf":1,"a":`, size) + "{" + strings.Join(beforeLeaves, ",") + "}" + closing
		afterRaw := strings.Repeat(`{"leaf":2,"a":`, size) + "{" + strings.Join(afterLeaves, ",") + "}" + closing
		counts[i] = reportBytesBetween(t, beforeRaw, afterRaw, 2*size)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestUpgradeReport_CostIsLinearUnderALongAncestorKey holds the bytes the
// report allocates when size defaults move beneath one ancestor key of length
// 32*size (4 KiB at n=128) to linear growth: copying or scanning the whole key
// per finding grows with the square of size. Not parallel: the count is the
// process's.
func TestUpgradeReport_CostIsLinearUnderALongAncestorKey(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		ancestor := strings.Repeat("k", 32*size)
		beforeLeaves := make([]string, size)
		afterLeaves := make([]string, size)
		for leaf := range size {
			prefix := `"l` + strconv.Itoa(leaf) + `":`
			beforeLeaves[leaf] = prefix + "1"
			afterLeaves[leaf] = prefix + "2"
		}
		beforeRaw := `{"` + ancestor + `":{` + strings.Join(beforeLeaves, ",") + `}}`
		afterRaw := `{"` + ancestor + `":{` + strings.Join(afterLeaves, ",") + `}}`
		counts[i] = reportBytesBetween(t, beforeRaw, afterRaw, size)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

type chainedOmitEmptyRaw struct {
	Next  *chainedOmitEmptyRaw `json:"next,omitempty"`
	Leaf  int                  `json:"leaf,omitzero"`
	Extra jsontext.Value       `json:",embed"`
}

func makeOmitEmptyRawChain(depth, leaf int) chainedOmitEmptyRaw {
	current := chainedOmitEmptyRaw{Leaf: leaf}
	for range depth {
		next := current
		current = chainedOmitEmptyRaw{Next: &next}
	}
	return current
}

// TestUpgradeReport_CostIsLinearInDepthOfOmitEmptyStructsWithRawFallback holds
// the bytes the report allocates for a chain of omitempty structs beside an
// embedded jsontext.Value fallback to linear growth: re-marshaling each
// omitempty field to test emptiness grows with the square of depth. Not
// parallel: the count is the process's.
func TestUpgradeReport_CostIsLinearInDepthOfOmitEmptyStructsWithRawFallback(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, depth := range sizes {
		before, err := options.Encode(makeOmitEmptyRawChain(depth, 1))
		require.NoError(t, err)
		after, err := options.Encode(makeOmitEmptyRawChain(depth, 2))
		require.NoError(t, err)
		counts[i] = costtest.FewestBytesAllocated(func() {
			report, reportErr := options.ReportBetween(before, after, 1, 2, behindCode)
			require.NoError(t, reportErr)
			require.Len(t, report, 1)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
