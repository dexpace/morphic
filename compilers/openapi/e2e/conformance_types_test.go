// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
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

func assertNamedTypes(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	user := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("User")],
		"named schema User present under its pointer-derived ID")
	assert.False(t, user.Anonymous)
	addr := requireProperty(t, user, "address")
	assert.Equal(t, componentID("Address"), addr.Type.Target)
	_, ok := doc.Types[componentID("Address")].(*ir.Model)
	assert.True(t, ok, "referenced Address resolves in the registry")
}

// assertNeutralNaming covers invariant 4's second half: Naming.Canonical is a
// neutral word sequence whatever the source spelled the word boundaries as.
// Real specs use dots (namespaced components, versioned fields, enum values),
// brackets (deep-object query parameters) and hyphens (headers), so this spec
// writes each where a segmentation fault would show. Naming.Hint is covered by
// the same spec: its context strings carry the punctuation, and a hint such as
// "rollout.state" is a name no emitter can render (GitHub #54).
func assertNeutralNaming(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	require.Len(t, doc.Services, 1)
	svc := doc.Services[0]
	assert.Equal(t, "neutral_naming_api", svc.Name.Canonical, "info.title")
	require.Len(t, svc.Groups, 1)
	assert.Equal(t, "inventory_core", svc.Groups[0].Name.Canonical, "tag")

	operation := openapitest.FindOperation(t, doc, "widgets.list", "operation present under its source operationId")
	assert.Equal(t, "widgets_list", operation.Name.Canonical, "operationId")
	byParam := map[string]string{}
	for _, parameter := range operation.Params {
		byParam[parameter.Name.Source] = parameter.Name.Canonical
	}
	assert.Equal(t, "widget_id", byParam["widget.id"], "path parameter")
	assert.Equal(t, "filter_name", byParam["filter[name]"], "bracketed query parameter")

	widget := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("com.example.Widget")],
		"namespaced component keeps its pointer-derived ID")
	assert.Equal(t, "com_example_widget", widget.Name.Canonical, "component name")
	assert.Equal(t, "com.example.Widget", widget.Name.Source, "the source spelling is kept beside it")
	name := requireProperty(t, widget, "widget.name")
	assert.Equal(t, "widget_name", name.Name.Canonical, "property name")
	version := requireProperty(t, widget, "api.version.v2")
	assert.Equal(t, "api_version_v_2", version.Name.Canonical,
		"the letter/digit boundary still splits inside a dotted segment")

	assertNeutralNamingLeaves(t, doc, widget, operation)
}

// assertNeutralNamingLeaves checks the three canonicals that hang off another
// node rather than off the service walk: an enum member under a property, a
// header under a response, a scheme in the auth registry.
func assertNeutralNamingLeaves(t *testing.T, doc *ir.Document, widget *ir.Model, operation ir.Operation) {
	t.Helper()
	state := requireProperty(t, widget, "rollout.state")
	rollout := openapitest.RequireKind[*ir.Enum](t, doc.Types[state.Type.Target], "the enum property hoists an Enum node")
	require.NotEmpty(t, rollout.Members)
	assert.Equal(t, "in_progress", rollout.Members[0].Name.Canonical, "enum member")
	assert.Equal(t, "rollout_state", rollout.Name.Hint,
		"the hoisted node's hint is words too, not the property key verbatim")

	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	assert.Equal(t, "x_rate_limit", operation.Responses[0].Headers[0].Name.Canonical, "response header")

	require.Len(t, doc.Auth, 1)
	for _, scheme := range doc.Auth {
		assert.Equal(t, "oauth_2_client", scheme.Name.Canonical, "security scheme")
	}
}

// assertEmptyNames is the complement of assertNeutralNaming: every position
// where the source names an entity with the empty string, which is a legal
// OpenAPI document at each of them. The compiler used to pass "" through as a
// Naming with nothing in any channel, leaving an emitter no identifier to render
// and satisfying every neutrality check vacuously (GitHub #251). Each of these
// now carries the minted hint instead, and irverify's presence rule — swept over
// this corpus by TestVerify_Corpus — is what holds the general case.
func assertEmptyNames(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	require.Len(t, doc.Services, 1)
	require.Len(t, doc.Services[0].Groups, 1)
	assert.Equal(t, "empty", doc.Services[0].Groups[0].Name.Hint, "tag declared as \"\"")

	require.Len(t, doc.Auth, 1)
	for _, scheme := range doc.Auth {
		assert.Equal(t, "empty", scheme.Name.Hint, "security scheme keyed \"\"")
	}

	blank := openapitest.RequireEntry(t, doc.Types, ir.TypeID("type/openapi/components/schemas/"),
		"a component schema keyed \"\" stays in the declared component space")
	assert.False(t, blank.Common().Anonymous, "component schema keyed \"\" is a declared component")
	assert.Equal(t, "empty", blank.Common().Name.Hint, "component schema keyed \"\"")

	assertEmptyEnumMember(t, doc)
	assertEmptyNamedProperty(t, doc)
	assertEmptyDerivedHints(t, doc)
}

