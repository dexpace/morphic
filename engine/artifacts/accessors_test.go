// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// TestWritePlan_ReportsWritesPrunesAndEdited holds the accessors a command's
// summary reads to the plan: the paths it writes, prunes and keeps as edited,
// each in byte order, a leftover temporary file left out of the pruned.
func TestWritePlan_ReportsWritesPrunesAndEdited(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, volume := range volumes {
		t.Run(volume.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(volume.joins)
			rootListing(map[string]string{"a.go": one, "b.go": one, "c.go": one},
				map[string]string{"a.go": one, "b.go": "mine", "c.go": one, manifest.TemporaryName: "half a wri"})(t, memory)
			memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}))

			planned, findings, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot,
				generationHolding(map[string]string{"z.go": "4", "a.go": "2"}), inputs)
			require.NoError(t, err)
			require.Len(t, findings, 1, "the owner's edit is reported")

			assert.Equal(t, testRoot, planned.Root())
			assert.Equal(t, testTarget, planned.Target())
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Writes())
			assert.Equal(t, []string{"c.go"}, planned.Prunes(), "the leftover temporary file is pruned, and left out")
			assert.Equal(t, []string{manifest.TemporaryName, "c.go"}, artifacts.Describe(planned).Prunes)
			assert.Equal(t, []string{"b.go"}, planned.Edited())

			planned.Writes()[0], planned.Prunes()[0], planned.Edited()[0] = "x", "x", "x"
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Writes(), "each is a copy")
			assert.Equal(t, []string{"c.go"}, planned.Prunes())
			assert.Equal(t, []string{"b.go"}, planned.Edited())
		})
	}
}

// TestWritePlan_CountsAPrunedFileAtACollidingPath holds Prunes to every file of
// the SDK a run removes, one of the generation's under a colliding path no
// manifest lists among them.
func TestWritePlan_CountsAPrunedFileAtACollidingPath(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(false)
	rootListing(map[string]string{"gone.go": one}, map[string]string{"gone.go": one, "Readme.md": one})(t, memory)

	planned, _, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"README.md": "1"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{"Readme.md", "gone.go"}, planned.Prunes())
}

// TestWritePlan_SaysWhetherItsPlanDrewAnError holds Refused to a plan whose
// records or reconciliation drew an error, each of which changes nothing,
// and apart from a plan that changes nothing because the root is up to date.
func TestWritePlan_SaysWhetherItsPlanDrewAnError(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, tc := range []struct {
		name string
		root func(t *testing.T, memory *fakeMemoryVolume)
		want bool
	}{
		{name: "another target's pending manifest", want: true, root: func(_ *testing.T, memory *fakeMemoryVolume) {
			memory.put(manifest.PendingName, `{"schema":1,"target":"kotlin"}`)
		}},
		{name: "an owner's file at a generated path", want: true, root: func(_ *testing.T, memory *fakeMemoryVolume) {
			memory.put("a.go", "mine")
		}},
		{name: "a root already up to date", root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			tc.root(t, memory)
			planned, _, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
			require.NoError(t, err)
			assert.Equal(t, tc.want, planned.Refused())
			assert.True(t, artifacts.Describe(planned).NoOp, "the plan changes nothing either way")
		})
	}
}

func TestWritePlan_TheZeroPlanReportsNothing(t *testing.T) {
	t.Parallel()
	var planned artifacts.WritePlan
	assert.False(t, planned.Refused())
	assert.Empty(t, planned.Root())
	assert.Empty(t, planned.Target())
	assert.Empty(t, planned.Writes())
	assert.Empty(t, planned.Prunes())
	assert.Empty(t, planned.Edited())
}
