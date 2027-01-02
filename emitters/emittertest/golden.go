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

// testingT is the part of testing.TB that Configure and CompareTree use, so a
// double reads what each reports of a failure.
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
// emitters.ValidateArtifacts refuses, as a generation's are, and a tree
// holding anything but directories and regular files.
func CompareTree(t *testing.T, directory string, artifacts []emitters.Artifact) {
	t.Helper()
	compareTree(t, directory, artifacts)
}

// compareTree is CompareTree against the testingT surface.
func compareTree(recorder testingT, directory string, artifacts []emitters.Artifact) {
	recorder.Helper()
	mismatches, err := compareOrUpdateTree(directory, artifacts, irtest.Update(), recorder.Failed(), diskOperations())
	if err != nil {
		recorder.Fatalf("emittertest: %v", err)
	}
	for _, mismatch := range mismatches {
		recorder.Errorf("emittertest: %s", mismatch)
	}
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

// goldenTree is what a golden directory holds: the content of each regular
// file, and each subdirectory, by its forward-slashed path relative to it.
type goldenTree struct {
	files       map[string][]byte
	directories []string
}

// compareOrUpdateTree compares artifacts with the golden tree under directory,
// or, where update is set, rewrites the tree to hold them through operations.
// It returns a message for each mismatch, and an error for a call CompareTree
// refuses, for an update where failed says the test has already failed, and
// for an update that fails. A call is refused alike whether the tree is being
// compared or rewritten.
func compareOrUpdateTree(directory string, artifacts []emitters.Artifact, update, failed bool, operations treeOperations) ([]string, error) {
	if directory == "" {
		return nil, errors.New("compare tree: empty directory name")
	}
	if err := emitters.ValidateArtifacts(artifacts); err != nil {
		return nil, fmt.Errorf("compare tree %s: %w", directory, err)
	}
	generated := make(map[string][]byte, len(artifacts))
	for _, artifact := range artifacts {
		generated[artifact.Path] = artifact.Content
	}
	golden, err := readGoldenTree(directory)
	if err != nil {
		return nil, fmt.Errorf("compare tree: %w", err)
	}

	switch {
	case !update:
		return compareFiles(directory, generated, golden.files), nil
	case failed:
		return nil, fmt.Errorf("update tree %s: the test has already failed, so the tree is left as it was", directory)
	}
	if err = updateTree(directory, generated, golden, operations); err != nil {
		return nil, fmt.Errorf("update tree: %w", err)
	}
	return nil, nil
}

// readGoldenTree returns what the tree under directory holds. A directory that
// does not exist holds nothing. Any other failure to walk it, such as a file
// standing there, and an entry that is neither a directory nor a regular file,
// such as a link, whose target a compare would read and an update write, are
// errors naming it.
func readGoldenTree(directory string) (goldenTree, error) {
	golden := goldenTree{files: make(map[string][]byte)}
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
				golden.directories = append(golden.directories, name)
			}
			return nil
		case entry.Type().IsRegular():
			golden.files[name], err = fs.ReadFile(tree, name)
			return err
		default:
			return fmt.Errorf("%s is neither a directory nor a regular file", name)
		}
	})
	if err != nil {
		return goldenTree{}, fmt.Errorf("walk %s: %w", directory, err)
	}
	return golden, nil
}

// compareFiles returns a message for each file of golden that generated does not
// name, then for each path of generated, in byte order, that golden does not
// list or whose golden file holds other bytes. It asks the disk nothing, so a
// golden tree with a file where an artifact needs a directory ends no
// comparison.
func compareFiles(directory string, generated, golden map[string][]byte) []string {
	var mismatches []string
	for _, relative := range slices.Sorted(maps.Keys(golden)) {
		if _, named := generated[relative]; !named {
			mismatches = append(mismatches,
				fmt.Sprintf("%s under %s is no artifact's path; -update removes it", relative, directory))
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(generated)) {
		want, exists := golden[relative]
		if !exists {
			mismatches = append(mismatches,
				fmt.Sprintf("%s is not under %s (run with -update to create)", relative, directory))
			continue
		}
		if diff := gocmp.Diff(string(want), string(generated[relative])); diff != "" {
			mismatches = append(mismatches,
				fmt.Sprintf("golden mismatch for %s under %s (-golden +got); -update rewrites it:\n%s", relative, directory, diff))
		}
	}
	return mismatches
}

// updateTree rewrites the tree to hold generated alone, through operations:
// it removes each file generated does not name, then each directory no path of
// generated passes through, deepest first, so a file can take the place of a
// directory it emptied, then writes each path, making the directories above it.
// It returns the first operation's error, with nothing done after it.
func updateTree(directory string, generated map[string][]byte, golden goldenTree, operations treeOperations) error {
	neededDirectories := make(map[string]bool, len(generated))
	for artifactPath := range generated {
		for above := path.Dir(artifactPath); above != "."; above = path.Dir(above) {
			neededDirectories[above] = true
		}
	}
	staleFiles := slices.DeleteFunc(slices.Sorted(maps.Keys(golden.files)), func(file string) bool {
		_, named := generated[file]
		return named
	})
	staleDirectories := slices.DeleteFunc(slices.Clone(golden.directories), func(relative string) bool {
		return neededDirectories[relative]
	})
	slices.SortFunc(staleDirectories, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Count(b, "/"), strings.Count(a, "/")), strings.Compare(a, b))
	})
	for _, relative := range slices.Concat(staleFiles, staleDirectories) {
		if err := operations.remove(filepath.Join(directory, filepath.FromSlash(relative))); err != nil {
			return err
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(generated)) {
		name := filepath.Join(directory, filepath.FromSlash(relative))
		if err := operations.mkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		if err := operations.writeFile(name, generated[relative], 0o644); err != nil {
			return err
		}
	}
	return nil
}
