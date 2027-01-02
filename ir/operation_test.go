// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestOperation_ZeroValueShape pins Operation's omitempty contract. Name,
// Docs, OneWay, Idempotency, Bindings, and Provenance carry no omitempty
// because every operation has a naming, docs, a one-way flag, an idempotency
// classification, a (possibly empty) bindings struct, and provenance. Auth
// carries omitzero rather than omitempty for the same reason as Service.Auth
// and Server.Auth: an empty non-nil slice ("explicitly public") must differ
// from nil ("inherit the service default"), so nil Auth omits the key
// entirely rather than writing null.
func TestOperation_ZeroValueShape(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.Operation{},
		`{"name":{},"docs":{},"oneWay":false,"idempotency":{},"bindings":{},"provenance":{"source":0}}`)
}

// TestOperation_PopulatedRoundTrip pins that a fully populated Operation —
// request/response payloads, errors, streaming, pagination, long-running
// semantics, idempotency, auth override, visibility overrides, and bindings —
// round-trips.
func TestOperation_PopulatedRoundTrip(t *testing.T) {
	t.Parallel()
	want := ir.Operation{
		ID:           "operation/openapi/paths/~1users/get",
		Name:         populatedNaming(),
		Docs:         populatedDocs(),
		Deprecation:  populatedDeprecation(),
		Availability: populatedAvailability(),
		Stability:    ir.StabilityBeta,
		Params: []ir.Parameter{
			{Name: ir.Naming{Source: "limit"}, Type: populatedTypeRef(), Required: true},
			{Name: ir.Naming{Source: "offset"}, Type: populatedTypeRef(), Required: false},
		},
		ParamChoices: []ir.ParamChoice{{
			Name:     ir.Naming{Source: "paging"},
			Required: true,
			Variants: []ir.ParamVariant{
				{Name: ir.Naming{Source: "by_limit"}, Params: []ir.ParameterID{"parameter/x/limit"}},
				{Name: ir.Naming{Source: "by_offset"}, Params: []ir.ParameterID{"parameter/x/offset"}},
			},
		}},
		Request: &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: populatedTypeRef()}}},
		Responses: []ir.Response{
			{
				Name:       ir.Naming{Source: "ok"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 200, To: 200}}},
				Payload:    &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: populatedTypeRef()}}},
			},
			{
				Name:       ir.Naming{Source: "accepted"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 202, To: 202}}},
			},
		},
		Errors: []ir.ErrorCase{
			{
				Name:       ir.Naming{Source: "client_error"},
				Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 400, To: 499}}},
				Payload:    errorPayload(),
				Headers:    []ir.Header{{ID: "property/retry-after", Name: ir.Naming{Source: "Retry-After"}, Type: populatedTypeRef()}},
				Fault:      "client",
			},
		},
		Default: &ir.Response{
			Name:       ir.Naming{Source: "default"},
			Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 0, To: 0}}},
			Payload:    errorPayload(),
		},
		Streaming: ir.StreamingBidirectional,
		RequestStream: &ir.StreamDetail{
			Events:         &ir.TypeRef{Target: "type/req-events"},
			RequiresLength: true,
		},
		ResponseStream: &ir.StreamDetail{
			Events: &ir.TypeRef{Target: "type/resp-events"},
		},
		Pagination: &ir.Pagination{
			Strategy:    ir.PageStrategyCursor,
			InputCursor: &ir.InputPath{Param: new(ir.ParameterID("parameter/x/cursor"))},
			Items:       &ir.PropertyPath{Segments: []ir.PropertyID{"property/items"}},
			NextCursor:  &ir.PropertyPath{Segments: []ir.PropertyID{"property/nextCursor"}},
		},
		LongRunning: &ir.LongRunning{
			FinalStateVia: "operation-location",
			ResultPath:    &ir.PropertyPath{Segments: []ir.PropertyID{"property/result"}},
		},
		Idempotency: ir.Idempotency{Kind: ir.IdempotencyToken, TokenParam: "parameter/x/idempotency-key"},
		Servers:     []ir.ServerID{"server/openapi/paths/~1users/get/servers/0"},
		Auth: []ir.AuthRequirement{
			{Schemes: []ir.SchemeUse{{Scheme: "auth/apiKey"}}},
		},
		Tags:                 []string{"users", "public"},
		ParameterVisibility:  []ir.Lifecycle{ir.LifecycleCreate},
		ReturnTypeVisibility: []ir.Lifecycle{ir.LifecycleRead},
		OverloadOf:           new(ir.OperationID("operation/base")),
		Bindings:             ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "GET", URITemplate: "/users"}}},
		Examples: []ir.Example{
			{Name: "ex1", Input: &ir.ScenarioInput{Body: &ir.Value{Kind: ir.ValueString, String: "in"}}, Output: &ir.Value{Kind: ir.ValueString, String: "out"}},
		},
		Unmodeled:  populatedUnmodeled(),
		Provenance: populatedProvenance(),
	}
	assertNoFieldZero(t, want, zeroField{"OneWay", "mutually exclusive with the responses the " +
		"fixture sets, which validate rejects beside it; it carries no omitempty, so " +
		"TestOperation_ZeroValueShape pins its key"})
	assertRoundTrip(t, want)
}

