# Worktrees and copies to plant in

A plant runs in a tree of its own, put back after each mutant and removed at the end. These rules
are where a plant runs, what that writes, how its tree is restored and removed, the script that
plants a list, and how a run is stopped before the next restore. Reading what a plant run prints is
`references/mutation.md`.

## Plant every temporary edit in a throwaway worktree
`plant-in-a-throwaway-worktree`

- **Rule.** Plant a mutant, instrumentation or a measurement switch in a detached worktree, never in
  your own tree: `git add` new files, then
  `git worktree add --detach <dir> $(git stash create)`, holding uncommitted work off the stash
  list. Both write the repository every checkout shares: the stash commit's objects and
  `.git/worktrees/<name>`. If that is ruled out, take
  `references/plant-worktrees.md#plant-in-an-unpacked-copy`. Run Python with
  `PYTHONDONTWRITEBYTECODE=1`. Restore it by
  `references/plant-worktrees.md#restore-however-the-run-ends`, remove it by
  `references/plant-worktrees.md#remove-the-throwaway-worktree`.
- **Why.** Restores in the working tree failed: a backup from the wrong copy (#591), one backup
  shared by two same-named files (#566), a full disk (#1141, #1143), bytecode outliving a same-size
  Python mutant (#1143), and a `git mv` plant surviving `checkout` (#1541); the rule named nothing
  it writes (#2470).
- **Probe.** In a scratch repository, `git stash create` grows `git count-objects`, and
  `.git/worktrees` holds the added worktree.

## Restore a planted worktree however its runner ends
`restore-however-the-run-ends`

- **Rule.** Stop the run (`references/plant-worktrees.md#stop-a-plant-run`), then restore with
  `git -C <dir> checkout -qf --detach <its-commit> && git -C <dir> clean -qffdx`, undoing a `git mv`
  or commit and taking ignored files: in Python from a `finally`, beside a `TERM`, `HUP` and `INT`
  handler ignoring all three, then raising, as the first two unhandled skip it; in `bash`, not
  `dash`, by `trap 'trap "" INT TERM HUP; <restore>' EXIT`. Read output as bytes or with
  `errors="replace"`. Before each plant or probe, `git -C <dir> status --short --ignored` prints
  nothing, as stops milliseconds apart can cut one short; a failed restore ends the loop.
- **Why.** A restore after the run left a timed-out plant (#2519); an ignored leftover failed the
  next run (#2543).
- **Probe.** Send a runner `TERM`, and let another's command time out: each leaves that
  `status` empty.

## Remove a throwaway worktree by its path, gone or not, and keep go's work beside it
`remove-the-throwaway-worktree`

- **Rule.** Restore, then `git worktree remove <dir>`, which refuses one still holding its plant
  (`--force` discards it) and drops a `prunable` one, its directory gone; `--force` twice drops a
  locked one, as a killed `git worktree add` leaves. Never run `git worktree prune`, which drops
  every worktree whose directory is missing, as on an unmounted disk, index and `HEAD` too. A killed
  `go test` leaves its `go-build` directory in `TMPDIR`: point `GOTMPDIR` beside the worktree, never
  inside it, and remove it.
- **Why.** A worktree deleted with `rm -rf` stayed listed (#2470); a prune lost another's index, and
  timed-out runs left 28 MB in `TMPDIR` (#2543).
- **Probe.** `git status --short` lists only your changes, `git worktree list` lacks the throwaway
  alone, and `TMPDIR` holds no `go-build` directory of the run's.

## Plant a list of Go mutants with `scripts/plant.py`
`plant-a-list-by-script`

- **Rule.** Plant Go mutants by
  `python3.14 .claude/skills/morphic-verifying-changes/scripts/plant.py [-r <rev>] <mutants.json>`,
  `-r "$(git stash create)"` holding uncommitted work, new files `git add`ed first. It keeps this
  file's rules, a signal included, `references/mutation.md#one-mutant-per-verdict`,
  `references/mutation.md#mutation-controls`' clean run and
  `references/mutation.md#mutant-run-owns-its-cache`, reruns over `./...` a survivor of a run its
  packages or args narrow unless `./...`'s clean run fails, and prints per mutant a label beside
  the facts it maps: exit status, packages passed, failing tests, a build marker, a failed clean
  run's, a `no verdict` read by `references/mutation.md`.
- **Why.** Each review wrote its own runner, and each met its own failure: a mutant that no longer
  compiled read as a build failure only where its runner looked (#2565).
- **Probe.** `python3.14 -m unittest test_plant`, run in `scripts/`, plants a mutant of each
  label in a scratch module, and signals a run mid-test.

## Plant in an unpacked copy where the repository must stay unwritten and no overlay reaches
`plant-in-an-unpacked-copy`

- **Rule.** `git worktree add` writes metadata into the repository. Where that is ruled out and
  `references/mutation.md#overlay-before-a-copy` cannot reach, unpack a copy into an empty
  directory with `git archive <head> | tar -x -C <dir>`, then `git init`, `git add -A` and a
  commit, since `git init` alone leaves `status` and `diff HEAD` nothing to compare. The copy holds
  no history, so it serves a plant alone; a review reading the branch's commits takes the clone,
  made with `git clone -n`, that
  `.claude/skills/morphic-reviewing-prs/references/rounds.md#review-without-origin` names.
- **Why.** Reviews improvised this, and one wrote the metadata its round had ruled out (#1233,
  #1235, #1238). In a copy, `subjects.py` read only the copy's own commit, and the merge of `main`
  refused unrelated histories (#1537).
- **Probe.** Plant a line in the copy: `status` names one file.

## Give each plant run at the same time a copy of its own
`one-copy-per-concurrent-plant`

- **Rule.** Plants run at the same time each take a worktree or unpacked copy of their own, beside
  their own `GOCACHE` (`references/mutation.md#mutant-run-owns-its-cache`), or go through
  `-overlay` where `references/mutation.md#overlay-reaches-the-compiler-alone` lets it reach.
  `references/mutation.md#one-mutant-per-verdict`'s check holds only in a copy no other worker
  writes: another worker can plant after it passes, and one worker's restore wipes another's plant
  mid-run. A copy's path misses the build cache
  (`references/toolchain.md#cache-reuse-from-one-path`), so each worker keeps one copy for its
  plants in turn.
- **Why.** In a scratch module, worker A checked its one plant, worker B planted in another file,
  and A's run failed both workers' tests (#2362); a fresh path recompiles every package it builds
  (#2611).
- **Probe.** Plant in two files of one copy and run both tests: each fails, though the first plant's
  check named one file.

## Stop a plant run by freezing and killing each of its processes
`stop-a-plant-run`

- **Rule.** Before the next restore (`references/plant-worktrees.md#restore-however-the-run-ends`),
  stop a plant run by `references/toolchain.md#list-a-run-by-descent`: a kill of the run's group
  alone misses each `timeout`, which moves itself and its command into a group of their own,
  leaving `go test` building or testing the tree the restore is about to change.
- **Why.** A run's group killed, `timeout` and its `sleep` lived on; a kill of `timeout` ended both
  (#1603). A check by session took `setsid` and `ps -s`, which macOS lacks (#2301).
- **Probe.** `bash -c 'set -m; bash -c "timeout 25 sleep 24 & wait" & sleep 1; kill -- -$!; sleep 1; pgrep -af "sleep 24"'`
  (on macOS, `gtimeout` from `coreutils` and `pgrep -lf`) still lists `timeout 25 sleep 24` and
  `sleep 24`, read by their arguments, as a launcher's line holds the pattern too.
