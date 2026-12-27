// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// numberOf is s as a number value.
func numberOf(text string) Value { return Value{Kind: ValueNumber, Number: DecimalLiteral(text)} }

// TestDecimalOf_DeclinesWhatIsNoReadableNumber pins that a value with no number
// to read is declined rather than read as zero: a literal outside the grammar, one
// past the exponent range a DecimalLiteral holds, and a value that is no number at all.
func TestDecimalOf_DeclinesWhatIsNoReadableNumber(t *testing.T) {
	t.Parallel()
	for _, value := range []Value{numberOf("1p4"), numberOf("1e1000000000000000000"), {Kind: ValueString, String: "1"}} {
		_, ok := decimalOf(value)

		assert.False(t, ok, "%v", value)
	}

	decimal, ok := decimalOf(numberOf("1e1000001"))
	assert.True(t, ok)
	assert.Equal(t, int64(1000001), decimal.Exponent())
}

// TestInRange_DeclinesABoundThatReadsAsNoNumber pins the second half of the
// judge: a range whose end is no number admits nothing, where reading it as zero
// would admit everything above it.
func TestInRange_DeclinesABoundThatReadsAsNoNumber(t *testing.T) {
	t.Parallel()
	assert.True(t, inRange(numberOf("5"), "0", "10"))
	assert.False(t, inRange(numberOf("5"), "1p4", "10"), "a low end outside the grammar")
	assert.False(t, inRange(numberOf("5"), "0", "1p4"), "a high end outside the grammar")
	assert.False(t, inRange(numberOf("-1"), "-5", "1p4"), "a high end that would read as zero, above this value")
}
