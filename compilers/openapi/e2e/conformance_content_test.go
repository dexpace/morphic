// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func assertMultiContent(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getData")
	require.True(t, ok)
	require.Len(t, operation.Responses, 1)
	require.NotNil(t, operation.Responses[0].Payload)
	require.Len(t, operation.Responses[0].Payload.Contents, 2, "both media types kept, no primary selection")
	assert.Equal(t, "application/json", operation.Responses[0].Payload.Contents[0].MediaType)
	assert.Equal(t, "application/xml", operation.Responses[0].Payload.Contents[1].MediaType)
}

func assertMultipartEncoding(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "upload")
	require.True(t, ok)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	enc := operation.Request.Contents[0].Encoding
	require.NotEmpty(t, enc, "multipart parts carry PartEncoding keyed by PropertyID")
	var sawFile, sawMulti bool
	var fileHeaders []ir.Header
	for _, pe := range enc {
		if pe.HasFilename {
			sawFile = true
			fileHeaders = pe.Headers
		}
		if pe.RepeatsPerArrayItem {
			sawMulti = true
		}
	}
	assert.True(t, sawFile, "binary file part carries Filename")
	assert.True(t, sawMulti, "array part carries Multi")
	labels, ok := enc[ir.PropertyID("property/openapi/paths/~1upload/post/requestBody/content/multipart~1form-data/schema/properties/labels")]
	assert.True(t, ok, "a part of one value or a list of them has an entry")
	assert.Equal(t, ir.PartEncoding{ContentTypes: []string{"text/plain"}, RepeatsPerArrayItem: true}, labels,
		"and repeats, each value text")
	assertPartHeaders(t, doc, fileHeaders)
	assertFormPartStyle(t, doc)
	assertComposedPartEncoding(t, doc)
}

// assertComposedPartEncoding pins the body that composes its parts rather than
// declaring them. Reading only the schema node's own properties found none on an
// allOf wrapper, so the whole encoding block was discarded with no diagnostic and
// a Content that still looked well-formed, just smaller (GitHub #140).
//
// The keys are asserted to be the properties the IR actually holds:
// docs/ir/models.md#composition keeps a composed model's inherited parts on its
// Base, so a key derived from the composed node's own pointer would name a
// property that exists nowhere.
func assertComposedPartEncoding(t *testing.T, doc *ir.Document) {
	t.Helper()
	operation, ok := operationByName(doc, "uploadComposed")
	require.True(t, ok)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)

	enc := operation.Request.Contents[0].Encoding
	require.NotEmpty(t, enc, "a composed body keeps the encoding a declared one does")

	inherited := ir.PropertyID("property/openapi/components/schemas/UploadForm/properties/file")
	file, ok := enc[inherited]
	require.True(t, ok, "the inherited part is keyed on the Base that holds it; got keys %v", enc)
	assert.Equal(t, []string{"image/png"}, file.ContentTypes)
	assert.True(t, file.HasFilename, "the structural flag is read off the merged type of the inherited part")

	// Every key must name a property some type in the document declares. A part
	// keyed by a PropertyID nothing holds is the failure this lowering can
	// produce while still looking well-formed.
	for id := range enc {
		assert.True(t, propertyIDExists(doc, id), "encoding key %s names no property in the document", id)
	}
}

// propertyIDExists reports whether any type in doc declares a property with the
// given ID.
func propertyIDExists(doc *ir.Document, id ir.PropertyID) bool {
	for _, td := range doc.Types {
		model, ok := td.(*ir.Model)
		if !ok {
			continue
		}
		if slices.ContainsFunc(model.Properties, func(property ir.Property) bool { return property.ID == id }) {
			return true
		}
	}
	return false
}

// assertFormPartStyle pins the form-serialization half of a part's encoding: a
// urlencoded body's parts carry the same style/explode pair a query parameter
// does, on the part rather than on any binding.
func assertFormPartStyle(t *testing.T, doc *ir.Document) {
	t.Helper()
	operation, ok := operationByName(doc, "submitForm")
	require.True(t, ok)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	assert.Equal(t, "application/x-www-form-urlencoded", operation.Request.Contents[0].MediaType)
	enc := operation.Request.Contents[0].Encoding
	require.Len(t, enc, 1)
	for _, pe := range enc {
		assert.Equal(t, "form", pe.Style)
		require.NotNil(t, pe.Explode)
		assert.True(t, *pe.Explode)
		assert.True(t, pe.RepeatsPerArrayItem, "the structural flag is read off the part")
		// Two documents differing only in allowReserved used to compile to one IR
		// (GitHub #291); it lowers onto the part, as a parameter's does.
		assert.True(t, pe.AllowReserved)
	}
	assert.NotContains(t, operation.Request.Contents[0].Unmodeled, "openapi:encoding/ids/allowReserved",
		"and is kept verbatim nowhere")
}

