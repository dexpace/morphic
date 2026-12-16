#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""List each span of a base's skill words that a change removes, by the rule it sat in and where its
words are at the head, so that a review places every one without an aligner of its own.

Usage: python3.14 .claude/skills/morphic-reviewing-prs/scripts/removed_spans.py [--rename OLD=NEW]... BASE [HEAD]

The change is BASE...HEAD, from their merge base, over `.claude/skills/*.md` and `CLAUDE.md`, as
references/claims-and-process.md#cut-against-mains-words reads it, git run at the repository's top
level wherever the script is called; a change touching none of them prints the summary alone. Each
changed file at the base is cut into units, its fences and headings read as CommonMark reads them,
by FENCE, HEADING and fenced_lines copied from skills_lint, and an opening --- no later --- closes
read as body, not frontmatter: a rule by its key, wherever the head holds it; a section by its
heading, in its own file or else the one file holding that heading; a file's preamble by its file or
title; a frontmatter field by its file and name. --rename maps a key or heading the change renamed,
and one whose OLD names no rule's key or heading at the base exits 2, as a mistyped one would leave
that unit's words unplaced.
A unit's words are its whitespace-split tokens, a rule's key line and a section's heading left out.
A prose word is compared with its edges' punctuation off and its case folded; a word a code span or
a fenced block holds is compared as written, the span's backticks and the punctuation outside it
off, so a flag or a pattern changed in a command is a span. A code span is read across the lines
of its block, which a blank line, a fence, a heading, a list item or a table row ends. Either way a
citation's file is left out, so a rule cited by another path is the same word; a key --rename maps
is the same word cited by either name.

Each unit's words at the base are aligned with its words at the head, and each run the head does not
keep in place is a span. A span's words are then matched, each head word once, among the head unit's
words the alignment left over and the words of every rule the head unit cites, which is where a rule
split from it sits. A match is a run of at least three words found in a row in one of them, a span
shorter than that counting the base words beside it, so it matches only whole, and a common word or
pair found elsewhere is no match. A span prints with its base line, then where its matched words
are: "found at" lines of its own unit, "in `key` at" lines of a cited rule, and "left:" the words no
run matched. Those lines are word matches for the reader to read, not placements. A unit the head
does not hold prints all its words left. A span holding a line git marks as moved, by
references/claims-and-process.md#place-what-did-not-move's pinned colours, says so. The script
judges nothing: whether a left word is a stated change, and whether a word cap forced its cut, is
the reader's to settle.

