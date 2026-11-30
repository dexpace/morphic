// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compile

import (
	"encoding/json/v2"
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// aliasCopies holds what a reading of an alias chain takes from each alias
// scalar and the node it names (chainReading), as they were when the
// settlements began, or when the settlement registering the alias returned:
// the copy every reader of an alias chain relies on, since the alias index and
// its memos read each link and each chain's end once for the settlements that
// follow.
type aliasCopies struct {
	// named holds, for each alias, the ID its Base named when it was copied.
	named map[ir.TypeID]ir.TypeID
	// encoded holds the reading of each alias and of each node an alias names.
	encoded map[ir.TypeID]string
}

// copyAliases copies each alias scalar of reg that ids names and the node it
// names, unless one is copied already.
func (copies *aliasCopies) copyAliases(reg ir.TypeRegistry, ids []ir.TypeID) {
	for _, id := range ids {
		base, alias := ir.AliasBase(reg, id)
		if _, copied := copies.named[id]; !alias || copied {
			continue
		}
		copies.named[id] = base
		for _, node := range [2]ir.TypeID{id, base} {
			if _, encoded := copies.encoded[node]; !encoded {
				copies.encoded[node] = chainReading(reg[node])
			}
		}
	}
}

// rewritten returns, in sorted order, each alias whose reading differs from
// its copy, or whose node named reads otherwise than that node's copy.
func (copies *aliasCopies) rewritten(reg ir.TypeRegistry) []ir.TypeID {
	changed := make(map[ir.TypeID]bool, len(copies.encoded))
	for id, encoded := range copies.encoded {
		changed[id] = chainReading(reg[id]) != encoded
	}
	var out []ir.TypeID
	for _, alias := range slices.Sorted(maps.Keys(copies.named)) {
		if changed[alias] || changed[copies.named[alias]] {
			out = append(out, alias)
		}
	}
	return out
}

// chainReading is what a reading of an alias chain may take from typeDef: the
// whole of an alias scalar, a link of the chain, and of a node that is none,
// where a chain ends, its kind and ID and, of a scalar or a primitive, the
// fields its values are read by, its Constraints and Encoding or its
// PrimitiveKind. No reading takes anything else of an end through its chain,
// such as a model's members, which settlements fold. An absent node or a
// typed nil is spelled as no encoding is.
func chainReading(typeDef ir.TypeDef) string {
	if ir.IsNilTypeDef(typeDef) {
		return "absent"
	}
	switch node := typeDef.(type) {
	case *ir.Scalar:
		if node.Base != nil {
			return encodedNode(node)
		}
		return encodedNode(&ir.Scalar{ID: node.ID, Constraints: node.Constraints, Encoding: node.Encoding})
	case *ir.Primitive:
		return encodedNode(&ir.Primitive{ID: node.ID, PrimitiveKind: node.PrimitiveKind})
	default:
		return string(node.Kind()) + " " + string(node.Common().ID)
	}
}

// encodedNode is typeDef's encoding, which tags its kind, so a node swapped
// for one of another kind spelling the same fields differs too, or the error
// refusing one that does not encode.
func encodedNode(typeDef ir.TypeDef) string {
	encoded, err := json.Marshal(typeDef, json.Deterministic(true))
	if err != nil {
		return "unencodable: " + err.Error()
	}
	return string(encoded)
}
