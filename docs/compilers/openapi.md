# OpenAPI compiler — lowering specification

This document is normative for `compilers/openapi`, as the [IR design](../ir/README.md) is
for the IR: it states which OpenAPI 3.0, 3.1 and 3.2 documents the compiler reads, how each
construct of one lowers into the IR, where it keeps what the IR does not model, and every diagnostic
it reports. The IR's shapes, and what a consumer may rely on, are the IR design's, and nothing here
restates them.

Each rule is a heading whose text is its key, a stable slug that code, tests and the other documents
cite as `docs/compilers/openapi.md#<key>`. A rule retains its key when its text changes, and a rule
that is renamed takes every citation of it along. Its text states the rule: what the construct
lowers to, what is kept verbatim and under which reason, and each diagnostic, written in full as
`openapi/<code>` with its severity and the position it is reported at. The rule then closes with the
evidence that pins it, one bullet per field:

- **Cases** — the conformance cases (`testdata/conformance/openapi`) that exercise it.
- **Codes** — every diagnostic code it reports. Each is written in the text, where the text says
  when it fires.
- **Tests** — Go tests that pin what no case reaches, as `package.TestName`: `openapi` for the
  compiler's own package, `e2e` for its end-to-end tests, an internal package's name otherwise.
- **Status** — what the rule leaves open: where the compiler does not yet do all the rule says, or a
  question the rule does not settle, each naming the issue that tracks it, or the milestone that
  schedules work not yet begun. An issue is named here and nowhere in a rule's text.

The fields are the only bullets a rule writes at the margin, since each is read as one; a list in a
rule's text is numbered.

A rule names a case or a test, or says in its Status what it leaves open. The `TestLoweringSpec`
tests in `compilers/openapi/e2e` hold every field to the code and read it both ways: each
conformance case is named by a rule, and each code by a rule or by `codesOutsideTheRules`, which
gives the reason a code has no rule. [`CONTRIBUTING.md`](../../CONTRIBUTING.md) walks adding a rule.

## Words the rules use

Each row gives a term one fixed sense, and the last column names the word the rules below still
write for it. Where a sentence uses that word in the term's sense, a change that edits the sentence
writes the term; the word's other uses are plain English and stay. The IR's own terms (*type node*,
*matches*, *match result*, *alias chain*, *chain target*, *Unmodeled entry*, *typed field*,
*prevailing* and *affected node*, and *intersection*), with the words the rules still write for them,
are in [the IR design's words](../ir/README.md#words). A rule that needs a new term adds it here in
the same change, using standard OpenAPI, JSON Schema, or compiler terminology.

| Term | Meaning | Still written |
|---|---|---|
| position | The place a schema is used: a component, a property, an array's items, a union branch, a parameter's or a body's schema. A `$ref`'s own location is its *reference site*. `ir.Position` (source line and column) keeps its own sense. | |
| allOf entry | One element of an `allOf`. An *entry* alone is this one. A change writes the other sense in full, as an *Unmodeled entry*; an entry of a map, such as a component's, is plain English. | |
| adjacent | Of a keyword, written in the same Schema Object as another. | beside |
| conjunct | One constituent of a schema position's conjunction: its adjacent keywords, an inline `allOf` entry, a `$ref`, or a union alongside them. | |
| conjunction | The conjuncts of one schema position together. | |
| primary conjunct | The conjunct that decides a refinement, with the other conjuncts applied to it ([`allof-refinement`](#allof-refinement)). | principal |
| outer conjunction | The conjunction outside the union a schema position lowers. A *body* is always an HTTP body. | rest |
| flattened entry | An inline `allOf` entry merged into the node its position lowers to ([`allof-inline-residue`](#allof-inline-residue)). | |
| preserve, preserved | Record verbatim into an `Unmodeled` entry, and nothing else ([`verbatim-preservation`](#verbatim-preservation)). | keep, kept |
| pending unmodeled entry | One conjunct's deferred preservation of a keyword (`unmodeled.PendingUnmodeled`), resolved once its node's lowering finishes. `unmodeled.Collector` holds a node's, and its `Resolve` resolves them. | pending keep |
| prevailing, superseded | What a rule takes over the others, such as a declaration, a union or a value set, and each it does not take. A fold's report of two declarations names the one taken under `ir.RelatedPrevailing`. | chosen, passed over; wins, loses |
| unconsumed | Read by no lowering. | unread |
| unimplemented | Without a typed field in the IR yet, preserved verbatim in `Unmodeled` under `ir.ReasonUnimplemented`. | |
| unsupported keyword | A keyword without a typed field on the node its position lowers to, though another kind of node may have one. It is preserved verbatim in `Unmodeled`, under the reason its rule states ([`shape-applicator`](#shape-applicator), [`content-vocabulary`](#content-vocabulary)). | unhomed, no home |
| no-op | Adds no constraint beyond what the rest of the conjunction already expresses. | says nothing |
| fixup | A decision taken in a step run once the type registry is whole, most often a `compilerkit.Fixup`, as the fold of a model's members is. | settle, settlement |
| interpretation | How a spec minor version or compiler policy interprets a keyword (for example, `nullable-inference` interpreting `nullable: true`). | reading |
| fold | Reconcile multiple declarations of one property into a single property definition ([`allof-redeclared-property`](#allof-redeclared-property)), or several conjuncts' values of one keyword into one. | merge |
| equivalent | Matching the exact same set of JSON values. | alike |
| reference chain, hop, end, reference cycle | The `$ref` edges followed from a position, one hop each, to the resolved target schema at the chain's end. A chain returning to an earlier node is a reference cycle ([`reference-cycles`](#reference-cycles)). | loop |
| link | A hyperlink or an OpenAPI Link Object ([`links`](#links)), and nothing else. | |
| reachable | Graph reachability: one node reaches another along references between them. | reaches |
| keyword scope | The conjuncts a keyword's meaning depends on (for example, `additionalProperties` depends on adjacent `properties`). | |
| branch, variant | A `oneOf` or `anyOf` element in the source schema, and the corresponding `Union` variant in the IR. | |
| usage site | A property, parameter, or header that holds a `TypeRef` and per-use metadata; of a vendor extension, any node that keeps its key, an operation among them. | carrier, use site |
| declaration | One place a schema or property is written. A property declared in several `allOf` entries has multiple declarations reconciled by a fold. | |
| redundant | Repeats a constraint another conjunct already declares (such as a `type` repeating its `$ref` target's kind). | restates |
| overlay action | An OpenAPI Overlay action, which updates, copies or removes nodes in the document ([`overlays`](#overlays)). | |

Retired in the senses given, so written in no rule: *stand*, in every sense (use a literal verb),
*voice*, *claim* and *ledger* (for pending unmodeled entries), *elect* / *beat* / *winner* / *loser*
/ *keeper* (use *prevailing* / *superseded*), *meet* and *join* (for an *intersection*), *silent* and
*inert* (use *no-op*), *verdict* outside harness results (use *match result*), *reach* for scope
(use *keyword scope*), *planted* (use *mutant* / *synthetic* / *fixture*), *witness* (use *coverage
manifest* / *fixture*), and *redden* / *bite* (use *failing*). Existing diagnostic codes, stable
rule keys and code names retain their identifiers.

## 1. Reading a document

### `openapi-versions`

A document declaring `openapi: 3.0.x`, `3.1.x` or `3.2.x` is read as the minor its first two parts
name, and every rule below that differs by minor follows that one. So is a document a reference
reaches beside the source: its schemas are read in that minor's dialect, where neither its
`jsonSchemaDialect` nor a schema's `$schema` names another ([`dialect-keywords`](#dialect-keywords)),
its Encoding Objects take that minor's defaults, its objects are held to that minor's table, and its
`Document.Sources` entry names that minor. One declaring no version, such as a bare schema file, or
a version the compiler does not read, such as `3.3.0` or a Swagger 2.0 file, is read at the source's
minor, and the compile proceeds. A source declaring a version that is not three runs of digits,
major, minor and patch, such as `3.0` or `3.1.0-rc1`, is reported as an `openapi/validation` error,
of the class `invalid-format` ([`validation`](#validation)), and still lowers under the
minor it names; a document a reference reaches is read at the minor such a version names too, with
no finding, since only what a reference reaches is judged. Any other version is not this compiler's.
The engine refuses a document declaring one before any compiler runs, as it refuses a Swagger 2.0
document ([`swagger-lift`](#swagger-lift)), and the compiler, handed one directly, refuses it with
an `openapi/unsupported-version` error and compiles to no Document.

- Codes: `openapi/unsupported-version`, `openapi/validation`
- Tests: `openapi.TestCompile_UnsupportedVersion`,
  `load.TestSupportedMinor_AcceptsOnlyTheThreeMinors`,
  `e2e.TestDocumentMinor_EachDocumentIsReadAtTheMinorItDeclares`,
  `e2e.TestDocumentMinor_AnObjectIsHeldToItsDocumentsTable`,
  `e2e.TestDocumentMinor_ANullIsReadInTheDialectOfItsDocument`,
  `e2e.TestDocumentMinor_AdmissionReadsEachSchemaInItsDialect`,
  `e2e.TestDocumentMinor_DocumentsOfTwoMinorsAreEachReadAtTheirOwn`,
  `e2e.TestDocumentMinor_AnEncodingDefaultsAtItsDocumentsMinor`,
  `specrules.TestCheck_TheOpenAPIFieldIsAVersionNumber`,
  `detect.TestRecognize_AVersionThatIsNotServedIsStillADeclaration`

### `yaml-decoding`

A source is one YAML document, a JSON one included. A source that declares an `openapi` or `swagger`
version and does not parse is reported, when the engine asks the compiler whether the source is its,
as an `openapi/parse-error` error, and nothing compiles. Every input is read as a stream: the
source, an [overlay](#overlays) and a document a reference reads. Each takes the first of its
documents that holds content; the documents after it that hold content reach the IR in no form,
reported once as an `openapi/stream-documents-dropped` error in that input's own
`Document.Sources` entry at the first of them. The source still lowers, and a reference into an
external document's first document is read, but an overlay is refused, as one that does not parse
is ([`overlays`](#overlays)): nothing is applied and the source compiles to no Document. A
document holding nothing, a bare separator or an explicit null, is not counted. A read counts 1,024
documents past the one it takes and then reads one more, so a stream that continues past them is
reported, with the count as a floor, whether or not the documents it counted hold content.
Detection reads the version off the root mapping as the parser does, through aliases, `<<` merges
and a repeated key's last value, so the compile reads the version the source is routed by. A root
that merges deeper than that reading expands is declined as an `openapi/budget-exceeded` error,
whatever its format, since a version past the bound may outrank one found above it, unless the
root's own keys decide the version: it writes `openapi` with a version, or writes both keys. A
`swagger` it writes alone decides nothing, as an `openapi` past the bound would outrank it. A merge
cycle hides no key, and is the compile's to refuse. A mapping tagged anything but `!!map`, which
OpenAPI's limit on YAML tags forbids, refuses the source before the parser reads it, as an
`openapi/tagged-mapping` error at the tagged mapping with the least pointer, and it compiles to no
Document. A tagged scalar is not refused here; what it lowers to is [`values`](#values)'.

A source, a document a reference reads or an [overlay](#overlays) that is one JSON text is read as
JSON, into the tree the YAML parser builds for the same text
([`json-as-yaml`](../parser-library.md#json-as-yaml)), because that parser refuses or misreads some
JSON that RFC 8259 allows. It refuses a character outside the Basic Multilingual Plane written as a
surrogate pair of `\u` escapes, a `\/` escape, a key whose `:` lies more than 1,024 characters
past the key's start (a key of more than 1,022 characters written `"key":`), a raw DEL, U+FFFE,
U+FFFF or a C1 control other than U+0085 in a string, and a tab before the root value or on a line
after the one it ends on, and it reads a raw U+0085 as a space. Each compiles as the same text
written with the characters themselves, at the positions the text writes: a line ends at LF, CR or
CR LF alone, as JSON tools and editors end one, so a raw U+0085, U+2028 or U+2029 in a string ends
none, where the parser ends a line at each, and a column counts characters. An escape that names
half of a surrogate pair, one not paired with the other half it needs, names no character: it
refuses the source as an `openapi/parse-error` error, the document a reference names as an
`openapi/unresolved-ref` error, and an overlay as an `openapi/invalid-overlay` error, each with a
message that names the escape as written and the line and column it begins at. Text that is not one
JSON text, YAML or JSON followed by anything else, is read as YAML, as before, its errors included.

Every YAML text is read as YAML 1.2, as YAML 1.2 asks of a processor whatever a `%YAML` directive
declares ([`yaml11-lexing`](../parser-library.md#yaml11-lexing)): a `\/` escape is a slash in a
double-quoted scalar and the two characters it writes anywhere else, as a pair of `\u` escapes
naming the two halves of a surrogate pair is the one character it names there, as JSON spells one,
and the twelve characters as written anywhere else, while a half alone is refused as in JSON text
above; a raw U+0085, U+2028 or U+2029 is a character and ends no line, and a `%YAML 1.2`
directive is read. A document declaring a later
minor is read as 1.2 with an `openapi/yaml-version-mismatch` warning at the directive, by position
alone, and one declaring another major is refused as the parser refuses it. A document declaring
1.1 draws the same warning at each plain scalar YAML 1.1's types read as another JSON value than
1.2's core schema, `0644`, `yes` or `1:30`, and at each scalar tagged `!!int` the two read as two
integers, `!!int 0644`, a scalar past 128 characters compared and worded by
kind alone and its text not quoted, and at each line-break character written raw in its text or in
a comment; an escaped `\N`, which YAML 1.1 reads alike, draws none, and a document declaring
nothing or 1.2 draws none. A UTF-16 or UTF-32 text opening with its byte order mark, JSON or YAML,
is read as the UTF-8 it encodes, so all three read alike. A plain scalar is resolved by YAML 1.2's core schema in
every document: `0644` is the integer 644, `0o17` is 15, and `0b11`, `0X1F`, `1_000` and `+0x1F`
are strings; its text is what the source wrote. An `0o` or `0x` integer past 64 bits is the
exception: the parser tags it a string, and the compiler reads it as one, which a bound such as
`maximum` refuses and a count such as `maxLength` keeps verbatim under `Unmodeled`. A mapping key
keeps the parser's tag, a date's
aside, which is a string as a value's is, and a `<<` key still merges. A core integer the parser
tags a float, `089` or one past 64 bits, keeps that tag, since the parser's model refuses to decode
an `!!int` it cannot hold: its integrality is read from its text, by `value.NumericLiteral` and the
rule table alike, and no reader may take it from the tag.

A date such as `2021-01-01`, and a `<<` anywhere but as a mapping's key, written with no tag or
under YAML's non-specific `!`, are the strings they spell, in the source and in each document read
beside it. YAML 1.2, which OpenAPI recommends, has no timestamp or merge type: its core schema reads
both as strings, `!` makes any scalar one, and `!!str` is the one tag of the JSON schema ruleset, to
which OpenAPI limits YAML's tags, that holds them. The parser tags the first a timestamp and the
second a merge, from neither of which its model decodes a string
([`undecoded-scalar`](../parser-library.md#undecoded-scalar)), so the compiler tags each a string
before the model is built: a field so written holds its text, and a `$ref` so written is followed
like any other. A `<<` key still merges ([`merge-keys`](../parser-library.md#merge-keys)), and a
scalar under any other tag keeps it.

- Cases: `yaml-timestamp-scalars`, `numeric-precision`
- Codes: `openapi/parse-error`, `openapi/stream-documents-dropped`, `openapi/tagged-mapping`,
  `openapi/budget-exceeded`, `openapi/unresolved-ref`, `openapi/invalid-overlay`,
  `openapi/yaml-version-mismatch`
- Tests: `detect.TestRecognize_ABrokenDocumentIsReportedAtAnySize`,
  `openapi.TestDetect_ReadsTheVersionTheCompileReads`,
  `detect.TestRecognize_AReadCutShortIsReported`,
  `detect.TestSniff_ReadsAMergeChainAsFarAsTheViewExpandsIt`,
  `detect.TestRecognize_AMergeCycleHidesNoKey`,
  `load.TestLoad_AStreamLowersItsFirstDocumentAndReportsTheRest`,
  `load.TestLoad_ATaggedMappingIsRefusedBeforeParsing`,
  `e2e.TestCompile_APlainDateCompilesAsItsQuotedTwin`,
  `e2e.TestCompile_APlainMergeValueCompilesAsItsQuotedTwin`,
  `e2e.TestCompile_APlainDateInAnExternalDocumentCompilesAsItsTwin`,
  `e2e.TestCompile_APlainDateAnOverlayWritesCompilesAsItsTwin`,
  `e2e.TestCompile_ADateTaggedOutrightKeepsItsTag`,
  `load.TestExternal_DocumentPreparesTheFile`,
  `sourceparse.TestReadJSON_BuildsTheTreeYAMLBuilds`, `sourceparse.TestReadJSON_ReadsWhatYAMLRefusesOrMisreads`,
  `sourceparse.TestReadJSON_ReportsALoneSurrogateWhereItIsWritten`,
  `sourceparse.TestReadJSON_DeclinesWhatIsNotOneJSONText`,
  `sourceparse.TestReadJSON_ReadsNestingAtTheDecoderBound`, `sourceparse.TestReadJSON_StopsOnceTheContextIsDone`,
  `sourceparse.TestReadJSON_ReportsExactlyTheSurrogateEscapesAsHalves`,
  `sourceparse.TestReadJSON_ReadsAFaultAfterAnEscapeAsTheFaultAlone`,
  `sourceparse.TestReadJSON_KeepsTheDecodersReasonWhenItDeclines`,
  `sourceparse.TestRead_AJSONTextReadsAlikeInEveryEncoding`,
  `sourceparse.TestRead_ATailIsWhatTheStreamHoldsPastItsFirstDocument`,
  `sourceparse.TestRead_AnEscapedSlashReadsAsASlashOnlyWhereTheStyleSaysSo`,
  `sourceparse.TestRead_ALineBreakYAML11EndsALineAtIsACharacter`,
  `sourceparse.TestRead_ADirectiveIsTheOneGoverningTheDocumentTaken`,
  `sourceparse.TestRead_AYAML11DocumentRecordsWhatItReadsOtherwise`,
  `sourceparse.TestRead_AYAML11DocumentRecordsAnIntegerTaggedOutrightThatReadsApart`,
  `sourceparse.TestRead_ACoreScalarIsRetaggedAndNeverRewritten`,
  `e2e.TestCompile_AnOverlayStreamWithASecondDocumentIsRefused`,
  `e2e.TestCompile_AnExternalDocumentStreamIsReportedInItsOwnEntry`,
  `e2e.TestCompile_AStreamPastTheBoundIsAlwaysReported`,
  `e2e.TestCompile_AnEscapedSlashReadsAsASlash`, `e2e.TestCompile_ALineBreakInACommentEndsNoLine`,
  `e2e.TestCompile_ALaterYAMLMinorIsReadAsYAML12WithAWarning`,
  `e2e.TestCompile_ADocumentDeclaringYAML11IsWarnedAtWhatItReadsOtherwise`,
  `e2e.TestCompile_ABaseTenIntegerIsReadInBaseTen`,
  `e2e.TestCompile_NoScalarTextOrKeyIsRewrittenByTheCoreSchema`,
  `load.TestDecode_ReadsAJSONSourceAsJSON`, `load.TestDecode_ReturnsALoneSurrogateAsItIs`,
  `load.TestDecode_AJSONTextBesideAStreamIsReadAsYAML`, `load.TestParseTree_ReadsJSONAsJSON`,
  `load.TestReadJSON_ADoneContextEndsTheReadWithoutAYAMLParse`,
  `load.TestReadJSON_AContextDoneByTheEndOfTheReadIsCtxsError`,
  `load.TestLoad_AJSONDocumentBehindARespelledURLIsReadAsJSON`,
  `detect.TestRecognize_AJSONSourceWritingASurrogatePairIsRecognized`,
  `detect.TestRecognize_ALoneSurrogateIsReportedWhereItIsWritten`,
  `e2e.TestCompile_AnEscapedJSONSourceCompilesAsItsLiteralTwin`,
  `e2e.TestCompile_AJSONSourceWithATabBeforeTheRootCompilesAsItsTwin`,
  `e2e.TestCompile_AJSONSourceWithAKeyPastTheYAMLLimitCompiles`,
  `e2e.TestCompile_AJSONExternalDocumentCompilesAsItsLiteralTwin`,
  `e2e.TestCompile_ALoneSurrogateIsRefusedWhereItIsWritten`,
  `e2e.TestCompile_APositionAfterAnEscapeCountsItAsWritten`,
  `e2e.TestCompile_ASurrogatePairOfEscapesInYAMLIsTheCharacterItNames`,
  `e2e.TestCompile_ALoneHalfOfASurrogatePairIsStillRefused`,
  `e2e.TestCompile_ASurrogatePairInAKeyAndBesideOtherRespellingsReadsEachAsItsOwn`,
  `sourceparse.TestRead_ASurrogatePairIsTheCharacterOnlyInADoubleQuotedScalar`,
  `sourceparse.TestRead_ASurrogatePairAfterAnEvenRunOfBackslashesIsNotOne`,
  `sourceparse.TestRead_AnUnpairedHalfIsRefusedAsItIsToday`, `sourceparse.TestRead_ASurrogatePairInAKeyIsTheCharacter`
- Status: partly built: both order oracles in `internal/harness` parse a source as YAML to permute
  it as YAML 1.1 lexes it, and decline one only the compiler's reader reads as not YAML: a JSON
  text writing a surrogate pair, and a YAML text writing an escaped slash, a pair of surrogate
  escapes or a `%YAML 1.2` directive (#1768). A plain `0o` or `0x` integer past 64 bits reads as
  the string the parser tags it, which a bound such as `maximum` refuses and a count such as
  `maxLength` keeps verbatim (#1975). A text writing every one of the 64 characters from
  U+E000 that the reader uses in place of what it reads as YAML 1.2, and a UTF-16 or UTF-32 text
  encoding no text, are read as the parser reads them.

### `source-budgets`

`Options.Limits` bounds how large a source the compiler lowers, and how much its lowering copies,
each budget taking its default when unset and none when negative. A source past `MaxSourceBytes` is
refused before it is parsed, as one past the budget rather than one of a size: `MaxSourceBytes` is
the compiler's `SourceLimit`, so a caller may hand detection only its first bytes, one past the
budget. A document holding more than `MaxSourceNodes` nodes is refused as it is read: a JSON text
at the first node past the budget, which bounds what reading it costs, a YAML text once it is
parsed; the source, the overlay and each document a reference reads alike, so an overlay that would
shrink a source past the budget does not lift it. What an overlay adds is bound by `overlay.Apply`,
which checks each action against the same budget before it builds anything, so the tree it leaves
is within the budget too. A
source whose aliases add more than `MaxAliasSurplus` nodes to it is refused before its model is
built. Each is an `openapi/budget-exceeded` error, compiling to no
Document. Past `MaxExternalDocuments`, a document an external reference names is not read, each
reference into it is unresolved ([`references`](#references)), and the compile reports
`openapi/budget-exceeded` once. The rule table ([`validation`](#validation)) reads no more objects
than the node and alias budgets admit together, without bound where either has none, and nests no
deeper than the scan's depth bound, so it stops on no document they admit; a check it does stop is
an `openapi/budget-exceeded` error at the object it stopped on. Four bounds hold whatever the caller
sets, since past them no answer the pre-parse scan gives is whole, or what the compile spends is
out of proportion to the document: a document nested past the scan's depth bound, its aliases
expanded, is refused as an `openapi/source-too-deep` error at the least pointer where its nesting
passes the bound; one with more nodes than the scan indexes, as an `openapi/source-too-large`
error; one whose aliases expand it past a fixed multiple of its own size, with a floor for a small
document, as an `openapi/alias-amplification` error at the least pointer of the smallest structures
past the ratio; and one whose nesting and aliases the scan admits, but whose nodes' JSON pointers,
its aliases expanded, each counted as the keys and indexes it holds are written, a `/` or `~` in a
key once where the pointer's escape spells two bytes, total past a fixed multiple of the bytes it
writes, with a floor for a small
document, as an `openapi/pointer-amplification` error at the document, since the compile spells a
pointer for each node it reads and the IR's IDs embed them. An overlay is held to the same refusals
before it is applied, and so is a document an external reference names, which fails the reference
instead; each is read no further than the byte budget. The member budget of an enum is
[`enum-const`](#enum-const)'s.

`MaxReferenceExpansion` bounds what the lowering copies through `$ref`s, the product of references
and size the budgets above leave free. A declaration a `$ref` names, a schema aside, lowers again at
each `$ref` naming it, so each such `$ref` is charged what the declarations its chain names weigh:
the one it ends at, and each component alias it passes through, whose fields beside its own `$ref`
lower at every use too ([`reference-object-siblings`](#reference-object-siblings),
[`path-item-ref-fields`](#path-item-ref-fields)), and the use itself. An alias, and the mapping
that writes the use's `$ref`, each weigh one node for the mapping and what it writes beside its
`$ref`, weighed as a declaration is: the `$ref` is read, not copied, so a bare use and each bare
alias of its chain weigh one node, and a `$ref` merged in through `<<` is weighed as written. A
declaration weighs a node for each YAML node, a
YAML alias as a copy of what it names, and a byte for each byte of scalar text, but a schema it
holds weighs one node whatever the schema holds: it lowers once, to the type every copy refers to. A
schema is weighed whole beneath a merge key, which the grammar reads as raw YAML, beneath an
Encoding Object that another nests, which a copy keeps verbatim
([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)), and wherever the
grammar cannot place the `$ref`'s position or reads no object a `$ref` names there. Every `$ref` is
charged, the first to a declaration and one nested in another's among them, since each lowers a
copy, a link's among them, since each response naming one lowers its own. A schema's `$ref` names
one registry entry ([`schema-registry`](#schema-registry)), so it is not charged. A path item's
operations copy what the item declares itself. Its fixed methods bound those copies, and OpenAPI
3.2's `additionalOperations` does not, so each operation that field declares is charged too, the
first among them, which charges an item the same in any order of its entries: an inline parameter of
the item that it takes, weighed in the document writing it as a `$ref`'s declaration is, the entries
it keeps of the item, a byte for each byte of their keywords and raw values and one between, the
item's summary and description its `PathDocs` holds ([`path-item-docs`](#path-item-docs)), a byte
for each byte of their keywords and text and one between, and the IDs of the item's servers where it
names none of its own ([`path-item-servers`](#path-item-servers)). Past the budget no `$ref` lowers,
nor such an operation, and the compile is refused as one `openapi/budget-exceeded` error at the
source and no position in it, compiling to no Document, beside what the load phase found and nothing
the lowering did: which copy crossed the budget, and so what lowered before it, follows the walk's
order. With no Document to list the documents `$ref`s read, what the load phase found in one of them
is left out too.

- Codes: `openapi/budget-exceeded`, `openapi/source-too-deep`, `openapi/source-too-large`,
  `openapi/alias-amplification`, `openapi/pointer-amplification`

The scalar text a document's aliases add to it, its text with every alias substituted less the text
it writes, is held to the byte budget: a document whose aliases add past it is refused,
`openapi/budget-exceeded` at the document, `YAML aliases add <n> bytes of scalar text to the
document, past the <budget>-byte budget`, the source, an overlay document, the tree an overlay
patches and each document a reference reads alike. The node budgets weigh no text, so a few
aliases of a long scalar could otherwise expand into gigabytes within every one. A document with
no alias adds nothing, however its escapes decode.

What a `$ref` reaches outside the source's own reading is checked once for each kind it is read as,
whichever reference reaches it first: an object inside a container already checked as that kind is
not read again, and an extension's content, which no container reads as an object, is. So the
work is at most the kinds times the nodes the node budget admits, and no budget of its own is
charged. The keys of each other document are checked once, over each outermost object reached in
it.

A source past the pointer bound, as written or as an overlay patches it, is weighed again before it
is refused, by what a compile names one by one: a value the grammar keeps raw, an example, a
default, a `const`, an enum member, an Example Object's value, an `x-` key or a field its object
leaves out, adds its root alone, and each key a mapping in it writes more than once, where the
check places a finding ([`validation`](#validation)), though not an Encoding Object another nests:
the lowering keeps it verbatim ([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)), but the
binder reads it node by node for the references written in it. A schema's `$vocabulary` and
`dependentRequired`, which no model holds and the check judges entry by entry, are named node by
node, as its `required` is. The total judges no entry, so it names those the check accepts, which
a compile spells no pointer for, beside those it places a finding at: a document past the bound
that holds most of its nodes in such entries is refused though a compile of it is cheap. A
mapping's members are read as the binder reads
them, each a `<<` merge key brings in named at the mapping, and a key written twice at the copy the
binder reads, a mapping's own at its last and a merged source's at its first
([`validation`](#validation)), so a schema merged into a schema's position is named node by
node, and one under a copy the binder passes over is not. A raw value a `$ref`, a `$dynamicRef`, or
a value of a discriminator's `mapping` or its `defaultMapping` lands in, its fragment read as the
binder reads one, percent escapes decoded, is named node by node as the kind that reference
expects, once for each position it lands at that the grammar does not read as that kind, since the
binder walks each from where it lands and an anchor can mount one value at many. A discriminator's
value is read by its text whatever its tag, as the binder reads one, and one spelling the key of a
schema component names that component, which is read where it is declared. A key of a Security
Requirement Object that names no security scheme component is such a reference to a Security
Scheme Object, the key its URI, in a document of a minor that reads one so, from 3.2
([`security-requirements`](#security-requirements)). It is refused only when that total too is past
the bound, or when it cannot be taken: a
reference leaves
the document, names nothing its pointer finds, passes a reference object that writes a `$ref`, where
the binder reads on in the object it names and not beside the `$ref` ([`references`](#references)),
a path item's own fields not told apart, or is read under an `$id`, which moves where it
lands; a fragment is no JSON pointer; a chain of `<<` merge keys runs past the depth the binder
expands; the document may name a dialect, by `jsonSchemaDialect` or a
`$schema` key anywhere, whose keywords hold schemas the minor's grammar keeps raw (draft 7's
`definitions`, `dependencies`, an `items` list and `additionalItems`); a mapping writes a key that
is no scalar, or a `<<` that names no mapping, where the check of the document's keys spells a
pointer for every node to place its findings; or the weighing runs past the node bound. An overlay
document and a document a reference reads keep the first total.

That total is a second reading of what a compile walks, and two generated tests hold it to the
walks: `reftable.TestNamedPointerBytes_TotalsWhatATablesWalksSpell` counts the pointer of every
frame the binder's walks push, and `e2e.TestCompile_SpellsNoPointerTheNamedTotalLeavesOut` what a
whole compile allocates more as a key above a value grows, so a walk spelling a pointer at each node
of a value counted by its root fails one of them. Each holds the documents its grammar writes and no
others: neither reads a document naming a dialect or another document, nor one whose total is not
taken (`reftable.TestNamedPointerBytes_IsIncompleteWhereTheDocumentIsNotClosed`), which the refusals
above leave to the first total. The first counts frames, so a pointer a walk spells without pushing
one is not counted: the binder spells one for a requirement key that is a URI, for a tuple's entry
and for a schema's `discriminator`, each at a frame it pushes or one token below a schema's. The
second holds each minor and counts what is allocated, not what is held at once.
- Tests: `openapi.TestCompile_SourceByteBudgetBindsOnlyPastTheLimit`,
  `openapi.TestCompiler_SourceLimitReadsTheCallersOptions`,
  `openapi.TestDetect_DeclinesASourceHoldingMoreNodesThanTheCallersBudget`,
  `e2e.TestCompile_ASourceIsHeldToTheNodeBudgetAsItIsRead`,
  `e2e.TestCompile_AnOverlayDoesNotLiftTheNodeBudgetOfTheSource`,
  `e2e.TestCompile_AnOverlayIsHeldToTheNodeBudgetAsItIsRead`,
  `e2e.TestCompile_AnExternalDocumentIsHeldToTheNodeBudgetAsItIsRead`,
  `sourceparse.TestRead_AJSONTextPastTheNodeBudgetStopsWhereItCrosses`,
  `sourceparse.TestRead_AYAMLTextPastTheNodeBudgetIsCountedWhole`,
  `load.TestLoad_ANamedOverlayPastTheBudgetIsRefused`,
  `openapi.TestCompile_AnUnboundedAliasBudgetStillRefusesABomb`,
  `load.TestLoad_RefusesANestingPastTheBoundBeforeBuildingTheModel`,
  `load.TestLoad_RefusesLongKeysNestedDeepBeforeBuildingTheModel`,
  `load.TestLoad_ReportsAShapeOnceItsNestingRefuses`,
  `load.TestLoad_ADocumentTooLargeToIndexIsRefused`,
  `openapi.TestCompile_TheDocumentBudgetIsTheCallersToSet`,
  `load.TestJudgeSource_ReadsEveryObjectTheCompilerAdmits`, `specrules.TestCheck_WorkIsBounded`,
  `openapi.TestCompile_ReferenceExpansionBindsOnlyPastTheLimit`,
  `openapi.TestCompile_EveryCopiedDeclarationIsCharged`,
  `openapi.TestCompile_AReferenceIntoAnotherDeclarationIsChargedInFull`,
  `openapi.TestCompile_AReferenceExpansionRefusalIsTheSameInEitherOrder`,
  `openapi.TestCompile_AReferenceExpansionRefusalKeepsWhatItsTableCanPlace`,
  `openapi.TestCompile_ASchemaIsChargedAsOneNode`,
  `openapi.TestCompile_AnAliasIsChargedBesideItsEnd`, `servicectx.TestExpansion_ChargesEveryCopy`,
  `servicectx.TestExpansion_AHopWeighsWhatItWritesBesideItsRef`,
  `servicectx.TestDeclared_ChargesEachAliasWhatItWritesBesideItsRef`,
  `e2e.TestCompile_ALongRefChainCompiles`,
  `e2e.TestCompile_AChainFarPastTheExpansionBudgetIsRefused`,
  `servicectx.TestReferenceExpansionSize_CostsTheBudgetNotTheDeclaration`,
  `servicectx.TestReferenceExpansionSize_CountsASchemaAsOneNode`,
  `servicectx.TestDeclared_ChargesEachDeclarationOfAChain`,
  `servicectx.TestDeclared_ResolvesNoReferencePastTheExpansionBudget`,
  `openapi.TestCompile_APathItemsAdditionalOperationsAreChargedWhatTheyCopy`,
  `openapi.TestCompile_APathItemsFixedMethodsAreNotCharged`,
  `openapi.TestCompile_AnItemsAdditionalOperationsAreChargedInAnyOrder`,
  `openapi.TestCompile_AnItemsParameterIsWeighedInItsOwnDocument`,
  `operation.TestLowerService_NoAdditionalOperationLowersPastTheBudget`,
  `e2e.TestCompile_ScalarTextAliasesAddIsHeldToTheByteBudget`,
  `e2e.TestCompile_ScalarTextAliasesAddIsHeldToTheBudgetAtItsEdge`,
  `e2e.TestCompile_AnOverlayDocumentIsHeldToTheAliasTextBudget`,
  `e2e.TestCompile_AnExternalDocumentIsHeldToTheAliasTextBudget`,
  `e2e.TestCompile_AnObjectReachedInsideAContainerAndAsTheContainerIsCheckedOnce`,
  `load.TestResolve_AReachedObjectIsChargedToNoBudget`,
  `specrules.TestCheck_ANodeSeenIsSkippedWhenItIsReadAgain`,
  `specrules.TestCheck_SkipLeavesUnreadAMappingItAnswersTrueFor`,
  `e2e.TestCompile_ARawValueNestingLongKeysIsNotRefusedAsPointerAmplification`,
  `e2e.TestCompile_ARawValueAReferenceLandsInIsNamedNodeByNode`,
  `e2e.TestCompile_APropertyNamedExampleHoldsASchemaAndIsNamedNodeByNode`,
  `reftable.TestNamedPointerBytes_TheTotalDoesNotDependOnWhichMountIsWrittenFirst`,
  `reftable.TestNamedPointerBytes_AFieldNoModelHoldsIsNamedNodeByNode`,
  `reftable.TestNamedPointerBytes_AMemberAMergeKeyBringsInIsNamedAtTheMapping`,
  `reftable.TestNamedPointerBytes_AReferenceIntoARawValueNamesItNodeByNode`,
  `reftable.TestNamedPointerBytes_IsIncompleteWhereTheDocumentIsNotClosed`,
  `reftable.TestNamedPointerBytes_AFragmentLandsWhereItsDecodingNames`,
  `reftable.TestNamedPointerBytes_ALandingNamedInPlaceIsCountedOnce`,
  `reftable.TestNamedPointerBytes_ALandingIsNamedAtEachPositionItIsReachedAt`,
  `reftable.TestNamedPointerBytes_AKeyWrittenTwiceIsNamedAtTheCopyAMergeReads`,
  `reftable.TestNamedPointerBytes_ADynamicRefLandsAsARefDoes`,
  `reftable.TestNamedPointerBytes_ADiscriminatorValueLandsAsTheBinderReadsIt`,
  `reftable.TestNamedPointerBytes_ARequirementKeyLandsAsTheBinderReadsIt`,
  `reftable.TestNamedPointerBytes_ALandingIsNamedAsTheKindItsReferenceExpects`,
  `reftable.TestNamedPointerBytes_TotalsEachPositionATableReads`,
  `reftable.TestNamedPointerBytes_TotalsWhatATablesWalksSpell`,
  `reftable.TestNamedPointerBytes_AKeyARawValueWritesTwiceIsNamed`,
  `reftable.TestNamedPointerBytes_AKeywordJudgedByEntryIsNamedNodeByNode`,
  `load.TestNamedWithin_ADocumentBreakingTheFormatRulesIsNotWithin`,
  `e2e.TestCompile_SpellsNoPointerTheNamedTotalLeavesOut`,
  `e2e.TestCompile_ARawValueARequirementKeyNamesIsNamedNodeByNode`,
  `e2e.TestCompile_ARawValueAReferenceLandsInIsWeighedHoweverItIsSpelled`

### `overlays`

An OpenAPI Overlay document handed in as `Options.Overlay` is applied to the source's parsed tree
before its model is built. Its bytes are the caller's, or, when it hands none, read in the compile
from the local file `Overlay.Path` names, through the caller's reader and unconfined, since the
caller named it and not the spec. One the reader cannot read is a Go error, as an unreadable spec
is, and so are an overlay naming no file and one naming an http(s) URL, since no setting takes a
compile onto the network. Once applied, the pre-parse refusals and the node budgets hold the patched
tree as they hold the source, and validation and every lowering read it. A refusal at a node the
overlay grafted names the overlay, and so does a refusal of the whole patched tree, such as its
pointers' bytes, since the source passed the same refusals alone; its message says it reads the tree
the overlay leaves, which the overlay's own refusal does not. An overlay that is one JSON text is
read as JSON, as a source is ([`yaml-decoding`](#yaml-decoding)), so the characters and escapes the
YAML parser refuses compile as the characters they name.

An overlay declaring Overlay 1.0, 1.1 or 1.2, at any patch, which the specification asks tooling
not to tell apart, is applied by that version's rules, 1.2 by 1.1's, which it restates. The overlay
document is read by the fields its version's objects define, each in the form the specification
gives it and read as the compiler reads a scalar, with `x-` fields taken as extensions: a field of
another form, a required one missing, and a field the version's object does not define, such as a
misspelled `update` or a `copy` at 1.0, are each an `openapi/invalid-overlay` error at the field,
and nothing is applied, since an overlay exists to change the output and one applying as nothing
would ship the SDK it was written to fix. So are any other version and an overlay that does not
parse, including one writing half of a surrogate pair, and at 1.2 an `extends` or `$self` holding a
fragment; one that is no URI reference is refused at any version. An Overlay 1.2 action writing
`$ref` is a reference to a reusable action of `components.actions`, named by a JSON pointer in the
document's own fragment, its key escaped as RFC 6901 escapes a token: it applies as the action the
reusable one's `fields` write, at the reference's own `target`, a `description` of either having no
effect, as an action's has none, and a reference naming no entry, or writing `update`, `remove` or `copy`, is refused, as
are `fields` writing a `target`. A reusable action nothing references has no effect. The overlay's
`$self` is recorded as its `SelfURI` in `Document.Sources`; nothing the compiler applies reads it,
and `extends` is checked as a URI reference and compared with nothing.

Every `target` and `copy` is read as an RFC 9535 JSONPath query by the compiler's own evaluator, over
the JSON value the source means: a YAML alias reads as the value it names, a member a `<<`
merge key brings in as a member of the mapping merging it, and a scalar as the compiler reads one,
so a plain date is the string it spells, `0x10` the number 16, and two objects are equal whatever
the order of their members. A selector RFC 9535 does not read is an `openapi/invalid-overlay` error
naming the offset where it stops being a query and why, found before any action applies; one using
`~` says so, and one naming a member after a dot by a name RFC 9535's shorthand does not admit,
which holds only letters, digits, underscores and characters past ASCII and starts with no digit,
says what to write, `['x-internal']` for `.x-internal`. `match` and `search` read I-Regexp (RFC
9485) and run on Go's regexp engine, whose time is linear in its input times its program; a pattern
past 4,096 bytes or 16,384 instructions, or that is no I-Regexp, matches nothing, as RFC 9535
section 2.4.6 has it. RFC 9485's grammar admits `^` and `$` as ordinary characters (section 3,
`NormalChar = ( %x00-27 / ... / %x5E-7A ; '^'-'z' / ... )`), and its section 4 has an
implementation "yield Boolean results as specified in [XSD-2]"; its mapping to RE2, Go's dialect,
leaves both as written (section 5.4), where RE2 reads them as anchors, and of that mapping section 5
says "The material in this section is not normative". The compiler follows the mapping, as the
JSONPath compliance suite it is held to does: its cases `functions, match, explicit caret` and
`functions, match, explicit dollar` pass only so. So `^` and `$` anchor, `[\^]` and `[$]` write
the characters, and `\$` is no I-Regexp escape. A pattern written as a literal that matches no
string, one with `$` before a character it must match, or `^` after one, in each top-level branch,
or one that is no I-Regexp, is an `openapi/overlay-action` warning naming why. Any other literal
pattern writing `^` or `$` outside a class, in a group or not, is an
`openapi/overlay-anchored-pattern` info at the action saying each is read as an anchor and naming
the class that writes the character, so `search(@, '$')`, which selects every string, says so.
The selectors of one
application spend one budget of `overlay.MaxSteps` steps: a step for each node a selector visits,
compares or returns, each member a mapping's merges expand to and each element two compared arrays
pair; a step per 8 bytes of a scalar read, once an evaluation, and per 64 bytes two scalars compare;
a match or search its input's length and one more, times its program's weight; and a step for each
node on a target's path the action locates and each member of a mapping it indexes to find one. An
action whose selectors pass the budget, or whose evaluation holds more than `jsonpath.MaxResults`
nodes in its nodelists at once, is an `openapi/budget-exceeded` error and nothing more applies. A
step is a count, not a time: the costliest take some hundreds of nanoseconds, so the budget admits
tens of seconds of selection over a hostile overlay, which only the caller's context cuts shorter.

The actions apply in order, each to the tree the ones before it left. An action takes the first of
`remove`, `update` and `copy` it sets, and a field the specification gives no effect beside a
remove, or an action setting none, is an `openapi/overlay-action` warning. An action setting both
`update` and `copy`, each of which the specification gives no effect beside the other, is refused as
an `openapi/overlay-failed` error naming both. A remove deletes each node its target selects from
the object or array holding it, with every earlier copy of a key the object writes twice, which
would otherwise take its place, at Overlay 1.0 a primitive too, since 1.0 has no other spelling for
removing a primitive member. A YAML alias elsewhere naming a node it removed, or one an action
copied in its place, keeps the value it named, as a copy the source wrote; a copy that would grow
the tree past `MaxSourceNodes` refuses the overlay as an `openapi/budget-exceeded` error, and one
past the attribution walk's node budget as an `openapi/overlay-failed` error. An update writes its
value into each node its target selects, and a copy writes the one node its `copy` selects, as that
node was when the action began:

1. into an object, an object is merged member by member: a member the object lacks is added, a
   primitive replaces a primitive, an array is concatenated with an array, an object is merged into
   an object, and any other pair of values is refused;
2. into an array, an array is concatenated with it, and anything else is appended to it as one
   element. Overlay 1.0's text says an update to an array is "an entry to append", which the
   compiler reads as 1.1 does. The two readings give an author different values only where the
   array's elements are themselves arrays, as in an `examples` list: `[[1, 2]]` updated with
   `[3, 4]` becomes `[[1, 2], 3, 4]`, where the literal 1.0 reading gives `[[1, 2], [3, 4]]`, which
   an update of `[[3, 4]]` writes. An array whose elements are not arrays takes no array as one
   element, so 1.0 gives the update no other meaning there;
3. a primitive replaces a primitive, which only an Overlay 1.1 target selects. An Overlay 1.0
   update selecting one is refused naming both of its spellings: an update of the object holding it,
   or the overlay declaring 1.1.

Any other write is refused, and so are an Overlay 1.1 or 1.2 update or copy whose targets are not
all of one kind, as the specification requires, a copy whose `copy` selects more than one node, and a
remove of the document's root. Each is an `openapi/overlay-failed` error naming the action, at it in
the overlay, and the source compiles to no Document. A target is a position of the value, its
normalized path: one selected twice is written once, and what is written holds no alias, a copy
being taken of what each alias names. A primitive an action writes over one the source declares at
the same place, rather than adding a value the source lacks, is an `openapi/overlay-replaced-value`
info naming both values, at the replacing value in the overlay; info, since overriding is a
legitimate use, and `--fail-on` is a threshold over every code, so a run failing on this one alone
takes a triage rule overriding the code's severity. A write over what an earlier action wrote is not
reported, nor is one into a copy of a shared value lying at an alias's or a merge's position, nor an
array an action appends to, which keeps what the source declares in it. An action that changes
nothing is an `openapi/overlay-action` warning. An action whose target, or whose `copy`, selects
nothing changes nothing, as the specification has it. Application is strict unless `Overlay.Lax` is
set, and under strict such an action refuses the overlay as a likely typo, an
`openapi/overlay-failed` error at each, once every action has applied; under lax it is an
`openapi/overlay-action` warning, and the rest of the overlay applies.

An action writes the positions it selects and no other. Every target is selected before anything
is written, and each is then made the action's own along its path from the root: a slot holding a
YAML alias, or a node an alias names, is replaced by a copy of the node's content, its anchors
dropped and the aliases inside it kept, and a mapping a member of which a `<<` merge key brings in,
or that is written or removed from, has its merge keys replaced by a copy of each member they bring
in that it does not write, in the value's order; a merge key reaching what the source refuses, a
merge naming no mapping or a key that is no scalar in a mapping it brings in, stays beside the
copies, so the refusal remains. So an update of an anchored schema leaves each
alias of it, and each mapping merging it, the value the source wrote, and a write through an alias
or a merge writes that position alone; none draws a finding of its own, but one the source draws
inside the node copied is drawn again at the copy, at the same line and column. A copy is the size of the subtree the
source writes, not of the value it means, keeps the source as the writer of what the source
wrote, and is charged to `MaxSourceNodes` before it is built.

Each action is charged the nodes it can build before it runs: one whose charge would carry the tree,
counted afresh, past `MaxSourceNodes` is refused as an `openapi/budget-exceeded` error with nothing
it would build built, so it is refused while the tree is past the budget whatever a later action
removes. An action that builds nothing, such as a remove, is applied however large the tree, since
the budget holds the tree the overlay leaves. The running count only grows, a replaced primitive
charged a node it does not add and a remove crediting nothing, so over a tree at the budget's edge
each action that charges a node counts the tree afresh: such an overlay costs its actions times the
tree's nodes, which no budget counts. The overlay becomes a second entry in
`Document.Sources`, and every position it introduced or rewrote names the source as its
`Provenance.Source` and that entry as its `WrittenBy` ([provenance](../ir/provenance.md)), while a
position it left alone keeps the source's line and column; a finding about the overlay document
itself names the overlay as its `Source`. Where the walk that attributes positions to the overlay
runs out of its node budget, the overlay is applied and no position names it as a writer, as with
no overlay, reported as an `openapi/overlay-origin-incomplete` warning.

- Codes: `openapi/invalid-overlay`, `openapi/overlay-failed`, `openapi/overlay-action`,
  `openapi/overlay-replaced-value`, `openapi/overlay-origin-incomplete`, `openapi/budget-exceeded`,
  `openapi/overlay-anchored-pattern`
- Tests: `overlay.TestApply_RejectsAnOverlayItCannotRead`,
  `overlay.TestRead_AppliesTheVersionsTheCompilerKnowsAtAnyPatch`,
  `overlay.TestRead_RefusesWhatTheSpecificationRequiresAndTheOverlayLacks`,
  `overlay.TestRead_RefusesACopyInAnOverlay10Document`, `overlay.TestRead_WarnsOfAFieldWithNoEffect`,
  `overlay.TestRead_RefusesAnActionSettingBothUpdateAndCopy`,
  `overlay.TestApply_RefusesATreeOfTheWrongShape`,
  `overlay.TestApply_RefusesAFieldTheVersionDoesNotDefine`,
  `overlay.TestApply_ReadsEachVersionOfAnOverlayAsItsOwnRulesDo`,
  `overlay.TestApply_AppliesAReusableActionAtTheReferencesTarget`,
  `overlay.TestApply_ReadsTheKeyAReferenceNamesDecoded`,
  `overlay.TestApply_RefusesWhatAReusableActionAndAReferenceMayNotWrite`,
  `overlay.TestReadSelector_ReadsEveryTargetAsRFC9535`,
  `overlay.TestReadSelector_SelectsWithEachKindOfSelector`,
  `overlay.TestReadSelector_SelectsWhatRFC9535sExamplesSelect`,
  `overlay.TestReadSelector_RefusesWhatRFC9535DoesNotRead`,
  `overlay.TestReadSelector_SelectsWhatTheCompilerOnceRefused`,
  `overlay.TestHintFor_TellsAStringFromTheRest`,
  `overlay.TestApply_SelectsByTheValuesAFilterComparesNotByTheirSpelling`,
  `overlay.TestApply_ReadsAMemberNamedByAnEscapeOrALiteral`,
  `overlay.TestApply_RefusesATargetRFC9535DoesNotReadAndSaysWhere`,
  `jsonpath.TestCompliance`, `jsonpath.TestSelect_WeighsAPatternByItsProgram`,
  `jsonpath.TestParse_NamesThePatternsThatMatchNoString`,
  `overlay.TestReadSelector_WarnsOfAPatternThatMatchesNoString`,
  `jsonpath.TestParse_NamesThePatternsWhoseAnchorsReadAsAnchors`,
  `overlay.TestReadSelector_NotesAPatternWhoseAnchorIsReadAsOne`,
  `jsonpath.TestSelect_ChargesEachElementTwoArraysCompare`,
  `jsonpath.TestSelect_ReadsAScalarOnceAndChargesTheBytesItCompares`,
  `jsonpath.TestSelect_ChargesAPatternsProgramForAnEmptyInput`,
  `jsonpath.TestSelect_HoldsEveryLiveNodelistToOneBound`,
  `overlay.TestApply_LocatesEachMemberOfAWideMappingAtAStep`,
  `overlay.TestApply_LocatesDeepTargetsAtAStepAPrefix`,
  `overlay.TestApply_GivesEveryGeneratedSharedValueTheTreeOfItsExpansion`,
  `overlay.TestApply_RemovesANodeAndItsDescendantsAtAnAnchorAsItsExpansionDoes`,
  `overlay.TestApply_RefusesARemoveWhoseHolderWouldCopyPastTheBudget`,
  `overlay.TestApply_RefusesATargetThatCostsMoreThanTheStepsAnOverlayMaySpend`,
  `overlay.TestApply_SpendsOneBudgetOnEverySelectorOfAnApplication`,
  `overlay.TestApply_SpendsStepsInProportionToTheActions`,
  `overlay.TestGrafter_WritesAnUpdateAsTheSpecificationSays`,
  `overlay.TestGrafter_TellsA10PrimitiveRemoveFromAnUpdate`,
  `overlay.TestRemove_TakesTheTargetsOfEachHolderTogether`,
  `overlay.TestGrafter_AppliesActionsInOrderToWhatTheOnesBeforeLeft`,
  `overlay.TestGrafter_ReportsAValueTheSourceDeclaresReplaced`,
  `overlay.TestGrafter_TakesACopyOfTheSourceAsTheActionBegan`,
  `overlay.TestGrafter_WritesOnePositionOfAnAlias`,
  `overlay.TestApply_WritesOnlyThePositionAnUpdateTargets`,
  `overlay.TestApply_GivesTheSharedValueTheSameTreeAsItsExpansion`,
  `overlay.TestApply_LeavesAnAnchorsOtherUsesAsTheSourceWroteThem`,
  `overlay.TestApply_AWriteToAMergedMemberLeavesNoSecondKey`,
  `overlay.TestApply_WritesAMergedMemberAsTheMappingsOwn`,
  `overlay.TestApply_KeepsAMergeTheSourceRefusesWhereItFlattensOne`,
  `overlay.TestApply_RefusesAWriteIntoWhatItCannotMakeItsOwn`,
  `overlay.TestApply_RemovesAtOnePositionOfASharedNode`,
  `overlay.TestApply_WritesEachPositionOfAWildcardOnce`,
  `overlay.TestApply_ReadsEachActionTheValueTheOneBeforeLeft`,
  `overlay.TestApply_RefusesACopyThatWouldGrowTheTreePastItsBudget`,
  `overlay.TestApply_DrawsNoFindingForTheAliasesTheSourceWrites`,
  `overlay.TestApply_RemovesAnAliasAndWritesTheAnchorWithoutAFinding`,
  `overlay.TestApply_WritesAMergeKeyAnUpdateNamesWithoutAFinding`,
  `overlay.TestRepairAliases_CopiesWhatARemoveLeftAnAliasNaming`,
  `overlay.TestRepairAliases_KeepsTheWriterOfWhatItCopies`,
  `overlay.TestApplyWithin_RefusesARepairPastItsBound`,
  `overlay.TestApplyWithin_RefusesARepairPastTheNodeBudget`,
  `load.TestLoad_ATaggedMappingLeftBehindARemovedAnchorIsRefused`,
  `load.TestLoad_ReadsANamedOverlayThroughTheReader`,
  `load.TestLoad_ANamedOverlayThatCannotBeReadIsAGoError`,
  `e2e.TestCompile_StrictRefusesAnActionThatMatchesNothing`,
  `e2e.TestCompile_LaxWarnsOfAnActionThatMatchesNothing`,
  `overlay.TestApply_WarnsOfAnActionThatChangesNothingWithoutRefusing`,
  `overlay.TestApplyWithin_DegradesToTheSourceAtTheNodeBudget`,
  `overlay.TestAttribute_AllocatesInTheGraftsSizeNotItsPointers`,
  `e2e.TestCompile_OverlayIsRecordedAsASource`, `load.TestLoad_AnOverlayBuildsWithinTheNodeBudget`,
  `overlay.TestSequence_ChargesAnActionToTheBudgetsEdge`,
  `overlay.TestSequence_ChargesAnActionAfterARemoveOnTheTreeItLeft`,
  `load.TestLoad_AnOverlayDoesNotLiftTheNodeBudgetOfTheSource`,
  `load.TestLoad_APointerAmplificationAnOverlayGraftedNamesTheOverlay`,
  `e2e.TestCompile_AJSONOverlayAppliesAsItsLiteralTwin`,
  `e2e.TestCompile_AnOverlayDescribesOneSchemaOfASharedNode`,
  `e2e.TestCompile_AnOverlayLeavesTheSourceAsItFound`,
  `e2e.TestCompile_AnOverlay12AppliesAndNamesItsSelf`,
  `e2e.TestCompile_AnOverlayFieldTheVersionDoesNotDefineRefusesTheCompile`,
  `e2e.TestOverlaySuite_CompliantSets`, `e2e.TestOverlaySuite_ReadsEachDocumentAsItsVersionDoes`,
  `e2e.TestOverlaySuite_TheReusableActionExampleOfOverlay12`
- Status: built. Limits: a target the Overlay test suite's schema accepts and RFC 9535 does not, such
  as a member name holding `-` after a dot, is refused; an `extends` is compared with nothing; a
  pattern Go's engine cannot compile, such as a repetition past 1,000, matches nothing; `^` and `$`
  in a pattern anchor, where RFC 9485's grammar reads them as characters, which an info says;
  nested descendant segments hold path nodes in proportion to their steps, which the nodelist bound
  does not count, so an overlay that deepens a chain by copies and selects down it can hold
  gigabytes (#1960); an overlay over a tree at the node budget's edge counts the tree at each action
  (#1959); a finding inside a shared node an action copies is repeated at each copy (#1970).

### `validation`

The load phase holds the source to a table of the OpenAPI Specification's rules, at the minor it
declares, and the parser's own validation does not run. Each row of the table cites the sentence of
the specification it comes from. It gives every object's fields, the shape, values and syntax of
each, the empty string held to a syntax as any text is, so `''` breaks an email's or an absolute
URI's and not a URI reference's, which fields each minor requires, the rules that bind fields together, and the defaults of
fields left unwritten that a lowering reads ([`multipart-encoding`](#multipart-encoding)); what data
cannot state is written as code beside it, such as a path template against its path parameters, a
server URL against its variables, a tag's parent, where an encoding applies, and whether a 3.0
`nullable` has a `type` beside it to apply to ([`nullable`](#nullable)). Each finding is reported
as `openapi/validation` suffixed with its class (`openapi/validation/required-field`), at
the node it is about, its message naming the object, the field, the minor and the section of the
specification it cites. A finding never refuses the document,
which lowers as written. Two classes report no rule of the table: `unreadable-object`, what the
parser cannot build where a `$ref` lands, in a media type or from the fields beside a path item's
`$ref`, and `walk-failed`, an error the parser's walk returns to the check of repeated parameters and
servers.

A finding is an error where the document's meaning is missing or contradicted: a REQUIRED field
absent, a value of the wrong type, a value outside the set the specification allows, fields that
exclude each other written together, a path template and its path parameters disagreeing, a list or
map holding fewer entries than the specification requires or repeating one it requires to be unique,
as JSON Schema requires of `allOf` and of `required`, or a value a grammar the specification cites
refuses, such as a token or an anchor's name, a headers map's key, which is a header's name, among
them ([`header-style`](#header-style)). Every mapping, values and extensions included, is held
to the Format section's rule that a key is a string, so a key that is no scalar, which the parser
reads as the empty string ([`non-scalar-key`](../parser-library.md#non-scalar-key)), is an error,
reported at the mapping's pointer and the key's own line and column, and its entry is read as left
out by every reader, the model among them, since `""` would be one pointer for every such key,
and so is a `<<` merge key naming neither a mapping nor a list of mappings, from which the parser
merges nothing ([`merge-keys`](../parser-library.md#merge-keys)). It is a warning where the document
breaks a rule of its version and still says what it means: a key outside the pattern the
specification gives, a key a mapping writes twice, a number or a boolean where a string belongs, a
field written where the specification gives it no effect (`no-effect`), or a `null`
written for an optional field, which is read as the field left out, by the rules that bind it to
other fields as well. Every keyword of a Schema Object is such a field, since the schema lowering
reads its `null` as left out too ([`null-keywords`](#null-keywords)), a numeric bound included. A
`null` written
as a schema entry, which is another object's `schema`, a component, or an entry of a map or a list
of schemas, is an error, since that lowering reads it as the empty schema, a value, and a list
counts it among its entries. One written for a field
whose requirement another rule reports is left to that rule.
A security requirement's name is no field to leave out: its `null` lists no scopes, and the name
remains ([`security-requirements`](#security-requirements)).

The source is read as it writes it, an applied overlay's patch included, each object as the kind
its position gives it. Each Schema Object is held to the rows of the dialect it is read in
([`dialect-keywords`](#dialect-keywords)), what it holds and what only that dialect places, such as
a draft's `definitions`, included: a keyword a draft constrains otherwise, such as draft 4's
`required`, which holds an entry, is held to the draft's constraint, and a keyword only the draft
defines to its row, a number where a string belongs being the warning it is anywhere. Those rows are
known once the bindings are read, so a document that may name a dialect, a 3.1 or 3.2 one writing
`jsonSchemaDialect` or the key `$schema` anywhere in its tree, has its Schema Objects judged then,
their findings after its others; any other document is judged whole at once, with its minor's own
rows. An object a `$ref` reaches that the source's own reading did not take as that kind, one under
an `x-` key or in another document, is read as the kind the reference expects and held to the minor
of the document that writes it
([`openapi-versions`](#openapi-versions)). A finding about it is placed at its node, in the entry of
`Document.Sources` for the document that writes that node, a file the source spells two ways being
one document. A key a mapping of such a document writes twice, anywhere in it, values
included, is a warning at the repeat, in its entry, read over the whole document once: the
compiler reads only the last copy, whichever copy a reference names. One a reached object's check
reports at the same place keeps that check's wording. Only this rule is read over the whole of
another document: a key that is no scalar there is reported only where a reference reaches it, so
a shared file's unread content fails no compile. One about a node of a document no entry lists goes to the least `$ref` reaching it,
its message naming where in that document it lies. Each finding is made once: a node an alias or a
merge key mounts at several positions draws one, naming the least position in that document that
read it, by the order below, where that is another place than the one it is placed at. A node aliases share is placed at the least pointer of the
places that mount it, where its anchor is written and where each alias of it is, pointers compared
token by token as the source writes them, an array index by its number and any other token by its
text, so `/A/…` comes before `/A-/…` and `/A/9` before `/A/10`, the order every least pointer in
this document is read by; its line and column
stay where its text is written. A message naming another node, as a repeated entry's names the copy
it repeats, names the pointer a finding on that node is placed at, or, where no pointer places it,
the position that read it. Which place a document writes first decides nothing, and a document
whose aliases lead back into what holds them keeps every written place: it is refused, at the
cycle.

A value the table refuses as the wrong type is read as the field left out by every reader of the
source, wherever the table reads it, the parser's model among them, and so is one of what a `$ref`
reaches outside the source's own reading, raw YAML under an `x-` key or another document, which is
judged before anything is built for it ([`references`](#references)); a construct kept verbatim shows
it as the source wrote it. It is read so once every judgment of the document is in: in a document
that may name a dialect, once its Schema Objects are judged, when the model and the `$ref`s are read
again, so such a document reads a refused value as the same document naming none does. Such a value is one with none of the shapes its field admits, a boolean
written as a string among them, which the model reads as `true` or `false`
([`string-as-boolean`](../parser-library.md#string-as-boolean)), a scalar or a list under a tag
outside YAML 1.2's JSON schema ruleset, which OpenAPI limits tags to and which the table reports
naming the tag, and a value that is no mapping where an object belongs; a `null` is read so
already. A field that takes any value, a default or an example, takes a tagged value as written. A
node an alias, an anchor or a `<<` merge key shares is read so only where every place the table
reads it refuses it: one place that accepts it keeps it as written for all, and a place the table
does not read, such as an `x-` key, or one that takes any value, such as a default, an example, a
`const` or an `enum` member, has no say.

A rule another lowering reports is stated in the table and left to it, so a document draws one
report: [`operation-ids`](#operation-ids), a repeated parameter ([`parameters`](#parameters)), a
security requirement naming no scheme and a scheme naming no mechanism
([`security-requirements`](#security-requirements)), an array schema without `items` in 3.0
([`missing-array-items`](#missing-array-items)), and a request body's empty `content`
([`request-body`](#request-body)). A numeric bound is judged as the schema lowering reads it, the
decimal its text spells, so one no decimal spells is [`constraints`](#constraints)' error rather
than a value of the wrong shape. A construct a later minor added is
[`later-version-construct`](#later-version-construct)'s, and a keyword written where its location
gives it no effect is [`allow-reserved-locations`](#allow-reserved-locations)' and
[`querystring`](#querystring)'s.

- Codes: `openapi/validation`
- Tests: `specrules.TestCheck_RulesGradeByLevel`,
  `specrules.TestCheck_NullIsReadAsAbsentWhereTheFieldIsOptional`,
  `specrules.TestCheck_CountsBoundTheEntries`,
  `specrules.TestCheck_ANullReadAsLeftOutIsNoFieldToARule`,
  `specrules.TestCheck_ShapesFollowTheField`, `specrules.TestCheck_NumbersFollowTheirShape`,
  `specrules.TestCheck_PathTemplatesAnswerToPathParameters`,
  `specrules.TestCheck_AServerURLNamesOnlyItsVariables`,
  `specrules.TestCheck_EncodingsApplyWhereTheSpecificationSays`,
  `specrules.TestCheck_AFindingIsMadeOnceWhereItIsPlaced`,
  `specrules.TestCheck_RulesAnotherPackageOwnsAreNotApplied`,
  `specrules.TestCheck_AnAnchorIsANameJSONSchemaAdmits`,
  `specrules.TestCheck_KeywordsHoldWhatJSONSchemaRequires`,
  `specrules.TestCheckFormat_AKeyIsAString`,
  `specrules.TestCheck_TheEmptyStringIsJudgedByItsFormat`,
  `specrules.TestTable_EveryRowCitesTheSpecification`,
  `load.TestJudgeSource_PlacesEachFindingAtItsNode`,
  `load.TestJudgeSource_RefusesTheAnchorsNoReferenceCanName`,
  `load.TestLoad_WhatAnAliasMountsIsReportedOnce`,
  `load.TestResolve_AnObjectReachedTwiceIsReportedOnce`,
  `load.TestResolve_AFileSpelledTwoWaysPlacesAFindingOnce`,
  `load.TestResolve_AReachedFindingNamesThePositionThatReadIt`,
  `e2e.TestCompile_AFindingInAnExternalDocumentKeepsItsRule`,
  `canary.TestValidationOracle_AgreesWithTheLibrary`,
  `specrules.TestCheck_ASchemaIsHeldToItsDialectsRows`,
  `specrules.TestCheck_AFindingInADraftNamesItsDialect`, `specrules.TestCheck_ARootReadsItsOwnRows`,
  `specrules.TestCheckPending_ReadsWhatACheckHandedBack`,
  `load.TestNamesDialect_ReadsTheKeyAndTheField`,
  `load.TestJudgeSource_DeferringASchemaChangesNoFinding`,
  `e2e.TestOlderDrafts_ASchemaIsHeldToItsDialectsRows`,
  `specrules.TestCheck_JudgedTellsEachValueTheCheckRefusedWhereItIsWritten`,
  `specrules.TestCheck_ATagOutsideTheRulesetIsRefusedWithTheTagSaid`,
  `specrules.TestCheck_JudgedTellsEachValueAFrameSharesAcceptedOrRefused`,
  `yamltree.TestUnread_ReadsAsNullAndWrittenReturnsWhatTheSourceWrote`,
  `e2e.TestCompile_ABooleanWrittenAsAStringIsReadAsTheFieldLeftOut`,
  `e2e.TestCompile_AScalarOrSequenceTaggedOutsideTheRulesetIsReadAsLeftOut`,
  `e2e.TestCompile_ANodeASchemaAndAPropertiesMapReadStaysAsWritten`,
  `e2e.TestCompile_ASharedNodeIsReadAsItsInlineSpellingIs`,
  `specrules.TestCheck_AFieldOfAnyShapeAcceptsNothing`,
  `e2e.TestCompile_AScalarAValueSharesIsReadAsTheRefusingPlaceReadsIt`,
  `e2e.TestCompile_ARefusedValueIsReadAlikeWhetherADocumentMayNameADialect`,
  `e2e.TestCompile_ANodeASchemaAcceptsIsKeptInADocumentThatMayNameADialect`,
  `specrules.TestCheckFormat_PlacesEachKeyAtItsOwnLine`,
  `yamltree.TestKeyOf_AKeyThatIsNoScalarNamesNoKey`,
  `e2e.TestCompile_AKeyThatIsNoScalarIsReportedOnceAndLeftOut`,
  `e2e.TestCompile_TwoKeysThatAreNoScalarAreEachReportedInEitherOrder`,
  `e2e.TestCompile_AKeyWrittenTwiceInAnotherDocumentIsReported`,
  `e2e.TestCompile_AKeyWrittenTwiceInsideAReachedObjectIsReportedOnce`,
  `e2e.TestCompile_AKeyThatIsNoScalarInContentNoReferenceReachesIsNotReported`,
  `e2e.TestCompile_AFindingOnANodeAliasesShareIsPlacedAtItsLeastPointer`,
  `e2e.TestCompile_AnInnerSharedNodeIsPlacedAtItsLeastPointerInEveryDeclarationOrder`,
  `e2e.TestCompile_ATypeMismatchOnASharedMountIsPlacedAtTheLeastMount`,
  `e2e.TestCompile_ANodeInsideTwoMountsIsPlacedByTheirTokens`,
  `specrules.TestCheck_AFindingNamesTheLeastPositionThatReadIt`,
  `specrules.TestCheck_AFindingNamesTheLeastIndexThatReadItByItsNumber`,
  `specrules.TestCheck_ARepeatedEntryNamesItsFirstCopyWhereItIsPlaced`,
  `e2e.TestCompile_ARepeatedEntryNamesItsFirstCopyWhereItsDocumentHoldsIt`,
  `treescan.TestLeast_OrdersByThePointersTokens`, `treescan.TestLeast_AgreesWithSortingEveryPointer`,
  `e2e.TestCompile_AValueARefLandsOnIsJudgedBeforeItIsBuilt`,
  `e2e.TestCompile_AValueAnotherDocumentsRefLandsOnIsJudgedBeforeItIsBuilt`,
  `e2e.TestCompile_ANullableARefLandsOnWritesWrongIsNotAdmitted`,
  `e2e.TestCompile_AValueOneReadingRefusesAndAnotherAcceptsIsKeptForTheOther`,
  `load.TestLoad_WhatAReferenceReachesIsJudgedOnceBeforeItIsBuilt`
- Status: partly built: where the table refuses an `$id`'s value in a document that may name a
  dialect, a schema below it is judged in the dialect that `$id` roots as written (#1958).

### `minor-required-fields`

A document is held to the fields its declared minor requires, which its own Fixed Fields say: an
Operation's `responses` is required in 3.0 and not from 3.1, and a Response's `description` up to
3.1 and not in 3.2; 3.0 requires `paths`, while 3.1 and 3.2 require at least one of `paths`,
`components` and `webhooks`. A required field left out is reported as an `openapi/validation`
error, of the class `required-field`, at the object ([`validation`](#validation)),
and one a rule requires only beside another field's value, such as an oauth2 scheme's `flows`, only
where that value is written. A required field written as the empty string, or as an empty map, is
written, since every minor types it as a bare string or map, and is accepted unless the
specification, or a grammar it cites, refuses the empty value: an enumerated field (a Parameter's
`in`, a security scheme's `type`); a path parameter's `name`, which must match a template
expression, none of which the empty string names; a name sent in a header or a cookie, by a
parameter or an API key, and an HTTP `scheme`, each a token of RFC 9110 or RFC 6265; and a server
`url` from 3.2, whose server URL grammar requires a character. A name sent in the query, or a
`querystring` parameter's, which is never sent, is admitted. A `null` written for a required field
is the value missing, an error at the field.

- Cases: `empty-required-values`, `relaxed-required-fields`
- Codes: `openapi/validation`
- Tests: `specrules.TestCheck_RequiredFieldsFollowTheMinor`,
  `specrules.TestCheck_AtLeastOneSectionStandsInADocument`,
  `specrules.TestCheck_EmptyStringsAreRefusedWhereTheGrammarSaysSo`,
  `specrules.TestCheck_NamesSentInAHeaderOrACookieAreTokens`,
  `specrules.TestCheck_AnHTTPSchemeIsAToken`

### `later-version-construct`

A document may write a field, or one value of a field, that a later minor of its format added to the
object it sits on: a `name` on an OpenAPI 3.1 Server Object, `in: querystring` on a 3.0 Parameter
Object. It lowers exactly as in a document declaring the minor that added it, but for the one case
set out below, whose keywords are read as the declared minor defines them, and is reported once, at
its own key, as an `openapi/later-version-construct` warning. That reading loses the least: from
the lowering and the diagnostic a consumer can still set the construct aside, while from a verbatim
copy it could not rebuild the operation a `query` key declares. Except in the one case set out
below, the declared minor gives the construct no meaning at all, so the lowering asserts nothing the
document does not write. It is a warning, as an undefined key is ([`unknown-keys`](#unknown-keys)):
an OpenAPI object's key set is closed, so the document is invalid for the version it declares, but
it still lowers, and a consumer that wants it refused has `--fail-on warning`. The rule covers
constructs a minor *added*, including the Reference Object's `summary` and `description`, which 3.1
added and which [`reference-object-siblings`](#reference-object-siblings) folds at every version,
and every keyword beside a Schema Object's `$ref`, which 3.1 applies alongside the reference as JSON
Schema 2020-12 conjoins them ([`ref-use-site`](#ref-use-site)). That is the one case: 3.0 reads
either position as a Reference Object, which admits no key beside its `$ref` and says one SHALL be
ignored, so a 3.0 document writing one is warned that it was applied as 3.1 applies it. It is then
read as the declared minor's dialect defines it, the only reading that gives what the author wrote
its meaning: a `nullable` there adds `null` to a `type` written beside it
([`nullable`](#nullable)), an `exclusiveMinimum` there is a boolean modifying the bound beside it
([`constraints`](#constraints)), and a `type: array` there requires `items` unless what the `$ref`
lands on supplies one ([`missing-array-items`](#missing-array-items)).

Whether a construct is a later minor's is asked in one place, the table [`validation`](#validation)
holds a document to, which gives the minor each field and value was added in; no lowering asks it,
so no field's treatment can depend on whether the parser happens to model it. How a schema keyword
reads at its document's minor is asked of the same table, the Schema Object's rows at that minor:
whether it defines `nullable`, the shape `exclusiveMinimum` takes, and whether `items` is required
beside `type: array`; and what an Encoding Object leaves unwritten defaults to is asked of the
Encoding Object's rows, the `contentType` of a part writing no `type`
([`multipart-encoding`](#multipart-encoding)). No lowering asks the version: outside format
detection, which reads it to name the format a file declares, only the load phase and the table
read the version a document declares, and `make lint` refuses the parser library's version field
and accessor, and the table's reading of a version, anywhere else (a `forbidigo` rule in
`.golangci.yml`). The construct's value is held to the shape its table row gives it, and any object
inside it to the table like any other.
The keys beside a `$ref` are judged as the object they belong to: a Reference Object's, a Path
Item's own fields beside its `$ref`, or a schema's keywords, which the schema lowering applies beside
a 3.0 `$ref` too. Those are held to 3.0's keywords as written and, since 3.0 ignores them, each is
warned of as a later minor's construct as well, whatever it is, so no row of the table names them;
a keyword 3.1 added draws that warning alone there. JSON Schema drafts 4, 6 and 7 ignore a schema's
keywords beside its `$ref` too, and 2019-09 applies them, so in a schema read in one of those drafts
([`dialect-keywords`](#dialect-keywords)) the schema lowering applies each as 2020-12 does and the
table warns of each field the draft's rows define at its key, OpenAPI's own among them, bar those
whose reading applying them leaves alike: the `$schema` naming the draft, `definitions`, whose
schemas only a `$ref` reads, and `$comment`. The identifier is not applied, as applying it would
change what the `$ref` names: it names nothing there, as the draft has it
([`references`](#references)), and draws no warning. A key the rows define nothing for, an extension
or an unknown keyword, is kept as written either way, and draws none, bar a keyword 2020-12 added,
which draws its own warning as anywhere in the draft's schema.
An object a `$ref` reaches is judged as the source's own are, wherever it is written, and reported
where [`validation`](#validation) places a finding about it. A
Path Item's `additionalOperations` before 3.2, and a field 3.2 added to a Discriminator or XML
Object, draw the warning as any other construct does. A keyword JSON Schema 2020-12 added, written
in a 3.0 schema or in one a draft before it reads ([`dialect-keywords`](#dialect-keywords)), is read
as 2020-12 reads it and draws the warning too, at its key, its value held to 2020-12's row, true and
false read as schemas where that row admits a schema, an entry of its list or map among them: in a
3.0 schema in the words above, as a field 3.1 added, and in a draft's as a keyword its dialect does
not define. The rules 3.1 states over such a keyword, such as `prefixItems` holding an entry, hold
in a draft's schema and not in a 3.0 one, where the declared minor's rules run. Three such keywords
are not read: a `$schema` in a 3.0 schema, whose dialect is fixed, which the warning says is kept
verbatim and chooses nothing; draft 4's `$id`, which its `id` spells, read for nothing and warned of
by no such warning; and a `prefixItems` beside the `items` list a draft reads as its own tuple,
which is kept verbatim beside it ([`tuples`](#tuples)), as the warning says. The same table judges a
Parameter Object's `allowReserved` against where the declared minor applies it
([`allow-reserved-locations`](#allow-reserved-locations)), and its `allowEmptyValue` against the
style it is written under ([`allow-empty-value`](#allow-empty-value)).

- Cases: `later-version-constructs`, `reached-outside-model`, `schema-ref-siblings-30`,
  `schema-drafts`
- Codes: `openapi/later-version-construct`
- Tests: `e2e.TestLaterVersionConstructs_LowerAsInTheVersionThatAddedThem`,
  `e2e.TestOlderDrafts_RefSiblingsAreWarnedOf`,
  `e2e.TestOlderDrafts_AnIdentifierBesideARefSetsNoBase`, `e2e.TestSchemaRefSiblings_ApplyAsIn31`,
  `e2e.TestSchemaRefSiblings_ReadInTheDeclaredDialect`,
  `specrules.TestCheck_LaterConstructsAreWarnedOfInTheCompilersWords`,
  `specrules.TestCheck_EveryKeyBesideA30SchemaRefIsALaterConstruct`,
  `specrules.TestCheck_ValuesAddedLaterAreWarnedOf`,
  `specrules.TestTable_AgreesWithTheConstructsLaterMinorsAdded`,
  `load.TestResolve_AReachedObjectIsHeldToTheLaterVersionTable`,
  `specrules.TestCheck_AKeywordALaterDialectAddsIsWarnedOf`,
  `specrules.TestCheck_ARefsSiblingsInADraftAreWarnedOf`,
  `specrules.TestCheck_ABooleanSchemaStandsWhereItsDialectAdmitsOne`,
  `specrules.TestSchemaRules_LaterKeywordsAreTheOwnRowsADialectLacks`

### `references`

A `$ref` resolves within the source, as a JSON pointer. One naming another document is read through
the reader the caller supplies (`compilers.Options.Reader`), each file or URL read and charged once
however many references name it, by every spelling naming that one document (below), and held to the
source's budgets and refusals ([`source-budgets`](#source-budgets)), where a document past one fails
each reference naming it. Its document part is read against the document writing it, by RFC 3986
§5.2, and the source's against where the source lies: the absolute path `compilers.Source.Location`
names, which the engine sets with the symbolic links of the spec's directory resolved, or the
source's `Path` where it is unset. Every file a compile names at an absolute path, the source
included, lies where the reader places its directory (`compilers.DirectoryLocator`), its links
resolved, so a file reached through a link to its directory and through the directory itself is one
document. The working directory is never read, so what a reference names depends on no spelling of
it, nor on how the spec was named, and a relative path names the file an absolute one does only
where the source lies at an absolute path. A file's part is percent-decoded,
so `my%20file.yaml` names the file `my file.yaml`, unless decoding would read it otherwise, as an
escaped separator or `#` would, where it is read as written; and a `file:` URI names the file at its
path, as a reader reads it, so a file is one document however a reference spells it. A document's
label is its location from the directory its source lies in, whatever spelling names it; an absolute
reference changes no label. A URL of any other scheme is spelled as RFC 3986 §6.2.2 normalizes it,
and an `http` or `https` one as §6.2.3 does too, where it is located and where an identifier declares
it: its scheme and host in lower case, each escape of an unreserved character decoded and the hex of
every other in upper case before its dot segments are removed, and for `http` and `https` an empty
path made `/` and an empty or default port dropped, while an empty query's `?` and a host's final dot
stay. So every spelling of one URL is one request, one document and one `Document.Sources` entry,
labelled the one way. Against a document fetched over http(s), a part naming no scheme, an
absolute path and a network-path reference among them, names what the document's URL makes of it, on
the network. A reference written in a document read over http(s), the source included, is read
only from an http(s) URL: one naming another location, by a `file:` URI, a drive path, or a base an
`$id`, a draft 4 `id` or the source's `$self` moves onto one, fails unread where it is written, and
the rest of the document is read. Nor does such a reference reach an address more private than the
one its document was read from, a public address ranking below a private one and a private one below
loopback: the reader bounds the read to that space (`compilers.DocumentRequest.MaxAddressSpace`), judging each
address it dials, redirects included. Each read states two spaces: where the address that answered
lies (`compilers.DocumentRead.AddressSpace`), which ranks the document as a referrer, and the most private
it can have dialled, every hop of a redirect included (`compilers.DocumentRead.MostPrivate`), which
ranks it as a target. A document
read before is judged by the second, and where that read stated none, by a read of the reference's
own at its reach, made once per reach, which reads nothing into the compile and charges nothing to
the document budget. A read whose reader states no bound, or one the reader cannot bound, is refused
to such a reference too. What the document's own references reach is the space its first read
stated, public where it stated none. Each refusal is that reference's alone, worded for its reach:
another naming the document, from a file or the source, reads it. A source located at a URL is
bounded as a public document. Through an HTTP proxy the host is judged instead: an address literal
as the address the proxy dials, a name by every address this machine resolves it to, and a document
read through one by a name, or redirected through one, states no space, so its own references reach
as a public document's do.
The rule leaves four things unbounded, each in the Status below: what a proxy dials after resolving
a name again; the base a redirected document's references resolve against, which stays the location
asked while its space is the address that answered; the time a compile's reads take together, which
no deadline bounds; and a name resolving to addresses in several spaces, read wherever the dialler
connects first, so a document's bound turns on which asker read it first. The read stays inside the
directory the source lies in, symbolic
links included, and follows relative references alone, unless `Options.AllowExternalRefs` lets it
reach any file and http(s) URLs: a `$ref` naming a document other than the source by a `file:` URI
or by an absolute path fails unread, whatever another `$ref` names that document by. Each is judged
by its own spelling, so what the default reads depends on no order references are read in. In either
mode a `$ref` naming a URL whose scheme is none of `http`, `https` and `file` fails unread, where a
reader would take it for a path; a file whose name holds a colon is written `./a:b.yaml`, and is
read as that file. The caller may map a URI prefix to a location, a directory or an http(s) URL
(`Options.URIMappings`, `--compiler-option ref-map=<uri-prefix>=<location>`); nothing is mapped by
inference. A prefix that is no absolute URI ending in `/`, or holds a query or a fragment, a prefix
mapped twice, and a URL location ending in no `/` are refused as an option error. The
mapping is applied where a document a URL names is opened, once the URL is spelled one way, before
any read judges it, and never to an identifier: an `$id` or a `$self` keeps the URI it writes, so a
reference relative to one is resolved against that URI, and the URL it names is then mapped or, out
of every prefix, read as a URL. The longest prefix is the one taken: the rest of the URL is joined
to a directory segment by segment, each decoded, and one decoding to a separator names no location,
so the reference fails unread and no spelling leaves the location; a URL location takes the rest as
written. The document is then read, confined, named and labelled where its bytes are, so a file
reached by its path and by a mapped URL is one document, and a mapped location a document read over
http(s) may not reach is refused as any other. A URL refused as on the network says a mapping would
place it. A document outside fails each reference naming it, and with no reader no document is read.

Each document a reference reaches is a `Document.Sources` entry after the source and its overlay,
ordered by its location: its path from the directory the source lies in, or where no relative path
reaches it, as from a source lying at a relative path to an absolute one, its own path. Its entry's
path is that location joined to the directory of the source's `Path`, so a spec named relatively
lists the documents beside it relatively, the `..` segments climbing out of that directory kept, as a
link may place it elsewhere than cleaning them away would. What it declares lowers there, as
the source's own lowers where the source declares it: a schema a `$ref` lands on, and a parameter,
request body, response, header, example, callback, path item, security scheme or media type a
reference brings in, with the schemas inline in it. A reference object written in what another
document brings in is resolved against that document, as the source's are against the source, and
what it names lowers where it is declared, in whichever document, the source included. What a
document declares names its entry in its `Provenance`, and has IDs in that document's namespaces,
the source's qualified by its location (`type/openapi@common.yaml/components/schemas/Pet`,
[identity](../ir/identity.md)), so one pointer in two documents is two nodes. An operation and a
parameter keep the IDs of the mount that lowers them.

A content entry OpenAPI 3.2 lets a document write as a Reference Object, and an entry of
`components/mediaTypes`, is a reference object like any other, though the parser models neither
([`media-type-references`](../parser-library.md#media-type-references)): the load phase models each,
wherever a walk meets it, and it is bound as every other kind is, so it is read under the same
reader, budgets and refusals, a chain of entries is followed as any chain is, and what one reaches
is held to the table ([`validation`](#validation)). What it names lowers once, at the pointer
declaring it, however many content entries reach it, with the references it holds resolved where it
is declared, and a `$ref` to an inline content entry reaches it, as one to an inline parameter does.

A Reference Object is bound by the compiler, in the table a schema `$ref` is bound in and by the
same reading, never by the parser's resolver, so its answer depends on nothing read before it. Its
document part names a document as a schema `$ref`'s does, against the document writing it, which no
`$id` rebases. Its fragment is empty, naming that document's root, or a JSON pointer read from the
root as RFC 6901 reads one, a token holding any character: a pointer ending in `/` names a member
whose key is empty, and a plain name, or a fragment holding a second `#`, names no object. A mapping
at a reference object's position is a reference where it holds a `$ref` that names something
(below), as the document's JSON spells it, so a `$ref` a `<<` merges in makes one. Nothing written beside its `$ref` is read, a
path item's fields aside ([`path-item-ref-fields`](#path-item-ref-fields)), as OpenAPI says "any
properties added SHALL be ignored": a `$ref` there is no reference and draws no finding. It lands on
an object of its own kind: a position the source's grammar reads as another kind, a schema, a map of
objects or a value holds none, and raw YAML, as an extension's value or any position of another
document, is read as the kind it is reached as where it is a mapping. It is held to the table
before anything is built for it, by the one judgement whose findings are reported, so a value that
judgement refuses reads as left out there too, and a shape the model faults on is set aside there
as in the source. An object is built there, and the references inside it are bound where it lies,
as the source's are; one no object can be built from is reported as an
`openapi/validation` error of the class `unreadable-object` at the reference, and lowers nothing.

A schema `$ref`, and a discriminator mapping value naming no schema component of the entry document
([`discriminator`](#discriminator)), is bound by the compiler itself, never by the parser's resolver
([`schema-cycle-overflow`](../parser-library.md#schema-cycle-overflow)), and the answer depends on
nothing read before it. It is read against the base URI of the schema resource it is written in
(JSON Schema 2020-12 §8.2.1): the document, for a schema under no `$id`, as OAS 3.1 reads one, or
the nearest schema above it, itself included, whose `$id` names another URI. Its fragment is trimmed
of the white space around it and percent-decoded, nothing else, so a `+` names itself. A pointer is
read from the root of that resource, as RFC 6901 reads one: an index is a decimal with no leading
zero, a pointer ending in `/` names a member whose key is empty, and a fragment holding a second `#`
names nothing. Under an `$id` a pointer names a position of the resource, with no fallback, and `#`
names the schema writing the `$id`; under none, `#` names the document's root. A plain-name
fragment names the schema of that resource declaring it as its `$anchor` or `$dynamicAnchor`, in the
source or another document, so a name under an `$id` is that `$id`'s resource's and not its
document's, and a URI an `$id` declares names that schema, as one a `$ref`'s document part names; a
name or a URI two schemas declare names neither, and a name its schema's dialect's grammar refuses
is declared by none, the load phase reporting it: 2020-12's admits a leading `_` and no `:`, the
grammar of 2019-09's `$anchor` and of drafts 6 and 7's identifier naming a fragment alone the
reverse. Draft 4 states none, so its `id` naming a fragment alone declares any name no JSON pointer
spells, read as a `$ref`'s fragment is, and a `$ref` naming one no grammar admits resolves to it;
where no schema declares such a name, the `$ref` is reported as naming no JSON pointer.
An anchor keyword a draft defines none of, draft 7's `$anchor` or 2019-09's `$dynamicAnchor`, is
read as 2020-12 reads it, by 2020-12's grammar. Identifiers are read only where a schema is placed:
by the OpenAPI grammar in the source and in another document whose root names an `openapi` version,
so one in an example, an extension or the fields beside a reference object's `$ref` declares none. A
document that names none has no grammar, so it is read as a document of schemas: its root and any
key of no schema vocabulary hold schemas, and within one a keyword reads as it does in the source,
so one in a literal, a value or an extension declares none, and the document's root may be a schema
or a map of them. An `$id` gives its base to what is written below it by the same reading, wherever
it is read. A schema read in JSON Schema draft 4 ([`dialect-keywords`](#dialect-keywords)) spells
it `id`, its `$id` then naming nothing. In drafts 4, 6 and 7 one naming a fragment alone, `#name`,
declares that plain name as an `$anchor` does, which is why the rule table holds an `$id`'s format
to the row of the schema's dialect ([`validation`](#validation)); one beside a `$ref` gives it no
base, roots no resource and declares no name, as those drafts ignore every keyword there;
`definitions` holds schemas as `$defs` does, and so does `dependencies` where a value is one. A
schema another holds roots a resource where it writes an identifier as the
dialect embedding it spells one, as 2020-12 has an embedded resource do (§9.3.1), or as the dialect
its own `$schema` names does, unless it writes a `$ref` whose siblings the dialect embedding it
ignores. An `$id` names the URI its part before the `#` resolves to against the base above it, by
RFC 3986 where that base is a URI and as a `$ref`'s document is placed where it is a file's path,
and identifiers match as a located URL is spelled (above). One with
a fragment that is not empty names none, as 2020-12 admits none, one naming the URI of the resource
holding it starts no resource, and one naming the source, however spelled, returns to the
document's. A declaration answers a reference only where the referring document could read the
declaring one: a document answers itself, a document read over http(s) answers another only for a
URI of its own origin (scheme, host and port), and a document read over http(s) is answered by no
file, the source among them; for any other asker it declares nothing, and the URI is a location to
it. A URI no schema declares names the document at that URI, read as any other is: one read
against an `$id` is the URI the `$id` makes of it, never the file of that name beside the source,
and is judged for refusal as written while only relative paths moved its base, and as that URI once
an absolute `$id` did. Every document a reached reference names is parsed before any reference is
deemed unresolvable, as OAS 3.1.1 §4.3.1 requires, so a URI a document declares answers as that
identifier whichever reference comes first, and is never refused. References are read in passes
over the same set, each against the URIs the documents the last one reached declare, and only the
last pass's answers hold, so no declaration order reaches an answer. A document a pass read as a
location before another declared that URI is reached by no later pass, so it declares nothing,
lowers nothing and is no `Document.Sources` entry. Where what a pass reaches turns on what those
documents declare, so that no pass agrees with the one before it, every document read declares what
it does from the pass that would read against what an earlier one read. A pass reads every document
a reference names for the first time once its walks are done, in two tiers: the files, which cost no
request, then, once what every document open declares is read, each URL no document open declares to
the document that asked for it. A document is reached by the reference that resolves into it, not by
its read, and a reference whose URI a document read and not yet reached declares waits for that
document to be reached; where nothing more is reached, the documents declaring what waits are
reached, and what still waits is read as a location. The pass goes on, reading again only the
references that waited, while what the documents it reached declare changes no URI whose answer it
kept. So a chain of documents, each declaring the URI the one before it asked for, is read in one
pass, its cost growing with its length, and a file declaring a URL answers it with no request. A
pass is read again only where a location's own content leads to a declaration of its URI; a URL held
beside the URL-named document declaring it is read for nothing. A pointer passing a reference
object, with tokens left to read, reads on where that reference's chain ends, in whichever document,
save at a path item, where a token naming a field written beside its `$ref` reads that field
([`path-item-ref-fields`](#path-item-ref-fields)); a pointer whose read needs a chain that needs
that read is unresolved. A pointer into another OpenAPI document passes the reference objects its
grammar places, as one into the source does; a document with no `openapi` member has no grammar to
place one, so a pointer into it passes none. A `$ref` written in another document's content is read
in that document. What a `$ref` lands on lowers where it is declared, at the position its pointer
reaches read through each reference object it passes, in whichever document, so two spellings
reaching one declaration name one node. A use site takes what its schema `$ref`'s chain ends on — an
annotation, a form body's parts, a file body or a discriminator — whichever documents the chain
passes, as its type names that schema. An empty `$ref` names the document's root, which holds no
schema, so a chain reaching one ends on none and lends nothing, as any chain that fails does, though
the schema writing it keeps what it declares beside it. A YAML alias or merge key is a copy written
where it is placed, so what it holds is read at that position, as the document's JSON places it, and
raw YAML a schema `$ref` lands on, under an extension or in another document, is read as a schema,
as is a schema beneath an Encoding Object that another nests through 3.2's `encoding`,
`prefixEncoding` or `itemEncoding`, which no model holds. Every reading of what the model holds
takes such a schema as raw YAML under an extension at its place, the `#/$defs/...` rule's and the
weight of a copy ([`source-budgets`](#source-budgets)) among them, but a pointer read on past a
reference object reads afresh: a schema below the object its chain ends on is that object's, which
the load phase builds where no model holds one, as under an extension. A `$ref` written beneath such
a nested Encoding Object, a schema's or a Reference Object's, is bound and reported as one anywhere
else is, though the object itself is kept verbatim
([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)). A schema position of the model holds the
schema the parser built there, whatever its YAML, so a `$ref` to a component written as a string
names that component, as it lowers. A key written twice in one mapping is read as its last
occurrence, raw YAML included, as the parser's model reads one
([`duplicate-key`](../parser-library.md#duplicate-key)).

A reference that resolves to nothing — a pointer naming no node, a position holding no schema, a
component its section does not hold, another document the compile may not read, a plain name or a
URI no schema declares, or two do — is reported as an `openapi/unresolved-ref` error at the
referencing position, with why, and the position lowers without it: a schema position to the top
type, any other position to nothing at all, so the parameter, response or body it would have named
is absent. Each is reported once, where it is written, in whichever document, and a `$ref`, a
schema's or a reference object's, whose chain ends on another failing `$ref` is not reported for it,
as that one is. A schema `$ref` its readers meet several times, as a union branch beside structure,
an `allOf` entry and the `$ref` a position names it by, is one fact: the report the first of them
draws is the one kept, worded as that reader words it. A reference object whose hop lands on a position holding no object of its kind, such
as a string or a `null` under an extension, draws that error, worded as a schema `$ref`'s is (`it
names a position that holds no parameter`), and nothing is reported at the position, whichever
reference reaches it first.

A same-document `#/$defs/...` pointer in the document's own resource is read by a rule of its own,
in an order no declaration changes: the position the pointer names from the document's root, raw
YAML included, so a root `$defs` answers though the OpenAPI Object does not define the key
([`unknown-keys`](#unknown-keys) still reports it) and before any schema's own
([`root-defs`](../parser-library.md#root-defs)), else the definitions of the nearest schema of the
model above it holding the path, where raw YAML answers too. That object may be a map of schemas,
such as `properties` or `components.schemas`, whose entry keyed `$defs` holds the path, as the
parser's resolver reads one. A schema's own `$defs` answer only where an `$id` makes it a resource
of its own, which the pointer is then read from as any other is. Raw YAML holds no schema of the
model, so a schema under an extension answers no such pointer from its own `$defs` unless it writes
an `$id` itself, and an `$id` raw YAML writes above it makes it no resource of its own: as OAS 3.1
reads a schema with no `$id`, the document is its base, and its root holds none.

Binding is held to one work budget, which every pass spends, reported as an
`openapi/budget-exceeded` error once it runs out. The pass it runs out in is the last: the `$ref`s
past it are left unresolved, and one it answered keeps that answer, though a later pass might have
changed it. A `<<` merge chain deeper than the levels a mapping's merges are expanded to
(`yamltree.MergeDepthLimit`) is reported as an `openapi/degraded-construct` warning, and a `$ref`
past it is left unresolved, as is one that reads a key past it: a key its pointer names, an `$id`
that may give the base it is read against, or, for a `#/$defs/...` pointer, a definition the rule
reads before the one that would answer. So is a plain name no schema declares where a schema merging
past the bound may; a URI is read as a location all the same, and a `$dynamicRef` in that document
is not expanded ([`dynamic-ref`](#dynamic-ref)). A schema whose own merges run past the bound is
read from its keys within the bound alone, never half from them and half from what the parser
expands: a keyword merged in past the bound is neither lowered nor kept, whichever reader asks, a
request body's reading as a file among them, though not yet the walk of a form body's parts, which
reads what the parser expands. Nor is one its keys list from a source that a source past the bound,
writing the keyword too and coming first, outranks: a key is read only where the parser read the
keyword's value from it, and a keyword the parser holds no field for, whose value it read from no
node to compare, only where the schema writes it itself, which no merge outranks; one left out is
not kept as an unknown key either. Two sources writing equal values are told apart all the same. The
schema draws an `openapi/degraded-construct` warning of its own, at its pointer, once however many
positions lower it; one kept verbatim, as a `not` is, is refused there instead
([`verbatim-preservation`](#verbatim-preservation)). Its extensions, and a key no keyword names, are
read as the parser expands them, and [`unknown-keys`](#unknown-keys) reports the latter. A
`$dynamicRef` naming no `$dynamicAnchor` is the `$ref` it spells, and is read as one in every
respect here, its `openapi/unresolved-ref` worded with the keyword it is written under. A chain of
references that closes on itself is [`reference-cycles`](#reference-cycles)', whose message names
each hop, a `$ref`, whichever keyword wrote it.

- Cases: `schema-identifiers`, `component-media-types-32`, `reference-object-chains`,
  `merge-depth-bound`
- Codes: `openapi/unresolved-ref`, `openapi/budget-exceeded`, `openapi/degraded-construct`,
  `openapi/validation`

A Reference Object whose `$ref` is a null, a list, a mapping or a scalar tagged outside YAML 1.2's
JSON schema ruleset, written by the mapping or merged into it by a `<<` key, names nothing: the
entry it lies in is read as left out, its other keys with it, and the rule table's error at the
`$ref` is the one report of it; a component kept verbatim shows it as written
([`unreferenced-components`](#unreferenced-components)). A `$ref` written as a number or a boolean
is read as the text it spells, as such a value is wherever a string belongs, beside the rule table's
warning ([`validation`](#validation)), so `$ref: 5` names the file `5`. The parser's model faults
building such an object, and a 3.2 `additionalOperations` entry that is no mapping
([`nil-populate-panic`](../parser-library.md#nil-populate-panic)), so the load phase sets each aside
for the model's builds and puts it back before anything else reads the tree, in the source and in
what a reference reaches outside its model alike. A Path Item's `$ref` is the item's own field, read
the same way: one that names nothing is read as left out, and the item as what else it writes.
- Tests: `e2e.TestCompile_ExternalFileRefIsNotReadByDefault`,
  `e2e.TestUnresolvedRef_ABranchPastTheMergeBoundIsReportedOnce`,
  `e2e.TestCompile_AFetchedDocumentMayNotReachAMorePrivateAddress`,
  `e2e.TestCompile_AnAddressOneDocumentCannotReachIsStillReadForAnother`,
  `e2e.TestCompile_APrivateDocumentMayReachAPrivateAddressButNotALocalOne`,
  `e2e.TestCompile_AReaderThatCannotBoundAReadFailsOnlyTheAsker`,
  `e2e.TestCompile_ASourceLocatedAtAURLIsBoundedAsAPublicDocument`,
  `e2e.TestCompile_AFetchedDocumentWhoseReaderSaidNothingIsRefusedToABoundedAsker`,
  `e2e.TestCompile_ADeclarationOfAFileAnswersNoFetchedDocument`,
  `reftable.TestBind_AChainOfDeclaringDocumentsCostsWorkLinearInItsLength`,
  `reftable.TestBind_AChainOfDeclaringURLsCostsWorkLinearAndEachIsRequestedOnce`,
  `reftable.TestBind_RequestsWhatMainRequests`,
  `e2e.TestCompile_OneURLSpelledSixWaysIsOneRequestOneKeyAndOneType`,
  `e2e.TestCompile_ADocumentAnotherOriginServesDeclaresNothingForTheSource`,
  `e2e.TestCompile_AFilesDeclarationAnswersTheSourceAndNoRead`,
  `e2e.TestCompile_AFetchedDocumentReadsAURLAFileDeclares`,
  `e2e.TestCompile_ATwoDocumentsDeclaringOneSelfAnswerNoReference`,
  `e2e.TestCompile_AFileDeclaringAURLIsNotRequestedWhereReadsAreAllowed`,
  `reftable.TestBind_ADeclarationAnswersOnlyWhoCouldReadItsDocument`,
  `reftable.TestBind_ASelfIsADocumentsBaseAndName`,
  `reftable.TestBind_AMappedLocationIsJudgedWhereAFetchedDocumentReadsIt`,
  `e2e.TestCompile_AFileIsOneDocumentWhateverItsReferenceSpellsIt`,
  `e2e.TestCompile_AMappedURLIsTheDocumentItsLocationHolds`,
  `e2e.TestCompile_AMappedURLThatNormalizesOutOfItsPrefixIsRefused`,
  `e2e.TestCompile_AMappedSegmentThatDecodesToASeparatorNamesNothing`,
  `e2e.TestCompile_ALocationWithNoFinalSeparatorIsTheDirectoryItNames`,
  `e2e.TestCompile_AFetchedDocumentsReferenceToAMappedURLIsNotAFile`,
  `load.TestMapped_PutsAURLUnderTheLongestPrefix`,
  `load.TestLoad_AMappedURLNamingNoLocationIsRefusedUnread`,
  `openapi.TestDecodeOptions_LocateMapsEachPrefixToItsLocation`,
  `openapi.TestDecodeOptions_LocateRefusesAPrefixThatIsNoURIPrefix`,
  `e2e.TestCompile_AFileURIIsRefusedByItsSpellingWhereReadsAreConfined`,
  `e2e.TestCompile_AnIdentifierAndAReferenceMeetInOneSpelling`,
  `docpath.TestLocate_AnAbsoluteURLIsSpelledByRFC3986Normalization`,
  `docpath.TestLocate_NormalizingTwiceChangesNothing`,
  `reftable.TestNormalURI_IsIdempotentOverGeneratedURLs`,
  `reftable.TestNormalURI_SpellsEachEqualURLOneWay`,
  `reftable.TestNormalURI_KeepsWhatEachSchemeWrites`, `e2e.TestOlderDrafts_AnIDNamesAResource`,
  `e2e.TestOlderDrafts_AnIdentifierBesideARefSetsNoBase`,
  `e2e.TestOlderDrafts_AnAnchorTakesItsDraftsGrammar`,
  `reftable.TestDialectRule_AFragmentIdentifierDeclaresByItsDialectsGrammar`,
  `reftable.TestFragmentName_DeclaresAnyNameDraft4Writes`,
  `load.TestJudgeSource_RefusesTheAnchorsNoReferenceCanName`,
  `reftable.TestDialectRule_AnIdentifierBesideARefNamesNothing`,
  `reftable.TestDialectRule_AnAnchorTakesItsDialectsGrammar`,
  `reftable.TestDialectRule_ReadsWhatADialectSpellsOtherwise`,
  `reftable.TestDialectRule_ANestedSchemaNamesItsDialectAtAResourceRoot`,
  `reftable.TestDialectRule_AWalkStartsInTheDialectAboveIt`, `e2e.TestGolden_SplitSpec`,
  `e2e.TestExternalContent_ARefInItNamesItsOwnDocument`,
  `e2e.TestCompile_AResolutionFailureIsReportedOnceAtItsRef`,
  `schema.TestMapping_InAnotherDocumentIsReportedWhereItIsWritten`,
  `schemactx.TestInDocument_PlacesWhatAnotherDocumentDeclares`,
  `servicectx.TestDeclared_LowersAReferencedObjectWhereItIsDeclared`,
  `servicectx.TestDeclared_ReadsTheEndOfTheDocumentWritingTheReference`,
  `e2e.TestCompile_ASiblingRefResolvesWithinTheSourcesDirectory`,
  `e2e.TestCompile_ARefOutsideTheSourcesDirectoryIsRefused`,
  `e2e.TestCompile_ASymlinkOutOfTheSourcesDirectoryIsRefused`,
  `e2e.TestCompile_ARefOutsideTheSourcesDirectoryResolvesWhenAllowed`,
  `e2e.TestCompile_ByDefaultOnlyARelativeReferenceIsFollowed`,
  `e2e.TestCompile_ByDefaultEachReferenceIsJudgedByItsOwnSpelling`,
  `e2e.TestCompile_AnAbsolutePathInANetworkDocumentNamesItsHost`,
  `e2e.TestCompile_ANetworkDocumentReadsNoLocalFile`, `docpath.TestLocate`,
  `docpath.TestFilePart`, `docpath.TestFileOf`, `docpath.TestSameDocument`,
  `docpath.TestFileResolver_PlacesAFileWhereItsDirectoryLies`,
  `load.TestLoad_RejectsARelativeLocation`,
  `load.TestLabelOf_IsTheLocationTheSourcesDirectoryReachesADocumentBy`,
  `load.TestShownPathOf_NamesADocumentAsTheHandedPathNamesTheSource`,
  `e2e.TestCompile_ANetworkDocumentReadsNoLocalFileByAnyReference`,
  `e2e.TestCompile_ASourceReadOverTheNetworkReadsNoLocalFile`,
  `load.TestExternal_ASourceReadOverTheNetworkReadsNoFile`, `reftable.TestReachable`,
  `load.TestLoad_AFileURIAndAPathAreOneDocument`, `e2e.TestCompile_AFileNamedLikeAURLIsReadAsAFile`,
  `e2e.TestCompile_AURLNoReaderReadsIsRefusedUnread`,
  `e2e.TestCompile_ARefAnIDAnswersIsNeverRefusedUnread`,
  `e2e.TestCompile_ARelativeRefUnderAnIDReadsWhereTheIDPlacesIt`,
  `reftable.TestBind_ReadsARelativeURIUnderAnIDWhereTheIDPlacesIt`,
  `reftable.TestBind_RefusesAReadUnderAnIDAsItsSpellingsWould`,
  `e2e.TestCompile_OneFileUnderTwoNamesIsOneDocument`,
  `e2e.TestExternalContent_ASchemaRefPastARefNamesItsContent`,
  `e2e.TestExternalContent_ASourcePositionItNamesByFileResolvesInEitherOrder`,
  `e2e.TestCompile_SchemaEmptyPointerSegmentIsUnresolved`,
  `load.TestLoad_ARootDefinitionResolvesAsTheResolverReadsIt`,
  `load.TestLoad_ARootDefinitionAnswersBeforeASchemasOwn`, `reftable.TestBind_ReadsEachHop`,
  `reftable.TestBind_PassesAReferenceObjectWhereAPointerIntoAnotherDocumentStarts`,
  `reftable.TestBind_ReadsADefinitionByTheDefsRule`,
  `e2e.TestCompile_DefsPointerUnderANestedIDReadsTheBaseItNames`,
  `e2e.TestExternalContent_ARefGivesItsUseSiteAsFallbackWhatItsTypeReaches`,
  `schema.TestSchema_AnEmptyRefBesideKeywordsIsAConjunctAsInAnAllOf`,
  `reftable.TestBind_ReadsEachPositionAsTheJSONItSpells`,
  `reftable.TestBind_ReadsARepeatedKeyAsItsLast`, `reftable.TestBind_StopsAtItsBudget`,
  `reftable.TestBind_ThePassTheBudgetRunsOutInStands`,
  `reftable.TestBind_CountsWorkLinearInTheDocument`,
  `reftable.TestBind_CountsWorkLinearAcrossHeldDocuments`,
  `reftable.TestBind_ReadsEveryWebhookAsAPathItem`,
  `e2e.TestReferenceObjects_AnEndingSlashNamesAnEmptyMember`,
  `e2e.TestReferenceObjects_AnEndInTheSourceIsReadThereUnderSelf`,
  `e2e.TestReferenceObjects_AnEndInAnotherDocumentIsDeclaredThere`,
  `load.TestBindAll_BindsEveryRefInTheCorpus`, `reftable.TestBind_ReadsWhatAnotherDocumentDeclares`,
  `reftable.TestBind_ReadsBelowAnIDOfAnotherDocument`,
  `reftable.TestBind_AnIDNamingItsDocumentReturnsToIt`,
  `reftable.TestBind_AnIdentifierIsNoLocationToFetch`,
  `reftable.TestBind_AHeldDocumentMayDeclareAnothersURI`,
  `reftable.TestBind_ARefusedURIADocumentDeclaresIsAnIdentifier`,
  `reftable.TestBind_ALocationADocumentDeclaresIsThatIdentifier`,
  `reftable.TestBind_DeclarationOrderReachesNoAnswer`,
  `reftable.TestBind_ADocumentNoPassReachesDeclaresNothing`,
  `reftable.TestBind_TheSourceDeclaresOnceWhateverThePasses`,
  `reftable.TestBind_AReadingNoPassSettlesCountsEveryDocument`,
  `e2e.TestReferenceObjects_ARepeatedKeyIsReadAtItsLastCopy`,
  `reftable.TestTable_SaysWhyARefWentUnread`, `reftable.TestBind_SaysAKeyMayLiePastTheMergeBound`,
  `reftable.TestBind_TakesNoDefinitionPastAReadTheMergeBoundStopped`,
  `canary.TestBindingOracle_AgreesWithTheLibrary`,
  `load.TestResolve_AFindingNamesTheDocumentItIsIn`,
  `load.TestResolve_ReachedFindingsDoNotDependOnDeclarationOrder`,
  `e2e.TestCompile_AReferenceObjectToANonObjectIsReportedOnce`,
  `operation.TestMediaTypeRef_OneDeclarationIsOneType`,
  `operation.TestMediaTypeRef_ReferencesInsideTheDeclarationResolve`,
  `operation.TestMediaTypeRef_AnUnresolvedRefLowersNothing`,
  `load.TestLoad_AMediaTypeRefEndsOnTheDeclarationsOwnModel`,
  `load.TestLoad_AMediaTypeRefToNoObjectIsReportedAsOne`,
  `load.TestIndexWalk_ReportsAMediaTypeUseTheParserFaultsOnOnce`,
  `load.TestResolve_EveryKindOfObjectIsValidated`,
  `e2e.TestCompile_AMediaTypeReferenceLowersAlikeUnderAnUpperCasedScheme`,
  `operation.TestMediaTypeRef_ACarrierReadsTheDeclarationInItsDocument`,
  `e2e.TestReferenceIdentity_ASchemaRefThroughAnAliasIsOneNode`,
  `e2e.TestReferenceObjects_APointerThroughAPathItemRefReadsWhereItsChainEnds`,
  `e2e.TestReferenceObjects_AMergeListIsReadAsTheDecoderMergesIt`,
  `e2e.TestReferenceObjects_APointerMayHoldACharacterAboveUFFFF`,
  `e2e.TestReferenceObjects_AFailingChainIsReportedWhereItFails`,
  `e2e.TestReferenceObjects_AReferenceLandsOnAnObjectOfItsKind`,
  `e2e.TestReferenceObjects_AMergedRefIsAReference`,
  `e2e.TestReferenceObjects_NothingBesideARefIsRead`,
  `e2e.TestReferenceObjects_AReferenceInsideRawYAMLResolves`,
  `e2e.TestReferenceObjects_AnObjectThatCannotBeBuiltIsReported`,
  `e2e.TestReferenceObjects_AChainCrossesDocuments`,
  `load.TestBindingDiags_SitesEachFailureAtItsReference`,
  `load.TestBindingDiags_AChainIsReportedWhereItFails`,
  `e2e.TestCompile_ANullRefOfAReferenceObjectLeavesTheEntryOut`,
  `e2e.TestCompile_APathItemRefThatIsNoStringIsTheItemsOwnField`,
  `e2e.TestCompile_AnAdditionalOperationThatIsNoMappingIsLeftOut`,
  `e2e.TestCompile_AnAliasedNullRefIsReadWithoutAFault`,
  `load.TestAside_RestoreLeavesTheTreeAsWritten`,
  `load.TestLoad_TheTreeIsAsWrittenOnceTheModelIsBuilt`,
  `load.TestLoad_ANullRefOfAReferenceObjectIsReadWithoutAFaultAtEachModelBuild`,
  `e2e.TestCompile_AReachedObjectTheModelFaultsOnLowersAsUnderPaths`,
  `e2e.TestCompile_ARefAMergeKeyWritesThatIsNoStringLeavesTheEntryOut`,
  `e2e.TestCompile_AComponentWhoseRefIsNoStringIsKeptAsWritten`,
  `e2e.TestCompile_ReportsAReferenceNamingNothingBeneathANestedEncoding`,
  `e2e.TestGolden_EncodingNestedReferences`,
  `reftable.TestPlace_ReadsBeneathAFieldNoModelHoldsAsRaw`,
  `e2e.TestCompile_AFieldNoModelHoldsReadsAsAnExtension`,
  `e2e.TestCompile_ReadsThroughAReferenceIntoANestedEncodingKeptAsRawYAML`,
  `e2e.TestCompile_RefusesAReferenceToNoSchemaBeneathANestedEncoding`,
  `schemaast.TestRead_PastTheMergeBoundNoKeywordIsHalfRead`,
  `schemaast.TestRead_PastTheMergeBoundTheSchemasOwnKeysStay`,
  `schemaast.TestRead_PastTheMergeBoundEachReaderReadsNeither`,
  `schemaast.TestRead_PastTheMergeBoundEachSchemaIsReportedOnce`,
  `schemaast.TestRead_AKeywordMergedPastTheBoundHasNoKeyAndNoValue`,
  `schemaast.TestFill_ATruncatedSchemaHoldsNoKeywordItsKeysDoNotList`,
  `schemaast.TestRead_PastTheMergeBoundAnOutrankedKeyIsLeftOut`,
  `schemaast.TestRead_PastTheMergeBoundAKeyNoParserNodeTellsStaysOnlyWhereWritten`,
  `schemaast.TestFillKeywords_EachComparesTheNodeTheParserReadItFrom`,
  `schemaast.TestRead_PastTheMergeBoundABodyIsReadAsItsTypeIs`,
  `schema.TestRef_ASchemaMergingPastTheBoundIsReportedOnce`
- Status: partly built: a redirected document is based at the URL requested (#1943). Through a proxy, the address the proxy gives a name is judged by nobody (#1947). No deadline bounds a compile's reads together (#1036). A name resolving to several address spaces is answered by the order of asking (#1969). The walk of a form body's parts reads what the parser expands past the merge bound, where every other reader reads the keys (#2038).

### `reference-cycles`

A chain of schema `$ref`s that never reaches a schema — `A: {$ref: B}`, `B: {$ref: A}` — is a loop,
found however it closes: through same-document pointers, a `$defs` pointer, a root definition, the
source's own file name, a pointer read on past a reference object, or another document's content. It
is reported once, as an `openapi/cyclic-ref` error at its least member, in the document that writes
it, the source's members first and another document's by its location, so the report does not move
with declaration order. Each member lowers to the top type with no report of its own, and the
document compiles. An `allOf` writing nothing else but what says nothing of the instance (notes,
`title`, `description` and the other annotations, `$comment` among them, identifiers and meta
keywords, an `$id`, an anchor, `$schema`, `$vocabulary`, `$defs` or `definitions`, extensions, and a
keyword at the value its dialect equates with its absence, as `uniqueItems: false` or
`minLength: 0`, [`null-keywords`](#null-keywords)) is a node on such a chain where its conjunction
is a `$ref` alone, or `$ref`s each lying on the loop: an entry that is itself such a node is read in
place, an entry saying nothing, `true` or one writing only what says nothing, as `{description: x}`,
is set aside, and each `$ref` writes beside it only what says nothing, its siblings read as a 3.0
`$ref`'s are too. A loop closed through such nodes — `A: {allOf: [{$ref: B}]}`,
`{allOf: [{allOf: [{$ref: B}]}]}` or `{allOf: [{$ref: B}, true]}` beside `B: {allOf: [{$ref: A}]}`
or `B: {$ref: A}`, or a multi-entry loop such as `A: {allOf: [{$ref: B}, {$ref: C}]}` beside
`B: {allOf: [{$ref: A}]}` and `C: {allOf: [{$ref: A}]}` — is the loop a chain of bare `$ref`s is,
reported and lowered alike, each member
keeping what the bare spelling's keeps, so `{$ref: B, type: string}` on it is the `string` keeping
its `$ref`, and a node stating nothing beside its `$ref`s keeps none of them, as `{$ref: B}` keeps
none: `{allOf: [{$ref: B}, {$ref: B}]}` is `{$ref: B}`. A loop through a schema writing anything
else, an entry writing a kind or a member beside its `$ref` among them, as
`{allOf: [{$ref: B, type: string}]}`, or composing a `$ref` off the loop, is a composition read to
its fixpoint ([`allof-refinement`](#allof-refinement)), not such a loop. Read by kind, such a loop
through such a node gives each member writing a kind that kind, keeping its `$ref`, and the node is
a use of the member its `$ref` names: `A: {allOf: [{$ref: B}], type: string}` beside
`B: {allOf: [{$ref: A}, {description: d}]}` makes `A` the `string` and `B` a use of `A`, in every
spelling of the node. A YAML anchor recursive in itself would run the parser out of stack, so a
source holding one is refused before the parser reads it, as an `openapi/cyclic-ref` error, and
compiles to no Document; so is an overlay's patched tree. A document an external reference reads
that holds one fails each reference naming it instead, as it fails the source's other refusals
([`source-budgets`](#source-budgets)): each is an `openapi/unresolved-ref` error saying why, and the
rest of the document lowers. A loop of Reference Objects is found and reported the same way, its
kind named in the report (`each a request body, refer only to each other by $ref`), and neither its
members nor what leads into it lower or draw a report of their own. The report names the loop's
members, says they refer only to each other (for schemas, `by $ref or by an allOf of $refs alone`),
so none of them constrains a value or defines one, and says to give one of them a definition of its
own: for a schema, a type, properties or another constraint. A pointer whose read passes a reference object whose own read needs the first, as
`A: {$ref: '#/components/responses/B/headers/H'}` beside
`B: {$ref: '#/components/responses/A/headers/H'}`, is no loop but a read no order can make: each
such `$ref` is an `openapi/unresolved-ref` error ([`references`](#references)). A schema reaching
itself through what it declares is recursion, not a cycle ([`recursion`](#recursion)). An alias scan
that aborts on a fault of its own is reported as an `openapi/cycle-scan-failed` warning, and the
compile proceeds.

- Codes: `openapi/cyclic-ref`, `openapi/cycle-scan-failed`
- Tests: `e2e.TestCompile_SchemaRefCycleIsReportedAndStillCompiles`,
  `e2e.TestCompile_CycleIsReportedAtItsLeastMemberInEitherOrder`,
  `e2e.TestCompile_ReentrantPrefixReportsAlikeInBothDeclarationOrders`,
  `e2e.TestCompile_AliasCycleIsRefused`, `load.TestLoad_ADegenerateCycleLoadsAndIsReportedOnce`,
  `e2e.TestCompile_ALoopThroughAnotherDocumentIsReportedOnce`,
  `e2e.TestCompile_ABranchOnALoopIsReportedOnlyAsTheLoop`,
  `load.TestBindingDiags_NamesALoopsMembersByTheirDocument`,
  `reftable.TestBind_ReportsALoopOutsideTheSourceAtItsLeastMember`,
  `reftable.TestBind_ReportsALoopOfDefinitionsAtItsLeastMember`,
  `e2e.TestCompile_MergeChainPastBoundStillCompiles`, `reftable.TestBind_AnswersAlikeInEitherOrder`,
  `e2e.TestReferenceObjects_ALoopIsReportedOnceAtItsLeastMember`,
  `e2e.TestReferenceObjects_AReadNeedingItselfIsUnresolved`,
  `reftable.TestBind_ALoopOfAllOfPureReferencesIsALoop`,
  `e2e.TestKeywordScope_AHopEveryEntryOfWhichIsOnTheCycleIsAHop`,
  `e2e.TestKeywordScope_ACycleComposingAReferenceOffItStaysAComposition`,
  `e2e.TestKeywordScope_AnEntryWritingBesideItsRefIsNoHop`,
  `e2e.TestKeywordScope_ABareRefWritingBesideItOnAHopLoopKeepsWhatItWrites`,
  `e2e.TestKeywordScope_ALoopThroughAHopIsReadByKind`,
  `schema.TestRefinement_ALoopBesideAnEntrySayingNothingIsAReferenceLoop`,
  `schema.TestRefinement_ALoopThroughAHopIsReadByKind`

## 2. The document and what it keeps

### `document-metadata`

`info.title` lowers to `Document.Name` and `info.version` to `Document.Version`, each as written;
`info.contact`, `info.license`, its 3.1 `identifier` included, and `info.termsOfService` to
`Document.Contact`, `Document.License` and `Document.TermsOfService`, each field as written; and
`info.summary`, `info.description` and the root `externalDocs` to the Document's `Docs`
([`docs-and-deprecation`](#docs-and-deprecation)). The document lowers to one `Service`, named by
`info.title` ([`naming`](#naming)).

- Cases: `docs-summary-desc`
- Tests: `docmeta.TestMeta_FullDocumentMetadata`, `openapi.TestCompile_EndToEnd`

### `self-uri`

A 3.2 document's `$self` lowers to its source's `SourceInfo.SelfURI`, as written, a relative one
left unresolved. It is read at every minor: a 3.0 or 3.1 document writing one lowers it the same way
and is reported, as for every construct a later minor added, with an
`openapi/later-version-construct` warning ([`later-version-construct`](#later-version-construct)).

A document's `$self`, resolved against where the document was read, is its base and a name of it,
as OpenAPI 3.2 has it, in the source and in every document a reference reads. Every relative
reference in it, a schema's, a mapping value or a reference object's, is read against it, as under
an `$id`: judged for refusal as written while only a relative `$self` moved the base, and as the URI
it resolves to once an absolute one did. A reference naming the document by its `$self` lands in
it with no read, a security requirement key among them, and a schema whose `$id` names it roots no
resource by that `$id`, so its `$schema` chooses a dialect only where its place makes it a root, as
a Schema Object no other holds is ([`dialect-keywords`](#dialect-keywords)). Another document's
`$self` is declared at its root as an `$id` is. The location the document was read from still
decides what it may reach: a `$self`
never moves a fetched document's reference onto a file, which is an `openapi/unresolved-ref`
error where the reference is written. A `$self` holding a `#` is the rule table's format error at
`#/$self`, and names nothing. So a 3.2 document whose `$self` is an http(s) URL
reads the documents its relative references name from that URL, not from the files beside it; a
`ref-map` option ([`references`](#references)) maps the URL to them.

- Cases: `self-uri`
- Codes: `openapi/later-version-construct`, `openapi/unresolved-ref`
- Tests: `openapi.TestCompile_RecordsSelfURI`,
  `e2e.TestReferenceObjects_ADocumentPartIsReadWhereTheSourceLies`,
  `e2e.TestCompile_ASelfURIIsTheNameOfTheDocumentAndItsBase`,
  `e2e.TestCompile_ARelativeReferenceUnderAnHTTPSelfNamesAURL`,
  `e2e.TestCompile_ASelfURIMovesNoFetchedDocumentOntoAFile`,
  `e2e.TestCompile_ARelativeSelfIsResolvedAgainstWhereTheDocumentWasRead`,
  `e2e.TestCompile_ASelfNamingTheIdentifierOfASchemaRootsNothing`,
  `e2e.TestCompile_ARequirementKeyNamingTheSelfNamesTheSchemeOfTheSource`,
  `e2e.TestCompile_ASelfHoldingAFragmentIsAnErrorAndNamesNothing`,
  `e2e.TestCompile_NothingIsMappedByInference`,
  `e2e.TestCompile_ASourceReadOverTheNetworkReadsNoLocalFile`

### `verbatim-preservation`

A construct a rule keeps verbatim becomes an `Unmodeled` entry
([unmodeled](../ir/unmodeled.md)) on the node or carrier that owns its position, or on the Document
where the rule says no node holds it: keyed `openapi:<keyword>` for a keyword or field, or by
the scoped key the rule names where several objects reach one carrier
([`vendor-extensions`](#vendor-extensions)), under the reason the rule gives, and with a
`Provenance` locating the construct itself rather than the node that carries it.
The entry holds the construct as JSON read off its YAML node as the parser reads it: aliases
followed, `<<` merge keys merged in the parser's order
([`merge-keys`](../parser-library.md#merge-keys)), a mapping key as the text it spells, since the
specification reads every key as a string, and one that is no scalar as the empty string
([`validation`](#validation) reports it), a number in its digits with its YAML base resolved, past
float64's range included, a YAML timestamp in the spelling written, a `!!binary` as its source text,
and a scalar under a tag of the document's own as its text, since that tag claims no kind its text
could contradict. A field a reader finds is found the same way, so one supplied through a merge key
or an alias is kept as a written one is. A key a mapping writes twice is held at the copy the model
reads, the mapping's own last and a merge source's first
([`duplicate-key`](../parser-library.md#duplicate-key)), so a kept value agrees with the typed IR
read beside it, and the rule table warns of the repeat once, at its later copy, as an
`openapi/validation` warning of the class `duplicate-key`: in a value it reads as no
object, an extension's, an undefined key's or an `example`'s, as in an object
([`validation`](#validation)). A node no JSON can hold — `.nan` or `.inf`, a scalar whose text its
tag does not admit, which
[`values`](#values) refuses for the reason given there, invalid UTF-8, an alias that cycles or
expands past the converter's node budget, a merge chain deeper than the reader expands — reaches the
IR in no form, and so does a number past `ir.MaxDecimalExp`, which the reader a lowered value goes
through refuses, so the two never read one scalar as two kinds. It is reported as an
`openapi/unpreservable-construct` error at the construct, and the rule that would have kept it
announces nothing as kept, so no diagnostic claims what the Document does not hold. A vendor
extension that converts to no JSON is [`vendor-extensions`](#vendor-extensions)' instead.

- Cases: `yaml-merge-keys`
- Codes: `openapi/unpreservable-construct`
- Tests: `schema.TestCoDeclaredFamily_UnpreservableIsNotAnnounced`,
  `schema.TestConstraints_ACountPastTheDecimalRangeIsRefused`,
  `schema.TestAllOf_TheBindingCountPastTheDecimalRangeIsRefusedInEveryOrder`,
  `unmodeled.TestValidationOnlyAt_AnUnconvertibleKeywordIsReportedNotKept`,
  `unmodeled.TestRawFromNode_PreservesMergeAndOrderingSemantics`,
  `unmodeled.TestRawFromNode_KeepsTheLastCopyOfARepeatedKey`,
  `annotation.TestScalarRenderers_AgreeOnKind`, `e2e.TestCompile_ARepeatedKeyIsKeptAsItsLastCopy`,
  `e2e.TestCompile_ARepeatedDefaultIsKeptAsItsLastCopy`,
  `e2e.TestCompile_ARepeatedKeyIsReadAsItsLastCopyInEverySpelling`,
  `schemaast.TestSchema_KeyReadsAKeywordAsTheParserDoes`

### `unmodeled-dialect-fields`

A source revision may add a field the bundled parser's model names no member for; OpenAPI 3.2's
`Response.summary`, XML `nodeType`, the nested Encoding fields, a Media Type Object's `description`,
`components/mediaTypes` and a content entry written as a Reference Object are the live set. Such a
field is read off the raw node by a reader of its own, and the object census is *told* which keys
that reader took: the census grades a key by the parser's model, so left alone it keeps a field the
document defines as an undefined key. The reader runs whatever version the document declares, as
[`later-version-construct`](#later-version-construct) requires, so the census never keeps such a
field as undefined.

The census is told what the reader actually took, never a key list by version. A value the parser
would decode as a string goes to its home — `summary` into `Docs.Summary`, `nodeType` into
`XMLHints.NodeType`, a body's Media Type Object's `description` into `Content.Docs` — and is not
also kept verbatim, because one declaration gets one structural
home ([annotations](../ir/annotations.md#one-structural-home-per-declaration)). A value of
another shape, or a non-empty `nodeType` outside the five the specification defines, is kept
verbatim at the key and pointer the census itself uses, under `degraded_lowering`, with an
`openapi/degraded-construct` warning at the field, and the census finds the Unmodeled entry and adds
nothing. A key the raw mapping does not present directly — merged in through `<<` — is not read at
all, so the census still reports it, as an `openapi/unknown-key-unreachable` warning
([`unknown-keys`](#unknown-keys)). An empty or null value is read as unset. A reading with no IR
home is kept under `unimplemented`, with an info `openapi/degraded-construct` at the field: the nested
Encoding fields, and a Media Type Object's `description` at a parameter's or header's content
entry, whose carrier has no docs for the one media type it names. The load phase models
`components/mediaTypes` and each content entry written as a `$ref`, which the parser models as
neither a section nor a reference, and the reference is followed as any other is
([`references`](#references)); each entry no reference reaches is kept
([`unreferenced-components`](#unreferenced-components)). Nothing models the nested Encoding fields.
The binder places each field the rule table gives an object outside a schema that can hold a schema
or a Reference Object, at every minor and whatever the parser's model holds, so a `$ref` written
beneath a nested Encoding Object is bound and reported as any other is, and so is a discriminator's
mapping value there ([`discriminator`](#discriminator)), and a schema one lands on there is built
from the raw YAML, as one an extension holds is.

- Cases: `response-summary-32`, `xml-nodetype-32`, `nested-encoding-32`, `component-media-types-32`
- Codes: `openapi/degraded-construct`, `openapi/unknown-key-unreachable`
- Tests: `operation.TestResponses_SummaryNoReaderTakesIsStillReported`,
  `annotation.TestRead_NodeTypeOnlyADefinedValueIsPlaced`,
  `operation.TestContent_MediaTypeDescriptionReachesItsDocs`,
  `docmeta.TestComponentMediaTypes_AnUnreferencedEntryIsKept`,
  `e2e.TestCompile_AComponentWhoseRefIsNoStringIsKeptAsWritten`

### `unreferenced-components`

A compiler lowers a component where a reference finds it, so an entry no reference reaches lowers
nowhere — no node, no `Unmodeled` entry, no diagnostic — and a declaration the document makes
disappears in silence. Every component section with no registry is therefore kept: each entry no
lowering reached is preserved verbatim at
`Document.Unmodeled["openapi:components/<section>/<name>"]` under `unimplemented`, at the entry's own
pointer, with no diagnostic of its own; a discriminator within a kept entry has its values read as
references, one naming no schema reported as an `openapi/unresolved-ref` error at its entry
([`discriminator`](#discriminator)). The sections are `responses`, `parameters`, `examples`,
`requestBodies`, `headers`, `links`, `callbacks`, `pathItems` and 3.2's `mediaTypes`, which is read
at every version, as [`unmodeled-dialect-fields`](#unmodeled-dialect-fields) reads a field the
parser does not model; `components/schemas` and `components/securitySchemes` are lowered
unconditionally. A section is read as the parser reads it, through `<<` merge keys, so a merged-in
entry is kept under its own name, and an entry whose key is no scalar is left out
([`validation`](#validation) reports the key). An entry whose `$ref` names nothing, a null or a
list among them, which every reader takes for the entry left out ([`references`](#references)), is
kept as the source wrote it, beside the rule table's error at the `$ref`. A key an entry writes that
its object does not define is reported all the same, by the rule table
([`unknown-keys`](#unknown-keys)), and rides inside the kept entry. Where the components merge
through `<<` deeper than the levels a mapping's merges are expanded to (`yamltree.MergeDepthLimit`),
an `openapi/degraded-construct` warning at `components` says so, and an entry past that depth is not
kept.

*Referenced* means a lowering followed a reference to the entry, not that some `$ref` string names
it. The resolution every non-schema reference passes through records each position in the source its
chain lands on, and the retention runs after every other lowering and keeps what that record lacks.
A `$ref` written where nothing follows it — under an `x-` extension, inside an example's literal
value, inside an entry that is itself not lowered — carries nothing of its target into the IR, so
the target is kept; and a reference spelled another way than
its target's key, percent-encoded or naming this document by its file, still reaches the entry it
resolves to, so that entry is not kept beside its lowering. Deciding this from the `$ref` strings
instead would answer both questions by a reading of its own, and wrongly: it drops the first kind of
target in silence and gives the second two homes. The record is written by lowerings that never read
it, so it cannot change their answers or depend on their order.

`unimplemented` rather than a boundary, and no diagnostic: the gap is one the IR can close by finding a
use for the entry, so a promotion pass should read it, and a document that declares a component is
not making a mistake a warning could name. `Reason` is where that decision lives
([unmodeled](../ir/unmodeled.md#reasons)), which is what keeps a promotion pass from mistaking one
for an oversight.

- Cases: `unreferenced-components`, `component-media-types-32`
- Codes: `openapi/degraded-construct`, `openapi/unresolved-ref`
- Tests: `docmeta.TestUnreferencedComponents_ReferenceNothingFollowsKeepsItsTarget`,
  `schema.TestKeptDiscriminator_ResolvesItsValuesWhereverItIsKept`,
  `docmeta.TestUnreferencedComponents_ReadAsTheParserReadsThem`,
  `docmeta.TestUnreferencedComponents_SelfReferenceByFileNameReaches`,
  `docmeta.TestUnreferencedComponents_MergeDepthBoundIsReported`,
  `docmeta.TestComponentMediaTypes_AnUnreferencedEntryIsKept`,
  `e2e.TestCompile_AComponentWhoseRefIsNoStringIsKeptAsWritten`

## 3. Names and values

### `naming`

A name the document spells lowers to `Naming{Source, Canonical}`: the spelling as written, beside
the word sequence [naming](../ir/naming.md) derives from it, at every position that spells one —
`info.title`, a tag, an `operationId`, a parameter, response-header or property name, a component
schema or security scheme key, a scheme a security requirement names, an enum member's value as
text, a 3.2 server `name`, and under `grouping=path-prefix` a first path segment. A name with no
word character (`***`, `>=`, or only variation selectors) keeps its `Source` and has no `Canonical`;
an emitter names it by its characters ([naming](../emitters/refine/naming.md)). A name spelled as
the empty string is minted `Hint: "empty"` and no `Source` rather than passed through (an
`operationId` of `""` is read as absent instead, [`operation-ids`](#operation-ids)), and a
property's wire name stays `""`. A component schema keyed `""` stays in the declared component
namespace at its own pointer (`type/openapi/components/schemas/`, `Anonymous: false`) with that
hint — rather than hoisting anonymously, since a declared component is no hoisted inline type — as
a security scheme keyed `""` stays at `auth/openapi/components/securitySchemes/`. An entity
the document gives no name — an inline schema, a union variant, a response
([`response-conditions`](#response-conditions)), a server with no `name` (its URL's words, else
`server`), the synthesized `default` and `webhooks` groups — carries a `Hint` alone, in the same
word grammar and composed from its position, each half neutralized first so an empty parent gives
`empty_item`, never `_item`. A request body or header that references reach is named for its
declaration, never for whichever reference lowered first: a component's name, a header's own key,
the `operationId` of the operation declaring the body, in this document or another and whether or
not that operation is lowered, or `request` for a body no operation with an `operationId` declares.
A schema is named for the nearest object holding it, so one a parameter, request body or response
holds is named for that object even where the object is kept under an extension and read through a
`$ref`, and a document a `$ref` reads whole as a schema is named for the document (`./Cat.yaml`
names its root `cat_yaml`). A `components/mediaTypes` entry is named by its key, `""` minted as a
component schema's is, and a header of an Encoding Object that another nests through 3.2's
`encoding`, `prefixEncoding` or `itemEncoding` by its key, as any other header is. Every such name
is a function of the documents and the position alone, read where the position is written, so no
lowering order changes it: a union variant, or a composition
branch holding a `$ref`, is named as the position the `$ref` lands on, in whichever document, and
keeps its own name where that names nothing. An inline `allOf` entry is a conjunct of the schema
holding it, so a node built there ([`allof-refinement`](#allof-refinement)) is named as that schema
is. `Aliases` is never set.

A schema whose `title` holds a word character is named by the title's words instead of its
position, wherever the grammar reads a schema: a union branch, `by_name` for
`{title: By Name, …}` where its position gives `variant_0`, ahead of the name a `$ref` beside it
suggests; an inline schema under a property or a role; the schema of a parameter, header, request
body or response; and a document a `$ref` reads whole. The positions beneath it compose from that
name, and the title stays the node's `Docs.Summary`. A schema writing no title takes the one the
inline conjuncts of its `allOf` write between them, each describing the same instance, where they
write one set of words, and none where they write two: a title written beside a branch's `$ref` or
`$dynamicRef` is that branch's own, the schema a `$ref` names lends none, and a branch's own `allOf`
is read through, as [`allof-classification`](#allof-classification) flattens it, the schema's
statement listing the conjuncts: a `$ref` entry lends none, one naming nothing among them, and the
keywords written beside it lend their title as an inline entry's do. A title is read whole, one that is a sentence giving all its
words, and as the parser reads a string, so one under `!!binary` or a local tag names nothing. It
names nothing where the document names the schema by a key: a component schema, and a `$defs` or
`definitions` entry, which retain their keys. It names nothing at an `allOf` entry, named as its
holder, and nothing where its words are a component schema's canonical name in any document read, or
another branch's of the same `oneOf` or `anyOf`, written as its title or as its position
(`variant_2`): the position retains the name it has without the title, so two branches titled alike
are both named by position, whichever is written first. A title is compared with no name a sibling
`$ref` takes from the position it lands on, which the component names cover where it lands on a
component, so a pair meeting elsewhere is the names pass's to report (`pass/name-collision`), since
comparing would resolve every sibling's chain for each branch. A hint composed from a position is
mechanical, while one read from an annotation is a reading, so policy (invariant 6): JSON Schema
declares `title` a label for display, a request body titled with a sentence under
`operationId: createThing` is hinted by its dozen words where its position gives
`create_thing_request`, and editing a title moves the hint. The title-names policy, on by default,
is the Go option `Options.TitleNames`, whose `Disabled` names every anonymous schema by its
position, and the text option `title-names`, which `false` turns off; the title is the node's
`Docs.Summary` either way. A hint read under it is marked no `Inferred`, since a `Hint` with no
`Source` is a suggestion already. A hint changes no ID. A const branch's title is its member's
summary alone ([`string-const-union`](#string-const-union)).

An emitter renders identifiers from these names, an anonymous type's by its [owner
path](../ir/derived-facts.md#owner-paths), so a change to how a name here is derived moves
`IRVersion` ([ir-version](../ir/ir-version.md)), and `testdata/golden/openapi/hint_positions.yaml`
writes the positions within one document that a hint is composed from, one for each way the naming
composes one.

- Cases: `neutral-naming`, `empty-names`, `title-hints`
- Tests: `ids.TestComponentSchema_ClassifiesEveryPointer`,
  `schema.TestEnumMemberIDs_NamesThatCanonicalizeToNothingStillGetIDs`,
  `schema.TestInlinePosition_HintIsTheSameInBothOrders`,
  `operation.TestContent_ASharedBodyOrHeaderIsNamedForItsDeclaration`,
  `schema.TestComponentBody_SubtreeIsNamedByItsDeclaration`,
  `schema.TestUnionVariant_UnderPathsIsNamedAsTheNodeItHolds`,
  `schema.TestUnionVariant_AWholeDocumentIsNamedForIt`, `schemaname.TestAt_NamesASchemaAfterItsOwner`,
  `schemaname.TestAt_NamesABranchAfterItsTarget`, `schemaname.TestAt_NamesAStructureAReferenceReadsInsideRawYAML`,
  `schemaname.TestAt_NamesASchemaByItsTitle`, `schemaname.TestAt_NamesNoSchemaByItsTitleWhereTitlesNameNothing`,
  `schemactx.TestTitleNames_TheZeroValueNamesByTitle`, `e2e.TestTitleNames_DisabledNamesByPosition`,
  `schemaname.TestAt_ATitleNamesAlikeInEitherOrder`,
  `schemaname.TestAt_ATitleNamesAcrossDocuments`, `schemaname.TestTitle_IsTheNameATitleGives`,
  `schemaname.TestAt_NamesAHeaderAnEncodingNests`,
  `e2e.TestGolden_HintPositions`, `e2e.TestCompile_NamesAHeaderSchemaBeneathEveryEncodingByTheHeader`,
  `e2e.TestCompile_EmptySchemaCollidesWithEmpty`

### `values`

A default, `const`, enum member or example lowers to an `ir.Value` read off the YAML node by its
resolved tag alone, as the parser resolves it
([`scalar-resolution`](../parser-library.md#scalar-resolution)) but for a date written with no tag,
which is a string ([`yaml-decoding`](#yaml-decoding)), never by the type the schema
declares ([values](../ir/values.md)): `null`, `bool`, `string`, `list` and `object` (members as the
parser reads them, `<<` merge keys merged in its order
([`merge-keys`](../parser-library.md#merge-keys)), each keyed by its text and a key that is no
scalar by the empty string, an alias followed), a `!!binary` to `bytes`, decoded, and a YAML
timestamp to `string` in the spelling written (`2021-1-1` stays `2021-1-1`, never RFC 3339). A
number is the literal's exact decimal text in `Number`, never a `float64`: a magnitude past float64
or int64 keeps every digit, `.5`, `+5` and `09` take their JSON spellings (`0.5`, `5`, `9`), `_`
separators drop, a YAML integer base resolves (`0644` is `420`, `0x1f` is `31`, `0b1010` is `10`),
and digits, exponent and trailing zeros otherwise stay as written (`10.0`, `1.10e+3`). A plain
scalar that YAML resolves to a string only because it is past float64's range is still the number
it spells, never its text: a decimal literal a `DecimalLiteral` holds (its exponent within
`ir.MaxDecimalExp`) is that number, and one past that exponent is a number no `Value` holds, as the
same literal tagged `!!float` is. A quoted one stays a string. A value no `Value` holds — `.inf` or
`.nan`, a number past `ir.MaxDecimalExp`, a `!!binary` that is not base64, a scalar whose text its
tag does not admit (`!!null abc`, `!!timestamp soon`), a tag the compiler does not lower (`!acme`), a
key a mapping or a mapping merged into it writes twice, a merge chain deeper than the reader
expands, nesting past the reader's depth bound — is not coerced: an example is dropped with an
`openapi/degraded-construct` warning at its position, a default with an `openapi/unlowered-construct`
warning at its own `default`, in whichever document and once however many carriers read it, each of
which then takes none, and a `const` or an enum member is [`enum-const`](#enum-const)'s. A scalar whose text its tag does not admit is refused rather than
read as its text, since its tag says what kind of value it is, YAML's own decoding refuses it, and
its text read as a string would be a value of a kind the source never wrote, where the warning says
what the document got wrong. The number reader is the numeric bounds' as well
([`constraints`](#constraints)). A value kept verbatim instead is
[`verbatim-preservation`](#verbatim-preservation)'s.

- Cases: `defaults`, `yaml-timestamp-scalars`, `numeric-precision`, `yaml-merge-keys`
- Codes: `openapi/degraded-construct`, `openapi/unlowered-construct`
- Tests: `value.TestNumericLiteral_YAMLBases`, `value.TestValueFromNode_Timestamp`,
  `value.TestValueFromNode_Scalars`, `value.TestValueFromNode_ReadsAMappingAsTheParserDoes`,
  `value.TestValueFromNode_RefusesWhatNoObjectHolds`, `value.TestClassify_ReadsEachSpellingOnce`,
  `value.TestClassify_RefusesAPlainNumberPastTheExponentRange`,
  `annotation.TestSchemaExamplesAt_UnconvertibleValueIsReportedNotDropped`,
  `schema.TestUseDefault_ReportsAtTheDefault`, `schema.TestUseDefault_ReportsAHeadersDefaultAtTheDefault`,
  `schema.TestUseDefault_AChainReportsAtTheHopThatSupplied`,
  `operation.TestParams_AnUnconvertibleDefaultIsReportedWhereItIsWritten`

## 4. Schemas: identity, references and annotations

### `schema-registry`

Each entry of `components/schemas` lowers to a node of its own in the type registry, whether or not
anything references it, under a `TypeID` derived from its pointer
(`type/openapi/components/schemas/<name>`, [identity](../ir/identity.md)) and named by its key
([`naming`](#naming)). One whose type is a primitive (`{type: string}`) lowers to a `Scalar` over
that primitive, and one that is only a `$ref` lowers to a `Scalar` alias whose `Base` is its target
([scalars](../ir/scalars.md)). A reference to the entry names that ID.

- Cases: `named-types`, `component-reuse`
- Tests: `ids.TestForPointer_ChoosesTheNamespace`

### `inline-hoisting`

An inline schema whose lowering is a node — a model, an enum, a union, a list, a map, a tuple, or a
scalar a format names ([`string-formats`](#string-formats)) — is hoisted into the registry under an
anonymous `TypeID` derived from its own pointer (`type/anonymous/<pointer>`), with a `Hint` composed
from its position or read from its title ([`naming`](#naming)), and the position holds a `TypeRef`
to it. One whose lowering is a primitive, `{type: string}` with or without bounds beside it, hoists
nothing: the position names the shared primitive, and what it declares beside the type lands on the
property or parameter that carries it ([`constraints`](#constraints)).

- Cases: `inline-types`, `inline-hoist-positions`, `inline-annotations`

### `unreferenced-anonymous-types`

Once every lowering and post-lowering settlement has finished (`allOf` property folds, distributed
unions, `false` branches, and reference-target reservations), the compiler attaches
`UnmodeledEntry.Targets` for every resolved schema `$ref` and kept `discriminator` route written
inside a kept verbatim payload, keyed by its RFC 6901 JSON Pointer inside `Value`, and then runs
seeded pruning over `Document.Types`: starting from the `TypeID`s explicitly recorded as superseded
or dropped during lowering and settlement, it removes every `Anonymous: true` type reachable from
those seeds that is not reachable through typed `TypeID` references from a non-anonymous type or a
reference outside `Document.Types`
([type-graph](../ir/type-graph.md#reachability-of-anonymous-types)).

Pruning is seeded rather than unconditional so `irverify`'s `ir/unreferenced-anonymous-type` check
still catches accidental compiler leaks on OpenAPI output instead of silently deleting them. The
recorded discard sites are: losing property declarations in
[`allof-redeclared-property`](#allof-redeclared-property) folds and distributed unions, catch-all
`additionalProperties` values dropped when closing a model (such as a `false` `allOf` branch),
type-array union wrappers unpacked to their object variant when composed into a model, lowered
headers dropped when a form part's `encoding` entry is kept whole, the tail of a broken
`discriminator` mapping chain lowered solely to report its failing `$ref`, and landings beneath an
unpreservable construct that failed verbatim serialization.
Targets of `$ref` chains inside unreferenced `$defs` or `definitions` entries (for example,
`$defs.A` referencing `$defs.B` when nothing in the API reaches `A`) and inside unreferenced
reusable component sections (`components/{parameters,headers,requestBodies,responses,pathItems,callbacks,mediaTypes}`,
which are never lowered) are never reserved during reference-target reservation rather than minted
and pruned, consistent with [`vocabulary-coverage`](#vocabulary-coverage): reservation seeds its
worklist only from positions actually visited or kept verbatim by lowering, and drains newly
reached positions as promised sub-schemas hoist.

Every entry of `components/schemas` (including one keyed `""`, at
`type/openapi/components/schemas/`) has `Anonymous: false` and is never pruned, and every resolved
`$ref` or `discriminator` route inside a kept `Unmodeled` payload is recorded on
`UnmodeledEntry.Targets` before pruning so its landing and transitive dependencies stay live.

- Tests: `openapi.TestPruneUnreferencedTypes_RemovesOnlySeededUnreachableAnonymousNodes`,
  `openapi.TestPruneUnreferencedTypes_FastPathsAndStoppedWalks`,
  `openapi.TestPruneUnreferencedTypes_ValueCarriers`,
  `openapi.TestAttachUnmodeledTargets_MatchesEveryEntryForm`,
  `schema.TestReserveNodesAtReferenceTargets_SkipsUnreferencedDefs`,
  `schema.TestReserveNodesAtReferenceTargets_DrainsTransitiveRefsFromHoistedDiscriminator`,
  `e2e.TestCompile_RedeclaredPropertyPrunesLosingAnonymousNode`,
  `e2e.TestCompile_UnusedReusableComponentsDoNotReserveDefs`,
  `e2e.TestCompile_PromisedLandingsResolveAfterPruning`,
  `e2e.TestCompile_ExternalKeptRefLandingResolvesAfterPruning`,
  `e2e.TestCompile_CollapsedAllOfAndDiscriminatorTargets`,
  `e2e.TestCompile_UnpackedObjectVariantAndDroppedFormHeadersPrune`,
  `e2e.TestCompile_UnpreservableConstructsStayVerified`

### `recursion`

A schema that reaches itself through `$ref` — directly, through a property, `items`,
`additionalProperties`, a union branch or an inline position, or through another component — lowers
to a `TypeRef` to the ID the schema was registered under before its keywords lowered, so the cycle
lives in the type graph by ID ([design rules](../ir/README.md#design-rules)), whichever declaration
lowers first, with no diagnostic. A chain of `$ref`s that never reaches a node without one
(`A: {$ref: B}`, `B: {$ref: A}`) is not recursion but a cycle with no schema in it, which
[`reference-cycles`](#reference-cycles) reports.

- Cases: `recursive`
- Tests: `schema.TestLower_RecursiveSchemaTerminates`, `treescan.TestAliases_LegalRecursionClean`,
  `e2e.TestCompile_SchemaRefCycleIsReportedAndStillCompiles`
- Status: partly built: an `allOf` that names its own schema, or two schemas that are each other's
  `Base`, lowers to a base chain that returns to where it started with no diagnostic, and a cycle of
  required properties that admits no finite value is reported by nothing (#642).

### `ref-use-site`

The keywords written beside a schema's `$ref`, which 3.1 admits and which are applied the same way in
a 3.0 document, each read in its own document's dialect
([`later-version-construct`](#later-version-construct)), and the annotations each hop of its `$ref`
chain declares, nearest first — documentation, deprecation, redaction, visibility and `default` — merge
onto the property,
parameter or header that references the target, field by field, a keyword the use site writes
winning over the target's ([annotations](../ir/annotations.md#what-a-reference-carries-down)), and by
the same rule at every carrier. Redaction has nothing to win with: `format: password` on either side
asks for it, and no keyword beside the `$ref` withdraws the target's. Nor do `deprecated`,
`readOnly` and `writeOnly`: JSON Schema reads each in force at a location where any occurrence
applying to it is true, and an occurrence `false` as one omitted, so `deprecated: false` beside a
`$ref` to a deprecated target leaves the use deprecated, in the 3.1 spelling and in the `allOf`
decorator spelling alike, whose [fold](../emitters/refine/decorators.md) reads the use deprecated
where any of its annotations is. An extension the promotion
policy maps is read the same way ([`extension-promotion`](#extension-promotion)). Over a target
that lowers to an object alone the keywords beside the `$ref` are a conjunct at a carrier too: the
property, parameter or header names the `Model` over the target, a decorator holding them that the
emitter's [fold](../emitters/refine/decorators.md) carries back onto the carrier. Keywords that only
bind the use ([`use-bound-annotations`](#use-bound-annotations)), `readOnly`, `writeOnly`, `default`
and a `nullable: true` the nullable-inference policy reads, beside the `$ref` or beside an `allOf` of
it, with nothing else but a `$comment`, an anchor or `$defs`, which make no conjunct, make no
decorator there: the carrier names the reference and holds them, as over any other target, so
`{$ref: Obj, readOnly: true}` at a property names `Obj`. Whether a carrier holds the position is
read off where the schema is written, a property a schema lists or a parameter's or a header's
schema, never off the lowering that reaches it, so a `$ref` naming such a position reads the `Model`
over the object the position owns for it, keeping the keywords as a declaration does. At a position that
carries no property, parameter or header — an `allOf` entry, a `oneOf` or `anyOf` branch, an `items`, a
component — the keywords beside the `$ref` are a conjunct of that position, as beside an `allOf` of
the `$ref`: the node the position owns holds them, the `Model` over an object or the alias over
anything else, and in an `allOf` entry they are an inline conjunct of the composition, an entry of
their own at the entry's pointer that writes no reference, as `{allOf: [{$ref: T}, {K}]}` writes
them, so the reference is read, kept and reported once
([models](../ir/models.md#composition-entries)). Constraints are the exception: bounds conjoin rather
than override, so each position keeps the ones it declared and none is copied to a use site
([annotations](../ir/annotations.md#what-a-reference-carries-down)).

A refinement ([`allof-refinement`](#allof-refinement)) is a use of what it names, so a carrier holding
one reads its target by this rule, and one holding a `$ref` to a refinement reads through it, up to 64
refinements, an alias between two spending none of them: what the target declares, what its inline entries lend it
([`allof-inline-residue`](#allof-inline-residue)), then what its own `$ref` declares, nearest first. A
`$ref` that loses the type to a value set narrowing it still speaks, for documentation, deprecation,
visibility and redaction, on the carrier or else on the alias keeping it, and so does one an `enum`
or a `const` beside its `allOf` passes over ([`competing-keywords`](#competing-keywords)), on the node
that lowers to; its examples stay on its node, as any target's do
([`schema-examples`](#schema-examples)). A `default` a `$ref` lends across a conjunct admitting less
than it does counts only where the position takes it, and with no such conjunct it reads as beside
the `$ref`, whatever the target's own type says of it. A `default` written with the value set is the
position's own, in the set or not, as a plain `enum`'s is. A composition of a sole `$ref` holds what
it composes as `Base` and `Mixins`, which lends a carrier nothing, where a conjunct writes what only a
`Model` holds, an entry writes a `$dynamicRef`, or points 2 to 4 of
[`allof-refinement`](#allof-refinement) keep it composing. Any other, such as a decorator
([annotations](../ir/annotations.md#decorators)) or a bound beside the `$ref`, lends a carrier what
the `$ref` would lend written alone, since the visibility and `default` of the use have no other home.

- Cases: `param-ref-inheritance`, `allof-ref-branch-siblings`, `readonly-writeonly`,
  `schema-ref-siblings-30`, `allof-refinement`, `ref-chain-annotations`, `ref-use-bound-keywords`
- Tests: `e2e.TestAnnotationRetention`, `schema.TestModel_RefSiblingDescriptionWins`,
  `e2e.TestRefUseBound_ACarriedUseIsTheReference`, `e2e.TestRefUseBound_AnotherKeywordKeepsTheModel`,
  `e2e.TestRefUseBound_AReferenceToACarriedPositionReadsItInEitherOrder`,
  `schema.TestSchemaExamples_ComponentRefSiblingKeepsThem`,
  `schema.TestRefinement_ACarrierReadsThroughARefinement`,
  `schema.TestUse_ADefaultBesideItsValueSetRemains`,
  `schema.TestUse_ADefaultNoNarrowingExcludesReadsAsBesideARef`,
  `schema.TestUse_ACarrierReadsThroughADecorator`,
  `schema.TestUse_ALoopOfNarrowingEnumsEnds`, `annotation.TestEffectiveDeprecated_AnySchemaDeprecates`,
  `annotation.TestEffectiveVisibility_MapsTheFlagsToLifecycles`,
  `operation.TestParams_RefSchemaUseSiteWinsOverItsReferent`, `schema.TestUseOf_FallsBackToEachHopOfTheChain`,
  `schema.TestUseOf_FallsBackToEachHopAcrossTwoDocuments`, `schema.TestUseOf_AnAliasHopIsNoReadThrough`,
  `schema.TestUseOf_ReadThroughsAreBoundedAndAliasesSpendNone`,
  `schemaast.TestRead_ASplitEntrysRestListsNoReference`,
  `e2e.TestRefConjunction_AnEntrysRefAndKeywordsLowerAsTwoEntries`,
  `e2e.TestRefConjunction_AValueSetBesideAnEntrysRefIsReportedOnce`,
  `e2e.TestRefConjunction_AnEntrysRefIsKeptOnOneNode`, `e2e.TestRefConjunction_AnEntrysRestIsReadInItsDialect`,
  `openapicases.TestCore_SpellingsHoldTheRecord`

### `reference-object-siblings`

A Reference Object's own siblings are the annotations of the use site. OpenAPI lets the entry that
writes a `$ref` carry `summary` and `description` beside it, and the pair describes *that use* of
the referenced object rather than the object. Where the IR has a docs field at the position — a
parameter, a response or error case, a header, an example, a request body, a security scheme, a
body's media type, a link — both are read off the entry and folded over the declaration's docs field
by field, a sibling the entry writes winning and one it omits leaving the declaration's value as it
is. A component that is itself
a `$ref` (an alias) is a use of what it names, so the fold runs along the whole chain from the
declaration outward: an alias's siblings override the declaration's, and a use site's override the
alias's. The fold applies at every version whose parser presents the siblings, which is all of them:
the Reference Object's wrapper is version-independent, and dropping a declared sibling without a
report is the defect the rule fixes. It is a documented departure from OpenAPI's clause that such a
sibling has "no effect" where the referenced object type does not allow one: the IR has a docs field
at each of these positions, keeping it loses nothing, and the alternative is the unreported loss the
clause permitted. OpenAPI 3.0 goes further, admitting no key beside a `$ref` and saying one SHALL be
ignored; there the fold is the 3.1 reading, and each sibling it reads is reported with an
`openapi/later-version-construct` warning ([`later-version-construct`](#later-version-construct)).

Every other key a Reference Object of the chain writes beside its `$ref`, read as the model reads the
mapping, a `<<` included, rides on the node the use lowers to, under
`openapi:reference/<i>/<key>`: `i` is 0 for the use, then counts the aliases the chain passes,
nearest first, so a use and an alias writing one key are two Unmodeled entries. Each is kept
`out_of_scope`, OpenAPI giving it no effect, with its own key's provenance in the document writing
it; the rule table reports it ([`unknown-keys`](#unknown-keys)), and keeping it reports nothing
more. Where the position has no docs field, a callback's and a parameter's or header's content
entry's, the use folds nothing, so the `summary` and `description` each Reference Object writes are
kept the same way, `unimplemented`, each reported as an info `openapi/unmodeled-construct` at its key,
and the Unmodeled entry leaves when a docs field arrives. The Media Type Object's own keys keep
`openapi:content/<mt>/<key>`, which a key of the chain's never shares: a key is read whole, never by
its prefix.

| Use | Node the entries ride on | Scope before `reference/<i>/` | Folds docs |
|---|---|---|---|
| parameter, header | the `ir.Parameter`, the header's `ir.Property` | none | yes |
| request body, response, example | the operation's `Request`, the `ir.Response` or `ir.ErrorCase`, the `ir.Example` | none | yes |
| link | the response's link | none | yes |
| callback | the operation's HTTP binding | `callbacks/<name>/` | no |
| media type of a body | the `ir.Content` | none | yes |
| media type of a parameter's or header's content | the parameter or the header's property | `content/<mt>/` | no |
| security scheme | the `ir.AuthScheme` | none | yes |

A path item's fields beside its `$ref` are its own ([`path-item-ref-fields`](#path-item-ref-fields)).
Rejected: keeping the keys on the Document by the use's coordinate, which nothing on the node leads
to; and one flat `reference/` scope, which would make a use and an alias writing one key one entry.

- Cases: `ref-site-docs`, `later-version-constructs`, `component-media-types-32`, `ref-beside-keys`
- Codes: `openapi/later-version-construct`, `openapi/unmodeled-construct`
- Tests: `operation.TestMediaTypeRef_UseSiteDocsFoldAlongTheChain`,
  `operation.TestMediaTypeRef_DocsAnotherDocumentsAliasWritesArePlacedThere`,
  `operation.TestContent_MediaTypeRefIsFollowed`,
  `operation.TestMediaTypeRef_ABodyFoldsAndAParameterKeepsEachPosition`,
  `operation.TestLinks_UseSiteDocsFoldOverTheDeclaration`, `servicectx.TestBeside_KeysTheUseAndEachAlias`,
  `servicectx.TestBeside_ABareReferenceCostsNothing`, `operation.TestContentDocs_ChainAndDeclarationKeepApart`,
  `operation.TestContentDocs_AKeyIsReadWhole`, `operation.TestCallbacks_AUseKeepsItsDocs`,
  `e2e.TestBeside_AnAliasInAnotherDocumentKeepsItsKeyThere`,
  `e2e.TestBeside_ASecuritySchemeKeepsTheKeysBesideItsRef`,
  `operation.TestMediaTypeRef_ABodyKeepsTheKeysBesideEachRef`,
  `operation.TestMediaTypeRef_ADocKeyNotKeptDrawsNoKeptInfo`

### `use-bound-annotations`

`readOnly` and `writeOnly` lower to the `Visibility` of the property or header that uses the schema
— `readOnly` to `Only: [read, delete, query]`, `writeOnly` to `Only: [create, update]`
([properties](../ir/properties.md#visibility)) — and a schema's `default` to the `Default` of
the property, parameter or header that uses it, never to the type: both bind a *use* of the type,
not the type. One a declaration writes, on a component or any other position that owns a node of its
own, is therefore pushed down to each property, parameter or header referencing it that has a field
for it, as [`ref-use-site`](#ref-use-site) merges them: a `default` with use-site precedence, and
`readOnly` and `writeOnly` in force where either side sets them, and the declaration keeps its
own copy verbatim under `unimplemented`, reported with an info `openapi/degraded-construct` at the
keyword. That copy is what a component nothing references would otherwise lose in silence. A
`default` no `ir.Value` holds is pushed down to no carrier, as [`values`](#values) reports where it
is written, and its info says so. A
position a property, parameter or header carries keeps them on its carrier whichever reaches it
first, the carrier or a `$ref` naming the position: a `$ref` leaves lowering a position to the
declaration that owns it.

- Cases: `defaults`, `readonly-writeonly`, `inline-residue`
- Codes: `openapi/degraded-construct`
- Tests: `e2e.TestAnnotationRetention_OtherDeclarationShapes`,
  `schema.TestPropertyPosition_UseBoundKeywordsStayOutOfTheTypeNode`,
  `e2e.TestCompile_AReferenceLeavesItsTargetToItsOwnerInEitherOrder`

### `docs-and-deprecation`

`summary`, `description` and `externalDocs` lower to `Docs`, and `deprecated: true` to
`Deprecation{}`, on the entity whose object writes them. `Deprecation` is an empty marker: the
keyword states no message, version, date or replacement, which only
[`extension-promotion`](#extension-promotion) can supply, and which can state the deprecation itself
where no keyword does; a replacement the message it supplies names is read too
([`replacement-inference`](#replacement-inference)). An operation, and a
tag on its `TagDef` and on the group it names, take all three; a schema's `title` is the `Summary`,
beside its `description` and `externalDocs`; a response and an error case take `description` and
`summary` ([`response-summary`](#response-summary)); a request
body, a security scheme, a server and a server variable take `description`, an example `summary` and
`description`, and a security scheme `deprecated` (3.2). `info` and the root `externalDocs` make the
Document's one `Docs`, while the Service takes `info.description` alone. A schema's documentation
lands on the node its position owns; where the position owns none (a shared primitive, a `$ref`), it
lands on the property, parameter or header that carries it, the referent's under the use site's
field by field ([`ref-use-site`](#ref-use-site)). A parameter's or header's own `description` wins
over its schema's. `deprecated: true` on a parameter or header and on its schema each deprecate it,
neither one's `false` clearing the other. A request body's `description` lands on its Payload
([`request-body`](#request-body)), and a response's payload states no docs of its own. OpenAPI has
no syntax for naming a type in prose, so a `description` is kept as written and no span of it is
marked ([references in prose](../ir/annotations.md#references-in-prose)).

- Cases: `docs-summary-desc`, `deprecation`
- Tests: `operation.TestOperation_DeprecatedIsCarried`,
  `operation.TestHeaders_DeprecationUnionsWithTheSchema`,
  `operation.TestContent_RequestBodyDocsReachThePayload`,
  `e2e.TestDocs_TextShapedLikeAReferenceStaysText`

### `replacement-inference`

The replacement policy, `Options.ReplacementInference` and the text option `replacement-inference`
([`policies`](#policies)), reads what a deprecation's message names as its replacement into
`Deprecation.ReplacedBy` ([replacements](../ir/annotations.md#replacements)). It reads the message
[`extension-promotion`](#extension-promotion) fills on three classes of deprecated node, each where
no key the promotion maps to `deprecation.replacedBy` is written beside it, and reports a message
naming a replacement it cannot decide as an info `openapi/ambiguous-replacement`:

1. An operation's message names an operation by its route: a word that is a method an operation of
   the document is bound with, a backtick or a parenthesis before it aside, then, after white
   space, a path starting `/`, in a code span or out of one, up to white space or a backtick. So
   `` Use `POST /v2/zones` instead. ``, ``the GET `/v2/zones` endpoint`` and
   `Use GET /v2/zones before 2026-11-28.` each name a route. A route names the operation whose
   binding has that method and that path template as written, or, naming none, with the
   punctuation a sentence puts after a path (`.`, `,`, `;`, `:`, `!`, `?`, `)`) cut from its end.
2. A parameter's message names, in each code span, a parameter of its operation, as a replacement
   key names one: `<in>.<name>`, or a name one parameter carries.
3. A model member's message names, in each code span, a member of its model by name, a member the
   model's composition flattens in among them, as a replacement key names one.

A code span is read as CommonMark reads one. A name is read only where a phrase introduces it as a
replacement, within one sentence, its words compared in lower case, in one forward pass over the
message:

| Part | Rule |
|---|---|
| cue | `use`, with nothing before it in its sentence but words ending in `please`, `should`, `must` or `instead` (a comma after one aside); or `renamed to`, `replaced by`, `replaced with`, `superseded by`, `in favor of`, `in favour of`, anywhere in the sentence |
| negation | none of `not`, `never`, `no`, `cannot`, or a word ending `n't`, before the cue in its sentence |
| filler | then at most `the`, `a`, `an`, `new`, and an opening `(` or quote; a route's method word outside its code span belongs to the name |
| name | a route for an operation, a code span for a parameter or a member |
| more names | each joined to the one before by `,`, `and` or `or` alone |
| sentence end | `.`, `!`, `?` or `;` followed by white space or the end, or a blank line, none inside a name |

So ``Use `a`, `b` or `c`.`` names three, ``Do not use `b`; use `a`.`` and ``Use `a` instead of `b`.``
name `a` alone, and ``Unlike `GET /v0/zones`, this pages.``, ``Formerly `b`.``,
``If you use `c`, set `d`.``, ``You may use `c`.``, ``Deprecated: use `c`.`` and
``This was not replaced by `c`.`` name none. A name no phrase introduces is neither read nor
reported. The policy's trigger is a message introducing an entity of the node's class other than
the node: one introducing none, or the node alone, fills nothing and is not reported, since prose
naming something else is no defect. Where it introduces one, the names fill the field all or none,
the node itself passed over and a repeat kept once: a name naming no entity, or several, leaves the
field unset, reported at the node, quoting the first such name. The message keeps its prose either
way. The reading runs once the document is whole, as a replacement may be declared after what it
replaces. A Markdown link's title is display text and its URL a page of documentation, neither
naming an entity the document holds, so a link is never read; nor is a header's, a schema's or a
security scheme's message, where no measured document names a replacement such a scope resolves.
On the golden spec
(spec @86556f6f), of the 217 operations whose deprecation carries a message, 25 name a route the
document declares, 16 in a code span and 9 beside one, and take it; 10 name a path relative to the
prefix the document mounts it under, which names no route as written, and 146 a link, and take
nothing; 2 parameters and 32 members take the sibling a code span names. Each of the 59 is the
replacement its message tells a caller to use, and no message is reported.

- Cases: `replacement-inference`
- Codes: `openapi/ambiguous-replacement`
- Tests: `deprecation.TestMessage_AnOperationsNamesItsReplacementByRoute`,
  `deprecation.TestMessage_ARouteTwoOperationsShareNamesNone`,
  `deprecation.TestMessage_AMembersAndAParametersNameSiblingsInCode`,
  `deprecation.TestMessage_ANameTwoParametersCarryIsReported`,
  `deprecation.TestMessage_YieldsToWhatTheDocumentSays`,
  `deprecation.TestCodeSpans_ReadsCommonMarksSpans`,
  `deprecation.TestMessage_ReadsOnlyIntroducedNames`, `deprecation.TestMessage_ReadsEachCueAndNoNearMiss`,
  `deprecation.TestMessage_CostsItsLength`, `deprecation.TestMessage_UseOpensItsSentence`,
  `e2e.TestConventions_DeclarationOrderChangesNothing`, `e2e.TestConventions_DisabledFillsNothing`
- Status: open: a `use` after a colon, a parenthesis or a dash is no cue, so
  ``Deprecated: use `b` instead.``, which `main` read, names nothing (#1956).

### `disjoint-visibility`

A field both `readOnly` and `writeOnly` — on one schema, across a `$ref` whose site sets one flag
and referent the other, or on inline `allOf` entries that redeclare it — admits no lifecycle. It
lowers as declared, to `Visibility{None: true}`
([properties](../ir/properties.md#visibility)), and is reported once, as an
`openapi/disjoint-visibility` warning at the invisible property or at the schema of the invisible
header, or for `allOf` where redeclarations empty the set and none of them is invisible on its own:
one that is, as a schema writing both flags or a part whose own fold emptied the set, is reported by
its own reader, so an entry repeating a field already invisible reports nothing more, in either
order of the entries. That report sits at the first written of the declarations writing
`readOnly: true` or `writeOnly: true`, in the document listed first and then at the pointer written
first ([`allof-redeclared-property`](#allof-redeclared-property)), and its message names each of
them by its pointer in that order, so the order of the entries decides neither. It is not a
conflicting redeclaration ([`allof-redeclared-property`](#allof-redeclared-property)), which chooses
one declaration over another, nor a degraded construct: `None` states the
intersection exactly, and the warning says only that no request or response can carry the field. A
flag set `false` states nothing. A pair written where no `Visibility` can land — an `items` schema,
a parameter's schema — is kept verbatim and not reported
([`parameter-schema-keywords`](#parameter-schema-keywords)); a component's is reported at each
property that references it.

- Cases: `readonly-writeonly`
- Codes: `openapi/disjoint-visibility`
- Tests: `schema.TestModel_ReadOnlyAndWriteOnlyTogetherAreVisibleNowhere`,
  `e2e.TestAllOfVisibilityMerge_DisjointRestrictionsAreInvisibleNotAConflict`,
  `merge.TestFold_AlreadyInvisibleVisibilityIsNotReAnnounced`,
  `openapi.TestFoldReports_DisjointVisibilitySitsAtTheFirstWrittenRestriction`

### `nullable`

Whether a position admits null is a question about its whole schema, since JSON Schema conjoins
keywords, and the answer lowers to `TypeRef.Nullable` on the reference that names the position's
type — a property's, a parameter's, a list's element, a union variant — never to a node of its own
([type-graph](../ir/type-graph.md#type-references)). A schema admits null where its `type`
names `null`, and only where the keywords beside agree: an `enum` admits null only where it lists
`null`, which then names no member, so a non-empty `enum` listing `null` admits it with no `type`
beside it, and one not listing it takes a `type: [string, "null"]` back out; an `allOf` admits null
only where every conjunct does, the null sitting on the reference that names the composition rather
than on its `Base` or a `Mixin`; a `$ref` admits it only where the keywords beside it and what it
lands on both do, read one hop at a time so that an alias's own keywords count, and so does a
`$dynamicRef` or `$recursiveRef` the position expands, by its target; a union admits it where a
branch does and takes it away where none does, its null on the reference where a branch written in
place admits null alone ([`union-null-variant`](#union-null-variant)), and on a variant's reference
where another branch admits it, which a union collapsing to that one variant holds on the reference
(declared where the variant declares it). Each schema has one such answer, read once a run from its
own keywords, in the dialect of the document holding it, and the answers of the schemas it reads, in
dependency order, a cycle resolved whole as the null it admits, and no depth cuts it, so a chain of
`allOf`s to null admits null at every level. That is its first stage. In the second, once it is
resolved, what the union its conjunction chooses says of null beyond its branches is read into it,
from answers the first stage resolved alone: a null branch the policy lifts for the whole schema, a
`oneOf` refusing a null two of its branches leave in ([`union-null-only`](#union-null-only)), and a
union of value sets the rest intersects as the flat `enum` of its members does
([`union-beside-structure`](#union-beside-structure)), so the answer is the same whichever schema
asks first. Whether a property must be present is `Property.Required`, apart from this
([properties](../ir/properties.md)), so required and nullable make four distinct lowerings. A union
of one branch and `null` collapses to a nullable reference
([`union-null-variant`](#union-null-variant)).

OpenAPI 3.0's `nullable: true` adds `null` to the `type` written in the same Schema Object, as
`type: [T, "null"]` does from 3.1, and then conjoins as that does: 3.0.3 and 3.0.4 state it, as a
clarification of every 3.0 release. With no `type` beside it, it has no effect, and 3.1 removed the
keyword. Documents written to 3.0.0's looser wording, or carried to 3.1, still
use it to say that a schema admits null, and write `{$ref: T, type: [object, "null"]}` for the
nullable reference that `{$ref: T, nullable: true}` was meant to be. So the nullable-inference
policy, on by default, reads such a null as widening what it is written on rather than conjoining
with it. Where the conjunction a schema writes, its own keywords and its inline `allOf` entries,
holds exactly one reference, and its other objects admit null together, each read with its own
`nullable: true` admitting null for its type, as OpenAPI 3.0.3 applies it, a `const` or `enum`
beside it conjoining as another object's does, they make it that reference or null, whichever
object writes the null, in every spelling: `{$ref: T, K}`, `{allOf: [{$ref: T}], K}`,
`{allOf: [{$ref: T}, {K}]}` and `{$ref: T, allOf: [{K}]}` alike. Another object excluding null, a
union, or a `properties`, `items`, `prefixItems`, `additionalProperties` or `patternProperties`
that any object of the conjunction writes, the position's own included, conjoins with the
reference and widens nothing, and so do two references; notes, extensions and bounds beside it stop
nothing. The one reference may be a dynamic reference the position expands. A `type: "null"`, a
`const: null` or an `enum: [null]` beside the one reference, on any object of the conjunction, is
then that nullable reference, the keyword said by it and kept nowhere, where what the reference
lands on admits no null; beside a target admitting null it narrows the target to null, as written,
and the position is the null type keeping the reference. A `nullable: true` beside a
reference the policy widens nothing by, which then admits no null, is reported as a warning
`openapi/nullable-not-applied` at the keyword, since the null its author wrote reaches no reference,
naming by its path from the position each conjunct excluding null, a `$ref` with the target it
names and any other by the keyword that excludes it, and the reference left without a null. In 3.1
and 3.2 (where the dialect does not define `nullable`), an unwidened `nullable: true` is kept
verbatim under `openapi:nullable` (`out_of_scope`), reported by `openapi/nullable-not-applied` (not
`openapi/unknown-schema-keyword`) with its fate and remedy (`type: [..., "null"]` or `anyOf` with
`{type: "null"}`); in 3.0 nothing keeps it and the warning suggests making the referenced schema
nullable. It says nothing of the instance, as `nullable: false` does
([`null-keywords`](#null-keywords)), so an `allOf` of one `$ref` beside it is the `$ref` alone
([`allof-classification`](#allof-classification)). Where the conjunction holds no reference, a
`nullable: true` any object of it writes, the schema itself or an inline `allOf` entry, admits null
for the whole conjunction, whatever else it says, a union none of whose branches admits null among
it, as the flat spelling writing them in one object does
([`allof-inline-residue`](#allof-inline-residue)). Where no branch of that union shares a value with
the rest, the position admits that null alone, the closed `Enum` with no member keeping the union,
and its dead branches draw one `openapi/unsatisfiable-schema` at the union's keyword, the position
none. Where no branch lives beside a rest excluding null, the policy lifts a null branch's null
for the whole schema, which then admits that null alone, as every reference to it does, the info
at the branch ([`union-beside-structure`](#union-beside-structure)). A `type` without `null`
beside a `$ref` still
narrows what it lands on, and a `type: [T, "null"]` on a conjunct of an `allOf` holding no reference
conjoins with the rest. A reference whose null only that reading admits names `nullable-inference` in
`TypeRef.Inferred` (invariant 6), so `Nullable` with no marker is the declared reading, and each
such null is reported once as an info `openapi/inferred-nullable`, at the `nullable` keyword or, for
keywords beside a `$ref`, at the object that writes them, saying why its version does not admit it,
naming what it is written beside: the type it lacks, an `enum`, a `const`, a union by its keyword,
an `allOf` entry, or the `$ref`, whatever references its schema. The policy is the Go option `Options.NullableInference`, whose
`Disabled` reads the keywords only as their version defines them, and the text option
`nullable-inference`, which `false` turns off. A `nullable` in a 3.1 or 3.2 schema that the policy
does not read is a keyword its dialect does not define, kept verbatim under `openapi:nullable`
(`out_of_scope`) with an info `openapi/unknown-schema-keyword`, where [`unknown-keys`](#unknown-keys)
keeps a keyword the schema model does not name: every one with the policy off, and with it on every
one that is not the boolean `true`, a `false` among them, wherever it is written, beside a `$ref`
included (an unwidened `nullable: true` with the policy on is kept under the same key and reported
by `openapi/nullable-not-applied` alone, as above). Written on an inline `allOf` entry it is kept under its own key as beside the `allOf`
([`allof-inline-residue`](#allof-inline-residue)), and on a union's null branch it keeps the branch
whole, as the policy off does, since no fold reads it. Under either policy only the boolean `true` states a
null: a `nullable` holding a string states none at any version, a YAML 1.1 truth word the parser
decodes as true, such as `"yes"` or a plain `on`, among them, and neither does any other value that
is no boolean. A `null` written for `nullable` is the keyword left out
([`null-keywords`](#null-keywords)).

Whether a 3.0 `nullable: true` has an effect is a fact of the specification, not of the policy: with
no `type` written in the same Schema Object, a `type` written `null` being none, it has none, beside
an `allOf`, `oneOf`, `anyOf` or `enum` too, and is reported as an `openapi/validation` warning of the
class `no-effect`, at the keyword ([`validation`](#validation)), under either policy.
With the policy on, its info sits at the same pointer. With the policy off nothing keeps it:
`TypeRef.Nullable` holds its declared reading, `false`, and the warning is its record. Beside a
`$ref` the keyword is a later minor's construct, warned of as one
([`later-version-construct`](#later-version-construct)), so it draws no second warning there.

- Cases: `nullable-30`, `nullable-31-ref`, `nullable-enum-31`, `nullability-four-states`,
  `nullability-conjunction`, `nullable-keyword-30`, `nullable-keyword-31`
- Codes: `openapi/inferred-nullable`, `openapi/nullable-not-applied`, `openapi/unknown-schema-keyword`,
  `openapi/validation`
- Tests: `schema.TestSchemaRef_NullableNormalization`,
  `schema.TestNullableInference_EachShapeReadsByItsVersion`,
  `e2e.TestNullableInference_AKeywordIsReportedOnceAtItself`,
  `e2e.TestNullableInference_DisabledKeepsWhatTheDialectDoesNotDefine`,
  `e2e.TestSchemaRefSiblings_ReadInTheDeclaredDialect`,
  `e2e.TestNullableInference_ACompositionKeepsTheMarker`,
  `merge.TestIntersectNull_TheMarkerFollowsTheBit`,
  `schema.TestNullableInference_AnEntryWidensTheAllOfHoldingIt`,
  `specrules.TestCheck_NullableAppliesBesideAType`,
  `e2e.TestNullableInference_ANullableWithNoTypeIsWarnedOfUnderEitherPolicy`,
  `schema.TestNullableInference_OnlyABooleanStatesNull`,
  `schema.TestNullableTrue_PastTheMergeBoundOnlyAListedKeyStates`,
  `e2e.TestNullable_AValueThePolicyDoesNotReadIsKeptAtOpenAPI31`,
  `e2e.TestNullable_AValueNoPolicyReadsIsKeptOnANullBranch`,
  `e2e.TestNullable_OpenAPI30KeepsNoValueAsAnUnknownKeyword`,
  `e2e.TestNullAnswer_AChainOfAllOfReferencesToNullAdmitsItAtEveryLink`,
  `e2e.TestNullAnswer_ACycleKeepsTheNullItAdmits`,
  `e2e.TestNullAnswer_OneUnionAdmittingNoNullTakesItAway`,
  `e2e.TestNullAnswer_ANullableBesideAUnionAdmittingNoNullIsInferred`,
  `e2e.TestNullAnswer_ThePolicyWidensAReferenceAlikeInEverySpelling`,
  `e2e.TestNullAnswer_AValueKeywordOfNullAloneBesideAReferenceIsTheNullableReference`,
  `e2e.TestNullAnswer_TheIdiomIsTheAnswersWidening`,
  `e2e.TestNullAnswer_ThePolicyWidensNothingBesideAUnionOrStructure`,
  `e2e.TestNullAnswer_ANullableBesideAReferenceAndAUnionIsNotWidened`,
  `e2e.TestNullAnswer_AnExpandedDynamicRefReadsItsTargetsNull`,
  `e2e.TestNullAnswer_EachSchemasNullableIsReadInItsOwnDocumentsDialect`,
  `e2e.TestNullAnswer_AScalarsBaseIsWhatItsSchemaAdmitsInEverySpelling`,
  `e2e.TestCompile_AUnionAndARestShareNullOnlyWhereBothAdmitIt`,
  `schema.TestNullable_AUnionBesideAPolicyNullPairLeavesThatNullAlone`,
  `schema.TestNullAnswer_ReadsGrowLinearlyWithTheSchemasRead`,
  `schema.TestNullableInference_WhyNamesTheUnionOrEntryTheNullIsBeside`,
  `schema.TestNullableInference_ANullableBesideAReferenceItWidensNothingIsReported`,
  `schema.TestAllOf_ANullableSayingNothingLeavesTheUseOfOneRef`

### `schema-examples`

A schema's `example`, then each entry of its `examples` in order, lowers to `Examples`, one
`Example` apiece holding the value ([`values`](#values)), on the node the position owns or, where it
owns none, on the property that carries it. An example written beside a `$ref` describes the
position, not the referent, whose own examples stay on its node. A value no `Value` holds is dropped
with an `openapi/degraded-construct` warning at it.

- Cases: `examples`
- Codes: `openapi/degraded-construct`
- Tests: `annotation.TestSchemaExamplesAt_ReadsBothKeywordsInOrder`,
  `schema.TestSchemaExamples_ComponentRefSiblingKeepsThem`

### `xml-hints`

A schema's `xml` object lowers to `XMLHints` on the node the position owns, or, where it owns none,
on the property that carries it, the property's hints its own beside its type's
([constraints](../ir/constraints.md)): `name`, `namespace`, `prefix`, `attribute` and `wrapped`
as written, a declared `false` included, and 3.2's `nodeType`
([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)). An `attribute` flag that a `nodeType`
beside it contradicts, which 3.2 forbids, is kept verbatim under `openapi:xml/attribute`
(`degraded_lowering`) with an `openapi/degraded-construct` warning at it, and the `nodeType` is
placed alone. The object's `x-*` extensions are kept as `openapi:xml/x-*`
([`vendor-extensions`](#vendor-extensions)), and the hints of a parameter's schema, which
`ir.Parameter` has no field for, are [`parameter-schema-keywords`](#parameter-schema-keywords)'.

- Cases: `xml-hints`, `xml-nodetype-32`
- Codes: `openapi/degraded-construct`
- Tests: `annotation.TestXMLHints_ReadsEveryFieldDirectly`, `schema.TestModel_PropertyXML`

## 5. Schemas: composition, unions and enumerations

### `allof-classification`

An `allOf` whose kinds are an object alone lowers to the composing `Model`'s `Base` and `Mixins`
([models](../ir/models.md#composition)); any other is [`allof-refinement`](#allof-refinement)'s.
An `allOf` of one `$ref` saying nothing else is neither: where its other entries and the schema
writing it state nothing of the instance (an empty schema, `true`, a comment, an anchor, `$defs`, a
keyword left out or written at the value equating with its absence,
[`null-keywords`](#null-keywords), a `type` naming exactly the kinds `T` declares, null aside, which
narrows nothing `T` admits), `{allOf: [{$ref: T}]}` admits exactly what `T` does, whatever that is,
so it is the reference, hoisting no node, and a carrier reads the target's documentation as through
a bare `$ref` ([`ref-use-site`](#ref-use-site)): over `false` it names `false`'s node, and a reference naming no
schema lowers to the top type with its one `openapi/unresolved-ref`, read or not. A loop of such
`allOf`s, as `LA: {allOf: [{$ref: LB}]}` beside `LB: {allOf: [{$ref: LA}]}`, is a loop of
references ([`reference-cycles`](#reference-cycles)): each member is the top type with no Unmodeled
entry, and the loop draws one `openapi/cyclic-ref` error, so `morphic compile` exits 1. One past the
bounds of [`allof-refinement`](#allof-refinement) is the reference too, as those bounds stop only
what the choice compares, and this one compares nothing. A component, or a position a `$ref` names,
still owns a node: over an object alone the `Model` whose `Base` is that object, in this spelling
and the bare `$ref`'s; over any other target, one admitting null, which a `Base` does not carry, or
a reference no node answers, the `Scalar` alias. A `$ref` entry composes only where the schema it
lands on lowers to an object alone, null aside, to the union of a `type` list holding an object,
whose object variant it composes (below), or where it names no schema, as a cycle of `$ref`s writing
nothing else does: the sole such entry becomes `Base`, and of several, of those to a schema taking
part in a discriminator hierarchy (one declaring a `discriminator`, or composing through `allOf`, at
any depth, a schema that does, the ancestors [`discriminator-value`](#discriminator-value) reads a
tag off), one whose hierarchy's mapping names the composing schema before one whose does not, then
the one whose reference text is the least. Every other such `$ref` entry becomes a `Mixin`, so a
schema composing a subtype of a discriminated base beside another `$ref` is a subtype of that base
too. A `$ref` entry whose target
admits every kind, or another kind than an object, composes nothing, so no `Model` names a base or a
mixin known to be no object: its reference is kept under `openapi:$ref`, or `openapi:$ref/<i>` by
reference text where several are kept, a failed one's among them (`degraded_lowering`), with an
info `openapi/degraded-construct` at the entry, and its target still lowers. What such an entry
writes beside its `$ref` is a conjunct of its own, kept by keyword as an inline entry's is. A
composition holds one only where its kinds are an object alone; where the conjuncts' kinds share
none, as `{allOf: [{$ref: List}], type: object}` over an array, the position is the bottom of
[`allof-refinement`](#allof-refinement), point 4, keeping the `$ref`. A `$ref` entry naming no
schema composes nothing either, and is kept under `openapi:$ref`
([`allof-inline-residue`](#allof-inline-residue)). The choice reads the source, so no declaration
order decides it, and a field redeclared as several models composes them as such an `allOf` does
([`allof-redeclared-property`](#allof-redeclared-property)), reading the hierarchy off the
discriminator a model or a union holds and each model's supertypes. An inline entry merges into the
composing model's own `Properties`, each property keeping its own provenance
([`allof-inline-residue`](#allof-inline-residue),
[`allof-redeclared-property`](#allof-redeclared-property)). So every `$ref` entry stays composed and
a declaration a fold drops stays kept, while what a declaration folded into a field adds lands on
the field without its source. A `$ref` entry naming a union of objects is no exception: the union is
the `Base` or a `Mixin`, never distributed over its variants as one written beside the `allOf` is
([models](../ir/models.md#a-union-a-composition-names)). One naming a schema whose `type` list holds
an object and another kind composes that list's object variant, the one node of that kind its union
holds, lying at `…/type/<n>`: `Cat: {allOf: [{$ref: Pet}, {type: object, …}]}` over
`Pet: {type: [object, string], properties: …}` has the variant as its `Base`, so it inherits what
`Pet` declares of an object and holds the tag `Pet`'s discriminator gives it. A union a `oneOf` or
`anyOf` writes is not unpacked: it may hold several objects, or none a model is, so one admitting
another kind is kept as above. The list is read only where the entry's `$ref` lands: one landing on
another `$ref` to `Pet`, as `{$ref: Chain}` over `Chain: {$ref: Pet}` does, is kept as above too.

`allOf` is associative, so an inline entry writing a non-empty `allOf` is flattened into the
enclosing list before the entries are classified: its own entries take its place, in source order
and depth first, each keeping the pointer it was written at, and its `properties` and `required`
merge after them, as a composing schema's own merge after its entries'. So `allOf: [{allOf: [A,
B]}]` classifies as `allOf: [A, B]`, and nothing is reported. Whatever else the entry writes that
the merge does not consume is kept beside the composition, as what a flattened entry keeps
([`allof-inline-residue`](#allof-inline-residue)), so `{unevaluatedProperties: false, allOf: [A,
B]}` composes `A` and `B` and is also kept whole, for its unevaluated keyword. Flattening stops 32 levels down: an entry nested inside
32 flattened entries is not flattened itself, so its `allOf` is among what the entry keeps, and it
is reported as nested past the flattening depth of 32. This is not the flattening the
[design rules](../ir/README.md#design-rules) leave to emitters: every `$ref` entry still composes as
a `Base` or `Mixin`, and all that goes is a grouping no instance can observe, which an inline entry
owns no node to keep ([`allof-inline-residue`](#allof-inline-residue)).

- Cases: `allof-inheritance`, `allof-mixins`, `allof-inline-merge`, `allof-nested-inline`
- Codes: `openapi/degraded-construct`
- Tests: `schema.TestAllOf_ANullableSayingNothingLeavesTheUseOfOneRef`,
  `e2e.TestRestatedConjunct_ATypeSayingMoreIsAConjunct`,
  `schema.TestAllOf_DiscriminatorHierarchy`, `schema.TestAllOf_SoleRefBecomesBase`,
  `schema.TestComponent_AnAllOfOfOneRefOverAnObjectIsTheModelThatOwnsIt`,
  `e2e.TestRefConjunction_AnAllOfOfOneRefHoistsNoNode`,
  `e2e.TestRefConjunction_AComponentOverAnObjectIsTheModelThatOwnsIt`,
  `e2e.TestRefConjunction_ACarrierOfAnAllOfOfOneRefReadsItsTargetsDocs`,
  `e2e.TestRefConjunction_AUseSayingNothingMoreIsTheBareRefOverAnyTarget`,
  `e2e.TestRefConjunction_AnAllOfOfOneRefToFalseIsTheReference`,
  `e2e.TestRefConjunction_TwoBasesInADiscriminatorHierarchyChooseTheLeastReference`,
  `e2e.TestAllOfCompose_ObjectsAloneStayAModel`, `e2e.TestAllOfCompose_ABaseThatIsNoModelIsKeptNotComposed`,
  `e2e.TestAllOfCompose_ConjunctsNoInstanceSatisfiesNameNoPlainBase`,
  `e2e.TestAllOfCompose_ASubtypeOfATypeListComposesItsObjectVariant`,
  `e2e.TestAllOfCompose_AMemberTheVariantAndTheSubtypeDeclareFolds`,
  `e2e.TestAllOfCompose_OnlyATypeListsObjectVariantIsComposed`,
  `schema.TestLower_ATypeArrayKeepsItsDiscriminatorOnTheUnion`,
  `schema.TestAllOf_NestedInlineWrapperFlattens`, `schema.TestAllOf_NestedWrapperBaseSelection`,
  `schema.TestAllOfEntries_DepthCapKeepsWrapperVerbatim`,
  `schema.TestAllOfEntries_DepthCapNamesWhatElseTheWrapperWrites`,
  `schema.TestAllOf_NestedWrapperWithUnreadKeywordsKeptVerbatim`, `schema.TestAllOf_NestedLowersAsFlat`,
  `schema.TestAllOf_AUnionItNamesComposesAsWritten`, `schema.TestAllOf_ARefToAHierarchyMemberIsTheBase`,
  `merge.TestFold_RedeclaredModelsCompose`, `e2e.TestCompile_SharedCompositionAncestorsDoNotAmplify`,
  `openapicases.TestCore_SpellingsHoldTheRecord`
- Status: partly built: a field redeclared as a hierarchy member that lowers to a `Union` holding no
  discriminator takes it as a `Mixin` where a written `allOf` takes it as its `Base` (#1901).

### `allof-refinement`

An `allOf` is a composition where the kinds the position lowers to, null aside, are an object
alone and no conjunct states a value set, which is chosen first (below), or is a union alone
(below), the keywords beside the `allOf` being a conjunct as much as an entry is, and where its
marker is the kind-inference policy's where that reading is inferred
([`shape-applicator`](#shape-applicator)). Those kinds are what the conjuncts declare together, or,
where nothing declares one, what their shape keywords imply, so
`{allOf: [{$ref: E}], description: d}` over `E: {items: …}` is a use of the list the policy reads
`E` as. A `Model` anywhere else asserts an object the source rules out:
`{allOf: [{type: integer}, {type: integer, format: int32}]}` would reach a consumer as an object
with no fields, where it means `int32`, and `{allOf: [{$ref: AnyT}], minLength: 3}` over `AnyT: {}`
as one excluding the strings it admits. Any other `allOf` is a *refinement*: one use of the conjunct
that decides it, its *principal*, with what the other conjuncts say read as said of that use. So
`{allOf: [{$ref: T}, {type: string}]}` refines a `T` that may be a string or an object, as the two
together admit no object, `{allOf: [{$ref: AnyT}], minLength: 3}` is a use of `AnyT` holding the
bound, as `{$ref: AnyT, minLength: 3}` is, and `{allOf: [{$ref: Str}], properties: …}` is a use of
`String`, the `properties` only a `Model` holds kept as below. Entries whose keywords speak of an
object and an array, with no kind declared, admit both: `{allOf: [{properties: …}, {items: …}]}` is
the top type keeping each entry.

What the conjuncts admit is read from the source and the bindings, never the registry, so no
lowering order decides it. Each conjunct's JSON kinds and value set are read across `$ref`, `allOf`,
`oneOf`, `anyOf`, `type`, `enum` and `const`, a shape keyword written with no `type` implying no
kind there ([`shape-applicator`](#shape-applicator)), values comparing as an `enum`'s entries do, so
that `1` and `1.0` are one, and the read takes in at most 256 schemas and 4096 `enum` members. A
cycle through any keyword the read follows is read to its greatest fixpoint: a loop admits every
kind there, so its kinds are what its other conjuncts declare, and a cycle of `$ref`s writing
nothing else is the top type, which is no `Base`, so a `$ref` to it is kept as one to `{}` is. A
`$ref` landing on no schema admits every kind and cuts no read. A value set no reading converts is
kept and reported as written and is no conjunct of the reading. An `allOf` composes a `Model` only
where the kinds it reads are an object alone, the kind-inference policy's reading included, marked
as the policy marks it; else:

1. a read cut short by either bound, or by more than 64 conjuncts, which the choice compares
   pairwise, chooses nothing from what the bound let in. A value set an inline conjunct alone states
   is chosen by its keyword, before any read. Else a conjunct writing nothing past its kinds, its
   notes and extensions aside, says nothing: one conjunct left is the position, as if written alone,
   so a chain of `{$ref: C1, description: d}` is one alias for each hop; none left, the position is
   what the kinds name, a use of one kind, a `List` for an array, or the `Union` a `type` list
   naming them lowers to; several left, the composition where the kinds are an object alone, the
   bottom of point 4 where they share none, else what the kinds name, each conjunct left kept
   verbatim under its key (`degraded_lowering`) with one info at the schema naming the bound and the
   keywords beside the `allOf` it keeps. An `allOf` nesting past the flattening depth
   ([`allof-classification`](#allof-classification)) cuts the read of its kinds too, so the position
   is the top type keeping the `allOf` whole under `openapi:allOf`, beside the depth's own report;
2. a `$ref` beside other conjuncts that leads round a loop of references back to the position
   admits every kind there, so the rest decides: `CY: {allOf: [{$ref: CY}, {type: string,
   maxLength: 3}]}` is a `Scalar` over `string` holding `maxLength`, the `$ref` kept under
   `openapi:$ref` with one info at its entry. An `allOf` whose one entry is a `$ref`, writing
   nothing else but what says nothing of the instance, is a node on the reference chain, and so is
   one every entry of which lies on the loop: a loop all of whose nodes are such, bare `$ref`s among
   them, is the loop a chain of bare `$ref`s is ([`reference-cycles`](#reference-cycles));
3. a `$ref` naming nothing beside other conjuncts admits every kind and cuts nothing: the position
   lowers as the same schema with the `$ref` removed does, keeping the `$ref` verbatim, a
   `$dynamicRef` under `openapi:$dynamicRef` as any `$dynamicRef` is kept, and what its
   entry writes beside it as that entry without it does, beside the one `openapi/unresolved-ref`;
4. the conjuncts share no value, a `oneOf` and an `anyOf` written one each on two entries read as
   the one conjunct a schema writing both is. Conjuncts admitting null alone together, none of
   them null alone and none writing a union, share that null: the position is the null type, as
   `{type: 'null'}` is ([`null-alone`](#null-alone)), typed by no conjunct, with no report that
   they share no value, each keyword the `Enum` has no field for, a `$ref` among them, kept where
   written with an info, and a read `nullable` said by the null it admits. One conjunct of null
   alone is the position the choice takes, and conjuncts writing a union are weighed by the
   union's own rules, a null they all admit being no shared value there. One `$ref` with notes beside it is the reference whatever
   its target admits, which the target reports. Value sets sharing no member, of one value type,
   are the closed empty `Enum` of that type, a `const` among them, keeping every set verbatim, the
   one chosen, beside the `allOf` or of two inline sets neither within the other, else the one
   rendering least, among them, each under its keyword where no other conjunct writes that keyword,
   else under its entry key: `{allOf: [{enum: [a, b]}, {enum: [c, d]}]}` is the closed empty `Enum`
   of `string` keeping both, and so are two `$ref`s whose targets state them, each `$ref` kept.
   Their one report is the `openapi/unsatisfiable-schema` warning at the schema, as for the flat
   twin: no entry reports the set it keeps. A `const` and an `enum`
   one schema writes are two such sets, flat or on an entry ([`enum-const`](#enum-const)). The
   position is the bottom a `false` schema lowers to
   ([`whole-schema-fallbacks`](#whole-schema-fallbacks)), the closed `Model` with no member, in
   two cases: the conjuncts share no kind outside every union, value sets of differing value types
   among them, or their value sets share no member and are of a type no `Enum` holds (lists,
   objects, several value types). Under the nullable-inference policy, a null every conjunct admits
   counts as shared. The bottom keeps each keyword beside the `allOf` under its own key, and each
   entry once under its entry key, an entry writing a `$ref` beside other keys among them, less an
   extension whose value converts to no JSON, which reports itself. A `$ref` an entry writes alone
   is kept under `openapi:$ref`. A `false` conjunct ([`allof-false-branch`](#allof-false-branch))
   composes. Each is reported once, as a warning `openapi/unsatisfiable-schema` at the schema
   ([`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts)), or at an entry writing a `type` that
   excludes an object beside a composed `Model` ([`allof-inline-residue`](#allof-inline-residue)).
   The bottom's warning names a conjunct that admits no value by itself, whatever that conjunct
   reports where it is written. The warning is drawn only where no
   conjunct's read is cut short.

A bound stops only what the choice compares, the values and formats each conjunct admits, never
the kinds, which are read whole at any size. Where it weighs one `$ref` alone, every other conjunct
naming no kind and stating no value set, format or `items`, as in `{$ref: T, description: d}`,
`{allOf: [{$ref: T}], maxLength: 3}` or `{allOf: [{$ref: T}], properties: …}`, it compares nothing,
so past a bound the position is the use of `T` it is within them. Whether such a conjunction admits
a value is then read off the kinds `T` lowers to, null aside, as its values are not read: where
they are none, a `$ref` with notes beside it is the reference, as within the bounds, and any other
is the bottom of point 4, a `T` admitting null alone among them, which within the bounds is a use,
and over a `T` whose value sets alone leave none, which within the bounds is the top type keeping
the `$ref` (point 4), it is a use. An `allOf` of one
`$ref` saying nothing more is the reference whatever `T` admits
([`allof-classification`](#allof-classification)). A second conjunct the choice weighs, as in
`{allOf: [{$ref: T}, {type: string, maxLength: 3}]}` or `{allOf: [{$ref: T}], format: uuid}`, or a
union beside the `allOf` that past a bound is no longer left out, leaves a read past a bound
composing (point 1).

A `$dynamicRef` a conjunct writes masks no kind: one the position expands, in what a `$ref` lands on,
is read as the schema it names, values and kinds alike, and one it does not admits every kind, as
one beside the `allOf` and one on an entry of it beside another conjunct, which no position
expands, do. So `{allOf: [{$ref: T}], $dynamicRef: '#m'}` and
`{allOf: [{$ref: T}, {$dynamicRef: '#m'}]}` lower alike, whatever schema `#m` names: a `Model` over
`T` where `T` is an object, a use of `T` otherwise, each keeping the `$dynamicRef`. An entry is a
fact of the composition listing it, so the `allOf`'s only entry, beside nothing its expansion
cannot carry, takes the `allOf`'s place (Core 2020-12 §10.2.1.1): `{allOf: [{$dynamicRef: '#m'}]}`
expands as `{$dynamicRef: '#m'}` does, with the same report, and so does an entry taking the place
of its `allOf` in such an entry, `{allOf: [{allOf: [{$dynamicRef: '#m'}]}]}`, which beside another
conjunct is kept as the entry it replaces is. Every reader of the composition reads an entry so, and
a `$ref` naming an entry reads its schema alone, so it expands there what the composition listing
the entry keeps, and each report names the reading that drew it: the keyword kept as an entry of the
`allOf`, and expanded as the target of the least `$ref` landing on the entry, or of a reference
where none does, as a discriminator's mapping naming it is. One naming no schema is the `$ref` it
spells ([`references`](#references)), so it lands on none. A union beside the `allOf` sharing no
kind with the rest, as in `{allOf: [{type: string}], anyOf: [{type: integer}, {type: boolean}]}`, is
left out of the reading: the position lowers as the rest does, the union is kept under
`openapi:oneOf` or `openapi:anyOf` (`degraded_lowering`) with an info, and the warning of
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) names it at the schema, so no union is
distributed into models no instance satisfies ([`union-beside-structure`](#union-beside-structure)).

An `enum` or a `const` beside an `allOf` is one of its conjuncts, the keywords beside the `allOf`
writing a value set, rather than its rival in the dispatch of
[`competing-keywords`](#competing-keywords): `{enum: [a], allOf: [{$ref: Level}]}` chooses its
principal from the same set as `{allOf: [{$ref: Level}, {enum: [a]}]}`, its entries fold and its
`$ref` still lowers. Where the conjuncts would compose, their kinds an object alone or sharing no
value, a value set is chosen before the composition, as the dispatch picks one beside it, in every
spelling and whatever its members: the one lying within every other value set stated, the one beside
the `allOf` first. A set its own keywords leave no value, a `const` and an `enum` sharing none, a
`const` outside its own `type`, or a value set beside a union of another kind, is taken as the
keyword the dispatch of [`competing-keywords`](#competing-keywords) lowers it as, its `const` before
its `enum`, so `{allOf: [{$ref: Str}, {const: z, enum: [a]}]}` is the `Literal` `z` keeping the
`$ref` and the `enum`, as `{$ref: Str, const: z, enum: [a]}` is, where it composed a `Model` over a
string; a set that keyword leaves no value either, as `enum: []`, is chosen by none. So
`{allOf: [{$ref: Obj}, {enum: [{a: x}]}]}` is the `Union` of `Literal`s that enum is, as written
beside the `allOf`, and `{allOf: [{$ref: Level}, {enum: [other]}]}` with `other` outside `Level` an
`Enum` of `other`, the `$ref` kept with an info saying they share no value, and the warning of
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) naming the value set it lowered as. Each
conjunct the value set is chosen over is kept as below, never the `allOf` whole, but where no value
set is chosen, as `enum: []` or two neither lying within the other, and the `allOf` writes an inline
entry: one of `$ref` entries alone keeps each as below then too, as the `$ref` written beside the
value set is kept.

Where they would compose a value they share, their kinds an object alone, and no value set is
chosen, an inline conjunct writing a `oneOf` or an `anyOf` that nothing else conjoins with is the
principal: the schema writes no union beside its `allOf`, no conjunct is a `$ref` or writes another
union, the union's entry writes no `allOf`, which would compose beside it, none but that entry
writes a `discriminator`, which would route a union beside it, and each keyword a conjunct writes
that would make structure beside a union, its `allOf` aside, is one every branch of the union says,
the branches declaring shape against the rest where one is written, as
[`union-beside-structure`](#union-beside-structure) reads the keywords beside a union. The position
then lowers as that union written there does:
`{allOf: [{oneOf: [{$ref: X}, {type: 'null'}]}], description: d}` is the nullable reference to `X`
that `{oneOf: [{$ref: X}, {type: 'null'}], description: d}` is, keeping nothing of the union, the
null branch its `Nullable` ([`union-null-variant`](#union-null-variant)).

The principal is chosen from the whole set:

1. an inline value set, `enum` or `const`, within every other conjunct and more than a restatement of
   what a `$ref` fixes: it says which values the position holds, and what it narrows cannot;
2. else a `$ref`, since a narrower inline `type` replacing it would drop what its target says: of
   several, the one within the most conjuncts, a tie going to the least reference text, bytewise,
   then to the least text of the entry writing it, so no order written decides and
   `{allOf: [{$ref: Str}, {$ref: Uuid}]}` is a use of `Uuid` keeping the other `$ref` with an info.
   A `$ref` is no principal where the kind-inference policy reads its target as kinds leaving out
   one the position's declarations name, null aside, as the target then admits that kind whole, or
   as kinds sharing none with them, as beside a `type` of null alone, or
   where its target admits every kind beside a position declaring one or a conjunct naming one: a
   declared kind decides before an inference ([`policies`](#policies)) and before a target saying
   nothing of the kind, so `{allOf: [{$ref: E}, {type: string}]}` over `E: {items: …}` is the
   string, the `$ref` kept with an info naming the policy, `{type: [object, string], allOf: [{$ref:
   U}]}` over `U: {properties: …}` the union of an object and a string, and `{allOf: [{$ref: R},
   {type: string}]}` over `R: {required: [a]}` the string too, the info saying the target admits
   every kind, as does a union beside the `allOf` over `R`;
3. else, of the conjuncts naming a kind by `type`, `enum` or `const`, or by a union they write, the
   one within the most others, the keywords beside the `allOf` among them. A conjunct is within
   another where its kinds, its values, its `format` and its `items` are. Two formats of the table
   ([`string-formats`](#string-formats), [`numeric-formats`](#numeric-formats)) compare by what they
   select, a format narrows the bare kind it applies to, one the table does not list included,
   `items` narrow an `array` writing none, and two `items` compare by what each says, so `uuid` is
   chosen over `string`, `email` over `string` and a list of `uuid` over a list of `string`, in
   either order, as a field redeclared the same ways does
   ([`allof-redeclared-property`](#allof-redeclared-property)).

A `format`, or the content vocabulary, one conjunct writes beside the one `$ref` of a conjunction
whose other conjuncts write no shape but a `type` naming the target's, a `$ref` to a scalar, reads
as its flat twin, the keyword over the target's JSON type, reads. The target is read through its
chain of `$ref`s and of the nodes writing beside one, each such node's own reading moving its root
or its `Encoding`, and no bound of the choice's read cuts that chain. A target whose `allOf` holds
no `$ref` is read as its flat twin, `{allOf: [{type: string}, {maxLength: 3}]}` as
`{type: string, maxLength: 3}`, its format and content vocabulary read off whichever conjuncts write
them, so `{allOf: [{type: string}, {format: date-time}, {contentMediaType: text/plain}]}` is read as
one schema writing all three, and a `type` the target or a conjunct writes is read by its kinds with
`null` set aside, so `{type: [string, 'null']}` reads as `{type: string, nullable: true}`. One
landing on more than 1024 schemas, the nodes on its chain and its end, is not read, so the keyword
is not read against the scalar it ends on, and the position draws one `openapi/budget-exceeded`
error. A format selecting no primitive of its own, as `{type: integer, format: uuid}` selects none,
makes the position a `Scalar` whose `Base`
is the reference and whose `Encoding` is the twin's, as a bound beside a use restricts it, where the
chain carries no `Encoding`: one of the same name restates it, and one of another name is kept as a
format no node holds is, since a nearer `Encoding` would replace the target's
([encodings](../ir/constraints.md#encodings)). A format selecting another primitive over a target
rooted at the plain primitive of its type, `uuid`, `date-time` or `int64` as text over `string` or
`int32` over `integer`, or one narrower than a format root, `int32` beside `int64`, chooses the
conjunct writing it: `{allOf: [{$ref: S}, {format: uuid}]}` over `S: {type: string}` is the `uuid`,
the `$ref` kept under `openapi:$ref`, `degraded_lowering`, with one info at the entry writing it, or
at the position where it is written beside the format. One selecting the root, or one wider, `int64`
beside `int32`, says nothing, and one neither within nor wider, `date-time` beside `date`, is kept.
At a carrier, a property, a parameter or a header, the restriction is a node of the position's own,
as the flat spelling's `Scalar` is. The content vocabulary reads so beside a target rooted at
`string` or `bytes`, and beside one whose value is read from the text as
[`content-vocabulary`](#content-vocabulary) says. Beside a `$ref` to an enum of one type writing no
format or content keyword of its own, a format selecting no primitive of its own restricts the
reference so, its `Encoding` naming the format: the members stay the enum's, and none is copied. One
selecting a primitive, `int32` or `int64` over `integer`, `float` over `number`, `uuid`, `date-time`
or `byte` over `string` among them, is kept as at any use, since no `Encoding` is named after a
format the compiler gives a primitive ([type table](../emitters/contract/type-table.md)) and the
enum's members are not rooted there. One beside an enum writing a format is kept, as at any use, and
the content vocabulary beside an enum as its flat twin keeps it on the enum, which has no `Encoding`
field: under its own key, `unimplemented`.

No tie goes by the order the conjuncts are written in. Of conjuncts lying within as many others, or
of inline value sets holding the same values, a union goes before the words, which then bound it,
and a `oneOf` before an `anyOf`, as [`competing-keywords`](#competing-keywords) chooses of one
schema writing both:
`{allOf: [{anyOf: [{type: number}, {type: boolean}]}, {oneOf: [{type: string}, {type: integer}]}]}`
is a use of the `oneOf`, keeping the `anyOf`. Two unions of one keyword choose neither, as no rule
ranks their branches, and nor do words neither of which lies within the other: two formats neither
of which narrows the other, two `items` saying different things, or value sets that only overlap.
The position then lowers by the keywords beside the `allOf`, keeping each entry with an info. Each
union choosing none names, in one `openapi/unsatisfiable-schema` at its keyword, the branches
sharing no kind with the rest, the rest and the other unions, unless the conjunction admits no
value, which the report of conjuncts sharing none says alone. Where they name no kind, it is what
its conjuncts admit together, null aside, as a `type` list naming those kinds lowers, where those
are a string, a number or a boolean alone or together:
`{allOf: [{type: string, format: email}, {type: string, format: uuid}]}` is a `string` and two type
lists sharing a string and an integer the `Union` of the two. Value sets an instance satisfies only
as a member of each: inline sets none of which lies within every other, a `$ref`'s target stating
none and none the principal, lower as a flat `enum` of the members every set holds and the other
conjuncts' kinds leave lowers, an `Enum` of one kind, a `Union` of `Literal`s of several, its
members in the order of the set point 4 chooses among sets sharing no member, the one beside the
`allOf` else the one rendering least, each set kept verbatim:
`{allOf: [{enum: [true, a]}, {enum: [true, b]}]}` is the `Enum` of `true`, and
`{allOf: [{enum: [1, true, x]}, {enum: [1, true, y]}, {type: [integer, string]}]}` that of `1`, the
other conjuncts' kinds leaving it. Sets whose shared members another conjunct's kinds exclude admit
no value: the top type, with the warning that they share no value
([`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts)), where sets sharing no member are point
4's. A union whose branches write a value set and nothing beside it that says anything of a value, a
note, an extension, an anchor, an identifier or a comment among what says nothing, is one set
conjunct, the members of its branches, a `oneOf`'s those one branch alone holds, beside an `enum` or
`const` in every spelling: where every member of the rest's set lies within it, it says nothing and
is neither kept nor reported, so
`{allOf: [{anyOf: [{enum: [s1, s2]}, {enum: [p]}]}, {enum: [s1, p]}]}` is the `Enum` of `s1` and
`p`, but where a branch, or a union it nests, writes a note or an extension no member holds, which
keeps the union beside the set as written ([`union-beside-structure`](#union-beside-structure)).
A branch writing one member of the set alone, by a `const` or an `enum` of one, gives it its docs,
deprecation, examples and extensions, as the union written alone does, where an inline `enum`, no
`const`, writes the set and no other branch writes the member: `{enum: [a, b], oneOf: [{const: a,
description: d}, {const: b}]}` is the `Enum` of `a`, described, and `b`, keeping nothing. Where
some do, the position is the `Enum` of those, or the `Union` of their literals where they are of
several kinds, keeping the rest's `enum`, the union kept only where a branch holds none of them,
named dead at the union keyword, as beside a rest that is no object
([`union-beside-structure`](#union-beside-structure)), or says of its members what none holds, so
`{allOf: [{anyOf: [{enum: [a, b]}, {enum: [b, c]}]}, {enum: [b, x]}]}` is the `Enum` of `b`; where
none does, the closed empty `Enum`. Beside a second union the conjunction passes over
([`competing-keywords`](#competing-keywords)), it is read so against a rest stating a value set
alone, that set narrowed to the members the union passed over admits where its every branch states
values, though none be left, and it is kept even where every member lies within it, as the one
passed over is: `{allOf: [{const: b}, {type: string}, {anyOf: [{enum: [b]}, {enum: [c, a]}]},
{oneOf: [{const: a}, {const: c}]}]}` is the closed empty `Enum`, both branches of its `oneOf` named
dead, in every spelling, as it is written without its `anyOf`. Beside a rest stating no value set
but saying anything else, a `type` or a bound, it is one so too: JSON equality judges its members
alike, so `2` is `2.0`, and the rest's keywords judge each through the value checker, its kinds and
each of its conjuncts read as a branch beside a value set is
([`union-beside-structure`](#union-beside-structure)), a member one refuses dropped and reported, a
pattern outside the subset the checker reads ([patterns](../ir/values.md#patterns)) leaving it in.
The position is what a flat `enum` of the members left lowers to beside the rest
([`enum-const`](#enum-const)), each member, or its `Literal`, holding what the branch writing it
alone, by a `const` or an `enum` of one, says of it, its docs, deprecation, examples and extensions,
as that branch written alone gives its `Literal`, but for a member another branch writes too, whose
notes no order chooses. The union is kept nowhere where the node holds all it writes, else once, as
`validation_only` where a branch says of its members what none holds, or `degraded_lowering` where
a branch holds none of them: `{type: string, oneOf: [{const: a, description: d}, {const: b}]}` is
the `Enum` of `a`, described, and `b`, keeping nothing,
`{type: string, oneOf: [{enum: [a, b]}, {enum: [b]}]}` the `Enum` of `a`, and
`{type: string, maxLength: 1, oneOf: [{enum: [a]}, {enum: [bb]}]}` that of `a`, `bb` reported.
Members of two kinds are the `Union` of literals a mixed `enum` is, each `Literal` minted in the
composed namespace where its member is written, which the branch writing it, lowered alone, types by
itself; a null member is the reference's, as an `enum` listing it makes it, under the version and
the policy as they read that `enum`. Where the members left are null alone, the position admits null
alone ([`union-null-only`](#union-null-only)). Where the branches list more members than the enum
budget admits, none is read: the position is the top type an `enum` past it lowers to, with its
error, the union kept nowhere. Where they admit an object or an array, every kind among them, it is
the top type, as no entry was chosen to give that shape and a node of the kind would assert members
or items none states. An entry's `type` naming exactly the kinds the position is then, null aside,
names what its node is, so it says nothing beyond it and is neither kept nor reported:
`{allOf: [{type: string, contentEncoding: base64}, {type: string, contentMediaType: text/plain}]}`
lowers as written flat, and of `{allOf: [{type: string}, {enum: [a, 1]}]}` the `enum` alone is kept;
a `type` naming more, `[string, integer]` beside a `string`, is kept with its entry. Words admitting
alike part only where a node reads a keyword from its principal alone, `items`, `prefixItems`,
`additionalItems` and the content vocabulary: of those writing every such keyword another writes,
and alike, one is chosen, and where none does, neither is. Where nothing tells them apart, the
keywords beside the `allOf` are the principal where they are among them, else the entry whose text,
its keys sorted, is the least, so `{description: d, allOf: [{enum: [b, a]}, {enum: [a, b]}]}` is a
use of the second entry. A schema written twice is one conjunct, its first copy taking the place of
both and the other saying nothing more, so the order written shows only in the pointer of the node
it lowers to.

A `format` or `items` written with no `type` qualifies a kind and names none, so it chooses no
conjunct, but the node a conjunct builds reads it, as it reads a bound: a `format`, the content
vocabulary and the `items` group (`items`, `prefixItems` and `additionalItems`, one entry) are read
off any conjunct, so a `Scalar` takes the format and a `List` or a `Tuple` its elements off
whichever conjunct writes them, the position's own keywords first, each node they build lying where
it is written. `{allOf: [{type: integer}, {format: int32}]}` lowers to `int32` with nothing kept, in
either order, as `{type: integer, format: int32}` does, and
`{type: array, allOf: [{items: {type: string}}]}` to the `List` of strings, its element at
`…/allOf/0/items`. Formats agree where they nest, the primitive one selects within the other's, and
the narrowest is taken, as `int32` does beside `int64`; two neither of which narrows the other,
`int8` beside `uint8`, part, each entry writing one kept whole while a `type` they state alike types
the node. A bound the node of an inline primitive principal takes none of, written beside the
`allOf` or on another entry, reaches the `Scalar` the position hoists to hold it, as written flat,
and a variant of a `type` list carrying a number as text keeps the value bounds of the list's other
conjuncts as its own. Where nothing declares a kind and the kind-inference policy reads the
position's kinds off its conjuncts' keywords ([`shape-applicator`](#shape-applicator)), a conjunct
whose own keywords imply every one of them names them, as one writing that `type` would:
`{allOf: [{items: {type: string}}, {minItems: 1}]}` is a use of the `List` its first entry builds,
marked, holding the bound, as `{allOf: [{type: array, items: {type: string}}, {minItems: 1}]}` is a
use of its unmarked one, and `{items: {type: string}, allOf: [{items: {minLength: 1}}]}` lowers by
the keywords beside the `allOf`. An `allOf` no conjunct names a kind in,
`{allOf: [{description: d}]}`, has no principal and is the top type. Where the keywords beside the
`allOf` decide, the position lowers by them as if no `allOf` were written. An inline principal
lowers at the position's pointer, as the keywords beside the `allOf` would, so one node is the
position whichever conjunct decides it: a value set, a `Union`, a `List`, a `Tuple` or a hoisted
`Scalar`, its children and the reports on what it writes where they are written, so
`{allOf: [{description: d}, {type: array, items: {type: string}}]}` is the `List` at the position,
as its flat spelling is, and a node its `items` builds lies at `…/allOf/1/items`. A principal
writing both a value set and the union that is the position
([`union-beside-structure`](#union-beside-structure)), as
`{allOf: [{type: string, enum: [a, b], oneOf: [{format: uuid}, {format: date}]}]}` does, lowers as
that union, keeping and reporting what its flat spelling does. A type list's variants, which no
pointer of the source names, and the nodes beneath them lie under the position's
([`type-arrays`](#type-arrays)). The node holds the bounds of the conjunction, the position's own
and each other conjunct's, as the same keywords written beside each other give it them, each where
the node's builder reads it and one no part of the node reads kept on it under its keyword, a
collection bound beside a `oneOf` as the flat spelling keeps it, and an object bound of a `type`
list's object variant as [`type-arrays`](#type-arrays) says. The node reads the position's own
keywords before the principal's, as the keywords beside an `allOf` come before an entry's: of two
`pattern`s written otherwise its field holds the position's, and the principal, disagreeing, is kept
whole ([`allof-inline-residue`](#allof-inline-residue)). A keyword written beside the `allOf` as the
inline principal writes it is one writing, whichever reading reads or keeps it: read once, or kept
once and reported once. What the principal's keeping of unread keywords, its bounds on a number
carried as text or its build keeps is the principal's, kept at the entry, and the position's readers
leave it, a `oneOf` or `anyOf` its union does not lower among it, with the build's reason and
report; a content keyword the node holds no field for is the position's, whose reading keeps it
first, the principal's finding it kept; and a keyword the position keeps through its declaration, a
`default`, `readOnly`, `writeOnly`, a validation-only keyword, an extension or a key no dialect
defines, is the position's, kept and reported there, and the entry's reading says nothing of it.
Where the position keeps the principal whole, or a wrapper around it, that entry holds the one
writing and the position keeps none of it, but an extension the promotion policy reads
([unmodeled](../ir/unmodeled.md#keys)). So a content keyword written alike is read in the `Encoding`
the principal's node holds, a type list's on its string variant, and one written otherwise is kept
under its keyword, reported as held beside an `Encoding` holding its entry's. A `discriminator`
written beside the `allOf` of a principal whose `Union` holds its own is kept under its keyword, its
mapping resolved, and reported as kept beside the discriminator the `Union` holds, which one `Union`
is routed by. The conjunct reads as a folded entry of the position, what it writes that its node has
no field for kept there at its own pointer, as any conjunct's is, once the position has written its
own ([`allof-inline-residue`](#allof-inline-residue)). A `oneOf` or `anyOf` a value set writes is
among that, since the node holds no union, kept under its keyword as the same union beside the
`allOf` is, and so are the unions conjuncts beside a principal writing none write, judged together
as two beside the `allOf` are: each kept as `degraded_lowering` where one of them declares shape,
and as validation logic where none does. Where the node is a `Union`, a `discriminator` the conjunct
writes is the node's, so the extensions and keys OpenAPI defines for no Discriminator Object are
kept on it, under `openapi:discriminator/<key>` at the conjunct's pointer, as one written at the
position is ([`vendor-extensions`](#vendor-extensions)); any other node keeps the `discriminator`
whole, as the same node at the position does. A `$ref` to the entry's own pointer names the entry
alone, a node of its own typed by what it writes. A wrapper's `allOf` is the position's conjuncts,
so `{allOf: [{allOf: [{minItems: 1}], type: array, items: {type: string}}]}` is the one `List` its
flat spelling is, holding the bound once. A `$ref` principal lowers as any `$ref` entry does, what
is written beside it on the alias [models](../ir/models.md#composition-entries) describes, and an
inline one that reduces to a shared node reads as written beside the `allOf`.

The value set a refinement lowers to, the `Enum` or `Literal` of a principal or of the keywords
beside the `allOf`, is typed by every conjunct. Each selects a primitive as
[`enum-const`](#enum-const) reads one schema, from its `type` and `format`, else its `type`, where
every value is of it, a `$ref` conjunct by the schema deciding what it lands on, past a chain of
`$ref`s and refinements. The `ValueType` is the one of these, the value set's own included, that
narrows every other, and each `type` and `format` it holds is consumed, a wider one included. So
`{allOf: [{type: integer}, {const: 80.0}]}` is an `integer`, as `{type: integer, const: 80.0}` is,
and keeps nothing. Where none narrows every other, as of two formats neither of which narrows the
other, the value set keeps the `ValueType` its own schema gives it, and a format that applies to
none stays with its entry.

What the conjuncts say lands where the position keeps what it writes: on the carrier
([`ref-use-site`](#ref-use-site)), else on an alias hoisted at the position only if it writes
something ([annotations](../ir/annotations.md#one-structural-home-per-declaration)), so a position
that says nothing beyond its `$ref` is that `$ref`, with no node and no diagnostic. A home is where
the IR holds a thing, one idea at two sizes: a keyword's home is the field that holds it, and a
declaration's is its carrier or its node. An inline entry's keywords fold as
[`allof-inline-residue`](#allof-inline-residue) says. A `type`, a `format`, an `enum`,
a `const` or `items`, on an entry or beside the `allOf`, that the principal already says is consumed,
so `{allOf: [{$ref: Port}], type: integer}` keeps nothing. A principal admitting no value says no
value set and no union beside it, though no value escapes it: an `enum` or a `const` an entry
writes is kept as written, reported at its entry as a keyword its node has no home for, but where
an `enum: []` lies within it, whose warning is the one report ([`enum-const`](#enum-const)), and
a `oneOf` or
`anyOf` on an entry or beside the `allOf` is kept as one the principal does not say is (below). A
keyword holding a mapping on an entry
beside a `$ref` principal restates the referent's same keyword, which says it already, where every
key it writes the referent's writes alike, a list compared whole, and every other key the referent's
writes is a note (`title`, `description`, `example`, `examples`, `deprecated`, `externalDocs`,
`$comment`) or an extension, the referent's keyword being read through its own `$ref` once, and the
two are read as the copies below are: the two validate alike. So `items: {type: string}` beside a `$ref` to a list whose `items` is a `$ref` to
`{description: d, type: string}` is consumed, and an `items` adding a bound is kept. A key of
`properties` names a property, no keyword, so `properties` restate the referent's where each names
a property the referent's name, written alike, notes included, one the referent alone names left as
it says, and the composition reads them so
too: beside the one `$ref` of `{allOf: [{$ref: Obj}, {type: object, properties: …}]}` restating
`Obj`'s, the entry says nothing, and the position lowers as `{allOf: [{$ref: Obj}, {type:
object}]}` does, the reference where a dry run finds its Model holding nothing beside its Base
([`ref-use-site`](#ref-use-site)), and so do the same `properties` beside the `allOf`, wherever
every conjunct writing them restates the referent's, the referent is no schema naming itself nor one
composing the position in turn, on one cycle of compositions with it, whose models fold every
declaration of a name as one unit, and no union beside it is distributed; one property
written otherwise, by a note too, composes. Two schemas written alike say the same where each,
read in its own document, reads alike: both documents read schemas by one minor and one dialect, and
every relative `$ref` in them lands on one target from both, as it does wherever the two read it
against one base. Under an `$id` naming another URI, or in another document, the same spelling may
name another schema, while an absolute one names the same wherever it is read. So a copy in another
document restates what it copies where its references land alike, and not where a relative `$ref`
lands on each document's own schema, nor where one document is 3.0 and the other 3.1, unless the copy
writes a `$ref` alone, which every dialect reads alike. One saying
more is kept under its own keyword, `openapi:<keyword>`, on an entry as beside the `allOf`, each
reported as an info `openapi/degraded-construct` at the entry or at the position, naming what the
position lowered to as the same keywords written flat would, the position's report and an inline
principal's own naming the node alike, a shared primitive's alias a primitive, a use of one of its
conjuncts only where its principal is a `$ref`, an entry kept whole only where
[`allof-inline-residue`](#allof-inline-residue) says. A `$ref` conjunct the position is no use of is kept, its text alone, under
`openapi:$ref`, or `openapi:$ref/<i>` where it keeps several, `i` its rank by reference text, then by
the entry as written, so no order of the entries decides, two written alike being one entry at the
position; a `$dynamicRef` read as the `$ref` it spells is kept so under `openapi:$dynamicRef`, the
keyword written, and ranked among those alone. One a value set is chosen over still speaks for the
position ([`ref-use-site`](#ref-use-site)), its `default` only where the value set takes it, and
still lowers, though nothing else names it, as a position no component holds lowers for a `$ref`. A
`oneOf` or `anyOf` written on an entry is a conjunct admitting what any of its branches admits,
naming the kinds they name, so it may be the principal, lying at the position. Where another
conjunct is the principal instead, a union the position does not lower from is kept under
`openapi:oneOf` or `openapi:anyOf`, unless every member of the rest's value set satisfies it or the
lowered node holds the union whole (as a `type` list or collapsed union does):
`{allOf: [{anyOf: [{type: string}, {type: number}]}, {type: string, maxLength: 1000}]}` lowers to
the `Scalar` `{type: string, maxLength: 1000}` lowers to, keeps `openapi:anyOf`
(`degraded_lowering`) with an info `openapi/degraded-construct` at the entry (naming a node of kind
`"scalar"`), and warns `openapi/unsatisfiable-schema` at the `anyOf` because its `number` branch
shares no value with the string principal. A branch writing a bound, a `pattern` or an annotation
says more than the principal too, so
`{allOf: [{anyOf: [{type: string, maxLength: 5}, {type: integer}]}, {type: string, maxLength: 1000}]}`
likewise keeps the union under `openapi:anyOf` (`degraded_lowering`).

A `oneOf` or `anyOf` written beside the `allOf` is one more conjunct, as one on an entry is: the
keywords beside the `allOf` are read with it, and name a kind where they write one. Where an entry
is then the principal, the position is a use of it and the union is a keyword beside the refinement.
Unless every member of the rest's value set satisfies it or the lowered node holds it whole, one
whose branches declare no shape against the position
([`union-beside-structure`](#union-beside-structure)) is kept under `openapi:oneOf` or
`openapi:anyOf` as `validation_only` and reported as an info `openapi/validation-only-keyword` at
the position, as beside any structure, and any other is kept there under `degraded_lowering`, with
the report other keywords beside a refinement draw (plus `openapi/unsatisfiable-schema` at the union
keyword for any dead branch); one the principal's build keeps alike, which its union does not lower,
is that one writing, kept at the entry with the build's reason and report (above). So
`{allOf: [{type: string, maxLength: 10}], anyOf: [{type: string}, {type: number}]}` lowers as the
same union on an entry does, and `{allOf: [{$ref: Str}], oneOf: [{minLength: 1}, {maxLength: 2}]}`
is a use of `String` keeping its `oneOf` as validation logic. Where the keywords beside the `allOf`
are the principal, the position lowers by them as if no `allOf` were written, a union among them
lowering as [`union`](#union) or [`union-beside-structure`](#union-beside-structure) lowers it there:
`{allOf: [{type: [string, number]}], anyOf: [{type: string, format: uuid}, {type: integer}]}` is the
union of a `uuid` and an `integer`, and beside an `allOf` no conjunct names a kind in, `{allOf:
[{multipleOf: 2}], anyOf: [{multipleOf: 3}, {multipleOf: 5}]}` is the `Union` its flat spelling is,
holding the bound in `Union.Constraints`. A use reads past such a refinement as past any, and past no
`allOf` a union beside it is distributed across or kept beside.

Over a target that is no object alone, `{allOf: [{$ref: T}], K}` lowers as 3.1's `{$ref: T, K}`
where `K` is annotations and value bounds. The two part on a structural keyword, which a `$ref` site keeps
verbatim reading no target ([`shape-applicator`](#shape-applicator)), and on `type: [T, "null"]`,
which the nullable-inference policy reads as widening beside a `$ref` and which conjoins here, as JSON
Schema says ([`nullable`](#nullable)). A `$ref` naming either parts as well: it reads what `K` says
here, and past it there, as a chain of `$ref`s is read to its end ([`ref-use-site`](#ref-use-site)).

The IR's rule that compilers leave flattening to emitters
([design rules](../ir/README.md#design-rules)) is not what this departs from, and the alternative of
keeping such an `allOf` a decorator for emitters to collapse is weighed in
[models](../ir/models.md#an-allof-no-object-satisfies).

- Cases: `allof-refinement`, `allof-entry-infers-array`, `union-joined-value-sets`,
  `kept-ref-unrenderable`
- Codes: `openapi/degraded-construct`, `openapi/validation-only-keyword`, `openapi/budget-exceeded`,
  `openapi/unsatisfiable-schema`
- Tests: `e2e.TestRestatedConjunct_AnEntryKeywordRestatingTheReferentsSaysNothing`,
  `schema.TestValueSetUnion_AMemberHoldsWhatItsBranchSaysOfIt`,
  `schema.TestValueSetUnion_ALiteralHoldsWhatItsBranchSaysOfIt`,
  `schema.TestValueSetUnion_BesideAnEnumAMemberHoldsWhatItsBranchSaysOfIt`,
  `schema.TestValueSetUnion_BesideAnEnumOfTwoKindsALiteralHoldsWhatItsBranchSaysOfIt`,
  `schema.TestValueSetUnion_BesideASetNoEnumWritesTheUnionKeepsItsNotes`,
  `e2e.TestCompile_ACycleFoldsAsAFlatFoldOfItsDeclarations`,
  `schema.TestRestatedProperties_ACopyInAnotherDocumentRestatesWhereItReadsAlike`,
  `schema.TestUnion_SeveralOneOfsReadEachAgainstTheRest`,
  `schema.TestBesideRef_AChainPastItsBoundIsReportedAtThePosition`,
  `e2e.TestKeywordScope_AFormatBesideARefToAScalarReadsAsItsFlatTwin`,
  `e2e.TestKeywordScope_AFormatBesideARefToAnEnumRestrictsIt`,
  `e2e.TestKeywordScope_AFormatSelectingAPrimitiveBesideARefToAnEnumIsKept`,
  `e2e.TestKeywordScope_AFormatBesideARefReadsKindsWithNullAside`,
  `e2e.TestKeywordScope_AnEntryReadAloneByAMappingNamesNoRef`,
  `e2e.TestKeywordScope_TheContentVocabularyBesideARefToAnEnumLowersAsItsTwin`,
  `e2e.TestKeywordScope_AUUIDBesideARefToAStringIsAUUID`,
  `e2e.TestChoice_TwoUnionsKeptBesideARestAdmittingNullKeepTheirReasonEverywhere`,
  `e2e.TestChoice_TwoUnionsSharingNullAloneBesideARestAdmittingNullAreKept`,
  `schema.TestRefinement_AnAnnotationOnlyEntryLandsTyped`,
  `e2e.TestKindInference_AnEntryClaimingThePositionsKindIsItsPrincipal`,
  `e2e.TestKindInference_AnEntryClaimingTheKindIsPickedInEitherOrder`,
  `schema.TestRefinementUndecided_ValueSetsIntersectAsAFlatEnumOfWhatTheyShare`,
  `schema.TestValueSetUnion_IsOneSetConjunctInEverySpelling`,
  `schema.TestValueSetUnion_BesideABodyIsTheEnumTheBodyAdmits`,
  `e2e.TestUnionBesideRest_AUnionOfValueSetsLowersAsItsFlatEnum`,
  `schema.TestLowerComponentSchemas_AUnionOfValueSetsTakesTheEnumBudget`,
  `schema.TestValueSetUnion_AnIdentifierOnABranchSaysNothing`,
  `e2e.TestRefConjunction_AnEntrysValueSetLowersAsBesideItsRef`,
  `e2e.TestRefConjunction_AnEntrysValueSetLowersAlikeInEitherOrder`,
  `e2e.TestEntryValueSet_TheNodeIsAtThePositionInEverySpelling`,
  `e2e.TestEntryValueSet_TheEntryOrderLeavesTheDocumentAlone`,
  `e2e.TestEntryValueSet_TheWrapAndTheEntrySpellingsCompileAlike`,
  `e2e.TestEntryValueSet_AReferenceToThePositionReadsItsNode`,
  `e2e.TestEntryValueSet_AReferenceToAnEntryNamesTheEntryAlone`,
  `e2e.TestInlinePrincipal_AReferenceToAVariantEntryNamesWhatTheEntryWrites`,
  `e2e.TestInlinePrincipal_ABoundBesideAUnionShapedPrincipalLandsOnce`,
  `e2e.TestEntryValueSet_SeveralRefsAreKeptByTheirReferenceText`,
  `e2e.TestEntryValueSet_AnObjectValueSetIsChosenBeforeTheComposition`,
  `e2e.TestEntryValueSet_AValueSetTheTargetAlreadySaysIsPlacedNowhere`,
  `e2e.TestEntryValueSet_AUseRepeatedLeavesTheNodesOfTheValueSetAlone`,
  `schema.TestValueSet_AConstNullOnAnEntrySitsAtThePosition`,
  `schema.TestValueSet_AnEnumPastTheBudgetOnAnEntryIsRefusedWhereWritten`,
  `schema.TestValueSet_TwoRefsWrittenAlikeAreKeptOnce`,
  `schema.TestValueSet_AnEmptyEnumBesideACompositionIsNotChosen`,
  `schema.TestRefinement_PrimitiveEntriesLowerToTheirIntersection`,
  `schema.TestRefinement_DisjointConjunctsStayAComposition`,
  `schema.TestNullIntersection_ConjunctsSharingOnlyNullLowerAsTheirTwin`,
  `schema.TestNullIntersection_ARefSharingOnlyNullIsKept`,
  `schema.TestRestatedProperties_AnEntryRestatingTheReferentsSaysNothing`,
  `schema.TestRestatedProperties_AnEntrySayingMoreComposes`,
  `schema.TestRestatedProperties_PropertiesBesideTheAllOfSayNothingToo`,
  `schema.TestRestatedProperties_ASchemaNamingItselfKeepsItsProperties`,
  `schema.TestRefinement_NamesItsTargetAtEveryPosition`,
  `schema.TestRefinement_KeywordsLandAtEveryPosition`,
  `schema.TestRefinement_KeptKeywordsLandAtEveryPosition`,
  `schema.TestRefinement_SeveralRefsUseTheNarrowest`, `schema.TestRefinement_KindsBeyondAnObjectAreAUse`,
  `schema.TestRefinement_ADynamicRefMasksNoKind`, `schema.TestDynamicRefEntry_OnAnEntryLowersAsBesideTheAllOf`,
  `e2e.TestChoice_AUnionAndTheWordsItTiesWithAreTheUnionHoldingTheBound`,
  `schema.TestRefinementSetUnion_AUnionTheValueSetSitsBesideIsKept`,
  `e2e.TestAllOfCompose_ATargetAdmittingEveryKindIsUsedNotComposed`,
  `e2e.TestAllOfCompose_AModelKeywordOnAKindThatIsNoObjectIsKept`,
  `e2e.TestAllOfCompose_EntriesClaimingTwoKindsAreNotAModel`,
  `e2e.TestAllOfCompose_SeveralRefsThatAreNoObjectUseTheNarrower`,
  `e2e.TestAllOfCompose_ASelfReferenceIsAReferenceLoop`,
  `e2e.TestAllOfCompose_AFormBodyOfAStringBesideMembersIsAString`,
  `e2e.TestAllOfCompose_ATargetNamingAKindWithAnUnexpandedDynamicRefIsUsed`,
  `e2e.TestAllOfCompose_APickAmongSeveralReadsNoOrder`, `e2e.TestAllOfCompose_APositionUsedTwiceLowersAsOnce`,
  `e2e.TestAllOfRefine_AKeywordOfAnotherKindIsKeptOnWhatTheTargetDeclares`,
  `e2e.TestAllOfRefine_ABoundOverATopTargetLandsOnTheUse`,
  `e2e.TestAllOfUnion_ABoundBesideAnAllOfNamingNoKindIsHeldByTheUnion`,
  `e2e.TestAllOfUnion_AUnionSharingNoKindWithTheRestIsKeptNotDistributed`,
  `schema.TestRefinement_ReachesNoFurtherThanItCanRead`,
  `schema.TestRefinement_NothingSaidIsTheTopType`,
  `schema.TestRefinement_ATypeBesideTheAllOfIsThePosition`,
  `schema.TestRefinement_AValueSetNarrowsTheRefItIsChosenOver`,
  `schema.TestRefinement_AValueComparesAsAnEnumEntryDoes`,
  `schema.TestRefinement_ANarrowingKeepsItsTargetOnANode`,
  `schema.TestRefinement_ANarrowedRefStillLowersItsTarget`,
  `schema.TestRefinement_AValueSetBesideTheAllOfIsAConjunct`,
  `schema.TestRefinement_AValueSetIsTypedByEveryConjunct`,
  `schema.TestRefinement_ARefToAPrincipalNamesItsTypedNode`,
  `schema.TestRefinement_AHoistingFormatNarrowsItsKind`,
  `schema.TestRefinement_ATieOfKindsNeitherWithinTheOtherChoosesNone`,
  `schema.TestRefinementUndecided_ThePositionIsTheKindsItsEntriesAdmit`,
  `schema.TestRefinementUndecided_SeveralSharedKindsAreTheirUnion`,
  `schema.TestRefinementUndecided_ANullTheEntriesAllAdmitStays`,
  `schema.TestRefinementUndecided_AChoiceOrNoSharedValueIsUnchanged`,
  `schema.TestChooseConjunctToLowerFrom_ComparesEachPairOnce`,
  `e2e.TestChoice_BothKeywordsChooseTheOneOfWhicheverIsWrittenFirst`,
  `e2e.TestChoice_TwoUnionsOfOneKeywordChooseNeither`,
  `e2e.TestChoice_TwoAnyOfEntriesThatDeclareNoShapeAreKeptWhole`,
  `e2e.TestChoice_ARefIsThePrincipalOverAUnionWhichSaysNothingMoreOfIt`,
  `e2e.TestChoice_ARefTieGoesByReferenceText`, `e2e.TestChoice_TwoRefsWrittenAlikeGoByTheirEntries`,
  `e2e.TestChoice_TwoInlineEntriesThatDisagreeOnItemsChooseNeither`,
  `e2e.TestChoice_TwoInlineEntriesTieOnTheOneWritingItems`,
  `e2e.TestChoice_AUnionTyingWithTheWordsIsThePrincipal`,
  `e2e.TestChoice_ASchemaWrittenTwiceIsOneConjunct`,
  `e2e.TestChoice_WordsAdmittingAlikePartOnWhatTheirNodeReads`,
  `e2e.TestChoice_ValueSetsAlikeGoByTheirText`,
  `e2e.TestAllOfRefine_ATargetInferredNarrowerThanTheDeclaredKindsIsNoPrincipal`,
  `e2e.TestAllOfUnion_ARefAdmittingEveryKindBesideAUnionIsKeptAsTheInlineSpellingIs`,
  `e2e.TestAllOfRefine_ARefLosingATieIsReportedAsATie`,
  `schema.TestRefinement_ANoKindConjunctIsNeverThePrincipal`,
  `e2e.TestKindInference_ADeclaredKindOutvotesARefTheKeywordsClaim`,
  `e2e.TestKindInference_AUseOfAnInferredKindIsAnAliasOfIt`,
  `schema.TestRefinement_NoConjunctNamingAKindLeavesTheTopType`,
  `schema.TestRefinement_DecidedByTheSetInEveryOrder`, `schema.TestRefinement_TwinsTheRefSpelling`,
  `schema.TestRefinement_StructuralKeywordsBesideARefAreConsumedAsBesideTheAllOf`,
  `schema.TestRefinement_AnEntryHoldsWhatItsNodeDoes`,
  `schema.TestRefinement_ATypeArrayPrincipalKeepsWhatNoVariantHolds`,
  `schema.TestRefinement_FlattensAsItsFlatSpelling`,
  `schema.TestRefinement_PastItsBudgetWhatIsLeftDecides`,
  `e2e.TestCompile_AUseOfOneRefLowersAlikeWhateverItsTargetsSize`,
  `e2e.TestCompile_AUseOfATargetAdmittingNoKindLowersAlikePastTheCaps`,
  `schema.TestRefinement_PastItsConjunctBoundTheConjunctsDecide`,
  `schema.TestRefinement_ACappedEntryIsTheTopType`,
  `schema.TestRefinement_RawTextIsComparedAgainstOneBase`,
  `schema.TestRefinement_AUnionEntryIsAConjunct`, `schema.TestRefinement_AUnionBesideTheAllOfIsAConjunct`,
  `schema.TestRefinement_AUnionThePrincipalSaysIsKeptWithItsDeadBranch`,
  `schema.TestRefinement_TheKeywordsBesideWithAUnionLowerAsWithNoAllOf`,
  `schema.TestRefinement_AShapelessUnionBesideIsValidationLogic`,
  `schema.TestUse_AUnionBesideAnAllOfReadsThroughOnlyARefinement`,
  `e2e.TestExternalContent_ARefinementReadsACopyInAnotherDocumentInItsOwn`,
  `e2e.TestInlinePrincipal_TheNodeIsAtThePositionInEverySpelling`,
  `e2e.TestInlinePrincipal_TheNodeHoldsTheBoundsOfTheConjunction`,
  `e2e.TestInlinePrincipal_ChildrenKeepThePointerTheyAreWrittenAt`,
  `e2e.TestInlinePrincipal_AReferenceToTheEntryNamesTheEntryAlone`,
  `e2e.TestInlinePrincipal_AWrapperHoldsEachBoundOnce`,
  `e2e.TestRefConjunction_AUnionBesideARefToTheTopTypeSitsAtThePosition`,
  `schema.TestPlacement_AUnionKeptBesideAPrincipalsBodySitsAtThePosition`,
  `schema.TestPlacement_ContentVocabularyIsReadWhereThePrincipalsNodeHoldsIt`,
  `e2e.TestInlinePrincipal_AUnionAtThePositionKeepsItsDiscriminatorsKeys`,
  `schema.TestAllOf_AUnionAloneOnAnEntryLowersAsItsBareSpelling`,
  `e2e.TestPositionShape_AReportNamesWhatAnInlinePrincipalLoweredTo`,
  `schema.TestPlacementKept_APatternBesideThePrincipalsKeepsBoth`,
  `schema.TestPlacementKept_AKeywordTheNodeReadsIsNotAlsoKept`,
  `schema.TestPlacementKept_ThePositionNamesTheNodeAsItsPrincipalDoes`,
  `schema.TestPlacementKept_AKeywordAlikeIsOneWritingForEveryReader`,
  `schema.TestPlacementKept_ADiscriminatorBesideAUnionsOwnSaysWhoseItHolds`,
  `schema.TestPlacementKept_AnAlikeKeywordSitsWithItsFirstKeeper`

### `allof-beside-ref`

A schema's `$ref` is one conjunct of it and the keywords written beside it another, so an `allOf`
written beside a `$ref` adds its entries to that conjunction: `{$ref: T, allOf: [E], K}` lowers as
`{allOf: [{$ref: T}, E], K}` does ([`allof-classification`](#allof-classification),
[`ref-use-site`](#ref-use-site)), the entries flattened as any are, so nothing of it is kept for want
of a home. JSON Schema 2020-12 applies the keywords beside a `$ref` with it; a 3.0 document's are
read the same way, with the warning `openapi/later-version-construct` at each such keyword
([`later-version-construct`](#later-version-construct)).

- Cases: `allof-ref-branch-siblings`
- Codes: `openapi/later-version-construct`
- Tests: `e2e.TestRefConjunction_AUseWritingKeywordsBesideItsRefCompilesAsTheAllOfSpelling`,
  `schema.TestRefinement_AnAllOfBesideARefCombinesItsConjunction`

### `allof-inline-residue`

An entry written inline rather than as a `$ref` owns no node, so composition has nowhere to point
([models](../ir/models.md#composition)) and the entry is merged into the composing model in place.
That merge consumes the entry's `properties`, its `required` list, a `type` naming `object`, `null`
aside, which the composed `Model` already restates, the `null` read as beside the `allOf`
([`nullable`](#nullable)), its `additionalProperties` and
`patternProperties` where it is the schema object the model takes its catch-all from
([`additional-properties`](#additional-properties)), for an entry flattened under
[`allof-classification`](#allof-classification), its `allOf`, and the `oneOf` or `anyOf` the
position lowers, distributing it across its variants or composing it as a mixin, with the
`discriminator` the entry writes beside it, which routes it
([`union-beside-structure`](#union-beside-structure)), and, where no union is part of the
conjunction, the first `discriminator` an entry writes, which the model holds
([`discriminator`](#discriminator)).

JSON Schema conjoins an `allOf`'s keywords with those beside it, so what an entry writes for the
position reads as written beside the `allOf`, in a composition and in a refinement
([`allof-refinement`](#allof-refinement)) alike: its `title`, `description`, `externalDocs`,
`deprecated`, `example`, `examples`, `xml`, `default`, `readOnly`, `writeOnly`, value constraints,
collection bounds, `format: password` ([`password`](#password)), vendor extensions and
validation-only keywords ([`validation-only`](#validation-only)) land where the same keyword beside
the `allOf` lands, each read at the entry's own pointer and reported as that keyword is there,
which for most is not at all. A `nullable: true` an entry writes beside its `type`, where its dialect
defines `nullable`, is a declared fact the null reader reads into the conjunction under either
policy, so it folds from every entry: `{allOf: [{type: string, nullable: true}], description: d}`
admits null, and `{allOf: [{type: string, nullable: true}, {type: string}]}` does not with the policy
off, the second entry excluding it. Any other `nullable` folds from any entry under the
nullable-inference policy, which reads it for the whole conjunction ([`nullable`](#nullable)).
Neither `unevaluatedProperties` nor `unevaluatedItems` folds, in any form: each applies to what no keyword beside it evaluates (JSON
Schema 2020-12 §11.2, §11.3), so on an entry it holds the instance to what that entry alone
evaluates, where beside the `allOf` it would exempt what the position and the other entries
evaluate, and the entry kept whole is its record. A bound does not fold where the position has no
field for it, as one beside the `allOf` reaches none ([`constraints`](#constraints)): a value or
collection bound no type the position admits takes, the types of the schemas it names among them,
one no type its own entry declares takes, since such an entry
admits no value it bounds, or one on a node with no `Constraints` for one, the `Union` of a type
list holding one where a variant whose type takes it does, a value bound but a property count on a
`Model` or a `Map`, and a collection bound on any node but a `List` or a `Tuple`, that `Union`
holding one where such a variant does; a collection bound
`Constraints` cannot state, a count past 64 bits, never folds. A
`$dynamicRef` beside the `allOf` is a conjunct masking no kind ([`allof-refinement`](#allof-refinement)),
and a union beside it one more conjunct, and neither changes anything else here: where the
`allOf` composes, its entries fold into the composition as they do with neither there, beside a
`$dynamicRef` it keeps from expanding ([`dynamic-ref`](#dynamic-ref)) or a union kept verbatim
([`union-beside-structure`](#union-beside-structure)). Where a union beside the `allOf` or on one of
its entries distributes, an entry's annotations and what a use binds reach the `Union` and its
carriers, and a value bound each variant, as the same keyword beside the `allOf` does; what an entry
keeps is kept once, on the `Union`, and on no variant
([models](../ir/models.md#composition-beside-a-union)).

Folding needs no precedence, because each keyword folds by its own conjuncts: one every conjunct
writing it, the keywords beside the `allOf` among them, states alike folds, whatever they say of
another keyword, and one they write otherwise folds nothing, in every order: the keywords beside the
`allOf` hold, and each entry writing that keyword otherwise stays whole, with its report, while what
it writes alike folds. Two keywords a position keeps in one entry, `if` and `then` say, are compared
as that entry, so a group folds only whole, and beside what disagrees a value rendering to no JSON,
which reports itself, folds nothing. A `deprecated`, `readOnly` or `writeOnly` written `false`
disagrees with nothing and lends nothing, as it states nothing a `true` elsewhere does not
([`ref-use-site`](#ref-use-site)). Value bounds and the counts `minItems` and `maxItems` intersect,
as a redeclared field's do ([`allof-redeclared-property`](#allof-redeclared-property)):
`maxLength: 3` beside `maxLength: 5` folds to `3`, `minItems: 1` beside `minItems: 2` to `2`, and
`multipleOf: 4` beside `multipleOf: 6` to `12`, whatever their order; a number written two ways
keeps its first spelling here. Two `pattern`s have no one value, so each disagrees with another
written differently. A conjunct stating no value parts no other: a 3.0 `exclusiveMinimum` of `false`,
or of `true` with no bound beside it, which fills no field, and a bound the rule table refuses
([`validation`](#validation)) say nothing a value must satisfy, so its entry folds where nothing
else parts it, and what the conjunct wrote is read and reported at its own pointer, and kept where the
same keyword beside the `allOf` is. An entry whose folding keywords write a relative `$ref` it reads
against another base than the position does, an `$id` at or above it naming another URI, folds
nothing either, since that `$ref` would name another schema read at the position; it stays whole,
with its report, and is no conjunct the others are compared with. One writing none there, or only
absolute ones, reads the same at the position, so an `$id` alone prevents nothing it writes from
folding. A `dependencies` an entry naming a draft writes does not fold where the keywords beside the
`allOf` write a `dependencies` their own dialect does not define
([`dialect-keywords`](#dialect-keywords)): both are kept under `openapi:dependencies`, one key
holding one value, so the entry's is one it keeps, held against the other as below.

What an entry writes that no reader consumes is kept as the same keyword beside the `allOf` is: each
keyword under its own key, `Unmodeled["openapi:<keyword>"]`, its provenance the keyword where the
entry writes it, with the reason its slot gives. Content vocabulary is kept `unimplemented`
([`content-vocabulary`](#content-vocabulary)), and a dialect keyword and a key no dialect defines
`out_of_scope` ([`dialect-keywords`](#dialect-keywords), [`unknown-keys`](#unknown-keys)), each
reported at the keyword, the last by an `openapi/unknown-schema-keyword`, as is a `$dynamicRef`
([`dynamic-ref`](#dynamic-ref)), kept `degraded_lowering`. A `oneOf` or `anyOf` is `validation_only` where its branches declare no shape
against the position, reported by an `openapi/validation-only-keyword` at the entry, and
`degraded_lowering` where they do or where it shares no kind with the rest
([`union-beside-structure`](#union-beside-structure)). The union of an inline principal that
lowered to the nullable reference to its one non-null branch is nothing the entry keeps: the
reference says it, as it says the same union written at the position, and a null branch writing more
than its null is kept whole as [`union-null-variant`](#union-null-variant) keeps one there. What an
entry writes beside the union the position is, or the position beside an entry's, lowers as the same
keywords written flat beside that union: beside one collapsing to that nullable reference, a keyword
no branch says and the reference has no home for is kept, so
`{allOf: [{type: [string, 'null'], enum: [a, null]}], anyOf: [{type: 'null'}, {format: uuid}]}` keeps
its `type` and its `enum`; beside one leaving null alone, a value set is read, as the closed empty
`Enum` reads one; and beside one the position writes itself, a value set no branch says is kept, as
`{allOf: [{type: string, enum: [a, b]}], oneOf: [{format: uuid}, {format: date}]}` keeps its `enum`.
A value bound where the
position's own node carries a number as text is `unimplemented`, reported at the keyword, as one
beside it is ([`string-formats`](#string-formats)). An `unevaluatedProperties` or
`unevaluatedItems` keeps its entry whole (below), its slot `validation_only` as beside the `allOf`
([`validation-only`](#validation-only)). Every other keyword is `degraded_lowering`, and
those of one entry are reported by one finding at the entry naming them, an info
`openapi/degraded-construct`, and a warning `openapi/unsatisfiable-schema` where the entry declares a
`type` that excludes `object`, because the composing `Model` then asserts a shape the source
contradicts. A `$comment`, `$anchor`, `$dynamicAnchor` or
`$defs`, or a draft's twin of one, is read as it is beside the `allOf` and kept nowhere; one the
dialect does not define is a key no dialect defines. Which keywords an entry keeps is derived from its
own declared key set rather than from a fixed list, so a keyword the dialect gains later is kept
without anyone maintaining an enumeration. The key set is read through YAML aliases and merge keys,
so an entry written `[*shared]` or `[{<<: *shared}]` keeps what one written out does.

An entry is kept whole, under `Unmodeled["openapi:<path>"]` keyed by its path from the composed
schema (`allOf/1`, or `allOf/1/allOf/0` for an entry of a flattened one) so siblings cannot overwrite
each other, only where a keyword of it is read against the rest of it or cannot be held apart: it
writes an `additionalProperties` the position takes no catch-all from, in a composition a
`patternProperties` beside another object's members ([`additional-properties`](#additional-properties)),
or an `unevaluatedProperties` or `unevaluatedItems`; its own `allOf` is not flattened, nested past
the flattening depth or empty; what it folds or keeps writes a relative `$ref` it reads against
another base than the position does; it writes a keyword that folds and another conjunct writes
otherwise (above); or it keeps a keyword that another conjunct, the keywords beside the `allOf` among
them, writes otherwise, where one `Unmodeled` entry under the keyword holds one value. The whole entry is kept,
consumed keywords included, so the source stays reconstructable rather than having to be reassembled
from two places, but for an entry writing a `$ref` beside its keywords: that is two conjuncts, and
what is kept whole is the rest, the entry less its `$ref`, which lowers or is kept as any `$ref`
conjunct is, one whose `$ref` names no schema among them. The inline
principal, which the position lowers from, is lowered and not kept whole for this last cause. What
it keeps is held against what the position keeps, which is written first, as the flat spelling
writes it: a keyword whose own key `openapi:<keyword>` is free is kept there, as written flat; one
that key holds with the same value is kept once; and one it holds with another value is kept on
the same node under the principal's entry's key, `openapi:allOf/<n>`, the rest of the entry
lowered. That key holds one object of every such keyword, whichever reading of the principal keeps
it, its keeping of unread keywords, its bounds on a number carried as text, its content vocabulary
or what the entry keeps, a key no dialect defines among it, under the reason they share, else
`degraded_lowering`, at the entry, and each reading names its own there in one
`openapi/degraded-construct` info, by the entry's path, `allOf/<n>`, which the key ends in on a
carrier too. What the principal's build keeps beside the field it could not fill, a `format` beside
a `contentEncoding` ([`content-vocabulary`](#content-vocabulary)), the `oneOf` or `anyOf` its
`Union` passes over ([`competing-keywords`](#competing-keywords)), a `prefixItems` beside a listed
tuple ([`tuples`](#tuples)), is held against the position's the same way and goes into that object,
its one report the one the same keyword written flat draws, where it is written. An entry naming no
kind whose own `allOf` holds the principal, at any depth, is flattened
([`allof-classification`](#allof-classification)) and is one the position lowers from too: its
keywords are written beside the principal's `allOf`, so it is not kept whole for this cause either,
and each level is held against the levels around it, the outermost first:
`{allOf: [{allOf: [{type: string, minimum: 3}], minimum: 2}], minimum: 1}` keeps `1` under
`openapi:minimum`, `2` under `openapi:allOf/0` and `3` under `openapi:allOf/0/allOf/0`, and with no
`minimum` beside the outer `allOf`, `2` under `openapi:minimum`. A level writing a keyword as a
level around it does is that one writing, kept once under the outermost key holding it, and the
plain key holds what the position writes though its principal keeps it alike:
`{allOf: [{allOf: [{type: string, minimum: 2}], minimum: 3}], minimum: 2}` keeps `2` under
`openapi:minimum` and `3` under `openapi:allOf/0`. Two values are the same where they render to the
same JSON, member order aside, a number's spelling and an array's order included: `1` and `1.0` are
two values, each kept. A boolean `exclusiveMinimum` or `exclusiveMaximum`, as draft-04 and 3.0 write
it, is one writing with its `minimum` or `maximum`, so a flag never takes the plain key beside
another conjunct's bound: at 3.0,
`{allOf: [{type: string, minimum: 1, exclusiveMinimum: true}], minimum: 2, exclusiveMinimum: false}`
keeps `2` under `openapi:minimum` and the entry's pair under `openapi:allOf/0`, the `false` flag
saying nothing (above), and `{allOf: [{type: string, minimum: 1}], exclusiveMinimum: true}` keeps
the flag under `openapi:exclusiveMinimum` and `1` under `openapi:allOf/0`. A value no JSON holds is
refused where it is written, as the flat spelling's is, and kept nowhere, but for a vendor
extension's: wherever an entry or a keyword is kept, whole or apart, the extension alone is left
out, with the `openapi/degraded-construct` warning it draws where it is written, and what held it is
kept and reported as it is without it, with no error. A principal the position keeps whole for one
of the causes above holds there every keyword of it that no field reads: each is kept once, inside
the whole entry, and named once, by that entry's report, or what its build keeps by the build's own
(above), and the entry's reason reads them all as it reads the rest, and the principal's own reading
keeps and reports none of them apart, a type list's variants included. A wrapper kept whole holds
the principal inside it the same way, and what is kept of an entry within one kept whole is kept
there alone. One whose entry no JSON holds, but for a vendor extension it leaves out, is not kept
whole: what it keeps is held keyword by keyword, as above, the value no JSON holds refused where it
is written by an `openapi/unpreservable-construct` error. It is kept under the reason its kept
keywords share where they share one, else `degraded_lowering`, and reported at the entry by an
`openapi/validation-only-keyword` where that reason is `validation_only`, else by an
`openapi/degraded-construct` as above. What such an entry folds is typed as any entry's is, and what
its fold would keep beside it, a vendor extension or a validation-only keyword, is kept once, inside
it, but for a key the promotion policy reads ([unmodeled](../ir/unmodeled.md#keys)), and named by
the entry's report with the rest it holds, though the entry's reason is read from the rest alone, as
what it folds is typed. Such an entry writes no keyword for anyone else: one another
entry keeps or folds alike is that entry's, kept at its keyword, so each is kept once. A keyword
two entries not kept whole keep alike, and the keywords beside the `allOf` do not write, is kept
once, its provenance the position's pointer, as no one conjunct's is the same in every order of the
entries; one the keywords beside the `allOf` write alike is theirs, kept as they keep it. A keyword
two such folding entries write alike is the position's the same way, but `default`, `readOnly`
and `writeOnly`, and the `xml` a parameter keeps, which holds no field for it, kept at the nearest
entry writing them. Its one report is the entry's whose rendering as written sorts first, but where
nothing but the order of the entries tells its conjuncts apart, as for entries written alike and a
keyword binding a use, it is drawn at the position, worded as the same keyword written beside the
`allOf` is reported: `{type: array, items: {type: string}, allOf: [{minimum: 1}, {minimum: 1}]}`
reports at the schema that it has no home for `minimum` declared beside it. All of this is one
resolution of the node's pending keeps, which every conjunct of it keeps through: the position, each
entry and wrapper level, the principal's build, a `$ref` entry naming nothing and a carrier alike.
One value is one Unmodeled entry and one report, the outermost conjunct's; several are the outermost
conjunct's under the plain key and each other conjunct's under its entry key, whole for an entry
nothing lowers from and its colliding keywords alone for one the position lowers from; and where no
conjunct lies around the others, as sibling entries do not, each value is kept under its conjunct's
entry key and none under the plain key: `{type: object, allOf: [{x-foo: 1}, {x-foo: 2}]}` keeps both
entries whole and nothing under `openapi:x-foo`.

A position composes beside an entry declaring a `type` that excludes `object` only where the
conjuncts share no value but null, as `{allOf: [{type: [object, "null"], …}, {type: [string, "null"],
maxLength: 3}]}` do, or where its read is cut short ([`allof-refinement`](#allof-refinement)): beside
conjuncts admitting a string, `{allOf: [{$ref: Pet}, {type: string, maxLength: 3}]}` over a `Pet`
writing no `type` is a use of the string. Where the conjuncts share no value, as they do when `Pet`
writes `type: object`, [`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) reports that once at
the schema and the entry's report is an info. Two entry kinds are outside this rule rather than
limits of it: a `$ref` entry owns a node, so what is written beside the `$ref` is *modeled* on the
entry alias [models](../ir/models.md#composition-entries) describes rather than kept as an inline
entry's are, and a boolean entry declares no keywords at all, so there is nothing to keep — it is a
decision about the composed node instead, stated with the `false`-schema rule
[`allof-false-branch`](#allof-false-branch).

A `$ref` entry whose reference lands on no schema, an entry lying on a loop of `$ref`s among them,
owns no node, so what it writes is kept as an inline entry's is, but for its `required` list,
which the model's members read, and its folding keywords, which fold nothing and so disagree with
nothing: the reference is kept as written under `openapi:$ref`, or `openapi:$ref/<i>` where several
are kept, `i` the rank of the reference text, then of the entry as written, so no order of the
entries decides, and each keyword beside it under its own key, reason and report as above, in a
finding that words them as written beside a `$ref` naming nothing. Entries written alike are one
entry, at the position. The entry is kept whole, reference inside, only where an inline entry would
be, a keyword it keeps measured against the entries and the position that keep it. The failure is
reported once, where the `$ref` is written ([`references`](#references)), by the
`openapi/unresolved-ref` error, or on a loop by its one `openapi/cyclic-ref`, and keeping the entry
adds no second report of it.

A flattened entry kept whole is whole too, its own entries included, so an entry inside it that
is kept on its own account, or a `false` one ([`allof-false-branch`](#allof-false-branch)), is in
`Unmodeled` twice: inside the flattened entry's copy and under its own path. A consumer that reads
every Unmodeled entry reads that one twice. An inline principal and the wrappers around it are no
such entries: the position lowers from them, and each of their keywords is kept once (above).

A node's keeping reports come in the order its readers keep, whatever the order of the entries:
what the node's build keeps, a composition's of the keywords beside the `allOf` and then of each
entry it keeps, a refinement's of its inline principal; then what the position's annotations keep;
then what each folded entry keeps as written beside the `allOf`; then what binds a use, the entries'
before the position's; and last what a refinement keeps beside what it lowered to, the position's
unread keywords before each entry it keeps, but after them where its inline principal is a value
set. Of one reader, entries report in the order written, and a report naming several keywords, a
keeping's or that of an entry kept whole or apart, lies where the first of them is kept, as does
one drawn at the position for entries keeping a value alike (above).

- Cases: `allof-inline-residue`
- Codes: `openapi/degraded-construct`, `openapi/unsatisfiable-schema`, `openapi/validation-only-keyword`,
  `openapi/unknown-schema-keyword`, `openapi/unresolved-ref`, `openapi/cyclic-ref`,
  `openapi/unpreservable-construct`
- Tests: `schema.TestAllOfEntryFolding_AFalseFlagAgreesWithATrue`,
  `e2e.TestUnionBesideRest_AValueSetBesideThePositionsUnionLowersAsFlat`,
  `schema.TestAllOfEntryFolding_ATypedNullableIsReadUnderEitherPolicy`,
  `e2e.TestKeywordScope_EntriesAgreeingOnAKeywordFoldItApartFromAnother`,
  `e2e.TestKeywordScope_ACommentStaysInItsOwnObject`,
  `e2e.TestKeywordScope_AnItemsMovesWithItsPrefixItems`,
  `e2e.TestPrincipalApart_AKeywordThePrincipalAndThePositionKeepHoldsBoth`,
  `e2e.TestPrincipalApart_AParameterSchemaHoldsBoth`,
  `e2e.TestPrincipalApart_AReportNamesTheEntryWhereACarrierKeepsIt`,
  `schema.TestPlacementKept_EveryReaderKeepsUnderOneEntryKey`,
  `schema.TestPlacementKept_EachKeywordHasOneKeeper`,
  `schema.TestPlacementKept_AKeywordAlikeIsKeptOnce`,
  `schema.TestPlacementKept_AKeyOutsideTheReadDomainIsKeptUnderTheEntryKey`,
  `schema.TestPlacementKept_ADraftsDependenciesBesideAKeyNoDialectDefines`,
  `schema.TestPlacementKept_ADiscriminatorKeptPlainHoldsItsKeysOnce`,
  `schema.TestPlacementKept_AValueThatCannotRenderIsRefusedAsWrittenFlat`,
  `schema.TestPlacementKept_AWholeEntryIsKeptWithoutAnExtensionNoJSONHolds`,
  `schema.TestPlacementKept_AFailedKeepingLeavesWhatItsReportsName`,
  `schema.TestPlacementKept_WhatABuildKeepsIsHeldAgainstThePositions`,
  `schema.TestPlacementKept_AFlattenedEntriesBuildKeepStaysThePositions`,
  `schema.TestPlacementKept_ANestedPrincipalKeepsEachLevelOnce`,
  `schema.TestPlacementKept_ALevelAlikeWithOneAroundItIsKeptOnce`,
  `e2e.TestPrincipalWhole_AKeptValueIsKeptOnceAndReportedOnce`,
  `e2e.TestPrincipalWhole_TheWholeEntrysReasonReadsEveryKeywordItHolds`,
  `e2e.TestPrincipalApart_AKeptDiscriminatorResolvesItsMapping`,
  `schema.TestPlacement_ADiscriminatorKeptUnderThePrincipalsEntryResolvesItsMapping`,
  `e2e.TestAllOfEntryKeptKeyword_EverySpellingOfAContentOrUnknownKeywordKeepsOneKeyAndReason`,
  `e2e.TestAllOfEntryKeptKeyword_AKindKeywordIsKeptUnderItsOwnKey`,
  `e2e.TestAllOfEntryKeptKeyword_APerKindBoundNoHomeTakesIsKeptUnderItsOwnKey`,
  `e2e.TestAllOfEntryKeptKeyword_AChoiceIsKeptUnderItsKeywordWithItsReason`,
  `e2e.TestAllOfEntryKeptKeyword_ADynamicReferenceOnAnEntryOfAnItemIsKeptUnderItsOwnKey`,
  `e2e.TestAllOfEntryKeptKeyword_AScopedKeywordIsKeptOutOfScopeAndAConsumedOneNowhere`,
  `e2e.TestAllOfEntryKeptKeyword_ACommentAnchorOrDefsOnAnEntryReachesNoNode`,
  `e2e.TestAllOfEntryKeptKeyword_AnEntryWritingSeveralKeywordsKeepsEachUnderItsOwnReason`,
  `e2e.TestAllOfEntryKeptKeyword_AClosureTheEntryCannotTypeKeepsTheEntryWhole`,
  `e2e.TestAllOfEntryKeptKeyword_ARelativeReferenceMergedInPlaceKeepsTheEntryApart`,
  `e2e.TestAllOfEntryKeptKeyword_TwoUnionsDeclaringNoShapeAreKeptWholeAsValidationOnly`,
  `e2e.TestAllOfEntryKeptKeyword_AnEntryDisagreeingWithAnotherKeepsItsKeywordsReasonWhenKeptWhole`,
  `e2e.TestAllOfEntryKeptKeyword_TwoConjunctsOfOneKeywordAndValueKeepOneEntryAtThePosition`,
  `e2e.TestAllOfEntryKeptKeyword_TwoEntriesKeepingOneKeywordAlikeKeepOneEntryAtThePosition`,
  `e2e.TestAllOfEntryKeptKeyword_AKeywordWrittenAlikeBesideTheAllOfIsKeptAsThere`,
  `schema.TestEntryKept_AnEntryKeptWholeHoldsWhatItFoldsOnce`,
  `schema.TestEntryKept_AnEntryOfAnUndecidedAllOfIsReportedAgainstTheKeywordsBesideIt`,
  `schema.TestEntryKept_AFailedRefLowersAsItsEntryWithoutIt`,
  `e2e.TestKeptFailedRef_EveryKeyBesideAFailedRefIsKeptAndTheFailureReportedOnce`,
  `e2e.TestKeptFailedRef_SeveralFailedRefsAreKeptByAscendingReferenceText`,
  `e2e.TestKeptFailedRef_ARefInsideAnEntryOrAtAnItemIsKept`,
  `e2e.TestKeptFailedRef_ARefOnALoopIsKeptLikeOneThatNamesNothing`,
  `e2e.TestKeptFailedRef_TheFailureIsReportedOnceWhereTheRefIsWritten`,
  `schema.TestEntryKept_ContentTwoEntriesWriteApartIsKeptWholeAsItsReason`,
  `schema.TestEntryKeptReason_ABoundOnANumberAsTextIsKeptAsBesideIt`,
  `schema.TestEntryKeptReason_AnUnevaluatedKeywordKeepsItsEntryValidationOnly`,
  `schema.TestEntryKeptOnce_AKeywordAnEntryKeptWholeSharesIsKeptInsideItAlone`,
  `schema.TestEntryKeptOnce_AtACarrierTheEntryKeptWholeHoldsItsOwn`,
  `schema.TestEntryKeptOnce_APromotedKeyStaysBesideTheEntryKeptWhole`,
  `schema.TestEntryKeptOnce_EveryKeywordOfAGridIsKeptOnce`,
  `schema.TestAllOf_EntryWrittenByReferenceStillDerivesUnreadKeywords`,
  `schema.TestAllOf_MergedEntryKeywordsAreNotUnread`,
  `schema.TestAllOf_AnEntryIsKeptWithoutAnExtensionNoJSONHolds`,
  `schema.TestAllOf_NestedInlineEntryKeyedByPointer`,
  `schema.TestAllOf_NestedWrapperWithUnreadKeywordsKeptVerbatim`,
  `schema.TestAllOf_NestedEmptyAllOfKeptVerbatim`,
  `schema.TestAllOf_EmptyAllOfBesideNonObjectTypeNamesBoth`,
  `schema.TestAllOf_AKeptAllOfEntryOfAKeptWrapperIsKeptTwice`,
  `schema.TestAllOfEntryFolding_AKeywordFoldsWhereTheAllOfWouldKeepIt`,
  `schema.TestFlattenedAllOfEntries_AnEntryDisagreeingFoldsNothingInEveryOrder`,
  `schema.TestAllOfEntryFolding_BoundsIntersectInEveryOrder`,
  `schema.TestAllOfEntryFolding_ARefusedBoundPartsNoConjunct`,
  `schema.TestAgreement_ReadsABoundInTheDialectOfItsSchemas`,
  `schema.TestAllOfEntryFolding_KeywordsOneEntryHoldsDisagreeAsOne`,
  `schema.TestFlattenedAllOfEntries_AnUnevaluatedKeywordStaysWithItsEntry`,
  `schema.TestAllOfEntryFolding_AUseBindingKeywordReachesItsCarrierOrItsNode`,
  `schema.TestFlattenedAllOfEntries_KeptAndIntersectedEntriesHoldAtEveryOutcome`,
  `schema.TestAllOf_EntryUnreadKeywordsAreKeptOnceOnTheDistributedUnion`,
  `schema.TestAllOf_AnEntryReadAgainstAnotherBaseFoldsNothing`,
  `schema.TestAllOf_AnEntryWritingNoRelativeReferenceFoldsUnderAnyBase`,
  `schema.TestRefinement_AnEntryReadAgainstAnotherBaseFoldsNothing`,
  `schema.TestCollectionBound_OnAnEntryLandsAsItsFlatSpelling`,
  `schema.TestCollectionBound_OnAnEntryIntersectsInEveryOrder`,
  `schema.TestCollectionBound_OnAnEntryWithNoFieldStaysWithItsEntry`,
  `schema.TestRefinement_AValueBoundOnAnEntryBesideATypeListLandsOnItsVariant`,
  `schema.TestRefinement_AnEntryBoundBesideATypeListIsReadAtTheEntry`,
  `schema.TestAllOf_AnEntryBoundTheTypeCannotTakeStaysWithIt`,
  `schema.TestConstraints_AnEntryReadsTheBoundsItsOwnTypeTakes`,
  `schema.TestConstraints_AnEntryCountItsTypeCannotTakeIsKeptWithIt`,
  `openapicases.TestCore_SpellingsHoldTheRecord`,
  `e2e.TestUnionAlone_OnAnEntryLowersAsWrittenAtThePosition`,
  `schema.TestPlacementKept_ReportsComeInTheOrderTheirReadersKeep`,
  `schema.TestPlacementKept_AKeywordFlattenedEntriesKeepAlikeIsReportedByContent`,
  `schema.TestPlacementKept_AValueOnlyOrderTellsApartIsReportedAtThePosition`

### `allof-redeclared-property`

`allOf` intersection folds a field declared in more than one entry into one `Property`
([models](../ir/models.md#the-flattening)), which takes the identity of the declaration whose
pointer, its `allOf` indices erased, is shortest, then least so erased, then least as written,
unless another model carries that declaration. The fold reads every declaration of the field at
once, once every type has lowered, and decides each fact from the whole set, so neither the order of
the entries nor where a component is declared decides what the field holds; declaration order breaks
only a tie, and the merge reports each one. One judgment compares two declarations' types and
returns one result: the same type, either one narrower, two nodes that combine, an overlap,
disjoint, or unrelated. A disjoint pair is unsatisfiable but for a null both declarations admit: no
other value satisfies both. An overlap shares values and is merely not narrowed to one. The arms are
tried in this order. `{}` loses to anything but the node a degraded lowering mints (an enum past its
member budget, an unconvertible const), which is unrelated to every type, and so does an alias of
`{}` that says nothing of its values: as a field's own type it may hold the docs, deprecation and
redaction a reference carries down to the field
([annotations](../ir/annotations.md#what-a-reference-carries-down)), and anywhere else nothing but
where it was declared. Two such types lose to neither: what else each says decides, so an alias of
one is narrower than the other it names, and two aliases neither naming the other are not compared.
The merged field admits null only where both declarations' uses do, so a null an alias's `Base`
admits never makes two declarations overlap where one use admits none:
`{type: string, nullable: true, format: email}` beside `{type: string}` is the email `Scalar`, its
`Base` admitting its schema's null, named by a use admitting none. Where `{}` loses, the chosen
type's own null admission holds alone, since `{}` admits null yet lowers non-nullable. Two bare
primitives compare by value domain and spelling (`integer` against `number`, `uuid` against
`string`, `int32` against `int64`). A `Scalar` or `Enum` against a bare primitive wins over a kind
it equals or narrows (`string` against `format: byte`, or an unknown format over bare `string`), is
disjoint from a kind of another family, or from another string format where neither is `bytes`
(`uuid` against `format: date`), and overlaps any other kind (`uuid` against `format: byte`); for an
`Enum`, that overlap is disjoint where the kind's judge refuses every member, an enum behind an
alias, as a member written beside a bound is, judged by the members of the enum it names, which the
alias can only narrow. A `Scalar`'s kind is that of the values it travels as: its base's, but for a
base its `Encoding`'s `WireType` does not spell, whose values travel as that type, so
`format: unixtime` on an `integer` is narrower than `integer`, overlaps `int64` and is disjoint from
`string`, while `byte` stays `bytes`, which a `string` spells. A string format whose text an
`Encoding` names otherwise, as `http-date` and `contentEncoding` do, has no judge, as `bytes` has
none, since the format's own grammar reads another text: an enum of HTTP-dates beside
`format: http-date` overlaps it. A `Scalar` hoisted for `time`, whose grammar, RFC 3339's
`full-time`, the compiler holds though the table pairs it with no kind
([`string-formats`](#string-formats)), is read wherever a kind is, through an alias too, as a string
format of its own: within `string`, an overlap with `bytes`, and disjoint from every other kind,
`time-local` and `date-time` among them, and from an `Enum` none of whose members it admits. An enum
with no members is refused vacuously, so it is disjoint from any kind it would otherwise overlap,
`bytes` included; an enum with members against `bytes` stays an overlap. A `const`, or an alias of
one, wins when the kind admits its value; where it does not, it is disjoint from a kind with a judge
and overlaps `bytes`, which has none. Against a `Scalar` hoisted for `time`, a `const` is disjoint
where the node refuses its value, and wins where the node admits it and says nothing but its base,
the format and bounds, so a field typed by the `const` loses none of it. Where the node also says
what a `const` can hold beside its value, a description or a deprecation, the two combine in a
`const` holding that too (below); a node giving examples overlaps it, since nothing shows the
`const` admits them. Two enums, two `const`s or two `Scalar`s equal in every field but where they
were declared (IDs, names, whether hoisted inline, and the provenance of the node and of what it
keeps under `Unmodeled`) are one type where both were written inline at the field's own
declarations, in their document, as the same declaration written twice; a node declared elsewhere, a
component or a schema a `$ref` reaches in this document or another, wins over an inline copy of
itself in either order, and two such nodes, declared apart, are one type too: the field names the
one written first, as below, or the one refusing null where the other admits it, and a declaration
the model holds naming the other, at the field or at a part of it, is kept verbatim beside the field
under its pointer below the schema holding every declaration, with an `openapi/degraded-construct`
info, as one position keeps each `$ref` of its `allOf` it does not name. Two nodes are one type, or
one gives way to the other, only where what the two keep under `Unmodeled` writes no relative
`$ref`, or the two admit exactly the same values, each read in its own document and dialect: on the
nodes they lowered to, their bounds, encodings, members and value sets, the text they keep verbatim
read as written whatever names it spells, and on what each `$ref` they keep lands on, alike where
both read it against one base. Under an `$id` naming another URI, or in another document, a `$ref`
spelled alike may name another schema; where it names one admitting otherwise, or that cannot be
shown, nothing shows the two admit the same values, and they overlap. So is one Unmodeled entry kept
under a key two declarations give alike: two `not`s writing one `$ref`, in a 3.0 and a 3.1 document,
keep one Unmodeled entry where the two schemas it names admit alike, and two where they differ in a
bound. An alias adding nothing to what it names, no bound, encoding, member, value or kept text, nor
null, is read as its chain's end, and one adding something by what it is in full; two nodes no other
rule relates are copies, by the rule above, where they admit alike so read: a model, an alias of it
adding nothing and an inline copy of it are one type, the alias, in every order the three are
written. Admitting alike, two copies may document apart. Where the type the field takes, or the part
of its composition holding a copy, does not give each title, description, external link and
deprecation that copy's nodes give, at the same place, or, for one an alias on its chain says,
anywhere on the chain, that declaration is kept verbatim, as a losing one is (below), with an info
`openapi/degraded-construct` at it naming the type kept, and the docs or deprecation of a type it
holds that it gives apart, which that one info says, the intersection of the field's type then
reporting none of its own there; one giving nothing the kept type lacks is dropped unreported. Docs
written on the declaration itself, as beside a `$ref`, fold by the field's own rule (below). Two
`const`s of different values share none, so they are disjoint. Two enums of one closedness, bit-flag
reading and fallback, whose members holding one value say the same of it, are judged by the values
they hold: sharing none, they are disjoint, whatever their value types. Of two value types one
within the other, the narrower says more (`integer` against `number`), so one whose values the other
holds every one of, of the same value type or the narrower, is narrower where it also says all the
other does beside its members, and otherwise the two combine, as do two each holding a value the
other lacks, in an enum of the values they share, of the narrower value type (below), where both
list those values in one order. Two listing them in different orders overlap, since an enum of both
would take its order from one declaration. Two holding one set of values of one value type, or in
another order, or saying the rest differently, two of value types neither within the other (`int32`
against `uint32`), and any other pair of enums, are judged by their kind. Two models alike in every
member but where they and what they name were declared (the same properties in the same order, each
with the same wire name, required flag, visibility, docs, constraints, values and kept text, and the
same catch-all, composition and discriminator, its tag read by position) are judged the same way
where every type they name relates to the other's as the same type, or as that rule relates the two
models: a component wins over an inline copy of itself, a nested object included, in either order,
and two inline copies are one type. A property keeping a relative `$ref` makes them one only where
they admit alike, as above. Two components alike are one type, as above, and models alike in all but
a type that relates otherwise are no copies, so they compose as two models do (below). One judgment
compares at most 64 pairs of models member by member, since a `$ref` to a sibling position adds
width at no cost in document size; past that the two are unrelated and compose, which loses nothing.
An alias is narrower than the type it names, whatever its kind: a reference to it reads all that
type says, and it may say more. One whose chain admits null, as `{anyOf: [E, {type: null}]}` does,
is not, since `E` refuses null: where the chain adds nothing else, docs included, `E` is narrower
and the field holds it, and otherwise the two are judged as below. Against any other type, an alias
whose chain ends in an enum, a `const`, a `Scalar`, a list, a map or a tuple is judged, and a node
it combines into built, as that node holding the bounds the chain and the node say together and each
detail the nearest of them sets, documentation field by field, as a reference to the alias reads it
([annotations](../ir/annotations.md#what-a-reference-carries-down)). So `{$ref: E, description: d}`
and an `allOf` of `E` alone each combine with an enum beside them as `E` would, holding what they
add, and a title over an alias holding a description keeps both. Two aliases of one node are read
only down to it, so they are judged as two `Scalar`s of one base are, and combine in an alias of it.
A chain giving an encoding, bounds no one value states, bounds that a value an enum or a `const`
lists fails or that nothing here judges, such as a `pattern` outside the subset the value
checker reads ([patterns](../ir/values.md#patterns)) on one, any bound on an open enum, which bounds
the values it does not list too, or keeping a relative `$ref` under `Unmodeled` is judged as it is
written. Whatever the arm, a type admitting null through its alias chain is narrower than no type
whose reference refuses null, since a field holding it would admit null all the same: the two
overlap. The top type, which loses before any arm, refuses no null whatever its reference says. Two
lists, two maps with one key, or two tuples of one length are judged by their parts: each element,
value or position, with what may follow a tuple's last, judged as a pair a level down, null
included, nested up to a bound; their bounds, a keyword with no order (`pattern`) given two ways
combining; and what else each says, read as two `Scalar`s are but where each was declared: encoding,
documentation, examples, deprecation, XML hints and `Unmodeled`. Two `Scalar`s of one base and
encoding are judged by their bounds and what else they say the same way. A node says all another
does of a part where its member is the narrower or admits null no more widely, its bounds say all
the other's do, or it sets every detail the other sets, alike. Two saying one set of values are
judged as two equal enums are where they say the rest alike; where they do not, they are two types
declared apart, which overlap, but for two `Scalar`s, then judged by their kind. Otherwise the one
saying all the other does in every part is narrower, and two each saying what the other lacks
combine in a node holding both (below), unless they give one detail differently, or one gives
examples the other does not, since nothing shows that node admits them, which leaves them an
overlap. Members that combine, or that compose as two models or a model and a map or a union do
(below), make their containers combine, so lists of two models combine in a list of a model
composing both. Disjoint members still overlap where both admit null, or where both containers admit
the empty one, and members related otherwise leave their containers so. A tuple that a container or
another tuple holds is not compared, since a tuple has a member per position where any other node
has one, and comparing them nested would cost its width to the power of the depth. A structure is
narrower than one it says it is: a model than what it composes through `Base` or `Mixins`, read
through aliases, up to 64 types for one question. A model, a map or a `const` object is narrower
than a model saying nothing but `type: object`, and two such models are judged as two equal enums
are. That model says nothing at all but where it was declared, and an alias of it is not one, since
an alias may say more: a type composing another still reaches it, while one narrowing a bare object
does not, so a title or an example there would be lost. Any other pair is judged by what the two
types hold, an alias as the type it names and a `const` object or array as a structure of that
instance type: disjoint where their kinds share no value, or a value type and a structure hold
together, or two structures of different instance types hold together; an overlap where their kinds
share values or a `const` and a type that ends in a kind hold together, but for the `time` node
above, or a `const` of its value; and unrelated where nothing says what they share, as between two
models neither of which composes the other, a model and a map, a list and a tuple, an opaque scalar
and a kind, a union and a type neither holds, or an external and anything else. A type within a
variant of an untagged union is narrower than the union, as is a closed untagged union every variant
of which is within a type than that type, since an open one admits a variant it does not list; of a
`oneOf`, the type must be within one variant alone and disjoint from every other, since a `oneOf`
refuses a value two variants share. A tagged union holds neither: a discriminator routes by a tag a
variant's values need not agree with. Nor is a type within a union holding a bound of its own kind,
or reached through an alias that holds one, since each bounds the values of its kind whichever
variant holds them, which the variants do not say; a bound of another kind, as `maxLength` is beside
`integer`, says nothing of the type's values. One judgment reads at most 64 variants, past which the
two are unrelated. A structure whose source admits every instance of the other's kind is the
exception to the disjoint pairs, as `properties` alone constrains objects and admits a string, and
`{allOf: [{$ref: Obj}], properties: …}` over `Obj: {properties: …}` admits every integer: what it
admits is read as [`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) reads a conjunct, through
its `type`, its `enum` and `const`, its `allOf`, `oneOf` and `anyOf`, the keywords beside a `$ref`
and what each `$ref` lands on, and for a variant of a union, a distributed one among them, what the
schema writing the union admits too, and each schema holding that one in turn as an `allOf` entry or
a union branch, up to the first that is neither: a union written in an `allOf` entry of
`{type: object}` admits no array, however deep the entry. A schema read as an `allOf` entry and no
union's branch is read alone. It admits a kind whole only where no keyword it takes in refuses some
instance of that kind while admitting others: a value set, a numeric or a string bound, a `format`,
and a keyword applying to arrays or to objects alone, `items` or `required` among them, each admit
their kinds in part, but for one whose schemas, applied to the instance's parts, each state nothing,
as `items: {}` and `additionalProperties: true` do; and a union admits a kind whole where a branch
does and, for a `oneOf`, which refuses what two branches admit, no other branch admits it. So
`{minimum: 5}` and `{format: int32}` each admit some integers and not every one, and a structure
composing one of them, as `{allOf: [{minimum: 5}], properties: …}` does, is judged against `integer`
as a structure stating its type is; an `allOf` entry stating a value set, or naming a union of an
object and another kind, makes no structure but a refinement
([`allof-refinement`](#allof-refinement)). The conflict is reported and the declaration the field
does not take is kept verbatim, since a field of either type alone would lose what the other says.
Where that read meets what it does not follow but which could refuse a value of some kind, a `not`
holding a schema saying more than a type, an `if` whose `then` or `else` the read does not follow, a
`dependentSchemas` holding a schema, a `$dynamicRef` or a `$recursiveRef` the bindings read as no
`$ref`, a cycle of conjuncts or a `$ref` landing on no schema, the structure reads as stating its
type; a `not` of a schema stating only a type refuses that type's instances alone, and a `not` or an
`if` written `null` is the keyword left out ([`null-schema`](#null-schema)) and refuses nothing. An
`if` is read per kind by that same read of its `if` schema and of its `then` and `else`, each
read as any schema is, one left out admitting every kind: a kind whose every instance the `if`
admits is subject to its `then` alone, as that branch admits it, whole or in part, a kind it admits
no instance of to its `else` alone, so, and any other kind to either branch, admitted only in part.
A keyword narrowing within a kind removes none: `{if: {type: string}, then: {maxLength: 2}}` admits
every kind, strings in part, and a branch the read does not resolve, one leading back to the schema
writing it, is not followed. So
`{if: {minimum: 0}, then: false, else: {type: string}}` admits nothing, no number subject to either
branch and every other instance to the `then` alone, and
`{if: {required: [k]}, then: {type: object}, else: {type: integer}}` admits no integer, as
`required` holds for every instance that is no object, and
`{if: {minimum: 3}, then: {type: object}, else: {type: integer}}` some integers. An `if` schema the
read does not resolve, one leading back to the schema writing it or one written down an `allOf` entry
whose dynamic reference is read unexpanded beside another conjunct, is read as admitting some
instances of each kind, so each kind is subject to either branch. An alias whose chain ends at the
top type yet says something of its values, as `{not: {type: string}}` lowers to, is judged against a
type ending in a kind by the same read of its source and of each alias below it: disjoint where one
admits no instance of the kind, as `{not: {type: integer}}` beside `integer` is, a conflict; the
other type narrower where each admits every instance and a type replacing the alias loses nothing it
says, what a node declared apart keeps verbatim staying where it is declared, as
`{not: {type: string}}` beside `integer` is; and an overlap otherwise. A value type or a structure
of another instance type is narrower than it, in either order, where it and each alias naming it
hold no more than an alias of `{}` may to be read as `{}`, and overlaps it otherwise, since a type
replacing it would lose what it holds. So a structure written at the declaration itself, which keeps
its docs, deprecation and redaction on its own node, overlaps a value type or a structure of another
instance type where it holds any of them; one a `$ref` reached carries them down to the field. Two
such structures of different instance types overlap, sharing every value of a third. The source is
read in the document holding the composing model, so a structure another document declares reads as
stating its type. A pair gets the same result as a field's types and as two containers' members, but
for tuples, above.

The field takes the type of the declaration whose type is the same as, narrower than, or combines
with the most declarations' types. Of those holding as many, the later wins, where a spec writes the
specialization, as the flattening reads it ([models](../ir/models.md#the-flattening)): a failure
response composing a success envelope and then a failure schema takes the failure's `success`. Of
declarations of one type at distinct nodes, as copies of one schema are, the node written first is
taken for the rest: in the document listed first, then at the pointer that sorts first token by
token, an index read as a number, then by ID, so no order of the declarations decides which the
field names, and a declaration the model holds naming another of them, declared apart, is kept as
above whichever declaration was chosen. A node's notes, its examples and a `readOnly` or `writeOnly` it
keeps say nothing of what it admits, and neither does a bound or a `format` it keeps verbatim that
applies to none of the other node's kinds, read by `typeformat.InstanceKindsKeywordAppliesTo` (a
numeric bound to numbers, a length or a `pattern` to strings, an item or property count to arrays or
objects, a `format` to the JSON types the format table lists it on, or every kind where it lists
none), as `minimum` kept beside `type: string` is. So two nodes differing in them alone are one
type, and neither gives way to the other as a copy does, since each keeps what the other lacks; a
copy only the model holds that says a note the node the field takes does not gives it to a node the
merge builds of the two, and one saying a note otherwise is reported and kept verbatim, as a fold
reports a detail, but for one kept under `Unmodeled`, which the node holds as below. A `format` an
alias of the top type keeps, beside a bare kind it applies to and that the format table pairs it
with, combines with that kind at the format's primitive where the alias keeps nothing else applying
to it, no encoding and no bound: `{format: uuid}` beside `string` is `uuid`, in either order,
holding what else the alias says. A declaration's type within every other's is the intersection, and
it is chosen whatever the order. Each declaration whose type the chosen declaration's is the same as or
narrower than, or combines with, folds into the field, which adopts its shape detail; every other
one is dropped. So `int32`, `uint32` and `uint16` fold to `uint16` with nothing dropped, in every
order, while `int32` and `uint32` alone keep the later declared and report the other.

Two nodes that combine say what no declared node says, since each adds what the other lacks. The
field takes a node the merge mints: all the chosen declaration's node holds, with what each
declaration combining with it adds. Its bounds fold as a property's do, below; each detail the
chosen declaration leaves empty is taken as a reference to that node would read it; an enum's values
are cut to those every one holds, in the order the chosen declaration lists them; and each member is
built from theirs a level down, composed or combined with theirs in turn, at a position of its own
beneath the field's (`/items`, `/additionalProperties`, `/prefixItems/<n>`). That position is named
beneath the declaration naming the field whether the declaration writes the container or a `$ref`
there reaches it, so it may be one the source does not write; the member's own position would give
one ID to two fields building different members of it. A `const` combining with a `Scalar` is the
node, holding what the `Scalar` says beside its values. So `minItems: 1` beside `maxItems: 5` is one
list holding both, a described list of `integer` beside a list of `int32` one list of `int32`
holding the description, `[a, b]` beside `[b, c]` the enum `[b]`, and lists of two models a list of
a model composing both, each in either order. Every node it mints is anonymous, in the `composed`
namespace, an enum's members too, and derives from its position: the declaration naming the field,
as a composed model does below, or a position beneath it. Where two declarations combining with the
chosen one give one detail differently, the later's is taken and the earlier reported and kept, as a
property's detail is, but for what they keep verbatim under `Unmodeled`, which the node holds as one
position holds what its `allOf`'s entries keep ([`allof-inline-residue`](#allof-inline-residue)): a
key every node keeping it keeps alike once, as the first written keeps it, under that entry's reason
and with no report of its own, the declaration's own lowering having reported it; and a keyword they
keep apart under one key per declaration the model holds alone, the declaration's pointer below the
schema holding every declaration, holding an object of each keyword that declaration keeps apart,
under `degraded_lowering`, with one info `openapi/degraded-construct` at the declaration. So
`{type: string, minimum: 1}` beside `{type: string, minimum: 2}`, which admit every string alike, is
a `string` alias minted at the fold's key keeping `openapi:allOf/0/properties/p: {minimum: 1}` and
`openapi:allOf/1/properties/p: {minimum: 2}`, in either order. A `minLength` or `maxLength` kept
verbatim on a node of a text kind, as a text bound over a text of another kind is, is read by its
keyword as a bound, as the fold's held reader reads it: two nodes keeping one length at counts apart
each say what the other lacks, so they combine in such a node, which keeps the narrowest, the least
`maxLength` or the greatest `minLength`, under its own key, as the first written giving it keeps it,
and each other declaration's under its key as above, in either order. So a looser length kept
verbatim stays in the document, where a looser bound the IR types is owed nothing. One another model
brings keeps its own on its node there, and the enum of no member below, which keeps each
declaration whole under that key, keeps only the keys kept alike. Where no node holds every
declaration combining with the chosen one, as when three combine in pairs but no member holds all of
theirs, or no value is in every enum, the field keeps the chosen declaration's node, and each
declaration combining with it is dropped and reported as an overlap. Where the declarations leave
the chosen declaration's node as it is, because only a keyword with no order differs, the field
keeps that node and nothing is minted.

Two models neither of which holds the other are the exception, and so are a model and a map or a
union, since an instance satisfying both is a value of a type neither names. Where the declarations
whose types no other declaration holds are two or more models, maps or unions, each named directly
or through an alias, and one of them a model, the field's type is a `Model` the merge mints:
anonymous, holding no property of its own, and composing each of those types once as a written
`allOf` of them composes ([`allof-classification`](#allof-classification)). The one written as the
only `$ref`, or else the first `$ref` whose type takes part in a discriminator hierarchy, is its
`Base`, and the rest are `Mixins` in declaration order. The fold reads the hierarchy off the source
as a written `allOf` does: the declaration writes a `$ref` whose run ends on a schema declaring a
discriminator or composing, at any depth, one that does, read in the declaration's own document.
Two models composing one set of parts are copies whatever order they list their `Mixins` in. So a field declared as `Meeting` and as an inline object
names one type holding both, whichever entry comes first, rather than flattening them into one
property list. Whatever another declaration's type holds adds no conjunct: a `{}` or an alias of it
read as one, a model saying
nothing but `type: object` beside one saying more, and a model another declaration composes. Two
models saying nothing, declared apart, are one type, as two components alike are, and an object
saying anything else composes, so what it says stays reachable. Two
aliases of one model are two types, each able to say more than the model, so they compose, and so
does an alias of a bare object beside another model. Any other type beside them (a kind, a list, a
degraded node, an alias of `{}` saying something of its values), or maps and unions with no model
among them, leaves the choice to the rule above. Every declaration then folds into the
field, so none is dropped for its type, and each conjunct keeps the node its own pointer denotes.
The minted model's ID is in the `composed` namespace ([identity](../ir/identity.md#the-id-grammar),
[models](../ir/models.md#composition-beside-a-union)), so no `$ref` reaches it, and derives from the
fold's key, which its provenance records: `<schema>/allOf/properties/<name>`, the schema the
narrowest holding every declaration, where no schema is written, since an `allOf` holds entries by
index. So the key is a function of the set of declarations, which no order moves, and a model and a
wrapper it flattens folding different sets hold them in different schemas. Folds of one set share
the one node, as the variants of a distributed union do. Every node a fold mints takes the field's
name as its hint, a node beneath it the field's with its position's suffix, and none reads a
declaration's `title`.

A `$ref` to an `allOf` entry or wrapper makes a model carrying the declarations under it and not
the others, so one declaration can belong to two models whose fields differ. Where a node lies at a
schema inside the one holding every declaration that holds the first, the field is a different
property from that node's: it takes a `PropertyID` in the `composed` namespace, derived from the
fold's key, and its provenance points at that key, and the model's discriminator follows it. Every
other fold retains the identity of the declaration its pointer chooses, which the walk has already
handed out.

The relation between kinds is stated over JSON instances, so that a narrowing, which is adopted
with no finding, holds in every reading. Its value-domain half is `PrimitiveKind.StrictlyWithin`
([primitives](../ir/primitives.md)) and its spelling half is the string rows of `formatTable`
(`string-formats`): a format refines `string`. Only exact containments are edges. OpenAPI floats
round, so `format: float` admits every finite number in its range; a bounded integer width sits
inside either float width by rounding, while `integer` merely shares the values a float width holds.
That containment holds of instances and not of values, so `int32`, `uint32`, `int64`, `uint64` and
`integer` against `float32`, and `int64`, `uint64` and `integer` against `float64`, are overlaps,
and reported.

A narrower type wins in either order, the intersection being that type, and is no drop. The merged
field admits null only where every declaration folded into it does, and a null any of them writes is
judged against that: a `default: null` or a null example is refused where the merged field does not
admit null, a declaration of the field's own type included. The top type admits null whatever its
bit says, and one folded under another type says nothing of null. A declaration admitting null
alone is within one the value checker (`ir.ValueChecker`) says admits null,
disjoint from one it says does not, and unrelated where it cannot tell; two value sets sharing no
member but null intersect at null alone, the closed `Enum` of no member at the fold's key behind a
nullable reference, which keeps each set a declaration the model holds alone gives verbatim under
the key its pointer below that schema names, with an info `openapi/degraded-construct` each. A
`default` or `examples` a declaration gives is refused only where something shows the field does not
admit it, judged per keyword and all or nothing: the run's value checker judges it against
the field's type, a union by its variants, a model by its composition, a kind by its grammar, the
`full-time` grammar where a `Scalar` is hoisted for `time`, and the constraints a node carries, each
bound, `multipleOf`, a length counted in code points, an item or property count, `uniqueItems` and a
`pattern` in the subset the checker reads ([patterns](../ir/values.md#patterns)), while what it
cannot read, a `pattern` outside that subset or a step past the digits it reads, leaves the value
unknown, and unknown refuses nothing. A keyword another declaration keeps verbatim with no IR home
is read by its keyword. Every declaration's value is held by the same checks to each bound the field
keeps that another declaration brought, on the property or on a node, and to the bounds its own
declaration states on the property, which bind it as the same bounds on its type's node do:
`{$ref: T, minLength: 8}` refuses a shorter default as a `T` holding `minLength: 8` does, whether an
`allOf` entry or a part's member writes it, whichever type the field keeps, its own or one narrower.
A node the merge builds can hold members or values the declaration's own does not, so a value
written beside it is judged against that node, and a composed field refuses a value one model it
composes refuses. A value the field does not take is reported in an info
`openapi/degraded-construct` at
each declaration that wrote it, which is kept verbatim beside the field. Of the values it takes, the
last written is chosen, and a declaration giving another is reported and kept; two values are one
where they are one JSON value, a number by its magnitude and an object by its members in any order.
Values are refused before one is chosen, so a value the field takes is never lost to a refused one
written after it.

Constraint keywords fold over the declarations folded into the field, each taking the value that
says what they all do, so no order decides it. A declaration's are those its property holds and,
where the fold composes the field's model, those of the node it owns, which its property leaves to
that node ([`constraints`](#constraints)): the composed model lies at no position of its own and
holds none, so the field holds them. Where the field's type is one declaration's node, or one the
merge builds holding the bounds the nodes say together, the bounds stay on that node. `minimum`, `exclusiveMinimum`, `minLength`,
`minItems` and `minProperties` take their largest value and `maximum`, `exclusiveMaximum`,
`maxLength`, `maxItems` and `maxProperties` their smallest, by magnitude, a number written two ways
keeping the spelling of the declaration written first; `uniqueItems` holds where any declaration
sets it. A bound and its
exclusive form are two keywords, each folding alone, and both apply. `multipleOf` takes whichever
value is a multiple of the other, and otherwise their least common multiple, a number no
declaration wrote, whose multiples are exactly those both admit. `pattern`, `patternMessage`,
`precision` and `scale` have no order and no one value saying two of them, so the last declaration
to set one keeps it, as does `multipleOf` for two steps, but for one number spelled two ways, which
is one step whatever its length, where either's numerator in lowest terms, or their common
multiple's, passes 1,024 digits, or where a step's digits carry a power of two or of five past the
4,096th beside that numerator, as `5^5000e-5000` does: bounds every step an intersection folds in
and the intersection itself, so steps intersect alike in every grouping, and a step past them is
refused before its arithmetic is read. The title, description, external links, deprecation, XML
hints and each `Unmodeled` key fold over every declaration, the last to give one keeping it, and a
declaration giving one differently is reported and kept; of two keeping one `Unmodeled` entry alike,
the one written first is the field's, in the document listed first and then at the pointer written
first, compared token by token with an array index read as its number, so `allOf/9` comes before
`allOf/10`, since two files each holding one schema write the same pointers. An entry two
declarations write alike is one where it writes no relative `$ref`, or both read it against one
base: under an `$id` naming another URI, a `$ref` spelled alike names another schema.

A field keeping a declaration's identity keeps that declaration's pointer, and either way it
names the heuristic that promoted its deprecation or its redaction from an extension, wherever the
one it keeps came from, and no other. So a field names one source. `Provenance` holds one pointer, and what a
folded declaration adds lands on the field with no record of which wrote it, so writing a keyword on
one entry or on another compiles to the same `types`. A list of the declarations on `Property` was
weighed and declined: it would say which declarations contributed and not which wrote each keyword,
no consumer reads either, and a consumer needing it can take it as an ordinary versioned change ([IR
version](../ir/ir-version.md)).

The IR has no combinator for "string here, integer there", nor a second slot for a `pattern`,
default, title, description, external link, examples, deprecation or XML hint another declaration
already fills, so
whatever of a declaration the fold cannot carry has nowhere to sit on the merged property, and with
nowhere to sit it would go nowhere at all: a release in which a losing entry's type or default
changed would produce no change in the document, which a consumer diffing two versions reads as
nothing having happened. The losing declaration is therefore kept verbatim, as the document wrote
it, in `Unmodeled["openapi:conflicting-redeclaration<pointer>"]` under `degraded_lowering`, keyed by
its own JSON Pointer so a field three entries type three incompatible ways keeps an `Unmodeled` entry for each
of the two that lose, and with the entry's `Provenance` locating that declaration rather than the
merged property. The
source node is kept rather than the IR values the merge dropped:
[unmodeled](../ir/unmodeled.md) defines an `Unmodeled` value as the source construct, a
`TypeID` is a compiler-minted registry ID that `irverify`'s reference walk cannot see dangle inside
a byte slice, and one node keeps everything the redeclaration said at once — a `$ref` as the `$ref`
written, a nullability, a default.

Preservation is owed wherever something is dropped, which is wider than the disagreements worth a
warning, and nothing is owed for what the field implies. A broader type and a looser bound say no
more than the field does, and a release changing either changes no value the field admits, so
neither is kept or reported. Each diagnostic sits at the declaration that was passed over and names
the one whose say the field took. A dropped declaration is reported against the chosen declaration as an
`openapi/conflicting-redeclaration` warning where their types are incompatible — disjoint kinds
(`string` against `integer`, `uuid` against `date-time`, `time` against `time-local`), an enum none
of whose members the other kind admits, two `const`s of different values, a `const` against a node
ending in a kind that the value checker says refuses its value, two enums sharing no value,
a scalar against a structure or an alias of the top type admitting none of the scalar's kind, as one
stating its instance type does or `{if: {minimum: 0}, then: false, else: {type: string}}` beside
`integer`, two structures of different instance types each stating theirs, or two lists or maps
whose members share no value where one is never empty. Types that share values but that the merge
does not narrow to one (`int32` against `uint32`, an enum of `integer` against an `int32` that
admits one of its members, a `const` against a node that ends in a kind admitting its value, but for
the `time` node above, or against a `const` of its value saying more, two `Scalar`s of different
encodings, such as `format: hex` against `format: byte`, which no one node holds, two nodes saying
one set of values differently, two enums listing the values they share in different orders, two
enums of value types neither within the other sharing a value, two nodes giving one
detail differently or examples only one gives, a structure or an alias of the top type admitting
some instances of a kind beside that kind's bare primitive, `string`, `integer`, `number` or
`boolean`, which holds every one, or two lists or maps whose members share only null
or share nothing while both admit the empty one) are named in an info `openapi/degraded-construct`,
and so are two types the merge cannot show to share a value or to share none, saying only that (a
`const` against a kind with no judge or a node whose value the value checker cannot judge,
a structure or an alias of the top type whose source the read does not follow, or that admits some
instances of a kind beside a type narrower than that kind, as `int32` or an `email` node, two nodes
each saying of its values what the other lacks where no one node holds both, as two patterns, or two
nodes alike but for references not shown to land alike), lowered as an overlap, and two types the judgment does not compare (a list and a tuple, a map or a union with no
model to compose with, an opaque scalar, a node a degraded lowering minted, or models beside a type
that prevents them from composing), since which of them the field takes then follows declaration order.
No declaration is dropped without a diagnostic. A dropped declaration's `default`, constraints and
examples go with its type rather than folding onto the chosen declaration, and so does each entry
its property keeps verbatim under `Unmodeled` for want of a home on its type, as `properties` beside
an `allOf` lowered to a use of one of its entries is, which the declaration kept verbatim holds; one
saying something of the field, a note, a use-bound keyword or an extension, folds as its docs do.
They describe the shape that was passed over, and adopting them
would leave one field asserting two contradictory things, with nothing downstream comparing a
value's kind to its property's type; this is keyed on the type being dropped, not on the drop being
called a conflict. A declaration folded into the field is reported as well where no one value says
what it and the field say of a constraint keyword, an `openapi/conflicting-redeclaration` warning
naming the declaration the value was taken from, or where it gives a detail differently from the one
taken, an info `openapi/degraded-construct`; differing only in nullability, it takes no entry: the
merged field admits null only where every folded declaration does, which is the conjunction a single
schema's null answers fold under ([`nullable`](#nullable)).

The fold waits for every type to lower because the judgment reads the nodes the declarations name, a
component declared after the schema composing it or a node a `$ref` into another document promises
among them; it finishes the model before any other decision reads it
(`compilerkit.TypeInterner.QueueFixupFirst`), so a form part's flags read the merged field. A
fold judges every pair of declarations, so it judges 64 of a field's declarations at most, the first
64 written, in the document listed first and then at the pointer written first, as above, whatever
the order of the entries; each written after them is kept verbatim, unjudged, under an
`openapi/budget-exceeded` error where the first of them is written, which remains where pruning
removes the member the fold decided. The ties among those judged still follow the order the walk
meets them in.

A member a model's composition declares more than once folds the same way, wherever the declarations
are written, so a `$ref` entry and the schema it names written inline in its place fold alike, but
for a tie inside the entry: an entry brings its member already folded, so a declaration that was
passed over in a tie there no longer counts toward the type holding the most declarations, as it does
where the entry's schema is written inline. The flattening ([models](../ir/models.md#the-flattening)) would
otherwise take the model's own declaration over an entry's, and of two entries the later, and judge
none. Once every lowering has returned, one settlement folds, on each model, every member its own
declarations or its `allOf` entries decide more than once, asking the run's context before each
model. Each entry brings the declaration the flattening of what it names takes, which a model
settled first holds folded from every other its composition gives the member, and one another
entry's composition holds, however deep, lies within that entry's, so it brings nothing. A
declaration an entry brings is judged where its type is written, as an inline one is: a member a
part settled keeps its first declaration's identity whichever declaration gave its type, so the part
records where the nodes of that type are written: at the declaration whose node the member keeps,
or, for a node the fold built, where it lies and at the declaration writing each node it holds, of
which it reads 128 at most. A node written at none of them reads as a schema a `$ref` reached. A
value a declaration gives is read against the field's type the same way, at each place the type's
nodes are written, which for a node the fold built is not the chosen declaration's alone. Each
model settles after every model it composes, however deep a hierarchy nests, so the order components
are declared in decides nothing, nor their names. The models of a cycle of compositions settle as one
unit: each name's declarations, every model's own and those parts outside the cycle bring, fold
together, every model taking the result at an identity of its own, and each report is said once,
deciding every model's member; a node the fold mints lies at `<model>/allOf/properties/<name>` for
the model of least ID. The declarations fold in one fold, as a model's own do, in the order they are
written, so the cycle keeps and reports what that fold keeps and reports: a declaration the field
combines with, as a number with an integer, is combined, whichever declarations are written between
them, and a ring of models redeclaring a member as objects gives every model one model composing
each declaration. Past the fold's bound of 64 the cycle is cut as a model's fold is: the 64 written
first are judged, the rest kept unjudged with the one `openapi/budget-exceeded` error at the first
of them. The declarations are read in the order the source writes them, a `$ref` entry's where the
entry is written and the schema's own `properties` after its `allOf`; a union branch distributed
into a variant reads before the rest. A declaration an entry brings stays declared on its own model,
so it is not kept verbatim. A report names a declaration in a document other than the one it lies in
with that document's name, and one in its own by its pointer alone. It opens with the field, then
names the declarations, the one whose say the field took first, and what becomes of the other, and a
type as an author wrote it: by the name its source gives it, a primitive by its kind, and any other
by its kind in words, `an object` or `a list`, never by an ID. The fold names no model in it, so
every model composing the declarations draws it alike, and the run names them as it says it once. A
report about a field sits at, and names, the place that writes the value it speaks of: where a
declaration is written, a `$ref` property at the property whatever its value comes through, and, for
a member a part settled, where the declaration it took that field from writes it, for a field it
took from one declaration, its title, description, external docs, default, examples, deprecation,
XML hints or a key kept under `Unmodeled`, the first written of those giving the value. A field
several declarations give together, its type, its bounds or its visibility, belongs to its type: a
report about it sits at the one place that type is written, or else where the member is written, or,
for one written nowhere, as a member only a part's entries declare, at the pointer of the model
whose composition settled it. Every report of the fold sits where it names the declaration it is
about, in that declaration's document, never at the entry bringing it, and names no node beside that
place (`Provenance.Node`). It lists what else it concerns
([provenance](../ir/provenance.md#related-places)). A report about two declarations lists first the
place of the one whose say the field took, as its message names it: of the declarations giving what
that one gives, the one written first, in the document listed first and then at the pointer written
first, as above, so no order of the entries decides which it names. Of a bound, what it gives is the
value every declaration agrees on, though one combined after the conflict moved it, and of a bound
several combined into a value none of them gives alone, as a common step of 6 from 2 and 3, the
place is the first written of those stating the keyword. No report names as chosen the declaration
it parts from. A refusal, about one declaration, lists none. Each then lists every member it
decided, one model's or each of several, in ascending order of their IDs, each at the source and
pointer of the model declaring it. Every model composing the declarations draws a report alike, so
the run says it once, after pruning
([`unreferenced-anonymous-types`](#unreferenced-anonymous-types)): a member pruning removed leaves
the list, a report left deciding none goes, since the document no longer holds what it decided, but
for an error, which stays, so pruning changes no compile's outcome, and reports alike but for the
members they decided are one, naming after the field each model holding it by its pointer, in the
order they are written, `field "x" of M1 and M2`. A consumer counting the warnings counts one per
pair of declarations, member and outcome, two models keeping opposite declarations of one pair
reporting one each. A member the model declares itself retains the identity of the first of its own
declarations, unless another model holds that declaration too, as a node interned at the `allOf`
entry writing it does, or as the variants of a distributed union share the rest's; that one, and
one only entries declare, the model declares in the `composed` namespace at
`<model>/allOf/properties/<name>`, where no schema is written, so it, and a node its fold mints,
name an overlay that wrote every entry and declaration it is assembled from. A model the merge
composes, a distributed variant or a field's composition, shares its pointer with the schema written
there, which may settle a member of that name too, so it declares one an `allOf` deeper, at
`<model>/allOf/allOf/properties/<name>`, and no two models name one member. The member is required
where the model's `required` names it, which the name then leaves, and a discriminator naming the
model's own declaration, or by its name a member only entries declare, names the member
([`discriminator`](#discriminator)). The registry does not record which heuristic made a brought
declaration secret, so a secret one's `Provenance.Inferred` marker comes with its redaction, as a
deprecation's does. A model the fold composes for a member lists its parts as the entries bringing
them are written, and settles in turn, through 8 rounds; one nested deeper is left as its entries
declare it, with an `openapi/budget-exceeded` error. What a model's parts bring is read only for the
names more than one model declares, so a hierarchy costs its depth again at each level only where
every level adds such a name, or composes a model redeclaring one it holds. Whether that declaration
lies within the hierarchy is read off an index of the composition, built once a round, at any depth.
A run reads at most 16,777,216 of their declarations, a read of a model not settled yet, as one
composing itself is, counting each type and entry its flattening walks too; past that each model
left folds its own declarations alone, with an `openapi/budget-exceeded` error at the first. Any
anonymous type node lowered for a declaration a fold superseded or replaced and left unreachable is
removed by post-settlement pruning ([`unreferenced-anonymous-types`](#unreferenced-anonymous-types)).

- Cases: `allof-conflicting-type`, `allof-narrowing-redeclaration`, `allof-redeclared-models`,
  `allof-redeclared-bounds`
- Codes: `openapi/conflicting-redeclaration`, `openapi/degraded-construct`, `openapi/budget-exceeded`
- Tests: `merge.TestFold_NullabilityIntersectsWhenTargetsAgree`,
  `schema.TestRefinement_AnIfBranchNarrowingWithinAKindRemovesNone`,
  `schema.TestAllOf_ANullableRestrictionNarrowsAPlainRedeclaration`,
  `merge.TestReportOnce_SaysEachFoldReportOnce`,
  `merge.TestReportOnce_NamesEachModelOnceByItsPlace`,
  `merge.TestTypeNamed_NamesATypeAsItsAuthorWroteIt`,
  `e2e.TestConflictOnce_IsReportedOncePerPairOfDeclarations`,
  `e2e.TestConflictOnce_AModelsOwnDeclarationsListTheMember`,
  `e2e.TestConflictOnce_InlineCompositionsAtOperationsAreOneReport`,
  `merge.TestFold_ADroppedTypeIsKeptEvenWhenItDoesNotConflict`,
  `merge.TestFold_ALosingDetailIsKeptAndReported`,
  `merge.TestFold_TitleAndExternalDocsFoldLikeDescription`,
  `merge.TestFold_ANarrowingIntersectsNullability`,
  `merge.TestFold_ADroppedTargetKeepsTheChosenDeclarationsNullAdmission`,
  `merge.TestFold_TheJudgmentsAnswerIsWhatIsReported`,
  `merge.TestFold_RedeclaredModelsCompose`,
  `merge.TestFold_OnlyTwoOrMoreModelsCompose`,
  `merge.TestFold_AComposedFieldIntersectsNull`,
  `merge.TestFold_AComposedFieldKeepsEveryDeclarationsDetail`,
  `merge.TestFold_AComposedFieldHoldsTheBoundsOfEachDeclarationsOwnNode`,
  `merge.TestOwnBounds_ReadsTheNodeADeclarationOwns`,
  `e2e.TestCompile_AMemberTheRedeclaredPropertyFoldComposesKeepsItsBounds`,
  `merge.TestFold_AComposedFieldAdoptsWhatItsCompositionAdmits`,
  `merge.TestFold_ComposesOnlyTheDeclarationsItJudges`,
  `merge.TestFieldSpan_NamesEachSetOfDeclarations`,
  `merge.TestFold_AFieldAnotherModelCarriesTakesAnIdentityOfItsOwn`,
  `merge.TestPropertyIndex_ADiscriminatorFollowsItsFieldToANewIdentity`,
  `merge.TestSelectBase_ChoosesAsTheRuleSays`,
  `schema.TestAllOf_AFieldRedeclaredAsTwoModelsComposesThem`,
  `schema.TestAllOf_AComposedFieldKeepsADiscriminatedBase`,
  `schema.TestAllOf_AComposedFieldChoosesTheBaseAWrittenAllOfDoes`,
  `schema.TestAllOf_EveryDistributedVariantSharesOneComposedField`,
  `schema.TestAllOf_AnAliasIsJudgedAsTheTypeItNames`,
  `schema.TestAllOf_RelatedStructuresAreNotCalledAConflict`,
  `schema.TestAllOf_ATypeHoldingAnotherTakesTheField`,
  `schema.TestAllOf_AnObjectSayingMoreThanItsTypeComposes`,
  `schema.TestAllOf_AnAliasOfTheTopTypeAddsNoConjunct`,
  `schema.TestAllOf_AStructureStatingNoTypeAdmitsEveryOtherKind`,
  `schema.TestAllOf_AnUntypedStructureKeepsWhatItsDeclarationWrites`,
  `schema.TestAllOf_AnUntypedReadPassingOverAKeywordKeepsTheConflict`,
  `schema.TestAllOf_ANullNotOrIfIsTheKeywordLeftOut`,
  `schema.TestAllOf_ADistributedVariantIsReadWithItsUnion`,
  `e2e.TestCompile_AFieldRedeclaredAsAStructureAdmittingItsKindIsNotAConflict`,
  `e2e.TestCompile_AStructureAdmittingPartOfAKindSharesItsValues`,
  `e2e.TestCompile_AVariantIsReadWithEverySchemaHoldingItsUnion`,
  `schema.TestVariantHolders_ClimbsEverySchemaHoldingAUnionBranch`,
  `schema.TestAdmissionOf_PartialIsWhatAKeywordRefusesInPart`,
  `e2e.TestCompile_ANullNotOnAStructuresEntryIsTheKeywordLeftOut`,
  `schema.TestAllOf_ASourceIsReadOnlyInItsOwnDocument`,
  `merge.TestTypeJudge_ModelsAlikeAreCopies`,
  `merge.TestTypeJudge_ModelsKeepingAReferenceAreAlikeUnderOneBase`,
  `merge.TestFold_ModelsAlikeAreOneType`,
  `merge.TestTypeJudge_ModelPairsStopAtTheirBudget`,
  `merge.TestTypeJudge_NestedModelsCostTheirBudgetNotTheirWidthToTheDepth`,
  `schema.TestAllOf_ModelsAlikeAreOneType`,
  `schema.TestAllOf_AModelComposesWithAMapOrAUnion`,
  `merge.TestTypeJudge_UnionVariantsStopAtTheirBudget`,
  `schema.TestMembers_AUnionBoundedBesideItIsNotTakenForAVariant`,
  `merge.TestPropertyIndex_PlacesADeclarationAtTheEntryBringingIt`,
  `merge.TestPropertyIndex_SettlesAMemberItsEntriesDeclareApart`,
  `merge.TestPropertyIndex_ReadsAnOwnDeclarationWhereTheWalkMetIt`,
  `merge.TestPropertyIndex_SettlesTheMembersOnlyEntriesDeclareByWireName`,
  `merge.TestTypeJudge_AUnionsVariantIsJudgedAtTheUnionsSite`,
  `merge.TestPropertyIndex_APromotedRedactionBringsItsMarkerInEitherOrder`,
  `merge.TestPropertyIndex_KeepsTheIdentityOfTheDeclarationItHoldsAlone`,
  `merge.TestFold_NamesADeclarationAnotherDocumentHolds`,
  `merge.TestTakenOutside_LeavesOutTheComposingModelsOwn`,
  `e2e.TestExternalContent_AMemberAnotherDocumentBringsIsNamedWithIt`,
  `schema.TestMembers_TwoEntriesDeclaringAMemberApartDeclareItOnTheComposition`,
  `schema.TestMembers_ARefAndTheSchemaItNamesWrittenInlineFoldAlike`,
  `schema.TestMembers_ATieAnEntrySettledIsNotCountedAgain`,
  `schema.TestMembers_AMemberAPartSettledIsJudgedWhereItsTypeIsWritten`,
  `schema.TestMembers_AMemberAPartIntersectsIsJudgedAtEachDeclarationItHolds`,
  `schema.TestMembers_AMemberOnlyEntriesDeclareIsJudgedWhereItsTypeIsWritten`,
  `schema.TestMembers_ABroughtMembersDefaultItsOwnTypeRefusesIsNotAdopted`,
  `schema.TestMembers_ASettledMembersInlineTypeIsNoBaseOfWhatComposesIt`,
  `schema.TestMembers_AReportNamesABroughtMemberWhereItSaysWhatItDoes`,
  `schema.TestMembers_ASettledMembersDescriptionIsReportedWhereItIsWritten`,
  `schema.TestMembers_ADeclarationASettledModelHoldsKeepsWhereItsTypeIsWritten`,
  `schema.TestMembers_TheSettlementAsksItsContextBeforeEachModel`,
  `schema.TestAllOf_ADefaultItsOwnTypeRefusesIsNotAdoptedWhicheverDeclarationTheNodeCopies`,
  `merge.TestTypeSites_NamesWhereAFieldTypesNodesAreWritten`,
  `merge.TestBuiltSites_ReadsNoMoreNodesThanItsBound`,
  `merge.TestHoistedAt_ReadsEachPlaceADeclarationHoldsItsType`,
  `merge.TestFold_NamesABroughtDeclarationWhereItSaysWhatItDoes`,
  `schema.TestMembers_RequiresAndTheDiscriminatorFollowTheDeclaredMember`,
  `schema.TestMembers_AModelIsSettledAfterWhatItComposes`,
  `schema.TestMembers_ACycleSettlesTheSameInEitherOrder`,
  `schema.TestMembers_AModelAFoldComposesIsSettledInTheNextRound`,
  `schema.TestMembers_AModelTheMergeComposesNamesItsMembersApart`,
  `schema.TestMembers_CompositionsNestedPastTheRoundsAreReported`,
  `schema.TestMembers_AModelSettlesOnceHoweverManyRoundsReachIt`,
  `schema.TestMembers_AHierarchyOfAnyDepthSettlesWhateverItsModelsAreNamed`,
  `schema.TestMembers_ReadsGrowWithAHierarchysSizeNotItsDepthSquared`,
  `schema.TestMembers_ReadsPastTheBudgetFoldTheirOwnDeclarationsAlone`,
  `schema.TestMembers_ReadsAPartThroughItsAliasesAndNothingElse`,
  `schema.TestMembers_ReadingAModelNotSettledChargesItsComposition`,
  `schema.TestMembers_ACycleReadsNoMemberAsItIs`,
  `schema.TestDeclarationsAdmitAlike_DeclarationsAreAlikeWhereTheyAdmitAlike`,
  `schema.TestSameMeaning_ReferencesOfTwoDialectsReadAlikeWhereTheyMeanAlike`,
  `schema.TestSameMeaning_AnAliasAndACopyOfItsModelFoldAlikeInEveryOrder`,
  `schema.TestSameMeaning_TextKeptVerbatimReadsAsWritten`,
  `schema.TestFold_ACopyAnnotatedApartLosesNothing`,
  `schema.TestFold_ACopyAnnotatedApartInAHeldTypeIsReportedOnce`,
  `merge.TestAnnotationsHeldApart_TakesTheNotesOnAHeldTypesAnnotations`,
  `schema.TestAnnotationsOf_ReadsEachDocsMemberAndDeprecation`,
  `merge.TestFold_ACopyAnnotatedApartIsKeptVerbatim`,
  `e2e.TestCompile_ARingSaysEachLossAgainstWhatItsFieldKeeps`,
  `merge.TestSettleCompositionCycle_ALongCycleFoldsAsAModelsFoldPastTheBound`,
  `e2e.TestComposition_ALongCycleFoldsAsAModelsFoldPastTheBound`,
  `e2e.TestCompile_ACycleFoldsAsAFlatFoldOfItsDeclarations`,
  `merge.TestSettle_LeavesOutADeclarationAnotherPartComposesAtAnyDepth`,
  `schema.TestMembers_ReadsGrowLinearlyWhereEachLevelBringsAFreshPart`,
  `schema.TestMembers_ABaseComposedBesideItsHierarchyBringsNothingAtAnyDepth`,
  `schema.TestMembers_ACutIsReportedAtTheModelReadingPastIt`,
  `schema.TestMembers_ACutFallsAlikeInEveryRun`,
  `merge.TestPropertyIndex_ADiscriminatorNamingAnAppendedMemberNamesItsID`,
  `e2e.TestCompile_OverlayIsCreditedWithAMemberOnlyItsEntriesDeclare`,
  `merge.TestFold_AnEntryAlikeInTwoDocumentsKeepsOneWhateverTheOrder`,
  `operation.TestPartEncodings_KeyedOnTheMemberTheBodyDeclares`,
  `merge.TestFold_EnumsAreJudgedByTheValuesTheyShare`,
  `merge.TestFold_EnumsSharingNoValueTogetherKeepTheChosenDeclaration`,
  `merge.TestFold_EnumsListingSharedValuesApartKeepTheChosenDeclaration`,
  `merge.TestFold_TwoEnumsCostTheirWidth`,
  `merge.TestFold_ANarrowerListAdoptsTheBroadersDetail`,
  `merge.TestFold_ANarrowerListAdoptsTheBroadersEncoding`,
  `merge.TestFold_ContainersOfModelsComposeTheirMembers`,
  `merge.TestFold_AConstIntersectsATimeScalarHoldingDetail`,
  `merge.TestFold_AnIntersectionNoNodeHoldsKeepsTheChosenDeclaration`,
  `merge.TestFold_AFailedIntersectionReportsOnlyItsDrops`,
  `merge.TestFold_ADetailTwoIntersectingDeclarationsGiveDifferentlyIsKept`,
  `schema.TestAllOf_EnumsAndListsNarrowToWhatTheyShare`,
  `schema.TestAllOf_ContainersOfDifferentModelsComposeTheirMembers`,
  `schema.TestAllOf_EnumsSharingSomeValuesIntersectInAnEnumOfThem`,
  `merge.TestFold_AnEnumWithinAnotherAdoptsItsDetail`,
  `merge.TestFold_ANarrowerListAdoptsWhatTheBroaderKeeps`,
  `merge.TestFold_TuplesBuildWhatFollowsTheirPositions`,
  `merge.TestBuilder_RefusesWhatNoNodeHolds`,
  `merge.TestFold_AValueIsJudgedByTheNodeTheFieldHolds`,
  `schema.TestAllOf_ADefaultIsJudgedByTheNodeTheFieldHolds`,
  `merge.TestFold_EnumsOfDifferentValueTypesAreJudgedByTheirValues`,
  `merge.TestFold_ThreeEnumsIntersectInTheNarrowestValueType`,
  `schema.TestAllOf_EnumsOfDifferentValueTypesAreJudgedByTheirValues`,
  `merge.TestView_ReadsAnAliasAsTheNodeItRepresents`,
  `merge.TestView_StopsAtTheNodeTheChainsShare`,
  `merge.TestSharedAlias_NamesTheFirstNodeEveryChainNames`,
  `merge.TestView_ReadsAChainToItsEnd`,
  `merge.TestRepresents_ReadsOnlyAnAliasChain`,
  `merge.TestFold_AnAliasIntersectsAsTheNodeItRepresents`,
  `merge.TestFold_AnAliasIsWithinTheNodeItRepresents`,
  `schema.TestAllOf_AnAliasIntersectsAsTheNodeItNames`,
  `schema.TestAllOf_AMemberBehindAnAliasIsJudgedByWhatItNames`,
  `schema.TestAllOf_AnAliasIsJudgedByWhatItAdds`,
  `merge.TestUnaliased_ReadsAChainToItsEnd`,
  `merge.TestCompositionReaches_AsksTheWalk`,
  `merge.TestCompositionReaches_ReadsEachPartOnce`,
  `merge.TestSaysOnlyObject_ReadsEveryFieldThatSaysSomething`,
  `e2e.TestExternalContent_AComposedFieldIsNamedInItsDocument`,
  `e2e.TestExternalContent_AFieldCarriedApartIsReadInItsDocument`,
  `merge.TestFold_ANarrowingIsNoDrop`,
  `merge.TestFold_ANarrowingCarriesTheNullMarkers`,
  `merge.TestIntersectNull_TheMarkerFollowsTheBit`,
  `merge.TestFold_OverlappingKindsAreKeptAndReportedAsInfo`,
  `merge.TestFold_DisjointKindsStillWarn`,
  `schema.TestAllOf_OverlappingPrimitivesAreReportedNotConflicting`,
  `merge.TestFold_EnumPairsAreJudgedByKind`,
  `schema.TestAllOf_EnumPairsAreJudgedByKind`,
  `merge.TestTypeJudge_RelateArms`,
  `merge.TestFoldValueChecker_AdmitsPerNode`,
  `ir.TestCheckConstraints_JudgesEachKeyword`,
  `merge.TestFold_AdoptsAValueTheValueCheckerAnswersValid`,
  `e2e.TestFoldJudgment_ADefaultItsFieldsEnumBoundRefusesIsNotAdopted`,
  `e2e.TestFoldJudgment_AValueItsOwnTypeRefusesIsNotAdopted`,
  `e2e.TestFoldJudgment_ABroaderDeclarationsOwnBoundJudgesItsValue`,
  `e2e.TestFoldJudgment_AValueInAUnionIsCountedAcrossItsVariants`,
  `e2e.TestFoldJudgment_ABroaderValueTheReaderCannotJudgeIsAdopted`,
  `ir.TestMultipleOfAdmits_JudgesExactly`,
  `e2e.TestSteps_ADefaultPastTheJudgmentsBoundIsAdoptedUnjudged`,
  `schema.TestAllOf_AChosenDeclarationsConstraintsRefuseADefaultInEitherOrder`,
  `merge.TestClassify_ALiteralOverlapsWhatHoldsValues`,
  `schema.TestAllOf_NonBareNarrowingIsOrderInvariant`,
  `merge.TestFold_AScalarOverANarrowerKindWins`,
  `merge.TestFold_TheTopTypeTakesTheOtherSidesNullAdmission`,
  `schema.TestAllOf_TheTopTypeAndANullableKindIntersectAsNullableInEitherOrder`,
  `schema.TestAllOf_ADefaultTheNarrowerNodeRefusesIsKeptInEitherOrder`,
  `schema.TestAllOf_TwoEqualListsRefuseANullTheMergeDoesNotAdmit`,
  `schema.TestAllOf_AnUnknownFormatWinsInEitherOrder`,
  `schema.TestAllOf_ReconcileAccumulatesRicherDetailForAnUnknownFormat`,
  `merge.TestFold_AUint8NarrowsInt16InEitherOrder`,
  `typeformat.TestNarrows_HoldsEveryContainment`,
  `typeformat.TestNarrows_OmitsRoundingContainments`,
  `typeformat.TestRelate_ClassifiesEveryAnswer`,
  `typeformat.TestFormatTable_EveryRowNarrowsItsBareType`,
  `ir.TestCheckPrimitiveValue_JudgesEachKindExactly`,
  `merge.TestAdmitsFormat_JudgesTimeAsAFullTime`,
  `merge.TestAdmitsFormat_SharesNoStringWithAKind`,
  `merge.TestRelateKinds_ReadsAHeldFormatAsAStringFormat`,
  `merge.TestKindOf_TheFirstEncodingDecidesTheFormat`,
  `schema.TestAllOf_ATimeIsJudgedByItsGrammar`,
  `ir.TestCheckPrimitiveValue_ReadsAHugeExponentWithoutMaterializingIt`,
  `merge.TestFoldValueChecker_JudgesNullByTheReference`,
  `merge.TestFold_ExamplesAreJudgedAsOneKeyword`,
  `merge.TestFold_AnInadmissibleValueIsKeptNotAdopted`,
  `schema.TestAllOf_ANullOnARefOverTheTopTypeIsKept`,
  `merge.TestFold_IdenticalNodesAreOneType`,
  `schema.TestAllOf_IdenticalNodesAreOneType`,
  `merge.TestPropertyIndex_ARedeclarationFoldsOnceTheRegistryIsWhole`,
  `merge.TestFold_TheSetDecidesWhateverTheOrder`,
  `merge.TestFold_ATieGoesToTheLaterAndIsReported`,
  `merge.TestFold_ADroppedFirstDeclarationIsKept`,
  `merge.TestFold_AConstraintConflictNamesTheDeclarationKeptFrom`,
  `merge.TestIntersectConstraints_NamesWhatGivesTheValueIntersected`,
  `merge.TestIntersectConstraints_SpellsAValueAsTheFirstWrittenGivingIt`,
  `merge.TestIntersectionValueGivers_NeverNamesThePassedOverSet`,
  `merge.TestIntersectConstraints_SaysTheDifferenceFromTheIntersection`,
  `openapi.TestFoldReports_AStepNamesOneDeclarationInEitherOrder`,
  `merge.TestFold_ABoundTakesItsTightestValueInEveryOrder`,
  `merge.TestFold_AKeywordNoOneValueStatesIsKeptAndReported`,
  `ir.TestConstraintIntersection_IntersectsTwoStepsToTheirCommonMultiple`,
  `ir.TestConstraintIntersection_BoundsAStepByItsNumerator`,
  `e2e.TestSteps_TwoLongStepsOneTwiceTheOtherIntersectToTheLarger`,
  `e2e.TestSteps_AStepWhoseNumeratorPassesTheBoundIsRefused`,
  `merge.TestBoundsRelation_JudgesWhichSaysAllTheOtherDoes`,
  `merge.TestFold_NodesThatIntersectSitOnAMintedNode`,
  `merge.TestFold_TheBoundsOfEveryDeclarationIntersectInEveryOrder`,
  `merge.TestFold_ANodeHoldingEveryBoundIsNotMinted`,
  `merge.TestFold_NodesDifferingInAKeywordNoOneValueStatesKeepTheChosenDeclaration`,
  `merge.TestFold_AliasesOfOneModelComposeThoughTheirBoundsIntersect`,
  `merge.TestFold_AValueIsHeldToEveryBoundAtItsPosition`,
  `merge.TestFold_ANodesBoundsJudgeAValueWrittenAgainstItsOwnKind`,
  `merge.TestFold_AValueOfABroaderMemberIsJudgedByTheField`,
  `merge.TestFold_AValueOnAListInAnotherDocumentIsJudgedAsItsOwn`,
  `merge.TestFold_ADroppedDeclarationsBoundsStayOffAMintedNode`,
  `merge.TestTypeJudge_ATupleOfTuplesCostsItsWidthNotItsWidthToTheDepth`,
  `merge.TestTypeJudge_ATuplesPositionsCompareOnlyAtAFieldsOwnDepth`,
  `schema.TestAllOf_ABoundTakesItsTightestValueInEitherOrder`,
  `schema.TestAllOf_ANodesBoundsReachTheFieldInEitherOrder`,
  `schema.TestAllOf_ANodeHoldingMoreThanBoundsIsAdoptedInEitherOrder`,
  `schema.TestAllOf_ADefaultABoundOnThePropertyRefusesIsKeptInEitherOrder`,
  `schema.TestAllOf_AFoldedDeclarationLeavesNoRecordOfItself`,
  `merge.TestFold_DeclarationsPastTheBoundAreKeptUnjudged`,
  `merge.TestFold_ADroppedDeclarationStillSaysWhatIsNotShape`,
  `merge.TestFold_UnmodeledKeepsTheLastOfAKeyAndReportsAnother`,
  `merge.TestFold_AValueSpelledTwoWaysIsOneValue`,
  `merge.TestFold_ThePromotionMarkerFollowsTheDeprecationKept`,
  `merge.TestFold_ThePromotionMarkerFollowsTheSecretTaken`,
  `schema.TestAllOf_RedeclarationMarksAPromotedSecretOnly`,
  `schema.TestAllOf_WhatAFieldKeepsOfItsDetailIsOrderFree`,
  `schema.TestAllOf_ContainerMembersAreJudgedAsFieldsAre`,
  `merge.TestClassify_ComparesResolvedKinds`,
  `merge.TestKindOf_AnEncodedScalarIsReadAsItsValuesTravel`,
  `merge.TestTypeJudge_AnEncodedScalarRelatesAsItsValues`,
  `e2e.TestAllOfFold_AnEncodedFormatIsJudgedAsByteIsBesideBinary`,
  `schema.TestAllOf_ARefToAnInlineNodeIsDeclaredApart`,
  `e2e.TestFoldJudgment_AlikeNodesDeclaredApartNameTheOneWrittenFirst`,
  `e2e.TestFoldJudgment_AlikeComponentsUnderTwoBasesOverlap`,
  `schema.TestAllOf_ACopyANarrowingKeptIsStillACopy`,
  `schema.TestAllOf_AListOfAComponentWinsOverAListOfItsCopy`,
  `schema.TestAllOf_ARefToASiblingFieldIsDeclaredApart`,
  `e2e.TestExternalContent_ANodeAnotherDocumentHoistsIsNoCopyOfAnInlineOne`,
  `e2e.TestExternalContent_ACopyInAnotherDocumentIsJudgedThere`,
  `schema.TestAllOf_ARedeclarationIsJudgedOnceTheComponentsHaveLowered`,
  `e2e.TestCompile_AReferenceLeavesItsTargetToItsOwnerInEitherOrder`,
  `merge.TestFold_UnmodeledAlikeUnderAnotherBaseIsKept`,
  `merge.TestTypeJudge_CopiesUnderAnotherBaseOverlap`,
  `schema.TestAllOf_RedeclarationsUnderAnotherBaseStayApart`,
  `schema.TestAllOf_RedeclarationsWritingNoRelativeReferenceFoldUnderAnyBase`,
  `schema.TestAllOf_ACopyOfAComponentUnderAnotherBaseStaysApart`,
  `e2e.TestExternalContent_ACopyOfAnotherDocumentsComponentStaysApart`,
  `merge.TestTypeJudge_AKeptKeywordOfAnotherKindSaysNothing`,
  `merge.TestTypeJudge_ACopyKeepingWhatAnotherDoesNotIsNoCopy`,
  `merge.TestFormatIntersectionKind_IntersectsAKindAFormatApplyingToItNarrows`,
  `merge.TestFold_AFormatIntersectsTheKindItNarrows`,
  `merge.TestBoundsBeside_ReadsEveryAliasOfTheChain`,
  `merge.TestSourceFormatAdmissions_ReadsAKeptEntryByItsKeyword`,
  `schema.TestAllOf_AFormatAloneIntersectsTheKindItNarrows`,
  `merge.TestTypeJudge_AnAliasOfTheTopTypeIsJudgedByWhatItsSourceAdmits`,
  `merge.TestFold_ADroppedDeclarationsShapeGoesWithIt`,
  `schema.TestModelFields_AdmitsReadsEverySomeOrNoneOfAKind`,
  `schema.TestAdmissionOf_ReadsAnIfOnItsOwnCycleUnread`,
  `e2e.TestFoldJudgment_ReadsNotAndIfAsTheKindsTheyAdmit`,
  `merge.TestFold_NodesKeepingAKeywordApartKeepItUnderEachDeclaration`,
  `merge.TestIntersectionEntries_KeepsNothingAnotherModelBringsOrTheEnumKeepsWhole`,
  `merge.TestFold_ACopyKeepingAUseBoundKeywordApartKeepsItUnderItsDeclaration`,
  `e2e.TestFoldJudgment_NotesAndKeywordsSayingNothingDecideNothing`,
  `e2e.TestFoldJudgment_ValueSetsSharingNullAloneKeepEachDeclarationOnce`,
  `merge.TestFold_KeptTextBoundsIntersectByKeyword`,
  `merge.TestKeptLength_ReadsALengthKeptAsACount`,
  `merge.TestTypeJudge_KeptLengthsAreReadAsBounds`,
  `merge.TestIntersectionEntries_ALengthNotEveryHolderKeepsAsACountIsKeptApart`,
  `merge.TestFold_LengthsSayingNothingAreKeptUnderEachDeclaration`
- Status: partly built: an `if` schema leading back to the schema writing it, or written down an
  entry whose dynamic reference is read unexpanded, is read as admitting some instances of each kind
  (#1671); two enums of value types neither within the other (`int32` against `uint32`) overlap,
  keeping the later, though they share values, since the IR has no value type for what both admit;
  an alias adding docs to the null it adds is not read as adding null alone, though a reference
  carries an alias's docs to its use, since a use site whose `$ref` chain runs on past the alias
  takes the docs where the chain ends instead (#1029); a model and the wrapper it flattens that fold
  different sets only because the model stops at the flattening depth are refused as
  `compile/registry-refused`, not told apart, since one declaration names both; a member declared at
  two depths retains the identity of the one written first, so swapping the entries moves it (#1931);
  a model the fold composes for a member is minted at the declaration last to widen the field,
  so swapping two entries renames it, and moves a report on a member it settles (#1921, #1992); and
  a type within a variant of a union holding a bound is unrelated to it whatever kind the bound
  applies to, so the later of the two declarations is taken, reported (#2005).

### `allof-required`

A `required` name written on an `allOf` entry, inline or beside an entry's `$ref` (a flattened
entry's own and its entries' included), or beside the `allOf` itself lands on the composed `Model`
by [`required-members`](#required-members), whichever entry declares the property: an entry holding
nothing but `required` attaches across the whole composition, not only its own `properties`. An
entry is read from its local schema, never from its `$ref` target, whose `required` list belongs to
the target's own model. A name only a `Base` or `Mixin` declares, or one nothing declares, is in
`Model.RequiredProperties`, since a `Model` stores its own properties and no flattened view across `Base` and
`Mixins` ([models](../ir/models.md#required-members)): the composed model makes an inherited
property required without declaring it a second time.

- Cases: `allof-required-only`
- Tests: `schema.TestAllOf_CompositionRequiredAttaches`,
  `schema.TestAllOf_RequiredOnlyEntryNamingBaseOwnedPropertyLandsInRequiredProperties`,
  `schema.TestAllOf_RequiredNameNothingDeclaresLandsInRequiredProperties`,
  `schema.TestAllOf_NestedWrapperRequiredAttaches`,
  `schema.TestAllOf_NestedWrapperRequiredAttachesBesideUnion`

### `allof-false-branch`

The `false` rule ([`whole-schema-fallbacks`](#whole-schema-fallbacks)) holds wherever the schema
appears, composition included. A `false` conjunct (`allOf: [false, …]`) admits nothing, so the
composition admits nothing, and the position, which admits no value, reports itself as every bottom
does: the warning `openapi/unsatisfiable-schema` of
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts), naming the entry as admitting no value.
How the position lowers depends on whether its other conjuncts admit objects. On an object-admitting
conjunction, the composed `Model` is closed and the `false` entry is kept verbatim beside it, under
`openapi:<path>` as [`allof-inline-residue`](#allof-inline-residue) keys an entry
(`degraded_lowering`), which is what distinguishes it from a model that merely wrote
`additionalProperties: false`, and reported as an info `openapi/false-schema` at the entry. What
the other entries contributed stays — closing is the nearest shape the IR has, and emptying the
model would trade one unreported loss for another. The model's catch-all keeps only its patterns, as
beside `additionalProperties: false` ([catch-alls](../ir/models.md#catch-alls)), since the closure
forbids every key they leave: its value goes, the `additionalProperties` the model took, beside the
`allOf` or on the entry closing it ([`additional-properties`](#additional-properties)), being kept
verbatim under `openapi:additionalProperties` (`degraded_lowering`) at the keyword, and a catch-all
left no pattern goes whole. On a non-object conjunction — one whose other conjuncts exclude objects,
such as `{allOf: [{type: string}, false]}` — the composition lowers through the closed empty bottom
`Model` matching its `$ref` twin, keeping its entries whole under `Unmodeled`, and drawing
`openapi/unsatisfiable-schema` at the position and the info `openapi/false-schema` at the `false`
entry without drawing a spurious `openapi/degraded-construct`. A `true` conjunct admits everything,
so contributing nothing from it is exact and nothing is reported. Where a `oneOf` or `anyOf` beside
the `allOf` is distributed ([`union-beside-structure`](#union-beside-structure)), every composed
variant is closed and keeps the entry, and the entry is reported once.

- Cases: `allof-boolean-branch`, `allof-nested-inline`
- Codes: `openapi/false-schema`, `openapi/unsatisfiable-schema`
- Tests: `schema.TestAllOf_NestedFalseEntryClosesModel`,
  `schema.TestAllOf_FalseEntryBesideUnionClosesEveryVariant`,
  `schema.TestAllOf_FalseEntryClosesTheCatchAllItForbids`,
  `e2e.TestEntryClosure_AFalseEntryKeepsTheCatchAllAnEntryTypes`

### `allof-disjoint-conjuncts`

An `allOf` whose conjuncts share no value admits no instance, as
`{allOf: [{$ref: List}], type: object}` does over an array and `{allOf: [{$ref: Str}, {$ref: Obj}]}`
over a string and an object. Such a schema lowers as any composition does
([`allof-classification`](#allof-classification)), a distributed one included
([`union-beside-structure`](#union-beside-structure)), and draws one `openapi/unsatisfiable-schema`
warning at the composing schema, saying no value satisfies its conjuncts together, naming each one
that narrows the instance types by its path from the schema, with what it states, saying what the
schema lowered as, with the unions it keeps verbatim where no branch of the union its conjunction
chooses lives ([`union-beside-structure`](#union-beside-structure) shape 4), or, where it lowers to
the closed model of the bottom, the `oneOf` and `anyOf` it writes itself, each kept under its
keyword as the union reading keeps it, and asking for one of them to be removed or corrected. A
union so named draws no report of its own there, as validation logic or a degraded lowering. It
lists the keywords beside the `allOf` first, the `type`, the value set, the `$ref`, the `oneOf` and
the `anyOf`, then each entry in pointer order, an entry before its own keywords; a value set is
named by its members, read through each `$ref` it is written behind, an `enum` by its first five and
a count of the rest, a string quoted and a list or an object by its brackets alone, and a union of
value sets by the members its branches write. An inline entry that
[`allof-inline-residue`](#allof-inline-residue) would warn about reports what it keeps as an info
there, so the contradiction is reported once however it is spelled.

The reading is of the source, since a `Model` cannot say whether its source wrote `type: object`,
and `{properties: …}` alone admits a string. That is where it parts from the reading
[`allof-refinement`](#allof-refinement) chooses a principal by, which takes such a `properties` to
say the schema is an object: one chooses a lowering, and this one says what the source admits. Each
conjunct admits a set of JSON instance types, an `integer` within a `number` and named as written,
and a number with a fraction, which no `type` names, named a `number that is no integer`, read once
a compile, whatever its size: the `type` beside the `allOf`, and the members of an `enum` or a
`const` written there, named by its keyword, as on an entry; an inline entry's `type`, the members
of its `enum` or `const`, what any branch of its `oneOf` or `anyOf` admits, and what its own `allOf`
admits; and for a `$ref` entry, what the schema it lands on admits, read the same way. The keywords
beside a `$ref` entry apply to the instance as the reference does, at 3.0 as from 3.1, since the
lowering applies them ([`ref-use-site`](#ref-use-site)), so where they narrow what it admits they
are a conjunct of their own, named `allOf/<n>` beside the reference's `allOf/<n>/$ref`, its name
whatever is written beside it, an `allOf` of the entry's own included: `{allOf: [{$ref: Str, type:
object}]}` is reported at every version, beside the later-version warning 3.0 draws. A `oneOf` or
`anyOf` beside the `allOf` none of whose branches shares a kind with the rest of the schema, or
whose branches declare no shape and so are kept beside it as validation logic, is a conjunct too,
named by its keyword and admitting what any branch does
([`union-beside-structure`](#union-beside-structure)). So is the one of a `oneOf` and an `anyOf`
written together that the position does not choose ([`competing-keywords`](#competing-keywords)):
beside the `allOf`, named by its keyword, and on an entry, named `allOf/<n>/<keyword>` beside that
entry, which is then its own keywords and the union it chooses. A `oneOf` and an `anyOf` with
nothing else conjoining with them are two conjuncts too, named where they are written, by their
keywords on a schema writing both, which is reported though it writes no `allOf`, and the report
names the union the position lowered as. The schema is reported where those sets share no member,
every conjunct admits some value by itself and none is cut short, and they share no null: a null is
a shared value only where every conjunct admits it, as
[`allof-redeclared-property`](#allof-redeclared-property) reads a pair of declarations, each read as
[`nullable`](#nullable) reads one, under the nullable-inference policy where that is on, and
wherever the IR holds it, so a union admits null where one of its branches does and keeps it out
where each does. So `{allOf: [{$ref: ON}], oneOf: [{type: string}, {type: boolean}]}` over an `ON`
admitting an object or null is reported, a null being no value the union admits; with a `{type:
'null'}` branch beside the two the conjuncts share the null, which
[`union-beside-structure`](#union-beside-structure) then reports as all that satisfies the schema. A
read of null that runs out of its budget reads each conjunct on its own, as which ones it reached
would follow the order they are written in: one excluding null within its own budget decides, and
otherwise they share it. Where only one conjunct narrows the instance types nothing is reported,
since one conjunct contradicts nothing, unless it admits no value by itself and nothing else says so
(below).

What writes no `type` and no value set admits every kind, so a report is made only of what the
source declares: a `true` entry, a `format` and a `properties` state nothing. A conjunct admitting no
value by itself, the null included, that says so where it is written is its own to report, and the
`allOf` composing it draws nothing: a `false` entry, which [`allof-false-branch`](#allof-false-branch)
reports, and a `$ref` landing on `false`, on a schema whose value set holds no value its own type
admits, an empty `enum` among them ([`enum-const`](#enum-const)), on a schema whose own
conjuncts share no value, or on one writing a union beside its object rest no branch of which an
instance of the rest satisfies ([`union-beside-structure`](#union-beside-structure)), which is
reported where it is written, each read through a chain of `$ref`s each admitting no value, to its
end where the compiler resolves one, and up to 64 of them where it does not. So a schema composing a
reported one draws no second report, but for the bottom ([`allof-refinement`](#allof-refinement)
point 4), a lowering of its own, which reports it, naming
that conjunct `no value`. An inline entry whose
value set the position lowers as ([`allof-refinement`](#allof-refinement)) and whose keywords leave
it no kind is read as the same keywords beside the `allOf` are: its `type`, its value set and each
union it writes, each a conjunct named below the entry, so `{allOf: [{$ref: T}, {const: 1, enum:
[a]}]}` over a `T` of strings and integers draws no report, its set saying so where it is written,
as beside the `allOf`. Any other
conjunct admitting no value is named `no value` in the report, alone or
beside others: an inline entry, which nothing lowers apart from the `allOf`, and a `$ref` landing on
a schema that admits none and says nothing of it, such as a `type` other than `object` beside a
union none of whose branches it admits, or beside a `$ref` to another kind. A read cut short decides
nothing: a cycle of `allOf` entries, a value no reading converts, or an entry nested past
`schemaast.MaxFlattenDepth`. An entry whose `$ref` lands on no schema, or on `$ref`s leading round a
loop, is read as admitting every kind, so the conjuncts beside it are still reported where they
share no value. A `$dynamicRef` the bindings read as
no `$ref` masks nothing, and a `not`, an `if` or a `dependentSchemas` is followed no further than
[`allof-redeclared-property`](#allof-redeclared-property) reads it: a conjunct may admit less than
is read, and conjuncts disjoint as read are disjoint. An `allOf` beside a
`$ref` ([`allof-beside-ref`](#allof-beside-ref)) does not compose and is not read. One passed over
for a `const` or an `enum` ([`competing-keywords`](#competing-keywords)) is read as any composition
is, the value set beside it among its conjuncts, so `{allOf: [{$ref: Obj}], enum: [a, b]}` warns as
`{allOf: [{$ref: Obj}, {enum: [a, b]}]}` does, and the warning names the value set the position
lowered as. A value set beside the `allOf` holding no value its own type admits is reported where it
is written ([`enum-const`](#enum-const)), so the `allOf` draws nothing more.

Where the kinds the conjuncts admit share one but the choice of
[`allof-refinement`](#allof-refinement) reads them sharing no value, the null included, as value
sets sharing no member do, or a set none of whose members a `format` it reads as narrowing a number
to an integer admits, the same warning is drawn, read by that choice, and names each value set
by its members and each other conjunct by the kinds and formats it admits, one admitting every
kind left out, in the order above: `{allOf: [{enum: [a, b]}, {enum: [c, d]}]}` draws
`allOf/0: enum ["a", "b"], allOf/1: enum ["c", "d"]`, and
`{allOf: [{type: number, format: int32}, {type: number, enum: [1.5]}]}` draws
`allOf/0: integer of format int32, allOf/1: enum [1.5]`, a set no conjunct writes as one value set,
as an `allOf` of sets holds one, being named by its size, the format read as
[`numeric-formats`](#numeric-formats) reads it, where JSON Schema asserts none by default. A null
every conjunct admits, a conjunct admitting no value by itself and a read cut short draw it nowhere,
as above.

- Cases: `allof-disjoint-conjuncts`
- Codes: `openapi/unsatisfiable-schema`
- Tests: `schema.TestUnion_ABottomKeepingAUnionDrawsOneFindingSayingSo`,
  `e2e.TestChoice_TwoUnionsOverARestLowerAlikeWhereverWritten`,
  `e2e.TestChoice_TwoUnionsAloneLowerAsOneSchemaWritingBoth`,
  `schema.TestUnion_TwoUnionsAloneSharingNoValueWarnOnceWhereverWritten`,
  `schema.TestAllOf_AnEntryLoweringAsItsValueSetIsReadAsBesideTheAllOf`,
  `schema.TestAllOf_ValueSetsSharingNoMemberWarnOnce`, `schema.TestAllOf_ValueSetsSharingAValueDrawNoWarning`,
  `schema.TestAllOf_ValueSetsSharingNoMemberReportAlikeInEitherOrder`,
  `schema.TestAllOf_ARefAmongValueSetsSharingNoMemberIsKept`,
  `schema.TestAllOf_DisjointConjunctsReportOnceAtTheSchema`,
  `e2e.TestEntryValueSet_AValueSetSharingNoKindWithItsRefWarnsInEverySpelling`, `schema.TestAllOf_AValueSetBesideAUnionWarnsOnce`,
  `schema.TestAllOf_DisjointReportDrawsNothing`,
  `schema.TestAllOf_AKeywordBesideARefIsReadAtEveryVersion`,
  `schema.TestAllOf_ComposingADisjointSchemaDrawsNoSecondReport`,
  `schema.TestAllOf_DisjointInlineEntryReportsItsUnreadKeywordsAsInfo`,
  `schema.TestAllOf_DisjointConjunctsFollowTheNullableReading`,
  `schema.TestAllOf_DisjointConjunctsIgnoreDeclarationOrder`,
  `schema.TestAllOf_DisjointConjunctsReportOnModelsAndOperations`,
  `schema.TestAllOf_DisjointReportNamesWhatThePositionLoweredAs`,
  `e2e.TestPositionShape_ConjunctsSharingNoValueNameWhatThePositionLoweredTo`,
  `e2e.TestCompile_AUnionConjunctSharingNoKindWithTheOtherIsReported`,
  `e2e.TestCompile_AUnionAndARestShareNullOnlyWhereBothAdmitIt`,
  `e2e.TestCompile_ANullAliasConjunctIsReadAsTheNullItAliases`,
  `e2e.TestCompile_AnEnumAndATypeSharingNoKindAreReportedAtTheSchema`,
  `e2e.TestCompile_AKeywordBesideARefIsReadByTheDisjointReportAtEveryVersion`,
  `e2e.TestCompile_AnEmptyConjunctIsItsOwnSchemasToReport`,
  `e2e.TestCompile_AnEmptyConjunctIsReportedWhereNothingElseSaysSo`,
  `schema.TestToldWhereWritten_ReadsWhatSaysASchemaAdmitsNothing`,
  `e2e.TestCompile_ADisjointReportNamesAFraction`,
  `schema.TestInstanceWords_NamesEverySetOfKinds`, `schema.TestAllOf_AValueSetIsNamedByWhatWritesIt`

### `union`

A `oneOf` lowers to a `Union` with `Exclusive` set and an `anyOf` to one without it
([unions](../ir/unions.md)): one `Variant` per branch, in source order, each a reference to
the branch's lowering — a `$ref` branch to its target, an inline one to its own node or primitive
([`inline-hoisting`](#inline-hoisting)) — and never collapsed into optional fields. The union is
untagged, `WireTagged` false, unless a `discriminator` beside it routes it
([`discriminator`](#discriminator)), or [`discriminator-inference`](#discriminator-inference) reads
one off its variants: the tag property's value then names the variant, so the union is `WireTagged`,
an `anyOf` as much as a `oneOf` ([unions](../ir/unions.md)). Every union is
`Closed`, since JSON Schema admits only what matches a listed branch; an extension a promotion
mapping names may open one ([`extension-promotion`](#extension-promotion)). A branch set of
one schema and `null` ([`union-null-variant`](#union-null-variant)), of `null` alone
([`union-null-only`](#union-null-only)), and one written beside structure, a `$ref` or the other
combinator ([`union-beside-structure`](#union-beside-structure),
[`union-beside-ref`](#union-beside-ref), [`competing-keywords`](#competing-keywords)) lower
otherwise.

Each variant's `Name.Hint` is its branch's: one its title names is the title's
([`naming`](#naming)), and otherwise a `$ref` branch's is its target's name, and an inline branch's
its position (`variant_1`). An inline branch no title names that refines a `$ref`
([`allof-refinement`](#allof-refinement)), or whose node is a decorator
([annotations](../ir/annotations.md#decorators)) over a `$ref` its `allOf` names, the one way
3.0 annotates a branch, takes the hint that `$ref` takes as a branch of its own, as 3.1's spelling
of the same branch, `{$ref: X, description: …}`, does, and the position's where that names nothing.
Its node keeps the positional hint, which an outside `$ref` to the branch derives too; no emitter
renders it, since a decorator collapses into its reference. Two branches naming one type share its
name because they share the type, which `pass/exclusive-union-repeated-variant` reports, so the names
pass leaves the repeat out of the union's name scope, the first of them staying in it to collide with
any other variant's name (`pass/name-collision`).

- Cases: `oneof-discriminated`, `anyof-discriminated`, `anyof-untagged`, `union-decorated-branch`
- Tests: `schema.TestUnion_ADecoratedBranchIsHintedAsItsRef`,
  `schema.TestRefinement_VariantNamedAsItsRef`

### `type-arrays`

A schema whose `type` lists more than one type lowers to a `Union` with one variant per listed type
other than `null`, in order, each lowered from the same schema as that type alone, taking only what
applies to it, and named by it: for `object` or `array` a node hoisted at `<pointer>/type/<index>`,
and for a scalar type the shared primitive, or a `Scalar` hoisted at that pointer where the variant
holds what the primitive cannot, a value bound, a format naming an encoding or the content
vocabulary. The pointer holds a type's name and no schema, so nothing else is interned there, and
a variant reads its schema where the schema is written, in the dialect written there, as a node of
the schema's own does: its properties, the nodes beneath it, what it keeps and what it reports name
the source's places, never one beneath `<pointer>/type/<index>`, so two variants reading one schema
share its declarations, and a `$ref` to a schema beneath it, a `contentSchema` among them, reads the
node the variant reads. Where an `allOf` entry the position lowers from writes the list
([`allof-refinement`](#allof-refinement)), `<pointer>` is the position's: the variants are parts of
the position's node, built from the whole conjunction, where the same keywords written flat there
put them. A `$ref` to the entry builds a `Union` of its own, its variants under the entry's pointer,
built from what the entry writes alone. A
`null` among them makes the position nullable instead ([`nullable`](#nullable)), so one type and
`null` lower as that type alone, nullable, and a list of `null` alone as a schema of `null` alone
does ([`null-alone`](#null-alone)). The union is exclusive unless two listed types overlap:
`integer` and `number`, the one pair of JSON types that do, since every integer is a number, or a
type listed twice, which [`validation`](#validation) reports. Two variants the types resolve to one
primitive, as a width does ([`numeric-formats`](#numeric-formats)), stay two.

Each variant takes the value bounds its own type takes ([`constraints`](#constraints)), where the
position admits that type, so `[string, integer]` with `maxLength` and `minimum` lowers to a
`string` holding the one and an `integer` holding the other, and the content vocabulary is the
`string` variant's ([`content-vocabulary`](#content-vocabulary)). Beside an `allOf` entry of
`[string, boolean]`, the same list's `integer` variant holds no `minimum`, which is kept on the
union. The `array` variant takes the collection bounds. A variant reads its bounds of what the
`allOf` beside the list, or the conjunction whose entry writes it, says too, as it reads them of the
list's own schema, the `object` variant its property counts, and a `string` variant carrying a
number as text keeps verbatim each value bound such conjuncts write, as it keeps the list's own.
Conjuncts writing one bound, the list among them, intersect as any bound's do
([`string-formats`](#string-formats)), the variant keeping the value of the intersection. The
property or parameter carrying the union holds no value bound, each being the variant's it applies
to, which a bound on the whole value would not say. The `object` variant composes the `properties`
and `required` of every inline conjunct beside the list, the schema holding it as an entry among
them, as its flat twin holds its own: `{type: [string, object], allOf: [{properties: {a: {type:
integer}}}]}` is the `Union` of the string and a `Model` holding `a`, as `{type: [string, object],
properties: {a: {type: integer}}}` is. A `format` the table pairs with a listed type is that
variant's alone: with `date` the list lowers to `date | integer`, and with `int32` to `string |
int32`. One the table pairs with no listed type is every scalar variant's encoding name, since
nothing says which type it describes and a format validates only the instances of the types it is
defined for (JSON Schema Validation 2020-12 §7.1). What the variants read, not the union, decides a
keyword's home: a keyword or bound some variant reads is homed, and one none reads, a bound no
listed type takes among them, is kept on the union ([`shape-applicator`](#shape-applicator)).

The `object` variant holds no `discriminator`, so it is kept unread on the union, whether or not a
`oneOf` or `anyOf` is written beside it. No `$ref` or `mapping` can name the variant's position,
which holds a type's name and no schema, so no type is its subtype, and every route the
discriminator takes leads elsewhere: a `mapping` target, the `defaultMapping`, or a component whose
`allOf` names the schema, which composes the union and keeps it as its `Base`, with the
`DiscriminatorValue` the discriminator gives it ([`discriminator-value`](#discriminator-value)). Its
values are read as every kept discriminator's are ([`discriminator`](#discriminator)): each position
one names is lowered, and one naming no schema is reported as an `openapi/unresolved-ref` error at
its entry, whether or not the array lists `object`. Settling the variant's discriminator by its
routes, as one beside a union kept verbatim is settled
([`union-beside-structure`](#union-beside-structure)), would keep it only where it routes nowhere,
and would have to find every component composing the schema to know that. Two typed homes lose as
well. A subtype's `Base` naming the variant would compose the schema's object half where its `allOf`
names the schema, and `Base` names what the source wrote
([composition entries](../ir/models.md#composition-entries)). And `passes.Validate` holds each route
of a model discriminator to another type to `ir.IsSubtype`, the subtype relation every consumer
reads: a check stepping from a `Union` base into its object variant would part from that relation,
and teaching the relation the step would change what it means for every document.

- Cases: `keywords-at-every-outcome`, `type-array-numeric`, `type-array-discriminator`,
  `type-array-bounds`
- Codes: `openapi/unresolved-ref`
- Tests: `schema.TestLower_MultiTypeUnion`,
  `schema.TestTypeArray_AnObjectVariantComposesTheMembersBesideTheList`,
  `schema.TestLower_ATypeArrayIsExclusiveOnlyOverDisjointTypes`,
  `schema.TestLower_ATypeListedTwiceIsNotExclusive`,
  `schema.TestLower_ATypeArrayKeepsItsDiscriminatorOnTheUnion`,
  `schema.TestLower_ATypeArrayResolvesItsDiscriminatorRoutes`,
  `schema.TestLower_ATypeArraysBoundLandsOnTheVariantItConstrains`,
  `schema.TestLower_ATypeArraysVariantsSwapWithItsTypes`,
  `schema.TestLower_ATypeArraysFormatIsTheVariantsItPairsWith`,
  `schema.TestLower_ATypeArraysContentIsTheStringVariants`,
  `schema.TestConstraints_ACountAVariantKeepsIsKeptOnce`,
  `e2e.TestInlinePrincipal_AVariantEntryLowersAsItsFlatSpelling`

### `union-null-variant`

A null branch of a `oneOf` or `anyOf` is one written inline whose own keywords admit `null` alone
([`null-alone`](#null-alone)), whatever spells it: `type: "null"`, beside an `enum` listing `null`
among other values or not, an `enum` of `null` alone, `const: null`, or 3.0's
`{type: object, enum: [null], nullable: true}`. It is no variant, of a union
lowered alone, on an `allOf` entry as at the position, or of one distributed across the rest beside
it ([`union-beside-structure`](#union-beside-structure)), since it would lower on its own to the
`Enum` with no member whose one value the reference's `Nullable` bit states, so the union's
reference admits `null` instead ([`nullable`](#nullable)). A `oneOf` or `anyOf` with exactly one
branch that is not a null branch, beside one or more that are, lowers to a nullable reference to
that branch's lowering rather than to a `Union` ([type-graph](../ir/type-graph.md#type-references));
one with several lowers to a `Union` of them behind a nullable reference. A `oneOf` of two null
branches admits no `null` by JSON Schema, which `null` would match twice, yet one null branch or
several are read alike, as the union's `null`: the document contradicts itself, and this rule does
not read it otherwise. A `$ref` branch naming a schema of `null` alone stays a variant, a reference
to that schema's `Enum`, nullable where the rest of the position may admit null (below), which an
emitter reads as the union's `null`
([unions](../emitters/refine/unions.md#a-null-a-variant-admits)): it names a node the source
declares, which lifting it would drop, and reading it would take a distant declaration. A branch
whose `null` only the nullable-inference policy admits is a null branch while the policy is on, and
the reference's `null` then names it in `Inferred`, with its `openapi/inferred-nullable` info at the
branch ([`nullable`](#nullable)), unless the one other branch the union collapses to declares `null`
itself, which the reference then holds as declared, at the position and at every `$ref` to it:
`{anyOf: [{type: object, enum: [null], nullable: true}, {type: [string, 'null']}]}` at 3.1 is a
declared nullable string. With the policy off, the branch admits nothing and is a variant, so the
reference to that union of two variants holds no `null`, its string variant holding its own. A
variant's own `null`, as `{type: [string, 'null']}` admits, is shared only where every conjunct may
admit it: where what the position writes beside the union excludes null, the union passed over
among it, the variant's reference is not nullable, and nothing is reported, the branch's other
values living.

A null branch writing a key beside `type`, `enum`, `const`, and a `nullable` its dialect or the
nullable-inference policy reads, such as a `description`, is kept whole under
`openapi:<combinator>/<index>`, the branch's path from the schema, with the reason `unimplemented`,
or `degraded_lowering` where its `enum` lists members its type excludes ([`null-alone`](#null-alone)),
since the `null` is typed exactly and only what the branch says of it has no field: on the `Union`
the branches leave, or, where they collapse, where the position keeps what else the collapse cannot
hold, below. It is reported as an info `openapi/degraded-construct` at the branch. A `nullable`
nothing reads is a keyword the branch's dialect does not define, which keeps the branch as any other
does, and a `null` written for one of those keys is the key left out
([`null-keywords`](#null-keywords)), and keeps nothing. A vendor extension whose value no JSON
holds keeps nothing either: it is left out with the `openapi/degraded-construct` warning it draws
where it is written, reported at the branch as a variant's lowering reports it, so a branch writing
nothing else beside its null is kept nowhere, and one kept for what else it writes is kept without
it, an extension written deeper in the branch reported by the keep where it is written. An `enum`
that repeats its `null` is the
document's whichever path takes the branch, so each repeat is reported as an
`openapi/duplicate-enum-value` warning at it, as for that `enum` written alone
([`enum-const`](#enum-const)).

The collapse is held to a `$ref` site's rule ([models](../ir/models.md#composition-entries)), since
it too lowers to a reference: a collection bound beside it reaches what the position owns
([`constraints`](#constraints)), and a keyword beside it that no reference holds — a
`discriminator`, a `format` other than `password` — is kept verbatim under `openapi:<keyword>`
(`degraded_lowering`) on the node or carrier owning the position, with an info
`openapi/degraded-construct` at the position. A null branch kept whole lands beside them: on the
carrier of a property, parameter or header, and on an alias hoisted at any other position.

- Cases: `nullable-union-discriminator`, `nullable-31-ref`, `null-alone`, `enum-null-member`
- Codes: `openapi/degraded-construct`, `openapi/inferred-nullable`, `openapi/duplicate-enum-value`
- Tests: `schema.TestUnion_AVariantAdmitsNullOnlyWhereTheRestDoes`,
  `schema.TestCollapsedUnion_KeepsEveryUnreadKeywordItCannotHold`,
  `schema.TestCollapsedUnion_KeepsItsDiscriminatorAtEveryPosition`,
  `schema.TestNullAlone_ReadsTheSchemasOwnKeywords`,
  `schema.TestNullBranch_IsTheReferencesInEverySpelling`,
  `schema.TestNullBranch_EverySpellingLowersAlike`,
  `schema.TestNullBranch_ARefToANullAloneSchemaStaysAVariant`,
  `schema.TestNullBranch_ADiscriminatorLinesItsVariantsUpPastTheNull`,
  `schema.TestNullBranch_KeepsWhatTheBranchWrites`,
  `schema.TestNullBranch_AKeptBranchIsKeptWithoutAnExtensionNoJSONHolds`,
  `schema.TestNullBranch_KeepsANullableNothingReads`,
  `schema.TestNullBranch_ARepeatedNullIsReportedAtTheBranch`,
  `schema.TestNullableInference_EachShapeReadsByItsVersion`,
  `e2e.TestUnionNullVariant_AUnionAloneOnAnEntryIsTheReferenceItsBareSpellingIs`,
  `e2e.TestNullAnswer_ACollapsedUnionsNullIsInferredWhereThePolicyAloneReadsIt`,
  `e2e.TestNullAnswer_AUnionOfSeveralVariantsKeepsAVariantsNullOffItsReference`
- Status: open: whether a `$ref` branch naming a null-alone schema lifts as an inline null branch
  does (#2344).

### `union-null-only`

A `oneOf` or `anyOf` whose every branch is a null branch
([`union-null-variant`](#union-null-variant)) admits what a schema of `null` alone admits, so it
lowers as one does at that position, to an `Enum` with no member behind a nullable reference
([`null-alone`](#null-alone)). The `Enum` carries no branch set, so the combinator, and the other
one too where both are written, is kept verbatim under `openapi:oneOf` or `openapi:anyOf`
(`degraded_lowering`), with an info `openapi/degraded-construct` at the schema. What else the
schema writes that the `Enum` has no field for is kept unread, as beside a schema of `null`
alone. Wherever the position lowers so, whether the two are written beside an `allOf`, on one of
its entries or one each on two, the rest beside them or none, both are kept that way. A union whose
branches share no value with the rest of the position but null, shared by one branch of a `oneOf`
or by any of an `anyOf`'s, lowers alike, from the whole conjunction, and the info says so. The
`Enum` is typed by no kind, as `{type: 'null'}`'s is. The position's `type` admitting the null says
nothing more and is kept nowhere. The branches sharing no value are named in one
`openapi/unsatisfiable-schema` at the union keyword, in every spelling.

Where the rest admits null and several live `oneOf` branches admit it too, null matches more than
one branch, so the `oneOf` refuses it. `{type: [string, 'null'], oneOf: [{format: uuid}, {format:
date}]}` is the `Union` of the two formats behind a reference admitting no null, with one
`openapi/unsatisfiable-schema` warning at the `oneOf` naming those branches. A 3.0
`{type: string, nullable: true}` in place of the `type` list lowers alike where the
nullable-inference policy is off. Where it is on, the policy reads the null back in: the reference
admits null, marked inferred, and an info `openapi/inferred-nullable` at the `nullable` says so in
place of the warning. Where two branches of a `oneOf` share that null alone, both match it, so the
`oneOf` refuses it and the position admits no instance
([`union-beside-structure`](#union-beside-structure)), with one warning
`openapi/unsatisfiable-schema`. A union of null alone on an `allOf` entry beside that entry's own
`type` is kept so too, `degraded_lowering`, as beside the `type` with no `allOf`.

- Cases: `null-only-union`
- Codes: `openapi/degraded-construct`, `openapi/unsatisfiable-schema`
- Tests: `schema.TestOneOfAnyOf_NullOnlyLowersAsNullAlone`,
  `schema.TestUnion_ANullOnlyOutcomeLowersAsItsNullTwin`,
  `schema.TestUnion_AOneOfRefusesANullItsBranchesShare`,
  `schema.TestOneOf_TheWarningOfADeadBranchSaysWhereTheUnionIs`,
  `schema.TestLowerNullAlone_KeepsWhatTheEnumCannotHold`,
  `e2e.TestChoice_TwoUnionsOfNullAloneBesideARestKeepTheirReasonEverywhere`

### `union-beside-structure`

A `oneOf` or `anyOf` written beside structural keywords
(`{type: object, properties: {…}, oneOf: [{$ref: A}, {type: string}]}`) conjoins with them, so the
schema is an *intersection* of a structural type and a union. The IR has `Union` but no intersection
combinator: `Base`/`Mixins` ([models](../ir/models.md#composition-entries)) composes one
referent per conjunct, the shape `allOf` writes, and cannot state "conjoined with a union", and
[boundaries](../ir/boundaries.md#deliberate-exclusions) records why none was added. Target
languages are not the constraint here; TypeScript writes `{a: string} & (X | Y)` directly. Where the
conjunction *distributes*, [models](../ir/models.md#composition-beside-a-union) gives the
rule: the rest is composed into each variant, and the result is an ordinary `Union` of composed
`Model`s (or a map's `Map`, below), reported as an info `openapi/composition-lowering` at the schema, since nothing is lost
but the IR's shape no longer mirrors the source's, bar one thing: a `false` in the `allOf` states
that the composition admits nothing, which every composed variant then holds only as the closed
model [`allof-false-branch`](#allof-false-branch) gives it, with the entry kept on each. A
variant conjoins its branch by reference: a `$ref` branch's target, through the alias what is
written beside the `$ref` hoists, and an inline branch's own node, hoisted at its pointer as any
inline schema is ([`inline-hoisting`](#inline-hoisting)), which an outside `$ref` to that pointer
finds too. The referent is the variant's `Base` or a `Mixin` only where the branch lowers to an
object alone, null aside, or its read is cut short, as an `allOf`'s `$ref` entry composes
([`allof-classification`](#allof-classification)), and a `$ref` to a schema whose `type` list holds
an object composes that list's object variant, unless the branch writes a keyword beside its `$ref`,
which binds the whole list and which no node the variant names would hold. Any other branch that
an instance of the rest may satisfy, admitting an object among other kinds or every kind, is kept
verbatim on its variant under its keyword and index, `openapi:oneOf/<i>` or `openapi:anyOf/<i>`
(`degraded_lowering`), beside the rest as on an `allOf` entry, its provenance naming where it is
written, as an entry's own keywords are kept ([`allof-inline-residue`](#allof-inline-residue)); a
position distributes one union, so no two such keys coincide. It draws an info
`openapi/degraded-construct` at the branch. That is the branch's one home: it lowers at no pointer
of its own, and the target of a `$ref` it writes is the node it is wherever it is named. A schema
writing both a `oneOf` and an `anyOf`, beside the rest or as one inline entry of its `allOf`,
distributes the one [`competing-keywords`](#competing-keywords) chooses, the one whose branches
declare shape against the position, its `oneOf` where both do, and the `Union` keeps the other once
verbatim under its keyword, its provenance where it is written: as `validation_only` where its
branches declare no shape against the position, the rest of the `allOf` and the entry's own keywords
among it and neither union, with an info `openapi/validation-only-keyword`, and else as
`degraded_lowering`, drawing that rule's info where the two are written; where the chosen union is
one of the shapes below, the node keeps both as that shape keeps a union, with that shape's
findings alone, on one entry or two alike. Wherever it is written, the union passed over is a
conjunct of the rest the chosen one's branches are read against, for a dead branch (below) and for
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts), whether or not the chosen one
distributes: a variant admitting null alone, as a `$ref` to `{type: 'null'}`, is dead where that
rest excludes null, kept and warned as below, unless every variant would be, the two then sharing
no value, which that rule's one warning says, and the `Union` keeping them; one sharing no kind with the rest read
without either union, a union of null alone beside a rest admitting no null among them, leaves no
instance satisfying the two, whichever branch is taken, so the position keeps both as shape 4 does, and a schema writing no `allOf` draws that rule's warning
naming its own keywords and that union. One leaving that rest null alone does the same where no
branch of the chosen union admits null; where one does, the position admits that null and nothing
else, so it lowers as the rest keeping both as `degraded_lowering`, with no warning, and an `allOf`
of an inline object admitting null composes it, its `Model` taking the position as the schema
writing all three flat does.

One reading of the conjunction decides a position, wherever its unions and its rest are written:
the pair choice above; then the chosen union's dead branches, read against all else the
conjunction writes, the union passed over and any rest included; then a union leaving null alone,
which [`union-null-only`](#union-null-only) lowers; then one every branch of which is dead, a
choice among no shapes, so the position lowers as its other conjuncts say, keeping the union as
`degraded_lowering`, with the one warning of
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) reading the union as a conjunct, at the
schema; then the shape judgment below. A union nothing conjoins with is read against no rest, each
branch a variant and a null one its null. A `type` naming null alone is part of the rest like any
other keyword, and one admitting null alone is no object: where every branch shares no kind with it,
as in `{type: 'null', anyOf: [{type: string}, {type: integer}]}` or beside the 3.0 null written as
`{type: object, enum: [null], nullable: true}`, the position is the closed empty `Enum` the rest is,
keeping the union once, and the one warning names the dead branches at the union keyword, as beside
any rest that is no object alone (below), at every version and in every spelling. Where every branch
is a null branch beside an object rest excluding null, the nullable-inference policy lifts its
null onto the rest: `{type: object, properties: …, oneOf: [{type: 'null'}]}` is the `Model` behind a
reference the policy marks, its members its own and the union said, with the info
`openapi/inferred-nullable` at the branch and no warning, keeping what a branch writes beside its
null as [`union-null-variant`](#union-null-variant) keeps it, and a union passed over as beside any
rest. Where no branch lives and the policy reads the conjunction as admitting null otherwise, by
such a null branch beside a dead one or by its widening ([`nullable`](#nullable)), the position is
null alone too, keeping the union: the closed empty `Enum` behind a reference the policy marks, as
every reference to the schema is, a lifted branch drawing that info, and the dead branches of each
union, the one chosen and any passed over, named at its keyword, a branch saying nothing of null,
such as `{}`, sharing that null and living. With the policy off, such a null branch shares no value
with the rest and is dead, so `{type: object, properties: …, oneOf: [{type: 'null'}]}` is the
`Model` keeping the union, with the one warning at the schema.

Beside a rest that is no object alone (a scalar, an array, a `type` list holding no object), a
branch sharing no kind with the rest, a null one where the rest excludes null among them, is dead:
no variant, and one warning `openapi/unsatisfiable-schema` at the union keyword names each dead
branch with what it admits. A live branch declares shape unless every keyword it writes past those
of the rest names no shape (bounds, patterns, notes) or restates it, a `$ref` and any `format`
declaring one. Where one does, the live branches are a `Union` of their nodes, each conjoined with
the rest's one kind, a branch writing more than that kind's scalar reads kept on its own node, and
the rest's bounds on `Union.Constraints`: `{type: string, anyOf: [{format: ipv4}, {format: ipv6}]}`
is a `Union` of the two encodings. Where one branch alone lives, it is the choice the union leaves,
so the position is that branch's node so conjoined, a `Scalar` over it holding the rest's bounds,
its `Base` admitting the null the position admits, as every `Scalar`'s does
([scalars](../ir/scalars.md#aliases)), and no `Union` of one variant: `{type: string, oneOf: [{type:
integer}, {format: uuid}]}` is `uuid`, keeping the union as below. A rest holding one `$ref` to a
scalar, beside it of a shape only a `type` naming the scalar's kind and bounds, is conjoined so too,
wherever its `$ref`, its bounds and the union are written: on the position, on one entry together,
as `{allOf: [{$ref: B, oneOf: […], maxLength: 5}]}`, or on entries of their own at any depth, the
union's entry writing the bound or the `$ref` in an `allOf` of its own among them, each spelling
lowering as the flat one does. Each variant is what the `allOf` of the rest's `$ref`, the `type`
beside it, and its branch lowers to, lowered by the conjunction lowering itself
([`allof-refinement`](#allof-refinement)), its node minted at the branch's key: `{allOf: [{$ref:
B}], oneOf: [{format: uuid}, {format: date}]}` over a string `B` is the `Union` of the `uuid` and
the `date`, each keeping the `$ref`, as a recognized format beside a `$ref` to a scalar does, where
an unrecognized one restricts `B`; a `$ref` branch, one writing beside its `$ref` too, is what the
`allOf` of the two `$refs` is; and `{allOf: [{$ref: B}, {maxLength: 5}], oneOf: [{format: uuid},
{format: date}]}` is the `Union` of the two holding the `maxLength` in its `Constraints`, as beside
a `type` written inline, no variant holding it. `B`'s own bounds stay `B`'s, reached through the
`$ref`; the rest's notes are the position's. Where none does, the node of the rest keeps the union,
at a property a node of its own in every spelling. The union holding a dead branch is kept once,
`degraded_lowering`, and else `validation_only`. Beside a union of an object and another kind the
rest distributes by kind: an object branch's variant composes the rest's keywords that apply to
objects, another kind's is a `Scalar` over its branch holding that kind's bounds, or the branch's
node where no keyword of the rest applies to it, and a branch admitting several kinds is distributed
over its kinds alike. A branch listing several types, an object among them or none, is the `Union`
of a node per type, each the node its list lowers that type to, holding what the list writes of it,
conjoined with the rest's keywords of its kind, the `Union` saying what the list says of itself:
`{properties: {a: …}, minLength: 3, oneOf: [{type: [object, string]}, {type: integer}]}` is the
`Union` of the integer and of a model holding `a` and a string holding the `minLength`, so no string
the schema admits is left without a variant. A rest naming no kind, writing a bound a scalar branch
takes, beside branches of several kinds and no object goes to them so too: `{properties: {a: …},
minLength: 1, oneOf: [{$ref: Arr}, {$ref: Str}]}` is the `Union` of `Arr` and a `Scalar` over `Str`
holding the `minLength`, and the `properties`, applying to no kind the union admits, is kept
verbatim once with an info, wherever it is written. Such a variant composes nothing, so beside a
rest that is a map and nothing else it is that map's `Map` ([containers](../ir/containers.md)), the
kept branch and the bounds it takes on it. A variant holds the bounds written beside the union that
the kinds it admits take, its branch's within the rest's, and one no variant takes is kept on the
`Union` ([`constraints`](#constraints)): beside `type: object`, a `minLength` bounds no variant.
Object keywords written with no `type`, a `properties`, a `patternProperties`, a `required`, a
closure or a catch-all, are part of the rest too where the kinds the position lowers to are an
object alone ([`shape-applicator`](#shape-applicator)): what the branches declare, each an object,
or, where nothing declares a kind, what the kind-inference policy reads off them. Each variant, a
model over its branch, then holds those keywords, as beside `type: object`: `{oneOf: [{$ref: A},
{$ref: B}], additionalProperties: false}` is a `Union` of closed models over `A` and `B`, and a bare
`required` names the members each variant requires. A null branch is no variant of a distributed
union, as it is none of a plain one ([`union-null-variant`](#union-null-variant)): the reference to
the position admits `null` where the rest admits it too, so beside a rest writing `type: object` it
admits none, and beside one writing no `type`, or listing `null` in its `type`, it admits the
union's ([`nullable`](#nullable)), and a union written on an `allOf` entry beside such a rest
distributes past its null branch alike.

A branch no instance of the rest satisfies is no variant either. Every instance of the schema is one
of the rest, which admits objects alone, null aside, so a branch is dead where the kinds it lowers
to, as the admission reads them ([`allof-refinement`](#allof-refinement)), hold no object, and it
or the rest admits no null: a string, an array, a value set of strings, `false`, a `type` list
holding no object. A branch whose kinds the kind-inference policy read, or whose read is cut short,
decides nothing and lives, as does one naming a `$dynamicRef` the position does not expand, which
admits every kind, and every branch beside a rest the policy made an object; a branch admitting
null lives beside a rest that may admit it. Each null is read as [`nullable`](#nullable) reads one,
under the nullable-inference policy as it selects, and wherever the IR holds it: a branch admits
null where it is or names a union one of whose branches does, as a `$ref` to `{type: 'null'}`, a
`{type: [integer, 'null']}` or a further such union does, whose null lies on that variant's
reference rather than on one to the union ([`union-null-variant`](#union-null-variant)), and the
rest admits it by all it writes but the union, its `allOf` entries among it and the union passed
over for it, which admits null where one of its branches does, in every spelling. That read is the
schema's one answer on null, which no depth cuts ([`nullable`](#nullable)). The bounds of
[`allof-refinement`](#allof-refinement) cut short only what the choice compares: a branch whose
read passes them keeps its kinds, read whole, so a branch over a union of 300 strings is dead as one
over 100 is; but beside a rest that may admit null, whether it admits null is not read, and it
lives. The `Union` keeps each dead branch verbatim under the key a kept branch takes on a variant
(`degraded_lowering`), and the schema draws one warning `openapi/unsatisfiable-schema` naming each
with the kinds it admits, the code [`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) gives
conjuncts sharing no value, of which a dead branch and the rest are two; no finding is made at the
branch, and it lowers nowhere. Leaving out a branch no instance satisfies changes what neither a
`oneOf`'s "exactly one" nor an `anyOf`'s "at least one" admits, so `{type: object, anyOf: [{type:
object}, {type: array}, {type: string}]}` is a `Union` of one variant, as a union written with one
branch beside a rest is. Where the rest's own `allOf` conjuncts share no kind, the entry a union is
written on aside, the warning of that rule already says no instance satisfies the schema, and no
branch is read as dead. Nor is one where the rest of the conjunction, what the schema writes but the
union, an entry's own `type` and value set kept, admits anything but objects, null aside, as that
report reads its conjuncts, or its read is cut short, as by a `$ref` naming no schema: the union is
then a conjunct like any other, a contradiction with the rest is that report's to state, and a rest
whose kinds are not known draws neither, so a schema draws one of the two warnings at most.
`{allOf: [{$ref: Str}, {oneOf: [{type: boolean}, {$ref: Obj}]}]}` over a string `String` draws the
warning that its conjuncts share no value and none naming a dead branch. Where no branch
lives, the union is shape 5 below. A route the discriminator written with the union takes to a
dead branch routes to no variant, and the union keeps none: a `mapping` entry whose value's chain a
dead branch meets first, as a variant's branch meets one ([`discriminator`](#discriminator)), and a
`defaultMapping` doing so, are left out of the `Discriminator` and kept verbatim on the `Union`
(`degraded_lowering`), keyed by their path from the position as the discriminator's extensions are
([`vendor-extensions`](#vendor-extensions)): `openapi:discriminator/mapping/<key>`, the key one
escaped segment, and `openapi:discriminator/defaultMapping` for one written beside the union or the
`allOf`, and `openapi:allOf/<n>/discriminator/mapping/<key>` for one on the entry writing the union.
The name of the component a dead branch names, which OpenAPI routes by where no entry keys it and no
other branch names it, keys nothing in the `Mapping` either. The warning naming the dead branches
names each such route, the `defaultMapping`, then each `mapping` key and then each component name,
each in byte order, so a document whose routes are all the union's own compiles with no error; an
entry naming a schema the union does not list still routes to it, which
`passes.Validate` reports. Where no branch lives, the discriminator routes no branch, and is settled as
below.

A `discriminator` written with the union, where no branch composes the schema (shape 3), routes
the distributed union ([`discriminator`](#discriminator)): a `mapping` target, or the
`defaultMapping`, naming the component a `$ref` branch names routes to the variant composed over
that branch. OpenAPI routes a variant no entry names by the name of the component its branch
names, which a composed variant, named for its position, does not carry, so that route is written
into the `Mapping`, as [`discriminator`](#discriminator) writes it wherever a nil one would not say
it. No variant carries a `DiscriminatorValue`, which tags a subtype in a hierarchy, since the
mapping's keys tag the union's variants, and
[`discriminator-inference`](#discriminator-inference) may read the mapping off the tags they pin.

A `oneOf` or `anyOf` written as an inline entry of the schema's `allOf` conjoins with the rest of
the composition as one written beside the `allOf` does, so it lowers the same way, where the schema
writes no union of its own, its `allOf` composes rather than refines
([`allof-refinement`](#allof-refinement)), and the union is the one entry union whose branches
declare shape (below), judged against the rest without any entry's union as two beside the `allOf`
judge each other by neither, or of several the one written as a `oneOf`, as
[`competing-keywords`](#competing-keywords) chooses the `oneOf` of one schema writing both: each
other is kept once, on the `Union`, whichever is written first. An entry writing both is one such
union and lowers as a schema writing both does (above), the `Union` keeping the union it passes
over. Where the rest of the schema writes nothing a variant would carry, no keyword or only those
every branch says, as beside the union (below), and no `$ref` or other union, the union is alone and
lowers as written at the position, a `discriminator` or an `allOf` of notes written with it, on its
entry, on another or beside the `allOf`, read with it as written beside the bare union, its entry
the principal of a refining `allOf` ([`allof-refinement`](#allof-refinement)): `{allOf: [{oneOf:
[{$ref: X}, {type: 'null'}]}]}` is the nullable reference to `X` and `{allOf: [{oneOf: [{$ref: X},
{$ref: Y}]}]}` the `Union` of `X` and `Y` ([`union`](#union),
[`union-null-variant`](#union-null-variant), [`union-null-only`](#union-null-only)), keeping of the
union what the bare union keeps, and a note, bound or annotation beside it lands where it does
beside the bare union. A `oneOf` and an `anyOf` written so together, on one entry or one each on
two, at any depth, lower as one schema writing both with nothing beside them does, whatever kinds
their branches admit ([`competing-keywords`](#competing-keywords)): the entry of the one chosen is
the principal, its null branch lifted no more than that schema's, and the other is kept on the node
it lowers to, a `discriminator` on the other's entry leaving them a composition. A keyword some
branch does not say, as `type: object` beside a null branch, a property set or a `$ref`, written on
the union's entry, on another or beside the `allOf`, is what a variant carries, so there the union
distributes, one variant included, as beside the same keywords. A `discriminator` carries nothing a
variant would: on another entry or beside the `allOf` it routes the union alone, as written beside
the union. The `discriminator` written with a union is the one written beside it, else the one
beside the `allOf`, else the one the inline entries write, where one writes it or every one writes
it alike, each routing it as beside it. Entries writing different ones route nothing, each kept
whole, in whichever order they are written. One on the union's own entry routes the union alone. So
where the union's entry and the schema beside the `allOf` each write a different one, the entry's
routes the union, and the one beside the `allOf` is kept on the `Union` under
`openapi:discriminator` (`degraded_lowering`), its values read as every kept discriminator's are,
with an info `openapi/degraded-construct` at the schema, whether the union is alone or distributes
across another entry's members. So `{allOf: [{oneOf: [X, Y], discriminator: {propertyName: k}}],
discriminator: {propertyName: j}}` is the `Union` of `X` and `Y` routed by `k`, keeping `j`. The
`discriminator` routing the union does so as one beside it does, a `mapping` entry naming no schema
reported at the entry under the schema writing it, and it routes by name the schemas the union lists
([`discriminator-value`](#discriminator-value)). Its variants take their IDs from the branch's
pointers, its `$ref` and inline branches conjoin as above, and the entry keeps nothing of the union
or of a `discriminator` it writes, whose extensions and keys OpenAPI defines for no Discriminator
Object ride on the `Union` holding it ([`vendor-extensions`](#vendor-extensions)), what else the
entry writes merging as any entry does ([`allof-inline-residue`](#allof-inline-residue)). Whether a
route names the schema is read at the position, as for a union beside the `allOf`, so an inline
schema below a discriminated base no route names distributes. A union on an entry does not
distribute where it is one of the shapes below, where its branches declare no shape, or where it is
one of two entry unions declaring shape under one keyword, since distributing either would drop the
other and no rule ranks them. It is kept as what an entry writes is
([`allof-inline-residue`](#allof-inline-residue)): once, on the node the position lowers to, under
its keyword, or with its entry kept whole where that rule says, as for one nested past the
flattening depth. Where another union distributes, that node is the distributed `Union`.
Distribution cannot reach these shapes:

1. the structural rest is not a `Model`: a `const`, an `enum`, a scalar, or keywords written with
   no `type` where the kinds the position lowers to are not an object alone, beside a branch that
   may be no object, or where a cycle cuts the read short and the keywords infer no object, so there
   are no composition fields for the variants to carry;
2. a branch is a `$ref` that names no referent the compilation resolves — a cross-document target
   it does not intern, an undeclared component, a pointer addressing no schema — so it declines
   rather than composing a variant whose branch quietly went missing;
3. the schema declares a `discriminator`, the one written with the union, and a branch composes
   the schema through `allOf`, at any depth (`Cat: {allOf: [{$ref: Pet}, …]}`): the schema is the
   base of a hierarchy the discriminator routes, which a union of composed variants would no longer
   be the base of;
4. no branch of a union beside an `allOf` shares a kind with what the rest of the schema admits, a
   null among them only where the rest admits one too, so no instance satisfies the two together
   and a variant would hold no value: the position lowers as the rest does
   ([`allof-refinement`](#allof-refinement)), and the schema draws the warning of
   [`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) naming the union, and no other; the unions inline
   entries write are read together as two beside the `allOf` are, and so are a union and the one
   the position passes over for it (above), and a `oneOf` and an `anyOf` sharing no value with each other, beside
   a rest that is not a `Model`, leave no instance whatever it admits: the position lowers as its
   rest does in every spelling, keeping both, with that warning alone;
5. every branch but a null one of a union the rest would distribute is dead (above), so no variant
   would hold a value: the position lowers as the rest does, and the schema draws the warning naming
   the dead branches beside the info, a report a schema composing it through `allOf` takes for its
   own ([`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts)). Such a union on an `allOf` entry
   is read against the rest of the `allOf`, its own entry aside, and kept as an entry's keyword is,
   under `openapi:oneOf` or `openapi:anyOf` at the position
   ([`allof-inline-residue`](#allof-inline-residue)). Its entry is a conjunct sharing no kind with
   the rest, so the schema draws that rule's warning, a null the rest admits and no branch does
   being no value they share; where a null branch takes it, the schema draws the warning naming
   the dead branches instead, which says that no instance but null satisfies it. A chosen
   union of null alone has no branch to mark dead, so where it and the union passed over share no
   value, the schema draws the warning of shape 4 naming the two instead. A dead branch beside a live one on an entry is named as admitting
   no value the rest of the `allOf` admits, which may hold kinds beside an object that no branch
   holds.

In each, whatever structural rest the schema declares is lowered — `properties` or a declared
`type` yields a `Model` or typed node — and the union branches are kept verbatim in
`Unmodeled["openapi:oneOf"]` / `["openapi:anyOf"]` (`degraded_lowering`), reported as an info
`openapi/degraded-construct` at the schema naming which applied, the union said to intersect with the
structural keywords beside it, or with the rest of the schema where it writes none. In case 4, where the
schema draws the warning that no value satisfies it, that one warning says instead what it lowered as
and each union of its conjunction it keeps verbatim, by its path from the schema, and no union draws
an info of its own, beside the rest or on an entry, so one defect draws one finding in every
spelling. In case 2 the broken
reference is reported as well, as an `openapi/unresolved-ref` error, or, on a loop the compiler
reads, by the loop's one `openapi/cyclic-ref` ([`reference-cycles`](#reference-cycles)). Case 1's
sibling with no rest of its own leaves nothing to build: it reduces to `any`, and the sibling itself
is kept by [`shape-applicator`](#shape-applicator) rather than dropped, so the union's diagnostic
and the sibling's are both reported. A `null` branch in this shape is **not** lifted to `Nullable`:
the union it belongs to is no longer structural, so lifting one branch out of it would assert
something the lowered type does not say. The degradation is that the generated SDK is
*under-constrained* — it admits values the union would reject — which is why the branches must
survive for a validating emitter to reach.

Beside a value set the position or an inline entry of its `allOf` writes, an `enum` or a `const`,
where the rest of the conjunction admits no null, a union some branch of which is no value set
([`allof-refinement`](#allof-refinement)), whether the rest would keep it or conjoin its branches
with the rest's kind (above), is judged member by member: the value checker judges each member
against a `Union` of the branches, as the IR judges a value against a type, exclusive for a `oneOf`,
each branch saying yes, no or unknown of it: a `oneOf` admits a member
exactly one branch admits and every other refuses, and refuses one two branches admit or every one
refuses, and an `anyOf` admits a member one admits and refuses one every one refuses, whatever
another leaves unknown; any other member is unknown. A branch is read through its `$ref`s to the
schema object whose `type`, value set and bounds it writes; a `pattern` outside the subset the
reader reads ([patterns](../ir/values.md#patterns)) or a `format` there, or a keyword it does not
read, such as `not` or one its dialect does not define, leave unknown a member the branch's other
keywords admit, and refuse one they refuse, as a schema's keywords conjoin; an `allOf` or keywords
beside a `$ref`, or kinds the kind-inference policy read, leave it unknown of a member. An unknown
member is no refusal: it stays.
So `{enum: [ab, abcd], oneOf: [{maxLength: 3}, {maxLength: 4}, {pattern: '^(?=a)'}]}` refuses `ab`,
which two branches admit, and keeps `abcd`, which one admits and the pattern leaves unknown. The
members are judged whatever kinds of value they are, and against a union a `$ref` the position
conjoins names, beside it or as an `allOf` entry, as against one written beside it, a member that
union refuses left out and reported alike: `{$ref: U, enum: [1, 1.5]}`, `U` being `{oneOf: [{type:
integer}, {type: number}]}`, is the `Enum` of `1.5`, as its flat twin is. There the `$ref` is kept,
as beside any value set narrowing it, and a refusal by several unions names each. Where every member satisfies the union, it says
nothing: it is neither kept nor reported, nor are its dead branches, and the position is the value
set, in every spelling, written flat, bare, beside an `allOf` or on its entry: `{type: string, enum:
[a, b], oneOf: [{type: string}, {type: integer}]}` is the `Enum` of `a` and `b` keeping nothing.
That holds only where every key each branch writes says nothing the set does not: a kind, a value
set, a bound, a `$ref` or a union, which the judgment reads, or a key saying nothing of an instance
that is no note and no extension. A note, an example among them, or an extension on a branch keeps
the union once, as where it refuses a member, its dead branches reported, the position still the
value set: `{enum: [a, b], oneOf: [{type: string, description: d}, {type: integer}]}` is the `Enum`
of `a` and `b` keeping the `oneOf`; but one on a branch writing one member alone is that member's,
as beside a union of value sets ([`allof-refinement`](#allof-refinement)), and keeps no union.
Where the union refuses some, the position is what a flat `enum` of the others lowers to, the `Enum`
of them, or the `Union` of their literals where they are of several kinds
([`enum-const`](#enum-const)). Where it refuses every one, the position is the closed `Enum` with
no member, typed as the value set types it, by no primitive where its members are of several kinds.
Either way the members refused draw one `openapi/unsatisfiable-schema` warning, at the position,
however the set and the union are written, flat, over `allOf` entries or behind a `$ref`, naming
each, how many of the refusing union's branches it satisfies and, where several refuse, that union;
none is drawn where a member is written, so where the report sits turns on no order of entries, as
for value sets sharing no member. Either way the union is kept once, as beside any rest
that is no object, and the `enum` or the `const` as `validation_only`, which holds the members
refused: `{enum: [a, b], oneOf: [{type: string}, {enum: [a]}]}` is the `Enum` of `b`, `a`
satisfying two branches, `{enum: [a, 1, true], anyOf: [{type: string}, {type: integer}]}` the
`Union` of the literals `a` and `1`, and `{const: a, anyOf: [{type: string, minLength: 2}, {type:
integer}]}` the closed `Enum` with no member. Where the union refuses no member and leaves one
unknown, a member is written by no such value set, or the judgments, a member against a branch
each, pass 4096, the union is as its branches' kinds read it. Beside a second union passed over,
a conjunct of the rest (above), the members judged are those of the set that union admits, where
its every branch states values, and a union refusing none is kept as the one passed over is, the
position the value set as written: `{const: b, type: string, anyOf: [{enum: [b]}, {enum: [c, a]}],
oneOf: [{const: a, minLength: 1}, {const: c}]}` is the closed `Enum` with no member, as it is
written without its `anyOf`. Where the union passed over leaves the set no member, no branch of the
union chosen shares a value with the rest: each is named dead, and the position is the closed
`Enum` with no member keeping both, as beside a union of value sets.

A schema a `discriminator` on an `allOf` ancestor routes to, by a `mapping` key or by its name as a
component ([`discriminator-value`](#discriminator-value)), is not distributed either: the route names
what the schema lowers to, which as a `Union` would be no subtype of that ancestor (`ir.IsSubtype`,
what `passes.Validate` holds a route to another type to). It stays the `Model` its composition lowers
to, under that ancestor and with the tag that rule gives it, and composes its union by reference, as
an `allOf` naming a component holding the union does
([models](../ir/models.md#a-union-a-composition-names)):
its last `Mixin` names a `Union` of the union's branches, each lowered as a union written alone
lowers it. No schema occupies that `Union`, so it is minted at the keyword writing the union,
`…/Cat/oneOf` beside the `allOf` or `…/Dog/allOf/1/oneOf` on an entry, in the `composed`
namespace, apart from the entry's own node, which an outside `$ref` to the entry still finds. The
`Model` keeps nothing of the union, what an entry writes beside it merging as any entry does, nor of
a union the conjunction passes over: wherever it is written, on the entry holding the other, on an
entry of its own at any depth or beside the `allOf`, the `Union` keeps it once under its keyword,
as one entry writing both keeps it: as `validation_only` with an info
`openapi/validation-only-keyword` where its branches declare no shape against the position, else as
`degraded_lowering` with an info `openapi/degraded-construct`, its provenance and its info where it
is written, so every spelling of the pair lowers alike. A
`discriminator` written with the union is the `Union`'s, routing its variants, so the `Model`
holds none, but for one naming the empty string as its tag, which the `Union` cannot hold and the
`Model` lowers and keeps as [`discriminator`](#discriminator) says. It is reported as an info `openapi/composition-lowering` at the schema. Whether a route
names the schema is read at its position, and a discriminator written beside a union routes by name
only what that union lists, so beside a schema it does not list, and no `mapping` key names, a union
distributes.

A keyword beside the union that every branch already says adds nothing to it: a `type` naming each
kind a branch admits, null included, and a `format`, an `enum`, a `const` or an `items` each branch
is held to, read as [`allof-refinement`](#allof-refinement) reads what a conjunct admits and within
its bounds, a read cut short saying none. An `items` written as a list, a draft's tuple, is said by
no branch. Where the branches declare shape (below) and say every
keyword of the rest, the schema means the union alone, and it lowers as if those keywords
were not written: `{type: string, anyOf: [{$ref: V4}, {$ref: V6}]}` as `{anyOf: [{$ref: V4},
{$ref: V6}]}`, and `{type: object, oneOf: [{$ref: A}, {$ref: B}]}` as the union of `A` and `B`, not
a union of models composed over each, which a `discriminator` beside it routes. A `nullable` beside
such a union reads as it reads beside any union ([`nullable`](#nullable)), and a keyword the
branches do not all say, a bound or a `format` among them, is kept unread as beside a
union ([`shape-applicator`](#shape-applicator)). Branches declaring no shape only narrow the rest,
which stays validation logic beside it whatever they repeat, and a `discriminator` beside the union
keeps the rest where a branch composes it (shape 3).

A `discriminator` beside any of these shapes whose rest lowers to a `Model`, shape 3 written on an
`allOf` entry among them and shape 5 on an entry, stays on that `Model` and routes as a model's does
([`discriminator`](#discriminator)): to the model itself and to its subtypes at any depth
(`ir.Supertypes`, which counts no mixin), each component a `$ref` branch names routed by its name —
`oneOf`'s branches where `oneOf` and `anyOf` are both declared, since `oneOf` wins. An inline branch,
or one naming no component, is no route unless the `mapping` names it. A route to a type that is
neither the model nor a subtype of it is set aside, as on any model: an entry or the `defaultMapping`
kept verbatim, and a branch's route by name left unwritten, with one info `openapi/unmodeled-construct`
at the branch, the union already holding the `$ref` verbatim. Where every route is set aside and none
stays typed, as at a position with no name of its own, the whole object (`propertyName`, `mapping`,
`defaultMapping`) is kept verbatim in `Unmodeled["openapi:discriminator"]` on the node keeping the
union, with one info `openapi/degraded-construct` at the discriminator; a subtype keeps the
`DiscriminatorValue` its mapping key gives it, since that is still the tag its instances carry, and a
rest that leaves holding a map and nothing else lowers to that map's `Map`
([containers](../ir/containers.md)). A union whose branches declare no shape (`validation_only`) is
held to the same rule. A multi-typed rest leaves no discriminator to settle:
[`type-arrays`](#type-arrays) keeps it on the `Union` the rest lowers to, beside the kept union. The
compiler decides once every node is interned (`compilerkit.Fixup`), because neither the walk nor the
source schemas can answer it: a subtype declared after the `Model` has no `Base` while the `Model`
lowers, and a schema whose `allOf` names the `Model` may still lower to no subtype — an `enum` or a
`const` beside it.

A union whose branches declare no shape at all (`oneOf: [{required: [a]}, {required: [b]}]`) is not
a degradation and is not one of these shapes: it narrows the rest without reshaping it, which is
validation logic, so it is kept under `validation_only` with the keyword family of
[boundaries](../ir/boundaries.md#validation-only-constructs) and reported as an info
`openapi/validation-only-keyword` at the schema ([`validation-only`](#validation-only)). A `$ref`
branch declares shape and a boolean one declares none. An inline branch declares shape where one
keyword it writes does, and a keyword is judged alike whether the branch writes it alone or beside
the rest's own `type`, so repeating the rest never changes the answer:

1. A keyword that documents the instance (`title`, `description`, `$comment`, `deprecated`,
   `examples`, `example`, `externalDocs` or an `x-` extension), names the schema or its dialect
   (`$anchor`, `$dynamicAnchor`, `$schema`, `$vocabulary`, and `$id`, or its draft twin, where the
   branch writes no relative reference at any depth), holds schemas it does not apply (`$defs`),
   says whether it may be null (`nullable`), or only narrows what the rest shapes declares none,
   whatever it holds. The narrowing keywords are `required`, the value constraints and collection
   bounds of [`constraints`](#constraints), and the validation-only keywords of
   [boundaries](../ir/boundaries.md#validation-only-constructs), an `unevaluatedProperties` other
   than `false` among them. A keyword written `null` is left out
   ([`null-keywords`](#null-keywords)).
2. `type`, `format`, `enum` and `const` declare none where every value the rest admits holds to
   them, null aside for `type`, read as [`allof-refinement`](#allof-refinement) reads what a
   conjunct admits: from the rest's own keywords and its `allOf`, across each `$ref`, leaving out
   the unions the rest itself writes. So `type: object` beside an object rest declares none, nor
   does `type: [object, 'null']`, a `type` naming only `null` contributes the null and nothing else,
   and `format: date` beside a bare `type: string` declares shape. `format: password` asks for
   redaction and names no form ([`password`](#password)), so it declares none, as an `x-sensitive`
   asking the same declares none by point 1: an SDK reads neither reason's entry, so a secret one
   branch alone writes is lost to it either way.
3. `properties` and `items` declare none where each property the branch writes, and its element,
   restates the rest's declarations of it: those in the rest's own `properties` or `items`, and in
   a schema its `allOf` composes, through any nesting and across `$ref`s, but not in a union's
   branch. A schema restates its declarations where it is a boolean, which says nothing or only
   forbids what it is written for; where one of them is written alike against one base, as
   [`allof-refinement`](#allof-refinement) compares two schemas; where they admit nothing together;
   or where each key it writes says nothing they do not say together, by points 1, 2 and 4 read
   against what they admit together, a `$ref` landing on a schema they compose through `allOf`
   conjuncts and `$ref`s, and its own `properties` and `items` restating what they declare of those
   in turn. The keywords beside a `$ref` conjoin with it at every version
   ([`ref-use-site`](#ref-use-site)). So `{type: string}` restates
   `{type: string, format: uri, minLength: 1}`, `{type: string, minLength: 2}` restates
   `{type: string}`, `{type: string, format: uri}` restates `{type: string}` declared beside
   `{format: uri}` but not `{type: string}` alone, and `{$ref: X}` restates
   `{allOf: [{$ref: X}], description: d}`. A property or element none of the rest's declarations
   names is new shape.
4. An `allOf` declares none where each conjunct declares none, judged as the schema writing it is,
   so `{allOf: [{required: [a]}]}` reads as `{required: [a]}`. A `$ref` conjunct of a branch itself
   declares shape, as a `$ref` branch does.
5. Every other keyword declares shape: `prefixItems`, `additionalProperties`, `patternProperties`,
   an `unevaluatedProperties` of `false`, a nested `oneOf` or `anyOf`, `$dynamicRef`,
   `discriminator`, `readOnly`, `writeOnly`, `default`, `xml`, the content vocabulary, an `$id`
   (or its draft twin) beside a relative reference, and any keyword of no vocabulary.

A branch declaring shape falls to the shapes above. The branches and the rest are read within
the bounds of [`allof-refinement`](#allof-refinement), which a union's branches share, an `enum`
a branch writes counting its members, and the rest only as far as they need. The rest is read
twice, each reading within bounds of its own: first what the schema itself writes, its own keywords
and its own `properties` and `items`, nothing it composes, which judges every branch; then, for each
branch that reading does not find restating, the whole rest as points 2 and 3 read it. A branch
restating the first restates the second, more declarations admitting less, so the first decides
what the schema's own keywords decide however long its composition, and where it does not finish it
decides none, so which branches it decides never turns on their order. Within a reading, a branch
writing only keywords point 1 names reads none of it, the declarations of what a schema nests are
read only where it nests something, and what the rest declares of one property or element is read
once, however many branches restate it. A read that does not finish says nothing, so its union is
judged as one whose branches declare shape.

- Cases: `allof-oneof-cooccurrence`, `discriminated-union-beside-model`,
  `discriminated-union-distributed`, `unhomed-keywords`,
  `keywords-at-every-outcome`, `union-restated-branches`, `union-restated-type`,
  `union-inline-branches`, `allof-union-branch`
- Codes: `openapi/composition-lowering`, `openapi/degraded-construct`, `openapi/unsatisfiable-schema`,
  `openapi/unresolved-ref`, `openapi/validation-only-keyword`
- Tests: `schema.TestUnion_NoLiveBranchDrawsOneFindingSayingWhatItKeeps`, `schema.TestKeptUnionsWhy_SaysWhatTheUnionIntersectsWith`,
  `e2e.TestChoice_ANullBranchIsDeadWhereTheUnionPassedOverKeepsNullOut`,
  `schema.TestValueSetUnion_BesideAUnionPassedOverIsReadAgainstTheSet`,
  `e2e.TestUnionBesideValueSet_TypedBranchesEveryMemberSatisfiesSayNothing`,
  `e2e.TestUnionBesideValueSet_AConstSatisfyingTheUnionSaysNothing`,
  `e2e.TestUnionBesideValueSet_ABranchSayingMoreThanTheSetIsKept`,
  `e2e.TestUnionBesideValueSet_TypedBranchesRefusingSomeMembersNarrowTheEnum`,
  `e2e.TestUnionBesideValueSet_TypedBranchesRefusingEveryMemberLeaveNoValue`,
  `e2e.TestUnionBesideValueSet_TypedBranchesRefusingTheConstLeaveNoValue`,
  `e2e.TestUnionBesideValueSet_AMemberTheReaderCannotJudgeLeavesTheUnion`,
  `e2e.TestUnionBesideValueSet_AMixedSetIsJudgedMemberByMember`,
  `e2e.TestUnionBesideValueSet_EachBranchIsCountedThreeWays`,
  `schema.TestReferencedUnions_JudgeASetAsOneWrittenBesideIt`,
  `e2e.TestUnionBesideRest_ADeadBranchBesideObjectsAndStringsIsNamedSo`,
  `e2e.TestUnionBesideRest_ALoneNullBranchLiftsOntoTheObject`,
  `e2e.TestUnionBesideRest_ATypeListBranchIsSplitByKind`,
  `e2e.TestUnionBesideRest_ARefRestConjoinsEachBranchAsItsAllOf`,
  `e2e.TestUnionBesideRest_ARefRestConjoinsWhereverItsConjunctsNest`,
  `schema.TestUnionBeside_ARefBodyConjoinsEachBranchAsItsAllOf`,
  `schema.TestUnionBeside_ARefBodysBoundsAreTheUnionsAsInline`,
  `schema.TestUnionByKind_ATypeListHoldingAnObjectSplitsOverItsKinds`,
  `schema.TestUnionBeside_ADiscriminatorOnAnEntryIsAsWrittenFlat`,
  `schema.TestUnionBeside_ADiscriminatorBesideADistributingAllOfIsKeptAsWhereItDoesNot`,
  `schema.TestUnionBeside_AnEntrysTypeAndFormatLowerAsTheirFlatTwin`,
  `schema.TestUnion_ANullOnlyBodyNamesItsDeadBranchesAtTheUnion`,
  `e2e.TestUnionBesideRest_AValueSetBesideThePositionsUnionLowersAsFlat`,
  `schema.TestUnion_ThePolicysNullIsSaidToBeThePolicys`,
  `schema.TestUnion_ThePolicysNullableLeavesNullAloneWhereNoBranchLives`,
  `schema.TestCollapsedUnion_APassedBranchSayingNothingOfNullSharesIt`,
  `schema.TestCollapsedUnion_AWidenedNullReportsTheBranchesAClosureRefuses`,
  `schema.TestUnion_ANullBranchOfAPairIsDeadWhereTheOtherKeepsNullOut`,
  `schema.TestUnion_APairWhoseChosenVariantsAllAdmitNullAloneKeepsThem`,
  `schema.TestUnion_ADeadNullBranchOfAPairIsReportedByTheNullKeptOut`,
  `schema.TestUnion_AConstNullPairBesideARefWarnsOnceWhereverWritten`,
  `schema.TestUnion_AUnionPassedOverLeavingTheBodyNullAloneIsApartWhereverWritten`,
  `schema.TestUnion_APairSharingNullAloneWithANullableBodyIsNullAloneWhereverWritten`,
  `e2e.TestChoice_AUnionSharingNoKindWithARestThatIsNoModelLowersAsTheRest`,
  `e2e.TestChoice_AUnionRestatingAScalarRestIsKeptByTheRest`,
  `e2e.TestChoice_AnEntryTypeSharingNoKindWithItsUnionLowersAsBesideTheAllOf`,
  `e2e.TestCompile_ADeadBranchIsReadAgainstWhatTheRestAdmits`,
  `e2e.TestCompile_AReadPastTheAdmissionCapsKeepsItsKinds`,
  `e2e.TestCompile_ABranchPastTheAdmissionCapsBesideANullableBodyLives`,
  `e2e.TestCompile_ABranchIsDeadWhereItOrItsBodyAdmitsNoNull`,
  `e2e.TestCompile_ABodyKeepsOutTheNullItsChainKeepsOutAtAnyDepth`,
  `schema.TestAdmission_ACapStopsTheChoicesSummaryAlone`,
  `schema.TestUnreachableBranch_ReadsABranchPastTheCapsByItsKinds`,
  `e2e.TestCompile_ARestOfAValueSetIsNotSaidToRefuseABranchItAdmits`,
  `e2e.TestCompile_AUnionBesideAnyRestDrawsOneWarningPerUnionAtMost`, `schema.TestOneOf_CoDeclaredNotDistributedReasons`, `schema.TestLower_AllOfWithOneOfKeepsBoth`,
  `e2e.TestAllOfUnion_AUnionSharingNoKindWithTheRestIsKeptNotDistributed`,
  `schema.TestOneOf_CoDeclaredKeywordsEveryBranchSaysLeaveTheUnionAlone`,
  `schema.TestOneOf_CoDeclaredTypeReadsNullableByItsDialect`,
  `schema.TestOneOf_CoDeclaredInlineBranchIsConjoinedByItsNode`,
  `schema.TestOneOf_CoDeclaredBranchNoObjectSatisfiesIsNoVariant`,
  `schema.TestOneOf_CoDeclaredBranchIsKeptWithoutAnExtensionNoJSONHolds`,
  `schema.TestOneOf_CoDeclaredBranchOnALoopKeepsItsRef`,
  `e2e.TestVariantBounds_AVariantNamesOnlyAnObjectBranchAsItsBase`,
  `e2e.TestVariantBounds_AVariantOverATypeListComposesItsObject`,
  `e2e.TestVariantBounds_AVariantKeepsATypeListOrAUnionHoldingNoLoneObject`,
  `e2e.TestVariantBounds_ATypeListBranchWritingBesideItsRefIsKept`,
  `schema.TestOneOf_CoDeclaredTypeListBranchComposesItsObject`,
  `schema.TestOneOf_AKeptBranchIsKeyedByItsKeywordAndIndex`,
  `schema.TestOneOf_AVariantKeepingItsBranchBesideAMapIsAMap`,
  `e2e.TestCompile_AVariantKeepingItsBranchBesideAMapIsThatMap`,
  `schema.TestOneOf_AKeptBranchIsHeldOnceAndReportedOnce`,
  `e2e.TestCompile_ABranchAVariantKeepsLowersNowhereElse`,
  `e2e.TestCompile_ABranchNoObjectSatisfiesIsNoVariant`,
  `e2e.TestCompile_AnUntypedBranchLivesWithKindInferenceOff`,
  `e2e.TestCompile_AMappingToADeadBranchIsNoRoute`,
  `e2e.TestCompile_TheNameOfADeadBranchIsNoRoute`,
  `e2e.TestCompile_ADefaultMappingToADeadBranchIsNoRoute`,
  `e2e.TestCompile_ADiscriminatorBesideAUnionNoBranchOfWhichLivesKeepsItsOwnRoute`,
  `schema.TestDiscriminator_ARouteToADeadBranchRoutesNowhere`,
  `e2e.TestEntryClosure_ADeadBranchDeclaringMembersLeavesTheClosureTyped`,
  `e2e.TestCompile_TwoUnionsOnEntriesKeepTheirBranchesApart`,
  `e2e.TestCompile_AnEntryUnionNoBranchOfWhichLivesIsKeptOnTheEntry`,
  `e2e.TestCompile_AnEntryUnionBesideARestAdmittingNullIsKeptAndWarns`,
  `e2e.TestCompile_AnEntryUnionWhoseNullBranchAloneLivesSaysWhatNullIntersects`,
  `e2e.TestCompile_ABodyBesideANullBranchAndNoLiveOneAdmitsNull`,
  `schema.TestOneOf_TheWarningOfADeadBranchSaysWhereTheUnionIs`,
  `e2e.TestCompile_ABranchBesideABodyThePolicyMadeAnObjectLives`,
  `schema.TestOneOf_ADeadBranchIsKeptWithoutAnExtensionNoJSONHolds`,
  `schema.TestOneOf_ADeadBranchIsReadForTheNullTheBodyAdmits`,
  `schema.TestOneOf_CoDeclaredBareRequiredConjoinsObjectBranches`,
  `schema.TestUnion_AListOfItemsBesideTheBranchesIsNotSaid`,
  `schema.TestAllOf_AUnionEntryDistributesAsBesideTheAllOf`,
  `e2e.TestChoice_TwoUnionsBesideARestDistributeTheOneOf`,
  `e2e.TestChoice_BothKeywordsOnOneEntryDistributeTheOneOf`,
  `e2e.TestChoice_BothKeywordsOnOneEntryKeepWhatTheyKeepBesideTheAllOf`,
  `e2e.TestChoice_AnEntryWritingBothBesideAnotherOneOfDistributesNeither`,
  `e2e.TestChoice_BothKeywordsOnOneEntryOfARoutedSubtypeKeepTheAnyOfAsBeside`,
  `e2e.TestChoice_TwoUnionsOverARestLowerAlikeWhereverWritten`,
  `e2e.TestChoice_AnEntryHoldingBothIsJudgedWithoutThemAtAnyDepth`,
  `schema.TestUnion_AnEntryHoldingBothIsReadWithoutThemWhereverListed`,
  `e2e.TestChoice_TwoAnyOfUnionsBesideARestDistributeNeither`,
  `e2e.TestChoice_TwoOneOfUnionsBesideARestDistributeNeither`,
  `schema.TestUnion_ARoutedSubtypeComposesItsUnionAsAMixin`,
  `schema.TestUnion_ARoutedSubtypeKeepsAUnionItPassesOverOnItsMixin`,
  `schema.TestUnion_ARoutedSubtypeSharedByTwoOperationsComposesItsUnionOnce`,
  `schema.TestComposeMixin_NeedsAModel`, `schema.TestUnion_AnEntryUnionNoRouteNamesDistributesAsBeside`,
  `schema.TestAllOf_ADiscriminatedEntryUnionDistributesAsBeside`,
  `schema.TestAllOf_ADiscriminatedEntryUnionReportsItsMappingAtTheEntry`,
  `schema.TestAllOf_AnEntryDiscriminatorKeepsWhatNoFieldHolds`,
  `schema.TestAllOf_AHierarchyBaseEntryUnionHoldsItsDiscriminatorToItsRoutes`,
  `schema.TestOneOf_CoDeclaredBesideAComposingAllOfDistributes`,
  `schema.TestOneOf_CoDeclaredRestatementOfTheBodyItselfOutlastsItsComposition`,
  `schema.TestOneOf_CoDeclaredOwnReadingSettlesInAnyBranchOrder`,
  `schema.TestOneOf_CoDeclaredUnresolvableBranchIsNotDistributed`,
  `schema.TestOneOf_CoDeclaredBranchAfterASkippedOneIsReported`,
  `e2e.TestCompile_ABranchOnALoopIsReportedOnlyAsTheLoop`,
  `schema.TestDiscriminatorBesideUnion_AMapKeepingARouteStaysAModel`,
  `schema.TestOneOf_CoDeclaredRestatingBranchDeclaresNoShape`,
  `schema.TestOneOf_CoDeclaredBranchSayingMoreDeclaresShape`,
  `schema.TestOneOf_CoDeclaredBranchSayingMoreBesideANonModel`,
  `schema.TestOneOf_CoDeclaredBranchKeywordIsJudgedAloneAsBesideTheType`,
  `schema.TestOneOf_CoDeclaredUnionReadPastItsBudgetDeclaresShape`,
  `schema.TestOneOf_CoDeclaredRestatementReadsReferencesAgainstTheirBase`,
  `schema.TestOneOf_CoDeclaredShapelessBranchesAreValidationLogicAtEachPosition`,
  `schema.TestOneOf_CoDeclaredDiscriminatorRoutesTheComposedVariants`,
  `schema.TestOneOf_CoDeclaredDiscriminatorImpliesNoRouteIntoAnotherDocument`,
  `schema.TestUnion_ASchemaNoRouteNamesDistributesBesideItsAllOf`,
  `schema.TestNullBranch_BesideABodyIsLiftedPastTheDistribution`,
  `e2e.TestUnionNullVariant_ADistributedUnionLiftsItsNullBranch`,
  `e2e.TestUnionNullVariant_AUnionAloneOnAnEntryIsTheReferenceItsBareSpellingIs`,
  `e2e.TestUnionAlone_OnAnEntryLowersAsWrittenAtThePosition`,
  `e2e.TestUnionAlone_ABodyBesideItStillDistributes`,
  `e2e.TestChoice_TwoUnionsAloneLowerAsOneSchemaWritingBoth`,
  `e2e.TestChoice_AUnionOfNullAloneBesideObjectsLowersAsTheOtherUnsatisfiedPairs`,
  `e2e.TestChoice_UnionsSharingNullAloneWithEachOtherDrawOneWarning`,
  `e2e.TestChoice_AUnionOfNullAloneBesideAnAllOfDrawsOneWarning`,
  `e2e.TestChoice_ANullBranchIsReadAgainstTheUnionPassedOver`,
  `schema.TestUnion_ANullBranchIsReadAgainstTheUnionPassedOver`,
  `e2e.TestChoice_TwoUnionsSharingNoValueWarnOnceBesideAnyRest`,
  `schema.TestUnion_TwoUnionsSharingNoValueBesideAScalarKeepBoth`
- Status: partly built: a discriminator routing to the model holding it moves though that route is
  legal (#1806).

### `union-beside-ref`

A `oneOf` or `anyOf` written beside a `$ref` is a union beside the conjunction the `$ref` is one
conjunct of, and lowers as the same union written beside an `allOf` of the `$ref` does
([`union-beside-structure`](#union-beside-structure), [`allof-refinement`](#allof-refinement)):
consumed where the target already says it, kept as validation logic where its branches declare no
shape, distributed over an object where they declare one, with an info
`openapi/composition-lowering` at the position, and kept, with the warning
[`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts) gives, where it shares no kind with the
target.

- Cases: `union-beside-ref`
- Codes: `openapi/composition-lowering`
- Tests: `e2e.TestRefConjunction_AUnionBesideARefLowersAsBesideAnAllOfOfIt`

### `competing-keywords`

Keywords conjoin, so `{const: a, enum: [a, b]}` admits `a` alone rather than being a malformed
document, and `{oneOf: […], anyOf: […]}` demands both, yet a position lowers to one node.
Three families compete for it: the value keywords `const`, `enum` and `allOf`, picked in that
order; the two union combinators, where the one whose branches declare shape against the position
wins, the `oneOf` where both or neither do, the one `oneOf` beside several `anyOf`s, and none where
one keyword is written several times alone; and a parameter's or header's `schema` beside
its `content`, where `content` wins, since a media-type entry names both a schema and the media type
serializing it and the IR models both ([`content-parameters`](#content-parameters)). The IR has no
intersection combinator ([boundaries](../ir/boundaries.md#deliberate-exclusions), as for
[`union-beside-structure`](#union-beside-structure)), so the position lowers as the picked keyword
— the most it can express there — and each keyword passed over is kept verbatim in
`Unmodeled["openapi:<keyword>"]` under `degraded_lowering` at that keyword's own pointer, reported
as one `openapi/degraded-construct` naming what was picked and what was kept: an info, and a
warning where a parameter's or header's `schema` is passed over for its `content`. An `enum` the
`const` a position lowers as passes over is kept and reported so wherever either is written, beside
the `allOf` or on any of its entries: `{allOf: [{enum: [a, b]}, {const: b}]}` keeps the `enum` as
`{enum: [a, b], const: b}` does, with that one info at the schema. A `const` and an
`enum` sharing no member admit no value at all, which [`enum-const`](#enum-const) lowers and reports
in place of that info. Two consequences
are deliberate. The chosen combinator still becomes a `Union` rather than degrading to the top
type, because that `Union` is a shape the IR *can* express and discarding it as well would model
nothing at all. And a `{X, null}` `oneOf` written beside an `anyOf` does **not** collapse to
nullable `X` ([type-graph](../ir/type-graph.md#type-references)), because the collapse
asserts the position *is* nullable `X` while the co-declared `anyOf` conjoins with it, and
collapsing would resolve the position to a shared primitive, which must never carry one
declaration's keywords. The same preference, judged against the position, decides between a `oneOf`
and an `anyOf` written on one entry of an `allOf` or one each on two, whether it refines
([`allof-refinement`](#allof-refinement)) or composes
([`union-beside-structure`](#union-beside-structure)), whichever is written first and whatever
kinds the other entries admit, the one passed over kept with its entry; with nothing else
conjoining with them, the two lower as one schema writing both does, wherever their entries are.
Written one each on two entries of an `allOf` that refines, or one beside the `allOf` and the
other on an entry, the
chosen union collapses no more than it does beside the `allOf`, the rest beside them or none: the
chosen `anyOf: [{type: 'null'}, {$ref: S}]` stays a `Union` of `S` behind a nullable reference,
not a nullable reference to `S`. Where the two share no value, a null only where both admit it,
the schema writing them draws the warning of [`allof-disjoint-conjuncts`](#allof-disjoint-conjuncts)
once, beside the info, whether or not it writes an `allOf`, and lowers as it would without it; so
do two sharing only a null that the rest beside them excludes, which leaves them no value with it.
Whether they share a value is read once for the position, as the choice reads its conjuncts,
value sets included, so `oneOf: [{type: string, enum: [a]}]` and `anyOf: [{type: string, enum: [b]}]`
share none, and each is named by what it admits, `oneOf: one of ["a"]`, the members its branches'
value sets write, or the size of a set some branch holds otherwise. The chosen union's branches
are read against the one passed over and the rest, as
[`union-beside-structure`](#union-beside-structure) reads dead branches: one sharing no kind with
them is dead, where every branch is the position lowers as its other conjuncts say, keeping both,
and where only null survives it is the closed empty `Enum` behind a nullable reference
([`union-null-only`](#union-null-only)); the union passed over is kept once, on the node the
position lowers to, a distributed `Union` included, or on the `Union` a subtype a discriminator
routes to composes as a mixin ([`union-beside-structure`](#union-beside-structure)). The two are conjuncts for
null too: the reference to the position admits null only where each may, so
`{$ref: T, oneOf: [{type: object, properties: {x: {type: string}}}], anyOf: [{type: object},
{type: 'null'}]}`, over an object `T`, is not nullable and draws no `openapi/inferred-nullable`,
in every spelling. A
refinement folds neither union of such a pair into its principal as said, wherever they are
written: the one passed over is kept as one schema writing both keeps it, though its branches
declare nothing, as `anyOf: [{}]` does. Where a *structural* sibling is written as well, beside the two or on another entry
of the `allOf` holding them on one entry or two,
[`union-beside-structure`](#union-beside-structure) applies instead. It distributes the one whose
branches declare shape against the position, the `oneOf` where both do, and keeps the other once,
on the distributed `Union`. An `allOf` that refines is no such sibling but a conjunction the unions
are conjuncts of ([`allof-refinement`](#allof-refinement)). Beside a scalar
rest a pair lowers as one union does there, in every spelling, one union beside the rest's keywords
and the other on an `allOf` entry among them: the chosen union's `Union` where its branches declare
shape against the rest, else the rest's `Scalar` keeping both.
An `allOf` is no rival of an `enum` or a `const` beside it, which is one of its conjuncts
([`allof-refinement`](#allof-refinement)): the value set is chosen before a composition there,
each conjunct it passes over kept as that rule keeps it, a set its own keywords leave no value for
the keyword the dispatch picks of it, each reported apart: the keyword passed over with an info, as
below, and each conjunct the set passes over as that rule reports it. So the
dispatch passes over the `allOf` only where no value set is chosen, keeping it whole where
it writes an inline entry, and else each `$ref` entry under `openapi:$ref`, or `openapi:$ref/<i>`
where several are kept, as the `$ref` beside it is kept. A keyword the *picked* lowering never reads — `type: string` beside an `allOf` composing
an object,
`format` beside a `const` — is kept unread by [`shape-applicator`](#shape-applicator), which
asks the node that was built: `type: object` beside an `allOf` is one the composed `Model` already
asserts, and keeps nothing, and a `type` beside an `allOf` that refines is
[`allof-refinement`](#allof-refinement)'s.

- Cases: `codeclared-keywords`, `codeclared-schema-content`, `allof-value-set-beside-entry`
- Codes: `openapi/degraded-construct`
- Tests: `schema.TestCoDeclaredFamily_EveryPassedOverKeywordIsKept`,
  `schema.TestAllOf_AnEnumAConstElsewherePassesOverIsKeptAsFlat`,
  `schema.TestCoDeclaredFamily_UnpreservableIsNotAnnounced`,
  `schema.TestUnionCombinators_AKeptBranchSetDropsAnExtensionNoJSONHolds`,
  `e2e.TestChoice_BothKeywordsChooseTheOneOfWhicheverIsWrittenFirst`,
  `e2e.TestChoice_TwoUnionsBesideARestDistributeTheOneOf`,
  `e2e.TestChoice_BothKeywordsOnOneEntryDistributeTheOneOf`,
  `e2e.TestChoice_TwoUnionsOverARestLowerAlikeWhereverWritten`,
  `e2e.TestChoice_TwoUnionsNoInstanceSatisfiesLowerAlikeWhereverWritten`,
  `e2e.TestChoice_TwoUnionsAloneLowerAsOneSchemaWritingBoth`,
  `e2e.TestChoice_AUnionPassedOverThatSaysNothingIsKeptEverywhere`,
  `e2e.TestChoice_APrincipalUnionBesideAPairAndARestCollapsesAsBesideTheAllOf`,
  `e2e.TestChoice_TwoUnionEntriesChooseByCompetingKeywords`,
  `e2e.TestChoice_AnEntryWritingBothChoosesAgainstThePosition`,
  `e2e.TestChoice_AUnionPairLowersAlikeInEverySpelling`,
  `schema.TestUnion_TwoUnionsSharingNoMemberWarnOnceWhereverWritten`,
  `schema.TestUnion_APairAdmitsNullOnlyWhereBothUnionsMay`,
  `schema.TestUnion_TwoUnionsSharingNoMemberBesideAScalarLowerAsTheBody`,
  `schema.TestUnion_AnAnyOfAloneDeclaringShapeIsChosen`,
  `schema.TestUnion_TwoUnionEntriesBesideABodyChooseByCompetingKeywords`,
  `e2e.TestRefConjunction_APassedOverRefIsKeptUnderItsKeyInEverySpelling`

### `discriminator`

A `discriminator` on a schema that lowers to a `Model` or a `Union` lowers to its `Discriminator`,
and so does one written with a union on an entry of a schema's `allOf`, written on that entry or
beside the `allOf`, which the `Union` the union lowers to holds
([`union-beside-structure`](#union-beside-structure)).
On a `Model` whose own properties include the one `propertyName` names, the tag is that property's
`PropertyID`, in `Discriminator.Property`; otherwise, and on every `Union`, it is the name as
written, in `Discriminator.PropertyName`. A `propertyName` that is the empty string, a legal member
name, has no spelling there, since an empty `PropertyName` means none, so where no own property of a
model carries it the node holds no `Discriminator`, and the whole object is kept unread, verbatim,
with a report saying why ([`shape-applicator`](#shape-applicator)): a union so written is untagged,
and [`discriminator-inference`](#discriminator-inference) reads nothing for it. Each `mapping` entry
lowers to its key and the type its value routes to, and 3.2's `defaultMapping` to
`Discriminator.Default`. `IsInferred` is not set: the document declares the discriminator. OpenAPI
reads a tag per value, as the name of a component schema unless a `mapping` entry keys that value,
its implicit mapping: 3.0.4, 3.1.1 and 3.2.0 say so ("_unless_ a `mapping` is present for that
value"), and 3.0.3 and 3.1.0, which those patch releases clarify, fail a value only where it matches
no "implicit or explicit mapping". Their example maps the value `dog` to `Dog` "rather than the
default (implicit) value of `Dog`", which the patch releases correct to "of
`#/components/schemas/dog`", the reading `dog` itself takes with no entry. So the name of the component a variant's `$ref` branch names routes to the variant whether or not an
entry routes it too, a component of the entry document, as OpenAPI resolves an implicit connection;
a branch naming another document's component, or an inline one, has no name to be routed by. A
`Discriminator` holds every route the source gives: `Mapping` each one a consumer writing an instance
picks the tag from, and `DecodeOnlyRoutes` each one a decoder reads and an encoder never writes
([models](../ir/models.md#discriminator)), so no tag is spelled in both. A decoder routes by
`Mapping`, then `DecodeOnlyRoutes`, then recognition, then `Default`. An encoder picks the tag from
the `Mapping` of the discriminator it writes for. The IR routes by a variant
type's name only where a union's `Mapping` is nil, so a union's `Mapping` holds the name route to
each variant no entry routes, the name keying its variant, wherever a nil one would not say it: where
the `mapping` holds an entry, where a variant's type is not the component its branch names, as an
alias for a keyword beside the `$ref` is not, nor a variant composed over its branch
([`union-beside-structure`](#union-beside-structure)), or where a variant has no name of the entry
document to be routed by. A name two branches name, or one an entry spells already, keys nothing
more, and an inline variant has none. The name of a variant an entry routes under another key is a
decode-only route, since the name written into `Mapping` would give the variant a second tag to write
and nothing to say which, and so is each name
[`discriminator-inference`](#discriminator-inference) replaces. A variant the `defaultMapping` names
and no entry routes is still routed by its name. With no `mapping`, and each variant whose branch
names a component of the entry document that component itself, the `Mapping` is nil and a union
routes each variant by the name of its type, unless
[`discriminator-inference`](#discriminator-inference) reads it off the tags the variants pin.

A model's `Mapping` and `DecodeOnlyRoutes` together hold its whole route table, read once every node is interned by one settlement
of the run's model discriminators against one index of the document's facts (`irfacts.Index`,
`compilerkit.Fixup`): each entry that routes to the model itself, which the compiler never makes
`Abstract`, or to a subtype of it (`ir.Supertypes`, which counts no mixin), then the model's own
component name, then each subtype it routes by name — every component of the entry document composing
it at any depth, or, beside a union, each one a branch names ([`discriminator-value`](#discriminator-value)).
A subtype no entry routes takes the strings it pins for the tag, as
[`discriminator-inference`](#discriminator-inference) reads them, each one no other routed type pins
and no entry spells: a routed type that admits a string without pinning it, as a plain `string` tag
does, leaves it to the subtype pinning it. Its name is then decode-only, unless it is one of those
strings; a subtype pinning none is routed by its name, decode-only where its tag refuses it; and a
subtype an entry routes has its name decode-only. A name an entry keys is never another type's
route, so a subtype whose name an entry keys elsewhere and whose pins another type takes has no
route, which `pass/discriminator-unmapped-variant` notes once, at the nearest model above it holding
a discriminator, naming the subtype, and as routing only through its subtypes where that
discriminator routes one below it, as `pass/discriminator-missing-variant` reports at the node
holding the discriminator. Its `DiscriminatorValue` holds the tag the rule
[`discriminator-value`](#discriminator-value) reads. `DiscriminatorValue` routes nothing. It names
the key that a discriminator on one of the subtype's ancestors routes it by, so it is what an
encoder writes only through that discriminator: a consumer reads a discriminator's routes from its
`Mapping` and `DecodeOnlyRoutes` alone. Every route to a type
that is neither the model nor a subtype of it is set aside, the others staying typed: the entries
kept verbatim in one object, `Unmodeled["openapi:discriminator/mapping"]`, spelled as the source's
`mapping` writes them, the `defaultMapping` in `Unmodeled["openapi:discriminator/defaultMapping"]`,
both `unimplemented` and each naming in its `Targets` the type it lowered to, and a route by the name a
union's branch names left unwritten; each draws one info `openapi/unmodeled-construct`, at the entry's
value, the `defaultMapping` or the branch. A discriminator left with no typed route is kept whole
instead, as [`union-beside-structure`](#union-beside-structure) keeps one. A discriminator an inline
entry of the `allOf` writes, where no union is written with the conjunction, lowers as one written
beside the `allOf`, whether or not the conjunction declares its `propertyName`, and is the model's,
which keeps its extensions and the keys OpenAPI defines for no Discriminator Object under the keys
and reasons one written beside the `allOf` keeps them, each at the pointer it is written at.
A subtype the mapping names under several keys — an alias tag — takes the smallest in byte order as
its `DiscriminatorValue` ([`discriminator-value`](#discriminator-value)), since the field holds one
and a mapping's key order is not a property of the document, with every key kept in the base's
`Mapping` and the choice reported as an info `openapi/degraded-construct` at the subtype. A
discriminator beside a node that routes by none is kept verbatim by
[`shape-applicator`](#shape-applicator), and one beside a union written with structure, or on an
`allOf` entry writing a union, is [`union-beside-structure`](#union-beside-structure)'s.

A `mapping` value, and a `defaultMapping`, is read as OpenAPI 3.0.4, 3.1.1 and 3.2.0 read it: "The
`mapping` entry maps a specific property value to either a different schema component name, or to a
schema identified by a URI", and the behaviour of a value "that is both a valid schema name and a
valid relative URI reference is implementation-defined, but it is RECOMMENDED that it be treated as a
schema name". So a value that is the key of a schema component the entry document declares names
that component, whatever its characters and in whichever document the discriminator is written, as
OpenAPI recommends resolving a component's name "from the entry document, rather than the current
document". Any other value is a URI reference written at the discriminator, with a fragment or
without (`https://example.com/cat`, `./cat.yaml`, `cat.yaml`, `other.yaml#/Cat`,
`#/components/schemas/Cat`), read as a `$ref` written there is ([`references`](#references)). A value
that is neither is reported as an `openapi/unresolved-ref` error at its entry, which the `Mapping`
leaves out, and one holding no `#` says both readings failed. Reading every value as a reference
first would read a file named `Dog` beside each document writing `dog: Dog`, and reading a value
shaped like a component's name only as a name would refuse `cat.yaml`, which 3.0.3 and 3.1.0, whose
text asks for no `./` prefix on a relative reference, let a document write.

From the position a value names, its chain follows each `$ref` in turn, a component's as much as any
other position's, to the first position writing none, however long a chain the compiler resolves to
an end; one it resolves no end for, running into a loop or failing at a `$ref`, is read at most 64
`$ref`s, stopping where the bound reached. A position writing a `$ref` lowers to an alias over what
the `$ref` names, whatever is written beside it, and an alias is no subtype and no variant, so a
route means such a
position only where a union's variant is that alias. On a `Model` a value routes to the type
declared where its chain ends, and a subtype's tag is read off the same chains
([`discriminator-value`](#discriminator-value)). A union's `Mapping` names variants, which is what
`pass/discriminator-missing-variant` holds it to and what an emitter routes by, so on a `Union` the
first position of the chain a branch meets decides: the variant whose branch is that position or
whose type it is, and otherwise the variant whose branch's own chain of `$ref`s passes it, the first
in branch order where several do. Several branches each aliasing one type for a keyword beside its
`$ref` are told apart by nothing the value says, and the route must name a variant, so it names the
first, reported as an info `openapi/degraded-construct` at the entry naming the branches; neither
the mapping's key order nor any lowering order decides. A chain no branch meets routes to the type
it ends on, as on a model, which `pass/discriminator-missing-variant` reports as no variant, the
compiler reporting nothing. A chain a branch no instance of the union's rest satisfies meets first
routes nowhere, its entry kept verbatim on the `Union`
([`union-beside-structure`](#union-beside-structure)). Where a position on a chain writes a `$ref` landing on no schema, or on
a loop, the value names no type: its entry is left out, unreported, since the failing `$ref` is
reported where it is written, and the last position the chain reached is lowered all the same. A
union's value naming the failing branch itself still routes to that branch's variant, as the branch
meets the chain before it breaks.

A discriminator kept verbatim has its values read in the same way wherever it is kept, as a value is
a reference wherever its discriminator ends up: one a node or carrier keeps whole for having no home
for it, and one within what a step keeps verbatim, at any position the binder reads as a schema
([`references`](#references)) — a keyword kept beside a node with no home for it, a validation-only
keyword ([`validation-only`](#validation-only)), an `allOf` entry, a union's branches kept beside a
rest ([`union-beside-structure`](#union-beside-structure)), an OpenAPI object an operation keeps
whole, such as an Encoding Object a 3.2 one nests, whose schemas no model holds and whose
discriminator is read off the YAML as the binder reads it, or a component no reference reaches
([`unreferenced-components`](#unreferenced-components)). A position a value's chain ends on is
lowered and recorded on the kept Unmodeled entry's `UnmodeledEntry.Targets`, as a kept `$ref`'s
landing is ([`validation-only`](#validation-only)), but in such a component, whose `$ref`s are
followed nowhere either. A value naming no schema is reported once at its entry, as an
`openapi/unresolved-ref` error, however many readers read it: the node holding the discriminator and
the step keeping it verbatim word it alike. A value under a keyword the schema's dialect does not
define, such as `dependencies` outside JSON Schema draft 4, 6 and 7, is no reference, as no schema
is written there. The extension and undefined keys a discriminator kept whole writes take no
Unmodeled entry of their own beside it on the node keeping it, which holds them inside the kept one,
but for an extension the promotion policy reads ([`extension-promotion`](#extension-promotion)).

- Cases: `oneof-discriminated`, `discriminator-inheritance`, `discriminator-default-mapping`,
  `discriminator-alias-mapping`, `nullable-union-discriminator`, `discriminator-aliased-branch`,
  `discriminator-decode-only`
- Codes: `openapi/degraded-construct`, `openapi/unresolved-ref`, `openapi/unmodeled-construct`
- Tests: `schema.TestHomelessDiscriminator_IsKeptBesideEveryOtherNode`,
  `schema.TestAllOf_AnEntrysDiscriminatorKeepsWhatItsFlatTwinKeeps`,
  `schema.TestUnplacedDiscriminator_IsKeptAtEveryUnionSite`,
  `schema.TestKeptDiscriminator_ResolvesItsValuesAtEverySite`,
  `schema.TestKeptDiscriminator_ResolvesItsValuesWhereverItIsKept`,
  `schema.TestKeptDiscriminator_ReadsNoValueUnderAKeywordTheDialectLacks`,
  `schema.TestKeptDiscriminator_ResolvesItsValuesAtEveryOtherKeeper`,
  `schema.TestKeptDiscriminator_AValueALoweringReadsTooIsReportedOnce`,
  `schema.TestKeptDiscriminator_RoutesAValueWhereNoModelHoldsTheSchema`,
  `schema.TestKeptDiscriminator_RoutesAValueOfANodeBuiltOnceLoweringReturned`,
  `schema.TestKeptDiscriminator_AValueWhoseChainBreaksRoutesNowhere`,
  `schema.TestKeepDiscriminatorWhole_KeepsNothingOfASchemaWritingNone`,
  `schema.TestKeptDiscriminator_ACollapsedUnionKeepsItsExtensionOnce`,
  `schema.TestPlacementKept_ADiscriminatorKeptPlainHoldsItsKeysOnce`,
  `reftable.TestDiscriminators_WithinFindsEachWrittenAtOrBeneath`,
  `reftable.TestDiscriminators_KeepsEachDocumentApart`,
  `reftable.TestDiscriminators_AreInPointerOrderAtEveryBinding`,
  `schemaast.TestWrittenDiscriminator_ReadsWhatTheBindingReads`,
  `promotion.TestDropContainedWithin_DropsOnlyWhatLiesBeneath`,
  `openapi.TestWithoutRereported`,
  `schema.TestDiscriminator_AnEmptyPropertyNameIsKeptVerbatim`,
  `schema.TestDiscriminator_AnEmptyPropertyNameBesideAnUntaggedUnionIsKeptForItsNode`,
  `e2e.TestMappingTargets_ADiscriminatorAReferenceReachesIsBoundWhereItSits`,
  `reftable.TestBind_ReadsAMappingValueNamingNoComponentAsAReference`,
  `load.TestBindSchemas_ReadsTheComponentNamesTheModelReads`,
  `schema.TestDiscriminatorMapping_ReadsAValueNamingNoComponentAsAReference`,
  `schema.TestDiscriminatorMapping_ReadsAComponentsNameFirst`,
  `schema.TestDiscriminatorMapping_ReportsAValueNamingNothingOnce`,
  `schema.TestMappingWhy_SaysBothReadingsOfAValueWithNoHash`,
  `schema.TestDiscriminatorMapping_ReadsThroughAComponentThatIsARef`,
  `schema.TestDiscriminatorMapping_ChainOfPositionsDeeperThanCap`,
  `schema.TestDiscriminatorMapping_RoutesToTheVariantAliasingItsTarget`,
  `schema.TestDiscriminatorDefault_RoutesToTheVariantAliasingItsTarget`,
  `schema.TestDiscriminatorMapping_RoutesToTheNearestVariant`,
  `schema.TestDiscriminatorMapping_ATypeSeveralVariantsAliasRoutesToTheFirst`,
  `schema.TestDiscriminatorMapping_LeavesAValueNamingNoVariantToValidate`,
  `schema.TestDiscriminatorMapping_ABrokenChainDrawsOnlyItsRefsError`,
  `schema.TestDiscriminatorMapping_WritesTheRoutesItImplies`,
  `schema.TestMappingTagsFor_ReadsTheMappingOnce`,
  `schema.TestDiscriminatorRoutes_AHierarchyMapsEveryRouteItGives`,
  `schema.TestDiscriminatorRoutes_EachOfTwoDiscriminatorsMapsItsRoutes`,
  `schema.TestDiscriminatorRoutes_AUnionRoutesEveryRouteTheSourceGives`,
  `schema.TestDiscriminatorRoutes_ANameTheTagRefusesIsNoMappingKey`,
  `schema.TestDiscriminatorRoutes_ARouteToItsOwnModelKeepsTheDiscriminator`,
  `schema.TestDiscriminatorRoutes_AnEntryRoutingToNoSubtypeIsKeptOnItsModel`,
  `schema.TestDiscriminatorRoutes_KeptEntriesShareOneObject`,
  `schema.TestDiscriminatorRoutes_AnEntryDiscriminatorLowersAsOneBesideTheAllOf`,
  `schema.TestDiscriminatorRoutes_AnEntryDiscriminatorNamingNoMemberLowersAsItsTwin`,
  `schema.TestDiscriminatorRoutes_AVariantOfAnotherDocumentIsRoutedAlikeUnderEither`,
  `schema.TestDiscriminatorRoutes_TheChecksReachACompiledDocument`,
  `schema.TestDiscriminatorSettlement_BuildsOneIndexARun`,
  `schema.TestModelRouteSettlement_ReportsWhatItCannotSettle`,
  `schema.TestModelRouteSettlement_LeavesASettledMapAlone`
- Status: partly built: a route to a schema composing the model only as a mixin, beside another
  discriminated parent its `Base`, is kept verbatim and reaches no type (#2335).

### `discriminator-value`

A subtype's wire tag lowers to `Model.DiscriminatorValue`, left empty on the base itself. It is read
off the discriminators of the subtype's `allOf` ancestors — the `$ref` entries' targets, and the
target of a component of the entry document writing a `$ref` and nothing beside it, which lowers to a
`Model` with that `Base` and so is a subtype like any other, then theirs, level by level at any depth,
nearest first, each kept at the least distance it is reached at, a schema that declares none passed
through and no schema its own ancestor, the hierarchy of the subtype's `Base` before any other, so
two discriminated parents mapping it tag it as its `Base`'s does whichever is written first
([`allof-classification`](#allof-classification)) — as the key an ancestor's `mapping` spells for the subtype,
the mapping naming it by reference or by schema name, read through each `$ref`, a component's among
them, as [`discriminator`](#discriminator) reads it, an inline subtype by its position's
reference, and where several keys name it [`discriminator`](#discriminator) chooses one. A key of
`""` is a tag, not an absence. Once no ancestor's mapping names it, the tag is the subtype's schema
name as declared (`Cat/Dog`, not its pointer token) if it is a component schema that an ancestor's
discriminator routes by name, OpenAPI's implicit mapping, unless
[`discriminator-inference`](#discriminator-inference) reads that the subtype rules that name out.
OpenAPI's conditions for a discriminator say which schemas it routes by name: one written beside no
`oneOf` or `anyOf`, a parent schema, routes every schema building on it through `allOf`, and one
beside either routes the schemas that union lists, where "all possible schemas MUST be listed
explicitly": each schema a `$ref` branch, of the `oneOf` where both are written, ends on, as the
ancestors are read. The ancestors are read once a run for every schema, over the composition edges
condensed where they loop: a schema with two parents takes both answers, each ancestor at its least
distance, and the members of a loop share what lies outside it, each adding the loop's other
discriminated members at their distances from it, never itself. A schema composing a discriminated union that does
not list it is a narrowing of that union, every instance of it an instance of one variant and
carrying that variant's tag, so no tag routes to it and it carries none, and it composes the union
as written ([models](../ir/models.md#a-union-a-composition-names)). Reading what such a schema
admits for the tag instead, as
[`discriminator-inference`](#discriminator-inference) reads a subtype's, would not do: where the
union's variants pin nothing it admits its name, which still routes to no variant. At
`cloudflare/api-schemas` @`e411be7e` three schemas compose such a union, every branch of which holds
the tag to values other than the composing schema's name. A subtype that is no component schema —
inline as a property or a union branch, or under an extension — has no name to answer to, so only a
mapping entry tags it, and a chain with no discriminated ancestor carries no tag however deep. A
subtype a discriminator routes to is never distributed across a union written beside its `allOf` or
on one of its entries, since a union would be no subtype: it composes the union as a mixin
([`union-beside-structure`](#union-beside-structure)), so no variant of a distributed union carries
a tag. A discriminator written with a union on an entry of its schema's `allOf`, written on that
entry or beside the `allOf`, routes by name the schemas that union lists, as one beside it does.

- Cases: `discriminator-transitive`, `discriminator-inline-subtype`, `oneof-discriminated`
- Tests: `schema.TestAllOf_TwoDiscriminatedBasesChooseAndTagAlikeInEitherOrder`,
  `schema.TestAllOf_DiscriminatorSubtypeValue`,
  `schema.TestAllOf_DiscriminatorValueFromNearestAncestor`,
  `schema.TestAllOf_InlineSubtypeHasNoImplicitDiscriminatorValue`,
  `schema.TestAllOf_ExtensionSubtypeIsTaggedOnlyByAMapping`,
  `schema.TestDiscriminatorValue_TheImplicitMappingRoutesWhatAUnionLists`,
  `schema.TestRoutesByName_ReadsAUnionsListOnce`,
  `schema.TestDiscriminatorValue_AUnionListsTheSchemaItsBranchEndsOn`,
  `schema.TestAllOf_DiscriminatorValueTagsAChainOfAnyDepth`,
  `schema.TestDiscriminatorValue_ClimbsAHierarchyLinearly`,
  `schema.TestDiscriminatorRoutes_EveryLevelOfADeepHierarchyIsRouted`

### `discriminator-inference`

The discriminator-inference policy reads a union's tags off what its variants pin, and a subtype's
off what it admits: the Go option `Options.DiscriminatorInference`, whose zero value is on and whose
`Disabled` reads only what the document declares, and the text option `discriminator-inference`,
which `false` turns off (invariant 6). What an instance admits is read off the IR, each type read
through alias scalars. A value of a type admits a string `Literal`'s one string, the members of a
closed `Enum` every one of which is a string, or what a value of a closed union does: the strings
any of its variants admits, a `oneOf`'s as an `anyOf`'s. A value two variants of a `oneOf` admit
matches neither, but what is read of a variant can admit more than it holds, as a constraint kept
beside an `Enum` rules some of its members out, so a string read off two variants may still match
one alone. A union on a cycle of such unions, or reaching one, admits any value, and any other type,
a number among them, any string, since a discriminator's tag is the wire string, which a number's
text spells too. A value admits null where its reference or an alias it is read through does, or one
of a union's variants does, and null is no tag. A member admits what every declaration its
flattening reads of it admits (`ir.FlattenedProperties`), the one it takes and those it overrides,
as an instance satisfies them all, and null only where each does. An object admits at a property
what its member of that name admits, any value where it declares none, intersected with what each
closed union it composes admits there: what any of the union's variants admits as an object in turn,
a variant that is no model or union admitting any value. A cycle of objects and the unions they
compose, as a union listing subtypes that compose it, is read alike from wherever the reading enters
it, each member admitting what it does given what the others admit, from any value down until none
changes: so a subtype pinning its tag admits its pin, and the union what its subtypes admit. A cycle
is swept at most 64 times, each sweep reading every member off the one before; one still changing
then is read as the last sweep left it, which admits no less than its instances hold, so nothing is
reported.

So the rest beside a union that redeclares the tag as a string, which its composed variants take,
leaves each branch's pin in force ([`union-beside-structure`](#union-beside-structure)), and a tag
written as a `oneOf` of `const`s reads as one written as an `enum`, the set
[`string-const-union`](#string-const-union) later normalizes it to. A variant pins a property where
it admits one or more strings and nothing else. The reading is a fixup (`compilerkit.Fixup`):
it waits for every node to be interned, since a variant lowered after its union has no node while
the union lowers, and for every redeclared field to fold
([`allof-redeclared-property`](#allof-redeclared-property)). No settlement after it changes what it
finds, whichever settles first, and each type is read once a run, however many unions and subtypes
ask. Two unions and a subtype meet it:

1. A `discriminator` declaring no `mapping` routes each variant by the name of the component its
   `$ref` branch names, OpenAPI's implicit mapping, which reaches no inline variant, names a tag a
   variant pinning other strings rejects, and routes no other string a variant admits. Where every
   variant pins the `propertyName` to strings no other variant admits, and some variant admits other
   than its name alone, the `Mapping` maps each string to the variant admitting it, the union's
   `Provenance.Inferred` names `discriminator-inference`, and an info
   `openapi/inferred-discriminator` at the discriminator names the first variants it reads
   otherwise, with the first strings each admits. `Discriminator.IsInferred` stays false: the tag
   property is declared. Variants sharing a string leave the routes to the document, since a
   `Mapping` routes a tag to one variant. Each name the reading replaces stays a route, in
   `DecodeOnlyRoutes`, unless it is one of the strings mapped to its variant, as OpenAPI still
   routes a payload carrying it ([`discriminator`](#discriminator)). A `mapping` naming some
   variants is read the same way for the variants it leaves out: where each pins
   strings no other variant admits and no entry spells, and the implicit mapping routes one by
   other than all it admits, their implied routes are replaced by the strings they pin, marked and
   reported alike, each name replaced decode-only unless it is one of those strings or an entry
   keys it.
2. A closed union of two or more variants declaring no discriminator, no variant admitting null,
   gets one where every variant requires a property and pins it to strings no other variant admits:
   the first such property in the first variant's layout order is its `PropertyName`, each string
   maps to the variant admitting it, and the union is `WireTagged`, `Discriminator.IsInferred` set
   and `Provenance.Inferred` naming `discriminator-inference`. Each variant requiring a value no
   other admits, a payload names its variant as validation finds it, departing from nothing the
   document says, so nothing is reported. An open union may meet a variant carrying any tag
   ([unions](../ir/unions.md#open-unions)), and is left alone.
3. A subtype a discriminator routes by its name ([`discriminator-value`](#discriminator-value))
   carries that name, which validation rejects where the subtype admits only other strings for the
   `propertyName`, read as an object, null being no tag. Where that rules the name out, the subtype
   carries the one string it admits, or, admitting several or none, no tag, since none routes to it;
   its `Provenance.Inferred` names `discriminator-inference`, and an info
   `openapi/inferred-discriminator` at it names what it admits. Each subtype is read alone, so two
   admitting one string both carry it, as their instances do
   ([models](../ir/models.md#discriminator)). The base's `Mapping` maps each string a subtype it
   routes by name pins, where no other routed type pins it and no entry spells it; one that only
   admits it, as a plain `string` tag does, leaves it to the subtype pinning it, as an entry or
   another name routes that type. The base then names the policy in its `Provenance.Inferred`
   ([`discriminator`](#discriminator)).

- Cases: `discriminator-inferred`
- Codes: `openapi/inferred-discriminator`
- Tests: `schema.TestDiscriminatorInference_MapsAnUnmappedDiscriminator`,
  `schema.TestDiscriminatorInference_LeavesADeclaredMapping`,
  `schema.TestDiscriminatorInference_NamesAFewDisagreements`,
  `schema.TestDiscriminatorInference_InfersAnUndeclaredDiscriminator`,
  `schema.TestDiscriminatorInference_LeavesALoneOrNullableVariant`,
  `schema.TestDiscriminatorInference_DisabledReadsNothing`,
  `schema.TestDiscriminatorInference_ReadsADistributedUnion`,
  `schema.TestUnionTags_ReadsOnlyWhatItWasDeferredFor`,
  `schema.TestTagSetMemo_ValueReadsAClosedSetOfStrings`,
  `schema.TestTagSetMemo_AUnionOnACycleAdmitsAnything`,
  `schema.TestTagSetMemo_MemberIntersectsEveryDeclaration`,
  `schema.TestTagSetMemo_ObjectIntersectsWhatAComposedUnionAdmits`,
  `schema.TestTagSetMemo_ACycleOfCompositionReadsAlikeFromAnyEntry`,
  `schema.TestTagSetMemo_SweepsACycleAtMostTheBound`,
  `schema.TestTagSetMemo_SweepsACycleUntilItsNullsSettle`,
  `schema.TestTagSetMemo_ReadsASharedTypeOnce`, `schema.TestThroughAliases_ReadsAChainToItsEnd`,
  `schema.TestTagSetMemo_ReadAModelAsTheMapItSwapsFor`,
  `schema.TestModelFields_ReportsAFoldFollowingAStoredReading`,
  `schema.TestDiscriminatorInference_ReadsTheTagASubtypeAdmits`,
  `schema.TestDiscriminatorInference_ReadsAUnionItsSubtypesCompose`,
  `schema.TestSubtypeTagReading_ReportsWhatItCannotSettle`,
  `schema.TestDiscriminatorInference_CombinesTheMarksANodeCarries`,
  `schema.TestDiscriminatorRoutes_ADeclaredMappingInfersWhatItLeavesOut`

### `string-const-union`

A `oneOf` or `anyOf` whose every branch is a string `const`, a string `enum` or such a union is a
closed set of strings in another spelling. The compiler lowers it as any union ([`union`](#union)),
each branch to its `Literal` or `Enum` holding what the branch says of its values, and the engine's
`const-unions` pass, not the compiler, normalizes it to the closed `Enum` of those values at the
union's own ID, so an emitter meets one shape however the document wrote the set. A branch that is
such a union is read as the values it holds, in the same run, so no second run finds one. Each
member is identified and named as the same value in an `enum` is ([`enum-const`](#enum-const)), in
branch order, and holds what is said of its value: a branch of one value gives its member the
branch's docs, deprecation, availability, examples and kept constructs, and a branch of several
gives each of its values what that value's own member holds. A branch's `title` is its member's
`Docs.Summary` and no name of it: the member is named by its value, as an `enum`'s is, so the two
spellings of one set name its members alike, and a branch's type nothing else references, whose
hint the title is ([`naming`](#naming)), goes with the union.

The union stays where an `Enum` could not say all it does: a branch naming a component, a type of
its own that an `Enum` member is not; a branch holding several values that another node names too,
or a member of which another node names, a set of its own that the `Enum` would copy into each
union naming it, which a document can make grow with the square of its size; a branch holding
several values that it or its variant says anything of, which no one member could hold; a value two
branches hold, which a `oneOf` rejects and whose two branches may say two things of it; values typed
by two primitives; a nullable branch; a construct a branch keeps verbatim for any reason but being a
vendor extension, such as a constraint its `Literal` has no home for, which narrows the branch and
would not narrow a member; a branch whose `Provenance.Inferred` names a heuristic, whose mark no
member could carry; one fact two places say of one value; a bound written beside the union that
binds no string, which no `Enum` of strings holds; and a union holding bounds that another union
names, which reads no member of it in place. A length or a `pattern` a `Union` holds in its
`Constraints` ([`constraints`](#constraints)) moves onto the `Enum` with its values, in the `Enum`'s
own `Constraints` ([enums](../ir/enums.md#bounds)). A union written beside the rest saying anything,
a `type` or a bound, is one value-set conjunct with it, which the compiler itself lowers as the flat
`enum` of the members the rest admits ([`allof-refinement`](#allof-refinement)), so this rule reads
only a union written alone. A union of numbers, or of values of several kinds, is outside this rule
and stays a union.

- Cases: `string-const-union`
- Tests: `e2e.TestStringConstUnion_NormalizesToItsEnumSpelling`,
  `e2e.TestStringConstUnion_ABoundBesideTheSetFoldsIntoTheEnum`

### `enum-const`

An `enum` lowers to a closed `Enum` at any member count, one member included, each entry a member
holding its value ([`values`](#values)) in source order ([enums](../ir/enums.md)). A `null` entry is
no member and no variant: whether the position admits null is its reference's
([`nullable`](#nullable)), as for a `oneOf` holding a `type: "null"` branch, so the fact is stated
once, and an `enum` listing `null` alone lowers to an `Enum` with no member, which a nullable
reference makes a position admitting null and nothing else. A keyword beside the `enum` that
excludes null, as `type: string` does, leaves a `null` entry admitting no instance, since JSON
Schema conjoins the two, so it is dropped and reported as an `openapi/unsatisfiable-schema` warning at
it. Its `ValueType` is the primitive one declared `type` and its `format` select, as a scalar's are
read ([`string-formats`](#string-formats), [`numeric-formats`](#numeric-formats)), else the
primitive of the `type` alone, where every member is a value of that primitive, else the primitive
of the members. A `format` that reaches no `ValueType`, whether the table lacks the pairing, as it
lacks each whose members are a text the value travels as, `byte` and `http-date` among them, or a
member does not fit it, as none is a value of `binary`'s `bytes`, is kept verbatim under
`openapi:format` (`degraded_lowering`), with an info `openapi/degraded-construct` at the schema, but
for `password`, which is a redaction ([`password`](#password)). A member that no declared `type`
admits, as `"a"` under `type: integer`, matches no instance either, and is
reported as an `openapi/unsatisfiable-schema` warning at it; a `!!binary` member is the string of its
text to the `type`, as the rest of the compiler reads a value's kind, and `bytes`, a format of
string, to the `ValueType`. Such a member is kept, the members lowering as written and the `type`
kept verbatim under `openapi:type` (`degraded_lowering`) with the info at the schema: the document
contradicts itself, as unquoted numbers under `type: string` do, and keeping either side alone would
guess which statement it means, where keeping both loses nothing. A `type` of `null` alone decides
over its `enum` instead ([`null-alone`](#null-alone)). A `type` beside an `Enum` with no member types
no value, and draws nothing. A bound of the members' kind beside the `enum`, written flat, on an
`allOf` entry or beside the `allOf`, or by a schema a `$ref` beside it reaches, the `$ref` kept
verbatim, is held in the `Enum`'s `Constraints` ([`constraints`](#constraints)), which keep every
member as written, one the bound refuses among them: `passes` names such a member
([enums](../ir/enums.md#bounds)), so `{$ref: T, enum: [a, abcd]}`, where `T` writes
`{type: string, maxLength: 3}`, holds and draws what `{type: string, maxLength: 3, enum: [a, abcd]}`
does. Where the bounds refuse every
member the `Enum` lists, as `ir.CheckConstraints` reads them, no instance satisfies the schema, which
is reported once, as for value sets sharing no member, by an `openapi/unsatisfiable-schema` warning
at the position, and `passes` names none of them: `{type: string, enum: [abcd, abcde], maxLength: 3}`.
Bounds admitting no value of the members' kind at all (`ir.ConstraintsUnsatisfiable`), as a
`minLength` past the `maxLength`, are the cause, which `pass/unsatisfiable-bounds` reports alone,
so the warning is not drawn ([constraints](../ir/constraints.md#constraints)). A `pattern` outside
the subset ir reads ([patterns](../ir/values.md#patterns)) refuses no member. An enumeration an
`Enum` cannot hold — a list or object
member, or members of different kinds — lowers to a `Union` of `Literal`s over its entries but
`null` instead, reported as an info `openapi/degraded-construct` at the schema, and a member whose
value cannot convert makes the enumeration such a union, its own variant the top type, reported as
an `openapi/degraded-construct` warning at the member. A `type` every member is a value of restates
the union and is kept and reported nowhere, written flat, beside an `allOf` or on its entry:
`{type: array, enum: [[1, 2], [3]]}` lowers as `{enum: [[1, 2], [3]]}`; one a member is no value
of, `type: integer` beside `enum: [1, two]`, is kept verbatim with the info at the schema. That union
is exclusive unless an instance can match two variants: an entry it holds repeats, or one lowered to
the top type. `enum: []` lowers
to a closed `Enum` with no members, a position accepting no value, reported as an
`openapi/empty-enum` warning. An entry repeating an earlier entry's value, compared as JSON Schema
compares instances, is kept, each occurrence a member of its own ([enums](../ir/enums.md)), and
reported as an `openapi/duplicate-enum-value` warning at the repeat; a repeated `null` is reported
there as what holds it, the reference, which admits null once, and where a keyword excludes null,
only the drop is. An `enum` past
`Limits.MaxEnumMembers` lowers to the top type, with an `openapi/budget-exceeded` error at the
schema. A `const` lowers to a `Literal` of its value, whose `ValueType` is read as an enum's is,
from the type and format the value fits, else the type, else the value's own kind
([containers](../ir/containers.md#literals)), so a `type` or `format` the value fits is held and
draws nothing, and one it does not fit is kept verbatim with the same info report. A `const` of a
value no declared `type` admits matches no instance, keeps its `Literal` and is reported as an
`openapi/unsatisfiable-schema` warning at the `const`. A `const` beside an `enum` sharing no member
with it, their members read as the choice reads them, admits no value, flat as on `allOf` entries
([`allof-refinement`](#allof-refinement)): of one value type the `type` admits, a primitive naming
it, the closed `Enum` of that type with no member; of lists, of objects or of differing value
types, which type no `Enum`, the bottom a `false` schema lowers to
([`whole-schema-fallbacks`](#whole-schema-fallbacks)), keeping, written flat, each keyword beside
them under its own key and, on an entry, the entry whole. An `enum: []` beside a `const`, another
`enum`, or a `$ref` to a schema stating a type or a set lies within it, so it is the one fact
wherever each is written: flat, on entries, beside the `allOf` or beside the `$ref`. The position
is the closed `Enum` with no member, typed by the other set's values or by the target's type, as a
`Literal` of a `const` is typed and `{type: string, enum: []}` is, and by the top type where no
primitive types them. It keeps an inline set verbatim under its conjunct's key
([`allof-inline-residue`](#allof-inline-residue)) and nothing of a `$ref`, whose target states its
own. Its one report is the `openapi/empty-enum` warning where the `enum: []` is written. This
holds where the conjuncts beside it share a value, write no union, and say nothing else but notes.
Each other pair keeps the `const` and the `enum`
verbatim (`degraded_lowering`) and is reported once, as an `openapi/unsatisfiable-schema` warning in
place of the info [`competing-keywords`](#competing-keywords) draws: at the schema writing them, but
where they make the position holding the entry the bottom, the bottom's own, naming the entry as
admitting no value. So
`{type: integer, const: 1, enum: [2]}` is the closed empty `Enum` of `integer`, as
`{allOf: [{type: integer}, {const: 1}, {enum: [2]}]}` is. Where the `type` excludes the one value
type they share, the `const` lowers as above. A `const: null` lowers as `enum: [null]` does,
to an `Enum` with no member, its null the reference's, so no `Literal` holds a null
([containers](../ir/containers.md#literals)), and where a keyword beside it excludes null it is
reported as that enum's entry is, at the `const`. Where only a conjunct beside it excludes null, as
a `$ref` to a schema admitting none does, a `const: null` or an `enum` of `null` alone draws no
finding of its own: the position's report of conjuncts sharing no value says so, as it does of a
value set of any other value; an `enum` some of whose members are left draws its finding at each
`null`. A `const` that cannot convert lowers to the top
type, with an `openapi/degraded-construct` warning at the schema. A value set an `allOf` refines is
typed by every conjunct ([`allof-refinement`](#allof-refinement)). A `$ref` into a member of such a
union names the member's `Literal`, the node the enumeration lowers at that position, whichever is
lowered first.

- Cases: `enum-string`, `enum-numeric`, `empty-enum`, `enum-member-identity`, `nullable-enum-31`,
  `enum-null-member`, `literal-const`
- Codes: `openapi/empty-enum`, `openapi/duplicate-enum-value`, `openapi/degraded-construct`,
  `openapi/unsatisfiable-schema`, `openapi/budget-exceeded`
- Tests: `e2e.TestNullAnswer_ARepeatedNullIsReportedAsWhatHoldsIt`,
  `schema.TestEnum_HeterogeneousBecomesUnionWithBadValue`,
  `schema.TestEnum_NonScalarAndMidListMismatch`, `schema.TestEnum_NullIsNeverAMember`,
  `schema.TestEnum_NullAgreesWithTheOneOfSpelling`,
  `schema.TestEnum_ValueTypeReadsTheFormatItsMembersFit`,
  `schema.TestEnum_AMemberNoTypeAdmitsIsReportedAndKept`,
  `schema.TestEnum_BoundsRefusingEveryMemberDrawOneReport`,
  `schema.TestRefBounds_AValueSetHoldsTheBoundsItsRefsReach`,
  `schema.TestLiteral_ValueTypeReadsTheTypeAndFormatItsValueFits`,
  `schema.TestConst_NullLowersAsAnEnumOfNullAlone`,
  `schema.TestEnum_ReportsWhyAFormatStayedVerbatim`,
  `schema.TestEnum_ATypeEveryListedMemberHasRestatesTheUnionOfLiterals`,
  `e2e.TestLiteralUnion_ATypeAMemberLacksIsKept`,
  `schema.TestScalar_AnEncodedFormatBesideAValueSetLowersAsByteDoes`,
  `schema.TestEnum_NarrowsARedeclaredPrimitiveInEitherOrder`,
  `schema.TestEmptyEnum_BesideASetIsTheClosedEmptyEnumOfItsValues`,
  `schema.TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType`,
  `schema.TestEmptyEnum_BesideARefIsTheClosedEmptyEnumOfItsTarget`,
  `schema.TestEmptyEnum_TheEntrySpellingLowersAsBesideTheAllOf`,
  `schema.TestEmptyEnum_BesideARefStatingNoKindKeepsTheRef`,
  `schema.TestEnumAsUnion_UnconvertibleMemberBecomesAny`,
  `schema.TestEnumAsUnion_ExclusiveWhereNoInstanceMatchesTwoEntries`,
  `schema.TestNullableInference_AnEnumsNullMemberFollowsTheReadingInForce`,
  `e2e.TestCompile_AReferenceLeavesItsTargetToItsOwnerInEitherOrder`
- Status: open: whether `enum: []` at OpenAPI 3.0 is refused per Draft 04 rather than lowered as a
  closed empty `Enum` (#2342).

## 6. Schemas: objects, arrays and scalars

### `additional-properties`

`additionalProperties: false` lowers to `Model.AdditionalPropertiesMode` closed, and `additionalProperties: true`
or a schema to `Model.AdditionalProperties`, whose `Value` types every key no property names. An
object whose one member fact is that catch-all lowers to a `Map` instead
([containers](../ir/containers.md)). `unevaluatedProperties: false` lowers to `AdditionalPropertiesMode` closed
after composition where no `additionalProperties` is written beside it and every evaluator it
reaches is one the IR types ([`validation-only`](#validation-only)), and an `unevaluatedProperties`
schema to the catch-all's `Value` where that holds and nothing its composition brings evaluates
members past the flattening's. An `additionalProperties` of
any value evaluates every property that `properties` and `patternProperties` leave (JSON Schema
2020-12 §10.3.2.3), which leaves `unevaluatedProperties` nothing to apply to (§11.3), so beside one
the object's openness is `additionalProperties`' alone, closed for `false` and a catch-all for
anything else, and the keyword that says nothing is kept verbatim with it
([`validation-only`](#validation-only));
`{type: object, additionalProperties: {…}, unevaluatedProperties: false}` is a `Map`.

A closure or a typed catch-all over a `Model` holding members its own schema object does not
declare, a `$ref` target's, an entry's or a branch's, still types the model, the closed subtype its
author means, but applies to those members too, so the keyword is also kept verbatim under
`openapi:additionalProperties` (`degraded_lowering`), with one info `openapi/degraded-construct` at
the keyword naming them; a `patternProperties` is kept so, with its info, only where a declared
member matches one of its patterns. Where another conjunct requires a member the closure refuses,
or the catch-all refuses a required member's type, the position admits no instance: one warning
`openapi/unsatisfiable-schema` at the keyword in place of the info. A union branch requiring such a
member is dead ([`union-beside-structure`](#union-beside-structure)). Of two closures, the
position's own types the model and an entry's is kept under its entry key, with an info. A model a
`$ref` entry brings, closed by its own closure, that declares no member another conjunct requires
leaves the position no instance, which one warning at the position says.
`minProperties` and `maxProperties` lower to the `Model`'s `Constraints`, which bound the property
set's cardinality as against `AdditionalPropertiesMode`'s openness, or to a `Map`'s, which bound its entry count,
and to the node alone: a property, a parameter or a header naming the node holds neither
([`constraints`](#constraints)). Each model states its own, and an instance satisfies the counts of
every model it composes, which a reader intersects ([the
flattening](../ir/models.md#the-flattening)); a cycle of models composing one another whose
intersected counts admit no object is `passes.Validate`'s to report, once
([constraints](../ir/constraints.md#constraints)). Written with no `type` beside a union whose
branches each declare an object, either is part of the rest the union distributes into
([`union-beside-structure`](#union-beside-structure)): each variant is a model over its branch
holding the closure or the catch-all, as beside `type: object`.

`true` writes a catch-all; an absent keyword does not. In JSON Schema, `additionalProperties: true`
is the empty schema, so it types the catch-all as the top type exactly as `{}` does: alone it is a
`Map` of the top type, and beside properties an `AdditionalProperties` of the top type. An absent
`additionalProperties` states nothing, so `{type: object}` stays a `Model` with no properties and
`AdditionalPropertiesMode` unspecified; the plan marks such an object free-form, and each target
types it as a map ([a free-form object](../emitters/plan/types.md#a-free-form-object)), which is no
fact the source declared. Beside `patternProperties` the catch-all's `Value` types a key no pattern
matches ([catch-alls](../ir/models.md#catch-alls)): absent, such a key is unconstrained, so it is
the top type, and the IR does not tell an absent `additionalProperties` from `true`; `false` admits
no such key, so the catch-all holds the patterns and no `Value` beside `AdditionalPropertiesMode`
closed. Beside a live `unevaluatedProperties: false`, with no `additionalProperties`, such a key is
admitted only where composition evaluates it, and the source writes no schema for it, so the
catch-all holds the patterns and no `Value` beside `AdditionalPropertiesMode` closed after
composition. That object stays a `Model`, since a `Map` has no field for a pattern-scoped value.

`additionalProperties` reads the `properties` and `patternProperties` of the schema object writing
it, and no other's (JSON Schema 2020-12 §10.3.2.3), so a composing `Model` takes its openness and
catch-all from one schema object of the `allOf`: the position's own where it writes
`additionalProperties` or `patternProperties` and no entry declares a property or a pattern, else
the one inline entry writing either where no other object declares one, which the merge then
consumes ([`allof-inline-residue`](#allof-inline-residue)). A `$ref` entry's target declares
nothing here, and what is written beside the `$ref` does. That is the reading the spelling is
written for, not JSON Schema's, as the closure applies to the target's members too: `{allOf:
[{$ref: User}], additionalProperties: false}` admits no object setting `id`, yet is a `Model` over
`User` closed over it, and nothing is reported. `{allOf: [{$ref: User}, {additionalProperties:
false}]}` is that `Model` too, and an entry closing its own `properties` closes the model holding
them. A closure beside the `allOf` reads the inline branches of a `oneOf` or `anyOf` written
beside it or on an entry, which distribute into variants
([`union-beside-structure`](#union-beside-structure)), as it reads a target: each variant takes the
closure, though by JSON Schema it applies to a member a branch declares and the position does not.
An entry's closure closes no such variant: where an inline branch of a union written beside the
`allOf` or on an entry declares a member, no entry closes the model, as beside another entry
declaring one, and the entry is kept whole.
A closure no object takes is kept: beside the `allOf` under
`openapi:additionalProperties` (`degraded_lowering`) with an info `openapi/degraded-construct` at the
position, and on an entry as that entry whole. It applies to the members another object declares
too, so the schema refuses every instance setting one of them that the closure does not admit, as
`{allOf: [{properties: {a: …}}], additionalProperties: false}` admits no object with an `a`, and it
cannot mean a model closed over them: typing it would close or type members it never read.
Two entries writing `additionalProperties` beside no closure are both kept, since the catch-all
would be what both admit. `patternProperties` beside the `allOf` types the catch-all whatever the
entries declare, as a pattern applies to every name it matches and reads no `properties`
(§10.3.2.2). An `unevaluatedProperties: false` beside the `allOf` says nothing beside an entry
closing the model with an `additionalProperties`, which evaluates every member, and is kept as
validation logic; beside one writing patterns alone it closes the model after composition.

- Cases: `maps`, `constraints`, `allof-position-constraints`, `allof-nested-inline`
- Codes: `openapi/unsatisfiable-schema`
- Tests: `schema.TestObject_CatchAllBesideAnotherFactStaysModel`,
  `schema.TestObject_MapAndNothingElseLowersToMap`,
  `schema.TestObject_AClosureSayingNothingLeavesAMap`,
  `schema.TestModel_UnevaluatedPropertiesClosedAfterComposition`,
  `schema.TestAllOf_ACatchAllLeavesAClosureAfterCompositionSayingNothing`,
  `unmodeled.TestClosesAfterComposition_OnlyWhereNoAdditionalPropertiesSitsBeside`,
  `e2e.TestKindInference_AClosureRefusingWhatEveryBranchRequiresAdmitsNothing`,
  `e2e.TestKindInference_ACatchAllBesideAUnionOfObjectsDistributes`,
  `schema.TestCatchAllSourceOf_NamesTheObjectWhoseClosureTypesTheModel`,
  `schema.TestKeepUnclosing_AClosureBesideAnEntrysMembersIsKeptOnce`,
  `e2e.TestEntryClosure_AClosureOfTheOnlyEntryDeclaringMembersIsTyped`,
  `e2e.TestEntryClosure_TheEntryAndTheBesideSpellingsAreOneModel`,
  `schema.TestCatchAllScope_WhatItRefusesOfComposedMembersIsSaid`,
  `e2e.TestEntryClosure_ABesideClosureReadingAnotherConjunctsMembersIsTypedAndKept`,
  `e2e.TestEntryClosure_AClosureBesideTheAllOfOfAnObjectWritingItIsTyped`,
  `e2e.TestEntryClosure_APatternBesideTheAllOfIsTypedWhateverItsEntriesDeclare`,
  `e2e.TestEntryClosure_TheClosureBesideTheAllOfIsTheModelsBeforeAnEntrys`,
  `e2e.TestEntryClosure_TwoEntriesWritingAClosureTypeNeither`,
  `e2e.TestEntryClosure_AClosureRefusingEveryBranchsMemberLeavesTheRest`,
  `e2e.TestEntryClosure_UnevaluatedPropertiesBesideTheClosingEntry`,
  `e2e.TestEntryClosure_ARefEntrysOwnMembersAreDeclaredBesideTheClosure`,
  `e2e.TestEntryClosure_AClosureBesideAUnionReadsTheAllOfAlike`,
  `e2e.TestEntryClosure_AUseRepeatedLeavesTheModelOfTheClosureAlone`,
  `e2e.TestEntryClosure_TheEntryOrderLeavesTheDocumentAlone`
- Status: partly built: what a target does with a model closed after composition is open, as no
  emitter rule reads it yet (#1868). A closure after composition beside an applicator kept verbatim
  that evaluates a member, an `if`, a `dependentSchemas` or an inline `allOf` entry kept whole for
  its `additionalProperties` among them, is kept with the other unevaluated keywords and closes no
  model ([`validation-only`](#validation-only)).

### `required-members`

Each name a `required` list writes lands on the object it is written for: as `Property.Required`
([properties](../ir/properties.md)) on the `Model`'s own property of that wire name, which is
never cleared once set, or else in `Model.RequiredProperties`
([models](../ir/models.md#required-members)), once, in the order the lists name it, an
`allOf`'s entries before the schema's own. A name in `RequiredProperties` is one a `Base` or `Mixin`
declares, which the object makes required (`allOf: [{$ref: User}, {required: [id]}]`), or one only
its catch-all governs, which JSON Schema requires whether or not a schema declares it. The rule is
one for every way an object lowers — a plain object, an `allOf`
([`allof-required`](#allof-required)), the object variant of a multi-typed schema, a distributed
union's variant — and reports nothing, since nothing is lost. An object writing a catch-all beside a
name its properties do not declare is a `Model`, not a `Map`, since a map requires no key, and
stays one when a discriminator moves off it. A `required` beside a `$ref` lands as it does beside an
`allOf` of the `$ref` ([`ref-use-site`](#ref-use-site)): `{$ref: User, required: [id]}` is a
`Model` over `User` whose `RequiredProperties` names `id`, at a property as at a component.

- Cases: `allof-required-only`, `required-members`
- Tests: `schema.TestModel_PlainRequiredUndeclaredPropertyLandsInRequiredProperties`,
  `schema.TestObject_ACatchAllBesideARequiredNameStaysAModel`,
  `schema.TestDiscriminatorBesideUnion_ARequiredNameKeepsTheBodyAModel`,
  `schema.TestAllOf_RequiredPropertiesIsTheSameInEitherComponentOrder`,
  `schema.TestAllOf_ARequiredNameWrittenInSeveralListsIsListedOnce`,
  `schema.TestDistributedUnion_EachVariantCarriesTheRequiresOfItsBody`

### `pattern-properties`

Each `patternProperties` entry lowers to one `AdditionalProperties.Patterns` entry, in source order:
its pattern as written, and its schema lowered as a property's would be. The object stays a `Model`,
whose catch-all beside the patterns is [`additional-properties`](#additional-properties)'.

- Cases: `maps`
- Tests: `schema.TestModel_PatternPropertiesOrder`

### `missing-array-items`

A `type: array` schema with no `items` in a 3.0 document, where 3.0 requires one, lowers as 2020-12
reads it, a `List` over the top type, and is reported once as an `openapi/missing-array-items`
warning at the schema's own pointer, wherever it sits (a property, a parameter's schema, an `items`,
a union branch) and whatever it lowers to (a `Tuple`, an enum of arrays), since the report reads the
declaration and not the node. Nothing is dropped or degraded, so no `openapi/degraded-construct`
accompanies it. `items: {}` reports nothing, as does every schema at 3.1 and 3.2, where `items` is
optional. A schema writing a `$ref` is held to the rule by the keywords beside it, which the
lowering applies ([`later-version-construct`](#later-version-construct)), where nothing they conjoin
with writes an `items` either: beside a `$ref` landing on a schema that writes one, through an alias
or an `allOf` as well, a `type: array` leaves the elements to it, and `{$ref: X, type: array}` then
reports as little as `{allOf: [{$ref: X}, {type: array}]}`. An `items` written in a union's branches
does not count, nor does `items: true`, which holds the elements to nothing. The rule is asked of
the conjunction, not of an entry: a `type: array` the position or an inline `allOf` entry writes
draws one warning, at the position, where no conjunct, a `$ref`'s target included, writes `items`,
so `{allOf: [{type: array}, {items: …}]}` reports nothing and `{allOf: [{type: array}, {type:
array}]}` is reported once at its schema, whichever entry the refinement lowers from
([`allof-refinement`](#allof-refinement)). A `$ref`'s target is reported where it is written, so a
conjunction over a target that writes none draws its own warning beside the target's. A subschema
kept verbatim, such as one under `not`, is not reported.

- Cases: `missing-array-items`
- Codes: `openapi/missing-array-items`
- Tests: `schema.TestLower_MissingArrayItems`, `schema.TestLower_ListWithoutItems`,
  `schema.TestLower_MissingArrayItemsAtAReferencedPositionWarnsOnce`,
  `schema.TestRefinement_MissingItemsIsAskedOfTheConjunction`,
  `e2e.TestKeywordScope_AMissingItemsIsJudgedPerConjunction`

### `tuples`

`prefixItems` lowers to a `Tuple`'s `ElementTypes`, one per position, and `minItems`, `maxItems` and
`uniqueItems` beside it to the `Tuple`'s `Constraints`. Its `Rest` is read from the `items` beside
`prefixItems`, which 2020-12 applies to every element past them: `items: false` leaves no `Rest`, an
absent `items` reads as `true`, the top type, and either of those or a schema lowers exactly as a
`List`'s `items` would, at the same pointer and under the same hint. An `unevaluatedItems` beside
an `items` says nothing and is kept with that `items`, as [`validation-only`](#validation-only)
keeps it, reported as an info `openapi/validation-only-keyword`. Beside `prefixItems` alone it is
live, and where every evaluator it reaches is one the IR types it types the elements past the
prefix, so nothing is kept: `false` leaves no `Rest`, and a schema is the `Rest`, lowered at its own
pointer; a `List` writing neither `items` nor `prefixItems` takes it as its `ElementType` the same
way. Reaching a `contains`, or reached through an `allOf` entry or a `$ref`, it stays that verbatim
Unmodeled entry, beside the `Rest` or `ElementType` an absent `items` reads as.

JSON Schema drafts 4, 6 and 7 and 2019-09 write a tuple as `items` holding a list, its rest as the
`additionalItems` beside it. In a schema read in one of them where it is written
([`dialect-keywords`](#dialect-keywords)), as a type list's array variant is though its node lies
at a pointer of its own ([`type-arrays`](#type-arrays)), the list lowers to a `Tuple`'s
`ElementTypes`, one per element, each a schema whose `$ref` is bound, and `additionalItems` to its
`Rest` as 2020-12's `items` does beside `prefixItems`: `false` leaves none, and an absent one reads
as `true`. A written `additionalItems` leaves an `unevaluatedItems` beside the list saying nothing,
as that `items` does, and an absent one leaves it live. Each element is named as a `prefixItems`
element is, and the rest as an `items` schema is. Each is judged as its 2020-12 twin is
([`validation`](#validation)), whether or not a `$ref` reaches it: an element no schema spells, such
as `5` or `null`, is an `openapi/validation` error at it, and a rest no schema spells an error at
it, or for `null` the warning a `null` field draws, read as left out, as `items` is beside
`prefixItems`. Each lowers as its twin does: `5` as `false` and `null` as
[`null-schema`](#null-schema) reads it. A type list's array variant is the tuple the schema writes,
which leaves nothing on the union. Any other position that lowers to no `Tuple`, such as one with no
`type: array`, keeps the list and the `additionalItems` beside it as
[`shape-applicator`](#shape-applicator) keeps `items` and `prefixItems`. Beside an `items` that is
no list, `additionalItems` is the rest of no tuple, kept verbatim with an info
`openapi/unknown-schema-keyword`.

Where such a draft's schema writes 2020-12's `prefixItems` beside its own tuple, the list is the
tuple, since it is the dialect's own spelling, and no text makes the two one tuple: `prefixItems` is
kept verbatim under `openapi:prefixItems` (`degraded_lowering`) with an info
`openapi/degraded-construct` at it, besides the warning
[`later-version-construct`](#later-version-construct) gives a keyword 2020-12 added. Beside one
schema of `items`, which the draft reads as no tuple, `prefixItems` is the tuple, as in 2020-12.

In any other dialect a list of items is no schema: the rule table reports it as an
`openapi/invalid-items-list` error, at every schema the [`validation`](#validation) check reads,
saying what a document of its version writes instead, and the lowering reads `items` as absent; an
`additionalItems` beside it is kept as at a position lowering to no `Tuple`.

- Cases: `tuples-prefixitems`, `schema-drafts`
- Codes: `openapi/validation-only-keyword`, `openapi/invalid-items-list`,
  `openapi/unknown-schema-keyword`, `openapi/validation`, `openapi/degraded-construct`
- Tests: `schema.TestLower_TupleRest`, `e2e.TestOlderDrafts_AListOfItemsIsATuple`,
  `e2e.TestOlderDrafts_AMalformedTupleIsReportedAsItsTwinIs`,
  `e2e.TestOlderDrafts_ATypeListsArrayVariantIsTheTupleWritten`,
  `e2e.TestOlderDrafts_ATupleIsReadInTheDialectWhereItIsWritten`,
  `schema.TestKeepUnknownKeywords_ReadsWhatADraftSpellsOtherwise`,
  `reftable.TestTuples_AListOfItemsHoldsSchemas`, `load.TestLandingTargets`,
  `specrules.TestCheck_AnItemsListFollowsTheSchemasRows`,
  `schema.TestLower_PrefixItemsBesideAListedTupleIsKept`

### `shape-applicator`

`properties`, `patternProperties`, `additionalProperties`, `required`, `items` and `prefixItems`,
and the `additionalItems` written beside a list of `items` ([`tuples`](#tuples)), each
constrain an instance whether or not a `type` is written beside them, and each has exactly one IR
home: a `Model`'s property set, openness and pattern bindings, or a `List`'s element and a `Tuple`'s
positions and rest. A `Map` homes an object's catch-all and the empty `properties`,
`patternProperties` and `required` lists that left it a map
([containers](../ir/containers.md)), and a `required` naming a key keeps it a `Model`
([`required-members`](#required-members)). A position whose lowering produced none of these — an
`Enum`, a `Literal`, a `Scalar`, or the top type — has nowhere to put them, and so does a position
whose lowering produced the other of the two shapes (`{type: object, properties: {…}, items: {…}}`
lowers to a `Model`, which holds no element type). This covers both a contradictory schema, where
one half is taken and the other must stay recoverable
(`{type: string, enum: [a, b], properties: {f: …}}` is not satisfiable, so lowering to the enum is a
reasonable degradation), and an applicator written with no type at all where the kind-inference
policy is off, where the position lowers to the top type, which says strictly less than the
applicator does (`{items: {type: string}}` constrains every array instance).

A schema naming no kind, one writing no `type` or a null one and no family
[`competing-keywords`](#competing-keywords) chooses first, lowers as the same schema writing the
`type` the keywords giving its instances a type speak of, under the kind-inference policy
([`policies`](#policies)): the Go option `Options.KindInference`, whose zero value is on, and the
text option `kind-inference`, which `false` turns off. A keyword JSON Schema applies to instances of
one kind alone, passing an instance of any other (JSON Schema Core 2020-12 §7.6.1), speaks of that
kind: `properties`, `patternProperties`, `additionalProperties`, `required` and `discriminator` of
an object, `items` and `prefixItems` of an array. A `properties`, a `patternProperties`, a
`required` and a `prefixItems` speak where they list a member, and an `additionalProperties` and an
`items` where they are written and not null, `true` and `{}` among them, so a `properties` written
null or with no member, an empty `required` and a null `items` speak of none. Only a keyword giving
the type of a member, an element or a value infers its kind: a `properties` or a
`patternProperties` listing a member, a `prefixItems` listing a position, a list of `items`, and an
`additionalProperties` or an `items` holding a schema that writes a keyword past identifier and
meta keywords (`$id`, `id`, `$schema`, the anchors, `$vocabulary`, `$comment`, `$defs`,
`definitions`), a note or an extension among them. A `required` and a
`discriminator` type nothing, nor does a closure, `false`, or a `true`, a `{}` or a schema writing
only identifier and meta keywords, of which Core says
omitting the keyword "has the same assertion behavior as an empty schema" (§10.3.1.2, §10.3.2.3): a
schema writing only such keywords lowers as with the policy off, to the top type keeping them, and
beside a keyword that infers they bind the node it builds, as a `required` names a member of the
model a `properties` makes. Keywords inferring both kinds lower as `type: [object, array]` beside
them does ([`type-arrays`](#type-arrays)): a
`Union` of the object's node and the array's, in that order whichever keyword is written first. The
kind is the policy's reading of what the document means, so the node it builds, at a component, a
property, an element, a body or a union's branch alike, and each variant of such a union, names
`kind-inference` in its `Provenance.Inferred`, and nothing is reported, as the document leaves the
kind unsaid. That node excludes the instances of another kind the schema admits, a string under
`{properties: …}` among them, which is why the reading is a policy and can be turned off. A
keyword's kind is what the position says, never a narrowing of the schema object writing it: the
conjuncts of an `allOf`, a `$ref` and a union apply together, and each passes an instance of a kind
its keywords do not speak of, so `{allOf: [{type: string}, {items: {type: string}}]}` admits every
string. The run's reading of what a schema admits ([`constraints`](#constraints)) conjoins first
what the position declares, its `type` and value sets and those of each conjunct, a `$ref`'s target
and a union's branches among them, and lowers to that wherever it names a kind; only where nothing
declares one do the kinds the keywords say decide, the keywords' own united with those of each
conjunct whose kind is only said so, and only then is the node marked. So that schema is a use of
the string keeping its entry with an info, as with the policy off, and a `$ref` whose target the
policy reads as kinds leaving out one the declarations name is no principal
([`allof-refinement`](#allof-refinement)). An `allOf` composed as a model where no conjunct declares
a kind, as one over two `$ref`s to schemas writing `properties` alone, is marked. Split over
entries, a keyword infers as in its flat spelling where the kinds one conjunct's keywords say name
every kind the position lowers to: that conjunct is the principal
([`allof-refinement`](#allof-refinement)), so `{allOf: [{items: …}]}` is the marked `List` its entry
builds, lying at the position as `{items: …}` does, and a bound of another kind beside a `$ref` to
it is placed by the `List`. Keywords of both kinds part from their flat spelling: `{allOf:
[{properties: …}, {items: …}]}` admits an object and an array, so it is no model but the top type
keeping each entry, where `{properties: …, items: …}` is the marked union. A reader asking whether a
position already says what a keyword does, as a union lowered alone restating the rest's `type` or a
rest whose union branches restate it, reads the kind what it compares to lowers to, whether its
conjuncts declare it or the policy reads it: keywords written with no `type` beside branches each
declaring an object are that object, so branches restating it only narrow the rest under either
policy, as beside `type: object`. A bound beside such a schema is placed by the kind it lowers to,
and the reading decides whether the schema names no kind. Where a conjunct beside it names kinds, as
a union kept beside it does ([`union-beside-structure`](#union-beside-structure)), the keywords name
a kind only where every kind the conjuncts admit is one they speak of, and the schema lowers to
those: unmarked where the document declared them, as `{oneOf: [{type: object, …}],
additionalProperties: false}` declares an object, and marked where a conjunct names its own by the
policy's reading, as a branch writing `properties` alone does. Where the conjuncts admit a kind the
keywords do not speak of (`{oneOf: [{type: object, …}, {type: string}], required: [a]}`), the
keywords would narrow what the document declares, so under either policy the schema is the top type
keeping them. A union that distributes across a rest the policy read as an object
([`union-beside-structure`](#union-beside-structure)) marks each variant it composes over a branch
that declares no object, as that variant is a model only by the policy's reading. With the policy
off, a schema naming no kind is the top type, its shape keywords kept as any unhomed keyword is.

Each unhomed keyword is kept verbatim in `Unmodeled["openapi:<keyword>"]` under `degraded_lowering`,
reported as one info `openapi/degraded-construct` at the position naming the kind it lowered to and
the keywords it cannot hold. Which keyword has a home is what the build of the node a position
lowers to says it read, where it reads it, never re-derived from the node or the dispatch that
produced it. A position that reduced to a shared node gets an alias of its own first: a shared
primitive must never carry one declaration's keywords. The
`format` keyword joins the list wherever the lowered node does not pair it with a primitive — no
`type` declared, or an object, an array or an enum — since it is homed by pairing with a type rather
than by a node kind, and `password` is never unhomed ([`password`](#password)). A format on an array
is kept so whatever its name, `format: set` among them, which some documents write to mean distinct
items and no specification defines: reading it as `uniqueItems` would be a heuristic, which only an
injectable policy may apply, and the entry it is kept under is what such a policy would read. The
keywords kept when no build reads them include
`type`, `const`, `enum`, `minItems`, `maxItems` and `uniqueItems` beside these, so a collection
bound on an object, a scalar or a position with no type is kept the same way, and a keyword the
lowering [`competing-keywords`](#competing-keywords) picks never reads is too. `discriminator`
joins the list, homed by a `Model` or `Union` that routes by it and by nothing else, so one beside
any other node — the top type, an enum, a literal, a scalar, an alias over a `$ref` — is kept the
same way, its values still read as references ([`discriminator`](#discriminator)), and so is one
naming the empty string as its tag on a `Model`, or a `Union` a `oneOf` or `anyOf` builds, that
cannot hold that tag, whose report says so, where the `Union` an enum or a type array lowers to
routes by none and is reported as for any tag. At a
`$ref` position the keeping of unread keywords runs on the node the position owns
([models](../ir/models.md#composition-entries)), the `Model` over an object or the alias over
anything else, since the siblings bind the position rather than the referent. Every outcome of a schema runs it, and each says what it lowered to. A union
holds what a node of its kind holds. A collapsed union and an expanded `$dynamicRef` lower to a
reference, so they are read as a `$ref` position is, and an `allOf` that refines takes the same
keeping of unread keywords, but for what its principal already says, a union beside it among what it keeps
([`allof-refinement`](#allof-refinement)). A
multi-typed schema (`type: [string, object]`) and a union distributed over its branches are built
from the one schema per variant, so what the variants read decides, and a keyword is homed where
any reads it, a value bound where a variant whose type takes it does: a distributed union's
`properties` are consumed, and a `format` or `maxItems` beside them is kept on the union, under a
report naming a union of models.

- Cases: `unhomed-keywords`, `empty-enum`, `keywords-at-every-outcome`, `allof-entry-infers-array`,
  `silent-applicator`
- Codes: `openapi/degraded-construct`
- Tests: `schema.TestObject_ACatchAllBesideARequiredNameStaysAModel`,
  `e2e.TestKeywordScope_AnApplicatorHoldingOnlyIdentifiersSaysNothing`,
  `schemaast.TestSchema_WritesOnlyIdentifierAndMetaKeywords`,
  `e2e.TestKindInference_AnEntryClaimNamesNoKindItDoesNotHoldAlone`,
  `e2e.TestKindInference_ABoundBesideARefToAnInferredListIsPlacedByTheList`,
  `e2e.TestKindInference_AnUntypedPropertiesSchemaIsMarked`,
  `e2e.TestKindInference_AnInlineSchemaIsMarkedAtEachPositionOwningANode`,
  `e2e.TestKindInference_ANullTypeStillInfersTheKind`,
  `e2e.TestKindInference_ANullableWithNoTypeStillInfersTheKind`,
  `e2e.TestKindInference_ATypedSchemaIsNeverMarked`,
  `e2e.TestKindInference_AKindTheSchemaNamesKeepsItsStrayKeywordsUnmarked`,
  `e2e.TestKindInference_ANullOrEmptyShapeKeywordClaimsNoKind`,
  `e2e.TestKindInference_DisabledLowersAnUntypedShapeToTheTopType`,
  `e2e.TestKindInference_DisabledReportsEveryKeywordOfASchemaOnce`,
  `e2e.TestKindInference_TheTextOptionSwitchesThePolicy`,
  `e2e.TestKindInference_AnUntypedShapeLosesNothingUnderEitherPolicy`,
  `e2e.TestKindInference_APropertySetBesideAUnionComposesByThePolicy`,
  `e2e.TestKindInference_EveryTypingKeywordInfersTheKindItSpeaksOf`,
  `e2e.TestKindInference_AnInferredCollectionKeepsItsMemberTypes`,
  `e2e.TestKindInference_AnInlineCollectionIsMarkedAtItsPosition`,
  `e2e.TestKindInference_ASchemaSpeakingOfTwoKindsIsAMarkedUnionOfBoth`,
  `e2e.TestKindInference_AThreeZeroSchemaSpeakingOfTwoKindsIsAMarkedUnion`,
  `e2e.TestKindInference_EachVariantOfATwoKindUnionIsMarked`,
  `e2e.TestKindInference_ATwoKindUnionIsOneInEitherKeywordOrder`,
  `e2e.TestKindInference_AKindAConjunctNamesIsDeclared`,
  `e2e.TestKindInference_ObjectKeywordsBesideAnObjectAndAStringDistributeByKind`,
  `e2e.TestKindInference_APropertySetBesideAUnionOfOtherKindsDistributesByKind`,
  `e2e.TestKindInference_AKindReadThroughAnInferredBranchIsMarked`,
  `e2e.TestKindInference_AVariantComposedOverAnInferredBodyIsMarked`,
  `e2e.TestKindInference_ADeclaredKindDecidesBesideAnEntryTheKeywordsClaim`,
  `e2e.TestKindInference_TheEntryOrderAndThePolicyLeaveTheDeclaredKindAlone`,
  `e2e.TestKindInference_ACompositionIsMarkedWhereNoConjunctDeclaresItsKind`,
  `e2e.TestKindInference_AnEntryReadAloneIsItsOwnPosition`,
  `e2e.TestKindInference_AFormBodyKeysNoPartItsModelLacks`,
  `e2e.TestKindInference_WhatAPositionSaysIsReadOffWhatItLowersTo`,
  `e2e.TestKindInference_OnlyAKeywordGivingATypeInfersItsKind`,
  `e2e.TestKindInference_AKeywordTypingNothingStillSpeaksOfItsKind`,
  `e2e.TestKindInference_ANarrowingBesideATypingKeywordStaysOnItsModel`,
  `e2e.TestKindInference_AClosureRefusingWhatEveryBranchRequiresAdmitsNothing`,
  `e2e.TestKindInference_ACatchAllBesideAUnionOfObjectsDistributes`,
  `e2e.TestKindInference_AClosureBesideAUnionOfOtherKindsIsTheTopType`,
  `e2e.TestKindInference_AClosedFormBodyBesideAUnionKeysNoPartItsModelsLack`,
  `schema.TestAdmissionOf_KindsAreWhatEachConjunctionLowersTo`,
  `schema.TestUnhomedApplicator_KeptOnAListAndAnnounced`,
  `schema.TestUnhomedApplicator_FormatWithNoTypeIsKept`,
  `schema.TestUnhomedApplicator_AFormatOnAnArrayIsKeptNotRead`,
  `schema.TestKeepUnknownKeywords_ReadsWhatADraftSpellsOtherwise`

### `string-formats`

A `type: string` with a `format` the table names lowers to the shared primitive the pairing selects,
and no node of its own: `date` to `date`, `time-local` to `time`, `duration` to `duration`, `uuid`
to `uuid`, `uri` to `url`, `date-time` to `datetime_offset`, `date-time-local` to `datetime`,
`binary` to `bytes`. A format whose value is of another primitive, written in a text other than
that primitive's own, lowers to a hoisted `Scalar` over that primitive whose `Encoding` names the
text as the [IR](../ir/constraints.md#encodings) does: `byte` over `bytes` under `base64`, and
`base64url` over `bytes` under `base64url`, each with the `string` it travels as in `WireType`, and
`http-date` over `datetime_offset` under `http-date`, with no `WireType`, since an instant already
travels as a string. `unixtime` on a string is [`numeric-formats`](#numeric-formats)'. A numeric
format the table pairs with `number` ([`numeric-formats`](#numeric-formats)), such as `int64`,
`decimal` or `double`, names a number written as its text, as a value too wide for a JSON number's
readers may travel, so it lowers the same way: to a hoisted `Scalar` over the primitive it selects
under `number`, whose `Encoding` is `string`, a number written as the text of its value, with the
`string` in `WireType`. The base is the logical type and `WireType` the wire's, for each, as
[encodings](../ir/constraints.md#encodings) orients the triple. Any other format (`time`, `email`,
`uri-reference`, `ipv4`, an invented one) lowers to a hoisted `Scalar` over `string` whose
`Encoding.Name` is the format as written, case kept, with no `WireType`, since the compiler knows no
registry of formats beyond these, and the table leaves out `time`, RFC 3339's `full-time`, because
it carries an offset and the `time` primitive holds none
([primitives](../ir/primitives.md#offsets)). A `contentEncoding` beside a format names the encoding
instead; where the format names another encoding, or reads a value from the text, it is kept
verbatim under `openapi:format` (`unimplemented`) with an info `openapi/unmodeled-construct` at it. A
format reading a value from the text, an instant's, a date's, a time's, a duration's, `uuid`'s,
`uri`'s, `http-date`'s, a string `unixtime`'s or a number's written as its text, so kept selects no
base: the string is then that encoding's text, whose content once decoded is binary data (JSON Schema
Validation 2020-12 §8.3), while a format describes the text it is written on (§7.3), so
`{type: string, format: date-time, contentEncoding: base64}` and
`{type: string, format: int64, contentEncoding: base64}` each lower to a `Scalar` over `string` under
`base64` with no `WireType`, as the encoding alone does
([`content-vocabulary`](#content-vocabulary)). A format whose base is `bytes` keeps it, and the
`WireType` it selects: `{type: string, format: byte, contentEncoding: base64url}` is `bytes` under
`base64url`, its format kept. The two may be written on different conjuncts of an `allOf`, each
having any conjunct in its keyword scope, and lower as written flat, the format kept where it is
written. A keyword of the text, a length or a `pattern`, binds only text, as `Constraints` speak of
the value ([constraints](../ir/constraints.md#constraints)): it reaches the `Constraints` of a node
whose value is that text, a `Scalar` whose chain ends on `string` or the top type with no
`WireType`, or on `binary`'s `bytes`, whose length counts octets, an `Enum` whose `ValueType`, its
root, is `string`, or a `Union` whose string variants are such text or `Literal`s whose `ValueType`
is `string` ([`constraints`](#constraints)). Beside a string whose value is of another kind, every
other pairing above (an instant, a date, a time, a duration, a `uuid`, a `url`, `byte`'s or
`base64url`'s bytes, `http-date`'s or a string `unixtime`'s instant) and a number written as its
text, it is kept verbatim under `openapi:<keyword>` (`unimplemented`) with an info
`openapi/unmodeled-construct` at it, on the node or carrier that wrote it: the `Scalar` hoisted for
the format, the alias over a reference to one, decided from the referent's schema, or a property,
parameter or header over a shared primitive, which keeps it in its own `Unmodeled` with no node
hoisted for it. Where an inline principal speaking for its position writes one that the position
writes otherwise, the position's takes the plain key and the principal's its entry key. A numeric
bound beside a number written as text is kept the same way, as JSON Schema applies it to no string
instance, and the `Scalar` carrying such a number keeps every value bound written beside it so; one
an inline `allOf` entry writes, and one beside an `allOf` whose inline principal it is, is kept the
same way ([`allof-inline-residue`](#allof-inline-residue)), on the `string` variant where the
principal is a type list carrying the value there, as the flat spelling keeps them. Any other bound
of no kind the node takes is kept as [`constraints`](#constraints) keeps one. Conjuncts writing one
bound beside a number written as text or a `Scalar`'s text of another kind, the node's own schema
among them, intersect as any bound's do, and the node keeps the writing of the value they intersect
to, its own schema's before a conjunct's and of conjuncts the first, each other writing kept nowhere:
`minimum: 31` on one entry and `minimum: 40` on another keep the `40`. Where none writes that value,
two steps whose common multiple neither writes, the node keeps the value, `6` of `2` and `3`, its
info naming it, but beside an inline principal kept whole, which holds that value with it, each
conjunct's own is kept as written, the position's under its key and an entry's under the entry's;
conjuncts intersecting in none, two patterns, keep their entries whole, reported as conjuncts that
disagree (`openapi/degraded-construct`). A type list whose other listed type pairs with the format
leaves its `string` variant the text, which reads a length or a `pattern` written beside it or
beside an `allOf` whose principal the list is, as each variant reads the bounds of its kind there,
and nothing keeps or reports them. The table is the same at every minor, and a pairing of `format`
with another `type` is [`numeric-formats`](#numeric-formats)'. Beside a type array, a format the
table pairs with `string`, `byte` and `http-date` among them, is the `string` variant's alone
([`type-arrays`](#type-arrays)).

- Cases: `encoding-byte`, `scalar-format`
- Codes: `openapi/degraded-construct`, `openapi/unmodeled-construct`
- Tests: `schema.TestLower_ATypeArraysFormatIsTheVariantsItPairsWith`,
  `e2e.TestNumberText_TwoConjunctsOfABoundIntersect`,
  `e2e.TestNumberText_TwoConjunctsIntersectingInAValueNoneWritesKeepIt`,
  `schema.TestScalar_StepsPastAWholePrincipalKeepEachConjunct`,
  `schema.TestScalar_ConjunctsWritingATextVariantsBoundIntersect`,
  `schema.TestScalar_UnknownFormatPerBaseType`,
  `schema.TestScalar_EncodedFormatPairings`,
  `schema.TestScalar_AnEncodedFormatKeepsTheBoundsWrittenBesideIt`,
  `schema.TestScalar_AnEncodedFormatBesideContentEncodingReadsTheText`,
  `e2e.TestContentEncoding_AFormatReadFromTheTextIsKeptAndTheBaseStaysString`,
  `e2e.TestContentEncoding_ABytesFormatKeepsBytes`,
  `e2e.TestContentEncoding_OnAnotherConjunctReadsTheFormatAsFlat`,
  `schema.TestScalar_ANumberAsTextIsItsNumberOnAString`,
  `schema.TestScalar_ANumberAsTextKeepsItsBoundsVerbatim`,
  `e2e.TestNumberText_ABoundBesideAPrincipalIsKeptAsFlat`,
  `e2e.TestTextBounds_AKeywordOfTheTextBindsOnlyText`,
  `e2e.TestTextBounds_ACarrierOverASharedPrimitiveKeepsItsOwn`,
  `e2e.TestTextBounds_AReferenceToTextOfAnotherKindKeepsItsBounds`,
  `e2e.TestTextBounds_AnEnumOrATypeListOfAnotherKindsTextKeepsIt`,
  `schema.TestPlacementKept_APatternBesideThePrincipalsKeepsBoth`,
  `schema.TestPlacementKept_ABoundATypeListVariantReadsIsKeptNowhere`,
  `schema.TestLower_NamedScalarComponentResolves`,
  `merge.TestKindOf_ANumberAsTextIsAString`,
  `typeformat.TestFormatTable_EveryRowDistinguishesTheBareType`,
  `typeformat.TestFormatTable_EveryStringRowLowersToItsPrimitive`,
  `typeformat.TestEncodedTable_IsApartFromTheFormatTable`
- Status: A length or `pattern` bound on a value written as text, and a numeric bound on a number
  written as text, stay kept verbatim under `unimplemented` until the IR gains a typed home for
  wire-text bounds (#2330).

### `numeric-formats`

A numeric `type` with a `format` the table names lowers to the primitive the pairing selects, and no
node of its own: an integer width — `int8`, `int16`, `int32`, `int64`, `uint8`, `uint16`, `uint32`,
`uint64` — under `integer` and `number` alike, since OpenAPI applies a format to both (3.1.1
§4.4.1), and `float`, `double`, `decimal` and `decimal128`, to `float32`, `float64`, `decimal` and
`decimal128`, under `number` alone, since under `integer` they admit only integral values, which no
primitive narrower than `integer` holds. `unixtime`, seconds since the epoch, on a `number`, an
`integer` or a `string`, lowers to a hoisted `Scalar` over `datetime_offset` whose `Encoding` is
`unixTimestamp`, the name the [IR](../ir/constraints.md#encodings) gives that text, with the type it
is written on in `WireType`, which tells whole seconds from a fraction and from a decimal text, as
[`string-formats`](#string-formats) lowers `byte`. A pairing the table does not name lowers to a
hoisted `Scalar` over the type's primitive that keeps the format as `Encoding.Name`. A
`contentEncoding` beside a `string`'s `unixtime` takes that field, and the format is kept verbatim
under `openapi:format` (`unimplemented`) with an info `openapi/degraded-construct` at it; beside a
number's format it applies to strings alone and takes nothing from it
([`content-vocabulary`](#content-vocabulary)). A numeric bound beside `unixtime` on a `number` or an
`integer` bounds the seconds the instant is written as, not the instant the `Scalar`'s
`Constraints` speak of, so it is kept verbatim under `openapi:<keyword>` (`unimplemented`) with an
info `openapi/unmodeled-construct` at it, on the node or carrier that wrote it, as
[`string-formats`](#string-formats) keeps a length beside an instant written as text: on the
`Scalar` the format hoists, on an alias over a reference to one, decided from the referent's
schema, on a carrier over such a reference, on a type list's variant and on a `Union` a branch of
which is such seconds. The `type` and the `format` may be written on different conjuncts, the
referent's among them, and the bound on either or beside them, and each spelling keeps it as the
flat one does ([`constraints`](#constraints)). Beside a type array, a format the table pairs with a
listed number is that variant's alone, so a width beside `integer` and `number` is both variants'
([`type-arrays`](#type-arrays)).

- Cases: `scalar-format`
- Codes: `openapi/degraded-construct`, `openapi/unmodeled-construct`
- Tests: `schema.TestScalar_NumericFormatPairings`,
  `schema.TestScalar_EncodedFormatPairings`,
  `schema.TestScalar_AnEncodedFormatKeepsTheBoundsWrittenBesideIt`,
  `schema.TestBoundRoot_ANumericBoundBesideAnInstantsSecondsIsKept`,
  `schema.TestBoundRoot_EverySpellingPlacesABoundAsTheFlatOneDoes`,
  `schema.TestContentVocabulary_KeptWhereNoEncodingHolds`,
  `schema.TestContentVocabulary_ANumberTakesNone`,
  `schema.TestLower_ATypeArraysFormatIsTheVariantsItPairsWith`

### `password`

`format: password` is a redaction request rather than a pairing of type and format, so the shape
lowers without it, and it lands where a declaration's annotations do: on the node the position owns,
whatever its kind, as `Sensitive`, an alias hoisted where the shape alone would own none; or, at a
property, header or parameter that owns none, as `Secret`, inherited from a `$ref` target as
`deprecated` is. An inline `allOf` entry writing it folds as any annotation does
([`allof-inline-residue`](#allof-inline-residue)).

- Cases: `secret-format`, `scalar-format`
- Tests: `operation.TestParams_SchemaRedactionReachesTheParameter`,
  `operation.TestParams_SchemaRedactionStaysOnANode`

### `secret-inference`

The secret policy, `Options.SecretInference` and the text option `secret-inference`
([`policies`](#policies)), redacts a value whose name says it is a credential where the document
asks nothing about its redaction. A parameter, a header of a response or of an encoding, or a
model's member is `Secret` where its name's canonical words, a number after them aside, end in
`password`, `passwd`, `passphrase`, `secret` or `apikey`, in `pass` followed by `phrase`, in `api`,
`access`, `secret` or `private` followed by `key`, or in `access`, `refresh`, `auth`, `bearer`,
`session` or `api` followed by `token`, or are `authorization` or `proxy` `authorization` alone, the
fields whose value RFC 9110 defines as credentials (§11.6.2, §11.7.2), and its type reads, through
its scalars, as `string` or `bytes`. A name's last words decide what it names, so `secret_id`,
`R2-Access-Key-Id`, `page_token` and `payment_authorization` name no credential while `password2`
and `passPhrase` name one, and `token` alone names none, since one API calls a credential so and
another a unit of text; a value of another type, as `has_password: {type: boolean}` or a `secret`
object holding a credential's parts, is none either. Such a name on such a type is the policy's
trigger, and it declines nothing that matches it: the document has spoken where the use is already
`Secret` or its type `Sensitive` ([`password`](#password)), and where a redaction key the promotion
maps is written on the use or on a node its type reads through, so `x-sensitive: false` keeps a
credential's name from asking. What it fills the document leaves unsaid, so nothing is reported. The
reading waits for the document to be whole, since a `$ref` can name a type built after its use. On
the golden spec, of the 123 uses its words and types match, the document redacts 93 itself, and the
policy marks the other 30: the 2 `R2-Secret-Access-Key` header parameters and 28 members, 17
`authorization`, 4 `client_secret`, 3 `password`, 2 `secret_access_key`, a `build_token_secret` and
an `r2_secret`. One of the `password` members, a leaked-credential detection's, holds the ruleset
expression that finds a password in a request rather than a password, which its name cannot tell
apart (spec @86556f6f).

- Cases: `secret-inference`
- Tests: `httpconventions.TestRedact_ReadsTheNamesTail`, `httpconventions.TestRedact_ReadsTheValuesType`,
  `httpconventions.TestRedact_LeavesWhatTheDocumentSays`, `httpconventions.TestRedact_ReachesEveryUse`,
  `promotion.TestPromoter_WritesSeesAKeyWhateverItSays`,
  `e2e.TestConventions_DeclarationOrderChangesNothing`, `e2e.TestConventions_DisabledFillsNothing`

### `whole-schema-fallbacks`

Two whole-schema fallbacks answer to a compiler's own limits rather than to anything about the
construct, which is why the list of degradations in
[boundaries](../ir/boundaries.md#degraded-constructs) does not hold them.
A schema nested past the lowering's depth cap becomes the top type,
reported as an `openapi/degraded-construct` error at it; the cap counts from where the position's
own declaration enters, or from the top level for a body only a `$ref` reaches, never from the depth
of a `$ref` naming it. A boolean `false` schema becomes a closed empty `Model`, with the schema
itself kept verbatim under `degraded_lowering` at `Unmodeled["openapi:schema"]` and an info
`openapi/false-schema` at it — the key names the position because a boolean schema writes no keyword
to name it by, and nothing can collide with it, since such a schema has nothing else to preserve. A
boolean `true` schema is the top type, as `{}` is, and reports nothing. A `$ref` naming a boolean
schema below a component takes what that position lowers to, whichever is declared first: the closed
`Model` at its pointer, or an alias there of the top type. A position nothing else lowers, such as a
closed tuple's `items: false`, is lowered for the `$ref` alone. The parser decodes as `false` a
schema the document writes as a mapping where a keyword beneath it fails to decode under its own
name, such as an `items` above a JSON Schema draft's list of `items`
([`failure-beneath-itself`](../parser-library.md#failure-beneath-itself)). The load phase decodes
each such schema again as written, and in turn each one that leaves `false` below it, up to
`refmodel.MaxRepairDepth` of them one below another; one past them becomes the top type, reported as an
`openapi/degraded-construct` error at it, since it is no `false` the document writes.

That preservation is load-bearing, not decorative: a closed empty `Model` admits `{}`, and the
source admits nothing, so the lowered type is one value wider than what was written. Without the
verbatim entry, `false` and `{type: object, additionalProperties: false}` are the same node, and
nothing downstream can tell "no instance" from "the empty object". The diagnostic says which one it
was, but a diagnostic is not part of the document.

The approximation is preferred to an exactly empty shape, and the reason is worth stating because
the IR does have one. A closed `Enum` with no members is an exactly empty value space
([enums](../ir/enums.md)), but `Enum.ValueType` is a `PrimitiveKind` and a `false` schema declares
no type, so lowering to one means inventing a value type the source never wrote — an exact-looking
node resting on a fabricated field, which is not more faithful than an approximate one with the
source beside it. It would also split the rule: the composition case
([`allof-false-branch`](#allof-false-branch)) must stay a `Model`, because it keeps what the other
entries contributed, so one source construct would lower to two different kinds depending on where
it appeared. The overstatement is bounded, recorded, and recoverable from the `Unmodeled` entry; an
emitter that wants the exact reading has everything it needs to produce it.

- Cases: `allof-boolean-branch`
- Codes: `openapi/degraded-construct`, `openapi/false-schema`
- Tests: `schema.TestLower_DepthCapExceeded`, `schema.TestLower_ASchemaPastTheMendsIsTheTopType`,
  `e2e.TestOlderDrafts_ATupleBelowAnotherSchemaIsATuple`,
  `e2e.TestCompile_ANullBeneathItsOwnNameLowersAsTheKeywordLeftOut`,
  `e2e.TestMaxNesting_AdmitsWhatTheLoweringLowersInFull`,
  `e2e.TestCompile_ARefToABooleanSchemaResolvesInEitherOrder`,
  `e2e.TestCompile_AReferenceLeavesItsTargetToItsOwnerInEitherOrder`

### `null-schema`

A `null` written where a schema belongs states nothing about the values there, so it is read as no
schema written, never as the `false` schema the parser decodes it as
([`null-schema-is-false`](../parser-library.md#null-schema-is-false)), which admits no value. So is
any other value that is neither a mapping nor a boolean, a string, a number or a list, which the
load phase reports as the wrong type where the source's grammar reads a schema, and which a `$ref`
naming that position reads alike; one a `$ref` reaches in raw YAML or another document is reported
as that `$ref`'s `openapi/unresolved-ref` instead ([`references`](#references)), and the `$ref`
lowers the top type. Only a written `true` or `false` is a boolean schema. An
entry, which exists whatever its value — a property, a composition branch, a component, a
`prefixItems` position, a parameter's, header's or media type's `schema` — lowers as the empty
schema does: to the top type, or as an `allOf` entry to nothing composed, and a `$ref` naming it as
one naming `{}` does. A keyword whose value is a schema, whose absence states something its empty
schema may not, is read as left out: `additionalProperties: null` writes no catch-all and leaves
an `unevaluatedProperties` beside it live, `contentSchema: null` writes no `Encoding.Schema`, and a
`null` `not`, `if`, `then`, `else`, `contains`, `propertyNames`, `unevaluatedItems` or
`unevaluatedProperties` is kept nowhere. `items: null` lowers as an absent `items` does, leaving an
`unevaluatedItems` beside it live, and a `null` `items` or `additionalProperties` a node has no home
for is not kept for want of one ([`shape-applicator`](#shape-applicator)). Nothing is kept verbatim,
since a `null` means nothing a consumer could recover, and the lowering reports nothing of its own,
since reading it so loses nothing: the load phase reports each such `null` at the node
([`validation`](#validation)), an entry's as an error and a keyword's as the warning a field left
out draws, but for `items` beside a 3.0 `type: array`, whose absence
[`missing-array-items`](#missing-array-items) reports instead. One inside a value the IR keeps
verbatim whole, a `dependentSchemas` entry, stays in that value, since nothing reads it as a schema.

- Tests: `e2e.TestCompile_ANullWhereASchemaBelongsIsNoSchema`,
  `schema.TestNullSchema_AnEntryIsTheEmptySchemaAndAKeywordIsLeftOut`,
  `schemaast.TestSubschema_TruthTellsNoSchemaFromFalse`,
  `e2e.TestCompile_AValueWhereASchemaBelongsThatIsNoMappingIsNoSchema`

### `null-keywords`

A `null` written for a keyword of a Schema Object is read as that keyword left out, whatever the
keyword and whatever node the schema lowers to, as [`null-schema`](#null-schema) reads one whose
value is a schema: no keyword admits it, so it states nothing, and the schema lowers exactly as it
does with the key removed. A `null` bound draws no `openapi/invalid-numeric-literal`, `type: null`
declares no type, unlike `type: "null"`, and nothing is kept verbatim for want of a home. `const`,
`default` and `example` hold an instance, of which `null` is one, so a `null` there is that value
([`enum-const`](#enum-const), [`nullable`](#nullable)), as an `enum` member is. A keyword of no
vocabulary has no type to break and is kept with the `null` it wrote, as
[`unknown-keys`](#unknown-keys) keeps any value. An empty dependency map is read the same way
([`validation-only`](#validation-only)). The load phase reports each such `null` at the node
as the warning a field left out draws ([`validation`](#validation)); the lowering reports nothing
of its own, since reading it so loses nothing. A `null` on a key no dialect defines is a value,
so another conjunct of the node giving that key another value writes it otherwise
([`allof-inline-residue`](#allof-inline-residue)).

A keyword written at the value JSON Schema or OpenAPI equates with its absence, in a dialect
defining it, says nothing: `readOnly`, `writeOnly`, `deprecated` and `uniqueItems` `false`
(Validation 2020-12 §9.3, §9.4), `minLength`, `minItems` and `minProperties` `0`, `required: []`
where the dialect admits the empty list, as 3.0's and draft 4's do not, at 3.0 `nullable: false`
and a boolean `exclusiveMinimum` or `exclusiveMaximum` `false`, and `pattern: ""`, which matches
every string. It is read as the keyword left out wherever it is written, so the schema lowers as
it does with the key removed: `{type: string, minLength: 0}` is the `Scalar` holding no bound, and
nothing is kept or reported for it. Beside a `$ref` it is no conjunct, so
`{allOf: [{$ref: Obj}], nullable: false}` lowers as `{allOf: [{$ref: Obj}]}` does
([`allof-classification`](#allof-classification)); it writes nothing another conjunct agrees or
disagrees with ([`allof-inline-residue`](#allof-inline-residue)); and a member one declaration
bounds by such a value and another not at all folds as two bounding it by nothing do
([`allof-redeclared-property`](#allof-redeclared-property)). Any other value says something:
`format: ""` is an annotation whose value is collected, `additionalProperties: true` changes what
an unevaluated keyword beside it admits, and at 3.1 and 3.2 `nullable` is a key no dialect defines,
kept verbatim.

- Cases: `null-keywords`
- Codes: `openapi/invalid-numeric-literal`
- Tests: `e2e.TestCompile_ANullKeywordLowersAsTheKeywordLeftOut`,
  `e2e.TestCompile_ANullIdentifierLowersAsTheKeywordLeftOut`,
  `schemaast.TestSchema_KeyReadsANullKeywordAsLeftOut`,
  `schemaast.TestSchema_KeyTellsAValueEquatingToAbsence`,
  `schema.TestRefinement_AKeywordSayingNothingLowersAsLeftOut`,
  `schema.TestRestatedReferent_AnEntryRestatingTheReferentsKeywordSaysNothing`,
  `specrules.TestSchemaRules_ReadEachKeyAsTheLoweringDoes`,
  `e2e.TestAbsentValue_AnEmptyRequiredIsRefusedWhereTheDialectRequiresAnEntry`,
  `e2e.TestAbsentValue_AnyOtherValueSaysSomething`,
  `e2e.TestPendingKeeps_ANullOnAKeyNoDialectDefinesIsAValue`,
  `reftable.TestDynamicAnchor_ANullAnchorNamesNothing`,
  `specrules.TestCheck_NullIsReadAsAbsentWhereTheFieldIsOptional`,
  `e2e.TestCompile_ANullBeneathItsOwnNameLowersAsTheKeywordLeftOut`

### `null-alone`

A schema whose own keywords leave it no value but `null` lowers, at its own position, to a closed
`Enum` with no member, the empty value space ([the empty enum](../ir/enums.md#the-empty-enum)), and
the reference naming it admits `null` where the schema does ([`nullable`](#nullable)): a position
admitting `null` and nothing else is a nullable reference to that `Enum`, and one admitting nothing
is a reference to it that is not. Its own keywords leave it `null` alone where it writes no `$ref`,
`allOf`, `oneOf`, `anyOf`, `$dynamicRef` or `enum: []`, and it writes a `type` naming `null` and no
other type, as `type: "null"` and `type: ["null"]` do, an `enum` listing `null` and nothing else,
within the `Limits.MaxEnumMembers` past which an `enum` lowers to the top type, or a `const`. A
`type` of `null` alone decides over an `enum` beside it: listing `null`, the schema admits `null`
alone, and not listing it, nothing; either way the members the type excludes are kept verbatim,
under `openapi:enum` (`degraded_lowering`) where the schema lowers at its own position and in the
branch kept whole under its entry key where it is a union's null branch, each reported as an
`openapi/unsatisfiable-schema` warning at the member, and the `enum` kept at the schema's own
position draws an info `openapi/degraded-construct` saying the type decides over it. An `enum` and a
`const` lower so by [`enum-const`](#enum-const). A `type`
naming only `null`, with neither beside it, lowers so too, not to the top type behind a nullable
reference, which admits every value: `{anyOf: [{}, {type: "null"}]}` lowers to that, and a consumer
could not tell the two apart. The `Enum`'s `ValueType` is what the schema's `type` and `format`
select, as an enumeration's is, the top type where they select none, and no other conjunct of an
`allOf` narrows it, as none admits a value of a type it names: `{allOf: [{type: [string, 'null']},
{type: 'null'}]}` is the `Enum` `{type: 'null'}` is, written beside the `allOf` or on an entry, and
so is its 3.0 spelling with `enum: [null]`. A keyword the `Enum` has no
field for, such as `properties`, `items`, a `format` or a bound, is kept unread
([`shape-applicator`](#shape-applicator)) under `openapi:<keyword>` (`degraded_lowering`), with an
info `openapi/degraded-construct` at the schema, and the `type` draws nothing, an `Enum` with no
member typing no value. A schema writing a `$ref`, a union or an `allOf` admits what they say as
well as what its own keywords do, so it lowers as they decide: a `$ref` to a schema of `null` alone
names that schema's `Enum`, nullable as the reference reads it ([`ref-use-site`](#ref-use-site)),
and an `allOf` of one alone refines to it, as do conjuncts admitting null alone together
([`allof-refinement`](#allof-refinement)). A union's
branch of `null` alone, written in place, is that union's `null` rather than a variant
([`union-null-variant`](#union-null-variant)), so each spelling of `null` alone lowers to the one IR
wherever it is written.

- Cases: `null-alone`, `enum-null-member`, `null-only-union`
- Codes: `openapi/degraded-construct`, `openapi/unsatisfiable-schema`
- Tests: `schema.TestNullAlone_ReadsTheSchemasOwnKeywords`,
  `schema.TestNullAlone_IsTheWholeSchemasReading`,
  `schema.TestNullAnswerOf_ReadsASchemaOnce`,
  `schema.TestNullBranch_AnEnumPastTheMemberBudgetIsNoNullBranch`,
  `schema.TestLowerNullAlone_EveryPositionNamesAnEnumWithNoMember`,
  `schema.TestLowerNullAlone_IsToldFromTheTopType`,
  `schema.TestLowerNullAlone_KeepsWhatTheEnumCannotHold`,
  `schema.TestRefinement_ANullOnlyEntryIsTheNull`,
  `schema.TestNullIntersection_A30NullEntryLowersAsItsTwin`,
  `schema.TestEnum_ATypeOfNullAloneDecidesOverItsMembers`,
  `schema.TestNullAlone_ALiftedBranchKeepsTheMembersItsTypeExcludes`

## 7. Schemas: keywords beyond the shape

### `constraints`

`minimum`, `maximum` and `multipleOf` lower to `Min`, `Max` and `MultipleOf`, and `minLength`,
`maxLength` and `pattern` to `MinLength`, `MaxLength` and `Pattern` as written, in the `Constraints`
of the node the position owns (a `Scalar`, the `Union` a `oneOf` or `anyOf` lowers to, an `Enum`
or the `Union` of literals a mixed `enum` lowers to), or of its carrier, a `Property` or a `Parameter`, where it owns none; `minItems`, `maxItems` and `uniqueItems`
to the `List`'s, and a `Tuple`'s per [`tuples`](#tuples), or, where the position lowers to a
reference (a `$ref` site, a collapsed union or an expanded `$dynamicRef`), to the `Constraints`
of the alias or carrier it owns where the types the position admits include `array`, as does one on
an inline `allOf` entry ([`allof-inline-residue`](#allof-inline-residue)); and
`minProperties` and `maxProperties` per [`additional-properties`](#additional-properties). A bound
is read only where a type the position admits takes it, since JSON Schema applies each to
instances of one kind and lets any other through (JSON Schema Validation 2020-12 §6.2 to §6.5):
the numeric bounds, the exclusive ones among them, where it admits `integer` or `number`,
`minLength`, `maxLength` and `pattern` where it admits `string`, the collection bounds where it
admits `array`, and `minProperties` and `maxProperties` where it admits `object`; `boolean` and
`null` take none. A bound binds only the kind its node's value is
([constraints](../ir/constraints.md#constraints)): beside a string whose value is of another kind,
written as its text, a length and a `pattern`, beside a number written as text a numeric bound too,
and beside a number whose value is of another kind, an instant's seconds, a numeric bound, reach no
`Constraints`, each kept verbatim under `openapi:<keyword>` (`unimplemented`) with an info
`openapi/unmodeled-construct` on the node or carrier that wrote it ([`string-formats`](#string-formats),
[`numeric-formats`](#numeric-formats)). What the value is, is the settled node's, whichever
conjunct, `$ref` target or union branch writes the `type`, the `format` or the `contentEncoding` it
is read from, so every spelling places a bound as its flat one does:
`{allOf: [{type: integer, minimum: 0}, {format: unixtime}]}`, and `{$ref: U, minimum: 0}` where `U`
writes `{allOf: [{type: integer}, {format: unixtime}]}`, each keep the `minimum` as
`{type: integer, format: unixtime, minimum: 0}` does. A `Union` reads it per variant, each as it is
built, the branches a type beside the union conjoins with among them: beside
`{type: integer, oneOf: [{format: unixtime}, {format: int32}]}`, one variant of which is seconds, a
`minimum` is kept as beside the union of `{type: integer, format: unixtime}` and
`{type: integer, format: int32}`, and beside widths alone it is held. An `Enum`'s root is its `ValueType`, and a `Union` of
literals' each `Literal`'s, so what its members are, not the `format` beside them, decides:
`{type: string, format: date-time, enum: [abc], maxLength: 3}`, whose member is no instant, is an
`Enum` of `string` holding the length, a reference to it holds one beside it, and an enum an `allOf`
entry's `format` alone types as instants keeps one, as does a reference to it or a union branch
naming it, each read as the set's own node is. A value set beside a `$ref`, which keeps the `$ref`
verbatim, is bounded by what the `$ref` reaches too: its node, the `Enum` or the `Union` of literals,
and the members a union of value sets beside the rest admits, read the bounds of each schema a
`$ref` among the position's conjuncts lands on, and on along its chain of `$ref`s and the inline
entries of its `allOf`, as an inline entry's are read, so they intersect as the same bounds written
flat across `allOf` entries do. Of a kind the root holds, they reach its `Constraints`; one of text
of another kind is kept verbatim on it under `openapi:<keyword>` (`unimplemented`), with one info
`openapi/unmodeled-construct` at the position, where one schema alone writes it and the position's own
schema and inline entries do not, and otherwise stays with the `$ref`, as one two entries write
keeps each entry whole. What the reading of such a schema reports is its own node's. The walk reads
at most 256 schemas; one past that stops it, with an info `openapi/degraded-construct` at the
position, as the reading of a refinement's conjuncts cut there is reported. The types a position
admits are those its node lowers from: the kinds its own `type` declares and the members of its
`enum` or `const` have, that every schema it names admits too: what its `$ref` lands on, the
keywords beside each `$ref` of the chain read with it, each `allOf` entry, a `oneOf` or `anyOf`,
which admits what any of its branches does, a branch of null alone, written with a `type` or not,
admitting none a bound applies to ([`union-null-variant`](#union-null-variant)), and the target a
`$dynamicRef` or `$recursiveRef` names ([`dynamic-ref`](#dynamic-ref)), read through as many of
those as the named schemas write, from the source and never from what has been lowered, once a
compile, so no answer turns on the order schemas are declared in or on how many the read takes in.
Where that leaves every kind, it admits the kinds the schema's shape keywords speak of under the
kind-inference policy, as it lowers to them ([`shape-applicator`](#shape-applicator)). A read
meeting a cycle of `$ref`s, `allOf` entries or dynamic references, or a `$ref` landing on no schema,
whichever schema of it is read first, leaves the position's own `type` to decide. A schema declaring
no `type` and naming none excludes nothing, so it reads every bound; one declaring `null` alone
reads none, its `Enum` with no member keeping them ([`null-alone`](#null-alone)), and so does one
whose own and named types share no kind. A bound no type the position admits takes reaches no
`Constraints`, the carrier's included, and is kept verbatim under `openapi:<keyword>`
(`degraded_lowering`) with an info `openapi/degraded-construct` naming what the position lowered to:
on the node it owns, on an alias hoisted where it lowered to a shared node or a reference, or on the
carrier of a reference. A type array's variants each take their own type's, where the position
admits it ([`type-arrays`](#type-arrays)). Each named schema is read in its own document, an inline
one at its own pointer, so a dynamic reference names what it does where that schema is lowered. A
bound is read off the raw node, never the parser's `float64`, so its `DecimalLiteral` keeps every digit the
literal wrote ([`values`](#values)), a quoted one as the decimal it spells; one that is no decimal
literal a `DecimalLiteral` holds is dropped with an `openapi/invalid-numeric-literal` error at the keyword.
Exclusive bounds follow the schema's dialect ([`dialect-keywords`](#dialect-keywords)). In 3.0's,
and in JSON Schema draft 4's, the boolean modifies the bound beside it: `true` moves that bound to
`ExclusiveMin` or `ExclusiveMax` and clears `Min` or `Max`, so a 3.0 document and its 3.1
translation lower alike, `false` states nothing, and `true` with no bound beside it bounds nothing
and is kept verbatim under `openapi:exclusiveMinimum` or `openapi:exclusiveMaximum`
(`degraded_lowering`) with an `openapi/degraded-construct` warning. In 2020-12's, the dialect 3.1
and 3.2 name, the keyword is a bound of its own, kept beside `Min`/`Max` when both are declared, a
field apiece and no `Unmodeled` entry ([constraints](../ir/constraints.md)). The other dialect's
form (a boolean in 2020-12's, a number in 3.0's or draft 4's) is dropped with an
`openapi/invalid-exclusive-bound` error at the keyword. Both errors are the rule table's, made with
the rows of each schema's dialect, at every schema its [`validation`](#validation) check reads,
which judges these keywords as the lowering reads them rather than by their shape: one under `not`,
`if` or `propertyNames`, or beside an `enum`, is reported as one the lowering reads, and an aliased
value once. A bound beside a `oneOf` or an `anyOf` lowering to a `Union` of its entries
([`union`](#union)), or on an `allOf` entry folding there, is that `Union`'s: no variant can hold
it, each being its branch's node, which every use of the branch shares. A bound has one home: the
node its position owns, else the carrier, which holds one only where its position owns no node, over
a reference or a primitive every use shares, else a node hoisted there ([one
home](../ir/annotations.md#one-structural-home-per-declaration)). A property, a parameter or a
header whose position owns its node holds none of its bounds, which a `$ref` naming that position
reads on the node alone; one naming a position that owns none, a shared primitive's, reads a
`Scalar` hoisted there holding them, while the carrier keeps its own. The node's kind decides what
it holds, whatever the position admits: a `Model` or a `Map` the property counts alone, as its
instances are objects, a `List` or a `Tuple` the collection bounds, and a `Union` those its variants
take, or its variants where the position builds them, a type list's ([`type-arrays`](#type-arrays))
or a distributed union's, each those of the kinds it admits, its branch's within the rest's
([`union-beside-structure`](#union-beside-structure)), and an `Enum` those of the kinds of the
values it lists, closed or open, as does the `Union` of literals a mixed `enum` lowers to
([enums](../ir/enums.md#bounds)), its position's own beside an `allOf` and an inline entry's folding
there among them, since a closed enum's bound can refuse a member it lists. A bound its kind does
not take, and one beside a `Literal`, which holds none, is kept verbatim on the node under
`openapi:<keyword>` (`degraded_lowering`), once, with an info `openapi/degraded-construct` naming
the node it lowered to, as [`shape-applicator`](#shape-applicator) keeps a collection bound on an
object ([unions](../ir/unions.md#bounds-beside-a-union)), and one an inline `allOf` entry writes
there is kept under its own key, reported at the entry
([`allof-inline-residue`](#allof-inline-residue)). A collection bound beside a reference that
`Constraints` cannot state, a count that does not fit in 64 bits, is kept the same way, while a
`uniqueItems` of `false` says nothing ([`null-keywords`](#null-keywords)). A count, `minLength`,
`maxLength`, `minItems`, `maxItems`, `minProperties` or `maxProperties`, is a non-negative integer
with no upper limit, and its field holds one up to 2^63−1: one past that, at any node, carrier or
`allOf` entry, reaches no field and is kept verbatim under `openapi:<keyword>` (`degraded_lowering`)
with an info `openapi/degraded-construct` saying so where it is written, and on an entry it parts no
other ([`allof-inline-residue`](#allof-inline-residue)), but for one past what a `DecimalLiteral` holds,
which reaches the IR in no form ([`verbatim-preservation`](#verbatim-preservation)). Where several
conjuncts of one position, its schema and the entries folding into it, give one such keyword, the one
binding the others is chosen, the smallest maximum or the largest minimum, compared exactly however
large, the first of one value written twice, with one report. Two declarations of one field are not
such conjuncts: each keeps its own where it is written, and their fold compares the two entries as it
does any kept under `Unmodeled` ([`allof-redeclared-property`](#allof-redeclared-property)), so of
two such counts the later declaration's is kept and the other is reported and kept with its
declaration. A count literal that is no non-negative integer is the rule table's to report
([`validation`](#validation)) and reaches no field, nor is it kept. A number carried as text holds
no bound ([`string-formats`](#string-formats)). A `$ref` landing on no schema with a bound beside
it, or as the one entry of an `allOf` with a bound beside the `allOf`, cuts nothing: the position
lowers as the same schema without the `$ref` does, its own `type` deciding the node that holds the
bound, and keeps the `$ref` verbatim ([`allof-refinement`](#allof-refinement)).

- Cases: `constraints`, `numeric-precision`, `ref-chain-conjunction`, `ref-collection-bounds`,
  `reference-bounds`, `enum-bounds`
- Codes: `openapi/invalid-numeric-literal`, `openapi/invalid-exclusive-bound`,
  `openapi/degraded-construct`, `openapi/unmodeled-construct`
- Tests: `schema.TestConstraints_ABoundIsReadWhereItsTypeTakesIt`,
  `schema.TestBoundRoot_EverySpellingPlacesABoundAsTheFlatOneDoes`,
  `schema.TestBoundRoot_ABoundBesideAUnionBindsEachVariantsRoot`,
  `schema.TestBoundRoot_AReferencedSetReadsTheFormatItsConjunctsWrite`,
  `schema.TestBoundRoot_AnEnumsRootIsItsValueType`,
  `schema.TestBoundRoot_AReferencedValueSetIsReadByItsNodesType`,
  `e2e.TestValueAdmission_AValueSetsTextBoundJudgesItsTextMembers`,
  `schema.TestRefBounds_AValueSetHoldsTheBoundsItsRefsReach`,
  `schema.TestRefBounds_ATextBoundReachesTheEnumWhereOneConjunctWritesIt`,
  `schema.TestRefBounds_AWalkPastItsBoundIsReported`,
  `schema.TestConstraints_SeveralBoundsATypeCannotTakeDrawOneReport`,
  `schema.TestConstraints_APositionDeclaringNoTypeReadsEveryBound`,
  `schema.TestConstraints_APositionOfNullAloneReadsNoBound`,
  `schema.TestConstraints_AReferenceOutcomeReadsByTheTypesItNames`,
  `schema.TestConstraints_ABoundIsReadByTheTypesItsSchemaNames`,
  `schema.TestConstraints_ABoundBesideARefIn30IsKeptAsIn31`,
  `schema.TestConstraints_ABoundANamedTypeTakesIsRead`,
  `schema.TestConstraints_ATypeBesideANamedSchemaStillNarrowsTheRead`,
  `schema.TestConstraints_AUnionIsReadByWhatItsBranchesAdmit`,
  `schema.TestConstraints_AnEntryBoundIsReadByTheTypesItsSchemaNames`,
  `schema.TestAllOf_ACompositionReadsBoundsByTheTypesItComposes`,
  `schema.TestAllOf_AnEmptyConjunctionKeepsEveryBound`,
  `schema.TestUnion_ADistributedBodyReadsBoundsByTheTypesItComposes`,
  `e2e.TestVariantBounds_AVariantHoldsOnlyTheBoundsItsBranchTakes`,
  `e2e.TestVariantBounds_ABoundOfAKindNoBranchTakesIsNotLostToTheVariants`,
  `e2e.TestVariantBounds_ABoundNoVariantTakesIsKeptOnceOnTheUnion`,
  `schema.TestConstraints_AReadOfAnySizeKeepsTheBoundInEitherOrder`,
  `schema.TestConstraints_AnExpandedReferenceIsNamedByItsKeyword`,
  `schema.TestConstraints_ABoundIsReadTheSameInEitherDeclarationOrder`,
  `schema.TestWritesBound_FindsABoundOnTheSchemaOrAnInlineEntry`,
  `schema.TestConstraints_ABoundBesideAUnionItsTypeExcludesIsKept`,
  `schema.TestAllOf_ABoundBesideAnEntrysOwnRefIsThePositions`,
  `schema.TestConstraints_ATypeListReadsWhatThePositionAdmits`,
  `schema.TestConstraints_ANamedSchemasDynamicReferenceIsReadThrough`,
  `schema.TestConstraints_AnInlineEntryIsReadAtItsOwnPointer`,
  `schema.TestBoundKinds_ReadsEachShapeWhole`,
  `schema.TestBoundKinds_ACycleLeavesTheOwnTypeToDecide`,
  `e2e.TestCompile_ABoundBesideAValueSetOfOtherKindsIsKeptNotPlaced`,
  `e2e.TestCompile_ABoundBesideAnInferredObjectIsKeptOnItsHome`,
  `e2e.TestCompile_ABoundBesideAWideAllOfOfStringsIsDecidedAtEverySize`,
  `e2e.TestCompile_AnAllOfCycleBesideABoundIsReadAlikeFromEveryEntry`,
  `operation.TestParams_ABoundBesideAReferenceIsReadByItsNamedType`,
  `e2e.TestConstraints_ANamedTypeIsReadInItsOwnDocument`,
  `schema.TestConstraints_ABoundAListKeepsIsKeptOnce`,
  `schema.TestConstraints_ACarrierOwningItsNodeHoldsNoBound`,
  `e2e.TestCompile_APropertyOverANodeOfItsOwnHoldsNoBoundThatNodeHolds`,
  `e2e.TestCompile_AParameterOverANodeOfItsOwnHoldsNoBoundThatNodeHolds`,
  `e2e.TestCompile_AHeaderOverANodeOfItsOwnHoldsNoBoundThatNodeHolds`,
  `e2e.TestCompile_AReferenceNamingAPropertyReadsTheNodeHoldingItsBound`,
  `e2e.TestCompile_AReferenceNamingASharedPrimitivePropertyReadsANodeHoistedThere`,
  `e2e.TestCompile_ACarrierOverAReferenceOrASharedPrimitiveKeepsItsBound`,
  `e2e.TestCompile_ABoundBesideAReferenceToAModelIsHeldOnce`,
  `e2e.TestCompile_ABoundOfAnotherKindIsKeptOnItsHomeAndBreaksNoInvariant`,
  `e2e.TestCorpus_NoCarrierRestatesABoundItsOwnNodeHolds`,
  `schema.TestFlattenedAllOfEntries_ABoundTheComposedModelCannotTakeKeepsItsEntry`,
  `schema.TestConstraints_ABoundBesideAValueSetOrAUnionHasOneHome`,
  `schema.TestConstraints_AReferenceLandingOnAPropertyReadsItsNode`,
  `e2e.TestStringConstUnion_ABoundBesideTheSetFoldsIntoTheEnum`,
  `schema.TestConstraints_ACountATypeCannotTakeIsKeptUnread`,
  `schema.TestConstraints_AModifierATypeCannotTakeIsKeptUnread`,
  `schema.TestKeywordAppliesTo_ReadsEveryValueBoundAndTheContentVocabularyByItsKind`,
  `schema.TestBoundsFor_ReadsEachBoundForTheKindsItAppliesTo`,
  `schema.TestDeclaredInstanceTypes_ReadsTheTypesASchemaDeclares`,
  `e2e.TestDialectShapes_AreReportedWhereverTheCheckReadsASchema`,
  `specrules.TestCheck_BoundsFollowTheSchemasRows`,
  `schema.TestConstraints_ExclusiveBoolean30`,
  `schema.TestConstraints_ExclusiveWrongDialectForm`,
  `schema.TestConstraints_LosslessNumericLiterals`,
  `schema.TestConstraints_ABoundPastTheExponentRangeIsRefused`,
  `schema.TestCollectionBound_BesideAReferenceReachesTheAlias`,
  `schema.TestCollectionBound_BesideAReferenceReachesTheCarrier`,
  `schema.TestCollectionBound_AReferenceKeepsWhatConstraintsCannotState`,
  `schema.TestCollectionBound_ACarrierLeavesItToTheNodeItsPositionOwns`,
  `schema.TestCollectionBound_ANodeOfAnotherShapeKeepsItVerbatim`,
  `schema.TestCollectionBound_IsReadByTheTypesItsSchemaNames`,
  `schema.TestCollectionBound_BesideAnExpandedDynamicRefReachesWhatThePositionOwns`,
  `operation.TestParams_CollectionBoundBesideARefReachesTheCarrier`,
  `schema.TestCollectionBound_ARefinementReachesWhatThePositionOwns`,
  `schema.TestRefinement_ACollectionBoundLandsAtEveryPosition`,
  `schema.TestConstraints_ACountNoFieldStatesIsKeptVerbatim`,
  `schema.TestConstraints_ACountTheLoadPhaseRefusesReachesNoField`,
  `schema.TestConstraints_ACountAVariantKeepsIsKeptOnce`,
  `schema.TestConstraints_AModifierBoundingNothingIsReportedOnce`,
  `schema.TestAllOf_ACountNoFieldStatesIsKeptInEitherOrder`,
  `schema.TestAllOf_TheBindingCountIsKeptInEveryOrder`,
  `schema.TestCompareCounts_OrdersLiteralsExactly`,
  `annotation.TestExactCount_StatesOnlyAnExactCount`,
  `specrules.TestShape_Admits`
- Status: partly built: two declarations of one field that each keep a bound go through the fold of
  [`allof-redeclared-property`](#allof-redeclared-property) (#1889). A bound left unread is reported
  at its position, with the other unread keywords, not at the keyword. A bound beside an enum a
  promotion opens, which bounds the values it does not list, is held in the `Enum`'s `Constraints`
  as a closed one's is.

### `validation-only`

JSON Schema's validation-only keywords are kept verbatim under `validation_only`
([boundaries](../ir/boundaries.md#validation-only-constructs)) on the node or carrier the
position owns, one entry per family: `not`, `dependentSchemas`, `dependentRequired` and
`propertyNames` each under `openapi:<keyword>`, at the keyword; and three families each folded into
one object, at the schema — `if`, `then` and `else` under `openapi:if-then-else`, `contains` with
`minContains` and `maxContains` under `openapi:contains`, and `unevaluatedProperties` with
`unevaluatedItems` under `openapi:unevaluated`, every form of each but one the node the position
lowered to types: an `unevaluatedProperties: false` it holds as a model's closure
([`additional-properties`](#additional-properties)), a `Model` closed after composition, or a
`Union` whose variants the schema builds itself, a type list's or a distributed union's
([`union-beside-structure`](#union-beside-structure)), one of them such a `Model`; an
`unevaluatedProperties` schema a `Model` holds as its catch-all; and an `unevaluatedItems` a `List`
or a `Tuple` holds as its elements past the prefix ([`tuples`](#tuples)). An unevaluated keyword is
typed only where every keyword its evaluation reaches that evaluates a location is one the IR
types: own `properties`, `patternProperties`, a catch-all, `items` and `prefixItems`, every schema
an `allOf` entry brings, inline or through a `$ref`, transitively, and a `oneOf` whose branches
require disjoint `const` or `enum` tags. One reaching an `if`, a `dependentSchemas`, a `contains`,
an `anyOf`, or a `oneOf` whose branches may overlap, a discriminator beside it or not, beside it or
in a schema a composition brings, is kept, closing no model, and that of a distributed union once,
on the `Union`. A dynamic reference it reaches is read through where it expands, as its `$ref` twin
is ([`dynamic-ref`](#dynamic-ref)), and one that does not, an `allOf` entry beside another conjunct
among them, is kept so too. An `unevaluatedProperties` schema is the catch-all only where nothing its
composition brings writes an `additionalProperties` or an `unevaluatedProperties`, nor, through a
`$ref`, a `patternProperties` or a closure after composition, each of which evaluates members the
catch-all would read beyond; an
inline entry's `patternProperties` are the model's own. An `unevaluatedItems` reached through an
`allOf` entry or a `$ref` is kept. Anywhere else,
on a scalar, an enum, a list, a `$ref` site's alias or carrier, a plain union, a model a `false`
`allOf` entry closed or the top type, that form is kept with the others, so a consumer finds the
family under one key whatever the position lowered to. In JSON Schema these two keywords apply
only to what no keyword beside them evaluates (2020-12 §11.2, §11.3), so one says nothing beside the
keyword that evaluates every location it could apply to: an `additionalProperties` of any value
beside `unevaluatedProperties`, and beside `unevaluatedItems` an `items` schema or, where the
dialect reads a list of `items` as a tuple ([`tuples`](#tuples)), the `additionalItems` written
beside the list. A keyword that says nothing is kept with that keyword, written just before it in
the entry's object: `{"additionalProperties": true, "unevaluatedProperties": false}`. The entry's
keywords are read as written in the schema at its position, beside the keywords the IR states there,
as what an unevaluated keyword applies to depends on what is written beside it; read so, the entry
means what the source means, nothing where the keyword says nothing, and needs no marker or reason
of another kind to tell the two apart. Read as a schema of its own it means something else:
`{"additionalProperties": false, "unevaluatedProperties": false}` alone refuses a property the
position's `properties` declare, and a live `{"unevaluatedProperties": false}` alone refuses every
property. The keyword the entry repeats beside one that says nothing is context: the IR holds it
already, typed where the node has a home for it and kept verbatim where it has none
([`shape-applicator`](#shape-applicator)), and read where it was written it repeats a keyword
already there. `prefixItems`, `contains`, `properties` and `patternProperties` evaluate only what
they match and leave the keyword live, and an entry holding only unevaluated keywords holds live
ones. One an `allOf` entry writes stays with the entry kept whole, whatever its form
([`allof-inline-residue`](#allof-inline-residue)), since at the position it would exempt what the
other conjuncts evaluate. A keyword whose value is the empty collection JSON Schema equates with its
absence states nothing, and is read as the keyword left out, as [`null-keywords`](#null-keywords)
reads a `null`: nothing is typed, kept or reported for it, and the schema lowers as it does with the
key removed. `dependentSchemas`, `dependentRequired` and a draft's `dependencies` are read so when
written as a mapping with no entry, at every position, an inline `allOf` entry writing only one
included, which says nothing for the position and is no conjunct another entry's keyword disagrees
with. Where the dialect defines no `dependencies`, an empty one is an unknown keyword like any other
([`unknown-keys`](#unknown-keys)), as `definitions` is, and kept whatever it holds. A keyword
holding a schema, `not`, `if`, `then`, `else`, `propertyNames`, `contains` and the unevaluated
keywords, states something when it holds `{}`, the schema every instance satisfies, and is kept.
Every dialect reads both keywords as 2020-12 does. In a schema read in JSON Schema draft 4, 6 or 7
([`dialect-keywords`](#dialect-keywords)), `dependencies`, which 2019-09 split into
`dependentSchemas` and `dependentRequired`, is kept the same way under `openapi:dependencies`, and
elsewhere is an unknown keyword ([`unknown-keys`](#unknown-keys)). Each entry is reported as an info
`openapi/validation-only-keyword` at the schema that wrote it, an `openapi:unevaluated` one holding
a keyword that says nothing, naming it and the keyword beside which it says nothing. A position a
kept keyword's `$ref` lands on is lowered all the same, recorded in `UnmodeledEntry.Targets`, and
kept live across post-settlement pruning
([`unreferenced-anonymous-types`](#unreferenced-anonymous-types)), and so is each position a chain
of them passes, an alias keeping what it writes beside its `$ref`: the compiler reserves every
position a reachable schema `$ref` lands on, hop by hop, starting from positions visited or kept
verbatim by lowering, without reserving targets reached only from unreferenced `$defs` tables or
unreferenced reusable components. A discriminator within a kept keyword has its values read in the
same way ([`discriminator`](#discriminator)).

- Cases: `negation-not`, `dependent-required`, `schema-drafts`, `maps`, `tuples-prefixitems`,
  `unevaluated-at-every-outcome`, `kept-ref-landings`
- Codes: `openapi/validation-only-keyword`
- Tests: `unmodeled.TestValidationOnlyAt_KeepsEveryKeywordOfTheFamily`,
  `schema.TestUnevaluated_ACatchAllReadsTheMembersTheCompositionLeaves`,
  `e2e.TestUnevaluated_AnUntypedEvaluatorKeepsTheKeyword`,
  `e2e.TestUnevaluated_AKeywordSayingNothingOrComposedScopeIsKeptAsAtTheBase`,
  `e2e.TestOlderDrafts_DependenciesAreValidationOnly`,
  `e2e.TestEntryDialect_ADraftsDependenciesIsKeptAsFlat`,
  `schema.TestLower_ValidationOnlyKeywords`,
  `unmodeled.TestValidationOnlyAt_AnUnconvertibleKeywordIsReportedNotKept`,
  `unmodeled.TestUnevaluatedRaw_KeepsAKeywordSayingNothingBesideWhatLeavesItSo`,
  `unmodeled.TestValidationOnlyAt_AnUnevaluatedKeywordSayingNothingNamesWhatLeavesItSo`,
  `unmodeled.TestValidationOnlyAt_AttributesAnEntrySayingNothingByItsUnevaluatedKeyword`,
  `schema.TestClosureTyped_EveryOutcomeKeepsWhatItDoesNotType`,
  `schema.TestClosureTyped_ReadsAlikeInEitherEntryOrder`,
  `schema.TestFlattenedAllOfEntries_AnUnevaluatedKeywordStaysWithItsEntry`,
  `schema.TestUse_ADraftsTupleRestLeavesUnevaluatedItemsSayingNothing`,
  `unmodeled.TestWritesEmptyDependencyMap_TellsAnEmptyMapFromAnEntry`,
  `schemaast.TestKey_DefinedTellsAKeywordTheRowsDefine`,
  `e2e.TestEmptyDependencyMap_IsTheKeywordLeftOut`,
  `e2e.TestEmptyDependencyMap_AnEntryWritingOnlyOneSaysNothing`

### `dynamic-ref`

A dynamic reference is resolved per reference site by compiler expansion, to a reference to the type
it names, reported as an info `openapi/dynamic-ref-expanded` at the keyword, since what the source
wrote as dynamic is now a fixed target. A `$dynamicRef` is first resolved against the base of the
schema resource it is written in, as a `$ref` is (JSON Schema 2020-12 §8.2.3.2), and is dynamic only
where that lands on a fragment a `$dynamicAnchor` created, so the anchor it names dynamically is one
the resource it names declares. Anywhere else it is the `$ref` it spells: a pointer, a plain name an
`$anchor` declares, another document, a name declared nowhere in the resource it names. It then
lowers and binds as that `$ref` does, through [`references`](#references), at every position, the
lowering asking the binding table whether a schema is a reference site rather than the model
whether it writes a `$ref`. It reports nothing where it resolves and `openapi/unresolved-ref` where
it does not, worded with its own keyword, a loop through it being an `openapi/cyclic-ref`
([`reference-cycles`](#reference-cycles)); one resolving nowhere lowers the top type, keeping
nothing. A name declared more than once in the resource it
names, one of those declarations a `$dynamicAnchor`, and one a merge past
[`references`](#references)' bound may hide the declaration of, are not shown to be `$ref`s, and
are read as dynamic. What makes the expansion possible is that a
document's set of `$dynamicAnchor` declarations is fixed before evaluation: a name declared exactly
once, in the reference's own resource, is the only match any dynamic scope containing a match can
hold, so it *is* the outermost matching anchor whatever path evaluation took. The anchor may lie at
any position a `$ref` can name: a component, a `$defs` entry, a property, an `items` schema, a
response's inline schema, the component keyed `""`, or a draft's `definitions` entry, which the
reference lands on as a `$ref` naming the anchor would, so the schema there is built and validated
as one a `$ref` reaches. A reference naming the anchor by a URI that puts it in another resource,
an `$id` between the two, is irreducible.

JSON Schema 2019-09's `$recursiveRef` is read the same way in a schema whose dialect defines it
([`dialect-keywords`](#dialect-keywords)), as the reference to the unnamed anchor of a resource.
2019-09 defines it only for the value `#`, which resolves as a `$ref` of `#` does at its site: to
the root of the resource it is written in. Where that root declares no `$recursiveAnchor` of `true`,
`false` being the default, the reference reads as the `$ref` it spells and expands to the root. Where
it declares one, the target is the outermost schema of the dynamic scope declaring one too, which is
that root on every path where no other schema resource holding a declaration of
`$recursiveAnchor: true`, in any document the compile reads, reaches the root's, and the reference
expands to it then. A resource reaches each one nested directly in it and each one a reference site
in it lands in, a `$ref`, a `$dynamicRef` that is one, or a mapping value, and every resource those
reach; the walk is linear in resources and reference sites, each edge a step of the binding budget,
past which nothing is known and the reference is kept. A schema under no `$id` is in its
document's resource, whose root in an OpenAPI document is the OpenAPI Object, which holds no
schema, so its `$recursiveRef` is irreducible, as its `$ref: '#'` twin is unresolved, and the
message says that an identifier on the schema would make it the root. `$recursiveAnchor` is consumed
as a reference target, as `$dynamicAnchor` is. In a dialect defining neither keyword, each is an
unknown keyword ([`unknown-keys`](#unknown-keys)).

An expanded reference lowers to a `TypeRef` whose `Target` is the ID of the type at the position it
names, the one a `$ref` to that position resolves to: a named source component's, or the type that
position's pointer gives in its document's namespace ([identity](../ir/identity.md#across-documents)),
built once, from the declaration there, whichever reference asks for it first. No node is minted or
copied per use, so which reference or declaration lowers first decides nothing, and one at a
position no carrier holds, written alone or beside only keywords no node holds (`$anchor`,
`$comment`, `$defs`, `$dynamicAnchor`, a `nullable` in a 3.1 or 3.2 document, `definitions` under
draft-04, draft-06 or draft-07, `$recursiveAnchor` under 2019-09), is the type of the position it
names, as a `$ref` there would be, with no alias hoisted between, at `items`, `prefixItems`,
`additionalProperties`, a `oneOf` branch or a body. Its `Nullable` is what the keywords beside the
reference admit, as beside a `$ref`, so a `nullable` beside it stays on the reference, and what its
target admits is read through it as through that `$ref` ([`nullable`](#nullable)). A `$ref`, or a
`$dynamicRef` naming a JSON pointer, whose one other keyword is `definitions` under draft-04,
draft-06 or draft-07 or `$recursiveAnchor` under 2019-09 lowers to its target the same way at those
positions and at an `allOf` entry, and a component written so over an object is the `Model` whose
`Base` is its target that a component writing an annotation beside the `$ref` is, where it was a
`Scalar` with that `Base`: its own ID changes kind.

A reference is irreducible — and is then kept verbatim under `openapi:$dynamicRef` or
`openapi:$recursiveRef` (`degraded_lowering`) with an info `openapi/degraded-construct` at it naming
which case it was — when a `$dynamicRef`'s name is declared more than once in its document (the
target is back under the evaluation path's control), or is declared in another document alone; when
a `$recursiveRef`'s value is not `#`, or another resource declaring `$recursiveAnchor: true`
reaches its target's; when its value is not a string at all; when a
resource boundary lies between it and its anchor as above; when no schema could be built where it
names; when expanding it would close a cycle of aliases (a `$ref` cycle is refused outright for the
same reason, and expansion must not mint one the refusal cannot see); or when it is co-declared with
a `$ref`, a `oneOf`/`anyOf`, a shape of its own, or one of `items`/`prefixItems`/`required` — an
expansion takes its target whole, so it has nowhere to put a sibling applicator.

A dynamic reference is read against the declarations of the document it is written in, by this
same rule, so one in another document expands to the type lowered where that document declares its
target, in that document's namespace, never to a source anchor of that name, unless a schema
resource of another document declaring the same name reaches the resource of that declaration, by
the reach the `$recursiveRef` above reads: that resource is then in the dynamic scope, and the
outermost one declaring the name wins, so the target depends on the evaluation path and the
reference is kept. A name one document alone declares needs no walk; each name several documents
declare costs one walk of the resources, held by the binding budget, so n such names over n
resources cost n² steps, past which nothing is known and every reference resting on one is kept.
What a reference resolved to where no position of its document places it reads no anchors, so a
dynamic reference in it is kept.

Anchors are the identifiers [`references`](#references) reads, where it reads them, so one in an
example or an extension declares nothing, and one read through a YAML alias or a merge key is a
declaration where it is placed, so an anchor reached only by an alias still makes its name a
duplicate. A resource boundary is read the same way, so a property named `$id` is none. A document
read short of the whole, by the budget or by a merge past
[`references`](#references)' bound, may hide a second declaration, and a merge past it may hide an
`$id`, so a reference resting on either is kept, since an undercount is what would turn
"irreducible" into a confident expansion; the warning that reports the bound says so. A keyword
written beside a reference that expands is read as one beside a `$ref` is
([`shape-applicator`](#shape-applicator)).

- Cases: `dynamic-ref`, `keywords-at-every-outcome`
- Codes: `openapi/dynamic-ref-expanded`, `openapi/degraded-construct`, `openapi/unresolved-ref`,
  `openapi/cyclic-ref`
- Tests: `schema.TestDynamicRef_IrreducibleIsKeptAndSaysWhy`,
  `e2e.TestKeywordScope_ALoneDynamicRefEntryExpandsInPlace`,
  `e2e.TestKeywordScope_ARefNamingAnEntryReadsTheEntryAlone`,
  `schema.TestDynamicRef_AnExpandedReferenceAloneHoistsNoAlias`,
  `schema.TestDynamicRef_NamingNoDynamicAnchorIsTheRefItSpells`,
  `schema.TestDynamicRef_AnAnchorOnlyAnotherDocumentDeclaresIsKept`,
  `reftable.TestBind_ReadsADynamicRefAsTheRefItSpellsUnlessItNamesADynamicAnchor`,
  `reftable.TestBind_ReadsADynamicRefIntoAnotherDocumentOnceItIsRead`,
  `reftable.TestBind_ReadsADynamicRefAMergeMayHideTheAnchorOfAsDynamic`,
  `e2e.TestCompile_ADynamicRefNamingNoDynamicAnchorReadsAsTheRefItSpells`,
  `e2e.TestCompile_AStaticDynamicRefLowersAsItsRefTwinAtEveryPosition`,
  `e2e.TestCompile_ADynamicRefResolvingNowhereIsAnUnresolvedRef`,
  `e2e.TestCompile_ATwoMemberCycleThroughADynamicRefIsACyclicRef`,
  `e2e.TestCompile_AnAliasLoopAnExpansionClosesKeepsTheReference`,
  `reftable.TestRecursiveAnchor_AResourceAnotherAnchoredOneReachesIsReached`,
  `reftable.TestRecursiveAnchor_AWalkTheBudgetCutsKnowsNothing`,
  `reftable.TestBind_TheRecursiveReachGrowsLinearly`,
  `e2e.TestCompile_ARecursiveRefNoOtherAnchoredResourceReachesExpands`,
  `e2e.TestCompile_ARecursiveRefAnotherAnchoredResourceReachesIsKept`,
  `e2e.TestCompile_ARecursiveRefAnotherDocumentsAnchoredResourceReachesIsKept`,
  `e2e.TestCompile_ARecursiveRefInAResourceNestedInAnAnchoredOneIsKept`,
  `schema.TestDynamicRef_AnAnchorAnotherDocumentsResourceReachesIsKept`,
  `reftable.TestTable_ANameSeveralDocumentsDeclareIsWalkedOncePerName`,
  `reftable.TestTable_ANameTheBudgetCutsTheWalkOfIsNotKnown`,
  `e2e.TestCompile_ADynamicRefAnotherDocumentsResourceReachesIsKept`,
  `e2e.TestCompile_ADynamicRefNoOtherDocumentDeclaresTheNameExpands`,
  `e2e.TestCompile_ADynamicRefNamesTooManyForTheReachWalkAreKept`,
  `schema.TestDynamicRef_ExpandsAgainstTheDocumentItIsWrittenIn`,
  `schema.TestDynamicRef_ExpandsToAnyPositionARefNames`,
  `schema.TestDynamicRef_ExpandsWithinOneResource`,
  `schema.TestDynamicRef_ExpandsToAnAnchorOnlyADraftPlaces`,
  `schema.TestResolvesAt_AnswersAsResolvePointerDoes`,
  `schema.TestRecursiveRef_ExpandsWhereItsTargetIsStatic`,
  `schema.TestRecursiveRef_IsAKeywordOnlyWhereItsDialectDefinesIt`,
  `schema.TestRecursiveRef_LandsOnTheRootOfItsResource`,
  `schema.TestSameResource_SaysWhyTwoPositionsMayLieInTwo`,
  `reftable.TestLandDynamic_LandsWhereTheRefItSpellsWould`,
  `e2e.TestOlderDrafts_ARecursiveRefExpandsWhereItsTargetIsStatic`,
  `e2e.TestOlderDrafts_ARecursiveRefReadsAsItsDynamicTwin`,
  `e2e.TestOlderDrafts_ARecursiveRefReadsItsDocumentsAnchorsOnce`,
  `reftable.TestDynamicAnchor_CountsWhatADocumentDeclares`,
  `reftable.TestDynamicAnchor_SaysWhenTheCountProvesNothing`,
  `reftable.TestRecursiveAnchor_CountsWhatADocumentDeclares`,
  `reftable.TestResource_NamesTheRootOfAPositionsResource`,
  `e2e.TestNullAnswer_AnExpandedDynamicRefReadsItsTargetsNull`

### `content-vocabulary`

The content vocabulary is modelled, not preserved. All three keywords share one home, so a position
keeps them all or lowers them all: `contentEncoding` to `Encoding.Name`, `contentMediaType` to
`Encoding.MediaType`, and `contentSchema` to `Encoding.Schema`
([constraints](../ir/constraints.md)) on the scalar a `string` position lowers to, the one type the
vocabulary applies to (JSON Schema Validation 2020-12 §8.2), or a type array's `string` variant
([`type-arrays`](#type-arrays)). `contentSchema`'s value is a schema and lowers like one — hoisted
at its own source pointer and referenced by ID — rather than riding along as a payload a consumer
would have to re-parse. Where the position lowers to a shape with no `Encoding` field, or to one
whose type is no `string`, such as a number's `Scalar` hoisted for its format, all three stay
verbatim under `unimplemented`, each under `openapi:<keyword>` and each reported as an info
`openapi/degraded-construct` at it ([boundaries](../ir/boundaries.md#validation-only-constructs)).
A `contentEncoding` on a string writing no format names what the string already is, the encoded
text, so its `Encoding` names no `WireType` ([encodings](../ir/constraints.md#encodings)). The
vocabulary's keyword scope is any conjunct, so the `Scalar` an `allOf`'s conjunct builds reads it
off whichever conjunct writes it, `contentEncoding` alone and `contentMediaType` with the
`contentSchema` it qualifies, one group, as written flat ([`allof-refinement`](#allof-refinement)).
Beside a `$ref` to a scalar rooted at `string` or `bytes`, in either spelling, the three lower as a
format selecting no primitive does there ([`allof-refinement`](#allof-refinement)): the position is
a `Scalar` over the reference carrying the `Encoding`, keeping nothing. Over a chain carrying an
`Encoding` of another name the position is the use of the reference, keeping each keyword under
`degraded_lowering` with one info at the position, worded as for a kept `format`, as the node is a
`Scalar`. Beside a `$ref` to a scalar whose value is read from the text, an instant, a date, a time,
a duration, a `uuid`, a `uri` or a number written as its text, a `contentEncoding` of another name
makes the string that encoding's text, as written flat ([`string-formats`](#string-formats)): the
conjunct writing it is chosen, so the position is a `Scalar` over `string` under the encoding, and
the `$ref` is kept as a passed-over one is, under `openapi:$ref`, `degraded_lowering`, with one info
at the entry writing it, or at the position where it is written beside the keyword. Without a
`contentEncoding`, the flat spelling keeping the primitive, the vocabulary restricts such a
reference as it does a `string`'s. Beside a `$ref` the vocabulary is read as written flat wherever
it is written: `contentEncoding` on one conjunct and `contentMediaType` with `contentSchema` on
another, or on the target or a node on its chain, build one `Encoding`, the conjuncts' before the
chain's, and a chain's `Encoding` naming no encoding, a media type alone, is none of another name.
Kept beside a target carrying another encoding, an entry's keyword is reported as a kept `format`
is.

- Cases: `content-vocabulary`
- Codes: `openapi/degraded-construct`
- Tests: `schema.TestContentVocabulary_LowersToEncoding`,
  `e2e.TestKeywordScope_TheContentVocabularyBesideARefToAStringRestrictsIt`,
  `e2e.TestContentEncoding_BesideAReferenceToATextReadScalarLowersAsItsFlatTwin`,
  `schema.TestBesideRef_AContentEncodingBesideATextRootIsTheEncodedString`,
  `schema.TestBesideRef_ContentIsReadAcrossConjunctsAndTheTargetChain`,
  `schema.TestContentVocabulary_KeptWhereNoEncodingHolds`,
  `schema.TestContentVocabulary_ANumberTakesNone`,
  `schema.TestLower_ATypeArraysContentIsTheStringVariants`

### `dialect-keywords`

`$id`, `$schema` and `$vocabulary` identify and configure a JSON Schema *resource*. The IR
identifies every type by a synthetic ID derived from its source pointer rather than by `$id`
([identity](../ir/identity.md)), and describes one API surface rather than a resource graph,
so it has no dialect axis and none is coming: each is kept verbatim under `openapi:<keyword>`
(`out_of_scope`), with an info `openapi/degraded-construct` at it. `$id` is read besides, as the
identifier and base URI a `$ref` resolves against where [`references`](#references) reads one, and
it stops a `$dynamicRef` expanding across it ([`dynamic-ref`](#dynamic-ref)); a reference to it
lowers to the schema's type, whose ID its pointer gives, so nothing of the identifier reaches the IR
beyond the verbatim copy. A document's `jsonSchemaDialect`, the default `$schema` of its schemas, is
kept on the Document the same way.

`$schema` and `jsonSchemaDialect` are read besides for the dialect a schema is read in, as OpenAPI
3.1 has them choose it. A schema of a 3.1 or 3.2 document is read in the dialect the `$schema` of
the innermost schema resource root holding it names, itself included: a Schema Object no other
Schema Object holds, the root of a document that is no OpenAPI document, which holds every schema in
it, or a schema whose identifier roots a resource of its own ([`references`](#references)), as JSON
Schema lets an embedded resource name its dialect. Else it is read in its document's
`jsonSchemaDialect`, and else in its minor's own, the OAS dialect. A `$schema` on any other schema
chooses nothing, since JSON Schema writes one at a resource's root, and an `$id` naming its own
document roots no resource. A 3.0 document defines neither keyword, so its schemas are read in 3.0's
dialect whatever either names. The rule table has rows for each dialect named here by the id its
meta-schema declares, with or without a trailing empty fragment. The OAS dialect,
`https://spec.openapis.org/oas/3.1/dialect/base`, and JSON Schema 2020-12,
`https://json-schema.org/draft/2020-12/schema`, read as the minor's own keywords, and the OAS
dialect is also named by each dated id its meta-schema is published under:
`https://spec.openapis.org/oas/3.1/dialect/2024-10-25` and `2024-11-10`, and
`https://spec.openapis.org/oas/3.2/dialect/2025-09-17` and `2026-02-26`, as OpenAPI lets tooling
support values of `$schema` besides. JSON Schema 2019-09,
`https://json-schema.org/draft/2019-09/schema`, draft 7, `http://json-schema.org/draft-07/schema#`,
draft 6, `http://json-schema.org/draft-06/schema#`, and draft 4,
`http://json-schema.org/draft-04/schema#`, have keyword rows of their own, and a draft the rules it
states of them, such as draft 4's `required` holding an entry, beside the Schema Object's. A dialect
changes the keywords alone: the fields OpenAPI adds to a Schema Object, such as `discriminator` and
`xml`, and the rules it states of one stay the minor's. A reading the rows decide follows the
schema's: draft 4
spells an exclusive bound as a boolean modifying the bound beside it ([`constraints`](#constraints)),
the drafts before 2020-12 a tuple as a list of `items` ([`tuples`](#tuples)), those before 2019-09
`dependencies` ([`validation-only`](#validation-only)) and an identifier naming a fragment alone
([`references`](#references)), draft 4 the identifier as `id`, and drafts 4, 6 and 7 ignore the
keywords beside a `$ref` ([`later-version-construct`](#later-version-construct)). A schema naming
any other dialect by an absolute URI, an earlier draft or one of the author's, is read in its
minor's own, with an `openapi/unsupported-schema-dialect` warning at the `$schema` or the `jsonSchemaDialect`
naming it. A value no absolute URI names chooses nothing, as though it were not written, and draws
no such warning: the rule table reports it where it judges it ([`validation`](#validation)), which
in a document a reference reaches is only what the reference reaches
([`openapi-versions`](#openapi-versions)). A schema is read in the dialect of where it is, so a node
an alias places under two roots is read in each one's at each, by the folding of an `allOf`, the
reading of a body as a file and the rule table's check too. A schema only a reference reaches, where
no grammar reads one, an extension's content or raw YAML a document of another kind holds, is a root
too where it writes a `$schema` naming a dialect and no other such schema holds it, which the set
of them decides and no order of reading does; what it holds is read in its dialect from there, and
no identifier in it declares anything ([`references`](#references)).

A keyword a schema writes has one of four outcomes, each taken from the rows of the dialect the
schema is read in, never from its version or its name alone:

1. The rows define it: it is read as its row says, and a value the row refuses is the rule table's
   finding ([`validation`](#validation)), an error for a wrong shape.
2. The rows do not define it and the dialect the compiler reads natively does, JSON Schema 2020-12,
   or for a 3.0 schema 3.1's rows: it is read as that dialect reads it, and reported once at its key
   as an `openapi/later-version-construct` warning
   ([`later-version-construct`](#later-version-construct)), which names the three such keywords
   left unread.
3. Only an earlier draft defines it, such as `definitions`, `dependencies`, `additionalItems`, `id`,
   `$recursiveRef` or `$recursiveAnchor` outside the drafts defining them, or no dialect does: it is
   kept verbatim as [`unknown-keys`](#unknown-keys) keeps any keyword the schema model does not name,
   with no native reading to apply. Guessing which draft an author meant would be a heuristic, where the document
   has a declared way to ask for it, naming the draft by `$schema` or `jsonSchemaDialect`, and JSON
   Schema has an unknown keyword ignored (2019-09 §4.3.1) or read as an annotation (2020-12
   §4.3.1). A JSON pointer `$ref` into such a keyword's value still resolves, read as a schema.
4. The rows define it and give it no effect where it is written: it is read by its declared effect,
   and warned of, as a 3.0 `nullable` with no `type` beside it is ([`nullable`](#nullable)), and a
   keyword beside a `$ref` that a draft ignores ([`later-version-construct`](#later-version-construct)).

The second outcome and the third differ on purpose: the later reading loses least, since a consumer
can set a warned keyword aside but cannot rebuild a lowering from a verbatim copy.

`$comment` is dropped outright — 2020-12 §8.3 forbids presenting it to end users, so no emitter may
see it. `$dynamicAnchor` is consumed as a reference target rather than carried as content — it is
what lets a `$dynamicRef` expand ([`dynamic-ref`](#dynamic-ref)), and a `$ref` naming it reads it as
an `$anchor` — and so is 2019-09's `$recursiveAnchor`, where the schema's dialect defines it.
`$anchor` is consumed the same way: a `$ref` naming one that [`references`](#references) reads
resolves to the schema declaring it.

- Cases: `dialect-keywords`, `schema-dialects`
- Codes: `openapi/degraded-construct`, `openapi/unsupported-schema-dialect`
- Tests: `schema.TestDialectKeywords_KeptOutOfScope`, `docmeta.TestMeta_JSONSchemaDialectIsKept`,
  `e2e.TestDocumentDialect_ASchemaIsReadInTheDialectItsRootNames`,
  `e2e.TestDocumentDialect_AParameterReadsItsSchemasDialect`,
  `e2e.TestDocumentDialect_AReferenceReadsWhatItNamesInItsRootsDialect`,
  `e2e.TestDocumentDialect_ADocumentOfSchemasNamesItsDialectAtItsRoot`,
  `e2e.TestDocumentDialect_ADialectWithNoRowsIsReadAsTheMinorsOwn`,
  `e2e.TestDocumentDialect_AValueNamingNoDialectChoosesNothing`,
  `e2e.TestDocumentDialect_ASchemaIsReadInItsOwnDocumentsDialect`,
  `e2e.TestOlderDrafts_AnAliasedNodeIsReadInTheDialectOfEachPlaceByEveryReader`,
  `specrules.TestSchemaRules_ADialectNamesItsKeywordsAlone`,
  `reftable.TestDialectRoots_ASchemaNoOtherHoldsNamesItsDialect`,
  `load.TestReadDialects_GovernsWhatEachRootHoldsAndWarnsOfWhatItCannotRead`,
  `load.TestReadDialects_GivesAnotherDocumentsOwnRowsToWhatNoRootHolds`,
  `e2e.TestCompile_ASchemaOnlyARefReachesReadsItsOwnDialect`,
  `e2e.TestCompile_ASchemaAnotherLandingHoldsIsNotADialectRoot`

### `vocabulary-coverage`

Every keyword of the JSON Schema 2020-12 vocabularies reaches the compiled IR, lowered by a rule of
this document or kept verbatim, its presence and its value both, with four exceptions that change
nothing by design: `$comment`, which the specification forbids surfacing; `$defs`, whose members
lower where a `$ref` reaches them; and `$dynamicAnchor` and `$anchor`, each consumed as a reference
target rather than carried as content ([`dialect-keywords`](#dialect-keywords)). The keyword lists
of [boundaries](../ir/boundaries.md#validation-only-constructs) and of this section are held to that
rather than merely asserted: `TestCases_CoverTheRuleTable` holds the schema cases to every keyword
of the rule table at each version, and `openapicases.TestCore_EveryKeywordIsCarriedEverywhere`
compiles, for each keyword at each position the cases write a schema and in each spelling they write
it in (merged into the schema it is said of, beside a `$ref` to that schema, beside an `allOf` of
the `$ref`, on an entry of the `allOf` after the `$ref`, on such an entry nested one `allOf`
deeper, and beside the `$ref` on the `allOf`'s one entry), three documents: the keyword absent, written with one value, written with a second.
It requires the absent form to differ from the first and the first from the second, and an exception
to equal the absent form, its justification written beside the keyword; where the target writes the
keyword itself, there is no absent form, and the two values are compared alone. So are the values of
`$ref` and `$dynamicRef` in effect: each names components the absent form does not write, and
differs from it by them, so one dropped is found as a value discarded. A keyword that stops
being carried at any one position or in any one spelling fails there rather than waiting for a
reader to notice, and a finding that remains is listed in the package's `testdata/presence.txt`
with its reason, which names the open issue it is filed under. The test asks this of the core cases,
which the gate runs; `make test-openapi-cases` asks it of every case, an entry written before the `$ref` and a
second keyword written with the first among them, and fails on what the baselines, `testdata/full`
among them, do not explain. The guarantee is a floor rather than an inventory: it compares one pair
of values per keyword, so a lowering that carried one value and dropped another would still pass. It
compares compiled documents with each other and never with the value written, so a value read
wrongly in every spelling, a bound one wider than written, passes too. A dependency map with no
entry is no value in that sense but the keyword left out ([`validation-only`](#validation-only)). A
keyword kept verbatim keeps its `$ref`s as written, and the positions they land on are lowered
([`validation-only`](#validation-only)).

- Tests: `e2e.TestCases_CoverTheRuleTable`, `openapicases.TestCore_EveryKeywordIsCarriedEverywhere`,
  `schema.TestReserveNodesAtReferenceTargets_BuildsNothingTwice`,
  `schema.TestReserveNodesAtReferenceTargets_LowersWhatNothingElseReached`,
  `e2e.TestCompile_KeptRefLandingsAreLoweredOnceInEitherOrder`

## 8. Paths and operations

### `path-keys`

A Paths Object key lowers to `HTTPBinding.URITemplate` as written, less a fragment: from the first
`#` outside a template expression, or the first after a `?`, the key names a fragment, which no
request sends (RFC 3986 §3.5). The template is the key before it, and each operation the path
mounts keeps the fragment, the text after the `#`, on its HTTP binding as `openapi:fragment`, of
reason `degraded_lowering`, at the key's pointer. The operation's ID and the name hint of one with
no `operationId` read the whole key, so operations a document declares on one route under keys
that differ only in a fragment keep names of their own, while grouping by path prefix
([`path-prefix-groups`](#path-prefix-groups)) reads the template. A path operation whose method and
template, each expression's name aside, another path operation sends too has
`HTTPBinding.SharedRoute` set; a webhook's and a callback's operation are sent by the API to no
route a client sends. A key that breaks OpenAPI's path templating rules,
those of 3.2.0 §4.8.2 read at every version — no leading `/`, a character a path admits only
percent-encoded, a brace outside a template expression, an expression used twice, an empty segment,
a query, or a fragment — lowers as declared but for the fragment, and is reported as one
`openapi/invalid-path-key` warning at its path item, naming each rule the key breaks and nothing in
a fragment. That every template expression has a path parameter, in the path item or in each of its
operations, that every path parameter names an expression of the key less its fragment, and that no
two templated paths differ only in their names is [`validation`](#validation)'s to report, as an
error.

- Cases: `http-binding`, `path-key-fragments`
- Codes: `openapi/invalid-path-key`
- Tests: `operation.TestPathKeys_MalformedKeyIsReportedOnce`,
  `operation.TestPathKeys_RulesAreNotVersionGated`,
  `operation.TestPathKeys_FragmentIsLeftOutOfTheTemplate`, `operation.TestPathKeyDefects`,
  `operation.TestPathRoute_SplitsAsTheRuleTableDoes`,
  `operation.TestSharedRoute_MarksEveryOperationSendingARouteAnotherSends`,
  `operation.TestRouteShape_LeavesOutEachExpressionsName`,
  `specrules.TestCheck_PathTemplatesAnswerToPathParameters`,
  `specrules.TestFragmentAt_SplitsAsTheLoweringDoes`

### `path-item-operations`

Every operation a path item declares — the fixed method fields, 3.2's `query`, and 3.2's
`additionalOperations` keyed by method — lowers to an `Operation` apiece, mounted at its own
pointer. An `additionalOperations` key is used verbatim as `HTTPBinding.Method`, since OpenAPI reads
a method name case-sensitively. A key that names no method, the empty string, lowers as declared and
is reported as an `openapi/invalid-method-key` warning at the operation it declares: the binding is
unusable, but dropping the entry would lose every operation it declares.

- Cases: `path-item-operations`, `later-version-constructs`
- Codes: `openapi/invalid-method-key`
- Tests: `operation.TestPathItem_EmptyAdditionalOperationsKeyReported`,
  `operation.TestPathItem_AdditionalOperationsLowerOnEveryRoute`,
  `operation.TestPathItem_AdditionalOperationsBindCallbacks`

### `operation-ids`

An `operationId` lowers to `Operation.Name`, as its `Source` and neutral `Canonical`
([`naming`](#naming)), while the `OperationID` is derived from the operation's mount pointer
([identity](../ir/identity.md)) and never from the `operationId`, so a repeated or renamed id
moves no ID. An operation with none, or with `""`, holds no id and is named by a hint of its method
and the route's key in neutral words — the path template, a webhook's name, a callback's expression,
or an `additionalOperations` key used as the method (`get_ping`, `post_new_pet`;
[http-binding](../ir/http-binding.md)). Uniqueness is judged once every operation has
lowered, across paths, webhooks and callbacks alike, and by declaration, so a finding does not move
with the order the document is lowered in. A second declaration writing an id already held is
reported as an `openapi/conflicting-operation-id` error at the pointer it is written at, naming the
first declaration, the declarations taken in pointer order; one declaration mounted more than once,
by a path item `$ref`, a YAML alias or a merge key, as an `openapi/duplicate-operation-id` warning
at each mount but the first, naming that mount. Every operation lowers whatever the answer, repeated
names included; the rule table ([`validation`](#validation)) states this rule and leaves it to this
one.

- Codes: `openapi/duplicate-operation-id`, `openapi/conflicting-operation-id`
- Tests: `operation.TestOperations_DuplicateOperationIDReported`,
  `operation.TestJudge_ReportsEveryDeclarationAndMountButTheFirst`,
  `operation.TestOperation_NoOperationIdHint`

### `path-item-servers`

A path item's `servers`, under `paths`, `webhooks` and a callback expression alike, and an
operation's own, lower as the document's do ([`servers`](#servers)): each server into
`Document.Servers`, registered once at the pointer of its Server Object in the document declaring
it, however many mounts reach it. An operation names its own servers on `Operation.Servers` and its
path item's where it declares none, since OpenAPI says the operation's override the path item's; one
that neither declares names none, and its service's apply ([servers](../ir/servers.md)), save to a
webhook's or a callback's operation, which inherits none
([servers](../ir/servers.md#inbound-operations)). An explicitly empty list, `servers: []`, declares
none, as an absent one does, and so overrides nothing above it: OpenAPI equates an empty list with
an absent one where it says what an empty list means, the document's, and an operation reading `[]`
as no server would have none to be sent to, so nothing is kept or reported, as for the document's.
A path item's list is registered even where every one of its operations overrides it. Two lists are
not: one a nearer layer of a mount overrides, which [`path-item-ref-fields`](#path-item-ref-fields)
reports rather than lowers, and one written by a component path item no reference reaches, kept
whole with that component ([`unreferenced-components`](#unreferenced-components)). A path item that
mounts no operation registers its servers too, named by nothing, and keeps what else it writes on
the service instead, or on the declaring operation's HTTP binding for a callback expression: its
`x-*` names and undeclared keys under `openapi:pathItem/<item pointer>/<key>`, its summary and
description as [`path-item-docs`](#path-item-docs) says, and its parameters as
[`parameters`](#parameters) says. The item's pointer is in every key, since one carrier holds every
such item, and a component item two paths mount is kept once per mount. It is reported as one
`openapi/degraded-construct` warning at the mount's use site, in the document writing it, saying
what any of its layers kept: the mount for a path or a webhook, and the expression's key in its
Callback Object for a callback expression, whose mount a `$ref`'d callback or parent addresses
nowhere.

- Cases: `webhooks`, `callbacks`, `path-item-ref-siblings`
- Codes: `openapi/degraded-construct`
- Tests: `operation.TestOperations_PathItemServersNamedOnEveryRoute`,
  `operation.TestOperations_OwnServersOverrideThePathItems`,
  `operation.TestOperations_ServersEachLevelAlone`,
  `operation.TestOperations_AnEmptyServersListOverridesNothing`,
  `operation.TestOperations_InboundOperationsNameOnlyTheServersTheyState`,
  `operation.TestPathItem_WithNoOperationIsReportedAtItsUseSite`,
  `operation.TestPathItemRefSiblings_UnmountedSaysOnceWhatEveryLayerKept`,
  `servers.TestRegistry_DeclaredOneDeclarationLowersOnce`,
  `operation.TestPathItem_WithNoOperationKeepsWhatItWroteOnTheService`,
  `operation.TestPathItem_WithNoOperationKeepsEachMountApart`

### `path-item-docs`

A path item's own `summary` and `description`, at the same three mounts, lower to the `PathDocs`
of each HTTP binding of each operation it mounts ([http-binding](../ir/http-binding.md#path-documentation)),
with nothing reported, rather than merged into the operation's `Docs`: `ir.Docs` holds the
operation's own pair, and a path item's documents the path, so merging would need a precedence rule
and would attach documentation the operation's author never wrote, an inference invariant 6 places
in policy. Each keyword is read where the nearest layer of a `$ref`'d path item declares it
([`path-item-ref-fields`](#path-item-ref-fields)). A path item that mounts no operation has no
binding to hold the pair, so it keeps it where it keeps what else it writes
([`path-item-servers`](#path-item-servers)), with the item's pointer in the scope, under
`openapi:pathItem/<item pointer>/summary` and `openapi:pathItem/<item pointer>/description`, since
one carrier holds every such item; the warning announcing that item covers them, so they draw no
finding of their own.

- Cases: `path-item-docs`, `path-item-ref-siblings`
- Tests: `operation.TestPathItem_DocsKeptOnEveryRoute`, `operation.TestPathItem_DocsAddNoMarker`,
  `operation.TestPathItem_DocsKeepApartFromAnOperationsOwnKeys`,
  `operation.TestPathItem_KeepsWhatItDeclaresOncePerMount`,
  `operation.TestPathItem_WithNoOperationKeepsItsDocs`,
  `operation.TestPathItemRefSiblings_UnmountedCollisionKeepsTheUseSite`

### `path-item-ref-fields`

OpenAPI allows a Path Item Object to write fields beside its `$ref`, and leaves them undefined only
where both sides declare one field. They lower as a layer of their own, at their own pointers: a
mount reads the fields beside each `$ref` of its chain, nearest the use site first, and then the
item the chain ends at. The nearer layer keeps every method or `additionalOperations` key,
`summary`, `description`, `servers`, `x-*` name, undeclared key and item-level `(name, in)`
parameter both declare, and the collision is reported as an `openapi/path-item-ref-collision`
warning at the nearer declaration rather than merged, so no construct is attributed to a declaration
that did not write it. The mount lists its operations in the order one item holding them all would.
A pointer through a path item `$ref` reads by the mount's rule: a token naming a field written
beside the `$ref` reads that field, at its own pointer, the layer the mount keeps, and any other
reads on in the item the `$ref`'s chain ends at, so a pointer and a mount read one mapping alike
whichever reference, schema `$ref` or reference object, writes it. A `#/$defs/...` pointer written
in those fields reads its definition there by the same rule. An item another document holds is
declared where that document declares it, and a finding names its positions by the reference. The
fields beside a `$ref` are lowered at every position the bindings' table lands a path item on, in
the source or another document and under an `x-*` key alike, declared where they are written.

- Cases: `path-item-ref-siblings`
- Codes: `openapi/path-item-ref-collision`
- Tests: `operation.TestPathItemRefSiblings_CollisionIsLoudAndUseSiteWins`,
  `operation.TestPathItemRefSiblings_AReferenceIntoTheFieldsBesideARefReadsThem`,
  `operation.TestPathItemRefSiblings_APointerIntoTheFieldsTakesWhatTheyDeclare`,
  `operation.TestPathItemRefSiblings_APointerBesideTheRefReadsTheFieldsInEitherOrder`,
  `operation.TestPathItemRefSiblings_ADefsPointerBesideARefReadsItsOwnDefinitions`,
  `e2e.TestReferenceObjects_AFieldBesideAPathItemRefIsReadWhereItIsWritten`,
  `operation.TestPathItemRefSiblings_FieldsAnotherDocumentWritesAreModelled`,
  `operation.TestPathItemRefSiblings_FieldsAtAnyLandingAreModelled`,
  `operation.TestPathItemRefSiblings_AForeignReferentKeepsItsOwnPositions`,
  `e2e.TestCompile_FieldsBesideAPathItemRefAtAnyLandingAreMounted`,
  `e2e.TestCompile_ALongChainOfLandingsMountsEachOnesFields`,
  `e2e.TestCompile_FieldsBesideAForeignPathItemRefAreMounted`,
  `e2e.TestExternalContent_FieldsBesideAPathItemRefItWritesAreLowered`

### `tag-groups`

Tags lower to the Document's `TagDef`s, and the operations they name to the service's groups. Two
facts decide which group an operation lands in, and both are declared rather than inferred. The
group comes from the operation's first *navigational* tag, not simply its first: OpenAPI 3.2 gives a
tag a `kind`, and the only kind that groups is the registry's navigational value (`nav`), with a tag
that declares no kind — as a 3.0 or 3.1 tag does — navigational too. Any other declared kind is
skipped, whether or not the registry names it; reading a section out of an unregistered string would
be an inference (invariant 6), and nothing is reported because the document loses nothing —
`TagDef.Kind` records the kind verbatim and `Operation.Tags` keeps every membership. An operation
whose every tag is non-navigational falls to the same default group an operation with no tags
reaches, rather than being filed under a tag that does not group.

A tag's declared `parent` (3.2) nests its group under the parent's, one level per declared ancestor,
so `Service.Groups` reads as the section tree the document describes. A parent that is not itself a
declared navigational tag ends the walk there, and the group stays top-level. Where declared parents
form a cycle, the tags on it nest under none of one another while a tag declaring one of them as its
parent still nests under it. A tag name declared twice nests as its first declaration says. Each of
the three breaks a MUST of 3.2, and the rule table reports it as an error
([`validation`](#validation)): a parent naming no tag, a parent cycle, at each tag on it, and a
repeated name, at the repeat, naming the first. Group and sibling order stay first-seen from the
operations, with a missing ancestor created immediately before its first descendant, so a document
that declares no parents groups exactly as it would were parents never read.

A webhook's operation is filed in the synthesized `webhooks` group ([`webhooks`](#webhooks)) and a
callback's in the group of the operation declaring it ([`callbacks`](#callbacks)), whatever tags
either states, under this strategy and every other: each is a request the API sends, filed by the
route mounting it, and `Operation.Tags` keeps its tags. Filing a callback by its own tags was
weighed and rejected: one stating none, as callback operations commonly do, would land in the
untagged group, apart from the operation whose exchange supplies its URL.

An operation's `tags` are the groups it is a member of, so `Operation.Tags` keeps a tag the list
writes again once, at its first occurrence, comparing tags as the text written, and the repeat is
reported as an `openapi/repeated-entry` warning where it is written, naming the first. A blank tag
is a tag like any other.


A tag object's own keys are kept on its `TagDef`, its vendor extensions and undeclared keys unscoped
and its `externalDocs` object's under `openapi:externalDocs/`. A group a declared tag forms takes the
vendor extensions of the tag's first declaration in its own `Unmodeled`, as it takes its docs, and a
stability tier they state fills the group's `Stability`, recorded in its `Inferred`
([`extension-promotion`](#extension-promotion)). The tier is read through the group and nowhere
else: an operation the tag files states none, and a mapped key on a tag that forms no group fills
nothing and is reported as an info `openapi/unpromoted-extension` at the key. A deprecation a tag's
keys state, and each member they write, fill nothing either, a group holding no `Deprecation`, so
each key read into one is reported the same way, once, whether the tag forms a group or not.

- Cases: `tags-grouping`, `tags-grouping-32`, `group-identity`, `repeated-tags-and-scopes`
- Codes: `openapi/repeated-entry`, `openapi/unpromoted-extension`
- Tests: `operation.TestGrouping_ACallbackGoesWithItsParentWhateverItsTags`, `operation.TestGroups_ARepeatedTagNameTakesItsFirstDeclaration`,
  `operation.TestGroups_ADeprecationOnATagIsReported`, `promotion.TestUnheldDeprecation_ReportsEachKeyStatingOne`, `e2e.TestCarriedKeys_ATagKeepsItsKeysAndItsGroupTakesTheTier`, `e2e.TestTags_KeysOnTheTagAndTierOnItsGroupEndToEnd`,
  `operation.TestGrouping_ParentCycleNestsNoMemberUnderAnother`,
  `operation.TestGrouping_DanglingParentStaysTopLevel`,
  `operation.TestGrouping_SameNameDeclaredTwiceIsDeterministic`,
  `operation.TestGrouping_BadgeOnlyOperationFallsToDefault`, `specrules.TestCheck_TagParentsExist`,
  `specrules.TestCheck_DuplicatesAreFound`, `operation.TestOperation_ARepeatedTagIsKeptOnce`,
  `operation.TestOperation_ALongTagListFoldsAsAShortOne`

### `path-prefix-groups`

Under the `path-prefix` grouping strategy (`Options.Grouping`), each path operation is filed in one
group, named by the first non-empty segment of its path's URI template, the key less any fragment
and any query ([`path-keys`](#path-keys)), so `/users`, `/users/{id}` and `/users?role=admin` share
`users`, and `/?probe=1` files under the empty segment. The query is found as
[`path-keys`](#path-keys) finds it, so a `?` inside a template expression begins none, and
`/{a?b}/users` files under `{a?b}`; `URITemplate` keeps the query. A segment that is a template
expression names its group as written, `/{tenant}/users` filing under `{tenant}`, and the root path,
whose segments are all empty, under the empty one. The group's ID is `operation-group/path-prefix/`
and the segment as one RFC 6901 token, the empty segment's `operation-group/path-prefix`
([identity](../ir/identity.md#operation-groups)); it is named by the segment, by a hint where the
segment is empty, and has no docs, and group order is first-seen from the operations. A path names
no resource, so the reading is policy (invariant 6), never the default: an operation it files lists
`group-path-prefix` in its `Provenance.Inferred`. A webhook's operation stays in the webhook group,
unmarked, and a callback's goes with the operation declaring it, marked as that one is
([`tag-groups`](#tag-groups)). Nothing is reported.

- Cases: `path-prefix-query`
- Tests: `operation.TestGrouping_PathPrefixGroupsAreIdentifiedByTheirSegment`,
  `operation.TestGrouping_ByPathPrefixInferred`, `operation.TestGrouping_PathPrefixRootPath`,
  `operation.TestSharedRoute_PathPrefixGroupsTheRoute`,
  `operation.TestGrouping_ACallbackGoesWithItsParentWhateverItsTags`,
  `operation.TestGroups_PathPrefixStopsAtTheQuery`,
  `operation.TestGroups_PathPrefixKeepsTheQueryInTheTemplate`,
  `operation.TestGroups_PathPrefixReadsAQuestionMarkInsideATemplateExpression`

### `extension-groups`

Under the `extension` grouping strategy (`Options.Grouping`), an operation's groups are read from a
vendor extension stating a *group path*, the nested sub-client an SDK generator files it under: a
group for each segment, each nested in the group its prefix names. OpenAPI gives an `x-` key no
meaning, so the reading is policy (invariant 6), never the default: an operation it files lists
`group-extension` in its `Provenance.Inferred`, and the extension stays in `Unmodeled` untouched
([`vendor-extensions`](#vendor-extensions)). `Options.GroupingExtension` names the key, by default
`x-fern-sdk-group-name`, read on the operation alone, where the conventions write it: a key its path
item writes is not read for the item's operations. A string is one path, its segments separated by
dots, so `zero-trust.devices.policies` nests three groups. Conventions disagree on a list: one
writes the segments of a single path, as `x-fern-sdk-group-name` does, another several paths, each a
group the operation belongs to, as `x-speakeasy-group` does. So a list's reading is named beside the
key, `segments` or `groups`, and is never taken from another key's: a key named without one is
refused, as is one without the key. Under `segments` each entry adds its own segments; under
`groups` the operation is filed under the first entry's path.

An operation can belong to further groups than the one it is filed in: each path after the first a
`groups` list names, and each an *alias* names. `GroupingExtension.Aliases` names the extension
listing an operation's aliases, by default `x-forge-aliases` beside the default key, and none beside
a key the caller names unless the caller names one: a list of objects, each stating a path under the
grouping key as that key's own value does, read under its list reading, so the default's entries
restate `x-fern-sdk-group-name` beside a method name of their own. An object stating no path names
none. Each such path gets its groups too, nested as the operation's own are and holding no
operation where none is filed there, so that a remount, which names a group by its ID
([shaping hints](../emitters/contract/shaping-hints.md)), names one the IR holds; placing the
operation there is the remount's, read from the kept extension, since an `Operation` sits in one
group. Nothing marks such a group `Inferred`: an `OperationGroup` has no provenance, and the
marker is on each operation the extension files, which a group holding none lacks. Leaving those
groups to the remount was weighed and rejected: an ID is opaque to a consumer
([identity](../ir/identity.md)), which could then neither name nor nest a group the IR does not hold.

So the aliases extension has two readers, which must name the same key: `GroupingExtension.Aliases`
(`--compiler-option grouping-aliases`), for the groups an alias names, and the key an
embedded-policy mapping reads into an operation's `AlsoMount` ([embedded
policy](../emitters/contract/embedded-policy.md)), for the mounts in them, which the mapping names
as `Unmodeled` holds it, `openapi:x-forge-aliases` for the default. A mapping has no default key, so
the two pair only where its configuration names the key this option reads. A mapping reading another
key can name a group the IR does not hold, a warning `emitters/unmatched-key` that mounts nothing
([a key that matches nothing](../emitters/write-integrate.md#a-key-that-matches-nothing)), and a
group made for a key no mapping reads is named by no mount.

A group's ID is `operation-group/extension/` and the path's segments, each an RFC 6901 token
([identity](../ir/identity.md#operation-groups)). It follows from the path alone and never from the
key, so a configuration can name a group, and a group nests in the one its prefix names whichever
operation is met first. A group is named by its segment, and has no docs, as no Tag Object describes
it; group and sibling order are first-seen from the operations, as under tags, an operation's own
groups before those its other paths name.

An operation whose key is absent, or holds empty text, an empty list or null, is grouped by
`GroupingExtension.Fallback`, tags by default or path prefix, and marked as that strategy marks it;
its aliases still name groups. So is one whose value names no path: one that is neither text nor a
list of text, or whose path has an empty segment (`a..b`, `.a`, a list holding `""`) or more than 16
segments. A list is judged whole, so under `groups` an entry after the first that names no path is
enough. That bound is over twice the deepest path the golden spec writes, and caps what a path's
groups weigh: each group's ID spells the path to it, so their IDs weigh half the path's depth times
its length. An aliases list names no path where it is anything but a list of objects, null or
empty, or where a path one of its objects states names none, and is judged whole too, so it names
no group. Each value naming no path is reported as an info `openapi/degraded-construct` at its key
in the operation's declaration, in whichever document declares it, so a path item two paths `$ref`
is reported once. A value that does not serialize is reported where any extension's is
([`vendor-extensions`](#vendor-extensions)), and not again. A webhook's operation stays in the
webhook group and a callback's in its parent's, whatever its keys state ([`tag-groups`](#tag-groups)),
and neither's keys name a group.

- Codes: `openapi/degraded-construct`
- Tests: `operation.TestGrouping_ByExtensionNestsAGroupPerSegment`,
  `operation.TestGrouping_ByExtensionReportsAValueStatingNoPath`,
  `operation.TestGrouping_ByExtensionFallsBackToPathPrefix`,
  `operation.TestGrouping_ByExtensionListOfGroupsMintsAGroupForEach`,
  `operation.TestGrouping_ByExtensionMintsAGroupForEachAlias`,
  `operation.TestGrouping_ByExtensionRemountsAreIndependentOfDeclarationOrder`,
  `operation.TestGrouping_ByExtensionReadsAReferencedPathItemWhereItIsDeclared`,
  `operation.TestGrouping_ByExtensionTreeIsIndependentOfDeclarationOrder`,
  `servicectx.TestGroupingExtension_PathsReadEachSpelling`,
  `servicectx.TestGroupingExtension_AliasPathsReadEachSpelling`, `e2e.TestGolden_ExtensionGroups`,
  `e2e.TestGroupingByExtension_ReportsInTheDocumentDeclaringTheOperation`,
  `openapi.TestCompile_GroupingExtensionDefaultsAndRefusals`,
  `openapi.TestCompile_GroupingAliasesFollowTheKeysTheyRestate`

## 9. Parameters

### `parameters`

An operation's own parameters, in order, and then those of its path item it does not override, in
order, lower to the operation's `Params`, an operation's parameter overriding a path item's of the
same `name` and `in`, a header's `name` compared in any case, as HTTP compares a field's name
(RFC 9110 §5.1), so `x-trace` overrides `X-Trace`, and so does a nearer layer's of a path item a
`$ref` composes. Each is placed on the HTTP binding at its location (`path`, `query`,
`querystring`, `header` or `cookie`) under its wire name, with its `style`, `explode` and
`allowReserved` ([http-binding](../ir/http-binding.md)). The `style` is the location's where the
parameter writes none, and the `explode` is as declared, left unset where the parameter writes none,
since its default depends on the style and filling it in would present the default as a
declaration. A parameter's ID is derived from the operation's mount pointer, its name and its
location ([identity](../ir/identity.md)). A list
repeating an earlier entry's `name` and `in`, its `$ref`s resolved and a header's `name` compared
in any case, which OpenAPI forbids, keeps every occurrence, the ID of each repeat of one spelling
ending in its occurrence number, so `x-trace` beside `X-Trace` keeps the ID each has alone, and is
reported as an `openapi/duplicate-parameter` error at the repeat, naming the first entry's spelling
where it differs. Every list the source writes is
checked, whether or not it lowers, a path item's a reference lands on where the source's grammar
reads none, such as under an `x-` key, among them, beside its `$ref` or not, once however many paths
mount it, and a list another document writes where it lowers or where a path item that mounts no
operation keeps it; the rule table
([`validation`](#validation)) states this rule and leaves it to this one. A path item that mounts
no operation has none to merge its parameters into, so it keeps each entry as written, a `$ref`
included, where it keeps what else it writes ([`path-item-servers`](#path-item-servers)), under
`openapi:pathItem/<item pointer>/parameters/<name>/<in>`, the path its ID would be derived from, a
repeat's ending in its occurrence number (`unimplemented`).

Each parameter list and servers list is checked once, where it is written, in whichever document:
the source's, and those of each path item and its operations a `$ref` reaches, raw YAML of the
source or a node of another document, each placed in that document's own entry however many
references reach it.

- Cases: `param-styles`, `param-style-matrix`, `param-identity`, `header-name-case`,
  `header-name-syntax`
- Codes: `openapi/duplicate-parameter`
- Tests: `operation.TestParams_ExplodeLowersAsDeclared`,
  `operation.TestParams_RepeatedNameAndLocationKeepsEveryParameter`,
  `operation.TestPathItem_WithNoOperationKeepsItsParameters`,
  `operation.TestPathItem_WithNoOperationNumbersARepeatedParameter`,
  `operation.TestPathItem_WithNoOperationReportsARepeatInAnotherDocument`,
  `operation.TestParams_AHeaderIsOneParameterInAnyCase`,
  `operation.TestPathItem_WithNoOperationKeysAHeaderRepeatedInAnyCase`,
  `ids.TestSlotOf_ComparesAHeadersNameInAnyCase`,
  `e2e.TestCompile_AParameterListRepeatingAnEntryIsReportedWhereverItIsWritten`,
  `e2e.TestCompile_ARepeatInAListTwoReferencesReachIsReportedOnce`,
  `e2e.TestCompile_AListAtAPathItemLandingIsCheckedForRepeats`,
  `e2e.TestCompile_AListAtAPathItemLandingInAnotherDocumentIsCheckedForRepeats`

### `content-parameters`

A parameter or header that states its type with `content` instead of `schema` lowers through one
media-type entry, which OpenAPI requires to be the only one: the lowest key as written where a
document declares more, so that no declaration order changes the type. Its schema is the type,
lowered as the `schema` spelling's is with the same constraints and `xml` hints, hoisted at
`<owner>/content/<key>/schema`, or the top type where the entry writes none, and the key as written
is the media type that serializes the value: `HTTPParamBinding.ContentType` on a parameter,
`Property.Encoding.MediaType` on a header, neither set by the `schema` spelling; a parameter's own
`Parameter.Encoding` is written only by [`http-date-inference`](#http-date-inference). Every other entry
lowers nothing and is kept whole on the Document under `openapi:<coordinate>`, its own pointer behind
a document's qualifier where it is not the source (`degraded_lowering`), once however many references
reach it: such an Unmodeled entry belongs to the declaration, which no node represents, and a
parameter or header lowers once per reference. Each is reported in one `openapi/degraded-construct`
warning at the `content` map, beside the `openapi/validation` error ([`validation`](#validation))
such a map draws, which names the lowest `unmodeled.MaxUnknownKeys` and counts the rest. The media
type serializes the value, so a parameter whose content entry is chosen states no style: its
binding's `Style` is the one it writes, and empty where it writes none, where the `schema` spelling
takes its location's default. A `style`, `explode` or `allowReserved` written beside `content`,
which OpenAPI applies to a value serialized through its schema (3.0.4: "For simpler scenarios, a
`schema` and `style` can describe the structure and syntax of the parameter"), has no effect there:
it lowers as declared and is an `openapi/inapplicable-location-keyword` warning at the key, a
header's `style` and `explode` alike ([`header-style`](#header-style)), and `in: querystring`'s are
[`querystring`](#querystring)'s alone, as 3.2 bars the three there. Where a location's own row also
holds, as for `allowReserved` at `in: path`, both are reported, each a different statement. What
else the chosen entry writes is kept: its `example` and `examples` follow the parameter's or
header's own in `Examples`, and the rest goes verbatim under `openapi:content/<key>/<field>`, the
key escaped as a pointer segment — its `x-*` extensions under `vendor_extension`; an undeclared key
under `out_of_scope`, with the `openapi/unknown-object-key` warning [`unknown-keys`](#unknown-keys)
gives it; and its `description` and the fields only a body Content models, `itemSchema`,
`itemEncoding`, `prefixEncoding` and `encoding`, under `unimplemented`, each with an info
`openapi/degraded-construct` at it. A `content` map with no entry chooses nothing: a `schema` beside
it applies, and the empty map is kept under `degraded_lowering` with an `openapi/degraded-construct`
warning. The converse, `schema` beside a non-empty `content`, is
[`competing-keywords`](#competing-keywords)'.

- Cases: `param-content-fields`, `header-content-schema`, `content-several-entries`
- Codes: `openapi/degraded-construct`, `openapi/inapplicable-location-keyword`
- Tests: `specrules.TestCheck_SerializationKeywordsBesideContent`,
  `operation.TestParameter_ContentStatesNoDefaultStyle`,
  `e2e.TestContentParameters_SerializationKeywordsAreReported`,
  `operation.TestParams_ContentStyleParameter`,
  `operation.TestPassedOverEntries_ReportsExtraMediaTypes`,
  `operation.TestPassedOverEntries_KeepsEveryEntryAndNamesTheLowest`,
  `operation.TestPassedOverEntries_KeepsOneCopyPerDeclaration`,
  `operation.TestChooseSingleContentEntry_DoesNotFollowDeclarationOrder`,
  `operation.TestParamContent_OwnAndMediaExamplesAreBothKept`
- Status: partly built: what a referenced parameter or header keeps is copied per reference (#1240).

### `allow-empty-value`

A parameter's `allowEmptyValue` lowers to its binding's `AllowEmptyValue`, `false` where it declares
none, as `allowReserved` lowers to `AllowReserved`. Written under a `style` whose empty value
OpenAPI's style table leaves _n/a_ — `spaceDelimited`, `pipeDelimited` or `deepObject` — where it
says the field SHALL be ignored, it still lowers as declared and is reported as an
`openapi/inapplicable-location-keyword` warning at the keyword, as an `allowReserved` its version
gives no effect is ([`allow-reserved-locations`](#allow-reserved-locations)). Written at any
location but `query`, which OpenAPI forbids, it is an `openapi/validation` error of the class
`forbidden-field` ([`validation`](#validation)).

- Cases: `param-styles`
- Codes: `openapi/inapplicable-location-keyword`
- Tests: `operation.TestParams_AllowEmptyValueLowers`,
  `operation.TestParams_AllowEmptyValueUnderAStyleThatCannotWriteOneIsReported`,
  `specrules.TestCheck_AllowEmptyValueWarnsUnderAStyleThatCannotWriteIt`

### `reserved-header-names`

A header parameter named `Accept`, `Content-Type` or `Authorization`, which OpenAPI says SHALL be
ignored because the protocol layer owns the name, is reported as an `openapi/reserved-header-name`
warning at its `name`, and the compiler drops nothing for the name: dropping declared content is
an emitter's call, not a compiler's, and the diagnostic lets an emitter suppress it. A `headers`
map of a Response Object or an Encoding Object reserves `Content-Type`, which each states
elsewhere, and an entry under it is reported the same way at the entry. Names compare in any case,
as HTTP compares field names. The rule table reports both ([`validation`](#validation)), wherever
the object is written, so a component nothing references is reported, and one many operations use
is reported once. The table runs before any lowering decides what becomes of the definition: an
operation may lower it, an operation's own parameter may override it ([`parameters`](#parameters)),
and it may be kept verbatim, as a component nothing references is
([`unreferenced-components`](#unreferenced-components)) and a path item mounting no operation keeps
its parameters ([`parameters`](#parameters)). So the message states the reservation and stops: it
says nothing of the definition's fate, nor that a later stage applies the rule.

- Codes: `openapi/reserved-header-name`
- Tests: `operation.TestParams_ReservedHeaderNamesAreReported`,
  `specrules.TestCheck_ReservedHeaderParameter`, `specrules.TestCheck_ReservedHeaderEntries`,
  `specrules.TestCheck_TheTableWordsAndGradesWhatItReports`,
  `e2e.TestReservedHeaderNames_ReportedOnceWhereverWritten`,
  `e2e.TestReservedHeaderNames_MessageHoldsWhereNothingLowers`,
  `e2e.TestReservedHeaderNames_MessageHoldsWhereAnOverriddenReferenceIsKept`,
  `e2e.TestUnknownKeys_ObjectsKeptWhole`

### `idempotency-inference`

The idempotency policy, `Options.IdempotencyInference` and the text option `idempotency-inference`
([`policies`](#policies)), reads an operation's idempotency token off the header its key travels
in. Its trigger is a header parameter named `Idempotency-Key`, compared without case, the field the
IETF HTTPAPI working group's Idempotency-Key draft defines for a caller's key; no other spelling is
read, as no other header carries a key on the golden spec or in 1,840 public OpenAPI 3 documents,
and the one other parameter the golden spec names for one, the query parameter `idemp_key` of
`POST /accounts/{account_id}/bulk/subscriptions`, abbreviates the name and describes nothing. An
operation bound by `POST`, `PUT`, `PATCH` or `DELETE`, the methods among OpenAPI's fixed fields that
RFC 9110 does not define as safe (§9.2.1), that states no idempotency of its own and binds exactly
one such header takes an `Idempotency` of the `idempotency_token` kind whose `TokenParam` names that
parameter ([operations](../ir/operations.md)), with no report, as the document leaves the field
unsaid. An operation a webhook or a callback declares takes its token too: the API sends that
request, and the key tells its receiver a delivery it has seen.

A safe method needs no key, and its binding already states what a token would, the plan reading the
operation as safe off it, so the document has spoken: `GET`, `HEAD`, `OPTIONS`, `TRACE` and `QUERY`
take no token and draw no report. Two cases match the trigger and decline it, each reported as an
info `openapi/ambiguous-idempotency` at the operation, saying why, the operation keeping the
idempotency it states, which is none: a method only an `additionalOperations` entry declares, whose
safety the compiler does not know, and two header parameters of that name, which can differ only in
case, a repeat the compiler reports as header names compare in any case ([`parameters`](#parameters)),
and so name no one token. On the golden spec it names the token of the 6 operations declaring
the header, 5 `POST` and a `PUT`, and reports none: 4 describe it as what makes a retry safe or keeps
a request from applying twice, and 2 as a client command key whose reuse for another request is
refused with a `409`, as a reused idempotency key is (spec @86556f6f).

- Cases: `idempotency-inference`
- Codes: `openapi/ambiguous-idempotency`
- Tests: `httpconventions.TestIdempotency_TheKeyHeaderIsTheToken`,
  `httpconventions.TestIdempotency_ReportsWhatItCannotSettle`,
  `httpconventions.TestIdempotency_DisabledReadsNoToken`,
  `openapi.TestDecodeOptions_TextReachesEveryField`,
  `e2e.TestConventions_DeclarationOrderChangesNothing`, `e2e.TestConventions_DisabledFillsNothing`

### `querystring`

3.2's `in: querystring` lowers to the `querystring` location, the parameter binding the whole query
string ([`content-parameters`](#content-parameters)). A `style`, `explode` or `allowReserved`
written there, which 3.2 forbids, lowers as declared and is reported as an
`openapi/invalid-location-keyword` warning at the keyword: the parameter's `content` states its
serialization, so the keyword has nothing left to qualify. A `schema` written there leaves the
parameter no content to bind the query string by, and is reported as an `openapi/validation` error,
of the class `forbidden-field` ([`validation`](#validation)). Each Parameter
Object is judged where it is written, whether anything lowers it or not.

- Cases: `param-querystring`, `querystring-forbidden-keywords`
- Codes: `openapi/invalid-location-keyword`, `openapi/validation`
- Tests: `specrules.TestCheck_QuerystringTakesOnlyContent`,
  `operation.TestParams_QueryStringDeclaredStyleIsKeptAndReported`

### `allow-reserved-locations`

An `allowReserved` its document's version gives no effect — at `path`, `header` or `cookie` before
3.2, which applies it to `in: query` alone, and at `header` or a `cookie` in `style: cookie` in 3.2,
which applies it wherever the value is percent-encoded — lowers as declared and is reported as an
`openapi/inapplicable-location-keyword` warning at the keyword, a code of its own since no MUST is
broken, once, where the parameter is written, whether anything lowers it or not.

- Cases: `param-allowreserved-locations`
- Codes: `openapi/inapplicable-location-keyword`
- Tests: `specrules.TestCheck_AllowReservedWarnsWhereItHasNoEffect`,
  `specrules.TestCheck_AllowReservedWordsWhereItAppliesAndWhereItDoesNot`

### `parameter-schema-keywords`

A parameter schema's `xml`, and its `readOnly` and `writeOnly`, are kept verbatim in the parameter's
`Unmodeled` (`unimplemented`), reported as an info `openapi/degraded-construct` at the keyword, since
`ir.Parameter` has no field for either. Everything a parameter's or a header's schema writes that the
carrier keeps is keyed beneath the schema's scope, `openapi:schema/<key>`, or
`openapi:content/<mt>/schema/<key>` for the schema of a chosen content entry, and the object's own
keys stay unscoped, so a parameter and its schema can each write one key and both are kept
([unmodeled](../ir/unmodeled.md#keys)). A model's property is its schema, and keeps its keys
unscoped. An entry another entry of the carrier holds whole is kept once: an `xml` object kept whole
holds its own extensions, and an `allOf` entry kept whole holds a `readOnly` read out of it, so
neither inner key is kept again, compared by provenance and value, never by the key's spelling;
a discriminator kept whole on a type holds its extensions the same way. A key the promotion policy
reads is the exception, kept beside what holds it at any scope: a promotion reads the kept entries,
and one read only inside another's value would fill no field, so an entry kept whole that writes
`x-sensitive` still redacts its carrier ([unmodeled](../ir/unmodeled.md#promotion)). The `xml` of
a schema that owns a node of its own stays on that node's `XMLHints` instead. A schema with no node
of its own keeps there too what any carrier keeps: the content vocabulary ([`content-vocabulary`](#content-vocabulary)), a `$dynamicRef` that
did not expand ([`dynamic-ref`](#dynamic-ref)) and a keyword nothing reads
([`unknown-keys`](#unknown-keys)).

- Cases: `param-xml-residue`
- Codes: `openapi/degraded-construct`
- Tests: `operation.TestParams_SchemaVisibilityKeptUnderUnmodeled`,
  `operation.TestParams_KeepWhatAnyCarrierKeeps`,
  `operation.TestParams_SchemaVisibilityKeptWhenTheSchemaOwnsANode`,
  `operation.TestParams_SchemaXMLHintsStayOnAnOwnedNode`,
  `operation.TestParameter_SchemaAndObjectSpellOneKey`, `e2e.TestUnknownKeys_ACarrierAndItsSchemaKeepOneKeyApart`,
  `unmodeled.TestUnder_KeysEachEntryBeneathTheScope`, `promotion.TestDropContained_KeepsWhatIsNotInside`,
  `promotion.TestDropContained_KeepsAKeyAPromotionReads`, `operation.TestPromotion_ReadsAKeyInABranchKeptWhole`,
  `operation.TestParameter_XMLKeptOnce`, `operation.TestParameter_BranchKeptOnce`,
  `schema.TestDiscriminator_KeptWholeOnce`

## 10. Request bodies and content

### `media-types`

Every media type of a `content` map lowers to one `Content` apiece, in source order and with none
chosen primary ([responses](../ir/responses.md)). `Content.MediaType` is the key as written
— case, parameters and wildcards kept, so `application/json` and `Application/JSON` are two Contents
— and its `Type` is the media type's `schema`, hoisted at `<owner>/content/<key>/schema` with the
key escaped as a pointer token, or the top type where it writes none. An entry written as a `$ref`
lowers what it names under its own key, its schema hoisted and named where the media type is
declared, after its key there when that is `components/mediaTypes` ([`references`](#references)),
and one whose `$ref` resolves to nothing lowers no `Content`. A media type's `description` and the
`summary` and `description` beside its `$ref` are its `Content.Docs`
([`reference-object-siblings`](#reference-object-siblings)). A request body's keys also go, as
written and in order, to `HTTPBinding.RequestContentTypes`. A response whose `content` is absent
or empty has no `Payload` ([`request-body`](#request-body) for the request side). A key is
classified on a copy that is lowercased, since a media type's names are case-insensitive (RFC 6838
§4.2), trimmed and cut at its first `;`, and the IR never keeps the copy: `multipart/*` and
`application/x-www-form-urlencoded` read the media type's `encoding` as part encodings
([`multipart-encoding`](#multipart-encoding)), and a binary body is a file
([`file-bodies`](#file-bodies)); the streaming policy reads the same copy
([`streaming-media`](#streaming-media)). No other key is classified, so `application/*+json`,
`text/*` and `*/*` are Contents like any other. A key of the `content` map of a Request Body,
Response, Parameter or Header Object is a media type or a media type range (RFC 9110 §8.3.1,
§12.5.1): a type and a subtype, each a token, a wildcard either side and parameters after a `;`
admitted. Load's rule table reports a key that is neither as an `openapi/validation` warning of the
class `invalid-syntax` at the key ([`validation`](#validation)), and the entry lowers as
written.

- Cases: `media-type-spelling`, `multi-content`, `component-media-types-32`
- Codes: `openapi/validation`
- Tests: `specrules.TestCheck_ContentKeyIsAMediaType`,
  `operation.TestContent_AllMediaTypesKeptInOrder`,
  `operation.TestContent_MixedCaseFormContentKeepsEncoding`,
  `servicectx.TestNormalizeMediaType_CollapsesTheSpellingsOneMediaTypeHas`,
  `operation.TestContent_AMediaTypeRefHoldingNoStringLowersNothing`,
  `schemaname.TestAt_NamesASchemaAfterItsOwner`

### `request-body`

A request body lowers to the operation's request `Payload`: each media type of its `content` to a
`Content` ([`media-types`](#media-types)), its `required` to `Payload.Required`, always set, since
OpenAPI's own default makes an undeclared `required` mean false rather than unstated, and its
`description` to `Payload.Docs`. A request body whose `content` map is empty, which every minor's
schema admits and 3.2 says SHOULD hold an entry, lowers to a `Payload` with no Contents that keeps
all three and its `x-*`, reported as an `openapi/empty-request-content` warning at the map; a
`content` left out is [`minor-required-fields`](#minor-required-fields)'.

A request body lowers on every method, the method compared as written, as HTTP compares one (RFC
9110 §9.1). On `GET`, `HEAD` or `DELETE`, for which HTTP defines a body no semantics (RFC 9110
§9.3.1, §9.3.2, §9.3.5), it is reported as an info `openapi/body-without-semantics` at the
operation's `requestBody`: OpenAPI 3.0 has a consumer ignore it and later versions advise against
it, but APIs do take one, the golden spec declaring `DELETE` bodies its API reads, so a warning
would rate a working operation a likely mistake. On `TRACE` or `CONNECT`, the latter reachable only
as a 3.2 `additionalOperations` key, HTTP has a client send no body (§9.3.8: "A client MUST NOT
send content in a TRACE request"; §9.3.6: a CONNECT request "does not have content"), so the
document likely says other than its author means: a warning `openapi/body-forbidden-by-method` at
the `requestBody`. `OPTIONS` draws neither, as RFC 9110 leaves its content to the resource.

- Cases: `empty-request-content`, `request-body-docs`
- Codes: `openapi/empty-request-content`, `openapi/body-without-semantics`,
  `openapi/body-forbidden-by-method`
- Tests: `operation.TestContent_NonRequiredRequestBody`,
  `operation.TestLowerRequestBody_AnEmptyContentKeepsTheBody`,
  `operation.TestRequestBody_OnAMethodWithoutSemantics`,
  `operation.TestRequestBody_OnAMethodThatForbidsOne`, `e2e.TestBodies_ThreeFindingsOfOneDocument`,
  `e2e.TestBodies_AMethodThatForbidsOne`

### `file-bodies`

A content entry is a file body, `Content.File` with `IsText` false and `ContentTypes` the key as
written, where its schema declares raw bytes or leaves its media type to say, so that a body to
stream is not read as a model. The schema is read through a `$ref`, and through the branches of an
`anyOf` or `oneOf` it writes, as the least any of them admits: a branch admitting no value but
`null`, in any spelling ([`null-alone`](#null-alone)) and writing no other keyword but one a file's
schema may (below), or none as `false` does, is passed over, and one that is itself such a union
says the body is something else. A schema declares
raw bytes with `format: binary` on a `type` that includes `string` or on none, and no
`contentEncoding`, which makes them encoded text as the type lowering reads it, read through a
refinement ([`allof-refinement`](#allof-refinement)) to the schema deciding it, whatever the media
type. It leaves the media type to say where it is absent, `true`, or writes no keyword but `type` as
`string`, alone or with `null`, the annotations `title`, `description`, `$comment`, `example`,
`examples`, `default`, `deprecated`, `readOnly`, `writeOnly`, `externalDocs`, `xml` and `nullable`,
the identifiers `$id`, `$anchor` and `$dynamicAnchor`, the dialect keywords `$schema` and
`$vocabulary` and the store `$defs`, which say nothing of the value, since naming the dialect a
schema is read in changes how its other keywords read and not what they admit, as a JSON Schema
draft's spellings of them do where the schema's dialect defines one,
draft 4's `id`, the drafts' `definitions` and 2019-09's `$recursiveAnchor`, the length bounds
`maxLength` and `minLength`, which OpenAPI applies to a binary payload's octets,
`contentMediaType`, which a media type set by the content's key overrides, and its own `x-*`, and
where each `$ref` on its chain writes beside it no keyword but those, `type` aside, since such a
keyword holds with what the `$ref` names, beside a 3.0 `$ref` too as the schema lowering applies one
([`later-version-construct`](#later-version-construct)); a chain is followed up to a bound of its
own, and one longer says the body is something else. Such a body is a declared file on
`application/octet-stream`, matched on the normalized key ([`media-types`](#media-types)), since RFC
2046 defines that type as arbitrary octets, and a file the binary policy reads on a media type it
names ([`binary-media`](#binary-media)), where `FileInfo.Inferred` is `binary-inference`. Any other
keyword, such as a `format` naming a text form, `contentEncoding`, `enum`, `allOf` or an object's,
or a `false` schema, makes the content an ordinary Content whatever its media type, as is a body
leaving its media type to say under one neither names. `Content.Type` stays what the schema lowered
to, which keeps its docs, bounds and examples reachable. Where a declared file's schema states
nothing at all it is `bytes` instead, with what the reference says of null, since the media type
alone says the body is bytes; a file the policy read keeps the top type, so a consumer setting the
guess aside finds what the schema said. No other `FileInfo` field is set. The same holds for a
response and an error case.

- Cases: `file-body`, `file-media`
- Tests: `operation.TestContent_BinaryOctetStreamBody`,
  `operation.TestContent_MixedCaseOctetStreamBodyIsFile`,
  `operation.TestContent_BinaryRefBodyDetectedAsFile`,
  `operation.TestContent_ARefinedBinaryBodyIsAFile`,
  `operation.TestContent_AFileBodyKeepsTheSchemaItWrites`,
  `operation.TestBodyFile_ReadsTheSchemaAndTheMediaType`,
  `operation.TestBodyFile_ReadsAChainOfRefsUpToItsBound`,
  `operation.TestBodyFile_ReadsKeywordsBesideA30Ref`,
  `operation.TestBodyFile_ReadsADraftsSpellingAsItsTwin`

### `binary-media`

The binary policy names the media types under which a body or a multipart part whose schema leaves
its media type to say is a file ([`file-bodies`](#file-bodies),
[`multipart-encoding`](#multipart-encoding)): by default `application/gzip`, `application/pdf`,
`application/vnd.tcpdump.pcap`, `application/wasm`, `application/zip`, `audio/*`, `font/*`,
`image/*` and `video/*`, matched on the normalized key ([`media-types`](#media-types)) at every
minor. OpenAPI says any binary media type marks binary content, but no registry says which media
types are binary, so the reading is a guess and each file it makes carries `binary-inference` in
its `Inferred`. An entry `type/*` matches each media type of that type whose subtype has no
structured suffix, since a suffix names the syntax a body is written in: `image/*` matches
`image/png`, not `image/svg+xml`. An entry starting with `+` names a structured suffix.
`application/octet-stream` is no entry: a file it carries is declared, whatever the policy says. The
policy is the Go option `Options.BinaryInference`: `Disabled` turns the reading off, and `MediaTypes`
replaces the default list instead of extending it. The `binary-media` setting sets `MediaTypes`, its
entries separated by commas, and refuses one that is neither a media type nor a suffix, and
`binary-inference=false` sets `Disabled`.

- Cases: `file-media`
- Tests: `servicectx.TestMediaTypeBinary_AnswersFromThePolicy`,
  `openapi.TestDecodeOptions_TextReachesEveryField`

### `example-values`

A media type's, parameter's or header's `example` lowers to an `Example` holding its value, ahead of
each entry of its `examples` map in order, each an `Example` named by its key: `summary` and
`description` as written, `value`, or 3.2's `dataValue`, as `Value` ([`values`](#values)), and
`externalValue` as `ExternalURL`. 3.2's `serializedValue`, which `ir.Example` has no field for, is
kept verbatim in the example's `Unmodeled` under `openapi:serializedValue` (`unimplemented`), reported
as an info `openapi/degraded-construct` at it. An entry keyed by the empty string lowers unnamed,
as `Example.Name` reads `""` as no name, so the key is kept on the example's own `Unmodeled` under
`openapi:examples/key`, the value `""` (`degraded_lowering`), located at the entry, and reported there
as an info `openapi/degraded-construct`. No key of the Example Object can spell that entry, a `/` in
one being escaped, so an undeclared `name` it writes keeps `openapi:name` beside it
([`unknown-keys`](#unknown-keys)). A schema's examples are [`schema-examples`](#schema-examples)'.

- Cases: `examples-32`, `parameter-serialized-examples`
- Codes: `openapi/degraded-construct`
- Tests: `operation.TestExamples_EmptyKeyIsKept`,
  `operation.TestExamples_AnEmptyKeyAndAWrittenNameAreKeptApart`,
  `e2e.TestExamples_AnEmptyKeyChangesTheDocument`

### `item-schema`

3.2's `itemSchema` lowers to `Content.Item`, the type of each item of a sequential body, with
`Content.Stream` set and no `Inferred`, since it declares the stream, and `itemEncoding` to
`Content.ItemEncoding`, with `RepeatsPerArrayItem` set. In a multipart body its `HasFilename`, and
the `Inferred` beside it, are read off `itemSchema` and the `itemEncoding`'s `contentType` as a
multipart part's declaration is read ([`multipart-encoding`](#multipart-encoding)), an item being
one value where an array part is many, so an array item is no file; an item no `itemSchema`
describes is none either. Each item of a multipart body an `itemSchema` describes is a part, so such
a body gets an `ItemEncoding` where it writes no `itemEncoding`, and one naming no content type
takes the default of its item, as a part's entry does. An `itemEncoding` under a media type that is
not multipart, where OpenAPI gives it no effect and load warns of it ([`validation`](#validation)),
is kept whole under the content's `Unmodeled` at `openapi:itemEncoding` (`unimplemented`), lowering
nothing, and reported there as an info `openapi/degraded-construct`. Beside a positional
`prefixEncoding`, a single every-item encoding cannot state ordinals, so `itemEncoding` and
`prefixEncoding` are both kept verbatim in the content's `Unmodeled`, under `openapi:itemEncoding`
and `openapi:prefixEncoding` (`unimplemented`), reported as one info `openapi/degraded-construct` at
the content, while `itemSchema` still lowers to `Content.Item`. On a media type whose body is one
document, JSON's or XML's by name or `+json` or `+xml` suffix, and which the streaming policy
([`streaming-media`](#streaming-media)) does not name, `itemSchema` has no sequence to describe: it
lowers all the same, with a warning `openapi/item-schema-on-non-stream` at it. Which other media types
repeat a structure is no closed set, so nothing else draws one.

- Cases: `sequential-media`, `file-items-32`, `multipart-defaults-32`
- Codes: `openapi/degraded-construct`, `openapi/item-schema-on-non-stream`
- Tests: `operation.TestStreaming_AnItemSchemaOnOneDocumentIsReported`,
  `operation.TestStreaming_AnItemSchemaIsItsFrameWhateverItHolds`,
  `operation.TestStreaming_AnItemSchemaDeclaresItsContentAStream`,
  `servicectx.TestHoldsOneDocument_AnswersOnlyForJSONAndXML`,
  `operation.TestItemFile_ReadsTheItemAsAPartDeclarationIs`,
  `operation.TestContent_AnItemEncodingOutsideMultipartIsKeptWhole`,
  `operation.TestFillSequential_AnItemEncodingWithNoNodeOutsideMultipartKeepsNothing`

### `streaming-media`

A Content whose media type the streaming policy names — `application/json-seq`, `application/jsonl`,
`application/x-ndjson`, `text/event-stream` and the `+json-seq` structured suffix by default,
matched on the normalized key ([`media-types`](#media-types)) at every minor — sets
`Content.Stream`, its `Inferred` the marker `streaming-inference`, wherever it is written: a request
body, a response, an error response, the default, a callback's or a webhook's. A Content declaring
an `itemSchema` sets it with no marker ([`item-schema`](#item-schema)), and any other Content leaves
it unset, so a response offering `application/json` beside `text/event-stream` marks the event
stream alone. A request body or success response with a Content that streams lowers to
`Operation.RequestStream` and `ResponseStream` for the directions that have one, each with `Events`
what one frame holds: the `ElementType` of a `Type` whose root, read through aliases, is a list,
since a schema applies to the whole body and OpenAPI 3.2 §4.14.3.1 maps a sequential body to an
array of its values, else the `Type` itself, a schema with no array to read being the frame, or
`bytes` on a file body ([`file-bodies`](#file-bodies)), whose schema describes the file.
`Content.Type` keeps the list. `Streaming` is the `client`, `server` or `bidi` summary of them, and
the operation's `Provenance.Inferred` lists the markers of the Contents it reads, joined by `,` to
any other marker, since below 3.2 a media type is a guess about framing and not a declaration. A 3.2
`itemSchema` is a declaration: it streams on any media type with `Events` the `Item` type and no
marker, and wins over the media-type reading at its own Content. An element settles once the
registry is whole, since a `$ref` can name a list nothing has built yet. Streaming Contents whose
frames differ leave `Events` unset on a direction that still streams, every Content kept, reported
as an info `openapi/degraded-construct` at the `requestBody` or `responses` pointer; Contents whose
frames are one element choose it, a list of a type agreeing with that type. Error responses and the
default set no `StreamDetail`, their Contents marked all the same: whether the default answers a
success is the plan's to decide ([`response-conditions`](#response-conditions)). The policy is the
Go option `Options.StreamingInference`: `Disabled` turns the media-type reading off, on the Contents
and the operation alike, leaving only what an `itemSchema` declares, and `MediaTypes` replaces the
default list instead of extending it, an entry starting with `+` naming a structured suffix. The
`streaming-media` setting sets `MediaTypes`, its entries separated by commas, and refuses one that
is neither a media type nor a suffix, and `streaming-inference=false` sets `Disabled`.

Two promotion targets ([`extension-promotion`](#extension-promotion)) fill the rest of a
`ResponseStream` once the document is whole, each key kept as written. `stream.terminator`, read by
default from `x-speakeasy-sse-sentinel`, fills `Terminator` with the text a key states: on the
operation, recorded in its `Provenance.Inferred`, or on a streaming Content of a success response,
recorded in the Content's `Inferred`, where real documents write it. It is filled all or none: the
operation's text, where no streaming Content states another, else the one text every streaming
Content of the success responses states. A Content stating another, one stating none beside one
that states it, or a key on an operation streaming no response fills nothing, and one info
`openapi/unpromoted-extension` names the key, the later by pointer where Contents disagree. An empty
text, or a value that is no text, states nothing and is reported at its key. `stream.condition`,
with no default source, reads an expression of the request (`$request.body#/stream`, or the
shorthand `$request.stream`, read as a pagination input's is) into `Condition`, the input asking for
the stream when true, recorded in the operation's `Provenance.Inferred`: only where the input's
type resolves to the boolean primitive, the operation streams a response, and a success response
offers a Content that does not stream beside one that does. Any other key is reported at itself.

- Cases: `streaming-media-30`, `streaming-media-31`, `stream-terminator`
- Codes: `openapi/degraded-construct`, `openapi/unpromoted-extension`
- Tests: `operation.TestStreaming_ResponseMediaTypeImpliesServerStream`,
  `operation.TestStreaming_SeveralStreamingContentsLeaveTheElementUnnamed`,
  `operation.TestStreaming_ItemSchemaDeclaresTheStream`,
  `operation.TestStreaming_AFileBodyStreamsBytes`,
  `operation.TestStreaming_AListBodyStreamsItsElement`,
  `operation.TestStreaming_ContentsCompareByTheirFrames`,
  `operation.TestStreaming_EachContentSaysWhetherItStreams`,
  `operation.TestStreaming_EachContentStreamsInEitherOrder`,
  `operation.TestStreaming_ACallbackAndAWebhookMarkTheirContents`,
  `operation.TestStreaming_AMediaTypeRefStreamsByTheKeyItIsWrittenUnder`,
  `e2e.TestExternalContent_AStreamReadsAListAnotherDocumentHolds`,
  `servicectx.TestMediaTypeStreams_AnswersFromThePolicy`, `promotion.TestTextOf_ReadsTheFirstSourceStatingAText`,
  `streamext.TestPromote_FillsTheTerminator`, `streamext.TestPromote_FillsTheTerminatorOfEveryStreamingContent`,
  `streamext.TestPromote_TerminatorIsAllOrNone`, `streamext.TestPromote_OperationAndContentsMustAgree`,
  `streamext.TestPromote_FillsTheCondition`, `streamext.TestPromote_AConditionNeedsAStream`,
  `streamext.TestPromote_ReadsPastAResponseWithNoBody`, `runtimeexpr.TestRequestValue_ResolvesEachSpelling`

### `multipart-encoding`

An Encoding Object of a `multipart/*` or `application/x-www-form-urlencoded` Content lowers to a
`PartEncoding` in `Content.Encoding`, keyed by the `PropertyID` of the body property its key names,
wherever the body declares that property: on the schema, in an `allOf` entry with the first
declaration of a name winning, on a model it composes, or on a `oneOf` or `anyOf` branch, written on
the schema or on an `allOf` entry, which the schema lowering distributes
([`union-beside-structure`](#union-beside-structure)). Where several models declare the part, the
key is the declaration the body's flattening takes ([models](../ir/models.md#the-flattening)): a
model's over one it composes, else the later conjunct's, so `allOf: [{$ref: A}, {$ref: B}]` keys
`B`'s. A body that is a union keys a part under each variant declaring it, through the unions nested
in its variants, the entry written applied to each and the structural flags and default content type
read off that variant's declaration alone, so a part a file in one variant and text in another is
both, each where it is declared. A schema declaring the part is read for one variant's declaration
but where it declares another variant's, matched by the `PropertyID` its place gives it, so a
declaration the `allOf` merge folds into a variant's is read with it. A body, or a variant, that is
a model narrowing a union, as one composing a union beside a member of its own is, keys a part so
under each shape it takes ([models](../ir/models.md#the-shapes-of-a-model-narrowing-a-union)), the
declaration that shape's flattening takes, and one whose shapes `ir.NarrowedShapes` does not list,
or not within a bound of its own, is reported as a warning `openapi/degraded-construct` at the body
schema, since a part only its union's variants declare then has no key. The parts are read by a walk
of the body's schema: the properties the schema its `$ref` chain ends on declares, then each `allOf`
entry's, as [`allof-classification`](#allof-classification) flattens them, with the same cap, then
each `oneOf` and `anyOf` branch's, of the schema and of each `allOf` entry. A `$ref` entry and a
union branch are followed up to a bound of their own, and entered again only by a shorter path. A
bound that cuts a target no path enters is reported as a warning `openapi/degraded-construct` at the
body schema, since a part reached only past it has no `Content.Encoding` key. A union nested past a
bound of its own in the body's type is reported so too.

Each entry that keys nothing is kept whole, as written, under the content's `Unmodeled` at
`openapi:encoding/<key>` (the key escaped as a JSON Pointer token), located at the entry, and
reported there as an info `openapi/degraded-construct` saying why. Its reason follows its effect: an
entry the walk decides names no property, every entry of a file body, which has no parts, and every
entry under a media type that is neither multipart nor form has none where it is written and no node
is coming for it, so it is kept under `out_of_scope`
([boundaries](../ir/boundaries.md#deliberate-exclusions)); an entry the walk cannot decide, as a
catch-all may take its key, and one of the second kind below, under `unimplemented`:

1. A key naming no part the walk reads: no property, a map's or a catch-all's entry, a part past a
   bound, or any entry of a body declaring no property, such as one with no schema, one whose schema
   `$ref` does not resolve, or a file body ([`file-bodies`](#file-bodies)). Nothing such an entry
   declares is lowered: its header schemas register no type, and its `x-*`, unknown keys and nested
   encodings have no record of their own, though load's rule table judges its fields, an unknown key
   or a reserved header name in it among them ([`unknown-keys`](#unknown-keys),
   [`reserved-header-names`](#reserved-header-names)). Where the walk reads every
   position of the body's schema that can declare a property, and no catch-all there admits a member
   the schema names no property for, the key names no property, which OpenAPI requires of every key
   (3.0.4 and 3.1.1: "The key, being the property name, MUST exist in the schema as a property"),
   giving such an entry no effect (3.2.0: "`encoding` entries with no corresponding property SHALL
   be ignored"); it is reported besides as a warning `openapi/unknown-encoding-key` at the entry. A
   catch-all is an `additionalProperties` or `unevaluatedProperties` other than `false`, or a
   `patternProperties`; the walk reads nothing written beside a `$ref`, past one resolving to
   nothing, through a `$dynamicRef`, or under `if`, `then`, `else` or `dependentSchemas`. A key of
   the nested `encoding` a 3.2 Encoding Object writes, which a part's record keeps verbatim
   ([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)), is held to the properties of the value
   it applies to, an array part's items, and draws the same warning at its own entry.
2. A key naming a part the walk reads that the type the body's schema lowered to holds no property
   for: one declared beside a keyword lowering the body, or a union branch, to no model, as a
   `const`, an `enum` or a scalar `type` does, where the schema lowering keeps the `properties`
   verbatim ([`shape-applicator`](#shape-applicator)). Its fields were lowered before the type was
   known, so its header schemas stay registered with nothing referencing them; its other records are
   the entry kept whole, or, where the entry cannot be kept, the records its lowering made.
3. Any entry of an `encoding` written under a media type that is neither multipart nor form, where
   OpenAPI gives the field no effect, a file body's among them.

A key naming a catch-all's member has no typed home, `*` included, by decision. OpenAPI makes an
encoding key a property name, so `*` names the one member called `*`, and gives an entry naming no
declared property no effect; reading `*` as every member a catch-all admits is a convention no
version states, which a typed field would take as a guess, and a field keyed by the key as written,
beside the `PropertyID`s, would type a misspelt key alike.

What OpenAPI does say of the parts a catch-all admits, their structural flags and default content
type, lowers to `Content.CatchAllEncoding` ([payloads](../ir/payloads.md#a-catch-alls-parts)), keyed
by the type holding the catch-all: the body's type where it is a map, and otherwise each model the
flattening of the body's type reads that holds a catch-all, a union body's variants each read so, as
`ir.CatchAllHolders` lists them and `passes.Validate` holds them. `Value` is the encoding of a part no
pattern matches, `additionalProperties`' or `unevaluatedProperties`', and `Patterns` one per
`patternProperties` entry, each read as a declared part with no encoding entry is:
`RepeatsPerArrayItem` and `HasFilename` off the value's type, and its default content type below,
`contentEncoding` read off every catch-all value schema the part walk meets. An encoding that says
nothing is not written, and a holder whose parts say nothing gets no key. A body that is a map
declares no part, so every form body stating a schema is settled, though the walk finds no part.

A `multipart/form-data` or `application/x-www-form-urlencoded` body stating a schema that is no
file body, and whose type, read through its unions, resolves to no model, no map, no object value
and not the top type, names no part to send, as an array of strings does, where an object `const`
names its parts by its members: it is reported as a warning `openapi/non-object-form-body` at the
schema and lowers as declared. A union read past its bound is not judged, and nor is a type reaching
no node, which load reports.

`contentType` lowers to `ContentTypes`, split on `,` and trimmed with empty items dropped, and one
naming no media type is an `openapi/validation` error ([`validation`](#validation)); and `headers`
to `Headers`, lowered as a response's are, under a multipart media type, the only kind OpenAPI
applies them to (3.0.4: "This field SHALL be ignored if the request body media type is not a
`multipart`"). A `style`, an `explode` or an `allowReserved` takes effect in a form body at every
minor, and in a `multipart/form-data` body from 3.1 (3.1.1: "This field SHALL be ignored if the
request body media type is not `application/x-www-form-urlencoded` or `multipart/form-data`"). Where
one is written and takes effect, it arranges the value as a query parameter's is, which replaces the
content type, implicit or explicit: `Style` lowers to the style written or else to `form`, a query
parameter's default (3.0.4: "If any of `style`, `explode`, or `allowReserved` are _not_ present with
explicit values, then they are to be treated as if they were present with their default values"),
`Explode` as written, nil reading as the style's default, and `AllowReserved` as written. A field
written where it takes no effect is typed nowhere: it is kept verbatim under the content's
`Unmodeled` at `openapi:encoding/<key>/<field>` (`unimplemented`) and reported there as an
`openapi/validation` warning of the class `no-effect`, and its part reads as one whose
entry does not write it. A part whose entry writes no `contentType`, or that has no entry, takes the
default OpenAPI gives it in `ContentTypes`, unless its entry arranges its value. An entry writing an
empty `contentType`, which load reports, takes none. A response's part takes its default too, at
every minor, though before 3.2 OpenAPI applies `encoding` to request bodies alone: the default is
what OpenAPI gives a part by its schema, which needs no Encoding Object to apply. The default is
read at the document's minor off the types the part's declarations settled on, the ones
`RepeatsPerArrayItem` and `HasFilename` are read off: each value an Encoding Object applies to,
which is each item of an array part, the element of a list or tuple and a union's members in its
place, takes the row its kind names, and the part takes the one every value takes, a null value
passing over:

1. an object, a model or a map, takes `application/json`;
2. a number, an integer, a boolean, and a string, a format's primitive among them, take
   `text/plain`, as the bytes `format: base64url` sends as text do, which 3.0's table keys as a
   string of a format other than `binary` or `byte`, and as an enum or a `const` of strings does
   where it writes `format: binary` or `byte`, which its type has no home for and keeps under
   `Unmodeled`;
3. raw bytes, which every minor's lowering reads `format: binary` as, take
   `application/octet-stream`, as 3.0's row for `binary` and the later minors' row for raw binary,
   which their own multipart example gives a string of format `binary`, say;
4. a string of `format: byte` takes `application/octet-stream` in 3.0, and `text/plain` from 3.1,
   where the format has no effect on the content encoding; one whose declarations write
   `contentEncoding` takes `application/octet-stream`, and any other string writing it does from
   3.1, and `text/plain` in 3.0, whose table keys a string on its format;
5. a value whose schema writes no type, lowered to `any`, takes `application/octet-stream` from 3.1,
   and none in 3.0, whose table has no such row;
6. an array inside an array part takes `application/json` in 3.2, whose table gives it that row, and
   before 3.2 the row of its items, as the table defers an array's to them.

A part whose values take different defaults, or one a row gives none, such as a value of a kind no
row names or a string whose declarations write `contentEncoding` and do not alike, takes none. Each
item of a multipart body's `itemSchema` is a part too, and an `itemEncoding` naming no content type,
or none written, takes its item's default, a list item being an array inside the array; such a body
gets an `ItemEncoding` where it writes none ([`item-schema`](#item-schema)).

`RepeatsPerArrayItem` and `HasFilename` come from the part, read once every type has lowered, and
`HasFilename` also from the media types its encoding entry names; no part of a url-encoded body is a
file, since the body has no parts to carry a file name. Where the body's type has the property and
its type is a list, a tuple, a primitive, or a scalar whose bases end in one of those or in no base,
they are read off that type, the one the `allOf` merge settled on: `RepeatsPerArrayItem` where it
ends in a list or tuple, `HasFilename` where it ends, in a multipart body, in `bytes` no encoding
such as `format: byte` re-encodes, or in a list or tuple every element of which does, a tuple's rest
included where elements may follow its prefix. A union is read off its variants, through the unions
nested in them, each as such a type is and one of another kind as neither: `RepeatsPerArrayItem`
where any is, since a part that may repeat travels as repeated parts, and, in a multipart body,
`HasFilename` where every one is `bytes` no encoding re-encodes or a list or tuple of them. A
property of any other kind, such as an enum, literal, model or map, or a union reaching more nested
unions than a bound of its own, reads off its type as no file, as such a member of a union does, and
its `RepeatsPerArrayItem` is read from every schema declaring it: where any is an array, or writes
no `type` and a union with an array among its branches. In a multipart body a part is a file too
where every schema declaring it reads so as a body's schema does ([`file-bodies`](#file-bodies)), an
array through each of its elements, its `prefixItems` and the `items` after them, or a draft's list
of `items` and the `additionalItems` after them ([`tuples`](#tuples)), a rest of `false` admitting
none, as is an array branch of a union it writes, whose other branches are read as a body's union
branches are: one declaring raw bytes; one leaving its media type to say, where its encoding entry's
`contentType` names only `application/octet-stream` or media types the binary policy names
([`binary-media`](#binary-media)), `PartEncoding.Inferred` being `binary-inference` where it names
one of the latter; and, from OpenAPI 3.1 and with no `contentType`, one writing no `type`, whose
default content type OpenAPI makes `application/octet-stream`, a union being read so only where each
of its branches, an array's through its elements, writes no `type` or declares raw bytes, so that
`{anyOf: [{}, {type: string}]}` reads as a string. A `string` part with neither is `text/plain`,
whatever its `contentMediaType`, which OpenAPI ignores where an encoding's default disagrees, and an
array writing no `items`, or a draft's tuple no `additionalItems`, says nothing of its elements past
its prefix, so neither is a file. A part is entered only when its `PartEncoding` holds something, so
a body that declares no encoding still gets entries for its parts, and an entry declaring nothing
for a part whose type takes no default leaves none. What an Encoding Object writes beyond those
fields is [`encoding-allow-reserved`](#encoding-allow-reserved). An encoding written where OpenAPI
gives it no effect is reported as an `openapi/validation` warning, of the class
`no-effect`, at the field ([`validation`](#validation)): an `encoding` under a media type
that is neither multipart nor form, or before 3.2 outside a request body, and a 3.2 `prefixEncoding`
or `itemEncoding` under one that is not multipart. A media type is read without its parameters and
in any case.

- Cases: `multipart-encoding`, `file-media`, `encoding-unkeyed`, `multipart-defaults-30`,
  `multipart-defaults-31`, `multipart-defaults-32`, `encoding-union-branches`, `encoding-outside-form`,
  `catch-all-encoding`
- Codes: `openapi/degraded-construct`, `openapi/unknown-encoding-key`, `openapi/validation`,
  `openapi/non-object-form-body`
- Tests: `operation.TestContent_MultipartPartEncoding`,
  `specrules.TestCheck_EncodingsApplyWhereTheSpecificationSays`,
  `specrules.TestEncodingRules_AnswerAsTheTableDoes`,
  `operation.TestContent_ArrayMultipartPartMulti`,
  `operation.TestPartEncodings_MixinPartIsKeyedOnTheMixin`,
  `operation.TestPartEncodings_KeyedOnTheMemberTheBodyDeclares`,
  `operation.TestPartEncoding_FlagsComeFromTheMergedType`,
  `operation.TestPartEncoding_FlagsOfAnUndecidedTypeComeFromTheSchema`,
  `operation.TestPartEncoding_FlagsOfAnUndecidedMergedTypeComeFromEveryDeclaration`,
  `operation.TestPartEncoding_ADecidedTypeNeverFallsBack`,
  `operation.TestContent_MultipartRedeclaredPartFlagsComeFromTheSettledType`,
  `operation.TestPartEncodings_ReadsTheFlattenedComposition`,
  `operation.TestPartEncodings_RefHopBoundIsReported`,
  `operation.TestPartEncodings_ShorterPathReentersTarget`,
  `operation.TestPartEncodings_CappedEntryReachedByAnotherPath`,
  `operation.TestPartEncodings_CutPastReachedPart`,
  `operation.TestPartTypeFlags_AListOrTupleOfRawBytesIsFiles`,
  `operation.TestPartTypeFlags_AUnionReadsThroughItsMembers`,
  `operation.TestPartEncoding_AMergedUnionReadsThroughItsVariants`,
  `operation.TestReadPartFile_ReadsDeclarationsEncodingAndVersion`,
  `operation.TestReadPartFile_ReadsADraftsTupleThroughItsEntries`,
  `schema.TestListedTuple_ReadsADraftsEntriesAndRest`,
  `operation.TestPartEncodings_AnEntryNamingNoPartIsKeptWhole`,
  `operation.TestKeepEntry_ReasonFollowsEffect`,
  `operation.TestPartEncodings_AnUnkeyedEntryLowersNothingItDeclares`,
  `operation.TestPartEncodings_AnUnkeyedEntryThatIsNoObjectAddsNothingToLoadsError`,
  `operation.TestPartEncodings_AnEntryThatCannotBeKeptIsReportedNotAnnounced`,
  `operation.TestPartEncodings_KeptEntriesDoNotDependOnDeclarationOrder`,
  `operation.TestPartEncodings_AKeptEntryNeverTakesAPartsRecord`,
  `operation.TestPartEncodings_AnEntryNamingNoPartIsKeptWholeInCallbacksAndWebhooks`,
  `operation.TestPartEncodings_AnEncodingOutsideAFormIsKeptWhole`,
  `operation.TestPartEncodings_APartTheBodysTypeHoldsNoPropertyForKeysNothing`,
  `operation.TestPartEncodings_AUnionBranchsPartIsKeyed`,
  `operation.TestPartMembers_AUnionBodyHasItsVariantsMembers`,
  `operation.TestMemberHolders_StopsPastItsBound`,
  `specrules.TestEncodingRules_TakesEffectWhereTheTextSays`,
  `operation.TestPartEncodings_ANestedKeyNamingNoPropertyIsWarnedOf`,
  `operation.TestPartEncodings_AnEntryKeptAtSettlementThatCannotBeKeptKeepsItsRecords`,
  `operation.TestPartEncodings_AUnionPastItsBoundIsReported`,
  `operation.TestPartWalk_DecidesKeysOnlyWhereItReadsEveryDeclaration`,
  `operation.TestPartWalk_ReadsARefChainToItsEnd`,
  `operation.TestDeclaredMulti_ReadsEveryDeclaration`,
  `operation.TestDefaultContentType_ReadsEachValueByItsRow`,
  `operation.TestDefaultContentType_ReadsUpToItsBound`,
  `operation.TestPartValues_ReadsEachItemOfEachDeclaration`,
  `operation.TestReadContentEncoding_ReadsEveryDeclaration`,
  `operation.TestPartEncodings_AContentTypeWrittenTakesNoDefault`,
  `operation.TestEncoding_ArrangingFieldsLowerWhereTheyTakeEffect`,
  `operation.TestEncoding_MultipartHeadersLower`,
  `operation.TestPartEncodings_AUnionBodyKeysEachVariantInEitherOrder`,
  `operation.TestPartMembers_AModelNarrowingAUnionHasItsShapesMembers`,
  `operation.TestShapeFlattenings_ReadsShapesWithinItsLimit`,
  `operation.TestPartEncodings_AKeptEntryIsPlacedInTheDocumentDeclaringIt`,
  `operation.TestPartKeys_KeysACatchAll`, `e2e.TestCatchAllEncoding_IsKeptAndVerifies`,
  `operation.TestPartless_FormBodyWithNoObject`, `operation.TestPartless_JudgesWhatTheBodyNames`

### `encoding-allow-reserved`

An Encoding Object's `allowReserved` lowers to its `PartEncoding.AllowReserved`, on the part's entry
or on the content's `ItemEncoding`, `false` where it declares none, as a parameter's lowers onto its
binding, where it takes effect ([`multipart-encoding`](#multipart-encoding)). A part declaring it
and nothing else keeps its `PartEncoding`, its `Style` the default `form`, which a part declaring no
field of one leaves out of `Content.Encoding`.

- Cases: `multipart-encoding`
- Tests: `operation.TestEncoding_AllowReservedAndExtensionsReachTheIR`,
  `operation.TestEncoding_OnlyUnhomedFieldsOutliveTheEmptyPartEncoding`,
  `operation.TestEncoding_ItemEncodingKeepsItsOwnUnderItsOwnKey`,
  `operation.TestPartEncodingEmpty_ReadsEveryField`

## 11. Responses and errors

### `response-conditions`

Each entry of an operation's `responses` lowers to a `Response`, for a status below 400 or a range
below `4XX`, or to an `ErrorCase`, for a status from 400 or a `4XX` or `5XX` range, its `Fault`
`client` or `server` by the class ([responses](../ir/responses.md)): RFC 9110 gives a status code
its class, so the split states what the key means. `default` lowers to `Operation.Default`, in
neither list: it answers every status the map does not name, successes and failures alike, and is
the operation's only description of success where the map names none, so the compiler classes it
neither way and leaves the reading to the plan's policy ([plan policy](../emitters/plan/policy.md)).
The `Conditions` of each state the statuses its key names: a code as that code, a range, in either
case, as its hundred codes, and `default` as the catch-all alone. The key, as declared and then
neutralized, is the `Name.Hint` of each (`404`, `5_xx`, `default`), which records the spelling a
range cannot state, though neutralizing a range folds its case (`5XX` and `5xx` both give `5_xx`). A
key naming no status — not a code from 100 to 599, not a range, not `default` — lowers to a
`Response` with no status condition, rather than the catch-all `default` alone denotes, reported as
an `openapi/invalid-status-key` warning at the operation's entry for it.

- Cases: `per-status-errors`, `default-response`
- Codes: `openapi/invalid-status-key`
- Tests: `operation.TestResponses_NamedByStatusKey`,
  `operation.TestResponses_InvalidStatusKeyIsReported`,
  `operation.TestResponses_ErrorSplitAndRanges`,
  `operation.TestResponses_ALoneDefaultIsNeitherClass`

### `duplicate-status-key`

Two keys of one `responses` map resolving to one status range — `4XX` beside `4xx`, or a `200` a
merge key introduces beside a second — reach the IR with one name and one condition, and an
`ErrorCase` carries no ID, so nothing else tells them apart. Both are kept, since neither key is
wrong on its own and dropping one would choose one on nothing but declaration order, and they are
reported as one `openapi/duplicate-status-key` warning at the operation's `responses` map, naming
every key that collided.

- Codes: `openapi/duplicate-status-key`
- Tests: `operation.TestResponses_TwoKeysForOneRangeAreReported`,
  `operation.TestResponses_ACollisionIsReportedTheSameInEitherOrder`,
  `operation.TestResponses_StatusKeyDiagsAreSitedAtTheOperation`

### `error-responses`

An error response lowers exactly as a success one and a default do: its `headers` to
`ErrorCase.Headers` and every media type of its `content` to `ErrorCase.Payload.Contents`, neither
degraded and neither kept under `Unmodeled`, and the payload's naming hint derived from the
declaration pointer on every side, so that one `components/responses` entry mounted at a success
status, an error status and `default` interns one type whichever reaches it first.

- Cases: `per-status-errors`, `shared-response-across-status`

### `response-summary`

A Response Object's `summary`, which 3.2 added, lowers to the `Docs.Summary` of the `Response` or
`ErrorCase`, read off the raw node at every version
([`unmodeled-dialect-fields`](#unmodeled-dialect-fields)). A 3.0 or 3.1 document writing one is
reported with an `openapi/later-version-construct` warning at it; a value that is not a string is
kept verbatim under `openapi:summary` (`degraded_lowering`), with an `openapi/degraded-construct`
warning at it; and one merged in through `<<` is not read, reported as an
`openapi/unknown-key-unreachable` warning.

- Cases: `response-summary-32`
- Codes: `openapi/later-version-construct`, `openapi/degraded-construct`,
  `openapi/unknown-key-unreachable`
- Tests: `operation.TestResponses_SummaryIsReadAtEveryVersion`,
  `operation.TestResponses_SummaryNoReaderTakesIsStillReported`

### `header-style`

A header of a response or an encoding lowers to a `Header` of its headers, and its `style` and
`explode` to that header's `Style` and `Explode` ([responses](../ir/responses.md)), read from
its declaration and each left unset where the header writes none. A `style` other than `simple`, the
one OpenAPI allows a header, is an `openapi/validation` error of the class
`allowed-values` ([`validation`](#validation)). A `style` or `explode` beside the
header's `content`, where neither has an effect, lowers as declared and is an
`openapi/inapplicable-location-keyword` warning at the key
([`content-parameters`](#content-parameters)). A `Content-Type` entry in either headers
map, which OpenAPI says SHALL be ignored, is reported as an `openapi/reserved-header-name` warning
at the entry, and the compiler drops nothing for the name
([`reserved-header-names`](#reserved-header-names)).

A key of either headers map is the header's name, so an HTTP field name: one that is no token, the
empty key and one holding a space among them, lowers as declared and is an `openapi/validation`
error of the class `invalid-format` at the entry, as a header parameter's `name` is
([`validation`](#validation)). Two keys of one map naming one header in different case, which HTTP
compares in any case, both lower, and each but the one lowest in byte order is an
`openapi/validation` warning of the class `duplicate-key` at its entry, so which is
reported follows the spellings and not the order the map writes them in.

- Cases: `header-content-schema`, `header-name-case`, `header-name-syntax`
- Codes: `openapi/reserved-header-name`, `openapi/validation`,
  `openapi/inapplicable-location-keyword`
- Tests: `operation.TestHeaders_SerializationKeywordsLower`,
  `operation.TestHeaders_SerializationKeywordsAbsentRecordNothing`,
  `operation.TestHeaders_SerializationKeywordsFollowTheDeclaration`,
  `operation.TestHeaders_ReservedContentTypeEntryIsReported`,
  `operation.TestHeaders_ReservedContentTypeInEncodingIsReported`,
  `specrules.TestCheck_HeaderNamesAreFieldNames`

### `http-date-inference`

The HTTP-date policy, `Options.HTTPDateInference` and the text option `http-date-inference`
([`policies`](#policies)), gives a response header the text its field's definition gives a date. A
header of a response, an error case or the default, naming one field, whose name, compared without
case, is a field an RFC defines as an HTTP-date, or as one in its date form, `Date`,
`Last-Modified`, `If-Modified-Since`, `If-Unmodified-Since`, `Retry-After` and `If-Range` (RFC 9110
§6.6.1, §8.8.2, §13.1.3, §13.1.4, §10.2.3, §13.1.5), `Expires` (RFC 9111 §5.3) and `Sunset` (RFC
8594 §3), and whose type reads, through its scalars, as the `datetime_offset` `format: date-time`
lowers to ([`string-formats`](#string-formats)), with no `Encoding` on the header, as the media type
of one declared by `content` is, and no encoding named along that chain, takes an `Encoding` named
`http-date` ([encodings](../ir/constraints.md#encodings)) on the header itself. Such a name on such
a type is the policy's trigger, an encoding the document writes being where it has spoken, and it
declines nothing that matches it. A header declared `format: http-date` or `unixtime` carries the
encoding its format names on its type ([`string-formats`](#string-formats),
[`numeric-formats`](#numeric-formats)), so the document has spoken for it. It is an override of that
one use, so a component a `$ref` names keeps its own text wherever else it is used. An info
`openapi/inferred-http-date` at the header reports it, since the reading replaces the RFC 3339 text
`date-time` names, which the field's definition rules out. A header an encoding gives a part is a
MIME header no such definition covers, and is not read. On the golden spec one header is read, the
`Last-Modified` of
`GET /accounts/{account_id}/dex/commands/{command_id}/downloads/{filename}`, whose example is an
HTTP-date (spec @86556f6f).

A header parameter is read the same way, under the name its binding places it at, the wire name or
else its own, for the same fields, since `Expires` and `Last-Modified` are sent as well as returned:
where the parameter writes no `Encoding` and its type reads as such an instant, it takes the
`http-date` encoding on `Parameter.Encoding`, its own, so a `$ref`'d component it names, and every
other use of that component, retain their text ([operations](../ir/operations.md)). Its
`Provenance.Inferred` names `http-date-inference`, and an info `openapi/inferred-http-date` at the
parameter reports it once, however many operations a path item's parameter is copied into. A query,
path or cookie parameter is never read, whatever its name.

- Cases: `http-date-inference`
- Codes: `openapi/inferred-http-date`
- Tests: `httpconventions.TestHTTPDate_AFieldItsRFCDefinesAsADate`,
  `httpconventions.TestHTTPDate_ReadsEveryResponseAndNoPart`,
  `e2e.TestConventions_DeclarationOrderChangesNothing`, `e2e.TestConventions_DisabledFillsNothing`,
  `httpconventions.TestHTTPDate_ReachesAHeaderParameter`, `httpconventions.TestHTTPDate_ParameterRows`

### `links`

A response's `links` lower to `Links` on the `Response`, the `ErrorCase` or the `Default` that
carries them, in source order ([links](../ir/responses.md#links)): the three are lowerings of one
Response Object, so a construct kept on only one would make a declaration survive or vanish on its
status code alone. A link is resolved once every operation has lowered and the type registry is
whole, since it may name an operation declared after it and a member of a type the registry builds
last. Each `$ref` in the map is followed, so the `components/links` entry it names lowers there and
is not also kept on the document ([`unreferenced-components`](#unreferenced-components)), and the
`summary` and `description` beside it fold over the link's docs
([`reference-object-siblings`](#reference-object-siblings)).

1. Its target is the operation its `operationId` names, or the one its `operationRef` points to
   in this document: the operation mounted at that position, else the one declared there when it is
   mounted once.
2. Each `parameters` key names a parameter of the target: as `<in>.<name>`, or as a name alone that
   one parameter carries, a header's matched in any case. Each parameter is given one value.
3. Each value, and the `requestBody`, is a constant, or a runtime expression written whole. `$url`,
   `$method` and `$statusCode` lower to their kinds; `$request.<path|query|header>.<name>` to the
   parameter the operation answered binds there; `$response.header.<name>` to the one header the
   response declares under that name in any case; and a `body` reference to the body whole, or to
   the chain of members its pointer walks from the root of every content of that body, which every
   content must walk alike. A root or a member typed as an alias of a model, as a schema that is a
   `$ref` alone lowers, is read as that model, through a chain of aliases of any length, as every
   step reading the finished document reads one.
4. Its `server` registers as a server at the link's own pointer, and its extensions and undeclared
   keys stay on it.

A link that does not lower whole is kept verbatim on its response under `openapi:links/<name>`
(`unimplemented`), as it resolved, with a finding at its entry in the links map:

1. An `openapi/invalid-link` warning when it names its operation both ways or neither, or by an
   `operationRef` that is no JSON pointer, or its target, a parameter it names or a value it reads
   names nothing the document declares or names it more than once, or a value breaks the
   runtime-expression grammar or reads a response's query or path.
2. An `openapi/unmodeled-link` info when the link is sound but reads what no link value spells: an
   operation of another document or one mounted more than once, a request value no parameter of the
   operation answered binds, a header the response does not declare once, a body the document does
   not describe, a member reached through an array index, a map, a union or any type but a model,
   members the contents of a body disagree on, a string an expression is substituted into, whether
   the expression keeps the grammar or not and whether the string is the value or sits within a
   list or an object the value holds, or a constant the IR has no value for.

- Cases: `response-links`, `body-alias`
- Codes: `openapi/invalid-link`, `openapi/unmodeled-link`
- Tests: `operation.TestLinks_AFindingKeepsTheLinkWhole`, `operation.TestLinks_ResolvedFormsLower`,
  `operation.TestLinks_EveryValueKindLowers`, `operation.TestLinks_ErrorsAndDefaultsCarryLinks`,
  `operation.TestLinks_ASharedResponseResolvesPerOperation`,
  `operation.TestLinks_MediaTypesDisagreeingOnAMember`,
  `operation.TestLinks_AHeaderTwoCasesDeclareIsNeither`,
  `operation.TestLinks_AHeaderIsReadOffItsOwnResponse`,
  `operation.TestLinks_LowerAlikeInEitherDeclarationOrder`,
  `operation.TestLinks_ReadAMemberThroughAnAlias`,
  `operation.TestLinksResolve_AllocatesLinearInWhatItReads`,
  `runtimeexpr.TestParse_ReadsTheGrammar`,
  `runtimeexpr.TestEmbeds_FindsAnExpressionInBraces`,
  `runtimeexpr.TestEmbeds_AllocatesNothing`,
  `runtimeexpr.TestBodyPath_WalksEveryContentToTheSameMembers`,
  `irindex.TestDocument_MemberAgreesWithMembers`,
  `irindex.TestDocument_WalkNamesEachMemberFromTheRoot`,
  `irindex.TestDocument_HeaderMatchesTheNameWithoutCase`,
  `irindex.TestDocument_ReadsOnceAndAllocatesNothingAfter`,
  `irindex.TestDocument_ABodyReadFlattensNoModel`,
  `irindex.TestDocument_MembersFlattensAModelOnceWhateverNamesIt`,
  `e2e.TestBodyAlias_ReadsTheSameInEitherOrder`,
  `e2e.TestBodyAlias_ReadsAnOperationInANestedGroup`,
  `openapi.TestRun_ReadsTheFinishedDocumentOnce`, `openapi.TestRun_AppendsNothingAfterAFirstAsk`,
  `e2e.TestUnpreservable_AnnouncementNeverOutrunsTheEntry`
- Status: partly built: a key beside a link's `$ref` other than `summary` and `description` is
  dropped with no record, as beside any other reference (#1321). A body whose model composes `m`
  models, read for `n` distinct members, costs `n` walks of the composition where a flattening
  would cost one (#1955).

## 12. Webhooks and callbacks

### `webhooks`

Each operation of a `webhooks` entry's path item lowers to an `Operation` mounted at its own
pointer, in the synthesized `webhooks` group, its HTTP binding's `Inbound` a webhook, with the
entry's key as `WebhookName` and no `URITemplate`, since the key names an event rather than a path.
Its `Auth` is what its own `security` states, and nothing when it writes none: the document's
`security` describes requests clients send, and a webhook is one the API sends
([auth](../ir/auth.md#inbound-operations)). Its `Servers` are likewise what it and its path item
state ([`path-item-servers`](#path-item-servers)), where the webhook is sent, and nothing of the
document's ([servers](../ir/servers.md#inbound-operations)).

- Cases: `webhooks`
- Tests: `operation.TestOperations_InboundOperationsNameOnlyTheServersTheyState`

### `callbacks`

An operation's `callbacks` lower to its HTTP binding's `Callbacks`: for each runtime expression of
each named callback, a `Callback` holding the callback's name and the expression as written and the
`OperationID`s of the operations its path item declares. Each of those lowers to an `Operation` of
its own, mounted at its own pointer below the declaring operation's
(`…/callbacks/<name>/<expression>/<method>`, the name escaped as one token), filed in the declaring
operation's group whatever its own tags or grouping extension state ([`tag-groups`](#tag-groups)),
its binding's `Inbound` a callback, with the expression as its `URITemplate`
([http-binding](../ir/http-binding.md#inbound-operations)), and inheriting no `security` and no
`servers`, as a webhook does ([`webhooks`](#webhooks)). A callback's operation may declare callbacks
in turn, which OpenAPI also gives as requests the API sends, and they lower the same way, listed on
its binding and filed in the same group, the deeper operations after the one declaring them, down to
an operation nested in four callbacks. Past that bound, which stops a callback naming itself through
a `$ref` from lowering without end, the deepest operation's `callbacks` are kept verbatim on its
HTTP binding as `openapi:callbacks`, of reason `degraded_lowering`, and reported as an
`openapi/degraded-construct` warning at that `callbacks` map. Each level's `$ref`s are charged as
any are ([`source-budgets`](#source-budgets)), so one naming its callback several times over, whose
copies multiply at each level, is refused once they pass the budget. A key is a runtime expression,
by the grammar each minor gives, text embedding runtime expressions in braces, as OpenAPI's own
example does, or a constant URL, which embeds none; one that is none of them is reported as an
`openapi/validation` error, of the class `invalid-format`, at the key
([`validation`](#validation)), and lowers as written.

- Cases: `callbacks`
- Codes: `openapi/validation`, `openapi/degraded-construct`
- Tests: `operation.TestCallbacks_NameWithSlashKeepsItsOwnKey`,
  `operation.TestCallbacks_DeclaredOnACallbackLower`,
  `operation.TestCallbacks_ACallbackNamingItselfStopsAtTheBound`,
  `openapi.TestCompile_ACallbackNamingItselfIsChargedAtEachLevel`,
  `operation.TestOperations_InboundOperationsNameOnlyTheServersTheyState`,
  `specrules.TestCheck_CallbackKeysAreRuntimeExpressions`

## 13. Security

### `security-requirements`

`components/securitySchemes` lowers to the Document's auth schemes, each under an ID derived from
its pointer, and a `security` list — the document's to the Service's, an operation's to the
Operation's — to an OR of ANDs: each requirement object one alternative, naming its schemes, each
with the scopes it lists ([auth](../ir/auth.md)). An operation that writes no `security`
inherits the document's, save a webhook or a callback, which inherits none
([`webhooks`](#webhooks)), and one writing `security: []` is public; the two stay apart, absent
against empty ([operations](../ir/operations.md)). The document's list holds the same two
spellings apart in `Service.Auth`.

A requirement's key names an entry of the source's `securitySchemes`, whichever document holds the
requirement, matched exactly, in the specification's order. A key that is the name of an entry is
that name, at every minor. From 3.2, which lets a key be the URI of a Security Scheme Object, any
other key is a reference, read against the document holding the requirement
([`references`](#references)), a bare word as a relative URI: one landing on an entry of the
source's `securitySchemes`, or naming one that resolves to nothing, names that entry, as its name
would, and one landing on a Security Scheme Object anywhere else, in the source or another document,
names that object, lowered once where it is declared, under the ID its position there derives
([identity](../ir/identity.md)), whichever requirement reaches it first. 3.0 and 3.1 define no URI
form, so there a key is a name alone. A name that reaches no mechanism lowers to a scheme of kind
`unresolved` ([auth](../ir/auth.md#unresolved-schemes)), one per name, and is reported as
`openapi/unresolved-security-scheme` at each requirement, quoting the key as written: a warning
where the key is a name, and an error where it is a URI that names nothing. A URI landing outside
the source's `securitySchemes` on an object that names no mechanism draws that object's own error
alone. Where a declared scheme that reaches a mechanism is a near miss of the name, the finding
names it, resolution staying exact: the first that holds of the same neutral name, the same letters
and digits in any case, and, for a name of 4 to 64 bytes where at most 64 declared schemes reach a
mechanism, a name one edit apart, an insertion, a deletion, a substitution or two adjacent runes
swapped, the least in byte order where several do. A key read as a reference that lands on nothing
adds why, in the words the reference's own report would use, and lowers to a scheme minted from the
key and the document writing it, so one key in two documents is two schemes. Nothing else about the
requirement changes: the option keeps its other schemes, its scopes and its place in the list, so an
operation stating its own requirement does not read as inheriting, and an option whose name reaches
no mechanism does not vanish from the options beside it. The finding is reported however the rest
lowers.

A name is a warning, though the specification requires it to correspond to a scheme, since the
document still says what it means ([`validation`](#validation)): the operation demands a credential,
by that name. An SDK asks its caller for that credential and never sends the service's in its place:
with none configured, a call takes the list's next option, and one left with no option is refused
unsent ([auth](../emitters/operations/auth.md#unresolved-schemes)). As an error, one such name kept
a project from generating any operation of the document, and the golden spec, where 4 of 4,159
operations name one, generated nothing (spec @5b7e5e40, morphic @dafb5a08). The document's own
`security` draws the same severity, since it says what it means there too, though a name nothing
declares there has every operation inheriting it ask for a credential. A name that only the document
holding the requirement declares draws it too, since a name is the source's, so the run passes
without the mechanism that document states. `--fail-on warning` fails the run on each of them, and a
triage rule can override the finding's severity to `error`, everywhere or at one requirement.

A URI that names nothing is an error, as a `$ref` that does is ([`references`](#references)): the
document it names may state the mechanism, which a file left out or a network failure would
otherwise drop from a run that passes. One naming an entry of no mechanism, or a reference whose own
`$ref` names nothing, is a warning beside the error at what it names. At 3.2 a key a component could
be named by, such as `ghost` or `schemes.yaml`, may be a mistyped name or a relative URI, and `./`
before it makes it a URI alone. It lowers as any key read as a reference does, and only its severity
turns on what is there: an error where a document by that name is read, and a warning where none is,
as for a name no entry declares. So a scheme file named that way passes the run where it is left out
or refused, for its size among other reasons, with a warning saying why it could not be read. A
declaration that names no mechanism is an error, as any REQUIRED field left out is.

A name holds whatever is beside it, whether or not it reaches a mechanism, since an option demands
every scheme it names: a value that reads as no list of strings lists no scopes, a warning from the
rule table for a `null` and an error for any other
([`requirement-scopes`](../parser-library.md#requirement-scopes)). A scope is the text an item
writes, so a plain date is one ([`undecoded-scalar`](../parser-library.md#undecoded-scalar)). The
scopes an option lists for one scheme are a set: a scope written again is kept once, at its first
occurrence, and reported as an `openapi/repeated-entry` warning at the repeat, naming the first.
Scopes compare as the text written, and each scheme's list folds on its own.

A name reaches no mechanism in three ways. No entry declares it, and the scheme records no pointer,
since no position writes it. Or its entry omits the field naming the mechanism — `type`, or for
`http` the `scheme` token — which is reported as an `openapi/incomplete-security-scheme` error at
the entry. Or its entry resolves to no object, whose `$ref` is reported as an `openapi/unresolved-ref`
error at the entry, and whose other shapes the rule table reports
([`minor-required-fields`](#minor-required-fields)). An entry lowers to that kind whether or not a
requirement names it, recording its pointer and keeping what it wrote: its `description` and
`deprecated`, the `summary` and `description` a Reference Object writes beside its `$ref`
([`reference-object-siblings`](#reference-object-siblings)), its `type` and each mechanism field
verbatim in `Unmodeled` under `openapi:<field>` (`degraded_lowering`), each reported as an info
`openapi/degraded-construct` at the field, and its extensions and undeclared keys as any scheme's are.
A `$ref` that reached nothing is kept the same way, under `openapi:$ref`, with only its error, but a
`$ref` that names nothing, a null or a list among them ([`references`](#references)), leaves the
entry read as left out. An entry written as no object holds no field to keep. A `security` entry
written as no object names
nothing, and so does one with no member whose `<<`, or a `<<` of a mapping it merges at any depth,
names no mapping, which merges nothing ([`merge-keys`](../parser-library.md#merge-keys)): each
lowers to no option, never the empty one, which would grant access the document never wrote. A list
holding nothing else, though it writes entries, collapses to nil, beside the rule table's error,
since `[]` would read as public. A `security` that is no list lowers as one left out, beside the
rule table's finding, a warning for a `null` and otherwise an error.

3.2's device flow lowers to `Flows` beside the other flows, and `oauth2MetadataUrl` to
`OAuth2MetadataURL`. An `oauth2` scheme whose `flows` declares no flow — `flows: {}`, only `x-*` and
keys that name no flow, or only flows written null — and that has no `oauth2MetadataUrl` lowers as
declared, reported as an `openapi/oauth2-no-flow` warning at the declaration; a `flows` left out,
null or no mapping is the rule table's to report instead
([`minor-required-fields`](#minor-required-fields)). The table states the rules this one reports, a
requirement naming no scheme and a scheme naming no mechanism, and leaves them to it.

- Cases: `security-schemes`, `security-or-and`, `security-root-empty`, `security-unresolved`,
  `oauth2-no-flow`, `security-states`, `security-root-absent`, `security-root-optional`,
  `repeated-tags-and-scopes`
- Codes: `openapi/oauth2-no-flow`, `openapi/incomplete-security-scheme`,
  `openapi/unresolved-security-scheme`, `openapi/unresolved-ref`, `openapi/repeated-entry`
- Tests: `auth.TestLowerSecuritySchemes_AnAbsentFlowsIsReportedAtTheDeclaration`,
  `auth.TestLowerSecuritySchemes_AnEntryNamingNoMechanismLowersAsUnresolved`,
  `auth.TestLowerSecuritySchemes_AnEntryNamingNoMechanismKeepsWhatItWrote`,
  `auth.TestLowerSecuritySchemes_AKeptTypeIsTheEntrysOwn`, `auth.TestLowerSecuritySchemes_ABrokenRefIsKept`,
  `auth.TestSecurityRequirement_AnUnresolvedMemberKeepsItsOption`,
  `auth.TestSecurityRequirement_UnresolvedKeySeverity`,
  `auth.TestSecurityRequirement_AMemberWhoseScopesDoNotReadStaysInItsOption`,
  `auth.TestSecurityRequirement_AScalarTheModelDoesNotDecodeIsAScope`,
  `auth.TestLowerSecuritySchemes_ARefTheModelDoesNotDecodeIsReported`,
  `e2e.TestSecurityUnresolved_ATaggedSchemeRefIsRefusedAndTheEntryLeftOut`,
  `auth.TestLowerSecuritySchemes_ABrokenRefKeepsTheDocsBesideIt`,
  `auth.TestSecurityRequirement_ASecurityThatIsNoListReadsAsLeftOut`,
  `specrules.TestCheck_ANullBesideARequirementsNameListsNoScopes`,
  `e2e.TestSecurityUnresolved_ANameTwoDocumentsUseIsOneSchemeOfTheSource`,
  `auth.TestSecurityRequirement_AnOperationsOwnUnresolvedListDoesNotInherit`,
  `auth.TestSecurityRequirement_ASoleNonObjectEntryCollapsesTheListToNil`,
  `auth.TestSecurityRequirement_AMergeNamingNoMappingIsNoOption`,
  `auth.TestSecurityRequirement_ASoleMergeNamingNoMappingCollapsesTheListToNil`,
  `auth.TestSecurityRequirement_AMergeChainIsReadToItsEnd`,
  `auth.TestSecurityRequirement_AJSONDocumentWritesNoMerge`,
  `auth.TestSecurityRequirement_ARepeatedScopeIsKeptOnce`,
  `auth.TestSecurityRequirement_A32KeyMayNameItsSchemeByURI`,
  `auth.TestSecurityRequirement_A31KeyIsAName`,
  `auth.TestSecurityRequirement_A32URIIsReadWhereverItLands`,
  `auth.TestSecurityRequirement_AURIIsReadInTheDocumentHoldingIt`,
  `auth.TestSecurityRequirement_ANameAndItsURIAreOneSchemeInEitherOrder`,
  `auth.TestSecurityRequirement_AKeyAnotherDocumentMintsStillNamesTheSourcesEntry`,
  `specrules.TestSecurityRules_AnswerAsTheTableDoes`,
  `auth.TestSecurityRequirement_AnUnresolvedNameNamesADeclaredNearMiss`,
  `auth.TestSecurityRequirement_NearMissAtEveryRequirement`,
  `auth.TestNearest_TakesTheFirstReadingThatMatches`,
  `auth.TestNearest_ReadsOneEditWithinItsBounds`, `auth.TestOneEditApart_CountsOneEdit`,
  `servicectx.TestFirstOccurrences_KeepsEachEntryOnceAtItsFirst`,
  `auth.TestAuth_RequirementsOrOfAnds`

### `security-scheme-fields`

A security scheme lowers from the mechanism fields its `type` defines: `in` and `name` for `apiKey`,
`scheme` and `bearerFormat` for `http`, `flows` and `oauth2MetadataUrl` for `oauth2`, and
`openIdConnectUrl` for `openIdConnect`. A mechanism field another type defines, written on a scheme
whose own type does not, is kept verbatim in the scheme's `Unmodeled` under `openapi:<field>`
(`degraded_lowering`), reported as an info `openapi/degraded-construct` at the field, rather than
filling the `AuthScheme` field of its name, which would give the mechanism a property it does not
define. The field is read where it is written, at the declaration a `$ref` entry names.

- Cases: `security-schemes`
- Codes: `openapi/degraded-construct`
- Tests: `auth.TestLowerSecuritySchemes_FieldsTheTypeDoesNotDefineSurvive`,
  `auth.TestLowerSecuritySchemes_KeptFieldsAndExtensionsShareOneMap`

### `oauth-flow-fields`

A flow field the flow's kind does not define — `authorizationUrl` beside a token-only flow,
`tokenUrl` on `implicit`, `deviceAuthorizationUrl` off the device flow — is kept verbatim in that
flow's `Unmodeled` (`degraded_lowering`), reported as an info `openapi/degraded-construct` at the
field, and never lowered into a field the flow lacks.

- Cases: `oauth-flow-fields`
- Codes: `openapi/degraded-construct`

## 14. Servers

### `servers`

The document's `servers` lower to `Document.Servers`, each server registered at the pointer of its
Server Object, as its ID's path and its provenance ([servers](../ir/servers.md)), and the service
names them, in order, on `Service.Servers`: `url` to `URLTemplate` as written, `description` to its
docs, 3.2's `name` to its `Name` ([`naming`](#naming)), each entry of `variables`, in the order
written, to a variable with its `default`, an empty string kept and none where the entry writes no
`default`, its `enum` and its `description`, and the server's `x-*` and undeclared keys to its own
`Unmodeled`. A document whose `servers` is absent or empty is served at the one server OpenAPI
supplies, at `/`, minted as `server/default` and recording no pointer, since nothing in the document
writes it. A name one servers list repeats — the document's, a path item's or an operation's,
compared as written at every version, since the parser reads `name` on each — is kept as declared on
both entries and reported as an `openapi/duplicate-server-name` warning at the repeat's name, naming
the first.

- Cases: `servers-variables`
- Codes: `openapi/duplicate-server-name`
- Tests: `servers.TestDuplicateServerName_BothServersLower`,
  `servers.TestRegistry_RootServesADocumentWithNoServersAtTheRoot`,
  `servers.TestRegistry_RootNamesTheDeclaredServersInSourceOrder`,
  `load.TestServerRepeats_ReportsEveryListTheSourceWrites`,
  `load.TestServerRepeats_ReportsOnlyANameOneListRepeatsExactly`,
  `servers.TestServerVariables_AnEmptyDefaultIsNotNone`,
  `e2e.TestCompile_AListInAnotherDocumentIsCheckedWhereItIsWritten`,
  `e2e.TestCompile_AServersListAtAPathItemLandingIsCheckedForRepeats`

## 15. Vendor extensions and policy

### `vendor-extensions`

An `x-*` key is legal on every object, so it is read at every object that admits one and kept
verbatim under `vendor_extension` ([`verbatim-preservation`](#verbatim-preservation)), with no
diagnostic. An object that lowers to a node with an `Unmodeled` map of its own keeps its extensions
there, unscoped. One that lowers to no node of its own is keyed by the path from its carrier down to
it, since several such objects reach one map and an unscoped key would leave the survivor to
lowering order ([unmodeled](../ir/unmodeled.md#keys)): on the Document, `openapi:info/x-*`,
`openapi:info/contact/x-*`, `openapi:info/license/x-*`, `openapi:externalDocs/x-*` and
`openapi:components/x-*`; on a tag's `TagDef`, `openapi:externalDocs/x-*`
([`tag-groups`](#tag-groups)); on the service, `openapi:paths/x-*`; on each operation, the path
item's `openapi:pathItem/x-*`, and `openapi:responses/x-*` and `openapi:externalDocs/x-*`; on the
HTTP binding, `openapi:callbacks/<name>/x-*`; on a content, `openapi:encoding/<part>/x-*` and
`openapi:itemEncoding/x-*`; on a schema's node, `openapi:xml/x-*`, `openapi:discriminator/x-*` and
`openapi:externalDocs/x-*`, a discriminator an `allOf` entry writes that the position's `Model`
holds keeping its own under `openapi:discriminator/x-*` as well ([`discriminator`](#discriminator)),
and one an `allOf` entry writes beside the union the position
lowers keeping its own on the `Union` holding it, `openapi:allOf/<n>/discriminator/x-*` at the
position and `openapi:discriminator/x-*` on one minted
([`union-beside-structure`](#union-beside-structure)); and on a security scheme,
`openapi:flows/x-*`. `<part>` and `<name>` are
escaped as RFC 6901 tokens, so a name the document chooses stays one segment
([unmodeled](../ir/unmodeled.md#keys)). A Link Object lowers to a link that holds its own, and one
kept verbatim keeps them inside its `openapi:links/<name>` entry ([`links`](#links)), as an encoding
entry naming no part keeps its own inside its `openapi:encoding/<key>` entry
([`multipart-encoding`](#multipart-encoding)); a path item that mounts no operation keeps its own
under `openapi:pathItem/<item pointer>/x-*` ([`path-item-servers`](#path-item-servers)). A key an
extension's value writes twice is kept at the copy the model reads and warned of once
([`verbatim-preservation`](#verbatim-preservation)). An extension whose value converts to no JSON
reaches the IR in no form, reported as an `openapi/degraded-construct` warning at the object
holding it.

- Cases: `extensions-x`, `inline-annotations`
- Codes: `openapi/degraded-construct`
- Tests: `operation.TestOperation_UnserializableExtensionStillWarns`,
  `operation.TestEncoding_PartNameWithSlashKeepsItsOwnKey`,
  `schema.TestAllOf_AnEntryIsKeptWithoutAnExtensionNoJSONHolds`
- Status: partly built: an object kept verbatim also keeps its extensions under a scoped key (#849).

### `unknown-keys`

A key an OpenAPI object neither defines at any minor nor admits as an `x-` extension is reported by
the rule table ([`validation`](#validation)) as an `openapi/unknown-object-key` warning at the key,
since the object's key set is closed and such a key is usually a misspelling of its neighbour. The
table walks every object the grammar reaches, lowered or not, so a key is reported once wherever its
object is written: in a component nothing references, an encoding nested in another or kept by
position, a kept link, a schema's `xml`, `externalDocs` or `discriminator`, a schema kept verbatim,
and beside a Reference Object's `$ref`, which defines only `$ref`, `summary` and `description`. A
key merged in through `<<` is placed where it is written, as the table places every field. A key a
later minor defines draws the later version's warning instead
([`later-version-construct`](#later-version-construct)), and a Schema Object's keywords are its
dialect's, below. The lowering keeps the key verbatim under `openapi:<key>` in the `Unmodeled` of the
node that carries the object (`out_of_scope`) and reports nothing; an object that lowers to no node
of its own is keyed beneath the scope its extensions use (`openapi:info/<key>`,
`openapi:pathItem/<key>`, [`vendor-extensions`](#vendor-extensions)). A path item's is judged like
any other, a value carrying a YAML anchor included. A schema keyword no field of the schema model names is kept the same way,
reported as an info `openapi/unknown-schema-keyword`, because JSON Schema obliges an implementation
to ignore a keyword it does not know, and a position that lowers to a shared node and carries no
property or parameter hoists an alias for it to land on, or over an object the `Model` composing
it, where that node would keep it, a value no JSON value holds being reported at the position;
`$comment`, `$dynamicAnchor` and
`$dynamicRef`, and 2019-09's `$recursiveAnchor` and `$recursiveRef` where the schema's dialect
defines them, are decided elsewhere and left out. A keyword the model names and the dialect the
schema is read in does not define, which only `nullable` is, where the nullable-inference policy is
off or does not read its value ([`nullable`](#nullable)), is kept the same way. One object contributes at most `unmodeled.MaxUnknownKeys` keys,
taken in byte order after the keys another reader already kept at the same pointer are set aside,
and the rest reach the IR in no form, reported as one `openapi/unknown-key-limit-exceeded` warning at the
object.
Two other outcomes also keep nothing and warn: `openapi/unmodeled-key-collision`, where
`openapi:<key>` is already held by a construct written elsewhere on a carrier two objects share, a
parameter's own key and its schema's keyword, whichever lowered first surviving; and
`openapi/unknown-key-unreachable`, where the key is merged in through a `<<` chain deeper than the
compiler's reader expands, so it reads no pair for it. A key merged in within that depth is read and
kept as a written one is. An object a rule keeps whole without reading it, such as an encoding
entry naming no part ([`multipart-encoding`](#multipart-encoding)), keeps its unknown keys inside
its entry, and the table reports each.

- Cases: `path-item-anchored-key`, `unknown-keywords-at-shared-nodes`
- Codes: `openapi/unknown-object-key`, `openapi/unknown-schema-keyword`,
  `openapi/unknown-key-limit-exceeded`, `openapi/unmodeled-key-collision`,
  `openapi/unknown-key-unreachable`
- Tests: `e2e.TestUnknownKeys_KeptAtEveryObject`,
  `e2e.TestUnknownKeys_SchemaAndObjectAreGradedApart`, `e2e.TestUnknownKeys_UnreferencedComponents`,
  `e2e.TestUnknownKeys_ObjectsKeptWhole`, `e2e.TestUnknownKeys_InsideAKeptSchema`,
  `e2e.TestUnknownKeys_ReportedOnceInEveryObjectAndMinor`,
  `e2e.TestUnknownKeys_MergedKeyIsPlacedWhereItIsWritten`,
  `e2e.TestUnknownKeys_SubObjectKeyMergedPastTheBoundIsReported`,
  `e2e.TestUnknownKeys_EveryKeptKeyIsReported`,
  `specrules.TestCheck_UnknownKeysAreReportedAtEveryObject`, `specrules.TestCheck_KeysBesideARef`,
  `unmodeled.TestUnknownKeysIn_BudgetBoundsWhatOneObjectContributes`,
  `unmodeled.TestUnknownKeywordsIn_AKeywordMergedPastTheBoundIsUnreachable`,
  `unmodeled.TestUndefinedKeywordsIn_KeepsWhatTheCallerNames`,
  `unmodeled.TestWritesUnknownKeyword_AsksWhatTheCensusWouldKeep`,
  `e2e.TestNullableInference_DisabledKeepsItAtASharedNode`
- Status: partly built: a parameter's key and its schema's keyword of one spelling share an entry
  (#396).

### `policies`

A fact the compiler fills by policy rather than reads off a keyword (invariant 6) is filled under
one model, which each policy's rule cites rather than restates: a promotion's
([`extension-promotion`](#extension-promotion)) and each inference's, as
[`discriminator-inference`](#discriminator-inference) and
[`idempotency-inference`](#idempotency-inference) are. Grouping
([`tag-groups`](#tag-groups), [`extension-groups`](#extension-groups)) is outside it, since it picks
how operations are arranged rather than filling a fact a node holds.

1. **Injection.** Each policy is one field of `Options`, a struct whose zero value is the policy
   switched on and whose `Disabled` switches it off, with a data member, such as the promotion's
   `Targets` or a list of media types, only where a caller sets one. Each policy also has a text
   option, a row of the compiler's one table of switches, which `false` turns off. It is spelled as
   the marker the policy leaves, but for two: `promotions`, named beside `promotion-targets` and
   `promotion-prefixes`, whose marker is `extension-promotion`, and `title-names`, which leaves none.
2. **Marking.** A fact is of one of three classes, which the `Inferred` list beside it tells apart
   ([promotion](../ir/unmodeled.md#promotion)): declared by a keyword, with no marker; promoted from
   an extension the document writes, marked `extension-promotion` on the node keeping the
   extension; or inferred from a convention, marked on the node holding it by a name for the fact
   in the form `<fact>-inference`, as `secret-inference` is. A flag a fact carries of its own, as
   `Pagination.IsInferred` and `Discriminator.IsInferred` are, says only that no keyword declared it,
   and the list says which of the other two classes filled it. A name is no such fact: the
   title-names policy marks no hint it gives, since a `Hint` with no `Source` is a suggestion
   already ([`naming`](#naming)), so its text option, `title-names`, spells the policy's name.
3. **Precedence.** Where several state a fact, a keyword decides first, then a promotion, then an
   inference, as a kind a conjunct declares decides before the one kind inference reads off
   another's shape keywords ([`shape-applicator`](#shape-applicator)); what a keyword's value states
   beside a promotion's key is the promotion's rule, as
   [`extension-promotion`](#extension-promotion) says of a `deprecated: false`. To an inference, the
   document has spoken wherever it writes a keyword, or a key a promotion maps to the fact's target,
   whatever its value: a value filled, one that failed to resolve, and an explicit `false` each keep
   the inference from filling that fact.
4. **Reports.** An inference filling a field the document leaves unsaid reports nothing. One whose
   reading replaces what the document writes, as an HTTP-date replaces the RFC 3339 text a written
   `date-time` names, reports an info `openapi/inferred-<fact>`. One whose trigger, the evidence its
rule reads, is satisfied where the document has not spoken, and which then declines to fill the
   fact, reports an info `openapi/ambiguous-<fact>` saying why.
5. **Placement and order.** A fact read once the document is whole is read in a package named for
   the fact or for the convention, which imports only `ir`, the compiler's `diag`, `ids` and
   `promotion`, and `irindex`, the one reading of the finished document every such step shares,
   and `runtimeexpr` where it reads an expression the document writes, and so nothing of the walks
   that built the document. The compiler's run reads them in one block, in one order: links
   ([`links`](#links)), then the document's root, whose kept keys a promotion may read, then
   promotions, then inferences, so an inference sees what every promotion filled. Nothing after the
   root follows a reference, as which components the root keeps turns on what was reached. The
   audits of what the policies read come last, once the document's own keys are merged in as well. A
   reading a node needs while it lowers, as nullable inference's ([`nullable`](#nullable)) and kind
   inference's ([`shape-applicator`](#shape-applicator)), or while the registry settles, as
   discriminator inference's, is made there instead.

- Tests: `openapi.TestSwitchOptions_NameEveryPolicy`, `openapi.TestDecodeOptions_TextReachesEveryField`,
  `promotion.TestPromoter_WritesSeesAKeyWhateverItSays`, `promotion.TestPromoter_WritesKnowsEveryTarget`,
  `promotion.TestPromoter_WritesSeesEveryDefaultKey`,
  `pagination.TestInferWalks_LeavesWhatAnExtensionSpeaksOf`,
  `deprecation.TestMessage_YieldsToWhatTheDocumentSays`, `httpconventions.TestRedact_LeavesWhatTheDocumentSays`,
  `httpconventions.TestIdempotency_ReportsWhatItCannotSettle`, `e2e.TestConventions_DisabledFillsNothing`,
  `openapi.TestSwitchOptions_EveryNameIsAMarker`, `openapi.TestDecodeOptions_RefusesARetiredName`,
  `e2e.TestMarkers_NameTheirOptions`

### `extension-promotion`

A vendor extension the promotion policy, `Options.Promotions` and the text option
`promotions` ([`policies`](#policies)), maps to a typed field is read into that field as
well as kept ([unmodeled](../ir/unmodeled.md#promotion) states the four rules a promotion keeps).
Its `Targets` replace the default mapping. A target reads a list of sources, each an extension key
and, where the key's value is an object holding several facts, the member of it to read. The list
is the precedence among the sources: the first source stating a value fills the field, and a later
one stating another is reported as an info `openapi/degraded-construct` at its own key. An absent
member states nothing, and a key with no members to read is reported the same way, once however many
sources read it. The node keeping the extension is marked as [`policies`](#policies) marks a
promotion, as is a use its `$ref`'s target lends a field to, and the extension stays in `Unmodeled`
untouched.

A carrier also reads the objects whose keys it keeps beneath a scope: an operation its path item
(`openapi:pathItem/`), and a parameter or a header the content entry it chooses (`content/<mt>/`)
and the schema of its spelling (`schema/` or `content/<mt>/schema/`). It reads them two ways, as
[annotations](../ir/annotations.md#what-a-reference-carries-down) reads a `$ref` target. A
single-sided fact, a redaction or a deprecation, holds where the carrier or any object it carries
states it, so a carrier's `x-sensitive: false` withdraws nothing its schema states, as it withdraws
nothing a `$ref` target states, and a deprecation's members fill from the nearest object stating
them. A valued fact, an operation's tier, a parameter's `allowReserved` or its pagination mark, is
the nearest statement's, the carrier's own first. The Unmodeled entry keeps its own provenance, so a
finding about a carried key sits at that key, and the carrier keeping it is the node marked. A
misfit behind a nearer statement of its key, which no reading takes, is still reported once at its
own key, for a redaction, a deprecation and an operation's tier; a parameter's `allowReserved` and
its pagination mark report only the nearest.

A source of a target stating that something is so, a deprecation, an open enum or union, a redaction
or a part of a page walk, may list the values that state it. Each is compared with a string's text,
or with a boolean's or a number's JSON, so `true` lists both `true` and `"true"`. A value it lists
states the fact, and any other states nothing. That other value is reported as an info
`openapi/degraded-construct` at the key, unless another source, of the same target or another, reads
it off the same member of the key, listing it or listing no values, whose reading then decides what
it is; a value every reader's list leaves out is reported by each target listing values there, as
none reads it. A key spelling openness `allow` or `disallow`, listed `allow`, opens an enum on
`allow` alone and reports `disallow` as it reports a misspelt `alow`, while the default's
`x-stability`, listed `deprecated` for a deprecation, leaves a `true` to the stability reading of
the same key, which reports it. A source with no list reads its target's own vocabulary, as below. A
key a pagination target reads is judged and reported as one statement of a page walk instead
([`extension-pagination`](#extension-pagination)).

A policy that would read less than it says is refused when the compile starts, as a Go error and no
diagnostic, since the mistake is the caller's and not the document's: a target outside the
vocabulary, a source whose key does not start `x-`, a list of values for a target reading a text, a
name or a tier, an owned prefix that is not `x-` followed by the start of a name, and targets or
prefixes beside `Disabled`. Beside the switch, a caller holding only text sets the mapping with the
option `promotion-targets`, the JSON object `Targets` encodes as, and the owned prefixes with
`promotion-prefixes`, separated by commas. The `extension-promotion` marker each node lists is the
record of what a run promoted.

The policy may own extension name prefixes, `Prefixes`, none by default. An extension under one
that the compiler reads no key of is reported as a warning `openapi/unknown-extension` where it is
written, naming the key it reads nearest it by edit distance, as the likeliest one it misspells:
owning `x-deprecated` reports `x-deprecated-reasn` and names `x-deprecated-reason`. The keys read are
each reader's own, the mapping's sources and, where grouping is by extension, the key and the
aliases key [`extension-groups`](#extension-groups) reads, never a second list of them, so owning
`x-forge` beside the default grouping by extension reports no `x-forge-aliases`. Each node's
`Unmodeled` is read once the document is whole, under whatever scope its keys are kept; an
extension inside an `Unmodeled` entry kept verbatim, such as a whole `allOf` entry, is a value of
that `Unmodeled` entry and is not read.

`Deprecation` is filled on an operation, a parameter, a header, a property, a type node or a
security scheme. A key can state the deprecation itself: the default reads `x-fern-availability`,
then `x-stability`, and lists their word `deprecated` as the one value creating the `Deprecation`,
whatever a `deprecated: false` beside it says, since a `false` states nothing
([`ref-use-site`](#ref-use-site)). Any other word, a tier among them, states nothing, and so does a
boolean, which names no tier either and is reported once by the stability reading below. A key
listing no values reads the text `deprecated` and a boolean `true` as stating it, `false` and any
other word as stating nothing, and reports any other shape. A member is filled on what is deprecated
by then, by a keyword, a key, or a schema it composes as its `Base` whose keyword or key deprecates
it, as a decorator over a deprecated target is ([annotations](../ir/annotations.md#decorators)), and on
anything else the key annotates nothing and stays where it is. `Message` reads
`x-deprecated-reason`, `x-stainless-deprecation-message` and the `description` of
`x-cfDeprecation`; `Since` reads `x-deprecated-since`; and `RemovalDate` reads `x-sunset`, the `date`
of `x-forge-sunset` and the `eol` of `x-cfDeprecation`.

A property, header or parameter naming a `$ref` reads the target's mapped keys beneath its own, as
[`ref-use-site`](#ref-use-site) merges the target's other annotations: a key beside the `$ref` wins
field by field and without a report, and the target is the end of the chain, so a schema between the
two lends nothing, as it lends no keyword. One holding a refinement
([`allof-refinement`](#allof-refinement)), or a `$ref` to one, reads along the chain its keywords
are read along, nearest first: any node on it stating a deprecation, by a keyword or a key,
deprecates the use, the nearest deprecated node lends its members, and any node asking for redaction
asks it of the use. A node a `$ref` still speaks on once a value set takes its type reads that
`$ref`'s keys the same way, as it reads its keyword. A key on the target stating a deprecation
counts as the target's `deprecated`, which no `deprecated: false` beside the `$ref` withdraws. A
target lends a member only where it is deprecated itself, by a keyword or a key: on a live target
the member annotates nothing, as it does anywhere, and a use deprecated on its own does not change
that. So the target's `Deprecation` is all a use reads of it, which is what the
[fold](../emitters/refine/decorators.md) of a 3.0 decorator over the same target reads, and what the
target's key cannot hold is reported where that key is written and read, once, with a use reading
past it in silence.

A value a member cannot hold, anything but text, is reported as an info `openapi/degraded-construct`
at the extension and not coerced, since the document means something else by the key. Empty text
states nothing, and neither fills a member nor blocks a later source. Other text of the right
JSON shape is taken as written: `x-sunset` fills `RemovalDate` and not `RemovalVersion` because the
header it echoes ([RFC 8594](https://www.rfc-editor.org/rfc/rfc8594)) is a date by definition, and
the mapping is where that reading is stated — the promotion does not then parse the date to confirm
it. No default key names `RemovalVersion`: a document stating a removal *version* names its own key,
per rule 1 of [unmodeled](../ir/unmodeled.md#promotion).

`Operation.Stability` reads `x-stability`, then `x-fern-availability`. `alpha` is `alpha`, `beta` and
`preview` are `beta`, and `stable` and `generally-available` are `stable`. What the deprecation
reads of a key, `deprecated` or `true`, names no tier and is not reported here; `legacy`, any other
word and any other shape are reported, once, and leave the field unset. Where the two keys disagree
`x-stability` wins, as the order decides and not the tiers, so `x-stability: stable` wins over
`x-fern-availability: beta`. That order is chosen for what the golden spec writes, where every
disagreement is `x-stability: beta` against `generally-available`, 47 operations (spec @319dc756), so
there it reads the less stable statement. It is the right call where the text can tell, as the 2 of
them whose own description says beta show, and none of the 2,636 operations marked generally
available alone says so. It over-reports where the mark sits on one method of a resource and not on
its neighbours, as `GET` and `PUT` of `/accounts/{account_id}/access/apps/{app_id}` carry it and
`DELETE` does not, which reads as a mark on a payload and not on the operation. A consumer gating on
the tier hides such an operation, and the report on each disagreement and the kept entries are what
let it audit that.

`x-sensitive` asks for redaction as `format: password` does ([`password`](#password)), and lands
where that does: `Sensitive` on the node a position owns, `Secret` on a property, header or parameter
that owns none, the target of a `$ref` lending it to the use. `true` writes it, `false` states
nothing, and any other shape is reported. A `false` clears neither a `format: password` nor what a
`$ref`'s target asks for, though on a parameter or a header it hides a `true` on its own schema, as
the two share one entry.

`Enum.Closed` is the one target whose fact is stated by a key being *present* rather than by a
value, so a value is not read as a statement there. Its default key, `x-extensible-enum`, writes the
member list as its own value, and a list of members says nothing about openness that the key naming
it has not already said; the promotion therefore clears `Closed` on presence. A boolean value is the
one shape that does state openness by itself, and an explicit `false` is read as written rather than
inverted. Only openness is ever promoted: a schema's `enum` is closed by definition, so a document
declares the open case or nothing, and the mapping names that fact rather than the field's own
polarity. A document that writes `x-extensible-enum` *instead* of `enum` lowers to no `Enum` at all
and there is no node to open — minting one from a vendor key would be a compiler reading a member
list out of an extension, not a promotion, so the entry is left for a consumer that wants to.

`Union.Closed` is read the same way, by presence, through the target `union.open`: a `oneOf` or
`anyOf` is closed by definition, so a document can only declare the open case. No default key names
it, since no spelling for an open union has become common, so a union opens only under a mapping
that names its key. The union a mixed `enum` lowers to ([`enum-const`](#enum-const)) reads
`enum.open` instead, as the enum would, since a target names what the document writes, whatever
node holds it: `x-extensible-enum` opens it under the default mapping, a `union.open` key does not,
and on a `oneOf` the enum's key opens nothing. Each node reads one target, so no fact is read twice,
where one reading could override what the other reports. No default source lists the values
stating openness, as no key spelling it by a word has become common: a mapping naming one lists
them, and reads any other value as closed and reports it.

`Server.Name` reads `x-fern-server-name` on a server its document names in no other way, as no
server below 3.2 can be named: a 3.2 `name` is the document's own and the key does not override it.
Text names the server, which then carries the name as a declared one does, and empty text names
nothing, leaving the hint its URL gives. `OAuthFlow.TokenEndpointAuthMethods` is read through the
target `oauthFlow.tokenEndpointAuthMethods`, from the flow its key is written on, a string naming
one method and a list of strings several. No default key names it, as no spelling has become
common, and a list holding empty text or a method twice, which no set of names holds, is reported
as any other shape is. The methods are taken as written, as the registry naming them is open. The
flow, which has no `Provenance`, lists the marker in its own `Inferred`.
`HTTPParamBinding.AllowReserved` is read through the target `parameter.allowReserved` on a
parameter writing no `allowReserved`, which decides for itself, `true` asking for it and `false`
asking nothing. No default key names it either: the keyword states it wherever 3.2 applies it, and
a document below 3.2 reserving it at a path names its own key. The parameter lists the marker, as a
consumer reaches its binding from it.

`Deprecation.ReplacedBy` is read through the target `deprecation.replacedBy`, which no default key
names either, since no spelling for a replacement has become common. A mapped key's string, or list
of strings, names each replacement as the document names an entity of the node's class: an operation
by its `operationId`, a parameter of the same operation as a link's key names one (`<in>.<name>` or
a name one parameter carries), a header by its name among the headers beside it, a response's or
those an encoding gives a part or a stream's items, in any case, a property by its name within its
model, a schema by its name under `components/schemas`, and a security scheme by its key. A property
whose schema lowers to a type of its own, such as an inline object or enum, is deprecated on that
type ([`docs-and-deprecation`](#docs-and-deprecation)), so a name there is read as a schema's. The
names are resolved once the document is whole, since a replacement may be declared after what it
replaces, and they fill the field all or none: a name that names nothing, names more than one
entity, or names the node itself, leaves the field unset and is reported as an info
`openapi/degraded-construct` at the key, as no entity is picked from several. As a deprecation's
other members, a replacement on a node that is not deprecated annotates nothing, and it is read from
the node's own keys alone, never lent by a `$ref`'s target, whose class is another.

`stream.terminator` and `stream.condition` fill a stream's `Terminator` and `Condition`
([`streaming-media`](#streaming-media)), and `operation.paramChoices` the choices among an
operation's parameters ([`mutually-exclusive-parameters`](#mutually-exclusive-parameters)). A key
any of them reads that states nothing it can fill, a value
of another shape among them, is reported as an info `openapi/unpromoted-extension` at the key,
saying why.

- Cases: `extension-promotion`, `extension-stability`, `extension-redaction`, `extension-server-name`, `carried-keys`
- Codes: `openapi/degraded-construct`, `openapi/unknown-extension`, `openapi/unpromoted-extension`
- Tests: `promotion.TestPromoterDeprecation_ValueThatIsNotTextIsReported`,
  `promotion.TestShadowed_ReturnsWhatCarriedPassesOver`,
  `operation.TestPromotion_AMisfitBehindANearerKeyIsReported`,
  `promotion.TestPromoter_ValuesNameWhatStatesTheFact`,
  `promotion.TestPromoter_AValueAnotherTargetReadsIsItsToReport`,
  `promotion.TestPromoter_ACallersValuesAreCopied`,
  `promotion.TestPromoter_AReferentsKeyDeprecatesTheUse`,
  `promotion.TestPromoter_ADeprecatedBaseHomesTheNodesMembers`,
  `promotion.TestTargets_ListsEveryDeclaredTarget`,
  `promotion.TestExtensionPromotionsCheck_Refusals`,
  `promotion.TestExtensionPromotionsCheck_AcceptsWhatReadsAsWritten`,
  `promotion.TestListsValues_NamesTheTargetsStatingAFact`,
  `promotion.TestUnreadExtensions_ReportsAnOwnedKeyNoSourceReads`,
  `promotion.TestUnreadExtensions_NamesNoKeyAMappingDoesNotRead`,
  `promotion.TestUnreadExtensions_TheGroupingKeyIsRead`,
  `promotion.TestUnreadExtensions_TheAliasesKeyIsRead`,
  `servicectx.TestGroupingExtension_KeysAreWhatGroupingReads`,
  `e2e.TestPromotion_AnOwnedPrefixIsJudgedAtEveryNode`,
  `e2e.TestPromotion_AnOwnedPrefixCountsEveryGroupingKeyRead`,
  `promotion.TestServerName_ReadsTheDefaultKey`,
  `promotion.TestTokenEndpointAuthMethods_ReadsASet`,
  `promotion.TestAllowReserved_OnlyTrueAsksForIt`,
  `operation.TestLowerParameter_AKeyAsksForReservedExpansion`,
  `servers.TestLowerServer_AKeyNamesAServerTheDocumentNamesNot`,
  `auth.TestLowerSecuritySchemes_AMappedKeyStatesTheTokenEndpointsAuthentication`,
  `schema.TestUse_ADecoratorOverADeprecatedBaseReadsItsMembers`,
  `openapi.TestCompile_RefusesAPromotionPolicyItCannotRead`,
  `openapi.TestDecodeOptions_TextReachesEveryField`,
  `promotion.TestPromoterDeprecation_KeyStatesIt`,
  `promotion.TestStability_ReadsEachWord`,
  `promotion.TestPromoterRedaction_OnlyTrueWrites`,
  `promotion.TestEnumOpenness_WritesNothing`,
  `promotion.TestUnionOpenness_OpensOnAMappedKey`,
  `e2e.TestPromotion_AMappedKeyOpensAUnion`,
  `e2e.TestPromotion_AMixedEnumsUnionReadsTheEnumTargetAlone`,
  `promotion.TestPromoter_ReadsSourcesInPolicyOrder`,
  `promotion.TestPromoter_MemberReadsOneFactOfAnObject`,
  `promotion.TestPromoter_ReferentFallsBackBeneathOwnKeys`,
  `promotion.TestPromoter_ReferentReadsWhatASchemaOffersAsFallback`,
  `promotion.TestExtensionTarget_EveryTargetIsInThePromotionTable`,
  `promotion.TestPromoter_ReadsReplacementNames`, `irindex.TestParamIndex_NamedReadsALocationQualifiedName`,
  `deprecation.TestResolve_NamesEachReplacementInItsNodesScope`,
  `deprecation.TestResolve_ANameNamingNothingFillsNothing`,
  `deprecation.TestResolve_ANameNamingSeveralFillsNothing`,
  `e2e.TestPromotion_ReplacementsResolveOnceTheDocumentIsWhole`,
  `e2e.TestPromotion_RemovalDateAndVersionAreSeparateFacts`,
  `e2e.TestPromotion_AUseReadsItsReferentsKeys`,
  `e2e.TestPromotion_ARefinementFallsBackToWhatItRefines`,
  `e2e.TestPromotion_ALostRefFallsBackToTheNodeItIsWrittenOn`,
  `e2e.TestPromotion_ADecoratorMatchesTheRefItWraps`,
  `e2e.TestPromotion_UsesHoldTheirOwnAnswerInEitherOrder`,
  `e2e.TestPromotion_AContentCarrierReadsTheEntryItChooses`, `promotion.TestCarried_ReturnsOwnWhereNothingIsCarried`,
  `promotion.TestCarried_TheOwnKeyBeatsTheScopedOne`,
  `promotion.TestWithOwnCarriedState_ASingleSidedFactHoldsWhereAnyStatesIt`,
  `e2e.TestCarriedKeys_AnOperationReadsItsPathItemsTier`
- Status: partly built: a redaction key beside a `$ref` or an `allOf` over an
  object lands on the decorator the use lowers to, whose `Sensitive` keeps it a type of its own,
  where beside a `$ref` to a string it lands on the carrier (#2061); a schema a use names
  between it and the end of its chain lends no key, as it lends no keyword (#1029); and a key inside
a `oneOf` kept verbatim beside the rest, as the base of a hierarchy keeps the union of its subtypes
  ([`union-beside-structure`](#union-beside-structure)), reaches no field.

### `mutually-exclusive-parameters`

The promotion target `operation.paramChoices` ([`extension-promotion`](#extension-promotion)),
read by default from `x-mutually-exclusive-parameter-groups`, fills `Operation.ParamChoices`
([choices among parameters](../ir/operations.md#choices-among-parameters)) once the document is
whole. The key holds the convention's object, from a choice's name to
`{optional: <boolean>, variants: {<variant's name>: [<parameter name>, …]}}`, read whole; `Required`
is `!optional`. A parameter name is resolved as a link's `parameters` key is, `<in>.<name>` or a
name one parameter carries, among the operation's parameters, a path item's included. Choices and
variants come out sorted by name, whatever order the document writes them in, and a variant's
parameters in its list's order. The operation's `Params`, its bindings and every reference to a
parameter are untouched, and no parameter or type is made. The first source whose key the operation
writes is read, whatever it holds; a later source's key writing the same value reports nothing, and
one writing another is reported and not read. The key stays verbatim, `vendor_extension`, and the
operation lists `extension-promotion` in its `Provenance.Inferred` where a choice is filled.

Each choice is filled whole or not at all, and one written badly leaves the others in place. Each
refusal is one info `openapi/unpromoted-extension`, at the most specific coordinate:

| The document writes | Reported at |
|---|---|
| a key value that is no object, a list of lists among them | the key |
| a choice that is no object | `<key>/<choice>` |
| no `optional`, or one that is no boolean | `<key>/<choice>`, or `…/optional` |
| no `variants`, one that is no object, or fewer than two variants | `<key>/<choice>`, or `…/variants` |
| a variant that is no list of strings, or an empty one | `…/variants/<variant>` |
| a name naming no parameter, or several | `…/variants/<variant>/<index>` |
| a name twice in one variant | `…/variants/<variant>/<index>`, the later |
| a parameter every request carries that some variant lacks | `<key>/<choice>` |

The last is refused because the choice would be false: a request picking another variant carries
the required parameter. Alternatives among a request body's members are out of scope: a schema
states them with `oneOf`, and they lower as the body's type, so the convention's body key is not
read.

- Cases: `param-choices`
- Codes: `openapi/unpromoted-extension`
- Tests: `e2e.TestParamChoices_FillsChoices`, `e2e.TestParamChoices_ChangesNothingElse`,
  `e2e.TestParamChoices_SourceOrderDecidesNothing`, `e2e.TestParamChoices_LeavesAChoiceItCannotRead`,
  `e2e.TestParamChoices_ReadsNothingOfAKeyThatIsNoObject`, `e2e.TestParamChoices_FollowsThePolicy`,
  `e2e.TestParamChoices_ResolvesAPathItemsParameter`,
  `e2e.TestParamChoices_ConformanceReadsTheSameInEitherOrder`,
  `paramchoice.TestPromote_ReadsEachChoiceWholeOrNotAtAll`,
  `paramchoice.TestPromote_FillsAChoiceEveryVariantOfWhichCarriesARequiredParameter`,
  `paramchoice.TestPromote_ReadsNoKeyThatIsNoObject`,
  `paramchoice.TestPromote_ReadsNothingWhereNoKeyIsWritten`,
  `promotion.TestStatementOf_ReadsTheFirstSourceWritten`

### `extension-pagination`

A page walk an extension declares fills `Operation.Pagination`
([extension-promotion](#extension-promotion)), read once the document is whole, since its values are
members of response bodies. Each field is a target of the policy: `pagination.cursor`,
`pagination.offset` and `pagination.page` the input continuing a walk of strategy `cursor`, `offset`
or `page`, `pagination.limit` the page size, and `pagination.items`,
`pagination.nextCursor`, `pagination.nextLink`, `pagination.totalCount` and `pagination.totalPages`
the page values of the same names, and `pagination.hasMore` the flag a page states that another
follows, which fills `HasMore` and ends the walk by it alone, `Stop: [no_more]`, and which no
default source reads. A source listing no values holds, on the operation, an expression naming the
value: an OpenAPI runtime expression, `$request.query.<name>`, `$request.path.<name>`,
`$request.header.<name>` or `$request.body` and a pointer for an input, and `$response.body` and a
pointer or `$response.header.<name>` for a page value, or the shorthand `$request.` or `$response.`
and a dotted chain of names, the first of an input a parameter's where one parameter carries it and
the request body's member otherwise. A source listing values marks the node its key sits on as the
value its word names: a parameter, a property, a response header, or the type one of them names,
found from the request, its parameters and its body, or from each success response's headers and
body, nearest the body's root. The default reads both conventions: the `cursor`, `next_cursor`,
`results` and `next_uri` members of `x-fern-pagination`, and the `purpose` of
`x-stainless-pagination-property`, whose `next_cursor_param`, `next_cursor_field` and `items` mark
the cursor, the next cursor and the items. Neither reads an offset or a page number by default,
since each convention leaves to its own configuration which of the two its walk counts.

A page value is one member of every success response declaring a body, of each of its media types,
and a header one of every success response, whether an expression or a mark names it, as a pager
reads whichever arrives. A media type that streams
([payloads](../ir/payloads.md#a-content-that-streams)) is a sequence of frames and no page, so it is
not read, and a response every media type of which streams declares no page body, as one declaring
no body does not. A value that a response or a media type holds at another member, or not at all, as
a header two success responses each declare does, resolves to nothing, as does a value a mark finds
at two members as near the root, or at a header and a member of one response. A body or a member
typed as an alias of a model is read as that model, as a link reads one ([`links`](#links)). The
fields fill a pagination whole or not at all: a value that resolves to nothing, two inputs
continuing the walk, a cursor beside no next cursor or a next cursor beside no cursor, an offset or
a page number beside no items, which a pager counts to advance an offset and to end either walk
([pagination](../emitters/operations/pagination.md#what-a-pager-sends-next)), and a walk with
neither an input nor a next link are each reported as an info `openapi/degraded-construct`, at the
value or at the operation, and leave the field unset. The pagination sets its own `IsInferred` and
states no `Stop`, which no extension of either convention states, and each node whose key it read
lists the marker `extension-promotion`. A later source of a target naming another value than the
first is reported and loses, as for every target. An operation holding a pagination already is not
read.

What a key holds is one statement to every source of a pagination target reading the key the same
way, as an expression or as a mark, and is one of three things. It states part of a walk where it is
an object holding a member a source reads, or, for a source reading the value whole, that value: an
expression, written as a string, or a word a source lists, each read as above. `false` states that
no walk, or no value of one, is there: nothing is read from it and nothing is reported. Any other
value states nothing a source can read: `true` beyond the operation, null, a string, a number or a
list where the sources read a member; an object holding none of the members they read, such as
`{}`; an expression that is no string or is empty; and a word none of the sources of its member
lists. Each is reported as an info `openapi/degraded-construct` at the key, or at the member read,
once however many sources read it, saying that the key, being written, keeps an inferred pagination
off where it is read. A word one source lists is reported by none of the others, even where only a
source reading the other side of the walk lists it.

An operation writing a key `true`, where its sources read a member, reads the walk the document's
root states under the same key, as though the operation had written the root's object; the
operation keeps its `true` and lists the marker where a pagination is filled, and the root's entry
stays kept, no field of the `Document` being filled from it. This is the rule of every
member-reading pagination source, not a field of the source. A root writing no such key, or a value
that is no object, a root `true` being followed no further, states no walk, and the operation is
stated all the same: the former is reported as an info `openapi/unpromoted-extension` at the
operation's key, the latter at the root's key, so every operation writing `true` shares one finding.
A `true` beside the same key its path item writes, which the operation keeps as
`openapi:pathItem/<key>`, reads the path item's statement before the root's: it is the nearer one,
and the root's is not taken in its place, so a path item's value that is no object is reported at
its own key. A statement is never carried otherwise: an operation writing nothing has not opted in,
whatever its path item or the root states, and its inference is unchanged.

A pagination is read in the precedence [`policies`](#policies) gives, so no inference
([`pagination-policy`](#pagination-policy)) fills one the document spoke of. OpenAPI writes no
pagination keyword, so the document has spoken of an operation's pagination wherever it writes a key
a source of a pagination target names, where this rule reads that source: on the operation for an
expression, and for a mark on a parameter, a member of the request's body or of a page's, a success
response's header or the type one of them names, however many operations reach it. A value filling a
pagination, one resolving to nothing or refused, `false`, and one stating nothing a source can read
speak alike. `pagination.Promote` returns the operations it reads that so speak, by ID, as the set a
step inferring a pagination reads in place of their extensions, and marks no node for a pagination
it does not fill. A key written anywhere else, such as on an error response, in a media type that
streams, or as a mark on the operation itself, is read by no source, so it speaks of nothing.

- Cases: `extension-pagination`, `body-alias`, `extension-pagination-root`
- Codes: `openapi/degraded-construct`, `openapi/unpromoted-extension`
- Tests: `pagination.TestPromote_FillsWhatTheExtensionsDeclare`,
  `pagination.TestPromote_ReportsWhatFillsNone`,
  `pagination.TestPromote_ReadsEverySuccessResponse`,
  `pagination.TestPromote_ReadsNothingOffPolicy`,
  `pagination.TestPromote_SaysWhichOperationsSpeakOfAPagination`,
  `pagination.TestPromote_ReportsEachValueAKeyHolds`,
  `pagination.TestPromote_StatedReadsEitherSidesKey`,
  `pagination.TestPromote_StatedIsIndependentOfDeclarationOrder`,
  `pagination.TestPromote_StatesNothingOffPolicy`,
  `pagination.TestPromote_ReadsNoOperationHoldingOne`,
  `pagination.TestPromote_ReadsAHeaderOffItsOwnOperation`,
  `pagination.TestPromote_AllocatesLinearInWhatItReads`,
  `pagination.TestPromote_ReadsAPageThroughAnAlias`,
  `irindex.TestDocument_APromotionNoMemberMarksFlattensNoModel`,
  `irindex.TestDocument_ListsEveryOperationOnce`,
  `pagination.TestMarker_AUseOfATypeTheRegistryLacksMarksNothing`,
  `promotion.TestPageStatementOf_ReadsAnExpressionOrAMark`,
  `promotion.TestPageStatementOf_ReportsWhatStatesNoValueOfAWalk`,
  `pagination.TestInferWalks_LeavesWhatAnExtensionSpeaksOf`, `pagination.TestPromote_FillsTheFlag`,
  `pagination.TestPromote_ReadsTheRootForTrue`, `pagination.TestPromote_TrueWithNoRootStatement`,
  `promotion.TestPageStatementOf_ReadsTheRootForTrue`, `pagination.TestPromote_TrueReadsThePathItemFirst`,
  `pagination.TestPromote_AnOperationWritingNoKeyReadsNeitherItsPathItemNorTheRoot`

### `pagination-policy`

OpenAPI has no keyword for pagination, so where no extension speaks of an operation's walk, the
operation states it only by the names it uses, which the pagination-inference policy,
`Options.PaginationInference` and the text option `pagination-inference` ([`policies`](#policies)),
reads. It reads each operation the client sends, a webhook or a callback being one it receives, once
the registry is whole, and yields as [`policies`](#policies) orders every inference: an operation
holding a `Pagination`, or one whose extensions speak of a pagination where
[`extension-pagination`](#extension-pagination) reads them, is neither read nor reported, as the
document has answered for it. Under a promotion policy mapping no pagination target,
`promotions=false` among them, no key is read, so no extension speaks and the policy reads
every operation. A name is compared by its canonical words (`Naming.Canonical`), so `pageSize` and
`page_size` are one name:

1. **Where a walk continues** is a place named `page` or `page_number`, under the `page` strategy;
   `offset`, under `offset`; `cursor`, under `cursor`; or `page_token`, `next_token` or
   `continuation_token`, under `token`. It is `InputCursor`, and a place named `per_page`,
   `page_size` or `limit` beside it is `InputLimit`. A place is a query parameter; a member of an
   object query parameter, one bound in the query or as the query string whose type resolves to a
   model, one level down, an `InputPath` naming the parameter and the member; or a member of the
   request body's root that every content holds, an `InputPath` naming the member alone. An object
   parameter is read through its members: where one of them names a continuation or the page size,
   its own name gives it no role, so a JSON:API `page` holding `offset` and `limit` is one `offset`
   walk, and a `page` or a `filter` holding only `limit` beside a `cursor` parameter is that
   cursor's walk with the member its page size; where none does, its name is read as any
   parameter's. Each place is a value a walk sends or counts
   with: its type, read through alias scalars, is a plain number of any kind or a plain string, the
   text a number is sent as, and not an enum, a constant or an encoded string, whatever values it
   holds. A `page` sent as a string is read only where the default or an example of its parameter or
   member is a whole number, as some APIs name an opaque page token `page` too. A name such as
   `after`, `marker` or `starting_after`, which names a cursor in one API and a filter or an ID in
   another, is not read. Two places naming a continuation, or two naming the page size, leave the
   walk undecided, each named.

   A walk sends its operation again for each page, so the method decides what is read. A `GET` or a
   `QUERY`, which asks for no change on the server, is read from any place. A `POST` is read where a
   member of its body names a `page`, `cursor` or `token` continuation, or a query parameter names
   any, and settles only where all of these hold, each failing one reported with its own reason:
   where the walk continues is a member of the request body, since a `POST` taking its path item's
   page parameters, as one creating a resource does, would create it once per page; the strategy
   is `page`, `cursor` or `token`, a body `offset` being no trigger and drawing nothing, as it is
   often an identifier; a `page` walk names its page size in the body too; a `cursor` or `token`
   walk's next cursor is named as the cursor with `next` before it, never as the cursor itself, as
   a create answers with what it was sent; the items are the list named as items at the page's root,
   or the page is a list, the fallbacks of a model holding them or of the one list being left out;
   and every success response declaring a body is a `200`, as a `201` says a resource was created
   (RFC 9110 §15.3.2). Any other method, whose body states what to store, change or remove, is read
   as no walk, and one whose query parameters name a continuation is reported. Which declaration a
   body member takes where two `allOf` entries declare it follows their order, so a body composing
   `page` as an integer in one entry and a string in another is a walk in one order and undecided
   in the other.
2. **A page** is the body of each content of each success response, the `Default` aside, and each
   must hold what the walk reads at the same members, as a pager reads whichever arrives. One with
   no body, such as a `204` or a `304`, holds none and is not read, as a pager ends at it as at an
   empty page ([other responses](../emitters/plan/responses.md#other-responses)), and a content that
   streams ([payloads](../ir/payloads.md#a-content-that-streams)) is a sequence of frames and no
   page, so it is not read either. A path starts at
   the body whole. A list body holds the items whole, an `Items` with no segment, and no next
   cursor. A model's members are read across its composition (`ir.FlattenedProperties`), each
   as the declaration the flattening takes, which is the type a page decodes it as, and its items
   are the one list member named `result`, `results`, `data`, `items`, `records`, `entries` or
   `values`; where no list is so named, the one list the one model member so named holds; else the
   body's one list.
3. **The next cursor** of a `cursor` or a `token` walk is `NextCursor`: the one member of the body,
   or of a model a member of it holds, of the cursor's own primitive, named as the cursor with
   `next` before it, or, where no member is so named, as the cursor itself, since a page naming
   both echoes the cursor it was sent beside the next, or, for a cursor that is no string, `next`.
   A plain string `next` beside a string cursor may be the cursor or a link, so where it is
   alone the walk is undecided. Where the body names none, the next cursor is the response header
   every success response declares once whose canonical name, a leading `x_` aside, is the
   cursor's with `next` before it, or the cursor's own, a `NextCursor` whose `Location` is `header`; a
   next cursor the body and a header both name leaves the walk undecided. A `POST` reads no header
   next cursor, as its next cursor is the page's member named as the cursor with `next` before it
   (point 1). Such a walk lists
   `no_next` in `Stop`, as an empty next cursor names no page; a walk under `page` or `offset` lists
   none, a page holding no
   items ending it whatever `Stop` lists
   ([pagination](../emitters/operations/pagination.md#where-a-page-walk-ends)).
4. **The flag** of a `cursor` or a `token` walk is `HasMore`: the one boolean member of the body, or
   of a model a member of it holds, named `has_more`, `has_next`, `has_next_page` or
   `is_truncated`. The walk then ends by it and lists `no_more` alone, the page's own statement of
   where the walk ends, since a page may keep handing back a cursor past its last. Flags are counted
   by member, so one name at two places is two, and two flags leave the walk undecided, as taking
   the first met would end it at the wrong one and turn on declaration order. A boolean beside the
   next cursor under another name, a bare `truncated` among them, leaves it undecided too: it may
   say more follows or that a result was cut short for good, and a pager ending there would drop
   pages. A flag further down, or in a header, is not read, and a walk under `page` or `offset`
   reads none.
5. **The totals** are `TotalCount`, the one member named `total_count`, and `TotalPages`, the one
   named `total_pages`, each of a type a walk counts with, in the body or in a model a member of it
   holds. A page naming none or several states no total, and the field is unset.
6. **The links** are `NextLink`, the one member named `next_link` typed as a string or a `url`,
   else the one named `next` typed as a `url`, and `PrevLink`, the one named `prev_link` or
   `previous_link` typed as either, else the one named `prev` or `previous` typed as a `url`, in the
   body or in a model a member of it holds. Beside a walk an input continues they are facts of the
   page, which change neither its strategy nor what is reported; a link the contents hold at
different members, or none or several of, is left unset, and the walk is left as it is. `FirstLink`,
   `LastLink` and a flag for a link walk are not read.
7. **A link walk** is read where no place names a continuation, on a `GET` or a `QUERY`, and the
   response is the only evidence, so it must look like a page and nothing else: the root of each
   content holds one list named as items or `value`, the name the next-link convention pairs with
   `nextLink`; the links of point 6, at the root; and beyond those only whole-number counts named
   `count`, `total`, `total_count` or `total_pages`. Any other member, a `title` or an `id`, makes
   it a resource that links to its neighbour, and no walk; a link below the root, or a count that is
   no whole number, the same. Such a page stating a next link is a `next_link` walk: `NextLink`,
   `PrevLink` where stated, `Items`, the totals of point 5 and `Stop: [no_next]`. Such a page, or a
   list, stating none, where every success response declaring a body declares a `Link` header of a
   plain string type (RFC 8288), is a `link_header` walk, with `Items`, the totals and `Stop:
   [no_next]`, the strategy reading the header's `next` link. A response that states a link and is
   no page triggers nothing and draws no finding; beside an input that continues the walk, a `Link`
   header changes nothing.

What the policy fills is marked as [`policies`](#policies) marks an inference: `Pagination.IsInferred`
is set, and the operation's `Provenance.Inferred` names `pagination-inference`. An operation whose
query parameters name where a walk continues and that the policy cannot settle gets no `Pagination`,
never a guess, reported as an info `openapi/ambiguous-pagination` at the operation's declaration
naming what stops it: a method other than `GET`, `QUERY` and `POST`, a condition a `POST` fails,
two places naming a continuation or a page size, one of a type a walk does not send, a `page` string
with no whole number for its
default or an example, no success response or none with a body, a body that is neither an object nor
a list, items or a next cursor it names none or several of, two flags, a boolean beside the next cursor
named as none, a next cursor the body and a header both name, a plain string `next` beside a string
cursor, a link walk's page stating a next link and a `Link` header, or bodies holding the page at
different members. A path item mounted twice is reported once, at the
declaration both mounts share.

- Cases: `pagination-inferred`, `pagination-flag`, `pagination-body`, `pagination-links`
- Codes: `openapi/ambiguous-pagination`
- Tests: `pagination.TestInferWalks_ReadsEachStrategy`,
  `pagination.TestInferWalks_MarksWhatItFills`,
  `pagination.TestInferWalks_LeavesWhatItCannotSettle`,
  `pagination.TestInferWalks_ReadsEveryResponse`,
  `pagination.TestInferWalks_LeavesAnOperationNamingNoWalk`,
  `pagination.TestInferWalks_ReadsOnlyAMethodSafeToSendAgain`,
  `pagination.TestInferWalks_KeepsAPaginationTheOperationHolds`,
  `pagination.TestInferWalks_LeavesWhatAnExtensionSpeaksOf`,
  `pagination.TestInferWalks_ReadsTheSameInEitherOrder`,
  `pagination.TestInferWalks_ReportsTheSameWhateverTheResponseOrder`,
  `pagination.TestInferWalks_ReadsAMountedDeclarationForEachMount`,
  `pagination.TestInferWalks_EndsACursorWalkAtItsFlag`, `pagination.TestInferWalks_FlagNames`,
  `pagination.TestInferWalks_ReadsNoFlagForAPageWalk`,
  `pagination.TestInferWalks_ReadsAPostThatSearches`,
  `pagination.TestInferWalks_LeavesAPostItCannotTellFromACreate`,
  `pagination.TestInferWalks_ReadsNoBodyOfAMethodThatIsNoSearch`,
  `pagination.TestInferWalks_ReadsAnObjectParameter`,
  `pagination.TestInferWalks_ReadsAnObjectParameterNamedForARole`,
  `pagination.TestInferWalks_ReadsAPageSizeAnObjectParameterHolds`,
  `pagination.TestInferWalks_TwoPlacesAreUndecided`, `pagination.TestInferWalks_ReadsLinks`,
  `pagination.TestInferWalks_ALinkHeldApartIsLeftUnset`, `pagination.TestInferWalks_NextNames`,
  `pagination.TestInferWalks_ReadsAHeaderCursor`, `pagination.TestInferWalks_LinkWalks`,
  `pagination.TestInferWalks_ReadsTheBodyMembersEveryContentHolds`,
  `pagination.TestInferWalks_SaysWhyAPostIsNoWalk`, `pagination.TestInferWalks_ReadsALinkWalkOnlyOffAPage`,
  `pagination.TestInferWalks_AllocatesLinearInTheBodiesItReads`,
  `irindex.TestDocument_ChainEndNodeReadsThroughAliasScalarsToTheEnd`,
  `irindex.TestDocument_ListsEveryOperationOnce`,
  `pagination.TestInference_TheZeroValueHonoursThePolicy`,
  `openapi.TestDecodeOptions_TextReachesEveryField`

## 16. Swagger 2.0

### `swagger-lift`

A Swagger 2.0 document is to be lifted to the OpenAPI 3.x shape first — `body` and `formData`
parameters to a `Payload`, `host`, `basePath` and `schemes` to `Servers`, `consumes` and `produces`
to content types — and then lowered by the rules above.

- Status: not built: a Swagger 2.0 document is recognized and refused with
  `engine/no-compiler-for-format` until milestone 2, and the lift is to keep provenance pointing
  into the 2.0 source (#681).
