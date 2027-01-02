# Morphic IR design

The intermediate representation is the single contract between spec compilers and generator
emitters. These documents specify every node in the model and the semantics of the hard cases. The
pipeline around it is defined in [`architecture.md`](../architecture.md); the capability analysis it
is designed against is [`ir-spec-matrix.md`](../ir-spec-matrix.md); the evidence base is
[`prior-art.md`](../prior-art.md). How a source format lowers into the IR is stated under
[`docs/compilers/`](../compilers/openapi.md), a format at a time.

Type sketches are written as Go because the implementation will be Go, but these documents are the
spec — field names and shapes in them are normative, receiver methods and helpers are not.

## Where each part lives

**The document and its identity**

| Document | Owns |
|---|---|
| [document](./document.md) | `Document`: the root, its registries and the API's own metadata |
| [ir-version](./ir-version.md) | `IRVersion`: what moves it, names and `Unmodeled` keys included, what a consumer does on a mismatch, and how a bump lands |
| [version-history](./version-history.md) | What each generation changed, and what a consumer of the one before it sees |
| [identity](./identity.md) | IDs: the grammar, each class of ID, what holds across revisions, and what `irverify` holds them to |
| [naming](./naming.md) | `Naming`: source name, neutral word sequence, hint and aliases, and the names one scope shares |
| [provenance](./provenance.md) | `Provenance` and `Diagnostic`: where a node or a finding came from |
| [consumers](./consumers.md) | What a consumer other than an emitter relies on: what it finds, identity across revisions, what to pin, which `Unmodeled` keys hold still, size |

**Types**

| Document | Owns |
|---|---|
| [type-graph](./type-graph.md) | `TypeKind`, `TypeCommon` and `TypeRef` |
| [primitives](./primitives.md) | `Primitive`, `PrimitiveKind`, the offsets the time kinds hold, and containment between kinds |
| [scalars](./scalars.md) | `Scalar`, and the alias a position hoists over a shared target |
| [models](./models.md) | `Model`, `Discriminator`, composition, the flattening and the shapes of a model narrowing a union |
| [unions](./unions.md) | `Union`, `Variant` and tag modes |
| [enums](./enums.md) | `Enum`, `EnumMember`, member identity, and the union of strings that becomes an `Enum` |
| [containers](./containers.md) | `List`, `Map`, `Tuple`, `Literal`, `External`, `Any` |
| [properties](./properties.md) | `Property` and `Visibility` |
| [constraints](./constraints.md) | `Constraints`, `Encoding`, `XMLHints` |
| [values](./values.md) | `Value`, `DecimalLiteral`, the typed-data channel and value matching (`ir.MatchResult`) |
| [derived-facts](./derived-facts.md) | What `ir/irfacts` derives: subtypes, exposed properties, composition reach, usage, recursion, correlation keys, owner paths |

**The service layer**

| Document | Owns |
|---|---|
| [services](./services.md) | `Service`, `OperationGroup`, `ResourceInfo` |
| [operations](./operations.md) | `Operation`, `Parameter` |
| [payloads](./payloads.md) | `Payload`, `Content`, `PartEncoding`, `FileInfo`, `ContentStream` |
| [responses](./responses.md) | `Response`, `Header`, `ErrorCase`, `OperationLink`, and how a status is classed |
| [interaction-patterns](./interaction-patterns.md) | `Pagination`, `LongRunning`, streaming |
| [auth](./auth.md) | `AuthScheme`, `OAuthFlow`, `AuthRequirement` |
| [servers](./servers.md) | `Server`, the registry and the scopes that name it |
| [availability](./availability.md) | `Availability`, the API's version timeline |

**Protocol bindings**

| Document | Owns |
|---|---|
| [bindings](./bindings.md) | `OperationBindings` |
| [http-binding](./http-binding.md) | `HTTPBinding`, `HTTPParamBinding`, webhooks |
| [rpc-binding](./rpc-binding.md) | `RPCBinding` |
| [messaging](./messaging.md) | `MessageBinding`, `Reply`, `Channel`, `Message` |
| [graphql-binding](./graphql-binding.md) | `GraphQLBinding` and GraphQL's lowering conventions |
| [otp-binding](./otp-binding.md) | `OTPBinding` and Erlang/OTP's lowering conventions |

**What stays outside the typed model**

| Document | Owns |
|---|---|
| [annotations](./annotations.md) | `Docs`, `Deprecation`, `Example`, how prose names a type, and where a declaration of one lives |
| [unmodeled](./unmodeled.md) | `Unmodeled`, `RawConfig`, reasons, key scoping and promotion |
| [boundaries](./boundaries.md) | What the IR declines to model: validation-only keywords, degraded lowerings, exclusions |

