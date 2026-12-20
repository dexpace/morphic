// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"path"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// powerVolume is a memory volume tracking what a power loss could take back:
// each standing directory holding a change no sync has made durable, and each
// record renamed in since the root was last synced. It fails t where applying acts
// on a record, or records a change, a power loss could still undo.
type powerVolume struct {
	*memoryVolume
	t        *testing.T
	unsynced map[string]bool
	landed   map[string]bool
	durable  map[string]bool
}

func newPowerVolume(t *testing.T, v *memoryVolume) *powerVolume {
	t.Helper()
	return &powerVolume{memoryVolume: v, t: t, unsynced: map[string]bool{}, landed: map[string]bool{}, durable: map[string]bool{}}
}

// changed records a change in the directory holding name.
func (v *powerVolume) changed(name string) { v.unsynced[path.Dir(name)] = true }

// operates checks an operation steps 3 and 4 make: one the pending manifest
// records, so it must be durable first.
func (v *powerVolume) operates(name string) {
	assert.True(v.t, v.durable[manifest.PendingName], "%s changed before the pending manifest was durable", name)
}

func (v *powerVolume) Remove(name string) error {
	switch name {
	case manifest.PendingTemporaryName:
	case manifest.PendingName:
		assert.True(v.t, v.durable[manifest.FileName], "the pending manifest removed before the manifest was durable")
	default:
		v.operates(name)
	}
	if err := v.memoryVolume.Remove(name); err != nil {
		return err
	}
	delete(v.unsynced, name)
	v.changed(name)
	return nil
}

func (v *powerVolume) Mkdir(name string) error {
	v.operates(name)
	if err := v.memoryVolume.Mkdir(name); err != nil {
		return err
	}
	v.changed(name)
	return nil
}

func (v *powerVolume) Replace(ctx context.Context, name, temp string, content []byte) error {
	switch name {
	case manifest.PendingName:
	case manifest.FileName:
		v.operates(name)
		assert.Empty(v.t, v.unsynced, "the manifest written before what it records was durable")
	default:
		v.operates(name)
	}
	if err := v.memoryVolume.Replace(ctx, name, temp, content); err != nil {
		return err
	}
	v.changed(name)
	if name == manifest.PendingName || name == manifest.FileName {
		v.landed[name] = true
	}
	return nil
}

func (v *powerVolume) Sync(name string) error {
	if err := v.memoryVolume.Sync(name); err != nil {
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
		root func(t *testing.T) *memoryVolume
		held map[string]string
	}{
		"every step": {root: busyRoot, held: busyGeneration()},
		"a prune beside a file left as it is": {root: func(t *testing.T) *memoryVolume {
			v := newMemoryVolume(false)
			listing(map[string]string{"lib/a.go": marked("0"), "lib/b.go": marked("0")},
				map[string]string{"lib/a.go": marked("0"), "lib/b.go": marked("0")})(t, v)
			return v
		}, held: map[string]string{"lib/a.go": "0", "z.go": "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := tc.root(t)
			plan := plannedOver(t, v, tc.held)
			powered := newPowerVolume(t, v)
			open := func(string) (artifacts.Volume, error) { return powered, nil }

			require.NoError(t, artifacts.ApplyOn(context.Background(), open, refuseToCreate, plan))
			assert.True(t, powered.durable[manifest.FileName], "the manifest is durable once applied")
			assert.Equal(t, map[string]bool{".": true}, powered.unsynced, "only the pending manifest's removal is left unsynced")
		})
	}
}
