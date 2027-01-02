// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"math"
	"sort"
)

// enumMembers is an enum's members read once, so a value is looked up among
// them rather than compared with each as sameValueAnswer compares two.
type enumMembers struct {
	strings map[string]bool
	numbers map[Decimal]bool
	// composite holds each list and object member by its canonical spelling.
	// A value spelled alike is spelled at the same depths, so one spelled at
	// the depth judged finds it. shallowest is the least depth a composite
	// member is spelled to (spelledTo), math.MaxInt where none is: past it a
	// lookup answers unknown.
	composite  map[string]bool
	shallowest int
	count      int
	null       bool
	holdsFalse bool
	holdsTrue  bool
	// foreign reports a member spelled at no depth, which makes every miss
	// unknown, and unparsed a number no Decimal holds, which makes a number's
	// or a spelled value's miss unknown.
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
		spelled, ok := canonicalValue(value, 0, nil)
		if !ok {
			read.foreign = true
			return
		}
		read.composite[spelled] = true
		read.shallowest = min(read.shallowest, spelledTo(value))
	case ValueBytes, ValueSymbol, ValueReference, ValueConstructor, ValueInfinity, ValueNegativeInfinity, ValueNaN:
		read.foreign = true
	default:
		read.foreign = true
	}
}

// spelledTo is the greatest depth canonicalValue spells value at, given it
// spells it at depth 0: it spells it at every depth up to that one and at
// none past it.
func spelledTo(value *Value) int {
	return sort.Search(maxAdmitsDepth+1, func(depth int) bool {
		_, deeper := canonicalValue(value, depth+1, nil)
		return !deeper
	})
}

// judge is whether value, depth levels into the value judged, is a member,
// answering as comparing it with each by sameValueAnswer would.
func (read *enumMembers) judge(value *Value, depth int, judgmentsLeft *int) admissionAnswer {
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
	case ValueList, ValueObject, ValueBytes, ValueSymbol, ValueReference, ValueConstructor, ValueInfinity,
		ValueNegativeInfinity, ValueNaN:
		return read.foundSpelled(value, depth, judgmentsLeft)
	default:
		return read.foundSpelled(value, depth, judgmentsLeft)
	}
}

// foundSpelled is judge for a value only its canonical spelling compares.
func (read *enumMembers) foundSpelled(value *Value, depth int, judgmentsLeft *int) admissionAnswer {
	spelled, ok := canonicalValue(value, depth, judgmentsLeft)
	if !ok {
		return undecided()
	}
	return read.found(read.composite[spelled], read.unparsed, depth)
}

// found is judge once the value's own lookup has answered listed: unknown
// rather than no where a member cannot be compared with it, which
// unknownBesides reports beside the members read.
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
