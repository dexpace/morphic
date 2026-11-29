// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"encoding/json/jsontext"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/naming"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// nesting returns a document whose one component nests depth schemas, each
// the property p of the one around it, and the position of each, the
// outermost first.
func nesting(depth int) (string, []reftable.DocumentPointer) {
	spec := head + "paths: {}\ncomponents:\n  schemas:\n    S: " +
		strings.Repeat("{type: object, properties: {p: ", depth) + "{type: string}" + strings.Repeat("}}", depth) + "\n"
	positions := make([]reftable.DocumentPointer, depth)
	pointer := jsontext.Pointer("/components/schemas/S")
	for i := range positions {
		pointer = pointer.AppendToken("properties").AppendToken("p")
		positions[i] = reftable.DocumentPointer{Doc: reftable.Source, Pointer: pointer}
	}
	return spec, positions
}

// namingAllocations returns the fewest objects naming every position of a
// nesting depth deep allocates in three runs, the outermost first as a
// lowering asks, each run by a Namer of its own over a table loaded before
// the measured window.
func namingAllocations(t *testing.T, depth int) float64 {
	t.Helper()
	spec, positions := nesting(depth)
	fewest := math.Inf(1)
	for range 3 {
		namer := naming.New(table(t, spec, nil), true)
		names := make([]string, len(positions))
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i, position := range positions {
			names[i] = namer.At(position)
		}
		runtime.ReadMemStats(&after)
		require.Equal(t, slices.Repeat([]string{"p"}, depth), names, "each position is named by its key")
		fewest = min(fewest, float64(after.Mallocs-before.Mallocs))
	}
	return fewest
}

// TestAt_NamesANestingInAllocationsLinearInItsDepth holds what naming every
// position of a nesting allocates to linear growth in its depth: from 2n
// levels to 4n it grows at most 2.5 times what it grows from n to 2n. A lookup
// that builds again the pointer of each schema above its position, token by
// token, to find the title read there grows with the cube. Not parallel: the
// count is process-wide.
func TestAt_NamesANestingInAllocationsLinearInItsDepth(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	const n = 16
	one, two, four := namingAllocations(t, n), namingAllocations(t, 2*n), namingAllocations(t, 4*n)
	assert.LessOrEqual(t, four-two, 2.5*(two-one), "allocations at depths %d, %d and %d: %v, %v and %v",
		n, 2*n, 4*n, one, two, four)
}
