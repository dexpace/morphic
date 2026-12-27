# Scalars

Part of the [IR design](./README.md). Named restricted or extended primitives, and the alias edge a
position hoists over a shared target.

```go
type Scalar struct {
    TypeCommon
    Base        *TypeRef     // primitive or another scalar — extension chains preserved.
                             // nil = opaque scalar with implementation-defined representation
                             // (GraphQL custom scalars declare no base; emitters map nil-base
                             // scalars to their opaque-scalar strategy, not a fabricated chain)
    Constraints *Constraints
    Encoding    *Encoding
}
```

Covers TypeSpec `scalar X extends Y`, GraphQL custom scalars, OpenAPI `type+format` pairs that a
compiler chooses to name, Smithy simple shapes with traits. Emitters resolve the chain to the
nearest representable base and accumulate constraints/encoding along the way.

## Aliases

`Base` is also the edge an *alias* uses, and there it names a node of any kind: the [one-home
rule](./annotations.md#one-structural-home-per-declaration) gives a position that declares something
a node of its own, and where that position resolved to a shared target — a `$ref` to a model, a
union, an enum — the node it owns is a `Scalar` over it. So a consumer following `Base`
must expect a non-scalar and stop there rather than assume a restriction chain; `Constraints` and
annotations on such a node bind the position, not the target. `passes.Validate` reads composition and
discriminator subtyping through exactly this edge.

A use's bit decides its null. A reference's `Nullable` is the null of the position it sits at, and
a scalar's `Base.Nullable` is what the scalar's own schema admits, an alias's and a restriction's
alike, so a consumer reads whether a use admits null from the reference alone and never from a
`Base` along the chain it names: a use of a scalar whose `Base` admits null excludes null where its
own bit is false. One exception holds: a reference whose chain ends at the top type admits null
whatever its bit, the top type admitting every value
([type graph](./type-graph.md#type-references)).

No emitter reads `Base.Nullable` yet; an emitter reads a use's null from its reference, as above.
Three readers inspect `Base.Nullable`: `passes/validate_cycles.go`, where `eachEdge` hands a
`Scalar`'s `Base` to `typeIndex.of` so a nullable `Base` breaks a `pass/uninhabited-type` cycle;
`ir/meaning.go` (`bareScalarAlias`), which treats only a non-nullable `Base` as adding no
admission-bearing fact; and the OpenAPI compiler's fold (`compilers/openapi/internal/merge`), which
carries the null a conjunction admits.
