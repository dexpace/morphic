// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// Operation is the protocol-neutral core of a callable API operation
// (docs/ir/operations.md). Parameters carry no protocol location; each binding
// in Bindings maps the core onto a concrete protocol.
type Operation struct {
	// ID is the operation's stable synthetic identity.
	ID OperationID `json:"id,omitempty"`
	// Name is the operation's naming.
	Name Naming `json:"name"`
	// Docs is the operation's documentation.
	Docs Docs `json:"docs"`
	// Deprecation marks the operation as deprecated.
	Deprecation *Deprecation `json:"deprecation,omitzero"`
	// Availability records the operation's versioning timeline.
	Availability *Availability `json:"availability,omitzero"`
	// Stability is the tier the source states for the operation. Unset, a group
	// the operation sits in may state one (docs/ir/operations.md#stability).
	Stability Stability `json:"stability,omitempty"`
	// Params are all logical inputs, protocol-unbound.
	Params []Parameter `json:"params,omitempty"`
	// ParamChoices are the choices the source states among the operation's
	// parameters (docs/ir/operations.md#choices-among-parameters); empty = it
	// states none. Params and every reference to a parameter are as they would
	// be without them.
	ParamChoices []ParamChoice `json:"paramChoices,omitempty"`
	// Request is the body/message content; nil = none.
	Request *Payload `json:"request,omitzero"`
	// Responses are the ordered success and alternative-success responses.
	Responses []Response `json:"responses,omitempty"`
	// Errors are the declared failure shapes.
	Errors []ErrorCase `json:"errors,omitempty"`
	// Default is the response for every outcome no entry of Responses or Errors
	// names, which the source declares without classing it a success or a
	// failure (OpenAPI's `default`); nil = none. Its Conditions hold the
	// catch-all alone. Whether it answers a success is the plan's to decide.
	Default *Response `json:"default,omitzero"`
	// OneWay marks fire-and-forget operations for which no response ever exists
	// (OTP cast, AsyncAPI send-without-reply, Thrift oneway, JSON-RPC
	// notifications). Distinct from a response with no body (an ack still
	// exists); validate rejects OneWay with any response, a Default included.
	OneWay bool `json:"oneWay"`
	// Streaming is the derived streaming summary: client | server | bidi, or
	// empty for an operation that does not stream (StreamingNone).
	Streaming StreamingMode `json:"streaming,omitempty"`
	// RequestStream carries client-to-server streaming semantics, when present.
	RequestStream *StreamDetail `json:"requestStream,omitzero"`
	// ResponseStream carries server-to-client streaming semantics, when present.
	ResponseStream *StreamDetail `json:"responseStream,omitzero"`
	// Pagination describes the operation's pagination, when present.
	Pagination *Pagination `json:"pagination,omitzero"`
	// LongRunning describes long-running-operation semantics, when present.
	LongRunning *LongRunning `json:"longRunning,omitzero"`
	// Idempotency is the operation's idempotency classification: unknown | safe |
	// idempotent | idempotency_token(param). safe = no side effects
	// (Smithy @readonly, HTTP GET semantics).
	Idempotency Idempotency `json:"idempotency"`
	// Servers names the servers the operation is sent to, most preferred first,
	// in place of its service's; empty = its service's, save on an inbound
	// operation, which inherits none (docs/ir/servers.md#inbound-operations).
	// OpenAPI declares them on a path item and on an operation, the operation's
	// own taking precedence. No entry is empty.
	Servers []ServerID `json:"servers,omitempty"`
	// Auth overrides the service default; an empty slice differs from nil (empty
	// = explicitly public). omitzero keeps the two apart on the wire: nil is an
	// absent key and inherits, save on an inbound operation, which inherits none
	// (docs/ir/auth.md#inbound-operations); an empty slice is written as [].
	Auth []AuthRequirement `json:"auth,omitzero"`
	// Tags are the operation's tag memberships.
	Tags []string `json:"tags,omitempty"`
	// ParameterVisibility overrides the visibility filter for the request view
	// (TypeSpec @parameterVisibility); nil = protocol default. It is a set, as
	// Visibility.Only is.
	ParameterVisibility []Lifecycle `json:"parameterVisibility,omitempty"`
	// ReturnTypeVisibility overrides the visibility filter for the response view;
	// nil = protocol default. It is a set, as Visibility.Only is.
	ReturnTypeVisibility []Lifecycle `json:"returnTypeVisibility,omitempty"`
	// OverloadOf points at the operation this one overloads (TypeSpec @overload);
	// when set, never empty.
	OverloadOf *OperationID `json:"overloadOf,omitzero"`
	// Bindings describes how the neutral core maps onto concrete protocols
	// (docs/ir/bindings.md).
	Bindings OperationBindings `json:"bindings"`
	// Examples are operation-scenario examples.
	Examples []Example `json:"examples,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Provenance records where the operation came from.
	Provenance Provenance `json:"provenance"`
}

// Parameter is one logical input of an Operation, protocol-unbound; its wire
// location is HTTP-binding detail (docs/ir/operations.md). GraphQL field
// arguments (Property.Args) reuse this shape.
type Parameter struct {
	// ID identifies the parameter within the document. The bindings, the
	// pagination inputs, the inputs selecting a stream and the idempotency token
	// name a parameter by it, not by its name, which two locations of one
	// operation may share.
	ID ParameterID `json:"id"`
	// Name is the parameter's naming.
	Name Naming `json:"name"`
	// Type is the parameter's type.
	Type TypeRef `json:"type"`
	// Required reports whether the caller must supply the parameter.
	Required bool `json:"required"`
	// Default is the parameter's default value.
	Default *Value `json:"default,omitzero"`
	// Constraints restricts the parameter's admissible values, and holds only
	// what the parameter's own position declared. A bound on a $ref'd schema
	// stays on the node Type points at and is never copied here, unlike Docs,
	// Deprecation, Secret and Default, which merge from that target with use-site
	// precedence: bounds conjoin rather than override, so nil means this
	// position declared none, not that the value is unbounded
	// (docs/ir/annotations.md#what-a-reference-carries-down).
	Constraints *Constraints `json:"constraints,omitzero"`
	// Encoding is this use's encoding, overriding its type's field by field, as
	// Property.Encoding does (docs/ir/constraints.md#encodings); nil = the
	// type's. It is the parameter's own because a $ref'd or shared type cannot
	// carry what one use writes.
	Encoding *Encoding `json:"encoding,omitzero"`
	// ValueFrom derives the parameter's value from a location in the
	// outgoing/incoming message (AsyncAPI parameter location runtime
	// expressions); SDKs may auto-fill it. nil = caller-supplied.
	ValueFrom *PropertyPath `json:"valueFrom,omitzero"`
	// Docs is the parameter's documentation.
	Docs Docs `json:"docs"`
	// Deprecation marks the parameter as deprecated.
	Deprecation *Deprecation `json:"deprecation,omitzero"`
	// Availability records the parameter's versioning timeline.
	Availability *Availability `json:"availability,omitzero"`
	// Secret requests that this use's value be redacted in logs and docs, as
	// Property.Secret does: a carrier never hoists an alias, so a parameter whose
	// schema owns no node has no type for its redaction to sit on. A value whose
	// type is TypeCommon.Sensitive is redacted whether or not it is set.
	Secret bool `json:"secret"`
	// Examples are parameter-level example values.
	Examples []Example `json:"examples,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Provenance records where the parameter was declared. A parameter shared by
	// several operations — a path-item parameter in OpenAPI, merged into every
	// operation on the path — points at its own single declaration rather than
	// at the operation it was merged into. For a referenced entry the
	// declaration is the component it names, and the mount site is not
	// recorded: whether a parameter was inherited or declared by the operation
	// is therefore readable off the pointer only for an entry written inline.
	Provenance Provenance `json:"provenance"`
}

