// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// nestedListValue is an empty list nested depth lists deep.
func nestedListValue(depth int) ir.Value {
	nested := listValueOf()
	for range depth {
		nested = listValueOf(nested)
	}
	return nested
}

// TestCheckConstraints_JudgesEachKeyword pins each constraint keyword at its
// boundary, the last value in and the first out, a keyword that does not apply
// to the value's kind, a pattern by whether the text holds a match, and what ir
// does not read, which answers unknown where it applies.
func TestCheckConstraints_JudgesEachKeyword(t *testing.T) {
	t.Parallel()
	bytes := ir.Value{Kind: ir.ValueBytes, Bytes: []byte("abc")}
	for _, tc := range []struct {
		name        string
		constraints *ir.Constraints
		value       ir.Value
		want        ir.MatchResult
	}{
		{"no constraints", nil, textValue("anything"), ir.MatchValid},
		{"minimum, at it", &ir.Constraints{Min: new(ir.DecimalLiteral("5"))}, numberValue("5.0"), ir.MatchValid},
		{"minimum, below it", &ir.Constraints{Min: new(ir.DecimalLiteral("5"))}, numberValue("4.9"), ir.MatchInvalid},
		{"exclusiveMinimum, at it", &ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))}, numberValue("5"), ir.MatchInvalid},
		{"exclusiveMinimum, above it", &ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))}, numberValue("5.01"), ir.MatchValid},
		{"maximum, at it", &ir.Constraints{Max: new(ir.DecimalLiteral("1e2"))}, numberValue("100"), ir.MatchValid},
		{"maximum, above it", &ir.Constraints{Max: new(ir.DecimalLiteral("1e2"))}, numberValue("100.5"), ir.MatchInvalid},
		{"exclusiveMaximum, at it", &ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("10"))}, numberValue("10"), ir.MatchInvalid},
		{"exclusiveMaximum, below it", &ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("10"))}, numberValue("9"), ir.MatchValid},
		{"a bound outside the grammar", &ir.Constraints{Max: new(ir.DecimalLiteral("1p4"))}, numberValue("1"), ir.MatchUnknown},
		{"multipleOf, a multiple", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("0.1"))}, numberValue("0.3"), ir.MatchValid},
		{"multipleOf, off the step", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("0.1"))}, numberValue("0.35"), ir.MatchInvalid},
		{"multipleOf, a multiple past what a rational builds", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))}, numberValue("1e5000"), ir.MatchValid},
		{"multipleOf, a step far below the value", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("1e-5000"))}, numberValue("1"), ir.MatchValid},
		{"multipleOf, a step outside the grammar", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2p1"))}, numberValue("4"), ir.MatchUnknown},
		{"multipleOf, a value outside the grammar", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))}, numberValue("1p4"), ir.MatchUnknown},
		{"precision, which ir does not read", &ir.Constraints{Precision: new(int64(5))}, numberValue("1"), ir.MatchUnknown},
		{"scale, which ir does not read", &ir.Constraints{Scale: new(int64(2))}, numberValue("1"), ir.MatchUnknown},
		{"a numeric bound on a string", &ir.Constraints{Max: new(ir.DecimalLiteral("1"))}, textValue("hello"), ir.MatchValid},
		{"maxLength in code points, at it", &ir.Constraints{MaxLength: new(int64(3))}, textValue("héé"), ir.MatchValid},
		{"maxLength, past it", &ir.Constraints{MaxLength: new(int64(3))}, textValue("hello"), ir.MatchInvalid},
		{"minLength, short of it", &ir.Constraints{MinLength: new(int64(2))}, textValue("a"), ir.MatchInvalid},
		{"a length on a number", &ir.Constraints{MaxLength: new(int64(1))}, numberValue("12345"), ir.MatchValid},
		{"a pattern the text matches", &ir.Constraints{Pattern: "^a"}, textValue("a"), ir.MatchValid},
		{"a pattern the text does not match", &ir.Constraints{Pattern: "^a"}, textValue("b"), ir.MatchInvalid},
		{"a pattern outside the subset ir reads", &ir.Constraints{Pattern: "^(?=a)"}, textValue("a"), ir.MatchUnknown},
		{"a pattern beside a length the text breaks", &ir.Constraints{Pattern: "^a", MaxLength: new(int64(1))}, textValue("ab"), ir.MatchInvalid},
		{"a pattern on a number", &ir.Constraints{Pattern: "^a"}, numberValue("1"), ir.MatchValid},
		{"maxLength on bytes", &ir.Constraints{MaxLength: new(int64(2))}, bytes, ir.MatchInvalid},
		{"maxLength on a symbol, past it", &ir.Constraints{MaxLength: new(int64(2))}, ir.Value{Kind: ir.ValueSymbol, String: "abc"}, ir.MatchInvalid},
		{"a pattern a symbol matches", &ir.Constraints{Pattern: "^a"}, ir.Value{Kind: ir.ValueSymbol, String: "abc"}, ir.MatchValid},
		{"a pattern a symbol does not match", &ir.Constraints{Pattern: "^b"}, ir.Value{Kind: ir.ValueSymbol, String: "abc"}, ir.MatchInvalid},
		{"maxItems, at it", &ir.Constraints{MaxItems: new(int64(2))}, listValueOf(numberValue("1"), numberValue("2")), ir.MatchValid},
		{"maxItems, past it", &ir.Constraints{MaxItems: new(int64(2))}, listValueOf(numberValue("1"), numberValue("2"), numberValue("3")), ir.MatchInvalid},
		{"minItems, short of it", &ir.Constraints{MinItems: new(int64(1))}, listValueOf(), ir.MatchInvalid},
		{"uniqueItems, distinct", &ir.Constraints{UniqueItems: true}, listValueOf(numberValue("1"), textValue("1"), nullValue()), ir.MatchValid},
		{"uniqueItems, one number spelled twice", &ir.Constraints{UniqueItems: true}, listValueOf(numberValue("1"), numberValue("1.0")), ir.MatchInvalid},
		{"uniqueItems, one object in two member orders", &ir.Constraints{UniqueItems: true},
			listValueOf(objectOf("a", numberValue("1"), "b", boolValue(true)), objectOf("b", boolValue(true), "a", numberValue("1"))), ir.MatchInvalid},
		{"uniqueItems, two lists", &ir.Constraints{UniqueItems: true}, listValueOf(listValueOf(numberValue("1")), listValueOf(numberValue("2"))), ir.MatchValid},
		{"uniqueItems, a member no JSON text spells", &ir.Constraints{UniqueItems: true}, listValueOf(ir.Value{Kind: ir.ValueSymbol}), ir.MatchUnknown},
		{"uniqueItems, nesting at ir's bound (depth 64)", &ir.Constraints{UniqueItems: true}, listValueOf(nestedListValue(63)), ir.MatchValid},
		{"uniqueItems, nesting one past ir's bound (depth 65)", &ir.Constraints{UniqueItems: true}, listValueOf(nestedListValue(64)), ir.MatchUnknown},
		{"maxProperties, past it", &ir.Constraints{MaxProperties: new(int64(1))}, objectOf("a", numberValue("1"), "b", numberValue("2")), ir.MatchInvalid},
		{"minProperties, at it", &ir.Constraints{MinProperties: new(int64(1))}, objectOf("a", numberValue("1")), ir.MatchValid},
		{"a count on a bool", &ir.Constraints{MaxItems: new(int64(0))}, boolValue(false), ir.MatchValid},
		{"a value of no kind ir declares, which no keyword binds", &ir.Constraints{MaxLength: new(int64(0))}, ir.Value{Kind: "unknown"}, ir.MatchValid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ir.CheckConstraints(tc.constraints, tc.value))
		})
	}
}

