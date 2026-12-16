#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""Hold the skills under .claude/skills to their frontmatter, their limits and the tree they
describe, and each rule a file outside them cites to the rule it names.

Usage: python3.14 .claude/skills/morphic-curating-skills/scripts/skills_lint.py

Prints one "path:line: problem" per finding, the line left out for one about a whole file, then a
summary line. Exit 0 when clean, 1 on a finding, 2 when it cannot run or finds no skill to check.
Each rule in a reference is held to the format morphic-curating-skills gives. Scripts are executable
Python 3.14, declared in their first line and a PEP 723 script block, with the standard library only
and a test_<name>.py beside each. A span naming a diagnostic code the module builds is no path,
and a path the tree lacks may name the Go toolchain's sources, which `go env GOROOT` locates; where
go cannot say, the lint stops and says so. A Go name spelled `Name` in `path/to/file.go`, on one
line or wrapped onto the next, is held to what that file declares. A SKILL.md body spells no $
before a digit, which the skill loader replaces with an argument. git and go run with the caller's
configuration and environment set aside, so what the tree lists does not turn on them.
"""

import argparse
import ast
import functools
import itertools
import os
import re
import subprocess
import sys
import traceback
from collections.abc import Iterator
from typing import NamedTuple
from pathlib import Path

MAX_BODY_WORDS = 500
MAX_REFERENCE_WORDS = 4000
MAX_RULE_WORDS = 150
# Every session loads every description, so the curating skill holds one to half the
# specification's 1,024 characters.
MAX_DESCRIPTION_CHARS = 500
PYTHON_TARGET = (3, 14)
PYTHON = ".".join(map(str, PYTHON_TARGET))
# The block each script declares its interpreter in (PEP 723), which `uv run` and `pipx run` read.
REQUIRES = f'# /// script\n# requires-python = ">={PYTHON}"\n# ///\n'
# The first line, through which `./script.py` runs under the interpreter the block declares.
SHEBANG = f"#!/usr/bin/env python{PYTHON}\n"
RULE_KEY = re.compile(r"^`([a-z0-9]+(?:-[a-z0-9]+)*)`$")
BULLET = re.compile(r"^- \*\*([A-Za-z]+)\.\*\* \S")
RULE_BULLETS = (["Rule", "Why"], ["Rule", "Why", "Probe"])
CITATION = re.compile(r"#[0-9]+")
# A rule is cited by the file that holds it: references/<file>.md#<key> within its skill, or with
# the path from the repository root from another. The key is read to the end of its word, so a
# typo such as an uppercase letter or punctuation is reported rather than cut short or skipped;
# rule_citations says where a key in a code span and one in prose end.
RULE_CITE = re.compile(
    r"((?:\.claude/skills/[a-z0-9-]+/)?references/[A-Za-z0-9_.-]+\.md)#([^`\s]+)")
# What ends a key in prose, where the punctuation after a citation belongs to its sentence.
PROSE_KEY_END = re.compile(r"[),;\]\"']")
# A quote or bracket opening a citation in a code span, beside the one closing it.
CLOSER = {"'": "'", '"': '"', "(": ")", "[": "]"}
# A bare code span of lowercase words joined by hyphens, which may be a rule key written alone.
BARE_KEY = re.compile(r"`([a-z0-9]+(?:-[a-z0-9]+)+)`")
# A rule key cited by #key alone, which names no file to hold it to: a span of a # and a key with a
# letter in it, so an issue's #N stays apart.
BARE_CITE = re.compile(r"#([a-z0-9]*[a-z][a-z0-9]*(?:-[a-z0-9]+)*)")
# The same in prose, where a word, a path or a link's text runs into the # of what it names.
PROSE_CITE = re.compile(r"(?<![\w/.\][(&#])#[a-z0-9]*[a-z][a-z0-9]*(?:-[a-z0-9]+)*(?![\w-])")

# Split so this file does not match itself.
MACHINE = re.compile(
    "/U" "sers/|/h" "ome/[a-z]|/p" "rivate/|~" "/|"
    r"\[" r"\[[a-z0-9-]+\]\]|\$HOME/\.cl" "aude|scratch" "pad"
)
SPAN = re.compile(r"`([^` ]+)`")
ANY_SPAN = re.compile(r"`[^`]*`")
PROSE_PATH = re.compile(r"[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.*-]+)+")
LINK_TARGET = re.compile(r"\]\([^)]*\)")
# A Go name placed in a file: `Name` in `path/to/file.go`.
NAME_IN_FILE = re.compile(r"`([A-Za-z_]\w*)` in `([^`\s]+\.go)`")
# A const, var or type group, or a struct or interface type, up to what closes it, which gofmt
# puts first on its line and indents nothing it nests to match.
GO_BLOCK = re.compile(r"^(?:(?:const|var|type) \(|type [^\n]* (?:struct|interface) \{)\n"
                      r"(.*?)^[)}]$", re.M | re.S)
SECTION = re.compile(r"(architecture)(?:\.md)? ?§ ?([0-9]+(?:\.[0-9]+)*)")
# A § after the name of a document it can be in, a line break between them allowed: one of the
# design documents SECTION holds to the tree, or an RFC. Any other names no document.
NAMED_SECTION = re.compile(r"(?:architecture(?:\.md)?|RFC \d+)\s?§")
# A fenced block's opening or closing run, as CommonMark reads one: three or more backticks or
# tildes, indented by at most three spaces, then the info string.
FENCE = re.compile(r"^ {0,3}(`{3,}|~{3,})(.*)$")
# A placeholder the skill loader replaces with an argument's word in a SKILL.md body, so a
# command spelling awk's `$0` there reads the argument instead. References are read as files.
POSITIONAL = re.compile(r"\$[0-9]")
# A skill's name, as the Agent Skills specification gives it: 1 to MAX_NAME_CHARS lowercase
# letters and digits, joined by single hyphens.
NAME = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")
MAX_NAME_CHARS = 64
# The specification's frontmatter fields; any other key is a typo until a reason adds it here.
FIELDS = ("name", "description", "license", "compatibility", "metadata", "allowed-tools")
FRONT_KEY = re.compile(r"^([^\s#:][^:]*):(?: (.*))?$")
# A one-line quoted value, and the comment YAML lets follow it after a space: a double-quoted one
# closes at the first quote no backslash escapes, a single-quoted one at the first quote not
# doubled.
DOUBLE_QUOTED = re.compile(r'"((?:[^"\\]|\\.)*)"(?:[ \t]+#.*)?')
SINGLE_QUOTED = re.compile(r"'((?:[^']|'')*)'(?:[ \t]+#.*)?")
# What follows the colon of a suffix a path may carry: a line, a line and column, or a range.
LINE = r"[0-9]+(?::[0-9]+|-[0-9]+)?$"
LINE_SUFFIX = re.compile(":" + LINE)
# A code span holding a "/" names a repository path unless its form marks it as something else:
# a JSON pointer or device (/), a flag (-), a pattern (+, [, |, ^ or \), a shell variable's value
# ($), a placeholder (<spec>, {owner}), a formula or call (a parenthesis inside it, which no tracked
# path holds), or a colon before anything but a line suffix, as a URL, a refspec (main:refs/x) and a
# pathspec's magic (:/, :(top)) hold, which no path here does.
NOT_A_PATH = re.compile(r"^(?:/|-|\+|\$)|:(?!" + LINE + r")|[\[<>{}|^\\()]")
# A sed short option taking an argument: bare flags, then e, f or l taking the rest of the word or
# the next word as a script, a script's file or a line length; -i takes the rest of its word as a
# suffix, so -ie takes nothing. And the long options taking one, after = or in the next word.
SED_SHORT_OPTION = re.compile(r"-[nErsuz]*(?:([efl])(.*))?", re.S)
SED_LONG_OPTIONS = {"--expression": "e", "--file": "f", "--line-length": "l"}
# The shell's punctuation path_word takes off either end of a word, a double quote dropped
# wherever it stands beside it.
SHELL_PUNCTUATION = "'();,"
# The characters ending a shell word outside quotes: a blank, or an operator ending a simple
# command, so the word after it stands in command place.
SHELL_OPERATORS = "|;&\n()"
# How deep substitutions nest before the lint reads one as plain text.
MAX_SUBSTITUTIONS = 16
# The commands POSIX sed lists taking no argument, and the flags an s command may end with, GNU's
# I, M and e among them.
SED_VERBS = "dDgGhHlnNpPqx="
SED_FLAGS = "gpIiMme0123456789"
# A shell variable's assignment or a git setting, NAME=value, names what its value names: a path
# in GIT_DIR=.git, none in GIT_CONFIG_GLOBAL=/dev/null or core.attributesFile=/dev/null.
ASSIGNMENT = re.compile(r"[A-Za-z_][A-Za-z0-9_.]*=(.*)")
# A Go module path's first segment is a host name (dot-separated lowercase labels), as github.com,
# golang.org, go.yaml.in and gopkg.in are; no top-level directory in the tree holds an interior
# dot, and this rejects "..", ".claude" and uppercase file names such as CLAUDE.md.
MODULE_HOST = re.compile(r"^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$")
# The first segments of what a span names outside the tree. Any other first segment (bar a
# MODULE_HOST) is held to the tree, then to the Go toolchain's sources, so a misspelt or renamed
# directory is reported rather than passed.
ELSEWHERE = {
    ".git": "git's own files, which no listing holds and a worktree keeps elsewhere",
    "origin": "a remote's branch",
    "go": "a Go package",
    "runtime": "a Go package",
    "refs": "a git ref",
    "repos": "a GitHub REST API path",
    "search": "a GitHub REST API path",
}
# How a Go file builds a diagnostic code: a string literal holding a prefix, a slash and lowercase
# words joined by hyphens, such as "openapi/validation"; a family, a literal head, one expression
# and a literal tail on one line, as "ir/duplicate-" + noun + "-id"; a name bound to a literal
# ending its line; and a name joined to more words by a "/", as diag.Validation + "/" + class. A
# name starts at a word boundary, so the tail of a longer identifier is none. A media type or an
# import path is a literal too, which lets a span naming one pass.
CODE_WORDS = "[a-z0-9]+(?:-[a-z0-9]+)*"
CODE_LITERAL = re.compile(f'"([a-z0-9]+/{CODE_WORDS})"')
CODE_FAMILY = re.compile(r'"([a-z0-9]+/[a-z0-9-]*)" *\+[^"+\n]+\+ *"([a-z0-9-]+)"')
CODE_NAME = re.compile(r"\b([A-Za-z_][A-Za-z0-9_]*) *= *" + CODE_LITERAL.pattern + " *$", re.M)
CODE_JOIN = re.compile(r'\b([A-Za-z_][A-Za-z0-9_]*) *\+ *"/" *\+')
# A file named without its directory, such as `sweep.py`; a suffix such as `_test.go` is none.
BARE_FILE = re.compile(r"[A-Za-z0-9][\w.-]*\.(go|md|py|yaml|yml|json|txt)")
# A path below the toolchain's src, as path_word leaves one, with GO_ENV_GOROOT folded into $GOROOT
# before it reads a command's words.
GOROOT_SRC = re.compile(r"^GOROOT/src(?:/|$)")
GO_ENV_GOROOT = "$(go env GOROOT)"
# The one variable a word may start with and still name a path, the toolchain's own root.
GOROOT_VAR = re.compile(r"^\$GOROOT(?:/|$)")


# The go settings a run keeps from the caller's: where things live and how modules are fetched.
# The prefix match drops every other variable starting GO or CGO_: each go setting not kept, and
# one that only shares the prefix, GOOGLE_* among them, which nothing the scripts run reads.
GO_KEPT = ("GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "GOPROXY", "GOSUMDB",
           "GONOSUMDB", "GOPRIVATE", "GONOPROXY", "GOINSECURE", "GOAUTH", "GOVCS")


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


def git_command(root: Path, *args: str) -> list[str]:
    """git in root with args, the caller's safe directories carried in and the excludes file
    their configuration would default to set aside, as ls-files --exclude-standard reads one."""
    carried = [part for value in safe_directories() for part in ("-c", f"safe.directory={value}")]
    return ["git", *carried, "-c", f"core.excludesFile={os.devnull}", "-C", str(root), *args]


def git_environment() -> dict[str, str]:
    """The environment git runs in: the caller's with every GIT_ variable dropped and the user's
    and the system's configuration set aside, so only the repository's own applies."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    return environment