// Payload is the body/message content of a request, response, or message
// (docs/ir/payloads.md). All media types are kept.
type Payload struct {
	// Contents holds one entry per media type / message schema — all kept. A
	// request body declaring no media type, which OpenAPI's schemas admit, has
	// none.
	Contents []Content `json:"contents,omitempty"`
	// Required states whether the message must be sent: true = the body is
	// mandatory, false = it may be omitted. nil = the source format does not
	// express body optionality at all, which is why this is a pointer — for a
	// format that does, an unstated body is optional, and collapsing that onto
	// nil would make "the format says nothing" indistinguishable from "the
	// document says no". A response or message payload leaves it nil: only a
	// request body can be omitted, and passes.Validate reports one that is set
	// anywhere else (ir/payload-required-outside-request).
	Required *bool `json:"required,omitzero"`
	// Docs is the body's own documentation, as against any one media type's:
	// an OpenAPI Request Body Object's description, a TypeSpec @doc on a @body
	// parameter. Unlike a named node's, it is omitted when empty, since a
	// response or message usually documents itself rather than its body.
	Docs Docs `json:"docs,omitzero"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// Content is one media-type view of a Payload (docs/ir/payloads.md).
type Content struct {
	// MediaType is "application/json", "multipart/form-data", or "" for non-HTTP.
	MediaType string `json:"mediaType,omitempty"`
	// SchemaFormat is the schema language the type graph was lowered from, in
	// media-type form (AsyncAPI multiFormatSchema: Avro/Protobuf/RAML/…);
	// "" = source-native. The verbatim source schema is kept in Unmodeled.
	SchemaFormat string `json:"schemaFormat,omitempty"`
	// Type is the content's type.
	Type TypeRef `json:"type"`
	// Stream marks a body that is a sequence of frames rather than one
	// document, wherever the content sits, and every content declaring an Item
	// sets it; nil = one document (docs/ir/payloads.md#a-content-that-streams).
	Stream *ContentStream `json:"stream,omitzero"`
	// Item is the element shape of a sequential stream declared per media type
	// (OpenAPI 3.2 itemSchema for SSE/JSONL/json-seq); nil = none declared,
	// Stream saying whether the content streams all the same.
	Item *TypeRef `json:"item,omitzero"`
	// ItemEncoding is the wire encoding of a sequential stream's item (3.2
	// itemEncoding), or, where a multipart stream declares none, its items' as
	// parts; nil = none. It is singular like Item because it governs every item
	// alike; positional per-item encoding has no form here and stays in
	// Unmodeled.
	ItemEncoding *PartEncoding `json:"itemEncoding,omitzero"`
	// Encoding holds multipart/form per-property (part) wire config, keyed by
	// the part property's PropertyID: of a part several declarations name, the
	// one the flattening of Type takes (docs/ir/models.md#the-flattening), and
	// of a union body, each variant's declaring it, through nested unions, each
	// entry as that variant declares the part, as of each shape a model
	// narrowing a union takes. No key is empty.
	Encoding map[PropertyID]PartEncoding `json:"encoding,omitempty"`
	// CatchAllEncoding is the part encoding of the parts a catch-all admits,
	// keyed by the map or model holding the catch-all: the body's type, each
	// variant through its unions, and each model a model's flattening reads
	// (docs/ir/payloads.md#a-catch-alls-parts). No key means the source states
	// none.
	CatchAllEncoding map[TypeID]CatchAllParts `json:"catchAllEncoding,omitempty"`
	// File marks the body as a file upload/download (TypeSpec file bodies, binary
	// payloads): how it travels, while Type stays what the source declares of it.
	File *FileInfo `json:"file,omitzero"`
	// Examples are content-level example values.
	Examples []Example `json:"examples,omitempty"`
	// Docs is this media type's own documentation, as against the body's
	// (Payload.Docs): an OpenAPI 3.2 Media Type Object's description, and a
	// summary or description written beside a $ref to one, which documents
	// this use of it. Omitted when empty, as Payload.Docs is.
	Docs Docs `json:"docs,omitzero"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Inferred lists the heuristics that filled a field from a key the content
	// keeps (docs/ir/unmodeled.md#promotion), as [Provenance].Inferred does on
	// a node that has one; empty means none did. Stream.Inferred says how the
	// content is known to stream.
	Inferred Inferred `json:"inferred,omitempty"`
}

