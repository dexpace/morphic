# Micro-Compiler Architecture — Implementation Plan

Status: **done**. Every unit below has landed; what follows is the order it landed in, kept as the
record of how the pieces blocked each other rather than as work outstanding.
`gh issue list --state open --limit 1000` is the truth about what remains.

The design is `docs/micro-compiler-design.md`; this is the order the work lands in and how the
pieces block each other. **Each unit of work is a GitHub issue carrying its own files, steps and
acceptance test** — that detail lives there rather than being repeated here, and the dependencies
below are recorded as real GitHub issue dependencies, not only as prose.

**Goal:** dissolve the `lowerer` god object into packages of pure functions over explicit positions,
and promote what every compiler must agree on into `compilers/compilerkit`.

**Approach:** each lowering step becomes `f(ctx, ts, node, at) → (value, []ir.Diagnostic)` — an
immutable context by value, type interning as the single shared effect, diagnostics returned rather
than accumulated. Concerns become packages under `compilers/openapi/internal/` so the Go compiler
enforces the boundary. Behaviour-neutral by default, with structural fixes carved out explicitly.

## Global constraints

Every task inherits these. They are not restated per issue.

- **Golden output byte-identical**, except where an issue says otherwise. A golden diff is a
  stop-and-explain, never an `-update`.
- **Coverage stays at exactly 100%.** `make coverage` counts statements from the
  profile; one uncovered statement fails the build.
- **The gate is `make gate`**, which is what `.github/workflows/gate.yml` runs step by step. Read
  the `Makefile` for the steps; a list here would only be a copy that goes stale.
- **Every new package needs an `internal/archtest` rules entry**, or
  `TestImportGraph_EveryPackageIsRuledOrExempt` fails.
- **Every extracted package ships table-driven unit tests** built without calling `Compile` and
  without a document fixture. A package that cannot be tested that way has its boundary in the wrong
  place.
- **Every new guard is proven by planting a defect.** A check first observed passing has
  demonstrated nothing.
- **The compiler's public surface does not change:** `Compiler`, `New`, `Formats`, `Compile`,
  `Options`, `GroupingStrategy`.
- One logical change per PR; Conventional Commits; subject ≤72 characters including the ` (#NNN)`
  GitHub appends.

## Order of work

### Prerequisites — nothing else can start

| Issue | Work |
|---|---|
| ~~#57~~ | **Landed.** Allowlist entries are exact unless suffixed `/...`, so a `compilers` entry no longer licenses `compilers/graphql`, and a nested directory sharing a ruled sibling's basename is audited rather than skipped |
| ~~#48~~ | **Landed.** `* text=auto eol=lf`, so the comparison that proves twenty pull requests neutral cannot fail for reasons unrelated to the IR. A clone with `core.autocrlf=true` converted 346 files and failed three test functions before it |
| ~~#159~~ | **Landed.** The general two-order oracle: every mapping's entry order reversed across the corpus, comparing the type registry and the set of diagnostics. Reverting the #108 fix reddens the sweep |
| ~~#160~~ | **Landed**, split by where each half is decidable. The agreement went to `irverify.checkIDs`, which needed the ID shape in `ir` — so it holds for every consumer of a `Document` rather than only under test. Injectivity went to `compile.Types`: a collapsing derivation overwrites one node with the other, and only the registry that saw both interns can still see it |

#48 looked like hygiene and was not. Byte-identical goldens are the sole proof of neutrality across
every conformance snapshot, and a comparison that fails environmentally teaches a reader to dismiss
golden diffs at precisely the point where each one has to be treated as a finding. It blocked #162
and #165, the two entry points, so the ordering was inherited rather than remembered — and #162
landed with it, in that order, in one pull request.

### Framework promotion

