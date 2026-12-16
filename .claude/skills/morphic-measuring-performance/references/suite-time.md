# Where a test suite's time goes

How to find where `go test ./...`, or one package's tests, spend their time and memory: by test, by
phase, and in the build before any test runs. `references/reading-a-run.md` says how to take a
reading the answer can rest on.

## Book a test binary's CPU samples to the rootmost module frame on each stack
`book-samples-to-their-test`

- **Rule.** Build the package's test binary with `go test -c`, run it from the package's directory
  with `-test.cpuprofile=<file>`, and book each sample `go tool pprof -traces <bin> <file>` prints
  to the rootmost frame of the module. A subtest's goroutine is rooted at `testing.tRunner`, so its
  closure, `TestX.funcN`, names its top-level test, or the helper that started it. Book samples
  with no module frame, garbage collection's and library goroutines', to no test and quote their
  share, which makes each test's figure a lower bound.
- **Why.** Samples with no test on their stack were 33% of `compilers/openapi/e2e`'s, 43% of
  `compilers/openapi/internal/schema`'s, 48% of `internal/harness`'s and 57% of
  `internal/archtest`'s (#2453).
- **Probe.** The sums booked to tests, and the share booked to none, add to the `Total samples` the
  trace output's header prints.

## Read the sequential phase from the top-level tests that print no `=== PAUSE`
`sequential-phase-adds-in-full`

- **Rule.** `go test` releases a package's parallel top-level tests only after every top-level
  test not calling `t.Parallel` returns, so those tests' durations add to the package's wall time
  in full. In `-test.v` output, a top-level test printing no `=== PAUSE` line ran in that phase. A
  parent's `--- PASS` duration leaves out its parallel subtests, which run inside its phase all the
  same, so a ranking of durations reads the indented lines too.
- **Why.** Non-parallel tests in `compilers/openapi/e2e`, `internal/harness` and
  `internal/harness/openapicases` held back their packages' parallel tests (#2449, #2453).
- **Probe.** A non-parallel test whose two parallel subtests each sleep 0.3 s prints
  `--- PASS: TestParent (0.00s)` above two indented `(0.30s)` lines, and the package's wall time
  counts them.

## Price the test binaries' build apart from their run
`price-the-test-build`

- **Rule.** A suite's time includes compiling its test binaries, and a package a test binary
  recompiles as a test variant is compiled again for each binary that does. Read each action's
  `CmdUser` and `CmdSys`, in nanoseconds, from `go test -debug-actiongraph=<file>`, list the
  variants a binary recompiles with `go list -test -deps <pkg>`, which prints each as
  `<p> [<pkg>.test]`, and quote the build's CPU time beside the run's.
- **Why.** After one exported change to `ir`, building the test binaries took 1,020 compile CPU
  seconds, against about 430 to compile each package once (#2448, #2453).
- **Probe.** `go list -test -deps ./ir | grep ' \['` lists the packages `ir.test` recompiles,
  `ir/irtest` among them, as it imports `ir`.

## Tell a one-goroutine test by its CPU time over its wall time, run alone
`cpu-over-wall-tells-one-goroutine`

- **Rule.** Divide a test's CPU time by its wall time, run alone (`-test.run '^TestX$'` on its
  binary from `go test -c` under `GOGC=off`), and confirm the reading in its code: a ratio near 1
  marks a test on one goroutine, which no `-parallel` value speeds, but a loaded host lowers any
  test's ratio and the collector's mark workers raise it. Read CPU time as `perf stat`'s
  `task-clock` or as `references/reading-a-run.md#cpu-time-without-a-counter` reads it.
- **Why.** Single-goroutine tests set the wall time of `compilers/openapi/e2e` and
  `compilers/openapi/internal/schema` (#2450, #2453).
- **Probe.** Where the ratio reads near 1 on a host whose load stays under its core count, the
  test's code starts no goroutine and runs no parallel subtest.

## Book the suite's allocation to its sites and tests from merged profiles
`book-allocation-to-its-test`

- **Rule.** Run each test binary alone from its package's directory with
  `-test.memprofile=<file>`, merge the profiles with `go tool pprof -proto <files> > merged.pb.gz`,
  and rank sites by `-sample_index=alloc_space` and by `alloc_objects` with `-top -cum`, every node
  kept as its Probe keeps them. Book a
  site to a test through `-traces`, as `references/suite-time.md#book-samples-to-their-test` books
  CPU. At the default `GOGC` the collector runs about once per heap's worth of allocation, so the
  volume a package allocates explains its share of samples in collection.
- **Why.** At `f9f23aebd` the suite allocated 265.1 GiB, 32.2 GiB of it in `specrules.Table`,
  rebuilt on every load (#2453, #2457).
- **Probe.** `go tool pprof -sample_index=alloc_space -top -cum -nodecount=100000 -nodefraction=0 -edgefraction=0 merged.pb.gz`
  lists every site by the bytes allocated beneath it.