// assertEmptyEnumMember covers the enum member the issue was reported against,
// and beside it the collision the minted word can cause: "" and "empty" are two
// distinct values, and a member named for each lands on the same word.
//
// The IR keeps them apart — two members, two values, one in each name channel —
// because uniquifying identifiers is an emitter's job and always has been:
// "red" and "Red" already canonicalize to the same words. This pins that the
// minted name does not merge or drop a member, which is the only part of the
// collision the IR is answerable for.
func assertEmptyEnumMember(t *testing.T, doc *ir.Document) {
	t.Helper()
	rollout := openapitest.RequireKind[*ir.Enum](t, doc.Types[componentID("Rollout")])
	require.Len(t, rollout.Members, 3, "no member is merged away by the shared word")

	assert.Equal(t, "empty", rollout.Members[0].Name.Hint, "enum member whose value is \"\"")
	assert.Empty(t, rollout.Members[0].Name.Source, "nothing is fabricated into the source channel")
	assert.Empty(t, rollout.Members[0].Value.String, "the value itself is kept as the empty string")

	declared := rollout.Members[1]
	assert.Equal(t, "empty", declared.Name.Source, "a member whose value really is \"empty\"")
	assert.Equal(t, "empty", declared.Name.Canonical, "named through the declared channels, not the hint")
	assert.Empty(t, declared.Name.Hint)

	assert.Equal(t, "done", rollout.Members[2].Name.Source, "the ordinary sibling is unaffected")
}

// assertEmptyNamedProperty covers the two entities one property keyed "" makes:
// the property, and the inline schema hoisted at its position, whose context
// hint is derived from the same empty name.
func assertEmptyNamedProperty(t *testing.T, doc *ir.Document) {
	t.Helper()
	widget := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Widget")])
	require.Len(t, widget.Properties, 1)
	property := widget.Properties[0]
	assert.Equal(t, "empty", property.Name.Hint, "property keyed \"\"")
	assert.Empty(t, property.WireName, "the wire key itself is still the empty string")

	inline := openapitest.RequireEntry(t, doc.Types, property.Type.Target, "the property's inline object is hoisted")
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Widget/properties/"), property.Type.Target)
	assert.Equal(t, "empty", inline.Common().Name.Hint,
		"a hint derived from an empty position is minted, not passed through empty")
}

// composedHints is every node in the corpus spec whose hint is built out of an
// enclosing node's. Each pairs an unnamed position with the role or index that
// distinguishes the child from its siblings — a list element, a map value, a
// pattern group, a tuple slot or rest (a draft's spelling too), an enum branch,
// a composed union variant, a contentSchema, a media type's itemSchema, the
// items of a parameter's schema, directly or under its content, and what a
// media type component keyed "" holds. A slice, so a failure names them in a
// fixed order.
var composedHints = []struct {
	id   ir.TypeID
	hint string
}{
	{"type/anonymous/components/schemas/List/properties//items", "empty_item"},
	{"type/anonymous/components/schemas/Maps/properties//additionalProperties", "empty_value"},
	{"type/anonymous/components/schemas/Patterns/properties//patternProperties/^x", "empty_pattern"},
	{"type/anonymous/components/schemas/Tuple/properties//prefixItems/0", "empty_0"},
	{"type/anonymous/components/schemas/Tuple/properties//items", "empty_item"},
	{"type/anonymous/components/schemas/Old/properties//items/0", "empty_0"},
	{"type/anonymous/components/schemas/Old/properties//additionalItems", "empty_item"},
	{"type/anonymous/components/schemas/Mixed/properties//enum/0", "empty_0"},
	{"type/anonymous/components/schemas/Mixed/properties//enum/1", "empty_1"},
	{"type/composed/components/schemas/Host/properties//oneOf/0", "empty_alt"},
	{"type/anonymous/components/schemas/Blob/properties//contentSchema", "empty_content"},
	{"type/anonymous/components/parameters/Unnamed/content/application~1jsonl/itemSchema", "empty_item"},
	{"type/anonymous/components/parameters/UnnamedList/schema/items", "empty_item"},
	{"type/anonymous/components/parameters/UnnamedContent/content/application~1json/schema/items", "empty_item"},
	{"type/anonymous/components/mediaTypes//schema/items", "empty_item"},
	{"type/anonymous/components/mediaTypes//itemSchema", "empty_item"},
}

