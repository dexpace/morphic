// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// How a construct is kept verbatim is unmodeled's: the key its entry takes, the
// position it is located at, the conversion of its value, and the report when
// it cannot be kept. This package calls unmodeled for that directly, with
// c.Place(). What it decides is what a position keeps and why: which
// keywords, under which reason, announced how. KeepUnknownKeywords is one
// such decision, reading the dialect a schema is read in. A preservation
// function that decides nothing and only keys, locates or converts belongs in
// unmodeled, or the same call gains a second spelling.
//
// ReadAnnotations, keepNode, keepSchemaKeyword, and
// keepValidationOnlyKeyword are deliberate departures from calling
// annotation and unmodeled directly: each feeds failed conversions into
// RecordDiscardedSites on schemactx.Context so post-settlement pruning removes
// landings beneath unpreservable constructs without inspecting diagnostics by code or pulling
// schemactx.Context down into annotation or unmodeled, and keeps whole each discriminator within
// what it keeps (KeepDiscriminatorsWithin), whose values are references.

// ReadAnnotations reads site's annotations at pointer, records any
// unpreservable construct provenances as discarded sites for pruning, and keeps
// whole each discriminator a validation-only entry of the site or a flattened
// entry holds.
func ReadAnnotations(loweringContext schemactx.Context, site annotation.SchemaPositionAnnotationSources, pointer jsontext.Pointer) (annotation.Set, unmodeled.KeptReports) {
	set, reports := annotation.Read(site, pointer, loweringContext.Place())
	RecordDiscardedSites(loweringContext, set.Unkept...)
	reports = append(reports, keepValidationOnlyDiscriminators(loweringContext, set.Unmodeled)...)
	for _, flattenedEntry := range set.FlattenedEntries {
		reports = append(reports, keepValidationOnlyDiscriminators(loweringContext, flattenedEntry.Unmodeled)...)
	}
	return set, reports
}

// keepNode converts node into keptMap at at and records at as a
// discarded site when conversion fails.
func keepNode(loweringContext schemactx.Context, keptMap *ir.Unmodeled, key string, node *yaml.Node,
	reason ir.UnmodeledReason, at jsontext.Pointer,
) (bool, []ir.Diagnostic) {
	kept, diags := unmodeled.KeepNodeInto(keptMap, key, node, reason, loweringContext.Place().At(at))
	return kept, recordKeptAt(loweringContext, keptMap, kept, diags, at)
}

// keepSchemaKeyword keeps keyword of schema at pointer in keptMap and
// records the keyword's provenance as a discarded site when conversion fails.
func keepSchemaKeyword(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string,
	reason ir.UnmodeledReason, pointer jsontext.Pointer,
) (bool, []ir.Diagnostic) {
	kept, diags := unmodeled.KeepSchemaKeyword(keptMap, schema, keyword, reason, pointer, loweringContext.Place())
	return kept, recordKeptAt(loweringContext, keptMap, kept, diags, jsonpointer.Append(pointer, keyword))
}

// keepValidationOnlyKeyword keeps a validation-only keyword of schema at
// pointer in keptMap and records the keyword's provenance as a discarded
// site when conversion fails.
func keepValidationOnlyKeyword(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	kept, diags := unmodeled.KeepValidationOnlyKeyword(keptMap, schema, keyword, pointer, loweringContext.Place())
	return recordKeptAt(loweringContext, keptMap, kept, diags, jsonpointer.Append(pointer, keyword))
}

// recordKeptAt returns diags, what keeping the construct at at on keptMap
// reported, with what keeping whole each discriminator within it reports where
// kept says it was, and records at as a discarded site where its conversion
// failed.
func recordKeptAt(loweringContext schemactx.Context, keptMap *ir.Unmodeled, kept bool, diags []ir.Diagnostic, at jsontext.Pointer) []ir.Diagnostic {
	if kept {
		return append(diags, KeepDiscriminatorsWithin(loweringContext, keptMap, at)...)
	}
	if len(diags) > 0 {
		RecordDiscardedSites(loweringContext, loweringContext.Place().At(at))
	}
	return diags
}

