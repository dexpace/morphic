// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func TestParams_LocationsAndSerializationDefaults(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - {name: id, in: path, required: true, schema: {type: string, format: uuid}}
        - {name: limit, in: query, schema: {type: integer, format: int32, default: 20}}
        - {name: filter, in: query, style: deepObject, explode: true, schema: {type: object, properties: {kind: {type: string}}}}
        - {name: X-Trace, in: header, schema: {type: string}}
        - {name: session, in: cookie, schema: {type: string}}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Params, 5)
	require.Len(t, operation.Bindings.HTTP, 1)
	bindings := openapitest.IndexBy(operation.Bindings.HTTP[0].ParamBindings, func(b ir.HTTPParamBinding) string { return b.WireName })
	require.Len(t, bindings, 5, "every logical param bound exactly once")

	id := bindings["id"]
	assert.Equal(t, ir.HTTPLocationPath, id.Location)
	assert.Equal(t, "simple", id.Style) // the location's OpenAPI default, filled
	assert.Nil(t, id.Explode, "the parameter writes no explode")

	limit := bindings["limit"]
	assert.Equal(t, ir.HTTPLocationQuery, limit.Location)
	assert.Equal(t, "form", limit.Style)
	assert.Nil(t, limit.Explode, "the parameter writes no explode")

	assert.Equal(t, "deepObject", bindings["filter"].Style)
	assert.Equal(t, ir.HTTPLocationHeader, bindings["X-Trace"].Location)
	assert.Equal(t, ir.HTTPLocationCookie, bindings["session"].Location)

	params := openapitest.IndexBy(operation.Params, func(parameter ir.Parameter) string { return parameter.Name.Source })
	assert.True(t, params["id"].Required, "path params are always required")
	require.NotNil(t, params["limit"].Default)
	assert.Equal(t, ir.DecimalLiteral("20"), params["limit"].Default.Number)
}

func TestParams_ContentStyleParameter(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /search:
    get:
      operationId: search
      parameters:
        - name: filter
          in: query
          content:
            application/json:
              schema: {type: object, properties: {kind: {type: string}}}
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
	binding := operation.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, "filter", binding.WireName)
	assert.Equal(t, "application/json", binding.ContentType,
		"content-style param records its media type on the binding")
	require.Len(t, operation.Params, 1)
	assert.NotEmpty(t, operation.Params[0].Type.Target, "content-style param schema is lowered")
}

