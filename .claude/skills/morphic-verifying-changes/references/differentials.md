# Differentials and controls

A comparison is evidence only when it could have come out the other way. `scripts/sweep.py` compiles
a corpus with two builds and prints facts and judges none: each side's exit codes, each spec whose
exit code, IR or diagnostics differ, every finding compared unless the flags after `--` set a
per-code limit or a severity above info (#2437), and a row per spec in `results.tsv`; its `--help`
gives its options. An `IRVersion` bump is set aside and printed once, a spec it alone changed is
`stamp` in `results.tsv`, and only a spec that differs past that keeps its outputs for diffing.
Morphic exits 0 when no diagnostic reaches `--fail-on` (errors, by default), so a spec with only
warnings exits 0; 1 when one does or the spec lowered to no document; and 2 when it was misused,
could not do its I/O, ran a stage that broke its contract or was stopped by a signal. The sweep
records 137 for a compile it killed at its time limit and minus the number of a signal that ended
one. A spec that agrees on 2, 137 or a negative code was compiled by neither build, so its agreement
says nothing. These rules decide whether the answer means anything.

## A probe that passes on main did not reach the defect
`main-control`

- **Rule.** Run every probe on `main` too and keep only those that fail there. A "main does the
  same" sentence is a claim about `main`: probe it.
- **Why.** A batch of order probes passed on both builds because hint composition resets at property
  keys (#561). A commit's claim about `main` held for the cyclic case only (#763).

## A differential also needs a synthetic-defect control
`synthetic-defect-control`

- **Rule.** Before trusting "identical to main", run a build with the fix deliberately broken. It
  must differ (for spelling or equivalence claims, take
  `references/differentials.md#transform-differential`).
- **Why.** All 40 generated documents agreed with `main` and with a broken fix, because none held
  the shape that differs (#772).

## A differential is as wide as its input generator
`generator-width`

- **Rule.** List the read paths and spellings the claim covers and make the generator write each
  one: positions past a `$ref` and past a schema that is only one, aliases, merge keys, empty keys,
  a scalar the parser tags as no string (a plain date or `<<` value, `!!binary`, a local tag),
  every position kind, both declaration orders, wide documents as well as deep ones. Assert a floor
  on what was exercised.
- **Why.** A corpus differential never read through a reference (#774). A generator without `''`
  keys missed 69 regressions (#946). A corpus with no `+` in any fragment reached nothing (#933).
  Grids writing no plain date left two defects for a later probe (#1226). A conjunct walk missed
  a two-hop chain (#2372).
- **Probe.** Count the positions passed and the answers given, not only the inputs.

## Nest a feedback construct at least two levels in its generator
`generator-nests-a-feedback`

- **Rule.** For a change whose output is again its input (a fold reading folded members, a pass
  reading a pass's output), the generator nests the construct at least two levels. Hold the result
  to an answer computed outside the code where the domain has one, such as an intersection of value
  sets.
- **Why.** 14 rounds of pair generators missed two defects in a fold of a fold on #1977; a nested
  generator found both on its first run (842 against 5 mismatches over 400 seeds) (#2014).
- **Probe.** Inject a defect in the second level alone; the generator reports it.

## Try a change to what an oracle forgives on a generator someone else wrote
`oracle-change-tested-on-external-generator`

- **Rule.** A change to what an oracle forgives is tried on inputs from a generator its author did
  not write: a generator written beside the oracle shares the author's model of what should be
  forgiven.
- **Why.** In #2098, the sequence-order oracle passed its own tests and generators while a second
  generator found two false findings on valid documents (#2129).
- **Probe.** Name the second generator and its findings in the report.

## Hold each shape a generator leaves out to what accepts the input
`generator-exclusions-are-claims`

- **Rule.** Each shape a generator leaves out claims that no valid input takes it. Check that claim
  against what admits the input, the format's grammar or the parser, never against a comment in
  the code under test, which shares the blind spot the generator would then inherit.
- **Why.** A review's generator wrote no alias to an ancestor because a comment said none could
  reach the code, and #1508's input did (#1538).
- **Probe.** The report lists each shape left out beside the grammar or parser behaviour that rules
  it out.

## Judge a rewrite's output by its consumer's reader
`judge-a-rewrite-by-its-consumer`

- **Rule.** Judge a rewrite's output by its consumer's reader, never only by parsing with the
  library that wrote it: for the harness's re-encoding, compile the rewritten output and compare it
  against compiling the source.
- **Why.** Sweeping 673,680 re-encodings with yaml.v3 missed a literal block scalar ending in
  raw U+2029, causing 192 false order findings at #2179's `4c3574d8` merged with `cfb36631`
  (#2279).
- **Probe.** Inject a value the writer's library and consumer read differently (a literal block
  scalar ending in raw U+2029); the check reports it.

## Run a real tool as an oracle with its writes switched off, outside every tree
`oracle-tool-writes-nothing`

- **Rule.** An interpreter run as an oracle over generated input runs with its file and command
  execution switched off where it offers a switch (`sed --sandbox` refuses `e`, `r` and `w`), its
  working directory a scratch one outside every tree, and the report lists what that directory
  holds after the run. A tool with no such switch runs in an empty directory, read after the run
  the same way.
- **Why.** A review reader checking `skills_lint.py`'s sed reading ran GNU sed over a sweep's
  generated scripts in the review tree, and `s/a/b/w<TAB>f` wrote a file `f` into its
  `.claude/skills` (#2606).
- **Probe.** In an empty directory, `echo a | sed $'s/a/b/w\tf'; ls -A` lists `f`, and
  `echo a | sed --sandbox $'s/a/b/w\tf'` exits 1: "e/r/w commands disabled in sandbox mode".

## Probe where two computations must agree, not only the output
`invariant-probe`

- **Rule.** Where two computations of positions must agree, assert the agreement for every object
  over the corpora, and keep the probe as a test.
- **Why.** A corpus differential was identical on 2,460 runs while an agreement probe found a
  reference end the binder could not place (#1016; `TestBindAll_BindsEveryRefInTheCorpus`
  is the kept probe).

## Mutate every field a replaced whole-value comparison read
`structured-key-mutates-every-field`

- **Rule.** A structured key built from chosen fields replacing a whole-value comparison drops
  every field it does not name. Inject a difference in each field the replaced comparison read and
  confirm the comparison fails for each.
- **Why.** In #2098, the sequence-order oracle keyed conflict reports on member and lost place
  alone, passing an injected report whose severity differed between orders (#2129).
- **Probe.** List each field the old comparison read, inject a mismatch in each alone, and watch
  the test fail.

## Use a transform differential for spelling and equivalence claims
`transform-differential`

- **Rule.** For a fix about how a character in keys or references is read, rename every key once
  with the suffix `+Q` and once with `_Q`, compile both, map one onto the other and compare. For
  "X is the whole change", apply the expected rule to `main`'s output and require equality with the
  branch.
- **Why.** The rename oracle found error text leaking a respelled form after a byte-identical corpus
  check had reached nothing (#933). A transform differential showed docs moving rather than lost
  (#728).

## Check a refusal change against main and a build with the refusal off
`three-build`

- **Rule.** For a change to what is refused, run each generated document through `main`, the branch,
  and the branch with the refusal switched off (classifying crashes by
  `references/differentials.md#crash-oracle-text`). Require: a branch crash implies a `main` crash;
  a clean `main` compile implies a clean branch compile; a branch-only refusal fails in the
  no-refusal build.
- **Why.** It found crashes `main` had and a draft refusal of a clean document (#946).

## A crash oracle reads the crash, not the exit status
`crash-oracle-text`

- **Rule.** Classify a subprocess crash by its output (`fatal error: stack overflow`), never by exit
  status 2 alone, which every panic also gives.
- **Why.** A panic also exits with status 2, so an oracle reading the status alone records any panic
  as the overflow it looks for; the reach oracle classifies its child's output instead (#942).

## Compare types, operation targets and diagnostics as a multiset in a two-order test
`two-order-diagnostics`

- **Rule.** In a two-order test, compare types order-invariantly and diagnostics as a sorted
  multiset keyed as `diagnosticSet` in `internal/harness/order.go` keys them: severity, code,
  pointer, whether a position is set, node, source, `WrittenBy`, `Inferred`, and each `Related`
  entry's role and provenance fields, but not the message, which may list keywords in source order
  (`references/differentials.md#structured-key-mutates-every-field`,
  `references/differentials.md#cmp-diff-random`). Compare each operation's type targets too.
- **Why.** Diagnostics append in walk order, which the permutation changes (#808). A types-only diff
  missed a reference that took a type already interned at its pointer (#591).

## A clean order oracle says nothing of what it forgives or never permutes
`order-oracle-reads-what-it-compares`

- **Rule.** Before trusting a clean order oracle, read what it forgives: `orderFree` and
  `diagnosticSet` in `internal/harness/order.go`, and `reverseSequences` and `canonicalForm`
  beside them. The mapping oracle permutes mappings alone, the sequence oracle each `allOf` and
  `required` sequence it may, once, both at the default limits. An order dependence among a listed
  collection's elements, in a message, in another sequence or order, or at another limit (#1519)
  needs its own two-order diff, however many specs reach the sweep.
- **Why.** With a slice held only on operations left unread, `morphic-harness` passed a spec whose
  two headers lower in opposite orders (#1166, #684); sorting every list of examples passed a
  schema whose `examples` array lowered reversed in one order (#1818).
- **Probe.** Inject an order dependence in the fact and see whether the oracle fails.

## An oracle that skips a spec asked it nothing
`order-oracle-errors`

- **Rule.** Before claiming an oracle covered a spec, read its result: the `skipped` column of
  the summary `morphic-harness` prints after its report, or `Result.OracleResults`. An oracle with
  nothing to compare skips, by reason, such as a refusal's round trip or a spec writing a key
  twice for the order oracle, and a panic leaves every later oracle not reached.
- **Why.** Order-dependent specs hid behind their errors while the sweep stopped at the first one
  (#917, #685), and the order oracle reported `ok` on every spec using an anchor it could not
  permute (#403).
- **Probe.** `go run ./cmd/morphic-harness <spec>` and read the row of the oracle in question.

## Charge a budget for a memoized result each walk reuses, or show the outcome order-free
`memo-across-charged-walks`

- **Rule.** Where a walk charged to a budget reuses a result another walk memoized, the memo records
  what reading it spent and charges that to each reuse, since a reuse charging nothing lets whether
  a walk runs out turn on which walk read first. Otherwise the change shows one outcome by
  `.claude/skills/morphic-reviewing-prs/references/determinism.md#two-orders-at-every-limit`, at
  the first reader's spend and one below it.
- **Why.** The order oracle passes a charge turning on order at default budgets (#1519), and a memo
  reused across charged walks is one such charge (#2348).
- **Probe.** Two readers of one memoized target, the first set near its budget: compile both orders
  at the first reader's spend and one below it, and diff the documents and diagnostics.

## Never compare cmp.Diff text across runs
`cmp-diff-random`

- **Rule.** Compare outcomes (exit codes, the result word of a harness line), never `cmp.Diff`
  output, which go-cmp randomizes on purpose. go-cmp v0.7.0 (pinned in `go.mod`) seeds its choices
  from `time.Now().Unix()` at process start, so repeats within one second agree: repeat at least a
  second apart, and treat a clean repeat of difference text as no evidence.
- **Why.** A sweep flagged a spec whose oracle printed a diff splitting two ways on both builds
  (#934); six immediate repeats of `cmp.Diff` agreed while runs a second apart split (#2079).
- **Probe.** Run #2079's `cmp.Diff` binary in a loop once a second and hash each output: hashes
  diverge across seconds while immediate repeats agree.

## Re-run I/O against a server whose responses change
`flaky-io`

- **Rule.** When a design re-runs I/O (a retry, a second pass), probe it with a handler that fails
  once and then succeeds, and with one whose content changes. Then force every compile in the suite
  through the second pass.
- **Why.** A deterministic test server answers alike, so "reaches no document the first pass did
  not" hid a false internal fault (#562).

## Ask the library rather than restating it
`ask-the-library`

- **Rule.** Test a helper documented "as the library reads it" against the library's own dispatch
  point, row by row, and inject the nearest plausible wrong grammar.
- **Why.** A hand-written index-grammar table agreed with an `Atoi`-bounded mutant (#834). Swapping
  a copy for the library call left wrong call sites alive (#835).

## A change to the command line needs an argv differential
`argv-differential`

- **Rule.** `scripts/sweep.py` runs only `compile`, with the same `--` flags on both builds, so it
  cannot see a change to argument parsing, help or another subcommand. For a change under
  `cmd/morphic`, run both builds over every spelling `docs/cli.md` documents and each misuse class (no operand, an
  unknown flag, conflicting flags, a stray `--`, a one-dash long flag), and read stdout, stderr and
  the exit code against `docs/cli.md#exit-codes`.
- **Why.** Moving the CLI onto a framework turned `morphic -- compile <spec>`, which had compiled,
  into help with exit 0: a success that wrote nothing, invisible to a sweep (#815).
- **Probe.** `<bin> <args> > out 2> err; echo $?` for each invocation on each build, then `diff` the
  two transcripts.

## Serve an unchanged build's reruns from the IR cache
`cached-control`

- **Rule.** A build rerun over one spec, such as `main`'s side of repeated sweeps, takes
  `--cache-dir <dir>`, after `--` for `scripts/sweep.py`; a build of changed code misses, so only
  an unchanged side gains, and a `--verify` run takes no part. The key holds the spec's path and
  the working directory, so keep both fixed
  (`references/differentials.md#cache-key-names-the-executable`). A cost measurement never takes
  the flag, as it would time the hit.
- **Why.** Golden `validate` on one thread, the collector on, took 103.7G instructions (101.1 to
  104.5) uncached and 9.47G (9.46 to 9.58) on a hit (#1304), diagnostics identical (spec
  @d04a1ddd, morphic @c1d984a06).
- **Probe.** Run twice over one cache directory and once without: the outputs match, and the
  directory's `stored.ledger` holds one line per build and spec.

## Keep the IR cache from a build its key cannot name
`cache-key-names-the-executable`

- **Rule.** A binary selecting its mutant by an environment variable never takes `--cache-dir`, and
  no binary is rebuilt while a run of it starts with the flag.
- **Why.** The key names a build by its executable's bytes and holds no environment (#1304): a run
  setting `ZZMUT=1`, which selected a mutant, got the document an unset run had stored, and an unset
  run got the mutant's when the mutant ran first (morphic @c1d984a06). Off Linux, a run that starts
  as its binary is replaced stores under the new build (#1318).
- **Probe.** Inject a mutant behind a variable and run it set and unset over one cache directory:
  both runs print the first one's document.

## A sweep reaches only the stages its compile flags run
`sweep-reaches-the-changed-stage`

- **Rule.** `scripts/sweep.py` runs `compile` with the flags after `--`, and a plain compile runs no
  `irverify`, so a change under `ir/irverify` sweeps with `-- --verify`, and a change to any stage a
  flag turns on with that flag. Its injected control
  (`references/differentials.md#synthetic-defect-control`) shows the sweep reaches the change.
- **Why.** A mutant making `irverify.Verify` report one violation for every document drew no
  difference from a sweep with no flag, and exit 2 on four specs with `-- --verify` (#1513, #1553).
- **Probe.** The injected control's sweep, with the flag, lists a difference.

## Verify a change to no code `cmd/morphic` links with two identical builds
`identical-builds-for-no-production-change`

- **Rule.** For a change altering no code `cmd/morphic` links (packages outside its graph, such as
  `emitters/*`, `pathfold` and other binaries under `cmd/`, are checked by their own builds),
  build `cmd/morphic` on both sides with
  `go build -trimpath -buildvcs=false -o <file> ./cmd/morphic`: byte-identical builds settle every
  angle reading its output at once. Without both flags, two trees of one revision build different
  binaries, as each records its path and VCS state.
- **Why.** Two unpacked copies of one revision, one with a `git init`, built different binaries
  under a plain `go build` and under `-trimpath` alone, and one under both, and two reviews worked
  this out unaided (#1381, #1515, #1554).
- **Probe.** `cmp` of the two builds exits 0, and exits 1 with a file `cmd/morphic` links changed on
  one side.

## A real-world corpus guards against regressions; it does not prove a fix
`corpus-is-a-guard`

- **Rule.** Sweep every corpus you have (or settle no-code changes by
  `references/differentials.md#identical-builds-for-no-production-change` and check computations
  that must agree by `references/differentials.md#invariant-probe`), but show that a fix works with
  inputs that spell the case.
- **Why.** About two thousand real specs were identical on `main` and a fixing branch, because a few
  dozen wrote the construct at all (#781).

## Sweep a change built on an unmerged one against that change's head too
`sweep-against-the-unmerged-base`

- **Rule.** A change built on another not yet merged, as a commit on a branch's earlier commits or
  a stacked branch is, also sweeps against that change's head (`sweep.py -b <its head>`). It claims
  as its own only what that sweep lists, and quotes the sweep against `main` as the two together.
- **Why.** Against the branch's earlier base a change listed 68 differing specs, two newly exiting
  1; against the unmerged change beneath it, 62, and both exits were that change's (#2369).
- **Probe.** `python3.14 .claude/skills/morphic-verifying-changes/scripts/sweep.py -b <its head> <corpus>`
  lists each spec the PR body claims as the change's own; one it omits is the unmerged change's.

## Prove the instrument reached its target before reading its result
`validate-the-instrument-first`

- **Rule.** An empty, passing or "identical" result counts only if the check reached the input. Run
  each verifier, command and differential once against a known positive. Beside any "identical", "0
  differ" or "none found", report the exit codes on each side, the bytes of output, the files parsed
  and the positive control's hit. A transform oracle re-parses its rewritten input through its
  consumer (`references/differentials.md#judge-a-rewrite-by-its-consumer`) before blaming the code.
- **Why.** A verifier was wired into CI and never met the output it checked; an invalid flag made
  every run exit 2, so a sweep read "identical"; a missing YAML parser, relative paths and a missing
  `timeout` each produced a false zero (#135, #200, #566, #591, #592, #933, #1032).
