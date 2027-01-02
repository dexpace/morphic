// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// The kinds of value a group of keywords bounds.
var (
	// numberValueKinds are the values a numeric bound orders: a number, and
	// each infinity and NaN, which the IEEE 754 kinds alone hold.
	numberValueKinds = []ValueKind{ValueNumber, ValueInfinity, ValueNegativeInfinity, ValueNaN}
	// textValueKinds are the values a length or a pattern bounds: a string, a
	// symbol, which is judged as the text it holds, and bytes, whose length
	// counts octets.
	textValueKinds   = []ValueKind{ValueString, ValueSymbol, ValueBytes}
	listValueKinds   = []ValueKind{ValueList}
	objectValueKinds = []ValueKind{ValueObject}
)

// keywordRow is what constraintKeywords holds of one keyword: its IR JSON
// member, and the kinds of value it bounds.
type keywordRow struct {
	member string
	bounds []ValueKind
}

// constraintKeywords is the one table of the keywords of [Constraints]
// (docs/ir/constraints.md#constraints). A value of a kind a keyword does not
// bound it admits, as JSON Schema's keywords do.
var constraintKeywords = map[ConstraintKeyword]keywordRow{
	ConstraintKeywordMin:            {"min", numberValueKinds},
	ConstraintKeywordExclusiveMin:   {"exclusiveMin", numberValueKinds},
	ConstraintKeywordMax:            {"max", numberValueKinds},
	ConstraintKeywordExclusiveMax:   {"exclusiveMax", numberValueKinds},
	ConstraintKeywordMultipleOf:     {"multipleOf", numberValueKinds},
	ConstraintKeywordPrecision:      {"precision", numberValueKinds},
	ConstraintKeywordScale:          {"scale", numberValueKinds},
	ConstraintKeywordMinLength:      {"minLength", textValueKinds},
	ConstraintKeywordMaxLength:      {"maxLength", textValueKinds},
	ConstraintKeywordPattern:        {"pattern", textValueKinds},
	ConstraintKeywordPatternMessage: {"patternMessage", textValueKinds},
	ConstraintKeywordMinItems:       {"minItems", listValueKinds},
	ConstraintKeywordMaxItems:       {"maxItems", listValueKinds},
	ConstraintKeywordMinProperties:  {"minProperties", objectValueKinds},
	ConstraintKeywordMaxProperties:  {"maxProperties", objectValueKinds},
}

// AppliesTo reports whether keyword bounds a value of kind. A [Constraints]
// UniqueItems is no keyword, and a list's alone.
func (keyword ConstraintKeyword) AppliesTo(kind ValueKind) bool {
	return slices.Contains(constraintKeywords[keyword].bounds, kind)
}
