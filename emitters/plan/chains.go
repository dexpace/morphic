// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// baseChains reads what a type takes from the types its Base chain reaches,
// each chain once however many types lead into it: a walk settles every type
// it passed, so the walks of one registry together take a step per type and
// one per question.
type baseChains struct {
	types ir.TypeRegistry
	// sensitivity holds, for each type with a Base a walk has passed, whether
	// its chain reaches a Sensitive type: false while the type is on the chain
	// being read, so a chain returning to it ends there.
	sensitivity map[ir.TypeID]bool
	// aliases holds, for each decorator a walk has passed, the type its chain
	// ends at, "" where it ends at none.
	aliases map[ir.TypeID]ir.TypeID
	// scalars holds, for each scalar a walk has passed, its chain.
	scalars map[ir.TypeID]settledScalar
	// conjunctKeys numbers each pattern text and modulus value a scalar's own
	// constraints state, in the order they are read.
	conjunctKeys map[conjunctKey]int
	// passed are the decorators or scalars on the chain being read, emptied
	// after each walk.
	passed map[ir.TypeID]struct{}
	// steps counts the turns the walks have taken, each reading one type: what
	// they cost.
	steps int
	// parsedBytes counts the bytes of bound text the scalar walks have parsed:
	// what reading their constraints costs.
	parsedBytes int
	// joins counts the chains the scalar walks have joined: what settling
	// them costs.
	joins int
}

// newBaseChains returns the chains of types, none read yet.
func newBaseChains(types ir.TypeRegistry) *baseChains {
	return &baseChains{
		types:        types,
		sensitivity:  map[ir.TypeID]bool{},
		aliases:      map[ir.TypeID]ir.TypeID{},
		scalars:      map[ir.TypeID]settledScalar{},
		conjunctKeys: map[conjunctKey]int{},
		passed:       map[ir.TypeID]struct{}{},
	}
}

// sensitive reports whether id names a type that is Sensitive, or whose Base
// chain reaches one, as ir.FlattenedProperties reads a member's type. A chain
// is followed through models and scalars, the kinds with a Base, and ends at a
// type the registry does not hold.
func (c *baseChains) sensitive(id ir.TypeID) bool {
	var chain []ir.TypeID
	found := false
	// Each turn ends the walk or marks a type not marked before, so the walk
	// takes no more turns than the registry holds types, and one.
	for {
		c.steps++
		if known, read := c.sensitivity[id]; read {
			found = known
			break
		}
		td := c.types[id]
		if ir.IsNilTypeDef(td) {
			break
		}
		if td.Common().Sensitive {
			found = true
			break
		}
		base := baseOf(td)
		if base == nil {
			break
		}
		c.sensitivity[id] = false
		chain = append(chain, id)
		id = base.Target
	}
	for _, passed := range chain {
		c.sensitivity[passed] = found
	}
	return found
}

// baseOf returns the Base of a model or a scalar, nil where it has none, and
// nil for every other kind, none of which has one.
func baseOf(td ir.TypeDef) *ir.TypeRef {
	switch t := td.(type) {
	case *ir.Model:
		return t.Base
	case *ir.Scalar:
		return t.Base
	default:
		return nil
	}
}

// alias returns the type every reference to id is emitted as
// (docs/emitters/refine/decorators.md): for a decorator, the first type along
// its Base chain that is not one. It is "" for a type that is no decorator,
// and for a decorator collapsing nowhere: one whose chain returns to a
// decorator it passed, or ends at a type the registry does not hold.
func (c *baseChains) alias(id ir.TypeID) ir.TypeID {
	if settled, read := c.aliases[id]; read {
		return settled
	}
	var chain []ir.TypeID
	var end ir.TypeID
	// Each turn ends the walk or passes a decorator not passed before, so the
	// walk takes no more turns than the registry holds types, and one.
	for at := id; ; {
		c.steps++
		if settled, read := c.aliases[at]; read {
			end = settled
			break
		}
		if _, returned := c.passed[at]; returned {
			break
		}
		td := c.types[at]
		base, decorator := ir.Decorated(td)
		if !decorator {
			if !ir.IsNilTypeDef(td) {
				end = at
			}
			break
		}
		c.passed[at] = struct{}{}
		chain = append(chain, at)
		at = base.Target
	}
	clear(c.passed)
	if len(chain) == 0 {
		return ""
	}
	for _, decorator := range chain {
		c.aliases[decorator] = end
	}
	return end
}

// settledScalar is a scalar's chain as a walk settled it, as the plan holds
// it and as a join reads it.
type settledScalar struct {
	chain *ScalarChain
	fold  chainFold
}

// passedScalar is a scalar a walk passed, under the ID the registry holds it
// at.
type passedScalar struct {
	scalar *ir.Scalar
	id     ir.TypeID
}

// scalar returns the chain of the scalar at id
// (docs/emitters/plan/types.md#a-scalars-chain), nil where id names none.
func (c *baseChains) scalar(id ir.TypeID) *ScalarChain {
	if settled, read := c.scalars[id]; read {
		return settled.chain
	}
	lead, cycle, beyond := c.walkScalars(id)
	if len(lead) == 0 && len(cycle) == 0 {
		return nil
	}
	if len(cycle) > 0 {
		c.settleCycle(cycle)
		beyond = c.scalars[cycle[0].id].fold
	}
	for _, link := range slices.Backward(lead) {
		beyond = c.settle(link.id, c.joinChain(c.ownChain(link.scalar), beyond))
	}
	return c.scalars[id].chain
}

