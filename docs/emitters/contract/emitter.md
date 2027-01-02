# The emitter contract

Package `emitters` is the Layer-2 contract, as package `compilers` is the compilers'. It imports
`ir`, `ir/irfacts`, `ir/irverify`, which holds the findings a target returns
([below](#the-checked-calls)), `panicguard`, `pathfold`, `pathfmt`, the shared packages whose types
its own declarations name (`plan`, `runtimepolicy`, `hints`, `manifest`, `surface`) and `symbolkey`, which
reads the key a span holds, never a compiler, never `engine`, never a target package, and no kernel
package imports it (INV1; architecture.md §3). Enforced by the import-graph test ([package
layout](../packages.md)).

A target is two values. The `Emitter` is constant: the registry holds it under its key, read once
with its capabilities, and the engine reaches it only through the contract's checked calls
([below](#the-checked-calls)). The `Generator` is that target bound to the options one
configuration gave it ([below](#a-target-is-configured-once)).

```go
package emitters

// TargetKey identifies an emitter in the registry: "go", "typescript", "kotlin-jvm",
// "kotlin-multiplatform", "docs", "mock/go", …
type TargetKey string

// Emitter is one target — a language SDK, a docs site, a mock server, a validator.
type Emitter interface {
    Target() TargetKey
    Capabilities() Capabilities // lets the engine reason without running (registry.md)
    // Configure decodes a configuration strictly, at the version it states, into the generator
    // that runs under it (options.md). It reads nothing but raw.
    Configure(raw []byte) (Generator, []ir.Diagnostic, error)
}

// Generator is a target bound to its decoded options, and immutable. Generate is the whole
// emitter, as one pure function. Pure and reentrant: no package-level mutable state, no clock,
// no randomness, no stderr, no filesystem I/O. Same input ⇒ byte-identical output (INV5, INV7).
type Generator interface {
    Configuration() Configuration
    Generate(context.Context, Input) Output
}

// Configuration is what a generator was configured with, as the manifest records it
// (../write-integrate.md#what-the-manifest-records).
type Configuration struct {
    Version   int    // the options version the configuration stated, 1 or later
    Canonical string // the decoded options, in the current shape, as options.Canonical writes
                     // them (options.md)
}

// RoutePlanner is implemented by the generator of a cross-version target. The engine calls it on every
// version snapshot before any Generate, with the input that snapshot's Generate takes but for
// Samples and Routes, and hands each run all the tables in Input.Routes
// (../docs-and-mock.md#routes-and-links). It is pure, as Generate is, and reports nothing: each
// run plans its own routes by the same function and reports what it finds. The engine asks the
// context after it returns, as after Generate, and a done one fails the run.
type RoutePlanner interface {
    Routes(context.Context, Input) RouteTable
}

// SampleConsumer is implemented by the generator of a target that shows other targets' samples:
// the targets its options name, which the engine runs before it
// (../docs-and-mock.md#samples-come-from-the-sdk-emitters).
type SampleConsumer interface {
    SampleTargets() []TargetKey
}

// CheckOutputParser is implemented by an Emitter whose Capabilities.BuildChecks declares a check: it reads what a
// failed check printed into its messages. It is pure, as Generate is: the engine runs the check
// and maps each message to an entity (../verification.md#the-output-builds).
type CheckOutputParser interface {
    Messages(CheckOutput) []CheckMessage
}

// CheckOutput is what one failed check printed, and what its tool's paths are resolved against.
type CheckOutput struct {
    Check  string   // the check's Name
    Output []byte   // both streams, cut at the engine's cap
    Root   string   // the output root's absolute path, as the tool was run in it
    Files  []string // from the root, forward-slashed: the paths the generation holds, those this
                    // run wrote and those it left, found as generated or kept as their owner's,
                    // and each path it dropped where the run kept an edited file
}

// CheckMessage is one message of a check, at the file and the line its tool named.
type CheckMessage struct {
    Path string // one of CheckOutput.Files; "" where the tool named no file, or none of them
    Line int    // 1-based; 0 where the tool gave none
    Text string
}

type Input struct {
    Doc     *ir.Document           // the ABI — the ONLY structural input (INV1)
    Facts   *irfacts.Index // what Doc implies: subtypes, usage, recursion, correlation keys, owner paths (docs/ir/derived-facts.md), indexed ONCE by the engine, shared with the plan (below)
    Plan    *plan.Plan             // language-neutral decisions, computed ONCE by the engine (../plan/overview.md)
    Policy  runtimepolicy.Resolved // runtime/SDK behavior per operation, its layers resolved —
                                   // a SEPARATE tree, never in the IR (INV10; runtime-policy.md,
                                   // embedded-policy.md)
    Hints   map[EntityID]hints.ShapeHint // SDK-shaping hints keyed by IR stable ID, their
                                   // layers resolved (shaping-hints.md)
    Scope   *Scope                 // nil = whole document; else "emit only these" — full Doc still
                                   // consumed so global decisions stay byte-identical
    Prior   *PriorState            // prior manifest + prior surface for write/integrate; nil first run
    Snapshot string                // the label Document.Versions gives the snapshot Doc is; "" for
                                   // one no pass sliced by version, a document stating none among
                                   // them (../docs-and-mock.md#routes-and-links)
    Samples map[TargetKey]map[ir.OperationID][]Sample // the usage samples of each target a docs
                                   // target's options name
                                   // (../docs-and-mock.md#samples-come-from-the-sdk-emitters)
    Routes  map[string]RouteTable  // every version snapshot's routes, keyed by the label
                                   // Document.Versions gives it, "" for one no pass sliced,
                                   // for a cross-version target
                                   // (../docs-and-mock.md#routes-and-links)
}

type Output struct {
    Artifacts   []Artifact          // files (+ integration directives) — no I/O performed here
    Diagnostics []ir.Diagnostic     // typed, coded, provenance-bearing; engine decides fatality
    Manifest    *manifest.Manifest  // entity→symbol map keyed by IR stable IDs (../write-integrate.md)
    Surface     *surface.Surface    // neutral API-surface projection of the generated output (../surface-verification.md)
    Samples     map[ir.OperationID][]Sample // an SDK target's usage samples per operation, one for each
                                     // language its callers write, for the docs
    BuildChecks BuildChecks         // what this generation's configuration adds to the target's own
                                    // checks (../verification.md#the-output-builds)
}

// Sample is one operation's call as an SDK target spells it.
type Sample struct {
    Language string                 // the fence's language, such as "go", "kotlin" or "swift"
    Code     string                 // the call, its values the plan's examples
}

// RouteTable is one snapshot's routes: each entity's page path from the output root, the
// snapshot's directory included, and its anchor, as a link to it is written.
type RouteTable map[EntityID]string

// EntityID is the string form of any IR stable ID (TypeID, OperationID, PropertyID, ServiceID, …).
// Every IR ID is a `type X string`, so one keyspace addresses them all.
type EntityID = string

// Artifact is oagen's GeneratedFile shape, minus every SDK-policy-shaped field.
type Artifact struct {
    Path         string              // deterministic, forward-slash, relative to the output root and
                                     // held inside it (../emit/rules.md)
    Content      []byte
    Kind         ArtifactKind        // source | test | doc | manifest | dependency-manifest | scaffold
    Header       HeaderPlacement     // where its generated-by line is written (below): "first_line",
                                     // "second_line" or "none" for a file that can hold no comment
    SkipIfExists bool                // scaffolding written once (config, .gitignore) — never overwritten
    Overwrite    bool                // regenerate but preserve ignore-regions (default is additive)
    Integration  *IntegrationOptions // path-prefix stripping / tree-shake root for live-repo merge, and
                                     // whether the file is merged as blocks (../write-integrate.md)
    Origins      []EntityID          // IR IDs whose emission produced this file (drives ID-keyed prune)
    Spans        []Span              // the lines each declaration written under an Origin holds, so
                                     // a check's message maps to an entity (../verification.md)
}

// Span is the lines of Content one declaration holds, its documentation comment among them,
// 1-based and inclusive. A declaration inside another has a span of its own, as a method in a
// class and a field in a struct do, so a line belongs to the innermost span holding it.
type Span struct {
    From, To int
    Key      string // the manifest key of what it declares: its entity's ID and, for a symbol
                    // derived from one, the derivation (../write-integrate.md)
}
```

`error` is not part of the `Generate` signature: a generator has no failure mode that is not either
a `Diagnostic` (something about the input it cannot lower) or a programmer bug: a `TypeKind` with no
dispatch, caught by the switch-completeness test in the suite ([mandatory
tests](../testing/mandatory-tests.md)) rather than at runtime, or an output that breaks a duty,
which [the checked call](#the-checked-calls) refuses. This keeps the contract pure and total.

`Generate` takes the run's context, for the reason a pass's `Run` does (architecture.md §2.2):
emitting an SDK costs time in proportion to the document, and a deadline or a cancel must reach it.
A generator asks the context between artifacts and inside its walks, and stops soon once it is
done. The checked call asks it after `Generate` returns, and a run whose context is done by then
fails with the context's error, whatever `Generate` returned: a generator cut short may have stopped
anywhere, and no artifact of it is judged or written.

## A target is configured once

`Configure` reads a target's configuration, one JSON object, and returns the `Generator` that runs
under it, so what generates is bound to the options it was given. `Generate` reads the options its
own `Configure` closed over: no options value crosses the contract, so none can reach a target of
another type, and nothing asserts one back to its type.

- **A configuration's fault is a Go error**, the invocation's, as a compiler's unknown setting is:
  an unknown member, a missing or unknown version, a misplaced `null`, a value out of range
  ([target options](options.md)). What `Configure` reports is the upgrade report alone: an info
  finding for each setting, or entry of a map setting, that the configuration leaves unset and
  whose default differs between the version it states and the current one.
- **A generator is immutable.** The engine calls one `Generate` for each snapshot it runs the
  target on, and may call several at once.
- **`Configuration` is what the manifest records** of the options: the version the configuration
  stated and the digest of the decoded options ([write /
  integrate](../write-integrate.md#what-the-manifest-records)). `Canonical` is in the current
  shape, defaults filled, so two configurations that state one version and decode alike are one
  generation.
- **A capability an optional interface shows is not stated a second time.** A cross-version target
  is one whose generator implements `RoutePlanner`, and a target shows other targets' samples where its
  generator implements `SampleConsumer`. Each is the configured target's, so the engine reads it off
  a target once that target is configured, and every target a run needs is configured before any
  generates. A flag beside the interface could disagree with it
  ([capabilities](registry.md#a-capability-an-interface-shows)).

Handing every `Generate` its options as a value of a shared interface, which each target asserted
back to its own type, was the shape before this one. The assertion could fail only by a
programmer's error, which the contract then had to report, and `Configure` leaves no such state.

## The checked calls

The engine reaches a target only through checked calls in this package — `Registry.Configure` and
`ConfiguredTarget.Generate` at landing, and checked calls over `ConfiguredTarget` for each optional
interface as it lands — as `compilers.Detection.Compile` is the one way to compile. The registry
reads a target's key and capabilities once, behind the same barrier, and answers for them from then
on ([the registry](registry.md#the-registry)). `ConfiguredTarget` is an opaque handle on a
configured generator, with no accessors: the engine configures a target by its key, reads its
capabilities from the registry and its key and configuration from the `TargetOutput` it generates,
so it holds no `Emitter` or `Generator` to call directly.

```go
// ConfiguredTarget is a target configured: the key it is registered under, the generator its
// Configure returned and the configuration that generator reported, each held to the contract.
// Only Registry.Configure builds one, so no generator runs under another target's key. Its zero
// value names no target.
type ConfiguredTarget struct{ /* the key, the generator and its configuration */ }

// Configure binds the target registered under key to the generator its Configure returns for raw,
// and returns its findings, reading neither the key nor the capabilities again.
func (r *Registry) Configure(key TargetKey, raw []byte) (ConfiguredTarget, []ir.Diagnostic, error)

// TargetOutput is one target's output, held to the contract.
type TargetOutput struct {
    Target        TargetKey
    Configuration Configuration
    Artifacts     []Artifact
    Diagnostics   []ir.Diagnostic
}

// Generate runs c's generator behind a barrier, copies its output, and holds the copy to the
// contract.
func (c ConfiguredTarget) Generate(ctx context.Context, input Input) (TargetOutput, error)

// ErrContract is what a target breaking a duty of the contract is reported under.
var ErrContract = errors.New("emitter broke its contract")

// ErrUnknownTarget is what Registry.Configure reports for a key no target is registered under.
var ErrUnknownTarget = errors.New("target is not registered")
```

A breach is a Go error wrapping `ErrContract` and naming the target by its key, bare
(`emitters: configure go: …`): a bug in the target, never a finding about the user's document, as a
compiler's breach is an error and no diagnostic. So it takes no code, no triage rule suppresses it,
and it fails the run at any threshold. A caller's own mistake is an error that does not wrap it,
since no target did anything wrong, as the compilers' registry returns a plain error for a nil
compiler: a nil registry; a key no target is registered under, which the error quotes and which
wraps `ErrUnknownTarget`; a configuration that is not one valid JSON object, which the project's
decoding refuses first ([the project](project.md)); a zero `ConfiguredTarget`; a nil context; and an
input whose document, facts or plan is nil, the three the engine computes before any target runs.
`Register` refuses mistakes of its own, a nil emitter among them ([the
registry](registry.md#the-registry)). Every checked call runs the target behind `panicguard.Catch`,
so a panic in one is a breach too. That breach wraps what the target panicked with, which
`errors.Is` reaches where it is an error, so a breach can match another error as well: a target
panicking with its context's error gives one that matches `context.Canceled`. So a caller tests
`ErrContract` first: an error matching it is a breach, whatever else it matches. A breach lists
`ErrContract` before anything of the target's it wraps, so that test answers without calling a
method of the target's error, which may panic. `ErrContract` and `ErrUnknownTarget` are the
registry's to assign, so `Registry.Configure` refuses a target's own error that carries either when
it reads it as a breach that does not wrap it, and that error never leads a caller testing
`ErrContract` first to blame its own key for the target's fault.

`Registry.Configure` refuses its caller's mistakes first, a nil registry before it looks the key up
and an unknown key before `raw`, since the error refusing `raw` names the key unquoted. It binds the
key and capabilities `Register` read ([the registry](registry.md#the-registry)), reading neither
again, and hands the target's `Configure` a copy of `raw` of its own, so nothing the target does to
those bytes reaches the caller's. A panic in the target's `Configure` is a breach. A configuration
the target itself refuses is then the target's error, read before anything returned beside it and
wrapped with its key (`emitters: configure go: …`) so no caller adds it; `errors.Is` and `errors.As`
reach the target's error through the wrap, and no `ConfiguredTarget` and no diagnostic is returned.
An error that wraps more than 1,024 others, as one whose `Unwrap` returns itself does, or that
carries `ErrContract` or `ErrUnknownTarget` under `errors.Is`, is instead a breach, which names the
fault and quotes the error's text, bounded, without wrapping it. The errors wrapped are counted
first, since `errors.Is` over a chain that never ends hangs or overflows the stack, which no barrier
recovers. Finding either runs the target's `Is` and `Unwrap`, and quoting the error runs its
`Error`, behind the barrier, so a panic in any is a breach. Otherwise it holds the target to these
duties, checked in this order, and refuses as a breach, with no `ConfiguredTarget` and no
diagnostic, one it finds broken:

1. **A generator.** One returned with no error is not nil, nor a nil pointer, func or chan.
2. **Findings.** They are copied before any is read, and the copy is what is checked and returned,
   so a target changing what it returned changes nothing checked. Then, in this order:
   - on every call, not in a verified run alone, `irverify.VerifyDiagnostics` runs its walking checks
     over them, the ones that read a finding alone, against no sources, and finds nothing: among
     its rules, a severity the IR declares, valid UTF-8 and a role on each `Related` entry, and here
     each provenance, a finding's own and each `Related` entry's, is `ir.NoSource`, since
     `Configure` reads no document ([provenance](../../ir/provenance.md)). Its checks that read a
     whole document, such as whether a node a finding decided exists, have none to read;
   - each code is in a namespace the target may report ([below](#the-codes-a-target-reports));
   - none is `emitters/<target>/no-artifacts`, which says a generation wrote nothing, since
     configuring is no generation ([emit rules](../emit/rules.md));
   - they are the upgrade report alone ([target options](options.md)): each an info finding, coded
     under `emitters/<target>/` and so relaying no shared package's, whose own provenance and
     related entries name no node, since `Configure` reads no document.
3. **No panic** in the generator's `Configuration`.
4. **A version** of 1 or later.
5. **One canonical form.** `Canonical` is a JSON object that
   `jsontext.Value.Canonicalize(jsontext.CanonicalizeRawInts(false))` neither refuses nor changes,
   the one form a configuration is digested in ([target options](options.md)).

The checks run in the order above, so each reads only what it relies on: `Configuration` is called
only on a generator found not nil, and the upgrade report's check reads only severities
`irverify.VerifyDiagnostics` admitted, and quotes none unbounded. Of several breaches, one is reported,
the same on every run; which one is not part of the contract.

`ConfiguredTarget.Generate` refuses its caller's mistakes first, the zero `ConfiguredTarget` before
the others, whose errors name its key, and a nil context before its error is read. A context already
done then yields its error as it is, and the target is not called. A panic in the target's
`Generate` is a breach, even where the context is done by then. Otherwise a context done once it
returns yields its error, unwrapped and no breach, with nothing the target returned judged or kept.
The output is then copied, its artifacts with each `Content` and its findings with each `Related`
list, before any check reads it, and the copy is what is checked and returned, so a target changing
what it returned changes nothing checked. It holds the copy to these duties, checked in this order,
and refuses as a breach, with a zero `TargetOutput`, one it finds broken:

1. **Paths**, over every artifact in the order returned, each a rule of the [emit
   rules](../emit/rules.md):
   - the path sorts at or after the one before it, by bytes;
   - `manifest.ValidatePath` admits it: forward-slashed, clean, local by a rule that reads the
     string alone and so answers alike on every host, naming a file, neither the manifest's own nor
     under it, by the fold, and with no segment that folds to `manifest.TemporaryName`;
   - each of its segments is one `pathfold.ValidateSegment` admits, checked before the tree folds any of
     them, though `manifest.ValidatePath` has by then folded a first segment, and one that begins
     with a dot, each short enough to spell a reserved name, whatever it holds, to compare it with
     those names;
   - its segments take their place in one tree of the paths' segments, keyed by the path fold: each
     directory meets no file there and is spelled as the paths before spelled it, then the file's
     own name folds as no file or directory there. So no two paths are equal under the fold, none is
     a directory of another, and no directory is spelled two ways.
2. **Headers**, over every artifact in order: each `Header` is one of the three placements, and the
   line it names holds the marker ([below](#the-generated-by-line)).
3. **Findings.** On every call, not in a verified run alone, `irverify.VerifyDiagnostics` runs its
   walking checks over them against `Doc.Sources` and finds nothing: among its rules, a severity the
   IR declares, valid UTF-8 and a role on each `Related` entry, and each provenance, a finding's own
   and each `Related` entry's, names a source the document holds or is `ir.NoSource`, the one in
   range where the document holds none ([provenance](../../ir/provenance.md)). The source table is
   copied before the target runs, so a target writing the IR, which is read-only to it, widens
   nothing its findings may name. Each code is in a namespace the target may report
   ([below](#the-codes-a-target-reports)).
4. **Something said.** Beside an artifact, no finding is coded `emitters/<target>/no-artifacts`,
   which says the output carrying it holds no artifact. With no artifact, each finding so coded is
   a warning, and the output carries an error diagnostic or that warning ([emit
   rules](../emit/rules.md)).

A breach of a path or a header names the artifact by its index and quotes its path by its tail
(whole up to 64 runes, else an ellipsis and its last 63), and one of a rule over a single segment
also quotes that segment on its own, since a deep path is quoted by its tail alone, which drops
leading segments: `emitters: generate go: artifact 1 path "a/b": segment 0 "a": a file "A" is
there, where a directory must pass: emitter broke its contract`. The checks run in the order above,
so each reads only what it relies on: the tree folds only segments `pathfold.ValidateSegment` admitted,
since the fold reads a byte that is not UTF-8 as U+FFFD and so joins names no file system joins, and
what is said is judged only of findings whose severities `irverify.VerifyDiagnostics` admitted, so no
breach quotes one unbounded. Of several breaches, one is reported however many the output holds,
the same on every run; which one is not part of the contract, since every breach wraps
`ErrContract` and which is named changes only the message.

A duty over a member that lands later lands with it ([below](#the-structs-grow-with-their-readers)):
spans inside their content and nested, keys and origins naming entities of the document, samples
only from a target that declares them. The copies' work grows as the document's sources, the
artifacts, the bytes of their content and the findings with their `Related` entries do, and the
checks' as the artifacts, the length of their paths and the findings, their text and `Related`
entries included, do, no header being read past its first `MaxHeaderBytes`. Neither grows faster.

## The generated-by line

The header is the target's text and the engine's check. A target writes the line in its own
comment syntax around the shared marker `emitters.GeneratedMarker`, `Code generated by morphic`,
as Go's `// Code generated by morphic. DO NOT EDIT.` holds it. `Artifact.Header` says which line
holds it: `first_line`, the file's first line; `second_line`, its second, for a format that fixes
the first, as a shebang or an XML declaration does; or `none`, for a file that can hold no comment,
as a JSON file cannot. One predicate says whether a placement's line holds the marker:

```go
// MaxHeaderBytes is how much of a file's start HeaderPlacement.HasMarker reads.
const MaxHeaderBytes = 1024

// HasMarker reports whether GeneratedMarker lies wholly on the line p names, reading only
// content[:min(len(content), MaxHeaderBytes)].
func (p HeaderPlacement) HasMarker(content []byte) bool
```

The first line is the bytes read before the first `\n`, or all of them where none is; the second is
the bytes after that `\n`, to the next or to the end of those read, so a file of one line has none.
`none`, and a value outside the three, is never marked. Reconciling calls the same predicate on
an untracked file, reading no more of it than `MaxHeaderBytes` ([write /
integrate](../write-integrate.md#a-file-is-reconciled-by-its-digest)), so what it reads of a file it
does not own is bounded. A checkout may move a marker within that read: a UTF-8 byte-order mark adds
3 bytes before the first line, and `\r\n` line endings add 1, the `\r` ending the first line, before
a marker on the second. So the checked call refuses a placement outside the three, the empty one
among them, then requires `none` or a line `HasMarker` finds marked within the first
`MaxHeaderBytes` less those 4 bytes, 1020 bytes: a marker it admits is one reconciling finds in a
file a checkout gave a byte-order mark or `\r\n` line endings. A conversion that re-encodes the file
or rewrites text before the marker, as git's `working-tree-encoding` and `ident` and a smudge filter
can, may hide it, and reconciling then takes an untracked file for one not its own, an error
`engine/artifact-would-overwrite`, and writes nothing. A breach names the artifact, its path and its
placement and quotes the marker. 1024 bytes holds a shebang line, of which Linux reads at most 256
bytes, and a comment line after it with room to spare; a target whose first line runs longer, as
minified output may, places its marker first or nowhere. What a line holds beside the marker is not
checked. A file with no marker is still the generation's own, by its digest ([write /
integrate](../write-integrate.md#a-file-is-reconciled-by-its-digest)).

## The codes a target reports

A target reports codes under `emitters/<target>/`, its key whole, and under the namespace of a
shared package whose findings it relays, which is `emitters/ident/` alone today
([collisions](../refine/naming.md#collisions-and-the-names-a-generation-shipped)). After the
namespace, a code's name is one segment by the key rule's grammar ([the
registry](registry.md#the-registry)): lowercase ASCII letters, digits and `-`, beginning with a
letter or a digit. So a code reads back into its key and its name, and targets keyed `mock` and
`mock/go` never share one: `emitters/mock/go/x` is a code of `mock/go`'s and none of `mock`'s. The
checked calls refuse a code outside these as a breach, and `Registry.Configure` one outside
`emitters/<target>/`, since the upgrade report relays nothing.
`emitters/plan/…` is the plan's and `engine/…` the engine's, never a target's, and the registry
refuses a key that would make a target's namespace a shared package's
([the registry](registry.md#the-registry)). The mock's documents write its codes under
`emitters/mock/…`, which a key such as `mock/go` does not give it, and which of the two yields is
open (#2266).

## The structs grow with their readers

`Input`, `Output`, `TargetOutput`, `Artifact` and `Capabilities` are structs, so a
member added later breaks no target. Each lands with the members some code fills and some target or
oracle reads, since a member with neither is held by no test:

| Struct | At landing | Lands later, with |
|---|---|---|
| `Input` | `Doc`, `Facts`, `Plan` | `Policy` and `Hints`: their layers (M3c). `Snapshot`, `Samples`, `Routes`: the docs target. `Scope`: the first scoped run. `Prior`: the manifest's entities (M4) |
| `Output` | `Artifacts`, `Diagnostics` | `BuildChecks`: the build check. `Samples`: the docs target. `Manifest`, `Surface`: M4 |
| `TargetOutput` | `Target`, `Configuration`, `Artifacts`, `Diagnostics` | `BuildChecks`: the build check. `Samples`: the docs target. `Manifest`, `Surface`: M4 |
| `Artifact` | `Path`, `Content`, `Header` | `Kind`: the first reader of a kind. `Spans`: the build check. `SkipIfExists`: the first scaffolding file. `Overwrite`, `Integration`, `Origins`: M4 |
| `Capabilities` | `Lifecycle`, `Successor` | `Protocols`, `RPCSystems`: the first client. `WritesSamples`: the docs target. `BuildChecks`: the build check |

The optional interfaces land the same way, `RoutePlanner` and `SampleConsumer` with the docs target and
`CheckOutputParser` with the build check, each with its checked call over `ConfiguredTarget` behind
`panicguard.Catch` (`ConfiguredTarget.IsCrossVersion` and `Routes`, `ConfiguredTarget.ReadsSamples`
and `SampleTargets`, and `CheckMessages`, holding each message's path and line to its
`CheckOutput`), and so does each refusal of the registry over a member that is not there yet. The
engine composes the file-level manifest itself, from what it wrote, from the first write on ([write
/ integrate](../write-integrate.md#what-the-manifest-records)); `Output.Manifest` carries the
entities a target declares, which only M4 reads.

## Who computes the plan

`plan.Build(doc, facts, planPolicy)` is a pure function ([the plan](../plan/overview.md)). For a
multi-target run the **engine computes it once** and passes the same `*plan.Plan` into every
`Generate` call. This is what makes "computed once, shared, cannot drift" literally true rather than
a convention, and it lets the plan be cached and golden-tested on its own corpus, independent of any
language. Plan policy is document-level, not per-target — the plan is language-neutral by
definition, so there is nothing per-language to vary in it. A single-target invocation may compute
the plan inline; the function is the same.

The derived facts work the same way. The engine builds one `irfacts.Index` for the document
once the last pass has run, since an index answers for the document it was built from and a pass may
change it ([derived-facts](../../ir/derived-facts.md)), and hands that index to `plan.Build` and, as
`Input.Facts`, to every `Generate`. So the strongly connected components a refiner reads to
break a recursive reference ([recursive references](../refine/models.md#recursive-references)) are
found once per document, not once per target. An index is safe for concurrent use, so targets
running side by side share it. It is not serialized: a consumer outside the process rebuilds it from
the document, which determines it.

## Contract rules the type system and tests enforce

- **Purity / determinism.** No I/O, clock, randomness, or stderr inside `Configure` or `Generate`.
  Same configuration and same `(Doc, Plan, Policy, Hints, Scope, Prior, Snapshot, Samples,
  Routes)`, under a context that stays live, ⇒ byte-identical `Artifacts`, the prior manifest
  included since the names a generation shipped are kept
  ([naming](../refine/naming.md#collisions-and-the-names-a-generation-shipped)); `Facts` is a
  function of `Doc` and adds nothing to the tuple. `Snapshot` sets two snapshots of one document
  apart, and `Samples` and `Routes` are other runs' output, so a docs target's artifacts change when
  an SDK target's options or another snapshot do; the manifest records all three ([write /
  integrate](../write-integrate.md#what-the-manifest-records)). Maps are walked in sorted-key order,
  slices in source order ([T-6](../testing/mandatory-tests.md)).
- **Diagnostics are the only input-failure channel.** A construct the emitter cannot lower emits
  `ir.Diagnostic{Severity, Code:"emitters/<target>/…", Message, Provenance}` — never a fallback that
  reports nothing, never a panic ([T-7](../testing/mandatory-tests.md)). Codes live in a stable
  `emitters/<target>/…` namespace ([above](#the-codes-a-target-reports)).
- **Full document under scope.** Scope gates *emission*, not the plan or naming; global decisions
  are computed over the whole document so a scoped run is byte-identical to the corresponding slice
  of a full run. Scope is never a filtered `Document`.
- **Snapshots only.** The engine runs `version-slice` before any emitter; the emitter receives a
  single version snapshot and never interprets `Availability`. `Snapshot` names which one, and
  `Routes` holds every snapshot's route table, its own among them, never another's document. A
  cross-version target, one whose generator implements `RoutePlanner`, is run once on each snapshot. Each
  run writes its
  artifacts under the directory its label names, the label itself as one path segment, and the `""`
  snapshot's at the output root, the one exception being the pages its last label writes for what
  spans versions ([docs and mocks](../docs-and-mock.md#routes-and-links)). So no two runs share a
  path, and the runs make one generation ([write /
  integrate](../write-integrate.md#what-the-manifest-records)). A label is checked as a path only in
  a run that writes it as one, a run of at least one cross-version target: there a
  label that is no single segment, or is `.` or `..`, is an error `engine/snapshot-label-invalid`
  before any target runs. A run of other targets alone writes one snapshot at the output root
  (below) and no label's directory, so it refuses none: `2024-01-01T00:00Z`, whose `:` Windows
  refuses in a name, is a version an SDK is generated for. Two labels that fold alike, by the fold
  the engine compares artifact paths by ([emit rules](../emit/rules.md)), would name one directory
  on a file system that ignores case, as macOS's and Windows' do by default. So each label, in
  `Document.Versions` order, names its directory where that folds as no directory an earlier label
  took, and otherwise the label followed by `-` and the lowest number, `2` up, that does not: `v1`,
  `V1` and `V1-2` write under `v1`, `V1-2` and `V1-2-2`. The manifest's three names and
  `manifest.TemporaryName` are taken before the first label, so a label `morphic.manifest.json`
  writes under `morphic.manifest.json-2`: an artifact at any of them, or under one, is a breach of
  its target's ([emit rules](../emit/rules.md)), and the label, which the document chose and no
  target, would else fail every valid run that writes it. Every run reads `Document.Versions` whole,
  so each derives the same directories; a version added after the others moves none, and one removed
  can return a later label to its own name. A set of the folded directories taken, each base holding
  the next number to try, keeps this linear in the labels. Each directory so named, its suffix
  included, is held to what every path segment is ([emit rules](../emit/rules.md)): one past 255
  bytes, a Windows device name up to its first dot, or one holding a character Windows refuses or
  ending in `.` or a space is the same error, naming the label and the rule it breaks, before any
  target runs, where the check of artifact paths would refuse it only once every target had
  generated. Such a label is refused where two that fold alike are told apart: a suffix leaves the
  label whole in its directory and in every link, and a directory escaped or cut to length would be
  a version's address under a name the API never gave it. Keeping a label's directory from the prior
  manifest while it stays free, as a shipped name keeps its symbol, was not taken either: it serves
  only two labels that fold alike once the earlier is removed, and each run would then need the
  manifest to derive what it now reads off the document. Refusing two labels that differ in letter
  case alone, as this rule once did, failed a run on a valid document whose author could part them
  only by renaming a version of the API, the reason two names that fold alike are told apart rather
  than refused ([collisions](../refine/naming.md#collisions-and-the-names-a-generation-shipped)).
  Any other target, an SDK, a mock server, a CLI or a validator, writes one snapshot: the one whose
  label `RunOptions.Version` names. A run asking such a target for its artifacts from a sliced
  document without the setting is an error `engine/target-unversioned` before any run, its message
  naming the labels. It writes the snapshot at the output root, as an unsliced run does, its
  manifest a `Manifest` whose IDs, which every snapshot shares, carry the names it shipped when the
  label changes, and it is run on every other snapshot only for its samples, which writes nothing
  and which a docs page shows under that snapshot's label ([docs and
  mocks](../docs-and-mock.md#samples-come-from-the-sdk-emitters)). A label the setting names that a
  document stating versions lacks is an error `engine/snapshot-unknown` before any run. On a
  document stating none the setting selects nothing: the run writes the one snapshot, `""`, and
  reports an info `engine/version-unused`. So a pipeline names its label before the revision at
  which the document first states versions, and that revision changes no setting and, the manifest's
  IDs being every snapshot's, no shipped name; refused there, no value would be right on both sides
  of the revision, a set one failing before it and an unset one after. A pipeline that set none
  fails at that revision with `engine/target-unversioned`, which names the labels to choose from.
  The setting is the run's, not each target's, so an SDK and the mock server its wire conformance
  runs against read one version (T-69 holds this). Writing a unit for each snapshot under the one
  module path, Gradle coordinate or framework was rejected: a Kotlin Multiplatform framework gives
  every unit one Objective-C namespace ([Swift](../targets/kotlin/swift.md)), and Kotlin/Native
  2.4.0 exports `sdk.v1.Zone` and `sdk.v2.Zone` as `Zone` and `Zone_`, so each class a second
  version keeps loses its name in Swift; each entity becomes a type per version, a value of one
  passing to no method of another; and a mock server or a CLI answering every version needs to know
  how a request names its version, which no IR field states, an `api-version` being an ordinary
  parameter of each operation. Refusing every sliced document would leave a versioned API with no
  SDK. A run wanting several versions runs once per label, each into an output root of its own.
  Defaulting to the last label, as the newest, was rejected: `Document.Versions` orders the labels
  and says of none that an SDK ships it, so a document appending a preview label would move the SDK,
  its mock server and a CLI to it on the next run, while only an SDK has a surface differ to report
  what that breaks. The pass is designed, not built (architecture.md §2.2); until it is, no pass
  slices a document, and every run's `Snapshot` is `""`, the one label a cross-version run's
  `Routes` keys.
