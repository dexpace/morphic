// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// nodePlacement is where the node a schema lowers to is placed where that is
// not where the schema is written: positionPointer, the pointer of position,
// the position whose allOf the schema is the inline principal of, as the node
// the position owns is the whole conjunction's
// (docs/compilers/openapi.md#allof-refinement). The zero nodePlacement is the
// schema's own. It is a parameter, never read off the schema or the context,
// since a $ref to the entry lowers the same schema at its own pointer.
type nodePlacement struct {
	position        *statement.Schema
	positionPointer jsontext.Pointer
	// homes are the bounds the node holds of its position's flattened entries, as
	// boundsHeldAt decides them in the frame dispatching to the build.
	homes boundHomes
	// keptWholeByPosition says the node is a type list's variant whose
	// principal the position keeps whole under its entry's key (keptWhole), so
	// it keeps none of its bounds verbatim.
	keptWholeByPosition bool
	// flatSpellingType is the type the node's schema, a chosen format writing
	// none, lowers by: its flat twin's over the $ref it passed over
	// (keywordBesideRef).
	flatSpellingType statement.JSONSchemaTypeName
}

// positionOrSchema returns the schema a union schema writes is chosen at
// (docs/compilers/openapi.md#competing-keywords): the position schema is the
// principal of, whose branches declare shape against all it conjoins, else
// schema.
func (placement nodePlacement) positionOrSchema(schema *statement.Schema) *statement.Schema {
	if placement.position == nil {
		return schema
	}
	return placement.position
}

// pointer returns where the node of a schema written at written is placed:
// positionPointer, where the placement names one, a principal's position or a
// type list's variant's, else where it is written.
func (placement nodePlacement) pointer(written jsontext.Pointer) jsontext.Pointer {
	if placement.positionPointer == "" {
		return written
	}
	return placement.positionPointer
}

// flattenedEntries returns what the node of schema, written at written, reads
// beside schema: the flattenedEntries of its position
// (positionFlattenedEntries), where it sits at another, that position's own
// keywords and each folded branch of its allOf but schema, whose keywords the
// node reads as its own.
func (placement nodePlacement) flattenedEntries(loweringContext lowering.Ctx, schema *statement.Schema, written jsontext.Pointer) []annotation.FlattenedAllOfEntry {
	if placement.position == nil {
		return positionFlattenedEntries(loweringContext, schema, written, ir.TypeRef{})
	}
	flattenedEntries := positionFlattenedEntries(loweringContext, placement.position, placement.positionPointer, ir.TypeRef{})
	out := make([]annotation.FlattenedAllOfEntry, 0, len(flattenedEntries)+1)
	beside := flattenedEntryAt(loweringContext, placement.position, placement.positionPointer)
	beside.Beside = true
	out = append(out, beside)
	for _, flattenedAllOfEntry := range flattenedEntries {
		if flattenedAllOfEntry.Node != schema || flattenedAllOfEntry.At != written {
			out = append(out, flattenedAllOfEntry)
		}
	}
	return out
}

// inlinePrincipalBuiltPositionNode reports whether r's principal is inline and
// built the node the position written at pointer owns, having lowered to
// target: its unread keywords were kept on that node (keepsAtOutcome), and what
// that node holds is the principal's (boundsHeldAt).
func inlinePrincipalBuiltPositionNode(loweringContext lowering.Ctx, refinementValue refinement, target ir.TypeRef, pointer jsontext.Pointer) bool {
	return refinementValue.principal != nil && refinementValue.principal.schema.Ref == nil && LoweredToOwnNode(loweringContext, pointer, target)
}