def go_environment() -> dict[str, str]:
    """The environment go runs in: the caller's with every go setting dropped bar where things
    live and how modules are fetched, and go env -w's file and any go.work turned off."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith(("GO", "CGO_")) or name in GO_KEPT}
    environment.update(GOENV="off", GOWORK="off")
    return environment


def git(root: Path, *args: str) -> str:
    done = subprocess.run(git_command(root, *args), check=True, capture_output=True, text=True,
                          errors="replace", env=git_environment())
    return done.stdout


def listing(root: Path, *args: str) -> list[str]:
    """Return the paths git ls-files lists, each as it is on disk: without -z, git quotes and
    escapes a name holding a non-ASCII letter."""
    return [f for f in git(root, "ls-files", "-z", *args).split("\0") if f]


def load_tree(root: Path) -> tuple[set[str], set[str]]:
    """Return the first segment of every tracked path and the path of every file the tree holds:
    each one git lists, untracked ones included and ignored ones not, that is on disk."""
    top_level = {".claude"} | {f.split("/", 1)[0] for f in listing(root)}
    listed = listing(root, "--cached", "--others", "--exclude-standard")
    return top_level, {f for f in listed if (root / f).is_file()}


def declared_codes(root: Path, known: set[str]) -> re.Pattern[str]:
    """Return what matches each diagnostic code the module at root builds in the files of known,
    untracked ones included, so a skill can name a code before its file is staged: each
    CODE_LITERAL, each CODE_FAMILY with words for its expression, and each code a CODE_JOIN builds
    below a literal its name is bound to."""
    forms, bound, joined = set(), set(), set()
    for f in known:
        # The Go files that build the module, which leave out tests and testdata fixtures.
        if not f.endswith(".go") or f.endswith("_test.go") or "testdata" in f.split("/"):
            continue
        source = (root / f).read_text(errors="replace")
        forms.update(map(re.escape, CODE_LITERAL.findall(source)))
        forms.update(re.escape(head) + CODE_WORDS + re.escape(tail)
                     for head, tail in CODE_FAMILY.findall(source))
        bound.update(CODE_NAME.findall(source))
        joined.update(CODE_JOIN.findall(source))
    forms.update(re.escape(code + "/") + CODE_WORDS for name, code in bound if name in joined)
    return re.compile("|".join(sorted(forms)) or "(?!)")


def go_sources(root: Path) -> Path | None:
    """Return the src directory of the Go toolchain that builds the module at root, or None where
    go cannot say."""
    try:
        done = subprocess.run(["go", "env", "GOROOT"], cwd=root, check=True, capture_output=True,
                              text=True, errors="replace", env=go_environment())
    except (OSError, subprocess.CalledProcessError):
        return None
    # An empty answer reads as ".", so a relative one is refused before it can name the cwd.
    src = Path(done.stdout.strip()) / "src"
    return src if src.is_absolute() and src.is_dir() else None


def command_paths(command: str) -> list[str]:
    """Return the words of a span's command that may name a path: its words split at blanks, as
    main's lint split them, bar those whose characters lie inside a sed command's script but for
    punctuation path_word takes off, which name none, though the file a script's r, R, w or W, or
    an s command's w flag, names is read again. A quote keeps no other word whole, so a path in a
    commit message or a comment body is read as before."""
    scripts: set[int] = set()
    files: set[int] = set()
    scan_commands(command, 0, "", 0, scripts, files)
    kept = [at not in scripts or at in files for at in range(len(command))]
    return [m.group() for m in re.finditer(r"\S+", command)
            if any(kept[at] and command[at] not in '"' + SHELL_PUNCTUATION
                   for at in range(*m.span()))]


class ShellWord(NamedTuple):
    """A shell word: its text with quotes and escapes taken off, each character's index in the
    command, and the command's range it was read from."""
    text: str
    where: list[int]
    start: int
    end: int


