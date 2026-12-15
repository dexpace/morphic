// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"reflect"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// enums relates two enums alike but for their members, value types, bounds and
// TypeCommon by the values they hold: none shared is disjoint, and otherwise
// relationOfValues judges the values with the value types (valueTypeSubsumption)
// and bounds (boundsSubsumption) beside what else each says. Two listing shared
// values in different orders hold no enum of both, whose order would be one's,
// so they are left unrelated, for classify to judge by kind, as are two of
// value types neither within the other or saying a shared value's member
// differently.
func (judge siteJudge) enums(first, second *ir.Enum) relation {
	firstSkeleton, secondSkeleton := *first, *second
	firstSkeleton.TypeCommon, secondSkeleton.TypeCommon = ir.TypeCommon{}, ir.TypeCommon{}
	firstSkeleton.Members, secondSkeleton.Members = nil, nil
	firstSkeleton.ValueType, secondSkeleton.ValueType = "", ""
	firstSkeleton.Constraints, secondSkeleton.Constraints = nil, nil
	if !reflect.DeepEqual(firstSkeleton, secondSkeleton) {
		return relUnrelated
	}
	firstIndex, secondIndex := indexMembers(first.Members), indexMembers(second.Members)
	firstWithin, shared, firstOK := sharedMembers(first.Members, secondIndex)
	secondWithin, _, secondOK := sharedMembers(second.Members, firstIndex)
	kinds, related := valueTypeSubsumption(first.ValueType, second.ValueType)
	bounds := boundsSubsumption(first.Constraints, second.Constraints)
	ordered := inOneOrder(first.Members, secondIndex)
	switch {
	case !firstOK || !secondOK:
		return relUnrelated
	case shared == 0:
		return relDisjoint
	case !related, firstWithin && secondWithin && (kinds == bothSubsume && bounds == bothSubsume || !ordered):
		return relUnrelated
	}
	narrowerKind := first.ValueType
	if !kinds.first {
		narrowerKind = second.ValueType
	}
	detail := detailOf(judge.sites.walk, extras{Common: first.TypeCommon, Kinds: primitiveKinds(first.ValueType)},
		extras{Common: second.TypeCommon, Kinds: primitiveKinds(second.ValueType)})
	detail.adoptable = detail.adoptable && ordered &&
		enumAdmitsBounds(narrowerKind, first.Constraints) && enumAdmitsBounds(narrowerKind, second.Constraints)
	return relationOfValues(subsumption{first: firstWithin, second: secondWithin}.and(kinds).and(bounds), detail)
}

// valueTypeSubsumption is the holding of two enums' value types: the narrower
// says all the other does (typeformat.Relate). It is false where neither is
// within the other, since no value type says both.
func valueTypeSubsumption(first, second ir.PrimitiveKind) (subsumption, bool) {
	return subsumptionOf(fromTypeformat(typeformat.Relate(first, second)))
}

// narrowestValueType returns the value type within every other of the enums
// nodes holds, and false where no one is, or a node is no enum.
func narrowestValueType(nodes []ir.TypeDef) (ir.PrimitiveKind, bool) {
	var narrowest ir.PrimitiveKind
	for index, typeDef := range nodes {
		enum, ok := typeDef.(*ir.Enum)
		if !ok {
			return "", false
		}
		switch rel := typeformat.Relate(enum.ValueType, narrowest); {
		case index == 0, rel == typeformat.ANarrower:
			narrowest = enum.ValueType
		case rel != typeformat.Same && rel != typeformat.BNarrower:
			return "", false
		}
	}
	return narrowest, true
}

// sharedMembers counts the members of left whose value right holds, and reports
// whether right holds every one. It is false where a member of right holding one
// of those values says anything else of it otherwise, its ID aside.
func sharedMembers(left []ir.EnumMember, right memberIndex) (within bool, shared int, ok bool) {
	within = true
	for _, enumMember := range left {
		pos, found := right.find(enumMember.Value)
		if !found {
			within = false
			continue
		}
		irEnumMember := right.members[pos]
		enumMember.ID, irEnumMember.ID, irEnumMember.Value = "", "", enumMember.Value
		if !reflect.DeepEqual(enumMember, irEnumMember) {
			return false, 0, false
		}
		shared++
	}
	return within, shared, true
}

// inOneOrder reports whether right lists the values it shares with left in the
// order left lists them.
func inOneOrder(left []ir.EnumMember, right memberIndex) bool {
	last := -1
	for _, enumMember := range left {
		pos, found := right.find(enumMember.Value)
		if !found {
			continue
		}
		if pos < last {
			return false
		}
		last = pos
	}
	return true
}

// memberIndex finds an enum's first member holding a value (sameValue) without
// scanning them all, so comparing two enums costs their width, not its square.
// A value with a canonical spelling equals only one spelled alike, so such
// members are found by it, and only the rest, which sameValue compares deeply,
// are scanned.
type memberIndex struct {
	members []ir.EnumMember
	// by maps each canonical spelling to its first member's position.
	by map[string]int
	// rest lists, in order, the positions of members no canonical spelling names.
	rest []int
}

// indexMembers indexes members by value.
func indexMembers(members []ir.EnumMember) memberIndex {
	indexed := memberIndex{members: members, by: make(map[string]int, len(members))}
	for i, enumMember := range members {
		key, ok := ir.CanonicalValueSpelling(enumMember.Value)
		if !ok {
			indexed.rest = append(indexed.rest, i)
			continue
		}
		if _, seen := indexed.by[key]; !seen {
			indexed.by[key] = i
		}
	}
	return indexed
}

// find returns the position of the first member holding value, and false where
// none does.
func (index memberIndex) find(value ir.Value) (int, bool) {
	if key, ok := ir.CanonicalValueSpelling(value); ok {
		pos, found := index.by[key]
		return pos, found
	}
	for _, pos := range index.rest {
		if reflect.DeepEqual(index.members[pos].Value, value) {
			return pos, true
		}
	}
	return 0, false
}

// literalBesideDetail relates literal, a literal a Scalar node admits, against
// that node where it holds more than saysOnlyFormat allows: the literal is
// narrower where it says all the node says beside its values too, and the two
// intersect where a literal can hold what the node adds. A node saying more of
// its values than a held format and bounds overlaps the literal.
func (judge siteJudge) literalBesideDetail(literal *ir.Literal, node ir.TypeDef) relation {
	scalar, ok := node.(*ir.Scalar)
	if !ok {
		return relOverlap
	}
	bare := *scalar
	bare.TypeCommon = ir.TypeCommon{}
	if !scalarSaysOnlyFormat(&bare) {
		return relOverlap
	}
	return relationOfValues(subsumption{first: true}, detailOf(judge.sites.walk,
		extras{Common: literal.TypeCommon, Kinds: typeformat.EveryInstanceKind},
		extras{Common: scalar.TypeCommon, Kinds: typeformat.EveryInstanceKind}))
}

// bothEnums returns first and second as enums, and false where either is not
// one.
func bothEnums(first, second ir.TypeDef) (*ir.Enum, *ir.Enum, bool) {
	firstEnum, firstOK := first.(*ir.Enum)
	secondEnum, secondOK := second.(*ir.Enum)
	return firstEnum, secondEnum, firstOK && secondOK
}

// differentLiterals reports whether first and second are two literals of
// different values (sameValue), which no value but a null both admit satisfies.
func differentLiterals(first, second ir.TypeDef) bool {
	firstLiteral, firstOK := first.(*ir.Literal)
	secondLiteral, secondOK := second.(*ir.Literal)
	return firstOK && secondOK && !sameValue(firstLiteral.Value, secondLiteral.Value)
}
