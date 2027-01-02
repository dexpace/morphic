# Values

Part of the [IR design](./README.md). The typed-data channel, kept separate from the type graph.

Defaults, constants, literal types, enum member values, and examples are *typed data*, kept
separate from the type graph (TypeSpec's Type-vs-Value split):

```go
type Value struct {
    Kind ValueKind                // "null" | "bool" | "string" | "number" | "bytes" | "symbol" |
                                  // "list" | "object" | "reference" | "constructor" | "infinity" | "negative_infinity" | "nan"
    Bool        bool
    String      string            // payload for "string" AND "symbol"
    Number      DecimalLiteral    // arbitrary precision, decimal string form
    Bytes       []byte            // base64 in JSON form
    List        []Value
    Object      []ObjectField     // ordered; ObjectField{Name string; Value Value}
    Ref         *ValueRef         // reference to a declared constant: {Type TypeID; Member string}
                                  // (TypeSpec enum-member defaults, references to named consts)
    Constructor *ConstructorValue // constructor-built value (TypeSpec scalar constructors)
}

type ConstructorValue struct {
    Scalar TypeID         // the scalar whose constructor is invoked
    Name   string         // constructor name ("fromISO", "now", custom inits)
    Args   []Value
}
```

`DecimalLiteral` is a decimal-string wrapper: no float64 round-tripping anywhere in the IR. Its text is a
JSON number: `NewDecimalLiteral` drops a leading `+`, gives the integer part one digit, drops a trailing
point, and keeps every significant digit and the exponent as written. Its leading significant digit
carries a power of ten within ±(10¹⁸ − 1) (`ir.MaxDecimalExp`), and zero is held at any exponent.
`ir.Decimal` is the one reading of that text (sign, significant digits, that power of ten), never
the value materialized. Order, equality, integrality and the canonical decimal of an [enum
key](./enums.md#member-identity) (`ir.Decimal.String`) all derive from it.

`symbol` is an interned-symbol value distinct from `string` (Erlang atoms: on the native wire
`ok` ≠ `<<"ok">>`). Emitters without a symbol concept render symbols as strings — explicitly,
not accidentally. `constructor` captures values built by named scalar constructors
(`utcDateTime.now()`, `plainDate.fromISO("2024-05-06")`) — inherently non-literal, so compilers
must not fold them.

`infinity`, `negative_infinity` and `nan` are the IEEE 754 values no `DecimalLiteral` holds, each a kind of
its own with no payload. A protobuf field may default to `inf`, `-inf` or `nan`, and every target
language with an IEEE float type has a constant for each, so a source stating one is lossless only
if the value channel can too. They are kinds rather than a flag on `number`, so a consumer switching
on `Kind` meets them as kinds it must handle, never as a `number` whose `Number` is empty; a NaN
keeps no payload bits, which no source format states. Keeping the decimal channel finite is still
the rule: `DecimalLiteral` stays a JSON number, and `ir.Decimal` never reads one of these. No JSON instance
is non-finite, so no OpenAPI or AsyncAPI document lowers to them.

## Admission answers

Whether a type admits a value is answered by one value checker
(`ir.ValueChecker`), in one of three answers (`ir.MatchResult`):

- **valid** (`MatchValid`): the checker read every fact the IR holds about the type that bears on the
  value, and each admits it. A consumer may act on a valid result.
- **invalid** (`MatchInvalid`): a fact the checker read refuses the value, whatever the facts it did not read
  say. `passes.Validate` reports a value the checker judges only on an invalid result, and the OpenAPI fold refuses
  a default only on one, adopting it on a valid or unknown result.
- **unknown** (`MatchUnknown`): no fact read refuses the value, and one the checker does not read
  might, such as a `Pattern` outside the subset it reads ([patterns](#patterns)), a `Precision` or a
  `Scale`, an entry `Unmodeled` keeps for validation or from a degraded lowering, a type no lookup
  finds, a cycle, a value nested past the checker's depth bound, or a fact the source format holds.
  Unknown is neither: a consumer acting on valid or invalid does nothing on an unknown.

One checker reads each node, alias chain, model composition, union's variants and enum's members once
for its life, so a change to one it has read goes unread. `passes.Validate` asks one for its run, the
document it reads being final. A caller whose types change between calls judges each span of them
through a checker of its own (`ir.ValueChecker.WithoutModelCache`): each fold of the OpenAPI compiler, as
a settlement places members between two folds, and the discriminator route settlement for each
model's table. A variant whose model requires a member an object lacks, and composes no entry
the flattening leaves unflattened, is refused without that model opened, as opening it would refuse
it. Every judgment of one type against one node of a value is counted, and so is each pattern the
checker compiles for the first time, and `Check` stops at its `limit` argument, unknown. The checker
lives in `ir` rather than `irfacts` so compilers and `passes` ask it without an `irfacts` dependency
(as [models](./models.md#the-flattening) notes for `FlattenedProperties`).

The same three answers say whether a primitive kind admits a value (`ir.CheckPrimitiveValue`, the
one judge of a kind's grammar) and whether a value is a multiple of a `MultipleOf`
(`multipleOfAdmits`). A kind with no judge answers unknown: `bytes`, whose values an encoding
writes, and a kind ir does not declare. The IEEE 754 kinds (`float32`, `float64`, `float` and
`decimal128`) admit a value of kind `infinity`, `negative_infinity` or `nan`, which no other kind
but `any` admits ([containment](./primitives.md#containment)). Against a type's or a position's
numeric bounds an infinity lies past every limit on its side: `infinity` satisfies every minimum and
exclusive minimum and fails every maximum and exclusive maximum, and `negative_infinity` the
reverse. `nan` is ordered against no limit, so it fails every bound and is admitted only where none
applies. Neither is a multiple of a `MultipleOf` step, no division by one making it an integer, and
beside a `Precision` or a `Scale` a valid result is unknown, as it is for a number.

Two facts are in the terms of the source format the IR was compiled from, which ir holds no grammar
of: an `Encoding` naming a format, and an `Unmodeled` entry kept under `unimplemented`, a keyword with
no field. The checker asks the source format's checker (`ir.FormatChecker`), which the
format's compiler supplies, to judge a value against each, and counts its valid and invalid answers as facts
read. A checker given none, as `passes` builds its own, answers unknown wherever it would have asked:
such a fact is then unread, so it never makes a valid answer, and a value only it would refuse is not
refused.

### Patterns

A `Pattern` is an ECMA-262 regular expression, and a text satisfies it where the expression, written
without flags, finds a match anywhere in it, as ECMA-262's `RegExp.prototype.test` does: `b` admits
`abc` and `^b` refuses it. ir holds no ECMA-262 engine, only the standard library's RE2, which reads
much of the same grammar alike and some of it otherwise. So the checker answers valid or invalid only for a
pattern in the subset both read alike, which it checks on the pattern's text before Go's regexp
compiles it, and only for a text of characters in the Basic Multilingual Plane, since ECMA-262 reads
a character past it as two code units where Go reads one. Every other pattern, and a text holding
such a character or no UTF-8, is unknown, as is bytes beside any pattern, which bounds them as it
does text ([constraints](./constraints.md#constraints)) but which the checker does not read against
octets.

The subset is characters, `\` before ASCII punctuation, `\t`, `\n`, `\v`, `\f`, `\r` and `\x` before
two hex digits of either case; classes and ranges; `\d`, `\D`, `\w`, `\W`, `\b` and `\B`; `^` and `$`;
groups, capturing and `(?:…)`; alternation; and `*`, `+`, `?`, `{n}`, `{n,}` and `{n,m}`, greedy or
lazy. Outside it, so unknown:

- what Go's regexp lacks: lookaround, backreferences and named groups, `\u` escapes, and a `\x`
  before anything but two hex digits, `\x{41}` being an `x` repeated 41 times to ECMA-262;
- what the two read otherwise: `.`, which ECMA-262 refuses for `\r`, U+2028 and U+2029 too; `\s`
  and `\S`, whose spaces differ; `\a`, a bell to Go and an `a` to ECMA-262, and any escape of
  another letter, a digit, a space or a character past ASCII; `[\b]`, a backspace to ECMA-262; `[`
  inside a class, which Go reads as opening `[:alpha:]`; an empty class, `[]` matching nothing and
  `[^]` anything to ECMA-262, where Go reads the `]` as a member; a range with a class escape at an
  end, which ECMA-262 reads as its members and a `-`; and a `{` opening no count, `{01}` being a
  count to ECMA-262 and text to Go;
- what one of them refuses: a flag group, a quantifier with nothing to repeat, after another or
  after an assertion (`^*` and `\b+` compile in Go), a range out of order, an unbalanced group, a
  trailing `\`, a count past 1,000 or a nesting Go's regexp refuses, and a pattern holding a
  character past the Basic Multilingual Plane, which a quantifier after it repeats only half of in
  ECMA-262.

Inside the subset the two read alike, including where a reader might expect otherwise: `$` matches
only at the end of the text, never before a final newline; a negated class matches a newline; `\b`
and `\w` read ASCII word characters alone; a `-` first or last in a class, or after a range, is a
member; and a `]` or `}` outside a class is text. Laziness and the empty-iteration check of
ECMA-262's quantifiers change where a match lies, never whether one exists. The checker compiles each
pattern once for its life, and `ir.CheckConstraints`, which holds no checker, once for each call.

## Values held to their type

`passes.Validate` reports a default a position's type does not admit, `pass/invalid-default-value`, and
an example it does not admit, `pass/invalid-example-value`, each a warning. They are two codes because
a default is written into the code an emitter generates and an example reaches its documentation. The
reading is an enum's members, a literal's value and null where the position is not nullable, in that
order, and past those the value is judged as the one value checker judges it at the
position (`ir.ValueChecker.Check`), against the type and the bounds the position declares
beside it, and reported only where it answers invalid. That reads the value's kind and each primitive's
grammar (a fixed-width integer's range, whole numbers for an integer, a date's, a time's, a
`uuid`'s), the bounds of the type, of the alias scalars it reaches and of the position,
`MultipleOf`, `UniqueItems` and a `Pattern` the checker reads ([patterns](#patterns)) among them, an
enum's bounds over a member it lists, a union by its variants, a `Model` by its composition, a
list's elements and an object's members. These readings stay `passes`'s own, the checker's being
another and which is not yet settled: a value of another kind than bytes or a string is refused at a
`bytes` type, a string there is not measured, a number no `Decimal` holds, which `irverify` reports,
is not judged, and a symbol at a string type is judged as the text it holds. The checker asks no
source format here, so a value only an entry kept verbatim would refuse is not reported. Nor does it
refuse a value a fact it cannot read may admit: one of another kind than a container or a `Model` a
heuristic shaped (`Provenance.Inferred`), here at the position too; a member a `Model` closed after
composition does not evaluate where a model of its composition keeps an entry it cannot read, which
may evaluate it; and an object an `anyOf` refuses only through members its variants, each closed
after composition, leave unevaluated, which another variant matching it may evaluate. A member a map
the composition names is evaluated, the map judging its value. A value that is a reference or a
constructor, a type holding anything (an alias chain ending at the top type included), an external
type and an unknown type are not judged, and of a value written in an encoding only an enum's
members, a literal's value and null are, until #2178 decides which checks an encoding excuses. A
value is written in an encoding where an `Encoding` naming a scheme writes it
([encodings](./constraints.md#encodings)): that of a scalar or a list its type reaches through
aliases, or a position's own, as a property or a header has, which writes its default as it writes
its examples. A parameter's own `Encoding` does not: one naming a scheme, as the HTTP-date one the
OpenAPI compiler infers for a header parameter does, leaves its values judged, since whether an
encoding that keeps the kind excuses it is #2178's to decide. A position's own `Encoding` naming a
`MediaType` and no scheme, as a header declared by `content` has, encodes nothing, so its values are
judged as any other position's are, as are those of a parameter an HTTP binding writes through a
`ContentType`: a JSON media type's example is the value's data, as OpenAPI 3.2 says of an example
whose serialization is JSON, and one in another media type's format is judged so too, though a
string there may be the example written in that format (#2601). The sites are a property's, a
parameter's and a header's default and examples, a type's own examples (a null one says the example
is absent and is not judged), and in an operation's examples each input parameter against the
parameter it names, and the error content against the error's type. One run judges its values in at
most `maxValueJudgments` judgments: the value they run out at draws the warning
`pass/budget-exceeded`, and it and every value after it go unjudged.

A parameter's and a header's own examples are their value as written on the wire, which is how
OpenAPI reads them, so a string example of a list or an object (a model or a map) is that value
written out where the position is written in a style that can write its shape: a parameter an HTTP
binding writes whole under a `Style`, and a header under its `Style`, `simple` where it states none,
unless a `Prefix` spreads its map over fields of its own, as a binding's `Prefix` does, or a media
type writes it, one its own `Encoding` names, as for a header declared by `content`, or a binding's
`ContentType`, whatever `Style` the position states, since OpenAPI gives a `style` written beside
`content` no effect. A style can write a shape where OpenAPI's style table gives it a text: a list
under every style but `deepObject`, and an object under every style, `deepObject` included at any
`Explode`, while `spaceDelimited` or `pipeDelimited` writes either only where it does not explode; a
style the table does not name writes neither. It gives a value that text only where its items or
members are leaves, types whose value travels as one string, number or boolean, as #1731 settled for
the emitters ([values as text](../emitters/refine/text.md#a-value-no-style-arranges)): a list or a
tuple of leaves, a map of leaves, and a model whose flattened members and the values of every
catch-all its flattening reads are leaves, a union of leaves being a leaf, and a union each of whose
variants is a leaf or one of these, whose text may be that of any of them the style writes. So a
string example of a list of objects or of lists, or of an object holding one, is judged under every
style, and under `deepObject` one of a list is judged and one of an object of leaves is not. Such a
string is not read through the style's grammar, so none of what a value in its place is judged for
is judged of it: not its count, not whether it reads as the shape at all, and not its items or
members (#2367, #2311). The string `"8"` under a `minItems` of two draws nothing where `[8]` is
reported, and `a,b` for a list of integers nothing where `[a, b]` is. A number or a bool holds no
delimiter, so it is judged as one item: it is never an object's text, and is the text of a list or a
tuple of leaves, or of a union holding one, only where the style writes a list and the list holding
that item, or holding its text, goes unrefused by the value checker as a value of the type,
counts and the item's bounds included, a union through one of its lists alone. So `true` is four
characters long, and `8` is an item of a list of integers, of strings, of an enum of `8` and `9` and
of one of the strings `"8"` and `"9"`, the text of a tuple of one integer, and under `form` that of
a union of a list of integers and a map, though not under `deepObject`, which writes no list.
Neither is ever the item of a list or a tuple any of whose items may be bytes, a list of a union
holding bytes or a tuple holding bytes beside the item's slot among them: the checker refuses no
number or bool at bytes by its kind, though bytes hold neither, nor holds it to a length or a
pattern, the bounds that bind its text, so the item as itself may go unrefused where its text is
refused, `5` where a `minLength` of 8 refuses `"5"` among them. So one is reported there though its
text may be the bytes, as `1234` is base64 text, or another type its item may be holds it (#2574),
but a union's other list may hold it: `8` for a union of a list of bytes and a list of integers is
the integers' item. Every other number or bool example of a list or a tuple is judged: a bool for a
list of numbers, a fraction for a list of integers, and a number beyond its item's bounds or under a
`minItems` of two. No other binding writes a value in a style, so a parameter bound by RPC, a
message, GraphQL or OTP, or by no binding, one a binding writes only a member of, and a property,
has every scalar example of a list or an object judged, unless an encoding writes it. A default is a
value of the type, written into code, and so is a scenario's input, which holds each parameter's
value whatever its binding, and a type's own examples, which OpenAPI's Schema Object gives without
regard to how a parameter is written, even where the type is a parameter's own, which is where the
OpenAPI compiler keeps an `example` written on a parameter's schema (#2150): a style excuses none of
them. An example's `Value` does not say which form it is in, so one position's examples may mix the
two, and a scalar written as the list's or the object's data, as OpenAPI 3.2's `dataValue` is, goes
unjudged at such a position wherever it could be that value written out, as would a Schema Object's
`example` a lowering placed on the parameter: telling them apart needs `ir.Example` to record the
form, a decision of its own (#2311).

On a non-flags `Enum`, listed members are values its own bounds hold too (on a `Flags` enum,
`Constraints` binds the combined bitmask rather than individual bit constants, so `passes` does not
judge individual `Flags` members, [enums](./enums.md#bounds)). `passes.Validate` reports a non-flags
`Enum` whose `Constraints` refuse listed members, `pass/enum-value-out-of-bounds`, a warning at
the enum naming up to five refused members (summarizing any remainder) with each bound refusing
each, as the value checker judges the member against the enum: a member only a `Pattern`
outside the subset the checker reads may refuse is not named, as it answers unknown
([patterns](#patterns)). A closed enum whose bounds refuse every member admits no value, one defect
of the position, which the compiler that wrote it reports (the OpenAPI compiler's
`openapi/unsatisfiable-schema`), so `passes` draws nothing of it ([enums](./enums.md#bounds)). An open
enum whose bounds refuse every listed member still admits unlisted values satisfying `Constraints`,
so `passes` still warns with `pass/enum-value-out-of-bounds`. Neither draws
`pass/enum-value-out-of-bounds` where the enum's bounds admit no value of its kind at all, which
draws `pass/unsatisfiable-bounds` alone, the bounds being the cause
([constraints](./constraints.md#constraints)).

Not judged: a content's and a message's examples, which are in a media type's format, not the type's
value (whether a JSON content's are held is #1949); a scenario's `Body` and `Output`, which are one
content and one response, so no single type; a variant's and an enum member's examples; and
`Precision`, `Scale` and a `Pattern` outside the subset the checker reads.