// assertFileBody pins a binary body: the payload's type degrades to bytes and the
// media types it is carried as move onto Content.File, which is what tells an
// emitter to generate a stream rather than a model. Both routes to that lowering
// are covered — a media type with no schema at all, and a string+binary schema —
// and a string schema naming its dialect on octet-stream, which leaves the media
// type to say.
func assertFileBody(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "putBlob")
	require.True(t, ok)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	req := operation.Request.Contents[0]
	require.NotNil(t, req.File, "application/octet-stream with no schema is a file body")
	assert.Equal(t, []string{"application/octet-stream"}, req.File.ContentTypes)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), req.Type.Target)

	resp := firstContent(t, operation)
	require.NotNil(t, resp.File, "a string+binary schema is a file body whatever the media type")
	assert.Equal(t, []string{"image/png"}, resp.File.ContentTypes)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), resp.Type.Target)

	documented, ok := operationByName(doc, "putDocumented")
	require.True(t, ok)
	require.NotNil(t, documented.Request)
	require.Len(t, documented.Request.Contents, 1)
	blob := documented.Request.Contents[0]
	require.NotNil(t, blob.File, "a binary $ref is a file body")
	assert.Equal(t, componentID("Blob"), blob.Type.Target, "and keeps the schema it names")

	stored := firstContent(t, documented)
	require.NotNil(t, stored.File, "an inline binary schema is a file body")
	node, ok := doc.Types[stored.Type.Target]
	require.True(t, ok)
	assert.Equal(t, "The stored object.", node.Common().Docs.Description, "and keeps its docs")

	dialect, ok := operationByName(doc, "putDialect")
	require.True(t, ok)
	require.NotNil(t, dialect.Request)
	require.Len(t, dialect.Request.Contents, 1)
	named := dialect.Request.Contents[0]
	require.NotNil(t, named.File, "a string naming its dialect on octet-stream is a file body")
	assert.Equal(t, []string{"application/octet-stream"}, named.File.ContentTypes)
}

// assertFileMedia pins the file idioms beyond a binary string: a schema saying
// nothing on octet-stream and a union of strings and raw bytes there are
// declared files; a schemaless or string body on a binary media type is a file
// the binary policy reads, marked so; an SVG is none. In a multipart body an
// array of raw bytes, an array of untyped items and an untyped part whose
// encoding names only image types are file parts, the last marked, each
// octet-stream where its encoding names no content type, and a string naming
// its media type is text.
func assertFileMedia(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	render, ok := operationByName(doc, "render")
	require.True(t, ok)
	assert.Equal(t, &ir.FileInfo{ContentTypes: []string{"application/octet-stream"}}, requestContent(t, render).File)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), requestContent(t, render).Type.Target)
	require.Len(t, render.Responses, 1)
	require.NotNil(t, render.Responses[0].Payload)
	out := render.Responses[0].Payload.Contents
	require.Len(t, out, 3)
	for _, content := range out[:2] {
		assert.Equal(t, &ir.FileInfo{ContentTypes: []string{content.MediaType}, Inferred: "binary-inference"}, content.File,
			content.MediaType)
	}
	assert.Equal(t, ir.TypeID("type/primitive/any"), out[0].Type.Target, "a file the policy reads keeps its type")
	assert.Nil(t, out[2].File, "an SVG is text")

	value, ok := operationByName(doc, "putValue")
	require.True(t, ok)
	assert.Equal(t, &ir.FileInfo{ContentTypes: []string{"application/octet-stream"}}, requestContent(t, value).File)

	upload, ok := operationByName(doc, "upload")
	require.True(t, ok)
	parts := map[string]ir.PartEncoding{}
	for id, pe := range requestContent(t, upload).Encoding {
		parts[string(id)[strings.LastIndex(string(id), "/")+1:]] = pe
	}
	files := ir.PartEncoding{ContentTypes: []string{"application/octet-stream"}, RepeatsPerArrayItem: true, HasFilename: true}
	assert.Equal(t, files, parts["files"])
	assert.Equal(t, files, parts["attachments"])
	assert.Equal(t, files, parts["pair"])
	assert.Equal(t, files, parts["fileOrFiles"], "one file or a list of them")
	assert.Equal(t, ir.PartEncoding{ContentTypes: []string{"image/png", "image/jpeg"}, HasFilename: true,
		Inferred: "binary-inference"}, parts["profileImage"])
	assert.Equal(t, ir.PartEncoding{ContentTypes: []string{"text/plain"}}, parts["avatar"],
		"a string part is text, whatever media type it names")
}

