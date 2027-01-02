# Operations in TypeScript

## The client

```ts
const client = new Client({ auth: { api_token: token } });
const page = await client.accounts.accountsListAccounts({ per_page: 50 });
```

`Client` has a member for each group, and a group's class a method for each operation and a member
for each group nested in it, `client.accounts.members`, whose class is named by both,
`AccountsMembersClient`. A standalone function per operation was weighed: a bundler can drop each
function a program does not call, and a class it keeps whole. A class per group keeps most of that
gain and is what an editor completes ([what a caller
reaches](overview.md#what-a-caller-reaches-of-the-runtime)).

The settings ([the client](../../operations/client.md)) are one object, `ClientOptions`: `auth`,
`server` and its `variables`, `baseURL`, `transport`, `hook`, `application`, the caller's `{ name,
version }` for the [`User-Agent`](../../contract/runtime-policy.md#what-a-layer-writes), a member
per [client setting](../../operations/client.md#client-settings), and one per policy member a caller
sets, `maxAttempts`, `requestTimeout`, `idleTimeout`, `maxPages` and the rest of [the
list](../../contract/runtime-policy.md#what-a-layer-writes). A duration is a number of milliseconds.
`client.withOptions({ … })` returns a client holding the same settings with those replaced.

- **`transport`** is `(url: string, init: RequestInit, context: unknown) => Promise<Response>`,
  `fetch` by default, so a wrapper is a function calling the one it replaces.
- **`hook`** is `(event: runtime.Event, context: unknown) => unknown`. Its `context` is the one the
  call was given, until a hook returns `{ context }`, another for the next event and `transport`.
  The runtime awaits what the hook returns, and anything else leaves the context as it was, such as
  the count an `event => events.push(event)` gives.

## The request type

An operation's inputs follow [the shared default](../../refine/requests.md): path parameters
positional, in the URI template's order, then one object, then the call's options:

```ts
accountsUpdateAccount(
  accountId: string,
  params: AccountsUpdateAccountParams,
  options?: runtime.CallOptions,
): Promise<IamResponseSingleAccount>;
```

- `<Operation>Params` holds every other input, each under its wire name, and the body under `body`.
  Two inputs of one wire name in two locations take a collision's suffix, and an input named `body`
  is `body_`; the golden spec has neither. The method takes `params` as optional where nothing in it
  is required, and not at all where it would be empty. An input no style arranges ([values as
  text](../../refine/text.md#a-value-no-style-arranges)) is a `string`, or a list of pairs,
  `[string, string][]`, where its position carries pairs.
- `CallOptions` holds what is set for one call: `signal`, and `context`, which the hook and
  `transport` are handed. It is there on every method from the first generation, so a member added
  to it breaks no caller.
- A form or multipart body gives its fields to `params` in `body`'s place, a file being a
  `runtime.File`, the web's `Blob`, whose `type` is its media type, or a `File`, which holds a
  `name` too. The runtime writes a multipart body itself, as one `Blob` of its parts under a
  boundary of its own: `FormData` gives a part either a file name or no `Content-Type`, so the JSON
  `metadata` of a Worker's upload went out as a file named `blob`, which a server reading fields did
  not find, and it writes each line feed of a string part as two characters (Node.js 22.24.0). On
  Bun a `Blob` made over a file's holds none of its bytes, so a `Bun.file(path)` part went out empty
  and the call succeeded (1.4.5): where the whole's `size` is not the sum of its parts', the runtime
  reads each file part's `arrayBuffer()` first. A part's name is a `File`'s alone, since a
  `Bun.file`'s is its whole path. A body that is a map is under `body`, as any whole body is, and
  the entries of a catch-all beside a form's members are under `entries`, an input of that name
  taking a trailing underscore. A body that is bytes whole, a file or a stream the caller writes, is
  a `runtime.File`, a `runtime.Source<Uint8Array>` or the web's `ReadableStream<Uint8Array>`,
  whichever the caller has. The last is named for itself, since a caller whose `lib` is TypeScript
  5.9's `dom` has one that is no `AsyncIterable`, a response's `body` among them, and the runtime
  reads it through `getReader()`.

A method's body is one call. It hands the runtime the operation's record, data that says how the
request is built:

```ts
const accountsUpdateAccountOperation: internal.Operation = {
  name: "accounts.accountsUpdateAccount",
  method: "PUT",
  path: "/accounts/{account_id}",
  body: { mediaType: "application/json", required: true },
  auth: [["api_token"], ["api_email", "api_key"]],
  returns: "json",
};
```

So an operation's constant, a declaration the method's body record names ([the target
AST](overview.md#the-target-ast)), prints as an object literal. The runtime sends the inputs a
record names and no other.

## Cancellation and timeouts

`options.signal` ends a call at any point, a wait between attempts included. The method then rejects
with the signal's own `reason`, which is the caller's value and no failure of the runtime's. The
runtime ends a body the caller was writing itself, whenever the call ends, or where the response is
handed over unread, a stream or a file, once that does: it aborts the attempt's controller, gives
`fetch` no more and calls the source's `return()`, or its reader's `cancel()`, whose own failure is
shown nowhere. It never errors the request's stream, since an abort after that rejects a promise
nobody holds, which ends the caller's process (Node.js 22.24.0). It hands `fetch` a copy of each
chunk, since a source may fill one buffer again, in pieces of 64 KB, since `fetch` takes one of any
size at once and says nothing of what it has sent: left to `fetch`, an endless source was still
being read 300 ms after its call was aborted, and its `finally` never ran (Node.js 22.24.0).

A timeout is the runtime's: a timer and an `AbortController` per attempt, both released when the
attempt ends. It rejects with a `TimeoutError`. Node.js's `fetch` has three bounds of its own: 10 s
to connect, 300 s without a response's head and 300 s without a body's next byte, the last counted
while the caller works on what it has read too. The runtime makes each a `TimeoutError`, by its code
(`UND_ERR_CONNECT_TIMEOUT`, `UND_ERR_HEADERS_TIMEOUT` and `UND_ERR_BODY_TIMEOUT`, 22.24.0), and the
client's documentation says that on Node.js a response whose head takes 300 s, and a stream quiet
for 300 s, whatever its reader is doing, each end. A configured `Timeout.Request` or `Timeout.Idle`
past 5m is therefore reported as [a setting that cannot
apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply). A client's option past it is
taken, since a `transport` of its own may hold to it, and its documentation says that Node.js's
`fetch` does not. Joining the two signals with `AbortSignal.any` would raise the browser floor and
leave the runtime to guess which one fired.

## Redirects

The runtime asks `fetch` for `redirect: "manual"` and follows each redirect as [runtime
policy](../../contract/runtime-policy.md#the-canonical-vocabulary) says. Node.js, Bun, Deno and
workerd gave it the status and the `Location`. `Headers` gives a `Location` holding UTF-8 a
character for each byte, so the runtime reads its bytes back before it resolves it (`/é` was
requested as `/%C3%83%C2%A9`, Node.js 22.24.0).

**A browser does not.** Chromium 159 answered with a response of type `opaqueredirect` and status 0,
which says nothing of where it leads. The runtime rejects such a call with a `TransportError` whose
`causes` is `["Redirect"]`. Letting the browser follow it was weighed: the browser then chooses
which headers go to the next origin, and a key in a header of the API's own could be one.

## Platform restrictions

What `fetch` does otherwise than the shared rules ask, and a form that kept them ([what
binds](../../contract/runtime-policy.md#http-library-differences)):

- **`User-Agent` and `Cookie`.** Chromium 159 dropped both without an error, and Node.js 22.24.0
  sent both. So in a browser a cookie parameter, and an `api_key` in a cookie, are the browser's to
  send, and `Telemetry.ClientHeader` names the client.
- **A base URL holding a user and a password.** `fetch` refuses it, and its message quotes the URL
  whole. The runtime takes both out of the URL and sends them as `Authorization: Basic`, unless the
  auth step writes that header.
- **Methods and headers `fetch` does not send.** It refuses a `GET` or a `HEAD` holding a body, a
  `CONNECT` and a `TRACE`, so an operation of one gets no method and is reported as
  `emitters/typescript/unsupported-binding`. Of a header parameter, Node.js's refuses `Expect`,
  `Transfer-Encoding`, `Upgrade`, `Keep-Alive` and a `Connection` of any value but `close` and
  `keep-alive`, which it drops over HTTP/2, and sends its own `Host` with nothing said, so an
  operation declaring one is reported as `emitters/typescript/unsupported-header`, and its method
  takes no such input. A `Content-Length` is [held to the length of the
  body](../../refine/requests.md#the-body), a stream's too. One that disagrees with a body the
  runtime holds, a string, a `Blob` or bytes, is a `RefusedError`, compared before anything is sent:
  given one shorter than such a body, Node.js's `fetch` sent nothing and never ended (22.24.0). A
  browser refuses more, `Content-Length` among them, and says nothing, and Deno sends a stream
  chunked whatever length it states (2.9.10). Node.js's also adds `accept: */*`, `accept-encoding`,
  `accept-language: *`, `connection: keep-alive`, `sec-fetch-mode: cors` and, beside a conditional
  header, `cache-control: no-cache` and `pragma: no-cache`, and a `Sec-Fetch-Mode` parameter is
  reported with the others.
- **In a browser an upload from a source is read whole and sent as a `Blob`**, within
  `Timeout.Request`, as any body the runtime holds is. Firefox before 162 sends a stream as the text
  `[object ReadableStream]` and says nothing, Safari before 27.3 refuses one, and Chromium fails one
  over HTTP/1.1. A browser is a `navigator.userAgent` beginning `Mozilla/`, as no other platform's
  does.
- **An upload is held in memory.** Node.js's keeps each byte of one until its call ends, 755 MB of
  750 (22.24.0), and sends a request's head with the first of them. The client's documentation says
  so, and that a caller sending more than its memory holds gives the client a `transport` over
  `node:http`.
- **A head it does not read.** One past 16 KB, and a `100 Continue` no request asked for, each reach
  the runtime as a closed connection does (`UND_ERR_HEADERS_OVERFLOW`, `UND_ERR_SOCKET`, 22.24.0), a
  transport's failure.
- **Two statuses and some ports.** `fetch` answers a 407 itself, as a failure with no status, which
  the runtime gives as a `TransportError`, and sends a request answered 421 once more by itself, a
  `POST` among them. It refuses the ports the web blocks, 6000 and 10080 among them, with no reason
  given, so a base URL on one is refused when the client is built.
- **An empty `User-Agent`.** Node.js sends `node` where no such header is set, so
  `UserAgent.Template` set to `""` is [a setting that cannot
  apply](../../contract/runtime-policy.md#a-setting-that-cannot-apply).
- **Environment variables.** A browser has none, so there `Timeout.RequestEnvVar` and
  `UserAgent.AgentEnvVars` read as unset.

One generation serves every platform, so the target reports what Node.js cannot honor and no more,
and the client's documentation says what a browser does.

## Pagination

A paged operation has its own method, returning one page, and a second, named by its words and
`pager` ([pagination](../../operations/pagination.md)):

```ts
for await (const account of client.accounts.accountsListAccountsPager({ per_page: 50 }).items()) {
  …
}
```

`Pager<Item, Page>` is an interface of the runtime's whose `items()` and `pages()` each return an
`AsyncIterable`. Nothing is sent until one is read, each read starts a walk of its own, and a loop
that breaks fetches no further page. A walk's numbers are `bigint`s inside the runtime, so a page or
an offset is exact at any size.

`pages()` gives each page as the response's whole body.

## Streaming

A stream's method returns `Promise<runtime.Stream<T, H>>`, resolved once the response's head has
arrived. `Stream` is an `AsyncIterable<T>` with `headers: H`, the response's declared headers, and
`close()`, which a loop calls when it ends or breaks. It declares no `Symbol.asyncDispose` ([the
language floor](overview.md#the-language-floor)). The runtime reads the body through its
`getReader()`, since Safari iterates a `ReadableStream` only from 27. `Timeout.Idle` is a timer that
runs while a read waits for bytes, and not while the caller works on the last. A client stream takes
a `runtime.Source<T>`, an `AsyncIterable<T>`, in `params.body`, which needs `fetch`'s streaming
request body and was not measured. An element that reads the frame's fields (`FrameMembers`) is
built by the runtime from the operation's record, which names each field the element holds and, for
each variant its `event` picks, whether `data` is JSON or text. No compiler marks a variant's event
terminal, and a stream that has one ends with its body, reported as
`emitters/typescript/unsupported-terminal-variant`, since no variant is chosen. T-24 holds the rest.

## Auth

`ClientOptions.auth` has a member for each scheme, spelled as the document names the scheme, holding
a `Credential`: a string, or a function returning one or a promise of one, called for each attempt.
That function is where a caller refreshes a token. An `http_basic` scheme takes
`{ username, password }`. A scheme the runtime cannot apply, an unresolved one among them, takes an
`Authenticator`:

```ts
type Authenticator = (request: {
  method: string;
  url: URL;
  headers: Headers;
  body: string | Blob | undefined;
  setQuery(name: string, value: string): void;
}) => void | Promise<void>;
```

It writes into `headers`, and into the query by `setQuery`, which takes out any pair of that name,
where `url.searchParams` writes the whole query again with `+` for each `%20`, last ([where a
credential can be read](../../operations/auth.md#where-a-credential-can-be-read)). A credential
holding a character no header takes is refused with the scheme's name alone, where `fetch`'s own
error quotes the value.

## Stability

An `alpha` or `beta` operation's documentation gives its tier a paragraph after the summary,
`Beta: breaking changes are possible but not expected.`
([stability](../../operations/stability.md)). TypeScript has no annotation a caller must accept.

## Operations the API sends

A service's receiver ([operations the API sends](../../operations/inbound.md)) is a class
`Receiver`, built from `{ auth, verify, unauthenticated }`, with `parseZoneCreated(request:
runtime.InboundRequest, peer?: { certificates: Uint8Array[] }): Promise<ZoneCreatedRequest>` for
each. `verify` is the caller's check, `(request: runtime.InboundRequest, body: runtime.Bytes, check:
runtime.InboundCheck) => boolean | Promise<boolean>`, and an `InboundCheck` holds the `operation`,
the `alternative`'s place, the `scheme` and its `scopes`, as
[Go's](../go/operations.md#operations-the-api-sends) does, and the `certificates` of `peer`, the
client's first, in DER, since a `Request` holds none. It takes the web's `Request`, which Deno, Bun,
Workers and the frameworks over them hand a handler, and reads its body once, as bytes, through
`getReader()` and no further than the chunk that passes the bound, since a stream gives a chunk
whole. The check is handed those bytes, since a signature covers them and decoding first drops a
byte-order mark and replaces what is not UTF-8, and they are decoded for `JSON.parse` after it. A
response type has `toResponse(): runtime.OutboundResponse`, the web's `Response`. A caller on
Node.js's own `http` server builds the `Request` first. The golden spec sends no operation, and none
of this was measured. T-71 holds it.
