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
// neither holds the other, and the two meet, which is the verdict too on a
// keyword no one value states.
func boundsRelation(a, b *ir.Constraints) relation {
	if reflect.DeepEqual(a, b) {
		return relSame
	}
	met := ir.ConstraintIntersectionOf(a).Intersect(ir.ConstraintIntersectionOf(b))
	if len(met.ConflictingKeywords()) > 0 {
		return relMeet
	}
	aHolds, bHolds := sameBounds(met.AgreedConstraints(), a), sameBounds(met.AgreedConstraints(), b)
	switch {
	case aHolds && bHolds:
		return relSame
	case aHolds:
		return firstTypeIsNarrower
	case bHolds:
		return secondTypeIsNarrower
	default:
		return relMeet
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
// than the five the judgment can meet holds none it reads.
func boundsOf(td ir.TypeDef) *ir.Constraints {
	switch n := td.(type) {
	case *ir.Union:
		return n.Constraints
	case *ir.Scalar:
		return n.Constraints
	case *ir.List:
		return n.Constraints
	case *ir.MapT:
		return n.Constraints
	case *ir.Tuple:
		return n.Constraints
	default:
		return nil
	}
}

// withBounds returns a copy of td holding constraints, and td itself where
// boundsOf reads none of its kind. The copy shares the rest of td, which is
// read and never written: an editor clones a node before changing it.
func withBounds(td ir.TypeDef, constraints *ir.Constraints) ir.TypeDef {
	switch n := td.(type) {
	case *ir.Union:
		own := *n
		own.Constraints = constraints
		return &own
	case *ir.Scalar:
		own := *n
		own.Constraints = constraints
		return &own
	case *ir.List:
		own := *n
		own.Constraints = constraints
		return &own
	case *ir.MapT:
		own := *n
		own.Constraints = constraints
		return &own
	case *ir.Tuple:
		own := *n
		own.Constraints = constraints
		return &own
	default:
		return td
	}
}

// meetConstraints returns what sets say together, each keyword taking the value
// saying what they all do (Constraints), whatever their order; a nil set says
// nothing. A value two sets spell differently takes the spelling of the first
// written (before) of those giving it. A keyword no one value states keeps the
// last set's value, and disagree hears, once the sets are met, of each earlier
// set pinning it otherwise: its index, a set the value was kept from, the
// keyword's name, how it differs from that value (keptDifference), and which
// sets give it (keptValueGivers). None is written.
func meetConstraints(sets []*ir.Constraints, before func(i, j int) bool, disagree func(i, kept int, field, detail string, agrees func(j int) bool)) *ir.Constraints {
	var setBy [ir.ConstraintKeywordPatternMessage + 1]int
	var kept *ir.Constraints
	var conflicts []constraintConflict
	for i, constraints := range slices.Backward(sets) {
		if constraints == nil {
			continue
		}
		if keyword, detail, conflict := constraintsConflict(kept, constraints); conflict {
			conflicts = append(conflicts, constraintConflict{lost: i, keyword: keyword, detail: detail})
		}
		for keyword := range ir.ConstraintKeywords() {
			if constraints.SetsKeyword(keyword) && !kept.SetsKeyword(keyword) {
				setBy[keyword] = i
			}
		}
		if kept == nil {
			own := *constraints
			kept = &own
			continue
		}
		kept = Constraints(kept, constraints)
	}
	kept = spellAsWrittenFirst(kept, sets, before)
	for _, conflict := range conflicts {
		by, agrees := keptValueGivers(sets, conflict.keyword, kept, conflict.lost, setBy[conflict.keyword])
		name, _, _ := keywordValue(sets[conflict.lost], conflict.keyword)
		disagree(conflict.lost, by, name, keptDifference(conflict.keyword, kept, sets[conflict.lost], conflict.detail), agrees)
	}
	return kept
}

// keptDifference is how lost differs from met, what every set says together,
// over keyword, so no order of the sets changes it, or else earlier, how it
// differs from what the sets met before it said, should met hold lost's value
// though those did not. The meet is associative, so a value a set conflicts
// with stays one it conflicts with whatever is met after, and met holds it
// for no keyword the meet folds.
func keptDifference(keyword ir.ConstraintKeyword, met, lost *ir.Constraints, earlier string) string {
	detail := ""
	if slices.Contains(conflictingKeywords(met, lost), keyword) {
		detail = keywordDifference(keyword, met, lost)
	}
	return cmp.Or(detail, earlier)
}

// constraintConflict is a set meetConstraints met pinning a keyword otherwise
// than the sets met before it: the set's index, the keyword, and the
// difference.
type constraintConflict struct {
	detail  string
	lost    int
	keyword ir.ConstraintKeyword
}

// spellAsWrittenFirst returns met with each keyword it states spelled as the
// first written (before) of sets giving its value, so no order of the sets
// picks among spellings of one number. A value no set gives, as a common step,
// keeps the spelling the meet wrote. A nil met states nothing. Neither met nor
// a set is written.
func spellAsWrittenFirst(met *ir.Constraints, sets []*ir.Constraints, before func(i, j int) bool) *ir.Constraints {
	if met == nil {
		return nil
	}
	for keyword := range ir.ConstraintKeywords() {
		first, found := 0, false
		for j, constraints := range sets {
			if constraints.SetsKeyword(keyword) && ir.SameKeywordValue(constraints, met, keyword) && (!found || before(j, first)) {
				first, found = j, true
			}
		}
		if found {
			met = Constraints(met.WithoutKeywords(keyword), onlyKeyword(sets[first], keyword))
		}
	}
	return met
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

// keptValueGivers is which of sets a conflict of sets[lost] names as giving
// keyword the value met, what every set says together, holds: those but
// sets[lost] giving that value, a step it is a multiple of giving another, or,
// where none gives it alone, every set but sets[lost] stating keyword, as
// sets[setter] does. Each is read over every set against what all say, so no
// order of the sets changes which it holds. It returns one of them too.
func keptValueGivers(sets []*ir.Constraints, keyword ir.ConstraintKeyword, met *ir.Constraints, lost, setter int) (int, func(j int) bool) {
	states := func(j int) bool { return j != lost && sets[j].SetsKeyword(keyword) }
	gives := func(j int) bool { return states(j) && ir.SameKeywordValue(sets[j], met, keyword) }
	for j := range sets {
		if gives(j) {
			return j, gives
		}
	}
	return setter, states
}

// nodeBounds returns the constraints on the node ref names.
func nodeBounds(typeJudgeValue typeJudge, ref ir.TypeRef) *ir.Constraints {
	td, ok := typeJudgeValue.resolve(ref.Target)
	if !ok {
		return nil
	}
	return boundsOf(td)
}

// allBounds returns the bounds property holds and those on its type's node
// together.
func allBounds(typeJudgeValue typeJudge, property *ir.Property) *ir.Constraints {
	var all ir.Constraints
	return Constraints(Constraints(&all, property.Constraints), nodeBounds(typeJudgeValue, property.Type))
}

// sameTypeIgnoringBounds reports whether a and b are one type but for the
// bounds their nodes hold: the judgment on the two with those bounds set aside.
func sameTypeIgnoringBounds(typeJudgeValue typeJudge, a, b ir.TypeRef) bool {
	at, aok := typeJudgeValue.resolve(a.Target)
	bt, bok := typeJudgeValue.resolve(b.Target)
	return aok && bok && typeJudgeValue.boundedNodes(withBounds(at, nil), withBounds(bt, nil), 0) == relSame
}
