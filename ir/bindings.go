// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// OperationBindings holds the concrete-protocol mappings of an Operation's
// neutral core (docs/ir/bindings.md). An operation has at least one binding;
// more than one is legal (a Smithy service exposed over both HTTP and RPC; gRPC
// with HTTP transcoding).
type OperationBindings struct {
	// HTTP holds the HTTP mappings (OpenAPI/Swagger ops, TypeSpec @route, Smithy
	// http traits). A slice: one operation may carry several HTTP mappings — gRPC
	// transcoding additional_bindings — with the primary first.
	HTTP []HTTPBinding `json:"http,omitempty"`
	// RPC is the Protobuf/gRPC, Smithy RPC, or JSON-RPC binding.
	RPC *RPCBinding `json:"rpc,omitzero"`
	// Message is the AsyncAPI operation / webhook binding.
	Message *MessageBinding `json:"message,omitzero"`
	// GraphQL is the query/mutation/subscription field binding. GraphQL
	// subscriptions bind here plus streaming fields on the core — not via
	// MessageBinding.
	GraphQL *GraphQLBinding `json:"graphql,omitzero"`
	// OTP is the Erlang/OTP behaviour-operation binding
	// (docs/ir/otp-binding.md).
	OTP *OTPBinding `json:"otp,omitzero"`
}

// Inbound reports whether a binding of b marks its operation a request the
// API sends: a webhook or a callback. It reads each binding's Inbound, not its
// WebhookName, which an empty webhooks key leaves empty.
func (b OperationBindings) Inbound() bool {
	return slices.ContainsFunc(b.HTTP, func(binding HTTPBinding) bool { return binding.Inbound != "" })
}

// HTTPLocation is where an HTTP parameter binds on the wire
// (docs/ir/http-binding.md).
type HTTPLocation string

// HTTP parameter locations.
const (
	// HTTPLocationPath binds to a path template segment.
	HTTPLocationPath HTTPLocation = "path"
	// HTTPLocationQuery binds to a single query parameter.
	HTTPLocationQuery HTTPLocation = "query"
	// HTTPLocationQuerystring binds the whole query string serialized from one
	// schema (OpenAPI 3.2 in: querystring, combined with ContentType).
	HTTPLocationQuerystring HTTPLocation = "querystring"
	// HTTPLocationHeader binds to a request header.
	HTTPLocationHeader HTTPLocation = "header"
	// HTTPLocationCookie binds to a cookie.
	HTTPLocationCookie HTTPLocation = "cookie"
	// HTTPLocationBody binds the whole request body.
	HTTPLocationBody HTTPLocation = "body"
	// HTTPLocationBodyProperty binds to a property within the body model.
	HTTPLocationBodyProperty HTTPLocation = "body_property"
	// HTTPLocationHost binds to a host-prefix label (Smithy @hostLabel).
	HTTPLocationHost HTTPLocation = "host"
)

// Valid reports whether l is one of the locations declared above. The empty
// string is not one: a parameter binding always names where it binds.
// HTTPLocation is a bare string enum, so nothing rejects an invented value on
// the wire; irverify calls this so that one is reported.
func (l HTTPLocation) Valid() bool {
	switch l {
	case HTTPLocationPath, HTTPLocationQuery, HTTPLocationQuerystring, HTTPLocationHeader, HTTPLocationCookie,
		HTTPLocationBody, HTTPLocationBodyProperty, HTTPLocationHost:
		return true
	default:
		return false
	}
}

