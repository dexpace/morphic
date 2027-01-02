# Kotlin Multiplatform

Kotlin Multiplatform (`"kotlin-multiplatform"`) is built after Kotlin/JVM, in the same package: one
AST, one printer and one refine pipeline ([the milestone
plan](../../milestones.md#kotlin-multiplatform)). Everything Kotlin/JVM's documents state holds here
too, but for what this document and [Swift](swift.md) add or change. Its sources sit under
`src/commonMain/kotlin`, and a platform's under that platform's source set.

Its common code has no `java.time`, no `BigDecimal`, no reflection and no `java.io`, its iOS callers
reach it through a framework's Objective-C header, and Kotlin/Native cannot catch a stack overflow.
Those facts are behind every difference below. None of them binds Kotlin/JVM, which decides each for
a JVM caller.

## The shared pipeline

What differs is data in the target's `Platform` value ([the target
AST](overview.md#the-target-ast)), which refine and emit read, and never the target key:

- **the built-in type table**, whose rows differ as the table below says;
- **the type a duration setting and an event's times take**;
- **the runtime's templates**, one set for each platform, the transport's, the failures' and the
  receiver's among them;
- **the export's rules**, absent on the JVM: a second scope of names, the annotations each
  declaration takes and the tables of reserved names ([Swift](swift.md)).

So a declaration has one node on both, and a node's annotations are filled only where the rules are
present. The two are two targets rather than one with an option because their artifacts, surfaces
and toolchains differ. An SDK's owner who moves from Kotlin/JVM to Multiplatform changes the types
in their JVM callers' signatures, and publishes it as a new artifact.

## Constructs lowered otherwise

| Construct | Kotlin/JVM | Multiplatform | What Kotlin/JVM's choice costs here |
|---|---|---|---|
| `uuid` | `java.util.UUID` | `kotlin.uuid.Uuid` | a row |
| `date`, `time`, `datetime` | `java.time` | `kotlinx-datetime`'s `LocalDate`, `LocalTime`, `LocalDateTime` | rows, and a dependency |
| `datetime_offset`, and under `http-date` | `OffsetDateTime` | the runtime's `OffsetDateTime` ([times](#exact-numbers-and-times)) | a row, and a class |
| `decimal`, `decimal128`, an exact `integer` or `number` | `BigDecimal`, `BigInteger` | the runtime's `Decimal` ([exact numbers](#exact-numbers-and-times)) | a row, and a class |
| `External` | the row for its `Identity` | each platform's own row, or none | — |
| a duration setting, an event's times | `java.time.Duration` | the runtime's `Duration` ([below](#durations)) | a type `Platform` holds, and what it refuses |
| what sends a request | `java.net.http` | Ktor ([below](#the-transport)) | a template |
| `BinaryResponse.writeTo` | `OutputStream` | none, `java.io` reaching no other platform; a caller reads with `read()` | a template |
| `BodySource.of` | a `ByteArray` or an `InputStream` | a `ByteArray` alone, for the same reason; a caller implements `BodySource` for the rest | a template |
| an operation's exceptions | none declared | `@Throws` ([Swift](swift.md)) | an annotation |
| `InboundRequest.peerCertificates` | `List<X509Certificate>` | `List<ByteArray>`, each its DER bytes, since a JVM type reaches no other platform | a template |
| a value nested past a stack | the runtime codes it on a thread it starts ([nesting](models.md#nesting)) | the runtime measures the stack first ([nesting](#nesting)) | a template, and a cost for each type |
| a name | one scope for each unit | a second scope, every unit's Objective-C names ([Swift](swift.md)) | explicit names |

What the two share, though each has a reason of its own for it, is that no enum is a value class
([Swift](swift.md#no-value-class), [enums](types.md#enums)), that a model is no `data class`, and
that codecs are `kotlinx.serialization`'s: with no reflection there is no other library to choose.

## The language floor

A Multiplatform SDK requires Kotlin 2.4 or newer. 2.4 is the first release whose `kotlin.uuid.Uuid`
is stable, and `kotlin.time.Instant` became stable in 2.3, so no type an SDK exposes needs an
opt-in.

## Exact numbers and times

- An exact number, `decimal`, `decimal128`, or an `integer` or `number` whose type-table row keeps
  it exact ([type table](../../contract/type-table.md)), is the runtime's `Decimal`, a final class
  over the decimal text, equal to another of the same text and written as the JSON number that text
  spells. Every digit round-trips, it does no arithmetic, and a caller on the JVM converts it to
  `BigDecimal`.
- A `datetime_offset` is the runtime's `OffsetDateTime`, a `kotlinx-datetime` `LocalDateTime` beside
  the `UtcOffset` it was written with, which converts to an `Instant`. The offset survives, as it
  does in the JVM's `OffsetDateTime`, and re-encoding writes it back.
- Every platform reads an integer through the serializer the JVM does, in common code, and an
  inclusive union's memo is an identity map of the runtime's, since `IdentityHashMap` is the JVM's.

## Durations

A setting's duration, and an event's `wait` and `elapsed`, are the runtime's `Duration`, the class a
`duration` value lowers to. A caller builds one with `Duration.ofMilliseconds(ms: Long)` or with
`Duration.parse(text: String)`, which reads the text a `duration` value decodes from ([type
table](../../contract/type-table.md)), and reads one with `toMilliseconds(): Long`, a day 24 hours,
as `kotlin.time` reads ISO 8601's. `parse` of any other text, and `toMilliseconds` of one holding a
year, a month or a part of a millisecond, throw a `RefusedException`, and a setter given one with no
such reading refuses the client.

`kotlin.time.Duration` was weighed and is a value class, which the export gives no declaration ([no
value class](swift.md#no-value-class)): Kotlin/Native 2.4.0 exported a setter over it as one over an
`int64_t` of its private bits, and a Swift caller's `requestTimeout(d: 60_000_000_000)`, 60 s in
nanoseconds, reached Kotlin as 30 s. A `Long` of milliseconds is declared, and is the bare number
that [states no unit](../../contract/runtime-policy.md#what-a-layer-writes). Over the runtime's
`Duration`, a Swift caller written from these members alone set each duration and backoff and read
an event's `wait`, and the client read the milliseconds it was given. That caller caught `P1M`,
`PT0.0015S` and `PT61M` refused as `requestTimeout` at `build()`, and a `maxPages` of 0 at
`withOptions`.

## The transport

`Transport`'s default is the runtime's public `KtorTransport`, a Ktor client with each platform's
own engine, which a caller's `Transport` wraps as one wraps `JdkTransport`. It asks for `identity`,
since which platforms Ktor undoes a `gzip` on is not measured, and a body sent gzipped all the same
decodes only where the platform undoes it. On JS and Wasm Ktor reads an upload's source whole before
it sends any of it (3.2.3), so there `Timeout.Idle` bounds a source that gives nothing, as on
[Kotlin/JVM](operations.md#the-transport), and the runtime percent-encodes a `Location`'s bytes past
ASCII and turns off the client's `useDefaultTransformers`, which add headers of their own. The
runtime follows redirects itself, with the client's own following off: by default Ktor follows one
only for a `GET` or a `HEAD`, so it would return a 307 to a `POST` that [runtime
policy](../../contract/runtime-policy.md#the-canonical-vocabulary) sends again.

It sets none of Ktor's timeouts ([timeouts](operations.md#timeouts)), and its timers run under
`Dispatchers.Default`, the one dispatcher JS and Wasm have, so a program that blocks each thread of
it stops them too. Measured with Ktor 3.2.3's CIO engine on Kotlin 2.4.0: the library's request
timeout of 300 ms ended a server stream 300 ms after its request, a frame already read, so it cannot
take the place of `Timeout.Request`, which ends with the headers; a read of that stream under
`withTimeout(300)` failed at 300 ms with nothing of the request in its text, which is
`Timeout.Idle`; and the messages of the library's request, connect and socket timeouts each held the
URL with its key (`Request timeout has expired [url=http://…?limit=5&api_key=…`), as each one's
stack trace did. The socket timeout's class is `java.net.SocketTimeoutException`, the platform's
own, so which exceptions quote a URL cannot be told from their class.

Common code's `Throwable` declares no way to set frames, so where the platform gives none, a
`LibraryCause` carries the runtime's own. `@Transient` is `kotlin.jvm.Transient`, which common code
may write and the other platforms ignore.

## Output units

A Multiplatform framework exports what its modules declare. Under a split it exports the runtime's
module with the rest: one that did not named the runtime's `ApiException` `RuntimeApiException` in
the header and left out the `NotFoundException` under it, which no signature names, so a Swift
caller could neither match a failure's class nor name the runtime's types as a Kotlin caller does.
Kotlin/Native compile time and the size of the framework grow with every declaration the SDK
exports, so the split bounds what one module exports, and the [size
limit](../../refine/output-units.md#the-size-check) is one of its own, set by the framework's build
([open questions](../../open-questions.md)).

What generated code alone calls carries `@HiddenFromObjC` beside `@InternalSdkApi`, which does not
reach the Objective-C export: a marked function and a marked class without it were both in the
framework's header, and a Swift caller called them. A sub-client is built by a function because a
constructor cannot be hidden so ("This annotation is not applicable to target 'constructor'"), and a
sub-client's public constructor was exported as `init(settings:)` over an `id`, which a Swift caller
could call with any object. `@HiddenFromObjC` is experimental in Kotlin 2.4.0, so a file using it
opts in with `@file:OptIn(ExperimentalObjCRefinement::class)`, which no caller inherits.

The extractor ([merging and surface extraction](overview.md#merging-and-surface-extraction)) reads
the KLib ABI and the generated Objective-C header beside the JVM's dump, since a change Swift sees
can break callers the Kotlin ABI does not show: a rename only the header shows, and a parameter's
label.

## Nesting

Kotlin/Native has nothing to catch: an overflow ends the process (`SIGBUS`). And what a level costs
there is the document's, no constant. In a debug build on a 512 KB stack, the size Apple's platforms
give a thread a program starts, a model nested through a member decoded 120 levels deep, through a
list 104, through a map 96 and an `any` 128; a model whose member is a union read through a
`JsonElement` 80, one whose union's variant is a union 54, and a model with a catch-all holding such
a union in a box 62; and a model with 50 members beside the one it recurs through 32, and with 200
members 10, the plugin's `deserialize` keeping a slot for each, where an optimized build took it 28
(Kotlin/Native 2.4.0, kotlinx-serialization-json 1.11.0, macOS arm64, through Gradle). The golden
spec's widest model has 175 members and its widest that recurs 26 (spec @bc6fad24, morphic
@fa253fe19). So no depth is safe on a stack the runtime does not measure, and it measures each.

The emitter writes, for each type the client decodes or encodes, the most one level of it can cost:
8 KB, 512 bytes for each member of the widest model the type reaches, and 6 KB for each union or
model with a catch-all a value can pass between two levels. That is about twice what those runs
measured, 4.3 KB, 235 bytes and 2.1 to 2.6 KB, and the three numbers are a table of the options
version, measured on each Kotlin release. Before the runtime decodes a text it multiplies that cost
by the depth its scan counted, and before it encodes, prints, hashes, compares or validates a value
by the depth the value records ([models](models.md#nesting)). Where the product and 32 KB more fit
in what the current thread has left, from the current frame to the end of its stack, which
`pthread_get_stackaddr_np` and `pthread_get_stacksize_np` give on Apple's platforms, the work runs
there; otherwise the runtime runs it on a thread it starts with a stack of that sum, joins it, and
hands its caller the work's result or the failure it raised. Each generated `toString`, `hashCode`,
`equals` and `validate` checks on entry, and a check nested in one that passed passes too, a level
spending less than its cost.

Measured so (Kotlin/Native 2.4.0, through Gradle on macOS arm64, a debug and an optimized build),
each shape above decoded, encoded, printed, hashed and compared at every depth from 1 to 64 from
threads of 48 KB to 1 MB; a caller that had left itself 59 KB of a 512 KB thread decoded 14 levels
of the member shape on a thread started for it; and on the main thread, 8 MB left, a hash of a value
of the 200-member model two levels deep started none. With what is left read as unbounded, a 64 KB
thread ended the process in the debug build at 17 levels of the member shape, which the optimized
build decoded to 64. Reading what is left took 8 ns optimized and 17 in debug, and starting and
joining a thread 12 µs and 30 µs. A value 200,002 levels deep printed, hashed, compared and was
found in a set on a 64 KB stack, where the same nesting with no recorded depth ended the process on
512 KB.

One cost serves every operation, a decode's, since each of the others took less stack a level at
every depth measured: the 200-member model printed on 10,160 bytes a level in the debug build and
decoded on 31,152. A `validate`, which walks as `equals` does, was not run and is taken to as well.
So on a thread short of stack they move at depths it could take: on a 512 KB thread, 1,461 of the
3,072 calls of that run started a thread. A cost for each operation would spare those, at four more
figures to measure on each release. A budget fixed at 128 KB, a quarter of a 512 KB stack, was the
alternative, and reads nothing of the thread, so it is wrong both ways: it decoded those 14 levels
in place with 59 KB left, which ended the process in the debug build, and on the main thread it
started a thread for that hash, 23 µs where the hash took 0.43 µs (optimized).

Each platform the target is built for ([the first targets](../../README.md#the-first-targets)) has
what it gives. Its JVM starts a thread for what nests deep, as [Kotlin/JVM](models.md#nesting) does.
Native gives the reading on Apple's platforms, the ones named, and was run on macOS arm64 alone, iOS
not. JS and Wasm give no reading and no thread to start, so every call runs where it is made. On JS
an overflow is a `RangeError`, which the runtime catches as it does the JVM's. On Wasm `catch (e:
Throwable)` did not catch it and it ended the program, so there the limit is the one bound, and a
model wide enough overflows within it. Built for production and run under node 26.13.0 (Kotlin
2.4.0, kotlinx-serialization-json 1.11.0), a model nested through a member, a list, a map and an
`any`, one whose member is a union read through a `JsonElement` and one of 200 members each decoded,
encoded, printed, hashed and compared at every depth from 1 to 64 on both; the 200-member model
overflowed first, at 229 levels on JS and 266 on Wasm, each depth in a process of its own, and a JS
decode overflowing below a caller deep in its own stack was caught, the next call decoding. A
browser's stack was not run.

Multiplatform reports a `MaxDepth` above 64 ([runtime
policy](../../contract/runtime-policy.md#how-deep-a-value-nests)), no deeper value having been run
on Native and Wasm having nothing to catch. A default lowered to what the costliest measured shape
takes was the alternative, and the next wider model would pass it.