def scan_commands(command: str, at: int, close: str, depth: int, scripts: set[int],
                  files: set[int]) -> int:
    """Read the simple commands from at to close, the ) ending a substitution, or to the text's end
    where close is empty, recording each sed script's range in scripts and each file its
    script names in files. Return the index past close. An operator, |, ;, &, a newline, ( or ),
    ends a simple command, so the word after it stands in command place."""
    words: list[ShellWord] = []
    while at < len(command):
        character = command[at]
        if character == close:
            sed_ranges(words, scripts, files)
            return at + 1
        if character in " \t":
            at += 1
        elif character in SHELL_OPERATORS:
            sed_ranges(words, scripts, files)
            words, at = [], at + 1
        else:
            word, at = shell_word(command, at, depth, scripts, files)
            words.append(word)
    sed_ranges(words, scripts, files)
    return at


def shell_word(command: str, at: int, depth: int, scripts: set[int],
               files: set[int]) -> tuple[ShellWord, int]:
    """Read the shell word at at, as a shell does: a single quote keeps everything to the next,
    a double quote all but a backslash escaping $, ", a backslash or a backtick, and a backslash
    outside quotes escapes any character. A $( outside single quotes opens a substitution, read for
    its own commands to MAX_SUBSTITUTIONS deep, whose text the word keeps as written; a code span
    holds no backtick, so none opens one. An unclosed quote runs to the text's end."""
    start, text, where, quote = at, [], [], ""
    while at < len(command):
        character = command[at]
        if not quote and (character in " \t" or character in SHELL_OPERATORS):
            break
        if character == "\\" and quote != "'" and at + 1 < len(command):
            if quote != '"' or command[at + 1] in '$`"\\':
                at += 1
            text.append(command[at])
            where.append(at)
            at += 1
        elif character == "'" and quote != '"' or character == '"' and quote != "'":
            quote = "" if quote == character else character
            at += 1
        elif quote != "'" and depth < MAX_SUBSTITUTIONS and command.startswith("$(", at):
            end = scan_commands(command, at + 2, ")", depth + 1, scripts, files)
            text += command[at:end]
            where += range(at, end)
            at = end
        else:
            text.append(character)
            where.append(at)
            at += 1
    return ShellWord("".join(text), where, start, at), at


def sed_ranges(words: list[ShellWord], scripts: set[int], files: set[int]) -> None:
    """Where a simple command is sed, add its script words' indices to scripts and those of the
    files they name to files. A script is the word -e or --expression takes, or else sed's first
    word past its options; -f or --file gives it by file, so then no word is one, and the words
    after it are input files. A word is a script only where it parses as one. sed stands only in
    command place, as the first word after an operator, so grep -rn sed names no sed command."""
    if not words or not (words[0].text == "sed" or words[0].text.endswith("/sed")):
        return
    taking, given, options = "", False, True
    for word in words[1:]:
        if taking:
            if taking == "e":
                sed_script_range(word, 0, scripts, files)
            taking = ""
            continue
        if options and word.text == "--":
            options = False
            continue
        if options and word.text.startswith("-") and word.text != "-":
            kind, offset = sed_option(word.text)
            if kind == "e" and offset is not None:
                sed_script_range(word, offset, scripts, files)
            elif kind and offset is None:
                taking = kind
            given = given or kind in ("e", "f")
            continue
        if not given:
            sed_script_range(word, 0, scripts, files)
            given = True


