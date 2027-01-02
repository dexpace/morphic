# IR version history

Part of the [IR design](./README.md). The log a bump of [`IRVersion`](./ir-version.md) appends to.

What each generation changed in the JSON shape, and what a consumer pinned to the generation before
it sees. Changes made together in one bump are listed together under it.

## Generations

- **0.2.0** — three shape changes made together. `Extensions` became `Preserved`, with `RawConfig`
  split out. `Content.ItemEncoding` became a single encoding rather than a sentinel-keyed map. The
  diagnostic code `pass/dangling-auth-ref` became `ir/dangling-auth-ref` (the `pass` package doc
  explains the rename).
- **0.3.0** — `Preserved` was renamed `Unmodeled` on every carrier, so the JSON key `preserved`
  became `unmodeled`. A consumer pinned to 0.2.0 finds no key it recognizes and drops every
  unmodeled construct in silence.
- **0.4.0** — six shape changes made together, all of them closing a gap a consumer had to read
  around rather than adding a capability:
  - `ErrorCase` became `Response`'s sibling: `Type` was **removed**, and `Name`, `Payload` and
    `Headers` took its place. A consumer pinned to 0.3.0 finds no `type` on an error case and cannot
    reach its models at all; one that reads the new fields gets the status spelling, the headers and
    every media type, which 0.3.0 dumped into `Unmodeled` whatever their arity.
  - `Payload` gained `Required`. Body optionality stopped being an inverted `Unmodeled` sentinel
    read by absence, so a consumer that still reads `openapi:required` now finds nothing and reads
    every body as required.
  - `Parameter` gained `Provenance`, not `omitempty`, and with it `x-sunset` promotion at the
    parameter position.
  - `Deprecation` gained `RemovalDate`. `x-sunset` promotes into it rather than into
    `RemovalVersion`, so a consumer reading a removal date off the version field now finds it
    empty.
  - `Encoding` gained `Schema`, giving `contentSchema` a home at scalar positions.
  - `Constraints.ExclusiveMin` and `ExclusiveMax` changed from bool to a decimal string carrying the
    bound itself, so the two dialects' exclusive bounds no longer lose one keyword to the other. The
    JSON type of both keys changed; a consumer decoding them as booleans fails rather than degrades.
- **0.5.0** — the IR moved onto `encoding/json/v2` and absence got one spelling:
  - `Operation.Auth`, `Service.Auth` and `Server.Auth` write nil (inherit) as an absent key rather
    than `null`. An empty list, explicitly public, is still `[]`.
  - A `Value`'s bytes, list and object payloads, and a `CtorValue`'s args, are omitted when empty
    rather than written as `null`.
  - Strings use RFC 8785's minimal escaping, so `<`, `>` and `&` are written as themselves rather
    than as `\u003c`, `\u003e` and `\u0026`.
  - Decoding refuses what it used to take in silence: a member the schema does not define, a
    duplicate name, a string that is not UTF-8, and a missing or foreign `irVersion`, which is read
    before any other member.
- **0.6.0** — each kind of `Provenance` locator got its own key. `pointer` holds only an RFC 6901
  pointer; a line and column moved to `position`, and an IR pass's location in the document itself
  moved to `node`. A consumer pinned to 0.5.0 knows neither new key and reads those findings as
  unlocated.
- **0.7.0** — two additions made together:
  - `OperationGroup` gained `ID`. A group had been a name and a list of operations, so a consumer
    could key a sub-client only by its name, which two groups can share: the declared tag `default`
    and the group untagged operations fall into render from the same words. A consumer pinned to
    0.6.0 finds no `id` on a group and has nothing else to key it by.
  - `Document` gained `IDSpaces`, the namespaces its IDs live in, by kind prefix. Without it nothing
    could see an ID that lost the separator before its path in an operation, a service or a group,
    which record no pointer to agree with. A consumer pinned to 0.6.0 finds no `idSpaces` and
    cannot tell which namespaces a producer minted in.
- **0.8.0** — parameters and enum members gained an identity:
  - `Parameter` gained `ID`. A parameter had been named by its name, which one operation can repeat:
    `id` in the path and `id` in the query are two parameters. `HTTPParamBinding.Param`,
    `ParamPath.Param` and `Idempotency.TokenParam` changed from the parameter's name to its
    `ParamID`, so the three references name one parameter instead of two. A consumer pinned to 0.7.0
    finds no `id` on a parameter and reads those three as names; it cannot tell which of two
    same-named parameters a binding places on the wire. The `param` kind joined `IDSpaces`.
  - `EnumMember` gained `ID`. A member had been a name and a value, so a consumer could key it only
    by a name that two members can render alike (`a-b` and `a_b` are the same words) or by its
    position, which reordering changes. A consumer pinned to 0.7.0 finds no `id` on a member and
    has nothing else to key it by. The `e` kind joined `IDSpaces`.
- **0.9.0** — three additions, and one member that started being filled:
  - `Payload` gained `Docs`, a body's own documentation as against any one media type's. A consumer
    pinned to 0.8.0 finds no `docs` on a request body and drops its description.
  - `TagDef` gained `Parent` and `Kind`, OpenAPI 3.2's tag hierarchy and tag role, as declared. A
    consumer pinned to 0.8.0 reads every tag as top-level and of no kind.
  - The OpenAPI compiler now nests a tag's group under its declared parent's in
    `OperationGroup.Groups`, which no OpenAPI document filled before. The shape is unchanged, but a
    consumer that read only the top level misses every operation of a nested group.
- **0.10.0** — a tuple states what may follow its elements, and its bounds:
  - `Tuple` gained `Rest`, the type of every element past `Elems`, nil when none may follow. The
    OpenAPI compiler had lowered `prefixItems` alone and kept a trailing `items` verbatim under
    `Unmodeled["openapi:items-after-prefix"]`, so a tuple writing no `items`, which JSON Schema
    leaves open, read as closed, and one writing `items: false` was reported as open. That entry is
    no longer written. A consumer pinned to 0.9.0 finds no `rest` and reads every tuple as closed.
  - `Tuple` gained `Constraints`, the field `List` already had, so `minItems`, `maxItems` and
    `uniqueItems` beside `prefixItems` land in it rather than `Unmodeled`, where a consumer pinned
    to 0.9.0 looks for them.
- **0.11.0** — `HTTPBinding` gained `WebhookName`, the OpenAPI `webhooks`-map key that declared a
  webhook operation, and a webhook binding stopped writing `uriTemplate`. The key names an event,
  not an RFC 6570 template, so a `{tenant}` in it read as a variable nothing binds. A consumer
  pinned to 0.10.0 finds a webhook's name in no key it reads.
- **0.12.0** — `SourceInfo` gained `SelfURI`, the URI a document declared for itself (OpenAPI 3.2
  `$self`), which the OpenAPI compiler had dropped. A consumer pinned to 0.11.0 finds no `selfURI`
  and cannot tell what URI a document gave itself.
- **0.13.0** — changes to auth ([auth](./auth.md)) and to what a provenance position means
  ([provenance](./provenance.md)):
  - `OAuthFlow.Scopes` became a list of `{name, description}` in source order, where it was a map
    from name to description that sorted them. A consumer pinned to 0.12.0 expects an object and
    cannot decode the list.
  - `OAuthFlow` gained `TokenEndpointAuthMethods`, how a client authenticates to the token
    endpoint, and `AuthScheme` gained `Credentials`, a declared credential type. A consumer pinned
    to 0.12.0 finds neither.
  - A `Position` no longer marks a finding that has no pointer: one made on a raw node carries the
    node's `Pointer` beside its line and column. A consumer that read a position as "no pointer"
    now finds both.
- **0.14.0** — a map has one shape ([containers](./containers.md)):
  - The OpenAPI compiler lowers an object whose one member fact is its `additionalProperties` to a
    `MapT`, where it had built a `Model` with no properties and an `AdditionalProps`. A consumer
    pinned to 0.13.0 finds a node of kind `map` where it read a model.
  - `MapT.Key` became a pointer, nil for string keys as `AdditionalProps.Key` is, and `MapT` gained
    `Constraints`, the bound on how many entries an instance may carry. A consumer pinned to 0.13.0
    decodes a map with no `key` to a reference naming no type, and reads no entry bound. A nil key
    is the one spelling of a string key on either, and `irverify` rejects one naming the `string`
    primitive.
  - `additionalProperties: true` became a catch-all typed by the top type, as `{}` already was,
    where it had lowered to nothing, like an absent keyword. A consumer pinned to 0.13.0 reads a
    model writing `true` beside its properties as stating nothing about the rest.
- **0.15.0** — a union a discriminator routes is `WireTagged` ([unions](./unions.md)). The shape is
  unchanged, but the OpenAPI compiler had lowered every discriminated `oneOf` and `anyOf` with
  `wireTagged` false beside its `discriminator`, a combination the tag modes do not define. A
  consumer pinned to 0.14.0 that follows them reads each such union as untagged and ignores its tag.
  `irverify` now refuses the combination (`ir/union-discriminator-untagged`).
- **0.16.0** — usage is derived, not stored ([derived-facts](./derived-facts.md)): `TypeCommon` lost
  `Usage`, and `UsageFlags` moved to `ir/irfacts`, whose `Index.Usage` derives it. No compiler or
  pass ever wrote the member, so every document carried none, and a consumer pinned to 0.15.0 loses
  nothing it read; the version check refuses it a 0.16.0 document all the same.
- **0.17.0** — a spec split across files is one document ([identity](./identity.md),
  [provenance](./provenance.md)). The shape is unchanged, but the OpenAPI compiler lists every
  document a reference reads in `Sources`, after the source and its overlay, and lowers what each
  declares where it declares it: its `Provenance.Source` names that entry, and its IDs are in
  namespaces qualified by the document's location (`t/openapi@common.yaml/...`). It had lowered no
  schema another document holds and placed a parameter, response or other object read from one at
  the source's use site. A consumer pinned to 0.16.0 reads `Sources` as the source and its overlay
  alone.
