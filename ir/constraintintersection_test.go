// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"go/constant"
	"go/types"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// declaredConstraintKeywordsByName returns every ConstraintKeyword constant
// the ir package declares, keyed by its name.
func declaredConstraintKeywordsByName(t *testing.T) map[string]ir.ConstraintKeyword {
	t.Helper()
	keywords := map[string]ir.ConstraintKeyword{}
	for c := range irDecls(t).Objects[*types.Const]() {
		named, isNamed := c.Type().(*types.Named)
		if !c.Exported() || !isNamed || named.Obj().Name() != "ConstraintKeyword" {
			continue
		}
		value, exact := constant.Uint64Val(c.Val())
		require.True(t, exact, "%s is an unsigned constant", c.Name())
		keywords[c.Name()] = ir.ConstraintKeyword(value)
	}
	require.NotEmpty(t, keywords, "the ir sources declare the keywords Constraints holds")
	return keywords
}

// declaredConstraintKeywords returns every ConstraintKeyword the ir package
// declares, in value order, which is the order an intersection tries them.
func declaredConstraintKeywords(t *testing.T) []ir.ConstraintKeyword {
	t.Helper()
	return slices.Sorted(maps.Values(declaredConstraintKeywordsByName(t)))
}

// decimalLiteralOf is text as a DecimalLiteral the test owns.
func decimalLiteralOf(t *testing.T, text string) *ir.DecimalLiteral {
	t.Helper()
	decimalLiteral, err := ir.NewDecimalLiteral(text)
	require.NoError(t, err, "%q is a numeric literal", text)
	return &decimalLiteral
}

// intersectionOf intersects each of constraints into the first, left to right.
func intersectionOf(constraints ...*ir.Constraints) ir.ConstraintIntersection {
	out := ir.ConstraintIntersectionOf(constraints[0])
	for _, next := range constraints[1:] {
		out = out.Intersect(ir.ConstraintIntersectionOf(next))
	}
	return out
}

// assertSameConstraints holds got to want keyword by keyword, a magnitude
// spelled two ways counting as one value, and UniqueItems beside them.
func assertSameConstraints(t *testing.T, keywords []ir.ConstraintKeyword, want, got *ir.Constraints, msg string) {
	t.Helper()
	for _, keyword := range keywords {
		assert.True(t, ir.SameKeywordValue(want, got, keyword), "%s: keyword %d, want %+v, got %+v", msg, keyword, want, got)
	}
	assert.Equal(t, want != nil && want.UniqueItems, got != nil && got.UniqueItems, "%s: uniqueItems", msg)
}

// TestConstraintKeyword_EveryKeywordIsOneAPopulatedSetSets holds the
// declared keywords to the fields Constraints holds: a set with every field
// set sets each, one with none sets none, and the set less every keyword
// keeps UniqueItems alone, which is no keyword since it has no absent state.
func TestConstraintKeyword_EveryKeywordIsOneAPopulatedSetSets(t *testing.T) {
	t.Parallel()
	keywords := declaredConstraintKeywords(t)
	populated := populatedConstraints()

	for _, keyword := range keywords {
		assert.True(t, populated.SetsKeyword(keyword), "keyword %d", keyword)
		assert.False(t, (&ir.Constraints{}).SetsKeyword(keyword), "keyword %d", keyword)
	}

	without := populated.WithoutKeywords(keywords...)
	assert.Equal(t, &ir.Constraints{UniqueItems: true}, without, "every keyword gone, uniqueItems kept")
	assert.Equal(t, populatedConstraints(), populated, "WithoutKeywords returns a new value")
}

// TestConstraintKeywords_YieldsEveryDeclaredKeywordInOrder holds the
// iterator to every ConstraintKeyword the ir sources declare, in value order,
// and the zero value to none of them, so a keyword ir adds is skipped by no
// walk of the keywords, and an unset one is never taken for a keyword.
func TestConstraintKeywords_YieldsEveryDeclaredKeywordInOrder(t *testing.T) {
	t.Parallel()
	declared := declaredConstraintKeywords(t)

	assert.Equal(t, declared, slices.Collect(ir.ConstraintKeywords()))
	assert.NotContains(t, declared, ir.ConstraintKeyword(0), "the zero value names no keyword")
	var first ir.ConstraintKeyword
	for keyword := range ir.ConstraintKeywords() {
		first = keyword
		break
	}
	assert.Equal(t, declared[0], first, "stopping early yields the first keyword")
}

