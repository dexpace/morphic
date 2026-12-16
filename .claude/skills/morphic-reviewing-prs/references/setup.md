# Round setup

What the setup opening `references/rounds.md` rests on: the ref it adds the worktree from, the
commits it pins, the identity its merges commit under, the clone it reviews in where it must, and
the other checkouts it looks for first.

## Build the review from a ref no other fetch replaces
`review-head-in-own-ref`

- **Rule.** Add the worktree from the PR's head fetched into a ref only your session names, or `$h`
  where the setup lists unpushed commits, never from `FETCH_HEAD`, which another fetch replaces.
  Before any merge its `HEAD` is the commit it was added from, and after the merges both
  `--is-ancestor` checks exit 0. "Already up to date" from both merges marks a wrong fetch only when
  the first check fails, as a head holding `main` prints it too.
- **Why.** A worktree added at `FETCH_HEAD` after the PR's fetch held `main`'s head, and the merge
  of `main` printed "Already up to date" (#1464); a correct no-op printed the same and failed a
  check by both parents (#1605).
- **Probe.** `git rev-parse HEAD` in the worktree, beside
  `gh pr view <N> --json headRefOid --jq .headRefOid`, or `git rev-parse "$h"`.

## Pin main's and the base's commits, as every worktree shares their refs
`pin-main-for-the-round`

- **Rule.** A remote-tracking ref, as `refs/remotes/origin/main`, is one across a repository's
  worktrees, so another session's fetch moves it and its deletion fails a read. The setup pins what
  it fetched, `main` as `$main` and the base as `$b`, which every later read of the round takes and
  the report's first line names. Where other sessions share the repository and a tool reads
  `origin/main` itself, as `subjects.py` does, review in the clone
  `references/rounds.md#review-without-origin` makes.
- **Why.** A fetch in one worktree of a clone moved `origin/main` in another, and a deletion there
  failed its merge, as it did a setup's merge of `origin/$base` with `main` the base (#1590);
  `subjects.py` exits 2 on `main` under another name (#1403).
- **Probe.** After the setup's fetch, delete `refs/remotes/origin/main` from a second worktree: its
  merges and checks still exit 0.

## Give the setup's merges a committer identity where git has none
`setup-merges-need-an-identity`

- **Rule.** Before the setup's fetch, run `git var GIT_COMMITTER_IDENT >/dev/null`. Where it fails,
  git writes no commit, so run each of the setup's merges as
  `git -c user.name=<name> -c user.email=<email> merge ...`, naming the identity, which #2547
  settles, the merge will carry once the round's fixes push it. A trial merge, thrown away, takes
  any identity
  (`.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-without-an-identity`).
- **Why.** With no identity configured, the setup's first merge for #2512 stopped at
  `fatal: unable to auto-detect email address`, exit 128, leaving the worktree at the PR's head
  with `main` unmerged; reviewing #2322 met it again, as `scripts/env-setup.sh` sets none (#2514).
- **Probe.** In a scratch repository, with `HOME=$(mktemp -d) GIT_CONFIG_NOSYSTEM=1` and `EMAIL`
  unset, `git var GIT_COMMITTER_IDENT` and a merge that is no fast-forward each exit 128, and the
  merge given `-c user.name=r -c user.email=r@example.invalid` exits 0.

## Clone with no checkout a switch would keep
`clone-with-no-checkout`

- **Rule.** A clone that goes on to another commit, for a review or a simulated run, is made with
  `git clone -n`: a first checkout converts line endings by the attributes of the branch it starts
  on, and a switch to a commit holding the same blob keeps the conversion, which `git status` shows
  only where the switch lands in the clone's second, so the Probe's `cmp` is the check.
- **Why.** With `eol=crlf` asked for a golden on the starting branch alone, a clone switched to
  `main` held the golden converted, `git status` empty and `TestGolden_HintPositions` failing,
  where a `-n` clone passed (#1599); switched in the clone's second, `status` printed
  ` M golden.txt` (#2596).
- **Probe.** After a switch, `cmp` a file the starting branch's attributes convert against the same
  file in a `-n` clone.

## Check that no other checkout holds work on the PR's branch
`branch-held-elsewhere`

- **Rule.** Before the setup's fetch, look for another checkout on the PR's branch:
  `git worktree list | grep -F "[<head ref>]"`. Where one holds commits its remote lacks
  (`git -C <dir> log --oneline origin/<branch>..HEAD`), read them before reviewing and ask who owns
  the branch before pushing, and before each push
  `git merge-base --is-ancestor origin/<branch> HEAD` confirms nothing moved the remote meanwhile.
- **Why.** A second worktree on #1269's branch held eight unpushed commits fixing three inputs whose
  cost grew with the square of their size, which the setup never led to (#1269).
- **Probe.** `git worktree list`, read before the fetch.