A summary line counts the removed lines, those that rule's command keeps and those it marks moved,
the removed segments of `git diff --word-diff=porcelain`, file headers aside, and the spans matched
whole, matched in part and left. git runs with the caller's configuration and environment set aside,
each diff through git diff-tree, renames found as git diff finds them: plumbing reads none of the
repository's colour, prefix or context-size settings, which would move what the parsers read, and
the one it does, diff.suppressBlankEmpty, is pinned. Exit 0 once it prints, 2 when it cannot run.
"""

import argparse
import collections
import dataclasses
import difflib
import functools
import os
import re
import subprocess
import sys
import traceback
from collections.abc import Iterator

PATHSPEC = (".claude/skills/*.md", "CLAUDE.md")
TREES = (".claude/skills", "CLAUDE.md")
# A fenced block's opening or closing run, as CommonMark reads one: three or more backticks or
# tildes, indented by at most three spaces, then the info string.
FENCE = re.compile(r"^ {0,3}(`{3,}|~{3,})(.*)$")
# An ATX heading, as CommonMark reads one: one to six #, indented by at most three spaces, then a
# blank or the line's end, so #2543 and #key open none.
HEADING = re.compile(r"^ {0,3}#{1,6}(?:[ \t]|$)")
# A heading's level and text, its closing run of # and the blanks around it left out.
HEADING_PARTS = re.compile(r" {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*")
KEY_LINE = re.compile(r"`([a-z0-9][a-z0-9-]*)`")
FIELD = re.compile(r"([A-Za-z][\w-]*):(?: (.*))?")
CITE = re.compile(r"\.md#([a-z0-9][a-z0-9-]*)")
CITED_FILE = re.compile(r"[^\s#]*\.md#")
ANSI = re.compile(r"\x1b\[[0-9;]*m")
HUNK = re.compile(r"@@ -(\d+)(?:,\d+)? \+\d+(?:,\d+)? @@")
# The punctuation a prose word's edges may gain or lose in a rewording: none of it is a word of its
# own. A word a code span holds keeps its punctuation, as a flag's or a pattern's is its meaning.
EDGE = ".,;:!?()[]\"'`*—–"
BACKTICKS = re.compile(r"`+")
# A line opening a block of its own, a list item or a table row, which no code span runs into from
# the line before.
BLOCK_START = re.compile(r"^ {0,3}(?:[-*+]|\d+[.)])(?:[ \t]|$)|^ {0,3}\|")
# place-what-did-not-move's colours, pinned so a configured palette changes no escape.
COLOURS = ("-c", "color.diff.old=red", "-c", "color.diff.oldMoved=magenta")
REMOVED, MOVED = "\x1b[31m-", "\x1b[35m-"
DIFF = ("--no-ext-diff", "--no-textconv", "--text", "-l0")
# A patch's options beyond DIFF: renames found as git diff's default finds them, and an empty
# context line keeping its leading blank, which the parsers count a line by, whatever the
# repository's diff.suppressBlankEmpty.
PATCH = ("-c", "diff.suppressBlankEmpty=false", "diff-tree", "-r", "-p", "-M")
# The fewest words in a row a match takes, a span shorter than this counting the base words beside
# it: two common words in a row recur in any rule, as "a timeout" does in one whose command runs
# timeout, and would place a dropped span.
MIN_RUN = 3


@dataclasses.dataclass(frozen=True)
class Word:
    text: str
    norm: str
    line: int


@dataclasses.dataclass
class Unit:
    """A rule, section, preamble or frontmatter field of one file at one revision."""
    kind: str
    name: str
    path: str
    line: int
    words: list[Word] = dataclasses.field(default_factory=list)
    cites: list[str] = dataclasses.field(default_factory=list)

    def label(self) -> str:
        if self.kind == "rule":
            return f"`{self.name}`"
        if self.kind == "field":
            return f"frontmatter {self.name}"
        if self.kind == "preamble":
            return f"preamble of {self.name}" if self.name else "preamble"
        return self.name

    def norms(self) -> list[str]:
        return [word.norm for word in self.words]


def normal(token: str) -> str:
    """A prose token as words are compared: its edges' punctuation off, its case folded, and a
    citation's file left out, as a rule is found by its key wherever its file moved."""
    return CITED_FILE.sub("#", token.strip(EDGE).casefold())


def code_word(token: str) -> str:
    """A token a code span holds, cut to the span, as words are compared: as written, its backticks
    and a citation's file off, so -l and -L, or 'x?' and 'x', are two words."""
    return CITED_FILE.sub("#", token.replace("`", ""))


def code_marks(text: str) -> list[bool]:
    """Mark each character of one block's text that a code span holds, its backticks among them, as
    CommonMark reads one: a run of backticks opens a span the next run of as many closes, and a run
    no such run follows, or a backtick a backslash escapes outside a span, is a literal."""
    marks = [False] * len(text)
    at = 0
    while (run := BACKTICKS.search(text, at)) is not None:
        start, end = run.span()
        if start and text[start - 1] == "\\":
            at = start + 1  # the escaped backtick is a literal; the rest of its run may open a span
            continue
        size = end - start
        close = next((m for m in BACKTICKS.finditer(text, end) if len(m.group()) == size), None)
        if close is None:
            at = end
            continue
        marks[start:close.end()] = [True] * (close.end() - start)
        at = close.end()
    return marks


