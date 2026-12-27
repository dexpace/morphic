// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
)

func TestContent_AllMediaTypesKeptInOrder(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /docs:
    post:
      operationId: createDoc
      requestBody:
        required: true
        content:
          application/json: {schema: {type: object, properties: {n: {type: string}}}}
          application/xml: {schema: {type: object, properties: {n: {type: string}}}}
      responses: {"201": {description: created}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 2, "no primary-content selection in the IR")
	assert.Equal(t, "application/json", operation.Request.Contents[0].MediaType)
	assert.Equal(t, "application/xml", operation.Request.Contents[1].MediaType)
	assert.Equal(t, []string{"application/json", "application/xml"},
		operation.Bindings.HTTP[0].RequestContentTypes)
}

// TestContent_MixedCaseFormContentKeepsEncoding drives the form arm of
// lowerContent's switch with spellings RFC 6838 §4.2 treats as identical to
// multipart/form-data: classification is case- and parameter-insensitive, while
// the IR keeps the declared spelling (#603).
func TestContent_MixedCaseFormContentKeepsEncoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mt   string
	}{
		{"mixed case", "Multipart/Form-Data"},
		{"mixed case with parameters", "Multipart/Form-Data; charset=utf-8"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          "` + tc.mt + `":
            schema:
              type: object
              properties:
                meta: {type: object, properties: {k: {type: string}}}
            encoding:
              meta:
                contentType: application/json
      responses: {"200": {description: ok}}
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			content := openapitest.FirstOperation(t, svc).Request.Contents[0]
			assert.Equal(t, tc.mt, content.MediaType, "the declared spelling is what the IR records")
			metaProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "paths", "/upload", "post", "requestBody", "content", tc.mt, "schema", "properties", "meta"))
			enc, ok := content.Encoding[metaProperty]
			require.True(t, ok, "encoding keyed by the part property's PropertyID; got keys %v", content.Encoding)
			assert.Equal(t, []string{"application/json"}, enc.ContentTypes)
		})
	}
}

// TestContent_MixedCaseURLEncodedKeepsPartEncoding drives the form arm with
// spellings of application/x-www-form-urlencoded that differ in case, in
// parameters, or in both. The body declares no explicit encoding, so the
// part's encoding is the one the lowering synthesizes for a repeated part.
func TestContent_MixedCaseURLEncodedKeepsPartEncoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mt   string
	}{
		{"mixed case", "Application/X-WWW-Form-Urlencoded"},
		{"parameters", "application/x-www-form-urlencoded; charset=utf-8"},
		{"mixed case with parameters", "Application/X-WWW-Form-Urlencoded; charset=utf-8"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /submit:
    post:
      operationId: submit
      requestBody:
        content:
          "` + tc.mt + `":
            schema:
              type: object
              properties:
                tags: {type: array, items: {type: string}}
      responses: {"200": {description: ok}}
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			content := openapitest.FirstOperation(t, svc).Request.Contents[0]
			assert.Equal(t, tc.mt, content.MediaType, "the declared spelling is what the IR records")
			tagsProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "paths", "/submit", "post", "requestBody", "content", tc.mt, "schema", "properties", "tags"))
			enc, ok := content.Encoding[tagsProperty]
			require.True(t, ok, "a repeated part carries a PartEncoding keyed by its PropertyID; got keys %v", content.Encoding)
			assert.True(t, enc.RepeatsPerArrayItem, "the structural flag is read off the part")
		})
	}
}

func TestContent_BinaryOctetStreamBody(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /raw:
    post:
      operationId: putRaw
      requestBody:
        required: true
        content:
          application/octet-stream:
            schema: {type: string, format: binary}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	content := operation.Request.Contents[0]
	require.NotNil(t, content.File, "binary body lowers to a FileInfo")
	assert.False(t, content.File.IsText)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), content.Type.Target)
}

