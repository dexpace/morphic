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
// (docs/emitters/plan/types.md#a-scalars-chain). Each scalar holds every
// distinct pattern, modulus, precision and scale its chain states, so the
// plan grows with the scalars times those their chains gather, the square of
// a chain's length wherever a fixed share of it states one (GitHub #2206).
// The chain carries no null: a use's bit decides it, bar at a Root that is
// the top type (docs/ir/scalars.md#aliases), so the walk reads no
// Base.Nullable.
type ScalarChain struct {
	// Encoding is those the chain's scalars declare, merged field by field,
	// each field the nearest scalar's to set it. nil = none declares one.
	// Root's own stays on Root (GitHub #2317). It is the document's own where
	// the chain's scalars declare one struct, and the plan's own where they
	// declare several.
	Encoding *ir.Encoding `json:"encoding,omitzero"`
	// Root is the first type along the chain that is not a scalar, as the IR
	// names it: a primitive, or what an alias names. "" = the chain ends at a
	// scalar with no Base (opaque), at a type the registry does not hold, or
	// by returning to a scalar it passed; never a missing type.
	Root ir.TypeID `json:"root,omitempty"`
	// Constraints are those of every scalar on the chain, the scalar itself
	// first, as a conjunction a value meets, nearest first; Root's own are not
	// among them. Entry 0 joins every bound, each numeric one compared by
	// ir.Decimal, with the nearest Pattern, MultipleOf, Precision and Scale;
	// each later entry holds one further Pattern, with its PatternMessage, or
	// one further MultipleOf, Precision or Scale, alone.
	// nil = no scalar on the chain states any. It is the document's own where
	// the chain's scalars state one struct, and the plan's own where they
	// state several.
	Constraints []*ir.Constraints `json:"constraints,omitempty"`
}

// chainFold is what the scalars along a chain state, as joining them reads
// it: what [ScalarChain] holds, its constraints and encodings still apart.
type chainFold struct {
	root        ir.TypeID
	encoding    encodingFold
	constraints constraintsFold
}

// encodingFold is the encodings the scalars along a chain declare, merged
// field by field, the nearest to set each field winning.
type encodingFold struct {
	// declared is the nearest scalar's own Encoding, nil where no scalar on
	// the chain declares one.
	declared *ir.Encoding
	merged   ir.Encoding
	// several is whether a struct other than declared is declared along the
	// chain: two scalars sharing one struct declare it once.
	several bool
}

// constraintsFold is the constraints the scalars along a chain state, joined:
// the numeric bounds parsed, bounds holding every other one a single field
// joins, and conjuncts the patterns, moduli, precisions and scales, which no
// field joins.
type constraintsFold struct {
	// stated is the nearest scalar's own Constraints, nil where no scalar on
	// the chain states any.
	stated *ir.Constraints
	// unparsedModulus is the nearest MultipleOf that does not parse, which the
	// chain keeps only where none parses, as a bound is.
	unparsedModulus *ir.BigVal
	// conjuncts are the chain's distinct patterns, precisions and scales and
	// the moduli that parse, nearest first, a scalar's in ir.ConstraintKeyword
	// order.
	conjuncts []conjunct
	// bounds holds the joined counts and UniqueItems, with the nearest
	// PatternMessage, which the head keeps only where no scalar states a
	// pattern; never a numeric bound, a Pattern, a MultipleOf, a Precision or
	// a Scale.
	bounds ir.Constraints
	// min, exclusiveMin, max and exclusiveMax are the joined numeric bounds,
	// each parsed once, when its scalar's own constraints were read.
	min, exclusiveMin, max, exclusiveMax parsedBound
	// several is whether a struct other than stated is stated along the
	// chain: two scalars sharing one struct state it once.
	several bool
}

// parsedBound is a numeric bound as a join reads it: the text a scalar
// wrote, nil = none, and the value it parses to where parsed says it does.
type parsedBound struct {
	text   *ir.BigVal
	value  ir.Decimal
	parsed bool
}

// conjunct is one pattern, modulus, precision or scale a chain states, as a
// later entry of [ScalarChain.Constraints] holds it, the plan's own.
type conjunct struct {
	entry *ir.Constraints
	// key is what two equal conjuncts share, the run's number for the keyword
	// and its value, so comparing two reads neither.
	key int
}

// conjunctKey is the keyword a conjunct states, with its value: a pattern's
// text, a modulus's value, or a precision's or a scale's count. The keyword
// keeps one keyword's key from another's.
type conjunctKey struct {
	modulus ir.Decimal
	pattern string
	count   int64
	keyword ir.ConstraintKeyword
}

// joinChain returns the chain of a scalar stating near over a chain holding
// far: their constraints and encodings joined, and far's root. The zero
// chainFold joins as nothing on either side.
func (c *scalarChains) joinChain(near, far chainFold) chainFold {
	c.joins++
	return chainFold{
		root:        far.root,
		encoding:    joinEncodings(near.encoding, far.encoding),
		constraints: joinConstraints(near.constraints, far.constraints),
	}
}

