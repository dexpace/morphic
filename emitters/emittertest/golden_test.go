// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

// compareOn runs the tree compare against a fresh recorder, through the
// disk's operations, and returns the recorder and whether it aborted.
func compareOn(directory string, artifacts ...emitters.Artifact) (*recordingT, bool) {
	return compareThrough(emittertest.OperationsOf(nil, nil, nil), directory, artifacts...)
}

// compareThrough is compareOn through operations.
func compareThrough(operations emittertest.TreeOperations, directory string, artifacts ...emitters.Artifact) (*recordingT, bool) {
	recorder := &recordingT{}
	aborted := runOn(func() { emittertest.CompareTreeOn(recorder, directory, artifacts, operations) })
	return recorder, aborted
}

// directoriesUnder returns every directory under directory but itself, by its
// forward-slashed path relative to it.
func directoriesUnder(t *testing.T, directory string) []string {
	t.Helper()
	var found []string
	require.NoError(t, fs.WalkDir(os.DirFS(directory), ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() && name != "." {
			found = append(found, name)
		}
		return err
	}))
	return found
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

// TestCompareTree_ReportsEveryFileWhereAFileAndADirectoryTradePlaces holds a
// comparison to every file missing and extra where the tree holds a file at a
// directory of an artifact's path, and a directory at an artifact's own.
func TestCompareTree_ReportsEveryFileWhereAFileAndADirectoryTradePlaces(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, false)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"a": "a\n", "d/e/f.txt": "f\n"})
	recorder, aborted := compareOn(directory, artifact("a/b.go", "b\n"), artifact("d", "d\n"), artifact("x/y/z.go", "z\n"))
	require.False(t, aborted, "%q", recorder.fatalf)
	require.Len(t, recorder.errorf, 5, "%q", recorder.errorf)
	for index, want := range []string{
		"a under " + directory + " is no artifact's path", "d/e/f.txt under " + directory + " is no artifact's path",
		"a/b.go is not under", "d is not under", "x/y/z.go is not under",
	} {
		assert.Contains(t, recorder.errorf[index], want)
	}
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
			{name: "an empty directory name", want: "empty directory name"},
			{name: "an empty path", directory: directory, want: `path "" is not clean`,
				artifacts: []emitters.Artifact{artifact("", "x")}},
			{name: "the tree itself", directory: directory, want: `path "." does not name a file`,
				artifacts: []emitters.Artifact{artifact(".", "x")}},
			{name: "an absolute path", directory: directory, want: `path "/a" is absolute`,
				artifacts: []emitters.Artifact{artifact("/a", "x")}},
			{name: "a dot segment", directory: directory, want: `path "./a" is not clean`,
				artifacts: []emitters.Artifact{artifact("./a", "x")}},
			{name: "an empty segment", directory: directory, want: `path "a//b" is not clean`,
				artifacts: []emitters.Artifact{artifact("a//b", "x")}},
			{name: "a path out of the tree", directory: directory, want: `path "../a" climbs above the output root`,
				artifacts: []emitters.Artifact{artifact("../a", "x")}},
			{name: "a backslash", directory: directory, want: "contains a backslash",
				artifacts: []emitters.Artifact{artifact(`a\b`, "x")}},
			{name: "a backslash out of the tree", directory: directory, want: "contains a backslash",
				artifacts: []emitters.Artifact{artifact(`..\x`, "x")}},
			{name: "a path two artifacts share", directory: directory, want: `a file "a" is already there`,
				artifacts: []emitters.Artifact{artifact("a", "x"), artifact("a", "y")}},
			{name: "two paths folding alike", directory: directory, want: `artifact 1 path "a.txt"`,
				artifacts: []emitters.Artifact{artifact("A.txt", "x"), artifact("a.txt", "y")}},
			{name: "a path beneath another's", directory: directory, want: `artifact 2 path "f/x"`,
				artifacts: []emitters.Artifact{artifact("a", "a"), artifact("f", "f"), artifact("f/x", "x")}},
			{name: "a path out of byte order", directory: directory, want: "sorts before the path of the artifact before it",
				artifacts: []emitters.Artifact{artifact("b", "b"), artifact("a", "a")}},
			{name: "the manifest's name", directory: directory, want: `artifact 0 path "morphic.manifest.json"`,
				artifacts: []emitters.Artifact{artifact("morphic.manifest.json", "{}")}},
			{name: "a device name", directory: directory, want: `artifact 0 path "con.txt"`,
				artifacts: []emitters.Artifact{artifact("con.txt", "x")}},
		} {
			recorder, aborted := compareOn(tc.directory, tc.artifacts...)
			require.True(t, aborted, "%s, update %v", tc.name, update)
			require.Len(t, recorder.fatalf, 1)
			assert.Contains(t, recorder.fatalf[0], tc.want, "%s, update %v", tc.name, update)
		}
		assert.Empty(t, readTree(t, directory), "a refused call writes nothing, update %v", update)
	}
}

func TestCompareTree_ReportsATreeItCannotRead(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	for _, update := range []bool{false, true} {
		setUpdate(t, update)
		directory := t.TempDir()
		writeTree(t, directory, map[string]string{"file": "f\n", "linked/a.txt": "a\n"})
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
				artifacts: []emitters.Artifact{artifact("link", "overwritten\n")}, want: "link is neither a directory nor a regular file"},
		} {
			recorder, aborted := compareOn(tc.directory, tc.artifacts...)
			require.True(t, aborted, "%s, update %v", tc.name, update)
			require.Len(t, recorder.fatalf, 1, tc.name)
			assert.Contains(t, recorder.fatalf[0], "emittertest: compare tree: ", tc.name)
			assert.Contains(t, recorder.fatalf[0], tc.want, tc.name)
		}
		content, err := os.ReadFile(filepath.Join(directory, "file"))
		require.NoError(t, err)
		assert.Equal(t, "f\n", string(content), "nothing is written through a link, update %v", update)
		assert.Equal(t, map[string]string{"a.txt": "a\n", "link": "f\n"}, readTree(t, filepath.Join(directory, "linked")))
	}
}

