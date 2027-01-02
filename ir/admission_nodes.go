// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"maps"
	"slices"
)

// aliasChainFacts is what an alias chain adds to the type it ends on, nearest
// alias first.
type aliasChainFacts struct {
	encodings *encodingLink
	entries   *keptEntryLink
	bounds    ConstraintIntersection
	// unreadAssertion reports a validation_only or degraded_lowering entry.
	unreadAssertion bool
	// rewritesWire reports an encoding whose WireType names another type than
	// its alias's Base, so a value is in a form the types below do not read.
	rewritesWire bool
}

// encodingLink is one encoding an alias chain keeps, and the ones beyond it.
type encodingLink struct {
	encoding *Encoding
	next     *encodingLink
}

// keptEntryLink is one unimplemented Unmodeled entry an alias chain keeps, and the
// ones beyond it.
type keptEntryLink struct {
	next  *keptEntryLink
	key   string
	entry UnmodeledEntry
}

// aliasChainFactsStep implements [AliasChainStep] for alias-chain admission
// facts.
type aliasChainFactsStep struct{}

// AtEnd returns empty facts for the type a chain ends on.
func (aliasChainFactsStep) AtEnd(TypeID, TypeDef) *aliasChainFacts {
	return &aliasChainFacts{}
}

// FromNext prepends scalar's bounds, encodings, and unmodeled entries onto
// next.
func (aliasChainFactsStep) FromNext(scalar *Scalar, next *aliasChainFacts) *aliasChainFacts {
	facts := &aliasChainFacts{
		bounds:          ConstraintIntersectionOf(scalar.Constraints).Intersect(next.bounds),
		encodings:       next.encodings,
		entries:         next.entries,
		unreadAssertion: next.unreadAssertion,
		rewritesWire:    next.rewritesWire,
	}
	if scalar.Encoding.Encodes() {
		facts.encodings = &encodingLink{encoding: scalar.Encoding, next: facts.encodings}
		wire := scalar.Encoding.WireType
		facts.rewritesWire = facts.rewritesWire || wire != nil && wire.Target != scalar.Base.Target
	}
	facts.unreadAssertion = facts.unreadAssertion || scalar.Unmodeled.HasUnmodeledConstraint()
	keys := slices.Sorted(maps.Keys(scalar.Unmodeled))
	for _, key := range slices.Backward(keys) {
		switch entry := scalar.Unmodeled[key]; entry.Reason {
		case ReasonUnimplemented:
			facts.entries = &keptEntryLink{key: key, entry: entry, next: facts.entries}
		case ReasonValidationOnly, ReasonDegradedLowering, ReasonVendorExtension, ReasonOutOfScope:
		}
	}
	return facts
}

// empty reports whether facts adds nothing to a judgment.
func (facts *aliasChainFacts) empty() bool {
	return facts.encodings == nil && facts.entries == nil &&
		facts.bounds.disagreeing == 0 && facts.bounds.constraints.holdsNothing() &&
		!facts.unreadAssertion && !facts.rewritesWire
}

// judge is what the facts decide of value as reader judges it. A valid answer is
// unknown where an alias keeps an entry ir cannot read or an encoding writes
// another type on the wire, as the value is then not one the types below read.
func (facts *aliasChainFacts) judge(reader *ValueChecker, value *Value, depth int,
	judgmentsLeft *int) admissionAnswer {
	sourceFormats := reader.sourceFormats
	judged := intersectionAnswer(facts.bounds, value, depth, reader.patterns, judgmentsLeft)
	for link := facts.encodings; link != nil; link = link.next {
		judged = judged.and(askEncoding(sourceFormats, link.encoding, value))
	}
	for link := facts.entries; link != nil; link = link.next {
		judged = judged.and(askKeptEntry(sourceFormats, link.key, link.entry, value))
	}
	if facts.unreadAssertion || facts.rewritesWire {
		judged = judged.validToUnknown()
	}
	return judged
}

// isLeafNode reports whether node is a leaf type whose admission requires no
// traversal of other type nodes.
func isLeafNode(node TypeDef) bool {
	switch node.(type) {
	case *Primitive, *Any, *Enum, *Literal:
		return true
	case nil, *Scalar, *Model, *Union, *List, *Map, *Tuple, *External:
	default:
	}
	return false
}

// localAnswer is what the node at id decides of value itself, and the edges
// to the types judged against the same value node: a union's variants, a
// model's unflattened composition entries. A node the registry does not hold,
// an opaque scalar and an external type decide nothing ir reads.
func (call *admissionCall) localAnswer(id TypeID, node TypeDef, value *Value, depth int) (admissionAnswer, []admissionEdge) {
	if node == nil {
		return undecided(), nil
	}
	if _, isModel := node.(*Model); isModel {
		return call.modelAnswer(id, value, depth)
	}
	if isLeafNode(node) {
		return call.reader.leafAnswer(node, value, depth, &call.judgmentsLeft), nil
	}
	kept := keptEntryAnswer(node.Common().Unmodeled, call.reader.sourceFormats, value)
	switch typed := node.(type) {
	case *List:
		return kept.and(call.listAnswer(typed, value, depth)), nil
	case *Tuple:
		return kept.and(call.tupleAnswer(typed, value, depth)), nil
	case *Map:
		return kept.and(call.mapAnswer(typed, value, depth)), nil
	case *Union:
		return kept.and(constraintsAnswer(typed.Constraints, value, depth, call.reader.patterns, &call.judgmentsLeft)),
			call.reader.unionEdges(id, typed)
	case *Primitive, *Scalar, *Model, *Enum, *Literal, *External, *Any:
		// A model and a leaf are answered above. An opaque scalar or an
		// external type decides nothing: no alias chain ends on an alias but a
		// cyclic one, which is never judged.
	default:
	}
	return kept.and(undecided()), nil
}