// assertEmptyDerivedHints covers hints a child composes from an enclosing
// node's. Concatenating onto an empty hint once yielded a leading "_", which is
// non-empty so irverify's presence check passes it, yet no grammar produces it.
//
// A composed variant of an inline branch has no row:
// docs/compilers/openapi.md#union-beside-structure keeps that union verbatim,
// so only the $ref form the Host case uses reaches composedVariant. A header
// keyed "" has none: it is no header name, so header-name-syntax holds those.
func assertEmptyDerivedHints(t *testing.T, doc *ir.Document) {
	t.Helper()
	mixed := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Mixed")])
	require.Len(t, mixed.Properties, 1)
	union := openapitest.RequireKind[*ir.Union](t, doc.Types[mixed.Properties[0].Type.Target],
		"a heterogeneous enum lowers to a union of literals")
	assert.Equal(t, "empty", union.Name.Hint, "the enclosing node keeps the plain minted hint")
	require.Len(t, union.Variants, 2)
	assert.Equal(t, "empty_0", union.Variants[0].Name.Hint, "a variant is named as its literal")
	assert.Equal(t, "empty_1", union.Variants[1].Name.Hint, "a variant is named as its literal")

	for _, tc := range composedHints {
		node := openapitest.RequireEntry(t, doc.Types, tc.id, "no node at %s; the composition site moved", tc.id)
		assert.Equal(t, tc.hint, node.Common().Name.Hint, "composed hint at %s", tc.id)
	}

	rows := make(map[ir.TypeID]bool, len(composedHints))
	for _, tc := range composedHints {
		rows[tc.id] = true
	}
	for id, node := range doc.Types {
		if strings.HasPrefix(node.Common().Name.Hint, "empty_") {
			assert.True(t, rows[id], "%s composes from an empty name and has no row", id)
		}
	}
}

func assertInlineTypes(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	order := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Order")])
	require.Len(t, order.Properties, 1)
	shipping := order.Properties[0]
	// hoisted exactly once, under its pointer-derived anonymous ID.
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Order/properties/shipping"),
		shipping.Type.Target)
	inline := openapitest.RequireKind[*ir.Model](t, doc.Types[shipping.Type.Target],
		"the inline object was hoisted as its own type")
	assert.True(t, inline.Anonymous)
	assert.Equal(t, "shipping", inline.Name.Hint)
}

// assertInlineHoistPositions pins the six operation-side positions an inline
// composite can be declared at against the ID each one's source pointer derives.
// Neither inline-types.yaml nor the inlinePositions table in
// compilers/openapi/internal/schema reaches a parameter, response header,
// webhook or callback, which are lowered a layer up.
//
// The referring site must point at the derived ID, which a moved position
// changes. The six targets must also be six distinct nodes, which survives a
// synchronized edit: a hoist collapsing identical bodies and an updated
// expectation would otherwise agree. The fixture writes one body at all six so a
// collapse is reachable.
func assertInlineHoistPositions(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	got := inlineHoistPositionRefs(t, doc)
	if diff := cmp.Diff(inlineHoistPositionIDs(), got); diff != "" {
		t.Errorf("hoisted node per source position (-want +got):\n%s", diff)
	}

	owner := map[ir.TypeID]string{}
	for position, id := range got {
		assert.NotContains(t, owner, id,
			"the %s and %s positions share one node, %s", owner[id], position, id)
		owner[id] = position

		node := openapitest.RequireEntry(t, doc.Types, id, "%s: nothing is interned at %s", position, id)
		model := openapitest.RequireKind[*ir.Model](t, node, "%s: the inline object hoisted as a model", position)
		assert.True(t, model.Anonymous, "%s: a minted node is anonymous", position)
		assert.Len(t, model.Properties, 1, "%s: it kept the body it was declared with", position)
	}
}

