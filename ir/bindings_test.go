// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestOperationBindings_JSONContract pins OperationBindings' omitempty contract
// — every protocol binding is a pointer or slice that is nil when the operation
// does not speak that protocol, so the zero value (no bindings at all) marshals
// to an empty object — and that an OperationBindings carrying every protocol
// binding simultaneously — legal per the source comment ("a Smithy service
// exposed over both HTTP and RPC") — round-trips.
func TestOperationBindings_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.OperationBindings{}, `{}`, ir.OperationBindings{
		HTTP: []ir.HTTPBinding{
			{Method: "GET", URITemplate: "/users"},
			{Method: "POST", URITemplate: "/users", SharedRoute: true},
		},
		RPC:     &ir.RPCBinding{System: "grpc", FullMethod: "/pkg.Service/Method"},
		Message: &ir.MessageBinding{Channel: "c/x", Direction: ir.MessageDirectionSend},
		GraphQL: &ir.GraphQLBinding{Kind: "query", FieldPath: []string{"users", "list"}},
		OTP:     &ir.OTPBinding{Behaviour: "gen_server", Kind: "call"},
	})
}

// TestOperationBindings_Inbound holds Inbound to a request the API sends: any
// HTTP binding marking one, whether before or after a client binding,
// whatever its kind and with no webhook name, and no other binding.
func TestOperationBindings_Inbound(t *testing.T) {
	t.Parallel()
	client := ir.HTTPBinding{Method: "POST", URITemplate: "/orders"}
	tests := []struct {
		name     string
		bindings ir.OperationBindings
		want     bool
	}{
		{"no-binding", ir.OperationBindings{}, false},
		{"client", ir.OperationBindings{HTTP: []ir.HTTPBinding{client}}, false},
		{"webhook", ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "POST", Inbound: ir.HTTPInboundWebhook, WebhookName: "order"}}}, true},
		{"webhook-without-name", ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "POST", Inbound: ir.HTTPInboundWebhook}}}, true},
		{"callback", ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "POST", Inbound: ir.HTTPInboundCallback}}}, true},
		{"inbound-after-client", ir.OperationBindings{HTTP: []ir.HTTPBinding{client, {Method: "POST", Inbound: ir.HTTPInboundCallback}}}, true},
		{"inbound-before-client", ir.OperationBindings{HTTP: []ir.HTTPBinding{{Method: "POST", Inbound: ir.HTTPInboundCallback}, client}}, true},
		{"message-and-rpc", ir.OperationBindings{
			Message: &ir.MessageBinding{Channel: "c/x", Direction: ir.MessageDirectionReceive},
			RPC:     &ir.RPCBinding{System: "grpc", FullMethod: "/pkg.Service/Method"},
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.bindings.Inbound())
		})
	}
}

// TestHTTPBinding_JSONContract pins HTTPBinding's omitempty contract —
// SharedRoute and ChecksumRequired are plain bools that must always serialize
// as declared facts ("not shared", "no checksum required"), while every other
// field stays optional, Inbound among them, whose absence is an operation the
// client sends — and that a fully
// populated HTTPBinding — param bindings, content types, response body path,
// success-status map, compression, PATCH optionality override, and callbacks —
// round-trips.
func TestHTTPBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.HTTPBinding{},
		`{"sharedRoute":false,"checksumRequired":false}`,
		ir.HTTPBinding{
			Method:      "PATCH",
			URITemplate: "/users/{id}",
			HostPrefix:  "{region}.",
			SharedRoute: true,
			ParamBindings: []ir.HTTPParamBinding{
				{Param: "id", Location: ir.HTTPLocationPath, WireName: "id"},
				{Param: "filter", Location: ir.HTTPLocationQuery, WireName: "filter", Style: "form"},
			},
			RequestContentTypes:      []string{"application/json", "application/merge-patch+json"},
			ResponseBodyPath:         &ir.PropertyPath{Segments: []ir.PropertyID{"property/result"}},
			SuccessStatus:            map[int]int{0: 200, 1: 202},
			Compression:              &ir.RequestCompression{Encodings: []string{"gzip", "br"}},
			ChecksumRequired:         true,
			PatchImplicitOptionality: new(false),
			Inbound:                  ir.HTTPInboundWebhook,
			WebhookName:              "newPet",
			PathDocs:                 ir.Docs{Summary: "the path", Description: "every operation on it"},
			Callbacks: []ir.Callback{
				{Name: "onEvent", Expression: "$request.body#/callbackUrl", Operations: []ir.OperationID{"operation/callback"}},
			},
			Unmodeled: populatedUnmodeled(),
		})
}

