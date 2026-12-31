---
name: morphic-reviewing-prs
description: Use when asked to review a pull request, branch or commit range in this repository, before a branch's first push, right after opening a pull request here, or for a re-review of a PR's final state after new commits or a merge of main.
---

# Reviewing morphic pull requests

A review finds every flaw in round one, confirming fixes in round two. A full round runs every
angle below regardless of earlier findings, deep into the change, broad over surrounding code
(`references/rounds.md#deep-and-broad`). Each angle loads its skills and fills a matrix, each
cell holding a run or reason. Decide nothing on assumption
(`references/rounds.md#decide-on-evidence`), and each finding survives attempted disproof
(`references/rounds.md#disprove-each-finding`). Post nothing unless asked, then by
`references/rounds.md#posted-findings`.

## Angles

| Angle | Attacks | Loads |
|---|---|---|
| `references/correctness.md` | each altered output, against a consumer's due result and `main` | `morphic-verifying-changes`, the domain skill |
| `references/fidelity.md` | each touched construct, at every position and spelling, for loss | the domain skill |
| `references/determinism.md` | each result, in both orders, at every limit, on every run | `morphic-verifying-changes` |
| `references/robustness.md` | each limit, foreign call and read, with hostile input | `morphic-designing-code`, `morphic-measuring-performance` |
| `references/contract.md` | the IR, codes, CLI and Go API consumers read | `morphic-changing-the-ir`, `morphic-shipping-prs` |
| `references/design.md` | the mechanism, against the simplest correct one that scales and extends | `morphic-designing-code`, `morphic-changing-the-ir` |
| `references/reuse.md` | each addition, against what the tree or a maintained library could own | `morphic-designing-code` |
| `references/testing.md` | each changed function by input class, each test by planted defect | `morphic-verifying-changes` |
| `references/performance.md` | new work's growth and cost against `main` | `morphic-measuring-performance` |
| `references/developer-experience.md` | names, placement, comments, messages | `morphic-checking-style` |
| `references/consistency.md` | each construct and name, against the codebase's own | `morphic-checking-style`, `morphic-designing-code` |
| `references/claims-and-process.md` | every sentence the change writes, and how it ships | `morphic-shipping-prs`, `morphic-verifying-changes` |

Run them in order in one reader unless split or asked to fan out
(`references/readers.md#fan-out-an-angle-to-a-reader`); settle an inapplicable angle in one line
saying why.

## Rounds

1. **Setup**: the merged tree in a throwaway worktree, as `references/rounds.md` opens
   (`references/setup.md`).
2. **Gate**: CI's run (`references/rounds.md#ci-is-the-gate`).
3. **Angles**: the whole change in rounds one and two
   (`references/rounds.md#first-round-finds-everything`), then what moved
   (`references/later-rounds.md#later-rounds-read-what-moved`,
   `references/later-rounds.md#nit-round-checks-its-fixes`).
4. **Posted reviews**: after round one's angles (`references/rounds.md#read-standing-reviews`).
5. **Fixes** (its own PR, or asked): design each first (`references/rounds.md#design-the-fix-first`)
   and review it before it leaves (`references/rounds.md#review-own-fixes`).
6. **Report**: appended and checked before hand-off
   (`references/later-rounds.md#keep-each-rounds-report`).
7. **Next round**: from Setup when branch, base, `origin/main` or PR body moves
   (`references/rounds.md#recheck-against-final-tree`), until
   `references/rounds.md#review-ends-with-nothing-left`.

## Findings

Rank each finding `issue:`, `nit:` (a defect breaking nothing), `suggestion:` (no defect) or
`question:` (`references/rounds.md#rank-by-what-was-shown`). Where a rule names a finding's rank, as
an `issue:` asking for a sweep, that rank governs (#2546 weighs each). Fix or justify in writing
every `issue:` and `nit:` before merge, but rename each name failing
`.claude/skills/morphic-designing-code/references/design-rules.md#every-name-is-a-domain-term`. Each
finding names its angle, broken rule, file, line, run, output and smallest fix removing the class,
not the instance. A defect the change introduces, exposes or makes reachable is in scope however old
its root; a stated limitation is an `issue:` when a valid input shows head worse than base. Report
each angle's matrix and each equivalent mutant's reason.