// KeepUnknownKeywords records every keyword schema writes that no field of
// the schema model names, or that the model names and the dialect does not
// define (undefinedKeywords), and no reader above it already kept (GitHub
// #297).
//
// It is the last thing an attachment does, as unmodeled.UnknownKeywordsIn
// requires, so it is called here rather than inside annotation.Read: a dynamic
// reference, which the model names no field for, is decided by
// recordUnexpandedDynamicRef, run after Read; a draft's `dependencies` is
// Read's (unmodeled.Dialect), and `additionalItems` beside a list the tuple's,
// its rest. typeDef is the node the position lowered to, nil for none.
func KeepUnknownKeywords(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer, typeDef ir.TypeDef,
	left ...string,
) unmodeled.KeptReports {
	unpreserved, reports := unmodeled.UnknownKeywordsIn(keptMap, schema, pointer, loweringContext.Place(), slices.Concat(unknownTaken(loweringContext, schema, pointer), left)...)
	RecordDiscardedSites(loweringContext, unpreserved...)
	reports = append(reports, unmodeled.UndefinedKeywordsIn(keptMap, schema, undefinedKeywords(loweringContext, schema), pointer, loweringContext.Place())...)
	if unwidenedUndefinedNullable(loweringContext, schema) {
		unmodeled.KeepInto(keptMap, unmodeled.EntryKey("", "nullable"), ir.RawValue("true"),
			ir.ReasonOutOfScope, loweringContext.Place().At(nullableAt(pointer)))
	}
	return reports
}

// keepsUnknownKeywords reports whether KeepUnknownKeywords keeps a keyword
// schema writes at pointer.
func keepsUnknownKeywords(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) bool {
	if len(undefinedKeywords(loweringContext, schema)) > 0 || unwidenedUndefinedNullable(loweringContext, schema) {
		return true
	}
	return unmodeled.WritesUnknownKeyword(schema, unknownTaken(loweringContext, schema, pointer)...)
}

// unwidenedUndefinedNullable reports whether schema writes `nullable: true` in
// a dialect that does not define `nullable` (OAS 3.1/3.2) and the
// nullable-inference policy is enabled yet declines to widen schema because a
// conjoined reference is not alone and excludes null.
func unwidenedUndefinedNullable(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	if !hasKey(schema, "nullable") || !nullableTrue(schema) || definesNullableFor(loweringContext, schema) || !loweringContext.NullableInference.Enabled() {
		return false
	}
	read := settledNullRead(loweringContext, loweringContext.Statements().Read(schema), nullSkip{})
	return read.references > 0 && !read.widens() && read.total.underInference != nullAdmittedByReference
}

// unknownTaken returns the keys schema, written at pointer, writes that the
// schema model names no field for and a reader other than
// KeepUnknownKeywords reads, by the dialect it is read in.
func unknownTaken(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []string {
	var taken []string
	if _, listed := listedItems(schema); listed {
		taken = append(taken, "additionalItems")
	}
	rules := loweringContext.Rules().RulesAt(loweringContext.DocPointer(pointer))
	if rules.Takes("definitions", specrules.Map) {
		// The drafts' spelling of $defs, whose entries lower where a $ref names one.
		taken = append(taken, "definitions")
	}
	if rules.Defines("$recursiveRef") {
		// 2019-09's dynamic reference, which recordUnexpandedDynamicRef decides
		// where no $dynamicRef sits beside it, and the anchor it reads, which
		// the binder consumes as a $dynamicAnchor.
		taken = append(taken, "$recursiveAnchor")
		if !hasKey(schema, "$dynamicRef") {
			taken = append(taken, "$recursiveRef")
		}
	}
	return taken
}

// writesUnknown reports whether key, a key schema writes at pointer, is one
// KeepUnknownKeywords keeps there.
func writesUnknown(loweringContext schemactx.Context, schema *schemaast.Schema, key string, pointer jsontext.Pointer) bool {
	if slices.Contains(undefinedKeywords(loweringContext, schema), key) {
		return true
	}
	return unmodeled.UnknownKeyword(schema, key) && !slices.Contains(unknownTaken(loweringContext, schema, pointer), key)
}

// undefinedKeywords returns the keywords schema writes that the schema model
// names but nothing reads, because the dialect schema is read in does not
// define them: `nullable`, in a schema whose dialect defines no such keyword,
// as 3.1's and 3.2's do not, unless the nullable-inference policy reads this
// one (nullableRead). Where the dialect defines it, as in a 3.0 schema, one
// beside its $ref included, it is read by its declared effect
// (docs/compilers/openapi.md#nullable).
func undefinedKeywords(loweringContext schemactx.Context, schema *schemaast.Schema) []string {
	if !hasKey(schema, "nullable") || nullableRead(loweringContext, schema) {
		return nil
	}
	return []string{"nullable"}
}

// nullableRead reports whether the `nullable` schema writes is read: by the
// dialect that defines the keyword, or, where none does, by the
// nullable-inference policy, which reads a boolean true and no other value. A
// keyword neither reads is one the dialect does not define, kept as such
// (docs/compilers/openapi.md#nullable).
func nullableRead(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return loweringContext.SchemaRules().Defines("nullable") || loweringContext.NullableInference.Enabled() && nullableTrue(schema)
}
