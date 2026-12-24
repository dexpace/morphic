// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/ctxtest"
)

// cancellingChunks is how many chunks a cancelling file serves before its
// end, enough that reading them all shows a read that did not stop.
const cancellingChunks = 1000

// stubCancellingVolume is a memory volume each of whose files, opened, cancels
// the run after its first chunk and then serves cancellingChunks more, as a
// stop arriving while a large file is read.
type stubCancellingVolume struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	reads  int
}

func (v *stubCancellingVolume) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(&stubCancellingFile{volume: v}), nil
}

// stubCancellingFile is a file of a stubCancellingVolume.
type stubCancellingFile struct {
	volume *stubCancellingVolume
}

func (f *stubCancellingFile) Read(p []byte) (int, error) {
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
	planning := &stubCancellingVolume{fakeMemoryVolume: newFakeMemoryVolume(false).put("a.go", marked("0")), cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return planning, nil }
	_, _, err := artifacts.PlanOn(ctx, open, testRoot, held, inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, planning.reads, 2, "the read stops within a chunk of the cancel")

	memory := newFakeMemoryVolume(false).put("a.go", marked("0")).put(manifest.FileName, manifestOf(t, map[string]string{"a.go": marked("0")}))
	plan := plannedOver(t, memory, map[string]string{"a.go": "1"})
	ctx, cancel = context.WithCancel(context.Background())
	t.Cleanup(cancel)
	applying := &stubCancellingVolume{fakeMemoryVolume: memory, cancel: cancel}
	err = artifacts.ApplyOn(ctx, func(string) (artifacts.Volume, error) { return applying, nil }, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, applying.reads, 2, "applying's second read stops within a chunk too")
}

// stubCancelledAtAListing is a memory volume whose first listing cancels the run,
// as a stop arriving while a root's directories are listed.
type stubCancelledAtAListing struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
}

func (v stubCancelledAtAListing) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	v.cancel()
	return v.fakeMemoryVolume.ReadDir(ctx, name, limit)
}

// TestPlan_ListsNoDirectoryAfterACancel holds a cancel met at the first of
// many listings to being the last: the check before each listing is counted by
// the listings made, since a test stepping through the checks a run makes
// cannot see one it stops making.
func TestPlan_ListsNoDirectoryAfterACancel(t *testing.T) {
	t.Parallel()
	files := make(map[string]string)
	memory := newFakeMemoryVolume(false)
	for number := range 200 {
		files[fmt.Sprintf("d%03d/a.go", number)] = "1"
		memory.put(fmt.Sprintf("d%03d/a.go", number), marked("0"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	open := func(string) (artifacts.Volume, error) {
		return stubCancelledAtAListing{fakeMemoryVolume: memory, cancel: cancel}, nil
	}
	_, _, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(files), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, memory.calls["ReadDir"])
}

// stubCancelledAtTreeWalk is a memory volume that cancels the run on the first
// listing after the pending manifest has landed, counting listings made then.
type stubCancelledAtTreeWalk struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	listed int
}

func (v *stubCancelledAtTreeWalk) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	if v.pendingLanded {
		v.listed++
		v.cancel()
	}
	return v.fakeMemoryVolume.ReadDir(ctx, name, limit)
}

// TestApply_StopsWalkingADirectoryTreeAfterACancel holds removeDirectoryAt to
// stopping on its first listing when a cancel arrives there, walking no
// deeper directory under the write's path.
func TestApply_StopsWalkingADirectoryTreeAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	memory.directory("docs")
	plan := plannedOver(t, memory, map[string]string{"docs": "1"})
	memory.directory("docs/a/deep")
	memory.directory("docs/b/deep")

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	walking := &stubCancelledAtTreeWalk{fakeMemoryVolume: memory, cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return walking, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, walking.listed)
}

// stubCancelledAtChangedSync is a memory volume that cancels the run on the first
// sync once every write has landed, counting syncs made from then on.
type stubCancelledAtChangedSync struct {
	*fakeMemoryVolume

	cancel    context.CancelFunc
	lastWrite string
	syncs     int
}

