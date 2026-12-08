// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compile

import (
	"crypto/sha256"
	"encoding/json/v2"
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// aliasDigests holds the digest of what a reading of an alias chain takes from
// each alias scalar and the node it names, as they were when the settlements
// began or the settlement registering the alias returned. The settlements
// share one alias index, whose memos read each chain once, so none may change
// what a reading took.
type aliasDigests struct {
	// baseNamed holds, for each alias, the ID its Base named when it was copied.
	baseNamed map[ir.TypeID]ir.TypeID
	// digestOf holds the digest of the reading of each alias and of each node
	// an alias names.
	digestOf map[ir.TypeID][sha256.Size]byte
}

// digestAliases copies each alias scalar of reg that ids names and the node it
// names, unless one is copied already.
func (digests *aliasDigests) digestAliases(reg ir.TypeRegistry, ids []ir.TypeID) {
	for _, id := range ids {
		base, alias := ir.AliasBase(reg, id)
		if _, copied := digests.baseNamed[id]; !alias || copied {
			continue
		}
		digests.baseNamed[id] = base
		for _, node := range [2]ir.TypeID{id, base} {
			if _, encoded := digests.digestOf[node]; !encoded {
				digests.digestOf[node] = chainReadingDigest(reg[node])
			}
		}
	}
}

// rewrittenAliases returns, in sorted order, each alias whose reading differs from
// its copy, or whose node named reads otherwise than that node's copy.
func (digests *aliasDigests) rewrittenAliases(reg ir.TypeRegistry) []ir.TypeID {
	changed := make(map[ir.TypeID]bool, len(digests.digestOf))
	for id, encoded := range digests.digestOf {
		changed[id] = chainReadingDigest(reg[id]) != encoded
	}
	var out []ir.TypeID
	for _, alias := range slices.Sorted(maps.Keys(digests.baseNamed)) {
		if changed[alias] || changed[digests.baseNamed[alias]] {
			out = append(out, alias)
		}
	}
	return out
}

// chainReadingDigest is the SHA-256 digest of what a reading of an alias chain
// may take from typeDef: the whole of an alias, and of a chain's end its kind
// and ID and the fields a scalar's or a primitive's values are read by. A
// model's members, which settlements fold, are left out, as no reading takes
// them through a chain.
func chainReadingDigest(typeDef ir.TypeDef) [sha256.Size]byte {
	if ir.IsNilTypeDef(typeDef) {
		return sha256.Sum256([]byte("absent"))
	}
	switch node := typeDef.(type) {
	case *ir.Scalar:
		if node.Base != nil {
			return nodeDigest(node)
		}
		return nodeDigest(&ir.Scalar{ID: node.ID, Constraints: node.Constraints, Encoding: node.Encoding})
	case *ir.Primitive:
		return nodeDigest(&ir.Primitive{ID: node.ID, PrimitiveKind: node.PrimitiveKind})
	case *ir.Model, *ir.Union, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return sha256.Sum256([]byte(string(typeDef.Kind()) + " " + string(typeDef.Common().ID)))
}

// nodeDigest is the digest of typeDef's encoding, which tags its kind, or of
// the error refusing it. The encoding streams into the digest, so no copy of
// an alias, whose examples may be large, is held, and allocation does not turn
// on whether a collection emptied the encoder's pooled buffer.
func nodeDigest(typeDef ir.TypeDef) [sha256.Size]byte {
	digest := sha256.New()
	if err := json.MarshalWrite(digest, typeDef, json.Deterministic(true)); err != nil {
		return sha256.Sum256([]byte("unencodable: " + err.Error()))
	}
	return [sha256.Size]byte(digest.Sum(nil))
}
