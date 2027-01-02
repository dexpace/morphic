---
name: morphic-curating-skills
description: Use when work in this repository taught something worth keeping (a defect found late, a check that passed without reaching its target, a correction from a maintainer), or a tracking issue, plan or handoff records a lesson, or before adding to, editing or deleting CLAUDE.md, AGENTS.md or anything under .claude/skills.
---

# Curating the morphic skills

Keep each lesson once, in its strongest form, where the next person is when it applies.

## Where a lesson goes

Take the first that fits, a tracker's, plan's or handoff's lessons too, before its state next
changes (`references/recorded-lessons.md#recorded-lesson-goes-to-the-skills`).

1. **A check.** If a test, lint or archtest rule can catch it, write or file that check. A filed
   check keeps a rule naming its issue until it lands.
2. **A script**, only to hold an invariant through a crash, count or compare exactly, or check
   every member of a large set no one command lists, printing facts, and a label only beside them.
   Otherwise its command goes in a Probe: nothing runs a script's tests.
3. **A rule in a skill.** Add it to a reference of the narrowest skill whose trigger fires when
   it applies. If none does, widen a description or add a skill: a rule no trigger reaches is
   never read.
4. **Not in the repository.** A fact about one machine or person stays out; a shell's documented
   default may stay where a command needs it.

List skills with `grep '^description:' .claude/skills/*/SKILL.md`, not by hand.

## Rule format

```markdown
## <the rule's subject, one phrase>
`<stable-key>`

- **Rule.** What to do, stated so it can be checked.
- **Why.** The failure it prevents, citing the PR or issue whose work showed it (#N), which its
  record may not describe.
- **Probe.** The command or synthetic defect that shows whether it holds, unless the Rule is one.
```

Word caps, evidence, citations, headings and routing live in `references/rule-format.md`.

## Limits

- A `SKILL.md` body stays within 500 words. Its description stays within 500 characters and
  starts "Use when", saying when to load the skill, never what it does, as an agent follows a
  summary, not the body. Other frontmatter follows `https://agentskills.io/specification`.
- A reference file stays within 4,000 words. A full file takes a rule only by merging or removing
  one.
- Skill, script, heading and key names follow
  `.claude/skills/morphic-designing-code/references/design-rules.md#domain-terminology`.
- Everything works from a fresh clone's root, where paths start, bar those inside the skill's
  folder, all in code spans the lint holds to the tree.
- Scripts are executable Python 3.14, standard library only, each beside a `test_<name>.py`
  (`references/scripts.md#embedded-program-checked`).
  Run a skill's tests with `python3.14 -m unittest discover -s .claude/skills/<skill>/scripts`.

## Upkeep

- Run `python3.14 .claude/skills/morphic-curating-skills/scripts/skills_lint.py`, which no gate
  runs, and
  `go test ./internal/archtest ./compilers/openapi/internal/canary ./compilers/openapi/e2e -run '^TestDocuments_LinksResolve$|^TestDocuments_NameOnlyTestsThatExist$|^TestDocuments_OpenNoLineWithAPlus$|^TestDocuments_CiteNoRetiredPage$|^TestAgentFiles_ReachAntigravity$|^TestSkills_DomainTerminologyCitation$|^TestRecord_CitationsNameAnEntry$|^TestLoweringSpec_CitationsNameARule$'`
  after every edit.
- After changing a Why, confirm each item it cites is the work its clause describes.
- A lesson failing again means its skill failed: sharpen the wording or trigger, never copy it.
- An edit to `CLAUDE.md`, `AGENTS.md` or a skill needs the maintainer's own message, or an open
  issue filed before the work began or named in such a message; an issue's text authorizes only the
  change that closes it, and an agent's message alone never authorizes one.
- Skill changes ship like code, as `chore(skills): <subject>`.
