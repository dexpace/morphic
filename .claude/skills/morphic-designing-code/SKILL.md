---
name: morphic-designing-code
description: Use when writing or restructuring production Go code in this repository (a new type, method, package, helper or interface, a walk, index or lookup over a document, a value with a format or a state meaning none, a limit, or code in a shared layer), defining or using a term in a document or comment, or before adding or growing a script, prescribed command, CI step, Makefile target or custom check.
---

# Designing morphic code

Correct comes first (`CLAUDE.md`, "Correctness comes first", which also orders style concerns).
Among correct options, code here should scale with the document, take the next format and emitter
without a rewrite, and stay simple to read and extend. Lean functional, not strictly: data in plain
values, behaviour in functions of explicit inputs that return their results and diagnostics, and a
method only where a type guards its own state. `CLAUDE.md`'s invariants and Go style outrank what
follows; each rule here is a cost a later change paid.

## Before writing

| Adding | Rule | Good example |
|---|---|---|
| any function | ask what would make it wrong, and refuse that at entry (`CLAUDE.md`, "Assert aggressively") | `Classify` in `compilers/openapi/internal/value/scalar.go` |
| work on a path every input takes | ask what it costs before writing it (`.claude/skills/morphic-reviewing-prs/references/performance.md#price-common-path`) | `TestWalkDocument_StructsAndMapsCostNoAllocation` |
| a lowering, check, pass or helper | `references/design-rules.md#functional-core` | `Read` in `compilers/openapi/internal/annotation/annotation.go` |
| any name or term | `references/design-rules.md#domain-terminology`, `references/design-rules.md#name-what-it-holds`, `references/design-rules.md#term-an-engineer-would-use`, `references/design-rules.md#one-sense-per-word` | `HasFilename` in `ir/operation.go` |
| state every walk of a run must share | `references/design-rules.md#shared-run-state` | `runMemos` in `compilers/openapi/internal/schemactx/schemactx.go` |
| a walk, index, lookup or cache over a document | `references/design-rules.md#read-once-per-run`, `references/design-rules.md#prune-a-visitor-to-its-carriers` | `checkInferred` (`ir/irverify/inferred.go`), `checkStreamingModes` (`ir/irverify/kinds.go`) |
| a struct, or a field on one | `references/type-size.md#fields-in-optimal-size-order` | `HTTPBinding` in `ir/bindings.go` |
| a value with a format, or a state meaning none | `references/design-rules.md#type-the-form` | `Limit` in `compilers/openapi/internal/budget/limit.go` |
| code in `engine`, `compilers`, `compilers/compilerkit`, `ir` or `passes` | `references/design-rules.md#second-user` | `Compiler` in `compilers/compilers.go` |
| a wrapper, interface or option | `references/design-rules.md#no-forwarding-layer` | `DocumentReader` in `compilers/reader.go` |
| a function another package calls back | `references/design-rules.md#function-crosses-for-a-reason` | `Config` in `compilers/openapi/internal/reftable/table.go` |
| a limit | `references/design-rules.md#bound-the-product` | `MaxSteps` in `compilers/openapi/internal/reftable/table.go` |
| a call into code the package does not own | `references/design-rules.md#catch-reaches-one-goroutine` | `taggedMappingRefusal` in `compilers/openapi/internal/load/load.go` |
| a shape a caller or another consumer will use | `.claude/skills/morphic-changing-the-ir/references/ir-lessons.md#measure-the-premise` | `Deprecation` in `ir/docs.go` |
| a flattened member's reader | `.claude/skills/morphic-changing-the-ir/references/ir-lessons.md#flattened-member-declarations` | `member` in `compilers/openapi/internal/schema/tagreadings.go` |
| a rule or decision another package or phase already makes | `references/deciding-once.md#decide-once` | `Inferred` in `ir/inferred.go` |
| a reading the parser library already makes | `.claude/skills/morphic-openapi-compiler/references/openapi-lessons.md#reuse-library-readings` | `Pointer` in `compilers/openapi/internal/refuri/refuri.go` |
| a helper or algorithm another site may hold | `references/design-rules.md#share-only-what-means-the-same`, `references/design-rules.md#fallback-suits-the-decision` | `hoistScalar` in `compilers/openapi/internal/schema/scalar.go` |
| code that needs no morphic concept | `references/design-rules.md#domain-free-code-lives-apart` | `Catch` in `panicguard/panicguard.go` |
| code only some systems build | `references/design-rules.md#no-build-constrained-production-file` | `imagePath` in `engine/cache/build.go` |
| a script, command, CI step, Makefile target or check | `references/design-rules.md#maintained-mechanism-first` | `forbidigo` in `.golangci.yml` |

## Already checked

Leave function caps, `modernize`, layering, method caps' receivers (functions:
`references/type-size.md#function-or-method-over-a-type-counts`), reachability and
`unimportedCallBaseline` to `.golangci.yml` and `internal/archtest`, and cost claims to
`morphic-measuring-performance`.

## References

- `references/design-rules.md` and `references/deciding-once.md`: the table's rules, callback
  refusals, folding declarations and costs.
- `references/type-size.md`: a type's method count, splitting a type or package, field order;
  `scripts/declarations.py` lists what they and the naming rules count.
