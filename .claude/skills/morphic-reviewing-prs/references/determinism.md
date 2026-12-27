# Determinism

The angle that holds one input to one output: in either declaration order, at any limit, on any run
and machine, with IDs from source pointers and never from names or order (`CLAUDE.md`, invariants 3,
5 and 7). It loads `morphic-verifying-changes`.

1. Diff the two declaration orders of each construct the change lowers, its diagnostics as a sorted
   multiset
   (`.claude/skills/morphic-verifying-changes/references/differentials.md#two-order-diagnostics`)
   and each sequence the change builds holding two elements
   (`references/determinism.md#ordered-result-needs-two-elements`), each combiner meant to ignore
   order over three operands
   (`.claude/skills/morphic-verifying-changes/references/tests-that-bite.md#combiner-over-three-operands`),
   and declare a fixture meant to guard an order fix in the order that was wrong.
2. Diff by hand each order the order oracle forgives or never permutes that the change decides
   (`.claude/skills/morphic-verifying-changes/references/differentials.md#order-oracle-reads-what-it-compares`),
   and each verdict a limit decides (`references/determinism.md#two-orders-at-every-limit`), a
   compiled-in budget's among them
   (`references/determinism.md#two-orders-past-a-compiled-in-budget`).
3. Give each node the change mints an ID namespace apart from every pointer the source can also
   name (`CLAUDE.md`, invariant 3).
4. Search the change for package-level state, map order reaching output, a lowering reading
   another node's registry node rather than its source
   (`.claude/skills/morphic-designing-code/references/design-rules.md#read-the-source-not-the-registry`,
   which names the test failing each new read but one replacing another, and the build's own nodes
   it exempts), and time, randomness or the environment reaching a result.
5. Run `go run ./cmd/morphic-harness <spec>` over each spec the review writes: its oracles compare
   reruns, the JSON round trip, pass idempotence and both orders, and its summary names each oracle
   that declined the spec, which asked it nothing
   (`.claude/skills/morphic-verifying-changes/references/differentials.md#order-oracle-errors`).
6. Where the change orders, dedupes or breaks a tie by a pointer, or folds what a `$ref` brings,
   compose two files at the same pointers in both orders
   (`references/determinism.md#orders-across-two-documents`).

The matrix is each construct and fact by order and limit, with the diff each produced.

## Diff both orders at every limit a verdict turns on
`two-orders-at-every-limit`

- **Rule.** Where a verdict turns on a limit, a count or an exemption for whichever comes first,
  compile both declaration orders at each limit from below the document's cost to above it, and
  diff the verdicts and diagnostics (`references/determinism.md#charged-walk-sorts-its-map`). A
  memo reused across charged walks takes
  `.claude/skills/morphic-verifying-changes/references/differentials.md#memo-across-charged-walks`,
  and a budget no flag sets takes `references/determinism.md#two-orders-past-a-compiled-in-budget`.
  The order oracle compiles at the default limits alone, so it passes such a verdict on any
  document whose cost is far from them.
- **Why.** A 3.2 path item's first `additionalOperations` entry went uncharged, so the order of two
  entries decided the total, and the oracle passed it on every committed spec (#1470, #1519).
- **Probe.** Plant a first-is-free exemption, and confirm the sweep reports the two orders apart.

## Cross each compiled-in run-wide budget in both declaration orders
`two-orders-past-a-compiled-in-budget`

- **Rule.** A budget compiled in and spent across a run, as `ir.DefaultPatternCompileBudget` or
  `passes`'s `maxValueJudgments`, is a limit no flag sweeps. Where a change adds one, or spends one
  over a walk in declaration order (the schemas under `components`, a model's properties,
  `paths`), run `go run ./cmd/morphic-harness <spec>` over an input crossing it, whose order oracle
  diffs both orders; or show the walk spends in a canonical order, or admits every item before any
  is cut.
- **Why.** At #2354's `4155fde8e`, specs of 18 schemas and of 2 properties crossing those two
  budgets failed `order-invariance`, while sweeping the command's limits passed (#2493).
- **Probe.** Over 24 string schemas, each holding a `pattern` of its own, 15-fold `a{900}` then
  its name, and `enum: ["x"]`,
  `order-invariance` finds nothing at `3146099`, and one finding with `ReserveBudget` in
  `ir/admission_pattern.go` returning at once.

## Sort any map that a budget-charged walk ranges over
`charged-walk-sorts-its-map`

- **Rule.** Where a change charges a budget inside a loop, each enclosing `range` over a map sorts
  its keys before spending (for example `slices.Sorted(maps.Keys(m))`), so where the budget cuts
  cannot vary from run to run.
- **Why.** On #1977 (`f44092a41`), a settlement charged ownership walks inside a map range over
  `byWire`, changing which member a model declared across runs at the cut until
  `compilers/openapi/internal/merge/members.go` sorted its keys; in 20,000 trials at go1.27.3, 30
  runs agreed in 374, 64 in 2 and 128 in 0 (#2285).
- **Probe.** Compile at a limit cutting between two items at least 128 times
  (`.claude/skills/morphic-verifying-changes/references/assertions-and-reach.md#repeats-need-many-runs`).
  Remove the sort: the repeated run differs.

## Diff both orders across two documents sharing pointers
`orders-across-two-documents`

- **Rule.** For a change that orders, dedupes or breaks a tie by a pointer, or folds what a `$ref`
  brings, compose two files each holding one schema at the same pointers in both orders, and diff
  the whole `types` registry and diagnostics. Where a harness summary declines an oracle with
  "reads another file", mark that cell unreached rather than clean.
- **Why.** On #1977 (`138893f76`), two files declaring `/properties/id` gave `x-order` provenance
  `source` 1 in one order and 2 in the other while `sequence-order-invariance` declined the input
  (fixed at `148e7c720`, #1982).
- **Probe.** Compile both file orders with `morphic compile --verify` and diff the JSON `types` and
  `diagnostics`.

## Give a sequence the change builds two elements in a two-order fixture
`ordered-result-needs-two-elements`

- **Rule.** Where a change builds a sequence from more than one input, such as an enum's members, a
  model's mixins or a union's variants, a two-order fixture gives that sequence at least two
  elements, ordered differently in the inputs, and the probe reads the result's order in both
  declaration orders.
- **Why.** #1656 builds the enum two intersecting enums share, in the order the chosen one lists its
  members. Its two-order checks met `[a, b]` beside `[b, c]`, which give `[b]` either way, so
  `[a, b, c]` beside `[c, b, d]` giving `[b, c]` or `[c, b]` by branch order passed those checks
  and the order oracle, which then reversed mappings only (#1666, #1674).
- **Probe.** Plant a result taking the first input's order: the fixture's two declaration orders
  give two results.