| Issue | Work | Blocked by |
|---|---|---|
| ~~#162~~ | **Landed.** Identifier grammar into `compilers/compilerkit`: `compile.TypeID` and friends over a `compile.Space`, with the minted-namespace rule refused by `compile.Types` | — |
| ~~#163~~ | **Landed.** Canonical naming grammar into `compilers/compilerkit`, with `compile.NamingFor` beside it and a conformance suite pinning the boundaries `irverify` cannot see | — |
| ~~#164~~ | **Landed** in three parts: #161 brought `ir/naming-not-words`; `ir/naming-unsegmented` followed for the letter/digit boundary, which a neutral name still carries evidence of; and `ir/naming-not-derived` closed the rest by moving the grammar to `ir` so the verifier can recompute a canonical from its source, which is the only way to see a camel-case boundary. `Hint` followed later, with #54 | — |
| ~~#73~~ | **Landed.** Its text proposed `ir` for both halves and was right about both. The naming grammar went there, and `irverify` validates against it. The ID *grammar* stayed in `compilers/compilerkit`, but `type/primitive/<kind>` followed the naming half to `ir` as `ir.PrimitiveTypeID` — a primitive has no path for a compiler to own — with `ir/primitive-id-not-derived` and `ir/primitive-space-reserved` holding every producer to it | — |

#163 changed no output here: #161 had already fixed the segmentation in `compilers/openapi` and
written it into [naming](./ir/naming.md), so the move was measured against a rule already in
the contract. The graphql and protobuf copies disagree with it — each splits on a short list of
separators rather than on every non-word character — so their goldens move as those drafts rebase,
each with a reddening test and a deliberate golden update.

### Tier 0 — extractions that are pure moves

Each is one PR. All wait on #57 and #48; the rest wait on `diag` because its constructor is the single
diagnostic constructor and sits at the bottom of the import graph.

| Issue | Package | Blocked by |
|---|---|---|
| ~~#165~~ | **Landed.** `internal/diag` — goldens byte-identical, its own rules entry admits `ir` alone | #57, #48 |
| ~~#166~~ | **Landed.** `internal/load` — goldens byte-identical; takes the one Options field it reads | #57, #165 |
| ~~#167~~ | **Landed.** `internal/scan` — cycles and alias amplification share one walk; `nodeview` split out beneath it | #57, #165 |
| ~~#168~~ | **Landed.** `internal/ids` — after the grammar moves, so no second copy lands | #57, #165 |
| ~~#169~~ | **Landed.** `internal/value` — goldens byte-identical | #57, #165 |
| ~~#170~~ | **Landed.** `internal/annotation` — took the site model and the readers `schema.go` declared | #57, #165 |
| ~~#171~~ | **Landed.** `internal/merge` — the conflict lattice is drivable without a lowerer | #57, #165 |

#170 was the one that did not move alone, and it took more than this line predicted. `facets.go`
reads a `site`, whose declarations live in `resolve.go` — but `facets.go` and `schema.go` were also
mutually dependent, so the readers `schema.go` declared moved with them. #167 split similarly:
`nodeview` is read by `schema` and `compose` as well as by the scan, so it founded a package of its
own beneath both. See `micro-compiler-design.md` §5.1.

### Tier 1 — dissolving the god object

Strictly sequential: each conversion depends on the layer below it having moved.

| Issue | Work | Blocked by |
|---|---|---|
| #172 | `Ctx` with accessors; derive indexes at entry | all of Tier 0 |
| #173 | Convert the leaves — constraints, metadata, auth | #172, #159, #160 |
| #174 | `internal/componentlookup` — the pointer-and-identity half only; see below | #173 |
| #176 | `internal/schema` — the recursive core, which takes the rest of `resolve.go` with it. Both its open questions are settled: `hoist` dissolved, `diagnosedConstraints` was redundant and is gone | #174 |
| #175 | `internal/operation` — after the core, not before it; see below | #176 |
| #177 | Remove the `lowerer` struct | #175 |

Both oracles gate the *first* Tier-1 conversion rather than the whole tier, so they are proven
against the old code before any of it moves.

### After the split

| Issue | Work | Blocked by |
|---|---|---|
| #178 | Cap methods per type in `internal/archtest` | #177 |
| #83 | Function-size and complexity caps in `golangci-lint` | #177 |
| #180 | Refresh the package layout and testing strategy in `architecture.md` and `CLAUDE.md` | #177 |

The caps land after the restructuring because they are calibrated against the finished shape;
landing them first would encode the current one. #178 exists because #83 alone would not have
prevented this: no function body in the package exceeds 50 lines against a 70-line cap, and the
failure was type surface, which nothing measured.

