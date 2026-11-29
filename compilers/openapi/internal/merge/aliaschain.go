// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// AliasChainReadings is what merge reads of a run's alias chains, each read
// once for the run however many models and fields read it: its memos over an
// ir.AliasChainIndex, one per question, the kind each type's values are read
// as, and the joins of what the aliases between two add, which view reads. A
// run builds one and every Merger of the run reads it (Merger.AliasChainReadings),
// so it holds nothing one model's fold decides. Like its index, it is not safe
// for concurrent use.
type AliasChainReadings struct {
	node  func(ir.TypeID) (ir.TypeDef, bool)
	index *ir.AliasChainIndex
	// walk is the first asker's, whose Admits reads a site in the site's own
	// document, so its answer is a function of the site and the kind alone.
	walk FieldDeclarationContext
	// top answers whether a chain, read from its second link, stands for the
	// top type (registry.topAt), and bounded whether an alias on it holds
	// bounds (boundsBeside); adds joins what the aliases between two links add
	// beyond their Bases (standsFor).
	top     *ir.AliasChainAnswers[bool]
	bounded *ir.AliasChainAnswers[bool]
	adds    *ir.AliasChainSegmentJoins[aliasAdds]
	// admits holds, by kind of instance, what a chain says of an instance of
	// that kind (againstOtherInstance), each built on first use.
	admits [InstanceNull + 1]*ir.AliasChainAnswers[instanceAdmission]
	// kinds is the kind each type's values are read as, by the type a walk
	// starts at (registry.kindOf), and views the joins view reads.
	kinds map[ir.TypeID]kindLink
	views *ir.AliasChainSegmentJoins[aliasView]
}

// NewAliasChainReadings returns the readings of the chains index reads,
// reading every type through node, the lookup index is built over, and asking
// walk whether a site admits an instance of a kind.
func NewAliasChainReadings(node func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex, walk FieldDeclarationContext) *AliasChainReadings {
	readings := &AliasChainReadings{node: node, index: index, walk: walk, kinds: map[ir.TypeID]kindLink{}}
	readings.top = ir.NewAliasChainAnswers(index, func(_ ir.TypeID, typeDef ir.TypeDef) bool { return isTop(typeDef) },
		func(scalar *ir.Scalar, next bool) bool { return next && aliasAddsNothingBeyondBase(scalar, false) })
	readings.bounded = ir.NewAliasChainAnswers(index, func(ir.TypeID, ir.TypeDef) bool { return false },
		func(scalar *ir.Scalar, next bool) bool { return next || scalar.Constraints != nil })
	readings.adds = ir.NewAliasChainSegmentJoins(index, linkAdds, joinAdds)
	readings.views = ir.NewAliasChainSegmentJoins(index, linkView, joinViews)
	return readings
}

// aliasAdds is what a run of aliases down a chain adds beyond their Bases:
// whether one admits null in its Base, and whether one says more than its Base
// (aliasAddsNothingBeyondBase).
type aliasAdds struct {
	null, says bool
}

// linkAdds is what scalar alone adds.
func linkAdds(scalar *ir.Scalar) aliasAdds {
	return aliasAdds{null: scalar.Base.Nullable, says: !aliasAddsNothingBeyondBase(scalar, false)}
}

// joinAdds is what two adjacent runs add together.
func joinAdds(near, far aliasAdds) aliasAdds {
	return aliasAdds{null: near.null || far.null, says: near.says || far.says}
}

// instanceAdmission is what a chain says of an instance of one kind, read from
// one link to its end: whether its end is a structure and every site from that
// link down admits every instance of the kind (FieldDeclarationContext.Admits),
// and whether each of them says nothing beyond its Base, none carried.
type instanceAdmission struct {
	admits, saysNothing bool
}

// admissionOf returns the readings' answers for an instance of kind, built on
// first use.
func (readings *AliasChainReadings) admissionOf(kind JSONInstanceKind) *ir.AliasChainAnswers[instanceAdmission] {
	if answers := readings.admits[kind]; answers != nil {
		return answers
	}
	answers := ir.NewAliasChainAnswers(readings.index,
		func(_ ir.TypeID, typeDef ir.TypeDef) instanceAdmission {
			admits := isStructural(typeDef) && sourceAdmits(readings.walk, typeDef.Common().Provenance, kind)
			return instanceAdmission{admits: admits, saysNothing: admits && structureAddsNothingBeyondBase(typeDef, false)}
		},
		func(scalar *ir.Scalar, next instanceAdmission) instanceAdmission {
			if !next.admits || !sourceAdmits(readings.walk, scalar.Provenance, kind) {
				return instanceAdmission{}
			}
			return instanceAdmission{admits: true, saysNothing: next.saysNothing && aliasAddsNothingBeyondBase(scalar, false)}
		})
	readings.admits[kind] = answers
	return answers
}

