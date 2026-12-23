// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir/irtest"
)

// testingT is the part of testing.TB that Bind and CompareTree report through,
// the recorder of what each finds, so a double reaches their failure branches.
type testingT interface {
	Helper()
	Failed() bool
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

// CompareTree holds artifacts to the golden tree under directory, where each
// regular file is one artifact's content at its path, reporting every file
// missing, extra or changed, each changed one with a diff. Under -update,
// which irtest declares, it rewrites the tree to hold the artifacts alone,
// unless the test has already failed, so a regression cannot be written into
// its own golden. It refuses an empty directory name, artifacts
// emitters.CheckArtifacts refuses, as a generation's are, and a tree holding
// anything but directories and regular files.
func CompareTree(t *testing.T, directory string, artifacts []emitters.Artifact) {
	t.Helper()
	compareTree(t, directory, artifacts, diskOperations())
}

// treeOperations are the calls an update makes on the tree, handed in so a
// test reaches each failing, which no permission bit does for root.
type treeOperations struct {
	remove    func(name string) error
	mkdirAll  func(name string, permissions fs.FileMode) error
	writeFile func(name string, content []byte, permissions fs.FileMode) error
}

// diskOperations returns the operations CompareTree makes on the disk.
func diskOperations() treeOperations {
	return treeOperations{remove: os.Remove, mkdirAll: os.MkdirAll, writeFile: os.WriteFile}
}

// heldTree is what a tree holds: the content of each regular file, and each
// directory but the tree itself, by its forward-slashed path relative to it.
type heldTree struct {
	files       map[string][]byte
	directories []string
}

// compareTree is CompareTree against the testingT surface, updating through
// operations. Its refusals come before the -update branch, so a bad call is
// refused alike whether the tree is being compared or rewritten.
func compareTree(recorder testingT, directory string, artifacts []emitters.Artifact, operations treeOperations) {
	recorder.Helper()
	if directory == "" {
		recorder.Fatalf("emittertest: compare tree: empty directory name")
	}
	if err := emitters.CheckArtifacts(artifacts); err != nil {
		recorder.Fatalf("emittertest: compare tree %s: %v", directory, err)
	}
	generated := make(map[string][]byte, len(artifacts))
	for _, artifact := range artifacts {
		generated[artifact.Path] = artifact.Content
	}
	held, err := treeUnder(directory)
	if err != nil {
		recorder.Fatalf("emittertest: compare tree: %v", err)
	}
	if irtest.Update() {
		updateTree(recorder, directory, generated, held, operations)
		return
	}
	compareFiles(recorder, directory, generated, held.files)
}

// treeUnder returns what the tree under directory holds. A directory that does
// not exist holds nothing. Any other failure to walk it, such as a file
// standing there, and an entry that is neither a directory nor a regular file,
// such as a link, whose target a compare would read and an update write, are
// errors naming it.
func treeUnder(directory string) (heldTree, error) {
	held := heldTree{files: make(map[string][]byte)}
	tree := os.DirFS(directory)
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			// A tree not made yet holds nothing. An entry gone since its directory
			// was listed, which no test times, is the tree changing as it is read.
			if name == "." && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		switch {
		case entry.IsDir():
			if name != "." {
				held.directories = append(held.directories, name)
			}
			return nil
		case entry.Type().IsRegular():
			held.files[name], err = fs.ReadFile(tree, name)
			return err
		default:
			return fmt.Errorf("%s is neither a directory nor a regular file", name)
		}
	})
	if err != nil {
		return heldTree{}, fmt.Errorf("walk %s: %w", directory, err)
	}
	return held, nil
}

// compareFiles reports each file of held that generated does not name, then
// each path of generated, in byte order, that held does not list or whose
// golden file holds other bytes. It asks the disk nothing, so a golden tree
// with a file where an artifact needs a directory ends no comparison.
func compareFiles(recorder testingT, directory string, generated, held map[string][]byte) {
	recorder.Helper()
	for _, relative := range slices.Sorted(maps.Keys(held)) {
		if _, named := generated[relative]; !named {
			recorder.Errorf("emittertest: %s under %s is no artifact's path; -update removes it", relative, directory)
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(generated)) {
		golden, isHeld := held[relative]
		if !isHeld {
			recorder.Errorf("emittertest: %s is not under %s (run with -update to create)", relative, directory)
			continue
		}
		if diff := gocmp.Diff(string(golden), string(generated[relative])); diff != "" {
			recorder.Errorf("emittertest: golden mismatch for %s under %s (-golden +got); -update rewrites it:\n%s",
				relative, directory, diff)
		}
	}
}

// updateTree rewrites the tree to hold generated alone, through operations:
// it removes each file generated does not name, then each directory no path of
// generated passes through, deepest first, so a file can take the place of a
// directory it emptied, then writes each path, making the directories above it.
// A test that has already failed writes and removes nothing.
func updateTree(recorder testingT, directory string, generated map[string][]byte, held heldTree, operations treeOperations) {
	recorder.Helper()
	if recorder.Failed() {
		recorder.Fatalf("emittertest: update tree %s: the test has already failed, so the tree is left as it was",
			directory)
	}
	kept := make(map[string]bool, len(generated))
	for artifactPath := range generated {
		for above := path.Dir(artifactPath); above != "."; above = path.Dir(above) {
			kept[above] = true
		}
	}
	stale := slices.DeleteFunc(slices.Sorted(maps.Keys(held.files)), func(file string) bool {
		_, named := generated[file]
		return named
	})
	emptied := slices.DeleteFunc(slices.Clone(held.directories), func(relative string) bool { return kept[relative] })
	slices.SortFunc(emptied, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Count(b, "/"), strings.Count(a, "/")), strings.Compare(a, b))
	})
	for _, relative := range slices.Concat(stale, emptied) {
		if err := operations.remove(filepath.Join(directory, filepath.FromSlash(relative))); err != nil {
			recorder.Fatalf("emittertest: update tree: %v", err)
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(generated)) {
		name := filepath.Join(directory, filepath.FromSlash(relative))
		if err := operations.mkdirAll(filepath.Dir(name), 0o755); err != nil {
			recorder.Fatalf("emittertest: update tree: %v", err)
		}
		if err := operations.writeFile(name, generated[relative], 0o644); err != nil {
			recorder.Fatalf("emittertest: update tree: %v", err)
		}
	}
}
