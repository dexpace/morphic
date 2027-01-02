// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/operation"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

func TestContent_MultipartPartEncoding(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                meta: {type: object, properties: {k: {type: string}}}
                file: {type: string, format: binary}
            encoding:
              meta:
                contentType: application/json
                headers:
                  X-Part: {schema: {type: string}}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	content := openapitest.FirstOperation(t, svc).Request.Contents[0]
	metaProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "paths", "/upload", "post", "requestBody", "content", "multipart/form-data", "schema", "properties", "meta"))
	enc, ok := content.Encoding[metaProperty]
	require.True(t, ok, "encoding keyed by the part property's PropertyID; got keys %v", content.Encoding)
	assert.Equal(t, []string{"application/json"}, enc.ContentTypes)
	require.Len(t, enc.Headers, 1)
	assert.Equal(t, "X-Part", enc.Headers[0].WireName)

	fileProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "paths", "/upload", "post", "requestBody", "content", "multipart/form-data", "schema", "properties", "file"))
	fileEnc, ok := content.Encoding[fileProperty]
	require.True(t, ok, "binary part gets a synthesized file PartEncoding")
	assert.True(t, fileEnc.HasFilename)
}

func TestContent_MultipartRefBodyKeepsEncoding(t *testing.T) {
	t.Parallel()
	// A multipart body referenced via $ref must keep its per-part encoding, keyed
	// by the RESOLVED model's property IDs (under the ref target's pointer).
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: "#/components/schemas/Form"}
            encoding:
              meta:
                contentType: application/json
      responses: {"200": {description: ok}}
components:
  schemas:
    Form:
      type: object
      properties:
        meta: {type: object, properties: {k: {type: string}}}
        file: {type: string, format: binary}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	content := openapitest.FirstOperation(t, svc).Request.Contents[0]
	require.NotNil(t, content.Encoding, "referenced multipart body keeps per-part encoding")

	metaProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "components", "schemas", "Form", "properties", "meta"))
	enc, ok := content.Encoding[metaProperty]
	require.True(t, ok, "encoding keyed by the resolved property's PropertyID; got %v", content.Encoding)
	assert.Equal(t, []string{"application/json"}, enc.ContentTypes)

	fileProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "components", "schemas", "Form", "properties", "file"))
	fileEnc, ok := content.Encoding[fileProperty]
	require.True(t, ok, "binary part gets a synthesized file PartEncoding")
	assert.True(t, fileEnc.HasFilename)
}

// TestContent_MultipartRedeclaredPartFlagsComeFromTheSettledType holds a part
// the body's allOf redeclares to a $ref, whose target may be declared after the
// body, to the flag of the type the merge settled on, whichever component
// comes first. The operation walk reads the property's type, so it must read it
// after the redeclaration is judged and not at its first declaration.
func TestContent_MultipartRedeclaredPartFlagsComeFromTheSettledType(t *testing.T) {
	t.Parallel()
	const body = `    T:
      allOf:
        - {type: object, properties: {f: {}}}
        - {type: object, properties: {f: {$ref: "#/components/schemas/Q"}}}
`
	cases := []struct {
		name     string
		q        string
		filename bool
		multi    bool
	}{
		{"binary", `{type: string, format: binary}`, true, false},
		{"array", `{type: array, items: {type: string}}`, false, true},
	}
	for _, tc := range cases {
		for _, qFirst := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: " declared after", true: " declared before"}[qFirst], func(t *testing.T) {
				t.Parallel()
				q := "    Q: " + tc.q + "\n"
				components := body + q
				if qFirst {
					components = q + body
				}
				doc, svc, diags := compileService(t, openapitest.PathsSpec(`  /u:
    post:
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: "#/components/schemas/T"}
      responses: {"204": {description: ok}}
components:
  schemas:
`+components))
				openapitest.RequireNoErrorDiags(t, diags)
				enc := multipartEncoding(t, openapitest.FirstOperation(t, svc))
				model, ok := typeByName(doc, "T").(*ir.Model)
				require.True(t, ok, "T lowers to a model")
				require.Len(t, model.Properties, 1)
				property := model.Properties[0]
				assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Q"), property.Type.Target,
					"the settled type of f is Q")
				pe, ok := enc[property.ID]
				require.True(t, ok, "the part is entered; got %v", enc)
				assert.Equal(t, tc.filename, pe.HasFilename, "filename")
				assert.Equal(t, tc.multi, pe.RepeatsPerArrayItem, "multi")
			})
		}
	}
}

// TestContent_MultipartAliasBodyKeyedByAliasedModel covers the spellings that put
// an alias scalar between a content and its body model: a $ref carrying siblings,
// which has nowhere but an alias to keep them, and a $ref to a component that is
// itself a bare $ref.
//
// The parts belong to the model at the end of that chain, so the keys must be its
// property IDs. A pointer cut from the media schema's own $ref names the first
// hop instead, which for an alias component addresses no property anywhere.
func TestContent_MultipartAliasBodyKeyedByAliasedModel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		mediaSchema string
	}{
		{"a $ref carrying siblings", `{$ref: "#/components/schemas/Form", title: Upload}`},
		{"a $ref to an alias component", `{$ref: "#/components/schemas/AliasForm"}`},
		{"a $ref carrying siblings to an alias component",
			`{$ref: "#/components/schemas/AliasForm", title: Upload}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, svc, diags := compileService(t, aliasedMultipartSpec(tc.mediaSchema))
			openapitest.RequireNoErrorDiags(t, diags)
			content := openapitest.FirstOperation(t, svc).Request.Contents[0]
			form, isModel := typeByName(doc, "Form").(*ir.Model)
			require.True(t, isModel, "the body model is the component at the end of the chain")

			declared := openapitest.IndexBy(form.Properties, func(property ir.Property) ir.PropertyID { return property.ID })
			require.NotEmpty(t, content.Encoding, "an aliased multipart body still carries per-part encoding")
			for key := range content.Encoding {
				assert.Contains(t, declared, key,
					"every encoding key addresses a property the aliased model declares")
			}

			byWire := openapitest.PropertiesByWire(form.Properties)
			enc, ok := content.Encoding[byWire["meta"].ID]
			require.True(t, ok, "the declared encoding entry keys the aliased model's property")
			assert.Equal(t, []string{"application/json"}, enc.ContentTypes)
			assert.True(t, content.Encoding[byWire["file"].ID].HasFilename,
				"the binary part is still detected through the alias")
		})
	}
}

// TestPartEncodings_APartTheBodysTypeHoldsNoPropertyForKeysNothing holds a part
// the walk finds that no property of the body's lowered type holds, as one
// declared beside a keyword lowering the body to no model, or on a union branch
// lowering to none, to no Content.Encoding key, never a PropertyID derived from
// its pointer that no node holds: its flags key nothing, and an entry written
// for it is kept whole at openapi:encoding/<key>, with one info at the entry,
// while a part a model holds stays keyed.
func TestPartEncodings_APartTheBodysTypeHoldsNoPropertyForKeysNothing(t *testing.T) {
	t.Parallel()
	const component = "components:\n  schemas:\n    NotAModel: {enum: [x], properties: {file: {type: string, format: binary}}}\n"
	mfd := requestMedia(multipartForm)
	cases := []struct {
		name, schema, encoding string
		keyed                  map[ir.PropertyID][]string
	}{
		{"beside an enum", "{enum: [x], properties: {file: {type: string, format: binary}}}", "{}", nil},
		{"beside a const", "{const: x, properties: {file: {type: string, format: binary}}}", "{}", nil},
		{"beside a scalar type", "{type: string, properties: {file: {type: array, items: {type: string}}}}", "{}", nil},
		{"in a $ref'd component", "{$ref: '#/components/schemas/NotAModel'}", "{}", nil},
		{"beside an enum, with an entry", "{enum: [x], properties: {file: {type: string, format: binary}}}", "{file: " + pngSource + "}", nil},
		{"in a $ref'd component, with an entry", "{$ref: '#/components/schemas/NotAModel'}", "{file: " + pngSource + "}", nil},
		{
			"on a union branch lowering to no model, with an entry",
			"{oneOf: [{type: string, properties: {file: {type: string, format: binary}}}, {type: object, properties: {url: {type: string}}}]}",
			"{file: " + pngSource + "}",
			map[ir.PropertyID][]string{ir.PropertyID("property/openapi" + mfd + "/schema/oneOf/1/properties/url"): {"text/plain"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, formDoc("", multipartForm, tc.schema, tc.encoding, component))
			openapitest.RequireNoErrorDiags(t, diags)
			content := formContent(t, svc, false)
			want := tc.keyed
			if want == nil {
				want = map[ir.PropertyID][]string{}
			}
			assert.Equal(t, want, encodingTypes(content.Encoding), "a part no property holds keys nothing")
			if tc.encoding == "{}" {
				assert.Empty(t, keptEncodingNames(content.Unmodeled), "a part with no entry keeps nothing")
				assert.Empty(t, diagPointersUnder(diags, mfd+"/encoding/"))
				return
			}
			at := mfd + "/encoding/file"
			assert.Equal(t, []string{"file"}, keptEncodingNames(content.Unmodeled), "the entry is kept whole, and nothing else")
			rec := content.Unmodeled["openapi:encoding/file"]
			assert.Equal(t, ir.ReasonUnimplemented, rec.Reason)
			assert.JSONEq(t, pngEntry, string(rec.Value))
			assert.Equal(t, jsontext.Pointer(at), rec.Provenance.Pointer)
			assert.Equal(t, unkeyedPartMessage("file"), openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at))
			assert.Equal(t, []jsontext.Pointer{jsontext.Pointer(at)}, diagPointersUnder(diags, mfd+"/encoding/"),
				"one finding, and no warning that the key names nothing: the schema declares it")
		})
	}
}

func TestContent_ArrayMultipartPartMulti(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /bulk:
    post:
      operationId: bulk
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                tags: {type: array, items: {type: string}}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	content := openapitest.FirstOperation(t, svc).Request.Contents[0]
	tagsProperty := ir.PropertyID(jsonpointer.Append("property/openapi", "paths", "/bulk", "post", "requestBody", "content", "multipart/form-data", "schema", "properties", "tags"))
	enc, ok := content.Encoding[tagsProperty]
	require.True(t, ok, "array part gets a synthesized PartEncoding; got keys %v", content.Encoding)
	assert.True(t, enc.RepeatsPerArrayItem, "array-typed part repeats per item")
}

// TestContent_MultipartEncodingVariants holds a body declaring no part to no
// part encoding, and one declaring plain parts and no encoding to each part's
// default content type alone.
func TestContent_MultipartEncodingVariants(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, multipartVariantsSpec)
	for _, name := range []string{"noSchema", "noProps"} {
		irOperation := openapitest.FindOperation(t, doc, name)
		require.NotNil(t, irOperation.Request, "%s has a request", name)
		for _, content := range irOperation.Request.Contents {
			assert.Empty(t, content.Encoding, "%s multipart yields no per-part encoding", name)
		}
	}
	foundOperation := openapitest.FindOperation(t, doc, "plainProps")
	require.NotNil(t, foundOperation.Request)
	media := string(jsonpointer.Append("", "paths", "/plainprops", "post", "requestBody", "content", "multipart/form-data"))
	assert.Equal(t, map[ir.PropertyID]ir.PartEncoding{
		partProperty(media, "a"): {ContentTypes: []string{"text/plain"}},
		partProperty(media, "b"): {ContentTypes: []string{"text/plain"}},
	}, foundOperation.Request.Contents[0].Encoding, "plain parts carry their default content type and nothing else")
}

// TestPartEncodings_MixinPartIsKeyedOnTheMixin covers the Mixins channel,
// beside TestPartEncoding_NamesAPropertyInheritedFromTheBase's Base. Two $ref
// branches that join no discriminator hierarchy both become Mixins
// (docs/compilers/openapi.md#allof-classification), so a part either
// contributes is reachable only by searching them — and its key must be the ID
// that mixin declares.
func TestPartEncodings_MixinPartIsKeyedOnTheMixin(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema:
              allOf:
                - {$ref: "#/components/schemas/Core"}
                - {$ref: "#/components/schemas/Extra"}
            encoding:
              note: {contentType: text/plain}
      responses: {"200": {description: ok}}
components:
  schemas:
    Core:
      type: object
      properties: {id: {type: string}}
    Extra:
      type: object
      properties: {note: {type: string}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enc := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding

	want := ir.PropertyID(jsonpointer.Append("property/openapi", "components", "schemas", "Extra", "properties", "note"))
	pe, ok := enc[want]
	require.True(t, ok, "a mixin's part is keyed on the mixin that declares it; got %v", enc)
	assert.Equal(t, []string{"text/plain"}, pe.ContentTypes)
}

// TestPartEncodings_KeyedOnTheMemberTheBodyDeclares holds a part two composed
// models declare apart, a file and a list of files, to the member the body
// declares for it (docs/compilers/openapi.md#allof-redeclared-property): one
// key whichever the allOf lists last, with the flags read off the type the
// member keeps, the later entry's, as no value is both, which is reported
// where the declaration passed over is written. Both are files, so HasFilename
// shows nothing either way.
func TestPartEncodings_KeyedOnTheMemberTheBodyDeclares(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, first, second string
		multi               bool
	}{
		{"the list last", "One", "Many", true},
		{"the list first", "Many", "One", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(fmt.Sprintf(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema:
              allOf:
                - {$ref: "#/components/schemas/%s"}
                - {$ref: "#/components/schemas/%s"}
            encoding:
              file: {contentType: image/png}
      responses: {"200": {description: ok}}
components:
  schemas:
    One:
      type: object
      properties: {file: {type: string, format: binary}}
    Many:
      type: object
      properties: {file: {type: array, items: {type: string, format: binary}}}
`, tc.first, tc.second))
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			enc := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding

			body := jsonpointer.Append("", "paths", "/upload", "post", "requestBody", "content", "multipart/form-data", "schema")
			want := ir.PropertyID(jsonpointer.Append("property/composed"+body, "allOf", "properties", "file"))
			require.Len(t, enc, 1, "one part is one entry: %v", enc)
			pe, ok := enc[want]
			require.True(t, ok, "the part is keyed on the member the body declares; got %v", enc)
			assert.Equal(t, []string{"image/png"}, pe.ContentTypes)
			assert.Equal(t, tc.multi, pe.RepeatsPerArrayItem, "the flags are read off the type the member keeps")
			assert.True(t, pe.HasFilename, "a file and a list of files are both files")
			passedOver := jsonpointer.Append("", "components", "schemas", tc.first, "properties", "file")
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.ConflictingRedecl, string(passedOver)),
				"no value is both, which is reported where the declaration passed over is written")
		})
	}
}

