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

// memberRow is a registry to hold MemberReader to, and the declarations it
// must take that a reader of the flattening alone would not show: a wire name
// of a root and the property it must name.
type memberRow struct {
	types ir.TypeRegistry
	taken map[[2]string]ir.PropertyID
}

// memberRows are the registries the flattening's own tests build, and the
// shapes on which a reader of one member could part from it: an alias for a
// root, a name declared twice, a diamond and cycles.
func memberRows() map[string]memberRow {
	nilModel := irtest.DocOf(owning("m", mixing("nil", "x"), wired("m.a", "a")), owning("x", nil, wired("x.a", "a")))
	nilModel.Types["nil"] = (*ir.Model)(nil)
	return map[string]memberRow{
		"a root that is an alias of a model": {
			types: irtest.DocOf(
				irtest.ScalarOf("root", "alias"), irtest.ScalarOf("alias", "m"),
				owning("m", based("b"), wired("m.a", "a")),
				owning("b", nil, wired("b.a", "a"), wired("b.b", "b")),
			).Types,
			taken: map[[2]string]ir.PropertyID{{"root", "a"}: "m.a", {"root", "b"}: "b.b", {"alias", "a"}: "m.a"},
		},
		"a root that names no model": {
			types: irtest.DocOf(
				irtest.ScalarOf("opaque", ""), irtest.ScalarOf("toEnum", "enum"), &ir.Enum{ID: "enum"},
				irtest.ScalarOf("loop", "loop"), owning("m", nil, wired("m.a", "a")),
			).Types,
		},
		"a model declaring one wire name twice": {
			types: irtest.DocOf(owning("m", nil, wired("m.first", "n"), wired("m.later", "n"), wired("m.o", "o"))).Types,
			taken: map[[2]string]ir.PropertyID{{"m", "n"}: "m.later"},
		},
		"a diamond": {
			types: irtest.DocOf(
				owning("m", mixing("x", "y")),
				owning("x", mixing("z"), wired("x.n", "n")),
				owning("y", mixing("z")),
				owning("z", nil, wired("z.n", "n")),
			).Types,
			taken: map[[2]string]ir.PropertyID{{"m", "n"}: "x.n"},
		},
		"a cycle the root composes": {
			types: irtest.DocOf(
				owning("r", mixing("a", "z")),
				owning("a", mixing("r"), wired("a.n", "n")),
				owning("z", nil, wired("z.n", "n")),
			).Types,
			taken: map[[2]string]ir.PropertyID{{"r", "n"}: "a.n"},
		},
		"a cycle through a base and an alias": {
			types: irtest.DocOf(
				owning("a", based("b"), wired("a.p", "p")),
				owning("b", mixing("alias"), wired("b.q", "q"), wired("b.p", "p")),
				irtest.ScalarOf("alias", "a"),
				owning("self", based("self"), wired("self.s", "s")),
			).Types,
		},
		"a model on a cycle through the root": {
			types: irtest.DocOf(
				owning("r", func(model *ir.Model) { model.Implements = irtest.RefsTo("c"); model.Mixins = irtest.RefsTo("x") }),
				owning("c", based("r"), wired("c.k", "k")),
				owning("x", nil, wired("x.k", "k"), wired("x.j", "j")),
				owning("s", func(model *ir.Model) { model.Implements = irtest.RefsTo("a"); model.Mixins = irtest.RefsTo("x") }),
				owning("a", based("b"), wired("a.j", "j")),
				owning("b", based("s"), wired("b.k", "k")),
			).Types,
		},
		"a model read earlier that holds nothing back": {
			types: irtest.DocOf(
				owning("r", mixing("a", "b", "c")),
				owning("a", nil, wired("a.j", "j")),
				owning("b", based("a"), wired("b.k", "k")),
				owning("c", nil, wired("c.k", "k")),
			).Types,
			taken: map[[2]string]ir.PropertyID{{"r", "k"}: "c.k"},
		},
		"entries that name no model": {
			types: irtest.DocOf(
				owning("m", func(model *ir.Model) {
					model.Base = &ir.TypeRef{Target: "uuid"}
					model.Implements = []ir.TypeRef{{}, {Target: "u"}}
					model.Mixins = irtest.RefsTo("x", "enum", "ghost", "cycle1", "holey", "uuid")
				}, wired("m.a", "a")),
				irtest.ScalarOf("uuid", "string"), &ir.Primitive{ID: "string", PrimitiveKind: ir.PrimitiveString},
				&ir.Union{ID: "u"}, owning("x", mixing("deep"), wired("x.a", "a")), &ir.MapT{ID: "deep"},
				&ir.Enum{ID: "enum"}, irtest.ScalarOf("cycle1", "cycle2"), irtest.ScalarOf("cycle2", "cycle1"),
				&ir.Scalar{ID: "holey", Base: &ir.TypeRef{}},
			).Types,
		},
		"a model of no value": {types: nilModel.Types},
	}
}

