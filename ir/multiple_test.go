// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// decimalOf is text as a Decimal the test owns.
func decimalOf(t *testing.T, text string) ir.Decimal {
	t.Helper()
	decimal, err := ir.ParseDecimal(text)
	require.NoError(t, err, "%q is a decimal in range", text)
	return decimal
}

// TestMultipleOfAdmits_JudgesExactly pins the multipleOf judgment a value is held
// to. Each row is one a float division gets wrong, or one where no answer is
// claimed: a decimal step float64 cannot hold, values far apart in scale,
// magnitudes no rational builds, steps whose powers of two and five outrun the
// shift, and a step that is not positive, which divides nothing.
func TestMultipleOfAdmits_JudgesExactly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		value, step string
		want        ir.MatchResult
	}{
		{"an integer multiple", "10", "5", ir.MatchValid},
		{"an integer that is not one", "7", "2", ir.MatchInvalid},
		{"a decimal step float64 cannot hold", "0.3", "0.1", ir.MatchValid},
		{"a last digit finer than the step's", "0.35", "0.1", ir.MatchInvalid},
		{"a fraction against an integral step", "2.5", "2", ir.MatchInvalid},
		{"a fraction against a fractional step", "2.5", "0.5", ir.MatchValid},
		{"zero, a multiple of anything", "0", "3", ir.MatchValid},
		{"a negative multiple", "-6", "3", ir.MatchValid},
		{"a step larger than the value", "2", "5", ir.MatchInvalid},
		{"magnitudes far apart", "1e100", "5", ir.MatchValid},
		{"a step far below the value", "1", "1e-100", ir.MatchValid},
		{"magnitudes past what a rational builds", "1e5000", "2", ir.MatchValid},
		{"a value far above a step it is not a multiple of", "1e1000001", "3", ir.MatchInvalid},
		{"a value at the top of the range", "1e999999999999999999", "2", ir.MatchValid},
		{"a value and step at the bottom of the range", "3e-999999999999999999", "1e-999999999999999999", ir.MatchValid},
		{"a value below its step's lowest digit", "1e-999999999999999999", "1", ir.MatchInvalid},
		{"a power of two the shift covers", "1e3", "8", ir.MatchValid},
		{"a power of two the shift falls short of", "1e2", "8", ir.MatchInvalid},
		{"a coefficient's own powers of two and five", "5e10", "1024", ir.MatchValid},
		{"one power of two short", "5e9", "1024", ir.MatchInvalid},
		{"a shift past the cap", "1e100", "1125899906842624", ir.MatchValid},
		{"a shift under the cap, one power short", "1e49", "1125899906842624", ir.MatchInvalid},
		{"a zero step, which divides nothing", "4", "0", ir.MatchUnknown},
		{"a negative step, which is not positive", "6", "-3", ir.MatchUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ir.MultipleOfAdmits(decimalOf(t, tc.step), decimalOf(t, tc.value)))
		})
	}
}

// TestMultipleOfAdmits_ReadsAtMost1024DigitsBetweenItsLiterals pins the judgment's
// bound: literals of 1,024 significant digits between them are judged, and
// one more answers unknown, a default of 1,024 sevens under a step of 7 among
// them, a multiple the judgment does not read. Each row past the bound has
// another answer without it.
func TestMultipleOfAdmits_ReadsAtMost1024DigitsBetweenItsLiterals(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		value, step string
		want        ir.MatchResult
	}{
		"1,023 sevens and a step of 7":       {strings.Repeat("7", 1023), "7", ir.MatchValid},
		"1,024 sevens and a step of 7":       {strings.Repeat("7", 1024), "7", ir.MatchUnknown},
		"1,016 digits and 8 between them":    {strings.Repeat("6", 1016), strings.Repeat("3", 8), ir.MatchValid},
		"1,017 digits and 8 between them":    {strings.Repeat("6", 1017), strings.Repeat("3", 8), ir.MatchUnknown},
		"1,016 digits and 8, not a multiple": {strings.Repeat("6", 1015) + "7", strings.Repeat("3", 8), ir.MatchInvalid},
		"a long step and a short value":      {"6", strings.Repeat("3", 1024), ir.MatchUnknown},
	} {
		assert.Equal(t, tc.want, ir.MultipleOfAdmits(decimalOf(t, tc.step), decimalOf(t, tc.value)), name)
	}
}
