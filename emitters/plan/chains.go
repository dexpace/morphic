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
	// scalars holds, for each scalar a walk has passed, its chain and what
	// joining its own constraints to the chain beyond found at it.
	scalars map[ir.TypeID]settledScalar
	// passed are the decorators or scalars on the chain being read, emptied
	// after each walk.
	passed map[ir.TypeID]struct{}
	// steps counts the turns the walks have taken, each reading one type: what
	// they cost.
	steps int
}

// newBaseChains returns the chains of types, none read yet.
func newBaseChains(types ir.TypeRegistry) *baseChains {
	return &baseChains{
		types:       types,
		sensitivity: map[ir.TypeID]bool{},
		aliases:     map[ir.TypeID]ir.TypeID{},
		scalars:     map[ir.TypeID]settledScalar{},
		passed:      map[ir.TypeID]struct{}{},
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

// settledScalar is a scalar's chain as a walk settled it, with the findings
// joining the scalar's own constraints to the chain beyond reported.
type settledScalar struct {
	chain    *ScalarChain
	unjoined []ir.Diagnostic
}

// passedScalar is a scalar a walk passed, under the ID the registry holds it
// at.
type passedScalar struct {
	scalar *ir.Scalar
	id     ir.TypeID
}

// scalar returns the chain of the scalar at id
// (docs/emitters/plan/types.md#a-scalars-chain), nil where id names none, and
// what joining that scalar's own constraints to the chain beyond reports: each
// bound dropped once, at the scalar that drops it, however many lead into it.
func (c *baseChains) scalar(id ir.TypeID) (*ScalarChain, []ir.Diagnostic) {
	if settled, read := c.scalars[id]; read {
		return settled.chain, settled.unjoined
	}
	lead, cycle, beyond := c.walkScalars(id)
	if len(lead) == 0 && len(cycle) == 0 {
		return nil, nil
	}
	if len(cycle) > 0 {
		c.settleCycle(cycle)
		beyond = *c.scalars[cycle[0].id].chain
	}
	for _, link := range slices.Backward(lead) {
		beyond = c.settleScalar(link, beyond)
	}
	settled := c.scalars[id]
	return settled.chain, settled.unjoined
}

// walkScalars returns the scalars along id's Base chain that no walk settled,
// in order, split where the chain returns to one it passed: lead leads into
// cycle, which is empty where it returns to none. beyond is what the chain
// past lead holds where cycle is empty: a settled scalar's chain, or only a
// root, the type ending it where the registry holds one.
func (c *baseChains) walkScalars(id ir.TypeID) (lead, cycle []passedScalar, beyond ScalarChain) {
	// Each turn ends the walk or passes a scalar not passed before, so the
	// walk takes no more turns than the registry holds types, and one.
	for at := id; ; {
		c.steps++
		if settled, read := c.scalars[at]; read {
			beyond = *settled.chain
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
				beyond.Root = at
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
// around the cycle from it, and no root. The rest of the cycle from a scalar
// is a suffix of it and a prefix, each folded once, so settling takes a join
// for each scalar rather than one for each pair: the join is associative, so
// how the rest is split changes no result.
func (c *baseChains) settleCycle(cycle []passedScalar) {
	// after[i] is cycle[i:] joined.
	after := make([]ScalarChain, len(cycle)+1)
	for i := len(cycle) - 1; i >= 0; i-- {
		after[i], _ = joinChain(ownChain(cycle[i].scalar), after[i+1])
	}
	var before ScalarChain // cycle[:i] joined
	for i, link := range cycle {
		beyond, _ := joinChain(after[i+1], before)
		c.settleScalar(link, beyond)
		before, _ = joinChain(before, ownChain(link.scalar))
	}
}

// settleScalar records the chain of link's scalar over beyond, and the
// findings joining them reports at it, and returns the chain.
func (c *baseChains) settleScalar(link passedScalar, beyond ScalarChain) ScalarChain {
	chain, unjoined := joinChain(ownChain(link.scalar), beyond)
	diags := make([]ir.Diagnostic, 0, len(unjoined))
	for _, bound := range unjoined {
		diags = append(diags, scalarBoundUnjoined(link.scalar, bound))
	}
	c.scalars[link.id] = settledScalar{chain: &chain, unjoined: diags}
	return chain
}