func (v *stubCancelledAtChangedSync) Sync(name string) error {
	if _, written := v.entries[v.lastWrite]; written {
		v.syncs++
		v.cancel()
	}
	return v.fakeMemoryVolume.Sync(name)
}

// TestApply_StopsSyncingChangedDirectoriesAfterACancel holds syncChanged to
// stopping after the first sync when a cancel arrives there, syncing no
// further changed directory, and holds the next run to healing the root.
func TestApply_StopsSyncingChangedDirectoriesAfterACancel(t *testing.T) {
	t.Parallel()
	held := map[string]string{"a/x.go": "1", "b/y.go": "1", "c/z.go": "1"}
	memory := newFakeMemoryVolume(false)
	plan := plannedOver(t, memory, held)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	syncing := &stubCancelledAtChangedSync{fakeMemoryVolume: memory, cancel: cancel, lastWrite: "c/z.go"}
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

// stubCancelledAtStep3Lstat is a memory volume that cancels the run on the first
// Lstat after the pending manifest has landed, counting Lstats made then.
type stubCancelledAtStep3Lstat struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	lstats int
}

func (v *stubCancelledAtStep3Lstat) Lstat(name string) (fs.FileInfo, error) {
	if v.pendingLanded {
		v.lstats++
		v.cancel()
	}
	return v.fakeMemoryVolume.Lstat(name)
}

// TestApply_StopsStep3OnAbsentPathsAfterACancel holds step3 and
// removeEmptyFrom to stopping on the first Lstat over already-absent pruned
// or dropped paths when a cancel arrives there.
func TestApply_StopsStep3OnAbsentPathsAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (*fakeMemoryVolume, artifacts.WritePlan)
	}{
		{
			name: "absent pruned paths",
			setup: func(t *testing.T) (*fakeMemoryVolume, artifacts.WritePlan) {
				t.Helper()
				listed := map[string]string{
					"a.go": marked("0"), "b.go": marked("0"), "c.go": marked("0"), "kept.go": marked("1"),
				}
				memory := newFakeMemoryVolume(false)
				rootListing(listed, listed)(t, memory)
				plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
				memory.afterOperation = func(current *fakeMemoryVolume) {
					if current.pendingLanded {
						delete(current.entries, "a.go")
						delete(current.entries, "b.go")
						delete(current.entries, "c.go")
						current.afterOperation = nil
					}
				}
				return memory, plan
			},
		},
		{
			name: "absent dropped paths",
			setup: func(t *testing.T) (*fakeMemoryVolume, artifacts.WritePlan) {
				t.Helper()
				listed := map[string]string{
					"a/x.go": marked("0"), "b/y.go": marked("0"), "c/z.go": marked("0"), "kept.go": marked("1"),
				}
				memory := newFakeMemoryVolume(false)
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
			stating := &stubCancelledAtStep3Lstat{fakeMemoryVolume: memory, cancel: cancel}
			open := func(string) (artifacts.Volume, error) { return stating, nil }
			err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 1, stating.lstats)
		})
	}
}

// isReservedRecord reports whether name is one of the root's three reserved
// manifest names.
func isReservedRecord(name string) bool {
	return name == manifest.FileName || name == manifest.PendingName || name == manifest.PendingTemporaryName
}

// stubCancelledAtAskVolumeLstat cancels the run on the first non-reserved
// Lstat, counting non-reserved Lstats made during askVolume.
type stubCancelledAtAskVolumeLstat struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	lstats int
}

func (v *stubCancelledAtAskVolumeLstat) Lstat(name string) (fs.FileInfo, error) {
	if !isReservedRecord(name) {
		v.lstats++
		v.cancel()
	}
	return v.fakeMemoryVolume.Lstat(name)
}

