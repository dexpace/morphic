# Operations in Go

## The request type

Go's request type ([request shaping](../../refine/requests.md)) is a `<Operation>Params` struct. An
input no style arranges ([values as text](../../refine/text.md#a-value-no-style-arranges)) is a
`string` field, or a `[][2]string` of names and values where its position carries pairs, a pair
whose name the input does not own being the call's `error` return, naming the input, nothing sent. A
form or multipart body gives the struct a field for each of its members in place of one holding the
body, a caller writing `UploadParams{File: runtime.File{Name: "a.js", Body: f}, Title: &t}` ([the
body](../../refine/requests.md#the-body)). `runtime.File` holds a `Name`, a `ContentType` and a
`Body`, an `io.Reader`. Any other body is the field `Body`, held by value where the body is required
and by its [optional form](models.md#optionality) where it is not, and a parameter of that name
yields to it.

A choice among parameters adds no field and no type, and is checked as a constraint is ([request
shaping](../../refine/requests.md)).

**Four headers are `net/http`'s own.** It writes no `Host`, `Content-Length`, `Transfer-Encoding` or
`Trailer` from a request's header map, and says nothing. So a `Host` parameter is the request's
`Host`, and a `Content-Length` one its `ContentLength`, [held to the body's
length](../../refine/requests.md#the-body), and for 0, which `net/http` reads beside a body as
unstated, the body `http.NoBody`. The golden spec declares one, on the upload of an object (spec
@490dda2e). An operation declaring either of the others is reported as
`emitters/go/unsupported-header`, and its method takes no such input. So is one declaring
`Connection`, `Keep-Alive`, `Proxy-Connection` or `Upgrade`, which HTTP/2 has no place for (RFC 9113
§8.2.2): over it `net/http` dropped the second, the third and a `Connection` of `close` or
`keep-alive`, and refused the others (Go 1.27.5).

## Pagination

The IR, the plan and what every target generates are in
[pagination](../../operations/pagination.md).

```go
func (c *Client) ListUsers(ctx context.Context, params *ListUsersParams) (*ListUsersResponse, error)
func (c *Client) ListUsersPager(params *ListUsersParams) *runtime.Pager[User, ListUsersResponse]

func (p *Pager[Item, Page]) Items(ctx context.Context) iter.Seq2[Item, error]
func (p *Pager[Item, Page]) Pages(ctx context.Context) iter.Seq2[*Page, error]
```

- **refine.** `BuildRequests` builds the request from the query bindings, one for both methods. By
  the default parameter shape ([request shaping](../../refine/requests.md)), marked `Inferred`,
  `limit` and `cursor` are fields of `ListUsersParams`. The pager holds a copy of the struct and of
  each list, map and pointer it holds, so a caller reusing its struct changes no walk already made.
  Each sequence starts the walk again, yields one non-nil error when a fetch fails and then ends,
  and fetches no further page once the caller's loop breaks. An item is yielded by value, and a page
  through a pointer.
- **emit.** Printer emits the two methods and `ListUsersParams`. `Pager` is the runtime's, declared
  over functions as `Stream` is ([what a caller reaches of the
  runtime](overview.md#what-a-caller-reaches-of-the-runtime)), so the output holds no iterator type.

## Streaming

The IR, the plan and what every target generates are in [streaming](../../operations/streaming.md).

`TailMetrics` has two methods: `func (c *Client) TailMetrics(ctx) (*MetricsPage, error)` and `func
(c *Client) TailMetricsStream(ctx) (*runtime.Stream[Metrics, TailMetricsStreamHeaders], error)` — no
request type, since the operation has no input ([request shaping](../../refine/requests.md)).
`Stream[T, H]` is the runtime's: `Recv() (T, error)` returns each element and then `io.EOF`, `Close`
releases the response, which a caller that stops early must do, and `Header() (H, error)` returns
the response's declared headers
([streaming](../../operations/streaming.md#what-a-target-generates)), `H` a struct named for the
method and declared even with no field. A server stream's method returns once the response's head
has arrived, so `Header` returns at once; on a stream the client writes it waits for the head, and
fails as `Recv` would where the response is a failure. Measured with Go 1.27.3, a caller in another
module, through the method of a group's unit, read both headers of a server holding its first frame
back until they were read. A `Recv` that gets no byte for `Timeout.Idle` fails with a
[`TimeoutError`](errors.md#a-transports-failure) ([runtime
policy](../../contract/runtime-policy.md#what-a-layer-writes)): `net/http` gives a response's body
no read deadline, so the stream and a `BinaryResponse` read through a wrapper that ends the call
when one read waits past the bound, and a body's source times each write the same way, from the
runtime's handing `net/http` bytes to its next `Read`. Measured with Go 1.27.3 and a bound of 300ms,
a reader of a stream held open after one frame returned at 300ms, and without the wrapper only when
the server closed the stream; one whose server wrote a comment line every 100ms read on; and a
`Send` to a server that had stopped reading returned at 300ms, and without the bound had not after
1.5s. What `T` is follows from `Recv`:

- an `Element` is what its type lowers to. A union's is its struct
  ([`Payment`](unions.md#payment-in-go)), and `Recv` returns `io.EOF` after an element holding a
  variant whose `Variant.Event.Terminal` is true, so an event union needs nothing of its own beyond
  that.
- no `Element` is `Stream[string, H]`, each frame's text, unread.
- a `bytes` side has no frames and no `Stream`: `Recv` lowers as a file does, to `*BinaryResponse`
  ([return shapes](returns.md)), and `Send` to an `io.Reader` field of the request type, a whole
  body that is a file among them.

A client stream is a `ClientStream[S, R]`, with `Send(S) error` and `CloseAndRecv() (R, error)`,
which returns what `Return` reads, and one both sides write a `BidiStream[S, T, H]`, with `Send(S)
error` and `CloseSend() error` beside what a `Stream[T, H]` has: `CloseSend` ends the caller's side,
its `Terminator` sent, and leaves `Recv` reading, where `Close` ends both. `Send` fails once a
client stream's response has arrived, or a failure has on either, which `CloseAndRecv` or `Recv`
then gives. Ending the call's context gives up a client stream unsent, where `CloseAndRecv` would
commit what it holds. T-24 holds this section.

Printer emits the methods and the element's declarations. The stream *runtime* is `stream.go.tmpl`,
and one template per framing the document uses.

## Auth

Go's per-scheme option types ([auth](../../operations/auth.md)) are `WithAPIKey(...)` and
`WithOAuth2(...)`.

## Long-running operations

The IR, the plan and what every target generates are in [long-running
operations](../../operations/long-running.md).

`LowerLRO` emits a poller: `func (c *Client) StartExport(ctx, *StartExportParams) (*ExportPoller,
error)`, where `ExportPoller.Poll(ctx) (bool, error)` performs one poll via the `PollOp` binding and
`ExportPoller.PollUntilDone(ctx) (*Export, error)` loops until terminal and extracts `Export` from
`ResultPath`. The poll loop is `lro.go.tmpl`, paced and bounded by `Policy.Polling` ([runtime
policy](../../contract/runtime-policy.md#what-a-layer-writes)): `PollUntilDone` returns an error
naming `MaxPolls` after that many polls, and the poller polls on if called again. Printer emits
`StartExport`, `StartExportParams`, and `ExportPoller` + `Poll()/PollUntilDone()`.

## Stability

Each method an `alpha` or `beta` operation lowers to, its `WithResponse` method among them, gives
its tier a paragraph of its doc comment after the summary
([stability](../../operations/stability.md)), such as `Beta: breaking changes are possible but not
expected.`, so the comment still opens with the sentence summarizing the method, as a Go doc comment
does, and `go doc` and an editor show the tier at the call. Go has no annotation a caller must
acknowledge, and a build tag compiling an `alpha` method only under `-tags alpha` would split the
package's API by tag, every test then building twice, so Go gates nothing.

## Operations the API sends

A service's receiver ([operations the API sends](../../operations/inbound.md)) is `Receiver`, built
by `NewReceiver(cfg ReceiverConfig)`. `ReceiverConfig` is a struct holding a field for each scheme
its operations name that the receiver can compare, named for the scheme, a `runtime.Secret` of what
the caller gives for it, `WebhookKey: runtime.SecretOf(key)`, its zero value giving none; `Verify
func(req *http.Request, body []byte, check runtime.InboundCheck) error` for the caller's check; and
`Unauthenticated bool`, stating that an operation declaring no security, or an alternative naming no
scheme, admits any sender. `Receiver` is declared over the runtime's state as a sub-client is, so
neither shows a credential ([redaction](../../refine/redaction.md#what-the-runtime-holds-raw)). The
check reads the method, the target, the headers and `req.TLS.PeerCertificates` from `req`, the bytes
from `body`, `req.Body` having been read, and from `check` what it takes the place of: `Operation`,
the parse method as the SDK names it, as an event names a call's ([what an event
holds](../../contract/runtime-policy.md#what-an-event-holds)), `Alternative`, the alternative's
place in the operation's `Auth`, from 0, `Scheme`, the name the document gives the scheme, empty for
an alternative naming none, and `Scopes`, the scopes that use requires of it, a slice of the check's
own. The fields are a scope of the struct's own, where a scheme's field meets only `Verify` and
`Unauthenticated` and yields to them, so the unit gains `Receiver`, `NewReceiver` and
`ReceiverConfig` whatever the schemes are called. Options named as the client's are, `WithVerify`
and one for each scheme, were rejected: the receiver sits in the client's unit, which already
declares the client's option for a scheme of that name (`WithAPIKey redeclared in this block`), and
a prefix only moves where they meet, a client's scheme `receiver key` and the receiver's `key` both
rendering `WithReceiverKey`.

A parse method takes the `*http.Request` every Go HTTP server hands a handler, `func (r *Receiver)
ParseZoneCreated(req *http.Request) (*webhooks.ZoneCreatedRequest, error)`, reading its body no
further than a byte past the bound, and a refused check is an error `errors.Is` matches to the
runtime's `ErrUnverified`. A response type writes itself with `func (resp *ZoneCreated200Response)
WriteTo(w http.ResponseWriter) error`. With Go 1.27.3, a handler built from them across a root and a
group package answered a valid request 200, a wrong key and a wrong HMAC signature 401, and a valid
body past the bound 400, which with the bound removed it answered 200. Under `httptest` over TLS,
for an operation stating `[{http_basic}, {mutual_tls}]`, a receiver given the basic credentials and
a check verifying the client certificate answered correct credentials with no certificate 200, the
check not called, wrong ones with a certificate 200, the check told `mutual_tls`, and wrong ones
with none 401; a check for an operation stating no security was told no scheme and verified an HMAC
over the body; and a receiver given no key for an `api_key`, and one given no setting for an
operation declaring no security, refused a request, both of which answered 200 when the receiver
compared the absent key or checked nothing. For an operation stating `[{oauth2: [read], api_key},
{oauth2: [admin]}]`, a check comparing the token's scopes with `Scopes` passed a `read` token with
the key, told `oauth2` once, at 0 with `read`, and without the key refused it and passed an `admin`
token, told that and then `oauth2` at 1 with `admin`; asked once for the scheme, it passed the
`read` token without the key. The same package declared the client's `WithAPIKey` and, for a scheme
named `verify`, its `WithVerify`. T-71 holds this section.

## The client

```go
client, err := sdk.NewClient(sdk.WithAPIToken(token))
account, err := client.Accounts.AccountsAccountDetails(ctx, id)
```

`NewClient(options ...Option) (*Client, error)` builds the root's `Client`, which has a field for
each top-level group. A group's client is `<Group>Client` in the root package, `AccountsClient`, a
type of its own over the runtime's state ([what a caller reaches of the
runtime](overview.md#what-a-caller-reaches-of-the-runtime)), and `Client` in the group's own package
under `SplitByGroup`, `accounts.Client`, where the package says the rest. A group holding groups has
a method for each, `client.Accounts.Members()`, returning its client, which in the root package is
named by both, `AccountsMembersClient`. A field would need a struct of its own, where a type over
the runtime's state has that state's fields alone. Beside each group's client the unit declares its
interface, for a caller's tests, `AccountsAPI`, or `API` in the group's own package, whose names are
the unit's as the client's are ([naming](naming.md#reserved-names)). Clients rank after the
document's types, so one named as a type is takes the suffix
([collisions](../../refine/naming.md#collisions-and-the-names-a-generation-shipped)). Each scheme a
document declares has an option named by the scheme's words, `WithAPIToken(token string)`,
`WithAPIEmail` and `WithAPIKey` for the golden spec's first three under the acronym `api`, and an
unconfigured one draws nothing until an operation needs it.

The client's settings ([the client](../../operations/client.md)) are functional options —
`NewClient(WithRegion(RegionEU))`, `WithServer(…)`, `WithBaseURL(u)`, `WithHook(h)` for the hook its
events go to ([what an event holds](../../contract/runtime-policy.md#what-an-event-holds)), and
`WithApplication(name, version)` for the caller's product in the `User-Agent`. Under an empty
`UserAgent.Template` the runtime sets the header to `""`, which `net/http` sends as none, where
unset it sends its own. A [client setting](../../operations/client.md#client-settings) is one more,
`WithAccountID("…")`, and the request type's field for it a pointer, `AccountID *string`, nil taking
the client's. `WithTransport(t http.RoundTripper)` replaces what sends a request, by default what
`runtime.NewTransport()` returns (below), so a wrapper is a `RoundTripper` over one of those, and a
scheme's option that takes the caller's code takes an `Authenticator`, `interface{ Authenticate(req
*http.Request) error }` ([auth](../../operations/auth.md#where-a-credential-can-be-read)). The
policy's members a caller sets ([runtime
policy](../../contract/runtime-policy.md#what-a-layer-writes)) are options as well,
`WithMaxAttempts`, `WithBackoff`, `WithThrottledBackoff`, `WithMaxRedirects`, `WithRequestTimeout`,
`WithIdleTimeout`, `WithMaxBody`, `WithAutoPageDelay`, `WithMaxPages`, `WithPollBackoff` and
`WithMaxPolls`, a duration a `time.Duration` and a backoff the runtime's `Backoff{Initial, Max
time.Duration; Multiplier, Jitter int}`, its ratios in thousandths, a `Multiplier` of 2000 doubling
each wait. `c.WithOptions(opts ...Option) (*Client, error)` returns a client holding `c`'s settings
with those replaced, sending through `c`'s transport, or the one a `WithTransport` among `opts`
gives, and counting its calls in `c`'s `Event.Call`, as each sub-client does, for one call or
several; its name is reserved among the client's members ([naming](naming.md#reserved-names)).

What follows is what `net/http` does otherwise than the shared rules ask, and a form that kept them
([what binds](../../contract/runtime-policy.md#what-a-targets-document-says-of-its-http-library)).

**`net/http` sends a request again by itself** where a connection an earlier call left open closes
with no byte of a response: a `GET`, a `HEAD`, an `OPTIONS` and a `TRACE`, and a request of any
method whose header map holds `Idempotency-Key` or `X-Idempotency-Key`. Over HTTP/2 it also sends
again a stream the server says it did not read (`REFUSED_STREAM`, `GOAWAY`). Only `http.Transport`'s
`DisableKeepAlives` turns the first off, at the cost of a connection for each request, so
`MaxAttempts` and an `attempt` event count what the runtime asked for, which the package's
documentation says. A key does not make a `POST` safe to send again where the document declares none
([runtime policy](../../contract/runtime-policy.md#the-canonical-vocabulary)), and a server that had
acted on one would be asked twice. `net/http` looks for the two names as `http.Header` spells them,
so the runtime moves such a header to its name in lower case, `req.Header["idempotency-key"]`, as
the last thing before the transport, which every server reads as the same field, and after the auth
step, whose `Authenticator` may sign it or write it and finds it by `Get`. The package's
documentation tells a `Transport` wrapper of it: a `POST` so written arrived once, and under
`Header.Set` twice (Go 1.27.5). One that closed before anything was written is still sent again, as
it should be. T-37 holds this.

**The runtime reads a body's source on a goroutine of its own.** `net/http` ends a call only once
the body's `Read` has returned, so a caller's cancel, its deadline, a bound of the runtime's and a
server's close each waited on a source that gave nothing, such as a pipe: a call under a deadline of
200 ms had not returned after 3 s. So `net/http` is handed a reader of the runtime's, which passes
on what the goroutine read and whose `Read` returns at the first of these (Go 1.27.5):

- the call's context ends;
- `net/http` calls the reader's `Close`, as it does over HTTP/2 where the server resets the stream
  or the response's body is closed: without this a server's 413 or reset held the call until its
  deadline;
- over HTTP/1.1, the connection is closed with no byte of a final response, which `net/http` tells
  its body's reader nothing of. The default transport's `DialContext` wraps each connection to note
  its `Close`, and `httptrace`'s `GotConn`, `GotFirstResponseByte` and `Got1xxResponse`, which takes
  back the mark an interim response made, say which one the attempt uses and whether it was
  answered. Over a caller's own `Transport` that close is seen once the source gives a byte.

**Ending a call closes its response's body too**, on a goroutine the call does not wait for. Over
HTTP/2, once the response's head has arrived, an upload waiting for the server to take more holds
the response's reader whatever its context says: a read still waited 3 s after the cancel, and ended
at once where the body was closed on it (`context.AfterFunc`).

**A length the source tells is sent.** The runtime sets `ContentLength` from a source's `Len() int`,
as a `*bytes.Buffer` has, or else from an `io.Seeker`'s end and place, as an `*io.SectionReader` or
a regular `*os.File` gives, which `net/http` cannot see behind the runtime's reader and mostly never
asks. It reads and sends no more than that: given more, `net/http` sent a log still being written at
that length, was answered 200 and then failed the call. One told as 0 is checked by a first read,
since a file of `/proc` tells 0 and holds bytes, and is sent as `http.NoBody` where that gives none.

**A call waits up to 100 ms for a `Read` under way before it returns.** The goroutine ends with the
source's own `Read`, and starts none once the call has ended. A source that is an `io.Closer` and
cannot seek is closed then, as `net/http` closes one, which ends a pipe's `Read` and its writer's
`Write`; a file is its caller's to rewind or close. Whether it can is asked by a `Seek` that moves
nothing, since a command's `StdoutPipe` is an `*os.File` too, and the call does not wait for the
`Close`, since a server request's `Body` waits in it for the `Read` under way. So a caller can
rewind a source and send it again: with no wait, 103 of 300 files rewound after a 503 arrived with a
part missing and were answered 200, 137 over HTTP/2, and with it none. A call whose source gives
nothing thus returns 100 ms after what ended it. The package's documentation says that a source
slower than that may still be read once the call has returned.

**The runtime writes `Accept-Encoding` itself**, on each request whose caller gave none, and undoes
the coding of a body it decodes ([a compressed response](../../operations/returns.md)). Left to ask,
`net/http` undoes one and takes `Content-Encoding` and `Content-Length` out of the response, so a
header the document declares read as absent.

**The default transport is an `http.Transport` of the runtime's own**, with the settings `net/http`
gives `http.DefaultTransport`: the environment's proxy, 30 s on a dial, 10 s on a TLS handshake, its
pool and `ForceAttemptHTTP2`, without which one given a `DialContext` speaks HTTP/1.1 alone. It
reads nothing of that variable, which a program may set to one with no dialer or no bound, or to
another type; a program that wants its own gives it by `WithTransport`. A connection not made by
either bound is a transport's failure. With no bound `net/http` goes on with a dial whose request
has given up, and 50 calls to a host that never answered the handshake left 100 goroutines and their
sockets for good; at the client's `Timeout.Request`, the two race for which failure the caller gets.