def line_marks(lines: list[str], fenced: list[bool]) -> list[list[bool]]:
    """Each line's code marks: every character of a fenced line, and in any other line those of the
    code spans of the block it sits in, as a span may run across a line break. A block ends at a
    blank, fenced or heading line, a heading being a block alone, and a list item or a table row
    opens a block of its own."""
    marks = [[fence] * len(line) for line, fence in zip(lines, fenced)]
    block: list[int] = []

    def close() -> None:
        flat = code_marks("\n".join(lines[index] for index in block))
        at = 0
        for index in block:
            marks[index] = flat[at:at + len(lines[index])]
            at += len(lines[index]) + 1
        block.clear()

    for index, (line, fence) in enumerate(zip(lines, fenced)):
        heading = not fence and HEADING.match(line)
        if fence or not line.strip() or heading or BLOCK_START.match(line):
            close()
        if not fence and line.strip():
            block.append(index)
            if heading:
                close()
    close()
    return marks


def renamed_citations(unit: Unit, renames: dict[str, str]) -> Unit:
    """unit with each citation of a key renames maps compared as a citation of its new name, so a
    rule cited by its old key at the base is the same word as by its new one at the head."""
    for index, word in enumerate(unit.words):
        key = word.norm.removeprefix("#")
        if word.norm.startswith("#") and key in renames:
            unit.words[index] = dataclasses.replace(word, norm=f"#{renames[key]}")
    return unit


def words_of(text: str, line: int, marks: list[bool] | None = None) -> list[Word]:
    """The words of one line, a token of punctuation alone being none. marks says which characters a
    code span holds, by line_marks; without it the line is read as a block alone. A token a span
    holds part of is compared from its first such character to its last, by code_word."""
    marks = code_marks(text) if marks is None else marks
    found = []
    for token in re.finditer(r"\S+", text):
        held = [at for at in range(*token.span()) if marks[at]]
        norm = code_word(text[held[0]:held[-1] + 1]) if held else normal(token.group())
        found.append(Word(token.group(), norm, line))
    return [word for word in found if word.norm]


def frontmatter(path: str, lines: list[str]) -> tuple[list[Unit], int]:
    """The fields of a leading --- block, each a unit, and the index of the line after it."""
    if not lines or lines[0] != "---" or "---" not in lines[1:]:
        return [], 0
    end = lines.index("---", 1)
    units: list[Unit] = []
    for index in range(1, end):
        field = FIELD.fullmatch(lines[index])
        if field:
            units.append(Unit("field", field.group(1), path, index + 1))
            units[-1].words += words_of(field.group(2) or "", index + 1)
        elif units:
            units[-1].words += words_of(lines[index], index + 1)
    return units, end + 1


def opens(lines: list[str], index: int, path: str) -> Unit | None:
    """The unit a heading at index opens, None where the line is no heading."""
    heading = HEADING_PARTS.fullmatch(lines[index]) if HEADING.match(lines[index]) else None
    if not heading:
        return None
    level, text = len(heading.group(1)), heading.group(2) or ""
    if level == 1:
        return Unit("preamble", text, path, index + 1)
    following = lines[index + 1].strip() if index + 1 < len(lines) else ""
    key = KEY_LINE.fullmatch(following)
    if key:
        unit = Unit("rule", key.group(1), path, index + 1)
        unit.words += words_of(lines[index], index + 1)
        return unit
    return Unit("section", f"{heading.group(1)} {text}", path, index + 1)


def fenced_lines(text: str) -> Iterator[tuple[int, str, bool]]:
    """Yield each line of text with its number and whether a fenced block holds it, its fences
    among it, as CommonMark reads one. A file's last newline ends its last line, opening none."""
    fence = ""
    for i, line in enumerate(text.removesuffix("\n").split("\n"), 1):
        run, info = m.groups() if (m := FENCE.match(line)) else ("", "")
        if not fence and run and not (run[0] == "`" and "`" in info):
            fence = run  # a backtick run with a backtick after it opens no block
            yield i, line, True
        elif fence and run[:1] == fence[0] and len(run) >= len(fence) and not info.strip():
            fence = ""  # only a bare run of the opening character, as long or longer, closes it
            yield i, line, True
        else:
            yield i, line, bool(fence)


