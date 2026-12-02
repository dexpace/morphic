// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// chainSizes are the lengths a cost row reads a chain at: each past the 64
// hops a walk once stopped at, and doubling, so the marginal growth shows a
// quadratic term apart from what every size spends alike.
var chainSizes = [3]int{100, 200, 400}

// chainAlias is the ID of the alias i steps above integer.
func chainAlias(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/I%d", i)) }

// usesOfOneChain is a registry holding a chain of n aliases of integer, I0 over
// integer and each I(i) over I(i-1), each with a description of its own, and
// the alias K over I0, as a chain of $refs with descriptions lowers.
func usesOfOneChain(count int) ir.TypeRegistry {
	reg := ir.TypeRegistry{
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
		"type/primitive/number":  &ir.Primitive{ID: "type/primitive/number", PrimitiveKind: ir.PrimitiveNumber},
		"type/K":                 &ir.Scalar{ID: "type/K", Docs: ir.Docs{Description: "k"}, Base: &ir.TypeRef{Target: chainAlias(0)}},
	}
	below := ir.TypeID("type/primitive/integer")
	for i := range count {
		reg[chainAlias(i)] = &ir.Scalar{ID: chainAlias(i), Docs: ir.Docs{Description: fmt.Sprintf("alias %d", i)}, Base: &ir.TypeRef{Target: below}}
		below = chainAlias(i)
	}
	return reg
}

// foldPerUse settles one model per alias of reg's chain, each folding f
// declared as that alias in its entry 0 and as other in its entry 1, with a
// default on whichever declaration defaulted names, through one Merger whose
// alias index and memos count their reads, and returns the reads, each
// model's f and the codes each model's folds report.
func foldPerUse(t *testing.T, reg ir.TypeRegistry, count int, other ir.TypeID, defaulted int) (int, []ir.Property, [][]string) {
	t.Helper()
	reads := 0
	stubbed, _ := stubMergerOver(reg, func(id ir.TypeID) (ir.TypeDef, bool) {
		reads++
		typeDef, ok := reg[id]
		return typeDef, ok
	})
	fields := make([]ir.Property, 0, count)
	codes := make([][]string, 0, count)
	for i := range count {
		at := fmt.Sprintf("/W%d", i)
		model := &ir.Model{ID: ir.TypeID("type" + at), Provenance: ptrAt(jsontext.Pointer(at))}
		reg[model.ID] = model
		idx := NewModelPropertyDeclarations(model)
		for entry, target := range []ir.TypeID{chainAlias(i), other} {
			property := declared("f", target, fmt.Sprintf("%s/allOf/%d/properties/f", at, entry))
			if entry == defaulted {
				property.Default = &ir.Value{Kind: ir.ValueNumber, Number: "1"}
			}
			idx.MergeProperty(property, written(`{"$ref":"x"}`), "")
		}
		diags, _ := idx.Settle(stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"f": true})
		require.Len(t, model.Properties, 1, "W%d folds one f", i)
		fields = append(fields, model.Properties[0])
		codes = append(codes, irtest.DiagCodes(diags))
	}
	return reads, fields, codes
}

// assertMarginalGrowth holds three counts taken at n, 2n and 4n to linear
// growth: the third step adds at most two and a half times what the second
// does, where a linear count adds twice and a quadratic one four times.
func assertMarginalGrowth(t *testing.T, counts [3]int, what string) {
	t.Helper()
	require.Less(t, counts[0], counts[1], "%s grows with the chain: %v", what, counts)
	assert.LessOrEqual(t, float64(counts[2]-counts[1]), 2.5*float64(counts[1]-counts[0]),
		"%s at %v: %v", what, chainSizes, counts)
}

// TestAliasChainAnswerMemos_ManyUsesOfOneChainReadItLinearly pins the per-run
// memos over many uses of one chain: a model per alias folding a field typed by
// it beside one typed number keeps the alias at every length, past the 64
// aliases a walk once read, with nothing reported, and the chain's aliases are
// read a bounded number of times however many fields read them.
func TestAliasChainAnswerMemos_ManyUsesOfOneChainReadItLinearly(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range chainSizes {
		var fields []ir.Property
		var codes [][]string
		reads[k], fields, codes = foldPerUse(t, usesOfOneChain(n), n, "type/primitive/number", -1)

		for i, field := range fields {
			assert.Equal(t, chainAlias(i), field.Type.Target, "at %d aliases: W%d keeps its alias", n, i)
			assert.Empty(t, codes[i], "at %d aliases: W%d reports nothing", n, i)
		}
	}
	assertMarginalGrowth(t, reads, "the reads")
}

// TestAliasChainAnswerMemos_AViewUpToASharedAliasReadsLinearly pins the range a
// view reads: a model per alias folding a field typed by it beside one typed K,
// an alias of the chain's far end alike to it, reads the aliases between
// linearly in all, with or without a default on each use, where a view reading
// alias by alias reads the square, and every model folds alike, taking its
// alias, the least of the two.
func TestAliasChainAnswerMemos_AViewUpToASharedAliasReadsLinearly(t *testing.T) {
	t.Parallel()
	for name, defaulted := range map[string]int{"no default": -1, "a default on K": 1, "a default on the chain": 0} {
		var reads [3]int
		for k, n := range chainSizes {
			var fields []ir.Property
			var codes [][]string
			reads[k], fields, codes = foldPerUse(t, usesOfOneChain(n), n, "type/K", defaulted)

			for i := 1; i < n; i++ {
				assert.Equal(t, chainAlias(i), fields[i].Type.Target, "%s at %d aliases: W%d takes its alias", name, n, i)
				assert.Equal(t, codes[1], codes[i], "%s at %d aliases: W%d reports as W1 does", name, n, i)
				assert.Equal(t, fields[1].Default, fields[i].Default, "%s at %d aliases: W%d's default", name, n, i)
			}
		}
		assertMarginalGrowth(t, reads, name+": the reads")
	}
}

// TestAliasChainAnswerMemos_AreBuiltOncePerRun pins that the memos a run's
// Mergers share are the run's: a second Merger over the same memos reads no
// alias the first read, only a few nodes, the ends of chains among them, which
// a reading reads as it is asked.
func TestAliasChainAnswerMemos_AreBuiltOncePerRun(t *testing.T) {
	t.Parallel()
	reg := usesOfOneChain(100)
	reads := 0
	stubbed, _ := stubMergerOver(reg, func(id ir.TypeID) (ir.TypeDef, bool) {
		reads++
		typeDef, ok := reg[id]
		return typeDef, ok
	})
	settle := func(name string, merger Merger) {
		model := &ir.Model{ID: ir.TypeID("type/" + name), Provenance: ptrAt(jsontext.Pointer("/" + name))}
		reg[model.ID] = model
		idx := NewModelPropertyDeclarations(model)
		for entry, target := range []ir.TypeID{chainAlias(99), "type/K"} {
			idx.MergeProperty(declared("f", target, fmt.Sprintf("/%s/allOf/%d/properties/f", name, entry)), written(`{"$ref":"x"}`), "")
		}
		idx.Settle(merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"f": true})
	}

	settle("first", stubbed.Merger)
	first := reads
	second := stubbed.Merger
	second.Walk = &stubWalk{reg: reg}
	settle("second", second)

	require.Greater(t, first, 100, "the first fold reads the chain")
	assert.LessOrEqual(t, reads-first, 20, "the second reads a few nodes, not the chain the first settled: %d, then %d", first, reads-first)
}