// TestStreamingMode_Constants pins the on-disk spelling of every StreamingMode
// value, including the empty-string "none" state.
func TestStreamingMode_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.StreamingMode]string{
		ir.StreamingNone:          "",
		ir.StreamingClient:        "client",
		ir.StreamingServer:        "server",
		ir.StreamingBidirectional: "bidirectional",
	}, "none")
}

// TestStreamingMode_TiesToConstBlock holds Valid to the package's declarations
// rather than a list, the empty mode among them. A mode added without teaching
// Valid fails here, not as a spurious ir/unknown-streaming-mode on a document
// that states it correctly.
func TestStreamingMode_TiesToConstBlock(t *testing.T) {
	t.Parallel()
	declared := declaredConstsOfType(t, "StreamingMode")
	require.NotEmpty(t, declared, "the ir sources must declare StreamingMode constants")
	for _, declaredConst := range declared {
		assert.True(t, ir.StreamingMode(declaredConst.Value).Valid(), "declared mode %q must be Valid", declaredConst.Value)
	}
}

// TestStreamingMode_UnknownIsInvalid pins the other direction: Valid rejects a
// mode no const declares, the spelling the empty mode replaced among them.
func TestStreamingMode_UnknownIsInvalid(t *testing.T) {
	t.Parallel()
	for _, mode := range []ir.StreamingMode{"none", "Server", "duplex"} {
		assert.False(t, mode.Valid(), "%q", mode)
	}
}

// TestPageStop_TiesToConstBlock holds Valid to the package's declarations
// rather than a list. A condition added without teaching Valid fails here, not
// as a spurious ir/unknown-page-stop on a document that states it correctly.
func TestPageStop_TiesToConstBlock(t *testing.T) {
	t.Parallel()
	declared := declaredConstsOfType(t, "PageStop")
	require.NotEmpty(t, declared, "the ir sources must declare PageStop constants")
	for _, declaredConst := range declared {
		assert.True(t, ir.PageStop(declaredConst.Value).Valid(), "declared condition %q must be Valid", declaredConst.Value)
	}
}

// TestPageStop_UnknownIsInvalid pins the other direction: Valid rejects a
// condition no const declares, the empty one and another casing among them.
func TestPageStop_UnknownIsInvalid(t *testing.T) {
	t.Parallel()
	for _, stop := range []ir.PageStop{"", "Empty", "no-next", "never"} {
		assert.False(t, stop.Valid(), "%q", stop)
	}
}