// ContentStream is how a Content is known to stream
// (docs/ir/payloads.md#a-content-that-streams).
type ContentStream struct {
	// Inferred lists the heuristics that read the content as a stream, as
	// [Provenance].Inferred does on a node that has one; empty means the
	// source declares it one.
	Inferred Inferred `json:"inferred,omitempty"`
}

// PartEncoding is the wire configuration of one multipart part or sequential
// item (docs/ir/payloads.md). TypeSpec tuple-form multipart lowers to a
// synthesized model whose properties are the parts.
type PartEncoding struct {
	// Explode is the explode Style's arrangement takes, as declared; nil reads
	// as Style's default.
	Explode *bool `json:"explode,omitzero"`
	// Style, where set, arranges the part's value as a query parameter's is
	// (HTTPParamBinding.Style), so ContentTypes is not read; "" means the value
	// travels as ContentTypes says (docs/ir/payloads.md).
	Style string `json:"style,omitempty"`
	// Inferred lists the heuristics that read Filename in, as
	// [Provenance].Inferred does on a node that has one; empty means the
	// source declares the part a file. It is set only where Filename is.
	Inferred Inferred `json:"inferred,omitempty"`
	// ContentTypes are the media type(s) of this part, as declared or, where the
	// source declares none, the default its format gives (docs/ir/payloads.md).
	ContentTypes []string `json:"contentTypes,omitempty"`
	// Headers are the per-part headers.
	Headers []Header `json:"headers,omitempty"`
	// RepeatsPerArrayItem reports that the part repeats (array member →
	// repeated parts).
	RepeatsPerArrayItem bool `json:"repeatsPerArrayItem"`
	// HasFilename reports that the part carries a filename (file part), which
	// no part of a url-encoded body does.
	HasFilename bool `json:"hasFilename"`
	// AllowReserved writes the part's value as HTTPParamBinding.AllowReserved
	// writes a parameter's: reserved characters and percent-encoded triples pass
	// unescaped (OpenAPI Encoding allowReserved). It is set only beside Style.
	AllowReserved bool `json:"allowReserved"`
}

