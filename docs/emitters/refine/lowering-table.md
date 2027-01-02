# The lowering table

The complete emitter acceptance surface is the [IR design](../../ir/README.md)'s type, service and
protocol documents; this table is its condensed normative list: every construct a target answers,
and the wire truth each lowering must preserve. Each target's table gives its lowering of every row
under the same first column ([Go](../targets/go/lowering.md),
[TypeScript](../targets/typescript/lowering.md),
[Kotlin](../targets/kotlin/lowering.md)), which `TestEmitterDocs_EveryTargetAnswersEveryConstruct`
holds. Every row must have an emit path or a diagnosed degrade on each target; a missing row is an
IR bug (INV9), not a compiler change.

| IR construct | Wire truth preserved |
|---|---|
| fixed-width `Primitive` (`int8`…`uint64`, `float32`, `float64`) | an integer's value, read in any spelling of it and written as plain digits ([type table](../contract/type-table.md#an-integer-row-reads-a-number-by-its-value)) |
| unbounded `Primitive` (`integer`, `number`, `float`) | every digit, when exact; an `integer`'s value as a fixed-width one's |
| `decimal`, `decimal128` | every digit |
| `bool`, `string`, `bytes`, `url` | bytes as base64 text, where `kotlinx.serialization`'s own `ByteArray` serializer writes an array of numbers; a URL's text, never re-serialized from a parsed form |
| `uuid` | canonical text |
| `date`, `time`, `datetime`, `datetime_offset`, `duration` | the offset a timestamp was written with; a duration's years and months, which neither Go's own duration nor Java's holds |
| a primitive under an encoding with a row ([a row keyed by an encoding](../contract/type-table.md#a-row-keyed-by-an-encoding)) | the spelling its encoding names, `-_8=` and never `+/8=` under `base64url`; under an encoding with no row, the wire form as the caller gave it |
| `any`, `Any` | the value, its members in order and each number's text; decoding into Go's `any` would turn each number into a `float64`, and a JavaScript object lists integer-like names first and holds a fraction to a double's precision |
| nil `*TypeRef` | — |
| `Scalar{Base}` chain | encoding triple; the root's codec |
| `Model` (Base/Implements/Mixins) | `WireID` order; over a union it narrows, each variant's members and tag beside the model's own ([inheritance](models.md#inheritance)) |
| anonymous decorator: a `Model` with only a `Base`, or a `Scalar` with neither `Constraints` nor `Encoding`, beside annotations ([decorators](decorators.md)) | — |
| `Model` whose `Base` is no model, not a decorator | over a union it narrows, each variant's members and tag beside the model's own ([inheritance](models.md#inheritance)) |
| `AdditionalProperties` / `AdditionalPropertiesMode` | pattern channel |
| `Union` (four wire shapes, [unions](unions.md)) | `WireName`/`WireID` per variant; an unknown variant's value; every variant an inclusive union's value admits |
| `Enum` open/closed/flags | member `WireName`; each member's wire form, compared as JSON compares values ([a member on the wire](enums.md#a-member-on-the-wire)) |
| `List`/`Map`/`Tuple` | packed/expanded |
| `Literal` | — |
| `External` | — |
| `Property.Secret`, `Parameter.Secret`, `TypeCommon.Sensitive` ([redaction](redaction.md)) | the value on the wire, untouched |
| `Operation.Stability`, `OperationGroup.Stability` ([stability](../operations/stability.md)) | — |
| `Deprecation{Message, ReplacedBy}` ([deprecations](deprecation.md)) | — |
| `Visibility` sets | the members each shape's declaration holds and requires, a `PATCH` body's as its schema states them unless it is a patch shape ([plan.Type](../plan/types.md#what-a-patch-relaxes)) |
| `Required` ⊥ `Nullable` ⊥ `Presence` | — |
| `Constraints` | numeric bounds as decimal |
| `Discriminator{Mapping→ID}` | discriminator wire key |
| `Pagination` (PropPaths) | path-based item/cursor read |
| `Streaming` + `StreamDetail` | frame boundaries; per-event content-type |
| `LongRunning` | monitor/final-state channel |
| `OneWay` | — |
| `HTTPBinding.Inbound` ([operations the API sends](../operations/inbound.md)) | the request's bytes as they arrived, checked before they decode |
| `Channel`/`Message`/`MessageBinding` | address/correlation paths |
| `ErrorCase{Fault, Retryable}` | status→kind map; an error's raw body |
| `Response` beside the primary (`plan.Operation.OtherResponses`) | the status; the body as it arrived |
| `Auth` OR-of-ANDs | — |
| `Value{Number DecimalLiteral, Constructor, Ref, symbol}` | — |
| `Naming{Canonical}` | `WireName`/`WireID` never cased |
