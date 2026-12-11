// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import "github.com/dexpace/morphic/ir"

// aliasChains is what a Validate run reads of a document's alias chains, each
// read once for the run however many values and positions read it: an index
// over the document's types, and for each alias the bounds and encodings of
// the aliases from it to its chain's end. Like its index, it is not safe for
// concurrent use.
type aliasChains struct {
	types       ir.TypeRegistry
	index       *ir.AliasChainIndex
	aliasBounds *ir.AliasChainValues[aliasChainBounds]
	// admission judges a value against a type over the same index, asking no
	// source format: pass holds none. judgments is what it may still take for
	// the run's values, and unjudged the finding at the first value it had
	// none left for, nil until one comes (valueSite.admitted).
	admission *ir.ValueAdmissionReader
	judgments int
	unjudged  *ir.Diagnostic
	// propertyCounts reads the member counts of each model's composition
	// (memberCounts) over the same index; writesMemberCount says a model of types writes
	// a member count, where none doing so leaves every intersection its
	// model's own, so no composition is read.
	propertyCounts    *ir.PropertyCountBounds
	writesMemberCount bool
}

// aliasChainBounds is what the aliases of a chain from one of them to its end
// bound: their bound sets, nearest first, and whether one holds an encoding
// that names a scheme (ir.Encoding.Encodes).
type aliasChainBounds struct {
	bounds  boundSets
	encoded bool
}

// aliasBoundsStep implements ir.AliasChainStep for aliasChainBounds.
type aliasBoundsStep struct{}

// AtEnd returns empty bounds for a chain end.
func (aliasBoundsStep) AtEnd(ir.TypeID, ir.TypeDef) aliasChainBounds {
	return aliasChainBounds{}
}

// FromNext prepends scalar's bounds and encoding flag onto next.
func (aliasBoundsStep) FromNext(scalar *ir.Scalar, next aliasChainBounds) aliasChainBounds {
	return aliasChainBounds{bounds: boundSetsOf(scalar.Constraints).then(next.bounds), encoded: next.encoded || scalar.Encoding.Encodes()}
}

// newAliasChains returns the run's memo of doc's alias chains.
func newAliasChains(doc *ir.Document) *aliasChains {
	return newAliasChainsOver(doc.Types, doc.Types.Lookup)
}

// newAliasChainsOver returns the memo of the alias chains of types, which the
// index reads through lookup, a lookup of types.
func newAliasChainsOver(types ir.TypeRegistry, lookup ir.TypeLookup) *aliasChains {
	index := ir.NewAliasChainIndex(lookup)
	aliasBounds := ir.NewAliasChainValues[aliasChainBounds](index, aliasBoundsStep{})
	writesMemberCount := false
	for _, typeDef := range types {
		model, isModel := typeDef.(*ir.Model)
		if isModel && model != nil && model.Constraints != nil && (model.Constraints.MinProperties != nil || model.Constraints.MaxProperties != nil) {
			writesMemberCount = true
			break
		}
	}
	return &aliasChains{types: types, index: index, aliasBounds: aliasBounds, admission: ir.NewValueAdmissionReader(lookup, index, nil, nil),
		judgments: maxValueJudgments, propertyCounts: ir.NewPropertyCountBounds(lookup, index), writesMemberCount: writesMemberCount}
}

// chainAnswer is what the chain of alias scalars from one type to its end says
// of a value of it: the node the chain ends at, nil where it reaches nothing
// declared or repeats a scalar; the bound sets of every alias from the type and
// of the end; the shape a value of it is; and whether a value of it is encoded:
// an alias on the way names a scheme, or the list it ends at holds an encoding.
type chainAnswer struct {
	end     ir.TypeDef
	bounds  boundSets
	shape   shape
	encoded bool
}

