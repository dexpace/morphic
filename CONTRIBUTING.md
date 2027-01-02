# Contributing to Morphic

This guide is the way in. It says what to read for the change you are making and how to run the
checks, then walks the three changes most contributions are: a lowering rule in the OpenAPI
compiler, a pass, and a compiler, and ends with merging a dependency update. Each step names the check that fails when the step is
missed, so a red test points back to the step, and says so where nothing checks it, so a green run
is not read as more than it proves. The rules themselves live in the root guidance,
[`CLAUDE.md`](CLAUDE.md), and in the design documents under [`docs/`](docs/); this guide links them
rather than restating them.

## Before you start

- **Toolchain.** The Go release `go.mod`'s `go` directive names, or newer. Lint runs
  golangci-lint at the version `make print-lint-version` prints, built with the Go release
  `make print-go-version` prints, as CI builds it. Another build can fail to type-check this
  module, reporting `typecheck` errors rather than findings, or silently skip a rule that reads
  types, which `make lint-selftest` notices only where it plants a finding for that rule, so
  `make lint` warns when yours is not CI's. To install CI's:

  ```bash
  GOTOOLCHAIN=go$(make print-go-version) go install \
    github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(make print-lint-version)
  ```
- **The gate.** `make gate` runs every check CI runs, in the order CI runs them, and
  `go test ./...` passing is not evidence it passes. [Run the checks](#run-the-checks) says what it
  holds and how to run one part of it while iterating: one package
  (`go test ./compilers/openapi/...`), one test, or `make coverage` or `make lint` on their own.
- **Conventions.** Branch names, commit messages and pull requests follow the root guidance's
  [Commits & pull requests](CLAUDE.md#commits--pull-requests); Go code follows its style section.

### What to read

Read the documents for your layer, and skip the rest until you need them.

| You are changing | Read first | Read when you need it |
|---|---|---|
| A lowering rule of the OpenAPI compiler | the rules near yours in [`docs/compilers/openapi.md`](docs/compilers/openapi.md), and the [IR design](docs/ir/README.md) document of the shape it fills | [`micro-compiler-design.md`](docs/micro-compiler-design.md), for why the compiler's packages split where they do; [`parser-library.md`](docs/parser-library.md), before relying on what the parser library returns |
| A pass | [`architecture.md`](docs/architecture.md) §2.2 | the IR design documents of the nodes it reads |
| A compiler | `architecture.md` §2 and §3, the IR design, [`ir-spec-matrix.md`](docs/ir-spec-matrix.md) | [`prior-art.md`](docs/prior-art.md), [`reference-learnings.md`](docs/reference-learnings.md) |
| The IR | the IR design, `architecture.md` §2.5, `prior-art.md` | `reference-learnings.md` |
| An emitter (none exists yet) | [`emitters/`](docs/emitters/README.md), `architecture.md` §2.3 to §2.5 | `prior-art.md` |

### Where a test goes

- **A unit test sits beside the code it tests,** in its package, in the `_test.go` named after the
  file that declares what the test's name says it tests, as `TestCheckDeclaredIDs_EmptyPropertyID`,
  of `checkDeclaredIDs` in `ir/irverify/declared.go`, sits in `declared_internal_test.go`. Once a
  file's tests split by topic, each part keeps that prefix, as `load_entry_internal_test.go` does
  beside `load.go`. A scenario several files of a package decide together goes in a file named for
  the scenario, as `passes/validate_propids_test.go` is, a check over a whole package in one named for
  what it checks, as `ir/nofloat_test.go` is, and in a package of one source file a test file needs
  no prefix.
  *Fails if missed:* `make coverage`, for a test in another package than its code, since coverage
  counts only a package's own tests. Nothing fails for a test in the wrong file of its package.
- **A test is external, `package x_test`, unless it cannot be.** It reaches what it must of the
  package's internals through the package's `export_test.go`, which names each one once, under its
  exported spelling or, where that is taken, a name that says what it adds, as
  `irtest.CompareGoldenOn` does. A test that needs an unexported field or method, a generic, or a
  variable it assigns stays inside the package, in `x_internal_test.go`, and so do a package's
  tests when moving them out would take more than ten aliases, enough to make a second API, as
  `schema`'s and `operation`'s would. A fixture both sides use is declared once, exported, in
  `export_test.go`, as `schema.Lowerer` is. A `cmd` program's tests are all inside it, under plain
  names, since a `main` package cannot be imported.
  *Fails if missed:* nothing. A test written inside the package that could be external compiles and
  runs.
- **A test is named for what it tests.** A `TestFunc_Scenario` name is a function's or a type's, and
  the file follows from it as above. The scenario, or a table case's name, takes the form
  `CLAUDE.md`'s "Domain terminology" gives it, as in `TestCheckDeclaredIDs_EmptyPropertyID`. A test
  that pins a construct or a lowering rule may take the construct's name instead, as the
  `TestPathItemRefSiblings` tests do, and then sits in the file of the construct or of the entry
  point it runs through. A function that asserts on a test's behalf calls `t.Helper`, except one a
  table runs as a case's body, as the conformance corpus's assertions and the canaries are: it is
  the case, so its failure reports the line in it that fails.
  *Fails if missed:* nothing checks a test's name. `TestTestHelpers_StartWithHelper` holds a function
  a test calls directly to `t.Helper`, by that use and not by its signature, which is all `thelper`
  could read.
- **A helper is written once.** One that several test files of a package share sits in one of
  them or, when it is new, in the package's `helpers_test.go`, or `helpers_internal_test.go` inside
  the package. One that several packages share is in `compilers/openapi/internal/openapitest`,
  `compilers/openapi/internal/servicectx/servicectxtest` or `ir/irtest`, as
  `openapitest.SchemaFromYAML`, `servicectxtest.Context` and `irtest.RepoRoot` are, when it builds or
  reads what those packages serve, a spec and its diagnostics, a lowering context or the IR. One
  that belongs there but cannot live there, as `parseFull`, which compiles through `openapi.New`,
  is written in each package that needs it, and each copy says why. A helper outside what any of
  them serves, such as a file read or a stub compiler, is written where it is needed, and so is one
  whose body is a single expression, such as `ir.TypeRef{Target: id}`, which holds no behaviour for
  a copy to drift from.
  *Fails if missed:* nothing. A copy compiles beside the original.
- **Code only tests call is test code.** A production function no binary reaches, itself or
  through what calls it, is deleted or moved into the tests it serves: into the test file that
  calls it, or into the package's `export_test.go` when an external test does, as
  `compilerkit`'s `TypeInterner.Len` is. One kept for a caller the module does not have yet, such as `ir`'s
  `ExposedProperties` for the emitters to come, is named with that caller in
  `internal/archtest`'s `uncalledLibraryRoots`, and a package whose production files exist for
  tests, such as `openapitest`, in its `testHelperPackages`.
  *Fails if missed:* `TestReachability_OnlyTestsReachNoFunction`, which also fails on an
  `uncalledLibraryRoots` entry a binary reaches and on a `testHelperPackages` entry that exempts no
  function. Nothing fails for a field or a constant only tests read, or for an exported method of a
  type the program converts to an interface, which reflection could call.
- **An end-to-end test of the OpenAPI compiler goes in `compilers/openapi/e2e`,** in a file named
  for the construct or the property it checks: a test of what the compiler does as a whole, which no
  one package decides, such as the conformance corpus, the goldens, fuzzing, benchmarks and a
  scenario several packages settle together. A test of one package's code stays in that package even
  when it compiles a whole spec through `openapi.New` to reach the code, as `internal/schema`'s
  `parseFull` tests do, since only there does it count toward that package's coverage. The e2e
  package holds no code, so its tests cover nothing, and the code they reach still needs a unit test
  beside it; `compilers/openapi` itself holds only the tests of its own files. A helper several of
  the package's files share is in its `helpers_test.go`, except the corpus's own reader, which
  `conformance_test.go` declares, and a fixture the files of one construct share, which stays with
  that construct.
  *Fails if missed:* `make coverage`, for code only an end-to-end test reaches. Nothing fails for an
  end-to-end test written in the compiler's own package or in one of its internal packages.
- **A test of behaviour an open issue describes, which no change yet delivers, is pending.** It is
  written in a `<name>_pending_test.go` file under `//go:build pending`, its doc comment citing the
  issue as `GitHub #<n>`. `make vet` compiles it in `compilers/openapi/e2e`, the one package it
  vets under the tag, so a helper it calls cannot be renamed out from under it, and no gate runs it:
  it fails today by design, and the change that closes the issue removes the tag and the word.
  *Fails if missed:* `TestPendingTests_EachCitesAnIssue`, for a pending file without the tag or a
  test of one without its citation, and `make vet`, for a pending file in `compilers/openapi/e2e`
  that no longer compiles; one in another package is compiled by nothing.

## Run the checks

One command, and it must pass before a change lands:

```bash
make gate
```

That is not a summary of CI; it is what CI runs. Every check in `.github/workflows/gate.yml` runs a
`Makefile` target bar `lint`, which the golangci-lint action runs at the version the `Makefile`
pins, so the local command and CI run the same steps; CI splits them across two jobs that run side
by side. The race detector, every schema case and every interrupted write are outside it: a nightly
job runs `make race`, then `make test-openapi-cases`, then `make test-crash-recovery`, on `main`. The `Makefile` holds
the step list, and each target (`make coverage`, `make race`, `make test-openapi-cases`, `make fuzz`,
`make bench` and the rest) runs on its own while iterating. Coverage is gated at exactly 100% of
statements, counted from the profile rather than from `go test`'s rounded percentage, so one
uncovered statement fails the build.

Run a single test with `go test ./ir -run TestName`. Beyond that:

- **Golden snapshots.** `testdata/golden/` and `testdata/conformance/` pair each spec with the IR
  it must compile to, byte for byte, except the `irVersion` stamp: the helper asserts it rather than
  storing it, so moving the version rewrites no golden. After an intentional change, rewrite them
  and review the diff:

  ```bash
  go test ./compilers/openapi/e2e -run 'TestGolden|TestConformance' -update
  ```

  The plan is held to the same documents: `emitters/plan/e2e` builds the plan of each IR
  golden, with no compiler in the loop, and compares it with a golden of its own under that
  package's `testdata/`. So a change that moves an IR golden, or adds one, runs
  `go test ./emitters/plan/e2e -update` after the command above, which also removes the plan
  golden of an IR golden that is gone.

- **Conformance corpus.** Each case in `testdata/conformance/openapi/` is a minimal spec that
  witnesses one or more rows of the [spec capability matrix](docs/ir-spec-matrix.md). To add one,
  write `<name>.yaml`, add an entry to `conformanceCases()` in
  `compilers/openapi/e2e/conformance_test.go` naming its assertion, list it under the matrix rows it
  witnesses in `testdata/conformance/openapi/matrix.md`, then run the command above to write
  `<name>.golden.json`, and name the case in the rule of the
  [OpenAPI lowering specification](docs/compilers/openapi.md) it pins. The suite fails on a spec
  with no entry, on a case no rule names, and on a matrix row OpenAPI can express that no case
  witnesses, unless `matrix.md` lists the row as uncovered with a reason.
- **Oracle harness.** `go run ./cmd/morphic-harness <file|dir>` runs specs as
  `morphic compile --verify` does, passes included, through the bug-catching oracles, stopping at
  the first that fires for each: no panic, the `ir/irverify` structural invariants, no error
  diagnostic, JSON round-trip, determinism, pass idempotence, order-invariance, and
  sequence-order-invariance, which reverses `allOf` and `required` sequences. It exits `1` if
  any spec fails. `testdata/` holds negative fixtures that fail on purpose, so sweep it with
  `go test ./internal/harness`, which knows which ones are expected to.
- **IR census.** `go run ./cmd/morphic-census <file|dir>...` compiles the specs and lists every
  fact of the IR with the number of documents that set it and the number of instances, zeros
  included: each member of its structs, the emptiness of a member whose empty value differs from
  its absence, and each value of its enumerations. The facts no committed spec sets are held to
  `testdata/unwitnessed.golden.txt`, which `go test ./cmd/morphic-census -update` rewrites and
  which scopes the first emitters (`docs/emitters/milestones.md`). Run it from inside the module:
  it reads the IR's declarations through the go command.
- **Schema cases.** `go test ./internal/harness/openapicases`, in the gate, holds the core schema
  cases to the baselines under its `testdata/`; `make test-openapi-cases`, which the nightly job
  runs on `main`, holds every case, those in `testdata/full/` too. Every line of a baseline names an
  open issue: its reason is a key of `Reasons` whose text opens `#<issue>: `.
  `TestReasons_EachCitesAnIssue` holds that form; no test reads whether the issue is still open.
  When `make test-openapi-cases` fails, or the nightly job opens
  `ci: the nightly cases run finds a difference on main`, each failure is a line naming the case,
  what was found and the command writing it,
  `go run ./cmd/morphic-harness -cases full -case-index N`, which prints the case's sources and each
  oracle's result: a spelling's with both spellings' sources and their difference, a presence
  finding's with the name of the neighbour it equals. `-case-index` takes an index alone, and no
  command prints the index of a case named anywhere else, a baselined line's or a neighbour's. Then:
  1. A line whose finding is gone is a fix landed: regenerate, and commit the deletion.
  2. A new finding the cases wrote themselves, a difference besides the spelling under test, is
     the cases' to fix, with a test of the writer in `internal/harness/openapicases`.
  3. Any other is the compiler's. Search the tracker for its shape; a new site of an open issue's
     cause is a comment there, anything else a new issue (`CLAUDE.md`, "Filing issues"). Then
     regenerate, which writes the line as `unclassified`, and give it the key of that issue, adding
     one to `Reasons` where none fits.

  ```bash
  go test ./internal/harness/openapicases -update                   # the core baselines
  go test ./internal/harness/openapicases -run TestFull_ -full -update  # testdata/full
  ```

- **Interrupted writes.** `go test ./engine/filesync`, in the gate, runs every scenario of the
  planning model over every root, on three modelled volumes, one run cut after each operation it
  makes, and holds the runs after it to recovering the root. Beside that sweep it draws random
  histories of runs, cuts, an owner's saves and power losses. `make test-crash-recovery`, which the nightly
  job runs on `main`, cuts two runs, sweeps a disk too and draws more histories. When either fails,
  or the nightly job opens `ci: the nightly interrupted-write sweep fails on main`, the failing test
  says which of the two it was.

  Under `TestInterrupted_EveryCutPointRecovers`, or its twin on the disk, the failing subtest names
  the volume and the scenario, and each line under it a sequence that ended wrong: the root it began
  from, the runs, each a generation of the scenario by its label and the operation it was cut after,
  then the generation that should have recovered it, and what was left.
  `root "empty", (2 cut 5)(1 cut 4) then 1` is generation 2 cut after its fifth operation, then 1
  after its fourth, then 1 run whole, twice.

  A run that is not cut shows its label alone. A line naming no cut reports a fault that needs no
  interruption, in what planning decides or applying does on an ordinary run. Where applying leaves
  its write journal behind, the scenario `change, add, drop` prints these among its lines:

  ```text
  root "empty", uninterrupted 1: a write journal left
  root "empty", (1): a run left 8 trees to cut it at, where its plan takes 9 operations or more
  root "empty", (2) then 1: a write journal left
  ```

  The first is generation 1 run whole over the root, with no run before it. The second is the same
  run, which made an operation fewer than its plan asks for, here the removal of that journal: a
  sweep has no more places to cut a run at than it makes operations, so where no line beside it says
  what is left undone, the modelled volume fails to record one. The third is generation 2 run whole,
  then 1. Read such lines first, since the same fault shows again in lines naming a cut. A line with
  no `then`, as in `root "empty", (1 cut 5)(2): a run reports what the uninterrupted one does not`,
  is about the last run it names, here one of generation 2: it was refused or reported a file
  edited, where the same runs with none cut do neither.

  Rerun the scenario, which takes seconds, with `-full` where a line names two cut runs:

  ```bash
  go test ./engine/filesync -run 'TestInterrupted_EveryCutPointRecovers$/joins_none/change,_add,_drop$'
  ```

  Under `TestInterrupted_EveryRandomHistoryRecovers` the subtest names the volume, and the lines
  above `seed N:` say what went wrong at the end of the history below it, one event a line: a run by
  its files, how it ended and after how many operations, and what it found; what its owner saved or
  deleted; and what a power loss left. Where applying leaves its write journal behind, the first
  history on the volume `joins_none` fails, and this is how its report opens:

  ```text
  the run after it did something: []
  seed 0:
  its owner saves A/a/B, mode L---------
  a run of café="// Code generated by morphic\n2": finished after 6 operations, finding [engine/manifest-absent]
  ```

  Every draw follows from the seed, so the volume run again stops at the same history, with `-full`
  where N is past those the gate draws:

  ```bash
  go test ./engine/filesync -run 'TestInterrupted_EveryRandomHistoryRecovers/joins_none$'
  ```

  A line `no history reached` names no seed. The histories drew nothing of the kind it goes on to
  name, such as a run cut with its write journal landed, so they show nothing of it: mend the
  draws.

  No record excuses a sequence or a history: the fault is in what planning decides or in the order
  applying does it, never the model's to accept. Find the first run whose plan is wrong, add its
  root and generation as a row of `TestReconcile_ReconcilesEachPathByTheRules`, or a records test where the
  write journal lost what the next run needed, and fix it there, by the rules in
  `docs/emitters/write-integrate.md`. The sweep and the histories are what show a rule complete, so
  run `make test-crash-recovery` before relying on a change to either half.

- **Fuzzing.** `make fuzz` runs every fuzz target for 5s each (`make fuzz FUZZTIME=5m` for a
  longer search). One target runs on its own with, for example,
  `go test ./compilers/openapi/e2e -run '^$' -fuzz '^FuzzCompile$' -fuzztime 1m`.

## Add a lowering rule to the OpenAPI compiler

A lowering rule says how one OpenAPI construct reaches the IR: the field it fills, what it keeps in
`Unmodeled` and under which reason, and what it reports. Each rule is one entry of
[`docs/compilers/openapi.md`](docs/compilers/openapi.md).

1. **State the rule.** Edit the entry that already covers the construct, and add an entry only for
   a construct no rule covers: a `### ` heading whose text is the rule's key in code, its text, and
   the fields that close it (the document's opening paragraphs say what each field holds). The text
   says what the construct lowers to, and when each code the rule reports fires, written
   `openapi/<code>`; what the compiler does not do yet goes in the Status, with its issue, and the
   text names no issue. Write the rule before the code; it is what the review checks the code
   against. A rule whose fact a policy fills cites [`policies`](docs/compilers/openapi.md#policies)
   for how the policy is switched, marked, ordered and reported, and states only its own trigger
   and reading.
   *Fails if missed:* `TestLoweringSpec_RulesAreKeyedAndCarryEvidence` for an entry that names no
   evidence, `TestLoweringSpec_TextStatesEachCodeAndNoIssue` for a code the text never writes or an
   issue it names, and every `TestLoweringSpec` test for an entry in a shape the reader refuses. A
   rule never written fails the checks of steps 2 and 4 instead, once its code or case exists and no
   rule names it. Nothing checks that a policy's rule cites `policies` rather than restating it.

   If the IR has no field for what the rule needs, stop here: that is a change to the IR, which
   [`architecture.md`](docs/architecture.md) §2.5 governs. Until it lands, the rule keeps the
   construct verbatim under `unimplemented`.
2. **Add a diagnostic code, if the rule reports one.** Declare it in
   `compilers/openapi/internal/diag/diag.go`, add it to `codes()` in `diag_test.go`, and name it in
   the rule's Codes field and its text. Its doc comment names every site that reports it; a reviewer
   checks that, and no test does.
   *Fails if missed:* `TestCodes_MatchTheDeclaredSet` for `codes()`,
   `TestLoweringSpec_CodesAreDeclared` for a code no rule names, and
   `TestLoweringSpec_TextStatesEachCodeAndNoIssue` for one the Codes field names and the text does
   not.
3. **Implement it** where the rules near yours are lowered: their Tests fields name the packages
   that hold the code, and `micro-compiler-design.md` says why each package holds what it does.
   Within the package, the code joins the file that lowers its construct, as an allOf rule's code
   joins `schema`'s `allof.go`, or, in a package split by responsibility, the file of the
   responsibility it serves, as a visibility rule's joins `merge`'s `visibility.go`. A construct or
   responsibility no file holds yet starts a file named for it, however small, and a helper goes
   with what it serves, not with its caller. A rule reads a schema from its statement
   (`compilers/openapi/internal/schemaast`), not from the parser library's model, and a keyword the
   statement lacks is added to `specrules`'s rows and filled in the statement's `model.go`, the one
   file that reads the model. Two places outside it still read the model's fields: the load phase,
   which builds the bindings from it before any statement is read, and the operation walk. Wherever
   the model is read, it can read an absent field and an empty one alike, so check what it returns
   before you branch on it. A call of the library that panics on input it accepts runs behind
   `diag.Catch`, whose text the diagnostic quotes, as `load`'s guards do: no package but `panicguard`
   may call `recover` outside its tests. The root guidance's caps apply: no function over 70 lines
   or a cognitive complexity of 20, no type under `compilers/` over 20 methods, no doc comment over
   100 words, and no lint suppression in the source. A call into a package the caller does not
   import, through a function, an interface or a type argument passed to it, counts in
   `unimportedCallBaseline` (`internal/archtest/callshape_test.go`): pass the caller a value instead, or,
   for a call of a kind the table keeps, such as an immediate callback, raise its pair's
   count. *Fails if missed:* `make lint`, a hand-written `recover` among its findings,
   `TestModelHolders_NoOtherPackageHoldsAParserSchema` for a package outside its list that holds the
   model's schema type, whether it imports the library or not, `TestModelReads_HeldToTheBaseline`
   for a read of the model beside the statement, `TestMethodsPerType_StayUnderTheCap`,
   `TestDocComments_StayUnderTheCap`, `TestSuppressions_NoDirectiveRemainsInTheSource`,
   `TestCallShape_HeldToTheBaseline`. Nothing fails for code in the wrong file of its package.

   A schema rule shares three readings with every other rule, and goes through each rather than
   reading for itself:

   - **What a node keeps.** Record each keyword the rule keeps as a pending unmodeled entry in the
     node's `unmodeled.Collector`, through `schema`'s `pendingkeeps.go`. Where each is kept is
     decided once, as the node's lowering finishes. Never write a node's `Unmodeled` yourself: a
     keyword two conjuncts keep would then be kept twice, or under the wrong conjunct's key.
     *Fails if missed:* `schema.TestEntryKeptOnce_EveryKeywordOfAGridIsKeptOnce`, for a keyword its
     grid writes. Nothing fails for a keyword the grid does not write, so add it to the grid's
     shapes.
   - **Whether a schema admits null.** Ask `nullAnswerReadingsOf` in `schema`'s `null_memo.go`, which
     reads each schema once a run, across its references and its `allOf`, under the
     nullable-inference policy. Never read `nullable`, or a `null` in a `type` list, yourself.
     *Fails if missed:* `TestCore_SpellingsHoldTheRecord` and
     `TestCore_EveryKeywordIsCarriedEverywhere` in `internal/harness/openapicases`, for a reading
     that differs at a case the core writes.
   - **Which union a position lowers.** `readConjunction` in `schema`'s `union_beside_structure.go` lists the
     `oneOf`s and `anyOf`s a position and its inline `allOf` entries write, and chooses the one the
     position lowers. Never list them, or choose among them, yourself.
     *Fails if missed:* `e2e.TestUnionBesideRest_EverySpellingLowersAlike` and
     `schema.TestConjunction_UnionsNoChoicePicksAreKept`, for a reading that changes with where a
     union is written.
4. **Add a conformance case and a unit test.** Write a minimal spec at
   `testdata/conformance/openapi/<name>.yaml` that exercises the rule, add an entry to
   `conformanceCases()` in `compilers/openapi/e2e/conformance_test.go` naming its assertion, list it
   under each [`ir-spec-matrix.md`](docs/ir-spec-matrix.md) row it witnesses in
   `testdata/conformance/openapi/matrix.md` (none, for a case that pins only a diagnostic), write
   the assertion in the `conformance_<family>_test.go` of its construct, and name the case in the
   rule's Cases field. Then write its golden alone, since
   a run that also reaches `TestConformance_TableNamesEveryCorpusSpec` reads the directory before
   the golden exists:

   ```bash
   go test ./compilers/openapi/e2e -run '^TestConformance$/^<name>$' -update
   ```

   Coverage is counted per package, and the case runs in `compilers/openapi/e2e`, which holds no
   code of its own, so it covers nothing: the code you wrote also needs a test in its own package,
   placed as [Where a test goes](#where-a-test-goes) says, which the rule's Tests field then names.
   *Fails if missed:* `TestConformance_TableNamesEveryCorpusSpec` for a spec with no entry,
   `TestConformance/<name>` for a golden that does not match, `TestLoweringSpec_CasesAreTheCorpus`
   for a case no rule names, `TestConformance_EveryRegisteredFormatIsHeldToItsColumn` for a name in
   `matrix.md` that is no spec and for a row that has both a witness and a reason, and
   `make coverage` for a statement only the case reaches. Nothing fails for a spec that witnesses a
   row but is not listed under it.

   A keyword the Schema Object gains also gets a construct row in
   `internal/harness/openapicases/constructs.go`: its two values, the versions writing it and the
   targets it is said of, or, for a keyword nothing carries, why not. The schema cases then write it
   at every position, in each spelling that moves it, for the case oracles (the root guidance's
   Testing strategy says what each holds).
   *Fails if missed:* `TestCases_CoverTheRuleTable`, for a keyword of the rule table no construct
   row writes at a version that defines it.
5. **Regenerate what the change moves, and read the diff.** Other goldens may change too:

   ```bash
   go test ./compilers/openapi/e2e -run 'TestGolden|TestConformance' -update
   git status --short testdata/
   ```

   The plan of each IR golden has a golden too, so a case added, or an IR golden the change moved,
   moves `emitters/plan/e2e/testdata/`. Rewrite it once the IR goldens are settled, and read
   what the change did to the plan:

   ```bash
   go test ./emitters/plan/e2e -update
   git status --short emitters/plan/e2e/testdata/
   ```

   *Fails if missed:* `TestGolden_PlanOfEveryCorpusDocument`, for an IR golden with no plan golden
   and for a plan golden that does not match.

   A fix that makes two spellings lower alike, or carries a keyword that was dropped, leaves lines of
   `internal/harness/openapicases/testdata/` naming no finding, and the case oracles' tests fail on
   them as stale. Regenerating the baselines deletes them; read what else it moved:

   ```bash
   go test ./internal/harness/openapicases -update
   git diff internal/harness/openapicases/testdata/
   ```

   A line the diff adds is a finding the change made, written as `unclassified`, which fails until
   the compiler is fixed or the line is given the reason, a key of `Reasons`, of the issue it sits
   under, which every key of `Reasons` cites. A line whose finding changed keeps its reason, so
   check the reason still holds.

   The lines of `testdata/full` are the findings outside the core, which the gate does not run:
   `make test-openapi-cases` checks them, as the nightly job does, and this rewrites them the same way, in a few
   minutes:

   ```bash
   go test ./internal/harness/openapicases -run TestFull_ -full -update
   ```

   A regeneration that changes nothing looks exactly like a broken `-update`, and nothing checks
   that an assertion asserts anything: delete the construct from your spec once and watch the case
   go red before trusting it.
6. **Cite the rule, don't restate it.** A comment or test that relies on the rule cites it as
   `docs/compilers/openapi.md#<key>`, on one line.
   *Checked by:* `TestLoweringSpec_CitationsNameARule`, which fails on a citation naming no rule: a
   misspelt key, or a rule renamed without its citations. Nothing requires a citation.
7. **Run the gate:** `make gate`. A statement only a fault-injection seam reaches still needs a test
   that reaches it; `make coverage` names the file and line it misses. On a loaded machine
   `TestLibraryBehaviour` and `TestResolverOracle_VerdictMatchesResolverBehavior` can read a slow
   child as hung under `make coverage` (#1010); rerun before reading that failure as yours, and
   before recording it with `-update`.

## Add a pass

A pass is an IR-to-IR step the engine runs after a compile
([`architecture.md`](docs/architecture.md) §2.2). An analysis reports on the document it is handed;
a transform returns a new one. A transform changes the document through an `ir.Editor`
(`ir.NewEditor`), which reads, changes and removes a type, service, group, operation, server,
channel, message or auth scheme by its ID: `UpdateType`, `UpdateOperation` and their kin hand the
change a deep copy of the node to alter, `ReplaceType` puts a type built afresh in place of the one
at its ID, `RemoveOperation` and its kin remove one, and `UpdateDocument` changes the document's own
fields. `Finish` returns the new document, sharing everything the edit left alone, beside an
`ir/edit-refused` error for each call the editor refused, such as a write at an ID the document does
not hold or a change minting an ID. Return that document as it is: writing into it can write the
input it still shares. Building or writing a registry or a slice of the service tree any other way
fails the `registrywrites` or the `servicetreewrites` rule (`internal/lintrules`, run by `make
vet`). No rule sees a node of the input changed in place, which the editor's copy is there to make
needless; a verified run catches one.

1. **Implement `passes.Pass`** in a file of its own under `passes/`, shaped as `Validator` and
   `ValidateName` are in `passes/validate.go`: an exported type, and a constant holding its stable
   `Name()`, unique among the engine's passes. A pass whose rules fall into families keeps each
   family in a `<name>_<family>.go` beside that file, as `validate` does, and a new rule joins the
   family it belongs to or starts one. `Run` never mutates its input, never panics, returns its input
   when it only analyses, reports through its diagnostics alone, and is idempotent: over the
   document a run of it returned, which carries that run's findings, it returns an equal one,
   `Document.Diagnostics` aside. It asks its context as it goes, as `validate` does in its walk and
   between its rule families, and stops soon once it is done: the engine then fails the run, reading
   nothing it returned. `ir.ForEachOperation` walks the operations and `ir.ForEachGroup` the groups,
   and the package's `diag` helper in `passes/diag.go` builds a diagnostic on a node. Each of `ir`'s
   walks stops at a bound, of depth, of values a visitor is shown or of steps, and returns whether it
   did: a function calling one reports the stop, or names the report that covers it, in
   `boundedWalkCallers` of `internal/archtest/walkcallers_test.go`, whose
   `TestWalks_EveryCallerAnswersForAStop` fails on a caller the table does not list. Each function
   the pass hands `ir`'s walks, and each method a walk calls on a visitor it is handed, `Visit` and,
   for a `CycleVisitor`, `Cycle`, is a call from `ir` into `passes`, which `unimportedCallBaseline` in
   `internal/archtest/callshape_test.go` counts as a traversal callback: raise each count
   `TestCallShape_HeldToTheBaseline` reports over its baseline.
   A code names the defect, as `passes/doc.go` says: `pass/<defect>` for a finding the pass owns,
   `ir/<defect>` for a structural one `irverify` reports too. A transform returns what `Finish`
   returns, its own findings appended.
   *Fails if missed:* the build, once step 3 lists the pass, for a method `passes.Pass` requires, and
   `make vet` for a registry or a slice of the service tree built, or written into, other than
   through an `ir.Editor`. It refuses an element's address, and a generic instantiated with a
   service, group or operation or a slice of one, even to read it, since it cannot see a write
   through either: read the tree by value or by index.
   A run fails with an error wrapping `passes.ErrContract` for a pass that panics, returns no document
   or another IR version, moves a source or puts findings on the document, and under
   `morphic compile --verify` for one that changes its input or returns a document that breaks
   `irverify`'s invariants. `TestHarness_InRepoCorpus` runs each default pass that way; run yours
   that way before relying on it. Nothing fails for a rule in another family's file, or for a pass
   that never asks its context, which a cancel then waits for.
2. **Test it** beside it in `passes/`, table-driven, against documents built in the test: a file's
   cases in the `_test.go` named after it, and a scenario that several files decide in one named for
   the scenario, as `validate_propids_test.go` is. `passes/validate_test.go` has builders (`validDoc`,
   `docWithOperation`) and readers (`codes`, `countCode`) to reuse. A rule family added to
   `Validate` also takes a row of `twoFindings` in `passes/validate_determinism_test.go`: a document
   drawing two of its findings at two nodes, in the order they must come out, which the test reads
   through `validated` 128 times, so a map ranged unsorted shows as one document reported two ways.
   *Fails if missed:* `make coverage`, and `TestValidate_EveryFamilyDrawsTwoFindingsInOneOrder`
   for the row. Nothing fails for a case in another file's `_test.go`.
3. **Add it to the default list**, `engine.Passes` in `engine/passes.go`, after any pass whose
   output it acts on and before `validate`, which stays last. No test restates the list:
   `TestPasses_ValidateRunsLast` holds `validate` to the end, `engine.New` refuses a name two passes
   share, and `TestRun_UnknownPassIsMisuse` in `cmd/morphic` reads the names a refusal lists from
   the list itself. Nothing fails if the pass never joins the list, where it simply never runs. An
   embedder runs a pass of its own without editing the list, through `engine.WithPasses`.
   Once in the list, the pass runs on every corpus spec `TestHarness_InRepoCorpus` sweeps: an error
   it reports there fails the sweep, as it fails `morphic compile`, and the idempotence oracle runs
   it again over what that run returned, failing a transform whose second run changes the document,
   and over what the whole list returned, failing one placed before a pass whose output it acts on.
   An OpenAPI 3 fixture added anywhere under `testdata/` is also read by the validation oracle:
   run `go test ./compilers/openapi/internal/canary -run TestValidationOracle_AgreesWithTheLibrary -update`
   when a new fixture adds a library disagreement.
   A default pass runs on every CLI test's spec. One that reports on the shared specs in
   `internal/testspec` breaks the `cmd/morphic` tests that expect a clean run, such as
   `TestRun_ValidateExitCodes/clean_spec`, so keep those specs clean of what it reports.
4. **Settings**, if the pass takes any, are a typed field on `engine.RunOptions` and a flag of the
   pass's own in `cmd/morphic`, both added with the pass (architecture.md §2.2).
5. **Record it** in `architecture.md` §2.2 under "Built, and in the default list", moving it from
   "Designed, not yet built" where it is listed there, and in the two other places that name the
   built passes: the README's Passes bullet and `docs/emitters/README.md`. No test reads any of
   them.
6. **Run the gate:** `make gate`.

## Add a compiler

A compiler lowers one source format into an IR document ([`architecture.md`](docs/architecture.md)
§2.1). `compilers.Compiler`'s doc comments are its contract; read them before writing any of it.

1. **Create the package** `compilers/<format>`, with a `doc.go`, a `Compiler` implementing every
   method of `compilers.Compiler`, and the `Options` type its `FormatOptions` holds. Before writing
   a YAML reader, a version sniff or a test of document identity of its own, read what
   [`architecture.md`](docs/architecture.md) §2.1 says stays in the OpenAPI compiler, and why.
   *Fails if missed:* `TestPackages_KeepTheirCommentInDocGo` for a package with no `doc.go`, and the
   build, once step 4 registers the compiler, for a missing method.
2. **Rule its imports.** Add `compilers/<format>` to the `rules` map in
   `internal/archtest/arch_test.go`, allowing what it imports and nothing more: `ir`, `compilers`
   and `compilers/compilerkit` by exact path, its own internal tree once it has one, and its format
   libraries, with `panicguard` for a package that runs one of them behind `panicguard.Catch`, the one
   way to recover a panic outside a test. Give each package under its `internal/` an entry of its
   own. Run `gofmt -w` on the file afterwards: a longer key realigns its neighbours. A package of
   the OpenAPI compiler also needs a row in `layers` (`internal/archtest/layers_test.go`), in the
   layer its imports and its role say, which `architecture.md` §3 describes.
   *Fails if missed:* `TestImportGraph_EveryPackageIsRuledOrExempt`, which requires every package
   under `compilers/` to carry an entry of its own and names the one that does not, and
   `TestImportGraph_LayeringHolds` for an import an entry does not allow, whose message says when
   the package is audited under an ancestor's entry for want of its own, and for an entry no
   production file the rule audits imports. For a package of the OpenAPI compiler,
   `TestLayers_EveryCompilerPackageHasOne` fails for one with no row in `layers`, and
   `TestLayers_NoPackageImportsAboveItsLayer` for an import of a layer above its own.
3. **Mint IDs and names through the framework.** Intern types through `compilerkit.TypeInterner`, derive IDs
   and canonical names with `compilers/compilerkit`, declare in `Document.IDSpaces` every namespace an
   ID lives in, source-addressed as well as minted (`docs/ir/identity.md`), and stamp
   `ir.IRVersion`. Once the last lowering returns, take the registry from `compilerkit.TypeInterner.Finish` and
   report the diagnostics it returns beside it, as the OpenAPI compiler's `run` does. They carry a
   `compile/alias-base-rewritten` error for each alias a fixup changed, itself or the node its
   `Base` names, in what a reader of the alias chain takes from it, and a
   `compile/registry-refused` error for each entry the registry refused. Take
   the `*compilerkit.TypeInterner` as a parameter, as `run` does, so a test can drive the refusal no source
   provokes. Name each source in `Document.Sources` with the format it was recognized as and
   `ir.SourceHash` of its bytes, in `SourceTable`'s order, and after them each document a reference
   read through `compilers.Options.Reader`.
   *Fails if missed:* the `namingfields`, `idderivations` and `registrywrites` rules in
   `internal/lintrules` (`make vet`) for the framework; `irverify`, in step 5's tests, for the
   namespaces, the version, the services and a malformed source table, with `irtest.UsedIDSpaces`
   holding `IDSpaces` to what the output uses; and `compilers.Detection.Compile`, which every engine
   run compiles through, for a source table that does not describe the inputs. The refusals cannot
   be dropped apart from what settling reports, since `Finish` returns the two as one list.
4. **Register it** in `engine.Compilers` (`engine/engine.go`), the one place built-in compilers are
   listed, and add the package to the `engine` entry of the `rules` map. The registry, which does
   not import the compiler, then calls its methods: add those calls to `unimportedCallBaseline` in
   `internal/archtest/callshape_test.go`, beside `compilers/openapi`'s, as the designed seam they
   are. A registered compiler is also held to its column of
   [`ir-spec-matrix.md`](docs/ir-spec-matrix.md): end the format's column header with its
   registered name in code, and write `testdata/conformance/<format>/matrix.md`, one entry for each
   row the column marks expressible, as `testdata/conformance/openapi/matrix.md` does.
   *Fails if missed:* `TestConformance_EveryRegisteredFormatIsHeldToItsColumn` for the column and
   the document, `TestImportGraph_LayeringHolds/engine` for the allowlist, and
   `TestCallShape_HeldToTheBaseline` for the registry's calls. Nothing fails here if the compiler
   is never registered, though step 5's `TestHarness_InRepoCorpus` does once its fixtures are
   under `testdata/`, so add an engine test that compiles a document of the format.
5. **Test it** with golden snapshots through `ir/irtest` and `irverify` over its output. Put its
   corpus under the repository's `testdata/` (the conformance corpus is
   `testdata/conformance/<format>/`): the harness sweeps every spec there through whichever
   registered compiler takes it, with every oracle, so registering the compiler in step 4 is all
   it takes to be swept. Order-invariance permutes YAML and JSON mappings, so a source that is
   neither is not permuted; write that check yourself. A goroutine needs `internal/leakcheck` in
   the package's `TestMain`.
   `morphic compile --verify <spec>` holds your compiler's document, and every pass's, to the same
   invariants while you write it. A compiler composing hints also writes a spec holding one position
   for each way it composes one, as `testdata/golden/openapi/hint_positions.yaml` does, and adds its
   hints to what `TestIRVersion_PinsTheNames` lists, since a hint it moves renames what an emitter
   renders ([ir-version](docs/ir/ir-version.md)); nothing fails if that is missed.
   *Fails if missed:* `TestHarness_InRepoCorpus`, which sweeps the corpus and requires every
   fixture in it to be listed, so one that no registered compiler recognizes fails there instead of
   dropping out of the sweep, and `TestGoroutineLeak_EveryGoStatementHasALeakCheck`.
6. **Write its lowering specification** at `docs/compilers/<format>.md`, and link it from
   `docs/compilers/planned-lowerings.md`: move the format's list there into the new document, or add
   a row for a format that page does not list. The `TestLoweringSpec` tests read
   `docs/compilers/openapi.md` alone, so give the new specification tests of its own, reading it
   through `internal/specdoc` and `internal/repodoc` as they do. Nothing fails if this step is missed.
7. **Run the gate:** `make gate`.

## Merge a dependency update

Dependabot opens the pull requests [`.github/dependabot.yml`](.github/dependabot.yml) asks for each
week: the Go modules' minor and patch updates together, the parser library and any major update
each on its own, and the workflow's actions together. It proposes direct modules only, so an
indirect one moves only when a direct module requires it. Every proposal waits a week after its
release. A security update opens when an advisory names a module in `go.mod`, direct or indirect,
and does not wait. Nothing proposes a Go or golangci-lint release: the `Makefile` comment above
`GO_VERSION` says what moves with them, by hand.

1. **Re-read [`docs/parser-library.md`](docs/parser-library.md)** when the update is to the parser
   library, following its steps to bump the library, and push the result onto Dependabot's branch.
   *Fails if missed:* `TestRecord_EntriesAreVerifiedAtTheLinkedVersion`, for each entry verified at
   the previous version.
2. **Finish the toolchain move** when an update raises the `go` directive, which `go get` does for a
   module that needs a newer Go: the pins the `Makefile` lists above `GO_VERSION` move on the same
   branch. Nothing is sure to fail if this step is missed; an old pin fails the gate only when it
   cannot read the new toolchain.
3. **Set a call-shape count the update moves.** A release of `golang.org/x/tools`, or of Go, can
   change the wrappers and analyses `internal/archtest` builds its call graph from, and so a count
   of `unimportedCallBaseline` with no change to the module's code. Read the calls the failure lists for
   each pair it names, set the count on the same branch, and say why in the commit.
   *Fails if missed:* `TestCallShape_HeldToTheBaseline`.
4. **Rewrite the path fold's records on macOS** when an update moves `golang.org/x/text`, or Go
   moves Unicode, and the tables change: run `go test ./pathfold -update` with `$TMPDIR` on a
   case-insensitive APFS volume, since the sweeps write their files under `t.TempDir()` and refuse a
   volume where `Probe` and `PROBE`, or a composed and a decomposed `é`, make two files. It needs a
   macOS whose APFS assigns the characters the build's tables do: the character sweep writes every
   assigned character outside private use but `/` and NUL, APFS refuses one it does not know
   (`EILSEQ`), and the sweep takes no refusal, so `-update` fails until the two agree; where APFS
   knows characters the tables leave unassigned, it is the check of the code points APFS refused
   that fails it. The run takes about two minutes. Push the updated records onto the update's
   branch.
   *Fails if missed:* `TestFold_JoinsWhatAPFSJoins` and `TestFold_EveryCharacterEqualsItsGolden`.
5. **Keep what you push.** Pushing to a Dependabot branch stops Dependabot rebasing it, so bring
   `main` in by merging it, as on any branch. `@dependabot recreate` overwrites what was pushed.
   Nothing checks this.
6. **Set the squash subject when merging.** A Dependabot pull request has one commit, and this
   repository squashes a one-commit pull request under that commit's subject rather than the pull
   request's title, so retitling the pull request changes nothing. A subject naming one module
   often passes the 72-character cap once the number is appended; shorten it in the merge dialog,
   or with `gh pr merge <n> --squash --subject "build: bump <module> to <version>"`. Nothing checks
   this.
