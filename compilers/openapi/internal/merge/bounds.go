// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// boundsRelation judges two nodes alike in all but the bounds a and b. The node
// whose bounds say all the other's do is narrower, and two that say one thing
// are the same, as two written alike do without a keyword read. Otherwise
// neither holds the other, and the two intersect, which is the answer too on a
// keyword no one value states.
func boundsRelation(a, b *ir.Constraints) relation {
	if reflect.DeepEqual(a, b) {
		return relSame
	}
	intersected := ir.ConstraintIntersectionOf(a).Intersect(ir.ConstraintIntersectionOf(b))
	if len(intersected.DisagreeingKeywords()) > 0 {
		return relIntersect
	}
	aHolds, bHolds := sameBounds(intersected.AgreedConstraints(), a), sameBounds(intersected.AgreedConstraints(), b)
	switch {
	case aHolds && bHolds:
		return relSame
	case aHolds:
		return firstTypeIsNarrower
	case bHolds:
		return secondTypeIsNarrower
	default:
		return relIntersect
	}
}

// sameBounds reports whether a and b say one thing of every keyword. No
// constraints and empty ones say nothing alike.
func sameBounds(a, b *ir.Constraints) bool {
	var none ir.Constraints
	if a == nil {
		a = &none
	}
	if b == nil {
		b = &none
	}
	if a.UniqueItems != b.UniqueItems {
		return false
	}
	for keyword := range ir.ConstraintKeywords() {
		if !ir.SameKeywordValue(a, b, keyword) {
			return false
		}
	}
	return true
}

// boundsBeyond returns what constraints says that own does not: constraints
// without each keyword own states at the value constraints holds. It writes to
// neither.
func boundsBeyond(constraints, own *ir.Constraints) *ir.Constraints {
	var said []ir.ConstraintKeyword
	for keyword := range ir.ConstraintKeywords() {
		if ir.SameKeywordValue(constraints, own, keyword) {
			said = append(said, keyword)
		}
	}
	beyond := constraints.WithoutKeywords(said...)
	beyond.UniqueItems = constraints.UniqueItems && !own.UniqueItems
	return beyond
}

// boundsOf returns the constraints td's own node holds. A node of any other kind
// than the five the judgment can intersect holds none it reads.
func boundsOf(typeDef ir.TypeDef) *ir.Constraints {
	switch node := typeDef.(type) {
	case *ir.Union:
		return node.Constraints
	case *ir.Scalar:
		return node.Constraints
	case *ir.List:
		return node.Constraints
	case *ir.MapT:
		return node.Constraints
	case *ir.Tuple:
		return node.Constraints
	default:
		return nil
	}
}

// withBounds returns a copy of td holding constraints, and td itself where
// boundsOf reads none of its kind. The copy shares the rest of td, which is
// read and never written: an editor clones a node before changing it.
func withBounds(typeDef ir.TypeDef, constraints *ir.Constraints) ir.TypeDef {
	switch node := typeDef.(type) {
	case *ir.Union:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.Scalar:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.List:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.MapT:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.Tuple:
		own := *node
		own.Constraints = constraints
		return &own
	default:
		return typeDef
	}
}

// intersectConstraints returns what sets say together, each keyword taking the
// value saying what they all do (Constraints), whatever their order; a nil set
// says nothing. A value two sets spell differently takes the spelling of the
// first written (before) of those giving it. A keyword no one value states
// keeps the last set's value, and disagree hears, once the sets are
// intersected, of each earlier set pinning it otherwise: its index, a set the
// value was taken from, the keyword's name, how it differs from that value
// (differenceFromIntersection), and which sets give it
// (intersectionValueGivers). None is written.
func intersectConstraints(sets []*ir.Constraints, before func(i, j declarationIndex) bool,
	disagree func(i, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees func(declarationIndex) bool),
) *ir.Constraints {
	var setBy [ir.ConstraintKeywordPatternMessage + 1]declarationIndex
	var intersected *ir.Constraints
	var conflicts []constraintConflict
	for i, constraints := range slices.Backward(sets) {
		if constraints == nil {
			continue
		}
		if keyword, detail, conflict := constraintsConflict(intersected, constraints); conflict {
			conflicts = append(conflicts, constraintConflict{passedOver: declarationIndex(i), keyword: keyword, detail: detail})
		}
		for keyword := range ir.ConstraintKeywords() {
			if constraints.SetsKeyword(keyword) && !intersected.SetsKeyword(keyword) {
				setBy[keyword] = declarationIndex(i)
			}
		}
		if intersected == nil {
			own := *constraints
			intersected = &own
			continue
		}
		intersected = Constraints(intersected, constraints)
	}
	intersected = spellAsWrittenFirst(intersected, sets, before)
	for _, conflict := range conflicts {
		by, agrees := intersectionValueGivers(sets, conflict.keyword, intersected, conflict.passedOver, setBy[conflict.keyword])
		name := keywordName(conflict.keyword)
		disagree(conflict.passedOver, by, name, differenceFromIntersection(conflict.keyword, intersected, sets[conflict.passedOver], conflict.detail), agrees)
	}
	return intersected
}

