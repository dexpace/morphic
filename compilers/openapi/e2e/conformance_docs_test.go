// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

func assertDeprecation(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "oldOp")
	require.True(t, ok)
	assert.NotNil(t, operation.Deprecation)
	model, ok := doc.Types[componentID("OldModel")].(*ir.Model)
	require.True(t, ok)
	assert.NotNil(t, model.Deprecation)
	require.Len(t, model.Properties, 1)
	assert.NotNil(t, model.Properties[0].Deprecation)

	// A parameter is its own carrier: deprecated written on the parameter object
	// reaches it without any schema being involved.
	legacy, ok := openapitest.ParamBySource(operation, "legacy")
	require.True(t, ok)
	assert.NotNil(t, legacy.Deprecation)
}

func assertExamples(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("S")].(*ir.Model)
	require.True(t, ok)

	// A schema that reduced to a shared primitive keeps its examples on the
	// declaring property; one that hoists a node of its own keeps them there.
	property, ok := propertyByWire(model, "n")
	require.True(t, ok)
	assert.Len(t, property.Examples, 2)
	inner, ok := propertyByWire(model, "inner")
	require.True(t, ok)
	assert.Empty(t, inner.Examples, "an inline object holds its own examples")
	require.Len(t, doc.Types[inner.Type.Target].Common().Examples, 1)

	// A component's example belongs to the component, not to a use site.
	typeDef, ok := doc.Types[componentID("C")]
	require.True(t, ok)
	require.Len(t, typeDef.Common().Examples, 1)
	require.NotNil(t, typeDef.Common().Examples[0].Value)
	assert.Equal(t, "component-level", typeDef.Common().Examples[0].Value.String)

	// A parameter carries its own examples, keyed by their map key like a media
	// type's.
	operation, ok := operationByName(doc, "getItem")
	require.True(t, ok)
	parameter, ok := openapitest.ParamBySource(operation, "q")
	require.True(t, ok)
	require.Len(t, parameter.Examples, 1)
	assert.Equal(t, "one", parameter.Examples[0].Name)
	require.NotNil(t, parameter.Examples[0].Value)
	assert.Equal(t, "first", parameter.Examples[0].Value.String)

	assertResponseExamples(t, doc)
}

// assertResponseExamples pins the response-side example sites: the plural map on
// a media type, in every spelling the spec allows, and a response header.
func assertResponseExamples(t *testing.T, doc *ir.Document) {
	t.Helper()
	operation, ok := operationByName(doc, "getItem")
	require.True(t, ok)
	require.Len(t, operation.Responses[0].Payload.Contents, 1)
	ex := operation.Responses[0].Payload.Contents[0].Examples
	require.Len(t, ex, 4, "every entry lowers, in source order")

	// An inline entry and one written as a $ref, which must resolve to the
	// referenced component's value. Both are named by their map key.
	require.NotNil(t, ex[0].Value)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "hello"}, *ex[0].Value)
	assert.Equal(t, "inline", ex[0].Name)
	require.NotNil(t, ex[1].Value)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "world"}, *ex[1].Value)
	assert.Equal(t, "shared", ex[1].Name)

	// The annotations that surround a value travel with it.
	assert.Equal(t, "a summary", ex[2].Summary)
	assert.Equal(t, "a description", ex[2].Description)

	// An externalValue entry carries no inline value, and is kept for the URL.
	assert.Equal(t, "https://example.com/e.json", ex[3].ExternalURL)
	assert.Nil(t, ex[3].Value)
	assert.Equal(t, "hosted elsewhere", ex[3].Summary)

	headers := operation.Responses[0].Headers
	require.Len(t, headers, 1)
	require.Len(t, headers[0].Examples, 1)
	require.NotNil(t, headers[0].Examples[0].Value)
	assert.Equal(t, ir.DecimalLiteral("5"), headers[0].Examples[0].Value.Number)
}

// assertSelfURI pins that a declared `$self` reaches the source's entry rather
// than a lowered node, since it says where one input document lives. The case
// witnesses no matrix row: the rows are what an API can express, and the URI a
// description gives itself is not part of the API it describes.
func assertSelfURI(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	require.Len(t, doc.Sources, 1)
	assert.Equal(t, "openapi@3.2", doc.Sources[0].Format)
	assert.Equal(t, "https://example.com/api/openapi.yaml", doc.Sources[0].SelfURI)
}