// TestStability_Constants pins the on-disk spelling of every Stability value,
// including the empty string that states none.
func TestStability_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.Stability]string{
		ir.StabilityUnstated: "",
		ir.StabilityAlpha:    "alpha",
		ir.StabilityBeta:     "beta",
		ir.StabilityStable:   "stable",
	}, "unstated")
}

// TestStability_TiesToConstBlock keeps Valid to the const block, read from the
// ir package's declarations: a tier added without teaching Valid about it fails
// here, not as a spurious ir/unknown-stability on a document that spells it
// correctly.
func TestStability_TiesToConstBlock(t *testing.T) {
	t.Parallel()
	declared := declaredConstsOfType(t, "Stability")
	require.NotEmpty(t, declared, "the ir sources must declare Stability constants")
	for _, declaredConst := range declared {
		assert.True(t, ir.Stability(declaredConst.Value).Valid(), "declared tier %q must be Valid", declaredConst.Value)
	}
}

// TestStability_UnknownIsInvalid pins the other direction, with the spellings a
// compiler reading a source's own vocabulary would write by hand: each is a word
// a source uses, none is a tier the IR declares.
func TestStability_UnknownIsInvalid(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"preview", "generally-available", "GA", "Beta", "deprecated"} {
		assert.False(t, ir.Stability(word).Valid(), word)
	}
}

// TestIdempotencyKind_Constants pins the on-disk spelling of every
// IdempotencyKind value, including the empty-string "unknown" state.
func TestIdempotencyKind_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.IdempotencyKind]string{
		ir.IdempotencyUnknown:    "",
		ir.IdempotencySafe:       "safe",
		ir.IdempotencyIdempotent: "idempotent",
		ir.IdempotencyToken:      "idempotency_token",
	}, "unknown")
}

// TestPageStrategy_Constants pins the on-disk spelling of every PageStrategy
// value.
func TestPageStrategy_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.PageStrategy]string{
		ir.PageStrategyCursor:     "cursor",
		ir.PageStrategyOffset:     "offset",
		ir.PageStrategyPage:       "page",
		ir.PageStrategyLinkHeader: "link_header",
		ir.PageStrategyNextLink:   "next_link",
		ir.PageStrategyToken:      "token",
	}, "unspecified")
}

// TestParameter_JSONContract pins Parameter's omitempty contract — ID, Name,
// Type, Required, Docs, Secret, and Provenance carry no omitempty since every
// parameter has an identity, a naming, a type, a required flag, a docs object, a
// redaction flag, and a declaring position; everything else is optional — and
// that a fully populated Parameter round-trips.
func TestParameter_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Parameter{},
		`{"id":"","name":{},"type":{"target":"","nullable":false},"required":false,"docs":{},`+
			`"secret":false,"provenance":{"source":0}}`,
		ir.Parameter{
			ID:           "parameter/openapi/paths/~1items/get/parameters/id/query",
			Name:         populatedNaming(),
			Type:         populatedTypeRef(),
			Required:     true,
			Default:      &ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("10")},
			Constraints:  populatedConstraints(),
			Encoding:     &ir.Encoding{Name: "http-date"},
			ValueFrom:    &ir.PropertyPath{Location: "header", Segments: []ir.PropertyID{"property/x"}},
			Docs:         populatedDocs(),
			Deprecation:  populatedDeprecation(),
			Availability: populatedAvailability(),
			Secret:       true,
			Examples: []ir.Example{
				{Name: "ex1", Value: &ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("1")}},
				{Name: "ex2", Value: &ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("2")}},
			},
			Unmodeled:  populatedUnmodeled(),
			Provenance: populatedProvenance(),
		})
}

