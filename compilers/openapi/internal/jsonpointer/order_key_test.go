// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer_test

import (
	"cmp"
	"encoding/json/jsontext"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// TestAppendPointerSortKey_OrdersAsComparePointers holds each pointer's sort
// key to ComparePointers: two keys compare as bytes as their pointers compare,
// on edge pairs and on pairs drawn from tokens that sort against each other,
// against the separator and against the escapes, indices of many digits among
// them.
func TestAppendPointerSortKey_OrdersAsComparePointers(t *testing.T) {
	t.Parallel()
	tokens := []string{"", "0", "1", "2", "9", "10", "01", "00", "99999999999999999999", "100000000000000000000",
		"a", "a0", "a~0", "a~1", "a~1b", "a~", "~", "~2", "~0", "~1", "x~0", "x~1", "a-b", "a.b", "b", "é", "\x00"}
	pointer := func(rng *rand.Rand) jsontext.Pointer {
		var builder strings.Builder
		for range rng.IntN(5) {
			builder.WriteString("/" + tokens[rng.IntN(len(tokens))])
		}
		return jsontext.Pointer(builder.String())
	}
	edges := [][2]jsontext.Pointer{
		{"", "/"}, {"/", "//"}, {"/9", "/10"}, {"/0", "/a"}, {"/01", "/1"}, {"/00", "/0"}, {"/a~1", "/a~0"},
		{"/a~1", "/a~1b"}, {"/~2", "/~0"}, {"/~2", "/~1"}, {"/x~0", "/x~1"}, {"/M", "/M/allOf/0"}, {"/a/b", "/a-b"},
		{"/a", "/a/0"}, {"/99999999999999999999", "/100000000000000000000"}, {"/M/allOf/9/x", "/M/allOf/10"},
	}
	rng := rand.New(rand.NewPCG(2354, 1))
	pairs := make([][2]jsontext.Pointer, 0, len(edges)+20000)
	pairs = append(pairs, edges...)
	for range 20000 {
		pairs = append(pairs, [2]jsontext.Pointer{pointer(rng), pointer(rng)})
	}
	for _, pair := range slices.Concat(pairs, reversedPairs(pairs)) {
		want := jsonpointer.ComparePointers(pair[0], pair[1])
		got := strings.Compare(string(jsonpointer.AppendPointerSortKey(nil, pair[0])), string(jsonpointer.AppendPointerSortKey(nil, pair[1])))
		require.Equal(t, cmp.Compare(want, 0), cmp.Compare(got, 0), "%q against %q", pair[0], pair[1])
	}
}

// reversedPairs is each of pairs with its two pointers swapped.
func reversedPairs(pairs [][2]jsontext.Pointer) [][2]jsontext.Pointer {
	out := make([][2]jsontext.Pointer, len(pairs))
	for i, pair := range pairs {
		out[i] = [2]jsontext.Pointer{pair[1], pair[0]}
	}
	return out
}