// TestHTTPBinding_SuccessStatusDeterministic pins Class C for HTTPBinding's
// map field: SuccessStatus is keyed by int, not string, but must still
// marshal identically on every run (invariant #7).
func TestHTTPBinding_SuccessStatusDeterministic(t *testing.T) {
	t.Parallel()
	binding := ir.HTTPBinding{
		SuccessStatus: map[int]int{5: 500, 1: 100, 3: 300, 4: 400, 2: 200},
	}
	got := assertDeterministicMarshal(t, binding)
	assert.Contains(t, got, `"successStatus":{"1":100,"2":200,"3":300,"4":400,"5":500}`)
}

// TestHTTPLocation_Constants pins the on-disk spelling of every HTTPLocation
// value: these strings are read back by every emitter that dispatches on param
// location, so a typo fix later would be an unannounced breaking change.
func TestHTTPLocation_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.HTTPLocation]string{
		ir.HTTPLocationPath:         "path",
		ir.HTTPLocationQuery:        "query",
		ir.HTTPLocationQuerystring:  "querystring",
		ir.HTTPLocationHeader:       "header",
		ir.HTTPLocationCookie:       "cookie",
		ir.HTTPLocationBody:         "body",
		ir.HTTPLocationBodyProperty: "body_property",
		ir.HTTPLocationHost:         "host",
	}, "unspecified")
}

// TestHTTPInbound_Constants pins the on-disk spelling of every HTTPInbound
// value, which a consumer switches on to read a request the API sends.
func TestHTTPInbound_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.HTTPInbound]string{
		ir.HTTPInboundWebhook:  "webhook",
		ir.HTTPInboundCallback: "callback",
	}, "none")
}

// TestHTTPInbound_TiesToConstBlock keeps Valid to the const block, read from
// the ir package's declarations, and to the empty kind, which a request the
// client sends takes: a kind added without teaching Valid fails here, not as a
// spurious ir/unknown-http-inbound on a document that spells it correctly.
func TestHTTPInbound_TiesToConstBlock(t *testing.T) {
	t.Parallel()
	declared := declaredConstsOfType(t, "HTTPInbound")
	require.NotEmpty(t, declared, "the ir sources must declare HTTPInbound constants")
	for _, declaredConst := range declared {
		assert.True(t, ir.HTTPInbound(declaredConst.Value).Valid(), "declared kind %q must be Valid", declaredConst.Value)
	}
	assert.True(t, ir.HTTPInbound("").Valid(), "a request the client sends")
}

// TestHTTPInbound_UnknownIsInvalid pins the other direction: Valid rejects a
// kind no const declares, re-cased and plural spellings among them.
func TestHTTPInbound_UnknownIsInvalid(t *testing.T) {
	t.Parallel()
	for _, kind := range []ir.HTTPInbound{"Webhook", "callbacks", "push", "outbound"} {
		assert.False(t, kind.Valid(), "%q", kind)
	}
}

// TestRequestCompression_JSONContract pins RequestCompression's omitempty
// contract (Encodings is optional) and that a populated RequestCompression
// round-trips with its encoding priority order preserved.
func TestRequestCompression_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.RequestCompression{}, `{}`,
		ir.RequestCompression{Encodings: []string{"gzip", "br", "deflate"}})
}

// TestHTTPParamBinding_JSONContract pins HTTPParamBinding's omitempty
// contract — AllowReserved and AllowEmptyValue are plain bools that must always
// serialize as declared facts, while every other field stays optional — and that a fully
// populated HTTPParamBinding — including the multi-segment gRPC-transcoding
// param path and body path — round-trips. The empty prefix, which takes every
// name, stays apart from no prefix both ways (docs/ir/http-binding.md#prefix-bindings).
func TestHTTPParamBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.HTTPParamBinding{Prefix: new("")}, `{"allowReserved":false,"allowEmptyValue":false,"prefix":""}`)
	var decoded ir.HTTPParamBinding
	require.NoError(t, json.Unmarshal([]byte(`{"prefix":""}`), &decoded))
	require.NotNil(t, decoded.Prefix, "the empty prefix decodes as a prefix, not as none")
	assert.Empty(t, *decoded.Prefix)

	assertJSONContract(t, ir.HTTPParamBinding{}, `{"allowReserved":false,"allowEmptyValue":false}`, ir.HTTPParamBinding{
		Param:           "book",
		ParamPath:       []ir.PropertyID{"property/book", "property/name"},
		Location:        ir.HTTPLocationQuery,
		WireName:        "book.name",
		Style:           "deepObject",
		Explode:         new(true),
		AllowReserved:   true,
		AllowEmptyValue: true,
		PathPattern:     "shelves/*/books/*",
		Prefix:          new("x-"),
		ContentType:     "application/json",
		BodyPath:        []ir.PropertyID{"property/body", "property/nested"},
	})
}

