// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"maps"
	"slices"
)

// aliasChainFacts is what an alias chain adds to the type it ends on, nearest
// alias first: the intersection of its bounds, the encodings and no_ir_home
// entries its aliases keep, whether one keeps an entry validating what the IR
// does not model, and whether one's encoding writes another type on the wire.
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

// keptEntryLink is one no_ir_home entry an alias chain keeps, and the ones
// beyond it.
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

// judge is what the facts decide of value as reader judges it: its bounds,
// each encoding and kept entry as the reader's source format judges it, and a
// yes unknown where an alias keeps an entry ir cannot read. Where an encoding
// writes another type on the wire, the value is not one the types below read,
// so only a no stands.
func (facts *aliasChainFacts) judge(reader *ValueAdmissionReader, value *Value, depth int) verdict {
	sourceFormats := reader.sourceFormats
	judged := intersectionVerdict(facts.bounds, value, depth, reader.patterns)
	for link := facts.encodings; link != nil; link = link.next {
		judged = judged.and(askEncoding(sourceFormats, link.encoding, value))
	}
	for link := facts.entries; link != nil; link = link.next {
		judged = judged.and(askKeptEntry(sourceFormats, link.key, link.entry, value))
	}
	if facts.unreadAssertion || facts.rewritesWire {
		judged = judged.capped()
	}
	return judged
}

// localVerdict is what the node at id decides of value itself, and the edges
// to the types judged against the same value node: a union's variants, a
// model's unflattened composition entries. A node the registry does not hold,
// an opaque scalar and an external type decide nothing ir reads.
func (call *admissionCall) localVerdict(id TypeID, node TypeDef, value *Value, depth int) (verdict, []admissionEdge) {
	if node == nil {
		return undecided(), nil
	}
	if _, isModel := node.(*Model); isModel {
		return call.modelVerdict(id, value, depth)
	}
	if judged, leaf := call.reader.leafVerdict(node, value, depth); leaf {
		return judged, nil
	}
	kept := keptEntryVerdict(node.Common().Unmodeled, call.reader.sourceFormats, value)
	switch typed := node.(type) {
	case *List:
		return kept.and(call.listVerdict(typed, value, depth)), nil
	case *Tuple:
		return kept.and(call.tupleVerdict(typed, value, depth)), nil
	case *MapT:
		return kept.and(call.mapVerdict(typed, value, depth)), nil
	case *Union:
		return kept.and(constraintsVerdict(typed.Constraints, value, depth, call.reader.patterns)), call.reader.unionEdges(id, typed)
	default:
		// An opaque scalar or an external type: no alias chain ends on an
		// alias but a cyclic one, which is never judged.
		return kept.and(undecided()), nil
	}
}

// leafVerdict is what node decides of value where it is a leaf, a node no
// other type is judged through: a primitive, the top type, an enum or a
// literal, each beside the entries it keeps. It reports false for any other
// node.
func (reader *ValueAdmissionReader) leafVerdict(node TypeDef, value *Value, depth int) (verdict, bool) {
	var local verdict
	switch typed := node.(type) {
	case *Primitive:
		local = primitiveVerdict(typed.PrimitiveKind, value)
	case *Any:
		local = admitted()
	case *Enum:
		local = reader.enumVerdict(typed, value, depth)
	case *Literal:
		local = sameValueVerdict(&typed.Value, value, depth)
	default:
		return verdict{}, false
	}
	return keptEntryVerdict(node.Common().Unmodeled, reader.sourceFormats, value).and(local), true
}

// primitiveVerdict judges value against a primitive kind: null only for the
// top type, and any other value as PrimitiveAdmits judges it, unknown where it
// holds no judge of the kind.
func primitiveVerdict(kind PrimitiveKind, value *Value) verdict {
	switch {
	case kind == PrimitiveAny:
		return admitted()
	case value.Kind == ValueNull:
		return refused()
	default:
		return verdict{admission: PrimitiveAdmits(kind, *value)}
	}
}

// enumVerdict judges value against an enum: a listed member admits it and its
// bounds judge it; a closed enum refuses any other, a flags enum may combine
// members and so answers unknown, and an open enum judges another by its value
// kind and its bounds. The members are read once for the reader's life
// (enumMembers), and a value is looked up among them.
func (reader *ValueAdmissionReader) enumVerdict(enum *Enum, value *Value, depth int) verdict {
	bounds := constraintsVerdict(enum.Constraints, value, depth, reader.patterns)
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
		return bounds.and(primitiveVerdict(enum.ValueType, value))
	}
}

// listVerdict judges value against a list: a list value whose elements its
// element type admits, held to its bounds and its encoding.
func (call *admissionCall) listVerdict(list *List, value *Value, depth int) verdict {
	if value.Kind != ValueList {
		return kindRefused(list)
	}
	judged := constraintsVerdict(list.Constraints, value, depth, call.reader.patterns)
	if list.Encoding.Encodes() {
		judged = judged.and(askEncoding(call.reader.sourceFormats, list.Encoding, value))
	}
	for i := range value.List {
		judged = judged.and(call.judgeRef(list.ElementType, &value.List[i], depth+1))
	}
	return judged
}

// tupleVerdict judges value against a tuple: a list value whose elements its
// positions type, those past them Rest, which refuses any where it is nil,
// held to its bounds.
func (call *admissionCall) tupleVerdict(tuple *Tuple, value *Value, depth int) verdict {
	if value.Kind != ValueList {
		return kindRefused(tuple)
	}
	judged := constraintsVerdict(tuple.Constraints, value, depth, call.reader.patterns)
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

// mapVerdict judges value against a map: an object value whose keys its key
// type admits, a string key where it has none, and whose members its value
// type admits, held to its bounds.
func (call *admissionCall) mapVerdict(mapType *MapT, value *Value, depth int) verdict {
	if value.Kind != ValueObject {
		return kindRefused(mapType)
	}
	judged := constraintsVerdict(mapType.Constraints, value, depth, call.reader.patterns)
	for i := range value.Object {
		judged = judged.and(call.keyVerdict(mapType.Key, value.Object[i].Name, depth))
		judged = judged.and(call.judgeRef(mapType.Value, &value.Object[i].Value, depth+1))
	}
	return judged
}

// keyVerdict judges a member's name against the key type key, admitted where
// it is nil, the one spelling of string keys.
func (call *admissionCall) keyVerdict(key *TypeRef, name string, depth int) verdict {
	if key == nil {
		return admitted()
	}
	return call.judgeRef(*key, &Value{Kind: ValueString, String: name}, depth+1)
}

// kindRefused is a container's or a model's verdict on a value of another
// kind: no, but unknown where a heuristic gave the node its shape
// (Provenance.Inferred), since the source may admit values of every kind.
func kindRefused(node TypeDef) verdict {
	if node.Common().Provenance.Inferred != "" {
		return undecided()
	}
	return refused()
}
