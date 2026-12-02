// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"math"
	"sort"
)

// enumMembers is an enum's members read once, so a value is looked up among
// them rather than compared with each as sameValueAnswer compares two: a
// scalar by its value, a number by its Decimal, and a list or an object by
// its canonical spelling, beside what makes a comparison unknown.
type enumMembers struct {
	strings map[string]bool
	numbers map[Decimal]bool
	// composite holds each list and object member by its canonical spelling.
	// A value spelled alike is spelled at the same depths, so one spelled at
	// the depth judged finds it. shallowest is the least depth a composite
	// member is spelled at (spelledTo), math.MaxInt where none is: one past it
	// answers unknown.
	composite  map[string]bool
	shallowest int
	count      int
	null       bool
	holdsFalse bool
	holdsTrue  bool
	// foreign reports a member spelled at no depth, which every comparison
	// answers unknown for, and unparsed a number no Decimal holds, which a
	// number or a value spelled only canonically answers unknown for.
	foreign  bool
	unparsed bool
}

// readEnumMembers reads members once for every value looked up among them.
func readEnumMembers(members []EnumMember) *enumMembers {
	read := &enumMembers{strings: map[string]bool{}, numbers: map[Decimal]bool{}, composite: map[string]bool{},
		shallowest: math.MaxInt, count: len(members)}
	for i := range members {
		read.add(&members[i].Value)
	}
	return read
}

// add reads one member.
func (read *enumMembers) add(value *Value) {
	switch value.Kind {
	case ValueNull:
		read.null = true
	case ValueBool:
		read.holdsTrue = read.holdsTrue || value.Bool
		read.holdsFalse = read.holdsFalse || !value.Bool
	case ValueString:
		read.strings[value.String] = true
	case ValueNumber:
		decimal, err := value.Number.Decimal()
		if err != nil {
			read.unparsed = true
			return
		}
		read.numbers[decimal] = true
	case ValueList, ValueObject:
		spelled, ok := canonicalValue(value, 0)
		if !ok {
			read.foreign = true
			return
		}
		read.composite[spelled] = true
		read.shallowest = min(read.shallowest, spelledTo(value))
	case ValueBytes, ValueSymbol, ValueRefKind, ValueConstructor, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		read.foreign = true
	default:
		read.foreign = true
	}
}

// spelledTo is the greatest depth canonicalValue spells value at, which
// spells it at depth 0: it spells it at every depth up to that one and at
// none past it.
func spelledTo(value *Value) int {
	return sort.Search(maxAdmitsDepth+1, func(depth int) bool {
		_, deeper := canonicalValue(value, depth+1)
		return !deeper
	})
}

// judge is whether value, depth levels into the value judged, is a member,
// as sameValueAnswer compares it with each: yes where one is the same value,
// and otherwise unknown where a comparison cannot tell, and no where every
// one says no.
func (read *enumMembers) judge(value *Value, depth int) admissionAnswer {
	if read.count == 0 {
		return refused()
	}
	switch value.Kind {
	case ValueNull:
		return read.found(read.null, false, depth)
	case ValueBool:
		return read.found(value.Bool && read.holdsTrue || !value.Bool && read.holdsFalse, false, depth)
	case ValueString:
		return read.found(read.strings[value.String], false, depth)
	case ValueNumber:
		decimal, err := value.Number.Decimal()
		if err != nil {
			return read.found(false, len(read.numbers) > 0 || read.unparsed || len(read.composite) > 0, depth)
		}
		return read.found(read.numbers[decimal], read.unparsed, depth)
	case ValueList, ValueObject, ValueBytes, ValueSymbol, ValueRefKind, ValueConstructor, ValueInfinity,
		ValueNegativeInfinity, ValueNaN:
		return read.foundSpelled(value, depth)
	default:
		return read.foundSpelled(value, depth)
	}
}

// foundSpelled is judge for a value no scalar comparison reads, which only its
// canonical spelling compares: unknown where it has none.
func (read *enumMembers) foundSpelled(value *Value, depth int) admissionAnswer {
	spelled, ok := canonicalValue(value, depth)
	if !ok {
		return undecided()
	}
	return read.found(read.composite[spelled], read.unparsed, depth)
}

// found is judge once the value's own lookup has answered listed: yes where it
// is listed, else unknown where a member cannot be compared with it, one
// spelled at no depth, one spelled short of depth, or, as unknownBesides
// says, another, and else no.
func (read *enumMembers) found(listed, unknownBesides bool, depth int) admissionAnswer {
	switch {
	case listed:
		return admitted()
	case read.foreign || unknownBesides || read.shallowest < depth:
		return undecided()
	default:
		return refused()
	}
}
