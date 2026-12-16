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

    def run_script(self, *args, environment=None):
        return subprocess.run([sys.executable, str(SCRIPT), *args], cwd=self.repo,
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

    def test_a_ref_naming_no_commit_or_a_bad_rename_exits_two(self):
        for args in (["nowhere", "topic"], ["main", "nowhere"], ["--rename", "x", "main"],
                     ["--rename", "=y", "main"]):
            with self.subTest(args=args):
                done = self.run_script(*args)
                self.assertEqual(done.returncode, 2, done.stdout)
                self.assertEqual(done.stdout, "")


class ParseTest(unittest.TestCase):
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

    def test_words_compare_without_edge_punctuation_case_or_a_citations_file(self):
        self.assertEqual([w.norm for w in removed_spans.words_of(
            "Hold (`references/a.md#key`), **Rule.** `.claude/skills/s/references/b.md#key`", 1)],
                         ["hold", "#key", "rule", "#key"])
        self.assertEqual(removed_spans.words_of("— ... , `", 1), [])

    def test_frontmatter_fields_are_units_named_by_their_field(self):
        units = removed_spans.parse(SKILL, BASE[SKILL])
        self.assertEqual([(u.kind, u.name, u.line) for u in units],
                         [("field", "name", 2), ("field", "description", 3),
                          ("preamble", "Demo", 6), ("section", "## Rules", 10)])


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
