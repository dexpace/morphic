"""Tests for plant.py: a mutant of each verdict planted in a scratch Go module repository."""

import argparse
import io
import json
import os
import subprocess
import tempfile
import unittest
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
IDENTITY = ["-c", "user.name=t", "-c", "user.email=t@example.invalid"]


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


def options(**given) -> argparse.Namespace:
    values = dict(gocache=None, timeout=60.0, cache_limit=50.0, disk_floor=0.0, no_confirm=False)
    values.update(given)
    return argparse.Namespace(**values)


FILES = {"p/add.go": ADD, "p/count.go": COUNT, "p/twice.go": TWICE, "p/p_test.go": PTEST,
         "q/q_test.go": QTEST}


class PlantTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.dir = tempfile.TemporaryDirectory()
        cls.cache = Path(cls.dir.name) / "gocache"
        cls.cache.mkdir()
        # Warm the shared cache once, so a run's timeout bounds the test and not a cold build.
        warm = repository(Path(cls.dir.name) / "warm", FILES)
        subprocess.run(["go", "test", "-count=1", "./..."], cwd=warm, check=True, capture_output=True,
                       env=plant.go_environment(cls.cache))

    @classmethod
    def tearDownClass(cls):
        cls.dir.cleanup()

    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.root = repository(Path(self.work.name) / "repo", FILES)

    def tearDown(self):
        self.work.cleanup()

    def plant(self, entries, **given) -> list[str]:
        lines = []
        mutants = [plant.Mutant(str(e.get("name")), e["path"], e["old"], e["new"],
                                e.get("run", ["./..."]), e.get("args", [])) for e in entries]
        plant.plant_all(self.root, "HEAD", mutants, options(gocache=str(self.cache), **given),
                        lines.append)
        return lines

    def assert_left_clean(self):
        self.assertEqual(git(self.root, "status", "--porcelain", "--untracked-files=all"), "")
        self.assertEqual(git(self.root, "worktree", "list", "--porcelain").count("worktree "), 1)

    def test_each_verdict_is_read_and_the_tree_restored_after_each(self):
        lines = self.plant([
            dict(name="timeout", path="p/count.go", old="i++", new="i += 0"),
            dict(name="killed", path="p/add.go", old="a + b", new="a - b"),
            dict(name="control", path="p/add.go", old="// Add adds.", new="// Add sums."),
            dict(name="build", path="p/add.go", old="return a + b", new="return a +"),
            dict(name="twice", path="p/count.go", old="total", new="sum"),
            dict(name="absent", path="p/add.go", old="a * b", new="a"),
            dict(name="outside", path=str(self.root / "p/add.go"), old="a + b", new="a - b"),
            dict(name="same", path="p/add.go", old="a + b", new="a + b"),
            dict(name="spelt", path="p/./add.go", old="a + b", new="a * b"),
        ], timeout=20.0)
        self.assertEqual(lines, [
            "timeout\ttimed out",
            "killed\tkilled\tTestAdd",
            "control\tsurvived",
            "build\tdid not build",
            "twice\tnot applied\tits old text occurs 3 times",
            "absent\tnot applied\tits old text occurs 0 times",
            f"outside\tnot applied\t{self.root / 'p/add.go'} is no file in the tree",
            "same\tnot applied\tits new text is its old",
            "spelt\tkilled\tTestAdd",
        ])
        self.assert_left_clean()

    def test_a_survivor_of_a_narrower_run_is_read_again_over_the_module(self):
        mutant = dict(name="twice", path="p/twice.go", old="n * 2", new="n * 3", run=["./p"])
        self.assertEqual(self.plant([mutant]), ["twice\tkilled\tTestTwice"])
        self.assertEqual(self.plant([mutant], no_confirm=True), ["twice\tsurvived"])
        self.assert_left_clean()

    def test_a_file_a_run_writes_is_cleaned_before_the_next_plant(self):
        (self.root / "w").mkdir()
        (self.root / "w/w.go").write_text("package w\n\nfunc One() int { return 1 }\n")
        (self.root / "w/w_test.go").write_text(
            "package w\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"
            "func TestOne(t *testing.T) {\n\tif err := os.WriteFile(\"out.txt\", nil, 0o644); err != nil {\n"
            "\t\tt.Fatal(err)\n\t}\n\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n")
        git(self.root, "add", "-A")
        git(self.root, "commit", "-qm", "writer")
        lines = self.plant([dict(name="a", path="w/w.go", old="return 1", new="return 2", run=["./w"]),
                            dict(name="b", path="w/w.go", old="// none", new="x", run=["./w"]),
                            dict(name="c", path="w/w.go", old="return 1", new="return 3", run=["./w"])],
                           no_confirm=True)
        self.assertEqual(lines, ["a\tkilled\tTestOne", "b\tnot applied\tits old text occurs 0 times",
                                 "c\tkilled\tTestOne"])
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

    def test_a_clean_tree_failing_its_run_stops_before_any_verdict(self):
        (self.root / "p/add.go").write_text(ADD.replace("a + b", "a - b"))
        git(self.root, "commit", "-qam", "broken")
        lines = []
        with self.assertRaisesRegex(plant.PlantError, "clean tree"):
            plant.plant_all(self.root, "HEAD", [plant.Mutant("a", "p/add.go", "// Add", "// Sum")],
                            options(gocache=str(self.cache)), lines.append)
        self.assertEqual(lines, [])
        self.assert_left_clean()

    def test_the_run_stops_below_the_disk_floor(self):
        with self.assertRaisesRegex(plant.PlantError, "disk free"):
            self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b")],
                       disk_floor=float(1 << 40))
        self.assert_left_clean()

    def test_the_callers_git_and_go_settings_are_set_aside(self):
        hostile = {"GIT_DIR": "/nowhere", "GIT_WORK_TREE": "/nowhere",
                   "GOFLAGS": "-toolexec=/bin/false", "GOOS": "plan9"}
        with mock.patch.dict(os.environ, hostile):
            lines = self.plant([dict(name="a", path="p/add.go", old="a + b", new="a - b")])
        self.assertEqual(lines, ["a\tkilled\tTestAdd"])
        self.assert_left_clean()

    def test_main_reads_a_list_and_exits_2_when_it_cannot_run(self):
        listing = Path(self.work.name) / "mutants.json"
        listing.write_text(json.dumps([dict(name="a", path="p/add.go", old="a + b", new="a - b")]))
        out, err = io.StringIO(), io.StringIO()
        cwd = os.getcwd()
        os.chdir(self.root)
        try:
            with redirect_stdout(out), redirect_stderr(err):
                ran = plant.main(["--gocache", str(self.cache), str(listing)])
                refused = plant.main(["-r", "nosuchrev", str(listing)])
                listing.write_text("[{\"path\": 1}]")
                malformed = plant.main([str(listing)])
        finally:
            os.chdir(cwd)
        self.assertEqual((ran, refused, malformed), (0, 2, 2))
        self.assertEqual(out.getvalue(), "a\tkilled\tTestAdd\n")
        self.assertIn("nosuchrev names no commit", err.getvalue())
        self.assertIn("needs string path, old and new", err.getvalue())
        self.assert_left_clean()


