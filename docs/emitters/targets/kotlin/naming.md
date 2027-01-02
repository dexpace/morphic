# Naming in Kotlin

## Reserved names

What each [scope](../../refine/reserved-names.md) reserves in Kotlin.

**The units**, which exist under a split or a partition ([output units](overview.md#output-units)):

- `buildSrc`, which Gradle refuses as a project's name wherever its directory is;
- `bom`, whose module would publish over the platform ([one version](overview.md#one-version)), and
  on Multiplatform the suffix of each of its artifacts, `jvm` among them;
- the root project's name, since Gradle tells two projects apart by group and name alone and
  resolves the root's dependency on such a module to the root itself ("Circular dependency between
  the following tasks"). So a root project the options name `shared` or `runtime`, a module the
  target names and never renames, is an options error;
- the names Windows keeps for its devices, `con`, `prn`, `aux`, `nul`, and `com` or `lpt` with a
  digit, in any letter case, which cannot name a directory there.

**A unit**, what the target declares there and what a top-level declaration cannot take:

- `Client`, each sub-client and `Receiver` ([operations the API
  sends](operations.md#operations-the-api-sends)), in the unit holding it.
- In every unit, what the runtime's templates declare, though [the runtime's
  unit](../../refine/output-units.md#the-runtimes-unit) holds no spec name: `ApiFailure`,
  `SdkException`, `RefusedException`, `ApiException` and the exceptions under it
  ([failures](errors.md)), `Fault`, `ErrorClass`, `FailureClass`, `Headers`, `Event`,
  `OtherResponse`, `OtherResponseException`, `Response`, `EnvelopedResponse`, `BinaryResponse`,
  `BodySource`, `FilePart`, `Pager`, `Optional`, `Bytes`, `Duration`, `Backoff`, `Authenticator`,
  `Transport`, `JdkTransport`, `KtorTransport` on Multiplatform, `TransportRequest`,
  `TransportResponse`, `TransportException`, `TimeoutException`, `DecodeException`,
  `InboundException`, `LibraryCause`, `ValidationFailure`, `InboundRequest`, `InboundCheck`,
  `OutboundResponse`, and the opt-in annotations `AlphaApi`, `BetaApi` and `InternalSdkApi` among
  them. No generated file needs these reserved, since one naming both imports one under a name of
  its own ([imports](#imports)). A caller's file does: importing a unit and the runtime's with `*`,
  it found a class both declared ambiguous where it named it ("overload resolution ambiguity between
  candidates"), so a spec class named `Response` would cost each such caller an explicit import.
- Each class Kotlin's default imports give a file on the JVM, `List`, `Result`, `Error` and `System`
  among them, a table of the options version read from the Kotlin release and the JDK it is measured
  on. A top-level declaration shadows a default import for its whole package: with a model `List`
  there, `List<String>` failed ("No type arguments expected for 'class List : Any'"). A caller's
  file importing the unit with `*` loses it too: a unit declaring `Error(message: String)` made
  `println(Error("boom"))` print the unit's class where it had printed `java.lang.Error: boom`, so a
  type a later revision adds would break a caller that compiled, or change what it does. None of the
  golden spec's 5,189 named models, unions and enums is named for one (spec @5b7e5e40, morphic
  @dafb5a08, Kotlin 2.4.0, Java 21).
- Each Windows device name above, in any letter case, as the JVM writes a top-level class to a file
  of its name, `Aux.class`.
- Every name ending in `Kt` by the path fold, the form of the class kotlinc compiles a file's
  top-level functions, properties and aliases into, `TimestampKt` for `Timestamp.kt`. A class
  `TimestampKt` beside an alias in `Timestamp.kt` failed the build ("duplicate JVM class name"). The
  escape and a numeric suffix leave the form, while reserving only the classes the files have would
  grow with the spec, and adding a `Timestamp` would then move a shipped `TimestampKt`.

**A client** and each sub-client, a nested group's named by both groups' words,
`AccountsMembersClient`, and a property of its parent's: `core`, which its template binds,
`withOptions`, and `equals`, `hashCode` and `toString`, which a method of that name cannot declare
("hides member of supertype 'Any' and needs an 'override' modifier").

**A union's variants**: beside `Unknown`, each class kotlinc or the serialization plugin nests in a
sealed interface, `Companion`, `DefaultImpls` and `WhenMappings`, since a variant is a class nested
there. A variant of each name failed the build ("conflicting declarations", "duplicate JVM class
name 'p/Pet$DefaultImpls'"), and built once escaped.

**A model** and an inclusive union's class: `jsonDepth` and `jsonValues`, the depth and the count a
value records ([nesting](models.md#nesting)), and `additionalProperties`, the catch-all's, on a
model that has none too, since a document can give it one. A property meets no function, so one
named `equals`, `hashCode`, `copy`, `validate` or `class` keeps its name: a model holding each
compiled, decoded and compared. A builder's property whose name begins with `is` and then no letter
of `a` to `z` carries `@set:JvmName("setIsOn")`: Kotlin names the setter of `isOn` `setOn`, as it
does that of `on`, and a builder holding both of one type failed ("platform declaration clash").

**A request type**: `body` with a whole body, and `additionalProperties`, the catch-all's or a map's
entries, with a body's fields in its place, to which an input's property of that name yields. **A
receiver's response type**: `body` and `status`, the status a range's or a `Default`'s holds, to
which a header's yields.

**A function's parameters**: what the template writing the function binds beside them, `build` in a
model's factory, and `request` and `onHeaders` in an operation's method, which a parameter yields
to. The methods' bodies reach the class's own members through its labelled receiver
([imports](#imports)), so a parameter named `core` hides nothing.

**A client's builder**: each setting's function the runtime gives it, `baseUrl`, `server`,
`transport`, `hook`, `application`, `build`, `withOptions` and each policy member's ([the
client](operations.md#the-client)), which a scheme's, a server variable's and a client setting's
yield to, and two of those of one name take a collision's suffix.

### Path collisions

The JVM writes each class to a file of its name, a nested one's joined to its outer's by `$`, and a
file system that ignores letter case makes two that differ in it one file. With classes `Setup` and
`SetUp` in a package `p`, Kotlin 2.4.0 wrote one `p/Setup.class`, and with variants `Card` and
`CARD` one `p/Payment$Card.class`. Each program built without a diagnostic and failed to load the
class it had lost (`NoClassDefFoundError`), as `Straße` and `Strasse` did. So these are compared by
the path fold ([emit rules](../../emit/rules.md),
[collisions](../../refine/naming.md#collisions-and-the-names-a-generation-shipped)), and one of each
pair takes a suffix:

- the names a unit declares, and the source files named for them, one a template writes among them;
- a union's variants, an inclusive union's too, though they are properties, so that a union whose
  kind a revision changes keeps its names;
- the methods of a client or a receiver, since kotlinc names each class it writes for a method's
  body after the method: `Client$straße$1.class` was written once for `straße` and `strasse`. On the
  golden spec no two operations of one group fold alike unless their words do (spec @bc6fad24,
  morphic @fa253fe19).

A model's properties and a builder's are no class and keep names apart by case. An error class's
exception is a class, and a name a template declares never yields, so an error class is one name
whatever its letter case, on every target ([what a layer
writes](../../contract/runtime-policy.md#what-a-layer-writes)). A type's, a variant's and a method's
name is held to the length cap
([naming](../../refine/naming.md#a-name-too-long-for-a-path-is-shortened)), and a unit's as a path
name.

### A unit's name

A unit's name is its package segment and its module's project and directory alike, and its module's
Maven artifact is the root's `artifactId`, a `-` and that name. Published as `runtime` and `shared`
alone, two SDKs in one application failed Gradle's `installDist` (`Entry lib/runtime-1.0.jar is a
duplicate`, 9.8.2), and under one group resolved to each other's. The name is rendered as Go renders
a package's ([Go](../go/naming.md#package-directories)): its words joined with no separator and
folded by the path fold, a name that would begin with a digit or a mark led by `pkg`, and then each
character outside `a`–`z` and `0`–`9` written as `u` and its hex code point. So `useraccounts`,
`strasse` for `Straße`, `pkg2fa` for `2fa` and `u65e5u672c` for `日本`. A partition's is the name the
options give it. A Maven artifact's name takes ASCII alone: Gradle 9.8.2 built a module `straße` and
refused to publish it. Escaping only the artifact was not taken, as it spells a unit's name one way
in the package a caller imports and another in the artifact its build depends on.

Two groups that render alike collide ([output units](../../refine/output-units.md)). A name the
options give a unit that this rendering would change, or two partitions' names that fold alike, is
an options error, and a group whose name folds as a partition's yields to it.

A hard keyword as a package segment takes [the escape](#the-escape), which kotlinc accepts in a
`package` and an `import` alike, and a soft or modifier keyword (`value`, `data`, `internal`) needs
none. kotlinc refuses `kotlin` as a package's first segment, and the JVM refuses to load a class
whose package begins with `java`. Only a name the options give can begin a package, so one that
begins with either, or a root with a Windows device name for any segment, is an options error
([target options](../../contract/options.md)). What this section states was measured with Kotlin
2.4.0, Gradle 9.8.2 and JDK 25, but for the Windows device names, which Windows' own file-naming
rules give.

## The escape

A Kotlin hard keyword used as a name (`class`, `object`, `true`) is escaped with backticks, which
leave the wire name alone. Any other name a scope reserves ([reserved
names](../../refine/reserved-names.md)), which backticks would not set apart, takes a trailing
underscore, as a type `Error_`, a variant `Companion_` and a unit `con_`. With classes `Error_`,
`Result_`, `System_` and `List_` in a package, a caller importing it with `*` still reached each of
Kotlin's own. An identifier holding a character the lexer refuses as it is, a mark or a letter or
digit newer than its tables, is written in backticks too and keeps the character, wherever a file
writes it, an import and a KDoc link among them
([naming](../../refine/naming.md#a-character-a-target-cannot-write-is-written-by-its-name)).

## Imports

Every reference a Kotlin file writes begins with a name the file gives at its top level: one of its
own top-level declarations, or the name it imports a declaration under. A nested class is reached
through its outermost class (`Pet.Dog`), a member through its class's labelled receiver
(`this@User.other`) and a lambda's parameter by the name the lambda gives it, never `it`, so none
depends on what a scope between them declares.

A top-level name is what a nearer scope can take: inside a class, a class it nests hides every
declaration of that name, its package's, an import's and a default import's alike. Measured with
Kotlin 2.4.0:

- a variant `Pet.Dog(val value: Dog)` held itself and refused a model `Dog`;
- a variant `Pet.List` made a sibling's `List<String>` fail, and a variant `Pet.Pet` took the
  union's own name from every wrapper's supertype;
- the `Companion` the serialization plugin gives a `@Serializable` class took a model `Companion` in
  its body;
- in a class with a property `com`, `com.acme.runtime.Duration(1)` failed ("unresolved reference
  'acme'");
- in a client with an operation `error(message: String)`, another method's `error("boom")` called
  the operation and threw nothing;
- in a class `User(size = 42)`, `buildList { add(this.size) }` gave `[0]`, the list's own, and
  inside `flow { }`, `emit(1)` called the collector's `emit` beside an operation `emit`.

So the names a file gives at its top level differ from one another and from every name a nested
scope of the file declares or inherits: a class nested at any depth, the plugin's `Companion` and
the `serializer()` it gives the class, a member, an enum entry, a type parameter, a parameter, a
local and each member of a lambda's receiver, which the template writing the lambda declares. A
declaration whose name one of them takes is imported under a name of its own, which the collision
rule gives it ([collisions](../../refine/naming.md#collisions-and-the-names-a-generation-shipped)):
`import com.acme.shared.Dog as Dog2` beside a variant `Dog`,
`import kotlin.collections.List as List2` beside a variant `List`, and
`import kotlin.error as error2` beside an operation `error`. The declaration's own name then
resolves nowhere in that file, so every reference to it there goes through the alias.

Of two imports sharing a name, one the target's own code writes keeps it, and of two of the spec's
declarations, the one rule 2 of the collisions orders first. No declaration of the file yields to an
import, since a caller writes its classes and members by name, and its parameters too, in a named
argument. Nothing is written qualified by its package. A property takes no call unless its type
declares `invoke`, so comparing every member's name gives some imports an alias no reference needed.
One comparison is kept all the same, since such an alias costs no caller anything.

An alias is its file's alone, and the class files name each class by its own name. A KDoc link is
labelled with the declaration's own name, `[Dog][Dog2]`: Dokka 2.3.0 took a bare `[Dog]` in the
union's KDoc to the wrapper `Pet.Dog`, while `[Dog][Dog2]` rendered `Dog` and opened the model's
page. So the rule renames no declaration, and what an additive change brings into a file moves at
most which of its imports take an alias. T-55 holds it.

Four other designs were weighed, and each fails an input:

- **Writing the declaration qualified** resolves in a type and fails in an expression wherever a
  value named as the package's first segment is in scope. Kotlin has no form qualified from the
  root.
- **Renaming the nested class** renames 1,117 variants on the golden spec (spec @bc6fad24, morphic
  @fa253fe19), each the name a caller writes (`Pet.Dog(...)`).
- **Reserving each package's first segment** in every scope that writes one renames a property or a
  parameter, which a caller names, for a fact elsewhere in its file.
- **Nesting nothing**, every wrapper and builder at the top level as `PetDog` and `UserBuilder`,
  still leaves the plugin's `Companion` nested in every model. It puts each wrapper among its unit's
  names, where 48 of the golden spec's fold as a declared type's name and 1,454 as another
  wrapper's, so a wrapper's name would turn on the rest of its unit. These counts name an anonymous
  type by its hint, and an owner path gives more wrappers the name of a type, its own variant's
  among them ([anonymous type names](../../refine/naming.md#anonymous-type-names)).
