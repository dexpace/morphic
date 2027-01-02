# Interaction patterns

Part of the [IR design](./README.md). Pagination, long-running operations and streaming: an
operation that takes more than one request and one response.

## Pagination

```go
type Pagination struct {
    Strategy   PageStrategy   // cursor | offset | page | link_header | next_link | token; never
                              // empty: irverify reports another (ir/unknown-page-strategy)
    IsInferred bool           // heuristic (OpenAPI name-matching policy) vs declared (Smithy/TypeSpec)
    InputCursor  *InputPath   // which input continues iteration: a parameter, the body, or a member
    InputLimit   *InputPath
    Items        *PropertyPath // where result items live in the response — a PATH, not a name
    NextCursor   *PropertyPath // continuation source in the response
    HasMore      *PropertyPath // the flag saying another page follows: true continues
    NextLink     *PropertyPath
    PrevLink     *PropertyPath // server-driven navigation links beyond next
    FirstLink    *PropertyPath // (TypeSpec @prevLink/@firstLink/@lastLink, OpenAPI links)
    LastLink     *PropertyPath
    TotalCount   *PropertyPath // counts items
    TotalPages   *PropertyPath // counts pages
    Stop         []PageStop    // when iteration ends, any one ending it; empty = none stated
}

type PageStop string // "empty" | "no_next" | "short" | "total" | "no_more"

type PropertyPath struct {
    Root     *TypeRef  // the type the path roots in; nil = determined by context
                       // (the enclosing response body, message payload, …)
    Location string    // "" = body/payload | "header" — continuation tokens and reply addresses
                       // can live in response/message headers, not just bodies
    Segments []PropertyID
}
type InputPath struct{ Param *ParameterID; Segments []PropertyID } // nil Param = the request body;
                                                            // no Segments = the root whole
// InputPath.Param, like Idempotency.TokenParam, names a parameter of the operation
// carrying it: another operation's ParameterID, or a field argument's, is a well-formed
// reference to the wrong parameter, and passes.Validate rejects it
// (pass/param-binding-mismatch).
```