// TestPlan_StopsAskingVolumeAfterACancel holds reader.askVolume to stopping
// after one Lstat when canceled, in both Plan and Apply and on both volume
// kinds (covering both the asked-spelling Lstat and the candidate Lstat).
func TestPlan_StopsAskingVolumeAfterACancel(t *testing.T) {
	t.Parallel()
	listed := map[string]string{
		"kept.go": marked("1"),
		"zzzz.go": marked("1"), "Zzzz.go": marked("1"), "zZzz.go": marked("1"),
		"zzZz.go": marked("1"), "zzzZ.go": marked("1"),
	}
	onDisk := map[string]string{"kept.go": marked("1"), "zZzZ.go": marked("1")}
	held := generationHolding(map[string]string{"kept.go": "1"})

	for _, kind := range volumes {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(kind.joins)
			rootListing(listed, onDisk)(t, memory)

			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			planning := &stubCancelledAtAskVolumeLstat{fakeMemoryVolume: memory, cancel: cancel}
			_, findings, err := artifacts.PlanOn(ctx, func(string) (artifacts.Volume, error) { return planning, nil }, testRoot, held, inputs)
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, findings)
			assert.Equal(t, 1, planning.lstats)

			plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
			applyCtx, applyCancel := context.WithCancel(t.Context())
			t.Cleanup(applyCancel)
			applying := &stubCancelledAtAskVolumeLstat{fakeMemoryVolume: memory, cancel: applyCancel}
			err = artifacts.ApplyOn(applyCtx, func(string) (artifacts.Volume, error) { return applying, nil }, refuseToCreate, plan)
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 1, applying.lstats)
		})
	}
}

// stubFoldingLastVolume answers every spelling in asked with target's Lstat
// info, counting asked-spelling and candidate Lstat calls separately.
type stubFoldingLastVolume struct {
	*fakeMemoryVolume

	asked           map[string]bool
	candidates      map[string]bool
	target          string
	askedLstats     int
	candidateLstats int
}

func (v *stubFoldingLastVolume) Lstat(name string) (fs.FileInfo, error) {
	if v.asked[name] {
		v.askedLstats++
		return v.fakeMemoryVolume.Lstat(v.target)
	}
	if v.candidates[name] {
		v.candidateLstats++
	}
	return v.fakeMemoryVolume.Lstat(name)
}

// TestPlan_CachesCandidateLstatsInAskVolume holds askVolume to Lstat'ing each
// candidate entry at most once across many spellings sharing a fold, keeping
// candidate Lstat calls linear rather than quadratic.
func TestPlan_CachesCandidateLstatsInAskVolume(t *testing.T) {
	t.Parallel()
	const count = 16
	spellings := caseVariants(2 * count)
	entries, asked := spellings[:count], spellings[count:]

	memory := newFakeMemoryVolume(false)
	listed := map[string]string{"kept.go": marked("1")}
	candidateSet, askedSet := make(map[string]bool, count), make(map[string]bool, count)
	for _, name := range entries {
		memory.put(name, marked("1"))
		candidateSet[name] = true
	}
	for _, name := range asked {
		listed[name] = marked("1")
		askedSet[name] = true
	}
	memory.put("kept.go", marked("1"))
	memory.put(manifest.FileName, manifestOf(t, listed))

	stub := &stubFoldingLastVolume{
		fakeMemoryVolume: memory,
		asked:            askedSet,
		candidates:       candidateSet,
		target:           slices.Max(entries),
	}
	open := func(string) (artifacts.Volume, error) { return stub, nil }
	_, _, err := artifacts.PlanOn(t.Context(), open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, count, stub.askedLstats)
	assert.Equal(t, count, stub.candidateLstats, "each candidate entry is described once across all spellings")
}

// stubCancelledAtRecordLstat cancels the run when Lstat is called on target,
// counting all Lstat and Open calls.
type stubCancelledAtRecordLstat struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	target string
	lstats int
	opens  int
}

func (v *stubCancelledAtRecordLstat) Lstat(name string) (fs.FileInfo, error) {
	v.lstats++
	if name == v.target {
		v.cancel()
	}
	return v.fakeMemoryVolume.Lstat(name)
}

func (v *stubCancelledAtRecordLstat) Open(name string) (io.ReadCloser, error) {
	v.opens++
	return v.fakeMemoryVolume.Open(name)
}