// differenceFromIntersection is how lost differs from intersected, what every set says together,
// over keyword, so no order of the sets changes it, or else earlier, how it
// differs from what the sets intersected before it said, should intersected hold lost's value
// though those did not. The intersection is associative, so a value a set conflicts
// with stays one it conflicts with whatever is intersected after, and intersected holds it
// for no keyword the intersection folds.
func differenceFromIntersection(keyword ir.ConstraintKeyword, intersected, passedOver *ir.Constraints, earlier string) string {
	detail := ""
	if slices.Contains(disagreeingKeywords(intersected, passedOver), keyword) {
		detail = keywordDifference(keyword, intersected, passedOver)
	}
	return cmp.Or(detail, earlier)
}

// constraintConflict is a set intersectConstraints intersected pinning a keyword otherwise
// than the sets intersected before it: the set's index, the keyword, and the
// difference.
type constraintConflict struct {
	detail     string
	passedOver declarationIndex
	keyword    ir.ConstraintKeyword
}

// spellAsWrittenFirst returns intersected with each keyword it states spelled as the
// first written (before) of sets giving its value, so no order of the sets
// picks among spellings of one number. A value no set gives, as a common step,
// keeps the spelling the intersection wrote. A nil intersected states nothing. Neither intersected nor
// a set is written.
func spellAsWrittenFirst(intersected *ir.Constraints, sets []*ir.Constraints, before func(i, j declarationIndex) bool) *ir.Constraints {
	if intersected == nil {
		return nil
	}
	for keyword := range ir.ConstraintKeywords() {
		first, found := declarationIndex(0), false
		for j, constraints := range sets {
			if constraints.SetsKeyword(keyword) && ir.SameKeywordValue(constraints, intersected, keyword) && (!found || before(declarationIndex(j), first)) {
				first, found = declarationIndex(j), true
			}
		}
		if found {
			intersected = Constraints(intersected.WithoutKeywords(keyword), onlyKeyword(sets[first], keyword))
		}
	}
	return intersected
}

// onlyKeyword is constraints less every keyword but keyword, and less
// uniqueItems: a new value, nil for a nil set.
func onlyKeyword(constraints *ir.Constraints, keyword ir.ConstraintKeyword) *ir.Constraints {
	var others []ir.ConstraintKeyword
	for other := range ir.ConstraintKeywords() {
		if other != keyword {
			others = append(others, other)
		}
	}
	only := constraints.WithoutKeywords(others...)
	if only != nil {
		only.UniqueItems = false
	}
	return only
}

// intersectionValueGivers is which of sets a conflict of sets[lost] names as giving
// keyword the value intersected, what every set says together, holds: those but
// sets[lost] giving that value, a step it is a multiple of giving another, or,
// where none gives it alone, every set but sets[lost] stating keyword, as
// sets[setter] does. Each is read over every set against what all say, so no
// order of the sets changes which it holds. It returns one of them too.
func intersectionValueGivers(sets []*ir.Constraints, keyword ir.ConstraintKeyword, intersected *ir.Constraints, passedOver, setter declarationIndex) (declarationIndex, func(declarationIndex) bool) {
	states := func(j declarationIndex) bool { return j != passedOver && sets[j].SetsKeyword(keyword) }
	gives := func(j declarationIndex) bool { return states(j) && ir.SameKeywordValue(sets[j], intersected, keyword) }
	for j := range declarationIndex(len(sets)) {
		if gives(j) {
			return j, gives
		}
	}
	return setter, states
}

// nodeBounds returns the constraints on the node ref names.
func nodeBounds(typeJudge typeJudge, ref ir.TypeRef) *ir.Constraints {
	typeDef, ok := typeJudge.resolve(ref.Target)
	if !ok {
		return nil
	}
	return boundsOf(typeDef)
}

// allBounds returns the bounds property holds and those on its type's node
// together.
func allBounds(typeJudge typeJudge, property *ir.Property) *ir.Constraints {
	var all ir.Constraints
	return Constraints(Constraints(&all, property.Constraints), nodeBounds(typeJudge, property.Type))
}
