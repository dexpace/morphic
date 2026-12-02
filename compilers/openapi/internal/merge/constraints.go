// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"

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
	name := keywordName(keyword)
	first, isText := a.KeywordText(keyword)
	second, _ := b.KeywordText(keyword)
	if isText {
		return fmt.Sprintf("conflicting %s (%q and %q)", name, first, second)
	}
	return fmt.Sprintf("conflicting %s (%s and %s)", name, first, second)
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
	case ir.ConstraintKeywordMultipleOf, ir.ConstraintKeywordPrecision, ir.ConstraintKeywordScale,
		ir.ConstraintKeywordMinLength, ir.ConstraintKeywordMaxLength, ir.ConstraintKeywordMinItems,
		ir.ConstraintKeywordMaxItems, ir.ConstraintKeywordMinProperties, ir.ConstraintKeywordMaxProperties,
		ir.ConstraintKeywordPattern, ir.ConstraintKeywordPatternMessage:
		return keyword.String()
	default:
		return fmt.Sprintf("keyword %d", keyword)
	}
}
