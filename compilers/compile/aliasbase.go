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

// aliasDigests holds, as a digest, what a reading of an alias chain takes from
// each alias scalar and the node it names (chainReadingDigest), as they were
// when the settlements began, or when the settlement registering the alias
// returned: the copy every reader of an alias chain relies on, since the alias
// index and its memos read each node on a chain and each chain's end once for
// the settlements that follow.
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
// may take from typeDef: the whole of an alias scalar, a node on the chain, and
// of a node that is none, where a chain ends, its kind and ID and, of a scalar
// or a primitive, the fields its values are read by, its Constraints and
// Encoding or its PrimitiveKind. No reading takes anything else of an end
// through its chain, such as a model's members, which settlements fold. An
// absent node or a typed nil is spelled as no encoding is.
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
	default:
		return sha256.Sum256([]byte(string(node.Kind()) + " " + string(node.Common().ID)))
	}
}

// nodeDigest is the digest of typeDef's encoding, which tags its kind, so a
// node swapped for one of another kind spelling the same fields differs too,
// or of the error refusing one that does not encode. The encoding streams into
// the digest, so a reading holds no copy of an alias, whose examples may be
// large, and allocates alike whether or not a collection emptied the
// encoder's pooled buffer.
func nodeDigest(typeDef ir.TypeDef) [sha256.Size]byte {
	digest := sha256.New()
	if err := json.MarshalWrite(digest, typeDef, json.Deterministic(true)); err != nil {
		return sha256.Sum256([]byte("unencodable: " + err.Error()))
	}
	return [sha256.Size]byte(digest.Sum(nil))
}
