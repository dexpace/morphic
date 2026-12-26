// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// fakePowerVolume is a memory volume tracking what a power loss could take back:
// each directory holding a change no sync has made durable, by its stored name,
// and each record renamed in since the root was last synced. A run cut leaves
// what it changed as it is, so a later run over the volume is held to it too.
// It fails t where applying acts on a record, or records a change, a power loss
// could still undo.
type fakePowerVolume struct {
	*fakeMemoryVolume

	testingT *testing.T
	unsynced map[string]bool
	landed   map[string]bool
	durable  map[string]bool
	// synced holds each entry as the last sync of its directory left it, which
	// losePower can bring back.
	synced map[string]memoryEntry
}

// newFakePowerVolume returns memory tracked, what it holds durable.
func newFakePowerVolume(t *testing.T, memory *fakeMemoryVolume) *fakePowerVolume {
	t.Helper()
	return &fakePowerVolume{fakeMemoryVolume: memory, testingT: t, unsynced: map[string]bool{}, landed: map[string]bool{},
		durable: map[string]bool{}, synced: maps.Clone(memory.entries)}
}

// opener returns an opener handing v out.
func (v *fakePowerVolume) opener() func(string) (artifacts.Volume, error) {
	return func(string) (artifacts.Volume, error) { return v, nil }
}

// changes returns a function recording a change in the directory holding name,
// read before the change is made: err is what the operation returned, one that
// is done and then cut among them.
func (v *fakePowerVolume) changes(name string) func(err error) error {
	directory, parentErr := v.parentOf(name)
	return func(err error) error {
		if err == nil || errors.Is(err, errCut) {
			require.NoError(v.testingT, parentErr)
			v.unsynced[storedName(directory)] = true
		}
		return err
	}
}

// storedName returns the name a volume is synced by of a stored directory, "."
// the root's.
func storedName(directory string) string {
	if directory == "" {
		return "."
	}
	return directory
}

// operates checks an operation steps 3 and 4 make: one the pending manifest
// records, so it must be durable first.
func (v *fakePowerVolume) operates(name string) {
	assert.True(v.testingT, v.durable[manifest.PendingName], "%s changed before the pending manifest was durable", name)
}

func (v *fakePowerVolume) Remove(name string) error {
	switch name {
	case manifest.PendingTemporaryName:
		// Nothing rests on this removal: a file a power loss brings back there
		// is removed again by the next run that writes.
		return v.fakeMemoryVolume.Remove(name)
	case manifest.PendingName:
		assert.True(v.testingT, v.durable[manifest.FileName], "the pending manifest removed before the manifest was durable")
	default:
		v.operates(name)
	}
	removed, resolveErr := v.resolve(name)
	err := v.changes(name)(v.fakeMemoryVolume.Remove(name))
	if _, stands := v.entries[removed]; resolveErr == nil && !stands {
		delete(v.unsynced, removed)
	}
	return err
}

func (v *fakePowerVolume) Mkdir(name string) error {
	v.operates(name)
	return v.changes(name)(v.fakeMemoryVolume.Mkdir(name))
}

func (v *fakePowerVolume) Replace(ctx context.Context, name, temporary string, content []byte) error {
	switch name {
	case manifest.PendingName:
		v.forgets(content)
	case manifest.FileName:
		v.operates(name)
		assert.Empty(v.testingT, v.unsynced, "the manifest written before what it records was durable")
	default:
		v.operates(name)
	}
	err := v.changes(name)(v.fakeMemoryVolume.Replace(ctx, name, temporary, content))
	if standing, ok := v.entries[name]; ok && (name == manifest.PendingName || name == manifest.FileName) && string(standing.content) == string(content) {
		v.landed[name] = true
		delete(v.durable, name)
	}
	return err
}

