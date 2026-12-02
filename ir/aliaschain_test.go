// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// integerID is the primitive an alias chain of these tests ends on.
var integerID = ir.PrimitiveTypeID(ir.PrimitiveInteger)

// aliasAbove is the ID of the alias i hops above a chain's far end.
func aliasAbove(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/I%d", i)) }

// aliasChain returns a registry holding the integer primitive and the aliases
// I0 to I(n-1), each over the one below it and I0 over integer, and the model
// type/m, the opaque scalar type/opaque, the cycle type/A ⇄ type/B entered from
// type/X, the self-naming type/self, type/dangling naming no type, and the
// scalars type/P and type/Q over type/m.
func aliasChain(count int) ir.TypeRegistry {
	types := irtest.DocOf(
		&ir.Primitive{ID: integerID, PrimitiveKind: ir.PrimitiveInteger},
		irtest.ModelOf("type/m", nil),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/A", "type/B"), irtest.ScalarOf("type/B", "type/A"), irtest.ScalarOf("type/X", "type/A"),
		irtest.ScalarOf("type/self", "type/self"),
		irtest.ScalarOf("type/dangling", "type/ghost"),
		irtest.ScalarOf("type/P", "type/m"), irtest.ScalarOf("type/Q", "type/m"),
	).Types
	below := integerID
	for i := range count {
		types[aliasAbove(i)] = irtest.ScalarOf(aliasAbove(i), below)
		below = aliasAbove(i)
	}
	return types
}

// countingLookupOf is types.Lookup, counting each read in reads.
func countingLookupOf(types ir.TypeRegistry, reads *int) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		*reads++
		typeDef, ok := types[id]
		return typeDef, ok
	}
}

// chainEnd is one End answer.
type chainEnd struct {
	end    ir.TypeID
	cyclic bool
}

// TestAliasChainIndex_EndIsWhatAChainNames pins End: a type that is no alias
// names itself; a chain for the type it ends on, however long; one stopping on
// an alias for that alias's Base target, the first type met twice on a cycle
// and the ID a Base names where the registry holds nothing.
func TestAliasChainIndex_EndIsWhatAChainNames(t *testing.T) {
	t.Parallel()
	types := aliasChain(200)
	nilScalar := (*ir.Scalar)(nil)
	types["type/nil"] = nilScalar
	types["type/overNil"] = irtest.ScalarOf("type/overNil", "type/nil")
	types["type/overOpaque"] = irtest.ScalarOf("type/overOpaque", "type/opaque")
	index := ir.NewAliasChainIndex(types.Lookup)

	for id, want := range map[ir.TypeID]chainEnd{
		"type/m":          {end: "type/m"},
		"type/opaque":     {end: "type/opaque"},
		integerID:         {end: integerID},
		aliasAbove(0):     {end: integerID},
		aliasAbove(5):     {end: integerID},
		aliasAbove(199):   {end: integerID},
		"type/P":          {end: "type/m"},
		"type/overOpaque": {end: "type/opaque"},
		"type/overNil":    {end: "type/nil"},
		"type/dangling":   {end: "type/ghost"},
		"type/A":          {end: "type/A", cyclic: true},
		"type/B":          {end: "type/B", cyclic: true},
		"type/X":          {end: "type/A", cyclic: true},
		"type/self":       {end: "type/self", cyclic: true},
	} {
		end, cyclic := index.End(id)
		assert.Equal(t, want, chainEnd{end, cyclic}, "%s", id)
	}
}

// TestAliasChainIndex_DepthAndAncestorReadTheChainsNodes pins Depth and
// Ancestor: an alias's depth counts the aliases down to its end, the node at a
// distance is that many Bases up, the alias itself at 0 and its end at its
// depth, past 64 hops; a type that is no alias is at depth 0, its own ancestor
// alone; a cyclic chain has neither.
func TestAliasChainIndex_DepthAndAncestorReadTheChainsNodes(t *testing.T) {
	t.Parallel()
	index := ir.NewAliasChainIndex(aliasChain(200).Lookup)
	for _, tc := range []struct {
		id       ir.TypeID
		depth    int
		acyclic  bool
		distance int
		ancestor ir.TypeID // "" where there is none at distance
	}{
		{aliasAbove(5), 6, true, 0, aliasAbove(5)},
		{aliasAbove(5), 6, true, 1, aliasAbove(4)},
		{aliasAbove(5), 6, true, 3, aliasAbove(2)},
		{aliasAbove(5), 6, true, 6, integerID},
		{aliasAbove(5), 6, true, 7, ""},
		{aliasAbove(5), 6, true, -1, ""},
		{aliasAbove(199), 200, true, 199, aliasAbove(0)},
		{aliasAbove(199), 200, true, 128, aliasAbove(71)},
		{"type/P", 1, true, 1, "type/m"},
		{"type/m", 0, true, 0, "type/m"},
		{"type/m", 0, true, 1, ""},
		{"type/dangling", 1, true, 1, "type/ghost"},
		{"type/A", 0, false, 0, ""},
		{"type/X", 0, false, 1, ""},
		{"type/self", 0, false, 0, ""},
		{"type/never", 0, true, 0, "type/never"},
	} {
		depth, acyclic := index.Depth(tc.id)
		assert.Equal(t, tc.depth, depth, "%s", tc.id)
		assert.Equal(t, tc.acyclic, acyclic, "%s", tc.id)
		ancestor, ok := index.Ancestor(tc.id, tc.distance)
		assert.Equal(t, tc.ancestor != "", ok, "%s at %d", tc.id, tc.distance)
		assert.Equal(t, tc.ancestor, ancestor, "%s at %d", tc.id, tc.distance)
	}
}