// endOf returns the node td stands for: td itself where it is no alias, else
// the node its chain ends on, or td where the chain repeats a type or ends
// naming one the registry lacks, which stands for itself.
func (readings *AliasChainReadings) endOf(td ir.TypeDef) ir.TypeDef {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return td
	}
	end, _, cyclic := readings.index.ChainEnd(scalar.Base.Target)
	if cyclic {
		return td
	}
	node, held := readings.node(end)
	if !held || ir.IsNilTypeDef(node) {
		return td
	}
	return node
}

// kindLink is what one type a kind walk passes says (registry.kindOf): the
// kind the walk from it ends in, where it ends in one, read as an enum's
// values or a primitive's, and the first Encoding the walk meets on the way,
// which decides how a primitive's values are read.
type kindLink struct {
	primitive ir.PrimitiveKind
	enum, ok  bool
	encoding  *ir.Encoding
}

// kindAt returns what the kind walk from id reads, each type it passes kept as
// the start of a walk of its own, so a chain is walked once for the run. A walk
// meeting a type it passed already, or one the registry lacks, ends in no
// kind.
func (readings *AliasChainReadings) kindAt(id ir.TypeID) kindLink {
	if link, read := readings.kinds[id]; read {
		return link
	}
	var path []*ir.Scalar
	var ids []ir.TypeID
	onPath := map[ir.TypeID]bool{}
	end := kindLink{}
	for {
		if link, read := readings.kinds[id]; read {
			end = link
			break
		}
		td, held := readings.node(id)
		if !held || onPath[id] {
			break
		}
		scalar, isScalar := td.(*ir.Scalar)
		if !isScalar {
			end = kindLinkAtEnd(td)
			readings.kinds[id] = end
			break
		}
		if scalar.Base == nil {
			readings.kinds[id] = kindLink{}
			break
		}
		onPath[id] = true
		path, ids = append(path, scalar), append(ids, id)
		id = readings.travelsAs(scalar)
	}
	for i, scalar := range slices.Backward(path) {
		if end.ok && scalar.Encoding != nil {
			end.encoding = scalar.Encoding
		}
		readings.kinds[ids[i]] = end
	}
	if len(ids) > 0 {
		return readings.kinds[ids[0]]
	}
	return end
}

// kindLinkAtEnd is what a kind walk reads of td, the first type it meets that
// is no Scalar: a primitive's kind, an enum's value type, or no kind.
func kindLinkAtEnd(td ir.TypeDef) kindLink {
	switch t := td.(type) {
	case *ir.Primitive:
		return kindLink{primitive: t.PrimitiveKind, ok: true}
	case *ir.Enum:
		return kindLink{primitive: t.ValueType, enum: true, ok: true}
	default:
		return kindLink{}
	}
}

// travelsAs returns the type the values of scalar are instances of: its Base,
// but for a Base its Encoding's WireType does not spell, whose values then
// travel as that type, as an instant written as its seconds is a number. A Base
// the WireType spells keeps its own kind, as bytes written as a base64 string
// do.
func (readings *AliasChainReadings) travelsAs(scalar *ir.Scalar) ir.TypeID {
	if scalar.Encoding == nil || scalar.Encoding.WireType == nil {
		return scalar.Base.Target
	}
	base, baseOK := readings.node(scalar.Base.Target)
	wire, wireOK := readings.node(scalar.Encoding.WireType.Target)
	bp, baseIsPrimitive := base.(*ir.Primitive)
	wp, wireIsPrimitive := wire.(*ir.Primitive)
	if !baseOK || !wireOK || !baseIsPrimitive || !wireIsPrimitive || spelledIn(bp.PrimitiveKind, wp.PrimitiveKind) {
		return scalar.Base.Target
	}
	return scalar.Encoding.WireType.Target
}
