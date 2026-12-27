// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/ir"
)

// runChains is what operation's settlements read of the registry and its
// alias chains, each chain's first encoding read once for the run. Of a
// chain's end it holds only the ID, reading the node when asked. Like its
// index, it is not safe for concurrent use.
type runChains struct {
	registry  ir.TypeRegistry
	lookup    ir.TypeLookup
	index     *ir.AliasChainIndex
	encodings *ir.AliasChainValues[string]
}

// firstEncodingStep implements ir.AliasChainStep for the nearest encoding name.
type firstEncodingStep struct{}

// AtEnd returns empty string for a chain end.
func (firstEncodingStep) AtEnd(ir.TypeID, ir.TypeDef) string { return "" }

// FromNext returns scalar's encoding name if it encodes, else next.
func (firstEncodingStep) FromNext(scalar *ir.Scalar, next string) string {
	if scalar.Encoding.Encodes() {
		return scalar.Encoding.Name
	}
	return next
}

// newRunChains returns the readings of registry's alias chains through lookup
// and index, both over registry.
func newRunChains(registry ir.TypeRegistry, lookup ir.TypeLookup, index *ir.AliasChainIndex) *runChains {
	encodings := ir.NewAliasChainValues[string](index, firstEncodingStep{})
	return &runChains{registry: registry, lookup: lookup, index: index, encodings: encodings}
}

// runChainsOf returns the run's readings of registry's alias chains through
// aliases, built at the first settlement reading them and shared by the rest,
// as each form body, item and stream settles on its own. Readings built over
// another index are not reused, so none answers for an index it does not read.
func runChainsOf(serviceContext servicectx.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) *runChains {
	chains := schemactx.FixupStore(serviceContext.Context, func() *runChains { return newRunChains(registry, registry.Lookup, aliases) })
	if chains.index != aliases {
		return newRunChains(registry, registry.Lookup, aliases)
	}
	return chains
}

// end returns the type the chain of alias scalars from id ends on, however
// long: found false, and no type, where a link names no node, and cyclic where
// it repeats an alias, which ends it on that alias.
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
	name, _ := chains.encodings.ValueFor(id)
	return name
}