// TestBodyParts_RedeclaredNameIsOnePart pins that a part named by two allOf
// entries yields one encoding entry rather than depending on which allOf entry
// was walked last. The encoding entry describes one part on the wire either
// way.
func TestBodyParts_RedeclaredNameIsOnePart(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema:
              allOf:
                - {type: object, properties: {note: {type: string}}}
                - {type: object, properties: {note: {type: string}}}
            encoding:
              note: {contentType: text/plain}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enc := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
	assert.Len(t, enc, 1, "one wire part is one encoding entry; got %v", enc)
}

// TestPartEncoding_NamesAPropertyInheritedFromTheBase pins how a multipart
// encoding entry finds its part when the body is a composition. The name it
// keys is a wire name, and the property carrying it may be declared on a base
// rather than on the composed model itself — so the lookup descends the
// composition instead of reading only the model's own properties, which would
// silently drop the encoding.
func TestPartEncoding_NamesAPropertyInheritedFromTheBase(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /u:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema:
              allOf: [{$ref: '#/components/schemas/Base'}]
            encoding:
              file: {contentType: image/png}
      responses: {"204": {description: ok}}
components:
  schemas:
    Base:
      type: object
      properties: {file: {type: string, format: binary}}
`)
	openapitest.RequireNoErrorDiags(t, diags)

	body := openapitest.FindOperation(t, doc, "upload").Request
	require.NotNil(t, body)
	require.Len(t, body.Contents, 1)
	content := body.Contents[0]
	require.Len(t, content.Encoding, 1, "the encoding entry survives: %+v", content.Encoding)

	// Which key it is under is the assertion that matters. A lookup that fails to
	// descend still produces an entry — partPropID derives an ID from the composed
	// node's own pointer — and that ID names a property declared nowhere. The
	// encoding reads as present either way; only the key tells the two apart.
	// An allOf of the one $ref, saying nothing else, is the referenced model.
	inherited, isModel := doc.Types[content.Type.Target].(*ir.Model)
	require.True(t, isModel, "the multipart body is the referenced model")
	want := openapitest.PropertiesByWire(inherited.Properties)["file"].ID
	require.NotEmpty(t, want, "the base declares the part this encoding names")

	assert.Contains(t, content.Encoding, want,
		"the encoding is keyed by the inherited property's own ID, not one derived for it")
	assert.Equal(t, []string{"image/png"}, content.Encoding[want].ContentTypes)
}

// TestPartEncoding_FlagsComeFromTheMergedType holds a part's
// RepeatsPerArrayItem and HasFilename to the type the allOf merge settled on,
// not to whichever entry declared the name first. The merge keeps the narrower
// declaration in either order, so a flag read from the first declaration
// differs between the two orders.
func TestPartEncoding_FlagsComeFromTheMergedType(t *testing.T) {
	t.Parallel()
	const binary = `{type: string, format: binary}`
	cases := []struct {
		name     string
		a, b     string
		filename bool
		multi    bool
	}{
		{"string and binary", `{type: string}`, binary, true, false},
		{"untyped and binary", `{description: the file}`, binary, true, false},
		{"untyped and a list of binary", `{description: the files}`,
			`{type: array, items: ` + binary + `}`, true, true},
		{"untyped and byte, which is base64 text (GitHub #1214)", `{description: the file}`, `{type: string, format: byte}`, false, false},
		{"untyped and a hoisted binary", `{description: the file}`,
			`{$ref: "#/components/schemas/Blob", description: the blob}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got [2]ir.PartEncoding
			for i, pair := range [2][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
				got[i] = onlyPartEncoding(t, `{allOf: [`+
					`{type: object, properties: {file: `+pair[0]+`}}, `+
					`{type: object, properties: {file: `+pair[1]+`}}]}`)
			}
			assert.Empty(t, cmp.Diff(got[0], got[1]), "the two entry orders agree")
			assert.Equal(t, tc.filename, got[0].HasFilename, "filename")
			assert.Equal(t, tc.multi, got[0].RepeatsPerArrayItem, "multi")
		})
	}
}

// TestPartEncoding_FlagsOfAnUndecidedMergedTypeComeFromEveryDeclaration holds a
// part whose merged type the type walk cannot answer for to the flags every
// declaration of its name gives, in either entry order, and a redeclared part
// that is not the first to its own entry.
func TestPartEncoding_FlagsOfAnUndecidedMergedTypeComeFromEveryDeclaration(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		a, b     string
		filename bool
		multi    bool
	}{
		{"untyped and a binary enum", `{description: d}`,
			`{type: string, format: binary, enum: [a, b]}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got [2]ir.PartEncoding
			for i, pair := range [2][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
				got[i] = onlyPartEncoding(t, `{allOf: [`+
					`{type: object, properties: {file: `+pair[0]+`}}, `+
					`{type: object, properties: {file: `+pair[1]+`}}]}`)
			}
			assert.Empty(t, cmp.Diff(got[0], got[1]), "the two entry orders agree")
			assert.Equal(t, tc.filename, got[0].HasFilename, "filename")
			assert.Equal(t, tc.multi, got[0].RepeatsPerArrayItem, "multi")
		})
	}

	pe := onlyPartEncoding(t, `{allOf: [{type: object, properties: {name: {type: string}, file: {description: d}}}, `+
		`{type: object, properties: {file: {type: string, format: binary, enum: [a, b]}}}]}`)
	assert.True(t, pe.HasFilename, "the second part collects its own redeclaration")
}

// TestPartEncoding_AMergedUnionReadsThroughItsVariants holds a part whose
// merged type is a union to the flags its variants give, in either entry
// order: it repeats where a variant is a list, and is files where every value
// it admits is a file.
func TestPartEncoding_AMergedUnionReadsThroughItsVariants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		a, b     string
		filename bool
		multi    bool
	}{
		{"untyped and a type array with an array", `{description: d}`,
			`{type: [array, string], items: {type: string}}`, false, true},
		{"untyped and a file or a list of files", `{description: d}`,
			`{oneOf: [{$ref: '#/components/schemas/Blob'}, {type: array, items: {$ref: '#/components/schemas/Blob'}}]}`,
			true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got [2]ir.PartEncoding
			for i, pair := range [2][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
				got[i] = onlyPartEncoding(t, `{allOf: [`+
					`{type: object, properties: {file: `+pair[0]+`}}, `+
					`{type: object, properties: {file: `+pair[1]+`}}]}`)
			}
			assert.Empty(t, cmp.Diff(got[0], got[1]), "the two entry orders agree")
			assert.Equal(t, tc.filename, got[0].HasFilename, "filename")
			assert.Equal(t, tc.multi, got[0].RepeatsPerArrayItem, "multi")
		})
	}
}

// TestPartEncoding_ADecidedTypeNeverFallsBack holds a part whose merged type
// decides it is not bytes to no flag, though another declaration is binary.
func TestPartEncoding_ADecidedTypeNeverFallsBack(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema: {allOf: [{type: object, properties: {file: {type: string, format: binary}}}, ` +
		`{type: object, properties: {file: {type: integer}}}]}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enc := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
	require.Len(t, enc, 1)
	for _, pe := range enc {
		assert.Equal(t, ir.PartEncoding{ContentTypes: []string{"text/plain"}}, pe,
			"the kept integer decides: not a file, and an integer's content type")
	}
}

// TestPartEncoding_FlagsOfAnUndecidedTypeComeFromTheSchema holds a part whose
// single declaration lowers to a kind the type walk cannot answer for to the
// flags its schema gives, and a tuple to the type's own answer.
func TestPartEncoding_FlagsOfAnUndecidedTypeComeFromTheSchema(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		part     string
		filename bool
		multi    bool
	}{
		{"tuple", `{type: array, prefixItems: [{type: string}]}`, false, true},
		{"enum of binary", `{type: string, format: binary, enum: [a, b]}`, true, false},
		{"literal of binary", `{type: string, format: binary, const: a}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pe := onlyPartEncoding(t, `{type: object, properties: {file: `+tc.part+`}}`)
			assert.Equal(t, tc.filename, pe.HasFilename, "filename")
			assert.Equal(t, tc.multi, pe.RepeatsPerArrayItem, "multi")
		})
	}
}