// TestPayload_JSONContract pins Payload's omitempty contract (every field is
// optional) and that a fully populated Payload round-trips, its several
// media-type contents all kept per the "no primary-response selection"
// invariant.
func TestPayload_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Payload{}, `{}`, ir.Payload{
		Contents: []ir.Content{
			{MediaType: "application/json", Type: populatedTypeRef()},
			{MediaType: "application/xml", Type: populatedTypeRef()},
		},
		Required:  new(true),
		Docs:      populatedDocs(),
		Unmodeled: populatedUnmodeled(),
	})
}

// TestPayload_RequiredIsTriState pins the reason Required is a pointer: the
// three states must survive the wire as three, so a consumer never has to read
// a missing key as a value. omitempty on a *bool drops only nil, so an optional
// body still says so out loud instead of looking like a format that cannot
// express optionality at all.
func TestPayload_RequiredIsTriState(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	for _, tc := range []struct {
		name string
		in   *bool
		want string
	}{
		{"unstated", nil, `{}`},
		{"optional", &no, `{"required":false}`},
		{"mandatory", &yes, `{"required":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := ir.Payload{Required: tc.in}
			assertZeroValueShape(t, payload, tc.want)
			assertRoundTrip(t, payload)
		})
	}
}

// TestPayload_DocsIsOmittedWhenEmpty pins Payload.Docs' shape: a value, as
// every other Docs member is, but omitted when it says nothing.
func TestPayload_DocsIsOmittedWhenEmpty(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   ir.Docs
		want string
	}{
		{"undocumented", ir.Docs{}, `{}`},
		{"documented", ir.Docs{Description: "the body"}, `{"docs":{"description":"the body"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := ir.Payload{Docs: tc.in}
			assertZeroValueShape(t, payload, tc.want)
			assertRoundTrip(t, payload)
		})
	}
}

// TestContent_JSONContract pins Content's omitempty contract — Type carries
// no omitempty, every other field is optional — and that a fully populated
// Content — a stream and its item schema, per-part and catch-all encodings, and
// file info —
// round-trips.
func TestContent_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Content{}, `{"type":{"target":"","nullable":false}}`, ir.Content{
		MediaType:    "multipart/form-data",
		SchemaFormat: "application/vnd.apache.avro+json",
		Type:         populatedTypeRef(),
		Stream:       &ir.ContentStream{Inferred: "streaming-inference"},
		Item:         &ir.TypeRef{Target: "type/item"},
		ItemEncoding: &ir.PartEncoding{ContentTypes: []string{"application/json"}, RepeatsPerArrayItem: true},
		Encoding: map[ir.PropertyID]ir.PartEncoding{
			"property/file": {HasFilename: true, RepeatsPerArrayItem: true},
			"property/name": {Style: "form"},
		},
		CatchAllEncoding: map[ir.TypeID]ir.CatchAllParts{
			"type/open": {Value: &ir.PartEncoding{RepeatsPerArrayItem: true}, Patterns: map[string]ir.PartEncoding{"^f_": {HasFilename: true}}},
		},
		File: &ir.FileInfo{IsText: true, ContentTypes: []string{"text/plain"}},
		Examples: []ir.Example{
			{Name: "ex1", Value: &ir.Value{Kind: ir.ValueString, String: "v1"}},
		},
		Docs:      ir.Docs{Summary: "One form.", Description: "The body as a form."},
		Unmodeled: populatedUnmodeled(),
		Inferred:  "extension-promotion",
	})
}

// TestContent_EncodingDeterministic pins Class C for Content's Encoding map:
// it must marshal with keys in sorted order on every run.
func TestContent_EncodingDeterministic(t *testing.T) {
	t.Parallel()
	content := ir.Content{
		Type: populatedTypeRef(),
		Encoding: map[ir.PropertyID]ir.PartEncoding{
			"z-part": {Style: "z"}, "m-part": {Style: "m"}, "a-part": {Style: "a"},
			"q-part": {Style: "q"}, "b-part": {Style: "b"},
		},
	}
	got := assertDeterministicMarshal(t, content)
	assert.Contains(t, got, `"a-part"`)
	aIdx, bIdx := strings.Index(got, `"a-part"`), strings.Index(got, `"b-part"`)
	mIdx, qIdx := strings.Index(got, `"m-part"`), strings.Index(got, `"q-part"`)
	zIdx := strings.Index(got, `"z-part"`)
	assert.True(t, aIdx < bIdx && bIdx < mIdx && mIdx < qIdx && qIdx < zIdx, "map keys must appear in sorted order: %s", got)
}

