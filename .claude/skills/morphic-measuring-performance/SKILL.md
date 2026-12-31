---
name: morphic-measuring-performance
description: Use when changing code in this repository for speed or memory, writing or changing a cost, allocation or scaling test or a benchmark, sizing a timeout or projecting CI time, asking where a test suite's or a package's time or memory goes, or stating that a change is faster, cheaper, linear, allocation-free, lowers a peak or costs nothing on the common path.
---

# Measuring performance in morphic

The styleguide ranks performance second, after correctness, so a cost claim is held like any other:
measured, against `main`, and in the build the gate runs.

## Claim → measure

| Claim | Measure |
|---|---|
| faster or cheaper | instructions retired on one thread, base and head built and run alternately, the median and range of each (`references/reading-a-run.md#instructions-not-wall-clock`) |
| a cost through a function that switches on kind | the same on an input per arm, quoted as a range (`references/finding-cost.md#cost-claims-per-arm`) |
| a stage after the compile is cheap | a throwaway program over a saved document, less a run that only decodes (`references/finding-cost.md#cost-of-a-later-stage`) |
| no cost on the common path | the same on a spec of the old shape small enough to hold uncollected, the golden spec only for a large effect (`.claude/skills/morphic-reviewing-prs/references/performance.md#price-common-path`) |
| linear in the input | count steps through a budget (`references/cost-tests.md#count-work-not-wall-clock`) at n, 2n and 4n and assert the marginal growth (`references/cost-tests.md#marginal-growth-on-one-path`) |
| allocation-free | `testing.AllocsPerRun` under `-covermode=set` and under `-race`, the fewest of single runs (`references/cost-tests.md#count-in-the-gates-build`); a map reused to get there, timed on one huge collection before many small ones (`references/finding-cost.md#clear-never-shrinks`) |
| an optimization holds | a counting seam the test reads, since an optimization changes no output (`references/cost-tests.md#counting-seam-for-optimizations`) |
| bounded on any input | generated shapes, deep and wide, on both builds (`references/finding-cost.md#deep-generated-shapes`), each dimension a nested loop iterates grown alone (`references/finding-cost.md#grow-each-dimension-alone`) |
| a cost weighed, or claimed absent | an input where it can occur (`references/finding-cost.md#cost-measured-where-it-occurs`) |
| a fuzz worker's cost | the worker profiled alone past warm-up with minimization off, and a share spent minimizing with its cut runs counted (`references/finding-cost.md#profile-a-fuzz-worker-alone`, `references/finding-cost.md#minimization-in-a-fuzz-cost`) |
| a duration or a timeout budget | instructions retired and the quiet rate, the load at both ends (`references/reading-a-run.md#quote-a-duration-as-instructions-and-rate`) |
| a peak lowered, or what it holds | its floor under falling `GOMEMLIMIT` values (`references/finding-cost.md#live-data-under-a-memory-limit`) |
| a share of named functions | pprof's `cum`, over functions none of which calls another, beside the share no module frame holds (`references/finding-cost.md#share-of-named-functions`, `references/finding-cost.md#share-no-module-frame-holds`) |

## Habits

- Name each benchmark, counter and seam by
  `.claude/skills/morphic-designing-code/references/design-rules.md#every-name-is-a-domain-term`.
- Run nothing of your own beside a measurement, and quote each side's spread with its median.
- Measure against a base the branch holds (`references/reading-a-run.md#check-the-base-build`),
  and build the head in the command that measures it
  (`references/reading-a-run.md#build-head-where-measured`).
- Plant the defect a cost test names: a quadratic loop, an uncharged step, an eager render.

## References

- `references/cost-tests.md`: cost tests and benchmarks: counting work, memo lengths, marginal
  growth, part bounds, allocations (instrumentation, profiles), seams, renders, process-wide
  counters, collection, write boundaries.
- `references/finding-cost.md`: where cost hides: claims, later stages, fuzz workers, profile
  shares, callers, switch arms, generated shapes, settling loops, fast-failing baselines, peaks'
  live data, appends, escapes, reflect iterators, reused maps.
- `references/reading-a-run.md`: taking a reading: builds, counters, runs, controls, units,
  durations.
- `references/suite-time.md`: a suite's time and allocation by test, phase, goroutine and build.