// TestPlan_StopsReadingRecordsAfterACancel holds readRecord Lstat, readBounded
// Open, PendingTemporaryName digestOf Open, and Planned.judge record refusals
// to returning context.Canceled rather than continuing or returning refusals.
func TestPlan_StopsReadingRecordsAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		setup        func(t *testing.T, memory *fakeMemoryVolume)
		name         string
		cancelOn     string
		wantLstats   int
		wantMaxOpens int
	}{
		{
			name:         "stops before next record Lstat",
			setup:        func(_ *testing.T, _ *fakeMemoryVolume) {},
			cancelOn:     manifest.FileName,
			wantLstats:   1,
			wantMaxOpens: 0,
		},
		{
			name: "stops before readBounded Open",
			setup: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				memory.put(manifest.FileName, manifestOf(t, map[string]string{"a.go": marked("1")}))
			},
			cancelOn:     manifest.FileName,
			wantLstats:   1,
			wantMaxOpens: 0,
		},
		{
			name: "stops before pending temporary digestOf Open",
			setup: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put(manifest.PendingTemporaryName, `{"sche`)
			},
			cancelOn:     manifest.PendingTemporaryName,
			wantLstats:   3,
			wantMaxOpens: 0,
		},
		{
			name: "returns Canceled instead of record refusals",
			setup: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put(manifest.FileName, "not json")
			},
			cancelOn:     manifest.PendingTemporaryName,
			wantLstats:   3,
			wantMaxOpens: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			tc.setup(t, memory)
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			stub := &stubCancelledAtRecordLstat{fakeMemoryVolume: memory, cancel: cancel, target: tc.cancelOn}
			open := func(string) (artifacts.Volume, error) { return stub, nil }
			_, findings, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, findings)
			assert.Equal(t, tc.wantLstats, stub.lstats)
			assert.LessOrEqual(t, stub.opens, tc.wantMaxOpens)
			assert.Zero(t, memory.calls["ReadDir"])
		})
	}
}

// stubCancelledAtEmptyDirectoryLstat cancels the run when Lstat describes target
// after the pending manifest has landed, counting ReadDir calls made then.
type stubCancelledAtEmptyDirectoryLstat struct {
	*fakeMemoryVolume

	cancel               context.CancelFunc
	target               string
	readDirsAfterPending int
}

func (v *stubCancelledAtEmptyDirectoryLstat) Lstat(name string) (fs.FileInfo, error) {
	if v.pendingLanded && name == v.target {
		v.cancel()
	}
	return v.fakeMemoryVolume.Lstat(name)
}

func (v *stubCancelledAtEmptyDirectoryLstat) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	if v.pendingLanded {
		v.readDirsAfterPending++
	}
	return v.fakeMemoryVolume.ReadDir(ctx, name, limit)
}

// TestApply_StopsBeforeCheckingEmptyDirectoryAfterACancel holds
// isEmptyDirectory to stopping before ReadDir(name, 0) when a cancel arrives
// right before it.
func TestApply_StopsBeforeCheckingEmptyDirectoryAfterACancel(t *testing.T) {
	t.Parallel()
	listed := map[string]string{"old/gone.go": marked("0"), "kept.go": marked("1")}
	memory := newFakeMemoryVolume(false)
	rootListing(listed, listed)(t, memory)
	plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	stub := &stubCancelledAtEmptyDirectoryLstat{fakeMemoryVolume: memory, cancel: cancel, target: "old"}
	open := func(string) (artifacts.Volume, error) { return stub, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, stub.readDirsAfterPending, "isEmptyDirectory stops before ReadDir(name, 0)")
}

// TestApply_StopsCheckingContentAfterACancel holds checkContent to stopping
// inside its writes loop before openUnchanged opens the root.
func TestApply_StopsCheckingContentAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	plan := plannedOver(t, memory, map[string]string{"a.go": "1", "b.go": "1", "c.go": "1"})

	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 2}
	var opened int
	open := func(string) (artifacts.Volume, error) {
		opened++
		return memory, nil
	}
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, opened, "openUnchanged does not run when checkContent stops on cancel")
	assert.Equal(t, 3, ctx.Calls)
}