// TestPartEncodings_ReadsTheFlattenedComposition holds bodyParts to the
// composition the schema lowering flattens (docs/compilers/openapi.md#allof-classification),
// in both declaration orders of the parts and of the encoding map. A part
// nested n wrappers deep is keyed on the property the lowering models there, or
// a warning at the body schema names the bound that cut the walk short and the
// entries for the parts beyond it are kept whole.
func TestPartEncodings_ReadsTheFlattenedComposition(t *testing.T) {
	t.Parallel()
	const multipart, urlencoded = "multipart/form-data", "application/x-www-form-urlencoded"
	cases := []struct {
		name         string
		n            int
		keptKeywords bool
		shape        string
		media        string
		capped       bool
	}{
		{"15 wrappers", 15, false, shapeInline, multipart, false},
		{"16 wrappers", 16, false, shapeInline, multipart, false},
		{"17 wrappers", 17, false, shapeInline, multipart, false},
		{"20 wrappers", 20, false, shapeInline, multipart, false},
		{"20 wrappers, urlencoded", 20, false, shapeInline, urlencoded, false},
		{"past the flattening depth", statement.MaxFlattenDepth + 2, false, shapeInline, multipart, true},
		{"past the flattening depth, urlencoded", statement.MaxFlattenDepth + 2, false, shapeInline, urlencoded, true},
		{"past the flattening depth behind a $ref", statement.MaxFlattenDepth + 2, false, shapeViaRef, multipart, true},
		{"a part beside the cut", statement.MaxFlattenDepth + 2, false, shapeBesideNote, multipart, true},
		{"keptKeywords wrapper", 1, true, shapeInline, multipart, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mediaPtr := requestMedia(tc.media)
			bodyPtr := jsonpointer.Append("", "paths", "/u", "post", "requestBody", "content", tc.media, "schema")
			forward := nestedPartSpec(tc.n, tc.keptKeywords, tc.shape, tc.media, []string{"file", "meta"}, []string{"file", "meta"})
			reversed := nestedPartSpec(tc.n, tc.keptKeywords, tc.shape, tc.media, []string{"meta", "file"}, []string{"meta", "file"})
			var got [2]map[ir.PropertyID]ir.PartEncoding
			for i, src := range []string{forward, reversed} {
				_, svc, diags := compileService(t, src)
				openapitest.RequireNoErrorDiags(t, diags)
				content := openapitest.FirstOperation(t, svc).Request.Contents[0]
				got[i] = content.Encoding
				if tc.capped {
					assert.Equal(t, []string{"file", "meta"}, keptEncodingNames(content.Unmodeled),
						"the entries for the parts beyond the cut are kept whole")
					for _, part := range []string{"file", "meta"} {
						assert.Equal(t, unkeyedMessage(part), openapitest.DiagMessageAt(t, diags,
							diag.DegradedConstruct, ir.SeverityInfo, mediaPtr+"/encoding/"+part), "%s is announced", part)
					}
					message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, string(bodyPtr))
					assert.Equal(t, fmt.Sprintf("form body composition is nested past the flattening depth of %d, "+
						"so a part reached only below it has no Content.Encoding key", statement.MaxFlattenDepth), message,
						"a walk cut short by the bound says so")
					if tc.shape == shapeBesideNote {
						note := ir.PropertyID(jsonpointer.Append("property/openapi"+bodyPtr, "properties", "note"))
						assert.Contains(t, got[i], note, "the part the body declares is keyed beside the cut")
					}
					continue
				}
				assert.Empty(t, keptEncodingNames(content.Unmodeled), "every entry names a part the walk reached")
				prefix := string(bodyPtr) + strings.Repeat("/allOf/0", tc.n)
				for _, part := range []string{"file", "meta"} {
					id := ir.PropertyID(jsonpointer.Append("property/openapi"+jsontext.Pointer(prefix), "properties", part))
					assert.Contains(t, got[i], id, "the %s part is keyed on the property nested %d wrappers down", part, tc.n)
				}
			}
			assert.Empty(t, cmp.Diff(got[0], got[1]), "the declaration order of the parts changes nothing")
		})
	}
}

// TestPartEncodings_RefHopBoundIsReported chains a multipart body through more
// $ref targets than bodyParts follows. The part declared at the end of the chain
// has no entry, a warning at the body schema says why, and the entry written
// for it is kept whole.
func TestPartEncodings_RefHopBoundIsReported(t *testing.T) {
	t.Parallel()
	var comps strings.Builder
	const links = operation.MaxPartRefHops + 4
	for i := range links {
		next := "{type: object, properties: {file: {type: string, format: binary}}}"
		if i < links-1 {
			next = "{allOf: [{$ref: '#/components/schemas/L" + strconv.Itoa(i+1) + "'}]}"
		}
		comps.WriteString("    L" + strconv.Itoa(i) + ": " + next + "\n")
	}
	spec := openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/L0'}
            encoding:
              file: {contentType: image/png}
      responses: {"200": {description: ok}}
components:
  schemas:
` + comps.String())
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning,
		"/paths/~1u/post/requestBody/content/multipart~1form-data/schema")
	assert.Equal(t, fmt.Sprintf("form body composition follows $refs and union branches past %d hops, "+
		"so a part reached only beyond them has no Content.Encoding key", operation.MaxPartRefHops), message,
		"the bound is named at the body schema")
	content := openapitest.FirstOperation(t, svc).Request.Contents[0]
	assert.Empty(t, content.Encoding, "the part beyond it has no entry")
	assert.Equal(t, []string{"file"}, keptEncodingNames(content.Unmodeled), "the entry written for it is kept whole")
	assert.JSONEq(t, pngEntry, string(content.Unmodeled["openapi:encoding/file"].Value))
	assert.Equal(t, unkeyedMessage("file"), openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		requestMedia(multipartForm)+"/encoding/file"), "and announced")
}

// TestPartEncodings_ShorterPathReentersTarget spells an allOf chain as long as
// the hop bound, which the body reaches twice: from its head and from its last
// link. Whichever the body names first, the target at the end is two hops from
// the body by the short path, so both parts are keyed and no bound is reported.
func TestPartEncodings_ShorterPathReentersTarget(t *testing.T) {
	t.Parallel()
	head, last := "L1", "L"+strconv.Itoa(operation.MaxPartRefHops)
	target := "L" + strconv.Itoa(operation.MaxPartRefHops+1)
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	cases := []struct{ name, allOf string }{
		{head + ", " + last, "[" + ref(head) + ", " + ref(last) + "]"},
		{last + ", " + head, "[" + ref(last) + ", " + ref(head) + "]"},
	}
	var comps strings.Builder
	for i := 1; i <= operation.MaxPartRefHops; i++ {
		comps.WriteString("    L" + strconv.Itoa(i) + ": {allOf: [{$ref: '#/components/schemas/L" + strconv.Itoa(i+1) + "'}]}\n")
	}
	comps.WriteString("    " + target + ": {type: object, properties: {file: {type: string, format: binary}, meta: {type: string}}}\n")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {allOf: ` + tc.allOf + `}
            encoding:
              file: {contentType: image/png}
              meta: {contentType: application/json}
      responses: {"200": {description: ok}}
components:
  schemas:
` + comps.String())
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			got := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
			for _, part := range []string{"file", "meta"} {
				id := ir.PropertyID("property/openapi/components/schemas/" + target + string(jsonpointer.Append("", "properties", part)))
				assert.Contains(t, got, id, "the %s part is keyed at the target both paths reach", part)
			}
			assert.NotContains(t, diagMessages(diags), "follows $refs past",
				"a path within the bound reaches the target, so no bound is reported")
		})
	}
}

// TestPartEncodings_CappedEntryReachedByAnotherPath nests an entry under more
// inline allOf wrappers than the lowering flattens, and reaches what it names a
// second time by another path: an object, by a JSON Pointer $ref to it, and a
// $ref entry of the entry the cap stops at, by the same $ref written at the
// top, whose target the cap's record must follow as the walk does. Whichever
// the body names first, both parts are keyed, so no cap is reported.
func TestPartEncodings_CappedEntryReachedByAnotherPath(t *testing.T) {
	t.Parallel()
	const n = statement.MaxFlattenDepth + 2
	obj := "{type: object, properties: {file: {type: string, format: binary}, meta: {type: string}}}"
	deep := obj
	for range n {
		deep = "{allOf: [" + deep + "]}"
	}
	leaf := "Deep" + strings.Repeat("/allOf/0", n)
	direct := "{$ref: '#/components/schemas/" + leaf + "'}"
	viaDeep := "{$ref: '#/components/schemas/Deep'}"
	viaForm := "{$ref: '#/components/schemas/Form'}"
	formBelowCap := viaForm
	for range statement.MaxFlattenDepth + 1 {
		formBelowCap = "{allOf: [" + formBelowCap + "]}"
	}
	cases := []struct{ name, allOf, keyedAt string }{
		{"Deep first", "[" + viaDeep + ", " + direct + "]", leaf},
		{"pointer first", "[" + direct + ", " + viaDeep + "]", leaf},
		{"Form first", "[" + viaForm + ", " + formBelowCap + "]", "Form"},
		{"Form below the cap first", "[" + formBelowCap + ", " + viaForm + "]", "Form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {allOf: ` + tc.allOf + `}
            encoding:
              file: {contentType: image/png}
              meta: {contentType: application/json}
      responses: {"200": {description: ok}}
components:
  schemas:
    Deep: ` + deep + `
    Form: ` + obj + `
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			got := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
			for _, part := range []string{"file", "meta"} {
				id := ir.PropertyID("property/openapi/components/schemas/" + tc.keyedAt + string(jsonpointer.Append("", "properties", part)))
				assert.Contains(t, got, id, "the %s part is keyed at the object both paths reach", part)
			}
			assert.NotContains(t, diagMessages(diags), "form body composition is nested past",
				"a path enters what the capped entry's entry names, so no cap is reported")
		})
	}
}

