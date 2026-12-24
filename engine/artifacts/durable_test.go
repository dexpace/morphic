// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"path"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// fakePowerVolume is a memory volume tracking what a power loss could take back:
// each standing directory holding a change no sync has made durable, and each
// record renamed in since the root was last synced. It fails t where applying acts
// on a record, or records a change, a power loss could still undo.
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

// changed records a change in the directory holding name.
func (v *fakePowerVolume) changed(name string) { v.unsynced[path.Dir(name)] = true }

// operates checks an operation steps 3 and 4 make: one the pending manifest
// records, so it must be durable first.
func (v *fakePowerVolume) operates(name string) {
	assert.True(v.testingT, v.durable[manifest.PendingName], "%s changed before the pending manifest was durable", name)
}

func (v *fakePowerVolume) Remove(name string) error {
	switch name {
	case manifest.PendingTemporaryName:
	case manifest.PendingName:
		assert.True(v.testingT, v.durable[manifest.FileName], "the pending manifest removed before the manifest was durable")
	default:
		v.operates(name)
	}
	if err := v.fakeMemoryVolume.Remove(name); err != nil {
		return err
	}
	delete(v.unsynced, name)
	v.changed(name)
	return nil
}

func (v *fakePowerVolume) Mkdir(name string) error {
	v.operates(name)
	if err := v.fakeMemoryVolume.Mkdir(name); err != nil {
		return err
	}
	v.changed(name)
	return nil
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
	if err := v.fakeMemoryVolume.Replace(ctx, name, temporary, content); err != nil {
		return err
	}
	v.changed(name)
	if name == manifest.PendingName || name == manifest.FileName {
		v.landed[name] = true
	}
	return nil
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
				assert.False(v.testingT, v.unsynced[directory], "%s forgotten while %s held an unsynced change", listedPath, directory)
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
	delete(v.unsynced, name)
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

// TestApply_MakesWhatItReadDurableBeforeForgettingIt holds a run whose
// pending manifest forgets a digest an earlier one recorded, the bytes having
// moved since a run was cut, to syncing each directory above that path before
// it lands: a power loss could else take back the cut run's changes there and
// leave a file whose digest no record knows.
func TestApply_MakesWhatItReadDurableBeforeForgettingIt(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		powered := newFakePowerVolume(t, memory)
		open := func(string) (artifacts.Volume, error) { return powered, nil }
		held := func(content string) map[string]string {
			return map[string]string{"c.go": content, "lib/b.go": content, "lib/deep/a.go": content}
		}
		memory.cut = 8
		require.ErrorIs(t, artifacts.ApplyOn(context.Background(), open, refuseToCreate, plannedOver(t, memory, held("1"))), errCut, kind.name)
		require.True(t, powered.unsynced["lib"], "%s: the cut run left lib unsynced", kind.name)

		memory.cut = 0
		plan := plannedOver(t, memory, held("2"))
		assert.Equal(t, []string{".", "lib", "lib/deep"}, artifacts.Describe(plan).SyncBeforePending, kind.name)
		require.NoError(t, artifacts.ApplyOn(context.Background(), open, refuseToCreate, plan), kind.name)
	}
}

// TestApply_WritesNothingWhereItCannotSyncWhatItForgets holds a sync before
// the pending manifest lands, failing, to an error naming it with the earlier
// pending manifest left as it was, so no record forgets a digest a power loss
// could bring back; the next run heals.
func TestApply_WritesNothingWhereItCannotSyncWhatItForgets(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	earlier := pendingOf(t, map[string][]string{"lib/a.go": {marked("0")}})
	memory.put(manifest.PendingName, earlier)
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
