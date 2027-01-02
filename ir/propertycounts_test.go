// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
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

// propertyCountsOf is a reader of the property counts of the models types
// holds, reading alias chains through an index of its own.
func propertyCountsOf(types ir.TypeRegistry) *ir.PropertyCountBounds {
	return ir.NewPropertyCountBounds(types.Lookup, ir.NewAliasChainIndex(types.Lookup))
}

// TestPropertyCountBounds_IntersectsTheCountsOfWhatAModelComposes holds
// PropertyCountBounds to the intersection of the member counts of the model
// and of every model it composes along Base and Mixins, read through alias
// scalars: the largest minimum and the smallest maximum. A model composing
// none states its own, an interface it implements binds through its own
// check, a cycle intersects every model on it, and a root writing none
// anywhere, or naming no model, holds nil. A reader asking the roots in either
// order answers alike, and writes nothing to the models it reads.
func TestPropertyCountBounds_IntersectsTheCountsOfWhatAModelComposes(t *testing.T) {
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
		owning("above", both(based("loopA"), counted(three, nil))),
		owning("free", based("plain")),
		irtest.ScalarOf("ring", "ring"),
		owning("onRing", both(based("ring"), counted(one, nil))),
	)
	want := map[ir.TypeID]*ir.Constraints{
		"obj":         {MinProperties: two},
		"b":           {MinProperties: two, MaxProperties: five},
		"empty":       {MinProperties: two, MaxProperties: one},
		"mixed":       {MinProperties: three, MaxProperties: one},
		"aliased":     {MinProperties: two},
		"implementer": nil,
		"deep":        {MinProperties: two, MaxProperties: five},
		"loopA":       {MinProperties: two, MaxProperties: five},
		"loopB":       {MinProperties: two, MaxProperties: five},
		"above":       {MinProperties: three, MaxProperties: five},
		"plain":       nil,
		"free":        nil,
		"alias":       {MinProperties: two},
		"ring":        nil,
		"onRing":      {MinProperties: one},
		"absent":      nil,
	}
	roots := slices.Sorted(maps.Keys(want))
	backward := slices.Clone(roots)
	slices.Reverse(backward)
	for _, order := range [][]ir.TypeID{roots, backward} {
		bounds := propertyCountsOf(doc.Types)
		for _, root := range order {
			assert.Equal(t, want[root], bounds.Of(root), "root %q, first asked %q", root, order[0])
		}
	}
	obj, isModel := doc.Types["obj"].(*ir.Model)
	require.True(t, isModel)
	assert.Equal(t, &ir.Constraints{MinProperties: two}, obj.Constraints, "the intersection writes nothing to the models it reads")

	shared := propertyCountsOf(doc.Types)
	firstDirect, secondDirect := shared.Of("b"), shared.Of("b")
	assert.Same(t, firstDirect, secondDirect, "direct model calls share agreed constraints pointer")
	firstAlias, secondAlias := shared.Of("alias"), shared.Of("alias")
	assert.Same(t, firstAlias, secondAlias, "alias without count bounds shares agreed constraints pointer")
}

// TestPropertyCountBounds_NilZeroAndTypedNilAreSafe pins that nil/zero
// PropertyCountBounds, nil lookup, nil alias index, and typed-nil *Model
// entries in the registry never panic.
func TestPropertyCountBounds_NilZeroAndTypedNilAreSafe(t *testing.T) {
	t.Parallel()
	assert.Nil(t, (*ir.PropertyCountBounds)(nil).Of("m"))
	assert.Nil(t, (&ir.PropertyCountBounds{}).Of("m"))
	assert.Nil(t, ir.NewPropertyCountBounds(nil, nil).Of("m"))

	two := new(int64(2))
	doc := irtest.DocOf(
		owning("live", counted(two, nil)),
		irtest.ScalarOf("aliasToNil", "nilModel"),
	)
	doc.Types["nilModel"] = (*ir.Model)(nil)

	bounds := ir.NewPropertyCountBounds(doc.Types.Lookup, nil)
	assert.Equal(t, &ir.Constraints{MinProperties: two}, bounds.Of("live"))
	assert.Nil(t, bounds.Of("nilModel"))
	assert.Nil(t, bounds.Of("aliasToNil"))
}

