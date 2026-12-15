"""Tests for declarations.py: each command over a small Go package in a scratch repository."""

import contextlib
import io
import os
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import declarations  # noqa: E402

IDENTITY = {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
            "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid"}

TYPES = """\
package p

type part struct {
	inner int
}

type whole struct {
	own int
	part
}

func (w whole) method() int { return w.own }

func readsOwn(value whole) int { return value.own }

func readsPart(value *whole) int { return value.inner }

func readsNothing(first int,
	value whole) int {
	return first
}

type other struct{}

func (o other) takes(value whole) int { return value.own }

func unrelated(value int) int { return value }
"""


class Repository:
    """A scratch git repository whose history the tests write."""

    def __init__(self, root: Path) -> None:
        self.root = root
        self.git("init", "-q", "-b", "main")

    def git(self, *args: str) -> str:
        done = subprocess.run(["git", *args], cwd=self.root, capture_output=True, text=True,
                              env=dict(os.environ, **IDENTITY), check=True)
        return done.stdout

    def write(self, name: str, text: str) -> None:
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(textwrap.dedent(text))

    def commit(self, message: str) -> None:
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)

    def run(self, *argv: str) -> tuple[int, list[str]]:
        out = io.StringIO()
        with contextlib.chdir(self.root), contextlib.redirect_stdout(out), \
                contextlib.redirect_stderr(io.StringIO()):
            code = declarations.main(list(argv))
        return code, out.getvalue().splitlines()


class DeclarationsTest(unittest.TestCase):
    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.repository = Repository(Path(work.name))

    def test_takers_counts_methods_and_each_taker_by_how_it_reads(self) -> None:
        self.repository.write("p/p.go", TYPES)
        code, lines = self.repository.run("takers", "p", "whole")
        self.assertEqual(code, 0)
        self.assertEqual(lines[-1], "whole: 1 methods; 3 functions take it, 2 reading a field; "
                         "1 methods of other types take it, 1 reading a field; 4 by the rule")
        readings = {line.split("\t")[2]: line.split("\t")[3] for line in lines[:-1]}
        self.assertEqual(readings, {"readsOwn": "own", "readsPart": "from part",
                                    "readsNothing": "no field", "other.takes": "own"})

    def test_takers_reads_a_revision_not_the_working_tree(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        self.repository.write("p/q.go", "package p\n\nfunc more(value whole) int { return value.own }\n")
        _, head = self.repository.run("takers", "p", "whole")
        _, base = self.repository.run("takers", "-r", "HEAD", "p", "whole")
        self.assertIn("4 functions take it", head[-1])
        self.assertIn("3 functions take it", base[-1])
        self.assertTrue(base[0].startswith("p/p.go:"), base[0])

    def test_phases_lists_a_file_mixing_phases_on_a_wrapped_signature(self) -> None:
        self.repository.write("p/a.go", """\
            package p

            func build(value int,
            	types *Types) {}

            func read(schema *Schema) {}
            """)
        self.repository.write("p/b.go", "package p\n\nfunc onlyRead(schema *Schema) {}\n")
        self.repository.write("p/b_test.go", "package p\n\nfunc testBuild(types *Types, schema *Schema) {}\n")
        code, lines = self.repository.run("phases", "p", "*Types", "*Schema")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["3 free functions", "p/a.go"])

    def test_names_lists_only_one_letter_names_the_change_adds(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc old(x int) {}\n")
        self.repository.commit("base")
        self.repository.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repository.write("p/p.go", """\
            package p

            import "testing"

            type R struct{}

            func old(x int) {}

            func (r R) results() (n int, err error) { return 0, nil }

            func wrapped(first int,
            	b string) {}

            func pair(a, b int) bool { return a < b }

            func loops(values []int) {
            	for i, v := range values {
            		_, _ = i, v
            	}
            }

            const k = 1

            type S struct {
            	q	int
            }

            type I interface{ M(y int) }

            func TestP(t *testing.T) {}

            func generic[T any](value T) {}
            """)
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        found = [(line.split("\t")[1], line.split("\t")[2]) for line in lines]
        self.assertEqual(found, [("n", "result"), ("b", "parameter"), ("v", "local"),
                                 ("k", "const"), ("q", "field"), ("y", "parameter")])

    def test_shadows_holds_each_file_to_the_names_it_sees(self) -> None:
        self.repository.write("p/p.go", """\
            package p

            func helper() {}

            func uses(helper int) {
            	fixture := 1
            	_ = fixture
            }
            """)
        self.repository.write("p/p_internal_test.go", """\
            package p

            func fixture() {}

            func testUses() {
            	helper, fixture := 1, 2
            	_, _ = helper, fixture
            }
            """)
        self.repository.write("p/p_test.go", """\
            package p_test

            var external = 1

            func TestExternal() {
            	external := 2
            	helper := 3
            	_, _ = external, helper
            }
            """)
        code, lines = self.repository.run("shadows", "--all", "p")
        self.assertEqual(code, 0)
        found = sorted((line.split(":")[0], line.split("\t")[1], line.split("\t")[2]) for line in lines)
        self.assertEqual(found, [("p/p.go", "helper", "func"),
                                 ("p/p_internal_test.go", "fixture", "func"),
                                 ("p/p_internal_test.go", "helper", "func"),
                                 ("p/p_test.go", "external", "var")])

    def test_shadows_keeps_the_sites_on_added_lines(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n")
        self.repository.commit("base")
        self.repository.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n\n"
                              "func b() {\n\thelper := 1\n\t_ = helper\n}\n")
        _, lines = self.repository.run("shadows")
        self.assertEqual(len(lines), 1, lines)
        self.assertTrue(lines[0].startswith("p/p.go:8:2\thelper\tfunc\tb"), lines[0])

    def test_a_missing_directory_or_revision_exits_2(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        self.assertEqual(self.repository.run("takers", "nowhere", "whole")[0], 2)
        self.assertEqual(self.repository.run("phases", "-r", "nosuchrev", "p", "a", "b")[0], 2)


if __name__ == "__main__":
    unittest.main()
