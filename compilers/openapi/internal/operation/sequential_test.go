// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func TestContent_PositionalPrefixEncodingIsPreserved(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, positionalEncodingSpec)
	content := openapitest.FindOperation(t, doc, "mixed").Responses[0].Payload.Contents[0]

	assert.Nil(t, content.ItemEncoding, "positional prefixes rule out an every-item encoding")
	prefix, ok := content.Unmodeled["openapi:prefixEncoding"]
	require.True(t, ok, "prefixEncoding kept verbatim; got %v", content.Unmodeled)
	assert.Equal(t, ir.ReasonUnimplemented, prefix.Reason)
	assert.JSONEq(t, `[{"contentType": "application/json"}, {"contentType": "application/xml"}]`,
		string(prefix.Value))
	item, ok := content.Unmodeled["openapi:itemEncoding"]
	require.True(t, ok, "the tail encoding is kept beside the prefixes it follows")
	assert.JSONEq(t, `{"contentType": "text/plain"}`, string(item.Value))
	openapitest.AssertHasCode(t, diags, diag.DegradedConstruct, ir.SeverityInfo)
}

func TestFillSequential_PrefixEncodingWithoutItemEncoding(t *testing.T) {
	t.Parallel()
	spec := strings.ReplaceAll(positionalEncodingSpec, "              itemEncoding: {contentType: text/plain}\n", "")
	doc, diags := parseFull(t, spec)
	content := openapitest.FindOperation(t, doc, "mixed").Responses[0].Payload.Contents[0]

	assert.Nil(t, content.ItemEncoding)
	_, ok := content.Unmodeled["openapi:prefixEncoding"]
	assert.True(t, ok, "prefixEncoding alone is still reported rather than dropped")
	_, ok = content.Unmodeled["openapi:itemEncoding"]
	assert.False(t, ok, "no itemEncoding was declared, so none is recorded")
	openapitest.AssertHasCode(t, diags, diag.DegradedConstruct, ir.SeverityInfo)
}

// TestContent_AMergedPositionalEncodingIsPreserved pins that prefixEncoding
// and itemEncoding merged in through `<<` are kept as written ones are (GitHub
// #384). The parser reads them, so this lowering runs, and a raw read that
// missed them would report a declared prefixEncoding it could not find.
func TestContent_AMergedPositionalEncodingIsPreserved(t *testing.T) {
	t.Parallel()
	written := "              prefixEncoding:\n                - contentType: application/json\n" +
		"                - contentType: application/xml\n              itemEncoding: {contentType: text/plain}\n"
	merged := "              <<: {prefixEncoding: [{contentType: application/json}, {contentType: application/xml}], " +
		"itemEncoding: {contentType: text/plain}}\n"
	require.Contains(t, positionalEncodingSpec, written, "sanity: the spec writes both in place")
	doc, diags := parseFull(t, strings.Replace(positionalEncodingSpec, written, merged, 1))
	content := openapitest.FindOperation(t, doc, "mixed").Responses[0].Payload.Contents[0]

	assert.False(t, openapitest.HasDiag(diags, diag.UnpreservableConstruct), "%+v", diags)
	assert.JSONEq(t, `[{"contentType": "application/json"}, {"contentType": "application/xml"}]`,
		string(content.Unmodeled["openapi:prefixEncoding"].Value))
	assert.JSONEq(t, `{"contentType": "text/plain"}`, string(content.Unmodeled["openapi:itemEncoding"].Value))
}

// positionalEncodingSpec declares the 3.2 shape ItemEncoding cannot state:
// prefixEncoding fixes the encoding of the leading items, so the itemEncoding
// beside it governs only the tail after them, not every item.
const positionalEncodingSpec = `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /mixed:
    get:
      operationId: mixed
      responses:
        "200":
          description: ok
          content:
            multipart/mixed:
              itemSchema: {type: object, properties: {a: {type: string}}}
              prefixEncoding:
                - contentType: application/json
                - contentType: application/xml
              itemEncoding: {contentType: text/plain}
`