[open-questions](./open-questions.md) records what is undecided. The lowering each format without a
compiler is planned to follow is [`planned-lowerings.md`](../compilers/planned-lowerings.md).

## Words

These documents, and the compilers' rules that cite them, give each term below one fixed sense, and
the last column names the word they still write for it. Where a sentence uses that word in the
term's sense, a change that edits the sentence writes the term; the word's other uses are plain
English and stay. A change that needs a new term adds it here, to the Words table opening
the [OpenAPI compiler's rules](../compilers/openapi.md), or to the [emitter
glossary](../emitters/README.md#words) using standard compiler, type-system, OpenAPI, JSON Schema,
or Go terminology.

| Term | Meaning | Still written |
|---|---|---|
| type node | A `TypeDef` entry stored in `Document.Types`, of any `TypeKind`. A node in a parsed YAML/JSON AST is always a *YAML node*. | node |
| matches | Of a type and a value: the type accepts a `Value` that satisfies its kind and constraints (`ir.ValueChecker`). | admits |
| match result | The tri-state `ir.MatchResult` returned by `ir.ValueChecker`: valid, invalid, or unknown where a fact the checker does not read might decide ([values](./values.md#admission-answers)). | answer |
| owner path | The names that together name an anonymous type: its owner's first, such as a declared type or an operation, and its own position last, each one *step* ([derived facts](./derived-facts.md#owner-paths)). | |
| alias chain | The sequence of `Scalar` nodes traversed from a `Scalar` by following `Base` while each node is a `Scalar` with a non-empty `Base` ([scalars](./scalars.md#aliases)). | |
| chain target | The first non-alias node reached at the end of an alias chain: the underlying type the chain resolves to. | chain's end |
| Unmodeled entry | One key-value entry in an `Unmodeled` map, carrying its raw JSON payload, `UnmodeledReason`, and `Provenance` ([unmodeled](./unmodeled.md#what-an-entry-carries)). In a compiler's rules it is written in full, since an *entry* alone is an `allOf` element there. | entry |
| typed field, unimplemented | A structured IR field representing a source-format capability. A capability without a typed field yet is preserved verbatim in `Unmodeled` under `ir.ReasonUnimplemented` (`"unimplemented"`). | home, holds |
| prevailing, affected node | When declarations conflict, a diagnostic's `Related` entries tag the prevailing declaration with `ir.RelatedPrevailing` (`"prevailing"`) and each affected entity with `ir.RelatedAffectedNode` (`"affected_node"`). | chosen, decided |
| intersection | Conjoined constraints, as in JSON Schema's `allOf`. The IR has no intersection type node ([boundaries](./boundaries.md#deliberate-exclusions)). | |

## Design rules

1. **Union of capabilities.** The IR is designed against everything any supported spec can express
   (`ir-spec-matrix.md`). An emitter may ignore a capability; a compiler must never drop one, so a
   construct the IR has no place for yet is kept verbatim under `unimplemented`
   ([unmodeled](./unmodeled.md)). Only compilers are staged over time, and the surface they are
   designed against is a goal rather than a finished state: a later compiler is meant to fill fields
   rather than add them, and where one encounters a gap, closing it is a change of the schema, versioned
   as [ir-version](./ir-version.md) says (architecture.md §2.5).
2. **Un-lowered.** Composition, unions, visibility, discriminators, encodings, and streaming stay
   in source-semantic form. Flattening and language fitting happen in emitters.
3. **Stable IDs, flat registries.** All named entities live in flat, ID-keyed registries and
   reference each other by ID. No node embeds another named node. Recursive types need no special
   handling; renames never break references.
4. **Three-plus-one naming.** Every nameable carries: the original source name, an IR canonical
   name, a wire name, and (where the format has one) a numeric wire ID. Language casing is never
   stored.
5. **Serializable.** The whole document round-trips through JSON deterministically (maps are
   emitted in sorted-key order; slices preserve source order). In memory it reads as the tree its
   JSON encodes: a pointer, slice or map may be shared, and is then written once per place that
   holds it, but none may hold itself, which has no encoding. `irverify` reports one that does
   (`ir/cyclic-structure`). The codec refuses only bytes that would be ill-formed, ambiguous or
   not this generation's: a string that is not UTF-8, an object naming one member twice, and on
   reading a value the schema does not define, such as an unknown member, a type with no kind or a
   number where a string goes, or an absent or foreign `irVersion` ([ir-version](./ir-version.md)).
   A plain `bool` is written even when false, so a reader sees each flag's value without knowing
   its default; `Value.Bool` alone is left out at false, since a value's `kind` names its type and
   every payload member of a `Value` is left out when zero
   (`TestIR_EveryBooleanIsWrittenWhenFalse`). A decode reads the document alone: a member it
   leaves out is zero whatever the destination held
   (`TestDocument_UnmarshalReadsTheDocumentAlone`), and a refused one writes nothing
   (`TestDocument_UnmarshalLeavesARefusedReceiverAsItWas`). Every other invariant is `irverify`'s:
   a document breaking one, such as an `IDSpaces` kind declared with no namespace, encodes and
   decodes as it is, bar a structure holding itself, above,
   and a nil type (`ir/nil-type`), which encodes as `null` and so reads back as a type with no kind.
   Refusing more in the codec would be a second reader of each invariant to keep in step with
   `irverify`, and a document breaking one could no longer be written out to see what broke.
6. **Provenance everywhere.** Every node records where it came from and whether it was declared
   or inferred.

## Go representation of closed sums

Go has no sum types; the IR uses sealed interfaces with unexported marker methods, one concrete
struct per kind, and a `Kind()` accessor for switch-dispatch:

```go
type TypeDef interface {
    typeDef()          // sealed
    Kind() TypeKind
    Common() *TypeCommon
}
```

JSON encoding of sums uses an adjacent `kind` tag (`{"kind": "model", ...}`). Exhaustiveness is
enforced by a `switch`-completeness test over `TypeKind` values (the oagen `assertNever` lesson,
adapted to Go). Nothing is generated: the test iterates a hand-written kind list, and a second test
holds that list to the kinds the `ir` sources declare.

## Citing these documents

Name a document by its path from the repository root, and a section by its heading's anchor:
`docs/ir/models.md#the-flattening`. A Markdown page links instead, as these do. A citation carries
no section number, so a section can move within its document without touching what cites it, and
`TestDocuments_LinksResolve` holds a citation to a document and a heading, so a section that moves
further fails until its citations follow.

## Former section numbers

These documents were one page, and issues, pull requests and commit messages from that time cite it
by section number. §3, §5 and §7 held no text of their own, so a citation of one means its
subsections.

| Section | Now |
|---|---|
| §1 | [Design rules](#design-rules) |
| §2 | [document](./document.md) |
| §2.1 | [ir-version](./ir-version.md), [version-history](./version-history.md) |
| §3.1 | [identity](./identity.md) |
| §3.2 | [naming](./naming.md) |
| §3.3 | [type-graph](./type-graph.md#type-references) |
| §4 | [type-graph](./type-graph.md) |
| §4.1 | [primitives](./primitives.md) |
| §4.2 | [scalars](./scalars.md) |
| §4.3 | [models](./models.md) |
| §4.4 | [unions](./unions.md) |
| §4.5 | [enums](./enums.md) |
| §4.6 | [containers](./containers.md) |
| §4.7 | [boundaries](./boundaries.md#validation-only-constructs) |
| §4.8 | [boundaries](./boundaries.md#degraded-constructs) |
| §4.9 | [derived-facts](./derived-facts.md) |
| §4.10 | [annotations](./annotations.md#decorators) |
| §5.1 | [properties](./properties.md) |
| §5.2 | [properties](./properties.md#visibility) |
| §5.3 | [constraints](./constraints.md) |
| §5.4 | [constraints](./constraints.md#xml-hints) |
| §6 | [values](./values.md) |
| §7.1 | [services](./services.md) |
| §7.2 | [operations](./operations.md), [payloads](./payloads.md), [responses](./responses.md) |
| §7.3 | [interaction-patterns](./interaction-patterns.md) |
| §8 | [bindings](./bindings.md) |
| §8.1 | [http-binding](./http-binding.md) |
| §8.2 | [rpc-binding](./rpc-binding.md) |
| §8.3 | [messaging](./messaging.md) |
| §8.4 | [graphql-binding](./graphql-binding.md) |
| §8.5 | [otp-binding](./otp-binding.md) |
| §9 | [auth](./auth.md) |
| §10 | [servers](./servers.md) |
| §11 | [availability](./availability.md) |
| §12 | [annotations](./annotations.md), [unmodeled](./unmodeled.md) |
| §12.1 | [annotations](./annotations.md#one-structural-home-per-declaration) |
| §12.2 | [annotations](./annotations.md#what-a-reference-carries-down) |
| §13 | [provenance](./provenance.md) |
| §14 | [`planned-lowerings.md`](../compilers/planned-lowerings.md) |
| §15 | [boundaries](./boundaries.md#deliberate-exclusions) |
| §16 | [open-questions](./open-questions.md) |
