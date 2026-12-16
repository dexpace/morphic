// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir/irtest"
)

// testingT is the part of testing.TB that Bind and CompareTree report
// through, so a recording double reaches their failure branches.
type testingT interface {
	Helper()
	Failed() bool
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

// CompareTree holds artifacts to the golden tree under directory: each file
// there is one artifact's content at its path, and each artifact's path holds
// its content. It reports every file missing, extra or changed, each changed
// one with a diff. Under -update, which irtest declares, it removes each file
// no artifact holds and writes every artifact, creating the directories above
// it, unless the test has already failed, so a regression cannot be written
// into its own golden. It refuses an empty directory, an artifact path that
// names no file inside the tree or that two artifacts share, and a tree
// holding anything but directories and regular files.
func CompareTree(t *testing.T, directory string, artifacts []emitters.Artifact) {
	t.Helper()
	compareTree(t, directory, artifacts, os.Remove)
}

// compareTree is CompareTree against the testingT surface, removing a file
// through remove, so a test reaches a removal that fails. Its refusals come
// before the -update branch, so a bad call is refused alike whether the tree
// is being compared or rewritten.
func compareTree(testingT testingT, directory string, artifacts []emitters.Artifact, remove func(string) error) {
	testingT.Helper()
	if directory == "" {
		testingT.Fatalf("emittertest: compare tree: empty directory")
	}
	want := make(map[string][]byte, len(artifacts))
	for _, artifact := range artifacts {
		if !namesAFileInside(artifact.Path) {
			testingT.Fatalf("emittertest: compare tree %s: artifact path %q is not a clean, forward-slashed path "+
				"of a file inside it", directory, artifact.Path)
		}
		if _, repeated := want[artifact.Path]; repeated {
			testingT.Fatalf("emittertest: compare tree %s: two artifacts hold path %q", directory, artifact.Path)
		}
		want[artifact.Path] = artifact.Content
	}
	held, err := filesUnder(directory)
	if err != nil {
		testingT.Fatalf("emittertest: compare tree: %v", err)
	}
	if irtest.Update() {
		updateTree(testingT, directory, want, held, remove)
		return
	}
	compareFiles(testingT, directory, want, held)
}

// namesAFileInside reports whether artifactPath is clean, forward-slashed and
// relative, and names a file inside the tree rather than the tree itself or a
// place above it.
func namesAFileInside(artifactPath string) bool {
	return artifactPath != "." && !path.IsAbs(artifactPath) && path.Clean(artifactPath) == artifactPath &&
		filepath.IsLocal(filepath.FromSlash(artifactPath))
}

// filesUnder returns the path of every regular file under directory, relative
// to it and forward-slashed. A directory that does not exist holds none. Any
// other failure to walk it, such as a file standing there, and an entry that
// is neither a directory nor a regular file, such as a link, whose target a
// compare would read and an update write, are errors naming it.
func filesUnder(directory string) ([]string, error) {
	var held []string
	err := fs.WalkDir(os.DirFS(directory), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if name == "." && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		switch {
		case entry.IsDir():
			return nil
		case entry.Type().IsRegular():
			held = append(held, name)
			return nil
		default:
			return fmt.Errorf("%s is neither a directory nor a regular file", name)
		}
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", directory, err)
	}
	return held, nil
}

// compareFiles reports each file of held that want does not name, then each
// path of want, in byte order, whose file is missing or holds other bytes.
func compareFiles(testingT testingT, directory string, want map[string][]byte, held []string) {
	testingT.Helper()
	for _, relative := range held {
		if _, named := want[relative]; !named {
			testingT.Errorf("emittertest: %s under %s is no artifact's path; -update removes it", relative, directory)
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(want)) {
		got, err := os.ReadFile(filepath.Join(directory, filepath.FromSlash(relative)))
		if errors.Is(err, fs.ErrNotExist) {
			testingT.Errorf("emittertest: %s is not under %s (run with -update to create)", relative, directory)
			continue
		}
		if err != nil {
			testingT.Fatalf("emittertest: compare tree: %v", err)
		}
		if diff := cmp.Diff(string(got), string(want[relative])); diff != "" {
			testingT.Errorf("emittertest: golden mismatch for %s under %s (-golden +got); -update rewrites it:\n%s",
				relative, directory, diff)
		}
	}
}

// updateTree removes each file of held that want does not name, through
// remove, then writes each path of want, creating the directories above it. Removing first lets a
// file take the place of a directory it emptied. A test that has already
// failed writes and removes nothing.
func updateTree(testingT testingT, directory string, want map[string][]byte, held []string,
	remove func(string) error,
) {
	testingT.Helper()
	if testingT.Failed() {
		testingT.Fatalf("emittertest: update tree %s: the test has already failed, so the tree is left as it was",
			directory)
	}
	for _, relative := range held {
		if _, named := want[relative]; named {
			continue
		}
		if err := remove(filepath.Join(directory, filepath.FromSlash(relative))); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(want)) {
		name := filepath.Join(directory, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
		if err := os.WriteFile(name, want[relative], 0o644); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
	}
}