// TestCallback_JSONContract pins Callback's omitempty contract (every field
// is optional) and that a populated Callback round-trips.
func TestCallback_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Callback{}, `{}`, ir.Callback{
		Name:       "onEvent",
		Expression: "$request.body#/callbackUrl",
		Operations: []ir.OperationID{"operation/onEvent", "operation/onError"},
	})
}

// TestRPCBinding_JSONContract pins RPCBinding's omitempty contract (every
// field is optional) and that a fully populated RPCBinding round-trips.
func TestRPCBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.RPCBinding{}, `{}`, ir.RPCBinding{
		System:           "grpc",
		FullMethod:       "/pkg.Service/Method",
		InputType:        &ir.TypeRef{Target: "type/request", Nullable: false},
		ParamStructure:   "by_position",
		IdempotencyLevel: "idempotent",
		Unmodeled:        populatedUnmodeled(),
	})
}

// TestMessageBinding_JSONContract pins MessageBinding's omitempty contract
// (every field is optional) and that a fully populated MessageBinding — reply
// semantics and protocol-scoped bindings — round-trips.
func TestMessageBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.MessageBinding{}, `{}`, ir.MessageBinding{
		Channel:   "c/orders",
		Direction: ir.MessageDirectionReceive,
		Messages:  []ir.MessageID{"m/OrderPlaced", "m/OrderCancelled"},
		Reply: &ir.Reply{
			Channel:  new(ir.ChannelID("c/reply")),
			Address:  &ir.PropertyPath{Location: "header", Segments: []ir.PropertyID{"property/replyTo"}},
			Messages: []ir.MessageID{"m/OrderConfirmed"},
			Docs:     populatedDocs(),
		},
		Bindings: map[string]ir.RawConfig{
			"kafka": {"groupId": ir.RawValue(`"g1"`)},
			"amqp":  {"exchange": ir.RawValue(`"orders"`)},
		},
		Unmodeled: populatedUnmodeled(),
	})
}

// TestMessageBinding_BindingsDeterministic pins Class C for MessageBinding's
// map field: Bindings must marshal with keys in sorted order on every run.
func TestMessageBinding_BindingsDeterministic(t *testing.T) {
	t.Parallel()
	binding := ir.MessageBinding{Bindings: outOfOrderProtocolBindings()}
	got := assertDeterministicMarshal(t, binding)
	assert.Contains(t, got, sortedProtocolBindingsJSON)
}

// TestMessageDirection_Constants pins the on-disk spelling of both
// MessageDirection values.
func TestMessageDirection_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.MessageDirection]string{
		ir.MessageDirectionSend:    "send",
		ir.MessageDirectionReceive: "receive",
	}, "unspecified")
}

// TestReply_JSONContract pins Reply's contract that Docs carries no
// omitempty, since every reply has a (possibly empty) docs object, while
// Channel, Address, and Messages stay optional (a dynamic-only reply has a
// nil Channel per the source comment), and that a fully populated Reply
// round-trips.
func TestReply_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Reply{}, `{"docs":{}}`, ir.Reply{
		Channel:  new(ir.ChannelID("c/reply")),
		Address:  &ir.PropertyPath{Location: "header", Segments: []ir.PropertyID{"property/replyTo"}},
		Messages: []ir.MessageID{"m/Reply1", "m/Reply2"},
		Docs:     populatedDocs(),
	})
}

// TestGraphQLBinding_JSONContract pins GraphQLBinding's omitempty contract
// (every field is optional) and that a populated GraphQLBinding — a nested
// field path — round-trips in source order.
func TestGraphQLBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.GraphQLBinding{}, `{}`, ir.GraphQLBinding{
		Kind:      "subscription",
		FieldPath: []string{"namespace", "onUserSignup"},
		Unmodeled: populatedUnmodeled(),
	})
}

// TestOTPBinding_JSONContract pins OTPBinding's omitempty contract (every
// field is optional) and that a fully populated OTPBinding — including its
// symbol-valued RequestTag — round-trips.
func TestOTPBinding_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.OTPBinding{}, `{}`, ir.OTPBinding{
		Behaviour:  "gen_server",
		Kind:       "call",
		Process:    "c/otp/worker",
		RequestTag: &ir.Value{Kind: ir.ValueSymbol, String: "get"},
		Unmodeled:  populatedUnmodeled(),
	})
}
