// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/internal/ctxtest"
)

// plannedOver plans held over memory, failing t on a Go error.
func plannedOver(t *testing.T, memory *fakeMemoryVolume, held map[string]string) filesync.Changeset {
	t.Helper()
	plan, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(held), inputs)
	require.NoError(t, err)
	return plan
}

// applyOn applies plan over memory.
func applyOn(ctx context.Context, memory *fakeMemoryVolume, plan filesync.Changeset) error {
	return filesync.ApplyOn(ctx, memory.opener(), refuseToCreate, plan)
}

// busyRoot is a root whose next plan takes every step: a pending manifest's
// temporary file left, a file to prune two deep, a dropped path holding an
// empty directory, an empty directory at a path the generation writes, and a
// write into a directory not made yet.
func busyRoot(t *testing.T) *fakeMemoryVolume {
	t.Helper()
	memory := newFakeMemoryVolume(false)
	memory.put(manifest.FileName, manifestOf(t, map[string]string{
		"old/deep/gone.go": marked("0"), "kept.go": marked("0"), "dropped/x.go": marked("0"),
	}))
	memory.put(manifest.PendingTemporaryName, `{"sche`)
	memory.put("old/deep/gone.go", marked("0"))
	memory.put("kept.go", marked("0"))
	memory.directory("dropped/x.go")
	memory.directory("docs")
	return memory
}

// busyGeneration is what busyRoot's plan writes.
func busyGeneration() map[string]string {
	return map[string]string{"kept.go": "1", "docs": "2", "new/deeper/a.go": "3"}
}

func TestApply_CarriesOutEveryStep(t *testing.T) {
	t.Parallel()
	memory := busyRoot(t)
	plan := plannedOver(t, memory, busyGeneration())
	closed := memory.calls["Close"]
	require.NoError(t, applyOn(t.Context(), memory, plan))
	assert.Equal(t, closed+1, memory.calls["Close"], "a finished run closes the root it opened")

	want := map[string]string{
		manifest.FileName: "", "kept.go": marked("1"), "docs": marked("2"), "new": "", "new/deeper": "",
		"new/deeper/a.go": marked("3"),
	}
	got := map[string]string{}
	for actual, entry := range memory.entries {
		got[actual] = string(entry.content)
		if actual == manifest.FileName {
			got[actual] = ""
		}
	}
	assert.Equal(t, want, got, "pruned and removed what the plan drops, wrote what it holds, left no record")
	assert.Equal(t, digestOf(marked("3")), manifestFiles(t, memory.entries[manifest.FileName].content)["new/deeper/a.go"])

	again := plannedOver(t, memory, busyGeneration())
	assert.True(t, filesync.Describe(again).NoOp, "the run after it does nothing")
	memory.operations = 0
	require.NoError(t, applyOn(t.Context(), memory, again))
	assert.Zero(t, memory.operations, "a plan that changes nothing does nothing")
}

// TestApply_MakesItsOperationsInOrder holds every operation of a run to the
// order docs/emitters/write-integrate.md gives applying: each prune in byte
// order with the directories it empties, each dropped path, the directory at a
// write's path, the directories it needs and the write, each directory changed synced in byte order, and the
// manifest, then the pending manifest's removal, each synced after it.
func TestApply_MakesItsOperationsInOrder(t *testing.T) {
	t.Parallel()
	memory := busyRoot(t)
	memory.put(manifest.FileName, manifestOf(t, map[string]string{
		"old/deep/gone.go": marked("0"), "old/gone.go": marked("0"), "kept.go": marked("0"),
		"dropped/x.go": marked("0"), "absent/y.go": marked("0"),
	}))
	memory.put("old/gone.go", marked("0"))
	memory.directory("absent")
	plan := plannedOver(t, memory, busyGeneration())

	var made []string
	recording := &stubHookedVolume{fakeMemoryVolume: memory, before: func(method, name string) {
		switch method {
		case "Remove", "Mkdir", "Replace", "Sync":
			made = append(made, method+" "+name)
		}
	}}
	require.NoError(t, filesync.ApplyOn(t.Context(), recording.opener(), refuseToCreate, plan))
	assert.Equal(t, []string{
		"Remove " + manifest.PendingTemporaryName, "Replace " + manifest.PendingName, "Sync .",
		"Remove old/deep/gone.go", "Remove old/deep", "Remove old/gone.go", "Remove old",
		"Remove absent", "Remove dropped/x.go", "Remove dropped",
		"Remove docs", "Replace docs",
		"Replace kept.go", "Mkdir new", "Mkdir new/deeper", "Replace new/deeper/a.go",
		"Sync .", "Sync dropped", "Sync new", "Sync new/deeper", "Sync old", "Sync old/deep",
		"Replace " + manifest.FileName, "Sync .", "Remove " + manifest.PendingName, "Sync .",
	}, made)
}