// inlineHoistPositionIDs is the ID each position's source pointer derives,
// spelled out so a node that moves to another pointer is a diff rather than a
// silently different document.
func inlineHoistPositionIDs() map[string]ir.TypeID {
	const order = "type/anonymous/paths/~1orders/post"
	return map[string]ir.TypeID{
		"parameter schema":       order + "/parameters/0/schema",
		"response-header schema": order + "/responses/200/headers/X-Order-Trace/schema",
		"request-body property":  order + "/requestBody/content/application~1json/schema/properties/shipping",
		"response-body property": order + "/responses/200/content/application~1json/schema/properties/receipt",
		"webhook body":           "type/anonymous/webhooks/onShipped/post/requestBody/content/application~1json/schema",
		"callback body": order + "/callbacks/onProgress/{$request.body#~1callbackUrl}" +
			"/post/requestBody/content/application~1json/schema",
	}
}

// inlineHoistPositionRefs reads back what each declaring site actually refers
// to. It walks from the operation rather than from doc.Types so a node interned
// at the right ID but wired to nothing still fails.
func inlineHoistPositionRefs(t *testing.T, doc *ir.Document) map[string]ir.TypeID {
	t.Helper()
	order := openapitest.FindOperation(t, doc, "placeOrder")
	audit := openapitest.RequireParam(t, order, "audit", "the operation declares its inline-schema parameter")
	require.Len(t, order.Responses, 1)
	require.Len(t, order.Responses[0].Headers, 1, "the response declares its inline-schema header")
	webhook := openapitest.FindOperation(t, doc, "onShipped", "the webhook operation is registered")
	callback := openapitest.FindOperation(t, doc, "onProgress", "the callback operation is registered")

	return map[string]ir.TypeID{
		"parameter schema":       audit.Type.Target,
		"response-header schema": order.Responses[0].Headers[0].Type.Target,
		"request-body property":  inlinePropertyTarget(t, doc, openapitest.BodyTarget(t, order.Request), "shipping"),
		"response-body property": inlinePropertyTarget(t, doc, openapitest.BodyTarget(t, order.Responses[0].Payload), "receipt"),
		"webhook body":           openapitest.BodyTarget(t, webhook.Request),
		"callback body":          openapitest.BodyTarget(t, callback.Request),
	}
}

// inlinePropertyTarget returns the type the named property of the model at id
// refers to — the body-property positions, one level inside a body root.
func inlinePropertyTarget(t *testing.T, doc *ir.Document, id ir.TypeID, wire string) ir.TypeID {
	t.Helper()
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[id], "the body at %s hoisted as a model", id)
	property := requireProperty(t, model, wire, "the body declares the property %q", wire)
	return property.Type.Target
}

// assertSharedResponseAcrossStatus reads the one shape that puts lowerResponse
// and errorCaseOf on the same declaration: a components/responses entry
// mounted at both a success and an error status. Both intern the body type at
// the component's pointer, so the two mints race for it and the passed-over
// one's naming hint is discarded, which the order-invariance oracle reports as
// an order-dependent registry. The hint derives from the declaration pointer,
// the same whichever side reaches it first. No other corpus spec reaches one
// response component from both sides, so the oracle needs this one to ask.
func assertSharedResponseAcrossStatus(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation := operationAt(t, doc, "GET", "/widgets")
	require.Len(t, operation.Responses, 1, "the success mount")
	require.Len(t, operation.Errors, 1, "and the error mount, of the one component")

	success := operation.Responses[0].Payload.Contents[0].Type.Target
	failure := operation.Errors[0].Payload.Contents[0].Type.Target
	assert.Equal(t, success, failure, "one declaration is one type, reached from either status")

	td := openapitest.RequireEntry(t, doc.Types, success)
	assert.Equal(t, "envelope", td.Common().Name.Hint,
		"the hint comes from the declaration, not from whichever status class minted it first")

	created := operationAt(t, doc, "POST", "/widgets").Responses[0].Payload.Contents[0].Type.Target
	rejected := operationAt(t, doc, "POST", "/gadgets").Errors[0].Payload.Contents[0].Type.Target
	assert.Equal(t, created, rejected, "a path-pointer $ref reaches the same one type")
	td = openapitest.RequireEntry(t, doc.Types, created)
	assert.Equal(t, "response", td.Common().Name.Hint,
		"with no component to name it, both sides fall back to the one word")
}

