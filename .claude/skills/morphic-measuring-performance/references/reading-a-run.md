# Reading a measured run

How to take a reading a cost claim can rest on: which builds, which counter, how many runs, and
which of them to keep. `references/finding-cost.md` says where to look for the cost. A probe
writing macOS's `/usr/bin/time -l` counts on Linux by
`references/reading-a-run.md#perf-stat-unscaled`, or with neither by
`references/reading-a-run.md#callgrind-where-no-counter`, whose emulation inflates user seconds, so
a rate takes them from a native run, and reads a peak by
`references/reading-a-run.md#peak-in-its-unit`.

## Quote instructions retired, never alone and never under your own load
`instructions-not-wall-clock`

- **Rule.** For a cost claim on a loaded machine, compare instructions retired in the process doing
  the work (`references/reading-a-run.md#count-stops-at-the-timed-process`), base and head run
  alternately, and report each side's median, spread and load at both ends, quoting a gap only
  as `references/reading-a-run.md#count-holds-across-rounds` allows. Quote allocations beside them,
  never in their place, since an allocation-free path can cost more. Run nothing else meanwhile.
- **Why.** Replacing `FieldByName` with an allocation-free field scan made `Verify` slower (#1133);
  runs alternating with the author's test runs showed a gap quiet runs did not (#1140).
- **Probe.** `go build -o <bin> ./cmd/morphic` at the merge base and head, the binaries run
  alternately (`references/reading-a-run.md#count-on-one-thread`) under `/usr/bin/time -l` on macOS,
  `perf stat` on Linux (`references/reading-a-run.md#perf-stat-unscaled`) or, with neither,
  `references/reading-a-run.md#callgrind-where-no-counter`. Exit 2, or 1 writing no document,
  measured a failure; else 1 reports findings (`docs/cli.md#exit-codes`).

## On Linux, quote `perf stat`'s unscaled count, summed over the core types
`perf-stat-unscaled`

- **Rule.** Read a Linux instruction count with `perf stat --no-scale -x, -e instructions:u`. Where
  `/sys/bus/event_source/devices/` lists `cpu_core` and `cpu_atom`, the event counts on each core
  type apart, while the process runs there: quote the sum of the two unscaled counts, as scaling
  extrapolates each over the whole run. On one core type, a running share, the fifth field, below
  100% marks a multiplexed counter: quote no such count. A rate
  (`references/reading-a-run.md#quote-a-duration-as-instructions-and-rate`) gives each type's
  share, or pins its runs to one type by `taskset -c <cpus>`.
- **Why.** Three runs of one compile summed 31.34 to 31.39 G unscaled, about 63% and 37% per type,
  where scaled sums read 47.5 to 54.0 G (#2452).
- **Probe.** On a host listing both, `perf stat -x, -e instructions:u -- true` prints a line per
  core type (#2452).

## Where neither `perf` nor `time -l` counts, count instructions with callgrind
`callgrind-where-no-counter`

- **Rule.** On a host with no `perf`, `/usr/bin/time -l` or CPU event source under
  `/sys/bus/event_source/devices/`, count with
  `GODEBUG=asyncpreemptoff=1 GOMAXPROCS=1 GOGC=off valgrind --tool=callgrind --callgrind-out-file=/dev/null <bin> <args>`,
  reading its `Collected` total; a run printing none, or exiting other than natively, gives no
  count. Quote a run doing the work less one doing none in the same binary, alternated, as
  instructions emulated in user space, not retired by hardware. Without valgrind too, take
  `references/reading-a-run.md#cpu-time-without-a-counter`.
- **Why.** A review round of #2353 left its instruction cell unreached (#2556); without the
  `GODEBUG`, 7 of 9 loaded runs hit a callgrind assertion, and `barrier`'s tests failed under it
  beside a total (#2543).
- **Probe.** `go test -c -o plan.test .` run in `emitters/plan` at `3146099`,
  `-test.run '^TestBuild_RoutesAUnionsDiscriminator$'` collected 29.63 to 29.94 M over three
  sessions and `-test.run '^$'` 6.18 to 6.32 M.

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
  out. A spec too large to hold uncollected
  (`references/reading-a-run.md#collector-off-run-held`) keeps `GOMAXPROCS=1` alone, saying so:
  its spread is then about a fifth of the median on the golden spec, so a gap of a percent or two
  needs a smaller spec. Count each side's readings before quoting a median.
- **Why.** Two builds on one spec read +2.73%, then -2.08%; pinned, the same pair read +2.06% with
  each side's range under 1% (#1205, #1210).
- **Probe.** `GOMAXPROCS=1 GOGC=off /usr/bin/time -l <bin> compile -- <spec>`, three alternating
  runs a side after each binary's first
  (`references/reading-a-run.md#first-run-of-a-batch-unread`): a gap narrower than the range is
  noise. Its resident set is total allocation
  (`references/reading-a-run.md#resident-set-without-collector`).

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

- **Rule.** With `GOGC=off` nothing is freed, so the maximum resident set beside an instruction
  count is every byte the run allocated, where the run held
  (`references/reading-a-run.md#collector-off-run-held`). Quote it as total allocation or not
  at all, and read a peak in a separate run with the collector on, or as `go test -benchmem` bytes
  where allocation is meant. Read either in its platform's unit
  (`references/reading-a-run.md#peak-in-its-unit`).
- **Why.** A 2,000-hop parameter chain read 7.9 GB with the collector off and 51 MB with the
  defaults, and a review took a collector-off figure for a memory regression (#1470).
- **Probe.** Over a spec allocating well past the runtime's floor,
  `GOGC=off /usr/bin/time -v <bin> compile -o /dev/null -- <spec>` beside the same run without
  `GOGC=off`, `-l` on macOS, `os.wait4` without `time`: the first set above the second.

## Read a peak resident set in its platform's unit
`peak-in-its-unit`

- **Rule.** macOS's `/usr/bin/time -l` prints the maximum resident set in bytes. On Linux, GNU
  `/usr/bin/time` refuses `-l`; its `-v` prints `Maximum resident set size (kbytes)`, and
  `os.wait4`'s `ru_maxrss` (`references/reading-a-run.md#cpu-time-without-a-counter`) reads the
  same figure, both in KiB: divide by 1,024 for MiB, never by 1,000 for MB.
- **Why.** The rule naming `-l` alone gave Linux no form, and the golden spec's peak of 3,450,288
  KiB, 3,369 MiB, read as kilobytes quotes as 3.45 GB (#2460).
- **Probe.** The `os.wait4` line over
  `python3 -c 'b = bytearray(200 << 20); b[::4096] = b"x" * (len(b) // 4096)'` prints a peak about
  10 MiB above 204,800 on Linux, the interpreter's own, which its version moves.

## Without an instruction counter, compare CPU time and say so
`cpu-time-without-a-counter`

- **Rule.** On a host with no `/usr/bin/time -l`, `perf` or valgrind, alternate base and head and
  compare user plus sys seconds from `os.wait4`, saying so: it reads the command and children
  it waited for to the microsecond, and their peak resident set. A benchmark is no substitute for a
  claim about a spec: `go test -bench` reports wall clock, which load skews, and each one reads the
  fixtures it names.
- **Why.** A Linux host with no `perf` left a cost claim's review no instrument (#1162); on one
  with no `/usr/bin/time` either, `time -p` read hundredths, no peak (#2499).
- **Probe.** With `command -v perf valgrind` empty,
  `python3.14 -c 'import os,sys; _,s,r=os.wait4(os.spawnvp(os.P_NOWAIT,sys.argv[1],sys.argv[1:]),0); print(os.waitstatus_to_exitcode(s), r.ru_utime+r.ru_stime, r.ru_maxrss)' <bin> compile -o /dev/null -- <spec>`
  prints exit code, CPU seconds and peak: hold each side's range against the gap.

## Quote an absolute duration as instructions retired and quiet rate
`quote-a-duration-as-instructions-and-rate`

- **Rule.** Quote an absolute duration or timeout budget as instructions retired and the rate
  measured on a quiet run (instructions per user second,
  `references/reading-a-run.md#perf-stat-unscaled` on a hybrid host), with the load at both ends.
  State a figure below a timeout as estimated from those two, never a wall-clock reading, and a CI
  time by `references/reading-a-run.md#project-ci-time-from-counts`. Time a test binary alone with
  `go test -c`.
- **Why.** On #1996 (`6630476ad`), three back-to-back runs of `openapicases.test` under load 6.4 to
  7.7 differed by 10% in wall time (6.22 to 6.88 s) while instructions agreed to 0.05%, and
  `go test` spanned 10.7 to 16.1 s (#2078).
- **Probe.** Build with `go test -c ./<pkg>` and, from `<pkg>`'s directory, run it once unread
  (`references/reading-a-run.md#first-run-of-a-batch-unread`), then three times under
  `/usr/bin/time -l` with `uptime` at both ends, reporting instructions, quiet rate and load.

## Project a CI time from instruction counts, never local wall time or a local profile's share
`project-ci-time-from-counts`

- **Rule.** Project how long a package takes on CI from its instruction count and the runner's rate,
  or from a CI run of the same package scaled by the ratio of the two builds' counts, never from
  local wall time or a local profile's share: a development machine spends a share in its system
  that the runner does not, by an amount that differs between packages.
- **Why.** A macOS profile of `compilers/openapi/e2e` gave about a fifth of its CPU to system calls
  and the allocator's page handling, which the Linux runner's did not show (#2368).
- **Probe.** The package's time on the CI run beside the projection, in the PR body.

## Measure against a base the branch holds
`check-the-base-build`

- **Rule.** A build of `origin/main` holds whatever was fetched last, which can include a change
  merged minutes ago that the branch lacks. Measure against the branch's merge base, or merge
  `main` in first (and never take a fast-failing `main` as baseline:
  `references/finding-cost.md#failing-fast-is-no-baseline`);
  `.claude/skills/morphic-verifying-changes/scripts/sweep.py` warns when HEAD lacks the base.
  Before calling a difference a regression, read both builds' revisions, the head built as
  `references/reading-a-run.md#build-head-where-measured` says.
- **Why.** A branch read 33% more CPU than a `main` build that had just gained another PR's
  speedup, which the branch lacked (#1131, #1125).
- **Probe.** `git merge-base --is-ancestor <base> HEAD`; on a false answer, rebuild the base at
  `$(git merge-base HEAD origin/main)` (or pass `-b $(git merge-base HEAD origin/main)` to
  `sweep.py`).

## Build the head binary in the command that measures it
`build-head-where-measured`

- **Rule.** A binary is the tree it was built from, not the one on disk now, and two builds of one
  uncommitted tree carry the same `vcs.revision`, so no revision tells a stale head binary from a
  fresh one. Build the head in the command that measures it, each time the tree changes, and
  rebuild before profiling a cost an in-process profile does not show.
- **Why.** A head binary built before the last edit to the code under measurement read a cost on a
  union spec that a profile of the fresh tree lacked, and a rebuild matched `main` (#1700, #1701).
- **Probe.** `go build -o <bin> ./cmd/morphic && { <bin> compile -- <spec> >/dev/null 2>&1; GOMAXPROCS=1 GOGC=off /usr/bin/time -l <bin> compile -- <spec>; }`,
  the first run unread whatever it exits
  (`references/reading-a-run.md#first-run-of-a-batch-unread`).

## Run each binary once, unread, before each batch of its counted runs
`first-run-of-a-batch-unread`

- **Rule.** Run each binary once on the command to be measured, without reading it, before each
  batch of its counted runs: on macOS a binary's first run after it is built or copied, or after
  minutes unused on a machine short of memory, counts tens of millions more instructions than its
  later runs, and a `--version` run first takes away only part. It is unmeasured on Linux's
  `perf stat`, and costs one run there.
- **Why.** On `testdata/golden/openapi/hint_positions.yaml`, fresh binaries' first counts read 37
  to 39 M above their later runs (#2360), and binaries unused twelve minutes at load 85, under
  100 MB free, 69 to 70 M (#2379).
- **Probe.** Copy the binary with `cp`, then run the measuring command three times on the copy: the
  first count is well above the rest.

## Keep a collector-off reading only from a run that held its allocation
`collector-off-run-held`

- **Rule.** A run with `GOGC=off` held what it allocated only where its maximum resident set agrees
  across one build's runs within a few percent, and with a quiet machine's run. One whose pages the
  machine reclaims reads neither total allocation nor a steady instruction count: drop it, and take
  what `references/reading-a-run.md#count-on-one-thread` gives a spec too large to hold
  uncollected, or a quieter machine later, saying which. Give the load at both ends.
- **Why.** Over six alternating golden-spec runs at load 40 to 100, the resident set fell from 4.9
  to 0.8 GB as instructions rose from 106.9 to 124.7 G; earlier runs, at 5.2 to 6.7 GB, stayed
  within 1.3% (#2368).
- **Probe.** Each kept run's maximum resident set beside its instruction count: the sets agree
  with each other and a quiet machine's run.