func TestApply_RefusesWhatOnlyPlanBuilds(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	plan := plannedOver(t, memory, map[string]string{"a.go": "1"})

	require.ErrorContains(t, filesync.ApplyOn(nilContext(), memory.opener(), refuseToCreate, plan), "nil context")
	require.ErrorContains(t, applyOn(t.Context(), memory, filesync.Changeset{}), "zero Changeset")
	done, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, applyOn(done, memory, plan), context.Canceled)
	assert.Zero(t, memory.operations)
}

// nilContext returns a nil context, which a caller must not hand Apply.
func nilContext() context.Context { return nil }

func TestApply_DoesNothingForARefusedPlan(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false).put("a.go", "mine")
	plan, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.NoError(t, err)
	require.Equal(t, []string{filesync.CodeManifestAbsent, filesync.CodeArtifactWouldOverwrite + " a.go"}, placed(findings))
	require.NoError(t, applyOn(t.Context(), memory, plan))
	assert.Zero(t, memory.operations)
	assert.Equal(t, "mine", string(memory.entries["a.go"].content))
}

func TestApply_RefusesARootChangedSinceItsPlan(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(memory *fakeMemoryVolume){
		"a file rewritten":                               func(memory *fakeMemoryVolume) { memory.put("kept.go", "mine") },
		"a file where none stood":                        func(memory *fakeMemoryVolume) { memory.put("new/deeper/a.go", "mine") },
		"a file above a generated path":                  func(memory *fakeMemoryVolume) { memory.put("new", "mine") },
		"the manifest rewritten":                         func(memory *fakeMemoryVolume) { memory.put(manifest.FileName, manifestOf(t, nil)) },
		"a pending manifest written":                     func(memory *fakeMemoryVolume) { memory.put(manifest.PendingName, pendingOf(t, nil)) },
		"the temporary file gone":                        func(memory *fakeMemoryVolume) { delete(memory.entries, manifest.PendingTemporaryName) },
		"a directory where a file stood":                 func(memory *fakeMemoryVolume) { delete(memory.entries, "kept.go"); memory.directory("kept.go") },
		"a file where a directory stood":                 func(memory *fakeMemoryVolume) { delete(memory.entries, "docs"); memory.put("docs", "mine") },
		"a symlink where a dropped path goes":            func(memory *fakeMemoryVolume) { delete(memory.entries, "dropped/x.go"); memory.symlink("dropped/x.go") },
		"a file at a colliding path of a generated path": func(memory *fakeMemoryVolume) { memory.put("Kept.go", "mine") },
		"a directory at a colliding path of a new one":   func(memory *fakeMemoryVolume) { memory.directory("New") },
		"a file at a colliding path of a dropped path":   func(memory *fakeMemoryVolume) { memory.put("Dropped/x.go", "mine") },
		"a file at a write's temporary name":             func(memory *fakeMemoryVolume) { memory.put(manifest.TemporaryName, "mine") },
		"a directory at a write's temporary name":        func(memory *fakeMemoryVolume) { memory.directory(manifest.TemporaryName) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory := busyRoot(t)
			plan := plannedOver(t, memory, busyGeneration())
			change(memory)
			before, closed := memory.key(), memory.calls["Close"]
			err := applyOn(t.Context(), memory, plan)
			require.ErrorIs(t, err, filesync.ErrRootChanged)
			assert.Equal(t, before, memory.key(), "step 1 writes nothing")
			assert.Equal(t, closed+1, memory.calls["Close"], "a refused run closes the root it opened")
		})
	}
}

