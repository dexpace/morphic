// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestKeptReferences_AStructureKeepingAGhostRefSaysNothingMore holds a
// structure keeping verbatim a $ref naming no schema, under openapi:$ref or
// openapi:$ref/<i>, to the reading of a structure without it: it adds nothing
// beyond its base, the references alone are what a field narrowing it carries,
// and a key keeping anything else still says more.
func TestKeptReferences_AStructureKeepingAGhostRefSaysNothingMore(t *testing.T) {
	t.Parallel()
	ref := ir.UnmodeledEntry{Value: ir.RawValue(`"#/components/schemas/Missing"`), Reason: ir.ReasonDegradedLowering}
	ghost := &ir.Model{ID: "type/ghost", Unmodeled: ir.Unmodeled{"openapi:$ref": ref, "openapi:$ref/1": ref}}
	more := &ir.Model{ID: "type/more", Unmodeled: ir.Unmodeled{"openapi:$ref": ref, "openapi:x-k": ref}}

	assert.True(t, structureAddsNothingBeyondBase(ghost, false), "a kept $ref says nothing")
	assert.False(t, structureAddsNothingBeyondBase(more, false), "an extension beside it says more")
	assert.Equal(t, ir.Unmodeled{"openapi:x-k": ref}, withoutKeptReferences(more.Unmodeled))
	assert.Equal(t, ir.Unmodeled{"openapi:x-k": ref}, withoutKeptReferences(ir.Unmodeled{"openapi:x-k": ref}), "nothing to leave out")

	reg := testRegistryReader(stubResolve(map[ir.TypeID]ir.TypeDef{ghost.ID: ghost, "type/scalar": &ir.Scalar{}}), nil)
	given := ir.Unmodeled{"openapi:x-own": ref}
	assert.Equal(t, ir.Unmodeled{"openapi:$ref": ref, "openapi:$ref/1": ref, "openapi:x-own": ref},
		withNarrowedStructureReferences(reg, ghost.ID, given), "the field carries the structure's references")
	assert.Equal(t, given, withNarrowedStructureReferences(reg, "type/unknown", given), "an unresolved target carries nothing")
	assert.Equal(t, given, withNarrowedStructureReferences(reg, "type/scalar", given), "no structure carries nothing")
}
