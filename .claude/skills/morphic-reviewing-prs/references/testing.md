# Testing

The angle that attacks each function the change adds or alters with inputs meant to break it, and
each test with defects it should catch. It loads `morphic-verifying-changes`. A scratch test or a
compiled spec in the worktree is a probe, as is a scratch test an overlay adds where the tree must
stay unwritten
(`.claude/skills/morphic-verifying-changes/references/mutation.md#overlay-before-a-copy`); a
package's suite is CI's (`references/rounds.md#ci-is-the-gate`).

1. Cross each changed function with the input classes it can meet
   (`references/testing.md#function-by-input-class`), a path with each spelling of the working
   directory (`references/testing.md#path-by-working-directory-spelling`), at the edges the code
   transforms
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#inputs-at-the-edges-the-code-transforms`)
   and at each bound
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#boundary-cases-at-the-boundary`).
2. Inject defects past the PR's list (`references/testing.md#mutate-beyond-the-listed-mutants`), by
   `.claude/skills/morphic-verifying-changes/references/mutation.md`: where only the callers a check
   leaves out reach
   (`.claude/skills/morphic-verifying-changes/references/mutation.md#mutate-past-the-included-callers`),
   in each caller of a helper a test holds through others
   (`.claude/skills/morphic-verifying-changes/references/mutation.md#inject-a-bypass-in-each-caller`),
   on a run owning its cache
   (`.claude/skills/morphic-verifying-changes/references/mutation.md#mutant-run-owns-its-cache`),
   each kill read against its mutant
   (`.claude/skills/morphic-verifying-changes/references/mutation.md#kill-reaches-the-mutant`),
   each survivor ranked (`references/testing.md#surviving-mutant-is-a-nit`)
   and a Python mutation run without stale bytecode
   (`.claude/skills/morphic-verifying-changes/references/mutation.md#python-mutant-without-bytecode`).
3. Hold each test the change adds or edits, and each whose claim it widens
   (`references/testing.md#claim-the-change-widens`), to what its name claims
   (`.claude/skills/morphic-verifying-changes/references/assertions-and-reach.md#assertion-targets-what-the-name-names`),
   to the stage it must reach
   (`.claude/skills/morphic-verifying-changes/references/assertions-and-reach.md#fixture-still-reaches-its-stage`)
   and to failing when the code is wrong
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#assertion-must-be-able-to-fail`),
   its expected values taken from a source the code under test reads on no row's path
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#expected-value-is-not-the-bug`),
   an absence read on its field
   (`.claude/skills/morphic-verifying-changes/references/assertions-and-reach.md#absence-on-the-field`),
   a time limit's outcome raised through a seam
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#limit-outcome-through-a-seam`),
   a fixture no platform or runner's privilege can bypass
   (`.claude/skills/morphic-verifying-changes/references/assertions-and-reach.md#environment-independent-tests`)
   and each table row setting up the state it can change
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#row-owns-its-state`).
4. For a check, lint or archtest rule or a gate target the change adds, inject what it must catch and
   what it must pass, by `.claude/skills/morphic-verifying-changes/references/checkers.md`, among
   them `.claude/skills/morphic-verifying-changes/references/checkers.md#gate-target-catches-synthetic-defect`,
   `.claude/skills/morphic-verifying-changes/references/checkers.md#lint-probe-lists-every-finding`
   and `.claude/skills/morphic-verifying-changes/references/checkers.md#analysis-input-is-fixed`;
   for one replacing another, take `references/testing.md#replacement-gate`.
5. For a reader, parser or grammar the change rewrites, fuzz it against the one it replaces
   (`references/correctness.md#refactor-differential-fuzz`).
6. Find each guard the change adds or alters that only unit tests reach
   (`references/testing.md#guard-only-unit-tests-reach`). Where the change adds one predicate at
   many sites, revert each site alone (`references/testing.md#redundant-guard`), prove any test
   duplication claim with the narrowest mutant
   (`.claude/skills/morphic-verifying-changes/references/effective-tests.md#narrow-mutant-for-duplication`),
   and where a test stays green with either of two mechanisms removed, remove both
   (`references/testing.md#two-mechanisms-one-test`).
7. Tell a failure that is the machine's, a full disk, a removed cache or load, from the change's
   (`.claude/skills/morphic-verifying-changes/references/toolchain.md#full-disk-reads-as-a-failure`,
   `.claude/skills/morphic-verifying-changes/references/toolchain.md#gate-failure-under-load`,
   `.claude/skills/morphic-verifying-changes/references/toolchain.md#stale-linter-reads-as-a-failure`),
   and instrument a test's `go` children as
   `.claude/skills/morphic-verifying-changes/references/toolchain.md#test-go-children-ignore-path`
   says.

