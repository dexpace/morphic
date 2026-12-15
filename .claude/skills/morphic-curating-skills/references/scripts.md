# Skill scripts

What a skill's script holds to beyond the Limits in `SKILL.md`: the checks a program it embeds in
another language needs, since the module's own tools never read it, and how it runs git and go.

## Hold a program a script embeds to its language's formatter and vet
`embedded-program-checked`

- **Rule.** A script that writes a program in another language and runs it, as
  `.claude/skills/morphic-designing-code/scripts/declarations.py` runs Go through `go run`, holds
  that program in its test to the language's own checks: for Go, `gofmt -l` prints nothing over it
  and `go vet` passes. The module's `gofmt`, `go vet` and linters read only its packages, so
  nothing else does. One running git or go also takes `references/scripts.md#git-and-go-in-isolation`.
- **Why.** The Go program `declarations.py` embeds sat outside those tools, and `gofmt -l` listed it
  for a leading blank line (#2551).
- **Probe.** Plant a misformatted line in the embedded program: the script's test reddens.

## Run git and go with the caller's configuration and environment set aside
`git-and-go-in-isolation`

- **Rule.** A script running git builds each command's environment afresh, with no `GIT_*`
  variable the caller set, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1` and
  `-c core.attributesFile=/dev/null`, so only the repository's own configuration and attributes
  apply, the caller's `safe.directory` carried through by `-c`. It reads plumbing over porcelain
  and `git archive`, passes `-l0` and `--text` against the repository's own, and runs go with
  `GOENV=off`. Its test sets each key `git help --config` lists and each variable git and go read,
  holding the output to a run with none.
- **Why.** `.claude/skills/morphic-designing-code/scripts/declarations.py`'s added lines moved
  under `diff.interHunkContext`, and its renames dropped under `diff.renameLimit=1` (#2560);
  pinned flag by flag, it followed `GIT_DIFF_OPTS`, a clean filter and `export-ignore`, and,
  isolated, refused a repository `safe.directory` admitted (#2543).
- **Probe.** Pass the caller's environment to that script's git and go: its configuration sweep
  reddens.
