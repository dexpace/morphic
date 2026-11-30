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
// td (docs/compilers/openapi.md#allof-redeclared-property): td, or, for
// a chain of aliases ending in an enum, a const, a Scalar, a list, a map or a
// tuple, a copy of that node holding what the chain adds, read down to stop,
// where the alias naming stop is the node, as where the chain ends on a
// primitive. A chain giving an encoding or bounds no one value states, or
// keeping a reference under Unmodeled, is td. What the aliases add is one join
// (AliasChainReadings.views), costing a logarithm of the chain.
func (r registry) view(td ir.TypeDef, stop ir.TypeID) ir.TypeDef {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return td
	}
	readings := r.chainsFrom(scalar.Base.Target)
	if stop != "" {
		if out, read := readings.viewDownTo(scalar, stop); read {
			return out
		}
	}
	if end := readings.primitiveEnd(scalar); end != "" {
		out, _ := readings.viewDownTo(scalar, end)
		return out
	}
	return readings.viewToEnd(scalar)
}

// primitiveEnd returns the primitive scalar's chain ends on, and "" where it
// ends on any other type, repeats one or names one the registry lacks.
func (readings *AliasChainReadings) primitiveEnd(scalar *ir.Scalar) ir.TypeID {
	end, _, cyclic := readings.index.ChainEnd(scalar.Base.Target)
	if cyclic {
		return ""
	}
	node, held := readings.node(end)
	if _, primitive := node.(*ir.Primitive); !held || !primitive {
		return ""
	}
	return end
}

// viewDownTo is the view of scalar read down to stop: the alias naming stop,
// holding what every alias from scalar to it adds, that one among them, but
// for the encoding of the alias naming stop, which the node itself holds. It
// is false where stop is no link of scalar's chain, which reads as no stop.
func (readings *AliasChainReadings) viewDownTo(scalar *ir.Scalar, stop ir.TypeID) (ir.TypeDef, bool) {
	if scalar.Base.Target == stop {
		return scalar, true
	}
	below, reaches := readings.views.JoinBetween(scalar.Base.Target, stop)
	if !reaches {
		return nil, false
	}
	joined := joinViews(linkView(scalar), below)
	if joined.references || joined.encodedBefore {
		return scalar, true
	}
	bounds := joined.lastBounds.Intersect(joined.bounds)
	if len(bounds.ConflictingKeywords()) > 0 {
		return scalar, true
	}
	out := *joined.last
	out.TypeCommon, out.Constraints = viewCommon(joined.common, scalar, out.ID), bounds.Constraints()
	return &out, true
}

// viewToEnd is the view of scalar read to the end of its chain, a node of no
// primitive kind: a copy of it holding what every alias of the chain adds,
// beside what it holds itself.
func (readings *AliasChainReadings) viewToEnd(scalar *ir.Scalar) ir.TypeDef {
	end, _, cyclic := readings.index.ChainEnd(scalar.Base.Target)
	node, held := readings.node(end)
	if cyclic || !held || ir.IsNilTypeDef(node) || keepsReference(node) {
		return scalar
	}
	joined := linkView(scalar)
	if scalar.Base.Target != end {
		// The end of an acyclic chain is a link of it, so the join reads.
		below, _ := readings.views.JoinBetween(scalar.Base.Target, end)
		joined = joinViews(joined, below)
	}
	if joined.references || joined.encodedBefore || joined.encodedLast {
		return scalar
	}
	met := ir.ConstraintIntersectionOf(boundsOf(node)).Intersect(joined.bounds.Intersect(joined.lastBounds))
	if len(met.ConflictingKeywords()) > 0 {
		return scalar
	}
	bounds, ok := endBounds(node, met.Constraints())
	if !ok {
		return scalar
	}
	common := viewCommon(nearerCommon(joined.common, *node.Common()), scalar, node.Common().ID)
	if typeDef, ok := viewOf(node, common, bounds); ok {
		return typeDef
	}
	return scalar
}

// aliasView is what a run of aliases down a chain adds, nearest first, as view
// reads it: the bounds of all but the last and the last's own, which view meets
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

// linkView is what scalar alone adds.
func linkView(scalar *ir.Scalar) aliasView {
	return aliasView{lastBounds: ir.ConstraintIntersectionOf(scalar.Constraints), common: scalar.TypeCommon, last: scalar,
		references: keepsReference(scalar), encodedLast: scalar.Encoding != nil}
}

