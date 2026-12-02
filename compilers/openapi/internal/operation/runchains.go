// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/ir"
)

// runChains is what operation's settlements read of the registry they receive
// and its alias chains: the registry and its lookup, the index of its chains
// the settlements are handed (compile.Settlement), and, over it, the first
// encoding a scalar of each alias's chain names, each chain read once for the
// run. Of a chain's end it holds only the ID, reading the node when asked.
// Like its index, it is not safe for concurrent use.
type runChains struct {
	reg       ir.TypeRegistry
	lookup    func(ir.TypeID) (ir.TypeDef, bool)
	index     *ir.AliasChainIndex
	encodings *ir.AliasChainAnswers[string]
}

// newRunChains returns the readings of reg's alias chains, reading types
// through lookup, a lookup of reg, and chains through index, an index over
// the same types.
func newRunChains(reg ir.TypeRegistry, lookup func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex) *runChains {
	encodings := ir.NewAliasChainAnswers(index, func(ir.TypeID, ir.TypeDef) string { return "" },
		func(scalar *ir.Scalar, next string) string {
			if scalar.Encoding.Encodes() {
				return scalar.Encoding.Name
			}
			return next
		})
	return &runChains{reg: reg, lookup: lookup, index: index, encodings: encodings}
}

// runChainsOf returns the run's readings of reg's alias chains through
// aliases, built at the first settlement reading them. Each form body, item
// and stream settles on its own, so a run's settlements share the readings,
// each chain's encoding read once for the run. Every settlement of a run is
// handed one index; readings built over another are not reused, so none
// answers for an index it does not read.
func runChainsOf(serviceContext service.Ctx, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) *runChains {
	chains := lowering.Settled(serviceContext.Ctx, func() *runChains { return newRunChains(reg, reg.Lookup, aliases) })
	if chains.index != aliases {
		return newRunChains(reg, reg.Lookup, aliases)
	}
	return chains
}

// end returns the type the chain of alias scalars from id ends on, however
// long: found false, and no type, where a link names no node, and cyclic where
// it meets an alias twice, which ends it on that alias.
func (chains *runChains) end(id ir.TypeID) chainEnd {
	end, cyclic := chains.index.End(id)
	typeDef, found := chains.lookup(end)
	return chainEnd{typeDef: typeDef, found: found, cyclic: cyclic}
}

// chainEnd is the type a chain of alias scalars ends on (runChains.end).
type chainEnd struct {
	typeDef ir.TypeDef
	found   bool
	cyclic  bool
}

// firstEncoding returns the name of the encoding the nearest scalar of the
// chain from id naming one names, and "" where none does or the chain is
// cyclic or names no node.
func (chains *runChains) firstEncoding(id ir.TypeID) string {
	name, _ := chains.encodings.AnswerFor(id)
	return name
}
