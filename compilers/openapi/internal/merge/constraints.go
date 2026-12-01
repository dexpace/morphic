// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"iter"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// Constraints returns dst and src met under allOf intersection semantics, as
// ir.ConstraintIntersection meets them: each keyword takes the value that says
// what both sides say, a keyword only one side sets is adopted, a bound both
// set takes the tighter value, and a keyword no one value states keeps dst's.
// A nil side says nothing, so the other is returned as it is; two that meet in
// nothing give an empty set. Neither is written.
func Constraints(dst, src *ir.Constraints) *ir.Constraints {
	if dst == nil {
		return src
	}
	if src == nil {
		return dst
	}
	if met := ir.ConstraintIntersectionOf(dst).Intersect(ir.ConstraintIntersectionOf(src)).ConstraintsKeepingReceiverOnConflict(); met != nil {
		return met
	}
	return &ir.Constraints{}
}

// Same reports whether a and b say one thing of every keyword, two spellings
// of one number being one value (sameBounds); nil is the same as nil alone.
func Same(a, b *ir.Constraints) bool {
	if a == nil || b == nil {
		return a == b
	}
	return sameBounds(a, b)
}

// Meets reports whether one set of constraints says what a and b both do: no
// keyword both pin to values no one value holds (constraintsConflict), so
// Constraints folds them losing nothing.
func Meets(a, b *ir.Constraints) bool {
	return len(conflictingKeywords(a, b)) == 0
}

// conflictingKeywords returns the keywords a and b pin to values no one value
// holds, in ir.ConstraintKeyword order.
func conflictingKeywords(a, b *ir.Constraints) []ir.ConstraintKeyword {
	return ir.ConstraintIntersectionOf(a).Intersect(ir.ConstraintIntersectionOf(b)).ConflictingKeywords()
}

// constraintsConflict reports the first keyword, in ir.ConstraintKeyword
// order, that two constraint sets pin to values no one value holds, and the
// disagreement (keywordDifference). A keyword set on one side only is no
// conflict, and neither is a bound both set, since Constraints takes what
// holds both.
func constraintsConflict(a, b *ir.Constraints) (keyword ir.ConstraintKeyword, detail string, conflict bool) {
	conflicting := conflictingKeywords(a, b)
	if len(conflicting) == 0 {
		return 0, "", false
	}
	return conflicting[0], keywordDifference(conflicting[0], a, b), true
}

// keywordDifference describes two sets pinning keyword to values no one value
// holds, as "conflicting pattern ("a" and "b")": a number or a count as
// written, a text quoted.
func keywordDifference(keyword ir.ConstraintKeyword, a, b *ir.Constraints) string {
	name, x, quoted := keywordValue(a, keyword)
	_, y, _ := keywordValue(b, keyword)
	if quoted {
		return fmt.Sprintf("conflicting %s (%q and %q)", name, x, y)
	}
	return fmt.Sprintf("conflicting %s (%s and %s)", name, x, y)
}

// constraintKeywords yields every keyword ir.Constraints holds, in the order
// an intersection tries them, ir.ConstraintKeywordMin to
// ir.ConstraintKeywordPatternMessage: TestConstraintKeywords_AreEveryKeywordIRDeclares
// holds that range to what ir declares.
func constraintKeywords() iter.Seq[ir.ConstraintKeyword] {
	return func(yield func(ir.ConstraintKeyword) bool) {
		for keyword := ir.ConstraintKeywordMin; keyword <= ir.ConstraintKeywordPatternMessage; keyword++ {
			if !yield(keyword) {
				return
			}
		}
	}
}

// keywordValue returns the name a report gives keyword, the JSON Schema
// keyword it lowers from, and the value constraints sets it to, as written,
// and whether that value is a text a report quotes. An unset keyword's value
// is empty.
func keywordValue(constraints *ir.Constraints, keyword ir.ConstraintKeyword) (name, value string, quoted bool) {
	switch keyword {
	case ir.ConstraintKeywordMin:
		return "minimum", numberText(constraints.Min), false
	case ir.ConstraintKeywordExclusiveMin:
		return "exclusiveMinimum", numberText(constraints.ExclusiveMin), false
	case ir.ConstraintKeywordMax:
		return "maximum", numberText(constraints.Max), false
	case ir.ConstraintKeywordExclusiveMax:
		return "exclusiveMaximum", numberText(constraints.ExclusiveMax), false
	case ir.ConstraintKeywordMultipleOf:
		return "multipleOf", numberText(constraints.MultipleOf), false
	case ir.ConstraintKeywordPrecision:
		return "precision", countText(constraints.Precision), false
	case ir.ConstraintKeywordScale:
		return "scale", countText(constraints.Scale), false
	case ir.ConstraintKeywordMinLength:
		return "minLength", countText(constraints.MinLength), false
	case ir.ConstraintKeywordMaxLength:
		return "maxLength", countText(constraints.MaxLength), false
	case ir.ConstraintKeywordMinItems:
		return "minItems", countText(constraints.MinItems), false
	case ir.ConstraintKeywordMaxItems:
		return "maxItems", countText(constraints.MaxItems), false
	case ir.ConstraintKeywordMinProperties:
		return "minProperties", countText(constraints.MinProperties), false
	case ir.ConstraintKeywordMaxProperties:
		return "maxProperties", countText(constraints.MaxProperties), false
	case ir.ConstraintKeywordPattern:
		return "pattern", constraints.Pattern, true
	case ir.ConstraintKeywordPatternMessage:
		return "patternMessage", constraints.PatternMessage, true
	default:
		return fmt.Sprintf("keyword %d", keyword), "", false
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
