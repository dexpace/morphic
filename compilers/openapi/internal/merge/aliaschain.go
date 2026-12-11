// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// AliasChainAnswerMemos holds merge's answers about a run's alias chains, each
// chain read once for the run however many models and fields ask. Of a chain's
// end it holds only what compile/alias-base-rewritten guards, its ID and kind
// and a primitive's kind, reading the rest when asked. Like its index, it is
// not safe for concurrent use.
type AliasChainAnswerMemos struct {
	node  ir.TypeLookup
	index *ir.AliasChainIndex
	// walk is the first asker's, whose Admits reads a site in the site's own
	// document, so its answer is a function of the site and the kind alone.
	walk FieldDeclarationContext
	// endsOnTopType answers whether a chain ends on the top type with every
	// alias on it adding nothing; kindsBoundBeside the kinds the bounds an
	// alias on a chain holds apply to; aliasesAdd what the aliases between two
	// aliases add beyond their Bases.
	endsOnTopType    *ir.AliasChainValues[bool]
	kindsBoundBeside *ir.AliasChainValues[typeformat.JSONInstanceKinds]
	aliasesAdd       *aliasRunSummaries[aliasAdds]
	// admissionsByKind holds, by kind of instance, what a chain's aliases say of an
	// instance of that kind (admissionThrough), each built on first use.
	admissionsByKind [InstanceNull + 1]*ir.AliasChainValues[instanceAdmission]
	// kindWalkEnds answers where the kind walk from each type ends
	// (registry.kindOf), and aliasViews summarizes what view reads.
	kindWalkEnds *ir.AliasChainValues[kindWalkEnd]
	aliasViews   *aliasRunSummaries[aliasView]
}

// endsOnTopTypeStep implements ir.AliasChainStep for endsOnTopType.
type endsOnTopTypeStep struct{}

// AtEnd reports whether typeDef is the top type.
func (endsOnTopTypeStep) AtEnd(_ ir.TypeID, typeDef ir.TypeDef) bool { return isTop(typeDef) }

// FromNext keeps true only when scalar adds nothing beyond its Base.
func (endsOnTopTypeStep) FromNext(scalar *ir.Scalar, next bool) bool {
	return next && aliasAddsNothingBeyondBase(scalar)
}

// kindsBoundBesideStep implements ir.AliasChainStep for kindsBoundBeside.
type kindsBoundBesideStep struct{}

// AtEnd returns no bound kinds at the chain end.
func (kindsBoundBesideStep) AtEnd(ir.TypeID, ir.TypeDef) typeformat.JSONInstanceKinds { return 0 }

// FromNext unions scalar's bound kinds with next.
func (kindsBoundBesideStep) FromNext(scalar *ir.Scalar, next typeformat.JSONInstanceKinds) typeformat.JSONInstanceKinds {
	return next | boundKinds(scalar.Constraints)
}

// kindWalkEndStep implements ir.AliasChainStep for kindWalkEnd.
type kindWalkEndStep struct {
	lookup ir.TypeLookup
}

// AtEnd reads the end of the kind walk at a chain's end.
func (kindWalkEndStep) AtEnd(id ir.TypeID, typeDef ir.TypeDef) kindWalkEnd {
	return kindWalkEndAtChainEnd(id, typeDef)
}

// FromNext steps the kind walk across scalar.
func (step kindWalkEndStep) FromNext(scalar *ir.Scalar, next kindWalkEnd) kindWalkEnd {
	return kindWalkEndFrom(step.lookup, scalar, next)
}

// instanceAdmissionStep implements ir.AliasChainStep for instanceAdmission.
type instanceAdmissionStep struct {
	walk FieldDeclarationContext
	kind JSONInstanceKind
}

// AtEnd returns admitting and saying nothing for the end, whose own answer is
// read when asked.
func (instanceAdmissionStep) AtEnd(ir.TypeID, ir.TypeDef) instanceAdmission {
	return instanceAdmission{admits: true, saysNothing: true}
}

// FromNext combines scalar's source admission for step.kind with next.
func (step instanceAdmissionStep) FromNext(scalar *ir.Scalar, next instanceAdmission) instanceAdmission {
	admission, _ := sourceAdmission(step.walk, scalar.Provenance, step.kind)
	out := instanceAdmission{none: next.none || admission == AdmitsNoneOfKind}
	if next.admits && admission == AdmitsEveryOfKind {
		out.admits, out.saysNothing = true, next.saysNothing && aliasAddsNothingBeyondBase(scalar)
	}
	return out
}

