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

// TestPlanned_ReportsWhatItWritesPrunesAndKeeps holds the accessors a
// command's summary reads to the plan: the paths it writes, prunes and keeps,
// each in byte order, a recorded temporary file left out of the pruned.
func TestPlanned_ReportsWhatItWritesPrunesAndKeeps(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for _, volume := range volumes {
		t.Run(volume.name, func(t *testing.T) {
			t.Parallel()
			v := newMemoryVolume(volume.joins)
			listing(map[string]string{"a.go": one, "b.go": one, "c.go": one},
				map[string]string{"a.go": one, "b.go": "mine", "c.go": one, ".a.go0": "half a wri"})(t, v)
			v.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}, ".a.go0"))

			planned, findings, err := artifacts.PlanOn(t.Context(), v.opener(), root,
				generation(map[string]string{"z.go": "4", "a.go": "2"}), inputs)
			require.NoError(t, err)
			require.Len(t, findings, 1, "the owner's edit is reported")

			assert.Equal(t, root, planned.Root())
			assert.Equal(t, target, planned.Target())
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Written())
			assert.Equal(t, []string{"c.go"}, planned.Pruned(), "the recorded temporary file is pruned, and left out")
			assert.Equal(t, []string{".a.go0", "c.go"}, artifacts.Describe(planned).Prunes)
			assert.Equal(t, []string{"b.go"}, planned.Kept())

			planned.Written()[0], planned.Pruned()[0], planned.Kept()[0] = "x", "x", "x"
			assert.Equal(t, []string{"a.go", "z.go"}, planned.Written(), "each is a copy")
			assert.Equal(t, []string{"c.go"}, planned.Pruned())
			assert.Equal(t, []string{"b.go"}, planned.Kept())
		})
	}
}

// TestPlanned_KeepsALinkAtARecordedTemporaryName holds Kept to what the run
// leaves as no file of the generation's: a link at a temporary name the
// pending manifest records, which no write makes, is kept, reported and
// listed, where a file there is pruned and left out of Pruned.
func TestPlanned_KeepsALinkAtARecordedTemporaryName(t *testing.T) {
	t.Parallel()
	one := marked("1")
	v := newMemoryVolume(false)
	listing(map[string]string{"a.go": one}, map[string]string{"a.go": one})(t, v)
	v.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}, ".a.go0"))
	v.link(".a.go0")

	planned, findings, err := artifacts.PlanOn(t.Context(), v.opener(), root, generation(map[string]string{"a.go": "2"}), inputs)
	require.NoError(t, err)
	assert.Equal(t, []string{artifacts.CodeFileEdited + " .a.go0"}, placed(findings))
	assert.Equal(t, []string{".a.go0"}, planned.Kept())
	assert.Empty(t, planned.Pruned())
	assert.Equal(t, []string{"a.go"}, planned.Written())
}

func TestPlanned_TheZeroPlanReportsNothing(t *testing.T) {
	t.Parallel()
	var planned artifacts.Planned
	assert.Empty(t, planned.Root())
	assert.Empty(t, planned.Target())
	assert.Empty(t, planned.Written())
	assert.Empty(t, planned.Pruned())
	assert.Empty(t, planned.Kept())
}
