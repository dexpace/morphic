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

// stubHookedVolume is a memory volume that hands each call planning and
// applying make through it, a method and the path it is of, to before ahead of
// making it, and to after once it is made. Either may be nil.
type stubHookedVolume struct {
	*fakeMemoryVolume

	before, after func(method, name string)
}

// opener returns an opener handing v out, where the memory volume's own would
// hand out the volume beneath it.
func (v *stubHookedVolume) opener() func(string) (artifacts.Volume, error) {
	return func(string) (artifacts.Volume, error) { return v, nil }
}

// hooked makes one call of v between its two hooks.
func hooked[T any](v *stubHookedVolume, method, name string, call func() (T, error)) (T, error) {
	if v.before != nil {
		v.before(method, name)
	}
	result, err := call()
	if v.after != nil {
		v.after(method, name)
	}
	return result, err
}

func (v *stubHookedVolume) Lstat(name string) (fs.FileInfo, error) {
	return hooked(v, "Lstat", name, func() (fs.FileInfo, error) { return v.fakeMemoryVolume.Lstat(name) })
}

func (v *stubHookedVolume) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	return hooked(v, "ReadDir", name, func() ([]fs.DirEntry, error) { return v.fakeMemoryVolume.ReadDir(ctx, name, limit) })
}

func (v *stubHookedVolume) Open(name string) (io.ReadCloser, error) {
	return hooked(v, "Open", name, func() (io.ReadCloser, error) { return v.fakeMemoryVolume.Open(name) })
}

func (v *stubHookedVolume) Remove(name string) error {
	_, err := hooked(v, "Remove", name, func() (struct{}, error) { return struct{}{}, v.fakeMemoryVolume.Remove(name) })
	return err
}

func (v *stubHookedVolume) Mkdir(name string) error {
	_, err := hooked(v, "Mkdir", name, func() (struct{}, error) { return struct{}{}, v.fakeMemoryVolume.Mkdir(name) })
	return err
}

func (v *stubHookedVolume) Replace(ctx context.Context, name, temporary string, content []byte) error {
	_, err := hooked(v, "Replace", name, func() (struct{}, error) {
		return struct{}{}, v.fakeMemoryVolume.Replace(ctx, name, temporary, content)
	})
	return err
}

func (v *stubHookedVolume) Sync(name string) error {
	_, err := hooked(v, "Sync", name, func() (struct{}, error) { return struct{}{}, v.fakeMemoryVolume.Sync(name) })
	return err
}

// cancelledAt returns memory calling cancel ahead of each call at matches, and
// the count of those calls, which stays one where a run stops at the first.
func cancelledAt(memory *fakeMemoryVolume, cancel context.CancelFunc, at func(method, name string) bool) (*stubHookedVolume, *int) {
	var matched int
	return &stubHookedVolume{fakeMemoryVolume: memory, before: func(method, name string) {
		if at(method, name) {
			matched++
			cancel()
		}
	}}, &matched
}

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
	listing, listed := cancelledAt(memory, cancel, func(method, _ string) bool { return method == "ReadDir" })
	_, _, err := artifacts.PlanOn(ctx, listing.opener(), testRoot, generationHolding(files), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, *listed)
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
	walking, listed := cancelledAt(memory, cancel, func(method, _ string) bool { return memory.pendingLanded && method == "ReadDir" })
	err := artifacts.ApplyOn(ctx, walking.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, *listed)
}

// TestApply_StopsSyncingDirtyDirectoriesAfterACancel holds syncDirty to
// stopping after the first sync when a cancel arrives there, syncing no
// further dirty directory, and holds the next run to healing the root.
func TestApply_StopsSyncingDirtyDirectoriesAfterACancel(t *testing.T) {
	t.Parallel()
	held := map[string]string{"a/x.go": "1", "b/y.go": "1", "c/z.go": "1"}
	memory := newFakeMemoryVolume(false)
	plan := plannedOver(t, memory, held)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	syncing, synced := cancelledAt(memory, cancel, func(method, _ string) bool {
		_, allWritten := memory.entries["c/z.go"]
		return allWritten && method == "Sync"
	})
	err := artifacts.ApplyOn(ctx, syncing.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, *synced)

	require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, held)))
	assert.Equal(t, marked("1"), string(memory.entries["a/x.go"].content))
	assert.Equal(t, marked("1"), string(memory.entries["b/y.go"].content))
	assert.Equal(t, marked("1"), string(memory.entries["c/z.go"].content))
	_, err = memory.resolve(manifest.PendingName)
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

