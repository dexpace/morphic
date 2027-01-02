"""Tests for sweep.

Run: python3.14 -m unittest discover -s .claude/skills/morphic-verifying-changes/scripts
"""
import contextlib
import io
import os
import shutil
import re
import subprocess
import sys
import tempfile
import unittest
import unittest.mock
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

import sweep

HERE = Path(__file__).resolve().parent
# Who commits a test's fixtures, read from no configuration of the caller's.
COMMITTER = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
             "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
             "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}

# What a stub answers compile --help with: that it takes the limit flag, as a build of today does.
HELP = """if "--help" in sys.argv:
    sys.exit(print("--diagnostics-limit count"))
"""
# A stub for cmd/morphic: prints IR naming its side, and differs or hangs where told to.
FAKE = """#!{python}
import sys, time
""" + HELP + """\
spec = open(sys.argv[-1]).read()
if "{side}" == "head" and "slow" in spec:
    time.sleep(30)
print("{{\\"side\\": \\"same\\"}}" if "{side}" == "base" or "changed" not in spec else "{{}}")
sys.stderr.write("warning\\n" if "diag" in spec and "{side}" == "head" else "")
sys.exit(1 if "error" in spec or ("{side}" == "head" and "exits" in spec) else 0)
"""


class SweepTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.root = Path(self.dir.name)
        self.corpus = self.root / "corpus"
        self.corpus.mkdir()
        kinds = [("same", ""), ("changed", "changed"), ("diag", "diag"), ("error", "error"),
                 ("exits", "exits")]
        for name, extra in kinds:
            (self.corpus / f"{name}.yaml").write_text(f"openapi: 3.1.0\n# {extra}\n")
        (self.corpus / "golden.json").write_text('{"irVersion": "0.1.0"}\n')
        (self.corpus / "notes.txt").write_text("openapi: 3.1.0\n")
        self.bins = {}
        for side in ("base", "head"):
            b = self.root / side
            b.write_text(FAKE.format(python=sys.executable, side=side))
            b.chmod(0o755)
            self.bins[side] = b

    def tearDown(self):
        self.dir.cleanup()

    def sweep(self, specs, limit=20):
        out = self.root / "out"
        out.mkdir(exist_ok=True)
        results = sweep.compare(self.bins["base"], self.bins["head"], specs, out, [], limit, 2)
        buf = io.StringIO()
        # find_specs resolves each spec's path, so the root is resolved too: on macOS a temporary
        # directory is reached through a symlink, and the paths would not be relative to it.
        with redirect_stdout(buf):
            code = sweep.report(results, self.root.resolve(), out)
        return code, results, buf.getvalue()

    def test_only_openapi_and_swagger_documents_are_swept(self):
        names = [p.name for p in sweep.find_specs([self.corpus])]
        self.assertEqual(names, ["changed.yaml", "diag.yaml", "error.yaml", "exits.yaml",
                                 "same.yaml"])

    def test_a_corpus_file_is_read_as_one_document(self):
        spec = self.corpus / "same.yaml"
        self.assertEqual(sweep.find_specs([spec]), [spec.resolve()])
        empty = self.root / "empty-dir"
        empty.mkdir()
        (empty / "readme.txt").write_text("not a spec\n")
        for bad in (self.corpus / "notes.txt", self.corpus / "golden.json",
                    self.root / "no/such/openapi.json", empty):
            with self.subTest(bad=bad):
                with self.assertRaisesRegex(ValueError, re.escape(str(bad))):
                    sweep.find_specs([spec, bad])

    def test_a_json_document_is_judged_by_its_top_level_keys(self):
        cases = {b'{"openapi":"3.0.3","info":{}}': True, b' {"swagger":"2.0"}': True,
                 b'{\n  "info": {\n    "openapi": "3.0.0"\n  }\n}\n': False,
                 b'{\n  "openapi:schema": {}\n}\n': False,
                 b'{\n  "openapi": "3.1.0",\n  "paths": {\n': True}
        for data, want in cases.items():
            with self.subTest(data=data):
                self.assertEqual(sweep.is_spec(data), want)

    def test_a_byte_order_mark_is_read_past(self):
        for data in (b'\xef\xbb\xbf{"openapi":"3.0.3"}', b"\xef\xbb\xbfopenapi: 3.0.3\n"):
            with self.subTest(data=data):
                self.assertTrue(sweep.is_spec(data))

    def test_a_yaml_document_is_judged_by_a_version_key_anywhere_in_it(self):
        cases = {b"openapi: 3.1.0\n": True, b"swagger: '2.0'\n": True, b"'openapi': 3.0.3\n": True,
                 b"openapi:schema: x\n": False, b"info:\n  title: openapi\n": False,
                 b"x-openapi: 1\n": False, b'"openapi:schema": 1\n': False,
                 b"myopenapi: 1\n": False, b"x.openapi: 1\n": False, b"openapi:": True,
                 b'"openapi" : 3.1.0\n': True, b'{"swagger":"2.0", info: {}}\n': True,
                 b'{openapi: 3.1.0, info: {title: t, version: "1"}, paths: {}}\n': True,
                 b"---\n{openapi: 3.1.0, paths: {}}\n": True,
                 b"{info: {title: t}, swagger: '2.0'}\n": True,
                 b'{"openapi":"3.1.0", info: {}}\n': True,
                 b"&version openapi: 3.1.0\n": True, b"!!str openapi: 3.1.0\n": True,
                 b"? openapi\n: 3.1.0\n": True}
        for data, want in cases.items():
            with self.subTest(data=data):
                self.assertEqual(sweep.is_spec(data), want)

    def test_a_flow_mapping_of_any_length_is_a_spec(self):
        data = b'{openapi: 3.1.0, info: {title: t, version: "1"}, paths: {}, x-pad: "%s"}\n'
        self.assertTrue(sweep.is_spec(data % (b"a" * 70000)))

    def test_json_too_deep_to_parse_is_read_as_text_rather_than_ending_the_sweep(self):
        deep = b"[" * 200000 + b"]" * 200000
        self.assertTrue(sweep.is_spec(b'{"openapi": "3.1.0", "x-deep": ' + deep + b"}"))
        self.assertFalse(sweep.is_spec(b'{"x-deep": ' + deep + b"}"))

    def test_each_kind_of_difference_is_reported(self):
        code, results, text = self.sweep(sweep.find_specs([self.corpus]))
        self.assertEqual(code, 1)
        what = {r.spec.name: r.what for r in results}
        want = {"changed.yaml": "ir", "diag.yaml": "diagnostics", "error.yaml": "",
                "exits.yaml": "exit(0->1)", "same.yaml": ""}
        self.assertEqual(what, want)
        out = self.root / "out"
        # Each spec's IR is 17 bytes, bar head's 3 for changed.yaml. The hint compares the IR,
        # where diagnostics alone would show an IR change as nothing.
        self.assertEqual(text, "".join([
            f"sweep: 5 specs; a row per spec in {out}/results.tsv\n",
            "  base exit codes: 0x4 1x1; IR bytes: 85\n",
            "  head exit codes: 0x3 1x2; IR bytes: 71\n",
            "sweep: 3 of 5 specs differ (n, then what):\n",
            "  1  corpus/changed.yaml: ir\n",
            "  2  corpus/diag.yaml: diagnostics\n",
            "  4  corpus/exits.yaml: exit(0->1)\n",
            f"compare one with: diff {out}/runs/<n>/base.ir {out}/runs/<n>/head.ir, and the "
            ".diag pair for its diagnostics\n"]))
        rows = (out / "results.tsv").read_text().splitlines()
        self.assertEqual(rows, ["n\tbase\thead\tdiffers\tspec",
                                "1\t0\t0\tir\tcorpus/changed.yaml",
                                "2\t0\t0\tdiagnostics\tcorpus/diag.yaml",
                                "3\t1\t1\t-\tcorpus/error.yaml",
                                "4\t0\t1\texit(0->1)\tcorpus/exits.yaml",
                                "5\t0\t0\t-\tcorpus/same.yaml"])

    def test_identical_builds_report_nothing_and_still_print_what_ran(self):
        self.bins["head"] = self.bins["base"]
        code, _, text = self.sweep(sweep.find_specs([self.corpus]))
        self.assertEqual(code, 0)
        self.assertIn("head exit codes: 0x4 1x1", text)
        self.assertIn("no spec's exit code, IR or diagnostics differ", text)

    def test_a_compile_past_the_limit_is_killed_and_recorded(self):
        # Only the hanging side is timed: a healthy one under a one-second limit would make the
        # test depend on how fast an interpreter starts on a loaded machine.
        slow = self.corpus / "slow.yaml"
        slow.write_text("openapi: 3.1.0\n# slow\n")
        self.assertEqual(sweep.compile_one(self.bins["head"], slow, [], 1).code, sweep.KILLED)

    def test_a_killed_compile_keeps_what_it_wrote(self):
        # The timeout is raised here rather than reached, as how much a real compile writes before
        # a limit depends on the machine's load. A side that wrote nothing can stay None.
        spec = self.corpus / "same.yaml"
        for written, want in (((b"part\n", b"warned\n"), (b"part\n", b"warned\n")),
                              ((None, None), (b"", b""))):
            with self.subTest(written=written):
                killed = subprocess.TimeoutExpired("morphic", 1, *written)
                with unittest.mock.patch.object(subprocess, "run", side_effect=killed):
                    got = sweep.compile_one(self.bins["head"], spec, [], 1)
                self.assertEqual(got, (sweep.KILLED, *want))

    def test_specs_that_fail_alike_agree_and_their_codes_are_printed(self):
        # The sweep judges nothing: a spec neither build finished agrees, and only its codes,
        # printed and written, show that it was compiled by neither.
        out = self.root / "out"
        out.mkdir()
        results = [sweep.Result(1, self.corpus / "same.yaml", (sweep.KILLED, sweep.KILLED), (0, 0),
                                "", None, ""),
                   sweep.Result(2, self.corpus / "diag.yaml", (2, 2), (0, 0), "", None, ""),
                   sweep.Result(3, self.corpus / "error.yaml", (-9, -9), (0, 0), "", None, "")]
        buf = io.StringIO()
        with redirect_stdout(buf):
            self.assertEqual(sweep.report(results, self.root, out), 0)
        self.assertIn("base exit codes: -9x1 2x1 137x1", buf.getvalue())
        rows = (out / "results.tsv").read_text().splitlines()[1:]
        self.assertEqual([row.split("\t")[1:4] for row in rows],
                         [["137", "137", "-"], ["2", "2", "-"], ["-9", "-9", "-"]])

    def test_a_limit_or_job_count_under_one_is_a_usage_error(self):
        for argv in (["-t", "0"], ["-j", "0"], ["-t", "-5"]):
            with self.subTest(argv=argv):
                with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as e:
                    sweep.parse(argv)
                self.assertEqual(e.exception.code, 2)

    def test_help_prints_the_docstring_that_gives_each_option(self):
        out = io.StringIO()
        with redirect_stdout(out), self.assertRaises(SystemExit) as e:
            sweep.parse(["--help"])
        self.assertEqual(e.exception.code, 0)
        self.assertIn(sweep.__doc__.strip(), out.getvalue())

    def test_flags_after_a_double_dash_reach_the_compile(self):
        args = sweep.parse(["-b", "x", "testdata", "--", "--compiler-option", "a=b"])
        got = (args.base, args.corpus, args.flags)
        self.assertEqual(got, ("x", ["testdata"], ["--compiler-option", "a=b"]))
        # A build that prints the command line it was given, as its IR.
        echo = self.root / "echo"
        echo.write_text(f"#!{sys.executable}\nimport sys\nprint(' '.join(sys.argv[1:]))\n")
        echo.chmod(0o755)
        spec = self.corpus / "same.yaml"
        got = sweep.compile_one(echo, spec, args.flags, 20)
        self.assertEqual(got, (0, f"compile --compiler-option a=b -- {spec}\n".encode(), b""))

    def test_only_a_spec_that_differs_keeps_its_outputs(self):
        self.sweep(sweep.find_specs([self.corpus]))
        runs = self.root / "out" / "runs"
        self.assertEqual(sorted(p.name for p in runs.iterdir()), ["1", "2", "4"])
        self.assertEqual((runs / "1" / "base.ir").read_text(), '{"side": "same"}\n')
        self.assertEqual((runs / "1" / "head.ir").read_text(), "{}\n")
        self.assertEqual((runs / "2" / "head.diag").read_text(), "warning\n")

    def test_a_rerun_leaves_no_outputs_of_an_earlier_one(self):
        stale = self.root / "out" / "runs" / "5" / "base.ir"  # same.yaml, which agrees
        stale.parent.mkdir(parents=True)
        stale.write_text("from an earlier run")
        self.sweep(sweep.find_specs([self.corpus]))
        self.assertFalse(stale.exists())

    def test_outputs_that_cannot_be_written_cost_the_diff_and_not_the_result(self):
        # A file where the directory must go fails each write as a full disk would.
        out = self.root / "out"
        out.mkdir()
        (out / "runs").write_text("")
        code, results, text = self.sweep(sweep.find_specs([self.corpus]))
        self.assertEqual(code, 1)
        self.assertEqual([r.what for r in results],
                         ["ir", "diagnostics", "", "exit(0->1)", ""])
        self.assertIn("sweep: 3 of 5 specs differ", text)
        self.assertIn("sweep: the outputs of 3 of them were not kept: ", text)
        self.assertEqual(len((out / "results.tsv").read_text().splitlines()), 6)

    def test_a_write_cut_short_leaves_no_part_of_a_pair(self):
        run = self.root / "run"
        run.mkdir()
        (run / "head.diag").mkdir()  # the last of the four writes fails
        why = sweep.keep(run, sweep.Output(0, b"a", b""), sweep.Output(0, b"b", b""))
        self.assertIn("head.diag", why)
        self.assertFalse(run.exists())

    def test_a_table_cut_short_is_not_left_to_be_read(self):
        table = self.root / "results.tsv"

        def fill_then_fail(path, text):
            with Path.open(path, "w") as f:
                f.write(text[:4])
            raise OSError(28, "No space left on device")

        with unittest.mock.patch.object(Path, "write_text", fill_then_fail):
            why = sweep.write_table([], table, str)
        self.assertEqual(why, "no rows written: [Errno 28] No space left on device")
        self.assertFalse(table.exists())

    def test_a_table_that_cannot_be_written_leaves_what_was_found(self):
        out = self.root / "out"
        out.mkdir()
        (out / "results.tsv").mkdir()
        code, _, text = self.sweep(sweep.find_specs([self.corpus]))
        self.assertEqual(code, 1)
        self.assertIn("sweep: 5 specs; no rows written: ", text)
        self.assertIn("  1  corpus/changed.yaml: ir\n", text)

    def test_ir_bytes_discounts_path_prefix_and_keeps_filesystem_root(self):
        root = Path("/tmp/a")
        long_root = Path("/tmp/abcdefg")
        ir_a = (b'{"sources": [{"path": "/tmp/a/testdata/x.yaml"}], '
                b'"diagnostics": [{"message": "open /tmp/a/testdata/m.yaml"}]}')
        ir_b = (b'{"sources": [{"path": "/tmp/abcdefg/testdata/x.yaml"}], '
                b'"diagnostics": [{"message": "open /tmp/abcdefg/testdata/m.yaml"}]}')
        self.assertEqual(sweep.ir_bytes(ir_a, sweep.path_prefix(root)),
                         sweep.ir_bytes(ir_b, sweep.path_prefix(long_root)))
        self.assertEqual(sweep.ir_bytes(ir_a, sweep.path_prefix(root)),
                         len(b'{"sources": [{"path": "testdata/x.yaml"}], '
                             b'"diagnostics": [{"message": "open testdata/m.yaml"}]}'))
        utf8_root = Path("/tmp/café")
        ir_u = ('{"sources": [{"path": "/tmp/café/testdata/x.yaml"}], '
                '"diagnostics": [{"message": "open /tmp/café/testdata/m.yaml"}]}').encode()
        self.assertEqual(sweep.ir_bytes(ir_u, sweep.path_prefix(utf8_root)),
                         sweep.ir_bytes(ir_a, sweep.path_prefix(root)))
        self.assertEqual(sweep.path_prefix(Path(os.sep)), b"")
        self.assertEqual(sweep.ir_bytes(b'{"p": "/a/b"}', sweep.path_prefix(Path(os.sep))), 13)
        with self.assertRaises(ValueError):
            sweep.compare(self.bins["base"], self.bins["head"], [self.corpus / "same.yaml"],
                          self.root / "out", [], 20, 1, prefixes=[])

    def test_path_prefix_spells_every_byte_as_rfc_8785_writes_it(self):
        # Every byte a directory name can hold, spelled as RFC 8785 section 3.2.2.2, which the IR's
        # encoding pins, writes it: five short escapes, every other byte below 0x20 a lowercase
        # \u00xx, a quote and a backslash escaped, and the rest as itself. A byte that is not UTF-8
        # keeps its bytes rather than raising, though no IR holds such a path.
        short = {0x08: b"\\b", 0x09: b"\\t", 0x0A: b"\\n", 0x0C: b"\\f", 0x0D: b"\\r"}
        for byte in range(1, 256):
            if byte == ord("/"):
                continue
            if byte in short:
                want = short[byte]
            elif byte < 0x20:
                want = b"\\u%04x" % byte
            elif byte in b'"\\':
                want = b"\\" + bytes([byte])
            else:
                want = bytes([byte])
            with self.subTest(byte=hex(byte)):
                name = os.fsdecode(b"/d/x" + bytes([byte]) + b"y")
                self.assertEqual(sweep.path_prefix(Path(name)), b"/d/x" + want + b"y/")

    def test_path_prefix_writes_each_code_point_rfc_8785_leaves_unescaped(self):
        # A code point at each end of each UTF-8 length, and those an HTML- or JavaScript-safe
        # encoder would escape, are written as their UTF-8.
        points = [0x7F, 0x80, 0x7FF, 0x800, 0x2028, 0x2029, 0xD7FF, 0xE000, 0xFFFD, 0xFFFE, 0xFFFF,
                  0x10000, 0x10FFFF, *map(ord, "<>&'")]
        for point in points:
            with self.subTest(point=hex(point)):
                name = "/d/x" + chr(point)
                self.assertEqual(sweep.path_prefix(Path(name)), name.encode() + b"/")

    def test_spec_base_prefers_the_root_then_the_corpus_directory_holding_the_spec(self):
        root = Path(self.dir.name) / "repo"
        ext = Path(self.dir.name) / "ext"
        (root / "testdata").mkdir(parents=True)
        (ext / "sub").mkdir(parents=True)
        inside, outside = root / "testdata" / "x.yaml", ext / "sub" / "x.yaml"
        elsewhere = Path(self.dir.name) / "elsewhere" / "y.yaml"
        cases = [
            # A spec in the repository is discounted to its root, whatever the argument, so a
            # path the IR names elsewhere in the repository is discounted too.
            (inside, root / "testdata", root),
            (inside, inside, root),
            (outside, ext, ext),
            (outside, outside, ext / "sub"),
            # A spec a symlink under the corpus directory reaches outside it.
            (elsewhere, ext, elsewhere.parent),
        ]
        for spec, corpus_arg, want in cases:
            with self.subTest(spec=spec, corpus_arg=corpus_arg):
                self.assertEqual(sweep.spec_base(spec, corpus_arg, root), want)


