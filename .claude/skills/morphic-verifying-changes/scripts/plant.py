#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""Plant each Go mutant of a list alone in a throwaway worktree, run its tests, and print what it read.

Usage: python3.14 .claude/skills/morphic-verifying-changes/scripts/plant.py [-r REV] [--timeout SECONDS]
           [--gocache DIR] [--cache-limit GIB] [--disk-floor GIB] [--no-confirm] MUTANTS

MUTANTS is a JSON file holding a list of mutants, each an object with "path" (a file git tracks,
from the repository root, in printable characters, so no tab or line break), "old" (text occurring
exactly once in it), "new" (its replacement), and optionally "name" (a non-empty string of printable
characters), "run" (the packages to test, default ["./..."]) and "args" (go test flags before the
packages, such as ["-run", "^TestX$"]), and no other key. REV (default HEAD) is the revision the
worktree holds, what a sparse checkout leaves out included; pass "$(git stash create)" for
uncommitted work, with new files added first.

The run is held to references/plant-worktrees.md and references/mutation.md: one worktree for the
whole list, removed at the end; each package list's clean run first, which must pass and run a test;
before each plant the tree is checked clean, ignored files included, after it the tree holds that
one file changed, and the tree is restored whatever the run does. A TERM, HUP or INT ends the run,
its go test's process group killed and the worktree removed; one arriving while git or a check is at
work on the worktree waits for the next go test, or the end, and one ignored from the start, as
nohup leaves a HUP, ends nothing. Each go test runs with -count=1 -vet=off, a -timeout a minute past
--timeout unless args hold one, so --timeout ends it first, a GOCACHE of its own (cleaned past
--cache-limit) and its work directory beside the worktree; as it ends, that directory is removed and
what its process group still runs is killed. The run stops where the worktree's or the cache's file
system has less than --disk-floor free. --timeout is a millisecond to two weeks and each GiB bound a
byte to 8 EiB. git and go run with the caller's configuration and environment set aside, as
.claude/skills/morphic-curating-skills/references/scripts.md asks, bar two things of git's: the
safe.directory values of the caller's system, global and command scopes, carried through so a
repository its git reads is read, and the fetch, made with all the caller's settings before the
worktree is added, of the blobs of REV a partial clone lacks. A survivor of a run narrower than
./..., by its packages or by args, is run again over ./... with no args, in the tree restored and
planted afresh, unless --no-confirm; ./...'s own clean run is made when the first such survivor
needs it, and where it does not pass, which stderr notes once, naming --no-confirm and --timeout,
each such survivor reads no verdict and the run goes on. A --gocache naming go's own cache is
refused.

