// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import "github.com/dexpace/morphic/ir"

// aliasTargets answers, for each alias scalar of a registry, the type it
// stands for, as ir.Supertypes reads a reference: along ir.AliasBase to a type
// that is no alias, or on a cyclic chain to the first type the walk meets
// twice. It reads every chain once, through an ir.AliasChainIndex: one
// newAliasTargets builds settles every alias, so reading it writes nothing and
// is safe for concurrent use, and one lazyAliasTargets builds settles each as
// it is asked.
type aliasTargets struct {
	types ir.TypeRegistry
	index *ir.AliasChainIndex
}

// newAliasTargets settles the chain of every alias scalar of types.
func newAliasTargets(types ir.TypeRegistry) aliasTargets {
	aliases := lazyAliasTargets(types)
	for id := range types {
		if _, alias := ir.AliasBase(types, id); alias {
			aliases.index.End(id)
		}
	}
	return aliases
}

// lazyAliasTargets reads the chains of types as it is asked, each once: a
// reading costs only the chains asked of it, and writes to its index, so it is
// not safe for concurrent use.
func lazyAliasTargets(types ir.TypeRegistry) aliasTargets {
	return aliasTargets{types: types, index: ir.NewAliasChainIndex(types.Lookup)}
}

// target returns the type id stands for, which is id itself when it names no
// alias scalar, answered without reading the index, which settled the
// registry's aliases alone.
func (a aliasTargets) target(id ir.TypeID) ir.TypeID {
	if _, alias := ir.AliasBase(a.types, id); !alias {
		return id
	}
	end, _ := a.index.End(id)
	return end
}
