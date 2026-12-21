// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor holds the
// assertion Plan's checked arguments leave unreached: a write at a path the
// manifest's grammar refuses has no temporary name, and none is invented.
func TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor(t *testing.T) {
	t.Parallel()
	judged := &judgement{
		view: &snapshot{listings: map[string]listing{}}, fold: func(name string) string { return name },
		held: map[string]heldArtifact{}, listed: map[string]bool{},
	}
	names, err := temporaryNames(judged, []string{"../escape.go"})
	require.Error(t, err)
	assert.Nil(t, names)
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
