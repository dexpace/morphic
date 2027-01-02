// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/pathfold"
)

// trackedPathBytes is the bytes of path the manifests the tracked-path cost
// tests plan record.
const trackedPathBytes = 1 << 18

// trackingRoot returns a root holding a manifest recording count paths depth
// segments deep that differ from their first segment, of 32 bytes, each below
// it of width bytes, and an empty directory at the first path's first
// segment, which has planning gather what collides with every path's prefixes.
func trackingRoot(t *testing.T, depth, width, count int) *fakeMemoryVolume {
	t.Helper()
	tracked := make(map[string]string, count)
	tail := strings.Repeat("/"+strings.Repeat("s", width), depth-1)
	for index := range count {
		tracked[fmt.Sprintf("%032d", index)+tail] = marked("1")
	}
	memory := newFakeMemoryVolume(false).put(manifest.FileName, manifestOf(t, tracked))
	memory.directory(fmt.Sprintf("%032d", 0))
	return memory
}

// orphaningPlanBytes returns the fewest bytes planning every tracked path of
// memory away allocates, each dropped as nothing stands there.
func orphaningPlanBytes(t *testing.T, memory *fakeMemoryVolume) uint64 {
	t.Helper()
	return costtest.FewestBytesAllocated(func() {
		_, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
		require.NoError(t, err)
	})
}

// TestReconcile_CostOfTrackedPathsStaysAtTheirBytesWhateverTheirDepth holds the
// bytes planning allocates for a manifest of fixed size, recording paths 64,
// 128 and 256 segments deep that the root does not hold, within 1.5 times at
// every depth: spelling each prefix of a path whole, as exploring the root or
// gathering what collides with a directory does, grows with the depth times the
// path's bytes. Not parallel: the count is the process's.
func TestReconcile_CostOfTrackedPathsStaysAtTheirBytesWhateverTheirDepth(t *testing.T) {
	costtest.UseOneProcessor(t)
	depths := [3]int{64, 128, 256}
	var counts [3]uint64
	for i, depth := range depths {
		counts[i] = orphaningPlanBytes(t, trackingRoot(t, depth, 31, trackedPathBytes/(32*depth)))
	}
	assert.LessOrEqual(t, float64(counts[2]), 1.5*float64(counts[0]), "bytes allocated at depths %v: %v", depths, counts)
}

// assertBytesAnItem holds the bytes allocated for each of 4n items to 1.5 times
// those for each of n, counts being those of n, 2n and 4n: linear work allocates
// as many and quadratic work four times. It suits a plan of many maps, where
// costtest.AssertMarginalGrowth has no room: maps doubling between two of the
// sizes take the second step of linear work to within a hundredth of its limit.
func assertBytesAnItem(t *testing.T, sizes [3]int, counts [3]uint64) {
	t.Helper()
	assert.LessOrEqual(t, float64(counts[2])/float64(sizes[2]), 1.5*float64(counts[0])/float64(sizes[0]), "bytes allocated at %v: %v", sizes, counts)
}

// TestReconcile_CostOfTrackedPathsIsLinearInTheirCount holds the bytes planning a
// manifest listing n, 2n and 4n paths 256 segments deep allocates to linear
// growth. Not parallel: the count is the process's.
func TestReconcile_CostOfTrackedPathsIsLinearInTheirCount(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		counts[i] = orphaningPlanBytes(t, trackingRoot(t, 256, 1, count))
	}
	assertBytesAnItem(t, sizes, counts)
}

