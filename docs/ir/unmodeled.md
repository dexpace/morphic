# Unmodeled constructs

Part of the [IR design](./README.md). The lossless escape hatch: what an entry holds, how its key is
scoped, why it is there, and how a heuristic may read one into a typed field.

```go
type UnmodeledReason string     // vendor_extension | validation_only | degraded_lowering |
                               // unimplemented | out_of_scope

type UnmodeledEntry struct {
    Reason     UnmodeledReason           // why this is here rather than modeled
    Value      RawValue                  // the source construct, verbatim
    Targets    map[jsontext.Pointer]TypeID // RFC 6901 pointer inside Value -> lowered TypeID
    Provenance Provenance                // where the construct itself was written
}

type Unmodeled map[string]UnmodeledEntry
// keys are namespaced by origin: "openapi:x-rate-limit", "smithy:aws.api#arn",
// "graphql:@key", "typespec:@myOrg/decorator", "asyncapi:bindings.kafka", "erlang:opaque"
// RawValue is the source JSON preserved verbatim.

type RawConfig map[string]RawValue
// declared protocol configuration the IR models a field for but leaves untyped inside:
// Server/Channel/Message/MessageBinding `Bindings`, `ProtocolDecl.Options`
```

`Unmodeled` is the lossless escape hatch: any source construct without a first-class IR node
survives, namespaced so two formats never collide, and typed passes can promote well-known
entries (`x-ms-pagination` → `Pagination`) without losing the original. The name states the one
property every member shares — the IR does not model it — rather than borrowing one format's
word for the concept, and rather than naming the guarantee: surviving verbatim is what the field
promises about an entry, but being unmodeled is why the entry is there at all, and `Reason`
records which flavour of unmodeled it is. OpenAPI/AsyncAPI say
*extensions*, Protobuf *options*, GraphQL *directives*, Smithy *traits*, TypeSpec *decorators*,
Erlang *module attributes* — and Protobuf's own `extensions` means something else entirely
(reserved field-number ranges), which the IR models as `Model.ExtensionRanges` and
`Property.ExtensionOf`.

## What an entry carries

