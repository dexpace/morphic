# Reuse and maintainability

The angle that asks whether the change writes code someone else could maintain, as every line the
repository owns is one more to keep: anything the tree, the standard library or a maintained library
already holds, anything written twice, and whether what needs no morphic concept stays apart from
what does. It loads `morphic-designing-code`, whose rules decide when sites share one implementation
and where code with no domain lives.

1. Search for what each addition already has, in the code and the harness
   (`references/reuse.md#mechanism-exists`,
   `references/reuse.md#search-the-harness-and-tool-docs`), and for a library that could own each
   piece that is not Morphic's concern (`references/reuse.md#maintained-library-first`).
2. For each behaviour two sites share, weigh one implementation
   (`.claude/skills/morphic-designing-code/references/design-rules.md#share-only-what-means-the-same`),
   and for each reader a new caller reuses, whether its fallback suits that caller's decision
   (`.claude/skills/morphic-designing-code/references/design-rules.md#fallback-suits-the-decision`).
3. Separate each domain-free piece from the domain code around it
   (`.claude/skills/morphic-designing-code/references/design-rules.md#domain-free-code-lives-apart`).

A finding names each copy or library, the one kept and where the shared form lives. The matrix is
each addition with what each search returned.

## A new helper, check, walk, algorithm or golden may already exist
`mechanism-exists`

- **Rule.** For each helper, check, walk, algorithm or golden the change adds, search for one that
  already answers it: in the standard library and the module's dependencies, then in the tree, by
  the concept's vocabulary across code, `*_test.go` and `testdata/`, by bodies alike once renamed
  (a `go/ast` scan, and `dupl` under the golangci-lint the `Makefile` pins), by comments saying
  "mirrors" or "as X does", and in the harness
  (`references/reuse.md#search-the-harness-and-tool-docs`). Search the change's own hunks against
  one another the same way. Each copy found is a finding: call the one, or say why the two stay
  apart.
- **Why.** A new census duplicated an unwitnessed-facts golden CI already held (#1005). Three scalar
  hoisters differed in three inputs, so #147's missing constraints were fixed in each (#834).
- **Probe.** The report names each search and its hits.

## Search the harness for each addition, and a tool's own docs before judging its command
`search-the-harness-and-tool-docs`

- **Rule.** Search the harness's oracles and case generators (`internal/harness`,
  `internal/harness/openapicases`, run by `go run ./cmd/morphic-harness -cases full`) for each
  addition, a rule or Probe a skill change adds included: a comparison a case axis could make is
  filed as that axis, not kept as prose. Before judging a command a rule prescribes, read its
  tool's own source or `--help`.
- **Why.** #2379 held #2372's lesson as rules asking for hand-written one-hop and two-hop `$ref`
  twins, which the spelling oracle compares once the cases write them (#2404). `-cases full` read
  as useless until `cmd/morphic-harness/main.go` showed it reports only what the records leave
  unexplained (#2405).
- **Probe.** `git grep -n -i '<concept>' -- internal/harness cmd/morphic-harness` lists the oracles
  and case axes naming a concept, and `go run ./cmd/morphic-harness -h` what `-cases` reports.

## Let a maintained library own what is not Morphic's to maintain
`maintained-library-first`

- **Rule.** For each piece the change writes that is not Morphic's concern, such as a grammar, a
  codec or a file write, look for a maintained library owning it: the standard library,
  `golang.org/x`, `go.mod`'s modules, then a new one. Adopt one a probe shows doing the job on
  every input the piece meets, whose license and upkeep fit, and which the layering admits (`ir/`
  imports the standard library alone). Pin each behaviour relied on with a test, as
  `docs/parser-library.md` pins the parser library.
- **Why.** Hand-written pointer decoding gave way to `jsontext.Pointer` (#834) and file replacement
  to `renameio` (#1009), while the parser library's unbounded `$ref` recursion came back into the
  compiler (#558).
- **Probe.** The report names each library weighed, the hits of
  `gh issue list --state all --limit 1000 --search "<library>"`, and its probe.