Each mutant prints one tab-separated line: its name, a label, and the facts the label is read from.
The facts are exit=<status> (or exit=timeout), passed=<packages passing with a test run>,
failed=<the tests --- FAIL lines name>, marker=<a [build failed] or [setup failed] go test printed>
and over=./... where the reading is the rerun's; for a survivor ./...'s clean run left unread, its
narrowed run's facts and clean.<fact> for each of that clean run's; for a mutant not planted,
occurs=<how often its old text occurs, overlaps counted>, unchanged=yes (its new text is its old)
or missing=<a path no file in the tree>. The label maps them, in this order: not applied; timed out
(exit=timeout); did not build (a marker); killed (a failed test); no verdict (a nonzero exit naming
no failed test, among them a limit's 124, 137 or 143 or a signal's, or passed=0, or a
clean.<fact>), which a reader judges; else survived. Exit 0 when every mutant was read, 2 when the
run cannot go on or crashes, 128 plus the signal's number when stopped.
"""

import argparse
import contextlib
import functools
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import traceback
from collections.abc import Callable, Iterator
from dataclasses import dataclass, field, replace
from pathlib import Path

# The go settings a run keeps from the caller's: where things live and how modules are fetched.
# The prefix match drops every other variable starting GO or CGO_: each go setting not kept, and
# one that only shares the prefix, GOOGLE_* among them, which nothing the scripts run reads.
# GOMAXPROCS, GOMEMLIMIT, GOGC and GOTOOLCHAIN go too, so that no mutant's verdict hangs on the
# caller's runtime or toolchain: the bounds this script owns are --timeout, --cache-limit and
# --disk-floor.
GO_KEPT = ("GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "GOPROXY", "GOSUMDB",
           "GONOSUMDB", "GOPRIVATE", "GONOPROXY", "GOINSECURE", "GOAUTH", "GOVCS")
FAILED_TEST = re.compile(rb"^\s*--- FAIL: (\S+)", re.M)
BUILD_FAILED = re.compile(rb"\[(build|setup) failed\]")
PASSED_PACKAGE = re.compile(rb"^ok\s+\S+\s+(?!.*\[no tests to run\])", re.M)
GIB = 1 << 30
# The longest --timeout, two weeks: longer than any run, and short of the 292 years go's -timeout,
# a count of nanoseconds in 64 bits, takes.
MAX_TIMEOUT = 14 * 24 * 60 * 60
# The largest GiB bound, 8 EiB or 2**63 bytes: no file system counts more, its sizes being signed
# 64-bit numbers.
MAX_GIB = 1 << 33
# The key of ./...'s clean run, which confirms a survivor of a narrowed run.
MODULE = ("--", "./...")
# The signals that end a run early, its worktree removed first.
STOP_SIGNALS = (signal.SIGHUP, signal.SIGINT, signal.SIGTERM)


class PlantError(Exception):
    """The run cannot go on: a command failed, the tree is not as a verdict needs, or disk ran low."""


@dataclass
class Mutant:
    name: str
    path: str
    old: str
    new: str
    run: list[str] = field(default_factory=lambda: ["./..."])
    args: list[str] = field(default_factory=list)


@dataclass
class Outcome:
    status: int | None  # None where the run passed its timeout, its output unread
    output: bytes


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


def go_cache_environment(cache: Path) -> dict[str, str]:
    """go_environment with the run's own GOCACHE."""
    return {**go_environment(), "GOCACHE": str(cache)}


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


@dataclass(frozen=True)
class Git:
    """git run with the caller's configuration set aside, bar the safe.directory values it carries,
    checking out what a sparse checkout leaves out too. With tree given it runs on that worktree
    alone, and fails where its .git file is gone rather than look for a repository above it."""
    safe: tuple[str, ...] = ()
    tree: Path | None = None

    def command(self, *args: str) -> list[str]:
        settings = [f"core.attributesFile={os.devnull}", f"core.excludesFile={os.devnull}",
                    "core.sparseCheckout=false",
                    *(f"safe.directory={value}" for value in self.safe)]
        return ["git", *(part for setting in settings for part in ("-c", setting)), *args]

    def __call__(self, root: Path, *args: str) -> str:
        """Run git in root; raise PlantError on failure."""
        environment = git_environment()
        if self.tree is not None:
            environment.update(GIT_DIR=str(self.tree / ".git"), GIT_WORK_TREE=str(self.tree))
        done = subprocess.run(self.command(*args), cwd=root, capture_output=True, env=environment)
        if done.returncode != 0:
            error = done.stderr.decode(errors="replace").strip()
            raise PlantError(f"git {args[0]}: {error or f'exit {done.returncode}'}")
        return done.stdout.decode(errors="replace")


@contextlib.contextmanager
def signal_mask(how: int) -> Iterator[None]:
    """Block (signal.SIG_BLOCK) or let through (signal.SIG_UNBLOCK) the signals that stop a run
    until the body ends, then put the mask back: one arriving while blocked is handled once let
    through, and a command the body starts keeps the mask, so no terminal's INT ends it."""
    before = signal.pthread_sigmask(signal.SIG_BLOCK, ())
    try:
        signal.pthread_sigmask(how, STOP_SIGNALS)
        yield
    finally:
        signal.pthread_sigmask(signal.SIG_SETMASK, before)


def kill_group(process: subprocess.Popen) -> None:
    """Kill what still runs of process's whole group, and wait for process."""
    with process:
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass


def go_test(tree: Path, cache: Path, args: list[str], packages: list[str], timeout: float) -> Outcome:
    """Run go test in tree until it ends or passes timeout, then kill whatever its process group
    still runs, as a test can leave a process writing into the tree; so too on any exception, a
    signal's SystemExit and an INT's KeyboardInterrupt among them. Called with the signals that stop
    a run blocked, it lets them through only while it waits, so none falls between go's start and
    the kill. go's output goes to a file, which such a process holds open without holding up the
    wait. go's work directory (GOTMPDIR) is beside the tree and removed after each run, as a killed
    go test leaves its own behind."""
    # Past timeout, so go's own limit, 10 minutes unless told, never comes first. Under 0, none, go
    # waits without end for output a test's leftover process holds open, and else for a tenth of the
    # limit, 5 seconds at least.
    limit = f"-timeout={int(timeout) + 60}s"
    command = ["go", "test", "-count=1", "-vet=off", limit, *args, *packages]
    scratch = tree.parent / "gotmp"
    scratch.mkdir(exist_ok=True)
    # A test running git would act on the repository a GIT_DIR of the caller's names, not the tree.
    environment = {name: value for name, value in go_cache_environment(cache).items()
                   if name not in GIT_PLACES}
    process = None
    with tempfile.TemporaryFile() as output:
        try:
            # The child lifts the mask again, as a test may signal itself or a command it starts.
            process = subprocess.Popen(
                command, cwd=tree, env={**environment, "GOTMPDIR": str(scratch)},
                stdout=output, stderr=subprocess.STDOUT, start_new_session=True,
                preexec_fn=lambda: signal.pthread_sigmask(signal.SIG_UNBLOCK, STOP_SIGNALS))
            with signal_mask(signal.SIG_UNBLOCK):
                status = process.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            status = None
        finally:
            if process is not None:
                kill_group(process)
            shutil.rmtree(scratch, ignore_errors=True)
        if status is None:
            return Outcome(None, b"")
        output.seek(0)
        return Outcome(status, output.read())


def read_run(outcome: Outcome) -> tuple[str, list[str]]:
    """The facts a run printed and the label they map to, as the docstring orders them: never the
    exit status alone."""
    if outcome.status is None:
        return "timed out", ["exit=timeout"]
    failed = list(dict.fromkeys(m.decode(errors="replace") for m in FAILED_TEST.findall(outcome.output)))
    marker = BUILD_FAILED.search(outcome.output)
    passed = len(PASSED_PACKAGE.findall(outcome.output))
    facts = [f"exit={outcome.status}", f"passed={passed}"]
    if failed:
        facts.append("failed=" + ",".join(failed))
    if marker:
        facts.append("marker=" + marker.group(0).decode())
    if marker:
        return "did not build", facts
    if failed:
        return "killed", facts
    if outcome.status != 0 or passed == 0:
        return "no verdict", facts
    return "survived", facts


def read_mutants(path: Path) -> list[Mutant]:
    """Read and check the list of mutants."""
    try:
        entries = json.loads(path.read_text())
    except (OSError, ValueError) as error:
        raise PlantError(f"{path}: {error}") from error
    if not isinstance(entries, list) or not entries:
        raise PlantError(f"{path}: not a non-empty list of mutants")
    mutants = []
    for number, entry in enumerate(entries, 1):
        if not isinstance(entry, dict) or not all(isinstance(entry.get(k), str) for k in ("path", "old", "new")):
            raise PlantError(f"{path}: mutant {number} needs string path, old and new")
        if unknown := sorted(entry.keys() - {"path", "old", "new", "name", "run", "args"}):
            raise PlantError(f"{path}: mutant {number} holds {', '.join(unknown)}, no key of a mutant")
        if ".git" in Path(entry["path"]).parts:
            raise PlantError(f"{path}: mutant {number}'s path is in .git, which git never tracks")
        run, args = entry.get("run", ["./..."]), entry.get("args", [])
        if not (isinstance(run, list) and run and all(isinstance(p, str) for p in run)
                and isinstance(args, list) and all(isinstance(a, str) for a in args)):
            raise PlantError(f"{path}: mutant {number} needs run as a non-empty list of strings "
                             "and args as a list of strings")
        if not entry["path"].isprintable():
            raise PlantError(f"{path}: mutant {number}'s path holds a character that is not "
                             "printable, which its one line of output cannot take")
        name = entry.get("name", str(number))
        if not (isinstance(name, str) and name and name.isprintable()):
            raise PlantError(f"{path}: mutant {number}'s name is no non-empty string of printable "
                             "characters, which its one line of output needs")
        mutants.append(Mutant(name, entry["path"], entry["old"], entry["new"], run, args))
    return mutants


