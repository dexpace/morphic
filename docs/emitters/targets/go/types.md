# Types in Go

What Go decides for the [type table](../../contract/type-table.md), a
[scalar](../../refine/scalars.md) and an [enum](../../refine/enums.md).

## Type-table rows

A Go row is `{Type: "decimal.Decimal", Imports: {"decimal": "github.com/shopspring/decimal"}}`,
keyed by the name `Type` gives the package, so a package whose name is not its path's last element
(`go.yaml.in/yaml/v3` is `yaml`) is bound as surely as one whose name is.

## What a mapped type must do

A Go type codes itself, through whichever of the pairs json/v2 calls it declares —
`MarshalJSONTo`/`UnmarshalJSONFrom`, `MarshalJSON`/`UnmarshalJSON` or `MarshalText`/`UnmarshalText`
— because json/v2 calls a type's methods wherever its value sits, a caller's own `json.Marshal`
included, where a codec passed as an option reaches only the values encoded under it. So a Go row's
`Codec` is an options error, and a type without those methods is mapped through a type the user
declares with them.

## Scalars

A named scalar declares nothing in Go ([the shared rule](../../refine/scalars.md)): a component
`ZoneID` over a string is a `string` wherever it is used, one over a date-time the row's
`time.Time`, and one over a list a `[]E`. A sensitive one makes each position it types a
`runtime.Secret` ([a redacted member](models.md#a-redacted-member)).

`type ZoneID string` would let a caller pass a constant with no conversion and refuse a variable, a
`ZoneID` where another component's `AccountID` is wanted, and a `[]string` where a `[]ZoneID` is,
which only a loop converts.

## Integers

json/v2 reads only plain digits into an integer and has no option for more, so the runtime carries a
reader for each fixed-width integer type that decides [by
value](../../contract/type-table.md#an-integer-row-reads-a-number-by-its-value). The client decodes
every body under them, and a json/v2 option reaches every value below the call: a pointer, a list, a
map, a nested model and a union's variant, where a union that stops a caller's options
([unions](unions.md#an-inclusive-union)) sets the readers itself.

They are options and no part of a type, so a caller's own `json.Unmarshal` into a model reads plain
digits alone, and fails on `1.0`, naming the member. A caller decoding JSON it kept passes the
client's: `json.Unmarshal(data, &user, runtime.JSONOptions())`. One with unmarshalers of its own
hands them over, `runtime.JSONOptions(own)`, which joins them ahead of the client's, since of two
`json.WithUnmarshalers` the later replaces the other. A decoder on each model would carry them into
every call, and would lose an embedding caller's fields with nothing said ([the methods a model
has](models.md#model-methods)), and a refusal is the better failure.

A name reaches a reader as a string token, where a value's reader refuses a string. So each reader
asks the decoder where it is (`jsontext.Decoder.StackIndex`: in an object, an even count of tokens
read) and reads a name as [a map's key](../../contract/type-table.md#a-maps-key-is-text) is read. A
`bool` key and an integer enum's, which json/v2 refuses to write, go out through a writer that asks
the encoder the same, and an integer enum declares its own pair, since a function registered for
`int64` is not called for a type defined over it. With them `map[int64]V`, `map[bool]V` and a map
keyed by an integer enum, a string enum and a date each wrote and read their names, `{"1.0": …}`
read as the key 1 inside a nested map, `{"N": "1"}` was still refused for an `int64` field, and
json/v2 refused `{"1": …, "1e0": …}` as a duplicate name.

On a 242 KB body of 2,000 models holding thirteen integers each, decoding took 2.25 ms with json/v2
alone and 2.97 ms under the readers, with no allocation more; registering an unmarshaler that
matches nothing accounts for 0.29 ms of that (Go 1.27.3, darwin/arm64). Two other placements lost. A
runtime type in the field's place, `runtime.Int64`, changes every caller's field. And a second
struct with such types, converted after decoding, cannot convert a `[]int64` or a `map[string]int64`
without copying it. T-61 holds this section.

## Enums

An open enum over `bool` is a `bool` wherever it is used ([the shared rule](../../refine/enums.md)).
Any other enum is a named type with a typed constant per surviving member, over its `ValueType`'s Go
row or, where that row's type has no constants, over the members' wire text (below). A `Flags` enum
lowers to a bitset, open or closed, an open one keeping a bit no member names. Go cannot express
other open enums, so any other enum `plan.Type.AllowsUnknown` marks, every one `Closed=false`
declares among them ([enums](../../refine/enums.md)), lowers to that type + its consts + a
passthrough that preserves unknown values, and any other lowers to that type + its consts with
strict decode. Either decodes a value no member holds as its `FallbackMember` where the enum has an
effective one (not refused by `Enum.Constraints` on a non-flags enum,
[enums](../../refine/enums.md#a-member-the-enums-bounds-refuse)), which is why `OpenEnums` leaves
such a closed enum closed ([plan
policy](../../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)). The two forms are one named
type with the same constants, so opening an enum changes its decoder and takes no declaration from a
caller, but for one over `bool` ([above](#enums)). An enum with no surviving members is that type
with no constant and the strict decoder, which then refuses every value
([enums](../../refine/enums.md#an-enum-with-no-members)), and its `MarshalJSONTo` refuses every
value too, the zero value among them: a struct requiring one then fails to encode, where decoding
alone refused and `json.Marshal` wrote `{"must":""}`, and an optional member left unset is still
left out (Go 1.27.3). An anonymous one every reference reaches as nullable declares nothing, and
each use is the runtime's `Null`, a struct with no field whose `MarshalJSONTo` writes `null` and
whose `UnmarshalJSONFrom` reads `null` alone, required as `Null` and optional as `OptNil[Null]`: a
required one wrote `{"must":null}` and refused `1`, and an optional one tagged `omitzero` was left
out unset, wrote `null` set, and refused `1` (Go 1.27.5). A `*Null` would not do: json/v2 reads
`null` into any pointer as nil, which is absent.

Go declares constants of boolean, numeric and string types alone, so an enum lowers over its
members' wire forms ([a member on the wire](../../refine/enums.md#a-member-on-the-wire)) where its
`ValueType`'s row is none of them: a `bytes`, `date`, `time`, `datetime`, `datetime_offset`,
`duration`, `uuid`, `decimal`, `decimal128` or `any` enum under the built-in rows, an `integer`,
`float` or `number` one where a row maps them exactly, and any one whose row names a type only a
user's row knows, which [the type table](../../contract/type-table.md) takes to have no constants.
Such an enum is a named type over `string`, each constant the wire text of the first member holding
its value, whose codec writes that text as the value type's JSON kind, a number for a numeric kind,
and decodes by comparing as JSON does, so the constant of a decimal `0.1` is the value a `0.10`
decodes to. A method returns the value as the row's type, decoding its wire form as json/v2 decodes
that type, as [the type table](../../contract/type-table.md) builds any literal of a mapped type:

```go
type Day string                            // date, enum: ["2020-01-01"]

const Day20200101 Day = "2020-01-01"

func (d Day) Value() (runtime.Date, error) // the member as the row's type
```

Two designs lost to it. Package-level variables built through the codec cover every type, but a
`var` can be assigned, and `==` is wrong for `time.Time` and absent for a decimal over `math/big`,
so a strict decoder and a caller's `switch` would each need a comparison of their own. A named type
over the row's type has no constant to give a caller at all.

A Go constant is declared at package level, where every enum's constants meet, so Go names a
member's constant by its enum's identifier, as rendered, followed by the member's name
(`StatusActive`). Members holding one value get constants of that one value, so generated code
names each value once: a `switch` refuses two cases of one constant. A member a row's width cannot
hold has no constant ([a member on the wire](../../refine/enums.md#a-member-on-the-wire)), since Go
refuses a constant past its type's range.

A sensitive enum's positions are each a `runtime.Secret` ([a redacted
member](models.md#a-redacted-member)). Its named type declares `String`, `GoString`, `Format` and
`LogValue` as well, each showing `[REDACTED]`, so a value a caller took out of its holder is
redacted wherever `fmt` or `log/slog` asks a method. The SDK writes a path segment or a query value
from the value, `string(k)`, never through `fmt`, which would send the marker.