# A stub that opens its document with a version of its own, as cmd/morphic does: "moved" changes
# the head's IR, "diag" its diagnostics, "late" puts the version past the first member, "gone" has
# the head write nothing, and "failed" has neither side write a document.
STAMPED = """#!{python}
import sys
""" + HELP + """\
spec = open(sys.argv[-1]).read()
head = "{version}" != "0.1.0"
if "failed" in spec or ("gone" in spec and head):
    sys.exit(1)
sys.stderr.write("warning\\n" if "diag" in spec and head else "")
x = 2 if "moved" in spec and head else 1
if "late" in spec:
    print('{{"x": 1, "irVersion": "{version}"}}')
else:
    print('{{\\n  "irVersion": "{version}",\\n  "x": %d\\n}}' % x)
"""


# A stub for cmd/morphic writing findings as its text does: at most three of one code unless the
# limit flag its help lists says otherwise, or every one where it lists none, refusing a limit flag
# it does not list and one beside the JSON report. The two sides differ only at their last finding.
FINDINGS = """#!{python}
import json, sys
args = [part for arg in sys.argv[1:] for part in arg.split("=", 1)]
if "--help" in args:
    print("      {flag} count   write this many findings of a code; {flag}, 0 for every one")
    sys.exit(0)
if any(arg.startswith("--diag") and arg.endswith("-limit") and arg != "{flag}" for arg in args):
    sys.exit(2)
findings = ["A", "B", "C", "{last}"]
def value(flag, default):
    return args[args.index(flag) + 1] if flag in args else default
fmt, limit = value("--diagnostics-format", "text"), int(value("{flag}", 3 if "{flag}" else 0))
if fmt == "json" and "{flag}" in args:
    sys.exit(2)
print("{{}}")
if fmt == "json":
    sys.stderr.write(json.dumps({{"findings": findings}}) + "\\n")
    sys.exit(0)
shown = findings if limit == 0 else findings[:limit]
sys.stderr.write("".join(f"info x/code {{f}}\\n" for f in shown))
if len(shown) < len(findings):
    sys.stderr.write(f"  {{len(findings) - len(shown)}} more info x/code not shown\\n")
"""


class FindingsTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.root = Path(self.dir.name)
        self.spec = self.root / "s.yaml"
        self.spec.write_text("openapi: 3.1.0\n")
        self.bins = [self.build("base", "D"), self.build("head", "E")]

    def tearDown(self):
        self.dir.cleanup()

    def build(self, side, last, flag="--diagnostics-limit"):
        """A build whose fourth finding is last and whose help lists flag."""
        b = self.root / side
        b.write_text(FINDINGS.format(python=sys.executable, last=last, flag=flag))
        b.chmod(0o755)
        return b

    def test_a_base_older_than_the_limit_flag_is_compared_whole(self):
        # A build of 87fe1c6e on takes the flag by one of its older names until it took today's, and
        # an earlier one takes none and writes every finding: each compares with head's four, and
        # stderr says once which side runs without the flag.
        for flag, why in (("--diagnostics-per-code-limit",
                           "with --diagnostics-per-code-limit, its older name"),
                          ("--diag-limit", "with --diag-limit, its older name"),
                          ("", "with no limit")):
            for last, what in (("E", ""), ("D", "diagnostics")):
                with self.subTest(flag=flag, last=last):
                    base, error = self.build("base", last, flag), io.StringIO()
                    with redirect_stderr(error):
                        results = sweep.compare(base, self.bins[1], [self.spec] * 2,
                                                self.root / "out", [], 20, 1)
                    self.assertEqual([(r.codes, r.what) for r in results], [((0, 0), what)] * 2)
                    [notice] = error.getvalue().splitlines()
                    self.assertTrue(notice.startswith("sweep: base's compile lists no "
                                                      "--diagnostics-limit, so it runs "
                                                      + why), notice)
        # The JSON report takes no limit, so a build with none to give it is as good as another.
        json, error = ["--diagnostics-format=json"], io.StringIO()
        with redirect_stderr(error):
            self.assertEqual(sweep.every_finding("base", base, self.spec, json, 20), json)
        self.assertEqual(error.getvalue(), "")

    def test_findings_differing_past_a_codes_third_are_a_difference(self):
        for flags in ([], ["--min-severity", "info"], ["--diagnostics-format", "text"],
                      ["--diagnostics-format", "json"], ["--diagnostics-format=json"]):
            with self.subTest(flags=flags):
                [r] = sweep.compare(*self.bins, [self.spec], self.root / "out", flags, 20, 1)
                self.assertEqual((r.codes, r.what), ((0, 0), "diagnostics"))

    def test_a_limit_is_added_only_where_the_flags_set_none_and_write_text(self):
        limit = ["--diagnostics-limit", "0"]
        cases = [([], [*limit]),
                 (["--verify"], ["--verify", *limit]),
                 (["--diagnostics-format", "text"], ["--diagnostics-format", "text", *limit]),
                 (["--diagnostics-format=text"], ["--diagnostics-format=text", *limit]),
                 (["--diagnostics-format", "json", "--diagnostics-format", "text"],
                  ["--diagnostics-format", "json", "--diagnostics-format", "text", *limit]),
                 (["--diagnostics-format=json", "--diagnostics-format=text"],
                  ["--diagnostics-format=json", "--diagnostics-format=text", *limit]),
                 (["--diagnostics-format=text", "--diagnostics-format=json"],
                  ["--diagnostics-format=text", "--diagnostics-format=json"]),
                 (["--diagnostics-format", "json"], ["--diagnostics-format", "json"]),
                 (["--diagnostics-format=json"], ["--diagnostics-format=json"]),
                 (["--diagnostics-format"], ["--diagnostics-format", *limit]),
                 (["--diagnostics-limit", "5"], ["--diagnostics-limit", "5"]),
                 (["--diagnostics-limit=5"], ["--diagnostics-limit=5"])]
        for flags, want in cases:
            with self.subTest(flags=flags):
                self.assertEqual(
                    sweep.every_finding("head", self.bins[1], self.spec, flags, 20), want)


class StampTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.root = Path(self.dir.name).resolve()
        self.bins = {}
        for side, version in (("base", "0.1.0"), ("head", "0.2.0")):
            b = self.root / side
            b.write_text(STAMPED.format(python=sys.executable, version=version))
            b.chmod(0o755)
            self.bins[side] = b

    def tearDown(self):
        self.dir.cleanup()

    def sweep(self, *names):
        specs = []
        for name in names:
            specs.append(self.root / f"{name}.yaml")
            specs[-1].write_text(f"openapi: 3.1.0\n# {name}\n")
        out = self.root / "out"
        out.mkdir()
        results = sweep.compare(self.bins["base"], self.bins["head"], specs, out, [], 20, 2)
        buf = io.StringIO()
        with redirect_stdout(buf):
            code = sweep.report(results, self.root, out)
        return code, results, buf.getvalue()

    def test_a_spec_differing_in_its_stamp_alone_is_not_listed(self):
        code, results, text = self.sweep("plain", "other")
        self.assertEqual(code, 0)
        self.assertEqual([r.what for r in results], [sweep.STAMP_ALONE] * 2)
        self.assertEqual(text.splitlines()[3:], [
            "sweep: irVersion 0.1.0 -> 0.2.0 on 2 of 2 specs, set aside below; 2 of them differ "
            "in nothing else",
            "sweep: no spec's exit code, IR or diagnostics differ"])
        self.assertFalse((self.root / "out" / "runs").exists())
        rows = (self.root / "out" / "results.tsv").read_text().splitlines()
        self.assertEqual(rows[1], "1\t0\t0\tstamp\tplain.yaml")

    def test_a_stamp_hides_nothing_past_it(self):
        code, results, text = self.sweep("plain", "moved", "diag", "late", "gone", "failed")
        self.assertEqual(code, 1)
        self.assertEqual([r.what for r in results],
                         [sweep.STAMP_ALONE, "ir", "diagnostics", "ir", "exit(0->1) ir", ""])
        self.assertIn("on 3 of 6 specs, set aside below; 1 of them differ in nothing else\n", text)
        self.assertIn("sweep: 4 of 6 specs differ", text)
        self.assertNotIn("plain.yaml", text)
        self.assertEqual(sorted((self.root / "out" / "runs").iterdir()),
                         [self.root / "out" / "runs" / n for n in ("2", "3", "4", "5")])

    def test_a_stamp_is_read_only_where_a_document_opens(self):
        for ir, want in {b'{\n  "irVersion": "1",\n  "x": 1\n}\n': ("1", b',\n  "x": 1\n}\n'),
                         b'{"irVersion":"1"}': ("1", b"}"),
                         b'{"irVersion": ""}': ("", b"}"),
                         b'{"irVersion": "\xff"}': ("\ufffd", b"}"),
                         b'{"x": {"irVersion": "1"}}': (None, b'{"x": {"irVersion": "1"}}'),
                         b'[{"irVersion": "1"}]': (None, b'[{"irVersion": "1"}]'),
                         b"": (None, b"")}.items():
            with self.subTest(ir=ir):
                self.assertEqual(sweep.split_stamp(ir), want)

    def test_one_version_on_both_sides_is_no_change_of_stamp(self):
        self.bins["head"] = self.bins["base"]
        code, results, text = self.sweep("plain")
        self.assertEqual(code, 0)
        self.assertEqual([(r.what, r.stamps) for r in results], [("", None)])
        self.assertNotIn("irVersion", text)

    def test_each_pair_of_versions_is_counted_on_its_own(self):
        def result(n, what, stamps):
            return sweep.Result(n, self.root / f"{n}.yaml", (0, 0), (0, 0), what, stamps, "")

        results = [result(1, sweep.STAMP_ALONE, ("1", "2")), result(2, "ir", ("1", "2")),
                   result(3, sweep.STAMP_ALONE, ("1", "3"))]
        buf = io.StringIO()
        with redirect_stdout(buf):
            sweep.report(results, self.root, self.root)
        self.assertIn("1 -> 2 on 2 of 3 specs, set aside below; 1 of them", buf.getvalue())
        self.assertIn("1 -> 3 on 1 of 3 specs, set aside below; 1 of them", buf.getvalue())

    def test_an_output_with_no_stamp_on_one_side_is_compared_whole(self):
        stamped = sweep.Output(0, b'{"irVersion": "1"}', b"")
        self.assertEqual(sweep.difference(stamped, sweep.Output(0, b"", b"")), ("ir", None))

    def test_an_empty_stamp_still_differs_from_another(self):
        empty = sweep.Output(0, b'{"irVersion": "", "x": 1}', b"")
        stamped = sweep.Output(0, b'{"irVersion": "1", "x": 1}', b"")
        self.assertEqual(sweep.difference(empty, stamped), (sweep.STAMP_ALONE, ("", "1")))


