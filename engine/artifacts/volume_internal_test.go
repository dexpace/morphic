// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRootVolume_SameFileComparesWhatItDescribes holds rootVolume's SameFile,
// which planning asks only where a volume joins two spellings, to os.SameFile,
// and its Open to an error and no file where nothing stands.
func TestRootVolume_SameFileComparesWhatItDescribes(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	for _, name := range []string{"a", "b"} {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), nil, 0o644))
	}
	opened, err := openRoot(directory)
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

// syncAnswer is a directory whose Sync answers err.
type syncAnswer struct{ err error }

func (s syncAnswer) Sync() error { return s.err }

// TestSyncOpened_PassesOverAVolumeSyncingNoDirectory holds a sync a volume
// answers it cannot make, EINVAL or ENOTSUP, to no error, and any other
// failure, a disk's among them, to the error it is.
func TestSyncOpened_PassesOverAVolumeSyncingNoDirectory(t *testing.T) {
	t.Parallel()
	for _, unsupported := range []error{syscall.EINVAL, fmt.Errorf("sync: %w", syscall.ENOTSUP)} {
		assert.NoError(t, syncOpened(syncAnswer{err: unsupported}), "%v", unsupported)
	}
	assert.NoError(t, syncOpened(syncAnswer{}))
	failed := errors.New("the disk failed")
	assert.ErrorIs(t, syncOpened(syncAnswer{err: syscall.EIO}), syscall.EIO)
	assert.ErrorIs(t, syncOpened(syncAnswer{err: failed}), failed)
}

// TestRootVolume_SyncsADirectoryOnTheDisk holds rootVolume's Sync to a
// directory that stands, and to an error where none does.
func TestRootVolume_SyncsADirectoryOnTheDisk(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "a"), 0o755))
	opened, err := openRoot(directory)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.Close()) })

	require.NoError(t, opened.Sync("."))
	require.NoError(t, opened.Sync("a"))
	assert.ErrorIs(t, opened.Sync("gone"), os.ErrNotExist)
}
