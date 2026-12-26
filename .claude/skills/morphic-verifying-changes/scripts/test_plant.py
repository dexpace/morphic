"""Tests for plant.py: a mutant of each label planted in a scratch Go module repository."""

import argparse
import contextlib
import io
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unittest
import uuid
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

import plant

ADD = "package p\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n"
COUNT = ("package p\n\nfunc Count(n int) int {\n\ttotal := 0\n"
         "\tfor i := 0; i < n; i++ {\n\t\ttotal++\n\t}\n\treturn total\n}\n")
PTEST = ("package p\n\nimport \"testing\"\n\n"
         "func TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"add\")\n\t}\n}\n\n"
         "func TestCount(t *testing.T) {\n\tif Count(3) != 3 {\n\t\tt.Fatal(\"count\")\n\t}\n}\n")
# Package q tests what package p's Twice gives; p's own tests never call it.
TWICE = "package p\n\nfunc Twice(n int) int { return n * 2 }\n"
QTEST = ("package q\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/p\"\n)\n\n"
         "func TestTwice(t *testing.T) {\n\tif p.Twice(2) != 4 {\n\t\tt.Fatal(\"twice\")\n\t}\n}\n")
# A package whose test binary exits 3 once Code does, its tests passing: a failure naming no test.
NV = "package nv\n\n// Code is the status the test binary adds.\nfunc Code() int { return 0 }\n"
NVTEST = ("package nv\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"
          "func TestMain(m *testing.M) {\n\tos.Exit(m.Run() + Code())\n}\n\n"
          "func TestCode(t *testing.T) {}\n")
# A package whose test fails where a file or a directory an earlier run wrote is left behind.
FRESH = "package fresh\n\n// One is one.\nfunc One() int { return 1 }\n"
FRESHTEST = ("package fresh\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"
             "func TestFresh(t *testing.T) {\n"
             "\tfor _, name := range []string{\"out.txt\", \"made\"} {\n"
             "\t\tif _, err := os.Stat(name); err == nil {\n\t\t\tt.Fatal(name + \" left behind\")\n"
             "\t\t}\n\t}\n"
             "\tif err := os.WriteFile(\"out.txt\", nil, 0o644); err != nil {\n\t\tt.Fatal(err)\n\t}\n"
             "\tif err := os.MkdirAll(\"made\", 0o755); err != nil {\n\t\tt.Fatal(err)\n\t}\n"
             "\tif err := os.WriteFile(\"made/out.txt\", nil, 0o644); err != nil {\n\t\tt.Fatal(err)\n\t}\n"
             "\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n")
# A test failing where go's work directory, GOTMPDIR, lies inside the module it tests: a work
# directory the worktree holds reads as files the tree gained, as the repository's own archtest
# finds.
WORKTEST = ("package w\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"strings\"\n"
            "\t\"testing\"\n)\n\n"
            "func TestWorkIsOutsideTheModule(t *testing.T) {\n"
            "\troot, err := filepath.Abs(\"..\")\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n"
            "\twork := os.Getenv(\"GOTMPDIR\")\n"
            "\tif rel, err := filepath.Rel(root, work); work == \"\" || err == nil && "
            "!strings.HasPrefix(rel, \"..\") {\n"
            "\t\tt.Fatal(\"GOTMPDIR \" + work + \" is inside \" + root)\n\t}\n}\n")
# A file whose text holds "0, 0" twice, the two overlapping.
ZERO = "package p\n\nvar zeros = []int{0, 0, 0}\n"
IDENTITY = ["-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "safe.directory=*",
            "-c", "commit.gpgsign=false", "-c", f"core.hooksPath={os.devnull}"]
# A test failing where its environment places a repository for git.
TOLDTEST = """package p

import (
	"os"
	"testing"
)

func TestTold(t *testing.T) {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if place, ok := os.LookupEnv(name); ok {
			t.Errorf("%s=%s", name, place)
		}
	}
}
"""


def setUpModule() -> None:
    """Let through each stop the caller ignores, as nohup does a HUP and a shell a background job's
    INT: plant.py keeps an ignored stop ignored, and the tests below send it each."""
    for signum in plant.STOP_SIGNALS:
        if signal.getsignal(signum) is signal.SIG_IGN:
            signal.signal(signum, signal.SIG_DFL)
            unittest.addModuleCleanup(signal.signal, signum, signal.SIG_IGN)


def end(runner: subprocess.Popen) -> None:
    """Stop a runner a failing test left at work, so that it ends its go test and removes its
    worktree; one that ended already is left alone."""
    runner.terminate()
    try:
        runner.wait(30)
    except subprocess.TimeoutExpired:
        runner.kill()
        runner.wait()


def git(root: Path, *args: str) -> str:
    return subprocess.run(["git", *IDENTITY, *args], cwd=root, check=True, capture_output=True,
                          text=True).stdout


def repository(root: Path, files: dict[str, str]) -> Path:
    """A committed Go module holding files."""
    root.mkdir(parents=True, exist_ok=True)
    git(root, "init", "-q")
    (root / "go.mod").write_text("module example.com/m\n\ngo 1.27\n")
    for name, text in files.items():
        (root / name).parent.mkdir(parents=True, exist_ok=True)
        (root / name).write_text(text)
    git(root, "add", "-A")
    git(root, "commit", "-qm", "base")
    return root


def script(path: Path, *lines: str) -> Path:
    """An executable shell script holding lines."""
    path.parent.mkdir(exist_ok=True)
    path.write_text("\n".join(("#!/bin/sh", *lines, "")))
    path.chmod(0o755)
    return path


def options(**given) -> argparse.Namespace:
    values = dict(gocache=None, timeout=60.0, cache_limit=50.0, disk_floor=0.0, no_confirm=False)
    values.update(given)
    return argparse.Namespace(**values)


FILES = {"p/add.go": ADD, "p/count.go": COUNT, "p/twice.go": TWICE, "p/zero.go": ZERO,
         "p/p_test.go": PTEST,
         "q/q_test.go": QTEST, "nv/nv.go": NV, "nv/nv_test.go": NVTEST,
         "fresh/fresh.go": FRESH, "fresh/fresh_test.go": FRESHTEST}


@contextlib.contextmanager
def handlers_kept():
    """Put the handlers of the signals that stop a run back once the body ends."""
    kept = {each: signal.getsignal(each) for each in plant.STOP_SIGNALS}
    try:
        yield
    finally:
        for each, handler in kept.items():
            signal.signal(each, handler)


def listed(text: str) -> bool:
    """Whether a live process holds text in its arguments: a killed one this container's init has
    not yet reaped lingers as a zombie, which has ended."""
    table = subprocess.run(["ps", "-eo", "stat=,args="], capture_output=True, text=True).stdout
    return any(text in line and not line.lstrip().startswith("Z") for line in table.splitlines())


def ended(text: str) -> bool:
    """Whether each live process holding text in its arguments ends within a few seconds."""
    deadline = time.monotonic() + 5
    while listed(text) and time.monotonic() < deadline:
        time.sleep(0.05)
    return not listed(text)


class RepositoryTest(unittest.TestCase):
    """A repository of FILES per test."""

    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.root = repository(Path(self.work.name) / "repo", FILES)
        plant.safe_directories.cache_clear()
        self.addCleanup(plant.safe_directories.cache_clear)

    def assert_left_clean(self):
        self.assertEqual(git(self.root, "status", "--porcelain", "--untracked-files=all"), "")
        self.assertEqual(git(self.root, "worktree", "list", "--porcelain").count("worktree "), 1)


class Fixture(RepositoryTest):
    """A repository of FILES per test, and one go cache the class warms and shares."""

    @classmethod
    def setUpClass(cls):
        cls.dir = tempfile.TemporaryDirectory()
        cls.cache = Path(cls.dir.name) / "gocache"
        cls.cache.mkdir()
        # Warm the shared cache once, so a run's timeout bounds the test and not a cold build.
        warm = repository(Path(cls.dir.name) / "warm", FILES)
        subprocess.run(["go", "test", "-count=1", "./..."], cwd=warm, check=True, capture_output=True,
                       env=plant.go_cache_environment(cls.cache))

    @classmethod
    def tearDownClass(cls):
        cls.dir.cleanup()

    def plant(self, entries, **given) -> list[str]:
        lines = []
        mutants = [plant.Mutant(str(e.get("name")), e["path"], e["old"], e["new"],
                                e.get("run", ["./..."]), e.get("args", [])) for e in entries]
        plant.plant_all(self.root, "HEAD", mutants, options(gocache=str(self.cache), **given),
                        lines.append)
        return lines


