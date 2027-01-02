# plan.Type — per-type projections computed once

```go
type Type struct {
    FlattenedProperties []ir.PropertyID // ir.FlattenedProperties over Base+Implements+Mixins+own:
                                    // the declaration each member takes, in layout order — COMPUTED
    RequiredProperties []ir.PropertyID // the flattened properties an instance must carry: each one
                                    // a declaration marks Required or ir.Model.RequiredProperties names
    UndeclaredRequired []string     // the names ir.Model.RequiredProperties lists that no flattened
                                    // property declares,
                                    // in order: members only the catch-all governs
    Redacted   []ir.PropertyID      // the flattened members a value is redacted at: each whose
                                    // ir.FlatProperty.Secret is set, as one of its declarations is
                                    // Secret or of a sensitive type (../refine/redaction.md)
    Deprecated map[ir.PropertyID]*ir.Deprecation // the flattened members a declaration deprecates,
                                    // each by the declaration it takes, to its
                                    // ir.FlatProperty.Deprecation: an overridden declaration's
                                    // where the taken one states none (../refine/deprecation.md)
    Sensitive  bool                 // the type, or one its Base chain reaches, is Sensitive
    Unflattened []ir.TypeID       // the composition entries naming no model, which
                                    // FlattenedProperties cannot hold: each lowered beside the
                                    // properties, or degraded
    Composed   []ComposedVariant    // a model narrowing a union: each shape an instance takes, the
                                    // model with a variant in the union's place; empty otherwise,
                                    // for one adding nothing to its union, and where no
                                    // distribution serves (below)
    Union      UnionShape           // a union's wire shape, one of four (../refine/unions.md); "" = not a union
    Discriminator *DiscriminatorFacts // a union's or hierarchy's discriminator, as variant IDs
    AllowsUnknown bool               // a union, polymorphic base, model narrowing a union or enum
                                    // keeps a value no variant or member recognizes rather than
                                    // refusing it; on a non-flags enum carrying Enum.Constraints,
                                    // decided after CheckConstraints filters members and any
                                    // refused FallbackMember (policy.md, ../refine/unions.md,
                                    // ../refine/enums.md)
    Closed     bool                 // a closed model refuses a member it does not list, which
                                    // Policy.OpenModels keeps every model from (policy.md,
                                    // ../refine/models.md#unknown-members)
    FreeForm   bool                 // an open model stating nothing of its members, which every
                                    // reader takes as a map (a free-form object, below)
    Inclusive  bool                 // an any_of union two of whose variants can admit one value in
                                    // the declaration no shape projects (below); false otherwise
    StrictOneOf bool                // a one_of union refuses a value two variants admit unless its
                                    // constraints single one out (policy.md, ../refine/unions.md)
    Scalar     *ScalarChain         // a scalar's Base chain, walked once; nil = not a scalar
    Shapes     []ProjectedShape     // the shapes the document exercises it in, sorted (below)
    Alias      ir.TypeID            // the type every reference to this one is emitted as, this
                                    // one emitting nothing: a decorator's end (../refine/decorators.md), or a dedup
                                    // alias's target once that pass (architecture.md §2.2) and its
                                    // record (docs/ir/open-questions.md, question 2) exist; "" = itself
    ReachableFrom []ir.GroupID      // the top-level operation groups whose operations reach this
                                    // type, sorted; empty = none does (../refine/output-units.md)
    Inferred   map[string]ir.Provenance
}

// ComposedVariant is one shape an instance of a model narrowing a union takes: the composition
// with a variant in the union's place, and in that of each union it narrows in turn (below).
type ComposedVariant struct {
    SelectedVariants    []ir.TypeID     // the variant taken in each union's place, outermost first
    FlattenedProperties []ir.PropertyID // these seven as Type's own, read over the composition
    RequiredProperties  []ir.PropertyID // with SelectedVariants in their unions' places
    UndeclaredRequired  []string
    Redacted            []ir.PropertyID
    Deprecated          map[ir.PropertyID]*ir.Deprecation
    Unflattened         []ir.TypeID
    FreeForm            bool
    Shapes              []ProjectedShape // one for each of the model's, holding what
                                         // FlattenedProperties shows there
}

// UnionShape is the wire shape a union's serializer reads, from Exclusive, WireTagged and
// Discriminator together (docs/ir/unions.md#tag-modes).
type UnionShape string              // "one_of" | "any_of" | "discriminated" | "key_tagged"

type ScalarChain struct {           // a Scalar's Base chain walked to its root (../refine/scalars.md)
    Encoding    *ir.Encoding        // the chain's scalars' encodings merged field by field, each
                                    // field the nearest's to set it (below); nil = the root's
    Root        ir.TypeID           // the chain's first node that is not a Scalar: a primitive, or
                                    // what an alias names (docs/ir/scalars.md); "" = opaque,
                                    // or a chain ending at no type the registry holds or returning
                                    // to a scalar it passed (below)
    Constraints []*ir.Constraints   // the intersection the chain's scalars state, nearest first,
                                    // decimal throughout (below, ../refine/constraints.md); the
                                    // root's own are not among them; nil = none states any
}

type DiscriminatorFacts struct {                 // routes resolved to TypeIDs, never names (INV3)
    Locator           DiscriminatorLocator //  property | property_name | index
    WireKey           string               // wire name of the tag property ("" when Locator == index,
                                           // or no flattened member declares Property)
    TupleElementIndex *int                 // positional tag element (Erlang tagged tuples); nil otherwise
    Mapping           map[string]ir.TypeID // wire tag value → variant ID: every route an encoder may
                                           // write, those a union's nil Mapping leaves to its variants'
                                           // type names written out
                                           // (../refine/unions.md#the-tag-a-variants-value-carries)
    DecodeOnlyRoutes  map[string]ir.TypeID // wire tag value → variant ID: each route a decoder reads
                                           // after Mapping and an encoder never writes; nil = none
    Default           ir.TypeID            // variant for absent/unrecognized tag; "" = none
    Envelope          string               // "" = inline tag | "object" = {kind,value} wrapper
    EnvelopeValueName string               // wire name of the envelope value property (Envelope=="object")
}
type DiscriminatorLocator string           // "property" | "property_name" | "index"
```

