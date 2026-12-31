"""Tests for declarations.py: each command over a small Go package in a scratch repository."""

import contextlib
import io
import os
import re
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

# Who commits a test's fixtures, no commit signed whatever the caller's configuration asks.
IDENTITY = {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
            "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
            "GIT_CONFIG_COUNT": "2", "GIT_CONFIG_KEY_0": "commit.gpgsign",
            "GIT_CONFIG_VALUE_0": "false", "GIT_CONFIG_KEY_1": "core.hooksPath",
            "GIT_CONFIG_VALUE_1": os.devnull}

TYPES = """\
package p

import remote "example.com/remote"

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

type third = chained

func (w whole) method() int { return w.own }

func (value alias) viaAliasMethod() int { return value.own }

func readsOwn(value whole) int { return value.own }

func readsPart(value *whole) int { return value.inner }

func readsDeep(value whole) int { return value.deep }

func readsPartWhole(value whole) part { return value.part }

func callsMethod(value whole) int { return value.method() }

func viaAlias(value alias) int { return value.own }

func viaChain(value chained) int { return value.own }

func viaThird(value third) int { return value.own }

func readsDeeperPart(value whole) deeper { return value.deeper }

func readsLocal(value whole) int {
	local := whole{}
	return local.own
}

func foreign(value remote.whole) int { return value.own }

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
        # Split on newlines alone: splitlines() also ends a line at U+2028, U+2029 and U+0085.
        return code, out.getvalue().split("\n")[:-1]

    def error(self, *argv: str) -> str:
        """What a run that exits 2 writes to standard error."""
        error = io.StringIO()
        with contextlib.chdir(self.root), contextlib.redirect_stdout(io.StringIO()), \
                contextlib.redirect_stderr(error):
            declarations.main(list(argv))
        return error.getvalue()


def sites(lines: list[str]) -> list[tuple[str, str]]:
    """The name and kind of each site names or identifiers prints."""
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
        self.assertEqual(lines[-1], "whole: 2 methods; 12 functions take it, 8 reading a field; "
                         "1 methods of other types take it, 1 reading a field; 11 by the rule")
        readings = {line.split("\t")[2]: line.split("\t")[3] for line in lines[:-1]}
        # Another package's whole is no taker, nor is a local's field read the parameter's.
        self.assertEqual(readings, {
            "readsOwn": "own", "readsPart": "from part", "readsDeep": "from part",
            "readsPartWhole": "own", "callsMethod": "no field", "viaAlias": "own",
            "viaChain": "own", "viaThird": "own", "readsDeeperPart": "from part",
            "readsLocal": "no field",
            "unnamed": "no field", "readsNothing": "no field", "other.takes": "own"})

    def test_a_field_read_through_parentheses_or_a_dereference_counts(self) -> None:
        self.repository.write("r/r.go", """\
            package r

            type T struct{ own int }

            func parenthesized(value T) int { return (value).own }

            func dereferenced(value *T) int { return (*value).own }

            func none(value T) int { return 0 }

            func fromCall(value T) int { return copied(value).own }
            """)
        _, lines = self.repository.run("method-cap", "r", "T")
        readings = {line.split("\t")[2]: line.split("\t")[3] for line in lines[:-1]}
        # A field of what a call returns is not read on the parameter it takes.
        self.assertEqual(readings, {"parenthesized": "own", "dereferenced": "own",
                                    "none": "no field", "fromCall": "no field"})

    def test_an_alias_given_as_the_type_counts_the_type_it_names(self) -> None:
        self.repository.write("p/p.go", TYPES)
        _, named = self.repository.run("method-cap", "p", "whole")
        _, aliased = self.repository.run("method-cap", "p", "third")
        self.assertEqual(aliased[-1], named[-1].replace("whole:", "third:", 1))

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

    def test_a_field_promoted_through_an_embedded_alias_is_read_from_it(self) -> None:
        self.repository.write("a/a.go", """\
            package a

            type part struct{ x int }

            type inner = part

            type whole struct{ inner }

            type middle struct{ inner }

            type outer struct{ middle }

            func viaAlias(value whole) int { return value.x }

            func viaDeepAlias(value outer) int { return value.x }
            """)
        code, lines = self.repository.run("method-cap", "a", "whole", "outer")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[2:] for line in lines if "\t" in line],
                         [["viaAlias", "from inner"], ["viaDeepAlias", "from middle"]])
        self.assertTrue(lines[1].endswith("; 1 by the rule"), lines[1])

    def test_a_function_declared_without_a_body_takes_the_type_and_reads_nothing(self) -> None:
        # An assembly-backed function is declared without a body, which the scan must not walk.
        self.repository.write("b/b.go", "package b\n\ntype whole struct{ own int }\n\n"
                              "func external(value whole) int\n")
        code, lines = self.repository.run("method-cap", "b", "whole")
        self.assertEqual(code, 0)
        self.assertEqual(lines[0].split("\t")[2:], ["external", "no field"])

    def test_embeddings_and_aliases_are_followed_sixteen_deep(self) -> None:
        # S0 embeds S1 and so on to S17, S16 and S17 holding a field each, and A1 to A17 name S0
        # through as many aliases.
        self.repository.write("e/e.go", "package e\n\n" + "".join(
            f"type S{depth} struct {{\n\tS{depth + 1}\n\tfield{depth} int\n}}\n\n"
            for depth in range(17)) + "type S17 struct{ field17 int }\n\ntype A1 = S0\n\n"
            + "".join(f"type A{hop + 1} = A{hop}\n\n" for hop in range(1, 17))
            + "func sixteen(value S0) int { return value.field16 }\n\n"
            "func seventeen(value S0) int { return value.field17 }\n\n"
            "func alias16(value A16) int { return value.field0 }\n\n"
            "func alias17(value A17) int { return value.field0 }\n")
        code, lines = self.repository.run("method-cap", "e", "A16")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[2:] for line in lines[:-1]],
                         [["sixteen", "from S1"], ["seventeen", "no field"], ["alias16", "own"]])
        self.assertEqual(self.repository.run("method-cap", "e", "A17"), (2, []))

    def test_a_field_of_a_struct_defined_elsewhere_is_no_field(self) -> None:
        # The limit the docstring states: only a struct DIR's files write out has its fields read.
        self.repository.write("d/d.go", """\
            package d

            import "example.com/remote"

            type A struct{ own int }

            type B A

            type C struct{ remote.Part }

            func defined(value B) int { return value.own }

            func imported(value C) int { return value.Inner }
            """)
        _, lines = self.repository.run("method-cap", "d", "B", "C")
        self.assertEqual([line.split("\t")[2:] for line in lines if "\t" in line],
                         [["defined", "no field"], ["imported", "no field"]])

    def test_reads_a_path_holding_a_unicode_line_end_whole(self) -> None:
        self.repository.write("u/a\u2028b.go", "package u\n\ntype T struct{ x int }\n\n"
                              "func f(value T) int { return value.x }\n")
        code, lines = self.repository.run("method-cap", "u", "T")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["u/a\u2028b.go:5\tT\tf\town",
                                 "T: 0 methods; 1 functions take it, 1 reading a field; "
                                 "0 methods of other types take it, 0 reading a field; "
                                 "1 by the rule"])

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
        self.repository.write("p/q.go",
                              "package p\n\nfunc more(value whole) int { return value.own }\n")
        _, head = self.repository.run("method-cap", "p", "whole")
        _, base = self.repository.run("method-cap", "-r", "HEAD", "p", "whole")
        self.assertIn("13 functions take it", head[-1])
        self.assertIn("12 functions take it", base[-1])
        self.assertTrue(base[0].startswith("p/p.go:"), base[0])

    def test_reads_a_directory_from_the_current_one(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        for argv in (("method-cap", ".", "whole"), ("method-cap", "-r", "HEAD", ".", "whole")):
            with self.subTest(argv=argv):
                code, lines = self.repository.run(*argv, cwd="p")
                self.assertEqual(code, 0)
                self.assertTrue(lines[0].startswith("p/p.go:"), lines[0])

    def test_a_type_naming_no_type_the_directory_declares_exits_2(self) -> None:
        self.repository.write("p/p.go", TYPES + "\ntype kinds = remote.Kinds\n\ntype list = []whole\n"
                              "\ntype viaKinds = kinds\n")
        for name in ("kinds", "list", "viaKinds", "Nope"):
            with self.subTest(name=name):
                self.assertEqual(self.repository.run("method-cap", "p", name), (2, []))
                self.assertEqual(self.repository.run("method-cap", "p", "whole", name), (2, []))
        self.assertEqual(self.repository.run("method-cap", "p", "whole")[0], 0)
        # The scan program's own message, without the exit status line go run adds after it.
        self.assertEqual(self.repository.error("method-cap", "p", "Nope"),
                         "declarations: scan: Nope names no type its directory declares\n")

    def test_a_missing_directory_or_revision_exits_2(self) -> None:
        self.repository.write("p/p.go", TYPES)
        self.repository.commit("base")
        self.assertEqual(self.repository.run("method-cap", "nowhere", "whole")[0], 2)
        self.assertEqual(self.repository.error("method-cap", "nowhere", "whole"),
                         "declarations: nowhere is no directory\n")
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
        repository.write("p/b_test.go",
                         "package p\n\nfunc testBuild(types *Types, schema *Schema) {}\n")
        # A build reading the source beside another build mixes nothing: no read runs alone.
        repository.write("p/d.go", "package p\n\nfunc both(types *Types, schema *Schema) {}\n\n"
                         "func onlyBuild(types *Types) {}\n")
        code, lines = repository.run("phases", "p", "*Types", "*Schema")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["5 free functions", "p/a.go"])

    def test_a_marker_written_in_no_parameter_type_exits_2(self) -> None:
        # A marker is type text, never a pattern: one naming nothing, one escaped as a regular
        # expression or one of two matching leaves no file listed, which would read as no file
        # mixing phases, so the run fails. An empty marker matches every type, and a read equal
        # to the build is never reached.
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        repository.write("p/a.go", "package p\n\nfunc build(types *Types) {}\n\n"
                         "func read(schema *Schema) {}\n")
        for build, read, wrong in (("NoSuchType", "*Schema", "NoSuchType"),
                                   ("\\*Types", "\\*Schema", "\\*Types"),
                                   ("*Types", "*Nothing", "*Nothing")):
            with self.subTest(build=build, read=read):
                self.assertEqual(repository.run("phases", "p", build, read), (2, []))
                self.assertEqual(
                    repository.error("phases", "p", build, read),
                    f"declarations: scan: {wrong} is written in no parameter type its directory's "
                    "functions take\n")
        for build, read in (("", "*Schema"), ("*Types", ""), ("*Types", "*Types")):
            with self.subTest(build=build, read=read):
                self.assertEqual(repository.run("phases", "p", build, read), (2, []))
                self.assertEqual(repository.error("phases", "p", build, read),
                                 "declarations: scan: phases takes two markers, distinct and not "
                                 "empty\n")
        self.assertEqual(repository.run("phases", "p", "*Types", "*Schema"),
                         (0, ["2 free functions", "p/a.go"]))
        # A read marker every function taking it also takes the build beside is written all the
        # same, so the run lists no file and exits 0.
        repository.write("p/a.go", "package p\n\nfunc both(types *Types, schema *Schema) {}\n")
        self.assertEqual(repository.run("phases", "p", "*Types", "*Schema"),
                         (0, ["1 free functions"]))
        # A marker is matched within one parameter's type, never across two.
        self.assertEqual(repository.run("phases", "p", "*Types, *Schema", "*Schema"), (2, []))
        self.assertEqual(repository.error("phases", "p", "*Types, *Schema", "*Schema"),
                         "declarations: scan: *Types, *Schema is written in no parameter type its "
                         "directory's functions take\n")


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

            func pairResults() (g, h int) { return 0, 0 }

            func triple(a, b, c int) {}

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

            func FuzzP(f *testing.F) {}

            func TestMain(m *testing.M) {}

            func generic[T any](value T) {}

            func assigns(a, b int) {
            	for _, a = range []int{b} {
            	}
            }

            func greek() {
            	π := 3.14
            	_ = π
            }

            var _ = 1

            func blank(_ int) {}

            func counts(values []int) {
            	for i, n := 0, len(values); i < n; i++ {
            	}
            L:
            	for range values {
            		break L
            	}
            }

            func f() {}

            func (r R) m() {}

            type T int
            """)
        self.repository.write("p/imports.go", """\
            package p

            import (
            	j "strings"
            	. "fmt"
            	_ "os"
            )
            """)
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [
            ("j", "import"), ("R", "type"), ("n", "result"), ("b", "parameter"),
            ("g", "result"), ("h", "result"), ("a", "parameter"), ("b", "parameter"),
            ("c", "parameter"), ("c", "parameter"), ("d", "parameter"), ("e", "parameter"), ("v", "local"),
            ("z", "local"), ("w", "local"), ("k", "const"), ("S", "type"), ("q", "field"),
            ("I", "type"), ("M", "method"), ("y", "parameter"), ("o", "parameter"),
            ("π", "local"), ("n", "local"), ("L", "label"), ("f", "func"), ("m", "method"),
            ("T", "type")])

    def test_reads_one_line_hunks_new_files_and_untracked_files(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nconst long = 1\n"})
        self.repository.write("p/p.go", "package p\n\nconst long = 1\nconst k = 2\n")
        self.repository.write("p/q.go", "package p\n\nvar m = 1\n")
        self.repository.git("add", "p/q.go")
        self.repository.write("p/r.go", "package p\n\nfunc use(x int) {}\n")
        code, lines = self.repository.run("names")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines],
                         ["p/p.go:4:7", "p/q.go:3:5", "p/r.go:3:10"])

    def test_a_line_directive_moves_no_site(self) -> None:
        # A //line comment gives the lines after it another file's name and numbers, as a generator
        # writes them, where the change and every printed site are of the file itself.
        start = "package p\n\nfunc helper() {}\n\ntype T struct{}\n\n//line gen.y:900\n"
        self.repository.base({"p/p.go": start})
        self.repository.write("p/p.go", start + "func use(x T, helper int) {}\n")
        for argv, line in ((("names",), "p/p.go:8:10\tx\tparameter"),
                           (("shadows",), "p/p.go:8:15\thelper\tfunc\tuse"),
                           (("shadows", "--all", "p"), "p/p.go:8:15\thelper\tfunc\tuse"),
                           (("method-cap", "p", "T"), "p/p.go:8\tT\tuse\tno field")):
            with self.subTest(argv=argv):
                code, lines = self.repository.run(*argv)
                self.assertEqual((code, lines[:1]), (0, [line]))
        self.assertEqual(self.repository.run("names", "--all", "p")[1],
                         ["p/p.go:5:6\tT\ttype", "p/p.go:8:10\tx\tparameter"])

    def test_reads_a_committed_change_against_origin_main(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})
        self.repository.write("p/p.go", "package p\n\nconst k = 1\n")
        self.repository.commit("change")
        self.assertEqual(self.repository.run("names"), (0, ["p/p.go:3:7\tk\tconst"]))
        self.assertEqual(self.repository.run("names", "-b", "HEAD"), (0, []))

    def test_a_repository_diff_setting_moves_no_added_line(self) -> None:
        # A repository's diff.indentHeuristic=false places this inserted function's lines at 14 and
        # 18, where the heuristic, which the scan pins, places them at 13 and 14.
        def functions(*names: str) -> str:
            return "package p\n" + "".join(
                f"\nfunc a() {{\n\t{name} := 1\n\t_ = {name}\n}}\n" for name in names)

        self.repository.base({"p/f.go": functions("x", "c", "x")})
        self.repository.write("p/f.go", functions("x", "c", "c", "x"))
        added = (0, ["p/f.go:13:6\ta\tfunc", "p/f.go:14:2\tc\tlocal"])
        self.assertEqual(self.repository.run("names"), added)
        self.repository.git("config", "diff.indentHeuristic", "false")
        self.assertEqual(self.repository.run("names"), added)

    def test_a_file_renamed_into_a_path_is_read_by_its_rename(self) -> None:
        renamed = "package a\n\nvar x = 1\n" + "".join(f"// line {n}\n" for n in range(30))
        self.repository.base({"a/moved.go": renamed, "b/b.go": "package b\n"})
        self.repository.git("mv", "a/moved.go", "b/moved.go")
        self.repository.write("b/moved.go", renamed + "var k = 1\n")
        for argv in (("names",), ("names", "b")):
            with self.subTest(argv=argv):
                self.assertEqual(self.repository.run(*argv), (0, ["b/moved.go:34:5\tk\tvar"]))
        self.assertEqual(self.repository.run("names", "a"), (0, []))

    def test_a_rename_is_read_against_the_merge_base_not_a_later_main(self) -> None:
        body = ("package p\n\nfunc F() {\n\ta := 1\n\t_ = a\n}\n"
                + "".join(f"// line {n}\n" for n in range(30)))
        self.repository.base({"p/old.go": body})
        fork = self.repository.git("rev-parse", "HEAD").strip()
        self.repository.git("mv", "p/old.go", "p/new.go")
        self.repository.write("p/new.go", body + "\nfunc later() {\n\tb := 2\n\t_ = b\n}\n")
        self.repository.commit("rename")
        # main rewrites old.go after the change left it, so only the merge base shows the rename.
        self.repository.git("checkout", "-q", "-b", "later", fork)
        self.repository.write("p/old.go", "package p\n\nvar z = 0\n")
        self.repository.commit("rewrite")
        self.repository.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repository.git("checkout", "-q", "main")
        self.assertEqual(self.repository.run("names"), (0, ["p/new.go:39:2\tb\tlocal"]))

    def test_a_revision_whose_tree_leaves_its_directory_exits_2(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})

        def written(*args: str, data: str) -> str:
            return subprocess.run(["git", *args], cwd=self.repository.root, input=data,
                                  env=dict(os.environ, **IDENTITY), capture_output=True,
                                  text=True, check=True).stdout.strip()

        blob = written("hash-object", "-w", "--stdin", data="package p\n\nvar x = 1\n")
        inner = written("mktree", data=f"100644 blob {blob}\tescaped.go\n")
        outer = written("mktree", data=f"040000 tree {inner}\t..\n")
        commit = written("commit-tree", outer, "-m", "escape", data="")
        holder = tempfile.TemporaryDirectory()
        self.addCleanup(holder.cleanup)
        scratch = Path(holder.name)
        with mock.patch.object(tempfile, "tempdir", str(scratch)):
            self.assertEqual(self.repository.run("names", "--all", "-r", commit, "."), (2, []))
            self.assertIn("leaves", self.repository.error("names", "--all", "-r", commit, "."))
        self.assertEqual([path.name for path in scratch.rglob("*.go")], [])

    def test_a_path_narrows_the_change(self) -> None:
        # pp shares p's first letter, and is no path under it.
        self.repository.base({"p/p.go": "package p\n", "r/r.go": "package r\n",
                              "pp/pp.go": "package pp\n"})
        self.repository.write("p/p.go", "package p\n\nconst k = 1\n")
        self.repository.write("r/r.go", "package r\n\nconst j = 1\n")
        self.repository.write("pp/pp.go", "package pp\n\nconst q = 1\n")
        self.repository.write("r/untracked.go", "package r\n\nconst u = 1\n")
        code, lines = self.repository.run("names", "p")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines], ["p/p.go:3:7"])
        code, lines = self.repository.run("names", ".")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines],
                         ["p/p.go:3:7", "pp/pp.go:3:7", "r/r.go:3:7", "r/untracked.go:3:7"])

    def test_a_path_that_is_no_file_or_directory_exits_2(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nfunc f(x int) {}\n"})
        for argv in (("names", "nowhere"), ("shadows", "nowhere"), ("names", "--all", "nowhere"),
                     ("names", "-r", "HEAD", "--all", "nowhere"),
                     ("shadows", "-r", "HEAD", "--all", "p", "nowhere")):
            with self.subTest(argv=argv):
                self.assertEqual(self.repository.run(*argv), (2, []))
        self.assertEqual(self.repository.error("names", "-r", "HEAD", "--all", "nowhere"),
                         "declarations: nowhere is no file or directory at HEAD\n")
        self.assertEqual(self.repository.error("names", "nowhere"),
                         "declarations: nowhere is no file or directory\n")

    def test_a_revision_writes_no_symbolic_link(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc f(x int) {}\n")
        (self.repository.root / "p" / "link.go").symlink_to("p.go")
        self.repository.commit("base")
        self.assertEqual(self.repository.run("names", "-r", "HEAD", "--all", "p"),
                         (0, ["p/p.go:3:6\tf\tfunc", "p/p.go:3:8\tx\tparameter"]))

    def test_all_reads_a_revision_and_needs_it_to(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc use(x int) {}\n")
        self.repository.commit("base")
        self.repository.write("p/p.go", "package p\n\nfunc use(value int) {}\n")
        self.assertEqual(self.repository.run("names", "--all", "p")[1], [])
        code, lines = self.repository.run("names", "-r", "HEAD", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["p/p.go:3:10\tx\tparameter"])
        with self.assertRaises(SystemExit):
            self.repository.run("names", "-r", "HEAD", "p")
        with self.assertRaises(SystemExit):
            self.repository.run("names", "-b", "HEAD", "--all", "p")

    def test_all_reads_every_path_at_a_revision(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc use(x int) {}\n")
        self.repository.write("r/r.go", "package r\n\nfunc get(y int) {}\n")
        self.repository.commit("base")
        code, lines = self.repository.run("names", "-r", "HEAD", "--all", "p", "r")
        self.assertEqual(code, 0)
        self.assertEqual(lines, ["p/p.go:3:10\tx\tparameter", "r/r.go:3:10\ty\tparameter"])

    def test_all_lists_every_name_in_a_directorys_go_files(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc f(x int) {}\n")
        # Neither a file of another kind nor a directory named as a .go file is read.
        self.repository.write("p/notes.txt", "x y z\n")
        self.repository.write("p/q.go/inner.go", "package q\n\nvar k = 1\n")
        code, lines = self.repository.run("names", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [("f", "func"), ("x", "parameter")])

    def test_identifiers_declaration_kinds(self) -> None:
        # Each position where the Go specification lets a name be declared, an embedded field aside,
        # as it is named by its type. A one-letter name is listed but where Go's convention is one: a
        # receiver, a type parameter, a counter, a leading pair of parameters and a testing parameter.
        self.repository.base({"p/p.go": "package p\n\nvar before int\n"})
        self.repository.write("p/p.go", """\
            package p

            import (
            	. "errors"
            	formatting "fmt"
            )

            var before int

            const (
            	ruleKey = "a"
            	_ = iota
            )

            var (
            	ErrMissing = New("missing")
            )

            var x int

            type Alias = int

            type Generic[Param any] = Set[Param]

            type Box[T any] struct{}

            type Reader[Element any] interface {
            	Read(document string,
            		limit int) (count int, err error)
            }

            type Options struct {
            	Pretty, Strict bool
            	Nested struct{ Depth int }
            	Reader[int]
            }

            type Handler func(request string) (response string)

            func Map[Input, Output any](first, second Input) {}

            func (set *Set[Item]) Add(tb testing.TB, t *testing.T) {}

            func (pair Pair[Left, Right]) Swap() {}

            func (wrapped *(Set[Inner])) Parenthesized() {}

            func (*Set[Unbound]) Unnamed() {}

            func (s *Set[T]) One() {}

            func Identity[T any](value T) {}

            func (options Options) Apply(a, b int) {
            	var declared, other int
            	const local = 1
            	type inner struct{}
            	for index := 0; index < a; index++ {
            	}
            	for position, value := range []int{b} {
            		_, _ = position, value
            	}
            	for i := range 2 {
            		_ = i
            	}
            	for i := 0; i < 1; i++ {
            	}
            	for _, element := range []int{b} {
            		_ = element
            	}
            	if found, ok := lookup(); ok {
            		_ = found
            	}
            	switch chosen := a; typed := any(chosen).(type) {
            	default:
            		_ = typed
            	}
            	select {
            	case message := <-channel:
            		_ = message
            	}
            	closure := func(argument int) (result int) { return argument }
            retry:
            	formatting.Println()
            	goto retry
            }
            """)
        code, lines = self.repository.run("identifiers")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [
            ("formatting", "import"), ("ruleKey", "const"), ("ErrMissing", "var"),
            ("x", "var"), ("Alias", "type"), ("Generic", "type"), ("Param", "type parameter"),
            ("Box", "type"), ("Reader", "type"), ("Element", "type parameter"),
            ("Read", "method"), ("document", "parameter"), ("limit", "parameter"),
            ("count", "result"), ("err", "result"), ("Options", "type"), ("Pretty", "field"),
            ("Strict", "field"), ("Nested", "field"), ("Depth", "field"), ("Handler", "type"),
            ("request", "parameter"), ("response", "result"), ("Map", "func"),
            ("Input", "type parameter"), ("Output", "type parameter"), ("first", "parameter"),
            ("second", "parameter"), ("set", "receiver"), ("Item", "type parameter"),
            ("Add", "method"), ("tb", "parameter"), ("pair", "receiver"),
            ("Left", "type parameter"), ("Right", "type parameter"), ("Swap", "method"),
            ("wrapped", "receiver"), ("Inner", "type parameter"), ("Parenthesized", "method"),
            ("Unbound", "type parameter"), ("Unnamed", "method"), ("One", "method"),
            ("Identity", "func"), ("value", "parameter"),
            ("options", "receiver"), ("Apply", "method"), ("declared", "var"), ("other", "var"),
            ("local", "const"), ("inner", "type"), ("index", "local"), ("position", "local"),
            ("value", "local"), ("element", "local"), ("found", "local"), ("ok", "local"), ("chosen", "local"),
            ("typed", "local"), ("message", "local"), ("closure", "local"),
            ("argument", "parameter"), ("result", "result"), ("retry", "label"),
        ])

    def test_identifiers_revision_directory(self) -> None:
        self.repository.base({"p/p.go": "package p\n\nfunc first() {}\n"})
        self.repository.write("p/p.go", "package p\n\nfunc second() {}\n")
        code, lines = self.repository.run("identifiers", "-r", "HEAD", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual(sites(lines), [("first", "func")])
        with self.assertRaises(SystemExit):
            self.repository.run("identifiers", "-r", "HEAD", "p")

    def test_symbolic_link_out_of_the_repository(self) -> None:
        # A link is no source in the working tree, committed or not, as it is none at a revision.
        root = self.repository.root / "repository"
        root.mkdir()
        (self.repository.root / "outside.go").write_text("package p\n\nfunc outside(z int) {}\n")
        (self.repository.root / "outside.txt").write_text("no Go\n")
        repository = Repository(root)
        repository.base({"p/p.go": "package p\n\nvar z int\n\nfunc inside(x int) {}\n"})
        (root / "p" / "committed.go").symlink_to("../../outside.txt")
        repository.commit("link")
        (root / "p" / "untracked.go").symlink_to("../../outside.go")
        inside = [("z", "var"), ("inside", "func"), ("x", "parameter")]
        self.assertEqual(repository.run("identifiers"), (0, []))
        for revision in ([], ["-r", "HEAD"]):
            code, lines = repository.run("identifiers", *revision, "--all", "p")
            self.assertEqual((code, sites(lines)), (0, inside))
            self.assertEqual(repository.run("shadows", *revision, "--all", "p"), (0, []))
        self.assertEqual(repository.run("phases", "p", "int", "string")[0], 2)
        self.assertEqual(repository.run("identifiers", "--all", "p/untracked.go")[0], 2)

    def test_a_path_outside_the_repository_or_no_path_with_all_is_refused(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})
        self.assertEqual(self.repository.run("names", "..")[0], 2)
        with self.assertRaises(SystemExit):
            self.repository.run("names", "--all")

    def test_a_failing_git_command_is_named_by_its_subcommand(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})
        error = self.repository.error("names", "-b", "nosuchref")
        self.assertTrue(error.startswith("declarations: git diff-index: "), error)

    def owned_by_another(self, settings: bytes, environment: dict[str, str]) -> tuple[int, list[str]]:
        """names over a change in a repository uid 65534 owns, the caller's global configuration
        holding settings and its environment adding environment."""
        self.repository.base({"p/p.go": "package p\n"})
        self.repository.write("p/p.go", "package p\n\nconst k = 1\n")
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        Path(home.name, ".gitconfig").write_bytes(settings)
        for path in [self.repository.root, *self.repository.root.rglob("*")]:
            os.lchown(path, 65534, 65534)
        declarations.safe_directories.cache_clear()
        self.addCleanup(declarations.safe_directories.cache_clear)
        settings = str(Path(home.name, ".gitconfig"))
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": settings, "GIT_CONFIG_NOSYSTEM": "1",
                                          **environment}):
            return self.repository.run("names")

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0,
                         "needs root to give the repository another owner")
    def test_a_repository_another_user_owns_is_read_where_the_caller_marks_it_safe(self) -> None:
        root = str(self.repository.root).encode()
        code, lines = self.owned_by_another(b"[safe]\n\tdirectory = " + root + b"\n", {})
        self.assertEqual((code, sites(lines)), (0, [("k", "const")]))

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0,
                         "needs root to give the repository another owner")
    def test_a_safe_directory_set_for_the_command_is_carried(self) -> None:
        code, lines = self.owned_by_another(b"", {"GIT_CONFIG_COUNT": "1",
                                                  "GIT_CONFIG_KEY_0": "safe.directory",
                                                  "GIT_CONFIG_VALUE_0": str(self.repository.root)})
        self.assertEqual((code, sites(lines)), (0, [("k", "const")]))

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0,
                         "needs root to give the repository another owner")
    def test_an_empty_safe_directory_empties_the_list_as_git_reads_it(self) -> None:
        root = str(self.repository.root).encode()
        code, _ = self.owned_by_another(
            b"[safe]\n\tdirectory = " + root + b"\n\tdirectory =\n", {})
        self.assertEqual(code, 2)

    def test_safe_directories_are_read_in_scope_order_byte_for_byte(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        settings = Path(work.name, "global")
        settings.write_bytes(b"[safe]\n\tdirectory = /a\n\tdirectory =\n\tdirectory = /b\n")
        unusual = os.fsdecode(b"/caf\xe9")
        environment = {"GIT_CONFIG_GLOBAL": str(settings), "GIT_CONFIG_NOSYSTEM": "1",
                       "GIT_CONFIG_COUNT": "2", "GIT_CONFIG_KEY_0": "safe.directory",
                       "GIT_CONFIG_VALUE_0": "/c", "GIT_CONFIG_KEY_1": "safe.directory",
                       "GIT_CONFIG_VALUE_1": unusual}
        declarations.safe_directories.cache_clear()
        self.addCleanup(declarations.safe_directories.cache_clear)
        with mock.patch.dict(os.environ, environment):
            self.assertEqual(declarations.safe_directories(), ("/b", "/c", unusual))

    def test_ignored_untracked_files_are_not_read(self) -> None:
        self.repository.base({"p/p.go": "package p\n", ".gitignore": "ignored.go\n"})
        self.repository.write("p/ignored.go", "package p\n\nvar k = 1\n")
        self.assertEqual(self.repository.run("names"), (0, []))

    def test_an_untracked_file_is_read_to_its_last_line_and_a_dangling_link_is_passed(self) -> None:
        # A file whose last line ends in no newline still has that line, and a link to no file,
        # which git lists as untracked, holds nothing to read.
        self.repository.base({"p/p.go": "package p\n"})
        self.repository.write("p/last.go", b"package p\n\nconst k = 1")
        (self.repository.root / "p" / "dangling.go").symlink_to("nowhere.go")
        self.assertEqual(self.repository.run("names"), (0, ["p/last.go:3:7\tk\tconst"]))

    def test_an_untracked_files_first_line_is_read(self) -> None:
        self.repository.base({"p/p.go": "package p\n"})
        self.repository.write("p/one.go", "package p; var y = 1\n")
        self.assertEqual(self.repository.run("names"), (0, ["p/one.go:1:16\ty\tvar"]))

    def test_a_link_become_a_file_is_read(self) -> None:
        # git reports a committed link replaced by a regular file as a type change, T, not M.
        self.repository.write("p/p.go", "package p\n")
        (self.repository.root / "p" / "link.go").symlink_to("p.go")
        self.repository.base({})
        (self.repository.root / "p" / "link.go").unlink()
        self.repository.write("p/link.go", "package p\n\nvar z = 1\n")
        self.assertEqual(self.repository.run("names"), (0, ["p/link.go:3:5\tz\tvar"]))


# A value for each configuration key that would change how git reads a change if it reached git;
# a <...> in a key names the fixture's driver, sweep. Every other key git documents takes "1": the
# script sets the caller's configuration aside, so no value reaches git, whatever it holds.
VALUES = {
    "color.diff": "always", "color.ui": "always", "core.quotePath": "false",
    "core.attributesFile": "{attributes}", "core.excludesFile": "{excludes}",
    "core.autocrlf": "true", "filter.<driver>.clean": "{clean}", "filter.<driver>.required": "true",
    "filter.user.clean": "{clean}",
    "diff.<driver>.binary": "true", "diff.<driver>.cachetextconv": "true",
    "diff.<driver>.command": "{external}", "diff.<driver>.textconv": "sort",
    "diff.<driver>.wordRegex": ".", "diff.<driver>.xfuncname": ".*",
    "diff.algorithm": "patience", "diff.autoRefreshIndex": "false", "diff.colorMoved": "plain",
    "diff.colorMovedWS": "allow-indentation-change", "diff.context": "9", "diff.dirstat": "lines",
    "diff.external": "{external}", "diff.ignoreSubmodules": "all",
    "diff.indentHeuristic": "false", "diff.interHunkContext": "5", "diff.mnemonicPrefix": "true",
    "diff.noprefix": "true", "diff.orderFile": "{order}", "diff.relative": "true",
    "diff.renameLimit": "1", "diff.renames": "false", "diff.suppressBlankEmpty": "true",
    "diff.wordRegex": ".", "diff.wsErrorHighlight": "all",
    "diff.srcPrefix": "x/", "diff.dstPrefix": "y/"}

# What a user's or the system's configuration file would hold to change the reading: among it,
# the filter the repository's own attributes name and its own configuration leaves undefined.
CONFIGURATION = """\
[diff]
	renameLimit = 1
	context = 3
[core]
	attributesFile = {attributes}
	excludesFile = {excludes}
[filter "sweep"]
	clean = {clean}
[filter "user"]
	clean = {clean}
"""


def documented_keys() -> list[str]:
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


def every_key(paths: dict[str, str]) -> dict[str, str]:
    """GIT_CONFIG_COUNT and its pairs setting every documented key and every key VALUES gives."""
    values = {key.replace("<driver>", "sweep"): value.format(**paths)
              for key, value in VALUES.items()}
    for key in documented_keys():
        values.setdefault(key, "1")
    environment = {"GIT_CONFIG_COUNT": str(len(values))}
    for index, (key, value) in enumerate(sorted(values.items())):
        environment[f"GIT_CONFIG_KEY_{index}"] = key
        environment[f"GIT_CONFIG_VALUE_{index}"] = value
    return environment


# A file renamed with one line added, whose untouched lines name one letter and a shadow.
RENAMED = "package p\n\nvar b = 1\n\nfunc h(helper int) {}\n" + "".join(
    f"// line {number}\n" for number in range(30))


class IsolationSweepTest(unittest.TestCase):
    """names, shadows and method-cap read a change, or a revision, alike whatever configuration or
    environment the caller's git and go would read: every key git documents, the user's, the
    system's and the XDG configuration and attributes, git's diff variables and go's settings."""

    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        folder = Path(work.name)
        (folder / "repository").mkdir()
        self.repository = Repository(folder / "repository")
        external = folder / "external.sh"
        external.write_text("#!/bin/sh\necho '@@ -1 +1,99 @@'\n")
        external.chmod(0o755)
        (folder / "order").write_text("p/u.go\np/s.go\np/p.go\n")
        (folder / "attributes").write_text("*.go filter=sweep\n*_x.go export-ignore\n")
        (folder / "excludes").write_text("*.go\n")
        (folder / "goenv").write_text("GOFLAGS=-toolexec=/bin/false\n")
        (folder / "work").mkdir()
        (folder / "work" / "go.work").write_text("go 1.24\n\nuse ./nowhere\n")
        caches = subprocess.run(["go", "env", "GOCACHE", "GOPATH"], capture_output=True,
                                text=True, check=True).stdout.split("\n")
        # The directory a row's temporary directories are made in, where a row sets one.
        self.tempdirs = {"go.work above the scan": str(folder / "work")}
        self.paths = {"external": str(external), "order": str(folder / "order"),
                      "attributes": str(folder / "attributes"),
                      "excludes": str(folder / "excludes"), "clean": "sed 1,2d"}
        configuration = CONFIGURATION.format(**self.paths)
        (folder / "global").write_text(configuration)
        (folder / "home").mkdir()
        (folder / "home" / ".gitconfig").write_text(configuration)
        (folder / "xdg" / "git").mkdir(parents=True)
        (folder / "xdg" / "git" / "config").write_text(configuration)
        (folder / "xdg" / "git" / "attributes").write_text("*.go filter=sweep\n")
        (folder / "xdg" / "git" / "ignore").write_text("*.go\n")
        (folder / "xdg" / "go").mkdir()
        (folder / "xdg" / "go" / "env").write_text("GOFLAGS=-toolexec=/bin/false\n")
        self.environments = {
            "every documented key": every_key(self.paths),
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS":
                                      "'diff.renamelimit'='1' 'diff.context'='3'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home")},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIFF_OPTS": {"GIT_DIFF_OPTS": "--unified=3"},
            "GIT_EXTERNAL_DIFF": {"GIT_EXTERNAL_DIFF": str(external)},
            "GOENV": {"GOENV": str(folder / "goenv")},
            "GOFLAGS": {"GOFLAGS": "-toolexec=/bin/false"},
            "GOOS": {"GOOS": "plan9"},
            "go.work above the scan": {},
            "caches named, HOME empty": {"HOME": "", "XDG_CACHE_HOME": "", "GOCACHE": caches[0],
                                         "GOPATH": caches[1]}}
        self.repository.base({
            "p/p.go": "package p\n\nfunc helper() {}\n\nvar keep1 = 1\nvar a = 2\nvar keep2 = 3\n",
            "p/r.go": RENAMED, "p/t.go": RENAMED.replace("var b", "var c"),
            "p/a b.go": "package p\n", "d/q.go": "package d\n",
            "m/m.go": "package m\n\ntype T struct{}\n\nfunc (value T) one() {}\n",
            "m/m_x.go": "package m\n\nfunc (value T) two() {}\n",
            "m/.gitattributes": "*_x.go export-ignore\n"})
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nvar x = 1\nvar a = 2\n"
                              "var y = 3\n\nfunc use(helper int) {}\n")
        # Two renames, so a rename limit of one stops git finding either.
        self.repository.git("mv", "p/r.go", "p/s.go")
        self.repository.write("p/s.go", RENAMED + "var k = 1\n")
        self.repository.git("mv", "p/t.go", "p/u.go")
        self.repository.write("p/u.go", RENAMED.replace("var b", "var c") + "var j = 1\n")
        self.repository.write("p/a b.go", "package p\n\nvar n = 1\n")
        self.repository.write("d/q.go", "package d\n\nvar m = 1\n")
        self.repository.write("p/v.go", "package p\n\nvar v = 1\n")
        self.repository.write("notes.txt", b"caf\xe9\n")
        self.repository.git("add", "notes.txt")
        # The repository's own attributes name a filter for p alone that its own configuration
        # leaves undefined, and its configuration defines one no attribute of its own assigns: only
        # the caller's configuration or attributes file could set either to work.
        (self.repository.root / ".git" / "info" / "attributes").write_text(
            "*.go diff=sweep\np/*.go filter=user\n")
        self.repository.git("config", "filter.sweep.clean", "sed 1,2d")
        # The repository's own configuration also sets what its diff options pin: a rename limit
        # finding neither rename, and its .go files read as binary.
        self.repository.git("config", "diff.renameLimit", "1")
        self.repository.git("config", "diff.sweep.binary", "true")

    def expected(self) -> dict[tuple[str, ...], tuple[int, list[str]]]:
        return {
            ("names",): (0, ["d/q.go:3:5\tm\tvar", "p/a b.go:3:5\tn\tvar", "p/p.go:5:5\tx\tvar",
                             "p/p.go:7:5\ty\tvar", "p/s.go:36:5\tk\tvar", "p/u.go:36:5\tj\tvar",
                             "p/v.go:3:5\tv\tvar"]),
            ("shadows", "p"): (0, ["p/p.go:9:10\thelper\tfunc\tuse"]),
            ("method-cap", "-r", "HEAD", "m", "T"): (0, [
                "T: 2 methods; 0 functions take it, 0 reading a field; "
                "0 methods of other types take it, 0 reading a field; 2 by the rule"])}

    def test_reads_alike_under_every_configuration_and_environment(self) -> None:
        expected = self.expected()
        for argv, result in expected.items():
            self.assertEqual(self.repository.run(*argv), result, argv)
        added = {path: declarations.added_lines(self.repository.root, "origin/main", list(path))
                 for path in ((), ("p",))}
        for row, environment in self.environments.items():
            with mock.patch.dict(os.environ, environment), \
                    mock.patch.object(tempfile, "tempdir", self.tempdirs.get(row, tempfile.tempdir)):
                for argv, result in expected.items():
                    with self.subTest(row=row, argv=argv):
                        self.assertEqual(self.repository.run(*argv), result)
                for path, lines in added.items():
                    with self.subTest(row=row, path=path):
                        self.assertEqual(declarations.added_lines(
                            self.repository.root, "origin/main", list(path)), lines)