// TestCheckConstraints_JudgesAnInfinityOrNaNByTheNumericKeywords pins the
// non-finite values against each numeric keyword: an infinity lies past every
// limit on its side, so it passes each bound below it and fails each above,
// NaN is ordered against no limit, so it fails every bound, and neither is a
// multiple of a step. NaN under no numeric keyword is admitted, a precision or
// a scale leaves a valid answer unknown, and a bound no Decimal reads is unknown.
func TestCheckConstraints_JudgesAnInfinityOrNaNByTheNumericKeywords(t *testing.T) {
	t.Parallel()
	infinity, negativeInfinity, nan := ir.Value{Kind: ir.ValueInfinity}, ir.Value{Kind: ir.ValueNegativeInfinity}, ir.Value{Kind: ir.ValueNaN}
	minimum, exclusiveMinimum := &ir.Constraints{Min: new(ir.DecimalLiteral("-1e300"))}, &ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("-1e300"))}
	maximum, exclusiveMaximum := &ir.Constraints{Max: new(ir.DecimalLiteral("1e300"))}, &ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("1e300"))}
	step := &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("1e-300"))}
	for _, tc := range []struct {
		name        string
		constraints *ir.Constraints
		value       ir.Value
		want        ir.MatchResult
	}{
		{"an infinity, above a minimum", minimum, infinity, ir.MatchValid},
		{"an infinity, above an exclusive minimum", exclusiveMinimum, infinity, ir.MatchValid},
		{"an infinity, past a maximum", maximum, infinity, ir.MatchInvalid},
		{"an infinity, past an exclusive maximum", exclusiveMaximum, infinity, ir.MatchInvalid},
		{"an infinity, off a step", step, infinity, ir.MatchInvalid},
		{"a negative infinity, below a minimum", minimum, negativeInfinity, ir.MatchInvalid},
		{"a negative infinity, below an exclusive minimum", exclusiveMinimum, negativeInfinity, ir.MatchInvalid},
		{"a negative infinity, within a maximum", maximum, negativeInfinity, ir.MatchValid},
		{"a negative infinity, within an exclusive maximum", exclusiveMaximum, negativeInfinity, ir.MatchValid},
		{"a negative infinity, off a step", step, negativeInfinity, ir.MatchInvalid},
		{"NaN, against a minimum", minimum, nan, ir.MatchInvalid},
		{"NaN, against an exclusive minimum", exclusiveMinimum, nan, ir.MatchInvalid},
		{"NaN, against a maximum", maximum, nan, ir.MatchInvalid},
		{"NaN, against an exclusive maximum", exclusiveMaximum, nan, ir.MatchInvalid},
		{"NaN, off a step", step, nan, ir.MatchInvalid},
		{"NaN, under no numeric keyword", &ir.Constraints{MaxLength: new(int64(0)), MaxItems: new(int64(0))}, nan, ir.MatchValid},
		{"an infinity, beside a precision ir does not read", &ir.Constraints{Precision: new(int64(5))}, infinity, ir.MatchUnknown},
		{"an infinity, past a maximum beside a scale", &ir.Constraints{Max: new(ir.DecimalLiteral("1")), Scale: new(int64(2))}, infinity, ir.MatchInvalid},
		{"an infinity, against a bound outside the grammar", &ir.Constraints{Max: new(ir.DecimalLiteral("1p4"))}, infinity, ir.MatchUnknown},
		{"NaN, against a step outside the grammar", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2p1"))}, nan, ir.MatchUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ir.CheckConstraints(tc.constraints, tc.value))
		})
	}
}