// forgets checks a pending manifest about to land over an earlier one: each
// path whose earlier digest it no longer records must have nothing a power
// loss could take back in any directory above it, so no file there can come
// back holding that digest.
func (v *fakePowerVolume) forgets(content []byte) {
	earlier, ok := v.entries[manifest.PendingName]
	if !ok {
		return
	}
	before, err := manifest.DecodePending(earlier.content)
	require.NoError(v.testingT, err)
	after, err := manifest.DecodePending(content)
	require.NoError(v.testingT, err)
	for recordedPath, digests := range before.Known {
		for _, digest := range digests {
			if slices.Contains(after.Known[recordedPath], digest) {
				continue
			}
			for directory := path.Dir(recordedPath); ; directory = path.Dir(directory) {
				if stored, resolveErr := v.resolve(directory); resolveErr == nil {
					assert.False(v.testingT, v.unsynced[storedName(stored)], "%s forgotten while %s held an unsynced change", recordedPath, directory)
				}
				if directory == "." {
					break
				}
			}
		}
	}
}

func (v *fakePowerVolume) Sync(name string) error {
	if err := v.fakeMemoryVolume.Sync(name); err != nil {
		return err
	}
	synced, err := v.resolve(name)
	require.NoError(v.testingT, err)
	delete(v.unsynced, storedName(synced))
	for stored := range v.synced {
		if _, stands := v.entries[stored]; parentOf(stored) == synced && !stands {
			v.forget(stored)
		}
	}
	for _, stored := range v.entriesIn(synced) {
		v.keep(stored)
	}
	if name == "." {
		for record := range v.landed {
			v.durable[record] = true
		}
		clear(v.landed)
	}
	return nil
}

// keep makes the entry at stored durable as it is, and with it that nothing
// else stands under its name.
func (v *fakePowerVolume) keep(stored string) {
	for was := range v.synced {
		if was == stored && v.entries[stored].mode.IsDir() || parentOf(was) != parentOf(stored) {
			continue
		}
		if was == stored || v.joins && v.fold(path.Base(was)) == v.fold(path.Base(stored)) {
			v.forget(was)
		}
	}
	v.synced[stored] = v.entries[stored]
}

// hasSettled reports whether a power loss has nothing to take back.
func (v *fakePowerVolume) hasSettled() bool {
	return maps.EqualFunc(v.entries, v.synced, func(now, was memoryEntry) bool {
		return now.mode == was.mode && string(now.content) == string(was.content)
	})
}

// settle makes everything durable, as the disk does in its own time.
func (v *fakePowerVolume) settle() {
	v.synced = maps.Clone(v.entries)
	clear(v.unsynced)
	for record := range v.landed {
		v.durable[record] = true
	}
	clear(v.landed)
}

// forget makes the absence of the entry at stored, and of everything beneath
// it, durable.
func (v *fakePowerVolume) forget(stored string) {
	for beneath := range v.synced {
		if beneath == stored || strings.HasPrefix(beneath, stored+"/") {
			delete(v.synced, beneath)
		}
	}
}

// losePower leaves the tree a power loss can: each entry that changed since its
// directory was last synced as it is or as it was then, whichever choose says of
// each, so a later change can stand where an earlier one is taken back. A
// file's own bytes are synced before its rename, so none is cut short. On a
// volume that joins names, a directory holds one entry of those that fold
// alike.
func (v *fakePowerVolume) losePower(choose func() bool) {
	stored := slices.Concat(slices.Collect(maps.Keys(v.entries)), slices.Collect(maps.Keys(v.synced)))
	slices.Sort(stored)
	left := newFakeMemoryVolume(v.joins)
	for _, at := range slices.Compact(stored) {
		now, stands := v.entries[at]
		if was, stood := v.synced[at]; stands != stood || now.mode != was.mode || string(now.content) != string(was.content) {
			if choose() {
				now, stands = was, stood
			}
		}
		parent := parentOf(at)
		if !stands || parent != "" && !left.entries[parent].mode.IsDir() {
			continue
		}
		if _, joined := left.child(parent, path.Base(at)); joined {
			continue
		}
		left.entries[at] = now
	}
	v.entries, v.synced = left.entries, maps.Clone(left.entries)
	clear(v.unsynced)
	clear(v.landed)
	for _, record := range []string{manifest.FileName, manifest.PendingName} {
		_, v.durable[record] = left.entries[record]
	}
}

