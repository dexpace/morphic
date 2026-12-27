// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// fillSequential lowers 3.2 sequential-media fields: itemSchema becomes the
// element type, and itemEncoding becomes Content.ItemEncoding, with
// RepeatsPerArrayItem set because the construct describes a repeated tail by
// definition, and HasFilename where each item is a file (itemFile). Each item
// of a multipart body is a part, so such a body gets an item encoding where it
// writes none, which takes its item's default content type where it names none
// (itemDefault).
//
// That lowering only holds when no prefixEncoding accompanies it: prefixes make
// itemEncoding govern the items *after* them rather than every item, which a
// single every-item encoding would misstate. Those documents take
// positionalEncoding instead.
func fillSequential(serviceContext servicectx.Context, loweringState operationLoweringState, content *ir.Content, media *soa.MediaType, mediaPtr jsontext.Pointer) []ir.Diagnostic {
	var diags []ir.Diagnostic
	if item := media.GetItemSchema(); item != nil {
		ref, itemDiags := schema.LowerTypeRef(serviceContext.Context, loweringState.types, schema.TopLevelDepth, serviceContext.Statements().Of(item), jsonpointer.Append(mediaPtr, "itemSchema"))
		diags = append(diags, itemDiags...)
		content.Item = &ref
		diags = append(diags, itemsOfOneDocument(serviceContext, content.MediaType, mediaPtr)...)
	}
	if len(media.GetPrefixEncoding()) > 0 {
		return append(diags, positionalEncoding(serviceContext, content, media, mediaPtr)...)
	}
	enc := media.GetItemEncoding()
	mt := servicectx.NormalizeMediaType(content.MediaType)
	if enc != nil && !isMultipart(mt) {
		return append(diags, keepItemEncoding(serviceContext, content, media, mediaPtr)...)
	}
	pe := ir.PartEncoding{}
	if enc != nil {
		var keptMap ir.Unmodeled
		var encDiags []ir.Diagnostic
		pe, keptMap, encDiags = encodingConfig(serviceContext, loweringState, enc, jsonpointer.Append(mediaPtr, "itemEncoding"), "itemEncoding", mt)
		content.Unmodeled = unmodeled.MergeUnmodeled(content.Unmodeled, keptMap)
		diags = append(diags, encDiags...)
	}
	file := itemFile(serviceContext, media.GetItemSchema(), content.MediaType, pe.ContentTypes)
	parts := isMultipart(content.MediaType) && content.Item != nil
	if enc == nil && !file.file && !parts {
		return diags
	}
	pe.RepeatsPerArrayItem = true
	pe = file.apply(pe)
	content.ItemEncoding = &pe
	if parts && (enc == nil || takesDefault(servicectx.EncodingRules(serviceContext), enc, mt)) {
		loweringState.types.Defer(itemDefault{c: serviceContext, encoding: content.ItemEncoding, item: *content.Item,
			encoded: readContentEncoding(serviceContext, []*oas3.JSONSchema[oas3.Referenceable]{media.GetItemSchema()})})
	}
	return diags
}

// keepItemEncoding keeps whole the itemEncoding of a media type that is not
// multipart, where OpenAPI gives it no effect, under the content's Unmodeled
// at openapi:itemEncoding, with one info: Content.ItemEncoding would type an
// encoding of parts a body with none does not have. Load warns of the field.
func keepItemEncoding(serviceContext servicectx.Context, content *ir.Content, media *soa.MediaType, mediaPtr jsontext.Pointer) []ir.Diagnostic {
	at := jsonpointer.Append(mediaPtr, "itemEncoding")
	kept, diags := unmodeled.KeepNodeInto(&content.Unmodeled, "openapi:itemEncoding",
		yamltree.Child(media.GetRootNode(), "itemEncoding"), ir.ReasonUnimplemented, serviceContext.Place().At(at))
	if !kept {
		return diags
	}
	diags = append(diags, schema.KeptVerbatimAt(serviceContext.Context, at)...)
	return append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
		"itemEncoding belongs to a media type that is not multipart, where it has no effect, so Content.ItemEncoding "+
			"has none; kept verbatim under Unmodeled"))
}

