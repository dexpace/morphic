# Lossless lowering and honest diagnostics

`CLAUDE.md`'s "lossless by default" invariant in practice: every source construct lands somewhere,
and every diagnostic is true, located, and decided from what actually happened.

## Point every diagnostic at the node and document it is about
`diagnostic-provenance-names-the-real-site`

- **Rule.** A diagnostic's provenance names its own site, not the root or the holding node: a
  sub-entry points at its own keyword, an overlay-added node names the overlay, and a pointer is
  composed from the declaration the value was read from, not a `$ref` mount, with a source index the
  table holds. Distinct sibling sites stay distinct so deduplication cannot merge them, and two
  checkers reporting one code spell the location alike.
- **Why.** Root-stamped notices for several unmounted items deduplicated into one naming none, and
  chained `$ref` findings sent readers to a line in the wrong file (#382, #565).
- **Probe.** Resolve every emitted pointer through the parsed source in a test; compile two sibling
  instances and assert two diagnostics; try a chained `$ref` and an overlay graft
  (`references/lossless-and-diagnostics.md#message-pointer-names-its-document`).

## Name the document for a diagnostic-message pointer outside the report's own
`message-pointer-names-its-document`

- **Rule.** Hold a pointer a diagnostic's message names like a provenance pointer: name its
  document wherever that is not the report's, as `buildFailure` and `spellLoop` in
  `compilers/openapi/internal/load/bindings.go` do ("`<pointer> in <document>`").
- **Why.** On #1977, a fold message named `/components/schemas/Base/properties/p` from `other.yaml`
  without its file, mispointing to `root.yaml`'s own `Base` while provenance checks passed (#1979).
- **Probe.** Compile a construct whose message names a declaration read through a `$ref` into
  another file, and read the message against both files.

## Make each diagnostic's message true and actionable, with matching code and severity
`diagnostic-text-names-what-fired`

- **Rule.** Every branch, position and failure cause needs wording true and actionable for that
  branch: name the culprit (keyword or entry), specific cause, earlier duplicate and unit, state
  what was built from it (kept, dropped or lowered), and say what to do or that nothing needs
  doing. Reuse a code only when its documented meaning fits; set severity from input meaning.
- **Why.** Messages described allOf branches for siblings, blamed the wrong direction, rendered
  blank slots, reused codes consumers select on (#92, #332), and passed true-only checks with no
  culprit, built result or action (#2413).
- **Probe.** Trigger every branch, severity, zero-valued input and symmetric direction; read each
  rendered message against its fixture for (1) culprit, (2) what was built and (3) what to do (or
  that nothing needs doing); failing any is a finding.

## Compile and read every finding without per-code limits or shell distortion
`compile-and-read-every-finding`

- **Rule.** Pass `--diagnostics-per-code-limit 0` to `compile` and `validate`, keeping diagnostics
  beside the IR with `2>"$file"`, reading them via `validate --verify`, or counting from `compile`'s
  JSON (`jq '.diagnostics | length'`). Never `2>&1 >/dev/null | grep` (zsh `MULTIOS` sends IR into
  the pipe too, doubling counts). Write options out or hold them in a zsh array
  (`opts=(--compiler-option a=b)`), as zsh passes a string variable as one argument; a bad flag
  exits 2 like `--verify`, so read stderr's first line.
- **Why.** Default limits hid 3 of 7 findings (#1964), 2 of 5 (#2045) and 10 of 18 added warnings
  on #1977's sweep; a zsh string variable exited 2 (#2044).
- **Probe.** `go run ./cmd/morphic validate testdata/conformance/openapi/extension-promotion.yaml 2>&1 | tail -1`
  beside `--diagnostics-per-code-limit 0` piped to `grep -c -E '^(error|warning|info) '` (4 of 7
  against 7).

## Prove each keyword the reader accepts changes the output
`twin-diff-every-accepted-keyword`

- **Rule.** Every source keyword or field a change reads, lists, documents or comments on must reach
  a typed field, an Unmodeled entry or a diagnostic. A scanner list, a field doc comment naming a
  keyword as its home, or a census comment saying the rest is captured is a claim to test, not
  evidence.
- **Why.** Fields such as allowReserved, propertyNames, minItems and x-* on most objects compiled to
  byte-identical IR with or without them, breaking lossless-by-default with a clean exit (#345,
  #348); a rebuilt check flagged nothing while `Sources` held each text's hash (#1217).
- **Probe.** For each keyword in the vocabulary, compile two specs differing only in it and diff the
  IR, `Sources` cleared, and diagnostics; byte-identical output is an unreported drop, which
  `$comment`, dropped by rule, must show. Enumerate the keywords from the source schema.

## Compile each draft spelling beside its 2020-12 twin at every position
`draft-spelling-beside-its-twin`

- **Rule.** For a change to how a draft's spelling reads (`id`, `definitions`, `dependencies`, a
  list under `items`), compile it beside its 2020-12 twin (`$id`, `$defs`, `dependentRequired` or
  `dependentSchemas`, `prefixItems`) at the root, in a property, an `allOf` and a union branch, a
  nested `items`, `additionalProperties` and a request body, and diff the IR with the spelling
  renamed away: a keyword list written for 2020-12 shows only there.
- **Why.** Three of #1467's later defects showed only so: a tuple under another `items` lowered as
  `false`, and two hand-written keyword lists missed the draft spellings (#1467).
- **Probe.** The twin grid's diffs hold nothing but the renamed spelling.

## Probe every position the table walks before leaving its check to an owner
`owner-reaches-what-the-table-walks`

- **Rule.** Before a rule in `compilers/openapi/internal/specrules` names an `Owner`, which the
  table's engine then skips, probe on `main` and the branch each position the table walks: under
  `not`, `if`, `propertyNames` and `contains`, beside `enum`, an untyped schema, and an extension a
  `$ref` reaches. The owner reaches each, or is handed the value to judge there.
- **Why.** On #1467, leaving a bound's shape to the schema lowering, which reads a constraint only
  where it lowers it, left `{not: {exclusiveMinimum: true}}` and a malformed bound beside an `enum`
  or under `if` unreported (#1467).
- **Probe.** Each position draws the same code on both builds.

## Report malformed or unusable input instead of mapping it to a valid-looking value
`no-silent-fallback-to-a-valid-looking-value`

- **Rule.** A parser fallback, default switch arm or sentinel must never turn unreadable, forbidden
  or unusable input into a value that looks deliberate ({0,0} status, empty AuthRequirement, guessed
  kind, empty method); emit a diagnostic and a no-value result, check every failure signal
  (`references/lossless-and-diagnostics.md#check-every-failure-signal`), and switch over closed
  enums without a guessing default.
- **Why.** A typo'd responses key arrived as a declared default and a malformed security entry
  granted public access, both with no diagnostic (#327, #263).
- **Probe.** Compile each malformed or forbidden spelling the parser can meet and diff its IR
  against the deliberate spelling; identical IR or an empty diagnostic list is the defect.

## Make every early return, fast path and carrier constructor carry the shared path's data
`fast-paths-carry-what-the-shared-path-does`

- **Rule.** When a helper returns early (existing owner, interned node, zero children) or a new
  construct builds its carrier inline or calls a shared constructor, check it applies everything the
  main path applies: every argument at every call site, every fill function, every hook.
- **Why.** An early return on an existing owner and an interning short-circuit skipped the
  constraint path, and an inline-built header Property skipped the detail filler, dropping docs,
  extensions and constraints silently (#363, #149).
- **Probe.** List every return before the shared step and every call site of the constructor; write
  a case that reaches each with the node already present or the child count zero, and diff against
  the main path.

## Merge redeclared fields per attribute and test both orders
`merge-each-field-by-rule-in-both-orders`

- **Rule.** A merge or reconciliation of duplicate declarations, or two writers into one field or
  map, needs an explicit rule for every field of the struct; never keep one side wholesale, never
  assign a zero value over another source's value, and never skip a shared-map write because some
  other construct already holds the key.
- **Why.** Reconciliation took the first allOf branch's constraints and visibility wholesale, so the
  result depended on branch order and later branches' keywords vanished with no diagnostic (#8,
  #92).
- **Probe.** List the struct's fields beside the merge and point at the rule for each; then compile
  complementary keys from each side in both declaration orders and cmp.Diff the documents.

## Pair every new check with must-report-nothing fixtures for valid input
`check-stays-silent-on-valid-input`

- **Rule.** A conflict detector, refusal or structural guard must flag only what it can prove wrong:
  test satisfiable narrowings, opaque types, every valid spelling a spec version allows,
  indirections the compiler unwraps, and file kinds it never reads, and run it over the corpus
  before merge. A shortcut reader (a prefix, an index, a sniff) that cannot decide falls back to the
  full read.
- **Why.** New checks rejected legal multipart bodies and valid 3.0 boolean bounds, and warned on
  allOf narrowings that are satisfiable (#149, #92). A sniff of a bounded prefix refused a longer
  flow-style spec (#341).
- **Probe.** For each check write a must-fire and a must-report-nothing fixture, including
  alias/$ref indirection, every valid spec-version spelling and a valid input past each shortcut's
  bound, then run morphic-harness over testdata and require no new diagnostics.

## Decode into a pointer when a guard must tell null from a value
`null-decodes-to-zero`

- **Rule.** `encoding/json/v2` decodes `null` into a non-pointer as its zero value with a nil error,
  so a guard asking "is this text" answers yes to `null`. Decode into a pointer and read nil as a
  value of the wrong kind, and give each such guard a `null` row.
- **Why.** A promotion guard took `x-deprecated-reason: null` for an empty string from #355 until
  #463 read a `*string`.
- **Probe.** Compile the key with the value `null`, and read the field and the diagnostics.

## Design a promotion target from a keeping node that can record it
`promotion-target-can-record`

- **Rule.** Design a new promotion target from the node keeping its key. Where that node declares
  neither `Provenance` nor `Inferred`, adding the marker is an IR change that lands first, and the
  target's row goes in `docs/ir/unmodeled.md#what-a-promotion-can-fill`.
- **Why.** At `c8fb18b6b`, `x-terminator` lived on `Content`, which then had no marker (added in
  #1937); no skill named the rule before `TestPromotionTable_EveryNodeCanRecord` refused it
  (#1930).
- **Probe.** Add a row for a node lacking both markers (such as `EnumMember`) in a throwaway tree
  and run `go test ./ir -run TestPromotionTable`: `TestPromotionTable_EveryNodeCanRecord` fails.

## Own every refusal and bound; never borrow one from a dependency
`explicit-guard-not-incidental`

- **Rule.** A boundary check is the compiler's own, not a dependency failing or a misreading that
  happens to refuse. When deleting or loosening a path that declined inputs or incidentally bounded
  recursion, add the explicit bound in the same change and re-probe every input class the old path
  handled.
- **Why.** A self-`$anchor` reference overflowed the stack on `main` because only a misreading
  refused one shape, and lifting an anchor skip let a fixture grow past 57 GB (#185, #541).
- **Probe.** Probe the dependency directly with the input you rely on it to refuse; revert the
  incidental guard and run its inputs under a memory and time limit.

## Decide a kept/dropped announcement from what was written
`announce-kept-only-after-the-write`

- **Rule.** A diagnostic that says something was kept, preserved or dropped must be decided from the
  output that was actually written, after the write succeeded; a rebuild that replaces a node must
  retract the superseded build's diagnostics and Unmodeled entries.
- **Why.** Warnings claimed a preservation that never happened when a conversion failed or a merge
  key hid the construct from the raw reader (#382, #185).
- **Probe.** Force the write to fail (bad YAML-to-JSON value, merge-key-supplied construct) and
  assert the 'kept' diagnostic disappears; diff the Unmodeled map against what each announcement
  claims.

## Lower into the IR's typed field, and pick the Unmodeled reason by its strength
`unmodeled-reason-and-typed-home`

- **Rule.** Before keeping a keyword verbatim, check the IR for a typed field. When the design
  promises a lowering, compile each promised case. Classify a kept entry by whether the IR reflects
  it weaker, stronger or not at all, and test the class on the construct's commonest real form.
- **Why.** `itemEncoding` was kept raw beside a typed field, `$dynamicRef` lowered silently to any,
  and an open tuple was tagged `no_ir_home` (#119, #149).
- **Probe.** Grep `ir/` for a field holding each kept keyword, and assert the promised IR kind and
  `UnmodeledReason` for each case the design names
  (`references/lossless-and-diagnostics.md#kept-reason-keeps-its-promise`).

## Hold each kept entry's reason to its promise and nearest sibling
`kept-reason-keeps-its-promise`

- **Rule.** Hold each kept entry's reason to the promise `docs/ir/unmodeled.md#what-a-key-promises`
  gives it, and to the reason the compiler gives the nearest construct of the same kind
  (`git grep -n 'ir.Reason' -- compilers/`; `keyClass` in
  `compilers/openapi/internal/annotation/unknown.go`). A tracker Direction is no precedent.
- **Why.** #1498 kept unmapped encoding entries under `no_ir_home` beside `out_of_scope` for
  undefined keys, following a Direction while saying the entries stay (#1791, #1792).
- **Probe.** Compile #1791's reproduction spec and run
  `jq -c '[.. | objects | select(has("mediaType")) | (.unmodeled // {}) | to_entries[] | {key, reason: .value.reason}]'`,
  reading each reason against its promise and the nearest construct's reason.

## Produce exactly one finding per defect
`one-defect-one-finding`

- **Rule.** When a new check overlaps an existing one (a generalised check, an overriding reader),
  retire or suppress the overlap for the whole class in the same change. A malformed construct is
  reported once, by the grammar-driven load phase: before adding a lowering diagnostic or leaving a
  check to an `Owner` (`references/lossless-and-diagnostics.md#owner-reaches-what-the-table-walks`),
  probe whether load already reports every instance (`references/openapi-lessons.md#validator-scope`).
- **Why.** A bad numeric bound and an ill-formed string each drew two reports, and per-reader
  reports of a `null` schema missed positions load already reported (#539, #23, #1066).
- **Probe.** Plant each defect the overlapping checks cover and assert exactly one entry for it
  (`references/lossless-and-diagnostics.md#exactly-one-before-the-dedup`).

## Assert a single finding before `compile.Diags` deduplicates
`exactly-one-before-the-dedup`

- **Rule.** Assert "exactly one" where the reports are returned, before `Append` in
  `compilers/compile/diags.go` drops an identical duplicate, or plant a duplicate differing in
  message or pointer so it survives deduplication.
- **Why.** Duplicating `routeEntry`'s report in `compilers/openapi/internal/schema/mapping.go`
  passed compile-level tests (`ok`) and failed only the unit test (`FAIL`) (#1879).
- **Probe.** Plant a second identical diagnostic in the returning function and confirm a unit test
  fails before the slice reaches `compile.Diags`.

## Prove every return path and caller delivers its diagnostics
`every-return-path-delivers-diagnostics`

- **Rule.** When a function's diagnostics must survive every return path or every caller, add a test
  per path and caller that fails when that report is removed; before deleting a diagnostic as
  redundant, show the other stage reaches every case including early exits and panics. A diagnostic
  a memo returns only from the call that builds it makes every caller of that call load-bearing.
- **Why.** A refusal path omitted the stream-drop report and callers could drop the
  operation-extension warning with no test failing (#480, #565). An anchor index returned its
  warning only from its first call, so a caller dropping the result lost it for good (#212).
- **Probe.** Delete the report on each return path and each caller in turn and confirm a test
  reddens.

## Read every ok flag, error and exit status
`check-every-failure-signal`

- **Rule.** Every failure signal -- a comma-ok flag, an invariant-guaranteed lookup miss, a shell
  command's exit status in a Makefile recipe -- must be checked and surfaced as a diagnostic or a
  stopped recipe; never continue on a value whose failure was ignored.
- **Why.** Callers returned silently when an interned node was missing, dropping docs and examples
  with no diagnostic; discarding an ok flag would have produced a tag no component answers to; an
  unchecked mktemp ran the whole suite with an empty -coverprofile (#119, #828).
- **Probe.** grep the diff for `_ :=`, `, _ =`, bare `return` in lookup-miss branches and unchecked
  command substitutions in recipes; force each failure (delete the node, make mktemp fail via
  TMPDIR=/nonexistent) and confirm a diagnostic or non-zero exit.

## Move a null member into nullability, and test null in every position
`null-member-handling`

- **Rule.** When a spelling encodes nullability as a list member (type arrays, enum members), move
  the null into the nullability bit, derive kinds from the surviving members, and test null first,
  middle and last; a shared nullability predicate must also be tested on a schema whose enum or
  sibling excludes null.
- **Why.** A nullable enum in the 3.1 type-array spelling degraded to a union of literals, a leading
  null fixed the member kind so the enum degraded, and references admitted null that the enum
  forbade (#267).
- **Probe.** Compile {type:[string,null], enum:[null,a]}, the same with null last, and
  {type:[string,null], enum:[a,b]}; assert an Enum kind, correct nullability per reference, and no
  degradation diagnostic (`references/lossless-and-diagnostics.md#null-alone-keeps-its-type-set`).

## Keep `null` in the type set a value is judged against
`null-alone-keeps-its-type-set`

- **Rule.** The type set a value (`enum`, `const`) is judged against keeps its `null`: taking
  `null` out of a type set of `null` alone reads as no type at all and accepts non-null values no
  instance can carry.
- **Why.** Dropping `null` from the checked type set lowered `{type: "null", enum: [a, null]}`,
  `{type: ["null"], enum: [1, 2]}` and `{type: "null", const: 5}` with no report and dropped `type`
  (#1833, #1858).
- **Probe.** Compile `{type: "null", enum: [a, null]}`, `{type: ["null"], enum: [1, 2]}` and
  `{type: "null", const: 5}`, asserting each is reported with its `type` kept.

## Land a keyword in one IR place whichever path lowers it
`keyword-placement-path-independent`

- **Rule.** When the same keyword or annotation can reach the IR through several lowerings or past a
  dedup guard, its placement must not depend on the path
  (`references/lossless-and-diagnostics.md#fast-paths-carry-what-the-shared-path-does`); a guard
  deciding to skip residue may only run after confirming the data has a home elsewhere.
- **Why.** Visibility residue was dropped exactly for parameters whose schema owns a node, and a
  constraint beside allOf went to Unmodeled while beside properties it went to Constraints,
  defeating lossless capture (#149, #363).
- **Probe.** Compile the keyword beside every container shape (properties, allOf, $ref, parameter
  with and without an owned node) and diff where it lands; confirm none disappears.

## Cover every spelling the spec allows for one concept
`every-spelling-of-one-concept`

- **Rule.** When a change reads a concept the source can spell several ways (nullability as a
  keyword or a null branch, `schema` or `content`, ASCII and non-ASCII twins, case-insensitive
  tokens in another case, both orders of an adjacency, a reference chain
  (`references/lossless-and-diagnostics.md#reference-chain-beside-its-twin`)), write one case per
  spelling and assert identical IR, severities and exit codes.
- **Why.** The null-spelling fix handled keyword spellings only, so a null `oneOf` branch dropped
  `Nullable` at every reference, and a header written with `content` lowered as untyped (#101,
  #185).
- **Probe.** For a spelling `internal/harness/openapicases` writes (a named schema's `$ref` beside
  its keywords or in an `allOf`), `go run ./cmd/morphic-harness -cases full` reports no spelling
  finding the records leave unexplained. For the others, build a table of the spellings and assert
  identical IR and diagnostic codes.

## Write a reference chain beside its one-hop twin until the schema cases write it
`reference-chain-beside-its-twin`

- **Rule.** A conjunct, branch or target written through a schema that is only a `$ref`, or in 3.1
  a `$dynamicRef`, is a spelling of its own: write it beside its twin naming the target, one case
  each, until the schema cases write the chain (#2404).
- **Why.** A two-hop `allOf` target lowered closed where its one-hop twin kept `unevaluated`
  (#2372).
- **Probe.** Compile each pair and diff their IR, the chain's `base` naming the alias where its
  twin names the target, and their diagnostics.

## Search a target spelling's open defects before converging onto it
`converging-spelling-imports-defects`

- **Rule.** Before making spelling B lower as spelling A does, run
  `gh issue list --state open --limit 1000 --search "<A>"`. Compile each defect's reproduction with
  B on `main` and the branch. Keep B's `main` behaviour where the branch is worse, or name the
  defect in the rule's Status and on the issue.
- **Why.** Converging `base64url`, `http-date` and `unixtime` onto `format: byte` imported #1851
  (bounds on decoded scalars) and #1214 (multipart filename on `bytes`) (#1893, #1898).
- **Probe.** Quote the `gh issue list` hits beside both builds' outputs for each reproduction.

## Fixture every version, location and override level a rule depends on
`cover-every-version-location-and-level`

- **Rule.** When a value's source or legality varies by spec version, parameter location or
  declaration level, test each value of that axis: a name from a 3.2-only field needs a 3.0 and 3.1
  fallback, the most specific level wins, a default is legal at its exact location, and fixtures
  respect the format's co-location rules.
- **Why.** Every 3.0 and 3.1 server and response reached the IR nameless, operation-level servers
  lost to the path item's list, and a querystring parameter got a style the spec forbids (#261,
  #272).
- **Probe.** Compile one document per supported version and one declaring the keyword at path-item
  and operation level; grep the IR for empty names per entity kind.

## Lower one construct at every position that can hold it
`same-construct-at-every-position`

- **Rule.** When a change lowers, keeps or reports a keyword at one schema position, enumerate every
  position: each schema, schema map or schema list a field of `compilers/openapi/internal/specrules`
  holds, and each `schemaFields` key in `compilers/openapi/internal/reftable/grammar.go`, with the
  schema written inline, as a `$ref` to a declaration, beside a `$ref`, and under an `$id` naming
  another base, its `$ref`s relative and absolute. Make each reach the same path or record what it
  cannot carry.
- **Why.** Parameter, header and nested-object positions dropped keywords the property position
  kept (#149, #156), and inline branches under two `$id` bases fold a keyword they spell alike
  (#1408).
- **Probe.** Compile one fixture writing the construct, with a sibling keyword and an `x-` key, at
  every position and spelling the Rule lists, and diff the IR and diagnostics per position and
  spelling.

## Diff the reports an object draws kept whole against lowered
`kept-whole-draws-the-lowered-reports`

- **Rule.** When keeping whole an object lowered elsewhere, compile a spec and its twin taking the
  other path and diff diagnostic codes. Every report the kept path drops is still made, or excused
  by a sentence in the rule keeping it whole, so a test pinning silence pins a recorded decision.
- **Why.** #1498 kept whole an unmapped Encoding Object while its lowered twin drew two
  `unknown-object-key` warnings and a `reserved-header-name` (#1660); `main`'s other kept-whole
  objects drop them too (#1662).
- **Probe.** `diff <(go run ./cmd/morphic validate --verify --diagnostics-per-code-limit 0 a.yaml 2>&1 | grep -E '^(error|warning|info) ' | cut -d' ' -f1,2) <(go run ./cmd/morphic validate --verify --diagnostics-per-code-limit 0 b.yaml 2>&1 | grep -E '^(error|warning|info) ' | cut -d' ' -f1,2)`.

## Decide and test the combination when keywords co-occur
`test-co-declared-keywords-together`

- **Rule.** When a lowering reads several keywords that may be co-declared (prefixEncoding with
  itemEncoding, readOnly with writeOnly, minimum with exclusiveMinimum, allOf with oneOf, explode
  with an empty style, siblings a rewrite target cannot carry), test the pair directly; a dropped
  partner goes to Unmodeled or a diagnostic, never only into a message.
- **Why.** Ordered early-return guards and single-path lowerings kept one keyword of a pair, so
  {minimum:10,exclusiveMinimum:0} and {minimum:10} compiled byte-identical (#346, #322).
- **Probe.** For each keyword pair the code reads, compile the pair, each keyword alone and neither,
  and diff the documents; two identical outputs for different inputs is the drop.
