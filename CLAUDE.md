# CLAUDE.md

This file provides guidance to a coding agent working with code in this repository. Claude Code
loads it by name, and [`AGENTS.md`](AGENTS.md) sends an agent that loads that file here.

## Project status

Morphic is in **early development**, past the design stage. `README.md` carries the milestone table
and what is implemented — read it there. Restating it here would only give it a second place to rot,
which is the same rule as "derive counts; never maintain them" below.

Standard Go tooling works today: `go build ./...`, `go test ./...`,
`go test ./ir -run TestName` for a single test, `go vet ./...`.

## What Morphic is

A spec-to-SDK compiler: any API spec (OpenAPI, Swagger 2.0, TypeSpec, Smithy, GraphQL, AsyncAPI,
Protobuf, Erlang/OTP module specs) → **one spec-agnostic intermediate representation (IR)** →
idiomatic SDKs and docs.
Pipeline: **compilers** (spec → IR) → **IR passes** (IR → IR) → **emitters** (IR → artifacts).

## The documents are the spec — read them first

`ls docs/*.md docs/compilers/*.md docs/ir/README.md docs/emitters/README.md` is the set, the
last two mapping the IR's and the emitter's; what follows is why each one matters, not how many
there are. A first change starts from [`CONTRIBUTING.md`](CONTRIBUTING.md), whose recipes for a
lowering rule, a pass and a compiler say which check each step answers to, and which steps no check
covers.

- **`docs/ir/` is normative.** One document per domain, which its `README.md` maps: open
  the one you need rather than all of them. Field names and struct shapes in them are the contract;
  receiver methods and helpers are not. When implementing the IR, match its shapes exactly.
- `docs/compilers/planned-lowerings.md` — how each format without a compiler is planned to lower,
  until its compiler brings a specification of its own.
- **`docs/compilers/openapi.md` is normative for the OpenAPI compiler**: its lowering rules, one
  keyed entry each, with the cases, codes and tests that pin it. Read it for work on that compiler
  only; every other layer needs `docs/ir/` and not this.
