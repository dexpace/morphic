// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor holds the
// assertion Plan's checked arguments leave unreached: a write at a path the
// manifest's grammar refuses has no temporary name, and none is invented.
func TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		spelled string
	}{
		{name: "bad directory", spelled: "../escape.go"},
		{name: "bad base", spelled: "a/.."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names, err := temporaryNames(t.Context(), &snapshot{}, func(name string) string { return name }, nil, nil, nil, []string{tc.spelled})
			require.Error(t, err)
			assert.Nil(t, names)
		})
	}
}

// TestTemporaryNames_DoesNotCacheEphemeralCandidatesInFold holds
// temporaryNames to checking colliding candidate names without calling the
// reader's memoized fold, so ephemeral candidates do not pollute r.folds.
func TestTemporaryNames_DoesNotCacheEphemeralCandidatesInFold(t *testing.T) {
	t.Parallel()
	const collisions = 32
	entries := make([]entry, 0, collisions)
	for number := range collisions {
		entries = append(entries, entry{name: fmt.Sprintf(".f.go%d", number), kind: kindFile})
	}
	root := newListing(entries, func(name string) string { return name })
	var asked int
	fold := func(name string) string { asked++; return name }
	held := map[string]heldArtifact{"f.go": {}}

	names, err := temporaryNames(t.Context(), &snapshot{root: root}, fold, held, nil, nil, []string{"f.go"})
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf(".f.go%d", collisions), names["f.go"])
	assert.Equal(t, 6, asked, "fold is called only for held/manifest paths and directory keys, not colliding candidates")
}

// TestCheckRecordSizes_RefusesARecordPlanningCannotReadBack holds each
// record a plan writes to the bound planning reads either manifest within: at
// it a record passes, one byte past it is refused as past bounds, naming
// which record, so no run writes what the next cannot read.
func TestCheckRecordSizes_RefusesARecordPlanningCannotReadBack(t *testing.T) {
	t.Parallel()
	atBound, pastBound := make([]byte, maxManifestBytes), make([]byte, maxManifestBytes+1)
	require.NoError(t, checkRecordSizes(atBound, atBound))
	for _, tc := range []struct {
		name                    string
		encoded, encodedPending []byte
		names                   string
	}{
		{"the manifest", pastBound, atBound, "morphic.manifest.json would hold"},
		{"the pending manifest", atBound, pastBound, "morphic.manifest.pending.json would hold"},
	} {
		err := checkRecordSizes(tc.encoded, tc.encodedPending)
		require.ErrorIs(t, err, errPastBounds, tc.name)
		assert.ErrorContains(t, err, tc.names, tc.name)
	}
}

// TestJudgeDirectoriesAbove_JudgesEachDirectoryOnce holds the directories 100
// held files pass through, three deep, to being judged once in all, counted by
// the folds asked for: judging them again for each file scans every name
// folding alike in each as many times, a product no manifest's bound holds.
func TestJudgeDirectoriesAbove_JudgesEachDirectoryOnce(t *testing.T) {
	t.Parallel()
	var asked int
	fold := func(name string) string { asked++; return name }
	root := newListing([]entry{{name: "a", kind: kindDirectory}}, fold)
	middle, bottom := newListing([]entry{{name: "b", kind: kindDirectory}}, fold), newListing([]entry{{name: "c", kind: kindDirectory}}, fold)
	root.addBeneath(0, middle)
	middle.addBeneath(0, bottom)
	bottom.addBeneath(0, newListing(nil, fold))
	held := make(map[string]heldArtifact)
	for number := range 100 {
		held[fmt.Sprintf("a/b/c/f%02d.go", number)] = heldArtifact{}
	}
	judged := &judgement{view: &snapshot{root: root}, fold: fold, held: held, refused: make(map[string]string)}
	asked = 0
	judged.judgeDirectoriesAbove(newStep3Tree(judged.view, nil, nil, nil))
	assert.Equal(t, 3, asked, "one for each directory")
	assert.Empty(t, judged.refused)
}