// TestApply_RefusesAReservedFileRewrittenSinceItsPlan holds each file the engine
// keeps at the root, a manifest, a pending manifest and the temporary file of
// either, to the bytes planning read there: another run's record or its
// owner's file put in its place is left as it is.
func TestApply_RefusesAReservedFileRewrittenSinceItsPlan(t *testing.T) {
	t.Parallel()
	recorded := map[string][]string{"kept.go": {marked("0")}}
	for name, content := range map[string]string{
		manifest.FileName: manifestOf(t, nil), manifest.PendingName: pendingOf(t, nil), manifest.PendingTemporaryName: "mine",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory := busyRoot(t).put(manifest.PendingName, pendingOf(t, recorded))
			plan := plannedOver(t, memory, busyGeneration())
			memory.put(name, content)
			err := applyOn(t.Context(), memory, plan)
			require.ErrorIs(t, err, filesync.ErrRootChanged)
			require.EqualError(t, err, `apply "go" under "/sdk": `+strconv.Quote(name)+" no longer holds what was read there: "+
				"the output root changed since its writes were planned; run again to plan them afresh")
			assert.Zero(t, memory.operations, "step 1 writes nothing")
			assert.Equal(t, content, string(memory.entries[name].content))
		})
	}
}

// TestApply_KeepsAFileSavedAtATemporaryNameSinceItsPlan holds a file an owner
// saves at the name a write goes through, between the plan and the run applying
// it, to staying theirs: the run is refused before its pending manifest would
// have the next one take the file for a leftover, and the next plan is refused
// for it until its owner moves it.
func TestApply_KeepsAFileSavedAtATemporaryNameSinceItsPlan(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		plan := plannedOver(t, memory, map[string]string{"f.txt": "1"})
		memory.put(manifest.TemporaryName, "mine")
		require.ErrorIs(t, applyOn(t.Context(), memory, plan), filesync.ErrRootChanged, kind.name)
		assert.Zero(t, memory.operations, kind.name)

		require.True(t, plannedOver(t, memory, map[string]string{"f.txt": "1"}).Blocked(), kind.name)
		assert.Equal(t, "mine", string(memory.entries[manifest.TemporaryName].content), kind.name)

		delete(memory.entries, manifest.TemporaryName)
		require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, map[string]string{"f.txt": "1"})), kind.name)
		assert.Equal(t, marked("1"), string(memory.entries["f.txt"].content), kind.name)
	}
}

// TestApply_RefusesACollidingDirectoryGoneSinceItsPlan holds step 1 to what
// stood under a colliding path of a directory a generated path passes through
// when planning read the root, which no decision reads as a path: an empty
// directory the plan removes, gone by the time it is applied.
func TestApply_RefusesACollidingDirectoryGoneSinceItsPlan(t *testing.T) {
	t.Parallel()
	memory := busyRoot(t)
	memory.directory("New")
	plan := plannedOver(t, memory, busyGeneration())
	require.Contains(t, filesync.Describe(plan).DroppedDirectories, "New", "the plan removes the empty directory")
	delete(memory.entries, "New")

	err := applyOn(t.Context(), memory, plan)
	require.ErrorIs(t, err, filesync.ErrRootChanged)
	assert.ErrorContains(t, err, `entry at "New", colliding with a planned path, changed since`)
	assert.Zero(t, memory.operations, "step 1 writes nothing")
}

// orderRuns is how many times a test asks for an outcome that must not follow a
// map's order. One that does is right in some share of the runs, and right in
// all of 128 by chance about never.
const orderRuns = 128

