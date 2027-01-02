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
	// first, as an intersection a value satisfies, nearest first; Root's own
	// are not among them. Entry 0 intersects every bound, each numeric one
	// compared by ir.Decimal, with the nearest Pattern, MultipleOf, Precision
	// and Scale; each later entry holds one further Pattern, with its
	// PatternMessage, or one further MultipleOf, Precision or Scale, alone.
	// nil = no scalar on the chain states any. It is the document's own where
	// the chain's scalars state one struct, and the plan's own where they
	// state several.
	Constraints []*ir.Constraints `json:"constraints,omitempty"`
}

// chainFacts is what the scalars along a chain state, as extending a chain
// reads it: what [ScalarChain] holds, its constraints and encodings still
// apart.
type chainFacts struct {
	root        ir.TypeID
	encoding    encodingFacts
	constraints constraintsFacts
}

// encodingFacts is the encodings the scalars along a chain declare, merged
// field by field, each field the nearest scalar's to set it.
type encodingFacts struct {
	// declared is the nearest scalar's own Encoding, nil where no scalar on
	// the chain declares one.
	declared *ir.Encoding
	merged   ir.Encoding
	// several is whether a struct other than declared is declared along the
	// chain: two scalars sharing one struct declare it once.
	several bool
}

// constraintsFacts is the constraints the scalars along a chain state,
// intersected: the numeric bounds parsed, bounds holding every other one a
// single field intersects to, and entries the patterns, moduli, precisions
// and scales, which no one field holds two of.
type constraintsFacts struct {
	// stated is the nearest scalar's own Constraints, nil where no scalar on
	// the chain states any.
	stated *ir.Constraints
	// unparsedModulus is the nearest MultipleOf that does not parse, which the
	// chain keeps only where none parses, as a bound is.
	unparsedModulus *ir.DecimalLiteral
	// entries are the chain's distinct patterns, precisions and scales and
	// the moduli that parse, nearest first, a scalar's in ir.ConstraintKeyword
	// order.
	entries []keywordEntry
	// bounds holds the intersected counts and UniqueItems, with the nearest
	// PatternMessage, which the head keeps only where no scalar states a
	// pattern; never a numeric bound, a Pattern, a MultipleOf, a Precision or
	// a Scale.
	bounds ir.Constraints
	// min, exclusiveMin, max and exclusiveMax are the intersected numeric bounds,
	// each parsed once, when its scalar's own constraints were read.
	min, exclusiveMin, max, exclusiveMax parsedBound
	// several is whether a struct other than stated is stated along the
	// chain: two scalars sharing one struct state it once.
	several bool
}

// parsedBound is a numeric bound as an intersection reads it: the text a scalar
// wrote, nil = none, and the value it parses to where parsed says it does.
type parsedBound struct {
	text   *ir.DecimalLiteral
	value  ir.Decimal
	parsed bool
}

// keywordEntry is one pattern, modulus, precision or scale a chain states,
// as a later entry of [ScalarChain.Constraints] holds it, the plan's own.
type keywordEntry struct {
	entry *ir.Constraints
	// key is what two equal entries share, the run's number for the keyword
	// and its value, so comparing two reads neither.
	key int
}

// keywordEntryKey is the keyword a keywordEntry states, with its value: a
// pattern's text, a modulus's value, or a precision's or a scale's count. The
// keyword keeps one keyword's key from another's.
type keywordEntryKey struct {
	modulus ir.Decimal
	pattern string
	count   int64
	keyword ir.ConstraintKeyword
}

// extendChain returns the chain of a scalar stating near over a chain holding
// far: their constraints intersected, their encodings merged, and far's root.
// The zero chainFacts adds nothing on either side.
func (c *scalarChains) extendChain(near, far chainFacts) chainFacts {
	c.extensions++
	return chainFacts{
		root:        far.root,
		encoding:    mergeEncodings(near.encoding, far.encoding),
		constraints: c.intersectConstraints(near.constraints, far.constraints),
	}
}

// mergeEncodings merges near, a nearer scalar's encodings, over far, each
// field near's where it sets it, as a property's Encoding overrides its
// type's (docs/ir/constraints.md#encodings). Either declaring none returns
// the other.
func mergeEncodings(near, far encodingFacts) encodingFacts {
	if near.declared == nil {
		return far
	}
	if far.declared == nil {
		return near
	}
	return encodingFacts{
		declared: near.declared,
		merged: ir.Encoding{
			Name:      cmp.Or(near.merged.Name, far.merged.Name),
			WireType:  cmp.Or(near.merged.WireType, far.merged.WireType),
			MediaType: cmp.Or(near.merged.MediaType, far.merged.MediaType),
			Schema:    cmp.Or(near.merged.Schema, far.merged.Schema),
		},
		// near is one scalar's own at every call, whose several is false; it is
		// read so that merging is associative, as settleCycle relies on.
		several: near.several || far.several || near.declared != far.declared,
	}
}

