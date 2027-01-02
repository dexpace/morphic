# How a response is read

`Return`, `OtherResponses` and `Errors` ([plan.Operation](operations.md)) each hold a response the
operation declares, read by one `ResponsePlan`.

```go
// ResponsePlan is how one response reaches its reader. A success and a failure are read by the
// same rules, so the choice, the shapes, the codec and the headers have one home.
type ResponsePlan struct {
    Shape    BodyShape     // value | void | raw | stream
    Content  *ir.Content   // the content chosen from the payload; nil = nothing to read
    Type     *ir.TypeRef   // what a value body gives its reader, of any kind; nil unless
                           // Shape is value
    Envelope *EnvelopeRead // how an enveloped body is read; nil = the body decodes into
                           // Type (below)
    Headers  []ir.Header   // the headers the response declares, each whole (below)
    Text     TextPlan      // what of Content and Headers holds a value no style arranges
}

// TextPlan is what of one content, and of a response's headers, holds a value no style arranges,
// which its reader gets and its writer is given as text
// (../refine/text.md#a-value-no-style-arranges).
type TextPlan struct {
    Content  bool            // the content itself: a text/plain one whose type is no leaf, or a
                             // response's form or multipart one read raw (below)
    Props    []ir.PropertyID // a request content's fields and parts, in plan.Type.FlattenedProperties
                             // order; a response's headers, in Headers' order
    CatchAll bool            // a request content's fields and parts no member declares: its
                             // model's catch-all's, or its entries where its type is a map
}

// EnvelopeRead is a body one of plan.Policy.Envelopes matched (policy.md), as it is read here.
type EnvelopeRead struct {
    Name     string           // the Envelope that matched
    Body     ir.TypeRef       // what the body decodes into: the chosen content's type
    Value    *ir.PropertyPath // where Type sits inside Body; nil = Type is Body, read whole
    Flag     *ir.PropertyPath // the member saying whether the call succeeded; nil = none
    Succeeds []ir.Value       // the Flag values meaning it succeeded
    Failures []ir.TypeRef     // what a failing body may decode into: the first whose flag admits
                              // the value read (below); none admitting it = the target's untyped
                              // JSON
}

// BodyShape is how a body reaches its reader, a small closed enum:
type BodyShape string                 // "value" | "void" | "raw" | "stream"

type PlannedResponse struct {
    Conditions        ir.ResponseConditions // the statuses it answers, ranges collapsed
    Response          ResponsePlan          // how it is read (below)
    MatchesReturnType bool                  // it decodes to the type Return does, so a method
                                            // returns it likewise
}

type PlannedError struct {
    Conditions ir.ResponseConditions  // the statuses it answers, ranges collapsed
    Response   ResponsePlan           // how it is read (below); Type is of any kind
    Fault      string                 // "" | "client" | "server" — declared; "" = by status (../operations/errors.md)
    Retryable  *bool                  // declared (nil = unknown) → wins over policy (../contract/runtime-policy.md)
    Throttling *bool                  // declared throttling class (nil = unknown)
}
```

## One choice