// HTTPBinding maps an Operation onto one HTTP method and path, or for a webhook
// onto a method and the event it names (docs/ir/http-binding.md).
type HTTPBinding struct {
	// ResponseBodyPath sets the HTTP response body to this sub-field of the
	// response type (gRPC transcoding response_body); nil = the whole payload.
	ResponseBodyPath *PropertyPath `json:"responseBodyPath,omitzero"`
	// SuccessStatus maps response index to primary status (denormalized
	// convenience; conditions are the truth).
	SuccessStatus map[int]int `json:"successStatus,omitempty"`
	// Compression requires the client to compress the request body
	// (Smithy @requestCompression).
	Compression *RequestCompression `json:"compression,omitzero"`
	// PatchImplicitOptionality says whether a PATCH body makes every member
	// optional whatever its schema requires (TypeSpec @patch
	// implicitOptionality): true = it does; false = it does not; nil = the
	// source states nothing, so the body requires what its schema requires
	// (docs/ir/http-binding.md#patch-optionality).
	PatchImplicitOptionality *bool `json:"patchImplicitOptionality,omitzero"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Method is the method as sent on the wire (OpenAPI 3.2 additionalOperations
	// keys carry exact capitalization; QUERY and custom methods are legal).
	Method string `json:"method,omitempty"`
	// URITemplate is the RFC 6570 path template — the one true path
	// representation. A webhook binding has none: WebhookName names its event.
	URITemplate string `json:"uriTemplate,omitempty"`
	// HostPrefix is the endpoint host prefix, may contain {param} labels
	// (Smithy @endpoint).
	HostPrefix string `json:"hostPrefix,omitempty"`
	// Inbound says the API sends this request and the client receives it: a
	// webhook or a callback. Empty is an operation the client sends.
	Inbound HTTPInbound `json:"inbound,omitempty"`
	// WebhookName is the webhooks-map key that declared a webhook operation,
	// verbatim. The key names an event rather than a path, so braces in it are
	// part of the name and not template variables. It is no Naming: the
	// operation's Name is what an emitter renders, and an empty key, which is
	// legal, would name nothing. irverify reports this field on a binding that is
	// not a webhook, and URITemplate on one that is, as ir/webhook-route.
	WebhookName string `json:"webhookName,omitempty"`
	// PathDocs documents the path the binding mounts the operation on, shared
	// by every operation on it (an OpenAPI Path Item's summary and description),
	// as URITemplate is; the operation's own documentation is Operation.Docs.
	// Omitted when empty, as Payload.Docs is: most paths document nothing.
	PathDocs Docs `json:"pathDocs,omitzero"`
	// ParamBindings assigns each logical parameter its HTTP location.
	ParamBindings []HTTPParamBinding `json:"paramBindings,omitempty"`
	// RequestContentTypes are the request body's media types, as written and in
	// source order, which states no preference among them.
	RequestContentTypes []string `json:"requestContentTypes,omitempty"`
	// Callbacks are out-of-band operations keyed by runtime expressions.
	Callbacks []Callback `json:"callbacks,omitempty"`
	// SharedRoute reports that multiple operations legally share method+path,
	// disambiguated by request content (TypeSpec @sharedRoute) or by nothing on
	// the wire (OpenAPI path keys differing only in a fragment); validate must
	// not reject the duplicate, and single-route emitters must merge.
	SharedRoute bool `json:"sharedRoute"`
	// ChecksumRequired requires the client to send a payload checksum
	// (Smithy @httpChecksumRequired).
	ChecksumRequired bool `json:"checksumRequired"`
}

// RequestCompression declares required request-body compression encodings
// (docs/ir/http-binding.md).
type RequestCompression struct {
	// Encodings are the priority-ordered compression encodings ("gzip", …).
	Encodings []string `json:"encodings,omitempty"`
}

// HTTPParamBinding assigns one logical parameter its HTTP wire location
// (docs/ir/http-binding.md).
type HTTPParamBinding struct {
	// Param is the ID of the Operation.Params entry it binds.
	Param ParameterID `json:"param,omitempty"`
	// ParamPath is the nested source field within the logical param, when the
	// binding targets a sub-field of a message-typed param (gRPC transcoding
	// {book.name}, dotted query params); empty = the whole param. No entry is
	// empty.
	ParamPath []PropertyID `json:"paramPath,omitempty"`
	// Location is where the parameter binds on the wire. host = the param fills a
	// HostPrefix label (Smithy @hostLabel); querystring = the whole query string
	// serialized from one schema (OpenAPI 3.2 in: querystring, with ContentType).
	Location HTTPLocation `json:"location,omitempty"`
	// WireName is the serialized parameter name.
	WireName string `json:"wireName,omitempty"`
	// Style is the serialization style: simple | form | label | matrix |
	// deepObject | pipe/space-delimited | cookie (OpenAPI 3.2's, at in: cookie);
	// "" = none stated, as at querystring. Beside a ContentType it writes
	// nothing, the media type writing the value, though a producer keeps one
	// declared there (docs/ir/values.md#values-held-to-their-type).
	Style string `json:"style,omitempty"`
	// Explode is the parameter's explode, as declared; nil = the style's default:
	// true under form and cookie, false under any other, and none where Style is
	// empty, as at querystring. Beside a ContentType it writes nothing, as Style
	// writes none.
	Explode *bool `json:"explode,omitzero"`
	// AllowReserved writes the value as RFC 6570's reserved expansion does
	// (OpenAPI allowReserved): RFC 3986's reserved characters and each
	// percent-encoded triple pass unescaped, bar those a URL cannot hold where
	// the value lands (docs/emitters/refine/text.md#escaping).
	AllowReserved bool `json:"allowReserved"`
	// AllowEmptyValue permits the client to send the parameter with an empty
	// value in place of omitting it, which the server reads as the parameter
	// unused (OpenAPI and Swagger allowEmptyValue). Under a Style that cannot
	// write an empty value — spaceDelimited, pipeDelimited, deepObject — it has
	// no effect.
	AllowEmptyValue bool `json:"allowEmptyValue"`
	// PathPattern is the pattern of path segments the param fills (gRPC
	// transcoding {name=shelves/*/books/*}); "" = one segment. Where it names
	// several, holding a / or a **, the value is percent-encoded in all but /
	// and RFC 3986's unreserved characters, a % among them, so each / cuts a
	// segment, whatever AllowReserved says
	// (docs/emitters/refine/text.md#escaping). A consumer that cannot check a
	// value against the pattern skips that check, never the escaping.
	PathPattern string `json:"pathPattern,omitempty"`
	// Prefix, when set, spreads a map-typed param over the headers, or the query
	// parameters, whose names start with it, each entry named by the prefix
	// followed by its key, and "" takes every name (Smithy @httpPrefixHeaders,
	// @httpQueryParams); such a binding sets no WireName. nil = the one field
	// WireName names (docs/ir/http-binding.md#prefix-bindings).
	Prefix *string `json:"prefix,omitzero"`
	// ContentType serializes the param as a media type (OpenAPI content-style
	// params).
	ContentType string `json:"contentType,omitempty"`
	// BodyPath is, for body_property, where in the body model it lands
	// (TypeSpec HttpProperty); no entry is empty.
	BodyPath []PropertyID `json:"bodyPath,omitempty"`
}

// HTTPInbound is the kind of an HTTP request the API sends rather than
// receives, which says what routes it (docs/ir/http-binding.md#inbound-operations).
type HTTPInbound string

// HTTP inbound kinds.
const (
	// HTTPInboundWebhook is a request the API sends on an event, to a URL
	// arranged outside the document (OpenAPI webhooks).
	HTTPInboundWebhook HTTPInbound = "webhook"
	// HTTPInboundCallback is a request the API sends to a URL the exchange of
	// the operation declaring it supplies, one the client sent or one the API
	// sent in turn, whose binding lists it among its Callbacks (OpenAPI
	// callbacks).
	HTTPInboundCallback HTTPInbound = "callback"
)

// Valid reports whether k is one of the kinds declared above, or empty, a
// request the client sends. HTTPInbound is a bare string enum, so nothing
// rejects an invented kind on the wire; irverify calls this so that one is
// reported rather than switched on.
func (k HTTPInbound) Valid() bool {
	switch k {
	case "", HTTPInboundWebhook, HTTPInboundCallback:
		return true
	default:
		return false
	}
}

// Callback is an out-of-band operation set keyed by a runtime expression
// (docs/ir/http-binding.md).
type Callback struct {
	// Name is the key the source maps the callback by, verbatim (an OpenAPI
	// callbacks-map key); one name may key several expressions.
	Name string `json:"name,omitempty"`
	// Expression is the runtime expression that resolves the callback URL.
	Expression string `json:"expression,omitempty"`
	// Operations are the callback operations keyed by that expression; no entry
	// is empty.
	Operations []OperationID `json:"operations,omitempty"`
}

// RPCBinding maps an Operation onto an RPC method (docs/ir/rpc-binding.md).
type RPCBinding struct {
	// System is "grpc" | "smithy-rpc" | "connect" | "jsonrpc" | ….
	System string `json:"system,omitempty"`
	// FullMethod is the fully-qualified method, e.g. "/pkg.Service/Method".
	FullMethod string `json:"fullMethod,omitempty"`
	// InputType is the request message type params fold into (nil = synthesize
	// from Params).
	InputType *TypeRef `json:"inputType,omitzero"`
	// ParamStructure is "" | "by_name" | "by_position" | "either" — how params
	// serialize (JSON-RPC positional vs named; OpenRPC paramStructure). Param
	// order is already source order; this is the mode.
	ParamStructure string `json:"paramStructure,omitempty"`
	// IdempotencyLevel is the RPC-declared idempotency level.
	IdempotencyLevel string `json:"idempotencyLevel,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// MessageDirection is the application-perspective direction of a MessageBinding
// (docs/ir/messaging.md, AsyncAPI 3 semantics).
type MessageDirection string

// Message directions.
const (
	// MessageDirectionSend means the application sends the message.
	MessageDirectionSend MessageDirection = "send"
	// MessageDirectionReceive means the application receives the message.
	MessageDirectionReceive MessageDirection = "receive"
)

// Valid reports whether d is one of the directions declared above. The empty
// string is not one: a message binding always names its direction.
// irverify calls this so that an invented or missing direction is reported.
func (d MessageDirection) Valid() bool {
	return d == MessageDirectionSend || d == MessageDirectionReceive
}

// MessageBinding maps an Operation onto a messaging channel
// (docs/ir/messaging.md).
type MessageBinding struct {
	// Channel is the channel the operation acts on; never empty.
	Channel ChannelID `json:"channel,omitempty"`
	// Direction is send | receive (application perspective).
	Direction MessageDirection `json:"direction,omitempty"`
	// Messages are which of the channel's messages this operation uses; it must be
	// a subset of the channel's own Messages, which passes.Validate checks. No entry
	// is empty.
	Messages []MessageID `json:"messages,omitempty"`
	// Reply carries request-reply semantics; nil = none. A send-op with no Reply
	// and no Responses is one-way (set Operation.OneWay).
	Reply *Reply `json:"reply,omitzero"`
	// Bindings holds operation-level protocol bindings kept raw (kafka
	// groupId/clientId — constrain SDK client config).
	Bindings map[string]RawConfig `json:"bindings,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// Reply describes request-reply semantics of a MessageBinding
// (docs/ir/messaging.md).
type Reply struct {
	// Channel is the static reply channel; nil when the address is dynamic-only
	// (an AsyncAPI reply channel's own address is null by spec); when set, never
	// empty.
	Channel *ChannelID `json:"channel,omitzero"`
	// Address is the dynamic reply address: where in the request message the
	// reply destination lives, e.g. Location:"header", Segments:[replyTo] (AsyncAPI
	// Operation Reply Address runtime expressions).
	Address *PropertyPath `json:"address,omitzero"`
	// Messages is the reply payload message set; when Channel is set it must be a
	// subset of that channel's own Messages, which passes.Validate checks. No entry
	// is empty.
	Messages []MessageID `json:"messages,omitempty"`
	// Docs is the reply's documentation.
	Docs Docs `json:"docs"`
}

// GraphQLBinding maps an Operation onto a GraphQL entry point
// (docs/ir/graphql-binding.md).
type GraphQLBinding struct {
	// Kind is "query" | "mutation" | "subscription".
	Kind string `json:"kind,omitempty"`
	// FieldPath is the entry-point field (nesting for namespaced schemas). It is
	// a path: no segment is blank, and one may repeat (docs/ir/type-graph.md).
	FieldPath []string `json:"fieldPath,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// OTPBinding maps an Operation onto an Erlang/OTP behaviour callback
// (docs/ir/otp-binding.md).
type OTPBinding struct {
	// Behaviour is "gen_server" | "gen_statem" | "gen_event".
	Behaviour string `json:"behaviour,omitempty"`
	// Kind is "call" (synchronous request→reply) | "cast" (fire-and-forget; the
	// operation also sets OneWay) | "info" (raw message send).
	Kind string `json:"kind,omitempty"`
	// Process is the channel modeling the target process: Address = registered
	// name (nil Address = unregistered/runtime pid); registration kind
	// (local/global/via) in Channel.Bindings["otp"]. Never empty: an
	// unregistered process is still a channel, with a nil Address.
	Process ChannelID `json:"process,omitempty"`
	// RequestTag is the tag of the request tuple (a symbol Value, e.g. 'get');
	// nil = the whole term is the request.
	RequestTag *Value `json:"requestTag,omitzero"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}
