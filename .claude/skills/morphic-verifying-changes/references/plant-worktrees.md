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

- **Rule.** Restore with `git -C <dir> reset -q --hard && git -C <dir> clean -qfd`, which undoes a
  `git mv` too, from a `finally` (in a shell, `trap '<restore>' EXIT`): an exception, a bound on the
  runner's command or output it cannot decode then leaves no plant. Read that output as bytes or
  with `errors="replace"`. Before each plant, and each other probe run in the worktree,
  `git -C <dir> status --short` prints nothing, and a failed restore stops the loop.
- **Why.** A runner restoring after its run planted in `barrier/text.go`, timed its `go test` out at
  0.05 s and left the plant for the next probe run there (#2519).
- **Probe.** A runner whose bounded command times out: restoring after the run,
  `git -C <dir> status --short` names the planted file; restoring from a `finally`, nothing.

## Remove a throwaway worktree once restored, prune a gone one, and keep go's work beside it
`remove-the-throwaway-worktree`

- **Rule.** At the end, restore, then run `git worktree remove <dir>`, which refuses a worktree still
  holding its plant (`--force` discards it). A worktree whose directory was deleted stays listed, as
  `prunable`, until `git worktree prune`. A killed `go test` leaves its `go-build` work directory in
  `TMPDIR`, so a run points `GOTMPDIR` beside the worktree, never inside it, and removes it.
- **Why.** The rule said to remove the worktree and named no command, and a worktree deleted with
  `rm -rf` stayed listed (#2470); timed-out runs left 28 MB in `TMPDIR` (#2543).
- **Probe.** `git status --short` in your own tree lists only your changes,
  `git worktree list` no longer names the throwaway, and `TMPDIR` holds no `go-build` directory
  of the run's.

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