// assertFileItems32 pins the item encoding of a multipart stream of files: raw
// bytes and an item writing no type are files, the second with an item
// encoding though it writes none, taking its item's default content type, and
// a string item is a file the binary policy reads, marked so.
func assertFileItems32(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	for _, tc := range []struct {
		operation string
		want      ir.PartEncoding
	}{
		{"listPhotos", ir.PartEncoding{ContentTypes: []string{"image/png", "image/jpeg"}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"listAttachments", ir.PartEncoding{ContentTypes: []string{"application/octet-stream"}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"listThumbnails", ir.PartEncoding{ContentTypes: []string{"image/webp"}, RepeatsPerArrayItem: true, HasFilename: true,
			Inferred: "binary-inference"}},
	} {
		operation, ok := operationByName(doc, tc.operation)
		require.True(t, ok, tc.operation)
		item := firstContent(t, operation).ItemEncoding
		require.NotNil(t, item, tc.operation)
		assert.Equal(t, tc.want, *item, tc.operation)
	}
}

// assertMediaTypeSpelling pins that a media type is classified by its type alone
// while the IR keeps the key as written. One content per classification: a
// multipart body, a form-urlencoded body and a file body with no schema, the
// last on both sides of an operation.
func assertMediaTypeSpelling(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	upload, ok := operationByName(doc, "upload")
	require.True(t, ok)
	multipart := requestContent(t, upload)
	assert.Equal(t, "Multipart/Form-Data", multipart.MediaType)
	require.Len(t, multipart.Encoding, 1, "a mixed-case multipart key keeps its part encoding")
	for _, pe := range multipart.Encoding {
		assert.Equal(t, []string{"image/png"}, pe.ContentTypes)
		assert.True(t, pe.HasFilename)
	}

	submit, ok := operationByName(doc, "submit")
	require.True(t, ok)
	form := requestContent(t, submit)
	assert.Equal(t, "Application/X-WWW-Form-Urlencoded; charset=utf-8", form.MediaType)
	require.Len(t, form.Encoding, 1, "a parameterized form-urlencoded key keeps its part encoding")
	for _, pe := range form.Encoding {
		assert.True(t, pe.RepeatsPerArrayItem)
	}

	blob, ok := operationByName(doc, "putBlob")
	require.True(t, ok)
	req := requestContent(t, blob)
	require.NotNil(t, req.File, "a mixed-case octet-stream key with no schema is a file body")
	assert.Equal(t, []string{"Application/Octet-Stream"}, req.File.ContentTypes)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), req.Type.Target)

	resp := firstContent(t, blob)
	require.NotNil(t, resp.File, "a parameterized octet-stream key with no schema is a file body")
	assert.Equal(t, []string{"application/octet-stream; type=tar"}, resp.File.ContentTypes)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), resp.Type.Target)
}

