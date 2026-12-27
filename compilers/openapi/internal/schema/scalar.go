// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// scalarTypeID maps a scalar (type, format) pair to a TypeID via
// typeformat.Lookup: a known pairing interns the shared primitive; a pairing
// typeformat.LookupEncoded knows, such as byte, a number carried as text, one
// neither table lists, and the 2020-12 content vocabulary beside a string each
// hoist a named Scalar wrapping the base primitive with an Encoding, so what
// the position wrote never leaks onto the shared primitive every other
// declaration of that type also resolves to.
//
// byte and a number carried as text put the logical primitive in Base and the
// string the value travels as in WireType (docs/compilers/openapi.md#string-formats).
func scalarTypeID(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, kind schemaast.JSONSchemaTypeName, pointer jsontext.Pointer,
	homes boundHomes, placement nodePlacement,
) (builtPosition, keySet, []ir.Diagnostic) {
	flattenedEntries := placement.flattenedEntries(loweringContext, schema, pointer)
	shape := scalarShapeOf(contentConjuncts(schema, pointer, flattenedEntries).encoding.Node, kind, writtenFormat(formatConjunct(schema, "", flattenedEntries).Node))
	shape.shared = shape.shared && !flattenedEntryWritesContent(kind, flattenedEntries)
	if shape.shared {
		// The type and the format beside it selected the shared primitive.
		return builtPosition{id: types.PrimitiveID(shape.base)}, scalarTypeRead(schema) | shape.read, nil
	}
	built, diags := hoistScalar(loweringContext, types, depth, schema, shape, takesContent(kindsOfTypeNameOrAny(kind)), homes, flattenedEntries, pointer, placement)
	if scalar, ok := built.node.(*ir.Scalar); ok {
		// The restriction names the position's schema, where a type list's
		// variant names one kind of it, which admits no null of its own.
		scalar.Base = new(scalarBase(loweringContext, placement.positionOrSchema(schema), scalar.Base.Target))
	}
	return built, 0, diags
}

// flattenedEntryWritesContent reports whether a flattened entry writes the
// content vocabulary a Scalar of type typeName takes, so the Scalar is hoisted
// to hold its Encoding.
func flattenedEntryWritesContent(typeName schemaast.JSONSchemaTypeName, flattenedEntries []annotation.FlattenedAllOfEntry) bool {
	return takesContent(kindsOfTypeNameOrAny(typeName)) && slices.ContainsFunc(flattenedEntries, func(flattenedEntry annotation.FlattenedAllOfEntry) bool {
		return declaresContentVocabulary(flattenedEntry.Node)
	})
}

// formatConjunct returns the conjunct whose format the node of schema, written
// at pointer, takes, as a format reaches any conjunct: the narrowest written,
// a redaction aside, else schema (docs/compilers/openapi.md#allof-refinement).
// A flattened entry whose format nests with no other's arrives without it, as
// one its conjuncts write otherwise (foldingNode).
func formatConjunct(schema *schemaast.Schema, pointer jsontext.Pointer, flattenedEntries []annotation.FlattenedAllOfEntry) annotation.FlattenedAllOfEntry {
	narrowest := annotation.FlattenedAllOfEntry{Node: schema, At: pointer}
	for _, flattenedEntry := range flattenedEntries {
		if writtenFormat(flattenedEntry.Node) == "" {
			continue
		}
		if writtenFormat(narrowest.Node) == "" || narrowerFormat(flattenedEntry.Node, narrowest.Node) {
			narrowest = flattenedEntry
		}
	}
	return narrowest
}

// narrowerFormat reports whether the format a writes selects a primitive
// strictly within the one b's selects (writtenFormatPrimitive).
func narrowerFormat(a, b *schemaast.Schema) bool {
	firstPrimitive, firstKnown := writtenFormatPrimitive(a)
	secondPrimitive, secondKnown := writtenFormatPrimitive(b)
	return firstKnown && secondKnown && typeformat.Relate(firstPrimitive, secondPrimitive) == typeformat.ANarrower
}

// writtenFormat returns the format schema writes, but for a redaction, which
// names no shape: the annotation readers hold it.
func writtenFormat(schema *schemaast.Schema) string {
	if annotation.DeclaresRedaction(schema) {
		return ""
	}
	return schema.FormatName()
}

