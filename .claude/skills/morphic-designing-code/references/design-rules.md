# Design rules

How new code keeps scaling with the document, takes the next format and emitter without a rewrite,
and stays simple. Each rule is a cost a later refactor or performance change had to pay.
`references/deciding-once.md` holds the rules on deciding a fact once and folding declarations, and
`references/type-size.md` those on a type's method cap, a package's phases and a struct's layout.

## Write a function of what it reads; split a type or package as it grows
`functional-core`

- **Rule.** A lowering, check, pass or helper is a function of its inputs (context, document,
  options) returning its value and diagnostics (in `irverify`, its violations). A run's
  accumulators are its owning function's locals, bar `references/design-rules.md#shared-run-state`.
  A method belongs on a type only to read or guard its state. A type nearing the method cap splits
  by the state its methods read (`references/type-size.md#function-or-method-over-a-type-counts`),
  a package past 300 free functions by phase (`references/type-size.md#split-a-package-by-phase`).
- **Why.** The OpenAPI lowerer reached 159 methods on 13 fields without one long function, until
  #217 dissolved it into functions of an immutable context. The cap now holding it counts
  `compilers/` alone (#1159).
- **Probe.** For a type outside `compilers/`, against `maxMethodsPerType`:
  `git grep -hE '^func \(([[:alnum:]_]+ )?\*?<Type>(\[[^]]*\])?\) ' -- ':(glob)<dir>/*.go' ':!*_test.go' | wc -l`.

## Share a run-wide holder through one pointer, and say what it changes
`shared-run-state`

- **Rule.** A run's accumulators are the owning function's locals
  (`references/design-rules.md#functional-core`), unless every walk needs one, as a memo or a record
  read after walks return. Such a holder sits behind one pointer in the context, and its field says
  why copies share it and whether it can change what another lowering reads. One that cannot is
  preferred; one that can, as a budget counted down across walks does, says which result, and the
  context's documentation stops calling it immutable.
- **Why.** The rule named none of the holders `schemactx.Context` already shared, and a context
  documented as immutable gained one that changed a result (#1436).
- **Probe.** `awk '/^type (Context|shared|loaded|Promoter) struct/,/^}/' compilers/openapi/internal/{schemactx,servicectx,promotion}/*.go | grep -E '^[[:space:]]+[[:alnum:]_]+ '`
  lists their fields, each holder among them read for both statements.

## Read a document once per run, through a shared walk or index
`read-once-per-run`

- **Rule.** A new check, lowering or pass needing a whole-document fact reads a walk or index built
  once per run, adding a visitor to `ir.WalkDocument`
  (`references/design-rules.md#prune-a-visitor-to-its-parent-types`) or a field to the run's index,
  never its own scan per query; a memoized reading takes
  `references/deciding-once.md#remembered-reading-keys-what-it-reads`. Compute a fact once, at its
  owning level: a path item's, not per operation it mounts.
- **Why.** Each repeat was removed later: two parses and four walks per compile (#340), seventeen
  walks per `irverify.Verify` (#1125), two walks building one list (#290), a scan per pointer hop
  making resolution quadratic (#379), and per-operation path item entries (#414).
- **Probe.** Count walks per run
  (`.claude/skills/morphic-measuring-performance/references/cost-tests.md#counting-seam-for-optimizations`)
  and work at n, 2n and 4n
  (`.claude/skills/morphic-measuring-performance/references/cost-tests.md#count-work-not-wall-clock`).

## Read another node's source schema through bindings, not the registry
`read-the-source-not-the-registry`

- **Rule.** A lowering deciding one node's fields from another reads that node's source schema
  through the bindings, not its registry node (`Node`, `NodeAt` in `compilers/compilerkit/types.go`),
  except a node the position's build registered beforehand, its own or one at an ID only it mints,
  such as an inline variant `buildsVariants` in `compilers/openapi/internal/schema/variant.go` says
  the schema builds itself. A `$ref`'d variant is another declaration's node.
  `TestRegistryReads_HeldToTheBaseline` fails each new read unless it replaces one.
- **Why.** A referenced node registers when its own declaration lowers or its build returns, so
  reading the registry made #1977's draft `order-dependent` on a `$ref` cycle (`U`/`C`/`D`/`H`)
  (#1978); whether a build may read its own nodes went unsaid (#2350).
- **Probe.** `go run ./cmd/morphic-harness <spec>` over a spec declaring the read node after the
  reader, and #1978's `$ref` cycle.

## Prune or filter a visitor to its parent types
`prune-a-visitor-to-its-parent-types`

- **Rule.** A visitor reading a type only a few others, its parent types, hold names them: one
  selecting by type declares an `ir.WalkFilter` (`ir.FilteredVisitor`), as `checkInferred` in
  `ir/irverify/inferred.go` does; one selecting by path returns false off that path, as
  `checkStreamingModes` in `ir/irverify/kinds.go` does, taking no filter since a filter descends
  past every skipped value. Each takes a test failing on a missed parent type and a counting seam
  showing fewer values visited.
- **Why.** `checkStability`, written unfiltered for a type only operations and groups carry, made
  `irverify.Verify` over the golden spec about 4% slower than the pruned walk (#1229); two more
  checks shared that shape (#1267).
- **Probe.** A document holding more outside the parent types shows a pruned visitor the same values
  and a filtered visitor fewer than the walk reaches.

## Give a value with a form a type of its own
`type-the-form`

- **Rule.** A value with a form, such as a pointer, a joined list, a locator of several kinds,
  "none" or "no bound", gets a type: a checking constructor, a field per kind, and an absent state
  the type spells (comma-ok, or a meaningful zero), never a string or int by convention. In the IR,
  `irverify` checks the form too.
- **Why.** Each convention was replaced once it broke: pointers built and split by hand (#515),
  three locator kinds in one string the CLI misprinted (#549), a marker list stored malformed and
  unverified (#1142), and "no bound" spelled four ways beside `-1` for none, two of whose
  disagreements were bugs (#1140).
- **Probe.** This lists what to type or justify:
  `git diff origin/main...HEAD -- '*.go' ':!*_test.go' | grep -nE '^\+.*(((return|case|[=!<>]=|:?=|[:,<>]) |[({])-1([^[:alnum:]_]|$)|strings\.(Split|Join)\()'`.

## Declaration naming form
`name-what-it-holds`

- **Rule.** A name is the domain's term, written out, for what it declares: the specification's
  (`allOfEntryFoldingOf`, not `voicesAmong`), true of the thing (`TreeSummary`, not an `Index`
  indexing nothing), a question for a bool (`HasFilename`), and its type's noun for a parameter
  (`schema`, not `s`). One letter names only a loop counter, receiver, comparison pair or
  standard-library convention (`t *testing.T`). Figurative words, abbreviations (bar `ctx`, `err`,
  `tc` for a table case, and `pkg`/`pkgs` and `typ` for the keywords `package` and `type`) and nouns
  another package or Words table uses otherwise (`references/design-rules.md#one-sense-per-word`)
  are renamed, not explained in comments; the word follows
  `references/design-rules.md#term-an-engineer-would-use`.
- **Why.** Coined names left code and IR unreadable (#2130); `tc`, `pkg`/`pkgs` and `typ` remain
  unambiguous idioms (#2416, #2613).
- **Probe.** `references/design-rules.md#one-letter-names-by-kind` lists one-letter names;
  `references/design-rules.md#read-each-declared-name` reads the rest, and
  `references/design-rules.md#read-comments-after-a-rename` a tool's rename.

## Hold each word in a Words table to its one sense, and list new terms there
`one-sense-per-word`

- **Rule.** Terms defined in `docs/ir/README.md#words`, the Words table opening
  `docs/compilers/openapi.md`, and `docs/emitters/README.md#words` hold their fixed sense across
  code, comments, and documents. A new term, chosen by
  `references/design-rules.md#term-an-engineer-would-use`, joins the matching table. Retired words
  are held by `references/design-rules.md#retired-words-in-their-scope`.
- **Why.** At 7ac4686c7 (#2354), `docs/compilers/openapi.md` wrote *entry* for an `allOf` element
  and for an Unmodeled entry and *stand* in several senses, and the schema code's comments coined
  *voice* and *ledger*, which no document defined.
- **Probe.** This lists a defined word's uses, each read for its sense:
  `git grep -n -w -i -F -e '<word>' -- . ':!*testdata/*'`.

## Omit the words the OpenAPI rules retire, in their document and the compiler
`retired-words-in-their-scope`

- **Rule.** In `docs/compilers/openapi.md` and `compilers/openapi`, which #2439 moved to the rules'
  words, a word retired under the Words table is not added, bar a diagnostic code, rule key or
  code name retaining it; elsewhere it retires nothing. Read a hit of *reach*, *verdict*, *meet* or
  *join*, retired in one sense, or *body*, an HTTP body alone, for its sense.
- **Why.** The probe read every path and sense, listing 54 lines of #2512's `e35765a34`, none in
  scope (#2517), and no file name, identifier part or unlisted inflection, passing
  `nullverdict`, `keeperSpec` and `meeting` (#2438).
- **Probe.** The words, added lines with identifiers split, then files:
  `w='stand(s|ing)?|stood|voic(e[sd]?|ing)|claim[a-z]*|ledgers?|elect[a-z]*|beat[a-z]*|win(s|ning|ners?)?|won|los(e(s|rs?)?|ing|t)|keepers?|meet[a-z]*|met|join[a-z]*|reach[a-z]*|silent|inert|verdicts?|plant(s|ed|ing)?|witness(es|ed|ing)?|redden(s|ed|ing)?|bit(es?|ing)|bod(y|ies)'`;
  `git diff origin/main...HEAD -U0 -- docs/compilers/openapi.md compilers/openapi | sed -E '/^\+/!d; /^\+\+\+ /!s/([[:lower:][:digit:]])([[:upper:]])|([[:upper:]])([[:upper:]][[:lower:]])|_/\1\3 \2\4/g' | grep -iwE "^\+\+\+|$w"`;
  `git diff origin/main...HEAD --name-only --diff-filter=AR -- compilers/openapi | grep -iE 'stand|stood|voice|claim|ledger|elect|beat|winner|loser|keeper|meet|join|silent|inert|verdict|plant|witness|redden|bit(e|ing)|reach|bod(y|ie)'`.

## Read each name a change declares against what it holds
`read-each-declared-name`

- **Rule.** Read every name the diff declares, a local, a field, a test helper or a function,
  beside the value it holds where it is used: a word naming another thing passes every grep, as
  `encoded` did for a decoded value. Rename it by
  `references/design-rules.md#name-what-it-holds`.
- **Why.** `whole`, `encoded`, `unencoded` and `invalid` passed the one-letter grep and a first
  reading of the type table's packages, found a round later (#2240 at #2305's `006e245ff`); a test
  field `tableRow` held a kind (#2241 at #2305's `ac199cb0b`).
- **Probe.** `python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py identifiers`
  lists each name Go declares on the lines a change adds, bar `_`, a dot import, a package clause and
  a one-letter name where `references/design-rules.md#one-letter-names-by-kind` passes one.

## After a tool renames a declaration, read every comment naming the old or the new word
`read-comments-after-a-rename`

- **Rule.** After `gopls rename` or another tool renames a declaration, read each comment line the
  rename changed and each comment still naming the old word: `gopls` rewrites the word in the
  declaration's own doc comment, prose included, and leaves every other comment naming the
  declaration as it was. The build, `go vet` and the linters pass both.
- **Why.** gopls v0.24.0 renamed `written` to `writtenAsSchema` and wrote "the schema as
  writtenAsSchema" in its doc comment, leaving "Use calls written" beside it; renaming #2354's
  shadowed package-level names met it in every package touched (#2479).
- **Probe.** `git diff -U0 | grep -E '^[-+][[:space:]]*//'` lists the comment lines the rename
  changed, and `git grep -n -w '<old>' -- '*.go'` the comments still naming the old word.

## Hold each one-letter name a change declares
`one-letter-names-by-kind`

- **Rule.** Hold each one-letter name the probe lists, a type, function, method, label or import,
  a parameter or result of any function or function type, a struct field, constant or variable, to
  `references/design-rules.md#name-what-it-holds`. The probe passes a receiver, a type parameter, a
  `for` or `range` statement's first variable, a parameter list's leading pair of one-letter names
  sharing a type (`(a, b T)`) and `t`, `b`, `f` or `m` typed as a `testing` type. An
  `internal/lintrules` analyzer waits on #2410.
- **Why.** A first probe read only an unwrapped function with no receiver, listing 1 of #2393's 6
  one-letter names; its successor, reading lines, missed named results, interface and wrapped
  parameters, constants and array types (#2503), and the parse-based one types, functions, labels
  and imports (#2543).
- **Probe.** `python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py names` lists
  them on the lines a change adds.

## Domain-term sources
`term-an-engineer-would-use`

- **Rule.** A name or a normative term takes its word, in the sense its source gives it, from the
  source format's specification first, else from compilers, type systems, SDK generators or Go.
  `CLAUDE.md`'s "Domain terminology" says what fails, and what becomes of a document here that uses
  another word: it is no source.
- **Why.** Code copied the documents' figurative "travels as", and this rule kept it (#2395);
  `beside`, for "adjacent keywords", and `decisions`, an activity, placed nothing (#2532).
- **Probe.** For each added name, or each term it composes, quote a specification, compiler, type
  system, SDK generator or Go package using it so; rename one with none. Its senses:
  `git grep -n -w -i -F -e '<word>' -- . ':!*testdata/*'`.

## Domain terminology
`domain-terminology`

- **Rule.** Each name a change writes passes `CLAUDE.md`'s "Domain terminology", which says what is
  a name, which kinds fail, and how a heading, a rule key, a test's scenario and an identifier are
  read. Its word comes from `references/design-rules.md#term-an-engineer-would-use`. In review, a
  failing name is an `issue:` no justification closes.
- **Why.** Only one skill cited that rule, and #2620 added `make interrupted`, for crash-recovery
  tests, after #2534.
- **Probe.** With new files staged, and a stacked branch's base for `origin/main`:
  `references/design-rules.md#read-each-declared-name`;
  `git diff --name-only --diff-filter=AR "$(git merge-base origin/main HEAD)"`; and, for headings,
  keys, targets, codes, options and table terms, any other name read by eye,
  ``git diff -U0 "$(git merge-base origin/main HEAD)" -- ':!*testdata/*' ':!*_test.go' | grep -E '^\+(\+\+ |#+ |\||`[a-z0-9-]+`$|[A-Za-z0-9_-]+:|.*(json:|"(--)?[A-Za-z][A-Za-z0-9_./-]*"|`--[a-z][a-z0-9-]*`))'``.

## Place shared code by its second user
`second-user`

- **Rule.** Before code enters a layer every format or emitter shares (`engine`, `compilers`,
  `compilers/compilerkit`, `ir`, `passes`), name how a second format that is not YAML, or a second
  emitter, would call it. What fits only the first stays in its compiler. A duty every compiler
  owes is stated on `compilers.Compiler` and checked where its data is, and an identity every
  compiler must reach is derived in `ir`.
- **Why.** The engine's format detection knew two YAML keys while three planned compilers read no
  YAML (#341), a compiler's duties were checked for the OpenAPI compiler alone (#1038), and the
  shared primitive's ID was derived where nothing outside this repository's compilers could be held
  to it (#239).
- **Probe.** The PR body names the second user's call, or the format column of
  `docs/ir-spec-matrix.md` that needs the code.

## Build for the callers there are: no forwarding layer, no unused seam
`no-forwarding-layer`

- **Rule.** Add no wrapper, re-export or helper that only forwards a call or supplies one argument:
  call the function. Add an interface only for a second implementation or a test seam, and an option
  or parameter only where production sets it
  (`references/design-rules.md#production-sets-each-parameter`). The second user decides where
  code goes, not what is built beforehand.
- **Why.** Three of six hoisting-helper methods were one-line delegations (#195), four wrappers
  only supplied the source index and swallowed diagnostics (#199), and a re-export gave one call two
  spellings and a false dependency (#1100). Test-only members were removed and are now refused
  (#1122).
- **Probe.** Each new function does more than call another, each new interface has two
  implementations or a test seam, each new option or parameter passes
  `references/design-rules.md#production-sets-each-parameter`; `go test ./internal/archtest`
  passes.

## Add an option or parameter only where production sets it to a value it uses
`production-sets-each-parameter`

- **Rule.** An option or parameter production passes only as nil, zero or no-op, for tests alone to
  fill, is refused like a test-only function. A test may replace or wrap what production sets, as
  `OnVerify` in `engine/export_test.go` wraps the engine's verifier.
- **Why.** `internal/archtest` counts a function's callers, not what they pass, so a parameter
  production hands nil passes it (#2359); a line grep missed split and value calls (#2379).
- **Probe.** `go run golang.org/x/tools/cmd/callgraph -algo cha -format '{{.Filename}}:{{.Line}} {{.Callee}}' ./... | grep -E '\.<function>(\[.*\])?$'`
  lists each production call, a value call under each function of its signature: refused where
  each passes nil, zero or a no-op. `git grep -nE '(^|[^[:alnum:]_])<Option> *(:|=[^=])' -- '*.go' ':!*_test.go'`
  lists production settings of an option, empty where tests alone set it.

## Weigh a maintained tool's feature before a hand-rolled mechanism
`maintained-mechanism-first`

- **Rule.** Before adding or growing a mechanism (a script, a prescribed command or pipeline, a CI
  step, a Makefile target, custom checker code), name the maintained feature that could do the job:
  a tool flag, a repository script or Go binary feature, a linter entry or a CI check. Take it
  unless it cannot serve, and say why in the PR. Replace, never patch, a mechanism needing extra
  rounds for quoting, signals, word splitting or network state.
- **Why.** #1532 rejected a review-facts script, #1233 used `forbidigo` over custom code, and #2292
  replaced three drafted mechanisms with `go test -timeout`, `golangci-lint --new-from-merge-base`
  and existing `subjects.py`.
- **Probe.** The PR names the feature weighed; grep the diff for `perl -e`, `python3.* -c`, `xargs`
  and `while read` and hold each hit to that answer.

## A function crosses into another package only for a reason
`function-crosses-for-a-reason`

- **Rule.** A function one package hands another, as a field or a parameter, stays a function only
  for I/O, a policy the callee needs inside its logic but must not know, a live or lazily built
  query over changing state, a seam tests substitute, or a traversal or immediate callback. Any
  other becomes the data the caller holds, a named type with methods in the lowest package needing
  them. One that stays is a named type's method value, so its construction names its
  implementation.
- **Why.** `merge.Merger` relayed function fields its tests stubbed, one of them `Resolve`, a map
  read in production and in its stub alike, where a map served both (#1477, #1486).
- **Probe.** `unimportedCallBaseline` in `internal/archtest` counts calls into packages a package does
  not import; each new one is argued here.

## Count on `panicguard.Catch` only for what it reaches
`catch-reaches-one-goroutine`

- **Rule.** Before relying on `panicguard.Catch` to contain code it runs, read what
  `panicguard/doc.go`
  says it cannot catch and, for the parser library, `docs/parser-library.md#goroutine-per-node`.
  What it cannot reach is refused before the call, or run in a child process.
- **Why.** A `$ref` cycle overflowed the stack, a fatal error no recovery traps, so it had to be
  prevented before the parser ran (#19).
- **Probe.** Inject the failure on a goroutine the called code starts, in a child process as
  `TestLibraryBehaviour` does, and read how the process ended.

## Bound the quantity the work grows with
`bound-the-product`

- **Rule.** A limit caps what the work grows with. Where cost is a product, such as depth times key
  length, count times size or references times what they reach, a bound per dimension leaves the
  product free: bound the product, or the steps or bytes spent, through
  `compilers/openapi/internal/budget` in the OpenAPI compiler.
- **Why.** A 4 MB document of about 1,000 nodes a few hundred levels deep, inside every bound, made
  a compile peak at 8.2 GB, spelling each node's pointer with every key above it (#931).
- **Probe.** At a fixed input size, grow one dimension while shrinking the other, on `main` and the
  branch, as #931's table does, and take `references/design-rules.md#charge-each-part-to-its-cost`.
  A new recursion under `compilers/openapi` also joins `loweringRecursions` in
  `internal/archtest/recursion_test.go` with its bound
  (`.claude/skills/morphic-checking-style/references/departures.md#bounded-recursion-allowed`);
  whether the pin covers other packages is #1525.

## Hold each part of a charge to the cost it represents
`charge-each-part-to-its-cost`

- **Rule.** Grow each part a bound's charge weighs alone, on `main` and the branch. A charge growing
  while the cost stays flat refuses a valid document for nothing, and a cost growing while the
  charge stays flat is a copy left unbounded. Read a survey of cost per unit of charge at both ends:
  the low end is a charge representing almost no cost.
- **Why.** A `$ref` budget's first revision charged at every use a response's inline schema, which
  lowers once, refusing 400 `$ref`s `main` compiles, and charged nothing for an alias's own fields,
  which copy at every use, through four rounds reading the survey's high end (#1430).
- **Probe.** Grow each part alone with the rest of the document fixed: charge and cost move
  together.

## Share one implementation only among sites that mean the same
`share-only-what-means-the-same`

- **Rule.** Before sites share one implementation, run them over one edge-case table and show they
  agree: the library reading each mirrors, what each reports, its bound, its failure. Share what
  agrees, in the lowest package its users may import; keep apart what differs by design, commenting
  why
  (`.claude/skills/morphic-verifying-changes/references/derive-never-maintain.md#parallel-implementations-agree`).
  Sharing pays with two users in the tree and a form no harder to read than each copy; a planned
  user decides where code lives, not whether it is built.
- **Why.** Three scalar hoisters differed in three inputs, so #147's missing constraints were fixed
  in each (#834). Of five reference-cycle checks, one chain walk was owned once and two YAML guards
  stayed apart, as sharing would change what they report (#789).
- **Probe.** Diff every site's results over the shared table.

## Refuse a callback's whole operation through one choke point
`refusal-inside-a-callback`

- **Rule.** An API that records refusals for a later report and runs a caller's callback refuses
  the enclosing operation when anything inside the callback is refused, marked where every refusal
  passes (as `refuse` in `ir/edit.go` does) and cleared by `defer`; loses nothing to a report or
  drain called inside the callback; and rolls back, not only reports, a bad state found late.
- **Why.** `ir.Editor`'s change callback applied an update whose own write was refused, a drain
  inside it discarded earlier refusals, a node moved off its key was reported but kept, a mark set
  at some refusal sites missed a call refusing earlier, and a panicking change left the mark set
  (#1097).
- **Probe.** Each case against a control edit making no misuse: the update is absent and its
  refusal reported.

## A reused reader's fallback must suit its new caller's decision
`fallback-suits-the-decision`

- **Rule.** When a new caller reuses a reader, name the decision its fallback (its answer for what
  it does not read) was chosen for, and the caller's. Where the fallback is unsafe for the caller,
  the reader reports that it fell back, as `Counter.Exhausted` reports a cut, and the caller takes
  its own safe answer.
- **Why.** `conjunctTypes` answered `anyInstance` for what it skipped, leaving
  `allof-disjoint-conjuncts` unreported. #1656 reused it as `Merger.Untyped` (later `Walk.Untyped`,
  replaced in #1996), where `anyInstance` let `{allOf: [{$ref: NotStr}], properties: …}` beside
  `{type: string}` lower to a bare string past three rounds (#1673).
- **Probe.** Through the new caller, compile one input per construct the reader does not read
  (`references/design-rules.md#reused-reader-past-its-bound`), checking each answer against the
  source.

## Probe a reused reader past every bound it holds
`reused-reader-past-its-bound`

- **Rule.** A reader reused through a new caller is also compiled with an input at N and N+1 of
  every bound it holds, since its answer past the bound is a fallback chosen for its first caller.
- **Why.** On #1977, reusing the 64-type composition walk missed a 65-level hierarchy taking the
  base's description over the leaf's through eight review rounds (#1983).
- **Probe.** Through the new caller, compile inputs at N and N+1 of each bound the reader holds and
  check each answer against the source.

## Keep code that needs no morphic concept apart from the domain
`domain-free-code-lives-apart`

- **Rule.** Code needing no morphic concept, such as a bounded count, a panic barrier, a graph walk
  or a URL or pointer grammar, names no IR or format type and lives in a package named for what it
  is (`references/design-rules.md#domain-terminology`), never `utils`, `helpers` or
  `common`. It stays under its first user's `internal/` until a second tree needs it, then moves
  down a layer under its own `internal/archtest` entry. Generic means free of a domain it does not
  need, not parameterized for users it lacks.
- **Why.** The compiler's bounds were a dozen hand-written counters until one type counted them all
  (#785, #1140), and five panic barriers rendered what they caught each its own way until
  `panicguard.Catch` alone did (#1130).
- **Probe.** List the domain types each new declaration names; one naming none is a candidate.

## Keep build constraints out of production files
`no-build-constrained-production-file`

- **Rule.** Production code holds no file only some systems build (`//go:build`, `_<goos>.go`), as
  `internal/decls` reads packages whole (#409). Select by a value tests pass per system, as
  `imagePath` in `engine/cache/build.go` does, and run `GOOS=<os> go vet` per target. Where only a
  constrained file reaches an API, the tracker decides (#1318).
- **Why.** OS-tagged production files passed `go build` and package tests, then failed
  `TestInterfaceAssertions_CoverEveryExportedPair` and `TestResolutionCalls_HeldToTheBaseline`
  (#1839).
- **Probe.** Add a production file in `engine/cache` opening with `//go:build never` (like
  `internal/decls/testdata/constrained/left_out.go`) in a throwaway tree:
  `go test ./internal/archtest -run 'TestInterfaceAssertions|TestResolutionCalls'` fails.
