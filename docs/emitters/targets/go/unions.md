# Unions in Go

Go has no sum type, so the Go refiner pairs a struct with a sealed interface, the closed-sum idiom
the IR itself mandates, with a generated switch-completeness test over the variant set:

```go
type Payment struct {                                 // what a reference names; declares the codec
    _     [0]func() `json:"-"`                      // refuses ==, as every struct a caller holds does
    Value PaymentVariant
}

type PaymentVariant interface{ isPaymentVariant() }   // the closed set
type PaymentCard struct{ Value Card }                 // one wrapper per variant
type PaymentBankTransfer struct{ Value BankTransfer }
```

- **The struct declares the codec.** Go refuses a method whose receiver is an interface type, and
  json/v2 refuses to decode into a sealed one:
  `cannot derive concrete type for nil interface with finite type set`. On the struct, the pair
  travels with the type, so a caller's own `json.Unmarshal` decodes a `Payment` and any type of the
  caller's that holds one, as [the type table](types.md#what-a-mapped-type-must-do) asks of every Go
  type an SDK names. The struct's `Value` is the price at each use. Decoding in each holder's codec
  and the client would leave a caller's own call failing, and a registered `json.WithUnmarshalers`
  would reach only values decoded under the SDK's options, which is why a Go row of the type table
  has no codec of its own ([a mapped type](types.md#what-a-mapped-type-must-do)). The struct encodes
  through its variant, and one whose `Value` is nil refuses to encode, never writing `null`.
- **A wrapper for every variant.** The marker is an unexported method, which only a type declared in
  the interface's package can implement. So a variant in another output unit ([output
  units](../../refine/output-units.md)) cannot, nor can one a target spells as `string`, `[]T` or a
  map, which declares no method, and a type many unions name would carry a marker for each. A
  wrapper in the union's unit takes any variant, and keeps apart two variants that lower to one Go
  type. A wrapper declares the codec pair too, delegating to its `Value`, so it codes as its variant
  does when a caller's own call meets it alone.