// scalarShape is what a scalar of one type lowers to: the primitive it is over,
// the encoding name and wire type a Scalar over that primitive holds, and
// whether the primitive alone says all of it, so the shared one names it.
type scalarShape struct {
	base   ir.PrimitiveKind
	format string
	wire   *ir.PrimitiveKind
	// read is the format the shape was selected by, none where it names none.
	read   keySet
	shared bool
}

// scalarShapeOf returns what a scalar of type typeName, with format, lowers to,
// schema writing the contentEncoding beside it, whichever conjunct writes the
// format: a pairing typeformat.LookupEncoded knows, such as byte, a Scalar over
// the primitive it names with its encoding and wire type; a pairing neither
// table lists a Scalar over the type's base keeping the format as its encoding
// name; and a pairing typeformat.Lookup lists the primitive it selects, shared
// unless schema writes the content vocabulary for a type that takes it, a
// string's (typeformat.InstanceKindsKeywordAppliesTo).
func scalarShapeOf(schema *schemaast.Schema, typeName schemaast.JSONSchemaTypeName, format string) scalarShape {
	key := string(typeName)
	var read keySet
	if format != "" {
		key += "/" + format
		read = keyBit("format")
	}
	if typeName == schemaast.KindString && encodedText(schema, format) {
		// The string is the encoded text, which the format does not describe:
		// the base stays the text, and encodingName keeps the format.
		return scalarShape{base: ir.PrimitiveString, format: format, read: read}
	}
	if row, encoded := typeformat.LookupEncoded(key); encoded {
		return scalarShape{base: row.Primitive, format: row.Encoding, wire: wireOf(row), read: read}
	}
	primitive, known := typeformat.Lookup(key)
	if !known {
		if number, carried := numberAsText(schema, typeName, format); carried {
			return scalarShape{base: number, format: numberTextEncoding, wire: new(ir.PrimitiveString), read: read}
		}
		return scalarShape{base: baseForType(typeName), format: format, read: read}
	}
	return scalarShape{base: primitive, shared: !takesContent(kindsOfTypeNameOrAny(typeName)) || !declaresContentVocabulary(schema), read: read}
}

// encodedText reports whether format, written on a string, reads its value
// from the text (formatReadsText), and a contentEncoding beside it names an
// encoding of another name: the string is then that encoding's text, whose
// content once decoded is binary data (JSON Schema Validation 2020-12 §8.3),
// so a format describing the text names no value it holds (§7.3).
func encodedText(schema *schemaast.Schema, format string) bool {
	own, reads := formatReadsText(format)
	return reads && contentOverridesFormat(schema, own)
}

// formatReadsText returns the encoding name format, written on a string, gives
// the value it reads from the text, the format itself where it gives none, and
// whether it reads one: one the tables pair with a string, but over bytes, or
// with a number, written as its text.
func formatReadsText(format string) (string, bool) {
	key := string(schemaast.KindString) + "/" + format
	if row, encoded := typeformat.LookupEncoded(key); encoded {
		return row.Encoding, row.Primitive != ir.PrimitiveBytes
	}
	if primitive, known := typeformat.Lookup(key); known {
		return format, primitive != ir.PrimitiveBytes
	}
	_, number := typeformat.Lookup(string(schemaast.KindNumber) + "/" + format)
	return numberTextEncoding, number
}

// wireOf returns the primitive row's value travels as, the WireType of the
// Scalar scalarShapeOf gives it: nil where the primitive's own spelling says it.
func wireOf(row typeformat.Encoded) *ir.PrimitiveKind {
	if row.Wire == "" {
		return nil
	}
	return &row.Wire
}

// numberTextEncoding is the Encoding.Name of a number written as the text of
// its value in a string (docs/ir/constraints.md#encodings).
const numberTextEncoding = "string"

// numberAsText returns the numeric primitive format selects under
// `type: number`, where a `type: string` writes it: the string is the text of
// a number of that primitive, as an int64 or a decimal wider than a JSON
// number's readers hold may travel. A contentEncoding naming another encoding
// says the string is that encoding's text instead, so the format, which
// encodingName then keeps verbatim, selects nothing.
func numberAsText(schema *schemaast.Schema, typeName schemaast.JSONSchemaTypeName, format string) (ir.PrimitiveKind, bool) {
	if typeName != schemaast.KindString || format == "" || contentOverridesFormat(schema, numberTextEncoding) {
		return "", false
	}
	return typeformat.Lookup(string(schemaast.KindNumber) + "/" + format)
}

