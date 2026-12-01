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

// linkAt is the ID of the alias i links above a chain's far end.
func linkAt(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/I%d", i)) }

// aliasChain returns a registry holding the integer primitive and the aliases
// I0 to I(n-1), each over the one below it and I0 over integer, and the model
// type/m, the opaque scalar type/opaque, the cycle type/A ⇄ type/B entered from
// type/X, the self-naming type/self, type/dangling naming no type, and the
// scalars type/P and type/Q over type/m.
func aliasChain(n int) ir.TypeRegistry {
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
	for i := range n {
		types[linkAt(i)] = irtest.ScalarOf(linkAt(i), below)
		below = linkAt(i)
	}
	return types
}

// lookupOf is the lookup an index is built over, reading types.
func lookupOf(types ir.TypeRegistry) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		typeDef, ok := types[id]
		return typeDef, ok
	}
}

// countingLookupOf is lookupOf, counting each read in reads.
func countingLookupOf(types ir.TypeRegistry, reads *int) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		*reads++
		typeDef, ok := types[id]
		return typeDef, ok
	}
}

// chainEnd is one ChainEnd answer.
type chainEnd struct {
	end              ir.TypeID
	nullable, cyclic bool
}

// TestAliasChainIndex_ChainEndIsWhatAChainStandsFor pins ChainEnd: a type that
// is no alias stands for itself; a chain for the type it ends on, however long;
// one stopping on an alias for that link's Base target, the first type met
// twice on a cycle and the ID a Base names where the registry holds nothing.
func TestAliasChainIndex_ChainEndIsWhatAChainStandsFor(t *testing.T) {
	t.Parallel()
	types := aliasChain(200)
	nilScalar := (*ir.Scalar)(nil)
	types["type/nil"] = nilScalar
	types["type/overNil"] = irtest.ScalarOf("type/overNil", "type/nil")
	types["type/overOpaque"] = irtest.ScalarOf("type/overOpaque", "type/opaque")
	index := ir.NewAliasChainIndex(lookupOf(types))

	for id, want := range map[ir.TypeID]chainEnd{
		"type/m":          {end: "type/m"},
		"type/opaque":     {end: "type/opaque"},
		integerID:         {end: integerID},
		linkAt(0):         {end: integerID},
		linkAt(5):         {end: integerID},
		linkAt(199):       {end: integerID},
		"type/P":          {end: "type/m"},
		"type/overOpaque": {end: "type/opaque"},
		"type/overNil":    {end: "type/nil"},
		"type/dangling":   {end: "type/ghost"},
		"type/A":          {end: "type/A", cyclic: true},
		"type/B":          {end: "type/B", cyclic: true},
		"type/X":          {end: "type/A", cyclic: true},
		"type/self":       {end: "type/self", cyclic: true},
	} {
		end, nullable, cyclic := index.ChainEnd(id)
		assert.Equal(t, want, chainEnd{end, nullable, cyclic}, "%s", id)
	}
}

// TestAliasChainIndex_ChainEndIsNullableWhereABaseOnTheWayAdmitsNull pins the
// nullable bit: a chain is nullable from any alias above a Base admitting null,
// and not below it, whichever of the chain's aliases is asked first.
func TestAliasChainIndex_ChainEndIsNullableWhereABaseOnTheWayAdmitsNull(t *testing.T) {
	t.Parallel()
	for name, order := range map[string][]int{"from the top": {9, 2, 3, 1}, "from the bottom": {1, 3, 2, 9}} {
		types := aliasChain(10)
		scalar, ok := types[linkAt(3)].(*ir.Scalar)
		require.True(t, ok)
		scalar.Base.Nullable = true
		index := ir.NewAliasChainIndex(lookupOf(types))

		for _, i := range order {
			end, nullable, cyclic := index.ChainEnd(linkAt(i))
			assert.Equal(t, chainEnd{end: integerID, nullable: i >= 3}, chainEnd{end, nullable, cyclic}, "%s: I%d", name, i)
		}
	}
}

