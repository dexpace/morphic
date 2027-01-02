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
and any other is a stream its caller writes, whose length the runtime reads off a `FileInputStream`
as what its channel has left, where it has one that gives a position ([a stated
length](../../refine/requests.md#the-body)). A file part is the runtime's `FilePart(source, name,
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
interface BodySource : AutoCloseable {           // closed once the call has ended, and with it
                                                 // the InputStream it was built over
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
HttpClient.Builder = HttpClient.newBuilder())`, public, so a caller's `Transport` wraps one, and a
client certificate, or a proxy that asks for no credential, is set on the builder it is given; what
follows is set over whatever that builder holds. The runtime reads a body through the client's
publisher, asking for the next bytes only when `read` is called, so neither a slow server nor a slow
caller holds a thread. `TransportRequest.body()` gives the bytes the runtime holds, which a signer
reads and a redirect sends again, and `source()` what a `Transport` sends: a new one at each call,
but for a stream its caller writes, which is given once.

What the client does otherwise than the shared rules ask, and what the runtime does of it ([what
binds](../../contract/runtime-policy.md#http-library-differences)), each
seen on Java 11, 17 and 21 but where it names one:
- **Redirects are the runtime's** ([runtime
  policy](../../contract/runtime-policy.md#the-canonical-vocabulary)), so the client is built with
  `Redirect.NEVER`.
- **Every request is sent as HTTP/1.1**, a connection for each call in flight. Over HTTP/2, its
  default, the client fails a call past the server's limit on concurrent streams unsent, saying so
  in its message alone: 50 of 150 calls at once to a server allowing 100, a `POST` among them. Over
  HTTP/1.1 all 150 were answered, and 1,000 at once in 2 s. A caller who wants HTTP/2 gives the
  client a `Transport`.
- **A `GET` with no body is built by `GET()`.** Built by `method("GET", noBody())` it carries
  `Content-Length: 0`, as either does on Java 11.
- **Ending a call ends its exchange.** The wait cancels the client's future with `cancel(true)`,
  where `await()` of `kotlinx.coroutines` cancels with `false` and left the connection open; it
  cancels the response's `Subscription`, or closes a response handed over as it ends, and fails the
  publisher of a body still being written (`onError`). A call that has read its response whole
  cancels nothing: the future may not be done yet, and cancelling it closed a connection another
  call had taken, in 33 of 3,000 calls on Java 21 and 18 on 17. On Java 11 the connection to a
  server that has sent nothing stays open all the same.
- **It completes its future on the common pool**, whatever executor it has, and a program that holds
  that pool, as a parallel stream can, then held a response that had come. So the transport takes
  the status, the headers and the body's publisher where the client calls the `BodyHandler`, on its
  own executor, and the future for a failure and a 407 alone, out of its `CompletionException`. Each
  of those waits for that pool, as the package's documentation says.
- **Five headers are the client's own**, `Connection`, `Content-Length`, `Expect`, `Host` and
  `Upgrade` ("restricted header name"). A `Content-Length` parameter is the length the body's
  publisher states, [held to](../../refine/requests.md#the-body), one stating 0 sent as no body,
  since a publisher takes no length of 0; the golden spec declares one, on the upload of an object
  (spec @490dda2e). An operation declaring another of the five is reported as
  `emitters/kotlin-jvm/unsupported-header`, and its method takes no such input. So is one declaring
  `Transfer-Encoding`, which the client sends beside a `Content-Length` of its own and servers
  refuse, or a name beginning `Proxy-`, which it drops without a word where no plain-HTTP proxy is
  in use.
- **A client holding an `authenticator` is refused** when the `JdkTransport` is built, a
  `RefusedException` naming it. With one, set for a proxy's password alone, the client dropped the
  `Authorization` the runtime wrote (Java 17 and 21), and gave an `IOException` for a 401 with no
  `WWW-Authenticate`. A caller behind a proxy that asks for a password gives the client a
  `Transport` over another library.
- **A base URL's user and password are sent by the runtime.** The client drops them, so the runtime
  takes both out of the URL, percent-decodes each as UTF-8 and writes `Authorization: Basic`, unless
  the auth step writes that header.
- **A host `java.net.URI` does not read as one is refused**, such as `api_v1.example.com`, for its
  `_`, and over `https` one ending in a `.`. So on this target a base URL or a redirect naming such
  a host is a `TransportException`, and a caller who has one gives the client a `Transport`.
  `getHost` and `getUserInfo` are null for it, so the runtime reads both from the raw authority, and
  never takes two such hosts for one origin.
- **The runtime resolves a reference as RFC 3986 does.** `java.net.URI` resolves `?cursor=2`, and an
  empty reference, against `/v1/things` as `/v1/`, so the runtime puts the path in first, and a `/`
  for a request with none, which Java 11 leaves out. It percent-encodes each character
  `java.net.URI` refuses, a `|` in a cursor among them, and each byte past ASCII, which the client
  would send encoded twice.
- **It sends a request again by itself**, a `GET` or a `HEAD`, where the connection closes with no
  byte of a response, on Java 11 one its caller has cancelled among them. No setting of a client
  turns this off, so `MaxAttempts` and an `attempt` event count what the runtime asked for, which
  the package's documentation says. Each time it subscribes to the body's publisher anew, so the
  publisher of a stream its caller writes fails a second subscription, and the call with it.
- **An empty array a source gives is skipped.** The client writes an empty buffer as the chunk that
  ends the body, and a server took the rest for its connection's next request (Java 11 and 17). So
  the publisher asks the source again, and its `null` alone ends the body.
- **What it hands back is made whole.** Where a proxy answers a tunnel with a 407 the response's
  body is null, which the runtime reads as empty, and Java 11 hands over a header's byte past ASCII
  as U+FF00 and the byte, of which the runtime keeps the low byte, as 17 and 21 give it.
- **It neither asks for a coding nor undoes one**, so the runtime does both ([a compressed
  response](../../operations/returns.md)), over `GZIPInputStream` for a body it holds whole and, for
  a stream sent so unasked, an `Inflater` fed each chunk as it arrives.
- **It takes a header value it cannot write**: `é` in a credential was sent as `?`. So the runtime
  refuses a credential no header takes, naming the scheme alone, and an empty `User-Agent` is sent
  as an empty field, so `UserAgent.Template` set to `""` is [a setting that cannot
  apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply).
- **Its failures quote what they were given**, a URL or a header's value, so none reaches a caller
  ([a transport's failure](errors.md#a-transports-failure)).
- **It gives no response while a request is still being written**, so an upload answered early, with
  a 413 say, is answered to its caller once its source has given its last, and of a stream both
  sides write, a caller that reads before it has ended its own side waits until it ends it. The
  target reports such an operation once, as `emitters/kotlin-jvm/half-duplex`, and a caller that
  needs both sides open gives the client a `Transport` that allows it.

Ktor's client and OkHttp were weighed. The runtime does its own redirects, timeouts, retries and
codecs, so a JVM caller would gain a dependency whose release has to agree with one of their own for
that last item alone. A caller who wants either, as an Android app may OkHttp, wraps it in a
`Transport`.

A caller's `Transport` returns once the response's head has arrived, follows no redirect, and reads
`currentCoroutineContext()` for what [the hook](#the-client) returned.

## Timeouts

The runtime times each attempt, and each wait for a byte of a body it does not buffer, with
`withTimeoutOrNull`, whose null is its own bound passing and no other, its block handing back what
was read in a value of its own, since a read's null is the body's end. It sets no timeout of the
HTTP client ([runtime policy](../../contract/runtime-policy.md#what-a-layer-writes)). Catching
`withTimeout`'s `TimeoutCancellationException` would take a caller's bound for the runtime's: a
caller's own `withTimeoutOrNull(200) { … }` around a call then threw the runtime's
`TimeoutException` and gave no null. The JDK's own `HttpRequest.timeout` ends with the response's
headers: under one of 200 ms a body that never ended was still being read two minutes later.

**A call runs on threads of the runtime's own**: a pool of daemon threads that grows as calls need
one, and one thread more for its timers. It resumes its caller under the caller's own dispatcher. A
program can hold every thread of `Dispatchers.Default`, of `Dispatchers.IO`, of the common pool or
of kotlinx's own timers, through a Java caller's `runBlocking` ([below](#java-callers)), a parallel
stream, or a coroutine that blocks, and a call waiting for one of them neither returned nor timed
out.

**What may block is a job of its own there**, which a call that is cancelled or timed out does not
wait for: a read of an `InputStream`, a write to an `OutputStream`, a source's `close()`, and what
the caller wrote, an `Authenticator`, a `Transport`, a `BodySource` and the hook, each in the
context the hook returned but for its dispatcher and its `Job`. With every pool a program shares
held, a call returned in 26 ms and one to a silent server failed at its bound of 500 ms; and 40
calls at once, from each of `Dispatchers.Default`, `IO` and `Unconfined`, whose `Authenticator`s
each blocked on a call of the SDK's, all returned (Java 11 and 21, kotlinx.coroutines 1.10.2). T-37
holds this section.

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
    Dispatchers.getUnconfined(), CoroutineStart.DEFAULT,
    (scope, k) -> client.getAccounts().accountsAccountDetails(id, k));
```

A Java program built and run so constructed a client and models through their builders, called both
operations, and caught a `NotFoundException` (Kotlin 2.4.0, Java 21). `Dispatchers.getUnconfined()`
starts the call on the thread that asks, where an empty context waits for one of
`Dispatchers.Default`. So the target generates no blocking twin, which would double each client's
methods for a caller who can write that. A rule here that keeps Java's way open costs a Kotlin
caller nothing, and is stated where it is made: exceptions Java can catch ([failures](errors.md)),
and no value class of the SDK's own in a signature. Kotlin's unsigned integers are value classes, so
Java cannot read a property typed as one (`getN-s-VKNKU`), which the golden spec has 10 of (spec
@5b7e5e40, morphic @dafb5a08).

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
