#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""Compile every spec in a corpus with cmd/morphic built at a base revision and at the working
tree, and print each side's exit codes and each spec whose exit code, IR or diagnostics differ.

Usage: python3.14 .claude/skills/morphic-verifying-changes/scripts/sweep.py [-b BASE] [-t SECONDS]
       [-j JOBS] [-o OUTDIR] [CORPUS...] [-- COMPILE-FLAGS...]

BASE is the revision to compare against (default origin/main); when HEAD does not hold it, a warning
says the differences also count what BASE gained since. COMPILE-FLAGS go to each compile on both
sides, and a plain compile runs no irverify, so a change under ir/irverify sweeps with -- --verify.
Each compile also gets --diagnostics-limit 0, unless COMPILE-FLAGS set a limit or a
diagnostics format other than text: the text findings hold a code's first three alone by default,
so two builds differing past them would compare equal, and the JSON report holds every finding
and refuses a limit beside it. A side whose compile --help lists that flag by an older name,
--diagnostics-per-code-limit or --diag-limit, gets that, and one listing none gets none, as it is
older than all three and writes every finding; stderr says which side runs so. A compile running past SECONDS (default 60) is killed
and recorded as 137, and one ended by a
signal, such as the kill that ends a compile out of memory, as minus the signal's number. JOBS
compiles run at once (default half the CPUs), each holding its output in memory until it is
compared. OUTDIR defaults to a new temporary directory, and a run replaces its runs/ directory: a
spec that differs keeps both sides' outputs under OUTDIR/runs/<n>/ for diffing, and when they cannot
be written the sweep goes on and says so, as nothing it compares is on disk. OUTDIR holds a row per
spec in results.tsv: its number, both exit codes, what differs and its path. Each side's IR byte
total discounts the repository root (or, for a corpus outside it, the corpus directory) from paths
in the IR so the total compares across checkouts. The IR version a
document opens with is set aside before comparing, so a bump lists only the specs that moved: the
summary gives it once, and a spec differing in nothing else is "stamp" in results.tsv and keeps no
outputs. The .yaml, .yml and .json files CORPUS names, and those under its directories (default
testdata), are read for OpenAPI and Swagger documents: a JSON one, even one saved as .yaml or .yml,
by its top-level keys, minified or not, and a YAML one by a version key anywhere in it, so a file
naming one in a comment or a nested mapping is compiled too, and fails alike on both sides. Each
CORPUS argument is checked on its own, exiting 2 naming the first that yields no document, and the
summary prints each argument's count beside the total. The sweep reports facts and judges none:
specs that fail alike on both sides agree, so read the exit codes before taking agreement for a
pass. git and go run with the caller's configuration and environment set aside, so the base is
written from its blobs and both sides built alike whatever the caller's settings; only a partial
clone's missing blobs of the base are fetched first with them, as they may be all that reaches its
remote. Exit 0 when no spec differs but for its stamp, 1 when one does, 2 when the sweep cannot run.
"""

import argparse
import concurrent.futures
import contextlib
import functools
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import traceback
from collections import Counter
from collections.abc import Iterator
from pathlib import Path
from typing import NamedTuple

# A version key, wherever it is written: YAML can put one after a "{" or a ",", an anchor or a tag,
# or a "? ". A plain one is ended by a colon a space or the end of the file follows, so
# "openapi:schema" is another key, while a quoted one, as JSON writes it, needs no space. A key
# spelled through an escape or a folded line is still missed, as only a YAML reader would see it.
SPEC = re.compile(
    rb"""(?<![\w.-])(?:(?:openapi|swagger)\s*:(?:\s|$)|["'](?:openapi|swagger)["']\s*:)""")
# The exit recorded for a compile killed at the time limit, as a shell reports a SIGKILL.
KILLED = 137
# The member every document opens with, read as text: a document can run to hundreds of megabytes,
# and an output that opens otherwise, as another flag's may, is simply compared whole.
STAMP = re.compile(rb'\{\s*"irVersion":\s*"([^"]*)"')
# What results.tsv says of a spec whose outputs differ in nothing but the stamp.
STAMP_ALONE = "stamp"
# The flags that decide which findings a compile writes, the first under its older names too, newest
# first: builds from a22fdf93 until the flag took its present name take the one, and builds from
# 87fe1c6e to a22fdf93's parent the other. Each writes a code's first three by default.
LIMIT_FLAG = "--diagnostics-limit"
OLDER_LIMIT_FLAGS = ("--diagnostics-per-code-limit", "--diag-limit")
FORMAT_FLAG = "--diagnostics-format"
# The go settings a run keeps from the caller's: where things live and how modules are fetched.
# The prefix match drops every other variable starting GO or CGO_: each go setting not kept, and
# one that only shares the prefix, GOOGLE_* among them, which nothing the scripts run reads.
GO_KEPT = ("GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "GOPROXY", "GOSUMDB",
           "GONOSUMDB", "GOPRIVATE", "GONOPROXY", "GOINSECURE", "GOAUTH", "GOVCS")
# The mode ls-tree gives an executable blob and a symbolic link.
EXECUTABLE, SYMLINK = b"100755", b"120000"


class Output(NamedTuple):
    """What one build made of one spec."""
    code: int
    ir: bytes
    diag: bytes


class Result(NamedTuple):
    """One spec's comparison, each pair base first: stamps holds the two versions when they
    differ, and unkept why the spec's outputs could not be written."""
    n: int
    spec: Path
    codes: tuple[int, int]
    sizes: tuple[int, int]
    what: str
    stamps: tuple[str, str] | None
    unkept: str


def is_spec(data: bytes) -> bool:
    """Report whether a document is OpenAPI or Swagger: one written as JSON, which YAML files
    may hold too, by its top-level keys, and any other, JSON too deep or malformed to parse among
    it, by a version key anywhere in it. A YAML reader would settle a key's depth, but the
    standard library has none, and a file left out is a spec neither build is asked about, where
    one let in only fails alike. A byte-order mark before either is read past, as the compiler
    reads past it."""
    data = data.removeprefix(b"\xef\xbb\xbf")
    if data.lstrip()[:1] == b"{":
        try:
            doc = json.loads(data)
        except (ValueError, RecursionError):
            pass  # read as text below, as a malformed fixture still is a spec to compile
        else:
            return "openapi" in doc or "swagger" in doc
    return SPEC.search(data) is not None


def find_specs_by_arg(corpus: list[Path]) -> list[tuple[Path, list[Path]]]:
    """Return each corpus argument beside the OpenAPI and Swagger documents it names or holds;
    raise ValueError for the first argument that yields none."""
    groups = []
    for d in corpus:
        candidates = ([d] if d.is_file()
                      else sorted(d.rglob("*")) if d.is_dir() else [])
        found = [p.resolve() for p in candidates
                 if p.suffix in (".yaml", ".yml", ".json") and p.is_file()
                 and is_spec(p.read_bytes())]
        if not found:
            raise ValueError(f"no OpenAPI or Swagger documents under {d}")
        groups.append((d, found))
    return groups


def find_specs(corpus: list[Path]) -> list[Path]:
    """Return the OpenAPI and Swagger documents among the .yaml, .yml and .json files corpus names
    and those under its directories; raise ValueError for any argument holding none."""
    return [p for _, found in find_specs_by_arg(corpus) for p in found]


def compile_one(binary: Path, spec: Path, flags: list[str], limit: int) -> Output:
    """Compile spec with binary and return what it wrote. The output comes back through pipes, as
    a compile writing to a full disk would fail, and read as a difference between the builds."""
    try:
        done = subprocess.run([str(binary), "compile", *flags, "--", str(spec)],
                              capture_output=True, timeout=limit)
    except subprocess.TimeoutExpired as e:
        return Output(KILLED, e.stdout or b"", e.stderr or b"")
    return Output(done.returncode, done.stdout, done.stderr)


def every_finding(side: str, binary: Path, spec: Path, flags: list[str], limit: int) -> list[str]:
    """Return flags with a limit of 0 after them, so side's binary writes every finding as text,
    unless they set a limit of their own or a format other than text, whose last value counts as
    the command reads it. The flag is the one the binary's compile --help lists, given spec as any
    compile is and held to limit seconds as one; stderr says where that is not LIMIT_FLAG."""
    fmt = "text"
    for i, flag in enumerate(flags):
        if flag == LIMIT_FLAG or flag.startswith(LIMIT_FLAG + "="):
            return flags
        if flag == FORMAT_FLAG and i + 1 < len(flags):
            fmt = flags[i + 1]
        elif flag.startswith(FORMAT_FLAG + "="):
            fmt = flag.removeprefix(FORMAT_FLAG + "=")
    if fmt != "text":
        return flags
    listed = compile_one(binary, spec, ["--help"], limit).ir.decode(errors="replace").split()
    if LIMIT_FLAG in listed:
        return [*flags, LIMIT_FLAG, "0"]
    older = next((flag for flag in OLDER_LIMIT_FLAGS if flag in listed), None)
    how = (f"with {older}, its older name" if older
           else "with no limit, and a build older than every name writes every finding")
    print(f"sweep: {side}'s compile lists no {LIMIT_FLAG}, so it runs {how}", file=sys.stderr)
    return [*flags, older, "0"] if older else flags


def split_stamp(ir: bytes) -> tuple[str | None, bytes]:
    """Return the IR version a document opens with and the bytes after it, or None and the whole
    output when it opens with none. An empty version is a version, so it is compared as one."""
    m = STAMP.match(ir)
    return (m[1].decode(errors="replace"), ir[m.end():]) if m else (None, ir)


def difference(b: Output, h: Output) -> tuple[str, tuple[str, str] | None]:
    """Return what differs between two builds' outputs, and their versions when those differ."""
    base_stamp, base_rest = split_stamp(b.ir)
    head_stamp, head_rest = split_stamp(h.ir)
    what = [] if b.code == h.code else [f"exit({b.code}->{h.code})"]
    if base_rest != head_rest:
        what.append("ir")
    if b.diag != h.diag:
        what.append("diagnostics")
    both = base_stamp is not None and head_stamp is not None
    stamps = (base_stamp, head_stamp) if both and base_stamp != head_stamp else None
    return " ".join(what) or (STAMP_ALONE if stamps else ""), stamps


def keep(run: Path, b: Output, h: Output) -> str:
    """Write a spec's outputs under run for diffing; on failure leave none of them, and return why,
    so that one disk's limit costs a diff and never a result."""
    try:
        run.mkdir(parents=True, exist_ok=True)
        for side, output in (("base", b), ("head", h)):
            (run / f"{side}.ir").write_bytes(output.ir)
            (run / f"{side}.diag").write_bytes(output.diag)
    except OSError as e:
        shutil.rmtree(run, ignore_errors=True)
        return str(e)
    return ""


def spec_base(spec: Path, corpus_arg: Path, root: Path) -> Path:
    """Return the directory prefix discounted from spec's IR byte total: the repository root for a
    spec inside it, otherwise the corpus directory holding spec, or spec's own parent for a file
    argument or a symlink reaching outside that directory."""
    if spec.is_relative_to(root):
        return root
    if corpus_arg.is_dir() and spec.is_relative_to(corpus_arg):
        return corpus_arg
    return spec.parent


def path_prefix(base: Path) -> bytes:
    """Return the JSON-encoded directory prefix to discount from IR byte totals, or b"" for a
    filesystem root. Uses ensure_ascii=False to match ir.Document's UTF-8 JSON encoding. A
    directory name that is not UTF-8 keeps its own bytes rather than stopping the sweep, though
    no IR holds it, as morphic writes no document naming such a path."""
    if base.parent == base:
        return b""
    return json.dumps(str(base) + os.sep, ensure_ascii=False)[1:-1].encode(errors="surrogateescape")


def ir_bytes(ir: bytes, prefix: bytes) -> int:
    """Return the byte length of ir with each occurrence of prefix, the base directory and its
    separator as sources[].path spells them, discounted. Only that spelling is, so a total holding
    another still depends on where the checkout or corpus sits: a message naming the base without
    its separator or a path outside it, escaping a quote or backslash again, or reading a backslash
    as a separator (#2440)."""
    return len(ir) - ir.count(prefix) * len(prefix) if prefix else len(ir)


def compare(base: Path, head: Path, specs: list[Path], out: Path, flags: list[str],
            limit: int, jobs: int, prefixes: list[bytes] | None = None) -> list[Result]:
    """Run both binaries over every spec, with flags as every_finding completes them for each,
    keeping the outputs of each that differs but for its stamp, which is what a later diff can
    use."""
    if prefixes is not None and len(prefixes) != len(specs):
        raise ValueError(f"got {len(prefixes)} prefixes for {len(specs)} specs")
    base_flags = every_finding("base", base, specs[0], flags, limit)
    head_flags = every_finding("head", head, specs[0], flags, limit)

    def one(item):
        n, spec, prefix = item
        b = compile_one(base, spec, base_flags, limit)
        h = compile_one(head, spec, head_flags, limit)
        what, stamps = difference(b, h)
        unkept = keep(out / "runs" / str(n), b, h) if what not in ("", STAMP_ALONE) else ""
        sizes = (ir_bytes(b.ir, prefix), ir_bytes(h.ir, prefix))
        return Result(n, spec, (b.code, h.code), sizes, what, stamps, unkept)

    # A number names another spec once the corpus changes, so no earlier run's pair may be kept.
    shutil.rmtree(out / "runs", ignore_errors=True)
    items = [(n, spec, prefixes[n - 1] if prefixes is not None else b"")
             for n, spec in enumerate(specs, 1)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=jobs) as pool:
        return list(pool.map(one, items))


def write_table(results: list[Result], table: Path, rel) -> str:
    """Write a row per spec to table; return where they are, or why they are not."""
    rows = "".join(f"{r.n}\t{r.codes[0]}\t{r.codes[1]}\t{r.what or '-'}\t{rel(r.spec)}\n"
                   for r in results)
    try:
        table.write_text("n\tbase\thead\tdiffers\tspec\n" + rows)
    except OSError as e:
        with contextlib.suppress(OSError):  # a table cut short reads as a sweep of fewer specs
            table.unlink()
        return f"no rows written: {e}"
    return f"a row per spec in {table}"


def report(results: list[Result], root: Path, out: Path,
           counts: list[tuple[Path, int]] | None = None) -> int:
    def rel(p: Path) -> str:
        return p.relative_to(root).as_posix() if p.is_relative_to(root) else str(p)

    per_arg = f" ({', '.join(f'{rel(p)}={n}' for p, n in counts)})" if counts else ""
    print(f"sweep: {len(results)} specs{per_arg}; {write_table(results, out / 'results.tsv', rel)}")
    for i, side in enumerate(("base", "head")):
        dist = Counter(r.codes[i] for r in results)
        size = sum(r.sizes[i] for r in results)
        codes = " ".join(f"{code}x{count}" for code, count in sorted(dist.items()))
        print(f"  {side} exit codes: {codes}; IR bytes: {size}")
    for (old, new), count in sorted(Counter(r.stamps for r in results if r.stamps).items()):
        alone = sum(r.stamps == (old, new) and r.what == STAMP_ALONE for r in results)
        print(f"sweep: irVersion {old} -> {new} on {count} of {len(results)} specs, set aside "
              f"below; {alone} of them differ in nothing else")
    differ = [r for r in results if r.what not in ("", STAMP_ALONE)]
    if not differ:
        print("sweep: no spec's exit code, IR or diagnostics differ")
        return 0
    print(f"sweep: {len(differ)} of {len(results)} specs differ (n, then what):")
    for r in differ:
        print(f"  {r.n}  {rel(r.spec)}: {r.what}")
    print(f"compare one with: diff {out}/runs/<n>/base.ir {out}/runs/<n>/head.ir, and the "
          ".diag pair for its diagnostics")
    unkept = [r for r in differ if r.unkept]
    if unkept:
        print(f"sweep: the outputs of {len(unkept)} of them were not kept: {unkept[0].unkept}")
    return 1


# The scopes git honours safe.directory in, read in this order, as git config names them.
SAFE_SCOPES = (b"system", b"global", b"command")


@functools.cache
def safe_directories() -> tuple[str, ...]:
    """The safe.directory values the caller's own git honours, which git_environment sets aside:
    its system, global and command scopes in the order git reads them, an empty value emptying the
    list, each value byte for byte; a repository's own value, which git ignores, is skipped.
    GIT_CONFIG, the one file git config alone would read, is dropped."""
    done = subprocess.run(["git", "config", "--show-scope", "-z", "--get-all", "safe.directory"],
                          cwd=os.path.abspath(os.sep), capture_output=True,
                          env={name: value for name, value in os.environ.items()
                               if name != "GIT_CONFIG"})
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
    """git in root with args and the caller's safe directories carried in. No command here reads
    attributes or excludes, so their files need no setting aside."""
    carried = [part for value in safe_directories() for part in ("-c", f"safe.directory={value}")]
    return ["git", *carried, "-C", str(root), *args]


def git_environment() -> dict[str, str]:
    """The environment git runs in: the caller's with every GIT_ variable dropped, and the user's
    and the system's configuration and the system's attributes file set aside, so only the
    repository's own applies."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                       GIT_ATTR_NOSYSTEM="1")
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
    return done.stdout.strip()


def unheld_base_warning(root: Path, sha: str) -> str | None:
    """Return a warning when HEAD does not hold the base, so the comparison also counts the
    commits the base gained since the branch left it."""
    held = subprocess.run(git_command(root, "merge-base", "--is-ancestor", sha, "HEAD"),
                          capture_output=True, env=git_environment()).returncode == 0
    if held:
        return None
    return (f"sweep: HEAD does not hold {sha[:12]}, so every difference includes what the base "
            "gained since the branch left it; merge it in, or pass -b $(git merge-base HEAD "
            "origin/main)")


def resolve_base(base: str) -> tuple[Path, str]:
    """Return the resolved repository root the current directory is in, and the commit base
    names."""
    root = Path(git(Path.cwd(), "rev-parse", "--show-toplevel")).resolve()
    return root, git(root, "rev-parse", "--verify", f"{base}^{{commit}}")


def export_base(root: Path, sha: str, dest: Path) -> None:
    """Write commit sha's tree into dest from its blobs, without writing to root: ls-tree lists
    each entry and cat-file prints each blob as committed, so no attribute, filter or setting
    changes a byte or drops a file, as git archive's export-ignore would. A symlink is written as
    one and a submodule, holding no file here, is left out. A failure raises CalledProcessError
    naming git's own error, and an entry whose name leaves dest raises ValueError."""
    if dest.is_symlink() or dest.is_file():
        dest.unlink()
    else:
        shutil.rmtree(dest, ignore_errors=True)
    dest.mkdir(parents=True)
    listing = subprocess.run(git_command(root, "ls-tree", "-r", "-z", "--full-tree", sha),
                             check=True, capture_output=True, env=git_environment()).stdout
    blobs = []
    for entry in filter(None, listing.split(b"\0")):
        info, _, path = entry.partition(b"\t")
        mode, kind, name = info.split(b" ")
        if kind == b"blob":
            blobs.append((mode, name, path))
    batch = subprocess.run(git_command(root, "cat-file", "--batch"), check=True,
                           input=b"".join(name + b"\n" for _, name, _ in blobs),
                           capture_output=True, env=git_environment()).stdout
    for (mode, _, path), content in zip(blobs, batch_contents(batch, len(blobs)), strict=True):
        target = inside(dest, os.fsdecode(path))
        target.parent.mkdir(parents=True, exist_ok=True)
        if mode == SYMLINK:
            target.symlink_to(os.fsdecode(content))
            continue
        target.write_bytes(content)
        target.chmod(0o755 if mode == EXECUTABLE else 0o644)


# batch_contents, inside and fetch_missing_blobs, with its GIT_PLACES, are copied in other scripts,
# and test_skills_lint holds the copies alike, as each script runs on its own.
def batch_contents(batch: bytes, count: int) -> Iterator[bytes]:
    """Each of count objects' contents in git cat-file --batch's output, in order, read by index
    so that each costs its own size alone."""
    offset = 0
    for _ in range(count):
        end = batch.index(b"\n", offset)
        size = int(batch[offset:end].split(b" ")[2])
        yield batch[end + 1:end + 1 + size]
        offset = end + 1 + size + 1


def inside(into: Path, name: str) -> Path:
    """Where a tree entry's name lands below into; raise ValueError where a .. segment, an
    absolute name or a symbolic link written before the entry would take it outside, as a tree
    written by hand can hold."""
    target = into / name
    if not target.resolve().is_relative_to(into.resolve()):
        raise ValueError(f"{name!r} leaves {into}")
    return target


# The variables naming a repository's place, which would turn the caller's git to another one, and
# GIT_CONFIG, the one file git config alone would read.
GIT_PLACES = ("GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
              "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
              "GIT_CONFIG")


def fetch_missing_blobs(root: Path, revision: str) -> str:
    """Fetch each blob of revision's tree a partial clone lacks, all at once and with the caller's
    own git settings: its remote may be reached through them alone, and a git reading the blobs one
    by one fetches them one by one. Return git's error, "" when it had none. Only the objects are
    kept, which no setting changes, so what the script reads still turns on none. A clone that is
    not partial is left alone."""
    environment = {name: value for name, value in os.environ.items() if name not in GIT_PLACES}

    def git(*args: str) -> subprocess.CompletedProcess[bytes]:
        return subprocess.run(["git", "-C", str(root), *args], input=b"", capture_output=True,
                              env=environment)

    partial = r"^(remote\..*\.promisor|extensions\.partialclone)$"
    if git("config", "--get-regexp", partial).returncode != 0:
        return ""
    empty = git("hash-object", "-t", "tree", "--stdin").stdout.decode().strip()
    # A diff's statistics read every blob, and git fetches the ones a diff needs in one request.
    done = git("diff-tree", "-r", "--shortstat", empty, revision, "--")
    if done.returncode == 0:
        return ""
    return done.stderr.decode(errors="replace").strip() or f"git diff-tree exited {done.returncode}"


def failure(error: subprocess.CalledProcessError) -> str:
    """What a failed git or go says of itself, as text whether its output was read as bytes or
    not, or its exit status when it says nothing."""
    said = error.stderr or ""
    text = said.decode(errors="replace") if isinstance(said, bytes) else said
    return text.strip() or str(error)


def build_pair(root: Path, sha: str, out: Path) -> tuple[Path, Path]:
    """Build cmd/morphic at commit sha and at the working tree, as out/base and out/head,
    exporting the base from its blobs into out/base-src removed afterwards; warn when HEAD does
    not hold sha."""
    warning = unheld_base_warning(root, sha)
    if warning:
        print(warning, file=sys.stderr)
    src = out / "base-src"
    try:
        build(root, "./cmd/morphic", out / "head")
        export_base(root, sha, src)
        build(src, "./cmd/morphic", out / "base")
    finally:
        shutil.rmtree(src, ignore_errors=True)
    return out / "base", out / "head"


def build(src: Path, package: str, dest: Path) -> None:
    # -trimpath keeps the base binary's hash independent of out/base-src's temporary path, so
    # repeated sweeps with -- --cache-dir hit the IR cache on base's side. -buildvcs=false keeps
    # go from running git, which reads the caller's settings, to stamp a revision: the base's
    # export has none, and the head's would follow the caller's GIT_DIR or global configuration.
    cmd = ["go", "build", "-trimpath", "-buildvcs=false", "-o", str(dest), package]
    subprocess.run(cmd, cwd=src, check=True, capture_output=True, text=True, errors="replace",
                   env=go_environment())


def parse(argv: list[str]) -> argparse.Namespace:
    flags = []
    if "--" in argv:
        i = argv.index("--")
        argv, flags = argv[:i], argv[i + 1:]
    # --help prints the docstring, whose usage line names the compile flags and whose prose says
    # what each option does; argparse's own usage would leave the flags out.
    p = argparse.ArgumentParser(usage=argparse.SUPPRESS, description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("-b", dest="base", metavar="BASE", default="origin/main")
    p.add_argument("-t", dest="limit", metavar="SECONDS", type=int, default=60)
    p.add_argument("-j", dest="jobs", metavar="JOBS", type=int,
                   default=max(1, (os.process_cpu_count() or 2) // 2))
    p.add_argument("-o", dest="out", metavar="OUTDIR")
    p.add_argument("corpus", metavar="CORPUS", nargs="*")
    args = p.parse_args(argv)
    if args.limit < 1 or args.jobs < 1:
        p.error("-t and -j must be at least 1")
    args.flags = flags
    return args


def main(argv: list[str] | None = None) -> int:
    args = parse(sys.argv[1:] if argv is None else argv)
    try:
        root, sha = resolve_base(args.base)
    except subprocess.CalledProcessError as e:
        print(f"sweep: {failure(e)}", file=sys.stderr)
        return 2
    try:
        out = Path(args.out or tempfile.mkdtemp()).resolve()
        out.mkdir(parents=True, exist_ok=True)
    except OSError as e:
        print(f"sweep: {e}", file=sys.stderr)
        return 2
    corpus = [Path(c).resolve() for c in args.corpus] or [root / "testdata"]
    try:
        groups = find_specs_by_arg(corpus)
    except ValueError as e:
        print(f"sweep: {e}", file=sys.stderr)
        return 2
    specs = [p for _, found in groups for p in found]
    prefixes = [path_prefix(spec_base(p, d, root)) for d, found in groups for p in found]
    counts = [(d, len(found)) for d, found in groups]
    if error := fetch_missing_blobs(root, sha):
        print(f"sweep: fetching the base's blobs: {error}", file=sys.stderr)
        return 2
    print(f"sweep: building head from the working tree and base at {sha[:12]}")
    try:
        base, head = build_pair(root, sha, out)
    except subprocess.CalledProcessError as e:
        print(f"sweep: {failure(e)}", file=sys.stderr)
        return 2
    except ValueError as e:
        print(f"sweep: the base's tree: {e}", file=sys.stderr)
        return 2
    results = compare(base, head, specs, out, args.flags, args.limit, args.jobs, prefixes=prefixes)
    return report(results, root, out, counts)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
