// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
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
func countingLookupOf(types ir.TypeRegistry, reads *int) ir.TypeLookup {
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

// chainPathStep records the node IDs along an alias chain from end to alias.
type chainPathStep struct {
	t    *testing.T
	ends *[]ir.TypeID
}

// AtEnd records the end ID and returns it as the path seed.
func (step chainPathStep) AtEnd(id ir.TypeID, typeDef ir.TypeDef) []ir.TypeID {
	*step.ends = append(*step.ends, id)
	assert.Equal(step.t, id, typeDef.Common().ID, "the end's own node")
	return []ir.TypeID{id}
}

// FromNext appends scalar's ID onto the path from its Base target.
func (chainPathStep) FromNext(scalar *ir.Scalar, next []ir.TypeID) []ir.TypeID {
	return append(slices.Clone(next), scalar.ID)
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
		assert.Empty(t, cmp.Diff(want, chainEnd{end, cyclic}, cmp.AllowUnexported(chainEnd{})), "%s (-want +got)", id)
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

// TestAliasChainValues_StepsFromTheNextNodesValue pins the per-alias value:
// the end's value for the type a chain ends on, and each alias's from its own
// scalar and its Base target's value, read past 64 hops; none for a cyclic
// chain or one naming a type the registry does not hold.
func TestAliasChainValues_StepsFromTheNextNodesValue(t *testing.T) {
	t.Parallel()
	types := aliasChain(300)
	types["type/branch"] = irtest.ScalarOf("type/branch", aliasAbove(3))
	index := ir.NewAliasChainIndex(types.Lookup)
	var ends []ir.TypeID
	values := ir.NewAliasChainValues[[]ir.TypeID](index, chainPathStep{t: t, ends: &ends})

	for id, want := range map[ir.TypeID][]ir.TypeID{
		integerID:     {integerID},
		"type/m":      {"type/m"},
		aliasAbove(0): {integerID, aliasAbove(0)},
		aliasAbove(2): {integerID, aliasAbove(0), aliasAbove(1), aliasAbove(2)},
		"type/branch": {integerID, aliasAbove(0), aliasAbove(1), aliasAbove(2), aliasAbove(3), "type/branch"},
		"type/P":      {"type/m", "type/P"},
	} {
		got, ok := values.ValueFor(id)
		assert.True(t, ok, "%s", id)
		assert.Equal(t, want, got, "%s", id)
	}
	deep, ok := values.ValueFor(aliasAbove(299))
	require.True(t, ok)
	assert.Len(t, deep, 301, "every alias of a 300-alias chain and its end")
	assert.Equal(t, aliasAbove(299), deep[300])

	for _, id := range []ir.TypeID{"type/A", "type/B", "type/X", "type/self", "type/dangling", "type/ghost"} {
		_, ok := values.ValueFor(id)
		assert.False(t, ok, "%s", id)
	}
}

// TestAliasChainIndex_NilAndZeroValuesAreSafe pins that a nil index, zero
// AliasChainIndex, nil lookup, nil AliasChainValues, zero AliasChainValues,
// and nil step treat the registry as empty and never panic.
func TestAliasChainIndex_NilAndZeroValuesAreSafe(t *testing.T) {
	t.Parallel()
	for name, index := range map[string]*ir.AliasChainIndex{
		"nil index":  nil,
		"zero index": {},
		"nil lookup": ir.NewAliasChainIndex(nil),
	} {
		end, cyclic := index.End("type/a")
		assert.Equal(t, ir.TypeID("type/a"), end, name)
		assert.False(t, cyclic, name)
		depth, acyclic := index.Depth("type/a")
		assert.Equal(t, 0, depth, name)
		assert.True(t, acyclic, name)
		ancestor, ok := index.Ancestor("type/a", 0)
		assert.Equal(t, ir.TypeID("type/a"), ancestor, name)
		assert.True(t, ok, name)
		_, ok = index.Ancestor("type/a", 1)
		assert.False(t, ok, name)
		assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/a", Nullable: true}), name)
	}

	var ends []ir.TypeID
	step := chainPathStep{t: t, ends: &ends}
	for name, memo := range map[string]*ir.AliasChainValues[[]ir.TypeID]{
		"nil memo":       nil,
		"zero memo":      {},
		"nil index":      ir.NewAliasChainValues[[]ir.TypeID](nil, step),
		"nil step":       ir.NewAliasChainValues[[]ir.TypeID](ir.NewAliasChainIndex(aliasChain(1).Lookup), nil),
		"nil lookup idx": ir.NewAliasChainValues[[]ir.TypeID](ir.NewAliasChainIndex(nil), step),
	} {
		got, ok := memo.ValueFor("type/a")
		assert.False(t, ok, name)
		assert.Nil(t, got, name)
	}
}

// TestIsEmptyEnum_AndAdmitsNullAlone pins IsEmptyEnum across all enum shapes
// and AdmitsNullAlone across direct, aliased, cached, cyclic, and missing
// targets.
func TestIsEmptyEnum_AndAdmitsNullAlone(t *testing.T) {
	t.Parallel()
	emptyClosed := &ir.Enum{ID: "type/empty", Closed: true}
	emptyOpen := &ir.Enum{ID: "type/open", Closed: false}
	nonEmpty := &ir.Enum{ID: "type/nonempty", Closed: true, Members: []ir.EnumMember{{Value: textValue("a")}}}

	assert.True(t, ir.IsEmptyEnum(emptyClosed))
	assert.False(t, ir.IsEmptyEnum(emptyOpen))
	assert.False(t, ir.IsEmptyEnum(nonEmpty))
	assert.False(t, ir.IsEmptyEnum((*ir.Enum)(nil)))
	assert.False(t, ir.IsEmptyEnum(nil))
	assert.False(t, ir.IsEmptyEnum(&ir.Model{ID: "type/m"}))

	types := irtest.DocOf(
		emptyClosed,
		emptyOpen,
		nonEmpty,
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/aliasEmpty", "type/empty"),
		irtest.ScalarOf("type/aliasDeep", "type/aliasEmpty"),
		irtest.ScalarOf("type/aliasOpen", "type/open"),
		irtest.ScalarOf("type/ringA", "type/ringB"),
		irtest.ScalarOf("type/ringB", "type/ringA"),
		irtest.ScalarOf("type/dangling", "type/ghost"),
	).Types
	index := ir.NewAliasChainIndex(types.Lookup)

	// Uncached direct non-aliases and missing targets.
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/empty", Nullable: false}), "not nullable")
	assert.True(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/empty", Nullable: true}), "direct empty closed enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/open", Nullable: true}), "open empty enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/nonempty", Nullable: true}), "non-empty enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/opaque", Nullable: true}), "opaque scalar")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/ghost", Nullable: true}), "missing target")

	// Uncached aliases -> settles and caches aliases + chain ends.
	assert.True(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/aliasDeep", Nullable: true}), "uncached alias chain to empty closed enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/aliasOpen", Nullable: true}), "uncached alias to open enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/ringA", Nullable: true}), "uncached cyclic alias")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/dangling", Nullable: true}), "uncached dangling alias")

	// Cached paths (already in index.at after settling above).
	assert.True(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/aliasEmpty", Nullable: true}), "cached alias to empty closed enum")
	assert.True(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/empty", Nullable: true}), "cached chain end empty closed enum")
	assert.False(t, index.AdmitsNullAlone(ir.TypeRef{Target: "type/ringB", Nullable: true}), "cached cyclic alias")
}

// TestAliasChainIndex_NonAliasQueriesAllocateNothing pins that querying
// uncached non-aliases via End, Depth, Ancestor, and AdmitsNullAlone allocates
// no aliasChainEntry or map entry. Not parallel: AllocsPerRun measures global
// allocations.
func TestAliasChainIndex_NonAliasQueriesAllocateNothing(t *testing.T) {
	types := irtest.DocOf(
		irtest.ModelOf("type/m", nil),
		&ir.Enum{ID: "type/empty", Closed: true},
	).Types
	index := ir.NewAliasChainIndex(types.Lookup)
	allocations := testing.AllocsPerRun(20, func() {
		_, _ = index.End("type/m")
		_, _ = index.Depth("type/m")
		_, _ = index.Ancestor("type/m", 0)
		_ = index.AdmitsNullAlone(ir.TypeRef{Target: "type/empty", Nullable: true})
		_, _ = index.End("type/missing")
	})
	assert.Zero(t, allocations, "non-alias queries must not allocate entries")
}