Each entry carries three things beyond the value. **`Reason`** says why the construct is
unmodeled, so a consumer can take the subset it cares about: the validation emitter
[boundaries](./boundaries.md#validation-only-constructs) anticipates wants `validation_only` and not
vendor noise, while a spec linter wants `degraded_lowering` and `unimplemented` and nothing else. It is
a property of the construct, never of the diagnostic emitted beside it — one diagnostic code
routinely spans preservation, weakening, and outright dropping, so it says nothing about why.
**`Targets`** maps each RFC 6901 JSON Pointer inside `Value` that writes a resolved type reference
(such as `"/$ref"`, `"/if/$ref"`, `"/mapping/cat"`, `"/defaultMapping"`, or `""` when `Value`
itself is the reference string) to the `TypeID` that reference lowered to; omitted when empty.
Stating landings as a pointer-keyed map makes kept references lossless — a consumer resolving a
specific reference inside `Value` looks up its relative pointer directly — and makes kept type
dependencies visible to `irverify` ([reachability](./type-graph.md#reachability-of-anonymous-types))
and emitters without parsing format-specific raw JSON. `irverify` holds every key to being a valid
RFC 6901 JSON Pointer (`ir/unmodeled-target-pointer-malformed`) that resolves to a JSON value
inside `Value` (`ir/unmodeled-target-pointer-unresolved`), and every value to being a non-empty,
resolvable `TypeID` (`ir/empty-type-ref`, `ir/dangling-type-ref`).
**`Provenance`** locates the construct itself rather than the node carrying it, so an emitter can
report on an entry at its own source position instead of the enclosing schema's — falling back to
the declaring position only where the entry combines several keywords into one synthesized object
and no single node addresses it (`openapi:if-then-else`, `openapi:contains`, `openapi:unevaluated`).
Such an entry's `WrittenBy` names an overlay that wrote every keyword it combines: one that wrote
the whole construct is its writer, and one that only added to it leaves it with the document that
declares it ([provenance](./provenance.md)). An `openapi:unevaluated` entry may also hold the
keyword that leaves an unevaluated one saying nothing, written just before it
([boundaries](./boundaries.md#validation-only-constructs)): that is context the entry holds
whoever wrote it, so it is not among the keywords `WrittenBy` asks after.

## Keys

A key names the origin format, then the construct — and, where one carrier holds constructs from
more than one source object, the path between them. `openapi:x-rate-limit` is the extension on the
node's own object; `openapi:info/contact/x-id` is the contact block's, kept on the document;
`openapi:encoding/<part>/x-vendor` is one form part's, kept on the content; `openapi:schema/x-a` is a
parameter's or a header's schema's, kept on the carrier beside the object's own `openapi:x-a`, and
`openapi:content/<mt>/x-a` and `openapi:content/<mt>/schema/x-a` the content entry's it chooses and
that entry's schema's, `<mt>` its media type as one escaped segment; and
`openapi:reference/<i>/x-a` is what a Reference Object writes beside its `$ref`, kept on the node
its use lowers to, `i` counting the use and then each alias of its chain, beneath
`openapi:content/<mt>/` for a parameter's or a header's content entry. The scope is
load-bearing, not decoration. Most objects lower to a node carrying an `Unmodeled` map of their own
and take no scope, but the rest ride on the nearest node that does — an info block's on the
document, a path item's on each of its operations, an encoding's on the owning content — and
several of those reach one map, where two objects each writing `x-id` would be one key whose
surviving entry depended on which lowering ran last. That is the order-dependence
[models](./models.md#composition-beside-a-union) forbids for minted node IDs, and it takes the same
remedy: a namespace of its own rather than a shared one.

A scope is a fixed path the compiler chooses, and where it addresses an object the *document* names
— one form part among several, one callback among several — that name is one segment, escaped
RFC 6901 style exactly as a pointer segment is. The escaping is what makes the scope injective and
is not cosmetic: parts named `q` and `q/x-a` otherwise write `openapi:encoding/q/x-a/x-b` between
them, and which entry survives follows the order the two were declared in, silently, in both
orders. That is the failure [models](./models.md#composition-beside-a-union) describes for a minted
node reusing a pointer, reached by a different route.

Scoped and unscoped keys stay apart on top of that, because every vendor-extension name begins with
`x-` and no scope does. A scope opens with a keyword the compiler writes, and where one scope on a
carrier extends another, what it adds opens with one too. A segment the document names may begin
with `x-`, as a callback named `x-hook` keeps its extensions under `openapi:callbacks/x-hook/`, but
only after such a keyword. The same gap separates both from the non-extension entries a shared
carrier holds under those scopes, such as `openapi:encoding/<part>/prefixEncoding`.

An `Unmodeled` entry another entry of its carrier holds whole, lying in the same source beneath it with the value
found there, is kept once, inside the `Unmodeled` entry holding it: a `readOnly` read out of an `allOf` entry
kept whole is `openapi:schema/readOnly` on one parameter and only inside `openapi:schema/allOf/1` on
another. A key the promotion policy reads is the exception, kept beside what holds it, since a
promotion reads the kept entries ([promotion](#promotion)).

A keyword an inline `allOf` entry writes is the same construct as that keyword beside the `allOf`,
so it takes the same key, reason and report there, its provenance naming the keyword on the entry:
`openapi:format`, never `openapi:allOf/1`. An inline entry is kept under a path key such as
`openapi:allOf/1` only where it is kept whole, a keyword of it being read against the rest of it or
held apart by no one key, or where the position lowers from it, as its inline principal or an entry
around one, and a level around it, the keywords beside the `allOf` among them, writes a keyword it
keeps otherwise: that key, `openapi:allOf/0/allOf/1` for an entry of an entry, then holds the
keywords so written alone, the rest of the entry lowered
([`allof-inline-residue`](../compilers/openapi.md#allof-inline-residue));
a `$ref` entry a `Model` does not compose keeps its reference's text under `openapi:$ref`, or
`openapi:$ref/<i>`, `i` its rank by that text, where one carrier keeps several
([`allof-classification`](../compilers/openapi.md#allof-classification)). A keyword several entries
write alike is one entry, its provenance the position's pointer, as no one writer's is the same in
every order of the entries; an entry kept whole is no such writer, as it holds its own.

An entry that belongs to a declaration no node represents has no carrier to scope it, so it is the
document's, keyed by the declaration's coordinate rather than a scope:
`openapi:/components/parameters/P/content/text~1plain`. A coordinate is a pointer, behind a qualifier
naming the document where that is not the source, so one pointer in two documents is two keys, and
every use of the declaration reaches one entry. It opens with no keyword, so no scope applies to it.

## What a key promises

A consumer reading an entry by its key depends on the key's spelling, so the spelling is part of the
document's contract, and who chose it decides what holds it still:

- **A vendor extension's name is the source's.** `openapi:x-rate-limit` changes when the document
  renames `x-rate-limit`, and its entry's reason is `vendor_extension` for as long as it is kept.
  So is a segment the document names, such as a form part's in `openapi:encoding/<part>/`, and so
  is a coordinate, a declaration's pointer, which moves with the declaration ([keys](#keys)).
- **An array index in a key is the source's position.** A key passing through an array, as an
  entry's `openapi:allOf/1` does, moves when the array is reordered, and can then name another
  construct's entry, as an ID through an index does ([across
  revisions](./identity.md#across-revisions)).
- **A chain position is the source's too.** The `<i>` of `openapi:reference/<i>/` counts from the
  use, 0, through every alias the chain passes, whether it writes a key or not, so an alias added
  to or removed from a chain moves the keys of every alias past it, as an index moves.
- **Everything else in a key is the compiler's spelling**: the prefix, every keyword and every
  scope, including the scope a vendor extension sits beneath (`openapi:info/contact/x-id`).
  Renaming one, retiring one, moving an entry under another scope or reason, or changing the form
  its value takes changes what a consumer reads with the document's shape unmoved, so it moves
  `IRVersion` as a change to a name does ([IR version](./ir-version.md)). A consumer built against
  one generation therefore reads one vocabulary, which each compiler's specification states rule by
  rule ([`docs/compilers/openapi.md`](../compilers/openapi.md)).
- **An `unimplemented` entry is promised to leave**, and a `degraded_lowering` one leaves when the IR
  gains a faithful home for its shape. The change that adds the field stops writing the entry, and
  its generation's entry in the [version history](./version-history.md) names the key retired with
  the field replacing it. A consumer reading one reads a stopgap with a known end, never a key that
  vanishes between two builds of one generation.
- **An `out_of_scope` or `validation_only` entry stays**, since no field is coming for it
  ([boundaries](./boundaries.md)).

No test yet holds the vocabulary to the version the way `TestIRVersion_PinsTheNames` holds a
rendered name, so a renamed key at an unmoved version is caught only in review (#1350).

## Reasons

| Reason | Meaning |
|---|---|
| `vendor_extension` | The source format assigns the key no semantics at all (`x-*` and every format's equivalent). The key set is unbounded and nothing can be inferred from the value. |
| `validation_only` | Validation logic rather than data shape: the structural picture is complete without it, and no target type system or sibling source format has an equivalent ([boundaries](./boundaries.md#validation-only-constructs)). |
| `degraded_lowering` | No faithful target for the shape as written — the IR has no combinator for it, or no target type system holds it — so it was lowered to a documented weaker shape with the original kept beside it ([boundaries](./boundaries.md#degraded-constructs)). |
| `unimplemented` | Expressible in target languages, and no boundary the IR draws on purpose: the position simply has no field for it yet. A gap expected to close — each of these is a promotion candidate. |
| `out_of_scope` | A boundary the IR draws on purpose ([boundaries](./boundaries.md#deliberate-exclusions)): runtime machinery or per-target SDK policy rather than API shape, or a construct its own format gives no meaning or effect. Kept so nothing is lost, but no node is coming — the intended consumer is an emitter policy layer, not a promotion pass. |

A home is where the IR holds a thing, one idea at two sizes: a keyword's home is the field that
holds it, and a declaration's is its carrier or its node
([one structural home per declaration](./annotations.md#one-structural-home-per-declaration);
[`allof-refinement`](../compilers/openapi.md#allof-refinement)).

`unimplemented` and `out_of_scope` are the pair worth keeping straight, because they read alike and
mean opposite things: the first is an admission (a field the IR should probably grow), the second
is a decision ([the list of exclusions](./boundaries.md#deliberate-exclusions), which exists
precisely so those constructs are never mistaken for oversights). A promotion pass mining the IR for
its next typed node reads `unimplemented` and must skip `out_of_scope`; nothing about the key or the
value distinguishes them, which is the whole reason `Reason` is data rather than a comment.

A reason of its own for a construct its format gives no effect, `no_effect`, was weighed and
declined: an emitter does the same with it as with `out_of_scope`, nothing unless a policy names the
key; a policy may name such a key as it names any other `out_of_scope` one; a promotion pass skips
both alike; and the finding's code already tells a misspelt key from a policy's. A new value would
move the IR's shape for a difference no consumer reads.

## Reporting

**Reporting a kept construct is the compiler's.** It is the stage that chose to keep the construct
rather than model it, so its specification ([`docs/compilers/`](../compilers/planned-lowerings.md))
states, for every construct it keeps under a reason other than `vendor_extension`, the diagnostic
the construct draws, or that it draws none. `Document.Diagnostics` carries those reports to every
consumer, and an emitter acts on an entry's `Reason` without reporting it again ([unmodeled
entries](../emitters/refine/unmodeled.md)).

## Why not typed buckets

Sorting entries into *typed* buckets instead was considered and rejected: the defining property
of an entry is that it is unmodeled, so anything with enough known semantics to be sorted into a
bucket has enough to be modeled properly, and sorting would make the compiler guess — a
heuristic, which invariant 6 then requires to be injectable, marked `Inferred`, and disableable.
`Reason` gives the same discrimination as data, and callers already tell formats apart by key
prefix.

## Carriers

For the escape hatch to hold, **every node that can carry source metadata has an `Unmodeled`
field** — including `Response`, `ErrorCase`, `Payload`, `Content`, `Example`, `ServerVariable`,
`OAuthFlow`, and every binding struct (new spec revisions land fields on exactly these objects).
Per-file metadata (protobuf file options) is keyed by path in `Document.Unmodeled`.

A tag is a carrier of its own though it has no ID: `TagDef.Unmodeled` keeps what a tag object
writes, whatever grouping strategy forms groups from it, so a consumer finds a tag's keys on the
tag and nowhere else it would have to search. A group a declared tag forms also keeps the tag's
vendor extensions, as it takes the tag's docs, because the group is the node with an ID, the one a
configuration names, and the node whose `Inferred` records a promotion from them
([promotion](#promotion)).

## RawConfig

`RawConfig` is the neighbouring map type, not a second escape hatch: it holds declared protocol
configuration the IR models a field for and deliberately leaves untyped inside (AsyncAPI
bindings at server, channel, operation and message level; `ProtocolDecl.Options`). Its values are
bare `RawValue`, not `UnmodeledEntry` — those entries are there because the source declared them
where the IR expects them, so there is no reason to record and no unmodelled construct to locate.

## Promotion

Several typed fields model information a source format may give no keyword for, so the only way a
document in that format can state it is a vendor extension ([the
fields](#what-a-promotion-can-fill)), and a format's keyword for a fact need not be its only
spelling, so a promotion can create a `Deprecation` itself. Reading such an extension into its field
is **promotion**, and because the format assigns an `x-*` key no semantics at all, promotion is a
heuristic — invariant 6 applies to it in full. Four rules, so that no emitter has to re-derive this
from `Unmodeled` and no two derive it differently:

1. **The mapping is injectable policy, default-on and disableable**, per compiler. Its default
   contents are conventions, not standards: nothing in any specification says `x-deprecated-reason`
   means what its name suggests, so a caller may replace the mapping outright.
2. **The extension stays where it was.** A promotion is a second reading of a preserved
   `Unmodeled` entry, never a move, and the entry keeps its `vendor_extension` reason. That is what
   makes it reversible: a consumer that disagrees with the guess reads the entry instead. It also
   makes losslessness independent of the policy — a disabled promotion loses nothing.
3. **The node keeping the extension records that it was inferred**, naming the heuristic, in its own
   `Provenance.Inferred`, or in its `Inferred` where it has no `Provenance`. That node need not be
   the one holding the field: a key on an enum can name its members, and a key on a parameter can
   fill the binding that places it. What an auditor reads is the marker beside the entry that
   explains it, so the two stay on one node, the field's node or not. A field a `$ref`'s target
   lends the property, parameter or header naming it is recorded twice: the target keeps the entry
   and its marker, and the use lists the marker too, since a use is read without resolving its
   target ([what a reference carries down](./annotations.md#what-a-reference-carries-down)) and its
   type reaches the entry. A decorator holding a promoted field keeps the entry and the marker as
   any node does; the property, parameter or header naming it holds neither in the IR, and the
   emitter's collapse carries the marker with the field
   ([decorators](../emitters/refine/decorators.md)). `Inferred` holds one string and a node can be reached by more than one
   heuristic, so the names are listed rather than overwritten, and a name already listed is not
   repeated. The list joins the names with commas in the order the heuristics first applied, none
   empty; names compare exactly, and the IR declares no set of them. `TypeRef.Inferred`
   ([type-graph](./type-graph.md#type-references)) lists them the same way. The list has a type of
   its own, `ir.Inferred`: `ir.JoinInferred` writes the form and `Inferred.IsCanonical` reads it. A
   conversion or a decoded document skips the join, and two spellings of one list would compare
   unequal, so `irverify` reports a stored list in any other form (`ir/inferred-not-canonical`),
   wherever it sits.
4. **A node that cannot record a promotion is not promoted from.** An extension on it could not
   satisfy rule 3, and a heuristic that cannot be audited is worse than an empty field. Giving such a
   node a marker is a change to the IR design, and the promotion follows it rather than preceding
   it — which is the order `Parameter` went through, and `ErrorCase`, `OAuthFlow`, `Content` and
   `OperationGroup` after it.
   `Variant` ([unions](./unions.md)) and `EnumMember` ([enums](./enums.md)) are the instances that
   carry a `Deprecation` today: each has neither marker, so no key written on either is read, though
   a key on the enum holding a member may fill that member.

### What a promotion can fill

The fields a promotion can fill, the node each one's extension is kept on, and the field that node
records it in. `TestPromotionTable_EveryNodeCanRecord` holds each row to what `ir` declares, and
`TestExtensionTarget_EveryTargetIsInThePromotionTable` each target the OpenAPI compiler declares to
a row.

| Field | Kept on | Recorded in |
|---|---|---|
| `Operation.Deprecation`, `Parameter.Deprecation`, `Property.Deprecation`, `AuthScheme.Deprecation`, `Message.Deprecation`, `TypeCommon.Deprecation` | `Operation`, `Parameter`, `Property`, `AuthScheme`, `Message`, `TypeCommon` | `Provenance.Inferred` |
| `Deprecation.Message`, `Deprecation.Since`, `Deprecation.RemovalVersion`, `Deprecation.RemovalDate` | `Operation`, `Parameter`, `Property`, `AuthScheme`, `Message`, `TypeCommon` | `Provenance.Inferred` |
| `Deprecation.ReplacedBy` | `Operation`, `Parameter`, `Property`, `AuthScheme`, `TypeCommon` | `Provenance.Inferred` |
| `Enum.Closed`, `Enum.Flags`, `EnumMember.Name` | `Enum` | `Provenance.Inferred` |
| `Union.Closed` | `Union` | `Provenance.Inferred` |
| `Operation.Stability`, `Operation.LongRunning`, `Operation.Idempotency` | `Operation` | `Provenance.Inferred` |
| `Operation.Pagination` | `Operation`, `Parameter`, `Property`, `TypeCommon` | `Provenance.Inferred` |
| `TypeCommon.Sensitive` | `TypeCommon` | `Provenance.Inferred` |
| `Property.Secret`, `Parameter.Secret` | `Property`, `Parameter`, `TypeCommon` | `Provenance.Inferred` |
| `Server.Name` | `Server` | `Provenance.Inferred` |
| `HTTPParamBinding.AllowReserved` | `Parameter` | `Provenance.Inferred` |
| `StreamDetail.Terminator`, `StreamDetail.Condition` | `Operation` | `Provenance.Inferred` |
| `StreamDetail.Terminator` | `Content` | `Inferred` |
| `Operation.ParamChoices` | `Operation` | `Provenance.Inferred` |
| `OperationGroup.Stability` | `OperationGroup` | `Inferred` |
| `ErrorCase.Retryable`, `ErrorCase.Throttling` | `ErrorCase` | `Inferred` |
| `OAuthFlow.TokenEndpointAuthMethods` | `OAuthFlow` | `Inferred` |

Some rows read across nodes. `EnumMember.Name` is kept on the `Enum` because an OpenAPI member is a
bare value with nowhere to write a key, so a key naming the members is a list on the schema. A
binding is reached from its parameter by `HTTPParamBinding.Param`, so a consumer asking whether
`AllowReserved` was inferred reads the parameter it names. The rows of a deprecation and of `Secret`
also name `TypeCommon`, the node of a `$ref`'s target, which lends a use what its keys state (rule
3); a replacement is never lent, since it names an entity of its own node's class, which a use and
its target are not. A pagination is read off the operation's keys and off keys marking a value
where it sits, its parameter, its member or the type either names, so each node whose key it read
records it. An operation writing a pagination key `true` reads the walk the document's root states
under it: the key read is the operation's own `true`, which the operation keeps and marks, and no
field of the `Document`, which has no marker, is filled from the root's entry. A promoted
`Pagination` also sets its own `IsInferred`, which says the value as a whole is
a heuristic's ([plan policy](../emitters/plan/policy.md)).

Three other places for the record were weighed:

- **The nearest ancestor with a `Provenance`** separates the marker from the entry. A key on one
  response would mark its operation, where nothing beside the marker explains it: an operation with
  a declared `deprecated: true` reads as if that were the guess, and neither error case can be told
  from the other.
- **A `Provenance` on every such struct** is correct, and locates what nothing asks to locate, since
  the entry's own `Provenance` already locates the extension. It would put a pointer on each of the
  5,753 error cases of `cloudflare/api-schemas` @ `319dc756`, and rewrite every golden holding one,
  for a marker `TypeRef.Inferred` shows needs no location.
- **A marker on the entry** would be as exact, and breaks rule 2's independence from the policy:
  an entry would differ with promotion on and off, and one the source wrote verbatim would read as
  inferred.

What the OpenAPI compiler's default mapping reads, and what it does with a value the field cannot
hold, is its rule [`extension-promotion`](../compilers/openapi.md#extension-promotion). Others of
its rules decide what reaches the IR from a document of a given minor —
[`unmodeled-dialect-fields`](../compilers/openapi.md#unmodeled-dialect-fields),
[`later-version-construct`](../compilers/openapi.md#later-version-construct), which applies the keys
beside a 3.0 schema's `$ref` as 3.1 does, each read as 3.0 defines it,
[`minor-required-fields`](../compilers/openapi.md#minor-required-fields), and
[`nullable`](../compilers/openapi.md#nullable), whose policy reads `nullable` wherever it is
written, though 3.0 confines it to a `type` beside it and 3.1 removed it, and keywords beside a
`$ref` that admit null as a nullable reference — and
[`unreferenced-components`](../compilers/openapi.md#unreferenced-components) keeps the component
entries no reference reaches.