// TestPropertyCountBounds_IntersectsAliasScalarCounts pins that MinProperties
// and MaxProperties declared on alias scalars along root, composed parts,
// cycles, and narrowed variants are intersected whenever the chain reaches a
// model, and ignored when it reaches a non-model.
func TestPropertyCountBounds_IntersectsAliasScalarCounts(t *testing.T) {
	t.Parallel()
	one, two, three, four, five := new(int64(1)), new(int64(2)), new(int64(3)), new(int64(4)), new(int64(5))
	boundedScalar := func(id, base ir.TypeID, minProps, maxProps *int64) *ir.Scalar {
		scalar := irtest.ScalarOf(id, base)
		scalar.Constraints = &ir.Constraints{MinProperties: minProps, MaxProperties: maxProps}
		return scalar
	}
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		owning("base", counted(one, five)),
		boundedScalar("aliasInner", "base", two, nil),
		boundedScalar("aliasOuter", "aliasInner", nil, four),
		owning("child", both(based("aliasInner"), counted(nil, three))),
		boundedScalar("cycleAlias", "cycleModel", three, nil),
		owning("cycleModel", both(based("cycleAlias"), counted(nil, five))),
		boundedScalar("nonModelAlias", "type/string", three, four),
		owning("withNonModel", both(based("nonModelAlias"), counted(one, nil))),
		owning("variantModel", counted(two, nil)),
		boundedScalar("variantAlias", "variantModel", nil, four),
		&ir.Map{ID: "mapMin", Value: ir.TypeRef{Target: "type/string"}, Constraints: &ir.Constraints{MinProperties: three}},
		boundedScalar("aliasMap", "mapMin", nil, four),
		owning("withMap", both(based("mapMin"), counted(nil, one))),
		owning("withAliasedMap", both(based("aliasMap"), counted(one, five))),
	)
	doc.Types["nilMap"] = (*ir.Map)(nil)
	doc.Types["withNilMap"] = owning("withNilMap", both(based("nilMap"), counted(one, nil)))

	bounds := propertyCountsOf(doc.Types)
	assert.Equal(t, &ir.Constraints{MinProperties: two, MaxProperties: four}, bounds.Of("aliasOuter"), "root alias chain counts")
	assert.Equal(t, &ir.Constraints{MinProperties: two, MaxProperties: three}, bounds.Of("child"), "composedPart alias counts")
	assert.Equal(t, &ir.Constraints{MinProperties: three, MaxProperties: five}, bounds.Of("cycleModel"), "cycle through bounded alias scalar")
	assert.Nil(t, bounds.Of("nonModelAlias"), "alias to non-model ignores scalar counts")
	assert.Equal(t, &ir.Constraints{MinProperties: one}, bounds.Of("withNonModel"), "composed alias to non-model ignores scalar counts")
	assert.Equal(t, &ir.Constraints{MinProperties: two, MaxProperties: four}, bounds.Of("base", "variantAlias", "nonModelAlias"), "variant alias to model intersects; alias to non-model does not")
	assert.Equal(t, &ir.Constraints{MinProperties: three, MaxProperties: one}, bounds.Of("withMap"), "composed Map intersects its counts")
	assert.Equal(t, &ir.Constraints{MinProperties: three, MaxProperties: four}, bounds.Of("withAliasedMap"), "composed alias to Map intersects scalar and map counts")
	assert.Equal(t, &ir.Constraints{MinProperties: three, MaxProperties: four}, bounds.Of("base", "aliasMap"), "narrowed Map variant intersects counts")
	assert.Equal(t, &ir.Constraints{MinProperties: one}, bounds.Of("withNilMap"), "typed-nil Map is safely ignored")
}