// formatPrimitive returns the primitive that schema's one declared type and its
// format select, when the table has that pairing.
func formatPrimitive(schema *schemaast.Schema) (ir.PrimitiveKind, bool) {
	types := effectiveTypes(schema)
	if len(types) != 1 {
		return "", false
	}
	return typeformat.Lookup(string(types[0]) + "/" + schema.FormatName())
}

// baseForType returns the base primitive for an unknown-format scalar of type
// typeName.
func baseForType(typeName schemaast.JSONSchemaTypeName) ir.PrimitiveKind {
	switch typeName {
	case schemaast.KindInteger:
		return ir.PrimitiveInteger
	case schemaast.KindNumber:
		return ir.PrimitiveNumber
	case schemaast.KindBoolean:
		return ir.PrimitiveBool
	default:
		return ir.PrimitiveString
	}
}

// hoistScalar hoists the Scalar shape describes at pointer, giving what the
// position wrote a node of its own: the encoding scalarEncoding builds from the
// shape's format name and the wire type it names, if any.
//
// The node holds the value constraints schema and flattenedEntries, the
// position's, write of the kinds homes names, and keeps verbatim those of text
// of another kind (keepOwnText): owning a node stops homeDeclaration hoisting
// the alias that would otherwise carry them, resolving to whatever node the
// pointer owns. A scalar hoisted for its format loses no bound written beside
// it (invariant 2).
func hoistScalar(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, shape scalarShape, withContent bool, homes boundHomes,
	flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer, placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	var textBoundKeywords []string
	var pendingKeeps unmodeled.Collector
	keeps := builtKeeps{pendingKeeps: &pendingKeeps, pointer: pointer, position: placement.position, positionPointer: placement.positionPointer}
	built := internNode(loweringContext, types, placement.pointer(pointer), func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		baseRef := types.PrimitiveRef(shape.base)
		writing := contentConjuncts(schema, pointer, flattenedEntries)
		if chain := besideRefOf(loweringContext, placement.positionOrSchema(schema)).chosenEncodingMedia(); chain != nil && !writesMedia(writing.media.Node) {
			// The contentEncoding chosen beside a $ref reads the target's media
			// type and content schema, as its flat twin does.
			writing.media, writing.chained = annotation.FlattenedAllOfEntry{Node: chain}, true
		}
		encoding, encDiags := scalarEncoding(loweringContext, types, depth, writing, shape.format, withContent, &common, keeps)
		diags = append(diags, encDiags...)
		if shape.wire != nil {
			wireRef := types.PrimitiveRef(*shape.wire)
			encoding.WireType = &wireRef
		}
		if *encoding == (ir.Encoding{}) {
			// A variant hoisted for a bound alone names no encoding.
			encoding = nil
		}
		sc := &ir.Scalar{TypeCommon: common, Base: &baseRef, Encoding: encoding}
		var textDiags []ir.Diagnostic
		switch {
		case homes.otherText == 0, placement.keptWholeByPosition:
			// Its value is text, or it is a variant of a principal held whole,
			// which keeps none, nor reads them: its union keeps them unread for
			// the whole entry.
		case placement.position != nil:
			textBoundKeywords = writtenKept(schema, homes.otherText)
		default:
			textDiags = keepOwnText(loweringContext, &sc.Unmodeled, schema, homes, pointer)
		}
		consDiags := keeps.keep(loweringContext, &sc.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
			cons, kept, reports := boundsKept(loweringContext, *keptMap, schema, flattenedEntries, pointer, homes.value)
			*keptMap, sc.Constraints = unmodeled.MergeUnmodeled(*keptMap, kept), cons
			return reports
		})
		diags = append(append(diags, textDiags...), consDiags...)
		return sc, scalarTypeRead(schema) | shape.read | nodeBoundsRead(schema, homes.value, sc.Unmodeled) | keySetOf(textBoundKeywords...) | homes.textYields | homes.textIntersection.consumedFrom(schema)
	})
	if placement.position != nil && built.node != nil {
		// The text bounds of a principal are kept once its position has written.
		diags = append(diags, keepTextAround(loweringContext, placement.position, placement.positionPointer, &built, schema, textBoundKeywords, flattenedEntries, pointer, homes)...)
	}
	// What the build kept on a principal's node is added as pending keeps after
	// its readers.
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// keepOwnText keeps on unmodeled the value bounds of homes.otherText schema,
// written at pointer, writes on its own Scalar carrying text of another kind,
// but those homes says a flattened entry's value, or the value its conjuncts
// intersect in, replaces, and that value where no conjunct writes it
// (intersectTextBounds).
func keepOwnText(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, homes boundHomes, pointer jsontext.Pointer,
) []ir.Diagnostic {
	replaced := homes.textYields | homes.textIntersection.consumedFrom(schema)
	own := slices.DeleteFunc(writtenKept(schema, homes.otherText), func(keyword string) bool { return replaced&keyBit(keyword) != 0 })
	diags := keepTextBounds(loweringContext, keptMap, schema, own, pointer, homes.root)
	for _, keyword := range valueConstraintKeywords {
		if value, intersected := homes.textIntersection.values[keyword]; intersected {
			diags = append(diags, keepIntersectedTextBound(loweringContext, keptMap, schema, keyword, value, pointer, homes.root)...)
		}
	}
	return diags
}

