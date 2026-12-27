// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"iter"
	"slices"
	"strconv"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// lowerArray hoists an array schema, written at pointer, as a Tuple where its
// `items` is a list its dialect reads as one or it writes prefixItems, else as
// a List, with the collection bounds it and flattenedEntries write intersected.
func lowerArray(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer,
	position *schemaast.Schema, positionPointer jsontext.Pointer, flattenedEntries []annotation.FlattenedAllOfEntry, holdsCollection bool,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var pendingKeeps unmodeled.Collector
	keeps := builtKeeps{pendingKeeps: &pendingKeeps, pointer: pointer, position: position, positionPointer: positionPointer}
	read := keyBit("items") | typeReadAs(schema, schemaast.KindArray) | collectionReads(schema)
	conjunctSchema, written := elementConjunct(schema, pointer, flattenedEntries)
	built := internNode(loweringContext, types, placedPointer(positionPointer, pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		cons := collectionBoundsIntersectedWithFlattenedEntries(ownCollectionConstraints(schema), flattenedEntries, holdsCollection)
		if count, tuple := listedTuple(loweringContext, conjunctSchema); tuple {
			typeDef, tupleDiags := buildListedTuple(loweringContext, types, depth, conjunctSchema, common, written, count, cons, keeps)
			diags = append(diags, tupleDiags...)
			return typeDef, read | keySetOf("prefixItems", "additionalItems")
		}
		if prefix := conjunctSchema.PrefixItems(); len(prefix) > 0 {
			typeDef, tupleDiags := buildTuple(loweringContext, types, depth, conjunctSchema, common, written, prefix, cons)
			diags = append(diags, tupleDiags...)
			return typeDef, read | keySetOf("prefixItems", "additionalItems")
		}
		elements, keyword := elementsPast(loweringContext, conjunctSchema)
		element, elementDiags := LowerTypeRef(loweringContext, types, depth, loweringContext.Statements().Subschema(elements), jsonpointer.Append(written, keyword))
		diags = append(diags, elementDiags...)
		return &ir.List{TypeCommon: common, ElementType: element, Constraints: cons}, read
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// elementConjunct returns the conjunct the node reads its elements off, and
// where it is written: schema where it writes a keyword of the `items` group,
// else the first flattened entry writing one, as the group reaches any conjunct
// whole (docs/compilers/openapi.md#allof-refinement). Taking the first is
// sound: an entry writing the group otherwise than another conjunct is not
// folded (foldingNode).
func elementConjunct(schema *schemaast.Schema, pointer jsontext.Pointer, flattenedEntries []annotation.FlattenedAllOfEntry) (*schemaast.Schema, jsontext.Pointer) {
	writes := func(conjunctSchema *schemaast.Schema) bool {
		return slices.ContainsFunc(itemsGroup, func(keyword string) bool { return hasKey(conjunctSchema, keyword) })
	}
	if writes(schema) {
		return schema, pointer
	}
	for _, flattenedAllOfEntry := range flattenedEntries {
		if writes(flattenedAllOfEntry.Node) {
			return flattenedAllOfEntry.Node, flattenedAllOfEntry.At
		}
	}
	return schema, pointer
}

// listedTuple returns how many schemas schema writes `items` as a list of where
// the rows of its dialect, read where schema is written (rulesOf) whatever
// pointer its node sits at, read that list as a tuple, as the drafts before
// 2020-12 spell one, and false where they do not or it writes no list. A list
// read so nowhere is the table's to report (docs/compilers/openapi.md#tuples).
func listedTuple(loweringContext schemactx.Context, schema *schemaast.Schema) (int, bool) {
	n, listed := listedItems(schema)
	return n, listed && rulesOf(loweringContext, schema).Takes("items", specrules.List)
}

// listedItems returns how many schemas schema writes `items` as a list of, a
// tuple as the drafts before 2020-12 spell one, and false where it writes no
// list. The parser's model has no form for such a list, so only its node tells.
func listedItems(schema *schemaast.Schema) (int, bool) {
	node := keyNode(schema, "items")
	if node == nil || node.Kind != yaml.SequenceNode {
		return 0, false
	}
	return len(node.Content), true
}

// itemsSchema returns the one schema schema writes `items` as, and the zero
// Subschema, which names none, where it writes a list, a tuple, whose entries
// no reader of one items schema reads: the parser's model holds the false
// schema there.
func itemsSchema(schema *schemaast.Schema) schemaast.Subschema {
	if _, listed := listedItems(schema); listed || schema == nil || schema.Array == nil {
		return schemaast.Subschema{}
	}
	return schema.Array.Items
}

// buildListedTuple lowers the n schemas schema writes `items` as a list of into
// a Tuple's ElementTypes, the `additionalItems` beside them into its Rest, its
// Constraints being cons. The parser's model holds none of them, so each is the
// schema the load phase built at its position (reftable.ExternalSchemaTarget). An absent
// additionalItems leaves every element past them unconstrained, as `true` does,
// and `false` admits none. An entry or rest written as a number, a string or a
// list lowers as `false` does, and a `null` as one left out, as 2020-12's are,
// which the load phase reports.
func buildListedTuple(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, common ir.TypeCommon, pointer jsontext.Pointer, n int,
	cons *ir.Constraints, keeps builtKeeps,
) (ir.TypeDef, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	there, site := writtenAt(loweringContext, schema, pointer)
	elements := make([]ir.TypeRef, 0, n)
	for i := range n {
		entry := jsonpointer.Append("", "items", strconv.Itoa(i))
		ref, refDiags := LowerTypeRef(loweringContext, types, depth, heldAt(there, site+entry), pointer+entry)
		diags = append(diags, refDiags...)
		elements = append(elements, ref)
	}
	tuple := &ir.Tuple{TypeCommon: common, ElementTypes: elements, Constraints: cons}
	diags = append(diags, keeps.keep(loweringContext, &tuple.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		return keepPrefixItems(loweringContext, keptMap, schema, pointer)
	})...)
	rest := jsonpointer.Append("", "additionalItems")
	if schemaStatement := heldAt(there, site+rest); !schemaStatement.Form.IsFalseSchema() {
		ref, restDiags := LowerTypeRef(loweringContext, types, depth, schemaStatement, pointer+rest)
		diags = append(diags, restDiags...)
		tuple.Rest = &ref
	}
	return tuple, diags
}

// keepPrefixItems keeps on unmodeled, verbatim, the prefixItems schema writes
// beside the items list its dialect reads as the tuple, which is the dialect's
// own spelling of one, where no text makes the two one tuple
// (docs/compilers/openapi.md#tuples), and reports it once.
func keepPrefixItems(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer) unmodeled.KeptReports {
	if !hasKey(schema, "prefixItems") {
		return nil
	}
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, schema, "prefixItems", ir.ReasonDegradedLowering, pointer)
	if kept {
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(pointer, "prefixItems"),
			"prefixItems is kept verbatim: this schema's dialect reads its items list as the tuple"))
	}
	return unmodeled.ReportsOf(unmodeled.EntryKey("", "prefixItems"), diags...)
}

