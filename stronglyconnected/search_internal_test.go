// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cycleVisitor walks a single directed cycle 0 -> 1 -> ... -> n-1 -> 0 so all
// four internal slices (met, stack, path, members) grow to n entries.
type cycleVisitor struct {
	length     int
	components int
}

// Edge returns the single outgoing edge on the cycle.
func (visitor *cycleVisitor) Edge(from, index int) (int, bool, bool) {
	if index > 0 {
		return 0, false, false
	}
	return (from + 1) % visitor.length, true, true
}

// LeaveVertex does nothing.
func (*cycleVisitor) LeaveVertex(int) {}

// CloseComponent counts closed components.
func (visitor *cycleVisitor) CloseComponent([]int) { visitor.components++ }

// TestSearch_ResetRetainsOrReleasesAtMaxRetainedMapSizeBoundary pins both sides
// of maxRetainedMapSize (4096 vs 4097) for mapNumbers and internal slices. It
// does not run in parallel because AllocsPerRun measures process allocations.
func TestSearch_ResetRetainsOrReleasesAtMaxRetainedMapSizeBoundary(t *testing.T) {
	// Exact map boundary: len == maxRetainedMapSize retains the same map.
	atLimitVisitor := &cycleVisitor{length: maxRetainedMapSize}
	atLimit := NewSearch[int](atLimitVisitor)
	atLimit.From(0)
	require.Equal(t, 1, atLimitVisitor.components)
	require.Len(t, atLimit.numbers.(mapNumbers[int]), maxRetainedMapSize)
	beforePointer := reflect.ValueOf(atLimit.numbers).Pointer()
	atLimit.Reset()
	afterPointer := reflect.ValueOf(atLimit.numbers).Pointer()
	assert.Equal(t, beforePointer, afterPointer, "map with len == maxRetainedMapSize is retained")
	assert.Empty(t, atLimit.numbers.(mapNumbers[int]), "retained map is cleared")

	// Exact slice cap boundary: cap == maxRetainedMapSize retains backing arrays
	// and allocates nothing on reuse.
	retained := NewSearch[int](&cycleVisitor{length: 32})
	retained.met = make([]metVertex[int], 0, maxRetainedMapSize)
	retained.stack = make([]int, 0, maxRetainedMapSize)
	retained.path = make([]pathStep, 0, maxRetainedMapSize)
	retained.members = make([]int, 0, maxRetainedMapSize)
	retained.From(0)
	retained.Reset()
	assert.Equal(t, maxRetainedMapSize, cap(retained.met), "met at exact cap is retained")
	assert.Equal(t, maxRetainedMapSize, cap(retained.stack), "stack at exact cap is retained")
	assert.Equal(t, maxRetainedMapSize, cap(retained.path), "path at exact cap is retained")
	assert.Equal(t, maxRetainedMapSize, cap(retained.members), "members at exact cap is retained")
	allocs := testing.AllocsPerRun(5, func() {
		retained.From(0)
		retained.Reset()
	})
	assert.Zero(t, allocs, "reusing retained map and slices allocates nothing")

	// One past boundary: len == maxRetainedMapSize + 1 replaces the map with a
	// distinct backing map and releases all oversized slice backing arrays.
	overLimitVisitor := &cycleVisitor{length: maxRetainedMapSize + 1}
	overLimit := NewSearch[int](overLimitVisitor)
	overLimit.From(0)
	require.Equal(t, 1, overLimitVisitor.components)
	require.Len(t, overLimit.numbers.(mapNumbers[int]), maxRetainedMapSize+1)
	overBeforePointer := reflect.ValueOf(overLimit.numbers).Pointer()
	require.Greater(t, cap(overLimit.met), maxRetainedMapSize)
	require.Greater(t, cap(overLimit.stack), maxRetainedMapSize)
	require.Greater(t, cap(overLimit.path), maxRetainedMapSize)
	require.Greater(t, cap(overLimit.members), maxRetainedMapSize)

	overLimit.Reset()
	overAfterPointer := reflect.ValueOf(overLimit.numbers).Pointer()
	assert.NotEqual(t, overBeforePointer, overAfterPointer, "map with len == maxRetainedMapSize+1 is replaced")
	assert.Nil(t, overLimit.met, "oversized met slice is released")
	assert.Nil(t, overLimit.stack, "oversized stack slice is released")
	assert.Nil(t, overLimit.path, "oversized path slice is released")
	assert.Nil(t, overLimit.members, "oversized members slice is released")
}
