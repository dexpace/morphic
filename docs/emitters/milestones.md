# Per-target milestone plan

Extends architecture.md §6 milestone 3 (the first emitters) and beyond. The code every target builds
on comes ahead of the first of them ([the foundation](#the-foundation)). Three targets, Go,
TypeScript and Kotlin/JVM, are then built in parallel ([parallel targets](#parallel-targets)), and
each of M3a to M3c is met by all three.

1. **M3a — the shared layer and each target's first slice.** `emitters/plan` with its
   language-independent golden corpus; `emitters/golang`, `emitters/typescript` and
   `emitters/kotlin` each emitting models, enums, scalars, primitives, `any`, lists and maps, and a
   client for one operation group end-to-end, from the golden spec and not from fixtures alone.
   Values are redacted, and declarations carry their deprecation and stability, from the start,
   since a member redacted later changes its type on Go. That client needs the four optionality
   states and the visibility projections, which the group's bodies use, its envelope
   (`UnwrapEnvelopes`), the values its enums' constants hold (`MaterializeValues`), the credentials
   its operations declare, one failure value holding a response's status and body, and the runtime
   templates that send a request and read its response. Proves the plan/refine/emit boundary and
   that the IR retains what a refiner needs (architecture.md §6 M3). Three targets at once make the
   plan's neutrality a test from the first model: a plan field only one of them can use fails the
   [plan-or-refine test](plan/plan-or-refine.md) at M3a, not when a later language lands. The [build
   check](verification.md#the-output-builds) lands here too, so every golden builds from the first
   one, and so do the first workflows of the [behavior server](testing/behavior-server.md), since
   code that builds can still send the wrong request.
2. **M3b — the hard axes.** Unions (all four wire shapes), discriminators, literals, constraints,
   tuples, external types, the interfaces `Implements` names (`ExtractInterfaces`), and every other
   value. Each is a refine step tied to a specific un-lowered IR fact — the acceptance test cashed.
3. **M3c — operations & runtime.** The client over every operation group, and the contents that are
   not JSON; pagination, streaming, LRO, the headers a response declares and the `WithResponse`
   method that returns them, the error taxonomy, every other kind of credential, and the receiver of
   the operations an API sends; the runtime policy's layers and the reader of embedded policy, and
   the rest of the boilerplate templates; the wire-conformance harness; the rest of the behavior
   server's workflows and its coverage gate (T-14).
4. **M3d — docs + mock emitters.** Prove reuse of `Doc + Plan` over two more target ASTs, and
   that docs/mock agree with the SDK by construction.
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

Kotlin Multiplatform comes before M5, on Kotlin/JVM's package ([Kotlin
Multiplatform](#kotlin-multiplatform)).

Beyond the milestones, a command-line client is a documented extension point rather than a
scheduled target: a registry entry over `Doc + Plan`, as docs and mocks are, whose inputs and flag
rules [docs and mocks](docs-and-mock.md#a-command-line-target) sets out. No milestone depends on it.
A renderer outside Morphic, printing a target's AST on another platform, is an extension point of
the same kind ([a renderer outside Morphic](README.md#a-renderer-outside-morphic)).

## Parallel targets

Go, TypeScript and Kotlin/JVM are built at the same time over one shared layer. They are the three
because each asks something of the plan that the other two do not:

- **Go** has nominal types and no union, holds structs by value, and tells absent from null by the
  type it gives a field.
- **TypeScript** has structural types, unions and literal types of its own, and types that are
  erased, so a value is the JSON it arrived as unless code changes it.
- **Kotlin/JVM** has nominal types with null in the type system and sealed hierarchies, and callers
  compiled against the last generation, whose binaries a changed signature breaks.

A plan field that suits one of them alone therefore shows in code, the first time the other two
read it.

### Shared layer

The three share what this table lists, and the packages [the foundation](#the-foundation) lists with
what each lands with. Each row has one home, and lands before the first target's work that reads it,
or with that work where nothing else calls it, as the step runner does.

| Shared | Home | Read first by |
|---|---|---|
| what a construct lowers to on every target, and which choice a target makes for itself | the shared documents | each target's documents |
| the primary response and how it is read, the request content, the errors, and each shape of a type | `emitters/plan` ([plan.Operation](plan/operations.md), [plan.Type](plan/types.md)) | each target's types and client |
| what an anonymous type is named by, and which of two names yields | `ir/irfacts` and `emitters/ident` ([naming](refine/naming.md)) | each target's types |
| the step runner, and the lowering helpers targets share | `emitters/refine` ([the refine layer](refine/pipeline.md)) | the first target with a pipeline |
| the operation group each first client covers | [the first client's group](#the-first-clients-group), one for all three | each client |
| the requests a client must send and the responses it must read | the behavior server and its workflows ([behavior server](testing/behavior-server.md)) | each client |

Each target owns its package under `emitters/`, its documents under `targets/`, its runtime, its
toolchain in the gate and its goldens. Work on one target edits another's only where a shared change
asks it to ([below](#dependencies-between-targets)): a helper both now call, a changed rule, a new
plan field its documents answer for, a new fixture's golden, or a new workflow to run or skip.

### The first client's group

Every first client covers the golden spec's group `Accounts`: nine operations over four HTTP
methods, all of them JSON. It has path, query and header parameters, a body with a required member
only a response carries, nullable members, enums and an envelope, which a first client has to
settle, and reaches no union and no stream, which M3a leaves out. Every operation takes an email and
a key, each in a header, and all but one a bearer token instead. One operation is paged, and M3c
walks its pages (spec @5b7e5e40, morphic @dafb5a08).

### The first client's runtime

Each target's M3a runtime sends one request for each call and reads one response:

- it expands the URL, writes the headers and the body, and applies the first option of the
  operation's credentials whose schemes are all configured, refusing the call unsent where none is;
- it writes the `User-Agent` and, on an operation declaring its token as `POST /accounts` does, the
  idempotency key that the runtime policy's defaults give;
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
are M3c's. The `Accounts` group is what the tests hold end to end. An operation of another group
gets its method wherever this runtime can carry it, a type it names drawing the degrades M3b's
constructs draw. A redirect is then a status like another. An operation whose chosen content
streams, or is one the runtime does not read, gets no method and is reported once as
`emitters/<target>/unsupported-operation`. One offering JSON beside a stream keeps the method that
returns the JSON.

### Dependencies between targets

- **Within a milestone no target waits for another**, only for the shared work it reads. What one
  needs of a shared package is added there, in a change that states the other two targets' answer to
  it ([plan fields with one reader](plan/plan-or-refine.md#plan-fields-with-one-reader)) and leaves
  their goldens as they were.
- **No target is more than one milestone ahead.** M3a, M3b and M3c each close when all three meet
  them. A target that has met one may start the next at once, and starts the one after only when the
  first has closed, so at most two milestones are built on a shared decision before every target has
  read it.
- **A helper the refine layer names lands in `emitters/refine`** with its first caller ([the refine
  layer](refine/pipeline.md)). Any other starts in the package of the target that needs it, and the
  change that gives it a second caller moves it to `emitters/refine`.
- **One change holds a changed rule.** A change to what a shared document, plan field or workflow
  already says carries the code of every target built on it. The gate's goldens and workflows hold
  that for a plan field and a workflow; for a document a review does.

### Acceptance criteria

A target meets a milestone when it lowers what the milestone lists, a construct of a later one
degrading with its code until then ([what M3 lowers](#what-m3-lowers)). All three close it, on the
same evidence:

1. **It builds.** The golden spec's whole SDK, and every fixture's, compiles with the language's own
   compiler under its strict settings.
2. **It sends and reads the same.** The behavior server and its workflows are one set for all three
   targets. Each target's SDK, generated from the server's own document, sends the requests a
   workflow expects and reads the responses it gives, and a workflow a target skips it skips with a
   reason.
3. **It is stable.** A second generation writes no file, and one operation added to the document
   renames no declaration, where no name it brings collides with one there. Keeping a name through a
   collision needs the names a generation shipped, which are M4's
   ([naming](refine/naming.md#collisions-and-the-names-a-generation-shipped)). This is asked with
   both placement rules off, as they are by default, since a split moves a type a second group comes
   to reach ([output units](refine/output-units.md)).

The golden spec's SDK is too much to build in three languages on every pull request: a stand-in for
Go's, with plain types and no codec, took 40 s and 7.4 GB of memory (GitHub #2647). So the gate
builds every fixture and the first client's group for each target, and the nightly run builds the
whole golden spec for all three. A target whose whole SDK builds in seconds, as TypeScript's types
did, may build it in the gate too. The golden spec is not committed here, so the first of these
builds settles where a run reads it from.

### Kotlin Multiplatform

Kotlin Multiplatform follows once Kotlin/JVM has met M3c, on the same package: one AST, one printer
and one pipeline, with a second platform ([Kotlin](targets/kotlin/overview.md)). It is not a fourth
parallel target. What it adds, a common library with no `java.time`, names exported to Objective-C
and Swift, and frameworks only macOS builds, would otherwise bind Kotlin/JVM's design before a JVM
caller has used it. So a rule Multiplatform alone needs binds Kotlin/JVM only where Kotlin/JVM's
documents state a reason of their own.

### Rejected orders

- **Go and both Kotlin targets at once.** The two Kotlin targets share one pipeline, so this gives
  the plan two independent readers of nominal types and not three, and puts Apple's toolchain in the
  way of the first milestone.
- **One target at a time.** One SDK would be usable sooner, as one AST, printer and toolchain are
  paid for at once. The plan would be shaped by its only reader, and changed under it when the
  second arrived.

## What M3 lowers

M3a to M3c lower the IR facts the compilers produce, but for a decimal in TypeScript ([its
lowering](targets/typescript/lowering.md)), and degrade the rest with a code. This scopes what the
first emitters implement, not what the IR models, which stays as designed (INV9). The scope is
derived, never kept by hand: `testdata/unwitnessed.golden.txt` lists every fact no committed spec
sets. A fact is a member of one of the IR's structs, the emptiness of a member whose empty value
differs from its absence (`Operation.auth`'s `[]`), or a value of one of its enumerations, a
`TypeKind` among them. `go test ./cmd/morphic-census` holds the file to a census of `testdata/`, and
`-update` rewrites it; `go run ./cmd/morphic-census <path>...` counts any specs.

- **A listed fact degrades with a code.** Its dispatch reports a coded
  `emitters/<target>/unsupported-…` diagnostic and takes the nearest lowering it can (T-7), never a
  fallback that reports nothing, so T-1's dispatch over every kind stays complete. Where an item of
  M3b or M3c above names listed facts, such as external types or LRO, the item is that
  degrade until a compiler produces them.
- **A kind a milestone leaves out has a type all the same.** Every target types a position of one, a
  union's in M3a first, as the JSON it holds: Go's `jsontext.Value`, TypeScript's `unknown` and
  Kotlin's `JsonElement`, reported once for each type as `emitters/<target>/unsupported-union`. A
  model that [narrows a union](plan/types.md#a-model-narrowing-a-union), and a polymorphic base, is
  typed so as well, since its declared members alone would drop what the variants hold. So the
  golden spec's whole SDK builds and carries every value from the first milestone on. Such a
  position holding a value the document marks secret is redacted whole. The slice that lowers the
  kind changes those types, so an SDK released before it breaks its callers then.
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
- `emitters/manifest` at file level, `emitters/ident` and `emitters/typemap`;
- `engine/project`, holding the plan's policy and each target's options and output root; the emit
  stage over one snapshot, `engine/generation`; `engine/filesync`, the planned writes ([write /
  integrate](write-integrate.md)); and the command that generates;
- `emitters/emittertest`: a fake target, a golden tree and the oracles every target is held to.

`ident` and `typemap` land ahead of their first caller, since they hold the rules two targets
must agree on and each is tested against its document without a target. Everything else the
layout names lands with its first reader, since a package or a member with no caller is held by no
test:

| Work | Lands with |
|---|---|
| `emitters/runtimepolicy`, as the defaults M3a's runtime reads from the package until M3c brings `emitters.Input.Policy` | the first client |
| Its layers, `emitters/hints`, `emitters/vendorextensions`, and a run's policy and hint layers | M3c, their first reader |
| `emitters/symbolkey` | the first derived symbol, a shape's declaration, or the manifest's entities |
| `emitters/refine`'s step runner | the first target's refine pipeline, its first caller that is not generic |
| `emitters/refine`'s template guards, and the helpers [the refine layer](refine/pipeline.md) names | their first caller in a target |
| `emitters/layout` | the first target with more than one output unit |
| `emitters/docrefs` | the first documentation comment naming another entity |
| A scope's rule over a name's shape | the target that reserves by one, Kotlin's |
| The protocols a target covers, and the binding it lowers | the first client |
| The build check and what it reads, `Artifact.Spans` among it | the first target whose output it builds |
| Samples and routes, and the order targets run in for them | the docs target |
| A file written once | the first scaffolding file |
| The manifest's entities, shipped names, regions, merging, surface verification | M4 |