class VerdictTest(unittest.TestCase):
    def test_a_verdict_is_read_from_what_the_run_printed(self):
        cases = [
            (None, b"", ("timed out", "")),
            (1, b"--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/row (0.00s)\nFAIL\n",
             ("killed", "TestA, TestA/row")),
            (1, b"# example.com/m/p\np/a.go:1: syntax error\nFAIL\texample.com/m/p [build failed]\n",
             ("did not build", "")),
            (1, b"FAIL\texample.com/m/p [setup failed]\n", ("did not build", "")),
            (137, b"", ("no verdict", "exit 137, the status of a limit")),
            (143, b"ok  \texample.com/m/q\t0.1s\n", ("no verdict", "exit 143, the status of a limit")),
            (-9, b"", ("no verdict", "exit -9, the status of a limit")),
            (2, b"panic: boom\nFAIL\texample.com/m/p\t0.1s\n",
             ("no verdict", "exit 2 naming no failing test")),
            (0, b"ok  \texample.com/m/p\t0.1s [no tests to run]\n", ("no verdict", "no test ran")),
            (0, b"?   \texample.com/m/p\t[no test files]\n", ("no verdict", "no test ran")),
            (0, b"ok  \texample.com/m/p\t0.1s\n", ("survived", "")),
        ]
        for status, output, want in cases:
            with self.subTest(status=status, output=output):
                self.assertEqual(plant.verdict(plant.Outcome(status, output)), want)

    def test_a_list_is_checked_before_any_plant(self):
        with tempfile.TemporaryDirectory() as work:
            listing = Path(work) / "m.json"
            for text, message in (("{}", "non-empty list"), ("[]", "non-empty list"), ("[1]", "string path"),
                                  ('[{"path": "a", "old": "b", "new": "c", "run": "x"}]', "lists of strings"),
                                  ("not json", "m.json")):
                listing.write_text(text)
                with self.subTest(text=text), self.assertRaisesRegex(plant.PlantError, message):
                    plant.read_mutants(listing)
            listing.write_text('[{"path": "a", "old": "b", "new": "c"}]')
            [mutant] = plant.read_mutants(listing)
            self.assertEqual((mutant.name, mutant.run, mutant.args), ("1", ["./..."], []))


if __name__ == "__main__":
    unittest.main()
