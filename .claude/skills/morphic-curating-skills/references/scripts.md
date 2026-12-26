# Skill scripts

What a skill's script holds to beyond the Limits in `SKILL.md`: the checks a program it embeds in
another language needs, since the module's own tools never read it, how it runs git and go, and
how small it stays (`references/scripts.md#probe-command-short-script-small`).

## Hold a program a script embeds to its language's formatter and vet
`embedded-program-checked`

- **Rule.** A script that writes a program in another language and runs it, as
  `.claude/skills/morphic-designing-code/scripts/declarations.py` runs Go through `go run`, holds
  that program in its test to the language's own checks: for Go, `gofmt -l` prints nothing over it
  and `go vet` passes. The module's `gofmt`, `go vet` and linters read only its packages, so
  nothing else does. One running git or go also takes
  `references/scripts.md#git-and-go-in-isolation`.
- **Why.** The Go program `declarations.py` embeds sat outside those tools, and `gofmt -l` listed it
  for a leading blank line (#2551).
- **Probe.** Plant a misformatted line in the embedded program: the script's test reddens.

## Run git and go with the caller's configuration and environment set aside
`git-and-go-in-isolation`

- **Rule.** A script's git runs without the caller's `GIT_*` variables, with
  `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_ATTR_NOSYSTEM=1`, the caller's
  `safe.directory` by `-c`, and `core.attributesFile` or `core.excludesFile` at `/dev/null` where a
  command reads it, as git reads XDG files unset. It reads plumbing over porcelain and
  `git archive`, passes `-l0`, `--text` and `--indent-heuristic` against the repository's own, runs
  go with `GOENV=off`, building with `-buildvcs=false`, and first fetches a partial clone's blobs
  (`references/scripts.md#partial-clone-blobs-fetched-first`). Its test holds output alike under
  every key `git help --config` lists, each configuration file and variable.
- **Why.** `.claude/skills/morphic-designing-code/scripts/declarations.py`'s added lines moved
  under `diff.interHunkContext`, and its renames dropped under `diff.renameLimit=1` (#2560);
  pinned flag by flag, it followed `GIT_DIFF_OPTS`, a clean filter and `export-ignore`, and,
  isolated, refused a repository `safe.directory` admitted (#2543).
- **Probe.** Pass the caller's environment to that script's git and go: its sweep reddens.

## Fetch a partial clone's missing blobs before reading a revision, with the caller's settings
`partial-clone-blobs-fetched-first`

- **Rule.** A script reading or checking out a revision's blobs first calls `fetch_missing_blobs`,
  copied from `.claude/skills/morphic-verifying-changes/scripts/sweep.py`, on each revision it
  reads, HEAD among them where a sparse checkout may lack it. That git alone keeps the caller's
  settings: the remote may be reached only through them (an `insteadOf`, a credential helper, an SSH
  command), and it keeps nothing but objects, which no setting changes.
- **Why.** An isolated git fetches missing blobs one request apiece: a sweep lacking 412 took 178 s
  where `git archive`, which asks once, took 5 s, and it exited 2 where the caller's
  settings alone reached the remote (#2543).
- **Probe.** In a script's test, clone with `--filter=blob:none` through a URL only a global
  `insteadOf` rewrites: with the call taken out, reading an older revision fails.

## Keep a Probe's command to three lines and a script to what its lesson needs
`probe-command-short-script-small`

- **Rule.** A Probe's command fits one to three shell lines, and a script holds only what
  `SKILL.md`'s second home allows. A case a script misreads becomes a limit its docstring states,
  never a grammar or table it grows to cover: each line is code a later change maintains, so a short
  command and a stated limit beat a complete reader.
- **Why.** On #2543, `skills_lint.py`'s sed reading grew round after round into a POSIX grammar with
  tables of sed's answers, and a span lister reached nearly 1,500 lines with its tests, until the
  maintainers asked for short commands; both were cut back (#2543).
- **Probe.** `git diff --stat "${main:?}"... -- '.claude/skills/*/scripts/*.py'` lists each script a
  change grows; the report ties each to the lesson that needed it.