// TestApply_NamesTheFirstCollidingPathChangedSinceItsPlan holds the entry a
// changed root is refused for to the first in byte order of its folded path, on
// every run, where several colliding entries of several paths came since the
// plan.
func TestApply_NamesTheFirstCollidingPathChangedSinceItsPlan(t *testing.T) {
	t.Parallel()
	for range orderRuns {
		memory := busyRoot(t)
		plan := plannedOver(t, memory, busyGeneration())
		for _, colliding := range []string{"OLD", "NEW", "Kept.go", "Dropped", "DOCS"} {
			memory.put(colliding, "mine")
		}
		err := applyOn(t.Context(), memory, plan)
		require.ErrorIs(t, err, filesync.ErrRootChanged)
		require.ErrorContains(t, err, `entry at "DOCS", colliding with a planned path, changed since`)
	}
}

// TestApply_NamesTheFirstChangedOfEntriesFoldingAlike holds the entry named to
// the first in byte order among those one folded path gained, lost or saw take
// another kind since the plan, where New/ was the one entry beside new/.
func TestApply_NamesTheFirstChangedOfEntriesFoldingAlike(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		gone  bool
		files []string
		named string
	}{
		"two came around it":               {files: []string{"nEW", "NEW"}, named: "NEW"},
		"one came after it":                {files: []string{"nEW"}, named: "nEW"},
		"it went":                          {gone: true, named: "New"},
		"it went and one came before it":   {gone: true, files: []string{"NEW"}, named: "NEW"},
		"it went and one came after it":    {gone: true, files: []string{"nEW"}, named: "New"},
		"a file came in place of it":       {gone: true, files: []string{"New"}, named: "New"},
		"a file came in its place, beside": {gone: true, files: []string{"New", "nEW"}, named: "New"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory := busyRoot(t)
			memory.directory("New")
			plan := plannedOver(t, memory, busyGeneration())
			if tc.gone {
				delete(memory.entries, "New")
			}
			for _, file := range tc.files {
				memory.put(file, "mine")
			}
			err := applyOn(t.Context(), memory, plan)
			require.ErrorIs(t, err, filesync.ErrRootChanged)
			assert.ErrorContains(t, err, "entry at "+strconv.Quote(tc.named)+", colliding with a planned path, changed since")
		})
	}
}

// TestApply_NamesTheFirstPathInByteOrder holds the path an error names, where
// several are at fault, to the first in byte order on every run: of the paths
// that changed since the plan, of the files that cannot be read again, and of
// the directories the run changed that cannot be synced.
func TestApply_NamesTheFirstPathInByteOrder(t *testing.T) {
	t.Parallel()
	held := map[string]string{"a/x.go": "1", "b/y.go": "1", "c/z.go": "1", "d.go": "1"}
	written := map[string]string{"a/x.go": marked("0"), "b/y.go": marked("0"), "c/z.go": marked("0"), "d.go": marked("0")}
	for _, tc := range []struct {
		name  string
		fault func(memory *fakeMemoryVolume)
		want  string
	}{
		{name: "changed since the plan", want: `"a/x.go" no longer holds what was read there`, fault: func(memory *fakeMemoryVolume) {
			for saved := range written {
				memory.put(saved, "mine")
			}
		}},
		{name: "unreadable since the plan", want: `read "a/x.go": `, fault: func(memory *fakeMemoryVolume) {
			memory.fail["Open"] = 2 // the first after the manifest
		}},
		{name: "unsynced once written", want: `sync "a": `, fault: func(memory *fakeMemoryVolume) {
			memory.fail["Sync"] = 3 // the first after the root's, once for the pending manifest and once as changed
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range orderRuns {
				memory := newFakeMemoryVolume(false)
				rootTracking(written, written)(t, memory)
				plan := plannedOver(t, memory, held)
				memory.calls = map[string]int{}
				tc.fault(memory)
				require.ErrorContains(t, applyOn(t.Context(), memory, plan), tc.want)
			}
		})
	}
}

func TestApply_RefusesContentChangedSinceItsPlan(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	held := generationHolding(map[string]string{"a.go": "1"})
	plan, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
	require.NoError(t, err)
	held.Artifacts[0].Content[len(held.Artifacts[0].Content)-1] = '2'

	err = applyOn(t.Context(), memory, plan)
	require.ErrorContains(t, err, `the content of "a.go" changed since its write was planned`)
	require.NotErrorIs(t, err, filesync.ErrRootChanged)
	assert.Zero(t, memory.operations)
}

