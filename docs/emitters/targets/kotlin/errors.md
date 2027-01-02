# Failures in Kotlin

What holds on every target is in [failures](../../operations/errors.md).

## How a failure reaches its caller

Kotlin carries a failure in an exception, the default of `errorStyle` and the only style M3 builds:

```kotlin
class ApiFailure(val statusCode: Int, rawHeaders: Headers, rawBody: ByteArray,
                 val bodyError: DecodeException?, val fault: Fault,
                 val errorClass: ErrorClass?, val body: Any?, val headers: Any?) {
    @Transient private val h = rawHeaders
    @Transient private val b = rawBody
    fun rawHeaders(): Headers = h    // functions, and no properties (below)
    fun rawBody(): ByteArray = b
}

open class SdkException(message: String, cause: Throwable? = null) : RuntimeException(message, cause)
class RefusedException(val name: String) : SdkException("$name refused")  // what was refused

open class ApiException(val failure: ApiFailure) : SdkException("status ${failure.statusCode}")
open class ClientException(failure: ApiFailure) : ApiException(failure)
open class ServerException(failure: ApiFailure) : ApiException(failure)
class NotFoundException(failure: ApiFailure) : ClientException(failure)   // one per error class

fun <B : Any> ApiException.body(type: KClass<B>): B? = type.safeCast(failure.body)
fun <H : Any> ApiException.headers(type: KClass<H>): H? = type.safeCast(failure.headers)
```

Every exception the runtime throws at a caller is an `SdkException`: the tree of failures,
`OtherResponseException` ([return shapes](returns.md#otherresponse)), `TransportException` and
`DecodeException` ([below](#a-transports-failure)), a bound of the runtime's own passed, a
`TimeoutException` holding the `method`, the `url` as shown and the `bound`, a receiver's
`InboundException` ([operations](operations.md#operations-the-api-sends)), and `RefusedException`
for what the runtime refuses, a client when it is built and a request a receiver parses among it,
unsent but where a body is not of its stated length, which names the setting, the member or the
input refused and never a value. So one `catch` holds them, and one the runtime gains later. A
caller's own cancelling is no failure of the runtime's, and passes through as the
`CancellationException` it is, one its own `withTimeout` raised around the call among them. The
runtime tells it by the call's `Job`, which is then no longer active (`ensureActive()`), and never
by the exception's class: an `Authenticator`'s own `withTimeout` raises the same class, and passed
on it ended a caller's `launch` in silence. Any such is a `TransportException` naming the class.
T-37 holds it.

`SdkException` is a `RuntimeException` and no operation declares `@Throws`, for Java's sake. javac
refuses to catch a checked exception that nothing in the block declares ("exception Checked is never
thrown in body of corresponding try statement"), which an `Exception` would be, and with `@Throws`
it refused the lambda [the coroutine bridge](operations.md#java-callers) takes
("unreported exception"). Kotlin checks neither.

`e.body(Problem::class)` checks a class, which holds no type arguments, so `e.body(List::class)`
matches any list: a caller reads a list or a map body by status. The accessors take the class rather
than a `reified` type parameter of an `inline` function, which the ABI dump does not list, so
changing one would fail no `checkKotlinAbi` ([merging and surface
extraction](overview.md#merging-and-surface-extraction)).

An error class nests under its fault because a status class states one, so
`catch (e: NotFoundException)` and `catch (e: ClientException)` both work. A body type could not
nest, since one body can arrive under either fault. `Fault` is an enum, with `Unknown` for what Go
leaves empty, so a `when` over it is exhaustive. An entry whose declared `Fault` contradicts its
status takes that fault's exception, and `fault` and `errorClass` still state each. `ApiFailure` is
no `Throwable`, so a later style, such as a `Result` return, is one more value of `errorStyle`: a
template and a signature over the same value, with no plan or IR change.

## What a failure prints

A `toString` is not all that reads a class: an encoder walks a value's fields or its getters and
asks it nothing. So what a runtime class holds raw ([what the runtime holds
raw](../../refine/redaction.md#what-the-runtime-holds-raw)) is no property of it. `ApiFailure`,
`OtherResponse`, `Response`, `EnvelopedResponse`, the runtime's `Headers`, `TransportRequest` and
`TransportResponse` ([the transport](operations.md#the-transport)), an `InboundRequest`, an
`OutboundResponse`, a `BinaryResponse`, a poller, a `BodySource` of bytes, and what holds the
client's credentials, the client, each sub-client, a `Pager` and the receiver, each keep it in a
private `@Transient` field read through a function, are never a `data class`, whose `toString`,
`copy` and `componentN` hand on every member, and declare no `toString` reading it. An exception's
message is its status, and `ApiFailure`'s `toString` its class.

Measured with Kotlin 2.4.0, Gson 2.11.0 and Jackson 2.17.2, over `toString`, a string template,
`String.format`, both encoders, Jackson told to read every field, Java serialization and an
exception's stack trace, for a failure, its exception, a response and `Headers`, each alone and in
another class's property: none of 72 renderings held a header's value or the body's bytes, where 10
of 36 did with the same members as properties, and 6 of 18 as private fields without `@Transient`,
which Gson reads. `kotlinx.serialization` encodes none of them, since a class without
`@Serializable` has no serializer to compile against. T-65 holds this section.

## A transport's failure

An exception a library raises, in a send, while a request is built for it, in a decoder or in an
`Authenticator`, never reaches a caller and is never a `cause`, nor a suppressed exception, as `use`
adds one ([redaction](../../refine/redaction.md#nothing-a-library-wrote-is-shown)). The runtime
throws its own, whose `cause` is a chain of `LibraryCause`, one per exception of the library's
chain, outermost first, its first 32 and no more, as Go's `Causes`
([Go](../go/errors.md#a-transports-failure)): on the JVM `initCause` let two exceptions each be the
other's cause, a chain no walk without a bound leaves.

```kotlin
class TransportException(val method: String, val url: String,   // the URL as shown
                         cause: LibraryCause?) : SdkException("$method $url", cause)
class DecodeException(val type: String,                         // the type read or written
                      cause: LibraryCause?) : SdkException("coding $type failed", cause)
class LibraryCause internal constructor(className: String,     // the message: the class's name
                                        cause: LibraryCause?) : Exception(className, cause)
```

A `LibraryCause`'s message is the qualified name of its exception's class, and it carries that
exception's stack frames. A name and a frame are the program's text, so a stack trace still leads
into the library, while a message, built from what the library was handed, stays out. The JDK's
client writes such messages: building a request with a header value it refuses raised `invalid
header value: "s3cr3t"`, and a URL it cannot parse is quoted whole, its query among it (Java 21). A
refused connection reached the slice's caller as `GET http://127.0.0.1:1/accounts/x`, caused by
`java.net.ConnectException` and then `java.nio.channels.ClosedChannelException`, and one the server
reset by `java.io.IOException` first. Measured with Kotlin 2.4.0 and kotlinx.serialization 1.8.1, a
decoder's chain kept 9 frames of `kotlinx.serialization`, and none of the 28 renderings of the
failure, Java serialization, Gson and Jackson among them, held the body.

Two others were weighed. Keeping a cause whose class is the platform's and dropping a library's
fails where a library throws the platform's class with a message of its own. A `causes` list of
class names keeps no frame at all. An `ApiException` does not survive Java serialization
(`NotSerializableException: ApiFailure`), which is what keeps a raw body out of a serialized one: a
caller who must serialize a failure serializes what it reads of it. T-65 holds this section.

## A failure's place

A failure's exception is its error class's where that nests under its `Fault`, else its fault's,
else `ApiException`.