// CatchAllParts is the part encoding of the parts one catch-all admits
// (docs/ir/payloads.md#a-catch-alls-parts). At least one member is set.
type CatchAllParts struct {
	// Value is the encoding of a part no pattern matches: Map.Value's, or
	// AdditionalProperties.Value's; nil = the source states none.
	Value *PartEncoding `json:"value,omitzero"`
	// Patterns is the encoding of a part a pattern matches, keyed by
	// PatternProperty.Pattern as the holder lists it.
	Patterns map[string]PartEncoding `json:"patterns,omitempty"`
}

// FileInfo describes a file-upload/download body (docs/ir/payloads.md).
type FileInfo struct {
	// IsText reports textual vs binary contents.
	IsText bool `json:"isText"`
	// Contents is the declared contents scalar chain (string/bytes extensions);
	// nil = bytes.
	Contents *TypeRef `json:"contents,omitzero"`
	// ContentTypes is the declared allowed content-type set (TypeSpec
	// File<"image/png" | "image/jpeg">); runtime Content-Type comes from the file
	// value.
	ContentTypes []string `json:"contentTypes,omitempty"`
	// ContentTypeDefault is the default used when the file value carries none.
	ContentTypeDefault string `json:"contentTypeDefault,omitempty"`
	// FilenameLocation is "content-disposition" (default) | "path" | "header".
	FilenameLocation string `json:"filenameLocation,omitempty"`
	// FilenameWireName is the wire name when FilenameLocation is path/header.
	FilenameWireName string `json:"filenameWireName,omitempty"`
	// Inferred lists the heuristics that read the body as a file, as
	// [Provenance].Inferred does on a node that has one; empty means the
	// source declares it one.
	Inferred Inferred `json:"inferred,omitempty"`
}