// assertComponentReuse covers the non-schema half of `$ref`: OpenAPI lets a
// parameter, requestBody, response, header, callback, or whole path item be
// declared once under components and referenced from many operations. Each
// lowers at its declaration, so the shared node is interned once however many
// operations reach it, while the operations that reach it stay distinct.
func assertComponentReuse(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	widgets := operationAt(t, doc, "GET", "/widgets")
	gadgets := operationAt(t, doc, "GET", "/gadgets")
	order := operationAt(t, doc, "POST", "/orders")
	assert.NotEqual(t, widgets.ID, gadgets.ID, "one path item mounted twice is two operations")
	assert.Equal(t, widgets.Provenance.Pointer, gadgets.Provenance.Pointer,
		"...both written at the one component that declares them")

	// Every hoisted type in this document belongs to a component declaration:
	// no operation contributes a pointer of its own, because none declares a
	// schema of its own.
	for id, td := range doc.Types {
		if td.Common().Provenance.Pointer == "" {
			continue // shared primitives are pointerless by construction
		}
		assert.True(t, strings.HasPrefix(string(td.Common().Provenance.Pointer), "/components/"),
			"type %s hoists at a component declaration, not a use site", id)
	}

	sortID := ir.TypeID("type/anonymous/components/parameters/Sort/schema")
	require.Len(t, widgets.Params, 1)
	require.Len(t, gadgets.Params, 1)
	assert.Equal(t, sortID, widgets.Params[0].Type.Target)
	assert.Equal(t, sortID, gadgets.Params[0].Type.Target, "the shared parameter interns once")

	listedID := ir.TypeID("type/anonymous/components/responses/Listed/content/application~1json/schema")
	assert.Equal(t, listedID, openapitest.BodyTarget(t, widgets.Responses[0].Payload))
	assert.Equal(t, listedID, openapitest.BodyTarget(t, order.Responses[0].Payload),
		"a response reused across unrelated operations interns once")

	bodyID := ir.TypeID("type/anonymous/components/requestBodies/OrderBody/content/application~1json/schema")
	require.NotNil(t, order.Request)
	assert.Equal(t, bodyID, openapitest.BodyTarget(t, order.Request))
	assert.Equal(t, "order_body", doc.Types[bodyID].Common().Name.Hint,
		"a shared body is named after its component, not the operation that reached it first")

	require.Len(t, widgets.Responses[0].Headers, 1)
	header := widgets.Responses[0].Headers[0]
	assert.Equal(t, ir.TypeID("type/anonymous/components/headers/RateUnit/schema"), header.Type.Target)
	assert.Equal(t, jsontext.Pointer("/components/responses/Listed/headers/X-Rate-Unit"), header.Provenance.Pointer,
		"the header's identity is the map entry that binds its name")

	require.Len(t, order.Bindings.HTTP[0].Callbacks, 1)
	assert.Equal(t, "{$request.body#/callbackUrl}", order.Bindings.HTTP[0].Callbacks[0].Expression)
	ok := hasOperation(doc, "onShipped")
	assert.True(t, ok, "the shared callback's operation is registered alongside its parent")
}

func assertReadOnlyWriteOnly(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("S")])
	property := requireProperty(t, model, "r")
	irProperty := requireProperty(t, model, "w")
	assert.Equal(t, ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}}, property.Visibility)
	assert.Equal(t, ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleCreate, ir.LifecycleUpdate}}, irProperty.Visibility)

	// A declaration-site readOnly reaches the referencing property, and the
	// declaration keeps it verbatim because the type node has no field for it.
	viaRef := requireProperty(t, model, "viaRef")
	assert.Equal(t, property.Visibility, viaRef.Visibility, "the referent's readOnly binds the reference site")

	decl := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("DeclaredReadOnly")])
	entry := openapitest.RequireEntry(t, decl.Unmodeled, "openapi:readOnly", "the declaration's own readOnly is kept")
	assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	assert.JSONEq(t, `true`, string(entry.Value))

	assertBothFlagsAreVisibleNowhere(t, model, diags)
}

// assertBothFlagsAreVisibleNowhere pins the contradictory pairing in both its
// spellings: written on one schema, and written across a $ref that already
// carries the other flag. Each admits no lifecycle at all and each is reported,
// where declaring both used to lower exactly as readOnly alone did and say
// nothing (GitHub #276).
func assertBothFlagsAreVisibleNowhere(t *testing.T, model *ir.Model, diags []ir.Diagnostic) {
	t.Helper()
	for _, wire := range []string{"both", "bothViaRef"} {
		property := requireProperty(t, model, wire)
		assert.Equal(t, ir.Visibility{None: true}, property.Visibility,
			"readOnly and writeOnly both in force admit no lifecycle: %s", wire)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning},
			diagsAt(diags, diag.DisjointVisibility, "/components/schemas/S/properties/"+wire),
			"the contradiction is reported once, at the position that wrote it: %s", wire)
	}
}

