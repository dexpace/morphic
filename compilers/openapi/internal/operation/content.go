// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"
	"strings"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/sequencedmap"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// lowerPayload lowers a request/response body's content map into a Payload with
// one Content per media type — all kept, in source order, with no primary-
// content selection (docs/ir/payloads.md). The pointer is the payload owner
// (the response or requestBody); each Content's schema hoists under
// <pointer>/content/<mt>/schema, or under the components/mediaTypes entry an
// entry written as a $ref names (declaredMedia).
func lowerPayload(serviceContext servicectx.Context, loweringState operationLoweringState, content *sequencedmap.Map[string, *soa.MediaType], pointer jsontext.Pointer) (*ir.Payload, []ir.Diagnostic) {
	if content == nil || content.Len() == 0 {
		return nil, nil
	}
	var diags []ir.Diagnostic
	payload := &ir.Payload{}
	for mt, media := range content.All() {
		if media == nil {
			continue
		}
		decl, ok := declaredMedia(serviceContext, media, jsonpointer.Append(pointer, "content", mt))
		if !ok {
			continue
		}
		one, contentDiags := lowerContent(decl, loweringState, mt)
		diags = append(diags, contentDiags...)
		payload.Contents = append(payload.Contents, one)
	}
	if len(payload.Contents) == 0 {
		return nil, diags
	}
	return payload, diags
}

// mediaDecl is the Media Type Object a content entry names, with the
// context and pointer declaring it: the entry itself, or what the chain of the
// $ref the entry is written as, use, ends on. entryCtx and entryPtr are where
// the entry itself is written.
type mediaDecl struct {
	ctx      servicectx.Context
	media    *soa.MediaType
	pointer  jsontext.Pointer
	use      *refmodel.ReferencedMediaType
	entryCtx servicectx.Context
	entryPtr jsontext.Pointer
}

// declaredMedia returns what the content entry media, written at mediaPtr in
// serviceContext's document, names (mediaDecl), and false for one written
// as a $ref resolving to nothing, which lowers nothing, as any reference object
// does (docs/compilers/openapi.md#references), where the load phase reported
// why. The keys beside each $ref of use's chain are the Content's
// (lowerContent).
//
// One declaration lowers at its own pointer however many entries name it, so
// it interns one type (GitHub #856).
func declaredMedia(serviceContext servicectx.Context, media *soa.MediaType, mediaPtr jsontext.Pointer) (mediaDecl, bool) {
	use, isUse := serviceContext.MediaTypeUse(media)
	if !isUse {
		return mediaDecl{ctx: serviceContext, media: media, pointer: mediaPtr, entryCtx: serviceContext, entryPtr: mediaPtr}, true
	}
	if use == nil {
		return mediaDecl{}, false
	}
	obj, dc, decl := servicectx.ResolveObjectRef[soa.MediaType](serviceContext, use, mediaPtr)
	if obj == nil {
		return mediaDecl{}, false
	}
	return mediaDecl{ctx: dc, media: obj, pointer: decl, use: use, entryCtx: serviceContext, entryPtr: mediaPtr}, true
}

// mediaTypeDocs returns the docs of the media type mediaDecl declares: its
// own description, which OpenAPI 3.2 adds and the parser's model names no field
// for, with the summary and description beside each $ref of mediaDecl's
// use folded over it (docs/compilers/openapi.md#reference-object-siblings), and
// the keys it read for the census to leave alone. It reads the description at
// every version, as load reports the key below 3.2
// (diag.LaterVersionConstruct).
func mediaTypeDocs(mediaDecl mediaDecl, keptMap *ir.Unmodeled) (ir.Docs, []string, []ir.Diagnostic) {
	description, read, diags := unmodeled.TakeString(keptMap, mediaDecl.media.GetRootNode(), "description", nil,
		mediaDecl.ctx.Place(), mediaDecl.pointer, "")
	docs := ir.Docs{Description: description}
	if mediaDecl.use != nil {
		docs = refmodel.FoldRefDocs[soa.MediaType](mediaDecl.entryCtx.Bindings(), mediaDecl.use, docs)
	}
	if !read {
		return docs, nil, diags
	}
	return docs, []string{"description"}, diags
}

