# Planned lowerings

The lowering each format without a compiler is planned to follow, and where each format with one
states its rules.

A format whose compiler exists states its lowering rules in a specification beside it, under
`docs/compilers/`, one rule per entry; the [IR design](../ir/README.md) keeps the shapes they
lower into. A format whose compiler is still to come keeps its planned lowering here, as a list of
highlights, and the list moves to a specification of its own when the compiler lands.

| Format | Lowering rules |
|---|---|
| **OpenAPI 3.x** | [`compilers/openapi.md`](./openapi.md) |
| **Swagger 2.0** | lifted inside the OpenAPI compiler: [`swagger-lift`](./openapi.md#swagger-lift) |

## TypeSpec

- consumed post-check (monomorphized, `isFinished`)
- template instances → TypeCommon.Instantiation incl. value args → TemplateArg
- models → Model w/ Base + spread provenance → Mixins
- `Record<T>` → MapT, and a `Record` spread or extended beside properties → AdditionalProperties
- scalars → Scalar chains, constructors in values → Value.Constructor
- `@encode`/`@format` → Encoding triple, an encoding TypeSpec knows under the name the IR documents
  for it ([encodings](../ir/constraints.md#encodings)), which keys an emitter's rows: `rfc3339`,
  `unixTimestamp`, `seconds`, `base64` and `base64url` as written, `rfc7231` → `http-date` and
  `ISO8601` → `iso8601`; any other name, `milliseconds` among them, as written with its wire type.
  The encoding TypeSpec's HTTP library specifies for a position by default without applying it,
  `rfc7231` for a `utcDateTime` or `offsetDateTime` header, is written as that position's Encoding,
  a header parameter's own `Parameter.Encoding`, the same way, as `http-date`
  ([values as text](../emitters/refine/text.md#other-formats))
- `@encodedName` → WireNameByFormat at property AND type level
- unions w/ named variants → closed Union, `@discriminated` → WireTagged +
  Discriminator.PropertyName/Envelope/EnvelopeValueName
- `| null` → Nullable
- visibility classes (incl. custom, `@invisible` → Visibility.InvisibleInEveryLifecycle) →
  Visibility, op overrides → ParameterVisibility/ReturnTypeVisibility
- `@patch` implicitOptionality → HTTPBinding.PatchImplicitOptionality
- interfaces → OperationGroups (versionable)
- `@overload` → OverloadOf
- `@sharedRoute` → SharedRoute
- `@service` → Service
- versioning decorators incl. `@typeChangedFrom`/`@madeOptional`/`@madeRequired` and add/remove
  cycles → Availability timeline (on members/variants/params too)
- pagination decorators incl. prev/first/last links and header continuation tokens → Pagination
  PropertyPaths (In:"header"), and a `@continuationToken` or `@pageSize` on a body property → an
  `InputPath` with no `Param`
- Azure.Core `@pollingOperation`/`@finalOperation` → LongRunning
- multipart w/ parts → Content.Encoding/PartEncoding, `Http.File` → FileInfo (content-type set,
  contents chain, filename location)
- streams/SSE → StreamDetail + the streaming Content's Stream + Variant.Event (contentType,
  terminal)
- `@error` → the response becomes an `ErrorCase`, whose payload `irfacts.DocumentFacts.Usage` marks
  `UsageError`
- `@example`/`@opExample` → Examples (Input/Output pairs)
- `@pattern` message → Constraints.PatternMessage
- `@mediaTypeHint` → TypeCommon.MediaTypeHint
- `never` members deleted + diagnostic per
  [boundaries](../ir/boundaries.md#degraded-constructs)
- tuples → Tuple with `Constraints.MinItems = len(ElementTypes)` and no Rest, since a TypeSpec tuple
  requires every position and admits nothing past them
- TCGC client-shaping decorators (`@clientName`, `@access`, `@usage`, `@scope`, `@override`, …) →
  namespaced Unmodeled (`out_of_scope`) consumed by emitter policy, never IR semantics
- values/consts incl. enum-member refs → Values channel

## Smithy 2.0

- structures → Model, mixins → Mixins (non-structure mixins flattened — spec-sanctioned)
- `document` → Any
- map shapes → MapT (key shape → Key, nil for `smithy.api#String`, `@length` → Constraints)
- unions → open WireTagged Union (`Closed` false), member `@jsonName` → Variant.WireName
- enum/intEnum → Enum (open by default)
- `@sparse` → element Nullable
- traits: constraints → Constraints, `@paginated` → Pagination (declared), `@retryable` →
  ErrorCase.Retryable + Throttling, `@error` fault → ErrorCase.Fault, `@readonly` → Idempotency
  safe, `@idempotent`/`@idempotencyToken` → Idempotency, `@sensitive` → Sensitive/Secret, `@unstable`
  on an operation or a resource → Stability `alpha` (Operation, OperationGroup), `@internal` on a
  type → Access by compiler policy, and either on any other shape or member kept under `no_ir_home`
  ([access](../ir/boundaries.md#access)), `@tags` →
  Tags, `@clientOptional`/`@input` → Property.ClientOptional (+InputOnly), `@addedDefault` →
  DefaultAdded, root-shape `@default` pushed down to properties w/ provenance
- `@streaming` blob → StreamDetail + the payload Content's Stream (+`@requiresLength` →
  RequiresLength)
- event streams → StreamDetail.Events union + the payload Content's Stream +
  Property.EventHeader/EventPayload + Initial messages
- service-level errors → Service.CommonErrors
- protocol traits → Service.Protocols
- service `rename`/`version` → Service.Renames/Version
- resources → OperationGroup + ResourceInfo (identifiers, properties, lifecycle incl.
  put/@noReplace, instance vs collection ops)
- http traits → HTTPBinding incl. a greedy label `{name+}` → PathPattern `**` with no AllowReserved,
  since Smithy percent-encodes every character of one but a `/` and the unreserved ones, a `%` among
  them ([values as text](../emitters/refine/text.md#escaping)), `@endpoint`/`@hostLabel` →
  HostPrefix/host location (additive binding), `@httpPrefixHeaders` → a header binding's Prefix on
  an input and `@httpQueryParams` → a query binding's Prefix of `""` ([prefix
  bindings](../ir/http-binding.md#prefix-bindings)), and `@httpPrefixHeaders` → a Header's Prefix on
  an output or an error ([prefix headers](../ir/responses.md#prefix-headers)), `@httpResponseCode`
  → Response.StatusCodeProperty, `@requestCompression` → Compression, `@httpChecksumRequired` →
  ChecksumRequired
- `@auth` order → priority-ordered Auth, `@optionalAuth` → empty option
- `@jsonName` → WireName
- `@mediaType` → Encoding.MediaType
- `@timestampFormat`, the text an HTTP binding gives a position by default, `http-date` for a
  timestamp in a header, `date-time` for one in a label or a query and base64 for a `@mediaType`
  string in a header, and the format a protocol gives a timestamp where neither says → that
  position's Encoding, a parameter's own `Parameter.Encoding`
  ([values as text](../emitters/refine/text.md#other-formats)), under the names
  the IR documents ([encodings](../ir/constraints.md#encodings)), which key an emitter's rows:
  `http-date` as written, `date-time` → `rfc3339`, and `epoch-seconds` → `unixTimestamp` with a
  `float64` WireType, the number with a fraction Smithy writes, and the `@mediaType` string in a
  header → `base64` with a `string` WireType over the string shape, text to encode
  ([encodings](../ir/constraints.md#encodings), [a row keyed by an
  encoding](../emitters/contract/type-table.md#a-row-keyed-by-an-encoding))
- xml traits → XMLHints at type and property level
- `@examples` → Examples (Input/Output/Error)
- waiters + rules-engine traits → verbatim Unmodeled (`out_of_scope`,
  [boundaries](../ir/boundaries.md#deliberate-exclusions))
- `smithy.api#Unit` → nil payload / shared empty Model for tag-only variants
- other traits → namespaced Unmodeled

## GraphQL

- [GraphQL binding](../ir/graphql-binding.md)
- interfaces (incl. interface hierarchies) → Abstract models + Implements
- field arguments → Property.Args
- input objects → `InputOnly` models, `@oneOf` inputs → closed `InputOnly` WireTagged Exclusive
  Union; output unions → open Unions (`Closed` false)
- non-null wrapping → Required/Nullable (all `[T!]!` combinations via per-layer list nodes)
- defaults on args AND input fields → Default (list-input coercion normalized)
- custom scalars → Scalar{Base: nil}, `@specifiedBy` → Unmodeled
- deprecation w/ reason at every location incl. args/input fields
- directives → ordered-array Unmodeled convention + document-level definitions

## AsyncAPI

- servers w/ protocols/protocolVersion/security → Servers (named, w/ Auth)
- channels → Channels (Address nil = unknown), messages → Document.Messages registry referenced by
  ID; a channel's `servers` → Channel.Servers, and one naming none lists every server, which
  AsyncAPI reads it as available on ([servers](../ir/servers.md))
- operations send/receive → Operation + MessageBinding, no-reply sends → OneWay
- reply objects → Reply (static channel + dynamic PropertyPath address + message set)
- correlation IDs → PropertyPath (In: header|payload)
- message headers → hoisted header model (Headers *TypeRef)
- message examples → Example{Headers, Value} pairs
- multi-format payload schemas → Content.SchemaFormat + verbatim schema in Unmodeled (Avro payloads
  lower through the type graph: record→Model, map→MapT, enum→closed Enum w/ FallbackMember,
  fixed→bytes w/ length, decimal→Constraints.Precision/Scale, aliases→Naming.Aliases)
- parameter `location` → Parameter.ValueFrom
- traits applied by merge w/ provenance
- protocol bindings at server/channel/operation/message level → raw Bindings maps
- payload JSON-Schema lowering shared with OpenAPI

## Protobuf

- messages → Model w/ WireIDs
- oneof → WireTagged Exclusive Union, open (`Closed` false: an unknown field leaves no case set), w/
  variant WireIDs + Flatten on the synthetic wrapper property
  (oneof members are top-level wire fields; synthetic oneofs from proto3 `optional` do NOT lower to
  unions — they are presence markers)
- presence disciplines → Property.Presence (never Nullable)
- enums → Enum open/closed per syntax/edition, allow_alias → duplicate member values
- map/repeated → MapT/List (a `string` map key → nil Key; packed/expanded → List.Encoding)
- groups / editions DELIMITED → nested Model + Encoding "delimited"
- scalar wire variants → Encoding under the IR's names
  ([encodings](../ir/constraints.md#encodings)): `sint32`/`sint64` → `zigzag`,
  `fixed32`/`fixed64`/`sfixed32`/`sfixed64` → `fixed`
- non-finite float defaults (`inf`, `-inf`, `nan`) → Value kinds `infinity`, `negative-infinity`, `nan`
- `extend` fields → Property.ExtensionOf, extension ranges → Model.ExtensionRanges
- well-known types → External (wrapper types → External or nullable primitive per injectable policy)
- custom options → namespaced Unmodeled (proto-JSON), file options keyed by path in
  Document.Unmodeled
- services/rpcs → Service/Operation + RPCBinding
- streaming modifiers → StreamingMode + StreamDetail, and Stream on a streamed message's Content
- gRPC transcoding (google.api.http) → additional HTTPBinding entries (slice), path patterns →
  PathPattern, nested bindings → ParamPath, response_body → ResponseBodyPath
- reserved ranges → Unmodeled (guarded by validate pass)
- comments → Docs, and a `[Name][pkg.Type]` cross-reference in one → a `Docs.Refs` span over the text
  as written

## Erlang/OTP

- [Erlang/OTP binding](../ir/otp-binding.md)
- `-type`/`-spec` type language → type graph: tuples → Tuple with
  `Constraints.MinItems = len(ElementTypes)` and no Rest, `tuple()` of any arity → Tuple with no
  ElementTypes and a Rest of the top type, tagged-tuple unions → WireTagged Union +
  Discriminator.TupleElementIndex, records → Model{Positional} w/ 1-based WireIDs, atoms → symbol
  Values / Literal types / `Scalar{Base: string, Encoding: "erlang:atom"}`, integer ranges → integer
  Scalar + Min/Max, maps `:=`/`=>` → Properties(Required)/AdditionalProperties w/ typed keys, a map
  of `=>` associations alone → MapT, `pid()`/`port()`/`reference()`/`fun()` → External, `string()` →
  List of char scalar, parametrized types monomorphized w/ Instantiation
- behaviours: gen_server call/cast → Operations + OTPBinding (cast → OneWay), info → channel
  Messages received, gen_event → Channel w/ N messages, gen_statem states →
  `Unmodeled["otp:states"]`
- registered process → Channel.Address, registration kind → Channel.Bindings["otp"]
- reply-union Errors split → injectable Inferred policy
- bit-sized binaries/map assoc lists/`-opaque` →
  [boundaries](../ir/boundaries.md#degraded-constructs) degraded lowerings
- `-deprecated` → Deprecation
- `-doc`/EDoc → Docs, and an EDoc `{@link}` to a type in one → a `Docs.Refs` span over the text as
  written