func assertRecursive(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Node")])
	next := requireProperty(t, model, "next")
	assert.Equal(t, componentID("Node"), next.Type.Target, "self-reference terminates on the interned ID")
}

// assertMaps pins docs/ir/containers.md's line between the two map shapes: an
// object whose one member fact is its catch-all is a Map, carrying its value
// type and entry bounds, and a catch-all beside anything else is a Model's
// AdditionalProperties. An explicit `true` types the catch-all as the top type
// in either. `unevaluatedProperties: false` closes the object once composition
// is resolved only where no additionalProperties leaves it saying nothing, and
// beside patterns alone nothing types a key they miss.
func assertMaps(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	i64 := func(v int64) *int64 { return &v }
	for name, want := range map[string]*ir.Map{
		"OpenMap":    {Value: ir.TypeRef{Target: "type/primitive/integer"}},
		"AnyMap":     {Value: ir.TypeRef{Target: "type/primitive/any"}},
		"BoundedMap": {Value: ir.TypeRef{Target: "type/primitive/string"}, Constraints: &ir.Constraints{MinProperties: i64(1), MaxProperties: i64(10)}},
	} {
		mt := openapitest.RequireKind[*ir.Map](t, doc.Types[componentID(name)], "%s is a map and nothing else", name)
		assert.Nil(t, mt.Key, "%s has string keys", name)
		assert.Equal(t, want.Value, mt.Value, name)
		assert.Empty(t, cmp.Diff(want.Constraints, mt.Constraints), name)
	}
	pm := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("PatternMap")])
	require.NotNil(t, pm.AdditionalProperties)
	require.Len(t, pm.AdditionalProperties.Patterns, 1)
	assert.Equal(t, "^x-", pm.AdditionalProperties.Patterns[0].Pattern)
	assert.Equal(t, &ir.TypeRef{Target: "type/primitive/any"}, pm.AdditionalProperties.Value,
		"a key no pattern matches is unconstrained, so the top type")
	cpm := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("ClosedPatternMap")])
	require.NotNil(t, cpm.AdditionalProperties)
	assert.Nil(t, cpm.AdditionalProperties.Value, "a closure beside patterns admits no other key, so nothing types one")
	assert.Len(t, cpm.AdditionalProperties.Patterns, 1)
	assert.Equal(t, ir.AdditionalClosed, cpm.AdditionalPropertiesMode)
	rec := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("OpenRecord")])
	require.NotNil(t, rec.AdditionalProperties, "an explicit true is a catch-all, not an unwritten keyword")
	assert.Equal(t, &ir.TypeRef{Target: "type/primitive/any"}, rec.AdditionalProperties.Value)
	cr := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("ClosedRecord")])
	assert.Equal(t, ir.AdditionalClosed, cr.AdditionalPropertiesMode)
	ca := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("ClosedAfter")])
	assert.Equal(t, ir.AdditionalClosedAfterComposition, ca.AdditionalPropertiesMode)
	assert.Empty(t, ca.Unmodeled, "the model holds the closure, so nothing keeps it")
	cp := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("ClosedAfterPatterns")])
	assert.Equal(t, ir.AdditionalClosedAfterComposition, cp.AdditionalPropertiesMode)
	require.NotNil(t, cp.AdditionalProperties)
	assert.Nil(t, cp.AdditionalProperties.Value, "the source types no key the patterns miss")
	assert.Len(t, cp.AdditionalProperties.Patterns, 1)
	assertClosuresSayingNothing(t, doc)
}

// assertClosuresSayingNothing pins the maps' objects writing an
// unevaluatedProperties that additionalProperties beside it leaves saying
// nothing: additionalProperties alone says what each admits, and the keyword is
// kept with it.
func assertClosuresSayingNothing(t *testing.T, doc *ir.Document) {
	t.Helper()
	sayingNothing := map[string]string{
		"InertBesideAMap":    `{"additionalProperties":{"type":"integer"},"unevaluatedProperties":false}`,
		"InertBesideARecord": `{"additionalProperties":true,"unevaluatedProperties":{"type":"string"}}`,
		"ClosedTwice":        `{"additionalProperties":false,"unevaluatedProperties":false}`,
	}
	for name, want := range sayingNothing {
		entry := openapitest.RequireEntry(t, typeByName(doc, name).Common().Unmodeled, "openapi:unevaluated")
		assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, name)
		assert.Equal(t, want, string(entry.Value), name)
	}
	mt := openapitest.RequireKind[*ir.Map](t, typeByName(doc, "InertBesideAMap"),
		"a closure saying nothing leaves a map a map")
	assert.Equal(t, ir.TypeRef{Target: "type/primitive/integer"}, mt.Value)
	rec := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "InertBesideARecord"))
	assert.Empty(t, rec.AdditionalPropertiesMode, "open: its catch-all evaluates every other key")
	require.NotNil(t, rec.AdditionalProperties)
	assert.Equal(t, &ir.TypeRef{Target: "type/primitive/any"}, rec.AdditionalProperties.Value)
	twice := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "ClosedTwice"))
	assert.Equal(t, ir.AdditionalClosed, twice.AdditionalPropertiesMode, "the stronger closure is kept")
}

