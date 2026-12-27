// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/ir"
)

// TestJudgeLookup_FindsOnlyTheJudgesNodes holds the lookup a member judge reads
// its nodes through to the nodes it was given: each by its own ID, and none for
// an ID no node of the judge has.
func TestJudgeLookup_FindsOnlyTheJudgesNodes(t *testing.T) {
	t.Parallel()
	anyID := ir.PrimitiveTypeID(ir.PrimitiveAny)
	primitive := &ir.Primitive{ID: anyID, PrimitiveKind: ir.PrimitiveAny}
	branch := &ir.Scalar{ID: compilerkit.TypeID("union-judge", "branch/0"), Base: &ir.TypeRef{Target: anyID}}
	lookup := judgeLookup([]ir.TypeDef{primitive, branch})

	found, held := lookup(anyID)
	assert.True(t, held, "a primitive the branches name")
	assert.Same(t, primitive, found)

	found, held = lookup(branch.ID)
	assert.True(t, held, "a branch's node")
	assert.Same(t, branch, found)

	found, held = lookup(compilerkit.TypeID("union-judge", "branch/1"))
	assert.False(t, held, "an ID no node of the judge has")
	assert.Nil(t, found)
}
