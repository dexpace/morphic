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
// each in byte order, a recorded temporary file left out of the pruned.
func TestWritePlan_ReportsWritesPrunesAndEdited(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, volume := range volumes {
		t.Run(volume.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(volume.joins)
			rootListing(map[string]string{"a.go": one, "b.go": one, "c.go": one},
				map[string]string{"a.go": one, "b.go": "mine", "c.go": one, ".a.go0": "half a wri"})(t, memory)
			memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}, ".a.go0"))

			planned, findings, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot,
				generationHolding(map[string]string{"z.go": "4", "a.go": "2"}), inputs)
			require.NoError(t, err)
			require.Len(t, findings, 1, "the owner's edit is reported")

			assert.Equal(t, testRoot, planned.Root())
			assert.Equal(t, testTarget, planned.Target())
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Writes())
			assert.Equal(t, []string{"c.go"}, planned.Prunes(), "the recorded temporary file is pruned, and left out")
			assert.Equal(t, []string{".a.go0", "c.go"}, artifacts.Describe(planned).Prunes)
			assert.Equal(t, []string{".a.go0"}, artifacts.Describe(planned).PrunedTemporaries)
			assert.Equal(t, []string{"b.go"}, planned.Edited())

			planned.Writes()[0], planned.Prunes()[0], planned.Edited()[0] = "x", "x", "x"
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Writes(), "each is a copy")
			assert.Equal(t, []string{"c.go"}, planned.Prunes())
			assert.Equal(t, []string{"b.go"}, planned.Edited())
		})
	}
}

// TestWritePlan_CountsAPrunedFileARecordAlsoNamesTemporary holds Prunes to
// every file of the SDK a run removes: one the manifest lists, though an
// earlier pending manifest records its path as a temporary name too, as a run
// that held .x0, cut before its pending manifest went, leaves; and one of the
// generation's under a colliding path nothing lists.
func TestWritePlan_CountsAPrunedFileARecordAlsoNamesTemporary(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(false)
	rootListing(map[string]string{".x0": one, "x": one}, map[string]string{".x0": one, "x": one, "Readme.md": one})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{".x0": {one}, "x": {one}}, ".x0"))

	planned, _, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"x": "1", "README.md": "1"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{".x0", "Readme.md"}, planned.Prunes())
	assert.Empty(t, artifacts.Describe(planned).PrunedTemporaries)
}

// TestWritePlan_KeepsALinkAtARecordedTemporaryName holds Edited to what the run
// leaves as no file of the generation's: a link at a temporary name the
// pending manifest records, which no write makes, is kept, reported and
// listed, where a file there is pruned and left out of Prunes.
func TestWritePlan_KeepsALinkAtARecordedTemporaryName(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(false)
	rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}, ".a.go0"))
	memory.link(".a.go0")

	planned, findings, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "2"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{artifacts.CodeFileEdited + " .a.go0"}, placed(findings))
	assert.Equal(t, []string{".a.go0"}, planned.Edited())
	assert.Empty(t, planned.Prunes())
	assert.Equal(t, []string{"a.go"}, planned.Writes())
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