// TestContent_AFileBodyKeepsTheSchemaItWrites holds a file body's Type to what
// its schema lowered to, on both sides of an operation, so what the schema says
// beyond its format stays reachable (GitHub #600). Only a schema stating nothing
// leaves the media type to say the body is bytes.
func TestContent_AFileBodyKeepsTheSchemaItWrites(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		schema   string
		want     ir.TypeRef // an empty Target names the position's own node
		wantDesc string
	}{
		{"no schema", "", ir.TypeRef{Target: "type/primitive/bytes"}, ""},
		{"a true schema", "schema: true", ir.TypeRef{Target: "type/primitive/bytes"}, ""},
		{"a bare binary string", "schema: {type: string, format: binary}", ir.TypeRef{Target: "type/primitive/bytes"}, ""},
		{"a binary string that says more", "schema: {type: string, format: binary, description: raw}", ir.TypeRef{}, "raw"},
		{
			"a $ref", `schema: {$ref: "#/components/schemas/Blob"}`,
			ir.TypeRef{Target: "type/openapi/components/schemas/Blob"}, "Raw bytes",
		},
		{
			"a $ref through a $ref", `schema: {$ref: "#/components/schemas/Chain"}`,
			ir.TypeRef{Target: "type/openapi/components/schemas/Chain"}, "",
		},
		{
			"a nullable binary string", `schema: {type: [string, "null"], format: binary}`,
			ir.TypeRef{Target: "type/primitive/bytes", Nullable: true}, "",
		},
		{"an empty schema", "schema: {}", ir.TypeRef{Target: "type/primitive/bytes"}, ""},
		{"annotations alone", "schema: {description: raw}", ir.TypeRef{}, "raw"},
		{"a plain string", "schema: {type: string}", ir.TypeRef{Target: "type/primitive/string"}, ""},
		{
			"a $ref to an empty schema", `schema: {$ref: "#/components/schemas/Opaque"}`,
			ir.TypeRef{Target: "type/openapi/components/schemas/Opaque"}, "Says nothing",
		},
		{
			"a nullable empty schema", "schema: {nullable: true}",
			ir.TypeRef{Target: "type/primitive/bytes", Nullable: true, Inferred: "nullable-inference"}, "",
		},
		{"a type array", "schema: {type: [string, object], format: binary}", ir.TypeRef{}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, svc, diags := compileService(t, openapitest.PathsSpec(fmt.Sprintf(`  /raw:
    post:
      operationId: putRaw
      requestBody:
        content:
          application/octet-stream: {%[1]s}
      responses:
        "200":
          description: ok
          content:
            application/octet-stream: {%[1]s}
components:
  schemas:
    Blob: {type: string, format: binary, maxLength: 99, description: Raw bytes}
    Chain: {$ref: "#/components/schemas/Blob"}
    Opaque: {description: Says nothing}
`, tc.schema)))
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FirstOperation(t, svc)
			for side, content := range map[string]ir.Content{
				"requestBody":   operation.Request.Contents[0],
				"responses/200": operation.Responses[0].Payload.Contents[0],
			} {
				want := tc.want
				if want.Target == "" {
					want.Target = ir.TypeID("type/anonymous/paths/~1raw/post/" + side + "/content/application~1octet-stream/schema")
				}
				assert.Equal(t, want, content.Type, side)
				require.NotNil(t, content.File, side)
				assert.Equal(t, ir.FileInfo{ContentTypes: []string{"application/octet-stream"}}, *content.File, side)
				node, ok := doc.Types[want.Target]
				require.True(t, ok, side)
				assert.Equal(t, tc.wantDesc, node.Common().Docs.Description, side)
			}
		})
	}
}

// TestContent_MixedCaseOctetStreamBodyIsFile drives the binary arm with
// spellings RFC 6838 §4.2 treats as identical to application/octet-stream: the
// body without a schema is a file, and FileInfo.ContentTypes keeps the declared
// spelling (#603).
func TestContent_MixedCaseOctetStreamBodyIsFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mt   string
	}{
		{"mixed case", "Application/Octet-Stream"},
		{"mixed case with parameters", "Application/Octet-Stream; charset=utf-8"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /raw:
    post:
      operationId: putRaw
      requestBody:
        required: true
        content:
          "` + tc.mt + `": {}
      responses: {"200": {description: ok}}
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			content := openapitest.FirstOperation(t, svc).Request.Contents[0]
			require.NotNil(t, content.File, "an octet-stream body with no schema is a file body")
			assert.False(t, content.File.IsText)
			assert.Equal(t, []string{tc.mt}, content.File.ContentTypes, "the declared spelling is what the IR records")
			assert.Equal(t, ir.TypeID("type/primitive/bytes"), content.Type.Target)
		})
	}
}