// stubCancelledAtMakeDirectoriesLstat cancels the run on the first directory Lstat in
// makeDirectoriesFor, counting directory Lstats made then.
type stubCancelledAtMakeDirectoriesLstat struct {
	*fakeMemoryVolume

	cancel    context.CancelFunc
	writePath string
	lstats    int
}

func (v *stubCancelledAtMakeDirectoriesLstat) Lstat(name string) (fs.FileInfo, error) {
	if v.pendingLanded && name != v.writePath {
		v.lstats++
		v.cancel()
	}
	return v.fakeMemoryVolume.Lstat(name)
}

// TestApply_StopsMakingDirectoriesAfterACancel holds makeDirectoriesFor to
// stopping on its first directory Lstat when a cancel arrives there.
func TestApply_StopsMakingDirectoriesAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	memory.directory("a/b/c")
	plan := plannedOver(t, memory, map[string]string{"a/b/c/d.go": "1"})

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	stub := &stubCancelledAtMakeDirectoriesLstat{fakeMemoryVolume: memory, cancel: cancel, writePath: "a/b/c/d.go"}
	open := func(string) (artifacts.Volume, error) { return stub, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, stub.lstats)
}

// stubCancelledAtBeforePendingSync cancels the run on the first Sync call,
// counting all Sync calls made.
type stubCancelledAtBeforePendingSync struct {
	*fakeMemoryVolume

	cancel context.CancelFunc
	syncs  int
}

func (v *stubCancelledAtBeforePendingSync) Sync(name string) error {
	v.syncs++
	v.cancel()
	return v.fakeMemoryVolume.Sync(name)
}

// TestApply_StopsSyncingBeforePendingAfterACancel holds syncBeforePending to
// stopping after one Sync when a cancel arrives there, leaving the earlier
// pending manifest untouched.
func TestApply_StopsSyncingBeforePendingAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	earlier := pendingOf(t, map[string][]string{"a/b/c.go": {marked("0")}})
	memory.put(manifest.PendingName, earlier)
	plan := plannedOver(t, memory, map[string]string{"a/b/c.go": "1"})
	require.Equal(t, []string{".", "a", "a/b"}, artifacts.Describe(plan).SyncBeforePending)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	stub := &stubCancelledAtBeforePendingSync{fakeMemoryVolume: memory, cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return stub, nil }
	err := artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, stub.syncs)
	assert.Equal(t, earlier, string(memory.entries[manifest.PendingName].content))
}

// stubCancelledOnCloseVolume cancels the run when target's opened file closes,
// counting any Open calls arriving after that cancel.
type stubCancelledOnCloseVolume struct {
	*fakeMemoryVolume

	cancel           context.CancelFunc
	target           string
	opensAfterCancel int
	canceled         bool
}

func (v *stubCancelledOnCloseVolume) Open(name string) (io.ReadCloser, error) {
	if v.canceled {
		v.opensAfterCancel++
	}
	file, err := v.fakeMemoryVolume.Open(name)
	if err != nil {
		return nil, err
	}
	if name == v.target {
		return &stubCancelOnCloseFile{ReadCloser: file, volume: v}, nil
	}
	return file, nil
}

// stubCancelOnCloseFile is a file whose Close cancels its volume's context.
type stubCancelOnCloseFile struct {
	io.ReadCloser

	volume *stubCancelledOnCloseVolume
}

func (f *stubCancelOnCloseFile) Close() error {
	err := f.ReadCloser.Close()
	f.volume.canceled = true
	f.volume.cancel()
	return err
}

