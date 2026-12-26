"""Tests for subjects.

Run: python3.14 -m unittest discover -s .claude/skills/morphic-shipping-prs/scripts
"""
import os
import re
import subprocess
import sys
import tempfile
import unittest
import unittest.mock
from pathlib import Path

import subjects

SCRIPT = Path(__file__).resolve().parent / "subjects.py"
CONVENTIONS = Path(__file__).resolve().parents[4] / "CLAUDE.md"
TITLE = "chore(skills): hold each subject as it lands"
# 66 characters alone and 74 with " (#1311)": over the cap only where it lands.
SIXTY_SIX = "build: read the vet plant's file by its path below the module root"


class CheckTest(unittest.TestCase):
    def test_one_commit_lands_under_its_own_subject(self):
        self.assertEqual(subjects.check(1311, TITLE, [SIXTY_SIX]),
                         [f"commit: 74 characters with '(#1311)', over 72: {SIXTY_SIX}"])

    def test_a_replaced_subject_is_measured_bare(self):
        self.assertEqual(subjects.check(1311, TITLE, [SIXTY_SIX, "test: add a case"]), [])

    def test_a_replaced_subject_still_holds_to_the_cap(self):
        long = "test: " + "x" * 67
        self.assertEqual(subjects.check(1311, TITLE, [long, "test: add a case"]),
                         [f"commit: 73 characters, over 72: {long}"])

    def test_the_title_is_measured_with_the_number(self):
        title = "docs: " + "x" * 64
        self.assertEqual(subjects.check(9, title, ["test: a", "test: b"]),
                         [f"title: 75 characters with '(#9)', over 72: {title}"])
        self.assertEqual(subjects.check(9, title[:-3], ["test: a", "test: b"]), [])

    def test_form_and_period_are_held_on_every_subject(self):
        form = "not type(scope): subject"
        cases = {
            "Fix things": form,
            "wip fix: things": form,
            "fix(): things": form,
            "fix:  things": form,
            "fix: things.": "ends in a period",
            "fix!: things": None,
            "refactor(ir)!: drop a field": None,
        }
        for subject, want in cases.items():
            with self.subTest(subject):
                got = subjects.check(1, TITLE, [subject, "test: add a case"])
                self.assertEqual(got, [f"commit: {want}: {subject}"] if want else [])

    def test_the_types_are_those_the_repository_lists(self):
        listed = re.search(r"Common types: ((?:`[a-z]+`[,.]?\s*)+)", CONVENTIONS.read_text())
        self.assertIsNotNone(listed, "CLAUDE.md no longer lists the commit types")
        types = re.findall(r"`([a-z]+)`", listed.group(1))
        accepted = re.match(r"\(([a-z|]+)\)", subjects.FORM.pattern).group(1).split("|")
        self.assertEqual(sorted(types), sorted(accepted))
        for t in types:
            with self.subTest(t):
                self.assertEqual(subjects.check(1, TITLE, [f"{t}: things", "test: add a case"]), [])


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.repo = Path(self.dir.name)
        self.git("init", "-q", "-b", "main")
        self.commit("chore: start")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "topic")

    def git(self, *args):
        env = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
               "GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@example.com",
               "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@example.com"}
        subprocess.run(["git", *args], cwd=self.repo, env=env, check=True, capture_output=True)

    def commit(self, subject):
        self.git("commit", "-q", "--allow-empty", "-m", subject)

    def run_script(self, *args, environment=None):
        return subprocess.run([sys.executable, str(SCRIPT), *args], cwd=self.repo,
                              capture_output=True, text=True,
                              env={**os.environ, **(environment or {})})

    def owned_by_another(self, settings, environment):
        """The script over a repository uid 65534 owns, the caller's global configuration holding
        settings and its environment adding environment."""
        home = Path(self.dir.name) / "owner-home"
        home.mkdir()
        (home / ".gitconfig").write_bytes(settings)
        for directory, names, files in os.walk(self.repo):
            for name in [directory, *(os.path.join(directory, f) for f in names + files)]:
                os.chown(name, 65534, 65534, follow_symlinks=False)
        return self.run_script("1", TITLE, environment={
            "GIT_CONFIG_GLOBAL": str(home / ".gitconfig"), "GIT_CONFIG_NOSYSTEM": "1",
            **environment})

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0, "chown needs root")
    def test_a_safe_directory_set_for_the_command_is_carried(self):
        r = self.owned_by_another(b"", {"GIT_CONFIG_COUNT": "1",
                                        "GIT_CONFIG_KEY_0": "safe.directory",
                                        "GIT_CONFIG_VALUE_0": str(self.repo)})
        self.assertEqual((r.returncode, "dubious" in r.stderr), (0, False), r.stderr)

    @unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0, "chown needs root")
    def test_an_empty_safe_directory_empties_the_list_as_git_reads_it(self):
        r = self.owned_by_another(
            b"[safe]\n\tdirectory = " + str(self.repo).encode() + b"\n\tdirectory =\n", {})
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("dubious ownership", r.stderr)

    def test_a_merge_of_main_is_no_second_commit(self):
        self.commit(SIXTY_SIX)
        self.git("switch", "-q", "main")
        self.commit("chore: move main")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "topic")
        self.git("merge", "-q", "--no-edit", "main")
        r = self.run_script("1311", TITLE)
        self.assertEqual((r.returncode, r.stdout.splitlines()[0]),
                         (1, f"commit: 74 characters with '(#1311)', over 72: {SIXTY_SIX}"))

    def test_a_merged_in_commit_is_not_counted_where_origin_main_lags(self):
        self.commit(SIXTY_SIX)
        self.git("switch", "-q", "main")
        self.commit("chore: move main")
        self.git("switch", "-q", "topic")
        self.git("merge", "-q", "--no-edit", "main")
        r = self.run_script("1311", TITLE)
        self.assertEqual((r.returncode, r.stdout.splitlines()[0]),
                         (1, f"commit: 74 characters with '(#1311)', over 72: {SIXTY_SIX}"))

    def test_a_stacked_base_is_left_out_when_named(self):
        self.git("switch", "-q", "-c", "base", "main")
        self.commit("the base's own subject")
        self.git("switch", "-q", "-c", "stacked")
        self.commit("test: add a case")
        named = self.run_script("--base", "base", "1311", TITLE)
        self.assertEqual((named.returncode, named.stdout),
                         (0, "subjects: clean (the title and 1 commit subject(s))\n"))
        unnamed = self.run_script("1311", TITLE)
        self.assertEqual((unnamed.returncode, unnamed.stdout.splitlines()[0]),
                         (1, "commit: not type(scope): subject: the base's own subject"))

    def test_a_former_base_is_left_out_beside_main(self):
        self.git("switch", "-q", "-c", "former", "main")
        self.commit("the former base's own subject")
        self.git("switch", "-q", "-c", "moved")
        self.commit("test: add a case")
        for first, second in (("origin/main", "former"), ("former", "origin/main")):
            with self.subTest(first=first):
                r = self.run_script("--base", first, "--base", second, "1311", TITLE)
                self.assertEqual((r.returncode, r.stdout),
                                 (0, "subjects: clean (the title and 1 commit subject(s))\n"))

    def test_mains_own_commits_are_never_the_branchs(self):
        # The branch starts on a main that moved on after its base did, then merges the base.
        self.git("switch", "-q", "-c", "base", "main")
        self.commit("test: the base's work")
        self.git("switch", "-q", "main")
        self.commit("main's own subject, after the base")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "stacked")
        self.git("merge", "-q", "--no-edit", "base")
        self.commit("test: add a case")
        r = self.run_script("--base", "base", "1311", TITLE)
        self.assertEqual((r.returncode, r.stdout),
                         (0, "subjects: clean (the title and 1 commit subject(s))\n"))

    def test_an_unknown_or_empty_base_exits_two(self):
        self.commit("test: add a case")
        # git refuses these bases too, so only the message tells the script's own check apart.
        for base, says in (("no-such-ref", "subjects: fatal:"), (" ", "a base names no branch"),
                           ("", "a base names no branch"), ("origin/", "a base names no branch")):
            with self.subTest(repr(base)):
                r = self.run_script("--base", base, "1311", TITLE)
                self.assertEqual((r.returncode, says in r.stderr), (2, True), r.stderr)

    def test_a_subject_holding_a_unicode_line_boundary_is_one_commit(self):
        # Python's splitlines parts a string at U+2028 and U+0085; git ends a subject at neither.
        subject = "chore: add a thing\u2028to the parser\u0085now"
        self.commit(subject)
        r = self.run_script("9", TITLE)
        self.assertEqual((r.returncode, r.stdout),
                         (0, "subjects: clean (the title and 1 commit subject(s))\n"))
        second = "test: " + subject.removeprefix("chore: ") + "x" * 40
        self.commit(second)
        r = self.run_script("9", TITLE)
        self.assertEqual((r.returncode, r.stdout.split("\n")), (1, [
            f"commit: 75 characters, over 72: {second}",
            "subjects: 1 finding(s) in the title and 2 commit subject(s)", ""]))

    def test_clean_branch_exits_zero(self):
        self.commit(SIXTY_SIX)
        self.commit("test: add a case")
        r = self.run_script("1311", TITLE)
        self.assertEqual((r.returncode, r.stdout),
                         (0, "subjects: clean (the title and 2 commit subject(s))\n"))

    def test_a_push_behind_it_runs_only_when_clean(self):
        self.commit(SIXTY_SIX)
        gated = '"$0" "$1" 1311 "$2" && echo pushed'
        r = subprocess.run(["sh", "-c", gated, sys.executable, str(SCRIPT), TITLE], cwd=self.repo,
                           capture_output=True, text=True)
        self.assertEqual((r.returncode, r.stdout.splitlines()[-1]),
                         (1, "subjects: 1 finding(s) in the title and 1 commit subject(s)"))

    def push(self):
        self.git("update-ref", "refs/remotes/origin/topic", "HEAD")

    def test_a_pushed_commits_finding_refuses_no_push(self):
        long = "test: " + "x" * 67
        self.commit(long)
        self.push()
        self.commit("test: add a case")
        r = self.run_script("--pushed", "origin/topic", "1311", TITLE)
        self.assertEqual((r.returncode, r.stdout.splitlines()), (0, [
            f"pushed commit: 73 characters, over 72: {long}",
            "subjects: 1 finding(s) on pushed commits alone (the title and 2 commit subject(s))"]))

    def test_the_title_and_what_the_push_adds_are_still_held(self):
        self.commit("test: add a case")
        self.push()
        long = "test: " + "x" * 67
        self.commit(long)
        r = self.run_script("--pushed", "origin/topic", "1311", "Fix things")
        self.assertEqual((r.returncode, r.stdout.splitlines()), (1, [
            "title: not type(scope): subject: Fix things",
            f"commit: 73 characters, over 72: {long}",
            "subjects: 2 finding(s) in the title and 2 commit subject(s)"]))

    def test_a_pushed_commit_counts_toward_the_branchs_commits(self):
        # Two commits, so neither lands under its own subject, though one alone is unpushed.
        self.commit("test: add a case")
        self.push()
        self.commit(SIXTY_SIX)
        r = self.run_script("--pushed", "origin/topic", "1311", TITLE)
        self.assertEqual((r.returncode, r.stdout),
                         (0, "subjects: clean (the title and 2 commit subject(s))\n"))

    def test_a_pushed_only_commit_is_held_as_it_lands(self):
        # The squash lands it under its own subject, which a second commit can still displace.
        self.commit(SIXTY_SIX)
        self.push()
        r = self.run_script("--pushed", "origin/topic", "1311", TITLE)
        self.assertEqual((r.returncode, r.stdout.splitlines()), (1, [
            f"commit: 74 characters with '(#1311)', over 72: {SIXTY_SIX}",
            "subjects: 1 finding(s) in the title and 1 commit subject(s)"]))

    def test_a_branch_not_yet_pushed_has_every_commit_held(self):
        self.commit(SIXTY_SIX)
        r = self.run_script("--pushed", "origin/topic", "1311", TITLE)
        self.assertEqual((r.returncode, r.stdout.splitlines()[0]),
                         (1, f"commit: 74 characters with '(#1311)', over 72: {SIXTY_SIX}"))

    def test_a_pushed_ref_naming_no_branch_exits_two(self):
        self.commit("test: add a case")
        for ref in ("", " ", "origin/"):
            with self.subTest(repr(ref)):
                r = self.run_script("--pushed", ref, "1311", TITLE)
                self.assertEqual((r.returncode, "--pushed names no branch" in r.stderr), (2, True),
                                 r.stderr)

    def test_a_number_below_one_exits_two(self):
        r = self.run_script("0", TITLE)
        self.assertEqual((r.returncode, r.stderr.splitlines()[-1:]),
                         (2, ["subjects.py: error: number must be positive, not 0"]))

    def test_an_empty_title_exits_two(self):
        for title in ("", " "):
            with self.subTest(repr(title)):
                r = self.run_script("1311", title)
                self.assertEqual((r.returncode, r.stdout), (2, ""))
                self.assertIn("title is empty", r.stderr)

    def test_cannot_run_exits_two(self):
        self.assertEqual(self.run_script("x", TITLE).returncode, 2)

    def test_missing_origin_main_names_the_ref_and_rule(self):
        self.commit("test: add a case")
        self.git("update-ref", "-d", "refs/remotes/origin/main")
        r = self.run_script("1", TITLE)
        self.assertEqual(
            (r.returncode, r.stdout, r.stderr),
            (
                2,
                "",
                "subjects: origin/main does not resolve; fetch main as origin/main "
                "(.claude/skills/morphic-reviewing-prs/references/rounds.md#review-without-origin)\n",
            ),
        )


