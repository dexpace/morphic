---
name: morphic-verifying-changes
description: Use when writing or changing a test, a verifier, a lint or archtest rule, or a script under .claude/skills in this repository, fixing a defect, claiming that a test, check or fix catches or prevents something, comparing behaviour with main, stating a count, a cost, or an every/never/only claim about the code, or before calling a change done.
---

# Verifying changes

A result holds only when something outside could disagree: a planted defect, a
probe, a `main` control, the opposite order. `CLAUDE.md`'s "Verify by executing" is the rule; this
skill is how.

Done means nothing left to find (`CLAUDE.md`), shown by `morphic-reviewing-prs`'s first round. A
defect `main` shares inside the change's mechanism is fixed or filed, no reason to stop
(`.claude/skills/morphic-reviewing-prs/references/correctness.md#better-than-main`), and a fix
goes to the type owning the broken state
(`references/sweep-every-site.md#fix-at-the-invariants-owner`).

## Probes

| Claim | Probe |
|---|---|
| test T catches defect D | plant D by `references/plant-worktrees.md#plant-in-a-throwaway-worktree` or `references/mutation.md#overlay-before-a-copy`; the output names T failing, the mutant compiled, and the clean tree passes |
| this guard or branch matters | force each side (`cond \|\| true`, `cond && false`); a test reddens for each. Coverage cannot see a side holding no statement |
| order-independent | swap the declaration order; diff the documents, and the diagnostics as a sorted multiset |
| no regression against main | `scripts/sweep.py`, against an unmerged base's head too (`references/differentials.md#sweep-against-the-unmerged-base`), or `references/differentials.md#argv-differential` for a change under `cmd/morphic`; each new probe fails on `main`, and a build with the fix broken differs |
| the fixture reaches the check | `morphic-harness` names what each oracle declined |
| a bound of N holds | `references/tests-that-bite.md#lower-a-bound-where-it-applies`; a test at N and N+1 notices |
| this test reaches no network | `references/claims.md#no-network-through-a-logging-proxy` |
| safe for concurrent use | `references/claims.md#concurrency-claim-held-both-ways` |
| lowers to X, is dropped, is refused | compile that literal input; read the IR and every diagnostic (`.claude/skills/morphic-openapi-compiler/references/lossless-and-diagnostics.md#compile-and-read-every-finding`) |
| a count, size or cost | derive it with a command and name the revision; a cost by `morphic-measuring-performance` |

## Habits

- Name tests, fixtures and checks by
  `.claude/skills/morphic-designing-code/references/design-rules.md#every-name-is-a-domain-term`.
- Before trusting "identical" or "none found", print what ran
  (`references/differentials.md#validate-the-instrument-first`).
- Read every result line: an uncompiled mutant, an unrun test and another test's panic look like
  verdicts.
- Iterate with `go test` on touched packages; finish on `make gate` or CI's run
  on the final head: `go test` is no coverage gate
  (`references/toolchain.md#coverage-per-package`), and the gate runs no race detector
  (`references/toolchain.md#race-before-done`), full schema cases
  (`references/toolchain.md#cases-before-done`) or, for a change to planning or applying writes,
  `make interrupted` (`CLAUDE.md`).

## Scripts

`scripts/sweep.py` compiles a corpus at a base and the working tree, printing what differs
(`references/differentials.md`). `scripts/plant.py` plants each mutant of a list alone
(`references/plant-worktrees.md#plant-a-list-by-script`). Neither judges the change.

## References

- `references/claims.md`: claims in comments, docs, commits, PR bodies, safety arguments.
- `references/derive-never-maintain.md`: counts, lists and copies that drift.
- `references/sweep-every-site.md`: every site and sentence a change touches.
- `references/tests-that-bite.md`: tests failing when the code is wrong.
- `references/assertions-and-reach.md`: assertions, fixtures, goldens, subtests, stability, failure
  safety, test rewrites.
- `references/checkers.md`: scanners, loaders, lint and archtest rules reaching what they claim.
- `references/mutation.md` and `references/plant-worktrees.md`: planting defects without fooling
  yourself, a plant's tree, restore and removal.
- `references/differentials.md`: controls, corpus sweeps, generated inputs.
- `references/toolchain.md`: Go versions, dependency bumps, caches, coverage, test output, ports,
  runs, shell tools.