// TestApply_StopsPruningAbsentPathsAfterACancel holds applyPrunes and
// removeEmptyFrom to stopping on the first Lstat over already-absent pruned
// or dropped paths when a cancel arrives there.
func TestApply_StopsPruningAbsentPathsAfterACancel(t *testing.T) {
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
			pruning, lookedUp := cancelledAt(memory, cancel, func(method, _ string) bool { return memory.pendingLanded && method == "Lstat" })
			err := artifacts.ApplyOn(ctx, pruning.opener(), refuseToCreate, plan)
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 1, *lookedUp)
		})
	}
}

// isReservedName reports whether name is one of the root's three reserved
// names.
func isReservedName(name string) bool {
	return name == manifest.FileName || name == manifest.PendingName || name == manifest.PendingTemporaryName
}

// TestPlan_StopsResolvingOnTheVolumeAfterACancel holds resolveOnVolume to
// stopping after one Lstat when canceled, in both Plan and Apply and on both
// volume kinds (covering both the requested path's Lstat and a candidate's).
func TestPlan_StopsResolvingOnTheVolumeAfterACancel(t *testing.T) {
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
			resolving := func(method, name string) bool { return method == "Lstat" && !isReservedName(name) }
			planning, lookedUp := cancelledAt(memory, cancel, resolving)
			_, findings, err := artifacts.PlanOn(ctx, planning.opener(), testRoot, held, inputs)
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, findings)
			assert.Equal(t, 1, *lookedUp)

			plan := plannedOver(t, memory, map[string]string{"kept.go": "1"})
			applyCtx, applyCancel := context.WithCancel(t.Context())
			t.Cleanup(applyCancel)
			applying, lookedUp := cancelledAt(memory, applyCancel, resolving)
			err = artifacts.ApplyOn(applyCtx, applying.opener(), refuseToCreate, plan)
			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 1, *lookedUp)
		})
	}
}

// stubAliasingVolume is a memory volume resolving each name in aliased to the
// one entry target, as a volume that joins them does, and handing each
// SameFile call to compared, where set, ahead of making it.
type stubAliasingVolume struct {
	stubHookedVolume

	aliased  map[string]bool
	target   string
	compared func()
}

func (v *stubAliasingVolume) opener() func(string) (artifacts.Volume, error) {
	return func(string) (artifacts.Volume, error) { return v, nil }
}

func (v *stubAliasingVolume) Lstat(name string) (fs.FileInfo, error) {
	return hooked(&v.stubHookedVolume, "Lstat", name, func() (fs.FileInfo, error) {
		if v.aliased[name] {
			return v.fakeMemoryVolume.Lstat(v.target)
		}
		return v.fakeMemoryVolume.Lstat(name)
	})
}

func (v *stubAliasingVolume) SameFile(one, other fs.FileInfo) bool {
	if v.compared != nil {
		v.compared()
	}
	return v.fakeMemoryVolume.SameFile(one, other)
}

// aliasingVolume returns a memory volume holding each of entries and kept.go,
// and a manifest tracking kept.go and each of aliased, which the volume
// resolves to the last of entries in byte order.
func aliasingVolume(t *testing.T, entries, aliased []string) *stubAliasingVolume {
	t.Helper()
	memory := newFakeMemoryVolume(false).put("kept.go", marked("1"))
	for _, name := range entries {
		memory.put(name, marked("1"))
	}
	tracked := map[string]string{"kept.go": marked("1")}
	stub := &stubAliasingVolume{aliased: make(map[string]bool, len(aliased)), target: slices.Max(entries)}
	for _, name := range aliased {
		tracked[name] = marked("1")
		stub.aliased[name] = true
	}
	stub.fakeMemoryVolume = memory.put(manifest.FileName, manifestOf(t, tracked))
	return stub
}

