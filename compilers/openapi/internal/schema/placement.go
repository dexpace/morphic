// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// nodePlacement is where the node a schema lowers to is placed where that is
// not where the schema is written, such as the position whose allOf the schema
// is the inline principal of (docs/compilers/openapi.md#allof-refinement); the
// zero nodePlacement is the schema's own. It is a parameter, never read off the
// schema or the context, since a $ref to the entry lowers the same schema at
// its own pointer.
type nodePlacement struct {
	position        *schemaast.Schema
	positionPointer jsontext.Pointer
	// flatSpellingType is the type the node's schema, a chosen format writing
	// none, lowers by: its flat twin's over the $ref it passed over
	// (keywordBesideRef).
	flatSpellingType schemaast.JSONSchemaTypeName
	// homes are the bounds the node holds of its position's flattened entries, as
	// boundsHeldAt decides them in the frame dispatching to the build.
	homes boundHomes
	// keptWholeByPosition says the node is a type list's variant whose
	// principal the position keeps whole under its entry's key (keptWhole), so
	// it keeps none of its bounds verbatim.
	keptWholeByPosition bool
}

// positionOrSchema returns the schema a union schema writes is chosen at
// (docs/compilers/openapi.md#competing-keywords): its position, whose branches
// declare shape against all it conjoins.
func (placement nodePlacement) positionOrSchema(schema *schemaast.Schema) *schemaast.Schema {
	if placement.position == nil {
		return schema
	}
	return placement.position
}

// pointer returns where the node of a schema written at written is placed.
func (placement nodePlacement) pointer(written jsontext.Pointer) jsontext.Pointer {
	return placedPointer(placement.positionPointer, written)
}

// placedPointer returns positionPointer where non-empty, else written.
func placedPointer(positionPointer, written jsontext.Pointer) jsontext.Pointer {
	if positionPointer == "" {
		return written
	}
	return positionPointer
}

// flattenedEntries returns what the node of schema, written at written, reads
// as its own beside schema: placed at another position, that position's own
// keywords and each flattened entry of its allOf but schema.
func (placement nodePlacement) flattenedEntries(loweringContext schemactx.Context, schema *schemaast.Schema, written jsontext.Pointer) []annotation.FlattenedAllOfEntry {
	return placedFlattenedEntries(loweringContext, schema, written, placement.position, placement.positionPointer)
}

// placedFlattenedEntries returns what the node of schema, written at written
// and placed at position/positionPointer where non-nil, reads as its own beside
// schema.
func placedFlattenedEntries(loweringContext schemactx.Context, schema *schemaast.Schema, written jsontext.Pointer, position *schemaast.Schema, positionPointer jsontext.Pointer) []annotation.FlattenedAllOfEntry {
	if position == nil {
		return positionFlattenedEntries(loweringContext, schema, written, ir.TypeRef{})
	}
	flattenedEntries := positionFlattenedEntries(loweringContext, position, positionPointer, ir.TypeRef{})
	out := make([]annotation.FlattenedAllOfEntry, 0, len(flattenedEntries)+1)
	beside := flattenedEntryAt(loweringContext, position, positionPointer)
	beside.IsOuterPosition = true
	out = append(out, beside)
	for _, flattenedAllOfEntry := range flattenedEntries {
		if flattenedAllOfEntry.Node != schema || flattenedAllOfEntry.At != written {
			out = append(out, flattenedAllOfEntry)
		}
	}
	return out
}

// inlinePrincipalBuiltPositionNode reports whether principal is inline and
// built the node the position written at pointer owns, having lowered to
// target.
func inlinePrincipalBuiltPositionNode(loweringContext schemactx.Context, principal *allOfEntry, target ir.TypeRef, pointer jsontext.Pointer) bool {
	return principal != nil && principal.schema.Ref == nil && LoweredToOwnNode(loweringContext, pointer, target)
}