// TestConstraintKeyword_StringIsItsFieldsJSONMember holds each declared
// keyword's String to the IR JSON member of the Constraints field its
// constant names, ConstraintKeywordMin naming Min, and a value no constant
// names to its number.
func TestConstraintKeyword_StringIsItsFieldsJSONMember(t *testing.T) {
	t.Parallel()
	fields := reflect.TypeFor[ir.Constraints]()
	for name, keyword := range declaredConstraintKeywordsByName(t) {
		field, declared := fields.FieldByName(strings.TrimPrefix(name, "ConstraintKeyword"))
		require.True(t, declared, "%s names no field of Constraints", name)
		member, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		assert.Equal(t, member, keyword.String(), name)
	}

	pastTheLast := slices.Max(declaredConstraintKeywords(t)) + 1
	assert.Equal(t, "ConstraintKeyword(0)", ir.ConstraintKeyword(0).String())
	assert.Equal(t, fmt.Sprintf("ConstraintKeyword(%d)", uint8(pastTheLast)), pastTheLast.String())
}

// TestConstraintKeyword_WithoutKeywordsLeavesTheOthers pins that a keyword
// taken out goes alone: the set less pattern keeps its bounds and steps.
func TestConstraintKeyword_WithoutKeywordsLeavesTheOthers(t *testing.T) {
	t.Parallel()
	populated := populatedConstraints()

	without := populated.WithoutKeywords(ir.ConstraintKeywordPattern)

	want := populatedConstraints()
	want.Pattern = ""
	assert.Equal(t, want, without)
	assert.False(t, without.SetsKeyword(ir.ConstraintKeywordPattern))
	assert.True(t, without.SetsKeyword(ir.ConstraintKeywordPatternMessage))
}

// TestSameKeywordValue_ReadsOneMagnitudeSpelledTwoWaysAsOne pins what saying
// one thing of a keyword is: neither set, or one value, 10 and 1e1 included,
// and never a keyword one side sets and the other leaves out.
func TestSameKeywordValue_ReadsOneMagnitudeSpelledTwoWaysAsOne(t *testing.T) {
	t.Parallel()
	ten, tenSpelledAsPower, eleven := decimalLiteralOf(t, "10"), decimalLiteralOf(t, "1e1"), decimalLiteralOf(t, "11")
	for name, tc := range map[string]struct {
		a, b *ir.Constraints
		same bool
	}{
		"neither sets it":         {&ir.Constraints{}, &ir.Constraints{}, true},
		"a nil set says nothing":  {nil, &ir.Constraints{}, true},
		"one value":               {&ir.Constraints{Min: ten}, &ir.Constraints{Min: ten}, true},
		"one magnitude, two ways": {&ir.Constraints{Min: ten}, &ir.Constraints{Min: tenSpelledAsPower}, true},
		"two magnitudes":          {&ir.Constraints{Min: ten}, &ir.Constraints{Min: eleven}, false},
		"one side alone":          {&ir.Constraints{Min: ten}, &ir.Constraints{}, false},
		"another keyword set":     {&ir.Constraints{Max: ten}, &ir.Constraints{}, true},
	} {
		assert.Equal(t, tc.same, ir.SameKeywordValue(tc.a, tc.b, ir.ConstraintKeywordMin), name)
		assert.Equal(t, tc.same, ir.SameKeywordValue(tc.b, tc.a, ir.ConstraintKeywordMin), "%s, swapped", name)
	}
}

