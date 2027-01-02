# Large changes

Rules for a change that closes several issues or builds a whole feature, in three runs: those for
any such change, from `references/large-changes.md#measure-the-family-first`; those for one built in
slices or parallel parts, from `references/large-changes.md#review-each-slice-as-it-lands`; and
those for several pull requests at once, from
`references/large-changes.md#one-owner-per-shared-fact`. A rule of an earlier run holds in the later
ones.

## Measure the family before designing its fixes
`measure-the-family-first`

- **Rule.** Where the issues cluster in one package or mechanism, measure the family whole before
  designing a fix for any one of them: a generated differential over every spelling and position of
  one meaning, or a count of the code reading the shared input; a family building a package takes
  `references/large-changes.md#measure-a-new-package-by-its-premises`. Where one structure produces
  them, design the change to that structure.
- **Why.** A design for 41 schema-composition issues, in six slices challenged before any was
  built, was overtaken two days later by a measurement of the whole family: of 3,825 keyword ×
  target × position × version groups, 2,047 lowered differently across spellings of one meaning,
  and the changes after it closed issues of the family by that model (#1918, #1991, #1996).
- **Probe.** The design quotes the measurement's command and its count at a named revision.

## Measure a family that builds a package by its premises and its consumers
`measure-a-new-package-by-its-premises`

- **Rule.** A family building a package no code reads yet has no spelling to compare and no reader
  to count. Measure each premise its API rests on with a command and its result, and table each
  consumer issue against each member of the API it will call, read from the issues' drafted
  signatures, as `references/large-changes.md#sweep-consumers-before-recommending` asks.
- **Why.** #2137's steps built package `emitters`, which held no Go file. Probing its premises, such
  as `jsontext.Value.Canonicalize` passing `[1]` unchanged, and tabling its consumers changed two
  decisions against the documents: the emit stage kept a registry query, and a target's findings
  are checked on every run (#2510).
- **Probe.** The design quotes each premise's command and result, and the table.
  `git ls-tree --name-only 54c7ec4b4 emitters/ | grep -c '\.go$'` prints 0: nothing to count.

## Read every consumer against every mechanism before recommending a design
`sweep-consumers-before-recommending`

- **Rule.** Before recommending one design among several, list every consumer the design reaches
  against every mechanism it touches, read the document each cell names, search closed issues for a
  recorded decision on each mechanism, and read `docs/prior-art.md` and
  `docs/reference-learnings.md` for a verdict on the idea. A cell left unread is named beside the
  recommendation.
- **Why.** A recommendation for the emitter foundation, made on a third of `docs/emitters`, changed
  once every consumer was read: one of its claims was false, one of its pieces broke a design rule,
  and a decision the tracker had recorded went unseen (#2214).
- **Probe.** The recommendation lists its consumer × mechanism cells, each read or named unread.

## Write a design when its change is next, against a recorded base
`design-against-its-base`

- **Rule.** Write a design when its change is next to be built, and record the commit it was
  checked against. Before building, re-check each finding whose files `main` has changed since. A
  design written earlier, on a base still moving, is input to the next design, never its truth.
- **Why.** Asked to move faster, the work before #1918 started every remaining design at once on
  bases still moving; twenty were never built, and #1918 had to read them as "input, never truth"
  (#1918).
- **Probe.** The design names its commit, and each finding resting on a file that
  `git diff --stat <recorded>..origin/main -- <the design's files>` lists was re-checked after it.

## Search the tracker again right before a design's build
`re-search-the-tracker-before-the-build`

- **Rule.** Right before the build starts, rerun each tracker search the design made, for issues
  opened since in the family it closes; each one found joins the design, with its decision made,
  or is named outside it with the reason.
- **Why.** A design's tracker search ran once, before review rounds spanning days, and nothing asked
  for it again before the build (#2349).
- **Probe.** `gh issue list --state all --limit 1000 --search "<term> created:>=<the search's date>"`
  per term the design searched, each result named in the design.

## Make each decision in the design, before the build
`decisions-made-before-the-build`

- **Rule.** A design states each decision as made. A builder who finds one wrong on real input
  stops that part and reports the input, the observed and the expected result, and the options;
  the design's author decides, and the design records the answer before the part is built on. A
  builder changes no decision inside its build.
- **Why.** Nine builds under #1918 found the design's expectation wrong on real input, and what a
  builder should do then went through three versions during the work; builders of #2098 then
  changed or overturned decisions inside their own builds (#1918, #2098).
- **Probe.** Each departure from the design names its report and the decision recorded for it.

## Word a decision that orders, selects or ranks so that it yields one result
`order-or-choice-yields-one-result`

- **Rule.** A decision that orders, selects or ranks is stated as a function a builder can compute:
  a total key with its tie-break. Its acceptance is an input with more than one candidate whose
  expected result the wording alone decides, since "the document states the order" passes on every
  wording.
- **Why.** "Try a base's subtypes most derived first, then by type ID" read as a sort by depth or
  as a topological order, which on `Pet ← Cat ← Kitten` beside `Pet ← Dog` try `Kitten` or `Dog`
  first, so a payload both admit decodes as a different type under each (#2320).
- **Probe.** For each such decision, write its two most natural readings and the input telling them
  apart; the text excludes one.

## Cite the design with capped counts at handoff, and probe returned claims
`handoff-points-at-the-design`

- **Rule.** A task handed to another session cites the design's section rather than restating it,
  and states every count as a cap, never a floor. A returned "Breaking: none" or "not checked" is a
  claim the design's author probes before relying on it.
- **Why.** A test author's task contradicted the design it restated, a verifier asked for "at least
  sixty" mutants made 343 and filled a 49 GB build cache, and two builds of #1940 returned Breaking
  sections a later pass had to correct (#1918, #1940).
- **Probe.** Each number in the task reads as a maximum, and each section it builds from is cited,
  not copied.

## Change a decision in every record that states it, at once
`changed-decision-updates-every-record`

- **Rule.** When a decision changes, update at once every record that states it: the design, the
  tracker's body, each task statement handed on, and the pull request's body, read by
  `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#reread-prose-after-a-redesign`.
- **Why.** A decision moved #988 into #1937, but the design's header still said it stayed open, so a
  reviewer turned its closing line into `Related: #988` and the next round restored it (#1937).
- **Probe.** A grep of each record for the old wording prints nothing: the design's file,
  `gh issue view <tracker> --json body`, and `gh pr view <N> --json body`.

## Route each out-of-task defect to its mechanism's owner with a number or reason
`found-issue-goes-to-its-mechanism`

- **Rule.** A report names each defect it saw outside its task with an issue number or a written
  reason, and the issue goes to the change that owns its mechanism, by the tracker's routing table
  where it has one: the change that found it only when it owns that mechanism. Three new issues in
  one merged change's own mechanism mean its design missed the mechanism, which
  `references/large-changes.md#measure-the-family-first` then measures.
- **Why.** Before #1918, issues found were left for later; at least six reports during it left a
  defect unfiled; and a reviewer of #1940 named a gap in the review skill and filed nothing
  (#1918, #1940).
- **Probe.** Each report lists every defect it saw outside its task, each with an issue number or a
  reason.

## Record a deferred finding by symbol, and clear it before its files move
`deferred-finding-by-symbol`

- **Rule.** Record each finding deferred past a merge by its symbol and the code it quotes, never by
  a line number, and land its cleanup before another change touches its files.
- **Why.** The nits deferred from the reviews of #1937, #1938 and #1940 were recorded by file and
  line; of the 23 files they cite, 20 have changed since #1938 merged and two are gone, so each
  nit has to be found again (#1944).
- **Probe.** `git diff --name-only <recorded>..origin/main -- <the files the findings cite>` prints
  nothing before the cleanup lands.

## Keep a tracker's state in its body
`tracker-state-in-its-body`

- **Rule.** A tracking issue's current plan and state live in its body: update the body in place,
  from a fetched copy, by `gh issue edit <N> --body-file <file>`, never by a comment alone, which
  leaves the reader to assemble the state from history. A comment carries only one issue's closing
  evidence or what `CLAUDE.md` asks one for, such as a re-rank's reason, and the body says whatever
  of it the state needs.
- **Why.** #1918's progress update, begun as a comment, moved into the body at the maintainer's
  request (#1918), and the Probe read the re-rank comment `CLAUDE.md` asks for as a breach (#2306).
- **Probe.** `gh issue view <N> --json body` alone gives the latest state; each comment after the
  body's `lastEditedAt`, as
  `gh api graphql -f query='{repository(owner:"dexpace",name:"morphic"){issue(number:<N>){lastEditedAt comments(last:100){nodes{createdAt body}}}}}'`
  prints, gives one issue's closing evidence or answers `CLAUDE.md`.

## Review each slice as it lands, the foundation first
`review-each-slice-as-it-lands`

- **Rule.** Hold a change built in slices to one mechanism family. Review each slice when it is
  built, by `morphic-reviewing-prs` over that slice's diff, and the foundation slice before
  anything is built on it. The pull request's own review still reads the whole change.
- **Why.** #1940 was built in nine slices and only the first had a reviewer before the whole review,
  whose first round found ten defects in code two verifiers and two structure passes had passed
  (#1918, #1940).
- **Probe.** Each slice's commits, `git log --first-parent --format='%h %s' <base>..<head>`, have a
  review report naming them.

## Plan each slice's `uncalledLibraryRoots` entries, and land a generic export with its first caller
`slice-plan-roots-and-generic-exports`

- **Rule.** A plan built in slices names, per slice, the `uncalledLibraryRoots` entries of
  `internal/archtest` it adds for an export whose caller lands later and those it drops when that
  caller lands, as `TestReachability_OnlyTestsReachNoFunction` refuses an entry a binary reaches.
  Each generic export lands in the slice of its first caller that is not generic: rooting one panics
  the analysis (#2624). Its commits follow
  `.claude/skills/morphic-shipping-prs/references/commit-and-push-checks.md#split-into-tested-commits`.
- **Why.** #2138's first draft put the generic `options.Decode` a slice ahead of
  `plan.DecodePolicy`, its first caller that is not generic, and left every `uncalledLibraryRoots`
  removal to the last slice; a review of the draft found both (#2618).
- **Probe.** `go test ./internal/archtest -run TestReachability_OnlyTestsReachNoFunction` passes on
  each slice's head; with `DecodeLayer` of `emitters/options` added to `uncalledLibraryRoots` it
  prints `panic: ForEachElement called on type containing *types.TypeParam`.

## Agree in the design on what parallel parts share, and diff it at integration
`parts-agree-on-what-they-share`

- **Rule.** Where parts are built in parallel, the design names one owner for each name, diagnostic
  code, option and file two parts touch, and each integration diffs the parts at the points they
  share before merging them.
- **Why.** Two side branches of #1937 each added the same diagnostic code, and #1938's integration
  met a test both sides had rewritten (#1937, #1938).
- **Probe.** `git diff --name-only <base>...<part>` for two parts shares only files the design names
  with an owner, and a grep of each part's added lines for the other's new codes and names prints
  only the owner's.

## Take one version row for parallel parts, at integration
`one-version-row-at-integration`

- **Rule.** Parts built in parallel toward one pull request share the one `IRVersion` after their
  base's, and integration keeps one `generations` row and one history entry saying what every part
  changed, by `.claude/skills/morphic-evolving-ir/references/ir-lessons.md#version-collisions`.
- **Why.** #1937's parts each held a row for 0.68.0, which integration had to make one (#1937).
- **Probe.** After integration, `grep -o 'version: "[0-9.]*"' ir/irversion_test.go | sort | uniq -d`
  prints only the versions repeated by design.

## Give each fact several pull requests share one owner
`one-owner-per-shared-fact`

- **Rule.** Before pull requests in neighbouring areas start, the plan names one owner for each
  field, diagnostic code, option and file two of them read or write; the others build on the
  owner's branch or wait for its merge, and none copies the owner's file.
- **Why.** Pull requests in neighbouring areas settled shared questions apart, each defect hidden
  until both were built, and #1809 and #1819 each copied a file from #1813 byte for byte (#1918,
  #1809).
- **Probe.** For each pair of the plan's open pull requests, `git diff --name-only origin/main...<head>`
  shares only files the plan names with an owner.

## Record another contributor's pull request on a shared fact, and leave it its author's
`another-contributors-pull-request`

- **Rule.** The plan's owner and joint-review rules bind its own pull requests. Another
  contributor's open pull request reading or writing a fact the plan touches is named in the plan
  and in each touching pull request's body, with the fact; the plan assigns it no owner, does not
  wait on, edit or build on it unasked, and whichever merges second takes the other's change by
  `.claude/skills/morphic-shipping-prs/references/merging-main.md#merge-main-first`.
  `.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-open-prs` still holds
  where its conditions do.
- **Why.** The owner and joint-review rules spoke only of a plan's own pull requests, leaving an
  overlap with someone else's unrecorded or coordinated unasked (#2351).
- **Probe.** Per open pull request,
  `gh api --paginate 'repos/{owner}/{repo}/pulls/<N>/files' --jq '.[].filename'` lists its files,
  which `--json files` cuts at 100; the plan and each touching body name each one touching the
  plan's files.

## Review together the pull requests that touch one fact
`review-together-what-touches-one-fact`

- **Rule.** A plan's pull requests that read or write one fact are reviewed on their trial merge
  before either lands, or become one: reviewed apart, a defect only their merged build shows passes
  both.
- **Why.** A review of eleven open pull requests found defects only their merged build showed,
  hidden in another merge order (#1809, #1810, #1813), and the merge train found more (#1840 with
  #1819, #1846 with #1833).
- **Probe.** For each pair of the plan's open pull requests reading or writing one fact, the
  angles run on a worktree of their trial merge, confirmed by
  `.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-happened` and built by
  `.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-by-commit-tree`: in
  its conflict form for a pair still conflicting once each has taken `main`
  (`.claude/skills/morphic-shipping-prs/references/merging-main.md#merge-main-first`).

## Assign no queued IRVersion in a multi-PR plan ahead of merge
`no-version-ahead-of-the-merge`

- **Rule.** A plan of several pull requests assigns none of them an `IRVersion`: each branch takes
  the version after its base's, and the one merging second moves, by
  `.claude/skills/morphic-evolving-ir/references/ir-lessons.md#version-collisions`, so a change
  of merge order renumbers no pull request before its own merge.
- **Why.** Versions assigned down a merge queue were renumbered at each change of order: #1809 held
  0.47.0 when first reviewed and merged at 0.60.0, and a script was written only to resolve the
  conflicts (#1809, #1918).
- **Probe.** `grep -nE '0\.[0-9]+\.[0-9]+' <the plan>` prints no version assigned to an open pull
  request.