// keepTextAround adds pending keeps on built, the node an inline principal
// schema written at pointer builds for position at positionPointer,
// textBoundKeywords, the value-bound keywords of homes.otherText schema writes,
// but those the value its flattenedEntries and it intersect in replaces, and
// that value where none of them writes it (intersectTextBounds). A flattened
// entry writing the textIntersection value keeps it where it is read.
func keepTextAround(loweringContext schemactx.Context, position *schemaast.Schema, positionPointer jsontext.Pointer, built *builtPosition, schema *schemaast.Schema, textBoundKeywords []string,
	flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer, homes boundHomes,
) []ir.Diagnostic {
	textIntersection := intersectTextBounds(loweringContext, schema, flattenedEntries, homes.otherText)
	replaced := textIntersection.consumedFrom(schema)
	own := slices.DeleteFunc(slices.Clone(textBoundKeywords), func(keyword string) bool { return replaced&keyBit(keyword) != 0 })
	diags := keepAround(loweringContext, position, positionPointer, built, schema, pointer, textBoundKeeping(loweringContext, schema, own, pointer, homes.root))
	for _, keyword := range valueConstraintKeywords {
		value, computed := textIntersection.values[keyword]
		if !computed {
			continue
		}
		diags = append(diags, keepAround(loweringContext, position, positionPointer, built, textIntersection.consumed[keyword][0], pointer, keeping{keys: []string{keyword}, reason: ir.ReasonUnimplemented,
			keep: func(keptMap *ir.Unmodeled, _ []string) []ir.Diagnostic {
				return keepIntersectedTextBound(loweringContext, keptMap, schema, keyword, value, pointer, homes.root)
			}})...)
	}
	return diags
}

// textBoundKeeping is the keeping of bounds, the value bounds schema, written at
// pointer, writes on a Scalar carrying text of root's kind, which holds none
// of them (keepTextBounds).
func textBoundKeeping(loweringContext schemactx.Context, schema *schemaast.Schema, bounds []string, pointer jsontext.Pointer, root boundRoot) keeping {
	return keeping{keys: bounds, reason: ir.ReasonUnimplemented, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return keepTextBounds(loweringContext, keptMap, schema, keys, pointer, root)
	}}
}

// scalarEncoding builds the Encoding a scalar position declares: the whole
// 2020-12 content vocabulary, where withContent says the scalar's type takes it,
// over the OpenAPI `format` spelling of the encoding name. formatName is the
// encoding name the format contributes — the one typeformat.LookupEncoded names,
// as "base64" for format: byte, an unrecognized format verbatim, "" when the
// pairing is already captured by the primitive kind.
func scalarEncoding(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, writing contentWriting,
	formatName string, withContent bool, common *ir.TypeCommon, keeps builtKeeps,
) (*ir.Encoding, []ir.Diagnostic) {
	if !withContent {
		return &ir.Encoding{Name: formatName}, nil
	}
	name := formatName
	diags := keeps.keep(loweringContext, &common.Unmodeled, func(keptMap *ir.Unmodeled) unmodeled.KeptReports {
		var reports unmodeled.KeptReports
		name, reports = encodingName(loweringContext, writing, formatName, keptMap)
		return reports
	})
	content, contentDiags := writing.contentSchema(loweringContext, types, depth)
	encoding := &ir.Encoding{Name: name, MediaType: writing.media.Node.StringKeywords().ContentMediaType, Schema: content}
	return encoding, append(diags, contentDiags...)
}