When the review fixes, each gap becomes a test seen to fail on its synthetic defect. The matrix is the
function-by-class cells and the mutants injected, killed and judged equivalent, each with its reason.

## Attack each changed function with every input class it can encounter
`function-by-input-class`

- **Rule.** Cross each function the change adds or alters with the input classes it can meet:
  empty, one and many; each limit at N-1, N and N+1; duplicates and the opposite order; deep,
  cyclic, wide and aliased shapes; escapes and invalid UTF-8; each callee's error; a cancelled
  context; for a path, `references/testing.md#path-by-working-directory-spelling`. Run each cell
  as a probe, or settle it by a reason the report names, such as a type ruling the class out. A
  cell that misbehaves is a correctness finding; one the code takes its own path for needs a test
  failing when it breaks.
- **Why.** Every corpus missed two defects in #1016's moved readers, each shown by one minimal
  input, and rounds sampling cases found what the first should have (#1402).
- **Probe.** Count the cells, and those a reason settled.

## Inject mutants past the ones a PR lists
`mutate-beyond-the-listed-mutants`

- **Rule.** Re-inject every mutation the PR lists, from its literal edits
  (`.claude/skills/morphic-verifying-changes/references/claims.md#cite-a-mutant-by-its-edit`) or,
  where it gives only a count and class, by
  `.claude/skills/morphic-verifying-changes/references/mutation.md#rebuild-lost-mutants`, then inject
  your own at each new branch, call and argument the list skips, past each member of a limit the
  change states
  (`.claude/skills/morphic-verifying-changes/references/claims.md#comment-claims-held-by-test`) and
  in each class a claim covers (`references/testing.md#mutant-in-each-class-a-claim-covers`), until
  `.claude/skills/morphic-verifying-changes/references/mutation.md#mutants-stop-at-a-covered-grid`. A
  listed mutant failing a test shows only that its own site is pinned.
- **Why.** Each mutant #1153 listed failed a test, while dropping an argument its new code passed
  failed none. At #1406's a4dda68a its listed mutants failed tests too, while its new checks
  fired on text writing no `$ref`.

## Inject a mutant in each input class a claim covers and its table leaves out
`mutant-in-each-class-a-claim-covers`

- **Rule.** For a claim of every or no in a PR body, test name or comment, list the input classes it
  covers beside the rows its test's table holds, and inject a change scoped to each class with no
  row, such as a guard skipping only that class: every listed mutant can fail a test while the claim
  fails for a class the table omits.
- **Why.** A body said a change adding a report on a union branch over a `$ref` loop now fails a
  test, while its table held a union only beside structural keywords; a mutant skipping `oneOf` and
  `anyOf` pointers drew the report and passed (#1514, #1594).
- **Probe.** Each class with no row names its mutant and the test that failed.

## Hold untouched tests and doc comments to a member added to their set
`claim-the-change-widens`

- **Rule.** Where a change adds a member to a set (such as a method on a type), hold each test name
  and doc comment on the set claiming something of every member, even untouched ones: inject in the
  new member a defect the claim covers (`references/testing.md#mutant-in-each-class-a-claim-covers`)
  and watch a test fail.
- **Why.** #1354 added two methods to `irfacts.Index`, documented as safe for concurrent
  use, and its first round, holding only tests it edited, never met
  `TestIndex_EveryMethodIsSafeForConcurrentUse`, which asked neither: an unsynchronized build behind
  them passed `go test -race` until it asked both (#1623, #1354 at aa62909a2 and cf810cca9).
- **Probe.** For the set's package, `go doc <package> <Type>`,
  `git grep -nE 'func Test[[:alnum:]_]*((Every|Each|All|Any|No|Never|Only|Always)[A-Z]|Complete)' -- '<directory>/*_test.go'`
  and `git grep -niE 'fully( populated|$)|every (field|member|method|kind)' -- '<directory>/*_test.go'`
  list candidates.

## Cross a function holding a path with each spelling of the working directory
`path-by-working-directory-spelling`

- **Rule.** A function the change adds or alters that stores or compares a path, a test helper's
  too, is probed from the working directory reached directly and through a symlink, with the path
  relative and absolute, as
  `.claude/skills/morphic-openapi-compiler/references/openapi-lessons.md#invocation-axis` holds the
  compiler's ID, label and path rules.
- **Why.** Two absolute `$ref`s naming one file through a directory and a symlink to it each went
  unresolved from the other's directory (#1040), and a test helper failed run from a symlink to its
  tree (#1373, #1582).
- **Probe.** Each such function's probe from `cd <dir>` and from `cd <link to dir>`, both spellings
  of the path.

## Revert each rewritten site, and delete a guard no outcome needs
`redundant-guard`

- **Rule.** When a PR adds one predicate at many sites, revert each site to `main`'s spelling alone.
  For any guard (`references/testing.md#unreached-alternative-is-a-guard`) whose revert or mutant
  survives (`references/testing.md#guard-only-a-cost-test-notices`), or that
  `references/testing.md#guard-only-unit-tests-reach` finds, ask whether removing it changes an
  outcome (`references/testing.md#guard-judged-by-input-class`), the reader it falls through to
  included. Where one changes, even in the function's result before a later stage masks it, keep
  it, pinned directly. Where none can, a second reader makes the check: delete it, bar one
  `references/testing.md#guard-no-input-observes` or
  `references/testing.md#guard-a-binding-rule-requires` keeps, and let a test reaching the branch
  fail if that reader changes.
- **Why.** A choke point covered five survivors in #1066, and the function's own grammar one in
  #1140. A nil check before a nil-safe library getter had nothing to pin, while the same check
  beside it kept a test from panicking (#742, #1189).

## Count an alternative a loop tries, or a default, that no input reaches as a guard
`unreached-alternative-is-a-guard`

- **Rule.** An entry of a list of alternatives a loop tries in order, and a switch's or lookup's
  default, are guards to `references/testing.md#redundant-guard`: plant each one's removal, as
  coverage counts an entry run once its literal is built. One that an earlier entry or case always
  answering first leaves unreached is deleted, or kept with a comment at its line where
  `references/testing.md#guard-no-input-observes` would. A table whose entries each draw a test row
  is reached.
- **Why.** On #2559 at `2a3f7d53`, `statementOperatorWrites` passed `firstTypeChecking` the pairs
  `state, 2` and `flag, true`, and an int takes every statement the derivation admits, so the second
  pair was never tried: removing it left its package at `ok` (#2589).
- **Probe.** The report lists each entry and default planted out, with its verdict.

## Keep a check a binding rule requires, though no outcome needs it
`guard-a-binding-rule-requires`

- **Rule.** `references/testing.md#redundant-guard` deletes no check that a rule binding every
  function requires whatever the outcome: an error's check, as CLAUDE.md requires every error
  handled, and a limit on a loop, queue, retry, buffer or timeout, as it requires everything
  bounded. A survivor removing one is equivalent, recorded with the rule that keeps it, never a
  guard to delete.
- **Why.** On #2559, a parse error `unaryOperatorWrites` checked decided nothing its `!isUnary` did
  not, and a test's `mostReported` limit capped a report that read only its first entries. Each
  removal passed every test, errcheck as configured passed `parsed, _ :=` (#2625), and a review
  kept both on CLAUDE.md alone, as the rule read as asking for their deletion (#2585).
- **Probe.** The report lists each such survivor beside the rule that keeps its check.

## Judge a guard redundant by an input of each class its reader tells apart
`guard-judged-by-input-class`

- **Rule.** Before deleting a guard by `references/testing.md#redundant-guard`, name the input
  classes the reader it falls through to tells apart (for a value reader, each type kind it judges,
  an alias of each included), and run one input of each with the guard in place and removed. A
  class whose outcome moves keeps the guard, as does one only a later toolchain or library sends,
  commented by `references/testing.md#guard-no-input-observes`.
- **Why.** On #2171, `4014f71` deleted a guard of `writtenOut` its mutant left green, but a one-item
  list at a union, read through a list variant, then lost a `deepObject` example's finding until
  `741fd8b` restored it; #2559's guards only a later toolchain could reach fit neither rule (#2570).
- **Probe.** The report lists each class with its input and both outcomes, never a green suite.

## Rank a mutant every test passes in right code a `nit:`, whatever answer it changes
`surviving-mutant-is-a-nit`

- **Rule.** A planted defect every test passes, in code whose answers are right today, is a `nit:`:
  a test is missing and nothing is broken, though the mutant changes an answer on valid input. A
  defect the code itself ships, an answer wrong today, is an `issue:`, so a survivor giving back
  main's answer where the change moved it first asks whether main's was right. Both block the
  merge, and
  `references/later-rounds.md#missed-cell-widens-the-round` turns on the defect's kind, not its
  rank.
- **Why.** #2559's round four ranked `byAcronym = acronym` an `issue:` for dropping `IDToken`'s
  acronym mark, where the definitions read a `nit:`, so two readers ranked one survivor apart
  (#2516).
- **Probe.** Each survivor the report ranks says whether the code's answer is wrong today.

## Count cost tests in a mutant's run, and keep a guard that only they notice
`guard-only-a-cost-test-notices`

- **Rule.** A revert or mutant survives only by passing the run
  `.claude/skills/morphic-verifying-changes/references/mutation.md#mutation-survivor-scope` names,
  with `-count=1 -timeout=30m` and never a `-run` subset: cost is an outcome, so cost tests count.
  A guard whose removal only a cost test notices is an optimization. It stays, a comment at its
  line says so, and it is held as
  `.claude/skills/morphic-measuring-performance/references/cost-tests.md#counting-seam-for-optimizations`
  says. Without a cost test, grow its input by
  `.claude/skills/morphic-measuring-performance/references/finding-cost.md#grow-each-dimension-alone`
  before deleting the guard.
- **Why.** At #2354's `775043ada`, removing a guard that skips flattening where no model writes a
  member count failed only two `passes` tests, scaling tests whose allocations nearly quadrupled per
  doubling: validation turned quadratic (#2384).
- **Probe.** At #2354's `775043ada`, inject `false &&` before `!chains.counted` at
  `$PWD/pass/validate_bounds.go:238` through an overlay:
  `go test -count=1 -timeout=30m -overlay=<file> "$PWD/pass"` names only
  `TestValidate_DiscriminatorRoutesCostLinearWork` and
  `TestValidate_ExposedPropertiesCostLinearBytes` failing.

## Find the guards only unit tests reach from the end-to-end suite's profile
`guard-only-unit-tests-reach`

- **Rule.** Each package's own coverage hides code only unit tests reach. Profile the end-to-end
  suite alone over the packages it drives,
  `go test -count=1 -timeout=30m -coverpkg=<those> -coverprofile=<f> <end-to-end package>`, as
  without `-coverpkg` the profile holds the suite's package alone. List the changed files'
  unreached blocks with `go run ./cmd/morphic-covergate -all <f>`, which merges each test
  package's copy of a block. Mutate each guard or branch: one whose mutant leaves that suite green
  is reached by unit tests alone, so ask of it what `references/testing.md#redundant-guard` asks,
  cost tests included.
- **Why.** At 4a7a384c9 the OpenAPI end-to-end suite passed a `panic` injected in `allOfIn`'s nil
  guard, which only a unit test calling `allOfIn(nil)` failed on (#2385).
- **Probe.** At 4a7a384c9, that run's profile over `./compilers/openapi/...` has
  `branch.go:132.3,133.1` unreached, whose `panic` mutant leaves `./compilers/openapi/e2e` green
  and fails `TestConjunctsIn_ANilSchemaWritesNone`.

## Keep an unobserved guard that mirrors delivery or defends an unsent input class
`guard-no-input-observes`

- **Rule.** A guard whose removal no input observes stays, with a comment at its line saying why
  (`references/rounds.md#oddity-needs-a-comment`), where it holds a consumer to the predicate
  another reader delivers by
  (`.claude/skills/morphic-verifying-changes/references/derive-never-maintain.md#parallel-implementations-agree`),
  or keeps a function right over an input class no caller sends yet, which a direct call pins.
- **Why.** On #1689, forcing `readAllOf`'s `allOfDecides` guard open changed no output, but deleting
  it leaves consumption on one predicate and delivery on two, so a drift between them drops a
  keyword silently. On #1688, `branchesSay` over no branches would say every keyword a schema
  writes (#1692).
- **Probe.** `git grep -nF '<predicate>('` for another reader gating the same data by it, and a
  direct call with the input class no caller sends.

## A test that two mechanisms each keep green proves neither
`two-mechanisms-one-test`

- **Rule.** When a test survives removing one mechanism and separately survives removing another,
  remove both at once. Where each has an input only it decides, inject that input and say in the
  test's doc which test holds each mechanism alone. Where neither has one,
  `references/testing.md#redundant-guard` decides: keep the one the code needs, and name the pair's
  mutant in the comment on it.
- **Why.** A components test survived removing the recorded declaration hint, and separately
  survived restoring the old target-first guess; only both removed turned it red (#553). For two
  guards no input separates, the two rules asked opposite things (#1610).
- **Probe.** For each mechanism, the input only it decides, or the reason none exists.

## A cheaper replacement must catch what the tool honours
`replacement-gate`

- **Rule.** Before accepting a grep or script in place of a linter, inject every spelling the tool
  honours, and require the new check to refuse a superset of what the old gate refused.
- **Why.** A `//nolint` grep missed spellings golangci-lint honours (#836).
