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

// testingT is the part of testing.TB that Bind and CompareTree report
// through, so a recording double reaches their failure branches.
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
// its own golden. It refuses an empty directory name, an artifact path naming
// no file inside the tree, held twice or beneath another's, and a tree
// holding anything but directories and regular files.
func CompareTree(t *testing.T, directory string, artifacts []emitters.Artifact) {
	t.Helper()
	compareTree(t, directory, artifacts, diskOperations())
}

// treeOperations are the calls an update makes on the tree, handed in so a
// test reaches each failing, which no permission bit does for root.
type treeOperations struct {
	remove    func(name string) error
	mkdirAll  func(name string, perm fs.FileMode) error
	writeFile func(name string, content []byte, perm fs.FileMode) error
}

// diskOperations returns the operations CompareTree makes on the disk.
func diskOperations() treeOperations {
	return treeOperations{remove: os.Remove, mkdirAll: os.MkdirAll, writeFile: os.WriteFile}
}

// heldTree is what a tree holds: each regular file and each directory but the
// tree itself, by its forward-slashed path relative to it.
type heldTree struct {
	files, directories []string
}

// compareTree is CompareTree against the testingT surface, updating through
// operations. Its refusals come before the -update branch, so a bad call is
// refused alike whether the tree is being compared or rewritten.
func compareTree(testingT testingT, directory string, artifacts []emitters.Artifact, operations treeOperations) {
	testingT.Helper()
	if directory == "" {
		testingT.Fatalf("emittertest: compare tree: empty directory name")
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
	for _, artifactPath := range slices.Sorted(maps.Keys(want)) {
		if above, beneath := beneathAnother(artifactPath, want); beneath {
			testingT.Fatalf("emittertest: compare tree %s: artifact path %q lies beneath artifact path %q",
				directory, artifactPath, above)
		}
	}
	held, err := treeUnder(directory)
	if err != nil {
		testingT.Fatalf("emittertest: compare tree: %v", err)
	}
	if irtest.Update() {
		updateTree(testingT, directory, want, held, operations)
		return
	}
	compareFiles(testingT, directory, want, held.files)
}

// namesAFileInside reports whether artifactPath is clean, relative and
// forward-slashed, holding no backslash, which one host reads as a separator
// and another as a name's character, and names a file inside the tree rather
// than the tree itself or a place above it.
func namesAFileInside(artifactPath string) bool {
	return artifactPath != "." && !strings.ContainsRune(artifactPath, '\\') &&
		path.Clean(artifactPath) == artifactPath && filepath.IsLocal(filepath.FromSlash(artifactPath))
}

// beneathAnother returns the nearest path of want above artifactPath, a
// directory of the tree that another artifact would make a file. Each step
// drops a segment, and the root ends the walk as "." does.
func beneathAnother(artifactPath string, want map[string][]byte) (string, bool) {
	for above := path.Dir(artifactPath); above != "." && above != "/"; above = path.Dir(above) {
		if _, held := want[above]; held {
			return above, true
		}
	}
	return "", false
}

// treeUnder returns what the tree under directory holds. A directory that does
// not exist holds nothing. Any other failure to walk it, such as a file
// standing there, and an entry that is neither a directory nor a regular file,
// such as a link, whose target a compare would read and an update write, are
// errors naming it.
func treeUnder(directory string) (heldTree, error) {
	var held heldTree
	err := fs.WalkDir(os.DirFS(directory), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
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
			held.files = append(held.files, name)
			return nil
		default:
			return fmt.Errorf("%s is neither a directory nor a regular file", name)
		}
	})
	if err != nil {
		return heldTree{}, fmt.Errorf("walk %s: %w", directory, err)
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
		if diff := gocmp.Diff(string(got), string(want[relative])); diff != "" {
			testingT.Errorf("emittertest: golden mismatch for %s under %s (-golden +got); -update rewrites it:\n%s",
				relative, directory, diff)
		}
	}
}

// updateTree rewrites the tree to hold want alone, through operations: it
// removes each file want does not name, then each directory no path of want
// passes through, deepest first, so a file can take the place of a directory
// it emptied, then writes each path of want, making the directories above it.
// A test that has already failed writes and removes nothing.
func updateTree(testingT testingT, directory string, want map[string][]byte, held heldTree, operations treeOperations) {
	testingT.Helper()
	if testingT.Failed() {
		testingT.Fatalf("emittertest: update tree %s: the test has already failed, so the tree is left as it was",
			directory)
	}
	kept := make(map[string]bool, len(want))
	for artifactPath := range want {
		for above := path.Dir(artifactPath); above != "."; above = path.Dir(above) {
			kept[above] = true
		}
	}
	stale := slices.DeleteFunc(slices.Clone(held.files), func(file string) bool {
		_, named := want[file]
		return named
	})
	emptied := slices.DeleteFunc(slices.Clone(held.directories), func(dir string) bool { return kept[dir] })
	slices.SortFunc(emptied, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Count(b, "/"), strings.Count(a, "/")), strings.Compare(a, b))
	})
	for _, relative := range slices.Concat(stale, emptied) {
		if err := operations.remove(filepath.Join(directory, filepath.FromSlash(relative))); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
	}
	for _, relative := range slices.Sorted(maps.Keys(want)) {
		name := filepath.Join(directory, filepath.FromSlash(relative))
		if err := operations.mkdirAll(filepath.Dir(name), 0o755); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
		if err := operations.writeFile(name, want[relative], 0o644); err != nil {
			testingT.Fatalf("emittertest: update tree: %v", err)
		}
	}
}