// TestPlan_OpensNoFileAfterACancel holds reader.readFile and digestOf to
// opening no further file once a cancel arrives between files, in both Plan
// and Apply.
func TestPlan_OpensNoFileAfterACancel(t *testing.T) {
	t.Parallel()
	files := map[string]string{"a.go": marked("0"), "b.go": marked("0"), "c.go": marked("0")}
	held := map[string]string{"a.go": "1", "b.go": "1", "c.go": "1"}

	memory := newFakeMemoryVolume(false)
	rootListing(files, files)(t, memory)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	planning := &stubCancelledOnCloseVolume{fakeMemoryVolume: memory, cancel: cancel, target: "a.go"}
	_, findings, err := artifacts.PlanOn(ctx, func(string) (artifacts.Volume, error) { return planning, nil }, testRoot, generationHolding(held), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, findings)
	assert.True(t, planning.canceled)
	assert.Zero(t, planning.opensAfterCancel)

	plan := plannedOver(t, memory, held)
	applyCtx, applyCancel := context.WithCancel(t.Context())
	t.Cleanup(applyCancel)
	applying := &stubCancelledOnCloseVolume{fakeMemoryVolume: memory, cancel: applyCancel, target: "a.go"}
	err = artifacts.ApplyOn(applyCtx, func(string) (artifacts.Volume, error) { return applying, nil }, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.True(t, applying.canceled)
	assert.Zero(t, applying.opensAfterCancel)
}

// stubCancelAfterVolumeCall records each volume I/O call made through it and,
// where cancelAfter is positive, cancels its context right after that call.
type stubCancelAfterVolumeCall struct {
	*fakeMemoryVolume

	cancel      context.CancelFunc
	recorded    []string
	cancelAfter int
	calls       int
}

func (v *stubCancelAfterVolumeCall) step(method, name string) {
	v.calls++
	if v.cancelAfter == 0 {
		v.recorded = append(v.recorded, method+" "+name)
	}
	if v.cancelAfter > 0 && v.calls == v.cancelAfter {
		v.cancel()
	}
}

func (v *stubCancelAfterVolumeCall) Lstat(name string) (fs.FileInfo, error) {
	info, err := v.fakeMemoryVolume.Lstat(name)
	v.step("Lstat", name)
	return info, err
}

func (v *stubCancelAfterVolumeCall) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	entries, err := v.fakeMemoryVolume.ReadDir(ctx, name, limit)
	v.step("ReadDir", name)
	return entries, err
}

func (v *stubCancelAfterVolumeCall) Open(name string) (io.ReadCloser, error) {
	file, err := v.fakeMemoryVolume.Open(name)
	v.step("Open", name)
	return file, err
}

func (v *stubCancelAfterVolumeCall) Remove(name string) error {
	err := v.fakeMemoryVolume.Remove(name)
	v.step("Remove", name)
	return err
}

func (v *stubCancelAfterVolumeCall) Mkdir(name string) error {
	err := v.fakeMemoryVolume.Mkdir(name)
	v.step("Mkdir", name)
	return err
}

func (v *stubCancelAfterVolumeCall) Replace(ctx context.Context, name, temporary string, content []byte) error {
	err := v.fakeMemoryVolume.Replace(ctx, name, temporary, content)
	v.step("Replace", name)
	return err
}

func (v *stubCancelAfterVolumeCall) Sync(name string) error {
	err := v.fakeMemoryVolume.Sync(name)
	v.step("Sync", name)
	return err
}

// cancelSweepRoot builds a root that exercises records, case-folding
// askVolume, nested reads, prunes, directory removal, directory creation,
// pending syncs, writes and manifest replacement across Plan and Apply.
func cancelSweepRoot(t *testing.T) *fakeMemoryVolume {
	t.Helper()
	memory := newFakeMemoryVolume(true)
	memory.put(manifest.FileName, manifestOf(t, map[string]string{
		"old/deep/gone.go": marked("0"), "kept.go": marked("0"), "Other.go": marked("0"), "dropped/x.go": marked("0"),
	}))
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"new/deeper/a.go": {marked("9")}}))
	memory.put(manifest.PendingTemporaryName, `{"sche`)
	memory.put("old/deep/gone.go", marked("0"))
	memory.put("kept.go", marked("0"))
	memory.put("other.go", marked("0"))
	memory.directory("dropped/x.go")
	memory.directory("docs")
	return memory
}