// contentWriting is where a Scalar reads its content vocabulary: the conjunct
// of contentEncoding, and that of contentMediaType with the contentSchema it
// qualifies, one group; the conjunct of the format beside them; and whether
// that group's conjunct is the schema a chain of $refs lands on, read where it
// is written rather than at a conjunct's pointer.
type contentWriting struct {
	encoding, media, format annotation.FlattenedAllOfEntry
	chained                 bool
}

// contentSchema lowers the contentSchema writing's media conjunct writes at
// depth (contentSchemaRef), one a chain of $refs lands on where it is written,
// as its own lowering does, so the two name one node.
func (writing contentWriting) contentSchema(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int) (*ir.TypeRef, []ir.Diagnostic) {
	if !writing.chained {
		return contentSchemaRef(loweringContext, types, depth, writing.media.Node, writing.media.At)
	}
	cs := loweringContext.Statements().Subschema(writing.media.Node.StringKeywords().ContentSchema)
	at, placed := siteOf(writing.media.Node)
	inDocument, ok := schemactx.InDocument(loweringContext, at.Doc)
	if cs.Form == schemaast.FormAbsent || !placed || !ok {
		return nil, nil
	}
	ref, diags := LowerTypeRef(inDocument, types, depth, cs, jsonpointer.Append(at.Pointer, "contentSchema"))
	return &ref, diags
}

// contentConjuncts returns the conjuncts of schema's content vocabulary,
// written at pointer: schema where it writes a keyword, else the first of
// flattenedEntries, the conjuncts it is read beside, writing it, as the content
// vocabulary reaches any conjunct (docs/compilers/openapi.md#allof-refinement);
// and of the format (formatConjunct).
func contentConjuncts(schema *schemaast.Schema, pointer jsontext.Pointer, flattenedEntries []annotation.FlattenedAllOfEntry) contentWriting {
	own := annotation.FlattenedAllOfEntry{Node: schema, At: pointer}
	flattenedConjunct := func(keywords ...string) annotation.FlattenedAllOfEntry {
		writes := func(candidate *schemaast.Schema) bool {
			return slices.ContainsFunc(keywords, func(keyword string) bool { return hasKey(candidate, keyword) })
		}
		if writes(schema) {
			return own
		}
		for _, flattenedEntry := range flattenedEntries {
			if writes(flattenedEntry.Node) {
				return flattenedEntry
			}
		}
		return own
	}
	return contentWriting{encoding: flattenedConjunct("contentEncoding"), media: flattenedConjunct("contentMediaType", "contentSchema"), format: formatConjunct(schema, pointer, flattenedEntries)}
}

// encodingName chooses the one name ir.Encoding holds from the two keywords
// that can name an encoding at a scalar position.
//
// contentEncoding wins: it is the standard keyword, where a format the IR could
// not place is only parked there. Encoding holds one name, so a format that
// named a *different* encoding is kept verbatim on the node rather than
// overwritten away, where whichever conjunct of writing writes it.
func encodingName(loweringContext schemactx.Context, writing contentWriting, formatName string, keptMap *ir.Unmodeled) (string, unmodeled.KeptReports) {
	schema := writing.encoding.Node
	content := schema.StringKeywords().ContentEncoding
	if content == "" || content == formatName {
		return formatName, nil
	}
	if !contentOverridesFormat(schema, formatName) {
		return content, nil
	}
	at := jsonpointer.Append(writing.format.At, "format")
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, writing.format.Node, "format", ir.ReasonUnimplemented, writing.format.At)
	switch {
	case !kept:
		// No JSON value holds it, which the keep reported.
	case encodedText(schema, formatName):
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, at,
			"format %q reads a value from the text, which beside contentEncoding %q is that encoding's text, "+
				"its content once decoded binary data; the base stays string and format is kept verbatim under Unmodeled",
			formatName, content))
	default:
		diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, at,
			"format and contentEncoding both name an encoding and ir.Encoding holds one; "+
				"contentEncoding %q is lowered and format is kept verbatim under Unmodeled", content))
	}
	return content, unmodeled.ReportsOf(unmodeled.EntryKey("", "format"), diags...)
}

