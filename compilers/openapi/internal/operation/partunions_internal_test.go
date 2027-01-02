// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// unionWidth is the number of models the union of unionRegistry holds.
const unionWidth = 12

// unionRegistry holds the union t/u of unionWidth models, and the set of those.
func unionRegistry() (ir.TypeRegistry, map[ir.TypeID]bool) {
	reg := ir.TypeRegistry{}
	variants := make([]ir.Variant, 0, unionWidth)
	models := map[ir.TypeID]bool{}
	for i := range unionWidth {
		id := ir.TypeID(fmt.Sprintf("type/m%02d", i))
		reg[id] = &ir.Model{ID: id}
		models[id] = true
		variants = append(variants, ir.Variant{Type: ir.TypeRef{Target: id}})
	}
	reg["type/u"] = &ir.Union{ID: "type/u", Variants: variants}
	return reg, models
}

// countingNode is a node over reg that counts in reads each lookup of a type in
// counted.
func countingNode(reg ir.TypeRegistry, counted map[ir.TypeID]bool, reads *int) ir.TypeLookup {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		if counted[id] {
			*reads++
		}
		typeDef, ok := reg[id]
		return typeDef, ok
	}
}

// TestPartUnions_ReadAUnionOncePerRun holds what a run reads of a union that
// parts name to one reading of its members, whatever the number of parts: the
// flags of a part, for a form body and for a multipart one, and the values its
// encoding applies to. The lookups of the union's models made for one part are
// all that are made for eight.
func TestPartUnions_ReadAUnionOncePerRun(t *testing.T) {
	t.Parallel()
	reg, models := unionRegistry()
	ref := ir.TypeRef{Target: "type/u"}
	readers := map[string]func(unions *partUnions, chains *runChains){
		"a part's flags": func(unions *partUnions, chains *runChains) {
			partTypeFlags(unions, chains, ref, true /* multipart */)
			partTypeFlags(unions, chains, ref, false)
		},
		"a part's values": func(unions *partUnions, chains *runChains) {
			partValues(unions, chains, ref)
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reads := map[int]int{}
			for _, parts := range []int{1, 8} {
				n := 0
				unions := newPartUnions()
				chains := chainsThrough(reg, countingNode(reg, models, &n))
				for range parts {
					read(unions, chains)
				}
				reads[parts] = n
			}
			require.Positive(t, reads[1], "a part's union is read")
			assert.Equal(t, reads[1], reads[8], "lookups of the union's models for 1 part and for 8")
		})
	}
}

// TestPartUnions_ReadADefaultContentTypeOncePerRun holds the default content
// type of a part or an item naming a union to one reading of the union a run:
// the lookups of its models made for one part are all that are made for
// eight, and a second type reaching the union reads its members' values again
// and not its variants.
func TestPartUnions_ReadADefaultContentTypeOncePerRun(t *testing.T) {
	t.Parallel()
	reg, models := unionRegistry()
	reg["type/list"] = &ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/u"}}
	rules := specrules.Table().EncodingRules("3.1.0")
	partOf := func(id ir.TypeID) func(*partUnions, *runChains) {
		return func(unions *partUnions, chains *runChains) {
			got := unions.contentTypesOf(chains, defaultKey{rules: rules, of: id})
			assert.Equal(t, []string{"application/json"}, got, "a part of objects takes JSON")
		}
	}
	item := func(unions *partUnions, chains *runChains) {
		got := unions.contentTypesOf(chains, defaultKey{rules: rules, of: "type/u", item: true})
		assert.Equal(t, []string{"application/json"}, got, "an item of objects takes JSON")
	}
	readers := map[string]func(*partUnions, *runChains){
		"a part of the union":      partOf("type/u"),
		"a part listing the union": partOf("type/list"),
		"an item of the union":     item,
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reads := map[int]int{}
			for _, parts := range []int{1, 8} {
				n := 0
				unions := newPartUnions()
				chains := chainsThrough(reg, countingNode(reg, models, &n))
				for range parts {
					read(unions, chains)
				}
				reads[parts] = n
			}
			require.Positive(t, reads[1], "the union is read")
			assert.Equal(t, reads[1], reads[8], "lookups of the union's models for 1 part and for 8")
		})
	}

	n := 0
	unions := newPartUnions()
	chains := chainsThrough(reg, countingNode(reg, models, &n))
	partOf("type/list")(unions, chains)
	first := n
	item(unions, chains)
	assert.LessOrEqual(t, n-first, unionWidth, "an item of the union reads its members' values, not its variants again")
}

// TestPartUnions_KeepsADefaultContentTypeByAllItTurnsOn holds the store of
// default content types to every input the reading turns on. Each pair of
// readings differs in one of them, a part's or an item's, the minor's rules,
// or whether the declarations write contentEncoding, and gives two answers;
// asked of one store in turn, the second takes its own answer, not the
// first's.
func TestPartUnions_KeepsADefaultContentTypeByAllItTurnsOn(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{
		"type/text":   &ir.Primitive{ID: "type/text", PrimitiveKind: ir.PrimitiveString},
		"type/tags":   &ir.List{ID: "type/tags", ElementType: ir.TypeRef{Target: "type/text"}},
		"type/nested": &ir.List{ID: "type/nested", ElementType: ir.TypeRef{Target: "type/tags"}},
	}
	v31, v32 := specrules.Table().EncodingRules("3.1.0"), specrules.Table().EncodingRules("3.2.0")
	part := func(of ir.TypeID, rules specrules.EncodingRules, by contentEncoding) defaultKey {
		return defaultKey{rules: rules, of: of, encodedBy: by}
	}
	item := func(of ir.TypeID, rules specrules.EncodingRules, by contentEncoding) defaultKey {
		return defaultKey{rules: rules, of: of, encodedBy: by, item: true}
	}
	for name, pair := range map[string][2]defaultKey{
		"a part and an item of one list":   {part("type/tags", v32, unencoded), item("type/tags", v32, unencoded)},
		"an item under two minors' rules":  {item("type/tags", v31, unencoded), item("type/tags", v32, unencoded)},
		"an item encoded and not":          {item("type/text", v31, unencoded), item("type/text", v31, encoded)},
		"one type under two minors' rules": {part("type/nested", v31, unencoded), part("type/nested", v32, unencoded)},
		"one type encoded and not":         {part("type/text", v31, unencoded), part("type/text", v31, encoded)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			chains := chainsOver(reg)
			alone := newPartUnions().contentTypesOf(chains, pair[1])
			require.NotEqual(t, newPartUnions().contentTypesOf(chains, pair[0]), alone, "the two readings differ")

			shared := newPartUnions()
			shared.contentTypesOf(chains, pair[0])
			assert.Equal(t, alone, shared.contentTypesOf(chains, pair[1]), "the second reading takes its own answer")
		})
	}
}

// TestStructuralFlags_UndecidedStatesNeither pins flagsUndecided, the zero
// value: no decided flag, and neither multi nor file.
func TestStructuralFlags_UndecidedStatesNeither(t *testing.T) {
	t.Parallel()
	assert.False(t, flagsUndecided.isDecided())
	assert.False(t, flagsUndecided.isMulti())
	assert.False(t, flagsUndecided.isFile())
}