// TestApply_MakesEachRecordDurableBeforeWhatItRecords holds applying to the
// order a power loss needs: the pending manifest durable before any prune or
// write, every directory steps 3 and 4 changed durable before the manifest
// records it, and the manifest durable before the pending manifest goes, so
// a power loss takes back no record while what it records stands.
func TestApply_MakesEachRecordDurableBeforeWhatItRecords(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		root func(t *testing.T) *fakeMemoryVolume
		held map[string]string
	}{
		"every step": {root: busyRoot, held: busyGeneration()},
		"a prune beside a file left as it is": {root: func(t *testing.T) *fakeMemoryVolume {
			memory := newFakeMemoryVolume(false)
			rootTracking(map[string]string{"lib/a.go": marked("0"), "lib/b.go": marked("0")},
				map[string]string{"lib/a.go": marked("0"), "lib/b.go": marked("0")})(t, memory)
			return memory
		}, held: map[string]string{"lib/a.go": "0", "z.go": "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory := tc.root(t)
			plan := plannedOver(t, memory, tc.held)
			powered := newFakePowerVolume(t, memory)
			open := func(string) (artifacts.Volume, error) { return powered, nil }

			require.NoError(t, artifacts.ApplyOn(t.Context(), open, refuseToCreate, plan))
			assert.True(t, powered.durable[manifest.FileName], "the manifest is durable once applied")
			assert.Empty(t, powered.unsynced, "nothing is left unsynced")
		})
	}
}

// TestApply_MakesWhatACutRunChangedDurable cuts a run after each of its
// operations and finishes it, by the same generation, which finds what the cut
// run wrote up to date and writes none of it again, by one whose bytes moved,
// whose pending manifest forgets a digest the cut run's records, and by one
// that drops every path. Each syncs what the cut run changed before a record
// says it is so: a power loss could else take the change back and leave a file
// whose digest no record knows.
func TestApply_MakesWhatACutRunChangedDurable(t *testing.T) {
	t.Parallel()
	held := func(content string) map[string]string {
		return map[string]string{"c.go": content, "lib/b.go": content, "lib/deep/a.go": content}
	}
	for _, kind := range volumes {
		for name, finishing := range map[string]map[string]string{
			"the same generation": held("2"), "one whose bytes moved": held("3"), "one dropping every path": nil,
		} {
			t.Run(kind.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				start := newFakeMemoryVolume(kind.joins)
				rootTracking(map[string]string{"c.go": marked("1"), "old/x.go": marked("1")}, map[string]string{"c.go": marked("1"), "old/x.go": marked("1")})(t, start)
				whole := start.clone()
				require.NoError(t, applyOn(t.Context(), whole, plannedOver(t, whole, held("2"))))
				for cut := 1; cut < whole.operations; cut++ {
					memory := start.clone()
					powered := newFakePowerVolume(t, memory)
					memory.cut = cut
					require.ErrorIs(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plannedOver(t, memory, held("2"))), errCut)
					memory.cut = 0
					require.NoError(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plannedOver(t, memory, finishing)), "cut %d", cut)
					assert.Empty(t, powered.unsynced, "cut %d: nothing is left unsynced", cut)
				}
			})
		}
	}
}

// TestApply_SyncsACollidingDirectoryACutRunChanged holds a directory a cut run
// removed an empty one from, kept since by a file its owner saved there, to being
// synced by the run after it, though no path the pending manifest records is
// beneath it: it collides with a directory of one, B/x.go.
func TestApply_SyncsACollidingDirectoryACutRunChanged(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	memory.directory("b/x.go")
	powered := newFakePowerVolume(t, memory)
	plan := plannedOver(t, memory, map[string]string{"B/x.go": "1"})
	require.Equal(t, []string{"b/x.go"}, artifacts.Describe(plan).DroppedDirectories)
	memory.put("b/mine.txt", "mine")
	memory.cut = 3
	require.ErrorIs(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plan), errCut)
	require.Equal(t, map[string]bool{"b": true}, powered.unsynced, "the run is cut as it removed b/x.go")

	memory.cut = 0
	next := plannedOver(t, memory, map[string]string{"a.go": "1"})
	assert.Equal(t, []string{".", "b"}, artifacts.Describe(next).SyncBeforePending)
	require.NoError(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, next))
	assert.Empty(t, powered.unsynced)
}

