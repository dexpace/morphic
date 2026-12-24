// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"errors"
	"path"
	"slices"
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
}

func newFakePowerVolume(t *testing.T, memory *fakeMemoryVolume) *fakePowerVolume {
	t.Helper()
	return &fakePowerVolume{fakeMemoryVolume: memory, testingT: t, unsynced: map[string]bool{}, landed: map[string]bool{}, durable: map[string]bool{}}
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
	for listedPath, digests := range before.Known {
		for _, digest := range digests {
			if slices.Contains(after.Known[listedPath], digest) {
				continue
			}
			for directory := path.Dir(listedPath); ; directory = path.Dir(directory) {
				if stored, resolveErr := v.resolve(directory); resolveErr == nil {
					assert.False(v.testingT, v.unsynced[storedName(stored)], "%s forgotten while %s held an unsynced change", listedPath, directory)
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
	if name == "." {
		for record := range v.landed {
			v.durable[record] = true
		}
		clear(v.landed)
	}
	return nil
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
			rootListing(map[string]string{"lib/a.go": marked("0"), "lib/b.go": marked("0")},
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

			require.NoError(t, artifacts.ApplyOn(context.Background(), open, refuseToCreate, plan))
			assert.True(t, powered.durable[manifest.FileName], "the manifest is durable once applied")
			assert.Equal(t, map[string]bool{".": true}, powered.unsynced, "only the pending manifest's removal is left unsynced")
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
				rootListing(map[string]string{"c.go": marked("1"), "old/x.go": marked("1")}, map[string]string{"c.go": marked("1"), "old/x.go": marked("1")})(t, start)
				whole := start.clone()
				require.NoError(t, applyOn(t.Context(), whole, plannedOver(t, whole, held("2"))))
				for cut := 1; cut < whole.operations; cut++ {
					memory := start.clone()
					powered := newFakePowerVolume(t, memory)
					memory.cut = cut
					require.ErrorIs(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plannedOver(t, memory, held("2"))), errCut)
					memory.cut = 0
					require.NoError(t, artifacts.ApplyOn(t.Context(), powered.opener(), refuseToCreate, plannedOver(t, memory, finishing)), "cut %d", cut)
					assert.Equal(t, map[string]bool{".": true}, powered.unsynced, "cut %d: only the pending manifest's removal is left unsynced", cut)
				}
			})
		}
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
	err := applyOn(context.Background(), memory, plan)
	require.ErrorIs(t, err, errInjected)
	assert.ErrorContains(t, err, `sync ".": `)
	assert.Equal(t, earlier, string(memory.entries[manifest.PendingName].content), "the earlier pending manifest stays")

	memory.fail = map[string]int{}
	require.NoError(t, applyOn(context.Background(), memory, plannedOver(t, memory, map[string]string{"lib/a.go": "1"})))
	assert.Equal(t, map[string]string{"lib/a.go": digestOf(marked("1"))}, manifestFiles(t, memory.entries[manifest.FileName].content))
}
