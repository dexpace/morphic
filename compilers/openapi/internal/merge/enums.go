// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"reflect"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// enums relates two enums alike but for their members, value types and
// TypeCommon by the values they hold: none shared is disjoint, and otherwise
// answer judges the values with the value types (valueTypeHolding) beside what
// else each says. Two listing shared values in different orders hold no enum of
// both, whose order would be one's (inOneOrder). Two of value types neither
// within the other, of one set of values of one value type or in different
// orders, or saying a shared value's member differently (sharedMembers) are left
// unrelated, for classify to judge by kind, as is any other pair.
func (j typeJudge) enums(a, b *ir.Enum) relation {
	as, bs := *a, *b
	as.TypeCommon, bs.TypeCommon, as.Members, bs.Members = ir.TypeCommon{}, ir.TypeCommon{}, nil, nil
	as.ValueType, bs.ValueType = "", ""
	if !reflect.DeepEqual(as, bs) {
		return relUnrelated
	}
	ai, bi := indexMembers(a.Members), indexMembers(b.Members)
	aWithin, shared, aok := sharedMembers(a.Members, bi)
	bWithin, _, bok := sharedMembers(b.Members, ai)
	kinds, related := valueTypeSubsumption(a.ValueType, b.ValueType)
	ordered := inOneOrder(a.Members, bi)
	switch {
	case !aok || !bok:
		return relUnrelated
	case shared == 0:
		return relDisjoint
	case !related, aWithin && bWithin && (kinds == bothSubsume || !ordered):
		return relUnrelated
	}
	detail := j.detailOf(extras{Common: a.TypeCommon, Kinds: primitiveKinds(a.ValueType)},
		extras{Common: b.TypeCommon, Kinds: primitiveKinds(b.ValueType)})
	detail.adoptable = detail.adoptable && ordered
	return relationOfValues(subsumption{a: aWithin, b: bWithin}.and(kinds), detail)
}

// valueTypeSubsumption is the holding of two enums' value types: the narrower says
// all the other does (typeformat.Relate), and one says all the other does of
// itself. It is false where neither is within the other, since no value type
// says both.
func valueTypeSubsumption(a, b ir.PrimitiveKind) (subsumption, bool) {
	return subsumptionOf(fromTypeformat(typeformat.Relate(a, b)))
}

// narrowestValueType returns the value type within every other of the enums
// nodes holds, and false where no one is, or a node is no enum.
func narrowestValueType(nodes []ir.TypeDef) (ir.PrimitiveKind, bool) {
	var narrowest ir.PrimitiveKind
	for k, typeDef := range nodes {
		enum, ok := typeDef.(*ir.Enum)
		if !ok {
			return "", false
		}
		switch rel := typeformat.Relate(enum.ValueType, narrowest); {
		case k == 0, rel == typeformat.ANarrower:
			narrowest = enum.ValueType
		case rel != typeformat.Same && rel != typeformat.BNarrower:
			return "", false
		}
	}
	return narrowest, true
}

// sharedMembers counts the members of xs whose value ys holds, and reports
// whether ys holds every one. It is false where a member of ys holding one of
// those values says anything else of it otherwise, its ID aside.
func sharedMembers(xs []ir.EnumMember, ys memberIndex) (within bool, shared int, ok bool) {
	within = true
	for _, enumMember := range xs {
		k, found := ys.find(enumMember.Value)
		if !found {
			within = false
			continue
		}
		irEnumMember := ys.members[k]
		enumMember.ID, irEnumMember.ID, irEnumMember.Value = "", "", enumMember.Value
		if !reflect.DeepEqual(enumMember, irEnumMember) {
			return false, 0, false
		}
		shared++
	}
	return within, shared, true
}

// inOneOrder reports whether ys lists the values it shares with xs in the order
// xs lists them.
func inOneOrder(xs []ir.EnumMember, ys memberIndex) bool {
	last := -1
	for _, enumMember := range xs {
		k, found := ys.find(enumMember.Value)
		if !found {
			continue
		}
		if k < last {
			return false
		}
		last = k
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
	// byValue maps each canonical spelling to its first member's position.
	byValue map[string]int
	// rest lists, in order, the positions of members no canonical spelling names.
	rest []int
}

// indexMembers indexes ms by value.
func indexMembers(ms []ir.EnumMember) memberIndex {
	memberIndexValue := memberIndex{members: ms, byValue: make(map[string]int, len(ms))}
	for i, enumMember := range ms {
		key, ok := ir.CanonicalValueSpelling(enumMember.Value)
		if !ok {
			memberIndexValue.rest = append(memberIndexValue.rest, i)
			continue
		}
		if _, seen := memberIndexValue.byValue[key]; !seen {
			memberIndexValue.byValue[key] = i
		}
	}
	return memberIndexValue
}

// find returns the position of the first member holding value, and false where
// none does.
func (x memberIndex) find(value ir.Value) (int, bool) {
	if key, ok := ir.CanonicalValueSpelling(value); ok {
		i, found := x.byValue[key]
		return i, found
	}
	for _, i := range x.rest {
		if reflect.DeepEqual(x.members[i].Value, value) {
			return i, true
		}
	}
	return 0, false
}

// literalBesideDetail relates lit, a literal a Scalar node admits, against
// that node where it holds more than saysOnlyFormat allows: the literal is
// narrower where it says all the node says beside its values too, and the two
// intersect where a literal can hold what the node adds (answer). A node saying more
// of its values than a held format and bounds overlaps the literal, as before.
func (j typeJudge) literalBesideDetail(lit *ir.Literal, node ir.TypeDef) relation {
	scalar, ok := node.(*ir.Scalar)
	if !ok {
		return relOverlap
	}
	bare := *scalar
	bare.TypeCommon = ir.TypeCommon{}
	if !scalarSaysOnlyFormat(&bare) {
		return relOverlap
	}
	return relationOfValues(subsumption{a: true}, j.detailOf(extras{Common: lit.TypeCommon, Kinds: typeformat.EveryInstanceKind},
		extras{Common: scalar.TypeCommon, Kinds: typeformat.EveryInstanceKind}))
}

// bothEnums returns a and b as enums, and false where either is not one.
func bothEnums(a, b ir.TypeDef) (*ir.Enum, *ir.Enum, bool) {
	ae, aok := a.(*ir.Enum)
	be, bok := b.(*ir.Enum)
	return ae, be, aok && bok
}

// differentLiterals reports whether a and b are two literals of different
// values (sameValue), which no value but a null both admit satisfies.
func differentLiterals(a, b ir.TypeDef) bool {
	al, aok := a.(*ir.Literal)
	bl, bok := b.(*ir.Literal)
	return aok && bok && !sameValue(al.Value, bl.Value)
}
