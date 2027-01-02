# Types in Kotlin

What Kotlin/JVM decides for the [type table](../../contract/type-table.md), a
[scalar](../../refine/scalars.md) and an [enum](../../refine/enums.md).

## Type-table rows

A Kotlin row is `{Type: "BigDecimal", Codec: "BigDecimalSerializer", Imports: {"BigDecimal":
"java.math.BigDecimal", "BigDecimalSerializer": "com.example.BigDecimalSerializer"}}`. The built-in
rows are in the [lowering table](lowering.md).

A Kotlin type codes through its row's `Codec`, a `KSerializer` the row names unless the type is
`@Serializable`. A built-in row's codec is the runtime's, since `kotlinx.serialization` has none for
a JDK type.

- **`uuid`** is `java.util.UUID`, which JDBC drivers, persistence libraries and web frameworks take.
  `kotlin.uuid.Uuid` needs an opt-in from every caller below language version 2.4 ([the language
  floor](overview.md#the-language-floor)). `UUID.fromString` reads `1-1-1-1-1` as a UUID, so the
  codec refuses a text that is not the one the value it read writes, letter case aside. It writes
  lower case.
- **`decimal`** is `BigDecimal`, whose `equals` counts the scale, so `0.1` and `0.10` are two
  values. It writes the digits it holds, as [a JSON value](#a-json-value) does.
- **`datetime_offset`** is `OffsetDateTime`, which keeps the offset and nine fraction digits. The
  codec writes the seconds always, where `toString()` leaves them out at zero ([what a built-in row
  writes](../../contract/type-table.md#what-a-built-in-row-writes)).
- **`duration`** is the runtime's `Duration`. `java.time` splits what ISO 8601 writes in one text
  into a `Period` of years, months and days and a `Duration` of seconds, and neither reads `P1MT1H`.

## Integers

Each built-in integer row names a serializer of the runtime's as its `Codec`, which decides [by
value](../../contract/type-table.md#an-integer-row-reads-a-number-by-its-value). Under a
`JsonDecoder` it reads the literal's text through `decodeJsonElement()`, the one way kotlinx hands a
serializer a number unparsed, and under any other format it reads as the type's own serializer does.
It applies wherever the row types a position: a property, a list's element, a map's value and a
nullable each read `5.0` and `1e0` under the SDK's `Json`, under a caller's own and from a
`JsonElement`, where kotlinx alone refuses `5.0`. On a 173 KB body of 2,000 models holding fourteen
integers each, decoding took 0.95 ms with kotlinx alone and 1.90 ms through the serializer (Kotlin
2.4.0, kotlinx-serialization-json 1.11.0, JVM 25). kotlinx offers no cheaper way: its `Long` decoder
cannot be asked to try and fall back, since a refused literal has already been consumed.

A map's key names the row's text serializer instead, a `KSerializer` over a string that writes [the
value's text and reads one](../../contract/type-table.md#a-maps-key-is-text), and never the row's
`Codec`, which cannot tell a name from a string value. The map itself codes through the runtime's
serializer for a typed key, which refuses a second name reading as a key it holds, where kotlinx's
own kept the last of `{"1": …, "1.0": …, "1e0": …}`. A caller's own `@Serializable` class holding a
map keyed by an integer enum gets no such serializer, and kotlinx hands the enum's codec a name it
cannot read ("no integer"), which the enum's documentation says: such a class names the runtime's
for the map, or keys it by the enum's `value`. T-61 holds this section.

## A JSON value

An `any` is a `JsonElement`, and so is what a union's `Unknown`, a nil-base scalar and a catch-all
of `any` hold. kotlinx writes a number of one it parsed through a `Long` or a `Double`:
`1234567890.123456789` came back as `1.2345678901234567E9`, `12345678901234567890123` as
`1.2345678901234568E22`, and `1e400` threw (kotlinx-serialization-json 1.9.0). So each such position
names a serializer of the runtime's, which writes a number as the text it holds
(`JsonUnquotedLiteral`), and wrote all three as they came. It refuses a literal that is no JSON
number, as a `JsonPrimitive(Double.NaN)` a caller builds is, which kotlinx would refuse and the
unquoted form would send. T-22 holds it.

## Numbers as text

A `Double` prints as `20.0`, so a parameter is written through the runtime's text function, which
gives [plain notation](../../refine/text.md#the-text-of-a-value), `per_page=20`. It finds the digits
itself, the fewest of 1 to 17 that read back as the value, 9 for a `Float`, since `Double.toString`
can write more before Java 19: 2⁻⁴⁴ is `5.6843418860808015E-14` on 11 and 17 and
`5.684341886080802E-14` on 21. So found, 302,018 values had one text on all three, in 2 µs each.

## Bytes

A `ByteArray` equals only itself, and no declaration holding one repairs that. A model that compares
the member with `contentEquals` still compares a list of them, a map's values and a union's variant
by identity. So the built-in row for `bytes` is the runtime's `Bytes`: a final class over an array
it copied in, with `size`, `get`, a `toByteArray()` that copies out, `equals` and `hashCode` over
the content, and a `toString` that shows only its size. Two values holding the same bytes are equal
as themselves, in a model's generated `equals`, in a list, as a map's key and as a union's variant,
and hash alike.

The copies are the price, one in and one out, on values that arrive as base64 inside a JSON text. A
body that is bytes whole is a file or a stream ([return shapes](returns.md)) and no `bytes`
position, and the raw body a failure holds stays a `ByteArray`. Three alternatives lost:

- **Content equality in each generated member** needs a rule for every position bytes can sit in,
  and has none for one a caller holds outside a model. On the golden spec (spec @bc6fad24, morphic
  @fa253fe19) `bytes`, or one of the 25 scalars over it, types 24 model properties, 8 lists'
  elements, 4 maps' values and 2 union variants.
- **`java.nio.ByteBuffer`** compares by content, and by its position, which each read moves.
- **`kotlinx-io`'s `ByteString`** is this type, as a dependency every SDK would take for one class.

A configuration that maps `bytes` to `ByteArray` takes its identity with it ([type
table](../../contract/type-table.md)). T-62 holds this.

## A scalar

A scalar [declares nothing](../../refine/scalars.md): a use of one is typed by its root's row, so a
component `ZoneID` over a string is a `String` in every signature. A scalar with no base is a final
class over its wire form, a `JsonElement`.

## Enums

An open enum, which [every one is by
default](../../plan/policy.md#an-enum-keeps-a-value-it-does-not-list), is a final class over the
value type's row, with a constant for each surviving member and a public constructor for a value the
document does not list:

```kotlin
@Serializable(with = IamAccountType.Codec::class)
class IamAccountType(val value: String) {
    // equals, hashCode and toString over value
    companion object {
        @JvmField val STANDARD = IamAccountType("standard")
        @JvmField val ENTERPRISE = IamAccountType("enterprise")
    }
    @PublishedApi internal object Codec : KSerializer<IamAccountType> { … }
}
```

The codec reads a listed member as its constant, so every model holding one shares it. It is no
value class, for what each gives a JVM caller (Kotlin 2.4.0, kotlinx-serialization 1.6.2, Java 21):

- **Memory.** Decoded, a model of one enum member took 23 bytes with the final class and 70 with a
  value class, which keeps the text of each member read. For a member the document does not list it
  is 87 against 71.
- **The type.** A value class is its `String` once compiled. A function returning one is named
  `give-kXPeCe8`, which Java cannot call, and hands reflection, and so a logging or a mapping
  library, the bare `String`, which prints in clear a value the class redacts.

An open enum over `bool` declares nothing, and each use is `Boolean` ([the shared
rule](../../refine/enums.md)). The other forms:

- **A value type Kotlin writes no `const val` of**, such as a date or a decimal: the class holds the
  member's wire text, `val wire: String`, and `value` decodes it through the row's codec when read.
  Comparing by the row's type would tell members apart or merge them unlike JSON: `0.1` and `0.10`
  are two `BigDecimal`s, and a `UUID` reads two texts as one value.
- **A flags enum** is a final class over its integer, `val bits`, with a constant for each member,
  `or` and `contains`, comparing by its bits.
- **A sensitive enum**'s class, or its `enum class`, whose entry's name would spell its member,
  prints `[REDACTED]` ([redaction](../../refine/redaction.md#a-redacted-value)).
- **A closed enum**, one with a `FallbackMember` or any with `OpenEnums` off, is an `enum class`
  carrying `@Serializable(with = Status.Codec::class)`, and a sum a `when` exhausts. Without the
  annotation it compiles, and the serialization plugin writes its members' names, by position, into
  each `@Serializable` class of a caller's that holds it: a compiled caller then sent `active` for
  `PAST_DUE` once the document listed the two the other way round (kotlinc 2.1.21 and 2.4.0). An
  entry holds its wire text, `val wire`, and the member as the row's type, `val value`, decoded when
  first read where it is no `const val`. So a member the codec refuses, such as a leap second
  `java.time` cannot hold, fails where it is read, and not wherever the class loads. A member past
  the row's width has no entry.
- **An enum with no surviving members** ([enums](../../refine/enums.md#an-enum-with-no-members)) is
  an `enum class` with no entries, whose serializer refuses every value. An anonymous one every
  reference reaches as nullable declares nothing, and each use is `Nothing?`: a required property of
  it wrote `null`, read `null`, and threw on `"x"` and on a missing member (kotlinx-serialization
  1.8.1).

A member's wire form is never its entry's name, nor a class's `toString()`: a body, a parameter and
a header each write it from `value` or `wire` ([a member on the
wire](../../refine/enums.md#a-member-on-the-wire)). Every enum codes through a generated `Codec`, an
open one's and a closed one's alike, which writes each member's wire form as the value type's JSON
kind and decodes by comparing as JSON does, members holding one value taking the first's form.
`kotlinx.serialization`'s own, which writes an entry's `@SerialName`, serves a closed `string` enum
alone, holding each value once and with no `FallbackMember`, and was not taken for it: an enum
gaining a second member of one value, or losing one, would move between the two, and a compiled
caller's class that named the one it had failed (`NoClassDefFoundError`).
