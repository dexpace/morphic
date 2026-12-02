// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"maps"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// view returns the node the judgment compares, and the builder builds from, for
// td (docs/compilers/openapi.md#allof-redeclared-property): td, or, for a chain
// of aliases ending in an enum, a const, a Scalar, a list, a map or a tuple, a
// copy of that node holding what the chain adds, read down to stop, where the
// alias naming stop is the node, as where the chain ends on a primitive. A
// chain giving an encoding or bounds no one value states, or keeping a
// reference under Unmodeled, is td. What the aliases add is one combination
// (AliasChainAnswerMemos.views), costing a logarithm of the chain.
func (r registryReader) view(typeDef ir.TypeDef, stop ir.TypeID) ir.TypeDef {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return typeDef
	}
	memos := r.chainAnswerMemos(nil)
	if stop != "" {
		if out, read := memos.viewDownTo(scalar, stop); read {
			return out
		}
	}
	if end := memos.primitiveEnd(scalar); end != "" {
		out, _ := memos.viewDownTo(scalar, end)
		return out
	}
	return memos.viewToEnd(scalar)
}

// primitiveEnd returns the primitive scalar's chain ends on, and "" where it
// ends on any other type, repeats one or names one the registry lacks.
func (memos *AliasChainAnswerMemos) primitiveEnd(scalar *ir.Scalar) ir.TypeID {
	end, cyclic := memos.index.End(scalar.Base.Target)
	if cyclic {
		return ""
	}
	node, held := memos.node(end)
	if _, primitive := node.(*ir.Primitive); !held || !primitive {
		return ""
	}
	return end
}

// viewDownTo is the view of scalar read down to stop: the alias naming stop,
// holding what every alias from scalar to it adds, that one among them, but for
// the encoding of the alias naming stop, which the node itself holds. It is
// false where stop is no node on scalar's chain, which reads as no stop.
func (memos *AliasChainAnswerMemos) viewDownTo(scalar *ir.Scalar, stop ir.TypeID) (ir.TypeDef, bool) {
	if scalar.Base.Target == stop {
		return scalar, true
	}
	below, reaches := memos.aliasViews.summaryBetween(scalar.Base.Target, stop)
	if !reaches {
		return nil, false
	}
	combined := combineViews(viewOfAlias(scalar), below)
	if combined.references || combined.encodedBefore {
		return scalar, true
	}
	bounds := combined.lastBounds.Intersect(combined.bounds)
	if len(bounds.DisagreeingKeywords()) > 0 {
		return scalar, true
	}
	out := *combined.last
	out.TypeCommon, out.Constraints = viewCommon(combined.common, scalar, out.ID), bounds.AgreedConstraints()
	return &out, true
}

// viewToEnd is the view of scalar read to the end of its chain, a node of no
// primitive kind: a copy of it holding what every alias of the chain adds,
// beside what it holds itself.
func (memos *AliasChainAnswerMemos) viewToEnd(scalar *ir.Scalar) ir.TypeDef {
	end, cyclic := memos.index.End(scalar.Base.Target)
	node, held := memos.node(end)
	if cyclic || !held || ir.IsNilTypeDef(node) || keepsReference(node) {
		return scalar
	}
	combined := viewOfAlias(scalar)
	if scalar.Base.Target != end {
		// The end of an acyclic chain is a node on it, so the combination
		// reads.
		below, _ := memos.aliasViews.summaryBetween(scalar.Base.Target, end)
		combined = combineViews(combined, below)
	}
	if combined.references || combined.encodedBefore || combined.encodedLast {
		return scalar
	}
	intersected := ir.ConstraintIntersectionOf(boundsOf(node)).Intersect(combined.bounds.Intersect(combined.lastBounds))
	if len(intersected.DisagreeingKeywords()) > 0 {
		return scalar
	}
	bounds, ok := endBounds(node, intersected.AgreedConstraints())
	if !ok {
		return scalar
	}
	common := viewCommon(nearerCommon(combined.common, *node.Common()), scalar, node.Common().ID)
	if typeDef, ok := viewOf(node, common, bounds); ok {
		return typeDef
	}
	return scalar
}

// aliasView is what a run of aliases down a chain adds, nearest first, as view
// reads it: the bounds of all but the last and the last's own, which view intersects
// in the order the merge always has, the end's or the stop's first; the
// TypeCommon a reference to the first reads (nearerCommon); whether any keeps a
// reference under Unmodeled; whether any but the last, and the last, gives an
// encoding; and the last alias itself.
type aliasView struct {
	bounds, lastBounds         ir.ConstraintIntersection
	common                     ir.TypeCommon
	last                       *ir.Scalar
	references                 bool
	encodedBefore, encodedLast bool
}