// Response is one declared output of an Operation (docs/ir/responses.md). All
// responses and all content types survive; the plan layer picks a primary.
type Response struct {
	// Name is the response naming for formats with named outputs; Hint elsewhere.
	Name Naming `json:"name"`
	// Conditions are the HTTP status codes/ranges; empty for RPC single-response.
	Conditions ResponseConditions `json:"conditions"`
	// Payload is the response body; nil = no body.
	Payload *Payload `json:"payload,omitzero"`
	// Headers are the response metadata fields.
	Headers []Header `json:"headers,omitempty"`
	// Links are the requests the response leads to, in source order.
	Links []OperationLink `json:"links,omitempty"`
	// StatusCodeProperty is the output member populated from the runtime HTTP
	// status line (Smithy @httpResponseCode, TypeSpec non-literal @statusCode);
	// the member is suppressed from the body.
	StatusCodeProperty *PropertyPath `json:"statusCodeProperty,omitzero"`
	// Docs is the response's documentation.
	Docs Docs `json:"docs"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// ResponseConditions selects the status codes a Response or ErrorCase applies to
// (docs/ir/responses.md).
type ResponseConditions struct {
	// StatusCodes are the applicable status ranges; empty = unconditional.
	StatusCodes []StatusRange `json:"statusCodes,omitempty"`
}

// StatusRange is an inclusive HTTP status-code range: 200–200, 400–499 ("4XX"),
// 0–0 = default/catch-all (docs/ir/responses.md).
type StatusRange struct {
	// From is the inclusive lower bound.
	From int `json:"from"`
	// To is the inclusive upper bound.
	To int `json:"to"`
}

// ErrorCase is a declared failure shape of an Operation (docs/ir/responses.md).
//
// An error case is a response, so the four fields it shares with [Response] —
// Name, Conditions, Payload, Headers — are spelled and lowered identically, and
// the failure classification below them is what separates the two nodes.
//
// The sharing is those four fields, not everything [Response] holds:
// StatusCodeProperty stays success-only, because the formats that populate an
// output member from the status line (Smithy @httpResponseCode, TypeSpec's
// non-literal @statusCode) classify errors by @httpError instead, so an error
// case has no runtime status to bind a member to.
type ErrorCase struct {
	// Name is the error naming for formats with named errors; Hint elsewhere —
	// for OpenAPI, the responses-map key as declared and then neutralized ("404",
	// "5_xx"). Only a key that neutralizes to itself round-trips.
	Name Naming `json:"name"`
	// Conditions are the status codes/ranges this error maps to.
	Conditions ResponseConditions `json:"conditions"`
	// Payload is the error body, one Content per media type; nil = no body. Its
	// contents' types may be of any kind, and irfacts marks what they reach
	// UsageError.
	Payload *Payload `json:"payload,omitzero"`
	// Headers are the error response's metadata fields — Retry-After and the
	// rate-limit family live here.
	Headers []Header `json:"headers,omitempty"`
	// Links are the requests the error response leads to, in source order.
	Links []OperationLink `json:"links,omitempty"`
	// Fault is "" | "client" | "server" — protocol-neutral fault classification
	// (Smithy @error; OpenAPI 4XX/5XX is its HTTP lowering). Drives exception
	// hierarchies and default status synthesis.
	Fault string `json:"fault,omitempty"`
	// Retryable reports whether the error is retryable (Smithy @retryable);
	// nil = unknown.
	Retryable *bool `json:"retryable,omitzero"`
	// Throttling reports that the error is retryable specifically due to
	// throttling — a distinct backoff class (Smithy @retryable(throttling: true));
	// nil = unknown.
	Throttling *bool `json:"throttling,omitzero"`
	// Docs is the error case's documentation.
	Docs Docs `json:"docs"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Inferred lists the heuristics that read a fact out of Unmodeled, as
	// [Provenance].Inferred does on a node that has one; empty means none did
	// (docs/ir/unmodeled.md#promotion).
	Inferred Inferred `json:"inferred,omitempty"`
}

// StreamingMode is the protocol-independent streaming direction of an Operation
// (docs/ir/interaction-patterns.md).
type StreamingMode string

// Streaming modes.
const (
	// StreamingNone means the operation does not stream.
	StreamingNone StreamingMode = ""
	// StreamingClient means the client streams to the server.
	StreamingClient StreamingMode = "client"
	// StreamingServer means the server streams to the client.
	StreamingServer StreamingMode = "server"
	// StreamingBidirectional means both directions stream.
	StreamingBidirectional StreamingMode = "bidirectional"
)

