#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""List each span of a base's skill words that a change removes, by the rule it sat in and where its
words are at the head, so that a review places every one without an aligner of its own.

Usage: python3.14 .claude/skills/morphic-reviewing-prs/scripts/removed_spans.py [--rename OLD=NEW]... BASE [HEAD]

The change is BASE...HEAD, from their merge base, over `.claude/skills/*.md` and `CLAUDE.md`, as
references/claims-and-process.md#cut-against-mains-words reads it. Each changed file at the base is
cut into units: a rule by its key, wherever the head holds it; a section by its heading, in its own
file or else the one file holding that heading; a file's preamble by its file or title; a
frontmatter field by its file and name. --rename maps a key or heading the change renamed. A unit's
words are its whitespace-split tokens, a rule's key line and a section's heading left out, each
compared with its edges' punctuation off, its case folded and a citation's file left out, so a rule
cited by another path is the same word.

Each unit's words at the base are aligned with its words at the head, and each run the head does
not keep in place is a span. A span's words are then looked for, each once, among the head unit's
words the alignment left over and the words of every rule the head unit cites, which is where a
rule split from it sits. A span prints with its base line, then where its words are: "carried at"
lines of its own rule, "in `key` at" lines of a cited rule, and "left:" the words found in neither.
A unit the head does not hold prints all its words left. A span holding a line git marks as moved,
by references/claims-and-process.md#place-what-did-not-move's pinned colours, says so. The script
judges nothing: whether a left word is a stated change, and whether a word cap forced its cut, is
the reader's to settle.

A summary line counts the removed lines and those marked moved, as that rule's command does, the
removed segments of `git diff --word-diff=porcelain`, file headers aside, and the spans by where
their words are. git runs with the caller's configuration and environment set aside. Exit 0 once
it prints, 2 when it cannot run.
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

PATHSPEC = (".claude/skills/*.md", "CLAUDE.md")
TREES = (".claude/skills", "CLAUDE.md")
HEADING = re.compile(r"(#{1,6}) +(.*?)[ #]*")
KEY_LINE = re.compile(r"`([a-z0-9][a-z0-9-]*)`")
FIELD = re.compile(r"([A-Za-z][\w-]*):(?: (.*))?")
CITE = re.compile(r"\.md#([a-z0-9][a-z0-9-]*)")
CITED_FILE = re.compile(r"[^\s#]*\.md#")
ANSI = re.compile(r"\x1b\[[0-9;]*m")
HUNK = re.compile(r"@@ -(\d+)(?:,\d+)? \+\d+(?:,\d+)? @@")
# The punctuation a word's edges may gain or lose in a rewording: none of it is a word of its own.
EDGE = ".,;:!?()[]\"'`*—–"
# place-what-did-not-move's colours, pinned so a configured palette changes no escape.
COLOURS = ("-c", "color.diff.old=red", "-c", "color.diff.oldMoved=magenta")
REMOVED, MOVED = "\x1b[31m-", "\x1b[35m-"
DIFF = ("--no-ext-diff", "--no-textconv", "--text", "-l0")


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
    """A token as words are compared: its edges' punctuation off, its case folded, and a citation's
    file left out, as a rule is found by its key wherever its file moved."""
    return CITED_FILE.sub("#", token.strip(EDGE).casefold())


def words_of(text: str, line: int) -> list[Word]:
    """The words of one line, a token of punctuation alone being none."""
    found = [Word(token, normal(token), line) for token in text.split()]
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
    heading = HEADING.fullmatch(lines[index])
    if not heading:
        return None
    level, text = len(heading.group(1)), heading.group(2)
    if level == 1:
        return Unit("preamble", text, path, index + 1)
    following = lines[index + 1].strip() if index + 1 < len(lines) else ""
    key = KEY_LINE.fullmatch(following)
    if key:
        unit = Unit("rule", key.group(1), path, index + 1)
        unit.words += words_of(lines[index], index + 1)
        return unit
    return Unit("section", f"{heading.group(1)} {text}", path, index + 1)


def parse(path: str, text: str) -> list[Unit]:
    """Cut a Markdown file into its units, a heading in a code fence opening none."""
    lines = text.split("\n")
    units, start = frontmatter(path, lines)
    current = Unit("preamble", "", path, start + 1)
    units.append(current)
    fenced = False
    for index in range(start, len(lines)):
        line = lines[index]
        if line.lstrip().startswith("```"):
            fenced = not fenced
        unit = None if fenced else opens(lines, index, path)
        if unit:
            current = unit
            units.append(current)
        elif not (current.kind == "rule" and index == current.line):
            # A rule's key line, the one after its heading, names it and holds none of its words.
            current.words += words_of(line, index + 1)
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