A payload may offer several contents, and `plan.Policy.ContentRanking` ([plan policy](policy.md))
chooses the one a `ResponsePlan` or a `StreamSide` reads and the one `RequestContent` sends. A
success, a failure, a request and each side of a stream share that helper, so two targets cannot
read one 429 as different media types, or send one request as them. An entry is one of four classes
— `json` is `application/json` and any `+json` suffix, `form` is
`application/x-www-form-urlencoded`, `multipart` any `multipart/*` and `binary`
`application/octet-stream` — or a single media type. A media type is compared lowercased, trimmed
and cut at its first `;`, as RFC 6838 §4.2 and the compiler's own reading
([`media-types`](../../compilers/openapi.md#media-types)) have it, since `Content.MediaType` keeps
the key as written. A media type no entry ranks comes after every one that is ranked, and a tie goes
to the smaller key by bytes, since a format's map of media types has no order to honour.

One tie is settled before that. Under `plan.Policy.MergePatch`, among the contents of a `PATCH`
request whose binding leaves `PatchImplicitOptionality` nil, an `application/merge-patch+json`
content, compared as above, comes before every content it ties with, and `plan.Operation.Inferred`
marks `RequestContent` where that decided. The plan relaxes that content's members
([plan.Type](types.md#what-a-patch-relaxes)), and a relaxed shape no request carries relaxes
nothing: `application/json` is the smaller key, and each of the golden spec's six merge patches sits
beside one (spec @bc6fad24, morphic @fa253fe19). A ranking that names either media type by itself
places it as written, so a configuration can still send `application/json`, and with the policy off
the tie goes to the smaller key. T-59 holds it.

## Body shapes

`Shape` says how a body is read, not what it holds: what it holds is `Type`, and every type kind
already has a lowering ([step list](../refine/steps.md)), so a shape per kind would repeat the type
in a second channel. The first rule that applies decides:

1. **`void`** — nothing is read: the operation has no primary response ([plan policy](policy.md)),
   or the response carries no content. A binding can leave a response no body too, as an HTTP `HEAD`
   does, which is that binding's `NoBody` and no `Shape`, since another binding of the operation may
   carry one: a target lowering such a binding reads every response as `void`
   ([bindings](bindings.md)). An operation with no primary response returns only an error, and
   "Which entry answers" below says which statuses raise one.
2. **`raw`** — the chosen content is a file (`Content.File`, [payloads](../../ir/payloads.md)): the
   body reaches the caller unread, a byte stream beside the media type it arrived as, and nothing
   decodes it. So does a form or multipart content one of whose fields or parts no style arranges
   ([values as text](../refine/text.md#a-value-no-style-arranges)), `Text.Content` set: no
   declaration of its type holds a field's pairs ([request
   shaping](../refine/requests.md#the-body)), and a part carries bytes and a content type that pairs
   of strings cannot. The golden spec's 5 multipart response contents, each a map of `bytes` or of a
   list of them, hold none (spec @bc6fad24, morphic @fa253fe19).
3. **`stream`** — the chosen content streams ([streams](streams.md)): frames are read one at a
   time, as `Stream` describes ([streaming](../operations/streaming.md)).
4. **`value`** — otherwise: the chosen content's codec decodes the body, and its reader gets `Type`,
   whatever its kind — a model, a list, a map, a union, an enum, a scalar, `any`. A paginated
   operation's `Type` is one page, read as it would be were `Page` nil. A `text/plain` content whose
   type is no leaf has no text to decode, so its `Type` is `string`, the body as it arrived, and
   `Text.Content` is set ([values as text](../refine/text.md#a-value-no-style-arranges)).

`Type` is the chosen content's type, lowered through `plan.Type.Alias` as any reference is ([the
plan](overview.md), [decorators](../refine/decorators.md)), so an anonymous `allOf` decorator around
a model returns the model. Its `Nullable` is the content's, and a nullable return takes the target's
nullable form ([optionality](../refine/models.md#optionality--nullability--presence-inv8)). An
envelope, which `plan.Policy` may name ([plan policy](policy.md#envelopes)), gives the reader a
value found inside the content instead, as [envelopes](#envelopes) says. Which codec reads a media
type is the target's: each first target reads JSON, `+json` types among it, a `text/plain` whose
type is a leaf [as a text](../refine/text.md#reading-a-text), and any other `text/*` whose type is a
string as that string, as a `text/csv` is, and a media type it has no codec for is a degrade that
reads the body as `raw`, `emitters/<target>/unsupported-media-type`. Every body of every document
takes one of the four, since the rules end in a default; [Return shapes](../operations/returns.md)
traces each through the first targets.

## Envelopes

A `value` body that one of `plan.Policy.Envelopes` matches ([plan policy](policy.md#envelopes)) is
read through it, and `Envelope` records how, marked `Inferred` as the policy says. Only a body the
client receives is matched: the response a webhook or a callback answers with is the SDK's to send,
and no envelope wraps it ([operations the API sends](../operations/inbound.md)). A matched body is
read as follows:

- **The value.** The body decodes into `Envelope.Body`, and the reader gets the member at `Value`:
  `Type` is that member's type, so `Return.Type` is the `Zone` inside `{success, errors, messages,
  result: Zone}`. `Type` is nullable where a member on the path is nullable or optional, which
  `plan.Type.RequiredProperties` decides over every declaration of it, since the body may then hold
  no value ([optionality](../refine/models.md#optionality--nullability--presence-inv8)): on the
  golden spec, 1,418 of the 2,665 enveloped bodies leave `result` optional or nullable, deletions
  among them, and an overlay that requires it is how a caller says the API always sends it. The rest
  of the envelope stays reachable through the response ([return shapes](../operations/returns.md)).
- **A page a pager walks, or a monitor, whole.** The paths the IR states into a body start at the
  whole body, so a pager reads each page as `Envelope.Body`, or as `Type` where there is no
  envelope, and finds its items where `Page.ItemPath` says. The operation's own method unwraps the
  envelope as any other's does. A poller likewise reads each body whole, its poll's as
  `LRO.PollType`, and finds the result where its `LongRunningPlan` says. Either still reads the
  flag. So an envelope records no page information: a pager's own paths reach it in the whole page,
  and on OpenAPI the compiler's pagination policy reads them off the names a page uses
  ([`pagination-policy`](../../compilers/openapi.md#pagination-policy)).
- **A failure in-band.** Where `Flag` is set, the decoder reads that member before decoding the
  body, as a discriminator's tag is read ([unions](../refine/unions.md#discriminators)), and
  compares it with `Succeeds` as [plan policy](policy.md#envelopes) says. A body whose flag holds a
  value `Succeeds` does not list is a failure whatever its status says, and decodes into the first
  of `Failures` whose flag admits the value read, or the target's untyped JSON where none does
  ([failures](../operations/errors.md#every-failure-has-one-place)). `Failures` are, in their order,
  the `Type`s of the entries of `Errors` whose body, read through `plan.Type.Alias`, is a model
  declaring the member `Flag` names with a flag that admits a failing value, one neither null nor
  listed in `Succeeds`. Such a body need not match the envelope: a failure is never unwrapped, and
  an API's failure envelope may lack the member `Value` names, as the golden spec's shared failure
  model lacks `result`. Choosing by the value read types each failure a flag tells apart, as JSend's
  `fail` and `error` are, and never tries a type whose flag admits only success, as an error body
  reusing the success envelope declares in 6 golden operations. Its errors are then read where that
  type declares them, so the envelope records no path to them. On the golden spec, 2,547 of the
  2,665 enveloped operations declare a failure whose `success` admits `false`, 170 of them several,
  86 differing in shape, of which a body takes the first; the other 118 read theirs as untyped JSON.
- **A flag that says nothing.** A flag absent or null says nothing, so the body is a success, as it
  would be with no envelope: the flag overrides what the response says only when it speaks. 62 of
  the golden spec's 2,665 enveloped bodies do not require `success`.
- **Only a success.** A failure is never unwrapped, so an entry of `Errors` has no `Envelope`, and
  a body that does not match is read as it would be with no envelope configured.

An entry of `OtherResponses` is read by the same rules as `Return`, so `MatchesReturnType` compares the types its
reader gets. One that reaches an `OtherResponse` holds the member at `Value` in `Body`, and
`RawBody` holds the envelope as it arrived.

## Headers

`Headers` are what the response declares, each whole, so its name, its type and the `Style`,
`Explode` and [`Prefix`](../../ir/responses.md#prefix-headers) it is read by reach the reader.
`Return`'s are the primary response's, and each entry of `OtherResponses` and `Errors` holds its own. A
success and a failure then read alike: the raw headers are on the value, and the declared ones typed
beside its body ([failures](../operations/errors.md), [return shapes](../operations/returns.md)).
Each header's text is read as [values as text](../refine/text.md#reading-a-text) says, and one
`Text.Props` names, whose type no style arranges, is a string holding the text as it arrived.

## Other responses

`OtherResponses` holds every entry of `Operation.Responses` but the primary, and entries that agree on
everything but `Conditions` collapse into one. A declared response is one the API said it may send,
so its status never makes it a failure: it has no `Fault`, no error class and no retry, though an
envelope's flag may report a failure in its body ([envelopes](#envelopes)). Each is read by the
rules above, and what a method does with it follows from how that reading compares with `Return`
([return shapes](../operations/returns.md)):

1. **It reads as `Return` does**: the same `Shape`, the same `Type` through `Alias`, its `Nullable`
   aside, for a `value` and the same `Element` for a `stream`. `MatchesReturnType` is set, and the method
   returns it as it returns the primary, in the nullable form where either `Type` is nullable.
2. **It has no body, beside a `Return` that has one**: a `204` or a `304` beside a `200`. The method
   has nothing to return, so the caller gets no value and no error: a return takes the target's
   nullable form ([optionality](../refine/models.md#optionality--nullability--presence-inv8)), and a
   pager or a stream ends, as an empty one does.
3. **It has a body the method cannot return**: a `202` of another type beside a `201`, or any body
   beside a `void` `Return`. It is never read frame by frame, as a failure is not, so a content
   that streams is `raw`, and it reaches the caller as the runtime's `OtherResponse`, apart from
   every failure. Nothing decodes it as `Return.Type`.

A stream method reads `Recv` in `Return`'s place, and a poller takes each response of its start as
its `LongRunningPlan` says ([long-running operations](../operations/long-running.md)).

## A body that does not decode

A method that cannot decode a body it reads, the primary's among them, has nothing to return, and
the server answered, so this is no failure either. It reaches the caller as an `OtherResponse` whose
`BodyErr` says why, so the status and the bytes survive and nothing retries a call that may have
acted. A stream frame that does not decode ends the stream the same way. A failure's body keeps its
own form ([failures](../operations/errors.md)).

## Errors

`Errors` holds every failure the operation declares: its `ErrorCase`s, then its service's
`CommonErrors`, save for an operation the API sends ([inbound](../operations/inbound.md)), then its
`Default` where the policy takes it as a failure ([plan policy](policy.md)), whose condition is the
catch-all. Entries that agree on everything but `Conditions` collapse into one. `Response` follows
the rules above with one exception: a failure is read whole, so a content that streams is `raw`.
`Type` may be of any kind, since an error body may be a union, a list or a primitive as well as a
model, and where each lands in the SDK is in [failures](../operations/errors.md).

## Which entry answers

A response takes, across the primary response, `OtherResponses` and `Errors`, the entry with the most
specific condition that holds — an exact status, then a range, then the catch-all — and the first
such entry where several tie, so a declared `202` never reaches a catch-all. A status's class bounds
a catch-all ([responses](../../ir/responses.md)): a primary `Default` holds only below 400, and the
catch-all of `Errors` for no 2xx. A 2xx no entry answers is a success the document does not list, so
it reads as `Return` does: a server that starts sending a `201` must not turn a call that worked
into a failure. Any other status no entry answers is a failure
([failures](../operations/errors.md)).