// TestContent_ItemEncodingSingular pins that ItemEncoding encodes as one bare
// object rather than a keyed envelope: it states the encoding of every item of
// a sequential stream, so it is singular like the Item it encodes.
func TestContent_ItemEncodingSingular(t *testing.T) {
	t.Parallel()
	content := ir.Content{
		Type:         populatedTypeRef(),
		ItemEncoding: &ir.PartEncoding{RepeatsPerArrayItem: true, Style: "a"},
	}
	got := assertDeterministicMarshal(t, content)
	var members map[string]jsontext.Value
	require.NoError(t, json.Unmarshal([]byte(got), &members))
	assert.JSONEq(t, `{"repeatsPerArrayItem":true,"hasFilename":false,"style":"a","allowReserved":false}`, string(members["itemEncoding"]))
}

// TestContentStream_JSONContract pins ContentStream's omitempty contract: a
// declared stream encodes as an empty object, which Content.Stream's omitzero
// keeps apart from no stream at all, and a fully populated one round-trips.
func TestContentStream_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.ContentStream{}, `{}`, ir.ContentStream{Inferred: "streaming-inference"})
	declared := ir.Content{Type: populatedTypeRef(), Stream: &ir.ContentStream{}}
	assert.Contains(t, assertDeterministicMarshal(t, declared), `"stream":{}`)
	assertRoundTrip(t, declared)
}

// TestPartEncoding_JSONContract pins PartEncoding's omitempty contract —
// RepeatsPerArrayItem, HasFilename and AllowReserved are plain bools that must
// always serialize as declared facts ("does not repeat", "carries no filename",
// "escapes reserved characters") — and that a fully populated PartEncoding
// round-trips.
func TestPartEncoding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.PartEncoding{}, `{"repeatsPerArrayItem":false,"hasFilename":false,"allowReserved":false}`, ir.PartEncoding{
		ContentTypes:        []string{"image/png", "image/jpeg"},
		Headers:             []ir.Header{populatedHeader()},
		RepeatsPerArrayItem: true,
		HasFilename:         true,
		Inferred:            "binary-inference",
		Style:               "form",
		Explode:             new(false),
		AllowReserved:       true,
	})
}

// TestFileInfo_JSONContract pins FileInfo's omitempty contract (IsText is a
// plain bool that always serializes as a declared fact, "binary by default")
// and that a fully populated FileInfo round-trips.
func TestFileInfo_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.FileInfo{}, `{"isText":false}`, ir.FileInfo{
		IsText:             true,
		Contents:           &ir.TypeRef{Target: "type/primitive/string"},
		ContentTypes:       []string{"image/png", "image/jpeg"},
		ContentTypeDefault: "image/png",
		FilenameLocation:   "header",
		FilenameWireName:   "X-Filename",
		Inferred:           "binary-inference",
	})
}

// TestResponse_JSONContract pins Response's omitempty contract (Name,
// Conditions, and Docs carry no omitempty; every other field is optional)
// and that a fully populated Response — status-code source, headers, and
// status-code member path — round-trips.
func TestResponse_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Response{}, `{"name":{},"conditions":{},"docs":{}}`, ir.Response{
		Name:               ir.Naming{Source: "ok"},
		Conditions:         ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 200, To: 200}, {From: 202, To: 202}}},
		Payload:            &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: populatedTypeRef()}}},
		Headers:            []ir.Header{populatedHeader()},
		StatusCodeProperty: &ir.PropertyPath{Segments: []ir.PropertyID{"property/status"}},
		Links:              []ir.OperationLink{populatedOperationLink()},
		Docs:               populatedDocs(),
		Unmodeled:          populatedUnmodeled(),
	})
}