func TestParams_UnconvertibleExampleDiagnosed(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /items:
    get:
      operationId: getItem
      parameters:
        - name: q
          in: query
          schema: {type: string}
          example: !foo bar
      responses: {"200": {description: ok}}
`)
	_, svc, diags := compileService(t, spec)
	operation := openapitest.FirstOperation(t, svc)
	require.Len(t, operation.Params, 1)
	assert.Empty(t, operation.Params[0].Examples, "the unconvertible example is skipped, not appended")
	require.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning))
	diagnostic, ok := openapitest.FirstDegradedWarning(diags)
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/paths/~1items/get/parameters/0/example"), diagnostic.Provenance.Pointer)
	assert.Contains(t, diagnostic.Message, "example:")
}

const paramSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /search/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    get:
      operationId: search
      parameters:
        - name: q
          in: query
          deprecated: true
          schema: {type: string, minLength: 1}
          examples:
            one: {value: hello}
        - name: filter
          in: query
          style: deepObject
          explode: true
          schema: {type: object}
          x-note: filtery
        - {name: X-Tok, in: header, schema: {type: string}}
        - {name: sid, in: cookie, schema: {type: string}}
        - name: complex
          in: query
          content:
            application/json:
              schema: {type: object, properties: {a: {type: string}}}
        - name: bad
          in: query
          schema: {type: number, default: .inf, minimum: .inf}
        - {name: bare, in: query}
      responses:
        "200": {description: ok}
`

func TestParams_AllLocationsAndStyles(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, paramSpec)
	operation := openapitest.FindOperation(t, doc, "search")
	byName := openapitest.IndexBy(operation.Bindings.HTTP[0].ParamBindings, func(b ir.HTTPParamBinding) string { return b.WireName })
	assert.Equal(t, ir.HTTPLocationPath, byName["id"].Location)
	assert.Equal(t, ir.HTTPLocationQuery, byName["q"].Location)
	assert.Equal(t, ir.HTTPLocationHeader, byName["X-Tok"].Location)
	assert.Equal(t, ir.HTTPLocationCookie, byName["sid"].Location)
	assert.Equal(t, "deepObject", byName["filter"].Style)
	assert.Equal(t, "application/json", byName["complex"].ContentType)

	logical := openapitest.IndexBy(operation.Params, func(parameter ir.Parameter) string { return parameter.Name.Source })
	assert.True(t, logical["id"].Required, "path param always required")
	require.NotNil(t, logical["q"].Deprecation)
	assert.NotEmpty(t, logical["q"].Examples)
	assert.NotEmpty(t, logical["filter"].Unmodeled)
	require.NotNil(t, logical["q"].Constraints)

	assert.Positive(t, openapitest.CountDiagsAt(diags, diag.UnloweredConstruct, ir.SeverityWarning), "malformed param default warns")
	assert.Nil(t, logical["bad"].Default, "and is dropped with its warning, not kept as a zero value")
	assert.True(t, openapitest.HasDiag(diags, diag.InvalidNumericLiteral), "malformed param constraint warns")
}

const componentParamRefSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    get:
      operationId: getA
      parameters:
        - {$ref: '#/components/parameters/Page'}
      responses: {"200": {description: ok}}
  /b:
    get:
      operationId: getB
      parameters:
        - {$ref: '#/components/parameters/Page'}
      responses: {"200": {description: ok}}
components:
  parameters:
    Page: {name: page, in: query, schema: {type: string, enum: [a, b]}}
`

// TestParams_ComponentRefSharedAcrossOperationsInternsOnce is the fix's core
// scenario for a referenced parameter component (issue #107): two operations
// $ref'ing one #/components/parameters/Page must intern its schema once, at
// the component's own declaration pointer, rather than once per fabricated
// use-site position.
func TestParams_ComponentRefSharedAcrossOperationsInternsOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, componentParamRefSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	getA := openapitest.FindOperation(t, doc, "getA")
	getB := openapitest.FindOperation(t, doc, "getB")
	require.Len(t, getA.Params, 1)
	require.Len(t, getB.Params, 1)

	wantID := ir.TypeID("type/anonymous/components/parameters/Page/schema")
	assert.Equal(t, wantID, getA.Params[0].Type.Target)
	assert.Equal(t, wantID, getB.Params[0].Type.Target, "both operations resolve the same shared schema")
	_, ok := doc.Types[wantID]
	require.True(t, ok, "the shared schema is registered under the component's own pointer")

	_, fabricatedA := doc.Types[ir.TypeID("type/anonymous/paths/~1a/get/parameters/0/schema")]
	_, fabricatedB := doc.Types[ir.TypeID("type/anonymous/paths/~1b/get/parameters/0/schema")]
	assert.False(t, fabricatedA, "no fabricated per-operation ID for /a")
	assert.False(t, fabricatedB, "no fabricated per-operation ID for /b")
}

const paramProvenanceSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /pets/{petId}:
    parameters:
      - {name: petId, in: path, required: true, schema: {type: string}}
    get:
      operationId: getPet
      parameters:
        - {name: fields, in: query, schema: {type: string}}
        - {$ref: '#/components/parameters/Page'}
      responses: {"200": {description: ok}}
    delete:
      operationId: deletePet
      responses: {"200": {description: ok}}
components:
  parameters:
    Page: {name: page, in: query, schema: {type: integer}}
`

