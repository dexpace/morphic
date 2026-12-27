// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/project"
)

// projectText is a project of one target whose output is relative.
const projectText = `{"version":1,"planPolicy":{"version":1},"targets":{"go":{"output":"sdk/go","options":{}}}}`

// writeProject writes text to project.json in directory and returns its path.
func writeProject(t *testing.T, directory, text string) string {
	t.Helper()
	path := filepath.Join(directory, "project.json")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

// realDirectory returns a directory of the test's own with its links resolved,
// as a project file's directory is located.
func realDirectory(t *testing.T) string {
	t.Helper()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return directory
}

// TestReadProject_ResolvesOutputsBesideTheFile holds a project read from a file
// to what Decode returns of its bytes against the file's directory, the upgrade
// report among it.
func TestReadProject_ResolvesOutputsBesideTheFile(t *testing.T) {
	t.Parallel()
	directory := realDirectory(t)
	want, wantReport, err := project.Decode([]byte(projectText), directory)
	require.NoError(t, err)
	got, report, err := engine.ReadProject(t.Context(), writeProject(t, directory, projectText))
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
	assert.Empty(t, cmp.Diff(wantReport, report), "(-want +got)")
	assert.Equal(t, filepath.Join(directory, "sdk", "go"), got.Targets["go"].Output)
}

func TestReadProject_LocatesAProjectAsASpecIsLocated(t *testing.T) {
	t.Parallel()
	resolved := realDirectory(t)
	writeProject(t, resolved, projectText)

	symlinkDirectory := filepath.Join(realDirectory(t), "linked")
	require.NoError(t, os.Symlink(resolved, symlinkDirectory))
	got, _, err := engine.ReadProject(t.Context(), filepath.Join(symlinkDirectory, "project.json"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(resolved, "sdk", "go"), got.Targets["go"].Output, "its directory's links are resolved")

	beside := realDirectory(t)
	link := filepath.Join(beside, "project.json")
	require.NoError(t, os.Symlink(filepath.Join(resolved, "project.json"), link))
	got, _, err = engine.ReadProject(t.Context(), link)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(beside, "sdk", "go"), got.Targets["go"].Output, "a project that is a link is read beside it")
}

func TestReadProject_RefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		cancelled bool
		path      func(t *testing.T) string
		want      error
		contains  string
	}{
		{name: "a missing file", path: func(t *testing.T) string {
			return filepath.Join(t.TempDir(), "absent.json")
		}, want: os.ErrNotExist, contains: "read project file"},
		{name: "a trailing slash", path: func(t *testing.T) string {
			return writeProject(t, t.TempDir(), projectText) + "/"
		}, contains: "read project file"},
		{name: "a missing intermediate segment", path: func(t *testing.T) string {
			directory := t.TempDir()
			writeProject(t, directory, projectText)
			return directory + "/missing/../project.json"
		}, want: os.ErrNotExist, contains: "read project file"},
		{name: "a directory", path: func(t *testing.T) string { return t.TempDir() }, contains: "read project file"},
		{name: "a URL", path: func(*testing.T) string { return "https://example.com/project.json" },
			contains: "no file path"},
		{name: "a cancelled run", cancelled: true, path: func(t *testing.T) string {
			return writeProject(t, t.TempDir(), projectText)
		}, want: context.Canceled},
		{name: "a file past the bound", path: func(t *testing.T) string {
			text := projectText + string(bytes.Repeat([]byte(" "), engine.MaxConfigurationBytes))
			return writeProject(t, t.TempDir(), text)
		}, contains: "holds more than"},
		{name: "a file Decode refuses", path: func(t *testing.T) string {
			return writeProject(t, t.TempDir(), `{"planPolicy":{"version":1}}`)
		}, want: options.ErrInvalidVersion},
		{name: "a project sharing a root", path: func(t *testing.T) string {
			return writeProject(t, t.TempDir(), `{"version":1,"planPolicy":{"version":1},"targets":{`+
				`"go":{"output":"out","options":{}},"ts":{"output":"OUT","options":{}}}}`)
		}, want: project.ErrOverlappingRoots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			if tc.cancelled {
				cancel()
			}
			path := tc.path(t)
			got, report, err := engine.ReadProject(ctx, path)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
			assert.ErrorContains(t, err, path, "the error names the file")
			assert.Empty(t, report)
			assert.Empty(t, got.Targets)
		})
	}
}

// errLocate is what a failing locate returns.
var errLocate = errors.New("the working directory is gone")

func TestReadProject_RefusesAPathItCannotLocate(t *testing.T) {
	t.Parallel()
	_, _, err := engine.ReadProjectLocatedBy(t.Context(), "project.json", func(string) (string, error) {
		return "", errLocate
	})
	require.ErrorIs(t, err, errLocate)
	assert.ErrorContains(t, err, `locate project file "project.json"`)
}

// TestReadProject_TakesAFileAtTheBound holds the bound at its edge: a file of
// exactly MaxConfigurationBytes is read, one byte more is refused above.
func TestReadProject_TakesAFileAtTheBound(t *testing.T) {
	t.Parallel()
	text := projectText + string(bytes.Repeat([]byte(" "), engine.MaxConfigurationBytes-len(projectText)))
	require.Len(t, text, engine.MaxConfigurationBytes)
	got, _, err := engine.ReadProject(t.Context(), writeProject(t, realDirectory(t), text))
	require.NoError(t, err)
	assert.Len(t, got.Targets, 1)
}
