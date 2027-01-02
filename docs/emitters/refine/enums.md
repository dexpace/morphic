# Enums

`plan.Type.AllowsUnknown` tells the refiner whether extensibility must survive, holding every enum
`Enum.Closed` declares open and each the plan's policy opens ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)), and each target lowers an open,
a closed and a flags enum in forms of its own ([Go](../targets/go/types.md#enums),
[TypeScript](../targets/typescript/types.md#enums),
[Kotlin](../targets/kotlin/types.md#enums)). Numeric enums render `Value` through the Values channel
([values](values.md)). Duplicate member values (`allow_alias`) must not be rejected; slice order is
the canonical name for serialization. The open/closed bit, value type, member values, and flags bit
all survived from the IR to this point — Kiota's string-only-closed-enum mistake is designed out
because the fact reached refine.

An enum `plan.Type.AllowsUnknown` marks ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)) lowers to the target's open form
whatever `Closed` says, so a response carrying a member a later version added decodes and keeps its
value. Its constants still name only the surviving members the document lists, which is all `Closed`
asks of what the SDK sends. A `Flags` enum keeps its flags form either way, its value a set of bits,
and an open one keeps a bit no member names.

**An open enum over `bool` declares nothing**, and each use is the target's boolean. An open enum
keeps every value of its type, and a boolean has two, so a type of its own could say nothing its
root's does not, and each caller would convert a flag to read it. Its use's documentation says which
values the document lists, and carries the enum's own description, deprecation and examples
([deprecations](deprecation.md)). On the golden spec 1,340 of 8,911 enums are over `bool`, 1,323 of
them listing one value, as the `success` of a response's envelope does (spec @5b7e5e40, morphic
@dafb5a08).

## An enum with no members

A closed enum with no surviving members — either an empty `Enum.Members` or a closed non-flags enum
whose every listed member `Enum.Constraints` refuses ([below](#a-member-the-enums-bounds-refuse)) —
admits no value ([the empty enum](../../ir/enums.md#the-empty-enum)), and `plan` leaves
`plan.Type.AllowsUnknown` false whatever its `Flags` ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)): opened, a position the document
says accepts nothing would keep every value of its `ValueType`, which is the widening the IR
forbids. A flags one admits no combination either, the empty one, 0, included: the IR states the
empty value space for every closed enum with no members and excepts no `Flags` one. Each target
lowers it in its closed form, a type with no constant whose decoder refuses every value with the
coded error a closed enum gives a value it does not list ([Go](../targets/go/types.md#enums),
[TypeScript](../targets/typescript/types.md#enums), [Kotlin](../targets/kotlin/types.md#enums)), and
whose encoder refuses every value alike wherever the target's type has a value to hand it, as Go's
has its zero value and any conversion. So an optional member of that type decodes only where it is
absent and is sent only unset, a nullable one only as `null`, and a model requiring one decodes and
encodes no value, which is what the document states. It has no example, and a model requiring it
none ([one set of examples](../docs-and-mock.md#one-set-of-examples)). The rule reads the surviving
members (`Enum.Members` after `plan` filters non-flags members refused by `Enum.Constraints`,
[below](#a-member-the-enums-bounds-refuse)), which adding a member — or widening bounds so a listed
member survives — changes: an enum gaining its first surviving member takes the open form, and with
it a meaning, some value, that it did not have. The golden spec declares none admitting nothing.
T-36 holds the rule.

An anonymous enum with no members that every reference to it reaches as `Nullable` admits `null` and
nothing else, which is how an enumeration of `null` alone, a constant of `null`, a type of `null`
alone or a union of nothing else lowers ([the empty enum](../../ir/enums.md#the-empty-enum)). It
declares no type: one with no constant would give a caller nothing to name or hold, since the one
value it is ever handed is the `null` its reference already says it admits. Each use renders in
place as the target's type admitting `null` alone, Kotlin's `Nothing?` and Go's runtime `Null`
([Go](../targets/go/types.md#enums), [TypeScript](../targets/typescript/types.md#enums),
[Kotlin](../targets/kotlin/types.md#enums)), its presence held as any member's is: required, it
decodes `null` alone and writes `null`; optional, it decodes where absent too and is left out unset.
An enum with no members that some reference reaches without `Nullable`, or that a source names,
declares its closed form as above. The golden spec declares 174 anonymous enums of `null` alone,
each reached only through nullable references, a deletion's `result` among them
([enum-const](../../compilers/openapi.md#enum-const); spec @86556f6f), and none named. T-36 holds
the rule.

## A member the enum's bounds refuse

On a non-flags `Enum`, `Enum.Constraints` ([enums](../../ir/enums.md#bounds)) can refuse a member
the enum lists, as a `MaxLength` of 3 refuses `"abcd"` of a string enum holding `"a"` and `"abcd"`.
The IR keeps the member as written, since `Enum.Constraints` holds the bound, and `passes` reports
refused members with a warning, `pass/enum-value-out-of-bounds`. Both `plan` ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)) and refine judge each member's
`Value` against `Enum.Constraints` through `ir.ValueChecker.CheckConstraints` alone
([admission answers](../../ir/values.md#admission-answers)), which is bounded by `PatternCache`'s
compile and work caps, and drop a member from the surviving set and generated constants only when
the checker returns `ir.MatchInvalid`: no valid instance equals it, so a generated SDK must not offer it.
A member answering `ir.MatchUnknown` — such as against a `Pattern` outside the RE2-equivalent
subset the checker reads ([patterns](../../ir/values.md#patterns)) or a `Precision` or `Scale` — is
kept, matching `pass/enum-value-out-of-bounds` and guaranteeing that `plan` and every target drop
the exact same members rather than diverging by regex engine or caller budget.

When `Enum.Constraints` refuses every listed member of a non-flags enum, closed and open enums
diverge. On a closed enum (`Enum.Closed`), refusing every member leaves no valid value: its compiler
reports the position as unsatisfiable instead of `pass/enum-value-out-of-bounds`, `plan` leaves
`plan.Type.AllowsUnknown` false so `OpenEnums` never widens an empty value space ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)), and the refiner drops every
member so the enum lowers as an [enum with no members](#an-enum-with-no-members). Keeping
`plan.Type.AllowsUnknown` false in `plan` ensures the SDK, docs and mock each read that one field
and agree. On an open enum (`Enum.Closed` false), refusing every listed member still leaves unlisted
values of `ValueType` satisfying `Constraints` admitted (unless `Constraints` admits no value of its
kind, which draws `pass/unsatisfiable-bounds`): `passes` still reports
`pass/enum-value-out-of-bounds`, `plan.Type.AllowsUnknown` stays true, the refiner drops the refused
constants, and the generated open form keeps accepting unlisted values held to `Constraints`.

When `Enum.Constraints` refuses the member `Enum.FallbackMember` names on a non-flags enum (such as
an Avro enum `default`), `plan` treats the enum as having no effective fallback so `OpenEnums`
governs `plan.Type.AllowsUnknown` as on any closed enum without a fallback ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)). Refine likewise omits fallback
substitution — never generating code referencing a dropped constant, and leaving target gates such
as Kotlin's `@SerialName` choice ([Kotlin](../targets/kotlin/types.md#enums)) to read the effective
fallback rather than the refused one — and reports a refine `warning` diagnostic at the enum naming
the dropped fallback member. An unlisted wire value then follows `plan.Type.AllowsUnknown`: kept as
unknown when open, or refused when closed.

A `Flags` enum (`Enum.Flags`) does not drop individual bit constants against `Enum.Constraints`. A
flags value combines bit constants by bitwise OR, so a numeric bound on the combined bitmask — such
as `Min: 3` over `READ = 1` and `WRITE = 2`, where `READ | WRITE = 3` is valid — does not apply to
each constituent bit taken alone; filtering individual members would remove valid building blocks.
Both `plan` and refine keep every listed member constant on a `Flags` enum and enforce
`Enum.Constraints` on the combined bitmask where a constraint is checked
([constraints](constraints.md)), leaving
only an explicit empty `Members: []` closed `Flags` enum as an
[enum with no members](#an-enum-with-no-members). T-36 holds the rule.

## A member on the wire

A member's wire form is its `WireName` where it has one, else its `Value` as the JSON kind its
enum's `ValueType` has, as [plan.Type](../plan/types.md#variants-that-can-share-a-value) gives each
primitive's: a boolean for `bool`, a number for a numeric kind and a string for any other but `any`,
under which a member keeps its own value's kind, a `bytes` value in the base64 its row's codec
writes. Every emitter writes that form, and an SDK and a mock compare a value with the members, or
with their combinations for a `Flags` enum, as JSON compares values, which is what an `enum` keyword
compares, whatever `format` says: numbers by value, exactly unless a row's width rounds them
(below), so `0.1` and `0.10` are one value, and everything else by its text, so two `uuid` members
differing only in case are two. Members holding one value, as `allow_alias` declares and `0.1`
beside `0.10` do, are one: a value matching any of their wire forms decodes as the first of them,
and each writes the first's, since slice order names the canonical one for serialization. Where text
carries a member, in a parameter, a header or a form field, it travels as its wire form's text
([values as text](text.md)), never as a name the target gives the member, and is read back by the
same comparison.

A target whose enum form holds only some value types lowers the others over the wire form
([Go](../targets/go/types.md#enums), [TypeScript](../targets/typescript/types.md#enums),
[Kotlin](../targets/kotlin/types.md#enums)), never over a form that changes what JSON compares: a
`bool` enum written as the string `"true"`, or a `uuid` enum over a type that reads one in either
case as one value. On the golden spec (spec @319dc756, morphic @d3ce8e8f) 1,070 enums are `bool`, 35
`integer` and 348 `number`, beside 6,881 `string` ones.

A row that gives an unbounded kind a width, the [type table](../contract/type-table.md)'s heuristic,
keeps an enum over that width, so adding a member never changes the enum's form. A member past the
width's range has no constant, and members apart only beyond its precision hold one value there,
decoding as the first of them. Each member past the range, and each one an earlier member's value
takes over, is reported as a warning `emitters/<target>/unrepresentable-enum-member` at its enum,
naming the member, since a member has no provenance of its own. A configuration that wants every
member maps the kind exactly, which no width bounds.
