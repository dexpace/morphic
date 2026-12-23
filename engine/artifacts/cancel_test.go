// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// cancellingChunks is how many chunks a cancelling file serves before its
// end, enough that reading them all shows a read that did not stop.
const cancellingChunks = 1000

// cancellingVolume is a memory volume each of whose files, opened, cancels
// the run after its first chunk and then serves cancellingChunks more, as a
// stop arriving while a large file is read.
type cancellingVolume struct {
	*memoryVolume
	cancel context.CancelFunc
	reads  int
}

func (v *cancellingVolume) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(&cancellingFile{volume: v}), nil
}

// cancellingFile is a file of a cancellingVolume.
type cancellingFile struct {
	volume *cancellingVolume
}

func (f *cancellingFile) Read(p []byte) (int, error) {
	f.volume.reads++
	if f.volume.reads == 1 {
		f.volume.cancel()
	}
	if f.volume.reads > cancellingChunks {
		return 0, io.EOF
	}
	return copy(p, "x"), nil
}

// TestPlan_StopsReadingAFileWithinAChunkOfACancel holds the stream a file is
// digested through, on planning and on applying's second read, to asking the
// context between chunks: a stop met while a file is read ends the run with
// context.Canceled after one more chunk at most.
func TestPlan_StopsReadingAFileWithinAChunkOfACancel(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"a.go": "1"})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	planning := &cancellingVolume{memoryVolume: newMemoryVolume(false).put("a.go", marked("0")), cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return planning, nil }
	_, _, err := artifacts.PlanOn(ctx, open, testRoot, held, inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, planning.reads, 2, "the read stops within a chunk of the cancel")

	memory := newMemoryVolume(false).put("a.go", marked("0")).put(manifest.FileName, manifestOf(t, map[string]string{"a.go": marked("0")}))
	plan := plannedOver(t, memory, map[string]string{"a.go": "1"})
	ctx, cancel = context.WithCancel(context.Background())
	t.Cleanup(cancel)
	applying := &cancellingVolume{memoryVolume: memory, cancel: cancel}
	err = artifacts.ApplyOn(ctx, func(string) (artifacts.Volume, error) { return applying, nil }, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, applying.reads, 2, "applying's second read stops within a chunk too")
}

// cancelledAtAListing is a memory volume whose first listing cancels the run,
// as a stop arriving while a root's directories are listed.
type cancelledAtAListing struct {
	*memoryVolume
	cancel context.CancelFunc
}

func (v cancelledAtAListing) ReadDir(name string, limit int) ([]fs.DirEntry, error) {
	v.cancel()
	return v.memoryVolume.ReadDir(name, limit)
}

