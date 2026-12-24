// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/pathfold"
)

// errInjected is the failure a faulty volume returns.
var errInjected = errors.New("injected failure")

// errCut is what a memory volume returns once a run is cut.
var errCut = errors.New("the run is cut here")

// memoryEntry is a file, a directory or a link of a memory volume.
type memoryEntry struct {
	content []byte
	mode    fs.FileMode
}

// fakeMemoryVolume is an output root in memory, read as planning reads a disk. It
// joins names that fold alike where joins is set, a composed and a
// decomposed letter among them, as APFS does, and joins none otherwise, as
// ext4 keeps a name's bytes: the volumes of the model on GitHub #2247. A
// failure is injected at the call fail names, counted from 1, so a test
// reaches each read the disk can fail.
type fakeMemoryVolume struct {
	entries map[string]memoryEntry
	// folds memoizes pathfold.Fold for the volume and its clones, which one
	// test's goroutine reads alone.
	folds map[string]string
	fail  map[string]int
	calls map[string]int
	// operations counts what applying did, a write two: its temporary file
	// and its rename. Where cut is past 0, the operation that brings the
	// count to cut is done and then returns errCut, as a run killed there.
	operations, cut int
	joins           bool
	// takesNewName makes a replace over another spelling of a name take the
	// new one, where a volume that joins names otherwise keeps the old.
	takesNewName bool
	// pendingLanded marks the pending manifest renamed into place, so a run
	// cut before it counts as one that never ran.
	pendingLanded bool
	// recorded holds, where recording is set, the tree each operation left,
	// which is the tree a run cut after it leaves.
	recorded  []cutPoint
	recording bool
	// afterOperation, where set, runs after each operation applying does, as
	// an owner acting while a run writes.
	afterOperation func(memory *fakeMemoryVolume)
}

// cutPoint is the tree a run cut after one operation leaves, and whether its
// pending manifest had landed by then.
type cutPoint struct {
	tree          *fakeMemoryVolume
	pendingLanded bool
}

// newFakeMemoryVolume returns an empty root.
func newFakeMemoryVolume(joins bool) *fakeMemoryVolume {
	return &fakeMemoryVolume{
		entries: make(map[string]memoryEntry), folds: make(map[string]string),
		fail: make(map[string]int), calls: make(map[string]int), joins: joins,
	}
}

// put writes a file at actual, making each directory above it.
func (v *fakeMemoryVolume) put(actual, content string) *fakeMemoryVolume {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{content: []byte(content)}
	return v
}

// directory makes an empty directory at actual and each above it.
func (v *fakeMemoryVolume) directory(actual string) {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{mode: fs.ModeDir}
}

// link makes a link at actual.
func (v *fakeMemoryVolume) link(actual string) {
	v.makeParents(actual)
	v.entries[actual] = memoryEntry{mode: fs.ModeSymlink}
}

func (v *fakeMemoryVolume) makeParents(actual string) {
	for parent := path.Dir(actual); parent != "."; parent = path.Dir(parent) {
		v.entries[parent] = memoryEntry{mode: fs.ModeDir}
	}
}

// opener returns an opener handing v out.
func (v *fakeMemoryVolume) opener() func(string) (artifacts.Volume, error) {
	return func(string) (artifacts.Volume, error) { return v, nil }
}

// call counts a call to method and returns the injected failure where it is
// the one fail names.
func (v *fakeMemoryVolume) call(method string) error {
	v.calls[method]++
	if v.fail[method] == v.calls[method] {
		return fmt.Errorf("%s: %w", method, errInjected)
	}
	return nil
}

