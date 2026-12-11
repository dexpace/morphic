// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// settleDefaulted settles the model at id, whose field f is declared twice
// as target, the second declaration giving value as its default, through
// merger, and returns the default the field takes.
func settleDefaulted(t *testing.T, merger Merger, reg ir.TypeRegistry, id ir.TypeID, target ir.TypeID, value ir.Value) *ir.Value {
	t.Helper()
	model := &ir.Model{ID: id}
	reg[id] = model
	idx := NewModelPropertyDeclarations(model)
	at := "/components/schemas/" + string(id)
	idx.MergeProperty(declared("f", target, at+"/allOf/0/properties/f"), written(`{"$ref":"x"}`), "")
	defaulted := declared("f", target, at+"/allOf/1/properties/f")
	defaulted.Default = &value
	idx.MergeProperty(defaulted, written(`{"$ref":"x","default":{}}`), "")
	idx.Settle(merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{})
	require.Len(t, model.Properties, 1, "%s folds one f", id)
	return model.Properties[0].Default
}

// TestFold_AReadingDoesNotOutliveTheSettlementAfterIt pins each fold's value
// admission reader to that fold: a fold before a model's settlement adopts a
// default the model then admits, and a fold after it, through the same
// Merger, refuses that default once the settlement has placed a member
// required by one declaration of it, which a reading held from the first
// fold would not see.
func TestFold_AReadingDoesNotOutliveTheSettlementAfterIt(t *testing.T) {
	t.Parallel()
	reg := judgeRegistry()
	settling := &ir.Model{ID: "type/settling"}
	reg[settling.ID] = settling
	members := NewModelPropertyDeclarations(settling)
	text := ir.TypeID("type/primitive/string")
	members.MergeProperty(declared("a", text, "/components/schemas/settling/properties/a"), written(`{"type":"string"}`), "")
	members.MergeProperty(declared("b", text, "/components/schemas/settling/allOf/0/properties/b"), written(`{"type":"string"}`), "")
	required := declared("b", text, "/components/schemas/settling/allOf/1/properties/b")
	required.Required = true
	members.MergeProperty(required, written(`{"type":"string"}`), "")
	stubbed, _ := stubMerger(reg)
	value := ir.Value{Kind: ir.ValueObject, Object: []ir.Field{{Name: "a", Value: stringValue("x")}}}

	require.NotNil(t, settleDefaulted(t, stubbed.Merger, reg, "type/before", settling.ID, value),
		"before the settlement, b is not required")
	members.Settle(stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{})
	require.True(t, ir.FlattenedProperties(reg, settling.ID).Properties[1].Required, "the settlement requires b")
	assert.Nil(t, settleDefaulted(t, stubbed.Merger, reg, "type/after", settling.ID, value),
		"after it, the model is read as it is")
}

// TestMerger_WithFoldReaderLeavesTheRunsReader pins withFoldReader and
// newRegistryReader: a fold reads through a reader of its own, leaving the
// Merger's as it was, and passing a nil reader panics rather than rebuilding
// alias or admission state silently per query.
func TestMerger_WithFoldReaderLeavesTheRunsReader(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(judgeRegistry())
	run := stubbed.ValueAdmissionReader
	fold := stubbed.withFoldReader()
	require.NotNil(t, fold.ValueAdmissionReader)
	assert.NotSame(t, run, fold.ValueAdmissionReader, "a fold reads through its own")
	assert.Same(t, run, stubbed.ValueAdmissionReader, "the Merger keeps the run's")
	assert.Panics(t, func() { (&Merger{}).withFoldReader() }, "a nil ValueAdmissionReader panics")
	assert.Panics(t, func() { newRegistryReader(nil, stubbed.AliasChainAnswerMemos, run) }, "nil resolve panics")
	assert.Panics(t, func() { newRegistryReader(stubbed.resolve, nil, run) }, "nil memos panics")
	assert.Panics(t, func() { newRegistryReader(stubbed.resolve, stubbed.AliasChainAnswerMemos, nil) }, "nil admission panics")
}