// contentOverridesFormat reports whether schema's contentEncoding names an
// encoding other than formatName, the one its format names, which encodingName
// lowers in the format's place.
func contentOverridesFormat(schema *schemaast.Schema, formatName string) bool {
	content := schema.StringKeywords().ContentEncoding
	return formatName != "" && content != "" && content != formatName
}

// contentSchemaRef lowers contentSchema — the shape the encoded value has once
// decoded — to Encoding.Schema. Its value is a schema, so it lowers like every
// other sub-schema position (fillCatchAll, patternProperties): hoisted at its
// own pointer and referenced by ID, never carried beside the encoding as a raw
// blob a consumer would have to re-parse.
//
// The pointer it hoists at is the one the source wrote it at, which only this
// declaration can name, so the node needs no namespace of its own
// (docs/ir/identity.md#the-id-grammar).
func contentSchemaRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer) (*ir.TypeRef, []ir.Diagnostic) {
	cs := loweringContext.Statements().Subschema(schema.StringKeywords().ContentSchema)
	if cs.Form == schemaast.FormAbsent {
		return nil, nil
	}
	ref, diags := LowerTypeRef(loweringContext, types, depth, cs, jsonpointer.Append(pointer, "contentSchema"))
	return &ref, diags
}

// contentKeywords are the 2020-12 content-vocabulary keywords, all three of
// which lower into ir.Encoding: contentEncoding names Encoding.Name,
// contentMediaType names Encoding.MediaType, and contentSchema names
// Encoding.Schema (ir/constraints.go,
// docs/compilers/openapi.md#content-vocabulary). One list because they share
// one home — a position that reached no Encoding keeps all three, and one that
// reached an Encoding keeps none.
var contentKeywords = []string{"contentEncoding", "contentMediaType", "contentSchema"}

// takesContent reports whether a reader of values of the kinds takes reads the
// content vocabulary, which applies to a string alone
// (typeformat.InstanceKindsKeywordAppliesTo).
func takesContent(takes kindSet) bool {
	return taken(takes, "contentEncoding")
}

// declaresContentVocabulary reports whether schema writes any
// content-vocabulary keyword, so a position that wrote one owns a node to keep
// it on.
func declaresContentVocabulary(schema *schemaast.Schema) bool {
	text := schema.StringKeywords()
	return text.ContentEncoding != "" || text.ContentMediaType != "" || written(text.ContentSchema)
}

// recordUnplacedContent keeps each content keyword verbatim on unmodeled, for a
// position whose lowering produced no ir.Encoding to hold it.
//
// A string position lowers them (scalarEncoding), and a type array listing a
// string on its string variant. Any other type, an alias over a $ref, or a
// schema with no declared type reaches no Encoding holding them — yet JSON
// Schema Validation 2020-12 §8 gives these keywords meaning on whatever instance
// turns out to be a string, so they are kept rather than dropped. It asks the
// node the position lowered to (holdsContent), not lower()'s dispatch.
func recordUnplacedContent(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, typeDef ir.TypeDef, pointer jsontext.Pointer) unmodeled.KeptReports {
	// Called directly, never through a keeping: unmodeled is a carrier's field
	// on most calls, which a call through a function value would move to the
	// heap.
	keys, why := unplacedContentKeys(loweringContext, schema, typeDef, pointer)
	reports := make(unmodeled.KeptReports, 0, len(keys))
	for _, keyword := range keys {
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), keepContentKeyword(loweringContext, keptMap, schema, keyword, pointer, why)...)...)
	}
	return reports
}

// unplacedContent is the keeping of the content keywords schema, written at
// pointer, writes where typeDef, the node it lowered to, holds no ir.Encoding
// for them (unplacedContentKeys): each as unimplemented, reported at the keyword.
func unplacedContent(loweringContext schemactx.Context, schema *schemaast.Schema, typeDef ir.TypeDef, pointer jsontext.Pointer) keeping {
	keys, why := unplacedContentKeys(loweringContext, schema, typeDef, pointer)
	return keeping{keys: keys, reason: ir.ReasonUnimplemented, keep: func(keptMap *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return keepContentKeywords(loweringContext, keptMap, schema, keys, pointer, why)
	}}
}

