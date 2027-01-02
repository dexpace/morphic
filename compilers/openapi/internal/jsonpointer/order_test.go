// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// TestComparePointers_OrdersAsADocumentIsWritten pins the order pointers are
// written in: token by token, two array indices by their number, an index
// before any other token, two other tokens by their text, unescaped, a `~`
// starting no escape naming itself, and a pointer before those beneath
// it. Two tokens opening with the same bytes are read whole, digits after a
// letter as text.
func TestComparePointers_OrdersAsADocumentIsWritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b jsontext.Pointer
		want int
	}{
		{a: "/M/allOf/9/properties/p", b: "/M/allOf/10/properties/p", want: -1},
		{a: "/M/allOf/10", b: "/M/allOf/9", want: 1},
		{a: "/M/allOf/0", b: "/M/allOf/1", want: -1},
		{a: "/M/properties/0", b: "/M/properties/a", want: -1},
		{a: "/M/properties/a", b: "/M/properties/0", want: 1},
		{a: "/M/properties/01", b: "/M/properties/1", want: 1},
		{a: "/A/properties/p", b: "/B/properties/p", want: -1},
		{a: "/M", b: "/M/allOf/0", want: -1},
		{a: "/M/allOf/0", b: "/M", want: 1},
		{a: "", b: "/M", want: -1},
		{a: "/M/allOf/2", b: "/M/allOf/2", want: 0},
		{a: "/M/properties/a~1", b: "/M/properties/a~0", want: -1},
		{a: "/M/properties/a~0", b: "/M/properties/a0", want: 1},
		{a: "/M/properties/a~1", b: "/M/properties/a~1b", want: -1},
		{a: "/M/properties/a~1b", b: "/M/properties/a~1", want: 1},
		{a: "/M/properties/~2", b: "/M/properties/~0", want: 1},
		{a: "/M/properties/~2", b: "/M/properties/~1", want: 1},
		{a: "/M/properties/~2", b: "/M/properties/~3", want: -1},
		{a: "/x~0", b: "/x~1", want: 1},
		{a: "/x~1", b: "/x~0", want: -1},
		{a: "/a100", b: "/a12", want: -1},
	} {
		assert.Equal(t, tc.want, jsonpointer.ComparePointers(tc.a, tc.b), "%s against %s", tc.a, tc.b)
	}
}

// TestComparePointers_CostsNoAllocation pins that ordering two pointers builds
// nothing, escapes and indices included: a sort calls it for every pair it
// compares. It is not parallel, as testing.AllocsPerRun measures the process.
func TestComparePointers_CostsNoAllocation(t *testing.T) {
	pairs := [][2]jsontext.Pointer{
		{"/M/allOf/9/properties/p", "/M/allOf/10/properties/p"},
		{"/M/properties/a~1", "/M/properties/a~0"},
		{"/M/properties/a~1", "/M/properties/a~1b"},
		{"/M/properties/~2", "/M/properties/~0"},
		{"/x~0", "/x~1"},
		{"/M", "/M/allOf/0"},
		{"/A/properties/p", "/B/properties/p"},
	}
	allocations := testing.AllocsPerRun(100, func() {
		for _, pair := range pairs {
			jsonpointer.ComparePointers(pair[0], pair[1])
		}
	})
	assert.Zero(t, allocations)
}

// TestIsArrayIndex_MatchesRFC6901Grammar pins that IsArrayIndex accepts 0 and
// positive decimals without leading zeros, and rejects leading zeros, signs,
// empty tokens and non-digits.
func TestIsArrayIndex_MatchesRFC6901Grammar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		token string
		want  bool
	}{
		{"0", true},
		{"1", true},
		{"10", true},
		{"99999999999999999999", true},
		{"", false},
		{"00", false},
		{"01", false},
		{"-0", false},
		{"-1", false},
		{"+1", false},
		{"-", false},
		{"1a", false},
		{"a", false},
		{" 1", false},
	} {
		assert.Equal(t, tc.want, jsonpointer.IsArrayIndex(tc.token), "%q", tc.token)
	}
}
