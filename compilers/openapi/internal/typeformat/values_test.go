// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package typeformat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// TestKindsOfValue_ReadsTheKindOfEachValue holds each value to the kind a JSON
// instance of it is. The number rows were each checked against a JSON Schema
// validator's `type: integer` (Python jsonschema, Draft 2020-12): 1.0, 1e2,
// 10e-1 and -0.0 are integers there, and 1.5 and 1e-2 are not.
func TestKindsOfValue_ReadsTheKindOfEachValue(t *testing.T) {
	t.Parallel()
	number := func(text string) ir.Value { return ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral(text)} }
	for _, tc := range []struct {
		name  string
		value ir.Value
		kinds typeformat.JSONInstanceKinds
		ok    bool
	}{
		{"null", ir.Value{Kind: ir.ValueNull}, typeformat.InstanceNull, true},
		{"bool", ir.Value{Kind: ir.ValueBool}, typeformat.InstanceBoolean, true},
		{"string", ir.Value{Kind: ir.ValueString}, typeformat.InstanceString, true},
		{"list", ir.Value{Kind: ir.ValueList}, typeformat.InstanceArray, true},
		{"object", ir.Value{Kind: ir.ValueObject}, typeformat.InstanceObject, true},
		{"whole number", number("3"), typeformat.InstanceInteger, true},
		{"negative zero", number("-0.0"), typeformat.InstanceInteger, true},
		{"whole number with a zero fraction", number("1.0"), typeformat.InstanceInteger, true},
		{"whole number with an exponent", number("1e2"), typeformat.InstanceInteger, true},
		{"whole number with a negative exponent", number("10e-1"), typeformat.InstanceInteger, true},
		{"number with a fraction", number("1.5"), typeformat.InstanceFraction, true},
		{"number with an exponent and a fraction", number("1e-2"), typeformat.InstanceFraction, true},
		{"number no decimal holds", number("one"), typeformat.InstanceFraction, true},
		{"infinity", ir.Value{Kind: ir.ValueInfinity}, typeformat.InstanceFraction, true},
		{"negative infinity", ir.Value{Kind: ir.ValueNegativeInfinity}, typeformat.InstanceFraction, true},
		{"not a number", ir.Value{Kind: ir.ValueNaN}, typeformat.InstanceFraction, true},
		{"bytes", ir.Value{Kind: ir.ValueBytes}, 0, false},
		{"symbol", ir.Value{Kind: ir.ValueSymbol}, 0, false},
		{"reference", ir.Value{Kind: ir.ValueReference}, 0, false},
		{"constructor", ir.Value{Kind: ir.ValueConstructor}, 0, false},
		{"a kind no value holds", ir.Value{Kind: ir.ValueKind("unheard-of")}, 0, false},
	} {
		kinds, ok := typeformat.KindsOfValue(tc.value)
		assert.Equal(t, tc.kinds, kinds, tc.name)
		assert.Equal(t, tc.ok, ok, tc.name)
	}
}