// unplacedContentKeys returns the content keywords schema, written at pointer,
// writes that typeDef, the node it lowered to, holds no ir.Encoding for
// (holdsContent), and why, for their report. Where typeDef holds the Encoding
// of the inline principal schema lowers from (principalEncoding), a keyword
// schema writes as that principal does is read there, and any other is kept
// beside it, the report saying whose the Encoding is.
func unplacedContentKeys(loweringContext schemactx.Context, schema *schemaast.Schema, typeDef ir.TypeDef, pointer jsontext.Pointer) (keys []string, why string) {
	if !declaresContentVocabulary(schema) || holdsContent(loweringContext, schema, typeDef, pointer) || besideRefOf(loweringContext, schema).readsContentOf(schema) {
		return nil, ""
	}
	why = noEncodingField
	encodingConjunct := principalEncoding(loweringContext, schema, typeDef, pointer)
	if encodingConjunct != nil {
		why = encodingOfEntry
	}
	for _, keyword := range contentKeywords {
		// A keyword the principal writes none of its node read here.
		if hasKey(schema, keyword) && (encodingConjunct == nil || hasKey(encodingConjunct, keyword) && !keyWrittenAlike(schema, encodingConjunct, keyword)) {
			keys = append(keys, keyword)
		}
	}
	return keys, why
}

// keepContentKeywords keeps each of keys by keepContentKeyword.
func keepContentKeywords(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keys []string, pointer jsontext.Pointer, why string,
) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(keys))
	for _, keyword := range keys {
		diags = append(diags, keepContentKeyword(loweringContext, keptMap, schema, keyword, pointer, why)...)
	}
	return diags
}

// Why a content keyword reaches no ir.Encoding, for the report
// keepContentKeyword draws: the node has no such field, or its field holds what
// the inline allOf entry the position lowered from writes.
const (
	noEncodingField = "this position lowered to a shape with no Encoding field"
	encodingOfEntry = "the Encoding this position lowered to holds what its inline allOf entry writes"
)

// principalEncoding returns the inline principal of the allOf schema writes at
// pointer where typeDef, the node it built for the position, holds the content
// vocabulary it writes (holdsContent): a Scalar's Encoding, or that of a type
// list's string variant. It is nil where schema lowers from no inline principal
// or typeDef holds none.
func principalEncoding(loweringContext schemactx.Context, schema *schemaast.Schema, typeDef ir.TypeDef, pointer jsontext.Pointer) *schemaast.Schema {
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if !refined || refinement.principal == nil || refinement.principal.schema.Ref != nil {
		return nil
	}
	if entry := refinement.principal; holdsContent(loweringContext, entry.schema.Schema, typeDef, entry.pointer) {
		return entry.schema.Schema
	}
	return nil
}

// keepContentKeyword keeps the content keyword schema, the schema at pointer,
// writes under keyword verbatim on unmodeled, as unimplemented, and reports it at
// the keyword, where no ir.Encoding holds it, for why (noEncodingField).
func keepContentKeyword(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string, pointer jsontext.Pointer, why string,
) []ir.Diagnostic {
	kept, diags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword, ir.ReasonUnimplemented, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(pointer, keyword),
		"%s is content-vocabulary data the IR holds in ir.Encoding, and %s; kept verbatim under Unmodeled", keyword, why))
}

// holdsContent reports whether typeDef, the node schema lowered to at pointer,
// holds the content vocabulary schema writes: a Scalar carrying an Encoding for
// a type that takes it, or the Union of a type array listing a string, whose
// string variant carries one (lowerTypeVariant). A nil typeDef is the
// property-carrier case — no node, so no Encoding.
func holdsContent(loweringContext schemactx.Context, schema *schemaast.Schema, typeDef ir.TypeDef, pointer jsontext.Pointer) bool {
	if !takesContent(declaredInstanceTypes(schema)) {
		return false
	}
	switch node := typeDef.(type) {
	case *ir.Scalar:
		// An inline principal's node reads the Encoding of its entry alone, so
		// it holds none that schema writes beside its allOf.
		refinement, refined := refinementOf(loweringContext, schema, pointer)
		return node.Encoding != nil && (!refined || refinement.principal == nil)
	case *ir.Union:
		return lowersTypeArray(loweringContext, schema, pointer)
	case *ir.Primitive, *ir.Model, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}
