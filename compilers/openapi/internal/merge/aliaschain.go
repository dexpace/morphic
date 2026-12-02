// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// AliasChainReadings is what merge reads of a run's alias chains, each read
// once for the run however many models and fields read it: its memos over an
// ir.AliasChainIndex, one per question, where each kind walk ends, and the
// joins of what the aliases between two add, which view reads. Every Merger of
// a run reads one (Merger.AliasChainReadings). Of a chain's end it holds only
// what compile/alias-base-rewritten guards, its ID and kind and a primitive's
// kind, reading the rest when asked. Like its index, it is not safe for
// concurrent use.
type AliasChainReadings struct {
	node  func(ir.TypeID) (ir.TypeDef, bool)
	index *ir.AliasChainIndex
	// walk is the first asker's, whose Admits reads a site in the site's own
	// document, so its answer is a function of the site and the kind alone.
	walk FieldDeclarationContext
	// endsOnTopType answers whether a chain, read from its second alias, ends
	// on the top type with every alias on it adding nothing (registry.topAt);
	// kindsBoundBeside the kinds the bounds an alias on a chain holds apply to
	// (boundsBeside); aliasesAdd what the aliases between two aliases add
	// beyond their Bases (relateAliasChainTo).
	endsOnTopType    *ir.AliasChainAnswers[bool]
	kindsBoundBeside *ir.AliasChainAnswers[typeformat.JSONInstanceKinds]
	aliasesAdd       *aliasRunSummaries[aliasAdds]
	// admissionsByKind holds, by kind of instance, what a chain's aliases say of an
	// instance of that kind (admissionThrough), each built on first use.
	admissionsByKind [InstanceNull + 1]*ir.AliasChainAnswers[instanceAdmission]
	// kindWalkEnds answers where the kind walk from each type ends
	// (registry.kindOf), and aliasViews summarizes what view reads.
	kindWalkEnds *ir.AliasChainAnswers[kindWalkEnd]
	aliasViews   *aliasRunSummaries[aliasView]
}

// NewAliasChainReadings returns the readings of the chains index reads,
// reading every type through node, the lookup index is built over, and asking
// walk whether a site admits an instance of a kind.
func NewAliasChainReadings(node func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex, walk FieldDeclarationContext) *AliasChainReadings {
	readings := &AliasChainReadings{node: node, index: index, walk: walk}
	readings.endsOnTopType = ir.NewAliasChainAnswers(index, func(_ ir.TypeID, typeDef ir.TypeDef) bool { return isTop(typeDef) },
		func(scalar *ir.Scalar, next bool) bool { return next && aliasAddsNothingBeyondBase(scalar) })
	readings.kindsBoundBeside = ir.NewAliasChainAnswers(index, func(ir.TypeID, ir.TypeDef) typeformat.JSONInstanceKinds { return 0 },
		func(scalar *ir.Scalar, next typeformat.JSONInstanceKinds) typeformat.JSONInstanceKinds {
			return next | boundKinds(scalar.Constraints)
		})
	readings.aliasesAdd = newAliasRunSummaries(index, node, addsOfAlias, combineAdds)
	readings.aliasViews = newAliasRunSummaries(index, node, viewOfAlias, combineViews)
	readings.kindWalkEnds = ir.NewAliasChainAnswers(index, kindWalkEndAtChainEnd, func(scalar *ir.Scalar, next kindWalkEnd) kindWalkEnd {
		return kindWalkEndFrom(node, scalar, next)
	})
	return readings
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
// every site of it admits every instance of the kind
// (FieldDeclarationContext.Admits), its end a structure, and whether each of
// them says nothing beyond its Base, none carried; and whether a site of it
// admits none.
type instanceAdmission struct {
	admits, saysNothing, none bool
}

// admissionOf returns the readings' answers for an instance of kind, read from
// one link through the aliases of its chain, built on first use. A chain's end
// answers as admitting and saying nothing here: its own answer is read when
// asked (admissionThrough), since a settlement may rewrite what a model end
// holds.
func (readings *AliasChainReadings) admissionOf(kind JSONInstanceKind) *ir.AliasChainAnswers[instanceAdmission] {
	if answers := readings.admissionsByKind[kind]; answers != nil {
		return answers
	}
	answers := ir.NewAliasChainAnswers(readings.index,
		func(ir.TypeID, ir.TypeDef) instanceAdmission {
			return instanceAdmission{admits: true, saysNothing: true}
		},
		func(scalar *ir.Scalar, next instanceAdmission) instanceAdmission {
			admission, _ := sourceAdmission(readings.walk, scalar.Provenance, kind)
			out := instanceAdmission{none: next.none || admission == AdmitsNoneOfKind}
			if next.admits && admission == AdmitsEveryOfKind {
				out.admits, out.saysNothing = true, next.saysNothing && aliasAddsNothingBeyondBase(scalar)
			}
			return out
		})
	readings.admissionsByKind[kind] = answers
	return answers
}

// admissionThrough returns what the chain from id says of an instance of
// kind: what its aliases say, read once a run, and what the node it ends on
// says, read as it is now: admitting every instance, none, or neither
// shown. It is false where the chain repeats a type or names one the registry
// lacks.
func (readings *AliasChainReadings) admissionThrough(id ir.TypeID, kind JSONInstanceKind) (instanceAdmission, bool) {
	aliases, read := readings.admissionOf(kind).AnswerFor(id)
	if !read || !aliases.admits {
		return instanceAdmission{none: aliases.none}, read
	}
	end, _ := readings.index.End(id)
	node, held := readings.node(end)
	if _, literal := node.(*ir.Literal); literal {
		// A literal judged here holds a value of another kind than the one
		// asked (classify), so it admits none of it.
		return instanceAdmission{none: true}, true
	}
	if !held || ir.IsNilTypeDef(node) || !isStructural(node) {
		return instanceAdmission{}, true
	}
	switch own, _ := sourceAdmission(readings.walk, node.Common().Provenance, kind); own {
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
func (readings *AliasChainReadings) endOf(scalar *ir.Scalar) ir.TypeDef {
	end, cyclic := readings.index.End(scalar.Base.Target)
	if cyclic {
		return scalar
	}
	node, held := readings.node(end)
	if !held || ir.IsNilTypeDef(node) {
		return scalar
	}
	return node
}

// kindWalkEnd is where the kind walk from one type ends (registry.kindOf): the
// type it ends on, none where it ends in no kind, and the first Encoding it
// meets on the way, which decides how a primitive's values are read. What the
// end is, a primitive or an enum, is read when asked (kindWalkEndAtEnd).
type kindWalkEnd struct {
	end      ir.TypeID
	encoding *ir.Encoding
}

// kindAt returns where the kind walk from id ends (kindWalkEndFrom), each alias
// it passes answered once for the run. A walk meeting a type it passed
// already, a Scalar with no Base, or a type the registry lacks, ends on none.
func (readings *AliasChainReadings) kindAt(id ir.TypeID) kindWalkEnd {
	link, _ := readings.kindWalkEnds.AnswerFor(id)
	return link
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
// it ends from scalar's Base: next, or, where scalar's values travel as the
// type its Encoding's WireType names (travelsAs), that type; scalar's
// Encoding, where it encodes, is the first met on the way to a type the walk
// ends on.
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
	default:
		return endKind{}
	}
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
