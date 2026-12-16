"""Tests for removed_spans.

Run: python3.14 -m unittest discover -s .claude/skills/morphic-reviewing-prs/scripts
"""
import os
import re
import subprocess
import sys
import tempfile
import unittest
import unittest.mock
from pathlib import Path

import removed_spans

SCRIPT = Path(__file__).resolve().parent / "removed_spans.py"
SKILL = ".claude/skills/demo/SKILL.md"
MOVED = ".claude/skills/demo/references/moved.md"
RULES = ".claude/skills/demo/references/r.md"

BASE = {
    SKILL: """---
name: demo
description: Use when testing the removed spans script.
---

# Demo

Read the rules in order.

## Rules

- `references/r.md`: the rules, `references/r.md#old-key` among them.
""",
    MOVED: """# Moved

Rules that move.

## Lose a line
`lose-line`

- **Rule.** This rule keeps its first line where it is.
  Its second line, long enough for git to mark as moved, goes to another rule.

## Move me whole
`move-me`

- **Rule.** This rule moves to another file unchanged, all of its words kept in place, so that git
  marks every one of its lines as moved.
""",
    RULES: """# Rules

What the rules hold.

## Run with a bound
`run-bounded`

- **Rule.** Run each probe with a timeout and quote its exit.
- **Why.** A probe ran forever (#1), as `references/r.md#split-me` says.

## Split me
`split-me`

- **Rule.** Hold the first case. Hold the second case too.
- **Why.** Both broke (#2).

## Old name
`old-key`

- **Rule.** Keep the old wording.

## Pass a flag
`pass-flag`

- **Rule.** Run git diff --word-diff on the file.
""",
    "CLAUDE.md": """# CLAUDE.md

## Rules

```bash
# a comment, not a heading
```

Keep every word.
""",
}

HEAD = {
    SKILL: BASE[SKILL].replace("the removed spans script", "the script")
    .replace("the rules, `references/r.md#old-key`", "each rule, `references/r.md#new-key`"),
    MOVED: BASE[MOVED].split("\n  Its second")[0] + "\n",
    RULES: """# Rules

What the rules hold.

## Run with a bound
`run-bounded`

- **Rule.** Run each probe and quote its exit.
- **Why.** As `.claude/skills/demo/references/r.md#split-me` says, a probe ran forever (#1).

## Split me
`split-me`

- **Rule.** Hold the first case, and `references/r.md#second-case` the next.
- **Why.** Both broke (#2).

## Hold the second case
`second-case`

- **Rule.** Hold the second case too.

## Old name
`new-key`

- **Rule.** Keep the old wording.

## Pass a flag
`pass-flag`

- **Rule.** Run git diff on the file.
  Its second line, long enough for git to mark as moved, goes to another rule.

## Move me whole
`move-me`

- **Rule.** This rule moves to another file unchanged, all of its words kept in place, so that git
  marks every one of its lines as moved.
""",
    "CLAUDE.md": BASE["CLAUDE.md"].replace("every", "each"),
}

# Each line the script prints for the change above, bar the summary, worked out from the fixture
# by hand: a span is a run of a unit's words its head does not keep in place, matched only by a
# run of three words in a row in its own head unit's leftover words or a rule that unit cites, a
# shorter span counting the base words beside it. "Hold" is left, as the cited rule holds it with
# neither of its base neighbours.
SPANS = [
    f"{SKILL}:3 frontmatter description -> {SKILL}:3 frontmatter description",
    '  :3 "removed spans" left: "removed spans"',
    f"{SKILL}:10 ## Rules -> {SKILL}:10 ## Rules",
    '  :12 "the rules, `references/r.md#old-key`" left: "the rules, `references/r.md#old-key`"',
    f"{MOVED}:5 `lose-line` -> {MOVED}:5 `lose-line`",
    '  :9 "Its second line, long enough for git to mark as moved, goes to another rule." left: '
    '"Its second line, long enough for git to mark as moved, goes to another rule." (moved line)',
    f"{RULES}:5 `run-bounded` -> {RULES}:5 `run-bounded`",
    '  :8 "with a timeout" left: "with a timeout"',
    f'  :9 "as `references/r.md#split-me` says." found at {RULES}:9',
    f"{RULES}:11 `split-me` -> {RULES}:11 `split-me`",
    '  :14 "Hold" left: "Hold"',
    f'  :14 "second case too." in `second-case` at {RULES}:20',
    f"{RULES}:17 `old-key` -> none at the head",
    '  :17 "## Old name - **Rule.** Keep the old wording." left: '
    '"## Old name - **Rule.** Keep the old wording."',
    f"{RULES}:22 `pass-flag` -> {RULES}:27 `pass-flag`",
    '  :25 "--word-diff" left: "--word-diff"',
    "CLAUDE.md:3 ## Rules -> CLAUDE.md:3 ## Rules",
    '  :9 "every" left: "every"',
]


KILLS = ".claude/skills/demo/references/k.md"
KILLS_TEXT = """# Kills

## Read a kill
`read-kill`

- **Rule.** A package `FAIL` with no test above it (an `os.Exit`, a timeout), and what
  `references/k.md#limit-ended` names, is no verdict.

## A limit ended the run
`limit-ended`

- **Rule.** A run that exits 124 is no verdict.
- **Why.** A `timeout 5 go test` on a hanging test exited 124, and a panic printed a `FAIL` alone.
"""