// resolve returns the actual path name reaches, segment by segment: the entry
// of that exact name, else, on a volume that joins names, one folding alike.
func (v *fakeMemoryVolume) resolve(name string) (string, error) {
	if name == "." {
		return "", nil
	}
	var actual string
	for segment := range strings.SplitSeq(name, "/") {
		if actual != "" && !v.entries[actual].mode.IsDir() {
			return "", syscall.ENOTDIR
		}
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
func (v *fakeMemoryVolume) child(directory, segment string) (string, bool) {
	exact := join(directory, segment)
	if _, ok := v.entries[exact]; ok {
		return exact, true
	}
	if !v.joins {
		return "", false
	}
	for _, entryPath := range v.entriesIn(directory) {
		if v.fold(path.Base(entryPath)) == v.fold(segment) {
			return entryPath, true
		}
	}
	return "", false
}

// fold returns name as pathfold folds it, folding each name once.
func (v *fakeMemoryVolume) fold(name string) string {
	folded, ok := v.folds[name]
	if !ok {
		folded = pathfold.Fold(name)
		v.folds[name] = folded
	}
	return folded
}

// entriesIn returns the entries directly under the actual directory, in byte
// order. An entry's parent is what its key holds before its last slash: the
// keys are clean, and cutting the key costs a deep tree no clean of each.
func (v *fakeMemoryVolume) entriesIn(directory string) []string {
	var found []string
	for actual := range v.entries {
		parent, _, nested := strings.CutLast(actual, "/")
		if !nested {
			parent = ""
		}
		if parent == directory {
			found = append(found, actual)
		}
	}
	slices.Sort(found)
	return found
}

func (v *fakeMemoryVolume) Lstat(name string) (fs.FileInfo, error) {
	if err := v.call("Lstat"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: err}
	}
	return fakeMemoryInfo{actual: actual, entry: v.entries[actual], root: actual == ""}, nil
}

func (v *fakeMemoryVolume) ReadDir(_ context.Context, name string, limit int) ([]fs.DirEntry, error) {
	if err := v.call("ReadDir"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, err
	}
	entryPaths := v.entriesIn(actual)
	if len(entryPaths) > limit {
		return nil, fmt.Errorf("%q holds more than %d entries: %w", name, limit, artifacts.ErrPastBounds)
	}
	entries := make([]fs.DirEntry, len(entryPaths))
	for index, entryPath := range entryPaths {
		entries[index] = fs.FileInfoToDirEntry(fakeMemoryInfo{actual: entryPath, entry: v.entries[entryPath]})
	}
	return entries, nil
}

func (v *fakeMemoryVolume) Open(name string) (io.ReadCloser, error) {
	if err := v.call("Open"); err != nil {
		return nil, err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return nil, err
	}
	return &fakeMemoryFile{volume: v, reader: bytes.NewReader(v.entries[actual].content)}, nil
}

func (*fakeMemoryVolume) SameFile(one, other fs.FileInfo) bool {
	oneInfo, oneOK := one.(fakeMemoryInfo)
	otherInfo, otherOK := other.(fakeMemoryInfo)
	return oneOK && otherOK && oneInfo.actual == otherInfo.actual
}

func (v *fakeMemoryVolume) Close() error { return v.call("Close") }

// Sync changes nothing, since the model loses no power, and refuses a name
// that is no standing directory, as a directory removed or never made cannot
// be opened to sync.
func (v *fakeMemoryVolume) Sync(name string) error {
	if err := v.call("Sync"); err != nil {
		return err
	}
	actual, err := v.resolve(name)
	if err == nil && actual != "" && !v.entries[actual].mode.IsDir() {
		err = syscall.ENOTDIR
	}
	if err != nil {
		return &fs.PathError{Op: "sync", Path: name, Err: err}
	}
	return nil
}

// fakeMemoryFile reads a memory volume's file, failing at the read or the close
// the volume's fail names.
type fakeMemoryFile struct {
	volume *fakeMemoryVolume
	reader io.Reader
}

func (f *fakeMemoryFile) Read(p []byte) (int, error) {
	if err := f.volume.call("Read"); err != nil {
		return 0, err
	}
	return f.reader.Read(p)
}

func (f *fakeMemoryFile) Close() error { return f.volume.call("FileClose") }

// fakeMemoryInfo describes a memory volume's entry.
type fakeMemoryInfo struct {
	actual string
	entry  memoryEntry
	root   bool
}

func (i fakeMemoryInfo) Name() string { return path.Base(i.actual) }
func (i fakeMemoryInfo) Size() int64  { return int64(len(i.entry.content)) }
func (i fakeMemoryInfo) Mode() fs.FileMode {
	if i.root {
		return fs.ModeDir
	}
	return i.entry.mode
}
func (fakeMemoryInfo) ModTime() time.Time { return time.Time{} }
func (i fakeMemoryInfo) IsDir() bool      { return i.Mode().IsDir() }
func (fakeMemoryInfo) Sys() any           { return nil }

// join returns segment under the actual directory, "" being the root.
func join(directory, segment string) string {
	if directory == "" {
		return segment
	}
	return directory + "/" + segment
}

// operated counts one operation done, and returns errCut where it is the
// one the run is cut after.
func (v *fakeMemoryVolume) operated() error {
	v.operations++
	if v.recording {
		v.recorded = append(v.recorded, cutPoint{tree: v.clone(), pendingLanded: v.pendingLanded})
	}
	if v.afterOperation != nil {
		v.afterOperation(v)
	}
	if v.cut > 0 && v.operations >= v.cut {
		return errCut
	}
	return nil
}

// parentOf returns the actual directory name's parent resolves to, or an
// error where none stands.
func (v *fakeMemoryVolume) parentOf(name string) (string, error) {
	parent := path.Dir(name)
	if parent == "." {
		return "", nil
	}
	actual, err := v.resolve(parent)
	if err != nil {
		return "", err
	}
	if !v.entries[actual].mode.IsDir() {
		return "", fmt.Errorf("%q is no directory: %w", parent, fs.ErrInvalid)
	}
	return actual, nil
}

func (v *fakeMemoryVolume) Remove(name string) error {
	if err := v.call("Remove"); err != nil {
		return err
	}
	actual, err := v.resolve(name)
	if err != nil {
		return &fs.PathError{Op: "remove", Path: name, Err: err}
	}
	if v.entries[actual].mode.IsDir() && len(v.entriesIn(actual)) > 0 {
		return &fs.PathError{Op: "remove", Path: name, Err: errDirectoryHoldsSomething}
	}
	delete(v.entries, actual)
	return v.operated()
}

// errDirectoryHoldsSomething is what removing a directory holding anything
// returns.
var errDirectoryHoldsSomething = errors.New("directory not empty")

func (v *fakeMemoryVolume) Mkdir(name string) error {
	if err := v.call("Mkdir"); err != nil {
		return err
	}
	parent, err := v.parentOf(name)
	if err != nil {
		return &fs.PathError{Op: "mkdir", Path: name, Err: err}
	}
	if _, err = v.resolve(name); err == nil {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrExist}
	}
	v.entries[join(parent, path.Base(name))] = memoryEntry{mode: fs.ModeDir}
	return v.operated()
}

