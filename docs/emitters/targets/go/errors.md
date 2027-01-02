# Failures in Go

## How a failure reaches its caller

Go needs no setting, since an `error` is already a value.

## `RateLimited` in Go

The IR and the plan are in [failures](../../operations/errors.md#an-error-taxonomy).

The runtime type is `APIError`, which the operation's response decoder fills from the entry a
response takes:

```go
type APIError struct {         // the runtime's: what one failed response said
    StatusCode int
    Raw                        // RawHeader() and RawBody(): the headers and body as they arrived
                               // (returns.md#what-a-response-prints)
    BodyErr    error           // why the body did not decode, a *DecodeError (below); nil when it
                               // did, or had none
    Fault      Fault           // the entry's, else the status class's
    Class      ErrorClass      // the taxonomy's error class for the status; "" = none
    Body       any             // the body as its Type lowers, of any kind; nil = none decoded
    Headers    any             // the entry's declared headers, a struct; nil = none declared
}

func (e *APIError) Error() string { return fmt.Sprintf("api error: status %d", e.StatusCode) }
func (e *APIError) Unwrap() error { return e.BodyErr }

func Body[B any](err error) (B, bool) { // err's failure's body, where it is a B
    var zero B
    e, ok := errors.AsType[*APIError](err)
    if !ok {
        return zero, false
    }
    b, ok := e.Body.(B)
    return b, ok
}
```

`Headers[H]` reads the same way, and `(*APIError).Is` answers `errors.Is` for `runtime.ErrClient`,
`runtime.ErrServer` and a sentinel per error class (`runtime.ErrNotFound`), each declared in the
[runtime's unit](../../refine/output-units.md#the-runtimes-unit).

The `SendRequest` record ([emit](emit.md#gos-body-records)) holds each entry of the operation's
errors, and the printer writes one registration for each: `429 → RateLimited`, with its headers
struct, fault and retry facts. The decoder hands the entry's `Retryable` and `Throttling` to the
send loop beside the value, not inside it: `APIError` has exported fields alone, so a decoder in
another package builds it by a literal ([the
runtime](overview.md#what-a-caller-reaches-of-the-runtime)).

A caller branches on what happened, and reads the body when it needs it:

```go
switch {
case errors.Is(err, runtime.ErrNotFound): // …
case errors.Is(err, runtime.ErrClient):
    if p, ok := runtime.Body[sdk.Problem](err); ok { show(p) }
}
```

## A transport's failure

A failure the runtime catches from a library holds the library's chain where no rendering reaches it
and none of its text ([redaction](../../refine/redaction.md#nothing-a-library-wrote-is-shown)):

```go
type TransportError struct { // the runtime's: a request that got no response
    Method string
    URL    string             // the URL as shown
    Causes []string           // the types in the library's chain, outermost first
    Chain                     // Is(target): errors.Is through that chain
}

type DecodeError struct {     // the runtime's: a body that did not decode, or a request that did
    Type   string             // not encode; the type it was read into or written from
    Causes []string
    Chain
}

type TimeoutError struct {    // the runtime's: a bound of its own that passed
    Method string
    URL    string             // the URL as shown
    Bound  string             // "Timeout.Request" or "Timeout.Idle"
}

type RefusedError struct {    // the runtime's: what it refused, a client, a request a receiver
    Input string              // parses, or a call, unsent but where a body is not of its stated
}                             // length: the setting, the member or the input, never its value

type Chain state.Chain        // a function returning the library's error, as Raw holds a response
```

`Causes` lists the chain as `errors.Is` walks it, the `*url.Error` that `http.Client` puts around
every failure left out: a link before what it wraps, and the branches of one wrapping several
(`Unwrap() []error`) in their order, each whole before the next, its first 32 links and no more. A
chain branching at each link grows with its depth as a power of two: with Go 1.27.3, 18 nested
`errors.Join(e, e)` over an `e` of two links, an `*os.SyscallError` wrapping `syscall.ECONNREFUSED`,
walked whole gave 786,431 links and a 14 MB `Error`, and 32 gave 611 bytes, a bound chosen, past the
3 links a refused connection's chain holds. `Error` writes the members and `Causes` joined by ` > `,
and neither type has an `Unwrap`, since a reporter walking a chain prints each link's text.
`Chain`'s `Is` answers `io.EOF` never, which ends a stream's loop and which `net/http` gives for a
connection closed unanswered, nor any error of the runtime's: an `Authenticator` that asks for its
token through the SDK's own operation had each call it failed answer `runtime.ErrNotFound` for the
token call's 404. It lets a caller ask the library's chain a question whose answer is a boolean,
`errors.Is(err, syscall.ECONNREFUSED)` or `context.DeadlineExceeded`, and `errors.As` finds none of
its values, which a caller wanting one reads in a `Transport` wrapper. **A bound of the runtime's
own is a `TimeoutError`**, which `errors.Is` matches to neither context error. The runtime keeps
both bounds by cancelling a context of its own, and a `TransportError` around what that gives
answered `context.Canceled` for an idle stream, as a caller's own cancel does. So the runtime reads
which context ended: the caller's, or one a hook returned, gives a `TransportError` whose `Chain`
holds that context's `Err()`, `context.Canceled` or `context.DeadlineExceeded`, and not what
`net/http` returned, which over HTTP/1.1 is the context's cause: an `errgroup` cancels with its
first failure, so a call it cancelled answered `runtime.ErrNotFound` for another's 404 (Go 1.27.5).
Where one of the two bounds passed it is a `TimeoutError`, whose `Timeout() bool` answers true. A
`Recv` after the caller's own `Close` gives a `TransportError` whose `Chain` answers
`net.ErrClosed`. An `Authenticator`'s error is held as a transport's is, since a token source's text
can quote the token response it was sent, and ends the call, no request having been made to send
again. T-65 holds this section.

## A failure's place

`errors.Is` answers a failure's error class and its fault each.
