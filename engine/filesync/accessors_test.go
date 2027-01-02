// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
)

// TestChangeset_ReportsWritesPrunesAndPreserved holds the accessors a command's
// summary reads to the plan: the paths it writes, prunes and keeps as edited,
// each in byte order, a leftover temporary file left out of the pruned.
func TestChangeset_ReportsWritesPrunesAndPreserved(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, volume := range volumes {
		t.Run(volume.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(volume.joins)
			rootTracking(map[string]string{"a.go": one, "b.go": one, "c.go": one},
				map[string]string{"a.go": one, "b.go": "mine", "c.go": one, manifest.TemporaryName: "half a wri"})(t, memory)
			memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}))

			planned, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot,
				generationHolding(map[string]string{"z.go": "4", "a.go": "2"}), inputs)
			require.NoError(t, err)
			require.Len(t, findings, 1, "the owner's edit is reported")

			assert.Equal(t, testRoot, planned.Root())
			assert.Equal(t, testTarget, planned.Target())
			assert.Equal(t, []string{"a.go", "z.go"}, planned.WritePaths())
			assert.Equal(t, []string{"c.go"}, planned.PrunePaths(), "the leftover temporary file is pruned, and left out")
			assert.Equal(t, []string{manifest.TemporaryName, "c.go"}, filesync.Describe(planned).Prunes)
			assert.Equal(t, []string{"b.go"}, planned.PreservedPaths())

			planned.WritePaths()[0], planned.PrunePaths()[0], planned.PreservedPaths()[0] = "x", "x", "x"
			assert.Equal(t, []string{"a.go", "z.go"}, planned.WritePaths(), "each is a copy")
			assert.Equal(t, []string{"c.go"}, planned.PrunePaths())
			assert.Equal(t, []string{"b.go"}, planned.PreservedPaths())
		})
	}
}

// TestChangeset_CountsAPrunedFileAtACollidingPath holds PrunePaths to every
// file of the SDK a run removes, one of the generation's at a colliding path
// nothing tracks among them.
func TestChangeset_CountsAPrunedFileAtACollidingPath(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"gone.go": one}, map[string]string{"gone.go": one, "Readme.md": one})(t, memory)

	planned, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"README.md": "1"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{"Readme.md", "gone.go"}, planned.PrunePaths())
}

// TestChangeset_SaysWhetherAnErrorBlocksIt holds Blocked to a changeset whose
// records or reconciliation drew an error, each of which changes nothing,
// and apart from a plan that changes nothing because the root is up to date.
func TestChangeset_SaysWhetherAnErrorBlocksIt(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, tc := range []struct {
		name string
		root func(t *testing.T, memory *fakeMemoryVolume)
		want bool
	}{
		{name: "another target's write journal", want: true, root: func(_ *testing.T, memory *fakeMemoryVolume) {
			memory.put(manifest.PendingName, `{"schemaVersion":1,"target":"kotlin"}`)
		}},
		{name: "an owner's file at a generated path", want: true, root: func(_ *testing.T, memory *fakeMemoryVolume) {
			memory.put("a.go", "mine")
		}},
		{name: "a root already up to date", root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": one})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			tc.root(t, memory)
			planned, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
			require.NoError(t, err)
			assert.Equal(t, tc.want, planned.Blocked())
			assert.True(t, filesync.Describe(planned).NoOp, "the plan changes nothing either way")
		})
	}
}

func TestChangeset_TheZeroChangesetReportsNothing(t *testing.T) {
	t.Parallel()
	var planned filesync.Changeset
	assert.False(t, planned.Blocked())
	assert.Empty(t, planned.Root())
	assert.Empty(t, planned.Target())
	assert.Empty(t, planned.WritePaths())
	assert.Empty(t, planned.PrunePaths())
	assert.Empty(t, planned.PreservedPaths())
}