// TestAliasChainIndex_ChainReachesItsLinksAlone pins ChainReaches: a link is a
// Base target on the chain, the primitive end among them, the alias asked no
// link of its own chain, and a cyclic chain reaches nothing.
func TestAliasChainIndex_ChainReachesItsLinksAlone(t *testing.T) {
	t.Parallel()
	index := ir.NewAliasChainIndex(lookupOf(aliasChain(200)))
	for _, tc := range []struct {
		from, to ir.TypeID
		want     bool
	}{
		{linkAt(5), linkAt(4), true},
		{linkAt(5), linkAt(3), true},
		{linkAt(5), linkAt(0), true},
		{linkAt(5), integerID, true},
		{linkAt(199), linkAt(0), true},
		{linkAt(199), linkAt(198), true},
		{linkAt(5), linkAt(5), false},
		{linkAt(3), linkAt(5), false},
		{linkAt(5), "type/m", false},
		{"type/P", "type/m", true},
		{"type/m", "type/m", false},
		{"type/m", linkAt(0), false},
		{"type/dangling", "type/ghost", true},
		{"type/A", "type/B", false},
		{"type/X", "type/A", false},
		{"type/self", "type/self", false},
		{"type/never", linkAt(0), false},
	} {
		assert.Equal(t, tc.want, index.ChainReaches(tc.from, tc.to), "%s to %s", tc.from, tc.to)
	}
}

// TestAliasChainIndex_NearestSharedLinkCountsNoPrimitiveEnd pins the link two
// chains share first: I2 for I5 and I3 over I0 and integer, a branch's own
// head where it joins, a model two scalars name, and none for two scalars
// directly over integer, a type that is no alias, or a cyclic chain.
func TestAliasChainIndex_NearestSharedLinkCountsNoPrimitiveEnd(t *testing.T) {
	t.Parallel()
	types := aliasChain(200)
	types["type/branch"] = irtest.ScalarOf("type/branch", linkAt(3))
	types["type/overInteger"] = irtest.ScalarOf("type/overInteger", integerID)
	index := ir.NewAliasChainIndex(lookupOf(types))
	for _, tc := range []struct {
		a, b ir.TypeID
		want ir.TypeID // "" where they share none
	}{
		{linkAt(5), linkAt(3), linkAt(2)},
		{linkAt(3), linkAt(5), linkAt(2)},
		{linkAt(5), linkAt(5), linkAt(4)},
		{linkAt(199), linkAt(1), linkAt(0)},
		{"type/branch", linkAt(5), linkAt(3)},
		{linkAt(5), "type/branch", linkAt(3)},
		{"type/P", "type/Q", "type/m"},
		{linkAt(0), "type/overInteger", ""},
		{linkAt(1), linkAt(0), ""},
		{"type/m", linkAt(5), ""},
		{linkAt(5), "type/m", ""},
		{"type/A", "type/B", ""},
		{"type/X", "type/A", ""},
		{"type/never", linkAt(5), ""},
	} {
		got, shared := index.NearestSharedLink(tc.a, tc.b)
		assert.Equal(t, tc.want != "", shared, "%s and %s", tc.a, tc.b)
		assert.Equal(t, tc.want, got, "%s and %s", tc.a, tc.b)
	}
}

