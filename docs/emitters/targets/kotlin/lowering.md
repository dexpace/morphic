# Kotlin lowering table

Kotlin/JVM's normative lowering of each construct of the [lowering
table](../../refine/lowering-table.md). Where Multiplatform lowers one otherwise is in
[Multiplatform](multiplatform.md#constructs-lowered-otherwise).

| IR construct | Kotlin/JVM |
|---|---|
| fixed-width `Primitive` (`int8`…`uint64`, `float32`, `float64`) | `Byte`…`Long`, `UByte`…`ULong`, `Float`, `Double`, an integer through the runtime's serializer, which reads by value ([integers](types.md#integers)) |
| unbounded `Primitive` (`integer`, `number`, `float`) | `Long`, `Double` by the built-in type-table rows ([type table](../../contract/type-table.md)), marked `Inferred`; exact where a row maps them so, `BigInteger` or `BigDecimal` |
| `decimal`, `decimal128` | `BigDecimal` |
| `bool`, `string`, `bytes`, `url` | `Boolean`, `String`, the runtime's `Bytes` through its base64 serializer ([bytes](types.md#bytes)), `String` |
| `uuid` | `java.util.UUID` ([type-table rows](types.md#type-table-rows)) |
| `date`, `time`, `datetime`, `datetime_offset`, `duration` | `LocalDate`, `LocalTime`, `LocalDateTime`, `OffsetDateTime`; the runtime's ISO 8601 `Duration` |
| a primitive under an encoding with a row ([a row keyed by an encoding](../../contract/type-table.md#a-row-keyed-by-an-encoding)) | the primitive's own type, under the runtime's serializer for that encoding as the row's `Codec`: `Bytes` for `base64url`, `OffsetDateTime` for `http-date` |
| `any`, `Any` | `JsonElement`, through a codec writing each number as the text it holds ([a JSON value](types.md#a-json-value)) |
| nil `*TypeRef` | `Unit` |
| `Scalar{Base}` chain | no declaration: each use typed by the row of the chain's root and encoding, its constraints checked there ([a scalar](types.md#a-scalar)); nil base → a final class over the wire form |
| `Model` (Base/Implements/Mixins) | a final class with `Base` and `Mixins` flattened in, built through a `Builder` that copies the collections it is given ([models](models.md#the-model-class-and-its-builder)), recording how deep it nests and how many values it holds ([nesting](models.md#nesting)); `Implements` → interface; discriminated or abstract base → sealed interface; `Positional` → the class with a serializer writing its properties by index; a [free-form object](../../plan/types.md#a-free-form-object) → `Map<String, JsonElement>`; a union along its composition, in `plan.Type.Unflattened`, lowered as [inheritance](../../refine/models.md#inheritance) lowers a model composing one |
| anonymous decorator: a `Model` with only a `Base`, or a `Scalar` with neither `Constraints` nor `Encoding`, beside annotations ([decorators](../../refine/decorators.md)) | no declaration: each reference lowered as one to the first type along its `Base` that is not a decorator, its docs, deprecation and examples folded onto the carrier |
| `Model` whose `Base` is no model, not a decorator | a union base beside a property, mixin, required name, catch-all or discriminator of its own lowered as [inheritance](../../refine/models.md#inheritance) lowers a model composing one; any other base beside no property, catch-all or discriminator of its own typed at each use as that base is, as a scalar over it would be, its constraints, docs and examples binding the position; anything else a diagnosed degrade |
| `AdditionalProperties` / `AdditionalPropertiesMode` | a catch-all `Map` filled by a serializer that reads the whole object, each name read and written through the key's text serializer where `Key` is set; `@JsonIgnoreUnknownKeys` on every other model but one `plan.Type.Closed` marks ([unknown members](models.md#unknown-members)) |
| `Union` (four wire shapes, [unions](../../refine/unions.md#the-wire-shapes)) | sealed interface + one wrapper class per variant, with a factory for each on its companion + a `KSerializer` per wire shape; `AllowsUnknown` → an `Unknown` fallback; an inclusive `anyOf` → a class with a nullable property per variant ([unions](unions.md)) |
| `Enum` open/closed/flags | open, which each is by default → a final class with a constant per surviving member, over the value type, or over the wire text where Kotlin writes no `const val` of it, and over `bool` no declaration, each use `Boolean`; flags → a final class over an integer with a constant per listed member, an open one keeping a bit no member names; closed → `@Serializable enum class`, `@SerialName` on a `string` one holding each surviving value once and having no effective `FallbackMember`; no surviving members → an `enum class` with no entries, or `Nothing?` at each use of an anonymous one referenced only as nullable; every one without `@SerialName` coded by a generated `KSerializer`; a member the enum's bounds refuse has no constant, bar a flags one's ([enums](types.md#enums)) |
| `List`/`Map`/`Tuple` | `List<T>`/`Map<K, V>`, a typed key coded as its text ([integers](types.md#integers))/a class with a positional serializer (nullable past `MinItems`, `Rest` → trailing `List`) |
| `Literal` | a `const val` in an `object` named for the literal, `object Kind { const val VALUE = "user" }`, so it takes a type's name and leaves the unit's top-level names to types; an `object` for a non-primitive value |
| `External` | the type-table row for its `Identity`; no row → diagnostic |
| `Property.Secret`, `Parameter.Secret`, `TypeCommon.Sensitive` ([redaction](../../refine/redaction.md)) | `[REDACTED]` in the holder's `toString` and a sensitive enum's or model's own, in logging hooks and in exception messages, the runtime throwing its own failure with the redacted URL and holding of a library's exceptions only their classes' names and frames ([a transport's failure](errors.md#a-transports-failure)) |
| `Operation.Stability`, `OperationGroup.Stability` ([stability](../../operations/stability.md)) | KDoc naming the tier and what it means, and an opt-in annotation per tier ([stability](operations.md#stability)) |
| `Deprecation{Message, ReplacedBy}` ([deprecations](../../refine/deprecation.md)) | `@Deprecated` at level `WARNING` on each declaration the entity lowers to, its message the shared text with each replacement as Kotlin spells it in plain text; a builder's property marked as the model's is, which draws the warning where a caller sets it; an enum entry's text in its enum's KDoc too, since Kotlin 2.4.0 shows no use of a deprecated entry in another module; a path parameter's text in its method's KDoc and a required member's in its class's, since `@Deprecated` does not apply to a value parameter; `replaceWith` only where [the shared conditions](../../refine/deprecation.md#each-replacement) hold; the KDoc linking each replacement |
| `Visibility` sets | a class per `ProjectedShape.NameSuffix`, a `typealias` of the type's own, in the file of that class, where `ProjectedShape.IsReadAlias` is set ([visibility shapes](models.md#visibility-shapes)); a patch shape → optional ([plan.Type](../../plan/types.md#what-a-patch-relaxes)) |
| `Required` ⊥ `Nullable` ⊥ `Presence` | `T` / `T?` left out when null / `T?` written as null / runtime `Optional<T?>` ([optionality](models.md#optionality)); collapse → diagnostic |
| `Constraints` | a generated `validate()` a caller runs, covering `Enum.Constraints` and a model's composed `ir.PropertyCountBounds` and returning its failures ([validation](models.md#validation)); unrepresentable regex → diagnostic |
| `Discriminator{Mapping→ID}` | tag-dispatch `KSerializer` that reads the wire key first, routing by `Mapping`, then `DecodeOnlyRoutes` (decode-only), then recognition, then `Default`, compares a tag carried as a number by value ([unions](../../refine/unions.md#discriminators)), and writes each variant's tag from `Mapping` alone ([unions](unions.md#discriminators)) |
| `Pagination` (PropPaths) | the operation's own method, and a second returning a `Pager<Item, Page>`, its `items()` and `pages()` each a `Flow` ([pagination](operations.md#pagination)); item unwrap from plan; pacing from policy |
| `Streaming` + `StreamDetail` | a method per shape offered; `Flow` of elements received, a send channel for a client stream, and an `onHeaders` callback given the response's declared headers before the first element ([streams](operations.md#streams)); no frame for an `Initial` over HTTP, its response members reaching `onHeaders`; direction from core, framing from plan |
| `LongRunning` | poller with `suspend` `poll()`/`pollUntilDone()`; result from `ResultPath`; pacing from policy |
| `OneWay` | `suspend` function returning `Unit`, no response binding |
| `HTTPBinding.Inbound` ([operations the API sends](../../operations/inbound.md)) | no client method; a `Receiver` class with a parse method each over the runtime's `InboundRequest`, all of it handed to `verify` beside the `InboundCheck` saying what it takes the place of, `allowUnauthenticated` admitting an operation declaring no security and an alternative naming no scheme, `maxBodyBytes` the bound the caller's server reads a body to, and a type per declared response whose `encode()` returns an `OutboundResponse` ([operations](operations.md#operations-the-api-sends)) |
| `Channel`/`Message`/`MessageBinding` | the plan's `Message` binding → channel client + send/receive + reply routing (messaging target), over `Flow` |
| `ErrorCase{Fault, Retryable}` | `ApiException` carrying an `ApiFailure`, a runtime tree by fault then error class (`ClientException` → `NotFoundException`), `e.body(T::class)` for the body ([failures](errors.md)); declared facts win over policy |
| `Response` beside the primary (`plan.Operation.OtherResponses`) | one read as `Return` returned as the primary; no body → `T?`, or a `Flow` that ends; another body, or a body that does not decode → `OtherResponseException`, outside `ApiException`; a 2xx the document does not list read as `Return` ([return shapes](returns.md)) |
| `Auth` OR-of-ANDs | `Authenticator` + per-scheme configuration; priority order; a scheme of kind `unresolved` takes the caller's `Authenticator`, and unconfigured with no other option throws an exception naming the scheme, nothing sent ([auth](../../operations/auth.md#unresolved-schemes)); a parameter in the slot of a scheme the operation's options name is no property of the request type ([auth](../../operations/auth.md#a-parameter-in-a-credentials-slot)) |
| `Value{Number DecimalLiteral, Constructor, Ref, symbol}` | literals built from the decimal text, never a `Double` literal; `Constructor` → call; `symbol` → string explicitly; a `Default` documented, never sent |
| `Naming{Canonical}` | cased by `ident.Render` under Kotlin's roles; a name with no words named by its characters, an identifier holding a character the lexer does not know written in backticks, one that would begin with a digit or a mark led by its role's word, and a break letter case cannot mark written `_` ([naming](../../refine/naming.md)); a type's, a variant's and a method's shortened past the length cap; a unit's package segment, module and artifact rendered as Go renders a package, in ASCII ([a unit's name](naming.md#a-units-name)); hard keywords in backticks, every other reserved name a trailing underscore, and, an import's name aside, never a collision's suffix ([reserved names](naming.md#reserved-names)); collisions ID-keyed, and reported where the words differ; each reference begun by a name its file gives at its top level ([imports](naming.md#imports)) |

## The step list in Kotlin

What each step of the [canonical list](../../refine/steps.md) builds of the [target
AST](overview.md#the-target-ast), where the table above does not say. A step M3a leaves out reports
its construct's coded degrade ([milestones](../../milestones.md)).

| Step | Builds |
|---|---|
| `LowerModels` | a final class, its `Builder`, `copy`, `equals`, `hashCode`, `toString` and companion, each body its record |
| `ProjectVisibilityShapes` | the same for each shape, or a `typealias` in its type's file |
| `LowerOptionality` | each property's type and default, and `@EncodeDefault(NEVER)` on an optional one |
| `LowerEnums` | a class with its constants and `ReadEnum` and `WriteEnum`, an `enum class`, or no node for an open one over `bool` |
| `ExtractInterfaces` | an interface for each type an `Implements` names; none for a client, whose `Transport` a caller's test replaces |
| `BuildRequests` | a request class for each operation with an input beyond its path, and the bindings of each `SendRequest` |
| `LowerPagination` | the pager's method and its `WalkPages`, M3c |
| `LowerErrors` | the error entries of each `SendRequest` |
| `LowerConstraints` | `validate()`, M3b |
| `PlaceDeclarations` | a package for each unit, a Gradle module too under a split, and a file for each top-level class |
| `ComputeImports` | each file's imports by qualified name, and the `@file:OptIn` its declarations need |
