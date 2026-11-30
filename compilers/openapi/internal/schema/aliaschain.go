// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"reflect"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/ir"
)

// aliasChains holds the run's index of its alias chains (RunAliasChainIndex).
// Every settlement of the run reads it, the member settlement first, which is
// a completion, so it rests on no store contract: what keeps it sound is that
// no alias changes once the settlements begin, which compile.Types.Finish
// checks of every alias and the node each names
// (compile/alias-base-rewritten). Like the index, it is not safe for concurrent
// use.
type aliasChains struct {
	over  ir.TypeRegistry
	index *ir.AliasChainIndex
}

// RunAliasChainIndex returns the run's index of its alias chains, built on
// first use over reg, the registry the settlements receive, which it reads as
// it stands: every IR alias walk of a run's settlements reads it, so each
// chain is read once for the run however many walks ask of it. A registry
// other than the one it was built over is answered by an index of its own, so
// no index answers for a registry it does not read.
func RunAliasChainIndex(loweringContext lowering.Ctx, reg ir.TypeRegistry) *ir.AliasChainIndex {
	chains := lowering.Settled(loweringContext, func() *aliasChains {
		return &aliasChains{over: reg, index: ir.NewAliasChainIndex(registryLookup(reg))}
	})
	if reflect.ValueOf(chains.over).UnsafePointer() != reflect.ValueOf(reg).UnsafePointer() {
		return ir.NewAliasChainIndex(registryLookup(reg))
	}
	return chains.index
}

// registryLookup is the lookup of reg an alias index and its readings read
// types through.
func registryLookup(reg ir.TypeRegistry) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		typeDef, held := reg[id]
		return typeDef, held
	}
}