// TestApply_LeavesNoPendingManifestAPowerLossBringsBack loses the power once a
// run has finished and its owner has saved a file at a temporary path: a pending
// manifest brought back beside it would have the next run prune that file as an
// interrupted write's, where one that stays gone has it refused by name.
func TestApply_LeavesNoPendingManifestAPowerLossBringsBack(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		powered := newFakePowerVolume(t, memory)
		require.NoError(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plannedOver(t, memory, map[string]string{"lib/a.go": "1"})), kind.name)
		const saved = "lib/" + manifest.TemporaryName
		memory.put(saved, "mine")
		powered.keep(saved)

		powered.losePower(func() bool { return true })
		_, findings := planOn(t, memory, generationHolding(map[string]string{"lib/a.go": "2"}))
		assert.Equal(t, []string{wouldOverwrite + saved}, placed(findings), kind.name)
		assert.Equal(t, "mine", string(memory.entries[saved].content), kind.name)
	}
}

// TestApply_PassesOverADirectoryGoneBeforeItIsSynced holds a directory whose
// changes a cut run may have left unsynced, removed since step 1 found it or a
// file put in its place, to no error before the pending manifest lands: its going
// is a change in the root, which is synced with that manifest, and the run
// finishes with nothing of its owner's lost.
func TestApply_PassesOverADirectoryGoneBeforeItIsSynced(t *testing.T) {
	t.Parallel()
	for state, replaced := range map[string]bool{"gone": false, "a file in its place": true} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false).put("lib/a.go", marked("0"))
			memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"lib/a.go": {marked("0")}}))
			held := map[string]string{"b.go": "1"}
			plan := plannedOver(t, memory, held)
			require.Equal(t, []string{".", "lib"}, artifacts.Describe(plan).SyncBeforePending)

			var asked int
			removing := &stubHookedVolume{fakeMemoryVolume: memory, before: func(method, name string) {
				if method != "Sync" || name != "lib" {
					return
				}
				asked++
				delete(memory.entries, "lib/a.go")
				delete(memory.entries, "lib")
				if replaced {
					memory.put("lib", "mine")
				}
			}}
			require.NoError(t, artifacts.ApplyOn(t.Context(), removing.opener(), refuseToCreate, plan))
			assert.Equal(t, 1, asked, "the directory went as the run came to sync it")
			assert.Equal(t, marked("1"), string(memory.entries["b.go"].content))
			assert.Equal(t, replaced, string(memory.entries["lib"].content) == "mine")
			assert.True(t, artifacts.Describe(plannedOver(t, memory, held)).NoOp, "the run after it does nothing")
		})
	}
}

// TestApply_WritesNothingWhereItCannotSyncWhatItRead holds a sync before the
// pending manifest lands, failing, to an error naming it with the earlier
// pending manifest left as it was, so no record forgets a digest a power loss
// could bring back; the next run recovers.
func TestApply_WritesNothingWhereItCannotSyncWhatItRead(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	earlier := pendingOf(t, map[string][]string{"lib/a.go": {marked("0")}})
	memory.put(manifest.PendingName, earlier).put("lib/a.go", marked("0"))
	plan := plannedOver(t, memory, map[string]string{"lib/a.go": "1"})
	require.Equal(t, []string{".", "lib"}, artifacts.Describe(plan).SyncBeforePending)

	memory.calls, memory.fail = map[string]int{}, map[string]int{"Sync": 1}
	err := applyOn(t.Context(), memory, plan)
	require.ErrorIs(t, err, errInjected)
	assert.ErrorContains(t, err, `sync ".": `)
	assert.Equal(t, earlier, string(memory.entries[manifest.PendingName].content), "the earlier pending manifest stays")

	memory.fail = map[string]int{}
	require.NoError(t, applyOn(t.Context(), memory, plannedOver(t, memory, map[string]string{"lib/a.go": "1"})))
	assert.Equal(t, map[string]string{"lib/a.go": digestOf(marked("1"))}, manifestFiles(t, memory.entries[manifest.FileName].content))
}
