// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import "github.com/dexpace/morphic/ir"

// aliasChains is what a Validate run reads of a document's alias chains, each
// read once for the run however many values and positions read it: an index
// over the document's types, the bounds and encodings of the aliases from each
// alias to its chain end, and its member-count reader. Like its index, it is
// not safe for concurrent use.
type aliasChains struct {
	types           ir.TypeRegistry
	index           *ir.AliasChainIndex
	aliasBounds     *ir.AliasChainValues[aliasChainBounds]
	aliasEvaluators *ir.AliasChainValues[bool]
	counts          memberCountReader
}

// memberCountReader reads the member counts of each model's composition over
// the run's alias-chain index. When writesMemberCount is false, neither a model
// nor a scalar writes a member count, so every model's intersection is its own
// and no composition is walked.
type memberCountReader struct {
	propertyCounts    *ir.PropertyCountBounds
	writesMemberCount bool
}

// newMemberCountReader returns the member-count reader over types, indexed by
// index and read through lookup.
func newMemberCountReader(types ir.TypeRegistry, lookup ir.TypeLookup, index *ir.AliasChainIndex) memberCountReader {
	writes := false
	for _, typeDef := range types {
		if hasMemberCountBounds(typeDef) {
			writes = true
			break
		}
	}
	return memberCountReader{
		propertyCounts:    ir.NewPropertyCountBounds(lookup, index),
		writesMemberCount: writes,
	}
}

