# Enums

Part of the [IR design](./README.md). Enumerations, how a member is identified, the bounds an enum
holds, why a count never decides the kind, and the union of strings that becomes one.

```go
type Enum struct {
    TypeCommon
    ValueType PrimitiveKind // string | int32 | int64 | float64 …
    Members   []EnumMember
    Closed    bool          // false = open/extensible: unknown values must be representable
    Flags     bool          // bitfield semantics
    FallbackMember string   // wire name of the member to substitute when an unknown value is read
                            // (Avro enum `default` symbol); "" = none
    Constraints *Constraints // the bounds written of the kind ValueType holds (below); nil = none
}

type EnumMember struct {
    ID         EnumMemberID // e/<enum's namespace>/<enum's path>/<key>, keyed by the value held,
                            // and /<n> after it on the n-th holder of one value
    Name       Naming
    Value      Value        // typed value, of a kind ValueType takes
    WireName   string       // serialized form when it differs from Value (rare)
    Docs       Docs
    Deprecation *Deprecation
    Availability *Availability // members appear/disappear across versions (TypeSpec @added on EnumMember)
    Examples   []Example
    Unmodeled  Unmodeled
}
```

`Closed` defaults per source semantics: JSON Schema enums are closed; Smithy enums are open;
protobuf enums are open or closed **per file syntax / editions feature** (proto2 closed, proto3
open, editions `enum_type` per enum) — the compiler lowers the *resolved* value. Emitters that
can't express open enums (plain Go consts, TS string literals) lower via their refiners — the
bit must survive to that point (Kiota's string-only closed enums are the counterexample).
Duplicate member values are legal (protobuf `allow_alias`); slice order preserves which name is
canonical for serialization, and the validate pass must not reject them.

## Member identity

A member's `ID` is keyed by the value it holds, never by its name or its position: `a-b` and `a_b`
render from the same words and are still two members, and reordering a list that holds each value
once renames none. The key is one RFC 6901 token, `<tag>:<payload>`, where the tag is the name of
the kind of value — `string`, `symbol`, `number`, `bool`, `bytes` as unpadded URL-safe base64, or
`null` — so the string `1` and the number `1` are two members. A number's payload is its canonical
decimal (`ir.Decimal.String`): the leading significant digit, any others after a point, and the
power of ten that digit carries, so `1500`, `1500.0` and `15e2` are all `1.5e3` and every zero is
`0`. Only the key is canonical: the member's `Value` is unchanged. A list, object, reference or
constructor value has no key, and an enum holding one is not an `Enum`. A value held twice keeps
every member: the first has the bare key, and each repeat appends its occurrence number as one more
token (`…/<key>/2`), as a repeated parameter does ([identity](./identity.md#parameters)), which no
key can be, since every key opens with its tag and a colon. The OpenAPI compiler reports each repeat
in the list as written (`openapi/duplicate-enum-value`), whether the list lowers to an `Enum` or
degrades to a `Union`. Which repeat holds the bare ID follows source order, so a reorder keeps the
set of IDs and may move that one. `passes.Validate` reports an ID repeated within one enum as
`pass/duplicate-enum-member-id`.

## Member values

A member's `Value` is of a kind `ValueType` takes, one the value type's row lists, and
`irverify` reports any other (`ir/enum-member-kind`). The kind is held, never the spelling of the
value.

| `ValueType` | Member kinds admitted |
|---|---|
| `bool` | `bool` |
| `string`, `date`, `time`, `datetime`, `datetime_offset`, `duration`, `url`, `uuid` | `string`, `symbol` |
| `bytes` | `bytes` |
| `int8` to `int64`, `uint8` to `uint64`, `integer`, `float32`, `float64`, `float`, `number`, `decimal`, `decimal128` | `number` |
| `any` | `bool`, `string`, `symbol`, `number`, `bytes`, `null` |

A value type no `PrimitiveKind` declares has no row, and is reported as `ir/unknown-primitive-kind`
alone.

## Bounds

`Constraints` holds the bounds the enum's schema writes, those another conjunct of its `allOf`
writes, and those a schema it names by a `$ref` writes, of the kinds of value its `ValueType` holds,
by the row above, its `ValueType` being its root ([constraints](./constraints.md#constraints)):
`MinLength`, `MaxLength`, `Pattern` and `PatternMessage` where it is `string` or `bytes`, `Min`,
`Max`, `ExclusiveMin`, `ExclusiveMax`, `MultipleOf`, `Precision` and `Scale` where it is a number,
both where it is `any`, and none where it holds booleans. An enum of a value written as text, an
instant or a `uuid`, holds none of a length or a pattern, which bounds the text and not the value,
and a compiler keeps one verbatim with `ReasonUnimplemented`. An enum's bound can refuse a member it
lists, as `maxLength: 2` refuses `abc` of `[ab, abc]` (whether written flat, on another `allOf`
conjunct, or on a `$ref` target), so the members alone do not say what it says, and an open enum's
bounds the values it does not list too. Because the IR holds both the member list and `Constraints`
losslessly, the enum retains such a member as written rather than dropping it (unlike an enum
intersected with another value set or a union, which has no intersection node to keep both), and
`passes.Validate` names it (`pass/enum-value-out-of-bounds`,
[values](./values.md#values-held-to-their-type)), unless the enum is closed and its bounds refuse
every member, which its compiler reports as the position admitting no value; on an open enum,
unlisted values satisfying `Constraints` remain admitted, so `passes.Validate` still reports
`pass/enum-value-out-of-bounds`. On a `Flags` enum, `Constraints` binds the combined bitmask
rather than individual bit constants, so `pass/enum-value-out-of-bounds` does not judge individual
`Flags` members. Bounds admitting no value of its kind at all are the cause of
either, and draw `pass/unsatisfiable-bounds` alone ([constraints](./constraints.md#constraints)). A
bound of another kind, as a `maxItems` beside an enum of strings,
bounds no value the enum holds, so a compiler keeps it verbatim
([degraded constructs](./boundaries.md#degraded-constructs)) and `irverify` reports one on the node
(`ir/constraint-type-mismatch`). A value set mixing kinds lowers to a `Union` of literals, whose
bounds are the union's own ([unions](./unions.md#bounds-beside-a-union)). The OpenAPI compiler fills
the field, and keeps a bound beside a `const` verbatim, since a `Literal` holds none.

## The empty enum

A **closed** Enum with **no members** is the empty value space — it admits its members and has
none — so it is how a compiler states a position that accepts no instance at all (JSON Schema's
`enum: []`) without a bottom `TypeKind`. Emitters render it as their uninhabited type where they
have one (TypeScript `never`); none may widen it to the top type. A nullable reference to one admits
`null` and nothing else, which is how a position admitting `null` alone lowers, whatever spells it:
an enumeration of `null` alone, a constant of `null`, a type naming `null` alone (JSON Schema's
`type: "null"`) or a union of nothing else. `null` is no member of any enum, since whether a
position admits it is its reference's ([type-graph](./type-graph.md#type-references)), and the top
type behind a nullable reference admits every value, not `null` alone.

## One member

**The member count never decides an enumeration's kind.** An enumeration whose members an `Enum` can
hold is an `Enum`, with one member as with many, and with none where it lists `null` alone
([above](#the-empty-enum)). One it cannot hold — a list or object member as above, or members of
different kinds — lowers to a `Union` of `Literal`s whatever its count, with a diagnostic, and a
`null` it lists is no variant of it, for the reason it is no member. In particular, one member does not make an enumeration a
`Literal` ([containers](./containers.md)), which is for a source's *constant*: JSON Schema `const`,
a TypeSpec literal type, an Erlang atom. The count is the wrong thing to decide the kind on:

- A member has an identity, a name, docs and a deprecation of its own (`EnumMember`), none of
  which a `Literal` has a field for.
- `Closed` belongs to the enum, and a one-member enum can be open — an `x-extensible-enum`, a
  Smithy enum, a proto3 enum — which no single value can state.
- Adding a member to an enum is ordinary evolution of an API, and it must not change the kind
  of the node, which is what every consumer dispatches on.
- Every other format's one-member enum is an `Enum`, as the memberless one above already is.

So OpenAPI 3.0, which has no `const` and writes a pinned value as a one-member `enum`, lowers it to
an `Enum`. A consumer that reads a pinned value — discriminator inference
([`discriminator-inference`](../compilers/openapi.md#discriminator-inference)), a target that
types a tag as a literal type — reads a closed one-member `Enum` the way it reads a `Literal`, and
that reading is its policy rather than a lowering.

## A union of strings

A closed union whose every variant names an anonymous string `Literal`, a closed `Enum` of strings
or a union of them in turn, saying nothing else, is a closed set of strings in another spelling: a
JSON Schema `oneOf` of `const`s, or OpenAPI 3.0's `anyOf` of enums. A compiler keeps it a `Union`,
each branch's docs and deprecation on the node it lowers to, and the engine's `const-unions` pass
rewrites it as the closed `Enum` of its values at the union's own ID, each member holding what is
said of its value, so a consumer meets one shape. A branch of several values is taken only where the
union's variant is its one reference, so its values move into the `Enum` rather than being copied
into each union naming it. Where the union says what no `Enum` can, it stays
([`string-const-union`](../compilers/openapi.md#string-const-union)). A reading that runs before the
pass and asks which strings a value admits, as discriminator inference does
([`discriminator-inference`](../compilers/openapi.md#discriminator-inference)), reads such a union
as the set it holds, whether or not the pass will rewrite it, so its answer does not turn on how the
document spelled the set.
