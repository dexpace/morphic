// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/costtest"
)

// TestThroughLinks_CostIsLinearInTheRootsSegments holds reading a root through
// its links to linear growth in its segments, below a directory that does not
// stand, which a run reads for every target its project configures before
// the spec is read, whatever the target names.
func TestThroughLinks_CostIsLinearInTheRootsSegments(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 1024
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, segments := range sizes {
		root := filepath.Join("/morphic-engine-test-absent", strings.Repeat("a/", segments)+"b")
		counts[i] = costtest.FewestBytesAllocated(func() { _ = engine.ThroughLinks(root) })
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestThroughLinks_CostThroughNamesThatExistIsTheSquareOfThePathsLength holds
// reading a root through directories that exist to the square of its length in
// bytes, each name read by the path above it: a bound, since the file system
// reads no path past its limit.
func TestThroughLinks_CostThroughNamesThatExistIsTheSquareOfThePathsLength(t *testing.T) {
	costtest.UseOneProcessor(t)
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	// Within the 1,024 bytes macOS reads of a path, the least of the systems the
	// engine builds for.
	root := directory + strings.Repeat("/a", (1000-len(directory))/2)
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.Equal(t, root, engine.ThroughLinks(root))
	cost := costtest.FewestBytesAllocated(func() { _ = engine.ThroughLinks(root) })
	assert.LessOrEqual(t, cost, uint64(2*len(root)*len(root)), "bytes reading a root of %d bytes allocates", len(root))
}
