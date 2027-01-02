// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// catchAllSource names the schema object whose catch-all keywords a composed
// model types, and where it is written; own marks the position's own object.
// The zero catchAllSource names none.
type catchAllSource struct {
	schema *schemaast.Schema
	at     jsontext.Pointer
	own    bool
}

// entryAt reports whether c names the inline entry written at at.
func (c catchAllSource) entryAt(at jsontext.Pointer) bool {
	return c.schema != nil && !c.own && c.at == at
}

// catchAllSourceOf returns the schema object whose catch-all keywords the model
// composed from comp types (docs/compilers/openapi.md#additional-properties):
// the position's own, else the one inline entry writing one, so the catch-all
// has one source; two such entries give none.
func catchAllSourceOf(schema *schemaast.Schema, pointer jsontext.Pointer, entries []allOfEntry) catchAllSource {
	if writesCatchAll(schema) {
		return catchAllSource{schema: schema, at: pointer, own: true}
	}
	var entry catchAllSource
	count := 0
	for _, schemaEntry := range entries {
		if schemaEntry.schema.Form == schemaast.FormObject && schemaEntry.schema.Ref == nil && writesCatchAll(schemaEntry.schema.Schema) {
			count++
			entry = catchAllSource{schema: schemaEntry.schema.Schema, at: schemaEntry.pointer}
		}
	}
	if count != 1 {
		return catchAllSource{}
	}
	return entry
}

// writesCatchAll reports whether schema writes a keyword typing members its
// properties do not name: additionalProperties, or patternProperties naming a
// pattern.
func writesCatchAll(schema *schemaast.Schema) bool {
	return schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != schemaast.FormAbsent || len(schema.ObjectKeywords().PatternProperties) > 0
}

// declaresMembers reports whether schema names a member its
// additionalProperties leaves alone: a property, or a pattern.
func declaresMembers(schema *schemaast.Schema) bool {
	return len(schema.ObjectKeywords().Properties) > 0 || len(schema.ObjectKeywords().PatternProperties) > 0
}

// catchAllKeyword reports whether keyword is one the in-place merge takes off
// the entry closing the model (catchAllSourceOf, fillComposedAdditional).
func catchAllKeyword(keyword string) bool {
	return keyword == "additionalProperties" || keyword == "patternProperties"
}

// fillComposedAdditional fills model's openness and catch-all from the object
// catchAllSourceOf names. An entry's additionalProperties evaluates every
// member it could apply to, so it leaves an unevaluatedProperties: false
// beside the allOf saying nothing (JSON Schema 2020-12 §11.3).
func fillComposedAdditional(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, model *ir.Model, schema *schemaast.Schema,
	pointer jsontext.Pointer, catchAll catchAllSource, entries []allOfEntry,
) []ir.Diagnostic {
	if catchAll.own && closedByFalseBesideMembers(entries) {
		return keepUnclosing(loweringContext, model, schema, pointer)
	}
	if catchAll.own {
		return fillCatchAll(loweringContext, types, depth, model, schema.ObjectKeywords().AdditionalProperties, schema, pointer, closesAfterComposition(loweringContext, schema))
	}

	closes := closesAfterComposition(loweringContext, schema)
	if catchAll.schema == nil {
		return fillCatchAll(loweringContext, types, depth, model, schemaast.Subschema{}, schema, pointer, closes)
	}
	additionalProperties := catchAll.schema.ObjectKeywords().AdditionalProperties
	return fillCatchAll(loweringContext, types, depth, model, additionalProperties, catchAll.schema, catchAll.at, closes && additionalProperties.SchemaValueForm() == schemaast.FormAbsent)
}

// closedByFalseBesideMembers reports whether entries holds a `false` entry
// beside one declaring members, so the model admits no instance and the
// position's closure types nothing of it.
func closedByFalseBesideMembers(entries []allOfEntry) bool {
	return slices.ContainsFunc(entries, func(entry allOfEntry) bool { return entry.schema.Form.IsFalseSchema() }) &&
		slices.ContainsFunc(entries, func(entry allOfEntry) bool {
			return stated(entry.schema.Schema) && declaresMembers(entry.schema.Schema)
		})
}

// composedMembersReader lazily reads the members a composition declares.
type composedMembersReader func() composedMembers

// conjunctionMembersReader returns a composedMembersReader for schema's
// conjunction.
func conjunctionMembersReader(loweringContext schemactx.Context, schema *schemaast.Schema) composedMembersReader {
	return func() composedMembers {
		return membersOfConjunction(loweringContext, schema)
	}
}

// diagComposedCatchAll keeps and reports what the model's closure reads of the
// members the composition brings (diagCatchAllScope), and reports a $ref
// entry's closed model refusing a member another conjunct requires
// (diagClosedTargets).
func diagComposedCatchAll(loweringContext schemactx.Context, model *ir.Model, schema *schemaast.Schema, pointer jsontext.Pointer, catchAll catchAllSource, entries []allOfEntry) []ir.Diagnostic {
	diags := diagClosedTargets(loweringContext, schema, pointer, entries)
	if catchAll.own && closedByFalseBesideMembers(entries) {
		return diags
	}
	return append(diags, diagCatchAllScopeFor(loweringContext, &model.Unmodeled, catchAll, schema, conjunctionMembersReader(loweringContext, schema))...)
}

// keepUnclosing keeps verbatim the position's additionalProperties where an
// allOf entry beside it declares members: the keyword reads only schema's own
// properties, so it also applies to those members, and typing it on the model
// would close or type members it never read. The model stays open.
func keepUnclosing(loweringContext schemactx.Context, model *ir.Model, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, &model.Unmodeled, schema, "additionalProperties", ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer, "%s",
		"additionalProperties reads only the properties and patternProperties written beside it, so it also applies "+
			"to the members an allOf entry here declares; the composed model does not take it, and it is kept verbatim "+
			"under Unmodeled"))
}
