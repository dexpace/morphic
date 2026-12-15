# Skill scripts

What a skill's script holds to beyond the Limits in `SKILL.md`: the checks a program it embeds in
another language needs, since the module's own tools never read it.

## Hold a program a script embeds to its language's formatter and vet
`embedded-program-checked`

- **Rule.** A script that writes a program in another language and runs it, as
  `.claude/skills/morphic-designing-code/scripts/declarations.py` runs Go through `go run`, holds
  that program in its test to the language's own checks: for Go, `gofmt -l` prints nothing over it
  and `go vet` passes. The module's `gofmt`, `go vet` and linters read only its packages, so
  nothing else does.
- **Why.** The Go program `declarations.py` embeds sat outside those tools, and `gofmt -l` listed it
  for a leading blank line (#2551).
- **Probe.** Plant a misformatted line in the embedded program: the script's test reddens.
