// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"math/big"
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
}

// TestConstraintIntersection_HoldsUniqueItemsAlone pins what an intersection
// holding no keyword gives: nil for an empty set, which says nothing, and the
// set for one holding uniqueItems alone, which says something.
func TestConstraintIntersection_HoldsUniqueItemsAlone(t *testing.T) {
	t.Parallel()
	assert.Nil(t, ir.ConstraintIntersectionOf(&ir.Constraints{}).Constraints())
	assert.Equal(t, &ir.Constraints{UniqueItems: true},
		intersectionOf(&ir.Constraints{}, &ir.Constraints{UniqueItems: true}).Constraints())
}

// TestConstraintIntersection_RefusesLiteralsNoDecimalHolds pins a bound or a
// step no Decimal reads: two of them meet only where they are one text, and
// otherwise conflict, keeping the receiver's, since reading one as zero would
// meet two bounds into one the source never wrote.
func TestConstraintIntersection_RefusesLiteralsNoDecimalHolds(t *testing.T) {
	t.Parallel()
	unread, other := ir.BigVal("1p4"), ir.BigVal("2")
	for name, tc := range map[string]struct {
		keyword ir.ConstraintKeyword
		set     func(value ir.BigVal) *ir.Constraints
	}{
		"a minimum": {ir.ConstraintKeywordMin, func(value ir.BigVal) *ir.Constraints { return &ir.Constraints{Min: &value} }},
		"a maximum": {ir.ConstraintKeywordMax, func(value ir.BigVal) *ir.Constraints { return &ir.Constraints{Max: &value} }},
		"a step":    {ir.ConstraintKeywordMultipleOf, func(value ir.BigVal) *ir.Constraints { return &ir.Constraints{MultipleOf: &value} }},
	} {
		keyword, set := tc.keyword, tc.set
		assert.Empty(t, intersectionOf(set(unread), set(unread)).ConflictingKeywords(), "%s written twice", name)
		assert.True(t, ir.SameKeywordValue(set(unread), set(unread), keyword), "%s written twice", name)
		assert.False(t, ir.SameKeywordValue(set(unread), set(other), keyword), name)
		for _, pair := range [][2]ir.BigVal{{unread, other}, {other, unread}} {
			met := intersectionOf(set(pair[0]), set(pair[1]))
			assert.Equal(t, []ir.ConstraintKeyword{keyword}, met.ConflictingKeywords(), "%s: %s and %s", name, pair[0], pair[1])
			assert.True(t, ir.SameKeywordValue(set(pair[0]), met.Constraints(), keyword), "%s: the receiver's kept", name)
		}
	}
}

// TestConstraintIntersection_ReadsAStepsNumeratorInLowestTerms pins a step of
// more significant digits than the bound reads: its numerator in lowest terms,
// not its coefficient, is held to 1,024 digits, so a coefficient of 1,049
// digits standing for 2^-1500 meets a unit, as does 2^4000 over 10^1300 to
// 2^2700, and one of 1,026 digits whose numerator keeps them all meets none.
func TestConstraintIntersection_ReadsAStepsNumeratorInLowestTerms(t *testing.T) {
	t.Parallel()
	fivesOverTen := new(big.Int).Exp(big.NewInt(5), big.NewInt(1500), nil).String() + "e-1500"
	twosOverTen := new(big.Int).Exp(big.NewInt(2), big.NewInt(4000), nil).String() + "e-1300"
	twos := new(big.Int).Exp(big.NewInt(2), big.NewInt(2700), nil).String()
	long := "1." + strings.Repeat("0", 1024) + "1"
	require.Greater(t, len(fivesOverTen), 1024+len("e-1500"), "the coefficient passes the bound")
	for name, tc := range map[string]struct {
		x, y, want string // want "" where refused
	}{
		"a power of one half, which a unit is a multiple of": {fivesOverTen, "1", "1"},
		"a power of two over a power of ten it outweighs":    {twosOverTen, "1", twos},
		"a long numerator": {long, "2", ""},
	} {
		got, met := stepMeet(t, tc.x, tc.y)
		require.Equal(t, tc.want != "", met, name)
		if met {
			assert.True(t, ir.SameKeywordValue(&ir.Constraints{MultipleOf: bigValOf(t, tc.want)}, got,
				ir.ConstraintKeywordMultipleOf), name)
		}
	}
}
