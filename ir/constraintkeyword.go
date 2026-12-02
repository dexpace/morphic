// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"iter"
	"strconv"
)

// ConstraintKeyword is one keyword [Constraints] holds, named by its IR JSON
// member, in the fixed order an intersection and its reports try them. Its
// zero value names none. UniqueItems is none: it has no absent state, and an
// intersection holds it wherever either side does.
type ConstraintKeyword uint8

// The keywords of [Constraints], in the order an intersection tries them.
const (
	// ConstraintKeywordMin is Constraints.Min.
	ConstraintKeywordMin ConstraintKeyword = iota + 1
	// ConstraintKeywordExclusiveMin is Constraints.ExclusiveMin.
	ConstraintKeywordExclusiveMin
	// ConstraintKeywordMax is Constraints.Max.
	ConstraintKeywordMax
	// ConstraintKeywordExclusiveMax is Constraints.ExclusiveMax.
	ConstraintKeywordExclusiveMax
	// ConstraintKeywordMultipleOf is Constraints.MultipleOf.
	ConstraintKeywordMultipleOf
	// ConstraintKeywordPrecision is Constraints.Precision.
	ConstraintKeywordPrecision
	// ConstraintKeywordScale is Constraints.Scale.
	ConstraintKeywordScale
	// ConstraintKeywordMinLength is Constraints.MinLength.
	ConstraintKeywordMinLength
	// ConstraintKeywordMaxLength is Constraints.MaxLength.
	ConstraintKeywordMaxLength
	// ConstraintKeywordMinItems is Constraints.MinItems.
	ConstraintKeywordMinItems
	// ConstraintKeywordMaxItems is Constraints.MaxItems.
	ConstraintKeywordMaxItems
	// ConstraintKeywordMinProperties is Constraints.MinProperties.
	ConstraintKeywordMinProperties
	// ConstraintKeywordMaxProperties is Constraints.MaxProperties.
	ConstraintKeywordMaxProperties
	// ConstraintKeywordPattern is Constraints.Pattern.
	ConstraintKeywordPattern
	// ConstraintKeywordPatternMessage is Constraints.PatternMessage.
	ConstraintKeywordPatternMessage
)

// ConstraintKeywords yields every [ConstraintKeyword] once, in their fixed
// order: ConstraintKeywordMin first, ConstraintKeywordPatternMessage last.
func ConstraintKeywords() iter.Seq[ConstraintKeyword] {
	return func(yield func(ConstraintKeyword) bool) {
		for keyword := ConstraintKeywordMin; keyword <= ConstraintKeywordPatternMessage; keyword++ {
			if !yield(keyword) {
				return
			}
		}
	}
}

// String is the IR JSON member of the [Constraints] field keyword names, as
// min or patternMessage, and ConstraintKeyword(n) for a value n no constant
// names.
func (keyword ConstraintKeyword) String() string {
	switch keyword {
	case ConstraintKeywordMin:
		return "min"
	case ConstraintKeywordExclusiveMin:
		return "exclusiveMin"
	case ConstraintKeywordMax:
		return "max"
	case ConstraintKeywordExclusiveMax:
		return "exclusiveMax"
	case ConstraintKeywordMultipleOf:
		return "multipleOf"
	case ConstraintKeywordPrecision:
		return "precision"
	case ConstraintKeywordScale:
		return "scale"
	case ConstraintKeywordMinLength:
		return "minLength"
	case ConstraintKeywordMaxLength:
		return "maxLength"
	case ConstraintKeywordMinItems:
		return "minItems"
	case ConstraintKeywordMaxItems:
		return "maxItems"
	case ConstraintKeywordMinProperties:
		return "minProperties"
	case ConstraintKeywordMaxProperties:
		return "maxProperties"
	case ConstraintKeywordPattern:
		return "pattern"
	case ConstraintKeywordPatternMessage:
		return "patternMessage"
	default:
		return "ConstraintKeyword(" + strconv.Itoa(int(keyword)) + ")"
	}
}

// keywordSlot is where a [Constraints] stores one keyword, exactly one of a
// number's, a count's or a text's, and how two values of it intersect: a
// number or a count by its function, which returns the value saying what both
// say and false where no one value does, and a text only where both are one.
type keywordSlot struct {
	number             **BigVal
	count              **int64
	text               *string
	numberIntersection func(x, y *BigVal) (*BigVal, bool)
	countIntersection  func(x, y *int64) (*int64, bool)
}