def sed_option(word: str) -> tuple[str, int | None]:
    """Return which argument a sed option takes, e for a script, f for a script's file, l for a line
    length or none, and where in the word its value starts, None where the next word holds it:
    -e and --expression, combined after bare flags as -ne is, -f and --file, -l and --line-length.
    -i, a suffix after it, takes no script, so -ie is none."""
    if word.startswith("--"):
        name, equals, _ = word.partition("=")
        kind = SED_LONG_OPTIONS.get(name, "")
        return kind, (len(name) + 1 if equals else None) if kind else None
    if m := SED_SHORT_OPTION.fullmatch(word):
        return m.group(1) or "", (m.start(2) if m.group(2) else None)
    return "", None


def sed_script_range(word: ShellWord, offset: int, scripts: set[int], files: set[int]) -> None:
    """Add word's indices to scripts where its text from offset parses as a sed script, and the
    indices of each file the script names to files."""
    named: list[tuple[int, int]] = []
    if not sed_parses(word.text[offset:], named):
        return
    scripts.update(range(word.start, word.end))
    for start, end in named:
        files.update(word.where[offset + start:offset + end])


def path_word(word: str) -> str:
    """Return what a word of a code span spells, for the checks a one-word span and a command's
    words share. A double quote, which leaves $GOROOT to expand, is no part of a path wherever it
    is written, so "$(go env GOROOT)"/src/... names the toolchain's src; a single quote and a
    shell's punctuation around the word are none either, bar a sed script's, whose last delimiter
    may be one: s,a/b,c, keeps its comma. Any other variable keeps its $, which NOT_A_PATH reads:
    $PWD/ir names no path in the tree."""
    word = word.replace('"', "")
    script = sed_script(word)
    if script is not None:
        return script
    word = word.strip(SHELL_PUNCTUATION)
    return word if word.startswith("$") and not GOROOT_VAR.match(word) else word.strip("$")


def sed_script(word: str) -> str | None:
    """Return the sed script a word holds, its single quotes off, once the shell's leading ( and
    trailing ; or ) around it are set aside, a trailing one at a time, as the script's own last
    delimiter may be either: (s(a/b(c() holds s(a/b(c(, and 's,a/b,c,'; holds s,a/b,c,. A trailing
    ; sed reads as ending a command stays: s;a/b;c;; is a script whole. None where it holds none."""
    candidate = word.lstrip("(")
    while True:
        quoted = len(candidate) > 1 and candidate[0] == candidate[-1] == "'"
        script = candidate[1:-1] if quoted else candidate
        if sed_parses(script):
            return script
        if not candidate.endswith((";", ")")):
            return None
        candidate = candidate[:-1]


def sed_parses(script: str, files: list[tuple[int, int]] | None = None) -> bool:
    """Report whether text is a sed script by the grammar POSIX gives sed: commands joined by ; or
    newlines, blanks around either, so p p is none, each with up to two addresses (a line number, $,
    /re/ or \\cREc) and any number of !, then a verb. s and y take three delimiters, a\\, i\\ and
    c\\ text to the line's end, r and w (and GNU's R and W) a file after a blank, b and t a label
    after one, : a label, { and } a block. A delimiter is punctuation, as no tracked path is a
    letter-delimited substitution, and a backslash escapes the character after it. A path holding a
    "/" takes none of these forms. files gains the range of each file a command read names, which
    the caller reads only where the script is one."""
    at, depth, commands, named = 0, 0, 0, files if files is not None else []
    while True:
        at = skip(script, at, " \t\n;")
        if at == len(script):
            return commands > 0 and depth == 0
        if script[at] == "}":
            depth, at, commands = depth - 1, at + 1, commands + 1
            if depth < 0:
                return False
        else:
            at, opens = sed_command(script, at, named)
            if at < 0:
                return False
            depth, commands = depth + opens, commands + 1
            if opens:
                continue  # a block's first command may follow its { directly
        at = skip(script, at, " \t")
        if at < len(script) and script[at] not in ";\n}":
            return False


def skip(text: str, at: int, characters: str) -> int:
    """Return the first index from at whose character is none of characters, or text's length."""
    while at < len(text) and text[at] in characters:
        at += 1
    return at


def sed_command(script: str, at: int, files: list[tuple[int, int]]) -> tuple[int, int]:
    """Return the index past the sed command starting at at, its addresses and ! included, and 1
    where it opens a block, else 0; the index is -1 where no command reads there. files gains the
    range of the file it names."""
    start = at
    at = sed_address(script, at)
    if at > start and script[skip(script, at, " \t"):].startswith(","):
        second = skip(script, skip(script, at, " \t") + 1, " \t")
        at = sed_address(script, second)
        if at <= second:
            return -1, 0
    if at < 0:
        return -1, 0
    at = skip(script, skip(script, at, " \t"), "! \t")
    if at == len(script):
        return -1, 0
    verb, at = script[at], at + 1
    if verb == "{":
        return at, 1
    if verb in SED_VERBS:
        return at, 0
    if verb in "aic":
        return (line_end(script, at), 0) if script[at:at + 1] == "\\" else (-1, 0)
    if verb in "bt":
        if at < len(script) and script[at] not in " \t;\n}":
            return -1, 0
        return skip_to(script, at, ";\n}"), 0
    if verb in "rRwW":
        return sed_file(script, at, files), 0
    if verb == ":":
        end = skip_to(script, at, ";\n")
        return (end, 0) if script[at:end].strip() else (-1, 0)
    if verb == "#":
        return line_end(script, at), 0
    if verb in "sy" and at < len(script) and is_delimiter(script[at]):
        delimiter, at = script[at], at + 1
        at = delimited(script, at, delimiter)
        at = delimited(script, at, delimiter) if at >= 0 else -1
        if at < 0 or verb == "y":
            return at, 0
        at = skip(script, at, SED_FLAGS)
        return (sed_file(script, at + 1, files) if script[at:at + 1] == "w" else at), 0
    return -1, 0


