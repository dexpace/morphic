# Values

Part of the [IR design](./README.md). The typed-data channel, kept separate from the type graph.

Defaults, constants, literal types, enum member values, and examples are *typed data*, kept
separate from the type graph (TypeSpec's Type-vs-Value split):

```go
type Value struct {
    Kind ValueKind                // "null" | "bool" | "string" | "number" | "bytes" | "symbol" |
                                  // "list" | "object" | "reference" | "constructor" | "infinity" | "negative-infinity" | "nan"
    Bool        bool
    String      string            // payload for "string" AND "symbol"
    Number      BigVal            // arbitrary precision, decimal string form
    Bytes       []byte            // base64 in JSON form
    List        []Value
    Object      []Field           // ordered; Field{Name string; Value Value}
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

`BigVal` is a decimal-string wrapper: no float64 round-tripping anywhere in the IR. Its text is a
JSON number: `NewBigVal` drops a leading `+`, gives the integer part one digit, drops a trailing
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

`infinity`, `negative-infinity` and `nan` are the IEEE 754 values no `BigVal` holds, each a kind of
its own with no payload. A protobuf field may default to `inf`, `-inf` or `nan`, and every target
language with an IEEE float type has a constant for each, so a source stating one is lossless only
if the value channel can too. They are kinds rather than a flag on `number`, so a consumer switching
on `Kind` meets them as kinds it must handle, never as a `number` whose `Number` is empty; a NaN
keeps no payload bits, which no source format states. Keeping the decimal channel finite is still
the rule: `BigVal` stays a JSON number, and `ir.Decimal` never reads one of these. No JSON instance
is non-finite, so no OpenAPI or AsyncAPI document lowers to them.

## Admission verdicts

Whether a type admits a value is answered by one value admission reader
(`ir.ValueAdmissionReader`), in one of three verdicts (`ir.Admission`):

- **yes** (`AdmitsYes`): the reader read every fact the IR holds about the type that bears on the
  value, and each admits it. A consumer may act on a yes, as the OpenAPI fold adopts a default only
  on one.
- **no** (`AdmitsNo`): a fact the reader read refuses the value, whatever the facts it did not read
  say. `pass.Validate` reports a value the reader judges only on a no.
- **unknown** (`AdmitsUnknown`): no fact read refuses the value, and one the reader does not read
  might, such as a `Pattern`, a `Precision` or a `Scale`, an entry `Unmodeled` keeps for validation
  or from a degraded lowering, a type no lookup finds, a cycle, a value nested past the reader's
  depth bound, or a fact the source format holds. Unknown is neither: a consumer acting on a yes or
  on a no does nothing on an unknown.

One reader reads each node, alias chain, model composition, union's variants and enum's members once
for its life, so a change to one it has read goes unread. `pass.Validate` asks one for its run, and
the OpenAPI compiler's folds one for theirs, which reads a model a later settlement places members in
as it first read it. A caller whose types change between calls judges each span of them through a
reader of its own (`ir.ValueAdmissionReader.Fresh`), as the discriminator route settlement does for
each model's table. A variant whose model requires a member an object lacks, and composes no entry
the flattening leaves unflattened, is refused without that model opened, as opening it would refuse
it. Every judgment of one type against one node of a value is counted, and `AdmitsAtPositionWithin`
stops at a limit, unknown.

The same three verdicts say whether a primitive kind admits a value (`ir.PrimitiveAdmits`, the
one judge of a kind's grammar) and whether a value is a multiple of a `MultipleOf`
(`ir.MultipleOfAdmits`). A kind with no judge answers unknown: `bytes`, whose values an encoding
writes, and a kind ir does not declare. The IEEE 754 kinds (`float32`, `float64`, `float` and
`decimal128`) admit a value of kind `infinity`, `negative-infinity` or `nan`, which no other kind
but `any` admits ([containment](./primitives.md#containment)). Against a type's or a position's
numeric bounds an infinity lies past every limit on its side: `infinity` meets every minimum and
exclusive minimum and fails every maximum and exclusive maximum, and `negative-infinity` the
reverse. `nan` is ordered against no limit, so it fails every bound and is admitted only where none
applies. Neither is a multiple of a `MultipleOf` step, no division by one making it an integer, and
beside a `Precision` or a `Scale` a yes is unknown, as it is for a number.

Two facts are in the terms of the source format the IR was compiled from, which ir holds no grammar
of: an `Encoding` naming a format, and an `Unmodeled` entry kept under `no_ir_home`, a keyword with
no field. The reader asks the source format's reading (`ir.SourceFormatAdmissions`), which the
format's compiler supplies, to judge a value against each, and counts its yes and its no as facts
read. A reader given none, as `pass` builds its own, answers unknown wherever it would have asked:
such a fact is then unread, so it never makes a yes, and a value only it would refuse is not
refused.

## Values held to their type

`pass.Validate` reports a default a position's type does not admit, `pass/default-outside-type`, and
an example it does not admit, `pass/example-outside-type`, each a warning. They are two codes because
a default is written into the code an emitter generates and an example reaches its documentation. The
reading is an enum's members, a literal's value and null where the position is not nullable, in that
order, and past those the value is judged as the one value admission reader judges it at the position
(`ir.ValueAdmissionReader.AdmitsAtPosition`), against the type and the bounds the position declares
beside it, and reported only where it says no. That reads the value's kind and each primitive's
grammar (a fixed-width integer's range, whole numbers for an integer, a date's, a time's, a `uuid`'s),
the bounds of the type, of the alias scalars it reaches and of the position, `MultipleOf` and
`UniqueItems` among them, an enum's bounds over a member it lists, a union by its variants, a `Model`
by its composition, a list's elements and an object's members. These readings stay `pass`'s own, the
reader's being another and which stands not yet settled: a value of another kind than bytes or a
string is refused at a `bytes` type, a string there is not measured, a number no `Decimal` holds,
which `irverify` reports, is not judged, and a symbol at a string type is judged as the text it
holds. The reader asks no source format here,
so a value only an entry kept verbatim would refuse is not reported. Nor does it refuse a value a fact
it cannot read may admit: one of another kind than a container or a `Model` a heuristic shaped
(`Provenance.Inferred`), here at the position too; a member a `Model` closed after composition does
not evaluate where a model of its composition keeps an entry it cannot read, which may evaluate it;
and an object an `anyOf` refuses only through members its variants, each closed after composition,
leave unevaluated, which another variant matching it may evaluate. A member a map the composition
names is evaluated, the map judging its value. A value that is a reference or a
constructor, a type holding anything (an alias chain ending at the top type included), an external
type, an unknown type and a position written in an encoding are not judged. The sites are a property's, a parameter's and a header's default and
examples, a type's own examples (a null one says the example is absent and is not judged), and in an
operation's examples each input parameter against the parameter it names, and the error content
against the error's type. One run judges its values in at most `maxValueJudgments` judgments: the
value they run out at draws the error `pass/budget-exceeded`, and it and every value after it go
unjudged.

An enum's members are values its own bounds hold too. `pass.Validate` reports an `Enum` whose
`Constraints` refuse some of its members, `pass/enum-member-outside-bounds`, a warning at the enum
naming each such member and each bound refusing it, as the value admission reader judges the member
against the enum: a member only a `Pattern` may refuse is not named, as the reader evaluates no
pattern and answers unknown. An enum whose bounds refuse every member holds no value of its set, one
defect of the position, which the compiler that wrote it reports (the OpenAPI compiler's
`openapi/unsatisfiable-schema`), so `pass` draws nothing of it ([enums](./enums.md#bounds)). Nor
does an enum whose bounds admit no value of its kind at all, which draws
`pass/bounds-admit-no-value` alone, the bounds being the cause
([constraints](./constraints.md#constraints)).

Not judged: a content's and a message's examples, which are in a media type's format, not the type's
value (whether a JSON content's are held is #1949); a scenario's `Body` and `Output`, which are one
content and one response, so no single type; a variant's and an enum member's examples; and
`Pattern`, `Precision` and `Scale`.