// TestPartEncodings_CutPastReachedPart cuts the walk at a target that no path
// enters, while a shorter path reaches the object below it: a $ref chain past
// the hop bound and inline wrappers past the flattening depth. Whichever the
// body names first, both parts are keyed, and the bound's warning claims a
// loss only for a part reached through the cut alone.
func TestPartEncodings_CutPastReachedPart(t *testing.T) {
	t.Parallel()
	const partRefHops = operation.MaxPartRefHops
	obj := "{type: object, properties: {file: {type: string, format: binary}, meta: {type: string}}}"
	var chain strings.Builder
	for i := range partRefHops + 1 {
		chain.WriteString("    L" + strconv.Itoa(i) + ": {allOf: [{$ref: '#/components/schemas/L" + strconv.Itoa(i+1) + "'}]}\n")
	}
	chain.WriteString("    L" + strconv.Itoa(partRefHops+1) + ": " + obj + "\n")
	const n = statement.MaxFlattenDepth + 3
	deep := obj
	for range n {
		deep = "{allOf: [" + deep + "]}"
	}
	leaf := "Deep" + strings.Repeat("/allOf/0", n)
	target := "L" + strconv.Itoa(partRefHops+1)
	pastHops := fmt.Sprintf("past %d hops, so a part reached only beyond them", partRefHops)
	pastDepth := fmt.Sprintf("depth of %d, so a part reached only below it", statement.MaxFlattenDepth)
	cases := []struct{ name, first, second, comps, keyedAt, bound string }{
		{"hops, chain first", "L0", target, chain.String(), target, pastHops},
		{"hops, target first", target, "L0", chain.String(), target, pastHops},
		{"depth, wrappers first", "Deep", leaf, "    Deep: " + deep + "\n", leaf, pastDepth},
		{"depth, pointer first", leaf, "Deep", "    Deep: " + deep + "\n", leaf, pastDepth},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {allOf: [{$ref: '#/components/schemas/` + tc.first + `'}, {$ref: '#/components/schemas/` + tc.second + `'}]}
            encoding:
              file: {contentType: image/png}
              meta: {contentType: application/json}
      responses: {"200": {description: ok}}
components:
  schemas:
` + tc.comps)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			got := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
			for _, part := range []string{"file", "meta"} {
				id := ir.PropertyID("property/openapi/components/schemas/" + tc.keyedAt + string(jsonpointer.Append("", "properties", part)))
				assert.Contains(t, got, id, "the %s part is keyed at the object the shorter path reaches", part)
			}
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning,
				"/paths/~1u/post/requestBody/content/multipart~1form-data/schema")
			assert.Contains(t, message, tc.bound, "the warning at the body schema claims a loss only for a part the cut alone reaches")
		})
	}
}

// TestPartEncodings_CycleEntersEachTargetOnce spells an allOf cycle back to the
// body's own schema. Every part is declared once, so every part is keyed at the
// target's properties and no bound is reported: a cycle costs one visit.
func TestPartEncodings_CycleEntersEachTargetOnce(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, allOf string }{
		{"direct", "[{$ref: '#/components/schemas/A'}]"},
		{"wrapper", "[{allOf: [{$ref: '#/components/schemas/A'}]}]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/A'}
            encoding:
              file: {contentType: image/png}
              meta: {contentType: application/json}
      responses: {"200": {description: ok}}
components:
  schemas:
    A:
      type: object
      properties: {file: {type: string, format: binary}, meta: {type: string}}
      allOf: ` + tc.allOf + "\n")
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			got := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
			for _, part := range []string{"file", "meta"} {
				id := ir.PropertyID(jsonpointer.Append("property/openapi/components/schemas/A", "properties", part))
				assert.Contains(t, got, id, "the %s part is keyed at the target's own property", part)
			}
			assert.NotContains(t, diagMessages(diags), "form body composition",
				"a cycle spends no bound, so no cut is reported anywhere")
		})
	}
}

// aliasedMultipartSpec is a multipart body whose media schema is written as
// mediaSchema, over a Form component reachable both directly and through a
// second component that is a bare $ref to it.
func aliasedMultipartSpec(mediaSchema string) string {
	return openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema: ` + mediaSchema + `
            encoding:
              meta:
                contentType: application/json
      responses: {"200": {description: ok}}
components:
  schemas:
    Form:
      type: object
      properties:
        meta: {type: object, properties: {k: {type: string}}}
        file: {type: string, format: binary}
    AliasForm: {$ref: "#/components/schemas/Form"}
`)
}

// onlyPartEncoding lowers a multipart body with the given schema and returns
// the encoding of the part named file, which it must keep.
func onlyPartEncoding(t *testing.T, mediaSchema string) ir.PartEncoding {
	t.Helper()
	spec := openapitest.PathsSpec(`  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema: ` + mediaSchema + `
      responses: {"200": {description: ok}}
components:
  schemas:
    Blob: {type: string, format: binary}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enc := openapitest.FirstOperation(t, svc).Request.Contents[0].Encoding
	var found []ir.PartEncoding
	for id, pe := range enc {
		if strings.HasSuffix(string(id), "/properties/file") {
			found = append(found, pe)
		}
	}
	require.Len(t, found, 1, "the part file has one entry: %v", enc)
	return found[0]
}

