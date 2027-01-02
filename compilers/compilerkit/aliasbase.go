// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit

import (
	"encoding/json/v2"
	"hash/maphash"
	"io"
	"iter"
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// aliasDigests holds the 128-bit digest of what a reading of an alias chain
// takes from each alias scalar and the node it names, as they were when the
// settlements began or the settlement registering the alias returned. The
// settlements share one alias index, whose memos read each chain once, so none
// may change what a reading took.
type aliasDigests struct {
	// writer streams JSON bytes into first and second in one pass.
	writer io.Writer
	// baseNamed holds, for each alias, the ID its Base named when it was digested.
	baseNamed map[ir.TypeID]ir.TypeID
	// digestOf holds the 128-bit digest of the reading of each alias and of each
	// node an alias names.
	digestOf map[ir.TypeID][2]uint64
	// first and second are independently seeded hashes reused across nodes within
	// one runFixups call.
	first  maphash.Hash
	second maphash.Hash
}

// newAliasDigests prepares a per-runFixups digest table backed by two
// independently seeded maphash.Hash streams.
func newAliasDigests() *aliasDigests {
	digests := &aliasDigests{
		baseNamed: map[ir.TypeID]ir.TypeID{},
		digestOf:  map[ir.TypeID][2]uint64{},
	}
	digests.first.SetSeed(maphash.MakeSeed())
	digests.second.SetSeed(maphash.MakeSeed())
	digests.writer = io.MultiWriter(&digests.first, &digests.second)
	return digests
}

// digestAliases digests each alias scalar of registry that ids names and the
// node it names, unless one is digested already.
func (digests *aliasDigests) digestAliases(registry ir.TypeRegistry, ids iter.Seq[ir.TypeID]) {
	for id := range ids {
		base, alias := ir.AliasBase(registry, id)
		if _, digested := digests.baseNamed[id]; !alias || digested {
			continue
		}
		digests.baseNamed[id] = base
		for _, node := range [2]ir.TypeID{id, base} {
			if _, encoded := digests.digestOf[node]; !encoded {
				digests.digestOf[node] = digests.chainReadingDigest(registry[node])
			}
		}
	}
}

// rewrittenAliases returns, in sorted order, each alias whose reading differs
// from its initial digest, or whose Base target reads otherwise than its
// initial digest.
func (digests *aliasDigests) rewrittenAliases(registry ir.TypeRegistry) []ir.TypeID {
	changed := make(map[ir.TypeID]bool, len(digests.digestOf))
	for id, encoded := range digests.digestOf {
		changed[id] = digests.chainReadingDigest(registry[id]) != encoded
	}
	var out []ir.TypeID
	for _, alias := range slices.Sorted(maps.Keys(digests.baseNamed)) {
		if changed[alias] || changed[digests.baseNamed[alias]] {
			out = append(out, alias)
		}
	}
	return out
}

// chainReadingDigest is the 128-bit digest of what a reading of an alias chain
// may take from typeDef: the whole of an alias, and of a chain's end its kind,
// ID, and the fields chain readers inspect (scalar bounds/encoding, primitive
// kind, enum value type/bounds/closure/members, literal value, model bounds,
// list bounds/encoding, and tuple/map bounds). A model's members, which
// settlements fold, are left out.
func (digests *aliasDigests) chainReadingDigest(typeDef ir.TypeDef) [2]uint64 {
	if ir.IsNilTypeDef(typeDef) {
		return digests.stringDigest("absent")
	}
	switch node := typeDef.(type) {
	case *ir.Scalar:
		if node.Base != nil {
			return digests.nodeDigest(node)
		}
		return digests.nodeDigest(&ir.Scalar{ID: node.ID, Constraints: node.Constraints, Encoding: node.Encoding})
	case *ir.Primitive:
		return digests.nodeDigest(&ir.Primitive{ID: node.ID, PrimitiveKind: node.PrimitiveKind})
	case *ir.Enum:
		return digests.nodeDigest(&ir.Enum{ID: node.ID, ValueType: node.ValueType, Constraints: node.Constraints, Closed: node.Closed, Flags: node.Flags, Members: node.Members})
	case *ir.Literal:
		return digests.nodeDigest(&ir.Literal{ID: node.ID, Value: node.Value, ValueType: node.ValueType})
	case *ir.Model:
		return digests.nodeDigest(&ir.Model{ID: node.ID, Constraints: node.Constraints})
	case *ir.List:
		return digests.nodeDigest(&ir.List{ID: node.ID, Constraints: node.Constraints, Encoding: node.Encoding})
	case *ir.Tuple:
		return digests.nodeDigest(&ir.Tuple{ID: node.ID, Constraints: node.Constraints})
	case *ir.Map:
		return digests.nodeDigest(&ir.Map{ID: node.ID, Constraints: node.Constraints})
	case *ir.Union, *ir.External, *ir.Any:
	default:
	}
	return digests.stringDigest(string(typeDef.Kind()) + " " + string(typeDef.Common().ID))
}

// nodeDigest is the 128-bit digest of typeDef's encoding, which tags its kind,
// or of the error refusing it. The encoding streams into both hashes, so no
// copy of an alias, whose examples may be large, is held, and allocation does
// not turn on whether a collection emptied the encoder's pooled buffer.
func (digests *aliasDigests) nodeDigest(typeDef ir.TypeDef) [2]uint64 {
	digests.first.Reset()
	digests.second.Reset()
	if err := json.MarshalWrite(digests.writer, typeDef, json.Deterministic(true)); err != nil {
		return digests.stringDigest("unencodable: " + err.Error())
	}
	return [2]uint64{digests.first.Sum64(), digests.second.Sum64()}
}

// stringDigest returns the 128-bit digest of text under both seeds.
func (digests *aliasDigests) stringDigest(text string) [2]uint64 {
	return [2]uint64{
		maphash.String(digests.first.Seed(), text),
		maphash.String(digests.second.Seed(), text),
	}
}
