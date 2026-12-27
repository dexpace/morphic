# Commit contents and push checks

What a commit holds, and the local checks a commit or push runs behind before CI reads the tree.

## Gate a commit or push on each check's exit status
`gate-by-exit-status`

- **Rule.** A check meant to stop a commit or push gates it by its exit status, in one command:
  `check > log 2>&1 && git commit ...`. Never pipe a gating check into `tail` or `grep`, chain it
  with `;` or a newline, or print a length and commit on the same line: a pipeline's status is its
  last stage's, and a printed number or finding gates nothing. A check with hits to justify, such as
  an artifact grep, is read in full; the push runs behind the checks exiting non-zero on a hit.
- **Why.** Over-cap subjects and lint and archtest failures were committed past checks that printed
  them, one exiting 0 (#1007, #1005, #1046, #1141, #1147, #1153, #1402).
- **Probe.** Plant a failure the check must catch and run `<check> && echo pushed`: nothing
  prints.

## Commit only the files you meant to
`commit-only-what-you-meant`

- **Rule.** Build a command to `-o /dev/null` or a temporary path, keep probes and scratch files
  outside the tree, and read `git status --untracked-files=all` before committing. A new file under
  `<package>/testdata/fuzz/` is an input a fuzz run wrote when it failed or hung, which every
  later `go test` replays: move it out unless it is a deliberate regression seed.
- **Why.** `go build ./cmd/morphic-covergate`, the command #828 added, writes its binary into the
  working directory, one `git add -A` from a commit, as `.gitignore` ignores the `morphic` binary
  alone (#828, #2593).
- **Probe.** `go build ./cmd/morphic-covergate && git status --porcelain --untracked-files=all`
  prints `?? morphic-covergate`.

## Keep the diff to in-scope files and keep scratch notes out of the tree
`diff-contains-only-in-scope-files`

- **Rule.** Every changed path must belong to the PR's stated scope; session planning docs and
  working notes must be ignored before the first commit that would add them.
- **Why.** Plans and temporary rewrite notes were committed toward main (#5, #119).
- **Probe.** `git diff --stat origin/main...HEAD` and match each path to the PR title;
  `git diff --name-only --diff-filter=A origin/main...HEAD -- docs | grep -iE 'plan|notes|rewrite|superpowers'`.

## Probe a change to an ignore rule at base and head
`ignore-rule-both-ways`

- **Rule.** Remove an ignore rule only after confirming local tools no longer generate those paths,
  and add one only after confirming it hides nothing meant to be committed.
- **Why.** A removed `.claude/` ignore entry had to be restored (#324), and an added one had to
  become `.claude/*` with an exception before the skills could be committed (#97, #1143).
- **Probe.** For a removed `.gitignore` line, `git status --ignored` before and after. For an added
  one, `git add -A --dry-run` and `git check-ignore -v <path>` at base and head over planted paths,
  one a tool documents as committable among them.

## Build each commit of a split from whole file states, and test each
`split-into-tested-commits`

- **Rule.** When a finished diff becomes several commits, build each commit's tree from whole file
  states rather than hunk subsets, check that the last tree equals the working tree, and run vet
  and the touched packages' tests at each commit in one detached worktree
  (`references/commit-and-push-checks.md#one-worktree-for-a-split`). An exported helper
  committed before its first caller needs an `uncalledLibraryRoots` entry in `internal/archtest`, which the
  caller's commit removes. A test-first commit fails only as
  `.claude/skills/morphic-verifying-changes/references/tests-that-bite.md#test-first-against-a-stand-in`
  allows.
- **Why.** Hunk subsets applied with `git apply --unidiff-zero` produced trees that did not parse
  (#948); a helper split from its caller failed the reachability test on two trees (#1141).
- **Probe.** In one worktree, `git -C <dir> checkout --detach <commit>` for each commit, then
  `go vet` and the tests there.

## Test a split's commits in one worktree, checked out at each in turn
`one-worktree-for-a-split`

- **Rule.** `references/commit-and-push-checks.md#split-into-tested-commits` checks each commit in
  one detached worktree, `git worktree add --detach <dir> <first commit>` and then
  `git -C <dir> checkout --detach <commit>`: a worktree per commit misses the build cache, which
  keys a compile on its package's directory
  (`.claude/skills/morphic-verifying-changes/references/toolchain.md#cache-reuse-from-one-path`),
  and rebuilds the module at each.
- **Why.** During #2543's review, a worktree per commit grew `GOCACHE` to 4.4 GB within two commits,
  and one path reused let the later commits hit the cache (#2611).
- **Probe.** Under `GOFLAGS=`, as `-trimpath` keys no compile on its path, after
  `go build ./ir/irfacts` in the worktree, check out a commit leaving `ir` unchanged:
  `go build -x ./ir/irfacts 2>&1 | grep -c '/compile '` prints 0, and in a second new worktree at
  that commit a count.

## Lint the files a Go-changing branch changes before pushing
`lint-the-changed-files`

- **Rule.** Before pushing Go changes, run the pinned linter from a physical path over the branch's
  files:
  `cd -P . && make check-lint-version && golangci-lint run --allow-serial-runners --new-from-merge-base=origin/<base> --whole-files ./...`,
  gated by exit status before Upkeep's checks, `--whole-files` by
  `references/commit-and-push-checks.md#lint-whole-files`. `--allow-serial-runners` waits on the lock
  instead of refusing with `parallel golangci-lint is running` beside another worktree (`make lint`
  and `make lint-selftest` pass it too). On macOS, resolving symlinks matters: under `/tmp` or
  `/var`, `--new-from-merge-base` drops findings silently. `make check-lint-version` warns; CI
  stays the gate.
- **Why.** #1977 (`162ef1822`, rounds 4, 12) failed CI lint on new tests (#2013); concurrent
  worktrees hit `parallel golangci-lint is running` (#2411).
- **Probe.** On a throwaway branch via `cd -P`, plant `assert.True(t, x > 0)` in a test: it
  reports `testifylint` and exits 1; on a non-Go branch, `0 issues.` and exit 0.

## Lint whole files, as a function's findings sit on its `func` line
`lint-whole-files`

- **Rule.** `--new-from-merge-base` runs beside `--whole-files`, which reports every finding in a
  file the branch changes. Alone, it keeps only the findings on lines the diff adds or changes,
  while `gocognit` and `funlen` report a function on its `func` line, so an edit to the body alone
  takes it past the cap unreported. The base lints clean, so whole files add only the branch's
  findings.
- **Why.** Body-only edits raised `(*walker).object` to a cognitive complexity of 22 on #2481, and
  CI's `lint` job failed behind the push checklist's clean run (#2486).
- **Probe.** On a throwaway branch committing four nested `if`s inside the inner `for` loop of
  `joinLines` (`panicguard/text.go`), its `func` line untouched, the command without `--whole-files`
  prints `0 issues.` and exits 0; with it, `gocognit` reports `joinLines`' `func` line and it exits
  1.

## Run the coverage gate on the final tree before claiming it
`coverage-gate-on-final-tree`

- **Rule.** Every new code path ships with the test that executes it, in its own package
  (`.claude/skills/morphic-verifying-changes/references/toolchain.md#coverage-per-package`). A PR
  body says the gate holds only for a tree `make coverage` or CI ran: the exact tree pushed.
- **Why.** One uncovered statement fails CI, and a pushed tree below the gate forces a follow-up
  commit and makes the body's claim false (#22, #373).
- **Probe.** Match each coverage claim in the PR body to that run, and a statement count to the
  line `gh run view <run> --log --job <job> | grep -o 'Coverage gate passed.*'` prints, `<job>`
  from `gh run view <run> --json jobs --jq '.jobs[]|select(.name|test("coverage"))|.databaseId'`;
  a count the body keeps names its run.
