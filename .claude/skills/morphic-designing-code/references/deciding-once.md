# Deciding once

Where a fact is decided, once and by one implementation, what a remembered reading's key holds,
and how several declarations of one thing fold into it.
`references/design-rules.md` holds the other design rules.

## Decide a fact once, or ask the code that decides
`decide-once`

- **Rule.** Decide a fact one phase sets and another reports or acts on once, recording it on the
  value read later or asking the deciding code; a phase that cannot says why in a comment. Call
  library readings (`.claude/skills/morphic-lowering-openapi/references/openapi-lessons.md#reuse-library-readings`,
  `.claude/skills/morphic-lowering-openapi/references/openapi-lessons.md#override-a-library-misreading`);
  a mirror stays only where no library call answers, held by a differential
  (`.claude/skills/morphic-lowering-openapi/references/openapi-lessons.md#mirror-library-read-rules-exactly`,
  `.claude/skills/morphic-lowering-openapi/references/openapi-lessons.md#acyclic-trees`).
- **Why.** In `compilers/openapi/internal/schema`, `disjoint` parted from `disjointAtoms` (#2077);
  `declaresPositionScoped` drifted thrice (#138, #1053, #2009); #1016 and #2132 deleted copies
  (#2280).
- **Probe.** Find each predicate behind a message or later phase (`git grep -n`) and compile a grid
  over kinds, value sets and formats (#2077's `EnumEnum`/`ConstConst`/`StrEnum`).

## Implement a specification rule once across all spellings
`one-rule-one-implementation`

- **Rule.** A lowering rule the specification states once for every place it can be written is
  implemented once, each spelling reaching it. An implementation per spelling leaves mixed spellings
  to none of them.
- **Why.** Separate `oneOf`/`anyOf` lowerings for standalone schemas, beside `allOf` and on `allOf`
  entries left a `oneOf` beside an `allOf` whose partner sat on an entry to fall between them
  (#2110, #2129).
- **Probe.** Write the mixed spelling (a `oneOf` beside an `allOf` whose partner sits on an entry)
  and compile it beside each pure spelling.

## Fold several declarations of one thing from the whole set
`fold-the-whole-set`

- **Rule.** A merge of several declarations of one thing chooses from all of them at once, never
  folding each into what the ones before it left (where it cannot, it folds in steps by
  `references/deciding-once.md#stage-a-stepwise-fold`); refuses values the result cannot admit
  before any first-wins tiebreak; reports every drop; and bounds any pairwise judgement it makes.
  Sweep it with three declarations in all six orders, as pairs cannot show a chain's order
  dependence.
- **Why.** #1000's allOf merge first folded a field's declarations as a chain, so
  `int32, uint32, uint16` reported an overlap and kept `uint32` verbatim while
  `uint16, int32, uint32` reported nothing; a 741-pair sweep was clean, and only triples showed it
  (#1000).
- **Probe.** The triple sweep in every order gives each result and report alike, up to the ties
  the merge reports.

## Stage a stepwise fold's nodes and register them once
`stage-a-stepwise-fold`

- **Rule.** Where a fold cannot choose from the whole set at once
  (`references/deciding-once.md#fold-the-whole-set`) and runs in steps, each making a node at an ID
  the type registry holds once, hold each step's node in a working set keyed by that ID, read that
  set before the registry at every later step, and register once after the last step, so only the
  final node is registered and one no later step keeps never is.
- **Why.** A ring of three models each redeclaring `id` as another enum, folded pairwise with each
  step registered, ended in `compile/registry-refused` and kept the first fold's `b, c, d` where the
  intersection of all three is `c, d` (#2370).
- **Probe.** `references/deciding-once.md#fold-the-whole-set`'s triple sweep compiles with no
  `compile/registry-refused` and to one registry; with a mutant registering each step's node, it
  reports that code.

## Key a memoized reading on everything it reads that can vary
`remembered-reading-keys-what-it-reads`

- **Rule.** A memoized reading's key (`Memoize` in
  `compilers/openapi/internal/schemactx/schemactx.go`) holds everything the reading reads that can
  differ between callers: the context's document, through it its dialect, and what any injected
  callback or interface varies by (`references/deciding-once.md#injected-callbacks-in-cache-key`).
  `admissionsIn` in `compilers/openapi/internal/schema/admission.go` keys value-match checks by the
  asking dialect.
- **Why.** #1996 keyed an `allOf` decision by schema alone while reading `c.SchemaRules()`, leaking
  the first caller's dialect across documents (#2093).
- **Probe.** List what the reading and its callees read off the context
  (`references/deciding-once.md#context-reads-listed-by-type`); each that can differ between
  callers sits in the key.

## Key a memoized reading on what an injected callback or interface varies by
`injected-callbacks-in-cache-key`

- **Rule.** Any callback or interface passed to a memoized reading, as the receiver or a parameter
  of the caller of `Memoize` or a field of one, is audited too: the cache key includes what its
  results vary by, or it returns the same result for every caller, listed by type
  (`.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-a-typed-mechanism-by-type`).
- **Why.** `merge` reads through an injected `FieldDeclarationContext` returning per asking
  document, which no context read shows (#2319).
- **Probe.** `go run golang.org/x/tools/cmd/callgraph -algo cha -format '{{define "v"}}{{.Name}}{{$u:=.Type.Underlying}}{{if eq (printf "%T" $u) "*types.Pointer"}}{{$u = $u.Elem.Underlying}}{{end}}:{{printf "%T" $u}}{{if eq (printf "%T" $u) "*types.Struct"}}{{range $j := $u.NumFields}} .{{($u.Field $j).Name}}:{{printf "%T" ($u.Field $j).Type.Underlying}}{{end}}{{end}} {{end}}{{.Callee}}|{{.Caller}}|{{with .Caller.Signature.Recv}}{{template "v" .}}{{end}}{{range $i := $.Caller.Signature.Params.Len}}{{template "v" ($.Caller.Signature.Params.At $i)}}{{end}}' ./compilers/... | grep -E '^[^|]*Memoize.*types\.(Interface|Signature)'`
  lists each, `error` and `any` included, a closure under its own: `operation.readSchema`, whose
  key's `part` pairs with `branch.read`.

## List a memoized reading's context reads by type
`context-reads-listed-by-type`

- **Rule.** List what a reading and its callees read off a `schemactx.Context` or
  `servicectx.Context` by type
  (`.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-a-typed-mechanism-by-type`):
  each call to a method of a type those packages declare, by `callgraph -algo cha`, as
  `-algo static` skips a closure passed as a value, a reading's own body included; and each read
  of their exported fields by name, other types' fields of that name included, so each line is
  read.
- **Why.** A grep by the names most lowerings give a context missed `there.Rules()` and calls
  through `dc`, `use`, `in` and `entryCtx` (#2379).
- **Probe.** `go run golang.org/x/tools/cmd/callgraph -algo cha -format '{{.Filename}}:{{.Line}} {{.Callee}}' ./compilers/... | grep -E '/(schemactx|servicectx)\.[[:alnum:]_]+\)\.'`
  lists `compilers/openapi/internal/schema/canonicalkeyword.go:49`; with
  `f=$(for p in ./compilers/openapi/internal/{schemactx,servicectx}; do go doc $p Context; done | awk '/^\t[A-Z]/ {print $1}' | paste -sd'|' -)`,
  `grep -rnE "\.($f)([^[:alnum:]_]|$)" --include='*.go' compilers` lists the field reads.