// TestCanonicalValueSpelling_SpellsOneJSONValueOneWay pins the one spelling
// two values are compared by: a number by its value, an object whatever the
// order of its members, duplicate names among them, a string apart from the
// number it spells, and no spelling for a value JSON does not write, a number
// outside the grammar or nesting past ir's bound.
func TestCanonicalValueSpelling_SpellsOneJSONValueOneWay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		value    ir.Value
		spelling string
	}{
		{"a number by its value", numberValue("1500"), "1.5e3"},
		{"another spelling of it", numberValue("15e2"), "1.5e3"},
		{"every zero", numberValue("-0.0"), "0"},
		{"a string apart from the number it spells", textValue("1"), `"1"`},
		{"an object's members by name", objectOf("b", nullValue(), "a", boolValue(true)), `{"a":true,"b":null}`},
		{"duplicate names, whatever their order", objectOf("a", numberValue("2"), "a", numberValue("1")), `{"a":1e0,"a":2e0}`},
		{"a list in its order", listValueOf(numberValue("2"), numberValue("1")), "[2e0,1e0]"},
		{"nesting within ir's bound", nestedListValue(2), "[[[]]]"},
	} {
		spelling, ok := ir.CanonicalValueSpelling(tc.value)
		assert.True(t, ok, tc.name)
		assert.Equal(t, tc.spelling, spelling, tc.name)
	}
	atBound, ok := ir.CanonicalValueSpelling(nestedListValue(64))
	assert.True(t, ok, "nesting at depth 64 is spelled")
	assert.Len(t, atBound, 130, "65 brackets each side at depth 64")
	for _, tc := range []struct {
		name  string
		value ir.Value
	}{
		{"a number outside the grammar", numberValue("1p4")},
		{"bytes", ir.Value{Kind: ir.ValueBytes, Bytes: []byte("a")}},
		{"a symbol", ir.Value{Kind: ir.ValueSymbol, String: "a"}},
		{"a non-finite number", ir.Value{Kind: ir.ValueNaN}},
		{"nesting one past ir's bound (depth 65)", nestedListValue(65)},
	} {
		spelling, ok := ir.CanonicalValueSpelling(tc.value)
		assert.False(t, ok, tc.name)
		assert.Empty(t, spelling, tc.name)
	}
}

// TestMatchResult_StringNamesEachAnswer pins the word each answer prints as, and
// the plain number a value no constant names prints with.
func TestMatchResult_StringNamesEachAnswer(t *testing.T) {
	t.Parallel()
	for admission, want := range map[ir.MatchResult]string{
		ir.MatchValid:     "valid",
		ir.MatchInvalid:   "invalid",
		ir.MatchUnknown:   "unknown",
		ir.MatchResult(7): "MatchResult(7)",
	} {
		assert.Equal(t, want, admission.String())
	}
}