// TestParams_ProvenanceIsTheDeclaringPosition pins where a parameter says it
// came from (GitHub #423). The three positions a parameter can be written at
// each answer differently, and the merge is why: an operation's own entry sits
// under that operation, a $ref'd one under the component it names, and a
// path-item one under the path item — the last shared by every operation on the
// path. Only the inline entries tell an inherited parameter from a declared
// one: a $ref'd entry lands on its component from either mount, and the mount
// site is not recorded.
func TestParams_ProvenanceIsTheDeclaringPosition(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, paramProvenanceSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	getPet := openapitest.FindOperation(t, doc, "getPet")
	deletePet := openapitest.FindOperation(t, doc, "deletePet")
	byName := openapitest.IndexBy(getPet.Params, func(parameter ir.Parameter) string { return parameter.Name.Source })
	require.Len(t, byName, 3, "two declared plus the inherited path-item one")

	assert.Equal(t, jsontext.Pointer("/paths/~1pets~1{petId}/get/parameters/0"), byName["fields"].Provenance.Pointer,
		"an operation's own entry is declared under that operation")
	assert.Equal(t, jsontext.Pointer("/components/parameters/Page"), byName["page"].Provenance.Pointer,
		"a $ref'd entry is declared at the component it names, not at the use site")

	const pathItem = "/paths/~1pets~1{petId}/parameters/0"
	assert.Equal(t, jsontext.Pointer(pathItem), byName["petId"].Provenance.Pointer,
		"an inherited entry keeps the path item's pointer rather than the operation it merged into")
	require.Len(t, deletePet.Params, 1)
	assert.Equal(t, jsontext.Pointer(pathItem), deletePet.Params[0].Provenance.Pointer,
		"and both operations on the path name the one declaration, not one pointer each")

	for name, parameter := range byName {
		assert.Equal(t, 0, parameter.Provenance.Source, "%s addresses the compiled source", name)
		assert.Empty(t, parameter.Provenance.Inferred, "%s is declared, not inferred", name)
	}
}

const componentContentParamRefSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a:
    get:
      operationId: getA
      parameters:
        - {$ref: '#/components/parameters/Filter'}
      responses: {"200": {description: ok}}
  /b:
    get:
      operationId: getB
      parameters:
        - {$ref: '#/components/parameters/Filter'}
      responses: {"200": {description: ok}}
components:
  parameters:
    Filter:
      name: filter
      in: query
      content:
        application/json:
          schema: {type: object, properties: {q: {type: string}}}
