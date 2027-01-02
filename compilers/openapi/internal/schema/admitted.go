// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"iter"
	"maps"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// scalarForm is one `format` a reading holds: as written, the primitive the
// type and format beside each other select where the table has a row for them,
// and conjunctSchema, the conjunct schema writing that format (formatConjunct).
type scalarForm struct {
	conjunctSchema *schemaast.Schema
	spelled        string
	primitive      ir.PrimitiveKind
	listed         bool
}

// narrows reports whether f is the form other is, or a narrower one.
func (f scalarForm) narrows(other scalarForm) bool {
	if f.spelled == other.spelled {
		return true
	}
	return f.listed && other.listed && typeformat.Relate(f.primitive, other.primitive) == typeformat.ANarrower
}

// admitted is what a schema's keywords leave an instance able to be: its kinds,
// the values a keyword fixes where one does, and the formats and element schema
// it is held to. It compares only what these name, so two schemas differing in
// anything else, a bound or an annotation, compare equal.
type admitted struct {
	// values holds each member's key (memberOf) with its kind when fixed is
	// true, none where the set is empty, and unionedSets the sets a union adds
	// to it (unionOfValueSets), each still the branch's own where it can be: a
	// union shares its branches' sets rather than copying them, no member is
	// held twice, and none is written to.
	values      map[string]kindSet
	unionedSets []map[string]kindSet
	forms       []scalarForm
	items       *schemaast.NormalizedSchema
	// content is the first schema writing contentEncoding: with forms and
	// typed/types, what Scalar the conjunction lowers to (settledRoot), which
	// no union's reading names (branchesRead).
	content *schemaast.Schema
	kinds   kindSet
	// types is the kinds written `type` keywords name together, null aside,
	// when typed is true.
	types kindSet
	// marks is the boundRoot of the value sets and union branches the reading
	// takes in, which no format beside them moves: a value set's is its node's
	// ValueType's (writtenSetRoot), a branch's its settled root.
	marks boundRoot
	// root is what its string and number instances are once its statement is
	// read (settledRoot): the marks, and where no value set fixes it, those of
	// the Scalar its conjunction lowers to, whichever conjunct writes its type,
	// format or contentEncoding.
	root boundRoot
	// fixed marks a value set; typed marks a reading whose conjunction writes a
	// `type`.
	fixed bool
	typed bool
}

// hasMember reports whether a's value set holds the member keyed key.
func (a admitted) hasMember(key string) bool {
	if _, ok := a.values[key]; ok {
		return true
	}
	for _, set := range a.unionedSets {
		if _, ok := set[key]; ok {
			return true
		}
	}
	return false
}

// members yields each member of a's value set with its kind, once.
func (a admitted) members(yield func(string, kindSet) bool) {
	for member, kind := range a.values {
		if !yield(member, kind) {
			return
		}
	}
	for _, set := range a.unionedSets {
		for member, kind := range set {
			if !yield(member, kind) {
				return
			}
		}
	}
}

// size is how many members a's value set holds.
func (a admitted) size() int {
	count := len(a.values)
	for _, set := range a.unionedSets {
		count += len(set)
	}
	return count
}

// and is what a and b admit together. The values of a set a kind beside it
// excludes stay in the set, and reachable shows them gone.
func (a admitted) and(b admitted) admitted {
	out := a
	out.kinds &= b.kinds
	out.forms = slices.Concat(a.forms, b.forms)
	out.marks = a.marks | b.marks
	out.typed, out.types = a.typed || b.typed, conjoinedTypes(a.typed, a.types, b.typed, b.types)
	if out.content == nil {
		out.content = b.content
	}
	if out.items == nil {
		out.items = b.items
	}
	switch {
	case a.fixed && b.fixed:
		out.values, out.unionedSets = sharedValues(a.size(), a.members, a.hasMember, b.size(), b.members, b.hasMember), nil
	case b.fixed:
		out.fixed, out.values, out.unionedSets = true, b.values, b.unionedSets
	}
	return out
}

// conjoinedTypes returns the kinds two written types name together: those both
// name where each writes one, else those of the one writing one.
func conjoinedTypes(aTyped bool, aTypes kindSet, bTyped bool, bTypes kindSet) kindSet {
	switch {
	case aTyped && bTyped:
		return aTypes & bTypes
	case bTyped:
		return bTypes
	default:
		return aTypes
	}
}

// sharedValues returns the members two value sets hold in common, walking the
// smaller: a value set is shared by every reader of it, so neither may be
// written to.
func sharedValues(aSize int, aMembers iter.Seq2[string, kindSet], aHas func(string) bool,
	bSize int, bMembers iter.Seq2[string, kindSet], bHas func(string) bool,
) map[string]kindSet {
	if bSize < aSize {
		aSize, aMembers, bHas = bSize, bMembers, aHas
	}
	out := make(map[string]kindSet, aSize)
	for member, kind := range aMembers {
		if bHas(member) {
			out[member] = kind
		}
	}
	return out
}

// or is what either of a and b admits: a union, whose branches hold no one
// format or element schema an instance is held to, and whose value set combines
// theirs. Each is a settled reading, whose root the union's holds.
func (a admitted) or(b admitted) admitted {
	out := admitted{kinds: a.kinds | b.kinds, fixed: a.fixed && b.fixed, root: a.root | b.root}
	if out.fixed {
		if b.size() > a.size() {
			a, b = b, a
		}
		out.values, out.unionedSets = unionOfValueSets(a.values, a.unionedSets, a.size(), a.hasMember, b.values, b.unionedSets, b.size(), b.members)
	}
	return out
}

