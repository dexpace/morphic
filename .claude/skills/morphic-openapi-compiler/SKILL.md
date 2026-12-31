---
name: morphic-openapi-compiler
description: Use when changing, reviewing or debugging code under compilers/openapi, the OpenAPI specs and goldens under testdata, docs/compilers/openapi.md or docs/parser-library.md.
---

# Working in the OpenAPI compiler

A change here is done when every construct it touches lands in the IR, at every position and in
every spelling the specification allows, and every diagnostic it emits is true for the input that
drew it (`references/lossless-and-diagnostics.md`).

## Where things are

- **Rules.** `docs/compilers/openapi.md` is normative: one keyed entry per lowering rule, each
  naming its cases, codes and tests. Find a rule by its key
  (`grep -n '^### ' docs/compilers/openapi.md`) rather than reading the whole file, and cite it as
  `docs/compilers/openapi.md#<key>`. A rule's text names no issue: what it leaves open, a limit with
  its issue, goes in its `- Status:`, and `TestLoweringSpec_TextStatesEachCodeAndNoIssue` refuses an
  issue anywhere else (`CONTRIBUTING.md`'s lowering-rule recipe).
- **The library.** `docs/parser-library.md` records each parser-library behaviour the compiler
  depends on, each pinned by a canary in `compilers/openapi/internal/canary`. Cite the entry; never
  restate a behaviour or name a library version.
- **Packages.** `compilers/openapi` is the public face, and the work is in
  `compilers/openapi/internal`, whose import order `internal/archtest` enforces. Read the order
  from `rules` there and the layer from `layers`.
- **Tests.** End-to-end tests, goldens and the conformance corpus run in `compilers/openapi/e2e`.
  `TestLoweringSpec` holds the rules document and the code to each other in both directions.
- **Names.** Lowerings, rules, codes and cases follow
  `.claude/skills/morphic-designing-code/references/design-rules.md#every-name-is-a-domain-term`.

## Before calling a change done

- Compile the input and read the IR and every diagnostic with
  `go run ./cmd/morphic compile --verify --diagnostics-per-code-limit 0 <spec> 2>"$file"`
  (`references/lossless-and-diagnostics.md#compile-and-read-every-finding`).
- A new conformance case follows step 4 of `CONTRIBUTING.md`'s lowering-rule recipe and
  `references/openapi-lessons.md#conformance-case`, and passes
  `go test ./internal/harness ./compilers/openapi/...`.
- Run `go test ./...` once: tests in other packages read the corpus too.
- Run `make cases` at the final head: CI runs the core schema cases alone
  (`.claude/skills/morphic-verifying-changes/references/toolchain.md#cases-before-done`).

## Traps that recur

- One construct has several readers: before changing how a keyword is read, find every reader of
  it (`references/openapi-lessons.md#every-reader`), and before changing a position's node kind,
  the old kind's readers (`references/openapi-lessons.md#readers-of-a-changed-kind`).
- A non-resolver reading the library implements is called, not re-derived
  (`references/openapi-lessons.md#reuse-library-readings`), but two schemas are compared by
  rendering raw nodes, as the model misses keywords
  (`references/openapi-lessons.md#compare-raw-nodes`).
- A malformed construct is reported once, by load's rule table
  (`docs/compilers/openapi.md#validation`); a lowering adds no second report
  (`references/lossless-and-diagnostics.md#one-defect-one-finding`).
- A version's specification text decides validity, not its published JSON Schemas
  (`references/openapi-lessons.md#spec-text`).
- A new bound's outcome comes from the rule entry for its kind
  (`references/openapi-lessons.md#bound-outcome-from-the-rules`), or from what its cut changes
  (`references/openapi-lessons.md#bound-of-another-kind`).
- A refusal made after a `$ref` has read a document keeps each finding in its source table
  (`references/openapi-lessons.md#refusal-findings-in-its-table`).
- A new entry in `ids.Namespaces` rewrites every golden document
  (`.claude/skills/morphic-changing-the-ir/references/ir-lessons.md#new-id-namespace`).
- A value an IR field never held goes false in documents no test reads
  (`.claude/skills/morphic-changing-the-ir/references/ir-lessons.md#widened-field-values`).

## References

- `references/openapi-lessons.md`: readers, load, library mirrors, references, heuristics, YAML
  spellings, input routes, tokens, decoding and corpus.
- `references/lossless-and-diagnostics.md`: every keyword lands somewhere at every version, position
  and spelling, nulls, merges, promotions, fallbacks, guards, and right diagnostics.
- `references/command-line.md`: the command's options, JSON report and exit status.