def run_git(repo: Path, *args: str) -> str:
    env = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@example.com",
           "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@example.com"}
    return subprocess.run(["git", *args], cwd=repo, env=env, check=True, capture_output=True,
                          text=True).stdout


def write(repo: Path, files: dict[str, str]) -> None:
    for path, text in files.items():
        (repo / path).parent.mkdir(parents=True, exist_ok=True)
        (repo / path).write_text(text)


def counts(repo: Path) -> tuple[int, int, int]:
    """The removed and moved lines claims-and-process.md#place-what-did-not-move's own command
    prints, and the plain word diff's removed segments, as the fixture holds no "[-" of its own."""
    colours = run_git(repo, "-c", "color.diff.old=red", "-c", "color.diff.oldMoved=magenta", "diff",
                      "--color=always", "--color-moved=blocks",
                      "--color-moved-ws=allow-indentation-change", "main...topic", "--",
                      ".claude/skills/*.md", "CLAUDE.md").split("\n")
    kept = sum(line.startswith("\x1b[31m-") for line in colours)
    moved = sum(line.startswith("\x1b[35m-") for line in colours)
    plain = run_git(repo, "diff", "--word-diff=plain", "--word-diff-regex=[^[:space:]]+",
                    "main...topic", "--", ".claude/skills/*.md", "CLAUDE.md")
    assert "[-" not in "".join(BASE.values()) + "".join(HEAD.values()), "no marker is content"
    return kept + moved, moved, plain.count("[-")


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.repo = Path(self.dir.name) / "repo"
        self.repo.mkdir()
        run_git(self.repo, "init", "-q", "-b", "main")
        write(self.repo, BASE)
        run_git(self.repo, "add", "-A")
        run_git(self.repo, "commit", "-q", "-m", "base")
        run_git(self.repo, "switch", "-q", "-c", "topic")
        write(self.repo, HEAD)
        run_git(self.repo, "add", "-A")
        run_git(self.repo, "commit", "-q", "-m", "head")

    def run_script(self, *args, environment=None, cwd=None):
        return subprocess.run([sys.executable, str(SCRIPT), *args], cwd=cwd or self.repo,
                              capture_output=True, text=True,
                              env={**os.environ, **(environment or {})})

    def summary(self, changed: int, absent: int, whole: int, part: int, left: int) -> str:
        removed, moved, segments = counts(self.repo)
        return (f"removed_spans: main...topic: {removed} removed lines, {removed - moved} not "
                f"moved, {moved} marked moved, {segments} word-diff segments; {changed} units "
                f"changed, {absent} not at the head; spans: {whole} matched whole, {part} matched "
                f"in part, {left} left")

    def test_each_span_prints_by_its_rule_and_where_its_words_are(self):
        done = self.run_script("main", "topic")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout.splitlines(), SPANS + [self.summary(7, 1, 2, 0, 8)])

    def test_a_renamed_key_is_found_by_its_new_name_and_cited_by_it(self):
        # The rename finds old-key's rule by its new key, and a citation of old-key is the same word
        # as one of new-key, so the SKILL.md span keeps only the words it lost.
        done = self.run_script("--rename", "old-key=new-key", "main", "topic")
        self.assertEqual(done.returncode, 0, done.stderr)
        renamed = [line if ":12 " not in line else '  :12 "the rules," left: "the rules,"'
                   for line in SPANS if "`old-key` ->" not in line and "Old name" not in line]
        self.assertEqual(done.stdout.splitlines(), renamed + [self.summary(7, 0, 2, 0, 7)])

    def test_a_dropped_span_whose_words_a_cited_rule_holds_apart_is_left(self):
        # #1619's cut: "a timeout" leaves a rule whose cited rule holds "A `timeout" as a command,
        # beside neither of the span's base neighbours, so no word is matched.
        write(self.repo, {KILLS: KILLS_TEXT})
        run_git(self.repo, "add", "-A")
        run_git(self.repo, "commit", "-q", "-m", "kills")
        write(self.repo, {KILLS: KILLS_TEXT.replace("`os.Exit`, a timeout)", "`os.Exit`)")})
        run_git(self.repo, "commit", "-q", "-am", "cut")
        done = self.run_script("HEAD~1", "HEAD")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn('  :6 "a timeout)," left: "a timeout),"', done.stdout.splitlines())

    def test_the_counts_match_the_rules_own_commands(self):
        removed, moved, segments = counts(self.repo)
        # The fixture moves a whole rule and one line, and removes a segment opening "--", which
        # porcelain prints as a line opening "---".
        self.assertGreater(moved, 5)
        self.assertIn("\n---word-diff", run_git(self.repo, "diff", "--word-diff=porcelain",
                                                "--word-diff-regex=[^[:space:]]+", "main...topic"))
        last = self.run_script("main", "topic").stdout.splitlines()[-1]
        self.assertIn(f"{removed} removed lines, {removed - moved} not moved, {moved} marked "
                      f"moved, {segments} word-diff", last)

    def test_head_defaults_to_HEAD_and_the_range_reads_from_the_merge_base(self):
        run_git(self.repo, "switch", "-q", "main")
        write(self.repo, {"CLAUDE.md": "# CLAUDE.md\n\n## Elsewhere\n\nA later main.\n"})
        run_git(self.repo, "commit", "-q", "-am", "main moves on")
        run_git(self.repo, "switch", "-q", "topic")
        done = self.run_script("main")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout.splitlines()[:-1], SPANS)
        self.assertTrue(done.stdout.splitlines()[-1].startswith("removed_spans: main...HEAD: "))

    def test_the_spans_print_alike_from_any_directory_of_the_tree(self):
        # Pathspecs and ls-tree paths are read from the working directory, so git runs at the top.
        at_root = self.run_script("main", "topic")
        for below in (self.repo / ".claude" / "skills", self.repo / ".claude" / "skills" / "demo"):
            with self.subTest(directory=below.relative_to(self.repo)):
                done = self.run_script("main", "topic", cwd=below)
                self.assertEqual((done.returncode, done.stdout, done.stderr),
                                 (0, at_root.stdout, ""))

    def test_a_change_touching_no_skill_file_prints_the_summary_alone(self):
        write(self.repo, {"notes.txt": "not a skill file\n"})
        run_git(self.repo, "add", "-A")
        run_git(self.repo, "commit", "-q", "-m", "notes")
        empty = ("0 removed lines, 0 not moved, 0 marked moved, 0 word-diff segments; 0 units "
                 "changed, 0 not at the head; spans: 0 matched whole, 0 matched in part, 0 left")
        for base, head in (("topic~1", "topic"), ("topic", "topic")):
            with self.subTest(range=f"{base}...{head}"):
                done = self.run_script(base, head)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual(done.stdout.splitlines(),
                                 [f"removed_spans: {base}...{head}: {empty}"])

    def test_a_ref_naming_no_commit_or_a_bad_rename_exits_two(self):
        for args in (["nowhere", "topic"], ["main", "nowhere"], ["--rename", "x", "main"],
                     ["--rename", "=y", "main"], ["--rename", "x=", "main"]):
            with self.subTest(args=args):
                done = self.run_script(*args)
                self.assertEqual(done.returncode, 2, done.stdout)
                self.assertEqual(done.stdout, "")
        # An OLD naming no key or heading at the base, a mistyped key, is refused by name.
        done = self.run_script("--rename", "no-such=a=b", "--rename", "Rules=Rule set", "main",
                               "topic")
        self.assertEqual((done.returncode, done.stdout), (2, ""))
        self.assertEqual(done.stderr,
                         "removed_spans: --rename names no key or heading at main: no-such\n")


