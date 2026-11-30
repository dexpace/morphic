// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// writtenDiscriminator is the discriminator a model holds, the schema object
// writing it, and that object's pointer below the model's schema, empty for
// the schema's own.
type writtenDiscriminator struct {
	discriminator *statement.Discriminator
	writer        *statement.Schema
	rel           jsontext.Pointer
}

// modelDiscriminatorOf keys modelDiscriminator's reading of one schema.
type modelDiscriminatorOf struct {
	schema *statement.Schema
}

// modelDiscriminator returns the discriminator the model schema lowers to
// holds: the one schema writes, else, where no union stands with the
// conjunction, the first an inline entry of its allOf writes whose
// propertyName schema or an inline entry declares as a property, which lowers
// as one written beside the allOf (docs/compilers/openapi.md#discriminator).
// Its discriminator is nil for none. Every reader of a hierarchy asks, so it
// is read once a run.
func modelDiscriminator(loweringContext lowering.Ctx, schema *statement.Schema) writtenDiscriminator {
	if discriminator := schema.Discriminator(); discriminator != nil {
		return writtenDiscriminator{discriminator: discriminator, writer: schema}
	}
	return lowering.ReadOncePerRun(loweringContext, modelDiscriminatorOf{schema}, func() writtenDiscriminator {
		return entryDiscriminator(loweringContext, schema)
	})
}

// entryDiscriminator is modelDiscriminator's reading of the entries of
// schema, which writes no discriminator of its own.
func entryDiscriminator(loweringContext lowering.Ctx, schema *statement.Schema) writtenDiscriminator {
	if declaresUnion(schema) || entryUnionIndexOf(loweringContext, schema).ok {
		return writtenDiscriminator{}
	}
	entries := loweringContext.Statements().Read(schema).Entries
	for _, entry := range entries {
		if entry.Schema == nil || entry.Ref != nil || declaresUnion(entry.Schema) {
			continue
		}
		discriminator := entry.Discriminator()
		if discriminator != nil && declaresTagProperty(schema, entries, discriminator.PropertyName) {
			return writtenDiscriminator{discriminator: discriminator, writer: entry.Schema, rel: entry.Rel}
		}
	}
	return writtenDiscriminator{}
}

// declaresTagProperty reports whether schema or one of its inline entries
// declares the property name.
func declaresTagProperty(schema *statement.Schema, entries []statement.AllOfConjunct, name string) bool {
	if _, declared := schema.Property(name); declared {
		return true
	}
	for _, entry := range entries {
		if entry.Schema == nil || entry.Ref != nil {
			continue
		}
		if _, declared := entry.Property(name); declared {
			return true
		}
	}
	return false
}

// discriminates reports whether the model schema lowers to holds a
// discriminator (modelDiscriminator).
func discriminates(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return modelDiscriminator(loweringContext, schema).discriminator != nil
}