class PlantTest(Fixture):
    def test_each_label_is_read_and_the_tree_restored_after_each(self):
        lines = self.plant([
            dict(name="timeout", path="p/count.go", old="i++", new="i += 0"),
            dict(name="killed", path="p/add.go", old="a + b", new="a - b"),
            dict(name="control", path="p/add.go", old="// Add adds.", new="// Add sums."),
            dict(name="build", path="p/add.go", old="return a + b", new="return a +"),
            dict(name="status", path="nv/nv.go", old="return 0", new="return 3"),
            dict(name="twice", path="p/count.go", old="total", new="sum"),
            dict(name="absent", path="p/add.go", old="a * b", new="a"),
            dict(name="overlap", path="p/zero.go", old="0, 0", new="1, 0"),
            dict(name="outside", path=str(self.root / "p/add.go"), old="a + b", new="a - b"),
            dict(name="same", path="p/add.go", old="a + b", new="a + b"),
            dict(name="spelt", path="p/./add.go", old="a + b", new="a * b"),
        ], timeout=20.0)
        self.assertEqual(lines, [
            "timeout\ttimed out\texit=timeout",
            "killed\tkilled\texit=1\tpassed=3\tfailed=TestAdd",
            "control\tsurvived\texit=0\tpassed=4",
            "build\tdid not build\texit=1\tpassed=2\tmarker=[build failed]",
            "status\tno verdict\texit=1\tpassed=3",
            "twice\tnot applied\toccurs=3",
            "absent\tnot applied\toccurs=0",
            "overlap\tnot applied\toccurs=2",
            f"outside\tnot applied\tmissing={self.root / 'p/add.go'}",
            "same\tnot applied\tunchanged=yes",
            "spelt\tkilled\texit=1\tpassed=3\tfailed=TestAdd",
        ])
        self.assert_left_clean()

    def test_a_survivor_of_a_narrower_run_is_read_again_over_the_module(self):
        mutant = dict(name="twice", path="p/twice.go", old="n * 2", new="n * 3", run=["./p"])
        self.assertEqual(self.plant([mutant]),
                         ["twice\tkilled\texit=1\tpassed=3\tfailed=TestTwice\tover=./..."])
        self.assertEqual(self.plant([mutant], no_confirm=True), ["twice\tsurvived\texit=0\tpassed=1"])
        self.assert_left_clean()

    def test_a_survivor_of_a_run_narrowed_by_args_is_read_again_without_them(self):
        mutant = dict(name="twice", path="p/twice.go", old="n * 2", new="n * 3",
                      args=["-run", "^TestAdd$"])
        self.assertEqual(self.plant([mutant]),
                         ["twice\tkilled\texit=1\tpassed=3\tfailed=TestTwice\tover=./..."])
        self.assert_left_clean()

    def test_a_survivor_is_read_again_in_a_tree_its_narrowed_run_left_no_file_in(self):
        mutant = dict(name="fresh", path="fresh/fresh.go", old="// One is one.",
                      new="// One is one!", run=["./fresh"])
        self.assertEqual(self.plant([mutant]), ["fresh\tsurvived\texit=0\tpassed=4\tover=./..."])
        self.assertEqual(self.plant([mutant], no_confirm=True),
                         ["fresh\tsurvived\texit=0\tpassed=1"])
        self.assert_left_clean()

    def test_the_modules_clean_run_is_made_only_when_a_survivor_needs_it(self):
        # Package nv fails naming no test, so ./...'s clean run gives no verdict and ./p's passes.
        (self.root / "nv/nv.go").write_text(NV.replace("return 0", "return 3"))
        git(self.root, "commit", "-qam", "no verdict")
        runs = []

        def tester(tree, cache, args, packages, timeout):
            runs.append(packages)
            return plant.go_test(tree, cache, args, packages, timeout)

        def planted(mutant: plant.Mutant) -> list[str]:
            lines = []
            plant.plant_all(self.root, "HEAD", [mutant], options(gocache=str(self.cache)),
                            lines.append, tester)
            return lines

        self.assertEqual(planted(plant.Mutant("killed", "p/add.go", "a + b", "a - b", ["./p"])),
                         ["killed\tkilled\texit=1\tpassed=0\tfailed=TestAdd"])
        self.assertEqual(runs, [["./p"], ["./p"]])
        with self.assertRaisesRegex(plant.PlantError, r"clean tree's run of \./nv: no verdict.*; a "
                                    r"mutant's run and args must pass there and run a test$"):
            planted(plant.Mutant("nv", "nv/nv.go", "// Code", "// The code", ["./nv"]))
        # The args the clean run took are named with its packages, as they decide what it reads.
        with self.assertRaisesRegex(plant.PlantError,
                                    r"clean tree's run of -run \^TestNone\$ \./p: no verdict"):
            planted(plant.Mutant("none", "p/add.go", "a + b", "a - b", ["./p"], ["-run", "^TestNone$"]))
        self.assert_left_clean()

    def test_a_clean_run_past_its_timeout_names_the_timeout(self):
        def tester(tree, cache, args, packages, timeout):
            return plant.Outcome(None, b"")

        with self.assertRaisesRegex(plant.PlantError, r"clean tree's run of \./p: timed out "
                                    r"exit=timeout; a --timeout above 60 seconds gives it longer$"):
            plant.plant_all(self.root, "HEAD",
                            [plant.Mutant("t", "p/add.go", "a + b", "a - b", ["./p"], [])],
                            options(gocache=str(self.cache)), lambda line: None, tester)
        self.assert_left_clean()

    def test_a_timed_out_run_leaves_nothing_in_tmpdir(self):
        # A killed go test leaves its work directory behind; plant's is beside the worktree, so the
        # run's own temporary directory takes it, and TMPDIR holds nothing once the run ends.
        listing = Path(self.work.name) / "mutants.json"
        listing.write_text(json.dumps([dict(name="loop", path="p/count.go", old="i++", new="i += 0",
                                            run=["./p"])]))
        temporary = Path(self.work.name) / "tmp"
        temporary.mkdir()
        done = subprocess.run(
            [sys.executable, str(Path(plant.__file__)), "--no-confirm", "--timeout", "30",
             "--gocache", str(self.cache), str(listing)], cwd=self.root, capture_output=True,
            text=True, env=dict(os.environ, TMPDIR=str(temporary)), timeout=300)
        self.assertEqual((done.returncode, done.stdout), (0, "loop\ttimed out\texit=timeout\n"),
                         done.stderr)
        self.assertEqual(list(temporary.iterdir()), [])
        self.assert_left_clean()

    def test_a_clean_run_is_made_once_for_each_set_of_args_on_the_same_packages(self):
        # Args can change what a clean run reads, as -short skipping a failing test does, so two
        # mutants of ./p under different args each take a clean run of their own.
        runs = []

        def tester(tree, cache, args, packages, timeout):
            runs.append((tuple(args), tuple(packages)))
            return plant.go_test(tree, cache, args, packages, timeout)

        lines = []
        plant.plant_all(self.root, "HEAD", [
            plant.Mutant("short", "p/add.go", "a + b", "a - b", ["./p"], ["-short"]),
            plant.Mutant("plain", "p/add.go", "a + b", "a * b", ["./p"])],
            options(gocache=str(self.cache)), lines.append, tester)
        self.assertEqual([line.split("\t")[1] for line in lines], ["killed", "killed"])
        self.assertEqual(runs, [(("-short",), ("./p",)), (("-short",), ("./p",)),
                                ((), ("./p",)), ((), ("./p",))])
        self.assert_left_clean()

    def unconfirmed(self, tester) -> tuple[list[str], list[str]]:
        """Two survivors of ./p and a mutant it kills, planted with tester, and the lines and notices
        the run gave."""
        lines, notices = [], []
        plant.plant_all(self.root, "HEAD", [
            plant.Mutant("a", "p/add.go", "// Add adds.", "// Add.", ["./p"]),
            plant.Mutant("b", "p/add.go", "// Add adds.", "// Sum.", ["./p"]),
            plant.Mutant("c", "p/add.go", "a + b", "a - b", ["./p"])],
            options(gocache=str(self.cache), timeout=30.0), lines.append, tester,
            notify=notices.append)
        self.assert_left_clean()
        return lines, notices

    def test_a_modules_clean_run_that_fails_leaves_each_survivor_no_verdict(self):
        # Package nv fails naming no test, so ./...'s clean run gives no verdict and ./p's passes.
        (self.root / "nv/nv.go").write_text(NV.replace("return 0", "return 3"))
        git(self.root, "commit", "-qam", "no verdict")
        runs = []

        def tester(tree, cache, args, packages, timeout):
            runs.append(packages)
            return plant.go_test(tree, cache, args, packages, timeout)

        lines, notices = self.unconfirmed(tester)
        self.assertEqual(lines, [
            "a\tno verdict\texit=0\tpassed=1\tclean.exit=1\tclean.passed=3",
            "b\tno verdict\texit=0\tpassed=1\tclean.exit=1\tclean.passed=3",
            "c\tkilled\texit=1\tpassed=0\tfailed=TestAdd"])
        # Each clean run is made once: ./p's before the first plant, ./...'s for the first survivor.
        self.assertEqual(runs, [["./p"], ["./p"], ["./..."], ["./p"], ["./p"]])
        self.assertEqual(len(notices), 1, notices)
        self.assertRegex(notices[0], r"^the clean tree's run of \./\.\.\.: no verdict exit=1 passed=3, "
                                     r".*--no-confirm.*--timeout above 30 seconds")

    def test_a_modules_clean_run_that_times_out_leaves_each_survivor_no_verdict(self):
        def tester(tree, cache, args, packages, timeout):
            if packages == ["./..."]:
                return plant.Outcome(None, b"")
            return plant.go_test(tree, cache, args, packages, timeout)

        lines, notices = self.unconfirmed(tester)
        self.assertEqual(lines, [
            "a\tno verdict\texit=0\tpassed=1\tclean.exit=timeout",
            "b\tno verdict\texit=0\tpassed=1\tclean.exit=timeout",
            "c\tkilled\texit=1\tpassed=0\tfailed=TestAdd"])
        self.assertEqual(len(notices), 1, notices)
        self.assertRegex(notices[0], r"^the clean tree's run of \./\.\.\.: timed out exit=timeout, "
                                     r".*--no-confirm.*--timeout above 30 seconds")

    def test_a_file_a_run_writes_is_cleaned_before_the_next_plant(self):
        # git ignores one of the files TestFresh leaves behind, and lists the other.
        (self.root / ".gitignore").write_text("fresh/out.txt\n")
        git(self.root, "add", "-A")
        git(self.root, "commit", "-qm", "ignored")
        lines = self.plant([
            dict(name="a", path="fresh/fresh.go", old="return 1", new="return 2", run=["./fresh"]),
            dict(name="b", path="fresh/fresh.go", old="// One is one.", new="// One.", run=["./fresh"]),
            dict(name="c", path="fresh/fresh.go", old="// One is one.", new="// 1.", run=["./fresh"])],
            no_confirm=True)
        self.assertEqual(lines, ["a\tkilled\texit=1\tpassed=0\tfailed=TestFresh",
                                 "b\tsurvived\texit=0\tpassed=1", "c\tsurvived\texit=0\tpassed=1"])
        self.assert_left_clean()

    def test_a_restore_follows_an_exception_and_the_worktree_goes(self):
        calls = []

        def tester(tree, cache, args, packages, timeout):
            calls.append(tree)
            if len(calls) == 2:
                raise RuntimeError("the runner broke")
            return plant.go_test(tree, cache, args, packages, timeout)

        mutants = [plant.Mutant("a", "p/add.go", "a + b", "a - b")]
        with self.assertRaises(RuntimeError):
            plant.plant_all(self.root, "HEAD", mutants, options(gocache=str(self.cache)),
                            lambda line: None, tester)
        self.assertFalse(calls[0].exists())
        self.assert_left_clean()

    def test_a_restore_that_fails_stops_the_run(self):
        mutants = [plant.Mutant("a", "p/add.go", "a + b", "a - b")]
        with mock.patch.object(plant.Run, "restore", side_effect=plant.PlantError("restore")):
            with self.assertRaises(plant.PlantError):
                plant.plant_all(self.root, "HEAD", mutants, options(gocache=str(self.cache)),
                                lambda line: None)
        self.assert_left_clean()

    def test_a_clean_tree_failing_its_run_stops_before_any_reading(self):
        (self.root / "p/add.go").write_text(ADD.replace("a + b", "a - b"))
        git(self.root, "commit", "-qam", "broken")
        lines = []
        with self.assertRaisesRegex(plant.PlantError, "clean tree"):
            plant.plant_all(self.root, "HEAD", [plant.Mutant("a", "p/add.go", "// Add", "// Sum")],
                            options(gocache=str(self.cache)), lines.append)
        self.assertEqual(lines, [])
        self.assert_left_clean()

    def test_a_tree_its_own_checkout_hook_dirties_stops_before_any_plant(self):
        # The repository's own configuration stays in force, its hooks among them. A file git
        # ignores counts too: the clean run would read it, and its restore take it from every plant.
        (self.root / ".gitignore").write_text("ignored.txt\n")
        git(self.root, "add", "-A")
        git(self.root, "commit", "-qm", "ignored")
        hooks = Path(self.work.name) / "hooks"
        hooks.mkdir()
        git(self.root, "config", "core.hooksPath", str(hooks))
        for name in ("hooked.txt", "ignored.txt"):
            script(hooks / "post-checkout", f"touch {name}")
            with self.subTest(name=name), \
                    self.assertRaisesRegex(plant.PlantError, "not clean before a"):
                self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b")])
        self.assert_left_clean()

    def test_a_restore_removes_a_repository_a_test_made(self):
        # git clean leaves a directory holding a repository of its own unless told twice.
        made = self.root / "made"
        made.mkdir()
        git(made, "init", "-q")
        plant.Run(self.root, self.cache, 60.0, 1 << 40, 0).restore()
        self.assertFalse(made.exists())

    def test_the_run_goes_on_at_the_disk_floor_and_stops_below_it(self):
        floor = 5 * plant.GIB
        run = plant.Run(self.root, self.cache, 60.0, 1 << 40, floor)
        with mock.patch.object(plant.shutil, "disk_usage", return_value=mock.Mock(free=floor)):
            run.guard_disk()
        with mock.patch.object(plant.shutil, "disk_usage", return_value=mock.Mock(free=floor - 1)):
            with self.assertRaisesRegex(plant.PlantError, "disk free"):
                run.guard_disk()

    def test_the_disk_floor_holds_the_tree_and_the_cache_each_on_its_own_disk(self):
        run = plant.Run(self.root, Path(self.work.name) / "disk" / "cache", 60.0, 1 << 40, plant.GIB)
        for full in (run.tree, run.cache):
            def usage(path):
                return mock.Mock(free=0 if path == full else plant.GIB)

            with self.subTest(full=full), mock.patch.object(plant.shutil, "disk_usage", usage), \
                    self.assertRaisesRegex(plant.PlantError, "disk free"):
                run.guard_disk()

    def test_the_disk_floor_is_named_as_given(self):
        # The floor is held in bytes; its message names the GiB it was given, not a whole part.
        run = plant.Run(self.root, self.cache, 60.0, 1 << 40, int(9.67 * plant.GIB))
        with mock.patch.object(plant.shutil, "disk_usage", return_value=mock.Mock(free=0)):
            with self.assertRaisesRegex(plant.PlantError, r"^less than 9\.67 GiB of disk free$"):
                run.guard_disk()

    def test_the_run_stops_below_the_disk_floor(self):
        with self.assertRaisesRegex(plant.PlantError, "disk free"):
            self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b")],
                       disk_floor=float(1 << 40))
        self.assert_left_clean()

    def test_the_cache_is_cleaned_past_its_limit_and_kept_under_it(self):
        cache = Path(self.work.name) / "own-cache"
        subprocess.run(["go", "test", "-count=1", "./p"], cwd=self.root, check=True, capture_output=True,
                       env=plant.go_cache_environment(cache))

        def size() -> int:
            return sum(f.stat().st_size for f in cache.rglob("*") if f.is_file())

        filled = size()
        plant.Run(self.root, cache, 60.0, filled * 2, 0).guard_disk()
        self.assertEqual(size(), filled)
        plant.Run(self.root, cache, 60.0, filled, 0).guard_disk()  # at its limit, not past it
        self.assertEqual(size(), filled)
        plant.Run(self.root, cache, 60.0, filled // 2, 0).guard_disk()
        self.assertLess(size(), filled // 2)

    def test_the_callers_git_and_go_settings_are_set_aside(self):
        hostile = {"GIT_DIR": "/nowhere", "GIT_WORK_TREE": "/nowhere",
                   "GOFLAGS": "-toolexec=/bin/false", "GOOS": "plan9"}
        with mock.patch.dict(os.environ, hostile):
            lines = self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b")])
        self.assertEqual(lines, ["a\tkilled\texit=1\tpassed=3\tfailed=TestAdd"])
        self.assert_left_clean()

    def test_a_planted_test_is_told_of_no_repository_of_the_callers(self):
        made = repository(Path(self.work.name) / "told" / "tree", {"p/told_test.go": TOLDTEST})
        with mock.patch.dict(os.environ, {"GIT_DIR": "/nowhere", "GIT_WORK_TREE": "/nowhere",
                                          "GIT_INDEX_FILE": "/nowhere"}):
            outcome = plant.go_test(made, self.cache, [], ["./p"], 120.0)
        self.assertEqual(outcome.status, 0, outcome.output)

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0, "chown needs root")
    def test_a_repository_the_callers_safe_directory_admits_is_read(self):
        for directory, names, files in os.walk(self.root):
            for name in [directory, *(os.path.join(directory, f) for f in names + files)]:
                os.chown(name, 65534, 65534, follow_symlinks=False)
        settings = Path(self.work.name) / "global"
        settings.write_text(f"[safe]\n\tdirectory = {self.root}\n")
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(settings)}):
            lines = self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b",
                                     run=["./p"])], no_confirm=True)
        self.assertEqual(lines, ["a\tkilled\texit=1\tpassed=0\tfailed=TestAdd"])
        self.assert_left_clean()

    def test_main_reads_a_list_and_exits_2_when_it_cannot_run(self):
        listing = Path(self.work.name) / "mutants.json"
        listing.write_text(json.dumps([dict(name="a", path="p/add.go", old="a + b", new="a - b")]))
        out, err = io.StringIO(), io.StringIO()
        cwd = os.getcwd()
        os.chdir(self.root)
        try:
            with redirect_stdout(out), redirect_stderr(err), handlers_kept():
                ran = plant.main(["--gocache", str(self.cache), str(listing)])
                refused = plant.main(["-r", "nosuchrev", str(listing)])
                unnamed = plant.main(["-r", "", str(listing)])
                listing.write_text("[{\"path\": 1}]")
                malformed = plant.main([str(listing)])
        finally:
            os.chdir(cwd)
        self.assertEqual((ran, refused, unnamed, malformed), (0, 2, 2, 2))
        self.assertEqual(out.getvalue(), "a\tkilled\texit=1\tpassed=3\tfailed=TestAdd\n")
        self.assertIn("'nosuchrev' names no commit", err.getvalue())
        self.assertIn("plant: '' names no commit", err.getvalue())
        self.assertIn("needs string path, old and new", err.getvalue())
        self.assert_left_clean()

    def test_main_refuses_a_bound_that_bounds_nothing(self):
        # Each bound runs from one unit, a millisecond or a byte, to the most a run holds, two
        # weeks or 8 EiB: nan, inf, 0, a negative, no number, a value under the unit and one over
        # the most stop at the parser with exit 2 and a message naming the option, never a
        # traceback or a run.
        units = {"--timeout": ("0.0009", "1209600.001"),
                 "--cache-limit": ("9.3e-10", "8589934592.00001"),
                 "--disk-floor": ("9.3e-10", "8589934592.00001")}
        for option, (under, over) in units.items():
            for value in ("nan", "inf", "0", "-5", "x", "1e-300", under, over, "1e300"):
                with self.subTest(option=option, value=value):
                    err = io.StringIO()
                    with redirect_stderr(err), self.assertRaises(SystemExit) as stopped:
                        plant.main([option, value, "mutants.json"])
                    self.assertEqual(stopped.exception.code, 2)
                    self.assertIn(f"argument {option}: {value!r} is no", err.getvalue())
                    self.assertNotIn("Traceback", err.getvalue())

    def test_main_takes_a_bound_from_one_unit_to_the_most(self):
        # A millisecond and two weeks, and a GiB bound of one byte or 8 EiB, pass the parser: the
        # run goes on to the list, which it refuses.
        byte = repr(1 / plant.GIB)
        bounds = [("--timeout", "0.001"), ("--timeout", "1209600"), ("--cache-limit", byte),
                  ("--cache-limit", "8589934592"), ("--disk-floor", byte),
                  ("--disk-floor", "8589934592")]
        for option, value in bounds:
            with self.subTest(option=option, value=value):
                code, _, err = self.main(option, value, entries=[{"path": 1}])
                self.assertEqual(code, 2)
                self.assertIn("needs string path, old and new", err)
                self.assertNotIn("argument", err)

    def test_main_stops_at_a_mutant_the_files_attributes_undo(self):
        # git reads the file through the repository's filter, which turns the mutant back, so it
        # lists no change and a restore leaves the mutant: the run stops before reading it.
        (self.root / ".git" / "info" / "attributes").write_text("p/add.go filter=plus\n")
        git(self.root, "config", "filter.plus.clean", "tr - +")
        code, out, err = self.main("--gocache", str(self.cache), entries=[
            dict(name="a", path="p/add.go", old="a + b", new="a * b", run=["./p"]),
            dict(name="b", path="p/add.go", old="a + b", new="a - b", run=["./p"])])
        self.assertEqual(code, 2)
        self.assertEqual(out, "a\tkilled\texit=1\tpassed=0\tfailed=TestAdd\n")
        self.assertEqual(err, "plant: git lists no change b made to p/add.go, as where the file's "
                              "attributes undo it, which a restore leaves changed\n")
        self.assert_left_clean()

    def main(self, *args: str, environment=None, entries=None) -> tuple[int, str, str]:
        """plant.main run in the repository on a list of mutants, by default one, and what it
        printed."""
        listing = Path(self.work.name) / "mutants.json"
        listing.write_text(json.dumps(
            entries or [dict(name="a", path="p/add.go", old="a + b", new="a - b")]))
        out, err = io.StringIO(), io.StringIO()
        cwd = os.getcwd()
        os.chdir(self.root)
        try:
            with redirect_stdout(out), redirect_stderr(err), handlers_kept(), \
                    mock.patch.dict(os.environ, environment or {}):
                code = plant.main([*args, str(listing)])
        finally:
            os.chdir(cwd)
        return code, out.getvalue(), err.getvalue()

    def test_main_exits_2_where_go_cannot_be_run(self):
        bare = Path(self.work.name) / "bin"
        bare.mkdir()
        (bare / "git").symlink_to(shutil.which("git"))
        code, out, err = self.main(environment={"PATH": str(bare)})
        self.assertEqual((code, out), (2, ""))
        self.assertIn("'go'", err)
        self.assert_left_clean()

    def test_main_refuses_a_cache_that_is_gos_own(self):
        code, out, err = self.main("--gocache", str(self.cache),
                                   environment={"GOCACHE": str(self.cache)})
        self.assertEqual((code, out), (2, ""))
        self.assertIn("is go's own cache", err)
        self.assert_left_clean()

    def test_main_notes_on_stderr_a_modules_clean_run_that_fails(self):
        (self.root / "nv/nv.go").write_text(NV.replace("return 0", "return 3"))
        git(self.root, "commit", "-qam", "no verdict")
        code, out, err = self.main("--gocache", str(self.cache), entries=[
            dict(name="a", path="p/add.go", old="// Add adds.", new="// Add.", run=["./p"])])
        self.assertEqual((code, out), (0, "a\tno verdict\texit=0\tpassed=1\tclean.exit=1\tclean.passed=3\n"))
        self.assertRegex(err, r"^plant: the clean tree's run of \./\.\.\.: no verdict .*--no-confirm")
        self.assert_left_clean()

    def test_main_reads_a_relative_cache_from_where_it_starts(self):
        code, out, err = self.main("--gocache", os.path.relpath(self.cache, self.root))
        self.assertEqual((code, out, err), (0, "a\tkilled\texit=1\tpassed=3\tfailed=TestAdd\n", ""))
        self.assert_left_clean()