// slotOf returns where constraints stores keyword. A value no constant names
// has no slot, so it is set nowhere and clearing it clears nothing.
func (constraints *Constraints) slotOf(keyword ConstraintKeyword) keywordSlot {
	switch keyword {
	case ConstraintKeywordMin:
		return keywordSlot{number: &constraints.Min, numberIntersection: largerNumber}
	case ConstraintKeywordExclusiveMin:
		return keywordSlot{number: &constraints.ExclusiveMin, numberIntersection: largerNumber}
	case ConstraintKeywordMax:
		return keywordSlot{number: &constraints.Max, numberIntersection: smallerNumber}
	case ConstraintKeywordExclusiveMax:
		return keywordSlot{number: &constraints.ExclusiveMax, numberIntersection: smallerNumber}
	case ConstraintKeywordMultipleOf:
		return keywordSlot{number: &constraints.MultipleOf, numberIntersection: commonStep}
	case ConstraintKeywordPrecision:
		return keywordSlot{count: &constraints.Precision, countIntersection: equalCount}
	case ConstraintKeywordScale:
		return keywordSlot{count: &constraints.Scale, countIntersection: equalCount}
	case ConstraintKeywordMinLength:
		return keywordSlot{count: &constraints.MinLength, countIntersection: largerCount}
	case ConstraintKeywordMaxLength:
		return keywordSlot{count: &constraints.MaxLength, countIntersection: smallerCount}
	case ConstraintKeywordMinItems:
		return keywordSlot{count: &constraints.MinItems, countIntersection: largerCount}
	case ConstraintKeywordMaxItems:
		return keywordSlot{count: &constraints.MaxItems, countIntersection: smallerCount}
	case ConstraintKeywordMinProperties:
		return keywordSlot{count: &constraints.MinProperties, countIntersection: largerCount}
	case ConstraintKeywordMaxProperties:
		return keywordSlot{count: &constraints.MaxProperties, countIntersection: smallerCount}
	case ConstraintKeywordPattern:
		return keywordSlot{text: &constraints.Pattern}
	case ConstraintKeywordPatternMessage:
		return keywordSlot{text: &constraints.PatternMessage}
	default:
		return keywordSlot{}
	}
}

// holdsValue reports whether the slot holds a value.
func (slot keywordSlot) holdsValue() bool {
	switch {
	case slot.number != nil:
		return *slot.number != nil
	case slot.count != nil:
		return *slot.count != nil
	case slot.text != nil:
		return *slot.text != ""
	default:
		return false
	}
}

// clear removes the slot's value.
func (slot keywordSlot) clear() {
	switch {
	case slot.number != nil:
		*slot.number = nil
	case slot.count != nil:
		*slot.count = nil
	case slot.text != nil:
		*slot.text = ""
	}
}

// SetsKeyword reports whether constraints sets keyword. A nil set sets none.
func (constraints *Constraints) SetsKeyword(keyword ConstraintKeyword) bool {
	return constraints != nil && constraints.slotOf(keyword).holdsValue()
}

// KeywordText returns the value constraints sets keyword to as written, a
// count in decimal, "" where it sets none, and whether keyword holds a text
// rather than a number or a count. A nil set sets none.
func (constraints *Constraints) KeywordText(keyword ConstraintKeyword) (written string, isText bool) {
	if constraints == nil {
		constraints = &Constraints{}
	}
	slot := constraints.slotOf(keyword)
	switch {
	case slot.text != nil:
		return *slot.text, true
	case !slot.holdsValue():
		return "", false
	case slot.number != nil:
		return string(**slot.number), false
	default:
		return strconv.FormatInt(**slot.count, 10), false
	}
}

// SameKeywordValue reports whether a and b say one thing of keyword: neither
// sets it, or both set one value, one magnitude spelled two ways (10, 1e1)
// included. A literal no Decimal holds is the same as another only by its
// text. A nil set sets nothing.
func SameKeywordValue(a, b *Constraints, keyword ConstraintKeyword) bool {
	aSets, bSets := a.SetsKeyword(keyword), b.SetsKeyword(keyword)
	if !aSets || !bSets {
		return aSets == bSets
	}
	x, y := a.slotOf(keyword), b.slotOf(keyword)
	switch {
	case x.number != nil:
		order, ordered := compareNumbers(**x.number, **y.number)
		return ordered && order == 0
	case x.count != nil:
		return **x.count == **y.count
	default:
		return *x.text == *y.text
	}
}

// WithoutKeywords is a new value: constraints less each of keywords, nil for a
// nil set. It writes nothing to constraints.
func (constraints *Constraints) WithoutKeywords(keywords ...ConstraintKeyword) *Constraints {
	out := constraints.copied()
	if out == nil {
		return nil
	}
	for _, keyword := range keywords {
		out.slotOf(keyword).clear()
	}
	return out
}

// copied returns a copy of constraints sharing no pointer with it, nil for a
// nil set.
func (constraints *Constraints) copied() *Constraints {
	if constraints == nil {
		return nil
	}
	out := *constraints
	for keyword := range ConstraintKeywords() {
		slot := out.slotOf(keyword)
		switch {
		case slot.number != nil && *slot.number != nil:
			number := **slot.number
			*slot.number = &number
		case slot.count != nil && *slot.count != nil:
			count := **slot.count
			*slot.count = &count
		}
	}
	return &out
}

// holdsNothing reports whether constraints sets no keyword and no UniqueItems.
func (constraints *Constraints) holdsNothing() bool {
	if constraints == nil {
		return true
	}
	for keyword := range ConstraintKeywords() {
		if constraints.SetsKeyword(keyword) {
			return false
		}
	}
	return !constraints.UniqueItems
}

// compareNumbers orders a and b by magnitude, and returns false where either is
// a literal no Decimal holds, unless they are one text. Reading such a literal
// as zero would intersect two bounds into one the source never wrote.
func compareNumbers(a, b BigVal) (int, bool) {
	if a == b {
		return 0, true
	}
	x, errX := a.Decimal()
	y, errY := b.Decimal()
	if errX != nil || errY != nil {
		return 0, false
	}
	return x.Cmp(y), true
}