// joinViews is what near and the run below it, far, add together: a join
// associative in every field, so a range joins alike in every grouping.
func joinViews(near, far aliasView) aliasView {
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
// every alias of its chain say together, and false where none can stand. A
// closed enum or a const holds none: bounds every value it lists meets say
// nothing of it, and false is returned where they cut a value or have no judge
// (admitsConstraints), since the node they leave lists values none of its
// declarations do. An open enum's bounds also constrain the values it does not
// list, which no node of its kind holds, so false is returned for any.
func endBounds(end ir.TypeDef, bounds *ir.Constraints) (*ir.Constraints, bool) {
	switch n := end.(type) {
	case *ir.Enum:
		if !n.Closed && !sameBounds(bounds, nil) {
			return nil, false
		}
		return nil, !slices.ContainsFunc(n.Members, func(enumMember ir.EnumMember) bool {
			return !admitsConstraints(bounds, enumMember.Value, 0)
		})
	case *ir.Literal:
		return nil, admitsConstraints(bounds, n.Value, 0)
	default:
		return bounds, true
	}
}

// sharedLink returns the first node every alias chain from tds names, and ""
// where no node is named by all of them. Each chain is a path one Base at a time,
// so where two meet they share the rest, and the first node they share is where
// aliases of one node stop being read through: what each adds to it is judged
// against what the others add, and a node built of them stays an alias of it.
// No primitive counts (ir.AliasChainIndex.NearestSharedLink), and each pair
// costs the logarithm of the chains' lengths.
func (r registry) sharedLink(tds ...ir.TypeDef) ir.TypeID {
	first, alias := tds[0].(*ir.Scalar)
	if !alias || first.Base == nil {
		return ""
	}
	starts := make([]ir.TypeID, 0, len(tds))
	for _, td := range tds {
		if scalar, alias := td.(*ir.Scalar); alias && scalar.Base != nil {
			starts = append(starts, scalar.Base.Target)
		}
	}
	readings := r.chainsFrom(starts...)
	var shared ir.TypeID
	for k, td := range tds[1:] {
		scalar, alias := td.(*ir.Scalar)
		if !alias || scalar.Base == nil {
			return ""
		}
		link, ok := readings.nearestSharedLink(first, scalar)
		switch {
		case !ok:
			return ""
		case k == 0 || readings.index.ChainReaches(shared, link):
			shared = link
		}
	}
	return shared
}

// nearestSharedLink returns the first link the chains of a and b both name,
// nearest a, and false where they share none: a's Base where b's chain names
// it, b's where a's names it, and otherwise the first both name below them
// (ir.AliasChainIndex.NearestSharedLink), no primitive counted.
func (readings *AliasChainReadings) nearestSharedLink(a, b *ir.Scalar) (ir.TypeID, bool) {
	x, y := a.Base.Target, b.Base.Target
	switch {
	case x == y || readings.index.ChainReaches(y, x):
		return readings.noPrimitive(x)
	case readings.index.ChainReaches(x, y):
		return readings.noPrimitive(y)
	default:
		return readings.index.NearestSharedLink(x, y)
	}
}

// noPrimitive returns id where it names a node of the registry that is no
// primitive, and false otherwise.
func (readings *AliasChainReadings) noPrimitive(id ir.TypeID) (ir.TypeID, bool) {
	node, held := readings.node(id)
	if _, primitive := node.(*ir.Primitive); primitive || !held {
		return "", false
	}
	return id, true
}

// nearerCommon returns the TypeCommon a reference to near's node reads where
// it is an alias over far's: each field near sets in place of far's, the
// documentation field by field (nearerDocs), and every Unmodeled key either
// keeps, near's entry where both do. It writes to neither side's map, so the
// joins of a range share them.
func nearerCommon(near, far ir.TypeCommon) ir.TypeCommon {
	out := far
	unmodeled, docs := far.Unmodeled, nearerDocs(far.Docs, near.Docs)
	fields, said := reflect.ValueOf(&out).Elem(), reflect.ValueOf(near)
	for i := range fields.NumField() {
		if f := said.Field(i); !f.IsZero() {
			fields.Field(i).Set(f)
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
func viewCommon(joined ir.TypeCommon, first *ir.Scalar, id ir.TypeID) ir.TypeCommon {
	site := first.TypeCommon
	joined.ID, joined.Name, joined.Anonymous, joined.Provenance = id, site.Name, site.Anonymous, site.Provenance
	joined.Unmodeled = maps.Clone(joined.Unmodeled)
	return joined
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
	switch n := end.(type) {
	case *ir.Enum:
		out := *n
		out.TypeCommon = typeCommon
		return &out, true
	case *ir.Literal:
		out := *n
		out.TypeCommon = typeCommon
		return &out, true
	case *ir.Scalar:
		out := *n
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.List:
		out := *n
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.MapT:
		out := *n
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	case *ir.Tuple:
		out := *n
		out.TypeCommon, out.Constraints = typeCommon, bounds
		return &out, true
	default:
		return nil, false
	}
}

// standsFor relates td to the type id names where td is an alias whose chain
// reaches id: a reference to td reads all id says, and td may say more, so td
// is within it (firstTypeIsNarrower), unless a link admits null, which id
// lacks. Such a chain whose every alias says nothing else
// (aliasAddsNothingBeyondBase), docs included, adds only null, so id is within
// td (secondTypeIsNarrower). Any other is relUnrelated, for the view to judge,
// as is a td whose chain does not reach id or repeats a type. Docs count
// (docs/compilers/openapi.md#ref-use-site). What the aliases between add is one
// join (AliasChainReadings.adds).
func (r registry) standsFor(td ir.TypeDef, id ir.TypeID) relation {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return relUnrelated
	}
	null, says := scalar.Base.Nullable, !aliasAddsNothingBeyondBase(scalar, false)
	if scalar.Base.Target == id {
		return addsNull(null, says)
	}
	below, reaches := r.chainsFrom(scalar.Base.Target).adds.JoinBetween(scalar.Base.Target, id)
	if !reaches {
		return relUnrelated
	}
	return addsNull(null || below.null, says || below.says)
}

// addsNull relates an alias chain to the type it reaches by what it adds: one
// admitting no null is within the type, one adding null alone holds it, and one
// adding null and more is related to it by neither.
func addsNull(null, says bool) relation {
	switch {
	case !null:
		return firstTypeIsNarrower
	case !says:
		return secondTypeIsNarrower
	default:
		return relUnrelated
	}
}

// nullThroughChain reports whether a link of td's alias chain admits null, so
// td's values hold null whatever a reference to it says.
func (r registry) nullThroughChain(td ir.TypeDef) bool {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return false
	}
	_, nullable, _ := r.chainsFrom(scalar.Base.Target).index.ChainEnd(scalar.Base.Target)
	return scalar.Base.Nullable || nullable
}