// nestedPartSpec spells a form body of media type media whose parts sit wrapped
// deep inside n inline allOf wrappers, each optionally carrying a description,
// with the encoding map and the two parts written in the order given.
func nestedPartSpec(count int, keptKeywords bool, shape, media string, parts, encoding []string) string {
	partLine := map[string]string{
		"file": "file: {type: string, format: binary}",
		"meta": "meta: {type: string}",
	}
	encLine := map[string]string{
		"file": "file: {contentType: image/png}",
		"meta": "meta: {contentType: application/json}",
	}
	properties := make([]string, 0, len(parts))
	encs := make([]string, 0, len(encoding))
	for _, part := range parts {
		properties = append(properties, partLine[part])
	}
	for _, e := range encoding {
		encs = append(encs, encLine[e])
	}
	schemaSrc := "{type: object, properties: {" + strings.Join(properties, ", ") + "}}"
	for range count {
		wrapper := "{allOf: [" + schemaSrc + "]}"
		if keptKeywords {
			wrapper = "{description: grouped, allOf: [" + schemaSrc + "]}"
		}
		schemaSrc = wrapper
	}
	var components string
	switch shape {
	case shapeViaRef:
		components = "components:\n  schemas:\n    Deep: " + schemaSrc + "\n"
		schemaSrc = "{allOf: [{$ref: '#/components/schemas/Deep'}]}"
	case shapeBesideNote:
		schemaSrc = "{type: object, properties: {note: {type: string}}, allOf: [" + schemaSrc + "]}"
		encs = append(encs, "note: {contentType: text/plain}")
	}
	return openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody:
        content:
          ` + media + `:
            schema: ` + schemaSrc + `
            encoding: {` + strings.Join(encs, ", ") + `}
      responses: {"200": {description: ok}}
` + components)
}

// How nestedPartSpec places the wrappers: inline at the body, behind an allOf
// $ref entry, or beside a part the body declares itself.
const (
	shapeInline     = ""
	shapeViaRef     = "ref"
	shapeBesideNote = "note"
)

// diagMessages joins the messages of diags.
func diagMessages(diags []ir.Diagnostic) string {
	out := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		out = append(out, diagnostic.Message)
	}
	return strings.Join(out, "\n")
}

// unkeyedEntry is one encoding entry a form body's part walk finds no part for:
// the key as written, the key as a JSON Pointer token and Unmodeled scope
// spell it (esc, the key itself when empty), and the canonical JSON the IR
// holds for the entry's value.
type unkeyedEntry struct{ name, esc, value string }

func (e unkeyedEntry) token() string {
	if e.esc != "" {
		return e.esc
	}
	return e.name
}

// unkeyedMessage is the message announcing the entry named name on a form
// body, spelled out here and not derived from the code under test.
func unkeyedMessage(name string) string {
	return fmt.Sprintf("encoding entry %q matches no property read from the form body's schema, "+
		"so Content.Encoding has no key for it; kept verbatim under Unmodeled", name)
}

// unknownKeyMessage is the warning that the entry named name names no property
// of its body's schema, spelled out here and not derived from the code under
// test.
func unknownKeyMessage(name string) string {
	return fmt.Sprintf("encoding entry %q names no property the body's schema declares, which OpenAPI requires of an "+
		"encoding key, so the entry has no effect", name)
}

// unkeyedPartMessage is the message announcing the entry named name for a part
// the body declares and its lowered type holds no property for.
func unkeyedPartMessage(name string) string {
	return fmt.Sprintf("encoding entry %q names a part the form body's schema declares, but the type its schema "+
		"lowered to holds no property of that name, so Content.Encoding has no key for it; kept verbatim under Unmodeled", name)
}

// unkeyedFileMessage is the message announcing the entry named name on a file
// body, spelled out here and not derived from the code under test.
func unkeyedFileMessage(name string) string {
	return fmt.Sprintf("encoding entry %q belongs to a body that is file content, which has no parts, "+
		"so Content.Encoding has no key for it; kept verbatim under Unmodeled", name)
}

// formDoc spells a document of the given version, "" being 3.1.0, whose POST /u
// takes a request body holding one content of media type mt, with the schema
// and encoding given as flow YAML (no schema line where schemaSrc is empty) and
// the rest of the document after the paths.
func formDoc(version, mt, schemaSrc, encodingSrc, rest string) string {
	if version == "" {
		version = "3.1.0"
	}
	schemaLine := ""
	if schemaSrc != "" {
		schemaLine = "            schema: " + schemaSrc + "\n"
	}
	return openapitest.PathsSpecVer(version, `  /u:
    post:
      operationId: up
      requestBody:
        content:
          "`+mt+`":
`+schemaLine+`            encoding: `+encodingSrc+`
      responses: {"200": {description: ok}}
`+rest)
}

// responseFormDoc spells, at version, a document whose GET /u 200 response
// holds one content of media type mt with the schema and encoding given.
func responseFormDoc(version, mt, schemaSrc, encodingSrc string) string {
	return openapitest.PathsSpecVer(version, `  /u:
    get:
      operationId: down
      responses:
        "200":
          description: ok
          content:
            "`+mt+`":
              schema: `+schemaSrc+`
              encoding: `+encodingSrc+"\n")
}

// requestMedia is the pointer of the media type object formDoc writes.
func requestMedia(mt string) string {
	return string(jsonpointer.Append("", "paths", "/u", "post", "requestBody", "content", mt))
}

// partProperty is the PropertyID of the property name of the schema at
// mediaPtr.
func partProperty(mediaPtr, name string) ir.PropertyID {
	return ir.PropertyID("property/openapi" + mediaPtr + string(jsonpointer.Append("", "schema", "properties", name)))
}

const (
	multipartForm = "multipart/form-data"
	urlEncoded    = "application/x-www-form-urlencoded"
	pngEntry      = `{"contentType":"image/png"}`
	pngSource     = "{contentType: image/png}"
	unionSource   = "{oneOf: [{type: object, properties: {file: {type: string, format: binary}}}, " +
		"{type: object, properties: {url: {type: string}}}]}"
	fileForm = "{type: object, properties: {file: {type: string, format: binary}}}"
)

// formContent returns the single content of the operation's request body or,
// where response is set, of its first response.
func formContent(t *testing.T, svc ir.Service, response bool) ir.Content {
	t.Helper()
	irOperation := openapitest.FirstOperation(t, svc)
	if response {
		require.NotNil(t, irOperation.Responses[0].Payload)
		require.Len(t, irOperation.Responses[0].Payload.Contents, 1)
		return irOperation.Responses[0].Payload.Contents[0]
	}
	require.Len(t, irOperation.Request.Contents, 1)
	return irOperation.Request.Contents[0]
}

// keptEncodingNames returns, sorted, what follows openapi:encoding/ in each
// Unmodeled key under it: a kept entry's escaped key, or a part's own record
// such as a/x-k.
func keptEncodingNames(unmodeled ir.Unmodeled) []string {
	var out []string
	for key := range unmodeled {
		if rest, ok := strings.CutPrefix(key, "openapi:encoding/"); ok {
			out = append(out, rest)
		}
	}
	slices.Sort(out)
	return out
}

// encodingTypes projects a content's Encoding onto the content types of each
// part, which is what the rows below say about a part that is keyed.
func encodingTypes(enc map[ir.PropertyID]ir.PartEncoding) map[ir.PropertyID][]string {
	out := make(map[ir.PropertyID][]string, len(enc))
	for id, pe := range enc {
		out[id] = pe.ContentTypes
	}
	return out
}

// TestPartEncodings_AnEntryNamingNoPartIsKeptWhole holds every encoding entry
// whose key the part walk finds no part for to one outcome, whatever the body
// is: the entry is kept whole, as written, under the content's Unmodeled at
// openapi:encoding/<key>, reason unimplemented, located at the entry, with one info
// at the entry and no error, and, where the body's schema leaves no key
// undecided, a warning that it names no property; the parts the walk does find
// stay keyed with no record of their own; and entries are announced in source
// order. The rows are the body shapes and the positions of a form content.
func TestPartEncodings_AnEntryNamingNoPartIsKeptWhole(t *testing.T) {
	t.Parallel()
	mfd := requestMedia(multipartForm)
	const mixedResponse = "/paths/~1u/get/responses/200/content/multipart~1mixed"
	cases := []struct {
		name     string
		doc      string
		media    string
		response bool
		file     bool
		keyed    map[ir.PropertyID][]string
		kept     []unkeyedEntry
		warns    []string
		// open marks a body whose schema leaves a key undecided, a catch-all
		// admitting it or a position the walk does not read declaring it, so a
		// key naming none of its parts draws no warning that it names nothing.
		open bool
	}{
		{
			name:  "a key beside a keyed part",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}}", "{a: {contentType: text/plain}, ghost: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name:  "a key differing from a part's name only in case",
			doc:   formDoc("", multipartForm, fileForm, "{File: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "file"): {"application/octet-stream"}},
			kept: []unkeyedEntry{{name: "File", value: pngEntry}},
		},
		{
			name:  "a binary string body",
			doc:   formDoc("", multipartForm, "{type: string, format: binary}", "{file: "+pngSource+"}", ""),
			media: mfd, file: true, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "a $ref to a binary string body",
			doc:   formDoc("", multipartForm, "{$ref: '#/components/schemas/Bin'}", "{file: "+pngSource+"}", "components:\n  schemas:\n    Bin: {type: string, format: binary}\n"),
			media: mfd, file: true, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "a url-encoded binary string body",
			doc:   formDoc("", urlEncoded, "{type: string, format: binary}", "{file: "+pngSource+"}", ""),
			media: requestMedia(urlEncoded), file: true, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "a binary string body under a media type in mixed case with parameters",
			doc:   formDoc("", "Multipart/Form-Data; boundary=x", "{type: string, format: binary}", "{file: "+pngSource+"}", ""),
			media: requestMedia("Multipart/Form-Data; boundary=x"), file: true, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "a closed body",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}, additionalProperties: false}", "{ghost: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name:  "the name of a nested property",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: object, properties: {b: {type: string}}}}}", "{b: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"application/json"}},
			kept: []unkeyedEntry{{name: "b", value: pngEntry}},
		},
		{
			name:  "the golden spec's map body",
			doc:   formDoc("", multipartForm, "{type: object, additionalProperties: {type: string, description: d}}", `{"*": {contentType: "*/*"}}`, ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			open: true,
			kept: []unkeyedEntry{{name: "*", value: `{"contentType":"*/*"}`}},
		},
		{
			name:  "properties beside a catch-all",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}, additionalProperties: {type: string, format: binary}}", "{other: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"text/plain"}},
			open: true,
			kept: []unkeyedEntry{{name: "other", value: pngEntry}},
		},
		{
			name:  "patternProperties alone",
			doc:   formDoc("", multipartForm, "{type: object, patternProperties: {'^f': {type: string}}}", "{foo: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			open: true,
			kept: []unkeyedEntry{{name: "foo", value: pngEntry}},
		},
		{
			name:  "an object declaring nothing",
			doc:   formDoc("", multipartForm, "{type: object}", "{file: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "a schema declaring nothing",
			doc:   formDoc("", multipartForm, "{}", "{file: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "no schema",
			doc:   formDoc("", multipartForm, "", "{file: "+pngSource+"}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name: "a $dynamicRef body",
			doc: formDoc("", multipartForm, "{$dynamicRef: '#form'}", "{file: "+pngSource+"}",
				"components:\n  schemas:\n    F: {$dynamicAnchor: form, type: object, properties: {file: {type: string, format: binary}}}\n"),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			open: true,
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name: "a $dynamicRef body naming no $dynamicAnchor, read as the $ref it spells",
			doc: formDoc("", multipartForm, "{$dynamicRef: '#/components/schemas/F'}", "{file: "+pngSource+", ghost: "+pngSource+"}",
				"components:\n  schemas:\n    F: "+fileForm+"\n"),
			media: mfd, keyed: map[ir.PropertyID][]string{"property/openapi/components/schemas/F/properties/file": {"image/png"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name: "a $ref beside properties",
			doc: formDoc("", multipartForm, "{$ref: '#/components/schemas/F', properties: {extra: {type: string, format: binary}}}",
				"{extra: "+pngSource+", file: {contentType: image/gif}}", "components:\n  schemas:\n    F: "+fileForm+"\n"),
			media: mfd, keyed: map[ir.PropertyID][]string{"property/openapi/components/schemas/F/properties/file": {"image/gif"}},
			open: true,
			kept: []unkeyedEntry{{name: "extra", value: pngEntry}},
		},
		{
			name:  "a url-encoded body",
			doc:   formDoc("", urlEncoded, "{type: object, properties: {a: {type: string}}}", "{ghost: {style: form}}", ""),
			media: requestMedia(urlEncoded), keyed: map[ir.PropertyID][]string{partProperty(requestMedia(urlEncoded), "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: `{"style":"form"}`}},
		},
		{
			name:  "a media type written in mixed case with parameters",
			doc:   formDoc("", "Multipart/Form-Data; boundary=x", "{type: object, properties: {a: {type: string}}}", "{ghost: "+pngSource+"}", ""),
			media: requestMedia("Multipart/Form-Data; boundary=x"), keyed: map[ir.PropertyID][]string{partProperty(requestMedia("Multipart/Form-Data; boundary=x"), "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name:  "a 3.1 response, which load already warns about",
			doc:   responseFormDoc("3.1.0", "multipart/mixed", "{type: object, properties: {a: {type: string}}}", "{ghost: "+pngSource+"}"),
			media: mixedResponse, response: true, keyed: map[ir.PropertyID][]string{partProperty(mixedResponse, "a"): {"text/plain"}},
			kept:  []unkeyedEntry{{name: "ghost", value: pngEntry}},
			warns: []string{"openapi/validation/validation-no-effect"},
		},
		{
			name:  "a 3.2 response",
			doc:   responseFormDoc("3.2.0", "multipart/mixed", "{type: object, properties: {a: {type: string}}}", "{ghost: "+pngSource+"}"),
			media: mixedResponse, response: true, keyed: map[ir.PropertyID][]string{partProperty(mixedResponse, "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name: "a request body component",
			doc: openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      requestBody: {$ref: '#/components/requestBodies/Form'}
      responses: {"200": {description: ok}}
components:
  requestBodies:
    Form:
      content:
        multipart/form-data:
          schema: {type: object, properties: {a: {type: string}}}
          encoding: {ghost: ` + pngSource + `}
`),
			media: "/components/requestBodies/Form/content/multipart~1form-data", keyed: map[ir.PropertyID][]string{partProperty("/components/requestBodies/Form/content/multipart~1form-data", "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name: "a 3.2 media type component",
			doc: openapitest.PathsSpecVer("3.2.0", `  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data: {$ref: '#/components/mediaTypes/Form'}
      responses: {"200": {description: ok}}
components:
  mediaTypes:
    Form:
      schema: {type: object, properties: {a: {type: string}}}
      encoding: {ghost: `+pngSource+`}
`),
			media: "/components/mediaTypes/Form", keyed: map[ir.PropertyID][]string{partProperty("/components/mediaTypes/Form", "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name: "a 3.2 media type component holding a binary string body",
			doc: openapitest.PathsSpecVer("3.2.0", `  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data: {$ref: '#/components/mediaTypes/Bin'}
      responses: {"200": {description: ok}}
components:
  mediaTypes:
    Bin:
      schema: {type: string, format: binary}
      encoding: {file: `+pngSource+`}
`),
			media: "/components/mediaTypes/Bin", file: true, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "file", value: pngEntry}},
		},
		{
			name:  "keys holding a slash and a tilde, in an order that is not sorted",
			doc:   formDoc("", multipartForm, "{type: object}", "{m~n: "+pngSource+", a/b: {contentType: text/plain}}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "m~n", esc: "m~0n", value: pngEntry}, {name: "a/b", esc: "a~1b", value: `{"contentType":"text/plain"}`}},
		},
		{
			name:  "an entry declaring nothing",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}}", "{ghost: {}}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: `{}`}},
		},
		{
			name:  "an entry merged in with <<",
			doc:   formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}}", "{<<: {ghost: "+pngSource+"}, a: {contentType: text/plain}}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{partProperty(mfd, "a"): {"text/plain"}},
			kept: []unkeyedEntry{{name: "ghost", value: pngEntry}},
		},
		{
			name:  "an entry that is an alias",
			doc:   formDoc("", multipartForm, "{type: object}", "{first: &e "+pngSource+", second: *e}", ""),
			media: mfd, keyed: map[ir.PropertyID][]string{},
			kept: []unkeyedEntry{{name: "first", value: pngEntry}, {name: "second", value: pngEntry}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, tc.doc)
			openapitest.RequireNoErrorDiags(t, diags)
			for _, code := range tc.warns {
				openapitest.AssertHasCode(t, diags, code, ir.SeverityWarning)
			}
			content := formContent(t, svc, tc.response)

			assert.Equal(t, tc.file, content.File != nil, "whether the body lowers as a file body")
			assert.Equal(t, tc.keyed, encodingTypes(content.Encoding),
				"the parts the walk finds are keyed, and an entry for no part keys nothing")
			var wantNames []string
			var wantPointers []jsontext.Pointer
			for _, unkeyedEntry := range tc.kept {
				key := "openapi:encoding/" + unkeyedEntry.token()
				at := tc.media + "/encoding/" + unkeyedEntry.token()
				wantNames = append(wantNames, unkeyedEntry.token())
				wantPointers = append(wantPointers, jsontext.Pointer(at))
				rec, ok := content.Unmodeled[key]
				if !assert.True(t, ok, "%s is kept at %s; got %v", unkeyedEntry.name, key, keptEncodingNames(content.Unmodeled)) {
					continue
				}
				// An entry the walk decides names no property has no effect where it is
				// written, so it is out of scope; one a catch-all may take is kept for want
				// of a home.
				wantReason := ir.ReasonOutOfScope
				if tc.open {
					wantReason = ir.ReasonUnimplemented
				}
				assert.Equal(t, wantReason, rec.Reason, "%s: reason", unkeyedEntry.name)
				assert.JSONEq(t, unkeyedEntry.value, string(rec.Value), "%s: kept as written", unkeyedEntry.name)
				assert.Equal(t, jsontext.Pointer(at), rec.Provenance.Pointer, "%s: located at the entry", unkeyedEntry.name)
				message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at)
				want := unkeyedMessage(unkeyedEntry.name)
				if tc.file {
					want = unkeyedFileMessage(unkeyedEntry.name)
				}
				assert.Equal(t, want, message, "%s: the one announcement, naming the body's kind", unkeyedEntry.name)
				if !tc.open {
					wantPointers = append(wantPointers, jsontext.Pointer(at))
					assert.Equal(t, unknownKeyMessage(unkeyedEntry.name),
						openapitest.DiagMessageAt(t, diags, diag.UnknownEncodingKey, ir.SeverityWarning, at), "%s: names no property", unkeyedEntry.name)
				}
			}
			slices.Sort(wantNames)
			assert.Equal(t, wantNames, keptEncodingNames(content.Unmodeled),
				"the only records under openapi:encoding/ are the entries kept whole")
			assert.Equal(t, wantPointers, diagPointersUnder(diags, tc.media+"/encoding/"),
				"one info per entry kept, and a warning beside each naming no property, in source order, and nothing else beneath the entries")
		})
	}
}

