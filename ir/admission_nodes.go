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
	bounds    ConstraintIntersection
	encodings *encodingLink
	entries   *keptEntryLink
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

// keptEntryLink is one no_ir_home Unmodeled entry an alias chain keeps, and the
// ones beyond it.
type keptEntryLink struct {
	key   string
	entry UnmodeledEntry
	next  *keptEntryLink
}

// addAliasFacts is what an alias chain adds from scalar, given what the chain
// beyond scalar's Base adds: scalar's own facts before those.
func addAliasFacts(scalar *Scalar, next *aliasChainFacts) *aliasChainFacts {
	facts := &aliasChainFacts{
		bounds:    ConstraintIntersectionOf(scalar.Constraints).Intersect(next.bounds),
		encodings: next.encodings, entries: next.entries,
		unreadAssertion: next.unreadAssertion, rewritesWire: next.rewritesWire,
	}
	if scalar.Encoding.Encodes() {
		facts.encodings = &encodingLink{encoding: scalar.Encoding, next: facts.encodings}
		wire := scalar.Encoding.WireType
		facts.rewritesWire = facts.rewritesWire || wire != nil && wire.Target != scalar.Base.Target
	}
	keys := slices.Sorted(maps.Keys(scalar.Unmodeled))
	for _, key := range slices.Backward(keys) {
		switch entry := scalar.Unmodeled[key]; entry.Reason {
		case ReasonValidationOnly, ReasonDegradedLowering:
			facts.unreadAssertion = true
		case ReasonNoIRHome:
			facts.entries = &keptEntryLink{key: key, entry: entry, next: facts.entries}
		case ReasonVendorExtension, ReasonOutOfScope:
		}
	}
	return facts
}

// judge is what the facts decide of value as reader judges it. A yes is
// unknown where an alias keeps an entry ir cannot read or an encoding writes
// another type on the wire, as the value is then not one the types below read.
func (facts *aliasChainFacts) judge(reader *ValueAdmissionReader, value *Value, depth int) admissionAnswer {
	sourceFormats := reader.sourceFormats
	judged := intersectionAnswer(facts.bounds, value, depth, reader.patterns)
	for link := facts.encodings; link != nil; link = link.next {
		judged = judged.and(askEncoding(sourceFormats, link.encoding, value))
	}
	for link := facts.entries; link != nil; link = link.next {
		judged = judged.and(askKeptEntry(sourceFormats, link.key, link.entry, value))
	}
	if facts.unreadAssertion || facts.rewritesWire {
		judged = judged.yesToUnknown()
	}
	return judged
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
	if judged, leaf := call.reader.leafAnswer(node, value, depth); leaf {
		return judged, nil
	}
	kept := keptEntryAnswer(node.Common().Unmodeled, call.reader.sourceFormats, value)
	switch typed := node.(type) {
	case *List:
		return kept.and(call.listAnswer(typed, value, depth)), nil
	case *Tuple:
		return kept.and(call.tupleAnswer(typed, value, depth)), nil
	case *MapT:
		return kept.and(call.mapAnswer(typed, value, depth)), nil
	case *Union:
		return kept.and(constraintsAnswer(typed.Constraints, value, depth, call.reader.patterns)), call.reader.unionEdges(id, typed)
	case *Primitive, *Scalar, *Model, *Enum, *Literal, *External, *Any:
		// A model and a leaf are answered above. An opaque scalar or an
		// external type decides nothing: no alias chain ends on an alias but a
		// cyclic one, which is never judged.
	default:
	}
	return kept.and(undecided()), nil
}

// leafAnswer is what node decides of value where it is a leaf, a node no
// other type is judged through, and false for any other node.
func (reader *ValueAdmissionReader) leafAnswer(node TypeDef, value *Value, depth int) (admissionAnswer, bool) {
	var local admissionAnswer
	switch typed := node.(type) {
	case *Primitive:
		local = primitiveAnswer(typed.PrimitiveKind, value)
	case *Any:
		local = admitted()
	case *Enum:
		local = reader.enumAnswer(typed, value, depth)
	case *Literal:
		local = sameValueAnswer(&typed.Value, value, depth)
	case nil, *Scalar, *Model, *Union, *List, *MapT, *Tuple, *External:
		return admissionAnswer{}, false
	default:
	}
	return keptEntryAnswer(node.Common().Unmodeled, reader.sourceFormats, value).and(local), true
}

// primitiveAnswer judges value against a primitive kind as PrimitiveAdmits
// does, null admitted only by the top type.
func primitiveAnswer(kind PrimitiveKind, value *Value) admissionAnswer {
	switch {
	case kind == PrimitiveAny:
		return admitted()
	case value.Kind == ValueNull:
		return refused()
	default:
		return admissionAnswer{admission: PrimitiveAdmits(kind, *value)}
	}
}

// enumAnswer judges value against an enum and its bounds. A flags enum may
// combine members, so a value it does not list is unknown, and an open enum
// judges one by its value kind.
func (reader *ValueAdmissionReader) enumAnswer(enum *Enum, value *Value, depth int) admissionAnswer {
	bounds := constraintsAnswer(enum.Constraints, value, depth, reader.patterns)
	members, read := reader.enums[enum]
	if !read {
		members = readEnumMembers(enum.Members)
		reader.enums[enum] = members
	}
	member := members.judge(value, depth)
	switch {
	case member.admission == AdmitsYes:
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
	judged := constraintsAnswer(list.Constraints, value, depth, call.reader.patterns)
	if list.Encoding.Encodes() {
		judged = judged.and(askEncoding(call.reader.sourceFormats, list.Encoding, value))
	}
	for i := range value.List {
		judged = judged.and(call.judgeRef(list.ElementType, &value.List[i], depth+1))
	}
	return judged
}

// tupleAnswer judges value against a tuple.
func (call *admissionCall) tupleAnswer(tuple *Tuple, value *Value, depth int) admissionAnswer {
	if value.Kind != ValueList {
		return kindRefused(tuple)
	}
	judged := constraintsAnswer(tuple.Constraints, value, depth, call.reader.patterns)
	for i := range value.List {
		element := tuple.Rest
		if i < len(tuple.ElementTypes) {
			element = &tuple.ElementTypes[i]
		}
		if element == nil {
			return refused()
		}
		judged = judged.and(call.judgeRef(*element, &value.List[i], depth+1))
	}
	return judged
}

// mapAnswer judges value against a map.
func (call *admissionCall) mapAnswer(mapType *MapT, value *Value, depth int) admissionAnswer {
	if value.Kind != ValueObject {
		return kindRefused(mapType)
	}
	judged := constraintsAnswer(mapType.Constraints, value, depth, call.reader.patterns)
	for i := range value.Object {
		judged = judged.and(call.keyAnswer(mapType.Key, value.Object[i].Name, depth))
		judged = judged.and(call.judgeRef(mapType.Value, &value.Object[i].Value, depth+1))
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