// TestPlan_ListsNoDirectoryAfterACancel holds a cancel met at the first of
// many listings to being the last: the check before each listing is counted by
// the listings made, since a test stepping through the checks a run makes
// cannot see one it stops making.
func TestPlan_ListsNoDirectoryAfterACancel(t *testing.T) {
	t.Parallel()
	files := make(map[string]string)
	memory := newMemoryVolume(false)
	for number := range 200 {
		files[fmt.Sprintf("d%03d/a.go", number)] = "1"
		memory.put(fmt.Sprintf("d%03d/a.go", number), marked("0"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	open := func(string) (artifacts.Volume, error) {
		return cancelledAtAListing{memoryVolume: memory, cancel: cancel}, nil
	}
	_, _, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(files), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, memory.calls["ReadDir"])
}

// cancelledAtTreeWalk is a memory volume that cancels the run on the first
// listing after the pending manifest has landed, counting listings made then.
type cancelledAtTreeWalk struct {
	*memoryVolume
	cancel context.CancelFunc
	listed int
}

func (v *cancelledAtTreeWalk) ReadDir(name string, limit int) ([]fs.DirEntry, error) {
	if v.pendingLanded {
		v.listed++
		v.cancel()
	}
	return v.memoryVolume.ReadDir(name, limit)
}

// TestApply_StopsWalkingADirectoryTreeAfterACancel holds removeDirectoryAt to
// stopping on its first listing when a cancel arrives there, walking no
// deeper directory under the write's path.
func TestApply_StopsWalkingADirectoryTreeAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newMemoryVolume(false)
	memory.directory("docs")
	plan := plannedOver(t, memory, map[string]string{"docs": "1"})
	memory.directory("docs/a/deep")
	memory.directory("docs/b/deep")

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	walking := &cancelledAtTreeWalk{memoryVolume: memory, cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return walking, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, walking.listed)
}

// cancelledAtChangedSync is a memory volume that cancels the run on the first
// sync once every write has landed, counting syncs made from then on.
type cancelledAtChangedSync struct {
	*memoryVolume
	cancel    context.CancelFunc
	lastWrite string
	syncs     int
}

func (v *cancelledAtChangedSync) Sync(name string) error {
	if _, written := v.entries[v.lastWrite]; written {
		v.syncs++
		v.cancel()
	}
	return v.memoryVolume.Sync(name)
}

// TestApply_StopsSyncingChangedDirectoriesAfterACancel holds syncChanged to
// stopping after the first sync when a cancel arrives there, syncing no
// further changed directory, and holds the next run to healing the root.
func TestApply_StopsSyncingChangedDirectoriesAfterACancel(t *testing.T) {
	t.Parallel()
	held := map[string]string{"a/x.go": "1", "b/y.go": "1", "c/z.go": "1"}
	memory := newMemoryVolume(false)
	plan := plannedOver(t, memory, held)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	syncing := &cancelledAtChangedSync{memoryVolume: memory, cancel: cancel, lastWrite: "c/z.go"}
	open := func(string) (artifacts.Volume, error) { return syncing, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, syncing.syncs)

	require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, held)))
	assert.Equal(t, marked("1"), string(memory.entries["a/x.go"].content))
	assert.Equal(t, marked("1"), string(memory.entries["b/y.go"].content))
	assert.Equal(t, marked("1"), string(memory.entries["c/z.go"].content))
	_, err = memory.resolve(manifest.PendingName)
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

// cancelledAtStep3Lstat is a memory volume that cancels the run on the first
// Lstat after the pending manifest has landed, counting Lstats made then.
type cancelledAtStep3Lstat struct {
	*memoryVolume
	cancel context.CancelFunc
	lstats int
}

func (v *cancelledAtStep3Lstat) Lstat(name string) (fs.FileInfo, error) {
	if v.pendingLanded {
		v.lstats++
		v.cancel()
	}
	return v.memoryVolume.Lstat(name)
}

// TestApply_StopsStep3OnAbsentPathsAfterACancel holds step3 and
// removeEmptyFrom to stopping on the first Lstat over already-absent pruned
// or dropped paths when a cancel arrives there.
func TestApply_StopsStep3OnAbsentPathsAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (*memoryVolume, artifacts.Planned)
	}{
		{
			name: "absent pruned paths",
			setup: func(t *testing.T) (*memoryVolume, artifacts.Planned) {
				t.Helper()
				listed := map[string]string{
					"a.go": marked("0"), "b.go": marked("0"), "c.go": marked("0"), "kept.go": marked("1"),
				}
				memory := newMemoryVolume(false)
				rootListing(listed, listed)(t, memory)
				plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
				memory.afterOperation = func(memory *memoryVolume) {
					if memory.pendingLanded {
						delete(memory.entries, "a.go")
						delete(memory.entries, "b.go")
						delete(memory.entries, "c.go")
						memory.afterOperation = nil
					}
				}
				return memory, plan
			},
		},
		{
			name: "absent dropped paths",
			setup: func(t *testing.T) (*memoryVolume, artifacts.Planned) {
				t.Helper()
				listed := map[string]string{
					"a/x.go": marked("0"), "b/y.go": marked("0"), "c/z.go": marked("0"), "kept.go": marked("1"),
				}
				memory := newMemoryVolume(false)
				rootListing(listed, map[string]string{"kept.go": marked("1")})(t, memory)
				plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
				return memory, plan
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory, plan := tc.setup(t)
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			stating := &cancelledAtStep3Lstat{memoryVolume: memory, cancel: cancel}
			open := func(string) (artifacts.Volume, error) { return stating, nil }
			err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 1, stating.lstats)
		})
	}
}
