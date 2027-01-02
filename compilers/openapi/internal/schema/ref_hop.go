// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// hopRefOf returns the $ref schemaStatement is a pure hop of, an allOf saying
// nothing beside one $ref entry, and nil for any other schema
// (docs/compilers/openapi.md#reference-cycles). A loop through such a hop
// reads, by kind, only what its other members write.
func hopRefOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) *schemaast.NormalizedSchema {
	if schemaStatement.Ref != nil || len(schemaStatement.Entries) == 0 || !saysNothingBeside(schemaStatement.Schema, "") {
		return nil
	}
	var ref *schemaast.NormalizedSchema
	for _, entry := range schemaStatement.Entries {
		read := loweringContext.Statements().Read(entry.Schema)
		switch {
		case entry.Capped:
			return nil
		case read.Ref == nil && saysNothingBeside(read.Schema, ""):
		case read.Ref != nil && ref == nil && saysNothingBeside(read.Schema, read.Ref.Keyword):
			ref = read
		default:
			return nil
		}
	}
	return ref
}

// saysNothingBeside reports whether schema says nothing of the instance beside
// keyword and an allOf, whose entries are read apart. A schema whose merges ran
// past their limit says something.
func saysNothingBeside(schema *schemaast.Schema, keyword string) bool {
	switch {
	case schema.Form == schemaast.FormTrue || schema.Form == schemaast.FormAbsent:
		return true
	case schema.Form != schemaast.FormObject || schema.Truncated:
		return false
	}
	return !slices.ContainsFunc(schema.Keys, func(key schemaast.Key) bool {
		// Every note says nothing of a hop, readOnly and default among
		// them, which keySaysNothing reads as saying something.
		return key.Name != keyword && key.Name != "allOf" && key.Slot != specrules.SlotNotes && !keySaysNothing(schema, key)
	})
}