// settle reads the chain of alias scalars from target to its end, however long.
// The shape is shapeNotChecked where the chain reaches nothing declared or
// repeats a scalar.
func (chains *aliasChains) settle(target ir.TypeID) chainAnswer {
	said, held := chains.aliasBounds.ValueFor(target)
	if !held {
		return chainAnswer{}
	}
	endID := chains.end(target)
	end := chains.types[endID]
	reading := chainAnswer{end: end, bounds: said.bounds, encoded: said.encoded}
	switch t := end.(type) {
	case *ir.Scalar:
		reading.bounds = said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Primitive:
		reading.shape = primitiveShape(t.PrimitiveKind)
	case *ir.List:
		reading.shape, reading.encoded = shapeList, said.encoded || t.Encoding != nil
		reading.bounds = said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Tuple:
		reading.shape, reading.bounds = shapeList, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Model:
		reading.shape, reading.bounds = shapeObject, said.bounds.then(boundSetsOf(chains.memberCounts(endID, t)))
	case *ir.MapT:
		reading.shape, reading.bounds = shapeObject, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Enum:
		reading.bounds = said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Any:
		reading.shape = shapeAnything
	case *ir.Union, *ir.Literal, *ir.External:
		// any other node is a shape the checks read no further, bound by the
		// chain's aliases alone
	default:
	}
	return reading
}

// end returns the type id's chain of alias scalars names, id where it names no
// alias (ir.AliasChainIndex.End).
func (chains *aliasChains) end(id ir.TypeID) ir.TypeID {
	end, _ := chains.index.End(id)
	return end
}

// unionAt returns the union id names, read through its chain of alias scalars
// however long, and nil where it names none: a cyclic chain ends at one of its
// scalars.
func (chains *aliasChains) unionAt(id ir.TypeID) *ir.Union {
	union, _ := chains.types[chains.end(id)].(*ir.Union)
	return union
}

// leadsToUnion reports whether id is a union, or an alias scalar whose chain
// ends at one (unionAt).
func (chains *aliasChains) leadsToUnion(id ir.TypeID) bool {
	return chains.unionAt(id) != nil
}

// boundSets is the sets of bounds a value is held to, intersected as
// ir.ConstraintIntersection intersects them: one set as it is, or the
// intersection of two or more, of which a value is judged by the keywords they
// agree on. Holding one set allocates nothing.
type boundSets struct {
	intersected ir.ConstraintIntersection
	one         *ir.Constraints
	count       int
}

// boundSetsOf is constraints alone, or no set where it is nil.
func boundSetsOf(constraints *ir.Constraints) boundSets {
	if constraints == nil {
		return boundSets{}
	}
	return boundSets{one: constraints, count: 1}
}

// then is sets and later together, sets first: a value one of them spells two
// ways keeps sets' spelling.
func (sets boundSets) then(later boundSets) boundSets {
	switch {
	case later.count == 0:
		return sets
	case sets.count == 0:
		return later
	default:
		return boundSets{intersected: sets.intersection().Intersect(later.intersection()), count: sets.count + later.count}
	}
}

// intersection is sets as an ir.ConstraintIntersection.
func (sets boundSets) intersection() ir.ConstraintIntersection {
	if sets.count == 1 {
		return ir.ConstraintIntersectionOf(sets.one)
	}
	return sets.intersected
}

// refuse reports whether ir refuses value by the keywords the sets agree on
// (ir.ConstraintsAdmit); no set refuses nothing.
func (sets boundSets) refuse(value *ir.Value) bool {
	if sets.count == 0 {
		return false
	}
	return ir.ConstraintsAdmit(sets.intersection().AgreedConstraints(), *value) == ir.AdmitsNo
}

// bounds returns what the sets bound a value by: every keyword one set
// states, and of several, each keyword they agree on, a keyword no one value
// holds being judged by none.
func (sets boundSets) bounds() bounds {
	if sets.count == 1 {
		return boundsOf(sets.one)
	}
	return boundsOf(sets.intersected.AgreedConstraints())
}
