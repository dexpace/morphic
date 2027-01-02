# Return shapes in TypeScript

How each [return shape](../../operations/returns.md) lowers. Every method returns a `Promise`.

- **A scalar, a list, a map or a union.** `Promise<number>`, `Promise<Pet>`.
- **A file.** `Promise<runtime.BinaryResponse>`, its bytes those `fetch` gives, which undoes a
  `Content-Encoding`, but on Deno under the `identity` the runtime asks for, and leaves it and
  `Content-Length` in the headers as they arrived, holding `contentType`, `body`, a
  `ReadableStream<runtime.Bytes>`, and `bytes()`, which reads it whole as the runtime's `Bytes`.
- **No body.** `Promise<void>`. A body that arrives all the same is read and dropped.
- **Declared headers.** `getZoneWithResponse()` returns `Promise<runtime.APIResponse<Zone,
  GetZoneHeaders>>`, with `status`, `body`, `headers` and `rawHeaders()`. The runtime's type is
  named `APIResponse` since `Response` is `fetch`'s. A headers type has a member for each header
  under its own name, read from its text by its kind, and is declared even with none, as `{}`.
- **An envelope.** `getZone()` returns `Promise<Zone>`, or `Promise<Zone | undefined>` where the
  member at `Value` is optional, and `| null` where it is nullable. `getZoneWithResponse()` returns
  a `runtime.EnvelopedResponse<Zone, GetZoneHeaders, GetZoneResponse>`, whose `envelope` is the
  body. The flag is read: a body whose flag says it failed rejects with an [`APIError`](errors.md),
  where nothing else of a body is checked.
- **Another declared response.** With no body, the return gains `| undefined`.
- **A body of text** is read [as a text](../../refine/text.md#reading-a-text) where it is a
  `text/plain` whose type is a leaf, a count among them, and is its text under any other `text/*`
  whose type is a string, such as a `text/csv`. One of any other media type the runtime has no
  reader for is a file, reported as `emitters/typescript/unsupported-media-type`.
- **A body that is no JSON** where JSON is declared, a proxy's HTML in a `200` among them, rejects
  with an `OtherResponseError`, as on Node.js and Bun one whose `Content-Encoding` it does not hold
  does, by the code of what undoes it, such as `Z_DATA_ERROR` or `ZlibError`. Where `fetch` gives no
  code, that one is a `TransportError`.

**Bytes the SDK hands out are `runtime.Bytes`**, `ReturnType<typeof Uint8Array.from>`, a file's, a
raw body's and the ones a receiver's check verifies. From 5.9 `Uint8Array` alone stands for one over
shared memory too, which `crypto.subtle`, `new Blob` and `new Response` refuse (`TS2345`), so a
caller verifying a signature did not compile. This form compiles there and on 5.0.4, and a caller's
function taking a `Uint8Array` accepts it.

A body that is JSON of another shape than its type is returned as it came, since nothing checks it
([a value is its JSON](overview.md#values-as-json)). `OtherResponse` is an error class here,
`OtherResponseError`, beside `APIError` in the [tree of failures](errors.md) and no kind of it, with
a failure's members but `fault` and `errorClass`.

`APIResponse`, `EnvelopedResponse` and `OtherResponseError` hold what arrived as [a failure
does](errors.md#what-a-failure-prints).
