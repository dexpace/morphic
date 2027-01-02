# The target AST substrate

The target AST (`emitters/golang/goast`, `emitters/typescript/tsast`, and `emitters/kotlin/ktast`
for both Kotlin targets) is a small, purpose-built, sealed-sum syntax layer — the exact code the SDK
needs, at declaration/signature granularity — modelled with the same discipline the IR uses (INV
Go-conventions): an unexported marker method, one struct per node kind, a `Kind()` accessor, a
switch-completeness test over the node enum, its kind list held to what the package declares
(`internal/decls`), as the IR's is.

Go's node set is sketched in [its document](../targets/go/emit.md#the-target-ast).

Two properties make this the right substrate: **structure is checked where it is built** (a field's
type is an `Expr`, not a string, and a declaration's name, members and signature are fields the Go
compiler checks), and **every node carries its `Origin`**, so the manifest, import graph, and
surface model are one walk ([write / integrate](../write-integrate.md), [surface
verification](../surface-verification.md)).

## One node per declaration, and a record for each body

Each declaration the output holds is a node of its own: a model, a union's sum, each of its wrappers
and factories, an enum's constant, a method. A node for a whole construct, one `TaggedUnion` for all
a union declares, would hide those declarations from the three readers that need each of them,
naming, the manifest and the surface.

A function's node holds its signature, and its body as a **body record**: a value of a sealed sum
whose kinds are the bodies the target writes and whose fields are the decisions refine made.

```go
type Body interface{ body(); Kind() BodyKind }

type DecodeTagged struct { // read the tag at Key, and decode the variant it routes to
    Key        string            // the wire name, never an identifier
    Routes     []Route           // wire tag → wrapper, in tag order; those an encoder may write
    DecodeOnly []Route           // read, never written
    Recognize  []SymbolRef       // the variants that own no tag, which recognition chooses among
                                 // after the routes
    Untagged   []SymbolRef       // every variant a value holding no tag may be: the one that takes
                                 // it alone, or else recognition's choice of those owning no tag
    Default    SymbolRef         // the variant Discriminator.Default names, tried next, and for no
                                 // tag before any that owns one; zero = none
    Fallback   SymbolRef         // the declaration an unknown tag decodes to; zero = refuse
}
type SendRequest struct { … }    // the operation's method, URL template, bindings and return
type RunChecks struct { … }      // each constraint, and what it checks
```

The printer writes a body's text from its record, mostly as calls into the runtime, so a body is a
few lines and the runtime holds what does not vary with the spec. The record is data like any node
([below](#every-node-is-data)): the printer reads nothing else, and a renderer outside Morphic could
write the same body another way. Which imports a kind of body needs, and which names it binds, are
stated beside the kind, so the import and naming steps read them before the text exists.

Two other granularities were weighed. Statement and expression nodes make a syntax error impossible
and catch no wrong key, route or tag, at the price of modelling each language's grammar. A template
for each body, over the same decisions, is the least code to start with, and a misspelled field on a
branch no fixture takes is found by nothing.

## AST verification

Go's compiler does not hold a node complete: a struct literal that leaves out a variant's tag
compiles, and so does one that writes an identifier where a wire name belongs. Three checks do what
it cannot, each in the target's tests:

- **A verifier** walks the AST refine returns: every route holds a tag, an encoder writes no
  decode-only one, a wire name equals the IR's, and each reference names a declaration of the AST or
  an import.
- **What a body's text uses is what its kind states**: the imports and names a printed body writes
  are held to those beside its kind, by the language's own parser.
- **Every golden is type-checked by the language's compiler**, since an undefined name, an import
  cycle and a method meeting a field show nowhere earlier
  ([verification](../verification.md#the-output-builds)).

## Every node is data

A node holds values, nodes of its own sums, and IR stable IDs, its `Origin` and a reference's target
among them. It holds no function, channel or interface outside its sums, no pointer into the
`ir.Document` or the plan, and no state computed on first read. The nodes form a tree: a node names
another declaration by ID or by name, as Go's `Named` does a type, never by a pointer to it, so no
node is reached twice. Go's `Common` keeps its fields unexported, which a codec inside the package
writes all the same. So a target's AST can take a JSON codec, kind-tagged and deterministic as the
IR's is (INV7), when a renderer outside Morphic first reads one ([the
README](../README.md#a-renderer-outside-morphic)), with no node changing shape. Until then no codec
is written. T-78 holds this section.
