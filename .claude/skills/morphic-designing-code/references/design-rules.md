# Design rules

How new code keeps scaling with the document, takes the next format and emitter without a rewrite,
and stays simple. Each rule is a cost a later refactor or performance change had to pay.
`references/deciding-once.md` holds the rules on deciding a fact once and folding declarations.

## Write a function of what it reads; split a type or package as it grows
`functional-core`

- **Rule.** A lowering, check, pass or helper is a function of its inputs (context, document,
  options) returning its value and diagnostics (in `irverify`, its violations). A run's
  accumulators are its owning function's locals, bar `references/design-rules.md#shared-run-state`.
  A method belongs on a type only to read or guard its state. A type nearing the method cap splits
  by the state its methods read (`references/design-rules.md#function-over-a-type-is-its-method`),
  a package past 300 free functions by phase (`references/design-rules.md#split-a-package-by-phase`).
- **Why.** The OpenAPI lowerer reached 159 methods on 13 fields without one long function, until
  #217 dissolved it into functions of an immutable context. The cap now holding it counts
  `compilers/` alone (#1159).
- **Probe.** For a type outside `compilers/`, against `maxMethodsPerType`:
  `git grep -hE '^func \(([[:alnum:]_]+ )?\*?<Type>(\[[^]]*\])?\) ' -- ':(glob)<dir>/*.go' ':!*_test.go' | wc -l`.

## Count a same-package function reading a type's fields as its method
`function-over-a-type-is-its-method`

- **Rule.** A function in a type's package taking it or its pointer as any parameter and reading
  its fields counts toward its method cap, as it could be a method; another package's, such as each
  lowering over `lowering.Ctx`, counts for none. #2377 lists the types over 20, and
  `references/design-rules.md#leave-a-type-by-a-narrower-input` says how one sheds a function.
- **Why.** `reftable`'s `binder` held 20 methods and 15 functions over it (#2365). A first-parameter
  count is evaded by reordering parameters, and misses 34 of the 40 functions taking
  `allOfComposition`, 28 of them after `lowering.Ctx` at 4a7a384c9 (#2377).
- **Probe.** Beside `references/design-rules.md#functional-core`'s receiver count, read each
  function this lists for a field read; it misses a signature wrapping or holding a parenthesis
  before the type:
  `git grep -hE '^func [[:alnum:]_]+(\[[^]]*\])?\(([^()]*[ ,])?\*?<Type>(\[[^]]*\])?[,)]' -- ':(glob)<dir>/*.go' ':!*_test.go'`.

## Shed a function from a type by giving it the narrower input it reads
`leave-a-type-by-a-narrower-input`

- **Rule.** A type over the cap sheds a function by giving it the narrower input it reads, as #2081
  moved `admission`'s methods to `lowering.Ctx` and a `declarationSet` reader, never by making a
  method a function over the same type, which still counts while `internal/archtest`, counting
  receivers, stays green.
- **Why.** `reftable`'s `binder` held 20 methods beside 15 functions over it, and a builder near the
  cap read that as the convention (#2365).
- **Probe.** `references/design-rules.md#function-over-a-type-is-its-method`'s count for the type
  falls across the change.

## Probe a grown package's phases, and split one past 300 free functions
`split-a-package-by-phase`

- **Rule.** A package past 300 free functions splits by phase: read, build, keep and report
  (#2408 splits `schema`). Probe each grown package, marking phases by a parameter (`schema`'s
  builds take `*compile.Types`, its reads `*statement.Schema` without it); a listed file mixes
  phases where something besides its build calls a read.
  `TestRegistryFreeFiles_NameNoRegistry` holds its listed `schema` files free of `compile.Types`;
  a cross-package measure waits for a proxy omitting a build's reads of its own source.
- **Why.** `schema` reached 755 free functions, 21 of its 55 files mixing phases, under the method
  cap, growing #2083's copied build decisions and #2077's disagreeing phases (#2398).
- **Probe.** This counts free functions, listing mixed files:
  `awk '/^func [A-Za-z]/{free++} /^func /{if(index($0,"<build>"))build[FILENAME]; else if(index($0,"<read>"))read[FILENAME]} END{print free; for (file in build) if (file in read) print file}' $(git ls-files ':(glob)<dir>/*.go' ':!*_test.go') </dev/null`.

## Share a run-wide holder through one pointer, and say what it changes
`shared-run-state`

- **Rule.** A run's accumulators are the owning function's locals
  (`references/design-rules.md#functional-core`), unless every walk needs one, as a memo or a record
  read after walks return. Such a holder sits behind one pointer in the context, and its field says
  why copies share it and whether it can change what another lowering reads. One that cannot is
  preferred; one that can, as a budget counted down across walks does, says which answer, and the
  context's documentation stops calling it immutable.
- **Why.** The rule named none of the holders `lowering.Ctx` already shared, and a context
  documented as immutable gained one that changed an answer (#1436).
- **Probe.** `awk '/^type (Ctx|shared|loaded|Promoter) struct/,/^}/' compilers/openapi/internal/{lowering,service,promotion}/*.go | grep -E '^[[:space:]]+[[:alnum:]_]+ '`
  lists their fields, each holder among them read for both statements.

## Read a document once per run, through a shared walk or index
`read-once-per-run`

- **Rule.** A new check, lowering or pass needing a whole-document fact reads a walk or index built
  once per run, adding a visitor to `ir.WalkValues`
  (`references/design-rules.md#prune-a-visitor-to-its-carriers`) or a field to the run's index,
  never its own scan per query; a remembered reading takes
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
  through the bindings, not its registry node (`Node`, `NodeAt` in `compilers/compile/types.go`),
  except a node the position's build registered beforehand, its own or one at an ID only it mints,
  such as an inline variant `buildsVariants` in `compilers/openapi/internal/schema/variant.go` says
  the schema builds itself. A `$ref`'d variant is another declaration's node.
  `TestRegistryReads_HeldToTheBaseline` fails each new read unless it replaces one.
- **Why.** A referenced node registers when its own declaration lowers or its build returns, so
  reading the registry made #1977's draft `order-dependent` on a `$ref` cycle (`U`/`C`/`D`/`H`)
  (#1978); whether a build may read its own nodes went unsaid (#2350).
- **Probe.** `go run ./cmd/morphic-harness <spec>` over a spec declaring the read node after the
  reader, and #1978's `$ref` cycle.

## Prune or filter a visitor to its carriers
`prune-a-visitor-to-its-carriers`

- **Rule.** A visitor reading a type with few carriers names them: one selecting by type declares
  an `ir.WalkFilter` (`ir.FilteredVisitor`), as `checkInferred` in `ir/irverify/inferred.go` does;
  one selecting by path returns false off that path, as `checkStreamingModes` in
  `ir/irverify/kinds.go` does, taking no filter since a filter descends past every skipped value.
  Each takes a test failing on a missed carrier and a counting seam showing fewer values visited.
- **Why.** `checkStability`, written unfiltered for a type only operations and groups carry, made
  `irverify.Verify` over the golden spec about 4% slower than the pruned walk (#1229); two more
  checks shared that shape (#1267).
- **Probe.** A document holding more beside the carriers shows a pruned visitor the same values and
  a filtered visitor fewer than the walk reaches.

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

## Name a declaration for what it holds, in the specification's words
`name-what-it-holds`

- **Rule.** Names stay long, literal and plain: the specification's term where one exists
  (`allOfEntryFoldingOf`, not `voicesAmong`), what it declares (`Measurements`, not an `Index`
  indexing nothing), a question for a bool (`HasFilename`), and its type's noun for a parameter
  (`schema`, not `s`). One letter names only a loop counter, receiver, comparison pair or
  standard-library convention (`t *testing.T`). Figurative words, abbreviations (bar `ctx`, `err`,
  `tc` for a table case and `pkg`/`pkgs` for a package, where `package` is a keyword) and nouns
  another package or Words table uses otherwise (`references/design-rules.md#one-sense-per-word`)
  are renamed, not explained in comments; which word a name takes follows
  `references/design-rules.md#term-an-engineer-would-use`.
- **Why.** Coined names left code and IR unreadable (#2130); `tc` and `pkg`/`pkgs` remain as
  unambiguous idioms (#2416).
- **Probe.** `references/design-rules.md#one-letter-names-by-kind` lists one-letter names;
  `references/design-rules.md#read-each-declared-name` reads the rest.

## Hold each word in a Words table to its one sense, list new terms there, and omit retired words
`one-sense-per-word`

- **Rule.** A word defined in `docs/ir/README.md#words` or the Words table opening
  `docs/compilers/openapi.md` holds that sense in code, comments and documents. A change needing a
  new term adds it there. A retired word is not written again, bar a diagnostic code, rule key or
  code name retaining it.
- **Why.** At 7ac4686c7 (#2354), `docs/compilers/openapi.md` wrote *entry* for an `allOf` element
  and for an Unmodeled entry and *stand* in several senses, and the schema code's comments coined
  *voice* and *ledger*, which no document defined.
- **Probe.** Lists each added line writing a retired word as `file:line:text` (exits 0 when clean),
  each read for a code name or key:
  `git diff origin/main...HEAD -U0 | awk '/^diff/{h=0} !h&&/^\+\+\+ /{f=substr($0,5);sub(/^b\//,"",f)} /^@@/{n=substr($3,2)+0;h=1;next} h&&/^\+/{t=substr($0,2);if(tolower(t) ~ /(^|[^[:alnum:]_])(stand(s|ing)?|stood|voices?|claims?|ledgers?|elect(s|ed|ion)?|beats?|beaten|win(s|ning|ners?)?|won|los(e(s|rs?)?|ing|t)|keepers?|meets?|met|joins?|joined|reach(es|ed|ing)?|silent|inert|verdicts?)([^[:alnum:]_]|$)/)print f":"n":"t;n++}'`.

## Read each name a change declares against what it holds
`read-each-declared-name`

- **Rule.** Read every name the diff declares, a local, a field, a test helper or a function,
  beside the value it holds where it is used: a word naming another thing passes every grep, as
  `encoded` did for a decoded value. Rename it by
  `references/design-rules.md#name-what-it-holds`.
- **Why.** `whole`, `encoded`, `unencoded` and `invalid` passed the one-letter grep and a first
  reading of the type table's packages, found a round later (#2240 at #2305's `006e245ff`); a test
  field `tableRow` held a kind (#2241 at #2305's `ac199cb0b`).
- **Probe.** This lists each declaration and assignment to read, a struct field by the lines
  reading it:
  `git diff origin/main...HEAD -U0 -- '*.go' | grep -nE '^\+.*:= |^\+(.*[^[:alnum:]_])?(var|const|func|type) '`.

## Hold each one-letter parameter, field and local a change adds
`one-letter-names-by-kind`

- **Rule.** Hold each one-letter name the probe lists (function, method or function-literal
  parameter, struct field, `:=` or `var` local) to `references/design-rules.md#name-what-it-holds`.
  The probe passes a receiver, a `for` statement's first variable, counter or not, `t *testing.T`
  and a parameter list's leading pair sharing a type (`(k, v string)`). Reading lines, it misses a
  wrapped signature's parameter not opening its line. An `internal/lintrules` analyzer waits on
  #2410.
- **Why.** The probe read only an unwrapped function with no receiver, listing 1 of #2393's 6
  one-letter names.
- **Probe.** `git diff origin/main...HEAD -- '*.go' | grep -nE -e '^\+.*func( \([^()]*\))?( [[:alnum:]_]+)?(\[.*\])?\(([^()][^()]+, )?[a-z] [][*.]*[[:alpha:]]' -e '^\+[[:space:]]+[a-z](, [a-z])* +[][*.]*[[:alpha:]]' -e '^\+[[:space:]]+((if|switch|case) |for [[:alnum:]_]+, )?([[:alnum:]_]+, )*[a-z](, [[:alnum:]_]+)* := ' -e '^\+[[:space:]]*var ([[:alnum:]_]+, )*[a-z][ ,]' | grep -vE '\([tbfm] \*?testing\.[[:alpha:]]+(, ([[:alnum:]_]{2,}|_)( [^,()]+)?)*\)'`.

## Take a compiler or SDK-generator engineer's term, as its normative document spells it
`term-an-engineer-would-use`

- **Rule.** A name or term takes a compiler or SDK-generator engineer's word: the source format's
  specification's term first, else an established compiler, SDK-generation or Go term, never a
  coined word. A package, type or term names what it is, never what code does with it
  (`decisions`). The code takes a normative document's term (the specification, `docs/ir`,
  `docs/compilers/<format>.md`, `docs/emitters`), even a figurative one, so a name leads to its
  document; a new or changed term lands there first, under this rule.
- **Why.** The naming rule asked for and renamed the documents' figurative "travels as"
  (`travelsAs`, #2395). `beside` (JSON Schema's "adjacent keywords") and `decisions` placed
  nothing (#2532).
- **Probe.** Name each added name's source; this lists its senses, one in `docs/` keeping it:
  `git grep -n -w -i -F '<word>' -- . ':!*testdata/*'`.

## Place shared code by its second user
`second-user`

- **Rule.** Before code enters a layer every format or emitter shares (`engine`, `compilers`,
  `compilers/compile`, `ir`, `pass`), name how a second format that is not YAML, or a second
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
- **Probe.** `callShapeBaseline` in `internal/archtest` counts calls into packages a package does
  not import; each new one is argued here.

## Count on `barrier.Catch` only for what it reaches
`catch-reaches-one-goroutine`

- **Rule.** Before relying on `barrier.Catch` to contain code it runs, read what `barrier/doc.go`
  says it cannot catch and, for the parser library, `docs/parser-library.md#goroutine-per-node`.
  What it cannot reach is refused before the call, or run in a child process.
- **Why.** A `$ref` cycle overflowed the stack, a fatal error no recovery traps, so it had to be
  prevented before the parser ran (#19).
- **Probe.** Plant the failure on a goroutine the called code starts, in a child process as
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
  (`.claude/skills/morphic-checking-style/references/departures.md#bounded-recursion-stands`);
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
  the reader reports that it fell back, as `Budget.Exhausted` reports a cut, and the caller takes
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
  does, never `utils`, `helpers` or `common`. It stays under its first user's `internal/` until a
  second tree needs it, then moves down a layer under its own `internal/archtest` entry. Generic
  means free of a domain it does not need, not parameterized for users it lacks.
- **Why.** The compiler's bounds were a dozen hand-written counters until one type counted them all
  (#785, #1140), and five panic barriers rendered what they caught each its own way until
  `barrier.Catch` alone did (#1130).
- **Probe.** List the domain types each new declaration names; one naming none is a candidate.

## Order a new or grown production struct's fields for the size `fieldalignment` reports as optimal
`fields-in-optimal-size-order`

- **Rule.** A production struct a change adds or grows orders its fields to the size
  `fieldalignment` reports as optimal, `ir` structs included, and keeps that order over the one a
  document lists. JSON v2 encodes members in declaration order, which the shape pin ignores, so
  goldens move and `IRVersion` does not. No lint holds it until #2300 lands.
- **Why.** #1388 packed `ir.HTTPBinding` and `ir.PartEncoding`; a revert to the order `docs/ir`
  lists was undone at the maintainer's request, and the packing moved 50 goldens in member order
  alone (#1388).
- **Probe.** Over each package the change touches,
  `go run golang.org/x/tools/go/analysis/passes/fieldalignment/cmd/fieldalignment ./<package> 2>&1 | grep 'optimal size' | grep -v '_test.go'`
  names no struct the change adds or grows.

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