// TestConstraintIntersection_IntersectsEachKeywordAsTheFoldDoes pins the
// intersection of two sets: the largest minimum, the smallest maximum, a length
// or count the same way, uniqueItems where either says so, a keyword one side
// sets adopted, and one value of a keyword with no order, with nothing
// conflicting.
func TestConstraintIntersection_IntersectsEachKeywordAsTheFoldDoes(t *testing.T) {
	t.Parallel()
	keywords := declaredConstraintKeywords(t)
	a := &ir.Constraints{
		Min: decimalLiteralOf(t, "1"), ExclusiveMax: decimalLiteralOf(t, "100"), MinLength: new(int64(2)), MaxItems: new(int64(9)),
		Pattern: "^a", Precision: new(int64(5)), MinProperties: new(int64(1)),
	}
	b := &ir.Constraints{
		Min: decimalLiteralOf(t, "3"), Max: decimalLiteralOf(t, "50"), ExclusiveMax: decimalLiteralOf(t, "70"), MinLength: new(int64(1)),
		MaxItems: new(int64(4)), Pattern: "^a", Precision: new(int64(5)), UniqueItems: true, MaxProperties: new(int64(8)),
	}
	want := &ir.Constraints{
		Min: decimalLiteralOf(t, "3"), Max: decimalLiteralOf(t, "50"), ExclusiveMax: decimalLiteralOf(t, "70"), MinLength: new(int64(2)),
		MaxItems: new(int64(4)), Pattern: "^a", Precision: new(int64(5)), UniqueItems: true,
		MinProperties: new(int64(1)), MaxProperties: new(int64(8)),
	}

	for name, intersected := range map[string]ir.ConstraintIntersection{
		"a then b": intersectionOf(a, b),
		"b then a": intersectionOf(b, a),
	} {
		assert.Empty(t, intersected.ConflictingKeywords(), name)
		assertSameConstraints(t, keywords, want, intersected.ConstraintsPreferringReceiver(), name)
	}
}

// TestConstraintIntersection_ANilSetSaysNothing pins the intersection of one
// and of none: nil holds no keyword, so it is the identity, and an
// intersection holding none gives nil.
func TestConstraintIntersection_ANilSetSaysNothing(t *testing.T) {
	t.Parallel()
	keywords := declaredConstraintKeywords(t)
	some := &ir.Constraints{Max: decimalLiteralOf(t, "5"), Pattern: "^p"}

	assert.Nil(t, ir.ConstraintIntersectionOf(nil).ConstraintsPreferringReceiver())
	assert.Empty(t, ir.ConstraintIntersectionOf(nil).ConflictingKeywords())
	assertSameConstraints(t, keywords, some, intersectionOf(nil, some).ConstraintsPreferringReceiver(), "nil, then a set")
	assertSameConstraints(t, keywords, some, intersectionOf(some, nil).ConstraintsPreferringReceiver(), "a set, then nil")
}

// TestConstraintIntersection_KeepsTheReceiversValueOfAConflict pins a keyword
// no one value holds: it is listed, in keyword order, and the set keeps the
// receiver's value, while the keywords that agree still intersect.
func TestConstraintIntersection_KeepsTheReceiversValueOfAConflict(t *testing.T) {
	t.Parallel()
	first := &ir.Constraints{Pattern: "^a", Precision: new(int64(3)), MaxLength: new(int64(9))}
	second := &ir.Constraints{Pattern: "^b", Precision: new(int64(4)), MaxLength: new(int64(5))}

	intersected := intersectionOf(first, second)

	assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPrecision, ir.ConstraintKeywordPattern},
		intersected.ConflictingKeywords(), "in keyword order")
	constraints := intersected.ConstraintsPreferringReceiver()
	require.NotNil(t, constraints)
	assert.Equal(t, "^a", constraints.Pattern, "the receiver's pattern")
	assert.Equal(t, int64(3), *constraints.Precision, "the receiver's precision")
	assert.Equal(t, int64(5), *constraints.MaxLength, "an agreeing keyword intersects")
	assert.Equal(t, "^b", intersectionOf(second, first).ConstraintsPreferringReceiver().Pattern, "swapped, the other receiver's")
}

// TestConstraintIntersection_ConsistentConstraintsLeaveAConflictOut pins what a
// value is held to: the keywords the sets agree on, in either order, a
// conflicting one left out rather than taken at either side's value, and nil
// where every keyword conflicts.
func TestConstraintIntersection_ConsistentConstraintsLeaveAConflictOut(t *testing.T) {
	t.Parallel()
	keywords := declaredConstraintKeywords(t)
	first := &ir.Constraints{Pattern: "^a", Precision: new(int64(3)), MaxLength: new(int64(9))}
	second := &ir.Constraints{Pattern: "^b", Precision: new(int64(4)), MaxLength: new(int64(5))}

	for name, intersected := range map[string]ir.ConstraintIntersection{
		"first then second": intersectionOf(first, second),
		"second then first": intersectionOf(second, first),
	} {
		assertSameConstraints(t, keywords, &ir.Constraints{MaxLength: new(int64(5))}, intersected.ConsistentConstraints(), name)
	}
	assert.Nil(t, intersectionOf(&ir.Constraints{Pattern: "^a"}, &ir.Constraints{Pattern: "^b"}).ConsistentConstraints())
	assertSameConstraints(t, keywords, first, ir.ConstraintIntersectionOf(first).ConsistentConstraints(), "a set alone")
}