- **`docs/emitters/` is normative for the emitter half**, the way `docs/ir/` is for the IR.
  Its root, `docs/emitters/README.md`, maps the set: a shared document says what every target does,
  and one under `targets/` how that target does it. Most of `emitters/` is not built yet ([what is
  built](docs/emitters/packages.md#what-is-built) lists what is), so read the ones a change needs
  before writing a package.
- `docs/architecture.md` — pipeline stages, package layout, layering rules, milestones.
- `docs/ir-spec-matrix.md` — the union of source-format capabilities the IR is designed against.
- `docs/prior-art.md` — the evidence base (oagen, Kiota, TypeSpec/TCGC) and the specific mistakes
  each Morphic decision is designed to avoid. Read this before proposing IR changes; most
  "simplifications" that come to mind are failure modes already rejected here.
- `docs/reference-learnings.md` — the same evidence base widened to every shipped generator it
  surveys (its header names them), each finding carrying a verdict on a Morphic decision and
  citing the repo it came from.
- `docs/parser-library.md` — what the OpenAPI compiler depends on its parser library doing, defects
  included: one keyed entry per behaviour, naming the code that exists because of it and the canary
  in `compilers/openapi/internal/canary` that goes red when a library change alters it. Read it
  before working in the load phase or bumping the library, and cite an entry rather than restating
  a behaviour or naming a library version, which a test refuses.
- `docs/cli.md` and `docs/library.md` — the reference for the `morphic` command and for the engine
  called from Go: flags, findings, triage, exit codes, the OpenAPI compiler's options and the `Run`
  family. A change to any of those updates its entry there; `README.md` keeps the short version.
- `docs/micro-compiler-design.md` and `docs/micro-compiler-plan.md` — the restructuring that
  produced today's `compilers/openapi`. Both record work that has landed; read them for why the
  package boundaries fall where they do, not as a proposal or a backlog.

`.claude/skills/` holds the procedures for recurring work, such as verifying a change or reviewing
a PR, the lessons past PRs taught, and the scripts they use. A skill links to these documents
rather than restating them; `morphic-curating-skills` says where a new lesson goes. The scripts
need Python 3.14, run as `python3.14`.

Antigravity does not look for skills under `.claude`, so `.agents/skills.json` names
`.claude/skills` for it, and `.agents/environment.json` runs `scripts/env-setup.sh` to prepare
fresh cloud environments with the pinned Go toolchain, `golangci-lint` and `python3.14`.
Antigravity loads each skill whose directory sits directly under one `.agents/skills.json` names,
and would also load a skill from `.agents/skills`, where `skills_lint` does not look;
`internal/archtest` holds each skill to `.claude/skills`, `AGENTS.md` to the size a rule file is
cut at, `.agents/environment.json` to its install command, and `.agents` to those two files alone.

**The skills are experimental.** A rule can be wrong or stale, and a script can report what its
input does not support. Treat what a skill says as a claim to check, not a result: before relying on
what a script prints, confirm it with a probe of your own, and before following a rule that turns on
a fact about the code, check that fact on `main`. A rule's Why cites the PR or issue whose work
showed its failure, which that item's record may not describe, so a rule is checked by its Probe,
not by its citation. After using a skill, say in your report whether it helped and where it was
wrong, unclear or missing something the task needed, and file each flaw it showed as an issue by
"Filing issues" below: titled `skills: <statement>`, with the `type:` label its kind calls for
(`type:bug` for a wrong rule or script, `type:feature` for a missing one, `type:docs` for unclear
wording), ranked by the housekeeping rule, and with the command and output that showed it. A defect
in the code that the flaw let through is an issue of its own.

## Correctness comes first

Correctness outranks every other quality of a change, whether it is code, a design or a document.
Simplicity, scale, performance and developer experience are weighed only among options already shown
correct: a design that scales and reads well but gives a consumer the wrong result has no value. So
before weighing anything else, state the result a consumer should get on real input, and show that
it does ("Verify by executing" below). A design's premises are measured, not assumed
(`.claude/skills/morphic-evolving-ir/references/ir-lessons.md#measure-the-premise`), and showing
a design is complete does not show it is right.

Style concerns resolve in the styleguide's order: clarity, simplicity, concision, maintainability,
consistency. Consistency is the last tiebreaker and never overrides the others, so matching the
surrounding code is no defence of what is unclear or wrong there.

## Domain terminology

An engineer who builds compilers or SDK generators must know what a name means on sight, before
opening the code or a document here. So a name is the source format's specification's term first,
else the term compilers, type systems, SDK generators or Go already use in that sense. The rule is
strict, and holds for whatever is named: a declaration, package, file, test, fixture, diagnostic
code, option, Makefile target, document heading, skill or rule key, and each term a design, issue,
commit or pull request introduces. It holds in all work, whether planning, writing code, documents
or skills, shipping or reviewing.

A coined word fails, and so do two kinds of name, however clear they read:

- **A human name**: a word for people or what people do, a metaphor or an everyday phrase (`voice`,
  `keeper`).
- **A behaviour name**: plain English for what a thing does or what happens to it, where a name says
  what it is (`Handed`, `interrupted`).

A heading, a rule key and a test's scenario, a table case's name included, are each judged as one
phrase, not word by word. A heading or a key names its subject, and a scenario the input, condition
or property under test, as `EmptyPropertyID` does in `TestCheckDeclaredIDs_EmptyPropertyID`. One
written as a sentence, saying what to do or what happens, fails even where each of its words is a
domain term. An identifier keeps the form Go gives its kind, such as a verb for a function that acts
(`Resolve`) or a question for a bool (`HasFilename`), in the domain's words. A commit subject and an
issue or pull request title are sentences by their own rules below, so they are held to their terms
alone.

Where the domain has no single term, compose one from its established terms (`panicguard`). A word
in a document here is no evidence that it is the domain's: where it is not, the document changes to
the name in the same change. A name the IR already ships is no exception: a change that touches one
renames it in `docs/ir` and `ir` together, with the `IRVersion` bump a renamed JSON key takes
(`docs/ir/ir-version.md`). A failing name is renamed before it is committed, and in review is an
`issue:` that no justification closes; one a change does not touch is filed, not renamed in it
(`.claude/skills/morphic-designing-code/references/design-rules.md#domain-terminology`).
`TestSkills_DomainTerminologyCitation` holds every skill to citing that rule.

## Invariants that must not be violated

These are load-bearing design decisions, not preferences. Breaking one defeats the project's core
claim (lossless, spec-agnostic, many-target). Before changing any of them, re-read the rationale
in the docs.

1. **The IR is the ABI.** Compilers and emitters never see each other. A compiler's only output is
   an IR document + diagnostics; an emitter's only input is an IR document + its own options.
2. **Lossless by default, lowered late.** Compilers never flatten (no `allOf` merging, no
   union-to-optional-fields collapse, no primary-response selection). Composition, unions,
   visibility, discriminators, encodings, streaming stay in source-semantic form. Lowering to what
   a target language can express happens only in emitter refiners. The one documented carve-out is
   validation-only JSON Schema (`not`/`if-then-else`/`dependentSchemas`), kept verbatim in
   `Unmodeled` — see `docs/ir/boundaries.md#validation-only-constructs`. Every `Unmodeled` entry
   records *why* it was kept (`UnmodeledReason`) and where it came from, so a consumer can take only
   the subset it wants.
3. **Stable IDs; names are presentation.** Every named entity has a synthetic ID derived from its
   source pointer (never from a display name, never rewritten by renames). Entities live in flat,
   ID-keyed registries and reference each other by ID; no node embeds another named node.
   Corollary — **a minted node needs a namespace of its own.** Any lowering that synthesizes a node
   at a pointer the source can *also* name must derive its ID in a separate namespace, never equal
   to the pointer's own ID. Two types on one pointer makes the IR depend on which declaration
   lowered first, and it does so silently: no diagnostic in either order, `passes.Validate` clean on
   both. `docs/ir/models.md#composition-beside-a-union` records this for distributed unions; the
   rule is the mechanism, not that one site.
4. **Names are neutral, never cased.** `Naming` stores source name + neutral canonical word
   sequence + wire name (+ numeric wire ID where applicable). The IR never stores camelCase /
   PascalCase — emitters own all identifier rendering, casing, and reserved-word escaping.
5. **Pure, reentrant stages.** Every stage is `f(input, options) → (output, diagnostics)` with no
   package-level mutable state. No stage writes to stderr; each emits typed `Diagnostic` values
   (severity, stable string code, message, provenance). The engine decides what is fatal.
6. **Heuristics are policy, not semantics.** Anything inferred rather than declared (pagination
   from param names, envelope detection, acronym casing) lives in injectable per-compiler/emitter
   policy, is marked `Inferred` in provenance, and can be disabled. The OpenAPI compiler's policies
   follow one model, `docs/compilers/openapi.md#policies`, which a new one cites rather than
   restates.
7. **Serializable & deterministic.** The whole `Document` round-trips through JSON (maps emitted in
   sorted-key order, slices in source order). This underpins golden snapshots, IR diffing, caching.
8. **Optionality ≠ nullability.** `Property.Required` (wire presence) is orthogonal to
   `TypeRef.Nullable` (this usage admits null). Both are needed for the four distinct states.
9. **The IR's capability surface is designed against every format; a gap closes as a versioned
   change.** Every construct a supported format can express is meant to have a planned typed field in
   the IR, or a reasoned `Unmodeled` entry where the IR declines to model it, so a later compiler fills
   fields rather than inventing them. That is a goal, not a finished state: a compiler that encounters a
   construct with no typed field keeps it verbatim under `unimplemented`, and the field that models it
   lands as a change of the IR's shape, which bumps `IRVersion` (`docs/ir/ir-version.md`). Once an
   emitter reads a field, a change to it lands together with every emitter update it forces
   (architecture.md §2.5).
10. **SDK runtime policy is not IR.** Retry/timeout/telemetry/error-class taxonomy is a separate
    emitter input. The IR describes the API; policy describes the SDK.

## Go representation conventions the design mandates

- **Closed sums = sealed interfaces**: unexported marker method (`typeDef()`), one concrete struct
  per kind, a `Kind()` accessor, a switch-completeness test over the kind enum, and `exhaustive`
  (`.golangci.yml`, with `default-signifies-exhaustive: false`) holding each type switch on
  `ir.TypeDef` to name every kind, so no `default:` arm stands in for one (the `assertNever`
  lesson). None of it is code-generated — the module has no `go:generate` at all
  (`grep -rn go:generate --include='*.go' .` is empty). `TestTypeDef_KindDispatchIsComplete`
  iterates a hand-written `allKinds`, and `TestTypeDef_HandWrittenKindListsAreComplete` holds that
  list and every other hand-written kind list to the kinds the `ir` sources declare, so adding a
  kind without updating a list fails there instead of quietly narrowing what a test covers. JSON
  encodes sums with an adjacent `kind` tag.
- **No `float64` anywhere in the IR.** Numeric values, defaults, and constraints use arbitrary-
  precision decimal strings (`DecimalLiteral`). This is a hard rule (the TypeSpec `Numeric` lesson).
- **Values are a separate channel from types** (`Value`/`ValueKind`), per the TypeSpec Type-vs-Value
  split. Defaults, consts, literals, enum values, examples are typed data, not type nodes.
- **Containers (list/map/tuple) are real type nodes with IDs**, hoisted like any anonymous type —
  never flags on a reference.

## Package layout & layering (enforced by an architecture test)

```
panicguard/  Layer 0 — runs code its caller does not own, turns a panic in it into an error, and
             quotes what that code says on one bounded line. Outside tests, the one package
             that may call recover (`.golangci.yml`). Imports ONLY the stdlib.
scratchmap/  Layer 0 — scratch map a check reads one collection after another through: the
             map both checkers empty between collections. Imports ONLY the stdlib.
pathfold/    Layer 0 — the fold a file system compares paths by, and what makes a path segment
             portable. Imports golang.org/x/text only.
pathfmt/     Layer 0 — a path or JSON pointer quoted for a message, bounded and keeping its
             tail. Imports ONLY the stdlib.
jsonerror/   Layer 0 — an error of the JSON library, worded for whoever wrote the JSON. Imports
             pathfmt only.
stronglyconnected/
             Layer 0 — Tarjan's search for a directed graph's strongly connected components,
             on stacks of its own. Imports ONLY the stdlib.
rfc3339/     Layer 0 — the RFC 3339 time and date-time texts, read by their grammar. Imports
             ONLY the stdlib.
ir/          Layer 0 — IR nodes, IDs, traversal, editing, JSON round-trip. Imports the stdlib,
             stronglyconnected and rfc3339 only.
  irfacts/   Layer 0 — what a Document implies and does not state (subtypes, exposed properties,
             usage, recursion, correlation keys, owner paths), derived on demand and never
             stored. Imports ir and stronglyconnected only.
  irverify/  Layer 0 — structural-invariant checks over a compiled Document. Imports ir and scratchmap.
  irtest/    Layer 0 — golden-file helper (`-update` rewrites) and fixture helpers. Imports ir + go-cmp.
compilers/   Layer 1 — the Compiler contract and the format-keyed registry. Imports ir and panicguard.
  compilerkit/ Layer 1 — what every compiler shares: the type registry with its coordinate map,
             diagnostics, and the naming and identifier grammars. Imports ir only.
  <format>/  Layer 1 — one compiler per format: its public face and nothing else — the
             Compiler, its Options, and the run that calls its lowerings in order. Imports ir,
             jsonerror, compilers, compilers/compilerkit, its own internal/* (+ own format libs);
             never each other, never emitters/engine.
    internal/  Layer 1 — that compiler's own packages, each with its own allowlist rather than
             the compiler's. The ordering among them is real and enforced, from diag (reaches
             only ir and panicguard) up to operation, docmeta and detect: each sits in one of
             five layers, which `layers` in `internal/archtest` names. None may reach the
             compiler above it.
    e2e/     Test files only, so outside the layering: that compiler's end-to-end tests, the
             conformance corpus and goldens among them, compiled through its public face.
passes/      Layer 1 — IR → IR passes. Imports ir, ir/irfacts and scratchmap.
emitters/*   Layer 2 — each package imports what docs/emitters/packages.md tables for it; never a
             compiler, the engine or another target. Most are not built yet; packages.md lists
             those that are.
engine/      Layer 3 — orchestration; imports everything below. It owns every read, write and
             rendering, so a second driver needs nothing from the CLI:
  cache/     what a run compiled, kept on disk between processes, and what names a build.
             Imports docloader and internal/atomicfile.
  docloader/ what a run's references name, from disk, the network or memory. Imports compilers.
  triage/    the rules a caller writes about a run's findings, and the findings once the
             rules are applied.
             Imports ir and jsonerror.
  report/    the findings, as text or a JSON report, and --explain. Imports ir, jsonerror and
             triage.
  irwrite/   the IR document to a stream or a file, through engine/internal/atomicfile.
  project/   the project configuration a run generates from: the plan's policy and each
             target's output root and options, decoded and validated. Imports ir, pathfold,
             pathfmt, emitters, emitters/options and emitters/plan.
  generation/ the emit stage: each target configured before the spec is read, then the plan
             built once and each target run through the contract's checked calls. No I/O.
             Imports ir, ir/irfacts, emitters, emitters/plan and engine/project.
  filesync/  a generation's writes and prunes under its output root, planned as a Changeset
             before the run's verdict and applied after, so an interrupted write recovers.
             Imports ir, panicguard, pathfold, pathfmt, emitters, emitters/manifest and
             engine/internal/atomicfile.
cmd/morphic/ Layer 4 — CLI; imports ir + emitters + engine (and its cache, report, irwrite,
             triage and filesync) + pathfmt + its command framework (cobra, pflag).
cmd/morphic-harness/
             Layer 4 — sweeps a spec or directory through the oracles; imports internal/harness.
cmd/morphic-census/
             Layer 4 — counts which IR facts the documents compiled from specs set; imports
             engine + internal/census + internal/harness.
cmd/morphic-covergate/
             Layer 4 — judges a coverage profile for `make coverage`; imports x/tools/cover.
cmd/morphic-vet/
             Layer 4 — runs internal/lintrules under go vet; imports it + x/tools unitchecker.
internal/    Test/tooling infrastructure, outside the pipeline (harness, archtest, census,
             conformance, costtest, ctxtest, decls, exectest, jsonshape, leakcheck, lintrules, repodoc, specdoc, testspec).
```

The layering is enforced by `internal/archtest`, and **its `rules` map is the source of truth** —
this diagram is prose, and deliberately neither names nor counts a compiler's internal packages.
Read them off the tree:

```bash
git ls-files '*/*.go' | xargs -n1 dirname | sort -u
```

The emitter half's packages sit in tiers of their own, no import pointing up: the
contract, the kernel of shared packages beneath it, one package per target, and the engine's
packages that run and write them. `docs/emitters/packages.md` tables each, with what it holds and
what it may import, and says how to list the ones built.

Three things follow when you add a package: put it in `rules` (or, for tooling under `internal/`
alone, in `exempt` with the reason it is out), because `TestImportGraph_EveryPackageIsRuledOrExempt`
fails otherwise; remember an unkeyed subdirectory is audited under its nearest keyed ancestor's
allowlist, so nesting is not a way to widen one; and give it its own entry rather than letting it
inherit a wider one, since an inherited allowlist says nothing about where the package sits, and
under `compilers/` and `emitters/` the same test requires one. `TestImportGraph_LayeringHolds` also
fails on an entry that no production file the rule audits imports, so a change that drops a
package's last import of something drops the entry with it, and on an entry with no file to audit.

A package under `compilers/openapi/internal` takes a row in `layers`, the layer its imports and its
role say, because `TestLayers_EveryCompilerPackageHasOne` fails without one;
`TestLayers_NoPackageImportsAboveItsLayer` reads the packages' real imports, not the `rules`
entries, and fails on one of a layer above the package's own or of a library its layer may not reach.

Caps also guard shape rather than the graph. No type under `compilers/` may carry more than 20
methods (`internal/archtest`), and no function may exceed 70 lines or a cognitive complexity of 20
(`.golangci.yml`, tests excluded). The method cap is the one that matters: the god object this
structure replaced reached 159 methods without ever writing a long function, so every rule then in
force stayed green while it grew. A failure is a prompt to ask what the type has started doing.

No lint suppression stands in the source: `internal/archtest` refuses a `//nolint`, `revive:`,
`lint:ignore`, `exhaustive:ignore` or `exhaustive:defrequire=0` comment. A suppression is a rule
under `exclusions` in `.golangci.yml`, kept as narrow as the finding it excuses, with its reason
beside it.

## Testing strategy

These all exist already — extend them rather than building a parallel mechanism:

- **Golden IR snapshots**: `spec → IR → JSON`, compared via `ir/irtest` (`-update` rewrites).
  Corpus under `testdata/golden/`. A golden stores no `irVersion`: the helper asserts the stamp and
  leaves it out, so a version bump rewrites no golden.
- **Plan goldens**: `emitters/plan/e2e` builds the plan of every IR golden under `testdata/`,
  with no compiler in the loop, and holds each to a golden of its own; `-update` rewrites them and
  removes one whose document is gone. A plan golden leaves the plan's `Digest` out, as an IR
  golden leaves out the `irVersion` it hashes; `TestBuild_DigestIsPinned` holds the digest of one
  document. A change that moves or adds an IR golden runs the update.
- **IR shape pin**: `TestIRVersion_PinsTheEncodedShape` describes every type `ir.Document` reaches,
  through `internal/jsonshape`, and holds `ir.IRVersion` to the description's hash in the
  `generations` table beside it. A shape change without a bump fails, and so does a bump without
  a shape change unless its row says what meaning changed. A bump moves the constant, appends a
  row and adds an entry to `docs/ir/version-history.md`; `ir/testdata/shape.golden.txt` diffs the
  shape.
- **Name pin**: `TestIRVersion_PinsTheNames` holds `ir.IRVersion` to what emitters render identifiers
  from, through the `names` column of the same table: `ir/testdata/names.golden.txt` lists the word
  grammar's answer for every window it decides and the hints of
  `testdata/golden/openapi/hint_positions.yaml`. A name changed at an unmoved version fails, a Go
  release moving Unicode among them.
- **Capability conformance corpus** (`testdata/conformance/`): one minimal spec per
  `ir-spec-matrix.md` row per format that can express it, asserting lossless capture. This is what
  keeps "lossless by default" honest. The row↔spec mapping is machine-read, not prose: matrix rows
  and format columns carry stable keys, each format's `testdata/conformance/<format>/matrix.md`
  names the specs that cover every row its column marks expressible, or why none does yet, and
  `internal/conformance` holds each format `engine.New` registers to its column with no test code of
  its own. What it cannot check is whether a spec that *names* a row exercises that capability —
  that claim is read by a reviewer, so weigh it like any other.
- **IR census** (`testdata/unwitnessed.golden.txt`): every IR fact no committed spec sets, which is
  what the first emitters degrade rather than lower (`docs/emitters/milestones.md`). A fact is a
  struct member, the emptiness of an `omitzero` collection, or an enumeration value, read off
  `internal/jsonshape` by `internal/census`; `go test ./cmd/morphic-census` holds the file to a
  census of `testdata/`. A case that sets a fact takes its line out, so its change runs `-update`.
- **Lowering specification**: `docs/compilers/openapi.md` is machine-read like the matrix. Each rule
  names its evidence, and the `TestLoweringSpec` tests in `compilers/openapi/e2e` hold the names to
  the code both ways, each listed code to the rule's text, and every
  `docs/compilers/openapi.md#<key>` citation to a rule. It, `docs/parser-library.md` and each
  format's conformance `matrix.md` are read through `internal/specdoc` and `internal/repodoc`, the
  repository's keyed-document parser and document walker, and a test a Markdown document names must
  exist, as must a link's file and heading (`internal/archtest`).
  `TestDocuments_LinksResolve` holds a document's links, a path from the root on any of its lines,
  the citations in a Go or YAML comment, and a Go string naming a design document or a compiler's
  specification to a file and a heading, so a section moved or renamed fails until what cites it
  follows, a skill included.
- **Oracles**: `internal/harness` runs a spec through the engine as `morphic compile --verify` does,
  its passes included and every stage's document verified, and drives it through no-panic →
  `irverify` invariants → no error diagnostic → JSON round-trip → determinism → pass idempotence →
  order-invariance → sequence-order-invariance. An error diagnostic stops none of them: each gives
  the `Result` an `OracleResult`, what it failed on or why it was skipped, and a fault ending the
  run, such as a panic, leaves the ones after it not reached. `harness.Oracles` is the list — read
  it there rather than trusting this sentence; `go run ./cmd/morphic-harness <file|dir>` runs them
  over one spec or a whole tree and counts, per oracle, what it evaluated and skipped. `irverify` is
  the structural-invariant checker (stable IDs, no dangling refs, neutral naming, routable
  `Unmodeled`, in-range provenance); its findings are `Violation` values — *our* bugs — deliberately
  a channel separate from `ir.Diagnostic`, which reports problems in the source spec.
- **Case oracles**: `internal/harness/openapicases` writes the OpenAPI compiler's schema cases, one
  document per case, as products of axes its `Axes` names: version, target schema, construct (each
  keyword of the rule table at two values), a second construct (`none` at the core, outside it
  another keyword written with the first), position and spelling, and the JSON Schema Test Suite's
  groups written as defaults. Most spellings write a use of the target `T` with the case's keywords
  moved as one unit, as `{$ref: T, K}` or `{allOf: [{$ref: T}, {K}]}`. The inline
  `allOf`-split spellings write the target's own keywords split across `allOf` entries, and must
  lower as those keywords written flat do.
  The split-constructs spellings, outside the core, put one of the construct and the second
  construct beside the `allOf` and the other on an entry, and must lower as the two written together
  do.
  Its `spellings.go` lists them all. Leaving the construct out can leave a case of another
  spelling, as it does for a split-constructs spelling, and the presence oracle then compares the
  two relocated, as the spelling oracle compares a spelling with its partner
  (`CaseDocument.RelocateAbsent`). `internal/harness`'s case oracles judge each case,
  the first two against a neighbour: spelling (a use spelt another way lowers to the same IR, up to
  decorators), presence (a keyword changes what compiles, and again when its
  value changes, unless it says why nothing carries it) and instance (the suite's valid instances
  are accepted; the validate pass leaves alone a value of another kind than a node a heuristic
  shaped, at any depth, as the `kind-inference` policy, on by default, narrows a schema naming no
  kind to one, and the suite's groups compile under it). The gate checks the core cases, each
  axis value whose `CoreProjection` is empty, in `go test ./internal/harness/openapicases`;
  `make test-openapi-cases` checks every case, as the nightly job does, and
  `go run ./cmd/morphic-harness -cases full -case-index N` reproduces one by index. A case is
  written to compile: an oracle skipping one for an error diagnostic, the spelling oracle where
  neither side compiled, has made a finding its baseline must list. The same tests also compile each
  core case, and at each version outside the core the first case writing each other axis value,
  and name the error; a document refused only where two such values occur together is the nightly
  run's to find. A known finding is a line of that package's
  `testdata/spelling.txt`, `presence.txt` or `instances.txt`: case name, what was found, and a
  reason that `Reasons` maps to the open issue tracking it, which
  `TestReasons_EachCitesAnIssue` holds. `-update` writes a new finding as `unclassified`, which
  fails until it is given a reason, and deletes the lines a fix leaves naming no finding, which
  fail as stale until it does. A case outside the core is explained by the line of the core case
  it projects to, with the same finding, or by a line of `testdata/full` at its own name; a
  spelling at a case writing two keywords is new only where it differs at a place neither case
  writing one of them alone differs at. `make test-openapi-cases` holds every case to those files, and
  `go test ./internal/harness/openapicases -full -update` rewrites `testdata/full`.
- **Architecture test**: `internal/archtest`, per the layering section above. It also holds each
  production package's uses of the parser library's reference-resolution API, which it derives
  from the library's sources, to `resolutionBaseline`. The baseline only shrinks: removing a use
  means lowering it (#558). And it holds every function a package declares, bar the test-helper
  packages `testHelperPackages` names, to a caller outside its tests: a binary's `main`, by a
  whole-program reachability analysis, or an `uncalledLibraryRoots` entry naming the caller the
  module does not have yet. The calls each production package makes into one it does not import,
  which only a function, an interface or a type argument passed to it can make, are held to
  `unimportedCallBaseline`, pair by pair. A count rises only for a call of a kind the table keeps, a
  traversal callback or a designed seam among them, and only with the table's edit (#1478). It holds
  the OpenAPI compiler's packages to five layers too (`layers_test.go`), each package importing its
  own layer and those below.
- **Lint rules and self-test fixtures**: a rule an off-the-shelf linter expresses lives in
  `.golangci.yml`; one about which package may build or spell a part of the IR is a go/analysis
  analyzer in `internal/lintrules`, which `make vet` runs through `cmd/morphic-vet`. Neither lives
  in archtest. Each is held to synthetic defect fixtures, since a rule that recognizes nothing
  leaves a clean tree clean: `make lint-selftest` holds the linters to
  `internal/lintrules/testdata/planted`, and `internal/lintrules`' own test holds the analyzers to
  `testdata/mod`, a tree laid out like the module. Lines there carry the findings they must draw.
  A new rule gets its self-test fixtures alongside the others, and a new linter a place in the script's list.
  `make vet` also requires the one finding the defect in `testdata/reach` draws, which shows
  `go vet` runs the analyzers at all.
- **Declaration pins**: a test that holds a hand-written list (an enum's members, a sealed sum's
  kinds, the fields of a shape) to what a package declares reads the package through
  `internal/decls`, which type-checks it with `go/packages`. It does not parse the sources: parsed
  readers each rebuilt const-group carry-forward, aliases and import names their own way and were
  blind to spellings the compiler accepts (#409). Each package is loaded on its own, because
  `go/types` can race when one load checks several at once (golang/go#81122), so a type another
  package declares is compared through `Package.Imported`, the copy the package itself sees.
- **Target tests**: `emitters/emittertest` holds what every target's tests share: `Fake`, a target
  whose configuration and generation a test supplies, `Configure`, which configures one through the
  registry's checked call, and `CompareTree`, which holds a generation's artifacts to a golden tree
  of files, `-update` rewriting it.
- **Interrupted writes**: `TestInterrupted_EveryCutPointRecovers` in `engine/filesync` runs the
  planning model's scenarios over its roots, each run cut after each operation, and holds the next
  run to recovering the root. `TestInterrupted_EveryRandomHistoryRecovers` draws histories those
  scenarios do not hold, paths changing from run to run, the owner saving between and within them
  and the power lost, and holds each to losing nothing of the owner's. The gate cuts one run on the
  modelled volumes and draws some histories; `make test-crash-recovery`, which the nightly job runs, cuts
  two, sweeps a disk and draws more. A change to what planning decides or applying does runs it, and
  `CONTRIBUTING.md` says how to read and rerun a failure.
- **Goroutine leak check**: `internal/leakcheck` wraps `TestMain` around Go 1.27's `goroutineleak`
  profile, and `internal/archtest` requires it wherever a `go` statement or a single-argument
  `.Go(...)` call (`sync.WaitGroup.Go`, `errgroup.Group.Go`) appears. It finds only a goroutine
  blocked on an unreachable primitive — not a running one, nor one a global still holds; whether
  `goleak` should cover those too is #568.

Beyond those, "verify by executing" below has consequences specific enough to write down as
assertion shapes:

- **Order-dependence needs a two-order diff.** Compile the same source twice with the declaration
  order swapped and `cmp.Diff` the two documents. A single-order test passes on *both* orders of a
  colliding lowering, which is why the pointer collisions survived the suite. The order-invariance
  oracle above is the general form of this and already runs it across the corpus under `testdata/`,
  so the usual way to cover a new construct is to add a spec the sweep reaches, not to hand-roll
  the diff. The oracle compares the whole document but the compiled source's hash, forgiving only
  the order of what `orderFree` in `internal/harness/order.go` lists and of a verbatim JSON object's
  members, and the diagnostics without their message text or line and column. It permutes mappings
  alone. The sequence-order oracle beside it reverses each `allOf` and `required` sequence that
  `reverseSequences` in `internal/harness/sequence.go` may, and forgives what the order oracle does
  and what `canonicalForm` in `canon.go` lists, and a tie the compiler states: a member that a
  report carrying a pair (`ir.RelatedPrevailing`, `ir.RelatedAffectedNode`) decides in each order, the two
  places the other way round and the two reports alike but for them (`tiedMembers` in `ties.go`), each
  member settled from one, a model's own member overriding a tied declaration among them, as one
  composing a tied member's model does (the tie's cascade through composition, `expandTieClosure` in
  `sequenceorder.go`), each node a tied member's fold mints by its composed key, at the
  member's pointer or at the fold's key, or at a position beneath either the fold builds a member at
  (`minted` in `canon.go`), each anonymous node present in
  only one order that is reachable through anonymous types from a tied member (`prunedByTie` in
  `sequenceorder.go`), and a report carrying no pair, the reversal moving it or not, only where
  it is about a member a tie decided or a model holding one, or sits at or beneath such a member's
  pointer (`excludeTiedReports`): it forgives itself alone, nothing at or beneath it. Of a
  tied member it compares what its fold settles from every declaration alike: whether it is
  required or secret and where it is visible, and its deprecation, docs, name and XML hints where
  conflicts alone tied it (`conflictOnlyMembers` in `ties.go`) and it overrides no declaration a
  tie decided (`uninheritedConflictMembers`), since a tie any other report carrying a pair states, a
  docs report among them, decides what the member folds over every declaration. So a
  dependence of a member settled from a tied one that the tie does not explain passes, but for a
  member naming in each order another of two nodes saying the same: that is found unless the
  cascade explains it, a declaration the member overrides naming another type reversed only where
  a tied or settled member is declared (`orderDependentEquivalentTypes` and
  `explainedByTieCascade` in `ties.go`). Of a
  member no tie decided, a report's chosen place is compared as written, erased, since of
  agreeing declarations it names the first written, whichever the order; where the member takes a
  node the fold minted, it is compared by that node, since of declarations that intersect the later
  is chosen, so a report there naming as chosen a declaration the fold dropped passes. A tied member
  taking in each order the type its report says was passed over is found; one taking the same type
  in both orders passes.
  No report's message is read, and it alone says what the declarations disagree over, so a tie
  over a bound and one over a type at the same places are one, and a tie over one detail decides
  every detail a member folds (#2340).
  Both compile at the default limits, so an order dependence among a listed collection's elements,
  in any other sequence or another order of one, or in an outcome at another limit (#1519) needs its
  own two-order diff. A targeted case still earns its place when it pins one lowering, because the
  oracles prove order-independence only for the constructs their inputs happen to contain.
  - A fixture's own declaration order is part of the test. A golden that happens to declare things
    in the order the *correct* lowering already produced cannot see the fix at all: reverting it
    leaves the golden green, and only the two-order oracle fails. If a single-order case is meant
    to guard an order-dependent fix, declare them in the order that was wrong, and confirm the
    revert reddens it rather than assuming the case covers what its name says.
- **A negative fixture must be reachable.** An oracle with nothing to compare is skipped, saying
  why: a refusal leaves no document to round-trip, the order oracle permutes no spec writing a key
  twice, and a panic leaves every later oracle not reached. Read each oracle's result, in the summary
  `morphic-harness` prints or `Result.OracleResults`, not the outcome alone, and verify the fixture
  lands where you think it does, not merely that the check exists.

## Go code style — the dexpace styleguide is binding

All Go in this repo follows the org styleguide at
[dexpace/styleguide](https://github.com/dexpace/styleguide) (`go/` chapters 01–13). It extends
the [Google Go Style Guide](https://google.github.io/styleguide/go/); where they conflict,
Google wins except for the recorded deviations (function-size cap, assertion density, bounded
recursion). Priority order: **correctness > performance > developer experience**. The rules
below are the ones most likely to bite in this codebase — the full guide governs everything else,
and `morphic-checking-style` says how to check a change against it and where this repository
departs from it, with what holds each difference.

- **Functions: 70-line hard cap, aim 20–40.** One thing each; blank lines between logical
  sections; guard clauses and early returns over nesting; no `else` after a returning `if`.
- **Assert aggressively** (TigerBeetle discipline): validate at every public boundary; aim ≥2
  assertions (precondition/postcondition/invariant checks returning errors) per function; split
  compound checks. Never accept garbage silently. An "impossible" state is asserted, not assumed
  away: simplifying may remove only a check a second reader of the same concept already makes
  (`.claude/skills/morphic-reviewing-prs/references/testing.md#redundant-guard`).
- **Bounded everything.** Every loop, queue, retry, buffer, and timeout has an explicit limit.
  Recursion is permitted **only** with a provably bounded depth: an explicit counter checked
  against a named hard cap, recovered at the public boundary through `panicguard.Catch`, the one
  way to recover the lint configuration allows. This applies directly to schema lowering and IR
  traversal — deep/cyclic specs are normal inputs, not edge cases. In the OpenAPI compiler a count
  held to a limit counts through `compilers/openapi/internal/budget`, whose zero `Limit` is
  unbounded, rather than a counter of its own; a depth, a hop count or a constant compared beside
  the one loop it bounds stays beside its check.
- **Errors are values.** Handle every error (`_ = err` is banned); wrap with `%w` + context,
  one level, `%w` at the end; branch with `errors.Is`/`errors.As`, never string matching;
  sentinel errors `Err…`, error types `…Error` implementing `Unwrap`; error strings lowercase,
  unpunctuated; no in-band errors (no `-1`/`""` for "not found"); no panics escaping a package
  (`Must*` only in init/tests). Note: pipeline stages additionally report *spec problems* as
  `ir.Diagnostic` values, not Go errors — Go errors are for I/O and programmer errors.
- **API design:** accept interfaces, return concrete structs; small consumer-defined
  interfaces; `any` not `interface{}`; comma-ok on every type assertion; type switches carry a
  `default`; zero values useful or obviously invalid; copy slices/maps at API boundaries; no
  mutable globals (this repo's "pure, reentrant stages" invariant is the same rule).
- **Design leans functional, and stays simple.** A lowering, check or pass is a function of its
  inputs that returns its value and its diagnostics (in `irverify`, its violations); a method
  belongs where a type guards its own state; a wrapper that only forwards, or a seam with no user,
  is not added. The `morphic-designing-code` skill holds these rules and the history behind each.
- **Concurrency:** prefer synchronous APIs — the caller adds concurrency; `ctx context.Context`
  first parameter, never stored in a struct; every goroutine has a documented lifetime and stop
  mechanism; `errgroup` for groups; bounded fan-out.
- **Naming:** MixedCaps; no `Get` prefix on getters; initialisms in one consistent case; package
  names short lowercase nouns; never shadow builtins or imports. Which word a name takes is
  "Domain terminology" above
  (`.claude/skills/morphic-designing-code/references/design-rules.md#term-an-engineer-would-use`),
  and it is written out: no abbreviated name (bar `ctx`, `err`, `tc` for a table-test case,
  `pkg`/`pkgs` for a Go package and `typ` for a type, where `package` and `type` are keywords), and
  one letter only for a loop counter, a receiver, a comparison pair or a standard-library convention
  such as `t *testing.T`
  (`.claude/skills/morphic-designing-code/references/design-rules.md#name-what-it-holds`). Terms
  defined in `docs/ir/README.md#words`, the Words table opening `docs/compilers/openapi.md`, and
  `docs/emitters/README.md#words` hold their one fixed sense across code, comments, and documents.
- **Testing:** table-driven and flat; `TestFunc_Scenario` names, the scenario naming the input,
  condition or property under test; `testify/require` for preconditions, `assert` for values;
  compare with `cmp.Diff`, or `assert.Equal` on a value holding no unexported field or `Equal`
  method, never `reflect.DeepEqual`; golden files for complex expected output; `t.Helper()` in
  helpers; `t.Cleanup()` over `defer`; external test packages (`package foo_test`) preferred,
  reaching internals through the package's `export_test.go`, and an in-package test file named
  `foo_internal_test.go` (CONTRIBUTING's "Where a test goes"); where goroutines exist, the goroutine
  leak check under Testing strategy above (the styleguide names `goleak`; #568).
- **Packages:** one package per directory; `internal/` aggressively for implementation detail;
  no `utils`/`helpers`/`common`; `doc.go` for package docs; imports in three `gci` groups
  (stdlib, external, local); no dot imports.
- **Docs:** GoDoc on every exported symbol starting with its name, complete sentences; package
  comment on every package, in its `doc.go` alone (`internal/archtest`); comments explain *why*, not
  what. Every Go file outside `testdata` opens with the license header `goheader` holds, a blank
  line before what follows.
- **Doc comments: 100 words at most.** The cap is strict and holds for each doc comment on its
  own — package, declaration, field or method, tests included. A word is a token with a letter
  in it: `//` markers, directives, numbers and punctuation are not counted.
  A comment may exceed it only when the excess is both *necessary* (a reader of that symbol cannot
  do without it, and it has no better home in `docs/`, an issue or a commit message) and
  *valuable* (it says what neither the code nor the names can). Narrative history, restated code
  and a second telling of the why never qualify, and a longer comment nearby is not precedent.
  `internal/archtest` enforces the cap, and `go test ./internal/archtest -run TestDocComments`
  lists every comment over it; an exception is a `longDocComments` entry there, with its reason.
- **Serialization:** JSON goes through `encoding/json/v2` and `encoding/json/jsontext` only;
  `encoding/json` (v1) is banned by the depguard lint, tests included. Explicit struct tags on
  every field: `omitempty` only on strings, slices and maps whose empty and absent forms mean the
  same; `omitzero` on every other optional field (pointers, numbers, a `bool` outside the IR),
  because v2's `omitempty` keeps a zero number or bool and drops a pointer to an empty struct, and
  on a collection where nil and empty differ (`Operation.Auth`: absent inherits, `[]` is explicitly
  public). A plain `bool` a `Document` reaches takes neither: it is written even when false, so a
  reader sees each flag's value without knowing its default, bar `Value.Bool`, whose `kind` names
  the type (`TestIR_EveryBooleanIsWrittenWhenFalse`). A `Document` owns its bytes both ways:
  `MarshalJSONTo` pins the canonical options (sorted maps, RFC 8785 minimal escaping, no invalid
  UTF-8), and `UnmarshalJSONFrom` reads
  `irVersion` first, then refuses unknown members, duplicate names and invalid UTF-8 whatever the
  caller's options. A sub-structure encoded on its own takes the caller's options: pass
  `json.Deterministic(true)`. Each `TypeDef` kind codes itself through one generic kind-tagged
  wrapper, and `(*TypeRegistry).UnmarshalJSONFrom` dispatches on the tag; `DecimalLiteral` has no codec
  because it *is* a string type. `grep -rnE 'func .*(Unm|M)arshalJSON' ir/` is the current list;
  never `float64` for money — and in this repo, never in the IR at all, per the representation
  conventions above.
- **Logging:** `log/slog` only, injected — but note the stronger repo invariant: pipeline
  stages don't log at all; they return diagnostics.

Before claiming any Go work done, run and pass the gate, locally or through CI's run on the final
head:

```bash
make gate
```

That is not a summary of CI — it is what CI runs. Every check in `.github/workflows/gate.yml` runs a
`Makefile` target bar `lint`, which the golangci-lint action runs at the version the `Makefile`
pins, so the local command and CI are the same commands; CI splits them across two jobs that run
side by side. The race detector, every schema case and every interrupted write are outside it: a
nightly job runs `make race`, then `make test-openapi-cases`, then `make test-crash-recovery`, on
`main`, and opens an issue when any fails. Read the `Makefile` for the step list rather than
restating it here; `make test`, `make coverage`, `make race`, `make test-openapi-cases`,
`make fuzz`, `make bench` and the rest are individually runnable while iterating.

**Coverage is a gate at exactly 100%, not a target.** `cmd/morphic-covergate` counts
statements from the profile rather than reading `go test`'s rounded percentage, so one uncovered
statement fails the build — `go test ./...` passing locally is not evidence the gate passes.

## Repository rules

These match the conventions already in force across the other dexpace SDK repos
(`dexpace/java-sdk`, `dexpace/dexpace-react`) — kept consistent so contributors don't have to
context-switch between repos.

- Branch from `main`: `type/short-desc` (e.g. `feat/openapi-compiler-skeleton`,
  `fix/ir-nullable-defaulting`, `docs/architecture-milestone-2`).
- No CODEOWNERS, PR/issue templates, or CODE_OF_CONDUCT.md exist in this repo — don't assume them
  or invent content for files that aren't there.
- CI is one `gate` workflow (`.github/workflows/gate.yml`) of two jobs that run side by side, on PR
  and on push to `main`, and a third, the race detector, that runs nightly or by hand and never
  beside them. After the race run, whether or not it passed, that job runs `make test-openapi-cases`
  and then `make test-crash-recovery`, and each run's failure is reported under an issue title of its
  own. Keep it that way — add a check as a step of one of the two jobs rather than a new job or
  workflow; both reference repos converge on one bundled gate over granular per-check pipelines, and
  two jobs is as far as a pull request's run splits. The gate builds, vets and lints for the
  host alone; Windows and wasm are not targets it checks.

## Commits & pull requests

- **Zero nits, zero flaws — correctness before shipping.** A PR is not ready because it works; it is
  ready when there is nothing left to find. Every known defect is fixed or explicitly justified in
  writing before the PR opens, bar a name that fails "Domain terminology" above, which is renamed —
  never deferred silently, never left for the reviewer to catch. This applies to the small things
  too: a doc comment that is imprecise, a commit subject over the 72-char cap, a test that passes
  without asserting what its name claims. "Minor" is a severity, not a permission to ship it.
  - Review the **final** state, not an intermediate one. If commits land after a review, that review
    is stale — re-review the branch as it will be merged.
  - Prefer proving a claim over asserting it — see "verify by executing" below.
  - A limitation that is deliberately out of scope must be stated in the code and in the PR body, in
    a place the next reader will actually reach — not only in a commit message or a scratch note.
  - **A line you were forced onto may already have a decision recorded.** When a change makes an
    unrelated line fail to compile or fail a new check, search the tracker for it, closed issues
    included, before choosing —
    `gh issue list --state all --limit 1000 --search "<file or symbol>"`. A guard tightened in #185
    made one `ir.Naming` literal a violation; the fix picked one of two spellings without knowing
    #184 had already framed that exact choice, said which way it should go, and said it wanted its
    own change. Correcting it took a second PR. Follow the recorded reasoning or say why you are
    departing from it, but do not settle a recorded decision as a side effect of something else.
- **Verify by executing.** Every rule below was learned by shipping its opposite here, and they are
  all one mistake: *asking a question whose answer the thing under test already controls.* Reading
  the code, reading the test, regenerating the golden, compiling one declaration order — none of
  these can disagree with you. Disagreement has to enter from outside: an injected mutation, a probe,
  the opposite order.
  - **Probe, don't read.** Reviews that read the code pronounced it clean while it was silently
    dropping data. Compile the input; inspect the emitted IR *and* the full diagnostic list.
  - **Check a fact where it happens, not where it is configured.** A setting, a default, a document
    or a skill says what should happen; a log, a probe or the tree says what does. Before a change,
    a finding or a rule rests on a fact, name it and check it the second way. A review ranked a
    pushed commit body as landing on `main` because the repository's default squash pastes branch
    bodies, while the last 25 merges had each set their own (#1153):
    `git log -25 --first-parent --format=%b origin/main` shows what merges set.
  - **Break what a test claims to catch.** Assertions that look correct on the page find nothing.
    Tests here have been caught asserting nothing at all, and one "safety net" permitted the exact
    addition it advertised catching. Inject the defect and watch the test fail.
  - **A regeneration that changes nothing looks exactly like a broken `-update`.** A corpus shares
    the blind spots of the code it covers, so confirm a deliberate deletion from a source spec
    fails the suite.
  - **A check that runs is not a check that reaches.** A verifier can be complete, well-tested and
    wired into CI while never meeting the output it exists to check — an early return upstream, or
    an input class no committed fixture produces, is enough. Establish where it reaches before
    claiming what it covers; the testing section names the live instance.
  - **Scope a result narrowly, a defect widely.** These pull opposite ways on purpose. A mutation
    proves something about the site it was injected at, not every site of its kind — so name the site
    in the sentence. But a defect is a property of its *mechanism*: the pointer collision was fixed
    in the union lowering and left standing in the inline-position hoist on the same branch, because
    the fix was scoped to where it was noticed. Sweep every site of the mechanism before closing it.
  - **Derive counts; never maintain them.** Counts and universals in prose are where this repo's
    errors concentrate, and no test can catch them. Prefer the command that derives a number, or
    omit it. If a claim about code must be written down, name the revision it was true at.
- **Conventional Commits**: `type(scope): subject`, imperative mood, subject line only (no period,
  ≤72 chars). Common types: `feat`, `fix`, `refactor`, `docs`, `test`, `build`, `chore`, `ci`,
  `perf`. Scope is the touched package (`ir`, `compilers/openapi`, `passes`, `emitters/go`, `engine`)
  when it narrows things down — omit it when the change is repo-wide.
- **Breaking changes** mark the type with `!` (`feat!:`, `refactor!:`) and explain the break in the
  commit body — don't bury it in the subject line alone.
- **The PR title is the commit subject, unless the branch has one commit.** PRs are squash-merged,
  so the *title* — not the branch's commit subjects — is what lands on `main`. A branch with one
  commit of its own lands under that commit's subject instead, a merge of `main` being no second
  commit: `gh api repos/dexpace/morphic --jq .squash_merge_commit_title` names the setting, and PR
  #1232 shows it. Both take the same Conventional Commits form and the same rules:
  `type(scope): subject`, imperative, no trailing period. A well-formed commit under a prose PR
  title still merges as a non-conforming commit, and every non-conforming subject in this history
  arrived exactly that way. To see the current state rather than trust this sentence, on a clone
  holding all of `main`
  (`.claude/skills/morphic-verifying-changes/references/toolchain.md#deepen-a-shallow-clone-first`):

  ```bash
  git log --format='%s' origin/main | grep -E '\(#[0-9]+\)$' |
    grep -vE '^(feat|fix|refactor|docs|test|build|chore|ci|perf)(\(.+\))?!?: '
  ```

- **Budget the appended number inside the 72-char cap.** GitHub appends ` (#N)` to the squashed
  subject automatically — never type it yourself, but do count it, at the number the PR will get,
  on the title and on a branch's one commit, which lands under its subject. A subject the squash
  replaces lands, if at all, in the body, where nothing is appended, so it holds to 72 without the
  number. Measure before opening, don't eyeball: run
  `python3.14 .claude/skills/morphic-shipping-prs/scripts/subjects.py "$N" "<title>"`, with `N` one
  past `gh api 'repos/{owner}/{repo}/issues?state=all&per_page=1' --jq '.[0].number'`. It reads
  the title and each of the branch's own commit subjects, a branch's one commit measured with the
  number, and exits 1 on a finding in any of them, whatever the title
  (`.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#commit-and-pr-message-form`).
  It counts characters, where `wc -c` and macOS's `awk` count bytes and call a subject with a `→`
  long. Most over-length subjects in this history were *within* the cap until the number was
  appended, which is the whole failure mode; to see that split rather than trust it, pipe the log
  above through `perl -CS -nle 'print if length > 72'` and then through
  `sed -E 's/ \(#[0-9]+\)$//'` before the same `perl`.
- **Never rewrite a pushed PR branch.** Every change to an open PR, whether a review round's fixes
  or `main` merged in, goes on as new commits pushed as a fast-forward. Never amend, squash, rebase
  or force-push it, not even to keep it at one commit. A force-push deletes the per-round diffs a
  reviewer reads and orphans their comments, and the squash merge keeps `main` clean whatever the
  branch holds. To pick up `main`, merge it in rather than rebasing. The squash commit's *body* is
  settled when merging, not by shaping the branch:
  `gh api repos/dexpace/morphic --jq .squash_merge_commit_message` names what a default squash
  pastes, and `COMMIT_MESSAGES` pastes every branch commit's body. So write commit messages that
  could stand on `main`, and set the squash body at merge time.
- PR description: Summary / Test plan (/ Breaking, when applicable). Keep PRs scoped to one
  logical change; split unrelated changes into separate PRs. Every hunk traces to the change's
  request or to a site of its mechanism ("Scope a result narrowly, a defect widely" above); a
  cleanup or bug the change neither needs nor exposes is filed, not folded in.
- **Review a PR as soon as it opens.** Right after creating one, run `morphic-reviewing-prs` on it,
  its second round when the first ran before the push, land what it finds as new commits, and run
  the next round on them, until one finds no `issue:` or `nit:` and leaves no cell unreached or
  reopened
  (`.claude/skills/morphic-reviewing-prs/references/rounds.md#review-ends-with-nothing-left`).
- Write self-contained, human-framed titles/descriptions. No LLM/session artifacts, no internal
  audit/finding IDs, no "remediation"/"audit sweep" framing. State problem, change, and rationale
  on their own terms.

## Filing issues

An issue is read later by someone who was not in this session. File it so the problem can be
reproduced, ranked and fixed from its text alone. Labels are set by hand (nothing syncs them), so
the filer sets them.

### Before filing

- **Search the tracker.**
  `gh issue list --state all --limit 1000 --search "<symbol, file or construct>"`. Every `gh` list
  command here passes a limit: without one `gh` stops at a default number of results, and outside a
  terminal it says nothing of what it left out. Where `gh` reaches GitHub's REST API alone, each
  porcelain command here and in the skills takes the REST form
  `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#gh-porcelain-rest-forms` gives
  or cites.
  A duplicate gets a comment on the existing issue. A recorded decision is followed, or the new
  issue says why it departs from it.
- **Probe, don't read.** Reproduce the problem before writing it up: compile the spec, then quote
  the emitted IR and the full diagnostic list. The reproduction is a minimal spec, not a description
  of one. A negative claim ("X is never checked") names the probe that shows it.
- **One mechanism per issue, every site of it in that issue.** Sweep the sites before filing and
  list them, so a fix scoped to where the bug was noticed shows as incomplete. Unrelated findings
  are separate issues, each ranked, scheduled and closed on its own. An issue that spans tiers is
  split so each part carries its own.
- **File an adjacent bug; don't fix it inline.** The PR stays one logical change.

### Title and body

The title is `area: statement`. `area` is the package or document (`openapi`, `ir`, `passes`, `cli`,
`engine`, `test`, `docs/emitters`); `gh issue list --state open --limit 1000 --json title`
shows the prefixes in use, so reuse one. After the colon: lowercase, no trailing period. A defect
states what happens (`a nested inline allOf lowers to an empty model`), a proposal is an imperative,
and an open question starts `decide whether`.

```markdown
## Problem
<what happens, on its own terms: a minimal spec, the observed IR or diagnostic, the expected result>

## Cause
<symbol or file at the named revision; omit when unknown>

## Direction
<a proposal, labelled as one; the alternatives weighed when there is a real choice>

## Out of scope
<what this issue deliberately leaves, stated where the next reader will reach it>

Related: #N

Priority: P<n>, <rule>. <command> → <result> (spec @<sha>, morphic @<sha>).
```

- **Name the revision** each observation came from and the command behind every number. A count in
  prose is a claim about one revision.
- **Self-contained and human-framed**, as for a commit message or PR: no session artifacts (probe
  labels, "the brief"), no internal finding IDs, no "audit" or "remediation" framing, no assistant
  attribution.
- **No third-party tool, repo or vendor extension key as the reason or origin.** State the problem
  itself. Standards (RFCs, OpenAPI, JSON Schema, Overlay) may be cited. The one external artifact
  an issue may name is the golden spec below, as the thing measured and never as why a change is
  wanted. Grep the draft for what it must not say before filing.
- **Direction is a draft.** The implementer reasons about it and improves it before building it as
  written.

### Priority

Exactly one `priority:` label; the rules below define the tiers, and a label's one-line description
is shorthand. Specs are assumed valid, so impact is measured, not argued, against the **golden
spec**: the milestone's reference input, the Cloudflare API schema
(<https://github.com/cloudflare/api-schemas>, `openapi.json`), itself treated as valid. Read it in
place; it is large and not ours to commit.

```bash
D=$(mktemp -d)   # outside the repo
gh api -H "Accept: application/vnd.github.raw" \
  repos/cloudflare/api-schemas/contents/openapi.json > "$D/openapi.json"
gh api repos/cloudflare/api-schemas/commits/HEAD --jq .sha   # the spec revision measured
go run ./cmd/morphic validate "$D/openapi.json"              # what the compiler already reports
```

Count a construct with `jq` or a short script over the file and quote the command. The first rule
that applies sets the tier:

1. **Housekeeping**: a refactor, cleanup, test, CI or docs task that changes no lowering,
   validation, IR or emit-contract behaviour. **P4**, unless it states which higher-tier work it
   unblocks.
2. **Corrupt-spec guard**: guards, validates or warns against a corrupt spec, or hardens against
   hostile input (crashes, exhaustion or private-address requests on adversarial documents).
   **P4**. A valid construct wrongly refused or mis-lowered is a defect and continues below.
3. **Off the golden spec**: it does not touch it (a construct it never uses, another source
   format, a later OpenAPI version, webhooks, external references, overlays). **P3** if it is
   valid-spec functionality or design that a later emitter, format or version needs, **P4** if it is
   cosmetic, tooling or docs polish. Never higher, however architectural.
4. **Blocks the first emitter**: **P0**. Without it no usable emitter can be built or run on the
   golden spec: the compiler crashes on or refuses a construct the spec uses, the IR has no home
   for a fact a model, operation, request or response needs, or the emitter contract leaves
   undefined something every emitter implements on its first model or operation. The emitter need
   not be perfect, so a gap whose workaround costs only polish (naming, ergonomics, detail) is P1.
5. **Direct impact**: it changes what the golden spec compiles or emits. **P1**. Examples: wrong,
   lossy or missing IR for a valid construct it uses (a fact a consumer needs, kept verbatim in
   `Unmodeled` instead of typed); a valid construct it uses refused; an architecture or design
   decision its output depends on (IR shape, pipeline and package boundaries, the emitter-plan
   contract).
6. **Indirect impact**: it touches the golden spec only indirectly (diagnostic volume or wording on
   it, internal cost, an effect reached only through emitter policy). **P2**.

- **Name the rule and show the probe** in the Priority line. A tier above P4 with no command behind
  it is a guess.
- **Re-rank on new evidence.** When a fix part-addresses an issue, or a new golden-spec revision
  changes what a probe returns, re-run the probe and edit the label in place with a comment saying
  what changed.
- **A tracking issue** states the end goal and the ordered plan. Each step is its own issue with the
  blocked-by relations set on the issues, and the tracker takes the tier of its highest open step.

### Labels

One `type:` label (`gh label list --limit 1000` gives the vocabulary and what each means), plus
`performance`, `security` or `dependencies` when they apply. Read the body from a file so quoting
cannot alter it:

```bash
gh issue create --title "<title>" --body-file draft.md --label type:bug --label priority:P1
```

To audit a tier, read each issue's own `labels`: filtering the REST issues endpoint by label
returns stale matches after a label is recreated.
