// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
)

// artifact returns an artifact at path holding content.
func artifact(path, content string) emitters.Artifact {
	return emitters.Artifact{Path: path, Content: []byte(content), Header: emitters.HeaderNone}
}

// writeTree writes each path of files under directory, holding its content,
// creating the directories above it.
func writeTree(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for relative, content := range files {
		name := filepath.Join(directory, filepath.FromSlash(relative))
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o755))
		require.NoError(t, os.WriteFile(name, []byte(content), 0o644))
	}
}

// readTree returns every file under directory, keyed by its forward-slashed
// path relative to it.
func readTree(t *testing.T, directory string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, fs.WalkDir(os.DirFS(directory), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(os.DirFS(directory), name)
		files[name] = string(content)
		return err
	}))
	return files
}

// compareOn runs the tree compare against a fresh recorder, removing through
// os.Remove, and returns the recorder and whether it aborted.
func compareOn(directory string, artifacts ...emitters.Artifact) (*recordingT, bool) {
	recorder := &recordingT{}
	aborted := runOn(func() { emittertest.CompareTreeOn(recorder, directory, artifacts, os.Remove) })
	return recorder, aborted
}

func TestCompareTree_PassesOnTheTreeItsArtifactsHold(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, false)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"a.txt": "a\n", "b/c.txt": "c\n"})

	emittertest.CompareTree(t, directory, []emitters.Artifact{artifact("a.txt", "a\n"), artifact("b/c.txt", "c\n")})
	emittertest.CompareTree(t, filepath.Join(directory, "absent"), nil)
}

func TestCompareTree_ReportsAMissingAnExtraAndAChangedFile(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, false)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"same.txt": "same\n", "changed.txt": "old\n", "extra/x.txt": "x\n"})

	recorder, aborted := compareOn(directory,
		artifact("changed.txt", "new\n"), artifact("missing.txt", "m\n"), artifact("same.txt", "same\n"))
	require.False(t, aborted)
	assert.Empty(t, recorder.fatalf)
	require.Len(t, recorder.errorf, 3, "%q", recorder.errorf)
	assert.Contains(t, recorder.errorf[0], "extra/x.txt under "+directory+" is no artifact's path; -update removes it")
	assert.Contains(t, recorder.errorf[1], "golden mismatch for changed.txt under "+directory)
	assert.Regexp(t, `(?m)^\s*-.*old`, recorder.errorf[1], "the golden's line is the - one")
	assert.Regexp(t, `(?m)^\s*\+.*new`, recorder.errorf[1], "the artifact's line is the + one")
	assert.NotRegexp(t, `(?m)^\s*-.*new`, recorder.errorf[1])
	assert.Contains(t, recorder.errorf[2], "missing.txt is not under "+directory+" (run with -update to create)")
	assert.Positive(t, recorder.helperCalls)

	recorder, aborted = compareOn(filepath.Join(directory, "absent"), artifact("a.txt", "a\n"))
	require.False(t, aborted)
	require.Len(t, recorder.errorf, 1, "a directory that does not exist holds no file")
	assert.Contains(t, recorder.errorf[0], "a.txt is not under")
}

func TestCompareTree_RefusesABadCall(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	for _, update := range []bool{false, true} {
		setUpdate(t, update)
		directory := t.TempDir()
		for _, tc := range []struct {
			name      string
			directory string
			want      string
			artifacts []emitters.Artifact
		}{
			{name: "an empty directory", want: "empty directory"},
			{name: "an empty path", directory: directory, artifacts: []emitters.Artifact{artifact("", "x")}},
			{name: "the tree itself", directory: directory, artifacts: []emitters.Artifact{artifact(".", "x")}},
			{name: "an absolute path", directory: directory, artifacts: []emitters.Artifact{artifact("/a", "x")}},
			{name: "a dot segment", directory: directory, artifacts: []emitters.Artifact{artifact("./a", "x")}},
			{name: "an empty segment", directory: directory, artifacts: []emitters.Artifact{artifact("a//b", "x")}},
			{name: "a path out of the tree", directory: directory, artifacts: []emitters.Artifact{artifact("../a", "x")}},
			{name: "a path two artifacts share", directory: directory, want: `two artifacts hold path "a"`,
				artifacts: []emitters.Artifact{artifact("a", "x"), artifact("a", "y")}},
		} {
			recorder, aborted := compareOn(tc.directory, tc.artifacts...)
			require.True(t, aborted, "%s, update %v", tc.name, update)
			require.Len(t, recorder.fatalf, 1)
			want := tc.want
			if want == "" {
				want = "is not a clean, forward-slashed path of a file inside it"
			}
			assert.Contains(t, recorder.fatalf[0], want, "%s, update %v", tc.name, update)
		}
		assert.Empty(t, readTree(t, directory), "a refused call writes nothing, update %v", update)
	}
}

