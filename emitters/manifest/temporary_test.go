// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
)

func TestTemporaryFile_NamesTheFileBesideItsPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		listedPath string
		number     int64
		want       string
	}{
		{listedPath: "a.go", number: 0, want: ".a.go0"},
		{listedPath: "models/user.go", number: 12, want: "models/.user.go12"},
		{listedPath: "a/b/c", number: math.MaxInt64, want: "a/b/.c9223372036854775807"},
		{listedPath: manifest.FileName, number: 3, want: ".morphic.manifest.json3"},
	} {
		got, err := manifest.TemporaryFile(tc.listedPath, tc.number)
		require.NoError(t, err, tc.listedPath)
		assert.Equal(t, tc.want, got)
	}
}

func TestTemporaryFile_Refuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		listedPath string
		number     int64
		contains   string
	}{
		{listedPath: "a.go", number: -1, contains: "negative"},
		{listedPath: "", number: 0, contains: "not clean"},
		{listedPath: ".", number: 0, contains: "does not name a file"},
		{listedPath: "a/", number: 0, contains: "not clean"},
		{listedPath: "/a", number: 0, contains: "absolute"},
		{listedPath: "../a", number: 0, contains: "climbs"},
		{listedPath: `a\b`, number: 0, contains: "backslash"},
	} {
		got, err := manifest.TemporaryFile(tc.listedPath, tc.number)
		require.ErrorContains(t, err, tc.contains, "%q %d", tc.listedPath, tc.number)
		assert.Empty(t, got)
	}
}

// TestTemporaryFile_IsWhatAPendingManifestReadsBack holds the name TemporaryFile
// builds to the grammar DecodePending reads a recorded temporary file by: the
// name of a known path's file and the manifest's are read back, and one beside
// no known path is refused.
func TestTemporaryFile_IsWhatAPendingManifestReadsBack(t *testing.T) {
	t.Parallel()
	for _, listedPath := range []string{"x.go", "a/b/x.go", "a/.x", "x0", manifest.FileName} {
		for _, number := range []int64{0, 7, 10, math.MaxInt64} {
			temporary, err := manifest.TemporaryFile(listedPath, number)
			require.NoError(t, err)

			pending := validPending()
			pending.Known = map[string][]string{"x.go": {digestAlpha}, "a/b/x.go": {digestAlpha}, "a/.x": {digestAlpha}, "x0": {digestAlpha}}
			pending.TemporaryFiles = []string{temporary}
			raw, err := manifest.EncodePending(pending)
			require.NoError(t, err, "%q is read back as %q's", temporary, listedPath)
			decoded, err := manifest.DecodePending(raw)
			require.NoError(t, err)
			assert.Equal(t, []string{temporary}, decoded.TemporaryFiles)

			delete(pending.Known, listedPath)
			if listedPath != manifest.FileName {
				_, err = manifest.EncodePending(pending)
				assert.ErrorContains(t, err, "matches no known path", "%q beside no known path", temporary)
			}
		}
	}
}
