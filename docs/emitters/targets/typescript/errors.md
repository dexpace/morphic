# Failures in TypeScript

What holds on every target is in [failures](../../operations/errors.md).

## How a failure reaches its caller

A failure is thrown: the method's promise rejects with a class of the runtime's. It is the default
of `errorStyle` and the only style M3 builds. A result type,
`{ ok: true, value } | { ok: false, error }`, can type each operation's error bodies, which a
`catch` cannot, and is one more value of the setting.

```
SDKError
├── APIError             status, fault, errorClass, body, bodyError, headers, rawHeaders(), rawBody()
│   ├── ClientError      BadRequestError, ForbiddenError, NotFoundError, … one per error class
│   └── ServerError      InternalServerError, ServiceUnavailableError, …
├── OtherResponseError   a response the method cannot return
├── TransportError       method, url as shown, causes: no response came
│   └── TimeoutError
├── DecodeError          what a body past the nesting limits, or no JSON, gives parse and a
│                        receiver, and the bodyError of a failure and an OtherResponseError
├── VerificationError    scheme: what a receiver's check refused
└── RefusedError         input: what the runtime refused, unsent but where a body is not of its
                         stated length, or of a request a receiver parses
```

```ts
try {
  await client.accounts.accountsAccountDetails(id);
} catch (error) {
  if (error instanceof NotFoundError) return undefined;
  if (error instanceof ClientError) show(error.body as IamApiResponseCommonFailure);
  throw error;
}
```

`body` is `unknown`. The method's documentation names the type of each error's body, `@throws {@link
runtime.ClientError} with {@link models.IamApiResponseCommonFailure} as its body.`, and the caller
asserts it, since nothing at run time knows a type to check.

A call its own `signal` ends rejects with the signal's reason and none of these.

## A failure's place

A failure's class is its error class's where that nests under its `Fault`, else its fault's, else
`APIError`. `errorClass` names the error class either way, so a class whose fault disagrees with its
status is still stated. A name of `Policy.Errors` that the runtime declares already, `Transport`
say, is reported as a setting that cannot apply.

## `instanceof` and two copies of the package

npm installs a package twice where two dependants ask for versions that do not agree, and an error
thrown by one copy is no instance of the other's class. So `SDKError` declares `Symbol.hasInstance`,
which asks for a list of kinds each error carries under a registered symbol,
`Symbol.for("<package>/runtime/kinds")`.

Measured with Node.js 22.24.0 over two copies of one package: a `NotFoundError` of the first was an
instance of the second's `NotFoundError`, `ClientError` and `APIError` and not of its `ServerError`.
Two plain classes of one name answered `false`. A caller's subclass is asked by its prototype, as
any class is, and two different SDKs keep theirs apart by the package's name.

A `Connection` is not shared so. Its `#private` state is one copy's, and handing it to the other's
client is refused when compiling, and when run by a `TypeError`.

## What a failure prints

Node.js prints an uncaught error with each property it holds, and a reporter copies the same ones.
So what a failure holds of the response sits in a `#private` field, and `body`, `headers`,
`rawHeaders()` and `rawBody()` read it from the prototype. `status`, `fault` and `errorClass` are
its only properties beside the standard ones, and its message is `status 404`.

The decoded `body` is kept from view too. A type has no redacting form here ([what a redacted member
shows](models.md#redacted-members)), so printing the body would print what it redacts.
The cost is that a log says `NotFoundError: status 404` and not why, until a caller logs
`error.body` itself.

Measured over a client, a group's client, eight errors and an object holding a client and a failure,
each through `util.inspect` with and without `showHidden`, `JSON.stringify`, `String`, a template,
its `stack` and a spread: none of 77 renderings held the token, a response's `Set-Cookie`, a body's
text or the base URL's path and password, on Node.js 22.24.0 and 24.24.0 and Bun 1.4.5. A browser's
console shows `#private` fields, as any debugger does.

## A transport's failure

`fetch` and `JSON.parse` quote what they were given. Node.js 22.24.0 wrote
`Headers.append: "KEY…" is an invalid header value`,
`Request cannot be constructed from a URL that includes credentials` and then the URL, password
included, and `Unexpected token '<', "<html>…" is not valid JSON` with the body's first characters.
So none of these errors reaches a caller, as a `cause` or otherwise
([redaction](../../refine/redaction.md#nothing-a-library-wrote-is-shown)).

A `TransportError` keeps the class name of each link of the chain, at most 32, with the link's
`code` where that is an upper-case identifier such as Node.js's `ECONNREFUSED`:

```
GET http://127.0.0.1:59999/[REDACTED]/accounts/a1 > TypeError > Error(ECONNREFUSED)
```

The codes are Node.js's and Bun's. Deno, workerd and Chromium gave a class name alone for the same
refused connection.
