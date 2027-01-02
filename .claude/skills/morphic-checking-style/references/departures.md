# Where this repository departs from the styleguide

Each rule says where the guide, or the org's go-styleguide skill, tells a reader otherwise than this
repository does, and what holds the difference, or how a rule readers have read two ways is read
here. A number such as 9.1 is a rule of the guide, read at
styleguide @591e5243. If one no longer says what a rule here quotes, the guide has moved: correct
the rule here rather than reading it across.

## Take the linters from `.golangci.yml`, not from chapter 01
`linter-set-lives-here`

- **Rule.** Rule 1.2 says to enable exactly its linters, commit its configuration verbatim and
  disable `funlen`. The set here is `.golangci.yml`, which enables `funlen` to hold the guide's own
  rule 1.5 and adds the linters that hold this repository's invariants, each with a comment saying
  what it states. It leaves rule 1.2's `gosec` off.
- **Why.** Checks written by hand or held only by review moved into linters, each where one can
  state it, which the guide's set could not do (#1001). `gosec` gave 174 findings, 16 in production
  and none of those a defect: a compiler opens the paths it is named (#1173).
- **Probe.** `grep -n funlen .golangci.yml`, and `grep -c gosec .golangci.yml` prints 0.

## Serialize through `encoding/json/v2`, whatever chapter 09 calls
`json-through-v2`

- **Rule.** Rules 9.1, 9.3, 9.6 and 9.8 name `encoding/json` with its `Marshaler`, `Unmarshal` and
  `Decoder`. Here JSON goes through `encoding/json/v2` and `encoding/json/jsontext`, tests included
  (`CLAUDE.md`, "Serialization"). Keep what each rule protects and take its spelling from that
  section, `omitzero` beside `omitempty` among it.
- **Why.** Every v1 call runs v2 under its legacy options, with HTML escaping, invalid UTF-8
  rewritten and duplicate names accepted, so depguard refuses v1 in every file (#1001).
- **Probe.** `git grep -ln '"encoding/json"' -- '*.go'` lists only the self-test fixtures under
  `internal/lintrules/testdata`.

## Recover a panic outside tests through `panicguard.Catch` alone
`recover-through-barrier`

- **Rule.** Rule 3.16 allows `recover()` at a boundary. Outside tests a boundary here calls
  `panicguard.Catch` and writes no `recover` of its own.
- **Why.** A hand-written recover quoted what it caught with no bound on its length or its lines,
  and took a `panic(nil)` for a return under `GODEBUG=panicnil=1` (#1130).
- **Probe.** `git grep -ln 'recover()' -- '*.go' ':!*_test.go'` lists `panicguard` and the self-test
  fixtures alone.

## Check for a leak with `internal/leakcheck`, not `goleak`
`leak-check-not-goleak`

- **Rule.** Rule 4.16 names `goleak`. Here `internal/leakcheck` wraps `TestMain` around the
  toolchain's `goroutineleak` profile, and `internal/archtest` requires it wherever a goroutine
  starts. It sees only a goroutine blocked on an unreachable primitive, and whether `goleak` should
  cover the rest is #568.
- **Why.** The profile needs no dependency, so the check took it first and left `goleak` as a
  separate call (#514, #535).
- **Probe.** `go test ./internal/archtest -run TestGoroutineLeak`.

## Recurse to a bound, whatever the org's skill says
`bounded-recursion-allowed`

- **Rule.** The go-styleguide skill's rule 9 says no recursion in library code. Rule 5.15 and the
  guide's deviations table allow recursion to an explicit, asserted limit, as `CLAUDE.md` does under
  "Bounded everything", so the skill's line is the one out of step. A cycle the lowering gains joins
  `TestLoweringRecursion_IsOnlyTheKnownCycles`, which holds each known one.
- **Why.** A compiler reads a document's nesting, so the lowering recurses on purpose, and the test
  pins its cycles so that a new one shows (#212).
- **Probe.** `go test ./internal/archtest -run TestLoweringRecursion`.

## Keep a date a source writes as its text
`source-dates-stay-text`

- **Rule.** Rule 9.4 carries time as `time.Time`. A date a source document writes stays its text, as
  `Deprecation.RemovalDate` and a YAML timestamp do (`docs/compilers/openapi.md#values`), since
  parsing it loses the spelling invariant 2 keeps. Rule 9.4 governs a time the code itself holds.
- **Why.** No source format defines a removal date's format, so the IR records the text and leaves
  the calendar to the consumer (#464).
- **Probe.** `git grep -n 'time\.Time' -- 'ir/*.go' ':!*_test.go'` finds no field.

## A pipeline stage logs nothing and reports a spec problem as a diagnostic
`stages-return-diagnostics`

- **Rule.** Chapter 08 assumes code logs, and chapter 03 that a failure is an `error`. A pipeline
  stage writes to no stream and logs nothing, and a problem in the source is an `ir.Diagnostic`,
  with an `error` for I/O and programmer faults alone (`CLAUDE.md`, invariant 5). Chapter 08 applies
  to an injected logger, which no package takes yet.
- **Why.** What a run shows is the engine's or the CLI's to decide, so forbidigo refuses a stage
  every way to reach a stream (#974, #1001).
- **Probe.** `git grep -ln '"log/slog"' -- '*.go' ':!*_test.go'` lists only a self-test fixture.

## Take an IR struct's shape from `docs/ir`
`ir-shapes-follow-docs`

- **Rule.** Rule 5.27 avoids embedding in a public struct. `docs/ir` is normative for
  `ir` and governs where the two differ: each type kind embeds `TypeCommon`, and `Header` embeds
  `Property` so the two encode flat as one object.
- **Why.** A header's shape was weighed against fields on `Property`, and chosen so that the type
  states the rule and no check has to (#1144).
- **Probe.** `grep -rn '^    TypeCommon$' docs/ir`.

## A Go change is done at `make gate`
`done-is-make-gate`

- **Rule.** The go-styleguide skill ends on `gofmt`, `golangci-lint`, `go vet` and `go test`. Here a
  Go change is done at `make gate`, run locally or by CI on the final head, which adds the pinned
  linter version, the linters' self-test, the repository's analyzers, fuzzing and exactly 100%
  coverage.
- **Why.** One uncovered statement fails CI while `go test` passes, which forced follow-up commits
  and falsified a PR body (#22, #373).
- **Probe.** `grep -n '^gate:' Makefile`.

## Testify assertion helpers are allowed with `t.Helper()`; a table-case body needs none
`assertion-helpers-allowed`

- **Rule.** Rule 6.4 bars a project helper that takes `*testing.T` and fails the test itself, test
  double setup excepted, and rule 6.3 asks `t.Helper()` of every helper. Here a helper asserting
  through testify is allowed and starts with `t.Helper()`, and one a table runs as a case's body
  needs no such call: it is the case, and its failure reports its own line (`CONTRIBUTING.md`, "A
  test is named for what it tests"). Another assertion library stays barred.
- **Why.** The rule's concerns are a lost caller's line and a stop at the first failure, which
  `t.Helper()` and `assert` answer, so rewriting the helpers would add no correctness (#1173).
  `thelper` reads a signature, so it reported 298 functions and none was a breach (#1178).
- **Probe.** `go test ./internal/archtest -run TestTestHelpers`.

## Compare a plain value with testify's `Equal`
`assert-equal-on-plain-values`

- **Rule.** Rule 6.16 takes `cmp` for structs, slices, maps and interfaces and bars
  `reflect.DeepEqual`, which `assert.Equal` calls. Here `assert.Equal` or `require.Equal` applies to
  a value with no unexported field or `Equal` method, which `cmp` alone calls; any other takes
  `cmp.Diff` with a direction key (rule 6.15), and no test calls `reflect.DeepEqual`.
- **Why.** Such a value lacks the rule's reasons: the two agree on nil against empty, order and NaN,
  and `assert.Equal` labels both sides, a bare `cmp.Diff` neither (#1206). Literal slices and maps
  take this way twice as often as `cmp.Diff` is called (#1246). Name greps passed 117 calls on
  values with unexported fields (#1533, #1534).
- **Probe.** The program of
  `.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-a-typed-mechanism-by-type`
  finds no `assert.Equal` or `require.Equal` a change adds on a value holding an unexported field or
  `Equal` method; `git grep -n 'reflect\.DeepEqual(' -- '*_test.go'` names no call.

## Alias a type at a public face, for a `docs/ir` shape, or as a private shorthand
`type-aliases-allowed`

- **Rule.** Rule 5.9 holds type aliases for migration. Three kinds remain here: a public face
  naming a type an internal package declares, which no caller outside could name otherwise, as
  `compilers/openapi/options.go` does; a shape `docs/ir` gives, as `ir.Lifecycle`; and a
  package's private shorthand for a long type, as `schemaRef`. Any other alias is held to the rule.
- **Why.** A defined type in the public face would restate a vocabulary, and two declarations of one
  strategy set can drift (#1173).
- **Probe.** `git grep -nE '^type [A-Za-z]+ = ' -- '*.go' ':!*_test.go' ':!*testdata*'`.

## Leave Example functions until the API settles
`examples-wait-for-a-stable-api`

- **Rule.** Rule 11.5 asks for a testable Example of every public function. Not yet here, while the
  public API takes breaking changes: add one where it is the clearest documentation, and take the
  rule up at the first stable release.
- **Why.** An Example is one more thing each breaking change rewrites, and tests pin the behaviour
  already (#1173).
- **Probe.** `git log -30 --first-parent --format=%s origin/main | grep -cE '^[a-z]+(\([^)]*\))?!:'`
  counts the recent merges that broke the API.

## Assert this module's exported pairs alone, bar optional interfaces
`interface-assertions-stay-narrow`

- **Rule.** Rule 5.26 asks for compile-time compliance assertions. Here an exported type
  implementing an exported interface its package declares or imports from this module carries a
  `var _` beside its imports. An unexported one does not where a call's parameter is the
  interface, since the call fails the build; an optional interface takes
  `references/departures.md#optional-interface-converted`. A standard library one such as `error`
  takes none.
- **Why.** An exported pair is a contract no call in its package need exercise (#1173, #1176).
- **Probe.** `go test ./internal/archtest -run TestInterfaceAssertions` names each exported pair
  lacking its assertion. It reports only a missing assertion, so an unexported type's or a standard
  library interface's shows in what
  `git grep -nE -e '^(var )?[[:space:]]*_(,[[:space:]]*_)* +[^=]*[^[:space:]=] +=' -e '^var _(, _)* +=' -- '*.go' ':!*_test.go' ':!*testdata*'`
  lists, bar a conversion inside a `var (...)` group.

## Assert every type satisfying an optional interface; a test type may convert at call
`optional-interface-converted`

- **Rule.** An optional interface, found by a run-time assertion such as the one `ir.WalkDocument`
  makes for `ir.CycleVisitor`, is held by no build, so
  `references/departures.md#interface-assertions-stay-narrow` exempts nothing there: every type
  satisfying one, exported or not, generic or not, carries a `var _` of it, as `walkCheck` does; a
  test's own type may convert itself where it is passed, as `ir.CycleVisitor(deepListCycles{l})`
  does. One declared inside a function goes unseen. It stays optional, not a second parameter
  (#1523).
- **Why.** Renaming `walkCheck.Cycle` built and vetted clean, caught only by tests reading cycles,
  and a visitor whose tests read none passed a synthetic defect until its call converted it (#1266,
  #1313).
- **Probe.** `go test ./internal/archtest -run TestInterfaceAssertions` names each production type
  satisfying one of `optionalInterfaces` in `internal/archtest/assertion_test.go` without its
  assertion.

## Identifier length and abbreviations
`names-long-at-any-scope`

- **Rule.** Rules 2.1 and 2.18 size a name to its scope, allowing one letter or `cfg` in a few
  lines. Here a name is the domain's term
  (`.claude/skills/morphic-designing-code/references/design-rules.md#term-an-engineer-would-use`),
  written out at any scope, bar the one-letter names
  `.claude/skills/morphic-designing-code/references/design-rules.md#name-what-it-holds` allows
  (`r io.Reader`, `w io.Writer` among them), `ctx`, `err`, `tc` (table-test case), `pkg`/`pkgs`
  (Go package) and `typ` (a type), since `package` and `type` are keywords. Rule 2.18's point 5
  (no type information) still holds. `.golangci.yml` leaves off `varnamelen`, which measures
  distance from declaration.
- **Why.** Names needing comments left code unreadable (#2130); chapter 02 allowed
  `ts *compilerkit.TypeInterner` (formerly `ts *compile.Types`) in short functions (#2394); `tc`,
  `pkg`/`pkgs` and `typ` stay as unambiguous idioms (#2416, #2613).
- **Probe.** `grep -c varnamelen .golangci.yml` prints 0, and
  `.claude/skills/morphic-designing-code/references/design-rules.md#one-letter-names-by-kind`
  lists a change's one-letter names.

## Hold rule 2.8's package-level and outer-local shadowing in review
`shadowing-package-and-outer-local-unheld`

- **Rule.** Rule 2.8's builtin half is held by `predeclared` and its import half by revive's
  `import-shadowing`. No configured tool holds its package-level and outer-local halves, as
  `.golangci.yml` leaves off `shadow`. Hold lines a change adds in review, package-level sites as
  the probe lists them and outer locals by `references/departures.md#shadowing-outer-local-half`,
  and report none already in the tree (#2033).
- **Why.** `golangci-lint run --allow-serial-runners ./internal/harness/...` prints `0 issues` over
  27 package-level sites in `internal/harness` (#2033, #2034) and a closure shadowing a package
  function in #1996. `shadow` finds 16 of the 235 sites #2478's scan lists in
  `compilers/openapi/internal/merge` at `f0eead952`, so review read each added name against every
  package-level one (#2478).
- **Probe.** `python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py shadows`
  lists each receiver, parameter, result and local a change adds under a package-level name its
  file sees; `golangci-lint run --allow-serial-runners ./internal/harness/...` prints `0 issues`.

## Hold an outer local a change shadows by `shadow`, and by reading where the types differ
`shadowing-outer-local-half`

- **Rule.** Rule 2.8's outer-local half, a local declared over one of an enclosing scope, is held
  in review: `shadow` lists a local a change adds over one of the same type, and each block the
  change adds is read for one of another type, which `shadow` misses, bar the forms
  `references/departures.md#shadowing-exempt-forms` leaves. Report none already in the tree
  (#2033).
- **Why.** `.claude/skills/morphic-designing-code/scripts/declarations.py shadows` lists only names
  a package declares (#2478), and `shadow` reports no local whose type differs from the shadowed
  one's (#2033).
- **Probe.** `go build -o <dir>/shadow golang.org/x/tools/go/analysis/passes/shadow/cmd/shadow`,
  then `go vet -vettool=<dir>/shadow ./internal/harness` prints 9 findings at `cfb366317`, 3 of
  them a local over a local and 6 a local over a package-level type.

## Leave a `t.Run` closure's `t` and a type switch rebinding its operand
`shadowing-exempt-forms`

- **Rule.** Rule 2.8's outer-local half leaves two forms: a `t.Run` closure's `t *testing.T` over
  the test's `t`, as the guide's testing chapter writes each subtest, and a type switch rebinding
  its operand's name, `switch x := x.(type)`, whose every clause holds the operand's own value.
  Rule 2.8's text refuses both, but `shadow`, its Enforcement, reports neither, and Effective Go
  calls the type switch's reuse idiomatic. A maintainer may revisit this; until then a review
  reports neither.
- **Why.** Each review of #2559 settled both forms again, renaming four switches in `b3bf5062`
  (#2592).
- **Probe.** `git grep -nE 'switch ([a-zA-Z_][a-zA-Z0-9_]*) := \1\.\(type\)' ecfbd9e2e -- '*.go'`
  lists 19; `go vet -vettool=<dir>/shadow` over a module holding each form beside a local over a
  local of its type reports that local alone.

## Start an enum at one, name its zero, or say the zero is its default
`enum-zero-states-its-meaning`

- **Rule.** Rule 5.28 binds: a zero an unset field or a miss produces must not pass for a member
  chosen on purpose, as
  `.claude/skills/morphic-designing-code/references/design-rules.md#type-the-form` says of every
  absent state. An enum starts at `iota + 1`, names its zero for the unset state (`NoRole`,
  `FormatNone`), or, where unset means the zero member, says so in that constant's comment, as
  `idRequired` in `ir/idpositions.go` does.
- **Why.** 44 of 65 enums starting at `iota` did so at an ordinary member saying nothing of their
  zero, and `typemap.Found`'s zero was `Exact`, the value `Lookup` returned beside `false` on a
  miss (#2305, #2308, #2378).
- **Probe.** `git grep -nE '^[[:space:]]+[[:alnum:]_]+ +[[:alnum:]_.]+ += iota( //.*)?$' -- '*.go' ':!*_test.go' ':!*testdata*'`
  lists each enum starting at zero.

## Hold a new line to a rule the tree still breaks
`rules-the-tree-still-breaks`

- **Rule.** Rule 10.6 bars the `http.DefaultClient` `engine/docloader/disk.go` falls back to (#1036),
  6.15 `cmp.Diff` failures printing no direction key (#1206), 6.24 test doubles with no
  stub/spy/fake/mock prefix (#1279), and 5.28 enums with an unexplained ordinary zero (#2378,
  `references/departures.md#enum-zero-states-its-meaning`). New lines are held to each rule, since
  surrounding code is no defence (`CLAUDE.md`, "Correctness comes first"). A row leaves when its
  issue's fix lands.
- **Why.** The list is what someone met and filed, not every rule the tree breaks: rules 6.15 and
  6.24 went unlisted until reviews raised them (#1192, #1208). The fallback waits on a time bound
  for a network read (#1036, #1173).
- **Probe.** `git grep -n 'http.DefaultClient' -- 'engine/docloader/*.go' ':!*_test.go'`, and the
  commands in #1206, #1279 and #2378. `gh issue list --state open --limit 1000 --search styleguide`
  lists what else is filed.

## State each exported type's concurrency guarantee in its own doc, as rule 11.12 reads
`concurrency-guarantee-per-type`

- **Rule.** Rule 11.12 is read as written: each exported type's doc comment says whether its
  values are safe for concurrent use, beside any package doc saying it of every value. Hold the
  types a change adds or whose doc it edits to it in review, and report none already in the tree.
  A claim a change adds or edits is tested by
  `.claude/skills/morphic-verifying-changes/references/claims.md#concurrency-claim-held-both-ways`.
- **Why.** No reading was recorded, so two review rounds of #2559 read the rule two ways over one
  package, one for the four types sharing maps and slices and one for all nineteen; its `aef3e3a`
  states it on each exported type (#2571).
- **Probe.** For each exported type a change adds, `go doc <package>.<Type>` prints its guarantee.
