// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package stronglyconnected

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spyCycleVisitor walks a single directed cycle 0 -> 1 -> ... -> n-1 -> 0 so
// all four internal slices (met, stack, path, members) grow to n entries.
type spyCycleVisitor struct {
	length     int
	components int
}

// Edge returns the single outgoing edge on the cycle.
func (visitor *spyCycleVisitor) Edge(from, index int) (int, bool, bool) {
	if index > 0 {
		return 0, false, false
	}
	return (from + 1) % visitor.length, true, true
}

// LeaveVertex does nothing.
func (*spyCycleVisitor) LeaveVertex(int) {}

// CloseComponent counts closed components.
func (visitor *spyCycleVisitor) CloseComponent([]int) { visitor.components++ }

// TestSearch_ResetRetainsOrReleasesAtMaxRetainedSizeBoundary pins both sides
// of maxRetainedSize (4096 vs 4097) for mapNumbers and internal slices, and
// pins that Reset zeroes retained backing-array slots before truncating. It
// does not run in parallel because AllocsPerRun measures process allocations.
func TestSearch_ResetRetainsOrReleasesAtMaxRetainedSizeBoundary(t *testing.T) {
	// Exact map boundary: len == maxRetainedSize retains the same map.
	atLimitVisitor := &spyCycleVisitor{length: maxRetainedSize}
	atLimit := NewSearch[int](atLimitVisitor)
	atLimit.From(0)
	require.Equal(t, 1, atLimitVisitor.components)
	atLimitNumbers, ok := atLimit.numbers.(mapNumbers[int])
	require.True(t, ok, "numbers holds mapNumbers")
	require.Len(t, atLimitNumbers, maxRetainedSize)
	beforePointer := reflect.ValueOf(atLimit.numbers).Pointer()
	atLimit.Reset()
	afterPointer := reflect.ValueOf(atLimit.numbers).Pointer()
	assert.Equal(t, beforePointer, afterPointer, "map with len == maxRetainedSize is retained")
	atLimitAfter, ok := atLimit.numbers.(mapNumbers[int])
	require.True(t, ok, "numbers still holds mapNumbers after Reset")
	assert.Empty(t, atLimitAfter, "retained map is cleared")

	// Exact slice cap boundary: cap == maxRetainedSize retains backing arrays,
	// zeroes backing-array slots, and allocates nothing on reuse.
	retained := NewSearch[int](&spyCycleVisitor{length: 32})
	retained.met = make([]metVertex[int], 0, maxRetainedSize)
	retained.stack = make([]int, 0, maxRetainedSize)
	retained.path = make([]pathStep, 0, maxRetainedSize)
	retained.members = make([]int, 0, maxRetainedSize)
	retained.From(0)
	require.NotZero(t, retained.met[1], "met populated before Reset")
	require.NotZero(t, retained.members[1], "members populated before Reset")
	retained.Reset()
	assert.Equal(t, maxRetainedSize, cap(retained.met), "met at exact cap is retained")
	assert.Equal(t, maxRetainedSize, cap(retained.stack), "stack at exact cap is retained")
	assert.Equal(t, maxRetainedSize, cap(retained.path), "path at exact cap is retained")
	assert.Equal(t, maxRetainedSize, cap(retained.members), "members at exact cap is retained")
	for _, slot := range retained.met[:cap(retained.met)] {
		assert.Zero(t, slot, "retained met backing-array slot is zeroed by clear")
	}
	for _, slot := range retained.members[:cap(retained.members)] {
		assert.Zero(t, slot, "retained members backing-array slot is zeroed by clear")
	}
	allocs := testing.AllocsPerRun(5, func() {
		retained.From(0)
		retained.Reset()
	})
	assert.Zero(t, allocs, "reusing retained map and slices allocates nothing")

	// One past boundary: len == maxRetainedSize + 1 replaces the map with a
	// distinct backing map and releases all oversized slice backing arrays.
	overLimitVisitor := &spyCycleVisitor{length: maxRetainedSize + 1}
	overLimit := NewSearch[int](overLimitVisitor)
	overLimit.From(0)
	require.Equal(t, 1, overLimitVisitor.components)
	overLimitNumbers, ok := overLimit.numbers.(mapNumbers[int])
	require.True(t, ok, "numbers holds mapNumbers over limit")
	require.Len(t, overLimitNumbers, maxRetainedSize+1)
	overBeforePointer := reflect.ValueOf(overLimit.numbers).Pointer()
	require.Greater(t, cap(overLimit.met), maxRetainedSize)
	require.Greater(t, cap(overLimit.stack), maxRetainedSize)
	require.Greater(t, cap(overLimit.path), maxRetainedSize)
	require.Greater(t, cap(overLimit.members), maxRetainedSize)

	overLimit.Reset()
	overAfterPointer := reflect.ValueOf(overLimit.numbers).Pointer()
	assert.NotEqual(t, overBeforePointer, overAfterPointer, "map with len == maxRetainedSize+1 is replaced")
	assert.Nil(t, overLimit.met, "oversized met slice is released")
	assert.Nil(t, overLimit.stack, "oversized stack slice is released")
	assert.Nil(t, overLimit.path, "oversized path slice is released")
	assert.Nil(t, overLimit.members, "oversized members slice is released")
}
