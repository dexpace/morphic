# `plan.Operation` — the fixed per-operation decision set

Adopted from oagen's production `OperationPlan` (prior-art §1), the decision set the emitters
demonstrably needed:

```go
type Operation struct {
    PrimaryResponse *ir.Response      // SDK-ergonomic pick; IR keeps ALL responses
    Return          ResponsePlan      // how the primary response is read
    OtherResponses  []PlannedResponse // every other response the operation declares (responses.md)
    RequestContent  *ir.Content       // the request content chosen; nil = no body
    RequestText     map[string]TextPlan // by Content.MediaType as written, what of the chosen
                                      // content, and of every content of an operation the API
                                      // sends, holds a value no style arranges (responses.md);
                                      // a content holding none has no entry
    Errors          []PlannedError    // every failure the operation declares, ranges collapsed
                                      // (404/4XX/catch-all)
    Page            *PagePlan         // nil = not paginated
    Stream          *StreamPlan       // nil = neither direction streams (docs/ir/interaction-patterns.md)
    LRO             *LongRunningPlan  // nil = not long-running
    Stability       ir.Stability      // its own tier, else its nearest group's; "" = none
                                      // states one (../operations/stability.md)
    Auth            []AuthOption      // OR-of-ANDs, priority-ordered (../operations/auth.md)
    Effects         Effects           // what calling it may change: declared, else by what its
                                      // binding defines (policy.md)
    Bindings        BindingView       // per-protocol param/request/response view from
                                      // OperationBindings
    Inferred        map[string]ir.Provenance  // which fields above were heuristic (INV6), by path:
                                              // "Page.FirstPage" (policy.md)
}

// The remaining operation-facet plans. Each is nil when the facet is absent, so a refiner's
// presence check is a nil check, and each carries only classified facts — never a target type.

type PagePlan struct {                // item-type unwrap is a PLAN decision
    Strategy   ir.PageStrategy
    ItemType   *ir.TypeRef            // element type items resolve to, unwrapped from the envelope
    ItemPath   *ir.PropertyPath       // where items live — a PATH (may be nested / in headers)
    CursorIn   *ir.InputPath          // a parameter, the request body, or a member of either
    CursorOut  *ir.PropertyPath
    LimitIn    *ir.InputPath          // the page-size input, which a short page is measured by
    FirstPage  *ir.Value              // under page: the first page's number, never nil there
                                      // (policy.md); nil under any other strategy
    TotalCount *ir.PropertyPath       // the items in all, which "total" reads
    TotalPages *ir.PropertyPath       // the pages in all, which "total" reads
    HasMore    *ir.PropertyPath       // the page's flag that another follows, which "no_more" reads
    Stop       []ir.PageStop          // the IR's stop rules; empty = none stated, none guessed
    Inferred   bool                   // heuristic pagination (may be disabled by policy)
}

type LongRunningPlan struct {         // maps ir.LongRunning (docs/ir/interaction-patterns.md)
    FinalStateVia string              // "operation-location" | "status-monitor" | "original-uri" | …
    PollOp     *ir.OperationID        // declared polling operation; nil = poll the start op's monitor
    FinalOp    *ir.OperationID        // declared final-result operation; nil = result is inline
    PollType   *ir.TypeRef            // status-monitor type
    FinalType  *ir.TypeRef            // what PollUntilDone resolves to
    ResultPath *ir.PropertyPath       // where the final result lives in the terminal response
}

type Effects struct {
    Safe       bool                   // asks for no change on the server (RFC 9110 §9.2.1)
    Idempotent bool                   // a second call changes nothing the first did not
                                      // (RFC 9110 §9.2.2); true of every safe operation
}

type AuthOption struct {              // one option in the OR-of-ANDs; slice order is PRIORITY order
    Schemes []ir.SchemeUse            // ALL must be satisfied together; empty = "no auth is acceptable"
}
```

How `Return`, `OtherResponses` and `Errors` read a response is in [responses](responses.md), and
`StreamPlan` is in [streams](streams.md). An operation the API sends keeps each field's meaning, its
responses written rather than read ([operations the API sends](../operations/inbound.md)).

`PrimaryResponse` and the contents a `ResponsePlan` chooses are the *one legitimate home* for the
collapse oagen performs destructively in its compiler and Morphic forbids there (INV2): the IR keeps
every response and content type whole; "pick a primary for the ergonomic method" happens here,
lowered late. The content ranking (`json > form > multipart > binary`) is a shared, overridable plan
helper (resolves [open question 3](../../ir/open-questions.md)).

Some facts oagen's plan carries are not here, by the [plan-or-refine test](plan-or-refine.md).
Whether there is a body and whether the operation is one-way are stated by the IR, so a refiner
reads them there, `Operation.Request` and `Operation.OneWay`, as it reads the idempotency-token
parameter `Operation.Idempotency` names. Whether the operation is safe or idempotent is `Effects`,
since the IR states it for few operations and a binding, an HTTP method or a GraphQL operation's
kind, states it for most ([plan policy](policy.md#an-operations-effects-come-from-its-binding)).
A choice among parameters is read from the IR, `Operation.ParamChoices`, as the idempotency-token
parameter is: the IR states it and the plan classifies nothing.
And whether an operation's inputs are passed positionally or inside an options object differs by
language, so it is each target's ([request shaping](../refine/requests.md)); the neutral facts it is
decided from are already here — `BindingView` says where each input binds, and `Parameter.Required`
and `Payload.Required` which are required — so moving the decision out added no field.
