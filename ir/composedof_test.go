// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestComposedOf_NamesBaseThenMixinsAndAnAliasBase pins the one definition of
// a type's composition edges: a model's Base first and then its Mixins in
// order, an alias scalar's Base, and nothing else. Implements is no edge, since
// conformance to an interface says nothing of the values a model composes.
func TestComposedOf_NamesBaseThenMixinsAndAnAliasBase(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		typeDef ir.TypeDef
		want    []ir.TypeID
	}{
		"a model's base, then its mixins": {irtest.ModelOf("type/m", func(model *ir.Model) {
			model.Mixins = irtest.RefsTo("type/x", "type/y")
			model.Base = &ir.TypeRef{Target: "type/b"}
			model.Implements = irtest.RefsTo("type/i")
		}), []ir.TypeID{"type/b", "type/x", "type/y"}},
		"a model with mixins alone": {irtest.ModelOf("type/m", func(model *ir.Model) {
			model.Mixins = irtest.RefsTo("type/y", "type/x")
		}), []ir.TypeID{"type/y", "type/x"}},
		"a model implementing alone": {irtest.ModelOf("type/m", func(model *ir.Model) {
			model.Implements = irtest.RefsTo("type/i")
		}), nil},
		"an alias scalar":    {irtest.ScalarOf("type/s", "type/t"), []ir.TypeID{"type/t"}},
		"an opaque scalar":   {irtest.ScalarOf("type/s", ""), nil},
		"a primitive":        {&ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger}, nil},
		"a list":             {&ir.List{ID: "type/l", ElementType: ir.TypeRef{Target: "type/t"}}, nil},
		"a union":            {&ir.Union{ID: "type/u", Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/t"}}}}, nil},
		"a model of no part": {irtest.ModelOf("type/m", nil), nil},
	} {
		assert.Equal(t, tc.want, ir.ComposedOf(tc.typeDef), name)
	}
}
