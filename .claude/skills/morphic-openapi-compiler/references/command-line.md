# The morphic command line

What a probe reading the `morphic` command's output depends on: how a shell passes its options, where
its JSON report puts each finding, and what its exit status says. `docs/cli.md` is the reference for
the command; `references/lossless-and-diagnostics.md#compile-and-read-every-finding` says how to read
every finding.

## Give the JSON report no limit or severity flag, and read it at `.findings[].diagnostic`
`json-report-holds-every-finding`

- **Rule.** Pass `--diagnostics-format json` alone: it writes every finding, and the command refuses
  `--diagnostics-per-code-limit` and `--min-severity` beside it with exit 2 (`docs/cli.md#flags`,
  `docs/cli.md#exit-codes`). Read the report by `docs/cli.md#json-report`, a finding at
  `.findings[].diagnostic` and its rated severity at `.findings[].severity`, never as `compile`'s
  IR on stdout, which keeps findings at `.diagnostics`.
- **Why.** Callers paired the limit flag with the JSON report and met exit 2, and read the report
  where `compile`'s IR holds findings (#2494).
- **Probe.** `go run ./cmd/morphic validate --diagnostics-per-code-limit 0 --diagnostics-format json testdata/golden/openapi/petstore.yaml`
  prints the refusal and `exit status 2`;
  `go run ./cmd/morphic compile --diagnostics-format json -o /dev/null testdata/golden/openapi/hint_positions.yaml 2>&1 | jq -c '.findings[0] | keys'`
  prints `["diagnostic","severity"]`.

## Write options out, and read a refused flag from stderr's first line
`options-and-exit-status`

- **Rule.** Write options out or hold them in a zsh array (`opts=(--compiler-option a=b)`), as zsh
  passes a string variable as one argument. A bad flag exits 2 like `--verify`, so read stderr's
  first line. Under `go run`, which exits 1 whenever the program fails, the program's own status is
  the `exit status <n>` line `go run` prints.
- **Why.** A zsh string variable exited 2 (#2044), and two rules named exit 2 for a probe run
  through `go run` (#2539).
- **Probe.** `go run ./cmd/morphic validate --min-severity warning --diagnostics-format json testdata/golden/openapi/petstore.yaml; echo "exit $?"`
  prints the refusal, `exit status 2` and `exit 1`; run on a built binary, it prints `exit 2`.
