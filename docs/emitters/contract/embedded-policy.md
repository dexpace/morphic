# Policy and hints a document embeds

A document often carries its SDK's configuration as vendor extensions: retries and timeouts at the
document and on an operation, the statuses that count as failures, method and parameter names, the
sub-client an operation belongs to, an operation exposed under a second name, a parameter every call
sends. The compiler keeps each verbatim, an `Unmodeled` entry of reason `vendor_extension`, or
`out_of_scope` where the IR declines to model it, as it does a key its format does not define
([unmodeled](../../ir/unmodeled.md#reasons)), and left there every emitter would parse them its own
way. So one reader, `emitters/vendorextensions`, turns them into the two inputs they configure, [runtime
policy](runtime-policy.md) and [shaping hints](shaping-hints.md), each a layer below the project's.

```go
package vendorextensions

type Mapping map[string]ConfigBinding // an extension's key as Unmodeled holds it, such as
                                      // "openapi:x-sdk-retries", → what it configures

type ConfigBinding struct {
    Kind            ConfigKind // the input the key configures
    Path            []string   // the member path inside that config's JSON form
                               // (runtime-policy.md#delivery, shaping-hints.md),
                               // such as ["retry", "maxAttempts"] or ["rename"]
    FromOtherObject bool       // the key is another object's, held on the node for it, enclosing
                               // or enclosed: "openapi:pathItem/x-sdk-retries", a path item's on
                               // an operation, or "openapi:schema/x-a", a schema's on a parameter
}

type Layer struct {
    Policy runtimepolicy.Layer          // the lowest layer of runtime policy
    Hints  map[string]hints.ShapeHint   // the lowest layer of hints, by entity ID, as
                                        // emitters.Input.Hints is keyed
}

type ConfigKind string         // "policy" | "hint"

func Read(doc *ir.Document, m Mapping) (Layer, []ir.Diagnostic)
```

The engine calls `Read` once per document, before it resolves the layers, so an emitter sees only
the resolved policy and hints and never an extension (INV1).

## What a key configures

A key configures the node holding it. An object that lowers to no node has its keys held by the
nearest node that does, under a spelling of their own ([keys](../../ir/unmodeled.md#keys)): an
OpenAPI path item's `x-sdk-retries` reaches each of its operations as
`openapi:pathItem/x-sdk-retries`, beside an operation's own `openapi:x-sdk-retries`, and so
configures each of them. A mapping names each spelling it reads, another object's with `FromOtherObject` set,
whether that object encloses the node's (a path item's) or is enclosed by it (a parameter's schema,
under `openapi:schema/x-a`, or its content entry's). The reader derives no spelling from another: where a scope ends in a key is each compiler's
([`vendor-extensions`](../../compilers/openapi.md#vendor-extensions)), an operation's own `x-a/b`
being `openapi:x-a/b`, so stripping a scope would make the reader know the format (INV1), and
stripping any would read an operation's `openapi:responses/x-…` key, its responses object's, as the
operation's. A `policy` key on the document configures every operation, and one on an operation
configures that operation, `Layer.Policy.Ops` keyed by its `OperationID`
([layers](runtime-policy.md#layers-and-operations)). A `hint` key configures the node's own ID, so a
key mapped to `rename` on a parameter renames that parameter, on an operation that method, and on a
service that client. A `hint` key on the document configures its service where it has only one, as
every OpenAPI document does, since the document holds what its root writes; where it has several,
the key is misplaced. A key a mapping names on any other node, such as a `policy` key on a property,
configures nothing and is reported as a warning `emitters/vendorextensions/misplaced`.

Two keys of one node conflict only over a leaf both write: runtime policy's leaf ([what a layer
writes](runtime-policy.md#what-a-layer-writes)), or a `ShapeHint` field, an `Extra` entry each. A
key whose `Path` names a member above leaves writes those its value holds, so one mapped to
`["retry"]` beside one mapped to `["retry", "maxAttempts"]` meet at `maxAttempts` alone. Of two
writing one leaf, a key with `FromOtherObject` unset takes precedence over one with it set, two whose values
for the leaf are equal set it together, to the value of the key whose spelling sorts first, and any
other pair is a warning `emitters/vendorextensions/conflict` that sets the leaf from neither, since which to
take is no fact the document states. Values are equal as the leaf reads them: a scalar by its
decoded value, a `Backoff` member by member, and a list as a set, so `[429, 503]` agrees with
`[503, 429]`: nothing reads the order of a list a key sets, the status lists, `Events`, `ForbiddenOptionKeys`,
`AgentEnvVars`, whose products go out in their names' order ([runtime
policy](runtime-policy.md#what-a-layer-writes)), `ClientParams` and `AlsoMount`, or an entry's
second writing. Two generators' keys for one fact often sit on one operation, and need not agree: of
the golden spec's 291 operations carrying both `x-stability` and `x-fern-availability` (spec
@bc6fad24, morphic @fa253fe19), 229 write one value alike, 2 spell one tier two ways, `stable` and
`generally-available`, 52 name two tiers and 8 set `x-fern-availability` to `deprecated`, which
names none. So agreeing keys are no conflict to report, and disagreeing ones are what a valid
document holds, each generator reading its own: the 52 are why a conflict is a warning, which leaves
the SDK's author to name one key or set the leaf in the project's layer, where an error would fail
every run over a document nothing is wrong with. Mapped to one field of the IR's tiers none of the
291 would conflict: `generally-available` and `deprecated` lie outside that vocabulary, draw
`emitters/vendorextensions/invalid-value` and leave `x-stability` to set the field.

A key that sets nothing takes precedence over no other key: each of a conflicting pair, one whose
value draws the warning below, and one the reader refuses ([the
mapping](#the-mapping-is-a-configuration)). So where an operation's own keys conflict, its path
item's key sets the leaf, and where its path item's conflict, its own key does; where no key of the
operation's entry sets it, the field takes the layer's document-wide value, and without one the
layers below. A contradiction in a configuration's layer resolves alike: one naming a status in both
retry lists for one scope gives way to the scope below
([layers](runtime-policy.md#layers-and-operations)). Skipping the path item's key as well, since
each conflicting key overrides it, was rejected: the document-wide value is overridden just as much,
and a `runtimepolicy.Layer` cannot say that an operation takes none of its own layer's document-wide value,
so the embedded layer would treat a contradiction as no other layer does. No reading gives the value
a generator reading only its own key would, which is why the conflict is reported. `Read` returns
the layer these rules give whatever severity a report carries, a refused key's error among them:
whether a run fails on one is the engine's verdict (architecture.md §4), and a run it lets through,
or a caller reading a failed run's result, gets this layer and no other. T-33 holds each case. An
operation's own key and its path item's both set the operation's entry, so a status one names in a
retry list and the other in the other list would be one scope's status named twice; it stays only in
the operation's list instead, as it would in a list set higher
([retries](runtime-policy.md#the-canonical-vocabulary)).

The value is decoded into the field `Path` names, as the JSON form of the policy or the
hint holding it reads it, refusing an
unknown member. A value of the wrong shape, or one outside the field's vocabulary or range
([layers](runtime-policy.md#layers-and-operations)), is reported as a warning
`emitters/vendorextensions/invalid-value` at the extension and never coerced, since the document means
something by the key that the field does not hold: a group is named by its ID, as `Remount` takes
it, never by the words a document places it under, an attempt count of 0 may be another generator's
count of retries, and a timeout of `30` states no unit, which is why a duration is written with one
([what a layer writes](runtime-policy.md#what-a-layer-writes)). The entry stays in `Unmodeled`
either way, as a promotion leaves it ([promotion](../../ir/unmodeled.md#promotion)), so a consumer
that disagrees with the mapping reads the entry instead. A key whose value draws that warning sets
nothing, as a refused key does (below), so it neither takes precedence over another key nor
conflicts with one (above).

## The mapping is a configuration

The reader runs by default, and its default mapping is empty, which is also how a configuration
turns it off: no switch beside the mapping says the same thing a second way. The compiler's
promotion policy ships keys whose reading is a convention independent of any generator, such as
`x-deprecated-reason` ([`extension-promotion`](../../compilers/openapi.md#extension-promotion)). No
key for a retry, a timeout or an SDK method name has one: each is a generator's own spelling, and
its value's shape is that generator's. So a configuration names the keys its documents use and what
each one sets, and a key it does not name stays where it was.

A mapping reads a key as `Unmodeled` holds it, the format's prefix included, and only from entries
of two reasons: `vendor_extension`, whose key is the source's own spelling, and `out_of_scope`,
which the IR keeps for an emitter's policy layer to read, such as a call timeout or a client-shaping
decorator ([boundaries](../../ir/boundaries.md#deliberate-exclusions)). No promotion moves either,
which is the stability the IR states for them ([what a key
promises](../../ir/unmodeled.md#what-a-key-promises)). A key under any other reason, such as
`unimplemented`, names a gap the IR may close or a construct that configures nothing, so where a
document holds a key the mapping names under one, the key reads nothing and is reported as an error
`emitters/vendorextensions/key-refused`, as is a `ConfigBinding` naming no kind or a path no field has.

## Precedence

The embedded layer sits below the project's and the one the project sets for an emitter, for policy
([layers](runtime-policy.md#layers-and-operations)) and for hints alike: what a document's author
embeds is a default the SDK's author can override, and the override is reported as an info
diagnostic, so the document's author can see it was overruled. A declared IR fact still takes
precedence over every layer
([precedence](runtime-policy.md#precedence--declared-ir-facts-win-hard-rule)).

## Measured on the golden spec

The golden spec (spec @319dc756, morphic @b206dc99) carries hints nearly everywhere, each under a
generator's own key: a method name and a sub-client on 3,761 of its 3,763 operations, aliases under
other sub-clients and method names on 44, and a name on 118 parameters and on 30 properties. It
carries no retry or timeout key. A mapping reads the names into `Rename`, but no sub-client: each is
a path of names, mostly dotted, such as `dns.domainconnect`, where `Remount` and `AlsoMount` take
the ID of a group the IR has. Placing an operation by its sub-client's path is the compiler's
grouping by extension ([`extension-groups`](../../compilers/openapi.md#extension-groups)), and the
method names hold only beside it: under the default grouping by tags, 1,745 of the 3,761 share their
name with another method of the group the IR places them in, which the collision resolver then
renames ([naming](../refine/naming.md)). Grouped by the path, 94 of 3,792 do (spec @e411be7e, where
1,751 do by tags), each one the document itself names alike under one sub-client. That grouping
also makes a group for each path an operation's aliases name, holding no operation where none is
filed there, so an `AlsoMount` naming any of the 48 aliases on 45 operations names a group the IR
has (spec @86556f6f), provided the key a mapping reads into `AlsoMount` is the one the compiler's
`grouping-aliases` reads: the two read one extension, and nothing pairs them but the mapping's
configuration ([`extension-groups`](../../compilers/openapi.md#extension-groups)).