class ParseTest(unittest.TestCase):
    def test_a_heading_reads_as_commonmark_reads_one(self):
        units = removed_spans.parse(RULES, "# T\n\n###### Deep\n\nWords.\n\n   ## Indented\n\n"
                                           "    ## code\n\n## Closed ##\n\n#2543 opens none\n\n"
                                           "##\n\nUnder an empty heading.\n")
        self.assertEqual([(u.kind, u.name) for u in units],
                         [("preamble", "T"), ("section", "###### Deep"),
                          ("section", "## Indented"), ("section", "## Closed"),
                          ("section", "## ")])

    def test_a_fenced_block_opens_no_unit_however_it_is_fenced(self):
        for fence in ("```", "  ```", "~~~", "````"):
            with self.subTest(fence=fence):
                units = removed_spans.parse(RULES, f"# T\n\n{fence}\n## not a heading\n{fence}\n"
                                                   "\n## Real\n`real-key`\n\n- **Rule.** x\n")
                self.assertEqual([(u.kind, u.name) for u in units],
                                 [("preamble", "T"), ("rule", "real-key")])

    def test_a_frontmatter_field_continued_on_its_next_line_holds_both(self):
        units = removed_spans.parse(SKILL, "---\nname: demo\ndescription: Use when\n  testing more."
                                           "\n---\n\n# Demo\n")
        field = next(u for u in units if u.name == "description")
        self.assertEqual([(w.norm, w.line) for w in field.words],
                         [("use", 3), ("when", 3), ("testing", 4), ("more", 4)])

    def test_an_opening_rule_no_rule_closes_opens_no_frontmatter(self):
        # Read as the body, so a file holding one is read rather than refused.
        units = removed_spans.parse(SKILL, "---\nname: x\n\n# Title\n\nBody text.\n")
        self.assertEqual([(u.kind, u.name, u.line, u.norms()) for u in units],
                         [("preamble", "", 1, ["---", "name", "x"]),
                          ("preamble", "Title", 4, ["body", "text"])])

    def test_a_heading_in_a_fence_opens_no_unit_and_a_key_line_holds_no_word(self):
        units = removed_spans.parse(RULES, BASE[RULES])
        self.assertEqual([(u.kind, u.name, u.line) for u in units],
                         [("preamble", "Rules", 1), ("rule", "run-bounded", 5),
                          ("rule", "split-me", 11), ("rule", "old-key", 17),
                          ("rule", "pass-flag", 22)])
        self.assertNotIn("`run-bounded`", [w.text for w in units[1].words])
        claude = removed_spans.parse("CLAUDE.md", BASE["CLAUDE.md"])
        self.assertEqual([(u.kind, u.name) for u in claude],
                         [("preamble", "CLAUDE.md"), ("section", "## Rules")])

    def test_a_key_line_is_the_backticked_key_alone(self):
        # A heading followed by a backticked word and more text opens a section, not a rule.
        units = removed_spans.parse(RULES, "# T\n\n## Tools\n`grep` finds a word.\n")
        self.assertEqual([(u.kind, u.name, u.norms()) for u in units],
                         [("preamble", "T", []), ("section", "## Tools", ["grep", "finds", "a",
                                                                         "word"])])

    def test_a_citation_in_a_fenced_block_is_cited(self):
        units = removed_spans.parse(RULES, "# T\n\n## Probe\n`probe`\n\n```\nrun "
                                           "references/a.md#other-key\n```\n")
        self.assertEqual(units[-1].cites, ["other-key"])

    def test_words_compare_without_edge_punctuation_case_or_a_citations_file(self):
        self.assertEqual([w.norm for w in removed_spans.words_of(
            "Hold (`references/a.md#key`), **Rule.** `.claude/skills/s/references/b.md#key`", 1)],
                         ["hold", "#key", "rule", "#key"])
        self.assertEqual(removed_spans.words_of("— ... , `", 1), [])

    def test_a_code_spans_words_compare_as_written_and_prose_words_as_folded(self):
        def norms(text: str) -> list[str]:
            return [w.norm for w in removed_spans.words_of(text, 1)]
        for old, new in (("`git grep -l x`", "`git grep -L x`"),
                         ("`grep -e 'x?'`", "`grep -e 'x'`"),
                         ("`git diff -c`", "`git diff -C`")):
            with self.subTest(old=old):
                self.assertNotEqual(norms(old), norms(new))
        # Prose folds a capital and an edge comma away, and the punctuation outside a span goes.
        self.assertEqual(norms("Hold, the `-l` (`x?`),"), norms("hold the `-l` `x?`"))
        self.assertEqual(norms("Hold, the `-l` (`x?`),"), ["hold", "the", "-l", "x?"])
        # The spans' backticks go, the punctuation between two spans in one token stays.
        self.assertEqual(norms("`pkg`/`pkgs` and"), ["pkg/pkgs", "and"])
        # A run of two backticks is closed by the next run of two, not by a lone one inside.
        self.assertEqual(norms("``A ` B`` C"), ["A", "B", "c"])
        # A backtick a backslash escapes opens no span; the next pair does.
        self.assertEqual(norms("\\`A `B` C"), ["\\`a", "B", "c"])

    def test_a_code_span_runs_across_the_lines_of_its_block_and_no_further(self):
        # A list item, a table row and a heading each open a block, and a heading ends one, so no
        # span runs into or out of them: their backticks pair with none and their words fold.
        lines = ["See `git grep", "-L x` here", "", "- `a", "- B`", "| C` |", "## Run `X", "Y` now"]
        marks = removed_spans.line_marks(lines, [False] * len(lines))
        words = [[w.norm for w in removed_spans.words_of(line, 1, mark)]
                 for line, mark in zip(lines, marks)]
        self.assertEqual(words, [["see", "git", "grep"], ["-L", "x", "here"], [], ["-", "a"],
                                 ["-", "b"], ["|", "c", "|"], ["##", "run", "x"], ["y", "now"]])
        # A fenced line is code whole, so its words keep their case and punctuation.
        fenced = removed_spans.line_marks(["Grep -L, now."], [True])
        self.assertEqual([w.norm for w in removed_spans.words_of("Grep -L, now.", 1, fenced[0])],
                         ["Grep", "-L,", "now."])

    def test_frontmatter_fields_are_units_named_by_their_field(self):
        units = removed_spans.parse(SKILL, BASE[SKILL])
        self.assertEqual([(u.kind, u.name, u.line) for u in units],
                         [("field", "name", 2), ("field", "description", 3),
                          ("preamble", "Demo", 6), ("section", "## Rules", 10)])


