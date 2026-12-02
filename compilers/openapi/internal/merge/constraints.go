// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// Constraints returns dst and src intersected under allOf intersection semantics, as
// ir.ConstraintIntersection intersects them: each keyword takes the value that says
// what both sides say, a keyword only one side sets is adopted, a bound both
// set takes the tighter value, and a keyword no one value states keeps dst's.
// A nil side says nothing, so the other is returned as it is; two that intersect in
// nothing give an empty set. Neither is written.
func Constraints(dst, src *ir.Constraints) *ir.Constraints {
	if dst == nil {
		return src
	}
	if src == nil {
		return dst
	}
	if intersected := ir.ConstraintIntersectionOf(dst).Intersect(ir.ConstraintIntersectionOf(src)).ConstraintsKeepingReceiverOnDisagreement(); intersected != nil {
		return intersected
	}
	return &ir.Constraints{}
}

// SameConstraints reports whether a and b say one thing of every keyword, two
// spellings of one number being one value (sameBounds); nil is the same as nil
// alone.
func SameConstraints(a, b *ir.Constraints) bool {
	if a == nil || b == nil {
		return a == b
	}
	return sameBounds(a, b)
}

// IntersectsWithoutDisagreement reports whether one set of constraints says
// what a and b both do: no keyword both give values no one value of it states
// (constraintsConflict), so Constraints folds them losing nothing.
func IntersectsWithoutDisagreement(a, b *ir.Constraints) bool {
	return len(disagreeingKeywords(a, b)) == 0
}

// disagreeingKeywords returns the keywords a and b give values no one value of
// the keyword states, in ir.ConstraintKeyword order.
func disagreeingKeywords(a, b *ir.Constraints) []ir.ConstraintKeyword {
	return ir.ConstraintIntersectionOf(a).Intersect(ir.ConstraintIntersectionOf(b)).DisagreeingKeywords()
}

// constraintsConflict reports the first keyword, in ir.ConstraintKeyword
// order, that two constraint sets pin to values no one value holds, and the
// disagreement (keywordDifference). A keyword set on one side only is no
// conflict, and neither is a bound both set, since Constraints takes what
// holds both.
func constraintsConflict(a, b *ir.Constraints) (keyword ir.ConstraintKeyword, detail string, conflict bool) {
	conflicting := disagreeingKeywords(a, b)
	if len(conflicting) == 0 {
		return 0, "", false
	}
	return conflicting[0], keywordDifference(conflicting[0], a, b), true
}

// keywordDifference describes two sets pinning keyword to values no one value
// holds, as "conflicting pattern ("a" and "b")": a number or a count as
// written, a text quoted.
func keywordDifference(keyword ir.ConstraintKeyword, a, b *ir.Constraints) string {
	name, first, second := keywordName(keyword), keywordValue(a, keyword), keywordValue(b, keyword)
	if first.quoted {
		return fmt.Sprintf("conflicting %s (%q and %q)", name, first.value, second.value)
	}
	return fmt.Sprintf("conflicting %s (%s and %s)", name, first.value, second.value)
}

// keywordName returns the name a report gives keyword, the JSON Schema
// keyword it lowers from, and "keyword N" for a value no constant names.
func keywordName(keyword ir.ConstraintKeyword) string {
	switch keyword {
	case ir.ConstraintKeywordMin:
		return "minimum"
	case ir.ConstraintKeywordExclusiveMin:
		return "exclusiveMinimum"
	case ir.ConstraintKeywordMax:
		return "maximum"
	case ir.ConstraintKeywordExclusiveMax:
		return "exclusiveMaximum"
	case ir.ConstraintKeywordMultipleOf:
		return "multipleOf"
	case ir.ConstraintKeywordPrecision:
		return "precision"
	case ir.ConstraintKeywordScale:
		return "scale"
	case ir.ConstraintKeywordMinLength:
		return "minLength"
	case ir.ConstraintKeywordMaxLength:
		return "maxLength"
	case ir.ConstraintKeywordMinItems:
		return "minItems"
	case ir.ConstraintKeywordMaxItems:
		return "maxItems"
	case ir.ConstraintKeywordMinProperties:
		return "minProperties"
	case ir.ConstraintKeywordMaxProperties:
		return "maxProperties"
	case ir.ConstraintKeywordPattern:
		return "pattern"
	case ir.ConstraintKeywordPatternMessage:
		return "patternMessage"
	default:
		return fmt.Sprintf("keyword %d", keyword)
	}
}

// writtenKeyword is the value a constraint set gives a keyword, as written, and
// whether a report quotes it: a text is quoted, a number or a count is not.
type writtenKeyword struct {
	value  string
	quoted bool
}

// keywordValue returns the value constraints sets keyword to, as written. An
// unset keyword's value is empty.
func keywordValue(constraints *ir.Constraints, keyword ir.ConstraintKeyword) writtenKeyword {
	switch keyword {
	case ir.ConstraintKeywordMin:
		return writtenKeyword{value: numberText(constraints.Min)}
	case ir.ConstraintKeywordExclusiveMin:
		return writtenKeyword{value: numberText(constraints.ExclusiveMin)}
	case ir.ConstraintKeywordMax:
		return writtenKeyword{value: numberText(constraints.Max)}
	case ir.ConstraintKeywordExclusiveMax:
		return writtenKeyword{value: numberText(constraints.ExclusiveMax)}
	case ir.ConstraintKeywordMultipleOf:
		return writtenKeyword{value: numberText(constraints.MultipleOf)}
	case ir.ConstraintKeywordPrecision:
		return writtenKeyword{value: countText(constraints.Precision)}
	case ir.ConstraintKeywordScale:
		return writtenKeyword{value: countText(constraints.Scale)}
	case ir.ConstraintKeywordMinLength:
		return writtenKeyword{value: countText(constraints.MinLength)}
	case ir.ConstraintKeywordMaxLength:
		return writtenKeyword{value: countText(constraints.MaxLength)}
	case ir.ConstraintKeywordMinItems:
		return writtenKeyword{value: countText(constraints.MinItems)}
	case ir.ConstraintKeywordMaxItems:
		return writtenKeyword{value: countText(constraints.MaxItems)}
	case ir.ConstraintKeywordMinProperties:
		return writtenKeyword{value: countText(constraints.MinProperties)}
	case ir.ConstraintKeywordMaxProperties:
		return writtenKeyword{value: countText(constraints.MaxProperties)}
	case ir.ConstraintKeywordPattern:
		return writtenKeyword{value: constraints.Pattern, quoted: true}
	case ir.ConstraintKeywordPatternMessage:
		return writtenKeyword{value: constraints.PatternMessage, quoted: true}
	default:
		return writtenKeyword{}
	}
}

// numberText is a number as written, empty where unset.
func numberText(number *ir.BigVal) string {
	if number == nil {
		return ""
	}
	return string(*number)
}

// countText is a count as written, empty where unset.
func countText(count *int64) string {
	if count == nil {
		return ""
	}
	return strconv.FormatInt(*count, 10)
}
