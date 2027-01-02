# The Kotlin/JVM target

The Kotlin/JVM target (`"kotlin-jvm"`) lives in `emitters/kotlin`. These documents state what it
decides, and link the shared rules those decisions answer. They are whole for the JVM: nothing in
them waits on Kotlin Multiplatform (`"kotlin-multiplatform"`), which is built later in the same
package. What that target adds or changes is in [Multiplatform](multiplatform.md) and
[Swift](swift.md), which a builder of this one need not open.

A type an SDK exposes is the JDK's own wherever the JDK has one that holds the value: `java.time`,
`java.math`, `java.util.UUID` ([types](types.md)). A JVM caller's database driver, framework and
other libraries take those, so no value needs converting on its way in or out.

## The language floor

**An SDK is compiled by Kotlin 2.4 at language and API version 2.2, to class files of Java 11.** Its
build file says so, and requires the standard library at 2.2. Its callers need Kotlin 2.1 and Java
11, or newer. The floor moves only with an options version ([target
options](../../contract/options.md)).

- **The language version decides who can call the SDK.** A compiler reads a library built one minor
  version past its own and no further. Kotlin 2.0.21 compiled a caller against [the first
  slice](operations.md#the-first-slice) built at 2.1 and refused it built at 2.2, 2.3 and 2.4 ("The
  actual metadata version is 2.2.0, but the compiler version 2.0.0 can read versions up to 2.1.0"),
  and refused the 2.4.0 standard library alike. 2.2 is the lowest version Kotlin 2.4.0 builds at
  without a deprecation warning.
- **No signature names an API that needs an opt-in at 2.2**, since each caller would have to opt in
  too. `kotlin.uuid.Uuid` is one ("this declaration needs opt-in").
- **Java 11 is where `java.net.http` begins** ([operations](operations.md#the-transport)). The slice
  compiled with `-Xjdk-release=11`, which refuses any newer API. It was run on Java 21 alone, and a
  cancelled call holds its connection on Java 11 ([the transport](operations.md#the-transport)),
  which the package's documentation says.

The cost is that no template and no generated code uses a language feature newer than 2.2, and that
the releases of `kotlinx.serialization` and `kotlinx.coroutines` the SDK requires must be ones a 2.1
compiler reads. A 2.1.21 caller compiled and ran against the SDK's form with `kotlinx.serialization`
1.8.1, the version line that has `@JsonIgnoreUnknownKeys`, and standard library 2.2.21, and refused
1.11.0, whose metadata is 2.3.0. So the build file requires 1.8.1. The release of
`kotlinx.coroutines` is not measured.

An Android app is not a caller these documents answer for: Android has no `java.net.http`. One that
gives the client a `Transport` of its own never loads the class that names it, as the slice did not
on a JVM started without that module. Nothing was run on Android.

## Serialization

Codecs are `kotlinx.serialization`'s. Its compiler plugin generates a model's, and the target
generates a `KSerializer` for each type whose wire form the plugin cannot write, such as an open
enum or a union. The JVM has libraries that read a class by reflection, and three reasons go against
them:

- **Start-up.** Decoding one body into each of 20 models holding 180 more took 0.45 s of processor
  time in a new JVM, 0.52 s with Gson 2.10 and 1.00 s with Jackson 2.18.12. Once warm, 60,000 bodies
  took 1.5 s, 1.9 s and 1.5 s (Kotlin 2.4.0, kotlinx-serialization 1.6.2, Java 21).
- **Kotlin's types.** Gson put a `null` in a non-null `String`, which failed at its first use, far
  from the body that held it. Jackson could not build a Kotlin class without annotations or its
  Kotlin module, which brings `kotlin-reflect`, 3 MB.
- **A caller's own versions.** Many frameworks bring a Jackson of their own, and an SDK requiring
  another release would meet it on one class path.

A reader of the runtime's own, with no library, was weighed. It is a JSON parser to maintain, and a
caller's own `@Serializable` class could not hold a model.

The cost falls on a caller who hands a model to Jackson or Gson, which know nothing of the codecs.
Jackson wrote `"createdOn":1393676462.000000000` for `"created_on"`, `"type":{"value":"standard"}`
for `"type":"standard"`, and each absent member as `null`. So the package's documentation says that
a model is encoded by `Json`.

A caller may use a `Json` of their own. `Json.encodeToString(IamAccount.serializer(), account)`
compiled with no compiler plugin in the caller's build, and a `@Serializable` class of the caller's
holding a model was written and read back equal. What the wire needs is therefore on the
declarations, and never a setting of the SDK's `Json` alone:

- an optional member carries `@EncodeDefault(NEVER)`, so it stays out when absent under a `Json`
  with `encodeDefaults = true` too;
- a member's codec, where it is not its type's own, is named on the member;
- unknown members are the model's to admit or refuse ([unknown members](models.md#unknown-members)).

What a caller's settings still change is theirs: `explicitNulls = false` leaves out a required
member that is null.

## Output units

A Kotlin [unit](../../refine/output-units.md) is a package. A group's is `<root>.<group>`, and the
[runtime's](../../refine/output-units.md#the-runtimes-unit) is `<root>.runtime`.

**An SDK is one Gradle module until a rule splits it.** The root's package and the runtime's are
then one Maven artifact, which its caller adds with one line and which has no second one to disagree
with. Under `SplitByGroup` or `Partition` each unit but the root is a Gradle module of its own, the
runtime's among them, since kotlinc compiles a module whole ([scale](scale.md)). Turning a rule on
moves the runtime to a Maven artifact of its own and renames none of it, and the root's requires the
others.

With a rule on:

- Each module is a project named for its unit, in ASCII ([naming](naming.md#reserved-names)), in the
  directory `modules/<name>` and not at the build's root, where Gradle and its plugins keep names of
  their own. Measured there with Kotlin 2.4.0 and Gradle 9.8.2: a `clean` of the root deletes a
  module named `build`, sources and all; one named `buildsrc` fails the build on a file system that
  ignores case; one named `gradlew` fails `gradle wrapper`; and one named `api`, `gradle` or `src`
  shares its directory with files of the root's. Under `modules/` each builds.
- The root and every module require `modules/runtime` as an `api` dependency. Code depending on a
  group's module that took it as `implementation` could not name `ApiException` ("Unresolved
  reference 'runtime'").
- The modules are published together, held to [one version](#one-version).

The limit [the size check](../../refine/output-units.md#the-size-check) reads counts a Gradle
module's declarations. Its default follows from what kotlinc takes ([scale](scale.md)).

## Options

Version 1 of the target's own options, beside [those every target
has](../../contract/options.md#common-sdk-target-options):

| Key | Holds | Default |
|---|---|---|
| `package` | the root package, `com.example.sdk` | required |
| `groupId` | the Maven group its modules are published under | the root package |
| `artifactId` | the root module's Maven artifact name, and the start of each split module's, `<artifactId>-<unit>` ([naming](naming.md#a-units-name)) | the root package's last segment |
| `errorStyle` | how a failure reaches its caller ([failures](errors.md#how-a-failure-reaches-its-caller)) | `throw`, the one built |

## The files and the build check

`settings.gradle.kts` and each module's `build.gradle.kts` are written whole by each generation,
since they name the modules, the language version and the libraries the output needs.
`gradle.properties`, which holds the version, the compiler's heap and what else an owner sets, is
written once. No Gradle wrapper is written, since it is a binary the owner's own Gradle makes.
Sources sit under `src/main/kotlin`. Two toolchains, `gradle` from 9 and a `java` it runs on, from
17, and two checks: `gradle resolveBuild`, marked `Setup`, and `gradle build -x checkKotlinAbi`,
which compiles each module in explicit API mode. The task left out compares a module with the ABI
dump its owner keeps, so it fails the first generation, which has none, and each one that changes
the API, both of them correct output (Gradle 9.8.2). Comparing two surfaces is [surface
verification](#merging-and-surface-extraction)'s. The first is a task the build files declare,
resolving in every module each class path the build uses, the tests', the compiler's and its
plugins' among them. With the compiler unreachable it failed and named what it could not fetch. A
task resolving the compile and runtime class paths alone passed there, `gradle build` failing after
it, and `gradle dependencies` exited 0 beside a library it marked `FAILED` (Gradle 8.14.9, the
Kotlin plugin 2.2.21).

A sub-client's constructor is `internal`, and the function that builds one is a marked one of its
own module, which the root's client calls, so a split changes neither.

## What a caller reaches of the runtime

What generated code alone calls ([the runtime's
unit](../../refine/output-units.md#the-runtimes-unit)) is public, since under a split its callers
sit in other modules, where `internal` does not reach ("it is internal"). Each such declaration, the
function building a sub-client among them, carries `@InternalSdkApi`, which the runtime declares:

```kotlin
@RequiresOptIn(
    level = RequiresOptIn.Level.ERROR,
    message = "Only the SDK's generated code calls this.",
)
@Retention(AnnotationRetention.BINARY)
annotation class InternalSdkApi
```

Each generated file that uses one opts in with `@file:OptIn(InternalSdkApi::class)`, which no caller
inherits. Measured with Kotlin 2.4.0, across modules, a caller's use of a marked function or class
failed to compile with that message, and a caller of the client and of `ApiException` needed
nothing. A caller who writes the opt-in compiles, and has said so in their own source. The marker is
Kotlin's, so each marked function carries `@JvmSynthetic` as well, which `javac` refuses to resolve.
A marked class stays open to Java.

The marker stops a call a caller writes, and not one the compiler writes into a caller's program. So
nothing a caller can name hands on a marked declaration. In a file that opts in, each of these
compiled into its caller, which then failed against the next generation's runtime
(`NoSuchMethodError`): a public `inline` function calling a marked helper, a public type alias of a
marked class, and a public class extending one. So a file that opts in declares no `inline` function
or property a caller can name and no alias of a marked declaration, where an alias of a model's own
class puts nothing marked in its caller, no caller-facing class has a marked supertype or names a
marked codec, and no caller-facing signature names a marked declaration. A caller-facing `inline`
function sits in a file that does not opt in, where the compiler refuses the call itself, and none
has a `reified` parameter, which [the ABI dump](#merging-and-surface-extraction) does not list. The
serialization plugin writes a codec's name into a caller's program as well, where a caller's own
`@Serializable` class holds a type of the SDK's: its compiled class names `Payment$Companion$Codec`,
or a model's generated `$serializer`, and failed against a next generation that renamed it
(`NoClassDefFoundError`). So each codec a caller-facing type names in its own `@Serializable(with =
…)`, the runtime's `Optional`'s and `Bytes`' among them, takes no marker, is `@PublishedApi
internal`, which no caller's source can name and the ABI dump lists, where it lists no codec that is
`internal` alone (Kotlin Gradle plugin 2.4.0), and keeps its name, and a model whose codec moves
from the plugin's to a generated one is reported as a break. A type-table row's codec of the
runtime's, such as the `OffsetDateTimeCodec` a [model's
member](models.md#the-model-class-and-its-builder) names, sits in another module under a split, so
it is public, and it takes no marker and keeps its name too: on a list's element or a map's value it
is part of the property's type, and a caller's `@Serializable` class with `val meta = account.meta`
named it with no opt-in asked. T-64 holds this.

`internal` with each module a friend of the runtime's needs `-Xfriend-paths`, which the compiler
says "may be changed or removed without any notice". `@PublishedApi internal` is refused across
modules, and is in the ABI dump.

### One version

Under a split a build can resolve two modules of one SDK at different versions, and a module then
calls a runtime it was not generated with. Measured, an application at root 1.0 and a group's module
at 1.1 resolved the runtime to 1.1 and failed when run (`NoSuchMethodError`). So the SDK publishes a
platform beside its modules, named `…-bom`, constraining each to the platform's own version, and
every module's build file depends on it. With it, on Gradle 9.8.2, the same application resolved
every module to 1.1 and ran.

- Maven reads the platform only where a build imports it and writes no module's version. Otherwise
  it resolved the mix and failed when run (Maven 3.9.16).
- No build file states the version. Each project takes the build's `version`, which its owner sets
  in `gradle.properties` or with `-Pversion`, so a release changes no generated file ([surface
  verification](../../surface-verification.md#the-level-a-regeneration-reports)).
- The cost is that a build asking for one module at an older version is given the newest, with
  nothing said, as Gradle settles any conflict. Constraining each module `strictly` fails loudly
  instead, and fails as well a build that nobody can fix from inside it: two libraries each built
  against another version of the SDK.

## The target AST

`emitters/kotlin/ktast` holds [one node per
declaration](../../refine/target-ast.md#one-node-per-declaration-and-a-record-for-each-body): a
class, with its kind (final, interface, sealed interface, enum or object); a property; a function;
and a type alias. A model's `Builder` and its companion are classes the model holds, and a file
holds the declarations of one top-level class and its aliases, a sub-client's the marked function
that builds it too. A property holds its wire name and its codec beside its identifier.

A function's body is a record. The kinds, and what each decides:

| Body | The function it is of | What the record holds |
|---|---|---|
| `BuildModel` | a `Builder`'s `build` | the members in constructor order, and which are collections to copy |
| `ChangeModel` | a model's `copy` | the members the builder's constructor takes, and those it sets |
| `CompareMembers`, `HashMembers` | `equals`, `hashCode` | the members read |
| `PrintMembers` | `toString` | the members, and for each whether it prints as the marker, whole or each element or value of a list or a map whose type is sensitive |
| `ReadEnum`, `WriteEnum` | an enum's codec | the wire kind, and each constant's wire form |
| `ReadObject`, `WriteObject` | a model's codec, where the plugin has none for it | each member's wire name and codec, and the catch-all |
| `SendRequest` | an operation's method | the method, the URL template, each binding, the credential options in their order, the body's codec, the return's and each error entry's |
| `WalkPages` | a pager's method | the strategy, the first page, and the paths of the items, the total and the continuation |
| `BuildSubClient` | a client's group property, and the marked function it calls | the sub-client |
| `ApplyBuilder` | a companion's `invoke` | the members the builder's constructor takes |
| `SetCredential` | the client's and the receiver's builder function for an auth scheme | the scheme |
| `ParseRequest`, `WriteResponse` | a receiver's parse method, a response type's `encode` | the operation's schemes, its request's members and the response's status and headers |

[Unions](unions.md) and [constraints](../../refine/constraints.md) add theirs at M3b. The printer
writes each as calls into the runtime.

`Platform`, a struct refine and emit are handed, holds what the JVM decides and Multiplatform will
decide otherwise: the built-in type table, the type a duration setting takes and the runtime's
templates. Nothing branches on the target's key.

## Formatting

Go formats in process with `go/format` ([printing](../../emit/printing.md)). Go can call no Kotlin
formatter, and `Generate` does no I/O, so the printer lays out canonical code itself, and the gate
holds each golden to `ktfmt` in its `--kotlinlang-style`, at a version pinned beside kotlinc's
([verification](../../verification.md#the-output-builds)). Each build compiles in Kotlin's strict
explicit API mode, so a declaration with no visibility written fails.

## Merging and surface extraction

The parser Kotlin's own tools rely on is the compiler's front end, which runs on the JVM, so the
merge adapter is a JVM helper the engine runs, since the engine owns all I/O. Until it exists the
target has no adapter and merges nothing
([capabilities](../../contract/registry.md#a-capability-an-interface-shows)): a file is written and
pruned whole, by its digest ([write /
integrate](../../write-integrate.md#a-file-is-reconciled-by-its-digest)), and no hand-written file
is touched.

The extractor ([surface verification](../../surface-verification.md)) reads two things of each
module. The ABI dump the Kotlin Gradle plugin's ABI validation writes, when its
`internalDumpKotlinAbi` task runs, holds the JVM's class-file signatures, and says which
declarations are public and which binary links. The Kotlin metadata those class files carry, which
the same JVM helper reads, holds what a signature erases. Between two versions of a module that
changed a `suspend` function's return from `Zone` to `Plan`, one to `Zone?`, a member from `String`
to `String?`, a `List<String>` to a `List<Long>` and a parameter's name, the two dumps were
identical, and neither named an alias (plugin 2.4.0, Gradle 9.8.2). What neither holds is an
annotation, so the helper reads those from the class files too, where an operation's `@AlphaApi` is:
adding one turned a caller's build from a warning to an error and left the dump as it was. Each
module's build file excludes the marker, so a helper's change fails no `checkKotlinAbi`. The filter
hides a marked declaration and not the classes nested in it, so each of those, a companion among
them, carries the marker too:

```kotlin
@OptIn(org.jetbrains.kotlin.gradle.dsl.abi.ExperimentalAbiValidation::class)
kotlin {
    abiValidation {
        filters { exclude { annotatedWith.add("<root>.runtime.InternalSdkApi") } }
    }
}
```

Measured with the plugin 2.4.0 and Gradle 9.8.2, the runtime's dump listed a marked class and a
marked function without the filter and neither with it, and still held `ApiException`.

Kotlin's severity differs from Go's where its callers do. A caller of a JVM library may be compiled
against the last generation, so the structural channel ([surface
verification](../../surface-verification.md#what-a-change-record-carries)) asks whether that binary
still links as well as whether its source compiles: a parameter added with a default leaves Kotlin
callers compiling and breaks the binary. A sum a `when` must exhaust gains a member as a break: a
union's sealed interface, whichever way the union travels, and a closed enum's `enum class`, while
no `when` exhausts an open enum's class ([types](types.md#enums)). A parameter renamed breaks a
caller that names the argument. A member added to an `Implements` interface breaks a caller's own
implementation of it, as a test's fake is. An operation turned `alpha` breaks a caller that has not
opted in, and a model whose codec moves from the plugin's to a generated one breaks a compiled
caller's `@Serializable` class ([above](#what-a-caller-reaches-of-the-runtime)). The dump says of no
change whether it breaks, so Kotlin has no outside oracle as Go has `apidiff`: each verdict is its
severity's, held by the fixtures of T-75. A `@Deprecated` mark is an annotation the class files hold
beside `@AlphaApi` (kotlinc 2.4.0), so the helper reads it there, and one added is additive, as on
Go. A shape's `typealias` has no class of its own, and its mark is on a synthetic method of its
file's class, `UserCreate$annotations`.
