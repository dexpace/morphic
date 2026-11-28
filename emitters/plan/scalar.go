// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// tightening is the direction a bound admits fewer values in, as the sign
// a comparison of the tighter with the looser returns.
type tightening int

// The two directions a bound tightens in.
const (
	// greatest tightens a floor, which admits fewer values as it rises.
	greatest tightening = 1
	// least tightens a ceiling, which admits fewer values as it falls.
	least tightening = -1
)

// ScalarChain is a scalar's Base chain walked to its root
// (docs/emitters/plan/types.md#a-scalars-chain).
type ScalarChain struct {
	// Encoding is the first a scalar on the chain declares, walking from the
	// scalar itself, held whole as the document's own. nil = none does, and
	// Root's applies.
	Encoding *ir.Encoding `json:"encoding,omitzero"`
	// Root is the first type along the chain that is not a scalar, as the IR
	// names it: a primitive, or what an alias stands over. "" = the chain ends
	// at a scalar with no Base (opaque), at a type the registry does not hold,
	// or by returning to a scalar it passed; never a missing type.
	Root ir.TypeID `json:"root,omitempty"`
	// Constraints are those of every scalar on the chain, the scalar itself
	// first, as a conjunction a value meets, nearest first; Root's own are not
	// among them. Entry 0 joins every bound, each compared by ir.Decimal, with
	// the nearest Pattern and MultipleOf; each later entry holds one further
	// Pattern, with its PatternMessage, or one further MultipleOf, alone.
	// nil = no scalar on the chain states any. It is the document's own where
	// exactly one scalar states them, and the plan's own where several do.
	Constraints []*ir.Constraints `json:"constraints,omitempty"`
}

// chainFold is what the scalars along a chain state, as joining them reads
// it: what [ScalarChain] holds, its constraints still apart.
type chainFold struct {
	encoding    *ir.Encoding
	root        ir.TypeID
	constraints constraintsFold
}

// constraintsFold is the constraints the scalars along a chain state, joined:
// bounds holds every one a single field joins, and conjuncts the patterns and
// moduli, which no field joins.
type constraintsFold struct {
	// stated is the nearest scalar's own Constraints, nil where no scalar on
	// the chain states any.
	stated *ir.Constraints
	// unparsedModulus is the nearest MultipleOf that does not parse, which the
	// chain keeps only where none parses, as a bound is.
	unparsedModulus *ir.BigVal
	// bounds holds the joined counts, numeric bounds and UniqueItems, with
	// the PatternMessage of the nearest scalar stating a message and no
	// pattern; never a Pattern or a MultipleOf.
	bounds ir.Constraints
	// conjuncts are the chain's distinct patterns and the moduli that parse,
	// nearest first, a scalar's MultipleOf before its Pattern.
	conjuncts []conjunct
	// several is whether a scalar other than stated's states Constraints.
	several bool
}

// conjunct is one pattern or one modulus a chain states, as a later entry of
// [ScalarChain.Constraints] holds it, the plan's own.
type conjunct struct {
	entry *ir.Constraints
	// key is what two equal conjuncts share: the pattern's text, or the
	// modulus's value.
	key conjunctKey
}

// conjunctKey is a pattern's text, or a modulus's value with no text, so
// that no pattern's key is a modulus's.
type conjunctKey struct {
	pattern string
	modulus ir.Decimal
}

// ownChain returns what scalar itself states of its chain: its own
// constraints and encoding, and no root.
func ownChain(scalar *ir.Scalar) chainFold {
	return chainFold{encoding: scalar.Encoding, constraints: ownConstraints(scalar.Constraints)}
}

