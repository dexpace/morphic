// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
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
	generated := map[string]generatedArtifact{"f.go": {}}

	names, err := temporaryNames(t.Context(), &snapshot{root: root}, fold, generated, nil, nil, []string{"f.go"})
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf(".f.go%d", collisions), names["f.go"])
	assert.Equal(t, 6, asked, "fold is called only for generated/manifest paths and directory keys, not colliding candidates")
}

// TestDirectoriesAbove_VisitsASharedDirectoryOnce holds the directories above 1
// and 256 files sharing one chain 256 deep to nearly the same bytes allocated:
// gathering the chain again for each file grows with files times depth. Not
// parallel: the count is the process's.
func TestDirectoriesAbove_VisitsASharedDirectoryOnce(t *testing.T) {
	costtest.UseOneProcessor(t)
	const depth, files = 256, 256
	unfolded := func(name string) string { return name }
	root := newListing([]entry{{name: "a", kind: kindDirectory}}, unfolded)
	deepest := root
	for level := range depth {
		next := newListing([]entry{{name: "a", kind: kindDirectory}}, unfolded)
		next.storedPath = strings.Repeat("a/", level) + "a"
		deepest.addSubdirectory(0, next)
		deepest = next
	}
	paths := make([]string, files)
	for index := range files {
		paths[index] = strings.Repeat("a/", depth) + fmt.Sprintf("f%03d.go", index)
	}
	bytesFor := func(count int) uint64 {
		return costtest.FewestBytesAllocated(func() {
			require.Len(t, directoriesAbove(&snapshot{root: root}, slices.Values(paths[:count])), depth+1)
		})
	}
	assert.Less(t, bytesFor(files), 2*bytesFor(1), "bytes gathering the directories above 256 files of one chain, and above 1")
}

// TestCheckManifestSizes_RefusesARecordPlanningCannotReadBack holds each
// manifest a plan writes to the bound planning reads either manifest within: at
// it a record passes, one byte past it is refused as past bounds, naming
// which record, so no run writes what the next cannot read.
func TestCheckManifestSizes_RefusesARecordPlanningCannotReadBack(t *testing.T) {
	t.Parallel()
	atBound, pastBound := make([]byte, maxManifestBytes), make([]byte, maxManifestBytes+1)
	require.NoError(t, checkManifestSizes(atBound, atBound))
	for _, tc := range []struct {
		name                    string
		encoded, encodedPending []byte
		names                   string
	}{
		{"the manifest", pastBound, atBound, "morphic.manifest.json would hold"},
		{"the pending manifest", atBound, pastBound, "morphic.manifest.pending.json would hold"},
	} {
		err := checkManifestSizes(tc.encoded, tc.encodedPending)
		require.ErrorIs(t, err, errLimitExceeded, tc.name)
		assert.ErrorContains(t, err, tc.names, tc.name)
	}
}

// TestCheckAncestorCollisions_ChecksEachDirectoryOnce holds the directories 100
// generated files pass through, three deep, to being checked once in all, counted
// by the folds asked for: checking them again for each file scans every name
// folding alike in each as many times, a product no manifest's bound holds.
func TestCheckAncestorCollisions_ChecksEachDirectoryOnce(t *testing.T) {
	t.Parallel()
	var asked int
	fold := func(name string) string { asked++; return name }
	root := newListing([]entry{{name: "a", kind: kindDirectory}}, fold)
	middle, bottom := newListing([]entry{{name: "b", kind: kindDirectory}}, fold), newListing([]entry{{name: "c", kind: kindDirectory}}, fold)
	root.addSubdirectory(0, middle)
	middle.addSubdirectory(0, bottom)
	bottom.addSubdirectory(0, newListing(nil, fold))
	generated := make(map[string]generatedArtifact)
	for number := range 100 {
		generated[fmt.Sprintf("a/b/c/f%02d.go", number)] = generatedArtifact{}
	}
	reconciled := &reconciler{snapshot: &snapshot{root: root}, fold: fold, generated: generated, refused: make(map[string]string)}
	asked = 0
	reconciled.checkAncestorCollisions(newPrunedTree(reconciled.snapshot, nil, nil, nil))
	assert.Equal(t, 3, asked, "one for each directory")
	assert.Empty(t, reconciled.refused)
}
