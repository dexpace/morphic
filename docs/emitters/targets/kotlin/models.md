# Models in Kotlin

## The model class and its builder

A model's properties are public `val`s, its constructor is private, and a nested `Builder` builds
it. `IamAccount` of [the first slice](operations.md#the-first-slice), its KDoc left out:

```kotlin
@Serializable
@JsonIgnoreUnknownKeys
class IamAccount private constructor(
    @SerialName("id") val id: String,
    @SerialName("name") val name: String,
    @SerialName("type") val type: IamAccountType,
    @EncodeDefault(NEVER) @SerialName("created_on") @Serializable(with = OffsetDateTimeCodec::class)
    val createdOn: OffsetDateTime? = null,
    …
) {
    class Builder(var id: String, var name: String, var type: IamAccountType) {
        var createdOn: OffsetDateTime? = null
        …
        fun build(): IamAccount
    }

    fun copy(change: IamAccount.Builder.() -> Unit): IamAccount
    // equals, hashCode, toString
    companion object {
        operator fun invoke(id: String, name: String, type: IamAccountType,
                            build: IamAccount.Builder.() -> Unit = {}): IamAccount
    }
}
```

A caller writes `IamAccount("a1", "Ada", IamAccountType.STANDARD) { createdOn = now }`, and
`account.copy { name = "Grace" }` for a changed one.

- **Required properties are the builder's constructor parameters, in the byte order of their wire
  names**, and each has a `var` too, so `copy` can change one. Optional ones are `var`s alone. So a
  property the spec adds is a new `var`, and an added required one changes the constructor, as it
  changes the API. Each builder carries the runtime's `@DslMarker` annotation, so a block nested in
  another sets no property of the outer one's builder by its bare name, where without it
  `Labels("n") { note = … }` inside an account's block set the account's `note`.

  A name inside a block is the builder's before it is the caller's own class's. So where the spec
  adds a property `zone`, a block reading a caller's own member `zone` reads the builder's once it
  is recompiled, and one nested in another's, the outer builder gaining `zone`, stops compiling and
  names the remedy, where without the marker it compiled and sent the outer's null (kotlinc 2.1.21
  and 2.4.0). The package's documentation gives the form that never moves, `this@Service.zone`. The
  change is additive all the same, as the surface's rule for a member added is: a program compiled
  before it runs on. A block taking the builder as `it` was weighed, and was refused: each line of
  every caller's would carry the prefix, for a collision a qualified name settles.

  The document's order was refused. JSON gives an object's members none, and two required strings a
  revision lists the other way round swap at every call: built from `U("a1", "Ada")`, a compiled
  caller got the ID `Ada` from the reordered SDK, a recompiled one did too, and nothing was
  reported. In a year of month-end revisions of the golden spec one schema's required members
  changed order, and of the 5,876 schemas under its `components.schemas` that declare `properties`,
  all but 3 list them by name already (spec @490dda2e).
- **No model is a `data class`.** The constructor and `copy` of one change signature with every
  property it gains, and a program compiled against the last generation then fails. Measured with
  Kotlin 2.4.0, one property added to a data class failed its compiled caller at the constructor and
  at `copy` (`NoSuchMethodError`), where the same caller of a builder, and of `copy` taking a block,
  ran on.
