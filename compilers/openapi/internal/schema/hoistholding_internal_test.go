// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestHoistHolding_AModelRegisteredNowhereLeavesTheMembers holds a Model a dry
// run built to the members record (members.forget): one holding nothing, and
// one a revisit built where a node stands already, are noted no longer, while
// the node registered keeps its own record.
func TestHoistHolding_AModelRegisteredNowhereLeavesTheMembers(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    T: {type: object}\n"))
	pointer := jsontext.Pointer("/components/schemas/S/items")
	id := lowerer.Ctx.IDs().ForPointer(pointer)
	use := ir.TypeRef{Target: "type/openapi/components/schemas/T"}
	record := membersOf(lowerer.Ctx)
	scratch := func(description string) *ir.Model {
		model := &ir.Model{ID: id, Docs: ir.Docs{Description: description}}
		record.note(modelFields{loweringContext: lowerer.Ctx, types: lowerer.Types, model: model, pointer: pointer})
		return model
	}

	built, ref, _ := hoistHolding(lowerer.Ctx, lowerer.Types, pointer, use, scratch(""), nil)
	assert.Nil(t, built.node)
	assert.Equal(t, use, ref)
	assert.NotContains(t, record.byID, id, "a model holding nothing is noted no longer")

	held := scratch("d")
	built, _, _ = hoistHolding(lowerer.Ctx, lowerer.Types, pointer, use, held, nil)
	require.Equal(t, ir.TypeDef(held), built.node)
	findings := []ir.Diagnostic{{Code: "x"}}
	built, ref, findings = hoistHolding(lowerer.Ctx, lowerer.Types, pointer, use, scratch("d"), findings)
	assert.Nil(t, built.node)
	assert.Equal(t, id, ref.Target)
	assert.Empty(t, findings, "a revisit reports nothing")
	assert.Same(t, held, record.byID[id].model, "the node registered keeps its record")
}
