// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/pathquote"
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
		report, reportErr := options.ReportBetween(jsontext.Value(`{}`), before, after, 1, 2, behindCode)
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
// growth: carrying each object's whole pointer to its members grows with the
// square of the depth. Not parallel: the count is the process's.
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
// the bottom: carrying each leaf's pointer whole grows with their product. Not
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
// building each finding's pointer whole grows with their product.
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
// 32*size (4 KiB at n=128) to linear growth: copying the whole key per finding
// grows with the square of size. A scan of the key copies nothing, so no count
// here sees one. Not parallel: the count is the process's.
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

// TestPointerTail_IsBoundedHoweverLongThePointer holds the end of a pointer a
// member is handed to one size however deep its place and however long the names
// above it, so reading it costs a member no more there. It holds nothing of what
// else the walk may come to hand a member.
func TestPointerTail_IsBoundedHoweverLongThePointer(t *testing.T) {
	t.Parallel()
	var pointer string
	for _, name := range []string{strings.Repeat("k", 4096), "", strings.Repeat("~é", 4096), "a/b", strings.Repeat("d", 60)} {
		for range 100 {
			pointer = options.PointerTail(pointer, name)
			assert.LessOrEqual(t, utf8.RuneCountInString(pointer), pathquote.MaxRunes+1)
		}
	}
}
