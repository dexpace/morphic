# IR lessons

What an IR change meets that `docs/ir` does not say: other branches claiming the same version,
hand lists that must name a new field, guarantees a type held without stating them, and the
premises a design rests on. `references/designing-emitters.md` holds the rules for an emitter
design.

## The PR merging second takes the next version
`version-collisions`

- **Rule.** A branch bumping `IRVersion` takes the version after its base's, whatever other open
  PRs claim, and the PR merging second keeps `main`'s row and entry, moves the constant to the next
  version and appends its own under it. Any of the constant, the `generations` row and the
  version-history entry can merge silently, so check for a repeated version after each merge
  moving one.
- **Why.** #1065 and #1066 both set 0.18.0 and the constant merged with no conflict; #734 and #735
  conflicted only in the history; and two setting 0.30.0 conflicted in the constant, their rows and
  entries merging clean, doubled (#1378).
- **Probe.** After the merge, `grep -o 'version: "[0-9.]*"' ir/irversion_test.go | sort | uniq -d`
  prints only 0.3.0 and 0.4.0, repeated by design, and
  `grep -oE '^- \*\*[0-9]+\.[0-9]+\.[0-9]+\*\*' docs/ir/version-history.md | sort | uniq -d` prints
  nothing.

## Bump report SchemaVersion when a finding's shape changes
`report-schema-version`

- **Rule.** `engine/report`'s `SchemaVersion` in `engine/report/json.go` moves with any change to a
  finding's shape, a field of `ir.Diagnostic` included, and `TestSchemaVersion_PinsTheEncodedShape`
  holds it. An `ir.Diagnostic` change bumps both `IRVersion` and `SchemaVersion` where both shapes
  move.
- **Why.** #2098 moved `SchemaVersion` from 1 to 2 beside the new `ir.Diagnostic.Related` field,
  while `morphic-changing-the-ir` named `IRVersion` alone (#2129).
- **Probe.** `go test ./engine/report -run TestSchemaVersion_PinsTheEncodedShape`.

## A history entry lists the ID forms and diagnostic codes its change moves
`entry-lists-moved-ids-and-codes`

- **Rule.** A bump's entry in `docs/ir/version-history.md` lists the ID forms and diagnostic codes
  its change moves, as `docs/ir/ir-version.md` ("A bump's entry names the IDs and codes its change
  moves") says, and those no golden witnesses by
  `references/ir-lessons.md#entry-lists-go-moves-and-exit-changes`. Its counts take
  `references/ir-lessons.md#entry-counts-at-the-final-head`. No test holds an entry to them until
  #2087.
- **Why.** Nothing asked an entry to list either move (#2399): 0.69.0 (#1977) names neither form of
  its moved property IDs, nor 0.70.0 (#1996) a finding moved to `openapi/composition-lowering`.
- **Probe.** IDs, indices reduced, and codes:
  `git diff origin/main... -- testdata | perl -lne 'print "$1 $2" =~ s{/\d+(?![^/])}{/<n>}gr if /^([-+]).*"(?:id|code)": "([^"]*)"/' | sort | uniq -c`.
  A form or code printed with `-` moved or went; its hunks name the construct. On `9562ea46d^!`
  it prints `p/openapi/<model>/properties/<p>` going and
  `p/composed/<model>/oneOf/<n>/allOf/allOf/properties/<p>` coming.

## A history entry lists the moves only Go code and the Breaking section show
`entry-lists-go-moves-and-exit-changes`

- **Rule.** An entry lists each code or severity move that a change's Go shows and no golden under
  `testdata` witnesses, tests included, and each exit-status change its PR's Breaking section names.
- **Why.** #2354's 0.75.0 at `4155fde8e` left out the move from `pass/composition-cycle` to
  `openapi/budget-exceeded` of a cycle redeclaring a field 65 times, which only a Go test witnessed
  (#2491).
- **Probe.** Codes a changed Go line spells:
  `git diff origin/main... -- '*.go' | perl -lne 'next if /^(\+\+\+|---) /; next unless /^([-+])/; my $s = $1; print "$s $1" while /"((?:openapi|pass|compile|engine|ir)\/[a-z][a-z0-9-]*)"/g' | sort -k2 | uniq -c`;
  severities emitted:
  `git diff origin/main... -- '*.go' ':!*_test.go' | grep -E '^[-+][^-+].*Severity(Error|Warning|Info)\b'`.
  On `be54d0d3^!` the first prints `openapi/budget-exceeded` coming, which
  `references/ir-lessons.md#entry-lists-moved-ids-and-codes`'s probe does not.

## Pin an entry's revisions and measure its counts again at the final head
`entry-counts-at-the-final-head`

- **Rule.** An entry's count names the base and head it was measured between, each pinned to
  `main` or to the PR holding it, as every revision the entry names is
  (`.claude/skills/morphic-curating-skills/references/rule-format.md#pin-a-revision-where-it-stays`).
  Where a commit under `compilers`, `ir` or `passes` lands after either, measure again before the PR
  leaves draft and after each merge of `main`; the test plan names the head they hold at.
- **Why.** Six of #2354's 0.74.0 corpus counts, measured at its `0c457e650`, had drifted by its
  final head (#2436); its entries named branch revisions with no PR (#2498).
- **Probe.** `git rev-list --count --no-merges <measured head>..HEAD -- compilers ir pass` and the
  same from the measured base to `git merge-base origin/main HEAD` each print 0. Against #2354's
  head `dbb5aa18`, the first prints 242 from `0c457e650` and 0 from #2354's `8ff17fa9`.

## Classify every field you add to package ir, walker state included
`classify-ir-fields`

- **Rule.** A struct field anywhere in package `ir`, unexported walker state included, meets the
  classification tests in `ir/irverify` and `ir`: an integer field needs an `integerFields` entry,
  a `[]string` a `stringLists` entry, an ID-typed field an `idPositions` entry in `ir`, and no map
  may key an ID to an ID. Shrink walker state before classifying it (and keep `typeDef` reserved:
  `references/ir-lessons.md#sealed-marker-reserved`). Remove a deleted field's entry with it: each
  table's test refuses a stale entry.
- **Why.** Walker state added for `ir.FlattenedProperties` failed all three tests, and an alias
  memo mapping an ID to an ID was refused (#1141); a pair of reference-key fields failed the
  integer test (#737).
- **Probe.** `go test ./ir ./ir/irverify -run 'AreAllClassified|EveryShapeIsOneTheReadingReads'`;
  plant an entry for a field that does not exist in each table and watch its test fail.

## A new named string type says whether it is a class of ID
`classify-named-strings`

- **Rule.** A named string type in package `ir` needs an `identityClasses` entry in
  `ir/irverify/duplicates_internal_test.go` saying whether it is a class of ID and, if so, what
  resolves its references. An entry for a type no longer declared fails too.
- **Why.** A class nothing resolves goes unchecked in silence (#50), and
  `references/ir-lessons.md#classify-ir-fields` does not reach a type, so a change sized from it
  missed this list (#1225).
- **Probe.** `go test ./ir/irverify -run TestIdentityClasses_AreAllClassified`.

## A position that only mentions a type is no use of it
`mention-is-no-use`

- **Rule.** A new `TypeID` position that names a type without using it stays out of `ir.TypeEdges`
  and each reader that takes the class as a use, as reachability does; a reader resolving references
  keeps it, since a mention can dangle.
  `TestAppendTypeIDs_ReadsWhatTheTypeGraphReads` holds `appendTypeIDs` to `ir.TypeEdges` for a type
  definition's fields, and nothing holds it for a position only an operation holds.
- **Why.** `appendTypeIDs` reads an operation by reflection, so such a position becomes a GraphQL
  root and the check on field arguments reports nothing on its type, which classifying the position
  does not show (#1223).
- **Probe.** `git grep -nE 'TypeFor\[(ir\.)?TypeID\]' -- '*.go' ':!*_test.go'` lists the code readers
  (documents: `references/ir-lessons.md#reference-lists-in-documents`).
  Add a struct holding a `TypeID` to `ir.Docs`, leave it out of `ir/edges_test.go`'s oracle, and
  `TestAppendTypeIDs_ReadsWhatTheTypeGraphReads` fails until `appendTypeIDs` skips the struct.

## A new TypeID position is read in the documents listing references
`reference-lists-in-documents`

- **Rule.** Check a new `TypeID` position against each list of references a design document gives,
  as well as the readers in code: a reader the documents specify and no code implements has no line
  for a grep to find and no test to redden.
- **Why.** `docs/emitters/refine/decorators.md` listed what an aliased type's collapse rewrites
  without the new `DocRef.Type`, so a span naming a decorator pointed at a type with no
  declaration, past the PR's sweep of the code readers (#1219).
- **Probe.** `git grep -nE 'each reference|every reference|mapping or default' -- docs/emitters docs/ir`
  finds the lists, each read for the new position.

## Find every list a new ID class must join
`new-id-class`

- **Rule.** A new ID type joins every hand list of ID classes: the kind constants and
  `ir.IDKinds`, the compiler's kind table, `irverify`'s prefixes, ID types and identity classes,
  the reference label tables, and each hand-written loop over the registries. List the files by
  searching for existing ID types together, never from memory. A reserved space takes
  `references/ir-lessons.md#reserved-space-takes-no-qualifier`.
- **Why.** Adding a server ID class touched lists across `ir`, `ir/irverify` and
  `compilers/compilerkit`, one of which only `TestIDPositions_AreAllClassified` notices missing, and
  the registry checks loop over each registry by hand (#1144).
- **Probe.** `git grep -l EnumMemberID -- '*.go' | xargs grep -l GroupID` lists the files; each
  must name the new type.

## A reserved ID space takes no document qualifier
`reserved-space-takes-no-qualifier`

- **Rule.** A space `irverify` reserves for a kind (`IDSpacePrimitive` and `IDSpaceUnresolved` in
  `ir/ids.go`; `checkUnresolvedSchemes` in `ir/irverify/unresolved.go` holds the second) takes no
  document qualifier. Mint a node of that kind in the reserved space whatever document declares it.
- **Why.** Minting an unresolved auth scheme in a qualified space (`unresolved@other.yaml`) passed
  every hand list and failed `morphic compile --verify` with `ir/unresolved-auth-space` (#1937,
  #1962).
- **Probe.** `go run ./cmd/morphic compile --verify` on a root whose path item `$ref`s an operation
  in a second document requiring a scheme neither declares: it reports
  `openapi/unresolved-security-scheme` and no `ir/unresolved-auth-space`.

## A new ID namespace rewrites every golden; a composed key needs none
`new-id-namespace`

- **Rule.** `Document.IDSpaces` declares what a compiler can mint, not what a document uses, and
  goldens store it, so a new entry in a compiler's `Namespaces` changes every golden, unlike a
  version bump: show no other line moved, land a spec minting it, and trial-merge the open PRs
  (`.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-open-prs`).
  `composedMember`'s `composed` keys below `<model>/allOf` name no source construct
  (`docs/compilers/openapi.md#allof-redeclared-property`), so a node minted at one needs no new
  namespace, only an injective key (`references/ir-lessons.md#minted-key-injective`).
- **Why.** One entry in the `auth` list changed all 128 goldens by one hunk each, and
  `TestNamespaces_DeclaredAreExactlyWhatTheCorpusUses` refused it while no spec minted it (#1213).
  No rule named the `composed` key (#2347).
- **Probe.** `go test ./compilers/openapi/e2e -run 'TestConformance|TestGolden' -update`, then
  `git diff -U0 -- testdata | grep -E '^[-+] ' | sort | uniq -c` prints the namespace's lines alone.

## Show a minted ID's key injective across its owners
`minted-key-injective`

- **Rule.** Before a minted ID lands, name what makes its key unique. Then build two owners that
  agree on it and differ in content: across type namespaces sharing a pointer (`openapi` or `anon`
  beside `composed`), at each nesting position, and with targets that differ so `irverify`'s
  fingerprint cannot excuse the repeat.
- **Why.** On #1977 at `162f83147`, a `composed` model and the inline `anon` model at one pointer
  minted the same settled property ID, failing `morphic compile --verify` with a duplicate
  property ID (`ir/duplicate-prop-id` then, exit 2) past four review rounds (#1980).
- **Probe.** `go run ./cmd/morphic compile --verify` on #1980's two-owner spec (`exit status 2` at
  `162f83147`, exit 0 at `main`).

## Never give a non-`TypeDef` type a `typeDef` method or embed a `TypeDef` kind
`sealed-marker-reserved`

- **Rule.** The `TypeDef` completeness tests find members by the unexported marker method
  `typeDef`, and `exhaustive` in `.golangci.yml` checks `ir.TypeDef` type switches against every
  implementing type in scope. Any non-`TypeDef` type in `ir` declaring `typeDef`, or any type
  anywhere embedding a `TypeDef` concrete kind, becomes a phantom member. Check method names and
  embeds before touching `allKinds` or switch arms.
- **Why.** A walker's `typeDef` method failed kind-list tests and miscounted payload carriers in
  `passes` (#814); `.golangci.yml` enabled `exhaustive` on `ir.TypeDef` type switches (#2431).
- **Probe.** `go test ./ir -run TestTypeDef`, `go test ./passes -run TestEncodingCarriers`, and
  `make lint`.

## Restore what the old type guaranteed when you change it
`type-held-invariants`

- **Rule.** When a map becomes a list, a set a slice, or a single field a list, write down what
  the old type guaranteed (unique keys, no order, no nil) and restore each as an `irverify` check,
  unless a valid source may break it, in which case the compiler folds and reports. Probe first
  whether the parser can produce the violation.
- **Why.** `OAuthFlow.Scopes` went from a map to a list for source order, and a scope named twice
  verified clean until `irverify` gained a check for a duplicate scope (#878).
- **Probe.** In a test, build a document holding what the old type could not and assert
  `irverify.Verify` reports it.

## Sweep the comparisons of a struct whose field becomes a pointer
`pointer-field-ends-value-equality`

- **Rule.** When a value field of a struct becomes a pointer, `==` on the struct still compiles and
  compares that field by address. Find every comparison of the struct, or one holding it by
  value, map keys and `comparable` type arguments included, and make each meaning value equality
  compare deeply. A merge of `main` reruns the sweep
  (`.claude/skills/morphic-shipping-prs/references/merging-main.md#merged-code-meets-a-changed-type`).
- **Why.** #1370 made `XMLHints.Wrapped` a `*bool`, and merging `main` brought in #1656's
  `*a == *b` over two declarations' hints. Build, vet, archtest and the goldens passed the
  merge, while identical hints drew a report (#1677).
- **Probe.** Add `_ [0]func()` to the struct and run `go vet -gcflags=-e ./...`: each
  `cannot be compared`, `invalid map key` or `comparable` error is a site. Rewrite those and rerun
  until none prints, as a failing package hides its importers' sites.

## Sweep the predicates that name a struct's fields when it grows one
`predicates-that-list-fields`

- **Rule.** When an `ir` struct gains a field, find the code that names its siblings one by one (an
  emptiness test, an equality, a comparison with the zero literal) and give each such predicate a
  reflection test that sets every field alone, so the next field added fails there. One naming them
  by spelling takes `references/ir-lessons.md#predicates-that-spell-fields`, and a value a test
  calls fully populated `references/ir-lessons.md#populated-value-sets-every-field`.
- **Why.** A part-encoding emptiness check named each field, so an encoding declaring only the new
  `allowReserved` would have been dropped, with every golden and conformance test green (#1144).
- **Probe.** `git grep -nE '\.<Sibling> (==|!=)|[=!]= \(?(ir\.)?<Struct>\{'`, with `<Sibling>` a sibling
  field's name and `<Struct>` the struct's.

## Hold a predicate naming fields by spelling to Go field names, never member names
`predicates-that-spell-fields`

- **Rule.** A predicate naming a struct's fields in string literals takes the reflection test
  `references/ir-lessons.md#predicates-that-list-fields` asks, over Go field names. One over encoded
  member names is ruled out: a map key or verbatim value spelt alike matches it too.
- **Why.** #2354's `77dde745d` skipped `ir.TypeCommon`'s members by JSON name, so two unions apart
  only in a mapping key spelt `docs` compared alike, past the selector probe (#2469).
- **Probe.** `git grep -nE '"(<json>|<Sibling>)"' -- '*.go' ':!*_test.go' | grep -v 'json:"'`, with
  `<json>` the sibling's member name. For `Docs` at `77dde745d` it lists `samemeaning.go`, which the
  selector probe does not.

## Hold a value a test calls fully populated to every field
`populated-value-sets-every-field`

- **Rule.** A value a test calls populated in full names a struct's fields by hand, so a field the
  struct gains is left zero there with every round trip green. Hold it with
  `assertNoFieldZero` in `ir/helpers_test.go`, which `assertJSONContract` and
  `assertTypeDefRoundTrip` there call, naming each field it leaves zero with the reason. A struct no
  test hands `assertNoFieldZero`, as one round-tripped arm by arm or held only inside another, is
  held by none until the check of #1679 lands: until then, set each field it gains in a round-trip
  value.
- **Why.** #1367's four fields went unset in two values their contract tests called fully
  populated, so a `json:"-"` tag on any of them passed both (#1670).
- **Probe.** Each test whose comment `git grep -niE 'fully( populated|$)' -- 'ir/*_test.go'` hits
  calls one of those three.

## Read what the documents assume of a field before changing its values
`widened-field-values`

- **Rule.** When a lowering starts writing a value a field did not hold (a primitive, mode or
  media type), or stops filling it at a position, grep the field and its old values across
  `docs/`, find each normative statement that assumes the old set, and change it or name the gap
  there. No emitter reads the value yet, so no test objects, but it changes meaning,
  which `docs/ir/ir-version.md` bumps for.
- **Why.** The default streaming policy gained `+json-seq` while the `Framings` default named media
  types exactly, and `Enum.ValueType` gained `date`, `uuid` and `decimal` while Go lowers a closed
  enum to typed consts, which those types lack (#1191, #1202).
- **Probe.** `git grep -nF -e '<field>' -e '<old value>' -- docs`, and list each statement read in
  the PR body. Then take `references/ir-lessons.md#widened-field-consumers` and
  `.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-prose-a-meaning-change-falsifies`.

## Another node or a new ID namespace bumps nothing
`verdict-on-another-node`

- **Rule.** A lowering that mints a new node of a declared kind, moves a reference to another node,
  or adds an ID namespace changes no key's meaning, IDs being opaque to consumers
  (`docs/ir/identity.md`), and bumps nothing. A moved `Provenance.Pointer` takes
  `references/ir-lessons.md#moved-provenance-pointer`; a node changing kind at an existing ID takes
  `references/ir-lessons.md#kind-change-at-an-id-bumps`; a value a consumer switches on takes
  `references/ir-lessons.md#widened-field-values`.
- **Why.** The redeclared-field merge added the `composed` namespace and minted composed models
  (#1181), then nodes holding two declarations' bounds (#1307), each without a bump, while the
  skill's values bullet read as asking a bump for each (#1657).
- **Probe.** `git show <merge> --stat -- ir/document.go docs/ir/version-history.md` lists neither
  file for #1181's `20017d99b` or #1307's `7cf3f95fc`.

## A node changing kind at an existing ID bumps IRVersion
`kind-change-at-an-id-bumps`

- **Rule.** A pass or lowering that replaces a node of one kind with a node of another at an
  existing ID changes a value consumers switch on and bumps `IRVersion` (`docs/ir/ir-version.md`).
- **Why.** #1707 bumped `IRVersion` to `0.42.0` when `const-unions` rewrote a `Union` as an `Enum`
  at the union's own ID, while `references/ir-lessons.md#verdict-on-another-node` and
  `references/ir-lessons.md#widened-field-values` left the case unnamed (#1808).
- **Probe.** `git show 632099c95 --stat -- ir/document.go docs/ir/version-history.md` lists both
  files for `0.42.0`.

## A moved provenance pointer alone bumps nothing; a class recording another place does
`moved-provenance-pointer`

- **Rule.** A node recording another `Provenance.Pointer` changes a value, not a key's meaning,
  and bumps nothing, its ID moving with it where `docs/ir/identity.md#what-irverify-holds` ties
  the two. A hint composed from that position, as
  `commonFor` in `compilers/openapi/internal/schema/hoist.go` composes an anonymous node's, moves
  too, and `SKILL.md`'s Version step decides the bump. A change to which place a whole class
  records, such as use site or declaration, changes the key's meaning and bumps `IRVersion` with
  the row's `meaning` (`docs/ir/ir-version.md`).
- **Why.** #1009 bumped to `0.17.0` at an unchanged shape when each node another file declares
  moved from its use site to its declaration, and the skill said nothing of one node's pointer
  moving (#2346).
- **Probe.** `git show 461d16e32 -- ir/irversion_test.go` adds the `0.17.0` row, its `meaning`
  saying what each document declares is lowered there.

## Ask each reader of a widened or unfilled field what it did with the old value
`widened-field-consumers`

- **Rule.** When a field's values widen, or a lowering stops filling it at a position, list the
  field's readers in every package, `ir`'s predicates included, and ask what each did with the old
  value: one may depend on it with no sentence saying so, or decide a node's kind on it.
- **Why.** A file body's `Content.Type` held only `bytes`, so a plain upload needed no rule and had
  none, and grepping the field and its old values on the request side found nothing (#1191, #1204).
  #1706 stopped filling `Model.Discriminator` on a type array's `object` variant, so `mapOnly` made
  one holding only a catch-all a map, past five review rounds (#1710).
- **Probe.** `git grep -nE '\.<Field>([^A-Za-z0-9_]|$)' -- '*.go' ':!*_test.go'`; list in the PR
  body each reader asked, and its answer.

## Say which declarations a reader of a flattened member needs
`flattened-member-declarations`

- **Rule.** A flattened member (`ir.FlattenedProperties`) takes every facet bar `Required`,
  `Secret` and `Deprecation`, which accumulate, from one declaration, and lists the rest in
  `Overridden`. A new reader's comment says which its question needs, and it reads those: what an
  instance carries conjoins compatible declarations
  (`references/ir-lessons.md#disjoint-declarations-take-the-flattening`), while what the member
  renders as is the taken one.
- **Why.** A redaction an overridden declaration asked for was dropped (#1211). On #1700, tag
  inference read only the taken declaration, so a declaration redeclaring the tag as a plain string
  hid each variant's pin, and the mapping was keyed by component names (#1704).
- **Probe.** Compile a composition that redeclares the member more loosely than what it composes,
  and read the reader's result.

## Disjoint member declarations take the flattening's choice
`disjoint-declarations-take-the-flattening`

- **Rule.** What a flattened member's instance carries conjoins its declarations where they admit a
  common value; where they admit none, it takes the declaration the flattening takes, as the later
  conjunct governs (`docs/ir/models.md#the-flattening`).
- **Why.** On the golden spec @`bc6fad24`, 355 `success` members in 355 models redeclare
  `enum: [false]` over `enum: [true]`; #1719's first draft conjoined both and left all 355 with no
  value (#1741).
- **Probe.** Compile a model redeclaring a composed member to a disjoint value set
  (`success: {enum: [false]}` over `success: {enum: [true]}`); the reader yields the later
  declaration's values, not an empty set.

## Count what a design assumes about real input before choosing it
`measure-the-premise`

- **Rule.** Before choosing a shape a consumer will use, write the job they do with it and the fact
  about real input it rests on, then count it on the golden spec and corpus through `ir`'s own
  derivations (`references/ir-lessons.md#measure-through-irs-own-derivation`,
  `.claude/skills/morphic-reviewing-prs/references/design.md#program-from-the-document`).
  A program running the proposed rules shows only that they are total, assuming that fact;
  a worked example, chosen to fit, shows nothing; for code not yet built,
  `references/ir-lessons.md#premise-about-planned-code`.
- **Why.** A design kept one error type per body, as a worked example had it, and a run placed every
  failure, yet most operations with several error bodies used one type for all, status telling
  failures apart, uncounted until a reviewer asked (#1167).
- **Probe.** Each decision in the PR body names its premise and a command that could falsify it;
  one with neither is unproved.

## Search the design documents for a premise about code not yet built
`premise-about-planned-code`

- **Rule.** A premise about code that only `docs/` plans, such as what a configuration layer will
  hold, is measured by searching every Go block and table under `docs/` for the type, field or call
  it names, quoting each hit against the premise beside the golden-spec count.
- **Why.** A decoder keeping a `null` inside a raw JSON member was taken to disagree with no
  document on the premise that no planned layer holds raw JSON, while
  `docs/emitters/contract/shaping-hints.md` gave a hint an `ir.RawValue` map (#2310).
- **Probe.** `git grep -nE 'jsontext\.Value|RawValue' -- docs/emitters` lists the hint among its
  hits.

## Measure with an unexported IR derivation through `export_test.go`, never a copy
`measure-through-irs-own-derivation`

- **Rule.** A measurement needing a derivation `ir` keeps unexported reaches it through a test-only
  export in `ir/export_test.go` from an uncommitted scratch test in `ir`'s directory, or asks for
  the export and cites that request. Never copy the function or use `go:linkname`.
- **Why.** Measuring `ir/naming.go`'s `SourceWords`, unexported then, a copy that dropped the
  underscore break counted 6,650 where the real function counted 6,292 (#1789).
- **Probe.** Compare the `ir/export_test.go` route's count against a copy's on one input; they
  differ by the step the copy dropped.

## Weigh designs that differ in what they rest on, not only in how they spell it
`weigh-the-framing`

- **Rule.** Include a design the issue's framing leaves out, and make the designs differ in the fact
  they key on. Call a choice forced only after naming what the comparison held fixed and changing
  it, and give each rejected option's failing input, not only its cost.
- **Why.** Comparing a leaf per body with client and server branches held fixed that the exception
  is the failure, and concluded only one fact could be a class. A wrapper lay outside the comparison
  until a reviewer asked, and the count that followed showed a status tree nesting inside fault
  (#1167).
- **Probe.** For each option rejected as impossible, compile or cite the constraint, then restate it
  without what the options shared and check that it still holds.

## Sweep a predicate over every code point where Unicode publishes its property
`sweep-a-published-property`

- **Rule.** A predicate claiming a property Unicode publishes, such as default-ignorable or white
  space, is swept by a throwaway test over every code point against the UCD files for
  `unicode.Version`, beside its witnesses, and each range bound it holds has a witness on each side.
- **Why.** A fix for #832 had a witness per class in `isInvisible`, yet moving a range's lower
  bound from U+FFF9 to U+FFF8 reddened no test (#832).
- **Probe.** The sweep prints no code point where the predicate and the UCD files differ.