// assertPartHeaders pins encoding.<part>.headers, a TypeRef position reachable
// only through a PartEncoding and, before this case, exercised by no corpus
// spec. It covers both hops a header takes — an inline schema and one behind a
// $ref through components/headers — and requires each target to be in the
// registry, which is what gives the referential-closure walker something to
// check here.
func assertPartHeaders(t *testing.T, doc *ir.Document, headers []ir.Header) {
	t.Helper()
	require.Len(t, headers, 2, "the file part declares two per-part headers")
	byWire := make(map[string]ir.Header, len(headers))
	for _, header := range headers {
		byWire[header.WireName] = header
	}

	id, ok := byWire["X-Part-Id"]
	require.True(t, ok, "inline part header lowered; got %v", byWire)
	assert.Equal(t, ir.TypeID("type/primitive/uuid"), id.Type.Target)
	assert.True(t, id.Required, "a required part header keeps its presence bit")
	assert.Equal(t, "per-part correlation id", id.Docs.Description)

	sum, ok := byWire["X-Part-Checksum"]
	require.True(t, ok, "$ref'd part header lowered; got %v", byWire)
	assert.Equal(t, componentID("Digest"), sum.Type.Target, "a $ref'd header takes the referent's schema")
	assert.Equal(t, "sha-256 digest of this part", sum.Docs.Description)
	for _, header := range headers {
		assert.Contains(t, doc.Types, header.Type.Target, "part header %q must reference a live node", header.WireName)
	}
}

// assertSequentialMedia pins the 3.2 sequential-media lowering, including the
// two forms per-item encoding takes: one Encoding governing every item lands in
// Content.ItemEncoding, while a positional prefixEncoding — which a single
// every-item encoding has no ordinals for — takes itself and the tail encoding
// beside it into Unmodeled instead.
//
// It also pins what itemSchema says about the operation, which for a long while
// was nothing: the keyword states that the body is a sequence of items, so the
// operation streams, and it says so itself rather than being guessed at from
// the media type — multipart/mixed is in no streaming media-type list.
func assertSequentialMedia(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	events, ok := operationByName(doc, "streamEvents")
	require.True(t, ok)
	content := firstContent(t, events)
	require.NotNil(t, content.Item, "itemSchema becomes the element type")
	assert.Equal(t, &ir.ContentStream{}, content.Stream, "and declares the content a stream, no heuristic marking it")
	require.NotNil(t, content.ItemEncoding, "an encoding governing every item lowers structurally")
	assert.Equal(t, []string{"application/json"}, content.ItemEncoding.ContentTypes)
	assert.True(t, content.ItemEncoding.RepeatsPerArrayItem, "the construct describes a repeated tail")
	assert.Empty(t, content.Unmodeled, "nothing is left over once it lowers")

	assert.Equal(t, ir.StreamingServer, events.Streaming)
	require.NotNil(t, events.ResponseStream)
	require.NotNil(t, events.ResponseStream.Events)
	assert.Empty(t, cmp.Diff(*content.Item, *events.ResponseStream.Events),
		"the declared item schema is the stream element type")
	assert.Empty(t, events.Provenance.Inferred, "a declared sequence is not a heuristic")

	parts, ok := operationByName(doc, "streamParts")
	require.True(t, ok)
	pc := firstContent(t, parts)
	assert.Nil(t, pc.ItemEncoding, "positional prefixes have no every-item form")
	for _, key := range []string{"openapi:prefixEncoding", "openapi:itemEncoding"} {
		entry, ok := pc.Unmodeled[key]
		require.True(t, ok, "%s kept verbatim; got %v", key, pc.Unmodeled)
		assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	}
}

// assertComponentMediaTypes32 pins a 3.2 document using components/mediaTypes
// (GitHub #856): a content entry written as a $ref, directly or through an
// alias, lowers what the entry it names declares, its $ref'd example and its
// extension included, documented by its description and the summary beside
// the $ref; the entry nothing references is kept on the document; and nothing
// the dialect defines is called undefined.
func assertComponentMediaTypes32(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	want := map[string]ir.Docs{
		"listEvents": {Summary: "Every event.", Description: "One event."},
		"getEvent":   {Description: "One event."},
	}
	for name, docs := range want {
		operation, ok := operationByName(doc, name)
		require.True(t, ok)
		content := operation.Responses[0].Payload.Contents[0]
		assert.Equal(t, "application/json", content.MediaType)
		assert.Equal(t, componentID("Event"), content.Type.Target, name)
		assert.Equal(t, docs, content.Docs, name)
		require.Len(t, content.Examples, 1, name)
		assert.Contains(t, content.Unmodeled, "openapi:x-note", name)
	}
	assert.Contains(t, doc.Unmodeled, "openapi:components/mediaTypes/Unused")
	for _, reached := range []string{"mediaTypes/Event", "mediaTypes/EventAlias", "examples/One"} {
		assert.NotContains(t, doc.Unmodeled, "openapi:components/"+reached)
	}
	assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey))
	assert.False(t, openapitest.HasDiag(diags, diag.DegradedConstruct), "got %v", diags)
}

