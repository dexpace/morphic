# Mutation testing

Inject a defect in a throwaway worktree, run the real test command there, and read its output
yourself. These rules are the ways that reading still lies; where a mutant runs, and how its tree is
restored and removed, is `references/plant-worktrees.md`.

## Check the tree holds one mutant before reading its result
`one-mutant-per-run`

- **Rule.** Before reading a mutant's result, check that the tree holds that mutant and nothing
  else: `git -C <dir> status --short` names only its file, and `git -C <dir> diff HEAD` shows its
  one change to a tracked file, since `git diff` alone hides a staged or untracked mutant. A loop
  injecting several mutants runs the check every round and reads no result past a failed one. A
  mutant removing a call removes the call: one discarding its result or error still runs it.
- **Why.** A mutation loop restored from a path it never wrote, so six mutants stacked, each reading
  as a kill, and every result after the first was void (#1153). A mutant ignoring a call's error
  left the call running, and read as a hole in a PR's central claim (#1233).

## Read a kill in the output, never in the exit status
`read-the-kill-in-the-output`

- **Rule.** A mutant is killed only where the output names a failing test (`--- FAIL: <test>`, or
  unittest's `FAIL:` or `ERROR:`) and the mutant compiled. A `[build failed]` or `[setup failed]`
  line, a `# <package>` header, a package `FAIL` with no failing test above it (an `os.Exit`, a
  `-timeout`), `[no tests to run]`, `Ran 0 tests`, an `ERROR` naming
  `unittest.loader._FailedTest`, a module that did not load, and what
  `references/mutation.md#run-a-limit-or-a-stray-panic-ended` names are no result. Adjust a mutant
  until it compiles (`_ = x`). A test binary's flag, such as `-update`, follows the package, or `go`
  ends its own flags there and tests `.`.
- **Why.** Unused variables and imports turned mutants into build failures read as "not caught"
  (#321, #322) and as "killed" with no failure listed (#1100); `-update` before the package failed
  setup (#1555).

## A run a limit or a stray panic ended is read by what it printed
`run-a-limit-or-a-stray-panic-ended`

- **Rule.** A run that exits 124, 137 or 143, the codes `timeout`, a `KILL` and a `TERM` give, or
  prints fewer package lines than its packages, is no result: an outer limit ended it before any
  `FAIL`. A memory limit on a `go test` run's scope kills its test binary, and `go` exits 143, not
  137. A panic with no `--- FAIL` above it is read by
  `references/mutation.md#a-stray-panic-kills-through-the-plant`.
- **Why.** A `timeout 5 go test` on a hanging test exited 124 with no `FAIL` (#1585), and `go test`
  in a `systemd-run` scope capped at 200 MB exited 143, printing nothing, where its test binary run
  alone exited 137 (#2472).
- **Probe.** `timeout 5 go test -count=1 ./<hanging package>; echo $?` prints 124 and no `FAIL`
  (on macOS, `gtimeout` from `coreutils`).

## A panic no failing test precedes is a kill only through the plant
`a-stray-panic-kills-through-the-plant`

- **Rule.** A panic with no `--- FAIL` above it, as one off the test goroutine prints, bar
  `-timeout`'s `test timed out`, is a kill only where its stack passes through the plant, reported
  with its test unnamed.
- **Why.** A panic on another goroutine printed a package `FAIL` alone (#1585), and `-timeout`'s
  panic held in its stack a function a plant only slowed (go1.27.3).
- **Probe.** The report quotes the frame of the stack that names the planted function.

## Count a shared-state table row's kill only from the row run alone
`a-kill-in-a-row-run-alone`

- **Rule.** Where a table's rows share state, run each row a mutant fails on its own before counting
  it, as `go test -v -run '^<Test>$/^<row>$'` with the row spelt as `-v` prints it, its
  regular-expression characters escaped and a quote written `'\''`, and see one `=== RUN` line name
  it: a row failing only after another left state behind is fallout, not a kill. The shared state
  is reported too (`references/effective-tests.md#row-owns-its-state`).
- **Why.** A mutant at `cmd/morphic/dashes.go:93` failed four rows of
  `TestRun_SingleDashLongFlagsAreRefused`, and two passed alone, failing only on a file the first
  row left (#1538, #1516 at 9aa24431). A pattern in double quotes expanded a row's `$ref` to nothing
  and ran no test (#1532).
- **Probe.** Each row counted as a kill shows its `=== RUN` line from a run alone under the mutant.

## A mutant run owns its cache and stops before the disk fills
`mutant-run-owns-its-cache`

- **Rule.** Point each mutant worker at a copy and a `GOCACHE` of its own
  (`references/plant-worktrees.md#one-copy-per-concurrent-plant`), the cache cleaned past a size,
  pass `-vet=off` to its `go test`, and check free disk before each result inside the mutating
  loop, stopping under a floor. A mutant in a package others import rebuilds everything above it,
  and a full or shared cache turns results into `[build failed]`.
- **Why.** 57 mutants grew a cache to 30 GB, leaving 250 MiB free (#1229), and 16 of 20 mutants
  read as build failures while other work cleared the shared cache (#1333).
- **Probe.** `df -h` and `du -sh "$GOCACHE"` before and after a batch.

## A kill counts only from a test that reaches the mutant
`kill-reaches-the-mutant`

- **Rule.** A mutant reported killed by a test that cannot reach the injected line is no result
  until it reproduces, on a machine with free disk, by a test that does.
- **Why.** A mutant in `readStability` was reported killed by a test reading no stability while the
  disk sat near full; rerun with the disk free, a stability test killed it (#1229).
- **Probe.** Rerun the killing test alone on the mutant and on the clean tree: it fails on the
  first and passes on the second.

## Run a mutated Python file without its cached bytecode
`python-mutant-without-bytecode`

- **Rule.** Run the tests of a mutated Python file with `python3.14 -B`, from a copy holding no
  `__pycache__`, beside the unmutated copy's run (`references/mutation.md#mutation-controls`).
  CPython keeps a cached `.pyc` while the source's recorded size and modification second match, so
  a mutant the size of the last one, written within that second, is never read, and the run reports
  the last mutant's result.
- **Why.** In a review of #1522, a mutant that `skills_lint.py`'s tests kill read as surviving
  until it ran again with `-B`, which writes no `.pyc` for the next mutant (#1522 at 29372a248).
- **Probe.** In an empty directory, write `X = 1`, then `X = 2`, to module `m` within one second,
  running `python3.14 -c 'import m; print(m.X)'` after each: without `-B` both print 1, and so does
  `-B` while the first run's `__pycache__` remains.

## Mutate where only the callers a check leaves out reach
`mutate-past-the-included-callers`

- **Rule.** To test what a check leaves out, such as a list claimed to hold every package whose
  code runs concurrently, inject a mutant on a branch only the excluded callers take, found by
  `references/mutation.md#find-what-only-excluded-callers-reach`: the included set's run stays
  green while the excluded set's reports the mutant. A mutant at a function's entry measures
  its busiest caller, and is the control, not the evidence; a helper's other callers take
  `references/mutation.md#inject-a-bypass-in-each-caller`.
- **Why.** An increment at `passes.validate`'s entry drew 291 race reports through the engine's
  listed tests, while the same increment on branches only `passes`'s and `irverify`'s own tests take
  drew none from the listed packages and 14 from those two (#1380).
- **Probe.** The included set's run exits 0, and the excluded set's reports the mutant.

## Inject a bypass in each caller of a helper a test holds
`inject-a-bypass-in-each-caller`

- **Rule.** For a test holding a property of a helper several callers share, list the callers
  (`git grep -nF '<helper>(' -- <package>`), and in each the test does not run through, inject a
  bypass doing the helper's work without the property. A test fails for each, or that caller's
  property is unheld; a mutant inside the helper holds only the callers the test runs through.
- **Why.** A test held `forEachPayload`'s sorted range over `doc.Messages` through
  `checkPayloadRequired` alone: `checkEncodingKeys` ranging the map itself passed every test in
  `passes` and `engine`, while 20 runs gave its diagnostics 5 orders (#1644).
- **Probe.** Each bypass beside the suite's result, and a run showing the bypass reaches the
  output, as the 20 runs did.

## Find what only the excluded callers reach from a coverage profile
`find-what-only-excluded-callers-reach`

- **Rule.** For `references/mutation.md#mutate-past-the-included-callers`, profile the included set's
  run over the packages it mutates and list the blocks it leaves uncovered, as
  `.claude/skills/morphic-reviewing-prs/references/testing.md#guard-only-unit-tests-reach` does
  for the end-to-end suite. As each package's own tests cover all of it, each is one only the
  excluded callers reach. A candidate is no result until its mutant is measured both ways.
- **Why.** On a change excluding tests from the race run, a listed statement's mutant drew race
  reports in every run of the excluded test alone and none under the exclusion, and another's drew
  none either way (#1311, #1551).
- **Probe.** Each candidate's mutant, run with the excluded test alone and with the included set,
  each at `references/mutation.md#kill-rate-for-a-scheduled-detector`'s count.

## A mutant a run's schedule decides needs a measured kill rate
`kill-rate-for-a-scheduled-detector`

- **Rule.** The race detector reports a race only when no synchronization in that run orders the two
  accesses, so one run is no result, and reports the same race once per process, so each run is its
  own `go test -count=1`. Run it at least 10 times in the scope
  `references/toolchain.md#race-rate-in-the-claims-scope` names, reporting the rate. A mutant caught
  in fewer than every run moves to a path more tests take, or its rate is the result.
- **Why.** A race injected in `passes`'s `checkPropertyIDRefs` was reported in 3 of 14 runs, one on
  a path many `passes` tests take in 5 of 5, so one run could read either way (#1438).
- **Probe.** `for i in $(seq 10); do go test -race -count=1 ./<pkg> 2>&1 | grep -c 'WARNING: DATA RACE'; done`,
  counting runs above 0.

## Rebuild a mutant set nobody kept, rather than carrying its result over
`rebuild-lost-mutants`

- **Rule.** Where a PR body cites mutants only by count and class, and the script that made them is
  gone, rebuild a set from the conditions the change adds when a merge or a review asks for them
  again, and run it once before merge, even after a merge that touched only comments: a count
  carries nothing over.
- **Why.** A body cited 70 mutants by class and the repository held none; a set rebuilt from the diff
  found a check no test held, which none of them had broken (#1191, #1216).
- **Probe.** Run
  `git grep -lF '<condition the change adds>' <head> -- '*.py' '*.sh' '*.txt' ':!<file the condition is in>'`
  to show whether a set survives; the report lists each condition the diff adds beside its mutant.

## Rerun only the mutants a merge or commit can have changed
`mutation-result-outlives-unchanged-files`

- **Rule.** A mutant at hand keeps its result across a merge or commit changing neither the file it
  mutates, the test that killed it, the fixtures it reads nor what lies between them. Rerun the
  rest, and name each result's revision in the body. A set nobody kept has no results
  (`references/mutation.md#rebuild-lost-mutants`).
- **Why.** A merge that changed no lowering left 79 mutants at 100 to 170 s each, about 3.5 hours,
  where a diff left 23 (#1191, #1216). A diff of production files alone misses a merge removing the
  test that held a kill.
- **Probe.** For each result carried over,
  `git diff --stat <result's revision> <head> -- <paths>`, over those four, prints nothing, and
  `git ls-files --error-unmatch -- <paths>` exits 0 at the head, lest a path matching nothing pass.

## Mutate through an overlay only where no test reads the source and no coverage instruments it
`overlay-reaches-the-compiler-alone`

- **Rule.** `go test -overlay=<file>`, with `{"Replace": {"<absolute path>": "<mutated copy>"}}`,
  writes no tree, so several mutants run at once beside a control. It reaches the compiler alone,
  bar a package coverage instruments (`references/mutation.md#coverage-reads-the-disk`): a test
  reading sources at run time, as `internal/archtest` and `internal/decls` do, reads the disk and
  passes. Re-inject in a worktree before calling such a survivor untested.
- **Why.** Six at once took 48 to 121 s a mutant on a loaded machine (#1216), and a `//nolint` line
  and a new `TypeKind` each passed through an overlay and failed on disk (#1216).
- **Probe.** Inject `//nolint:errcheck` above `package passes` in `passes/doc.go` through an overlay:
  `TestSuppressions_NoDirectiveRemainsInTheSource` passes, and fails with the same line on disk.

## Read a mutant's result and a change's coverage on disk, never through an overlay
`coverage-reads-the-disk`

- **Rule.** `go test -cover`, `-coverprofile` and `-coverpkg` build each package they instrument
  from the files on disk, whatever `-overlay` replaces: a mutant there never runs, and the profile
  measures the file on disk. Read a mutant's result under coverage, and the coverage of a change,
  in a worktree or an unpacked copy. An uninstrumented package still takes the overlay.
- **Why.** Through overlays, tests passing without coverage failed with it, and a profile named an
  uncovered statement on a comment line the overlay wrote (#2480).
- **Probe.** In a scratch module, each step under a fresh `GOCACHE`
  (`references/mutation.md#coverage-cache-after-an-overlay`), an overlay fixing what a test fails
  on passes it, and fails it with `-cover`, `-coverprofile` or `-coverpkg=./...`; with `-coverpkg`
  naming the test's package alone, an overlay of a package it imports still passes it.

## Read coverage under a cache no overlay coverage run has used
`coverage-cache-after-an-overlay`

- **Rule.** A coverage run under `-overlay` caches the package it built from disk under the
  overlay's content, so a later coverage run with that content on disk reuses the old file's
  build. Read a coverage result, a mutant's or a change's, under a `GOCACHE` no overlay coverage
  run has used, such as `GOCACHE=$(mktemp -d)`.
- **Why.** With a mutant injected by overlay under `-cover`, then copied onto disk, `go test -cover`
  passed it on the same cache and failed it on a fresh one, so the coverage-reads-the-disk Probe,
  run step by step in one cache, read a step backwards (#2543).
- **Probe.** At go1.27.5, in a scratch module: `-cover` under an overlay holding a failing mutant,
  then the mutant copied onto disk and `-count=1 -cover` again, prints `ok` on that cache, `FAIL` on
  a fresh one.

## Mutate, swap or add through an overlay before a copy
`overlay-before-a-copy`

- **Rule.** Where the tree must stay unwritten, inject a defect, swap in an alternative or add a
  scratch test through `go test -overlay` before unpacking a copy, within
  `references/mutation.md#overlay-reaches-the-compiler-alone`'s reach: a `Replace` key naming an
  absent path adds the file. Compare two packages' unexported readers, neither copied, by a
  non-test shim exporting the imported package's (an `export_test.go` builds into its
  package's tests alone) and a scratch internal test in the importer. Where neither package
  imports the other, either can hold the shim.
- **Why.** Every route for an unwritten tree took a copy, so comparing `compilers/compilerkit`'s
  `neutralHint` with `ir`'s `canonicalWordsExactly` meant pasting one into the other's test
  (#2382).
- **Probe.** Overlay an absent `ir` shim and `compilers/compilerkit` internal test:
  `go test -count=1 -overlay=<file> -run '^<Test>$' -v ./compilers/compilerkit` prints `--- PASS`,
  and `git status --porcelain --untracked-files=all` prints nothing.

## Require a clean baseline and a control that must survive
`mutation-controls`

- **Rule.** Run the test command on the clean worktree first: it passes and runs a test. Run it
  bare, since a pipe or `;` hands back another command's status. Include a no-op control (a
  changed comment) that must survive. Keep probe programs outside the module tree.
- **Why.** A quoting slip made `go test` match no packages, so every mutant read as killed, and a
  stray probe `main` package in the worktree kills every mutant through archtest (#591); a run
  piped into `cat` exited 0 past a failing test (#1143).

## A survivor of one package is not yet a gap
`mutation-survivor-scope`

- **Rule.** Before calling a survivor untested, run it over `go test ./...` and ask whether anything
  can observe it. An unobservable mutant is equivalent
  (`references/mutation.md#equivalent-means-every-input`). An arm's removal alone does not make it
  so: inject a changed result too. For a helper in a `_test.go` file,
  `go test` on its directory and on `./internal/archtest` is that run: no other package compiles the
  file, `export_test.go` included, and archtest reads it as text.
- **Why.** Two of three "untested" survivors were killed in another package, and the third was
  equivalent (#825). The rule asked for a module run per survivor where
  `go test ./internal/archtest` settled three (#1233), yet a `t.Helper()` deleted in
  `passes/validate_payloads_test.go` passes `go test ./passes` and fails archtest. Two arms recorded
  equivalent by removal alone had results a row saw (#1233).

## Show a mutant takes effect before reading its survival
`a-survivor-needs-a-mutant-that-takes-effect`

- **Rule.** Before reading a survivor as untested or equivalent, show the mutant changes what it
  aims at: under the same condition, inject a failure any test reaching it must show, such as
  `panic("reached")` or a `raise`, and watch a test fail of it. A mutant that never fires is no
  mutant, and its survival says nothing.
- **Why.** A mutant meant to break a parameter's content in `ownerOf` tested `kinds[i-1]`, where the
  parameter sat at `kinds[i-2]`: it survived, and so did the same condition with a panic (#1538,
  #1518 at beb3aa08).
- **Probe.** Each survivor the report lists names the injected failure that fired at its condition.

## Equivalence is a claim about every input
`equivalent-means-every-input`

- **Rule.** Record a survivor as equivalent only with the reason no input can observe it. A green
  suite answers for the inputs it holds, so first compile inputs across the construct's domain, in
  both orders where order could matter, and diff a build holding the mutant against a clean one. A
  mutant moving only a cost is judged by `references/mutation.md#cost-move-by-a-measure`.
- **Why.** A guard's removal passed `go test ./...` and was recorded as equivalent, while
  `{allOf: [{format: int32}, {type: integer}]}` then lowered to `any` and the swapped order to
  `integer` (#1254, #1269). Another's changed no output and made validation quadratic (#2384).
- **Probe.** Each equivalent the report lists states its reason, and names the inputs swept beside
  the diff that came back empty.

## Read a cost-only mutant by a measure at two input sizes
`cost-move-by-a-measure`

- **Rule.** Measure a mutant changing no answer by statements run, summing each block's count
  times its statements under `-covermode=count` with the plant on disk
  (`references/mutation.md#coverage-reads-the-disk`), by `testing.AllocsPerRun`, or by bytes
  allocated, at two input sizes grown by
  `.claude/skills/morphic-measuring-performance/references/finding-cost.md#grow-each-dimension-alone`.
  A move no measure sees, or one constant across both sizes and under 1% of the measure's total,
  leaves it equivalent, its reason naming the measure and the move, unless a cost test already
  holds it
  (`.claude/skills/morphic-reviewing-prs/references/testing.md#guard-only-a-cost-test-notices`).
  Any other move, as one growing with the input, makes it observed.
- **Why.** Three review rounds of #2559 each settled a cost-only equivalent by hand, among them
  `Holds`' two checks reordered, 93,233 statements against 93,179 and 93,201 against 93,206 on two
  inputs (#2595).
- **Probe.** Each cost-only equivalent the report lists names its measure, the two sizes and the
  move.

## A kill by panic hides whether the pinning test pins
`mutation-crash-kill`

- **Rule.** When a mutant drops part of a key or identity, keep the data the reporting code reads
  and change only what is looked up. Then run the test written for that property alone.
- **Why.** A nil field panicked the binary, so the test written for exactly that property never
  reported (#737). A kill can also come from parallel subtests sharing a fixture slice rather than
  from the guard (#805).
- **Probe.** Read which test failed and why, not only that the run failed.

## Mutate each arm, each overwrite and each early return
`mutation-per-arm`

- **Rule.** For a disjunction, mutate each arm on its own. For a loop that folds a flag over
  siblings, inject an overwrite (`x = f()`) and an early return, and order the fixture with the
  flagged sibling first and a clean one after it, at every level the loop runs.
- **Why.** The arm where normalisation differed had no test (#731). Four OR-accumulator mutants
  survived 100% coverage because every fixture had one sibling (#814).

## Stop mutating a check once each form, route and limit holds
`mutants-stop-at-a-covered-grid`

- **Rule.** Mutants across a check's forms, routes and limits may stop once every form and route
  has a mutant a test holds, each form only one branch reads has its own, and each limit stated in
  its comments or PR has a mutant widening the check past it, one per member the limit names
  (`references/claims.md#comment-claims-held-by-test`). A cell past that is reported unmutated with
  its reason, not ranked.
- **Why.** A fixture of 109 injected lines left its reviews no rule for enough, so one spent a pass
  on mutants its author called possibly contrived, while a commit titled for what its check cannot
  see held only some of its stated limits (#1447, #1563, #1593).
- **Probe.** The report lists each form, route and limit beside the mutant holding it, and each
  unmutated cell beside its reason.

## A guard moved to N callers needs N tests
`split-guard-per-site`

- **Rule.** When a refactor moves a check from a choke point to its callers, keep a choke point, or
  drop the check at each caller in turn and add a test wherever that mutant survives. An effect
  turned into a return value is the same move
  (`.claude/skills/morphic-openapi-compiler/references/lossless-and-diagnostics.md#every-return-path-delivers-diagnostics`).
- **Why.** Two of six copied `ok` checks survived every test; the shared guard had been tested
  through one site (#1088, #1140).

## Mutate the library through -modfile to prove a canary
`library-mutants-modfile`

- **Rule.** To prove a test fails when the library changes, copy the module, write an alternate
  go.mod that replaces the library with the copy, and run `go test -modfile=<alt.mod>`; the
  repository's go.mod is never touched. Run the same library mutant against `main`'s test too: a
  test that already failed there proves nothing new.
- **Why.** On #942, `main`'s scan test already failed under the decode mutants; only a
  resolver-only mutant separated old from new. Tests that load sources through `go/packages` read
  the module cache and ignore `-modfile`.

## Mutate each table entry before tidying shared fixtures
`table-entry-before-tidying`

- **Rule.** Before cleaning up fixtures that a classification table (an ID class, a field kind)
  reads, give each entry its own case that injects a misclassification, and prove each mutant fails
  exactly that case.
- **Why.** An entry can be guarded only by accident: an unrelated fixture that happened to fail.
  Tidying the fixture removes the guard without any test noticing (#544).

## Inject a mismatched pair where one value widens to a set
`mismatched-pair-after-widening`

- **Rule.** When a change widens one value to a set, such as a parameter to the parameters, list
  the checks that read the old value, inject an input where they now read different members, and run
  it on `main` and the head: two checks that compared one value need no longer agree.
- **Why.** #1199 widened an archtest check from a helper's first parameter to all of them, and
  `a.Helper(); t.Fatal(1)` passed on the head where `main` reported it, while all 75 mutants, each a
  matched pair, failed (#1199).
- **Probe.** The mismatched input's result on both builds, side by side.
