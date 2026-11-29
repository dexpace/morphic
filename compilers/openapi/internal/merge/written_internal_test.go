// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestWrittenBefore_ReadsTheDocumentThenThePointer pins the order of two
// places: a document listed first before any place of another, then the
// pointer written first, an array index by its number.
func TestWrittenBefore_ReadsTheDocumentThenThePointer(t *testing.T) {
	t.Parallel()
	assert.True(t, writtenBefore(ir.Provenance{Source: 0, Pointer: "/Z"}, ir.Provenance{Source: 1, Pointer: "/A"}), "the document listed first")
	assert.True(t, writtenBefore(ir.Provenance{Pointer: "/M/allOf/9"}, ir.Provenance{Pointer: "/M/allOf/10"}))
	assert.False(t, writtenBefore(ir.Provenance{Pointer: "/M/allOf/10"}, ir.Provenance{Pointer: "/M/allOf/9"}))
}
