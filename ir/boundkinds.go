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
	textValueKinds = []ValueKind{ValueString, ValueSymbol, ValueBytes}
)

// keywordValueKinds is the one table of the kinds of value each keyword of
// [Constraints] bounds (docs/ir/constraints.md#constraints): a numeric bound a
// number, a length and a pattern a string, a symbol and bytes, an item count a
// list and a member count an object. A value of any other kind it admits, as
// JSON Schema's keywords do. A keyword with no row bounds none.
var keywordValueKinds = map[ConstraintKeyword][]ValueKind{
	ConstraintKeywordMin:            numberValueKinds,
	ConstraintKeywordExclusiveMin:   numberValueKinds,
	ConstraintKeywordMax:            numberValueKinds,
	ConstraintKeywordExclusiveMax:   numberValueKinds,
	ConstraintKeywordMultipleOf:     numberValueKinds,
	ConstraintKeywordPrecision:      numberValueKinds,
	ConstraintKeywordScale:          numberValueKinds,
	ConstraintKeywordMinLength:      textValueKinds,
	ConstraintKeywordMaxLength:      textValueKinds,
	ConstraintKeywordPattern:        textValueKinds,
	ConstraintKeywordPatternMessage: textValueKinds,
	ConstraintKeywordMinItems:       {ValueList},
	ConstraintKeywordMaxItems:       {ValueList},
	ConstraintKeywordMinProperties:  {ValueObject},
	ConstraintKeywordMaxProperties:  {ValueObject},
}

// Binds reports whether keyword bounds a value of kind. A [Constraints]
// UniqueItems is no keyword, and a list's alone.
func (keyword ConstraintKeyword) Binds(kind ValueKind) bool {
	return slices.Contains(keywordValueKinds[keyword], kind)
}