#180 matters more than routine doc upkeep. `CLAUDE.md` states the documents are the spec and are
read first, and both it and `architecture.md` §3 carry a package-layout tree that this work
invalidates. A layout diagram that no longer matches the tree actively misleads.

### Absorbed from the existing backlog

Work already filed that lands inside this restructuring rather than alongside it.

| Issue | Relationship | Blocked by |
|---|---|---|
| #86 | Hand-built provenance at 24 sites. Its proposed fix — a method on the lowerer — is invalidated by #177; the equivalent is a constructor in `internal/diag` taking the context. #160 has landed, so the ID-provenance agreement check now covers the property and this issue removes the way to get it wrong in the first place | #172 |
| #84 | Eight copy-pasted reference-resolution helpers, in files that relocate. Sequenced after the move so the relocation and the collapse stay separate reviews | #175 |
| #87 | Mostly overtaken by #97 — the `*_edgecases_test.go` files are gone. The surviving concern, `newRawLowerer` hand-constructing its subject, resolves when there is nothing left to construct | — |

### Deferred, with reasons

| Issue | Status |
|---|---|
| #179 | Source index — blocked on `$ref` handling being correct first (#40; #141 and #143 are closed) |
| ~~#161~~ | **Landed**, deliberately unblocked from #163: promotion would have fixed it, but it was a contract violation shipping today and did not wait on an architecture programme |
| ~~#142~~ | **Landed**, independently as its entry said it could be: the matrix gained a kind per carrier, and property and parameter are separate kinds because their carriers hold different sets |
| ~~#54~~ | **Landed** after #164, which had not reached `Hint`: the shape rules now run over both name channels, and the compilers derive hints through the grammar so the corpus can satisfy them |
| #66 | Closed as superseded — its premise expired when the next compilers landed without it |
| #20, #21 | GraphQL and Protobuf drafts are read-only evidence here, not work items |

## Critical path

```
#57 ─┬─ #162 ─── #168 ──┐
#48 ─┤  #163 ─── #164   │                                          ┌─ #178
     └─ #165 ─┬─────────┼─ #172 ─ #173 ─ #174 ─ #176 ─ #175 ─ #177 ─┼─ #83
              ├─ #166 ──┤          │              │                 └─ #180
              ├─ #167 ──┤          └─ #86         └─ #84
              ├─ #169 ──┤
              ├─ #170 ──┤
              └─ #171 ──┘
#159, #160 ──────────────── #173
```

Twelve steps deep at its longest, with Tier 0 wide enough that six of its seven extractions can
proceed in parallel once `diag` lands.

Of the five that were unblocked at the start, #57, #161 and #48 have landed, and the framework
promotion (#162, #163) with them. **#159** and **#160** have since landed too, so the prerequisites
the later steps wait on are met and `diag` has opened Tier 0. The graph is acyclic, and the dependency columns above are derived from the API
rather than maintained by hand — check both rather than trusting either:

```bash
gh api repos/dexpace/morphic/issues/N/dependencies/blocked_by --jq '[.[].number]'
```

### #175 runs after #176, not before

The upper layer calls `schemaRef`, `carriedSchemaRef` and `fillPropertyDetail`, which are methods on
the lowerer. A free function cannot call a method without a lowerer to call it on, so converting
operations, parameters and content first would mean passing the lowerer through — which is not a
conversion — or injecting those entries as function values, which is the cycle rewritten as a struct
and was already rejected once at #174.

So the core converts first. The dependency is one-way and checkable: the core reaches nothing in
`operations.go`, `params.go` or `content.go`.

### #174 did not split where the file did

`resolve.go` turned out to answer two questions, not one. *What does this `$ref` name, and is
something already interned there* needs the document's own path, what it declares, and the type
registry — nothing else, so it became `internal/componentlookup`. *Follow it far enough to lower
what it points at* is the schema walk reached through a reference: it calls into `schema.go` and
`compose.go`, which call back, and no package boundary can be drawn through it.

So seven functions left and eight stayed, and the eight go to `internal/schema` at #176 rather than
forming a package of their own. `micro-compiler-design.md` §5 records the corrected dependency
diagram — the cycle is `schema ⇄ compose ⇄ resolve`, which is why this looked separable and was not.