// TestConstraintIntersection_AConflictAbsorbs pins that a refused keyword
// stays refused whatever is intersected after, the receiver's value too, and
// that the summary of many distinct patterns lists one keyword, so a chain's
// summary is one bounded value however many it writes.
func TestConstraintIntersection_AConflictAbsorbs(t *testing.T) {
	t.Parallel()
	intersected := intersectionOf(&ir.Constraints{Pattern: "^a"}, &ir.Constraints{Pattern: "^b"})
	for name, next := range map[string]*ir.Constraints{
		"nothing":               nil,
		"the receiver's value":  {Pattern: "^a"},
		"the other value":       {Pattern: "^b"},
		"a third":               {Pattern: "^c"},
		"another keyword alone": {MinLength: new(int64(1))},
	} {
		after := intersected.Intersect(ir.ConstraintIntersectionOf(next))
		assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, after.ConflictingKeywords(), name)
		assert.Equal(t, "^a", after.ConstraintsPreferringReceiver().Pattern, name)
	}

	many := ir.ConstraintIntersectionOf(nil)
	for i := range 200 {
		many = many.Intersect(ir.ConstraintIntersectionOf(&ir.Constraints{Pattern: fmt.Sprintf("^p%d", i)}))
	}
	assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}, many.ConflictingKeywords())
	assert.Equal(t, "^p0", many.ConstraintsPreferringReceiver().Pattern)
}

// TestConstraintIntersection_ModifiesNeitherSide pins that an intersection is
// a value: intersecting reads both sides and writes neither, and the set it
// gives is a copy its caller may change.
func TestConstraintIntersection_ModifiesNeitherSide(t *testing.T) {
	t.Parallel()
	first := &ir.Constraints{Min: decimalLiteralOf(t, "1"), Pattern: "^a", MaxLength: new(int64(9))}
	second := &ir.Constraints{Min: decimalLiteralOf(t, "4"), Pattern: "^b", MaxLength: new(int64(3))}
	left, right := ir.ConstraintIntersectionOf(first), ir.ConstraintIntersectionOf(second)

	intersected := left.Intersect(right)
	given := intersected.ConstraintsPreferringReceiver()
	given.Pattern = "changed"
	*given.MaxLength = 100

	assert.Equal(t, &ir.Constraints{Min: decimalLiteralOf(t, "1"), Pattern: "^a", MaxLength: new(int64(9))}, first)
	assert.Equal(t, &ir.Constraints{Min: decimalLiteralOf(t, "4"), Pattern: "^b", MaxLength: new(int64(3))}, second)
	assert.Equal(t, first, left.ConstraintsPreferringReceiver(), "the receiver holds what it held")
	assert.Equal(t, "^a", intersected.ConstraintsPreferringReceiver().Pattern, "the intersection holds what it held")
	assert.Equal(t, int64(3), *intersected.ConstraintsPreferringReceiver().MaxLength)
	assert.Empty(t, left.ConflictingKeywords(), "the receiver gained no conflict")
}

// intersectionPool is sets drawn on every keyword an intersection reads
// differently: bounds, a magnitude spelled two ways, steps whose common
// multiple neither writes, two patterns, two precisions, uniqueItems, nil.
func intersectionPool(t *testing.T) []*ir.Constraints {
	t.Helper()
	return []*ir.Constraints{
		nil,
		{Min: decimalLiteralOf(t, "1"), MaxLength: new(int64(9))},
		{Min: decimalLiteralOf(t, "1e0"), Max: decimalLiteralOf(t, "5"), UniqueItems: true},
		{MultipleOf: decimalLiteralOf(t, "4"), Pattern: "^a"},
		{MultipleOf: decimalLiteralOf(t, "6"), Precision: new(int64(3))},
		{MultipleOf: decimalLiteralOf(t, "1e1"), Pattern: "^b", MinLength: new(int64(2))},
		{MultipleOf: decimalLiteralOf(t, "0.4"), Precision: new(int64(4)), MaxLength: new(int64(4))},
		{Pattern: "^a", ExclusiveMin: decimalLiteralOf(t, "-2")},
	}
}