// TestCancel_MakesNoVolumeCallAfterACancel sweeps every Volume I/O call made
// during Plan (both normal and refusing) and Apply, canceling right after each
// call and holding every cut point to context.Canceled with zero later volume
// calls.
func TestCancel_MakesNoVolumeCallAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		includeLastCut bool
		run            func(t *testing.T, ctx context.Context, stub *stubCancelAfterVolumeCall) error
	}{
		{
			name:           "plan",
			includeLastCut: true,
			run: func(t *testing.T, ctx context.Context, stub *stubCancelAfterVolumeCall) error {
				t.Helper()
				open := func(string) (artifacts.Volume, error) { return stub, nil }
				_, findings, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(busyGeneration()), inputs)
				if ctx.Err() != nil {
					assert.Nil(t, findings)
				}
				return err
			},
		},
		{
			name:           "plan refusing corrupt manifest",
			includeLastCut: true,
			run: func(t *testing.T, ctx context.Context, stub *stubCancelAfterVolumeCall) error {
				t.Helper()
				stub.fakeMemoryVolume = newFakeMemoryVolume(false).put(manifest.FileName, "not json")
				open := func(string) (artifacts.Volume, error) { return stub, nil }
				_, findings, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
				if ctx.Err() != nil {
					assert.Nil(t, findings)
				}
				return err
			},
		},
		{
			name: "apply",
			run: func(t *testing.T, ctx context.Context, stub *stubCancelAfterVolumeCall) error {
				t.Helper()
				plan := plannedOver(t, stub.clone(), busyGeneration())
				require.False(t, artifacts.Describe(plan).NoOp)
				require.Equal(t, []string{".", "new", "new/deeper"}, artifacts.Describe(plan).SyncBeforePending)
				stub.directory("docs/nested")
				open := func(string) (artifacts.Volume, error) { return stub, nil }
				return artifacts.ApplyOn(ctx, open, refuseToCreate, plan)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			baseline := &stubCancelAfterVolumeCall{fakeMemoryVolume: cancelSweepRoot(t)}
			require.NoError(t, tc.run(t, t.Context(), baseline))
			require.NotEmpty(t, baseline.recorded)

			maxCut := len(baseline.recorded) - 1
			if tc.includeLastCut {
				maxCut = len(baseline.recorded)
			}
			for after := 0; after <= maxCut; after++ {
				ctx, cancel := context.WithCancel(t.Context())
				if after == 0 {
					cancel()
				}
				stub := &stubCancelAfterVolumeCall{
					fakeMemoryVolume: cancelSweepRoot(t),
					cancel:           cancel,
					cancelAfter:      after,
				}
				err := tc.run(t, ctx, stub)
				cancel()
				label := "pre-canceled"
				if after > 0 {
					label = fmt.Sprintf("after call %d (%s)", after, baseline.recorded[after-1])
				}
				require.ErrorIs(t, err, context.Canceled, label)
				assert.Equal(t, after, stub.calls, "no volume call follows cancel %s", label)
			}
		})
	}
}

// stubCancelledAtCachedSameFile answers every spelling in asked with target's
// FileInfo and cancels ctx once SameFile reaches cancelAt calls.
type stubCancelledAtCachedSameFile struct {
	*fakeMemoryVolume

	cancel        context.CancelFunc
	asked         map[string]bool
	target        string
	cancelAt      int
	sameFileCalls int
}

func (v *stubCancelledAtCachedSameFile) Lstat(name string) (fs.FileInfo, error) {
	if v.asked[name] {
		return v.fakeMemoryVolume.Lstat(v.target)
	}
	return v.fakeMemoryVolume.Lstat(name)
}

func (v *stubCancelledAtCachedSameFile) SameFile(one, other fs.FileInfo) bool {
	v.sameFileCalls++
	if v.sameFileCalls == v.cancelAt {
		v.cancel()
	}
	return v.fakeMemoryVolume.SameFile(one, other)
}