// ownConstraints returns the fold of own, one scalar's constraints: its
// MultipleOf and Pattern each a conjunct, or its MultipleOf kept apart where
// it does not parse.
func ownConstraints(own *ir.Constraints) constraintsFold {
	if own == nil {
		return constraintsFold{}
	}
	fold := constraintsFold{stated: own, bounds: *own}
	fold.bounds.MultipleOf, fold.bounds.Pattern = nil, ""
	if own.MultipleOf != nil {
		value, err := own.MultipleOf.Decimal()
		if err != nil {
			fold.unparsedModulus = own.MultipleOf
		} else {
			fold.conjuncts = append(fold.conjuncts, conjunct{
				entry: &ir.Constraints{MultipleOf: copyOf(own.MultipleOf)}, key: conjunctKey{modulus: value},
			})
		}
	}
	if own.Pattern != "" {
		fold.bounds.PatternMessage = ""
		fold.conjuncts = append(fold.conjuncts, conjunct{
			entry: &ir.Constraints{Pattern: own.Pattern, PatternMessage: own.PatternMessage},
			key:   conjunctKey{pattern: own.Pattern},
		})
	}
	return fold
}

// joinChain returns the chain of a scalar stating near over a chain holding
// far: their constraints joined, the nearer encoding, and far's root. The
// zero chainFold joins as nothing on either side.
func joinChain(near, far chainFold) chainFold {
	return chainFold{
		encoding:    cmp.Or(near.encoding, far.encoding),
		root:        far.root,
		constraints: joinConstraints(near.constraints, far.constraints),
	}
}

// joinConstraints conjoins near, a nearer scalar's, with far. Either stating
// nothing returns the other. It is not pass's conjunction, which folds each
// side to one end and keeps no ir.Constraints.
func joinConstraints(near, far constraintsFold) constraintsFold {
	if near.stated == nil {
		return far
	}
	if far.stated == nil {
		return near
	}
	return constraintsFold{
		stated:          near.stated,
		several:         near.several || far.several || near.stated != far.stated,
		bounds:          joinBounds(near.bounds, far.bounds),
		conjuncts:       joinConjuncts(near.conjuncts, far.conjuncts),
		unparsedModulus: cmp.Or(near.unparsedModulus, far.unparsedModulus),
	}
}

// joinBounds returns the tighter of each bound near and far hold, the
// message of the nearer to state one, and UniqueItems where either sets it.
func joinBounds(near, far ir.Constraints) ir.Constraints {
	return ir.Constraints{
		Min:            tighterBound(near.Min, far.Min, greatest),
		ExclusiveMin:   tighterBound(near.ExclusiveMin, far.ExclusiveMin, greatest),
		Max:            tighterBound(near.Max, far.Max, least),
		ExclusiveMax:   tighterBound(near.ExclusiveMax, far.ExclusiveMax, least),
		Precision:      tighterCount(near.Precision, far.Precision, least),
		Scale:          tighterCount(near.Scale, far.Scale, least),
		MinLength:      tighterCount(near.MinLength, far.MinLength, greatest),
		MaxLength:      tighterCount(near.MaxLength, far.MaxLength, least),
		PatternMessage: cmp.Or(near.PatternMessage, far.PatternMessage),
		MinItems:       tighterCount(near.MinItems, far.MinItems, greatest),
		MaxItems:       tighterCount(near.MaxItems, far.MaxItems, least),
		UniqueItems:    near.UniqueItems || far.UniqueItems,
		MinProperties:  tighterCount(near.MinProperties, far.MinProperties, greatest),
		MaxProperties:  tighterCount(near.MaxProperties, far.MaxProperties, least),
	}
}

// joinConjuncts returns near's conjuncts, then each of far's equal to none of
// them. Of a pattern both state, it keeps near's entry unless far's alone
// carries a message, which then describes it.
func joinConjuncts(near, far []conjunct) []conjunct {
	joined := make([]conjunct, len(near), len(near)+len(far))
	copy(joined, near)
	for _, farther := range far {
		equal := slices.IndexFunc(joined[:len(near)], func(nearer conjunct) bool { return nearer.key == farther.key })
		switch {
		case equal < 0:
			joined = append(joined, farther)
		case joined[equal].entry.PatternMessage == "" && farther.entry.PatternMessage != "":
			joined[equal] = farther
		default:
			// near's describes the pattern, or states the modulus as written.
		}
	}
	return joined
}

