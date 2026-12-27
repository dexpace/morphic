// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// oneBound returns a Constraints stating the field named name and no other,
// at a value that states something: a count or a number of 1, a pattern or its
// message "a", and a true flag.
func oneBound(t *testing.T, name string) *ir.Constraints {
	t.Helper()
	constraints := &ir.Constraints{}
	f := reflect.ValueOf(constraints).Elem().FieldByName(name)
	require.True(t, f.IsValid(), "ir.Constraints declares no field %s", name)
	switch f.Interface().(type) {
	case *int64:
		f.Set(reflect.ValueOf(new(int64(1))))
	case *ir.DecimalLiteral:
		f.Set(reflect.ValueOf(new(ir.DecimalLiteral("1"))))
	case string:
		f.SetString("a")
	case bool:
		f.SetBool(true)
	default:
		require.Failf(t, "a field of a type this test sets no value of", "%s is a %s", name, f.Type())
	}
	return constraints
}

// TestVerify_EachBoundIsHeldToTheKindsThatTakeIt crosses every field of
// ir.Constraints with every kind of node holding one. A Model and a Map take
// the property counts alone, a List and a Tuple the item counts and uniqueness
// alone, and an Enum the bounds of the values its ValueType holds, each as JSON
// Schema applies them; a Scalar, a Union and an Enum of an undeclared value
// type are not judged. The fields are read off the struct, so one added later
// is refused until a row here says a kind takes it.
func TestVerify_EachBoundIsHeldToTheKindsThatTakeIt(t *testing.T) {
	t.Parallel()
	leafRef := ir.TypeRef{Target: "type/x/Leaf"}
	properties := []string{"MinProperties", "MaxProperties"}
	items := []string{"MinItems", "MaxItems", "UniqueItems"}
	text := []string{"MinLength", "MaxLength", "Pattern", "PatternMessage"}
	numbers := []string{"Min", "Max", "ExclusiveMin", "ExclusiveMax", "MultipleOf", "Precision", "Scale"}
	enumOf := func(valueType ir.PrimitiveKind) func(*ir.Constraints) ir.TypeDef {
		return func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.Enum{ValueType: valueType, Constraints: constraints}
		}
	}
	kinds := []struct {
		name    string
		node    func(*ir.Constraints) ir.TypeDef
		takes   []string
		unasked bool
	}{
		{name: "model", node: func(constraints *ir.Constraints) ir.TypeDef { return &ir.Model{Constraints: constraints} }, takes: properties},
		{name: "map", node: func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.Map{Value: leafRef, Constraints: constraints}
		}, takes: properties},
		{name: "list", node: func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.List{ElementType: leafRef, Constraints: constraints}
		}, takes: items},
		{name: "tuple", node: func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.Tuple{ElementTypes: []ir.TypeRef{leafRef}, Constraints: constraints}
		}, takes: items},
		{name: "scalar", node: func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.Scalar{Base: &leafRef, Constraints: constraints}
		}, unasked: true},
		{name: "union", node: func(constraints *ir.Constraints) ir.TypeDef {
			return &ir.Union{Variants: []ir.Variant{{Type: leafRef}}, Constraints: constraints}
		}, unasked: true},
		{name: "enum of string", node: enumOf(ir.PrimitiveString), takes: text},
		{name: "enum of uuid", node: enumOf(ir.PrimitiveUUID)},
		{name: "enum of bytes", node: enumOf(ir.PrimitiveBytes), takes: text},
		{name: "enum of int32", node: enumOf(ir.PrimitiveInt32), takes: numbers},
		{name: "enum of decimal", node: enumOf(ir.PrimitiveDecimal), takes: numbers},
		{name: "enum of bool", node: enumOf(ir.PrimitiveBool)},
		{name: "enum of any", node: enumOf(ir.PrimitiveAny), takes: slices.Concat(text, numbers)},
		{name: "enum of an undeclared value type", node: enumOf("color"), unasked: true},
	}
	fields := reflect.TypeFor[ir.Constraints]()
	for _, kind := range kinds {
		for _, name := range kind.takes {
			_, declared := fields.FieldByName(name)
			require.True(t, declared, "%s takes %s, which ir.Constraints does not declare", kind.name, name)
		}
		for declared := range fields.Fields() {
			field := declared.Name
			t.Run(kind.name+"/"+field, func(t *testing.T) {
				t.Parallel()
				typeDef := kind.node(oneBound(t, field))
				typeDef.Common().ID = "type/x/N"
				got := boundViolations(stamped(closedDoc(typeDef)))
				if kind.unasked || slices.Contains(kind.takes, field) {
					assert.Empty(t, got)
					return
				}
				require.Len(t, got, 1)
				assert.Equal(t, "types[type/x/N].Constraints", got[0].Path)
				assert.Contains(t, got[0].Message, strings.Fields(kind.name)[0])
			})
		}
	}
}