- **`equals`, `hashCode` and `toString` are generated.** The first two read each member through its
  type's own `equals` and `hashCode`, a `Double` among them, since `==` calls `0.0` and `-0.0` equal
  while their hashes differ. `toString` appends to one `StringBuilder`, since kotlinc 2.4.0 compiles
  a template of fewer than 200 parts to a call whose frames grow with them: nested, a model of 199
  members so written overflowed Java 11's default stack at 24 levels, and appended printed 64 on 256
  KB. It shows a member the model redacts as `[REDACTED]`, each element of a list and each value of
  a map whose type is sensitive so, and the whole value where the model's own type is
  ([redaction](../../refine/redaction.md#a-redacted-value)). A member of type `Nothing?`, as the 258
  of the golden spec typed by an enum of no member are (spec @490dda2e), is compared by neither,
  since kotlinc warns of a condition that is always true, and printed as the text `null`, since
  `append` of one is ambiguous to it.
- **`build` copies each list and map it is given**, at every level, into one that refuses a change,
  and an `any` member's `JsonElement`. So a built model holds no collection its caller can change:
  its hash is fixed, and it cannot hold itself. The walk remembers each element it has copied and
  reuses the copy, adding up what it holds, so one holding a child twice at each of 60 levels was
  copied in 0.5 ms, where a walk copying each use ran out of a 1 GB heap at 24. It ends at
  `MaxDepth`: an element past it, as one holding itself is, is kept as given and
  [recorded](#nesting) as past the limit. Every class generated or of the runtime's that takes a
  list, a map or a `JsonElement` copies it so, a union's wrapper, `Optional.Of`, a positional type
  and a nil-base scalar among them. A model keeping the caller's list changed its hash when the list
  grew, and was no longer found in the set that held it (Kotlin 2.4.0). A decoded value's
  collections are the decoder's own, which nothing else holds, and are not copied again. Kotlin's
  types give no way to change one, while a cast does, and so does Java, where a list is an
  `ArrayList` a caller can add to, whose hash then moves and whose value can hold itself. T-63 holds
  it.

An operation's [request type](operations.md#the-request-type) is built the same way, its body placed
as an input named `body` and two inputs of one wire name by their locations' names.

## Optionality

| State | Declared as | Written | Read |
|---|---|---|---|
| required, non-null | `T` | always | a missing or null member is refused, but for a null of an open union, which its `Unknown` holds |
| required, nullable | `T?` | `null` where null | a missing member is refused |
| optional, non-null | `T? = null` | left out where null | a missing or null member is null |
| optional, nullable | `Optional<T?> = Optional.Absent` | left out where absent, `null` where it holds null | all three told apart |

A property of the top type counts as nullable whatever its reference says ([the shared
rule](../../refine/models.md#optionality--nullability--presence-inv8)), so an optional `any` is an
`Optional<JsonElement?>`: as a `JsonElement?` it read `null` as absent and left it out when sent
back (kotlinx-serialization 1.6.2).

`Optional`'s codec has the nullable form of its element's descriptor, without which a caller's `Json
{ coerceInputValues = true }` read a `null` as `Absent`. It is the runtime's sealed interface of
two: `Absent`, and `Of(value)`, whose `toString` is its class's name alone, since it cannot tell
whether the member it was read from is redacted. A caller writes `note = Optional.Of(null)` to send
`null`, and leaves `note` unset to send nothing. Its codec refuses `Absent`, which JSON has no form
for, so a caller's own `@Serializable` class holding one marks the property `@EncodeDefault(NEVER)`.
The other three states need no wrapper, since a nullable type tells two values apart ([the shared
rule](../../refine/models.md#optionality--nullability--presence-inv8)). The cost is that a `null`
sent for a member whose schema admits none reads as absent, which the member's documentation says.

A body with a refused member is one that [does not
decode](../../plan/responses.md#a-body-that-does-not-decode). So a required member that a revision
makes optional breaks a deployed SDK the first time a server leaves it out. It breaks callers of the
next generation too: the property's type gains a `?`, and where it was a number or a `Boolean`,
which the JVM then boxes, its binary signature changes as well.

## Visibility shapes

Each [shape](../../plan/types.md#the-declaration-a-shape-takes) of a model is a class of its own,
holding the members the shape does. `PUT /accounts/{account_id}` takes an
`IamComponentsSchemasAccountCreateUpdate`, which has no `type`, `created_on` or `legacy_flags`, the
members only a response carries, so a request cannot send one.

### A shape that is an alias

A shape whose projection coincides with the read one is a `typealias` of the type's class, in that
class's file: `typealias IamAccountSettingsCreateUpdate = IamAccountSettings`. Kotlin reaches a
companion through an alias, and a companion holds each factory: a model's `invoke`, and for a union
one function for each variant bar the fallback, `Payment.card(value)`. So a caller names each type
by its alias, and one in another module doing so compiled unchanged once the aliases were classes of
their own (Kotlin 2.4.0). An alias does not reach a nested class (`unresolved reference 'Builder'`),
so a caller naming a builder, or a variant's wrapper in a `when`, writes `User.Builder` and changes
that line then. A binary built before fails against the SDK after (`NoSuchMethodError`), as with any
changed signature.

An alias gives its file a class of kotlinc's on the JVM, `UserKt` for `User.kt`. No spec name meets
one, since a unit reserves every name ending in `Kt` ([naming](naming.md#reserved-names)). T-60
holds this section.

## Unknown members

Unknown members follow [the shared rule](../../refine/models.md#unknown-members). Each model that is
not `plan.Type.Closed` carries `@JsonIgnoreUnknownKeys`, which by default is every model, and the
SDK's `Json` keeps its strict default. So a model reads the same under a caller's strict `Json`, and
under `OpenModels` off a closed model nested in an open one stays strict and the reverse stays open.
A caller's `Json` set to ignore unknown keys reads past them in every model, a closed one too, since
kotlinx gives a class no way to refuse what that setting admits.

A model with a catch-all (`AdditionalProperties`) carries no annotation, which would drop the
undeclared members before its serializer saw them. Its serializer reads the object whole through
`JsonDecoder.decodeJsonElement` and folds them into the map, the property `additionalProperties`. An
entry a caller puts there under a declared member's name is a coded encode error, as json/v2 refuses
it on Go (`duplicate object member name`), and never written over the member. Where the catch-all's
`Key` is set, it reads each name through the key's text serializer ([types](types.md#integers)),
refuses two that read as one key, and writes each key's text back: with a `Long` key, `{"1": …,
"2.0": …}` read as 1 and 2, which were written `{"1": …, "2": …}`, and `{"1": …, "1e0": …}` was
refused (Kotlin 2.4.0).

## Recursive references

Kotlin holds every class by reference, so a cycle through one asks nothing of the target. What a
list or a map whose cycle holds nothing else declares is open (#2675).

## Nesting

kotlinx decodes by recursion and bounds none of it, so a body nested deeply enough overflows the
stack, and how deep is enough depends on the thread the caller chose. The runtime therefore scans
each JSON text before it decodes it, a response's body, an error's and a stream's frame, counting
the objects and arrays open outside a string and the values, and refuses one nested past `MaxDepth`
or holding more than `MaxValues` as [a body that does not
decode](../../refine/models.md#how-deep-a-value-nests). The depth scan keeps no state but the count,
and took 1.2 ms on a 1.2 MB text, where decoding a 173 KB body of models took 0.95 ms.

A model nested through a member decoded 2,000 levels deep and overflowed at 3,000 on the JVM's 2 MB
default stack here, and decoded 100 and overflowed at 200 on a 256 KB one. Nested through a list of
itself, two levels a model, it overflowed at 128 levels on 256 KB, where 64 decoded, printed,
hashed, compared and encoded (Kotlin 2.4.0, kotlinx-serialization-json 1.11.0, JVM 25,
darwin/arm64). A model of 200 members costs more of a stack at each level: nested 64 deep it
overflowed on 256 KB in a JVM just started, and decoded, printed, hashed and encoded on 512 KB, as a
union whose variant is a union did (kotlinx-serialization-json 1.8.1, Java 11, 17 and 21).

**The runtime decodes a text nested past 16 levels, and encodes a value so nested, on a thread it
starts**, with a stack of 16 KB for each level and 256 KB more, and waits for it. An overflow on the
JVM is a `StackOverflowError`, and catching it is not enough: one that lands while a class is being
initialized leaves that class unusable for the life of the process (`NoClassDefFoundError`), and the
deepest value of a body is where the classes of its leaves first load. Caught on a caller's 256 KB
stack, a list of itself nested 62 to 66 deep over a number left every later number undecodable, and
with kotlinx's own classes loaded first, one over a model left that model so. Of 2,000 such bodies
64 deep, up to 348 overflowed on that stack and none on the runtime's, at 0.15 ms more a body (Java
11, 17 and 21). The runtime still catches an overflow, and reports it as a body that does not decode
or as the encode's error. So the target holds to every `MaxDepth` of the range.

Two other bounds lost. A count kept in the serializers has nowhere to live: the plugin generates a
model's, and a `Decoder` carries no state of the SDK's. Reading a `JsonElement` first bounds nothing
by itself: `parseToJsonElement` read 100,000 levels, and `decodeFromJsonElement` overflowed between
1,500 and 2,000 on the default stack. A text a caller hands their own `Json` is not scanned: the
call and the text are theirs.

A value a caller builds can nest past the limit too, or hold one child many times over. `equals`,
`hashCode` and `toString` take no argument to count in, so what bounds them is recorded in the
value. Each model, union wrapper, inclusive union's class, positional class, `Optional` and nil-base
scalar records two numbers when it is constructed, each marked `@InternalSdkApi` and
`@kotlinx.serialization.Transient`, and its getter `@JvmSynthetic` ([the
runtime](overview.md#what-a-caller-reaches-of-the-runtime)): `jsonDepth`, how deep its JSON form
nests, one more than its deepest member's, a wrapper adding one where its union writes an object
around the variant, an enveloped or a key-tagged one, and none otherwise, as an inclusive union's
class adds none; and `jsonValues`, how many values that form holds, the sum of its members' and one
for itself, a wrapper's being the object it writes, a tag it writes as a member's value and the
variant does not hold, or none, and an inclusive union's class, an `Optional` and a nil-base scalar
none, held at the greatest `Int` once past it. A union's interface declares each as a function,
`@InternalSdkApi fun jsonDepth(): Int`, since the ABI dump's filter does not see a marker on an
interface's property. The records hold because a built value never changes. Without the second
annotation the plugin takes each for a member: a caller's `Json { encodeDefaults = true }` wrote
both, a body holding one set it, and a member the API names `jsonDepth` did not compile ("duplicate
serial name"). Nothing recurses into a value past either limit:

- the client refuses to encode it, with an error and nothing sent;
- `toString` shows its class, its depth and its count alone;
- `equals` compares the two numbers first, and holds such a value equal only to itself;
- `hashCode` is then its depth;
- `validate()` reports it as nested past the limit.

A value sharing each child at 22 levels, 16,777,214 values, printed, hashed, compared and was found
in a set in 0.9 s, and one at 30 levels answered all four in 68 µs (Kotlin 2.4.0, JVM 25). A count
kept in a thread-local as each method recurses would bound them too, at two reads of it for every
nested value hashed. On the JVM a `MaxDepth` raised past what a thread's stack takes still leaves a
value within it the `StackOverflowError` any deep structure meets there, which its caller can catch.

## Validation

`validate()` is for a caller to run, and the SDK never calls it ([when a check
runs](../../refine/constraints.md#check-timing)): `account.validate()` before a call that a bound
would fail, or a request's. It returns a `List<ValidationFailure>`, empty for a value that passes,
the first 1,000 and then one naming the check `maxFailures` where it found more: keeping all of a
value whose 8,388,606 checks failed held 1.2 GB. Each names the member and the check, and its
`nesting` is true for a value past either limit of [nesting](#nesting) and false for any other, so a
caller tells the two apart by no message. It returns them and throws nothing, so checking a value
costs no exception and a caller reads every failure at once. T-63 and T-80 hold it.