// NewAliasChainAnswerMemos returns the memos of the chains index reads,
// reading every type through node, the lookup index is built over, and asking
// walk whether a site admits an instance of a kind.
func NewAliasChainAnswerMemos(node ir.TypeLookup, index *ir.AliasChainIndex, walk FieldDeclarationContext) *AliasChainAnswerMemos {
	memos := &AliasChainAnswerMemos{node: node, index: index, walk: walk}
	memos.endsOnTopType = ir.NewAliasChainValues[bool](index, endsOnTopTypeStep{})
	memos.kindsBoundBeside = ir.NewAliasChainValues[typeformat.JSONInstanceKinds](index, kindsBoundBesideStep{})
	memos.aliasesAdd = newAliasRunSummaries(index, node, addsOfAlias, combineAdds)
	memos.aliasViews = newAliasRunSummaries(index, node, viewOfAlias, combineViews)
	memos.kindWalkEnds = ir.NewAliasChainValues[kindWalkEnd](index, kindWalkEndStep{lookup: node})
	return memos
}

// aliasAdds is what a run of aliases down a chain adds beyond their Bases:
// whether one admits null in its Base, and whether one says more than its Base
// (aliasAddsNothingBeyondBase).
type aliasAdds struct {
	null, saysMore bool
}

// addsOfAlias is what scalar alone adds.
func addsOfAlias(scalar *ir.Scalar) aliasAdds {
	return aliasAdds{null: scalar.Base.Nullable, saysMore: !aliasAddsNothingBeyondBase(scalar)}
}

// combineAdds is what two adjacent runs add together.
func combineAdds(near, far aliasAdds) aliasAdds {
	return aliasAdds{null: near.null || far.null, saysMore: near.saysMore || far.saysMore}
}

// instanceAdmission is what a chain says of an instance of one kind: whether
// every site of it, its end a structure, admits every instance of the kind,
// and whether each of them says nothing beyond its Base; and whether a site of
// it admits none.
type instanceAdmission struct {
	admits, saysNothing, none bool
}

// admissionOf returns the memos' answers for an instance of kind, read from one
// node on its chain through the aliases after it, built on first use. A chain's
// end answers as admitting and saying nothing here: its own answer is read when
// asked (admissionThrough), since a settlement may rewrite what a model end
// holds.
func (memos *AliasChainAnswerMemos) admissionOf(kind JSONInstanceKind) *ir.AliasChainValues[instanceAdmission] {
	if values := memos.admissionsByKind[kind]; values != nil {
		return values
	}
	values := ir.NewAliasChainValues[instanceAdmission](memos.index, instanceAdmissionStep{walk: memos.walk, kind: kind})
	memos.admissionsByKind[kind] = values
	return values
}

// admissionThrough returns what the chain from id says of an instance of
// kind: what its aliases say, read once a run, and what the node it ends on
// says, read as it is now. It is false where the chain repeats a type or names
// one the registry lacks.
func (memos *AliasChainAnswerMemos) admissionThrough(id ir.TypeID, kind JSONInstanceKind) (instanceAdmission, bool) {
	aliases, read := memos.admissionOf(kind).ValueFor(id)
	if !read || !aliases.admits {
		return instanceAdmission{none: aliases.none}, read
	}
	end, _ := memos.index.End(id)
	node, held := memos.node(end)
	if _, literal := node.(*ir.Literal); literal {
		// A literal judged here holds a value of another kind than the one
		// asked (classify), so it admits none of it.
		return instanceAdmission{none: true}, true
	}
	if !held || ir.IsNilTypeDef(node) || !isStructural(node) {
		return instanceAdmission{}, true
	}
	switch own, _ := sourceAdmission(memos.walk, node.Common().Provenance, kind); own {
	case AdmitsNoneOfKind:
		return instanceAdmission{none: true}, true
	case AdmitsEveryOfKind:
		return instanceAdmission{admits: true, saysNothing: aliases.saysNothing && structureAddsNothingBeyondBase(node, false)}, true
	default:
		return instanceAdmission{}, true
	}
}

