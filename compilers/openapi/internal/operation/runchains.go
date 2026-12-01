// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"reflect"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/ir"
)

// runChains is what operation's settlements read of the registry they receive
// and its alias chains: the registry and its lookup, the run's index of its
// chains (schema.RunAliasChainIndex), and, over it, the first encoding a
// scalar of each alias's chain names, each chain read once for the run. Of a
// chain's end it holds only the ID, reading the node when asked. Like its
// index, it is not safe for concurrent use.
type runChains struct {
	reg       ir.TypeRegistry
	lookup    func(ir.TypeID) (ir.TypeDef, bool)
	index     *ir.AliasChainIndex
	encodings *ir.AliasChainAnswers[string]
}

// lookupOf is the lookup of reg.
func lookupOf(reg ir.TypeRegistry) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		td, found := reg[id]
		return td, found
	}
}

// newRunChains returns the readings of reg's alias chains, reading types
// through lookup, a lookup of reg, and chains through index, an index over
// the same types.
func newRunChains(reg ir.TypeRegistry, lookup func(ir.TypeID) (ir.TypeDef, bool), index *ir.AliasChainIndex) *runChains {
	encodings := ir.NewAliasChainAnswers(index, func(ir.TypeID, ir.TypeDef) string { return "" },
		func(scalar *ir.Scalar, next string) string {
			if scalar.Encoding != nil && scalar.Encoding.Name != "" {
				return scalar.Encoding.Name
			}
			return next
		})
	return &runChains{reg: reg, lookup: lookup, index: index, encodings: encodings}
}

// runChainsOf returns the run's readings of reg's alias chains, built at the
// first settlement reading them, as the run's index is. Every settlement of a
// run receives one registry; one other than the readings were built over is
// read by readings of its own, so no readings answer for a registry they do
// not read.
func runChainsOf(serviceContext service.Ctx, reg ir.TypeRegistry) *runChains {
	build := func() *runChains {
		return newRunChains(reg, lookupOf(reg), schema.RunAliasChainIndex(serviceContext.Ctx, reg))
	}
	chains := lowering.Settled(serviceContext.Ctx, build)
	if reflect.ValueOf(chains.reg).UnsafePointer() != reflect.ValueOf(reg).UnsafePointer() {
		return build()
	}
	return chains
}

// node looks id up in the registry.
func (chains *runChains) node(id ir.TypeID) (ir.TypeDef, bool) {
	return chains.lookup(id)
}

// end returns the type the chain of alias scalars from id ends on, however
// long: found false, and no type, where a link names no node, and cyclic where
// it meets an alias twice, which ends it on that alias.
func (chains *runChains) end(id ir.TypeID) (td ir.TypeDef, found, cyclic bool) {
	end, _, cyclic := chains.index.ChainEnd(id)
	td, found = chains.lookup(end)
	return td, found, cyclic
}

// firstEncoding returns the name of the encoding the nearest scalar of the
// chain from id naming one names, and "" where none does or the chain is
// cyclic or names no node.
func (chains *runChains) firstEncoding(id ir.TypeID) string {
	name, _ := chains.encodings.AnswerFor(id)
	return name
}