def occurrences(text: bytes, part: bytes) -> int:
    """How often part occurs in text, each overlapping occurrence counted, as bytes.count does
    not: "0, 0" occurs twice in "0, 0, 0"."""
    count, at = 0, text.find(part)
    while at != -1:
        count += 1
        at = text.find(part, at + 1)
    return count


def changed(git: Git, tree: Path) -> list[str]:
    """Each entry git status gives for the tree, untracked and ignored files included."""
    status = git(tree, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored")
    return [entry for entry in status.split("\0") if entry]


@dataclass
class Run:
    """One worktree and cache, what each clean run already made read, the limits each verdict waits
    on, where a notice goes, and the commit a restore puts the worktree at."""
    tree: Path
    cache: Path
    timeout: float
    cache_limit: int
    disk_floor: int
    git: Git = field(default_factory=Git)
    tester: Callable[[Path, Path, list[str], list[str], float], Outcome] = go_test
    clean_runs: dict[tuple[str, ...], tuple[str, list[str]]] = field(default_factory=dict)
    notify: Callable[[str], None] = lambda line: None
    commit: str = "HEAD"

    def guard_disk(self) -> None:
        """Make the cache where it is missing, clean it past its limit, and stop where its file
        system or the tree's is below the disk floor."""
        self.cache.mkdir(parents=True, exist_ok=True)
        used = sum(f.stat().st_size for f in self.cache.rglob("*") if f.is_file())
        if used > self.cache_limit:
            subprocess.run(["go", "clean", "-cache"], cwd=self.tree,
                           env=go_cache_environment(self.cache), capture_output=True)
        if min(shutil.disk_usage(each).free for each in (self.tree, self.cache)) < self.disk_floor:
            raise PlantError(f"less than {self.disk_floor / GIB:g} GiB of disk free")

    def test(self, args: list[str], packages: list[str]) -> Outcome:
        self.guard_disk()
        return self.tester(self.tree, self.cache, args, packages, self.timeout)

    def clean_reading(self, args: list[str], packages: list[str]) -> tuple[str, list[str]]:
        """Run packages on the clean tree once, and give the label and facts that run read."""
        key = (*args, "--", *packages)
        reading = self.clean_runs.get(key)
        if reading is None:
            try:
                reading = read_run(self.test(args, packages))
            finally:
                self.restore()
            self.clean_runs[key] = reading
        return reading

    def baseline(self, args: list[str], packages: list[str]) -> None:
        """Hold packages' clean run to passing and running a test, as no verdict holds otherwise."""
        label, facts = self.clean_reading(args, packages)
        if label == "survived":
            return
        remedy = ("a mutant's run and args must pass there and run a test" if label != "timed out"
                  else f"a --timeout above {self.timeout:g} seconds gives it longer")
        raise PlantError(f"the clean tree's run of {' '.join([*args, *packages])}: {label} "
                         f"{' '.join(facts)}; {remedy}")

    def module_facts(self) -> list[str]:
        """The facts of ./...'s clean run where it did not pass, noted once; none where it did."""
        made = MODULE in self.clean_runs
        label, facts = self.clean_reading([], ["./..."])
        if label == "survived":
            return []
        if not made:
            self.notify(f"the clean tree's run of ./...: {label} {' '.join(facts)}, so each survivor "
                        "of a narrowed run reads no verdict; --no-confirm reads none over ./..., "
                        f"and a --timeout above {self.timeout:g} seconds gives a slow run longer")
        return facts

    def restore(self) -> None:
        """Put the tree back at commit, whatever a run did to it."""
        # A test can commit in the tree or check a branch out. HEAD alone is moved back: a reset to
        # commit would move that branch, which the caller's repository shares.
        self.git(self.tree, "update-ref", "--no-deref", "HEAD", self.commit)
        self.git(self.tree, "reset", "-q", "--hard")
        # -x takes what git ignores too, and -f twice a repository a test made.
        self.git(self.tree, "clean", "-qffdx")
        if changed(self.git, self.tree):
            raise PlantError("the tree is not clean after its restore")

    def write(self, mutant: Mutant, target: Path, source: bytes, relative: str) -> None:
        """Plant the mutant in the clean tree, which then holds that one file changed."""
        if changed(self.git, self.tree):
            raise PlantError(f"the tree is not clean before {mutant.name}")
        target.write_bytes(source.replace(mutant.old.encode(), mutant.new.encode(), 1))
        if [e[3:] for e in changed(self.git, self.tree)] != [relative]:
            raise PlantError(f"git lists no change {mutant.name} made to {relative}, as where the "
                             "file's attributes undo it, which a restore leaves changed")

    def reading(self, mutant: Mutant, target: Path, source: bytes, relative: str,
                args: list[str], packages: list[str]) -> tuple[str, list[str]]:
        """Plant the mutant, read one run's facts and label, and restore the tree whatever
        happens."""
        try:
            self.write(mutant, target, source, relative)
            return read_run(self.test(args, packages))
        finally:
            self.restore()

    def plant(self, mutant: Mutant, confirm: bool) -> tuple[str, list[str]]:
        """Plant one mutant, read its run's facts and label, and read a survivor of a narrowed run
        again over ./... in a tree restored and planted afresh, so nothing the first run wrote
        reaches the second."""
        if changed(self.git, self.tree):
            raise PlantError(f"the tree is not clean before {mutant.name}")
        target = (self.tree / mutant.path).resolve()
        if not target.is_relative_to(self.tree.resolve()) or not target.is_file():
            return "not applied", [f"missing={mutant.path}"]
        source = target.read_bytes()
        count = occurrences(source, mutant.old.encode())
        if count != 1:
            return "not applied", [f"occurs={count}"]
        if mutant.new == mutant.old:
            return "not applied", ["unchanged=yes"]
        relative = target.relative_to(self.tree.resolve()).as_posix()
        self.baseline(mutant.args, mutant.run)
        label, facts = self.reading(mutant, target, source, relative, mutant.args, mutant.run)
        # A run narrowed by its packages or by its args reads a survivor again over the module,
        # whose clean run is made once, when the first survivor needs it, and must pass.
        if confirm and label == "survived" and (mutant.run != ["./..."] or mutant.args):
            clean_facts = self.module_facts()
            if clean_facts:
                return "no verdict", [*facts, *(f"clean.{fact}" for fact in clean_facts)]
            label, facts = self.reading(mutant, target, source, relative, [], ["./..."])
            facts.append("over=./...")
        return label, facts


def plant_all(root: Path, revision: str, mutants: list[Mutant], options: argparse.Namespace,
              emit: Callable[[str], None],
              tester: Callable[[Path, Path, list[str], list[str], float], Outcome] = go_test,
              git: Git | None = None, notify: Callable[[str], None] = lambda line: None) -> None:
    """Plant every mutant in one worktree of revision, removed at the end whatever happens, emitting
    a line each as its facts are read and passing each notice to notify."""
    git = git if git is not None else Git(safe_directories())
    try:
        commit = git(root, "rev-parse", "--verify", "--quiet", f"{revision}^{{commit}}").strip()
    except PlantError as error:
        raise PlantError(f"{revision!r} names no commit") from error
    if error := fetch_missing_blobs(root, commit):
        raise PlantError(error)
    # Each stop waits for a run's go test, so none cuts short what adds, restores or removes the
    # worktree: a git worktree add killed part way leaves it locked, its checkout still writing.
    with signal_mask(signal.SIG_BLOCK), tempfile.TemporaryDirectory(prefix="plant-") as work:
        tree = Path(work) / "tree"
        cache = Path(options.gocache).resolve() if options.gocache else Path(work) / "gocache"
        try:
            git(root, "worktree", "add", "--detach", "--quiet", str(tree), commit)
            # A test can delete the worktree's .git file, and a restore would then reset and clean
            # whatever repository TMPDIR lies in.
            run = Run(tree, cache, options.timeout, int(options.cache_limit * GIB),
                      int(options.disk_floor * GIB), replace(git, tree=tree), tester,
                      notify=notify, commit=commit)
            for mutant in mutants:
                label, facts = run.plant(mutant, not options.no_confirm)
                emit("\t".join((mutant.name, label, *facts)))
        finally:
            # git refuses to remove a worktree lacking its .git file, as a test can leave one, but
            # not one whose directory is gone, and a second --force removes a locked one. A prune
            # would drop every other worktree whose directory is missing, as on an unmounted disk.
            if tree.exists():
                tree.rename(tree.with_name("removed"))
            subprocess.run(git.command("worktree", "remove", "--force", "--force", str(tree)),
                           cwd=root, capture_output=True, env=git_environment())


def refuse_shared_cache(gocache: str | None) -> None:
    """Refuse a --gocache naming the caller's own go cache, which the run would clean past its
    limit; go env answers with the caller's own settings, as that cache is theirs."""
    if gocache is None:
        return
    done = subprocess.run(["go", "env", "GOCACHE"], capture_output=True, text=True, errors="replace")
    shared = done.stdout.strip()
    if (done.returncode == 0 and os.path.isabs(shared)
            and Path(gocache).resolve() == Path(shared).resolve()):
        raise PlantError(f"--gocache {gocache} is go's own cache, which a run would clean")


def stop(signum: int, frame: object) -> None:
    """End the run as an exception would, so each restore and removal runs, and only once: a second
    exception would cut them short."""
    for each in STOP_SIGNALS:
        signal.signal(each, lambda signum, frame: None)
    raise KeyboardInterrupt if signum == signal.SIGINT else SystemExit(128 + signum)


def within(least: float, most: float, span: str, text: str) -> float:
    """Read a bound an option gives, refusing a value that is no number or lies outside least, the
    bound's one unit, to most, the largest a run holds, which span names in words. So nan stops at
    the parser, as do --disk-floor 1e-300, which counts no byte, a --timeout under a millisecond,
    which ends a run before go test can build anything, and --cache-limit 1e300, whose count of
    bytes overflows a float."""
    try:
        value = float(text)
    except ValueError:
        raise argparse.ArgumentTypeError(f"{text!r} is no number") from None
    if not least <= value <= most:
        raise argparse.ArgumentTypeError(f"{text!r} is no number from {span}")
    return value


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Plant each Go mutant of a list and print its facts.")
    parser.add_argument("mutants", type=Path, help="a JSON list of mutants")
    parser.add_argument("-r", "--revision", default="HEAD", metavar="REV")
    seconds = functools.partial(within, 0.001, MAX_TIMEOUT, "a millisecond to two weeks")
    gibibytes = functools.partial(within, 1 / GIB, MAX_GIB, "a byte to 8 EiB")
    parser.add_argument("--timeout", type=seconds, default=600, metavar="SECONDS")
    parser.add_argument("--gocache", metavar="DIR", help="a GOCACHE kept between runs")
    parser.add_argument("--cache-limit", type=gibibytes, default=10, metavar="GIB")
    parser.add_argument("--disk-floor", type=gibibytes, default=2, metavar="GIB")
    parser.add_argument("--no-confirm", action="store_true", help="read no survivor over ./...")
    options = parser.parse_args(argv)
    for each in STOP_SIGNALS:
        if signal.getsignal(each) is not signal.SIG_IGN:  # nohup's, or a background job's INT
            signal.signal(each, stop)
    try:
        mutants = read_mutants(options.mutants)
        refuse_shared_cache(options.gocache)
        git = Git(safe_directories())
        root = Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())
        plant_all(root, options.revision, mutants, options, lambda line: print(line, flush=True),
                  git=git,
                  notify=lambda line: print(f"plant: {line}", file=sys.stderr, flush=True))
    except (PlantError, OSError) as error:
        print(f"plant: {error}", file=sys.stderr)
        return 2
    except KeyboardInterrupt:
        print("plant: interrupted; the tree is restored and the worktree removed", file=sys.stderr)
        return 128 + signal.SIGINT
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