func assertDocsSummaryDesc(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "ping")
	require.True(t, ok)
	assert.Equal(t, "Ping the server", operation.Docs.Summary)
	assert.Equal(t, "Returns pong", operation.Docs.Description)
	require.Len(t, operation.Docs.ExternalDocs, 1)
	assert.Equal(t, ir.ExternalDoc{URL: "https://example.com/docs/ping", Description: "Ping reference"},
		operation.Docs.ExternalDocs[0])

	// A documented scalar alias is documented too: its docs must not depend on
	// what its body happens to lower to (GitHub #114).
	sc, ok := doc.Types[componentID("UserId")].(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, "User identifier", sc.Docs.Summary)
	assert.Equal(t, "Stable identifier for a user.", sc.Docs.Description)

	// info and the root externalDocs are one Docs on the document: summary and
	// description come from info, the link from beside it.
	assert.Equal(t, "A one-line summary of the API.", doc.Docs.Summary)
	assert.Equal(t, "The long-form description of the API.", doc.Docs.Description)
	require.Len(t, doc.Docs.ExternalDocs, 1)
	assert.Equal(t, ir.ExternalDoc{URL: "https://example.com/docs", Description: "Full guide"},
		doc.Docs.ExternalDocs[0])
	require.NotNil(t, doc.License)
	assert.Equal(t, ir.License{Name: "MIT", Identifier: "MIT"}, *doc.License,
		"the 3.1 SPDX identifier is its own field, never folded into the name")
}

// assertRequestBodyDocs pins GitHub #609: a Request Body Object's `description`
// describes the body rather than any media type inside it, so it reaches
// Payload.Docs. Both spellings are covered — a body $ref'd from components and
// one written inline — and the shared component is reached from two operations,
// so the declaration-pointer path is exercised and one declaration is still one
// type however many mounts read its docs.
func assertRequestBodyDocs(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	created, ok := operationByName(doc, "createOrder")
	require.True(t, ok)
	require.NotNil(t, created.Request)
	assert.Equal(t, "A shared order body.", created.Request.Docs.Description,
		"a $ref'd body keeps the component's description")

	replaced, ok := operationByName(doc, "replaceOrder")
	require.True(t, ok)
	require.NotNil(t, replaced.Request)
	assert.Equal(t, "A shared order body.", replaced.Request.Docs.Description,
		"the second mount reads the same declaration's docs")

	shared := ir.TypeID("type/anonymous/components/requestBodies/OrderBody/content/application~1json/schema")
	assert.Equal(t, shared, openapitest.BodyTarget(t, created.Request),
		"a shared body interns at its component pointer (issue #107)")
	assert.Equal(t, shared, openapitest.BodyTarget(t, replaced.Request),
		"...once, whichever mount lowered it first")

	draft, ok := operationByName(doc, "saveDraft")
	require.True(t, ok)
	require.NotNil(t, draft.Request)
	assert.Equal(t, "A draft saved inline.", draft.Request.Docs.Description,
		"an inline body's own description reaches the payload too")
}

// assertRefSiteDocs pins GitHub #610 across every site the fold reaches, in one
// document: a Reference Object may write `summary` and `description` beside its
// `$ref`, and OpenAPI says they override the referenced object's. Nothing read
// them, so a mount's own documentation was silently replaced by the
// declaration's. The one component referenced from two operations with
// different overrides also pins the other half: each mount keeps its own and
// neither mutates the declaration.
func assertRefSiteDocs(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	widgets, ok := operationByName(doc, "listWidgets")
	require.True(t, ok)
	gadgets, ok := operationByName(doc, "listGadgets")
	require.True(t, ok)

	// parameters — the two-mount case: the first writes both siblings, the second
	// only a description, and the declaration's own description is overridden by
	// both rather than surviving on either.
	widgetLimit, ok := openapitest.ParamBySource(widgets, "limit")
	require.True(t, ok)
	assert.Equal(t, "Page size", widgetLimit.Docs.Summary)
	assert.Equal(t, "How many widgets to return.", widgetLimit.Docs.Description)
	gadgetLimit, ok := openapitest.ParamBySource(gadgets, "limit")
	require.True(t, ok)
	assert.Empty(t, gadgetLimit.Docs.Summary, "the second mount writes no summary, so none is invented")
	assert.Equal(t, "How many gadgets to return.", gadgetLimit.Docs.Description)

	// responses — one mount overrides the description, the other keeps the
	// declaration's, so neither mutates it.
	require.Len(t, widgets.Responses, 1)
	assert.Equal(t, "The listing, as this operation returns it.", widgets.Responses[0].Docs.Description)
	require.Len(t, gadgets.Responses, 1)
	assert.Equal(t, "A page of results.", gadgets.Responses[0].Docs.Description,
		"a mount with no siblings leaves the declaration's description alone")

	// error cases are responses too, and reach the same shared lowering.
	require.Len(t, widgets.Errors, 1)
	assert.Equal(t, "No such widget.", widgets.Errors[0].Docs.Description)

	// headers
	require.Len(t, widgets.Responses[0].Headers, 1)
	assert.Equal(t, "The unit a rate limit is stated in.", widgets.Responses[0].Headers[0].Docs.Description)

	// examples — the siblings override the Example Object's own pair.
	require.NotNil(t, widgets.Responses[0].Payload)
	require.Len(t, widgets.Responses[0].Payload.Contents[0].Examples, 1)
	example := widgets.Responses[0].Payload.Contents[0].Examples[0]
	assert.Equal(t, "One page", example.Summary)
	assert.Equal(t, "A single page of results.", example.Description)

	// request bodies
	require.NotNil(t, widgets.Request)
	assert.Equal(t, "The widget to create.", widgets.Request.Docs.Description)

	// security schemes — the aliasing entry takes its own description, and the
	// declaration it names keeps its own; an alias of the alias writes none, so
	// it takes the description of the hop beneath it.
	require.Len(t, doc.Auth, 3)
	byName := map[string]string{}
	for _, scheme := range doc.Auth {
		byName[scheme.Name.Source] = scheme.Docs.Description
	}
	assert.Equal(t, "The key this API expects.", byName["ApiKey"])
	assert.Equal(t, "The declaration's own scheme description.", byName["BaseKey"],
		"the aliasing entry's siblings do not reach the declaration")
	assert.Equal(t, "The key this API expects.", byName["KeyAlias"])

	assertAliasHopDocs(t, doc)
}