func TestContent_BinaryRefBodyDetectedAsFile(t *testing.T) {
	t.Parallel()
	// A binary body referenced via $ref must still be detected as a File body,
	// exactly like the inline string+binary form.
	spec := openapitest.PathsSpec(`  /raw:
    post:
      operationId: putRaw
      requestBody:
        required: true
        content:
          application/octet-stream:
            schema: {$ref: "#/components/schemas/Blob"}
      responses: {"200": {description: ok}}
components:
  schemas:
    Blob: {type: string, format: binary}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	content := openapitest.FirstOperation(t, svc).Request.Contents[0]
	require.NotNil(t, content.File, "binary body behind a $ref lowers to a FileInfo")
	assert.False(t, content.File.IsText)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Blob"), content.Type.Target)
}

// TestContent_ARefinedBinaryBodyIsAFile pins that wrapping a binary body in an
// allOf changes what a body is no more than a $ref does: a refinement is a use
// of the schema it names, in either spelling, of the narrower of two it names,
// or the value set of the entry an enum beside it narrows to, sitting at the
// position, and one over no binary schema is a plain body.
func TestContent_ARefinedBinaryBodyIsAFile(t *testing.T) {
	t.Parallel()
	const alias ir.TypeID = "type/anonymous/paths/~1raw/post/requestBody/content/application~1octet-stream/schema"
	for name, tc := range map[string]struct {
		schema string
		// want is what the body keeps as its Type, the position's own alias where
		// it writes something, and empty for a body that is no file.
		want ir.TypeID
	}{
		"beside":     {"{allOf: [{$ref: '#/components/schemas/Blob'}], description: the upload}", alias},
		"an entry":   {"{allOf: [{$ref: '#/components/schemas/Blob'}, {description: the upload}]}", alias},
		"bare":       {"{allOf: [{$ref: '#/components/schemas/Blob'}]}", "type/openapi/components/schemas/Blob"},
		"a chain":    {"{$ref: '#/components/schemas/Wrapped'}", "type/openapi/components/schemas/Wrapped"},
		"inline":     {"{allOf: [{type: string, format: binary}, {description: the upload}]}", alias},
		"not binary": {"{allOf: [{$ref: '#/components/schemas/Text'}, {description: the upload}]}", ""},
		"two refs":   {"{allOf: [{$ref: '#/components/schemas/Blob'}, {$ref: '#/components/schemas/Text'}]}", alias},
		"beside an enum it narrows": {"{enum: [a, b], allOf: [{type: string, format: binary, enum: [a]}]}",
			alias},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /raw:
    post:
      operationId: putRaw
      requestBody:
        content:
          application/octet-stream:
            schema: ` + tc.schema + `
      responses: {"200": {description: ok}}
components:
  schemas:
    Blob: {type: string, format: binary}
    Text: {type: string}
    Wrapped: {allOf: [{$ref: '#/components/schemas/Blob'}], description: wrapped}
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			content := openapitest.FirstOperation(t, svc).Request.Contents[0]
			assert.Equal(t, tc.want != "", content.File != nil)
			if tc.want != "" {
				assert.Equal(t, tc.want, content.Type.Target)
			}
		})
	}
}

const contentSpec = `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /upload:
    post:
      operationId: upload
      requestBody:
        required: false
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                file: {type: string, format: binary}
                tags: {type: array, items: {type: string}}
                note: {type: string}
            encoding:
              file:
                contentType: image/png, image/jpeg
                headers:
                  X-Rate: {schema: {type: integer}}
              tags:
                style: form
                explode: true
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {type: object, properties: {ok: {type: boolean}}}
              example: {ok: true}
              examples:
                sample: {value: {ok: false}}
            application/xml:
              schema: {type: string}
          headers:
            X-Trace: {schema: {type: string}}
          links:
            self: {operationId: upload}
  /raw:
    post:
      requestBody:
        content:
          application/octet-stream: {}
      responses:
        "200": {description: ok}
        "400":
          description: bad
          content:
            application/json: {schema: {type: object}}
            application/problem+json: {schema: {type: string}}
  /stream:
    get:
      operationId: stream
      responses:
        "200":
          description: ok
          content:
            multipart/mixed:
              itemSchema: {type: object, properties: {a: {type: string}}}
              itemEncoding: {contentType: application/json}
              x-note: streamy
  /empty:
    post:
      operationId: emptyBody
      requestBody:
        content: {}
      responses:
        "204": {description: no content}
`

func TestContent_FullPipeline(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, contentSpec)
	upload := openapitest.FindOperation(t, doc, "upload")

	// Non-required body preserved as present, optionality on the typed field.
	require.NotNil(t, upload.Request)
	require.NotNil(t, upload.Request.Required, "optionality preserved")
	assert.False(t, *upload.Request.Required)

	// Multipart encoding: comma-split content types, header, style/explode, file flag.
	hb := upload.Bindings.HTTP[0]
	require.NotEmpty(t, hb.RequestContentTypes)
	var filePart, tagsPart ir.PartEncoding
	for _, pe := range multipartEncoding(t, upload) {
		if pe.HasFilename {
			filePart = pe
		}
		if pe.RepeatsPerArrayItem {
			tagsPart = pe
		}
	}
	assert.Equal(t, []string{"image/png", "image/jpeg"}, filePart.ContentTypes)
	assert.NotEmpty(t, filePart.Headers)
	assert.True(t, tagsPart.RepeatsPerArrayItem)

	// Response: multiple media types kept, example + examples, headers, a link.
	resp := upload.Responses[0]
	require.NotNil(t, resp.Payload)
	assert.Len(t, resp.Payload.Contents, 2)
	assert.GreaterOrEqual(t, len(resp.Payload.Contents[0].Examples), 2)
	assert.NotEmpty(t, resp.Headers)
	require.Len(t, resp.Links, 1)
	assert.Equal(t, upload.ID, resp.Links[0].Operation, "a link may lead back to its own operation")

	assert.False(t, openapitest.HasDiag(diags, diag.DegradedConstruct),
		"nothing this spec declares is degraded; got %+v", diags)
}

func TestContent_OctetAndErrorMulti(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, contentSpec)
	// The /raw octet-stream body without a schema is a binary file body.
	raw := operationByPath(t, doc, "POST", "/raw")
	require.NotNil(t, raw.Request)
	require.NotEmpty(t, raw.Request.Contents)
	assert.NotNil(t, raw.Request.Contents[0].File)
	// Its 400 error declares two media types, and both are Contents (#422).
	require.Len(t, raw.Errors, 1)
	payload := raw.Errors[0].Payload
	require.NotNil(t, payload)
	require.Len(t, payload.Contents, 2, "neither media type is chosen over the other")
	assert.Equal(t, []string{"application/json", "application/problem+json"},
		[]string{payload.Contents[0].MediaType, payload.Contents[1].MediaType})
	assert.Empty(t, raw.Errors[0].Unmodeled, "nothing is kept verbatim beside the typed payload")
}

func TestContent_SequentialAndEmptyBody(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, contentSpec)
	stream := openapitest.FindOperation(t, doc, "stream")
	resp := stream.Responses[0]
	require.NotNil(t, resp.Payload)
	content := resp.Payload.Contents[0]
	require.NotNil(t, content.Item, "itemSchema becomes the element type")
	require.NotNil(t, content.ItemEncoding, "itemEncoding lowered structurally")
	assert.Equal(t, []string{"application/json"}, content.ItemEncoding.ContentTypes)
	assert.True(t, content.ItemEncoding.RepeatsPerArrayItem, "itemEncoding governs a repeated tail")

	// Empty request-body content lowers to a body naming no media type.
	empty := openapitest.FindOperation(t, doc, "emptyBody")
	require.NotNil(t, empty.Request)
	assert.Empty(t, empty.Request.Contents)
}

// multipartEncoding returns the part-encoding map of an operation's request.
func multipartEncoding(t *testing.T, operation ir.Operation) map[ir.PropertyID]ir.PartEncoding {
	t.Helper()
	require.NotNil(t, operation.Request)
	for _, content := range operation.Request.Contents {
		if len(content.Encoding) > 0 {
			return content.Encoding
		}
	}
	t.Fatal("no encoding map")
	return nil
}

// operationByPath finds an operation by HTTP method and URI template. A webhook
// binding has no URI template, so no webhook is found.
func operationByPath(t *testing.T, doc *ir.Document, method, uri string) ir.Operation {
	t.Helper()
	require.NotEmpty(t, doc.Services, "the spec lowers to at least one service")
	for _, operationGroup := range doc.Services[0].Groups {
		for _, operation := range operationGroup.Operations {
			for _, hb := range operation.Bindings.HTTP {
				if hb.Method == method && hb.URITemplate == uri {
					return operation
				}
			}
		}
	}
	t.Fatalf("op %s %s not found", method, uri)
	return ir.Operation{}
}

const componentBodyRefSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    post:
      operationId: postA
      requestBody: {$ref: '#/components/requestBodies/Body'}
      responses: {"200": {description: ok}}
  /b:
    post:
      operationId: postB
      requestBody: {$ref: '#/components/requestBodies/Body'}
      responses: {"200": {description: ok}}
components:
  requestBodies:
    Body:
      content:
        application/json:
          schema: {type: object, properties: {n: {type: string}}}
`

const headerIdentitySpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    get:
      operationId: getA
      responses:
        "200":
          description: ok
          headers:
            X-Rate: {$ref: '#/components/headers/Rate'}
            X-Limit: {$ref: '#/components/headers/Rate'}
components:
  headers:
    Rate: {schema: {type: string, enum: [a, b]}}
`

// TestContent_SharedComponentSchemaTakesItsDeclarationHint pins where the name
// hint of a $ref'd component's schema comes from. The node interns once, at the
// component's declaration, so a use-site hint — the referencing operationId for
// a body, the map key for a header — would name the one shared node after
// whichever reference happened to lower first. Naming.Hint is what emitters
// render from, so "post_a_request" on a body two operations share is a wrong
// name, not a cosmetic one. The hint is the component name in neutral words,
// which is what every name channel in the IR carries (invariant 4).
func TestContent_SharedComponentSchemaTakesItsDeclarationHint(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, componentBodyRefSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	bodyID := ir.TypeID("type/anonymous/components/requestBodies/Body/content/application~1json/schema")
	body, ok := doc.Types[bodyID]
	require.True(t, ok)
	assert.True(t, body.Common().Anonymous, "a requestBody component is not a named type")
	assert.Equal(t, "body", body.Common().Name.Hint,
		"the shared body schema is hinted from its component, not from postA or postB")

	hdrDoc, hdrDiags := parseFull(t, headerIdentitySpec)
	openapitest.RequireNoErrorDiags(t, hdrDiags)
	hdr, ok := hdrDoc.Types[ir.TypeID("type/anonymous/components/headers/Rate/schema")]
	require.True(t, ok)
	assert.Equal(t, "rate", hdr.Common().Name.Hint,
		"the shared header schema is hinted from its component, not from X-Rate or X-Limit")
}

// TestContent_InlineSchemaKeepsItsUseSiteHint is the other half of the rule
// above: only a component declaration renames the hoisted node. An inline body
// has exactly one use site, so its operationId-derived hint is the best name
// available and must survive.
func TestContent_InlineSchemaKeepsItsUseSiteHint(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /a:
    post:
      operationId: postA
      requestBody:
        content:
          application/json:
            schema: {type: object, properties: {n: {type: string}}}
      responses: {"200": {description: ok}}
`)
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	typeDef, ok := doc.Types[ir.TypeID("type/anonymous/paths/~1a/post/requestBody/content/application~1json/schema")]
	require.True(t, ok)
	assert.Equal(t, "post_a_request", typeDef.Common().Name.Hint)
}