# A test that sleeps while One is mutated, so a signal meets the mutant's run.
SLOW = "package {name}\n\n// One is one.\nfunc One() int {{ return 1 }}\n"
SLOWTEST = ("package {name}\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\n"
            "func TestSlow(t *testing.T) {{\n\tif One() != 1 {{\n\t\ttime.Sleep(120 * time.Second)\n"
            "\t}}\n}}\n")


# A test naming the bound go puts on its binary.
LIMITTEST = ("package limit\n\nimport (\n\t\"flag\"\n\t\"testing\"\n)\n\n"
             "func TestLimit(t *testing.T) {\n"
             "\tt.Fatal(\"bounded at\", flag.Lookup(\"test.timeout\").Value)\n}\n")


class GoTest(Fixture):
    """What go_test hands go: a work directory outside the tree a run plants in, and a bound of go's
    own on a test binary past the run's."""

    def test_go_bounds_a_test_binary_past_the_runs_timeout_unless_args_do(self):
        # go's own limit, 10 minutes, would end a run whose --timeout is longer, naming no test, and
        # none at all would leave go waiting on whatever holds a test's output open.
        tree = repository(Path(self.work.name) / "limit", {"limit/limit_test.go": LIMITTEST})
        for args, timeout, bound in (([], 60.0, b"2m0s"), ([], plant.MAX_TIMEOUT, b"336h1m0s"),
                                     (["-timeout", "30s"], 60.0, b"30s")):
            with self.subTest(args=args, timeout=timeout):
                outcome = plant.go_test(tree, self.cache, args, ["./..."], timeout)
                self.assertIn(b"bounded at " + bound + b"\n", outcome.output)

    def test_go_test_puts_its_work_directory_outside_the_tree(self):
        tree = repository(Path(self.work.name) / "w", {"w/w_test.go": WORKTEST})
        outcome = plant.go_test(tree, self.cache, [], ["./..."], 60.0)
        self.assertEqual(outcome.status, 0, outcome.output.decode(errors="replace"))
        self.assertFalse((tree.parent / "gotmp").exists())


