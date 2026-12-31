# Per-target milestone plan

Extends architecture.md §6 milestone 3 (the first emitters) and beyond. The code every target builds
on comes ahead of the first of them ([the foundation](#the-foundation)). Three targets, Go,
TypeScript and Kotlin/JVM, are then built in parallel ([the three tracks](#the-three-tracks)), and
each of M3a to M3c is met by all three.

1. **M3a — the shared layer and each target's first slice.** `emitters/plan` with its
   language-independent golden corpus; `emitters/golang`, `emitters/typescript` and
   `emitters/kotlin` each emitting models, enums, and a client for one operation group end-to-end,
   from the golden spec and not from fixtures alone. That client needs the four optionality states
   and the visibility projections, without which no request of the group is right, the credentials
   the group's operations declare, and one failure value holding a response's status and body.
   Proves the plan/refine/emit boundary and that the IR retains what a refiner needs (architecture.md
   §6 M3). Three targets at once make the plan's neutrality a test from the first model: a plan field
   only one of them can use fails the [plan-or-refine test](plan/plan-or-refine.md) at M3a, not when
   a later language lands. The [build check](verification.md#the-output-builds) lands here too, so
   every golden builds from the first one, and so do the first workflows of the [behavior
   server](testing/behavior-server.md), since code that builds can still send the wrong request.
2. **M3b — the hard axes.** Unions (all four wire shapes), discriminators, constraints, tuples,
   external types, values. Each is a refine step tied to a specific un-lowered IR fact — the
   acceptance test cashed.
3. **M3c — operations & runtime.** Pagination, streaming, LRO, the error taxonomy, every other kind
   of credential; the runtime policy tree, its layers and the reader of embedded policy, and the
   boilerplate templates; the wire-conformance harness; the rest of the behavior server's workflows
   and its coverage gate (T-14).
4. **M3d — docs + mock emitters.** Prove reuse of `Doc + Plan` over a second and third target AST,
   and that docs/mock agree with the SDK by construction.
5. **M4 — write/integrate + surface verification.** The manifest's entities and the names a
   generation shipped, ignore regions, additive merge (`dst` for Go), regions that follow their
   entity, README blocks, staleness; the file-level manifest and pruning by digest are the
   foundation's, since the first write needs them;
   neutral surface diff with injectable per-language severity; the [manifest's
   checks](verification.md#the-manifest-says-what-the-output-holds). It needs the [correlation
   key](../ir/derived-facts.md#correlation-keys), which shipped names, regions, files written once
   and unmatched keys all match on.
6. **M5 — a further language family (such as Python).** Proves the plan holds beyond the languages
   that read it while it was built: a new target is a new target AST + printer + refine pipeline
   reusing the shared plan and step contract, forcing **no** IR or plan change. The shared plan
   first pays back at M3, where three targets read it.

Kotlin Multiplatform comes between M3 and M5, on Kotlin/JVM's package ([after the three
tracks](#after-the-three-tracks)).

Beyond the milestones, a command-line client is a documented extension point rather than a
scheduled target: a registry entry over `Doc + Plan`, as docs and mocks are, whose inputs and flag
rules [docs and mocks](docs-and-mock.md#a-command-line-target) sets out. No milestone depends on it.
A renderer outside Morphic, printing a target's AST on another platform, is an extension point of
the same kind ([a renderer outside Morphic](README.md#a-renderer-outside-morphic)).

## The three tracks

Go, TypeScript and Kotlin/JVM are built at the same time, each on a track of its own over one shared
layer. They are the three because each asks something of the plan that the other two do not:

- **Go** has nominal types and no union, holds structs by value, and tells absent from null by the
  type it gives a field.
- **TypeScript** has structural types, unions and literal types of its own, and types that are
  erased, so a value is the JSON it arrived as unless code changes it.
- **Kotlin/JVM** has nominal types with null in the type system and sealed hierarchies, and callers
  compiled against the last generation, whose binaries a changed signature breaks.

A plan field that suits one of them alone therefore shows in code, the first time the other two
read it.

### What is shared, and lands once

The tracks meet only in what is in this table. Each row has one home, and lands before the track
work that reads it.

| Shared | Home | Read first by |
|---|---|---|
| what a construct lowers to on every target, and which choice a target makes for itself | the shared documents | each target's documents |
| the primary response and how it is read, the request content, the errors, and each shape of a type | `emitters/plan` ([OpPlan](plan/operations.md), [TypePlan](plan/types.md)) | each client |
| what an anonymous type is named by, and which of two names yields | `ir/irfacts`, `emitters/naming` ([naming](refine/naming.md)) | each target's types |
| the step runner, and each lowering helper two targets call | `emitters/refine` ([the refine layer](refine/pipeline.md)) | the first target with a pipeline |
| the operation group each first client covers | [the first client's group](#the-first-clients-group), one for all three | each client |
| the requests a client must send and the responses it must read | the behavior server and its workflows ([behavior server](testing/behavior-server.md)) | each client |

A track owns the rest: its package under `emitters/`, its documents under `targets/`, its runtime,
its toolchain in the gate and its goldens. A track's own work edits none of another's.

### The first client's group

Every first client covers the golden spec's group `Accounts`: nine operations over four HTTP
methods, all of them JSON. It has path and query parameters, bodies whose required members only a
response carries, nullable members, enums and an envelope, which a first client has to settle, and
reaches no union and no stream, which M3a leaves out. Its credentials are a bearer token, or an
email and a key each in a header. One operation is paged, and M3c walks its pages (spec @5b7e5e40,
morphic @dafb5a08).

### What the first runtime does

Each target's M3a runtime sends one request for each call and reads one response:

- it expands the URL, writes the headers and the body, and applies the first option of the
  operation's credentials whose schemes are all configured, refusing the call unsent where none is;
- it ends an attempt at `Timeout.Request`, and a call when its caller cancels it;
- it holds a body to `Errors.MaxBody` where the call failed and to `Nesting`'s limits always, each
  at its default, which `emitters/runtimepolicy` holds from here on;
- it reads the status and the body as the plan says ([which entry
  answers](plan/responses.md#which-entry-answers)): the success `Return` names, a 2xx the document
  does not list read as that one is, another declared success as [the plan reads
  it](plan/responses.md#other-responses), an `OtherResponse` only where the method cannot return it,
  a success whose body does not decode as an `OtherResponse` too, and any other status as its
  failure value. None of these is M3c's to add, since a success reported as a failure has a caller
  send its request again.

It does not retry, follow a redirect, raise an event or read a setting of the runtime policy, which
are M3c's. A redirect is then a status like another. An operation whose chosen content streams, or
is one the runtime does not read, gets no method and is reported once as
`emitters/<target>/unsupported-operation`. One offering JSON beside a stream keeps the method that
returns the JSON.

### How the tracks stay one design

- **Within a milestone no track waits for another**, only for the shared work it reads. What one
  needs of a shared package it adds there, in a change that states the other two targets' answer to
  it ([one field read first](plan/plan-or-refine.md#a-field-one-target-reads-first)) and leaves
  their goldens as they were.
- **Between milestones each waits for all.** M3a, M3b and M3c each close when all three meet them. A
  track that has met one may start the next, and not the one after, so that the leader builds twice
  on no shared decision the others have not read.
- **A helper moves when it has a second caller.** The first target to need one writes it in its own
  package; the second moves it to `emitters/refine`, where the third finds it.
- **One change holds a changed rule.** A change to what a shared document, plan field or workflow
  already says carries the code of every target built on it, since the gate runs the goldens of all
  of them.

### What accepts a milestone

A milestone is met by a target, and closed by all three, on the same evidence:

1. **It builds.** The golden spec's whole SDK, and every fixture's, compiles with the language's own
   compiler under its strict settings.
2. **It sends and reads the same.** The behavior server and its workflows are one set for all three
   targets. Each target's SDK, generated from the server's own document, sends the requests a
   workflow expects and reads the responses it gives, and a workflow a target skips it skips with a
   reason.
3. **It is stable.** A second generation writes no file, and one operation added to the document
   renames no declaration.

The golden spec's SDK is too much to build in three languages on every pull request, Go's alone
having taken 40 s and 7.4 GB of memory (GitHub #2647). So the gate builds every fixture and the
first client's group for each target, and the nightly run builds the whole golden spec for all
three. A target whose whole SDK builds in seconds, as TypeScript's types did, may build it in the
gate too.

### After the three tracks

**Kotlin Multiplatform** follows once Kotlin/JVM has met M3c, on the same package: one AST, one
printer and one pipeline, with a second platform ([Kotlin](targets/kotlin/overview.md)). It is not a
fourth track. What it adds, a common library with no `java.time`, names exported to Objective-C and
Swift, and frameworks only macOS builds, would otherwise bind Kotlin/JVM's design before a JVM
caller has used it. So a rule Multiplatform alone needs binds Kotlin/JVM only where Kotlin/JVM's
documents state a reason of their own.

### Other orders

- **Go and both Kotlin targets at once.** The two Kotlin targets share
  one pipeline, so it gives the plan two independent readers of nominal types and not three, and
  puts Apple's toolchain in the way of the first milestone.
- **One target at a time.** One SDK would be usable sooner, as one AST, printer and toolchain are
  paid for at once. The plan would be shaped by its only reader, and changed under it when the
  second arrived.

## What M3 lowers

M3a to M3c lower the IR facts the compilers produce, and degrade the rest with a code. This scopes
what the first emitters implement, not what the IR models, which stays as designed (INV9). The
scope is derived, never kept by hand: `testdata/unwitnessed.golden.txt` lists every fact no
committed spec sets. A fact is a member of one of the IR's structs, the emptiness of a member whose
empty value differs from its absence (`Operation.auth`'s `[]`), or a value of one of its
enumerations, a `TypeKind` among them. `go test ./cmd/morphic-census` holds the file to a census of
`testdata/`, and `-update` rewrites it; `go run ./cmd/morphic-census <path>...` counts any specs.

- **A listed fact degrades with a code.** Its dispatch reports a coded
  `emitters/<target>/unsupported-…` diagnostic and takes the nearest lowering it can (T-7), never a
  fallback that reports nothing, so T-1's dispatch over every kind stays complete. Where an item of
  M3b or M3c above names listed facts, such as external types, pagination or LRO, the item is that
  degrade until a compiler produces them.
- **A kind a milestone leaves out has a type all the same.** Every target types a position of one, a
  union's in M3a first, as the JSON it holds: Go's `jsontext.Value`, TypeScript's `unknown` and
  Kotlin's `JsonElement`, reported once for each type as `emitters/<target>/unsupported-union`. So
  the golden spec's whole SDK builds and carries every value from the first milestone on. The slice
  that lowers the kind changes those types, so an SDK released before it breaks its callers then.
- **A fact enters when a compiler first produces it.** The change that makes a compiler produce one
  adds the conformance case that witnesses it, which takes its line out of the file in that change,
  and its lowering lands tested against that compiler's output. A fact only a non-default compiler
  option produces stays listed, since the census compiles every spec with the defaults.
- **Real specs check the corpus.** A fact a compiler produces belongs in `testdata/`, so a census of
  a real spec that sets a listed fact names a conformance case to add. The golden spec's come first:
  M3 must lower every fact it sets, and lowers none the corpus does not witness.

Compiled at morphic `af283ea1`, the golden spec (`cloudflare/api-schemas` `openapi.json` @
`843eae2f`) set eight listed facts: the `datetime_offset`, `float32`, `float64`, `int32`, `int64`
and `uint64` primitives, the `client` streaming mode and the `null` value. In outline, and the file
is the list, the rest were: the `external` kind; the `datetime`, `decimal`, `decimal128`,
`duration`, `float`, `int16`, `time`, `uint16` and `uint8` primitives; constructor, reference and
symbol values; every protocol but HTTP, and the auth schemes only those use; pagination,
long-running, one-way and overloaded operations, idempotency, resources and stream details;
versioning, from `Availability` to `Document.versions`; and facts no OpenAPI construct sets, such
as `Model.abstract`, `Property.presence`, `Enum.flags` and the `host` parameter location.

## The foundation

The foundation is the code every target shares, and it ends where a target can be registered,
configured, run, checked and written, with one home for every rule two targets must agree on. It
emits nothing itself: the first target's first slice is its acceptance. It comes ahead of M3a's
targets, and after the first slice of the plan layer, which its contract reads, because each of
those rules, built target by target, is written once per target and the copies disagree, on where a
word ends, on which paths collide, on what an interrupted write leaves behind. [Package
layout](packages.md) holds its layers.

It builds, of the layout's packages:

- `pathfold` and `emitters/options`, the vocabulary under everything else;
- `emitters`, the contract, the registry and the two checked calls, with the members each struct
  has at landing ([the contract](contract/emitter.md#the-structs-grow-with-their-readers));
- `emitters/manifest` at file level, `emitters/naming` and `emitters/typemap`;
- `engine/project`, holding the plan's policy and each target's options and output root; the emit
  stage over one snapshot, `engine/emit`; `engine/artifacts`, the planned writes ([write /
  integrate](write-integrate.md)); and the command that generates;
- `emitters/emittertest`: a fake target, a golden tree and the oracles every target is held to.

`naming` and `typemap` land ahead of their first caller, since they hold the rules two targets
must agree on and each is tested against its document without a target. Everything else the
layout names lands with its first reader, since a package or a member with no caller is held by no
test:

| Work | Lands with |
|---|---|
| `emitters/runtimepolicy`, as the defaults M3a's runtime reads | the first client |
| Its layers, `emitters/hints`, `emitters/vendorextensions`, and a run's policy and hint layers | M3c, their first reader |
| `emitters/symbolkey` | the first derived symbol, a shape's declaration, or the manifest's entities |
| `emitters/refine`'s step runner | the first target's refine pipeline, its first caller that is not generic |
| `emitters/refine`'s helpers and template guards | their first caller in a target |
| `emitters/layout` | the first target with more than one output unit |
| `emitters/docrefs` | the first documentation comment naming another entity |
| A scope's rule over a name's shape | the target that reserves by one, Kotlin's |
| The protocols a target covers, and the binding it lowers | the first client |
| The build check and what it reads, `Artifact.Spans` among it | the first target whose output it builds |
| Samples and routes, and the order targets run in for them | the docs target |
| A file written once | the first scaffolding file |
| The manifest's entities, shipped names, regions, merging, surface verification | M4 |