// TestPartEncodings_AUnionBranchsPartIsKeyed holds a part only a oneOf or an
// anyOf branch declares to a Content.Encoding key naming the variant declaring
// it, with its entry's fields and its own flags, and no record or finding for
// the entry, in each spelling: a union body, an anyOf, a $ref to one and a
// $ref branch, a union on an allOf entry or beside properties, and a union
// nested in a branch. A name two branches declare is keyed under each, its
// flags and default content type read off that declaration alone, whatever
// the other's kind.
func TestPartEncodings_AUnionBranchsPartIsKeyed(t *testing.T) {
	t.Parallel()
	mfd := requestMedia(multipartForm)
	at := func(rest string) ir.PropertyID { return ir.PropertyID("property/openapi" + mfd + "/schema/" + rest) }
	const comps = "components:\n  schemas:\n    F: " + fileForm + "\n    U: " + unionSource + "\n"
	png := ir.PartEncoding{ContentTypes: []string{"image/png"}, HasFilename: true}
	url := ir.PartEncoding{ContentTypes: []string{"text/plain"}}
	json := ir.PartEncoding{ContentTypes: []string{"application/json"}}
	octet := ir.PartEncoding{ContentTypes: []string{"application/octet-stream"}}
	octetFile := ir.PartEncoding{ContentTypes: octet.ContentTypes, HasFilename: true}
	xa := []ir.Header{{
		ID: ir.PropertyID("property/openapi" + mfd + "/encoding/file/headers/X-A"), Name: ir.NamingFor("X-A"), WireName: "X-A",
		Type: ir.TypeRef{Target: "type/primitive/string"}, Provenance: ir.Provenance{Pointer: jsontext.Pointer(mfd + "/encoding/file/headers/X-A")},
	}}
	cases := []struct {
		name, schema, encoding string
		want                   map[ir.PropertyID]ir.PartEncoding
	}{
		{"a oneOf body", unionSource, "{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): png, at("oneOf/1/properties/url"): url}},
		{"an anyOf body", "{anyOf: " + strings.TrimPrefix(unionSource, "{oneOf: "), "{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{at("anyOf/0/properties/file"): png, at("anyOf/1/properties/url"): url}},
		{"a $ref to a oneOf", "{$ref: '#/components/schemas/U'}", "{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{
				"property/openapi/components/schemas/U/oneOf/0/properties/file": png,
				"property/openapi/components/schemas/U/oneOf/1/properties/url":  url,
			}},
		{"a oneOf with a $ref branch", "{oneOf: [{$ref: '#/components/schemas/F'}, {type: object, properties: {url: {type: string}}}]}",
			"{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{"property/openapi/components/schemas/F/properties/file": png, at("oneOf/1/properties/url"): url}},
		{"a oneOf inside an allOf", "{allOf: [" + unionSource + "]}", "{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{at("allOf/0/oneOf/0/properties/file"): png, at("allOf/0/oneOf/1/properties/url"): url}},
		{"a oneOf beside properties",
			"{type: object, properties: {meta: {type: string}}, oneOf: [{properties: {file: {type: string, format: binary}}}, {properties: {url: {type: string}}}]}",
			"{file: " + pngSource + ", meta: {contentType: text/plain}}",
			map[ir.PropertyID]ir.PartEncoding{
				at("oneOf/0/properties/file"): png, at("oneOf/1/properties/url"): url, partProperty(mfd, "meta"): url,
			}},
		{"a union nested in a branch",
			"{oneOf: [{oneOf: [" + fileForm + ", {type: object, properties: {b: {type: integer}}}]}, {type: object, properties: {url: {type: string}}}]}",
			"{file: " + pngSource + "}",
			map[ir.PropertyID]ir.PartEncoding{
				at("oneOf/0/oneOf/0/properties/file"): png, at("oneOf/0/oneOf/1/properties/b"): url, at("oneOf/1/properties/url"): url,
			}},
		{"a name two branches declare, a file in one and a list in the other",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: array, items: {type: string, format: binary}}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): {
				ContentTypes: []string{"application/octet-stream"}, RepeatsPerArrayItem: true, HasFilename: true,
			}}},
		{"a name two branches declare, a file in one and text in the other",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: string}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): url}},
		{"a name two branches declare, a file in one and an enum in the other",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: string, enum: [a]}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): url}},
		{"a name two branches declare, a file in one and an object in the other",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: object, properties: {a: {type: string}}}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): json}},
		{"a name two branches declare, a file in one and a map in the other",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: object, additionalProperties: {type: string}}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): json}},
		{"a name two branches declare, its entry applied to each",
			"{oneOf: [" + fileForm + ", {type: object, properties: {file: {type: array, items: {type: string}}}}]}",
			"{file: {contentType: image/png, headers: {X-A: {schema: {type: string}}}}}",
			map[ir.PropertyID]ir.PartEncoding{
				at("oneOf/0/properties/file"): {ContentTypes: []string{"image/png"}, Headers: xa, HasFilename: true},
				at("oneOf/1/properties/file"): {
					ContentTypes: []string{"image/png"}, Headers: xa, RepeatsPerArrayItem: true, HasFilename: true, Inferred: "binary-inference",
				},
			}},
		{"a name two branches declare, untyped in one and a string in the other",
			"{oneOf: [{type: object, properties: {file: {description: bytes}}}, {type: object, properties: {file: {type: string}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/file"): octetFile, at("oneOf/1/properties/file"): url}},
		{"a name two branches declare, encoded in one and not in the other",
			"{oneOf: [{type: object, properties: {b: {type: string, contentEncoding: base64}}}, {type: object, properties: {b: {type: string}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/b"): octet, at("oneOf/1/properties/b"): url}},
		{"a name two branches declare, a constant list in one and a constant string in the other",
			"{oneOf: [{type: object, properties: {t: {type: array, const: [a]}}}, {type: object, properties: {t: {type: string, const: x}}}]}", "{}",
			map[ir.PropertyID]ir.PartEncoding{at("oneOf/0/properties/t"): {RepeatsPerArrayItem: true}, at("oneOf/1/properties/t"): url}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, formDoc("", multipartForm, tc.schema, tc.encoding, comps))
			openapitest.RequireNoErrorDiags(t, diags)
			content := formContent(t, svc, false)
			want := maps.Clone(tc.want)
			for id, pe := range want {
				if partEncodingIsEmpty(pe) {
					delete(want, id)
				}
			}
			assert.Equal(t, want, content.Encoding)
			assert.Empty(t, keptEncodingNames(content.Unmodeled), "no entry is kept whole")
			assert.Empty(t, diagPointersUnder(diags, mfd+"/encoding/"), "and none draws a finding")
		})
	}
}

// TestPartEncodings_AUnionBodyKeysEachVariantInEitherOrder holds a part two
// variants declare apart to an entry under each, read off its own declaration,
// with the diagnostics, whichever order the union lists them in: keying one
// variant's declaration alone would key whichever came first.
func TestPartEncodings_AUnionBodyKeysEachVariantInEitherOrder(t *testing.T) {
	t.Parallel()
	const comps = "components:\n  schemas:\n" +
		"    A: {type: object, properties: {file: {description: any bytes}, tags: {type: string}}}\n" +
		"    B: {type: object, properties: {file: {type: string}, tags: {type: array, items: {type: string}}}}\n"
	compile := func(t *testing.T, body string) (ir.Content, []ir.Diagnostic) {
		t.Helper()
		_, svc, diags := compileService(t, formDoc("", multipartForm, body, "{tags: {headers: {X-A: {schema: {type: string}}}}}", comps))
		openapitest.RequireNoErrorDiags(t, diags)
		return formContent(t, svc, false), diags
	}
	forward, forwardDiags := compile(t, "{oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}")
	reversed, reversedDiags := compile(t, "{oneOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/A'}]}")
	encodings := func(content ir.Content) map[ir.PropertyID][3]any {
		out := map[ir.PropertyID][3]any{}
		for id, pe := range content.Encoding {
			out[id] = [3]any{pe.ContentTypes, pe.RepeatsPerArrayItem, pe.HasFilename}
		}
		return out
	}
	text, octet := []string{"text/plain"}, []string{"application/octet-stream"}
	assert.Equal(t, map[ir.PropertyID][3]any{
		"property/openapi/components/schemas/A/properties/file": {octet, false, true},
		"property/openapi/components/schemas/A/properties/tags": {text, false, false},
		"property/openapi/components/schemas/B/properties/file": {text, false, false},
		"property/openapi/components/schemas/B/properties/tags": {text, true, false},
	}, encodings(forward))
	assert.Empty(t, cmp.Diff(forward.Encoding, reversed.Encoding), "the variants' order changes no entry (-forward +reversed)")
	assert.Empty(t, cmp.Diff(forwardDiags, reversedDiags), "nor any diagnostic (-forward +reversed)")
}

// TestPartEncodings_AnUnreadNarrowingIsReported holds a body composing two
// unions beside each other, a model whose shapes ir.NarrowedShapes does not
// list, to one warning at its schema, and the entry of a part only a union's
// variant declares to being kept whole, as one the body's type holds no
// property for is.
func TestPartEncodings_AnUnreadNarrowingIsReported(t *testing.T) {
	t.Parallel()
	const comps = "components:\n  schemas:\n" +
		"    U: {oneOf: [{type: object, properties: {file: {type: string, format: binary}}}, {type: object, properties: {url: {type: string}}}]}\n" +
		"    V: {oneOf: [{type: object, properties: {id: {type: integer}}}, {type: object, properties: {name: {type: string}}}]}\n"
	mfd := requestMedia(multipartForm)
	_, svc, diags := compileService(t, formDoc("", multipartForm,
		"{allOf: [{$ref: '#/components/schemas/U'}, {$ref: '#/components/schemas/V'}, {type: object, properties: {note: {type: string}}}]}",
		"{file: "+pngSource+"}", comps))
	openapitest.RequireNoErrorDiags(t, diags)
	content := formContent(t, svc, false)
	assert.Equal(t, []ir.PropertyID{ir.PropertyID("property/openapi" + mfd + "/schema/allOf/2/properties/note")}, slices.Collect(maps.Keys(content.Encoding)),
		"the model's own part is keyed")
	assert.Equal(t, []string{"file"}, keptEncodingNames(content.Unmodeled))
	var warned []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct && diagnostic.Severity == ir.SeverityWarning {
			warned = append(warned, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
		}
	}
	require.Len(t, warned, 1)
	assert.Contains(t, warned[0], mfd+"/schema: ")
	assert.Contains(t, warned[0], "narrows a union whose shapes are not read (several)")
}

// partEncodingIsEmpty reports whether pe states nothing, which the lowering
// leaves out of Content.Encoding: a row expecting it states that the part
// keys nothing.
func partEncodingIsEmpty(pe ir.PartEncoding) bool {
	return len(pe.ContentTypes) == 0 && !pe.RepeatsPerArrayItem && !pe.HasFilename
}

