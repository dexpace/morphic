// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestConstraintsUnsatisfiable_ReadsEachKindsEnds holds the one reading of
// bounds that admit no value: a number's ends, the tighter of a bound and its
// exclusive form on each side, crossing or meeting where either is exclusive,
// a bound no Decimal holds passed over; a count's minimum past its maximum for
// text and bytes, lists and objects; and no other kind, an unknown one among
// them, nor a nil set, nor a pair with no integer between, judged.
func TestConstraintsUnsatisfiable_ReadsEachKindsEnds(t *testing.T) {
	t.Parallel()
	big := func(text string) *ir.DecimalLiteral { return new(ir.DecimalLiteral(text)) }
	count := func(count int64) *int64 { return new(count) }
	crossedCounts := &ir.Constraints{MinLength: count(3), MaxLength: count(1), MinItems: count(3), MaxItems: count(1),
		MinProperties: count(3), MaxProperties: count(1)}
	for _, tc := range []struct {
		name        string
		constraints *ir.Constraints
		kind        ir.ValueKind
		want        bool
	}{
		{"a nil set", nil, ir.ValueNumber, false},
		{"a minimum above a maximum", &ir.Constraints{Min: big("5"), Max: big("3")}, ir.ValueNumber, true},
		{"a minimum at a maximum", &ir.Constraints{Min: big("5"), Max: big("5.0")}, ir.ValueNumber, false},
		{"an exclusive maximum at the minimum", &ir.Constraints{Min: big("5"), ExclusiveMax: big("5")}, ir.ValueNumber, true},
		{"an exclusive minimum at the maximum", &ir.Constraints{ExclusiveMin: big("5"), Max: big("5")}, ir.ValueNumber, true},
		{"the tighter of a minimum and an exclusive one", &ir.Constraints{Min: big("1"), ExclusiveMin: big("6"), Max: big("5")}, ir.ValueNumber, true},
		{"an exclusive minimum below the minimum", &ir.Constraints{Min: big("5"), ExclusiveMin: big("1"), Max: big("5")}, ir.ValueNumber, false},
		{"the tighter of a maximum and an exclusive one", &ir.Constraints{Min: big("5"), Max: big("9"), ExclusiveMax: big("5")}, ir.ValueNumber, true},
		{"an exclusive maximum above the maximum", &ir.Constraints{Min: big("5"), Max: big("5"), ExclusiveMax: big("9")}, ir.ValueNumber, false},
		{"one end alone", &ir.Constraints{Min: big("5")}, ir.ValueNumber, false},
		{"an end no Decimal holds", &ir.Constraints{Min: big("five"), Max: big("3")}, ir.ValueNumber, false},
		{"an exclusive pair with no integer between", &ir.Constraints{ExclusiveMin: big("1"), ExclusiveMax: big("2")}, ir.ValueNumber, false},
		{"lengths crossing, of a string", crossedCounts, ir.ValueString, true},
		{"lengths crossing, of bytes", crossedCounts, ir.ValueBytes, true},
		{"lengths crossing, of a symbol", crossedCounts, ir.ValueSymbol, true},
		{"items crossing", crossedCounts, ir.ValueList, true},
		{"members crossing", crossedCounts, ir.ValueObject, true},
		{"lengths meeting", &ir.Constraints{MinLength: count(2), MaxLength: count(2)}, ir.ValueString, false},
		{"a count of another kind", crossedCounts, ir.ValueNumber, false},
		{"a kind no bound applies to", crossedCounts, ir.ValueBool, false},
		{"a kind ir does not declare", crossedCounts, ir.ValueKind("no-such-kind"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ir.ConstraintsUnsatisfiable(tc.constraints, tc.kind))
		})
	}
}