A = ".claude/skills/demo/references/a.md"
B = ".claude/skills/demo/references/b.md"
C = ".claude/skills/demo/references/c.md"
TWO_LINES = """# A

## Two lines
`two-lines`

- **Rule.** This rule keeps its first line where it is.
  A second line, long enough for git to mark as moved, goes to another rule.
  A third line is dropped outright.

## Other
`other-rule`

- **Rule.** The other rule.
"""
TWO_LINES_HEAD = """# A

## Two lines
`two-lines`

- **Rule.** This rule keeps its first line where it is.

## Other
`other-rule`

- **Rule.** The other rule.
  A second line, long enough for git to mark as moved, goes to another rule.
"""


class CaseTest(unittest.TestCase):
    """Each case a repository of its own, its files at main and at topic worked out by hand."""

    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.cases = 0

    def repository(self, base: dict[str, str], head: dict[str, str]) -> Path:
        self.cases += 1
        repo = Path(self.dir.name) / f"case{self.cases}"
        repo.mkdir()
        run_git(repo, "init", "-q", "-b", "main")
        write(repo, base)
        run_git(repo, "add", "-A")
        run_git(repo, "commit", "-q", "-m", "base")
        run_git(repo, "switch", "-q", "-c", "topic")
        for path in set(base) - set(head):
            (repo / path).unlink()
        write(repo, head)
        run_git(repo, "add", "-A")
        run_git(repo, "commit", "-q", "-m", "head")
        return repo

    def lines(self, repo: Path, *args: str) -> list[str]:
        done = subprocess.run([sys.executable, str(SCRIPT), *args, "main", "topic"], cwd=repo,
                              capture_output=True, text=True)
        self.assertEqual(done.returncode, 0, done.stderr)
        return done.stdout.splitlines()

    def test_a_retitled_file_keeps_its_preamble(self):
        lines = self.lines(self.repository(
            {A: "# Demo\n\nIntro words stay here and one goes.\n"},
            {A: "# Demo skill\n\nIntro words stay here.\n"}))
        self.assertEqual(lines[:2], [f"{A}:1 preamble of Demo -> {A}:1 preamble of Demo skill",
                                     '  :3 "and one goes." left: "and one goes."'])

    def test_a_removed_section_is_at_no_head_unit_and_never_its_files_preamble(self):
        lines = self.lines(self.repository(
            {A: "# A\n\nKept intro.\n\n## Gone\n\nThis section goes away entirely.\n"},
            {A: "# A\n\nKept intro.\n"}))
        self.assertEqual(lines[:2], [f"{A}:5 ## Gone -> none at the head",
                                     '  :7 "This section goes away entirely." left: '
                                     '"This section goes away entirely."'])

    def test_a_section_moved_to_one_other_file_is_found_there_and_to_two_nowhere(self):
        moved = self.lines(self.repository(
            {A: "# A\n\n## Moving\n\nThese words move to another file.\n", B: "# B\n\nB.\n"},
            {A: "# A\n", B: "# B\n\nB.\n\n## Moving\n\nThese words moved to another file.\n"}))
        self.assertEqual(moved[:2], [f"{A}:3 ## Moving -> {B}:5 ## Moving",
                                     '  :5 "move" left: "move"'])
        shared = "\n## Shared\n\nOther words.\n"
        ambiguous = self.lines(self.repository(
            {A: "# A\n\n## Shared\n\nShared words live here.\n", B: "# B\n" + shared,
             C: "# C\n" + shared}, {A: "# A\n", B: "# B\n" + shared, C: "# C\n" + shared}))
        self.assertEqual(ambiguous[0], f"{A}:3 ## Shared -> none at the head")

    def test_a_section_renamed_by_rename_is_found_by_its_new_heading(self):
        lines = self.lines(self.repository(
            {A: "# A\n\n## Old heading\n\nKeep these words and drop one more.\n"},
            {A: "# A\n\n## New heading\n\nKeep these words.\n"}),
            "--rename", "Old heading=New heading")
        self.assertEqual(lines[:2], [f"{A}:3 ## Old heading -> {A}:3 ## New heading",
                                     '  :5 "and drop one more." left: "and drop one more."'])

    def test_a_flag_or_pattern_changed_in_a_code_span_is_a_span(self):
        rule = ("# A\n\n## Probe it\n`probe-it`\n\n- **Probe.** {} lists each file that "
                "holds it.\n")
        lines = self.lines(self.repository(
            {A: rule.format("`git grep -l -e 'stands?'`, with case kept,")},
            {A: rule.format("`git grep -L -e 'stands'`, With case kept")}))
        self.assertEqual(lines[:3], [f"{A}:3 `probe-it` -> {A}:3 `probe-it`",
                                     '  :6 "-l" left: "-l"',
                                     '  :6 "\'stands?\'`," left: "\'stands?\'`,"'])

    def test_a_flag_changed_in_a_code_span_across_a_line_break_is_a_span(self):
        rule = "# A\n\n## Probe it\n`probe-it`\n\n- **Probe.** Run `git grep\n  {} -e x` here.\n"
        lines = self.lines(self.repository({A: rule.format("-l")}, {A: rule.format("-L")}))
        self.assertEqual(lines[:2], [f"{A}:3 `probe-it` -> {A}:3 `probe-it`",
                                     '  :7 "-l" left: "-l"'])

    def test_a_rule_citing_itself_is_no_carrier_of_its_own_words(self):
        rule = ("# A\n\n## Self\n`self-key`\n\n- **Rule.** Run the probe twice, as "
                "`references/a.md#self-key` says.")
        lines = self.lines(self.repository({A: rule + " Run the probe twice.\n"}, {A: rule + "\n"}))
        self.assertIn('  :6 "Run the probe twice." left: "Run the probe twice."', lines)

    def test_a_rule_cited_twice_carries_a_span_once(self):
        holder = ("# A\n\n## Holder\n`holder`\n\n- **Rule.** Cite `references/a.md#other` and "
                  "`references/a.md#other` here. First{} Then{}\n\n## Other\n`other`\n\n"
                  "- **Rule.** Always drop these four words now.\n")
        lines = self.lines(self.repository(
            {A: holder.format(" drop these four words now.", " drop these four words now.")},
            {A: holder.format(".", ".")}))
        self.assertEqual(lines[1:3], [f'  :6 "drop these four words now." in `other` at {A}:11',
                                      '  :6 "drop these four words now." left: '
                                      '"drop these four words now."'])

    def test_a_spans_lines_print_in_order(self):
        # "one two three" sits on line 17 and "four five six" on 15, so a set of the two lines
        # iterates 17 first.
        other = ("\n## Other\n`other`\n\n- **Rule.** Alpha beta,\n  gamma delta,\n  epsilon zeta,\n"
                 "  eta theta,\n  four five six,\n  iota kappa,\n  one two three.\n")
        holder = "# A\n\n## Holder\n`holder`\n\n- **Rule.** Cite `references/a.md#other`. Say{}\n"
        lines = self.lines(self.repository(
            {A: holder.format(" one two three four five six.") + other},
            {A: holder.format(".") + other}))
        self.assertIn(f'  :6 "one two three four five six." in `other` at {A}:15,17', lines)

    def test_a_span_holding_a_moved_line_says_so_and_a_unit_gone_whole(self):
        lines = self.lines(self.repository({A: TWO_LINES}, {A: TWO_LINES_HEAD}))
        self.assertIn('  :7 "A second line, long enough for git to mark as moved, goes to another '
                      'rule. A third line is dropped outright." left: "A second line, long enough '
                      'for git to mark as moved, goes to another rule. A third line is dropped '
                      'outright." (moved line)', lines)
        rule = ("\n## Gone rule\n`{}`\n\n- **Rule.** This rule moves to another file, all of its "
                "words kept in place so git marks it as moved.\n")
        gone = self.lines(self.repository({A: "# A\n" + rule.format("old-k")},
                                          {A: "# A\n", B: "# B\n" + rule.format("new-k")}))
        self.assertEqual(gone[0], f"{A}:3 `old-k` -> none at the head")
        self.assertTrue(gone[1].endswith(" (moved line)"), gone[1])

    def test_a_moved_line_of_a_deleted_file_says_so(self):
        # The deleted file's header names it on the --- line alone: +++ reads /dev/null.
        rule = ("\n## Gone rule\n`{}`\n\n- **Rule.** This rule moves to another file, all of its "
                "words kept in place so git marks it as moved.\n")
        lines = self.lines(self.repository({A: "# A\n" + rule.format("old-k"), B: "# B\n"},
                                           {B: "# B\n" + rule.format("new-k")}))
        self.assertEqual(lines[0], f"{A}:3 `old-k` -> none at the head")
        self.assertTrue(lines[1].endswith(" (moved line)"), lines[1])

    def test_a_span_matched_in_part_counts_as_in_part(self):
        holder = ("# A\n\n## Holder\n`holder`\n\n- **Rule.** Cite `references/a.md#other`.{}\n"
                  "\n## Other\n`other`\n\n- **Rule.** Keep one two three here.\n")
        lines = self.lines(self.repository(
            {A: holder.format(" Then one two three seven eight nine.")}, {A: holder.format("")}))
        self.assertIn(f'  :6 "Then one two three seven eight nine." in `other` at {A}:11; left: '
                      '"Then seven eight nine."', lines)
        self.assertTrue(lines[-1].endswith("spans: 0 matched whole, 1 matched in part, 0 left"),
                        lines[-1])

    def test_the_spans_ignore_what_the_repository_sets_for_how_git_prints_a_diff(self):
        repo = self.repository({A: TWO_LINES}, {A: TWO_LINES_HEAD})
        alone = self.lines(repo)
        self.assertTrue(any(line.endswith(" (moved line)") for line in alone), alone)
        for setting in ("color.ui=always", "color.diff=always", "diff.noprefix=true",
                        "diff.context=0", "diff.interHunkContext=9",
                        "diff.suppressBlankEmpty=true", "diff.renames=false"):
            with self.subTest(setting=setting):
                key, _, value = setting.partition("=")
                run_git(repo, "config", key, value)
                self.assertEqual(self.lines(repo), alone)
                run_git(repo, "config", "--unset", key)

    def test_a_users_attributes_file_reaches_no_diff(self):
        # Myers removes three of these lines and patience four, so a diff driver a user's
        # attributes file named, its algorithm in the repository's configuration, would move the
        # count.
        repo = self.repository({A: "b\nd\na\na\nx\na\n"}, {A: "c\nx\na\nx\nb\na\n"})
        alone = self.lines(repo)
        self.assertIn(" 3 removed lines,", alone[-1])
        run_git(repo, "config", "diff.pat.algorithm", "patience")
        home = Path(self.dir.name) / "xdg"
        (home / "git").mkdir(parents=True)
        (home / "git" / "attributes").write_text("*.md diff=pat\n")
        done = subprocess.run([sys.executable, str(SCRIPT), "main", "topic"], cwd=repo,
                              capture_output=True, text=True,
                              env={**os.environ, "XDG_CONFIG_HOME": str(home)})
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout.splitlines(), alone)

    def test_a_renamed_file_is_read_at_its_old_path(self):
        # git pairs a deleted and an added file at half their lines alike, so most lines stay.
        rule = ("# A\n\n## Kept rule\n`kept-rule`\n\n- **Rule.** This long rule keeps{} all of its "
                "words when its file is renamed, so git pairs the two files.\n"
                "- **Why.** A renamed file read at its new path alone had no base text.\n"
                "- **Probe.** Rename a file and edit a word: its old path's units print.\n")
        repo = self.repository({A: rule.format(" nearly")}, {B: rule.format("")})
        lines = self.lines(repo)
        self.assertEqual(lines[:2], [f"{A}:3 `kept-rule` -> {B}:3 `kept-rule`",
                                     '  :6 "nearly" left: "nearly"'])
        # The counts pair the files as git diff does, so the rename's kept lines are none of them.
        removed, moved, segments = counts(repo)
        self.assertEqual((removed, segments), (1, 1))
        self.assertIn(f": {removed} removed lines, {removed - moved} not moved, {moved} marked "
                      f"moved, {segments} word-diff segments;", lines[-1])

    def test_a_word_is_a_run_of_non_blanks_whatever_diff_driver_the_repository_sets(self):
        repo = self.repository({A: "# A\n\nSet x=y here.\n"}, {A: "# A\n\nSet p=q here.\n"})
        (repo / ".git" / "info").mkdir(exist_ok=True)
        (repo / ".git" / "info" / "attributes").write_text("*.md diff=markdown\n")
        self.assertIn(" 1 word-diff segments;", self.lines(repo)[-1])

    def test_the_counts_ignore_what_the_repository_sets_for_its_diffs(self):
        repo = self.repository({A: TWO_LINES}, {A: TWO_LINES_HEAD})
        alone = self.lines(repo)
        attributes = repo / ".git" / "info" / "attributes"
        attributes.parent.mkdir(exist_ok=True)
        settings = (("binary", "*.md -diff", ()),
                    ("external", "*.md diff=ext", ("diff.ext.command", "true")),
                    ("textconv", "*.md diff=conv", ("diff.conv.textconv", "sed -n 1p")))
        for name, line, config in settings:
            with self.subTest(setting=name):
                attributes.write_text(line + "\n")
                if config:
                    run_git(repo, "config", *config)
                self.assertEqual(self.lines(repo), alone)