// TestContent_AMediaTypeRefHoldingNoStringLowersNothing pins the content entry
// whose $ref holds no string, a mapping writing one key twice or null, which the
// parser panics building a reference from: the rule table reports the $ref
// once, and the entry lowers nothing, as a reference resolving to nothing does,
// with no second finding about the same $ref.
func TestContent_AMediaTypeRefHoldingNoStringLowersNothing(t *testing.T) {
	t.Parallel()
	const at = "/paths/~1a/get/responses/200/content/application~1json/$ref"
	for _, ref := range []string{"{a: 1, a: 2}", "null"} {
		t.Run(ref, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, openapitest.PathsSpecVer("3.2.0", `  /a:
    get:
      operationId: a
      responses:
        "200":
          description: ok
          content:
            application/json: {$ref: `+ref+`}
            text/plain: {schema: {type: string}}
`))
			operation := openapitest.FirstOperation(t, svc)
			require.Len(t, operation.Responses[0].Payload.Contents, 1)
			assert.Equal(t, "text/plain", operation.Responses[0].Payload.Contents[0].MediaType)
			require.Len(t, diags, 1, "got %v", diags)
			assert.Equal(t, at, string(diags[0].Provenance.Pointer))
			assert.Equal(t, ir.SeverityError, diags[0].Severity)
		})
	}
}

