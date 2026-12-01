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
	types   ir.TypeRegistry
	index   *ir.AliasChainIndex
	aliases *ir.AliasChainAnswers[aliasesSay]
	// admission judges a value against a type over the same index, asking no
	// source format: pass holds none. judgments is what it may still take for
	// the run's values, and unjudged the finding at the first value it had
	// none left for, nil until one comes (valueSite.admitted).
	admission *ir.ValueAdmissionReader
	judgments int
	unjudged  *ir.Diagnostic
	// joined holds the member counts of each model's composition read
	// (memberCounts), by the type naming the model; counted says a model of
	// types writes a member count, where none doing so leaves every join its
	// model's own, so no composition is read.
	joined  map[ir.TypeID]*ir.Constraints
	counted bool
}

// aliasesSay is what the aliases of a chain from one of them to its end say:
// their bound sets, nearest first, and whether one holds an encoding.
type aliasesSay struct {
	bounds  boundSets
	encoded bool
}

// newAliasChains returns the run's readings of doc's alias chains.
func newAliasChains(doc *ir.Document) *aliasChains {
	return newAliasChainsOver(doc.Types, func(id ir.TypeID) (ir.TypeDef, bool) {
		td, held := doc.Types[id]
		return td, held
	})
}

// newAliasChainsOver returns the readings of the alias chains of types, which
// the index reads through lookup, a lookup of types.
func newAliasChainsOver(types ir.TypeRegistry, lookup func(ir.TypeID) (ir.TypeDef, bool)) *aliasChains {
	index := ir.NewAliasChainIndex(lookup)
	aliases := ir.NewAliasChainAnswers(index, func(ir.TypeID, ir.TypeDef) aliasesSay { return aliasesSay{} },
		func(scalar *ir.Scalar, next aliasesSay) aliasesSay {
			return aliasesSay{bounds: boundSetsOf(scalar.Constraints).then(next.bounds), encoded: next.encoded || scalar.Encoding != nil}
		})
	counted := false
	for _, td := range types {
		model, isModel := td.(*ir.Model)
		if isModel && model != nil && model.Constraints != nil && (model.Constraints.MinProperties != nil || model.Constraints.MaxProperties != nil) {
			counted = true
			break
		}
	}
	return &aliasChains{types: types, index: index, aliases: aliases, admission: ir.NewValueAdmissionReader(lookup, index, nil),
		judgments: maxValueJudgments, joined: map[ir.TypeID]*ir.Constraints{}, counted: counted}
}

// settle reads the chain of alias scalars from target to its end, however
// long, and returns the shape a value of it is, the type the chain ends at,
// whether a scalar or list on the way holds an encoding, and the bound sets of
// every alias from target and of the end. The type is nil, and the shape
// shapeNotChecked, where the chain meets nothing declared or repeats a
// scalar.
func (chains *aliasChains) settle(target ir.TypeID) (shape, ir.TypeDef, bool, boundSets) {
	said, held := chains.aliases.AnswerFor(target)
	if !held {
		return shapeNotChecked, nil, false, boundSets{}
	}
	end, _, _ := chains.index.ChainEnd(target)
	td := chains.types[end]
	switch t := td.(type) {
	case *ir.Scalar:
		return shapeNotChecked, td, said.encoded, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Primitive:
		return primitiveShape(t.PrimitiveKind), td, said.encoded, said.bounds
	case *ir.List:
		return shapeList, td, said.encoded || t.Encoding != nil, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Tuple:
		return shapeList, td, said.encoded, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Model:
		return shapeObject, td, said.encoded, said.bounds.then(boundSetsOf(chains.memberCounts(end, t)))
	case *ir.MapT:
		return shapeObject, td, said.encoded, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Enum:
		return shapeNotChecked, td, said.encoded, said.bounds.then(boundSetsOf(t.Constraints))
	case *ir.Any:
		return shapeAnything, td, said.encoded, said.bounds
	default:
		return shapeNotChecked, td, said.encoded, said.bounds
	}
}

// end returns the type id's chain of alias scalars stands for, id where it
// names no alias (ir.AliasChainIndex.ChainEnd).
func (chains *aliasChains) end(id ir.TypeID) ir.TypeID {
	end, _, _ := chains.index.ChainEnd(id)
	return end
}

// leadsToUnion reports whether id is a union, or an alias scalar whose chain
// ends at one, however long; a cycle of them reaches none.
func (chains *aliasChains) leadsToUnion(id ir.TypeID) bool {
	end, _, cyclic := chains.index.ChainEnd(id)
	_, union := chains.types[end].(*ir.Union)
	return union && !cyclic
}

// boundSets is the sets of bounds a value is held to, met as
// ir.ConstraintIntersection meets them: one set as it stands, or the
// intersection of two or more, of which a value is judged by the keywords
// they agree on. Holding one set allocates nothing.
type boundSets struct {
	met   ir.ConstraintIntersection
	one   *ir.Constraints
	count int
}

// boundSetsOf is constraints alone, or no set where it is nil.
func boundSetsOf(constraints *ir.Constraints) boundSets {
	if constraints == nil {
		return boundSets{}
	}
	return boundSets{one: constraints, count: 1}
}

// then is sets and later together, sets met first: a value one of them spells
// two ways keeps sets' spelling.
func (sets boundSets) then(later boundSets) boundSets {
	switch {
	case later.count == 0:
		return sets
	case sets.count == 0:
		return later
	default:
		return boundSets{met: sets.intersection().Intersect(later.intersection()), count: sets.count + later.count}
	}
}

// intersection is sets as an ir.ConstraintIntersection.
func (sets boundSets) intersection() ir.ConstraintIntersection {
	if sets.count == 1 {
		return ir.ConstraintIntersectionOf(sets.one)
	}
	return sets.met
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
	return boundsOf(sets.met.AgreedConstraints())
}