# A go that fails every build, and one whose build writes a stub for cmd/morphic that prints
# the same IR for every spec.
FAILING_GO = "#!/bin/sh\necho 'no build here' >&2\nexit 1\n"
BUILDING_GO = ('#!/bin/sh\nwhile [ "$1" != "-o" ]; do shift; done\n'
               "printf '#!/bin/sh\\necho {}\\n' > \"$2\"\nchmod +x \"$2\"\n")


# A value for each configuration key that would change what git lists or prints, or go builds,
# if it reached them; every other key git documents takes "1", as the sweep sets the caller's
# configuration aside and no value reaches git.
VALUES = {"core.attributesFile": "{attributes}", "core.excludesFile": "{attributes}",
          "core.autocrlf": "true", "core.quotePath": "false", "color.ui": "always",
          "filter.sweep.clean": "sed 1d", "filter.sweep.smudge": "sed 1d"}
# What a user's or the system's configuration file would hold to change the export.
CONFIGURATION = """\
[core]
\tattributesFile = {attributes}
\tautocrlf = true
[filter "sweep"]
\tclean = sed 1d
\tsmudge = sed 1d
"""
# What an attributes file of the caller's would ask of an export: drop every file, and rewrite
# a text file's line endings through a filter.
ATTRIBUTES = "* export-ignore\n*.txt text eol=crlf filter=sweep\n"


def documented_keys() -> list[str]:
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists
    none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


def every_key(paths: dict[str, str]) -> dict[str, str]:
    """GIT_CONFIG_COUNT and its pairs setting every documented key and every key VALUES gives."""
    values = {key: value.format(**paths) for key, value in VALUES.items()}
    for key in documented_keys():
        values.setdefault(key, "1")
    environment = {"GIT_CONFIG_COUNT": str(len(values))}
    for index, (key, value) in enumerate(sorted(values.items())):
        environment[f"GIT_CONFIG_KEY_{index}"] = key
        environment[f"GIT_CONFIG_VALUE_{index}"] = value
    return environment


class IsolationTest(unittest.TestCase):
    """The base is written out and read, and a side built, alike whatever configuration or
    environment the caller's git and go would read: every key git documents, the user's, the
    system's and the XDG configuration and attributes, git's own variables, go's settings and a
    go.work above the repository."""

    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.folder = folder = Path(work.name)
        self.root = folder / "repo"
        other = folder / "other"
        for repository, files in ((self.root, {"go.mod": "module m\n\ngo 1.24\n",
                                               "main.go": "package main\n\nfunc main() {}\n",
                                               "notes.txt": "a\nb\n"}),
                                  (other, {"other.txt": "elsewhere\n"})):
            repository.mkdir()
            for name, text in files.items():
                (repository / name).write_text(text)
            for args in (["init", "-q"], ["add", "-A"], ["commit", "-qm", "base"]):
                subprocess.run(["git", "-C", str(repository), *args], check=True,
                               capture_output=True, env=COMMITTER)
        (folder / "go.work").write_text("go 1.24\n\nuse ./nowhere\n")
        attributes = folder / "attributes"
        attributes.write_text(ATTRIBUTES)
        configuration = CONFIGURATION.format(attributes=attributes)
        (folder / "global").write_text(configuration)
        (folder / "home").mkdir()
        (folder / "home" / ".gitconfig").write_text(configuration)
        (folder / "xdg" / "git").mkdir(parents=True)
        (folder / "xdg" / "git" / "config").write_text(configuration)
        (folder / "xdg" / "git" / "attributes").write_text(ATTRIBUTES)
        (folder / "xdg" / "go").mkdir()
        (folder / "xdg" / "go" / "env").write_text("GOFLAGS=-toolexec=/bin/false\n")
        (folder / "goenv").write_text("GOFLAGS=-toolexec=/bin/false\n")
        self.git_rows = {
            "every documented key": every_key({"attributes": str(attributes)}),
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS":
                                      f"'core.attributesfile'='{attributes}'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home")},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIR": {"GIT_DIR": str(other / ".git")},
            "GIT_DIFF_OPTS": {"GIT_DIFF_OPTS": "--unified=3"}}
        self.go_rows = {
            "GOENV": {"GOENV": str(folder / "goenv")},
            "GOFLAGS": {"GOFLAGS": "-toolexec=/bin/false"},
            "GOOS": {"GOOS": "plan9"},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg")}}

    def exported(self, environment: dict[str, str]) -> dict[str, bytes]:
        dest = Path(tempfile.mkdtemp(dir=self.folder)) / "base-src"
        with unittest.mock.patch.dict(os.environ, environment):
            sweep.export_base(self.root, "HEAD", dest)
        return {str(f.relative_to(dest)): f.read_bytes() for f in sorted(dest.rglob("*"))
                if f.is_file()}

    def test_a_revision_is_written_alike_whatever_git_the_caller_configures(self):
        alone = self.exported({})
        self.assertEqual(sorted(alone), ["go.mod", "main.go", "notes.txt"])
        for row, environment in self.git_rows.items():
            with self.subTest(row=row):
                self.assertEqual(self.exported(environment), alone)

    def test_the_base_is_resolved_and_held_alike_whatever_git_the_caller_configures(self):
        with contextlib.chdir(self.root):
            alone = sweep.resolve_base("HEAD")
        for row, environment in self.git_rows.items():
            with self.subTest(row=row), contextlib.chdir(self.root), \
                    unittest.mock.patch.dict(os.environ, environment):
                self.assertEqual(sweep.resolve_base("HEAD"), alone)
                self.assertIsNone(sweep.unheld_base_warning(self.root, alone[1]))

    def test_a_side_is_built_alike_whatever_git_and_go_the_caller_configures(self):
        # go runs git to stamp a build's revision, so a git row would stamp another repository's,
        # mark the tree modified or fail the build, were go let run it.
        rows = {"none": {}, **self.go_rows, **{f"git {k}": v for k, v in self.git_rows.items()}}
        settings = {}
        for index, (row, environment) in enumerate(rows.items()):
            with self.subTest(row=row):
                binary = self.folder / f"built-{index}"
                with unittest.mock.patch.dict(os.environ, environment):
                    sweep.build(self.root, ".", binary)
                self.assertEqual(subprocess.run([str(binary)]).returncode, 0)
                described = subprocess.run(["go", "version", "-m", str(binary)], check=True,
                                           capture_output=True, text=True,
                                           env=sweep.go_environment()).stdout
                settings[row] = [line for line in described.splitlines()
                                 if line.lstrip().startswith("build\t")]
                self.assertEqual(settings[row], settings["none"])
        self.assertEqual([line for line in settings["none"] if "\tvcs" in line], [])

    def test_safe_directories_are_read_in_scope_order_byte_for_byte(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        settings = Path(work.name, "global")
        settings.write_bytes(b"[safe]\n\tdirectory = /a\n\tdirectory =\n\tdirectory = /b\n")
        unusual = os.fsdecode(b"/caf\xe9")
        environment = {"GIT_CONFIG_GLOBAL": str(settings), "GIT_CONFIG_NOSYSTEM": "1",
                       "GIT_CONFIG_COUNT": "2", "GIT_CONFIG_KEY_0": "safe.directory",
                       "GIT_CONFIG_VALUE_0": "/c", "GIT_CONFIG_KEY_1": "safe.directory",
                       "GIT_CONFIG_VALUE_1": unusual}
        sweep.safe_directories.cache_clear()
        self.addCleanup(sweep.safe_directories.cache_clear)
        with unittest.mock.patch.dict(os.environ, environment):
            self.assertEqual(sweep.safe_directories(), ("/b", "/c", unusual))

    def test_the_callers_safe_directories_are_carried_in(self):
        home = self.folder / "safe-home"
        home.mkdir()
        (home / ".gitconfig").write_text("[safe]\n\tdirectory = /somewhere\n")
        sweep.safe_directories.cache_clear()
        self.addCleanup(sweep.safe_directories.cache_clear)
        with unittest.mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(home / ".gitconfig")}):
            command = sweep.git_command(self.root, "status")
        self.assertIn("safe.directory=/somewhere", command)


class MainTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        d = Path(self.dir.name)
        self.root, self.empty, self.specs = d / "repo", d / "empty", d / "specs"
        for p in (self.root, self.empty, self.specs):
            p.mkdir()
        (self.specs / "a.yaml").write_text("openapi: 3.1.0\n")
        self.env = dict(COMMITTER)
        self.git("init", "-q")
        self.first = self.commit("first")

    def tearDown(self):
        self.dir.cleanup()

    def git(self, *args: str) -> str:
        return subprocess.run(["git", "-C", str(self.root), *args], check=True, env=self.env,
                              capture_output=True, text=True).stdout.strip()

    def commit(self, message: str) -> str:
        self.git("commit", "-q", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def sweep(self, go: str, *argv: str) -> tuple[int, str]:
        """Run the sweep from the repository, with go ahead of the real one."""
        tool = Path(self.dir.name) / "bin" / "go"
        tool.parent.mkdir(exist_ok=True)
        tool.write_text(go)
        tool.chmod(0o755)
        out = io.StringIO()
        path = {"PATH": f"{tool.parent}{os.pathsep}{os.environ['PATH']}"}
        with contextlib.chdir(self.root), redirect_stdout(out), redirect_stderr(out), \
                unittest.mock.patch.dict(os.environ, path):
            code = sweep.main(["-o", str(Path(self.dir.name) / "out"), *argv])
        return code, out.getvalue()

    def test_a_sweep_that_cannot_compare_exits_2(self):
        a_file = self.specs / "a.yaml"
        cases = {"a base that names no commit": ["-b", "no-such-ref", str(self.specs)],
                 "a corpus with no document": ["-b", "HEAD", str(self.empty)],
                 "a build that fails": ["-b", "HEAD", str(self.specs)],
                 "an OUTDIR that cannot be made": ["-b", "HEAD", "-o", str(a_file / "out"),
                                                   str(self.specs)]}
        for case, argv in cases.items():
            with self.subTest(case=case):
                code, out = self.sweep(FAILING_GO, *argv)
                self.assertEqual(code, 2, out)
                self.assertNotIn("Traceback", out)

    def test_gits_error_over_the_base_is_printed_as_text(self):
        code, out = self.sweep(FAILING_GO, "-b", "no-such-ref", str(self.specs))
        self.assertEqual((code, out), (2, "sweep: fatal: Needed a single revision\n"))

    def test_gits_error_over_the_bases_tree_is_printed_as_text(self):
        (self.root / "marker.txt").write_text("at-base\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        tree = self.git("rev-parse", "HEAD^{tree}")
        (self.root / ".git" / "objects" / tree[:2] / tree[2:]).unlink()
        code, out = self.sweep(BUILDING_GO, "-b", "HEAD", str(self.specs))
        self.assertEqual(code, 2, out)
        self.assertEqual(out.splitlines()[-1], "sweep: fatal: not a tree object")

    def test_a_base_a_partial_clone_lacks_is_fetched_with_the_callers_settings(self):
        # The caller's own configuration alone leads to the clone's remote, as a credential helper
        # or an SSH command would, and the remote's upload-pack logs each request it answers.
        folder = Path(self.dir.name).resolve()
        for revision in ("base", "head"):
            for name in ("a.txt", "b.txt", "c.txt"):
                (self.root / name).write_text(f"{name} at {revision}\n")
            self.git("add", "-A")
            self.commit(revision)
        for key in ("uploadpack.allowFilter", "uploadpack.allowAnySHA1InWant"):
            self.git("config", key, "true")
        upload_pack, requests = folder / "upload-pack", folder / "requests"
        upload_pack.write_text(f"#!/bin/sh\necho >>'{requests}'\nexec git upload-pack \"$@\"\n")
        upload_pack.chmod(0o755)
        (folder / "global").write_text(f'[url "file://{folder}/"]\n'
                                       "\tinsteadOf = file:///nowhere/\n")
        reached = {"HOME": str(folder), "GIT_CONFIG_NOSYSTEM": "1",
                   "GIT_CONFIG_GLOBAL": str(folder / "global")}
        self.env.update(reached)
        self.git("clone", "-q", "--filter=blob:none", "file:///nowhere/repo", str(folder / "clone"))
        self.root = folder / "clone"
        self.git("config", "remote.origin.uploadpack", str(upload_pack))
        exports = BUILDING_GO.replace("while", 'case "$PWD" in */base-src) grep -c "at base" a.txt '
                                      "b.txt c.txt >&2 || exit 1;; esac\nwhile", 1)
        for settings, want in (({**reached, "GIT_CONFIG_GLOBAL": os.devnull}, 2), (reached, 0)):
            # GIT_CONFIG names a file git config alone reads, which would hide the partial clone.
            settings = {**settings, "GIT_CONFIG": os.devnull}
            with self.subTest(want=want), unittest.mock.patch.dict(os.environ, settings):
                requests.write_text("")
                code, out = self.sweep(exports, "-b", "HEAD^", str(self.specs))
                self.assertEqual(code, want, out)
                self.assertEqual("sweep: fetching the base's blobs: fatal: " in out, want == 2, out)
                self.assertEqual(requests.read_text(), "\n", "not one request for every blob")

    def test_a_base_the_branch_lacks_is_named_before_the_build(self):
        later = self.commit("later")
        self.git("checkout", "-q", "--detach", self.first)
        code, out = self.sweep(FAILING_GO, "-b", later, str(self.specs))
        self.assertEqual(code, 2, out)
        self.assertIn(f"HEAD does not hold {later[:12]}", out)

    def test_both_sides_are_built_and_compared_and_base_src_removed(self):
        code, out = self.sweep(BUILDING_GO, "-b", "HEAD", str(self.specs))
        self.assertEqual(code, 0, out)
        self.assertIn("sweep: no spec's exit code, IR or diagnostics differ", out)
        self.assertFalse((Path(self.dir.name) / "out" / "base-src").exists(),
                         "base-src outlived the sweep")
        self.assertEqual(len(self.git("worktree", "list").splitlines()), 1)

    def test_an_argument_yielding_no_spec_exits_2_even_beside_a_real_spec(self):
        a_spec = self.specs / "a.yaml"
        notes = self.root / "notes.txt"
        notes.write_text("openapi: 3.1.0\n")
        golden = self.root / "golden.json"
        golden.write_text('{"irVersion": "0.1.0"}\n')
        (self.empty / "readme.txt").write_text("not a spec\n")
        missing = self.root / "no/such/openapi.json"
        for label, bad in (("missing path", missing), ("non-spec .txt", notes),
                           ("non-spec .json", golden), ("directory with no spec", self.empty)):
            with self.subTest(label=label):
                code, out = self.sweep(BUILDING_GO, "-b", "HEAD", str(a_spec), str(bad))
                self.assertEqual(code, 2, out)
                self.assertIn(str(bad.resolve()), out)

    def test_each_arguments_count_is_printed_beside_the_total(self):
        extra = self.root / "b.yaml"
        extra.write_text("openapi: 3.1.0\n")
        code, out = self.sweep(BUILDING_GO, "-b", "HEAD", str(self.specs), str(extra))
        self.assertEqual(code, 0, out)
        self.assertIn("sweep: 2 specs (", out)
        self.assertIn(f"{self.specs.resolve()}=1", out)
        self.assertIn("b.yaml=1", out)

    def test_ir_byte_total_is_independent_of_checkout_and_corpus_paths(self):
        # A stand-in morphic that embeds the spec's path twice (sources + diagnostic), as
        # cmd/morphic does on a dangling external reference.
        path_go = (
            '#!/bin/sh\nwhile [ "$1" != "-o" ]; do shift; done\n'
            f'cat > "$2" <<\'EOF\'\n#!{sys.executable}\n'
            'import json, sys\n'
            'p = sys.argv[-1]\n'
            'doc = {"sources": [{"path": p}], "diagnostics": [{"message": "open " + p}]}\n'
            'print(json.dumps(doc, ensure_ascii=False))\n'
            'EOF\nchmod +x "$2"\n'
        )

        def total_for(cwd: Path, corpus_arg: Path) -> str:
            tool = Path(self.dir.name) / "bin" / "go"
            tool.parent.mkdir(exist_ok=True)
            tool.write_text(path_go)
            tool.chmod(0o755)
            out = io.StringIO()
            path = {"PATH": f"{tool.parent}{os.pathsep}{os.environ['PATH']}"}
            with contextlib.chdir(cwd), redirect_stdout(out), redirect_stderr(out), \
                    unittest.mock.patch.dict(os.environ, path):
                code = sweep.main(["-o", str(Path(self.dir.name) / "out"), "-b", "HEAD",
                                   str(corpus_arg)])
            self.assertEqual(code, 0, out.getvalue())
            m = re.search(r"head exit codes: 0x1; IR bytes: (\d+)", out.getvalue())
            self.assertIsNotNone(m, out.getvalue())
            return m.group(1)

        # Two checkouts whose paths differ in length, sweeping a corpus inside the repo.
        repo_a = Path(self.dir.name) / "a"
        repo_b = Path(self.dir.name) / "abcdefg"
        for repo in (repo_a, repo_b):
            (repo / "testdata").mkdir(parents=True)
            (repo / "testdata" / "x.yaml").write_text("openapi: 3.1.0\n")
            subprocess.run(["git", "-C", str(repo), "init", "-q"], check=True, env=self.env)
            subprocess.run(["git", "-C", str(repo), "add", "-A"], check=True, env=self.env)
            subprocess.run(["git", "-C", str(repo), "commit", "-qm", "init"], check=True,
                           env=self.env)
        self.assertEqual(total_for(repo_a, repo_a / "testdata"),
                         total_for(repo_b, repo_b / "testdata"))

        # Directories outside the repo (including non-ASCII), swept as a file and as a directory.
        ext_a = Path(self.dir.name) / "ext-a"
        ext_b = Path(self.dir.name) / "ext-abcdefg"
        ext_u = Path(self.dir.name) / "ext-café"
        for ext in (ext_a, ext_b, ext_u):
            (ext / "sub").mkdir(parents=True)
            (ext / "sub" / "x.yaml").write_text("openapi: 3.1.0\n")
        self.assertEqual(total_for(repo_a, ext_a / "sub" / "x.yaml"),
                         total_for(repo_a, ext_b / "sub" / "x.yaml"))
        self.assertEqual(total_for(repo_a, ext_a / "sub" / "x.yaml"),
                         total_for(repo_a, ext_u / "sub" / "x.yaml"))
        self.assertEqual(total_for(repo_a, ext_a),
                         total_for(repo_a, ext_b))
        self.assertEqual(total_for(repo_a, ext_a),
                         total_for(repo_a, ext_u))

    def test_base_build_exports_without_a_worktree_and_passes_buildvcs_false(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        check_go = (
            "#!/bin/sh\n"
            f'if [ -e "{self.root}/.git/worktrees" ]; then\n'
            '  echo "worktree directory created" >&2\n'
            "  exit 1\n"
            "fi\n"
            'found_trim=0\n'
            'for arg in "$@"; do\n'
            '  if [ "$arg" = "-trimpath" ]; then found_trim=1; fi\n'
            'done\n'
            'if [ "$found_trim" -ne 1 ]; then echo "missing -trimpath" >&2; exit 1; fi\n'
            'case "$PWD" in\n'
            '  */base-src)\n'
            '    if [ ! -f marker.txt ]; then echo "exported file missing" >&2; exit 1; fi\n'
            '    found_vcs=0\n'
            '    for arg in "$@"; do\n'
            '      if [ "$arg" = "-buildvcs=false" ]; then found_vcs=1; fi\n'
            '    done\n'
            '    if [ "$found_vcs" -ne 1 ]; then echo "missing -buildvcs=false" >&2; exit 1; fi\n'
            '    ;;\n'
            'esac\n'
            'while [ "$1" != "-o" ]; do shift; done\n'
            "printf '#!/bin/sh\\necho {}\\n' > \"$2\"\n"
            'chmod +x "$2"\n'
        )
        code, out = self.sweep(check_go, "-b", "HEAD", str(self.specs))
        self.assertEqual(code, 0, out)
        self.assertFalse((Path(self.dir.name) / "out" / "base-src").exists(),
                         "base-src outlived the build")
        self.assertFalse((self.root / ".git" / "worktrees").exists())

    def test_base_build_clears_a_stale_base_src_before_unpacking(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        out_dir = Path(self.dir.name) / "out"
        stale = out_dir / "base-src" / "stale.txt"
        stale.parent.mkdir(parents=True)
        stale.write_text("from an earlier run\n")
        check_go = (
            "#!/bin/sh\n"
            'case "$PWD" in\n'
            '  */base-src)\n'
            '    if [ -e stale.txt ]; then echo "stale file survived" >&2; exit 1; fi\n'
            '    ;;\n'
            'esac\n'
            'while [ "$1" != "-o" ]; do shift; done\n'
            "printf '#!/bin/sh\\necho {}\\n' > \"$2\"\n"
            'chmod +x "$2"\n'
        )
        code, out = self.sweep(check_go, "-b", "HEAD", str(self.specs))
        self.assertEqual(code, 0, out)
        self.assertFalse((out_dir / "base-src").exists(), "base-src outlived the build")

    def test_export_base_replaces_a_regular_file_at_base_src(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        dest = Path(self.dir.name) / "out" / "base-src"
        dest.parent.mkdir(parents=True)
        dest.write_text("not a directory\n")
        sweep.export_base(self.root, "HEAD", dest)
        self.assertTrue((dest / "marker.txt").is_file())

    def test_export_base_unlinks_a_symlink_without_touching_its_target(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        target = Path(self.dir.name) / "target-dir"
        target.mkdir()
        (target / "keep.txt").write_text("do not delete\n")
        dest = Path(self.dir.name) / "out" / "base-src"
        dest.parent.mkdir(parents=True)
        dest.symlink_to(target)
        sweep.export_base(self.root, "HEAD", dest)
        self.assertFalse(dest.is_symlink())
        self.assertTrue((dest / "marker.txt").is_file())
        self.assertTrue((target / "keep.txt").is_file())

    def test_export_base_leaves_only_dest_beside_it_and_root_untouched(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        dest = Path(self.dir.name) / "out" / "base-src"
        sweep.export_base(self.root, "HEAD", dest)
        self.assertTrue((dest / "marker.txt").is_file())
        self.assertEqual(list(dest.parent.iterdir()), [dest], "a file outlived the export")
        self.assertEqual(self.git("status", "--porcelain", "--ignored"), "")

    def test_export_base_takes_a_relative_dest_against_the_working_directory(self):
        (self.root / "marker.txt").write_text("at-head\n")
        self.git("add", "marker.txt")
        self.commit("add marker")
        (self.root / "rel").mkdir()  # a relative --output read against root would land here
        with contextlib.chdir(self.dir.name):
            sweep.export_base(self.root, "HEAD", Path("rel") / "base-src")
        dest = Path(self.dir.name) / "rel" / "base-src"
        self.assertTrue((dest / "marker.txt").is_file())
        self.assertEqual(list(dest.parent.iterdir()), [dest], "a file outlived the export")
        self.assertEqual(list((self.root / "rel").iterdir()), [], "the export wrote into root")

    def test_export_base_reports_gits_own_error(self):
        dest = Path(self.dir.name) / "out" / "base-src"
        with self.assertRaises(subprocess.CalledProcessError) as caught:
            sweep.export_base(self.root, "0" * 40, dest)
        self.assertEqual(caught.exception.cmd[0], "git")
        self.assertIn(b"not a tree object", caught.exception.stderr)
        self.assertEqual(list(dest.iterdir()), [], "a file was written for a revision with none")

    def test_export_base_refuses_an_entry_whose_name_leaves_dest(self):
        # git mktree takes a ".." entry, which no checkout writes but a tree written by hand holds.
        def written(*args: str, data: str) -> str:
            return subprocess.run(["git", "-C", str(self.root), *args], input=data, check=True,
                                  env=self.env, capture_output=True, text=True).stdout.strip()

        blob = written("hash-object", "-w", "--stdin", data="escaped\n")
        inner = written("mktree", data=f"100644 blob {blob}\tx\n")
        outer = written("mktree", data=f"040000 tree {inner}\t..\n")
        commit = self.git("commit-tree", outer, "-m", "escape")
        dest = Path(self.dir.name) / "out" / "base-src"
        with self.assertRaisesRegex(ValueError, "leaves"):
            sweep.export_base(self.root, commit, dest)
        self.assertFalse((dest.parent / "x").exists(), "an entry was written outside dest")

    def test_export_base_refuses_an_entry_a_link_it_wrote_would_take_outside_dest(self):
        # A hand-written tree may hold a link "a" to ../outside beside a directory "a" holding x,
        # which ls-tree lists in that order, so x would be written through the link.
        def written(*args: str, data: str) -> str:
            return subprocess.run(["git", "-C", str(self.root), *args], input=data, check=True,
                                  env=self.env, capture_output=True, text=True).stdout.strip()

        link = written("hash-object", "-w", "--stdin", data="../outside")
        blob = written("hash-object", "-w", "--stdin", data="escaped\n")
        inner = written("mktree", data=f"100644 blob {blob}\tx\n")
        outer = written("mktree", data=f"120000 blob {link}\ta\n040000 tree {inner}\ta\n")
        commit = self.git("commit-tree", outer, "-m", "escape")
        dest = Path(self.dir.name) / "out" / "base-src"
        with self.assertRaisesRegex(ValueError, "leaves"):
            sweep.export_base(self.root, commit, dest)
        self.assertFalse((dest.parent / "outside").exists(), "an entry was written outside dest")

    def test_export_base_writes_each_blob_as_committed_with_its_mode_and_links(self):
        (self.root / "run.sh").write_text("#!/bin/sh\n")
        (self.root / "run.sh").chmod(0o755)
        (self.root / "notes.txt").write_bytes(b"a\nb\n")
        (self.root / "skipped.md").write_text("kept\n")
        (self.root / "deep" / "er").mkdir(parents=True)
        (self.root / "deep" / "er" / "a b.go").write_text("package er\n")
        (self.root / "link").symlink_to("notes.txt")
        (self.root / ".gitattributes").write_text("*.txt text eol=crlf\nskipped.md export-ignore\n")
        self.git("add", "-A")
        # A submodule's entry names a commit, which holds no file here.
        self.git("update-index", "--add", "--cacheinfo", f"160000,{self.first},sub")
        self.commit("files")
        dest = Path(self.dir.name) / "out" / "base-src"
        sweep.export_base(self.root, "HEAD", dest)
        self.assertFalse((dest / "sub").exists(), "a submodule's entry was written")
        self.assertEqual((dest / "notes.txt").read_bytes(), b"a\nb\n",
                         "an attribute changed a byte")
        self.assertTrue((dest / "skipped.md").is_file(), "export-ignore dropped a file")
        self.assertTrue(os.access(dest / "run.sh", os.X_OK))
        self.assertFalse(os.access(dest / "notes.txt", os.X_OK))
        self.assertEqual(os.readlink(dest / "link"), "notes.txt")
        self.assertEqual((dest / "deep" / "er" / "a b.go").read_text(), "package er\n")


class CrashTest(unittest.TestCase):
    def test_a_missing_tool_exits_2_never_a_verdict(self):
        env = {"PATH": "", "PYTHONDONTWRITEBYTECODE": "1"}
        run = subprocess.run([sys.executable, str(HERE / "sweep.py")], capture_output=True,
                             text=True, env=env)
        self.assertEqual(run.returncode, 2, run.stderr)
        self.assertEqual(run.stdout, "")


class UnheldBaseTest(unittest.TestCase):
    def test_a_base_the_branch_lacks_draws_a_warning(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)

            def commit(name):
                (root / name).write_text(name)
                subprocess.run(["git", "-C", d, "add", name], check=True, env=COMMITTER)
                subprocess.run(["git", "-C", d, "commit", "-qm", name], check=True, env=COMMITTER)
                return subprocess.run(["git", "-C", d, "rev-parse", "HEAD"], check=True,
                                      capture_output=True, text=True).stdout.strip()

            subprocess.run(["git", "init", "-q", d], check=True)
            first = commit("a")
            later = commit("b")
            subprocess.run(["git", "-C", d, "checkout", "-q", "--detach", first], check=True)
            self.assertIsNone(sweep.unheld_base_warning(root, first))
            warning = sweep.unheld_base_warning(root, later)
            self.assertIsNotNone(warning)
            self.assertIn("does not hold", warning)


class DecodeTest(unittest.TestCase):
    def test_a_build_error_that_is_not_utf8_is_reported_not_crashed_on(self):
        with tempfile.TemporaryDirectory() as d:
            go = Path(d) / "go"
            go.write_text("#!/bin/sh\nprintf 'bad \\342\\202 byte\\n' >&2\nexit 1\n")
            go.chmod(0o755)
            env = {**os.environ, "PATH": d + os.pathsep + os.environ["PATH"]}
            with unittest.mock.patch.dict(os.environ, env):
                with self.assertRaises(subprocess.CalledProcessError) as caught:
                    sweep.build(Path(d), "./x", Path(d) / "out")
        self.assertIn("bad \ufffd byte", caught.exception.stderr)


if __name__ == "__main__":
    unittest.main()
