# Unions and discriminators

Unions are the hardest axis. How a target spells a union is its own ([Go](../targets/go/unions.md),
[TypeScript](../targets/typescript/unions.md),
[Kotlin](../targets/kotlin/unions.md)); what follows holds for every target.

## The wire shapes

`LowerUnions` reads the plan's wire shape (`plan.Type.Union`) and the target's capability. The
tag-mode matrix (each a distinct serializer) is normative ([unions](../../ir/unions.md#tag-modes)):

- `WireTagged=false` → untagged: no tag names the variant, which the value's shape decides (JSON
  oneOf/anyOf). `Exclusive=true` = exactly-one; `false` = one-or-more (anyOf). An untagged union
  carries no `Discriminator`.
- `WireTagged=true` + `Discriminator` → the tag travels in the payload, where the discriminator
  locates it: an OpenAPI `discriminator`, GraphQL `__typename`, an Erlang tagged tuple. It sits
  inline among the variant's own members (the property `PropertyName` names, or the tuple element at
  `TupleElementIndex`), or, with `Discriminator.Envelope == "object"`, in a `{kind, value}` wrapper
  around them.
- `WireTagged=true` + nil `Discriminator` → key-tagged: a single-key object keyed by the variant's
  wire name (Smithy unions, proto3-JSON oneof, GraphQL `@oneOf`).

## A polymorphic base

A reference to a model with a `Discriminator`, or an `Abstract` one
([derived-facts](../../ir/derived-facts.md)), holds any of its subtypes, so it lowers as a union of
them, and `plan.Type.Discriminator` routes it as a union's. The base's own shape, unless it is
`Abstract`, is a variant too, a declaration of its flattened properties named by the type's words
and `base`, `PetBase` beside `Pet`, a shape's suffix after them, `PetBaseCreate`, and keyed as a
symbol derived from the type. Where the base itself narrows a union, that shape is the union so
narrowed, whose fallback keeps what its variants do not list.