// TestApply_WritesContentWhoseDigestHolds holds content changed since its plan
// in line endings alone, which manifest.Digest normalizes away, to being
// written, as the manifest records it alike.
func TestApply_WritesContentWhoseDigestHolds(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	held := emitters.TargetOutput{Target: testTarget, Configuration: emitters.Configuration{Version: 1, Canonical: "{}"},
		Artifacts: []emitters.Artifact{{Path: "a.txt", Content: []byte("x\r\n"), Header: emitters.HeaderNone}}}
	plan, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
	require.NoError(t, err)
	copy(held.Artifacts[0].Content, "x\n\n")

	require.NoError(t, applyOn(t.Context(), memory, plan))
	assert.Equal(t, "x\n\n", string(memory.entries["a.txt"].content))
	again, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
	require.NoError(t, err)
	assert.True(t, filesync.Describe(again).NoOp)
}

func TestApply_RefusesWhatStandsInAWritesWayByThen(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		between func(memory *fakeMemoryVolume)
		after   func(memory *fakeMemoryVolume)
		says    string
	}{
		"a file put in an empty directory at the path": {
			between: func(memory *fakeMemoryVolume) { memory.put("docs/mine.txt", "mine") },
			says:    `the directory "docs" holds something by now, in the way of writing it: `,
		},
		"an empty directory made in one": {
			between: func(memory *fakeMemoryVolume) { memory.directory("docs/mine") },
			says:    `the directory "docs" holds something by now, in the way of writing it: `,
		},
		"a file where a directory goes, put once the pending manifest lands": {
			after: func(memory *fakeMemoryVolume) {
				if _, err := memory.resolve(manifest.PendingName); err == nil {
					if _, err = memory.resolve("new"); err != nil {
						memory.put("new", "mine")
					}
				}
			},
			says: `"new" is no directory, in the way of writing "new/deeper/a.go": `,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory := busyRoot(t)
			plan := plannedOver(t, memory, busyGeneration())
			if tc.between != nil {
				tc.between(memory)
			}
			memory.afterOperation = tc.after
			err := applyOn(t.Context(), memory, plan)
			require.ErrorIs(t, err, filesync.ErrRootChanged)
			assert.ErrorContains(t, err, tc.says)
			if tc.between != nil {
				assert.Len(t, memory.entriesIn("docs"), 1, "what its owner put there is left")
			}
			_, findings := planOn(t, memory, generationHolding(busyGeneration()))
			assert.NotEmpty(t, findings, "the next plan names what is in the way")
		})
	}
}

