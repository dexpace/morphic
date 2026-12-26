// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// TestOsRoot_SameFileComparesWhatItDescribes holds osRoot's SameFile,
// which planning asks only where a volume joins two names, to os.SameFile,
// and its Open to an error and no file where nothing stands.
func TestOsRoot_SameFileComparesWhatItDescribes(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	for _, name := range []string{"a", "b"} {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), nil, 0o644))
	}
	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })
	first, err := opened.Lstat("a")
	require.NoError(t, err)
	again, err := opened.Lstat("a")
	require.NoError(t, err)
	second, err := opened.Lstat("b")
	require.NoError(t, err)
	assert.True(t, opened.SameFile(first, again))
	assert.False(t, opened.SameFile(first, second))

	file, err := opened.Open("gone")
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Nil(t, file, "no file stands behind the interface")
}

// TestOsRoot_LeavesNoDirectoryOpen holds a listing, one refused past its
// bound among them, and a sync to closing the directory each opened: the
// process holds the root alone open afterwards. A directory left to the garbage
// collector is closed too late to say its close failed.
func TestOsRoot_LeavesNoDirectoryOpen(t *testing.T) {
	t.Parallel()
	const descriptors = "/proc/self/fd"
	if _, err := os.Stat(descriptors); err != nil {
		t.Skipf("no list of the process's open files: %v", err)
	}
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(directory, "a", "b"), 0o755))
	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })
	_, err = opened.ReadDir(t.Context(), "a", 1)
	require.NoError(t, err)
	_, err = opened.ReadDir(t.Context(), "a", 0)
	require.ErrorIs(t, err, artifacts.ErrPastBounds)
	require.NoError(t, opened.Sync("a"))

	entries, err := os.ReadDir(descriptors)
	require.NoError(t, err)
	var held []string
	for _, listed := range entries {
		// A descriptor another test closed since is no link any more.
		if name, linkErr := os.Readlink(filepath.Join(descriptors, listed.Name())); linkErr == nil && strings.HasPrefix(name, directory) {
			held = append(held, name)
		}
	}
	assert.Equal(t, []string{directory}, held)
}

// TestLookupError_SaysANameNoVolumeHoldsDoesNotExist holds a lookup refused
// for its name, ENAMETOOLONG or EINVAL, to an error that is fs.ErrNotExist
// too, and one refused for anything else, what is above the name among them,
// to what it is alone.
func TestLookupError_SaysANameNoVolumeHoldsDoesNotExist(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cause  syscall.Errno
		absent bool
	}{
		{syscall.ENAMETOOLONG, true}, {syscall.EINVAL, true}, {syscall.ENOENT, true},
		{syscall.ENOTDIR, false}, {syscall.EACCES, false}, {syscall.EIO, false}, {syscall.ELOOP, false},
	} {
		err := artifacts.LookupError(&fs.PathError{Op: "statat", Path: "a/b", Err: tc.cause})
		require.ErrorIs(t, err, tc.cause)
		assert.Equal(t, tc.absent, errors.Is(err, fs.ErrNotExist), "%v", tc.cause)
		assert.NotContains(t, err.Error(), "a/b")
	}
	assert.NoError(t, artifacts.LookupError(nil))
}

// unholdablePaths are paths a manifest may record and no volume can hold: a
// segment past the 255 bytes most take, and one holding a NUL, each a file's
// own name and a directory's.
var unholdablePaths = []string{strings.Repeat("x", 300), strings.Repeat("x", 300) + "/f.go", "a\x00b", "a\x00/f.go"}

// TestOsRoot_FindsNothingUnderANameNoVolumeHolds holds the disk's Lstat of such
// a path to nothing there, and its Remove, which applying calls only on what a
// lookup found, to the system's own error.
func TestOsRoot_FindsNothingUnderANameNoVolumeHolds(t *testing.T) {
	t.Parallel()
	opened, err := artifacts.OpenRoot(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })
	for _, unholdable := range unholdablePaths {
		_, err = opened.Lstat(unholdable)
		require.ErrorIs(t, err, fs.ErrNotExist, "%q", unholdable)
		err = opened.Remove(unholdable)
		require.Error(t, err)
		assert.NotErrorIs(t, err, fs.ErrNotExist, "%q", unholdable)
	}
}

// TestOsRoot_RemovesNoDirectoryHoldingAnything holds the disk's Remove to a
// file, an empty directory and a symlink itself, and to refusing a directory
// that holds anything, however little, with what it holds left there.
func TestOsRoot_RemovesNoDirectoryHoldingAnything(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"file": "", "full/mine.txt": "mine", "nested/empty/x": "", "target/mine.txt": "mine"})
	require.NoError(t, os.Remove(filepath.Join(directory, "nested", "empty", "x")))
	require.NoError(t, os.Mkdir(filepath.Join(directory, "empty"), 0o755))
	require.NoError(t, os.Symlink("target", filepath.Join(directory, "link")))
	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })

	for _, name := range []string{"full", "nested"} {
		require.Error(t, opened.Remove(name), name)
	}
	for _, name := range []string{"file", "empty", "link"} {
		require.NoError(t, opened.Remove(name), name)
	}
	left, err := opened.ReadDir(t.Context(), ".", 10)
	require.NoError(t, err)
	names := make([]string, len(left))
	for index, entry := range left {
		names[index] = entry.Name()
	}
	assert.Equal(t, []string{"full", "nested", "target"}, names)
	assert.FileExists(t, filepath.Join(directory, "full", "mine.txt"))
	assert.DirExists(t, filepath.Join(directory, "nested", "empty"))
	assert.FileExists(t, filepath.Join(directory, "target", "mine.txt"), "a symlink goes, and what it leads to stays")
}