// TestAliasChainAnswers_StepsFromTheNextNodesAnswer pins the per-alias answer:
// the end's answer for the type a chain ends on, and each alias's from its own
// scalar and its Base target's answer, read past 64 hops; none for a cyclic
// chain or one naming a type the registry does not hold.
func TestAliasChainAnswers_StepsFromTheNextNodesAnswer(t *testing.T) {
	t.Parallel()
	types := aliasChain(300)
	types["type/branch"] = irtest.ScalarOf("type/branch", aliasAbove(3))
	index := ir.NewAliasChainIndex(types.Lookup)
	var ends []ir.TypeID
	answers := ir.NewAliasChainAnswers(index,
		func(id ir.TypeID, typeDef ir.TypeDef) []ir.TypeID {
			ends = append(ends, id)
			assert.Equal(t, id, typeDef.Common().ID, "the end's own node")
			return []ir.TypeID{id}
		},
		func(scalar *ir.Scalar, next []ir.TypeID) []ir.TypeID {
			return append(slices.Clone(next), scalar.ID)
		})

	for id, want := range map[ir.TypeID][]ir.TypeID{
		integerID:     {integerID},
		"type/m":      {"type/m"},
		aliasAbove(0): {integerID, aliasAbove(0)},
		aliasAbove(2): {integerID, aliasAbove(0), aliasAbove(1), aliasAbove(2)},
		"type/branch": {integerID, aliasAbove(0), aliasAbove(1), aliasAbove(2), aliasAbove(3), "type/branch"},
		"type/P":      {"type/m", "type/P"},
	} {
		got, ok := answers.AnswerFor(id)
		assert.True(t, ok, "%s", id)
		assert.Equal(t, want, got, "%s", id)
	}
	deep, ok := answers.AnswerFor(aliasAbove(299))
	require.True(t, ok)
	assert.Len(t, deep, 301, "every alias of a 300-alias chain and its end")
	assert.Equal(t, aliasAbove(299), deep[300])

	for _, id := range []ir.TypeID{"type/A", "type/B", "type/X", "type/self", "type/dangling", "type/ghost"} {
		_, ok := answers.AnswerFor(id)
		assert.False(t, ok, "%s", id)
	}
}

// TestAliasChainAnswers_ReadsEachAliasOncePerQuestion pins the memo: asking
// every alias of a chain, top first, bottom first, and again, steps each
// alias once and reads its end once.
func TestAliasChainAnswers_ReadsEachAliasOncePerQuestion(t *testing.T) {
	t.Parallel()
	for name, order := range map[string]func(n int) []int{
		"from the top":    descending,
		"from the bottom": ascending,
	} {
		const n = 150
		index := ir.NewAliasChainIndex(aliasChain(n).Lookup)
		steps, ends := map[ir.TypeID]int{}, 0
		answers := ir.NewAliasChainAnswers(index,
			func(ir.TypeID, ir.TypeDef) int { ends++; return 0 },
			func(scalar *ir.Scalar, next int) int { steps[scalar.ID]++; return next + 1 })

		for range 2 {
			for _, i := range order(n) {
				got, ok := answers.AnswerFor(aliasAbove(i))
				require.True(t, ok)
				assert.Equal(t, i+1, got, "%s: I%d", name, i)
			}
		}

		assert.Equal(t, 1, ends, "%s: the end is read once", name)
		assert.Len(t, steps, n, name)
		for id, count := range steps {
			assert.Equal(t, 1, count, "%s: %s steps once", name, id)
		}
	}
}

// ascending is 0 to n-1.
func ascending(count int) []int {
	out := make([]int, count)
	for i := range out {
		out[i] = i
	}
	return out
}

// descending is n-1 to 0.
func descending(count int) []int {
	out := ascending(count)
	slices.Reverse(out)
	return out
}
