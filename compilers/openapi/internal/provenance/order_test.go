// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package provenance_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
)

// TestComparePointers_OrdersAsADocumentIsWritten pins the order pointers are
// written in: token by token, two array indices by their number, an index
// before any other token, two other tokens by their text, and a pointer before
// those beneath it.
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
	} {
		assert.Equal(t, tc.want, provenance.ComparePointers(tc.a, tc.b), "%s against %s", tc.a, tc.b)
	}
}
