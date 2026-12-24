// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/pathfold"
)

// listedPathBytes is the bytes of path the manifests the listed-path cost
// tests plan list.
const listedPathBytes = 1 << 18

// listedRoot returns a root holding a manifest listing count paths depth
// segments deep that differ from their first segment, of 32 bytes, each below
// it of width bytes, and an empty directory at the first path's first
// segment, which has planning gather the spellings of every path's prefixes.
func listedRoot(t *testing.T, depth, width, count int) *fakeMemoryVolume {
	t.Helper()
	listed := make(map[string]string, count)
	tail := strings.Repeat("/"+strings.Repeat("s", width), depth-1)
	for index := range count {
		listed[fmt.Sprintf("%032d", index)+tail] = marked("1")
	}
	memory := newFakeMemoryVolume(false).put(manifest.FileName, manifestOf(t, listed))
	memory.directory(fmt.Sprintf("%032d", 0))
	return memory
}

// listedPlanBytes returns the fewest bytes planning v's listed paths away
// allocates, each dropped as nothing stands there.
func listedPlanBytes(t *testing.T, memory *fakeMemoryVolume) uint64 {
	t.Helper()
	return costtest.FewestBytesAllocated(func() {
		_, _, err := artifacts.PlanOn(context.Background(), memory.opener(), testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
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

// TestPlan_CostOfDeepPathsGrowsAsTheirDepth holds the bytes planning paths of
// 8,192 segments in all allocates, as chains 64, 128 and 256 deep on disk, to
// linear growth in the depth: resolving each directory above a path from the
// root again, or walking a chain once for each directory on it, grows faster.
// The linear growth is that of the paths' own bytes held in a listing for each
// directory, and os.Root's, which resolves each name a listing asks for from
// the root; what planning spells of a path below them stays flat, as
// TestPlan_CostOfAFileThatExistsStaysAtItsPathsBytes holds. Not parallel: the
// count is the process's.
func TestPlan_CostOfDeepPathsGrowsAsTheirDepth(t *testing.T) {
	costtest.UseOneProcessor(t)
	const segments = 8192
	sizes := [3]int{64, 128, 256}
	var counts [3]uint64
	for i, depth := range sizes {
		counts[i] = planBytes(t, deepRootOnDisk(t, depth, segments/depth), segments/depth)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// maxBytesPerPathByte bounds what planning allocates for one file more under a
// chain of directories, for each byte of its path: os.Root's resolution of it
// for its reads, its fold and the entries it takes. Joining each prefix of the
// path whole, each time it is resolved, allocates more at every depth here,
// and more the deeper.
const maxBytesPerPathByte = 130

// regeneratedChain writes files files on disk under one chain of directories,
// each named by width bytes, the last at depth, with the manifest listing them,
// and returns the bytes planning the generation holding them all again
// allocates, which changes nothing, and the bytes of one path. It writes
// through an os.Root, which takes a path longer than the system's limit.
func regeneratedChain(t *testing.T, depth, width, files int) (uint64, int) {
	t.Helper()
	chain := strings.Repeat(strings.Repeat("s", width)+"/", depth-1)
	directory := t.TempDir()
	opened, err := os.OpenRoot(directory)
	require.NoError(t, err)
	require.NoError(t, opened.MkdirAll(strings.TrimSuffix(chain, "/"), 0o755))
	held, listed := make(map[string]string, files), make(map[string]string, files)
	for index := range files {
		spelled := chain + fmt.Sprintf("f%03d.go", index)
		held[spelled], listed[spelled] = "1", marked("1")
		require.NoError(t, opened.WriteFile(spelled, []byte(marked("1")), 0o644))
	}
	require.NoError(t, opened.WriteFile(manifest.FileName, []byte(manifestOf(t, listed)), 0o644))
	require.NoError(t, opened.Close())
	generated := generationHolding(held)
	return costtest.FewestBytesAllocated(func() {
		planned, _, planErr := artifacts.Plan(context.Background(), directory, generated, inputs)
		require.NoError(t, planErr)
		require.True(t, artifacts.Describe(planned).Nothing)
	}), len(chain) + len("f000.go")
}

// TestPlan_CostOfAFileThatExistsStaysAtItsPathsBytes holds the bytes planning
// a regeneration allocates for each file more under one chain of directories
// that exist to maxBytesPerPathByte of its path's bytes, as the chain deepens
// and as its names lengthen, each alone. A path absent from the root ends at
// its first segment, so it shows nothing of the walk down one that exists. Not
// parallel: the count is the process's.
func TestPlan_CostOfAFileThatExistsStaysAtItsPathsBytes(t *testing.T) {
	costtest.UseOneProcessor(t)
	const more = 32
	for _, chain := range []struct{ depth, width int }{{64, 8}, {128, 8}, {256, 8}, {64, 32}, {64, 128}} {
		one, _ := regeneratedChain(t, chain.depth, chain.width, 1)
		many, pathBytes := regeneratedChain(t, chain.depth, chain.width, 1+more)
		assert.LessOrEqual(t, (many-one)/more, uint64(maxBytesPerPathByte*pathBytes),
			"bytes planning a file more allocates, %d directories of %d bytes deep: one %d, %d more %d", chain.depth, chain.width, one, more, many)
	}
}

// TestPlan_CostIsLinearInDirectoriesFoldingAlike holds the bytes planning a
// root of n, 2n and 4n empty directories whose names fold alike allocates to
// linear growth, where as many spellings are listed or a path through them has
// as many children, or as many files are held under one of them: comparing each
// directory with each spelling, sorting every child again at each directory, or
// judging the directories again for each file grows with the square. The names
// hold a letter past ASCII, whose decomposition each comparison allocates. Not
// parallel: the count is the process's.
func TestPlan_CostIsLinearInDirectoriesFoldingAlike(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	for name, place := range map[string]func(index int, others []string, listed, held map[string]string){
		"as many spellings listed": func(index int, others []string, listed, _ map[string]string) {
			listed[others[index]+"/x.go"] = marked("1")
		},
		"as many children listed": func(index int, others []string, listed, _ map[string]string) {
			listed[fmt.Sprintf("%s/x%03d.go", others[0], index)] = marked("1")
		},
		"as many files held": func(index int, others []string, _, held map[string]string) {
			held[fmt.Sprintf("%s/x%03d.go", others[0], index)] = "1"
		},
	} {
		t.Run(name, func(t *testing.T) {
			var counts [3]uint64
			for i, count := range sizes {
				memory := newFakeMemoryVolume(false)
				listed, held := map[string]string{}, map[string]string{"kept.go": "1"}
				spellings := caseVariants(2 * count)
				for index := range spellings {
					spellings[index] = "\u00e9" + spellings[index]
				}
				for index := range count {
					memory.directory(spellings[index])
					place(index, spellings[count:], listed, held)
				}
				memory.put(manifest.FileName, manifestOf(t, listed))
				generated := generationHolding(held)
				counts[i] = costtest.FewestBytesAllocated(func() {
					described, _ := planOn(t, memory, generated)
					require.False(t, described.Nothing, "the directories are removed")
				})
			}
			costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
		})
	}
}

// TestPlan_CostIsLinearInThePathsItJudges holds the bytes planning n, 2n and
// 4n paths 128 deep allocates to linear growth. Not parallel: the count is
// the process's.
func TestPlan_CostIsLinearInThePathsItJudges(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 8
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		counts[i] = planBytes(t, deepRootOnDisk(t, 128, count), count)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestPlan_CostIsLinearInListedPathsFoldingAlike holds the bytes planning a
// manifest listing n, 2n and 4n spellings of one path, nothing of them on
// disk, allocates to linear growth: gathering what is known of the spellings
// by copying what is known so far once for each grows with the square. Not
// parallel: the count is the process's.
func TestPlan_CostIsLinearInListedPathsFoldingAlike(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		listed := map[string]string{"kept.go": marked("1")}
		for index, spelled := range caseVariants(count) {
			listed["d/"+spelled] = marked(fmt.Sprint(index))
		}
		memory := newFakeMemoryVolume(false)
		memory.put(manifest.FileName, manifestOf(t, listed))
		memory.put("kept.go", marked("1"))
		held := generationHolding(map[string]string{"kept.go": "1"})
		counts[i] = costtest.FewestBytesAllocated(func() {
			described, _ := planOn(t, memory, held)
			require.Len(t, described.Dropped, count)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestPlan_GathersAChainOnceForEveryPathBelowIt holds planning 64 files under
// one chain 256 deep to less than 12 times what one file there allocates:
// gathering the spellings of every directory on the chain again for each file
// below it allocates about 18 times. Not parallel: the count is the
// process's.
func TestPlan_GathersAChainOnceForEveryPathBelowIt(t *testing.T) {
	costtest.UseOneProcessor(t)
	one, many := chainBytes(t, 1), chainBytes(t, 64)
	assert.Less(t, many, 12*one, "bytes planning 64 files and one file under one chain")
}

// TestDirectoriesAbove_CostStaysFlatInSharedFiles holds directoriesAbove over
// 1 and 256 files sharing one chain 256 directories deep to allocating nearly
// the same bytes: appending every prefix of every path and sorting them grows
// with files times depth. Not parallel: the count is the process's.
func TestDirectoriesAbove_CostStaysFlatInSharedFiles(t *testing.T) {
	costtest.UseOneProcessor(t)
	chain := strings.Repeat("a/", 255)
	makePaths := func(files int) []string {
		paths := make([]string, files)
		for index := range files {
			paths[index] = chain + fmt.Sprintf("f%03d.go", index)
		}
		return paths
	}
	onePaths, manyPaths := makePaths(1), makePaths(256)
	one := costtest.FewestBytesAllocated(func() {
		require.Len(t, artifacts.DirectoriesAbove(onePaths), 256)
	})
	many := costtest.FewestBytesAllocated(func() {
		require.Len(t, artifacts.DirectoriesAbove(manyPaths), 256)
	})
	assert.Less(t, many, 2*one, "bytes collecting directories above 256 shared paths vs 1")
}

// stubDecomposeVolume models a case-sensitive, normalization-insensitive
// volume: exact names resolve directly, else names matching an entry's
// pathfold.Decompose resolve to that entry, counting SameFile calls.
type stubDecomposeVolume struct {
	*fakeMemoryVolume
	byDecompose   map[string]string
	sameFileCalls int
}

func (v *stubDecomposeVolume) Lstat(name string) (fs.FileInfo, error) {
	info, err := v.fakeMemoryVolume.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if actual, ok := v.byDecompose[pathfold.Decompose(name)]; ok {
			return v.fakeMemoryVolume.Lstat(actual)
		}
	}
	return info, err
}

func (v *stubDecomposeVolume) SameFile(one, other fs.FileInfo) bool {
	v.sameFileCalls++
	return v.fakeMemoryVolume.SameFile(one, other)
}

// TestPlan_AskVolumeMatchesDecomposedSpellingsInLinearTime holds askVolume over
// a case-sensitive, normalization-insensitive volume holding N NFC case
// variants queried by their NFD spellings to exactly N SameFile calls across
// sizes, avoiding a quadratic candidate scan.
func TestPlan_AskVolumeMatchesDecomposedSpellingsInLinearTime(t *testing.T) {
	t.Parallel()
	for _, count := range []int{32, 64, 128} {
		t.Run(fmt.Sprintf("n=%d", count), func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			byDecompose := make(map[string]string, count)
			listed := map[string]string{"kept.go": marked("1")}
			for _, variant := range caseVariants(count) {
				nfc := "\u00e9" + variant
				nfd := "e\u0301" + variant
				memory.put(nfc, marked("1"))
				byDecompose[pathfold.Decompose(nfc)] = nfc
				listed[nfd] = marked("1")
			}
			memory.put("kept.go", marked("1"))
			memory.put(manifest.FileName, manifestOf(t, listed))

			stub := &stubDecomposeVolume{fakeMemoryVolume: memory, byDecompose: byDecompose}
			open := func(string) (artifacts.Volume, error) { return stub, nil }
			planned, _, err := artifacts.PlanOn(t.Context(), open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
			require.NoError(t, err)
			assert.Len(t, artifacts.Describe(planned).Prunes, count)
			assert.Equal(t, count, stub.sameFileCalls, "each NFD spelling matches its NFC entry in one SameFile call")
		})
	}
}

// stubMappedAnswerVolume answers asked with target's FileInfo and counts
// SameFile comparisons.
type stubMappedAnswerVolume struct {
	*fakeMemoryVolume
	asked         string
	target        string
	sameFileCalls int
}

func (v *stubMappedAnswerVolume) Lstat(name string) (fs.FileInfo, error) {
	if name == v.asked {
		return v.fakeMemoryVolume.Lstat(v.target)
	}
	return v.fakeMemoryVolume.Lstat(name)
}

func (v *stubMappedAnswerVolume) SameFile(one, other fs.FileInfo) bool {
	v.sameFileCalls++
	return v.fakeMemoryVolume.SameFile(one, other)
}

// TestPlan_AskVolumeFallsBackWhenNarrowedDoesNotMatch holds askVolume to
// falling back to the remaining candidates when narrowed is empty or misses,
// without re-checking indices already checked in narrowed.
func TestPlan_AskVolumeFallsBackWhenNarrowedDoesNotMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		asked string
	}{
		{name: "empty narrowed matches second candidate", asked: "\u00e9aA.go"},
		{name: "non-empty narrowed misses and skips re-checking it", asked: "e\u0301AA.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			memory.put("\u00e9AA.go", marked("1"))
			memory.put("\u00e9aa.go", marked("1"))
			memory.put("kept.go", marked("1"))
			memory.put(manifest.FileName, manifestOf(t, map[string]string{
				"kept.go": marked("1"),
				tc.asked:  marked("1"),
			}))

			stub := &stubMappedAnswerVolume{
				fakeMemoryVolume: memory,
				asked:            tc.asked,
				target:           "\u00e9aa.go",
			}
			open := func(string) (artifacts.Volume, error) { return stub, nil }
			planned, _, err := artifacts.PlanOn(t.Context(), open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
			require.NoError(t, err)
			assert.Equal(t, []string{tc.asked}, artifacts.Describe(planned).Prunes)
			assert.Equal(t, 2, stub.sameFileCalls, "each candidate is checked at most once")
		})
	}
}