// leafAnswer is what a leaf node (isLeafNode) decides of value.
func (reader *ValueChecker) leafAnswer(node TypeDef, value *Value, depth int, judgmentsLeft *int) admissionAnswer {
	var local admissionAnswer
	switch typed := node.(type) {
	case *Primitive:
		local = primitiveAnswer(typed.PrimitiveKind, value)
	case *Any:
		local = admitted()
	case *Enum:
		local = reader.enumAnswer(typed, value, depth, judgmentsLeft)
	case *Literal:
		local = sameValueAnswer(&typed.Value, value, depth, judgmentsLeft)
	case *Scalar, *Model, *Union, *List, *Map, *Tuple, *External:
		// Only leaf nodes reach leafAnswer (isLeafNode).
	default:
	}
	return keptEntryAnswer(node.Common().Unmodeled, reader.sourceFormats, value).and(local)
}

// primitiveAnswer judges value against a primitive kind as CheckPrimitiveValue
// does, null admitted only by the top type.
func primitiveAnswer(kind PrimitiveKind, value *Value) admissionAnswer {
	switch {
	case kind == PrimitiveAny:
		return admitted()
	case value.Kind == ValueNull:
		return refused()
	default:
		return admissionAnswer{admission: CheckPrimitiveValue(kind, *value)}
	}
}

// enumAnswer judges value against an enum and its bounds. A flags enum may
// combine members, so a value it does not list is unknown, and an open enum
// judges one by its value kind.
func (reader *ValueChecker) enumAnswer(enum *Enum, value *Value, depth int, judgmentsLeft *int) admissionAnswer {
	bounds := constraintsAnswer(enum.Constraints, value, depth, reader.patterns, judgmentsLeft)
	members, read := reader.enums[enum]
	if !read {
		members = readEnumMembers(enum.Members)
		reader.enums[enum] = members
	}
	member := members.judge(value, depth, judgmentsLeft)
	switch {
	case member.admission == MatchValid:
		return bounds
	case enum.Flags:
		return bounds.and(undecided())
	case enum.Closed:
		return bounds.and(member)
	default:
		return bounds.and(primitiveAnswer(enum.ValueType, value))
	}
}

// listAnswer judges value against a list.
func (call *admissionCall) listAnswer(list *List, value *Value, depth int) admissionAnswer {
	if value.Kind != ValueList {
		return kindRefused(list)
	}
	judged := constraintsAnswer(list.Constraints, value, depth, call.reader.patterns, &call.judgmentsLeft)
	if list.Encoding.Encodes() {
		judged = judged.and(askEncoding(call.reader.sourceFormats, list.Encoding, value))
	}
	for i := range value.List {
		judged = judged.and(call.judgeRef(list.ElementType, &value.List[i], depth+1))
		if call.judgmentsLeft < 0 {
			return undecided()
		}
	}
	return judged
}

// tupleAnswer judges value against a tuple.
func (call *admissionCall) tupleAnswer(tuple *Tuple, value *Value, depth int) admissionAnswer {
	if value.Kind != ValueList {
		return kindRefused(tuple)
	}
	judged := constraintsAnswer(tuple.Constraints, value, depth, call.reader.patterns, &call.judgmentsLeft)
	for i := range value.List {
		element := tuple.Rest
		if i < len(tuple.ElementTypes) {
			element = &tuple.ElementTypes[i]
		}
		if element == nil {
			return refused()
		}
		judged = judged.and(call.judgeRef(*element, &value.List[i], depth+1))
		if call.judgmentsLeft < 0 {
			return undecided()
		}
	}
	return judged
}

// mapAnswer judges value against a map.
func (call *admissionCall) mapAnswer(mapType *Map, value *Value, depth int) admissionAnswer {
	if value.Kind != ValueObject {
		return kindRefused(mapType)
	}
	judged := constraintsAnswer(mapType.Constraints, value, depth, call.reader.patterns, &call.judgmentsLeft)
	for i := range value.Object {
		judged = judged.and(call.keyAnswer(mapType.Key, value.Object[i].Name, depth))
		judged = judged.and(call.judgeRef(mapType.Value, &value.Object[i].Value, depth+1))
		if call.judgmentsLeft < 0 {
			return undecided()
		}
	}
	return judged
}

// keyAnswer judges a member's name against the key type key, admitted where
// it is nil, the one spelling of string keys.
func (call *admissionCall) keyAnswer(key *TypeRef, name string, depth int) admissionAnswer {
	if key == nil {
		return admitted()
	}
	return call.judgeRef(*key, &Value{Kind: ValueString, String: name}, depth+1)
}

// kindRefused is a container's or a model's answer on a value of another
// kind: no, but unknown where a heuristic gave the node its shape
// (Provenance.Inferred), since the source may admit values of every kind.
func kindRefused(node TypeDef) admissionAnswer {
	if node.Common().Provenance.Inferred != "" {
		return undecided()
	}
	return refused()
}
