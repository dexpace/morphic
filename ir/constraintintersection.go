// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// ConstraintIntersection is the intersection of sets of [Constraints]: each
// keyword's intersection where its values agree, and the keywords no one value
// holds, which stay conflicting whatever is intersected after, each keeping
// the receiver's value. It is a value: intersecting writes to neither side,
// and its zero value says nothing. Every reader that intersects two sets of
// bounds does so through it, so the same sets intersect alike in every
// grouping, through an alias chain or written flat.
type ConstraintIntersection struct {
	// constraints holds the keywords intersected so far, nil where none. It is
	// never written through once built, so intersections share its pointers.
	constraints *Constraints
	// conflicting holds the conflictBit of each ConstraintKeyword no one value
	// holds.
	conflicting uint16
}

// The last keyword's conflictBit is a constant, so a keyword past the sixteen
// that conflicting holds fails to compile here rather than losing its bit.
const _ uint16 = 1 << (ConstraintKeywordPatternMessage - ConstraintKeywordMin)

// conflictBit is keyword's bit in a ConstraintIntersection's conflicting: the
// bit of its position in ConstraintKeywords, the first keyword's the lowest.
func conflictBit(keyword ConstraintKeyword) uint16 {
	return uint16(1) << (keyword - ConstraintKeywordMin)
}

// ConstraintIntersectionOf is constraints as an intersection of one; nil says
// nothing. It copies constraints, which a later change to them leaves alone.
func ConstraintIntersectionOf(constraints *Constraints) ConstraintIntersection {
	return ConstraintIntersection{constraints: constraints.copied()}
}

// Intersect is the intersection of intersection and other, modifying neither:
// associative, and commutative but for the value a conflicting keyword keeps,
// which is the receiver's. Two values of a keyword intersect to the largest
// minimum, the smallest maximum, a length or a count the same way, the common
// multiple of two steps (stepMeet), and one value of a keyword with no order;
// uniqueItems holds where either side holds it.
func (intersection ConstraintIntersection) Intersect(other ConstraintIntersection) ConstraintIntersection {
	conflicting := intersection.conflicting | other.conflicting
	switch {
	case other.constraints == nil:
		return ConstraintIntersection{constraints: intersection.constraints, conflicting: conflicting}
	case intersection.constraints == nil:
		return ConstraintIntersection{constraints: other.constraints, conflicting: conflicting}
	}
	met := *intersection.constraints
	for keyword := range ConstraintKeywords() {
		bit := conflictBit(keyword)
		mine, theirs := met.slotOf(keyword), other.constraints.slotOf(keyword)
		switch {
		case !theirs.holdsValue():
		case !mine.holdsValue():
			mine.adopt(theirs)
		case conflicting&bit == 0 && !mine.meet(theirs):
			conflicting |= bit
		}
	}
	met.UniqueItems = met.UniqueItems || other.constraints.UniqueItems
	return ConstraintIntersection{constraints: &met, conflicting: conflicting}
}

// AgreedConstraints is a new value holding every keyword the intersected sets
// agree on, a conflicting one left out, as no one value states it, and nil
// where it holds none: what a value is held to.
func (intersection ConstraintIntersection) AgreedConstraints() *Constraints {
	agreed := intersection.constraints.WithoutKeywords(intersection.ConflictingKeywords()...)
	if agreed.holdsNothing() {
		return nil
	}
	return agreed
}

// ConstraintsKeepingReceiverOnConflict is a new value holding every keyword, a
// conflicting one at the receiver's value, which no other set agrees on, and
// nil where it holds none: what a node keeping the receiver's value of each
// conflicting keyword holds. A value is held to AgreedConstraints instead.
func (intersection ConstraintIntersection) ConstraintsKeepingReceiverOnConflict() *Constraints {
	if intersection.constraints.holdsNothing() {
		return nil
	}
	return intersection.constraints.copied()
}

// ConflictingKeywords is the keywords no one value holds, in ConstraintKeyword
// order, and nil where there are none.
func (intersection ConstraintIntersection) ConflictingKeywords() []ConstraintKeyword {
	var keywords []ConstraintKeyword
	for keyword := range ConstraintKeywords() {
		if intersection.conflicting&conflictBit(keyword) != 0 {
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

// meet writes into the slot the value saying what it and other, both set, say,
// and reports false, leaving its own value, where no one value does.
func (slot keywordSlot) meet(other keywordSlot) bool {
	switch {
	case slot.number != nil:
		met, ok := slot.numberMeet(*slot.number, *other.number)
		*slot.number = met
		return ok
	case slot.count != nil:
		met, ok := slot.countMeet(*slot.count, *other.count)
		*slot.count = met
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

// commonStep returns the step two multipleOf values intersect to (stepMeet),
// and false, with the first, where they intersect to none.
func commonStep(x, y *BigVal) (*BigVal, bool) {
	step, met := stepMeet(*x, *y)
	switch {
	case !met:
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
