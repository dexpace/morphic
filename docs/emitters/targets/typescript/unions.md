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
| untagged | the variants, and `UnlistedVariant` | `typeof`, `Array.isArray`, or `in` with a member one variant alone has, once a variant that holds any member is told apart |

A tuple's tag is its element at `TupleElementIndex`, a literal type there, which `switch (value[0])`
narrows by.

`in` leaves a variant whose type holds any member. A tagged union nested in an untagged one is such
a variant, through its own `UnlistedVariant`, so a caller asks for its tag first (`"kind" in value`)
and then switches on it. Of two nested so under tags of different names, each holds the other's tag
as any member, and a caller casts once it has read the tag. A map and a model with a catch-all are
others, which `in` never tells from a variant declaring the member: the caller reads the member as a
union of both types.

**An inclusive union is the same type.** A TypeScript union admits a value of several variants, so
the value stays the one object it is, typed by each `in` in turn. So `plan.Type.Inclusive` decides
nothing here, and no variant is chosen wrongly, none being chosen. Nor is a value several variants
of a `oneOf` admit refused: `plan.Policy.StrictExclusive` on is [a setting that cannot
apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply), reported as
`emitters/typescript/setting-not-applied`.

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
alone, in an intersection with a tag ([below](#the-tag)) too. Two other spellings were compiled and
lost (5.0.4 to 7.1.2). A string with a brand meets a literal without becoming `never`, so a variant
whose own tag is an open enum stayed in every `case`. An object is `never` beside a model that
narrows the union and declares the tag `string`, so the unlisted variant was gone from its
`default`.

It makes the compiler ask for the `default` a new variant needs. A `switch` over the listed tags
alone leaves its function without a return on every path (`TS2366`). The value may be sent back as
it came, and no literal satisfies the type, so a caller builds only what the document lists, but for
a tag typed `number`, a variable's or a sum's, which TypeScript takes for a member of a numeric
enum.

The cost is that a member every variant shares reads as `unknown` on a tagged union before it is
narrowed, and not at all on an untagged one. Typing the tag `string` in place of the runtime's type
defeats the union: `"card"` is a `string`, so `case "card"` leaves the unlisted variant in, and
`payment.number` does not compile.

A union the plan leaves closed has no such member. Its type then says a value is one of its
variants, and a value that is none arrives all the same.

## The tag

A variant states its tag as a literal type, so TypeScript narrows by it. A required enum of one
member is its literal ([enums](types.md#enums)), which serves as it stands. Any other variant is
intersected with its own tags, those `Discriminator.Mapping` routes to it and its tag member admits,
and, of a union nested there by the same member, that its own discriminator routes ([the shared
rule](../../refine/unions.md#the-tag-a-variants-value-carries)), since a tag its member refuses
would leave no value of it:

```ts
export type Service =
  | (HttpService & { type: "http" })
  | (TcpService & { type: "tcp" })
  | runtime.UnlistedVariant<"type">;
```

Each tag is written in its member's kind, `true` or `10016`. A variant with no tag of its own keeps
its type where its member is a plain string or a number. Where the member lists values, a boolean's
two among them, the variant is intersected with that member typed as `Unlisted`, the values no route
gives another variant and `null` where the member admits it, optional where it was. Where a shape of
it declares no such member, or its value is no object, as the list GitHub answers for a directory
beside a file's object is not, it is intersected with `{ type?: runtime.Unlisted<string> |
runtime.Unlisted<number> }`: TypeScript reads no member that a variant of the union lacks, so
without it no `case` compiled for any of them (`TS2339`, 5.0.4 to 7.1.2), and from 5.9.3 on `{ iban:
"x", type: "card" }` was a value of the union. A union that is such a variant has its variants
written in its place, those one tagged by the same member routes each with its own tag unless the
outer union routes that tag elsewhere, and its `UnlistedVariant` beside the same `{ type?: … }`. Of
the 648 variants the golden spec's tags route to, 541 serve as they stand (spec @490dda2e). The
others need the intersection: 2 are unions themselves, 58 state the one tag and leave it optional,
where a value with none would compile, 37 list several, and 10 declare a plain string. One that is
an object declaring no such member needs it as well, and so does one whose shape leaves a `readOnly`
tag out, which is the one member a shape leaves out with no `?: never` ([a shape per
lifecycle](models.md#a-shape-per-lifecycle)): `never` beside the tag would leave no value a caller
could send. Where such a variant, or one of a union it is, has a typed catch-all, the tag's literal
is among the types of its index signature.

**The caller writes the tag.** The [shared
rule](../../refine/unions.md#the-tag-a-variants-value-carries) has an encoder write it. Here the
type asks for it, and a value without it, or with another variant's, does not compile unless a
variant owning no tag admits it, as one whose tag member is optional does a value without it. There
is no factory, since a literal is shorter than its call. A value annotated with the own exported
type of a variant intersected with its tag may not fit the union (`TS2345`), and where the tag is
optional fits only under `exactOptionalPropertyTypes`, which then lets a value holding no tag
through too. So the documentation of each such variant gives the type that fits, the union
intersected with any one tag the variant owns, `JwtKey & { alg: "HS256" }`. The two rules differ for
a JavaScript caller and for a cast, whose value is sent as given.

A route in `DecodeOnlyRoutes` adds nothing to the type, since an intersection adds no literal to a
variant that states its tag, and a caller could send what it did add. The union's documentation
names each such tag and the variant it means, and a value carrying one reaches `default`, as one
does that arrives without a tag its variant leaves optional. Every `case` keeps a variant that owns
no tag where its member is a plain string or number, and `default` then keeps every variant, and
`Discriminator.Default` is documented on the union.

A numeric tag compares as JSON compares it, since `10016.0` is 10016 once read.

## A model narrowing a union

A model composing a union beside members of its own is the union of the entries the plan composes it
into ([inheritance](../../refine/models.md#inheritance)), each an object type over the entry's
flattened members, intersected with the tag of each union its `SelectedVariants` passes through as
[any variant](#the-tag) is, and, for each of those unions that is open, the model's own members
beside its `UnlistedVariant` and the tags of the unions around it:

```ts
export type Rule =
  | { id: string; enabled?: boolean; type: "card"; number: string }
  | { id: string; enabled?: boolean; type: "bank"; iban: string }
  | ({ id: string; enabled?: boolean } & runtime.UnlistedVariant<"type">);
```

So `switch (rule.type)` narrows as above, and each shape and each typed catch-all is the entry's,
read over every member it holds. A `Rule` fits where a `Payment` is asked for unless the model
declares a member more widely than the variant, as one of the golden spec's does its tag, or either
has a typed catch-all.

TypeScript can also write the composition as it is, `{ id: string } & Payment`, which is shorter and
was weighed. It compiles and loses values without a word, each found on 5.0.4 and 7.1.2: a member
one side leaves out of a shape and the other declares is `never` beside `string`; an index signature
on one side refuses the other's members; and where every variant pins a member the model pins
apart, all of them are `never`, and the plan keeps them all.

**A union that lists the model is no part of it.** `Shape: {oneOf: [Circle, Square]}` beside
`Circle: {allOf: [Shape, …]}` is the usual parent and child, `plan.Type.Unflattened` holds `Shape`
for `Circle`, and the model narrows nothing ([inheritance](../../refine/models.md#inheritance)):
`Circle` is its own members alone, with no union and no diagnostic.

**A model adding nothing to its union is an alias of it**, `export type Named = Payment`, as on
every target. Any other whose `Composed` the plan leaves empty, but one over a union that narrows
nothing, which is its own members, is the degrade it is on each: its own members beside `{ [member:
string]: unknown }`, reported as `emitters/typescript/unsupported-composition`. An intersection
would serve some of them, such as a model narrowing two unions no shape of which disagrees with
another, but telling those apart takes a rule of its own, and the golden spec has no such model.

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
a plain string. Where `kind` is an enum of the subtypes' tags, `PetBase` has none of its own, its
name being a tag the enum refuses, and it is `PetBase & { kind: runtime.Unlisted<string> }`: left as
it stood it stayed in every `case`, so `pet.purr` did not compile, and `{ kind: "cat", id: "1" }`
was a `Pet` (5.0.4 to 7.1.2). A subtype that is a base itself, its discriminator reading `kind` too,
is its own shape here, `DogBase & { kind: "dog" }`, as [the shared
rule](../../refine/unions.md#a-polymorphic-base) has it, in an ordinary union too, beside `Dog & {
kind: "lab" }` for a tag `Dog` does route, and one reading another member is the union it is beside
that tag: a union under `kind`'s own tags is `never` beside `kind: "dog"`. `PetBase` is the alias of
the base's own members ([its name](../../refine/unions.md#a-polymorphic-base)). The golden spec has
no polymorphic base.

## A null a variant admits

`null` is a member of the union type at the reference that admits it, as [the shared
rule](../../refine/unions.md#a-null-a-variant-admits) holds it, on an untagged union and on one
tagged in its own object alike, and never inside a variant but for an enveloped or a key-tagged
one's payload.