class SignalTest(Fixture):
    """A TERM, HUP or INT to the runner restores the tree, removes the worktree and kills the run."""

    def signalled(self, signum: int, prefix: str) -> int:
        name = f"{prefix}{uuid.uuid4().hex[:12]}"
        (self.root / name).mkdir()
        (self.root / name / f"{name}.go").write_text(SLOW.format(name=name))
        (self.root / name / f"{name}_test.go").write_text(SLOWTEST.format(name=name))
        git(self.root, "add", "-A")
        git(self.root, "commit", "-qm", name)
        listing = Path(self.work.name) / "mutants.json"
        listing.write_text(json.dumps([dict(name="slow", path=f"{name}/{name}.go", old="return 1",
                                            new="return 2", run=[f"./{name}"])]))
        temporary = Path(self.work.name) / "tmp"
        temporary.mkdir()
        runner = subprocess.Popen(
            [sys.executable, str(Path(plant.__file__)), "--no-confirm", "--gocache", str(self.cache),
             str(listing)], cwd=self.root, env=dict(os.environ, TMPDIR=str(temporary)),
            stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(end, runner)
        planted = re.compile(r"return 2")
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            trees = list(temporary.glob(f"plant-*/tree/{name}/{name}.go"))
            if trees and planted.search(trees[0].read_text()) and listed(f"{name}.test"):
                break
            time.sleep(0.2)
        else:
            runner.kill()
            self.fail("the mutant's run never started")
        runner.send_signal(signum)
        runner.communicate(timeout=60)
        time.sleep(0.5)
        self.assertFalse(listed(f"{name}.test"), "the run's test binary outlived the runner")
        self.assertEqual(list(temporary.iterdir()), [])
        self.assert_left_clean()
        return runner.returncode

    def test_a_term_ends_the_run_with_its_status_and_leaves_no_plant(self):
        self.assertEqual(self.signalled(signal.SIGTERM, "slowterm"), 128 + signal.SIGTERM)

    def test_a_hup_ends_the_run_with_its_status_and_leaves_no_plant(self):
        self.assertEqual(self.signalled(signal.SIGHUP, "slowhup"), 128 + signal.SIGHUP)

    def test_an_int_ends_the_run_and_leaves_no_plant(self):
        self.assertEqual(self.signalled(signal.SIGINT, "slowint"), 128 + signal.SIGINT)


def held(process: subprocess.Popen, signum: int) -> bool:
    """Whether process blocks signum and holds it pending, waiting until it does or has ended."""
    deadline = time.monotonic() + 30
    while process.poll() is None and time.monotonic() < deadline:
        status = Path(f"/proc/{process.pid}/status").read_text()
        blocked, pending = (int(re.search(rf"^{field}:\s*(\w+)", status, re.M)[1], 16)
                            for field in ("SigBlk", "ShdPnd"))
        if blocked & pending & 1 << signum - 1:
            return True
        time.sleep(0.01)
    return False


@unittest.skipUnless(Path("/proc/self/status").exists(), "reads processes from /proc")
class StopTest(RepositoryTest):
    """A stop landing where none may cut in: git and go are scripts that report where a run is and
    wait there to be released, so each window is held open and no build is made."""

    def setUp(self):
        super().setUp()
        self.folder = Path(self.work.name)
        self.bin, self.temporary = self.folder / "bin", self.folder / "tmp"
        self.temporary.mkdir()
        self.listing = self.folder / "mutants.json"
        self.listing.write_text(json.dumps([dict(name="a", path="p/add.go", old="a + b", new="a - b",
                                                 run=["./p"])]))
        self.go(self.window("go"))

    def window(self, name: str) -> str:
        """Shell that reports a script reached name and waits until name is released, or the test's
        folder is gone, so none outlives a failed test."""
        reached, released = self.folder / f"{name}.reached", self.folder / f"{name}.released"
        return (f"touch {reached}; "
                f"while [ -d {self.folder} ] && [ ! -e {released} ]; do sleep 0.01; done")

    def release(self, name: str) -> None:
        (self.folder / f"{name}.released").touch()

    def reach(self, process: subprocess.Popen, name: str) -> None:
        reached, deadline = self.folder / f"{name}.reached", time.monotonic() + 30
        while not reached.exists():
            if process.poll() is not None or time.monotonic() > deadline:
                process.kill()
                self.fail(f"the run never reached {name}: {process.communicate()}")
            time.sleep(0.01)

    def go(self, *lines: str) -> None:
        """A go whose test passes once lines have run."""
        script(self.bin / "go", *lines, "printf 'ok  \\texample.com/m/p\\t0.1s\\n'")

    def git_at_removal(self, name: str) -> None:
        """A git that waits in the window name before it removes a worktree."""
        script(self.bin / "git", f'case " $* " in *" worktree remove "*) {self.window(name)};; esac',
               f'exec {shutil.which("git")} "$@"')

    def environment(self) -> dict[str, str]:
        return dict(os.environ, TMPDIR=str(self.temporary),
                    PATH=f"{self.bin}{os.pathsep}{os.environ['PATH']}")

    def start(self, *args: str, before: tuple[str, ...] = ()) -> subprocess.Popen:
        runner = subprocess.Popen(
            [*before, sys.executable, plant.__file__, "--no-confirm", *args, str(self.listing)],
            cwd=self.root, env=self.environment(), stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            text=True)
        self.addCleanup(lambda: runner.poll() is None and runner.kill())
        return runner

    def assert_ended(self, process: subprocess.Popen, *statuses: int) -> str:
        """Hold process to ending with one of statuses and leaving nothing, and give its stderr."""
        _, err = process.communicate(timeout=60)
        self.assertIn(process.returncode, statuses, err)
        self.assert_nothing_left()
        return err

    def assert_nothing_left(self) -> None:
        self.assertFalse(listed(str(self.bin / "go")), "go test outlived the run")
        self.assertEqual(list(self.temporary.iterdir()), [])
        self.assert_left_clean()

    def test_a_stop_while_the_worktree_is_added_waits_until_it_can_be_removed(self):
        # The filter holds git's checkout part way, as a stop in a large one finds it.
        (self.root / ".git" / "info" / "attributes").write_text("p/add.go filter=slow\n")
        for number, sent in enumerate(((signal.SIGTERM,), (signal.SIGHUP,), (signal.SIGINT,),
                                       plant.STOP_SIGNALS)):
            with self.subTest(sent=sent):
                git(self.root, "config", "filter.slow.smudge", str(
                    script(self.folder / "smudge", self.window(f"add{number}"), "cat")))
                runner = self.start()
                self.reach(runner, f"add{number}")
                for each in sent:
                    runner.send_signal(each)
                    self.assertTrue(held(runner, each), "the stop cut git worktree add short")
                self.release(f"add{number}")
                err = self.assert_ended(runner, *(128 + each for each in sent))
                if sent == (signal.SIGINT,):
                    self.assertIn("plant: interrupted; the tree is restored", err)

    def test_a_stop_while_the_worktree_is_removed_waits_until_it_is(self):
        self.release("go")
        self.git_at_removal("removal")
        runner = self.start()
        self.reach(runner, "removal")
        runner.send_signal(signal.SIGTERM)
        self.assertTrue(held(runner, signal.SIGTERM), "the stop cut the removal short")
        self.release("removal")
        self.assert_ended(runner, 128 + signal.SIGTERM)

    def test_a_second_stop_changes_nothing_of_the_first(self):
        self.git_at_removal("removal")
        runner = self.start()
        self.reach(runner, "go")
        runner.send_signal(signal.SIGTERM)
        self.reach(runner, "removal")
        runner.send_signal(signal.SIGHUP)
        self.assertTrue(held(runner, signal.SIGHUP), "the second stop cut the removal short")
        self.release("removal")
        self.assert_ended(runner, 128 + signal.SIGTERM)

    def test_a_stop_is_met_after_each_step_it_could_cut_short(self):
        # Each row sends a TERM from inside the step, where only a test in this process can stand.
        popen, kill_group, rmtree = subprocess.Popen, plant.kill_group, shutil.rmtree

        def stop_now() -> None:
            os.kill(os.getpid(), signal.SIGTERM)

        class Started(popen):
            def __init__(self, command, **given):
                super().__init__(command, **given)
                if command[0] == "go":
                    stop_now()

        def killing(process):
            stop_now()
            kill_group(process)

        def removing(path, *args, **given):
            if Path(path).parent == self.temporary:
                stop_now()
            rmtree(path, *args, **given)

        rows = {"go starts": (mock.patch.object(subprocess, "Popen", Started), 60.0, "go"),
                "a timeout kills go": (mock.patch.object(plant, "kill_group", killing), 0.5, "go"),
                "the directory goes": (mock.patch.object(shutil, "rmtree", removing), 60.0, None)}
        for row, (patched, timeout, waits) in rows.items():
            if waits is None:
                self.release("go")
            with self.subTest(row=row), patched, handlers_kept(), \
                    mock.patch.dict(os.environ, self.environment()), \
                    mock.patch.object(tempfile, "tempdir", str(self.temporary)):
                for each in plant.STOP_SIGNALS:
                    signal.signal(each, plant.stop)
                with self.assertRaises(SystemExit) as stopped:
                    plant.plant_all(self.root, "HEAD", plant.read_mutants(self.listing),
                                    options(timeout=timeout, no_confirm=True), lambda line: None)
                self.assertEqual(stopped.exception.code, 128 + signal.SIGTERM)
                self.assert_nothing_left()

    def test_a_process_that_left_the_group_holds_up_no_timed_out_run(self):
        # It keeps go's output open past the kill of go's group.
        self.go(f"setsid sh -c 'while [ -d {self.folder} ]; do sleep 0.05; done' &",
                self.window("go"))
        runner = self.start("--timeout", "0.5")
        _, err = runner.communicate(timeout=20)
        self.assertEqual(runner.returncode, 2)
        self.assertIn("clean tree's run of ./p: timed out", err)
        self.assert_nothing_left()

    def test_a_process_a_test_leaves_is_killed_as_its_run_ends(self):
        # It would write into the tree under the next mutant, and one holding go's output open would
        # hold the run to its timeout, its failure unread.
        for row, output in (("holds go's output", ""), ("writes elsewhere", ">/dev/null 2>&1")):
            script(self.bin / "go",
                   f"while [ -d {self.folder} ]; do touch late.txt; sleep 0.05; done {output} &",
                   "echo '--- FAIL: TestA (0.00s)'", "exit 1")
            with self.subTest(row=row), mock.patch.dict(os.environ, self.environment()):
                outcome = plant.go_test(self.root, self.folder / "cache", [], ["./p"], 10.0)
                self.assertEqual((outcome.status, outcome.output),
                                 (1, b"--- FAIL: TestA (0.00s)\n"))
                self.assertTrue(ended(str(self.bin / "go")), "the process outlived the run")

    def test_a_hup_ignored_from_the_start_ends_nothing(self):
        runner = self.start(before=("nohup",))
        self.reach(runner, "go")
        runner.send_signal(signal.SIGHUP)
        self.release("go")
        out, err = runner.communicate(timeout=60)
        self.assertEqual((runner.returncode, out), (0, "a\tsurvived\texit=0\tpassed=1\n"), err)
        self.assert_nothing_left()

    def test_go_starts_with_no_signal_blocked_and_git_with_each_that_stops_a_run(self):
        # A test may signal a command it starts; a terminal's INT, sent to git too, must not end it.
        # Neither script is a shell's, as dash lets every signal through as it starts.
        blocked = (f"#!{sys.executable}\nimport signal\n"
                   "print(sorted(map(int, signal.pthread_sigmask(signal.SIG_BLOCK, ()))))\n")
        for name in ("go", "git"):
            script(self.bin / name).write_text(blocked)
        with mock.patch.dict(os.environ, self.environment()), plant.signal_mask(signal.SIG_BLOCK):
            by_go = plant.go_test(self.root, self.folder / "cache", [], ["./p"], 60.0).output
            by_git = plant.Git()(self.root, "status")
        self.assertEqual((by_go, by_git), (b"[]\n", f"{sorted(map(int, plant.STOP_SIGNALS))}\n"))


class WorktreeTest(RepositoryTest):
    """What adding and removing the worktree reads and writes of the caller's repository, its tests
    a stand-in that passes."""

    def survivors(self, root: Path, tester=None) -> list[str]:
        lines = []
        passed = plant.Outcome(0, b"ok  \texample.com/m/p\t0.1s\n")
        plant.plant_all(root, "HEAD", [plant.Mutant("a", "p/add.go", "a + b", "a - b")], options(),
                        lines.append, tester or (lambda *given: passed))
        return lines

    def test_a_worktree_whose_directory_is_away_keeps_its_index(self):
        other, away = Path(self.work.name) / "other", Path(self.work.name) / "away"
        git(self.root, "worktree", "add", "-q", "--detach", str(other))
        (other / "staged.txt").write_text("staged\n")
        git(other, "add", "staged.txt")
        other.rename(away)
        self.assertEqual(self.survivors(self.root), ["a\tsurvived\texit=0\tpassed=1"])
        away.rename(other)
        self.assertEqual(git(other, "status", "--porcelain"), "A  staged.txt\n")
        self.assertEqual(git(self.root, "worktree", "list", "--porcelain").count("worktree "), 2)

    def test_a_worktree_a_test_took_the_git_file_of_is_removed(self):
        # git removes a worktree whose directory is gone, and refuses one lacking its .git alone.
        def tester(tree, *given):
            (tree / ".git").unlink()
            return plant.Outcome(0, b"")

        with self.assertRaisesRegex(plant.PlantError, "not a git repository"):
            self.survivors(self.root, tester)
        self.assert_left_clean()

    def test_a_restore_reaches_no_repository_the_worktree_lies_in(self):
        # Without its .git file, a git in the worktree would look for a repository above it.
        def tester(tree, *given):
            (tree / ".git").unlink()
            return plant.Outcome(0, b"")

        # A colon parts the paths of a list git reads from its environment.
        for name in ("outer", "out:er"):
            outer = Path(self.work.name) / name
            outer.mkdir()
            git(outer, "init", "-q")
            (outer / "work.txt").write_text("staged\n")
            git(outer, "add", "work.txt")
            (outer / "work.txt").write_text("not staged\n")
            with self.subTest(name=name):
                with mock.patch.object(tempfile, "tempdir", str(outer)), \
                        self.assertRaisesRegex(plant.PlantError, "not a git repository"):
                    self.survivors(self.root, tester)
                self.assertEqual((outer / "work.txt").read_text(), "not staged\n")
                self.assert_left_clean()

    def test_a_commit_a_test_makes_reaches_no_later_mutant(self):
        for branch in ("", "made"):
            base, seen = git(self.root, "rev-parse", "HEAD"), []

            def tester(tree, *given):
                seen.append(git(tree, "rev-parse", "HEAD"))
                if branch and len(seen) == 1:
                    git(tree, "checkout", "-q", "-b", branch)
                git(tree, "commit", "-q", "--allow-empty", "-am", "the test's own")
                return plant.Outcome(0, b"ok  \texample.com/m/p\t0.1s\n")

            lines = []
            with self.subTest(branch=branch):
                plant.plant_all(self.root, "HEAD", [
                    plant.Mutant("a", "p/add.go", "a + b", "a - b"),
                    plant.Mutant("b", "p/add.go", "a + b", "a * b")], options(), lines.append, tester)
                self.assertEqual(lines, ["a\tsurvived\texit=0\tpassed=1",
                                         "b\tsurvived\texit=0\tpassed=1"])
                self.assertEqual(seen, [base] * 3)
                if branch:  # which the caller's repository holds, so a restore moves it nowhere
                    self.assertEqual(git(self.root, "rev-parse", f"{branch}^"), base)
                self.assert_left_clean()

    def test_the_worktree_holds_what_a_sparse_checkout_leaves_out(self):
        # Without the test of package q no run could kill a mutant only it kills.
        git(self.root, "sparse-checkout", "set", "--no-cone", "/p/")
        self.assertFalse((self.root / "q").exists())
        held = []

        def tester(tree, *given):
            held.append((tree / "q" / "q_test.go").exists())
            return plant.Outcome(0, b"ok  \texample.com/m/p\t0.1s\n")

        self.survivors(self.root, tester)
        self.assertEqual(held, [True, True])
        self.assert_left_clean()
        self.assertFalse((self.root / "q").exists())

    def test_a_worktree_git_was_killed_adding_is_removed(self):
        # The filter kills git worktree add, its own git's parent, which leaves the worktree locked,
        # and its own git, which would go on writing it.
        (self.root / ".git" / "info" / "attributes").write_text("p/add.go filter=kills\n")
        git(self.root, "config", "filter.kills.smudge", str(script(
            Path(self.work.name) / "smudge", "kill -9 $(ps -o ppid= -p $PPID) $PPID")))
        with self.assertRaisesRegex(plant.PlantError, "^git worktree: exit -9$"):
            self.survivors(self.root)
        self.assert_left_clean()

    def partial_clone(self) -> tuple[Path, Path]:
        """A clone of the repository lacking each blob, and the settings that reach its remote."""
        settings, clone = Path(self.work.name) / "global", Path(self.work.name) / "clone"
        settings.write_text(f"[url \"{self.root}\"]\n\tinsteadOf = partial://origin\n"
                            "[protocol]\n\tallow = always\n[safe]\n\tdirectory = *\n")
        for key in ("uploadpack.allowFilter", "uploadpack.allowAnySHA1InWant"):
            git(self.root, "config", key, "true")
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(settings)}):
            git(Path(self.work.name), "clone", "-q", "--no-checkout", "--no-local",
                "--filter=blob:none", "partial://origin", str(clone))
        return clone, settings

    def test_a_partial_clones_blobs_are_fetched_by_the_callers_settings(self):
        clone, settings = self.partial_clone()
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(settings)}):
            self.assertEqual(self.survivors(clone), ["a\tsurvived\texit=0\tpassed=1"])

    def test_a_partial_clone_whose_remote_is_out_of_reach_says_so(self):
        clone, settings = self.partial_clone()
        settings.write_text("[safe]\n\tdirectory = *\n")
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(settings)}), \
                self.assertRaises(plant.PlantError) as failed:
            self.survivors(clone)
        self.assertIn("remote-partial", str(failed.exception))
        self.assertNotIn("git worktree", str(failed.exception))
        self.assertEqual(git(clone, "worktree", "list", "--porcelain").count("worktree "), 1)


