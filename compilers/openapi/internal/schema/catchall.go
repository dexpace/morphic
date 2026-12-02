// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// catchAllSource names the schema object of a composition whose catch-all
// keywords its model types (catchAllSourceOf), and the pointer it is written
// at: the position's own, which own marks, or an inline entry's. The zero
// catchAllSource names none.
type catchAllSource struct {
	schema *statement.Schema
	at     jsontext.Pointer
	own    bool
}

// entryAt reports whether c names the inline entry written at at.
func (c catchAllSource) entryAt(at jsontext.Pointer) bool {
	return c.schema != nil && !c.own && c.at == at
}

// catchAllSourceOf returns the schema object of comp, the allOf schema writes,
// whose catch-all keywords the composed model types, and the zero
// catchAllSource where none does
// (docs/compilers/openapi.md#additional-properties): the position's own, or
// else the one inline entry writing a catch-all keyword, so the model's
// catch-all has one source; two entries writing one type neither. The model is
// the closed subtype its author means, whatever members the composition brings
// beside that object's own, which its keyword also applies to
// (diagCatchAllScope).
func catchAllSourceOf(schema *statement.Schema, comp allOfComposition) catchAllSource {
	if writesCatchAll(schema) {
		return catchAllSource{schema: schema, at: comp.pointer, own: true}
	}
	var entry catchAllSource
	entries := 0
	for _, schemaEntry := range comp.entries {
		if schemaEntry.schema.Truth == statement.Stated && schemaEntry.schema.Ref == nil && writesCatchAll(schemaEntry.schema.Schema) {
			entries++
			entry = catchAllSource{schema: schemaEntry.schema.Schema, at: schemaEntry.pointer}
		}
	}
	if entries != 1 {
		return catchAllSource{}
	}
	return entry
}

// writesCatchAll reports whether schema writes a keyword typing members its
// properties do not name: additionalProperties, or patternProperties naming a
// pattern.
func writesCatchAll(schema *statement.Schema) bool {
	return schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != statement.Unwritten || len(schema.ObjectKeywords().PatternProperties) > 0
}

// declaresMembers reports whether schema names a member its
// additionalProperties leaves alone: a property, or a pattern.
func declaresMembers(schema *statement.Schema) bool {
	return len(schema.ObjectKeywords().Properties) > 0 || len(schema.ObjectKeywords().PatternProperties) > 0
}

// catchAllKeyword reports whether keyword is one the in-place merge takes off
// the entry closing the model (catchAllSourceOf, fillComposedAdditional).
func catchAllKeyword(keyword string) bool {
	return keyword == "additionalProperties" || keyword == "patternProperties"
}

// fillComposedAdditional fills model's openness and catch-all from the schema
// object comp's closure names (catchAllSourceOf). With none, the position's
// patternProperties still type the catch-all, as a pattern reads no member
// another object declares, and its additionalProperties is kept
// (keepUnclosing). The additionalProperties of an entry closing the model
// evaluates every member it could apply to, which leaves an
// unevaluatedProperties: false beside the allOf saying nothing (JSON Schema
// 2020-12 §11.3), as one beside it would be.
func fillComposedAdditional(loweringContext lowering.Ctx, types *compile.Types, depth int, model *ir.Model, schema *statement.Schema, comp allOfComposition) []ir.Diagnostic {
	if comp.catchAll.own && closedByFalseBesideMembers(comp) {
		return keepUnclosing(loweringContext, model, schema, comp.pointer)
	}
	if comp.catchAll.own {
		return fillCatchAll(loweringContext, types, depth, model, schema.ObjectKeywords().AdditionalProperties, schema, comp.pointer, closesAfterComposition(loweringContext, schema))
	}

	closes := closesAfterComposition(loweringContext, schema)
	catchAll := comp.catchAll
	if catchAll.schema == nil {
		return fillCatchAll(loweringContext, types, depth, model, statement.Subschema{}, schema, comp.pointer, closes)
	}
	additionalProperties := catchAll.schema.ObjectKeywords().AdditionalProperties
	return fillCatchAll(loweringContext, types, depth, model, additionalProperties, catchAll.schema, catchAll.at, closes && additionalProperties.SchemaValueForm() == statement.Unwritten)
}

// closedByFalseBesideMembers reports whether comp holds a `false` entry, which
// closes the model (applyFalseEntries), beside an entry declaring members: the
// position's closure then types nothing of the model, which admits no
// instance.
func closedByFalseBesideMembers(comp allOfComposition) bool {
	return slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool { return entry.schema.Truth.ReadsFalse() }) &&
		slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool {
			return stated(entry.schema.Schema) && declaresMembers(entry.schema.Schema)
		})
}

// diagComposedCatchAll keeps and says what the closure typing model, which
// composes comp, the allOf schema writes, reads of the members the composition
// brings (diagCatchAllScope), and reports a model a $ref entry brings closed by
// its own closure that refuses a member another conjunct requires
// (diagClosedTargets).
func diagComposedCatchAll(loweringContext lowering.Ctx, model *ir.Model, schema *statement.Schema, comp allOfComposition) []ir.Diagnostic {
	diags := diagClosedTargets(loweringContext, schema, comp)
	if comp.catchAll.own && closedByFalseBesideMembers(comp) {
		return diags
	}
	return append(diags, diagCatchAllScope(loweringContext, &model.Unmodeled, comp.catchAll, func() composedMembers {
		return membersOfConjunction(loweringContext, schema)
	})...)
}

// keepUnclosing keeps the additionalProperties schema, the position written at
// pointer, writes beside an allOf an entry of which declares members: the
// keyword reads schema's own properties alone, so it applies to those members
// too, and typing it on the model would close or type members it never read,
// where schema refuses an instance setting one the keyword does not admit. The
// model stays open and the keyword is reported.
func keepUnclosing(loweringContext lowering.Ctx, model *ir.Model, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, &model.Unmodeled, schema, "additionalProperties", ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer, "%s",
		"additionalProperties reads only the properties and patternProperties written beside it, so it also applies "+
			"to the members an allOf entry here declares; the composed model does not take it, and it is kept verbatim "+
			"under Unmodeled"))
}