// TestReconcile_CostOfDeepPathsGrowsAsTheirDepth holds the bytes planning paths
// of 8,192 segments in all allocates, as chains 64, 128 and 256 deep on disk,
// to linear growth in the depth: resolving each directory above a path from the
// root again, or walking a chain once for each directory on it, grows faster.
// The linear growth is that of the paths' own bytes held in a listing for each
// directory, and os.Root's, which resolves each name a listing asks for from
// the root; what planning spells of a path below them stays flat, as
// TestReconcile_CostOfAFileThatExistsStaysAtItsPathsBytes holds. Not parallel:
// the count is the process's.
func TestReconcile_CostOfDeepPathsGrowsAsTheirDepth(t *testing.T) {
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
	held, tracked := make(map[string]string, files), make(map[string]string, files)
	for index := range files {
		filePath := chain + fmt.Sprintf("f%03d.go", index)
		held[filePath], tracked[filePath] = "1", marked("1")
		require.NoError(t, opened.WriteFile(filePath, []byte(marked("1")), 0o644))
	}
	require.NoError(t, opened.WriteFile(manifest.FileName, []byte(manifestOf(t, tracked)), 0o644))
	require.NoError(t, opened.Close())
	generated := generationHolding(held)
	return costtest.FewestBytesAllocated(func() {
		planned, _, planErr := filesync.Reconcile(t.Context(), directory, generated, inputs)
		require.NoError(t, planErr)
		require.True(t, filesync.Describe(planned).NoOp)
	}), len(chain) + len("f000.go")
}

// TestReconcile_CostOfAFileThatExistsStaysAtItsPathsBytes holds the bytes
// planning a regeneration allocates for each file more under one chain of
// directories that exist to maxBytesPerPathByte of its path's bytes, as the
// chain deepens and as its names lengthen, each alone. A path absent from the
// root ends at its first segment, so it shows nothing of the walk down one that
// exists. Not parallel: the count is the process's.
func TestReconcile_CostOfAFileThatExistsStaysAtItsPathsBytes(t *testing.T) {
	costtest.UseOneProcessor(t)
	const more = 32
	for _, chain := range []struct{ depth, width int }{{64, 8}, {128, 8}, {256, 8}, {64, 32}, {64, 128}} {
		one, _ := regeneratedChain(t, chain.depth, chain.width, 1)
		many, pathBytes := regeneratedChain(t, chain.depth, chain.width, 1+more)
		assert.LessOrEqual(t, (many-one)/more, uint64(maxBytesPerPathByte*pathBytes),
			"bytes planning a file more allocates, %d directories of %d bytes deep: one %d, %d more %d", chain.depth, chain.width, one, more, many)
	}
}

// TestReconcile_CostIsLinearInDirectoriesFoldingAlike holds the bytes planning a
// root of n, 2n and 4n empty directories whose names fold alike allocates to
// linear growth, where as many colliding directories are tracked or a path
// through them has as many children, or as many files are held under one of
// them: comparing each directory with each other or sorting every child again at
// each directory grows with the square. The names hold a letter past ASCII,
// whose decomposition each comparison allocates. Not parallel: the count is the
// process's.
func TestReconcile_CostIsLinearInDirectoriesFoldingAlike(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	for name, place := range map[string]func(index int, others []string, tracked, held map[string]string){
		"as many colliding directories tracked": func(index int, others []string, tracked, _ map[string]string) {
			tracked[others[index]+"/x.go"] = marked("1")
		},
		"as many children tracked": func(index int, others []string, tracked, _ map[string]string) {
			tracked[fmt.Sprintf("%s/x%03d.go", others[0], index)] = marked("1")
		},
		"as many files held": func(index int, others []string, _, held map[string]string) {
			held[fmt.Sprintf("%s/x%03d.go", others[0], index)] = "1"
		},
	} {
		t.Run(name, func(t *testing.T) {
			var counts [3]uint64
			for i, count := range sizes {
				memory := newFakeMemoryVolume(false)
				tracked, held := map[string]string{}, map[string]string{"kept.go": "1"}
				names := caseVariants(2 * count)
				for index := range names {
					names[index] = "\u00e9" + names[index]
				}
				for index := range count {
					memory.directory(names[index])
					place(index, names[count:], tracked, held)
				}
				memory.put(manifest.FileName, manifestOf(t, tracked))
				generated := generationHolding(held)
				counts[i] = costtest.FewestBytesAllocated(func() {
					described, _ := reconcileOn(t, memory, generated)
					require.False(t, described.NoOp, "the directories are removed")
				})
			}
			assertBytesAnItem(t, sizes, counts)
		})
	}
}

