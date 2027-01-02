// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"math/big"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestConstraintKeyword_AnUndeclaredKeywordIsSetByNone pins the keywords a set
// can hold: one ir declares no constant for is set by no set, is the same in
// any two, and taking it out changes nothing, so a caller iterating past the
// last keyword reads nothing.
func TestConstraintKeyword_AnUndeclaredKeywordIsSetByNone(t *testing.T) {
	t.Parallel()
	undeclared := ir.ConstraintKeywordPatternMessage + 1
	populated := populatedConstraints()

	assert.False(t, populated.SetsKeyword(undeclared))
	assert.True(t, ir.SameKeywordValue(populated, &ir.Constraints{}, undeclared))
	assert.Equal(t, populatedConstraints(), populated.WithoutKeywords(undeclared))
	assert.Nil(t, (*ir.Constraints)(nil).WithoutKeywords(ir.ConstraintKeywordMin), "a nil set less a keyword is nil")
	assert.Nil(t, (&ir.Constraints{Min: decimalLiteralOf(t, "1")}).WithoutKeywords(ir.ConstraintKeywordMin), "a set emptied by WithoutKeywords is nil")
	assert.Nil(t, (&ir.Constraints{}).WithoutKeywords(), "an empty set less nothing is nil")
}

// TestConstraintIntersection_HoldsUniqueItemsAlone pins what an intersection
// holding no keyword gives: nil for an empty set, which says nothing, and the
// set for one holding uniqueItems alone, which says something.
func TestConstraintIntersection_HoldsUniqueItemsAlone(t *testing.T) {
	t.Parallel()
	assert.Nil(t, ir.ConstraintIntersectionOf(&ir.Constraints{}).ConstraintsPreferringReceiver())
	assert.Equal(t, &ir.Constraints{UniqueItems: true},
		intersectionOf(&ir.Constraints{}, &ir.Constraints{UniqueItems: true}).ConstraintsPreferringReceiver())
}

// TestConstraintIntersection_RefusesLiteralsNoDecimalHolds pins a bound or a
// step no Decimal reads: two of them intersect only where they are one text,
// and otherwise conflict, keeping the receiver's, since reading one as zero
// would intersect two bounds into one the source never wrote.
func TestConstraintIntersection_RefusesLiteralsNoDecimalHolds(t *testing.T) {
	t.Parallel()
	unread, other := ir.DecimalLiteral("1p4"), ir.DecimalLiteral("2")
	for name, tc := range map[string]struct {
		keyword ir.ConstraintKeyword
		set     func(value ir.DecimalLiteral) *ir.Constraints
	}{
		"a minimum": {ir.ConstraintKeywordMin, func(value ir.DecimalLiteral) *ir.Constraints { return &ir.Constraints{Min: &value} }},
		"a maximum": {ir.ConstraintKeywordMax, func(value ir.DecimalLiteral) *ir.Constraints { return &ir.Constraints{Max: &value} }},
		"a step":    {ir.ConstraintKeywordMultipleOf, func(value ir.DecimalLiteral) *ir.Constraints { return &ir.Constraints{MultipleOf: &value} }},
	} {
		keyword, set := tc.keyword, tc.set
		assert.Empty(t, intersectionOf(set(unread), set(unread)).ConflictingKeywords(), "%s written twice", name)
		assert.True(t, ir.SameKeywordValue(set(unread), set(unread), keyword), "%s written twice", name)
		assert.False(t, ir.SameKeywordValue(set(unread), set(other), keyword), name)
		for _, pair := range [][2]ir.DecimalLiteral{{unread, other}, {other, unread}} {
			intersected := intersectionOf(set(pair[0]), set(pair[1]))
			assert.Equal(t, []ir.ConstraintKeyword{keyword}, intersected.ConflictingKeywords(), "%s: %s and %s", name, pair[0], pair[1])
			assert.True(t, ir.SameKeywordValue(set(pair[0]), intersected.ConstraintsPreferringReceiver(), keyword), "%s: the receiver's is chosen", name)
		}
	}
}

// TestConstraintIntersection_ReadsAStepsNumeratorInLowestTerms pins a step of
// more significant digits than the bound reads: its numerator in lowest terms,
// not its coefficient, is held to 1,024 digits, so a coefficient of 1,049
// digits naming 2^-1500 intersects a unit, as does 2^4000 over 10^1300 to
// 2^2700, a reduced 1,024-digit numerator passes while 1,025 refuses, and one
// of 1,026 digits whose numerator keeps them all intersects none.
func TestConstraintIntersection_ReadsAStepsNumeratorInLowestTerms(t *testing.T) {
	t.Parallel()
	fivesOverTen := new(big.Int).Exp(big.NewInt(5), big.NewInt(1500), nil).String() + "e-1500"
	twosOverTen := new(big.Int).Exp(big.NewInt(2), big.NewInt(4000), nil).String() + "e-1300"
	twos := new(big.Int).Exp(big.NewInt(2), big.NewInt(2700), nil).String()
	long := "1." + strings.Repeat("0", 1024) + "1"
	// 16*(10^1023+3)*10^-4 has 1025 coefficient digits and reduces to 10^1023+3 (1024 digits).
	reduced1024 := "16" + strings.Repeat("0", 1021) + "48e-4"
	// 16*(10^1024+3)*10^-4 has 1026 coefficient digits and reduces to 10^1024+3 (1025 digits).
	reduced1025 := "16" + strings.Repeat("0", 1022) + "48e-4"
	require.Greater(t, len(fivesOverTen), 1024+len("e-1500"), "the coefficient passes the bound")
	for name, tc := range map[string]struct {
		x, y, want string // want "" where refused
	}{
		"a power of one half, which a unit is a multiple of": {fivesOverTen, "1", "1"},
		"a power of two over a power of ten it outweighs":    {twosOverTen, "1", twos},
		"a long numerator": {long, "2", ""},
	} {
		got, intersects := intersectSteps(t, tc.x, tc.y)
		require.Equal(t, tc.want != "", intersects, name)
		if intersects {
			assert.True(t, ir.SameKeywordValue(&ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.want)}, got,
				ir.ConstraintKeywordMultipleOf), name)
		}
	}
	exceeds1024, work1024, err := ir.StepBoundWork(reduced1024)
	require.NoError(t, err)
	assert.False(t, exceeds1024, "reduced 1024-digit numerator is within stepBound")
	assert.Positive(t, work1024, "reduction ran through the loop")
	exceeds1025, work1025, err := ir.StepBoundWork(reduced1025)
	require.NoError(t, err)
	assert.True(t, exceeds1025, "reduced 1025-digit numerator exceeds stepBound")
	assert.Positive(t, work1025, "reduction ran through the loop")
}