if __name__ == "__main__":
    unittest.main()


# A value for each configuration key that would change what git log or rev-parse prints if it
# reached git; every other key git documents takes "1", as the script sets the caller's
# configuration aside and no value reaches git.
VALUES = {"i18n.logOutputEncoding": "UTF-16", "log.showSignature": "true", "core.abbrev": "4"}
# What a user's or the system's configuration file would hold to change what git log prints.
CONFIGURATION = "[i18n]\n\tlogOutputEncoding = UTF-16\n"


def documented_keys():
    """Each key git help --config documents, a <...> in it naming sweep; none where git lists
    none."""
    done = subprocess.run(["git", "help", "--config"], capture_output=True, text=True)
    if done.returncode != 0:
        return []
    return sorted({re.sub(r"<[^>]*>", "sweep", key) for key in done.stdout.split()
                   if "." in key and not key.startswith(".")})


def every_key():
    """GIT_CONFIG_COUNT and its pairs setting every documented key and every key VALUES gives."""
    values = dict(VALUES)
    for key in documented_keys():
        values.setdefault(key, "1")
    environment = {"GIT_CONFIG_COUNT": str(len(values))}
    for index, (key, value) in enumerate(sorted(values.items())):
        environment[f"GIT_CONFIG_KEY_{index}"] = key
        environment[f"GIT_CONFIG_VALUE_{index}"] = value
    return environment