func TestCompareTree_UpdateWritesTheTreeAndRemovesWhatItNoLongerHolds(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{
		"same.txt": "same\n", "changed.txt": "old\n", "gone/x.txt": "x\n", "becomes": "a file before\n",
		"emptied/deep/z.txt": "z\n", "kept/old.txt": "o\n",
	})
	require.NoError(t, os.MkdirAll(filepath.Join(directory, "empty", "deeper"), 0o755))
	artifacts := []emitters.Artifact{
		artifact("becomes/a/file.txt", "under what was a file\n"), artifact("changed.txt", "new\n"),
		artifact("emptied", "a file where a directory was\n"), artifact("kept/new.txt", "k\n"),
		artifact("new/deep/y.txt", "y\n"), artifact("same.txt", "same\n"),
	}

	// Through the function every target's golden test calls, not the one a
	// recorder is handed: one that did nothing would pass on a tree that matches.
	emittertest.CompareTree(t, directory, artifacts)
	want := map[string]string{
		"becomes/a/file.txt": "under what was a file\n", "changed.txt": "new\n",
		"emptied": "a file where a directory was\n", "kept/new.txt": "k\n", "new/deep/y.txt": "y\n", "same.txt": "same\n",
	}
	assert.Equal(t, want, readTree(t, directory))
	assert.Equal(t, []string{"becomes", "becomes/a", "kept", "new", "new/deep"}, directoriesUnder(t, directory),
		"no directory stays that no artifact's path passes through")

	setUpdate(t, false)
	emittertest.CompareTree(t, directory, artifacts)
	emittertest.CompareTree(t, filepath.Join(directory, "absent"), nil)
	_, err := os.Stat(filepath.Join(directory, "absent"))
	assert.ErrorIs(t, err, fs.ErrNotExist, "comparing creates nothing")
}

// TestCompareTree_UpdateKeepsEveryDirectoryAboveAnArtifact runs an update a
// second time over the tree it wrote, where each directory above an artifact
// two directories deep stands, the outer one holding no file of its own: it
// removes none of them, so the tree is the same after.
func TestCompareTree_UpdateKeepsEveryDirectoryAboveAnArtifact(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	directory := t.TempDir()
	artifacts := []emitters.Artifact{artifact("a/b/c.txt", "c\n"), artifact("e.txt", "e\n")}
	for run := range 2 {
		recorder, aborted := compareOn(directory, artifacts...)
		require.False(t, aborted, "run %d: %q", run, recorder.fatalf)
		assert.Empty(t, recorder.errorf, "run %d", run)
	}
	assert.Equal(t, map[string]string{"a/b/c.txt": "c\n", "e.txt": "e\n"}, readTree(t, directory))
	assert.Equal(t, []string{"a", "a/b"}, directoriesUnder(t, directory))
}

func TestCompareTree_UpdateRefusesAFailedTest(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"kept.txt": "old\n"})

	recorder := &recordingT{failed: true}
	require.True(t, runOn(func() {
		emittertest.CompareTreeOn(recorder, directory, []emitters.Artifact{artifact("new.txt", "n\n")},
			emittertest.OperationsOf(nil, nil, nil))
	}))
	require.Len(t, recorder.fatalf, 1)
	assert.Contains(t, recorder.fatalf[0], "has already failed, so the tree is left as it was")
	assert.Equal(t, map[string]string{"kept.txt": "old\n"}, readTree(t, directory))
}

func TestCompareTree_UpdateReportsAFailedOperation(t *testing.T) {
	// Not parallel: sets the shared -update flag.
	setUpdate(t, true)
	refused := errors.New("refused")
	var called []string
	failing := func(name string) error {
		called = append(called, name)
		return refused
	}
	for _, tc := range []struct {
		name       string
		tree       map[string]string
		directory  string
		operations emittertest.TreeOperations
		wantCalled string
	}{
		{name: "a file's removal", tree: map[string]string{"extra.txt": "x\n"},
			operations: emittertest.OperationsOf(failing, nil, nil), wantCalled: "extra.txt"},
		{name: "an emptied directory's removal", directory: "empty",
			operations: emittertest.OperationsOf(failing, nil, nil), wantCalled: "empty"},
		{name: "a directory's making",
			operations: emittertest.OperationsOf(nil, func(name string, _ fs.FileMode) error { return failing(name) }, nil),
			wantCalled: "a"},
		{name: "a file's write",
			operations: emittertest.OperationsOf(nil, nil, func(name string, _ []byte, _ fs.FileMode) error {
				return failing(name)
			}), wantCalled: "a/f.txt"},
	} {
		called = nil
		directory := t.TempDir()
		writeTree(t, directory, tc.tree)
		if tc.directory != "" {
			require.NoError(t, os.Mkdir(filepath.Join(directory, tc.directory), 0o755))
		}
		recorder, aborted := compareThrough(tc.operations, directory, artifact("a/f.txt", "f\n"))
		require.True(t, aborted, tc.name)
		assert.Equal(t, []string{filepath.Join(directory, filepath.FromSlash(tc.wantCalled))}, called, tc.name)
		require.Len(t, recorder.fatalf, 1, tc.name)
		assert.Contains(t, recorder.fatalf[0], "emittertest: update tree: refused", tc.name)
	}
}