// walkScalars returns the scalars along id's Base chain that no walk settled,
// in order, split where the chain returns to one it passed: lead leads into
// cycle, which is empty where it returns to none. beyond is what the chain
// past lead holds where cycle is empty: a settled scalar's chain, or only a
// root, the type ending it where the registry holds one.
func (c *baseChains) walkScalars(id ir.TypeID) (lead, cycle []passedScalar, beyond chainFold) {
	// Each turn ends the walk or passes a scalar not passed before, so the
	// walk takes no more turns than the registry holds types, and one.
	for at := id; ; {
		c.steps++
		if settled, read := c.scalars[at]; read {
			beyond = settled.fold
			break
		}
		if _, returned := c.passed[at]; returned {
			split := slices.IndexFunc(lead, func(link passedScalar) bool { return link.id == at })
			lead, cycle = lead[:split], lead[split:]
			break
		}
		td := c.types[at]
		scalar, isScalar := td.(*ir.Scalar)
		if !isScalar || scalar == nil {
			if !ir.IsNilTypeDef(td) {
				beyond.root = at
			}
			break
		}
		c.passed[at] = struct{}{}
		lead = append(lead, passedScalar{scalar: scalar, id: at})
		if scalar.Base == nil {
			break
		}
		at = scalar.Base.Target
	}
	clear(c.passed)
	return lead, cycle, beyond
}

// settleCycle settles each scalar of cycle, a chain returning to its first,
// as its own constraints and encoding joined with every other's, read on
// around the cycle from it, and no root. The join is associative and absorbs
// a scalar met again, as a bound keeps the tightest of what it holds, the
// nearer on a tie, each pattern and modulus once, and every other field the
// nearest, so a scalar's chain is its own over the next scalar's: the first
// settles over the cycle joined, and each other in one join, reading each
// scalar once.
func (c *baseChains) settleCycle(cycle []passedScalar) {
	owns := make([]chainFold, len(cycle))
	var beyond chainFold
	for i := len(cycle) - 1; i >= 0; i-- {
		owns[i] = c.ownChain(cycle[i].scalar)
		beyond = c.joinChain(owns[i], beyond)
	}
	beyond = c.settle(cycle[0].id, beyond)
	for i := len(cycle) - 1; i > 0; i-- {
		beyond = c.settle(cycle[i].id, c.joinChain(owns[i], beyond))
	}
}

// settle records fold as the chain of the scalar at id, and returns it.
func (c *baseChains) settle(id ir.TypeID, fold chainFold) chainFold {
	c.scalars[id] = settledScalar{chain: fold.scalarChain(), fold: fold}
	return fold
}

// ownChain returns what scalar itself states of its chain: its own
// constraints and encoding, and no root.
func (c *baseChains) ownChain(scalar *ir.Scalar) chainFold {
	return chainFold{encoding: ownEncoding(scalar.Encoding), constraints: c.ownConstraints(scalar.Constraints)}
}

// ownEncoding returns the fold of own, one scalar's encoding.
func ownEncoding(own *ir.Encoding) encodingFold {
	if own == nil {
		return encodingFold{}
	}
	return encodingFold{declared: own, merged: *own}
}

// ownConstraints returns the fold of own, one scalar's constraints: each
// numeric bound parsed, and its MultipleOf and Pattern each a conjunct, or its
// MultipleOf kept apart where it does not parse.
func (c *baseChains) ownConstraints(own *ir.Constraints) constraintsFold {
	if own == nil {
		return constraintsFold{}
	}
	fold := constraintsFold{
		stated: own, bounds: joinCounts(*own, ir.Constraints{}),
		min: c.parse(own.Min), exclusiveMin: c.parse(own.ExclusiveMin),
		max: c.parse(own.Max), exclusiveMax: c.parse(own.ExclusiveMax),
	}
	if modulus := c.parse(own.MultipleOf); modulus.parsed {
		fold.conjuncts = append(fold.conjuncts, conjunct{
			entry: &ir.Constraints{MultipleOf: copyOf(own.MultipleOf)}, key: c.keyOf(conjunctKey{modulus: modulus.value}),
		})
	} else {
		fold.unparsedModulus = own.MultipleOf
	}
	if own.Pattern != "" {
		fold.conjuncts = append(fold.conjuncts, conjunct{
			entry: &ir.Constraints{Pattern: own.Pattern, PatternMessage: own.PatternMessage},
			key:   c.keyOf(conjunctKey{pattern: own.Pattern}),
		})
	}
	return fold
}

// parse returns text as a join reads it, the zero parsedBound for nil.
func (c *baseChains) parse(text *ir.BigVal) parsedBound {
	if text == nil {
		return parsedBound{}
	}
	c.parsedBytes += len(*text)
	value, err := text.Decimal()
	return parsedBound{text: text, value: value, parsed: err == nil}
}

// keyOf returns the run's number for key, numbering it where no scalar
// read before states it.
func (c *baseChains) keyOf(key conjunctKey) int {
	number, read := c.conjunctKeys[key]
	if !read {
		number = len(c.conjunctKeys)
		c.conjunctKeys[key] = number
	}
	return number
}
