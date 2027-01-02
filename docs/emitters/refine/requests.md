# Interface extraction & request shaping

`ExtractInterfaces` derives per-language interfaces from `Implements`, plus, where a target's caller
has no other way to replace a client in a test, client interfaces from the `OperationGroup`
structure ([Go](../targets/go/lowering.md)); a union's and a polymorphic base's interface is
`LowerUnions`' ([unions](unions.md)). `BuildRequests` turns the plan's `BindingView` into request
builders, which write each input in a path, a host label, a query, a header, a cookie, a form field
or a `text/plain` body as its value's text ([values as text](text.md)), and passes an operation's
inputs positionally or inside an options object — RequestBuilder-style constructs are
generator-side, out of the IR (prior-art §2). `OperationGroup` nesting becomes sub-clients / fluent
navigation.

The parameter shape is each target's ([plan or refine](../plan/plan-or-refine.md)), with a default
rule marked `Inferred`, which a target's options may let its owner change once the target builds a
second ([target options](../contract/options.md)). The first targets share one default: path
parameters are positional, in the order the URI template of the binding the target lowers names them
([bindings](../plan/bindings.md), `HTTPBinding.URITemplate`), a binding of another protocol having
none, never in the order `Operation.Params` holds them, which follows the source's declarations
rather than the URL; and every other input — query, header and cookie parameters and the body — is a
field of one request type for the operation, which it takes when it has any such input. A parameter
in the slot of a scheme the operation's options name is no input at all
([auth](../operations/auth.md#a-parameter-in-a-credentials-slot)). A parameter a client setting
fills ([client settings](../operations/client.md#client-settings)) is an optional field of the
request type, whatever its location, since a call may leave it to the client. Each target declares
that type its own way ([Go](../targets/go/operations.md#the-request-type),
[TypeScript](../targets/typescript/operations.md#the-request-type),
[Kotlin](../targets/kotlin/operations.md#the-request-type)). Two properties decide the rule:

1. **Only the wire may fix an order.** A path template orders its parameters and a parameter list
   does not: two required strings the spec lists the other way round would swap at every positional
   call site, and still compile.
2. **An input the spec adds is an additive change.** A new field of the request type is one on every
   target. A new positional parameter breaks every Go caller, a new parameter with a default changes
   the JVM signature ([surface verification](../surface-verification.md)), and Swift sees no default
   arguments at all.

An operation that gains its first non-path input gains the request argument, a break the surface
differ reports ([surface verification](../surface-verification.md)). A dynamic target's default may
differ — Python's keyword arguments are additive as they are — which is why the shape is
per-target rather than a plan fact.

A choice among parameters (`Operation.ParamChoices`) changes no field of the request type: each
parameter it names stays the optional field it is, since a sum in their place would break every
caller the day a document states the choice (property 2). The request type's check reads it
([constraints](constraints.md)). An emitter that does not read the field degrades to independent
optional parameters, the request type it makes without it: nothing wrong is sent for a caller
following the API's documentation, and a request setting two variants is refused by the API rather
than by the SDK.

## The body

The body is what its content's `Type` lowers to, save for a form or multipart one's fields, below,
or a string where `plan.Operation.RequestText` marks that content itself ([values as
text](text.md#a-value-no-style-arranges)), as an input `ParamBind.AsText` marks is its caller's text,
a string in a path, a host label or a header and a list of pairs of strings in a query or a cookie,
unless that content is a file (`Content.File`): then it is a byte source among the request's inputs,
as a `bytes` side a client writes is ([streaming](../operations/streaming.md)), whatever its `Type`.
`Type` holds what the source declares of the file ([payloads](../../ir/payloads.md)), which need not
be bytes, as a type array lowers to a union, so a target reads `File` first here as `raw` does for a
response ([body shapes](../plan/responses.md#body-shapes)).

**A stated length is the length sent.** An operation declaring a `Content-Length` header sends a
body of that length, and the runtime reads the body's source one byte past it before it lets the
last one go, a length of 0 included, and fails the call where the source holds more or fewer, with
the runtime's refusal naming `Content-Length`, the one refusal made with part of a request sent. A
body whose length the runtime can read off its source, bytes or a regular file among them, is sent
with it and read no further, since a server may refuse a chunked one and a file may grow while it is
sent. One that reads as 0 is read from once first, since a file of `/proc` states 0 and holds bytes,
and is sent as an empty body where that gives none. Left to the library, a body longer than stated
was answered 200 on Go with its first bytes stored alone, where its source paused at the stated
length, as a file still being written does.

**A file part carries its name and its media type.** A part whose `HasFilename` is set is given by a
value of the runtime's holding the bytes' source, a name and a media type, since a server tells
parts apart by them: seven of the golden spec's operations upload the modules of a Worker, each
named in the metadata by its file name. One its caller leaves unnamed takes the member's wire name,
and one with no media type the first `PartEncoding.ContentTypes` lists, or
`application/octet-stream` where it lists none or a range. A name holding a `"`, a `\` or a control
character, and a media type holding one of the last, fails the call unsent, as [a part's own name
does](text.md#escaping), since writers escape each their own way.

A form or multipart content whose type, read through `plan.Type.Alias` and its scalar chain, is a
model or a map holds its fields and parts in the body's place, a [free-form
object](../plan/types.md#a-free-form-object) being a map, whether or not `RequestText` names one:
the request type has a field for each member the body's shape holds and one for its catch-all, or
one for a map's entries, each declared as that shape declares it ([the declaration a shape
takes](../plan/types.md#the-declaration-a-shape-takes)), a part that field or those entries send
taking the encoding `Content.CatchAllEncoding` keys under the type holding the catch-all, its
pattern's where one matches the part's name and its `Value` where none does ([a catch-all's
parts](../../ir/payloads.md#a-catch-alls-parts)), save that each `RequestText` names, the
catch-all's where its `CatchAll` is set, is a list of pairs, each pair sent as a field or a part of
the body. Where `Payload.Required` is not true, each field is optional, none set sends no body, and
a member the shape requires left unset beside one that is set fails the call before anything is
sent. So a member the source adds is a field the request type gains, however it is arranged. Holding
the body whole until a member no style arranges appears was refused: an optional `metadata` object
added to a multipart `Upload` turned a caller's `Body: Upload{…}` into `unknown field Body in struct
literal` on Go 1.27.3 and `UpRequest(body = …)` into `no parameter with name 'body' found` on Kotlin
2.4.0, for a member the caller never sets. No declaration of the model holds the pairs: a model's
declaration is its shape's, whichever contents carry it, so a content that arranges the member, as
`application/json` does, keeps it typed, and an operation first sending the model in either content
changes no declaration the other's callers build. With `Upload` sent as multipart by one operation
and as JSON by another, the first's request type holds `metadata` as pairs and the second's body is
`Upload`. A field named as another of the request type is a collision as any is
([collisions](naming.md#collisions-and-the-names-a-generation-shipped)). Two designs lost. The
member typed as pairs in the model's own declaration gives a JSON body pairs it cannot write, and a
multipart content added later would retype a member its callers build. A declaration of the model
for each such content needs a name the shape rules do not give, since which members are text follows
the content's encoding and no shape. T-48 holds it. An emitter that does not read
`Content.CatchAllEncoding` degrades to its own rule for the parts a catch-all admits, as for a
property with no `Encoding` entry: the field restates the content type OpenAPI gives the value's
type by default and the part's `RepeatsPerArrayItem` and `HasFilename`, so a rule deriving those
from the type sends what the field says, and one that does not, sending an array value as one part
or a binary one with no file name, sends a request the API may refuse, though never one missing a
member.
