// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSortByKeys_SortsReferenceObjectsByPositionAndThenKind pins the order of
// reference objects sorted by their keys (positionKeys.appendObject): by
// position, as written, an object before one beneath its position whatever
// its kind, and of one position by kind.
func TestSortByKeys_SortsReferenceObjectsByPositionAndThenKind(t *testing.T) {
	t.Parallel()
	at := func(pointer string, kind RefKind) Reference {
		return Reference{Site: DocumentPointer{Doc: Source, Pointer: jsontext.Pointer(pointer)}, Kind: kind}
	}
	for name, want := range map[string][]Reference{
		"an object before one beneath its position": {at("/P", RefResponse), at("/P/0", RefPathItem), at("/P/x", RefPathItem)},
		"of one position, by kind":                  {at("/P", RefParameter), at("/P", RefResponse)},
	} {
		keys := newPositionKeys(1, func(DocID) string { return "" }, newPointerKeys())
		got := make([]Reference, len(want))
		for i := range want {
			got[i] = want[len(want)-1-i]
		}

		sortByKeys(got, keys.appendReference)

		assert.Equal(t, want, got, name)
	}
}
