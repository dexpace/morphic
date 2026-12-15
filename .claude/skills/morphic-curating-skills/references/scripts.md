# Skill scripts

What a skill's script holds to beyond the Limits in `SKILL.md`: the checks a program it embeds in
another language needs, since the module's own tools never read it, and how it reads git.

## Hold a program a script embeds to its language's formatter and vet
`embedded-program-checked`

- **Rule.** A script that writes a program in another language and runs it, as
  `.claude/skills/morphic-designing-code/scripts/declarations.py` runs Go through `go run`, holds
  that program in its test to the language's own checks: for Go, `gofmt -l` prints nothing over it
  and `go vet` passes. The module's `gofmt`, `go vet` and linters read only its packages, so
  nothing else does. One running git also takes `references/scripts.md#git-options-pinned`.
- **Why.** The Go program `declarations.py` embeds sat outside those tools, and `gofmt -l` listed it
  for a leading blank line (#2551).
- **Probe.** Plant a misformatted line in the embedded program: the script's test reddens.

## Read git through plumbing, with each option its configuration sets pinned as a flag
`git-options-pinned`

- **Rule.** A script running git reads plumbing (`diff-index`, `ls-files`, `rev-parse`) over
  porcelain, and passes as a flag each option git would otherwise take from the caller's
  configuration, such as `-l0` for `diff.renameLimit`. Its test sets each key `git help --config`
  lists for the commands it runs, through `GIT_CONFIG_COUNT`, and holds the output to the run with
  none.
- **Why.** `.claude/skills/morphic-designing-code/scripts/declarations.py` read `git diff`, whose
  added lines `diff.interHunkContext` moved, then `diff-index -M`, whose renames
  `diff.renameLimit=1` dropped (#2560).
- **Probe.** Drop `-l0` from that script's `diff-index` calls: its configuration sweep reddens.