// TestResponseConditions_JSONContract pins ResponseConditions' omitempty
// contract (StatusCodes is optional, "empty = unconditional") and that a
// populated ResponseConditions round-trips with its ranges in source order.
func TestResponseConditions_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.ResponseConditions{}, `{}`,
		ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 400, To: 499}, {From: 500, To: 599}}})
}

// TestStatusRange_ZeroValueShape pins StatusRange's contract that both bounds
// carry no omitempty: {0,0} is the meaningful "default/catch-all" range per
// the source comment, distinct from the field being absent.
func TestStatusRange_ZeroValueShape(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.StatusRange{}, `{"from":0,"to":0}`)
}

// TestStatusRange_PopulatedRoundTrip pins that a populated StatusRange
// round-trips, and that the {0,0} default/catch-all range is distinguishable
// from an explicit 200-200 range.
func TestStatusRange_PopulatedRoundTrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want ir.StatusRange
	}{
		{name: "default catch-all", want: ir.StatusRange{From: 0, To: 0}},
		{name: "single code", want: ir.StatusRange{From: 200, To: 200}},
		{name: "range", want: ir.StatusRange{From: 400, To: 499}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertRoundTrip(t, tt.want)
		})
	}
}

// TestErrorCase_JSONContract pins ErrorCase's omitempty contract (Name,
// Conditions, and Docs carry no omitempty; every other field is optional)
// and that a fully populated ErrorCase — the four response fields it shares
// with ir.Response, fault classification, retryable/throttling tri-state
// pointers — round-trips.
func TestErrorCase_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.ErrorCase{},
		`{"name":{},"conditions":{},"docs":{}}`,
		ir.ErrorCase{
			Name:       ir.Naming{Source: "too_many_requests", Hint: "429"},
			Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 429, To: 429}}},
			Payload: &ir.Payload{Contents: []ir.Content{
				{MediaType: "application/json", Type: populatedTypeRef()},
				{MediaType: "application/problem+json", Type: populatedTypeRef()},
			}},
			Headers:    []ir.Header{{ID: "property/retry-after", Name: ir.Naming{Source: "Retry-After"}, Type: populatedTypeRef()}},
			Fault:      "client",
			Retryable:  new(true),
			Throttling: new(false),
			Links:      []ir.OperationLink{populatedOperationLink()},
			Docs:       populatedDocs(),
			Unmodeled:  populatedUnmodeled(),
			Inferred:   "extension-promotion",
		})
}

// TestStreamDetail_JSONContract pins StreamDetail's contract that
// RequiresLength carries no omitempty ("no minimum length requirement" is a
// declared fact, not an absence) and that a fully populated StreamDetail
// round-trips.
func TestStreamDetail_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.StreamDetail{}, `{"requiresLength":false}`, ir.StreamDetail{
		Events:         &ir.TypeRef{Target: "type/events", Nullable: true},
		Initial:        &ir.TypeRef{Target: "type/initial"},
		RequiresLength: true,
		Terminator:     new("[DONE]"),
		Condition: &ir.StreamCondition{
			Input: ir.InputPath{Segments: []ir.PropertyID{"property/stream"}},
			Value: ir.Value{Kind: ir.ValueBool, Bool: true},
		},
	})
}

// TestIdempotency_ZeroValueShape pins Idempotency's omitempty contract: both
// fields are optional (TokenParam is set only for the token kind).
func TestIdempotency_ZeroValueShape(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.Idempotency{}, `{}`)
}

