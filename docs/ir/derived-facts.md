# Derived facts

Part of the [IR design](./README.md). What `ir/irfacts` derives from a document and never stores.

What a document implies and does not state is derived by one per-document index,
`irfacts.Index` (`irfacts.New(doc)`), and never stored: nothing orders the derivations, and
none goes stale after a transform. Each of its indexes is built whole the first time one of its
facts needs it and never written again, so an `Index` is safe for concurrent use; a caller
that changes the document builds a new one. The package imports only `ir`, which keeps the
definitions it indexes (`Supertypes`, `IsSubtype`, `ExposedProperties`, `ComposedOf` and
`AliasBase`), and `stronglyconnected`, which finds the type graph's cycles.

The two relations `ir` walks, subtypes and exposed properties, are walked rather than indexed while
that is cheaper. An `Index` answers a relation's first questions by `ir`'s own walk, limited
in steps (`ir.IsSubtypeWithin`, `ir.ExposesWithin`), until its walks have taken as many steps as the
registry holds types, and indexes the relation then, or once another fact has. A caller asking a few
cheap questions, as `passes.Validate` does of the golden spec, pays only for the walks, and one asking
many pays for one index.

## Subtypes

`IsSubtype(t, b)` answers exactly what `ir.IsSubtype` answers ([models](./models.md#composition)),
and `Subtypes(b)` lists every declared type it holds below `b`. The index condenses the relation
into its strongly connected components and numbers them in post-order, searching depth-first down
the condensation; each component's interval runs from the least number below it to its own. A pair
whose intervals do not nest is unrelated, and a type numbered after the search reached `b`, and
before `b` itself, is below `b`. Any other pair is confirmed by `ir.IsSubtype`'s walk. There is one
only when a subtype of `b` has a supertype that is neither `b` nor below it, so a model naming two
supertypes leaves open only pairs whose base lies above it, and in a forest every question is a few
comparisons.

## Exposed properties

`Exposes(t, p)` answers exactly what `ir.ExposedProperties(t)` answers about `p`
([models](./models.md)). The relation `ExposedProperties` walks, a model leading to its `Base`,
`Implements` and `Mixins` and an alias scalar to its `Base`, is numbered the way the subtype
relation is, and a property declared by one model is exposed by that model and every type that
reaches it. A pair the numbering leaves open, and a property several models declare, are confirmed
by the walk. A mixin is a second parent, so this relation leaves pairs open more often than the
subtype relation does.

## Composition reach

`CompositionReaches(from, to)` reports whether a path of one edge or more along the edges
`ir.ComposedOf` names leads from `from` to `to`: a model's `Base` and `Mixins` and an alias scalar's
`Base`, no `Implements`, so a type reaches itself only along a cycle and an ID the document does not
hold reaches nothing. The relation is numbered the way the subtype relation is, a pair its
intervals leave open being searched from both ends. `CompositionSCCs(types,
ids)` is the one derivation here that takes a registry rather than an `Index`: it returns the
components of the composition among `ids`, each after every one its edges reach, reading an alias
scalar `ids` leaves out through to the first type `ids` holds. The OpenAPI compiler reads both while
it lowers a composition ([`allof-redeclared-property`](../compilers/openapi.md#allof-redeclared-property)).

## The type graph

Usage and recursion read one graph with two vertices per declared type: its
*shape*, what a value of exactly that type holds, and its *range*, every shape a value declared as
that type may take. A type is *polymorphic* when the model it names, read through its alias
scalars, has a `Discriminator` or is `Abstract`; a value declared as any other type is of exactly
its shape.

| From | To | Through |
|---|---|---|
| a shape | the target's range when it is polymorphic, its shape otherwise | what a value holds: a model's properties and catch-all (value, key, patterns), a union's variants, a list's element, a map's key and value, a tuple's elements and rest, and what an encoded value holds once decoded (`Encoding.Schema` on a property, a scalar or a list, [constraints](./constraints.md)) |
| a shape | the target's shape | what a model composes: `Base`, `Implements`, `Mixins` |
| a shape, a range | the target's shape, its range | what a scalar names: its `Base` |
| a range | its own shape, and each direct subtype's range | the shapes a declared value may take |

Composition reaches a shape and never a range, so a subtype that includes its discriminated base's
members does not thereby reach the base's other subtypes, and a base routing to its own subtype is
no cycle. A discriminator's mapping and default, a default or example value, an encoding's wire
type, a template argument and an availability record name types too, but none puts a value of one
type in a value of another, so none is an edge.

## Usage

`Usage(id)` flags a type as the client's side of the wire sees it. `Input` and `Output`
say which way a value travels — the client writes it, or reads it — and `Error` and `Multipart` in
what role, so a type in an error payload carries the side it travels on beside `Error`.

| Root | Flags |
|---|---|
| an operation's parameters, request, request stream and RPC input type | `Input` |
| its responses' and its default's payloads and headers, its response stream, its long-running polling and final types | `Output` |
| its errors' and each service's common errors' payloads and headers | `Output` and `Error` |
| the messages a messaging binding sends, or receives; its reply's travel the other way | `Input`, or `Output`; both for a direction neither send nor receive |
| each channel's parameters, each auth scheme's credentials | `Input` |

A payload names its contents' types, stream items and file contents, and the headers of their parts;
a header names its type and what its encoding decodes to. An operation the API starts — one its HTTP
binding marks `Inbound`, or one a binding names among its callbacks — swaps `Input` and `Output`,
its errors included. A flag spreads from a root's vertex along every edge, and a property's field
arguments (`Property.Args`) make the types they name `Input`, since a client writes them to select
the field whatever it reads back. `Multipart` marks only a multipart body's own type and the types
its alias scalars name, not the types nested in it. An operation's `Default` is classed neither
a success nor a failure ([responses](./responses.md)), so its types are not marked `Error`. An
operation past the bounds of `ir.ForEachOperation`, nested deeper than `ir.MaxGroupDepth` or past
`ir.MaxWalkSteps` groups and operations, is not read, and `Index.OperationsTruncated` says so for the
usage, correlation and owner paths it reads; a type no root reaches has usage 0.

## Recursion

`Recursive(id)` reports whether a type's shape lies on a cycle of the graph — a
value of exactly that type can hold, at any depth, one of the same shape — and `TypeSCC(id)` lists
the types whose shapes share its strongly connected component. A reference to a polymorphic base
counts every subtype it may hold, so a subtype holding its own discriminated base is recursive. A
cycle through composition alone, which the IR permits, is reported too.

## Correlation keys

`CorrelationKey(id)` answers what an entity of any class is called across revisions of its document,
and `EntityByCorrelationKey(key)` answers the reverse: a key built from what the document names the entity by,
never from a file's location or an array position, save a tuple element's, which is its identity
on the wire, so it survives the edits that move an ID
([across revisions](./identity.md#across-revisions)). An entity keeps its key through a reordered
array, a schema moved within its file or to another file, and an `allOf` entry inserted before
the one declaring a property; an operation keeps its own through a renamed path variable and a
renamed `operationId`. A rename of the name the key is built from moves the key too, and nothing
derived carries an entity whose pointer and name both change ([open
question 5](./open-questions.md)): it reads as one entity removed and another added, and what was
keyed by its old ID is the generation's to report.

An entity named for itself takes a key of its own:

| Entity | Key |
|---|---|
| operation, other than a callback | its method and route, each path variable written `{}`, a webhook's event name taking the place of the route; one no HTTP binding places, or that shares its route with another operation, its declared name (`Naming.Source`, an OpenAPI `operationId`) |
| named type | its declared namespace (`TypeCommon.Namespace`) and its declared name; a primitive, its kind |
| service, auth scheme | its declared name |
| group | its ID, which a rule mints from a name and never from a position ([groups](./identity.md#operation-groups)) |

An operation is keyed by its route rather than its `operationId` because the route is what a client
calls and OpenAPI holds unique, while a later revision can hand an `operationId` to another
endpoint. Between the golden spec's revisions c92b9b0f and 319dc756, three months apart and
compiled by morphic @4ac3031d, nine `operationId`s moved to a new endpoint while the old one kept
its route and its ID under a new name, so a key built from them matched each old endpoint to
another; nineteen operations, those nine among them, kept their route and ID under a renamed
`operationId`, so such a key never matched them to themselves; and one route moved under an
unchanged `operationId`, the one case it carried that the route misses. In the three months before,
from ef715956, 48 operations gained their first `operationId` on an unchanged route, which moves
such a key too.

Every other entity is keyed by a position that names it, its holder's key extended by one segment:

| Entity | Position |
|---|---|
| parameter | its operation, where the parameter travels and its wire name, a header's in lower case, or for a [prefix binding](./http-binding.md#prefix-bindings), which names no field of its own, where it travels and its prefix, a header's in lower case; one no binding places, its name |
| property | the model declaring it, and its wire name. The anonymous models a model composes in place are part of it: their properties are keyed as its own, each wire name keying the declaration the model's [flattening](./models.md#the-flattening) takes and none it overrides |
| field argument | its property, and its name |
| header | the response, error, default or stream item declaring it, or the property a multipart part encodes, and its name in lower case, or for a [prefix header](./responses.md#prefix-headers), which names no field of its own, its prefix in lower case |
| enum member | its enum, and the member's key ([member identity](./enums.md#member-identity)) |
| server | the service or operation naming it, or the response and link that name it, and its URL template |
| callback operation | the operation declaring it, the callback's name and the method; the runtime expression is a detail of where the request goes, so a rewritten one keeps the key, unless the name keys two operations of one method, which only their expressions tell apart |
| anonymous type | a parameter's schema; the content of a request, a response, an error or a default, by the conditions and media type, and that content's stream item and file contents; a stream's events and initial message; an RPC input; a long-running operation's polling and final types; an auth scheme's credentials; a property's or a header's type; what the encoding of a property, a header, a list or a scalar decodes to (an OpenAPI `contentSchema`); a catch-all's value, key and patterns; a list's element, a map's key and value, a tuple's element by its position and its rest, and a scalar's base; an anonymous model another composes in place, by the composing model's key and `allOf`; and a variant's type, by the tag a discriminator maps to it, its wire name in a key-tagged union, else its declared name |

An entity several positions name takes the least of their keys, so its key is the same whatever
order the document declares them in. A key no two entities of a document share identifies one. Where
two share one, as two components of one name in two documents do, or two anonymous models one model
composes in place, the key identifies neither and `CorrelationKey` reports none for both, and they key
nothing through it, because a wrong match is the failure the key exists to prevent. An entity with
no key is matched by nothing, so a consumer reads it as removed in one revision and added in the
other. The key is derived and never stored, as every fact here is: it needs only what the document
already holds, and a stored copy would add to every node a document that is already several times
its source ([consumers](./consumers.md#size)).

A key is opaque, compared only for equality, and only with one the same derivation produced. A
consumer comparing two revisions derives both sides' keys in one build. One that stores keys
records `irfacts.CorrelationVersion` beside them, the version of the derivation, which moves with
any change to how a key is derived; across a change of it a stored key matches nothing, so a
changed derivation costs matches rather than handing one entity another's state. `IRVersion` is
not that version: it refuses a document, and a change to the derivation changes none.

On the golden spec (spec @319dc756, compiled by morphic @fb5ae802f), every operation, parameter,
group, server, service and auth scheme has a key, every operation by its route, as do 37,510 of its
41,234 types, 47,367 of 49,390 properties and 29,637 of 32,312 enum members. All but two of the
entities without one lie beneath a union variant nothing in the document names, untagged or a
discriminator maps no tag to; the two are anonymous models one model composes in place. Against the
spec's revision b7e65ddd, 44 entities whose IDs moved are matched by their keys, and one ID stays
while naming another entity:
`type/anonymous/paths/~1organizations~1{organization_id}~1accounts/get/parameters/10/schema` is the
`direction` parameter's schema at b7e65ddd and the `status` parameter's at 319dc756, and their keys
tell them apart. Against c92b9b0f, each of the nineteen operations that kept its route and ID under
a renamed `operationId` is matched to itself. Deriving every key of the golden spec takes about
150 ms, against a compile of about 6 s.

## Owner paths

`OwnerPath(id)` returns the names that together name an anonymous type: its owner's first, and its
own position last. An owner is a declared type, an operation, a service, a channel, a message or an
auth scheme, or an anonymous type that several of them reach (below). The enum that the member
`plan` of the component `Zone` holds has the path `Zone`, `plan`, and a body written inline in the
response of `getZone` has the path `getZone`, `response`. An emitter that declares the type names it
by them ([naming](../emitters/refine/naming.md#anonymous-type-names)).

A type's `Hint` alone does not tell it from others, since a compiler composes one of the nearest
position, so every type in positions of one name shares it: each inline response body is `response`.
The path needs nothing of the source format. Each step is a `Naming` the document holds, its
spelling kept, or a word for a position no source names:

| Held by | Step |
|---|---|
| a model's property, a field argument, a parameter, a header, a union's variant | its name |
| an operation's request body, or an RPC input | `request` |
| an operation's response of no status, else the one of its lowest status that is not informational, a range ordered by its first status and then its last | `response` |
| any other response | the words of its hint, which in OpenAPI are its status, and `response`, such as `202_response`, or `2_xx_response` beside a `200` |
| an operation's default | `default_response` |
| an error case for exactly every 4xx | `error` |
| any other error case | the words of its hint and `error`, such as `404_error` |
| a response or an error case the source names | that name |
| a stream whose element nothing else holds | `event` and `initial`, a request's `request_event` and `request_initial` |
| a long-running operation's type nothing else holds | `polling` and `final` |
| a service's common error, a channel's parameter | the service's or the channel's name, then the step as an operation's |
| a message, an auth scheme | its name, then `payload`, `headers` or `credentials` |
| a list; a tuple; a map or a catch-all | `item`; `item_1` and on, and `rest`; `key` and `value` |
| a catch-all's pattern | `pattern` |
| a content's stream item and a file's contents | `item`, `file` |
| what an encoding decodes to | `content`, after what is encoded |
| a scalar's or a model's base; a model's mixin; an interface a model implements | `base`; `mixin`; `interface` |
| a subtype a model's discriminator routes to | the tag, or `default` |

- **A declared type's path comes before any other.** A type a declared type holds, at any depth, is
  named from one, so no operation names it.
- **Of several paths the shortest is taken**, and of equal ones the least by the names along it,
  compared by their words, then their spelling, then the rest of what each name holds. A stream or a
  long-running operation can name again what a body holds, so it names a type, and what the type
  holds, only where no other position does, whatever its length, and is otherwise no owner of it. No
  declaration order is read but the one a step states: an element's index in a tuple, `item_1`, and
  a union's inline branch that neither a title nor a `$ref` names, which its compiler hints by its
  index, `variant_0`.
- **A type two owners reach is named by neither.** A parameter, a header or a body that two
  operations use, or a type that the bodies of two hold at any depth, could be given a lesser path
  by an operation added later. So where no declared type holds it, its path is its own `Hint` alone,
  and it is the owner of what is reached through it alone. In a cycle that several owners enter at
  two of its types, each type is named so. A body, a parameter or a header that one operation uses
  at two positions whose paths differ, such as under two statuses, is named so too. A compiler
  composes a component body's hint of the component's name and a parameter's of its own name, and
  one that two such types share, such as `direction` for eight parameters of the golden spec or
  `response` for a body two path items use (GitHub #2157), leaves them to a numeric suffix.
- **What a model composes in place is the model's own**: a member an anonymous model it composes
  declares is named from it, unless that model has a path of its own no longer than its composer's,
  which then names the member. What a union it composes holds is named through that union's own
  step, such as `mixin`.

Two positions whose steps have one name give their types one path, such as the contents of one body
under two media types, a path and a query parameter of one name, a member named `value` beside the
catch-all's, two mixins of one model, two patterns of a catch-all, and two parts of one body with a
header of one name. Each type there shares its words with the other, and a suffix tells them apart.
So do two owners of one name: two declared types whose names have the same words, as of two
documents or namespaces, two OpenAPI operations that state no `operationId` and whose methods and
paths have the same words, and, in a format that scopes a name by its group or channel, two
operations or messages of one name. No compiler built yet lowers such a scope, and the first that
does settles whether the group's or the channel's name leads the path.

It has no path for a type the source names, nor for one no declaration holds, such as a schema only
a `not` names. An emitter that declares such a type names it from its `Hint`. An operation past the
bounds of `ir.ForEachOperation` is not read, and `Index.OperationsTruncated` says so.

**What an edit renames.** An operation added to the golden spec renames none of its 29,549 models,
enums and unions, whether it writes its bodies inline or uses the spec's shared parameters, where
naming them by their hints can rename thousands. 52 of them render as another type does and take a
numeric suffix (spec @490dda2e, compiled by morphic @3afbe988, each name its words joined in
PascalCase and resolved by `ident.Resolve` in one scope). What moves a type's path is an edit to a
name along it, and one that changes which positions hold it or the shape its holder lowers to, such
as:

- a second owner reaching a type one alone reached, and the removal of the second: a second
  operation using a component's body, or one that refers to a member written inside a body two
  others share, which that body named until then. A further use of a type two owners reach moves
  nothing, bar the first body, parameter or header to hold one that only streams and long-running
  operations named;
- a reference from a declared type: the first, whatever its length, and a later one giving a shorter
  path, or an equal one lesser by name;
- a status lower than the one its response has, as a `2XX` is beside a `201`;
- a schema added between the type and its holder, or a position of it moved: a branch added to a
  union or beside a `null`, which moves an index, a title or the union itself; a `oneOf` beside an
  object's members, which its branches then hold; a second declaration of a member; and an element
  inserted in a tuple;
- a declaration that changes a hint along it: a component or a sibling branch writing the words of a
  branch's or a shared body's `title`, which then names nothing.

Naming what a shared type holds by its own hint too was weighed, since a reference into a shared
body would then move nothing. On the golden spec, each of whose 27,463 references names a whole
component, 82 types would take a suffix rather than 52, and using 30 components a second time would
rename 74 rather than 59 (spec @490dda2e, compiled by morphic @13864f33).

A path that stays can still render otherwise: a type added whose name has the same words, a
component `ZonePlan` beside the member `plan` of `Zone`, can take the name and leave the other a
suffix ([collisions](../emitters/refine/naming.md#collisions-and-the-names-a-generation-shipped)).
