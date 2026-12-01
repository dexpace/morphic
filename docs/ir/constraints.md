# Constraints, encodings and XML hints

Part of the [IR design](./README.md). What a value admits, how it travels on the wire, and the XML
shape where that diverges from the JSON one.

## Constraints

```go
type Constraints struct {
    // numeric — arbitrary-precision decimal strings, never float64 (TypeSpec Numeric lesson)
    Min, Max                     *BigVal // inclusive bounds (minimum / maximum)
    ExclusiveMin, ExclusiveMax *BigVal // exclusive bounds (exclusiveMinimum / exclusiveMaximum);
                                         // independent of Min/Max, not flags on them — a schema may
                                         // declare both per side and both apply
    MultipleOf                   *BigVal
    Precision, Scale             *int64  // decimal digit bounds (Avro decimal, XSD totalDigits/fractionDigits,
                                         // OData Edm.Decimal)
    // string & bytes — length constraints apply to both (Avro fixed(N) = bytes, MinLength=MaxLength=N)
    MinLength, MaxLength *int64
    Pattern                      string      // ECMA-262 regex as written; emitters translate or drop with a diagnostic
    PatternMessage               string      // human-readable validation message (TypeSpec @pattern's second arg)
    // collections
    MinItems, MaxItems           *int64
    UniqueItems                  bool
    MinProperties, MaxProperties *int64
}
```