// TestIdempotency_PopulatedRoundTrip pins that a populated Idempotency
// round-trips for each kind, including the token kind's TokenParam.
func TestIdempotency_PopulatedRoundTrip(t *testing.T) {
	t.Parallel()
	tests := map[string]ir.Idempotency{
		"safe":       {Kind: ir.IdempotencySafe},
		"idempotent": {Kind: ir.IdempotencyIdempotent},
		"token":      {Kind: ir.IdempotencyToken, TokenParam: "parameter/x/idempotency-key"},
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertRoundTrip(t, want)
		})
	}
}

// TestPagination_JSONContract pins Pagination's contract that IsInferred
// carries no omitempty — whether a pagination scheme was declared or
// heuristically detected is always a fact worth recording
// (docs/ir/interaction-patterns.md), never an absence — and that a fully
// populated Pagination — every navigation-link path — round-trips.
func TestPagination_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Pagination{}, `{"isInferred":false}`, ir.Pagination{
		Strategy:    ir.PageStrategyCursor,
		IsInferred:  true,
		InputCursor: &ir.InputPath{Param: new(ir.ParameterID("parameter/x/cursor")), Segments: []ir.PropertyID{"property/cursor"}},
		InputLimit:  &ir.InputPath{Param: new(ir.ParameterID("parameter/x/limit"))},
		Items:       &ir.PropertyPath{Segments: []ir.PropertyID{"property/items"}},
		NextCursor:  &ir.PropertyPath{Segments: []ir.PropertyID{"property/nextCursor"}},
		HasMore:     &ir.PropertyPath{Segments: []ir.PropertyID{"property/hasMore"}},
		NextLink:    &ir.PropertyPath{Segments: []ir.PropertyID{"property/nextLink"}},
		PrevLink:    &ir.PropertyPath{Segments: []ir.PropertyID{"property/prevLink"}},
		FirstLink:   &ir.PropertyPath{Segments: []ir.PropertyID{"property/firstLink"}},
		LastLink:    &ir.PropertyPath{Segments: []ir.PropertyID{"property/lastLink"}},
		TotalCount:  &ir.PropertyPath{Segments: []ir.PropertyID{"property/totalCount"}},
		TotalPages:  &ir.PropertyPath{Segments: []ir.PropertyID{"property/totalPages"}},
		Stop:        []ir.PageStop{ir.PageStopNoNext, ir.PageStopShort, ir.PageStopNoMore},
	})
}

// TestPropertyPath_JSONContract pins PropertyPath's omitempty contract (every
// field is optional; nil Root = context-determined, per the source comment) and
// that a fully populated PropertyPath — rooted at an explicit type, addressed
// into a header — round-trips with its segments in walk order.
func TestPropertyPath_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.PropertyPath{}, `{}`, ir.PropertyPath{
		Root:     &ir.TypeRef{Target: "type/response"},
		Location: "header",
		Segments: []ir.PropertyID{"property/outer", "property/inner"},
	})
}

// TestInputPath_JSONContract pins InputPath's omitempty contract (both fields
// are optional) and that a populated InputPath round-trips with its segments
// in walk order.
func TestInputPath_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.InputPath{}, `{}`,
		ir.InputPath{Param: new(ir.ParameterID("parameter/x/filter")), Segments: []ir.PropertyID{"property/outer", "property/inner"}})
}

// TestLongRunning_JSONContract pins LongRunning's omitempty contract (every
// field is optional) and that a fully populated LongRunning — polling and
// final operation references, polling/final types, and result path —
// round-trips.
func TestLongRunning_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.LongRunning{}, `{}`, ir.LongRunning{
		FinalStateVia:    "operation-location",
		PollingOperation: new(ir.OperationID("operation/poll")),
		FinalOperation:   new(ir.OperationID("operation/final")),
		PollingType:      &ir.TypeRef{Target: "type/status-monitor"},
		FinalType:        &ir.TypeRef{Target: "type/final-result"},
		ResultPath:       &ir.PropertyPath{Segments: []ir.PropertyID{"property/result"}},
	})
}