// TestContent_MediaTypeRefIsFollowed pins a content entry written as a
// Reference Object into components/mediaTypes (GitHub #856): a body's and a
// parameter's lower what the entry declares, at its own pointer, and the
// summary beside a body's $ref documents that Content. Below 3.2, which does
// not allow the construct, it lowers the same, and load adds that it is a
// later version's.
func TestContent_MediaTypeRefIsFollowed(t *testing.T) {
	t.Parallel()
	const at = "/paths/~1a/get/responses/200/content/application~1json/$ref"
	const paramAt = "/paths/~1a/get/parameters/0/content/application~1json/$ref"
	const declared = ir.TypeID("type/anonymous/components/mediaTypes/Json/schema")
	for _, version := range []string{"3.2.0", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			doc, svc, diags := compileService(t, openapitest.PathsSpecVer(version, `  /a:
    get:
      operationId: a
      parameters:
        - name: f
          in: query
          content:
            application/json: {$ref: '#/components/mediaTypes/Json'}
      responses:
        "200":
          description: ok
          content:
            application/json: {$ref: '#/components/mediaTypes/Json', summary: S}
components:
  mediaTypes:
    Json: {description: D, schema: {type: object, properties: {q: {type: string}}}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FirstOperation(t, svc)
			content := operation.Responses[0].Payload.Contents[0]
			assert.Equal(t, declared, content.Type.Target)
			assert.Equal(t, ir.Docs{Summary: "S", Description: "D"}, content.Docs)
			assert.Empty(t, content.Unmodeled)
			require.Len(t, operation.Params, 1)
			assert.Equal(t, declared, operation.Params[0].Type.Target)
			assert.Contains(t, doc.Types, declared)
			assert.NotContains(t, doc.Unmodeled, "openapi:components/mediaTypes/Json", "a reached entry is not kept")
			assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey))
			later := version != "3.2.0"
			assert.Equal(t, later, openapitest.HasDiagCodeAt(diags, diag.LaterVersionConstruct, at))
			assert.Equal(t, later, openapitest.HasDiagCodeAt(diags, diag.LaterVersionConstruct, paramAt))
		})
	}
}

// TestContent_MediaTypeDescriptionReachesItsDocs pins the description OpenAPI
// 3.2 gives a Media Type Object, which the bundled model names no field for: a
// body's lowers to Content.Docs, and a parameter's, whose carrier has no home
// for it, is kept verbatim with an info rather than called undefined. Below
// 3.2 it lowers the same, and load adds that the field is a later version's.
// One merged in through `<<` is read as a written one is (GitHub #384).
func TestContent_MediaTypeDescriptionReachesItsDocs(t *testing.T) {
	t.Parallel()
	const at = "/paths/~1a/get/responses/200/content/application~1json/description"
	const paramAt = "/paths/~1a/get/parameters/0/content/application~1json/description"
	for _, version := range []string{"3.2.0", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, openapitest.PathsSpecVer(version, `  /a:
    get:
      operationId: a
      parameters:
        - name: f
          in: query
          content:
            application/json: {description: A filter., schema: {type: string}}
      responses:
        "200":
          description: ok
          content:
            application/json: {description: The body., schema: {type: string}}
            text/plain: {<<: {description: Merged.}, schema: {type: string}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FirstOperation(t, svc)
			require.Len(t, operation.Responses[0].Payload.Contents, 2)
			body := operation.Responses[0].Payload.Contents[0]
			assert.Equal(t, ir.Docs{Description: "The body."}, body.Docs)
			assert.Empty(t, body.Unmodeled)
			assert.Equal(t, ir.Docs{Description: "Merged."}, operation.Responses[0].Payload.Contents[1].Docs)
			require.Len(t, operation.Params, 1)
			assert.Equal(t, ir.ReasonUnimplemented,
				operation.Params[0].Unmodeled["openapi:content/application~1json/description"].Reason)
			assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, at), "a body's has a home")
			openapitest.AssertInfoDiagAt(t, diags, paramAt)
			assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey))
			assert.Equal(t, version != "3.2.0", openapitest.HasDiagCodeAt(diags, diag.LaterVersionConstruct, at))
		})
	}
}