`DiscriminatorFacts` carries both route maps as the IR's `Discriminator` holds them
([discriminator](../../ir/models.md#discriminator)), bar a union's empty `Mapping`, whose routes it
writes out ([a discriminator's routes](#a-discriminators-routes)). A decoder routes by `Mapping`,
then `DecodeOnlyRoutes`, then recognition, then `Default`. An encoder picks the tag from the
`Mapping` of the discriminator it writes for. `DiscriminatorValue` routes nothing. It names the key
that a discriminator on one of the subtype's ancestors routes it by, so it is what an encoder writes
only through that discriminator.

Note what `plan.Type` does *not* do: it does not choose Go's sealed interface vs a native union,
does not case anything, does not resolve reserved words, and does not copy a fact the IR states
outright ([plan or refine](plan-or-refine.md)). `FlattenedProperties` is the *computed* flattening;
the IR keeps `Base`, `Implements` and `Mixins` distinct beside it, so a class-based target can map
`Base→extends` / `Implements→interfaces` / `Mixins→inline` where the first targets flatten
([inheritance](../refine/models.md#inheritance)). The plan does not decide which — that is
per-language ([refine](../refine/pipeline.md)).

`FlattenedProperties`, `RequiredProperties`, `UndeclaredRequired` and `Unflattened` are one
`ir.FlattenedProperties` walk, by the rules [models](../../ir/models.md#the-flattening) states: its
order, which declaration of a redeclared member is taken, and when a member is required. A flattened
property is required where any of its declarations says so, an overridden one included, or where
this model or one it composes lists its wire name in `ir.Model.RequiredProperties`, as
`allOf: [{$ref: User}, {required: [id]}]` makes `User`'s `id` required on the composed model. A name
`ir.Model.RequiredProperties` lists that no flattened property declares is `UndeclaredRequired`: a
member only the catch-all governs, whose value the catch-all types — `AdditionalProperties.Value`,
or the top type where the model has no catch-all or scopes values by `Patterns`, since which pattern
governs a name is ECMA-262's to say and no target's matcher is held to it. A conjunct that is no
model, as `Tags` is in `allOf: [{$ref: Pet}, {$ref: Tags}]` when `Tags` is a list, is in
`Unflattened` as the entry names it: the declaration over `FlattenedProperties` does not hold what
it admits, so each refiner lowers it or degrades with a code of its own; the first targets lower a
union there as [inheritance](../refine/models.md#inheritance) says.

## A discriminator's routes

`Discriminator` is set on a discriminated union and on a model holding a discriminator, a
polymorphic base, and on no other type. A union's `Mapping` is the IR's `Mapping`, or, where that
holds none, each variant under the source name of its type (`ir.VariantNameRoute`, the first in
variant order where several share a name, [the tag a variant's value
carries](../refine/unions.md#the-tag-a-variants-value-carries)); a base's `Mapping` is the IR's
`Mapping`. Both carry `DecodeOnlyRoutes` as the IR holds them. `WireKey` is `PropertyName`, or the
effective wire name of the flattened member one of whose declarations is `Property`, and `""` where
no member declares it, which `passes.Validate` reports as `pass/discriminator-unknown-property`. A
discriminator that does not set exactly one locator, or a union's set only by `Property`, routes
nothing: `Discriminator` is nil, and the plan reports an error
`emitters/plan/invalid-discriminator-locator`. `EnvelopeValueName` is `"value"` where an `object`
envelope names no value property, as the IR's default is, and `""` without one.

## A scalar's chain

`Scalar` is set on every `Scalar`, a decorator among them, and on no other type. Its chain runs from
the scalar along `Base` through every scalar it reaches, and `Root` is the first type on it that is
not one, as the IR names it: a primitive, or what an alias names, a decorator model among them
([aliases](../../ir/scalars.md#aliases)). `Alias` is another walk, so a decorator over a named
scalar over `string` has the named scalar as its `Alias` and `string` as its `Root`. `Root` is `""`
where the chain ends at a scalar with no `Base`, at a type the registry does not hold, or by
returning to a scalar it passed, so a refiner reading `""` takes the opaque strategy
([scalars](../refine/scalars.md)) and looks up no type. Each scalar of such a cycle takes the
constraints of every other. The chain carries no null: a use's bit decides whether it admits null,
read from the reference alone and never from a `Base` along the chain it names
([aliases](../../ir/scalars.md#aliases)), so the walk reads no `Base.Nullable`, and one that admits
null beneath a scalar that refuses it, as `{allOf: [$ref], type: string}` writes, says nothing of
the scalar. The IR's one exception is a use whose chain ends at the top type, which admits null
whatever its bit, and `Root` names that type.

`Constraints` is the intersection a value of the scalar satisfies, the scalar's own first. `Root`'s
stay on `Root`, which its own refiner reads, so no bound applies twice. Entry 0 intersects every
bound a single field holds: a floor (`Min`, `ExclusiveMin`, `MinLength`, `MinItems`,
`MinProperties`) is the greatest the chain states and a ceiling (`Max`, `ExclusiveMax`, `MaxLength`,
`MaxItems`, `MaxProperties`) the least, each field on its own, so an inclusive and an exclusive
floor both stay, as the IR keeps them ([constraints](../../ir/constraints.md#constraints));
`UniqueItems` holds where any scalar sets it. A numeric bound is compared by `ir.Decimal` and kept
as written, the nearer's on a tie ([constraints](../refine/constraints.md)); one that does not parse
is passed over, as `passes`'s are, since `irverify` reports it, and the nearest is kept only where
none on the chain parses. Entry 0's `Pattern`, with its `PatternMessage`, and its `MultipleOf`,
`Precision` and `Scale` are the nearest the chain states. Each later entry holds one further
`Pattern` with its `PatternMessage`, or one further `MultipleOf`, `Precision` or `Scale`, and
nothing else: one differing from every nearer one, a pattern by its text, a modulus by `ir.Decimal`
and a precision or a scale by its count, nearest first and a scalar's in `ir.ConstraintKeyword`
order, its `MultipleOf` first and its `Pattern` last. An equal one adds nothing to the nearer, a
pattern taking the nearest `PatternMessage` stated for it. A refiner checks each entry as it checks
any `ir.Constraints` ([constraints](../refine/constraints.md)), so a pattern its target's engine
cannot honor is dropped alone. The plan merges no two patterns into one, since a first target's
engine refuses the lookahead their intersection needs, and no two moduli: it keeps every bound as
written and compares moduli for equality alone, so it writes no least common multiple and keeps a
modulus beside a multiple of it, as `2` beside `4`. A precision and a scale have no order and no one
value saying two of them, as the IR intersects them (`ir.ConstraintIntersection`,
[`allof-redeclared-property`](../../compilers/openapi.md#allof-redeclared-property)), so the plan
keeps each the chain states, which a value satisfies as it satisfies both. Each scalar holds every
distinct pattern, modulus, precision and scale its chain states, so the plan grows with the scalars
times those their chains gather, the square of a chain's length wherever a fixed share of it states
one, as a model's flattening grows (GitHub #2206). Bounds that admit no value together are
`passes.Validate`'s to report, which reads each alias chain to its end
([constraints](../../ir/constraints.md#constraints)). `Constraints` is the document's own, alone,
where the chain's scalars state one struct, and entries of the plan's own where they state several.
[T-21](../testing/mandatory-tests.md) holds a target to checking every entry.

A list was weighed against `Constraints *ir.Constraints` kept as it was, with further fields listing
the chain's other patterns, moduli, precisions and scales, and the list was kept. Each of its
entries is the `ir.Constraints` `LowerConstraints` already reads, a bound written once, where the
further fields are a second shape every refiner must read beside it. And a consumer reading the one
struct alone would find a value that looks whole and check too little; a list's type says there is
more than its first entry.

`Encoding` merges those the chain's scalars declare field by field: each of `Name`, `WireType`,
`MediaType` and `Schema` is the nearest scalar's to set it, as a property's own encoding overrides
its type's ([encodings](../../ir/constraints.md#encodings)), so a scalar naming only a media type
over a `base64` one keeps `base64` and its wire type. Where no scalar declares one it is nil, and
`Root`'s applies. `Root`'s own encoding stays on `Root`, as its constraints do, and the plan merges
no field of it with the chain's. Of the types a chain ends at, only a `List` declares one, its
container's ([containers](../../ir/containers.md)), and how a scalar's encoding over it combines
with it is the IR's to decide (GitHub #2317). It is the document's own where the chain's scalars
declare one struct, and the plan's own where they declare several. A property's own encoding
overrides it in turn.

## A model narrowing a union

A model narrows a union its composition reaches at any distance that does not list it, as
`ir.NarrowedShapes` reads it: each of its instances is an instance of one of the union's variants
with the rest of the composition beside it ([the shapes of a model narrowing a
union](../../ir/models.md#the-shapes-of-a-model-narrowing-a-union)). The union is read through alias
scalars, so where `Unflattened` names an alias, as a 3.1 `$ref` beside a `description` hoists one
([composition entries](../../ir/models.md#composition-entries)), the model narrows the union the
alias names, as the bare `$ref` does. `Composed` holds an entry for each shape
`ir.NarrowedShapes` lists, in its order: its `SelectedVariants`, and the `FlattenedProperties`,
`RequiredProperties`, `UndeclaredRequired`, `Redacted`, `Deprecated` and `Unflattened` read off
its flattening as `plan.Type`'s own are read off the model's, never off a walk of the plan's own. So
the variant's members are laid out, overridden, required, redacted and deprecated as any conjunct's
are, entries over a union the composition narrows in turn are one for each of its variants, and no
entry narrows a union. An entry's `Shapes` are the model's, each with the model's filter and patch
and the `Props` the entry's `FlattenedProperties` shows there. In each shape the model is inclusive
and strict where its union is ([inheritance](../refine/models.md#inheritance)), which the union's
own plan says, so no entry repeats it.

**A union whose one variant, read through decorators and alias scalars, is a free-form object
requiring nothing narrows nothing**, since every object is an instance of it. A model composing one
is its own members, as one composing the object itself is: `Composed` is empty, `Unflattened` leaves
the union out, and no target degrades it. Typed as that union, 42 of the golden spec's models would
lose their members to a caller, the `result` of 70 operations among them, which `type: object,
anyOf: [{type: object}, {type: string}]` of a shared envelope leaves so, its string fitting no
object (spec @490dda2e).

`Composed` is empty as well for a model adding nothing to its union, which is that union, and for
one no distribution serves: one `ir.NarrowedShapes` leaves undistributed (`Narrowing.Failure`), as
it does a model narrowing two unions, itself or through an entry, one whose union has a variant
composing the model in turn or reaches itself through the unions among its variants, either of which
no distribution ends, and one over a key-tagged, enveloped or index-tagged union, whose variants are
not the object values it admits; and one whose entries, counted with what the walks flattening them
read, would number more than `plan.MaxComposedSize`, a fixed limit the plan package states
([overview](overview.md)) and passes as `ir.NarrowedShapes`'s limit, which `Build` reports as a
warning `emitters/plan/composed-limit` naming the model. `ir.NarrowedShapes` counts what those walks
read, each step a flattening takes and each variant read in a union's place, which is what they cost
([the shapes of a model narrowing a
union](../../ir/models.md#the-shapes-of-a-model-narrowing-a-union)). Nested unions multiply the
entries and each walk reads the whole composition again, so counting only the members the entries
hold would leave that cost free: a 124 KB spec composing a chain of 1,000 models, each redeclaring
one member, beside unions nested 14 deep holds 81,918 entries and members where its walks take 83
million steps. Counting each variant read keeps the entries' `SelectedVariants` lists within the
limit too: a 193 KB spec nesting unions 1,000 deep, each beside one leaf, gives 1,000 entries whose
`SelectedVariants` lists hold 500,500 variants, while the entries and the rest of what their walks
read count 10,000. On the golden spec the most any model counts is `rulesets_ResponseRule`'s 1,220
(spec @86556f6f, compiled at morphic @0cd087ff6). The SDK targets alias a model adding nothing, and
degrade the others ([inheritance](../refine/models.md#inheritance)).

`Composed` leaves out an entry no value takes. An entry admits no value where a member its
`RequiredProperties` lists has two declarations that each admit finitely many values, as the Values
rule [below](#variants-that-can-share-a-value) counts them, a nullable reference's `null` among
them, with no value in both: the one the model's own flattening takes, its union set aside, and the
one the flattening of a model its `SelectedVariants` lists takes. `Item: {allOf: [Leaf, Node]}`,
where `Node` is a union of `Group` and `Leaf` and each requires `kind` and pins it to its own name,
has no instance over `Group`, whose `kind` no `Leaf` holds, so `Item` narrows `Node` to its one
entry over `Leaf`. A member the entry leaves optional proves nothing, since a value may omit it, nor
does one a filter can leave out, a declaration of it carrying a `Visibility`. The answer is the
entry's in every shape, a patch shape among them: what a patch relaxes describes a change to an
instance, and an entry with no instance has none to change. Two declarations on one side prove
nothing either. A model redeclaring its own member is read as the flattening takes it wherever it
is, a variant of a union among them, so an error body composing a success shape and then a failure
schema, which pins `success` both ways, stays a variant of the union listing it and of a model
narrowing that union. So neither side reads a declaration its flattening overrides: under `SelfBody:
{allOf: [Env, Failure]}`, the variant `ErrBody: {allOf: [OkB, Failure]}` of `Env` overrides `OkB`'s
`true` with the `false` the model pins too, and reading the `true` would leave out the one entry
every failure body takes. Finite value sets alone prove an entry empty: the rule reads no kind,
pattern or bound, so it is sound and not complete, and an entry it keeps may still admit no value.
Such an entry declares a variant nothing takes, where one wrongly left out would refuse a value the
API sends.

Where every entry of a model admits no value by that rule, the model keeps them all, each member as
its flattening takes it. The document as written then admits no value of the model at all, and the
declaration a flattening takes is the one it means, as it is for a model narrowing no union ([the
flattening](../../ir/models.md#the-flattening)): `Failed: {allOf: [Ok, Failure]}`, where each
variant of `Ok` pins `success` to `true` and `Failure` pins it to `false`, keeps an entry over each
variant, `success` being `false` in both. So a union gaining its first variant that agrees with the
model takes the model's other entries away, and a variant that starts or stops pinning such a member
adds or removes its entry, each of which breaks the callers of the variants concerned. No rule
reading the entries avoids that break: keeping every entry would, and is refused below.

An entry left out is in no artifact: no target declares a variant for it, no tag routes to it
([inheritance](../refine/models.md#inheritance)), and it has no table, flag or example. It draws no
diagnostic, as a subtype narrowing a member draws none, since the document admits no value it would
hold, and it still counts toward `plan.MaxComposedSize`, the walk that finds it empty being made. A
model left one entry is still lowered as its union, of one variant, so a variant its union gains
later adds to the declaration and changes no caller's. T-46 holds the rule.

Keeping every entry, each member as the flattening takes it, was weighed and refused. On the golden
spec (spec @bc6fad24, morphic @fa253fe19) the rule leaves out 12 of the 158 entries, each from a
model of two, and keeps no model's entries whole. Ten are the items of the filter lists five
`workers-observability` request bodies send, a group or a leaf node composed with
`workers-observability_filter_node`, whose other variant requires the other `kind`: kept, each would
be a variant a caller can build and the API refuses. Two are the `4XX` bodies of the audit-log
listings, a failure schema pinning `success` to `false` beside a `oneOf` of a shape leaving
`success` a boolean and one pinning it to `true`: kept, the entry over the second would admit every
failure body the first admits, and a `StrictOneOf` union would refuse them all as ambiguous
([unions](../refine/unions.md#variant-identity-and-recognition)).

The plan holds the entries because several artifacts read them: an SDK target declares a variant for
each, the docs render a table for it, a CLI gives flags for its members ([a command-line
target](../docs-and-mock.md#a-command-line-target)), a mock reads a request body by them ([what a
mock accepts](../docs-and-mock.md#what-a-mock-accepts)), and the samples and a mock show values of
it, which the example set holds ([one set of examples](../docs-and-mock.md#one-set-of-examples)).
Two of them reading the shapes apart would show members another lacks, which is the third test of
[plan or refine](plan-or-refine.md), and the example set is the plan's, which imports no refine
helper ([packages](../packages.md)), so none can serve it. Every SDK target reads `Composed`, one
with intersection types among them, since an intersection loses values the entries keep
([TypeScript](../targets/typescript/unions.md#a-model-narrowing-a-union)). On the golden spec (spec
@bc6fad24, morphic @ea70eba79), 23 models narrow a union beside a member of their own, in 158
entries: `rulesets_ResponseRule` over the 21 variants of `rulesets_RequestRule`, and
`dns-records_dns-record-batch-patch` over a union of two variants that narrow unions of 8 and 13, so
21 entries. The 26 others add nothing to their union, and none is a case no distribution serves.

## Variants that can share a value

An `any_of` union is inclusive in a shape when two of its variants can admit one value the document
admits there, and a union of any other wire shape is inclusive nowhere. The plan decides it for each
shape the union is projected in ([below](#a-shape-reaches-what-it-holds)), as that shape's
`ProjectedShape.Inclusive`, and for the declaration no shape projects, as `plan.Type.Inclusive`.
What admitting a value means is in [unions](../refine/unions.md#variant-admission). The plan proves
two variants disjoint, admitting no such value in common, by these rules, and a pair none of them
separates can share one:

- **Kinds.** Their JSON kinds have none in common. A variant's kinds are its type's: object for a
  model or a map, array for a list, a tuple or a `Positional` model, its surviving members' wire
  forms' for a closed enum ([enums](../refine/enums.md#a-member-on-the-wire)), its values' for a
  literal, its `ValueType`'s and its surviving members' wire forms' for an open enum, its variants'
  for a union, its base's for a model that only names one, and every kind for the `Any` type, the
  `any` primitive, which `{}` compiles to, and an `External`, whose wire form is its library type's.
  Each other primitive's is boolean for `bool`, a number for a numeric kind and a string for the
  rest. A scalar's are those of the `WireType` its encoding names (`ScalarChain.Encoding`), the type
  its values travel as, and its root's where none does. A position admitting `null`
  ([unions](../refine/unions.md#a-null-a-variant-admits)) adds `null`, but a variant's own `null` is
  its union's, so the rules leave it out, and a variant admitting only `null` takes no part. Kinds
  are JSON's, so they separate nothing in a union that text carries, at any depth: a parameter's, a
  header's, a form field's or a decoded body's, unless its content is JSON. `since=-10` is the text
  of an integer and of a string alike, so there only values separate variants, compared by their
  texts, with every spelling of a number its one value: `1.0` is also the text of `1`.
- **Values.** Each admits finitely many values, as a closed enum (its surviving members' wire forms,
  after `ir.ValueChecker.CheckConstraints` filters a non-flags enum's `Enum.Constraints`,
  [plan policy](policy.md#an-enum-keeps-a-value-it-does-not-list)), a literal or a union of them
  does, and no value is in both, compared as JSON Schema compares instances: `1` and `1.0` are one.
  A `Flags` enum's values are its members' combinations, and one with an effective `FallbackMember`
  (one not refused by `Enum.Constraints` on a non-flags enum) takes every value of its `ValueType`,
  substituting that member for one it does not list.
- **Members.** Both are models laid out by name, read through `FlattenedProperties` as the JSON wire
  lays them out: each member under its JSON name (`WireNameByFormat`'s entry for JSON, else
  `WireName`), a `Flatten` property's members at its model's own level, and a position's kinds read
  from the property's own `Encoding` before its type's. One requires a member the other cannot hold:
  one it does not declare while it is closed and no model in its flattening has a catch-all
  (`AdditionalProperties`), or one it declares at a position disjoint from the first's by these
  rules. Both are read in the shape the union is decided in
  ([ProjectedShape](#projectedshape--visibility-projection)): a member that shape leaves out is
  undeclared there, and one separates only where the shape holds and requires it, as
  `RequiredProperties` and `UndeclaredRequired` say, an overridden declaration counting, so a base
  requiring `id` separates subtypes that redeclare `id` as different one-value enums. A `readOnly`
  member separates in a read shape and not in a create one, none separates in a patch shape, which
  relaxes its members ([below](#what-a-patch-relaxes)), and none `ClientOptional` marks, which a
  client treats as optional. The declaration no shape projects is decided for every filter at once:
  a member separates only where no filter can leave it out, its `Visibility` the zero value, and a
  declaration some filter leaves out separates only where its model is closed as well. A catch-all
  beside a closure holds the members it governs, as `patternProperties` beside
  `additionalProperties: false` does ([catch-alls](../../ir/models.md#catch-alls)), so the closure
  alone separates nothing, and a polymorphic base, which holds its subtypes' values and the members
  they add, counts as open.

Disjointness is the least relation these rules close over, so two models are disjoint only through a
finite chain of separated members, and a cycle of models separates nothing by itself. The plan
computes it once for the document, over the pairs of positions its `any_of` unions reach in each
shape, adding each pair a rule separates until a round adds none. That costs a polynomial in those
pairs, and each union's answer is the same in whatever order the unions are planned. A walk per
union that counts a pair it is still comparing as sharing finds the same pairs, but it compares a
pair once per path to it, exponentially many as required members nest, and caching what it finds
while another pair is pending lets the union planned first decide a later one's answer.

The rules are sound, not complete. A pair they leave sharing may still admit no common value, as a
`date` and a `uuid` string do, and is then inclusive: it holds every value correctly, though more
loosely than a closed sum would. Aside from filtering a non-flags enum's members and
`FallbackMember` against `Enum.Constraints` above, `Constraints` take no part, since admitting a
value leaves them to validation, bar a tuple's `MinItems`, which these rules leave unread too, so
two variants that differ only in a bound do share values.

Whether a union is inclusive shapes its declaration, so a document that changes it breaks that
declaration's callers: a variant added or widened, a member no longer required or newly left out of
the shape, a catch-all beside a closure, or text newly carrying the union turns a closed sum
inclusive, and the reverse narrows an inclusive one. Each shape is decided apart, so a new place a
union travels adds a declaration rather than changing one: an operation that first sends a union in
a merge-patch body adds its patch shape, inclusive where members alone separated its variants, and
leaves the closed sum read elsewhere as it was. Text is the one distant read the rules keep, since
it drops the kinds that separate variants elsewhere, so a parameter or header first carrying a union
changes every declaration whose projection that position shares.

On the golden spec (spec @319dc756, morphic @438bebe2), 515 unions are untagged, not exclusive, and
have two or more variants. Operations reach 484 of them, in 486 declarations, and none reaches the
other 31. These rules prove 383 disjoint in every declaration they take, and those lower as a closed
sum; no union is a closed sum in one shape and inclusive in another. A parameter reaches 53, 52 of
them in a query string, and values separate one, so 38 the rules would separate in JSON are
inclusive, such as `since: anyOf [string, integer]`, whose `-10` both variants read. The zone
settings stay a closed sum in the `PATCH` body that reaches them, a list of them whose elements keep
the `id` separating them. Of the 132 left, 72 have two variants that both admit an object, such as
the 17 identity providers an account's Access listing returns. Each refines one base whose `type`
enum lists all 17, and each `config` is open with no required member, so nothing separates the 13
that do not narrow it to their own: the value of one is read by every other of them whose `config`
names one of its members and declares none at another type.

## A free-form object

`type: object` alone says its value is an object and no more. Read as a model with no member, it
would leave a caller nothing to read and no way to send one. So `plan.Type.FreeForm` marks a model
the IR leaves open (`AdditionalPropertiesMode` unset) that has no property once flattened, no
catch-all of its own or of a model in its flattening, no entry in `Unflattened` and no
`Discriminator`, and is neither `Abstract`, `Positional` nor a decorator. **Every reader takes a
type so marked as a map of strings to the top type**, as `additionalProperties: true` beside one
that requires nothing gives, bound by the counts the model states:

- it declares nothing, under a shape as elsewhere, and each use is the target's map ([unknown
  members](../refine/models.md#unknown-members));
- an example of one keeps every member, under each shape;
- a form or multipart body of one holds one field for its entries, and an exploded parameter of one
  owns the names a map's does.

A model that composes one decides for itself, by what it holds once flattened, and so does an entry
of `Composed`, whose own `FreeForm` is set where it is laid out over a free-form variant and holds
nothing beside it, neither a property nor a catch-all. A decorator is no free-form object itself,
and a reference to one is read through its `Alias`, as every reference is. Names the model requires
and declares nowhere (`UndeclaredRequired`) make it no less a map, and are documented at each use.
On the golden spec 1,171 models state nothing else, the `filter` of a vector query among them, and
29 examples declared on one hold members (spec @490dda2e). The rules proving two variants apart read
one as the model it is ([above](#variants-that-can-share-a-value)). T-46 and T-81 hold it.

## ProjectedShape — visibility projection

One logical model produces N wire shapes across the lifecycle. A shape is a visibility filter, the
lifecycles a member must be visible in one of, and whether it is a patch shape, a `PATCH` body's
that relaxes the members it holds ([below](#what-a-patch-relaxes)). `ProjectedShape(type, shape)` is a
**computed traversal in the plan layer**; the IR stores only the single logical model plus
visibility facts and never the projected variants (INV2;
[properties](../../ir/properties.md#visibility)). The plan keeps one `ProjectedShape` for each shape the
document exercises a type in, in the type's `plan.Type.Shapes`, sorted by filter, lifecycle by
lifecycle, and then by patch, so a refiner knows exactly which shapes to build: those entries are
the projections the type needs, and nothing else lists them. They are a list, since a filter is a
set of lifecycles, which no string key holds without an escaping of its own ([the
plan](overview.md)).

```go
type ProjectedShape struct {
    Filter      []ir.Lifecycle  // the lifecycles a member must be visible in one of, sorted
    Patch       bool            // a PATCH body's that relaxes its members: each optional (below)
    NameSuffix  []string        // the words its declaration adds to the type's name; empty = the
                                // type's own name, the read shape's (below)
    IsReadAlias bool            // its projection coincides with the read one: declared as an alias
                                // of the type's own declaration (below)
    Props       []ir.PropertyID // a model's properties visible in this shape
    Inclusive   bool            // a union's: two variants can admit one value in this shape (above)
    Inferred    map[string]ir.Provenance
}
```

`Props` are drawn from `plan.Type.FlattenedProperties`, so a composed model's shapes hold what it
inherits and mixes in, each member visible as the declaration it takes says
([models](../../ir/models.md#the-flattening)). A member is visible when its `Only` names a lifecycle
of the filter, or none of the filter's class: `readOnly → Only:[read, delete, query]`;
`writeOnly → Only:[create, update]` ([properties](../../ir/properties.md#visibility));
`Visibility.None` → excluded from every projection (distinct from the zero
value). A patch shape makes every property it holds optional ([below](#what-a-patch-relaxes)), and
no shape carries a property's default onto the wire ([values](../refine/values.md)). Unknown
visibility classes are opaque filters evaluated per class
([properties](../../ir/properties.md#visibility)).

## What a patch relaxes

A `PATCH` body requires the members its schema requires, as any other body does. Its shape is a
patch shape, every member optional, only where something says the body describes the resource rather
than the request:

- its binding's `PatchImplicitOptionality` points at `true`, which a format lowers where it asks for
  the transform, as TypeSpec's `@patch(#{implicitOptionality: true})` does;
- or the field is nil and the content's media type is `application/merge-patch+json`, compared
  without parameters and without regard to letter case. A merge patch names only what it changes and
  leaves every absent member as it was (RFC 7396 §1), so a schema requiring a member there describes
  the resource the patch is applied to. This reading is inferred, so it is `plan.Policy.MergePatch`,
  on by default, and the shape's `Inferred` marks its `Patch` ([plan
  policy](policy.md#a-merge-patch-relaxes-what-its-schema-requires)).

`false` relaxes nothing, whatever the media type. The shape belongs to the content, so an operation
offering one type as `application/json` and as a merge patch declares it in two shapes. It sends the
merge patch: under `MergePatch`, a `PATCH` binding leaving the field nil chooses a merge-patch
content over the others its ranking places with it ([one choice](responses.md#one-choice)), so
the request an SDK builds is the one the relaxation was read from. A mock reads a body by the
content it arrives as, and accepts either.

A patch shape sends a member or leaves it out, and leaves its nullability the schema's. A merge
patch removes a member by sending `null` (RFC 7396 §2), which a caller can write only where the
reference admits null: a member's through its optional form, and a map's or a catch-all's value as
that value's own null, an entry being in the map or not
([optionality](../refine/models.md#optionality--nullability--presence-inv8)). Removing any other is
outside what the shape offers: the schema typing the body admits no `null` there, and a document
that means removal admits it. The two merge patches of the golden spec that say `null` removes an
entry, a Worker script's bulk secrets, hold the secrets in a map whose `Value` is `Nullable`, which
the compiler read from a `nullable: true` beside an `allOf` and marked `Inferred` as
`nullable-inference` (spec @bc6fad24, morphic @fa253fe19).

No compiler sets the field today, and nil states nothing ([patch
optionality](../../ir/http-binding.md#patch-optionality)), as the plan needs: an emitter sees a
binding and never the format behind it (INV1), so one default has to serve every format.

On the golden spec (spec @bc6fad24, morphic @fa253fe19) every one of the 276 `PATCH` bindings leaves
the field nil. Their bodies have 269 contents, 257 of them `application/json` and 6 a merge patch,
and the top-level model of 80 requires a member. Of those, 78 are no merge patch, and 62 name a
model only that body reaches, written for the request: the addressing prefix's `description`, a BGP
prefix's `advertised`, an invite's `status`. Relaxing them lets a caller build a request the server
refuses. The two merge patches requiring a member reuse the resource's schema, a Preview's and a
Worker's, whose operation says omitted properties are left unchanged; keeping what they require
would make every edit of a Worker restate six members. Each of the six merge patches sits beside an
`application/json` content declaring the same members, two more of the 78 among them, which the
smaller key would choose: without the choice above no request would go out relaxed, and an edit of
a Worker would still restate its six. Four readings lost to this one:

- **Every `PATCH` body relaxes.** It drops the required members of the 78, and over all a patch
  shape reaches it relaxes 346 members of 213 models.
- **None does unless the binding says so.** It is wrong for the two merge patches and for any
  document reusing a resource's schema that way, and the caller it fails has no way to send a
  partial edit.
- **Relax where a schema is shared with another body or a response.** Whether a schema is shared
  changes as operations are added, so an operation added elsewhere would relax a declaration its
  callers already build.
- **Relax the `application/json` content beside a merge patch, and keep choosing it.** That media
  type says nothing of the members a body leaves out, and which content is the merge patch's twin is
  a second guess: three of the six pairs are two inline schemas, alike only member by member.

Under this rule a patch shape reaches 54 models there and relaxes 49 members of 21 of them, counted
by the steps [the shape counts below](#the-declaration-a-shape-takes) name, a decorator no model of
its own; counting each decorator as one gives 68 models and 62 members of 25. The two merge patches
are the only bodies relaxed whose top-level model requires a member. A merge patch whose schema was
written for the patch and requires a member is relaxed too, and the server then refuses what the SDK
let through; turning `MergePatch` off restores what the schema says. T-59 holds the rule.

## A shape reaches what it holds

Each root the [usage table](../../ir/derived-facts.md#usage) lists takes a shape. Its filter is the
one the operation names for its view, `ParameterVisibility` for the request and
`ReturnTypeVisibility` for the response, and otherwise follows the side the table puts the root on.
What the client reads takes `read`. What it writes takes the lifecycles of its HTTP method, its
primary mapping's ([bindings](bindings.md)): `query` for `GET` and `HEAD`, `create` for `POST`,
`create` and `update` for `PUT`, `update` for `PATCH`, `delete` for `DELETE`, and `create` and
`update` for any other method and for an operation with no HTTP mapping. So the request of a webhook
or a callback, which the API starts, takes `read`, and a message takes the side its binding's
direction gives it. A `PATCH` body's shape is a patch shape where [its binding or its media
type](#what-a-patch-relaxes) says so. A `readOnly` member, visible in `read`, `delete` and `query`,
thus reaches a `GET`'s parameters and a `DELETE`'s body, and never the body of a `POST` or a `PUT`
the client sends.

A shape reaches every type a position of it holds, in that same shape: each member the shape holds,
a catch-all's values, a union's variants, a polymorphic base's subtypes, a map's values, and a
decorator's or alias's base. A list's or a tuple's elements take the same filter without the patch,
since a patch replaces an array whole (RFC 7396 §2): the golden spec's zone-settings `PATCH` sends a
list of settings, each carrying the `id` that names it. So every type holding a model a shape
projects is projected with it, `Target` beside `TargetCreate` and `TargetUpdatePatch`, each holding
its variants' projections in that shape and each decided apart. Shapes whose projections of a type
coincide, every model it reaches holding and requiring the same members in both, share one
declaration where they share a name, and one coinciding with the read projection is an alias of that
one's ([below](#the-declaration-a-shape-takes)), so they take one answer, inclusive where either is.
A type no shape reaches is declared once, unprojected: it holds every member but those
`Visibility.None` hides, requires only the required members no filter can leave
out, and `plan.Type.Inclusive` decides it. A shape reaching a model reaches each union it narrows,
too, every value of the model being a value of one of that union's variants
([inheritance](../refine/models.md#inheritance)).

## The declaration a shape takes

A type's declarations are named by the plan, so an SDK, the docs and a mock call each the same. A
shape's `NameSuffix` is the words its declaration adds to its type's own:

1. **None for the read shape**, the filter `read` alone and no patch. Its declaration is the type's
   own, under the type's own name, `User`, and it is declared wherever a shape takes it or an alias
   names it (below), whether or not an operation reads the type.
2. **For every other shape, its filter's lifecycles, in the filter's sorted order, then `patch` for
   a patch shape.** Each lifecycle gives the words `ir.CanonicalWords` reads off it, a custom
   class's `<class>:<member>` its class's and then its member's. A `POST` body is `UserCreate`, a
   `PUT`'s `UserCreateUpdate`, a `PATCH`'s `UserUpdate`, and a merge patch's `UserUpdatePatch`.

Only a kind whose declaration spells its members' types takes one for a shape: a model that is no
[free-form object](#a-free-form-object), a union and a tuple's positional form. An enum, a literal
and an external type keep their one declaration, where they have one, under their own name, whatever
shape reaches them, since a shape chooses which members a model holds and nothing about a value of
theirs; a list, a map and a scalar declare nothing; and a decorator takes none, each reference to it
being one to its base ([decorators](../refine/decorators.md)).

Where such a shape's projection of the type coincides with the read projection,
`ProjectedShape.IsReadAlias` is set and its declaration is an alias of the type's own, `type
UserCreate = User` in Go and a `typealias` in Kotlin, which declares no second type
([Go](../targets/go/models.md#a-shape-that-is-an-alias),
[TypeScript](../targets/typescript/models.md#a-shape-per-lifecycle),
[Kotlin](../targets/kotlin/models.md#a-shape-that-is-an-alias)). A signature names the shape either
way, so the name a caller writes for a request is the same before and after its projection leaves
the read one. That holds for each name a caller writes to build the value, a union's variants among
them: Go aliases the interface and each wrapper of a union, or of a polymorphic base, which it
declares the same way, and declares each factory under the shape's name, and Kotlin reaches a
model's factory and a union's, one for each variant, through the alias. It does not hold for a class
Kotlin nests, a builder or a variant's wrapper, which no `typealias` reaches: a caller naming one
writes the type's own, `User.Builder`, and changes that line when the projections part.

The docs give shapes that coincide one table, which names each of them ([what the docs
render](../docs-and-mock.md#what-the-docs-render)).

A type no shape reaches keeps its own name. The words are neutral, and each target cases them with
the type's ([naming](../refine/naming.md)). A name that renders as another declaration's is a
collision `ident.Resolve` resolves
([collisions](../refine/naming.md#collisions-and-the-names-a-generation-shipped)). Two filters of
one type whose words come out alike, as the custom lifecycles `Foo:BarBaz` and `FooBar:Baz` do, are
still two shapes and two declarations, told apart there in the order of their keys. Among the names
no generation shipped, a shape's symbol is named after every type's own in its scope, so a component
the source calls `UserCreate` keeps that name and the shape takes the suffix; a shape's name a
generation shipped is kept as any shipped name is, so a component of that name added later takes the
suffix instead. An alias's symbol is recorded as a declaration's is, under the same key, which
carries its name, a suffix included, through the run that turns it into a declaration. The symbol
keys under its type as `<TypeID>#<shape>` ([write / integrate](../write-integrate.md)): the type's
ID with `%` and `#` percent-encoded, as every key writes an ID, then the lifecycles joined by `,`,
then `+patch`, with `%`, `,`, `+` and `#` inside a lifecycle percent-encoded, so no two shapes share
a key and none shares one with a type.

A name reads only the type and the shape. So an operation added to the document adds a declaration
or an alias, or uses one that exists, and renames none; and a member gaining or losing a `readOnly`
or `writeOnly` marker, or a type it holds doing so, turns an alias into a declaration of its own, or
back, under the name it had. A caller who wrote the request's name compiles against both, where one
who wrote the type's own name for a request no longer does once the two differ, and a JVM binary
built before must be rebuilt, the method's parameter being another class (Go 1.27.3 and Kotlin
2.4.0, each with the caller in another module). The Swift export shows no `typealias`, so a Swift
caller names the type's own class until the projections differ and the shape's class from then on.
Only a class for every shape would spare Swift that, which is refused below.

Two shapes with different names can still coincide, as a `POST`'s and a `PUT`'s do wherever no
member is visible in one of `create` and `update` alone, and they stay two declarations with the
same members, or two aliases. Five other ways of naming lost:

- **The type's own name wherever a shape coincides with the read projection**, one declaration and
  no alias. An API adding a `readOnly` or `writeOnly` member, an additive change, then renames the
  request type its callers build, and the prior manifest cannot keep the name, the shape having had
  no entry of its own.
- **A declaration of its own for every shape, coinciding or not.** No name or type would ever move,
  for a Swift caller either, at the price of a second declaration wherever an alias now sits and
  of a conversion before a value read can be sent back.
- **The lifecycles of the shapes that share it**, the first in sorted order or all of them. Which
  shapes a document exercises changes with its operations: a model only a `PUT` writes is
  `UserCreateUpdate` until a `POST` joins, and `UserCreate` after.
- **The type's own name for the only shape a type takes.** A model only requests hold, with a
  `readOnly` member, would be `User` until an operation returns it, then `UserCreate`.
- **One canonical lifecycle for the projection**, the first that gives it. That names the body of a
  type only a `PATCH` writes `UserCreate`.

The aliases are the cost, and they are most of the names. On the golden spec (spec @bc6fad24,
morphic @fa253fe19), OpenAPI's `readOnly` and `writeOnly` give 1,629 properties a visibility, and
420 of the types operations reach, 388 models and 32 unions, are written in a shape that leaves the
read projection. They take 432 such projections and 673 declarations: 230 `Create`, 231
`CreateUpdate`, 176 `Update` and 36 `UpdatePatch`, 241 more than one declaration for each projection
would be. Beside them 3,170 types take 4,407 aliases: 2,216 `Create`, 1,264 `CreateUpdate`, 790
`Update`, 26 `UpdatePatch`, 81 `Query` and 30 `Delete`; a union's are 512 of them, over 1,715
variants, each a wrapper's alias more in Go. They count each model and union that a parameter, a
request content, or the content or a header of a response, an error or the default response of an
HTTP binding reaches by [the steps above](#a-shape-reaches-what-it-holds): a model's members as
`ir.FlattenedProperties` gives them, one declaration each, the union a model narrows, a polymorphic
base's subtypes, a union's variants and a catch-all's and a map's values in the same shape, a list's
elements without the patch, and a decorator read through to its base and counted as no type of its
own; two projections coincide where every model reached holds and requires the same members. Leaving
out the union a model narrows gives 413 types and 638 declarations instead. The document holds no
tuple. No name of either sort collides with a named type's own. Between two revisions of that spec
(@149d53ea and @bc6fad24), 18 of the 12,688 pairs of a type and a shape that both hold crossed that
line, in 13 types: 14 left the read projection, as the `subdomain` of `workers_Worker` did on
gaining a `readOnly` `url`, and 4 returned to it. The first rejected rule renames all 18. No
operation reads 153 of the 420, which the fourth would rename when one does, and every shape that
writes 166 of them is `update`, or every one `create` and `update`, which the third would rename
when a `POST` joins. T-60 holds the rule.

## A model with lifecycle visibility

IR: `Model{ Properties:[id (readOnly), name (required), email, password (writeOnly, Secret)],
AdditionalPropertiesMode:"closed" }`.

`ProjectedShape(User, {read})` = {id,name,email}; `ProjectedShape(User, {create})` = {name,email,password}.
`FlattenedProperties` walks `Base`, `Implements` and `Mixins` (none here). That `User` is both
written and read is the derived-fact index's, `Facts.Usage(User)` = Input|Output, which no plan
field copies ([plan or refine](plan-or-refine.md)).

What refine and emit build from it: [Go](../targets/go/models.md#user-in-go),
[TypeScript](../targets/typescript/models.md),
[Kotlin](../targets/kotlin/models.md).
