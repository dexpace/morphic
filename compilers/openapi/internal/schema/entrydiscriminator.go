// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// writtenDiscriminator is the discriminator a model holds, the schema object
// writing it, and that object's pointer below the model's schema, empty for
// the schema's own.
type writtenDiscriminator struct {
	discriminator  *schemaast.Discriminator
	conjunctSchema *schemaast.Schema
	rel            jsontext.Pointer
}

// modelDiscriminatorOf keys modelDiscriminator's reading of one schema.
type modelDiscriminatorOf struct {
	schema *schemaast.Schema
}

// modelDiscriminator returns the discriminator of the model schema lowers to:
// its own, else, where no union sits with the conjunction, the first an inline
// allOf entry writes, lowered as one written beside the allOf
// (docs/compilers/openapi.md#discriminator). Every reader of a hierarchy asks,
// so it is read once a run.
func modelDiscriminator(loweringContext schemactx.Context, schema *schemaast.Schema) writtenDiscriminator {
	if discriminator := schema.Discriminator(); discriminator != nil {
		return writtenDiscriminator{discriminator: discriminator, conjunctSchema: schema}
	}
	return schemactx.Memoize(loweringContext, modelDiscriminatorOf{schema}, func() writtenDiscriminator {
		return entryDiscriminator(loweringContext, schema)
	})
}

// entryDiscriminator is modelDiscriminator's reading of the entries of
// schema, which writes no discriminator of its own. Entries disagreeing on the
// discriminator leave neither chosen so allOf order decides nothing, matching
// discriminatorBesideUnion.
func entryDiscriminator(loweringContext schemactx.Context, schema *schemaast.Schema) writtenDiscriminator {
	if _, lowersUnion := readConjunction(loweringContext, schema).loweredUnion(); declaresUnion(schema) || lowersUnion {
		return writtenDiscriminator{}
	}
	var found writtenDiscriminator
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if entry.Schema == nil || entry.Ref != nil || declaresUnion(entry.Schema) {
			continue
		}
		discriminator := entry.Discriminator()
		if discriminator == nil {
			continue
		}
		if found.discriminator != nil && !sameDiscriminator(loweringContext, found.discriminator, discriminator) {
			return writtenDiscriminator{}
		}
		if found.discriminator == nil {
			found = writtenDiscriminator{discriminator: discriminator, conjunctSchema: entry.Schema, rel: entry.Rel}
		}
	}
	return found
}

// discriminates reports whether the model schema lowers to holds a
// discriminator (modelDiscriminator).
func discriminates(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return modelDiscriminator(loweringContext, schema).discriminator != nil
}