def spans(base: Unit, head: Unit | None, cited: list[Unit], moved: set[int]) -> list[Span]:
    """The runs of base's words that head does not keep in place, each word looked for once among
    head's leftover words, then among the cited rules' words."""
    if head is None:
        return [Span(base.words, [None] * len(base.words),
                     any(w.line in moved for w in base.words))] if base.words else []
    matcher = difflib.SequenceMatcher(None, base.norms(), head.norms(), autojunk=False)
    opcodes = matcher.get_opcodes()
    pool: dict[str, collections.deque] = collections.defaultdict(collections.deque)
    for tag, _, _, j1, j2 in opcodes:
        if tag in ("insert", "replace"):
            for word in head.words[j1:j2]:
                pool[word.norm].append(("", head.path, word.line))
    for rule in cited:
        for word in rule.words:
            pool[word.norm].append((rule.name, rule.path, word.line))
    found = []
    for tag, i1, i2, _, _ in opcodes:
        if tag in ("delete", "replace"):
            run = base.words[i1:i2]
            where = [pool[w.norm].popleft() if pool[w.norm] else None for w in run]
            found.append(Span(run, where, any(w.line in moved for w in run)))
    return found


def placement(span: Span) -> str:
    """Where a span's words are: lines of its own rule, of each rule cited, and the words left."""
    places: dict[str, dict[str, set[int]]] = collections.defaultdict(
        lambda: collections.defaultdict(set))
    for where in span.found:
        if where is not None:
            places[where[0]][where[1]].add(where[2])
    parts = []
    for key, paths in places.items():
        at = ", ".join(f"{path}:{','.join(map(str, sorted(lines)))}"
                       for path, lines in sorted(paths.items()))
        parts.append(f"carried at {at}" if not key else f"in `{key}` at {at}")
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
    """The text of each Markdown file among paths at revision, a path it lacks left out."""
    held = git("ls-tree", "-r", "-z", "--name-only", revision, "--", *paths).split("\0")
    return {path: git("cat-file", "blob", f"{revision}:{path}")
            for path in held if path.endswith(".md")}


def moved_lines(base: str, head: str) -> tuple[int, dict[str, set[int]]]:
    """The removed lines place-what-did-not-move's command prints, and those it marks moved, by
    the base path and line each sits at."""
    out = git(*COLOURS, "diff", "--color=always", "--color-moved=blocks",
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
    out = git("diff", "--word-diff=porcelain", "--word-diff-regex=[^[:space:]]+", *DIFF, base, head,
              "--", *PATHSPEC)
    count, header = 0, False
    for line in out.split("\n"):
        if line.startswith("diff --git "):
            header = True
        elif line.startswith("@@ "):
            header = False
        elif not header and line.startswith("-"):
            count += 1
    return count


def report(base: str, head: str, renames: dict[str, str], label: str) -> list[str]:
    """The lines the script prints for base...head, label naming the range: each unit with a span,
    its spans, then a summary."""
    changed = [p for p in git("diff", "--name-only", "-z", "--no-renames", *DIFF, base, head, "--",
                              *PATHSPEC).split("\0") if p]
    held = Head([u for path, text in files(head, list(TREES)).items() for u in parse(path, text)],
                renames)
    removed, moved = moved_lines(base, head)
    out, counts = [], collections.Counter()
    for path, text in files(base, changed).items():
        for unit in parse(path, text):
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
                counts["left" if None in span.found else "carried"] += 1
    out.append(f"removed_spans: {label}: {removed} removed lines, "
               f"{sum(map(len, moved.values()))} marked moved, "
               f"{porcelain_segments(base, head)} word-diff segments; {counts['units']} units "
               f"changed, {counts['absent']} not at the head; spans: {counts['carried']} carried, "
               f"{counts['left']} with words left")
    return out


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    p.add_argument("--rename", action="append", default=[], metavar="OLD=NEW",
                   help="a key or heading the change renamed; repeatable")
    p.add_argument("base", help="the revision the change is read against, as main")
    p.add_argument("head", nargs="?", default="HEAD", help="the change's head (default HEAD)")
    args = p.parse_args(argv)
    pairs = [rename.partition("=") for rename in args.rename]
    if not all(old and sep and new for old, sep, new in pairs):
        p.error("a --rename is OLD=NEW, both named")
    args.renames = {old: new for old, _, new in pairs}
    return args


def main(argv: list[str] | None = None) -> int:
    args = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        commits = [git("rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}").strip()
                   for ref in (args.base, args.head)]
    except subprocess.CalledProcessError:
        print(f"removed_spans: {args.base} or {args.head} names no commit", file=sys.stderr)
        return 2
    try:
        base = git("merge-base", *commits).strip()
        lines = report(base, commits[1], args.renames, f"{args.base}...{args.head}")
    except (OSError, subprocess.CalledProcessError) as e:
        stderr = getattr(e, "stderr", "") or ""
        print(f"removed_spans: {stderr.strip() or e}", file=sys.stderr)
        return 2
    print("\n".join(lines))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