// assertTuples pins what each prefixItems tuple admits past its elements and
// the bounds beside them (GitHub #597). `items: false` closes a tuple, and so
// does an unevaluatedItems false nothing else evaluates past the head, and a
// typed rest is lowered into the type graph as a List's items is, at the same
// pointer and under the same hint. All of it is modeled, so no tuple keeps
// anything beside itself or reports a degradation. An unevaluatedItems an items
// leaves saying nothing, or one beside contains, is kept, the first with that
// items.
func assertTuples(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	i64 := func(v int64) *int64 { return &v }
	pair := []ir.TypeRef{{Target: "type/primitive/string"}, {Target: "type/primitive/integer"}}
	restID := ir.TypeID("type/anonymous/components/schemas/PairWithRest/items")
	for _, tc := range []struct {
		name     string
		elements []ir.TypeRef
		rest     ir.TypeID // "" = no element may follow
		bounds   *ir.Constraints
	}{
		{"ClosedPair", pair, "", nil},
		{"Pair", pair, "type/primitive/any", nil},
		{"PairWithRest", pair[:1], restID, nil},
		{"ExactPair", pair, "", &ir.Constraints{MinItems: i64(2)}},
		{"BoundedClosedPair", pair, "", &ir.Constraints{MinItems: i64(1), MaxItems: i64(2), UniqueItems: true}},
	} {
		tup := openapitest.RequireKind[*ir.Tuple](t, doc.Types[componentID(tc.name)], "%s: prefixItems hoists a Tuple", tc.name)
		assert.Equal(t, tc.elements, tup.ElementTypes, tc.name)
		if tc.rest == "" {
			assert.Nil(t, tup.Rest, "%s: no element may follow the head", tc.name)
		} else if assert.NotNil(t, tup.Rest, tc.name) {
			assert.Equal(t, tc.rest, tup.Rest.Target, tc.name)
		}
		assert.Equal(t, tc.bounds, tup.Constraints, tc.name)
		assert.Empty(t, tup.Unmodeled, "%s: a modeled rest keeps nothing beside it", tc.name)
		assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+tc.name), tc.name)
	}

	rest := openapitest.RequireKind[*ir.Model](t, doc.Types[restID], "the inline rest is hoisted at its own pointer")
	assert.Equal(t, "pair_with_rest_item", rest.Name.Hint, "named as a List's items would be")
	_, ok := propertyByWire(rest, "flag")
	assert.True(t, ok, "the rest's own properties reach the IR")

	for name, want := range map[string]string{
		"InertPair": `{"items":true,"unevaluatedItems":false}`,
		"InertList": `{"items":{"type":"string"},"unevaluatedItems":{"type":"integer"}}`,
		"LiveList":  `{"unevaluatedItems":false}`,
	} {
		entry := openapitest.RequireEntry(t, typeByName(doc, name).Common().Unmodeled, "openapi:unevaluated")
		assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, name)
		assert.Equal(t, want, string(entry.Value), name)
		assert.Contains(t, diagsAt(diags, "openapi/validation-only-keyword", "/components/schemas/"+name),
			ir.SeverityInfo, name)
	}
	sayingNothing := openapitest.RequireKind[*ir.Tuple](t, typeByName(doc, "InertPair"))
	if assert.NotNil(t, sayingNothing.Rest) {
		assert.Equal(t, ir.TypeID("type/primitive/any"), sayingNothing.Rest.Target, "items, not the entry saying nothing, says what may follow")
	}
	// Nothing beside a live unevaluatedItems false evaluates an element past
	// the head, so it is typed as items false is, and kept nowhere (GitHub
	// #1883); beside contains, which the IR does not type, it stays kept.
	live := openapitest.RequireKind[*ir.Tuple](t, typeByName(doc, "LivePair"))
	assert.Nil(t, live.Rest, "no element follows the head")
	assert.NotContains(t, live.Unmodeled, "openapi:unevaluated")
}