// itemFile reads the items of a sequential body under mt, each declared by
// item, as files, as a multipart part's declaration reads (fileFor): an item is
// one value, not the repetition an array part declares. Only a multipart body
// carries raw bytes, and an item no schema describes is said to be nothing.
func itemFile(serviceContext servicectx.Context, item *oas3.JSONSchema[oas3.Referenceable], mt string, contentTypes []string) partFile {
	if !isMultipart(mt) || serviceContext.Statements().Of(item).Form == schemaast.FormAbsent {
		return partFile{}
	}
	return fileFor(serviceContext, readFile(serviceContext, item), contentTypes)
}

// itemsOfOneDocument reports an itemSchema on a media type whose body is one
// document. Which media types repeat a structure is no closed set, so it fires only
// where the syntax says, and never on one the caller's policy calls a stream.
func itemsOfOneDocument(serviceContext servicectx.Context, mediaType string, mediaPtr jsontext.Pointer) []ir.Diagnostic {
	if !servicectx.IsJSONOrXMLMediaType(mediaType) || serviceContext.MediaTypeStreams(mediaType) {
		return nil
	}
	return []ir.Diagnostic{serviceContext.DiagAt(ir.SeverityWarning, diag.ItemSchemaOnNonStream, jsonpointer.Append(mediaPtr, "itemSchema"),
		"itemSchema describes the items of a sequential media type, and a body of %q is one document; "+
			"it lowers as a stream, as declared", mediaType)}
}

// positionalEncoding keeps 3.2 positional prefixEncoding — and the itemEncoding
// that governs the tail after it — verbatim, with one info diagnostic.
// Content.ItemEncoding states one encoding for every item, so it cannot say
// "these two in order, then the rest alike": lowering only the tail into it
// would drop the prefixes and assert their encoding governs every item. The
// ordinals a positional form needs are a gap the IR can close later, so the
// entries carry ReasonUnimplemented rather than a degraded lowering.
func positionalEncoding(serviceContext servicectx.Context, content *ir.Content, media *soa.MediaType, mediaPtr jsontext.Pointer) []ir.Diagnostic {
	root := media.GetRootNode()
	// The announcement follows prefixEncoding, the construct that brought this
	// lowering here: an itemEncoding beside it is optional, so its absence must not
	// suppress the message, and its own conversion failure reports separately.
	at := jsonpointer.Append(mediaPtr, "prefixEncoding")
	kept, diags := unmodeled.KeepNodeInto(&content.Unmodeled, "openapi:prefixEncoding",
		yamltree.Child(root, "prefixEncoding"), ir.ReasonUnimplemented, serviceContext.Place().At(at))
	itemAt := jsonpointer.Append(mediaPtr, "itemEncoding")
	itemKept, itemDiags := unmodeled.KeepNodeInto(&content.Unmodeled, "openapi:itemEncoding",
		yamltree.Child(root, "itemEncoding"), ir.ReasonUnimplemented, serviceContext.Place().At(itemAt))
	diags = append(diags, itemDiags...)
	if itemKept {
		diags = append(diags, schema.KeptVerbatimAt(serviceContext.Context, itemAt)...)
	}
	if !kept {
		// Reaching here means prefixEncoding is declared — that is the only reason
		// this lowering runs — yet nothing of it was written. Unlike every other
		// preservation site, an empty payload here cannot mean "there was no
		// construct", so it is reported rather than passed over (GitHub #144).
		return append(diags, serviceContext.DiagAt(ir.SeverityError, diag.UnpreservableConstruct, at,
			"prefixEncoding is declared but its source node could not be read; it is "+
				"represented in the IR in no form at all"))
	}
	diags = append(diags, schema.KeptVerbatimAt(serviceContext.Context, at)...)
	return append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, mediaPtr,
		"prefixEncoding is positional and has no per-item IR home; it and any itemEncoding are kept under Unmodeled"))
}
