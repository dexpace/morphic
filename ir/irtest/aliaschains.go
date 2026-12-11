// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest

import (
	"fmt"
	"math/rand/v2"

	"github.com/dexpace/morphic/ir"
)

// ChainAlias returns the TypeID of the alias at zero-based hop in AliasChain.
func ChainAlias(hop int) ir.TypeID {
	return ir.TypeID(fmt.Sprintf("type/I%d", hop))
}

// ChainUse returns the TypeID of the use alias at zero-based hop in
// ManyUsesOfOneChain.
func ChainUse(hop int) ir.TypeID {
	return ir.TypeID(fmt.Sprintf("type/use%d", hop))
}

// AliasChain returns a registry holding the integer primitive, a chain of
// count aliases from ChainAlias(0) over integer through ChainAlias(count-1),
// the model type/m, the opaque scalar type/opaque, the cycle type/A <->
// type/B entered from type/X, the self-naming type/self, type/dangling naming
// the absent type/ghost, and the scalars type/P and type/Q over type/m.
func AliasChain(count int) ir.TypeRegistry {
	integerID := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	types := DocOf(
		&ir.Primitive{ID: integerID, PrimitiveKind: ir.PrimitiveInteger},
		ModelOf("type/m", nil),
		ScalarOf("type/opaque", ""),
		ScalarOf("type/A", "type/B"),
		ScalarOf("type/B", "type/A"),
		ScalarOf("type/X", "type/A"),
		ScalarOf("type/self", "type/self"),
		ScalarOf("type/dangling", "type/ghost"),
		ScalarOf("type/P", "type/m"),
		ScalarOf("type/Q", "type/m"),
	).Types
	below := integerID
	for hop := range count {
		aliasID := ChainAlias(hop)
		types[aliasID] = ScalarOf(aliasID, below)
		below = aliasID
	}
	return types
}

// ManyUsesOfOneChain returns AliasChain(count) with count additional aliases
// ChainUse(0) through ChainUse(count-1), each over the matching ChainAlias,
// modelling many fields typed across one shared chain.
func ManyUsesOfOneChain(count int) ir.TypeRegistry {
	types := AliasChain(count)
	for hop := range count {
		useID := ChainUse(hop)
		types[useID] = ScalarOf(useID, ChainAlias(hop))
	}
	return types
}

// AliasForest builds a random registry of one to sixty aliases over two
// models, the integer primitive, an opaque scalar, and an absent ID, plus
// every alias and terminal ID in the forest. Each alias targets an earlier
// alias, a terminal ID, or occasionally a later alias to form cycles. When
// random is nil, a deterministic default source is used.
func AliasForest(random *rand.Rand) (ir.TypeRegistry, []ir.TypeID) {
	if random == nil {
		random = rand.New(rand.NewPCG(0, 0))
	}
	integerID := ir.PrimitiveTypeID(ir.PrimitiveInteger)
	types := DocOf(
		&ir.Primitive{ID: integerID, PrimitiveKind: ir.PrimitiveInteger},
		ModelOf("type/m1", nil),
		ModelOf("type/m2", nil),
		ScalarOf("type/opaque", ""),
	).Types
	ends := []ir.TypeID{integerID, "type/m1", "type/m2", "type/opaque", "type/ghost"}
	count := 1 + random.IntN(60)
	ids := make([]ir.TypeID, count, count+len(ends))
	for index := range ids {
		ids[index] = ir.TypeID(fmt.Sprintf("type/a%02d", index))
	}
	for index, aliasID := range ids {
		var base ir.TypeID
		switch draw := random.IntN(20); {
		case draw == 0 && index+1 < count:
			base = ids[index+1+random.IntN(count-index-1)]
		case draw < 4 || index == 0:
			base = ends[random.IntN(len(ends))]
		default:
			base = ids[random.IntN(index)]
		}
		types[aliasID] = ScalarOf(aliasID, base)
	}
	return types, append(ids, ends...)
}

// WalkedChain is a direct walk of id's alias chain in types without an index.
// It returns each alias scalar visited and its Base target in order until a
// non-alias type or a repeated alias ID, reporting cyclic true in the second
// case.
func WalkedChain(types ir.TypeRegistry, id ir.TypeID) (aliases, bases []ir.TypeID, cyclic bool) {
	seen := map[ir.TypeID]bool{}
	for {
		base, alias := ir.AliasBase(types, id)
		if !alias {
			return aliases, bases, false
		}
		if seen[id] {
			return aliases, bases, true
		}
		seen[id] = true
		aliases = append(aliases, id)
		bases = append(bases, base)
		id = base
	}
}

// CountingLookup returns a lookup function over types that increments *reads
// on every call when reads is non-nil.
func CountingLookup(types ir.TypeRegistry, reads *int) func(ir.TypeID) (ir.TypeDef, bool) {
	return func(id ir.TypeID) (ir.TypeDef, bool) {
		if reads != nil {
			*reads++
		}
		typeDef, ok := types[id]
		return typeDef, ok
	}
}