// TestConstraintIntersection_IsAssociativeAndCommutativeButForAConflict holds
// the intersection to the laws a range's combination over jumps needs: every
// grouping of three sets gives one result, its conflicting values included, and
// either order of two gives one result but for a conflicting keyword's value.
func TestConstraintIntersection_IsAssociativeAndCommutativeButForAConflict(t *testing.T) {
	t.Parallel()
	keywords := declaredConstraintKeywords(t)
	pool := intersectionPool(t)
	for i, a := range pool {
		for j, b := range pool {
			ab, ba := intersectionOf(a, b), intersectionOf(b, a)
			assert.Equal(t, ab.ConflictingKeywords(), ba.ConflictingKeywords(), "%d∩%d against %d∩%d", i, j, j, i)
			agreeing := slices.DeleteFunc(slices.Clone(keywords), func(keyword ir.ConstraintKeyword) bool {
				return slices.Contains(ab.ConflictingKeywords(), keyword)
			})
			assertSameConstraints(t, agreeing, ab.ConstraintsPreferringReceiver(), ba.ConstraintsPreferringReceiver(), fmt.Sprintf("%d∩%d against %d∩%d", i, j, j, i))
			for k, c := range pool {
				left := ab.Intersect(ir.ConstraintIntersectionOf(c))
				right := ir.ConstraintIntersectionOf(a).Intersect(intersectionOf(b, c))
				at := fmt.Sprintf("(%d∩%d)∩%d against %d∩(%d∩%d)", i, j, k, i, j, k)
				assert.Equal(t, left.ConflictingKeywords(), right.ConflictingKeywords(), at)
				assertSameConstraints(t, keywords, left.ConstraintsPreferringReceiver(), right.ConstraintsPreferringReceiver(), at)
			}
		}
	}
}

// TestConstraintIntersection_ThreeStepsIntersectAlikeInEveryOrderAndGrouping pins
// a step three distinct multipleOf keywords make: their least common multiple,
// which none writes, in each of the six orders and both groupings.
func TestConstraintIntersection_ThreeStepsIntersectAlikeInEveryOrderAndGrouping(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		steps [3]string
		want  string
	}{
		"integers":               {[3]string{"4", "6", "10"}, "60"},
		"fractions and a power":  {[3]string{"0.4", "0.6", "1e1"}, "30"},
		"steps far below a unit": {[3]string{"1e-2000", "3e-2000", "7e-2000"}, "21e-2000"},
	} {
		want := &ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.want)}
		for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			sets := [3]*ir.Constraints{}
			for k, at := range order {
				sets[k] = &ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.steps[at])}
			}
			left := intersectionOf(sets[0], sets[1], sets[2])
			right := ir.ConstraintIntersectionOf(sets[0]).Intersect(intersectionOf(sets[1], sets[2]))
			for grouping, intersected := range map[string]ir.ConstraintIntersection{"left": left, "right": right} {
				at := fmt.Sprintf("%s, order %v, grouped %s", name, order, grouping)
				assert.Empty(t, intersected.ConflictingKeywords(), at)
				assert.True(t, ir.SameKeywordValue(want, intersected.ConstraintsPreferringReceiver(), ir.ConstraintKeywordMultipleOf),
					"%s: %+v", at, intersected.ConstraintsPreferringReceiver())
			}
		}
	}
}

