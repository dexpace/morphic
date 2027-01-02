# Models

## Visibility projections → N wire shapes

`ProjectVisibilityShapes` consumes the precomputed `ProjectedShape` list and emits the concrete
create/read/update/patch declarations the target needs — Speakeasy's "public type vs wire
(de)serialize shape" split made explicit — for every type a shape reaches, so a union or a container
holding a projected model is projected with it, as a model holding one is
([plan.Type](../plan/types.md#a-shape-reaches-what-it-holds)). `None` properties
are excluded from every projection; a patch shape makes properties optional, and a `PATCH` body's is
one only where its binding or its media type says so
([plan.Type](../plan/types.md#what-a-patch-relaxes)). A model used as both input and output
(`Facts.Usage` = Input|Output, `InputOnly` distinct identity for GraphQL inputs) may emit two
shapes. Each shape's declaration takes the name the plan gives it, `ProjectedShape.NameSuffix` after the
type's own: `User` for the read shape, and `UserCreate`, `UserCreateUpdate`, `UserUpdate` or
`UserUpdatePatch` for any other, an alias of `User` where `ProjectedShape.IsReadAlias` says the shape projects
what a read does ([plan.Type](../plan/types.md#the-declaration-a-shape-takes)). Shapes sharing a
name share the declaration, and no target names or merges them otherwise, since the docs and a mock
name the same declarations from the same plan.

## Optionality × Nullability × Presence (INV8)

`LowerOptionality` renders the four states — `Property.Required` (wire presence) ⊥
`TypeRef.Nullable` (admits null) — plus protobuf `Property.Presence` (implicit/explicit/required) as
a *third* axis that is not nullability (protobuf has no null). A model's member is present where
`plan.Type.RequiredProperties` lists it ([plan.Type](../plan/types.md)), which counts every
declaration of it and every `ir.Model.RequiredProperties`, not only the `Property.Required` of the
declaration the flattening takes. Each target's forms are its own
([Go](../targets/go/models.md#optionality),
[TypeScript](../targets/typescript/models.md#optionality),
[Kotlin](../targets/kotlin/models.md#optionality)), by one rule: **a target wraps a value only where
its own types cannot tell the states apart**. Three of the four states have at most two values to
tell apart, and each first target's language does that itself; only an optional member that also
admits null has three.

| State | Go | TypeScript | Kotlin/JVM |
|---|---|---|---|
| required, non-null | `T` | `name: T` | `T` |
| required, nullable | `*T`, nil being null | `name: T \| null` | `T?` |
| optional, non-null | `*T`, or a list or map itself, nil being absent; `Opt[T]` where `T` may call a set value zero | `name?: T` | `T?`, null being absent |
| optional, nullable | `OptNil[T]` | `name?: T \| null` | `Optional<T?>` |

**A reference to the top type is nullable whatever its bit**, since `any` admits null ([a chain
ending there](../../ir/scalars.md#aliases)): read by the bit alone, an optional `any` holding `null`
read as absent on Go and on Kotlin, and was not sent back. `LowerOptionality` counts it so.

A wrapper on the middle two costs a caller an unwrapping at each read and buys one thing: refusing a
`null` a server sends for a member whose schema admits none. Without one, Go and Kotlin read it as
absent, and TypeScript, whose types are erased, hands it on as it came. Each target's documentation
says which.

`ClientOptional` relaxes the client-side type even when `Required=true`; `DefaultAdded` may be
suppressed for back-compat. Where a target's representation would force a *deliberate* collapse of
two states, a `Diagnostic` is emitted — never a conflation that reports nothing
([T-3](../testing/mandatory-tests.md)).

A nullable reference whose `TypeRef.Inferred` names a heuristic renders as nullable like any
other: the compiler's policy already chose to read null in, and the marker is there so that choice
stays auditable (INV6). A configuration that wants only what the source declares reads
`Nullable && Inferred == ""` instead, which is the declared bit
([type-graph](../../ir/type-graph.md#type-references)).

A node whose own `Provenance.Inferred` names the heuristic that chose its kind, as a model, map,
list, tuple or union the OpenAPI compiler reads off keywords typing a member, an element or a value
beside no `type`, or a model composing conjuncts none of which declares its kind, names
`kind-inference`, renders as the node it is, with nothing to act on: the policy already chose the
kind, and the marker passes to the target AST so that choice stays auditable (INV6,
[provenance](../../ir/provenance.md)).

A merge-patch body (`application/merge-patch+json`) is where all three states of an optional
nullable member change the request: absent leaves the member as it is, `null` removes it (RFC 7396
§2) and a value sets it. Every target sends them through its three-state form (`Optional<T?>` on
Kotlin, `OptNil[T]` on Go, an optional member that also admits null in TypeScript), never through a
nullable alone. A member whose reference admits no null is optional only, left out where it is not
set, so a caller cannot send `null` for it: the schema admits none there ([what a patch
relaxes](../plan/types.md#what-a-patch-relaxes)). A map's or a catch-all's value that admits null
takes no wrapper, an entry being in the map or not, and sends `null` as the value's own nullable
form: a `map[string]*T`, a catch-all of one beside a declared member and a `Map<String, T?>` each
wrote an entry as `"A":null` and read it back (Go 1.27.5, kotlinx-serialization-json 1.11.0). T-59
holds it.

## Inheritance

Go has only embedding. Kotlin's single class inheritance cannot hold several `Mixins`, and extending
a base would make it an open class the SDK must keep compatible for every subclass. So on every
first target a model's `Base` and `Mixins` are flattened into it (`plan.Type.FlattenedProperties`),
which holds the members its `Implements` declare as well, since a type conforming to an interface
carries them. Subtyping survives as interfaces: `Implements` becomes an interface, and a
discriminated or abstract base a sealed interface of its subtypes, which Go holds in a struct ([Go
unions](../targets/go/unions.md)), and in TypeScript a union of them ([a polymorphic
base](../targets/typescript/unions.md#a-polymorphic-base)).

A union in `plan.Type.Unflattened`, an entry along the model's composition, or one an alias scalar
there names ([plan.Type](../plan/types.md#a-model-narrowing-a-union)), has no members to flatten in:
each instance of the model is an instance of one of the union's variants, with the rest of the
composition beside it ([models](../../ir/models.md#a-union-a-composition-names)). So Go and Kotlin
lower the model as the union it narrows, distributing the composition over the union's variants as
[models](../../ir/models.md#composition-beside-a-union) distributes a union written beside one: a
variant for each entry of `plan.Type.Composed`, the model with that variant's type in the union's
place, flattened as the entry says and lowered as any model is, and entries whose `SelectedVariants`
starts with the same variants nested as a union of them, as the composition over those variants
narrows a union in turn ([plan.Type](../plan/types.md#a-model-narrowing-a-union)). A model the union
lists as a variant, as `Shape: {oneOf: [Circle, Square]}` lists `Circle: {allOf: [Shape, …]}`,
narrows nothing: each of its instances is that variant, so the union adds no member to it and it
lowers as a model, one the union's sum holds. TypeScript, which has intersection types, writes the
composition as it is instead and reads no `Composed` ([a model narrowing a
union](../targets/typescript/unions.md#a-model-narrowing-a-union)); the plan computes the entries
because the docs and the example set read the same shapes ([plan or
refine](../plan/plan-or-refine.md)). `LowerModels` declares the variants before the steps projecting
shapes and lowering unions and discriminators reach them ([steps](steps.md)).

The model takes the union's wire shape, a discriminator on the union routing each tag, and its
default, to the variant composed over the one it names. A tag naming a variant whose entry the plan
leaves out, since no value takes it ([plan.Type](../plan/types.md#a-model-narrowing-a-union)),
routes to no variant, and a default naming one is no default, so a value carrying such a tag takes
the order [unions](unions.md#a-value-no-variant-recognizes) gives one no variant recognizes. A model
left one entry is still that union, of one variant. Each variant composed here takes its entry's
`Shapes`, the model's, each holding what its flattening shows there, as a model's `ProjectedShape`
does ([ProjectedShape](../plan/types.md#projectedshape--visibility-projection)); a shape reaching
the model reaches the union ([a shape reaches what it
holds](../plan/types.md#a-shape-reaches-what-it-holds)), so what the variants hold is projected with
them, and a variant's `readOnly` member is in no create or patch shape of the model's. In each shape
the model is inclusive and strict where the union is, since two variants the union keeps apart stay
apart once composed, and it is open as `plan.Type.AllowsUnknown` says of the model
([policy](../plan/policy.md#a-union-keeps-a-variant-it-does-not-know)). Every path to a variant
composed here passes through the model, which a target declares as a union, so it breaks a cycle
through the variant as a union does ([recursive references](#recursive-references)). Such a variant
has no `TypeID`, unlike one the compiler composes, nor has a union nesting the entries whose
`SelectedVariants` starts alike, so its target keys a variant by the model's and those its entry's
`SelectedVariants` lists, and such a union by the model's and those the shared start of its entries'
`SelectedVariants` lists, which name each from one generation to the next
([naming](naming.md#collisions-and-the-names-a-generation-shipped)), and each goes to the model's
output unit ([output units](output-units.md)).

A model adding nothing to its union is that union, which each target's lowering table aliases
([Go](../targets/go/lowering.md), [TypeScript](../targets/typescript/lowering.md),
[Kotlin](../targets/kotlin/lowering.md)). On Go and Kotlin, any other model whose `Composed` the
plan leaves empty, for a reason [plan.Type](../plan/types.md#a-model-narrowing-a-union) lists, is a
diagnosed degrade, where TypeScript's intersection serves all but one of them ([a model narrowing a
union](../targets/typescript/unions.md#a-model-narrowing-a-union)): one narrowing two unions, one no
distribution ends, one over a union whose variants are not the object values it admits, and one
whose entries would pass the plan's limit. T-46 holds the rule.

## Unknown members

A response that gains a member must not break every SDK already deployed on it, for the reason a
union and an enum are open ([plan
policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list)). So under
`plan.Policy.OpenModels`, on by default, a target drops a member a model does not declare wherever
it decodes one, a closed model's among them, and reads the rest. A closed model still sends only
what it declares, which its declaration gives it with no check, and a mock still refuses a request
holding anything else ([docs and mocks](../docs-and-mock.md)). A member a catch-all types is
declared by it, and is kept there. Where the catch-all has `Patterns`, which pattern's type a member
takes turns on its name, so Go and Kotlin type every value of it as the top type, and TypeScript as
any of the types together.

With the policy off, `plan.Type.Closed` marks each closed model, and a target refuses a member it
does not list. `Closed` then decides for its own model alone, whatever decodes around it: a closed
model nested in an open one stays strict, and an open one nested in a closed one stays open, under a
strict caller too. Each target says how ([Go](../targets/go/models.md#the-methods-a-model-has),
[TypeScript](../targets/typescript/models.md#unknown-members),
[Kotlin](../targets/kotlin/models.md#unknown-members)).

**An open model declaring nothing is a map.** `type: object` alone says its value is an object and
no more, so dropping what it does not declare would leave a caller nothing to read and no way to
send one. So a model the IR leaves open, with no member declared once flattened, no catch-all and no
union along its composition, that is no polymorphic base, declares no type: each use is a map of
strings to the top type, as it is with `additionalProperties: true` beside it, and keeps every
member. A model that composes one decides for itself, by what it holds once flattened. Names the
model requires and declares nowhere (`plan.Type.UndeclaredRequired`) make it no less a map, and are
documented at each use, as its description, its deprecation and its examples are
([deprecations](deprecation.md)). On the golden spec 1,171 models state nothing else, the `filter`
of a vector query among them (spec @490dda2e). A document that gives one its first member changes
the type of each use, which the surface reports as the break it is. T-81 holds this section.

## How deep a value nests

A server decides how deeply a value nests wherever a type can hold itself and wherever a position is
typed `any`, and a decoder that recurses spends stack on every level. So every target reads a JSON
text to a stated depth and no further, a level being one object or array inside another, and a text
nested past it is a body that does not decode
([responses](../plan/responses.md#a-body-that-does-not-decode)): the caller gets the status, the
bytes and a decode error, never a crash. The depth is runtime policy's `Nesting.MaxDepth`, 64 unless
a configuration sets another ([runtime
policy](../contract/runtime-policy.md#how-deep-a-value-nests)), and it is one depth on every target:
each refuses a body nested 65 levels. Leaving each runtime its own limit, json/v2's 10,000 levels on
Go and whatever its thread's stack takes on Kotlin, was the alternative: a body would decode on one
target and not on the other, with no setting to move either.

On the golden spec (spec @bc6fad24, morphic @fa253fe19) the deepest value of a type that neither
recurs nor reaches an `any` nests 13 levels, a model, a list and a map each one, and 50 of its
41,149 types can hold a value of their own shape, which a server may nest as deep as it likes. What
calls for a higher limit is a position that hands back a caller's own JSON as it was stored, whose
depth is that caller's.

The limit bounds what an SDK does with a value it decoded too, since encoding, printing, hashing,
comparing and validating a value recurse as deep as it nests. A value a caller builds can nest
deeper, and on some targets hold itself, and no target answers one with a crash its caller cannot
recover from, but where Go's `fmt` prints a value holding itself and asks it no method
([Go](../targets/go/models.md#nesting)). Each says what its encoder, its printed forms, its hash,
its comparison and its validation do with it ([Go](../targets/go/models.md#nesting),
[TypeScript](../targets/typescript/models.md#nesting),
[Kotlin](../targets/kotlin/models.md#nesting)).

Depth does not bound work. A value that holds one child twice at each of 60 levels is 60 objects in
memory and 2^60 values as JSON, and it nests within the limit, so encoding, printing, hashing,
comparing or validating it would not end. So `Nesting.MaxValues`, 16,777,216 unless a configuration
sets another, bounds the values of one JSON text, each object, array, string, number and literal
counting one and a member's name none. A text holding more is refused as one nested too deep is,
read or written, and no target visits more values than that, or more levels than `MaxDepth`, to
print, hash, compare or validate one, each saying what its caller then sees. What validation reports
for a value past either limit carries a declared kind no constraint's failure has, so a caller tells
the two apart without reading a message. Such a value fails validation whatever else it reports, one
held in a set field of an inclusive union beside a field that passes too, since what checks a value
descends into every set field with one count, and on Kotlin a model, a union, its wrapper and a
positional type each record their depth and count. A position
several set fields of an inclusive union hold is counted once for each, so a union holding itself
through two fields set together would double the count at each level its text adds, which no value
of the golden spec can: its one inclusive union with two fields leading back to it is a JSON value's
object and array, never set together (spec @bc6fad24, morphic @fa253fe19). Validation keeps the
first 1,000 failures it finds, past the 151 checks a value of the golden spec's most constrained
type reaching no cycle carries with one entry in each list and map and one variant of each union,
and its report says when it found more, so what it holds is bounded as its walk is. A cap on the
printed form alone was the alternative, and leaves the encoder and a generated comparison unbounded.
T-63 holds this section.

## Recursive references

`Facts.Recursive` says whether a value of a type can hold, at any depth, a value of its own shape,
and `Facts.TypeSCC` which types share that cycle ([derived-facts](../../ir/derived-facts.md)); the
engine derives both once per document ([who computes the
plan](../contract/emitter.md#who-computes-the-plan)). What a target must do about a cycle is its
own, since what breaks one is a property of its type system ([plan or
refine](../plan/plan-or-refine.md)). Each says what it does
([Go](../targets/go/models.md#recursive-references),
[TypeScript](../targets/typescript/models.md#recursive-references),
[Kotlin](../targets/kotlin/models.md#recursive-references)). A cycle a target must break lies within
one of `Facts.TypeSCC`'s components, and a shared refine helper finds the cycles a target's
by-value references close within each. T-20 holds the rule.
