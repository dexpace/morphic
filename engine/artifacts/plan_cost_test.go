// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/costtest"
)

// listedPathBytes is the bytes of path the manifests the listed-path cost
// tests plan list.
const listedPathBytes = 1 << 18

// listedRoot returns a root holding a manifest listing count paths depth
// segments deep that differ from their first segment, of 32 bytes, each below
// it of width bytes, and an empty directory at the first path's first
// segment, which has planning gather the spellings of every path's prefixes.
func listedRoot(t *testing.T, depth, width, count int) *memoryVolume {
	t.Helper()
	listed := make(map[string]string, count)
	tail := strings.Repeat("/"+strings.Repeat("s", width), depth-1)
	for index := range count {
		listed[fmt.Sprintf("%032d", index)+tail] = marked("1")
	}
	memory := newMemoryVolume(false).put(manifest.FileName, manifestOf(t, listed))
	memory.directory(fmt.Sprintf("%032d", 0))
	return memory
}

// listedPlanBytes returns the fewest bytes planning v's listed paths away
// allocates, each dropped as nothing stands there.
func listedPlanBytes(t *testing.T, memory *memoryVolume) uint64 {
	t.Helper()
	return costtest.FewestBytesAllocated(func() {
		_, _, err := artifacts.PlanOn(context.Background(), memory.opener(), root, generation(map[string]string{"kept.go": "1"}), inputs)
		require.NoError(t, err)
	})
}

// TestPlan_CostOfListedPathsStaysAtTheirBytesWhateverTheirDepth holds the
// bytes planning allocates for a manifest of fixed size, listing paths 64,
// 128 and 256 segments deep that the root does not hold, within 1.5 times at
// every depth: spelling each prefix of a path whole, as exploring the root or
// gathering the spellings of a directory does, grows with the depth times the
// path's bytes. Not parallel: the count is the process's.
func TestPlan_CostOfListedPathsStaysAtTheirBytesWhateverTheirDepth(t *testing.T) {
	costtest.UseOneProcessor(t)
	depths := [3]int{64, 128, 256}
	var counts [3]uint64
	for i, depth := range depths {
		counts[i] = listedPlanBytes(t, listedRoot(t, depth, 31, listedPathBytes/(32*depth)))
	}
	assert.LessOrEqual(t, float64(counts[2]), 1.5*float64(counts[0]), "bytes allocated at depths %v: %v", depths, counts)
}

// TestPlan_CostOfListedPathsIsLinearInTheirCount holds the bytes planning a
// manifest listing n, 2n and 4n paths 256 segments deep allocates to linear
// growth. Not parallel: the count is the process's.
func TestPlan_CostOfListedPathsIsLinearInTheirCount(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		counts[i] = listedPlanBytes(t, listedRoot(t, 256, 1, count))
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