// lowerContent lowers one media-type view: its type graph, examples, binary/
// form specialization, sequential-media shape, whether it streams, docs and
// extensions, as mediaDecl declares them, under mediaType, the key it is written
// under.
func lowerContent(mediaDecl mediaDecl, loweringState operationLoweringState, mediaType string) (ir.Content, []ir.Diagnostic) {
	serviceContext, media, mediaPtr := mediaDecl.ctx, mediaDecl.media, mediaDecl.pointer
	schemaType, diags := schema.LowerTypeRef(serviceContext.Context, loweringState.types, schema.TopLevelDepth, mediaDecl.ctx.Statements().Of(media.GetSchema()), jsonpointer.Append(mediaPtr, "schema"))
	content := ir.Content{
		MediaType: mediaType,
		Type:      schemaType,
	}
	ex, exDiags := exampleList(serviceContext, media.GetExample(), media.GetExamples(), mediaPtr)
	diags = append(diags, exDiags...)
	if len(ex) > 0 {
		content.Examples = ex
	}
	file := bodyFile(serviceContext, mediaType, readFile(serviceContext, media.GetSchema()))
	if file != nil {
		content.File = file
		content.Type = fileBodyType(loweringState.types, file, content.Type)
	}
	if file == nil && isFormContent(mediaType) {
		enc, catchAll, encUnmodeled, encDiags := partEncodings(serviceContext, loweringState, media, mediaType, mediaPtr, content.Type.Target)
		diags = append(diags, encDiags...)
		content.Encoding, content.CatchAllEncoding = enc, catchAll
		// Assigned, not merged: the parts' settlement writes into this map.
		content.Unmodeled = encUnmodeled
	} else {
		kept, keptDiags := keepBodyEncodings(serviceContext, media, mediaPtr, mediaType)
		diags = append(diags, keptDiags...)
		content.Unmodeled = unmodeled.MergeUnmodeled(content.Unmodeled, kept)
	}
	diags = append(diags, fillSequential(serviceContext, loweringState, &content, media, mediaPtr)...)
	content.Stream = contentStream(serviceContext, mediaType, content.Item)
	ext, extDiags := annotation.ExtensionsFrom(media.GetExtensions(), serviceContext.Place(), mediaPtr)
	diags = append(diags, extDiags...)
	if len(ext) > 0 {
		content.Unmodeled = unmodeled.MergeUnmodeled(content.Unmodeled, ext)
	}
	docs, taken, docDiags := mediaTypeDocs(mediaDecl, &content.Unmodeled)
	content.Docs = docs
	diags = append(diags, docDiags...)
	if mediaDecl.use != nil {
		// What the entry's chain writes beside each $ref rides on the Content the
		// use lowers to, its summary and description folded into Docs above.
		beside, besideDiags := servicectx.UnmodeledRefSiblings[soa.MediaType](mediaDecl.entryCtx, mediaDecl.use, mediaDecl.entryPtr, true)
		content.Unmodeled = unmodeled.MergeUnmodeled(content.Unmodeled, beside)
		diags = append(diags, besideDiags...)
	}
	return content, append(diags,
		unmodeled.UnknownKeysIn(&content.Unmodeled, media, serviceContext.Place(), mediaPtr, taken...)...)
}

// keepBodyEncodings keeps whole the encoding entries of a body with no parts
// for any of them to name (docs/compilers/openapi.md#multipart-encoding): a
// file body under a form media type, and any body under a media type that is
// neither multipart nor form, where OpenAPI gives the field no effect.
func keepBodyEncodings(serviceContext servicectx.Context, media *soa.MediaType, mediaPtr jsontext.Pointer, mt string) (ir.Unmodeled, []ir.Diagnostic) {
	why := unkeyedFileEntry
	if !isFormContent(mt) {
		why = unkeyedOtherEntry
	}
	return keepUnkeyedEncodings(serviceContext, media, mediaPtr, partWalk{}, why)
}

// fileBodyType is the type of the file body file whose schema lowered to
// declared: the declaration itself, so its docs, bounds and examples stay
// reachable, unless it states nothing and the file is declared, where the
// media type alone says the body is bytes. A file the binary policy read keeps
// the top type, so a consumer dropping the guess finds what the schema said.
// The bytes keep what the reference says of null.
func fileBodyType(types *compilerkit.TypeInterner, file *ir.FileInfo, declared ir.TypeRef) ir.TypeRef {
	if declared.Target != ir.PrimitiveTypeID(ir.PrimitiveAny) || file.Inferred != "" {
		return declared
	}
	declared.Target = types.PrimitiveID(ir.PrimitiveBytes)
	return declared
}

// isFormContent reports whether a media type is multipart or url-encoded form
// content, whose parts carry per-property encoding.
func isFormContent(mt string) bool {
	return isMultipart(mt) || servicectx.NormalizeMediaType(mt) == "application/x-www-form-urlencoded"
}

// isMultipart reports whether a media type is a multipart one, whose parts can
// carry raw bytes, as a url-encoded body's cannot.
func isMultipart(mt string) bool {
	return strings.HasPrefix(servicectx.NormalizeMediaType(mt), "multipart/")
}

// schemaOf returns the concrete Schema of a schema-or-ref-or-bool position,
// following a $ref to the schema its chain ends on, as refs resolved it, so
// binary/file detection and part enumeration see the referent's type and
// properties rather than the bare ref (which carries none). It returns nil for
// a boolean schema or an absent one.
func schemaOf(refs *refmodel.Bindings, js *oas3.JSONSchema[oas3.Referenceable]) *oas3.Schema {
	if js == nil || !js.IsSchema() {
		return nil
	}
	oasSchema := js.GetSchema()
	if refs.RefSite(js) {
		if end := refs.ResolvedTarget(js); end != nil {
			return end.GetSchema()
		}
	}
	return oasSchema
}

// statementOf is schemaOf read as a statement: the schema whose object
// schemaOf returns (schemaast.Parsed), and nil where it returns nil.
func statementOf(loweringContext schemactx.Context, js *oas3.JSONSchema[oas3.Referenceable]) *schemaast.Schema {
	if schemaOf(loweringContext.Bindings(), js) == nil {
		return nil
	}
	if loweringContext.Bindings().RefSite(js) {
		if end := loweringContext.Bindings().ResolvedTarget(js); end != nil {
			return loweringContext.Statements().Of(end).Schema
		}
	}
	return loweringContext.Statements().Of(js).Schema
}
