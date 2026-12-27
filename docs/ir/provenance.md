# Provenance and diagnostics

Part of the [IR design](./README.md). Where a node or a finding came from, and whether it was
declared or inferred.

```go
type Provenance struct {
    Source    int              // index into Document.Sources, or NoSource (-1)
    Pointer   jsontext.Pointer // RFC 6901 pointer into that source; "" locates nothing finer than the source
    WrittenBy int              // the input that wrote what Pointer addresses when not Source, an
                               // overlay; 0 = Source wrote it
    Position  Position         // 1-based line and column into that source, for a finding on a raw node
    Node      string           // IR-space location: a stable ID or a path through the document's own fields
    Inferred  Inferred         // "" = declared; else the heuristics that produced this node or read a fact out of its
                               // Unmodeled, or a $ref target's that lends it the fact, comma-separated
                               // (docs/ir/unmodeled.md#promotion)
}

type Position struct {
    Line   int // 1-based; 0 = no position
    Column int // 1-based; 0 = the producer knows the line only
}

const NoSource = -1 // the node addresses no input file

type Diagnostic struct {
    Severity   Severity  // error | warning | info, most severe first; Severities ranks them;
                         // irverify reports another (ir/unknown-severity)
    Code       string    // stable: "openapi/unresolved-ref", "ir/dangling-type-ref"
    Message    string
    Provenance Provenance
    Related    []Related // what else the finding concerns; absent for a finding about one place
}

type Related struct {
    Role       RelatedRole // precedent | affected_node; irverify reports another (ir/unknown-related-role)
    Provenance Provenance
}
```