// TestPropertyCountBounds_ReadsTheVariantsAShapeIsOver holds the counts of a
// shape NarrowedShapes lists to its composition: the model's, and those of
// each variant read in a union's place and of every model that one composes,
// a variant over an alias read through it, one naming no model intersecting
// none, and a union in turn adding the variant read in its place.
func TestPropertyCountBounds_ReadsTheVariantsAShapeIsOver(t *testing.T) {
	t.Parallel()
	one, two, three, four, five := new(int64(1)), new(int64(2)), new(int64(3)), new(int64(4)), new(int64(5))
	doc := irtest.DocOf(
		unionOf("union", "composing", "viaAlias", "type/string", "nesting"),
		owning("root", both(mixing("union"), counted(one, nil))),
		owning("composing", both(based("composed"), counted(nil, three))),
		owning("composed", counted(two, nil)),
		irtest.ScalarOf("viaAlias", "aliased"),
		owning("aliased", counted(nil, five)),
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		owning("nesting", both(mixing("inner"), counted(nil, four))),
		unionOf("inner", "innerVariant"),
		owning("innerVariant", counted(three, nil)),
	)
	bounds := propertyCountsOf(doc.Types)
	shapes := map[string]*ir.Constraints{}
	for _, shape := range narrowed(t, doc.Types, "root").Shapes {
		shapes[fmt.Sprint(shape.SelectedVariants)] = bounds.Of("root", shape.SelectedVariants...)
	}
	assert.Equal(t, map[string]*ir.Constraints{
		"[composing]":            {MinProperties: two, MaxProperties: three},
		"[viaAlias]":             {MinProperties: one, MaxProperties: five},
		"[type/string]":          {MinProperties: one},
		"[nesting innerVariant]": {MinProperties: three, MaxProperties: four},
	}, shapes)
	assert.Equal(t, &ir.Constraints{MinProperties: one}, bounds.Of("root"), "the model's own, whose union intersects none")
}

// chainedCounts are the compositions TestPropertyCountBounds_ReadsEveryModelInLinearWork
// reads at a size: n models, each writing a minimum, composed in a chain of
// bases, in a chain of mixins each named through an alias, and in one cycle.
func chainedCounts() map[string]func(n int) ir.TypeRegistry {
	model := func(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("m%05d", i)) }
	build := func(count int, compose func(composer *ir.Model, i int, types ir.TypeRegistry)) ir.TypeRegistry {
		types := ir.TypeRegistry{}
		for i := range count {
			composer := owning(model(i), counted(new(int64(i)), nil))
			compose(composer, i, types)
			types[composer.ID] = composer
		}
		return types
	}
	return map[string]func(n int) ir.TypeRegistry{
		"a chain of bases": func(count int) ir.TypeRegistry {
			return build(count, func(composer *ir.Model, i int, _ ir.TypeRegistry) {
				if i > 0 {
					composer.Base = &ir.TypeRef{Target: model(i - 1)}
				}
			})
		},
		"a chain of mixins through aliases": func(count int) ir.TypeRegistry {
			return build(count, func(composer *ir.Model, i int, types ir.TypeRegistry) {
				if i > 0 {
					alias := ir.TypeID(fmt.Sprintf("a%05d", i))
					types[alias] = irtest.ScalarOf(alias, model(i-1))
					composer.Mixins = irtest.RefsTo(alias)
				}
			})
		},
		"a cycle": func(count int) ir.TypeRegistry {
			return build(count, func(composer *ir.Model, i int, _ ir.TypeRegistry) {
				composer.Base = &ir.TypeRef{Target: model((i + 1) % count)}
			})
		},
	}
}

// TestPropertyCountBounds_ReadsEveryModelInLinearWork holds one reader asking
// the counts of every model of each chainedCounts composition, first the
// chain's start and then its end, to node lookups growing linearly in the
// models at 250, 500 and 1,000: a reading of each model's composition of its
// own grows with the square of the chain.
func TestPropertyCountBounds_ReadsEveryModelInLinearWork(t *testing.T) {
	t.Parallel()
	for name, build := range chainedCounts() {
		for _, fromTheEnd := range []bool{false, true} {
			sizes := [3]int{250, 500, 1000}
			var lookups [3]int
			for k, n := range sizes {
				types := build(n)
				lookup := func(id ir.TypeID) (ir.TypeDef, bool) {
					lookups[k]++
					return types.Lookup(id)
				}
				bounds := ir.NewPropertyCountBounds(lookup, ir.NewAliasChainIndex(lookup))
				order := make([]int, n)
				for i := range n {
					order[i] = i
					if fromTheEnd {
						order[i] = n - 1 - i
					}
				}
				for _, i := range order {
					bounds.Of(ir.TypeID(fmt.Sprintf("m%05d", i)))
				}
				end := bounds.Of(ir.TypeID(fmt.Sprintf("m%05d", n-1)))
				require.Equal(t, &ir.Constraints{MinProperties: new(int64(n - 1))}, end,
					"%s at %d: the chain's end is held to the largest minimum, every model read", name, n)
			}
			costtest.AssertMarginalGrowth(t, sizes, lookups, fmt.Sprintf("%s, from the end %t: lookups", name, fromTheEnd))
		}
	}
}