// assertNestedEncoding32 pins GitHub #615's nested Encoding fields: each is kept
// verbatim under the part's own scope with one info, rather than drawing an
// unknown-object-key warning and reaching no entry at all.
func assertNestedEncoding32(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "upload")
	require.True(t, ok)
	require.NotNil(t, operation.Request)
	content := operation.Request.Contents[0]
	for _, keyword := range []string{"encoding", "prefixEncoding"} {
		entry, ok := content.Unmodeled["openapi:encoding/note/"+keyword]
		require.True(t, ok, "%s is kept verbatim; got %v", keyword, slices.Sorted(maps.Keys(content.Unmodeled)))
		assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	}
	assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey),
		"3.2 defines these keys, so the census must leave them alone")
}

// assertUnkeyedEncoding pins an encoding entry that keys no part: a
// catch-all's entry, a part declared beside a const no property holds, and a
// key naming nothing, in a multipart and in a url-encoded body. Each is kept
// whole, as written, under the content's own Unmodeled with one info at the
// entry, and keys nothing in Content.Encoding, where the part beside it stays
// keyed; a key naming no property where no catch-all could admit it draws a
// warning besides.
func assertUnkeyedEncoding(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const (
		multipartPtr = "/paths/~1%s/post/requestBody/content/multipart~1form-data/encoding/"
		formPtr      = "/paths/~1form/post/requestBody/content/application~1x-www-form-urlencoded/encoding/"
	)
	cases := []struct {
		operation, key, pointer, value string
		keyedParts                     int
		names                          bool
	}{
		{"assets", "*", fmt.Sprintf(multipartPtr, "assets") + "*", `{"contentType":"*/*"}`, 0, false},
		{"literal", "file", fmt.Sprintf(multipartPtr, "literal") + "file", `{"contentType":"image/png"}`, 0, false},
		{"ghost", "ghost", fmt.Sprintf(multipartPtr, "ghost") + "ghost",
			`{"contentType":"image/png","headers":{"X-Part-Id":{"schema":{"type":"integer"}}}}`, 1, true},
		{"file", "file", fmt.Sprintf(multipartPtr, "file") + "file", `{"contentType":"image/png"}`, 0, true},
		{"form", "ghost", formPtr + "ghost", `{"explode":false,"style":"form"}`, 1, true},
	}
	for _, tc := range cases {
		operation, ok := operationByName(doc, tc.operation)
		require.True(t, ok, tc.operation)
		require.NotNil(t, operation.Request, tc.operation)
		content := operation.Request.Contents[0]

		assert.Equal(t, tc.operation == "file", content.File != nil, "%s: whether the body is a file body", tc.operation)
		assert.Len(t, content.Encoding, tc.keyedParts, "%s: an entry for no part keys nothing", tc.operation)
		for _, pe := range content.Encoding {
			assert.Empty(t, pe.Headers, "%s: the part beside the entry is its own", tc.operation)
		}
		assert.Equal(t, []string{"openapi:encoding/" + tc.key}, slices.Sorted(maps.Keys(content.Unmodeled)),
			"%s: one record and nothing for what the entry declares", tc.operation)
		entry := content.Unmodeled["openapi:encoding/"+tc.key]
		wantReason := ir.ReasonUnimplemented
		if tc.names {
			wantReason = ir.ReasonOutOfScope // the entry names no property, so it has no effect
		}
		assert.Equal(t, wantReason, entry.Reason, tc.operation)
		assert.JSONEq(t, tc.value, string(entry.Value), "%s: kept as written", tc.operation)
		assert.Equal(t, jsontext.Pointer(tc.pointer), entry.Provenance.Pointer, "%s: located at the entry", tc.operation)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, diag.DegradedConstruct, tc.pointer),
			"%s: one info at the entry", tc.operation)
		var warned []ir.Severity
		if tc.names {
			warned = []ir.Severity{ir.SeverityWarning}
		}
		assert.Equal(t, warned, diagsAt(diags, diag.UnknownEncodingKey, tc.pointer),
			"%s: a warning where the key names no property and nothing could admit one", tc.operation)
	}
	assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey), "the entries' own keys are not judged")
}