// tighterBound returns the tighter of near and far, the bound tightening as
// direction says, near on a tie. A bound that does not parse is passed over,
// as pass's are, since irverify reports it; near is kept where neither parses.
func tighterBound(near, far *ir.BigVal, direction tightening) *ir.BigVal {
	if near == nil || far == nil {
		return cmp.Or(near, far)
	}
	nearValue, nearErr := near.Decimal()
	farValue, farErr := far.Decimal()
	if farErr == nil && (nearErr != nil || tightening(farValue.Cmp(nearValue)) == direction) {
		return far
	}
	return near
}

// tighterCount returns the tighter of two counts, either of which may be
// unset, the count tightening as direction says, near on a tie.
func tighterCount(near, far *int64, direction tightening) *int64 {
	if near == nil || far == nil {
		return cmp.Or(near, far)
	}
	if tightening(cmp.Compare(*far, *near)) == direction {
		return far
	}
	return near
}

// scalarChain returns the chain fold describes, as the plan holds it.
func (fold chainFold) scalarChain() *ScalarChain {
	return &ScalarChain{Encoding: fold.encoding, Root: fold.root, Constraints: fold.constraints.conjunction()}
}

// conjunction returns the constraints fold joins as [ScalarChain.Constraints]
// holds them: the one scalar's own, or entry 0 holding a copy of every bound
// with the first modulus and pattern, then each other conjunct.
func (fold constraintsFold) conjunction() []*ir.Constraints {
	if fold.stated == nil {
		return nil
	}
	if !fold.several {
		return []*ir.Constraints{fold.stated}
	}
	head := ownCopy(fold.bounds)
	conjunction := make([]*ir.Constraints, 1, len(fold.conjuncts)+1)
	for _, joined := range fold.conjuncts {
		switch {
		case joined.entry.MultipleOf != nil && head.MultipleOf == nil:
			head.MultipleOf = joined.entry.MultipleOf
		case joined.entry.Pattern != "" && head.Pattern == "":
			head.Pattern, head.PatternMessage = joined.entry.Pattern, joined.entry.PatternMessage
		default:
			conjunction = append(conjunction, joined.entry)
		}
	}
	if head.MultipleOf == nil {
		head.MultipleOf = copyOf(fold.unparsedModulus)
	}
	conjunction[0] = head
	return conjunction
}

// ownCopy returns a struct of the plan's own holding what bounds does,
// aliasing no field of it.
func ownCopy(bounds ir.Constraints) *ir.Constraints {
	return &ir.Constraints{
		Min:            copyOf(bounds.Min),
		ExclusiveMin:   copyOf(bounds.ExclusiveMin),
		Max:            copyOf(bounds.Max),
		ExclusiveMax:   copyOf(bounds.ExclusiveMax),
		MultipleOf:     copyOf(bounds.MultipleOf),
		Precision:      copyOf(bounds.Precision),
		Scale:          copyOf(bounds.Scale),
		MinLength:      copyOf(bounds.MinLength),
		MaxLength:      copyOf(bounds.MaxLength),
		Pattern:        bounds.Pattern,
		PatternMessage: bounds.PatternMessage,
		MinItems:       copyOf(bounds.MinItems),
		MaxItems:       copyOf(bounds.MaxItems),
		UniqueItems:    bounds.UniqueItems,
		MinProperties:  copyOf(bounds.MinProperties),
		MaxProperties:  copyOf(bounds.MaxProperties),
	}
}

// copyOf returns a pointer to a copy of what value points at, nil for nil, so
// a joined struct aliases no field of the document.
func copyOf[T any](value *T) *T {
	if value == nil {
		return nil
	}
	held := *value
	return &held
}
