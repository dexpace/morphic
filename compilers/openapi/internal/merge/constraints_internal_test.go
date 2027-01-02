// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestMerger_MergeConstraintsKeepsBothSidesBounds covers the merge half rather
// than the conflict half: constraints that do not disagree combine.
func TestMerger_MergeConstraintsKeepsBothSidesBounds(t *testing.T) {
	t.Parallel()
	got := Constraints(
		&ir.Constraints{MaxLength: new(int64(10))},
		&ir.Constraints{MinLength: new(int64(2))},
	)
	require.NotNil(t, got)
	require.NotNil(t, got.MaxLength)
	require.NotNil(t, got.MinLength)
	assert.Equal(t, int64(10), *got.MaxLength)
	assert.Equal(t, int64(2), *got.MinLength, "a bound only the second side declares survives the merge")
}

// TestConstraintsConflict_ComparesByMagnitude pins the comparison every
// arbitrary-precision keyword goes through. Equal magnitudes spelled differently
// are one value, so reporting them would invent a disagreement the source never
// wrote. Two numbers that have an order intersect, and a literal no Decimal holds has
// none, so the merge keeps one and reports the other.
func TestConstraintsConflict_ComparesByMagnitude(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b *ir.DecimalLiteral
		want string
	}{
		{name: "only one side bounds", a: new(ir.DecimalLiteral("10"))},
		{name: "neither side bounds"},
		{name: "the same magnitude, spelled differently", a: new(ir.DecimalLiteral("10")), b: new(ir.DecimalLiteral("10.0"))},
		{name: "two numbers have an order", a: new(ir.DecimalLiteral("10")), b: new(ir.DecimalLiteral("20"))},
		{name: "one unreadable literal against itself", a: new(ir.DecimalLiteral("nan")), b: new(ir.DecimalLiteral("nan"))},
		{
			name: "unreadable operands compare exactly", a: new(ir.DecimalLiteral("nan")), b: new(ir.DecimalLiteral("other")),
			want: "conflicting minimum (nan and other)",
		},
		{
			name: "one unreadable operand has no order either", a: new(ir.DecimalLiteral("10")), b: new(ir.DecimalLiteral("nan")),
			want: "conflicting minimum (10 and nan)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, detail, ok := constraintsConflict(&ir.Constraints{Min: tc.a}, &ir.Constraints{Min: tc.b})
			assert.Equal(t, tc.want != "", ok)
			assert.Equal(t, tc.want, detail)
		})
	}
}

// TestSameKeywordValue_SeparatesOneValueFromTwo pins what the allOf
// redeclaration merge asks of ir.SameKeywordValue: one value written two ways
// stays one value at any magnitude, and two values stay two.
//
// The rows past a rational's range carry the test, since math/big will not
// build 1e1000001. A pair outside the decimal grammar is judged by its text
// alone: identical text is one literal, and differing text is never taken into
// one value. Both directions are asserted, so an answer right one way round is
// not mistaken for a comparison.
func TestSameKeywordValue_SeparatesOneValueFromTwo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		a, b    ir.DecimalLiteral
		outside bool // one of the pair is outside the decimal grammar
		want    bool
	}{
		{name: "one literal against itself", a: "1e1000001", b: "1e1000001", want: true},
		{name: "an exponent against the digits it spells", a: "1e2", b: "100", want: true},
		{name: "a digit the exponent moved, past a rational", a: "1e1000001", b: "10e1000000", want: true},
		{name: "a magnitude too small for a rational", a: "1e-1000001", b: "10e-1000002", want: true},
		{name: "zero however it is written", a: "0", b: "-0.0", want: true},
		{name: "one exponent apart, past a rational", a: "1e1000001", b: "1e1000002"},
		{name: "one leading digit apart, past a rational", a: "1e1000001", b: "2e1000001"},
		{name: "a sign apart, past a rational", a: "1e1000001", b: "-1e1000001"},
		{name: "a digit past float64's exact range", a: "9007199254740993", b: "9007199254740992"},
		{name: "one unreadable literal against itself", a: "1p4", b: "1p4", outside: true, want: true},
		{name: "an unreadable literal against one that reads", a: "1p4", b: "16", outside: true},
		{name: "two different unreadable literals", a: "1p4", b: "2p1", outside: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, errA := tc.a.Decimal()
			_, errB := tc.b.Decimal()
			require.Equal(t, tc.outside, errA != nil || errB != nil, "the row says whether a literal is outside the grammar")

			a, b := &ir.Constraints{Min: &tc.a}, &ir.Constraints{Min: &tc.b}
			assert.Equal(t, tc.want, ir.SameKeywordValue(a, b, ir.ConstraintKeywordMin), "%s against %s", tc.a, tc.b)
			assert.Equal(t, tc.want, ir.SameKeywordValue(b, a, ir.ConstraintKeywordMin), "%s against %s", tc.b, tc.a)
		})
	}
}

// TestKeywordName_NamesEachKeywordByTheOneItLowersFrom holds the name a
// report gives each keyword ir.ConstraintKeywords yields to the JSON Schema
// keyword it lowers from, so a keyword ir adds is not reported unnamed, and
// names the zero value, which no keyword is, by its number.
func TestKeywordName_NamesEachKeywordByTheOneItLowersFrom(t *testing.T) {
	t.Parallel()
	var names []string
	for keyword := range ir.ConstraintKeywords() {
		names = append(names, keywordName(keyword))
	}
	assert.Equal(t, []string{
		"minimum", "exclusiveMinimum", "maximum", "exclusiveMaximum", "multipleOf", "precision", "scale",
		"minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties", "pattern", "patternMessage",
	}, names)
	assert.Equal(t, "ConstraintKeyword(0)", ir.ConstraintKeyword(0).String(), "the zero value, which names no keyword")
}

// TestSameConstraints_SaysOneThingOfEveryKeyword pins SameConstraints: two
// sets saying one value of every keyword, two spellings of one number
// included, are the same; a value one sets and the other does not, a
// different value, or a uniqueItems one holds are not, and nil is the same as
// nil alone.
func TestSameConstraints_SaysOneThingOfEveryKeyword(t *testing.T) {
	t.Parallel()
	forty, fortyPointZero, fortyOne := ir.DecimalLiteral("40"), ir.DecimalLiteral("40.0"), ir.DecimalLiteral("41")
	for name, tc := range map[string]struct {
		a, b *ir.Constraints
		same bool
	}{
		"both nil":             {nil, nil, true},
		"one nil":              {&ir.Constraints{}, nil, false},
		"one number, two ways": {&ir.Constraints{Min: &forty}, &ir.Constraints{Min: &fortyPointZero}, true},
		"two numbers":          {&ir.Constraints{Min: &forty}, &ir.Constraints{Min: &fortyOne}, false},
		"set on one side":      {&ir.Constraints{Min: &forty}, &ir.Constraints{}, false},
		"two patterns":         {&ir.Constraints{Pattern: "a"}, &ir.Constraints{Pattern: "b"}, false},
		"uniqueItems on one":   {&ir.Constraints{UniqueItems: true}, &ir.Constraints{}, false},
		"alike":                {&ir.Constraints{MaxLength: new(int64(3)), Pattern: "a"}, &ir.Constraints{MaxLength: new(int64(3)), Pattern: "a"}, true},
	} {
		assert.Equal(t, tc.same, SameConstraints(tc.a, tc.b), name)
	}
}
