// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// counted sets a model's member counts, nil leaving one unset.
func counted(minimum, maximum *int64) func(*ir.Model) {
	return func(model *ir.Model) {
		model.Constraints = &ir.Constraints{MinProperties: minimum, MaxProperties: maximum}
	}
}

// both applies each of mutates in turn.
func both(mutates ...func(*ir.Model)) func(*ir.Model) {
	return func(model *ir.Model) {
		for _, mutate := range mutates {
			mutate(model)
		}
	}
}

// TestFlattenedProperties_JoinsTheMemberCountsOfWhatAModelComposes holds
// Flattening.MemberCountBounds to the join of the member counts of the model
// and of every model it composes along Base and Mixins, read through alias
// scalars: the largest minimum and the smallest maximum. A model composing
// none states its own, an interface it implements binds through its own
// check, a cycle joins every model on it, and a root writing none anywhere
// holds nil.
func TestFlattenedProperties_JoinsTheMemberCountsOfWhatAModelComposes(t *testing.T) {
	t.Parallel()
	two, three, five, one := new(int64(2)), new(int64(3)), new(int64(5)), new(int64(1))
	doc := irtest.DocOf(
		owning("obj", counted(two, nil)),
		owning("cap", counted(nil, one)),
		owning("wide", counted(three, five)),
		owning("plain", nil),
		owning("b", both(based("obj"), counted(nil, five))),
		owning("empty", both(based("obj"), counted(nil, one))),
		owning("mixed", both(based("obj"), mixing("wide", "cap"))),
		owning("aliased", based("alias")),
		irtest.ScalarOf("alias", "obj"),
		owning("implementer", func(model *ir.Model) { model.Implements = irtest.RefsTo("wide") }),
		owning("deep", based("b")),
		owning("loopA", both(based("loopB"), counted(two, nil))),
		owning("loopB", both(based("loopA"), counted(nil, five))),
		owning("free", based("plain")),
	)
	for root, want := range map[ir.TypeID]*ir.Constraints{
		"obj":         {MinProperties: two},
		"b":           {MinProperties: two, MaxProperties: five},
		"empty":       {MinProperties: two, MaxProperties: one},
		"mixed":       {MinProperties: three, MaxProperties: one},
		"aliased":     {MinProperties: two},
		"implementer": nil,
		"deep":        {MinProperties: two, MaxProperties: five},
		"loopA":       {MinProperties: two, MaxProperties: five},
		"loopB":       {MinProperties: two, MaxProperties: five},
		"plain":       nil,
		"free":        nil,
		"alias":       {MinProperties: two},
	} {
		assert.Equal(t, want, ir.FlattenedProperties(doc.Types, root).MemberCountBounds, "root %q", root)
	}
	obj, isModel := doc.Types["obj"].(*ir.Model)
	require.True(t, isModel)
	assert.Equal(t, &ir.Constraints{MinProperties: two}, obj.Constraints, "the join writes nothing to the models it reads")
}