`

// TestParams_ContentStyleComponentRefInternsOnce covers fillParamType's other
// branch: a content-style parameter hoists under <param>/content/<mt>/schema
// rather than <param>/schema, so it needs its own guard that the base pointer
// is the component's declaration and not the referencing operation (issue #107).
func TestParams_ContentStyleComponentRefInternsOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, componentContentParamRefSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	getA := openapitest.FindOperation(t, doc, "getA")
	getB := openapitest.FindOperation(t, doc, "getB")
	require.Len(t, getA.Params, 1)
	require.Len(t, getB.Params, 1)

	wantID := ir.TypeID("type/anonymous/components/parameters/Filter/content/application~1json/schema")
	assert.Equal(t, wantID, getA.Params[0].Type.Target)
	assert.Equal(t, wantID, getB.Params[0].Type.Target, "both operations share the content parameter's schema")
	_, ok := doc.Types[wantID]
	require.True(t, ok, "the schema is registered under the component's own pointer")
	assert.Equal(t, "application/json", getA.Bindings.HTTP[0].ParamBindings[0].ContentType)
}

// TestParams_AllowEmptyValueLowers pins the last Parameter field to reach the
// binding. Style, explode, allowReserved and a content-style media type all
// reach ir.HTTPParamBinding; allowEmptyValue reached none of its fields, so a
// document declaring it lowered it only verbatim. Now it is the binding's
// AllowEmptyValue, false where the parameter declares false or nothing, which
// OpenAPI gives the same meaning, as it does allowReserved's.
func TestParams_AllowEmptyValueLowers(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - {name: on, in: query, allowEmptyValue: true, schema: {type: string}}
        - {name: off, in: query, allowEmptyValue: false, schema: {type: string}}
        - {name: silent, in: query, schema: {type: string}}
      responses: {"200": {description: ok}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FindOperation(t, doc, "getX")
	require.Len(t, operation.Bindings.HTTP, 1)
	byWire := openapitest.IndexBy(operation.Bindings.HTTP[0].ParamBindings, func(b ir.HTTPParamBinding) string { return b.WireName })

	assert.True(t, byWire["on"].AllowEmptyValue)
	assert.False(t, byWire["off"].AllowEmptyValue)
	assert.False(t, byWire["silent"].AllowEmptyValue)
	for _, parameter := range operation.Params {
		assert.NotContains(t, parameter.Unmodeled, "openapi:allowEmptyValue", "%s keeps nothing verbatim", parameter.Name.Source)
	}
	assert.False(t, openapitest.HasDiag(diags, diag.DegradedConstruct), "nothing is degraded: %+v", diags)
}

// TestParams_AllowEmptyValueUnderAStyleThatCannotWriteOneIsReported pins the
// rule OpenAPI states for a style whose empty value is n/a in its table:
// allowEmptyValue SHALL be ignored there. It still lowers as declared, and is
// reported where it is written, as an allowReserved with no effect is; a style
// that can write an empty value draws nothing.
func TestParams_AllowEmptyValueUnderAStyleThatCannotWriteOneIsReported(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - {name: d, in: query, style: deepObject, allowEmptyValue: true, schema: {type: object}}
        - {name: s, in: query, style: spaceDelimited, allowEmptyValue: true, schema: {type: array, items: {type: string}}}
        - {name: p, in: query, style: pipeDelimited, allowEmptyValue: true, schema: {type: array, items: {type: string}}}
        - {name: f, in: query, style: form, allowEmptyValue: true, schema: {type: string}}
        - {name: u, in: query, allowEmptyValue: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, []jsontext.Pointer{
		"/paths/~1x/get/parameters/0/allowEmptyValue",
		"/paths/~1x/get/parameters/1/allowEmptyValue",
		"/paths/~1x/get/parameters/2/allowEmptyValue",
	}, openapitest.PointersOf(diags, diag.InapplicableLocationKeyword))
	for _, b := range openapitest.FindOperation(t, doc, "getX").Bindings.HTTP[0].ParamBindings {
		assert.True(t, b.AllowEmptyValue, "%s lowers as declared", b.WireName)
	}
}

// TestParams_ReservedHeaderNamesAreReported pins a deviation the compiler takes
// knowingly. OpenAPI says a header parameter named Accept, Content-Type or
// Authorization SHALL be ignored; Morphic lowers it anyway, because dropping
// declared content is a loss and choosing between the two belongs to an emitter.
// What must not happen is doing that in silence, which is what it used to do: an
// emitter had no way to tell such a parameter from any other, and would generate
// one that fights the security scheme or the negotiated media type.
func TestParams_ReservedHeaderNamesAreReported(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		param    string
		in       string
		reported bool
	}{
		{"authorization", "Authorization", "header", true},
		{"accept", "Accept", "header", true},
		{"content type", "Content-Type", "header", true},
		{"lowercase spelling", "authorization", "header", true},
		{"ordinary header", "X-Trace", "header", false},
		{"same name in query", "Accept", "query", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.PathsSpec(`  /x:
    get:
      operationId: getX
      parameters:
        - {name: `+tc.param+`, in: `+tc.in+`, schema: {type: string}}
      responses: {"200": {description: ok}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FindOperation(t, doc, "getX")
			require.Len(t, operation.Params, 1, "the parameter lowers either way; nothing is dropped")
			assert.Equal(t, tc.param, operation.Params[0].Name.Source)

			assert.Equal(t, tc.reported,
				openapitest.HasDiagCodeAt(diags, diag.ReservedHeaderName, "/paths/~1x/get/parameters/0/name"),
				"reported at the parameter's name")
			if tc.reported {
				openapitest.AssertHasCode(t, diags, diag.ReservedHeaderName, ir.SeverityWarning)
			}
		})
	}
}

