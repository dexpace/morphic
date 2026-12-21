// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"path/filepath"
	"strings"
	"testing"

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
