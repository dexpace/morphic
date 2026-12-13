// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// ConstraintIntersection is the intersection of sets of [Constraints]: each
// keyword's intersection where its values agree, and the keywords whose values
// disagree, which stay disagreeing whatever is intersected after and keep the
// receiver's value. Intersecting writes to neither side, and the zero value
// says nothing. Every intersection of bounds goes through it, so the same sets
// intersect alike in every grouping, through an alias chain or written flat.
type ConstraintIntersection struct {
	// constraints holds the keywords intersected so far, nil where none. It is
	// never written through once built, so intersections share its pointers.
	constraints *Constraints
	// disagreeing holds the disagreementBit of each ConstraintKeyword whose
	// values disagree.
	disagreeing uint16
}

// The last keyword's disagreementBit is a constant, so a keyword past the
// sixteen that disagreeing holds fails to compile here rather than losing its
// bit.
const _ uint16 = 1 << (ConstraintKeywordPatternMessage - ConstraintKeywordMin)

// disagreementBit is keyword's bit in a ConstraintIntersection's disagreeing.
func disagreementBit(keyword ConstraintKeyword) uint16 {
	return uint16(1) << (keyword - ConstraintKeywordMin)
}

// ConstraintIntersectionOf is constraints as an intersection of one; nil says
// nothing. It copies constraints, which a later change to them leaves alone.
func ConstraintIntersectionOf(constraints *Constraints) ConstraintIntersection {
	return ConstraintIntersection{constraints: constraints.copied()}
}

// Intersect is the intersection of intersection and other, modifying neither.
// AgreedConstraints and DisagreeingKeywords are associative and commutative.
// ConstraintsKeepingReceiverOnDisagreement keeps the receiver's value for a
// disagreeing keyword and adopts PatternMessage only while Pattern agrees. A
// bound intersects to the tighter of two, a step to their common multiple
// (stepIntersection), and a keyword with no order to one value; uniqueItems
// holds where either side holds it.
func (intersection ConstraintIntersection) Intersect(other ConstraintIntersection) ConstraintIntersection {
	disagreeing := intersection.disagreeing | other.disagreeing
	if disagreeing&disagreementBit(ConstraintKeywordPattern) != 0 {
		disagreeing &^= disagreementBit(ConstraintKeywordPatternMessage)
	}
	switch {
	case other.constraints == nil:
		return ConstraintIntersection{constraints: intersection.constraints, disagreeing: disagreeing}
	case intersection.constraints == nil:
		return ConstraintIntersection{constraints: other.constraints, disagreeing: disagreeing}
	}
	intersected := *intersection.constraints
	for keyword := range ConstraintKeywords() {
		if keyword == ConstraintKeywordPatternMessage && disagreeing&disagreementBit(ConstraintKeywordPattern) != 0 {
			disagreeing &^= disagreementBit(ConstraintKeywordPatternMessage)
			continue
		}
		bit := disagreementBit(keyword)
		mine, theirs := intersected.slotOf(keyword), other.constraints.slotOf(keyword)
		switch {
		case !theirs.holdsValue():
		case !mine.holdsValue():
			mine.adopt(theirs)
		case disagreeing&bit == 0 && !mine.intersectWith(theirs):
			disagreeing |= bit
		}
	}
	intersected.UniqueItems = intersected.UniqueItems || other.constraints.UniqueItems
	return ConstraintIntersection{constraints: &intersected, disagreeing: disagreeing}
}

// AgreedConstraints is a new value holding every keyword the intersected sets
// agree on, a disagreeing one left out, as no one value states it, and nil
// where it holds none: what a value is held to. PatternMessage goes with
// Pattern when Pattern disagrees, because a message without its pattern is
// invalid.
func (intersection ConstraintIntersection) AgreedConstraints() *Constraints {
	omitted := intersection.DisagreeingKeywords()
	if intersection.disagreeing&disagreementBit(ConstraintKeywordPattern) != 0 {
		omitted = append(omitted, ConstraintKeywordPatternMessage)
	}
	return intersection.constraints.WithoutKeywords(omitted...)
}

// ConstraintsKeepingReceiverOnDisagreement is a new value holding every
// keyword, a disagreeing one at the receiver's value, and nil where it holds
// none: what a node keeping the receiver's value holds. A value is held to
// AgreedConstraints instead.
func (intersection ConstraintIntersection) ConstraintsKeepingReceiverOnDisagreement() *Constraints {
	if intersection.constraints.holdsNothing() {
		return nil
	}
	return intersection.constraints.copied()
}

// DisagreeingKeywords is the keywords whose values the intersected sets
// disagree on, which no one value of the keyword states, in ConstraintKeyword
// order, and nil where there are none.
func (intersection ConstraintIntersection) DisagreeingKeywords() []ConstraintKeyword {
	var keywords []ConstraintKeyword
	for keyword := range ConstraintKeywords() {
		if intersection.disagreeing&disagreementBit(keyword) != 0 {
			keywords = append(keywords, keyword)
		}
	}
	return keywords
}

// adopt takes other's value into the unset slot, sharing its pointer, which
// neither writes through.
func (slot keywordSlot) adopt(other keywordSlot) {
	switch {
	case slot.number != nil:
		*slot.number = *other.number
	case slot.count != nil:
		*slot.count = *other.count
	default:
		*slot.text = *other.text
	}
}

// intersectWith writes into the slot the value saying what it and other, both
// set, say, and reports false, leaving its own value, where no one value does.
func (slot keywordSlot) intersectWith(other keywordSlot) bool {
	switch {
	case slot.number != nil:
		intersected, ok := slot.numberIntersection(*slot.number, *other.number)
		*slot.number = intersected
		return ok
	case slot.count != nil:
		intersected, ok := slot.countIntersection(*slot.count, *other.count)
		*slot.count = intersected
		return ok
	default:
		return *slot.text == *other.text
	}
}

// largerNumber returns the larger of two bounds, the first of one number
// written twice, and false, with the first, where they have no order.
func largerNumber(x, y *BigVal) (*BigVal, bool) {
	order, ordered := compareNumbers(*x, *y)
	if ordered && order < 0 {
		return y, true
	}
	return x, ordered
}

// smallerNumber returns the smaller of two bounds, the first of one number
// written twice, and false, with the first, where they have no order.
func smallerNumber(x, y *BigVal) (*BigVal, bool) {
	order, ordered := compareNumbers(*x, *y)
	if ordered && order > 0 {
		return y, true
	}
	return x, ordered
}

// commonStep returns the step two multipleOf values intersect to (stepIntersection),
// and false, with the first, where they intersect to none.
func commonStep(x, y *BigVal) (*BigVal, bool) {
	step, intersected := stepIntersection(*x, *y)
	switch {
	case !intersected:
		return x, false
	case step == *x:
		return x, true
	case step == *y:
		return y, true
	default:
		return &step, true
	}
}

// largerCount returns the larger of two counts.
func largerCount(x, y *int64) (*int64, bool) {
	if *y > *x {
		return y, true
	}
	return x, true
}

// smallerCount returns the smaller of two counts.
func smallerCount(x, y *int64) (*int64, bool) {
	if *y < *x {
		return y, true
	}
	return x, true
}

// equalCount returns the first of two counts of a keyword with no order, and
// whether they are one.
func equalCount(x, y *int64) (*int64, bool) { return x, *x == *y }
