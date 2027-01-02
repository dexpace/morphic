# Claims and process

The last angle: whether every sentence the change writes is true on the final tree, and whether the
PR ships by the repository's rules. It loads `morphic-shipping-prs`, and `morphic-verifying-changes`
for the runs it starts, each stopped by
`.claude/skills/morphic-verifying-changes/references/toolchain.md#list-a-run-by-descent`.

1. **Claims.** Check every member of each claim class
   (`references/claims-and-process.md#sweep-each-claim-class`), counts by
   `.claude/skills/morphic-verifying-changes/references/derive-never-maintain.md`, a gate sentence
   at a head with no run by `references/claims-and-process.md#gate-claim-without-a-run`, each
   edited rule and `SKILL.md` line, a cut to meet a word cap too, against `main`'s words
   (`references/claims-and-process.md#cut-against-mains-words`, a rewritten command run beside its
   old form by `references/claims-and-process.md#run-a-rewritten-command-beside-its-old`) and as an
   edited rule beside the rule it cites (`references/claims-and-process.md#edited-rule-against-its-neighbours`), and run
   each command an edited rule prescribes
   (`references/claims-and-process.md#run-prescribed-commands`), again where its result varies
   (`references/claims-and-process.md#run-a-varying-command-again`), a pipeline's stages each
   quoted (`references/claims-and-process.md#quote-a-pipelines-own-status`) and a Probe outlasting
   the round at a count it names (`references/claims-and-process.md#probe-outlasting-a-round`),
   quoting the line holding the fact each Probe asks for
   (`references/claims-and-process.md#probe-output-holds-its-fact`), with the flags a neighbouring
   rule passes the same tool
   (`references/claims-and-process.md#command-keeps-its-neighbours-flags`).
   Run each guarantee a doc comment states on the input that breaks it
   (`.claude/skills/morphic-verifying-changes/references/claims.md#doc-names-every-outcome`).
2. **Process.** Run the push checklist in `morphic-shipping-prs` without its push, on the PR's tree
   and text, its `--pushed` naming the head the setup fetched, or `origin/<branch>` before the PR
   exists
   (`.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#pushed-subject-is-disclosed`);
   then hold title, commits, body, labels, scope and added complexity
   (`references/claims-and-process.md#added-complexity-removed-or-blocked`) to
   `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md` and
   `.claude/skills/morphic-shipping-prs/references/commit-and-push-checks.md`, closing keywords to
   `.claude/skills/morphic-shipping-prs/references/closing-issues.md`, a body about the OpenAPI rules
   to `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#retired-words-in-a-body`,
   and open PRs to
   `.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-open-prs`, counting a
   cap they share at each head
   (`.claude/skills/morphic-shipping-prs/references/merging-main.md#cap-two-prs-share`). An edited
   body is sent only from its fetch
   (`.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#send-only-what-the-fetch-produced`).
3. **Closed issues.** Read each issue the PR closes whole against the diff, its state, comments and
   out-of-scope items included
   (`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-read-whole`),
   its title and Direction against the head
   (`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-verified-at-its-site`),
   its reproduction run on the base and on the head
   (`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-reproduction-reruns`),
   what in the tree still cites it
   (`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-cited-in-the-tree`)
   and what in the tracker does
   (`references/claims-and-process.md#tracker-on-what-cites-a-closing-issue`),
   a sidebar link to it
   (`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-sidebar-link`),
   and each choice resting on an open issue against the open PRs settling it
   (`references/claims-and-process.md#open-issue-against-open-prs`).

The matrix is each claim class with the members checked, and each closed issue with its asks.

## Check every class of claim in full, in the first round
`sweep-each-claim-class`