def parse(path: str, text: str) -> list[Unit]:
    """Cut a Markdown file into its units, a heading in a fenced block opening none."""
    lines = text.split("\n")
    units, start = frontmatter(path, lines)
    current = Unit("preamble", "", path, start + 1)
    units.append(current)
    read = list(fenced_lines("\n".join(lines[start:])))
    marks = line_marks([line for _, line, _ in read], [fenced for _, _, fenced in read])
    for (number, line, fenced), line_mark in zip(read, marks):
        index = start + number - 1
        unit = None if fenced else opens(lines, index, path)
        if unit:
            current = unit
            units.append(current)
        elif not (current.kind == "rule" and index == current.line):
            # A rule's key line, the one after its heading, names it and holds none of its words.
            current.words += words_of(line, index + 1, line_mark)
        current.cites += CITE.findall(line)
    # The untitled preamble before a file's first heading is a unit only where it holds words.
    return [unit for unit in units if unit.words or unit.name or unit.kind != "preamble"]


class Head:
    """The head's units, found as references/claims-and-process.md#place-a-span-in-its-own-rule
    finds them."""

    def __init__(self, units: list[Unit], renames: dict[str, str]):
        self.renames = renames
        self.rules: dict[str, Unit] = {}
        self.preambles: dict[str, Unit] = {}
        self.by_place: dict[tuple[str, str, str], Unit] = {}
        self.by_name: dict[tuple[str, str], list[Unit]] = collections.defaultdict(list)
        for unit in units:
            if unit.kind == "rule":
                self.rules.setdefault(unit.name, unit)
                continue
            if unit.kind == "preamble":
                self.preambles.setdefault(unit.path, unit)
            self.by_place.setdefault((unit.kind, unit.path, unit.name), unit)
            if unit.name:
                self.by_name[(unit.kind, unit.name)].append(unit)

    def find(self, unit: Unit) -> Unit | None:
        """The head unit a base unit is: a rule by its key; any other in its own file by its name,
        a preamble by its file alone too; else the one unit elsewhere holding that name."""
        name = self.renamed(unit)
        if unit.kind == "rule":
            return self.rules.get(name)
        own = self.by_place.get((unit.kind, unit.path, name))
        if own is None and unit.kind == "preamble":
            own = self.preambles.get(unit.path)
        if own is not None:
            return own
        elsewhere = self.by_name.get((unit.kind, name), []) if name else []
        return elsewhere[0] if len(elsewhere) == 1 else None

    def renamed(self, unit: Unit) -> str:
        if unit.kind != "section":
            return self.renames.get(unit.name, unit.name)
        level, _, text = unit.name.partition(" ")
        return f"{level} {self.renames.get(text, text)}"

    def cited(self, unit: Unit) -> list[Unit]:
        """The rules a head unit cites, itself left out, in the order it first cites them."""
        keys = dict.fromkeys(key for key in unit.cites if key != unit.name or unit.kind != "rule")
        return [self.rules[key] for key in keys if key in self.rules]


@dataclasses.dataclass
class Span:
    words: list[Word]
    found: list[tuple[str, str, int] | None]
    moved: bool


@dataclasses.dataclass
class Carrier:
    """A run of head words a span's words may be matched in, each word matched once."""
    key: str
    path: str
    words: list[Word]
    used: list[bool]


def longest_run(span: list[Word], start: int, carriers: list[Carrier]) -> tuple[int, int, int]:
    """The longest run of span's words from start found in a row, unused, in one carrier: its
    length, the carrier's index and the run's start there, the first such where lengths tie."""
    best = (0, -1, -1)
    for index, carrier in enumerate(carriers):
        for at in range(len(carrier.words)):
            length = 0
            while (start + length < len(span) and at + length < len(carrier.words)
                   and not carrier.used[at + length]
                   and carrier.words[at + length].norm == span[start + length].norm):
                length += 1
            if length > best[0]:
                best = (length, index, at)
    return best


