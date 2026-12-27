// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// boundsRelation judges two nodes alike in all but the bounds a and b: two
// saying one thing are the same, the node whose bounds say all the other's do
// is narrower, and otherwise the two intersect, which is the answer too on a
// keyword no one value states.
func boundsRelation(a, b *ir.Constraints) relation {
	if reflect.DeepEqual(a, b) {
		return relSame
	}
	intersected := ir.ConstraintIntersectionOf(a).Intersect(ir.ConstraintIntersectionOf(b))
	if len(intersected.ConflictingKeywords()) > 0 {
		return relIntersect
	}
	aHolds, bHolds := sameBounds(intersected.ConsistentConstraints(), a), sameBounds(intersected.ConsistentConstraints(), b)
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
	if constraints == nil {
		return nil
	}
	var said []ir.ConstraintKeyword
	for keyword := range ir.ConstraintKeywords() {
		if ir.SameKeywordValue(constraints, own, keyword) {
			said = append(said, keyword)
		}
	}
	beyond := constraints.WithoutKeywords(said...)
	if beyond == nil {
		return nil
	}
	beyond.UniqueItems = constraints.UniqueItems && (own == nil || !own.UniqueItems)
	if *beyond == (ir.Constraints{}) {
		return nil
	}
	return beyond
}

// boundsOf returns the constraints typeDef's own node holds. A node of any
// other kind than the six the judgment can intersect holds none it reads.
func boundsOf(typeDef ir.TypeDef) *ir.Constraints {
	switch node := typeDef.(type) {
	case *ir.Union:
		return node.Constraints
	case *ir.Scalar:
		return node.Constraints
	case *ir.Enum:
		return node.Constraints
	case *ir.List:
		return node.Constraints
	case *ir.Map:
		return node.Constraints
	case *ir.Tuple:
		return node.Constraints
	case *ir.Primitive, *ir.Model, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil
}

// withBounds returns a copy of typeDef holding constraints, and typeDef itself
// where boundsOf reads none of its kind. The copy shares the rest of typeDef,
// which is read and never written: an editor clones a node before changing it.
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
	case *ir.Enum:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.List:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.Map:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.Tuple:
		own := *node
		own.Constraints = constraints
		return &own
	case *ir.Primitive, *ir.Model, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return typeDef
}

// enumAdmitsBounds reports whether an ir.Enum of valueType may hold constraints
// without violating docs/ir/enums.md#bounds: text bounds for string and bytes,
// numeric bounds for numeric primitives, both for any, and none for booleans or
// formatted text primitives, never collection or object count bounds.
func enumAdmitsBounds(valueType ir.PrimitiveKind, constraints *ir.Constraints) bool {
	if sameBounds(constraints, nil) {
		return true
	}
	kinds := boundKinds(constraints)
	var allowed typeformat.JSONInstanceKinds
	switch valueType {
	case ir.PrimitiveString, ir.PrimitiveBytes:
		allowed = typeformat.InstanceString
	case ir.PrimitiveAny:
		allowed = typeformat.InstanceString | typeformat.InstanceInteger | typeformat.InstanceNumber
	case ir.PrimitiveInt8, ir.PrimitiveInt16, ir.PrimitiveInt32, ir.PrimitiveInt64,
		ir.PrimitiveUint8, ir.PrimitiveUint16, ir.PrimitiveUint32, ir.PrimitiveUint64,
		ir.PrimitiveInteger, ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveFloat,
		ir.PrimitiveNumber, ir.PrimitiveDecimal, ir.PrimitiveDecimal128:
		allowed = typeformat.InstanceInteger | typeformat.InstanceNumber
	case ir.PrimitiveBool, ir.PrimitiveDate, ir.PrimitiveTime, ir.PrimitiveDatetime,
		ir.PrimitiveDatetimeOffset, ir.PrimitiveDuration, ir.PrimitiveURL, ir.PrimitiveUUID:
	default:
	}
	return kinds&^allowed == 0
}

// intersectConstraints returns what sets say together (Constraints), whatever
// their order, a value two sets spell differently spelled as the first written
// (before) of those giving it. A keyword no one value states keeps the last
// set's value, and disagree hears, once the sets are intersected, of each
// earlier set pinning it otherwise. None is written.
func intersectConstraints(sets []*ir.Constraints, before func(first, second declarationIndex) bool,
	disagree func(index, chosenIndex declarationIndex, reportedField, disagreesOver string, agrees declarationPredicate),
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

// differenceFromIntersection is how passedOver differs from intersected, what
// every set says together, over keyword, so no order of the sets changes it,
// or else earlier, how it differs from the sets intersected before it, where
// intersected holds passedOver's value: the intersection is associative, so
// that happens only for a keyword it does not fold.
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

// spellAsWrittenFirst returns intersected with each keyword it states spelled
// as the first written (before) of sets giving its value, so no order of the
// sets picks among spellings of one number. A value no set gives, as a common
// step, keeps the spelling the intersection wrote. Neither intersected nor a
// set is written.
func spellAsWrittenFirst(intersected *ir.Constraints, sets []*ir.Constraints, before func(first, second declarationIndex) bool) *ir.Constraints {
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

// intersectionValueGivers is which of sets a conflict of sets[passedOver]
// names as giving keyword the value intersected holds, and one of them: those
// but sets[passedOver] giving that value, or, where none gives it alone, every
// set but sets[passedOver] stating keyword, as sets[setter] does. Each is read
// against what all say, so no order of the sets changes which it holds.
func intersectionValueGivers(sets []*ir.Constraints, keyword ir.ConstraintKeyword, intersected *ir.Constraints, passedOver, setter declarationIndex) (declarationIndex, declarationPredicate) {
	states := func(index declarationIndex) bool { return index != passedOver && sets[index].SetsKeyword(keyword) }
	gives := func(index declarationIndex) bool {
		return states(index) && ir.SameKeywordValue(sets[index], intersected, keyword)
	}
	for j := range declarationIndex(len(sets)) {
		if gives(j) {
			return j, gives
		}
	}
	return setter, states
}

// nodeBounds returns the constraints on the node ref names.
func nodeBounds(lookup ir.TypeLookup, ref ir.TypeRef) *ir.Constraints {
	typeDef, ok := lookup(ref.Target)
	if !ok {
		return nil
	}
	return boundsOf(typeDef)
}

// allBounds returns the bounds property holds and those on its type's node
// together.
func allBounds(lookup ir.TypeLookup, property *ir.Property) *ir.Constraints {
	var all ir.Constraints
	return Constraints(Constraints(&all, property.Constraints), nodeBounds(lookup, property.Type))
}