// TestConstraintIntersection_BoundsAStepByItsNumerator pins the step
// intersection's bound: two 600-digit steps, one twice the other, intersect to
// the larger, as do they beside a third dividing it, in every grouping; steps
// whose multiple's numerator in lowest terms passes 1,024 digits are refused,
// 1e2000 beside 3e2000 among them, while 1e2000 written twice is one step.
func TestConstraintIntersection_BoundsAStepByItsNumerator(t *testing.T) {
	t.Parallel()
	ones, twos := strings.Repeat("1", 600), strings.Repeat("2", 600)
	coprimeA := new(big.Int).Exp(big.NewInt(2), big.NewInt(1730), nil).String()
	coprimeB := new(big.Int).Exp(big.NewInt(3), big.NewInt(1100), nil).String()
	require.Greater(t, len(coprimeA)+len(coprimeB), 1025, "their product passes the bound")
	for name, tc := range map[string]struct {
		steps []string
		want  string // "" where the step is refused
	}{
		"one 600-digit step twice another":      {[]string{ones, twos}, twos},
		"the same, the larger first":            {[]string{twos, ones}, twos},
		"the same, beside a step dividing both": {[]string{ones, "3", twos}, twos},
		"the same, grouped the other way":       {[]string{"3", twos, ones}, twos},
		"two steps whose multiple passes":       {[]string{coprimeA, coprimeB}, ""},
		"the same, beside one":                  {[]string{coprimeA, "1", coprimeB}, ""},
		"a step whose numerator passes":         {[]string{"1e2000", "3e2000"}, ""},
		"that step written twice":               {[]string{"1e2000", "1e2000"}, "1e2000"},
		"one numerator digit past the bound":    {[]string{"1e1024", "3e1024"}, ""},
		"a multiple of 1,024 numerator digits":  {[]string{"1e1023", "3e1023"}, "3e1023"},
	} {
		sets := make([]*ir.Constraints, len(tc.steps))
		for i, step := range tc.steps {
			sets[i] = &ir.Constraints{MultipleOf: decimalLiteralOf(t, step)}
		}
		groupings := map[string]ir.ConstraintIntersection{"left": intersectionOf(sets...)}
		if len(sets) == 3 {
			groupings["right"] = ir.ConstraintIntersectionOf(sets[0]).Intersect(intersectionOf(sets[1], sets[2]))
		}
		for grouping, intersected := range groupings {
			at := name + ", grouped " + grouping
			if tc.want == "" {
				assert.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordMultipleOf}, intersected.ConflictingKeywords(), at)
				assert.True(t, ir.SameKeywordValue(sets[0], intersected.ConstraintsPreferringReceiver(), ir.ConstraintKeywordMultipleOf),
					"%s: the receiver's step is chosen", at)
				continue
			}
			assert.Empty(t, intersected.ConflictingKeywords(), at)
			assert.True(t, ir.SameKeywordValue(&ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.want)}, intersected.ConstraintsPreferringReceiver(),
				ir.ConstraintKeywordMultipleOf), at)
		}
	}
}

// intersectSteps is the step two multipleOf keywords intersect to, and whether
// they intersect.
func intersectSteps(t *testing.T, x, y string) (*ir.Constraints, bool) {
	t.Helper()
	intersected := intersectionOf(&ir.Constraints{MultipleOf: decimalLiteralOf(t, x)}, &ir.Constraints{MultipleOf: decimalLiteralOf(t, y)})
	return intersected.ConstraintsPreferringReceiver(), len(intersected.ConflictingKeywords()) == 0
}

