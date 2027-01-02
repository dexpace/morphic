# Operations in Kotlin

Each operation is a `suspend` function of its group's sub-client, `client.accounts.…`. A stream and
a pager's walk are `Flow`s. A coroutine that waits for a response holds no thread, and cancelling it
closes the connection, on Java 17 and later ([the transport](#the-transport)).

## The first slice

The group `Accounts` as this target declares it, compiled and run (Kotlin 2.4.0, Java 21) against a
local server. Three of its nine operations:

```kotlin
class AccountsClient internal constructor(@Transient private val core: ClientCore) {
    /** Returns one page. [accountsListAccountsPager] walks them all. */
    suspend fun accountsListAccounts(
        request: AccountsListAccountsRequest = AccountsListAccountsRequest(),
    ): IamResponseCollectionAccounts

    fun accountsListAccountsPager(
        request: AccountsListAccountsRequest = AccountsListAccountsRequest(),
    ): Pager<IamAccount, IamResponseCollectionAccounts>

    suspend fun accountsAccountDetails(accountId: String): IamResponseSingleAccount

    suspend fun accountsUpdateAccount(
        accountId: String, request: AccountsUpdateAccountRequest,
    ): IamResponseSingleAccount
}
```

```kotlin
val client = Client { apiToken(token) }
val account = client.accounts.accountsAccountDetails(id).result!!
client.accounts.accountsUpdateAccount(account.id, AccountsUpdateAccountRequest(
    IamComponentsSchemasAccountCreateUpdate(id = account.id, name = "Grace") {
        settings = IamAccountSettingsCreateUpdate { enforceTwofactor = false }
    }))
```

A method's body is one call into the runtime, written from its `SendRequest` record ([the target
AST](overview.md#the-target-ast)):

```kotlin
this@AccountsClient.core.call(
    Call("accounts.accountsUpdateAccount", "PUT", "/accounts/${ClientCore.segment("accountId", accountId)}")
        .auth(listOf("api_token"), listOf("api_email", "api_key"))
        .json(IamComponentsSchemasAccountCreateUpdate.serializer(), request.body),
    IamResponseSingleAccount.serializer(), clientFailure,
)
```

The `PUT` sent `{"id":"a1","name":"Grace","settings":{"enforce_twofactor":false}}`: no member only a
response carries, and none left unset. The responses read a member and an enum value the document
does not list, an integer spelled `1.0`, and a `null` for a member that admits none. It was built
with kotlinx-serialization 1.6.2, which lacks `@JsonIgnoreUnknownKeys`, so its `Json` ignored
unknown members in the annotation's place.

## The request type

Kotlin's request type ([request shaping](../../refine/requests.md)) is a class built like a
[model](models.md#the-model-class-and-its-builder), without a codec, named `<Operation>Request`. A
method takes it after its path parameters, with a default where no property of it is required. An
input no style arranges ([values as text](../../refine/text.md#a-value-no-style-arranges)) is a
`String` property, or a `List<Pair<String, String>>` of names and values where its position carries
pairs. A pair whose name the input does not own throws a `RefusedException` naming the input,
nothing sent. A form or multipart body gives the class a property for each of its members in place
of one holding the body ([the body](../../refine/requests.md#the-body)). A body that is a file is a
`BodySource`, which the runtime builds from a `ByteArray` or an `InputStream`,
`BodySource.of(bytes)`, and a caller may implement. One of bytes is a body the runtime holds, sent
with its length and sent again as any such body is, as is a multipart body whose parts are all held,
and any other is a stream its caller writes, a `FileInputStream`'s sent with the length its channel
has left, where it gives a position and more than 0 is left: `/dev/stdin` gives none, and a file of
`/proc` tells 0 and holds bytes. The publisher ends at that length, since the client fails a call
given more (`Too many bytes in request body`). A file part is the runtime's `FilePart(source, name,
contentType)`, the last two nullable. A choice among parameters adds no property and no type, and
`validate()` checks it.

## Pagination

A paginated operation has [two methods](../../operations/pagination.md#what-a-target-generates). The
plain one returns a page. The pager's sends nothing, and returns the runtime's `Pager`:

```kotlin
class Pager<out Item, out Page> {
    fun items(): Flow<Item>
    fun pages(): Flow<Page>
}
```

Each `Flow` is cold: every collection starts at the first page, and one that stops early fetches no
further page. Over five accounts in pages of two, `items()` sent three requests, each with the
caller's other inputs, and `items().take(1)` sent one. The pager sets a page's number through the
request's own `copy`, so it needs no second way to build a request. `LowerPagination` lands at M3c,
and until then the operation has its plain method.

## Streams

A stream method returns a `Flow` of the elements received, and takes `onHeaders: (H) -> Unit = {}`,
`H` a class named for the method, `TailMetricsStreamHeaders`, declared even with no property. Each
collection calls it with the response's declared headers once the response's head has arrived and
before the first element ([streaming](../../operations/streaming.md#what-a-target-generates)). A
`Flow` sends its request when it is collected, so the headers belong to one collection, and a value
the method returned before collection would have none to hold. A block-scoped stream, `suspend fun
<R> tailMetricsStream(block: suspend (Stream) -> R): R`, would hold them too, but drops the `Flow`
every walk returns. A side the client writes is a `Flow<T>` the request type holds in its body's
place, collected once, as the request is sent, and a client stream's method is a `suspend` function
returning what `Return` reads. T-24 holds this section.

## Long-running operations

The [poller](../../operations/long-running.md) has `suspend fun poll(): Boolean`, one poll, and
`suspend fun pollUntilDone(): Export`, which returns the final type.

## The transport

What sends a request sits behind the runtime's `Transport` ([runtime
abstraction](../../emit/templates.md#serialization-behind-a-runtime-abstraction)), and the default
is **the JDK's `java.net.http.HttpClient`**:

```kotlin
fun interface Transport { suspend fun send(request: TransportRequest): TransportResponse }
fun interface Authenticator { suspend fun authenticate(request: TransportRequest) }
interface BodySource : AutoCloseable {
    suspend fun read(): ByteArray?               // null at the body's end
    val length: Long? get() = null               // null where it is not known
}

class TransportRequest(val method: String, …)    // url(), setUrl(u), header(name),
                                                 // setHeader(name, value), headers(),
                                                 // body(): ByteArray?, null for a stream its
                                                 // caller writes, source(): BodySource
class TransportResponse(val statusCode: Int, headers: Headers, body: BodySource)  // headers(), body()
class Headers(entries: List<Pair<String, String>>)  // get(name): String?, all(name), entries()
```

It adds no dependency and needs no closing. It is the runtime's `JdkTransport(builder:
HttpClient.Builder = HttpClient.newBuilder())`, public, so a caller's `Transport` wraps one, calling
the `send` of what it replaces, and a proxy that asks for no credential, or a client certificate, is
set on the builder it is given; what follows is set over whatever that builder holds. The runtime
reads a body through the client's publisher, asking for the next bytes only when `read` is called,
so neither a slow server nor a slow caller holds a thread. `TransportRequest.body()` gives the bytes
the runtime holds, which a signer reads and a redirect sends again, and `source()` what a
`Transport` sends: a new one at each call, but for a stream its caller writes, which is given once.
What the client does otherwise than the shared rules ask, and a form that kept them ([what
binds](../../contract/runtime-policy.md#what-a-targets-document-says-of-its-http-library)), each
seen on Java 21 and, where it names them, 11 and 17:

- **Redirects are the runtime's** ([runtime
  policy](../../contract/runtime-policy.md#the-canonical-vocabulary)), so the client is built with
  `Redirect.NEVER`.
- **Every request is sent as HTTP/1.1**, `Version.HTTP_1_1`, a connection for each call in flight.
  Over HTTP/2, its default, the client neither holds a call past the server's limit on concurrent
  streams nor opens a second connection: of 150 calls at once to a server allowing 100, 50 failed
  unsent (`too many concurrent streams`), a `POST` among them failing its caller, since nothing but
  the message tells it from a request that got no response. Over HTTP/1.1 all 150 were answered, and
  1,000 at once in 2 s (Java 11, 17 and 21). On Java 11 it also lost, over HTTP/2 alone, a response
  sent before the request's body ended, and waited until the timeout. Over plain `http` its default
  adds `Connection: Upgrade`, `Upgrade: h2c` and `HTTP2-Settings` to each request. A caller who
  wants HTTP/2 gives the client a `Transport`.
- **A `GET` with no body is built by `GET()`.** Built by `method("GET", noBody())` it carries
  `Content-Length: 0`, as either does on Java 11.
- **A cancelled wait cancels the exchange with `cancel(true)`.** `CompletableFuture.await()` of
  `kotlinx.coroutines` cancels with `false`, which left the connection open 3 s later, where `true`
  closed it in 4 ms. On Java 11 neither closes it: with a server that never answers, four cancelled
  calls left four connections open there and none on Java 17 or 21 (11.0.33, 17.0.21, 21.0.13). So
  the transport waits with a function of its own, which a timed-out attempt ends as a cancelled one
  does, and which takes off the `CompletionException` the future puts around every failure, as
  `await()` does, or each would show that class first. A response handed over as the wait is
  cancelled is closed too, by the wait and by the runtime once it is back on its caller's
  dispatcher: a head arriving in the moment before a cancel otherwise left its connection open. A
  head that arrives after that reaches the client's `BodyHandler` and no longer the future, so the
  handler's subscriber keeps its `Subscription` and the end of the wait cancels that one, whichever
  comes first, which closed four such connections at once on Java 11 and 21, where closing the
  response the future gives left them open. A body still being written is stopped the same way, its
  publisher failing its subscriber (`onError`): on Java 11 the client otherwise read a cancelled
  upload's source to its end.
- **It completes the future `sendAsync` gives on the common pool**, whatever executor it has. With
  that pool busy, as with each of its threads in a Java caller's `supplyAsync` or a parallel stream,
  a response that came in 4 ms completed nothing, and the call timed out (Java 11, 17 and 21). So
  the transport takes the status, the headers and the body's publisher where the client calls the
  `BodyHandler`, on its own executor, and reads the future for a failure and a 407 alone, each of
  which waits for that pool, as the package's documentation says.
- **Five headers are the client's own**, `Connection`, `Content-Length`, `Expect`, `Host` and
  `Upgrade` ("restricted header name"). A `Content-Length` parameter is the length the body's
  publisher states, so one that disagrees with a body the runtime holds is refused unsent, a stream
  is [held to it as it is read](../../refine/requests.md#the-body), and one stating 0 that holds
  nothing is sent as no body, since a publisher takes no length of 0. The golden spec declares one,
  on the upload of an object (spec @490dda2e). An operation declaring another of the five is
  reported as `emitters/kotlin-jvm/unsupported-header`, and its method takes no such input. So is
  one declaring `Transfer-Encoding`, which the client sends beside a `Content-Length` of its own and
  servers refuse, or a name beginning `Proxy-`, which it drops without a word where no plain-HTTP
  proxy is in use (Java 11, 17 and 21).
- **A client holding an `authenticator` is refused** when the `JdkTransport` is built, a
  `RefusedException` naming it. With one, set for a proxy's password alone, the client dropped the
  `Authorization` the runtime wrote, so a call went out with no credential (Java 17 and 21), and
  gave an `IOException` for a 401 with no `WWW-Authenticate`, which is then no status of the API's
  (11, 17 and 21). A caller behind a proxy that asks for a password gives the client a `Transport`
  over another library.
- **A base URL's user and password are sent by the runtime.** The client drops them (Java 11 and
  21), so the runtime takes both out of the URL, percent-decodes each as UTF-8, as `getUserInfo`
  does, and writes `Authorization: Basic`, unless the auth step writes that header.
- **A host `java.net.URI` does not read as one is refused**, such as `api_v1.example.com`, whose `_`
  it takes for a registry's name ("unsupported URI"). So on this target a base URL or a redirect
  naming such a host is a `TransportException`, as is one whose host ends in a `.` over `https`
  ("cannot have the trailing dot"), and a caller who has one gives the client a `Transport`.
  `getHost` and `getUserInfo` are null for it, so the runtime reads both from the raw authority, and
  never takes two such hosts for one origin.
- **A query alone keeps the request's path.** `java.net.URI` resolves `?cursor=2`, and an empty
  reference, against `/v1/things` as `/v1/`, as RFC 2396 had it, where RFC 3986 and every other
  target keep `/v1/things` (Java 11 and 21). So the runtime puts the path in first, for a reference
  with neither an authority nor a path, and a `/` for a request with none, which Java 11 leaves out
  (`login` against `https://other.example` is `https://other.examplelogin`). It percent-encodes each
  character `java.net.URI` refuses, a `|` in a cursor among them, and each byte past ASCII, which
  the client hands over as Latin-1 and would send encoded twice.
- **It sends a request again by itself.** It sends a `GET` or a `HEAD` once more where the
  connection closes with no byte of a response (Java 11, 17 and 21), on Java 11 one its caller has
  cancelled among them. No setting of a client turns this off, so `MaxAttempts` and an `attempt`
  event count what the runtime asked for, which the package's documentation says, and a caller who
  needs the exact count gives the client a `Transport`. Each time it subscribes to the body's
  publisher anew, so the publisher of a stream its caller writes fails a second subscription, and
  the call with it, and never sends the rest of a stream as the whole.
- **An empty array a source gives is skipped.** The client writes an empty buffer as the chunk that
  ends the body: of `ab`, an empty array and `c`, a server read `ab`, answered 200, and took the
  rest for its connection's next request (Java 11 and 17; 21 sends it whole). So the publisher asks
  the source again, and its `null` alone ends the body. The runtime closes a source once the call
  has ended, however it ends, and with it the `InputStream` it was built over, without the call
  waiting for it, since a `URL`'s stream waits in `close()` for a read under way: 2.8 s, until its
  server sent more (Java 11, 17 and 21). What `close()` throws decides nothing and is shown nowhere.
- **What it gives back is not all a response.** Where a proxy answers a tunnel with a 407 the
  response's body is null, which the runtime reads as empty; any other refusal, a chunked response
  with trailers, a 204 stating a length past 0 or chunks, and a head past 384 KB is a transport's
  failure on every version. Java 11 hands over a header's byte past ASCII as U+FF00 and the byte,
  `é` sent as UTF-8 reading as U+FFC3 U+FFA9, where 17 and 21 give U+00C3 U+00A9, so the runtime
  keeps each character's low byte.
- **It neither asks for a coding nor undoes one**, so the runtime does both ([a compressed
  response](../../operations/returns.md)), over `GZIPInputStream` for a body it holds whole and, for
  a stream sent so unasked, an `Inflater` fed each chunk as it arrives, since the first reads by
  blocking a thread: a body sent gzipped reached the decoder as it was without that.
- **It takes a header value it cannot write**: `é` in a credential was sent as `?`. So the runtime
  refuses a credential no header takes, naming the scheme alone, and an empty `User-Agent` is sent
  as an empty field, so `UserAgent.Template` set to `""` is [a setting that cannot
  apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply).
- **Its failures quote what they were given**, a URL or a header's value, so none reaches a caller
  ([a transport's failure](errors.md#a-transports-failure)).

Ktor's client and OkHttp were weighed. The runtime does its own redirects, timeouts, retries and
codecs, so a JVM caller would gain a dependency whose release has to agree with one of their own,
and one thing the JDK's client cannot do. **That client gives no response while a request is still
being written**, over HTTP/1.1 or HTTP/2, so an upload answered early, with a 413 say, is answered
to its caller once its source has given its last, and of a stream both sides write, a caller that
reads before it has ended its own side waits until it ends it (Java 11, 17, 21 and 25).
`Timeout.Idle` therefore bounds a source that gives nothing here, as it does a read, or an upload
whose source had stalled would end at no bound; Ktor's CIO engine gave the response. The target
reports such an operation once, as `emitters/kotlin-jvm/half-duplex`, and a caller that needs both
sides open hands the client a `Transport` that allows it. OkHttp would serve an Android app as well.
A caller who wants either wraps it in a `Transport`.

A caller's `Transport` returns once the response's head has arrived, follows no redirect, and reads
`currentCoroutineContext()` for what [the hook](#the-client) returned.

## Timeouts

The runtime times each attempt, and each read or write of a body it does not buffer, with
`withTimeoutOrNull`, whose null is its own bound passing and no other, its block handing back what
was read in a value of its own, since a read's null is the body's end, and sets no timeout of the
HTTP client ([runtime policy](../../contract/runtime-policy.md#what-a-layer-writes)).

**No step of a call waits for a thread the program may hold.** A Java caller's `runBlocking`
([below](#java-callers)), a parallel stream or a coroutine that blocks can hold each thread of
`Dispatchers.Default`, of `Dispatchers.IO` or of the common pool, and a call waiting for one of them
then neither returned nor timed out (kotlinx.coroutines 1.10.2, Java 11, 17 and 21). So, but for a
failure, which the JDK hands over on the common pool alone ([the transport](#the-transport)):

- the runtime's timers run under a dispatcher of its own, a `Dispatchers.IO.limitedParallelism(16)`,
  which no one else's threads fill, and which keeps the real clock where a test's keeps a virtual
  one;
- an `InputStream` is read, an `OutputStream` written and a source closed on daemon threads the
  runtime starts for them and keeps for the next;
- what the caller wrote, an `Authenticator`, a `Transport`, a `BodySource` and the hook, runs in the
  context the hook returned, its dispatcher included and its `Job` not, so it holds its own caller's
  thread and none of the runtime's: 16 `Authenticator`s that each blocked on a token call of the
  SDK's otherwise held all 16.

Catching `withTimeout`'s `TimeoutCancellationException` would take a caller's bound for the
runtime's: a caller's own `withTimeoutOrNull(200) { … }` around a call then threw the runtime's
`TimeoutException` and gave no null (kotlinx.coroutines 1.10.2). The JDK's own `HttpRequest.timeout`
ends with the response's headers: under one of 200 ms a body that never ended was still being read
two minutes later. A read of an open body under `withTimeout(300)` failed at 303 ms, and the server
saw the connection close 3 ms after the runtime closed it (Java 21). T-37 holds this section.

## The client

The client's settings ([the client](../../operations/client.md)) are functions of its builder,
`baseUrl`, `server`, one per server variable, `transport`, `hook`, `application(name, version)` for
the caller's product in the `User-Agent`, one per auth scheme and one per [client
setting](../../operations/client.md#client-settings) among them: `Client { apiToken(token);
maxPages(100) }`. They are functions and no properties, as a model's are, since a property would
hand back a credential it was set to. A [client setting](../../operations/client.md#client-settings)
is one more, `accountId("…")`, and the request type's property for it is nullable, null taking the
client's. `transport(t)` replaces what sends a request, a scheme's option that takes the caller's
code takes an `Authenticator` ([auth](../../operations/auth.md#where-a-credential-can-be-read)), and
`hook { context, event -> context }` takes the hook its events go to ([what an event
holds](../../contract/runtime-policy.md#what-an-event-holds)).

The policy's members a caller sets ([runtime
policy](../../contract/runtime-policy.md#what-a-layer-writes)) are functions too: `maxAttempts`,
`backoff`, `throttledBackoff`, `maxRedirects`, `requestTimeout`, `idleTimeout`, `maxBody`,
`autoPageDelay`, `maxPages`, `pollBackoff` and `maxPolls`. A backoff is the runtime's
`Backoff(initial, multiplier: Int, max, jitter: Int)`, its ratios in thousandths. **A duration is
`java.time.Duration`**, as an event's `wait` and `elapsed` are. It is what a JVM program's
configuration holds, and it holds neither a year nor a month, so no setting has to refuse one.
`kotlin.time.Duration` reads better in Kotlin, `30.seconds`, and is a value class, so each function
taking one has a name Java cannot call (`requestTimeout-LRDsOJo`). A caller holding one writes
`toJavaDuration()`.

The builder's `build()` and `withOptions` refuse a client by throwing a `RefusedException` naming
the setting: a value outside its range, and a duration that is no whole number of milliseconds.
`client.withOptions { maxPages(100) }` builds a client holding the client's settings with those
replaced, sending through its `Transport`, or the one a `transport(t)` in the block gives, and
counting its calls in the client's `Event.Call`. Its name is reserved among the client's members
([naming](naming.md#reserved-names)).

## Java callers

The surface is Kotlin's, and Java reaches all of it but the operations directly, and but for a shape
that is a `typealias`, which Java writes as the type it names, and a group or a method named for a
Java keyword, which the golden spec has none of. A `suspend` function is one with a `Continuation`
parameter to Java, which `kotlinx.coroutines` bridges in one call:

```java
IamResponseSingleAccount r = BuildersKt.runBlocking(EmptyCoroutineContext.INSTANCE,
    (scope, k) -> client.getAccounts().accountsAccountDetails(id, k));
CompletableFuture<IamResponseSingleAccount> f = FutureKt.future(GlobalScope.INSTANCE,
    EmptyCoroutineContext.INSTANCE, CoroutineStart.DEFAULT,
    (scope, k) -> client.getAccounts().accountsAccountDetails(id, k));
```

A Java program built and run so constructed a client and models through their builders, called both
operations, and caught a `NotFoundException` (Kotlin 2.4.0, Java 21). So the target generates no
blocking twin, which would double each client's methods for a caller who can write that. A rule here
that keeps Java's way open costs a Kotlin caller nothing, and is stated where it is made: exceptions
Java can catch ([failures](errors.md)), and no value class of the SDK's own in a signature. Kotlin's
unsigned integers are value classes, so Java cannot read a property typed as one (`getN-s-VKNKU`),
which the golden spec has 10 of (spec @5b7e5e40, morphic @dafb5a08).

## Operations the API sends

A service's receiver ([operations the API sends](../../operations/inbound.md)) is a class `Receiver`
built as [the client](#the-client) is, `Receiver { signingKey(key); verify { request, check -> … }
}`, its builder holding a function for each scheme its operations name that the receiver can
compare, `verify`, which takes the caller's check, an `(InboundRequest, InboundCheck) -> Boolean`,
and `allowUnauthenticated()`, stating that an operation declaring no security, or an alternative
naming no scheme, admits any sender, each unset by default. A constructor taking each was refused: a
webhook added under a new scheme changed its signature, and a compiled caller failed
(`NoSuchMethodError`). A response type is built as a
[model](models.md#the-model-class-and-its-builder) is. A scheme named as either takes the escape
([naming](naming.md#the-escape)).

The check is handed the runtime's `InboundCheck(operation, alternative, scheme, scopes)`: the parse
method as the SDK names it, the alternative's place in the operation's `Auth`, from 0, the name the
document gives the scheme, null for an alternative naming none, and the scopes that use requires of
it. A parse method takes the runtime's `InboundRequest(method, target, headers, body: ByteArray,
peerCertificates: List<X509Certificate>)`, since Kotlin has no request type every server hands over:
the target is the path and query as received, and the certificates are of the type a servlet
container hands over, the client's first and none where the server exposes none. It returns the
request type, throwing the runtime's `InboundException(scheme: String?)` on a refused check, the
scheme null for an alternative naming none, a `DecodeException` on a body that does not decode, and
a `RefusedException` on [any other refusal](../../operations/inbound.md#reading-the-request).

The caller's server reads the body, so it holds the body to the bound, which the receiver states as
`maxBodyBytes`, the largest of its operations' bounds: the server reads one byte past it and no
further, and each parse method refuses a body longer than its own operation's bound. With Kotlin
2.4.0 on the JDK's `HttpServer`, a handler reading `readNBytes(maxBodyBytes + 1)` held 1,025 bytes
of a 64 MiB body sent to a bound of 1,024 and answered 413, where one reading the whole body held
all 64 MiB before the receiver refused it. Handing the receiver a function to read the body through
was rejected: a coroutine server reads a body by a suspending call, which a plain function cannot
make.

A receiver given no key for a query `api_key`, or no setting for an operation declaring no security,
refused the request. A response type's `encode()` returns the runtime's
`OutboundResponse(status, headers, body)`, which the caller's server writes. T-71 holds this
section.

## Stability

The runtime declares `@AlphaApi` and `@BetaApi`, each a `@RequiresOptIn` annotation, at level
`ERROR` for `alpha` and `WARNING` for `beta`, and each method an operation lowers to, its
`WithResponse` method among them, carries its tier's ([stability](../../operations/stability.md)). A
caller acknowledges an `alpha` call with `@OptIn(AlphaApi::class)`, and a `beta` one compiles with a
warning until it does. The KDoc says the tier and what it means as well, in a paragraph after its
summary, for a Java caller, whose compiler reads no opt-in, and for the docs.
