# Claims against reality

Every sentence in a comment, doc, commit or PR body that states behaviour is a claim to execute, not
to read — and to execute outside the case its author measured.

## Check an every, never or only claim at every site it covers
`universal-claims-enumerate-every-site`

- **Rule.** Before a comment, assertion, doc, test name or PR body states an absolute (never,
  always, only, every, no, read by nothing, validated once), enumerate each caller, return path,
  producer, position, route and input class it covers and check each; else scope it or name
  exceptions. A field's doc describes every writer; set increments take
  `references/claims.md#set-claims-diff-the-set`.
- **Why.** "Read by nothing" was written while `constraints.go` read the field, and "never reports a
  spec-level problem" over paths that do (#111, #190). A body's "a change that adds one now fails a
  test" held for no union whose branches are self-contained (#1514, #1594).
- **Probe.** List the sites mechanically (writers by `git grep`, callers, return statements,
  composition positions) and compile one input per site, reading every diagnostic.

## Diff the whole set for claims about what a set gains
`set-claims-diff-the-set`

- **Rule.** A sentence fixing a set's members or a change's increment ("grows by X", "adds X",
  "brings X in") claims the whole set without an absolute word. Diff the whole set before and after
  rather than checking only that the named member appears.
- **Why.** At #1502's `a73e1f6a7`, "grows by `KotlinEnum`" passed round 1 because `KotlinEnum`
  appeared, while diffing headers showed five added names: `KotlinEnum`, `KotlinEnumCompanion`,
  `KotlinComparable`, `KotlinArray` and `KotlinIterator` (#1773).
- **Probe.** `LC_ALL=C comm -13` over the sets before and after, each sorted by `LC_ALL=C sort`
  (`references/toolchain.md#one-collation-for-sort-and-comm`); every printed line matches the
  claim.

## Run the input a comment, doc or PR body describes before saying what it does
`probe-behaviour-claims-by-running-the-input`

- **Rule.** A comment, test comment, design sentence or PR body saying what an input does (lowers to
  X, is dropped, deadlocks, is unreachable, is order-independent) is backed by compiling or running
  that literal input, in both orders where order is claimed. Pin the observed value in a test where
  it can drift.
- **Why.** `1XY` was said to lower to an undefined range and lowered to `1XX`, a "deadlock" was a
  stack overflow, and an "unreachable" branch was reached through a merge key (#263, #229).
- **Probe.** For "unreachable", try merge keys, aliases, and inline against `$ref` positions; for
  "would fail", run the alternative.

## Check claims about specs, libraries and toolchains at the source
`external-claims-checked-at-source`

- **Rule.** A comment stating what a specification, library, Go toolchain feature or other codebase
  does is checked against its text or a probe of it, cites the section or the version read, and
  names the component that consumes the input. A parser-library behaviour is cited by its
  `docs/parser-library.md` entry.
- **Why.** Claims from memory were wrong: the yaml.v3 alias budget never fires on node decode,
  json/v2 still sat behind an experiment flag, and section numbers were wrong (#480, #525).
- **Probe.** Read the dependency at the `go.mod` version, or write a one-off probe calling it with
  the cited input.

## Test the reason a comment gives, not only its conclusion
`verify-the-stated-reason`

- **Rule.** When a comment credits a guard, call, set or value with a reason (this check
  distinguishes X, the set terminates cycles, the value is incidental), remove the cited thing and
  rerun the cited input. A right result with a wrong reason is still a defect.
- **Why.** Comments credited a redundant directory guard and justified a visited set by cycles the
  depth cap already handled (#368, #193).
- **Probe.** If the input still passes without the guard, the citation is wrong. For a named
  blocker, `git grep` the symbol; for an incidental value, list every branch that reads it.

## Run the real external tool on a synthetic input before relying on it
`probe-the-real-external-tool`

- **Rule.** When a script or check depends on a linter, jq, git output, the go command or a CI
  action, inject the construct and run the real tool from an unrelated directory as CI runs it: clean
  files, disabled linters, null arrays, colons in paths, CRLF, exported env vars.
- **Why.** nolint directives naming disabled or unknown linters passed silently, jq exited 0 with a
  shrunk set, and a setup-go bump spammed GOTOOLCHAIN warnings in every step (#367).
- **Probe.** Inject each directive or data shape in a scratch file, run the tool and the check
  against it from a different cwd, and compare their results form by form.

## Show a test reaches no network through a proxy that logs
`no-network-through-a-logging-proxy`

- **Rule.** To claim a test sends nothing, point `HTTPS_PROXY` and `HTTP_PROXY` at a local listener
  that logs and refuses every request, check it logs a `curl -x` request, run the test with
  `-count=1`, and read the log. A request to a loopback address, and a client whose `Transport` sets
  no `Proxy`, skip it, so an empty log covers neither: test that transport itself.
- **Why.** Passing offline shows nothing, as a refused request can be what a test expects: a test
  passing on `main` sent the proxy two `CONNECT`s (#1146).
- **Probe.** An injected `http.Get` logs a `CONNECT`; an injected client with a `Transport` of its own
  logs nothing and still dials out.

## Name every outcome in a function's or option's contract
`doc-names-every-outcome`

- **Rule.** A doc comment names every outcome its branches produce (each failure condition, each
  grade of a strict mode, what happens at the limit) and every input class that breaks a guarantee
  it states.
- **Why.** A lead sentence naming one outcome made live branches read as dead code, and a promise of
  order-independence left out the declaration orders that break it (#267, #269).
- **Probe.** Map each return path and switch arm to a sentence in the comment; an unmapped path is a
  finding. For a guarantee, build the worst-case input and run it.

## Make a doc, comment or PR body's headers, status lines and universals agree with its text
`doc-agrees-with-itself`

- **Rule.** Within one doc, comment, table or PR body, a status line, header, category or universal
  agrees with the rows and sentences beside it and with the invariants the doc defines. After adding
  a row or a rule, re-read its section.
- **Why.** Docs said "not yet implemented" beside rows marked landed, and filed a row that is not
  refused under the refused header (#185, #246).
- **Probe.** Re-read each header and status line against each row; grep the same input across
  sibling tables and confirm they classify it alike.

## Check claims about scripts, CI and linters against what runs
`tooling-claims-match-the-gate`

- **Rule.** A doc or comment saying what a script, CI step, linter or metric does (what it counts,
  whether it is generated, what it puts on `PATH`) is checked against the code path or a run, and a
  command a doc quotes is copied from the gate step it mirrors and run verbatim.
- **Why.** A README claimed per-package coverage where the script computed one total, and documented
  a `gofmt` form the gate does not run (#315).
- **Probe.** Run each quoted command and compare its output with the gate's; for an environment
  claim, print the environment inside a CI job.

## Check each verb, ordering word and grammar in a doc comment against the code
`doc-verbs-match-the-body`

- **Rule.** Each verb a doc comment uses (checks, records, caches, reads once, copies) and each
  ordering word (before, above) matches what the body does and how callers use it. A stated grammar
  or type rule gives the exact condition the code accepts.
- **Why.** Comments described memoization the function lacked, a check it left to callers, and a
  grammar with `digits*` where the code requires a digit (#266, #290).
- **Probe.** Read the comment verb by verb beside the body, list callers for each flow word, and
  test a stated grammar at its boundary input.

## Make every name and cross-reference in a comment or doc resolve to one visible target
`comment-references-resolve`

- **Rule.** Every identifier, test name, field name and cross-reference ("see above") in a comment
  or doc resolves to exactly one existing target visible from where it is read: no function locals
  in GoDoc, no constants from a package above, no tests that do not exist, and owner-qualified field
  names where a short one is ambiguous.
- **Why.** Comments named a test that did not exist and used `Auth` for two fields reaching opposite
  conclusions, and a design doc referenced a type it never defined (#365, #266, #3).
- **Probe.** `git grep -nw` each identifier in its package, `go test -list '<Name>' ./...` each
  cited test, and read each cross-reference's target.

## Build every code sample in a doc under its own rules and check every cited precedent
`doc-code-obeys-own-rules`

- **Rule.** Code examples in READMEs, style guides and design docs must compile and run under the
  flags and banned-construct lists the same document mandates, and any code location a doc cites as
  precedent must actually say what the doc claims.
- **Why.** Exemplars that do not compile or use the forms the guide bans teach the wrong thing, and
  a design doc prescribed a package-level mutable registry citing code that says the opposite (#760,
  #315).
- **Probe.** Extract each sample into a scratch module and build/run it with the mandated flags and
  linter; open each cited file/line and compare.

## Test a safety or neutrality argument in every direction
`prove-safety-arguments-in-every-direction`

- **Rule.** A claim that a refactor is behaviour-neutral, a mismatch fails safely, a rewrite is a
  fixed point or a sort is stable is checked in each direction it can fail: passed over, chosen and
  unknown; equal keys; each gate condition of the source. A derived gate reuses the source's result
  rather than a copied test.
- **Why.** A family chosen over the others was dropped unreported, `sort.Slice` broke a promised
  stable order, and a copied memo gate dropped a condition (#270, #379).
- **Probe.** Write one case per direction; for neutrality, run old and new over the corpus and diff
  the IR, and where a report moved, its order
  (`.claude/skills/morphic-reviewing-prs/references/correctness.md#moved-report-order`).

## A cancellation claim needs a gap probe
`cancellation-gaps`

- **Rule.** For "every walk asks the context", wrap the context so `Err` records the longest gaps
  between asks over one whole compile of a large spec. Pin each new ask with a test that counts asks
  through `ctxtest.Countdown` and cuts partway; a screen cut short takes
  `references/claims.md#cut-screen-fails-open`.
- **Why.** An allocation-bounded test passed while a lazy index walked a million nodes without
  asking (#1131).

## Check `ctx.Err()` after a cut screen before uninterruptible work
`cut-screen-fails-open`

- **Rule.** A screen or walk that honours the context answers "nothing found" when cut. Place a
  `ctx.Err()` check immediately before each call into code that reads no context, after every
  context-aware screen in the same step.
- **Why.** On #1131 (`d51028eda`), cut screens (alias weigher, node count, local-file guard)
  answered "nothing found", letting a cancelled run parse an overlay, hand an unadmitted document
  to the resolver, build on a half-prepared tree or apply an undercounted overlay action (#2286).
- **Probe.** Cancel at every check of a whole run through `ctxtest.Countdown`
  (`internal/ctxtest/countdown.go`) and assert no uninterruptible consumer ran after a cut, as
  `TestLoad_DoesNextToNothingOnceItRefusesACancel` does.

## Check 'same', 'distinct' and 'shared' claims on both sides with differing inputs
`claims-that-two-things-agree`

- **Rule.** When a comment says two traversals cover the same set, two code paths behave alike, two
  inputs share a behaviour, two derivations yield distinct results, or several input forms have the
  same effect, check each side separately, on non-fresh destinations and on inputs that differ only
  in what the derivation drops, and cite the code path for each.
- **Why.** Parity checked on one side or on a fresh value hid divergences: a populated destination
  decoded differently, URL templates differing only in punctuation collided, and one of two
  directive spellings said to act alike suppressed nothing (#264, #261).
- **Probe.** Write a two-row probe per claimed equivalence: run both paths on a pre-populated value,
  both input spellings, and a pair of inputs differing only in characters the canonicalisation
  drops; cmp.Diff the results.

## Report in a PR or commit only what was observed
`pr-claims-match-evidence`

- **Rule.** A PR body or commit reports what the final tree showed: a fix it names is in the diff; a
  mutation it cites was injected exactly, once, at the named site, with each subtest's outcome read
  under `-v`; "all routes" comes from probing each route; a match count comes with the matches read.
  One site's result is not its mechanism's, and a measured figure takes
  `references/claims.md#figure-names-its-conditions`. Edit a body once `git ls-remote` shows its
  push landed.
- **Why.** Bodies claimed unlanded fixes, "every package green" where none went red, a kill in
  subtests that passed under the mutation (#349, #135, #382, #379), a body outran a refused commit,
  and a grep count held ordinary text (#1210).
- **Probe.** Before pushing, rerun each quoted mutation and probe on the final tree and paste what
  it printed.

## A measured figure names what it was measured under
`figure-names-its-conditions`

- **Rule.** A figure a PR body or commit quotes from a measurement names its budget and method,
  such as a fuzz time, a minimization bound or a profile's window, the revision each side of it was
  measured at, and a wall-clock figure also its machine, core count and load, so a later check can
  agree or disagree with it.
- **Why.** A body gave a fuzz search's minutes with no machine or load, and another a share of time
  spent minimizing that read 77%, 90% and 84% at budgets of 5, 45 and 90 seconds (#1382, #1385,
  #1607); #1940's body mixed figures measured against different bases (#1918, #1940).
- **Probe.** Each figure in the body names those beside it; `uptime` and `nproc`, or
  `sysctl -n hw.ncpu`, give the last two.

## Cite a mutant by its literal edit
`cite-a-mutant-by-its-edit`

- **Rule.** A test plan or commit citing a mutant gives its literal edit, the text before and after
  at a named file and line, so that a reader rebuilds that mutant and no other.
- **Why.** "A leading separator injected at the `contentSchema` entry" fit `"_content"` and
  `"content_"`, which stay green, beside the `"_"` that fails the `Blob` row (#1538, #1518 at
  beb3aa08).
- **Probe.** Rebuild each cited mutant from its words alone, and get the result cited.

## Test a comment's claim of wiring, proof, a deliberate stop or a known-wrong answer
`comment-claims-held-by-test`

- **Rule.** When a comment says something propagates automatically, that a measurement proves a
  property, that a check deliberately stops at a boundary, or that a known-wrong answer is left
  in place, add a test that fails if that statement stops being true (pin the known-wrong answer in
  a row naming its issue).
- **Why.** Unenforced claims rot silently: widening a check's scope or breaking the described wiring
  leaves every test green, and a benchmark no CI job runs checks nothing (#111, #361). A heading
  naming every claim left a concurrency claim's rank open (#2572).
- **Probe.** For each such comment, make the claim false (drop the wiring, widen the scope, fix the
  known-wrong row) and confirm a test fails; if the claim depends on a benchmark, confirm a CI
  step runs it.

## Test a comment's claim of safe concurrent use both ways
`concurrency-claim-held-both-ways`

- **Rule.** When a comment a change adds or edits says values are safe for concurrent use, test it
  two ways: goroutines under `-race` making the first calls on one set of values, checked against
  a second set built alike, for a write into a handed value; and a check, through `internal/decls`,
  that the package writes no package-level variable, until #1446's analyzer refuses one.
- **Why.** The comment-claims rule's kinds left such a test unasked (#2572). A planted package cache
  raced in ten of ten runs of the concurrency rows alone and none of the package's, whose serial
  cost tests filled it first; only the declaration check failed it there (#2559's `8eaa79d1`).
- **Probe.** A planted package-level cache the first call fills reddens the declaration check; a
  planted write into a handed value, the concurrency rows under `-race`.
