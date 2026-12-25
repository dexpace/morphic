// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/costtest"
)

// prunePlans returns runs plans, each of a root on disk holding count files
// of one directory a manifest records and a generation holding none of them,
// so applying it prunes them all.
func prunePlans(t *testing.T, count, runs int) []artifacts.WritePlan {
	t.Helper()
	on := map[string]string{"kept.go": marked("1")}
	for index := range count {
		on[fmt.Sprintf("d/f%06d.go", index)] = marked("1")
	}
	plans := make([]artifacts.WritePlan, 0, runs)
	for range runs {
		root := filepath.Join(t.TempDir(), "sdk")
		writeTree(t, root, on)
		writeTree(t, root, map[string]string{manifest.FileName: manifestOf(t, on)})
		planned, _, err := artifacts.Plan(context.Background(), root, generationHolding(map[string]string{"kept.go": "1"}), inputs)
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
		plans := prunePlans(t, size, costtest.AllocationRuns())
		var next int
		counts[i] = costtest.FewestBytesAllocated(func() {
			require.NoError(t, artifacts.Apply(context.Background(), plans[next]))
			next++
		})
		require.Equal(t, len(plans), next, "each run applies a plan of its own")
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// deepRootOnDisk writes count chains of depth directories on disk, a file at
// the foot of each that the manifest records, and returns the root; a
// generation holding none of them prunes them all.
func deepRootOnDisk(t *testing.T, depth, count int) string {
	t.Helper()
	on := map[string]string{"kept.go": marked("1")}
	for index := range count {
		on[fmt.Sprintf("p%d/", index)+strings.Repeat("a/", depth-2)+"f.go"] = marked("1")
	}
	root := filepath.Join(t.TempDir(), "sdk")
	writeTree(t, root, on)
	writeTree(t, root, map[string]string{manifest.FileName: manifestOf(t, on)})
	return root
}

// planBytes returns the fewest bytes planning root's prunes allocates.
func planBytes(t *testing.T, root string, prunes int) uint64 {
	t.Helper()
	return costtest.FewestBytesAllocated(func() {
		planned, _, err := artifacts.Plan(context.Background(), root, generationHolding(map[string]string{"kept.go": "1"}), inputs)
		require.NoError(t, err)
		require.Len(t, artifacts.Describe(planned).Prunes, prunes)
	})
}

// caseVariants returns count names of one length, each folding as every
// other: its letters in each pattern of upper and lower case.
func caseVariants(count int) []string {
	letters := 1
	for 1<<letters < count {
		letters++
	}
	names := make([]string, 0, count)
	for pattern := range count {
		var name strings.Builder
		for letter := range letters {
			name.WriteByte("aA"[pattern>>letter&1])
		}
		names = append(names, name.String()+".go")
	}
	return names
}

// TestApply_ReadsEachDirectoryAWritePassesThroughOnce holds applying writes
// under one directory 64 deep to reading each directory above them once in
// the run: reading every directory again for each write reads the depth
// times the writes.
func TestApply_ReadsEachDirectoryAWritePassesThroughOnce(t *testing.T) {
	t.Parallel()
	const depth, writes = 64, 100
	held := make(map[string]string, writes)
	for index := range writes {
		held[strings.Repeat("a/", depth-1)+fmt.Sprintf("f%03d.go", index)] = "1"
	}
	memory := newFakeMemoryVolume(false)
	plan := plannedOver(t, memory, held)
	before := memory.calls["Lstat"]
	require.NoError(t, applyOn(context.Background(), memory, plan))
	read := memory.calls["Lstat"] - before
	assert.LessOrEqual(t, read, depth+4*writes, "Lstat calls applying %d writes %d deep", writes, depth)
}

// chainBytes returns the bytes planning the prunes of files files under one
// chain 256 directories deep allocates.
func chainBytes(t *testing.T, files int) uint64 {
	t.Helper()
	on := map[string]string{"kept.go": marked("1")}
	for index := range files {
		on[strings.Repeat("a/", 255)+fmt.Sprintf("f%03d.go", index)] = marked("1")
	}
	root := filepath.Join(t.TempDir(), "sdk")
	writeTree(t, root, on)
	writeTree(t, root, map[string]string{manifest.FileName: manifestOf(t, on)})
	return planBytes(t, root, files)
}

// droppedPrefixPlan builds a root whose manifest records count absent paths
// under one prefix of depth directories, optionally holding those empty
// directories on the volume, and returns the volume and plan dropping them.
func droppedPrefixPlan(t *testing.T, depth, count int, withEmptyDirectories bool) (*fakeMemoryVolume, artifacts.WritePlan) {
	t.Helper()
	prefix := strings.Repeat("a/", depth-1)
	tracked := make(map[string]string, count+1)
	tracked["kept.go"] = marked("1")
	for index := range count {
		tracked[prefix+fmt.Sprintf("f%04d.go", index)] = marked("1")
	}
	memory := newFakeMemoryVolume(false).put("kept.go", marked("1")).put(manifest.FileName, manifestOf(t, tracked))
	if withEmptyDirectories {
		memory.directory(strings.TrimSuffix(prefix, "/"))
	}
	plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
	require.Len(t, manifestFiles(t, artifacts.Describe(plan).Manifest), 1, "every path under the prefix is dropped")
	return memory, plan
}

// TestApply_CostIsLinearInDroppedPathsUnderADeepPrefix holds applying a plan
// that drops many absent paths under one deep directory prefix to linear
// allocations and to one Lstat for each directory standing in it, whether the
// prefix is absent or holds empty directories: walking the ancestors of each
// dropped path grows with count times depth. Not parallel: the count is the
// process's.
func TestApply_CostIsLinearInDroppedPathsUnderADeepPrefix(t *testing.T) {
	costtest.UseOneProcessor(t)
	const depth, n = 64, 64
	sizes := [3]int{n, 2 * n, 4 * n}
	for _, tc := range []struct {
		name                 string
		withEmptyDirectories bool
	}{
		{name: "absent prefix", withEmptyDirectories: false},
		{name: "empty prefix directories", withEmptyDirectories: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var byteCounts [3]uint64
			for i, size := range sizes {
				base, plan := droppedPrefixPlan(t, depth, size, tc.withEmptyDirectories)
				runs := make([]*fakeMemoryVolume, costtest.AllocationRuns())
				for run := range runs {
					runs[run] = base.clone()
				}
				var next int
				byteCounts[i] = costtest.FewestBytesAllocated(func() {
					require.NoError(t, applyOn(t.Context(), runs[next], plan))
					next++
				})
				require.Equal(t, len(runs), next, "each run applies to a volume of its own")
				var standing int
				if tc.withEmptyDirectories {
					standing = depth - 1
				}
				assert.LessOrEqual(t, runs[0].calls["Lstat"], standing+8, "Lstat calls dropping %d paths %d deep", size, depth)
			}
			costtest.AssertMarginalGrowth(t, sizes, byteCounts, "bytes allocated")
		})
	}
}

// TestApply_LooksUpNoDirectoryOfAPathNothingStandsAt holds applying a plan that
// drops 40 paths, each under directories of its own, to as many Lstat calls at 64
// segments deep as at 128 and 256: each is a walk of its own on the disk, so
// looking up every directory such a path names costs the square of its depth.
func TestApply_LooksUpNoDirectoryOfAPathNothingStandsAt(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{64, 128, 256} {
		tracked := map[string]string{"kept.go": marked("1")}
		for index := range 40 {
			tracked[fmt.Sprintf("p%02d/", index)+strings.Repeat("a/", depth-2)+"f.go"] = marked("1")
		}
		memory := newFakeMemoryVolume(false).put("kept.go", marked("1")).put(manifest.FileName, manifestOf(t, tracked))
		plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
		planned := memory.calls["Lstat"]
		require.NoError(t, applyOn(t.Context(), memory, plan))
		assert.LessOrEqual(t, memory.calls["Lstat"]-planned, 8, "%d segments deep", depth)
	}
}
