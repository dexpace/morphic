// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"os"
	"path/filepath"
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