class SpansTest(unittest.TestCase):
    @staticmethod
    def unit(texts: list[str]) -> "removed_spans.Unit":
        words = [removed_spans.Word(text, removed_spans.normal(text), 1) for text in texts]
        return removed_spans.Unit("section", "## Big", "a.md", 1, words)

    def test_a_long_unit_aligns_a_common_word_too(self):
        # difflib's autojunk would read "the", over 1% of 300 words, as junk and replace them all.
        found = removed_spans.spans(self.unit(["the"] * 150 + ["x"] + ["the"] * 150),
                                    self.unit(["the"] * 300), [], set())
        self.assertEqual([[word.text for word in span.words] for span in found], [["x"]])

    def test_a_span_is_matched_in_the_words_a_replacement_wrote(self):
        found = removed_spans.spans(self.unit("bee eel ant fox cat dog gnu".split()),
                                    self.unit("cat dog gnu yak eel ant fox".split()), [], set())
        self.assertEqual([([w.text for w in span.words], span.found) for span in found],
                         [(["bee"], [None]), (["cat", "dog", "gnu"], [("", "a.md", 1)] * 3)])

    def test_a_span_is_matched_in_the_words_an_insertion_wrote(self):
        found = removed_spans.spans(self.unit("ant bee cat kid lob mud nag".split()),
                                    self.unit("kid lob mud nag ant bee cat".split()), [], set())
        self.assertEqual([([w.text for w in span.words], span.found) for span in found],
                         [(["ant", "bee", "cat"], [("", "a.md", 1)] * 3)])

    def test_a_span_is_matched_in_a_cited_rules_words(self):
        cited = removed_spans.Unit("rule", "other", "b.md", 9,
                                   [removed_spans.Word(t, t, 9) for t in "ant bee cat".split()])
        found = removed_spans.spans(self.unit("ant bee cat kid".split()), self.unit(["kid"]),
                                    [cited], set())
        self.assertEqual([span.found for span in found], [[("other", "b.md", 9)] * 3])

    def test_files_refuses_no_path_as_ls_tree_given_none_lists_the_whole_tree(self):
        with self.assertRaises(ValueError):
            removed_spans.files("HEAD", [])