// joinEncodings merges near, a nearer scalar's encodings, over far, each
// field near's where it sets it, as a property's Encoding overrides its
// type's (docs/ir/constraints.md#encodings). Either declaring none returns
// the other.
func joinEncodings(near, far encodingFold) encodingFold {
	if near.declared == nil {
		return far
	}
	if far.declared == nil {
		return near
	}
	return encodingFold{
		declared: near.declared,
		merged: ir.Encoding{
			Name:      cmp.Or(near.merged.Name, far.merged.Name),
			WireType:  cmp.Or(near.merged.WireType, far.merged.WireType),
			MediaType: cmp.Or(near.merged.MediaType, far.merged.MediaType),
			Schema:    cmp.Or(near.merged.Schema, far.merged.Schema),
		},
		several: near.several || far.several || near.declared != far.declared,
	}
}

// joinConstraints conjoins near, a nearer scalar's, with far. Either stating
// nothing returns the other. It does not intersect through
// ir.ConstraintIntersection, which holds one value of a keyword at most: two
// moduli's common multiple, and none for two patterns, precisions or scales,
// which no one value states. The chain keeps each of those apart, and parses
// each bound once a run where Intersect parses two that differ at each join.
// TestBuild_JoinsEachKeywordAsTheIRIntersectsIt holds the two alike.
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
		min:             tighterBound(near.min, far.min, greatest),
		exclusiveMin:    tighterBound(near.exclusiveMin, far.exclusiveMin, greatest),
		max:             tighterBound(near.max, far.max, least),
		exclusiveMax:    tighterBound(near.exclusiveMax, far.exclusiveMax, least),
		bounds:          joinCounts(near.bounds, far.bounds),
		conjuncts:       joinConjuncts(near.conjuncts, far.conjuncts),
		unparsedModulus: cmp.Or(near.unparsedModulus, far.unparsedModulus),
	}
}

// joinCounts returns the tighter of each length, item and property count near
// and far hold, the message of the nearer to state one, and UniqueItems where
// either sets it.
func joinCounts(near, far ir.Constraints) ir.Constraints {
	return ir.Constraints{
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
func tighterBound(near, far parsedBound, direction tightening) parsedBound {
	if near.text == nil {
		return far
	}
	if far.text == nil {
		return near
	}
	if far.parsed && (!near.parsed || tightening(far.value.Cmp(near.value)) == direction) {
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
	return &ScalarChain{Encoding: fold.encoding.encoding(), Root: fold.root, Constraints: fold.constraints.conjunction()}
}

// encoding returns the encoding fold merges: the one scalar's own, or a copy
// of the merge, aliasing no field of the document.
func (fold encodingFold) encoding() *ir.Encoding {
	if !fold.several {
		return fold.declared
	}
	return &ir.Encoding{
		Name:      fold.merged.Name,
		WireType:  copyOf(fold.merged.WireType),
		MediaType: fold.merged.MediaType,
		Schema:    copyOf(fold.merged.Schema),
	}
}

// conjunction returns the constraints fold joins as [ScalarChain.Constraints]
// holds them: the one scalar's own, or its head with the first of each
// keyword its conjuncts state, then each other conjunct.
func (fold constraintsFold) conjunction() []*ir.Constraints {
	if fold.stated == nil {
		return nil
	}
	if !fold.several {
		return []*ir.Constraints{fold.stated}
	}
	head := fold.head()
	conjunction := make([]*ir.Constraints, 1, len(fold.conjuncts)+1)
	for _, joined := range fold.conjuncts {
		switch {
		case joined.entry.MultipleOf != nil && head.MultipleOf == nil:
			head.MultipleOf = joined.entry.MultipleOf
		case joined.entry.Precision != nil && head.Precision == nil:
			head.Precision = joined.entry.Precision
		case joined.entry.Scale != nil && head.Scale == nil:
			head.Scale = joined.entry.Scale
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

// head returns a struct of the plan's own holding every bound fold joins
// but its conjuncts, aliasing no field of the document.
func (fold constraintsFold) head() *ir.Constraints {
	return &ir.Constraints{
		Min:            copyOf(fold.min.text),
		ExclusiveMin:   copyOf(fold.exclusiveMin.text),
		Max:            copyOf(fold.max.text),
		ExclusiveMax:   copyOf(fold.exclusiveMax.text),
		MinLength:      copyOf(fold.bounds.MinLength),
		MaxLength:      copyOf(fold.bounds.MaxLength),
		PatternMessage: fold.bounds.PatternMessage,
		MinItems:       copyOf(fold.bounds.MinItems),
		MaxItems:       copyOf(fold.bounds.MaxItems),
		UniqueItems:    fold.bounds.UniqueItems,
		MinProperties:  copyOf(fold.bounds.MinProperties),
		MaxProperties:  copyOf(fold.bounds.MaxProperties),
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