// TestApply_PassesOverWhatAnOwnerDidBetweenItsOperations holds the removals
// going up to the tree as it stands: a directory an owner removed is passed
// over, a file standing where a directory was ends the walk, and a symlink an
// owner put at a pruned path once the pending manifest landed stays.
func TestApply_PassesOverWhatAnOwnerDidBetweenItsOperations(t *testing.T) {
	t.Parallel()
	memory := busyRoot(t)
	memory.directory("dropped/x.go/sub")
	plan := plannedOver(t, memory, busyGeneration())
	memory.afterOperation = func(current *fakeMemoryVolume) {
		if _, resolveErr := current.resolve("old/deep/gone.go"); resolveErr != nil {
			delete(current.entries, "old/deep")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), memory, plan))
	_, err := memory.resolve("old")
	require.ErrorIs(t, err, fs.ErrNotExist, "the walk passed over a directory already gone")
	_, err = memory.resolve("dropped/x.go/sub")
	require.NoError(t, err, "a directory holding something stays")

	replaced := busyRoot(t)
	plan = plannedOver(t, replaced, busyGeneration())
	replaced.afterOperation = func(current *fakeMemoryVolume) {
		if _, resolveErr := current.resolve("old/deep/gone.go"); resolveErr != nil {
			delete(current.entries, "old/deep")
			current.put("old/deep", "mine")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), replaced, plan))
	assert.Equal(t, "mine", string(replaced.entries["old/deep"].content), "a file standing where a directory was ends the walk")

	saved := busyRoot(t)
	plan = plannedOver(t, saved, busyGeneration())
	saved.afterOperation = func(current *fakeMemoryVolume) {
		if current.pendingLanded {
			delete(current.entries, "dropped/x.go")
			current.put("dropped/x.go", "mine")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), saved, plan))
	assert.Equal(t, "mine", string(saved.entries["dropped/x.go"].content), "a file saved at a dropped path is no directory to remove")

	linked := busyRoot(t)
	plan = plannedOver(t, linked, busyGeneration())
	linked.afterOperation = func(current *fakeMemoryVolume) {
		if current.pendingLanded {
			delete(current.entries, "old/deep/gone.go")
			current.symlink("old/deep/gone.go")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), linked, plan))
	assert.Equal(t, fs.ModeSymlink, linked.entries["old/deep/gone.go"].mode, "a symlink put at a pruned path is its owner's")

	deleted := busyRoot(t)
	plan = plannedOver(t, deleted, busyGeneration())
	deleted.afterOperation = func(current *fakeMemoryVolume) {
		if current.pendingLanded {
			delete(current.entries, "old/deep/gone.go")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), deleted, plan), "a file its owner removed is no prune left")
	_, err = deleted.resolve("old")
	require.ErrorIs(t, err, fs.ErrNotExist, "the directories above it are removed all the same")
}

// TestApply_FailsAtEachCallTheVolumeFails injects a failure at each call of
// each method applying makes, and holds each to an error saying what was done
// to which path, the next run recovering the tree.
func TestApply_FailsAtEachCallTheVolumeFails(t *testing.T) {
	t.Parallel()
	counted := busyRoot(t)
	plan := plannedOver(t, counted, busyGeneration())
	counted.calls = map[string]int{}
	require.NoError(t, applyOn(t.Context(), counted, plan))
	doing := map[string]string{
		"Lstat": "read", "ReadDir": "list", "Open": "read", "Read": "read", "FileClose": "read",
		"Remove": "remove", "Mkdir": "make directory", "Replace": "write", "Sync": "sync",
	}
	for method, calls := range counted.calls {
		for call := 1; call <= calls; call++ {
			memory := busyRoot(t)
			replayed := plannedOver(t, memory, busyGeneration())
			memory.calls, memory.fail = map[string]int{}, map[string]int{method: call}
			var last string
			recording := &stubHookedVolume{fakeMemoryVolume: memory, before: func(_, name string) { last = name }}
			err := filesync.ApplyOn(t.Context(), recording.opener(), refuseToCreate, replayed)
			require.ErrorIs(t, err, errInjected, "%s call %d", method, call)
			if verb, ofAPath := doing[method]; ofAPath {
				require.ErrorContains(t, err, verb+" "+strconv.Quote(last)+": ", "%s call %d", method, call)
			} else {
				require.Equal(t, "Close", method, "each method but Close is of a path")
			}
			memory.fail = map[string]int{}
			require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, busyGeneration())), "%s call %d recovers", method, call)
		}
	}
}

func TestApply_StopsAtACancelAtEveryCheck(t *testing.T) {
	t.Parallel()
	for left := 0; ; left++ {
		memory := busyRoot(t)
		plan := plannedOver(t, memory, busyGeneration())
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		err := applyOn(ctx, memory, plan)
		if !ctx.Canceled() {
			require.NoError(t, err)
			require.Positive(t, left)
			return
		}
		require.ErrorIs(t, err, context.Canceled, "a cancel at check %d", left)
		require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, busyGeneration())), "a cancel at check %d recovers", left)
	}
}

