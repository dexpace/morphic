# Models in TypeScript

## The model's type alias

```ts
export type User = {
  id?: string;
  name: string;
  email?: string;
};
```

A model is an alias of an object type, since the value it types is what `JSON.parse` made and never
an instance of a class. An `interface` was weighed: a caller cannot pass one to a function taking
`Record<string, unknown>`, as loggers do, and can pass an alias (5.0.4, 6.0.3, 7.1.2). A union and
an intersection are aliases too, so a model that starts to narrow a union keeps its form. It costs a
caller declaration merging, and no time: the golden spec's types compiled in 2.7 s as interfaces and
2.3 s as aliases (6.0.3).

`plan.Type.FlattenedProperties` is written out in each model, as on the other targets
([inheritance](../../refine/models.md#inheritance)). A member's documentation is its own, followed
by its format, its default and its bounds.

## Member names

**A member is spelled as the API spells it**, quoted where that is no identifier: `created_on`,
`"og:title"`. The same holds of a request's field for a parameter ([the request
type](operations.md#the-request-type)). So a value logged, a request in the API's documentation and
the caller's code all say one name. No two members of a model can collide, no member meets a
reserved word, and none is renamed by an acronym table.

A cased name was the alternative. It needs a codec ([a value is its
JSON](overview.md#values-as-json)) and would respell 13,430 of the golden spec's 57,419
members. Its merit is the language's convention.

A name JavaScript gives every object needs care, and the golden spec has none:

- **An optional member named `constructor`, `toString` or another member of `Object.prototype`**
  reads as that function where it is absent, and a literal leaving it out does not compile, its
  inherited type being no fit (`TS2322`). The target reports it as a warning
  `emitters/typescript/inherited-member-name`, and the member's documentation says to ask
  `Object.hasOwn` first, and to build a value without it by a cast. A shape that leaves such a
  member out declares no `?: never` for it, which every literal would fail. The runtime reads every
  path so.
- **`__proto__`** arrives as an ordinary member, but `{ "__proto__": v }` written as a literal sets
  the prototype and sends nothing. Its documentation says to write `{ ["__proto__"]: v }`.

## Optionality

The four states are the [shared
table](../../refine/models.md#optionality--nullability--presence-inv8)'s, with no wrapper:

| State | Type | A caller reads | A caller sends |
|---|---|---|---|
| required, non-null | `name: T` | `T` | a value |
| required, nullable | `name: T \| null` | `T` or `null` | a value or `null` |
| optional, non-null | `name?: T` | `T` or `undefined` | a value, or nothing |
| optional, nullable | `name?: T \| null` | `T`, `null` or `undefined` | a value, `null`, or nothing |

`undefined` is absence, both ways. The writer leaves out a member holding it, so in a merge patch
`{ email: undefined }` leaves the member as it was and `{ email: null }` removes it.

Whether a caller may write that `undefined` is its own setting. With `exactOptionalPropertyTypes`
off `{ email: undefined }` compiles, and with it on it is refused (`TS2375`), as is a variable that
may hold `undefined`. The declarations are the same for both, and what is sent is too. Writing every
optional member `T | undefined` would admit it under either, and was not taken, since a caller turns
the setting on to be told.

A `null` for a member that admits none is handed on as it came.

## A shape per lifecycle

Each [shape](../../plan/types.md#the-declaration-a-shape-takes) is an alias of its own, or `export
type UserCreate = User` where it is the read one. **A shape a caller writes declares the members it
leaves out, each as `?: never`**, where the read shape says nothing of one only a request carries:

```ts
export type UserCreate = {
  /** Set by the API, and never sent. */
  id?: never;
  name: string;
  email?: string;
  password?: string;
};
```

Without that line a read `User` fits a `UserCreate`, since only a fresh object literal is checked
for members its type lacks. It would compile, and its `id` would be sent. With it,
`update(id, { body: user })` and `{ ...user, name: "x" }` are both refused, on 5.0.4 to 7.1.2, as Go
and Kotlin refuse them. The caller removes what the API sets:

```ts
const { created_on, legacy_flags, managed_by, type, ...editable } = account;
await client.accounts.accountsUpdateAccount(account.id, { body: { ...editable, name: "Renamed" } });
```

The line costs a caller one break: a `readOnly` member the API adds is refused in such an `editable`
until it is removed too. The surface reports it as additive, as the shared rules do a member added.

Three things still pass. An undeclared member travels, a JavaScript caller or a cast bypasses the
types, and a value typed `unknown` holds anything. **What is sent is always the value given.**
Removing undeclared members at run time would need a table per type.

Two kinds of member a shape leaves out have no such line: one named as `Object.prototype`'s are
([above](#member-names)), and a tag that routes to the model in any union or base holding it as a
variant, directly or through a union or a base nested there, or the tag of a union the model itself
narrows ([the tag](unions.md#the-tag)): beside the tag the union intersects it with, or beside its
`UnlistedVariant`, `never` would leave no value of it. Every type of the golden spec so written
compiled.

## Catch-alls

A catch-all is an index signature. TypeScript requires each declared member to fit it (`TS2411`), so
its type is the catch-all's, each of its `Patterns`', each declared member's, one the shape leaves
out among them, since a value read and rid of it still has its type in its signature, and each
[tag's](unions.md#the-tag) a union around it adds together, and `undefined` where a member is
optional or left out of the shape, without which a caller whose `exactOptionalPropertyTypes` is off
fails on a declaration that compiles here. A map a model composes, which `plan.Type.Unflattened`
holds, is a catch-all of its value's type so:

```ts
export type Labels = {
  count?: number;
  [member: string]: string | number | undefined;
};
```

A catch-all of `unknown` needs none added. 135 of the golden spec's models declare members beside a
catch-all, 56 of them a typed one. Typing the whole model as an intersection keeps each exact and
lets no literal be written.

A member `plan.Type.UndeclaredRequired` lists is a required member. Beside a catch-all it is typed
as the catch-all's `Value`, or as the index signature is where the catch-all has `Patterns`, since
TypeScript refuses `unknown` beside a narrower signature (`TS2411`), and with no catch-all it is
`unknown`.

## Unknown members

**An undeclared member is kept.** The [shared rule](../../refine/models.md#unknown-members) has a
decoder drop it, and here nothing decodes. It is in the object at run time, absent from the type,
and goes back out where the caller sends the object back. With `plan.Policy.OpenModels` off,
refusing it is [a setting that cannot
apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply), which the target reports as
`emitters/typescript/setting-not-applied`.

A [free-form object](../../plan/types.md#a-free-form-object) is a map, `{ [member: string]: unknown
}`. A closed one with no member, and a read shape that holds none, a model's whose every member is
`writeOnly`, are written the same, their documentation saying they have none, since `{}` admits a
number and a string, and would make an untagged union holding it admit any literal. Six of the
golden spec's models have such a read shape. A shape a caller writes that holds none keeps its `?:
never` members and nothing else, `managed_by` of an account's update among the golden spec's, which
admits `{}`, no number, no string and no value read (5.0.4 to 7.1.2).

## Redacted members

A redacted member has its ordinary type, and a value holding it is a plain object, which
`console.log` and `JSON.stringify` show whole. So its documentation says:
`Secret. Printing this value shows it.` What the [shared
rule](../../refine/redaction.md#a-redacted-value) asks beyond that is of what the SDK writes, and it
holds:

- the runtime writes no value of a body: an event has no member for one, and a failure's message is
  its status ([failures](errors.md#what-a-failure-prints));
- a redacted parameter is `[REDACTED]` in the URL as shown.

A runtime wrapper for a secret, `runtime.Secret<string>`, was weighed. It is the one design that
would hide the value in a caller's own log, and it needs a codec for each of the golden spec's types
that reach one of its 259 secret members.

## Nesting

The scan that finds long integers also counts depth and values ([how the runtime reads and writes
them](types.md#the-runtimes-integer-reader-and-writer)), so a body past `Nesting.MaxDepth` or
`MaxValues` is one that does not decode. A body nested 65 levels, and one holding 20 million values,
were refused, the second in 0.2 s (Node.js 22.24.0). Writing walks the value to the same limits. A
value holding itself was refused at the 65th level, and one sharing each child at 60 levels after
16,777,216 values, in 0.1 s.

`JSON.parse` read 20,000 levels, and `JSON.stringify` ended in a `RangeError` past 4,167 on Node.js
22.24.0. The reviver that restores long integers ended past 2,318. So the target holds to a
`MaxDepth` of 2,000 at most and reports a larger one as a setting that cannot apply.

The SDK prints, hashes and compares nothing. A `validate` function stops at the same limits
([constraints](../../refine/constraints.md)).

## Recursive references

An alias may name itself through an object, a list or a map, so the cycles Go must break need
nothing here. A list, a map or a tuple whose cycle holds nothing else, which would otherwise be
written in place without end, declares an alias for itself, `type Tree = Tree[]` or `type Chain =
[string, Chain?]`; what it declares on Go and Kotlin is open (#2675). One made of unions and scalars
alone is refused (`TS2456`): `A = B | string` beside `B = A | number`. Each admits what the others
of its cycle do, so each is written as the union of every variant the cycle's unions hold outside
it, here `string | number` for both, as it is for a cycle of three or more.
