# Models

Part of the [IR design](./README.md). Structs, objects and messages: what a model declares, what it
composes, and how a consumer reads the shape the two make together.

```go
type Model struct {
    TypeCommon
    Properties     []Property
    RequiredProperties []string    // wire names of members an instance must carry that no own
                                   // property declares: one Base, Implements or Mixins declare,
                                   // which this model makes required, or one only the catch-all
                                   // governs (JSON Schema `required`); none names an own property
    Base           *TypeRef        // declared single inheritance (TypeSpec extends, allOf-as-inheritance)
    Implements     []TypeRef       // interface conformance, N-ary (GraphQL `implements A & B`); targets are Abstract models
    Mixins         []TypeRef       // composition without subtyping (Smithy mixins, TypeSpec spread provenance, extra allOf entries)
    AdditionalProperties *AdditionalProperties // catch-all beside the declared structure; a catch-all
                                     // with nothing beside it is a Map, never a Model (docs/ir/containers.md)
    AdditionalPropertiesMode AdditionalMode // openness beyond declared + the catch-all's patterns
    Constraints    *Constraints    // cardinality of the property set (minProperties/maxProperties)
                                   // this model's own schema writes; AdditionalPropertiesMode says whether
                                   // undeclared properties are allowed at all, this how many an
                                   // instance may carry, intersected across Base and Mixins by a
                                   // reader (ir.PropertyCountBounds)
    Abstract       bool            // cannot be instantiated directly; fields may be typed by it and
                                   // resolve to a conforming concrete model (GraphQL interface types)
    Positional     bool            // properties serialize positionally as a tuple ordered by WireID
                                   // (Erlang records: tag at element 1, fields at 2..N; WireID is the
                                   // 1-based element index, matching element/2)
    ExtensionRanges []WireIDRange  // wire-ID ranges reserved for third-party extension fields
                                   // (protobuf `extensions 100 to 199`)
    Discriminator  *Discriminator  // set on the polymorphic base
    DiscriminatorValue string      // set on each subtype one tag routes to: the key one ancestor's
                                   // discriminator routes it by; it routes nothing
    InputOnly      bool            // GraphQL input types; distinct identity from output types
}

type AdditionalMode string
// ""                         — unspecified (open by JSON Schema default)
// "closed"                   — no properties beyond the declared set and the catch-all's patterns
//                              (additionalProperties: false, closed-by-construction records)
// "closed_after_composition" — closed once composition is resolved (unevaluatedProperties: false
//                              with no additionalProperties beside it, which would leave it
//                              saying nothing)

type WireIDRange struct { From, To int }

type AdditionalProperties struct {
    Value    *TypeRef          // a key no pattern matches; nil = no such key is allowed, only beside
                               // Patterns (docs/ir/models.md#catch-alls)
    Key      *TypeRef          // nil = string keys, the one spelling of them (docs/ir/containers.md)
    Patterns []PatternProperty // key-pattern-scoped value schemas (JSON Schema patternProperties)
}
type PatternProperty struct { Pattern string; Value TypeRef }
```

## Discriminator

```go
type Discriminator struct {
    // Exactly one of Property / PropertyName / TupleElementIndex locates the tag:
    Property          PropertyID        // model hierarchies: the property that carries the tag, the
                                        // declaration this model's flattening takes for it
    PropertyName string                 // unions: wire name of the tag property (it exists on no single
                                        // model, so there is no PropertyID to point at; TypeSpec @discriminated
                                        // discriminatorPropertyName, OpenAPI discriminator on oneOf)
    TupleElementIndex *int              // positional: 0-based tuple element carrying the tag Literal
                                        // (Erlang tagged tuples {ok, V} | {error, R}; JSON arrays with a
                                        // const head via prefixItems)
    Mapping           map[string]TypeID // wire value → the type it routes to: a union's variant, or a
                                        // hierarchy's base or subtype; nil on a union = infer by type
                                        // name, else the routes declared or inferred and the one the
                                        // source implies to each variant they leave out; on a model,
                                        // Mapping and DecodeOnlyRoutes together hold its whole route table
    DecodeOnlyRoutes  map[string]TypeID // wire value → the type it routes to, for each route the
                                        // source gives that Mapping leaves out: a decoder reads it
                                        // after Mapping, an encoder never writes it; nil or
                                        // empty = none
    Default           TypeID            // variant to use when the tag is absent/unrecognized
                                        // (OpenAPI 3.2 defaultMapping); zero = none
    Envelope          string            // "" = tag inline in the variant object;
                                        // "object" = {kind, value} wrapper (TypeSpec @discriminated envelope)
    EnvelopeValueName string            // wire name of the envelope's value property (default "value";
                                        // TypeSpec envelopePropertyName); meaningful only when Envelope=="object"
    IsInferred        bool              // discovered heuristically (each variant pins a property to
                                        // values no other admits), not declared; a heuristic filling
                                        // only the Mapping of a declared one leaves it false
}
```

A heuristic that sets `IsInferred`, or fills the `Mapping` of a discriminator the source declares
with none, names itself in the `Provenance.Inferred` of the node holding the discriminator
([provenance](./provenance.md)), as every heuristic does. `IsInferred` alone says which half was
read in: the tag itself, or only where its values route.