// writtenAt returns where schema, lowered at pointer, is written: where the
// bindings place it (placedAt), as a type list lowers each of its variants at
// a pointer of its own, and else pointer of loweringContext's document.
func writtenAt(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (schemactx.Context, jsontext.Pointer) {
	if there, at, placed := placedAt(loweringContext, schema); placed {
		return there, at
	}
	return loweringContext, pointer
}

// ListedTuple returns the entries the array schemaStatement writes as a tuple
// in a list of `items`, its $ref followed, where the dialect of where it is
// reads that list so (listedTuple), and the `additionalItems` beside them,
// Unwritten where none is written: the schemas the load phase built there, as
// the parser's model holds neither. It is false where schemaStatement is no
// such tuple, or the bindings place it in no document the compile read.
func ListedTuple(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) (
	entries []*schemaast.NormalizedSchema, rest *schemaast.NormalizedSchema, ok bool,
) {
	if schemaStatement.Ref != nil {
		if end, ok := runEnd(loweringContext, schemaStatement); ok && end.HasParsedNode() {
			schemaStatement = end
		}
	}
	at, placed := siteOf(schemaStatement.Schema)
	there, read := schemactx.InDocument(loweringContext, at.Doc)
	if !placed || !read {
		return nil, nil, false
	}
	count, tuple := listedTuple(there, schemaStatement.Schema)
	if !tuple {
		return nil, nil, false
	}
	entries = make([]*schemaast.NormalizedSchema, 0, count)
	for i := range count {
		entries = append(entries, heldAt(there, jsonpointer.Append(at.Pointer, "items", strconv.Itoa(i))))
	}
	return entries, heldAt(there, jsonpointer.Append(at.Pointer, "additionalItems")), true
}

// heldAt returns the statement of the schema the bindings hold at pointer of
// loweringContext's document, the one the parser modelled or the load phase
// built there, and an Unwritten one where they hold none.
func heldAt(loweringContext schemactx.Context, pointer jsontext.Pointer) *schemaast.NormalizedSchema {
	return loweringContext.Statements().At(loweringContext.DocPointer(pointer))
}

// buildTuple lowers prefixItems into a Tuple's ElementTypes, the items beside
// them into its Rest, its Constraints being cons.
//
// 2020-12 applies items to every element past prefixItems, so `items: false`
// leaves no Rest. Any other lowers as a List's items does, under the same name,
// since /items is named alike whichever node holds it (schemactx.NameAt). An absent one
// lowers to the top type as `items: true` does, though only the latter makes an
// unevaluatedItems beside it saying nothing. No field is derived from another:
// ElementTypes is never trimmed to maxItems, and a closed tuple gains no
// maxItems.
func buildTuple(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, common ir.TypeCommon, pointer jsontext.Pointer, prefix []schemaast.Subschema,
	cons *ir.Constraints,
) (ir.TypeDef, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	elements := make([]ir.TypeRef, 0, len(prefix))
	for i, ps := range prefix {
		ref, refDiags := LowerTypeRef(loweringContext, types, depth, loweringContext.Statements().Subschema(ps), jsonpointer.Append(pointer, "prefixItems", strconv.Itoa(i)))
		diags = append(diags, refDiags...)
		elements = append(elements, ref)
	}
	tuple := &ir.Tuple{TypeCommon: common, ElementTypes: elements, Constraints: cons}
	past, keyword := elementsPast(loweringContext, schema)
	if items := loweringContext.Statements().Subschema(past); !items.Form.IsFalseSchema() {
		rest, restDiags := LowerTypeRef(loweringContext, types, depth, items, jsonpointer.Append(pointer, keyword))
		diags = append(diags, restDiags...)
		tuple.Rest = &rest
	}
	return tuple, diags
}

// ownCollectionConstraints reads the collection bounds schema itself writes,
// which bound the whole instance whether it lowers to a List or a Tuple, and
// nil where it states none. Only the integer and boolean bounds are read here,
// as the statement holds the model's, each count where the model holds the
// number its literal states (annotation.ExactCount); one it does not is kept
// unread (keptCount). A uniqueItems the statement does not read bounds nothing
// (hasKey).
func ownCollectionConstraints(schema *schemaast.Schema) *ir.Constraints {
	array := schema.ArrayKeywords()
	minItems, maxItems := annotation.ExactCount(schema, "minItems", array.MinItems), annotation.ExactCount(schema, "maxItems", array.MaxItems)
	unique := array.UniqueItems
	if !hasKey(schema, "uniqueItems") {
		unique = nil
	}
	if minItems == nil && maxItems == nil && unique == nil {
		return nil
	}
	cons := &ir.Constraints{MinItems: minItems, MaxItems: maxItems}
	if unique != nil {
		cons.UniqueItems = *unique
	}
	return cons
}

// missingArrayItems reports, once at pointer, a 3.0 position whose conjunction
// states type array where no conjunct writes the items 3.0 requires
// (docs/compilers/openapi.md#missing-array-items). It reads the declaration,
// not the lowered type, so a tuple or an enum of arrays is held to the rule
// too. A $ref's target supplies items where admission's reading finds
// one, which items: true and a union's branches do not give.
func missingArrayItems(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !loweringContext.SchemaRules().RequiredWhen("items", "type", string(schemaast.KindArray)) {
		return nil
	}
	writesArrayType := func(conjunct *schemaast.Schema) bool { return slices.Contains(conjunct.Types(), schemaast.KindArray) }
	if !anyInlineConjunct(loweringContext, schema, writesArrayType) || anyInlineConjunct(loweringContext, schema, writesItems) {
		return nil
	}
	if !writesConjuncts(schema) {
		return []ir.Diagnostic{missingArrayItemsAt(loweringContext, pointer)}
	}
	admissionReader := newAdmissionReader(loweringContext)
	if admissionReader.of(loweringContext.Statements().Read(schema)).items != nil {
		return nil
	}
	return []ir.Diagnostic{missingArrayItemsAt(loweringContext, pointer)}
}

// missingArrayItemsAt is the warning missingArrayItems draws at pointer.
func missingArrayItemsAt(loweringContext schemactx.Context, pointer jsontext.Pointer) ir.Diagnostic {
	return loweringContext.DiagAt(ir.SeverityWarning, diag.MissingArrayItems, pointer,
		"OpenAPI 3.0 requires items when type is array, and this schema writes none, "+
			"so only its other keywords constrain its elements")
}

// eachInlineConjunct yields schema and each inline entry of its flattened
// allOf without allocating a slice on leaf schemas.
func eachInlineConjunct(loweringContext schemactx.Context, schema *schemaast.Schema) iter.Seq[*schemaast.Schema] {
	return func(yield func(*schemaast.Schema) bool) {
		if !yield(schema) || !writesConjuncts(schema) {
			return
		}
		for _, entry := range loweringContext.Statements().Read(schema).Entries {
			if stated(entry.Schema) && entry.Ref == nil && !yield(entry.Schema) {
				return
			}
		}
	}
}

// anyInlineConjunct reports whether match holds for schema or any inline entry
// of its flattened allOf.
func anyInlineConjunct(loweringContext schemactx.Context, schema *schemaast.Schema, match func(*schemaast.Schema) bool) bool {
	for conjunct := range eachInlineConjunct(loweringContext, schema) {
		if match(conjunct) {
			return true
		}
	}
	return false
}

// inlineConjuncts returns schema and each inline entry of its flattened allOf,
// the schema objects a position writes in place.
func inlineConjuncts(loweringContext schemactx.Context, schema *schemaast.Schema) []*schemaast.Schema {
	out := []*schemaast.Schema{schema}
	if !writesConjuncts(schema) {
		return out
	}
	for _, entry := range loweringContext.Statements().Read(schema).Entries {
		if stated(entry.Schema) && entry.Ref == nil {
			out = append(out, entry.Schema)
		}
	}
	return out
}

// writesItems reports whether schema writes `items`, one schema or a list.
func writesItems(schema *schemaast.Schema) bool {
	_, listed := listedItems(schema)
	return listed || written(schema.ArrayKeywords().Items)
}