// assertAliasHopDocs pins the siblings of an alias, a component that is itself a
// $ref: they override the declaration it names at every position, and a use
// site's own override them in turn.
func assertAliasHopDocs(t *testing.T, doc *ir.Document) {
	t.Helper()
	sprocket, ok := operationByName(doc, "makeSprocket")
	require.True(t, ok)
	limit, ok := openapitest.ParamBySource(sprocket, "limit")
	require.True(t, ok)
	assert.Equal(t, ir.Docs{Summary: "Sprocket page size", Description: "The alias's own description."}, limit.Docs,
		"the use site's summary over the alias's description over the declaration's")
	require.NotNil(t, sprocket.Request)
	assert.Equal(t, "The alias's own body description.", sprocket.Request.Docs.Description)
	require.Len(t, sprocket.Responses, 1)
	require.Len(t, sprocket.Responses[0].Headers, 1)
	assert.Equal(t, "The alias's own header description.", sprocket.Responses[0].Headers[0].Docs.Description)
	require.Len(t, sprocket.Responses[0].Payload.Contents[0].Examples, 1)
	example := sprocket.Responses[0].Payload.Contents[0].Examples[0]
	assert.Equal(t, "The alias's own summary", example.Summary)
	assert.Equal(t, "Declared description", example.Description, "the field the alias omits is kept")
	require.Len(t, sprocket.Errors, 1)
	assert.Equal(t, "The alias's own response description.", sprocket.Errors[0].Docs.Description)
}

// assertExamples32 pins GitHub #612 at every site the issue names: the 3.2
// dataValue lowers like `value`, including through a components/examples $ref,
// and a serializedValue is kept verbatim under Unmodeled wherever it is written,
// alone or beside a dataValue, rather than dropped.
func assertExamples32(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "list")
	require.True(t, ok)

	// parameters
	limit, ok := openapitest.ParamBySource(operation, "limit")
	require.True(t, ok)
	require.Len(t, limit.Examples, 1)
	require.NotNil(t, limit.Examples[0].Value, "a parameter's dataValue reaches Example.Value")
	assert.Equal(t, ir.DecimalLiteral("5"), limit.Examples[0].Value.Number)

	// headers
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	headerExample := operation.Responses[0].Headers[0].Examples
	require.Len(t, headerExample, 1)
	assert.Equal(t, ir.ReasonUnimplemented, headerExample[0].Unmodeled["openapi:serializedValue"].Reason,
		"a header's serializedValue keeps the entry verbatim")

	// content, and through it components/examples
	examples := operation.Responses[0].Payload.Contents[0].Examples
	require.Len(t, examples, 4)
	byName := map[string]ir.Example{}
	for _, example := range examples {
		byName[example.Name] = example
	}
	require.NotNil(t, byName["five"].Value)
	assert.Equal(t, ir.DecimalLiteral("5"), byName["five"].Value.Number)
	require.NotNil(t, byName["one"].Value, "a $ref'd components/examples entry lowers its dataValue")
	assert.Equal(t, ir.DecimalLiteral("1"), byName["one"].Value.Number)
	assert.Equal(t, ir.ReasonUnimplemented, byName["serial"].Unmodeled["openapi:serializedValue"].Reason)
	assert.Nil(t, byName["serial"].Value)
	require.NotNil(t, byName["both"].Value, "a dataValue beside a serializedValue still lowers")
	assert.Equal(t, ir.DecimalLiteral("2"), byName["both"].Value.Number)
	assert.JSONEq(t, `"\"2\""`, string(byName["both"].Unmodeled["openapi:serializedValue"].Value),
		"...and the serialized form beside it is kept too")

	openapitest.AssertInfoDiagAt(t, diags,
		"/paths/~1a/get/responses/200/content/application~1json/examples/both/serializedValue")
	openapitest.AssertInfoDiagAt(t, diags, "/components/examples/Serial/serializedValue")
}