def documented_keys() -> list[str]:
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


# What a user's or the system's configuration file would hold to change a run: a hook writing an
# untracked file at each checkout, and an attributes and an excludes file of its own.
CONFIGURATION = """\
[core]
	hooksPath = {hooks}
	attributesFile = {attributes}
	excludesFile = {excludes}
[filter "user"]
	smudge = {smudge}
	clean = cat
"""


class IsolationSweepTest(Fixture):
    """The labels and facts read are the same whatever configuration or environment the caller's git
    and go would read: every key git documents, the user's, the system's and the XDG configuration,
    attributes and excludes, git's variables and go's settings, and a go.work above the worktree."""

    def setUp(self):
        super().setUp()
        folder = Path(self.work.name)
        hooks = folder / "hooks"
        hooks.mkdir()
        (hooks / "post-checkout").write_text("#!/bin/sh\ntouch hooked.txt\n")
        (hooks / "post-checkout").chmod(0o755)
        # A smudge breaking both packages the mutants test: Add subtracts, and One gives 2.
        smudge = "sed -e s/a\\ +\\ b/a\\ -\\ b/ -e s/return\\ 1/return\\ 2/"
        (folder / "attributes").write_text("p/*.go filter=sweep\n")
        (folder / "excludes").write_text("*.txt\n")
        (folder / "goenv").write_text("GOFLAGS=-toolexec=/bin/false\n")
        (folder / "work").mkdir()
        (folder / "work" / "go.work").write_text("go 1.27\n\nuse ./nowhere\n")
        paths = {"hooks": str(hooks), "attributes": str(folder / "attributes"),
                 "excludes": str(folder / "excludes"), "smudge": smudge}
        configuration = CONFIGURATION.format(**paths)
        (folder / "global").write_text(configuration)
        (folder / "home" / ".config" / "go").mkdir(parents=True)
        (folder / "home" / ".gitconfig").write_text(configuration)
        (folder / "home" / ".config" / "go" / "env").write_text("GOFLAGS=-toolexec=/bin/false\n")
        (folder / "xdg" / "git").mkdir(parents=True)
        (folder / "xdg" / "git" / "config").write_text(configuration)
        (folder / "xdg" / "git" / "attributes").write_text("p/*.go filter=sweep\n")
        (folder / "xdg" / "git" / "ignore").write_text("*.txt\n")
        (folder / "xdg" / "go").mkdir()
        (folder / "xdg" / "go" / "env").write_text("GOFLAGS=-toolexec=/bin/false\n")
        values = {"core.hooksPath": paths["hooks"], "core.attributesFile": paths["attributes"],
                  "core.excludesFile": paths["excludes"], "filter.user.smudge": smudge,
                  "filter.user.clean": "cat"}
        for key in documented_keys():
            values.setdefault(key, "1")
        every = {"GIT_CONFIG_COUNT": str(len(values))}
        for index, (key, value) in enumerate(sorted(values.items())):
            every[f"GIT_CONFIG_KEY_{index}"] = key
            every[f"GIT_CONFIG_VALUE_{index}"] = value
        self.tempdirs = {"go.work above the worktree": str(folder / "work")}
        self.environments = {
            "every documented key": every,
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS": f"'core.hookspath'='{hooks}'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home"), "XDG_CONFIG_HOME": ""},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIFF_OPTS": {"GIT_DIFF_OPTS": "--unified=3"},
            "GIT_EXTERNAL_DIFF": {"GIT_EXTERNAL_DIFF": "false"},
            "GOENV": {"GOENV": str(folder / "goenv")},
            "GOFLAGS": {"GOFLAGS": "-toolexec=/bin/false"},
            "GOOS": {"GOOS": "plan9"},
            "go.work above the worktree": {}}
        # The repository's own attributes name, for fresh, a filter only a user's configuration
        # defines, and its own configuration defines one no attribute of its own assigns: only the
        # caller's configuration or attributes file could set either to work. They name different
        # paths, as the repository's own attributes outrank an attributes file's.
        (self.root / ".git" / "info" / "attributes").write_text("fresh/*.go filter=user\n")
        git(self.root, "config", "filter.sweep.smudge", smudge)
        git(self.root, "config", "filter.sweep.clean", "cat")

    def mutants(self) -> list[dict]:
        return [dict(name="killed", path="p/add.go", old="a + b", new="a * b", run=["./p"]),
                dict(name="control", path="p/add.go", old="// Add adds.", new="// Add.", run=["./p"]),
                dict(name="fresh", path="fresh/fresh.go", old="// One is one.", new="// One.",
                     run=["./fresh"]),
                dict(name="fresh again", path="fresh/fresh.go", old="// One is one.", new="// 1.",
                     run=["./fresh"])]

    def test_reads_alike_under_every_configuration_and_environment(self):
        expected = self.plant(self.mutants(), no_confirm=True)
        self.assertEqual(expected, ["killed\tkilled\texit=1\tpassed=0\tfailed=TestAdd",
                                    "control\tsurvived\texit=0\tpassed=1",
                                    "fresh\tsurvived\texit=0\tpassed=1",
                                    "fresh again\tsurvived\texit=0\tpassed=1"])
        for row, environment in self.environments.items():
            with self.subTest(row=row), mock.patch.dict(os.environ, environment), \
                    mock.patch.object(tempfile, "tempdir", self.tempdirs.get(row, tempfile.tempdir)):
                self.assertEqual(self.plant(self.mutants(), no_confirm=True), expected)
        self.assert_left_clean()