class IsolationTest(unittest.TestCase):
    """The subjects are read alike whatever configuration or environment the caller's git would
    read: every key git documents, the user's, the system's and the XDG configuration, and git's
    own variables."""

    setUp, git, commit, run_script = (ScriptTest.setUp, ScriptTest.git, ScriptTest.commit,
                                      ScriptTest.run_script)

    def test_the_subjects_are_read_alike_whatever_git_the_caller_configures(self):
        self.commit("Fix the thing.")
        self.git("update-ref", "refs/remotes/origin/topic", "HEAD")
        self.commit("chore: add a thing")
        folder = Path(self.dir.name) / "configuration"
        for directory in (folder / "home", folder / "xdg" / "git", folder / "other"):
            directory.mkdir(parents=True)
        for name in ("global", "home/.gitconfig", "xdg/git/config"):
            (folder / name).write_text(CONFIGURATION)
        other = folder / "other"
        for args in (["init", "-q", "-b", "main"], ["commit", "-q", "--allow-empty", "-m", "x"]):
            subprocess.run(["git", *args], cwd=other, check=True, capture_output=True,
                           env={**os.environ, "GIT_CONFIG_GLOBAL": os.devnull,
                                "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "a",
                                "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_NAME": "a",
                                "GIT_COMMITTER_EMAIL": "a@example.com"})
        rows = {
            "every documented key": every_key(),
            "GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS":
                                      "'i18n.logoutputencoding'='UTF-16'"},
            "GIT_CONFIG_GLOBAL": {"GIT_CONFIG_GLOBAL": str(folder / "global")},
            "GIT_CONFIG_SYSTEM": {"GIT_CONFIG_SYSTEM": str(folder / "global")},
            "HOME": {"HOME": str(folder / "home")},
            "XDG_CONFIG_HOME": {"XDG_CONFIG_HOME": str(folder / "xdg"),
                                "HOME": str(folder / "nowhere")},
            "GIT_DIR": {"GIT_DIR": str(other / ".git")}}
        # Each row runs as a branch not yet pushed and as one whose first commit is pushed.
        runs = {(): 1, ("--pushed", "origin/topic"): 0}
        for flags, exit_code in runs.items():
            alone = self.run_script(*flags, "1", TITLE)
            self.assertEqual(alone.returncode, exit_code, alone.stdout + alone.stderr)
            self.assertIn("Fix the thing.", alone.stdout)
            for row, environment in rows.items():
                with self.subTest(row=row, flags=flags):
                    done = self.run_script(*flags, "1", TITLE, environment=environment)
                    self.assertEqual((done.returncode, done.stdout, done.stderr),
                                     (alone.returncode, alone.stdout, alone.stderr))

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
        subjects.safe_directories.cache_clear()
        self.addCleanup(subjects.safe_directories.cache_clear)
        with unittest.mock.patch.dict(os.environ, environment):
            self.assertEqual(subjects.safe_directories(), ("/b", "/c", unusual))

    def test_the_callers_safe_directories_are_carried_in(self):
        home = Path(self.dir.name) / "safe-home"
        home.mkdir()
        (home / ".gitconfig").write_text("[safe]\n\tdirectory = /somewhere\n")
        subjects.safe_directories.cache_clear()
        self.addCleanup(subjects.safe_directories.cache_clear)
        with unittest.mock.patch.dict(os.environ, {"GIT_CONFIG_GLOBAL": str(home / ".gitconfig")}):
            command = subjects.git_command("log")
        self.assertIn("safe.directory=/somewhere", command)
