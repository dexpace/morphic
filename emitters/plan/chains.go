// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// scalarChains walks each scalar's Base chain to its root
// (docs/emitters/plan/types.md#a-scalars-chain), each chain once however many
// scalars lead into it: a walk settles every scalar it passed, so the walks
// of one registry together take a step per scalar and one per question. It is
// not ir.AliasChainValues, which answers nothing for a cyclic chain or one
// ending at a type the registry does not hold, where each scalar still has a
// chain.
type scalarChains struct {
	types ir.TypeRegistry
	// scalars holds, for each scalar a walk has passed, its chain.
	scalars map[ir.TypeID]settledScalar
	// entryKeys numbers each pattern text, modulus value, precision and
	// scale a scalar's own constraints state, in the order they are read.
	entryKeys map[keywordEntryKey]int
	// passed are the scalars on the chain being read, emptied after each walk.
	passed map[ir.TypeID]struct{}
	// steps counts the turns the walks have taken, each reading one type: what
	// they cost.
	steps int
	// parsedBytes counts the bytes of bound text the walks have parsed: what
	// reading their constraints costs.
	parsedBytes int
	// extensions counts the chains the walks have extended: what settling
	// them costs.
	extensions int
	// comparisons counts the entry keys the intersections have compared: what
	// keeping each pattern, modulus, precision and scale once costs.
	comparisons int
}

// newScalarChains returns the scalar chains of types, none read yet.
func newScalarChains(types ir.TypeRegistry) *scalarChains {
	return &scalarChains{
		types:     types,
		scalars:   map[ir.TypeID]settledScalar{},
		entryKeys: map[keywordEntryKey]int{},
		passed:    map[ir.TypeID]struct{}{},
	}
}

// settledScalar is a scalar's chain as a walk settled it, as the plan holds
// it and as extending a chain reads it.
type settledScalar struct {
	chain *ScalarChain
	facts chainFacts
}

// passedScalar is a scalar a walk passed, under the ID the registry holds it
// at.
type passedScalar struct {
	scalar *ir.Scalar
	id     ir.TypeID
}

// scalar returns the chain of the scalar at id
// (docs/emitters/plan/types.md#a-scalars-chain), nil where id names none.
func (c *scalarChains) scalar(id ir.TypeID) *ScalarChain {
	if settled, read := c.scalars[id]; read {
		return settled.chain
	}
	lead, cycle, beyond := c.walkScalars(id)
	if len(lead) == 0 && len(cycle) == 0 {
		return nil
	}
	if len(cycle) > 0 {
		c.settleCycle(cycle)
		beyond = c.scalars[cycle[0].id].facts
	}
	for _, link := range slices.Backward(lead) {
		beyond = c.settle(link.id, c.extendChain(c.ownChain(link.scalar), beyond))
	}
	return c.scalars[id].chain
}

// walkScalars returns the scalars along id's Base chain that no walk settled,
// in order, split where the chain returns to one it passed: lead leads into
// cycle, which is empty where it returns to none. beyond is what the chain
// past lead holds where cycle is empty: a settled scalar's chain, or only a
// root, the type ending it where the registry holds one.
func (c *scalarChains) walkScalars(id ir.TypeID) (lead, cycle []passedScalar, beyond chainFacts) {
	// Each turn ends the walk or passes a scalar not passed before, so the
	// walk takes no more turns than the registry holds types, and one.
	for at := id; ; {
		c.steps++
		if settled, read := c.scalars[at]; read {
			beyond = settled.facts
			break
		}
		if _, returned := c.passed[at]; returned {
			split := slices.IndexFunc(lead, func(link passedScalar) bool { return link.id == at })
			lead, cycle = lead[:split], lead[split:]
			break
		}
		typeDef := c.types[at]
		scalar, isScalar := typeDef.(*ir.Scalar)
		if !isScalar || scalar == nil {
			if !ir.IsNilTypeDef(typeDef) {
				beyond.root = at
			}
			break
		}
		c.passed[at] = struct{}{}
		lead = append(lead, passedScalar{scalar: scalar, id: at})
		// A Base naming no type ends the chain at none, as it ends an alias's.
		if scalar.Base == nil || scalar.Base.Target == "" {
			break
		}
		at = scalar.Base.Target
	}
	clear(c.passed)
	return lead, cycle, beyond
}