func assertLiteralConst(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	literal := openapitest.RequireKind[*ir.Literal](t, doc.Types[componentID("Version")], "const hoists a Literal")
	assert.Equal(t, ir.ValueString, literal.Value.Kind)
	assert.Equal(t, "v1", literal.Value.String)

	// An unrepresentable const still hoists a node, and a node that admits any
	// value is the only honest one: a Literal here would have to invent a value.
	_, ok := doc.Types[componentID("Opaque")].(*ir.Any)
	assert.True(t, ok, "an unconvertible const hoists the top type; got %T", doc.Types[componentID("Opaque")])
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Opaque"),
		"degrading a declared value is a warning, not left unreported")
}

// assertUnreferencedComponents pins GitHub #616: every component entry no
// lowering followed a reference to is kept verbatim on the document, under the
// section and name it was declared with, while the entries the paths do name,
// a response and the link it names, lower as they always did. No matrix row:
// the case is a preservation claim.
func assertUnreferencedComponents(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for _, section := range []string{
		"responses", "parameters", "examples", "requestBodies",
		"headers", "links", "callbacks", "pathItems", "mediaTypes",
	} {
		key := "openapi:components/" + section + "/Unused"
		entry := openapitest.RequireEntry(t, doc.Unmodeled, key,
			"%s is kept verbatim; got %v", section, slices.Sorted(maps.Keys(doc.Unmodeled)))
		assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
		assert.Equal(t, "/components/"+section+"/Unused", string(entry.Provenance.Pointer),
			"the entry is located at its own declaration, not at the carrier holding it")
	}
	assert.NotContains(t, doc.Unmodeled, "openapi:components/responses/Used",
		"an entry a reference reaches is lowered, not also kept verbatim")
	assert.NotContains(t, doc.Unmodeled, "openapi:components/links/Next",
		"a link the lowered response's links map names is followed, so it lowers rather than being kept")

	operation := openapitest.FindOperation(t, doc, "getA")
	require.Len(t, operation.Responses, 1)
	assert.Equal(t, "reached from the paths", operation.Responses[0].Docs.Description)
	require.Len(t, operation.Responses[0].Links, 1, "the link the response names lowers onto it")
	assert.Equal(t, operation.ID, operation.Responses[0].Links[0].Operation)
	assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey))
}

// assertTitleHints covers a schema's title as the hint of the node it lowers
// to: a union branch's, the variant's name too, beside a $ref or in its
// allOf's entry, an owner's schema's and a property's, the positions beneath
// composing from it. A component and a $defs entry keep their keys, and a
// branch whose title another branch's or a component's name shares keeps its
// position.
func assertTitleHints(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	lookup := openapitest.RequireKind[*ir.Union](t, doc.Types[componentID("Lookup")])
	variants := make([]string, 0, len(lookup.Variants))
	for _, variant := range lookup.Variants {
		variants = append(variants, variant.Name.Hint)
	}
	assert.Equal(t, []string{"by_name", "by_id", "variant_2", "variant_3", "variant_4", "indoor_pet", "premium_pet"},
		variants)

	holder := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Holder")])
	assert.Equal(t, "holder", holder.Name.Canonical, "a component keeps its key")
	assert.Equal(t, "Not The Name", holder.Docs.Summary, "the title stays the summary")

	for id, hint := range map[ir.TypeID]string{
		"type/anonymous/components/schemas/Lookup/oneOf/0":                                   "by_name",
		"type/anonymous/components/schemas/Lookup/oneOf/0/properties/tags/items":             "tags_item",
		"type/anonymous/components/schemas/Lookup/oneOf/2":                                   "variant_2",
		"type/anonymous/components/schemas/Holder/properties/address":                        "postal_address",
		"type/anonymous/components/schemas/Holder/properties/address/properties/lines/items": "lines_item",
		"type/anonymous/components/schemas/Holder/properties/points":                         "point_list",
		"type/anonymous/components/schemas/Holder/properties/points/items":                   "point_list_item",
		"type/anonymous/components/schemas/Holder/$defs/Local":                               "local",
		"type/anonymous/paths/~1lookups/post/requestBody/content/application~1json/schema":   "new_lookup",
	} {
		node := openapitest.RequireEntry(t, doc.Types, id, "no node at %s", id)
		assert.Equal(t, hint, node.Common().Name.Hint, "%s", id)
	}
	address := doc.Types["type/anonymous/components/schemas/Holder/properties/address"]
	assert.Equal(t, "Postal Address", address.Common().Docs.Summary, "the title stays the summary")
}