def running(pid: int) -> bool:
    """Whether pid names a process that has not exited: a zombie, which no reaper here may collect,
    has exited."""
    try:
        state = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[0]
    except (FileNotFoundError, ProcessLookupError):
        return False
    return state != "Z"


class TimeoutTest(unittest.TestCase):
    def test_a_run_past_its_timeout_leaves_no_process_of_its_group(self):
        # go test's test binary outlives a kill of go alone: the fake go's child stands for it.
        if not Path("/proc/self/stat").exists():
            self.skipTest("reads processes from /proc")
        # Both outlive the test by far, so only a kill ends them: a go_test that waited the run out
        # instead is caught still waiting, and stop() ends them by the pids they recorded.
        folder = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, folder)
        child, parent = folder / "child.pid", folder / "go.pid"
        go = folder / "bin" / "go"
        go.parent.mkdir()
        go.write_text(f"#!/bin/sh\necho $$ > {parent}\necho unread\nsleep 600 >/dev/null 2>&1 </dev/null &\n"
                      f"echo $! > {child}\nexec sleep 600\n")
        go.chmod(0o755)

        def stop() -> None:
            for recorded in (child, parent):
                if recorded.exists() and running(pid := int(recorded.read_text())):
                    os.kill(pid, signal.SIGKILL)

        self.addCleanup(stop)
        read = {}
        (folder / "tree").mkdir()
        worker = threading.Thread(
            target=lambda: read.update(outcome=plant.go_test(folder / "tree", folder / "cache", [],
                                                             ["./..."], 1.0)))
        with mock.patch.dict(os.environ, {"PATH": f"{go.parent}{os.pathsep}{os.environ['PATH']}"}):
            worker.start()
            worker.join(15)
            returned = not worker.is_alive()
            if not returned:
                stop()
                worker.join(30)
        self.assertTrue(returned, "go_test still waited 15 s past its 1 s timeout")
        # Its output is left unread, as a looping test can print past what memory holds.
        self.assertEqual(read["outcome"], plant.Outcome(None, b""), "not read as timed out alone")
        # go's work directory goes with each run, so a long list of killed runs piles none up.
        self.assertFalse((folder / "gotmp").exists(), "go's work directory outlived its run")
        pid = int(child.read_text())
        deadline = time.monotonic() + 5
        while running(pid) and time.monotonic() < deadline:
            time.sleep(0.05)
        self.assertFalse(running(pid), "a process of the timed-out run's group is still alive")