def sed_file(script: str, at: int, files: list[tuple[int, int]]) -> int:
    """Return the line's end past the file name r, w or an s command's w flag takes after a blank,
    adding the name's range to files, or -1 where no blank and name follow."""
    end = line_end(script, at)
    if script[at:at + 1] not in (" ", "\t") or not script[at:end].strip():
        return -1
    files.append((skip(script, at, " \t"), end))
    return end


def sed_address(script: str, at: int) -> int:
    """Return the index past the sed address at at, at itself where none starts there, or -1
    where a context address never closes."""
    if at < len(script) and script[at].isdigit():
        return skip(script, at, "0123456789")
    if script[at:at + 1] == "$":
        return at + 1
    if script[at:at + 1] == "/":
        return delimited(script, at + 1, "/")
    if script[at:at + 1] == "\\" and at + 1 < len(script) and is_delimiter(script[at + 1]):
        return delimited(script, at + 2, script[at + 1])
    return at


def is_delimiter(character: str) -> bool:
    """Report whether a character may delimit a sed pattern here: punctuation, not a backslash."""
    return not (character.isalnum() or character.isspace() or character in "\\_")


def delimited(script: str, at: int, delimiter: str) -> int:
    """Return the index past the delimiter closing the text starting at at, a backslash escaping the
    character after it, or -1 where a newline or the script's end comes first."""
    while at < len(script):
        if script[at] == "\\":
            at += 2
        elif script[at] == "\n":
            return -1
        elif script[at] == delimiter:
            return at + 1
        else:
            at += 1
    return -1


def line_end(text: str, at: int) -> int:
    """Return the index of the newline ending at's line, or text's length."""
    end = text.find("\n", at)
    return len(text) if end < 0 else end


def skip_to(text: str, at: int, characters: str) -> int:
    """Return the first index from at whose character is one of characters, or text's length."""
    while at < len(text) and text[at] not in characters:
        at += 1
    return at


def declares(source: str, name: str) -> bool:
    """Report whether Go source declares name: a function or method, a type, a constant or a
    variable, or a member of a group, struct or interface. A tab opens a statement in a function
    too, so a member is looked for inside its block, or a name a file only calls would pass."""
    n = re.escape(name)
    if re.search(rf"^(?:func (?:\([^)]*\) )?|type |const |var ){n}\b", source, re.M):
        return True
    return any(re.search(rf"^\t{n}\b", body, re.M) for body in GO_BLOCK.findall(source))


def starting_on(pattern: re.Pattern[str], line: str, following: str) -> Iterator[re.Match[str]]:
    """Return each match of pattern that starts on line, read on into following, the next line,
    as a Go name placed in a file and a section citation wrap at their spaces. A match starting on
    following is that line's to report."""
    joined = line + " " + following.lstrip()
    return itertools.takewhile(lambda m: m.start() < len(line), pattern.finditer(joined))


def cites_alone(key: str) -> str:
    """Say that a span or prose cites a rule by its #key alone, naming no file to hold it to."""
    return f"cites {key} by its key alone: cite references/<file>.md{key}"


def rule_citations(line: str) -> Iterator[tuple[str, str]]:
    """Return each (path, key) rule citation on line. In a code span the key runs to a space or
    the span's end, short of a quote or bracket closing one just before the citation, so any other
    character there is the key's. In prose a closing bracket, a quote, a comma or a semicolon
    ends the key, and so does sentence punctuation after it."""
    spans = [m.span() for m in ANY_SPAN.finditer(line)]
    for m in RULE_CITE.finditer(line):
        path, key = m.groups()
        if any(start < m.start() < end for start, end in spans):
            if closer := CLOSER.get(line[m.start() - 1]):
                key = key.split(closer, 1)[0] or key
        else:
            key = PROSE_KEY_END.split(key, 1)[0].rstrip(".:!?") or key
        yield path, key


def names_a_path(tok: str) -> bool:
    """Report whether a span's token names a repository path: it holds a "/", and neither its
    form nor its first segment marks it as something else. A blank, which no tracked path holds,
    or sed's grammar marks a sed script."""
    if "/" not in tok or NOT_A_PATH.search(tok) or any(c.isspace() for c in tok):
        return False
    if sed_parses(tok):
        return False
    if MODULE_HOST.fullmatch(tok.split("/", 1)[0]):
        return False
    return tok.removeprefix("./").split("/", 1)[0] not in ELSEWHERE


def scalar(value: str) -> str | None:
    """Return what YAML reads from a one-line plain or quoted value, a comment after the quote
    allowed, or None for any other: a block scalar, which this lint does not read, or a quote that
    does not close on its line or has text after it, which YAML refuses."""
    if m := SINGLE_QUOTED.fullmatch(value):
        return m.group(1).replace("''", "'")
    if m := DOUBLE_QUOTED.fullmatch(value):
        return re.sub(r'\\(["\\])', r"\1", m.group(1))
    return None if value[:1] in ("'", '"', "|", ">") else value


def rule_blocks(text: str) -> list[tuple[int, list[str]]]:
    """Return each rule a reference holds as the line number of its heading and its lines, from
    that "## " heading to the next."""
    lines = text.split("\n")
    starts = [i for i, line in enumerate(lines) if line.startswith("## ")]
    bounds = itertools.pairwise([*starts, len(lines)])
    return [(start + 1, lines[start:end]) for start, end in bounds]


def rule_bullets(block: list[str]) -> tuple[list[list[str]], list[int]]:
    """Return a rule's bullets as [name, text] with each continuation line joined to its text, and
    the index in block of each line that belongs to no bullet."""
    bullets: list[list[str]] = []
    stray = []
    for i, text in enumerate(block[2:], 2):
        m = BULLET.match(text)
        if m:
            bullets.append([m.group(1), text])
        elif text.startswith("  ") and bullets:
            bullets[-1][1] += " " + text.strip()
        elif text.strip():
            stray.append(i)
    return bullets, stray


