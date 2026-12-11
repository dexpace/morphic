# OpenAPI compiler lessons

Parser-library behaviours are not here: each is an entry in `docs/parser-library.md` with its
canary. A behaviour found that the page lacks is added there.

## Find every reader of a construct before changing how it is read
`every-reader`

- **Rule.** Before changing which `allOf` branches compose, a walk's depth, or how a keyword is
  read, make each package outside the changed one reading it agree in predicate and in bound,
  `<Getter>` as `oas3.Schema` names it (`GetRef`):
  `git grep -nF -e '<Getter>()' -e '"<keyword>"' -- 'compilers/openapi/*.go' ':!*_test.go' ':(exclude,glob)compilers/openapi/internal/<package>/*'`.
- **Why.** The multipart reader in `compilers/openapi/internal/operation` walked `allOf` with its own
  bound and dropped an `encoding` silently (#998). #1278's `oneOf` change held in both spellings at
  each position, and that key is read where its getter is not (#1397). As a regex, `"$ref"` matched
  no reader (#1403).
- **Probe.** Compile the old and new spelling at every position
  (`references/lossless-and-diagnostics.md#same-construct-at-every-position`), on `main` and the
  branch: each spelling takes one verdict across them. For `allOf`, one is a multipart body
  encoding a part inside the changed shape.

## Find the readers of a node whose kind a lowering changes
`readers-of-a-changed-kind`

- **Rule.** A lowering changing a position's node kind, as a `Model` becoming a `Union`, has
  readers outside the changed package that no getter search finds. List them, `<Kind>` the old one
  as `ir.Kind<Kind>` names it, `T?` reaching `MapT`:
  `git grep -nE '\*(ir\.)?<Kind>T?([^A-Za-z0-9_]|$)|Kind<Kind>([^A-Za-z0-9_]|$)' -- '*.go' ':!*_test.go' ':(exclude,glob)compilers/openapi/internal/<package>/*'`;
  a hit in `ir` serves a fact, as `IsSubtype`, whose callers read it too. Ask each what the new
  kind gives it, compile as each consumer names it
  (`references/openapi-lessons.md#changed-kind-at-each-consumer`), and take
  `references/openapi-lessons.md#readers-of-a-moved-base` for a moved scalar base.
- **Why.** A union distributed across a form body's `allOf` made it a `Union`, which the multipart
  reader and `pass`'s `encoding` check read for properties, though no getter search named them
  (#1688, #1687). A mapped subtype made a `Union` failed `IsSubtype` (#1696).
- **Probe.** List each hit and answer in the PR body.

## Find the readers of a scalar whose base chain moves
`readers-of-a-moved-base`

- **Rule.** A lowering keeping a `Scalar` and moving what its `Base` chain ends in has readers too:
  `git grep -nE 'Base\.Target' -- '*.go' ':!*_test.go'`. Compile each reader's output on `main` and
  the branch, and check open defects on the target spelling
  (`references/lossless-and-diagnostics.md#converging-spelling-imports-defects`).
- **Why.** Moving `base64url` and `http-date` onto `bytes` and `datetime_offset` turned a
  `base64url` part into a file part and stripped `Secret` from an `http-date` credential (#1893,
  #1897).
- **Probe.** List each grep hit beside its compiled output on `main` and the branch.

## Compile a position whose node kind changes as each consumer names it
`changed-kind-at-each-consumer`

- **Rule.** For each position whose node kind a change alters, compile it as each consumer of the
  old kind names it: a discriminator's `mapping` and its implicit route by component name, an
  `allOf` composing it as a `Base`, a `$ref` from another position, and a form body's `encoding`
  key. Run `validate --verify` on `main` and the branch, reading every diagnostic
  (`references/lossless-and-diagnostics.md#compile-and-read-every-finding`). A consumer the branch
  fails is a finding even where `main` fails a sibling spelling, filed or not.
- **Why.** Distributing a union on an `allOf` branch made a mapped subtype a `Union`, which
  `pass.Validate` refused as no variant of its base. `main` failed the same for `$ref` branches,
  unfiled, so the tracker searches found nothing (#1688, #1696).
- **Probe.** List in the PR body each position and consumer, with both builds' exit codes.

## Enumerate a source object's fields against their readers
`fields-vs-readers`

- **Rule.** For losslessness, list each source struct's fields from the library's source and grep
  for a reader of each. For a field with none, compile a minimal spec and read the IR and every
  diagnostic. A field can also be read from its YAML node rather than its accessor, so no accessor
  reader is a candidate, not a verdict.
- **Why.** This found four drops a careful read of the diff missed (#272; #291, #292, #293).

## Call the library's non-resolver helpers where they match the standard
`reuse-library-readings`

- **Rule.** Call the library for non-resolver helpers it implements (reference parsing, URI
  utilities) and `nodeview.View` for tree reads; production calls into the library's resolver are
  refused (`resolutionBaseline` in `internal/archtest/resolution_test.go` is empty; `reftable` binds
  `$ref` and `$anchor`). Compare schemas by `references/openapi-lessons.md#compare-raw-nodes` and
  override misreadings by `references/openapi-lessons.md#override-a-library-misreading`. Call a
  `yml` function `nodeview` lacks directly under its own allowlist entry
  (`.claude/skills/morphic-designing-code/references/design-rules.md#no-forwarding-layer`). Key a
  per-node map by a set when aliases reuse one node. A guard agreeing with the resolver makes its
  call.
- **Why.** Re-derived readings missed reach checks (#563); `View` and the resolver disagree on
  duplicate keys (#763, `docs/parser-library.md#duplicate-key`); #1278 widened a `yml` allowlist;
  #920 retired resolver calls.
- **Probe.** Probe library helpers on percent-encoding, a second `#`, `.` and `..`, aliases and
  `<<` (for the raw resolver, `references/openapi-lessons.md#resolver-probe`), and run
  `go test ./internal/archtest -run TestResolutionCalls`.

## Override a library misreading in one function and respell its input
`override-a-library-misreading`

- **Rule.** Where the library's reading contradicts the standard it implements, put the override in
  one function every reader calls and respell the library's input to that answer: `Locate` in
  `compilers/openapi/internal/componentlookup/documents.go` and `ForResolver` in
  `compilers/openapi/internal/fragment/fragment.go`.
- **Why.** `references.ResolveAbsoluteReference` on `"/schemas/pet.yaml"` and
  `"https://api.example.com/v1/openapi.yaml"` returns `/schemas/pet.yaml` as a file path against
  RFC 3986 §5.2 (#1849, #1850).
- **Probe.** Compare the library's answer with RFC 3986 §5.2 on the cases touched, then plant the
  library's answer back: a test fails.

## Compare two schemas by rendering their raw nodes
`compare-raw-nodes`

- **Rule.** Compare two schemas by their `annotation.RawFromNode` renderings, which read merges as
  the parser does and sort keys, a failed one unequal to all, as far as text decides
  (`references/openapi-lessons.md#text-decides-under-one-base`), not by `Schema.IsEqual`, whose
  model misses keywords (`docs/parser-library.md#unmodeled-keywords`), or `yml.EqualNodes`. In
  `schema`, call `sameText` in `compilers/openapi/internal/schema/writtentext.go`, which renders each
  schema once a run; elsewhere, render each node once.
- **Why.** `IsEqual` calls a schema writing `dependentRequired` equal to one without it. #1278's
  restated-branch check compared with `yml.EqualNodes`, degrading a union whose branch wrote the
  body's property through `<<` or in another key order.
- **Probe.** Compare `{x: {<<: {a: 1}}}` and `{<<: {description: d, type: string}}` with their
  plain spellings, and two schemas differing only in `dependentRequired` or each writing a key
  twice: the first two match or err safely, the others differ.

## Trust a comparison of text only as far as text decides
`text-decides-under-one-base`

- **Rule.** Text alike writing a relative `$ref` or `$dynamicRef` (`annotation.WritesReference`)
  names one schema only under one base URI; text writing none, or only absolute ones, says the same
  under any. Text apart can name one schema, as a `$ref` and its target do. So trust an "equal" of
  text writing a relative one only under one base, and an "unequal" only where a false one errs
  safely.
- **Why.** Inline `allOf` branches under different `$id` bases fold a keyword they spell alike
  (#1408), and checking the base of text writing no `$ref` kept a bound out of `Constraints`
  (#1406).
- **Probe.** In #1408's spec, `S` spells a `$ref` alike under two bases where `T` spells one
  absolutely: a comparison holding the rule lowers the two alike, and each as `main` does with the
  `$ref` deleted.

## Moving work out of the library moves its duties
`library-duties`

- **Rule.** When a change replaces a library lookup, rebuild what the library did for free:
  reporting each failed reference, caching (the cost stays linear), decode fidelity, meta-schema
  checks. Compare error sets with `main` on generated documents, deep and wide.
- **Why.** #566 lost errors `main` gave and went cubic in depth. #1046 dropped the only report of
  values the decoder cannot hold.

## A new site under an existing code changes its contract
`diag-code-sites`

- **Rule.** When a change emits an existing diagnostic code from a new site, grep every site of the
  code and re-read the code's doc in `compilers/openapi/internal/diag`.
- **Why.** A code's doc missed two budgets that reported it (#774).

## The specification's text decides validity, not its schemas
`spec-text`

- **Rule.** Before deciding a value is valid for a version, read that version's text: fixed fields,
  MUSTs, ABNF grammars, and the RFC grammars it cites. Diff requirements across versions, keeping
  validity apart from IR numeric range (`references/openapi-lessons.md#validity-vs-range`).
- **Why.** The published schemas admit an empty server URL and an empty path parameter name that the
  text refuses (#884).

## Measure a dialect's reading on standalone schemas of that dialect
`dialect-reading-on-real-schemas`

- **Rule.** Count the committed corpus for the construct first (`$schema`, a draft's keyword), then
  measure a change to how a JSON Schema dialect reads on standalone schemas of it: public files of
  the draft and the JSON Schema Test Suite's groups for it, each reached from a 3.1 wrapper,
  `components: {schemas: {S: {$ref: '<file>'}}}`, compiled with
  `--compiler-option allow-external-refs=true` on `main` and the branch, reading the type each
  `$ref` lands on as well as the diagnostics.
- **Why.** 560 public files of the drafts a dialect change read showed warnings, fetches and
  `$schema` spellings no committed spec held, and the suite's draft 7 `$ref` group showed a sibling
  `$id` moving a base none of the files did (#1503).
- **Probe.** `git grep -lE '\$schema' -- 'testdata/*.yaml' 'testdata/*.json' ':!*.golden.json'` lists
  the committed specs writing one.

## A two-run difference shows where versions disagree, not why
`two-run-diff`

- **Rule.** When findings are dropped by comparing two spec versions' validations, diff the two
  versions' rules first and scope the drop by finding class. Pin it with a counterfactual test.
- **Why.** One 3.2 keyword dropped every other schema's missing-`propertyName` finding (#870).

## "The validator already reports it" holds only for what it walks
`validator-scope`

- **Rule.** When an IR invariant leans on a validator finding, probe every spelling (`$ref`,
  path-level and operation-level, a path item mounted twice) through the harness, `validate` and
  `compile --skip-validate`, against `main`.
- **Why.** The duplicate-parameter check fired for inline entries only (#811).

## Spec validity is not the IR's range
`validity-vs-range`

- **Rule.** When a reader moves onto an IR type with a bounded domain, tell "invalid source" from
  "unrepresentable" at each caller.
- **Why.** A valid but huge `maxLength` drew "must be a non-negative integer" (#1113).
- **Probe.** Compile a valid value just past the IR type's domain; its diagnostic names the limit
  the IR cannot hold, never the source as invalid.

## A heuristic shared with another reader becomes a fact
`heuristic-is-not-knowledge`

- **Rule.** When one predicate serves two readers, ask of each return value whether it is knowledge
  or a guess, and generate inputs at every position the guess covers.
- **Why.** A skip-by-name guess, read as "raw YAML" by a second reader, let documents overflow the
  stack (#946).

## Keep IDs, labels and shared-component names independent of invocation and order
`invocation-axis`

- **Rule.** For any ID, label or path rule, compile by a relative path, an absolute path and from a
  working directory reached through a symlink, and compare. Build two operations that share one
  referenced body on purpose.
- **Why.** A relative spec with an absolute `$ref` gave one file two labels, which the confined
  reader then refused, and a request body two operations shared took its name from whichever
  operation lowered first. Both survived every corpus sweep: each invoked its specs by absolute
  path, and no corpus spec shared a body (#1009).

## A file reference's identity is lexical
`file-ref-lexical`

- **Rule.** Identify the document a file `$ref` names by its spelling with dot segments removed
  (RFC 3986 §5.2), as `docs/compilers/openapi.md#references` judges each `$ref` by its own
  spelling. Never ask the file system which file it is.
- **Why.** Keying on the raw spelling read one file as several documents and held the source once
  per spelling (#780, #772); #781 removed dot segments rather than ask the file system, whose answer
  makes a compile depend on disk state.
- **Probe.** Reference one file as `./<file>` and as `./x/../<file>`; the document's `sources`
  lists it once.

## Take a new bound's outcome from the rule entry for its kind
`bound-outcome-from-the-rules`

- **Rule.** A new bound of a kind `docs/compilers/openapi.md#source-budgets` or
  `docs/compilers/openapi.md#references` holds, in whichever phase, takes the outcome, refusal or
  warning, the entry gives that kind, and joins the entry in the same change. Such a bound that
  stops a walk is reported, since its cut result must not read as a clean one; a bound of another
  kind takes `references/openapi-lessons.md#bound-of-another-kind`.
- **Why.** Outcomes moved with the code: the reference-chain bounds that warned and let the compile
  go on are gone (#1016), nesting past the scan's bound is refused (#905), and changing one bound
  against its siblings broke a test two packages away (#563).
- **Probe.** Compile a document at the bound and one past it; read each diagnostic's code, severity
  and pointer, and whether a Document came back. A refusal also takes
  `references/openapi-lessons.md#refusal-findings-in-its-table`.

## Report a bound of another kind by what its cut changes
`bound-of-another-kind`

- **Rule.** A bound of a kind neither `docs/compilers/openapi.md#source-budgets` nor
  `docs/compilers/openapi.md#references` holds joins the entry of the construct it bounds. Past it,
  one that can drop or invent a declared fact is reported, as
  `docs/compilers/openapi.md#allof-redeclared-property` reports the declarations past its 64. One
  that only takes a reading away, leaving what the compiler gave before the reading existed, reports
  nothing, as `docs/compilers/openapi.md#allof-disjoint-conjuncts`' undecided null does. Each is
  tested at its bound
  (`.claude/skills/morphic-verifying-changes/references/tests-that-bite.md#boundary-cases-at-the-boundary`).
- **Why.** A lowering bound narrowing a guess had no rule, and "reported" did not fit a cut that
  leaves the output only less guessed (#1440).
- **Probe.** Compile a document at the bound and one past it, read every diagnostic, and diff the IR
  past it against a build without the reading (owning each bound directly:
  `references/lossless-and-diagnostics.md#explicit-guard-not-incidental`).

## A refusal after a `$ref` has read a document keeps its findings in its source table
`refusal-findings-in-its-table`

- **Rule.** A compile returning no Document has its findings held to `SourceTable`, which names the
  source and its overlay and no document a `$ref` read, so every finding of a refusal made after a
  `$ref` has read a document must index that table. Compile such a refusal through the engine on a
  document whose `$ref` reads another drawing a load finding, and have a test hold
  `ir.FirstOutsideTable(diags, len(SourceTable(...)))` false on it.
- **Why.** The contract check runs in `compilers.Detection.Compile`, which a test calling
  `openapi.New().Compile` never meets: an expansion refusal passed every compile-level test while
  the engine failed on a load finding in the document a `$ref` read (#1432).
- **Probe.** `morphic validate` past the refusal's trigger on such a document exits 1 with the
  refusal, not 2 with a broken contract.

## A conformance case must survive every reader of the corpus
`conformance-case`

- **Rule.** Beyond step 4 of `CONTRIBUTING.md`'s lowering-rule recipe, a spec under
  `testdata/conformance/openapi/` writes no mapping key twice and no anchor name on two nodes, so
  the order oracle can permute it (`TestHarness_InRepoCorpus` fails a decline it does not list),
  and gives an unknown path-item key a mapping value with `responses`, an operation as
  `docs/parser-library.md#embedded-map-keys` reads it. A value the library refuses adds rows to the
  validation oracle's disagreements: run
  `go test ./compilers/openapi/internal/canary -run TestValidationOracle_AgreesWithTheLibrary -update`,
  then classify each row with a reason.
- **Why.** One case failed the order oracle's reach guard, the validation oracle and
  `TestLoweringSpec_CasesAreTheCorpus` on its first run (#1106); a numeric case added rows (#1113).
- **Probe.** `go test ./internal/harness ./compilers/openapi/...`
  (`references/openapi-lessons.md#every-testdata-spec-meets-the-oracle`).

## Every OpenAPI 3 spec under `testdata/` meets the validation oracle
`every-testdata-spec-meets-the-oracle`

- **Rule.** Any OpenAPI 3 spec under `testdata/`, not only `testdata/conformance/openapi/`, meets
  the validation oracle: its roots in `compilers/openapi/internal/canary/validation_oracle_test.go`
  are `validationSpecs` (`compilers/openapi/internal/canary/testdata/validation`) and `testdata`.
  Run `go test ./compilers/openapi/internal/canary -run TestValidationOracle_AgreesWithTheLibrary -update`
  and classify any new disagreement row.
- **Why.** Adding a 3.2 fixture naming `defaultMapping` under `testdata/openapi/` failed
  `TestValidationOracle_AgreesWithTheLibrary` in CI (`discriminator_maps_its_own_base.yaml 20:25`,
  #1814, #1820).
- **Probe.** Add a 3.2 spec naming a `defaultMapping` under `testdata/openapi/` in a throwaway
  tree: the oracle test fails until `-update` lists it.

## Ask the resolver directly
`resolver-probe`

- **Rule.** To learn what the resolver does with a shape, build the harness test binary and run
  `TestResolverOracle_ProbeHelper` with `MORPHIC_RESOLVER_PROBE` set to the spec. Bound it with a
  watchdog that kills; a Go binary ignores `SIGALRM`.
- **Why.** The scan's comments said a re-entrant prefix deadlocks the resolver, and the probe showed
  within minutes that it does not; a runaway compile then outlived a `perl` alarm, since Go ignores
  `SIGALRM` (#541, #574, #591).

## Trees that reach the lowering are acyclic
`acyclic-trees`

- **Rule.** A reader that follows aliases and `<<` in a tree that came through load may rely on
  termination: load refuses an anchor cycle in every tree it hands the lowering, before anything
  recursive runs (`docs/parser-library.md#alias-cycle`). A mirror's own cycle check is defence
  only, and its test builds the cycle by hand.
- **Why.** Through load a mirror's cycle check is unreachable, so a test that feeds it a document
  never runs it (#563).
- **Probe.** Compile `x-a: &a [*a]` and see load refuse it as `openapi/cyclic-ref`; delete the
  mirror's check and its hand-built cycle test reddens.

## Probe external-document reads for repeated fetches, MaxInt limits and byte changes
`external-reader-probes`

- **Rule.** For a change to how external documents are read, count fetches per refused document with
  an `httptest` server that counts hits, since a refusal not remembered is fetched again for every
  reference to its document; try `math.MaxInt` wherever a public limit gets `+1`; and make a
  skip on re-read compare the bytes read, not the key they were read under.
- **Why.** References to a refused document each fetched it again, `io.LimitReader(r, limit+1)`
  overflowed at `MaxInt`, and a key-based skip let changed bytes through unjudged (#556).

## Read a reference chain to its end, and test every hop
`resolve-to-true-target`

- **Rule.** A reader through a reference or alias follows the bounded chain to its end
  (`references/openapi-lessons.md#conjunct-walk-follows-a-bare-ref`), stops at a keyword opening a
  new scope (`$id`), adopts a walked pointer only if its final node is in this document, and takes a
  key and its value from one target. What each hop lends a use site is #1029.
- **Why.** One-hop resolution hoisted a schema at a pointer addressing nothing (#108); an encoding
  key and its body came from different hops, and an expansion looked past an `$id` (#149); a site
  took its annotations' referent one hop away (#112).
- **Probe.** Compile a two-hop chain giving each hop a distinct value of every annotation read
  through it, a chain leaving the document midway, and an `$id` before an anchor; read the IR's
  pointers and annotations.

## Follow a schema that is only a `$ref` when walking conjuncts
`conjunct-walk-follows-a-bare-ref`

- **Rule.** A walk over a schema's conjuncts is a reader through a reference
  (`references/openapi-lessons.md#resolve-to-true-target`): a schema that writes only a `$ref` keeps
  it in its statement's `Schema.Ref`, outside its `Entries`, so a walk reading `Entries` alone stops
  at `R: {$ref: T}` and never reaches `T`. Until the schema cases write the chain (#2404), test it
  beside its one-hop twin (`references/lossless-and-diagnostics.md#reference-chain-beside-its-twin`).
- **Why.** The walk finding the keyword scope of an unevaluated keyword read `Entries` alone, so
  `allOf: [$ref: R]`, with `R` only a `$ref` to a schema writing `if`, lowered closed while its
  one-hop twin was kept (#2372).
- **Probe.** Compile #2372's `OneHop` and `TwoHop` schemas and compare their `additional` and
  `unmodeled` members.

## Run a heuristic default over what the golden spec writes
`heuristic-default-on-golden`

- **Rule.** Before a heuristic ships on by default (`CLAUDE.md`, invariant 6), read the values the
  golden spec and the corpus write at each key or name it reads, not only whether they write it. A
  default that misreads them is a defect, whatever a caller can switch off.
- **Why.** `x-sunset` defaulted into `Deprecation.RemovalVersion`, and every value the golden spec
  writes there is a date (#355, #417).
- **Probe.** `jq -c '[.. | objects | .["x-sunset"]? | select(. != null)] | group_by(type) | map({type: (.[0] | type), n: length, sample: .[0]})' openapi.json`, for each key.

## Match a library read's rules exactly when mirroring it
`mirror-library-read-rules-exactly`

- **Rule.** A pre-scan, index or stepped reader mirroring a library read follows aliases, and takes
  a key written twice and a merge key's pairs as `docs/parser-library.md#duplicate-key` and
  `docs/parser-library.md#merge-keys` give them for the read it mirrors, the model's or raw YAML's.
  It adds no cap the library lacks: the read's counted work bounds it, never a constant, and
  retried index tokens are left to the whole read. Build a differential case per token kind the
  library treats specially.
- **Why.** A first-key-wins pre-scan let a redeclared self-reference reach the resolver's stack
  overflow, an anchor index missed alias-reached declarations, and an invented cap left references
  unresolved that `main` resolved (#95, #356, #774).
- **Probe.** Diff the mirror's answer against the library's whole read for each special case: a
  duplicate key, an alias, a merge key, a chain past your cap.

## Check every token character, escaped delimiters and dialect dispatch
`exact-token-grammar`

- **Rule.** When validating a fixed-shape token, check its length and every character position. When
  splitting on an escapable delimiter, honour the escape character's own escaping. When a keyword's
  form depends on the dialect, dispatch on the dialect and report the other dialect's form rather
  than accepting it.
- **Why.** A wildcard status check read two of three characters and admitted `1XY`, an escaped
  backslash before a pipe merged two cells, and a boolean `exclusiveMinimum` under 2020-12 was
  accepted as a degenerate bound (#263, #23).
- **Probe.** Write rejected spellings for each length and character position, a cell holding `\\|`,
  and each bound keyword in the other dialect's form.

## Re-validate text after percent or escape decoding before it becomes an identifier
`revalidate-after-decoding`

- **Rule.** Decoded untrusted text must pass the same validity check as the raw input, plus the
  target format's grammar (UTF-8 for a JSON Pointer), before use as a key or identifier.
- **Why.** A percent-encoded %FF in a $ref fragment reached an IR identifier the encoder cannot
  write (#541, #515).
- **Probe.** Compile a spec with `#/components/schemas/%FF` and similar decoded-invalid bytes; read
  the full diagnostic list and confirm the document still round-trips through JSON.

## Probe every raw-YAML reader with alias, anchor, merge-key, tag and quoted spellings
`yaml-alias-anchor-merge-spellings`

- **Rule.** Code reading raw YAML or mirroring the parser resolves aliases, anchors, merge keys and
  tags as the parser does, treats no quoted or aliased spelling specially, and calls the library or
  reads the raw node rather than copy a rule. The model and rule table part at a scalar the parser
  tags as no string (`docs/parser-library.md#undecoded-scalar`).
- **Why.** Aliased, anchored or merged entries dropped silently, and a quoted `<<` raised a false
  cycle (#500, #356). Plain dates read as nothing through grids writing none (#1226, #1280), and
  then a plain `<<` value (#1371).
- **Probe.** Feed each touched reader key and value as alias, an anchored entry, `<<`, quoted `<<`,
  `!!merge`, and at each string position a plain date or `<<`, `!!binary` and a local tag; diff IR
  and diagnostics against the ordinary spelling.

## Make every input route reach the new guard, path or oracle
`every-input-route-reaches-the-guard`

- **Rule.** When a guard, transformation, validation or new branch is applied on one route into a
  consumer, list every other route into it (external $ref documents, overlays, callbacks, direct
  versus behind a $ref, harness oracles that take no options) and confirm each reaches it, or state
  the uncovered route where the next reader will see it.
- **Why.** The anchor release and alias refusals protected only the root document, so overlays and
  externally referenced documents still crashed or lost entries with exit 0, and the harness oracles
  never saw the overlay path (#556, #492).
- **Probe.** Run the same negative fixture through each route (wrap it in an external $ref, apply it
  as an overlay, reach it through a callback) and diff the diagnostics and IR against the direct
  compile.
