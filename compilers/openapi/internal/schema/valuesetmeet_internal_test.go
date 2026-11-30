// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/ir"
)

// TestJudgeLookup_FindsOnlyTheJudgesNodes holds the lookup a body judge reads
// its nodes through to the nodes it was given: each by its own ID, and none for
// an ID no node of the judge has.
func TestJudgeLookup_FindsOnlyTheJudgesNodes(t *testing.T) {
	t.Parallel()
	anyID := ir.PrimitiveTypeID(ir.PrimitiveAny)
	primitive := &ir.Primitive{ID: anyID, PrimitiveKind: ir.PrimitiveAny}
	bound := &ir.Scalar{ID: compile.TypeID("judge", "0"), Base: &ir.TypeRef{Target: anyID}}
	lookup := judgeLookup([]ir.TypeDef{primitive, bound})

	found, held := lookup(anyID)
	assert.True(t, held, "the primitive the bounds narrow")
	assert.Same(t, primitive, found)

	found, held = lookup(bound.ID)
	assert.True(t, held, "a bound")
	assert.Same(t, bound, found)

	found, held = lookup(compile.TypeID("judge", "1"))
	assert.False(t, held, "an ID no node of the judge has")
	assert.Nil(t, found)
}