// Valid reports whether m is one of the modes declared above. StreamingMode is a
// bare string enum, so nothing rejects an invented or stale value on the wire;
// irverify calls this so that one is reported rather than switched on.
func (m StreamingMode) Valid() bool {
	switch m {
	case StreamingNone, StreamingClient, StreamingServer, StreamingBidirectional:
		return true
	default:
		return false
	}
}

// StreamDetail describes one direction of a streaming Operation
// (docs/ir/interaction-patterns.md).
type StreamDetail struct {
	// Events is the stream element type, of any kind; nil where the contents
	// that stream name different elements, which stay on the payload. For a
	// format with event streams it is a WireTagged Union of event models: within
	// an event model, Property.EventHeader marks frame-header members and
	// Property.EventPayload marks a raw-payload member (Smithy @eventHeader/
	// @eventPayload), and per-event content types and terminal events live on
	// Variant.Event.
	Events *TypeRef `json:"events,omitzero"`
	// Initial is the initial-request/initial-response message preceding the
	// stream (Smithy event stream initial messages); nil = none.
	Initial *TypeRef `json:"initial,omitzero"`
	// RequiresLength reports that the streamed content must have a known finite
	// length up front (Smithy @requiresLength) — changes the generated parameter
	// type.
	RequiresLength bool `json:"requiresLength"`
	// Terminator is the frame data that ends the stream, verbatim and never
	// empty, a sentinel that is no element and must not be decoded as one (an
	// SSE `data: [DONE]`); nil = the stream ends with its connection.
	Terminator *string `json:"terminator,omitzero"`
	// Condition is the request input whose value asks for this stream, where an
	// operation streams only when asked and otherwise sends or returns this
	// side's non-streaming contents (a body's `stream: true`); nil = it always
	// streams.
	Condition *StreamCondition `json:"condition,omitzero"`
}

// StreamCondition is the request input that selects a stream, and the value
// selecting it (docs/ir/interaction-patterns.md#streaming).
type StreamCondition struct {
	// Input is the request value that selects the stream.
	Input InputPath `json:"input"`
	// Value is what Input holds when the stream is asked for.
	Value Value `json:"value"`
}

// Stability is how far a source commits to an operation's contract
// (docs/ir/operations.md#stability). Like Deprecation it describes the API and
// holds for every target, and the two are separate facts: one says what a
// caller may rely on, the other that a caller should leave.
type Stability string

// Stability tiers.
const (
	// StabilityUnstated means the source states no tier. It is no statement
	// about the contract, and in particular never reads as stable.
	StabilityUnstated Stability = ""
	// StabilityAlpha means breaking changes are expected.
	StabilityAlpha Stability = "alpha"
	// StabilityBeta means breaking changes are possible but not expected.
	StabilityBeta Stability = "beta"
	// StabilityStable means the source commits to the contract.
	StabilityStable Stability = "stable"
)

// Valid reports whether s is one of the values declared above. Stability is a
// bare string enum, so nothing rejects a misspelled tier on the wire, and a
// tier no consumer's switch has an arm for is dropped in silence; irverify
// calls this so such a value is reported as the compiler bug it is.
func (s Stability) Valid() bool {
	switch s {
	case StabilityUnstated, StabilityAlpha, StabilityBeta, StabilityStable:
		return true
	default:
		return false
	}
}

// IdempotencyKind names the idempotency class of an Operation
// (docs/ir/operations.md).
type IdempotencyKind string

// Idempotency kinds.
const (
	// IdempotencyUnknown means idempotency is undeclared.
	IdempotencyUnknown IdempotencyKind = ""
	// IdempotencySafe means the operation has no side effects (Smithy @readonly,
	// HTTP GET semantics).
	IdempotencySafe IdempotencyKind = "safe"
	// IdempotencyIdempotent means repeating the call has the same effect as one
	// call.
	IdempotencyIdempotent IdempotencyKind = "idempotent"
	// IdempotencyToken means idempotency is achieved via a client-supplied token
	// parameter named by Idempotency.TokenParam.
	IdempotencyToken IdempotencyKind = "idempotency_token"
)

