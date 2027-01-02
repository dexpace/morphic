// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// settleCatchAlls fills k.catchAll with the encoding of the parts each
// catch-all among the body's shapes admits
// (docs/compilers/openapi.md#multipart-encoding): each holder memberHolders
// gives, read by ir.CatchAllHolders as passes.Validate reads it, keyed by the
// map or model holding the catch-all. A holder whose parts say nothing gets no
// key. A part is read as a declared part with no encoding entry is
// (catchAllReading.part), since OpenAPI keys an Encoding Object by a property's name
// and a catch-all has none.
func (k partKeys) settleCatchAlls(registry ir.TypeRegistry, chains *runChains) {
	holders, _ := memberHolders(chains, k.body)
	read := catchAllReading{
		unions:    partUnionsOf(k.c),
		chains:    chains,
		multipart: isMultipart(k.mediaType),
		rules:     servicectx.EncodingRules(k.c),
		encodedBy: readContentEncoding(k.c, k.catchAllValues),
	}
	for _, typeID := range holders {
		for _, id := range ir.CatchAllHolders(registry, typeID) {
			if parts, says := read.parts(registry[id]); says {
				k.catchAll[id] = parts
			}
		}
	}
}

// catchAllReading is what reading one body's catch-all parts shares: the
// run's reading of the unions parts name, the run's readings of its alias
// chains, the Encoding Object's rows at the document's minor, whether the body
// is multipart, and what the catch-alls' value schemas write of
// contentEncoding.
type catchAllReading struct {
	unions    *partUnions
	chains    *runChains
	rules     specrules.EncodingRules
	encodedBy contentEncoding
	multipart bool
}

// parts returns the encoding of the parts holder, a map or a model holding a
// catch-all, admits: its value's, and each pattern's, each only where it says
// something (partEncodingEmpty). says is false where neither does.
func (r catchAllReading) parts(holder ir.TypeDef) (parts ir.CatchAllParts, says bool) {
	switch typed := holder.(type) {
	case *ir.Map:
		parts.Value = r.value(typed.Value)
	case *ir.Model:
		if typed.AdditionalProperties.Value != nil {
			parts.Value = r.value(*typed.AdditionalProperties.Value)
		}
		for _, patternProperties := range typed.AdditionalProperties.Patterns {
			if pe := r.part(patternProperties.Value); !partEncodingEmpty(pe) {
				if parts.Patterns == nil {
					parts.Patterns = map[string]ir.PartEncoding{}
				}
				parts.Patterns[patternProperties.Pattern] = pe
			}
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		// ir.CatchAllHolders gives only maps and models.
	default:
	}
	return parts, parts.Value != nil || len(parts.Patterns) > 0
}

// value returns the encoding of a part of type ref, nil where it says
// nothing.
func (r catchAllReading) value(ref ir.TypeRef) *ir.PartEncoding {
	pe := r.part(ref)
	if partEncodingEmpty(pe) {
		return nil
	}
	return &pe
}

// part returns the encoding of a part of type ref with no encoding entry: its
// structural flags off its type (partTypeFlags), and the content type OpenAPI
// gives its values by default (partUnions.contentTypesOf). Style, Explode and
// Headers are the entry's to state, and a catch-all's part has none.
func (r catchAllReading) part(ref ir.TypeRef) ir.PartEncoding {
	var pe ir.PartEncoding
	flags := partTypeFlags(r.unions, r.chains, ref, r.multipart)
	pe.RepeatsPerArrayItem, pe.HasFilename = flags.isMulti(), flags.isFile()
	pe.ContentTypes = r.unions.contentTypesOf(r.chains, defaultKey{rules: r.rules, of: ref.Target, encodedBy: r.encodedBy})
	return pe
}