// settleCycle settles each scalar of cycle, a chain returning to its first,
// as its own constraints and encoding over every other's, read on around the
// cycle from it, and no root. Extending a chain is associative and adds
// nothing for a scalar read again, as a bound keeps the tightest of what it
// holds, the nearer on a tie, each pattern, modulus, precision and scale
// once, and each encoding field the nearest, so a scalar's chain is its own
// over the next scalar's: the first settles over the whole cycle, and each
// other in one extension, reading each scalar once.
func (c *scalarChains) settleCycle(cycle []passedScalar) {
	owns := make([]chainFacts, len(cycle))
	var beyond chainFacts
	for i := len(cycle) - 1; i >= 0; i-- {
		owns[i] = c.ownChain(cycle[i].scalar)
		beyond = c.extendChain(owns[i], beyond)
	}
	beyond = c.settle(cycle[0].id, beyond)
	for i := len(cycle) - 1; i > 0; i-- {
		beyond = c.settle(cycle[i].id, c.extendChain(owns[i], beyond))
	}
}

// settle records facts as the chain of the scalar at id, and returns it.
func (c *scalarChains) settle(id ir.TypeID, facts chainFacts) chainFacts {
	c.scalars[id] = settledScalar{chain: facts.scalarChain(), facts: facts}
	return facts
}

// ownChain returns what scalar itself states of its chain: its own
// constraints and encoding, and no root.
func (c *scalarChains) ownChain(scalar *ir.Scalar) chainFacts {
	return chainFacts{encoding: ownEncoding(scalar.Encoding), constraints: c.ownConstraints(scalar.Constraints)}
}

// ownEncoding returns the facts of own, one scalar's encoding.
func ownEncoding(own *ir.Encoding) encodingFacts {
	if own == nil {
		return encodingFacts{}
	}
	return encodingFacts{declared: own, merged: *own}
}

// ownConstraints returns the facts of own, one scalar's constraints: each
// numeric bound parsed, and its MultipleOf, Precision, Scale and Pattern each
// a keywordEntry, or its MultipleOf kept apart where it does not parse.
func (c *scalarChains) ownConstraints(own *ir.Constraints) constraintsFacts {
	if own == nil {
		return constraintsFacts{}
	}
	facts := constraintsFacts{
		stated: own, bounds: intersectCounts(*own, ir.Constraints{}),
		min: c.parse(own.Min), exclusiveMin: c.parse(own.ExclusiveMin),
		max: c.parse(own.Max), exclusiveMax: c.parse(own.ExclusiveMax),
	}
	if modulus := c.parse(own.MultipleOf); modulus.parsed {
		facts.entries = append(facts.entries, keywordEntry{
			entry: &ir.Constraints{MultipleOf: copyOf(own.MultipleOf)},
			key:   c.keyOf(keywordEntryKey{modulus: modulus.value, keyword: ir.ConstraintKeywordMultipleOf}),
		})
	} else {
		facts.unparsedModulus = own.MultipleOf
	}
	if own.Precision != nil {
		facts.entries = append(facts.entries, keywordEntry{
			entry: &ir.Constraints{Precision: copyOf(own.Precision)},
			key:   c.keyOf(keywordEntryKey{count: *own.Precision, keyword: ir.ConstraintKeywordPrecision}),
		})
	}
	if own.Scale != nil {
		facts.entries = append(facts.entries, keywordEntry{
			entry: &ir.Constraints{Scale: copyOf(own.Scale)},
			key:   c.keyOf(keywordEntryKey{count: *own.Scale, keyword: ir.ConstraintKeywordScale}),
		})
	}
	if own.Pattern != "" {
		facts.entries = append(facts.entries, keywordEntry{
			entry: &ir.Constraints{Pattern: own.Pattern, PatternMessage: own.PatternMessage},
			key:   c.keyOf(keywordEntryKey{pattern: own.Pattern, keyword: ir.ConstraintKeywordPattern}),
		})
	}
	return facts
}

// parse returns text as an intersection reads it, the zero parsedBound for
// nil.
func (c *scalarChains) parse(text *ir.DecimalLiteral) parsedBound {
	if text == nil {
		return parsedBound{}
	}
	c.parsedBytes += len(*text)
	value, err := text.Decimal()
	return parsedBound{text: text, value: value, parsed: err == nil}
}

// keyOf returns the run's number for key, numbering it where no scalar
// read before states it.
func (c *scalarChains) keyOf(key keywordEntryKey) int {
	number, read := c.entryKeys[key]
	if !read {
		number = len(c.entryKeys)
		c.entryKeys[key] = number
	}
	return number
}
