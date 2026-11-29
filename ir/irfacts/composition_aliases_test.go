// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestCompositionStronglyConnectedComponents_ReadsAChainManyEdgesNameOnce pins
// the aliases outside the IDs given: a chain two models name leads both to the
// model at its end, however it is first entered, and a cycle of aliases leads
// nowhere, so the model composing it stands alone.
func TestCompositionStronglyConnectedComponents_ReadsAChainManyEdgesNameOnce(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ModelOf("type/A", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/top"} }),
		irtest.ModelOf("type/B", func(model *ir.Model) { model.Mixins = irtest.RefsTo("type/middle") }),
		irtest.ScalarOf("type/top", "type/middle"),
		irtest.ScalarOf("type/middle", "type/C"),
		irtest.ModelOf("type/C", func(model *ir.Model) { model.Mixins = irtest.RefsTo("type/A", "type/B") }),
		irtest.ModelOf("type/D", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "type/loop1"} }),
		irtest.ScalarOf("type/loop1", "type/loop2"),
		irtest.ScalarOf("type/loop2", "type/loop1"),
	)
	for _, ids := range [][]ir.TypeID{
		{"type/A", "type/B", "type/C", "type/D"},
		{"type/D", "type/C", "type/B", "type/A"},
	} {
		components := irfacts.CompositionStronglyConnectedComponents(doc.Types, ids)

		assert.Equal(t, [][]ir.TypeID{{"type/A", "type/B", "type/C"}, {"type/D"}}, sortedComponents(components), "ids %v", ids)
	}
}
