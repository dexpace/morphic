# IDs

Part of the [IR design](./README.md). How a named entity is identified: the grammar every compiler
shares, the rule for each class of ID, and what `irverify` holds them to.

```go
type TypeID string        // e.g. "type/openapi/components/schemas/User" or "type/anonymous/paths/~1users/get/responses/200/content/application~1json"
type OperationID   string // operation identity, same construction
type ServiceID, GroupID, ChannelID, MessageID, AuthID, PropertyID, ParameterID, EnumMemberID string
type ServerID string
```

IDs are opaque to consumers but constructed deterministically by compilers from the source pointer
of the defining occurrence, so the same input always yields the same IDs (stable snapshots,
cachable, diffable). An ID identifies an entity within one document; across two revisions it does
so only while the entity's pointer is unchanged ([across revisions](#across-revisions)). IDs are
never derived from display names and never rewritten by renames. The `dedup` pass may alias two
structurally identical anonymous types; aliases are recorded so both IDs stay resolvable.

## The ID grammar

The shape around the pointer is one grammar every compiler shares: a kind prefix (`type`,
`operation`, `property`, `service`, `operation-group`, `auth`, `parameter`, `enum-member`, `server`,
`channel`, `message`), then the namespace, then the path. Only the path is the format's, because a
JSON Pointer, a GraphQL structural path and a protobuf fully-qualified name are different things and
nothing outside the format can compute one. Whatever the format, `Provenance.Pointer` records the
path as an RFC 6901 pointer, and the ID's path is that pointer without its leading `/`: a protobuf
full name is one segment, so `acme.v1.UserId` is recorded as `/acme.v1.UserId`. A node a
lowering *mints* rather than finds takes a namespace of its own, so no pointer a reference can spell
ever reaches it — the general form of the rule [models](./models.md#composition-beside-a-union)
states for distributed unions and for the union a routed subtype composes. A minted key's path may
name no construct of the source: the variant a position `P` distributes from the union an inline
entry `k` of its `allOf` writes takes `P/allOf/-/k/` and the rest of its branch's path, and `-`
names no element of an array (RFC 6901 §4), so no pointer and no other minted key spells it. The
OpenAPI compiler's fold of a field's declarations mints at `<schema>/allOf/properties/<name>` in the
`composed` namespace, the schema the narrowest holding every declaration, a path no schema is written
at, so the ID is a function of the set of declarations
([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)). The node a
branch listing several types lowers each type to, where a rest split by kind is distributed over
them, sits at its variant's key and `/type/-/<i>` in the namespace of a node found there, as no
pointer names a node beneath `type`, a string or a list of strings: a `$ref` to it resolves to
nothing.

## Across documents

A source can span documents: an OpenAPI description split across files is one. A node another
document declares lives in that document's namespaces, which are the source's own qualified by the
document, so one pointer in two documents is two IDs and each ID's path is still the pointer its
node records; its `Provenance.Source` names that document's `Sources` entry
([provenance](./provenance.md)). The qualifier is an `@` and the document's location from the
source's directory, as one segment, escaped as RFC 6901 escapes a token:
`type/openapi@schemas~1pet.yaml/components/schemas/Pet` is the `Pet` component that
`schemas/pet.yaml` declares. The location, not the entry's index, qualifies it, so an ID moves only
when its document does. A document's label is its location from the directory its source lies in,
whatever spelling names it, a relative path, an absolute one or a `file:` URI; an absolute reference
changes no label, and a URL is labelled as it is spelled once normalized, one way for every
spelling. Operations, parameters and the security schemes the source's `securitySchemes` names are
named by where the source mounts or names them, so they take the source's namespace whichever
document declares them; a scheme an OpenAPI 3.2 requirement key reaches outside them is named where
it is declared ([unresolved schemes](#unresolved-schemes)).

## Across revisions

An ID is a function of where its entity sits in the source, so two revisions of one API agree on an
ID exactly where they agree on that position. Two kinds of edit break the agreement, and they fail
in opposite ways:

- **A renamed position gives new IDs.** Renaming a path, a component or a document, or moving a
  schema within its file, changes the pointer of the entity and of everything beneath it, so a
  consumer comparing by ID reads one entity removed and another added.
- **A reordered array gives an old ID to another entity.** A pointer through an array names a
  position in it, so an entry inserted before it moves the next revision's entity onto the old
  index: `type/anonymous/paths/~1things/get/parameters/0/schema` is the `sort` parameter's enum in
  one revision and the `color` parameter's in the next, once `color` is listed first. The same holds
  for every other array a pointer passes through: `allOf` entries, `anyOf` and `oneOf` branches,
  `prefixItems`, a list of `type`s, an `enum`'s values and a list of `servers`. A consumer
  comparing by ID then attaches one entity's state to another, a wrong match rather than a missing
  one, and nothing about either ID shows it. The golden spec's own history holds a case
  ([correlation keys](./derived-facts.md#correlation-keys)). On the golden spec 10,122 of 41,697
  types, 13,466 of 32,291 enum members, 5,871 of 49,434 properties and all 8 servers have an ID
  that passes through an array index (spec @319dc756, morphic @b206dc99):

  ```bash
  morphic compile openapi.json | jq -c '[.. | objects | .id? | strings | select(contains("/"))]
    | group_by(split("/")[0]) | map({key: .[0] | split("/")[0], value: [length, (map(select(
      test("/(parameters|allOf|anyOf|oneOf|prefixItems|type|enum|servers)/[0-9]+(/|$)")))
       | length)]}) | from_entries'
  ```

So an ID is never, on its own, evidence that two revisions hold the same entity. What carries an
entity across revisions is its [correlation key](./derived-facts.md#correlation-keys), built from
what the document itself names the entity by and never from an array position, save a tuple
element's. A consumer that keys state by ID across revisions trusts a match only where the
correlation key agrees too, and treats a match on the key alone as the same entity moved. A diff of
two revisions, inside Morphic or outside it, rests on the key for the same reason.

## Primitives

Primitives are the one exception, and only because the rule's premise does not hold for them: a
primitive occupies no source position, so there is no path for a format to own. Its identity is its
`PrimitiveKind`, and its ID is `type/primitive/<kind>` — derived by `ir.PrimitiveTypeID` rather than
by any compiler, `ir` being the only place that can compute it. Two documents lowered from different
formats must reach that same node for the same kind, or they disagree about the identity of the same
type. The `primitive` namespace is reserved for exactly those nodes: anything else addressed there
either collides with the primitive of that kind or squats the name of the next one. `irverify` holds
both halves — `ir/primitive-id-not-derived` and `ir/primitive-space-reserved` — for every document,
whatever produced it.

Having no source position, a primitive names no source either: its `Provenance.Source` is
`NoSource` ([provenance](./provenance.md)). An index beside the empty pointer would say that file's
whole document declared a node every source reaches by kind. `irverify` holds every document to it
(`ir/primitive-names-source`).

## Unresolved schemes

A scheme of kind `unresolved` ([auth](./auth.md#unresolved-schemes)) is minted for a name that
reaches no mechanism. Its ID is `auth/unresolved/<path>`, the path that format gives a declaration
of that name: `auth/unresolved/components/securitySchemes/pages_upload_token`. The path is the
name's, so a name is one node however many requirements use it, and none of them is first. The
namespace keeps it from the pointer's own ID, even where a broken entry sits at that pointer. A
scheme lowered from such an entry records the entry's pointer, as any node does. One nothing
declares records none: no position writes it, and a pointer under `components` would name something
the document does not hold, so `irverify` has no pointer to compare its path with, as it has none
for `server/default`.

An OpenAPI 3.2 requirement key that is a URI names a scheme by position. One declared outside the
source's `components/securitySchemes` takes the ID its pointer derives in its own document, the
document's qualified space for another document's:
`auth/openapi/x-schemes/extra`, `auth/openapi@schemes.yaml/components/securitySchemes/shared`. One
landing on nothing, or on an object that names no mechanism, is minted in `unresolved` like any
scheme of that kind, from the key and the document writing it: the path a declaration of that name
has, behind the document's qualifier for another document's,
`auth/unresolved/@schemes.yaml/components/securitySchemes/#~1x-missing`, which no pointer spells. So
one key two documents write is two schemes, and the space stays the one below. Such a scheme is
placed at the source's root, as one nothing declares is, so its path has no pointer to agree with.

`unresolved` is `ir.IDSpaceUnresolved`, one spelling for every format, since `irverify` holds the
kind to it whichever format minted the scheme. A consumer reads the kind, an ID being opaque to it.
The namespace is reserved, like `primitive`: `irverify` reports a scheme of that kind outside it,
and one of any other kind inside it (`ir/unresolved-auth-space`).

## Named entities

Every named entity has an ID — including services (Thrift `service B extends A`, WSDL 2.0
interface extension, and Cap'n Proto interface inheritance all reference services by identity),
messages (AsyncAPI reuses one named message across channels, operations, and replies) and servers
(a service, a channel and an operation each name the servers serving it; [servers](./servers.md)).

## Operation groups

An operation group is the plainest minted node. OpenAPI has no construct that is a group: a Tag
Object is metadata about a name, and an operation may use a tag no Tag Object declares. The rule
that forms the group therefore mints its ID, in a namespace named for the rule — the OpenAPI
compiler's are `operation-group/tags/<tag name>`, `operation-group/path-prefix/<first segment>`,
`operation-group/extension/<segment>/<segment>…` for the group path a vendor extension states, and
the two singletons `operation-group/default` and `operation-group/webhooks`. A format that declares
its groups (a TypeSpec interface, a Smithy resource, a protobuf service) takes the declaration's own
coordinate as the path, as it does for any other entity. Either way the ID is unique across the
whole document, nested groups and every service included, because a consumer keys a group by it
alone; `irverify` reports a repeat as `ir/duplicate-group-id` and an absent one as
`ir/empty-group-id`. The group's `Naming` is never part of it, so two groups that render the same
words stay two entities, and what an emitter does about that collision is a rendering decision it
makes by rank, a name the source declared and nothing shaped first, and then by ID
([naming](../emitters/refine/naming.md#collisions-and-the-names-a-generation-shipped)).

## Parameters

A parameter is identified by the operation it belongs to, its name and its location. The OpenAPI
compiler's are `parameter/openapi/<operation mount pointer>/parameters/<name>/<in>`: the mount is
the pointer the operation is lowered at, the name is one escaped RFC 6901 token, and `<in>` is the
source's location. A path-item parameter copied into two operations is two parameters, one ID
apiece, and a path item reached from two paths gives each mount's parameters IDs rooted at that
mount. The mount rather than the declaration scopes it, which is the reason an operation is
identified by its mount (#107), and for the same reason a parameter is exempt from the agreement
below: its provenance records the declaration it was read from. No list index is used, so reordering
a parameter list renames nothing unless the list repeats a name, as spelled, and location. OpenAPI
forbids a repeat, a header's name compared in any case as HTTP compares it, but one reached through
a `$ref` gets past the bundled parser's check, and both parameters are kept: the first in list order
has the bare ID, each repeat of one spelling appends its occurrence number as one more token
(`…/<in>/2`), so `X-Trace` beside `x-trace` keeps the ID each has alone, and the compiler reports it
(`openapi/duplicate-parameter`), in every list the source writes whether or not an operation lowers
it. The path is injective and the only rule minting into kind `parameter`, so it takes the format's
own namespace, `openapi`, with no space of its own.

Two things are left open. Nothing holds a parameter's ID beneath its own operation's: `irverify`
checks it against the grammar, and the OpenAPI compiler roots both at one mount, but a parameter
carrying another operation's path is not reported. And `Property.Args` holds `Parameter`s too, but
no compiler lowers field arguments yet, so their IDs have no grammar; the first compiler that mints
them fixes it here.

## Enum members

An enum member is identified by the enum that declares it and the value it holds:
`enum-member/<the enum's namespace>/<the enum's path>/<key>`. The member lives in the namespace of
its enum's own `TypeID` (`openapi` for a component schema, `anon` for an inline one, `composed` for
one a merge mints) and beneath its path, so it needs no namespace of its own: only enums hold
members. `irverify` holds it there (`ir/member-id-scope`); a member records no pointer for the
agreement below to compare, so that scope is what ties the two IDs together. The key, and the number
a repeated value appends after it, are described in [enums](./enums.md#member-identity).
`ir.EnumMemberIDFor` derives the ID from the enum's ID and the key `ir.EnumMemberKey` reads off the
value, so a compiler and a pass building an enum reach one ID, and an `ir.Editor` lets an edit add
it, as only that member can hold it ([architecture](../architecture.md) §2.2).

## What irverify holds

`irverify` holds every class of ID that has a kind prefix to the grammar, in three ways. An ID is
well-formed (`ir/id-malformed`). It carries the pointer its node records, where the node records the
pointer its path was derived from (`ir/id-provenance-disagreement`). And it lives in a namespace the
document declares (`ir/id-space-undeclared`).

The first two cannot tell every lost separator. Shape alone does not: `type/anonymousaddr` reads as
a namespace named `anonaddr`. Agreement does, but only where a node records its pointer. A type, a
security scheme, a server and a property are held to it. An operation is not, because its provenance
records where its body is declared and its ID where it is mounted, and the two differ for an
operation reached through a `$ref`'d path item or callback (#107); a parameter is not, for the same
reason, and neither is a channel or a message, which a format can mount at one pointer and declare
at another through a `$ref`. A service records no pointer, and a group, formed by a rule from every
operation sharing a key, has no single position to record.

The declaration is what sees them all. A producer states the namespaces it mints IDs in as
`Document.IDSpaces`, keyed by kind prefix and built from the constants it derives IDs with, as it
stamps `IRVersion`. An ID that lost its separator is then in a namespace nobody declared, whatever
its class and whether or not its node records a pointer. A type in the primitive namespace, which is
`ir`'s, needs no entry. A document declaring nothing while carrying IDs is reported once
(`ir/id-spaces-absent`). The declaration must itself be usable: keyed by real kinds, a kind with no
namespace left out, each list sorted by the byte order of its UTF-8 spelling and without repeats, no
empty namespace and none carrying the separator (`ir/id-spaces-unknown-kind`,
`ir/id-spaces-not-canonical`, `ir/id-space-invalid`). It is a vocabulary and not a usage report, so
a namespace no ID uses is not an error here; a compiler's own test holds its vocabulary to what its
corpus uses, in both directions. In this repository a lint rule also holds a compiler to building a
namespace only from a literal, which is where a path gets glued on, or through the framework's
qualifier for another document (`compilerkit.Space.Qualified`). Every class of ID has a kind prefix, a
channel's `channel` and a message's `message` among them, so every ID is held to its shape and to
the declaration.

## IDs as references

An ID held as a reference — a field, a slice element, a map key or value, anywhere but the declaring
entity's own `ID` — names an entity, so it is never empty. A reference a position may omit is a nil
pointer (`Operation.OverloadOf`, `Reply.Channel`), as an optional type is a nil `*TypeRef`
([type-graph](./type-graph.md#type-references)). A few positions document an empty value as
meaningful: `Discriminator.Default`, whose zero value means no default; `Discriminator.Property`,
empty when `PropertyName` or `TupleElementIndex` locates the tag instead
([models](./models.md#discriminator)); `Idempotency.TokenParam`, empty on an operation that is not
token-keyed; and every field of an `EntityRef` but the one of its entity's class. Which positions
those are is one table in `ir`, read by both checkers through `ir.EmptyReferences`.

An empty reference anywhere else is `ir/empty-<noun>-ref`, from `irverify` and, as an error, from
`passes.Validate` alike, and a `passes` check that reads a required ID leaves an empty one to that
report, so the defect draws one code (#575). Two empties are outside it, each reported by
`irverify` alone: an entity's own empty `ID`, which is `ir/empty-<noun>-id`, and an empty
`TypeRef.Target`, which is `ir/type-ref-no-target` ([type-graph](./type-graph.md#type-references)).

A registry node's own `ID` is its declaration and never a reference. Where a registry keys a node by
an ID other than its own, the defect is `ir/<noun>-id-mismatch` alone, from `irverify`; neither checker
also calls the node's `ID` a dangling reference, though a reference held inside that node to an
undeclared ID still dangles. An empty key is no ID: `irverify` reports it as `ir/empty-<noun>-id` in
the mismatch's place, and `passes.Validate` reads the document without what a registry files there, so
an empty reference, which names nothing, resolves to nothing, and the node filed there is held by
`irverify` alone.

## Why IDs

This is the direct answer to oagen's name-keyed registry (collision merging that reports nothing,
string-rewrite ref fixing) and Kiota's name-keyed children (collision reconciliation logic), and
adopts the intent of TCGC's `crossLanguageDefinitionId`.
