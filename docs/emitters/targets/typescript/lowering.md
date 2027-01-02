# TypeScript lowering table

TypeScript's normative lowering of each construct of the [lowering
table](../../refine/lowering-table.md). A row that says *no compiler produces one* is a listed fact
and degrades with its code ([what M3 lowers](../../milestones.md#what-m3-lowers)), and so, though a
compiler does produce one, does a decimal.

| IR construct | TypeScript |
|---|---|
| fixed-width `Primitive` (`int8`…`uint64`, `float32`, `float64`) | `number`, and `number \| bigint` for `int64` and `uint64` ([integers](types.md#integers)); a fraction or a value out of range is handed on |
| unbounded `Primitive` (`integer`, `number`, `float`) | `number`, marked `Inferred`; an integer a `number` does not hold arrives as a `bigint` whatever its type says ([integers](types.md#integers)); a configuration's row may type either `number \| bigint` |
| `decimal`, `decimal128` | `number`, with a warning `emitters/typescript/unsupported-decimal`: nothing decodes, so no position is known to ask for every digit, and one past a double's is lost, in a value sent back as well. The OpenAPI compiler produces one from `format: decimal`, which the golden spec never writes |
| `bool`, `string`, `bytes`, `url` | `boolean`; `string` for the other three, bytes as their base64 text |
| `uuid` | `string`, in the case it arrived in |
| `date`, `time`, `datetime`, `datetime_offset`, `duration` | `string`, the text as it arrived; the documentation of the use names its format |
| a primitive under an encoding with a row ([a row keyed by an encoding](../../contract/type-table.md#a-row-keyed-by-an-encoding)) | `string`, the text under that encoding, which the caller writes |
| `any`, `Any` | `unknown`: the value `JSON.parse` gives, each integer exact and a fraction to a double's precision; an object's integer-like names come first, as every JavaScript object orders them |
| nil `*TypeRef` | `void` |
| `Scalar{Base}` chain | no declaration: each use typed as the chain's root is ([scalars](../../refine/scalars.md)), and the chain's constraints checked there; nil base → `unknown` |
| `Model` (Base/Implements/Mixins) | an object type alias over `plan.Type.FlattenedProperties` ([models](models.md#the-models-type-alias)); `Implements` → an alias a value conforms to by its shape; a discriminated or `Abstract` base → a union of its subtypes ([unions](unions.md#a-polymorphic-base)); `Positional` → a tuple; a [free-form object](../../plan/types.md#a-free-form-object) → `{ [member: string]: unknown }`; a union along the composition → a union of `plan.Type.Composed`'s entries ([a model narrowing a union](unions.md#a-model-narrowing-a-union)) |
| anonymous decorator: a `Model` with only a `Base`, or a `Scalar` with neither `Constraints` nor `Encoding`, beside annotations ([decorators](../../refine/decorators.md)) | no declaration: each reference lowered as one to the first type along its `Base` that is not a decorator, its docs, deprecation and examples folded onto the carrier |
| `Model` whose `Base` is no model, not a decorator | a union base beside a property, mixin, required name, catch-all or discriminator of its own, the union of `plan.Type.Composed`'s entries, and one beside none of these an alias of the union ([a model narrowing a union](unions.md#a-model-narrowing-a-union)); any other base beside no property, catch-all or discriminator of its own, the base's type at each use; a map beside one, a [catch-all](models.md#catch-alls) of its value's type; anything else a diagnosed degrade |
| `AdditionalProperties` / `AdditionalPropertiesMode` | an index signature over the catch-all's type and each declared member's ([catch-alls](models.md#catch-alls)); one with a `Key` the same, its names the keys' text; `closed` → nothing, since an undeclared member is handed on |
| `Union` (four wire shapes, [unions](../../refine/unions.md#the-wire-shapes)) | a union of the variants' types, tagged ones narrowed by their tag, and `UnlistedVariant` on an open one; an inclusive one the same, its value the one object ([unions](unions.md)) |
| `Enum` open/closed/flags | a union of literal types, with `Unlisted<…>` on an open one ([enums](types.md#enums)); one member → its literal; an open one over `bool` as [the shared rule](../../refine/enums.md) has it, and one a configuration closes → its literals; flags → `number`, each bit in its documentation; no surviving member → `never`, or `null` where every reference is nullable; an effective `FallbackMember` is documented and never substituted |
| `List`/`Map`/`Tuple` | `T[]`; `{ [key: string]: V }`; a tuple, `[A, B?, ...C[]]`, its positions past `MinItems` optional; `List.Encoding` has no JSON form |
| `Literal` | its literal type at each use, a list a tuple of its elements' (`[]` for an empty one) and an object the object type of its members' |
| `External` | no compiler produces one: `unknown` with a warning; a row's type is a caller's own, imported, over the JSON value |
| `Property.Secret`, `Parameter.Secret`, `TypeCommon.Sensitive` ([redaction](../../refine/redaction.md)) | `[REDACTED]` in what the SDK writes ([what a redacted member shows](models.md#redacted-members)): events, hooks and failures' text; the member keeps its type, and its documentation says that printing it shows it |
| `Operation.Stability`, `OperationGroup.Stability` ([stability](../../operations/stability.md)) | a sentence in the method's documentation naming the tier and what it means |
| `Deprecation{Message, ReplacedBy}` ([deprecations](../../refine/deprecation.md)) | an `@deprecated` tag with the shared text on each alias, member and method, which 6.0.3 reports at an import, a use of the type, a call and a read; a member written in an object literal, a positional argument and an enum's member, which nothing reports or no tag can mark, named in the documentation of what holds them; a replacement an `{@link}`; no rewrite |
| `Visibility` sets | an alias per `ProjectedShape.NameSuffix`, `UserCreate`, holding each member a shape a caller writes leaves out as `?: never`, but the tags and the names [the rule](models.md#a-shape-per-lifecycle) leaves out, so a value read is refused; `export type UserCreate = User` where `ProjectedShape.IsReadAlias` is set |
| `Required` ⊥ `Nullable` ⊥ `Presence` | `name: T`, `name: T \| null`, `name?: T`, `name?: T \| null` ([optionality](models.md#optionality)); protobuf's explicit presence is `name?: T` |
| `Constraints` | a function `validate<Type>` for each type a caller builds, a bound stated or not, returning what fails ([constraints](../../refine/constraints.md)), and over an untagged union running the checks of each variant that admits the value ([recognition](../../refine/unions.md#variant-identity-and-recognition)), passing when one's do; a pattern compiled with the `u` flag, as each of the golden spec's 159 does, and one that does not compile dropped with a warning; left out of the first slice with `emitters/typescript/unsupported-constraints` |
| `Discriminator{Mapping→ID}` | the tag a literal type in each variant, which `switch` narrows by; no dispatch and no factory, since nothing decodes ([the tag](unions.md#the-tag)); `DecodeOnlyRoutes` named in the union's documentation, adding nothing to the type; `Default` is documented |
| `Pagination` (PropPaths) | a second method returning `Pager<Item, Page>`, whose `items()` and `pages()` are `AsyncIterable`s ([pagination](operations.md#pagination)) |
| `Streaming` + `StreamDetail` | a method per shape offered, returning a `Stream<T, H>` that is an `AsyncIterable` ([streaming](operations.md#streaming)) |
| `LongRunning` | no compiler produces one: the start's plain method, with `emitters/typescript/unsupported-long-running`; designed as a `Poller<T>` with `poll()` and `pollUntilDone()` ([long-running operations](../../operations/long-running.md)) |
| `OneWay` | no compiler produces one: a method returning `Promise<void>` |
| `HTTPBinding.Inbound` ([operations the API sends](../../operations/inbound.md)) | no client method; a `Receiver` with a parse method each, over the web's `Request` and `Response` ([operations the API sends](operations.md#operations-the-api-sends)) |
| `Channel`/`Message`/`MessageBinding` | no compiler produces one: `emitters/typescript/unsupported-binding` |
| `ErrorCase{Fault, Retryable}` | a thrown class of the runtime per error class, under `ClientError` or `ServerError`; declared facts win over policy ([failures](errors.md)) |
| `Response` beside the primary (`plan.Operation.OtherResponses`) | one read as `Return` returned as the primary; no body → `undefined` in the return; another body, or one that is not JSON → a thrown `OtherResponseError` ([return shapes](returns.md)) |
| `Auth` OR-of-ANDs | `auth` of the client's options, a member per scheme under the scheme's own name; the first option whose schemes are all configured is sent; with none, a `RefusedError` naming them and nothing sent ([auth](operations.md#auth)) |
| `Value{Number DecimalLiteral, Constructor, Ref, symbol}` | text of the documentation: a default is documented and never sent; an integer a `number` does not hold ([integers](types.md#integers)), an enum's member among them, written as a `bigint` literal, `9007199254740993n`; a constructor or a symbol draws `emitters/typescript/unsupported-value` |
| `Naming{Canonical}` | types, methods and arguments cased by `ident.Render`; a member, a request's field, an enum's value and a tag never rendered, each its wire text, quoted where it is no identifier ([naming](naming.md)) |

## The step list in TypeScript

The steps of the [canonical list](../../refine/steps.md) whose result the table above does not show.
Those that build a decoder's or an encoder's body build none here.

| Step | Lowers to |
|---|---|
| `LowerDiscriminators` | the variant intersected with its tags where no required member of its own states the one tag; no codec, no factory |
| `ExtractInterfaces` | an alias for each type an `Implements` names; none for a client, since `Pick` over its class serves a caller's test |
| `BuildRequests` | an `Operation` record the runtime reads, and the operation's `Params` type |
| `LowerPagination` | the pager's method and its `ReturnPager` record |
| `PlaceDeclarations` | an entry of the package per unit, a file per group inside it |
| `ComputeImports` | one namespace import per file read, `import type * as models`, so no imported name meets a declared one |
