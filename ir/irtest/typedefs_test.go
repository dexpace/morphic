// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestDocOf_KeysEachDefinitionByItsOwnID pins the registry the builders feed:
// every definition, under the ID it carries.
func TestDocOf_KeysEachDefinitionByItsOwnID(t *testing.T) {
	t.Parallel()
	model, scalar := irtest.ModelOf("type/x/M", nil), irtest.ScalarOf("type/x/S", "")
	assert.Equal(t, ir.TypeRegistry{"type/x/M": model, "type/x/S": scalar}, irtest.DocOf(model, scalar).Types)
	assert.Empty(t, irtest.DocOf().Types)
}

// TestModelOf_ShapesTheModelOnlyThroughMutate pins both arms: no mutate leaves
// the bare model, and a mutate sees the model already carrying its ID.
func TestModelOf_ShapesTheModelOnlyThroughMutate(t *testing.T) {
	t.Parallel()
	assert.Equal(t, &ir.Model{ID: "type/x/M"}, irtest.ModelOf("type/x/M", nil))

	var seen ir.TypeID
	got := irtest.ModelOf("type/x/M", func(model *ir.Model) {
		seen = model.ID
		model.Mixins = irtest.RefsTo("type/x/A")
	})
	assert.Equal(t, ir.TypeID("type/x/M"), seen)
	assert.Equal(t, &ir.Model{ID: "type/x/M", Mixins: []ir.TypeRef{{Target: "type/x/A"}}}, got)
}

// TestScalarOf_IsOpaqueWithoutABase pins that an empty base leaves Base nil
// rather than a reference to the empty ID.
func TestScalarOf_IsOpaqueWithoutABase(t *testing.T) {
	t.Parallel()
	assert.Equal(t, &ir.Scalar{ID: "type/x/S"}, irtest.ScalarOf("type/x/S", ""))
	assert.Equal(t, &ir.Scalar{ID: "type/x/S", Base: &ir.TypeRef{Target: "type/primitive/string"}},
		irtest.ScalarOf("type/x/S", "type/primitive/string"))
}

// TestRefsTo_RefersToEachIDInOrder pins the order and the empty case.
func TestRefsTo_RefersToEachIDInOrder(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []ir.TypeRef{{Target: "type/x/B"}, {Target: "type/x/A"}}, irtest.RefsTo("type/x/B", "type/x/A"))
	assert.Empty(t, irtest.RefsTo())
}

// TestConstraintsOf_ReturnsConstraintsForAllCarryingKinds pins that
// ConstraintsOf returns the exact Constraints pointer for every non-nil IR
// type carrying Constraints, and nil when that field is unset.
func TestConstraintsOf_ReturnsConstraintsForAllCarryingKinds(t *testing.T) {
	t.Parallel()
	bounds := &ir.Constraints{MaxLength: new(int64(8))}
	for _, tc := range []struct {
		name    string
		typeDef ir.TypeDef
		want    *ir.Constraints
	}{
		{"scalar with constraints", &ir.Scalar{ID: "type/x/S", Constraints: bounds}, bounds},
		{"scalar without constraints", &ir.Scalar{ID: "type/x/S"}, nil},
		{"model with constraints", &ir.Model{ID: "type/x/M", Constraints: bounds}, bounds},
		{"model without constraints", &ir.Model{ID: "type/x/M"}, nil},
		{"union with constraints", &ir.Union{ID: "type/x/U", Constraints: bounds}, bounds},
		{"union without constraints", &ir.Union{ID: "type/x/U"}, nil},
		{"enum with constraints", &ir.Enum{ID: "type/x/E", Constraints: bounds}, bounds},
		{"enum without constraints", &ir.Enum{ID: "type/x/E"}, nil},
		{"list with constraints", &ir.List{ID: "type/x/L", Constraints: bounds}, bounds},
		{"list without constraints", &ir.List{ID: "type/x/L"}, nil},
		{"map with constraints", &ir.MapT{ID: "type/x/Map", Constraints: bounds}, bounds},
		{"map without constraints", &ir.MapT{ID: "type/x/Map"}, nil},
		{"tuple with constraints", &ir.Tuple{ID: "type/x/T", Constraints: bounds}, bounds},
		{"tuple without constraints", &ir.Tuple{ID: "type/x/T"}, nil},
	} {
		got := irtest.ConstraintsOf(tc.typeDef)
		if tc.want == nil {
			assert.Nil(t, got, tc.name)
			continue
		}
		assert.Same(t, tc.want, got, tc.name)
	}
}

// TestConstraintsOf_ReturnsNilForNonCarryingKindsAndNils pins that
// ConstraintsOf returns nil without panicking for non-carrying IR kinds,
// typed nils of every kind, and untyped nil.
func TestConstraintsOf_ReturnsNilForNonCarryingKindsAndNils(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		typeDef ir.TypeDef
	}{
		{"primitive", &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString}},
		{"literal", &ir.Literal{ID: "type/x/Lit"}},
		{"external", &ir.External{ID: "type/x/Ext"}},
		{"any", &ir.Any{ID: "type/x/Any"}},
		{"typed nil scalar", (*ir.Scalar)(nil)},
		{"typed nil model", (*ir.Model)(nil)},
		{"typed nil union", (*ir.Union)(nil)},
		{"typed nil enum", (*ir.Enum)(nil)},
		{"typed nil list", (*ir.List)(nil)},
		{"typed nil map", (*ir.MapT)(nil)},
		{"typed nil tuple", (*ir.Tuple)(nil)},
		{"typed nil primitive", (*ir.Primitive)(nil)},
		{"typed nil literal", (*ir.Literal)(nil)},
		{"typed nil external", (*ir.External)(nil)},
		{"typed nil any", (*ir.Any)(nil)},
		{"untyped nil", nil},
	} {
		assert.Nil(t, irtest.ConstraintsOf(tc.typeDef), tc.name)
	}
}