// TestConstraintIntersection_IntersectsTwoStepsToTheirCommonMultiple pins the step
// two multipleOf keywords make, in both orders: one step that is a multiple of
// the other, or their least common multiple, at scales far below a unit too;
// and a refusal for a step that is not positive and for one whose numerator in
// lowest terms, or whose multiple's, passes 1,024 digits, a step 10^1000001
// times a digit among them.
func TestConstraintIntersection_IntersectsTwoStepsToTheirCommonMultiple(t *testing.T) {
	t.Parallel()
	threes := func(count int) string { return strings.Repeat("3", count) }
	for _, tc := range []struct {
		name, x, y string
		want       string // "" where the pair is refused
	}{
		{"one step", "3", "3", "3"},
		{"one step spelled two ways", "10", "1e1", "10"},
		{"a multiple of the other", "6", "2", "6"},
		{"a decimal multiple of the other", "0.25", "0.01", "0.25"},
		{"two primes", "3", "5", "15"},
		{"sharing a factor", "4", "6", "12"},
		{"two decimals", "0.4", "0.6", "1.2"},
		{"a decimal beside an integer", "0.4", "3", "6"},
		{"trailing zeros on one side", "30", "4", "60"},
		{"a shift past the cap", "3e100", "7", "21e100"},
		{"a shift past the cap, with powers of two to cover", "3e100", "7168", "21e100"},
		{"far below one", "3e-1000001", "7e-1000002", "21e-1000001"},
		{"at the bottom of the range", "3e-999999999999999999", "7e-999999999999999999", "21e-999999999999999999"},
		{"a multiple of 1,024 digits", threes(1023), "7", "2" + threes(1022) + "1"},
		{"a multiple past 1,024 digits", threes(1024), "7", ""},
		{"a numerator past 1,024 digits", "3e1000001", "7", ""},
		{"far apart on either side of one", "3e1000001", "7e-1000001", ""},
		{"a shift no integer could hold", "3e999999999999999998", "7e-999999999999999999", ""},
		{"a multiple past what a Decimal holds", "9e999999999999999999", "7", ""},
		{"a zero step", "0", "2", ""},
		{"a negative step", "-3", "2", ""},
	} {
		for _, pair := range [][2]string{{tc.x, tc.y}, {tc.y, tc.x}} {
			got, intersects := intersectSteps(t, pair[0], pair[1])
			at := fmt.Sprintf("%s: %.40s and %.40s", tc.name, pair[0], pair[1])
			require.Equal(t, tc.want != "", intersects, at)
			if intersects {
				assert.True(t, ir.SameKeywordValue(&ir.Constraints{MultipleOf: decimalLiteralOf(t, tc.want)}, got,
					ir.ConstraintKeywordMultipleOf), "%s: %+v", at, got.MultipleOf)
			}
		}
	}
}

// TestConstraintIntersection_KeepsAStepItChoseAsWritten pins that a step the
// other divides is the literal a declaration wrote, so only a number no
// declaration wrote is spelled by the intersection.
func TestConstraintIntersection_KeepsAStepItChoseAsWritten(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{{"6.0", "2"}, {"2", "6.0"}} {
		got, intersects := intersectSteps(t, pair[0], pair[1])
		require.True(t, intersects)
		assert.Equal(t, ir.DecimalLiteral("6.0"), *got.MultipleOf)
	}
}

// TestConstraintIntersection_CouplesPatternMessageToPattern pins that a
// disagreeing Pattern never adopts another operand's PatternMessage and drops
// PatternMessage alongside Pattern in ConsistentConstraints.
func TestConstraintIntersection_CouplesPatternMessageToPattern(t *testing.T) {
	t.Parallel()
	patA := &ir.Constraints{Pattern: "^a"}
	patAMsg := &ir.Constraints{Pattern: "^a", PatternMessage: "must start with a"}
	patBMsg := &ir.Constraints{Pattern: "^b", PatternMessage: "must start with b"}
	patCMsg := &ir.Constraints{Pattern: "^c", PatternMessage: "must start with c"}

	ab := intersectionOf(patA, patBMsg)
	assert.Nil(t, ab.ConsistentConstraints(), "disagreeing pattern drops other's patternMessage")
	assert.Equal(t, &ir.Constraints{Pattern: "^a"}, ab.ConstraintsPreferringReceiver(),
		"receiver pattern without message does not adopt other's message")

	ba := intersectionOf(patBMsg, patA)
	assert.Nil(t, ba.ConsistentConstraints(), "disagreeing pattern drops receiver's patternMessage from agreed")
	assert.Equal(t, &ir.Constraints{Pattern: "^b", PatternMessage: "must start with b"}, ba.ConstraintsPreferringReceiver(),
		"receiver pattern keeps its own message")

	sameAdopt := intersectionOf(patA, patAMsg)
	assert.Equal(t, patAMsg, sameAdopt.ConsistentConstraints(), "agreeing pattern adopts patternMessage")
	assert.Equal(t, patAMsg, sameAdopt.ConstraintsPreferringReceiver())

	abc := intersectionOf(patA, patBMsg, patCMsg)
	assert.Nil(t, abc.ConsistentConstraints(), "3-way pattern disagreement leaves no orphaned patternMessage")
	assert.Equal(t, &ir.Constraints{Pattern: "^a"}, abc.ConstraintsPreferringReceiver())
}