class Linter:
    def __init__(self, root: Path, top_level: set[str], known: set[str], files: list[Path],
                 toolchain: Path):
        self.root, self.top_level, self.files = root, top_level, files
        # What matches the diagnostic codes the module builds, which a span names, not a path.
        self.codes = declared_codes(root, known)
        # The Go toolchain's src, which a path the tree lacks may name.
        self.toolchain = toolchain
        # The tree a clone holds, as load_tree lists it, with each directory above a file: a path
        # on disk that git ignores, such as a local plan or a built binary, is in no clone.
        self.names = {f.rsplit("/", 1)[-1] for f in known}
        self.known = sorted(known)
        self.paths = set(known)
        for f in known:
            parts = f.split("/")
            self.paths.update("/".join(parts[:i]) for i in range(1, len(parts)))
        self.findings: list[str] = []
        self.keys: dict[str, str] = {}
        self.citations: list[tuple[Path, int, str]] = []

    def report(self, path: Path, line: int, message: str) -> None:
        where = path.relative_to(self.root).as_posix()
        self.findings.append(f"{where}:{line}: {message}" if line else f"{where}: {message}")

    def run(self) -> int:
        """Check every skill, then every file under the skills for what names one machine.
        Return how many skills were read."""
        skills = sorted(d for d in (self.root / ".claude" / "skills").iterdir() if d.is_dir())
        for d in skills:
            self.check_skill(d)
        for f, line, key in self.citations:
            if key in self.keys:
                self.report(f, line, f"cites rule {key} without the file that holds it")
        self.check_cited_from_outside()
        for f in self.files:
            for i, line in enumerate(f.read_text(errors="replace").split("\n"), 1):
                if MACHINE.search(line):
                    self.report(f, i, "names one machine or a memory link")
        return len(skills)

    def check_skill(self, d: Path) -> None:
        skill = d / "SKILL.md"
        if not skill.is_file():
            self.report(d, 0, "no SKILL.md")
            return
        text = skill.read_text()
        self.check_frontmatter(d.name, skill, text)
        refs = sorted((d / "references").glob("*.md"))
        for ref in refs:
            words = len(ref.read_text().split())
            if words > MAX_REFERENCE_WORDS:
                self.report(ref, 0, f"{words} words, over {MAX_REFERENCE_WORDS}")
            if f"references/{ref.name}" not in text:
                self.report(ref, 0, f"not named in {skill.relative_to(self.root).as_posix()}")
            self.check_rules(ref)
        for f in [skill, *refs]:
            self.check_split_spans(f)
            self.check_names(d, f)
        self.check_scripts(d, text)

    def check_frontmatter(self, name: str, skill: Path, text: str) -> None:
        if not NAME.match(name) or len(name) > MAX_NAME_CHARS:
            self.report(skill, 1, f"name {name!r} is not 1-{MAX_NAME_CHARS} lowercase letters "
                                  "and digits joined by single hyphens")
        lines = text.split("\n")
        if lines[0] != "---":
            self.report(skill, 1, "frontmatter must open with ---")
            return
        if "---" not in lines[1:]:
            self.report(skill, 1, "frontmatter never closes")
            return
        end = lines.index("---", 1)
        front = lines[1:end]
        self.check_front_keys(skill, front)
        values = {m.group(1): scalar((m.group(2) or "").strip())
                  for m in map(FRONT_KEY.match, front) if m}
        for key in ("name", "description"):
            if key in values and values[key] is None:
                self.report(skill, 1, f"{key} is not a one-line plain or quoted value; write it "
                                      "as one")
        if values.get("name", "") not in (name, None):
            self.report(skill, 1, f"frontmatter name must be {name!r}")
        desc = values.get("description", "")
        if desc is not None and not desc.startswith("Use when "):
            self.report(skill, 1, 'description must start "Use when"')
        if desc is not None and len(desc) > MAX_DESCRIPTION_CHARS:
            self.report(skill, 1, f"description is {len(desc)} characters, "
                                  f"over {MAX_DESCRIPTION_CHARS}")
        words = len("\n".join(lines[end + 1:]).split())
        if words > MAX_BODY_WORDS:
            self.report(skill, 0, f"body is {words} words, over {MAX_BODY_WORDS}")
        for i, line in enumerate(lines[end + 1:], end + 2):
            if POSITIONAL.search(line):
                self.report(skill, i, "a $ before a digit is replaced by the skill's arguments "
                                      "when it loads; spell an awk field $(N) and a shell "
                                      "parameter ${N}")

    def check_front_keys(self, skill: Path, front: list[str]) -> None:
        """Hold each frontmatter key to the specification's fields, once each, and each plain
        value to what a YAML parser reads: an unquoted ": " or trailing ":" does not parse, and
        " #" starts a comment that cuts the value there."""
        seen = set()
        for i, line in enumerate(front, 2):
            if not line.strip() or line.startswith((" ", "\t", "#")):
                continue  # a nested value, such as metadata's, or a comment
            m = FRONT_KEY.match(line)
            if not m:
                self.report(skill, i, "frontmatter line is no key: value")
                continue
            key, value = m.group(1), (m.group(2) or "").strip()
            if key not in FIELDS:
                self.report(skill, i, f"{key} is not a frontmatter field ({', '.join(FIELDS)})")
            if key in seen:
                self.report(skill, i, f"{key} is set twice, and YAML keeps only the last")
            seen.add(key)
            if value[:1] in ("'", '"', "|", ">"):
                continue  # quoted or a block scalar: YAML reads it whole
            if ": " in value or value.endswith(":"):
                self.report(skill, i, f"{key} holds an unquoted ':', which YAML refuses: quote it")
            if " #" in value:
                self.report(skill, i, f"{key} holds ' #', which YAML reads as a comment that cuts "
                                      "the value: quote it")

    def check_rules(self, ref: Path) -> None:
        """Hold each rule a reference holds, from its heading to the next, to the rule format."""
        for line, block in rule_blocks(ref.read_text()):
            self.check_rule(ref, line, block)

    def check_rule(self, ref: Path, line: int, block: list[str]) -> None:
        """Check one rule: its key is unique across the skills, its bullets are Rule, Why and an
        optional Probe, its Why cites a PR or issue, and it stays under the word cap."""
        key = RULE_KEY.match(block[1]) if len(block) > 1 else None
        if not key:
            self.report(ref, line, "a rule's heading must be followed by its `key`")
            return
        name = key.group(1)
        where = f"{ref.relative_to(self.root).as_posix()}:{line + 1}"
        if name in self.keys:
            self.report(ref, line + 1, f"key {name} is also used at {self.keys[name]}")
        self.keys.setdefault(name, where)
        bullets, stray = rule_bullets(block)
        for i in stray:
            self.report(ref, line + i, f"rule {name} has a line that is no bullet of it")
        names = [b[0] for b in bullets]
        if names not in RULE_BULLETS:
            self.report(ref, line, f"rule {name} has {', '.join(names) or 'no'} bullets, "
                                   "not Rule, Why and an optional Probe")
        why = next((b[1] for b in bullets if b[0] == "Why"), "")
        if why and not CITATION.search(why):
            self.report(ref, line, f"rule {name} cites no PR or issue in its Why")
        words = len(" ".join(block).split())
        if words > MAX_RULE_WORDS:
            self.report(ref, line, f"rule {name} is {words} words, over {MAX_RULE_WORDS}")

    def check_split_spans(self, f: Path) -> None:
        """Report a code span a line break splits, once, at its first line: the checks read one
        line at a time, so a split span escapes them, and later backticks on its line pair
        wrongly."""
        fence, inside = "", False
        for i, line in enumerate(f.read_text().split("\n"), 1):
            run, info = m.groups() if (m := FENCE.match(line)) else ("", "")
            if not fence and run and not (run[0] == "`" and "`" in info):
                fence = run  # a backtick run with a backtick after it opens no block
                continue
            if fence and run[:1] == fence[0] and len(run) >= len(fence) and not info.strip():
                fence = ""  # only a bare run of the opening character, as long or longer, closes it
                continue
            if not fence and line.count("`") % 2:
                if not inside:
                    self.report(f, i, "a code span breaks onto the next line")
                inside = not inside

    def check_names(self, d: Path, f: Path) -> None:
        """Hold every path, skill, Go name, section and rule a file names to the tree, and record
        each bare span that may be a rule key, which run judges once every key is known. Links,
        headings and test names are internal/archtest's to hold, and a keyed entry is held by the
        test that reads its document through internal/keydoc."""
        text = f.read_text()
        named = {m.end() - 1 for m in NAMED_SECTION.finditer(text)}
        for m in re.finditer("§", text):
            if m.start() not in named:
                line = text.count("\n", 0, m.start()) + 1
                self.report(f, line, "a § names no document: name it first, as in architecture §N")
        lines = text.split("\n")
        # A SKILL.md's frontmatter is YAML, where `#` opens a comment, not prose.
        prose_from = lines.index("---", 1) + 1 if lines[0] == "---" and "---" in lines[1:] else 0
        for i, line in enumerate(lines, 1):
            for tok in SPAN.findall(line):
                self.check_span(d, f, i, tok)
            if not RULE_KEY.match(line):
                self.citations += [(f, i, k) for k in BARE_KEY.findall(line)]
            for path, key in rule_citations(line):
                held = d / path if path.startswith("references/") else self.root / path
                self.check_cite(f, i, path, held, key)
            for command in (s for s in ANY_SPAN.findall(line) if " " in s):
                command = command.strip("`").replace(GO_ENV_GOROOT, "$GOROOT")
                for word in command_paths(command):
                    word = path_word(word)
                    if setting := ASSIGNMENT.fullmatch(word):
                        word = setting.group(1)
                    if BARE_CITE.fullmatch(word):
                        self.report(f, i, cites_alone(word))
                    elif names_a_path(word) and (why := self.missing(d, word)):
                        self.report(f, i, why)
            # Prose joins words with a slash (I/O, kept/dropped), so a path there is held only
            # when its first segment is a tracked entry; one in a span is held whatever it starts
            # with. Prose leaves out the spans checked above and each link's target, which
            # internal/archtest holds.
            prose = LINK_TARGET.sub("]", ANY_SPAN.sub("", line))
            for p in PROSE_PATH.findall(prose):
                p = p.rstrip(".,;:)")
                if self.first_is_tracked(p) and (why := self.missing(d, p)):
                    self.report(f, i, why)
            for key in PROSE_CITE.findall(prose) if i > prose_from else ():
                self.report(f, i, cites_alone(key))
            following = lines[i] if i < len(lines) else ""
            for m in starting_on(NAME_IN_FILE, line, following):
                name, path = m.groups()
                held = self.root / path
                if held.is_file() and not declares(held.read_text(errors="replace"), name):
                    self.report(f, i, f"{path} declares no {name}")
            for m in starting_on(SECTION, line, following):
                doc, num = m.groups()
                if not self.has(doc, r"^#{2,6} +" + re.escape(num) + r"([. ]|$)"):
                    self.report(f, i, f"docs/{doc}.md has no section {num}")

    def check_span(self, d: Path, f: Path, line: int, tok: str) -> None:
        shown, tok = tok, path_word(tok)
        if setting := ASSIGNMENT.fullmatch(tok):
            tok = shown = setting.group(1)
        if RULE_CITE.fullmatch(tok):
            return  # check_names holds a rule citation to its file, and reports it once
        if BARE_CITE.fullmatch(tok):
            self.report(f, line, cites_alone(tok))
            return
        if tok.startswith("morphic-") and "/" not in tok:
            if not {f".claude/skills/{tok}", f"cmd/{tok}"} & self.paths:
                self.report(f, line, f"no skill or command named {tok}")
        elif BARE_FILE.fullmatch(tok):
            if tok not in self.names:
                self.report(f, line, f"no file named {tok}")
        elif names_a_path(tok) and (why := self.missing(d, tok, shown)):
            self.report(f, line, why)

    def first_is_tracked(self, p: str) -> bool:
        first = p.removeprefix("./").split("/", 1)[0]
        return first in self.top_level or first in ("references", "scripts")

    def missing(self, d: Path, p: str, shown: str = "") -> str | None:
        """Say why a path a skill names is not in the tree, or None when it is: relative to the
        skill for its own references/ and scripts/, then to the repository, which holds a scripts/
        of its own, giving the skill's reason when neither holds it, and to the repository
        otherwise. A path is held up to a #entry, a line suffix or its first wildcard, and ./...
        names the module's packages. A code the module builds is None too, as is a path the tree
        lacks that names the Go toolchain's sources. The reason names shown, the path as a span
        wrote it, where p has been read out of that spelling."""
        if self.codes.fullmatch(p):
            return None
        rel = LINE_SUFFIX.sub("", p.removeprefix("./").split("#", 1)[0]).split("*", 1)[0]
        rel = "" if rel == "..." else rel.removesuffix("/...").rstrip("/")
        if not rel:
            return None
        if rel.split("/", 1)[0] in ("references", "scripts"):
            own = os.path.normpath((d / rel).relative_to(self.root).as_posix())
            why = self.absent(shown or p, own)
            if why is None or self.absent(shown or p, os.path.normpath(rel)) is None:
                return None
            return why
        rel = os.path.normpath(rel)
        why = self.absent(shown or p, rel)
        return None if why and self.in_toolchain(rel) else why

    def in_toolchain(self, rel: str) -> bool:
        """Report whether rel names a file or directory of the Go toolchain's sources, by its
        import path or its path below $GOROOT/src, never one beside or above them. A path gone
        from the tree therefore passes where the toolchain holds the same one, such as cmd/vet."""
        rel = GOROOT_SRC.sub("", rel)
        return ".." not in rel.split("/") and (self.toolchain / rel).exists()

    def check_cite(self, f: Path, line: int, path: str, held: Path, key: str) -> None:
        """Report a citation of rule key by path, at line of f, unless held holds that rule."""
        why = self.absent(path, held.relative_to(self.root).as_posix())
        if why or f"\n`{key}`\n" not in "\n" + held.read_text():
            self.report(f, line, why or f"{path} holds no rule {key}")

    def check_cited_from_outside(self) -> None:
        """Hold each rule a file outside the skills cites by its full path, as CLAUDE.md does, to
        the rule its file holds: no other check reads those citations. Each file the tree holds,
        as load_tree lists it, is read bar a binary one, and one never naming a skill's path has
        its lines left unscanned, for speed alone."""
        for rel in self.known:
            if rel.startswith(".claude/skills/"):
                continue
            f = self.root / rel
            data = f.read_bytes() if f.is_file() else b""
            if b"\0" in data or b".claude/skills/" not in data:
                continue
            for i, line in enumerate(data.decode(errors="replace").split("\n"), 1):
                for path, key in rule_citations(line):
                    if path.startswith(".claude/skills/"):
                        self.check_cite(f, i, path, self.root / path, key)

    def absent(self, shown: str, rel: str) -> str | None:
        """Say why rel, a path from the repository root, is not in the tree a clone holds, naming
        it as shown, or None when it is."""
        if rel in self.paths:
            return None
        if rel.split("/", 1)[0] != ".." and (self.root / rel).exists():
            return f"{shown} is ignored by git, so no clone holds it"
        return f"{shown} does not exist"

    def has(self, doc: str, pattern: str) -> bool:
        path = self.root / "docs" / f"{doc}.md"
        return path.is_file() and re.search(pattern, path.read_text(), re.M) is not None

    def check_scripts(self, d: Path, text: str) -> None:
        """Hold each script to Python, and each one other than a test to check_tool."""
        scripts = d / "scripts"
        if not scripts.is_dir():
            return
        # A script may import any skill's script, as each test imports the script it tests.
        siblings = {p.stem for p in (self.root / ".claude" / "skills").glob("*/scripts/*.py")}
        for s in sorted(scripts.iterdir()):
            if s.name == "__pycache__":
                continue
            if s.suffix != ".py":
                self.report(s, 0, "scripts are Python files")
                continue
            if not s.name.startswith("test_"):
                self.check_tool(d, s, text)
            self.check_python(s, siblings)

    def check_tool(self, d: Path, s: Path, text: str) -> None:
        """Hold a script to a test beside it, its interpreter declared in its first line and its
        script block, an executable mode, and a mention in SKILL.md, where a reader finds it."""
        source = s.read_text()
        if not (s.parent / f"test_{s.name}").is_file():
            self.report(s, 0, f"has no test_{s.name} beside it")
        if REQUIRES not in source:
            self.report(s, 0, f'declares no `requires-python = ">={PYTHON}"` script block')
        if not source.startswith(SHEBANG):
            self.report(s, 0, f"has no `{SHEBANG.strip()}` first line")
        if not os.access(s, os.X_OK):
            self.report(s, 0, "is not executable")
        if f"scripts/{s.name}" not in text:
            skill = (d / "SKILL.md").relative_to(self.root).as_posix()
            self.report(s, 0, f"not named in {skill}")

    def check_python(self, s: Path, siblings: set[str]) -> None:
        try:
            tree = ast.parse(s.read_text(), str(s), feature_version=PYTHON_TARGET)
        except SyntaxError as e:
            self.report(s, e.lineno or 0, f"is not Python {PYTHON}: {e.msg}")
            return
        for node in ast.walk(tree):
            names = []
            if isinstance(node, ast.Import):
                names = [a.name for a in node.names]
            elif isinstance(node, ast.ImportFrom) and node.module and not node.level:
                names = [node.module]
            for n in names:
                top = n.split(".", 1)[0]
                if top in siblings or top in sys.stdlib_module_names:
                    continue
                self.report(s, node.lineno, f"imports {top}, outside the standard library")