// TestReconcile_CostIsLinearInThePathsItReconciles holds the bytes planning n, 2n
// and 4n paths 128 deep allocates to linear growth. Not parallel: the count is
// the process's.
func TestReconcile_CostIsLinearInThePathsItReconciles(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 8
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		counts[i] = planBytes(t, deepRootOnDisk(t, 128, count), count)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestReconcile_CostIsLinearInTrackedPathsFoldingAlike holds the bytes planning a
// manifest recording n, 2n and 4n colliding paths, nothing of them on disk,
// allocates to linear growth: gathering what is known of the paths by copying
// what is known so far once for each grows with the square. Not parallel: the
// count is the process's.
func TestReconcile_CostIsLinearInTrackedPathsFoldingAlike(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, count := range sizes {
		tracked := map[string]string{"kept.go": marked("1")}
		for index, name := range caseVariants(count) {
			tracked["d/"+name] = marked(fmt.Sprint(index))
		}
		memory := newFakeMemoryVolume(false)
		memory.put(manifest.FileName, manifestOf(t, tracked))
		memory.put("kept.go", marked("1"))
		held := generationHolding(map[string]string{"kept.go": "1"})
		counts[i] = costtest.FewestBytesAllocated(func() {
			described, _ := reconcileOn(t, memory, held)
			require.Len(t, manifestFiles(t, described.Manifest), 1, "every other path is dropped")
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestReconcile_GathersAChainOnceForEveryPathBelowIt holds planning 64 files
// under one chain 256 deep to less than 12 times what one file there allocates:
// gathering what collides with every directory on the chain again for each file
// below it allocates about 18 times. Not parallel: the count is the
// process's.
func TestReconcile_GathersAChainOnceForEveryPathBelowIt(t *testing.T) {
	costtest.UseOneProcessor(t)
	one, many := chainBytes(t, 1), chainBytes(t, 64)
	assert.Less(t, many, 12*one, "bytes planning 64 files and one file under one chain")
}

// stubFoldingVolume models a volume that resolves an exact name directly and
// else the entry whose name takes the same key, as each kind of volume folds
// names less than pathfold.Fold does, counting SameFile calls.
type stubFoldingVolume struct {
	*fakeMemoryVolume

	keyOf         func(name string) string
	stored        map[string]string
	sameFileCalls int
}

func (v *stubFoldingVolume) Lstat(name string) (fs.FileInfo, error) {
	info, err := v.fakeMemoryVolume.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if stored, ok := v.stored[v.keyOf(name)]; ok {
			return v.fakeMemoryVolume.Lstat(stored)
		}
	}
	return info, err
}

func (v *stubFoldingVolume) SameFile(one, other fs.FileInfo) bool {
	v.sameFileCalls++
	return v.fakeMemoryVolume.SameFile(one, other)
}

// binaryNames returns count distinct names of as many places as tell them
// apart, each place written zero or one.
func binaryNames(count int, zero, one string) []string {
	places := 1
	for 1<<places < count {
		places++
	}
	names := make([]string, 0, count)
	for pattern := range count {
		var name strings.Builder
		for place := range places {
			name.WriteString([]string{zero, one}[pattern>>place&1])
		}
		names = append(names, name.String())
	}
	return names
}

// simpleFoldDecompose returns name's canonical decomposition with each rune
// mapped to the least rune in its unicode.SimpleFold equivalence class.
func simpleFoldDecompose(name string) string {
	return strings.Map(func(character rune) rune {
		lowest := character
		for folded := unicode.SimpleFold(character); folded != character; folded = unicode.SimpleFold(folded) {
			lowest = min(lowest, folded)
		}
		return lowest
	}, pathfold.Decompose(name))
}

// collidingNames is a directory of names that all fold alike, asked for by
// names it holds none of, on a volume that tells them apart by keyOf.
type collidingNames struct {
	name  string
	keyOf func(name string) string
	// variants returns what tells count of the names apart, and stored and
	// asked the name stored for each and the one asked for.
	variants      func(count int) []string
	stored, asked func(variant string) string
}

func collidingNamesByVolume() []collidingNames {
	sharpS := func(count int) []string { return binaryNames(count, "ss", "\u00df") }
	prefixed := func(prefix string) func(string) string {
		return func(variant string) string { return prefix + variant + ".go" }
	}
	upper := strings.NewReplacer("\u00df", "\u1e9e", "ss", "SS")
	upperPrefixed := func(prefix string) func(string) string {
		return func(variant string) string { return prefix + upper.Replace(variant) + ".go" }
	}
	lowerDecompose := func(name string) string { return strings.ToLower(pathfold.Decompose(name)) }
	upperDecompose := func(name string) string { return strings.Map(unicode.ToUpper, pathfold.Decompose(name)) }
	return []collidingNames{
		// A case-sensitive volume that joins normalizations, as APFS formatted
		// so is.
		{name: "normalization", keyOf: pathfold.Decompose, variants: caseVariants,
			stored: func(variant string) string { return "\u00e9" + variant }, asked: func(variant string) string { return "e\u0301" + variant }},
		// A volume lowering case and keeping sharp s from ss.
		{name: "sharp s", keyOf: lowerDecompose, variants: sharpS, stored: prefixed(""), asked: upperPrefixed("")},
		// A volume folding by Unicode's simple mappings, as APFS and HFS+ do,
		// each character asked for its class's other member.
		{name: "long s", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("s"), asked: prefixed("\u017f")},
		{name: "long s and sharp s", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("s"), asked: upperPrefixed("\u017f")},
		{name: "final sigma", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("\u03c3"), asked: prefixed("\u03c2")},
		{name: "micro sign", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("\u03bc"), asked: prefixed("\u00b5")},
		{name: "prosgegrammeni", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("\u03b9"), asked: upperPrefixed("\u1fbe")},
		{name: "ypogegrammeni", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("\u03b9"), asked: prefixed("\u0345")},
		{name: "theta symbol", keyOf: simpleFoldDecompose, variants: sharpS, stored: prefixed("\u03b8"), asked: prefixed("\u03f4")},
		// A volume uppercasing names by a table, as NTFS does, keeping the two
		// cases of sharp s apart.
		{name: "an uppercase table", keyOf: upperDecompose,
			variants: func(count int) []string { return binaryNames(count, "\u00df", "\u1e9e") }, stored: prefixed("a"), asked: prefixed("A")},
	}
}

// volumeAsked returns the volume names describes holding count of its names,
// and a manifest recording the name asked for each.
func volumeAsked(t *testing.T, names collidingNames, count int) *stubFoldingVolume {
	t.Helper()
	memory := newFakeMemoryVolume(false).put("kept.go", marked("1"))
	volume := &stubFoldingVolume{fakeMemoryVolume: memory, keyOf: names.keyOf, stored: make(map[string]string, count)}
	tracked := map[string]string{"kept.go": marked("1")}
	for _, variant := range names.variants(count) {
		stored := names.stored(variant)
		memory.put(stored, marked("1"))
		volume.stored[names.keyOf(stored)] = stored
		tracked[names.asked(variant)] = marked("1")
	}
	require.Len(t, volume.stored, count, "the volume tells the names apart")
	memory.put(manifest.FileName, manifestOf(t, tracked))
	return volume
}

// planAsked plans every asked name of volume pruned.
func planAsked(t *testing.T, volume *stubFoldingVolume, count int) {
	t.Helper()
	open := func(string) (filesync.Volume, error) { return volume, nil }
	planned, _, err := filesync.ReconcileOn(t.Context(), open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
	require.NoError(t, err)
	require.Len(t, filesync.Describe(planned).Prunes, count)
}

// TestReconcile_AsksTheVolumeOnlyWhereAPathLeads holds the calls planning n
// tracked names of one file makes, n directories folding as theirs beside it,
// to linear growth, and to one Lstat a name: a name is asked for in the
// directory its path reaches, where asking each directory for each name makes a
// product of the two.
func TestReconcile_AsksTheVolumeOnlyWhereAPathLeads(t *testing.T) {
	t.Parallel()
	const n = 32
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]int
	for i, count := range sizes {
		names := caseVariants(count)
		memory := newFakeMemoryVolume(false).put("kept.go", marked("1"))
		tracked := map[string]string{"kept.go": marked("1")}
		for index, directory := range names {
			memory.put(directory+"/"+strings.ToUpper(names[0]), "mine")
			tracked[names[0]+"/"+names[index]] = marked("1")
		}
		memory.put(manifest.FileName, manifestOf(t, tracked))
		described, _ := reconcileOn(t, memory, generationHolding(map[string]string{"kept.go": "1"}))
		require.Len(t, manifestFiles(t, described.Manifest), 1, "every other path is dropped")
		counts[i] = memory.calls["Lstat"]
		assert.LessOrEqual(t, counts[i], count+3, "Lstat calls planning %d names in %d directories", count, count)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "Lstat calls")
}

// TestReconcile_AsksForADirectorysNameOnce holds planning files of a directory
// tracked under another case of its name to asking the volume for that name
// once, not once a file, whether it finds the directory or none.
func TestReconcile_AsksForADirectorysNameOnce(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins).put("kept.go", marked("1"))
		tracked := map[string]string{"kept.go": marked("1")}
		for index := range 64 {
			memory.put(fmt.Sprintf("lib/f%02d.go", index), marked("1"))
			tracked[fmt.Sprintf("LIB/f%02d.go", index)] = marked("1")
		}
		memory.put(manifest.FileName, manifestOf(t, tracked))
		var asked int
		counting := &stubHookedVolume{fakeMemoryVolume: memory, before: func(method, name string) {
			if method == "Lstat" && name == "LIB" {
				asked++
			}
		}}
		_, _, err := filesync.ReconcileOn(t.Context(), counting.opener(), testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
		require.NoError(t, err, kind.name)
		assert.Equal(t, 1, asked, kind.name)
	}
}

// TestReconcile_AsksForACollidingNameOnce holds finding the entry each of n, 2n
// and 4n asked names resolves to, among as many that fold alike, to one
// SameFile call a name on each kind of volume: comparing each with every entry
// makes a product of the two.
func TestReconcile_AsksForACollidingNameOnce(t *testing.T) {
	t.Parallel()
	for _, names := range collidingNamesByVolume() {
		for _, count := range []int{32, 64, 128} {
			t.Run(fmt.Sprintf("%s/%d", names.name, count), func(t *testing.T) {
				t.Parallel()
				volume := volumeAsked(t, names, count)
				planAsked(t, volume, count)
				assert.Equal(t, count, volume.sameFileCalls)
			})
		}
	}
}

// TestReconcile_CostIsLinearInCollidingNamesAskedFor holds the bytes planning
// n, 2n and 4n such names allocates to linear growth: indexing the entries
// again for each name makes the same calls of the volume and allocates the
// product. Not parallel: the count is the process's.
func TestReconcile_CostIsLinearInCollidingNamesAskedFor(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 64
	sizes := [3]int{n, 2 * n, 4 * n}
	for _, names := range collidingNamesByVolume() {
		t.Run(names.name, func(t *testing.T) {
			var counts [3]uint64
			for i, count := range sizes {
				volume := volumeAsked(t, names, count)
				counts[i] = costtest.FewestBytesAllocated(func() { planAsked(t, volume, count) })
			}
			costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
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

// TestReconcile_FallsBackWhereANarrowerKeyDoesNotMatch holds resolving a name to
// falling back through uppercased decomposition, simple-folded decomposition,
// and remaining candidates when finer buckets are empty or miss, checking each
// candidate at most once.
func TestReconcile_FallsBackWhereANarrowerKeyDoesNotMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		asked        string
		target       string
		entries      []string
		wantSameFile int
	}{
		{
			name:         "empty decomposed matches via upperDecompose",
			entries:      []string{"\u00e9AA.go", "\u00e9aa.go"},
			asked:        "\u00e9aA.go",
			target:       "\u00e9aa.go",
			wantSameFile: 2,
		},
		{
			name:         "decomposed misses and upperDecompose skips already-checked",
			entries:      []string{"\u00e9AA.go", "\u00e9aa.go"},
			asked:        "e\u0301AA.go",
			target:       "\u00e9aa.go",
			wantSameFile: 2,
		},
		{
			name:         "upperDecompose misses and simpleFoldDecompose skips already-checked",
			entries:      []string{"\u00e9ßss.go", "\u00e9ßSS.go", "\u00e9ẞss.go"},
			asked:        "e\u0301ßss.go",
			target:       "\u00e9ẞss.go",
			wantSameFile: 3,
		},
		{
			name:         "all narrowing levels miss and full scan skips tried entries",
			entries:      []string{"\u00e9ßss.go", "\u00e9ßSS.go", "\u00e9ẞss.go", "\u00e9ẞß.go"},
			asked:        "e\u0301ßss.go",
			target:       "\u00e9ẞß.go",
			wantSameFile: 4,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			for _, name := range tc.entries {
				memory.put(name, marked("1"))
			}
			memory.put("kept.go", marked("1"))
			memory.put(manifest.FileName, manifestOf(t, map[string]string{
				"kept.go": marked("1"),
				tc.asked:  marked("1"),
			}))

			stub := &stubMappedAnswerVolume{
				fakeMemoryVolume: memory,
				asked:            tc.asked,
				target:           tc.target,
			}
			open := func(string) (filesync.Volume, error) { return stub, nil }
			planned, _, err := filesync.ReconcileOn(t.Context(), open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
			require.NoError(t, err)
			assert.Equal(t, []string{tc.asked}, filesync.Describe(planned).Prunes)
			assert.Equal(t, tc.wantSameFile, stub.sameFileCalls, "each candidate is checked at most once")
		})
	}
}

// stubOpenCountingVolume wraps a memory volume and counts Open calls per path.
type stubOpenCountingVolume struct {
	*fakeMemoryVolume

	opens map[string]int
}

func (v *stubOpenCountingVolume) Open(name string) (io.ReadCloser, error) {
	v.opens[name]++
	return v.fakeMemoryVolume.Open(name)
}

// TestReconcile_ReadsEachActualFileOnce holds reader.readFile to opening each
// actual file at most once even when several held and tracked paths resolve to
// it, in both Reconcile and Apply's second read.
func TestReconcile_ReadsEachActualFileOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tracked map[string]string
		held    map[string]string
		name    string
		joins   bool
	}{
		{
			name:    "case-sensitive held and tracked share path",
			joins:   false,
			tracked: map[string]string{"a.go": marked("1")},
			held:    map[string]string{"a.go": "2"},
		},
		{
			name:    "case-insensitive colliding paths resolve to one file",
			joins:   true,
			tracked: map[string]string{"a.go": marked("1"), "A.go": marked("1"), "a.GO": marked("1")},
			held:    map[string]string{"A.GO": "2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(tc.joins)
			memory.put("a.go", marked("1"))
			memory.put(manifest.FileName, manifestOf(t, tc.tracked))

			planStub := &stubOpenCountingVolume{fakeMemoryVolume: memory, opens: make(map[string]int)}
			openPlan := func(string) (filesync.Volume, error) { return planStub, nil }
			planned, _, err := filesync.ReconcileOn(t.Context(), openPlan, testRoot, generationHolding(tc.held), inputs)
			require.NoError(t, err)
			assert.Equal(t, 1, planStub.opens["a.go"], "Reconcile opens the actual file once across all paths")

			applyStub := &stubOpenCountingVolume{fakeMemoryVolume: memory, opens: make(map[string]int)}
			openApply := func(string) (filesync.Volume, error) { return applyStub, nil }
			require.NoError(t, filesync.ApplyOn(t.Context(), openApply, refuseToCreate, planned))
			assert.Equal(t, 1, applyStub.opens["a.go"], "Apply reads the actual file once across all observed paths")
		})
	}
}
