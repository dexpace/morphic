// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

//go:build unix

package artifacts_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// TestApply_OnDiskSyncsNothingInADirectorysPlace finishes an interrupted run
// whose pending manifest records lib/a.go, by a generation that drops it, where
// something else has taken the place of lib by then. A rootFS opens a directory
// to sync it, so a symlink out of the root there would fail the run each time
// it is tried and a FIFO would block it: only the root, the one directory read
// above that path, is synced, and nothing outside the root changes.
func TestApply_OnDiskSyncsNothingInADirectorysPlace(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(t *testing.T, at, outside string){
		"a symlink out of the root": func(t *testing.T, at, outside string) {
			t.Helper()
			require.NoError(t, os.Symlink(outside, at))
		},
		"a symlink inside the root": func(t *testing.T, at, _ string) {
			t.Helper()
			require.NoError(t, os.Mkdir(filepath.Join(filepath.Dir(at), "util"), 0o755))
			require.NoError(t, os.Symlink("util", at))
		},
		"a dangling symlink": func(t *testing.T, at, _ string) { t.Helper(); require.NoError(t, os.Symlink("gone", at)) },
		"a regular file": func(t *testing.T, at, _ string) {
			t.Helper()
			require.NoError(t, os.WriteFile(at, []byte("mine"), 0o600))
		},
		"a FIFO":  func(t *testing.T, at, _ string) { t.Helper(); require.NoError(t, syscall.Mkfifo(at, 0o600)) },
		"nothing": func(*testing.T, string, string) {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			directory, outside := t.TempDir(), t.TempDir()
			writeTree(t, outside, map[string]string{"a.go": marked("1")})
			writeTree(t, directory, map[string]string{manifest.PendingName: pendingOf(t, map[string][]string{"lib/a.go": {marked("1")}})})
			put(t, filepath.Join(directory, "lib"), outside)
			before, err := os.Lstat(filepath.Join(outside, "a.go"))
			require.NoError(t, err)

			planned, _, err := artifacts.Plan(t.Context(), directory, generationHolding(map[string]string{"z.go": "1"}), inputs)
			require.NoError(t, err)
			require.False(t, planned.Refused())
			// Asked before applying, which a FIFO in the list would block for good.
			require.Equal(t, []string{"."}, artifacts.Describe(planned).SyncBeforePending)
			require.NoError(t, artifacts.Apply(t.Context(), planned))

			after, err := os.Lstat(filepath.Join(outside, "a.go"))
			require.NoError(t, err)
			assert.Equal(t, before.ModTime(), after.ModTime())
			assert.True(t, os.SameFile(before, after))
			assert.FileExists(t, filepath.Join(directory, "z.go"))
			assert.NoFileExists(t, filepath.Join(directory, manifest.PendingName))
		})
	}
}