func TestCompareTree_ReportsATreeItCannotRead(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, false)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"file": "f\n", "tree/dir/x.txt": "x\n", "linked/a.txt": "a\n"})
	require.NoError(t, os.Symlink(filepath.Join(directory, "file"), filepath.Join(directory, "linked", "link")))

	for _, tc := range []struct {
		name      string
		directory string
		want      string
		artifacts []emitters.Artifact
	}{
		{name: "a file at the directory", directory: filepath.Join(directory, "file"),
			want: "walk " + filepath.Join(directory, "file") + ": "},
		{name: "a directory beneath a file", directory: filepath.Join(directory, "file", "sub"),
			want: "walk " + filepath.Join(directory, "file", "sub") + ": "},
		{name: "a link in the tree", directory: filepath.Join(directory, "linked"),
			artifacts: []emitters.Artifact{artifact("link", "f\n")}, want: "link is neither a directory nor a regular file"},
		{name: "an artifact where a directory stands", directory: filepath.Join(directory, "tree"),
			artifacts: []emitters.Artifact{artifact("dir", "d\n"), artifact("dir/x.txt", "x\n")}, want: "is a directory"},
	} {
		recorder, aborted := compareOn(tc.directory, tc.artifacts...)
		require.True(t, aborted, tc.name)
		require.Len(t, recorder.fatalf, 1, tc.name)
		assert.Contains(t, recorder.fatalf[0], "emittertest: compare tree: ", tc.name)
		assert.Contains(t, recorder.fatalf[0], tc.want, tc.name)
	}
}

func TestCompareTree_UpdateWritesTheTreeAndRemovesWhatItNoLongerHolds(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{
		"same.txt": "same\n", "changed.txt": "old\n", "gone/x.txt": "x\n", "becomes": "a file before\n",
	})
	artifacts := []emitters.Artifact{
		artifact("becomes/a/file.txt", "under what was a file\n"), artifact("changed.txt", "new\n"),
		artifact("new/deep/y.txt", "y\n"), artifact("same.txt", "same\n"),
	}

	recorder, aborted := compareOn(directory, artifacts...)
	require.False(t, aborted, "%q", recorder.fatalf)
	assert.Empty(t, recorder.errorf)
	want := map[string]string{
		"becomes/a/file.txt": "under what was a file\n", "changed.txt": "new\n",
		"new/deep/y.txt": "y\n", "same.txt": "same\n",
	}
	assert.Equal(t, want, readTree(t, directory))

	setUpdate(t, false)
	emittertest.CompareTree(t, directory, artifacts)
	emittertest.CompareTree(t, filepath.Join(directory, "absent"), nil)
	_, err := os.Stat(filepath.Join(directory, "absent"))
	assert.ErrorIs(t, err, fs.ErrNotExist, "comparing creates nothing")
}

func TestCompareTree_UpdateRefusesAFailedTest(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"kept.txt": "old\n"})

	recorder := &recordingT{failed: true}
	require.True(t, runOn(func() {
		emittertest.CompareTreeOn(recorder, directory, []emitters.Artifact{artifact("new.txt", "n\n")}, os.Remove)
	}))
	require.Len(t, recorder.fatalf, 1)
	assert.Contains(t, recorder.fatalf[0], "has already failed, so the tree is left as it was")
	assert.Equal(t, map[string]string{"kept.txt": "old\n"}, readTree(t, directory))
}

func TestCompareTree_UpdateReportsAFailedWrite(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	refused := errors.New("refused")
	var removed []string
	failingRemove := func(name string) error {
		removed = append(removed, name)
		return refused
	}
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"extra.txt": "x\n"})
	require.NoError(t, os.Mkdir(filepath.Join(directory, "empty"), 0o755))

	recorder := &recordingT{}
	require.True(t, runOn(func() { emittertest.CompareTreeOn(recorder, directory, nil, failingRemove) }))
	assert.Equal(t, []string{filepath.Join(directory, "extra.txt")}, removed)
	require.Len(t, recorder.fatalf, 1)
	assert.Contains(t, recorder.fatalf[0], "emittertest: update tree: refused")

	for _, tc := range []struct {
		name      string
		want      string
		artifacts []emitters.Artifact
	}{
		{name: "a directory beneath a file it wrote", want: "not a directory",
			artifacts: []emitters.Artifact{artifact("f", "f\n"), artifact("f/x", "x\n")}},
		{name: "a file where a directory stands", want: "is a directory",
			artifacts: []emitters.Artifact{artifact("empty", "e\n")}},
	} {
		recorder := &recordingT{}
		require.True(t, runOn(func() {
			emittertest.CompareTreeOn(recorder, directory, slices.Concat(tc.artifacts, []emitters.Artifact{
				artifact("extra.txt", "x\n"),
			}), os.Remove)
		}), tc.name)
		require.Len(t, recorder.fatalf, 1, tc.name)
		assert.Contains(t, recorder.fatalf[0], "emittertest: update tree: ", tc.name)
		assert.Contains(t, recorder.fatalf[0], tc.want, tc.name)
	}
}