// viewOfAlias is what scalar alone adds.
func viewOfAlias(scalar *ir.Scalar) aliasView {
	return aliasView{lastBounds: ir.ConstraintIntersectionOf(scalar.Constraints), common: scalar.TypeCommon, last: scalar,
		references: keepsReference(scalar), encodedLast: scalar.Encoding != nil}
}

// combineViews is what near and the run below it, far, add together: a
// combination associative in every field, so a range combines alike in every
// grouping.
func combineViews(near, far aliasView) aliasView {
	return aliasView{
		bounds:        near.bounds.Intersect(near.lastBounds).Intersect(far.bounds),
		lastBounds:    far.lastBounds,
		common:        nearerCommon(near.common, far.common),
		last:          far.last,
		references:    near.references || far.references,
		encodedBefore: near.encodedBefore || near.encodedLast || far.encodedBefore,
		encodedLast:   far.encodedLast,
	}
}

// endBounds returns the bounds a view of end holds, bounds being what end and
// every alias of its chain say together, and false where none can exist. A
// closed enum or a const holds none: bounds every value it lists intersects say
// nothing of it, and false is returned where they cut a value or have no judge
// (ir.ConstraintsAdmit), since the node they leave lists values none of its
// declarations do. An open enum's bounds also constrain the values it does not
// list, which no node of its kind holds, so false is returned for any.
func endBounds(end ir.TypeDef, bounds *ir.Constraints) (*ir.Constraints, bool) {
	switch node := end.(type) {
	case *ir.Enum:
		if !node.Closed && !sameBounds(bounds, nil) {
			return nil, false
		}
		return nil, !slices.ContainsFunc(node.Members, func(enumMember ir.EnumMember) bool {
			return ir.ConstraintsAdmit(bounds, enumMember.Value) != ir.AdmitsYes
		})
	case *ir.Literal:
		return nil, ir.ConstraintsAdmit(bounds, node.Value) == ir.AdmitsYes
	default:
		return bounds, true
	}
}

// sharedAlias returns the first node every alias chain from tds names, and ""
// where no node is named by all of them. Each chain is a path one Base at a time,
// so where two intersect they share the rest, and the first node they share is where
// aliases of one node stop being read through: what each adds to it is judged
// against what the others add, and a node built of them stays an alias of it.
// No primitive counts (sharedAliasBelow), and each pair
// costs the logarithm of the chains' lengths.
func (r registryReader) sharedAlias(tds ...ir.TypeDef) ir.TypeID {
	first, alias := tds[0].(*ir.Scalar)
	if !alias || first.Base == nil {
		return ""
	}
	memos := r.chainAnswerMemos(nil)
	var shared ir.TypeID
	for k, typeDef := range tds[1:] {
		scalar, alias := typeDef.(*ir.Scalar)
		if !alias || scalar.Base == nil {
			return ""
		}
		sharedAlias, ok := memos.nearestSharedAlias(first, scalar)
		switch {
		case !ok:
			return ""
		case k == 0 || chainContains(memos.index, shared, sharedAlias):
			shared = sharedAlias
		}
	}
	return shared
}

// nearestSharedAlias returns the first alias the chains of a and b both name,
// nearest a, and false where they share none: a's Base where b's chain names
// it, b's where a's names it, and otherwise the first both name below them
// (sharedAliasBelow), no primitive counted.
func (memos *AliasChainAnswerMemos) nearestSharedAlias(a, b *ir.Scalar) (ir.TypeID, bool) {
	x, y := a.Base.Target, b.Base.Target
	switch {
	case x == y || chainContains(memos.index, y, x):
		return memos.noPrimitive(x)
	case chainContains(memos.index, x, y):
		return memos.noPrimitive(y)
	default:
		return sharedAliasBelow(memos.index, memos.node, x, y)
	}
}

// noPrimitive returns id where it names a node of the registry that is no
// primitive, and false otherwise.
func (memos *AliasChainAnswerMemos) noPrimitive(id ir.TypeID) (ir.TypeID, bool) {
	node, held := memos.node(id)
	if _, primitive := node.(*ir.Primitive); primitive || !held {
		return "", false
	}
	return id, true
}