- **0.18.0** — a reference says when its null was inferred
  ([type-graph](./type-graph.md#type-references)): `TypeRef` gained `Inferred`, naming the heuristic
  that read null in, and empty where the source declares it. The OpenAPI compiler sets it where its
  nullable-widening policy reads a null in, from `nullable: true` or beside a `$ref`, and the
  document's version does not. A consumer pinned to 0.17.0 reads every nullable reference as
  declared.
- **0.19.0** — two members, each a home for something the OpenAPI compiler had classed or dropped:
  - `Operation` gained `Default`, the response that answers every status no entry of `Responses` or
    `Errors` names ([operations](./operations.md)). The compiler had lowered OpenAPI's `default` to
    `Errors`, classing it a failure, which the document does not say: an operation whose only
    response is `default` had no success response. A consumer pinned to 0.18.0 finds no `default`
    member and no longer finds the response among the errors.
  - `Model` gained `Requires`, the members an instance must carry that no property of its own
    declares: one a `Base` or `Mixin` declares, which a composing schema makes required, or one only
    its catch-all governs ([models](./models.md#required-members)). The compiler had dropped such a
    name, reporting it only on an `allOf`, and kept a map's verbatim, so an object writing a
    catch-all and a `required` name is now a `Model` where it had been a `MapT`. A consumer pinned
    to 0.18.0 reads those members as optional.
- **0.20.0** — a member a model's composition declares more than once is addressed by one
  declaration ([models](./models.md#the-flattening)). The shape is unchanged, but a `PropID` that
  names a model's member, an encoding key in `Content.Encoding` ([payloads](./payloads.md)) or a
  discriminator's `Property`, now names the declaration that model's flattening takes. The OpenAPI
  compiler had keyed a part two composed models declare by the first it found: the body's own, then
  its `Base`, then each `Mixin` in turn. It keys the later conjunct's now, the one the flattening
  takes, so `allOf: [{$ref: A}, {$ref: B}]` keys `B`'s. A consumer pinned to 0.19.0 that finds a
  part's entry by that old lookup finds none for such a part.
- **0.21.0** — an inferred-marker list has a type of its own
  ([unmodeled](./unmodeled.md#promotion)): `Provenance.Inferred` and `TypeRef.Inferred` are
  `Inferred`, the list `JoinInferred` writes, where each was a `string`. The JSON is unchanged, but
  a member's Go type is part of the shape, and `irverify` now holds every stored list to that form
  (`ir/inferred-not-canonical`), so a list that names a heuristic twice, or holds an empty name, is
  reported where it passed. A consumer pinned to 0.20.0 reads the same bytes; the version check
  refuses it a 0.21.0 document all the same.
- **0.22.0** — servers became entities, and serialization facts kept verbatim gained homes:
  - `Server` gained `ID` and `Provenance`, and `Document.Servers` became a registry keyed by
    `ServerID` that holds the servers the source declares, whichever object declares them
    ([servers](./servers.md)). `Service.Servers` and `Channel.Servers` name servers by ID where they
    had indexed a list, and an empty one names no server where it had meant every server.
    `Operation` gained `Servers`, the servers it is sent to in place of its service's. The OpenAPI
    compiler had kept a path item's and an operation's `servers` verbatim under `Unmodeled`, left
    `Service.Servers` unset, and lowered the `/` OpenAPI supplies for a document declaring none as
    if declared. A consumer pinned to 0.21.0 cannot read the registry, and sends every operation to
    the document's servers.
  - `HTTPParamBinding` gained `AllowEmptyValue`, `PartEncoding` gained `AllowReserved`, and
    `Response`, `ErrorCase` and `PartEncoding` hold `Headers` as `[]Header`, a `Property` with
    `Style` and `Explode` beside its members, which encode flat ([responses](./responses.md)). The
    compiler had kept each verbatim under `Unmodeled` as `no_ir_home`, where a consumer pinned to
    0.21.0 that reads those entries no longer finds them.
- **0.23.0** — what these facts say changed:
  - `StreamingNone` is `""`, where it was `"none"`, the state every operation that does not stream
    already encoded by having no `streaming` member, and `irverify` holds `Streaming` to the
    declared modes (`ir/unknown-streaming-mode`)
    ([interaction-patterns](./interaction-patterns.md)). No compiler wrote `"none"`, so no compiled
    document changes; one that writes it, or a consumer comparing against it, is out of date.
  - A file body's `Content.Type` holds what its schema lowered to ([payloads](./payloads.md)). The
    OpenAPI compiler had written `bytes` over it, which left the schema on a node nothing
    referenced. `File` still says the body is a file, so a consumer pinned to 0.22.0 that reads
    `File` first is unaffected, and one that expects `Type` to be `bytes` finds a reference to the
    schema instead.
  - `Enum.ValueType` holds the primitive a declared type and format select, where every member is
    a value of it ([enums](./enums.md)): `int64` where the compiler had written `integer` and kept
    the format verbatim under `Unmodeled`, an entry such a consumer no longer finds.
  - `StreamDetail.Events` holds what one frame holds where a compiler reads a stream from a media
    type ([interaction-patterns](./interaction-patterns.md)): a list's `Elem`, where the OpenAPI
    compiler had named the list, which describes the whole body. `Content.Type` keeps the list.
  - `Union.Exclusive` is false on a union whose variants can match one instance, which the source
    did not ask to exclude ([unions](./unions.md)): a type array naming `integer` and `number` or
    repeating a type, and an enum whose entry repeats or lowers to the top type. The compiler had
    set it, leaving such a union to refuse what its schema admits.
- **0.24.0** — two shape changes made together, neither of which a document compiled today sets:
  - `Docs` gained `Refs`, the spans of `Description` that name a type, each a `DocRef`
    ([annotations](./annotations.md#references-in-prose)). They replace the `{t:TypeID}` tokens
    `Description` was documented to hold, which no compiler wrote, so `{t:` in a description is now
    text and nothing else. A consumer that scanned descriptions for tokens must read `Refs`.
  - `ErrorCase` and `OAuthFlow` gained `Inferred`, and a promotion is now recorded on the node
    keeping its extension, whichever node holds the field it fills
    ([promotion](./unmodeled.md#promotion)). Where a node with a `Provenance` holds the field, as in
    every promotion the OpenAPI compiler makes, nothing moves.

  A consumer pinned to 0.23.0 refuses the document as another generation's.
- **0.25.0** — a security requirement keeps a scheme the compiler resolved no mechanism for
  ([auth](./auth.md#unresolved-schemes)). `AuthKind` gained `unresolved`, and auth IDs the
  `unresolved` namespace ([identity](./identity.md#unresolved-schemes)), which every OpenAPI document
  declares under `idSpaces.auth`, whether or not it mints there. The OpenAPI compiler had dropped
  such a requirement, so an `Auth` left with no option read as inheriting and one left with others
  lost the option. It also read a name whose value reads as no list of strings as not written, so
  `{name: null}` read as the empty option, and such a name now holds. A `securitySchemes` entry
  yielding no mechanism had lowered to nothing, and now lowers to that kind whether or not a
  requirement names it. A consumer pinned to 0.24.0 finds those operations naming a kind it has no
  reading for, where it read them as inheriting the service's credentials.
- **0.26.0** — `MinItems`, `MaxItems` and a true `UniqueItems` written for one use of a shared
  schema land in the `Constraints` of the `Property`, `Parameter` or alias `Scalar` holding that use
  ([annotations](./annotations.md#one-structural-home-per-declaration)), where a position that
  lowers to a reference had kept them verbatim under `Unmodeled`. No key changed. A consumer pinned
  to 0.25.0 that reads those entries no longer finds them, and a consumer that reads `ir.Decorated`
  finds such an alias is no longer a decorator, since it says something of the value.
- **0.27.0** — a stability tier and a parameter's redaction gained homes, and the OpenAPI compiler
  reads more of a document's keys into fields it had:
  - `Operation` and `OperationGroup` gained `Stability`, a closed `alpha | beta | stable`, empty
    where a source states none ([operations](./operations.md#stability)), and `irverify` reports a
    tier the IR does not declare (`ir/unknown-stability`). A consumer pinned to 0.26.0 cannot decode
    a document that sets it.
  - `Parameter` gained `Secret`, the per-use redaction `Property.Secret` is, and the OpenAPI
    compiler no longer keeps a parameter's `format: password` under `Unmodeled`. A consumer pinned
    to 0.26.0 that reads `openapi:format` on a parameter no longer finds it, and a parameter that
    keeps redaction through a `$ref` now states it itself.
  - A vendor key can state `Deprecation` where no keyword does, `x-sensitive` sets `Sensitive` and
    `Secret`, and a property, header or parameter naming a `$ref` reads what the target's keys state
    ([`extension-promotion`](../compilers/openapi.md#extension-promotion)), listing the marker the
    target lists ([promotion](./unmodeled.md#promotion)). These shapes are unchanged, so to a
    consumer pinned to 0.26.0 such an operation reads as live and such a value as plain.
- **0.28.0** — `time` holds no offset, as `datetime` does beside `datetime_offset`
  ([primitives](./primitives.md#offsets)). The OpenAPI compiler had lowered `format: time`, RFC
  3339's `full-time`, to `time`, and now keeps it as a `Scalar` over `string` whose `Encoding.Name`
  is `time`, as it keeps any format it has no primitive for. `time-local` lowers to `time`, and
  `date-time-local` to `datetime`, which no compiler had written, where each had been such a
  `Scalar`. An `Enum` takes those primitives as its `ValueType` where its members fit them, and one
  declaring `format: time` keeps the format verbatim under `Unmodeled`. A consumer pinned to 0.27.0
  that reads `time` as carrying an offset finds values with none, and one reading the `time-local`
  or `date-time-local` encodings no longer finds them.
- **0.29.0** — `Content` gained `Docs`: a media type's own documentation, as against the body's
  ([payloads](./payloads.md)). The OpenAPI compiler writes there an OpenAPI 3.2 Media Type Object's
  `description`, which it had kept verbatim under `Unmodeled` as `openapi:description`, and the
  `summary` and `description` beside a content entry's `$ref` into `components/mediaTypes`, which
  it now follows. A consumer pinned to 0.28.0 refuses the document as another generation's.
- **0.30.0** — the OpenAPI compiler keeps a path item's own `summary` and `description` on each
  operation it mounts under `openapi:pathItem/summary` and `openapi:pathItem/description`, beneath
  the scope its extensions and undeclared keys already took, rather than under
  `openapi:pathItemSummary` and `openapi:pathItemDescription`
  ([`path-item-docs`](../compilers/openapi.md#path-item-docs)). No shape changed. A consumer pinned
  to 0.29.0 that reads the old keys no longer finds the path's text there. Where an operation writes
  an undeclared key of that name, it finds that key's value, which 0.29.0 let the path's text
  replace.
- **0.31.0** — no shape change; two changes to what a compiled document holds, made together:
  - An `allOf` no conjunct can make an object is no `Model`, short of the cases
    [models](./models.md#an-allof-no-object-satisfies) keeps composing: it lowers to a use of the
    conjunct that decides it, a reference to its `$ref` or the node its inline branch lowers to. The
    OpenAPI compiler had built a `Model` for every `allOf`, which asserted an object where the source
    rules one out, so a consumer pinned to 0.30.0 finds a `Scalar`, an `Enum` or a reference where
    it found a `Model`.
  - A node built at an inline `allOf` branch takes the name of the schema holding the `allOf`
    ([naming](./naming.md)), where it was named as a union's variant is, `variant_N`, so the
    symbols an emitter generates from such a hint are renamed.

  A consumer pinned to 0.30.0 refuses the document as another generation's.
- **0.32.0** — `FileInfo` and `PartEncoding` gained `Inferred`, the heuristics that read a body or a
  multipart part as a file ([payloads](./payloads.md)), held to `Filename` on a part
  (`ir/part-encoding-inferred-not-filename`). The OpenAPI compiler reads more of the specification's
  file idioms ([`file-bodies`](../compilers/openapi.md#file-bodies),
  [`multipart-encoding`](../compilers/openapi.md#multipart-encoding),
  [`item-schema`](../compilers/openapi.md#item-schema)). As declared files: a body on
  `application/octet-stream` whose schema says no more than that it is a string, or a union of such
  schemas and raw bytes; a schema declaring `format: binary` with no `type`; a multipart part, or
  each element of an array part (its `prefixItems` and the `items` after them), declaring raw bytes,
  writing no `type` from 3.1, or saying no more than that it is a string while its encoding entry
  names `application/octet-stream` alone; a union part whose every value is one of those, read off
  its variants, or each branch of its declaration, an array branch through its elements; and each
  item of a multipart sequential body read so off `itemSchema` and `itemEncoding`, with an
  `ItemEncoding` saying so where none is written. A union part with a list or tuple among its
  variants, file or not, has `Multi`. Marked
  `binary-media-type`: such a body, or such a part or item through its encoding's `contentType`, on
  a media type the compiler's binary policy names
  ([`binary-media`](../compilers/openapi.md#binary-media)). A `false` schema on
  `application/octet-stream` is no longer a file, nor is `format: binary` beside a
  `contentEncoding`. A consumer pinned to 0.31.0 refuses the document as another generation's.
- **0.33.0** — four changes to the type nodes, made together:
  - `Union` gained `Closed` and `InputOnly`. `Closed` is false for an open union, whose payload may
    hold a variant it does not list; every union the OpenAPI compiler lowers is closed, since a
    `oneOf` or `anyOf` is, unless a promoted extension opens it, as `x-extensible-enum` does under
    the default mapping on the union of literals a mixed enum lowers to. `InputOnly` marks a union
    only a request carries, as `Model.InputOnly` marks an input object. Both are always written. A
    consumer pinned to 0.32.0 refuses the document for its unknown members.
  - `Literal` gained `ValueType`, the primitive the source types its value as, so an integer and a
    number of one value, or a string and a date, are told apart where they were one `Value`, with
    the type or format kept verbatim under `Unmodeled`. Those entries are no longer written where
    the value fits what was declared, so a consumer pinned to 0.32.0 that read them finds nothing.
  - `AdditionalProps.Value` became optional: nil says no key beyond the patterns is allowed, and
    `additionalProperties: false` beside `patternProperties` lowers to it, where it had typed the
    catch-all as the top type beside a closure that forbade the same keys. A `false` `allOf` branch,
    which closes its model, takes the value too, keeping a written `additionalProperties` verbatim.
    A consumer pinned to 0.32.0 decoding the value as required fails on the missing member.
  - `ValueKind` gained `inf`, `neginf` and `nan`, the IEEE 754 non-finite numbers, each with no
    payload. No OpenAPI value is one, so no document the OpenAPI compiler writes holds them.
- **0.34.0** — three changes to the HTTP binding, made together:
  - `HTTPBinding.IsWebhook` became `Inbound`, a closed `webhook | callback`, empty for an operation
    the client sends, so a callback operation is marked the way a webhook is, where only a reverse
    lookup through its declaring operation's `Callbacks` showed it. `Callback` gained `Name`, the
    callbacks-map key. A consumer pinned to 0.33.0 refuses the document for its unknown members,
    and finds no `isWebhook` where it read one.
  - `HTTPBinding` gained `PathDocs`, a path item's own summary and description, which the OpenAPI
    compiler had kept on each operation the item mounts under `openapi:pathItem/summary` and
    `openapi:pathItem/description` (`no_ir_home`) with an info report. Those entries and that report
    are retired there; an item mounting no operation still keeps its pair on the nearest node.
  - An inbound operation's `Auth` now states only what it declares, inheriting no service, server
    or document requirement ([auth](./auth.md#inbound-operations)). No key changed for this; a
    consumer pinned to 0.33.0 reading a webhook with no `Auth` as inheriting hands it the client's
    credentials.
- **0.35.0** — no shape change; three changes to what a compiled document holds, made together, each
  reading what an `allOf` conjunct writes as the OpenAPI compiler reads it written beside the `allOf`
  ([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue),
  [`allof-refinement`](../compilers/openapi.md#allof-refinement)):
  - A `minItems`, `maxItems` or true `uniqueItems` on an inline branch lands in the `Constraints`
    one written beside the `allOf` lands in: of the `Property`, `Parameter` or alias `Scalar`
    holding a refinement's use of its principal, or of the `List` or `Tuple` the position lowers to.
    The branch had been kept whole under `Unmodeled`. A collection bound on a branch beside a type
    list lands on its `List` or `Tuple` variant.
  - An `enum` or a `const` beside an `allOf` that refines is one of its conjuncts rather than the
    one chosen among competing keywords, so the `allOf` is no longer kept whole under
    `Unmodeled`: its branches fold, a `$ref` it writes lowers, and a narrower branch is what the
    position uses. One beside an `allOf` that composes is still the one chosen, and conjuncts
    sharing no value there draw the warning a composition's do. A union variant written as such a
    value set narrowing a `$ref` takes the hint the `$ref` suggests, as the same conjunction written
    in its branches does, where it took `variant_N`, so the symbol an emitter generates from it is
    renamed.
  - The `ValueType` of the `Enum` or `Literal` a refinement lowers to reads the type and format every
    conjunct declares, where it read its own schema's alone, and a branch whose format it holds is
    no longer kept.

  A consumer pinned to 0.34.0 that read those `Unmodeled` entries no longer finds them, and refuses
  the document as another generation's.
- **0.36.0** — pagination and streaming gained the facts declared pagination and conditional
  streams state:
  - `ParamPath` became `InputPath`, whose `Param` is optional: nil roots the path in the request
    body, so a search endpoint's body cursor or page size is an input. `Pagination` gained
    `TotalPages`, counting pages where `TotalCount` counts items, and `Stop`, the closed
    `empty | no_next | short | total` conditions that end iteration, where each consumer guessed.
  - `StreamDetail` gained `Terminator`, the frame data that ends a stream and is no element (an
    SSE `data: [DONE]`), and `Condition`, the request input and value that ask for a stream an
    operation sends only when asked.
  - No compiler fills these yet. A consumer pinned to 0.35.0 refuses a document that sets one, and
    finds a body input's `param` absent where it required one.
- **0.37.0** — fields that could not say what a source left unstated, or who wrote it:
  - `ServerVariable.Default` became `*string`: nil states no default, and an empty string
    substitutes nothing, as an OpenAPI `default: ""` does. The OpenAPI compiler writes the empty
    string where it had written no key, so a consumer pinned to 0.36.0 reading the absent key as
    no default now reads `""`.
  - A property's `XMLHints` and `Encoding` override its type's field by field, a field the property
    leaves unset taking the type's, where the property's had replaced the type's whole
    ([XML hints](./constraints.md#xml-hints), [encodings](./constraints.md#encodings)). So each
    field is written only where declared: `XMLHints.Wrapped` became `*bool`, and `XMLHints` gained
    `Attribute`, a `*bool` holding what `attribute` writes, which no longer lowers into `NodeType`.
    A consumer pinned to 0.36.0 finds no `wrapped` member where it read `false`, no `nodeType`
    where `attribute: true` wrote `attribute`, and, replacing a type's hints or encoding with a
    property's whole, loses what the property left unset.
  - `Provenance` gained `WrittenBy`: an overlay's writing into the source is located at the
    source's index with the overlay as its writer, where `Source` had named the overlay at a
    position of another document. A consumer pinned to 0.36.0 reading such a pointer against the
    overlay's file reads it at the wrong place.
- **0.38.0** — no shape change: an inline branch of an `allOf` beside a `oneOf`, an `anyOf` or a
  `$dynamicRef` folds what it writes for the position into the composition, as a composing `allOf`'s
  branch does with none of them there, where the OpenAPI compiler had kept it whole under
  `Unmodeled["openapi:allOf/<n>"]`
  ([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue)). Where a union
  distributes ([models](./models.md#composition-beside-a-union)), the branch's docs, deprecation,
  examples, secrecy and XML hints go to the `Union`, what a use binds its carriers, and a value
  bound each composed variant, and a branch with nothing left to keep is kept on no variant; beside
  a union or a `$dynamicRef` kept verbatim they go to the `Model`, as in a composition with neither
  beside it. A consumer pinned to 0.37.0 that read the branch under that key no longer finds it, and
  refuses the document as another generation's.
- **0.39.0** — no shape change. The OpenAPI compiler lowers four spellings of a union it had kept
  verbatim under `Unmodeled`: one on an inline branch of a composing `allOf`, distributed across the
  rest of the composition as one beside the `allOf` is, and one on a branch of an `allOf` no object
  satisfies, read as a conjunct, where it kept the branch under `openapi:allOf/<n>`; one beside a
  model with inline branches, each conjoined by the node it lowers to at its own pointer, and one
  beside keywords its every branch already says, lowered as the union alone, where it kept the
  branches under `openapi:oneOf` or `openapi:anyOf`
  ([`union-beside-structure`](../compilers/openapi.md#union-beside-structure)). `Content.Encoding`
  on a body that is a union, as a distributed one is, keys each part by the property of the first
  variant declaring it, where its keys were defined only against a body model and `pass.Validate`
  refused them. A consumer pinned to 0.38.0 that read such a union under those keys no longer finds
  it there, and one looking such an encoding key up among the union's own members finds none.
- **0.40.0** — no shape change. The OpenAPI compiler lowers a `oneOf` or `anyOf` with a
  `discriminator` beside structure, where no branch composes the schema, as it lowers one with
  none, a union of its branches where they say the keywords beside it and a union of composed
  variants otherwise, the discriminator routing the union, where it kept the branches under
  `openapi:oneOf` or `openapi:anyOf` and the discriminator under `openapi:discriminator` beside a
  model ([`union-beside-structure`](../compilers/openapi.md#union-beside-structure)). Its
  discriminator-inference policy, on by default, reads a union's tags off the string each variant
  pins ([`discriminator-inference`](../compilers/openapi.md#discriminator-inference)): it fills the
  `Mapping` of a discriminator declaring none where OpenAPI's implicit mapping by component name
  would route a variant by a tag it rejects, and gives a union declaring none a `Discriminator` with
  `Inferred` set, the union `WireTagged`, where every variant requires a property pinned to a
  distinct string. The union's `Provenance.Inferred` names `discriminator-inference` either way. A
  consumer pinned to 0.39.0 no longer finds those keys on such a schema, reads an undeclared union
  it read as untagged as tagged, and routes a declared one by a mapping it had read as nil.
- **0.41.0** — no shape change. The OpenAPI compiler lowers a `type` listing more than one type with
  no `Discriminator` on its `object` variant, keeping the schema's `discriminator` verbatim under
  `Unmodeled["openapi:discriminator"]` on the `Union` the type array lowers to
  ([`type-arrays`](../compilers/openapi.md#type-arrays)). The variant had held it except beside a
  `oneOf` or `anyOf` kept verbatim, where a mapping, a default or a `$ref` branch moved it to the
  `Union`. Nothing can name the variant, so no type is its subtype: a mapping to a subtype of the
  schema failed validation, and a route by a subtype's component name went unread. An object variant
  that held the discriminator beside a catch-all and nothing else now lowers to a `MapT`, as that
  object alone does. A consumer pinned to 0.40.0 that read the variant's `Discriminator` no longer
  finds it there.
- **0.42.0** — no shape change. The engine's `const-unions` pass, on by default, rewrites a closed
  union whose every variant names an anonymous string `Literal`, a closed `Enum` of one string or a
  union of one value in turn, such as a `oneOf` of `const`s or an `anyOf` of one-member `enum`s, as
  the closed `Enum` of its values at the union's own ID, each member holding what its branch said of
  its value, and removes the branch types nothing else references
  ([`string-const-union`](../compilers/openapi.md#string-const-union)). A consumer pinned to 0.41.0
  that read such a position as a `Union` finds an `Enum` there, and no longer finds the types its
  variants named.
- **0.43.0** — no shape change. The OpenAPI compiler tags a subtype by its component name only where
  a discriminator routes it by name
  ([`discriminator-value`](../compilers/openapi.md#discriminator-value)): one written beside a
  `oneOf` or `anyOf` routes only what that union lists, so a schema composing a discriminated union
  that does not list it, a narrowing of the union, has no `DiscriminatorValue`, where it had carried
  its name, which the union's discriminator routes to no variant, and a union written beside such a
  schema's `allOf` distributes over it, as beside any schema no route names, where it was kept
  verbatim under `openapi:oneOf` or `openapi:anyOf`. Its discriminator-inference policy reads what a
  subtype routed by name admits for the tag
  ([`discriminator-inference`](../compilers/openapi.md#discriminator-inference)): admitting only
  strings other than its name, it carries the one it admits, or no tag where it admits several or
  none, the subtype's `Provenance.Inferred` naming `discriminator-inference` either way. A consumer
  pinned to 0.42.0 that wrote or routed such a subtype's tag by its name no longer finds the name
  there, and one that read a union kept verbatim beside such a schema finds the schema a `Union`
  instead.
- **0.44.0** — a response's links gained a typed home ([links](./responses.md#links)):
  - `Response` and `ErrorCase` gained `Links`, each an `OperationLink` naming the operation it leads
    to, the value it gives each of that operation's parameters and its body, and the server it is
    called on. A `LinkValue` is a constant, the URL, method or status of the exchange, or a value of
    the request answered or of the response, as an `InputPath` or a `PropPath`.
  - An `InputPath` with neither a parameter nor a segment is the request body whole, which
    `ir/input-path-empty` had refused; that check is gone, and `ir/input-body-absent` holds the
    path, a link's among them, to an operation that sends a body.
  - The OpenAPI compiler lowers a link it resolves whole and keeps any other verbatim under
    `openapi:links/<name>`, with an `openapi/invalid-link` or `openapi/untyped-link` finding, where it
    had kept the whole map under `openapi:links`. A consumer pinned to 0.43.0 refuses a document with
    a link, and finds no `openapi:links` entry where it read one.
- **0.45.0** — `Deprecation` gained `ReplacedBy`, what the source says to use instead, each an
  `EntityRef`: a new value naming one entity by its ID, in the field of its class
  ([replacements](./annotations.md#replacements)). The OpenAPI compiler fills it only through a
  promotion mapping naming the `deprecation.replacedBy` target, which no default does. A consumer
  pinned to 0.44.0 refuses a document whose deprecation names a replacement.
- **0.46.0** — `Header` gained `Prefix`, which makes a response's, an error's or a part's header a
  map of every field under the prefix, the empty prefix taking every field, as Smithy's
  `@httpPrefixHeaders` binds one on an output or an error ([prefix
  headers](./responses.md#prefix-headers)). `irverify` holds such a header to a map type and no
  wire name, and `irfacts.CorrelationVersion` moved to 3, keying it by its prefix. No compiler
  fills it yet. A consumer pinned to 0.45.0 refuses a document with a prefix header.
- **0.47.0** — the empty prefix of a parameter's binding got a spelling, and other fields a request
  is written by changed meaning ([HTTP binding](./http-binding.md)):
  - `HTTPParamBinding.Prefix` became a pointer, nil for a binding of one field, so the empty prefix,
    which takes every header or query parameter, as Smithy's `@httpPrefixHeaders("")` and
    `@httpQueryParams` bind one, is a prefix ([prefix bindings](./http-binding.md#prefix-bindings)).
    `irverify` holds a binding under a prefix to a `header` or `query` location, to no wire name
    and, binding a whole parameter, to a map type, and `irfacts.CorrelationVersion` moved to 4,
    keying such a parameter by its prefix. No compiler fills it yet. A consumer pinned to 0.46.0
    reads the empty prefix as no prefix.
  - A nil `HTTPBinding.PatchImplicitOptionality` states nothing, so a `PATCH` body requires what
    its schema requires; only `true` makes every member optional ([patch
    optionality](./http-binding.md#patch-optionality)). A consumer pinned to 0.46.0 relaxed every
    `PATCH` body on nil, and so let a caller leave out what the server requires.
  - A value whose `HTTPParamBinding.PathPattern` names several segments is percent-encoded in all
    but `/` and RFC 3986's unreserved characters, whatever `AllowReserved` says, and a consumer
    that cannot check a value against the pattern skips that check, never the pattern. One pinned
    to 0.46.0 sent such a value under RFC 6570's reserved expansion, or as one segment.
  - `AllowReserved`, on a parameter's binding and on a part's encoding, passes percent-encoded
    triples unescaped beside the reserved characters, as RFC 6570's reserved expansion does. A
    consumer pinned to 0.46.0 encoded a triple's `%` again.
  - `HTTPBinding.RequestContentTypes` lists the request body's media types in source order and
    states no preference among them, where it was worded as priority-ordered.
- **0.48.0** — four changes of meaning, made together, with no change of shape:
  - An inbound operation's empty `Servers` names no server where it had named its service's
    ([servers](./servers.md#inbound-operations)), as its `Auth` inherits nothing: the service's
    servers are where the API is sent requests. A consumer pinned to 0.47.0 sends a webhook or a
    callback to the API itself.
  - An `OperationGroup` may hold no operation and no group. The OpenAPI compiler's grouping by
    extension makes one for each path a `groups` list names after the first and each path an
    operation's aliases name ([`extension-groups`](../compilers/openapi.md#extension-groups)), for a
    remount to name. A consumer pinned to 0.47.0 meets a sub-client with nothing in it.
  - A callback's operation may list callbacks of its own on its binding, each lowered as its
    parent's are ([`callbacks`](../compilers/openapi.md#callbacks)), where the OpenAPI compiler had
    dropped them. A consumer pinned to 0.47.0 that walks one level of callbacks misses them.
  - The OpenAPI compiler leaves a path key's fragment out of `URITemplate`, keeping it on the binding
    as `openapi:fragment`, and sets `SharedRoute` on each path operation whose method and route
    another sends ([`path-keys`](../compilers/openapi.md#path-keys)). A consumer pinned to 0.47.0
    builds the fragment into a URL and reads no route as shared.
- **0.49.0** — no shape change. The engine's `const-unions` pass rewrites a closed union of strings
  whose variant names an anonymous branch of several values, a closed `Enum` of strings or a union of
  them, where that variant is the branch's one reference and neither says anything of all its
  values: the branch's values become members of the union's `Enum`, each holding what its own
  member held, and the branch type goes
  ([`string-const-union`](../compilers/openapi.md#string-const-union)). A model's `Discriminator`
  may route to the model itself where it is not `Abstract`, from its `Mapping` or its `Default`,
  which `pass.Validate` had refused ([discriminator](./models.md#discriminator)). A consumer pinned
  to 0.48.0 that read such a union as a `Union` finds an `Enum` there, no longer finds the branch
  type, and meets a base among the types its own discriminator routes to.
- **0.50.0** — no shape change. A union's `Discriminator.Mapping` that holds an entry its source
  writes holds, beside those entries, the route the source implies to each variant it declares none
  for ([models](./models.md#discriminator)): the OpenAPI compiler writes into it the name of the
  component that variant's branch names, and writes the routes out too where a variant's type is an
  alias for a keyword beside its `$ref`, as it did for a variant composed over its branch
  ([`discriminator`](../compilers/openapi.md#discriminator)). Its discriminator-inference policy
  reads what a variant or a subtype admits as a set of strings
  ([`discriminator-inference`](../compilers/openapi.md#discriminator-inference)): a variant pinning
  its tag to several strings no other variant admits maps each to it, in a declared discriminator's
  `Mapping` and in an inferred one; a tag written as a union of string values bounds them as an
  `enum` does; and what a schema composes as a union, its variants read as objects in turn, combines
  with what it declares. A consumer pinned to 0.49.0 that routed a variant a mapping left out by its
  type's name finds the route in the `Mapping`, reads unions it read as untagged, or as routed by
  component names, as routed by the strings their variants pin, and finds no `DiscriminatorValue` on
  a subtype whose composed union rules its name out.
- **0.51.0** — no shape changed: four OpenAPI policies, each on by default and switched off by its
  option, fill facts a document implies by its names and messages, each node they fill marked in its
  `Provenance.Inferred`. An operation sent by `POST`, `PUT`, `PATCH` or `DELETE` takes its one
  header parameter `Idempotency-Key` as its `Idempotency` token
  ([`idempotency-inference`](../compilers/openapi.md#idempotency-inference)); a parameter, a header
  or a member whose name ends in a credential's and whose value is text or bytes is `Secret`
  ([`secret-inference`](../compilers/openapi.md#secret-inference)); a deprecation's message naming a
  declared route or a sibling in code fills `ReplacedBy`
  ([`replacement-inference`](../compilers/openapi.md#replacement-inference)); and a `date-time`
  response header whose field an RFC defines as an HTTP-date takes `Encoding` `http-date`
  ([`http-date-inference`](../compilers/openapi.md#http-date-inference)). A consumer pinned to
  0.50.0 refuses a document from this generation, whose idempotency, redaction, replacements and
  header texts it would read as no OpenAPI document wrote them.
- **0.52.0** — `Content` gained `Stream`, a `ContentStream` marking a body that is a sequence of
  frames rather than one document, its `Inferred` naming the heuristics that read it as one
  ([payloads](./payloads.md#a-content-that-streams)). Every content that streams sets it, in a
  request, a response, an error or the default, one declaring an `Item` among them, so a response
  offering `application/json` beside `text/event-stream` says which of the two streams. The OpenAPI
  compiler sets it for a 3.2 `itemSchema` and for a media type its streaming policy names, the
  latter marked `streaming-media-type`. `irverify` holds a content declaring an `Item` to a `Stream`
  (`ir/content-item-without-stream`), and a streaming content of a request or a success response to
  its side's `StreamDetail` (`ir/content-stream-without-detail`). A consumer pinned to 0.51.0
  refuses a document with a streaming content.
- **0.53.0** — four changes of meaning, the shape kept:
  - A `null` is no `Enum` member, no variant of the `Union` an enumeration lowers to and no
    `Literal`'s value, but its reference's `Nullable` bit, so an enumeration of `null` alone and a
    constant of `null` are each a closed `Enum` with no member behind a nullable reference
    ([enums](./enums.md#the-empty-enum), [containers](./containers.md#literals)). The OpenAPI
    compiler had lowered a `null` beside members of several kinds to a `null` `Literal` variant as
    well as a nullable reference, `null` alone to a union of that one variant, and `const: null` to
    a `null` `Literal`. A consumer pinned to 0.52.0 finds no `null` variant or `Literal` where it
    read one.
  - An `Enum`'s `ValueType` is a primitive every member is a value of. The OpenAPI compiler had
    taken a declared `type` the members are not values of, a `type: integer` over strings among
    them; it now takes the members' primitive and keeps the type verbatim.
  - A number's format on a string, `type: string, format: int64` among them, is a `Scalar` over the
    number whose `Encoding` is named `string`, a number written as the text of its value, with a
    `string` `WireType`, as `bytes` under `base64` is ([encodings](./constraints.md#encodings)), and
    its `Constraints`, which speak of the number ([constraints](./constraints.md#constraints)), hold
    none of the bounds written beside it, which bound its text or no string instance and are kept
    verbatim. It had been a `Scalar` over `string` whose encoding named the format, holding those
    bounds. A consumer pinned to 0.52.0 reads such a value's base as the number where it read a
    string.
  - Over a `string`, a `WireType` of `string` marks text the encoding is applied to, and none marks
    text already encoded. No compiler writes the first yet.
- **0.54.0** — names an emitter renders moved, and one lowering changed, at an unmoved shape:
  - The [word grammar](./naming.md#the-word-grammar) separates on a letter or mark that is a
    `Default_Ignorable_Code_Point`, a variation selector or the Hangul filler U+3164 among them, as
    on the format characters in that property, so a name of only such characters has no
    `Canonical`, and `irverify` refuses one in a canonical or a hint. A consumer pinned to 0.53.0
    meets `Canonical` and `Hint` it would have carried such a character in without it.
  - The OpenAPI compiler names an anonymous schema that writes a `title`, a union branch's variant
    included, by the title's words, where its position, its owner or the `$ref` beside it named it,
    under a policy `title-names=false` turns off ([`naming`](../compilers/openapi.md#naming)); names the items of a `components/mediaTypes` entry
    keyed `""` from the minted name rather than the pointer; and names a schema under a header of an
    Encoding Object another nests by the header's key.
  - The OpenAPI compiler compares a header parameter's name in any case
    ([`parameters`](../compilers/openapi.md#parameters)), so an operation's `x-trace` overrides
    its path item's `X-Trace`, and one list writing both reports the second as a repeat, each kept
    under the ID its spelling gives it.
- **0.55.0** — no shape change. The OpenAPI compiler writes a count, `minLength`, `maxLength`,
  `minItems`, `maxItems`, `minProperties` or `maxProperties`, past what a 64-bit integer holds to
  no `Constraints` field, where it wrote `0` or a number the source does not state, and keeps it
  verbatim under `openapi:<keyword>` (`degraded_lowering`) on the node or carrier the position owns
  ([`constraints`](../compilers/openapi.md#constraints)); a count literal that is no non-negative
  integer, which the load phase refuses, lands in no field either. An inline `allOf` branch whose
  bound keyword states no value, a 3.0 `exclusiveMinimum` with no bound beside it, one of `false` or
  one the load phase refuses, parts no other branch, so it folds where nothing else parts it
  ([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue)), what it keeps landing
  under its keyword rather than under `openapi:allOf/<n>`. A field several `allOf` conjuncts
  declare ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)) now
  holds two enums' shared values of the narrower value type, where it took the first enum of
  different value types, and holds what an alias of an enum, a `const`, a `Scalar`, a list, a map or
  a tuple intersects with the node it names, where it took the first; an alias adding only null to a
  type beside it gives that type. A consumer pinned to 0.54.0 that read such a count's field finds
  none there, one reading such a branch under `openapi:allOf/<n>` finds its keywords at the position
  instead, and one reading such a field may find a node minted for it.
- **0.56.0** — three changes of meaning, the shape kept:
  - A schema admitting `null` and nothing else is a closed `Enum` with no member behind a nullable
    reference, whatever spells it ([enums](./enums.md#the-empty-enum)). The OpenAPI compiler had
    lowered a `type` naming `null` alone to the `any` primitive behind a nullable reference, which
    also admits every other value, or to a `Model` where `properties` was written beside it, and a
    `oneOf` or `anyOf` of nothing but such branches to an alias over that `any`. A consumer pinned
    to 0.55.0 finds an `Enum` with no member where it read nullable `any` or an alias of it.
  - A union branch admitting `null` alone, written in place, is the union's `null` in every
    spelling, carried by the reference to the union rather than by a variant
    ([type-graph](./type-graph.md#type-references)). The OpenAPI compiler had lifted only a branch
    of `type: "null"`, and kept an `enum` of `null` alone or a `const: null` as a variant naming an
    `Enum` with no member, so a union of one such branch and one other is now a nullable reference
    to the other, and a union of more has one variant fewer, while one written beside a structural
    body is kept verbatim beside it, as one holding a `type: "null"` branch already was. A consumer
    pinned to 0.55.0 finds no variant where it read one admitting `null` alone. The reverse holds
    too: a `type: "null"` branch writing a `$ref`, a `$dynamicRef`, an `allOf`, a union, or an
    `enum` or a `const` of other than `null` alone is a variant where the compiler had lifted it
    and dropped what it wrote beside its type, so such a consumer also finds a variant where it
    read none.
  - Such a branch writing more than its `null`, a `description` among it, is kept whole under the
    new key `openapi:oneOf/<index>` or `openapi:anyOf/<index>`, reason `no_ir_home`, where the
    compiler had dropped what a lifted `type: "null"` branch wrote beside its type.
- **0.57.0** — no shape change. In the OpenAPI compiler, a `oneOf` or `anyOf` beside an `allOf` is
  one of its conjuncts ([`allof-refinement`](../compilers/openapi.md#allof-refinement)), so an
  `allOf` no conjunct makes an object refines with a union beside it, where it composed a `Model` or
  a union of `Model`s. A union on an `allOf` branch lowers with the discriminator written on the
  branch or beside the `allOf`, and below a discriminated base at a position no route names, where it
  was kept whole under `openapi:allOf/<n>`. A subtype a discriminator routes to composes a union
  written beside or on its `allOf` as a `Mixin` naming a `Union` minted for it, whose hint the
  compiler composes ([models](./models.md#composition-beside-a-union)), where the union was kept
  under `openapi:oneOf`, `openapi:anyOf` or `openapi:allOf/<n>`. A `$ref` entry to a schema composing
  a discriminated one at any depth is the `Base`
  ([`allof-classification`](../compilers/openapi.md#allof-classification)), and so is a type a field
  is redeclared as that holds a declared discriminator on a `Model` or a `Union`, or composes one
  ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)). A consumer
  pinned to 0.56.0 finds those keys gone at those positions, a refined node, a `Union` or a `Mixin` where it
  read a `Model` keeping them, and a `Base` where it read a `Mixin`.
- **0.58.0** — the shape is unchanged, and the OpenAPI compiler lowers three registered formats as it
  lowers `format: byte`: to a `Scalar` over the primitive the value is, whose `Encoding` names the
  text it is written in as the [IR](./constraints.md#encodings) does. `http-date` is a
  `datetime_offset` under `http-date`, `unixtime` a `datetime_offset` under `unixTimestamp`, a name
  no compiler wrote before, with the JSON type it is written on as `WireType`, and `base64url` is
  `bytes` under `base64url` with a `string` `WireType`. So the secret policy, which reads a
  credential's name on text or bytes, no longer marks a use declared `http-date`, or `unixtime` on a
  string, `Secret`. A consumer pinned to 0.57.0 refuses the document; read regardless, it would find
  an instant or bytes where it read text or a number, and `unixTimestamp` where it read `unixtime`.
- **0.59.0** — what the OpenAPI compiler writes for `unevaluatedProperties` and `unevaluatedItems`
  changed, the shape unchanged
  ([`additional-properties`](../compilers/openapi.md#additional-properties),
  [`validation-only`](../compilers/openapi.md#validation-only),
  [`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue)):
  - `Model.Additional` is `closed_after_composition` only where no `additionalProperties` is written
    beside the `unevaluatedProperties: false`, which would leave it saying nothing. Beside one the
    model is `closed` for `false`, and otherwise open with its catch-all, so
    `{type: object, additionalProperties: {…}, unevaluatedProperties: false}` is a `MapT`. A
    consumer pinned to 0.58.0 read such a model as closed.
  - A catch-all beside `closed_after_composition` holds its patterns and no `Value`, where it held
    the top type: a key no pattern matches is allowed only where composition evaluates it.
  - `openapi:unevaluated` holds an `unevaluatedProperties: false` wherever no model holds it as its
    closure, where it was dropped, and holds a keyword that says nothing together with the
    `additionalProperties`, `items` or `additionalItems` beside it that leaves it saying nothing. A
    consumer pinned to 0.58.0 applying the entry read every keyword in it as live.
  - Neither keyword an inline `allOf` branch writes folds into the position's `openapi:unevaluated`
    any more: the branch is kept whole under `openapi:allOf/<n>`, as a branch writing
    `unevaluatedProperties: false` already was. At the position the keyword exempted what the other
    conjuncts evaluate, where on its branch it exempts only what the branch evaluates. A consumer
    pinned to 0.58.0 finds the keyword at the position.
- **0.60.0** — no shape changed; what the OpenAPI compiler writes did:
  - A `deprecated`, `readOnly` or `writeOnly` written `false` withdraws no `true` another schema of
    a use states, as JSON Schema reads the three, so `deprecated: false` beside a `$ref` to a
    deprecated target leaves the use's `Deprecation` set
    ([what a reference carries down](./annotations.md#what-a-reference-carries-down)). A consumer
    pinned to 0.59.0 that read such a use as live finds it deprecated, and a `readOnly` or
    `writeOnly` it read as withdrawn in force. An `allOf` branch writing one `false` beside
    another's `true` no longer disagrees with it, so both fold where both were kept verbatim.
  - `Operation.Pagination` is filled from the extensions the promotion policy maps, by default those
    of two conventions ([`extension-pagination`](../compilers/openapi.md#extension-pagination)),
    with `Pagination.Inferred` set and each node whose key it read marked `extension-promotion`;
    `Server.Name` is filled from a key on a server the document names in no other way; and
    `HTTPParamBinding.AllowReserved` and `OAuthFlow.TokenEndpointAuthMethods` are filled where a
    mapping names a key for them. A consumer pinned to 0.59.0 finds a pagination, a name or a field
    where none was written.
  - A decorator over a target a keyword or a key deprecates holds the `Deprecation` its own keys'
    members state, which they were kept beside in silence.
  - The default mapping reads only the word `deprecated` of `x-stability` and
    `x-fern-availability` as a deprecation, so a boolean on either deprecates nothing.
- **0.61.0** — the OpenAPI compiler fills `Operation.Pagination` where the document speaks of none,
  and with it `PageStop` `no_next`, which it had never set: its pagination-inference policy reads a
  walk off the names an operation's query parameters and success responses use
  ([`pagination-policy`](../compilers/openapi.md#pagination-policy)), each such `Pagination` marked
  `Inferred` and its operation's `Provenance.Inferred` naming `pagination-inference`. An operation
  whose extensions speak of a pagination gets none from it
  ([`extension-pagination`](../compilers/openapi.md#extension-pagination)). The shape is 0.60.0's. A
  consumer pinned to 0.60.0 met a `Pagination` only where an extension stated one, and now meets one
  on each operation the policy settles, which it reads as declared unless it reads `Inferred`.
- **0.62.0** — no shape change. The OpenAPI compiler writes a value bound to `Constraints` only
  where a type the schema declares takes it, as JSON Schema applies each to instances of one kind:
  `minimum`, `maximum`, their exclusive forms and `multipleOf` beside `integer` or `number`,
  `minLength`, `maxLength` and `pattern` beside `string`, and `minProperties` and `maxProperties`
  beside `object` ([`constraints`](../compilers/openapi.md#constraints)). One beside another type
  is kept verbatim under `openapi:<keyword>` (`degraded_lowering`), on an alias hoisted where the
  position lowered to a shared primitive, which then holds the docs its property held, and the
  content vocabulary beside a type other than `string` is held by no `Encoding`
  ([`content-vocabulary`](../compilers/openapi.md#content-vocabulary)). A type array's scalar
  variant holding a bound, an encoding or the content vocabulary is a `Scalar` at
  `<pointer>/type/<index>`, each bound and a format the table pairs with one listed type land on
  the variant whose type takes them, and the property or parameter carrying the union holds no
  bound ([`type-arrays`](../compilers/openapi.md#type-arrays)); a bound on an `allOf` branch beside
  the type list folds onto that variant, and one on a branch declaring a type it does not apply to
  stays with that branch ([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue)).
  A consumer pinned to 0.61.0 that read a numeric bound on a string, a bound on the carrier of a
  type array, or a variant's encoding taken from a format another listed type pairs with finds it
  under `openapi:<keyword>`, on the variant it applies to, or not at all.
- **0.63.0** — A change of meaning, the shape unmoved. `PartEncoding.ContentTypes` holds the content
  type the source format gives a part, or an item of a multipart stream, that names none of its own,
  so a part an emitter could only guess at states one: the OpenAPI compiler lowers the Encoding
  Object's defaults ([payloads](./payloads.md)). `Filename` is no longer set on a part of a
  url-encoded body or on base64 text. `Content.Encoding` keys a part only a union's branch declares,
  through the unions nested in a variant, under each variant declaring it, each entry as that
  variant declares the part, where one variant's declaration took them all, and those of each shape
  a model narrowing a union takes; and a multipart stream with an `itemSchema` always has an
  `ItemEncoding`. Every entry of an encoding under a media type that is neither multipart nor form,
  and the entry of a part the body's type holds no property for, is kept whole under
  `openapi:encoding/<key>`, as an entry keying no part already was. `PartEncoding.Style` is set
  wherever a part's value is arranged as a query parameter's is, `form` where only `explode` or
  `allowReserved` is written, so `ContentTypes` is not read beside it; and no `Style`, `Explode`,
  `AllowReserved` or `Headers` is lowered from a field the source format gives no effect under the
  part's media type, which is kept verbatim instead, as an `itemEncoding` under a media type that is
  not multipart now is, whole, where it lowered to an `ItemEncoding`. A consumer pinned to 0.62.0
  refuses the document.
- **0.64.0** — no shape change. The OpenAPI compiler expands a `$dynamicRef` to an anchor at any
  position of its schema resource, and JSON Schema 2019-09's `$recursiveRef` to the root of the
  resource it is written in ([`dynamic-ref`](../compilers/openapi.md#dynamic-ref)): such a
  reference's `TypeRef` names the type at that position where it named a node keeping
  `openapi:$dynamicRef`, or, for `$recursiveRef`, `openapi:$recursiveRef` under `out_of_scope`; one
  it cannot expand keeps `openapi:$recursiveRef` under `degraded_lowering`, and
  `openapi:$recursiveAnchor` is no longer kept in a 2019-09 schema. A body schema writing `$schema`
  or `$vocabulary` is a file where it was not ([`file-bodies`](../compilers/openapi.md#file-bodies)).
  A `prefixItems` beside a JSON Schema draft's `items` list is kept under `openapi:prefixItems`,
  where it was dropped ([`tuples`](../compilers/openapi.md#tuples)). A consumer pinned to 0.63.0
  reads such a reference as the top type and such a body as a model.
- **0.65.0** — no shape change. The OpenAPI compiler lowers a parameter's `explode` as declared
  ([`parameters`](../compilers/openapi.md#parameters)): an `HTTPParamBinding.Explode` is nil where
  the parameter writes none, where it had held its style's default, true under `form` and `cookie`
  and false under any other. `Style` still holds the location's default where none is written. A
  consumer pinned to 0.64.0 that read `Explode` as always present no longer finds the key on such a
  binding, and must read its absence as the style's default, as it already does for a response
  header's. Read as false, the absence sends a `form` parameter unexploded.
- **0.66.0** — no shape change. The OpenAPI compiler reads a bound written beside a schema that
  names another, through a `$ref`, an `allOf` entry, a `oneOf` or `anyOf`, or an expanded dynamic
  reference, by the types the position admits, its own and those of every schema it names
  ([`constraints`](../compilers/openapi.md#constraints)). A value or collection bound none of them
  takes, a `minLength` beside a reference to an array say, no longer lands in the `Constraints` of
  the alias, carrier, composition or variant holding it, and is kept verbatim under
  `openapi:<keyword>` (`degraded_lowering`) instead. No bound that was kept becomes typed. A
  consumer pinned to 0.65.0 that read such a bound as constraining the reference applied it to
  values of a kind it never bounds, and finds it now only under `Unmodeled`.
- **0.67.0** — `Example.Input` is a `ScenarioInput`: each parameter's value under its `ParamID` in
  `params`, and the request body's in `body`, where it was one `Value` of no stated shape; a `body`
  beside a parameter bound into the body states part of it twice and no longer verifies
  ([annotations](./annotations.md#docs-deprecation-examples)). A channel's ID opens with `chan/`
  and a message's with `msg/`, and `Document.IDSpaces` may key both; a document minting either
  without the prefix no longer verifies ([IDs](./identity.md#the-id-grammar)). No shape moves
  for these: `irverify` now refuses an undeclared `AdditionalMode`, `HTTPLocation`,
  `IdempotencyKind`, `MsgDirection`, `PageStrategy`, `PresenceKind` or `Severity`, a version label
  `Document.Versions` lists blank or twice, or that an `Availability` writes and it does not
  declare, an `Added` and `Removed` that do not alternate
  ([availability](./availability.md#version-labels)), a primitive credited to a source, an enum
  member whose kind its `ValueType` does not admit ([enums](./enums.md#member-values)), and an
  example filling the arm its carrier does not take, or ending in both an output and an error
  ([annotations](./annotations.md#docs-deprecation-examples)). No compiler in this repository
  wrote any of them, and none writes `Input` or mints either ID, so a document it compiled changes
  only its stamp. A consumer pinned to the prior version refuses the document.
- **0.68.0** — `Pagination.HasMore`, the page's flag saying another page follows, and the stop
  `no_more`, ending a walk at a page whose flag is false, null or absent
  ([pagination](./interaction-patterns.md#pagination)); `no_more` with no `HasMore` is
  `ir/page-stop-without-flag`. The OpenAPI compiler fills them from a promotion target
  `pagination.hasMore` and from a cursor walk's page stating one flag, and writes for the first time
  a walk whose inputs are members of the request body or of an object query parameter, `NextLink`
  and `PrevLink` beside a walk an input continues, a header `NextCursor`, and the strategies
  `next_link` and `link_header` where no input continues a page
  ([`pagination-policy`](../compilers/openapi.md#pagination-policy)). `Parameter.Encoding`, a
  parameter's own encoding, overriding its type's field by field as `Property.Encoding` does
  ([encodings](./constraints.md#encodings)); the OpenAPI compiler writes `http-date` there on a
  header parameter its HTTP-date reading applies to
  ([`http-date-inference`](../compilers/openapi.md#http-date-inference)). `Content.Inferred`, the
  heuristics that filled a field from a key the content keeps, the marker a promotion from a content
  records ([promotion](./unmodeled.md#promotion)); the OpenAPI compiler writes for the first time a
  response stream's `Terminator` and `Condition`, from the promotion targets `stream.terminator` and
  `stream.condition` ([`streaming-media`](../compilers/openapi.md#streaming-media)).
  `Operation.ParamChoices`, with `ParamChoice` and `ParamVariant`, the choices a source states among
  parameters it declares one by one, the parameter list untouched
  ([choices among parameters](./operations.md#choices-among-parameters));
  `ir/param-choice-single`, `ir/param-variant-empty` and `ir/param-choice-name-duplicate` are new
  verifier codes. Three markers are renamed, as each inference's marker is `<fact>-inference`:
  `streaming-media-type` is `streaming-inference`, `binary-media-type` is `binary-inference` and
  `nullable-widening` is `nullable-inference`. `TagDef.Unmodeled`, the keys a tag object writes, and
  `OperationGroup.Inferred`, the marker a promotion from a key the group keeps records
  ([carriers](./unmodeled.md#carriers), [promotion](./unmodeled.md#promotion)). What a parameter's or a
  header's schema writes is keyed beneath the schema's scope, `openapi:schema/<key>`, or
  `openapi:content/<mt>/schema/<key>` under a chosen content entry, where it was unscoped beside the
  object's own keys ([keys](./unmodeled.md#keys)). What a Reference Object writes beside its `$ref`,
  dropped before, is kept on the node its use lowers to under `openapi:reference/<i>/<key>`; the
  `summary` and `description` a content entry's chain writes, kept under
  `openapi:content/<mt>/summary` and `…/description` as the nearest position's, move to
  `openapi:content/<mt>/reference/<i>/…`, every position's. An entry another entry of its carrier
  holds whole, by provenance and value, is no longer kept a second time: `openapi:xml/<x-k>` beside a
  whole `xml`, a `readOnly` read out of an `allOf` branch kept whole, and
  `openapi:discriminator/<x-k>` beside a whole `openapi:discriminator`, bar a key the promotion
  policy reads, which stays where a promotion finds it. A tag's keys, kept on the
  Document under `openapi:tags/<i>/` and `openapi:tags/<i>/externalDocs/`, move to its `TagDef`,
  unscoped and under `openapi:externalDocs/`, and the group a tag forms keeps its vendor extensions
  and the tier they state. `Content.CatchAllEncoding`, with `CatchAllParts`, the encoding of the
  parts a form body's catch-all admits, keyed by the map or model holding it
  ([payloads](./payloads.md#a-catch-alls-parts)), which the OpenAPI compiler fills
  ([`multipart-encoding`](../compilers/openapi.md#multipart-encoding));
  `ir/catch-all-encoding-empty` is a new verifier code and `ir/encoding-key-unknown-catch-all` a new
  `pass.Validate` error. An examples entry keyed by the empty string, which lowers unnamed, keeps
  the key on its `Example` under `openapi:examples/key`, and a parameter serialized through its content
  states no `HTTPParamBinding.Style` it does not write, where it took its location's default
  ([HTTP binding](./http-binding.md)). A use of a schema reads each hop of its `$ref` chain, nearest
  first, an alias's annotations and `default` among them, where it read the chain's end alone, and a
  carrier takes no `default` where the nearest is one no `Value` holds
  ([`ref-use-site`](../compilers/openapi.md#ref-use-site)). A parameter or a header takes a
  redaction or a deprecation an object it carries states, and the tier, `allowReserved` or pagination
  mark the nearest of them states, its own first; an operation takes its path item's tier where it
  states none, and a pagination key it writes `true` reads its path item's walk before the
  document root's ([promotion](./unmodeled.md#promotion)). A value writing a key twice is read at the
  copy the model reads, where it was refused, and an encoding entry naming no property, a file
  body's or one under a media type that is neither multipart nor form, is kept `out_of_scope`, where
  it was `no_ir_home`. The fields beside a path item's `$ref`
  lower wherever the bindings land it, and each position a schema `$ref` lands on, none in a loop of
  them, lowers to a node. A 3.2 security requirement key naming no component is read as a
  reference: a Security Scheme Object it lands on outside the source's `securitySchemes` lowers under
  its own position's ID in its document's space, which `idSpaces.auth` declares for every document a
  compile reads, used or not, and a key landing on none mints one unresolved scheme per document
  writing it, another document's qualifier in its ID ([identity](./identity.md#unresolved-schemes)). A consumer pinned to 0.67.0 refuses the document;
  one reading `Stop` with no arm for `no_more` would not end such a walk, and one matching a marker
  by its old name no longer finds it.
- **0.69.0** — `Union.Constraints`, the bounds a source writes beside a union, each bounding a value
  of the kind it applies to whichever variant holds it
  ([unions](./unions.md#bounds-beside-a-union)); `pass.Validate` judges them kind by kind under
  `pass/bounds-admit-no-value`. The OpenAPI compiler fills it from a value bound written beside a
  `oneOf` or an `anyOf` lowering to a `Union` of its branches, or on an `allOf` branch folding
  there, which it kept under `openapi:<keyword>` (`degraded_lowering`) with an info while a property
  or parameter carrying the union held it too. A union of string `const`s holding a bound is no
  longer made an `Enum` by the `const-unions` pass, since an `Enum` has no field for it
  ([`string-const-union`](../compilers/openapi.md#string-const-union)). A property or parameter
  whose schema lowers to an `Enum`, a `Literal` or a number written as text no longer holds or keeps
  the bounds written beside it, which that node keeps verbatim
  ([`constraints`](../compilers/openapi.md#constraints)). Every declaration of a member a model's
  composition decides more than once, its own and those its `allOf` entries bring, is folded in
  the order the source writes them
  ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)). A tie goes to
  the later declaration, as the flattening's override does, where the fold of two inline
  declarations took the first, and so does each detail and bound two declarations give differently.
  A member an entry brings a declaration of is the model's own property, which the flattening takes:
  one it declares itself keeps that declaration's identity, and one only entries declare, or whose
  declaration another model holds too, takes one in the `composed` namespace; a name it carries as
  `Required` leaves `Model.Requires`, a discriminator naming the model's own declaration, or by its
  name a member only entries declare, names it by `Property`, and a report on an entry's declaration
  names it in `Provenance.Node`. The fold relates a type to an untagged union holding no bounds of
  its own through its variants. A consumer pinned to 0.68.0 refuses the document; one reading such a
  carrier finds the bound on its node, one reading such a member took the declaration the flattening
  reached last, one reading such a discriminator found it by `PropertyName`, and one reading a tie
  between two inline declarations took the first's.
- **0.70.0** — no change of shape. The OpenAPI compiler changes where a bound lives, what an
  `allOf`, a `$ref` with keywords beside it and a union beside a body lower to, and the keys it
  keeps under `Unmodeled`; a consumer pinned to 0.69.0 refuses the document. By what a consumer
  reads:
  - **The kind of an `allOf`** ([`allof-refinement`](../compilers/openapi.md#allof-refinement)). An
    `allOf` is a `Model` where the kinds its position lowers to are an object alone, null aside. It
    stays one where the read of what its conjuncts admit is cut short, at 256 schemas or 4,096
    `enum` members, and where those kinds share none, so `{allOf: [{type: string}, {type:
    integer}]}` is still an empty `Model`, with a warning. Anywhere else it is one use of the
    conjunct that decides it, where a keyword only a `Model` holds, or a `$ref` where an object may
    be, made it a `Model`: `{allOf: [{type: string}], properties: …}` is a string keeping the
    `properties` with an info, and a component that becomes a use is an alias. A declared kind
    decides before a `$ref` whose target admits every kind, and a `$ref` the kind-inference policy
    reads as kinds leaving out a declared one is kept: `{allOf: [{$ref: P}, {type: string}]}` over
    `P: {properties: …}` is a string. A `$dynamicRef` on an entry, which no position expands, admits
    every kind, where it was read as what it names.
  - **Value sets in an `allOf`.** A conjunct's value set lying within the rest is lowered before a
    composition, over an object too: `{allOf: [{$ref: Obj}, {enum: [{a: x}]}]}` is the `Union` of
    its `Literal`s keeping the `$ref`, where it was a `Model` over `Obj`. One its own keywords leave
    no value, a `const` outside its `type` say, lowers as
    [`competing-keywords`](../compilers/openapi.md#competing-keywords) chooses, keeping the `$ref`
    and the rest, each reported apart. Value sets sharing no member, whose kinds share one that is
    not an object alone, compose nothing: the keywords beside the `allOf` decide, else the top type
    keeps each entry, and a warning names each set by its member count, where an empty `Model` went
    unreported.
  - **An `allOf` choosing no entry**, with no keyword beside it naming a kind, is the primitive its
    entries admit together, or the `Union` of several where they are strings, numbers or booleans,
    of value sets the kinds of the members every set holds, and the top type keeping each entry
    where they admit an object or an array. It was a use of the entry written first, keeping the
    others, or an empty `Model`.
  - **Which conjunct decides** no longer follows the order written: a `oneOf` goes before an
    `anyOf`, a union before words admitting as much, and among conjuncts admitting alike the least
    text, so an `Enum`'s member order can follow; among `$ref`s none of which is an object, the one
    within more conjuncts is the use, then the least reference text, the others kept. Two unions of
    one keyword, or two conjuncts neither within the other, choose none, and a schema written twice
    is one conjunct. Each tie went to the first written.
  - **A `$ref` with keywords beside it** is one conjunction, lowered as the `allOf` of the two
    ([`ref-use-site`](../compilers/openapi.md#ref-use-site),
    [`allof-beside-ref`](../compilers/openapi.md#allof-beside-ref)). A use of an object saying more
    than its `$ref`, a description, a title, a bound or an extension, is an anonymous `Model` over
    the target holding it, where the carrier named the target and held or kept the rest; a value
    set, a union or a bound beside a `$ref` lowers as beside an `allOf` of it. At OpenAPI 3.0, a
    `type` beside a `$ref`, which `openapi/later-version-construct` says is applied, is now applied.
    On an `allOf` entry, the keywords beside its `$ref` are a conjunct of their own, hoisting no
    node at the entry. An `allOf` of one `$ref` saying nothing else, a `true` entry aside, is the
    reference and hoists no node, its carrier reading the target's docs as under a bare `$ref`,
    where it hoisted an anonymous `Model` over an object and an empty open one over a reference
    naming no schema. So is one writing beside it only `readOnly`, `writeOnly`, `default` or a
    `nullable: true` the nullable-inference policy reads, where a property, a parameter or a header
    carries it, as the bare `$ref` already was. A component `{$ref: Obj}` or `{allOf: [{$ref:
    Obj}]}` over an object alone is the `Model` over it, where the bare `$ref` was a `Scalar` alias.
  - **`Model.Base` and `Model.Mixins`** name only objects, but for an entry whose own read is cut
    short ([`allof-classification`](../compilers/openapi.md#allof-classification)). A `$ref` entry
    whose target is not an object alone is kept under `openapi:$ref`, where it was a base or a
    mixin; over a `type` list holding an object, the list's object variant (`…/type/<i>`) is the
    base, where the union was. Of several `$ref` entries in discriminator hierarchies, the base is
    the one whose mapping names the model, where it was the first written. A composed `Model` takes
    `Additional` and `AdditionalProps` from the one schema object of its `allOf` whose
    `additionalProperties` reads every member the position and its entries declare: an entry closing
    the model types the closure, where the entry was kept whole, and a closure beside an `allOf`
    whose entries declare members is kept under `openapi:additionalProperties`, where it closed or
    typed the model ([`additional-properties`](../compilers/openapi.md#additional-properties)).
  - **A union beside a body**
    ([`union-beside-structure`](../compilers/openapi.md#union-beside-structure)). Object keywords
    with no `type` beside a `oneOf` or an `anyOf` are distributed across it where the position's
    kinds are an object alone, so a closure beside a union of objects is a `Union` of closed models,
    where it was the top type, and properties beside a union naming another kind are the top type
    keeping both, where they were a `Union` of models. A null branch is no variant: the union
    distributes past it and a reference to the position admits null, where the null branch kept the
    union whole. A variant composes its branch only where the branch is an object alone or a `type`
    list's object variant, keeps any other under `openapi:oneOf/<i>` or `openapi:anyOf/<i>`, and is
    a `MapT` where it composes nothing beside a map. Where the rest admits objects alone, a branch
    admitting no object, nor a null the body admits, is dead and no variant: the `Union` keeps it
    under that key with a warning, where a variant over it was a `Model` no value inhabits, and a
    `mapping` entry routing to it is kept under `openapi:discriminator/mapping/<key>`. A branch is
    read so however many schemas its read takes in, but one past 256 schemas or 4,096 `enum`
    members beside a body that may admit null, whose null is not read, lives. Where no
    branch lives, the body lowers as itself keeping the union under `openapi:oneOf` or
    `openapi:anyOf`, and a discriminator mapping to a branch under `openapi:discriminator`. A union
    on an `allOf` sharing no kind with the rest is kept under its keyword, not distributed.
  - **`Constraints`** ([constraints](./constraints.md#constraints),
    [`constraints`](../compilers/openapi.md#constraints)). A bound is read by the kinds its home
    lowers from: those of a value set's members, a `type` beside any `$ref` of its chain, and an
    object where a schema writes no kind and its `properties` lists a member; a read taking in more
    than 256 schemas no longer takes every bound. A bound none of them takes is kept under
    `openapi:<keyword>`, or `openapi:schema/<keyword>` on a parameter, as `degraded_lowering` with
    an info: `{$ref: Colors, minimum: 1}` over an `enum` of strings, or a string bound beside a
    schema that is an object by its `properties`, was held. A `Property` or a `Parameter` whose use
    owns its node, a member the redeclared-property fold composes among them, no longer restates
    that node's bounds ([annotations](./annotations.md#one-structural-home-per-declaration)). A
    `Model` or a `MapT` holds `MinProps` and `MaxProps` alone, a distributed union's variant among
    them, where a variant held each bound the position took; another bound beside one is kept under
    its keyword, on an `allOf` entry as beside it (`openapi:minLength`, not inside
    `openapi:allOf/<n>`). `irverify` reports a structural node holding a bound of another kind
    (`ir/bound-of-another-kind`).
  - **`Provenance.Inferred` names `kind-inference`** on a node whose kind is read off the shape
    keywords of a schema naming none
    ([`shape-applicator`](../compilers/openapi.md#shape-applicator)): `items` or `prefixItems` make
    a `List` or a `Tuple`, `additionalProperties` a `MapT`, `patternProperties` or a `properties`
    listing a member a `Model`, and keywords of both an array and an object a `Union` of the two. It
    was the top type keeping the keyword, or an unmarked `Model` where `properties` lists a member.
    An `items` or an `additionalProperties` infers only where its schema writes a keyword, and
    `required`, `discriminator`, a closure, `true` and `{}` infer none. The option
    `kind-inference=false` ([CLI](../cli.md#inference-and-naming)) restores the top type keeping the
    keywords. A kind a conjunct declares decides first; a model an `allOf` composes is marked where
    no conjunct declares its kind, and an entry claiming every kind its position is read as says
    that kind, so `{allOf: [{items: …}]}` is a use of the marked `List` its entry builds. Beside a
    union kept whole whose branches each declare the kind the keywords speak of, such a schema
    lowers to that kind, unmarked.
  - **Type IDs and nodes.** The `Enum`, `Literal` or `Union` of `Literal`s an inline `allOf` entry's
    value set lowers to sits at the position's pointer and ID, where it sat at the entry's
    (`…/allOf/<n>`) behind an alias or a carrier. The node an `allOf` of one `$ref` hoisted, the
    alias a `$ref` with notes on an entry hoisted, and each dead variant with its branch's nodes are
    gone; an anonymous `Model` appears where a `$ref` to an object has something beside it. A schema
    a reference lands on beneath a nested Encoding Object (OpenAPI 3.2) lowers to a node, where it
    was never lowered, and a pointer into another document that passes a Reference Object is read on
    to where that reference's chain ends, where it was unresolved
    ([`references`](../compilers/openapi.md#references)).
  - **Names** (`Naming.Hint`). A node a use hoists is hinted by its position, `variant_0` or the
    property's name, where it took its target's name; the `Variant` naming it keeps the target's
    hint, and one naming several targets, a `$ref` beside an `allOf`, takes its position's, where it
    took the first target's. A `title` on an inline conjunct, beside a `$ref` or nested, names the
    node and its variant.
  - **Keys under `Unmodeled`** ([keys](./unmodeled.md#keys)). A keyword an inline `allOf` entry
    writes that nothing reads is kept under `openapi:<keyword>`, its provenance at the entry, where
    the entry was kept whole under `openapi:allOf/<n>`; one several entries keep alike is kept once,
    at the position's pointer, and an entry's `$comment`, `$anchor` and `$defs` nowhere.
    `openapi:allOf/<n>` holds an entry only where it must be kept whole, under the reason its
    keywords share, `validation_only` for an `unevaluatedProperties` say, else `degraded_lowering`
    ([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue)). `openapi:$ref`, or
    `openapi:$ref/<i>` by reference text where a node keeps several, holds the reference's text: a
    `$ref` the position does not lower from, one a `Model` does not compose, and one naming no
    schema, each keyword beside it under its own key. These were under `openapi:allOf/<n>` or
    `openapi:allOf` whole, a refinement's as the object `{$ref: …}`, and an unresolved entry's not
    at all. A `$dynamicRef` an entry writes, naming an anchor, is kept under `openapi:$dynamicRef`.
    `openapi:nullable` (`out_of_scope`) holds a `nullable` at OpenAPI 3.1 or 3.2 the
    nullable-inference policy does not read, `false` or no boolean, where it left no trace
    ([`nullable`](../compilers/openapi.md#nullable)). An empty `dependentRequired` or draft
    `dependencies` is no longer kept ([`validation-only`](../compilers/openapi.md#validation-only)),
    and a keyword merged in through more than 64 chained `<<` is neither lowered nor kept, where it
    was lowered from the parser's model ([merge keys](../parser-library.md#merge-keys)).
  - **`TypeRef.Nullable`.** A `nullable` written as a string states no null at OpenAPI 3.1 and 3.2,
    where a YAML 1.1 truth word such as `"yes"` read as true.
  - **Reports.** `openapi/conflicting-redeclaration` is drawn once per pair of declarations, at the
    one that lost, saying how many models compose both, where each composing model drew it
    ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)). A member one
    entry declares as a kind and another as a structure admitting only part of it, a `Model` over a
    target bounding that kind say, is such a conflict keeping the one passed over, where the fold
    took the kind and dropped the structure. `openapi/degraded-construct` warns where the conjuncts
    share no value and one is a union, or is a `type` beside a `$ref` at OpenAPI 3.0
    ([`allof-disjoint-conjuncts`](../compilers/openapi.md#allof-disjoint-conjuncts)), where a union
    beside a body has a dead branch, and at a schema merging through more than 64 `<<`. An `allOf`
    beside a value set with an entry no JSON renders keeps each `$ref` by its text, where it drew
    `openapi/unpreservable-construct` and kept nothing. `openapi/unknown-schema-keyword` is an info
    at each `nullable` kept, and an entry kept whole as `validation_only` draws
    `openapi/validation-only-keyword` where it drew `openapi/degraded-construct`.
- **0.71.0** — `Diagnostic.Related` is the one change of shape. The OpenAPI compiler changes where
  the node of an inline `allOf` principal sits, what a `oneOf` and an `anyOf` written together lower
  to, which nulls conjuncts share, what a schema no instance satisfies lowers to and draws, and what
  a node keeps beside an inline principal; a consumer pinned to 0.70.0 refuses the document. By what
  a consumer meets:
  - **`Diagnostic.Related`**, new ([provenance](./provenance.md#related-places)): the other places
    and nodes a finding concerns, each a `Role` (`kept`, `decided`) and a `Provenance`, left out
    when empty. A consumer decoding a diagnostic strictly meets a member it does not know, and one
    comparing two diagnostics as values no longer can and keys on `Diagnostic.Key`. `irverify`
    reports an entry of another role (`ir/unknown-related-role`), one naming no place and no node
    (`ir/empty-related`), and a `decided` one naming no node (`ir/related-names-no-node`). The
    OpenAPI compiler fills it on `openapi/conflicting-redeclaration`
    ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)): the place of
    the declaration whose say the field kept, then every member the report decided, where the
    message alone named the second declaration and a report said for several models gave their
    number. Its message, its place and the node it names are as they were.
  - **Type IDs move to the position**
    ([`allof-refinement`](../compilers/openapi.md#allof-refinement)). The node an inline `allOf`
    entry the position lowers from builds, a `Union`, a `type` list's union, a `List`, a `Tuple` or
    a `Scalar`, sits at the position's pointer and ID, as a value set's already did, where it
    sat at the entry's (`…/allOf/<n>`) behind an alias or a carrier; its children keep their
    pointers. A `type` list's variants, which no pointer of the source names, and the nodes beneath
    them sit under the position's (`<position>/type/<i>`), where the same keywords written flat
    put them, where they sat under the entry's. The node holds the bounds, notes and kept keywords
    written beside the `allOf`, which the alias, the property or the parameter held, a wrapper's
    once: each variant of a `type` list the bounds its type takes, its array variant the collection
    bounds, and a bound no part of the node reads, a collection bound beside a `oneOf` or an object
    bound beside a `type` list, kept on the node under its keyword with a report. So `{allOf:
    [{type: [string, integer]}], minLength: 1, minimum: 2}` is a `Union` of a string `…/type/0`
    holding `minLength` and an integer `…/type/1` holding `minimum`, where an alias of the entry's
    `Union` held both. A `$ref` to the entry's own pointer names a node of the entry alone, a `type`
    list's variants under the entry's pointer, built from what the entry writes.
  - **A union alone on an inline `allOf` entry**
    ([`union-beside-structure`](../compilers/openapi.md#union-beside-structure)), beside nothing a
    variant would carry, lowers as the union written at the position, its variants the branches' own
    nodes, where each was a `Model` composed over its branch with an `openapi/composition-lowering`
    info: `{allOf: [{oneOf: [{$ref: X}, {type: 'null'}]}]}` is the nullable reference to `X`, where
    it was a nullable `Union` of one `Model` composed over `X`. The discriminator keys the compiler
    does not read are kept under `openapi:discriminator/<key>`, where they were under
    `openapi:allOf/<n>/discriminator/<key>`. A union that collapses to a reference keeps no
    `openapi:oneOf`, and a null branch writing more than null is still kept under
    `openapi:oneOf/<i>`.
  - **A `oneOf` and an `anyOf` written together**
    ([`competing-keywords`](../compilers/openapi.md#competing-keywords),
    [`union-beside-structure`](../compilers/openapi.md#union-beside-structure)) lower alike on one
    schema, beside an `allOf`, on one of its inline entries, one each on two in either order and one
    `allOf` deeper, so kinds and variants change where they are written on entries. With nothing
    beside them they are the `Union` of the one chosen, keeping the other: `{allOf:
    [{oneOf: [P, Q]}, {anyOf: [X, Y]}]}` over objects is the `Union` of `P` and `Q` keeping the
    `anyOf`, where it was a `Union` of composed `Model`s each keeping it, and a `oneOf` of a string
    and null on one entry beside an `anyOf` of a string on another is a one-variant `Union` keeping
    the `anyOf`, where it was a nullable `Scalar` keeping the `oneOf` as `validation_only` and
    dropping the `anyOf`. A `discriminator` on the entry passed over leaves the composition as it
    was. Beside a body, they distribute the one whose branches declare shape against the position,
    the `oneOf` where both do, each variant keeping the other under its keyword, as
    `validation_only` where its branches declare no shape, where one entry writing both was a
    `Model` keeping both and the `oneOf` beside the body was distributed whatever its branches
    declared; where neither declares shape, both are kept as validation logic, as before. Shape is
    judged against the position, and between two union entries of an `allOf` that refines, that
    preference chooses whatever the kinds of the other entries: beside a string entry,
    `oneOf: [{type: object, properties: {x}}, {$ref: S}]` on one entry and `anyOf: [{$ref: S}]` on
    another are the `Union` of both `oneOf` branches keeping the `anyOf`, where the position was a
    use of the `anyOf`'s entry keeping the `oneOf`. A chosen union collapses no more on an entry
    than on one schema writing both: `oneOf: [{required: [a]}]` on one entry and
    `anyOf: [{type: 'null'}, {$ref: S}]` on another, `S` a string, are a `Union` of `S` behind a
    nullable reference keeping the `oneOf`, where they were a `Scalar` keeping both. Neither union
    is folded into a refinement's principal:
    `{allOf: [{type: string}, {oneOf: [{type: string}]}, {anyOf: [{}]}]}` keeps the `anyOf` as
    `validation_only`, where nothing kept it. The union passed over is a conjunct of the rest
    wherever it is written (below).
  - **Nulls** ([`nullable`](../compilers/openapi.md#nullable),
    [`union-beside-structure`](../compilers/openapi.md#union-beside-structure)). `TypeRef.Nullable`
    is false at positions it was true at, and a union branch dropped as dead is a variant: conjuncts
    share a null only where every one of them may admit it. A `oneOf` and an `anyOf` admit null only
    where each may: a reference to `{oneOf: [{type: string}, {type: 'null'}], anyOf: [{type:
    string}]}` is not nullable, nor is one to `{$ref: T, oneOf: [{type: object, properties: {x}}],
    anyOf: [{type: object}, {type: 'null'}]}` over an object `T`, which draws no
    `openapi/inferred-nullable`, where each was. A variant of a distributed union keeps its own null
    only where the rest of the position does not keep null out, so the variants of `{allOf: [{type:
    string}], anyOf: [{type: string, enum: [b]}, {type: [string, 'null']}]}` are not nullable, where
    the second was. A branch admits null where a variant of a union it names does, as the IR holds
    that null, and the body by all it writes but the union, one whose read passes 256 schemas as one
    that may, so such a branch beside a body admitting null is a variant, where it was dead: beside
    `{type: [object, 'null'], properties: {u: …}}`, a branch `{$ref: TT}` over `TT: {anyOf: [{$ref:
    Str}, {$ref: Null}]}` lives. A `oneOf` and an `anyOf` each admitting more than null and sharing
    null alone with a body admitting null are that body keeping both, with no warning, in every
    spelling. Beside `{type: [object, 'null'], properties: {a: …}}`, `oneOf: [{type: object,
    properties: {x: …}}, {type: 'null'}]` and `anyOf: [{type: string}, {type: 'null'}]` are the
    body's `Model` at the position keeping both as `degraded_lowering`, a reference to it nullable,
    where, written so and on two entries, the `oneOf` was distributed into a one-variant `Union`,
    beside an `allOf` of the body it was such a `Union` keeping the `anyOf` and the body's
    `properties`, and on one entry a `Scalar` keeping the `properties`. Beside `[string, 'null']`
    and beside a `$ref` to such an object they are the body's `Scalar` keeping both, where on two
    entries they were a one-variant `Union`, warned beside the string, and beside an `allOf` of the
    string the `oneOf` was distributed keeping the `anyOf` as `validation_only` and on one entry a
    `Scalar` kept neither.
  - **Schemas no instance satisfies**
    ([`allof-disjoint-conjuncts`](../compilers/openapi.md#allof-disjoint-conjuncts),
    [`union-beside-structure`](../compilers/openapi.md#union-beside-structure)) draw one
    `openapi/degraded-construct` warning in every spelling, that their conjuncts share no value or
    that a branch is dead, where many drew none, and many that were a `Union` or an empty `Model`
    lower as their body. A union none of whose branches admits null, beside an `allOf` whose rest
    admits null, on an entry of it or beside a `$ref` to it, draws the warning, where it drew no
    such warning. A union none of whose branches shares a kind with a body that is no `Model` (a
    scalar, a `type` list of scalars, an array) is the body keeping the union, warned: `{type:
    string, oneOf: [{type: object, properties: {x}}]}` draws the warning, where it drew none, and
    the same two on `allOf` entries are the string keeping the `oneOf`, where they were a `Union` of
    one composed `Model`. One declaring no shape is kept as `validation_only`, warned: `{type:
    string, oneOf: [{type: 'null'}]}` draws the warning, where it drew none. So is a `oneOf` and an
    `anyOf` sharing no value beside such a body, by their kinds, by their `enum` members or by
    sharing only a null the body keeps out: `{type: string, oneOf: [{type: string, enum: [a]}],
    anyOf: [{type: string, enum: [b]}]}` is the string keeping both, where it was the `Enum` of `a`
    keeping the `anyOf` with no warning; `{type: string, oneOf: [{type: 'null'}], anyOf: [{type:
    string}]}` and the same with `anyOf: [{type: 'null'}]` draw the warning, where they drew none;
    and beside an `allOf` of the string or on its entries, each is the string keeping both, the two
    pairs holding a null as `validation_only`, where it was an empty `Model` keeping both and the
    body's `type`, the `enum` pair the top type keeping them on entries and the `Enum` of `a` beside
    the `allOf`. The warning names an entry choosing a union of null alone by what it admits,
    `allOf/1: null`, and its other union apart. With nothing beside them, such a pair draws the
    warning on the one schema writing both too, where that drew an info alone. Over a `Model`, a
    union of null alone beside a rest admitting no null shares no kind with it: `{allOf: [T], oneOf:
    [{$ref: Null}]}`, `Null` being `{type: 'null'}`, over an object `T` is the `Model` of `T`
    keeping the `oneOf`, with one warning naming it, where it was a one-variant `Union` of a
    composed `Model` and the warning named the schema's `type: null`, and two unions whose branches
    share null alone are that `Model` keeping both with one warning. A `oneOf` of null alone,
    `{const: null}` or `{enum: [null]}`, beside an `anyOf` admitting no null over such a `$ref`
    draws that warning beside the `$ref` and beside an `allOf` of it, as on its entries, where it
    drew none, and on two entries is the `Model` of the `$ref` keeping both, where it was a
    two-variant `Union`. Where the union a pair passes over shares no kind with the body so, a union
    of null alone among them, the pair lowers, beside the body, beside its `allOf` or on its
    entries, to the body's `Model` keeping both, as `degraded_lowering` where one of them declares
    shape against the body and as validation logic where neither does, where two entries, and such a
    pair beside the body, distributed the chosen union; beside a body admitting null, where the
    union passed over leaves it null alone and no branch of the chosen one admits null, the pair
    lowers so too, with the warning: beside `{type: [object, 'null'], properties: {a: …}}`, `oneOf:
    [{type: object, properties: {x: …}}]` and `anyOf: [{type: 'null'}]` are the body's `Model`
    keeping both, where written so, beside an `allOf` of the body and on two entries the `oneOf` was
    distributed with no warning, and on one entry it was that `Model` with no warning; so are
    `oneOf: [{oneOf: [{type: string}, {type: integer}]}]` and `anyOf: [{type: string}, {type:
    'null'}]`, where beside an `allOf` of the body and on one entry they drew no warning and on two
    entries the `oneOf` was distributed. Two unions each of null alone beside a `type` list
    admitting null are null alone keeping both as `degraded_lowering`, where a nullable alias of the
    entry's member-less `Enum` kept the `oneOf` and dropped the `anyOf`. The union a pair passes
    over is a conjunct of the rest wherever it is written, read for a dead branch and by the
    conjuncts' warning, which names it `allOf/<n>/<keyword>` on the entry writing both: over a body
    `{type: [object, 'null']}`, with `properties: {a: …}` or none, an `anyOf` of an object declaring
    shape and a `$ref` to null beside `oneOf: [{type: object}]` is the `Union` of the object branch
    keeping the null branch under `openapi:anyOf/1` with the dead-branch warning, in every spelling,
    where, written so and beside an `allOf` of the body, the `oneOf` was distributed into a
    one-variant `Union` keeping the `anyOf`, on one entry it was a `Model` keeping both and the
    body's `type`, and on two entries a two-variant `Union`, each with no warning.
  - **What a node keeps beside an inline principal**
    ([`allof-refinement`](../compilers/openapi.md#allof-refinement),
    [`dialect-keywords`](../compilers/openapi.md#dialect-keywords), [keys](./unmodeled.md#keys)):
    `openapi:allOf/<n>` holds part of an entry and `openapi:allOf/<n>/allOf/<m>` part of a nested
    one, and keys and reasons move. Where the principal and the keywords beside the `allOf` both
    write a keyword no field reads, with different values, the position's node keeps the position's
    under `openapi:<keyword>` and the principal's under the entry's key, one object holding every
    such keyword whichever reading of the principal keeps it, each reading naming its own in one
    report: `{allOf: [{type: string, format: int64, minimum: 1, required: [a]}], minimum: 2,
    required: [b]}` holds `openapi:allOf/0: {"minimum": 1, "required": ["a"]}`, where both were on
    the entry's node `…/allOf/0`. What the principal's build keeps beside a field it could not fill
    is held the same way, as `openapi:allOf/0: {"format": "byte"}` beside `openapi:format: "uuid"`
    for `{allOf: [{type: string, format: byte, contentEncoding: base64url}], format: uuid}`, and so
    are a draft entry's `dependencies` and a key no dialect defines, where the entry's was dropped
    unreported or the principal was kept whole. An entry naming no kind whose own `allOf` holds the
    principal is lowered from as well, each level's keyword kept once, the inner one's under
    `openapi:allOf/0/allOf/0`, where the outer entry was kept whole and the inner node kept its own;
    a level writing a keyword as an entry around it does, or as the position does, is that one
    writing, kept under the outermost key holding it. Written alike on both, a keyword is one
    writing whichever reading keeps it, read once, or kept once and reported once: one the
    principal's census, its build or its bounds on a number carried as text keeps is kept at the
    entry's pointer, where it was on the entry's node and, but the build's, on the position's too;
    a content keyword the node's `Encoding` holds is read there, where the position kept it too; a
    `default`, `readOnly`, `writeOnly` or validation-only keyword is kept at the position, where the
    entry reported it too; and where the position keeps the principal whole the entry holds it
    alone, where it was kept there and under its own key. Of two patterns the node's field holds the
    position's and the principal is kept whole under its entry's key, as before. A principal kept
    whole under `openapi:allOf/<n>`, for a disagreeing extension or a closure, holds every keyword
    of it, each once, under the reason those the node does not read share, else `degraded_lowering`:
    `{allOf: [{type: string, minimum: 1, x-k: 1}], x-k: 2}` keeps it as `degraded_lowering`, where
    the entry's own node kept `minimum` as `degraded_lowering` and `x-k` as `vendor_extension`; one
    whose entry no JSON holds is kept keyword by keyword. A bound beside a principal carrying a
    number as text is kept as `no_ir_home` with the report the flat spelling draws, where the alias
    held a length bound in its `Constraints` and kept a value bound as `degraded_lowering`. An
    inline entry naming a draft before 2019-09 by its own `$id` and `$schema` keeps its
    `dependencies` under `openapi:dependencies` on the position's node, as the schema written flat
    in that draft does, where a list, a `type` list and a `oneOf` kept it on `…/allOf/<n>` and a
    scalar and an object dropped it. A keyword kept beside an inline principal is reported as kept
    on the node its position lowered to, by kind, "a use of one of its allOf conjuncts" being said
    of a `$ref` principal alone, and a `discriminator` beside a principal whose `Union` holds its
    own is reported as kept beside the one the `Union` holds.
  - **A use of one `$ref` past the admission caps**
    ([`allof-refinement`](../compilers/openapi.md#allof-refinement)) is that use, where it was a
    `Model` keeping the `$ref`: an `allOf` whose read passes 256 schemas or 4,096 `enum` members but
    weighs one `$ref` alone, every other conjunct naming no kind and stating no value set, format or
    `items`, is the use of its target it is within those bounds; with a second conjunct the choice
    weighs, it still composes.
- **0.72.0** — names only: members, ID kinds, ID namespaces and values are spelled out, and nothing
  means anything it did not. A consumer pinned to 0.71.0 refuses the document; one that read the old
  spellings finds none of them. By what a consumer meets:
  - **ID kinds** ([identity](./identity.md)): `t`, `p`, `e`, `g`, `s`, `op`, `param`, `chan` and
    `msg` are `type`, `property`, `enum-member`, `operation-group`, `service`, `operation`,
    `parameter`, `channel` and `message`, in every ID and as the keys of `idSpaces`. The namespaces
    `prim` and `anon` are `primitive` and `anonymous`, so `t/prim/string` is
    `type/primitive/string`.
  - **Enum member keys** ([enums](./enums.md#member-identity)): a member's value is tagged by the
    name of its kind, `string:`, `symbol:`, `number:`, `bool:`, `bytes:` and `null:`, where one
    letter tagged it.
  - **Members**: `Value.str`, `num` and `ctor` are `string`, `number` and `constructor`;
    `List.elem` is `elementType` and `Tuple.elems` `elementTypes`; `Primitive.prim` is
    `primitiveKind`; `Model.additionalProps` is `additionalProperties`; `Constraints.minProps` and
    `maxProps` are `minProperties` and `maxProperties`; `Discriminator.index` is
    `tupleElementIndex`; `PartEncoding.multi` and `filename` are `repeatsPerArrayItem` and
    `hasFilename`; `ResourceInfo.instanceOps` and `collectionOps` are `instanceOperations` and
    `collectionOperations`; `Response.statusCodeProp` is `statusCodeProperty`; and
    `Visibility.none` is `invisibleInEveryLifecycle`.
  - **Values**: the value kinds `ref`, `ctor`, `inf` and `neginf` are `reference`, `constructor`,
    `infinity` and `negative-infinity`, and the streaming mode `bidi` is `bidirectional`.
  - **Go names**: `OpID`, `PropID` and `ParamID` are `OperationID`, `PropertyID` and
    `ParameterID`, `PrimKind` and its constants are `PrimitiveKind` and `Primitive…`,
    `AdditionalProps` and `PatternProps` are `AdditionalProperties` and `PatternProperties`,
    `ExposedProps` is `ExposedProperties`, `OpBindings` and `PropPath` are `OperationBindings` and
    `PropertyPath`, and `MsgDirection` is `MessageDirection`.
  - **Locations**: a walk path opens with `document.`, where it opened with `doc.`, as an
    `irverify` violation and a census line spell it, and a finding about the whole document, as a
    pass's collision between two of its types, is at the node `document`, where it was at `doc`,
    so a triage rule naming the node `doc` matches nothing. Every name an emitter renders is the
    name it was: the names pin's hash moves only because the paths locating each name spell the new
    ID kinds.
  - **Correlation keys** ([derived facts](./derived-facts.md#correlation-keys)): a key spells a
    group's ID and an enum member's value tag as the IR now does, so `irfacts.CorrelationVersion`
    moves to 5, and a key stored under 4 matches none derived under 5.
- **0.73.0** — `UnmodeledEntry` gains `Targets map[jsontext.Pointer]TypeID` (`targets`, omitted
  when empty) mapping each RFC 6901 JSON Pointer inside `Value` that writes a resolved type
  reference (such as `"/$ref"`, `"/if/$ref"`, `"/mapping/<tag>"`, `"/defaultMapping"`, or `""`
  for a scalar reference string) to the `TypeID` it lowered to; an empty-named OpenAPI component
  schema (`components.schemas[""]`) stays in the declared component namespace
  (`type/openapi/components/schemas/`, `Anonymous: false`, matching
  `auth/openapi/components/securitySchemes/`), departing from the anonymous hoist #405 recorded
  because a declared component is no hoisted inline type — it joins the names pass's type scope, so
  a `""` schema beside `Empty` now draws `pass/name-collision`, as the security schemes already do;
  and `irverify` enforces that every `Anonymous: true`
  type in `Document.Types` is reachable from a non-anonymous type or a reference outside
  `Document.Types` (`ir/unreferenced-anonymous-type`,
  [type-graph](./type-graph.md#reachability-of-anonymous-types)). A consumer pinned to 0.72.0
  refuses the document on the new `targets` member.
- **0.74.0** — `Parameter.Secret` is written when false, as `Property.Secret` and every other plain
  `bool` but `Value.Bool` are ([design rule 5](./README.md#design-rules)), so a parameter no
  redaction reaches carries `"secret": false` where it carried no `secret` member. No ID and no
  diagnostic code moves. A consumer pinned to 0.73.0 refuses the document as another generation's;
  read regardless, it would find the member it already reads, now on every parameter.
- **0.75.0** — two members and one role's spelling, and the values and IDs the OpenAPI compiler
  writes change with them. A consumer pinned to 0.74.0 refuses a document carrying either member or
  the role. Each count is of the 315 documents in `testdata` that both revisions compile to IR
  (corpus) or of the golden spec (cloudflare/api-schemas @904c5434), compiled by morphic @9cd5f6b7
  and @8ff17fa9 (#2354) with types paired by source pointer and kind. By what a consumer does about it:
  - **Shape**, to decode:
    - `Discriminator.DecodeOnlyRoutes` (`decodeOnlyRoutes`, omitted when empty) maps a wire value to
      the type a payload carrying it routes to, for each route the source gives that `Mapping`
      leaves out ([models](./models.md#discriminator)). A decoder routes by `Mapping`, then
      `DecodeOnlyRoutes`, then recognition, then `Default`; an encoder takes the tag from the
      `Mapping` of the discriminator it writes for.
    - `Enum.Constraints` (`constraints`, omitted when nil) holds the bounds of the kinds of value
      its `ValueType` holds, closed or open ([enums](./enums.md#bounds)). An open or closed enum's
      bound can refuse a member it lists, which is kept and reported by
      `pass/enum-member-outside-bounds`, a warning (`{type: string, enum: [a, abcd], maxLength: 3}`);
      only on a closed enum does refusing every member draw `openapi/unsatisfiable-schema` instead.
    - `RelatedRole`'s `kept` is spelled `chosen` (`ir.RelatedChosen`), the place whose say a finding
      chose over the one it sits at ([provenance](./provenance.md#related-places)), since *kept*
      means written verbatim into an Unmodeled entry ([words](./README.md#words)). A consumer
      switching on the role reads `chosen` where it read `kept`, and the JSON report moves to
      `version` 3 with it ([cli](../cli.md#json-report)). Golden spec: 386 entries; the committed
      goldens: 11, in 3 conformance documents.
  - **Meaning**, at an unchanged shape:
    - A model's discriminator holds its whole route table: `Mapping` the model's own name and each
      subtype it routes, `DecodeOnlyRoutes` each other route. `Model.DiscriminatorValue` keeps its
      value and routes nothing; it is what an encoder writes only through the discriminator on an
      ancestor. An entry routing to neither the model nor a subtype is typed in no map and kept
      verbatim under `openapi:discriminator/mapping` (`no_ir_home`; corpus: 5 in 4 documents)
      ([models](./models.md#discriminator),
      [`discriminator`](../compilers/openapi.md#discriminator)). Golden spec: 245 decode-only routes
      under 45 unions. Corpus: 36 under 23 discriminators.
    - A discriminator an inline `allOf` entry writes is the composed `Model`'s `Discriminator`, as
      one written beside the `allOf` is, where c016a699c kept it verbatim under
      `openapi:discriminator` (`degraded_lowering`) with an `openapi/degraded-construct` info. What
      it writes that no field holds is kept as that twin keeps it, under
      `openapi:discriminator/<key>` at the pointer it is written at: an `x-` extension as
      `vendor_extension`, and a key OpenAPI defines for no Discriminator Object, such as `required`,
      as `out_of_scope` ([`discriminator`](../compilers/openapi.md#discriminator)). Corpus and
      golden spec: none.
    - `Model.Constraints` holds the member counts the model's own schema writes. A reader
      intersects them across `Base`, `Mixins` and composed maps with `ir.PropertyCountBounds`
      ([models](./models.md#the-flattening)); no document differs.
    - A bound binds only the kind its node's value is. A length or `pattern` beside a value written
      as text (an instant, a `uuid`, bytes as base64, a number as its text), or a numeric bound
      beside a number written as text or an instant, is kept verbatim `no_ir_home` (#2330 tracks a
      typed home) on the node or carrier that wrote it ([constraints](./constraints.md#constraints),
      [`string-formats`](../compilers/openapi.md#string-formats)). Golden spec: 48 keywords (32
      `maxLength`, 15 `pattern`, 1 `minLength`) are kept so, with 51 `openapi/unhomed-construct`.
      `Enum.Constraints` takes the bounds an enum's values hold in place of `openapi:<keyword>`
      entries (corpus 3 enums, golden spec 1).
    - A value set beside a `$ref` is bounded by what the `$ref` reaches, along its chain of `$ref`s
      and `allOf` entries, as by the same bounds written flat: an `Enum`, or the `Union` of literals
      a mixed `enum` lowers to, holds them in `Constraints`, a length beside an instant is kept
      verbatim `no_ir_home` on it, and a union of value sets beside the `$ref` leaves out a member
      they refuse. The `$ref` stays kept verbatim (`{$ref: T, enum: [a, abcd]}`, `T` being
      `{type: string, maxLength: 3}`, holds the length and draws `pass/enum-member-outside-bounds`,
      as `{type: string, maxLength: 3, enum: [a, abcd]}` does; corpus and golden spec: none).
    - An enum's bounds admitting no value of its kind (`ir.ConstraintsAdmitNoValue`) are the cause
      of every member they refuse, and draw `pass/bounds-admit-no-value` alone: neither
      `pass/enum-member-outside-bounds` nor the all-refused `openapi/unsatisfiable-schema`
      (`{type: string, enum: [abcd], minLength: 5, maxLength: 3}`; corpus and golden spec: none).
    - A `pattern` is read: the value admission reader judges a text against one in the subset of
      ECMA-262 that Go's regexp reads alike, as a search for a match, yes or no, where it answered
      unknown ([values](./values.md#patterns)). A pattern outside the subset, a text holding a
      character past the Basic Multilingual Plane and a judgment past the reader's work bound stay
      unknown. So `pass` reports a default or an example a pattern refuses, the fold adopts a value
      beside a pattern it matches and refuses one it does not, a value set's member a pattern
      refuses is left out and reported, and an `Enum` whose pattern refuses every member it lists is
      unsatisfiable. Golden spec: of the 1,018 strings written beside a `pattern`, 999 are judged
      and 2 refused, both an example `2024-01-15T00:00:00Z` beside `^\d{4}-\d{2}-\d{2}$`.
    - A scalar's `Base.Nullable` is what its own schema admits, and a use's null is its reference's
      bit alone ([scalars](./scalars.md#aliases)). Golden spec: 30 references gain `inferred:
      nullable-inference`, 2 turn nullable and 3 non-nullable.
    - A closure or catch-all written beside members it does not declare, a `$ref` target's, an
      entry's or a branch's, applies to the members the flattening holds and is kept verbatim under
      `openapi:additionalProperties` as `degraded_lowering` to say so
      ([models](./models.md#catch-alls), [boundaries](./boundaries.md#degraded-constructs)). Golden
      spec: 2; corpus: 4 documents, `allof-inheritance` among them.
    - A position that holds nothing hoists no node: a `type` restating its `$ref`'s kind (`allOf:
      [{$ref: R}], type: object`) leaves the reference where an anonymous `Model` whose `Base` is
      `R` was. Golden spec: 56 such `Model`s are gone, their positions naming `R`; a `$ref` or an
      expanded `$dynamicRef` beside keywords no node holds is the target
      ([`allof-classification`](../compilers/openapi.md#allof-classification),
      [`dynamic-ref`](../compilers/openapi.md#dynamic-ref)). A property a model restates as its
      `Base` declares it is no longer repeated, its requiredness moving to `Requires` (golden spec:
      one model, 3 properties).
    - A keyword written at the value its dialect equates with its absence, as `minLength: 0` or
      `readOnly: false`, is read as left out wherever it is written
      ([`null-keywords`](../compilers/openapi.md#null-keywords)): `{type: string, minLength: 0}` is
      a `Scalar` with no `Constraints`, where c016a699c held `minLength` 0, and a false `readOnly`
      or `writeOnly` on a type declaration is neither kept nor reported, where c016a699c kept it
      `no_ir_home` with an `openapi/degraded-construct` info. Corpus: 4 such entries are no longer
      kept (`uniqueItems` 2, `pattern` 1, `writeOnly` 1); golden spec: none.
    - The kind at an ID follows what the conjunction reads, not the construct written: an `allOf` is
      a `Model` only where its kinds are an object alone, and one whose kinds or value sets share no
      value is the closed `Enum` or `Model` with no member
      ([`allof-refinement`](../compilers/openapi.md#allof-refinement)). Corpus: 13 types change kind
      at their ID (`model`->`enum` 2, `union`->`scalar` 2, `scalar`->`model` 3, `list`->`scalar` 2,
      `map`->`scalar` 1, `union`->`enum` 1, `scalar`->`union` 1, `model`->`scalar` 1); golden spec:
      none. `type/primitive/any` is newly named in 2 corpus documents. A union beside a value set
      it empties is such a closed `Enum`: `{const: b, type: string, anyOf: [{enum: [c]}, {enum:
      [d]}], oneOf: [{const: c, minLength: 1}, {const: b}]}` keeps the `const` and both unions and
      names its dead branches in one `openapi/unsatisfiable-schema` warning, where c016a699c lowered
      it to the `Literal` `b` (corpus and golden spec: none).
    - An unevaluated keyword is typed where every evaluator it applies to is one the IR types:
      `unevaluatedItems: false` beside `prefixItems` alone is a closed `Tuple` with no `Rest`, where
      `Rest` was the top type and the keyword kept
      ([`validation-only`](../compilers/openapi.md#validation-only); corpus `tuples-prefixitems`).
      A distributed `oneOf` whose branches may overlap no longer closes its variants under
      `unevaluatedProperties: false`, keeping the keyword verbatim instead (corpus
      `unevaluated-at-every-outcome`, `Distributed` vs `Overlapping`).
      An `items` or `additionalProperties` writing only notes is no `List` or `MapT`, but a `Scalar`
      over the top type keeping it (corpus `silent-applicator`, counted above as kind changes).
    - `Unmodeled` entries change in number, base to head, by reason and by the keyword their key
      opens with (`openapi:allOf/0` counts as `allOf`), those counted above among them; every other
      count is unchanged. Golden spec, `degraded_lowering`: `$ref` 22 to 24, `additionalProperties`
      0 to 2, `allOf` 2 to 0, `anyOf` 5 to 13, `conflicting-redeclaration` 11 to 14, `format` 4 to
      2, `items` 13 to 11, `maxLength` 7 to 6, `minLength` 404 to 389, `nullable` 2 to 0, `type` 9
      to 2; `no_ir_home`: `maxLength` 0 to 32, `minLength` 0 to 1, `pattern` 0 to 15, `schema` 20 to
      26; `validation_only`: `anyOf` 13 to 12. Corpus, `degraded_lowering`: `$ref` 27 to 34,
      `additionalProperties` 1 to 5, `allOf` 16 to 17, `anyOf` 7 to 9, `discriminator` 10 to 7,
      `format` 14 to 9, `items` 5 to 7, `maxLength` 6 to 5, `maximum` 2 to 1, `minLength` 9 to 8,
      `minimum` 3 to 2, `oneOf` 18 to 20, `pattern` 3 to 1, `patternProperties` 0 to 1, `properties`
      6 to 8, `schema` 17 to 16, `type` 6 to 4, `uniqueItems` 2 to 0; `no_ir_home`: `discriminator`
      0 to 5, `maxLength` 0 to 2, `minLength` 0 to 4, `minimum` 0 to 1, `pattern` 0 to 1,
      `writeOnly` 3 to 2; `validation_only`: `allOf` 4 to 5, `anyOf` 5 to 3, `enum` 0 to 2.
    - A `decided` entry the OpenAPI member fold lists in a report's `Related` carries, beside the
      member's ID in `Node`, the source and pointer of the model declaring it, which the report's
      message names, where it was on `NoSource` ([provenance](./provenance.md#related-places)).
  - **ID paths**, to rekey what is keyed by an ID or `Provenance.Pointer`
    ([identity](./identity.md#the-id-grammar), [provenance](./provenance.md)); each type's
    properties and enum members follow it:
    - The fold of a field's declarations mints at `<schema>/allOf/properties/<name>`, where it
      minted beneath the entry that brought a declaration (`.../allOf/1/properties/result`). Golden
      spec: 137 types and 45 properties; corpus: 41 types, 2 properties and 10 enum members
      ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)).
    - A variant a position distributes from the union an inline entry `k` writes sits at
      `<position>/allOf/-/k/...`, where it sat at `<position>/allOf/k/...`; `-` names no array
      element. Golden spec: 35 types; corpus: 16 (`allof-union-branch` 14,
      `encoding-union-branches` 2).
    - A type list's variant reads its schema where it is written: 9 corpus properties move from
      beneath `<pointer>/type/<index>` to the places the source writes them, and 1 type from
      `type/anonymous/.../Vehicle/type/0` to `type/composed/.../Vehicle/oneOf/0`
      (`discriminated-union-beside-model`). A split rest's object sits at `.../type/-/<index>`,
      which a `$ref` cannot name ([`type-arrays`](../compilers/openapi.md#type-arrays)); the
      committed corpus holds none, so the witness is `{properties: {a: {type: string}}, minLength:
      3, oneOf: [{type: [object, string]}, {type: integer}]}`, a `Scalar` at 4a7a384c9 and a `Union`
      whose first variant holds that object at 97b71d9c1 (#2354).
    - A `Literal` of a mixed `enum` beside a union of its members' value sets sits at
      `<schema>/enum/<k>`, where it sat at the branch writing it, `<schema>/oneOf/<k>`, and holds
      the docs and deprecation that branch writes, as it did there: `{enum: [a, 1], oneOf: [{const:
      a, description: dA}, {const: 1}]}`, which now draws the `openapi/degraded-construct` info a
      mixed `enum` alone draws (corpus and golden spec: none).
    - A union of value sets of several kinds beside a `type` lowers each member to a `Literal` in
      the `composed` namespace beneath the branch writing it, `<schema>/oneOf/<k>/const` or
      `<schema>/oneOf/<k>/enum/<j>`, where c016a699c held the branch at
      `type/anonymous/<schema>/oneOf/<k>`, an `enum` there being an `Enum` of one member. One at a
      `const` is named as its branch, `variant_<k>`, and one at an `enum` `variant_<k>_<j>`:
      `{type: [string, integer], oneOf: [{const: a}, {enum: [1]}]}`, which draws the info a mixed
      `enum` draws (corpus and golden spec: none).
    - A node minted at a key naming no construct takes the key's path as `Provenance.Pointer`.
      Golden spec: 169 `Model`s, 3 `List`s and 45 properties.
  - **Codes**, to rekey what is keyed by a diagnostic code. At one pointer:
    - `openapi/degraded-construct` becomes `openapi/unsatisfiable-schema` where no instance
      satisfies the schema. Golden spec: 13, and 1 where two findings become one; corpus: 11, and 5.
    - `openapi/degraded-construct` becomes `openapi/conflicting-redeclaration` where a fold's
      declarations disagree (golden spec: 5), and two become one `openapi/composition-lowering`
      (corpus: 1).
    - `openapi/degraded-construct`, a bound kept beside an enum, becomes
      `pass/enum-member-outside-bounds` where the bound refuses a member (golden spec: 1; corpus:
      1).
    - `pass/default-outside-type` becomes `openapi/degraded-construct` where a default the fold
      refuses is kept at its declaration (corpus: 1).
    - `openapi/validation-only-keyword` becomes `openapi/degraded-construct` (corpus: 1).
    - `openapi/conflicting-redeclaration` becomes `openapi/degraded-construct` where a fold reported
      two types incompatible though only part of one's kind, or nothing it could read, showed it,
      and `openapi/degraded-construct` becomes `openapi/conflicting-redeclaration` where an `if`
      whose `then` or `else` is `false` admits none of the other's kind
      ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)).
    - An `openapi/degraded-construct` a fold reported for a value it could not judge, beside a
      `pattern` or a step past the digits it reads, is gone: the value is adopted. Golden spec: 2,
      an `errors` example 14 response types now carry.
    - `openapi/degraded-construct` is an info where it was a warning, at 1 corpus pointer
      (`allof-inline-residue`).
    - `openapi/unpreservable-construct`, an error, becomes `openapi/degraded-construct`, a warning,
      where a construct kept whole holds a vendor extension whose value converts to no JSON: the
      construct is kept without the extension, which the warning names at the object holding it,
      where 4a7a384c9 kept nothing of the construct, so the compile exits 0 where it exited 1
      ([`vendor-extensions`](../compilers/openapi.md#vendor-extensions)). Probe: `not: {type:
      string, x-bad: .nan}` keeps `openapi:not` `{"type":"string"}` at cf8eb74e0 (#2354) and nothing
      at 4a7a384c9.
    - `pass/composition-cycle`, a warning, becomes `openapi/cyclic-ref`, an error, at any closed
      loop of `$ref`s and `allOf`s of `$ref`s, annotation-only, or `true` entries alone — including
      single-entry loops such as `A: {allOf: [{$ref: A}]}` and multi-entry loops such as
      `A: {allOf: [{$ref: B}, {$ref: C}]}` beside `B: {allOf: [{$ref: A}]}` and
      `C: {allOf: [{$ref: A}]}`, or `{allOf: [{$ref: A}, true]}` — lowered to the top type, a
      `Scalar` over `any` where it was a `Model`, so the compile exits 1 where it exited 0
      ([`reference-cycles`](../compilers/openapi.md#reference-cycles)).
  - **Codes**, by count, base to head:
    - Golden spec: `openapi/conflicting-redeclaration` 20 to 202, `openapi/unsatisfiable-schema` 0
      to 28, `openapi/unhomed-construct` 0 to 51, `openapi/unwidened-nullable` 0 to 2,
      `openapi/inferred-nullable` 212 to 222, `pass/enum-member-outside-bounds` 0 to 1,
      `pass/default-outside-type` 1 to 34, `pass/example-outside-type` 2,159 to 2,188,
      `openapi/degraded-construct` 1,766 to 1,217.
    - Corpus: `openapi/unsatisfiable-schema` 0 to 31, `openapi/unhomed-construct` 4 to 18,
      `pass/discriminator-unrouted-variant` 0 to 18, `pass/enum-member-outside-bounds` 0 to 1,
      `pass/default-outside-type` 3 to 1, `pass/discriminator-missing-variant` 6 to 2,
      `openapi/composition-lowering` 30 to 31, `openapi/validation-only-keyword` 60 to 59,
      `openapi/degraded-construct` 327 to 291.
    - `openapi/unsatisfiable-schema`, `openapi/unwidened-nullable` (a warning),
      `pass/enum-member-outside-bounds`, `pass/discriminator-unrouted-variant`,
      `pass/discriminator-variant-refuses-tag`, `ir/discriminator-route-duplicate` and
      `ir/dangling-decided-node` are new codes. The last three draw nowhere in the corpus or the
      golden spec, and each is held by its own test; the last two are `irverify` violations, not
      findings of a compile. A fold's reports sit at, and name, a place writing what they speak of
      and carry the places they decided in `Related` ([provenance](./provenance.md#related-places)).
    - `pass/budget-exceeded`, a warning, is new too: where a run's defaults and examples take more
      than `maxValueJudgments` judgments, the value they run out at draws it, and it and every value
      after it go unjudged ([values](./values.md#values-held-to-their-type)).
    - `openapi/budget-exceeded` now refuses a `format` or content keyword written beside a `$ref`
      chain landing on more than 1,024 schemas (`maxScalarChainNodes`), so `morphic compile` exits 1
      where `c016a699c` exited 0.
    - `pass/composition-cycle`, a warning, becomes `openapi/budget-exceeded`, an error, for a
      composition cycle whose models redeclare one field more than `maxFoldDeclarations` (64) times:
      the first 64 declarations are judged and the rest kept unjudged with the error at the 65th, so
      `morphic compile` exits 1 where `c016a699c` exited 0
      ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)).
    - `pass/default-outside-type` and `pass/example-outside-type` draw where a `pattern` refuses
      the value, `openapi/unsatisfiable-schema` where it refuses every member a closed `Enum` lists,
      and `pass/enum-member-outside-bounds` where it refuses listed members. Golden spec: 2 examples,
      the ones above.
    - `pass/bounds-admit-no-value` draws where a model's member counts admit no object across its
      composition, as `Many: {allOf: [{$ref: Few}], minProperties: 3}` beside `Few: {type: object,
      maxProperties: 1}`, and once, at its least model, where a cycle of models composing one
      another does ([constraints](./constraints.md#constraints)). 4a7a384c9 draws neither.
  - **Codes**, disappearing:
    - `pass/discriminator-missing-variant` for a model's route to a type that is no subtype:
      corpus 4 to 0, the route kept verbatim as above. A union's route to a type that is no variant
      draws it still (corpus: 2).
    - `pass/name-collision` between a union's variant and an earlier one naming the same type: the
      repeated-variant finding reports the pair ([unions](./unions.md#a-type-listed-twice),
      [naming](./naming.md#names-one-scope-shares)). Probe: `oneOf: [{$ref: A}, {$ref: A}, {type:
      string}]` draws it at 4a7a384c9 and not at 97b71d9c1 (#2354).
  - **Messages**, to rematch what reads a finding's text:
    - A report of the member fold opens with the field and the models holding it, names the two
      declarations by place, the chosen one first, and each type as its source writes it, never by
      its ID (naming two disagreeing anonymous enums by their members rather than both as `"an
      enum"`): `field "id" of /components/schemas/Identified: .../allOf/1/properties/id and
      .../allOf/0/properties/id disagree: incompatible types string and integer; chose what
      .../allOf/1/properties/id says; .../allOf/0/properties/id is kept verbatim under Unmodeled`,
      where 4a7a384c9 wrote `declarations of field "id" disagree: incompatible types
      type/primitive/string and type/primitive/integer; kept what the declaration at
      .../allOf/1/properties/id says over the one at .../allOf/0/properties/id, which is kept
      verbatim under Unmodeled`. A report several models draw is said once, naming them, where it
      ended `; the same holds at each of N models composing both` (conformance
      `allof-conflicting-type`).
    - `openapi/cyclic-ref`'s message is rewritten from `cyclic $ref: the chain ... never reaches a
      schema` to `cyclic $ref: ... refer only to each other, by $ref or by an allOf of $refs alone,
      so none of them constrains a value; give one of them a type, properties or another constraint`
      (and the singular `refers only to itself` for a self-loop), across 23 corpus findings.
    - `openapi/degraded-construct` now writes `a node of kind "scalar"` where it wrote `"primitive"`
      for a scalar node.
- **0.76.0** — batched domain-standard renames across the IR schema and wire vocabulary:
  - **JSON member names**: `Server.description` → `docs` (`Server.Docs`),
    `Visibility.invisibleInEveryLifecycle` → `none` (`Visibility.None`),
    `AuthScheme.in` → `location` (`AuthScheme.Location`),
    `AuthScheme.scheme` → `httpScheme` (`AuthScheme.HTTPScheme`),
    `PropertyPath.in` → `location` (`PropertyPath.Location`),
    `Model.additional` → `additionalPropertiesMode` (`Model.AdditionalPropertiesMode`),
    `Model.requires` → `requiredProperties` (`Model.RequiredProperties`),
    `Pagination.inferred` → `isInferred` (`Pagination.IsInferred`), and
    `Discriminator.inferred` → `isInferred` (`Discriminator.IsInferred`).
  - **Wire enum values**: `AuthKindAPIKey` `"apiKey"` → `"api_key"`,
    `ValueNegativeInfinity` `"negative-infinity"` → `"negative_infinity"`,
    `UnmodeledReason` `"no_ir_home"` → `"unimplemented"` (`ReasonUnimplemented`), and
    `RelatedRole` `"chosen"` / `"decided"` → `"prevailing"` / `"affected_node"`
    (`RelatedPrevailing` / `RelatedAffectedNode`).
  - **Go IR type names** (recorded in `shape.golden.txt`, unchanged JSON structure):
    `MapT` → `Map`, `BigVal` → `DecimalLiteral`, `Field` → `ObjectField`, `Link` → `ExternalDoc`,
    `VersionedBool` → `VersionedRequired`, and `PatternProperties` → `PatternProperty`.
  - **Codes**, renamed with what draws each unchanged, so a triage rule or a filter naming an old one
    matches nothing:
    - `passes` findings: `pass/bounds-admit-no-value` → `pass/unsatisfiable-bounds`,
      `pass/default-outside-type` → `pass/invalid-default-value`,
      `pass/discriminator-unrouted-variant` → `pass/discriminator-unmapped-variant`,
      `pass/discriminator-variant-refuses-tag` → `pass/discriminator-tag-not-admitted`,
      `pass/enum-member-outside-bounds` → `pass/enum-value-out-of-bounds`,
      `pass/example-outside-type` → `pass/invalid-example-value`, and
      `pass/no-finite-value` → `pass/uninhabited-type`.
    - `irverify` violations: `ir/bigval-not-canonical` → `ir/decimal-literal-not-canonical`,
      `ir/bigval-not-numeric` → `ir/decimal-literal-not-numeric`,
      `ir/bigval-out-of-range` → `ir/decimal-literal-out-of-range`,
      `ir/bound-of-another-kind` → `ir/constraint-type-mismatch`,
      `ir/dangling-decided-node` → `ir/dangling-affected-node`,
      `ir/example-outcome-twice` → `ir/multiple-example-outcomes`,
      `ir/input-body-twice` → `ir/duplicate-input-body`,
      `ir/ir-version-absent` → `ir/missing-version`,
      `ir/ir-version-incompatible` → `ir/incompatible-version`,
      `ir/related-names-no-node` → `ir/affected-node-absent`, and
      `ir/version-label-repeated` → `ir/version-label-duplicate`.
    - OpenAPI compiler findings: `openapi/undecided-pagination` → `openapi/pagination-not-inferred`,
      `openapi/undecided-idempotency` → `openapi/idempotency-not-inferred`,
      `openapi/undecided-replacement` → `openapi/replacement-not-inferred`,
      `openapi/undecodable-source` → `openapi/parse-error`,
      `openapi/yaml-version-reading` → `openapi/yaml-version-mismatch`,
      `openapi/unread-dialect` → `openapi/unsupported-schema-dialect`,
      `openapi/unread-extension` → `openapi/unknown-extension`,
      `openapi/unwidened-nullable` → `openapi/nullable-not-applied`,
      `openapi/unhomed-construct` → `openapi/unmodeled-construct`,
      `openapi/untyped-link` → `openapi/unmodeled-link`,
      `openapi/partless-form-body` → `openapi/non-object-form-body`,
      `openapi/item-schema-on-document` → `openapi/item-schema-on-non-stream`,
      `openapi/unknown-key-budget` → `openapi/unknown-key-limit-exceeded`, and
      `openapi/unknown-key-entry-already-claimed` → `openapi/unmodeled-key-collision`. Each
      `openapi/validation/validation-<class>` is `openapi/validation/<class>`, and a bare
      `openapi/validation`, which an object the parser cannot build and an error its walk returns
      drew, is `openapi/validation/unreadable-object` and `openapi/validation/walk-failed`.
  - No ID form moves.
  - A consumer pinned to 0.75.0 refuses a 0.76.0 document on `irVersion`, and must update to the
    renamed JSON keys and enum spellings above.