// TestConstraintIntersection_PatternMessageDisagreementClearsWhenPatternDisagrees
// pins 3-operand associativity and commutativity of ConsistentConstraints and
// ConflictingKeywords across (Pattern, PatternMessage) combinations, including
// clearing a prior PatternMessage disagreement once Pattern disagrees.
func TestConstraintIntersection_PatternMessageDisagreementClearsWhenPatternDisagrees(t *testing.T) {
	t.Parallel()
	firstMessage := &ir.Constraints{Pattern: "^a$", PatternMessage: "m1"}
	secondMessage := &ir.Constraints{Pattern: "^a$", PatternMessage: "m2"}
	otherPattern := &ir.Constraints{Pattern: "^b$", PatternMessage: "m3"}
	wantDisagree := []ir.ConstraintKeyword{ir.ConstraintKeywordPattern}

	// All 6 permutations and both groupings of (firstMessage, secondMessage,
	// otherPattern) agree on ConsistentConstraints and ConflictingKeywords.
	operands := [3]*ir.Constraints{firstMessage, secondMessage, otherPattern}
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		first, second, third := operands[order[0]], operands[order[1]], operands[order[2]]
		left := intersectionOf(first, second).Intersect(ir.ConstraintIntersectionOf(third))
		right := ir.ConstraintIntersectionOf(first).Intersect(intersectionOf(second, third))
		for grouping, got := range map[string]ir.ConstraintIntersection{"left": left, "right": right} {
			at := fmt.Sprintf("order %v, grouped %s", order, grouping)
			assert.Equal(t, wantDisagree, got.ConflictingKeywords(), at)
			assert.Nil(t, got.ConsistentConstraints(), at)
		}
	}

	// Merging a prior PatternMessage disagreement with a prior Pattern
	// disagreement clears PatternMessage even through nil-constraint identity.
	messageDisagreement := intersectionOf(firstMessage, secondMessage)
	require.Equal(t, []ir.ConstraintKeyword{ir.ConstraintKeywordPatternMessage}, messageDisagreement.ConflictingKeywords())
	patternDisagreement := intersectionOf(&ir.Constraints{Pattern: "^a$"}, otherPattern)
	require.Equal(t, wantDisagree, patternDisagreement.ConflictingKeywords())
	merged := messageDisagreement.Intersect(patternDisagreement)
	assert.Equal(t, wantDisagree, merged.ConflictingKeywords())
	assert.Nil(t, merged.ConsistentConstraints())
	assert.Equal(t, wantDisagree, patternDisagreement.Intersect(ir.ConstraintIntersectionOf(nil)).ConflictingKeywords())
	assert.Equal(t, wantDisagree, ir.ConstraintIntersectionOf(nil).Intersect(patternDisagreement).ConflictingKeywords())

	// Receiver without PatternMessage adopts PatternMessage only while Pattern
	// agrees; ConsistentConstraints and ConflictingKeywords still match across all
	// groupings and orders.
	withoutMessage := &ir.Constraints{Pattern: "^a$"}
	abThenC := intersectionOf(withoutMessage, secondMessage).Intersect(ir.ConstraintIntersectionOf(otherPattern))
	aThenBC := ir.ConstraintIntersectionOf(withoutMessage).Intersect(intersectionOf(secondMessage, otherPattern))
	acThenB := intersectionOf(withoutMessage, otherPattern).Intersect(ir.ConstraintIntersectionOf(secondMessage))
	for label, got := range map[string]ir.ConstraintIntersection{
		"(A∩B)∩C": abThenC,
		"A∩(B∩C)": aThenBC,
		"(A∩C)∩B": acThenB,
	} {
		assert.Equal(t, wantDisagree, got.ConflictingKeywords(), label)
		assert.Nil(t, got.ConsistentConstraints(), label)
	}
	assert.Equal(t, &ir.Constraints{Pattern: "^a$", PatternMessage: "m2"}, abThenC.ConstraintsPreferringReceiver())
	assert.Equal(t, &ir.Constraints{Pattern: "^a$"}, aThenBC.ConstraintsPreferringReceiver())
	assert.Equal(t, &ir.Constraints{Pattern: "^a$"}, acThenB.ConstraintsPreferringReceiver())
}