On a union, a nil `Mapping` routes each variant by the name of its type, as OpenAPI's implicit
mapping routes by component name, and one holding an entry routes by its entries alone. So a
compiler writes into a `Mapping`, beside the entries its source writes, the route the source
implies to each variant it declares none for, and writes the routes out too where a variant's type
carries no name the source routes it by, as the OpenAPI compiler does for a variant composed over
its branch or a node hoisted for a keyword beside its `$ref`
([`discriminator`](../compilers/openapi.md#discriminator)): a consumer reads a type's name to route
only where the `Mapping` is nil. Reading a variant's name beside the entries, as OpenAPI's text
routes a value no entry keys, would keep the IR nearer the source, but a variant whose type carries
no such name would need its route written all the same, two spellings of one route, and every
consumer would merge entries and names itself.

A `Mapping` is also what a consumer writing an instance picks the variant's tag from. A source can
imply a second route to a variant an entry routes: OpenAPI reads every value no entry keys as a
component name, so a payload tagged `Dog` selects `Dog` beside an entry `dog: Dog`. Written into
`Mapping`, the name would give the variant a second tag with nothing to say which to write, so it
is a route of `DecodeOnlyRoutes`, of a union's discriminator and a hierarchy's alike, which holds
every route the source's rule gives that `Mapping` leaves out, whether or not the variant admits
the tag: left out, a payload carrying it would route to `Default`, which takes only a value the
source routes nowhere. A decoder routes by `Mapping`, then `DecodeOnlyRoutes`, then recognition,
then `Default`, a union's empty `Mapping` routing each variant by its type's name. An encoder picks
the tag from the `Mapping` of the discriminator it writes for, as an example and `irfacts`' variant
keys read `Mapping` alone. Each tag has one route, so
`irverify` reports a decode-only key `Mapping` holds, or, beside a union's empty `Mapping`, one that
is a variant's type name (`ir/discriminator-route-duplicate`). A mark inside `Mapping` was rejected:
a consumer ignoring the mark writes the name, where one ignoring the second map only decodes less.

A variant or subtype no route reaches, no `Mapping` entry, decode-only route or `Default` naming its
type, nor beside a union's empty `Mapping` the name of its type, which a type with no name lacks, is
one a decoder reaches only by recognizing it. `passes.Validate` reports each as an info,
`pass/discriminator-unmapped-variant`, at the union or model holding the discriminator: a union's
variant, and each model below a base along `ir.Supertypes` once, judged by the discriminator on the
nearest model above it holding one (#1844), of two at one distance the one a breadth-first walk down
from every discriminator, in ID order, reaches it from first. So a chain of discriminators draws one
finding a model, not one a pair of discriminator and model below it. A subtype that discriminator
routes no tag to, though it routes a model below it that no nearer discriminator judges, is
abstract: the finding says it routes only through its subtypes, since it has no route of its own. A
variant admitting `null` alone carries no tag and draws none. A variant with no name beside an empty
`Mapping` is a fact of the source, which validation notes and `irverify` accepts, both reading the
name route by `ir.VariantNameRoute`.

A model's discriminator holds its whole route table: `Mapping` routes the model and each subtype it
routes by every tag a writer may use, and `DecodeOnlyRoutes` each other tag the source routes by, so
a consumer reads a base's routes from those two maps alone, never from its subtypes.
`DiscriminatorValue` routes nothing. It names the key that a discriminator on one of the subtype's
ancestors routes it by, so it is what an encoder writes only through that discriminator: a key that
discriminator's `Mapping` names it under, or else the name the source routes it by. Another
discriminator above the subtype may route it by another tag. With `Pet` and `Dog` each holding a
discriminator, `Dog` mapping `lab` to `Labrador`, which composes `Dog`, `Labrador.DiscriminatorValue`
is `lab`, while `Pet`'s `Mapping` keys `Labrador` under `Labrador` and routes no `lab`: an encoder
writing a `Labrador` as a `Pet` writes `Labrador`, and one writing it as a `Dog` writes `lab`
(`TestDiscriminatorRoutes_EachOfTwoDiscriminatorsMapsItsRoutes`,
`compilers/openapi/internal/schema/discriminator_routes_test.go`).
It is empty on a model no one tag routes to, such as one no discriminator routes, as none routes
a schema composing a discriminated union that does not list it, each of its instances carrying the
tag of the variant it is ([below](#a-union-a-composition-names)). Where the subtype admits no
instance carrying the name it is routed by, a heuristic may read the tag off the strings it admits
instead, leaving the field empty where it admits several or none, and names itself in the subtype's
`Provenance.Inferred`. Two subtypes may carry one tag, where the instances of each carry only it, as
every subtype of a base pinning its tag to one value does, and that tag then routes to more than
one. A reading that declined there, as one filling a `Mapping`, which keys one target per tag, must,
would leave each a tag its own instances reject for an encoder to write.

A model's discriminator routes to its subtypes, and to the model itself where it is not `Abstract`:
the instances of a concrete base are a payload as its subtypes' are, as an OpenAPI `mapping` may
name the schema declaring the `discriminator`, and the base's own shape is a variant of every
reference to it ([a polymorphic base](../emitters/refine/unions.md#a-polymorphic-base)). An
`Abstract` model has no instance of its own, so `passes.Validate` refuses a route to it from its own
`Mapping`, `DecodeOnlyRoutes` or `Default` as one to a type that is no variant
(`pass/discriminator-missing-variant`). The base carries no `DiscriminatorValue` for its own route:
that field is the tag a discriminator on an ancestor routes a model by, which no ancestor of the
base holds, and the base's route is its `Mapping` entry, so the fact has one home. `ir.IsSubtype`
stays irreflexive: this is a clause of the route, not of the subtype relation every other reader of
it asks.

## Composition

`Properties` contains only the model's *own* properties. Consumers walk `Base`, `Implements`, and
`Mixins` for the full shape; the flattening is computed, never stored. `ir.FlattenedProperties`
computes it, by the rules under *The flattening* below; `ir.ExposedProperties` computes the flat set
of property IDs it reads, and `ir.Supertypes` and `ir.IsSubtype` the subtype relation, which
excludes mixins; `irfacts.Index` answers the exposed set and the subtype relation for many
questions at once ([derived-facts](./derived-facts.md)). This preserves what oagen and Kiota lose:
the difference between "inherits from", "conforms to", "mixes in", and "declares". `Base` is single
(subtype identity); `Implements` is N-ary conformance to `Abstract` models — the distinction matters
because GraphQL allows multiple interfaces while every class-based target language allows at most
one base class.

**Knots.** The IR permits a composition cycle, and the flattening reads it to its fixpoint, so no
target is refused one. JSON Schema says a schema SHOULD NOT be one, and `passes.Validate` reports each
type of a cycle of bases and mixins, `pass/composition-cycle`, a warning (`Implements` is not read:
it is GraphQL's). It reports as well each type with no finite value, `pass/uninhabited-type`, a
warning: a type whose every way to a value needs a type that needs it in turn, a model requiring
itself through required properties that are not nullable, a list that must hold an element of
itself, a tuple that must hold itself, a union all of whose variants are such. Each is told at every
type of the type cycle, naming the base, mixin, property, element or variant that leads on, and a
cycle of composition is told once, as that, and not again as lacking a value. A base or mixin that
is a union is no need of the model composing it: a union that lists a model composing it, `Shape`
over `Circle` whose `allOf` names `Shape`, narrows nothing ([a union a composition
names](#a-union-a-composition-names)), and each instance is one variant. Not read, each of which can
only leave a type cycle unreported: a member only `RequiredProperties` makes required, a bound on the position
of a reference to a list, and `Implements`.

## Required members

Whether an own property must be present is its
`Required` ([properties](./properties.md)). A member the model requires that none of its own
properties declares is in `RequiredProperties`, by wire name and once (`irverify` refuses a repeat as
`ir/requires-duplicate`), in the order the source's `required` lists name it: an inherited property
the model makes required, as `allOf: [{$ref: User}, {required: [id]}]` makes `User`'s `id` required
on the composed model, or a member only the catch-all governs, which JSON Schema requires whether or
not a schema declares it. The flattening resolves each name over the flattened shape (below), and
the IR asserts nothing about which of these a name is, since saying so needs the hierarchy walked. A
name an own property declares is never listed (`irverify` refuses it as `ir/requires-own-property`),
so required-ness has one home per member. A model that requires a member is neither a map
([containers](./containers.md)) nor a decorator ([annotations](./annotations.md#decorators)), since
a map requires no key and a decorator says nothing its `Base` does not.

## Catch-alls

`AdditionalProperties` types the members a model does not declare, and `AdditionalPropertiesMode` says whether any are
allowed: `""`, `closed` or `closed_after_composition`, and `irverify` reports any other value
(`ir/unknown-additional-mode`). `Value` types a key no pattern matches, each pattern's `Value` a key it matches, and `Key`
every key the catch-all governs. Three combinations arise, and each says one thing about the keys
no pattern matches:

- **A value.** Such a key is allowed and its value is of `Value`'s type: an object writing
  `additionalProperties` as a schema, or as `true`, which types it as the top type.
- **Patterns and no value.** No such key is allowed, as `Tuple.Rest` is nil when no element may
  follow: an object writing `patternProperties` beside `additionalProperties: false`. The model is
  `AdditionalPropertiesMode` closed as well, which says the same of every member beyond its declared ones and
  the patterns. Beside `closed_after_composition` instead, from `patternProperties` and
  `unevaluatedProperties: false` with no `additionalProperties`, such a key is allowed only where
  composition evaluates it, and the source types it nowhere else, so nothing is supplied for it.
- **Patterns and a value.** Both hold: an object writing `patternProperties` and neither
  `additionalProperties` nor `unevaluatedProperties: false`, whose other keys JSON Schema admits
  whatever they hold, types the value as the top type.

A catch-all with neither a value nor a pattern admits nothing a closed model does not already say,
so it is not written: `irverify` reports one (`ir/catch-all-empty`). A closed model whose catch-all
has a value types keys its closure forbids, so a reader of the value and a reader of the closure
would admit different payloads: `irverify` reports that too (`ir/catch-all-closed`). A model closed
only after composition (`closed_after_composition`) may keep a value, since a catch-all the source
writes is itself what evaluates a key in JSON Schema.

A model's closure and catch-all apply to the members its flattening holds: the closed subtype the
source's author means. Where the source's own closure or catch-all was written beside members it
does not declare, a `$ref` target's, an entry's or a branch's, which JSON Schema has it apply to as
well, it is stricter than that, and the compiler keeps the keyword verbatim under `Unmodeled` as
`degraded_lowering` to say where ([boundaries](./boundaries.md#degraded-constructs)).

## The flattening

`ir.FlattenedProperties(types, id)` returns a model's full shape: its members, one per wire name,
each with the declaration it takes, the declarations that one overrides, whether an instance must
carry it, whether its value is redacted and whether it is deprecated, beside the names a `RequiredProperties`
lists that no member declares and the composition entries that name no model. Its rules:

- *What it reads.* The declarations `ExposedProperties` reaches and no others: the model's own, and
  those of every model its `Base`, `Implements` and `Mixins` lead to at any distance. Every
  reference, the root's included, is read through alias scalars, which a use of a target that is no
  object alone owns (below). A root naming no model has an empty shape.
- *Members.* Declarations are one member when their wire names are equal: `WireName`, else
  `Name.Source` (`Property.EffectiveWireName`, [properties](./properties.md)). The empty name is a
  name, the JSON member keyed by the empty string. A per-format name (`WireNameByFormat`) and an
  alias a property answers to (`Name.Aliases`) neither join members nor split one. A property
  several models declare under one `PropertyID`, as the variants of a distributed union do (below),
  is one declaration however often it is read.
- *Layout order.* The walk goes depth first from the root, following each model's `Base`, then its
  `Implements`, then its `Mixins`, each in order, and reads a model's own properties, in source
  order, once it has read every model the model composes that does not compose it in turn. Models
  that compose each other, a cycle the IR permits, are read together, in the order the walk
  finished them. So what a model composes comes before what it declares, conjuncts in the order the
  model lists them.
- *Override.* A later declaration of a wire name overrides an earlier one, and the member stays
  where its name was first read. So a model's declaration overrides that of every model it composes,
  at any distance, unless that model composes it too; and of two declarations whose models do not
  compose each other, the later conjunct's wins: a `Mixin`'s over the `Base`'s, a later `Mixin`'s
  over an earlier one's. A subtype narrowing its base's `petType` to `{const: dog}` keeps the base's
  slot with its own type. The member takes every facet but whether it is required, redacted or
  deprecated — type, `Presence`, visibility, default, docs — from the declaration it takes, and
  lists the ones it overrides, which is where a consumer conjoining more finds them. Nothing is
  reported: redeclaring is how a subtype narrows, and whether two declarations agree is a question
  about their types, which the flattening does not ask. A compiler may ask it: the OpenAPI compiler
  folds every declaration of a member a model's composition decides more than once, its own and
  its entries' alike, a tie going to the later as here, and declares the result on the model
  ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)), so in a
  document it compiles the member is the model's own and this clause decides only what it reported.
- *Requiredness.* A member is required where any of its declarations is `Required`, or any model
  the walk reads lists its wire name in `RequiredProperties`: JSON Schema requires what any conjunct
  requires, so requiredness only accumulates. A name a `RequiredProperties` lists that no member declares is
  undeclared, a member only the catch-all governs.
- *Redaction.* A member is redacted (`FlatProperty.Secret`) where any of its declarations asks for
  it: one that is `Secret`, or whose type is `Sensitive` or has a `Base` that reaches a sensitive
  type ([type graph](./type-graph.md)). A redaction only accumulates, as requiredness does, so a
  conjunct that redeclares a field another conjunct marks secret cannot print it in the clear: the
  member takes the later declaration's type and keeps the earlier one's redaction. A consumer reads
  the member's `Secret` and need not conjoin `Overridden` itself.
- *Deprecation.* A member is deprecated (`FlatProperty.Deprecation`) where any of its declarations
  states a `Deprecation`, and carries that of the last declaration the walk reads that states one,
  the taken one's where it does: a deprecation only accumulates, as a redaction does, so a conjunct
  redeclaring a field another conjunct deprecates does not make it current. A consumer reads the
  member's `Deprecation`, which the taken declaration's own may not hold.
- *Conjuncts that are no model.* A composition entry naming no model once read through alias
  scalars — a scalar, an enum, a union, a map, a list, or a type the registry does not hold —
  contributes no property, so the flattening lists the entry's target as written, once, for its
  consumer to lower (`Base` and `Mixins` name whatever the source composed with, below). Where a
  union there is one the model narrows, `ir.NarrowedShapes` flattens each shape an instance takes
  by this walk too, with a variant read in the union's place
  ([below](#the-shapes-of-a-model-narrowing-a-union)).
- *Member counts.* `ir.PropertyCountBounds` reads, beside the flattening, the intersection of the
  `MinProperties` and `MaxProperties` of the model and of every model and map (`*ir.Map`) it
  composes along `Base` and `Mixins`, read through alias scalars: the largest minimum and the
  smallest maximum, as an instance is held to the bounds of each, and nil where none of them writes
  one. `Implements` is no part, and a union the composition names intersects none. What a count
  bound means on a model carrying a catch-all, `Implements` or a `Discriminator` is open (#2341).
  For a shape `ir.NarrowedShapes` lists, the counts intersect too those of each variant its `SelectedVariants`
  reads in a union's place and of every model or map that one composes
  ([below](#the-shapes-of-a-model-narrowing-a-union)). One reader reads
  each strongly connected component of the composition once, every model of a cycle sharing one
  intersection, so it answers every model of a document in time linear in its models and entries,
  where a walk per model grows with the square of a deep hierarchy. Each model's `Constraints` keep
  what its own schema writes, so a mixin's bound is stated once and a model's own stays
  recoverable, and a reader intersects: `plan.Type` and `passes.Validate`'s model check read the
  intersection, never the model's own alone. Writing the intersection into each model was weighed
  and rejected: it restates a mixin's bound on every model composing it and loses each model's
  own.
- *What it leaves.* A catch-all, `AdditionalProperties` and `AdditionalPropertiesMode`, is not flattened: a
  consumer reads the model's own ([plan.Type](../emitters/plan/types.md)), so a conjunct closing its
  property set is the consumer's to weigh. A property marked `Flatten` is one member like any other,
  the hoisting of its fields being its wire's ([properties](./properties.md)). Layout order is no
  wire order: a `Positional` model's elements follow their `WireID`.
- *Addressing a member.* A `PropertyID` naming a model's member, an encoding key in
  `Content.Encoding` ([payloads](./payloads.md)) or a discriminator's `Property`, names the
  declaration the flattening of that model takes, the content's type for an encoding key, or of each
  variant declaring the part where that type is a union, or of each shape declaring it where that
  type, or a variant, is a model narrowing a union
  ([below](#the-shapes-of-a-model-narrowing-a-union)), so a consumer finds it on the member itself.
  The OpenAPI compiler keys a part through the flattening, and tags a discriminator by an own
  property, which the flattening takes. `passes.Validate` holds each only to a property the model
  exposes, or a shape of it holds, not yet to the one it takes, since a flattening per model it asks
  about grows quadratically down a deep hierarchy, which its cost tests refuse.
- *Cycles and cost.* Each model and alias scalar is read once, so a cyclic composition is read to
  its fixpoint, each model of a cycle holding the members of all of them, and nothing is cut short:
  the walk needs no step budget and no recursion. Each type a redaction is read through is read once
  too, so a `Base` chain many declarations name costs one reading, and one that cycles ends where it
  repeats. It costs the declarations it returns plus the models, entries, aliases and types it
  passes, so an `irfacts` index could answer no faster, and it stays a function of `ir`, where a
  compiler reads it too.
- *One member.* `ir.PropertyLookup` answers, for a root and a wire name, the declaration this
  flattening takes, by the same walk, reading each model's own declarations of the name rather than
  every member. A read costs the root's composition, and each model's properties once per reader,
  so a consumer asking several roots composing one wide model for one name each does not pay that
  width for each. Both take a declaration by one rule, so a change to which one is taken changes
  both.

Why the later conjunct wins: JSON Schema conjoins every `allOf` entry, so neither of two unrelated
declarations is wrong on the wire, and the later conjunct is where a spec writes the specialization.
On the golden spec (`cloudflare/api-schemas` `openapi.json` at `e2b8c60`, compiled at `efafa0d0`),
1,197 of the 3,866 composed models redeclare a wire name. Of the 1,811 overrides between
declarations whose models do not compose each other and whose types are different nodes, 1,788 are
made by a failure schema. They fall on 1,572 members, every one in a 4XX, 5XX or default response
that composes a success shape and, after it, the failure schema (`success: false`, `result: null`),
which an earlier-conjunct rule would type as the success. 774 members are required only through a
declaration they override, no `RequiredProperties` naming them, which a rule reading requiredness off the
declaration taken alone would make optional. Visibility is the declaration taken's because both
directions occur: of the 41 members whose declarations disagree on it, 28 take one that makes them
read-only, and 13 one that lifts the read-only an overridden declaration states, as a batch patch
body redeclares the `id` it must send, which a conjunction of the two would forbid writing.

Deprecation accumulates where visibility does not because no declaration can lift it: the IR has no
"not deprecated" to state, a declaration without `Deprecation` saying nothing of it, and JSON Schema
2020-12 (Validation §9.3) holds an instance location deprecated where any applicable `deprecated` is
true. The OpenAPI compiler's fold of a field redeclared across inline `allOf` branches keeps the
first deprecation any of them states, so taking the declaration's alone would make a field current
or not by whether its conjuncts were written inline or by `$ref`. On the golden spec
(`cloudflare/api-schemas` `openapi.json` at `86556f6f`, compiled at `0cd087ff6`) no member's taken
declaration lacks a deprecation an overridden one states, of 63,587 members across 18,017 models,
nor any of the 2,184 members of the shapes the models narrowing a union take, so the rule moves no
member there.

## Composition entries

Which `allOf` entry becomes `Base` and which a `Mixin` is the OpenAPI compiler's rule
[`allof-classification`](../compilers/openapi.md#allof-classification).

A `$ref` and the keywords written beside it are two conjuncts, as JSON Schema applies them
together: a `$ref` entry that also writes keywords beside the `$ref` is the reference, composed
straight to the target, and an inline entry of those keywords at the same pointer, writing no
reference of its own, as `allOf: [{$ref: T}, {K}]` writes them, and a `$ref` written beside the
composition's own keywords is one more such reference. Those keywords bind the composition, never
the shared node, and no node sits at the entry for its reference, so every `$ref` entry composes
the schema it names; where they decide an `allOf` no object satisfies, the node they build sits at
the position, as any inline principal's does ([below](#an-allof-no-object-satisfies)). An `allOf` of
one `$ref` saying nothing else is that reference, and a position needing a node of its own over it,
a component or one a `$ref` names, owns the `Model` over an object or the alias over anything else
([`allof-classification`](../compilers/openapi.md#allof-classification)). A node a use hoists is
hinted by its position, a function of the documents and the position alone, so an outside `$ref`
naming that pointer gives the same one, whichever lowering interns the node.

`Base` and `Mixins` name the referents a composition of objects composes: a `$ref` entry is one
only where the schema it lands on lowers to an object alone, null aside, or, where that schema's
`type` list holds an object, through the object variant its union holds, so no `Model` names a base
or a mixin known to be no object: one naming no schema, as a cycle of `$ref`s writing nothing else
does, composes as written, its reference kept. In JSON Schema any schema may be a conjunct: `allOf: [{$ref: Pet},
{$ref: Tags}]` is legal and, `Tags` being a list, admits no instance, so it composes `Pet` and keeps
the `$ref` to `Tags` verbatim under `openapi:$ref` with an info, as it keeps one to a `Scalar`, an
`Enum`, a union admitting another kind or the top type: no entry the source wrote is dropped,
against invariant 2. They are typed `TypeRef` rather than "reference to a `Model`" because a union
of objects ([below](#a-union-a-composition-names)) and the node a position owns over one are
referents too. What is *shaped* like `allOf` is the composition itself: one referent per
conjunct, resolved by reference. An `allOf` whose kinds are not an object alone has nothing to
compose, so short of the limits [below](#an-allof-no-object-satisfies) it is a use of one of its
conjuncts.

## An allOf no object satisfies

A `Model` says its value is an object, and `allOf: [{type: integer}, {type: integer, format: int32}]`
admits none, so it is no composition, nor is `allOf: [{$ref: AnyT}]` over a schema admitting every
kind, which admits strings a `Model` excludes. An `allOf` whose kinds are not an object alone, or
one of whose conjuncts states a value set, which is chosen before a composition as beside the
`allOf`, lowers to one use of the conjunct that decides it, short of the cases the OpenAPI
compiler's rule [`allof-refinement`](../compilers/openapi.md#allof-refinement) keeps composing: a
reference to its `$ref`, of several the one lying within more conjuncts, the node an inline entry
lowers to, a value set's or any other, sitting at the position's own pointer and holding the
bounds of the conjunction, and an alias only where the position writes what no carrier holds. A
read the compiler cuts short at a bound chooses nothing from what it let in: what the conjuncts
say decides, and the position is what their kinds name, never a `Model` unless those are an object
alone. Value sets sharing no member are the closed empty `Enum` of their one value type keeping
every set verbatim, and conjuncts whose kinds share none, value sets sharing no member that type
no `Enum` among them, the closed `Model` with no member a `false` schema lowers to, keeping each
conjunct verbatim, as the OpenAPI compiler's rule says; a `const` and an `enum` one schema writes
are two such sets. A union written beside the
`allOf` is one more conjunct, as one on an entry is, unless it shares no kind with the rest, when it
is kept beside what the rest lowers to.
At `cloudflare/api-schemas` @`319dc756` that is 517 of the 3,654 positions lowering an `allOf`, 408 of
them a single `$ref` entry.

Nothing here is the flattening the [design rules](./README.md#design-rules) leave to emitters. No
member of one node is copied into another, and no conjunct is lost: it is the reference the position
names, an annotation read where the same keyword beside the `allOf` is read, what the position
already says, or kept whole under its path, a `$ref` a value set narrows under `openapi:$ref`. An
`allOf` whose kinds are an object alone, stating no value set, composes as it always did, one sole `$ref` with nothing beside it a
decorator ([annotations](./annotations.md#decorators)) for emitters to collapse.

The designs this was weighed against:

- **A `Model` for emitters to collapse**, the decorator rule alone, which is how a wrapper around a
  non-object lowered until now, on the reasoning that collapsing one is a target's ergonomics
  (#255). That holds for a wrapper around an object, and a `Model` over a string is more than an
  inconvenience: every consumer reading `Kind`, the docs emitter and `passes` among them, is told an
  object the wire never carries. It also has nothing to collapse into where no `$ref` is written, as
  above, and a narrowed enum has no decorator form, since its value set is what the `$ref` does not
  say.
- **Rewriting the `Model` once the registry settles**: the keeping of unread keywords and each carrier have already
  read the position by then, as a node of its own.
- **An alias per entry**: `readOnly` and `default` bind a use, and an alias has no field that
  reaches a carrier.
- **The field merge over conjuncts**
  ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)): `items` and a
  component hold no `Property` to fold into, and a target's own docs would read as a conflict with
  the use's.
- **A schema synthesized from the conjuncts**: its `items` would hoist at pointers the source never
  wrote (invariant 3).
- **An alias for a narrowing**, as `{$ref: Op, enum: [set]}` lowered beside a 3.1 `$ref`: the field
  then kept its value set only under `Unmodeled`, where the position has a typed `Enum` to hold it.
- **The inline principal's node at the entry writing it**: its ID then follows the entry's index
  and the spelling, a component or `items` is an alias over it, the `$ref` it narrows is
  kept on another node, and a bound another conjunct writes is held by the alias or the carrier
  rather than the node, so a reader of a `Union` alone meets it in one spelling and not the other
  ([`allof-refinement`](../compilers/openapi.md#allof-refinement)).

## Composition beside a union

JSON Schema conjoins sibling keywords, so
`{allOf: […], oneOf: [{$ref: A}, {$ref: B}]}` is a composition *and* a union at once. A compiler
must never return early on the combinator and drop the composition. It distributes instead —
`S ∧ (X | Y)` is lowered as `(S ∧ X) | (S ∧ Y)`: the node is a `Union` whose every `Variant.Type`
is a `Model` carrying `S`'s own `Base`/`Mixins`/`Properties`/`required`/`AdditionalPropertiesMode`, with that
branch's referent conjoined by the same rule as an `allOf` entry (`Base` when the composition
named none, else a `Mixin`), and so only where the branch is an object
([above](#composition-entries)): a variant over a branch admitting another kind beside an object
names no `Base`, and the OpenAPI compiler keeps that branch verbatim on it, so where `S` is a map
and nothing else that variant is the map's `Map` ([containers](containers.md)), as such a `Model`
always is. The composition rides on every variant rather than being merged into one or dropped, so
no `allOf` entry is flattened. A property `S` declares appears on each variant under its single
source-derived `PropertyID`, since the source declares it once.

A branch admitting no object, nor a null `S` admits, conjoins with `S`, which admits objects alone,
to nothing, so it is no variant: a variant would be a type no value inhabits, which a consumer would
still have to declare and dispatch to. The OpenAPI compiler keeps such a branch on the `Union`,
which leaves `oneOf` and `anyOf` admitting what they did, and where no branch is left the node is
what `S` lowers to alone, the union kept beside it, whether `S` writes it beside its own keywords or
on an entry of its `allOf`, whose other entries are then the rest. A route the discriminator sitting
with
the union takes to such a branch keys nothing in the `Mapping`, which names variants, and the
compiler keeps what the source writes of it beside the branch: a document routing a tag to a type no
value inhabits is no less valid for it. Keeping the variant and reporting it was weighed: it leaves
a `Union` member every emitter must render for no payload.

What `S` says of the position rather than of its shape, its docs, deprecation, examples and what a
use binds, is said once, on the `Union` that sits there and the carriers using it, and a value
bound, which constrains both sides of the disjunction, on each variant whose kinds it bounds: a
property count on each variant, each admitting an object, and a string's bound on none, which `S`
beside `type: object` leaves no instance of. That holds whether `S` writes it beside the `allOf` or on an
inline entry of it, which conjoins the same way. Keeping such an entry whole on each variant
instead would let the source be rebuilt from any one variant, but it would copy one fact onto as
many nodes as there are variants, none of them where a reader of the position looks, and tell apart
two spellings that mean the same.

The variant models are anonymous and **synthesized**: no schema in the source occupies them, so
each takes an ID in a namespace of its own, derived from — but not equal to — the ID the branch
pointer would yield. Provenance still points at the branch, the nearest thing the source wrote.
Giving them the branch pointer's own ID would put two different types on one pointer: a `$ref` to
`…/oneOf/N` denotes the *branch schema*, and whichever of the two lowered first would take the
pointer from the other. That makes the IR depend on declaration order and can produce exactly the
`Union` the next paragraph forbids.

Distribution needs a referent per branch, because `Base`/`Mixins` conjoin by reference: a `$ref`
branch's target, which must resolve, or the node an inline branch lowers to at its own pointer,
which is no synthesized node and so takes that pointer's ID. A union that cannot supply a referent
for every branch is not distributed *at all* — never halfway, which would leave a `Union` whose
variants disagree about whether they carry `S` with nothing in the IR saying which. Those cases
degrade instead, enumerated by the OpenAPI compiler's rule
[`union-beside-structure`](../compilers/openapi.md#union-beside-structure).

Where `S` only restates what every branch already is, a `type: object` beside branches that are
all objects among it, the conjunction is the union itself, so the node is a `Union` of the
branches with nothing composed over them.

A discriminator written beside the union routes the variants, the composed ones included: a
mapping entry naming a branch's referent names the variant composed over it, and a route the
source implies by the referent's name, which the composed variant does not carry, is written into
the `Mapping`. Where a branch composes `S` in turn, a subtype of the hierarchy `S` is the base of,
the discriminator routes subtypes rather than variants, and a union of them would leave them no
base: `S` stays a `Model` holding the discriminator, and the OpenAPI compiler keeps the union
verbatim ([`union-beside-structure`](../compilers/openapi.md#union-beside-structure)).

Where a discriminator on an ancestor routes to `S`, the route names what `S` lowers to, which a
`Union` of composed variants would be no subtype of. `S` then stays the `Model` its composition
lowers to and composes the union by reference, as [below](#a-union-a-composition-names): its last
`Mixin` names a `Union` of the branches, each the node the branch lowers to alone. No schema
occupies that `Union`, so it is minted, at the keyword writing the union rather than the entry's
pointer, which keeps naming the entry's own node. The designs this was weighed against:

- **A mapping naming a `Union` of subtypes**, each variant a subtype of the ancestor: a schema
  composing `S` would have a `Union` for its `Base` and leave the hierarchy, and every emitter would
  route one tag to several subtypes.
- **Distributing and retargeting the route to every variant**: one tag would name several types,
  where a `Mapping` keys one.
- **Lowering an `allOf` entry writing the union at its own pointer** and naming that node: the
  entry would be a referent to every reader of the composition, its own keywords on the union rather
  than on `S`, while the same union written beside the `allOf` keeps them on `S`, two shapes for one
  conjunction.

## A union a composition names

A union of objects a composition names by reference, rather than writing it beside the `allOf` or on
one of its inline entries, composes as any other referent does ([composition
entries](#composition-entries)), and one a `oneOf` or `anyOf` writes admitting another kind is kept
as any conjunct that is no object is: the `Model` names it as its `Base` or a `Mixin`, declares what
the schema writes itself, and distributes nothing. So does a union written beside or on the `allOf`
of a subtype a discriminator routes to, through the `Union` minted for it
([above](#composition-beside-a-union)). `Stored: {allOf: [{$ref: Rule}, {properties: {id: …}}]}`,
`Rule` a union of `Block` and `Log`, is a `Model` whose `Base` is `Rule` and which declares `id`:
`Stored ∧ Rule`, as the source writes it. Each instance of `Stored` is an instance of one variant of
`Rule` carrying `id` beside that variant's members, so a discriminator on `Rule` says which by
routing the instance's tag to the variant it names, and no tag names `Stored`, which carries no
`DiscriminatorValue` ([discriminator](#discriminator)). Every emitter lowers the `Model` as the
union it narrows, at its refiner, one whose target has an intersection type included, since an
intersection loses values the union keeps ([inheritance](../emitters/refine/models.md#inheritance)),
whether or not the union routes by a tag: invariant 2 places a lowering to what a target can express
there. A `Model` the union lists, as `Shape: {oneOf: [Circle, Square]}` lists `Circle: {allOf:
[Shape, …]}`, narrows nothing, each of its instances being that variant.

Distributing it in the compiler instead, as a union written beside the `allOf` is distributed
[above](#composition-beside-a-union), would hand every consumer a node for each shape an instance
takes, and the tag a route to it. It was rejected on input the compiler must lower (spec
@`e411be7e`, morphic @`c74411086`):

- **It would repeat, and still leave the shape.** A variant a distribution composes names its
  branch's referent, which may itself be a union, and a schema composing a distributed one composes
  a union in turn: 15 of the golden spec's 48 models composing a union are composed variants, and
  `dlp_EntryWithSharedProfiles` composes `dlp_EntryWithUploadStatus`, which composes `dlp_Entry`.
  Each would distribute again, a schema the next reason keeps a `Model` would keep its union, and
  the compiler would hold a second copy of the refiner's mechanism.
- **A distant fact would decide it.** A schema a discriminator on one of its ancestors routes to
  stays a subtype of that ancestor (`ir.IsSubtype`), which no `Union` is: in
  `Cat: {allOf: [{$ref: Pet}, {$ref: Breeds}, …]}`, `Pet` routing `Cat` by its name, `Breeds` must
  stay a `Mixin`. Whether a schema distributed would turn on what another schema declares, as
  [`union-beside-structure`](../compilers/openapi.md#union-beside-structure) lets it for a union
  written beside the `allOf` or on one of its entries.
- **A shared union would be copied.** Each schema composing a union would carry its own copy of the
  union's variants and discriminator, the golden spec's most shared union ten times over, each
  composed variant a node minted per pair of schema and variant, and no node would say that the
  schema composes the union, as the source does.

## The shapes of a model narrowing a union

A model narrows a union where its composition reaches one at any distance, an entry naming it read
through alias scalars, that does not list the model, its variants read through alias scalars too,
since a model a union lists is that variant ([above](#a-union-a-composition-names)).
`ir.NarrowedShapes(types, id, limit)` returns that union and the shapes an instance takes, each the
model's flattening with a variant of the union in its place:

- *A variant in a union's place.* Wherever the walk meets the union, at every entry naming it, it
  reads the variant there instead, as that entry's target, read through alias scalars. So the
  variant's members are laid out, overridden, required, redacted and deprecated as any conjunct's
  are ([the flattening](#the-flattening)), and a variant composing its own union reads itself in its
  place there too. A variant naming no model is listed in `Unflattened` as the union's `Variants`
  write it. `Stored` above takes two shapes: over `Block`, `action` and `status` and then `id`, and
  over `Log`, `action` and then `id`.
- *Unions in turn.* Where the composition over a variant narrows a union in turn, as a variant that
  is a union, or composes one, makes it, that shape gives way to one for each of that union's
  variants, and `NarrowedShape.SelectedVariants` lists the variants read, outermost first. So no shape narrows
  a union, and the shapes follow each union's variants in source order, depth first. A union with no
  variant gives none.
- *What it does not distribute* (`Narrowing.Failure`): a composition narrowing two unions or
  more, the model's own or one over the variants a shape reads (`several`), whose shapes no one list
  of variants names; one no distribution ends (`unending`), where a variant read in a union's place
  composes the model in turn, so that a shape of the model holds the model, or a union reaches
  itself through the unions among its variants; and a union tagged by a key, an envelope or a tuple
  element (`not_values`), whose variants are not the values it admits ([tag
  modes](./unions.md#tag-modes)). Each leaves the shapes empty, `Union` naming the union where the
  model narrows one. A variant composing its own union, or a model the root composes rather than
  the root itself, is distributed as any other.
- *Cost.* It flattens the model once to find the union, then once for each shape and for each
  composition that narrows a union in turn. Each walk also reads the variant it takes in a union's
  place each time it meets the union, the chain once where that variant is a union read in turn, as
  it reads an alias chain, and the variants of each union it meets and reads none of, to tell
  whether that one lists the model. Nested unions multiply the shapes and each walk reads the
  whole composition again, so it counts every step of every walk, and one for each shape, against a
  limit its caller sets, and stops once they pass it, finishing the walk it is taking. The emitter
  plan sets `plan.MaxComposedSize`
  ([plan.Type](../emitters/plan/types.md#a-model-narrowing-a-union)).

It is a function of `ir`, beside the flattening it extends, and the one reading of these rules: the
emitter plan's `plan.Type.Composed` takes its shapes, and the docs, the example set, a mock and the
SDK targets read those. Two designs were weighed against it:

- **A walk taking the variants to read, each caller listing the shapes.** Every caller would then
  read the unions through alias scalars, tell a union listing the model from one it narrows, expand
  the unions in turn, end what no distribution ends and count what the walks read, each a copy
  that could disagree with the walk it calls.
- **A model per shape, built in a copy of the registry and flattened.** It costs a copy of the
  registry for each shape, gives the members owners that point into those copies rather than into
  the document, and counts nothing of what a shape reads. The tests hold the shapes to it.

On the golden spec (`cloudflare/api-schemas` `openapi.json` at `86556f6f`, compiled at
`0cd087ff6`), 49 models narrow a union: 23 beside a member of their own, in 158 shapes and at most
21 for one model, and 26 adding nothing to their union. None is undistributed, and
`rulesets_ResponseRule` spends the most, 1,220 steps.
