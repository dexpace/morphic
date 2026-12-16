// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest_test

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/internal/costtest"
)

// TestFewestBytesAllocated_KeepsTheFewestARunAllocates runs work allocating
// 4 MiB on its first run and 1 MiB on each other, so the count is seen to be a
// run's, the fewest, and taken over three runs. Not parallel: the count is the
// process's.
func TestFewestBytesAllocated_KeepsTheFewestARunAllocates(t *testing.T) {
	costtest.UseOneProcessor(t)
	const mebibyte = 1 << 20
	runs := 0
	var kept []byte
	got := costtest.FewestBytesAllocated(func() {
		runs++
		size := mebibyte
		if runs == 1 {
			size = 4 * mebibyte
		}
		kept = make([]byte, size)
	})
	assert.Equal(t, 3, runs)
	assert.GreaterOrEqual(t, got, uint64(mebibyte), "a run allocates its slice")
	assert.Less(t, got, uint64(2*mebibyte), "the first run's 4 MiB is not the fewest")
	assert.Len(t, kept, mebibyte)
}

// TestUseOneProcessor_RestoresTheProcessorsItFound runs a subtest on one
// processor from two, and requires two once it ends. Not parallel: the setting
// is the process's.
func TestUseOneProcessor_RestoresTheProcessorsItFound(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	t.Run("one processor", func(t *testing.T) {
		costtest.UseOneProcessor(t)
		assert.Equal(t, 1, runtime.GOMAXPROCS(0))
	})
	assert.Equal(t, 2, runtime.GOMAXPROCS(0))
}