// nearerCommon returns the TypeCommon a reference to near's node reads where it
// is an alias over far's: each field near sets in place of far's, the
// documentation field by field (nearerDocs), and every Unmodeled key either
// keeps, near's entry where both do. It writes to neither side's map, so the
// combinations of a range share them.
func nearerCommon(near, far ir.TypeCommon) ir.TypeCommon {
	out := far
	unmodeled, docs := far.Unmodeled, nearerDocs(far.Docs, near.Docs)
	fields, said := reflect.ValueOf(&out).Elem(), reflect.ValueOf(near)
	for i := range fields.NumField() {
		if setField := said.Field(i); !setField.IsZero() {
			fields.Field(i).Set(setField)
		}
	}
	out.Docs, out.Unmodeled = docs, unmodeled
	switch {
	case len(near.Unmodeled) == 0:
	case len(unmodeled) == 0:
		out.Unmodeled = near.Unmodeled
	default:
		out.Unmodeled = maps.Clone(unmodeled)
		maps.Copy(out.Unmodeled, near.Unmodeled)
	}
	return out
}

// viewCommon returns joined, what a reference to first reads, at first's site
// but for the ID, id, the node's beneath which an enum's members are named,
// holding a map of its own, as it writes to no node.
func viewCommon(combined ir.TypeCommon, first *ir.Scalar, id ir.TypeID) ir.TypeCommon {
	site := first.TypeCommon
	combined.ID, combined.Name, combined.Anonymous, combined.Provenance = id, site.Name, site.Anonymous, site.Provenance
	combined.Unmodeled = maps.Clone(combined.Unmodeled)
	return combined
}

// nearerDocs returns far with each field near sets in its place, a description
// and its Refs as one, as a reference carries documentation down to its use
// (docs/ir/annotations.md#what-a-reference-carries-down).
func nearerDocs(far, near ir.Docs) ir.Docs {
	if near.Summary != "" {
		far.Summary = near.Summary
	}
	if near.Description != "" {
		far.Description, far.Refs = near.Description, near.Refs
	}
	if len(near.ExternalDocs) > 0 {
		far.ExternalDocs = near.ExternalDocs
	}
	return far
}

// viewOf returns a copy of end holding typeCommon, what a reference to the
// chain's first alias reads (nearerCommon), and, where its kind holds them,
// bounds, and false where end is of a kind the merge builds no node of: a model,
// a union or what the judgment reads otherwise.
func viewOf(end ir.TypeDef, typeCommon ir.TypeCommon, bounds *ir.Constraints) (ir.TypeDef, bool) {
	switch node := end.(type) {
	case *ir.Enum:
		out := *node
		out.TypeCommon = typeCommon
		return &out, true
	case *ir.Literal:
		out := *node
		out.TypeCommon = typeCommon
		return &out, true
	case *ir.Scalar:
		out := *node
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.List:
		out := *node
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.MapT:
		out := *node
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.Tuple:
		out := *node
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	default:
		return nil, false
	}
}

// relateAliasChainTo relates td, named by a use admitting null where
// useNullable, to the type id names where td is an alias whose chain reaches
// id: td reads all id says and may say more, so it is within id
// (firstTypeIsNarrower), unless an alias on the chain admits null the use
// admits too (docs/ir/scalars.md#aliases). A chain whose every alias says
// nothing else (aliasAddsNothingBeyondBase), docs counting
// (docs/compilers/openapi.md#ref-use-site), adds only null, so id is within td
// (secondTypeIsNarrower). Any other is relUnrelated, as is a td whose chain
// does not reach id or repeats a type. The aliases between combine once
// (AliasChainAnswerMemos.adds).
func (r registryReader) relateAliasChainTo(typeDef ir.TypeDef, id ir.TypeID, useNullable bool) relation {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return relUnrelated
	}
	adds := aliasAdds{null: useNullable && scalar.Base.Nullable, saysMore: !aliasAddsNothingBeyondBase(scalar)}
	if scalar.Base.Target == id {
		return relationOf(adds)
	}
	below, reaches := r.chainAnswerMemos(nil).aliasesAdd.summaryBetween(scalar.Base.Target, id)
	if !reaches {
		return relUnrelated
	}
	return relationOf(aliasAdds{null: adds.null || useNullable && below.null, saysMore: adds.saysMore || below.saysMore})
}

// relationOf relates an alias chain to the type it reaches by what it adds:
// one admitting no null is within the type, one adding null alone holds it,
// and one adding null and more is related to it by neither.
func relationOf(adds aliasAdds) relation {
	switch {
	case !adds.null:
		return firstTypeIsNarrower
	case !adds.saysMore:
		return secondTypeIsNarrower
	default:
		return relUnrelated
	}
}