// TestPartEncodings_ANestedKeyNamingNoPropertyIsWarnedOf holds each key of the
// nested encoding a 3.2 Encoding Object writes to the properties of the value
// it applies to: a key no property names draws the warning at its own entry,
// the items of an array part are that value, and a catch-all beside them
// leaves every key undecided, so none is warned of.
func TestPartEncodings_ANestedKeyNamingNoPropertyIsWarnedOf(t *testing.T) {
	t.Parallel()
	mfd := requestMedia(multipartForm)
	for _, tc := range []struct {
		name, part string
		warned     []string
	}{
		{"an object part", "{type: object, properties: {a: {type: string}}}", []string{"ghost"}},
		{"an array part", "{type: array, items: {type: object, properties: {a: {type: string}}}}", []string{"ghost"}},
		{"a part with a catch-all", "{type: object, properties: {a: {type: string}}, additionalProperties: true}", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, diags := compileService(t, formDoc("3.2.0", multipartForm, "{type: object, properties: {meta: "+tc.part+"}}",
				"{meta: {contentType: multipart/mixed, encoding: {a: {contentType: text/plain}, ghost: {}}}}", ""))
			openapitest.RequireNoErrorDiags(t, diags)
			var got []string
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.UnknownEncodingKey {
					got = append(got, string(diagnostic.Provenance.Pointer))
					assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
					assert.Contains(t, diagnostic.Message, "names no property the part's schema declares")
				}
			}
			want := make([]string, 0, len(tc.warned))
			for _, key := range tc.warned {
				want = append(want, mfd+"/encoding/meta/encoding/"+key)
			}
			assert.ElementsMatch(t, want, got)
		})
	}
}

// TestPartEncodings_AnUnkeyedEntryLowersNothingItDeclares holds an entry kept
// whole to being one record, with the lowering's findings at the entry: its
// header schema registers no type, and its extension and nested encoding draw
// no record of their own, which the same entry under a part's name does draw.
// Its unknown key is the rule table's to report, once, as any object's is.
func TestPartEncodings_AnUnkeyedEntryLowersNothingItDeclares(t *testing.T) {
	t.Parallel()
	const entry = "{contentType: image/png, headers: {X-A: {schema: {type: object, properties: {k: {type: string}}}}}, " +
		"x-k: 1, bogus: 2, encoding: {inner: {contentType: text/plain}}}"
	const written = `{"bogus":2,"contentType":"image/png","encoding":{"inner":{"contentType":"text/plain"}},` +
		`"headers":{"X-A":{"schema":{"properties":{"k":{"type":"string"}},"type":"object"}}},"x-k":1}`
	media := requestMedia(multipartForm)
	compileEntry := func(t *testing.T, name string) (*ir.Document, ir.Content, []ir.Diagnostic) {
		t.Helper()
		doc, svc, diags := compileService(t, formDoc("3.2.0", multipartForm,
			"{type: object, properties: {a: {type: string}}}", "{"+name+": "+entry+"}", ""))
		openapitest.RequireNoErrorDiags(t, diags)
		return doc, formContent(t, svc, false), diags
	}
	typesUnder := func(doc *ir.Document, name string) []ir.TypeID {
		var out []ir.TypeID
		for id, typeDef := range doc.Types {
			if strings.HasPrefix(string(typeDef.Common().Provenance.Pointer), media+"/encoding/"+name+"/") {
				out = append(out, id)
			}
		}
		return out
	}

	walked, walkedContent, walkedDiags := compileEntry(t, "a")
	require.NotEmpty(t, typesUnder(walked, "a"), "a part's header schema registers a type, so the scan below can see one")
	require.True(t, openapitest.HasDiag(walkedDiags, diag.UnknownObjectKey), "a part's unknown key is reported")
	require.Contains(t, walkedContent.Unmodeled, "openapi:encoding/a/x-k", "a part's extension has a record of its own")
	require.Contains(t, walkedContent.Unmodeled, "openapi:encoding/a/encoding", "a part's nested encoding has a record of its own")

	doc, content, diags := compileEntry(t, "ghost")
	assert.Empty(t, typesUnder(doc, "ghost"), "no type is registered for the header schema of an entry kept whole")
	assert.Equal(t, []string{"ghost"}, keptEncodingNames(content.Unmodeled), "one record, and none for what the entry declares")
	assert.JSONEq(t, written, string(content.Unmodeled["openapi:encoding/ghost"].Value))
	ghost := jsontext.Pointer(media + "/encoding/ghost")
	assert.Equal(t, []jsontext.Pointer{ghost + "/bogus"},
		openapitest.PointersOf(diags, diag.UnknownObjectKey), "the rule table judges the entry's unknown key, once, at the key")
	assert.ElementsMatch(t, []jsontext.Pointer{ghost, ghost, ghost + "/bogus"}, diagPointersUnder(diags, media+"/encoding/"),
		"the info keeping the entry, the warning that it names no property, and the table's one for its key")
}

// TestPartEncodings_AnEncodingOutsideAFormIsKeptWhole holds each entry of an
// encoding written under a media type that is neither multipart nor form, a
// file body's or not, to being kept whole at openapi:encoding/<key> as
// out_of_scope, with one info at the entry beside load's warning at the field,
// and no warning that the key names nothing: the field has no effect there,
// whatever it names.
func TestPartEncodings_AnEncodingOutsideAFormIsKeptWhole(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, mt, schema string }{
		{"a JSON body", "application/json", "{type: object, properties: {file: {type: string}}}"},
		{"a file body", "application/octet-stream", "{type: string, format: binary}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, svc, diags := compileService(t, formDoc("", tc.mt, tc.schema, "{file: "+pngSource+", x: {}}", ""))
			content := formContent(t, svc, false)
			assert.Empty(t, content.Encoding)
			assert.Equal(t, []string{"file", "x"}, keptEncodingNames(content.Unmodeled), "each entry is kept whole")
			media := requestMedia(tc.mt)
			for _, name := range []string{"file", "x"} {
				at := media + "/encoding/" + name
				assert.Equal(t, ir.ReasonOutOfScope, content.Unmodeled["openapi:encoding/"+name].Reason)
				assert.Equal(t, fmt.Sprintf("encoding entry %q belongs to a media type that is neither multipart nor form, "+
					"where it has no effect, so Content.Encoding has no key for it; kept verbatim under Unmodeled", name),
					openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at))
			}
			assert.Equal(t, []jsontext.Pointer{jsontext.Pointer(media + "/encoding/file"), jsontext.Pointer(media + "/encoding/x")},
				diagPointersUnder(diags, media+"/encoding/"), "an info per entry, and no warning that a key names nothing")
			openapitest.AssertHasCode(t, diags, "openapi/validation/validation-no-effect", ir.SeverityWarning)
		})
	}
}

// diagPointersUnder returns the pointer of each of diags beneath prefix, in order.
func diagPointersUnder(diags []ir.Diagnostic, prefix string) []jsontext.Pointer {
	var out []jsontext.Pointer
	for _, diagnostic := range diags {
		if strings.HasPrefix(string(diagnostic.Provenance.Pointer), prefix) {
			out = append(out, diagnostic.Provenance.Pointer)
		}
	}
	return out
}

// TestPartEncodings_AnUnkeyedEntryThatIsNoObjectAddsNothingToLoadsError holds
// an entry whose value is not a mapping, null, a scalar or a list, to the one
// error load reports for it, under a key naming no part and under a part's name
// alike: the lowering adds no record and no second finding.
func TestPartEncodings_AnUnkeyedEntryThatIsNoObjectAddsNothingToLoadsError(t *testing.T) {
	t.Parallel()
	const mismatch = "openapi/validation/validation-type-mismatch"
	media := requestMedia(multipartForm)
	cases := []struct {
		name     string
		encoding string
		// reported names the entry load reports for key: the one written, or for
		// an alias the least place mounting it, since load reads a node once.
		reported func(key string) string
	}{
		{"null", "{%s: null}", func(key string) string { return key }},
		{"a number", "{%s: 5}", func(key string) string { return key }},
		{"a string", "{%s: hello}", func(key string) string { return key }},
		{"a list", "{%s: [a]}", func(key string) string { return key }},
		{"an alias of null", "{anchor: &n null, %s: *n}", func(key string) string { return min(key, "anchor") }},
	}
	for _, tc := range cases {
		for _, key := range []string{"ghost", "a"} {
			t.Run(tc.name+" under "+key, func(t *testing.T) {
				t.Parallel()
				_, svc, diags := compileService(t, formDoc("", multipartForm,
					"{type: object, properties: {a: {type: string}}}", fmt.Sprintf(tc.encoding, key), ""))
				want := []jsontext.Pointer{jsontext.Pointer(media + "/encoding/" + tc.reported(key))}
				var got []jsontext.Pointer
				for _, diagnostic := range diags {
					if diagnostic.Severity == ir.SeverityError {
						assert.Equal(t, mismatch, diagnostic.Code, "the only error is load's")
						got = append(got, diagnostic.Provenance.Pointer)
					}
				}
				assert.Equal(t, want, got, "one error for the entry that is no object")
				assert.Empty(t, diagPointersUnder(slices.DeleteFunc(slices.Clone(diags),
					func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == mismatch }), media+"/encoding/"),
					"the lowering adds no finding of its own")
				assert.Empty(t, keptEncodingNames(formContent(t, svc, false).Unmodeled), "nothing is kept")
			})
		}
	}
}

// TestPartEncodings_AnEntryThatCannotBeKeptIsReportedNotAnnounced writes an
// entry naming no part holding .nan, which cannot be rendered as JSON. The
// construct is reported as reaching the IR in no form, and no info claims it
// was kept.
func TestPartEncodings_AnEntryThatCannotBeKeptIsReportedNotAnnounced(t *testing.T) {
	t.Parallel()
	media := requestMedia(multipartForm)
	at := media + "/encoding/ghost"
	_, svc, diags := compileService(t, formDoc("", multipartForm,
		"{type: object, properties: {a: {type: string}}}", "{ghost: {contentType: image/png, bogus: .nan}}", ""))
	assert.Empty(t, keptEncodingNames(formContent(t, svc, false).Unmodeled), "nothing was written")
	openapitest.AssertHasCode(t, diags, diag.UnpreservableConstruct, ir.SeverityError)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, at), "reported at the entry")
	assert.Empty(t, openapitest.MessagesSayingKept(diags), "no announcement says the entry was kept")
}

// TestPartEncodings_AContentTypeWrittenTakesNoDefault holds a part whose entry
// writes a contentType naming no media type, which load reports, to no
// default content type: the entry wrote one, and a default would read as a
// valid value naming a malformed one.
func TestPartEncodings_AContentTypeWrittenTakesNoDefault(t *testing.T) {
	t.Parallel()
	_, svc, diags := compileService(t, formDoc("", multipartForm,
		"{type: object, properties: {a: {type: string}}}", `{a: {contentType: "", headers: {X-A: {schema: {type: string}}}}}`, ""))
	openapitest.AssertHasCode(t, diags, "openapi/validation/validation-empty-value", ir.SeverityError)
	pe, ok := formContent(t, svc, false).Encoding[partProperty(requestMedia(multipartForm), "a")]
	require.True(t, ok, "the part keeps its header")
	assert.Empty(t, pe.ContentTypes)
}

// TestPartEncodings_AnEntryKeptAtSettlementThatCannotBeKeptKeepsItsRecords
// holds an entry for a part no property holds, which cannot be kept whole
// since it holds .nan, to the records its lowering kept of it, its
// extension among them, and to the refusal alone, with no announcement that
// it was kept whole.
func TestPartEncodings_AnEntryKeptAtSettlementThatCannotBeKeptKeepsItsRecords(t *testing.T) {
	t.Parallel()
	media := requestMedia(multipartForm)
	_, svc, diags := compileService(t, formDoc("", multipartForm,
		"{const: x, properties: {file: {type: string}}}", "{file: {x-k: 1, contentType: image/png, bogus: .nan}}", ""))
	content := formContent(t, svc, false)
	assert.Empty(t, content.Encoding)
	assert.Equal(t, []string{"file/x-k"}, keptEncodingNames(content.Unmodeled), "the entry's own records remain")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, media+"/encoding/file"), "the refusal, at the entry")
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, media+"/encoding/file"),
		"no announcement says the entry was kept whole")
}

