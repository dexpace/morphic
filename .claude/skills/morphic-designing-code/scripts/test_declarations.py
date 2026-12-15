"""Tests for declarations.py: each command over a small Go package in a scratch repository."""

import contextlib
import io
import os
import shutil
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import declarations  # noqa: E402

IDENTITY = {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
            "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid"}

TYPES = """\
package p

type deeper struct {
	deep int
}

type part struct {
	inner int
	deeper
}

type whole struct {
	own int
	part
}

type alias = whole

type chained = alias

func (w whole) method() int { return w.own }

func readsOwn(value whole) int { return value.own }

func readsPart(value *whole) int { return value.inner }

func readsDeep(value whole) int { return value.deep }

func readsPartWhole(value whole) part { return value.part }

func callsMethod(value whole) int { return value.method() }

func viaAlias(value alias) int { return value.own }

func viaChain(value chained) int { return value.own }

func unnamed(whole) {}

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

    def write(self, name: str, text: str | bytes) -> None:
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        if isinstance(text, bytes):
            path.write_bytes(text)
        else:
            path.write_text(textwrap.dedent(text))

    def commit(self, message: str) -> None:
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)

    def base(self, files: dict[str, str]) -> None:
        """Commit files as the base a change is read against, at origin/main."""
        for name, text in files.items():
            self.write(name, text)
        self.commit("base")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def run(self, *argv: str, cwd: str = ".") -> tuple[int, list[str]]:
        out = io.StringIO()
        with contextlib.chdir(self.root / cwd), contextlib.redirect_stdout(out), \
                contextlib.redirect_stderr(io.StringIO()):
            code = declarations.main(list(argv))
        return code, out.getvalue().splitlines()


def sites(lines: list[str]) -> list[tuple[str, str]]:
    """The name and kind of each site names prints."""
    return [(line.split("\t")[1], line.split("\t")[2]) for line in lines]


class MethodCapTest(unittest.TestCase):
    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.repository = Repository(Path(work.name))

    def test_counts_methods_and_each_taker_by_how_it_reads(self) -> None:
        self.repository.write("p/p.go", TYPES)
        code, lines = self.repository.run("method-cap", "p", "whole")
        self.assertEqual(code, 0)
        self.assertEqual(lines[-1], "whole: 1 methods; 9 functions take it, 6 reading a field; "
                         "1 methods of other types take it, 1 reading a field; 8 by the rule")
        readings = {line.split("\t")[2]: line.split("\t")[3] for line in lines[:-1]}
        self.assertEqual(readings, {
            "readsOwn": "own", "readsPart": "from part", "readsDeep": "from part",
            "readsPartWhole": "own", "callsMethod": "no field", "viaAlias": "own", "viaChain": "own",
            "unnamed": "no field", "readsNothing": "no field", "other.takes": "own"})

    def test_a_promoted_field_is_the_shallowest_as_go_selects(self) -> None:
        self.repository.write("w/w.go", """\
            package w

            type C struct{ x int }

            type A struct{ C }

            type B struct{ x int }

            type W struct {
            	A
            	B
            }

            func deep(value W) int { return value.x }
            """)
        _, lines = self.repository.run("method-cap", "w", "W")
        self.assertEqual(lines[0].split("\t")[2:], ["deep", "from B"])

    def test_a_cycle_of_embedded_structs_ends(self) -> None:
        names = "ABCDE"
        text = "package c\n\n" + "".join(
            f"type {name} struct {{\n" + "".join(f"\t{other}\n" for other in names if other != name)
            + f"\t{name.lower()} int\n}}\n\n" for name in names)
        self.repository.write("c/c.go", text + "func f(value A) int { return value.e }\n")
        with mock.patch.object(declarations, "SCAN_TIMEOUT", 60):
            code, lines = self.repository.run("method-cap", "c", "A")
        self.assertEqual(code, 0)
        self.assertEqual(lines[0].split("\t")[2:], ["f", "from E"])

    def test_reads_a_revision_not_the_working_tree(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        self.repository.write("p/q.go", "package p\n\nfunc more(value whole) int { return value.own }\n")
        _, head = self.repository.run("method-cap", "p", "whole")
        _, base = self.repository.run("method-cap", "-r", "HEAD", "p", "whole")
        self.assertIn("10 functions take it", head[-1])
        self.assertIn("9 functions take it", base[-1])
        self.assertTrue(base[0].startswith("p/p.go:"), base[0])

    def test_reads_a_directory_from_the_current_one(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        for argv in (("method-cap", ".", "whole"), ("method-cap", "-r", "HEAD", ".", "whole")):
            with self.subTest(argv=argv):
                code, lines = self.repository.run(*argv, cwd="p")
                self.assertEqual(code, 0)
                self.assertTrue(lines[0].startswith("p/p.go:"), lines[0])

    def test_a_missing_directory_or_revision_exits_2(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        self.assertEqual(self.repository.run("method-cap", "nowhere", "whole")[0], 2)
        self.assertEqual(self.repository.run("phases", "-r", "nosuchrev", "p", "a", "b")[0], 2)


class PhasesTest(unittest.TestCase):
    def test_lists_a_file_mixing_phases_on_a_wrapped_signature(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        repository.write("p/a.go", """\
            package p

            func build(value int,
            	types *Types) {}

            func read(schema *Schema) {}
            """)
        repository.write("p/b.go", "package p\n\nfunc onlyRead(schema *Schema) {}\n")
        repository.write("p/c.go", "package p\n\ntype R struct{}\n\nfunc (r R) method() {}\n")
        repository.write("p/b_test.go", "package p\n\nfunc testBuild(types *Types, schema *Schema) {}\n")
        # A build reading the source beside another build mixes nothing: no read runs alone.
        repository.write("p/d.go", "package p\n\nfunc both(types *Types, schema *Schema) {}\n\n"
                         "func onlyBuild(types *Types) {}\n")
        code, lines = repository.run("phases", "p", "*Types", "*Schema")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["5 free functions", "p/a.go"])


class NamesTest(unittest.TestCase):
    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.repository = Repository(Path(work.name))

    def test_lists_only_one_letter_names_the_change_adds(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nfunc old(x int) {}\n"})
        self.repository.write("p/p.go", """\
            package p

            import "testing"

            type R struct{}

            func old(x int) {}

            func (r R) results() (n int, err error) { return 0, nil }

            func wrapped(first int,
            	b string) {}

            func pair(a, b int) bool { return a < b }

            func trailing(first string, c, d int) {}

            func mixed(e, second int) {}

            func loops(values []int) {
            	for i, v := range values {
            		_, _ = i, v
            	}
            	for j := 0; j < len(values); j++ {
            	}
            	z, err := results()
            	z, w := results()
            	_, _, _ = z, w, err
            }

            const k = 1

            type S struct {
            	q	int
            }

            type I interface{ M(y int) }

            func TestP(t *testing.T) {}

            func helper(t testing.TB, b *testing.B, o *testing.T) {}

            func generic[T any](value T) {}

            func assigns(a, b int) {
            	for _, a = range []int{b} {
            	}
            }

            func greek() {
            	π := 3.14
            	_ = π
            }
            """)
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [
            ("n", "result"), ("b", "parameter"), ("c", "parameter"), ("d", "parameter"),
            ("e", "parameter"), ("v", "local"), ("z", "local"), ("w", "local"), ("k", "const"),
            ("q", "field"), ("y", "parameter"), ("o", "parameter"), ("π", "local")])

    def test_reads_one_line_hunks_new_files_and_untracked_files(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nconst long = 1\n"})
        self.repository.write("p/p.go", "package p\n\nconst long = 1\nconst k = 2\n")
        self.repository.write("p/q.go", "package p\n\nvar m = 1\n")
        self.repository.git("add", "p/q.go")
        self.repository.write("p/r.go", "package p\n\nfunc f(x int) {}\n")
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines],
                         ["p/p.go:4:7", "p/q.go:3:5", "p/r.go:3:8"])

    def test_reads_the_diff_whatever_gits_configuration_says(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})
        self.repository.write("p/p.go", "package p\n\nconst k = 1\n")
        self.repository.write("notes.txt", b"caf\xe9\n")
        self.repository.git("add", "notes.txt")
        for key, value in (("diff.mnemonicPrefix", "true"), ("diff.noprefix", "true"),
                           ("color.diff", "always"), ("diff.relative", "true")):
            environment = {"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": key,
                           "GIT_CONFIG_VALUE_0": value}
            with self.subTest(key=key), mock.patch.dict(os.environ, environment):
                code, lines = self.repository.run("names")
                self.assertEqual(code, 0)
                self.assertEqual(sites(lines), [("k", "const")])

    def test_reads_a_path_git_ends_with_a_tab_or_quotes(self) -> None:
        self.repository.base({"p/a b.go": "package p\n", 'p/q"x.go': "package p\n"})
        self.repository.write("p/a b.go", "package p\n\nvar y int\n")
        self.repository.write('p/q"x.go', "package p\n\nvar k int\n")
        self.repository.write("p/ü.go", "package p\n\nvar u int\n")
        self.repository.git("add", "p/ü.go")
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        self.assertEqual(sorted(sites(lines)), [("k", "var"), ("u", "var"), ("y", "var")])

    def test_a_diff_path_is_read_as_git_spells_it(self) -> None:
        for field, path in (("b/a b.go\t", "b/a b.go"), ('"b/q\\"x.go"', 'b/q"x.go'),
                            ('"b/\\303\\274.go"', "b/ü.go"), ('"b/t\\tab.go"', "b/t\tab.go"),
                            ("b/plain.go", "b/plain.go")):
            with self.subTest(field=field):
                self.assertEqual(declarations.diff_path(field), path)

    def test_a_path_narrows_the_change(self) -> None:
        self.repository.base({"p/p.go": "package p\n", "r/r.go": "package r\n"})
        self.repository.write("p/p.go", "package p\n\nconst k = 1\n")
        self.repository.write("r/r.go", "package r\n\nconst j = 1\n")
        code, lines = self.repository.run("names", "p")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines], ["p/p.go:3:7"])

    def test_all_reads_a_revision_and_needs_it_to(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc f(x int) {}\n")
        self.repository.commit("base")
        self.repository.write("p/p.go", "package p\n\nfunc f(value int) {}\n")
        self.assertEqual(self.repository.run("names", "--all", "p")[1], [])
        code, lines = self.repository.run("names", "-r", "HEAD", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["p/p.go:3:8\tx\tparameter"])
        with self.assertRaises(SystemExit):
            self.repository.run("names", "-r", "HEAD", "p")

    def test_all_lists_every_name_under_a_directory(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc f(x int) {}\n")
        code, lines = self.repository.run("names", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [("x", "parameter")])


class ShadowsTest(unittest.TestCase):
    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.repository = Repository(Path(work.name))

    def found(self, *argv: str) -> list[tuple[str, str, str, str]]:
        code, lines = self.repository.run("shadows", *argv)
        self.assertEqual(code, 0)
        return sorted((line.split(":")[0], *line.split("\t")[1:4]) for line in lines)

    def test_holds_each_file_to_the_names_it_sees(self) -> None:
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
        self.assertEqual(self.found("--all", "p"), [
            ("p/p.go", "helper", "func", "uses"),
            ("p/p_internal_test.go", "fixture", "func", "testUses"),
            ("p/p_internal_test.go", "helper", "func", "testUses"),
            ("p/p_test.go", "external", "var", "TestExternal")])

    def test_reads_every_binding_and_only_bindings(self) -> None:
        self.repository.write("p/p.go", """\
            package p

            type helper struct{}

            func (helper *helper) method() {}

            func fixture() int { return 0 }

            func init() {}

            var handler = func(fixture int) {}

            func walks(values []int) {
            	for fixture, helper := range values {
            		_, _ = fixture, helper
            	}
            	var handler int
            	init := 0
            	fixture, first := 1, 2
            	fixture, second := 3, 4
            	_, _, _, _ = handler, init, first, second
            }

            type callback func(fixture int)

            type reader interface{ read(fixture int) }

            func takesCallback(call func(fixture int)) {}

            func locals() {
            	const helper = 1
            	type fixture int
            	_ = helper
            	for _, handler = range []func(int){} {
            	}
            }
            """)
        self.assertEqual(self.found("--all", "p"), [
            ("p/p.go", "fixture", "func", "-"),
            ("p/p.go", "fixture", "func", "locals"),
            ("p/p.go", "fixture", "func", "walks"),
            ("p/p.go", "fixture", "func", "walks"),
            ("p/p.go", "handler", "var", "walks"),
            ("p/p.go", "helper", "type", "helper.method"),
            ("p/p.go", "helper", "type", "locals"),
            ("p/p.go", "helper", "type", "walks")])

    def test_all_reads_a_revision(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n")
        self.repository.commit("base")
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(value int) {}\n")
        self.assertEqual(self.found("--all", "p"), [])
        self.assertEqual(self.found("-r", "HEAD", "--all", "p"), [("p/p.go", "helper", "func", "a")])

    def test_keeps_the_sites_on_added_lines(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n"})
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n\n"
                              "func b() {\n\thelper := 1\n\t_ = helper\n}\n")
        self.assertEqual(self.found(), [("p/p.go", "helper", "func", "b")])


class ScanProgramTest(unittest.TestCase):
    @unittest.skipUnless(shutil.which("gofmt") and shutil.which("go"), "needs the Go toolchain")
    def test_the_scan_program_is_gofmt_clean_and_vets(self) -> None:
        with tempfile.TemporaryDirectory() as work:
            module = Path(work)
            (module / "go.mod").write_text(declarations.MODULE)
            (module / "main.go").write_text(declarations.SCAN)
            environment = dict(os.environ, GOWORK="off", GOFLAGS="")
            formatted = subprocess.run(["gofmt", "-l", "."], cwd=module, capture_output=True,
                                       text=True, env=environment, check=True)
            vetted = subprocess.run(["go", "vet", "."], cwd=module, capture_output=True,
                                    text=True, env=environment)
        self.assertEqual(formatted.stdout, "")
        self.assertEqual(vetted.returncode, 0, vetted.stderr)


if __name__ == "__main__":
    unittest.main()
