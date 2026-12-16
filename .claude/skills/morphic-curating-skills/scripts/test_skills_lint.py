"""Tests for skills_lint.

Run: python3.14 -m unittest discover -s .claude/skills/morphic-curating-skills/scripts
"""
import ast
import contextlib
import io
import os
import re
import shutil
import signal
import string
import subprocess
import sys
import tempfile
import unittest
from collections.abc import Iterator
from pathlib import Path
from unittest import mock

import skills_lint

HERE = Path(__file__).resolve().parent

# A script's first line and the script block it declares Python 3.14 in, written out rather than
# read from the lint.
SHEBANG = "#!/usr/bin/env python3.14\n"
HEADER = '# /// script\n# requires-python = ">=3.14"\n# ///\n'
GOOD_SKILL = """---
name: good-skill
description: Use when testing.
---

See `references/r.md`, `scripts/tool.py`, `ir/a.go`, ir/a.go,
architecture §4.3, docs/parser-library.md#known, `morphic-harness` and [a link](references/r.md).
Run `go test ./ir/... $(python3.14 scripts/tool.py)` or `go run ./cmd/morphic-harness <spec>`
and `gh api repos/{owner}/{repo}`, by `references/r.md#do-the-thing` and
`.claude/skills/good-skill/references/r.md#do-the-thing`; see `references/<file>.md#<key>`.
Name `tool.py`, `a.go` and `SKILL.md` alone, and a suffix such as `_test.go`.
Hold `docs/parser-library.md#known`, `docs/ir/models.md#the-flattening`, `ir/a.go:1` and `ir/*.go` up to the entry, line or glob.
Links to [a site](https://example.com/a/b) and [mail](mailto:x@example.com) leave the tree.
"""
RULE = ("## Do the thing\n`do-the-thing`\n\n- **Rule.** Do it, as `ir/a.go` does.\n"
        "- **Why.** It broke\n  once (#1).\n- **Probe.** architecture §4.3.\n")
GOOD_REFERENCE = "# R\n\nWhat these rules are about.\n\n" + RULE


@contextlib.contextmanager
def bounded(seconds: int) -> Iterator[None]:
    """Fail the block it holds past seconds, by SIGALRM, rather than let it hang the run."""
    def expire(signum: int, frame: object) -> None:
        raise TimeoutError(f"still running after {seconds} s")
    previous = signal.signal(signal.SIGALRM, expire)
    signal.alarm(seconds)
    try:
        yield
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)


def write(root: Path, rel: str, text: str) -> Path:
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text)
    return p


def script(root: Path, rel: str, text: str) -> Path:
    """Write a script with the first line and the mode the lint requires."""
    p = write(root, rel, SHEBANG + text)
    p.chmod(0o755)
    return p


def fixture(root: Path) -> None:
    """Write a tree holding one clean skill and everything it names."""
    write(root, "docs/parser-library.md", "")
    write(root, "docs/architecture.md", "## 4. Types\n\n### 4.3 Unions\n")
    write(root, "docs/ir/models.md", "")
    write(root, "ir/a.go", "package ir\n")
    write(root, "cmd/morphic-harness/main.go", "package main\n")
    skill = ".claude/skills/good-skill/"
    write(root, skill + "SKILL.md", GOOD_SKILL)
    write(root, skill + "references/r.md", GOOD_REFERENCE)
    script(root, skill + "scripts/tool.py", HEADER + "import json\n")
    write(root, skill + "scripts/test_tool.py", "import unittest\nimport tool\n")
    write(root, skill + "scripts/__pycache__/tool.cpython-314.pyc", "")


class LintTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        # The repository sits one level down, so a test can put a file outside it.
        self.root = Path(self.dir.name) / "repo"
        # Files on disk that git ignores, which the tree a clone holds leaves out.
        self.ignored: set[str] = set()
        self.toolchain = Path(self.dir.name) / "empty-goroot" / "src"
        self.toolchain.mkdir(parents=True)
        fixture(self.root)

    def tearDown(self):
        self.dir.cleanup()

    def lint(self, toolchain: Path | None = None):
        files = [p for p in (self.root / ".claude" / "skills").rglob("*") if p.is_file()]
        top_level = {"docs", "ir", "pass", "cmd", "internal", ".claude"}
        on_disk = {p.relative_to(self.root).as_posix() for p in self.root.rglob("*") if p.is_file()}
        lint = skills_lint.Linter(self.root, top_level, on_disk - self.ignored, files,
                                  self.toolchain if toolchain is None else toolchain)
        return lint.run(), lint.findings

    def test_a_clean_skill_has_no_finding(self):
        self.assertEqual(self.lint(), (1, []))

    def test_a_skill_without_its_file_or_whole_frontmatter_is_reported(self):
        (self.root / ".claude" / "skills" / "no-file").mkdir()
        write(self.root, ".claude/skills/no-open/SKILL.md", "name: no-open\n")
        write(self.root, ".claude/skills/no-close/SKILL.md", "---\nname: no-close\n")
        want = [".claude/skills/no-file: no SKILL.md",
                ".claude/skills/no-open/SKILL.md:1: frontmatter must open with ---",
                ".claude/skills/no-close/SKILL.md:1: frontmatter never closes"]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_each_planted_problem_is_reported(self):
        skill = ".claude/skills/Bad_Skill/"
        front = "---\nname: other\ndescription: For tests.\n---\n\n"
        body = ("Bad `ir/nope.go`, prose ir/gone.go, architecture §99.1,\n"
                "`morphic-nope`, /U" "sers/someone.\n"
                "Run `python3 scripts/gone.py --flag` and `go test ./ir/nope/...`, by `no-rule`.\n"
                "Cite `do-the-thing`, `references/r.md#gone` and "
                "`.claude/skills/good-skill/references/r.md#gone`, and `gone.py` alone.\n")
        write(self.root, skill + "SKILL.md", front + "word " * 501 + "\n" + body)
        write(self.root, skill + "references/orphan.md", "word " * 4001)
        write(self.root, skill + "scripts/tool.sh", "echo\n")
        write(self.root, skill + "scripts/new.py", "def broken(:\n")
        n, got = self.lint()
        self.assertEqual(n, 2)
        bad = ".claude/skills/Bad_Skill/"
        want = [
            f"{bad}SKILL.md:1: name 'Bad_Skill' is not 1-64 lowercase letters and digits joined by "
            "single hyphens",
            f"{bad}SKILL.md:1: frontmatter name must be 'Bad_Skill'",
            f'{bad}SKILL.md:1: description must start "Use when"',
            f"{bad}SKILL.md: body is 527 words, over 500",
            f"{bad}references/orphan.md: 4001 words, over 4000",
            f"{bad}references/orphan.md: not named in {bad}SKILL.md",
            f"{bad}SKILL.md:7: ir/nope.go does not exist",
            f"{bad}SKILL.md:7: ir/gone.go does not exist",
            f"{bad}SKILL.md:7: docs/architecture.md has no section 99.1",
            f"{bad}SKILL.md:8: no skill or command named morphic-nope",
            f"{bad}scripts/new.py: has no test_new.py beside it",
            f"{bad}scripts/new.py: not named in {bad}SKILL.md",
            f'{bad}scripts/new.py: declares no `requires-python = ">=3.14"` script block',
            f"{bad}scripts/new.py: has no `#!/usr/bin/env python3.14` first line",
            f"{bad}scripts/new.py: is not executable",
            f"{bad}scripts/tool.sh: scripts are Python files",
            f"{bad}SKILL.md:8: names one machine or a memory link",
            f"{bad}SKILL.md:9: scripts/gone.py does not exist",
            f"{bad}SKILL.md:9: ./ir/nope/... does not exist",
            f"{bad}SKILL.md:10: cites rule do-the-thing without the file that holds it",
            # This skill has no r.md of its own; good-skill's holds no such rule.
            f"{bad}SKILL.md:10: references/r.md does not exist",
            f"{bad}SKILL.md:10: .claude/skills/good-skill/references/r.md holds no rule gone",
            f"{bad}SKILL.md:10: no file named gone.py",
        ]
        # The line a too-new construct is reported at depends on the interpreter's parser.
        version = [g for g in got if " is not Python 3.14: " in g]
        self.assertEqual(len(version), 1, "\n".join(got))
        self.assertStartsWith(version[0], f"{bad}scripts/new.py:", version[0])
        self.assertEqual(sorted(g for g in got if g not in version), sorted(want), "\n".join(got))

    def test_a_rule_cited_from_outside_the_skills_is_held(self):
        cited = ".claude/skills/good-skill/references/r.md"
        missing = ".claude/skills/good-skill/references/no.md"
        bad = f"`{cited}#gone`\n"
        # Written in reverse of the order the findings come in, which is the tree's sorted order.
        (self.root / "notes.txt").write_bytes(b"# \xe9 " + bad.encode())
        write(self.root, "ir/testdata/in.md", bad)
        write(self.root, "ir/b.go", f"package ir\n\n// Per {cited}#gone too.\n")
        write(self.root, "docs/ir/notes.md", f"Per `{missing}#x`.\n")
        write(self.root, "CLAUDE.md", f"See `{cited}#do-the-thing` and `{cited}#gone` on one "
                                      f"line, not `references/r.md#gone`.\nAnd `{cited}#gone` on "
                                      "the next.\n")
        write(self.root, ".golangci.yml", f"# {bad}")
        write(self.root, ".claude/agents/a.md", bad)
        (self.root / "bin.dat").write_bytes(b"\0" + bad.encode())
        self.assertEqual(self.lint()[1], [
            f".claude/agents/a.md:1: {cited} holds no rule gone",
            f".golangci.yml:1: {cited} holds no rule gone",
            f"CLAUDE.md:1: {cited} holds no rule gone",
            f"CLAUDE.md:2: {cited} holds no rule gone",
            f"docs/ir/notes.md:1: {missing} does not exist",
            f"ir/b.go:3: {cited} holds no rule gone",
            f"ir/testdata/in.md:1: {cited} holds no rule gone",
            f"notes.txt:1: {cited} holds no rule gone",
        ])

    def test_a_rule_citation_key_is_read_whole_including_uppercase(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Trailing, leading and interior uppercase letters, underscores and in-span dots are all
        # read as part of the key, while sentence punctuation outside backticks ends the sentence.
        bad = ("Bad `references/r.md#do-the-thingX`, `references/r.md#Do-the-thing`,\n"
               "`references/r.md#do-the-Thing`, `references/r.md#do_the_thing` and "
               "`references/r.md#do-the-thing.`.\n"
               "Prose references/r.md#do-the-thing. and references/r.md#do-the-thingX. and "
               "references/r.md#Do-the-thing.\n")
        write(self.root, skill, GOOD_SKILL + bad)
        write(self.root, "CLAUDE.md",
              "See `.claude/skills/good-skill/references/r.md#do-the-thingX`,\n"
              "`.claude/skills/good-skill/references/r.md#Do-the-thing`, and\n"
              ".claude/skills/good-skill/references/r.md#do-the-thing.\n")
        n = GOOD_SKILL.count("\n") + 1
        cited = ".claude/skills/good-skill/references/r.md"
        want = [
            f"{skill}:{n}: references/r.md holds no rule do-the-thingX",
            f"{skill}:{n}: references/r.md holds no rule Do-the-thing",
            f"{skill}:{n + 1}: references/r.md holds no rule do-the-Thing",
            f"{skill}:{n + 1}: references/r.md holds no rule do_the_thing",
            f"{skill}:{n + 1}: references/r.md holds no rule do-the-thing.",
            f"{skill}:{n + 2}: references/r.md holds no rule do-the-thingX",
            f"{skill}:{n + 2}: references/r.md holds no rule Do-the-thing",
            f"CLAUDE.md:1: {cited} holds no rule do-the-thingX",
            f"CLAUDE.md:2: {cited} holds no rule Do-the-thing",
        ]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_rule_citation_key_in_a_span_runs_to_the_spans_end(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # In a span, punctuation after a key is the key's, wherever the citation stands in the
        # span, bar a quote or bracket closing one that opens the citation. In prose, punctuation
        # after a key ends its sentence, and a key of punctuation alone is reported.
        bad = ("`references/r.md#do-the-thing,` `references/r.md#do-the-thing;` "
               "`references/r.md#do-the-thing)`\n"
               "`references/r.md#do-the-thing]` `references/r.md#do-the-thing\"` "
               "`references/r.md#do-the-thing'`\n"
               "`see references/r.md#do-the-thing.` and `see references/r.md#do-the-thing: now`\n"
               "Prose with a key of punctuation alone, references/r.md#.\n")
        good = ("`grep -F 'references/r.md#do-the-thing' x`, "
                "`grep \"references/r.md#do-the-thing\" x`, `(references/r.md#do-the-thing)` and\n"
                "`f([references/r.md#do-the-thing], 'references/r.md#do-the-thing',)`.\n"
                "Prose references/r.md#do-the-thing: references/r.md#do-the-thing! "
                "references/r.md#do-the-thing? (references/r.md#do-the-thing), "
                "references/r.md#do-the-thing; \"references/r.md#do-the-thing\" "
                "'references/r.md#do-the-thing' [references/r.md#do-the-thing].\n")
        write(self.root, skill, GOOD_SKILL + bad + good)
        n = GOOD_SKILL.count("\n") + 1
        want = [f"{skill}:{n + line}: references/r.md holds no rule do-the-thing{end}"
                for line, end in ((0, ","), (0, ";"), (0, ")"), (1, "]"), (1, '"'), (1, "'"),
                                  (2, "."), (2, ":"))]
        want.append(f"{skill}:{n + 3}: references/r.md holds no rule .")
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_rule_citations_reads_every_punctuation_mark_as_documented(self):
        # The reading rule_citations documents, stated here rather than taken from its constants
        # so that a mark dropped from or added to them is seen. In prose, after a space or a span,
        # a key ends at its first mark of prose_ends, and then every sentence mark at its end is
        # stripped; in a span it runs to the span's end, cut at the first mark closing a quote or
        # bracket just before the citation. A key left empty is read as written. Each mark but the
        # backtick is tried alone, before a letter and before each such mark, as the steps compose.
        prose_ends, sentence = ",;)]\"'", ".:!?"
        closes = {"'": "'", '"': '"', "(": ")", "[": "]"}
        marks = [mark for mark in string.punctuation if mark != "`"]

        def in_prose(written: str) -> str:
            ends = [written.index(mark) for mark in prose_ends if mark in written]
            return written[:min(ends, default=len(written))].rstrip(sentence)

        def in_span(written: str, opener: str) -> str:
            closer = closes.get(opener)
            return written[:written.index(closer)] if closer and closer in written else written

        wrong = []
        for stem in ("do-the-thing", ""):
            cite = "references/r.md#" + stem
            for first in marks:
                for rest in ("", "s", *marks):
                    written = stem + first + rest
                    cases = [(f"See {cite}{first}{rest} more.", in_prose(written)),
                             (f"`a`{cite}{first}{rest} more.", in_prose(written))]
                    cases += [(f"`{opener}{cite}{first}{rest}`", in_span(written, opener))
                              for opener in ["", *marks]]
                    for line, key in cases:
                        read = list(skills_lint.rule_citations(line))
                        if read != [("references/r.md", key or written)]:
                            wrong.append((line, read, key or written))
        self.assertEqual(wrong[:10], [], f"{len(wrong)} lines read otherwise than documented")

    def test_a_module_path_off_golang_org_is_not_a_tree_path(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Go module paths under any host name pass; a relative ./ prefix, .., dotfiles and
        # uppercase filenames remain held to the tree.
        write(self.root, "CLAUDE.md", "# CLAUDE\n")
        good = ("Run `git grep -nF 'github.com/speakeasy-api' -- ir/a.go`, "
                "`go get github.com/spf13/cobra`, `go get golang.org/x/text`,\n"
                "`go get go.yaml.in/yaml/v3` and `go get gopkg.in/yaml.v3`.\n")
        # A first segment that is no host name, as a label a hyphen opens or closes, is held too.
        bad = ("Not `./github.com/speakeasy-api`, `../outside.md`, `.claude/gone/x.md`, "
               "`CLAUDE.md/x`, `gone/a.go`, `a-.b/c` or `a.-b/c`.\n")
        write(self.root, skill, GOOD_SKILL + good + bad)
        n = GOOD_SKILL.count("\n") + 3
        want = [f"{skill}:{n}: {p} does not exist" for p in (
            "./github.com/speakeasy-api", "../outside.md", ".claude/gone/x.md",
            "CLAUDE.md/x", "gone/a.go", "a-.b/c", "a.-b/c")]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_span_path_is_held_whatever_its_first_segment(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Each span below names no repository path, by its form or by its first segment.
        elsewhere = ("`/components/schemas`, `-o=/dev/null`, `:(exclude)*/x.go`, `+(a/b)`, "
                     "`[[:alnum:]]/x`, `http://h/x`, `<owner>/<repo>`, `origin/main`, "
                     "`go/types`, `runtime/metrics`, `golang.org/x/exp`, "
                     "`.git/info/exclude`, `_test.go`, `./...`.\n")
        # A misspelt or renamed first segment is held in a span and in a command, never in
        # prose, where words join with a slash.
        held = "See `gone/a.go`, `./gone/b` and `go test ./gone/...`, but prose gone/c.go.\n"
        write(self.root, skill, GOOD_SKILL + elsewhere + held)
        n = GOOD_SKILL.count("\n") + 2
        want = [f"{skill}:{n}: {p} does not exist" for p in ("gone/a.go", "./gone/b", "./gone/...")]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_github_api_path_in_a_span_is_not_a_tree_path(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        line = ("Run `gh api 'repos/dexpace/morphic/issues?state=all&per_page=1'`, "
                "`gh api -X GET search/issues -f q=x` and "
                "`repos/dexpace/morphic/pulls/1`, not `gone/a.go`.\n")
        write(self.root, skill, GOOD_SKILL + line)
        n = GOOD_SKILL.count("\n") + 1
        self.assertEqual(self.lint()[1], [f"{skill}:{n}: gone/a.go does not exist"])

    def test_a_span_naming_a_declared_code_names_no_path(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # A code is declared by a literal in a Go file the module builds, never in a test, a
        # testdata fixture or a file of another kind, and only in a code's shape: a literal with a
        # capital or a second slash declares none. ir and pass are tracked, as in the repository.
        write(self.root, "ir/codes.go", 'package ir\n\nconst (\n'
              '\tauth = "ir/unresolved-auth-space"\n\tdup = "ir/duplicate-property-id"\n'
              '\tstep = "ir/2-step"\n\tcapital = "ir/Bad-Code"\n\tdeep = "ir/no/such-code"\n)\n')
        write(self.root, "pass/p.go", 'package pass\n\nvar code = "pass/example-outside-type"\n')
        write(self.root, "engine/e.go",
              'package engine\n\nconst c = "engine/unrecognized-format"\n')
        write(self.root, "compilers/compile/c.go",
              'package compile\n\nconst c = "compile/registry-refused"\n')
        write(self.root, "compilers/openapi/d.go",
              'package openapi\n\nconst c = "openapi/cyclic-ref"\n')
        write(self.root, "ir/codes_test.go", 'package ir\n\nconst c = "ir/test-only-code"\n')
        write(self.root, "ir/testdata/f.go", 'package f\n\nconst c = "ir/fixture-code"\n')
        write(self.root, "ir/codes.md", 'Retired: "ir/document-only-code".\n')
        good = ("Codes `ir/unresolved-auth-space`, `ir/duplicate-property-id`, "
                "`pass/example-outside-type`, `ir/2-step`, `compile/registry-refused`,\n"
                "`engine/unrecognized-format`, `openapi/cyclic-ref`,\n"
                "command `grep ir/unresolved-auth-space ir/a.go`, prose ir/unresolved-auth-space, "
                "pass/example-outside-type.\n")
        bad = ("Not codes: `ir/duplicate-`, `ir/nosuchpkg`, `ir/Bad-Code`, `ir/no-such/a.go`, "
               "`ir/no/such-code`,\n"
               "decorated `./ir/unresolved-auth-space` and `ir/unresolved-auth-space:1`,\n"
               "missing `ir/nope.go`, `pass/gone.go`, `compile/gone.go`, `engine/gone.go`, "
               "`openapi/gone.go` and prose pass/nope.go,\n"
               "undeclared `ir/bogus-code`, `compile/registry-refusd`, `openapi/no-such-code`, "
               "`ir/test-only-code`, `ir/fixture-code`, `ir/document-only-code`, command "
               "`grep pass/bogus-code ir/a.go` and prose ir/bogus-code.\n")
        write(self.root, skill, GOOD_SKILL + good + bad)
        n = GOOD_SKILL.count("\n") + 4
        want = [
            f"{skill}:{n}: ir/duplicate- does not exist",
            f"{skill}:{n}: ir/nosuchpkg does not exist",
            f"{skill}:{n}: ir/Bad-Code does not exist",
            f"{skill}:{n}: ir/no-such/a.go does not exist",
            f"{skill}:{n}: ir/no/such-code does not exist",
            f"{skill}:{n + 1}: ./ir/unresolved-auth-space does not exist",
            f"{skill}:{n + 1}: ir/unresolved-auth-space:1 does not exist",
            f"{skill}:{n + 2}: ir/nope.go does not exist",
            f"{skill}:{n + 2}: pass/gone.go does not exist",
            f"{skill}:{n + 2}: compile/gone.go does not exist",
            f"{skill}:{n + 2}: engine/gone.go does not exist",
            f"{skill}:{n + 2}: openapi/gone.go does not exist",
            f"{skill}:{n + 2}: pass/nope.go does not exist",
            f"{skill}:{n + 3}: ir/bogus-code does not exist",
            f"{skill}:{n + 3}: compile/registry-refusd does not exist",
            f"{skill}:{n + 3}: openapi/no-such-code does not exist",
            f"{skill}:{n + 3}: ir/test-only-code does not exist",
            f"{skill}:{n + 3}: ir/fixture-code does not exist",
            f"{skill}:{n + 3}: ir/document-only-code does not exist",
            f"{skill}:{n + 3}: pass/bogus-code does not exist",
            f"{skill}:{n + 3}: ir/bogus-code does not exist",
        ]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_code_built_from_parts_names_no_path(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # A family is a literal head, one expression and a literal tail on one line, read where a
        # binding heads it too; a join adds words below a code a name is bound to, and a name never
        # joined, bound to nothing or bound to more than a literal builds nothing. A name is read
        # whole, never as the tail of a longer identifier. A family is read with or without spaces
        # around its plus signs, as pass/validate_refs.go writes one without.
        write(self.root, "ir/irverify/dup.go", 'package irverify\n\nfunc code(c Class) string {\n'
              '\treturn "ir/duplicate-" + ir.RefNoun(c) + "-id"\n}\n')
        write(self.root, "ir/irverify/head.go",
              'package irverify\n\nvar head = "ir/a-b" + noun + "-c"\n'
              'var tight = "pass/t-"+noun+"-u"\n')
        write(self.root, "compilers/openapi/diag.go", 'package diag\n\nconst (\n'
              '\tValidation = "openapi/validation"\n\tBound = "pass/bound-code"\n'
              '\tdéjàValidation = "pass/stale"\n)\n')
        write(self.root, "compilers/openapi/rules.go", 'package specrules\n\n'
              'var keyed = "pass/keyed" + suffix\n\n'
              'func add(class string) string { return diag.Validation+"/"+class }\n'
              'func other(key, rest string) string { return key + "/" + rest }\n'
              'func more(rest string) string { return keyed + "/" + rest }\n'
              'func stale(rest string) string { return déjàBound + "/" + rest }\n'
              'func split(noun string) (string, string) {\n\thead := "ir/split" + noun\n'
              '\ttail := noun + "-c"\n\treturn head, tail\n}\n')
        good = ("Codes `ir/duplicate-property-id`, `ir/duplicate-enummember-id`, `ir/a-bx-c`, "
                "`ir/a-b`,\n`openapi/validation`, `openapi/validation/validation-type-mismatch`, "
                "`pass/t-x-u` and `pass/bound-code`.\n")
        bad = ("Not codes: `ir/duplicate-property`, `ir/duplicate-id`, `openapi/validation/`,\n"
               "`openapi/validation/Bad`, `pass/bound-code/extra` and `pass/key-x`,\n"
               "`pass/keyed/more`, `pass/stale/x` and `ir/splitx-c`.\n")
        write(self.root, skill, GOOD_SKILL + good + bad)
        n = GOOD_SKILL.count("\n") + 3
        want = [f"{skill}:{n}: {code} does not exist"
                for code in ("ir/duplicate-property", "ir/duplicate-id", "openapi/validation/")]
        want += [f"{skill}:{n + 1}: {code} does not exist"
                 for code in ("openapi/validation/Bad", "pass/bound-code/extra", "pass/key-x")]
        want += [f"{skill}:{n + 2}: {code} does not exist"
                 for code in ("pass/keyed/more", "pass/stale/x", "ir/splitx-c")]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_pattern_or_a_ref_in_a_span_names_no_path(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Each holds a "/" in a form no repository path takes: a pattern, a sed substitution, its
        # delimiter any punctuation a shell or quote would strip, the shell's ( ; or ) around it
        # included, a ref, a refspec or a formula. A word short of a substitution's third
        # delimiter, or holding one inside a path, is a path, as is a directory whose first segment
        # ends in s, which no line address comes before, or spells a substitution if a letter could
        # delimit one.
        spans = ("`grep -E 'testify|go-cmp|golang.org/x/tools'`, `sed 's/^a/b/'`, "
                 "`sed -i s/foo/bar/ <file>`, `sed 's/old/new/g'`, `sed 's#a/b#c#'`, `s/gone/x`, "
                 "`sed -e 's/old/new/;s/a/b/' <file>`, `sed '1,5s/old/new/' <file>`, "
                 "`gones/a/b/c.go`, `gones/a/b/`, "
                 "`sed 's/a/b/;s#c/x#d#' <file>`, `s/a/b/;gone/x.go`, "
                 "`sed '2s/a/b/;s/c/d/;$s/e/f/g' <file>`, `sed -n 's/a/b/p' <file>`, "
                 "`sed 's#a/b#c#2' <file>`, `sed 's,a/b,c,' <file>`, "
                 "`sed -i s,ir/a,ir/b, <file>`, `sed 's;a/b;c;' <file>`, `sed 's(a/b(c(' <file>`, "
                 "`s,a/b,c,`, `'s,a/b,c,'`, `sed s'a/b'c' <file>`, `sourcetreestats/doc.go`, "
                 "`sed -i 's,ir/a.go,ir/b.go,'; go build ./...`, `sed 's,a/b,c,';`, `s,a/b,c,;`, "
                 "`(s,a/b,c,)`, `sed \"s,a/b,c,\";`, `s;a/b;c;;`, `('s,a/b,c,')`, "
                 "`GIT_CONFIG_GLOBAL=/dev/null git -c core.attributesFile=/dev/null diff`, "
                 "`GOENV=/dev/null`, "
                 "`X=gone/x.go`, "
                 "`2 + 2/(log2(n) + 2)`, "
                 "`grep 'a\\/b'`, `refs/remotes/origin/main`, "
                 "`git fetch <url> main:refs/remotes/origin/main`, "
                 "`git restore --worktree :/`, `git grep -n x -- :(top)gone/d.go`, "
                 "`curl localhost:8080/v1/x`, "
                 "`gone/a.go:12`, `gone/b.go:12:5`, `gone/c.go:3-4`, `ir/a.go:1:2`, `ir/a.go:1-2`.\n")
        write(self.root, skill, GOOD_SKILL + spans)
        n = GOOD_SKILL.count("\n") + 1
        self.assertEqual(self.lint()[1], [f"{skill}:{n}: s/gone/x does not exist",
                                          f"{skill}:{n}: gones/a/b/c.go does not exist",
                                          f"{skill}:{n}: gones/a/b/ does not exist",
                                          f"{skill}:{n}: s/a/b/;gone/x.go does not exist",
                                          f"{skill}:{n}: sourcetreestats/doc.go does not exist",
                                          f"{skill}:{n}: gone/x.go does not exist",
                                          f"{skill}:{n}: gone/a.go:12 does not exist",
                                          f"{skill}:{n}: gone/b.go:12:5 does not exist",
                                          f"{skill}:{n}: gone/c.go:3-4 does not exist"])

    # Sed scripts a word may hold, by the grammar POSIX gives sed, each of which GNU sed 4.9 reads:
    # each address form, each verb, a range, !, a block, a ;-joined list, a backslash escape, each s
    # flag and GNU's I, i, M, m and e twice, a label ending at } and a jump to it before or after
    # it, a comment right after a command, and an = delimiter, which an assignment's split would
    # mistake. Each holds a "/", so a reading that splits or mistakes it reports a path.
    SED_SCRIPTS = (
        "/a/d", "\\,a/b,d", "1,/x/p", "/x/,$d", "$!s/a/b/", "/a/!d", "/a/{s/b/d/;}", "/a/{p;d;}",
        "/a/a\\x/y", "/a/i\\x/y", "/a/c\\x/y", "/a/b", "/a/t", "1{/a/b}", ":top;/a/s/x/y/;t",
        "/a/D", "/a/g", "/a/G", "/a/h", "/a/H", "/a/l", "/a/n", "/a/N", "/a/p", "/a/P", "/a/q",
        "/a/x", "/a/=", "#x/y", "y,a/b,c/d,", "s/a\\/b/c/", "1d;/^$/,$d", "s/x/y/;s/a/c/",
        "s,a/b,c,;s,d/e,f,", "s;a/b;c;;", "1{s/c/e/}", "s/a/b/g", "s/a/b/p", "s/a/b/I", "s/a/b/i",
        "s/a/b/M", "s/a/b/m", "s/x/y/e", "s/a/b/2", "s/a/b/1234567890", "s=a/b=c=",
        "s=usr/lib=opt/lib=g", "y=ab/=cd/=", "!#x/y", "y/a\\/b/cde/", "0,/x/p", "0,\\,a/b,p",
        "00,/x/d", "s/a/b/02", "s/a/b/gp2", "s/a/b/Ig", "s/a/b/II", "s/a/b/ii", "s/a/b/MM",
        "s/a/b/mm", "s/x/y/ee", "{:a/b}", ":a/b;/x/ba/b", "/x/ba/b;:a/b", "/x/ta/b;:a/b",
        "/a/p#x", "s/a/b/g#x", "/a/b#x", "{/a/p}#x", "{/a/b}",
    )
    # Sed scripts holding whitespace, which a command's words are split at, so none is one word:
    # each is refused, and a one-word span holding a tab is read as main read it, a path where it
    # names one.
    SPLIT_SCRIPTS = ("/a b/d", "/a/ ! d", "/a/{ p; d; }", ":end;/a/b end", ":top;t top", "1, /x/p",
                     "s/a/b/ ; s/c/d/", "/a/r x/y", "/a/R y/z", "/a/w out", "/a/W out",
                     "s/a/b/w out", "1r\tx/y", "w\tx/y", "s/a/b/w\tx/y", "p\n/a/d", "/a\u00a0b/d")
    # Words holding a "/" that no sed command spells: a substitution short of its third delimiter, a
    # verb sed has none of, a letter delimiter, a, i or c without its backslash, r with no blank.
    NOT_SED = ("s/a/b", "1k/x", "sxa/bxcx", "ia/b", "rx/y")
    # Text each guard of the grammar refuses: no command, an open block, a block closed before one
    # opens (}{, };{), a verb run on into another, an address short of its delimiter, its range's
    # end or its range's start, an escape read as a delimiter, an s flag sed has none of, y with a
    # flag or with strings of two lengths, a, i, c or : without what they take, and a verb given
    # more addresses than it takes (# and : none; =, a, i, l and q one), a line address 0 but
    # before a context address, a second !, and an s flag g, p or number given twice or a number
    # 0, a label run into a } no block opened, a comment eating a block's }, a command after a
    # block's } with no ;, and a jump to a label no : defines. GNU sed 4.9 refuses each too, bar
    # no command, a one-line a or i (ia/b, ax), a letter or _ delimiter, a file glued to r, R, w, W
    # or an s command's w flag, each of which its extensions read, and a second address on =, a, i
    # or l, which only its --posix refuses; POSIX puts a file after a blank.
    NOT_SCRIPTS = ("", ";", "1{p", "p}", "{p;}}", "}{", "};{", "dp", "pq", "/a", "/a{", "1,p", "1,",
                   ",/x/p", "\\,a/b", "s/a\\/b/c", "s/a/b/x", "y/a/b/g", "ia/b", "ax", "c", ":",
                   "1k", "y/a/b", "sxaxbx", "s_a_b_", "bx", "tx", "r", "rx", "R", "w", "W",
                   "s/a/b/w", "s/a/b/wx", "1#x/y", "$#x/y", "1,2#x/y", "1!#x/y", "/a/:x",
                   "1,/x/q", "1,2=", "1,2a\\x", "1,2i\\x", "1,2l", "y/ab/c/", "y/a\\qb/cdef/",
                   "0p", "00p", "0,5d", "0,$p", "0q", "0!d", "0,/x/q", "1!!p", "!!p", "1,2!!p",
                   "s/a/b/gg", "s/a/b/pp", "s/a/b/2g3", "s/a/b/0", "s/a/b/00", "s/a/b/g0", ":a}",
                   ":a;}", "{:a/b", "{/a/p#x}", "{p}p", "ba/b", "/x/ba/b", "/x/ta/b;:a/c")

    # Each address kind sed_address reads: a line number, line 0, $, /re/ and \\cREc; each letter
    # a command may open with, given the argument it takes.
    SED_ADDRESS_KINDS = ("1", "0", "$", "/x/", "\\,x,")
    SED_ARGUMENTS = {"s": "/a/b/", "y": "/ab/cd/", "a": "\\x", "i": "\\x", "c": "\\x", ":": "x",
                     "#": "x", "{": "p}"}
    # GNU sed 4.9's answers, run once offline as `sed --sandbox --posix -n -e <script>` in an empty
    # directory over each form crossed with each of SED_TABLE_LETTERS, never by the test: for each
    # form, the letters whose command sed accepted. The yardstick sed_parses names.
    SED_TABLE_LETTERS = "#:=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz{}"
    SED_POSIX_ACCEPTS = {
        "": "#:=DGHNPabcdghilnpqstxy{",
        "1": "=DGHNPabcdghilnpqstxy{",
        "0": "",
        "$": "=DGHNPabcdghilnpqstxy{",
        "/x/": "=DGHNPabcdghilnpqstxy{",
        "\\,x,": "=DGHNPabcdghilnpqstxy{",
        "1,1": "DGHNPbcdghnpstxy{",
        "1,0": "DGHNPbcdghnpstxy{",
        "1,$": "DGHNPbcdghnpstxy{",
        "1,/x/": "DGHNPbcdghnpstxy{",
        "1,\\,x,": "DGHNPbcdghnpstxy{",
        "0,1": "",
        "0,0": "",
        "0,$": "",
        "0,/x/": "",
        "0,\\,x,": "",
        "$,1": "DGHNPbcdghnpstxy{",
        "$,0": "DGHNPbcdghnpstxy{",
        "$,$": "DGHNPbcdghnpstxy{",
        "$,/x/": "DGHNPbcdghnpstxy{",
        "$,\\,x,": "DGHNPbcdghnpstxy{",
        "/x/,1": "DGHNPbcdghnpstxy{",
        "/x/,0": "DGHNPbcdghnpstxy{",
        "/x/,$": "DGHNPbcdghnpstxy{",
        "/x/,/x/": "DGHNPbcdghnpstxy{",
        "/x/,\\,x,": "DGHNPbcdghnpstxy{",
        "\\,x,,1": "DGHNPbcdghnpstxy{",
        "\\,x,,0": "DGHNPbcdghnpstxy{",
        "\\,x,,$": "DGHNPbcdghnpstxy{",
        "\\,x,,/x/": "DGHNPbcdghnpstxy{",
        "\\,x,,\\,x,": "DGHNPbcdghnpstxy{",
    }
    # Forms the lint reads apart from --posix on purpose, labelled by hand: GNU's first address 0
    # before a context address, which --posix refuses, read as line 1 there, as --posix reads that.
    SED_DEPARTURES = {"0,/x/": "1,/x/", "0,\\,x,": "1,\\,x,"}

    def test_each_address_form_and_letter_reads_as_sed_posix_reads_it(self):
        # Rows cross every address form with every ASCII letter and each letter the grammar
        # declares; expected values are sed's, so a verb added or dropped reddens rows.
        declared = (set(skills_lint.SED_VERBS) | set(skills_lint.SED_JUMPS)
                    | set(skills_lint.SED_ADDRESSES) | set("aic:#sy{}"))
        letters = sorted(set(string.ascii_letters) | declared)
        self.assertLessEqual(set(letters), set(self.SED_TABLE_LETTERS), "run sed over a new letter")
        kinds = self.SED_ADDRESS_KINDS
        forms = [""] + list(kinds) + [f"{first},{second}" for first in kinds for second in kinds]
        self.assertEqual(sorted(forms), sorted(self.SED_POSIX_ACCEPTS))
        for form in forms:
            accepted = self.SED_POSIX_ACCEPTS[self.SED_DEPARTURES.get(form, form)]
            for letter in letters:
                script = form + letter + self.SED_ARGUMENTS.get(letter, "")
                with self.subTest(script=script), bounded(5):
                    self.assertEqual(skills_lint.sed_parses(script), letter in accepted)

    # GNU sed 4.9's answers for each printable ASCII character as the delimiter of s, y and a \\c
    # context address, run once offline as `sed --sandbox --posix -n -e <script>` with no input in
    # an empty directory, never by the test: the characters it refused, none in any form.
    SED_DELIMITER_FORMS = {"s": "s{c}{u}{c}{v}{c}", "y": "y{c}{u}{c}{v}{c}", "\\c": "\\{c}{u}{c}p"}
    SED_POSIX_REFUSES_DELIMITER = {"s": "", "y": "", "\\c": ""}
    # Delimiters the lint refuses on purpose, labelled by hand: a letter or digit, as no tracked
    # path is a letter-delimited substitution; the underscore, which joins a path's words; and a
    # backslash, which NOT_A_PATH already reads as naming no path, so refusing it moves no finding.
    SED_DELIMITER_DEPARTURES = string.ascii_letters + string.digits + "_\\"

    def test_each_delimiter_reads_as_sed_posix_reads_it(self):
        # Rows cross every printable ASCII character with each form taking a delimiter; expected
        # values are sed's, bar the departures, so a delimiter dropped or added reddens a row.
        characters = string.punctuation + string.digits + string.ascii_letters
        self.assertEqual(sorted(self.SED_DELIMITER_FORMS), sorted(self.SED_POSIX_REFUSES_DELIMITER))
        for name, form in self.SED_DELIMITER_FORMS.items():
            for character in characters:
                pattern = next(letter for letter in "ab" if letter != character)
                replacement = next(letter for letter in "ba" if letter != character)
                script = form.format(c=character, u=pattern, v=replacement)
                want = not (character in self.SED_POSIX_REFUSES_DELIMITER[name]
                            or character in self.SED_DELIMITER_DEPARTURES)
                with self.subTest(script=script), bounded(5):
                    self.assertEqual(skills_lint.sed_parses(script), want)

    # Each s flag tried once and twice, a number twice as 1g2. GNU sed 4.9 with --posix accepted g,
    # p and a number once and none twice, and refused I, i, M, m and e, which the lint reads as
    # GNU's own mode does, labelled by hand: I, i, M and m any number of times, as sed --sandbox
    # answered, and e so too, as compile.c's mark_subst_opts reads it, since --sandbox refuses e.
    SED_FLAGS_TRIED = "gpIiMme1"
    SED_POSIX_FLAGS_ONCE = "gp1"
    SED_FLAG_DEPARTURES = "IiMme"

    def test_each_s_flag_once_and_twice_reads_as_sed_reads_it(self):
        flags = set(skills_lint.SED_FLAGS) - set(string.digits) | {"1"}
        self.assertLessEqual(flags, set(self.SED_FLAGS_TRIED), "run sed over a new flag")
        for flag in self.SED_FLAGS_TRIED:
            twice = "1g2" if flag == "1" else flag * 2
            gnu = flag in self.SED_FLAG_DEPARTURES
            for script, want in ((f"s/a/b/{flag}", gnu or flag in self.SED_POSIX_FLAGS_ONCE),
                                 (f"s/a/b/{twice}", gnu)):
                with self.subTest(script=script), bounded(5):
                    self.assertEqual(skills_lint.sed_parses(script), want)

    def test_seds_grammar_reads_each_form_and_refuses_each_short_of_one(self):
        # A reader that loses its place, as one past an unclosed address can, loops: each answer is
        # bounded, so that fails the row rather than the run.
        for script in self.SED_SCRIPTS:
            with self.subTest(script=script), bounded(5):
                self.assertTrue(skills_lint.sed_parses(script))
        for text in self.SPLIT_SCRIPTS + self.NOT_SED + self.NOT_SCRIPTS:
            with self.subTest(text=text), bounded(5):
                self.assertFalse(skills_lint.sed_parses(text))

    def test_a_sed_script_names_no_path_and_a_path_beside_it_still_does(self):
        # A command's words are split at blanks, so each sed script stands as one word and names
        # no path, while the file beside it is read; a span of the script alone names none either.
        skill = ".claude/skills/good-skill/SKILL.md"
        spans, want = [], []
        n = GOOD_SKILL.count("\n") + 1
        for i, script in enumerate(self.SED_SCRIPTS):
            quote = "'" if "'" not in script else '"'
            spans += [f"`sed -n {quote}{script}{quote} gone/s{i}.go`", f"`{script}`"]
            want.append(f"{skill}:{n}: gone/s{i}.go does not exist")
        for i, word in enumerate(self.NOT_SED):
            spans.append(f"`sed -n '{word}' gone/n{i}.go`")
            want += [f"{skill}:{n}: {word} does not exist", f"{skill}:{n}: gone/n{i}.go does not exist"]
        write(self.root, skill, GOOD_SKILL + ", ".join(spans) + ".\n")
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    # Spans review rounds twelve to nineteen wrote against the lint's sed reading, each drawing a
    # finding from main's lint: prose with apostrophes, sed's -f, --file= and --line-length, sed as
    # an argument, r and w files, substitutions nested and quoted, a tab, an escape, sed after an
    # assignment, in a block or after if, a sed script holding a blank, which is read in pieces as
    # main read it, two paths a tab alone parts, s flags and verbs, one-word spans holding a tab,
    # keys, file names, skills and a rule cited beside the shell's punctuation, a sed comment among
    # them, a script delimited by =, verbs given more addresses than they take, y's strings of two
    # lengths, line address 0, a second ! and an s flag twice. Beside each, labelled by hand, are
    # its words holding a "/" that are a whole sed script once the shell's quoting is read, by the
    # yardstick sed_parses names, which puts a label or file after a blank.
    ADVERSARIAL = (
        ('git commit -m "it\'s in gone/p1.go, isn\'t it"', ()),
        ('gh api x -f body="don\'t edit gone/p2.go; it\'s held"', ()),
        ('sed --file=fix.sed "$(git ls-files gone/p3.go)"', ()),
        ("sed -ffix.sed 's/a/b/' gone/p4.go", ("'s/a/b/'",)),
        ('grep -rn sed "see gone/p5.go"', ()),
        ('echo sed "x gone/p6.go"', ()),
        ("sed '/x/r gone/p7.go' 's/a/b/'", ("'s/a/b/'",)),
        ("sed 's/a/b/w gone/p8.txt' 's/c/d/'", ("'s/c/d/'",)),
        ("x=\"$(sed 's/a/b/' gone/p9.go)\"", ("'s/a/b/'",)),
        ("sed\t's/a/b/' gone/p10.go", ("'s/a/b/'",)),
        ('sed "s/a\\"b/c/" gone/p11.go', ('"s/a\\"b/c/"',)),
        ("x=\"$(echo \"$(sed 's/a/b/' gone/p12.go)\")\"", ("'s/a/b/'",)),
        ("sed --line-length 40 's/a/b/' gone/p13.go", ("'s/a/b/'",)),
        ("LC_ALL=C sed 's/a/b/' gone/p14.go", ("'s/a/b/'",)),
        ("{ sed 's/a/b/' gone/p15.go; }", ("'s/a/b/'",)),
        ('echo "# see gone/p16.go"', ()),
        ('git commit -m "b gone/p17.go"', ()),
        ("sed -n 's/a b/c/p' gone/p18.go", ()),
        ("sed 's,a/b,c,'; cat gone/p19.go", ("'s,a/b,c,';",)),
        ("if sed 's/a/b/' gone/p20.go; then :; fi", ("'s/a/b/'",)),
        ("sed -e 's/a/b/' -e '/x y/d' gone/p21.go", ("'s/a/b/'",)),
        ("echo '$(sed \"s/a b/c/\")' gone/p22.go", ()),
        ("cat gone/p23.go\tgone/p24.go", ()),
        ("sed 's/a/b/g' gone/p25.go", ("'s/a/b/g'",)),
        ("sed -n 's/a/b/p' gone/p26.go", ("'s/a/b/p'",)),
        ("sed 's/a/b/I' gone/p27.go", ("'s/a/b/I'",)),
        ("sed 's/a/b/2' gone/p28.go", ("'s/a/b/2'",)),
        ("sed 'y/a/b/' gone/p29.go", ("'y/a/b/'",)),
        ("sed '1,/x/d' gone/p30.go", ("'1,/x/d'",)),
        ("sed -n '1,/x/p' gone/p31.go", ("'1,/x/p'",)),
        ("sed '1,/x/q' gone/p32.go", ()),
        ("1r\tgone/p33.md", ()),
        ("w\tgone/p34.md", ()),
        ("s/a/b/w\tgone/p35.md", ()),
        ("s/x\tgone/p36.md/", ()),
        ("(#in-parentheses)", ()),
        ("#before-a-quote'", ()),
        (";#after-a-semicolon", ()),
        ("see #in-a-command; then push", ()),
        ("sed -n '#a-sed-comment;' gone/p37.go", ()),
        ("gone.go;", ()),
        ("(morphic-gone)", ()),
        ("(references/r.md#do-the-thing)", ()),
        ("sed 's=a/b=c=' gone/p38.go", ("'s=a/b=c='",)),
        ("sed s=usr/lib=opt/lib=g gone/p39.go", ("s=usr/lib=opt/lib=g",)),
        ("sed 'y=ab/=cd/=' gone/p40.go", ("'y=ab/=cd/='",)),
        ("sed -n '1#gone/p41.go'", ()),
        ("sed '/a/q;1,2#x/y' gone/p42.go", ()),
        ("sed 'y/gone/x/' gone/p43.go", ()),
        ("sed -n '0p;s/a/b/' gone/p44.go", ()),
        ("0,5d;s/a/b/", ()),
        ("sed 'p;0q;s/a/b/' gone/p45.go", ()),
        ("0!d;s/a/b/", ()),
        ("sed '1!!p;s/a/b/' gone/p46.go", ()),
        ("sed 's/a/b/pp' gone/p47.go", ()),
        ("sed '0,/x/d' gone/p48.go", ("'0,/x/d'",)),
    )

    # main's constants at ecfbd9e2e, verbatim, ELSEWHERE's keys without the reasons beside them.
    MAIN_LINE = r"[0-9]+(?::[0-9]+|-[0-9]+)?$"
    MAIN_NOT_A_PATH = re.compile(r"^(?:/|-|\+|\$)|:(?!" + MAIN_LINE + r")|[\[<>{}|^\\()]")
    MAIN_MODULE_HOST = re.compile(r"^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?"
                                  r"(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$")
    MAIN_ELSEWHERE = {".git", "origin", "go", "runtime", "refs", "repos"}
    MAIN_GOROOT_VAR = re.compile(r"^\$GOROOT(?:/|$)")
    MAIN_RULE_CITE = re.compile(
        r"((?:\.claude/skills/[a-z0-9-]+/)?references/[A-Za-z0-9_.-]+\.md)#([^`\s]+)")
    MAIN_BARE_CITE = re.compile(r"#([a-z0-9]*[a-z][a-z0-9]*(?:-[a-z0-9]+)*)")
    MAIN_BARE_FILE = re.compile(r"[A-Za-z0-9][\w.-]*\.(go|md|py|yaml|yml|json|txt)")

    @classmethod
    def main_path_word(cls, word: str) -> str:
        """main's path_word at ecfbd9e2e, verbatim: the oracle the sweep below reads."""
        word = word.replace('"', "").strip("'();,")
        if word.startswith("$") and not cls.MAIN_GOROOT_VAR.match(word):
            return word
        return word.strip("$")

    @classmethod
    def main_names_a_path(cls, tok: str) -> bool:
        """main's names_a_path at ecfbd9e2e, verbatim."""
        if "/" not in tok or cls.MAIN_NOT_A_PATH.search(tok):
            return False
        if cls.MAIN_MODULE_HOST.fullmatch(tok.split("/", 1)[0]):
            return False
        return tok.removeprefix("./").split("/", 1)[0] not in cls.MAIN_ELSEWHERE

    def main_word_findings(self, token: str, whole: bool) -> list[str]:
        """The findings main's lint at ecfbd9e2e drew from a span's word, by check_span's branches
        for a one-word span (whole), which names the span as written where a path is missing, and
        by check_names' for a command's word, each name held to the files the fixture writes."""
        word = self.main_path_word(token)
        if whole and self.MAIN_RULE_CITE.fullmatch(word):
            return []
        if self.MAIN_BARE_CITE.fullmatch(word):
            return [f"cites {word} by its key alone: cite references/<file>.md{word}"]
        if whole and word.startswith("morphic-") and "/" not in word:
            skills = (self.root / ".claude" / "skills" / word, self.root / "cmd" / word)
            return [] if any(p.exists() for p in skills) else [f"no skill or command named {word}"]
        if whole and self.MAIN_BARE_FILE.fullmatch(word):
            named = any(p.name == word for p in self.root.rglob("*") if p.is_file())
            return [] if named else [f"no file named {word}"]
        if not self.main_names_a_path(word) or (self.root / word).exists():
            return []
        return [f"{token if whole else word} does not exist"]

    def test_each_span_draws_mains_findings_bar_a_blank_free_sed_script(self):
        # Expected values come from main's lint, which read a span holding a blank as a command
        # split at whitespace and any other span as one word, each word through its path_word and
        # the checks it feeds: every finding it drew is drawn, bar those of a word labelled a sed
        # script.
        skill = ".claude/skills/good-skill/SKILL.md"
        n = GOOD_SKILL.count("\n") + 1
        want = []
        for i, (span, scripts) in enumerate(self.ADVERSARIAL):
            whole = " " not in span
            words = [span] if whole else span.split()
            self.assertLessEqual(set(scripts), set(words), span)
            expected = [finding for token in words if token not in scripts
                        for finding in self.main_word_findings(token, whole)]
            ruled = whole and self.MAIN_RULE_CITE.fullmatch(self.main_path_word(span))
            self.assertTrue(expected or ruled, span)
            want += [f"{skill}:{n + i}: {finding}" for finding in expected]
        spans = "\n".join(f"`{span}`" for span, _ in self.ADVERSARIAL)
        write(self.root, skill, GOOD_SKILL + spans + "\n")
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_no_tracked_path_reads_as_a_sed_script(self):
        # The grammar exempts a sed script from the path check, so a path it read as one would go
        # unchecked: every path this repository tracks, and each suffix a span may cite, is none.
        root = Path(__file__).resolve().parents[4]
        listed = subprocess.run(skills_lint.git_command(root, "ls-files", "-z"), capture_output=True,
                                env=skills_lint.git_environment(), check=True).stdout
        paths = [os.fsdecode(p) for p in listed.split(b"\0") if p]
        self.assertTrue(paths)
        read = [suffix for p in paths for at in range(len(p.split("/")))
                for suffix in ["/".join(p.split("/")[at:])] if skills_lint.sed_parses(suffix)]
        self.assertEqual(read, [])

    def test_a_rule_cited_by_its_key_alone_is_reported(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, skill,
              GOOD_SKILL + "Cite `#do-the-thing` or `#gate`, not `#N`, `#1234` or `#`; prose cites "
              "#in-prose and a command `see #in-a-command`, but not C#, issue #12, a/#path or "
              "[a heading](../../../docs/plan.md#a-heading); the shell's punctuation is none of "
              "`(#in-parentheses)`, `#before-a-comma,` or `see #before-a-semicolon; then`.\n")
        write(self.root, "docs/plan.md", "# A heading\n")
        n = GOOD_SKILL.count("\n") + 1
        want = [f"{skill}:{n}: cites #{key} by its key alone: cite references/<file>.md#{key}"
                for key in ("do-the-thing", "gate", "in-prose", "in-a-command", "in-parentheses",
                            "before-a-comma", "before-a-semicolon")]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_repository_script_is_found_beside_the_skills_own(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        script(self.root, "scripts/fuzz.sh", "true\n")
        # The skill and the repository both hold scripts/tool.py, which is no finding.
        script(self.root, "scripts/tool.py", "true\n")
        write(self.root, skill, GOOD_SKILL + "Run `scripts/fuzz.sh`, `./scripts/./fuzz.sh`, "
              "`scripts/tool.py`, `scripts/../scripts/test_tool.py` and `scripts/none.sh`.\n")
        n = GOOD_SKILL.count("\n") + 1
        self.assertEqual(self.lint()[1], [f"{skill}:{n}: scripts/none.sh does not exist"])

    def test_a_path_the_tree_lacks_may_name_the_go_toolchains_sources(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        src = Path(self.dir.name) / "goroot" / "src"
        write(src, "internal/runtime/maps/map.go", "package maps\n")
        write(src, "cmd/compile/internal/walk/range.go", "package walk\n")
        # Beside src, so only a path climbing out of it reaches the file.
        write(src.parent, "secret.txt", "x\n")
        named = ("See `internal/runtime/maps`, prose internal/runtime/maps/map.go,\n"
                 "`$GOROOT/src/internal/runtime/maps/map.go`, `cmd/compile/internal/walk/range.go`"
                 "\nand `sed -n 1p $(go env GOROOT)/src/internal/runtime/maps/map.go` in "
                 "`$GOROOT/src`,\n"
                 "quoted `cat \"$(go env GOROOT)\"/src/internal/runtime/maps/map.go` or "
                 "`ls 'internal/runtime/maps'`.\n")
        lost = ("Not `internal/runtime/gone`, `$GOROOT/src/internal/gone.go`, "
                "`internal/../../secret.txt`\nor `cat $(go env GOROOT)/src/gone.go` or "
                "`cat \"$GOROOT\"/src/lost.go`.\n")
        write(self.root, skill, GOOD_SKILL + named + lost)
        n = GOOD_SKILL.count("\n") + 1
        gone = [f"{skill}:{n + 4}: internal/runtime/gone does not exist",
                f"{skill}:{n + 4}: $GOROOT/src/internal/gone.go does not exist",
                f"{skill}:{n + 4}: internal/../../secret.txt does not exist",
                f"{skill}:{n + 5}: GOROOT/src/gone.go does not exist",
                f"{skill}:{n + 5}: GOROOT/src/lost.go does not exist"]
        self.assertEqual(sorted(self.lint(src)[1]), sorted(gone))
        # Against an empty toolchain src, $GOROOT/src exists and every path inside it is missing.
        held = [f"{skill}:{n}: internal/runtime/maps does not exist",
                f"{skill}:{n}: internal/runtime/maps/map.go does not exist",
                f"{skill}:{n + 1}: $GOROOT/src/internal/runtime/maps/map.go does not exist",
                f"{skill}:{n + 1}: cmd/compile/internal/walk/range.go does not exist",
                f"{skill}:{n + 2}: GOROOT/src/internal/runtime/maps/map.go does not exist",
                f"{skill}:{n + 3}: GOROOT/src/internal/runtime/maps/map.go does not exist",
                f"{skill}:{n + 3}: internal/runtime/maps does not exist"]
        self.assertEqual(sorted(self.lint()[1]), sorted(held + gone))

    def test_a_quoted_one_word_span_is_read_as_a_commands_word_is(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        src = Path(self.dir.name) / "goroot" / "src"
        write(src, "internal/runtime/maps/map.go", "package maps\n")
        named = ("See `\"ir/a.go\"`, `'ir/a.go'`, `\"tool.py\"`, `'morphic-harness'`, `ir/a.go,`,\n"
                 "`cat ir/a.go; true`, `\"$GOROOT\"/src/internal/runtime/maps/map.go` and "
                 "`\"$GOROOT/src/internal/runtime/maps/map.go\"`.\n")
        lost = "Not `\"ir/gone.go\"`, `'ir/lost.go'`, `\"gone.py\"` or `'morphic-gone'`.\n"
        write(self.root, skill, GOOD_SKILL + named + lost)
        n = GOOD_SKILL.count("\n") + 3
        want = [f"{skill}:{n}: \"ir/gone.go\" does not exist",
                f"{skill}:{n}: 'ir/lost.go' does not exist",
                f"{skill}:{n}: no file named gone.py",
                f"{skill}:{n}: no skill or command named morphic-gone"]
        self.assertEqual(sorted(self.lint(src)[1]), sorted(want))

    def test_a_word_opening_with_a_variable_names_no_path_bar_goroot(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Each expands to a place outside the tree, so none is held to it; $GOROOT alone still is.
        spans = ("Then `ls \"$PWD/ir\"`, `ls $PWD/gone`, `ls $D/ir`, `cat $OUT/x.log`, "
                 "`ls \"$HOME/x\"`, `ls ${PWD}/ir`, `ls '$TMP/y'`, `ls $GOROOT_FINAL/gone` and "
                 "`$WORK/z`, but not "
                 "`cat $GOROOT/src/gone.go`.\n")
        write(self.root, skill, GOOD_SKILL + spans)
        n = GOOD_SKILL.count("\n") + 1
        self.assertEqual(self.lint()[1], [f"{skill}:{n}: GOROOT/src/gone.go does not exist"])

    def test_a_go_name_placed_in_a_file_is_held_to_its_declarations(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, "ir/b.go", "package ir\n\n// Mentioned is named, as is type Buried.\n"
                                    "func Free() {\n\tCalled()\n\tLocal := 1\n\t_ = Local\n}\n\n"
                                    "func (s *S) Method() {}\n\ntype T int\n\nconst Solo = 1\n\n"
                                    "var Plain = 1\n\nconst (\n\tGrouped = 1\n)\n\n"
                                    "func Between() {\n\tInside()\n}\n\n"
                                    "var (\n\tVarred = 1\n)\n\ntype (\n\tAliased = T\n)\n\n"
                                    "type R struct {\n\tField int\n}\n\n"
                                    "type I interface {\n\tAsked()\n}\n\n"
                                    "type G[K ~[]byte] struct {\n\tItem K\n}\n\n"
                                    "func After() {\n\tLater()\n}\n")
        named = "`Free` in `ir/b.go`, `Method` in `ir/b.go`, `T` in `ir/b.go`.\n"
        also = ("`Solo` in `ir/b.go`, `Plain` in `ir/b.go`, `Grouped` in `ir/b.go`, `a` in a "
                "sentence and `Heading` in `docs/parser-library.md`.\n"
                "`Varred` in `ir/b.go`, `Aliased` in `ir/b.go`, `Field` in `ir/b.go`, `Asked` in "
                "`ir/b.go` and `Item` in `ir/b.go`.\n")
        lost = ("`Mentioned` in `ir/b.go`, `Buried` in `ir/b.go`, `Gone` in `ir/b.go`, `Fre` in "
                "`ir/b.go` and `Lost` in `ir/gone.go`.\n"
                "`Called` in `ir/b.go`, `Local` in `ir/b.go`, `Inside` in `ir/b.go`, `Later` in "
                "`ir/b.go` and `Fiel` in `ir/b.go`.\n")
        wrapped = "A wrapped `Free` in\n  `ir/b.go` passes, and `Wrapt` in\n  `ir/b.go` does not.\n"
        write(self.root, skill, GOOD_SKILL + named + also + lost + wrapped)
        n = GOOD_SKILL.count("\n") + 4
        want = [f"{skill}:{n}: ir/b.go declares no Mentioned",
                f"{skill}:{n}: ir/b.go declares no Buried",
                f"{skill}:{n}: ir/b.go declares no Gone",
                f"{skill}:{n}: ir/b.go declares no Fre",
                f"{skill}:{n}: ir/gone.go does not exist",
                f"{skill}:{n + 1}: ir/b.go declares no Called",
                f"{skill}:{n + 1}: ir/b.go declares no Local",
                f"{skill}:{n + 1}: ir/b.go declares no Inside",
                f"{skill}:{n + 1}: ir/b.go declares no Later",
                f"{skill}:{n + 1}: ir/b.go declares no Fiel",
                f"{skill}:{n + 3}: ir/b.go declares no Wrapt"]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_path_git_ignores_is_held_as_no_clone_has_it(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        local = ("# L\n\nRules kept on one machine.\n\n## Local\n`local-rule`\n\n"
                 "- **Rule.** x.\n- **Why.** y (#1).\n")
        for rel, text in (("docs/plan.md", "a plan\n"),
                          ("cmd/morphic-local/main.go", "package main\n"),
                          (".claude/skills/good-skill/references/local.md", local)):
            write(self.root, rel, text)
            self.ignored.add(rel)
        # A file outside the repository is in no clone either, whatever is on disk.
        write(Path(self.dir.name), "outside.md", "x\n")
        write(self.root, skill, GOOD_SKILL
              + "Ignored: `docs/plan.md`, `go run ./cmd/morphic-local`, prose docs/plan.md, "
                "`morphic-local`, `references/local.md#local-rule`, `references/local.md`,\n"
                "and outside: `../outside.md`, but `ir/./a.go` is in the tree.\n")
        n = GOOD_SKILL.count("\n") + 1
        lost = "is ignored by git, so no clone holds it"
        want = [f"{skill}:{n}: docs/plan.md {lost}", f"{skill}:{n}: ./cmd/morphic-local {lost}",
                f"{skill}:{n}: docs/plan.md {lost}",
                f"{skill}:{n}: no skill or command named morphic-local",
                f"{skill}:{n}: references/local.md {lost}",
                f"{skill}:{n}: references/local.md {lost}",
                f"{skill}:{n + 1}: ../outside.md does not exist"]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_code_span_broken_across_lines_is_reported_once(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        # Each fence holds an odd backtick: tildes around backticks, an indented fence, a longer
        # fence around a shorter one, and a block around a line that, with an info string after
        # its run, cannot close it.
        fences = ("```markdown\n`odd\n```\n\n~~~\n```\n`odd\n~~~\n\n   ```\n`odd\n   ```\n\n"
                  "````\n```\n`odd\n````\n\n```\n```text\n`odd\n```\n\n")
        # A backtick run with a backtick in its info string opens no block, so the span after it
        # is read.
        text = (GOOD_SKILL + "Run `go vet\n--all` there.\n\n" + fences
                + "```a`b\nRun `go vet\n--all` too.\n")
        write(self.root, skill, text)
        lines = [GOOD_SKILL.count("\n") + 1, text.count("\n") - 1]
        want = [f"{skill}:{n}: a code span breaks onto the next line" for n in lines]
        self.assertEqual(self.lint()[1], want)

    def test_a_heading_follows_a_blank_line_and_no_blank_line_doubles(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        ref = ".claude/skills/good-skill/references/r.md"
        # A bullet running into a heading, a doubled blank and a heading after a closing fence
        # are reported; a fenced block's own lines, a #N opening a line and a blank line before
        # the last newline are not.
        text = (GOOD_SKILL + "- **Probe.** p.\n## Runs on\n\nText.\n\n\n"
                "```\n# a comment\n\n\n```\n## After a fence\n\nText.\n#2587 opens no heading.\n"
                "\n## Spaced\n\nEnd.\n\n")
        write(self.root, skill, text)
        write(self.root, ref,
              GOOD_REFERENCE + "## Next\n`next`\n\n- **Rule.** x.\n- **Why.** y (#1).\n")
        n, m = GOOD_SKILL.count("\n") + 1, GOOD_REFERENCE.count("\n") + 1
        heading = "a heading follows a line that is not blank"
        want = [f"{skill}:{n + 1}: {heading}", f"{skill}:{n + 5}: two blank lines in a row",
                f"{skill}:{n + 11}: {heading}", f"{ref}:{m}: {heading}"]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_heading_is_read_as_commonmark_reads_one(self):
        # A heading straight after the frontmatter, a line indented four spaces and one after a
        # line of spaces alone are not reported; six #, a bare # and # before a tab open headings.
        skill = ".claude/skills/good-skill/SKILL.md"
        text = (GOOD_SKILL.replace("---\n\n", "---\n# Title\n\n", 1)
                + "Text.\n    ## Four spaces\n\nText.\n###### Six\n\nText.\n#\n\n"
                "Text.\n#\tTab\n\nText.\n   \n## After spaces\n\nEnd.\n")
        write(self.root, skill, text)
        lines = text.split("\n")
        heading = "a heading follows a line that is not blank"
        want = [f"{skill}:{lines.index(line) + 1}: {heading}"
                for line in ("###### Six", "#", "#\tTab")]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_section_wrapped_onto_the_next_line_is_checked_once(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, skill, GOOD_SKILL + "See architecture\n"
              "§99.1 and architecture §97.1, then architecture §\n98.2, but architecture §4.3 holds.\n")
        n = GOOD_SKILL.count("\n") + 1
        want = [f"{skill}:{n}: docs/architecture.md has no section 99.1",
                f"{skill}:{n + 1}: docs/architecture.md has no section 97.1",
                f"{skill}:{n + 1}: docs/architecture.md has no section 98.2"]
        self.assertEqual(self.lint()[1], want)

    def test_a_section_naming_no_document_is_reported(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, skill, GOOD_SKILL + "See architecture §4.3 and §4.3, RFC 3986 §5.2, or\n"
              "architecture.md\n§4.3.\n")
        n = GOOD_SKILL.count("\n") + 1
        want = f"{skill}:{n}: a § names no document: name it first, as in architecture §N"
        self.assertEqual(self.lint()[1], [want])

    def test_a_design_citation_naming_no_file_or_a_bare_section_is_reported(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, skill, GOOD_SKILL + "See `docs/ir/gone.md#x` and models §4.3.\n")
        n = GOOD_SKILL.count("\n") + 1
        want = [f"{skill}:{n}: a § names no document: name it first, as in architecture §N",
                f"{skill}:{n}: docs/ir/gone.md#x does not exist"]
        self.assertEqual(sorted(self.lint()[1]), sorted(want))

    def test_a_scalar_is_read_as_yaml_reads_it(self):
        cases = {"Use when: plain": "Use when: plain", "'it''s'": "it's",
                 '"a \\"b\\" \\\\c"': 'a "b" \\c', "''": "", "": "",
                 '"x" # a comment': "x", "'x'\t# a comment": "x",
                 ">-": None, "|": None, "'open": None, '"open': None, '"ends in \\"': None,
                 "'it''": None, '"x" b': None, '"x"#c': None}
        for value, want in cases.items():
            with self.subTest(value=value):
                self.assertEqual(skills_lint.scalar(value), want)

    def test_a_quoted_value_is_read_as_yaml_reads_it_and_a_block_scalar_is_refused(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        body = GOOD_SKILL.split("---\n", 2)[2]
        spans = f"{skill}:1: description is not a one-line plain or quoted value; write it as one"
        cases = [
            ('name: "good-skill"\ndescription: "Use when quoted: \\"as told\\"."\n', []),
            ("name: good-skill\ndescription: 'Use when it''s quoted: once.'\n", []),
            ("name: good-skill\ndescription: >-\n  Use when folded.\n", [spans]),
            ('name: good-skill\ndescription: "Use when\n  never closed."\n', [spans]),
        ]
        for front, want in cases:
            with self.subTest(front=front):
                write(self.root, skill, f"---\n{front}---\n{body}")
                self.assertEqual(self.lint()[1], want)
        # A value the lint does not read leaves the body's limit checked.
        long = "word " * 501 + body
        write(self.root, skill, f"---\n{cases[2][0]}---\n{long}")
        words = len(long.split())
        self.assertEqual(self.lint()[1], [spans, f"{skill}: body is {words} words, over 500"])

    def test_a_name_is_held_to_the_specification(self):
        for name in ("double--hyphen", "-leading", "trailing-", "x" * 65):
            with self.subTest(name=name):
                skill = f".claude/skills/{name}/"
                write(self.root, skill + "SKILL.md",
                      f"---\nname: {name}\ndescription: Use when testing.\n---\n")
                _, got = self.lint()
                want = (f"{skill}SKILL.md:1: name {name!r} is not 1-64 lowercase letters and "
                        "digits joined by single hyphens")
                self.assertIn(want, got)
                (self.root / skill / "SKILL.md").unlink()
                (self.root / skill).rmdir()
        write(self.root, ".claude/skills/" + "x" * 64 + "/SKILL.md",
              "---\nname: " + "x" * 64 + "\ndescription: Use when testing.\n---\n")
        self.assertEqual(self.lint()[1], [], "64 characters is within the limit")

    def test_a_positional_placeholder_is_refused_in_a_body_and_kept_in_a_reference(self):
        skill = ".claude/skills/good-skill/"
        awk = "Run `awk '{print c\":\"$0}'` and `awk '{print $(0)}'`.\n"
        write(self.root, skill + "SKILL.md", GOOD_SKILL + "```bash\nsed -n \"$1p\"\n```\n" + awk)
        write(self.root, skill + "references/r.md", "# R\n\n" + awk + "\n" + RULE)
        lines = len(GOOD_SKILL.split("\n"))
        message = ("a $ before a digit is replaced by the skill's arguments when it loads; "
                   "spell an awk field $(N) and a shell parameter ${N}")
        self.assertEqual(self.lint()[1], [f"{skill}SKILL.md:{lines + 1}: {message}",
                                          f"{skill}SKILL.md:{lines + 3}: {message}"])

    def test_a_description_is_held_to_500_characters(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        body = GOOD_SKILL.split("---\n", 2)[2]
        over = f"{skill}:1: description is 501 characters, over 500"
        for size, want in ((500, []), (501, [over])):
            with self.subTest(size=size):
                description = "Use when " + "x" * (size - len("Use when "))
                front = f"---\nname: good-skill\ndescription: {description}\n---\n"
                write(self.root, skill, front + body)
                self.assertEqual(self.lint()[1], want)

    def test_frontmatter_holds_only_fields_once_and_values_yaml_reads_whole(self):
        skill = ".claude/skills/good-skill/SKILL.md"
        write(self.root, skill, "---\nname: good-skill\n"
              "description: Use when testing: a colon.\n"
              "descripton: typo\n"
              "license: MIT #note\n"
              "compatibility: Needs git:\n"
              "name: good-skill\n"
              "metadata:\n  author: x\n"
              "allowed-tools: 'Bash(a: b) #ok'\n"
              "# a comment\n"
              "not a key\n"
              "---\n" + GOOD_SKILL.split("---\n", 2)[2])
        _, got = self.lint()
        want = [
            f"{skill}:3: description holds an unquoted ':', which YAML refuses: quote it",
            f"{skill}:4: descripton is not a frontmatter field (name, description, license, "
            "compatibility, metadata, allowed-tools)",
            f"{skill}:5: license holds ' #', which YAML reads as a comment that cuts the value: "
            "quote it",
            f"{skill}:6: compatibility holds an unquoted ':', which YAML refuses: quote it",
            f"{skill}:7: name is set twice, and YAML keeps only the last",
            f"{skill}:12: frontmatter line is no key: value",
        ]
        self.assertEqual(sorted(got), sorted(want), "\n".join(got))

    def test_a_memory_link_is_caught_and_a_bracket_class_is_not(self):
        write(self.root, ".claude/skills/good-skill/references/r.md",
              "# R\n\nSee [" "[some-note]] and grep '[[:space:]]'.\n\n" + RULE)
        _, got = self.lint()
        want = ".claude/skills/good-skill/references/r.md:3: names one machine or a memory link"
        self.assertEqual(got, [want])

    def test_each_rule_problem_is_reported(self):
        ref = ".claude/skills/good-skill/references/r.md"
        bad = ("# R\n\n"
               "## No key\n\n- **Rule.** x.\n- **Why.** y (#1).\n\n"
               + RULE + "\n"
               "## Twice\n`do-the-thing`\n\n- **Rule.** x.\n- **Why.** y (#1).\n\n"
               "## Extra bullet\n`extra`\n\n- **Rule.** x.\n- **Also.** z.\n- **Why.** y (#1).\n\n"
               "## Seen\n`seen`\n\n- **Rule.** x.\n- **Why.** y (#1).\n- **Seen in #2** (a): q\n\n"
               "## No why\n`no-why`\n\n- **Rule.** x.\n- **Probe.** p.\n\n"
               "## Uncited\n`uncited`\n\n- **Rule.** x.\n- **Why.** It broke.\n\n"
               "## Long\n`long`\n\n- **Rule.** " + "word " * 150 + "\n- **Why.** y (#1).\n")
        write(self.root, ref, bad)
        _, got = self.lint()
        want = [
            f"{ref}:3: a rule's heading must be followed by its `key`",
            f"{ref}:17: key do-the-thing is also used at {ref}:9",
            f"{ref}:22: rule extra has Rule, Also, Why bullets, "
            "not Rule, Why and an optional Probe",
            f"{ref}:34: rule seen has a line that is no bullet of it",
            f"{ref}:36: rule no-why has Rule, Probe bullets, not Rule, Why and an optional Probe",
            f"{ref}:42: rule uncited cites no PR or issue in its Why",
            f"{ref}:48: rule long is 159 words, over 150",
        ]
        self.assertEqual(sorted(got), sorted(want), "\n".join(got))

    def test_an_import_outside_the_standard_library_is_reported(self):
        write(self.root, ".claude/skills/other-skill/SKILL.md",
              "---\nname: other-skill\ndescription: Use when testing.\n---\n\n"
              "Run `scripts/shared.py`.\n")
        script(self.root, ".claude/skills/other-skill/scripts/shared.py", HEADER + "x = 1\n")
        write(self.root, ".claude/skills/other-skill/scripts/test_shared.py", "import shared\n")
        script(self.root, ".claude/skills/good-skill/scripts/tool.py",
               HEADER + "import json\nimport concurrent.futures\nfrom os import path\n"
               "import no_such_module_anywhere\nimport shared\n")
        _, got = self.lint()
        want = (".claude/skills/good-skill/scripts/tool.py:8: "
                "imports no_such_module_anywhere, outside the standard library")
        self.assertEqual(got, [want])

    def test_a_script_declares_python_3_14_in_its_script_block(self):
        tool = ".claude/skills/good-skill/scripts/tool.py"
        want = f'{tool}: declares no `requires-python = ">=3.14"` script block'
        for text in ("import json\n", HEADER.replace("3.14", "3.9") + "import json\n"):
            with self.subTest(text=text):
                script(self.root, tool, text)
                self.assertEqual(self.lint()[1], [want])

    def test_a_script_runs_on_its_own_under_python_3_14(self):
        tool = ".claude/skills/good-skill/scripts/tool.py"
        first = f"{tool}: has no `#!/usr/bin/env python3.14` first line"
        cases = [(HEADER, 0o755, first), ("#!/usr/bin/env python3\n" + HEADER, 0o755, first),
                 ("\n" + SHEBANG + HEADER, 0o755, first),
                 (SHEBANG + HEADER, 0o644, f"{tool}: is not executable")]
        for text, mode, want in cases:
            with self.subTest(text=text, mode=oct(mode)):
                write(self.root, tool, text + "import json\n").chmod(mode)
                self.assertEqual(self.lint()[1], [want])


class ArgumentsTest(unittest.TestCase):
    def test_an_argument_is_refused_before_anything_is_linted(self):
        for argv in (["--strict"], [".claude/skills/one-skill"]):
            with self.subTest(argv=argv):
                with mock.patch.object(skills_lint, "findings") as lint, \
                        contextlib.redirect_stderr(io.StringIO()), \
                        self.assertRaises(SystemExit) as e:
                    skills_lint.main(argv)
                self.assertEqual(e.exception.code, 2)
                lint.assert_not_called()

    def test_a_tree_with_no_repository_is_told_how_to_make_one(self):
        hint = "; in a copy git archive unpacked, run git init and git add -A first\n"
        # git's own reason leads, as a refusal inside a .git directory is no missing repository.
        cases = (("no repository",
                  "fatal: not a git repository (or any of the parent directories): .git\n",
                  "fatal: not a git repository (or any of the parent directories): .git"),
                 ("inside .git", "fatal: this operation must be run in a work tree\n",
                  "fatal: this operation must be run in a work tree"),
                 ("a reason over lines",
                  "fatal: detected dubious ownership in repository at '/r'\n"
                  "To add an exception for this directory, call:\n\n"
                  "\tgit config --global --add safe.directory /r\n",
                  "fatal: detected dubious ownership in repository at '/r'"),
                 ("a path holding a line separator",
                  "fatal: detected dubious ownership in repository at '/r\u2028s'\n",
                  "fatal: detected dubious ownership in repository at '/r\u2028s'"),
                 ("git said nothing", "", "git rev-parse exited 128"))
        for name, stderr, said in cases:
            with self.subTest(name):
                err = io.StringIO()
                refused = subprocess.CalledProcessError(
                    128, ["git", "rev-parse", "--show-toplevel"], "", stderr)
                with mock.patch.object(skills_lint, "git", side_effect=refused), \
                        mock.patch.object(skills_lint, "findings") as lint, \
                        contextlib.redirect_stderr(err):
                    self.assertEqual(skills_lint.main([]), 2)
                self.assertEqual(err.getvalue(), f"skills_lint: {said}{hint}")
                lint.assert_not_called()

    def test_no_git_or_no_working_directory_is_one_line_not_a_traceback(self):
        with tempfile.TemporaryDirectory() as d:
            gone = Path(d) / "gone"
            gone.mkdir()
            cases = (("no git on PATH", d, str(gone), False),
                     ("a removed working directory", gone, os.environ["PATH"], True))
            for name, cwd, path, remove in cases:
                with self.subTest(name):
                    with contextlib.chdir(cwd), mock.patch.dict(os.environ, {"PATH": path}), \
                            mock.patch.object(skills_lint, "findings") as lint, \
                            contextlib.redirect_stderr(io.StringIO()) as err:
                        if remove:
                            gone.rmdir()
                        code = skills_lint.main([])
                    self.assertEqual(code, 2)
                    self.assertRegex(err.getvalue(), r"^skills_lint: \[Errno 2\] [^\n]*\n$")
                    lint.assert_not_called()

    def test_help_prints_the_usage_and_lints_nothing(self):
        out = io.StringIO()
        with mock.patch.object(skills_lint, "findings") as lint, \
                contextlib.redirect_stdout(out), self.assertRaises(SystemExit) as e:
            skills_lint.main(["--help"])
        self.assertEqual(e.exception.code, 0)
        self.assertIn("Hold the skills under .claude/skills", out.getvalue())
        lint.assert_not_called()


class LoadTreeTest(unittest.TestCase):
    def test_top_level_entries_and_every_file_path_are_read(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            env = {**os.environ, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
                   "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}
            git = ["git", "-C", d]
            subprocess.run(git + ["init", "-q"], check=True, env=env)
            write(root, "ir/a.go", "package ir\n")
            write(root, "ir/gone.go", "package ir\n")
            # Names git would quote and escape, as it does one holding a non-ASCII letter.
            write(root, "données/b.go", "package d\n")
            write(root, ".gitignore", "out/\n")
            subprocess.run(git + ["add", "-A"], check=True, env=env)
            subprocess.run(git + ["commit", "-qm", "x"], check=True, env=env)
            write(root, "scripts/new.py", "")
            write(root, "notes/café.md", "")
            write(root, "out/built.txt", "")
            # A tracked file deleted mid-change, as before a git rm.
            (root / "ir" / "gone.go").unlink()
            top_level, known = skills_lint.load_tree(root)
        self.assertEqual(top_level, {".claude", ".gitignore", "ir", "données"})
        self.assertEqual(known, {".gitignore", "ir/a.go", "données/b.go", "scripts/new.py",
                                 "notes/café.md"},
                         "untracked files count, and ignored or deleted ones do not")


# What a user's or the system's git configuration would hold to change what the tree lists: an
# excludes file hiding every untracked file.
CONFIGURATION = "[core]\n\texcludesFile = {excludes}\n"


def documented_keys() -> list[str]:
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists
    none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


def every_key(excludes: str) -> dict[str, str]:
    """GIT_CONFIG_COUNT and its pairs setting every documented key: core.excludesFile to excludes,
    core.quotePath to true, every other to "1", as the lint sets the caller's configuration aside
    and no value reaches git."""
    values = {"core.excludesFile": excludes, "core.quotePath": "true"}
    for key in documented_keys():
        values.setdefault(key, "1")
    environment = {"GIT_CONFIG_COUNT": str(len(values))}
    for index, (key, value) in enumerate(sorted(values.items())):
        environment[f"GIT_CONFIG_KEY_{index}"] = key
        environment[f"GIT_CONFIG_VALUE_{index}"] = value
    return environment


class IsolationTest(unittest.TestCase):
    """The tree and the Go toolchain's sources are read alike whatever configuration or
    environment the caller's git and go would read: every key git documents, the user's, the
    system's and the XDG configuration and excludes, git's own variables and go's settings."""

    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        folder = Path(work.name)
        self.root, other = folder / "repo", folder / "other"
        env = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
               "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
               "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}
        for repository, name in ((self.root, "ir/a.go"), (other, "elsewhere/b.go")):
            write(repository, name, "package x\n")
            for args in (["init", "-q"], ["add", "-A"], ["commit", "-qm", "x"]):
                subprocess.run(["git", "-C", str(repository), *args], check=True,
                               capture_output=True, env=env)
        # Untracked, so an excludes file of the caller's would hide it.
        write(self.root, "notes/new.md", "")
        excludes = folder / "excludes"
        excludes.write_text("*\n")
        configuration = CONFIGURATION.format(excludes=excludes)
        write(folder, "global", configuration)
        write(folder, "home/.gitconfig", configuration)
        write(folder, "xdg/git/config", configuration)
        write(folder, "xdg/git/ignore", "*\n")
        write(folder, "xdg/go/env", "GOTOOLCHAIN=bogus\n")
        write(folder, "goenv", "GOTOOLCHAIN=bogus\n")
        self.git_rows = {
            "every documented key": every_key(str(excludes)),
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS": f"'core.excludesfile'='{excludes}'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home")},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIR": {"GIT_DIR": str(other / ".git")}}
        self.go_rows = {
            "GOENV": {"GOENV": str(folder / "goenv")},
            "GOTOOLCHAIN": {"GOTOOLCHAIN": "bogus"},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg")}}

    def test_the_tree_is_listed_alike_whatever_git_the_caller_configures(self):
        alone = skills_lint.load_tree(self.root)
        self.assertIn("notes/new.md", alone[1])
        for row, environment in self.git_rows.items():
            with self.subTest(row=row), mock.patch.dict(os.environ, environment):
                self.assertEqual(skills_lint.load_tree(self.root), alone)

    def test_the_toolchains_sources_are_found_alike_whatever_go_the_caller_configures(self):
        alone = skills_lint.go_sources(self.root)
        self.assertIsNotNone(alone)
        for row, environment in self.go_rows.items():
            with self.subTest(row=row), mock.patch.dict(os.environ, environment):
                self.assertEqual(skills_lint.go_sources(self.root), alone)

    def test_safe_directories_are_read_in_scope_order_byte_for_byte(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        settings = Path(work.name, "global")
        settings.write_bytes(b"[safe]\n\tdirectory = /a\n\tdirectory =\n\tdirectory = /b\n")
        unusual = os.fsdecode(b"/caf\xe9")
        environment = {"GIT_CONFIG_GLOBAL": str(settings), "GIT_CONFIG_NOSYSTEM": "1",
                       "GIT_CONFIG_COUNT": "2", "GIT_CONFIG_KEY_0": "safe.directory",
                       "GIT_CONFIG_VALUE_0": "/c", "GIT_CONFIG_KEY_1": "safe.directory",
                       "GIT_CONFIG_VALUE_1": unusual}
        skills_lint.safe_directories.cache_clear()
        self.addCleanup(skills_lint.safe_directories.cache_clear)
        with mock.patch.dict(os.environ, environment):
            self.assertEqual(skills_lint.safe_directories(), ("/b", "/c", unusual))

    def test_the_callers_safe_directories_are_carried_in(self):
        home = self.root.parent / "safe-home"
        write(home, ".gitconfig", "[safe]\n\tdirectory = /somewhere\n")
        skills_lint.safe_directories.cache_clear()
        self.addCleanup(skills_lint.safe_directories.cache_clear)
        with mock.patch.dict(os.environ, {"HOME": str(home)}):
            command = skills_lint.git_command(self.root, "ls-files")
        self.assertIn("safe.directory=/somewhere", command)


# The helpers each script copies to run git, and go where it runs go, with the caller's settings
# set aside: a script holding any of them holds skills_lint's own text of each.
GIT_HELPERS = ("SAFE_SCOPES", "safe_directories", "git_environment")
GO_HELPERS = ("GO_KEPT", "go_environment")
COPIES = {"morphic-designing-code/scripts/declarations.py": GIT_HELPERS + GO_HELPERS,
          "morphic-verifying-changes/scripts/plant.py": GIT_HELPERS + GO_HELPERS,
          "morphic-verifying-changes/scripts/sweep.py": GIT_HELPERS + GO_HELPERS,
          "morphic-reviewing-prs/scripts/removed_spans.py": GIT_HELPERS,
          "morphic-shipping-prs/scripts/subjects.py": GIT_HELPERS}
# The helpers the scripts writing a revision's blobs share, and the scripts holding a copy.
BLOB_HELPERS = ("batch_contents", "inside")
BLOB_COPIES = ("morphic-designing-code/scripts/declarations.py",
               "morphic-verifying-changes/scripts/sweep.py")
# How skills_lint reads a skill's Markdown, as CommonMark does, and the scripts holding a copy.
MARKDOWN_HELPERS = ("FENCE", "HEADING", "fenced_lines")
MARKDOWN_COPIES = ("morphic-reviewing-prs/scripts/removed_spans.py",)


def definitions(path: Path) -> dict[str, str]:
    """Each name a script defines at its top level, with the text ast.unparse gives its
    definition, decorators and docstrings included and comments not."""
    named = {}
    for node in ast.parse(path.read_text()).body:
        if isinstance(node, (ast.FunctionDef, ast.ClassDef)):
            named[node.name] = ast.unparse(node)
        elif isinstance(node, ast.Assign):
            for target in node.targets:
                if isinstance(target, ast.Name):
                    named[target.id] = ast.unparse(node)
    return named


class HelperCopiesTest(unittest.TestCase):
    def test_each_script_copies_the_isolation_helpers_as_skills_lint_writes_them(self):
        own = definitions(HERE / "skills_lint.py")
        helpers = GIT_HELPERS + GO_HELPERS
        scripts = sorted(path for path in HERE.parent.parent.glob("*/scripts/*.py")
                         if not path.name.startswith("test_") and path.name != "skills_lint.py")
        holding = {}
        for script in scripts:
            names = [name for name in helpers if name in definitions(script)]
            if names:
                holding[script.relative_to(HERE.parent.parent).as_posix()] = names
        self.assertEqual(holding, {path: list(names) for path, names in COPIES.items()})
        for path in COPIES:
            copy = definitions(HERE.parent.parent / path)
            for name in COPIES[path]:
                with self.subTest(script=path, helper=name):
                    self.assertEqual(copy[name], own[name])

    def test_the_scripts_writing_a_revisions_blobs_copy_their_helpers_alike(self):
        scripts = sorted(path for path in HERE.parent.parent.glob("*/scripts/*.py")
                         if not path.name.startswith("test_"))
        holding = [path.relative_to(HERE.parent.parent).as_posix() for path in scripts
                   if any(name in definitions(path) for name in BLOB_HELPERS)]
        self.assertEqual(holding, sorted(BLOB_COPIES))
        first, *rest = (definitions(HERE.parent.parent / path) for path in BLOB_COPIES)
        for path, copy in zip(BLOB_COPIES[1:], rest, strict=True):
            for name in BLOB_HELPERS:
                with self.subTest(script=path, helper=name):
                    self.assertEqual(copy.get(name), first[name])

    def test_the_scripts_reading_markdown_copy_skills_lints_reading(self):
        own = definitions(HERE / "skills_lint.py")
        scripts = sorted(path for path in HERE.parent.parent.glob("*/scripts/*.py")
                         if not path.name.startswith("test_") and path.name != "skills_lint.py")
        holding = [path.relative_to(HERE.parent.parent).as_posix() for path in scripts
                   if any(name in definitions(path) for name in MARKDOWN_HELPERS)]
        self.assertEqual(holding, sorted(MARKDOWN_COPIES))
        for path in MARKDOWN_COPIES:
            copy = definitions(HERE.parent.parent / path)
            for name in MARKDOWN_HELPERS:
                with self.subTest(script=path, helper=name):
                    self.assertEqual(copy.get(name), own[name])


class GoEnvironmentTest(unittest.TestCase):
    def test_go_keeps_where_things_live_and_how_modules_are_fetched_and_drops_the_rest(self):
        caller = {"PATH": "/bin", "GOPROXY": "https://proxy.example", "GOAUTH": "netrc",
                  "GOVCS": "*:git", "GONOSUMDB": "example.com", "GOFLAGS": "-mod=mod",
                  "GOOS": "plan9", "GOOGLE_CLOUD_PROJECT": "p", "CGO_ENABLED": "0"}
        with mock.patch.dict(os.environ, caller, clear=True):
            environment = skills_lint.go_environment()
        self.assertEqual(environment, {"PATH": "/bin", "GOPROXY": "https://proxy.example",
                                       "GOAUTH": "netrc", "GOVCS": "*:git",
                                       "GONOSUMDB": "example.com", "GOENV": "off",
                                       "GOWORK": "off"})


class GoSourcesTest(unittest.TestCase):
    def go_env(self, stdout: str = "", fail: Exception | None = None) -> Path | None:
        root = Path("module")

        def run(*args, **kwargs):
            # Asked elsewhere, go may name the toolchain of another module, or of none.
            self.assertEqual(kwargs.get("cwd"), root, "go is asked at the root")
            # A failing go is trusted for nothing it printed, and a GOROOT that is not UTF-8 still
            # decodes rather than crashing the run.
            self.assertTrue(kwargs.get("check"), "a failing go raises")
            self.assertEqual(kwargs.get("errors"), "replace", "undecodable bytes are replaced")
            if fail:
                raise fail
            return subprocess.CompletedProcess(args, 0, stdout=stdout)
        with mock.patch.object(skills_lint.subprocess, "run", run):
            return skills_lint.go_sources(root)

    def test_the_toolchain_src_is_found_or_none_is_trusted(self):
        with tempfile.TemporaryDirectory() as d, contextlib.chdir(d):
            # A src below the cwd, which a relative or empty answer would otherwise reach.
            (Path(d) / "src").mkdir()
            (Path(d) / "goroot" / "src").mkdir(parents=True)
            self.assertEqual(self.go_env(d + "/goroot\n"), Path(d) / "goroot" / "src")
            self.assertIsNone(self.go_env(d + "/absent\n"), "a GOROOT with no src")
            self.assertIsNone(self.go_env("\n"), "an empty answer")
            self.assertIsNone(self.go_env("goroot\n"), "a relative answer")
        self.assertIsNone(self.go_env(fail=FileNotFoundError("go")), "no go on the PATH")
        self.assertIsNone(self.go_env(fail=subprocess.CalledProcessError(1, "go")), "go failing")

    def test_a_run_lints_with_the_toolchain_go_names_at_the_root(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d) / "repo"
            fixture(root)
            skill = ".claude/skills/good-skill/SKILL.md"
            write(root, skill, GOOD_SKILL + "Read `internal/runtime/maps`.\n")
            subprocess.run(["git", "-C", str(root), "init", "-q"], check=True)
            subprocess.run(["git", "-C", str(root), "add", "-A"], check=True)
            src = Path(d) / "goroot" / "src"
            write(src, "internal/runtime/maps/map.go", "package maps\n")
            asked = []
            with mock.patch.object(skills_lint, "go_sources", lambda at: asked.append(at) or src):
                self.assertEqual(skills_lint.findings(root), (1, []))
            self.assertEqual(asked, [root], "go is asked once, at the root")
            with mock.patch.object(skills_lint, "go_sources", lambda at: None), \
                    self.assertRaisesRegex(
                        RuntimeError,
                        "cannot locate the Go toolchain's sources; standard-library paths not "
                        "checked",
                    ):
                skills_lint.findings(root)

    def test_missing_go_stops_with_one_line_and_no_path_findings(self):
        git = shutil.which("git")
        self.assertIsNotNone(git, "git must be on PATH")
        with tempfile.TemporaryDirectory() as d:
            root = Path(d) / "repo"
            fixture(root)
            skill = ".claude/skills/good-skill/SKILL.md"
            write(root, skill, GOOD_SKILL + "Read `encoding/json/v2` and `internal/runtime/maps`.\n")
            subprocess.run([git, "-C", str(root), "init", "-q"], check=True)
            subprocess.run([git, "-C", str(root), "add", "-A"], check=True)
            only_git = Path(d) / "bin"
            only_git.mkdir()
            (only_git / "git").symlink_to(git)
            env = {**os.environ, "PYTHONDONTWRITEBYTECODE": "1"}
            run = subprocess.run(
                ["env", f"PATH={only_git}", sys.executable, str(HERE / "skills_lint.py")],
                cwd=root, capture_output=True, text=True, env=env,
            )
        self.assertEqual(run.returncode, 2, run.stdout + run.stderr)
        self.assertEqual(run.stdout, "")
        self.assertEqual(
            run.stderr,
            "skills_lint: cannot locate the Go toolchain's sources; standard-library paths not "
            "checked\n",
        )
        self.assertNotIn("encoding/json/v2", run.stdout + run.stderr)
        self.assertNotIn("internal/runtime/maps", run.stdout + run.stderr)


class MainTest(unittest.TestCase):
    def run_lint(self, cwd: Path) -> tuple[int, str]:
        out = io.StringIO()
        with contextlib.chdir(cwd), contextlib.redirect_stdout(out), \
                contextlib.redirect_stderr(out):
            return skills_lint.main([]), out.getvalue()

    def test_each_outcome_has_its_exit_status(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d) / "repo"
            fixture(root)
            subprocess.run(["git", "-C", str(root), "init", "-q"], check=True)
            subprocess.run(["git", "-C", str(root), "add", "-A"], check=True)
            code, out = self.run_lint(root)
            self.assertEqual((code, out), (0, "skills_lint: clean (1 skills)\n"))
            # Seen only in the skill files the lint lists from git, not by any rule check.
            skill = root / ".claude/skills/good-skill/SKILL.md"
            skill.write_text(skill.read_text() + "Kept at /U" "sers/someone.\n")
            code, out = self.run_lint(root)
            self.assertEqual(code, 1, out)
            self.assertIn("names one machine or a memory link", out)
            outside = Path(d) / "outside"
            outside.mkdir()
            self.assertEqual(self.run_lint(outside)[0], 2, "a directory outside any repository")

    def test_a_tree_with_no_skill_is_no_pass(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            subprocess.run(["git", "-C", str(root), "init", "-q"], check=True)
            skills = root / ".claude/skills"
            for state in ("no skills directory", "an empty one", "one holding only a file"):
                with self.subTest(state=state):
                    code, out = self.run_lint(root)
                    self.assertEqual(code, 2, out)
                    self.assertIn("found no skill", out)
                    self.assertNotIn("clean", out)
                skills.mkdir(parents=True, exist_ok=True)
                if state == "an empty one":
                    (skills / "README.md").write_text("x\n")


class UnexpectedErrorTest(unittest.TestCase):
    def test_an_unexpected_error_exits_2_never_a_verdict(self):
        # Every command the script runs fails in a way no handler of its own expects.
        crash = ("import runpy, subprocess, sys\n"
                 "def broken(*args, **kwargs): raise ZeroDivisionError('planted')\n"
                 "subprocess.run = broken\n"
                 f"sys.argv = [{str(HERE / 'skills_lint.py')!r}]\n"
                 "runpy.run_path(sys.argv[0], run_name='__main__')\n")
        run = subprocess.run([sys.executable, "-c", crash], capture_output=True, text=True,
                             env={**os.environ, "PYTHONDONTWRITEBYTECODE": "1"})
        self.assertEqual(run.returncode, 2, run.stderr)
        self.assertIn("ZeroDivisionError: planted", run.stderr)


if __name__ == "__main__":
    unittest.main()