// TestApply_MakesNoOperationAfterACancel cancels a run right after each of its
// operations in turn: a run that had one more to make ends at that operation,
// making no other, and the next run recovers what it left.
func TestApply_MakesNoOperationAfterACancel(t *testing.T) {
	t.Parallel()
	for after := 1; ; after++ {
		memory := busyRoot(t)
		plan := plannedOver(t, memory, busyGeneration())
		ctx, cancel := context.WithCancel(t.Context())
		memory.afterOperation = func(current *fakeMemoryVolume) {
			if current.operations == after {
				cancel()
			}
		}
		err := applyOn(ctx, memory, plan)
		cancel()
		memory.afterOperation = nil
		if err == nil {
			// The cancel came after the run's last operation, or never.
			require.LessOrEqual(t, memory.operations, after)
			require.Greater(t, after, 1)
			return
		}
		require.ErrorIs(t, err, context.Canceled, "a cancel after operation %d", after)
		require.Equal(t, after, memory.operations, "no operation follows a cancel after operation %d", after)
		require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, busyGeneration())),
			"a cancel after operation %d recovers", after)
	}
}

func TestApply_CreatesARootPlanFoundAbsent(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "out", "sdk")
	held := generationHolding(map[string]string{"a/b.go": "1"})
	plan, findings, err := filesync.Reconcile(t.Context(), outputRoot, held, inputs)
	require.NoError(t, err)
	require.Equal(t, []string{filesync.CodeManifestAbsent}, placed(findings))
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist, "planning writes nothing")

	require.NoError(t, filesync.Apply(t.Context(), plan))
	written, err := os.ReadFile(filepath.Join(outputRoot, "a", "b.go"))
	require.NoError(t, err)
	assert.Equal(t, marked("1"), string(written))
	_, err = os.Stat(filepath.Join(outputRoot, manifest.PendingName))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestApply_RefusesARootThatAppearedOrWent(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "sdk")
	held := generationHolding(map[string]string{"a.go": "1"})
	absent, _, err := filesync.Reconcile(t.Context(), outputRoot, held, inputs)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(outputRoot, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, "a.go"), []byte("mine"), 0o600))
	require.ErrorIs(t, filesync.Apply(t.Context(), absent), filesync.ErrRootChanged)

	standing, _, err := filesync.Reconcile(t.Context(), outputRoot, generationHolding(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(outputRoot))
	err = filesync.Apply(t.Context(), standing)
	require.ErrorIs(t, err, filesync.ErrRootChanged)
	require.ErrorContains(t, err, "the root is gone: ")
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist, "a refused Apply leaves no directory behind")
}

// errCreate is what a failing creator returns.
var errCreate = errors.New("the root cannot be made")

func TestApply_ReportsARootItCannotMakeOrOpen(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "sdk")
	plan, _, err := filesync.Reconcile(t.Context(), outputRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.NoError(t, err)

	err = filesync.ApplyOn(t.Context(), filesync.OpenRoot, func(string) error { return errCreate }, plan)
	require.ErrorIs(t, err, errCreate)

	errUnopened := errors.New("the root cannot be opened")
	err = filesync.ApplyOn(t.Context(), func(string) (filesync.Volume, error) { return nil, errUnopened }, filesync.CreateRoot, plan)
	require.ErrorIs(t, err, errUnopened)

	var opened int
	cancelling := &ctxtest.Countdown{Context: t.Context(), Left: 2}
	err = filesync.ApplyOn(cancelling, func(rootPath string) (filesync.Volume, error) {
		opened++
		return filesync.OpenRoot(rootPath)
	}, filesync.CreateRoot, plan)
	require.ErrorIs(t, err, context.Canceled, "the root's creation is one operation, asked before")
	assert.Equal(t, 1, opened, "open ran before createRoot checked ctx")
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// TestApply_PassesOverAFileAboveADroppedPath holds a tracked path the
// generation drops, under a file an interrupted run left where its directory
// was, to no removal: a volume answers a path below a file with ENOTDIR, which
// is nothing there.
func TestApply_PassesOverAFileAboveADroppedPath(t *testing.T) {
	t.Parallel()
	listing := func(t *testing.T) string {
		t.Helper()
		return manifestOf(t, map[string]string{"a/b/c.go": marked("1")})
	}
	held := map[string]string{"x.go": "1"}

	memory := newFakeMemoryVolume(false).put(manifest.FileName, listing(t)).put("a", marked("2"))
	described, _ := planOn(t, memory, generationHolding(held))
	require.Equal(t, map[string]string{"x.go": digestOf(marked("1"))}, manifestFiles(t, described.Manifest), "the path is dropped")
	require.Empty(t, described.DroppedDirectories)
	require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, held)))
	assert.Equal(t, marked("2"), string(memory.entries["a"].content), "the file above is no directory to remove")

	outputRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, manifest.FileName), []byte(listing(t)), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, "a"), []byte(marked("2")), 0o600))
	plan, _, err := filesync.Reconcile(t.Context(), outputRoot, generationHolding(held), inputs)
	require.NoError(t, err)
	require.NoError(t, filesync.Apply(t.Context(), plan))
	written, err := os.ReadFile(filepath.Join(outputRoot, "x.go"))
	require.NoError(t, err)
	assert.Equal(t, marked("1"), string(written))
}