// hasMemberCountBounds reports whether typeDef is a non-nil Model, Scalar, or
// MapT declaring MinProperties or MaxProperties.
func hasMemberCountBounds(typeDef ir.TypeDef) bool {
	var constraints *ir.Constraints
	switch typed := typeDef.(type) {
	case *ir.Model:
		if typed != nil {
			constraints = typed.Constraints
		}
	case *ir.Scalar:
		if typed != nil {
			constraints = typed.Constraints
		}
	case *ir.MapT:
		if typed != nil {
			constraints = typed.Constraints
		}
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return constraints != nil && (constraints.MinProperties != nil || constraints.MaxProperties != nil)
}

// of returns the member counts an instance of model, the type id names, is
// held to: the intersection of every model and alias scalar its composition
// brings (ir.PropertyCountBounds), or its own when it composes none or no type
// writes a member count.
func (counts memberCountReader) of(id ir.TypeID, model *ir.Model) *ir.Constraints {
	if !counts.writesMemberCount || model.Base == nil && len(model.Mixins) == 0 {
		return model.Constraints
	}
	return counts.propertyCounts.Of(id)
}

// valueAdmission judges values against types over the run's alias-chain index
// within a single shared judgment budget, recording the first finding where
// the budget runs out. Like its reader, it is not safe for concurrent use.
type valueAdmission struct {
	reader    *ir.ValueAdmissionReader
	unjudged  *ir.Diagnostic
	judgments int
}

// newValueAdmission returns a budgeted value admission reader over lookup and
// index, pre-admitting declared patterns in canonical order and asking no
// source format because pass holds none.
func newValueAdmission(lookup ir.TypeLookup, index *ir.AliasChainIndex, declared []string) *valueAdmission {
	patterns := ir.NewPatternCache(ir.DefaultPatternCompileBudget)
	patterns.PreAdmit(declared)
	return &valueAdmission{
		reader:    ir.NewValueAdmissionReader(lookup, index, nil, patterns),
		judgments: maxValueJudgments,
	}
}

// admits judges value against ref and own within the remaining judgment budget.
// When the budget runs out, it records the first pass/budget-exceeded warning
// at node and from and returns ir.AdmitsUnknown for this call and every call
// after it.
func (admission *valueAdmission) admits(ref ir.TypeRef, own *ir.Constraints, value ir.Value,
	node string, from ir.Provenance,
) ir.Admission {
	if admission.unjudged != nil {
		return ir.AdmitsUnknown
	}
	answer, spent, ok := admission.reader.Admits(ref, own, value, admission.judgments)
	admission.judgments -= spent
	if !ok {
		admission.unjudged = new(unjudgedFinding(node, from))
		return ir.AdmitsUnknown
	}
	return answer
}

// constraintsAdmit judges value against constraints alone within the remaining
// judgment budget, reusing the run's compiled pattern cache. When the budget
// runs out, it records pass/budget-exceeded at node and from and answers
// unknown.
func (admission *valueAdmission) constraintsAdmit(constraints *ir.Constraints, value ir.Value,
	node string, from ir.Provenance,
) ir.Admission {
	if admission.unjudged != nil {
		return ir.AdmitsUnknown
	}
	answer, spent, ok := admission.reader.ConstraintsAdmitWithin(constraints, value, admission.judgments)
	admission.judgments -= spent
	if !ok {
		admission.unjudged = new(unjudgedFinding(node, from))
		return ir.AdmitsUnknown
	}
	return answer
}

// explainConstraints judges value against constraints alone for diagnostic
// wording, reusing the run's compiled pattern cache with a bounded per-call
// cap without spending from or being blocked by the primary admission budget.
func (admission *valueAdmission) explainConstraints(constraints *ir.Constraints, value ir.Value) ir.Admission {
	answer, _, _ := admission.reader.ConstraintsAdmitWithin(constraints, value, maxValueJudgments)
	return answer
}

// appendUnjudged appends the run's pass/budget-exceeded warning to diags when
// the judgment budget ran out.
func (admission *valueAdmission) appendUnjudged(diags []ir.Diagnostic) []ir.Diagnostic {
	if admission.unjudged != nil {
		diags = append(diags, *admission.unjudged)
	}
	return diags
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

// aliasEvaluatorStep implements ir.AliasChainStep reporting whether any alias
// scalar along a chain carries an Unmodeled entry that may evaluate properties
// under AdditionalClosedAfterComposition.
type aliasEvaluatorStep struct{}

// AtEnd returns false; chain ends are inspected directly by computeEvaluated.
func (aliasEvaluatorStep) AtEnd(ir.TypeID, ir.TypeDef) bool {
	return false
}

// FromNext reports whether scalar or any alias beyond it holds an unmodeled
// evaluator entry.
func (aliasEvaluatorStep) FromNext(scalar *ir.Scalar, next bool) bool {
	return next || holdsUnmodeledEvaluator(scalar)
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
	aliasEvaluators := ir.NewAliasChainValues[bool](index, aliasEvaluatorStep{})
	return &aliasChains{
		types:           types,
		index:           index,
		aliasBounds:     aliasBounds,
		aliasEvaluators: aliasEvaluators,
		counts:          newMemberCountReader(types, lookup, index),
	}
}

// chainAnswer is what the chain of alias scalars from one type to its end says
// of a value of it: the node the chain ends at, nil where it resolves to
// nothing declared or repeats a scalar; the bound sets of every alias from the
// type and of the end; the shape a value of it is; and whether a value of it
// is encoded because an alias on the way or the list it ends at names a scheme.
type chainAnswer struct {
	end     ir.TypeDef
	bounds  boundSets
	shape   shape
	encoded bool
}

// settle reads the chain of alias scalars from target to its end, however long.
// The shape is shapeNotChecked where the chain resolves to nothing declared or
// repeats a scalar.
func (chains *aliasChains) settle(target ir.TypeID) chainAnswer {
	said, held := chains.aliasBounds.ValueFor(target)
	if !held {
		return chainAnswer{}
	}
	endID := chains.end(target)
	end := chains.types[endID]
	reading := chainAnswer{end: end, bounds: said.bounds, encoded: said.encoded}
	switch node := end.(type) {
	case *ir.Scalar:
		reading.bounds = said.bounds.then(boundSetsOf(node.Constraints))
	case *ir.Primitive:
		reading.shape = primitiveShape(node.PrimitiveKind)
	case *ir.List:
		reading.shape, reading.encoded = shapeList, said.encoded || node.Encoding.Encodes()
		reading.bounds = said.bounds.then(boundSetsOf(node.Constraints))
	case *ir.Tuple:
		reading.shape, reading.bounds = shapeList, said.bounds.then(boundSetsOf(node.Constraints))
	case *ir.Model:
		reading.shape, reading.bounds = shapeObject, said.bounds.then(boundSetsOf(chains.counts.of(endID, node)))
	case *ir.MapT:
		reading.shape, reading.bounds = shapeObject, said.bounds.then(boundSetsOf(node.Constraints))
	case *ir.Enum:
		reading.bounds = said.bounds.then(boundSetsOf(node.Constraints))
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
	one         *ir.Constraints
	intersected ir.ConstraintIntersection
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

// refuse reports whether admission refuses value by the keywords the sets
// agree on, reusing its pattern cache for diagnostic wording; no set refuses
// nothing.
func (sets boundSets) refuse(admission *valueAdmission, value *ir.Value) bool {
	if sets.count == 0 {
		return false
	}
	return admission.explainConstraints(sets.intersection().AgreedConstraints(), *value) == ir.AdmitsNo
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
