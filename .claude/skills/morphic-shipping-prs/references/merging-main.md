# Merging main into a branch

A branch that was right when its checks went green can be wrong once `main` moves, and a clean
merge says nothing about it. These rules are the ways a merge loses one side.

## Merge main before each review round and rerun what it can break
`merge-main-first`

- **Rule.** Merge `origin/main` into the branch before a review round and before calling it ready, a
  stacked branch's base first (`references/merging-main.md#merge-the-base-first`). Then build, vet,
  lint (`references/merging-main.md#lint-the-merge`) and run the whole suite on the merge,
  `internal/archtest`'s caps among it, and rerun mutants the merge can have changed
  (`.claude/skills/morphic-verifying-changes/references/mutation.md#mutation-result-outlives-unchanged-files`):
  a clean merge can fail to compile, a test or the lint, or leave a test green for a mechanism the
  merge removed.
- **Why.** After a base PR's final round stopped handing over cached bytes, a stacked PR's dedup
  test stayed green with the dedup deleted (#565, #562); a conflict-free merge failed the doc
  comment cap `main` had adopted meanwhile (#562).
- **Probe.** `git merge --no-commit --no-ff origin/main`, then `go build ./...`,
  `make vet lint lint-selftest`, `go test ./...`, and the mutants that rule leaves to rerun.

## Hold a merge to the lint before a stacked branch takes it
`lint-the-merge`

- **Rule.** A merge can break the lint alone, where a rule one side adopted meets code the other
  added. Run `make vet lint lint-selftest` on the merge, or read CI's `vet` and `lint` on the pushed
  merge, before any branch stacked on it merges it in.
- **Why.** A merge left six failing sites. `go vet` saw one, and with it fixed, build, vet and test
  passed while the lint refused the rest, four under a rule `main` had adopted, and the four
  branches stacked on it failed CI (#1437).
- **Probe.** `git merge --no-commit --no-ff origin/main`, then `make vet lint lint-selftest`, reading
  each finding beside `go vet ./...`'s.

## Merge a stacked branch's base first, as a merge of its own
`merge-the-base-first`

- **Rule.** A stacked PR lands on its base, not on `main`. Merge `origin/<base>` before
  `origin/main`, each as its own merge so a defect shows against the merge causing it, and run on
  each what `references/merging-main.md#merge-main-first` names: the push checklist sees only a
  conflict. Where the base itself conflicts with `main`, merge the base alone and leave `main` to
  the base, checking `main` with a trial merge in a throwaway tree and saying so in the body.
- **Why.** A head green alone stopped compiling once merged with its base (#1183, #1179). On #1882,
  a base conflicting with `main` in seven files would have dragged three other PRs into the child
  (#1887).
- **Probe.** `gh pr view <N> --json baseRefName --jq .baseRefName`, then
  `git merge --no-commit --no-ff origin/<base>` and `go vet ./...` before touching `main`.

## Measure a side branch's subjects before merging it into a PR branch
`measure-a-side-branch-before-merging-it`

- **Rule.** Before merging a side branch into a PR branch, run
  `python3.14 .claude/skills/morphic-shipping-prs/scripts/subjects.py --base <PR branch> N "<title>"`
  from the side branch, and reword over-length subjects there
  (`references/merging-main.md#reword-an-unpushed-commit`) before they reach the pushed branch. A
  one-commit side branch is measured with ` (#N)` appended, which a merged side commit never lands
  under, so judge its subject's length without it.
- **Why.** On #1938 (`7e3020458`), `a7fb9cebc` (74 characters) reached the branch through a
  side-branch merge that `--first-parent` reads past (#1963).
- **Probe.** In a scratch clone, put an 82-character subject on a side branch: `subjects.py` exits 1
  from the side branch before the merge and exits 0 from the PR branch after.

## Reword an unpushed commit below the tip through `git filter-branch`
`reword-an-unpushed-commit`

- **Rule.** Note the head, write the message to a file and, with a clean tree, run
  `T=$(git rev-parse <commit>) M=<its absolute path> FILTER_BRANCH_SQUELCH_WARNING=1 git filter-branch --original refs/worktree/reword --msg-filter 'if [ "$GIT_COMMIT" = "$T" ]; then cat "$M"; else cat; fi' -- <its parent>..HEAD --not origin/main && git for-each-ref --format='delete %(refname)' refs/worktree/reword | git update-ref --stdin`
  (`references/merging-main.md#filter-branch-backup-per-worktree`), and rerun `subjects.py`.
- **Why.** `--amend` reaches only the tip; `rebase -i` needs an editor (#2357). `git rebase -r`,
  `--autosquash` or not, drops a fix inside a clean merge, exiting 0; without `--not origin/main`,
  `main`'s signed commits become the branch's own (#2379).
- **Probe.** With `t() { git log --topo-order --format=%T "<parent>..$1"; }`,
  `diff <(t <noted head>) <(t HEAD)` prints nothing and `git rev-list --count HEAD --not origin/main`
  holds; that rebase makes the diff print; dropping `--not origin/main` raises the count.

## Keep a `filter-branch` backup in the worktree's own refs until the rewrite succeeds
`filter-branch-backup-per-worktree`

- **Rule.** Give `git filter-branch` `--original refs/worktree/<name>`, which no other worktree
  sees, and delete only that namespace, after `&&`, so a failed rewrite keeps its backup.
- **Why.** Worktrees share `refs/original`: another's backup there made a reword refuse, and a
  cleanup run after it with `;` deleted that backup (#2379).
- **Probe.** In a scratch repository with two worktrees,
  `git for-each-ref refs/original refs/worktree` in the second lists the same refs before and after
  a reword in the first; in the first, a run refused for an earlier backup exits 1 and keeps it,
  and a successful one leaves `refs/worktree/<name>` empty.

## When a stacked base has landed, merge its final head first
`merge-a-landed-bases-final-head`

- **Rule.** Once a stacked PR's base squash-merges and the PR retargets to `main`, merging `main`
  conflicts wherever the branch holds the base's text merged earlier. Merge the base PR's final
  head (`git fetch origin +pull/<base PR>/head:<own ref>`), then `origin/main`, titled by
  `references/merging-main.md#merge-titled-for-the-branch`; where that still conflicts at the
  base's text, take the branch's side outside the files
  `git diff --name-only <squash> origin/main` lists and `main`'s inside them, so
  `git diff HEAD^1 HEAD` holds only that diff. With no base head, take
  `references/merging-main.md#replay-own-diff-onto-main`. Then read each concept it adds by
  `references/merging-main.md#main-landed-the-concept`.
- **Why.** Merging `main` after #1331 squash-landed conflicted in 17 files, its final head in the 4
  real overlaps (#1332); on another stack, `main` past the squash drew 24 more (#1427).
- **Probe.** `git merge-tree --write-tree --name-only <head> <squash>` beside it against the base's
  final head.

## Title each merge a branch carries for that branch
`merge-titled-for-the-branch`

- **Rule.** A merge a pushed branch carries is titled for what it merges and the branch's name, as
  `Merge branch 'main' into <branch>` or `Merge the final head of #<base PR> into <branch>`. A
  merge by commit, by a ref of one's own or in a detached worktree takes `-m`: untitled, it names
  that ref, or `HEAD` for the branch.
- **Why.** A review of #1355 set up by `references/merging-main.md#merge-a-landed-bases-final-head`
  made merges titled `Merge commit 'refs/rv<session>/1354' into HEAD` and
  `Merge remote-tracking branch 'origin/main' into HEAD`, which its fixes would have pushed and a
  squash pasting every commit's message would land (#1629).
- **Probe.** `git log --merges --format=%s "origin/<base>"..HEAD | grep -E "into HEAD$|'refs/"`
  prints nothing; the push checklist's `cs` grep matches `into HEAD`.

## Replay a branch's diff onto main off an unneeded/missing base
`replay-own-diff-onto-main`

- **Rule.** To move a PR off a base it does not need, or merge one whose base head is gone, replay
  its diff onto `main` unrewritten: `git merge --no-commit --no-ff origin/main`,
  `git restore --source=origin/main --staged --worktree .` from the root, then
  `git diff --binary <base tip> <old head> | git apply --3way`, taking `main`'s side on a line
  `git blame` at the base tip shows only the base wrote. Check what the PR closes against what
  only the base delivers, retarget it, and merge it into each PR stacked on it; its checklist
  excludes the former base (`references/commits-and-prs.md#own-commits-against-the-base`).
- **Why.** #1351 left the emitter stack it needed nothing from, and stopped closing #678,
  whose second ask only #1336 met (#1351).
- **Probe.** `git diff --stat origin/main HEAD` then lists every file the PR changes, no other.

## Find out what a grown parameter carries before filling it in
`grown-parameter-carries-something`

- **Rule.** When a conflict comes from a signature growing a parameter on `main`, find what the
  parameter carries and who else passes it before choosing a value; then mutate the resolution and
  confirm a test fails.
- **Why.** Passing `nil` for a new parameter compiled and passed the suite while it dropped a
  co-declared keyword the diagnostic still said was kept (#363).
- **Probe.** `git grep -n '<callee>(' origin/main` for every caller and what each passes.

## Sweep what main added against a type the branch changed
`merged-code-using-a-changed-type`

- **Rule.** A type change that keeps compiling draws no conflict, so code `main` added meets it only
  in the merge. After each merge, rerun on the merged tree the sweep each type change of the branch
  calls for: for a value field turned pointer, the comparison sweep of
  `.claude/skills/morphic-evolving-ir/references/ir-lessons.md#pointer-field-ends-value-equality`.
- **Why.** Merging `main` into #1370 brought in #1656's `*a == *b` over hints whose `Wrapped` the
  branch had made a pointer; build, vet, archtest and the goldens passed the merge (#1677).
- **Probe.** `git diff origin/main...HEAD -- '*.go' ':!*_test.go'` shows each type the branch changed.

## Read the normative text before changing a test the merge breaks
`norm-main-adopted`

- **Rule.** When a merge fails a test another PR added, read that PR's normative text before
  touching the expectation: `main` may have adopted a rule the branch now breaks.
- **Why.** A rule reported one defect under two codes after `main` made one code the rule for every
  string, and adding the second code to the test was the wrong fix (#549, #539).
- **Probe.** `git log origin/main -S'<test name>'` names the PR, on a clone deepened by
  `.claude/skills/morphic-verifying-changes/references/toolchain.md#deepen-a-shallow-clone-first`;
  read its normative text.

## Reuse what main landed for the concept the branch adds
`main-landed-the-concept`

- **Rule.** After a merge, search the helpers and predicates the landed PRs added for the concept
  the branch adds, and reuse one rather than keep a second spelling of it.
- **Why.** A branch kept its own predicate beside one #549 had landed for the same concept, which
  also covered a case the branch's missed (#551).
- **Probe.** `git diff <merge-base> origin/main -- '*.go' | grep '^+func'`, then grep the result for
  the concept's vocabulary.

## Read what main wrote into a conflict before dropping it
`read-the-side-you-discard`

- **Rule.** In each conflict, read `main`'s side before discarding it: it can hold the evidence
  against the branch's premise. Diff a base PR's squash against the commit a stacked branch was
  built on.
- **Why.** The side a stacked PR's conflict would have dropped held a comment, written in the base
  PR's later rounds, refuting the claim the branch deleted a test row for (#554).
- **Probe.** `git diff <merge-base> origin/main -- <conflicted file>` before resolving.

## Carry main's intent, not only its hunks
`replay-intent-not-hunks`

- **Rule.** For every conflicted file, read `main`'s whole patch for it and decide per hunk whether
  it is mechanical or a change of behaviour to carry over; a rejected hunk means the branch deleted
  that code, not that `main`'s change does not apply. Where `main` landed an overlapping design,
  take `main`'s design, and say in the merge and PR bodies wherever the branch departs from it.
- **Why.** A merge kept the branch's rewritten test and dropped the widening `main` had made to it,
  and the merge compiled and passed (#837, #811); a branch merging two landed designs took both
  rather than its own (#1034, #1009, #1038).
- **Probe.** `git diff <merge-base> origin/main -- <file>` for each conflicted file.

## Reread what the branch says about a PR the merge brought in
`reread-what-cites-a-merged-pr`

- **Rule.** After a merge, reread each sentence the branch adds that cites a PR the merge brought
  in, against that PR as it landed: the sentence was written against the PR as it was then.
- **Why.** A Why said two issues never appeared in #1167, true of the revision #1170 quotes and
  false of the merge, which named both (#1169).
- **Probe.** `git diff origin/main...HEAD | grep -n '^+.*#<N>'` for each PR the merge brought in.

## Confirm a merge commit has both parents
`merge-commit-has-two-parents`

- **Rule.** Merge with `git merge --no-commit --no-ff`, create any branch before merging, and check
  the parents before pushing. Without `--no-commit` a merge that meets no conflict commits by
  itself, so fixups committed after it under a merge message make a single-parent commit; creating
  or switching a branch mid-merge drops the merge state. While the commit is local, redo the merge.
- **Why.** A branch created during a resolved but uncommitted merge recorded the merge with one
  parent (#724).
- **Probe.** `git rev-list --parents -n1 HEAD` lists the branch's head and `main`'s.

## Fold and compare against a recorded base, not a moving one
`recorded-base`

- **Rule.** `origin/main` is whatever any worktree of the repository fetched last. Fold commits
  onto the merge base recorded before anything moved, and compare with `main` in a detached
  worktree, never by stashing: the stash is shared by every worktree.
- **Why.** A fold onto a just-fetched `origin/main` reverted #870 in silence (#878); a pop applied
  another worktree's stash (#966, #475).
- **Probe.** `git diff --stat origin/main...HEAD`, read from the merge base, lists only files the
  branch changed; a two-dot diff against `origin/main` also lists what `main` gained since.

## Build a trial merge as a worktree of a commit of the merged tree
`trial-merge-by-commit-tree`

- **Rule.** Build a trial merge by SHA, without copying the merge into a fresh repository:
  `t=$(git merge-tree --write-tree <head> <pr head>) && git worktree add --detach <dir> "$(git commit-tree "$t" -p <head> -p <pr head> -m trial)"`,
  which a conflict stops. A conflicting pair that must be read together is built from the caller's
  directory,
  `git worktree add --detach <dir> <head> && git -C <dir> merge "$(git rev-parse <pr head>)"`,
  then resolved and committed in `<dir>`;
  `references/merging-main.md#trial-merge-without-an-identity` gives both forms' commits an identity.
- **Why.** Copying 14 merges out by `git archive`, `git init` and `git add -A` took 47 minutes; this
  form trial-merged all 27 open PRs in about a minute (#1532, #1542). PRs each claiming the next
  version conflicted in the version files, leaving such pairs no tree (#1819, #1846).

## Give a trial merge's commits an identity where git has none
`trial-merge-without-an-identity`

- **Rule.** Git writes no commit without a committer identity, and a trial merge writes one by
  `commit-tree`, or by the `merge` of a conflicting pair and the commit resolving it. Where
  `git var GIT_COMMITTER_IDENT >/dev/null 2>&1` fails, run each as
  `git -c user.name=trial -c user.email=trial@example.invalid …`: any identity serves a commit
  thrown away.
- **Why.** With no identity configured, `commit-tree` exited 128 on
  `fatal: unable to auto-detect email address`, as the review setup's merges did (#2514).
- **Probe.** In a scratch repository with `HOME` an empty directory and `GIT_CONFIG_NOSYSTEM=1`,
  `git var GIT_COMMITTER_IDENT`, `commit-tree`, the `merge` and the resolving `commit` each
  exit 128. With the `-c` pair, `commit-tree` and the `commit` exit 0, and a conflicting `merge`
  exits 1 at its conflicts.

## Confirm a trial merge by both its parents before reading a result
`trial-merge-happened`

- **Rule.** Build each trial merge by `references/merging-main.md#trial-merge-by-commit-tree`, then,
  from the worktree that built it, confirm both parents with
  `test "$(git -C <dir> rev-parse HEAD^1 HEAD^2)" = "$(git rev-parse <head> <pr head>)"` before
  reading a result, as a failed step leaves `<dir>` missing, at `<head>` with its merge unfinished,
  or holding an earlier merge, of another `<pr head>` or of an earlier `<head>`. Remove `<dir>` once
  read.
- **Why.** A loop over the open PRs printed `ok` while every merge of another worktree's
  `FETCH_HEAD` had ended in `fatal` (#1210). Run inside `<dir>`, a `<head>` of `HEAD` names the
  trial's own commit, so the confirm runs where the build did.

## Trial-merge the open PRs after a change they may not survive
`trial-merge-open-prs`

- **Rule.** A change that removes or renames a target, file or identifier other open PRs may name,
  alters what every file of a kind must hold, such as a golden, or adds a package or a whole-tree
  check, trial-merges each, before and after, runs on each merged tree what
  `references/merging-main.md#trial-merge-runs-its-checks` names, and reads its conflicts by
  `references/merging-main.md#trial-merge-reads-what-the-head-adds`. `git merge-tree` reports
  conflicts, not failures, and GitHub's flag names no culprit.
- **Why.** Resolving a conflict over a removed make target would have kept the gate pointing at it
  (#828, #836, #503). A line every conformance golden gained merged cleanly with PRs adding goldens
  and failed on each (#1181, #1191, #1192), as an archtest rule over every package did with a PR
  adding two (#1556).
- **Probe.** `git merge-tree --write-tree --name-only <head> <pr head>` per open PR.

## Run each kind's checks in the trial merge's own tree
`trial-merge-runs-its-checks`

- **Rule.** On each merged tree `references/merging-main.md#trial-merge-happened` confirms, build
  and run there, never a binary built from another tree: `git grep` each removed name; for goldens,
  `go test ./compilers/openapi/e2e ./cmd/morphic-census ./emitters/plan/e2e`; for an added
  package or archtest rule, `go test ./internal/archtest`; for an analyzer,
  `go vet -vettool=<tool> <changed packages>`; for a skill edit,
  `references/merging-main.md#trial-merge-lints-the-skills`.
- **Why.** A test binary built from one head flagged three open PRs for a package one of them
  exempts, and rebuilt in that PR's merged tree its test passed (#1311, #1556).
- **Probe.** Each result names the merged commit and the command run in it.

## Read a trial merge's conflicts against the open PR's own with main
`trial-merge-reads-what-the-head-adds`

- **Rule.** A PR drifted from `main` conflicts with any head, so only the files a head adds to the
  PR's conflicts with `main` are the change's. Where a conflict leaves no merged tree, search the
  PR's added lines for each removed name, `git diff "origin/main...<pr head>" | grep '^+'`, and
  report that no test ran on that merge; a claim needing a tree takes
  `references/merging-main.md#claim-on-the-other-heads-tree`.
- **Why.** Twelve of 26 open PRs conflicted with a head, each conflict their own with `main`, and
  none left a tree to test (#1583).
- **Probe.** With
  `c() { git merge-tree --write-tree --name-only "$1" "$2" | sed '1d;/^$/,$d' | sort; }`,
  `comm -23 <(c <head> <pr head>) <(c origin/main <pr head>)` prints what the head adds.

## Run a joint claim on the other PR's head where its own conflicts leave no tree
`claim-on-the-other-heads-tree`

- **Rule.** Where another PR's own conflicts with `main` leave no merged tree and a joint claim
  needs one, apply the head's diff to the files the claim reads onto that PR's head, as
  `references/merging-main.md#replay-own-diff-onto-main` replays one:
  `git diff --binary "origin/main...<head>" -- <files> | git apply --3way`. Run the claim there and
  report the tree as that PR's head, not `main`. Unmerged paths take
  `references/merging-main.md#resolve-a-claims-apply-conflict`; where nothing applied, take
  `references/merging-main.md#failed-apply-without-markers`.
- **Why.** #2171's body stated a count with #2187 merged in, whose own conflicts with `main` left no
  tree, while #2171's files applied cleanly to #2187's head (#2366).
- **Probe.** At #2187's head `12624a768`, with #2171's head `5ef173cc6`,
  `d=pass; git diff --binary 4a7a384c9...5ef173cc6 -- $d ":!$d/*_test.go" | git apply --3way` exits
  0, staging only files under `$d`, the directory `passes` was then.

## Resolve a joint claim's conflicted apply by hand only where it is mechanical
`resolve-a-claims-apply-conflict`

- **Rule.** Where a joint claim's apply (`references/merging-main.md#claim-on-the-other-heads-tree`)
  exits 1 leaving unmerged paths, which `git diff --name-only --diff-filter=U` lists, resolve by
  hand each whose resolution is mechanical, as
  `.claude/skills/morphic-reviewing-prs/references/rounds.md` resolves and reports a merge's,
  `git add` it and run the claim there. Where one is a design choice, `git reset -q --hard` and
  report that no test ran.
- **Why.** The joint-claim rule gave a step for a diff that applies and one that applies nothing,
  none for one stopping on a conflict, whose file then holds both sides between markers (#2379).
- **Probe.** After the conflicting apply `references/merging-main.md#failed-apply-without-markers`
  probes, `git diff --name-only --diff-filter=U` lists a file holding `<<<<<<<`, and nothing once
  it is resolved and added.

## Read a failed `git apply --3way` with nothing unmerged as nothing applied
`failed-apply-without-markers`

- **Rule.** On a conflict, `git apply --3way` exits 1, leaving conflicted files unmerged and
  applying the rest. Where the tree lacks a file the diff touches, it exits 1
  (`error: <file>: does not exist in index`) and applies nothing, so a check reads the other head
  alone. Where it exits nonzero and `git diff --name-only --diff-filter=U` prints nothing, nothing
  applied: `git reset -q --hard` and take
  `references/merging-main.md#apply-the-other-diff-onto-the-head`.
- **Why.** At #2187's head `12624a768`, lacking three of a skills diff's files, the apply exited 1
  with an empty `git status`, and the skills lint passed (#2379).
- **Probe.** In a scratch repository, a two-file diff applied onto a commit deleting one exits 1,
  and `git status --porcelain` and `git diff --name-only --diff-filter=U` print nothing; onto a
  conflicting one, both list the conflict.

## Apply the other PR's diff onto the head where the head's applies nothing there
`apply-the-other-diff-onto-the-head`

- **Rule.** Where the head's diff applies nothing onto another PR's head
  (`references/merging-main.md#failed-apply-without-markers`), apply onto the head the other PR's
  files the claim reads, test files included where it reads test names, bar those its own
  conflicts with `main` touch, and run the claim, reporting the tree as the head holding them,
  or, where nothing applies, that no test ran.
- **Why.** #2379's diff applied nothing onto #2187's `12624a768`, which lacked three of its files;
  without #2194's test files, its documents named missing tests (#2379).
- **Probe.** At #2379's `963b839e4` on `main`'s `4a7a384c9`,
  `git diff --binary "origin/main...<other head>" -- .claude CLAUDE.md docs compilers/openapi/e2e internal/archtest '*_test.go' $(git merge-tree --write-tree --name-only origin/main <other head> | sed '1d;/^$/,$d;s/^/:!/') | git apply --3way`
  exits 0 for #2194's `b309c9c06` and #2187's `12624a768`, Upkeep's checks passing, and
  failing without `'*_test.go'`.

## Run the skills' Upkeep checks on each trial merge of a skill edit
`trial-merge-lints-the-skills`

- **Rule.** A change editing a skill runs on each trial merge every check the Upkeep section of
  `.claude/skills/morphic-curating-skills/SKILL.md` runs after an edit: a word cap is shared across
  open PRs and neither a conflict check nor a test reads it, and a skill can name a test or heading
  another open PR renames.
- **Why.** Two PRs each under a skill's body cap merged with no conflict at 512 words against 500,
  which would have failed the second to land on nothing in its own change (#1219). The skills'
  links and test names moved from the lint to an archtest run Upkeep names beside it (#2381).
- **Probe.** Each of those checks on each tree `references/merging-main.md#trial-merge-happened`
  builds and confirms.

## Count a cap two open PRs share by net change at each head and on their trial merge
`cap-two-prs-share`

- **Rule.** When a change brings a capped type or file within what another open PR adds, count the
  net, added less removed, at each open PR's head and on their trial merge, rather than trusting a
  clean merge: methods per type under `internal/archtest`'s cap, a `SKILL.md` body, a function's
  length. Of two that each pass alone, the one leaving headroom is preferred.
- **Why.** Two PRs each brought `schemactx.Context` (then `lowering.Ctx`) to 20 methods against a
  cap of 20, merged clean pairwise, and held 21 together (#1191, #1227).
- **Probe.** `git grep -hE '^func \([[:alnum:]_]+ \*?Context\) ' <ref> -- 'compilers/openapi/internal/schemactx/*.go' | wc -l`
  at each head and on the trial merge.