// Valid reports whether k is one of the kinds declared above, the undeclared
// empty kind included. IdempotencyKind is a bare string enum, so nothing
// rejects an invented value on the wire; irverify calls this so that one is
// reported.
func (k IdempotencyKind) Valid() bool {
	switch k {
	case IdempotencyUnknown, IdempotencySafe, IdempotencyIdempotent, IdempotencyToken:
		return true
	default:
		return false
	}
}

// Idempotency is the resolved idempotency classification of an Operation. It
// reifies the spec's shorthand states unknown | safe | idempotent |
// idempotency_token(param); TokenParam is set only for the token kind
// (docs/ir/operations.md).
type Idempotency struct {
	// Kind is the idempotency class.
	Kind IdempotencyKind `json:"kind,omitempty"`
	// TokenParam is the ID of the idempotency-token parameter; set only when
	// Kind is IdempotencyToken.
	TokenParam ParameterID `json:"tokenParam,omitempty"`
}

// PageStrategy names the pagination mechanism of an Operation
// (docs/ir/interaction-patterns.md).
type PageStrategy string

// Pagination strategies.
const (
	// PageStrategyCursor is opaque-cursor pagination.
	PageStrategyCursor PageStrategy = "cursor"
	// PageStrategyOffset is numeric-offset pagination.
	PageStrategyOffset PageStrategy = "offset"
	// PageStrategyPage is page-number pagination.
	PageStrategyPage PageStrategy = "page"
	// PageStrategyLinkHeader is RFC 5988 Link-header pagination.
	PageStrategyLinkHeader PageStrategy = "link_header"
	// PageStrategyNextLink is body next-link pagination.
	PageStrategyNextLink PageStrategy = "next_link"
	// PageStrategyToken is continuation-token pagination.
	PageStrategyToken PageStrategy = "token"
)

// Valid reports whether s is one of the strategies declared above. The empty
// string is not one: a pagination always names its mechanism. irverify calls
// this so that an invented or missing strategy is reported.
func (s PageStrategy) Valid() bool {
	switch s {
	case PageStrategyCursor, PageStrategyOffset, PageStrategyPage, PageStrategyLinkHeader, PageStrategyNextLink,
		PageStrategyToken:
		return true
	default:
		return false
	}
}

// Pagination describes an Operation's pagination
// (docs/ir/interaction-patterns.md).
type Pagination struct {
	// Strategy is the pagination mechanism.
	Strategy PageStrategy `json:"strategy,omitempty"`
	// IsInferred reports heuristic detection (OpenAPI name-matching policy) vs
	// declared (Smithy/TypeSpec).
	IsInferred bool `json:"isInferred"`
	// InputCursor is the input that continues iteration, a parameter or a
	// request-body field.
	InputCursor *InputPath `json:"inputCursor,omitzero"`
	// InputLimit is the page-size input, a parameter or a request-body field.
	InputLimit *InputPath `json:"inputLimit,omitzero"`
	// Items is where result items live in the response — a path, not a name.
	Items *PropertyPath `json:"items,omitzero"`
	// NextCursor is the continuation source in the response.
	NextCursor *PropertyPath `json:"nextCursor,omitzero"`
	// HasMore is the response's flag saying another page follows: true
	// continues. nil = the source states none.
	HasMore *PropertyPath `json:"hasMore,omitzero"`
	// NextLink is the next-page link in the response.
	NextLink *PropertyPath `json:"nextLink,omitzero"`
	// PrevLink is the previous-page navigation link.
	PrevLink *PropertyPath `json:"prevLink,omitzero"`
	// FirstLink is the first-page navigation link.
	FirstLink *PropertyPath `json:"firstLink,omitzero"`
	// LastLink is the last-page navigation link.
	LastLink *PropertyPath `json:"lastLink,omitzero"`
	// TotalCount is the total-count source in the response, counting items.
	TotalCount *PropertyPath `json:"totalCount,omitzero"`
	// TotalPages is the page-count source in the response, counting pages.
	TotalPages *PropertyPath `json:"totalPages,omitzero"`
	// Stop lists when iteration ends, each once, any one ending it; empty = the
	// source states no rule, which a consumer does not guess.
	Stop []PageStop `json:"stop,omitempty"`
}

// PageStop is one condition that ends pagination
// (docs/ir/interaction-patterns.md#pagination).
type PageStop string

