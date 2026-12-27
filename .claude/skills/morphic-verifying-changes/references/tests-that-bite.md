# Tests that bite

A test proves nothing until the defect it names has been planted and it went red. Coverage reached
is not behaviour held.

## Show every guard and branch is load-bearing by breaking it
`every-guard-has-a-reddening-test`

- **Rule.** For each guard, skip, decoder check, refusal path or edge branch a change adds, moves or
  keeps, break it (`cond || true` for a guard with no else, a looser condition, an early return) and
  require a test in the owning package to redden. Coverage proves reachability, not holding, and
  cannot see an untaken guard. A guard pinned in one check does not pin its siblings. If no fixture
  can reach a guard, as
  `.claude/skills/morphic-reviewing-prs/references/testing.md#guard-only-unit-tests-reach` finds,
  say so beside it.
- **Why.** The ir package read 100% while `omitempty` on `Required` passed and a decoder guard
  loosened to `len(data) == 4` passed; no test took a `CutLast` guard's false side; a pure filter
  survived "always true" (#92, #264, #524, #566).
- **Probe.** Before a refactor moves code, plant a mutation per edge branch, and again after.

## Prove a test duplicates another with the narrowest plant it holds
`narrow-plant-for-duplication`

- **Rule.** Probe a claim a test duplicates another with the narrowest defect the test claims to
  hold (one comparison, one side of one guard, one dropped tie-break): the test duplicates another
  only when another test reddens under that same narrow plant. A broad plant breaking a whole
  mechanism reddens every test touching it and serves only the opposite claim, that a test reaches
  the mechanism at all.
- **Why.** At #2354's `cf8eb74e0`, making `compareWrittenTargets` always return `-1` failed seven
  tests in `compilers/openapi/internal/merge`, making `TestFold_IdenticalNodesAreOneType` look a
  duplicate of five other `TestFold_*` tests; dropping only its ID tie-break failed two and left
  those five green (#2430).
- **Probe.** Run the narrow plant and list its failing tests
  (`go test -count=1 -overlay=<narrow> ./<package> | grep -a -- '--- FAIL'`): another test appears
  beside the one called redundant.

## Include the inputs a plausible wrong implementation mishandles
`inputs-at-the-edges-the-code-transforms`

- **Rule.** A table, property or fuzz test holds inputs at the representation's edges and in the
  classes a naive version gets wrong: characters needing escape, numbers `float64` or `int` cannot
  hold, non-UTF-8 bytes, wrong-case or substring matches, partial overlaps, both edges of each range
  and the values just past them, one name in both syntactic positions, inputs a wrong collation
  sorts differently, the exact shape from the issue, and the seed that broke the property. Where two
  readers must agree, diff them over a generated space.
- **Why.** Removing escaping, bounding `IsIndex` by `Atoi`, widening an acceptor or intersecting to
  one side all left suites green, because no row sat where the implementations diverge (#801, #834).
- **Probe.** Swap in the naive version (substring match, `strconv.Atoi`, return one input) and add
  edge rows until it reddens.

## Test a cut at every alignment
`cut-every-alignment`

- **Rule.** For code that cuts on a boundary, put the bound at each byte of a multi-byte rune (pad
  0–3 bytes before a 4-byte rune), and add a run of continuation bytes for the start-of-text guard.
- **Why.** Four green tests put the bound one byte into a rune, so `for` → `if` and a dropped
  `n > 0` both survived (#1130).
- **Probe.** As on the cut in `panicguard/text.go`: plant `for` → `if` in the rune-boundary loop, then
  drop its `n > 0`; each must redden a case.

## Give every member of a family its own reddening case
`one-reddening-case-per-member`

- **Rule.** When code handles a family (routes sharing a loop, kinds through one dispatch arm, rows
  of a table, call sites of a helper, conditions of a predicate, exemptions of a check), each member
  needs a case that fails when that member alone is mutated (and before tidying shared fixtures,
  take `references/mutation.md#table-entry-before-tidying`). Coverage from a shared fixture or the
  real tree is not enough.
- **Why.** Webhook callbacks, object kinds through a generic arm and ID classification rows all
  passed when removed, because one member of each family was tested (#567, #834).
- **Probe.** List the members by grep, mutate each alone (skip the route, drop the clause, pass no
  argument at that site) and run the package's own tests.

## Build a negative fixture that only the guard decides
`negative-fixture-isolates-the-guard`

- **Rule.** A guard's case needs an input the code would mishandle without it: a typed nil, not an
  untyped one; a callee that does not tolerate the input; a document truly over budget; an outcome
  that differs between the buggy and the fixed code. A case both readings answer alike guards
  nothing.
- **Why.** A nil-guard test planted an untyped nil that failed a type assertion first, and a budget
  test's fixture fit the remaining budget, so deleting either guard left the suite green (#360,
  #567).
- **Probe.** Delete the guard; if the case stays green, find why the input never needed it (tolerant
  callee, earlier failure, fits the budget) and redesign it.

## Revert the fix; a committed fixture must redden
`fix-must-move-a-golden`

- **Rule.** A fix whose regeneration changes no golden, or whose revert leaves every oracle green,
  shows the corpus lacks the shape it changes. Add a committed fixture with that exact shape, one
  where old and new behaviour disagree, and confirm the revert reddens it.
- **Why.** Defects in encoded fragments, constraints beside verbatim unions and outside `$ref`s to
  inline positions survived because no committed spec held the shape (#363, #119).
- **Probe.** Revert the fix's code and keep its tests and fixtures, in a detached worktree of the
  head removed after:
  `git diff <merge-base> HEAD -- ':(exclude)*_test.go' ':(exclude,glob)**/testdata/**' | git apply -R`.
  Run `go test ./...`, which sweeps `testdata/` through the harness; once a fixture reddens, check
  the golden diff is exactly the fix's effect.

## A fix in test code leaves a golden's revert empty
`test-only-fix-reverts-by-hand`

- **Rule.** The revert in `references/tests-that-bite.md#fix-must-move-a-golden` leaves test files
  alone, so for a fix in test code it is empty, which is no pass: undo the fix's hunks by hand, keep
  the assertions, and confirm a test reddens.
- **Why.** Putting an oracle's reader back on `http.DefaultClient` left every test green until a
  test for it was added, with the revert printing nothing (#1235).

## Give competing sources distinct values
`distinct-values-for-competing-sources`

- **Rule.** When the result depends on which of two sources, sides, arms or rules wins, make them
  disagree: set the attribute on both sides with distinct values, set one of a symmetric pair alone,
  set a keyword without its companion, and make two orders contend for one node (for retry I/O and
  library mirrors, take `references/differentials.md#flaky-io` and
  `references/differentials.md#ask-the-library`). With equal or co-set values every reading passes.
- **Why.** Swapped exclusive bounds and a wrong reply channel passed, because fixtures set both
  bounds together and answered on the channel the operation binds (#274, #311).
- **Probe.** Plant the swap (min for max, reply for operation channel, overlay order reversed) and
  require red.

## Check an expected value outside the code before pinning it
`expected-value-is-not-the-bug`

- **Rule.** Take an expected output, count or grammar from a source that cannot drift with the code:
  the specification, the library's behaviour, the raw input, the next stage's parser. Run a "clean"
  fixture under the bounds the code enforces, confirm a "nothing to keep" input has nothing, and
  classify a new oracle's failures against the reference's raw output. An expectation restated from
  the same table agrees with the implementation when both are wrong.
- **Why.** Tests pinned a memory-exhausting fan-out as clean, YAML with an alias above its anchor as
  correct, and the loss of a summary as silence, so each guarded the bug (#99, #243).
- **Probe.** Run each expected-clean fixture under time and memory caps, feed expected output to the
  next parser, and grep the input for what the expected output omits.

## Hash what is derived in a pin, never a list another test grows
`pin-hashes-what-is-derived`

- **Rule.** A pin hashes what is derived (every rune of a range, the classes the tables tell
  apart), never a list another test grows. Where its input can legitimately grow, the failure text
  says what growth means.
- **Why.** On #1219 (`11739f18a`), `describeNames` hashed every `canonicalCases` row into
  `TestIRVersion_PinsTheNames`, so adding a correct conformance row falsely asked for a breaking
  bump (#2287).
- **Probe.** Add a correct row to the other test's list; the pin stays green.

## Check that the assertion itself can fail
`assertion-must-be-able-to-fail`

- **Rule.** An assertion is vacuous when its form cannot fail: a selector matching every map, a
  predicate wrong on zero matches, `Equal` or `NotEqual` between different types, a bound a derived
  set can never exceed, a completeness grid counting deduplicated sets where the fixture builds
  occurrences. Test a checker on its degenerate inputs before trusting it. After retyping a field,
  and after each merge of `main` into that branch, find testify calls whose sides differ in type
  with a `go/packages` scan: grep cannot see types.
- **Why.** testify compares dynamic types: once a field became a `jsontext.Pointer`, `Equal` with a
  string always failed and `NotEqual` always passed. A bare `.Unmodeled` selector admitted any
  carrier (#549, #345).
- **Probe.** Feed each helper its zero-match, all-match and wrong-type inputs; remove one grid cell
  and see completeness report it.

## Pin each bound at the limit and one past it, at every site
`boundary-cases-at-the-boundary`

- **Rule.** A cap, depth bound, budget or threshold needs cases at the limit, one below and one
  above, comparing the whole output and asserting the charged amount where a bound charges. Assert
  that the production constructor wires the constant, and its value as a literal. Plant "lowered by
  one" by `references/tests-that-bite.md#lower-a-bound-where-it-applies`, on the arithmetic rather
  than through a type that clamps it. Name in the PR any constant past test scale.
- **Why.** Off-by-one mutants passed tests placed a level past the bound; ten bound sites survived
  on `main` because their tests used budgets far from the edge; `AtMost(-1)` clamps to zero, so
  planting through it changed nothing (#340, #1140).

## Plant a bound lowered by one where it is applied, never where it is declared
`lower-a-bound-where-it-applies`

- **Rule.** Plant "lowered by one" where the bound is applied, at each site separately, never at its
  declaration: a test sizing its input and its expectation from the constant moves with that plant
  and stays green. A test asserting the bound's value as a literal catches a changed constant, which
  one reading the constant cannot. Where N is slack, plant also at the tightest value that still
  holds and beside each value the holding check reads specially.
- **Why.** `maxViolationLines` lowered where it is declared passed
  `TestRun_VerifyListsAtMostFiftyViolations`, which reads it, and lowered in its `min` failed it
  (#2474). #2559's slack bound of 256 passed at 255 (#2474).
- **Probe.** In `cmd/morphic/exit.go`, `maxViolationLines = 49` passes that test, while #2477
  leaves it reading the constant, and `maxViolationLines-1` in its `min` fails it.

## Test a combiner over three operands in every order and grouping
`combiner-over-three-operands`

- **Rule.** A combiner meant to be commutative or associative (an intersection, meet, join or merge
  of constraints, bounds, value sets or properties) is tested on three distinct operands in all six
  orders and both groupings, `f(f(a, b), c)` and `f(a, f(b, c))`, with each coupled or sticky field
  (a message tied to a pattern, a disagreement that persists) set apart from its partner. A pair,
  or a pool no triple of which splits such a field, passes a combiner whose answer turns on an
  earlier step.
- **Why.** `ir.ConstraintIntersection.Intersect` passed its two-operand tests and disagreed across
  orders and groupings of three where two operands disagreed on `Pattern` and a third carried
  `PatternMessage` (#2354's `98279290`, #2504).
- **Probe.** Drop `disagreeing &^= disagreementBit(ConstraintKeywordPatternMessage)` from
  `ir/constraintintersection.go`: `go test -v -run 'ConstraintIntersection' ./ir` fails only
  `TestConstraintIntersection_PatternMessageDisagreementClearsWhenPatternDisagrees`, holding the
  six orders.

## Raise a time limit's outcome through a seam, not a real timeout
`limit-outcome-through-a-seam`

- **Rule.** A test of what follows a time limit raises the limit's outcome itself, through a seam
  or a patched call, and leaves a real limit to a test asserting only that the limit fired. A real
  limit raced against a child starting passes or fails by the machine's load.
- **Why.** A test giving a stub one second to start, print and sleep passed alone and failed
  seven of eight runs with copies of the suite running beside it (#1210).
- **Probe.** Run the suite in six concurrent copies; each passes.

## Give each table row the state it can change
`row-owns-its-state`

- **Rule.** What a row can change, such as a working directory or a file, is set up in the row, not
  the parent test, so a failure names the row that broke, not every row after it (styleguide rules
  6.6 and 6.15). A review meeting that fallout reports the test, beside counting kills by
  `references/mutation.md#a-kill-in-a-row-run-alone`.
- **Why.** `TestRun_SingleDashLongFlagsAreRefused` shared one `t.TempDir()` across its 21 rows, and
  a plant only its first row reaches failed all 21; with a directory per row, it failed one (#1622,
  #1516 at 698197b8).
- **Probe.** In a sequential table, plant a defect only the first row reaches that changes what the
  Rule names and lets every later row run, then count the failing rows by their indent:
  `go test -count=1 -run '^<Test>$' ./<package> | grep -cE '^ {4}--- FAIL: <Test>/'` prints 1.

## Test a copy, or a read its owner hands out, by writing after taking it
`write-after-the-copy-or-read`

- **Rule.** Test a copy by writing into it (append to a slice, set a map key) and asserting the
  original unchanged, and a read its owner hands out by keeping it across the owner's later writes,
  before and after the first. On a copier that fills a whole struct before refilling its reference
  fields, plant skipping a refill as well as zeroing a field
  (`references/tests-that-bite.md#require-the-copy-before-writing-it`).
- **Why.** `ir/clone.go` prefills with `dst.Set(v)`, so a mutant skipping an empty map left the
  copy sharing the original's past a test asserting the copy's values (#1097); a group read stayed
  stable until its slice was compacted in place, then skipped an element, past a random test
  comparing each read at once (#1145).
- **Probe.** The planted skipped refill reddens the test writing into the copy.

## Require a copy's contents before writing into it
`require-the-copy-before-writing-it`

- **Rule.** A test that writes into a copy or a handed-out read first checks its contents with
  `require`, so a plant zeroing a map or a pointer fails on that check: written into, the zeroed
  field panics, which ends the test binary and leaves every test after it unreported.
- **Why.** A zeroed `Imports` planted in the type table's row copy panicked two tests writing into
  the copies they took, and the lookup tests reported nothing (#2241 at #2305's `22e2dc406`).
- **Probe.** Plant the zeroing on the copier: the run lists a `--- FAIL` for each copy test and no
  `panic:`.

## Run several operations between checks in a random test of deferred work
`random-test-leaves-state-pending`

- **Rule.** Where the code defers work (pending removals, caches, dirty flags), a random or model
  test runs several operations between its oracle's checks and observes some mid-operation: a check
  reading through the path that settles the state settles it every step. Plant a defect that needs
  the pending state, and see the random test alone redden.
- **Why.** The editor's random test compared every read after each edit, so no removal was pending
  when the next update ran, and three planted defects passed it; one to three edits between checks
  killed all three (#1145).
- **Probe.** The plant, run against the random test alone.

## Test an API not built yet against a stub that builds
`test-first-against-a-stand-in`

- **Rule.** Declare the planned signature first, as a stub that builds and returns zero values
  or an error saying it is not built, so the tests' red is `--- FAIL` naming each, not a build
  failure (`references/mutation.md#read-the-kill-in-the-output`). Until its caller lands, it takes
  an `uncalledLibraryRoots` entry (`CONTRIBUTING.md`'s "Code only tests call is test code"). The stub and
  its tests may be one commit that builds and vets with only those tests failing, pushed only with
  the commit filling it, never merged unfilled.
- **Why.** A builder given a plan naming an unbuilt API settled alone where its tests live, what
  they build against and what counts as red (#2364).
- **Probe.** At the stub's commit, `go vet` passes and `go test -run '<tests>'` prints
  `--- FAIL` for each, no `[build failed]`; at the fill's, they pass.