// TestItemFile_ReadsTheItemAsAPartDeclarationIs holds a sequential body's item
// encoding to the reading a multipart part's declaration takes: an item of raw
// bytes, or one writing no type, is a file, one leaving its media type to say is
// a marked file where its encoding names only binary types, and an item no
// schema describes, an array item, or an item of a body that is not multipart is
// none. A multipart body of files with no itemEncoding gets one saying so.
func TestItemFile_ReadsTheItemAsAPartDeclarationIs(t *testing.T) {
	t.Parallel()
	const (
		marker = "binary-inference"
		octet  = "application/octet-stream"
	)
	disabled := openapi.Options{BinaryInference: openapi.BinaryInference{Disabled: true}}
	for _, tc := range []struct {
		name, media string
		opts        openapi.Options
		want        *ir.PartEncoding
	}{
		{"raw bytes", "multipart/mixed: {itemSchema: {type: string, format: binary}, itemEncoding: {contentType: image/png}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{"image/png"}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"raw bytes with no itemEncoding", "multipart/mixed: {itemSchema: {type: string, format: binary}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{octet}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"an item writing no type", "multipart/mixed: {itemSchema: {}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{octet}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"a true item", "multipart/mixed: {itemSchema: true}", openapi.Options{},
			&ir.PartEncoding{ContentTypes: []string{octet}, RepeatsPerArrayItem: true, HasFilename: true}},
		{"a string of a binary type", "multipart/mixed: {itemSchema: {type: string}, itemEncoding: {contentType: image/png}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{"image/png"}, RepeatsPerArrayItem: true, HasFilename: true,
				Inferred: marker}},
		{"a string of a binary type with the policy off",
			"multipart/mixed: {itemSchema: {type: string}, itemEncoding: {contentType: image/png}}",
			disabled, &ir.PartEncoding{ContentTypes: []string{"image/png"}, RepeatsPerArrayItem: true}},
		{"a string", "multipart/mixed: {itemSchema: {type: string}}", openapi.Options{},
			&ir.PartEncoding{ContentTypes: []string{"text/plain"}, RepeatsPerArrayItem: true}},
		{"an object", "multipart/mixed: {itemSchema: {type: object}, itemEncoding: {contentType: application/json}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{"application/json"}, RepeatsPerArrayItem: true}},
		{"an item no schema describes", "multipart/mixed: {itemEncoding: {contentType: image/png}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{"image/png"}, RepeatsPerArrayItem: true}},
		{"an array item", "multipart/mixed: {itemSchema: {type: array, items: {type: string, format: binary}}}",
			openapi.Options{}, &ir.PartEncoding{ContentTypes: []string{"application/json"}, RepeatsPerArrayItem: true}},
		{"an item arranged as a query parameter's value", "multipart/form-data: {itemSchema: {type: string}, itemEncoding: {style: form}}",
			openapi.Options{}, &ir.PartEncoding{Style: "form", RepeatsPerArrayItem: true}},
		{"an item whose type takes no default", "multipart/mixed: {itemSchema: {oneOf: [{type: string}, {type: object}]}}",
			openapi.Options{}, &ir.PartEncoding{RepeatsPerArrayItem: true}},
		{"raw bytes on a body that is not multipart", "application/jsonl: {itemSchema: {type: string, format: binary}}",
			openapi.Options{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := streamingSpec(t, openapitest.PathsSpecVer("3.2.0", `  /items:
    get:
      operationId: items
      responses:
        "200":
          description: ok
          content:
            `+tc.media+`
`), tc.opts)
			assert.Equal(t, tc.want, openapitest.FindOperation(t, doc, "items").Responses[0].Payload.Contents[0].ItemEncoding)
		})
	}
}

// TestContent_AnItemEncodingOutsideMultipartIsKeptWhole holds an itemEncoding
// under a media type that is not multipart, where OpenAPI gives it no effect,
// to the content's Unmodeled, whole, with one info at it beside load's
// warning: no ItemEncoding types it, and none of its headers lowers.
func TestContent_AnItemEncodingOutsideMultipartIsKeptWhole(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpecVer("3.2.0", `  /lines:
    post:
      operationId: lines
      requestBody:
        content:
          application/jsonl:
            itemSchema: {type: object, properties: {a: {type: string}}}
            itemEncoding: {contentType: text/plain, headers: {X-A: {schema: {type: string, enum: [a]}}}}
      responses: {"204": {description: ok}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	content := openapitest.FindOperation(t, doc, "lines").Request.Contents[0]
	assert.Nil(t, content.ItemEncoding)
	item, ok := content.Unmodeled["openapi:itemEncoding"]
	require.True(t, ok, "itemEncoding kept verbatim; got %v", content.Unmodeled)
	assert.Equal(t, ir.ReasonUnimplemented, item.Reason)
	assert.JSONEq(t, `{"contentType": "text/plain", "headers": {"X-A": {"schema": {"type": "string", "enum": ["a"]}}}}`,
		string(item.Value))
	assert.Len(t, content.Unmodeled, 1, "and nothing of it is kept apart")
	at := "/paths/~1lines/post/requestBody/content/application~1jsonl/itemEncoding"
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityInfo))
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct {
			assert.Equal(t, at, string(diagnostic.Provenance.Pointer))
		}
	}
	for id := range doc.Types {
		assert.NotContains(t, string(id), "/itemEncoding/", "a kept header lowers no type")
	}
}
