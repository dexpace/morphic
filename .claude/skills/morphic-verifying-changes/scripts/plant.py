#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""Plant each Go mutant of a list alone in a throwaway worktree, run its tests, and print its verdict.

Usage: python3.14 .claude/skills/morphic-verifying-changes/scripts/plant.py [-r REV] [--timeout SECONDS]
           [--gocache DIR] [--cache-limit GIB] [--disk-floor GIB] [--no-confirm] MUTANTS

MUTANTS is a JSON file holding a list of mutants, each an object with "path" (a file from the
repository root), "old" (text occurring exactly once in it), "new" (its replacement), and optionally
"name", "run" (the packages to test, default ["./..."]) and "args" (go test flags before the
packages, such as ["-run", "^TestX$"]). REV (default HEAD) is the revision the worktree holds; pass
"$(git stash create)" for uncommitted work, with new files added first.

The run is held to references/plant-worktrees.md and references/mutation.md: one worktree for the
whole list, removed at the end; each package list's clean run first, which must pass and run a test;
before each plant the tree is checked clean, after it the tree holds that one file changed, and the
tree is restored whatever the run does. Each go test runs with -count=1 -vet=off, a GOCACHE of its
own (cleaned past --cache-limit), under --timeout, and stops below --disk-floor of free disk. git
and go run with the caller's configuration and environment set aside, as
.claude/skills/morphic-curating-skills/references/scripts.md asks. A survivor of a run narrower than
./... is run again over ./... unless --no-confirm.

Each mutant prints one tab-separated line, its name, its verdict and the detail:
killed (the tests failing), survived, not applied (how often its old text occurs), did not build,
timed out, or no verdict (why: an exit status a limit gives, no test run, or a failure naming no
test, which a reader judges). Exit 0 when every mutant was read, 2 when the run cannot go on.
"""

import argparse
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path

# Where the toolchain, its modules and their sources live: the go settings a run keeps.
GO_KEPT = ("GOROOT", "GOPATH", "GOMODCACHE", "GOTMPDIR", "GOPROXY", "GOSUMDB", "GONOSUMDB",
           "GOPRIVATE", "GONOPROXY", "GOINSECURE")
# The exit statuses an outer limit gives: timeout's, a KILL's and a TERM's.
LIMIT_STATUSES = (124, 137, 143)
FAILED_TEST = re.compile(rb"^\s*--- FAIL: (\S+)", re.M)
BUILD_FAILED = re.compile(rb"\[(build|setup) failed\]")
PASSED_PACKAGE = re.compile(rb"^ok\s+\S+\s+(?!.*\[no tests to run\])", re.M)
GIB = 1 << 30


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
    status: int | None  # None where the run passed its timeout
    output: bytes


def git_environment() -> dict[str, str]:
    """The caller's environment with every GIT_ variable dropped and the user's and system's
    configuration set aside, so only the repository's own applies."""
    environment = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    return environment


def go_environment(cache: Path) -> dict[str, str]:
    """The caller's environment with every go setting dropped bar where things live, go env -w's
    file and any go.work turned off, and a GOCACHE of the run's own."""
    environment = {k: v for k, v in os.environ.items()
                   if not k.startswith(("GO", "CGO_")) or k in GO_KEPT}
    environment.update(GOENV="off", GOWORK="off", GOCACHE=str(cache))
    return environment


def git(root: Path, *args: str) -> str:
    """Run git in root with the caller's configuration set aside; raise PlantError on failure."""
    done = subprocess.run(["git", "-c", f"core.attributesFile={os.devnull}",
                           "-c", f"core.excludesFile={os.devnull}", *args],
                          cwd=root, capture_output=True, env=git_environment())
    if done.returncode != 0:
        error = done.stderr.decode(errors="replace").strip()
        raise PlantError(f"git {args[0]}: {error or f'exit {done.returncode}'}")
    return done.stdout.decode(errors="replace")


def go_test(tree: Path, cache: Path, args: list[str], packages: list[str], timeout: float) -> Outcome:
    """Run go test in tree, killing its whole process group past timeout."""
    command = ["go", "test", "-count=1", "-vet=off", *args, *packages]
    process = subprocess.Popen(command, cwd=tree, env=go_environment(cache), stdout=subprocess.PIPE,
                               stderr=subprocess.STDOUT, start_new_session=True)
    try:
        output, _ = process.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        output, _ = process.communicate()
        return Outcome(None, output)
    return Outcome(process.returncode, output)


def verdict(outcome: Outcome) -> tuple[str, str]:
    """Read a mutant's verdict from what its run printed, never from its exit status alone."""
    if outcome.status is None:
        return "timed out", ""
    if BUILD_FAILED.search(outcome.output):
        return "did not build", ""
    failed = list(dict.fromkeys(m.decode(errors="replace") for m in FAILED_TEST.findall(outcome.output)))
    if failed:
        return "killed", ", ".join(failed)
    if outcome.status in LIMIT_STATUSES or outcome.status < 0:
        return "no verdict", f"exit {outcome.status}, the status of a limit"
    if outcome.status != 0:
        return "no verdict", f"exit {outcome.status} naming no failing test"
    if not PASSED_PACKAGE.search(outcome.output):
        return "no verdict", "no test ran"
    return "survived", ""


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
        run, args = entry.get("run", ["./..."]), entry.get("args", [])
        if not (isinstance(run, list) and run and all(isinstance(p, str) for p in run)
                and isinstance(args, list) and all(isinstance(a, str) for a in args)):
            raise PlantError(f"{path}: mutant {number}'s run and args are lists of strings")
        mutants.append(Mutant(str(entry.get("name", number)), entry["path"], entry["old"],
                              entry["new"], run, args))
    return mutants


