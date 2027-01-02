# Go's target AST and printer

## The target AST

```go
package goast

type Node interface { node(); Kind() NodeKind; Origin() emitters.EntityID }

type Module struct { Packages []*Package }
type StructType struct {
    Common
    Fields  []*Field
    Embeds  []Expr           // a catch-all map with no Key (models.md); what Base, Implements
                             // and Mixins declare is flattened into Fields (plan.Type.FlattenedProperties)
}
type Field struct {
    Common
    Name        Ident        // cased identifier
    Type        Expr         // a typed expression node — cannot be a raw string
    Tag         StructTag    // built from WIRE name/ID/format, NEVER the identifier
    Optionality Optionality
}
type InterfaceType struct { Common; Methods []MethodSig; Marker string } // union base / abstract model
type Method struct { Common; Name Ident; Receiver Ident; Params []*Param; Returns []Expr; Body Body }

type Common struct {
    origin     emitters.EntityID // ← the IR ID this node came from (manifest / surface / prune; INV3)
    provenance ir.Provenance     // passthrough for diagnostics + Inferred marking
    ident      Ident             // NEUTRAL until RenderCasing runs: ident.FromIR, or FromOwnerPath for an anonymous type, never cased
}

type Expr interface{ isExpr() }
type Named   struct { Package, Name string; Arguments []Expr } // time.Time, runtime.OptNil[string]
type Pointer struct { Elem Expr }
type Slice   struct { Elem Expr }
type MapType struct { Key, Value Expr }
type AnyType struct{}                        // any
type Array   struct { Length int; Elem Expr }            // [2]string, [0]func()
type Func    struct { Params, Results []Expr }           // a ReceiverConfig's Verify
type Empty   struct{}                                    // struct{}
```

## Go's body records

A method or function holds its body as a record ([a record for each
body](../../refine/target-ast.md#one-node-per-declaration-and-a-record-for-each-body)). The first
slice needs all of these but `ReturnPager`, which comes with pagination, and each later construct
adds its own:

| Body | Decisions it holds | What the printer writes |
|---|---|---|
| `SendRequest` | HTTP method, URL template, each input's position and style, the credential options in their order, the content, the return and the errors | a call of the runtime's send with the operation's settings |
| `BuildClient` | the servers and their variables, the schemes, each setting's default | a call of the runtime's client constructor |
| `SetOption` | the setting or the scheme it sets | the function that sets it |
| `ReturnPager` | the inputs a page changes, each path and stop rule | a call of the runtime's pager constructor |
| `RedactedLog` | none | a call of `internal/state`'s, which returns the value [rendered](models.md#rendering) for a log |
| `BoundedFormat` | none | a call of the one that prints it so |

An enum adds the pair that reads and writes its members where its type's own coding does not, a
union the pair that reads and writes its tag, and a model the pair each [condition for
one](models.md#model-methods) asks.

## Why a domain AST → text → `go/format`, not `go/ast` directly

`go/ast` is awkward to *synthesize* (it wants a `token.FileSet` and real positions and cannot carry
generator intent like a field's `Origin` IR ID or a `Docs.Refs` span). The domain AST is smaller,
holds provenance and wire metadata on its nodes, and prints to text that `go/format` then makes
canonical. A syntax tree of Go is used in exactly one place — re-parsing *existing* files for
additive merge ([write / integrate](../../write-integrate.md)) — and that one is `dst`'s, which
keeps comments on their nodes where `go/ast` cannot
([merging](overview.md#merging-and-surface-extraction)). The two Go trees are kept aligned by
ID-keying: "a symbol I generated" ↔ "a symbol I parsed" is a lookup.

## Runtime templates

The Go templates lean on the standard library wherever Go 1.27 does the work ([the language
floor](overview.md#the-language-floor)). In particular the transport template does not drain an
unread response body by hand so that its connection can be reused: `net/http` does that itself on
`Close`, up to a bound it sets, and past the bound closes the connection rather than read an
arbitrarily large body. Redirects are the exception: `net/http`'s client turns a 301, 302 or 303 to
any method but `GET` and `HEAD` into a `GET`, and strips only `Authorization`, `Www-Authenticate`
and the cookie and proxy authentication headers, and only for a host outside the first one's domain,
so an API key in a header of its own crosses origins. The transport template sets `CheckRedirect` to
return `http.ErrUseLastResponse` and follows each redirect as [runtime
policy](../../contract/runtime-policy.md#the-canonical-vocabulary) says. A `Location` that
`url.Parse` refuses never reaches the template: `net/http` 1.27.3 parses it before it asks
`CheckRedirect` and failed the call there, the response gone, so on Go that redirect is a
transport's failure. The template lint reads what a rendering binds as `go/parser` reads it.