**A base two discriminators read by one member is its own shape under a tag only the outer one
routes.** Where `Pet` maps `dog` to `Dog`, itself a base mapping `lab` to `Labrador` by the same
member, `{"kind": "dog"}` is a `Dog` and no subtype of it, and no route of `Dog`'s. So a tag a union
or a base routes to a base whose own discriminator reads the same member takes `DogBase`, unless
that discriminator routes the tag to a subtype, and `DogBase` alone owns the tag there: a `Labrador`
held in its place is the encode error a value whose tag routes elsewhere is
([below](#the-tag-a-variants-value-carries)), since written under `dog` it would read back as a
`Dog` without its own members. In another base's union such a base is that shape alone, each of its
subtypes being a variant of the outer base too, and an `Abstract` one, which has no such shape, is
no variant there. A base whose discriminator reads another member, `breed` beside `kind`, stays the
union it is, and its own tag picks the subtype.

## Variant identity and recognition

Variant identity (`Variant.Name`) survives for named accessors / constructors; `WireName`/`WireID`
survive for (de)serialization. **Unions never degrade to optional-field merges** — flattening a
*body* union into method arguments is an opt-in `ShapeHint` ([shaping
hints](../contract/shaping-hints.md)), never a loss that reports nothing (the oagen counterexample,
prior-art §1). TypeScript lowers the *same* facts to a native `A | B | C`; the
decision differs, the fact base is identical. What a union holds when several variants of an `anyOf`
admit one value is [below](#a-value-several-variants-admit).

Within the untagged case, choosing *how* a variant is recognized on decode is refine's job, and
ogen's `schema_gen_sum.go` is the battle-tested enumeration to lift: try, in order, explicit
discriminator → implicit discriminator (variant const/name) → JSON-type discrimination (variants
distinguishable by JSON kind) → unique-field discrimination → value-based. A compiler may have read
the implicit one in already: a `Discriminator` marked `IsInferred`
([unions](../../ir/unions.md#tag-modes)) tags the union, and refine reads it as an explicit one,
since the payload names its variant by it all the same. The decisive divergence: ogen computes this
*while building the Go model*, so a union it cannot discriminate aborts the whole generation.
Because Morphic keeps `Union` lossless in the IR and only an emitter picks a strategy, a union no
step tells apart is generated all the same: its decoder asks [each variant](#variant-admission), as
an inclusive union's does. That margin is exactly what the ABI seam buys and the fused-pipeline
generator cannot have.

A `oneOf` value is valid in exactly one variant, yet two variants can admit it, since admitting
leaves constraints to validation ([below](#variant-admission)) and a `pattern` may be all that tells
two string variants apart. So, of the variants that admit it, the one naming the most of its
members, at any depth, holds it, then the first whose constraints it meets, then the first listed:
one of the events GitHub answers with is `type: object` alone, and listed ninth of 16 it would take
each event after it. Under `plan.Type.StrictOneOf` ([plan policy](../plan/policy.md)) a value two of
them admit is a coded decode error unless its constraints single one out. A `pattern` a target drops
([constraints](constraints.md)) counts as met there, as its validation counts it.

## A null a variant admits

On an untagged union, and on one whose tag sits in the variant's own value, an object's member or a
tuple's element, where a `null` carries none, `null` is the union's value, never a variant's. A
variant admits `null` when `null` decodes into it: its reference is `Nullable`, or its type, read
through decorators and alias scalars, is the `Any` type or the `any` primitive, or a union one of
whose variants admits `null`; no enum has a `null` member and no `Literal` a `null` value
([enums](../../ir/enums.md#the-empty-enum), [containers](../../ir/containers.md#literals)). `null`
holds nothing a variant could keep apart, so the union holds it itself: every reference to a union
with such a variant lowers as a nullable reference does
([optionality](models.md#optionality--nullability--presence-inv8)), a `null` never reaches a
variant, and a variant admitting nothing else lowers to no member, as a nullable reference to an
enum with no member does. The OpenAPI compiler lifts a branch of `null` alone onto the union's
reference itself where the branch is written in place and its own keywords admit `null` alone
([union-null-variant](../../compilers/openapi.md#union-null-variant)), including one whose `enum`
lists a member its `type` excludes, `{type: "null", enum: [null, a]}`: a union of it and one other
branch lowers to a nullable reference to that other branch, keeping the branch verbatim under
`Unmodeled`. A `$ref` to a declaration of `null` alone and a branch whose `null` a union of its own
says still reach an emitter as such a variant. The rule reads through unions: `Outer: {anyOf:
[{$ref: Inner}, {type: integer}]}` admits `null` when `Inner`'s variants are nullable, and holds it,
where a rule read only at `Outer`'s own variants would let a `null` reach them and match none. The
golden spec's single-result envelope declares `result` as `anyOf: [{type: object, nullable: true},
{type: string, nullable: true}]`: an object, a string or `null`, the last held by the reference.

In an envelope or under a key, `null` is a variant's payload rather than the union's value, as in
`{kind, value}` whose `value` is `null`: the tag names that variant, which keeps it.

## Variant admission

A variant **reads** a value that fits it at every position it reaches, as the JSON wire lays it out
([plan.Type](../plan/types.md#variants-that-can-share-a-value)). Its JSON kind is one the position's
type admits, but where text carries it, and a scalar's codec reads it. Each literal and closed enum
holds it, an enum's values counted as [plan.Type](../plan/types.md#variants-that-can-share-a-value)
counts them. A model carries each member its `plan.Type.RequiredProperties` and `UndeclaredRequired`
list that the shape it travels in holds and keeps required
([ProjectedShape](../plan/types.md#projectedshape--visibility-projection)), a `ClientOptional` one
aside, and a tuple the positions its `MinItems` requires and none past its `ElementTypes` without a
`Rest` ([tuples](../../ir/containers.md#tuples)). What a model does not declare it passes over, a
closed one under `OpenModels` as well, but one with no catch-all does not read an object that holds
members and none it names. A `null` fits where the position admits it, and at an optional member it
reads as absent, as [outside a union](models.md#optionality--nullability--presence-inv8). A
polymorphic base reads what its own decode order [below](#a-value-no-variant-recognizes) holds in a
variant, its fallback aside.

**A variant admits a value it reads, unless an object it reaches there, at any depth, holds a member
it would drop and does not name, another variant names that member, and that other names more of the
object's members, or as many and reads the value too.** Another does not count where the value
holds, at a top-level member, the one value the variant lists for it, as for its `type`, and the
other refuses that value; a variant that is a union or a list lists none. An inclusive union asks
this once, of the variants that read the value as if they were one, which drop what none of them
holds, and sets all of them or none.

**Where none admits the value, or of an object only ones that name no member of it, each is asked
once more**, now reading what is new to the document as it would outside a union: a value [an
enum](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list) does not list, unless another
variant that reads the value with its enums so opened lists it there, and one [a
union](../plan/policy.md#a-union-keeps-a-variant-it-does-not-know) beneath the variant does not
recognize. So Stripe's `anyOf: [string, Account]` holds an account with a new error `code`, and an
event GitHub gives a new `state_reason` is no free-form object. A literal, an enum of one value at a
top-level member and a variant's own fallback answer as before, since they tell variants apart.

So a value its own variant still does not read is unrecognized and kept whole, or held by a variant
that keeps all of it, and not handed to a sibling that would lose part of it, but where the value
holds that sibling's own `type`. Of 11,343 changes to a full value of each variant of the golden
spec's untagged unions, an enum's value no variant lists or a nested union's, a `null` at an
optional member or a required member left out, none loses a member (spec @490dda2e), but for a
secret the other variants declare `writeOnly`. Taking the first variant that reads the value would
have kept one of a host's two addresses there, and read a GitHub user of a new `type` as a team. The
rule also refuses some values a document admits: Okta's example of a signing key holds a `use` its
variant does not declare and the encryption key beside it lists one other value for, and read as the
signing key it would lose it. The cost falls on a value missing a member its variant requires, on
one whose `type`, or another top-level enum of one value, gains a second, on one of a variant the
API adds, which an older one may read without its new members, and on one that gains a member a
sibling names. Of 11,880 values that gain one, 2,952 are left unrecognized, 9 lose a member to a
sibling that names more, and the rest lose at most the new member. A rule that asked instead whether
the sibling's required and single-valued members are there left 2,690, and lost a member in 646 of
the 11,343. Over 11 pairs of published revisions of four APIs the two differ on 148 of 14,404
values, 146 of which go here to their own variant and 2 to none. T-29 holds this section.

A model names what it declares, a member its shape leaves out among them, and what it requires with
no property declared. A union, a polymorphic base and a model narrowing a union each name what any
of their variants does, and are first read by this rule over them, in the first asking by the first
alone. A map, an `any`, a catch-all and a [free-form object](../plan/types.md#a-free-form-object)
hold what they are given and name nothing more.

Bar what a scalar's codec reads, all this is a fact of the value, the IR and the plan's policy, so
targets set the same variants wherever their codecs read the same texts, and a target's check
decides it from the IR rather than from what its JSON library accepts: json/v2 decodes `null` into a
Go `string` as `""` without an error. `Constraints` decide no admission, since they are a caller's
check to run ([when a check runs](constraints.md#check-timing)), bar a tuple's `MinItems`, which
states its required positions rather than bounding them.

## A value several variants admit

An `anyOf` lets one value satisfy several variants, and what the union holds then turns on whether
it is inclusive in the shape it travels in, which the plan proves once
([plan.Type](../plan/types.md#variants-that-can-share-a-value)):

- **Not inclusive.** No value the document admits is admitted by two variants, so holding one loses
  nothing, and the union lowers as a `oneOf` does: the target's closed sum, holding the variant [the
  rule above](#variant-identity-and-recognition) picks. The ladder is the fast path there: one
  admission check confirms what it names, and where it names none, or one that refuses the value,
  each variant is asked.
- **Inclusive.** The union holds every variant that admits the value, each whole and under its own
  name: an optional member per variant, set when that variant admits the value. Holding only the
  first would misname the value and drop what the others declare. A [free-form
  object](../plan/types.md#a-free-form-object) set beside other variants holds what none of them
  does, at any depth, a member undeclared within one a model declares among it, so a caller who
  changes a member a model beside it holds changes it in one place, where held twice at two values
  it would refuse to encode. An Okta identity provider of the golden spec would decode as Azure
  AD's, listed first, and its `okta_account` would be lost. A target whose types are structural, as
  TypeScript's are, holds the value as the one object it is, typed by the union, and needs no member
  per variant.

A tag picks one variant, so a discriminated or key-tagged union is never inclusive, whatever
`Exclusive` says.

Decoding an inclusive union tries each variant whose kinds include the value's JSON kind, or every
variant where text carries the value, in declaration order, and sets those that
[admit](#variant-admission) the value. If none does, the order
[below](#a-value-no-variant-recognizes) applies: the fallback on an open union, a coded decode error
on a closed one. Trying every variant is what `anyOf` asks: no step of the ladder above can tell
whether a second variant admits a value too.

Decoding never repeats beneath a position, however inclusive unions nest. Whether a type admits a
position of the value is decided once per type and position each time the variants are asked, and
what the position decodes to at that type is decoded once and given to every set variant holding it
there. Decoding each variant afresh would decode a position once per path to it: under a union of
two models that both hold a list of the union, the innermost position of a value nested `d` deep
would decode `2^d` times. Decoded once per type, a value costs time in proportion to its size where
a target decodes from one parsed tree, and to its size times the variants tried along its deepest
path of inclusive unions where a target reads the bytes once per variant.

Encoding writes one value that each set variant decodes back to what it holds. Objects merge member
by member, in the order the first set variant writes them, then each later variant's new members,
and arrays element by element, of one length. Where the set variants write a position differently,
the merge writes the first of their texts that each set variant holding the position reads back as
its own value, which a variant decides with its own codec alone: the text, decoded at the position's
type and encoded again, is what the variant itself writes there. A `datetime_offset` variant may
write `2025-01-01T00:00:00Z` for a timestamp that arrived as `2025-01-01T00:00:00.000+00:00`, which
a `string` variant beside it holds as it arrived: the string's text is the one both read back, so it
is the one written. A position with no such text is an encode error, never a pick that reports
nothing, as a member two variants hold at different values is. The merged value is then checked as a
decoded one is: the set variants admit it together. A union with no variant set refuses to encode
and fails validation, and the fallback is never set beside a variant.

An inclusive union within the nesting limits ([how deep a value
nests](models.md#how-deep-a-value-nests)) is valid when one set variant is, which is all `anyOf`
asks. A variant can admit a value it does not validate, since admitting leaves bounds to validation:
the golden spec's API Shield token sources are strings under two `pattern`s, so a header's value is
admitted by the cookie variant too and fails only its pattern. Validation reports every set
variant's failures when none passes, and refuses a union with no variant set.

The set variants hold one value, so a member any of them redacts is redacted in all: where an SDK
renders or logs an inclusive union, a position is redacted when a set variant holding it redacts it
([redaction](redaction.md#a-redacted-value)). Rendering one variant alone follows that variant's
own type.

This is not the optional-field merge [the rule above](#variant-identity-and-recognition) forbids.
That merge pools the variants' properties into one bag, losing which variant a member belongs to and
admitting values no variant admits. Here each variant keeps its identity and its whole shape, and
validation still requires one.

The designs this was weighed against:

- **The first variant that admits the value**, the closed sum every untagged union lowered to: it
  misnames a value several variants admit and drops what only the others declare, as the identity
  providers show.
- **A record of which variant pairs overlap**, beside `Inclusive`, so a target could close a sum
  over the variants no other shares a value with: on the golden spec, 425 of the 443 variants of
  inclusive unions overlap another (spec @319dc756, morphic @438bebe2), so it would close almost
  nothing.
- **Builders generated over one parse**, for every variant: decoding is then linear outright, but a
  variant in another output unit, a Go package or a Gradle module, is reachable only through its
  own codec unless that unit exports a helper for it, and each type would carry a second reading of
  its wire form beside its codec. Keying decoded positions keeps one codec per type.
- **One answer for every shape**, which a union a `PATCH` body reaches makes inclusive wherever it
  travels: an operation that first sent a union in a `PATCH` body would turn the closed sum every
  other operation reads into an inclusive one, breaking callers that never touch the patch. Each
  shape is a declaration of its own in the SDK, the docs and the mock alike, so an answer per shape
  still gives every artifact one answer for each declaration.
- **An answer per direction**, one for the shapes an SDK decodes and one for those a mock does: the
  SDK and the mock would then declare one type two ways.
- **Writing a position only where every set variant writes one text**: a codec that normalizes, as
  a timestamp's does, would then refuse to encode a value just decoded.

## A value no variant recognizes

All four wire shapes decode in one order: the variant the tag or the key names, or the one
recognition finds. A decoder routes by `Mapping`, then `DecodeOnlyRoutes`, then recognition, then
`Default` ([discriminator](../../ir/models.md#discriminator)): on a discriminated union, a tag is
routed by `Discriminator.Mapping`, or by a variant's type name where a union's `Mapping` is nil,
then by `DecodeOnlyRoutes`, the routes a decoder reads and an encoder never writes; then, for a tag
that names none, the one recognition finds among the variants that own no tag, a polymorphic base's
own shape aside where a decode-only route names it, since a new subtype is then kept whole, and for
a value holding no tag, or `null` for one, the one [below](#a-value-with-no-tag); then
`Discriminator.Default`; then, on a union whose `AllowsUnknown` is set ([plan
policy](../plan/policy.md)), the fallback; and otherwise a coded decode error. A tag that names a
variant whose body fails to decode is an error either way: the variant is known, and the value does
not match it. The fallback is one more variant, `Unknown`, holding the value as the target's untyped
JSON value ([Go](../targets/go/unions.md#the-fallback),
[TypeScript](../targets/typescript/unions.md#the-unlisted-variant),
[Kotlin](../targets/kotlin/unions.md#the-fallback)). It re-encodes as the same JSON value, its
members in order and each number's text intact. It has no factory, since only a response produces
one, and one a caller sends back goes out as it came. A closed union declares none.

## Discriminators

`LowerDiscriminators` reads a `Discriminator` whose `Mapping` points at **TypeIDs, not names**, so a
presentation rename never breaks the wiring. It emits a tag-dispatched decoder that peeks the
discriminator **wire** key (never a rendered field name), typed factory functions, and an encoder
that writes the tag. `Property` vs `PropertyName` vs `TupleElementIndex` (positional), `Envelope` vs
inline, and the `Default` variant on an absent/unrecognized tag all survive un-lowered; the choice
of factory vs native vs wrapper is the refiner's. A tag that selects no variant takes the order
above.

A route's tag is the wire string the mapping names, a numeric-looking one included (`"10016"`). A
tag a payload carries as a JSON string is compared with it as that string. One it carries as a
number is compared as JSON compares values ([a member on the wire](enums.md#a-member-on-the-wire)),
with each route whose text spells a number, by value and exactly, read off the two literals' digits
and never through a float: `10016.0` and `1.0016e4` route as `10016` does, as the member's own
integer row reads them ([type
table](../contract/type-table.md#an-integer-row-reads-a-number-by-its-value)). Two routes whose
texts spell one number, `1` and `1.0`, both meet such a tag, which takes the one whose text is its
own literal and, failing that, the first by the mapping's keys in byte order. A boolean is compared
with `true` and `false`. Comparing a number's literal as text would refuse `{"code": 10016.0}` at a
closed union, with no variant for the tag `10016.0`, where the variant pinning `code` to 10016 reads
that member as 10016. T-56 holds it.

## The tag a variant's value carries

A value of a variant has to decode as that variant, so the tag it carries is one the discriminator
routes there. A tag routes to a variant where `DiscriminatorFacts.Mapping` names the variant under
it, compared as [above](#discriminators). The plan writes a union's routes out: the entries of the
IR's `Mapping`, or, where the IR leaves it nil, each variant under the source name of its type, the
name OpenAPI's implicit mapping routes by, which an anonymous variant lacks
([discriminator](../../ir/models.md#discriminator)). A `Mapping` holding an entry holds, beside the
routes declared or inferred, the one the source implies to each variant they leave out, so a variant
it leaves out has none.

A variant's own tags are the tags routing to it that its tag member admits: every declaration of the
member in the variant's flattening, the one it takes and those it overrides, admits the value of the
member's type whose wire text is the tag, a string's characters or a number's literal. So a variant
pinning `code` to the number `10016` owns the tag `10016`, and one whose base lists `http` and `tcp`
owns only the one of them that routes to it. A variant declaring no such member admits every tag,
and one that is no object none that sits inline, which only an object can hold. A variant that is a
union, or a model narrowing one, is read through: a value of it is a value of one of its variants,
which owns the tags of the outer variant its own member admits, and, where the nested union's
discriminator reads the same member, that it routes to that variant. The member is the property the
discriminator names, or the tuple element at its `TupleElementIndex`. Where the tag sits outside the
variant's value, in an `Envelope` or as the one key of a key-tagged union, no declaration admits or
refuses it, so every tag routing to a variant is its own, a key-tagged variant's being its wire
name. A polymorphic base's `Mapping` and `DecodeOnlyRoutes` together hold its whole route table, and
the subtype owns each route in `Mapping` its member admits. `DiscriminatorValue` routes nothing. It
names the key that a discriminator on one of the subtype's ancestors routes it by, so it is what an
encoder writes only through that discriminator ([discriminator](../../ir/models.md#discriminator)).
A decode-only route is no tag a variant owns, since no encoder writes it.

- **Encoding.** An encoder picks the tag from the `Mapping` of the discriminator it writes for. A
  variant with one own tag writes it at the tag's member, whatever the value holds there, and adds
  the member where the variant declares none: the variant fixes its tag, so a caller need not set
  it, and a value built with the member unset does not go out with a tag nothing routes. A variant
  with several, as an alias in the mapping gives one, and a polymorphic base's own shape that leaves
  the member optional, writes the tag its value holds where it is one of them, a value holding no
  tag as it is where the variant's shape leaves the member optional, and refuses any other with a
  coded encode error, never picking among them, so a document that gives such a variant its second
  tag changes what an unset member sends, which no record of the surface shows; in an envelope,
  where no member says which, it writes the first in the byte order of their texts, as the compiler
  chooses a subtype's `DiscriminatorValue`. A variant with none, one `Default` names among them,
  writes its value as held, and a value whose tag routes to another variant is a coded encode error,
  since decoding would hand it to that one, as is a value of `Default`'s that another variant owning
  no tag admits. So a value encoded with its variant's own tag decodes back to the variant that
  wrote it, where the target writes that tag as the mapping spells it, as it may not `1.0` beside
  `1`. A factory takes the variant's value and sets nothing.
- **Examples.** A value the plan synthesizes for a variant, and a member `plan.ProjectExample` fills, takes
  the tag by the same rule ([one set of examples](../docs-and-mock.md#one-set-of-examples)), and a
  declared example is checked as decoding reads it, by the variant its tag routes to.

**A recognized variant**, wherever these documents name one, is any of an untagged union, and of a
tagged one each that owns no tag and each whose shape leaves the tag's member out or optional. One
that owns no tag, whether none routes to it or its member refuses each one that does, is still a
variant some value takes, and so is any for a value that holds no tag where its shape does not
require one: GitHub's three operations answering a user leave `user_view_type` out of each published
example, though the union maps both its variants by it. So decoding finds such a variant by
recognition, as an untagged union finds a variant ([above](#variant-identity-and-recognition)),
`Default`'s aside, and before `Default` where it owns no tag ([a value no variant
recognizes](#a-value-no-variant-recognizes)). A polymorphic base's subtypes are tried by the length
of the longest acyclic (simple) `ir.Supertypes` chain from the subtype to the base — visiting no
type twice, so composition cycles ([composition](../../ir/models.md#composition)) terminate at the
edge that would revisit a type already on the path — longest first, then by type ID: a total order
in which, outside cycles, a subtype comes before every type it composes, and a type a document adds
changes no other type's place. So `Pet` ← `Cat` ← `Kitten` and `Pet` ← `Dog`, none of them routed,
are tried `Kitten`, `Cat`, `Dog`, `Pet`. `Default` takes every tag no route names, so tried first it
would take each value meant for such a variant, and tried after it still takes what none of them
admits, recognition holding a value only in a variant that admits it. Without that step no value
would decode as one: on the golden spec (spec @bc6fad24, morphic @fa253fe19), 5 of the 145 unions a
property name routes declare no mapping over two inline variants, the `calculations` of the
`workers-observability` query bodies, each variant pinning `operator` to several values, so the IR
routed nothing to either, as it still does with the discriminator-inference policy off. Of the 586
routes of the other 140, 575 lead to a variant that pins the tag, 34 of them as a number, 10 to one
leaving the member a plain string, as `nsc_Interconnect`'s two do, and one to a union. Two variants,
those of `infra_ServiceConfig`, admit both `http` and `tcp` through a base they share, and 5
variants own several tags, 50 between them.

Writing the tag a value holds, as an encoder that only copies the member does, was the rule this
replaces: a `nsc_Interconnect` variant built with `type` unset went out as `"type": ""`, which no
route reads, and one synthesized from the member's own set carried a string routing nowhere, or, for
`infra_ServiceConfig`, the other variant's tag. Choosing one tag among several, the first in byte
order as the compiler chooses a subtype's `DiscriminatorValue`, would serve an example but not the
encoder of a value whose member says which, which would send a tag the caller did not choose. T-56
holds the rule.

### A value with no tag

**A variant that owns a tag takes a value holding none only where no other recognized variant
does.** Encoding writes that variant's tag into the value, so a guess among several would send a tag
nobody gave it: of the golden spec's rules, one that arrived with no `action` was read as the first
its union lists, a rule that blocks, and went back out as one. Where several [admit
it](#variant-admission), recognition chooses among those that own no tag, a polymorphic base's own
shape counted among them whatever routes to it, and where none does, a value no variant recognizes.
A union with a `Default` gives it that variant before any that owns a tag, as OpenAPI 3.2 has a
missing tag read. Each user GitHub's description gives with no `user_view_type` is admitted by one
variant alone, and reads as it. T-56 holds this section.

## A discriminated union

`Payment = Card | BankTransfer`, tag `type`.

IR: `Union{ Variants:[Card, BankTransfer], Exclusive:true, WireTagged:true,
Discriminator{PropertyName:"type", Mapping:{"card":Card.ID, "bank":BankTransfer.ID}} }`.

`plan.Type.Union` = `discriminated`, `plan.Type.Discriminator` maps `card` and `bank` to the two
variants' IDs, and `AllowsUnknown` says whether a value no variant recognizes is kept ([plan
policy](../plan/policy.md)). No primary-variant collapse — the union stays whole (INV2).

What refine and emit build from it: [Go](../targets/go/unions.md#payment-in-go),
[TypeScript](../targets/typescript/unions.md),
[Kotlin](../targets/kotlin/unions.md).