// assertReplacementInference pins the replacement policy on its case: an
// operation's message naming another's method and path, a parameter's naming a
// sibling in code and a member's naming one fill ReplacedBy, marked beside the
// promotion that read the message; a message naming a route or a member the
// document does not declare fills nothing, and is reported only where it names
// a member the document declares beside it.
func assertReplacementInference(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const marked = "extension-promotion," + openapi.ReplacementInferenceHeuristic
	v1, ok := operationByName(doc, "listZonesV1")
	require.True(t, ok)
	require.NotNil(t, v1.Deprecation)
	assert.Equal(t, []ir.EntityRef{{Operation: "operation/openapi/paths/~1v2~1zones/get"}}, v1.Deprecation.ReplacedBy)
	assert.Equal(t, marked, v1.Provenance.Inferred)
	from, ok := openapitest.ParamBySource(v1, "from_date")
	require.True(t, ok)
	require.NotNil(t, from.Deprecation)
	assert.Equal(t, []ir.EntityRef{{Param: "parameter/openapi/paths/~1v1~1zones/get/parameters/start/query"}},
		from.Deprecation.ReplacedBy)
	assert.Equal(t, marked, from.Provenance.Inferred)

	create, ok := operationByName(doc, "createZoneV1")
	require.True(t, ok)
	require.NotNil(t, create.Deprecation)
	assert.Empty(t, create.Deprecation.ReplacedBy, "POST /zones is no route the document declares")
	assert.Equal(t, "Use POST /zones before 2027-01-01.", create.Deprecation.Message)

	zone := secretModel(t, doc, "Zone")
	modified, ok := propertyByWire(zone, "modified")
	require.True(t, ok)
	require.NotNil(t, modified.Deprecation)
	assert.Equal(t, []ir.EntityRef{{Property: "property/openapi/components/schemas/Zone/properties/modified_at"}},
		modified.Deprecation.ReplacedBy)
	assert.Equal(t, marked, modified.Provenance.Inferred)
	legacy, ok := propertyByWire(zone, "legacy")
	require.True(t, ok)
	require.NotNil(t, legacy.Deprecation)
	assert.Empty(t, legacy.Deprecation.ReplacedBy, "gone names no member")
	created, ok := propertyByWire(zone, "created")
	require.True(t, ok)
	require.NotNil(t, created.Deprecation)
	assert.Empty(t, created.Deprecation.ReplacedBy, "createdAt names no member, beside created_at")
	assert.Equal(t, ir.Inferred("extension-promotion"), created.Provenance.Inferred, "marked for its message alone")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Zone/properties/created"},
		openapitest.PointersOf(diags, "openapi/replacement-not-inferred"))
	assertReplacementPhrases(t, doc, diags)
}

// assertParameterSerializedExamples pins a parameter's examples as written, a
// list's text beside the list itself, and that passes.Validate holds none of them
// outside its type: form writes a list as text, and a JSON content type's
// example is its data (docs/ir/values.md#values-held-to-their-type).
func assertParameterSerializedExamples(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getThings")
	require.True(t, ok)
	text := func(s string) ir.Value { return ir.Value{Kind: ir.ValueString, String: s} }
	for _, tc := range []struct {
		name string
		want []ir.Value
	}{
		{"classes", []ir.Value{text("C,E")}},
		{"amenity", []ir.Value{text("pool"), {Kind: ir.ValueList, List: []ir.Value{text("pool"), text("spa")}}}},
		{"X-Filter", []ir.Value{{Kind: ir.ValueList, List: []ir.Value{text("a"), text("b")}}}},
	} {
		parameter, ok := openapitest.ParamBySource(operation, tc.name)
		require.True(t, ok, tc.name)
		var got []ir.Value
		for _, example := range parameter.Examples {
			require.NotNil(t, example.Value, tc.name)
			got = append(got, *example.Value)
		}
		assert.Equal(t, tc.want, got, tc.name)
	}

	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	assert.Empty(t, found)
}