// TestPlan_DescribesEachCandidateOnce holds resolveOnVolume to Lstat'ing each
// candidate entry at most once across many colliding names sharing a fold,
// keeping candidate Lstat calls linear rather than quadratic.
func TestPlan_DescribesEachCandidateOnce(t *testing.T) {
	t.Parallel()
	const count = 16
	colliding := caseVariants(2 * count)
	volume := aliasingVolume(t, colliding[:count], colliding[count:])
	var resolved, described int
	volume.before = func(method, name string) {
		switch {
		case method != "Lstat" || isReservedName(name):
		case volume.aliased[name]:
			resolved++
		default:
			described++
		}
	}
	_, _, err := artifacts.PlanOn(t.Context(), volume.opener(), testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, count, resolved)
	assert.Equal(t, count, described, "each candidate entry is described once across all colliding names")
}

// TestPlan_StopsReadingReservedFilesAfterACancel holds readReservedFile's
// Lstat, readBounded's Open, digestOf's Open of the pending manifest's
// temporary file, and what decodeReservedFiles refuses, to returning
// context.Canceled rather than continuing or returning refusals.
func TestPlan_StopsReadingReservedFilesAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		setup        func(t *testing.T, memory *fakeMemoryVolume)
		name         string
		cancelOn     string
		wantLstats   int
		wantMaxOpens int
	}{
		{
			name:         "stops before the next reserved name's Lstat",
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
			name: "returns Canceled instead of refusals",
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
			reading, _ := cancelledAt(memory, cancel, func(method, name string) bool { return method == "Lstat" && name == tc.cancelOn })
			_, findings, err := artifacts.PlanOn(ctx, reading.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, findings)
			assert.Equal(t, tc.wantLstats, memory.calls["Lstat"])
			assert.LessOrEqual(t, memory.calls["Open"], tc.wantMaxOpens)
			assert.Zero(t, memory.calls["ReadDir"])
		})
	}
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
	pruning, _ := cancelledAt(memory, cancel, func(method, name string) bool {
		return memory.pendingLanded && method == "Lstat" && name == "old"
	})
	var readDirs int
	pruning.after = func(method, _ string) {
		if memory.pendingLanded && method == "ReadDir" {
			readDirs++
		}
	}
	err := artifacts.ApplyOn(ctx, pruning.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, readDirs, "isEmptyDirectory stops before ReadDir(name, 0)")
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

// TestApply_StopsMakingDirectoriesAfterACancel holds makeDirectoriesFor to
// stopping on its first directory Lstat when a cancel arrives there.
func TestApply_StopsMakingDirectoriesAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	memory.directory("a/b/c")
	plan := plannedOver(t, memory, map[string]string{"a/b/c/d.go": "1"})

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	making, lookedUp := cancelledAt(memory, cancel, func(method, name string) bool {
		return memory.pendingLanded && method == "Lstat" && name != "a/b/c/d.go"
	})
	err := artifacts.ApplyOn(ctx, making.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, *lookedUp)
}

// TestApply_StopsSyncingBeforePendingAfterACancel holds syncBeforePending to
// stopping after one Sync when a cancel arrives there, leaving the earlier
// pending manifest untouched.
func TestApply_StopsSyncingBeforePendingAfterACancel(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	earlier := pendingOf(t, map[string][]string{"a/b/c.go": {marked("0")}})
	memory.put(manifest.PendingName, earlier).put("a/b/c.go", marked("0"))
	plan := plannedOver(t, memory, map[string]string{"a/b/c.go": "1"})
	require.Equal(t, []string{".", "a", "a/b"}, artifacts.Describe(plan).SyncBeforePending)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	syncing, synced := cancelledAt(memory, cancel, func(method, _ string) bool { return method == "Sync" })
	err := artifacts.ApplyOn(ctx, syncing.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, *synced)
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

// cancelSweepRoot builds a root that exercises reserved files, names the volume
// resolves, nested reads, prunes, directory removal, directory creation,
// pending syncs, writes and manifest replacement across Plan and Apply.
func cancelSweepRoot(t *testing.T) *fakeMemoryVolume {
	t.Helper()
	memory := newFakeMemoryVolume(true)
	memory.put(manifest.FileName, manifestOf(t, map[string]string{
		"old/deep/gone.go": marked("0"), "kept.go": marked("0"), "Other.go": marked("0"), "dropped/x.go": marked("0"),
	}))
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"new/deeper/a.go": {marked("9")}, "old/deep/gone.go": {marked("0")}}))
	memory.put(manifest.PendingTemporaryName, `{"sche`)
	memory.put("old/deep/gone.go", marked("0"))
	memory.put("kept.go", marked("0"))
	memory.put("other.go", marked("0"))
	memory.directory("dropped/x.go")
	memory.directory("docs")
	return memory
}

