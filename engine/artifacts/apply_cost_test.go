// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/costtest"
)

// prunePlans returns runs plans, each of a root on disk holding count files
// of one directory a manifest lists and a generation holding none of them,
// so applying it prunes them all.
func prunePlans(t *testing.T, count, runs int) []artifacts.Planned {
	t.Helper()
	on := map[string]string{"kept.go": marked("1")}
	for index := range count {
		on[fmt.Sprintf("d/f%06d.go", index)] = marked("1")
	}
	plans := make([]artifacts.Planned, 0, runs)
	for range runs {
		root := filepath.Join(t.TempDir(), "sdk")
		writeTree(t, root, on)
		writeTree(t, root, map[string]string{manifest.FileName: manifestOf(t, on)})
		planned, _, err := artifacts.Plan(context.Background(), root, generation(map[string]string{"kept.go": "1"}), inputs)
		require.NoError(t, err)
		require.Len(t, artifacts.Describe(planned).Prunes, count)
		plans = append(plans, planned)
	}
	return plans
}

// TestApply_CostIsLinearInTheFilesItPrunes holds the bytes applying a plan
// that prunes n, 2n and 4n files of one directory allocates to linear growth:
// asking after each prune whether the directory is left empty by listing it
// whole grows with the square. Not parallel: the count is the process's.
func TestApply_CostIsLinearInTheFilesItPrunes(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 200
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		plans := prunePlans(t, size, 3)
		next := 0
		counts[i] = costtest.FewestBytesAllocated(func() {
			require.NoError(t, artifacts.Apply(context.Background(), plans[next]))
			next++
		})
		require.Equal(t, len(plans), next, "each run applies a plan of its own")
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