def words(text: str) -> list["removed_spans.Word"]:
    """text's words, each on a line of its own, numbered from 1, so a match names each by its
    line."""
    return [removed_spans.Word(t, removed_spans.normal(t), n)
            for n, t in enumerate(text.split(), 1)]


def carrier(text: str, key: str = "", used: tuple[int, ...] = ()) -> "removed_spans.Carrier":
    held = words(text)
    return removed_spans.Carrier(key, "c.md", held, [n in used for n in range(len(held))])


class MatchTest(unittest.TestCase):
    """match's input classes: a span below, at and above MIN_RUN, a short one's neighbours on
    neither, one or both sides and at either edge of the base or the carrier, used and unused
    words, tied runs and a short run before a long one, each answer worked out by hand."""

    def placed(self, base: str, i1: int, i2: int, carriers: list) -> list:
        """Where each word of base's words i1 to i2 is matched: (key, line), or None."""
        found = removed_spans.match(words(base), i1, i2, carriers)
        return [None if where is None else (where[0], where[2]) for where in found]

    def test_a_span_shorter_than_min_run_matches_whole_beside_enough_neighbours(self):
        cases = (
            # base, span, carrier: a one-word span needs both neighbours, a two-word one either.
            ("p x q", (1, 2), "a x b", [None]),
            ("p x q", (1, 2), "a x q", [None]),
            ("p x q", (1, 2), "p x q", [("", 2)]),
            ("p x y q", (1, 3), "a x y b", [None, None]),
            ("p x y q", (1, 3), "p x y b", [("", 2), ("", 3)]),
            ("p x y q", (1, 3), "a x y q", [("", 2), ("", 3)]),
            # At the carrier's start no word stands before it, its last word never wrapping in.
            ("z x q", (1, 2), "x q z", [None]),
            # At the base's start no word stands before the span, its last word never wrapping in.
            ("x q z", (0, 1), "z x q", [None]),
            # At the base's end and the carrier's end no word stands after it.
            ("p q x", (2, 3), "q x p", [None]),
            ("p x q", (1, 2), "q p x", [None]),
        )
        for base, (i1, i2), text, want in cases:
            with self.subTest(base=base, span=(i1, i2), carrier=text):
                self.assertEqual(self.placed(base, i1, i2, [carrier(text)]), want)

    def test_a_short_span_takes_no_used_word_and_uses_those_it_takes(self):
        self.assertEqual(self.placed("p x q", 1, 2, [carrier("p x q", used=(1,))]), [None])
        held = [carrier("p x q")]
        self.assertEqual(self.placed("p x q p x q", 1, 2, held), [("", 2)])
        self.assertEqual(self.placed("p x q p x q", 4, 5, held), [None])

    def test_a_long_span_matches_by_runs_of_min_run_words(self):
        cases = (
            ("a b c", "z a b c", [("", 2), ("", 3), ("", 4)]),
            ("a b c d e", "a b c q d e", [("", 1), ("", 2), ("", 3), None, None]),
            # A run of two before a run of three: the two are left, the three from the next word.
            ("a b c d", "a b x b c d", [None, ("", 4), ("", 5), ("", 6)]),
            ("a b c", "a b c", [("", 1), ("", 2), ("", 3)]),
        )
        for base, text, want in cases:
            with self.subTest(base=base, carrier=text):
                self.assertEqual(self.placed(base, 0, len(base.split()), [carrier(text)]), want)
        self.assertEqual(self.placed("a b c", 0, 3, [carrier("a b c", used=(1,))]),
                         [None, None, None])

    def test_a_tied_run_is_matched_at_the_first_carrier_and_its_first_place(self):
        self.assertEqual(self.placed("a b c", 0, 3, [carrier("a b c", "one"),
                                                     carrier("a b c", "two")]),
                         [("one", 1), ("one", 2), ("one", 3)])
        self.assertEqual(self.placed("a b c", 0, 3, [carrier("a b c x a b c")]),
                         [("", 1), ("", 2), ("", 3)])


