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

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/naming"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// nesting is how a document nests schemas depth deep in its one component S:
// the document, the position of each schema, the outermost first, and the
// name each takes.
type nesting func(depth int) (spec string, positions []reftable.DocumentPointer, names []string)

// nestedProperties nests each schema as the property p of the one around it,
// which its key names.
func nestedProperties(depth int) (string, []reftable.DocumentPointer, []string) {
	spec := head + "paths: {}\ncomponents:\n  schemas:\n    S: " +
		strings.Repeat("{type: object, properties: {p: ", depth) + "{type: string}" + strings.Repeat("}}", depth) + "\n"
	return spec, nestedPositions(depth, "properties", "p"), slices.Repeat([]string{"p"}, depth)
}

// nestedBranches nests each schema as the first branch of a oneOf the one
// around it writes, each titled Level and so named, as the other branch of
// its list writes no title.
func nestedBranches(depth int) (string, []reftable.DocumentPointer, []string) {
	spec := head + "paths: {}\ncomponents:\n  schemas:\n    S: {oneOf: [" +
		strings.Repeat("{title: Level, oneOf: [", depth-1) + "{title: Level, type: string}" +
		strings.Repeat(", {type: integer}]}", depth-1) + ", {type: integer}]}\n"
	return spec, nestedPositions(depth, "oneOf", "0"), slices.Repeat([]string{"level"}, depth)
}

// nestedPositions returns the position of each schema of a nesting depth deep
// in S, each the tokens of step below the one around it.
func nestedPositions(depth int, step ...string) []reftable.DocumentPointer {
	positions := make([]reftable.DocumentPointer, depth)
	pointer := jsontext.Pointer("/components/schemas/S")
	for i := range positions {
		pointer = jsonpointer.Append(pointer, step...)
		positions[i] = reftable.DocumentPointer{Doc: reftable.Source, Pointer: pointer}
	}
	return positions
}

// namingAllocations returns the fewest objects naming every position of shape
// depth deep allocates in three runs, the outermost first as a lowering asks,
// each run by a Namer of its own over a table loaded before the measured
// window.
func namingAllocations(t *testing.T, shape nesting, depth int) float64 {
	t.Helper()
	spec, positions, want := shape(depth)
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
		require.Equal(t, want, names, "the name each position takes")
		fewest = min(fewest, float64(after.Mallocs-before.Mallocs))
	}
	return fewest
}

// deepestLookupAllocations returns the fewest objects naming the deepest
// position of shape depth deep allocates in three runs, each by a Namer of its
// own that named every position above it before the measured window.
func deepestLookupAllocations(t *testing.T, shape nesting, depth int) float64 {
	t.Helper()
	spec, positions, want := shape(depth)
	deepest := len(positions) - 1
	fewest := math.Inf(1)
	for range 3 {
		namer := naming.New(table(t, spec, nil), true)
		for _, position := range positions[:deepest] {
			namer.At(position)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		name := namer.At(positions[deepest])
		runtime.ReadMemStats(&after)
		require.Equal(t, want[deepest], name, "the name the deepest position takes")
		fewest = min(fewest, float64(after.Mallocs-before.Mallocs))
	}
	return fewest
}

// TestAt_NamesANestingInAllocationsLinearInItsDepth holds what naming every
// position of a nesting of properties allocates to linear growth in its depth:
// from 2n levels to 4n it grows at most 2.5 times what it grows from n to 2n.
// A lookup that builds again the pointer of each schema above its position,
// token by token, to find the title read there grows with the cube. Not
// parallel: the count is process-wide.
func TestAt_NamesANestingInAllocationsLinearInItsDepth(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	const n = 16
	one, two, four := namingAllocations(t, nestedProperties, n), namingAllocations(t, nestedProperties, 2*n),
		namingAllocations(t, nestedProperties, 4*n)
	assert.LessOrEqual(t, four-two, 2.5*(two-one), "allocations at depths %d, %d and %d: %v, %v and %v",
		n, 2*n, 4*n, one, two, four)
}

// TestAt_NamesABranchBeneathTitledBranchesInAllocationsLinearInItsDepth holds
// what naming the deepest of a nesting of titled oneOf branches allocates,
// once those above it are named, to linear growth in its depth, by the rule
// above: the walk names each branch it passes by its position before its
// title. A lookup that builds again the pointer of each list above its
// position, token by token, to count the titles its branches write grows
// with the square. Not parallel: the count is process-wide.
func TestAt_NamesABranchBeneathTitledBranchesInAllocationsLinearInItsDepth(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	const n = 16
	one, two, four := deepestLookupAllocations(t, nestedBranches, n), deepestLookupAllocations(t, nestedBranches, 2*n),
		deepestLookupAllocations(t, nestedBranches, 4*n)
	assert.LessOrEqual(t, four-two, 2.5*(two-one), "allocations at depths %d, %d and %d: %v, %v and %v",
		n, 2*n, 4*n, one, two, four)
}

// TestAt_NamesANestingOfTitledBranchesInAllocationsLinearInItsDepth holds what
// naming every branch of a nesting of titled oneOf branches allocates, the
// outermost first, to linear growth in its depth, by the rule above. A walk
// that allocates at each branch it passes on the way down, to name it by its
// position or to ask whether its title spells a position's name, grows with
// the square. Not parallel: the count is process-wide.
func TestAt_NamesANestingOfTitledBranchesInAllocationsLinearInItsDepth(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	const n = 16
	one, two, four := namingAllocations(t, nestedBranches, n), namingAllocations(t, nestedBranches, 2*n),
		namingAllocations(t, nestedBranches, 4*n)
	assert.LessOrEqual(t, four-two, 2.5*(two-one), "allocations at depths %d, %d and %d: %v, %v and %v",
		n, 2*n, 4*n, one, two, four)
}
