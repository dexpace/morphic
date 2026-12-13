// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import "github.com/dexpace/morphic/ir"

// decoratorAliases resolves each decorator's Base chain to the first type that
// is not one (docs/emitters/refine/decorators.md), walking each chain once
// however many decorators lead into it: a walk settles every decorator it
// passed, so the walks of one registry together take a step per decorator and
// one per question.
type decoratorAliases struct {
	types ir.TypeRegistry
	// aliases holds, for each decorator a walk has passed, the type its chain
	// ends at, "" where it ends at none.
	aliases map[ir.TypeID]ir.TypeID
	// passed are the decorators on the chain being read, emptied after each
	// walk.
	passed map[ir.TypeID]struct{}
	// steps counts the turns the walks have taken, each reading one type: what
	// they cost.
	steps int
}

// newDecoratorAliases returns the alias resolver for types, none read yet.
func newDecoratorAliases(types ir.TypeRegistry) *decoratorAliases {
	return &decoratorAliases{
		types:   types,
		aliases: map[ir.TypeID]ir.TypeID{},
		passed:  map[ir.TypeID]struct{}{},
	}
}

// alias returns the type every reference to id is emitted as
// (docs/emitters/refine/decorators.md): for a decorator, the first type along
// its Base chain that is not one. It is "" for a type that is no decorator,
// and for a decorator collapsing nowhere: one whose chain returns to a
// decorator it passed, or ends at a type the registry does not hold.
func (a *decoratorAliases) alias(id ir.TypeID) ir.TypeID {
	if settled, read := a.aliases[id]; read {
		return settled
	}
	var chain []ir.TypeID
	var end ir.TypeID
	// Each turn ends the walk or passes a decorator not passed before, so the
	// walk takes no more turns than the registry holds types, and one.
	for at := id; ; {
		a.steps++
		if settled, read := a.aliases[at]; read {
			end = settled
			break
		}
		if _, returned := a.passed[at]; returned {
			break
		}
		typeDef := a.types[at]
		base, decorator := ir.Decorated(typeDef)
		if !decorator {
			if !ir.IsNilTypeDef(typeDef) {
				end = at
			}
			break
		}
		a.passed[at] = struct{}{}
		chain = append(chain, at)
		at = base.Target
	}
	clear(a.passed)
	if len(chain) == 0 {
		return ""
	}
	for _, decorator := range chain {
		a.aliases[decorator] = end
	}
	return end
}