// TestApply_PassesOverAFilePutAboveAPrune holds a file an owner puts where a
// directory above a pruned file was, once the pending manifest landed, to
// staying theirs: nothing is at the pruned path, which the volume says by
// ENOTDIR, and the walk up ends at the file.
func TestApply_PassesOverAFilePutAboveAPrune(t *testing.T) {
	t.Parallel()
	memory := busyRoot(t)
	plan := plannedOver(t, memory, busyGeneration())
	memory.afterOperation = func(current *fakeMemoryVolume) {
		if current.pendingLanded {
			for _, gone := range []string{"old/deep/gone.go", "old/deep", "old"} {
				delete(current.entries, gone)
			}
			current.put("old", "mine")
			current.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(t.Context(), memory, plan))
	assert.Equal(t, "mine", string(memory.entries["old"].content))
	assert.Equal(t, marked("1"), string(memory.entries["kept.go"].content), "the run went on to its writes")
}

// TestApply_PassesOverAnEmptyDirectoryAPruneRemoved holds a directory a pruned
// file and a dropped path were both in, which the prune leaves empty and removes,
// to being gone by the time the dropped path's turn comes, and an ancestor the
// two leave empty together to going with the later.
func TestApply_PassesOverAnEmptyDirectoryAPruneRemoved(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		rootTracking(map[string]string{"lib/a/x.go": marked("0"), "LIB/a/gone/y.go": marked("0"), "lib/b/gone/z.go": marked("0")},
			map[string]string{"lib/a/x.go": marked("0")})(t, memory)
		memory.directory("lib/b")
		require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, map[string]string{"new.go": "1"})), kind.name)
		assert.Equal(t, []string{manifest.FileName, "new.go"}, slices.Sorted(maps.Keys(memory.entries)), kind.name)
	}
}

// TestApply_RemovesADirectoryItsOwnerEmptiedSinceThePlan holds a directory only
// dropped paths were in to being removed where its owner has deleted since the
// plan what kept it: the paths are tracked no more, so no later run would.
func TestApply_RemovesADirectoryItsOwnerEmptiedSinceThePlan(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"lib/deep/gone.go": marked("0")}, map[string]string{"lib/mine.txt": "mine"})(t, memory)
	plan := plannedOver(t, memory, map[string]string{"new.go": "1"})
	delete(memory.entries, "lib/mine.txt")
	require.NoError(t, applyOn(t.Context(), memory, plan))
	assert.NotContains(t, memory.entries, "lib")
}

// TestApply_RemovesTheEmptyDirectoriesOfDroppedPathsAtAWritesPath holds a
// directory that becomes a file, whose tracked files are gone and whose own
// directories stand empty, to those being removed with the dropped paths they
// are above, before the one at the write's path.
func TestApply_RemovesTheEmptyDirectoriesOfDroppedPathsAtAWritesPath(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"docs/a/x.go": marked("0"), "docs/b/inner/y.go": marked("0")}, nil)(t, memory)
	memory.directory("docs/a")
	memory.directory("docs/b/inner")
	require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, map[string]string{"docs": "2"})))
	assert.Equal(t, marked("2"), string(memory.entries["docs"].content))
}