// TestConstraintIntersection_RefusesALongCoefficientInBoundedWork pins the work
// a step intersection reads, counted in coefficient digits made integers and
// divisions by five: a step far below a unit spelled in one digit intersects
// another reading nothing; a coefficient of 100,000 digits is refused unread;
// and 2^-5000, spelled 5^5000e-5000, carries a power of five past the 4,096th
// and is refused after at most that many divisions, where stripping every five
// the exponent allows costs one division per unit of it; 5^-5000, spelled
// 2^5000e-5000, is refused as a power of two past it.
func TestConstraintIntersection_RefusesALongCoefficientInBoundedWork(t *testing.T) {
	t.Parallel()
	const mostWork = 4096 + 4097 // a coefficient at the bound and one division past the power's
	fivesOverTen := new(big.Int).Exp(big.NewInt(5), big.NewInt(5000), nil).String() + "e-5000"
	twosOverTen := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil).String() + "e-5000"
	for name, tc := range map[string]struct {
		step, beside string
		refused      bool
	}{
		"a step far below a unit, in one digit": {step: "1e-1000000", beside: "3"},
		"a coefficient of 100,000 digits":       {step: "0." + strings.Repeat("1", 100_000), refused: true, beside: "3"},
		"a power of five past the bound":        {step: fivesOverTen, refused: true, beside: "1"},
		"a power of two past the bound":         {step: twosOverTen, refused: true, beside: "1"},
	} {
		refused, work, err := ir.StepBoundWork(tc.step)
		require.NoError(t, err, name)
		assert.Equal(t, tc.refused, refused, name)
		assert.LessOrEqual(t, work, mostWork, "%s: the work a refusal reads", name)
		_, intersects := intersectSteps(t, tc.step, tc.beside)
		assert.Equal(t, !tc.refused, intersects, "%s: whether it intersects %s", name, tc.beside)
	}
}

// TestConstraintIntersection_StepBoundExactStrippedExponentBoundaries pins both
// sides of maxStrippedExponent (4096 vs 4097) for stripped factors of two and
// five using (odd * 2^N) * 10^-N and (odd * 5^N) * 10^-N whose coefficients
// exceed maxMultipleDigits (1024) while remaining within maxStepCoefficientDigits
// (4096).
func TestConstraintIntersection_StepBoundExactStrippedExponentBoundaries(t *testing.T) {
	t.Parallel()
	const bound = 4096
	scaledStep := func(odd, base, power, scale int64) string {
		coefficient := new(big.Int).Exp(big.NewInt(base), big.NewInt(power), nil)
		coefficient.Mul(coefficient, big.NewInt(odd))
		digits := coefficient.String()
		require.Greater(t, len(digits), 1024, "coefficient must exceed maxMultipleDigits")
		require.LessOrEqual(t, len(digits), 4096, "coefficient must fit within maxStepCoefficientDigits")
		return digits + "e-" + strconv.FormatInt(scale, 10)
	}
	for name, tc := range map[string]struct {
		step    string
		beside  string
		refused bool
	}{
		"twos at exact bound":         {step: scaledStep(3, 2, bound, bound), beside: "3", refused: false},
		"twos one past bound":         {step: scaledStep(3, 2, bound+1, bound+1), beside: "3", refused: true},
		"fives at exact bound":        {step: scaledStep(3, 5, bound, bound), beside: "3", refused: false},
		"fives one past bound":        {step: scaledStep(3, 5, bound+1, bound+1), beside: "3", refused: true},
		"fives at bound, lower scale": {step: scaledStep(3, 5, bound, bound+1), beside: "3", refused: false},
	} {
		refused, work, err := ir.StepBoundWork(tc.step)
		require.NoError(t, err, name)
		assert.Equal(t, tc.refused, refused, name)
		assert.Positive(t, work, "%s: stripping loop ran", name)
		got, intersects := intersectSteps(t, tc.step, tc.beside)
		assert.Equal(t, !tc.refused, intersects, "%s: intersection answer", name)
		if intersects {
			assert.True(t, ir.SameKeywordValue(&ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.beside)}, got,
				ir.ConstraintKeywordMultipleOf), name)
		}
	}
}