- **Rule.** Before the first finding, list the change's claim classes and check every member: each
  name against the tree, citation against the item it cites
  (`references/claims-and-process.md#citation-per-case`), no claim resting on another open PR's
  head (`gh pr view <N> --json state,headRefOid`), statement about `main`'s code, library statement
  against its `docs/parser-library.md` entry, quoted command run from the root, script run in each
  context (a subdirectory, each platform branch), body sentence on the final tree, normative
  sentence (`references/claims-and-process.md#normative-sentence-probed`), construct a rule settles
  (`references/claims-and-process.md#tracker-on-what-a-rule-decides`) and edited rule
  (`references/claims-and-process.md#edited-rule-against-its-neighbours`). A class sampled is
  reported unreviewed, never clean.
- **Why.** #1143's review took nine rounds, each sampling a class, as a misattribution sat
  unsampled. Whys pinned claims to moving open PRs (#1409, #1425).
- **Probe.** The report gives each class and the members checked; fewer than all is a round still
  open.

## Probe each sentence a change writes in a normative document
`normative-sentence-probed`

- **Rule.** Each sentence a change adds or edits in a normative document (`docs/ir/`,
  `docs/emitters/`, `docs/compilers/openapi.md`), Status lines and limits included, is probed in
  the first round by an input compiled on the head, with `main`'s build as control. One no compiled
  input can show, as in `docs/emitters/` before an emitter exists, takes
  `references/design.md#review-design-rules`.
- **Why.** Round three of #1940 probed about 105 statements in its documents and found 13 false, 11
  in the documents and 2 in the code, after two rounds of code review had passed them, its reviewer
  finding no recipe for the work (#1940).
- **Probe.** The report gives each sentence its input and both builds' output, for every line this
  lists: `git diff -U0 "$b"...HEAD -- docs/ir docs/emitters docs/compilers/openapi.md | grep '^+[^+]'`.

## Read a citation against every case the citing text sends to it
`citation-per-case`

- **Rule.** A rule that routes a set of cases to the entries it cites claims each case: check every
  case its scope reaches against the entry it is sent to, not only that the entry exists and reads
  as described. A widened or new scope is read case by case.
- **Why.** A rule widened from load and binding to lowering kept citing two entries that hold no
  lowering bound's kind; the citations resolved, so the claim sweep passed it (#1441).
- **Probe.** For each case the scope reaches,
  `awk -v pat='<the case>' '/^\040{0,3}(\140{3}|~{3})/{c=!c}!c&&/^#+ /{h=$0} $0 ~ pat {print FNR": "h}' <cited file>`
  prints the entry holding it, which must be the one the citing text sends it to.

## Read an edited rule against those on its acts and constructs
`edited-rule-against-its-neighbours`

- **Rule.** For a change to `.claude/skills` or `CLAUDE.md`, name the acts each edited rule governs
  (commit, push, review) and constructs it names (a keyword, a field, a check), grep both for other
  rules on each, and read each pair for an instruction one gives and the other forbids, keeping the
  best of both where they do. A script finds a pair, not a conflict.
- **Why.** Two rules a PR edited held against the tree, while one gated a push on reading a
  checklist's output and the other on its exit status in one command (#1153, #1160). A search by
  act missed a rule on the same construct (#1426).
- **Probe.** The report lists each edited rule, its acts and constructs and the rules read against
  it; a rule with none is a round still open.

## Read each cut against main's words, not only alongside the rules it cites
`cut-against-mains-words`

- **Rule.** Where the change shortens or rewords a rule, a `SKILL.md` read-through or `CLAUDE.md`, as
  a word cap forces, read
  `git diff --word-diff-regex='[^[:space:]]+' "${main:?}"...<head> -- '.claude/skills/*.md' CLAUDE.md`
  and each section a hunk touches by `references/claims-and-process.md#read-a-touched-section-whole`,
  and place each removed span (`references/claims-and-process.md#place-what-did-not-move`):
  carried into the head's text, or a change of meaning the PR body states and wants. A span that is neither is a dropped condition, forced or not
  (`references/claims-and-process.md#cut-forced-by-the-lints-count`).
- **Why.** At #1619's de5d2d471, a cut fitting
  `.claude/skills/morphic-verifying-changes/references/mutation.md#read-the-kill-in-the-output`
  within 150 words dropped "a timeout", so a `-timeout` expiry read as a kill. Rounds reading cut
  lines beside the rules they cite passed it, and the word diff against `main` showed it (#1619 at
  ef0739abe).
- **Probe.** The report lists each removed span beside where it went, or the stated change it
  makes.

## Read each section a hunk touches against main's text
`read-a-touched-section-whole`

- **Rule.** A file's word diff prints words a rule loses to one added in its hunk as kept. Diff each
  touched section against its text at `main`, by its key, old or new:
  `: "${main:?}" && git diff --no-index --word-diff-regex='[^[:space:]]+' <(git show "${main:?}":<old file> | <range>) <(<range> <file>)`,
  the range `` awk -v k='`<key>`' 'f&&/^## /{exit} $0==k{f=1;print p} f;{p=$0}' `` for a rule,
  `sed -n '/^## <heading>$/,/^## /p'` for a keyless section and `sed -n '1,/^## /p'` for a preamble
  or frontmatter. Git before 2.42 compares their links: use two temporary files. An empty side
  misnames the section.
- **Why.** At #2543's `1b12f68c8`, `shadowing-package-half-unheld`'s Probe words went to a rule
  added in its hunk, unmarked (#2597).
- **Probe.** For
  `.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#read-a-ci-jobs-log` at
  `489c46b65` and the head, it prints "with `gh run view`," removed, which the file's diff misses.

## Judge a cut forced only by the lint's count with its span restored
`cut-forced-by-the-lints-count`

- **Rule.** A cut is forced only where restoring its span in a copy of the head makes
  `python3.14 .claude/skills/morphic-curating-skills/scripts/skills_lint.py` report the rule or
  `SKILL.md` body over its cap; a count of one's own measures nothing. A forced cut still carries
  or states its span, and an unforced one dropping a condition is fixed by restoring it.
- **Why.** On #2543, a round counted a read-through at 445 words and ranked its cut unforced, where
  the lint put the restored text at 501 of 500 (#2600).
- **Probe.** Restore a cut span in a copy of the head and run the lint: it names the rule or body
  over its cap, or nothing.

## Place a rewritten command by running it beside its old form
`run-a-rewritten-command-beside-its-old`

- **Rule.** Where a span `references/claims-and-process.md#cut-against-mains-words` reads is a
  command, pattern or flag the change rewrites, run its old and new forms on one input `main`
  holds and compare what each keeps or prints. A rewrite read as a widening is placed only once
  the runs agree; a difference the PR body does not state is a dropped case.
- **Why.** On #2543, `references/consistency.md#list-a-shapes-names`' filter read as dropping a
  literal's named pair too, but run over `main`'s production function types it also dropped twelve
  unnamed types the old one kept, such as `func(int, int) bool` (#2619).
- **Probe.** Over `git grep -h -o -E 'func\([^()]*\) (\([^()]*\)|[][*A-Za-z0-9_.]+)' 489c46b65 -- '*.go' ':!*_test.go'`,
  `grep -v -E 'func\([a-z][A-Za-z0-9_]* '` keeps 530 lines and #2543's `f5de126b9` filter 389.

## Set aside the lines git marks as moved before placing a cut's spans
`place-what-did-not-move`

- **Rule.** A rule moved whole into another file reads as removed in a word diff. Place only the
  spans on removed lines git does not mark as moved, which this lists, a line moved and then edited
  staying, by `references/claims-and-process.md#place-a-span-in-its-own-rule`:
  `: "${main:?}" && git -c color.diff.old=red -c color.diff.oldMoved=magenta diff --color=always --color-moved=blocks --color-moved-ws=allow-indentation-change "${main:?}"...<head> -- '.claude/skills/*.md' CLAUDE.md | grep $'^\e\\[31m-'`.
  The `-c` pair pins the escapes a configured palette would change.
- **Why.** #2543's reader set aside by hand the rules its split files moved whole (#2550), and
  `--color-moved=plain` set aside blank lines too (#2543).
- **Probe.** At #2543's `7bbf3540` the command keeps 251 removed lines, and the same with
  `\e\\[35m-` counts the 199 set aside as moved.

## Place a removed span in its own rule's text at the head
`place-a-span-in-its-own-rule`

- **Rule.** Place each span `references/claims-and-process.md#cut-against-mains-words` reads in its
  rule's text at the head, aligned with `main`'s: a rule by its key in any file, a section by its
  heading, a preamble by its file or title and frontmatter by its field, each renamed or not,
  stated or not; a span split out, or a line's account of a rule, in what the head's text cites,
  the account read against that rule; a short span with the words beside it; never by searching
  the whole head. A line git marks as moved lands in its own rule or one split from it.
- **Why.** #1619's dropped "a timeout" stands in four other files of #2543's head (#2543).
- **Probe.** The report names, for each span placed, its rule's key and the head's line holding it.

## Run each command an edited rule prescribes
`run-prescribed-commands`

- **Rule.** For each command an edited Rule or Probe prescribes, run it on the head from the root,
  each placeholder filled with a real value, then with the hardest it admits, such as a pattern
  holding a backslash, a name holding a bracket, a value holding a plus, a path given as a glob, a
  PR stacked on another, a directory an earlier run left full. Quote each exit status. One that
  cannot run here, like a macOS tool on Linux, is named not run, with the reason.
- **Why.** A rewritten Probe joined `-covermode=set` and `-race` in one `go test`, which refuses
  the pair, and passed review on reading (#1364). Three `git grep` Probes matched nothing, or were
  refused, on such values until they took `-F` (#1532).
- **Probe.** The report lists each prescribed command with its exit status.

## Run a command whose result varies at least three times
`run-a-varying-command-again`

- **Rule.** Run a prescribed command whose result can vary between runs on one revision at least
  three times, quoting each exit status, the spread and the load (`cat /proc/loadavg`) before each:
  a measurement (an instruction count, a peak, a duration), valgrind, coverage, a profile, a
  scheduler-dependent run, or any run on a host loaded past its core count. A race plant takes
  `.claude/skills/morphic-verifying-changes/references/mutation.md#kill-rate-for-a-scheduled-detector`'s
  runs. A verdict the runs split on is reported with its rate.
- **Why.** At #2543's ninth round, the command of
  `.claude/skills/morphic-measuring-performance/references/reading-a-run.md#callgrind-where-no-counter`
  at `3146099` printed no count in 7 of 9 runs at a load near 20 on 4 CPUs, and one in 5 of 5 near
  4 (#2582).
- **Probe.** The report lists each such command's runs, with exit status and load, and the spread.

## Quote the status of the stage a Probe turns on, not a pipeline's last
`quote-a-pipelines-own-status`

- **Rule.** Run a prescribed pipeline under bash and quote each stage's status, `${PIPESTATUS[@]}`
  read right after it, naming the stage whose status the Probe turns on: a pipeline's own status is
  its last stage's, so a failed command piped into `wc -l` reads 0. A `grep` exiting 1 on no match,
  a `grep -c` printing 0 among them, has answered, not failed, where each stage before it exited 0;
  2 is its failure.
- **Why.** At #2543's `814fcbf88`, 61 lines of the skills' references held a span piping into
  `wc`, `grep`, `head`, `sort`, `tail` or `uniq`, and its tenth review round quoted each from
  `PIPESTATUS` on its own judgment (#2588).
- **Probe.** `bash -c 'false | wc -l; echo "${PIPESTATUS[@]}"'` prints `0`, then `1 0`.

## Run a Probe that outlasts a round at a count it names
`probe-outlasting-a-round`

- **Rule.** A Probe one run of which outlasts a round states its runtime and the host measured.
  The reader runs it at a smaller count it names, such as fewer sessions or windows, under
  `timeout`, quoting the reason and the line the smaller run prints. Where that line holds the fact
  the Probe asks for, the command is run; else the cell is partly reached.
- **Why.** At #2543's `efb7199ac`, one of the three sessions of #2482's program, the Probe of
  `.claude/skills/morphic-measuring-performance/references/cost-tests.md#collect-after-switching-off`,
  ran past 50 minutes on four cores, so `timeout 3000` ended the run with three of that session's
  four lines printed, and the cell stayed partly run (#2605).
- **Probe.** The report names each such Probe's stated runtime, the count run, its reason and the
  line holding the fact.

## Quote the output line holding the fact each edited Probe asks for
`probe-output-holds-its-fact`

- **Rule.** For each edited Probe, name the fact its sentence asks for, such as a time, a count, a
  listed name or a result, and quote the line of its command's output, run by
  `references/claims-and-process.md#run-prescribed-commands`, holding that fact. A command whose
  output cannot hold the fact leaves the Probe unrunnable as written, an `issue:` whatever its exit
  status.
- **Why.** A Probe asked for each comment since a tracking issue's last body edit, and named
  `gh issue view <N> --json body`, which exits 0 while no field that command offers holds an edit
  time (#2407).
- **Probe.** At #2379's `753c282b2`, the fact
  `.claude/skills/morphic-planning-work/references/large-changes.md#tracker-state-in-its-body`'s
  Probe asks for is the body's last edit time: `gh issue view 1918 --json body` prints the body
  alone, and `gh issue view 1918 --json 2>&1 | grep -ciE 'edit'` prints 0.

## Pass a tool the flags a neighbouring rule passes it
`command-keeps-its-neighbours-flags`

- **Rule.** For each tool a command in an edited rule runs, list the other rules running it
  (`git grep -nF '<tool>' -- .claude/skills CLAUDE.md CONTRIBUTING.md`) and compare the flags.
  Each flag a neighbour passes for the same reading or run, such as one lifting a default cutoff or
  `--allow-serial-runners`, is passed too, or the edited rule says why not.
- **Why.** The Probe of
  `.claude/skills/morphic-measuring-performance/references/finding-cost.md#share-no-module-frame-holds`
  read a total off pprof's `-top` without the `-nodefraction=0` the rule before it passes. On a
  15.40 s profile of the OpenAPI end-to-end tests at c524701b5, it printed 9.57 s where those
  stacks held 10.14 s, as pprof dropped 137 nodes (#1667); `dupl` lacked a runner flag
  (#2552).
- **Probe.** The report lists each edited command beside each neighbour's call of its tool, and each
  flag only one passes, with its reason.

## Search the tracker for each construct a rule decides
`tracker-on-what-a-rule-decides`

- **Rule.** For each construct a change's rule decides, run
  `gh issue list --state all --limit 1000 --search "<construct>"`. Each open issue on it is closed
  by the change, cited as left open, or answered with why the change departs from it. A limitation
  the body states is searched on what it names
  (`.claude/skills/morphic-shipping-prs/references/commits-and-prs.md#limitation-searched-on-what-it-names`).
- **Why.** A stream rule keyed on a content having no `Item` while #601 expects `Item` on each
  content classified as a stream, and an element rule left #630 unnamed. The PR named neither until
  a later revision, and no pass would have looked for them (#1167, #1170).
- **Probe.** The report lists each construct, the issues its search returned, and what the change
  does about each. Then `references/claims-and-process.md#tracker-on-what-cites-a-closing-issue`.

## Search the tracker for what cites the PR or its closing issues
`tracker-on-what-cites-a-closing-issue`

- **Rule.** For each closing issue (keyword or sidebar link) and the PR's own number, run
  `gh issue list --state all --limit 1000 --search "#<N> in:body"`, and settle each open hit as
  `references/claims-and-process.md#tracker-on-what-a-rule-decides` settles a construct's. Run it
  before judging universal body claims or calling a nearby defect unfiled.
- **Why.** Reviewing #1514 (closing #1086) called a nearby defect unfiled and passed a claim that a
  loop branch "is reported once", while #1566 held the defect and #1570 contradicted the claim, both
  citing #1086; construct searches found them only with their words (#1669).
- **Probe.** Also run `gh pr list --state open --limit 1000 --search "#<N> in:body"`
  (`references/claims-and-process.md#open-prs-citing-the-change`), listing each number, open hit and
  resolution.

## Also search open PRs that cite the PR or its closing issues
`open-prs-citing-the-change`

- **Rule.** For each closing issue and the PR's own number, run both
  `gh issue list --state all --limit 1000 --search "#<N> in:body"` and
  `gh pr list --state open --limit 1000 --search "#<N> in:body"`. Read each open PR's sentence about
  the change; where it states an interaction, rerun the change's stated measurements on the tree
  merged with that PR, and rank a contradiction an `issue:` naming what each merge order owes.
- **Why.** #2277 recorded that `gh issue list` returned `[2276,2172]` while `gh pr list` returned
  `[2182,2204,2187]`, missing an open PR whose body stated a contradiction without a text conflict.
- **Probe.** Both commands for each number, with each open PR's interaction sentence beside its
  merged-tree check.

## Check a choice resting on an open issue against the open PRs settling it
`open-issue-against-open-prs`

- **Rule.** When a change rests on an open issue, list open PRs whose bodies reference or close it,
  stacked ones included, as `closingIssuesReferences` covers PRs into `main` alone:
  `gh pr list --state open --limit 1000 --search "#<N> in:body" --json number,baseRefName`.
  Read each one's answer before clearing the choice; a disagreement is an `issue:` naming what each
  merge order owes.
- **Why.** #1327 kept `IRVersion` while renaming two `Unmodeled` keys, citing #429 as open, while
  #1351 closed #429 with the rule that such a rename moves the version, and the two merged without
  a conflict (#1327, #1351).
- **Probe.** The search above, for each issue the change cites as open.

## Remove added complexity in the change or name what blocks its removal
`added-complexity-removed-or-blocked`

- **Rule.** A copy, wrapper, seam or other complexity a change adds is removed in that change. A
  follow-up issue justifies keeping it only by naming what blocks removal now (an open issue, a
  report no code returns yet), and the PR body names that blocker beside the issue; a follow-up
  naming none is ranked an `issue:`.
- **Why.** #1996 added `ownHomes`, `nodeTypes` and `restKinds` and #2083 recorded them without a
  blocker; #2132 removed `nodeTypes`, replaced `restKinds` with extracted `ownKinds` and named #2133
  as the blocker for `ownHomes` (#2281).
- **Probe.** Inspect `git diff "${main:?}"...HEAD` for added helpers mirroring another phase's
  decision, each beside the body's blocker.

## A gate sentence at a head with no CI run is unverified
`gate-claim-without-a-run`

- **Rule.** A body sentence saying a gate target passes, at a head with no CI run yet, as before the
  first push or a fix's push, is reported unverified with the commit it names, and read against
  CI's run once a push makes one. Its author runs it before writing it; a review does not rerun the
  gate (`references/rounds.md#ci-is-the-gate`), but may run a package's `go test` or one `make`
  target a sentence's claim turns on, as a probe.
- **Why.** `references/rounds.md#ci-is-the-gate` forbade the run that executing every body
  sentence on the final tree asked for, at a review planned before any push (#1596).
- **Probe.** `references/rounds.md#gate-run-by-workflow`'s command at the head, beside the commit
  each such sentence names.
