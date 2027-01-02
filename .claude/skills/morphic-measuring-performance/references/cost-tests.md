# Tests that pin a cost

A cost test fails when the cost moves, in every build the gate runs, and for the reason its name
gives. A clock does none of that reliably; a counter does.

## Count the work; never time it in a test
`count-work-not-wall-clock`

- **Rule.** Pin a cost by counting a walk's steps through an explicit budget
  (`compilers/openapi/internal/budget`, passed as a parameter, never package state; without one,
  `references/cost-tests.md#cost-without-a-budget-or-seam`), over shapes varying the spelling as
  well as the size, and assert their growth as
  `references/cost-tests.md#marginal-growth-on-one-path` gives it. Charge every loop, and test an
  exactly spent budget takes no step, since other phases' charges mask a loop that charges nothing.
  Count steps, not allocations where each step is a map insert, nor a memo's length
  (`references/cost-tests.md#count-reads-not-memo-entries`).
- **Why.** A wall-clock ratio failed CI on noise (#555); shapes varying only size missed quadratic
  lookups, and uncharged loops took seconds while recording no work (#563); allocations grew
  linearly while time grew with the square (#1006).
- **Probe.** `TestBind_CountsWorkLinearInTheDocument` counts steps this way: a quadratic walk
  injected in `(*binder).settle` fails it charged, and leaves it green uncharged.

## Pass a scaling test a count of the work, never a memo's length
`count-reads-not-memo-entries`

- **Rule.** Pass `costtest.AssertLinearScaling` a counter the work increments at each evaluation,
  read or hop, never the `len` of a memo map: a memo holds one entry per key however often each
  key is read, so its length stays linear while the reads behind it grow with the square.
- **Why.** On #2354, an injected quadratic loop in a tag reading, and a hop cache switched off, each
  left green both scaling tests passing a memo map's length (#2492).
- **Probe.** Inject a loop reading every earlier key before each insert, and pass the test both
  figures at n, 2n and 4n: the memo's length passes, and the read counter fails.

## Assert the marginal growth, on one path
`marginal-growth-on-one-path`

- **Rule.** Measure at n, 2n and 4n and assert `A(4n)-A(2n) <= 2.5*(A(2n)-A(n))` through
  `costtest.AssertLinearScaling` (`internal/costtest`): fixed cost cancels, linear growth gives 2
  and quadratic 4. Require the same diagnostics at each size,
  since a refused size runs other code, and pick sizes at which every synthetic defect still
  finishes and the cost expected leaves a margin under the bar
  (`references/cost-tests.md#n-log-n-reads-near-the-bar`). A bound on one part of a run takes
  `references/cost-tests.md#bound-a-part-by-itself`.
- **Why.** A ratio of totals let a quadratic term hide behind fixed cost at small n, bounds pinned
  to one toolchain's measurement failed on the next, and an oversized row made a mutant run take
  minutes (#999).
- **Probe.** Inject a quadratic term and time the mutant run; it fails within seconds.

## Size an n log n cost's marginal growth away from the bar
`n-log-n-reads-near-the-bar`

- **Rule.** An n log n cost's marginal growth reads `2 + 2 / (log2 n + 2)`: 2.4 at n = 8, 2.25 at
  n = 64. Pick n of 64 or more where a cost may be n log n, so step growth and noise
  (`references/cost-tests.md#smooth-step-growth`) keep a margin under 2.5. The bar admits n log n
  from n = 4, so it holds linearity against quadratic growth alone: against n log n, count the step
  itself or set a bar under its ratio at a larger n.
- **Why.** At sizes picked so synthetic defects finish fast, an n log n cost reads 2.5 at n = 4 and
  fails at n = 2 (#2358).
- **Probe.** `python3.14 -c 'import math; A=lambda n:n*math.log2(n); print([round((A(4*n)-A(2*n))/(A(2*n)-A(n)),3) for n in (2,8,64)])'`
  prints `[2.667, 2.4, 2.25]`.

## Average a byte count across a doubling
`smooth-step-growth`

- **Rule.** Maps and slices grow in steps, so bytes measured at a few sizes can read as
  superlinear when one step falls between them. When a cost cut makes a scaling test fail, measure
  ratios at many sizes on `main` and on the branch first; if the branch is linear, average each
  size over sizes spread across one doubling, as `costAround` in `passes` does, and keep the bar.
- **Why.** Cutting the smooth mass of path strings exposed the step growth beneath it, and a linear
  cost failed its ratio test (#1125).
- **Probe.** Inject a quadratic, such as a walk per question, and see the averaged test fail.

## Run allocation and byte-count tests in every build that runs them, taking the fewest
`count-in-the-gates-build`

- **Rule.** Run an allocation or byte-count test in both of its builds before claiming it:
  `-covermode=set`, as the gate's `make coverage` runs it, and `-race`, as the nightly
  `make race` does. Under `-race`, `sync.Pool` drops one `Put` in four, so anything touching a pool
  allocates at random: build every input before the measured call, take the fewest of single
  measurements, and where one visit makes many pool round trips, take the pool off the hot path
  instead.
- **Why.** Allocation tests that passed `go test` failed the coverage step (#1137); a byte count
  flaked under `-race` until its inputs were formatted outside it (#1006); fewest-of-twenty failed
  for a visit with a pool round trip per entry (#1147).
- **Probe.** `go test ./<pkg> -covermode=set -coverprofile=/dev/null -count=50 -run '<Test>'`,
  then under `-race` alone.

## Avoid escapes from iterator closures, neighbour fields and map hints past eight
`what-allocates-when-instrumented`

- **Rule.** A closure over an iterator is free only where the compiler inlines it, which
  instrumentation can stop: range the stack-allocated source directly instead, as `ir/entries.go`
  ranges `MapRange`. Escape analysis does not tell fields apart, so one leaking field moves its
  neighbours to the heap. A small local map is free up to eight entries, and a size hint past
  eight allocates even an empty one.
- **Why.** Iterator closures and an embedded stack allocated only under `-race` and coverage
  (#1137); a size hint made a one-name map allocate (#1142).
- **Probe.** `go build -gcflags=-m=1 ./<pkg>` for "moved to heap" and "leaking param content" on
  the types involved, then the allocation test in the gate's build.

## Count an optimization through the seam the code already has
`counting-seam-for-optimizations`

- **Rule.** An optimization changes no output, so removing it passes output-only tests. A counting
  seam lets a test observe that mutant, so it is never equivalent
  (`.claude/skills/morphic-verifying-changes/references/mutation.md#equivalent-means-every-input`).
  Count through the seam the code already has: a function parameter of a pure function, passed a
  counting closure from a `_internal_test.go` file, or a function field a type is built with,
  counted through an `export_test.go` helper, as `OnVerify` in `engine/export_test.go` counts
  verifications. Assert the count per scenario. Code with neither a seam nor a budget takes
  `references/cost-tests.md#cost-without-a-budget-or-seam`; a cross-import seam takes
  `references/cost-tests.md#counting-seam-crosses-imports`.
- **Why.** Removing a "do not verify again" shortcut changed no result and would have doubled
  `--verify`'s cost (#1119); `leastOf`'s early stop is held through the reader it takes as a
  parameter, by `TestLeastOf_StopsAtOther` (#1435).
- **Probe.** Remove the shortcut; the count assertion fails.

## Pin a cost the code gives no budget or seam to count
`cost-without-a-budget-or-seam`

- **Rule.** Count through, in order: the code's own budget
  (`references/cost-tests.md#count-work-not-wall-clock`) or seam
  (`references/cost-tests.md#counting-seam-for-optimizations`); a seam the change adds that
  production sets and a test replaces or wraps
  (`.claude/skills/morphic-designing-code/references/design-rules.md#production-sets-each-parameter`,
  `references/cost-tests.md#counting-seam-crosses-imports`); failing both, no test, but statement
  counts from a coverage profile at n, 2n and 4n in the PR body
  (`references/finding-cost.md#attribute-by-statement-counts`), the gap no test holds stated as
  `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#limitation-stated-where-it-lives`
  places it.
- **Why.** The budget package is internal to the OpenAPI compiler, so `ir`, `passes`, `irverify` and
  `engine` cannot count through it, and `passes/validate_scaling_test.go` measures allocations,
  which a read-only walk does not move (#2359).
- **Probe.** A file under `ir/` importing `compilers/openapi/internal/budget` fails `go build ./ir`
  with `use of internal package ... not allowed`.

## Budget `unimportedCallBaseline` when a counting seam crosses an import boundary
`counting-seam-crosses-imports`

- **Rule.** Each function value a package hands to one that does not import it, as a counter held
  through `schemactx.Memoize` is, adds one to that pair's `unimportedCallBaseline` count in
  `internal/archtest`, so such a seam lands with the table's edit, argued under
  `.claude/skills/morphic-designing-code/references/design-rules.md#function-crosses-for-a-reason`.
  Prefer an alternative needing no baseline edit where one serves: a counter the package owning the
  work tracks itself, or a seam set by a package the caller imports.
- **Why.** Injecting a `schemactx.Memoize` (then `lowering.ReadOncePerRun`) counter alongside
  `memberSetOf` added two closures from `schemactx` (then `lowering`) into `schema` (27 against a
  baseline of 26 at `f0eead952`, #2467).
- **Probe.** `go test ./internal/archtest -run '^TestCallShape_HeldToTheBaseline$'`.

## Bound a part's cost by a constant or by its own growth, never by a share of the whole
`bound-a-part-by-itself`

- **Rule.** A test bounding the cost of one part of a run, such as the work after a refusal, bounds
  it by a constant or by its own growth as the input grows
  (`references/cost-tests.md#marginal-growth-on-one-path`), never by a fraction of the whole run's
  cost: an optimization elsewhere lowers the whole and tightens the bound while the part is
  unchanged, failing on the optimization, not the defect it exists for.
- **Why.** `TestLoad_DoesNextToNothingOnceItRefusesACancel` held the allocations after a refused
  cancel to a fiftieth of a whole load's, a margin of 7 or 8, and two cuts leaving the golden
  spec's output byte-identical each failed it (#2459, #2462).
- **Probe.** Cut the whole run's cost, such as by skipping a phase the bounded part never reaches:
  the test stays green.

## Measure visitor allocations on real walks and on first visits
`allocs-miss-a-free-render`

- **Rule.** `testing.AllocsPerRun` sees neither a render the compiler turns into a no-copy map
  lookup nor one of the zero `ir.WalkPath`, which renders "" without allocating. Measure visitors
  through `irtest.AllocatingVisits`, which walks each as it would walk alone with the walk's own
  path, and assert the exact allocating paths. It measures only a visit's repeat, so hold a first
  visit with a test that doubles the document. Check `go build -gcflags=-m` before trusting a
  count.
- **Why.** Eager-render mutants survived a test indexing a map with the rendered path (#1125) and
  visit tests on the zero path (#1133); a path kept on each first visit survived every visit test
  (#1147).
- **Probe.** Inject an eager render, and a path kept on a first visit; each test fails.

## Remove a process-wide confound from the measured window
`process-counter-window`

- **Rule.** For a delta of a process-wide runtime counter, such as goroutines created, switch the
  confound off for the window rather than paying one instance of it first: turn the collector off,
  lift the memory limit, then call `runtime.GC()`
  (`references/cost-tests.md#collect-after-switching-off`), as `goroutinesStarted` in
  `compilers/openapi/internal/canary/decoding_test.go` and `allocatedAfterCancel` in
  `internal/ctxtest/allocations.go` do.
- **Why.** A garbage collection started its mark workers inside one window and not the other, and a
  goroutine count with zero margin failed CI on unrelated PRs (#1007); a Probe opened after a first
  collection held either way (#2610).
- **Probe.** In a process of its own, opening the window before its first collection (in `main` or
  `TestMain` before `m.Run`), allocate 64 MB inside it and call `runtime.GC()` before the other
  window only. Left on, the collector's first collection starts mark workers and moves the count;
  off, it holds.

## Collect once after switching the collector off, though the switch waits for a mark
`collect-after-switching-off`

- **Rule.** Call `runtime.GC()` after turning the collector off and lifting the memory limit.
  `debug.SetGCPercent(-1)` waits for a mark already running, but neither call waits for a
  collection a goroutine has begun to start, nor for one the memory limit starts before it is
  lifted. A collection of the window's own waits either out, and none can start after it.
- **Why.** A helper that dropped the call as redundant counted 7 allocations against 0 in the gate
  (#2482).
- **Probe.** #2482's program switches the collector off under a tight memory limit while another
  goroutine allocates, then counts the windows a cycle completed in: some without the call, one in
  twenty on a quiet host, fewer under load, and none with it. A session ran past 50 minutes on a
  loaded 4-core host (#2605).

## Read allocation profiles and totals after the runtime has published them
`exact-alloc-totals`

- **Rule.** The `allocs` profile reflects the heap as of the last completed collection, and
  `runtime/metrics` counts a small object only when its span leaves the processor's cache. For a
  profile, set `runtime.MemProfileRate = 1` and collect twice before writing it; for a total, read
  `runtime.ReadMemStats`, which flushes every cache, before and after.
- **Why.** A main-against-branch profile showed a walk missing on `main` that had run before its
  last collection (#591); a metrics reading trailed by a span per size class (#948).
- **Probe.** Take the same reading twice around a fixed workload; it must not move.

## Place a writer's stop by bytes held, not by write count
`write-boundaries-follow-pool-state`

- **Rule.** How `json.MarshalWrite` splits a document into writes depends on the buffer the pooled
  encoder carries in, which the test does not control. Place a test writer's stop or refusal by how
  many document bytes it holds; to force a write before a value, put many small members ahead of
  it, and assert that precondition with `require`.
- **Why.** A test pinning the write count failed without `-race` too, since the pool is per
  processor (#1132).
- **Probe.** Seed the encoder pool from a probe with fresh and full buffers, and diff `main` against
  the branch.

## Measure only the code under test, and the quantity the defect moves
`perf-guards-measure-the-defect`

- **Rule.** A benchmark times, and a cost test counts, only the function under test, with inputs
  built outside the measured region; pin the code path when input size is near a path-selecting
  threshold, and measure the quantity the defect changes (walk steps, not allocations); confirm it
  fails on the reverted code.
- **Why.** An allocation-ratio guard could not see a read-only quadratic walk, a timing test
  measured the parser instead of the walk, and a benchmark crossed the sniff size cap and timed the
  byte scanner (#488).
- **Probe.** Revert the fix and confirm the guard fails; add a counter or probe inside the
  measured region to confirm the target function, on the intended path, is what runs.