// Page stop conditions.
const (
	// PageStopEmpty ends iteration at a page holding no items.
	PageStopEmpty PageStop = "empty"
	// PageStopNoNext ends it at a page whose next cursor or next link is
	// empty, null or absent.
	PageStopNoNext PageStop = "no_next"
	// PageStopShort ends it at a page holding fewer items than the limit asked
	// for.
	PageStopShort PageStop = "short"
	// PageStopTotal ends it once the items read reach TotalCount, or the pages
	// read reach TotalPages.
	PageStopTotal PageStop = "total"
	// PageStopNoMore ends iteration at a page whose HasMore is false, null or
	// absent.
	PageStopNoMore PageStop = "no_more"
)

// Valid reports whether s is one of the conditions declared above. PageStop is
// a bare string enum, so nothing rejects an invented one on the wire, and a
// consumer ending its loop has no arm for it; irverify calls this so such a
// value is reported rather than ignored.
func (s PageStop) Valid() bool {
	switch s {
	case PageStopEmpty, PageStopNoNext, PageStopShort, PageStopTotal, PageStopNoMore:
		return true
	default:
		return false
	}
}

// PropertyPath addresses a member within a type by identity, not by name
// (docs/ir/interaction-patterns.md).
type PropertyPath struct {
	// Root is the type the path roots in; nil = determined by context (the
	// enclosing response body, message payload, …).
	Root *TypeRef `json:"root,omitzero"`
	// Location is "" = body/payload | "header"; continuation tokens and reply addresses
	// can live in response/message headers, not just bodies.
	Location string `json:"location,omitempty"`
	// Segments are the ordered property IDs walked from the root; no entry is
	// empty.
	Segments []PropertyID `json:"segments,omitempty"`
}

// InputPath addresses a value an operation's request carries: a parameter or a
// member within one, or the request body or a member within it
// (docs/ir/interaction-patterns.md).
type InputPath struct {
	// Param is the ID of the parameter the path roots in; nil = the request
	// body, which Segments then walk into, of an operation that sends one.
	Param *ParameterID `json:"param,omitzero"`
	// Segments are the ordered property IDs walked from the parameter or the
	// body; no entry is empty, and none at all addresses the root whole.
	Segments []PropertyID `json:"segments,omitempty"`
}

// LongRunning describes long-running-operation semantics
// (docs/ir/interaction-patterns.md).
type LongRunning struct {
	// FinalStateVia is "operation-location" | "status-monitor" | "original-uri" |
	// … — how the final state is located.
	FinalStateVia string `json:"finalStateVia,omitempty"`
	// PollingOperation is the declared poll op (Azure.Core @pollingOperation — a
	// library convention, not core TypeSpec); when set, never empty.
	PollingOperation *OperationID `json:"pollingOperation,omitzero"`
	// FinalOperation is the declared final-result op (Azure.Core @finalOperation);
	// when set, never empty.
	FinalOperation *OperationID `json:"finalOperation,omitzero"`
	// PollingType is the status-monitor type.
	PollingType *TypeRef `json:"pollingType,omitzero"`
	// FinalType is the final-result type.
	FinalType *TypeRef `json:"finalType,omitzero"`
	// ResultPath locates the final result within the polling response.
	ResultPath *PropertyPath `json:"resultPath,omitzero"`
}

// ParamChoice is one choice among alternative sets of an operation's
// parameters: of the parameters its variants name, a request carries those of
// one variant only. A compiler writes one only over parameters its source
// declares one by one; a sum the source declares is a Union.
type ParamChoice struct {
	// Name names the choice.
	Name Naming `json:"name"`
	// Required reports that a request carries a parameter of the choice;
	// false = it may carry none.
	Required bool `json:"required"`
	// Variants are the alternatives, two or more.
	Variants []ParamVariant `json:"variants,omitempty"`
}

// ParamVariant is one alternative of a ParamChoice.
type ParamVariant struct {
	// Name names the variant.
	Name Naming `json:"name"`
	// Params are the parameters of the operation a request picking the variant
	// may carry, one or more, each once. Nothing says they travel together.
	Params []ParameterID `json:"params,omitempty"`
}