// endOf returns the node the alias scalar represents, the node its chain ends
// on, or scalar where the chain repeats a type or ends naming one the registry
// lacks, which represents itself.
func (memos *AliasChainAnswerMemos) endOf(scalar *ir.Scalar) ir.TypeDef {
	end, cyclic := memos.index.End(scalar.Base.Target)
	if cyclic {
		return scalar
	}
	node, held := memos.node(end)
	if !held || ir.IsNilTypeDef(node) {
		return scalar
	}
	return node
}

// kindWalkEnd is where the kind walk from one type ends (registry.kindOf): the
// type it ends on, none where it ends in no kind, and the first Encoding met on
// the way, which decides how a primitive's values are read.
type kindWalkEnd struct {
	end      ir.TypeID
	encoding *ir.Encoding
}

// kindAt returns where the kind walk from id ends (kindWalkEndFrom), each alias
// it passes answered once for the run. A walk reaching a type it passed
// already, a Scalar with no Base, or a type the registry lacks, ends on none.
func (memos *AliasChainAnswerMemos) kindAt(id ir.TypeID) kindWalkEnd {
	walkEnd, _ := memos.kindWalkEnds.ValueFor(id)
	return walkEnd
}

// kindWalkEndAtChainEnd is where the kind walk from typeDef, the type id names
// at a chain's end, ends: on it, but for a Scalar with no Base, which ends in
// no kind.
func kindWalkEndAtChainEnd(id ir.TypeID, typeDef ir.TypeDef) kindWalkEnd {
	if _, opaque := typeDef.(*ir.Scalar); opaque {
		return kindWalkEnd{}
	}
	return kindWalkEnd{end: id}
}

// kindWalkEndFrom is where the kind walk from the alias scalar ends, next where
// it ends from scalar's Base: next, or the type scalar's values travel as
// (travelsAs).
func kindWalkEndFrom(node func(ir.TypeID) (ir.TypeDef, bool), scalar *ir.Scalar, next kindWalkEnd) kindWalkEnd {
	if travels := travelsAs(node, scalar); travels != scalar.Base.Target {
		next = kindWalkEnd{end: travels}
	}
	if next.end != "" && scalar.Encoding.Encodes() {
		next.encoding = scalar.Encoding
	}
	return next
}

// kindWalkEndAtEnd is what a kind walk reads of the type id it ended on, found
// through node as that type is: a primitive's kind, or an enum's value
// type, and false for any other type, or none.
func kindWalkEndAtEnd(node func(ir.TypeID) (ir.TypeDef, bool), id ir.TypeID) endKind {
	typeDef, held := node(id)
	if !held || ir.IsNilTypeDef(typeDef) {
		return endKind{}
	}
	switch t := typeDef.(type) {
	case *ir.Primitive:
		return endKind{primitive: t.PrimitiveKind, read: true}
	case *ir.Enum:
		return endKind{primitive: t.ValueType, isEnum: true, read: true}
	case *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return endKind{}
}

// endKind is the primitive kind a kind walk's end gives (kindWalkEndAtEnd),
// whether the end is an enum, whose value type it is, and whether it gives one.
type endKind struct {
	primitive ir.PrimitiveKind
	isEnum    bool
	read      bool
}

// travelsAs returns the type the values of scalar are instances of: its Base,
// but for a Base its Encoding's WireType does not spell, whose values then
// travel as that type, as an instant written as its seconds is a number. A Base
// the WireType spells keeps its own kind, as bytes written as a base64 string
// do.
func travelsAs(node func(ir.TypeID) (ir.TypeDef, bool), scalar *ir.Scalar) ir.TypeID {
	if scalar.Encoding == nil || scalar.Encoding.WireType == nil {
		return scalar.Base.Target
	}
	base, baseOK := node(scalar.Base.Target)
	wire, wireOK := node(scalar.Encoding.WireType.Target)
	basePrimitive, baseIsPrimitive := base.(*ir.Primitive)
	wirePrimitive, wireIsPrimitive := wire.(*ir.Primitive)
	if !baseOK || !wireOK || !baseIsPrimitive || !wireIsPrimitive || spelledIn(basePrimitive.PrimitiveKind, wirePrimitive.PrimitiveKind) {
		return scalar.Base.Target
	}
	return scalar.Encoding.WireType.Target
}