# Each kind of byte a path may hold that a line-oriented reading of git's output or the scan's
# misreads: one git ends with a tab, one it quotes, one splitting a line, and Unicode line ends.
ODD = {"space": "a b", "tab": "a\tb", "newline": "a\nb", "colon": "a:b", "quote": 'a"b',
       "backslash": "a\\b", "umlaut": "\u00fc", "line separator": "a\u2028b",
       "next line": "a\u0085b", "glob": "a[*]b"}


class PathSweepTest(unittest.TestCase):
    """Every kind of path, tracked and modified, staged new or untracked, is read whole, and listed
    exactly when it lies under the PATH given."""

    def test_lists_each_odd_path_under_the_path_given_and_no_other(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        changed = "package {package}\n\nvar k int\n\nfunc use(helper int) {{}}\n"
        base = {f"{package}/base.go": f"package {package}\n\nfunc helper() {{}}\n"
                for package in ("in", "out")}
        files = [(package, kind, f"{package}/{kind}-{odd}.go")
                 for package in ("in", "out") for kind in ("modified", "staged", "untracked")
                 for odd in ODD.values()]
        base.update({name: f"package {package}\n" for package, kind, name in files
                     if kind == "modified"})
        repository.base(base)
        for package, kind, name in files:
            repository.write(name, changed.format(package=package))
            if kind == "staged":
                repository.git("add", "--", name)
        inside = sorted(name for package, kind, name in files if package == "in")
        expected = {"names": [f"{name}:3:5\tk\tvar" for name in inside],
                    "shadows": [f"{name}:5:10\thelper\tfunc\tuse" for name in inside]}
        for command, lines in expected.items():
            with self.subTest(command=command):
                out = io.StringIO()
                with contextlib.chdir(repository.root), contextlib.redirect_stdout(out):
                    code = declarations.main([command, "in"])
                self.assertEqual(code, 0)
                self.assertEqual(out.getvalue(), "".join(line + "\n" for line in lines))

    def test_reads_a_directory_named_as_a_pattern_as_itself(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        repository.base({f"{name}/base.go": "package g\n\nfunc helper() {}\n"
                         for name in ("g[ab]", "ga")})
        for name in ("g[ab]", "ga"):
            repository.write(f"{name}/new.go",
                             "package g\n\nvar k int\n\nfunc use(helper int) {}\n")
        for command, line in (("names", "g[ab]/new.go:3:5\tk\tvar"),
                              ("shadows", "g[ab]/new.go:5:10\thelper\tfunc\tuse")):
            for argv in ((command, "g[ab]"), (command, "--all", "g[ab]")):
                with self.subTest(argv=argv):
                    self.assertEqual(repository.run(*argv), (0, [line]))

    def test_reads_a_file_named_as_a_pattern_by_its_own_patch(self) -> None:
        # Read as a pattern, g[ab]/new.go would match ga/new.go too, whose added line 3 would
        # put g[ab]/new.go's unchanged k on an added line.
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        repository.base({"g[ab]/new.go": "package g\n\nvar k int\n",
                         "ga/new.go": "package g\n\nvar long0 int\n"})
        repository.write("g[ab]/new.go", "package g\n\nvar k int\nvar long int\n")
        repository.write("ga/new.go", "package g\n\nvar long1 int\n")
        self.assertEqual(repository.run("names"), (0, []))

    def test_prints_a_path_that_is_no_utf8_as_its_bytes(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        repository = Repository(Path(work.name))
        repository.base({"p/base.go": "package p\n"})
        name = os.fsdecode(b"p/\xff.go")
        (repository.root / name).write_text("package p\n\nvar k int\n")
        raw = io.BytesIO()
        out = io.TextIOWrapper(raw, encoding="utf-8")
        with contextlib.chdir(repository.root), contextlib.redirect_stdout(out):
            code = declarations.main(["names"])
        out.flush()
        self.assertEqual(code, 0)
        self.assertEqual(raw.getvalue(), b"p/\xff.go:3:5\tk\tvar\n")

    def test_a_record_left_part_written_stops_the_run(self) -> None:
        with mock.patch.object(declarations, "scan", return_value=b"p.go\x003\x005\x00k\x00"):
            with self.assertRaises(declarations.ScanError):
                declarations.scan_records("names", ["p.go"])


class PartialCloneTest(unittest.TestCase):
    """What a partial clone lacks of the revisions a command reads is fetched whole and first,
    with the caller's own configuration: it alone leads to the clone's remote here, as a credential
    helper or an SSH command would. The remote's upload-pack logs each request it answers."""

    FILES = [f"{package}/{name}.go" for package in ("p", "q") for name in ("a", "b", "c")]

    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        folder = Path(work.name).resolve()
        (folder / "origin").mkdir()
        origin = Repository(folder / "origin")
        base = {name: f"package {name[0]}\n\nvar long_{name[2]} = 1\n" for name in self.FILES}
        origin.base(base)
        origin.git("branch", "change")
        # main moves on after the change leaves it, so its own blobs are not the merge base's.
        for branch, line in (("change", "var k = 1"), ("main", "var later = 1")):
            origin.git("checkout", "-q", branch)
            for name, text in base.items():
                origin.write(name, f"{text}\n{line}\n")
            origin.commit(branch)
        for key in ("uploadpack.allowFilter", "uploadpack.allowAnySHA1InWant"):
            origin.git("config", key, "true")
        self.requests = folder / "requests"
        upload_pack = folder / "upload-pack"
        upload_pack.write_text(f"#!/bin/sh\necho >>'{self.requests}'\n"
                               'exec git upload-pack "$@"\n')
        upload_pack.chmod(0o755)
        (folder / "global").write_text(f'[url "file://{folder}/"]\n'
                                       "\tinsteadOf = file:///nowhere/\n")
        # HOME stays the caller's: go keeps its cache below it, and git, given a global
        # configuration, reads none there.
        caller = mock.patch.dict(os.environ, {"GIT_CONFIG_NOSYSTEM": "1",
                                              "GIT_CONFIG_GLOBAL": str(folder / "global")})
        caller.start()
        self.addCleanup(caller.stop)
        (folder / "clone").mkdir()
        self.repository = Repository(folder / "clone")
        self.repository.git("remote", "add", "origin", "file:///nowhere/origin")
        self.repository.git("config", "remote.origin.uploadpack", str(upload_pack))

    def checkout(self, *sparse: str) -> None:
        """Check the change out blobless, only the directories sparse names where it names any."""
        self.repository.git("fetch", "-q", "--filter=blob:none", "origin")
        if sparse:
            self.repository.git("sparse-checkout", "set", *sparse)
        self.repository.git("checkout", "-q", "change")
        self.requests.write_text("")

    def test_a_revision_is_read_after_one_request(self) -> None:
        self.checkout()
        with mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": os.devnull}):
            error = self.repository.error("names", "--all", "-r", "origin/main", "p")
        self.assertTrue(error.startswith("declarations: fetching origin/main's blobs: fatal: "),
                        error)
        self.requests.write_text("")
        self.assertEqual(self.repository.run("names", "--all", "-r", "origin/main", "p", "q"),
                         (0, []))
        self.assertEqual(self.requests.read_text(), "\n")

    def test_a_directory_at_a_revision_is_read_after_one_request(self) -> None:
        self.checkout()
        self.assertEqual(self.repository.error("method-cap", "-r", "origin/main", "p", "T"),
                         "declarations: scan: T names no type its directory declares\n")
        self.assertEqual(self.requests.read_text(), "\n")

    def test_a_change_is_read_after_one_request(self) -> None:
        self.checkout()
        self.assertEqual(self.repository.run("names"),
                         (0, [f"{name}:5:5\tk\tvar" for name in self.FILES]))
        self.assertEqual(self.requests.read_text(), "\n")

    def test_a_change_outside_a_sparse_checkout_is_read_past(self) -> None:
        # HEAD's own blobs are missing there too, and the change's diff reads them as well.
        self.checkout("p")
        self.assertEqual(self.repository.run("names"),
                         (0, [f"{name}:5:5\tk\tvar" for name in self.FILES if name[0] == "p"]))
        self.assertEqual(self.requests.read_text(), "\n\n")


class ShadowsTest(unittest.TestCase):
    def setUp(self) -> None:
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.repository = Repository(Path(work.name))

    def found(self, *argv: str) -> list[tuple[str, str, str, str]]:
        code, lines = self.repository.run("shadows", *argv)
        self.assertEqual(code, 0)
        return sorted((line.split(":")[0], *line.split("\t")[1:4]) for line in lines)

    def test_parenthesized_generic_receiver(self) -> None:
        self.repository.write("p/p.go", """\
            package p

            type Set[T any] struct{}

            var Inner = 3

            func (set *(Set[Inner])) Add() {}
            """)
        self.assertEqual(self.found("--all", "p"), [("p/p.go", "Inner", "var", "Set.Add")])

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

            const limit = 1

            func bounded() {
            	limit := 2
            	_ = limit
            }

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
            	_ = func() (helper int) { return 0 }
            	for _, handler = range []func(int){} {
            	}
            }

            type box[T any] struct{}

            func generic[fixture any]() {}

            func (value *box[helper]) get() {}

            func localGeneric() {
            	type pair[handler any] struct{}
            }
            """)
        self.assertEqual(self.found("--all", "p"), [
            ("p/p.go", "fixture", "func", "-"),
            ("p/p.go", "fixture", "func", "generic"),
            ("p/p.go", "fixture", "func", "locals"),
            ("p/p.go", "fixture", "func", "walks"),
            ("p/p.go", "fixture", "func", "walks"),
            ("p/p.go", "handler", "var", "localGeneric"),
            ("p/p.go", "handler", "var", "walks"),
            ("p/p.go", "helper", "type", "box.get"),
            ("p/p.go", "helper", "type", "helper.method"),
            ("p/p.go", "helper", "type", "locals"),
            ("p/p.go", "helper", "type", "locals"),
            ("p/p.go", "helper", "type", "walks"),
            ("p/p.go", "limit", "const", "bounded")])

    def test_a_blank_name_shadows_nothing(self) -> None:
        self.repository.write("p/p.go", "package p\n\nvar _ = 1\n\n"
                              "func blank(_ int) {\n\tvar _ = 2\n}\n")
        self.assertEqual(self.found("--all", "p"), [])

    def test_a_local_named_like_a_method_shadows_nothing(self) -> None:
        # A method is reached through its receiver alone, so its name is no package-level one.
        self.repository.write("p/q.go", "package p\n\ntype S struct{}\n\n"
                              "func (S) Len() int { return 0 }\n\n"
                              "func g() {\n\tLen := 2\n\t_ = Len\n}\n")
        self.assertEqual(self.found("--all", "p"), [])

    def test_a_literal_nested_in_a_package_level_one_is_read_once(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\n"
                              "var outer = func() { _ = func(helper int) {} }\n")
        self.assertEqual(self.found("--all", "p"), [("p/p.go", "helper", "func", "-")])

    def test_a_directory_of_tests_alone_holds_each_package_to_its_names(self) -> None:
        self.repository.write("t/a_test.go",
                              "package t\n\nfunc helper() {}\n\nfunc inside(helper int) {}\n")
        self.repository.write("t/b_test.go", "package t_test\n\nfunc outside(helper int) {}\n")
        self.assertEqual(self.found("--all", "t"), [("t/a_test.go", "helper", "func", "inside")])

    def test_prints_sites_in_path_order(self) -> None:
        self.repository.write("p/b.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n")
        self.repository.write("p/a_internal_test.go", "package p\n\nfunc t(helper int) {}\n")
        code, lines = self.repository.run("shadows", "--all", "p")
        self.assertEqual(code, 0)
        self.assertEqual([line.split("\t")[0] for line in lines],
                         ["p/a_internal_test.go:3:8", "p/b.go:5:8"])

    def test_all_reads_a_revision(self) -> None:
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(helper int) {}\n")
        self.repository.commit("base")
        self.repository.write("p/p.go", "package p\n\nfunc helper() {}\n\nfunc a(value int) {}\n")
        self.assertEqual(self.found("--all", "p"), [])
        self.assertEqual(self.found("-r", "HEAD", "--all", "p"),
                         [("p/p.go", "helper", "func", "a")])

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


class UnexpectedErrorTest(unittest.TestCase):
    def test_an_unexpected_error_exits_2_never_a_verdict(self) -> None:
        # Every command the script runs fails in a way no handler of its own expects.
        crash = ("import runpy, subprocess, sys\n"
                 "def broken(*args, **kwargs): raise ZeroDivisionError('planted')\n"
                 "subprocess.run = broken\n"
                 f"sys.argv = [{str(Path(declarations.__file__))!r}, 'names']\n"
                 "runpy.run_path(sys.argv[0], run_name='__main__')\n")
        run = subprocess.run([sys.executable, "-c", crash], capture_output=True, text=True,
                             env={**os.environ, "PYTHONDONTWRITEBYTECODE": "1"}, timeout=60)
        self.assertEqual(run.returncode, 2, run.stderr)
        self.assertIn("ZeroDivisionError: planted", run.stderr)


if __name__ == "__main__":
    unittest.main()