// Replace writes content through temporary and renames it over name, two
// operations, as the model on GitHub #2247 writes a file: a volume that
// joins names keeps the spelling standing, or takes the new one.
func (v *fakeMemoryVolume) Replace(ctx context.Context, name, temporary string, content []byte) error {
	if err := v.call("Replace"); err != nil {
		return err
	}
	parent, err := v.parentOf(name)
	if err != nil {
		return &fs.PathError{Op: "replace", Path: name, Err: err}
	}
	if actual, resolveErr := v.resolve(name); resolveErr == nil && v.entries[actual].mode.IsDir() {
		return &fs.PathError{Op: "replace", Path: name, Err: fs.ErrExist}
	}
	if _, err = v.resolve(join(parent, temporary)); err == nil {
		return &fs.PathError{Op: "replace", Path: temporary, Err: fs.ErrExist}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	v.entries[join(parent, temporary)] = memoryEntry{content: slices.Clone(content)}
	if err = v.operated(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		delete(v.entries, join(parent, temporary))
		return err
	}
	delete(v.entries, join(parent, temporary))
	return v.rename(parent, name, content)
}

// rename puts content at name in the actual directory parent: over the file
// the volume answers name with, under its spelling or, where takesNewName is
// set, under name's.
func (v *fakeMemoryVolume) rename(parent, name string, content []byte) error {
	spelled := join(parent, path.Base(name))
	actual, err := v.resolve(name)
	if err != nil || v.takesNewName {
		if err == nil {
			delete(v.entries, actual)
		}
		actual = spelled
	}
	v.entries[actual] = memoryEntry{content: slices.Clone(content)}
	if name == manifest.PendingName {
		v.pendingLanded = true
	}
	return v.operated()
}

// clone returns a volume of v's kind holding v's tree, no call counted. The
// entries' contents are shared, since nothing writes one in place.
func (v *fakeMemoryVolume) clone() *fakeMemoryVolume {
	copied := newFakeMemoryVolume(v.joins)
	copied.takesNewName, copied.folds = v.takesNewName, v.folds
	maps.Copy(copied.entries, v.entries)
	return copied
}

// key names v's tree, each entry in byte order of actual path.
func (v *fakeMemoryVolume) key() string {
	var named strings.Builder
	for _, actual := range slices.Sorted(maps.Keys(v.entries)) {
		entry := v.entries[actual]
		named.WriteString(actual)
		if entry.mode.IsDir() {
			named.WriteString("\x01/")
		} else {
			named.WriteString("\x01=")
			named.Write(entry.content)
		}
		named.WriteString("\x02")
	}
	return named.String()
}
