# Return shapes in Kotlin

How each [return shape](../../operations/returns.md) lowers in Kotlin.

- **A scalar, a list, a map or a union.** `suspend fun count(): Long`, `Map<String, String>`, the
  sealed interface `Pet`.
- **A file.** `suspend fun download(): BinaryResponse`, which holds the media type and gives the
  bytes as they arrive: `suspend fun read(): ByteArray?`, null at the end; `suspend fun bytes()`,
  all of them; and `suspend fun writeTo(out: OutputStream)`, which writes [on a thread of the
  runtime's](operations.md#timeouts). It is `AutoCloseable`, and a caller that stops early closes
  it.
- **No body.** `Unit`.
- **Declared headers.** `suspend fun getZoneWithResponse(): Response<Zone, GetZoneHeaders>`. The
  `Response`'s `body` is `Unit` for `void`, and `GetZoneHeaders` is declared even with no property.
- **An envelope.** `suspend fun getZone(): Zone`, and `suspend fun getZoneWithResponse():
  EnvelopedResponse<Zone, GetZoneHeaders, GetZoneResponse>`, which holds what `Response` does and
  `val envelope`, the body whole and typed: `GetZoneResponse?` where a response the method returns
  has no envelope, such as a `204`, and `Any?` only where the responses it returns are wrapped in
  different envelope types.
- **Another declared response.** With no body, `suspend fun deleteMethod(): Deleted?`.
- **A page.** What the method returns without a pager ([pagination](operations.md#pagination)).

`Response`, `EnvelopedResponse` and `OtherResponse` hold the headers and the body as they arrived
the way a failure does ([what a failure prints](errors.md#what-a-failure-prints)). The `toString` of
the first two shows the status, the declared headers and the body, each through its own, or the
marker where its type is sensitive or the envelope's member it is read from redacted, and for each
element, key and value in it whose type is, which a `String` of its own would not show and the
operation's record tells the runtime ([redaction](../../refine/redaction.md#a-redacted-value)), and
no raw header, as [Go's](../go/returns.md#what-a-response-prints) do. `OtherResponse` keeps a
class's `toString`, which prints neither.

## `OtherResponse`

Kotlin throws an exception that carries an `OtherResponse`, an `SdkException` outside [the tree of
failures](errors.md), so `catch (e: ApiException)` still takes failures alone:

```kotlin
class OtherResponse(val statusCode: Int, rawHeaders: Headers, rawBody: ByteArray,
                    val bodyError: DecodeException?, val body: Any?, val headers: Any?)
                    // rawHeaders() and rawBody(), as ApiFailure declares them

class OtherResponseException(val response: OtherResponse) :
    SdkException("status ${response.statusCode} is not what this method returns")
```

A `200` holding a proxy's HTML reached the slice's caller as one, its `bodyError` naming the type
the body did not decode as.