// declaredWires returns every wire name a model of types declares, and one it does
// not, in order.
func declaredWires(types ir.TypeRegistry) []string {
	seen := map[string]bool{"absent": true}
	for _, def := range types {
		model, ok := def.(*ir.Model)
		if !ok || model == nil {
			continue
		}
		for i := range model.Properties {
			seen[model.Properties[i].EffectiveWireName()] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// TestMemberReader_AgreesWithFlattenedProperties holds Member to the
// declaration the flattening of the root takes for a wire name, and to false
// where the flattening has none, for every root and every name any model
// declares. A reader is asked twice: fresh for each question, and one reader
// asked every question in each order of roots, since what it keeps from one
// root must not change what it answers for another.
func TestMemberReader_AgreesWithFlattenedProperties(t *testing.T) {
	t.Parallel()
	for name, row := range memberRows() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			roots := []ir.TypeID{"", "missing"}
			for id := range row.types {
				roots = append(roots, id)
			}
			slices.Sort(roots)
			names := declaredWires(row.types)

			for _, root := range roots {
				flat := ir.FlattenedProperties(row.types, root)
				want := map[string]ir.PropertyDecl{}
				for _, flatProperty := range flat.Properties {
					want[flatProperty.Property.EffectiveWireName()] = flatProperty.PropertyDecl
				}
				for _, wire := range names {
					got, ok := ir.NewMemberReader(row.types).Member(root, wire)
					decl, held := want[wire]
					require.Equal(t, held, ok, "root %q, name %q", root, wire)
					assert.Equal(t, decl.Owner, got.Owner, "root %q, name %q", root, wire)
					assert.Same(t, decl.Property, got.Property, "root %q, name %q", root, wire)
				}
			}
			backward := slices.Clone(roots)
			slices.Reverse(backward)
			for _, order := range [][]ir.TypeID{roots, backward} {
				shared := ir.NewMemberReader(row.types)
				for _, root := range order {
					flat := ir.FlattenedProperties(row.types, root)
					for _, flatProperty := range flat.Properties {
						wire := flatProperty.Property.EffectiveWireName()
						got, ok := shared.Member(root, wire)
						require.True(t, ok, "root %q, name %q", root, wire)
						assert.Same(t, flatProperty.Property, got.Property, "shared reader, root %q, name %q", root, wire)
					}
					for _, wire := range names {
						if !slices.ContainsFunc(flat.Properties, func(flatProperty ir.FlatProperty) bool {
							return flatProperty.Property.EffectiveWireName() == wire
						}) {
							_, ok := shared.Member(root, wire)
							assert.False(t, ok, "shared reader, root %q, name %q", root, wire)
						}
					}
				}
			}
			for key, id := range row.taken {
				got, ok := ir.NewMemberReader(row.types).Member(ir.TypeID(key[0]), key[1])
				require.True(t, ok, "%v", key)
				assert.Equal(t, id, got.Property.ID, "the declaration the row names for %v", key)
			}
		})
	}
}

// TestMemberReader_CostsTheCompositionNotTheWidth holds a read of one member
// to the entries it walks: a model of P members that a root composes costs the
// same at P, 2P and 4P once another read has met that model, so a read neither
// scans the model's properties nor reads the flattening it takes from.
func TestMemberReader_CostsTheCompositionNotTheWidth(t *testing.T) {
	t.Parallel()
	cost := make([]int, 0, 3)
	for _, width := range []int{100, 200, 400} {
		properties := []ir.Property{wired("wide.a", "a")}
		for i := range width {
			properties = append(properties, wired(ir.PropertyID(fmt.Sprintf("wide.p%d", i)), fmt.Sprintf("p%d", i)))
		}
		types := irtest.DocOf(
			owning("wide", nil, properties...),
			owning("bj", mixing("wide")),
			owning("bi", mixing("wide")),
		).Types
		memberReader := ir.NewMemberReader(types)
		_, ok := memberReader.Member("bj", "a")
		require.True(t, ok)

		before := memberReader.Steps()
		got, ok := memberReader.Member("bi", "a")
		require.True(t, ok)
		assert.Equal(t, ir.PropertyID("wide.a"), got.Property.ID)
		cost = append(cost, memberReader.Steps()-before)
	}
	assert.Positive(t, cost[0], "a read takes steps")
	assert.Equal(t, []int{cost[0], cost[0], cost[0]}, cost, "steps of one read at 100, 200 and 400 members")
}

// TestMemberReader_SharesAliasCacheAcrossModels holds repeated Member calls
// across models whose Base heads one alias chain to linear step growth at n,
// 2n and 4n, proving the reader reuses its alias cache across calls.
func TestMemberReader_SharesAliasCacheAcrossModels(t *testing.T) {
	t.Parallel()
	var steps [3]int
	for index, size := range []int{100, 200, 400} {
		doc := irtest.DocOf(owning("base", nil, wired("base.a", "a")))
		for i := range size {
			doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
		}
		doc.Types[scalarAt(size)] = irtest.ScalarOf(scalarAt(size), "base")
		roots := make([]ir.TypeID, size)
		for i := range size {
			modelID := ir.TypeID(fmt.Sprintf("model-%04d", i))
			roots[i] = modelID
			doc.Types[modelID] = owning(modelID, based(scalarAt(0)))
		}
		memberReader := ir.NewMemberReader(doc.Types)
		for _, root := range roots {
			got, ok := memberReader.Member(root, "a")
			require.True(t, ok, "root %q resolves base.a", root)
			require.Equal(t, ir.PropertyID("base.a"), got.Property.ID)
		}
		steps[index] = memberReader.Steps()
	}
	assert.Positive(t, steps[1]-steps[0], "work grows with registry size: %v", steps)
	assert.LessOrEqual(t, steps[2]-steps[1], 2*(steps[1]-steps[0])+8,
		"steps around 100, 200, 400 grow linearly: %v", steps)
}