def findings(root: Path) -> tuple[int, list[str]]:
    """Lint the skills of the repository at root; return how many skills there are and every
    finding. A tree with no skill is an error, since a pass over nothing would print clean."""
    skills = root / ".claude" / "skills"
    if not skills.is_dir() or not any(d.is_dir() for d in skills.iterdir()):
        raise RuntimeError(f"found no skill under {skills}, so nothing was checked")
    top_level, known = load_tree(root)
    toolchain = go_sources(root)
    if toolchain is None:
        raise RuntimeError(
            "cannot locate the Go toolchain's sources; standard-library paths not checked")
    files = [root / f for f in sorted(known) if f.startswith(".claude/skills/")]
    lint = Linter(root, top_level, known, files, toolchain)
    return lint.run(), lint.findings


def main(argv: list[str] | None = None) -> int:
    # It takes no argument, so --help prints the usage and any other argument is refused, rather
    # than read as an option a clean result would then seem to have honoured.
    argparse.ArgumentParser(description=__doc__.split("\n\n")[0].replace("\n", " ")).parse_args(
        sys.argv[1:] if argv is None else argv)
    try:
        root = Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())
    except subprocess.CalledProcessError as e:
        # git says why it found no work tree. An unpacked copy has none, and the tree is what git
        # lists, so the hint says how to make one there; other causes keep git's own words.
        said = next((line.strip() for line in e.stderr.splitlines() if line.strip()),
                    f"git rev-parse exited {e.returncode}")
        print(f"skills_lint: {said}; in a copy git archive unpacked, run git init and git add -A "
              "first", file=sys.stderr)
        return 2
    except OSError as e:  # no git on PATH, or a working directory since removed
        print(f"skills_lint: {e}", file=sys.stderr)
        return 2
    try:
        n, found = findings(root)
    except (subprocess.CalledProcessError, RuntimeError, OSError) as e:
        print(f"skills_lint: {e}", file=sys.stderr)
        return 2
    for finding in found:
        print(finding)
    if found:
        print(f"skills_lint: {len(found)} finding(s)")
        return 1
    print(f"skills_lint: clean ({n} skills)")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