// TestPlan_StopsCachedCandidateScanAfterACancel holds askVolume's candidate
// scan to checking ctx even on cached candidate FileInfo hits, stopping after
// one SameFile call once canceled mid-scan.
func TestPlan_StopsCachedCandidateScanAfterACancel(t *testing.T) {
	t.Parallel()
	const count = 8
	spellings := caseVariants(count + 2)
	entries, asked := spellings[:count], spellings[count:]

	memory := newFakeMemoryVolume(false)
	listed := map[string]string{"kept.go": marked("1")}
	askedSet := make(map[string]bool, len(asked))
	for _, name := range entries {
		memory.put(name, marked("1"))
	}
	for _, name := range asked {
		listed[name] = marked("1")
		askedSet[name] = true
	}
	memory.put("kept.go", marked("1"))
	memory.put(manifest.FileName, manifestOf(t, listed))

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	stub := &stubCancelledAtCachedSameFile{
		fakeMemoryVolume: memory,
		cancel:           cancel,
		asked:            askedSet,
		target:           slices.Max(entries),
		cancelAt:         count + 1,
	}
	open := func(string) (artifacts.Volume, error) { return stub, nil }
	_, findings, err := artifacts.PlanOn(ctx, open, testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, findings)
	assert.Equal(t, count+1, stub.sameFileCalls, "cached candidate scan stops after cancel")
}

// TestPlan_StopsDigestingArtifactsAfterACancel holds heldArtifacts to stopping
// inside its artifact loop when ctx cancels, before readTree lists the root.
func TestPlan_StopsDigestingArtifactsAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	held := generationHolding(map[string]string{
		"a.go": "1", "b.go": "1", "c.go": "1", "d.go": "1", "e.go": "1",
	})
	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 8}
	_, findings, err := artifacts.PlanOn(ctx, memory.opener(), testRoot, held, inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, findings)
	assert.Zero(t, memory.calls["ReadDir"], "readTree does not run when heldArtifacts stops on cancel")
	assert.Equal(t, 9, ctx.Calls)
}

// TestPlan_StopsPickingTemporaryNamesAfterACancel holds temporaryNames to
// checking ctx before each write and on each colliding candidate, stopping
// promptly with context.Canceled and no findings.
func TestPlan_StopsPickingTemporaryNamesAfterACancel(t *testing.T) {
	t.Parallel()

	t.Run("across writes", func(t *testing.T) {
		t.Parallel()
		const extraWrites = 16
		oneHeld := generationHolding(map[string]string{"w00.go": "1"})
		oneCounted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 20}
		_, _, err := artifacts.PlanOn(oneCounted, absentRoot, testRoot, oneHeld, inputs)
		require.NoError(t, err)

		many := make(map[string]string, 1+extraWrites)
		for index := range 1 + extraWrites {
			many[fmt.Sprintf("w%02d.go", index)] = "1"
		}
		manyHeld := generationHolding(many)
		manyCounted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 20}
		_, _, err = artifacts.PlanOn(manyCounted, absentRoot, testRoot, manyHeld, inputs)
		require.NoError(t, err)
		assert.Equal(t, 2*extraWrites, manyCounted.Calls-oneCounted.Calls)

		left := manyCounted.Calls - extraWrites/2
		cancelled := &ctxtest.Countdown{Context: t.Context(), Left: left}
		_, findings, err := artifacts.PlanOn(cancelled, absentRoot, testRoot, manyHeld, inputs)
		require.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, findings)
		assert.Equal(t, left+1, cancelled.Calls)
	})

	t.Run("across collisions", func(t *testing.T) {
		t.Parallel()
		const collisions = 64
		held := generationHolding(map[string]string{"f.go": "1"})

		base := newFakeMemoryVolume(false)
		baseCounted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 20}
		_, _, err := artifacts.PlanOn(baseCounted, base.opener(), testRoot, held, inputs)
		require.NoError(t, err)

		colliding := newFakeMemoryVolume(false)
		for number := range collisions {
			colliding.put(fmt.Sprintf(".f.go%d", number), "owner")
		}
		collidingCounted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 20}
		_, _, err = artifacts.PlanOn(collidingCounted, colliding.opener(), testRoot, held, inputs)
		require.NoError(t, err)
		assert.Equal(t, collisions, collidingCounted.Calls-baseCounted.Calls)

		left := baseCounted.Calls + 5
		cancelled := &ctxtest.Countdown{Context: t.Context(), Left: left}
		_, findings, err := artifacts.PlanOn(cancelled, colliding.opener(), testRoot, held, inputs)
		require.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, findings)
		assert.Equal(t, left+1, cancelled.Calls)
	})
}