def beside_its_neighbours(base: list[Word], i1: int, i2: int,
                          carriers: list[Carrier]) -> tuple[int, int]:
    """Where base[i1:i2], shorter than MIN_RUN, is found whole and unused in one carrier between
    enough of the base words beside it to make a run of MIN_RUN: the carrier's index and the span's
    start there, or (-1, -1)."""
    span = [word.norm for word in base[i1:i2]]
    for index, carrier in enumerate(carriers):
        words = [word.norm for word in carrier.words]
        for at in range(len(words) - len(span) + 1):
            if words[at:at + len(span)] != span or any(carrier.used[at:at + len(span)]):
                continue
            before = i1 > 0 and at > 0 and words[at - 1] == base[i1 - 1].norm
            after = (i2 < len(base) and at + len(span) < len(words)
                     and words[at + len(span)] == base[i2].norm)
            if before + after >= MIN_RUN - len(span):
                return index, at
    return -1, -1


def match(base: list[Word], i1: int, i2: int,
          carriers: list[Carrier]) -> list[tuple[str, str, int] | None]:
    """Where each word of base[i1:i2] is matched, None for a word left: by runs of at least MIN_RUN
    words found in a row in one carrier, a span shorter than that counting the base words beside
    it, so it matches only whole."""
    span, found = base[i1:i2], [None] * (i2 - i1)
    runs: list[tuple[int, int, int, int]] = []
    if len(span) < MIN_RUN:
        index, at = beside_its_neighbours(base, i1, i2, carriers)
        if index >= 0:
            runs.append((0, len(span), index, at))
            carriers[index].used[at:at + len(span)] = [True] * len(span)
    else:
        start = 0
        while start < len(span):
            length, index, at = longest_run(span, start, carriers)
            if length < MIN_RUN:
                start += 1
                continue
            runs.append((start, length, index, at))
            carriers[index].used[at:at + length] = [True] * length
            start += length
    for start, length, index, at in runs:
        carrier = carriers[index]
        for offset in range(length):
            found[start + offset] = (carrier.key, carrier.path, carrier.words[at + offset].line)
    return found


def spans(base: Unit, head: Unit | None, cited: list[Unit], moved: set[int]) -> list[Span]:
    """The runs of base's words that head does not keep in place, each matched among head's
    leftover runs of words, then among the cited rules' words."""
    if head is None:
        return [Span(base.words, [None] * len(base.words),
                     any(w.line in moved for w in base.words))] if base.words else []
    matcher = difflib.SequenceMatcher(None, base.norms(), head.norms(), autojunk=False)
    opcodes = matcher.get_opcodes()
    carriers = [Carrier("", head.path, head.words[j1:j2], [False] * (j2 - j1))
                for tag, _, _, j1, j2 in opcodes if tag in ("insert", "replace")]
    carriers += [Carrier(rule.name, rule.path, rule.words, [False] * len(rule.words))
                 for rule in cited]
    found = []
    for tag, i1, i2, _, _ in opcodes:
        if tag in ("delete", "replace"):
            run = base.words[i1:i2]
            found.append(Span(run, match(base.words, i1, i2, carriers),
                              any(w.line in moved for w in run)))
    return found


def placement(span: Span) -> str:
    """Where a span's matched words are: lines of its own unit, of each rule cited, and the words
    left."""
    places: dict[str, dict[str, set[int]]] = collections.defaultdict(
        lambda: collections.defaultdict(set))
    for where in span.found:
        if where is not None:
            places[where[0]][where[1]].add(where[2])
    parts = []
    for key, paths in places.items():
        at = ", ".join(f"{path}:{','.join(map(str, sorted(lines)))}"
                       for path, lines in sorted(paths.items()))
        parts.append(f"found at {at}" if not key else f"in `{key}` at {at}")
    left = [word.text for word, where in zip(span.words, span.found) if where is None]
    if left:
        parts.append(f'left: "{" ".join(left)}"')
    return "; ".join(parts) + (" (moved line)" if span.moved else "")