// TestApply_MakesNoVolumeCallAfterACancel sweeps every volume call Plan, a
// refused plan's among them, and Apply make, canceling right after each, and
// holds every cut point to context.Canceled with no later volume call.
func TestApply_MakesNoVolumeCallAfterACancel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		includeLastCut bool
		run            func(t *testing.T, ctx context.Context, stub *stubHookedVolume) error
	}{
		{
			name:           "plan",
			includeLastCut: true,
			run: func(t *testing.T, ctx context.Context, stub *stubHookedVolume) error {
				t.Helper()
				_, findings, err := artifacts.PlanOn(ctx, stub.opener(), testRoot, generationHolding(busyGeneration()), inputs)
				if ctx.Err() != nil {
					assert.Nil(t, findings)
				}
				return err
			},
		},
		{
			name:           "plan refusing corrupt manifest",
			includeLastCut: true,
			run: func(t *testing.T, ctx context.Context, stub *stubHookedVolume) error {
				t.Helper()
				stub.fakeMemoryVolume = newFakeMemoryVolume(false).put(manifest.FileName, "not json")
				_, findings, err := artifacts.PlanOn(ctx, stub.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
				if ctx.Err() != nil {
					assert.Nil(t, findings)
				}
				return err
			},
		},
		{
			name: "apply",
			run: func(t *testing.T, ctx context.Context, stub *stubHookedVolume) error {
				t.Helper()
				plan := plannedOver(t, stub.clone(), busyGeneration())
				require.False(t, artifacts.Describe(plan).NoOp)
				require.Equal(t, []string{".", "old", "old/deep"}, artifacts.Describe(plan).SyncBeforePending)
				stub.directory("docs/nested")
				return artifacts.ApplyOn(ctx, stub.opener(), refuseToCreate, plan)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var made []string
			baseline := &stubHookedVolume{fakeMemoryVolume: cancelSweepRoot(t), after: func(method, name string) {
				made = append(made, method+" "+name)
			}}
			require.NoError(t, tc.run(t, t.Context(), baseline))
			require.NotEmpty(t, made)

			maxCut := len(made) - 1
			if tc.includeLastCut {
				maxCut = len(made)
			}
			for after := 0; after <= maxCut; after++ {
				ctx, cancel := context.WithCancel(t.Context())
				if after == 0 {
					cancel()
				}
				var calls int
				stub := &stubHookedVolume{fakeMemoryVolume: cancelSweepRoot(t), after: func(string, string) {
					if calls++; calls == after {
						cancel()
					}
				}}
				err := tc.run(t, ctx, stub)
				cancel()
				label := "pre-canceled"
				if after > 0 {
					label = fmt.Sprintf("after call %d (%s)", after, made[after-1])
				}
				require.ErrorIs(t, err, context.Canceled, label)
				assert.Equal(t, after, calls, "no volume call follows cancel %s", label)
			}
		})
	}
}

// TestPlan_StopsCachedCandidateScanAfterACancel holds matchCandidate's scan to
// checking ctx even on cached candidate FileInfo hits, stopping after one
// SameFile call once canceled mid-scan.
func TestPlan_StopsCachedCandidateScanAfterACancel(t *testing.T) {
	t.Parallel()
	const count = 8
	colliding := caseVariants(count + 2)
	volume := aliasingVolume(t, colliding[:count], colliding[count:])
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var compared int
	volume.compared = func() {
		if compared++; compared == count+1 {
			cancel()
		}
	}
	_, findings, err := artifacts.PlanOn(ctx, volume.opener(), testRoot, generationHolding(map[string]string{"kept.go": "1"}), inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, findings)
	assert.Equal(t, count+1, compared, "cached candidate scan stops after cancel")
}

// TestPlan_StopsDigestingArtifactsAfterACancel holds generatedArtifacts to stopping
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
	assert.Zero(t, memory.calls["ReadDir"], "readTree does not run when generatedArtifacts stops on cancel")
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