Constraints speak of the value, the instance of the node's logical type, and never of its wire form
([the type table](../emitters/contract/type-table.md#a-row-keyed-by-an-encoding)). A keyword of the
text, a length or a pattern, binds only text: it reaches a node's `Constraints` only
where the node's value is that text, a `Scalar` whose chain's root is `string` or `any` and whose
encodings name no `WireType`, or `bytes` no encoding names, whose length counts octets; an `Enum`
whose `ValueType` is `string`; or a `Union` whose variants of the text's kind are such text or
string `Literal`s. Wherever the value is text of another kind, for every other root (an instant, a
date, a time, a duration, a `uuid`, a `url`, bytes written as base64, a number written as its
text), the bound says nothing of the value: the length of the text an `int64` or an instant
travels as bounds no `int64` and no instant. A compiler keeps it verbatim
([boundaries](./boundaries.md)), with `ReasonNoIRHome`, on the node or carrier that wrote it,
rather than move it onto the value, and keeps so a numeric bound written beside a number written as
text, which JSON Schema applies to no string. A numeric bound reaches `Constraints` only where
the root takes numbers carried as JSON numbers, or is `any`. The OpenAPI compiler does so for every
root ([`string-formats`](../compilers/openapi.md#string-formats)), but it still holds a numeric
bound beside `format: unixtime` on a number or an integer as a bound of the instant (#1851).

A count field, `MinLength`, `MaxLength`, `MinItems`, `MaxItems`, `MinProperties` or `MaxProperties`,
holds a count from 0 to 2^63−1. A source may write a larger one, as JSON Schema's counts have no
upper limit: it reaches no field and is kept verbatim under `Unmodeled` with
`ReasonDegradedLowering` ([degraded constructs](./boundaries.md#degraded-constructs)), so an absent
count beside such an entry bounds nothing less than the entry does.

Each bound applies to values of one kind and admits every value of another, as JSON Schema's do:
`Min`, `Max`, `ExclusiveMin`, `ExclusiveMax`, `MultipleOf`, `Precision` and `Scale` to numbers,
`MinLength`, `MaxLength` and `Pattern` to strings and bytes, `MinItems`, `MaxItems` and
`UniqueItems` to lists and tuples, and `MinProperties` and `MaxProperties` to objects. A compiler
writes one only where a type the source admits at that use applies to it: the type the use declares,
narrowed by what every schema it names admits, a reference's target, each part of a composition, a
union, which admits what any of its branches does, and a set of values, which admits its members'
kinds, and every type where none of them declares one. It keeps one written beside other types
verbatim under `Unmodeled` with `ReasonDegradedLowering`: beside them, it bounds nothing they admit,
so a length written beside a reference to a list bounds nothing the reference names, and a numeric
bound beside a set of strings nothing the set holds. An encoded value holds those of them the
paragraph above places on it: none of a text written as another kind, and a numeric bound beside a
number written as an instant.

A bound has one home, the node a use owns, else its carrier
([annotations](./annotations.md#one-structural-home-per-declaration)), and stands only on a node
whose kind takes it: a `Model` or a `MapT` holds `MinProperties` and `MaxProperties` alone, whatever
the source admits at that use, as its instances are objects, a `List` or a `Tuple` `MinItems`,
`MaxItems` and `UniqueItems` alone, and an `Enum` those of the values its `ValueType` holds
([enums](./enums.md#bounds)). A compiler keeps any other written there verbatim, as above.
`irverify` reports a structural node or an enum holding a bound of another kind
(`ir/bound-of-another-kind`). It reads no other node on purpose: a `Scalar`'s bounds turn on its
encoding, a `Union`'s on its variants and a carrier's on what it names, which a compiler's placement
holds.

**Bounds that admit no value.** `pass.Validate` reports a position or a type whose bounds, joined
with those of the alias scalars its reference reaches, admit no value of the kind they apply to,
`pass/bounds-admit-no-value`, a warning: a `Min` above a `Max`, an exclusive bound that meets the
other end exactly, a `MinLength` above a `MaxLength`, and the same for items and members. It is told
once, at the type or position where the contradiction completes. A union's own bounds are judged
kind by kind, the first kind of number, string, list and object they admit none of named, and a
chain that reaches a union reads it no further ([unions](./unions.md#bounds-beside-a-union)). A
model's member counts are judged across its composition, the join
[`Flattening.MemberCountBounds`](./models.md#the-flattening) holds, and told at the first model whose
join admits none, not again at one composing it; an enum's against the kind of value its `ValueType`
holds ([enums](./enums.md#bounds)). A value is held to the same: a default or example of a model to
the join, and one of an enum to its bounds, a value an open enum does not list judged by its kind
and its bounds and refused for nothing else. A
nullable position is still reported: the message names the kind of value that has none, and null
stays admitted. Not judged: an exclusive pair with no integer between its ends, and a `MultipleOf`
with no multiple in range, since `ir.Decimal` compares and does no arithmetic. A bound a schema's
type does not apply to never reaches the IR, so `{type: integer, minLength: 6, maxLength: 5}` keeps
neither and draws `openapi/degraded-construct` instead.

## Encodings

```go
type Encoding struct {
    Name     string    // "rfc3339" | "unixTimestamp" | "base64" | "base64url" | "iso8601" |
                       // "seconds" | "http-date" | "varint" | "zigzag" | "fixed" |
                       // "packed" | "expanded" | "delimited" | "string" | format strings
                       // (packed/expanded are container encodings on List.Encoding; "delimited" =
                       // protobuf group / editions DELIMITED message encoding; "string" = a number
                       // written as the text of its value)
    WireType *TypeRef  // the on-wire primitive when the encoding turns the logical value into
                       // another (utcDateTime encoded as int32; bytes, or a number, as a string;
                       // over a string, text the encoding is applied to)
    MediaType string   // content media type of the value itself (Smithy @mediaType on string/blob,
                       // JSON Schema contentMediaType); "" = none
    Schema   *TypeRef  // the shape the encoded value has once decoded (JSON Schema contentSchema):
                       // what a base64 blob or an application/json-typed string holds; nil = unstated
}
```

The logical-type / encoding-name / wire-type triple is TCGC's reification of TypeSpec `@encode`
and also absorbs OpenAPI `format` and Protobuf's `sint*/fixed*` wire variants. It has one
orientation: a scalar's `Base` is the logical type, the value a caller holds, and `WireType` the
primitive the encoding turns it into on the wire, so `bytes` under `base64` and an `int64` under
`string`, the number written as the text of its value, both travel as a `string`, as OpenAPI's
`format: byte` and `type: string, format: int64` write them. Over a `string` the logical and the wire
primitive are one, and `WireType` is what tells the two directions apart. Absent, the string is the
encoded text already, as JSON Schema defines `contentEncoding`, and a consumer passes it through. A
`WireType` of `string` makes it text the encoding is applied to on its way to the wire, as Smithy
sends a `@mediaType` string in a header: its UTF-8 octets, encoded. The other spelling of that
header, a `bytes` position under `base64`, was weighed and not taken: the header would then name a
type of its own where it binds the string shape every other use names, and only the position's own
`Encoding`, overriding the shape's, says how it travels there. `MediaType` and
`Schema` sit beside it because they answer the same question one level in: what the encoded value
*is*. `Schema` is a `TypeRef` like any other schema position — the decoded shape is hoisted into
the registry at its own source pointer, never carried here as a raw payload. Encoding attaches
at the scalar definition and overrides at the property field by field: a field the property sets
replaces the scalar's, and one it leaves unset, an empty string or a nil reference, takes the
scalar's, so a property renaming the encoding keeps the scalar's `Schema` and `MediaType`. A
compiler writes only what the position declared, as JSON Schema applies the keywords at both places;
a parameter carries one the same way (`Parameter.Encoding`), as its type may be a `$ref`'d or shared
one that cannot carry what one use writes;
the alternative, the property's `Encoding` replacing the scalar's whole, would make a compiler copy
every field it did not mean to change, and lose them where it forgot one. Protobuf editions features
lower here per element after the compiler resolves the feature cascade (descriptors expose
resolved values): `field_presence` → `Presence`, `enum_type` → `Closed`,
`repeated_field_encoding` → `List.Encoding`, `message_encoding` → `"delimited"`; remaining axes
(`utf8_validation`, `json_format`) → namespaced `Unmodeled` entries.

## XML hints

XML-capable formats (OpenAPI's `xml` object, Smithy's `xmlName`/`xmlAttribute`/`xmlNamespace`/
`xmlFlattened` traits, TypeSpec's `@Xml.*` decorators) describe an XML wire shape that diverges
from the JSON-implied one. This is typed, not an extension, because multiple formats express it
and emitters must act on it. Hints attach at both levels: `TypeCommon.XML` (root element
name/namespace of the shape itself) and `Property.XML`, overriding the type's field by field, as
an encoding does: a field the property sets replaces the type's, and one it leaves unset takes it.
So each field keeps what its source declared, a declared `false` included, and nothing a compiler
writes stands for a value the source left unstated.

`NodeType` and `Attribute` spell one fact, the node's kind: `NodeType` as OpenAPI 3.2 names it, and
`Attribute` as a flag says it, OpenAPI's `attribute` or Smithy's `xmlAttribute`, the field a format
writing only the flag fills. They override as one, so a property setting either replaces the type's
kind, and a level setting both is read by `NodeType`. Folding the flag into `NodeType` would have
left a declared `attribute: false` nothing to be: it is not `element` on an array, where 3.2's
`element` means wrapped, and an unset `NodeType` would take the type's.

```go
type XMLHints struct {
    Name      string   // element/attribute name override
    Namespace string   // namespace URI
    Prefix    string
    NodeType  string   // "" | "element" | "attribute" | "text" | "cdata" | "none"
                       // (OpenAPI 3.2 nodeType; "text" covers Smithy httpPayload text)
    Attribute *bool    // the node is an attribute, not an element; nil = unstated, so a
                       // property's false overrides a type's true
    Wrapped   *bool    // list items wrapped in a container element; nil = unstated, so a
                       // property's false overrides a type's true
}
```