// intersectConstraints intersects near, a nearer scalar's, with far. Either
// stating nothing returns the other. It does not go through
// ir.ConstraintIntersection, which holds one value of a keyword at most: two
// moduli's common multiple, none for two patterns, precisions or scales, and a
// message with no pattern beside it as the pattern's. The chain keeps each of
// those apart, and parses each bound once a run where Intersect parses two
// that differ at each step. TestBuild_IntersectsEachKeywordAsTheIRDoes holds
// the two alike on the rest.
func (c *scalarChains) intersectConstraints(near, far constraintsFacts) constraintsFacts {
	if near.stated == nil {
		return far
	}
	if far.stated == nil {
		return near
	}
	return constraintsFacts{
		stated: near.stated,
		// near is one scalar's own at every call, whose several is false; it is
		// read so that intersecting is associative, as settleCycle relies on.
		several:         near.several || far.several || near.stated != far.stated,
		min:             tighterBound(near.min, far.min, greatest),
		exclusiveMin:    tighterBound(near.exclusiveMin, far.exclusiveMin, greatest),
		max:             tighterBound(near.max, far.max, least),
		exclusiveMax:    tighterBound(near.exclusiveMax, far.exclusiveMax, least),
		bounds:          intersectCounts(near.bounds, far.bounds),
		entries:         c.intersectEntries(near.entries, far.entries),
		unparsedModulus: cmp.Or(near.unparsedModulus, far.unparsedModulus),
	}
}

// intersectCounts returns the tighter of each length, item and property count
// near and far hold, the message of the nearer to state one, and UniqueItems
// where either sets it.
func intersectCounts(near, far ir.Constraints) ir.Constraints {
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

// intersectEntries returns near's entries, then each of far's equal to none of
// them, compared with near's alone, as far's are distinct already. Of a
// pattern both state, it keeps near's entry unless far's alone carries a
// message, which then describes it.
func (c *scalarChains) intersectEntries(near, far []keywordEntry) []keywordEntry {
	intersected := make([]keywordEntry, len(near), len(near)+len(far))
	copy(intersected, near)
	for _, farther := range far {
		equal := slices.IndexFunc(intersected[:len(near)], func(nearer keywordEntry) bool {
			c.comparisons++
			return nearer.key == farther.key
		})
		switch {
		case equal < 0:
			intersected = append(intersected, farther)
		case intersected[equal].entry.PatternMessage == "" && farther.entry.PatternMessage != "":
			intersected[equal] = farther
		default:
			// near's describes the pattern, or states the keyword as written.
		}
	}
	return intersected
}

// tighterBound returns the tighter of near and far, the bound tightening as
// direction says, near on a tie. A bound that does not parse is passed over,
// as passes's are, since irverify reports it; near is kept where neither parses.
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

// scalarChain returns the chain facts describes, as the plan holds it.
func (facts chainFacts) scalarChain() *ScalarChain {
	return &ScalarChain{Encoding: facts.encoding.encoding(), Root: facts.root, Constraints: facts.constraints.intersection()}
}

// encoding returns the encoding facts merges: the one scalar's own, or a copy
// of the merge, aliasing no field of the document.
func (facts encodingFacts) encoding() *ir.Encoding {
	if !facts.several {
		return facts.declared
	}
	return &ir.Encoding{
		Name:      facts.merged.Name,
		WireType:  copyOf(facts.merged.WireType),
		MediaType: facts.merged.MediaType,
		Schema:    copyOf(facts.merged.Schema),
	}
}

// intersection returns the constraints facts intersects as
// [ScalarChain.Constraints] holds them: the one scalar's own, or its head with
// the first of each keyword its entries state, then each other entry.
func (facts constraintsFacts) intersection() []*ir.Constraints {
	if facts.stated == nil {
		return nil
	}
	if !facts.several {
		return []*ir.Constraints{facts.stated}
	}
	head := facts.head()
	constraints := make([]*ir.Constraints, 1, len(facts.entries)+1)
	for _, kept := range facts.entries {
		switch {
		case kept.entry.MultipleOf != nil && head.MultipleOf == nil:
			head.MultipleOf = kept.entry.MultipleOf
		case kept.entry.Precision != nil && head.Precision == nil:
			head.Precision = kept.entry.Precision
		case kept.entry.Scale != nil && head.Scale == nil:
			head.Scale = kept.entry.Scale
		case kept.entry.Pattern != "" && head.Pattern == "":
			head.Pattern, head.PatternMessage = kept.entry.Pattern, kept.entry.PatternMessage
		default:
			constraints = append(constraints, kept.entry)
		}
	}
	if head.MultipleOf == nil {
		head.MultipleOf = copyOf(facts.unparsedModulus)
	}
	constraints[0] = head
	return constraints
}

// head returns a struct of the plan's own holding every bound facts
// intersects but its entries, aliasing no field of the document.
func (facts constraintsFacts) head() *ir.Constraints {
	return &ir.Constraints{
		Min:            copyOf(facts.min.text),
		ExclusiveMin:   copyOf(facts.exclusiveMin.text),
		Max:            copyOf(facts.max.text),
		ExclusiveMax:   copyOf(facts.exclusiveMax.text),
		MinLength:      copyOf(facts.bounds.MinLength),
		MaxLength:      copyOf(facts.bounds.MaxLength),
		PatternMessage: facts.bounds.PatternMessage,
		MinItems:       copyOf(facts.bounds.MinItems),
		MaxItems:       copyOf(facts.bounds.MaxItems),
		UniqueItems:    facts.bounds.UniqueItems,
		MinProperties:  copyOf(facts.bounds.MinProperties),
		MaxProperties:  copyOf(facts.bounds.MaxProperties),
	}
}

// copyOf returns a pointer to a copy of what value points at, nil for nil, so
// an intersected struct aliases no field of the document.
func copyOf[T any](value *T) *T {
	if value == nil {
		return nil
	}
	held := *value
	return &held
}