// TestParams_ExplodeLowersAsDeclared pins that a binding's Explode is what the
// parameter writes and nil where it writes none, under deepObject, form, simple
// and 3.2's cookie style: the style's own default is not filled in, since it
// would read as a declared value and erase whether the document asked for it.
// The conformance case param-style-matrix holds every other location and style.
func TestParams_ExplodeLowersAsDeclared(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	tests := []struct {
		name    string
		in      string
		style   string
		explode string
		want    *bool
	}{
		{"deepObject absent", "query", "deepObject", "", nil},
		{"deepObject true", "query", "deepObject", ", explode: true", &yes},
		{"deepObject false", "query", "deepObject", ", explode: false", &no},
		{"form absent", "query", "form", "", nil},
		{"form true", "query", "form", ", explode: true", &yes},
		{"form false", "query", "form", ", explode: false", &no},
		{"simple absent", "header", "simple", "", nil},
		{"simple true", "header", "simple", ", explode: true", &yes},
		{"simple false", "header", "simple", ", explode: false", &no},
		{"cookie absent", "cookie", "cookie", "", nil},
		{"cookie true", "cookie", "cookie", ", explode: true", &yes},
		{"cookie false", "cookie", "cookie", ", explode: false", &no},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// 3.2 for every row, as only it has the cookie style.
			spec := openapitest.PathsSpecVer("3.2.0", `  /x:
    get:
      operationId: getX
      parameters:
        - {name: p, in: `+tc.in+`, style: `+tc.style+tc.explode+`, schema: {type: object, properties: {a: {type: string}}}}
      responses: {"200": {description: ok}}
`)
			_, svc, diags := compileService(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FirstOperation(t, svc)
			require.Len(t, operation.Bindings.HTTP, 1)
			require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
			got := operation.Bindings.HTTP[0].ParamBindings[0]
			assert.Equal(t, tc.style, got.Style, "the written style is kept")
			assert.Equal(t, tc.want, got.Explode)
		})
	}
}

// TestLowerParameter_AKeyAsksForReservedExpansion pins the allowReserved
// promotion: a key the policy maps asks for a parameter's reserved characters
// unescaped where the parameter writes no allowReserved, marking it, and one
// that writes the keyword decides, whatever the key says.
func TestLowerParameter_AKeyAsksForReservedExpansion(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /x/{path}:
    get:
      operationId: x
      parameters:
        - {name: path, in: path, required: true, x-raw: true, schema: {type: string}}
        - {name: written, in: query, allowReserved: false, x-raw: true, schema: {type: string}}
        - {name: plain, in: query, schema: {type: string}}
      responses: {"200": {description: ok}}
`
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(spec)},
		compilers.Options{FormatOptions: openapi.Options{Promotions: openapi.ExtensionPromotions{
			Targets: map[openapi.ExtensionTarget][]openapi.ExtensionSource{openapi.TargetAllowReserved: {{Key: "x-raw"}}},
		}}})
	require.NoError(t, err)
	openapitest.RequireNoErrorDiags(t, diags)
	operation := openapitest.FirstOperation(t, doc.Services[0])
	require.Len(t, operation.Bindings.HTTP, 1)
	for i, want := range []bool{true, false, false} {
		binding := operation.Bindings.HTTP[0].ParamBindings[i]
		assert.Equal(t, want, binding.AllowReserved, binding.WireName)
		assert.Equal(t, want, operation.Params[i].Provenance.Inferred == "extension-promotion", binding.WireName)
	}
}