// TestContent_ASharedBodyOrHeaderIsNamedForItsDeclaration pins how a request
// body or a header two operations reach by reference is named: for its
// declaration, never for whichever reference lowered first, a body for the
// operation declaring it whether or not that operation is lowered, and built in
// the document declaring it. Each spec is compiled with the two referencing
// operations in both orders, and the type registries must match: another
// document's declaration, one there at the pointer a referencing operation has
// in the source, and one the source writes under no operation.
func TestContent_ASharedBodyOrHeaderIsNamedForItsDeclaration(t *testing.T) {
	t.Parallel()
	const other = `openapi: 3.1.0
info: {title: O, version: "1"}
paths:
  /x:
    post:
      operationId: otherPost
      requestBody:
        content: {application/json: {schema: {type: object, properties: {v: {type: string}}}}}
      responses:
        "200":
          description: ok
          headers: {X-H: {schema: {type: object, properties: {h: {type: integer}}}}}
`
	const local = `x-bodies:
  b: {content: {application/json: {schema: {type: object, properties: {v: {type: string}}}}}}
x-headers:
  h: {schema: {type: object, properties: {h: {type: integer}}}}
`
	operation := func(path, id, body, header string) string {
		return "  " + path + ":\n    post:\n      operationId: " + id + "\n      requestBody: {$ref: '" + body + "'}\n" +
			"      responses:\n        \"200\":\n          description: ok\n          headers: {X-" + id +
			": {$ref: '" + header + "'}}\n"
	}
	for name, tc := range map[string]struct {
		extra, path, body, header string
		nodes                     []string // each node's ID and hint, sorted
	}{
		"another document's": {"", "/a", "other.yaml#/paths/~1x/post/requestBody",
			"other.yaml#/paths/~1x/post/responses/200/headers/X-H", []string{
				"type/anonymous@other.yaml/paths/~1x/post/requestBody/content/application~1json/schema other_post_request",
				"type/anonymous@other.yaml/paths/~1x/post/responses/200/headers/X-H/schema x_h"}},
		"another document's, at the source's own pointer": {"", "/x", "other.yaml#/paths/~1x/post/requestBody",
			"other.yaml#/paths/~1x/post/responses/200/headers/X-H", []string{
				"type/anonymous@other.yaml/paths/~1x/post/requestBody/content/application~1json/schema other_post_request",
				"type/anonymous@other.yaml/paths/~1x/post/responses/200/headers/X-H/schema x_h"}},
		"the source's, under no operation": {local, "/a", "#/x-bodies/b", "#/x-headers/h", []string{
			"type/anonymous/x-bodies/b/content/application~1json/schema request", "type/anonymous/x-headers/h/schema h"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compile := func(first, second string) ir.TypeRegistry {
				t.Helper()
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(other), 0o600))
				doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{{
					Path: filepath.Join(dir, "root.yaml"),
					Data: []byte("openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\n" + tc.extra + "paths:\n" + first + second),
				}}, compilers.Options{Reader: docloader.Default{}})
				require.NoError(t, err)
				openapitest.RequireNoErrorDiags(t, diags)
				return doc.Types
			}
			alpha, bravo := operation(tc.path, "alpha", tc.body, tc.header), operation("/b", "bravo", tc.body, tc.header)

			forward, backward := compile(alpha, bravo), compile(bravo, alpha)

			assert.Empty(t, cmp.Diff(forward, backward), "the names must not follow the declaration order")
			var nodes []string
			for _, typeDef := range forward {
				if typeDef.Common().Provenance.Source != ir.NoSource {
					nodes = append(nodes, string(typeDef.Common().ID)+" "+typeDef.Common().Name.Hint)
				}
			}
			slices.Sort(nodes)
			assert.Equal(t, tc.nodes, nodes, "each built in its declaration's document, under its name")
		})
	}
}