An input the pagination reads is an `InputPath`: a parameter and, for a member of one, the path into
it, or, with no parameter, a path into the request body, since a search endpoint taking its cursor
or page size as body fields is as common as one taking them as query parameters. With no segment
either, it is the request body whole, as a [link](./responses.md#links) can pass it on. Either reads
the body its operation sends, which an operation with no `Request` cannot (`ir/input-body-absent`).
`TotalCount` counts items and `TotalPages` pages, the two totals an API returns. `HasMore` is the
page's flag saying another page follows, `true` continuing, as `has_more` or `is_truncated` says it
and a GraphQL connection's `pageInfo.hasNextPage`; nil states none.

`Stop` is when iteration ends, which the source states and no consumer can recover from the other
fields: the same cursor shape ends at an empty page on one API and at an empty next cursor on
another. The conditions are a closed set, each listed once and any one ending the loop
(`ir/unknown-page-stop` for one outside it, `ir/set-entry-duplicate` for a repeat):

| Stop | Iteration ends at a page |
|---|---|
| `empty` | holding no items |
| `no_next` | whose next cursor or next link is empty, null or absent |
| `short` | holding fewer items than the limit asked for |
| `total` | after which the items read reach `TotalCount`, or the pages read reach `TotalPages` |
| `no_more` | whose `HasMore` is false, null or absent |

`no_more` reads the flag, so it is listed only beside a `HasMore` (`ir/page-stop-without-flag`).
`HasMore` may be set with no `no_more`, as `TotalCount` may with no `total`. A flag whose `true`
ends the walk is not this field: no measured page states one, and it can land later as a path and a
stop of its own without reshaping this one. `no_next` is no substitute where a page states the
flag, since such a page may hand back a cursor on its last page as well.

An empty `Stop` states no rule, and a consumer reads none into the shape: where a pager then ends is
the emitter's ([pagination](../emitters/operations/pagination.md#where-a-page-walk-ends)). A
`Pagination` marked `IsInferred` holds a heuristic's reading, `Stop` among it: a promotion's of an
extension ([promotion](./unmodeled.md#promotion)), or a compiler policy's of the names a source uses
where neither a keyword, which an OpenAPI document has none of, nor an extension a promotion reads
speaks of a walk ([`pagination-policy`](../compilers/openapi.md#pagination-policy)).

## Long-running operations

```go
type LongRunning struct {
    FinalStateVia string          // "operation-location" | "status-monitor" | "original-uri" | …
    PollingOperation *OperationID // declared poll op (Azure.Core @pollingOperation — a library
                                  // convention, not core TypeSpec)
    FinalOperation   *OperationID // declared final-result op (Azure.Core @finalOperation)
    PollingType   *TypeRef
    FinalType     *TypeRef
    ResultPath    *PropertyPath
}
```

Smithy **waiters** (`smithy.waiters#waitable`) are *not* folded into `LongRunning` —
acceptor lists and JMESPath matchers are preserved verbatim in `Operation.Unmodeled`
([boundaries](./boundaries.md#deliberate-exclusions)).

## Streaming

```go
type StreamingMode string      // "" (none) | "client" | "server" | "bidirectional"

type StreamDetail struct {
    Events  *TypeRef   // stream element type, of any kind; nil where the contents that stream
                       // name different elements, which stay on the payload. For a format with
                       // event streams it is a WireTagged Union of event models: within an event
                       // model, Property.EventHeader marks frame-header members and
                       // Property.EventPayload marks a raw-payload member (Smithy
                       // @eventHeader/@eventPayload), and per-event content types and terminal
                       // events live on Variant.Event
    Initial *TypeRef   // initial-request / initial-response message preceding the stream
                       // (Smithy event stream initial messages); nil = none
    RequiresLength bool // the streamed content must have a known finite length up front
                        // (Smithy @requiresLength) — changes the generated parameter type
    Terminator *string          // frame data ending the stream, no element ([DONE]); nil = none
    Condition  *StreamCondition // the request input asking for the stream; nil = it always streams
}

type StreamCondition struct { Input InputPath; Value Value }
```

Streaming mode is on the operation core because it is protocol-independent (gRPC streams, SSE,
WebSocket, Smithy event streams all project onto it). An operation that does not stream holds the
zero mode, as `IdempotencyUnknown` and `AdditionalUnspecified` are their fields' absent states, so
such an operation encodes no member; a `"none"` spelling would add one to nearly every operation and
say nothing `RequestStream` and `ResponseStream` do not. `Streaming` summarizes an operation, and a
stream belongs to one content of its payload, so an OpenAPI operation can offer `application/json`
beside `application/x-ndjson`: `Content.Stream` marks each content that streams
([payloads](./payloads.md#a-content-that-streams)), and the plan chooses among them
([streams](../emitters/plan/streams.md)). The wire mechanism (SSE vs JSON Lines vs WS frames vs
length-prefixed events) has no field of its own: over HTTP the streaming content's `MediaType`
states it, another binding frames its own messages, and the plan derives which
([streams](../emitters/plan/streams.md)). `Content.Item` declares what one item is; a compiler that
reads a stream from a media type alone names what one frame holds as `Events`, a list `Type`'s
`ElementType`, else the `Type`, or `bytes` for a file, whose `Type` describes the whole, a reading
the operation's `Provenance.Inferred` and each such content's `Stream.Inferred` mark. An element
need not be a union, and `Variant.Event` applies only where it is one.

**A sentinel that ends a stream** is `Terminator`, the frame's data verbatim: many event-stream APIs
end with a frame such as `data: [DONE]` that is no event and must not be decoded as one, and
without the field every emitter hard-codes or guesses it. It is the data, compared whole, not an
element type, since the sentinel sits outside the element's schema; an event a union lists that ends
the stream is `Variant.Event.Terminal`, which is a variant and is decoded as one. It is never empty,
as an empty one would match a frame holding no data, a keep-alive among them
(`ir/stream-terminator-empty`).

**A stream sent only when asked** carries a `Condition`: the request input and the value that ask
for it, as a body's `stream: true` does, the operation otherwise sending or returning that side's
non-streaming contents. That side's payload then lists both contents, and the plan offers the typed
pair of methods such an API calls for ([streams](../emitters/plan/streams.md)). Lowering such an
operation to two operations sharing one route (`SharedRoute`), each with a literal-typed selector,
was weighed and declined: the source declares one operation, so two would mint an operation no
position names, and the selector would be a type the document never wrote.
