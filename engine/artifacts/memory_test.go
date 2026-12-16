// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/pathfold"
)

// errInjected is the failure a faulty volume returns.
var errInjected = errors.New("injected failure")

// memoryEntry is a file, a directory or a link of a memory volume.
type memoryEntry struct {
	content []byte
	mode    fs.FileMode
}

// memoryVolume is an output root in memory, read as planning reads a disk. It
// joins names that fold alike where joins is set, a composed and a
// decomposed letter among them, as APFS does, and joins none otherwise, as
// ext4 keeps a name's bytes: the volumes of the model on GitHub #2247. A
// failure is injected at the call fail names, counted from 1, so a test
// reaches each read the disk can fail.
type memoryVolume struct {
	entries map[string]memoryEntry
	fail    map[string]int
	calls   map[string]int
	joins   bool
}

// newMemoryVolume returns an empty root.
func newMemoryVolume(joins bool) *memoryVolume {
	return &memoryVolume{entries: make(map[string]memoryEntry), fail: make(map[string]int), calls: make(map[string]int), joins: joins}
}

// put writes a file at actual, making each directory above it.
func (v *memoryVolume) put(actual, content string) *memoryVolume {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{content: []byte(content)}
	return v
}

// directory makes an empty directory at actual and each above it.
func (v *memoryVolume) directory(actual string) {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{mode: fs.ModeDir}
}

// link makes a link at actual.
func (v *memoryVolume) link(actual string) {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{mode: fs.ModeSymlink}
}

func (v *memoryVolume) makeParents(actual string) {
	for parent := path.Dir(actual); parent != "."; parent = path.Dir(parent) {
		v.entries[parent] = memoryEntry{mode: fs.ModeDir}
	}
}

// opener returns an opener handing v out.
func (v *memoryVolume) opener() func(string) (artifacts.Volume, error) {
	return func(string) (artifacts.Volume, error) { return v, nil }
}

// call counts a call to method and returns the injected failure where it is
// the one fail names.
func (v *memoryVolume) call(method string) error {
	v.calls[method]++
	if v.fail[method] == v.calls[method] {
		return fmt.Errorf("%s: %w", method, errInjected)
	}
	return nil
}

// resolve returns the actual path name reaches, segment by segment: the entry
// of that exact name, else, on a volume that joins names, one folding alike.
func (v *memoryVolume) resolve(name string) (string, error) {
	if name == "." {
		return "", nil
	}
	actual := ""
	for segment := range strings.SplitSeq(name, "/") {
		next, ok := v.child(actual, segment)
		if !ok {
			return "", fs.ErrNotExist
		}
		actual = next
	}
	return actual, nil
}

// child returns the entry under the actual directory the volume answers
// segment with.
func (v *memoryVolume) child(directory, segment string) (string, bool) {
	exact := join(directory, segment)
	if _, ok := v.entries[exact]; ok {
		return exact, true
	}
	if !v.joins {
		return "", false
	}
	for _, kid := range v.kids(directory) {
		if pathfold.Fold(path.Base(kid)) == pathfold.Fold(segment) {
			return kid, true
		}
	}
	return "", false
}

// kids returns the entries directly under the actual directory, in byte
// order.
func (v *memoryVolume) kids(directory string) []string {
	var found []string
	for actual := range v.entries {
		parent := path.Dir(actual)
		if parent == "." {
			parent = ""
		}
		if parent == directory {
			found = append(found, actual)
		}
	}
	slices.Sort(found)
	return found
}

func (v *memoryVolume) Lstat(name string) (fs.FileInfo, error) {
	if err := v.call("Lstat"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: err}
	}
	return memoryInfo{actual: actual, entry: v.entries[actual], root: actual == ""}, nil
}

func (v *memoryVolume) ReadDir(name string, limit int) ([]fs.DirEntry, error) {
	if err := v.call("ReadDir"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, err
	}
	kids := v.kids(actual)
	if len(kids) > limit {
		return nil, fmt.Errorf("%q holds more than %d entries: %w", name, limit, artifacts.ErrPastBounds)
	}
	entries := make([]fs.DirEntry, len(kids))
	for index, kid := range kids {
		entries[index] = fs.FileInfoToDirEntry(memoryInfo{actual: kid, entry: v.entries[kid]})
	}
	return entries, nil
}

func (v *memoryVolume) Open(name string) (io.ReadCloser, error) {
	if err := v.call("Open"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, err
	}
	return &memoryFile{volume: v, reader: bytes.NewReader(v.entries[actual].content)}, nil
}

func (*memoryVolume) SameFile(one, other fs.FileInfo) bool {
	oneInfo, oneOK := one.(memoryInfo)
	otherInfo, otherOK := other.(memoryInfo)
	return oneOK && otherOK && oneInfo.actual == otherInfo.actual
}

func (v *memoryVolume) Close() error { return v.call("Close") }

// memoryFile reads a memory volume's file, failing at the read or the close
// the volume's fail names.
type memoryFile struct {
	volume *memoryVolume
	reader io.Reader
}

func (f *memoryFile) Read(p []byte) (int, error) {
	if err := f.volume.call("Read"); err != nil {
		return 0, err
	}
	return f.reader.Read(p)
}

func (f *memoryFile) Close() error { return f.volume.call("FileClose") }

// memoryInfo describes a memory volume's entry.
type memoryInfo struct {
	actual string
	entry  memoryEntry
	root   bool
}

func (i memoryInfo) Name() string { return path.Base(i.actual) }
func (i memoryInfo) Size() int64  { return int64(len(i.entry.content)) }
func (i memoryInfo) Mode() fs.FileMode {
	if i.root {
		return fs.ModeDir
	}
	return i.entry.mode
}
func (memoryInfo) ModTime() time.Time { return time.Time{} }
func (i memoryInfo) IsDir() bool      { return i.Mode().IsDir() }
func (memoryInfo) Sys() any           { return nil }

// join returns segment under the actual directory, "" being the root.
func join(directory, segment string) string {
	if directory == "" {
		return segment
	}
	return directory + "/" + segment
}