def changed(tree: Path) -> list[str]:
    """Each entry git status gives for the tree, untracked files included."""
    status = git(tree, "status", "--porcelain=v1", "-z", "--untracked-files=all")
    return [entry for entry in status.split("\0") if entry]


@dataclass
class Run:
    """One worktree and cache, the clean runs already made, and the limits each verdict waits on."""
    tree: Path
    cache: Path
    timeout: float
    cache_limit: int
    disk_floor: int
    tester: Callable[[Path, Path, list[str], list[str], float], Outcome] = go_test
    clean_runs: set[tuple[str, ...]] = field(default_factory=set)

    def guard_disk(self) -> None:
        """Clean the cache past its limit, and stop below the disk floor."""
        used = sum(f.stat().st_size for f in self.cache.rglob("*") if f.is_file()) if self.cache.exists() else 0
        if used > self.cache_limit:
            subprocess.run(["go", "clean", "-cache"], cwd=self.tree, env=go_environment(self.cache),
                           capture_output=True)
        if shutil.disk_usage(self.tree).free < self.disk_floor:
            raise PlantError(f"less than {self.disk_floor // GIB} GiB of disk free")

    def test(self, args: list[str], packages: list[str]) -> Outcome:
        self.guard_disk()
        return self.tester(self.tree, self.cache, args, packages, self.timeout)

    def baseline(self, args: list[str], packages: list[str]) -> None:
        """Run packages on the clean tree once: it passes and runs a test, or no verdict holds."""
        key = (*args, "--", *packages)
        if key in self.clean_runs:
            return
        try:
            found = verdict(self.test(args, packages))
        finally:
            self.restore()
        if found[0] != "survived":
            raise PlantError(f"the clean tree's run of {' '.join(packages)}: {found[0]} {found[1]}".strip())
        self.clean_runs.add(key)

    def restore(self) -> None:
        git(self.tree, "reset", "-q", "--hard")
        git(self.tree, "clean", "-qfd")
        if changed(self.tree):
            raise PlantError("the tree is not clean after its restore")

    def plant(self, mutant: Mutant, confirm: bool) -> tuple[str, str]:
        """Plant one mutant, read its verdict, and restore the tree whatever happens."""
        if changed(self.tree):
            raise PlantError(f"the tree is not clean before {mutant.name}")
        target = (self.tree / mutant.path).resolve()
        if not target.is_relative_to(self.tree.resolve()) or not target.is_file():
            return "not applied", f"{mutant.path} is no file in the tree"
        source = target.read_bytes()
        count = source.count(mutant.old.encode())
        if count != 1:
            return "not applied", f"its old text occurs {count} times"
        if mutant.new == mutant.old:
            return "not applied", "its new text is its old"
        relative = target.relative_to(self.tree.resolve()).as_posix()
        widen = confirm and mutant.run != ["./..."]
        self.baseline(mutant.args, mutant.run)
        if widen:
            self.baseline([], ["./..."])
        try:
            target.write_bytes(source.replace(mutant.old.encode(), mutant.new.encode(), 1))
            if [e[3:] for e in changed(self.tree)] != [relative]:
                raise PlantError(f"{mutant.name} changed more than {relative}")
            found = verdict(self.test(mutant.args, mutant.run))
            if widen and found[0] == "survived":
                found = verdict(self.test([], ["./..."]))
                if found[0] == "survived":
                    found = ("survived", "also over ./...")
            return found
        finally:
            self.restore()


def plant_all(root: Path, revision: str, mutants: list[Mutant], options: argparse.Namespace,
              emit: Callable[[str], None],
              tester: Callable[[Path, Path, list[str], list[str], float], Outcome] = go_test) -> None:
    """Plant every mutant in one worktree of revision, removed at the end, emitting a line each as
    its verdict is read."""
    try:
        commit = git(root, "rev-parse", "--verify", "--quiet", f"{revision}^{{commit}}").strip()
    except PlantError as error:
        raise PlantError(f"{revision} names no commit") from error
    with tempfile.TemporaryDirectory(prefix="plant-") as work:
        tree = Path(work) / "tree"
        cache = Path(options.gocache) if options.gocache else Path(work) / "gocache"
        git(root, "worktree", "add", "--detach", "--quiet", str(tree), commit)
        try:
            run = Run(tree, cache, options.timeout, int(options.cache_limit * GIB),
                      int(options.disk_floor * GIB), tester)
            for mutant in mutants:
                name, detail = run.plant(mutant, not options.no_confirm)
                emit("\t".join((mutant.name, name, detail)).rstrip("\t"))
        finally:
            subprocess.run(["git", "worktree", "remove", "--force", str(tree)], cwd=root,
                           capture_output=True, env=git_environment())
            subprocess.run(["git", "worktree", "prune"], cwd=root, capture_output=True,
                           env=git_environment())


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Plant each Go mutant of a list and print its verdict.")
    parser.add_argument("mutants", type=Path, help="a JSON list of mutants")
    parser.add_argument("-r", "--revision", default="HEAD", metavar="REV")
    parser.add_argument("--timeout", type=float, default=600, metavar="SECONDS")
    parser.add_argument("--gocache", metavar="DIR", help="a GOCACHE kept between runs")
    parser.add_argument("--cache-limit", type=float, default=10, metavar="GIB")
    parser.add_argument("--disk-floor", type=float, default=2, metavar="GIB")
    parser.add_argument("--no-confirm", action="store_true", help="read no survivor over ./...")
    options = parser.parse_args(argv)
    try:
        mutants = read_mutants(options.mutants)
        root = Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())
        plant_all(root, options.revision, mutants, options, lambda line: print(line, flush=True))
    except PlantError as error:
        print(f"plant: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