// TestPartEncodings_AUnionPastItsBoundIsReported holds a body whose type nests
// more unions than the keying reads to a warning at the body schema, its
// parts the first unions declare keyed, and those past them keying nothing.
func TestPartEncodings_AUnionPastItsBoundIsReported(t *testing.T) {
	t.Parallel()
	branches := make([]string, 0, operation.MaxPartUnions+6)
	for i := range operation.MaxPartUnions + 6 {
		branches = append(branches, fmt.Sprintf("{oneOf: [{type: object, properties: {p%d: {type: string}}}, {type: string}]}", i))
	}
	_, svc, diags := compileService(t, formDoc("", multipartForm, "{oneOf: ["+strings.Join(branches, ", ")+"]}", "{}", ""))
	openapitest.RequireNoErrorDiags(t, diags)
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, requestMedia(multipartForm)+"/schema")
	assert.Equal(t, fmt.Sprintf("form body's type nests past %d unions, so a part only a union below them declares "+
		"has no Content.Encoding key", operation.MaxPartUnions), message)
	enc := formContent(t, svc, false).Encoding
	assert.NotEmpty(t, enc, "the parts of the unions read are keyed")
	assert.Less(t, len(enc), operation.MaxPartUnions+6, "and those past them are not")
}

// TestPartEncodings_KeptEntriesDoNotDependOnDeclarationOrder compiles one form
// content with its encoding entries in two orders, one document with its two
// paths in two orders, each writing an entry of the same name, and one whose
// bodies are components a union keys or no property holds, declared before and
// after their uses. The Contents come out equal, the entries kept whole included.
func TestPartEncodings_KeptEntriesDoNotDependOnDeclarationOrder(t *testing.T) {
	t.Parallel()
	contents := func(t *testing.T, src string) map[string]ir.Content {
		t.Helper()
		doc, diags := parseFull(t, src)
		openapitest.RequireNoErrorDiags(t, diags)
		out := map[string]ir.Content{}
		for _, operationGroup := range doc.Services[0].Groups {
			for _, irOperation := range operationGroup.Operations {
				out[string(irOperation.ID)] = irOperation.Request.Contents[0]
			}
		}
		return out
	}
	schemaSrc := "{type: object, properties: {a: {type: string}}}"
	t.Run("entries", func(t *testing.T) {
		t.Parallel()
		forward := contents(t, formDoc("", multipartForm, schemaSrc,
			"{one: "+pngSource+", a: {contentType: text/plain}, two: {style: form}, three: {}}", ""))
		reversed := contents(t, formDoc("", multipartForm, schemaSrc,
			"{three: {}, two: {style: form}, a: {contentType: text/plain}, one: "+pngSource+"}", ""))
		require.Len(t, forward, 1)
		assert.Equal(t, []string{"one", "three", "two"}, keptEncodingNames(forward["operation/openapi/paths/~1u/post"].Unmodeled))
		assert.Empty(t, cmp.Diff(forward, reversed), "the order of the entries changes nothing (-forward +reversed)")
	})
	t.Run("paths", func(t *testing.T) {
		t.Parallel()
		path := func(name string) string {
			return "  /" + name + `:
    post:
      operationId: ` + name + `
      requestBody:
        content:
          multipart/form-data:
            schema: ` + schemaSrc + `
            encoding: {ghost: ` + pngSource + `}
      responses: {"200": {description: ok}}
`
		}
		forward := contents(t, openapitest.PathsSpec(path("p")+path("q")))
		reversed := contents(t, openapitest.PathsSpec(path("q")+path("p")))
		require.Len(t, forward, 2)
		assert.Empty(t, cmp.Diff(forward, reversed), "the order of the paths changes nothing (-forward +reversed)")
	})
	t.Run("components", func(t *testing.T) {
		t.Parallel()
		const paths = `paths:
  /u:
    post:
      operationId: up
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/U'}
            encoding: {doc: {contentType: image/png, x-k: 1}, meta: {x-k: 2}}
      responses: {"200": {description: ok}}
  /v:
    post:
      operationId: vp
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/C'}
            encoding: {file: {contentType: image/png, x-k: 3}}
      responses: {"200": {description: ok}}
`
		u := "    U: {oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}\n"
		a := "    A: {type: object, properties: {doc: {type: string, format: binary}, meta: {type: object}}}\n"
		b := "    B: {type: object, properties: {doc: {type: array, items: {type: string, format: binary}}}}\n"
		c := "    C: {const: x, properties: {file: {type: string}}}\n"
		head := "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\n"
		forward := contents(t, head+paths+"components:\n  schemas:\n"+u+a+b+c)
		reversed := contents(t, head+"components:\n  schemas:\n"+c+b+a+u+paths)
		require.Len(t, forward, 2)
		assert.Len(t, forward["operation/openapi/paths/~1u/post"].Encoding, 3, "doc is keyed under each variant, and meta")
		assert.Equal(t, []string{"file"}, keptEncodingNames(forward["operation/openapi/paths/~1v/post"].Unmodeled))
		assert.Empty(t, cmp.Diff(forward, reversed),
			"whether a component lowers before its use changes nothing it settles (-forward +reversed)")
	})
}

// TestPartEncodings_AKeptEntryNeverTakesAPartsRecord writes an entry whose key
// reads like a part's name, a slash and one of that part's keywords, beside the
// part. The key is escaped, so the part's extension and the entry each keep a
// record.
func TestPartEncodings_AKeptEntryNeverTakesAPartsRecord(t *testing.T) {
	t.Parallel()
	_, svc, diags := compileService(t, formDoc("", multipartForm, "{type: object, properties: {a: {type: string}}}",
		"{a: {contentType: text/plain, x-k: 1}, a/x-k: "+pngSource+"}", ""))
	openapitest.RequireNoErrorDiags(t, diags)
	got := map[string]string{}
	for key, rec := range formContent(t, svc, false).Unmodeled {
		got[key] = string(rec.Value)
	}
	assert.Equal(t, map[string]string{
		"openapi:encoding/a/x-k":  "1",
		"openapi:encoding/a~1x-k": pngEntry,
	}, got, "the part's extension and the entry kept whole each keep a record")
}

// TestPartEncodings_AnEntryNamingNoPartIsKeptWholeInCallbacksAndWebhooks holds
// the operations a callback and a webhook declare, which lower their request
// bodies as a path's operations do, to the one outcome: the entry is kept whole
// with one info at it.
func TestPartEncodings_AnEntryNamingNoPartIsKeptWholeInCallbacksAndWebhooks(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /u:
    post:
      operationId: up
      callbacks:
        done:
          '{$request.body#/url}':
            post:
              operationId: callback
              requestBody:
                content:
                  multipart/form-data:
                    schema: {type: object, properties: {a: {type: string}}}
                    encoding: {ghost: `+pngSource+`}
              responses: {"200": {description: ok}}
      responses: {"204": {description: ok}}
webhooks:
  hook:
    post:
      operationId: webhook
      requestBody:
        content:
          multipart/form-data:
            schema: {type: object, properties: {a: {type: string}}}
            encoding: {ghost: `+pngSource+`}
      responses: {"200": {description: ok}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	cases := []struct{ operation, media string }{
		{"callback", "/paths/~1u/post/callbacks/done/{$request.body#~1url}/post/requestBody/content/multipart~1form-data"},
		{"webhook", "/webhooks/hook/post/requestBody/content/multipart~1form-data"},
	}
	for _, tc := range cases {
		content := openapitest.FindOperation(t, doc, tc.operation).Request.Contents[0]
		assert.Equal(t, []string{"ghost"}, keptEncodingNames(content.Unmodeled), tc.operation)
		assert.Equal(t, unkeyedMessage("ghost"), openapitest.DiagMessageAt(t, diags,
			diag.DegradedConstruct, ir.SeverityInfo, tc.media+"/encoding/ghost"), tc.operation)
	}
}

// TestPartEncodings_AKeptEntryIsPlacedInTheDocumentDeclaringIt holds an entry
// kept whole, of a file body and of a form body, each behind a 3.2 media type
// $ref into another document, to that document: its record, its info and the
// warning that its key names no property name the other document and the
// entry's pointer there, not the $ref's.
func TestPartEncodings_AKeptEntryIsPlacedInTheDocumentDeclaringIt(t *testing.T) {
	t.Parallel()
	const other = `openapi: 3.2.0
info: {title: O, version: "1"}
paths: {}
components:
  mediaTypes:
    Bin:
      schema: {type: string, format: binary}
      encoding: {file: ` + pngSource + `}
    Form:
      schema: {type: object, properties: {a: {type: string}}}
      encoding: {ghost: ` + pngSource + `}
`
	use := func(operationName, name string) string {
		return "  /" + operationName + `:
    post:
      operationId: ` + operationName + `
      requestBody:
        content:
          multipart/form-data: {$ref: 'other.yaml#/components/mediaTypes/` + name + `'}
      responses: {"204": {description: ok}}
`
	}
	doc, diags := compileMediaTypeUses(t, other, use("bin", "Bin")+use("form", "Form"), true)
	openapitest.RequireNoErrorDiags(t, diags)
	documentOf := func(source int) string {
		if source < 0 || source >= len(doc.Sources) {
			return fmt.Sprintf("no document (%d)", source)
		}
		return filepath.Base(doc.Sources[source].Path)
	}
	cases := []struct{ operation, name, at, message string }{
		{"bin", "file", "/components/mediaTypes/Bin/encoding/file", unkeyedFileMessage("file")},
		{"form", "ghost", "/components/mediaTypes/Form/encoding/ghost", unkeyedMessage("ghost")},
	}
	for _, tc := range cases {
		content := openapitest.FindOperation(t, doc, tc.operation).Request.Contents[0]
		rec, ok := content.Unmodeled["openapi:encoding/"+tc.name]
		if !assert.True(t, ok, "%s: kept; got %v", tc.operation, keptEncodingNames(content.Unmodeled)) {
			continue
		}
		assert.Equal(t, "other.yaml "+tc.at, documentOf(rec.Provenance.Source)+" "+string(rec.Provenance.Pointer),
			"%s: the record is placed where the entry is written", tc.operation)
		var found []string
		for _, diagnostic := range diags {
			if string(diagnostic.Provenance.Pointer) == tc.at {
				found = append(found, documentOf(diagnostic.Provenance.Source)+": "+diagnostic.Message)
			}
		}
		assert.Equal(t, []string{"other.yaml: " + tc.message, "other.yaml: " + unknownKeyMessage(tc.name)}, found,
			"%s: one info and one warning, in the document writing the entry", tc.operation)
	}
}

// TestPartEncodings_KeptWholeAtSettlementDiscardsHeaderTypesAndUnmodeled pins
// that when partKeys.Settle keeps an encoding entry whole instead of keying it
// on Content.Encoding, any lowered header schema type and Unmodeled provenance
// dropped with the entry is recorded for post-settlement pruning.
func TestPartEncodings_KeptWholeAtSettlementDiscardsHeaderTypesAndUnmodeled(t *testing.T) {
	t.Parallel()
	_, svc, diags := compileService(t, formDoc("", multipartForm,
		"{type: string, properties: {part: {type: string}}}",
		"{part: {headers: {X-Meta: {x-note: 1, schema: {type: object, properties: {k: {type: string}}}}}}}", ""))
	openapitest.RequireNoErrorDiags(t, diags)
	content := formContent(t, svc, false)
	assert.Empty(t, content.Encoding)
	assert.Contains(t, content.Unmodeled, "openapi:encoding/part")
}
