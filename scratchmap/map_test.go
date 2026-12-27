// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package scratchmap_test

import (
	"go/types"
	"reflect"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/scratchmap"
)

// fill adds n entries to m.
func fill(m map[string]int, n int) {
	for i := range n {
		m[strconv.Itoa(i)] = i
	}
}

// TestMap_EmptiesInPlaceUpToTheLimit holds Acquire to reusing the map it holds
// while the last collection left it at most scratchmap.MaxRetainedEntries
// entries, and to handing a fresh one past that: Go never shrinks a map, so
// emptying one that held a huge collection costs in proportion to it, at every
// collection after.
func TestMap_EmptiesInPlaceUpToTheLimit(t *testing.T) {
	t.Parallel()
	var mapValue scratchmap.Map[string, int]
	first := mapValue.Acquire()
	require.NotNil(t, first, "the zero Map hands a map to write to")

	for _, n := range []int{1, 2} {
		fill(mapValue.Acquire(), n)
		assert.Empty(t, mapValue.Acquire(), "a map left with %d entries is emptied", n)
	}

	fill(first, scratchmap.MaxRetainedEntries)
	atLimit := mapValue.Acquire()
	assert.Empty(t, atLimit)
	assert.Equal(t, reflect.ValueOf(first).UnsafePointer(), reflect.ValueOf(atLimit).UnsafePointer(),
		"a map left at the limit is emptied in place")

	fill(atLimit, scratchmap.MaxRetainedEntries+1)
	past := mapValue.Acquire()
	assert.Empty(t, past)
	assert.NotEqual(t, reflect.ValueOf(atLimit).UnsafePointer(), reflect.ValueOf(past).UnsafePointer(),
		"a map left past the limit is replaced")
	assert.Equal(t, reflect.ValueOf(past).UnsafePointer(), reflect.ValueOf(mapValue.Acquire()).UnsafePointer(),
		"the fresh map is the one reused from then on")
}

// TestMap_MaxRetainedEntriesIsTheMostAMapMayHoldAndBeReused pins the limit's
// value, which the cost of a collection after a large one is bounded by.
func TestMap_MaxRetainedEntriesIsTheMostAMapMayHoldAndBeReused(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1024, scratchmap.MaxRetainedEntries)
}

// TestMap_ClearsOnlyThroughAcquire holds the package to emptying a map in the
// one place the limit is checked: only Acquire clears, and nothing deletes.
func TestMap_ClearsOnlyThroughAcquire(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load(reflect.TypeFor[scratchmap.Map[string, int]]().PkgPath())
	require.NoError(t, err)
	assert.Equal(t, []string{"Acquire"}, loadedPackage.FuncsUsing(types.Universe.Lookup("clear")))
	assert.Empty(t, loadedPackage.FuncsUsing(types.Universe.Lookup("delete")))
}