- **The struct and each wrapper redact.** A variant the union redacts is held in its wrapper's
  `Value` as a `runtime.Secret[T]`, and the struct and the wrapper declare `LogValue` as a model
  does, and `Format` where the union can hold itself through a list, a map or a closed union ([the
  methods a model has](models.md#model-methods)).
- **A polymorphic base lowers the same way** ([the shared
  rule](../../refine/unions.md#a-polymorphic-base)). `Pet` is a struct holding `PetVariant`, with a
  wrapper per subtype and, for the base's own shape, `PetBase`, one more, `PetPetBase`.

Whatever the [strategy that recognizes a
variant](../../refine/unions.md#variant-identity-and-recognition), the codec is a
`MarshalJSONTo`/`UnmarshalJSONFrom` pair, for the reason [Discriminators](#discriminators) gives.

## The fallback

The fallback ([the shared rule](../../refine/unions.md#a-value-no-variant-recognizes)) is one more
variant, `PaymentUnknown`, holding the value as `jsontext.Value`. It re-encodes as the same JSON
value, though json/v2 normalizes whitespace and string escapes as it writes. Where a variant of the
union holds a redacted position, at any depth, or is one, the fallback is a
`runtime.Secret[jsontext.Value]`, since what the union does not know may hold the same secret and
would otherwise print as it came ([redaction](../../refine/redaction.md#a-redacted-value)).

## An inclusive union

An inclusive union ([the shared rule](../../refine/unions.md#a-value-several-variants-admit)) holds
every variant a value admits, so it is a struct with a pointer per variant and no interface:

```go
type Target struct {        // anyOf: [Zone, Account], which one value can fit
    _       [0]func() `json:"-" wire:"|"`
    Zone    *Zone           // set when Zone admits the value
    Account *Account        // set when Account admits it, beside Zone or alone
    Unknown jsontext.Value  // an open union's fallback, never set beside a variant
}
```

- **A pointer per variant**, whatever the variant's Go type, so nil means "does not admit it" for a
  slice or a string too. One whose type is sensitive is a `*runtime.Secret[T]` ([a redacted
  member](models.md#a-redacted-member)). Each field takes the variant's part of the name its wrapper
  takes in a closed sum, `Zone` where the wrapper would be `TargetZone`, so two variants that lower
  to one Go type stay apart, and yields to the methods and the fallback the struct declares itself
  ([reserved names](naming.md#reserved-names)): Go refuses a field and a method of one name.
- **The struct declares the codec pair**, as a closed sum's struct does. `UnmarshalJSONFrom` reads
  the value once (`dec.ReadValue()`) and decides which variants admit it by a check generated from
  the IR over that value, which reads nullability and required members where json/v2 does not. It
  decodes each variant that admits it through the variant's own codec, and, where more than one
  does, under an unmarshaler for each union and polymorphic base the value can reach, joined after
  the runtime's integer readers (`json.JoinUnmarshalers`), which a second `WithUnmarshalers` would
  replace. That unmarshaler keys a position by its type and its offset in the outermost value,
  adding the offset at which the buffer being read begins, since a closed union between two
  inclusive ones reads from a buffer of its own. So a position one variant decoded is handed to the
  next rather than decoded again, and to no other position. A free-form variant set beside others is
  given the value with what they hold taken out ([the shared
  rule](../../refine/unions.md#a-value-several-variants-admit)). Every type keeps its one codec,
  which reaches a variant in another unit with no exported helper, and each variant still reads the
  bytes beneath it. `MarshalJSONTo` writes the merge and checks that the set fields [admit it
  together](../../refine/unions.md#variant-admission), each variant encoded within [the
  limits](models.md#nesting) of the value around it.
- **It reads and writes the API's own spelling, whatever options the caller passes**, as does every
  union whose variants recognition tells apart, a closed one and one whose tag leaves some to it
  among them. The check reads the wire's kinds, so such a union decodes and encodes its variants
  under the runtime's options and the caller's `json.Deterministic`, which `encoding/json` sets to
  keep a map's names sorted: the caller's `json.StringifyNumbers`, `json.RejectUnknownMembers`,
  marshalers and unmarshalers and what `encoding/json` v1 sets stop at it, where they reach into a
  model's members and a variant a tag picks, and its indentation still shapes the text, as
  `jsontext.CanonicalizeRawInts` does, which rounds an integer past 2^53 in text a union has encoded
  apart. The struct's documentation says so. Passed on, a number parameter came back from a cache as
  a string under `StringifyNumbers`, an empty list went out as `null` under `encoding/json` and its
  variant was not found again, a marshaler writing a time as Unix seconds had the check refuse the
  union's own merge, `RejectUnknownMembers` refused a member one variant declares and another does
  not, and a caller's unmarshaler that buffers a model, as the SDK's own unions do, handed one price
  the product of another. A `Holder` of such a union read back equal under each (Go 1.27.5).
- **A check passes when one set field's does** ([when a check
  runs](../../refine/constraints.md#check-timing)), reports every set field's failures when
  none does, and reports a struct with no field set. With no sum to close, the struct has no marker,
  no wrapper and no switch-completeness test.
- **A member any set field redacts** ([redaction](../../refine/redaction.md#a-redacted-value)) is
  the marker where the union is [rendered](models.md#rendering), whichever set field holds it. A
  variant that can hold plainly a value at a position another redacts, as a member, a list's element
  or within a map, a catch-all or an `any`, is held as a `runtime.Secret[*Account]`, whose `Value()`
  is the pointer, nil where the variant does not admit the value. `fmt` prints a pointer below the
  struct it is handed as an address, but follows it under a verb a pointer has no form for, `%s`
  among them: held as an `*Account`, such a member showed in 2,107 of 2,912 renderings, an
  unexported field of a caller's struct included, where no method of the union's is asked, and held
  so in none (Go 1.27.5).

## Discriminators

`LowerDiscriminators` emits a tag-dispatched `UnmarshalJSONFrom` that peeks the discriminator
**wire** key (never the Go field name) and dispatches by `Mapping`, then `DecodeOnlyRoutes` (routes
accepted on decode alone), then recognition, then `Default`; typed factory functions; and a
`MarshalJSONTo` that writes the tag ([the shared rule](../../refine/unions.md#discriminators)). Go
declares the pair on the union's struct.

The pair is `encoding/json/v2`'s `MarshalerTo`/`UnmarshalerFrom`, not v1's `MarshalJSON`/
`UnmarshalJSON`, because only the v2 methods see the caller's encoder and decoder. `MarshalJSONTo`
writes the variant straight to the caller's `jsontext.Encoder`. A tag may sit anywhere in its
object, so `UnmarshalJSONFrom` buffers the one value it dispatches (`dec.ReadValue()`), scans it for
the tag without decoding the rest, and decodes the variant from that buffer under `dec.Options()`,
but in a union one of whose variants recognition finds ([above](#an-inclusive-union)): the options
the caller decoded under reach the body of a variant the tag picks. A v1 `UnmarshalJSON` receives
only bytes, so it decodes the variant under options of its own choosing, never the caller's, and a
type-specific decoder the caller registered with `json.WithUnmarshalers` stops applying at the first
union. The client's integer readers reach a variant so ([integers](types.md#integers)). `ir/json.go`
is the worked example: `(*TypeRegistry).UnmarshalJSONFrom` buffers each entry, `stringMember` finds
the `kind` tag by token scan, and `decodeTypeDef` decodes the concrete kind under the decoder's
options.

`MarshalJSONTo` picks tags from `Mapping` alone, never writes a `DecodeOnlyRoutes` tag (a
`DecodeOnlyRoutes` entry is never an own tag), and writes a variant's tag as [the shared
rule](../../refine/unions.md#the-tag-a-variants-value-carries) says. A base's own shape that leaves
the member optional is written as a variant with several own tags is. Where another variant with one
own tag is a struct declaring the member and its wrapper holds it by value, the method sets the
field on its copy and writes that straight to the encoder. For any other variant with one, a union,
a struct its wrapper holds through a pointer, which a copy would write through to the caller's
value, or one declaring no such member, it encodes the variant under `enc.Options()`, within [the
limits](models.md#nesting) of the value around it, and writes the object out again with the tag at
its member, or first where the object has none, reading it once and decoding nothing beneath it. A
variant with several own tags, or with none, is written as it is once its tag is checked. In a union
one of whose variants recognition finds, each of these is written under the runtime's options in
place of the encoder's ([above](#an-inclusive-union)).

A tag routed to a base that reads the same member and does not route it means the base's own shape
([the shared rule](../../refine/unions.md#a-polymorphic-base)), and the base's codec, handed it, may
find no route for it. So the outer codec decodes `DogBase` itself and hands over the `Dog` holding
it, and its encoder refuses a `Dog` holding anything else under that tag.

## `Payment` in Go

The IR and the plan are in [unions](../../refine/unions.md#a-discriminated-union).

- **refine.** Go has no sum type → `LowerUnions` declares the struct, its sealed interface and a
  wrapper per variant: `type Payment struct{ Value PaymentVariant }`, with `PaymentCard` and
  `PaymentBankTransfer` implementing an unexported marker. `LowerDiscriminators` reads `Mapping` (and
  `DecodeOnlyRoutes` on decode alone, both keyed by **TypeID**) and generates, on the struct, an
  `UnmarshalJSONFrom` that peeks the `"type"` wire key and dispatches; a tag that selects no
  variant, with no `Default`, lands in `PaymentUnknown` on an open union and is a coded decode error
  on a closed one, never a nil that reports nothing. Variant identity survives →
  `NewPaymentCard(...)`.
- **emit.** Printer emits the struct, the interface, the wrappers and markers, and the
  `UnmarshalJSONFrom`/`MarshalJSONTo` pair keyed on the **wire** name `"type"`. The
  switch-completeness test guarantees every variant is handled.