Everything heuristic is auditable; everything broken is reportable with an exact source location.
A reference has no `Provenance`, so a heuristic that sets a reference's `Nullable` names itself in
the reference's own `TypeRef.Inferred` ([type-graph](./type-graph.md#type-references)). `ErrorCase`
and `OAuthFlow` have none either, and record a promotion in an `Inferred` of their own
([promotion](./unmodeled.md#promotion)), as `FileInfo` and `PartEncoding` record the heuristic that
read a body or a part as a file, and `ContentStream` the one that read a content as a stream
([payloads](./payloads.md)): a marker on the operation's own `Provenance`, which a guessed stream
also takes as the summary's, could not say which of its contents or parts the guess made a file or
a stream. A type node's own `Inferred` names the heuristic that chose its kind where no keyword
declared one, as the OpenAPI compiler's kind-inference policy does for a schema whose shape keywords
alone speak of its kind, and for a model composing conjuncts none of which declares it
([`shape-applicator`](../compilers/openapi.md#shape-applicator)). The IR
declares no set of markers ([promotion](./unmodeled.md#promotion)), so a compiler names its own; the
OpenAPI compiler's tell a promoted fact from an inferred one by name
([`policies`](../compilers/openapi.md#policies)).

**`Source` is where, `WrittenBy` is who.** An overlay patches a document in place, so what it
writes sits at that document's positions and is read there. Its provenance names the patched
document as `Source` and the overlay as `WrittenBy`, so every pointer is read against its
`Source`: a renderer spells `root.yaml#/components/schemas/B (written by patch.yaml)`, and an
explanation of a coordinate in the source reads the overlay's work beside the source's own. A
finding about the overlay document itself, such as a refused action, is the overlay's `Source`, at a
pointer into the overlay. The alternative weighed was a flag saying the pointer addresses the
patched document, which keeps two meanings on `Source` that every reader must branch on.
`WrittenBy` is 0 where `Source` wrote the construct, since entry 0, the document compiled, writes
into no other; `irverify` holds any other value to an overlay entry other than `Source`, and
refuses one on `NoSource`, which names no document to write into (`ir/provenance-writer`).

The one exception is what `NoSource` exists for. A pass reporting on the document it was handed has
no input file to name, and every real index — `0` included — names a file the document loaded, so
reusing one would make a renderer fabricate a location. A shared primitive has no one file to name
either, since every source reaches it by kind ([identity](./identity.md)), so a primitive's `Source`
is `NoSource`, and `irverify` reports one credited to a source (`ir/primitive-names-source`). A
document that declares no sources draws `ir/sources-absent` once, and its nodes admit the zero
`Provenance`, as a node built without one carries it, rather than each drawing
`ir/provenance-source-out-of-range`. Findings read alone against an empty table have no document to
report the table, so they admit only `NoSource` (`irverify.VerifyDiagnostics`). `NoSource` is therefore
the **only** out-of-table `Source` value the IR declares: a verifier accepts it and reports every
other index that addresses no declared source, so a producer inventing a second sentinel is caught
rather than tolerated.

**A refusal still has a table.** A compile that refuses returns no `Document`, yet its diagnostics
index the table that document's `Sources` would have begun with, the inputs the compile was handed,
which a document a reference names follows. The compiler names it without reading anything
(`compilers.Compiler.SourceTable`), and the engine returns it beside the findings as
`engine.Result.Sources`. A finding about a whole source carries its index and no locator, even one
made before any compiler claimed the spec, which names it as source `0`: it is about a file the
table names, and only a finding about no file at all takes `NoSource`.

**One field per kind of locator.** A consumer cannot tell a locator's kind from its spelling, so
each kind has its own field. `Pointer` is the structural locator into a source and holds nothing
but an RFC 6901 pointer, which is what lets a consumer walk it with `jsontext.Pointer`'s methods.
`Position` is for a finding made on a raw node the parser hands back, and is the form editors turn
into a link. Such a finding carries the node's `Pointer` beside it whenever the parsed tree holds
the node, so it is placed where a lowering finding about the same construct is. A node minted at a
key naming no construct ([identity](./identity.md#the-id-grammar)) takes that key's path as its
`Pointer`, and its source position from what it was assembled from. The position alone names a part
of the source no pointer reaches, such as a later document of a YAML stream or a pair a `<<` merge
key brings in, which the merged document holds at another pointer; and for the document's top-level
mapping, whose pointer is the empty one, which beside a position reads as none. `Node` is where an
IR pass reports a finding about the document itself, or, beside a source location, the node a
compiler's finding decided, as the member the OpenAPI compiler folds a report's declaration into;
its spelling is the producer's, and nothing parses it. A verifier holds a `Pointer` to RFC 6901 and
a `Position` to 1-based values, and refuses either one on `NoSource`, where there is no file for it
to be inside. Nothing requires exactly one locator: a finding may carry a `Node` beside a source
location, and a node the lowering reached may carry both a pointer and a position. The two need not
name one place: a node YAML aliases share is one node at several pointers, so its `Pointer` is the
least of the places that mount it, compared token by token, while its `Position` is where its text
is written, which may be another of them.

## Related places

A finding sits at one place, its `Provenance`, and some concern more than one: two declarations
that disagree are two places, and a report said once for every model composing them decides a
member on each. `Related` lists the others, each with the role it plays, so a consumer annotates
both declarations or lists what a finding reached without reading its message. The alternative
weighed was a single field naming one other place, which holds a pair and nothing more: the nodes a
finding decided would stay a count in prose, and telling the models that took one declaration of a
pair from those that took the other would stay a guess. A message per entry, the form editor
protocols give related information, was weighed too: a consumer would key on prose again.

| Role | The entry's `Provenance` |
|---|---|
| `precedent` | the place whose say the finding chose over the one it sits at: a source location, as the finding's own is |
| `affected_node` | a node the finding decided, by its ID in `Node`: on `NoSource`, as an IR pass names one, or, from the OpenAPI member fold, at the source and pointer of the model declaring the member; every such node is listed, one or many |

`Role` is a closed set a consumer switches on, so a new role is a change of the IR's version
([ir-version](./ir-version.md)). An entry's `Provenance` answers to every rule a finding's own
does, names a place or a node, whatever its role (`ir/empty-related`: on `NoSource`, where no
pointer or position is given, a node), and one saying `affected_node` names a node
(`ir/empty-related-provenance`) the document holds, a type of its registry or a property one of its
models declares (`ir/dangling-decided-node`): a consumer listing what a finding decided finds each.
The entries' order is their producer's convention, never the order a map was read in, and no check
of the IR holds it: the OpenAPI compiler's member fold reports, the ones filling the list so far,
give their one `precedent` place, where a report is about two declarations, and then each member they
decided by ascending ID
([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)), which
`merge.TestReportOnce_AConflictListsWhatItChoseAndThenWhatItDecided` holds. An empty list and an
absent one say the same, that the finding concerns its own place alone, so the member is left out
when empty.

A finding holding a list is not comparable as a Go value, so what dedupes findings keys on
`Diagnostic.Key`, the whole value, `Related` entry by entry.
