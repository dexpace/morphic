# Unions in TypeScript

A union is a union type. Nothing decodes one: the value is the JSON that arrived, and the caller's
own `switch` or `in` tells its variants apart. Every example here compiled as described with 5.0.4,
5.2.2, 5.4.5, 5.6.3, 5.7.3, 5.8.3, 5.9.3, 6.0.3, 7.0.2 and 7.1.2.

```ts
export type Payment = Card | BankTransfer | runtime.UnlistedVariant<"type">;

switch (payment.type) {
  case "card": return payment.number;       // Card
  case "bank": return payment.iban;         // BankTransfer
  default: return String(payment.type);     // what this version does not list
}
```

## The four wire shapes

| Shape | Type | A caller tells variants apart by |
|---|---|---|
| tagged | the variants, and `UnlistedVariant<"type">` | the tag, with `switch` or `===` |
| tagged, in an envelope | `{ kind: "card"; value: Card } \| …` | the envelope's tag |
| key-tagged | `{ s3: S3 } \| { gcs: Gcs } \| UnlistedVariant` | `"s3" in value` |
| untagged | the variants, and `UnlistedVariant` | `typeof`, `Array.isArray`, or `in` with a member one variant alone has |

A tuple's tag is its element at `TupleElementIndex`, a literal type there, which `switch (value[0])`
narrows by.

**An inclusive union is the same type.** A TypeScript union admits a value of several variants, so
the value stays the one object it is, typed by each `in` in turn. So `plan.Type.Inclusive` decides
nothing here, and neither does `StrictOneOf`: no variant is chosen, so none is chosen wrongly.

## The unlisted variant

An open union ends in `UnlistedVariant`, a type of the runtime's, for a value of no variant the
document lists:

- **Tagged**, it has the tag, typed as the runtime's `Unlisted`, and every other member as
  `unknown`. `String(value.type)` reads the tag, whether text or a number.
- **Untagged**, it declares no member, so `in` narrows past it. What is left once each variant is
  excluded is `UnlistedVariant`, which a caller logs or passes on.

**`Unlisted` is an enum the runtime declares and never defines**, `declare enum`, one of text and
one of numbers, which emits no code. It is not named `Unknown`, as the other targets' fallback is,
since `unknown` is TypeScript's own word for any value. Each has two members, a text beginning with
U+0000 and the smallest fractions a double holds, since a number equals a member of its value, and
one without a value admits every number. So no literal a document lists equals a member, an
intersection of the two is `never`, and narrowing rests on that: each `case` leaves its variant
alone, in an intersection with a tag ([below](#the-tag)) and in a [model narrowing a
union](#a-model-narrowing-a-union) too. Two other spellings were compiled and lost (5.0.4 to 7.1.2).
A string with a brand meets a literal without becoming `never`, so a variant whose own tag is an
open enum stayed in every `case`. An object is `never` beside a model that declares the tag
`string`, so the unlisted variant was gone from its `default`.

It makes the compiler ask for the `default` a new variant needs. A `switch` over the listed tags
alone leaves its function without a return on every path (`TS2366`). The value may be sent back as
it came, and no literal satisfies the type, so a caller builds only what the document lists.

The cost is that a member every variant shares reads as `unknown` on a tagged union before it is
narrowed, and not at all on an untagged one. Typing the tag `string` in place of the runtime's type
defeats the union: `"card"` is a `string`, so `case "card"` leaves the unlisted variant in, and
`payment.number` does not compile.

A union the plan leaves closed has no such member. Its type then says a value is one of its
variants, and a value that is none arrives all the same.

## The tag

A variant states its tag as a literal type, so TypeScript narrows by it. A required enum of one
member is its literal ([enums](types.md#enums)), which serves as it stands. Any other variant is
intersected with the tags `Discriminator.Mapping` routes to it:

```ts
export type Service =
  | (HttpService & { type: "http" })
  | (TcpService & { type: "tcp" })
  | runtime.UnlistedVariant<"type">;
```

Each tag is written in its member's kind, `true` or `10016`. Of the 646 variants the golden spec's
tags route to, 539 serve as they stand (spec @490dda2e). The others need the intersection: 60 state
the one tag and leave it optional, where a value with none would compile, 37 list several, and 10
declare a plain string. One declaring no such member needs it as well, and so does one whose shape
leaves a `readOnly` tag out, which is the one member a shape leaves out with no `?: never` ([a shape
per lifecycle](models.md#a-shape-per-lifecycle)): `never` beside the tag would leave no value a
caller could send.

**The caller writes the tag.** The [shared
rule](../../refine/unions.md#the-tag-a-variants-value-carries) has an encoder write it. Here the
type asks for it, and a value without it, or with another variant's, does not compile. There is no
factory, since a literal is shorter than its call. The two rules differ for a JavaScript caller and
for a cast, whose value is sent as given.

A route in `DecodeOnlyRoutes` adds nothing to the type, since an intersection adds no literal to a
variant that states its tag, and a caller could send what it did add. The union's documentation
names each such tag and the variant it means, and a value carrying one reaches `default`. A variant
no tag routes to keeps its own type, so every `case` keeps it too where its tag is a plain string,
and `Discriminator.Default` is documented on the union.

A numeric tag compares as JSON compares it, since `10016.0` is 10016 once read.

## A model narrowing a union

A model composing a union beside members of its own is an intersection, so `plan.Type.Composed` is
not read ([inheritance](../../refine/models.md#inheritance)):

```ts
export type Rule = { id: string; enabled?: boolean } & Payment;
```

TypeScript distributes the intersection itself, so `switch (rule.type)` narrows as above. A variant
that cannot meet the model, its `kind` pinned to another value, reduces to `never` and leaves the
union, as the plan leaves its entry out. A member both sides declare has both types at once, which
is what `allOf` asks. In a shape the two can disagree on whether the member is there, as where a
variant's `id` is `readOnly` and the model requires one it may send, and `never` beside `string`
leaves no value. Such a shape is written from `plan.Type.Composed` instead, a union of its entries,
each flattened as Go and Kotlin declare it. The golden spec has 83 such intersections, a shape's own
counted.

**A union that lists the model is no part of it.** `Shape: {oneOf: [Circle, Square]}` beside
`Circle: {allOf: [Shape, …]}` is the usual parent and child, `plan.Type.Unflattened` holds `Shape`
for `Circle`, and the model narrows nothing ([inheritance](../../refine/models.md#inheritance)):
`Circle` is its own members alone, with no intersection and no diagnostic.

Two unions in one composition are two intersections. One case is refused (`TS2456`): a model no such
union lists that reaches itself through its union's variants with no member between, `M = { id:
string } & U` where `U = A | V` and `V = { v: string } & M`. There the reference that closes the
cycle is typed as the model's own members alone, and the target reports the model as
`emitters/typescript/unsupported-composition-cycle`.

## A polymorphic base

A base with a discriminator, or an abstract one, is the union of its subtypes and, unless it is
abstract, of its own shape:

```ts
export type Pet =
  | (Cat & { kind: "cat" })
  | (Dog & { kind: "dog" })
  | (PetBase & { kind: "Pet" })
  | runtime.UnlistedVariant<"kind">;
```

Each is intersected with its tag as [a union's variant](#the-tag) is, a subtype inheriting `kind` as
a plain string. `PetBase` is the alias of the base's own members, its name the type's words and
`base`, keyed as a symbol derived from the type. The golden spec has no polymorphic base.

## A null a variant admits

`null` is a member of the union type at the reference that admits it, as [the shared
rule](../../refine/unions.md#a-null-a-variant-admits) holds it, and never inside a variant.