// TestAliasChainAnswers_StepsFromTheNextLinksAnswer pins the per-alias answer:
// the end's answer for the type a chain ends on, and each alias's from its own
// scalar and its Base target's answer, read past 64 links; none for a cyclic
// chain or one naming a type the registry does not hold.
func TestAliasChainAnswers_StepsFromTheNextLinksAnswer(t *testing.T) {
	t.Parallel()
	types := aliasChain(300)
	types["type/branch"] = irtest.ScalarOf("type/branch", linkAt(3))
	index := ir.NewAliasChainIndex(lookupOf(types))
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
		linkAt(0):     {integerID, linkAt(0)},
		linkAt(2):     {integerID, linkAt(0), linkAt(1), linkAt(2)},
		"type/branch": {integerID, linkAt(0), linkAt(1), linkAt(2), linkAt(3), "type/branch"},
		"type/P":      {"type/m", "type/P"},
	} {
		got, ok := answers.AnswerFor(id)
		assert.True(t, ok, "%s", id)
		assert.Equal(t, want, got, "%s", id)
	}
	deep, ok := answers.AnswerFor(linkAt(299))
	require.True(t, ok)
	assert.Len(t, deep, 301, "every alias of a 300-link chain and its end")
	assert.Equal(t, linkAt(299), deep[300])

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
		index := ir.NewAliasChainIndex(lookupOf(aliasChain(n)))
		steps, ends := map[ir.TypeID]int{}, 0
		answers := ir.NewAliasChainAnswers(index,
			func(ir.TypeID, ir.TypeDef) int { ends++; return 0 },
			func(scalar *ir.Scalar, next int) int { steps[scalar.ID]++; return next + 1 })

		for range 2 {
			for _, i := range order(n) {
				got, ok := answers.AnswerFor(linkAt(i))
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
func ascending(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// descending is n-1 to 0.
func descending(n int) []int {
	out := ascending(n)
	slices.Reverse(out)
	return out
}

// TestAliasChainSegmentJoins_JoinsTheAliasesBetweenTwo pins JoinBetween: the
// aliases from the first itself through the one whose Base names the second,
// nearest first, past 64 links; none where the second is no link of the
// first's chain, the alias itself among them, or the chain is cyclic.
func TestAliasChainSegmentJoins_JoinsTheAliasesBetweenTwo(t *testing.T) {
	t.Parallel()
	types := aliasChain(200)
	index := ir.NewAliasChainIndex(lookupOf(types))
	joins := ir.NewAliasChainSegmentJoins(index,
		func(scalar *ir.Scalar) []ir.TypeID { return []ir.TypeID{scalar.ID} },
		func(near, far []ir.TypeID) []ir.TypeID { return slices.Concat(near, far) })

	for _, tc := range []struct {
		from, to ir.TypeID
		want     []ir.TypeID
	}{
		{linkAt(5), linkAt(4), []ir.TypeID{linkAt(5)}},
		{linkAt(5), linkAt(3), []ir.TypeID{linkAt(5), linkAt(4)}},
		{linkAt(5), integerID, []ir.TypeID{linkAt(5), linkAt(4), linkAt(3), linkAt(2), linkAt(1), linkAt(0)}},
		{"type/P", "type/m", []ir.TypeID{"type/P"}},
	} {
		got, ok := joins.JoinBetween(tc.from, tc.to)
		assert.True(t, ok, "%s to %s", tc.from, tc.to)
		assert.Equal(t, tc.want, got, "%s to %s", tc.from, tc.to)
	}

	deep, ok := joins.JoinBetween(linkAt(199), linkAt(0))
	require.True(t, ok)
	want := make([]ir.TypeID, 0, 199)
	for i := 199; i >= 1; i-- {
		want = append(want, linkAt(i))
	}
	assert.Equal(t, want, deep, "199 aliases, nearest first, whatever jump links group them")

	for _, tc := range [][2]ir.TypeID{
		{linkAt(5), linkAt(5)}, {linkAt(3), linkAt(5)}, {linkAt(5), "type/m"},
		{"type/m", linkAt(0)}, {"type/A", "type/B"}, {"type/X", "type/A"}, {"type/self", "type/self"},
	} {
		_, ok := joins.JoinBetween(tc[0], tc[1])
		assert.False(t, ok, "%s to %s", tc[0], tc[1])
	}
}

// TestAliasChainSegmentJoins_IntersectsAChainOfDistinctPatternsToOneConflict
// pins the bounds join view reads over ConstraintIntersection: a chain each
// alias of which writes its own pattern joins to one conflicting keyword
// holding the nearest's pattern, beside the bound its far alias writes.
func TestAliasChainSegmentJoins_IntersectsAChainOfDistinctPatternsToOneConflict(t *testing.T) {
	t.Parallel()
	types := aliasChain(120)
	for i := range 120 {
		scalar, ok := types[linkAt(i)].(*ir.Scalar)
		require.True(t, ok)
		scalar.Constraints = &ir.Constraints{Pattern: fmt.Sprintf("^p%d", i)}
	}
	farAlias, ok := types[linkAt(0)].(*ir.Scalar)
	require.True(t, ok)
	farAlias.Constraints.MaxLength = new(int64(2))
	joins := ir.NewAliasChainSegmentJoins(ir.NewAliasChainIndex(lookupOf(types)),
		func(scalar *ir.Scalar) ir.ConstraintIntersection {
			return ir.ConstraintIntersectionOf(scalar.Constraints)
		},
		ir.ConstraintIntersection.Intersect)

	joined, ok := joins.JoinBetween(linkAt(119), integerID)

	require.True(t, ok)
	assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, joined.ConflictingKeywords())
	constraints := joined.ConstraintsKeepingReceiverOnConflict()
	require.NotNil(t, constraints)
	assert.Equal(t, "^p119", constraints.Pattern, "the nearest alias's")
	assert.Equal(t, new(int64(2)), constraints.MaxLength, "the far alias's bound joins beside")
}