class UnexpectedErrorTest(unittest.TestCase):
    def test_an_unexpected_error_exits_2_never_a_verdict(self):
        # Reading the list fails in a way no handler of the script's own expects.
        folder = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, folder)
        (folder / "mutants.json").write_text("[]\n")
        crash = ("import json, runpy, sys\n"
                 "def broken(*args, **kwargs): raise ZeroDivisionError('planted')\n"
                 "json.load = json.loads = broken\n"
                 f"sys.argv = [{str(Path(plant.__file__))!r}, {str(folder / 'mutants.json')!r}]\n"
                 "runpy.run_path(sys.argv[0], run_name='__main__')\n")
        run = subprocess.run([sys.executable, "-c", crash], capture_output=True, text=True,
                             env={**os.environ, "PYTHONDONTWRITEBYTECODE": "1"}, timeout=60)
        self.assertEqual(run.returncode, 2, run.stderr)
        self.assertIn("ZeroDivisionError: planted", run.stderr)


class ReadRunTest(unittest.TestCase):
    def test_the_facts_are_read_from_what_the_run_printed_and_mapped_to_a_label(self):
        cases = [
            (None, b"", ("timed out", ["exit=timeout"])),
            (1, b"--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/row (0.00s)\nFAIL\n",
             ("killed", ["exit=1", "passed=0", "failed=TestA,TestA/row"])),
            (1, b"# example.com/m/p\np/a.go:1: syntax error\nFAIL\texample.com/m/p [build failed]\n",
             ("did not build", ["exit=1", "passed=0", "marker=[build failed]"])),
            (1, b"FAIL\texample.com/m/p [setup failed]\n",
             ("did not build", ["exit=1", "passed=0", "marker=[setup failed]"])),
            # A build failing in one package beside a test failing in another reads as no build.
            (1, b"--- FAIL: TestB (0.00s)\nFAIL\texample.com/m/q\nFAIL\texample.com/m/p [build failed]\n",
             ("did not build", ["exit=1", "passed=0", "failed=TestB", "marker=[build failed]"])),
            (137, b"", ("no verdict", ["exit=137", "passed=0"])),
            (143, b"ok  \texample.com/m/q\t0.1s\n", ("no verdict", ["exit=143", "passed=1"])),
            (-9, b"", ("no verdict", ["exit=-9", "passed=0"])),
            (2, b"panic: boom\nFAIL\texample.com/m/p\t0.1s\n", ("no verdict", ["exit=2", "passed=0"])),
            (0, b"ok  \texample.com/m/p\t0.1s [no tests to run]\n", ("no verdict", ["exit=0", "passed=0"])),
            (0, b"?   \texample.com/m/p\t[no test files]\n", ("no verdict", ["exit=0", "passed=0"])),
            (0, b"ok  \texample.com/m/p\t0.1s\nok  \texample.com/m/q\t0.1s\n",
             ("survived", ["exit=0", "passed=2"])),
        ]
        for status, output, want in cases:
            with self.subTest(status=status, output=output):
                self.assertEqual(plant.read_run(plant.Outcome(status, output)), want)

    def test_a_list_is_checked_before_any_plant(self):
        with tempfile.TemporaryDirectory() as work:
            listing = Path(work) / "m.json"
            for text, message in (("{}", "non-empty list"), ("[]", "non-empty list"), ("[1]", "string path"),
                                  ('[{"path": "a", "old": "b", "new": "c", "run": "x"}]', "non-empty list"),
                                  ('[{"path": "a", "old": "b", "new": "c", "run": []}]', "non-empty list"),
                                  ('[{"path": "a", "old": "b", "new": "c", "args": [1]}]', "args as a list"),
                                  ('[{"path": "a", "old": "b", "new": "c", "runs": ["./x"]}]',
                                   "runs, no key of a mutant"),
                                  *(('[{"path": "%s", "old": "b", "new": "c"}]' % gitpath, "in .git")
                                    for gitpath in (".git", "./.git", "sub/.git/config")),
                                  *(('[{"path": "a%sb", "old": "b", "new": "c"}]' % character,
                                      "path holds a character that is not printable")
                                    for character in ("\\t", "\\n", "\\u2028", "\\ud800")),
                                  *(('[{"path": "a", "old": "b", "new": "c", "name": %s}]' % name,
                                      "no non-empty string of printable")
                                    for name in ('"a\\tb"', '"a\\nb"', '"a\\rb"', '"a\\u2028b"',
                                                 '"a\\u0085b"', '"a\\u000bb"', '"a\\u000cb"',
                                                 '"a\\u001cb"', "null", '""', "3")),
                                  ("not json", "m.json")):
                listing.write_text(text)
                with self.subTest(text=text), self.assertRaisesRegex(plant.PlantError, message):
                    plant.read_mutants(listing)
            listing.write_text('[{"path": "a", "old": "b", "new": "c"}]')
            [mutant] = plant.read_mutants(listing)
            self.assertEqual((mutant.name, mutant.run, mutant.args), ("1", ["./..."], []))

    def test_a_failed_git_command_is_named_with_its_error_or_its_status(self):
        with tempfile.TemporaryDirectory() as work:
            git(Path(work), "init", "-q")
            for args, error in ((("--verify",), "fatal: Needed a single revision"),
                                (("--verify", "--quiet"), "exit 1")):
                with self.subTest(args=args), self.assertRaises(plant.PlantError) as failed:
                    plant.Git()(Path(work), "rev-parse", *args, "nosuchrev")
                self.assertEqual(str(failed.exception), f"git rev-parse: {error}")

    def test_only_gos_own_cache_is_refused(self):
        with tempfile.TemporaryDirectory() as work:
            cache, link = Path(work) / "cache", Path(work) / "link"
            cache.mkdir()
            link.symlink_to(cache)
            with mock.patch.dict(os.environ, {"GOCACHE": str(cache)}):
                with self.assertRaisesRegex(plant.PlantError, "is go's own cache"):
                    plant.refuse_shared_cache(str(link))
                plant.refuse_shared_cache(str(Path(work) / "other"))
                plant.refuse_shared_cache(None)
            # Where go has no cache of its own it prints off, which names no directory.
            cwd = os.getcwd()
            os.chdir(work)
            try:
                with mock.patch.dict(os.environ, {"GOCACHE": "relative"}):
                    plant.refuse_shared_cache("off")
            finally:
                os.chdir(cwd)

    def test_only_a_protected_scopes_safe_directory_is_carried(self):
        plant.safe_directories.cache_clear()
        self.addCleanup(plant.safe_directories.cache_clear)
        with tempfile.TemporaryDirectory() as work:
            settings = Path(work) / "global"
            settings.write_bytes(b"[safe]\n\tdirectory = /x\n\tdirectory =\n"
                                 b"\tdirectory = /a\n\tdirectory = /b\n")
            local = Path(work) / "repo"
            local.mkdir()
            git(local, "init", "-q")
            git(local, "config", "safe.directory", "/local")
            unusual = os.fsdecode(b"/caf\xe9")
            environment = {"GIT_CONFIG_GLOBAL": str(settings), "GIT_CONFIG_COUNT": "2",
                           "GIT_CONFIG_KEY_0": "safe.directory", "GIT_CONFIG_VALUE_0": "/c",
                           "GIT_CONFIG_KEY_1": "safe.directory", "GIT_CONFIG_VALUE_1": unusual}
            cwd = os.getcwd()
            try:
                # The repository's own value is listed where the caller works in it or names it.
                os.chdir(local)
                with mock.patch.dict(os.environ, environment):
                    inside = plant.safe_directories()
                plant.safe_directories.cache_clear()
                os.chdir(work)
                with mock.patch.dict(os.environ, dict(environment, GIT_DIR=str(local / ".git"))):
                    named = plant.safe_directories()
            finally:
                os.chdir(cwd)
        self.assertEqual((inside, named), (("/a", "/b", "/c", unusual),) * 2)
        self.assertEqual(plant.Git((unusual,)).command("status")[-3:],
                         ["-c", f"safe.directory={unusual}", "status"])

if __name__ == "__main__":
    unittest.main()