# A value for each configuration key that would change what git diff prints if it reached git;
# every other key git documents takes "1", as the script sets the caller's configuration aside.
VALUES = {"diff.wordRegex": ".", "color.diff.old": "blue", "color.diff.oldMoved": "green",
          "diff.colorMoved": "zebra", "diff.context": "0", "diff.noprefix": "true",
          "diff.renames": "false", "core.quotePath": "true", "diff.algorithm": "patience"}
CONFIGURATION = "[diff]\n\twordRegex = .\n\tnoprefix = true\n[color \"diff\"]\n\told = blue\n"


def documented_keys():
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists
    none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


def every_key():
    """GIT_CONFIG_COUNT and its pairs setting every documented key and every key VALUES gives."""
    values = dict(VALUES)
    for key in documented_keys():
        values.setdefault(key, "1")
    environment = {"GIT_CONFIG_COUNT": str(len(values))}
    for index, (key, value) in enumerate(sorted(values.items())):
        environment[f"GIT_CONFIG_KEY_{index}"] = key
        environment[f"GIT_CONFIG_VALUE_{index}"] = value
    return environment


class IsolationTest(unittest.TestCase):
    """The spans print alike whatever configuration or environment the caller's git would read:
    every key git documents, the user's, the system's and the XDG configuration, and git's own
    variables."""

    setUp, run_script = ScriptTest.setUp, ScriptTest.run_script

    def test_the_spans_print_alike_whatever_git_the_caller_configures(self):
        folder = Path(self.dir.name) / "configuration"
        for directory in (folder / "home", folder / "xdg" / "git", folder / "other"):
            directory.mkdir(parents=True)
        for name in ("global", "home/.gitconfig", "xdg/git/config"):
            (folder / name).write_text(CONFIGURATION)
        run_git(folder / "other", "init", "-q", "-b", "main")
        run_git(folder / "other", "commit", "-q", "--allow-empty", "-m", "x")
        rows = {
            "every documented key": every_key(),
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS": "'diff.wordregex'='.'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home")},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIR": {"GIT_DIR": str(folder / "other" / ".git")},
            "GIT_DIFF_OPTS": {"GIT_DIFF_OPTS": "--unified=0"}}
        alone = self.run_script("main", "topic")
        self.assertEqual(alone.returncode, 0, alone.stderr)
        self.assertIn("left:", alone.stdout)
        for row, environment in rows.items():
            with self.subTest(row=row):
                done = self.run_script("main", "topic", environment=environment)
                self.assertEqual((done.returncode, done.stdout, done.stderr),
                                 (alone.returncode, alone.stdout, alone.stderr))

    def test_the_callers_safe_directories_are_carried_in(self):
        home = Path(self.dir.name) / "safe-home"
        home.mkdir()
        (home / ".gitconfig").write_text("[safe]\n\tdirectory = /somewhere\n")
        removed_spans.safe_directories.cache_clear()
        self.addCleanup(removed_spans.safe_directories.cache_clear)
        with unittest.mock.patch.dict(os.environ, {"HOME": str(home)}):
            command = removed_spans.git_command("diff")
        self.assertIn("safe.directory=/somewhere", command)


if __name__ == "__main__":
    unittest.main()
