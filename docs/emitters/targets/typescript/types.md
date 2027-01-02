# Types in TypeScript

What TypeScript decides for the [type table](../../contract/type-table.md), a
[scalar](../../refine/scalars.md) and an [enum](../../refine/enums.md).

## Type-table rows

Every string-spelled kind, `bytes` and each date and time among them, is `string`. Every numeric
kind is `number`, but for the 64-bit integers ([below](#integers)). `any` is `unknown`.

A row's `Type` describes the JSON value, since nothing converts one. So a `Codec` is an options
error, and a configuration's row changes what a caller sees and never what is sent. A row may name a
type of the owner's, `{Type: "IsoTimestamp", Imports: {IsoTimestamp: "@acme/time"}}`, whose values
are strings in fact.

The documentation of each use names the format, `An RFC 3339 timestamp.` or `Base64 text.`, after
the document's own words. The SDK writes the text a caller gives and checks none of it, so [what a
built-in row writes](../../contract/type-table.md#what-a-built-in-row-writes) is here the caller's
to write.

`Date` was weighed for a timestamp and lost ([a value is its
JSON](overview.md#values-as-json)), and so was `Temporal`, which Node.js has from 26.

## Integers

**An integer arrives as a `number` where a `number` holds it exactly and writes it back as it is,
and as a `bigint` otherwise**, up to a double's range ([below](#reading-by-value)). Every other
number is a `number`. The rule reads the value and never its spelling, so `9007199254740993`,
`9007199254740993.0` and `9.007199254740993e15` are one `bigint`, `10000000000000000` and `1e16` are
one `number`, and `===` compares two values read. From 10^21, past every integer format, being
written back is enough. The types follow what the document promises:

| Kind | Type | Why |
|---|---|---|
| `int64`, `uint64` | `number \| bigint` | the format states values a `number` rounds |
| `integer`, `number`, `int32` and the other numeric kinds | `number` | the width is a heuristic's, or the format's |

A caller reads `Number(usage.bytes)` where a rounded value will do and `BigInt(usage.bytes)` where
it will not. It sends either: `{ limit: 5 }` compiles, and so does `{ after: 9007199254740993n }`.

**A `bigint` can arrive where the type says `number`**, from a server that sends such an integer
there. The value is exact, and arithmetic on it throws (`Cannot mix BigInt and other types`) rather
than round. The package's documentation says so, and a configuration that expects such values types
the kind's row `number | bigint`. A `JSON.stringify` of the caller's own throws on a `bigint` too,
so the runtime exports `stringify`, which writes one as digits, and `parse`, which reads a text the
caller kept as the client reads a body.

On the golden spec 215 of the 4,002 JSON success bodies reach an `int64` or a `uint64`, through 289
models and unions. Such values are real. The example of its `r2-data-catalog_table-metadata`, a map
of `any`, holds the snapshot ID `3055729675574597000`, which is how JavaScript prints
`3055729675574597004`. The alternatives:

- **`number`, refusing a body that holds a larger integer.** Without a codec no position is known,
  so every call reading such a table would fail, on a value the API is right to send.
- **`bigint` for every `int64`.** A count of 5 then arrives as `5` and needs converting, so each of
  the 289 types needs a codec, and every caller writes `5n`.
- **`string`.** `usage.bytes + 1` compiles and gives `"12341"`.

### The runtime's integer reader and writer

The runtime scans a body's text once, before `JSON.parse`. The scan finds each integer a `number`
rounds or would write back as another, and counts what [nesting](models.md#nesting) bounds. A text
with none, as nearly every one is, goes to `JSON.parse` as it is. Otherwise each such literal is
quoted behind a marker, and a reviver turns each marked string into a `bigint`. The scan checks no
grammar, so such a text is first read as it came by `JSON.parse`, and what that refuses is refused:
quoting first let `[09007199254740993]` and `{9007199254740993: 1}` through, which are no JSON.
**The marker is random for each read.** One chosen for being absent from the text is not absent from
its values: a string the server wrote as `"\u0062igint:5"` holds no `bigint:` in the text and does
once read, so it arrived as the integer 5, and `"\u0062igint:five"` failed the whole body. Behind a
random marker both arrived as the strings they are, in the same time (Node.js 22.24.0). It is drawn
from `crypto.getRandomValues`, since a page served over plain `http` has no `crypto.randomUUID`:
there Chromium read `{"id": 5}` and failed on a long integer.

On a 1.1 MB body (Node.js 22.24.0) `JSON.parse` took 2.4 ms and the scan with it 4.3 ms, or 25 ms
where 2,000 of its integers were long. 300,000 random integers of up to 24 digits, each in four
spellings, took one form each, and none was rounded. Reading each literal through the reviver's
`context.source` took 11 ms for any body, and works from Node.js 21, Chrome 114, Firefox 135 and
Safari 18.4 alone. On Node.js 20.20.2 the argument is absent, so a reviver relying on it would round
in silence. The scan needs no engine feature, and gave the same values on Node.js 20.20.2, 22.24.0
and 24.24.0 and on Bun 1.4.5.

A body is written by `JSON.stringify` after one walk over the value. The walk refuses what
`JSON.stringify` would change without saying so: `NaN` and the infinities, a function, a symbol, an
`undefined` in a list, an invalid `Date`, and an object that is no plain one, no list and has no
`toJSON`, as a `Map` and a `Uint8Array` are, each of which it drops or writes as `null`, `{}` or an
object of indices. An instance of a caller's own class is refused with them, though `JSON.stringify`
writes its fields, since what such a class keeps in a `#private` field or a getter would be left out
as silently. An `undefined` member is left out, which is what absent means. The refusal is a
`RefusedError`, and nothing is sent.

### Reading by value

Every spelling of an integer is read [by its
value](../../contract/type-table.md#an-integer-row-reads-a-number-by-its-value): `1.0`, `1e0` and
`10e-1` are 1, and one a `number` cannot hold is a `bigint` however it is written. What that section
has a row refuse, a fraction in an `integer` or 256 in a `uint8`, is handed on. `1e-400` reads as 0.
A number past a double's range is refused however it is spelled, `1e400` or 401 digits, since it
would read as `Infinity`, and a few bytes can name a `bigint` that fills memory.

As text, in a path, a query or a header, a number is written in plain notation, never as `1e+21`.

## Enums

An enum is a union of its members' literal types. It declares no value, so no member needs an
identifier, none can collide, and nothing runs for any of the golden spec's 8,911.

```ts
export type AccountType = "enterprise" | "standard" | runtime.Unlisted<string>;
```

- **An open enum** ends in `Unlisted<string>` or `Unlisted<number>`, a type of the runtime's no
  literal satisfies ([the unlisted variant](unions.md#the-unlisted-variant)). An unlisted value
  arrives as it was sent, reads as a string or a number, and may be sent back.
- **An enum the document itself declares open**, `Enum.Closed` false, ends in `(string & {})`, or
  `(number & {})` over a numeric kind, since there a caller may send any value.
- **One member**, of an enum the document does not declare open and over any kind but `bool`, is its
  literal alone, whatever `plan.Type.AllowsUnknown` says. It is a constant, as 1,948 of the 8,911
  are. An anonymous one is written in place. A second member added later brings `Unlisted` with it.
- **Over `bool`**, an open enum takes [the shared rule](../../refine/enums.md), and one a
  configuration closes is its literals. The rule costs TypeScript one thing. In 40 of the golden
  spec's untagged unions a flag pinned to `true` in one variant and `false` in another would have
  narrowed, and there a caller asks `in` for a member. A tagged union keeps its literals ([the
  tag](unions.md#the-tag)).
- **No surviving member** is `never`, and an anonymous one every reference reaches as nullable is
  `null`.

`Unlisted<string>` was weighed against the usual `(string & {})` for every open enum. Compiled with
5.0.4 to 7.1.2, a caller writing `"actve"` for `"active"` is refused by the first and passes the
second. In a `switch` both leave the `default` branch reachable. An editor completes the listed
members under each, as strings and as numbers, where a plain `"active" | string` completes none
(6.0.3). The costs are three. A caller holding a `string` writes `text as AccountType`, as it would
for a closed union, while one holding a `number` needs no cast, since TypeScript lets any into an
enum of numbers. A record over the type names the runtime's members too, so a caller's is
`Record<Exclude<Status, runtime.Unlisted<string>>, string>`. And a comparison with text the document
does not list is refused (`TS2367`), so a caller that knows a newer value asks `String(status) ===
"paused"`.

A declared `enum` lost. A caller could no longer write `"active"`, and each would run code.

## Containers

A list is `T[]`, a map `{ [key: string]: V }` and a tuple `[A, B?, ...C[]]`, its positions past
`MinItems` optional. A tuple states no names, and a positional model's are documented, since
TypeScript refuses a keyword as a label and quotes none. Generated code writes no `Array` or
`Record`, so a type of the document's may take either name ([globals](naming.md#globals)).

A map's keys are the names as sent, whatever `Map.Key` types them. So `"1"` and `"1.0"` are two
entries under an integer key, where Go and Kotlin refuse the second. The golden spec types no key.