// branchesRead returns a, what a union's settled branches admit, as the
// conjunction beside the union reads it: its marks the roots its branches
// settle to, of a lone branch as of several, and no type named, as a format
// beside a union types none of its branches.
func (a admitted) branchesRead() admitted {
	a.marks, a.typed, a.types, a.content = a.root, false, 0, nil
	return a
}

// maxUnionedSets bounds the sets a value set combines beside its first, so
// asking whether it holds a member reads at most that many more maps.
const maxUnionedSets = 8

// unionOfValueSets returns the sets the union of a larger value set and a
// smaller value set holds: the larger's as they are, and the smaller's where
// the larger holds none of their members, else one set of the members it lacks,
// so no member is held twice. Past maxUnionedSets sets beside the first, they
// are copied into one.
func unionOfValueSets(aValues map[string]kindSet, aUnioned []map[string]kindSet, aSize int, aHas func(string) bool,
	bValues map[string]kindSet, bUnioned []map[string]kindSet, bSize int, bMembers iter.Seq2[string, kindSet],
) (map[string]kindSet, []map[string]kindSet) {
	added := slices.Concat([]map[string]kindSet{bValues}, bUnioned)
	for member := range bMembers {
		if aHas(member) {
			rest := make(map[string]kindSet, bSize)
			for restMember, kind := range bMembers {
				if !aHas(restMember) {
					rest[restMember] = kind
				}
			}
			added = []map[string]kindSet{rest}
			break
		}
	}
	unionedSets := slices.Concat(aUnioned, slices.DeleteFunc(added, func(set map[string]kindSet) bool { return len(set) == 0 }))
	if len(unionedSets) <= maxUnionedSets {
		return aValues, unionedSets
	}
	one := make(map[string]kindSet, aSize+bSize)
	for _, set := range slices.Concat([]map[string]kindSet{aValues}, unionedSets) {
		maps.Copy(one, set)
	}
	return one, nil
}

// reachable reports whether any value is left: a kind, and, under a value set, a
// member of a kind left.
func (a admitted) reachable() bool {
	if !a.fixed {
		return a.kinds != 0
	}
	for _, kind := range a.members {
		if kind&a.kinds != 0 {
			return true
		}
	}
	return false
}

// admitsEverything reports whether a holds an instance to nothing a reading
// compares: every kind, null among them, no value set, no format and no
// element schema.
func (a admitted) admitsEverything() bool {
	return a.kinds == kindAny && !a.fixed && len(a.forms) == 0 && a.items == nil
}

// kindsWithin reports whether a's kinds are b's, which says nothing of null:
// a reference's Nullable holds that, read on its own (nulls).
func (a admitted) kindsWithin(b admitted) bool { return a.kinds&^kindNull&^b.kinds == 0 }

// valuesWithin reports whether b fixes no value a does not fix.
func (a admitted) valuesWithin(b admitted) bool {
	within, _ := a.walkWithin(b)
	return within
}

// walkWithin is valuesWithin with how many of a's members it looked up. Those
// are distinct, so a set larger than b's holds one b lacks, answered unwalked.
func (a admitted) walkWithin(b admitted) (within bool, walked int) {
	if !b.fixed {
		return true, 0
	}
	if !a.fixed || a.size() > b.size() {
		return false, 0
	}
	for member := range a.members {
		walked++
		if !b.hasMember(member) {
			return false, walked
		}
	}
	return true, walked
}

// narrowedTo reports whether admittedTogether, what a and the conjuncts beside
// it admit together, leaves out a kind or a value a admits.
func (a admitted) narrowedTo(admittedTogether admitted) bool {
	return a.kinds != admittedTogether.kinds || !a.valuesWithin(admittedTogether)
}

// formsWithin reports whether a is held to some form narrowing each of b's.
func (a admitted) formsWithin(b admitted) bool {
	for _, want := range b.forms {
		if !slices.ContainsFunc(a.forms, func(other scalarForm) bool { return other.narrows(want) }) {
			return false
		}
	}
	return true
}

// takes reports whether a admits the value node writes, for a default read
// across a narrowing (PositionAnnotationSources.Default). One it cannot read is no value it takes.
func (a admitted) takes(node *yaml.Node) bool {
	key, kind, ok := memberOf(node)
	if !ok {
		return false
	}
	if a.fixed {
		return a.hasMember(key)
	}
	return kind&a.kinds != 0
}

// memberOf returns the key node compares by, as an enum compares its own
// entries (valueKey), so 1 and 1.0 are one value, with its kind, and false for
// a value it cannot read.
func memberOf(node *yaml.Node) (string, kindSet, bool) {
	_, key, kind, ok := decodedMember(node)
	return key, kind, ok
}

// decodedMember decodes node once into its ir.Value, canonical comparison key,
// and kindSet, returning false when value.FromNode refuses node or valueKey
// cannot key it (both enforce depth limit 128).
func decodedMember(node *yaml.Node) (ir.Value, string, kindSet, bool) {
	val, err := value.FromNode(node)
	if err != nil {
		return ir.Value{}, "", 0, false
	}
	key, keyed := valueKey(val, 0)
	return val, key, kindOfValue(val), keyed
}