# The scopes git honours safe.directory in, read in this order, as git config names them.
SAFE_SCOPES = (b"system", b"global", b"command")


@functools.cache
def safe_directories() -> tuple[str, ...]:
    """The safe.directory values the caller's own git honours, which git_environment sets aside:
    its system, global and command scopes in the order git reads them, an empty value emptying the
    list, each value byte for byte; a repository's own value, which git ignores, is skipped."""
    done = subprocess.run(["git", "config", "--show-scope", "-z", "--get-all", "safe.directory"],
                          cwd=os.path.abspath(os.sep), capture_output=True)
    fields = done.stdout.split(b"\0")
    values: list[str] = []
    for scope, value in zip(fields[0::2], fields[1::2]):
        if scope not in SAFE_SCOPES:
            continue
        if value:
            values.append(os.fsdecode(value))
        else:
            values.clear()
    return tuple(values)


def git_environment() -> dict[str, str]:
    """The environment git runs in: the caller's with every GIT_ variable dropped and the user's
    and the system's configuration set aside, so only the repository's own applies."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    return environment


def git_command(*args: str) -> list[str]:
    """git with args, the caller's safe directories carried in and the attributes file their
    configuration would default to set aside."""
    carried = [part for value in safe_directories() for part in ("-c", f"safe.directory={value}")]
    return ["git", *carried, "-c", f"core.attributesFile={os.devnull}", *args]


def git(*args: str) -> str:
    """Return what git prints for args, raising on a failure."""
    return subprocess.run(git_command(*args), capture_output=True, text=True, errors="replace",
                          check=True, env=git_environment()).stdout


def files(revision: str, paths: list[str]) -> dict[str, str]:
    """The text of each Markdown file among paths at revision, a path it lacks left out. paths is
    never empty: git ls-tree given none lists the whole tree."""
    if not paths:
        raise ValueError("files takes at least one path, as ls-tree given none lists every file")
    held = git("ls-tree", "-r", "-z", "--name-only", revision, "--", *paths).split("\0")
    return {path: git("cat-file", "blob", f"{revision}:{path}")
            for path in held if path.endswith(".md")}


def moved_lines(base: str, head: str) -> tuple[int, dict[str, set[int]]]:
    """The removed lines place-what-did-not-move's command prints, and those it marks moved, by
    the base path and line each sits at."""
    out = git(*COLOURS, *PATCH, "--color=always", "--color-moved=blocks",
              "--color-moved-ws=allow-indentation-change", *DIFF, base, head, "--", *PATHSPEC)
    removed, moved = 0, collections.defaultdict(set)
    path, line, header = "", 0, False
    for raw in out.split("\n"):
        plain = ANSI.sub("", raw)
        if plain.startswith("diff --git "):
            header = True
        elif header and plain.startswith("--- "):
            path = plain[4:].removeprefix("a/")
        elif hunk := HUNK.match(plain):
            header, line = False, int(hunk.group(1))
        elif not header and plain[:1] in (" ", "-"):
            if plain[:1] == "-":
                removed += 1
                if raw.startswith(MOVED):
                    moved[path].add(line)
            line += 1
    return removed, moved


def porcelain_segments(base: str, head: str) -> int:
    """The removed segments of the porcelain word diff: each line opening "-" in a hunk, a segment
    that starts "--" printing as "---" there, and no file header."""
    out = git(*PATCH, "--word-diff=porcelain", "--word-diff-regex=[^[:space:]]+", *DIFF, base,
              head, "--", *PATHSPEC)
    count, header = 0, False
    for line in out.split("\n"):
        if line.startswith("diff --git "):
            header = True
        elif line.startswith("@@ "):
            header = False
        elif not header and line.startswith("-"):
            count += 1
    return count


def unnamed(base: str, renames: dict[str, str]) -> list[str]:
    """Each OLD of renames naming no rule's key and no heading's text among the base's skill
    files, in the order given."""
    names = set()
    for path, text in files(base, list(TREES)).items():
        for unit in parse(path, text):
            if unit.kind in ("rule", "preamble"):
                names.add(unit.name)
            elif unit.kind == "section":
                names.add(unit.name.partition(" ")[2])
    return [old for old in renames if old not in names]


def report(base: str, head: str, renames: dict[str, str], label: str) -> list[str]:
    """The lines the script prints for base...head, label naming the range: each unit with a span,
    its spans, then a summary."""
    changed = [p for p in git("diff-tree", "-r", "--name-only", "-z", "--no-renames", *DIFF, base,
                              head, "--", *PATHSPEC).split("\0") if p]
    held = Head([u for path, text in files(head, list(TREES)).items() for u in parse(path, text)],
                renames)
    removed, moved = moved_lines(base, head)
    out, counts = [], collections.Counter()
    for path, text in (files(base, changed) if changed else {}).items():
        for unit in (renamed_citations(u, renames) for u in parse(path, text)):
            match = held.find(unit)
            found = spans(unit, match, held.cited(match) if match else [], moved[path])
            if not found:
                continue
            to = f"{match.path}:{match.line} {match.label()}" if match else "none at the head"
            out.append(f"{path}:{unit.line} {unit.label()} -> {to}")
            counts["units" if match else "absent"] += 1
            for span in found:
                out.append(f'  :{span.words[0].line} "{" ".join(w.text for w in span.words)}" '
                           f"{placement(span)}")
                matched = sum(where is not None for where in span.found)
                whole = matched == len(span.found)
                counts["whole" if whole else "part" if matched else "left"] += 1
    marked = sum(map(len, moved.values()))
    out.append(f"removed_spans: {label}: {removed} removed lines, {removed - marked} not moved, "
               f"{marked} marked moved, {porcelain_segments(base, head)} word-diff segments; "
               f"{counts['units']} units changed, {counts['absent']} not at the head; spans: "
               f"{counts['whole']} matched whole, {counts['part']} matched in part, "
               f"{counts['left']} left")
    return out


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    p.add_argument("--rename", action="append", default=[], metavar="OLD=NEW",
                   help="a key or heading the change renamed, stated or not, as a unit printed "
                        "'none at the head' may be; repeatable")
    p.add_argument("base", help="the revision the change is read against, as main")
    p.add_argument("head", nargs="?", default="HEAD", help="the change's head (default HEAD)")
    args = p.parse_args(argv)
    pairs = [rename.partition("=") for rename in args.rename]
    if not all(old and sep and new for old, sep, new in pairs):
        p.error("a --rename is OLD=NEW, both named")
    args.renames = {old: new for old, _, new in pairs}
    return args


def reason(error: OSError | subprocess.CalledProcessError) -> str:
    """What a failed git or file operation says, git's own words first."""
    return (getattr(error, "stderr", "") or "").strip() or str(error)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        # A pathspec and an ls-tree path are read from the working directory: run at the top.
        os.chdir(git("rev-parse", "--show-toplevel").strip())
    except (OSError, subprocess.CalledProcessError) as e:
        print(f"removed_spans: {reason(e)}", file=sys.stderr)
        return 2
    try:
        commits = [git("rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}").strip()
                   for ref in (args.base, args.head)]
    except subprocess.CalledProcessError:
        print(f"removed_spans: {args.base} or {args.head} names no commit", file=sys.stderr)
        return 2
    try:
        base = git("merge-base", *commits).strip()
        if unknown := unnamed(base, args.renames):
            print(f"removed_spans: --rename names no key or heading at {args.base}: "
                  f"{', '.join(unknown)}", file=sys.stderr)
            return 2
        lines = report(base, commits[1], args.renames, f"{args.base}...{args.head}")
    except (OSError, subprocess.CalledProcessError) as e:
        print(f"removed_spans: {reason(e)}", file=sys.stderr)
        return 2
    print("\n".join(lines))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
