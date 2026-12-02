# Where cost hides

Reading the code shows neither a quadratic loop nor an escape. These rules say where to look, and
how to measure so the number means what the claim says.

## Measure before quantifying a cost or an effect
`measure-before-quantifying`

- **Rule.** Claim a speedup, memory bound or noise immunity only after a before-and-after
  measurement on the claimed workload, the two taken back to back on one machine. A count bound
  described as a memory bound is measured in retained bytes. Figures go in the PR body with their
  revision; code, help text and docs say it relatively.
- **Why.** A per-walk view was kept for a benefit that never reproduced, and a shared count bound
  let retained memory grow (#379, #362); a cost quoted from runs taken under other load sat in five
  places, a commit body among them (#1119).
- **Probe.** `go test ./<pkg> -run '^$' -bench '<Benchmark>'` and a heap profile after
  `runtime.GC` on the workload, before and after.

## Quote instructions retired, never alone and never under your own load
`instructions-not-wall-clock`

- **Rule.** For a cost claim on a loaded machine, compare instructions retired in the process doing
  the work (`references/finding-cost.md#count-stops-at-the-timed-process`), base and head run
  alternately, and report each side's median and spread, quoting a gap only as
  `references/finding-cost.md#count-holds-across-rounds` allows. Quote allocations beside them,
  never in their place, since an allocation-free path can cost more. Run nothing else of your own
  while measuring.
- **Why.** Replacing `FieldByName` with an allocation-free field scan made `Verify` slower (#1133);
  runs alternating with the author's test runs showed a gap quiet runs did not (#1140).
- **Probe.** Build `./cmd/morphic` with `go build -o <bin>` at the merge base and the head, and run
  the two alternately (`references/finding-cost.md#count-on-one-thread`) under `/usr/bin/time -l`
  on macOS or `perf stat -e instructions:u` on Linux. A run that exits non-zero measured a failure.
  With neither tool, take `references/finding-cost.md#cpu-time-without-a-counter`.

## Quote an absolute duration as instructions retired and quiet rate
`quote-a-duration-as-instructions-and-rate`

- **Rule.** Quote an absolute duration or timeout budget as instructions retired and the machine's
  measured rate on a quiet run (instructions per user second), with the load average at both ends.
  State a figure below a timeout as an estimate from those two, never a raw wall-clock reading. Time
  a test binary alone with `go test -c`.
- **Why.** On #1996 (`6630476ad`), three back-to-back runs of `openapicases.test` under load 6.4 to
  7.7 differed by 10% in wall time (6.22 to 6.88 s) while instructions agreed to 0.05%, and
  `go test` spanned 10.7 to 16.1 s (#2078).
- **Probe.** Build with `go test -c ./<pkg>`, run the binary three times under `/usr/bin/time -l`
  with `uptime` at both ends, and report instructions, quiet rate and load.

## A `/usr/bin/time` instruction count stops at the timed process
`count-stops-at-the-timed-process`

- **Rule.** `/usr/bin/time -l` counts the timed process alone, so a command doing its work in
  children, such as `go vet`, `go test`, golangci-lint or a script, reads as nearly free, exactly
  and repeatably. Time the binary doing the work, as `go test -c` builds one, read each action's
  `CmdUser` and `CmdSys` from `-debug-actiongraph=<file>`, or read `user + sys` of one command,
  never of a shell wrapping several.
- **Why.** A lint change cut CPU by 43% while the instruction count saw nothing, and a script
  spending 225 CPU-seconds in its children counted its shell's 72 million instructions (#1294).
- **Probe.** `/usr/bin/time -l <script>`: a count far below what its `user + sys` implies is the
  shell's own.

## Count instructions on one thread with the collector off
`count-on-one-thread`

- **Rule.** Set `GOMAXPROCS=1 GOGC=off` for an instruction count over a compile: scheduling and
  collection can move a total past the gap on either build, and alternating does not average that
  out. A spec too large to hold uncollected keeps `GOMAXPROCS=1` alone and says so: its spread is
  then about a fifth of the median on the golden spec, so a gap of a percent or two needs a smaller
  spec. Count each side's readings before quoting a median.
- **Why.** Two builds on one spec read +2.73%, then -2.08%; pinned, the same pair read +2.06% with
  each side's range under 1% (#1205, #1210).
- **Probe.** `GOMAXPROCS=1 GOGC=off /usr/bin/time -l <bin> compile -- <spec>`, three alternating
  runs a side: a range wider than the gap means the count is still noise. Its resident set is total
  allocation (`references/finding-cost.md#resident-set-without-collector`).

## A count holds across rounds and beside a control
`count-holds-across-rounds`

- **Rule.** Alternate a control beside the two builds, a second build of the base or the head with
  an unreached change, which must read equal to its twin, and run a second round. Quote a gap only
  where both rounds agree on its sign and size and it exceeds the control's own difference; else
  attribute it with a CPU profile of repeated in-process compiles, reading the changed functions'
  own lines, and say the whole-run count was not resolvable at that load.
- **Why.** A variant compiling the input identically moved 1.4% between two rounds, more than the
  0.4% to 1.6% gaps being read (#1333), and the golden spec's range was about 20% of its median
  with the collector on (#1304).
- **Probe.** The control's twins differ by less than the gap, in both rounds.

## A resident set read with the collector off is total allocation
`resident-set-without-collector`

- **Rule.** With `GOGC=off` nothing is freed, so the maximum resident set `/usr/bin/time -l` prints
  beside an instruction count is every byte the run allocated. Quote it as total allocation or not
  at all, and read a peak in a separate run with the collector on, or as `go test -benchmem` bytes
  where allocation is meant.
- **Why.** A 2,000-hop parameter chain read 7.9 GB with the collector off and 51 MB with the
  defaults, and a review took a collector-off figure for a memory regression (#1470).
- **Probe.** The same run with and without `GOGC=off`.

## Without an instruction counter, compare CPU time and say so
`cpu-time-without-a-counter`

- **Rule.** On a host with neither `/usr/bin/time -l` nor `perf`, run base and head alternately and
  compare the user plus sys seconds of `bash -c 'time -p <bin> compile <spec>'`, saying that is what
  was measured. A benchmark is no substitute for a claim about a spec: `go test -bench` reports wall
  clock, which load skews, and each one reads the fixtures it names.
- **Why.** A Linux host with no `perf` left a review of a cost claim no instrument (#1162).
- **Probe.** `command -v perf`, then each side's range from the alternated runs against the gap.

## Profile a fuzz worker alone, over a window past its warm-up
`profile-a-fuzz-worker-alone`

- **Rule.** `go test` refuses `-cpuprofile` beside `-fuzz`, and a test binary given both has its
  workers write the profile's file too. Profile a worker from an `init` in a scratch copy of the
  target's package that, when `os.Args` holds `-test.fuzzworker`, sleeps past warm-up and runs
  `pprof.StartCPUProfile` over a fixed window, and quote the window with the figure. Run it with
  `-test.fuzzminimizetime=0x`, as a worker the minimization bound restarts starts its window again.
  The whole search's CPU time is `references/finding-cost.md#cpu-time-without-a-counter`'s, over
  the test binary.
- **Why.** Coverage bookkeeping read 41% of `FuzzCompile`'s worker over 20 s past 15 s of warm-up,
  and 1.8% over its first 10 s; five runs given both flags each wrote a profile pprof refused
  (#1381, #1552).
- **Probe.** `go tool pprof -top <profile>` prints a `Duration` of the window.

## Read minimization out of a fuzz cost, and count its cut runs
`minimization-in-a-fuzz-cost`

- **Rule.** Compare CPU per execution with `-test.fuzzminimizetime=0x`. A share of time spent
  minimizing, read from `GODEBUG=fuzzdebug=1`, adds each `minimizing took: 0s` line times the bound
  to the lines' sum: a minimization the bound cuts logs `0s` and restarts its worker.
- **Why.** `FuzzCanonicalWords` read 340 µs an execution with default minimization and 145 µs
  without it, and a plain sum of the log read minimizing as 13% of worker time where the bound
  put it near 84% (#1385, #1552).
- **Probe.** The count of `0s` lines comes close to the worker starts past each worker's first,
  counted by a line a scratch `init` writes when `-test.fuzzworker` starts.

## Sum a share of named functions over pprof's `cum`, never `flat`
`share-of-named-functions`

- **Rule.** A share of time spent in named functions names its pprof column, and sums `cum` over
  functions none of which calls another, read from
  `go tool pprof -top -nodecount=100000 -nodefraction=0 -edgefraction=0 <profile>`: `flat` leaves
  out what pprof books to a callee inlined into the function.
- **Why.** Three coverage functions of one fuzz worker summed 47.0% `flat` and 54.4% `cum`, and a
  body quoted such a share with no column (#1381, #1592).
- **Probe.** Each share quoted names its column, and `go tool pprof -peek '<name>' <profile>` shows
  none of its functions calling another. Then
  `references/finding-cost.md#share-no-module-frame-holds`.

## Quote the samples no module frame holds, and attribute them by allocation
`share-no-module-frame-holds`

- **Rule.** Beside a share of named functions, quote the share of samples whose stack holds no frame
  of the module or its dependencies, as the runtime's. Where it is large, attribute it by an
  allocation profile of the same run (`-sample_index=alloc_space`), or by instructions retired with
  the suspected party switched off, never by CPU samples alone.
- **Why.** One `engine.Run` over the GitHub REST description booked 22.1% of CPU samples to the
  parser library and 8.4% to the module alone, with 69.2% under the runtime; its allocation
  profile put 75% of the bytes under the library (#1653).
- **Probe.** `go tool pprof -top -nodecount=100000 -nodefraction=0 -edgefraction=0 -ignore="$(go list -m -f '{{.Path}}' all | sed 's/[.]/\\./g' | paste -sd'|' -)" <binary> <profile> | grep '^Showing'`
  prints those samples and their share of the total.

## Measure a claimed cost on an input that can show it
`cost-measured-where-it-occurs`

- **Rule.** A cost a change weighs, or claims absent, is measured on an input where it can occur,
  named beside the figure: a "no cost" read on an input that cannot show one is unmeasured. For a
  fuzz bound, plant a crash only a valid document reaches, behind a clock so that both bounds meet
  it.
- **Why.** A minimization bound cut to 1 s was weighed against a less minimal reproducer on a crash
  a 3-byte input reaches. Planted past a clean compile, the crash's reproducer was 91 and 92 bytes
  at a 10 s bound and 313 and 3176 at 1 s (#1290, #1385, #1608).
- **Probe.** The figure on the named input differs between bounds or builds wherever the claimed
  cost exists.

## Price a stage after the compile from a saved document
`cost-of-a-later-stage`

- **Rule.** A count over a whole compile cannot see a stage the compile dwarfs, such as an
  `ir.Editor` write or a pass, since the compile's own spread is larger. Save the compiled document
  once, have a throwaway program decode it and run the stage, raise the repetitions until the stage
  dominates, and subtract a run that only decodes. Compare each side's range with the gap before
  quoting it.
- **Why.** On the golden spec, reading an operation came to -11.2k instructions a call over a
  compile, whose range spanned 2.09G, and 3.4k over a decode (#1165).
- **Probe.** Run the program with no stage at least three times: a range wider than the gap claimed,
  or a negative cost, means the run measured noise.

## Measure against a base the branch holds
`check-the-base-build`

- **Rule.** A build of `origin/main` holds whatever was fetched last, which can include a change
  merged minutes ago that the branch lacks. Measure against the branch's merge base, or merge
  `main` in first; `sweep.py` warns when HEAD does not hold the base. Before calling a difference a
  regression, read both builds' revisions, the head built as
  `references/finding-cost.md#build-head-where-measured` says.
- **Why.** A branch read 33% more CPU than a `main` build that had just gained another PR's
  speedup, which the branch lacked (#1131, #1125).
- **Probe.** `git merge-base --is-ancestor <base> HEAD`; on a false answer, rerun with
  `-b $(git merge-base HEAD origin/main)`.

## Build the head binary in the command that measures it
`build-head-where-measured`

- **Rule.** A binary is the tree it was built from, not the one on disk now, and two builds of one
  uncommitted tree carry the same `vcs.revision`, so no revision tells a stale head binary from a
  fresh one. Build the head in the command that measures it, each time the tree changes, and
  rebuild before profiling a cost an in-process profile does not show.
- **Why.** A head binary built before the last edit to the code under measurement read a cost on a
  union spec that a profile of the fresh tree lacked, and a rebuild matched `main` (#1700, #1701).
- **Probe.** `go build -o <bin> ./cmd/morphic && GOMAXPROCS=1 GOGC=off /usr/bin/time -l <bin> compile -- <spec>`.

## Check a cost argument for every caller of the function it is about
`cost-claims-per-caller`

- **Rule.** A claim that a cost is already paid, or a constant factor, is about the callers of the
  function it concerns: list them and check the claim for each, then profile the one it fails for
  against `main`.
- **Why.** A scan justified by the resolver making the same check held for `$ref` pointers, but a
  second caller reading discriminator mapping values made it quadratic (#774).
- **Probe.** `git grep -n '<function>('`, then time the failing caller's shape on both builds.

## Measure a cost on every arm of the switch it runs through
`cost-claims-per-arm`

- **Rule.** When a change sends a loop through a function that branches on its input's kind, one
  input measures one arm. Generate an input per arm, quote the range rather than one figure, and
  name any arm left out with the reason: reading does not find the dear one.
- **Why.** A PR read every enum member through a switch on primitive kind, and one figure, 2.1%,
  was taken for every format. Measured per format, `uuid` added 0.15% and `double` 35.45%, by
  rebuilding a constant on each call (#1191, #1205).
- **Probe.** List each arm with the input that reached it, and take each arm's instructions on both
  builds (`references/finding-cost.md#instructions-not-wall-clock`).

## Find where a small cost difference comes from by counting statements
`attribute-by-statement-counts`

- **Rule.** Where a profile of a few percent measures the machine, build both sides with
  `-cover -covermode=count -coverpkg=<the module's packages>`, run one input through each, and sum
  each block's statements times its executions per function. The counts name candidate sites; an
  instruction count on one thread with the collector off confirms each, since a statement is no
  instruction, and code outside `-coverpkg`, allocation and collection go uncounted.
- **Why.** Two profiles put an unchanged `load.Load` at 3.61 s and 4.86 s, while statement counts,
  0.01% apart over two runs of one build, named the readers whose calls grew; on another shape
  their +14% was +3.2% in instructions (#1269).
- **Probe.** Two runs of one build differ far less than the two builds.

## Time generated shapes, deep and wide, on main and the branch
`deep-generated-shapes`

- **Rule.** When a change adds a walk, index or per-position reader, time both builds on generated
  shapes no corpus holds: a spine hundreds of levels deep with a wide leaf, many parallel deep
  chains, many `$ref`s into distinct entries of one wide mapping, and many `$ref`s to one wide
  component, growing both together. Nested loops take
  `references/finding-cost.md#grow-each-dimension-alone`, scanned scalars
  `references/finding-cost.md#long-scalar-shapes`. Rerun closed cost issues whose tests the change
  deletes.
- **Why.** A pointer builder quadratic in depth passed real specs and the full gate, and three
  closed cost issues regressed with their tests deleted (#1016, #775, #777, #778). Those shapes
  read linear while references times size grew the output, which doubling one hides (#1191, #1240).
- **Probe.** Instructions retired and output bytes on each shape at n and 2n, on both builds
  (`references/finding-cost.md#instructions-not-wall-clock`).

## Generate long scalars the change itself scans or splits
`long-scalar-shapes`

- **Rule.** Generate a long scalar the change itself reads, grown alone: one string holding many
  repetitions of each delimiter or opening it scans for before one closing, and one pointer or path
  of many tokens over a node each token re-reads.
- **Why.** On #1375 (`1f38bae67` against `5b9aaebaf`), 8,000 repeated `{$request.body#/x` openings
  before one `~2}` took 44.2G instructions against 0.16G on `main`, and 250,000 `/a` tokens over a
  recursive model took over three minutes against 0.6 s (#1724).
- **Probe.** `GOMAXPROCS=1 GOGC=off /usr/bin/time -l <bin> compile -- <spec>` at n and 2n on base
  and head (`references/finding-cost.md#instructions-not-wall-clock`, dropping `GOGC=off` only where
  a generated scalar exceeds memory per `references/finding-cost.md#count-on-one-thread`).

## Grow each dimension a nested loop iterates on its own
`grow-each-dimension-alone`

- **Rule.** For a reader whose loops nest, name each dimension they iterate, such as a union's
  variants and each variant's members, and generate a shape growing each alone at n, 2n and 4n
  with the others held, beside one growing them together. A cost claim names every dimension it
  grew: widening the one a generator happens to vary reads linear while another is quadratic.
- **Why.** On #1700, tag inference read linear as its union widened, while two variants each
  pinning the same P properties cost P², which no union width showed (#1703).
- **Probe.** Instructions retired at each step on both builds
  (`references/finding-cost.md#instructions-not-wall-clock`), read as marginal growth
  (`references/cost-tests.md#marginal-growth-on-one-path`): near 4 is quadratic.

## Drive a loop that reruns a phase through many turns
`drive-a-settling-loop`

- **Rule.** When a change reruns a phase until it settles, name what makes it turn again, build an
  input forcing n turns, such as a chain of documents each named by an absolute URI, and count its
  work at n and 2n. Rerun the phase's budget sweep on an input taking more than one turn, reading
  which turn each limit cuts and what the result holds there.
- **Why.** A binder rerun until it settled cost the square of a document chain's length, and a
  budget cut in a later pass replaced a whole table with an empty one, both past two reviews
  (#1227).
- **Probe.** The work at 2n is about twice the work at n.

## Do not take main's fast failure as the baseline for a fix
`failing-fast-is-no-baseline`

- **Rule.** When a change makes a failing resolution succeed, the work `main` skipped by failing is
  now paid: time growing counts of references into one wide mapping against `main`, then the same
  keys split into narrow mappings. To profile, use a throwaway `main` package with
  `GOMAXPROCS=1`, since decoding's goroutine per node (`docs/parser-library.md#goroutine-per-node`)
  scatters a multi-threaded profile.
- **Why.** Chains through another document were quadratic in one wide mapping, while `main` failed
  each after the first and paid nothing (#763, #773).
- **Probe.** Time each layout at n, 2n and 4n; superlinear growth in the wide one alone names the
  key scan.

## Build a pointer once, never by appending in a loop
`quadratic-pointer-append`

- **Rule.** `jsontext.Pointer` is a string and `AppendToken` returns a new one, so
  `p = p.AppendToken(t)` in a loop copies the prefix at every token. Spell the pointer into one
  byte slice, or slice a prefix of an existing pointer at its n-th `/`.
- **Why.** A per-schema pointer builder allocated 112 GB on a deep schema (#1016).
- **Probe.** A `TotalAlloc` doubling test: twice the depth, under three times the bytes.

## Never escape output that is already escaped
`nested-escaping-is-exponential`

- **Rule.** A canonical key built by quoting each child's own quoted key doubles at every level.
  Length-prefix each child instead, which stays injective and linear, and pin it with a growth test
  at a shallow depth under `-timeout`.
- **Why.** A test at the nesting bound ran a binary to 21 GB before it was killed (#811).
- **Probe.** Build the key for twenty levels and assert it stays under a few kilobytes.

## Diff escape sites and size classes on a hot path
`escapes-on-hot-paths`

- **Rule.** Escape analysis is field-insensitive: storing a value in a heap slice moves its whole
  struct, and a method value on a large struct copies it into a closure. For a change to a hot
  lowering path, diff `go build -gcflags=-m` escape sites per package against `main`, and compare
  allocations and bytes per compile on both trees; a getter read through a helper takes
  `references/finding-cost.md#getter-through-a-helper-escapes`.
- **Why.** A change cost every path item mount allocations and every reference bytes, invisible to
  the allocation counts its body quoted (#591).
- **Probe.** `go build -gcflags=-m ./... 2>&1 | grep -E 'escapes to heap|moved to heap'` on both
  trees, diffed.

## Ask an inlined getter by a predicate, not through a helper returning its value
`getter-through-a-helper-escapes`

- **Rule.** A helper returning what an inlined getter builds, such as the one-element slice a
  parser's type getter makes for a one-type schema, moves it to the heap at every call. Where
  callers ask only whether a value is written, give them a predicate over the getter, and find such
  a cost by an allocation profile's diff before changing anything.
- **Why.** A helper returning a parser getter's slice allocated at every schema read; two guessed
  fixes moved nothing, and the profile's diff named the helper at once (#1217).
- **Probe.** `go tool pprof -sample_index=alloc_objects -top -diff_base=<main's profile> <head's profile>`
  over `-memprofile` runs of one benchmark on both trees.

## Range over reflect values without its iterators on a hot path
`reflect-iterators-allocate`

- **Rule.** `reflect.Value.Fields`, `Seq` and `Seq2`, and `reflect.Type.Fields`, are not inlined, so
  the loop body's closure escapes and takes loop-carried locals with it. A rewrite to them is a
  behaviour change for cost: count allocations with `testing.AllocsPerRun` and run the nearest
  benchmark on both trees.
- **Why.** A refactor to reflect iterators raised validation's allocations by more than half and
  made every walk's visitor escape (#825).
- **Probe.** `TestWalkValues_StructsAndMapsCostNoAllocation` is the form.

## Bound a reused map: `clear` never shrinks it
`clear-never-shrinks`

- **Rule.** Clearing a non-empty map costs more the more it ever held. Clear a map reused across
  collections until one fills it past a bound, then replace it, through `scratchstate.Map`, which
  `ir/irverify` and `pass` share, and a source test in each refusing any other `clear` and every
  `delete`: the map's length check reads what the last collection left, which a collection that
  deletes can hide (#1155, #1152).
- **Why.** Reuse with no bound passed every cost test, while one model listing a million names
  beside 200,000 listing two took `checkRequires` from a median of 168 ms to 622 ms (#1147, #1153).
- **Probe.** Time a million-entry collection, then many small ones, on both builds: put it first,
  or take the median of many runs where map order places it.
  `TestMap_EmptiesInPlaceUpToTheLimit` pins the bound, and
  `TestReusedMaps_AreEmptiedThroughReusedMapAlone` the `clear`s and `delete`s.