// TestOsRoot_DescribesASymlinkAsItself holds the disk's Lstat to the symlink
// at a path's last segment, whether it leads to a file, a directory, nothing
// or out of the root, at a reserved name as at any other.
func TestOsRoot_DescribesASymlinkAsItself(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"lib/a.go": ""})
	leadsTo := map[string]string{
		manifest.FileName: "lib/a.go", manifest.PendingName: "lib", manifest.PendingTemporaryName: "nothing",
		"to-file": "lib/a.go", "to-directory": "lib", "to-nothing": "nothing", "out": "..", "lib/nested": "a.go",
	}
	for name, target := range leadsTo {
		require.NoError(t, os.Symlink(target, filepath.Join(directory, filepath.FromSlash(name))))
	}
	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })
	for name := range leadsTo {
		info, lstatErr := opened.Lstat(name)
		require.NoError(t, lstatErr, name)
		assert.Equal(t, fs.ModeSymlink, info.Mode().Type(), name)
	}
}

// stubOpenDirectory opens as a directory recording what is done, its Sync and its
// Close answering an error each.
type stubOpenDirectory struct {
	openErr, syncErr, closeErr error
	done                       []string
}

func (s *stubOpenDirectory) open(name string) (artifacts.OpenDirectory, error) {
	s.done = append(s.done, "open "+name)
	return s, s.openErr
}

func (s *stubOpenDirectory) Sync() error {
	s.done = append(s.done, "sync")
	return s.syncErr
}

func (s *stubOpenDirectory) Close() error {
	s.done = append(s.done, "close")
	return s.closeErr
}

// TestSyncDirectory_OpensSyncsAndCloses holds a directory's sync to opening the one
// named, syncing it and then closing it; a sync the volume answers it cannot
// make, EINVAL or ENOTSUP, to no error; and any other failure, the open's, the
// disk's or the close's, to the error it is.
func TestSyncDirectory_OpensSyncsAndCloses(t *testing.T) {
	t.Parallel()
	unopened, failed, unclosed := errors.New("the open failed"), errors.New("the disk failed"), errors.New("the close failed")
	for _, tc := range []struct {
		name      string
		directory stubOpenDirectory
		want      []error
	}{
		{name: "one synced"},
		{name: "EINVAL", directory: stubOpenDirectory{syncErr: syscall.EINVAL}},
		{name: "ENOTSUP, wrapped", directory: stubOpenDirectory{syncErr: fmt.Errorf("sync: %w", syscall.ENOTSUP)}},
		{name: "EIO", directory: stubOpenDirectory{syncErr: syscall.EIO}, want: []error{syscall.EIO}},
		{name: "any other failure, and the close's", directory: stubOpenDirectory{syncErr: failed, closeErr: unclosed}, want: []error{failed, unclosed}},
		{name: "a close failing where no directory is synced", directory: stubOpenDirectory{syncErr: syscall.EINVAL, closeErr: unclosed}, want: []error{unclosed}},
		{name: "one that does not open", directory: stubOpenDirectory{openErr: unopened}, want: []error{unopened}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := artifacts.SyncDirectory(tc.directory.open, "lib/a")
			done := []string{"open lib/a", "sync", "close"}
			if tc.directory.openErr != nil {
				done = done[:1]
			}
			assert.Equal(t, done, tc.directory.done)
			assert.Equal(t, len(tc.want) == 0, err == nil, "%v", err)
			for _, want := range tc.want {
				assert.ErrorIs(t, err, want)
			}
		})
	}
}

// TestOsRoot_SyncOpensTheDirectoryItNames holds osRoot's Sync to no error at a
// directory that stands, and to one where none does. It is syncDirectory over
// the root's own Open, whose test holds the rest: that a disk was synced shows
// only in a trace of the system calls made.
func TestOsRoot_SyncOpensTheDirectoryItNames(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "a"), 0o755))
	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })

	require.NoError(t, opened.Sync("."))
	require.NoError(t, opened.Sync("a"))
	assert.ErrorIs(t, opened.Sync("gone"), os.ErrNotExist)
}

// TestOsRoot_StripsOSPathsOnOpenReadAndClose holds the file returned by
// osRoot.Open to stripping raw *fs.PathError paths on Read and Close while
// preserving normal reads, io.EOF, and the underlying OS error.
func TestOsRoot_StripsOSPathsOnOpenReadAndClose(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	long := strings.Repeat("d", 200)
	relative := filepath.Join(long, "f.txt")
	require.NoError(t, os.MkdirAll(filepath.Join(directory, long), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(directory, relative), []byte("hello"), 0o644))

	opened, err := artifacts.OpenRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })

	file, err := opened.Open(filepath.ToSlash(relative))
	require.NoError(t, err)
	content, err := io.ReadAll(file)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(content))
	require.NoError(t, file.Close())

	_, err = file.Read(make([]byte, 1))
	require.ErrorIs(t, err, os.ErrClosed)
	assert.EqualError(t, err, "read: file already closed")
	assert.NotContains(t, err.Error(), long)

	err = file.Close()
	require.ErrorIs(t, err, os.ErrClosed)
	assert.EqualError(t, err, "close: file already closed")
	assert.NotContains(t, err.Error(), long)
}
