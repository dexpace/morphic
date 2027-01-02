# Mandatory emitter tests

Built as the code lands, extending the testing strategy in `architecture.md §5`. Cited as `T-N`
throughout these documents.

A test on *every target* is on Go, TypeScript and both Kotlin targets. TypeScript decodes and
encodes nothing ([a value is its JSON](../targets/typescript/overview.md#values-as-json)), so no
clause holds of it that says what a decoder picks, refuses, drops, converts or reports of a body's
value, or what an encoder picks, adds, converts or refuses of one, and [a
table](#typescripts-form-of-these-tests) says what it is held to in the place of those. Every other
clause holds as written, one about a value's text in a path, a query, a header or a form field among
them.

1. **T-1 · TypeKind switch-completeness** — a test over every `ir.TypeKind` and every target-AST
   `NodeKind` and `BodyKind`, its kind lists held to what the packages declare; adding a kind fails
   every dispatch that misses it (`assertNever`).
2. **T-2 · Union tag-mode coverage** — all four wire shapes emit distinct (de)serializers, and each
   decodes through the client and through a caller's own decoder call, into the union and into a
   type of the caller's that holds it, and on Go a wrapper alone codes as its variant does
   ([unions](../refine/unions.md)).
3. **T-3 · Four-state field matrix** — required×nullable×presence produce distinguishable
   declarations, or a diagnosed collapse. Each state a server can send reads back as itself and each
   a caller can set is sent as itself, an empty string, zero, `false`, an empty list, a zero time
   and a mapped decimal's zero among the set ones, an optional `any` holding `null` apart from one
   absent, and a target wraps the one state with three values, an `any` in Go aside, whose text
   tells them apart, and, on Go, an optional value whose type may declare `IsZero`, alone
   ([optionality](../refine/models.md#optionality--nullability--presence-inv8)).
4. **T-4 · Wire fidelity** — serialized output uses wire names/IDs, never rendered identifiers;
   positional models and tuples serialize by index, one with a position set past an optional one
   left unset refused; `WireID==0` ≠ absent.
5. **T-5 · No-float64** — numeric defaults/constraints/enum values round-trip through `DecimalLiteral` with
   no float parsing, including any constraint-merge path.
6. **T-6 · Determinism / golden IR→artifact** — identical inputs, the prior manifest among them ⇒
   identical bytes; a scoped run equals the corresponding slice of a full run.
7. **T-7 · Diagnostic-not-silence** — every un-lowerable construct emits a coded diagnostic, never
   an `any` that reports nothing and never a panic, a fact outside M3's scope included ([what M3
   lowers](../milestones.md#what-m3-lowers)).
8. **T-8 · Manifest ID-keying** — the entity→symbol map survives a rename of what an ID is not
   built from, such as an `operationId`, and, through the correlation key, a renamed path variable.
9. **T-9 · Policy precedence** — declared `Retryable`/`Fault`/`Idempotency` override policy defaults
   at a document-wide setting and at an operation's, in every layer. A project's document-wide
   setting takes precedence over a per-operation one the document embeds, an operation's own setting
   takes precedence over its layer's document-wide one, an operation ID no operation has is
   reported, an embedded value a higher layer replaces, or a status a higher layer's retry list
   takes from an embedded one, draws an info naming both, a value a configuration writes outside a
   field's vocabulary or range, a `MaxAttempts` of 0 and a status both of one layer's retry lists
   name at one scope among them, is an error, an operation's giving way to its layer's document-wide
   value, and a status both resolved retry lists name stays only in the one a higher layer set,
   while one a layer moves into a list a higher layer replaces stays in the other
   ([layers](../contract/runtime-policy.md#layers-and-operations),
   [retries](../contract/runtime-policy.md#the-canonical-vocabulary)). Every leaf of the record has
   a value it takes and, each an error naming the leaf's path and leaving the layers below to set
   it, a value of another JSON type, `null`, its zero where zero is no value, the value next past
   each end of its range, the one at each end being taken, a value outside its grammar, a duration
   with no unit and one in a unit the record lacks, a ratio with a fourth fraction digit, a sign or
   an exponent, `-0` among them, a `Template` holding a `{` or a `}` outside its two placeholders, a
   `RequestGuard.ForbiddenOptionKeys` entry that is empty or holds a space, a header's or a variable's name of 65 bytes,
   one of 64 being taken, a variable's name holding `É` or the digit `٣`, a header member naming,
   each in another letter case than written here, each field RFC 9110 §18.4 registers,
   `Authorization`, `Trailer` and `Content-Length` among them, `Transfer-Encoding`, `Cookie`,
   `Set-Cookie`, `Keep-Alive` or `Proxy-Connection`, or the field the other names, a list naming an
   entry twice or holding more than it may, a `Backoff` or a `Classes` row written in part and a
   `Backoff` whose `Initial` passes its `Max`; so are a member the record does not declare, a
   `Classes` row keyed `0404` among them, a member named twice, an operation's entry writing a member
   that is the client's or `Polling` for an operation that starts none, an error class named for a
   fault, and two spellings of one error class that one layer alone writes, while one a lower layer
   spells in another letter case takes that spelling and draws the info
   `emitters/runtimepolicy/class-respelled`
   naming both, whatever order the rows are read in. A `Telemetry.ClientHeader`, and under `unsafe` an
   `Idempotency.Header`, naming in another letter case a header an operation declares as a parameter
   or an `api_key` scheme of its `Auth` writes, resolves that operation with `ClientHeader` empty or
   `Generate` `declared` and draws the warning `emitters/runtimepolicy/header-taken` naming the member, the
   operation and the parameter or scheme, every other operation resolving as written, a `PUT`
   declaring that header under `unsafe` among them, which as an idempotent operation is given no
   key. A leaf written at its zero, an empty list among them, replaces the layer below where one
   left out does not, and a schedule of waits under a fractional `Multiplier` is the same number of
   milliseconds on every target ([what a layer
   writes](../contract/runtime-policy.md#what-a-layer-writes)).
10. **T-10 · Step-trace golden** — the ordered refine step list produces a pinned, deterministic
    trace (guards implicit inter-step coupling), the one `refine.RunSteps` returns, Go's ending in
    casing and then the escaping and collision steps twice; and the runner refuses a step with no
    name or no function, and stops between two steps at a done context ([the refiner
    contract](../refine/pipeline.md)).
11. **T-11 · Architecture import-graph** — the layering in [package layout](../packages.md).
12. **T-12 · Wire-conformance (milestone 3)** — expected request shapes derived from `Doc + Plan`
    alone, the chosen media type among them, diffed against the generated SDK under HTTP
    interception, a header the HTTP library adds by itself left out where the target's document
    names it; request-side mismatches block, response-side inform.
13. **T-13 · Runtime determinism** — the retry, backoff and timeout templates run inside a
    `testing/synctest` bubble against `httptest.NewTestServer`, whose in-memory network works within
    the bubble: a backoff schedule is asserted exactly under the fake clock and completes instantly,
    and `synctest.Sleep` advances the clock and waits for the runtime under test to settle.
14. **T-14 · Runtime behavior against a shared server, with a coverage gate (milestone 3)** — every
    target's generated SDK runs one hand-written suite of behaviors against one behavior server, and
    a gate fails a target that silently skips one ([behavior server](behavior-server.md)).
15. **T-15 · Unmodeled routing** — a document carrying an `Unmodeled` entry of each reason, on a
    type an operation reaches, on the operation and on the document, generates byte-identical
    artifacts and the same diagnostics as the document without them, unless a policy names an
    entry's key ([unmodeled entries](../refine/unmodeled.md)).
16. **T-16 · Decorator spellings agree** — a 3.0 `allOf` decorator and the 3.1 `$ref` carrying the
    same annotations beside it, at a property, a parameter, a header, a union variant, a list
    element, a map value and a content, generate byte-identical artifacts
    ([decorators](../refine/decorators.md)), a variant's name included. Which nodes are decorators
    is `ir.UnwrapDecorator`'s, whose own test enumerates the fields of `Model`, `Scalar` and `TypeCommon`
    by reflection and fails on one [annotations](../../ir/annotations.md#decorators) has not
    classified.
17. **T-17 · Type table** — each target's built-in table has, at every options version, a row for
    every `PrimitiveKind` `ir` declares, read through `internal/decls`, so `typemap.MissingDefaults`
    lists none; a user row replaces the built-in row under its key whole, one stating a type alone
    keeping neither the built-in row's codec nor its imports; a configuration behind the current
    options version reports each built-in row a later version changed, added or removed and its own
    table does not replace, and none it does; an encoding with no row is typed as its value travels
    and reported once (T-51), the lookup saying which of its three ways found the row; a table
    holding an unknown or repeated member, a `null`, a row's `dependency` written `null` included, a
    kind `ir` does not declare, an empty type or half a dependency is refused by `typemap.Decode`,
    and a row naming an import `Imports` does not bind, an `Imports` key it does not use, or a
    `Codec` by Go's and TypeScript's, each an options error; one golden per options version pins the
    built-in table; and two rows that spell one name for two packages generate code that compiles in
    a file using both ([type table](../contract/type-table.md)).
18. **T-18 · Placement** — adding a type no operation reaches, an operation that reaches no existing
    type, or declarations past a unit's size limit moves no existing declaration to another unit,
    while an operation in another group moves to the shared unit exactly the types it makes a second
    group reach; under `SplitByGroup` with every group's operations failing with the runtime's
    failure value, and under `Partition` with a partition's model holding a runtime type, the units'
    imports form no cycle and build; with either rule on and with both off, the runtime's
    declarations are in its unit, which imports none, and on Kotlin, code compiling against the root
    project or any one module names the runtime's types its signatures use; groups whose names
    render alike, or as a name the units' scope reserves, or as a partition's but for letter case,
    get distinct units; a union with a variant in another unit compiles; two groups whose operations
    `AlsoMount` puts in each other's client compile, the types those operations reach and what a
    target derives from each of them for a caller to name, its request, headers and response headers
    types, in the shared unit, a caller passing one request value to both methods, and each group's
    unit holding its own row of the runtime's settings, which no package exports, while an operation
    `Remount` moves, and one mounted in a group and in its subgroup, keep what they derive in the
    one top-level group's unit, and with `SplitByGroup` off what an operation derives lands in the
    root; and every partition error and warning of [output units](../refine/output-units.md) has a
    fixture that draws it.
19. **T-19 · Reserved scopes** — a fixture naming its types, in the root and in a group's unit, and
    its properties, parameters, path parameters, enum members and the variants of a closed and of an
    inclusive union after every name each scope of [reserved names](../refine/reserved-names.md)
    reserves, after characters alone and after names that begin with a digit, two of its types in
    each unit, two variants of each union and two operations of one group, a paged and a streamed
    one among them, in names that differ in letter case alone, from each other and from a name the
    scope reserves, one of its types in each unit after each file a template writes there (`Client`
    beside Go's `api_client.go`) and, on Kotlin, after the class each file holding a typealias there
    compiles to (`MoneyKt` beside `Money`) and a type `TimestampKt` with no `Timestamp`, which is
    `TimestampKt_` before and after a revision adds one, a variant after `WhenMappings` in a union
    whose code switches over an enum of another file, types named `Error` and `error_2` in one unit,
    on Multiplatform a type `Duration` in each of two units, and its groups after every units name,
    a keyword, `documentation` and each predeclared identifier of Go among them (`error`, `string`,
    `len`, `nil`), after each name a Kotlin build keeps at its root ([output
    units](../targets/kotlin/overview.md#output-units)), after the standard-library packages its
    files import, after a predeclared identifier its files write (`error`) and after a name the
    generated code binds (`ctx`), two of them `com` and `Com`, whose suffix would make `com2`, and
    its types and groups after each Windows device name in two letter cases, after names whose last
    word `go/build` reads as a platform's or as `test`, and in pairs past ASCII that fold alike
    (`Straße` and `Strasse`, an `é` composed and decomposed, `ı` and `I`), generates code that
    compiles on every target, no two of its paths, an artifact's or a class file's, folding alike,
    the Go file holding two such types byte-identical in both declaration orders, with every
    template's declared names held to what it binds, on Go the table of predeclared identifiers to
    `go/types.Universe.Names()` of the Go release the options version reads, and on Kotlin the table
    of default-imported classes to each name that resolves, on each platform the target builds for,
    in a file importing nothing. Bar an import's name and the Swift name of a method or an entry in
    an Objective-C method family, every name that meets a reserved one, or folds as one where its
    scope compares folded, is its own name with the target's escape, whatever reserved it, and none
    is a name with a collision's suffix: the type `Error` is Kotlin's `Error_` beside an `Error2`
    that keeps its name, in both declaration orders, two types that meet one reserved name are the
    escaped name and that name with a suffix, and a scope reserving both a name and its escaped form
    appends the escape until the result is not reserved. A name a target quotes is quoted last,
    around the symbol its scope gave, so of two Kotlin properties rendering `class` the second is
    `class2` and no symbol holds a quote; an import that yields takes the collision's suffix
    whatever it met, its scope built to suffix what it reserves; and a scope is refused that states
    a comparison outside the vocabulary or an empty reserved name, a non-empty
    prefix that fails its role's `Start`, the empty prefix admitted, and a role whose convention
    leaves a break unmarked or whose leading word, cased as its first word, fails its `Start`,
    where version 1's `field` cased `Field` is admitted on a Go field. On Go a caller's
    package importing every unit under its own name compiles its uses of `error`, `string`, `len`
    and `nil`, and a method taking a parameter `time2`, in a file importing the standard library's
    `time` and a unit `time`, compiles its body's use of each. On Go `go list` lists every file the
    target writes among a package's `GoFiles`, none among the files it ignores or builds for tests
    alone, on each port `go tool dist list` gives, and `golang.org/x/mod/zip` zips the module, so
    every file and import path is one the module proxy takes
    ([Go](../targets/go/naming.md#file-names), [package
    directories](../targets/go/naming.md#package-directories)). On Kotlin a root project the options
    name `shared` or `runtime` is refused, a caller's file importing each unit with `*` compiles its
    use of the classes the default imports give it, `System.currentTimeMillis()` beside a type the
    spec names `System`, and `Error("boom")` there is still `kotlin.Error` beside a type `Error`
    whose constructor takes a string, a `clean` and a `wrapper` at the build's root leave every
    module's sources, no path the build writes, an artifact's or a class file's, has a Windows
    device name for a segment, and the Multiplatform framework links, its header holding none of
    what only generated code calls and giving each declaration the Swift name the target chose, none
    of them a type Swift's standard library or Foundation declares, a module's name or a name the
    export declares for a class of its own or for a class, object or interface of the standard
    library, so a Swift file that imports the framework and Foundation compiles its uses of both,
    `KotlinInt`, `KotlinThrowable` and `KotlinComparable` among them, and qualifies a name by either
    module; of the two types `Duration` the one whose ID sorts first exports as `Duration__` and the
    other as `Duration__2`, beside the runtime's `Duration_`, each keeping its name under both
    orders of their units' packages. The fixture also names a property, a parameterless method, a
    `suspend` method and an enum entry after every member of the table of `NSObject`'s, `dealloc`,
    `zone`, `hash`, `self`, `load`, `copy`, AppKit's `accessibilityIsIgnored` and UIKit's
    `accessibilityLabel` among them, a method of one parameter after each of its one-parameter
    selectors (`responds(toSelector:)`), a method and an entry after a name of each method family,
    and entries `ENTRIES`, `VALUES` and `COMPANION` of an enum with a companion object: the header
    builds a module, a Swift caller importing the platform's UI framework reads each property's own
    value into a binding that states no type, calls each method and reaches each entry, of an enum
    lowered with `OpenEnums` off so that it is an `enum class`, by the name the target chose, which
    is the name the header gives it, a property `value`, one `version`, a method `hashValue()` and
    an entry `HASH_VALUE` keep their names, `hash`, `copy()` and `responds(to:)` on a model still
    answer as `NSObject`'s, and that enum's `entries`, `values()` and `companion` as its own, and
    the table equals what that document's commands read from each SDK the options version names,
    Foundation's selectors, AppKit's and UIKit's and `hashValue` alike
    ([Swift](../targets/kotlin/swift.md)).
20. **T-20 · Recursive types** — a model that holds itself directly, through a base, through a tuple
    and through another model, and one whose cycle passes through a list or a union, generate code
    that compiles on every target, and of the
    required, non-null references exactly those on a cycle Go holds by value are held through a
    pointer ([recursive references](../refine/models.md#recursive-references)).
21. **T-21 · Scalars** — a named scalar over every primitive, and over a model, an enum and a union,
    declares nothing on any target, and a value of a position it types encodes and decodes byte for
    byte as one of its root does. Where the target checks a constraint, one the scalar declares is
    checked at every use, and every entry its chain's intersection holds: a scalar stating a pattern
    of its own over a base stating another refuses a value either pattern refuses. A value one
    operation returns under one scalar is passed, unconverted, to another taking it under a second
    scalar of the same root and encoding ([scalars](../refine/scalars.md), [a scalar's
    chain](../plan/types.md#a-scalars-chain)).
22. **T-22 · Unknown variants** — on each wire shape and on a polymorphic base, a value no variant
    recognizes decodes to the fallback on an open union and re-encodes as the same JSON value, its
    members in order and each number's text intact, as an `any`'s, a catch-all's and a nil-base
    scalar's JSON does, `1234567890.123456789`, `12345678901234567890123` and `1e400` each written
    as it came, where a literal a caller builds that is no JSON number is refused; `Default` takes
    it first; a closed union refuses it with a coded error, and a known tag over a body that does
    not match is an error on both; turning `OpenUnions` off closes every union and removes its
    `Inferred` mark, and a declared answer, once the IR has one, wins; a closed union only requests
    carry has `AllowsUnknown` set as one a response carries is, and a union, a polymorphic base and
    a narrowing model the IR marks `InputOnly` each stay closed ([plan policy](../plan/policy.md),
    [unions](../refine/unions.md)).
23. **T-23 · Errors** — a fixture whose failures have as bodies one model across several statuses, a
    model with a member named `error`, a union, a list and a primitive, beside a case with no body,
    a `4XX` range and a `default` beside a success, generates no error type and code that compiles
    on every target and passes `go vet`. Each response raises the exception or sentinels of its
    status's error class and fault, a status outside the table its fault's, with its typed `Body`
    and `Headers` reachable through the accessors; a body that does not decode raises it with the
    bytes read and the decode error; one sent gzipped decodes but on Multiplatform, its raw body the
    decoded bytes; a body past the bound stops there; an entry whose declared `Fault` contradicts
    its status raises that fault's exception with its error class still stated; and cases whose
    contents disagree choose one content on every target, by the entries' classes and the compared
    media type ([one choice](../plan/responses.md#one-choice), [failures](../operations/errors.md)).
24. **T-24 · Streams** — each framing, under an `Item` and by media type where the framing admits
    both, with an element of each kind, decodes on every target. An operation offering a value and a
    stream gets a method for each, each sending its own `Accept`, and so does one whose stream a
    `Condition` selects, the stream's method sending the condition's value and the other never
    sending it; a frame whose data is the `Terminator` of a side the client reads ends the stream
    undecoded, a side it writes sends it last, and a `bytes` side draws `terminator-unframed`; a
    line under a content with no `Item` and a `string` root reaches the caller as text, where a
    declared `string` `Item` decodes as JSON; a list schema with no `Item` yields its `ElementType`,
    one frame at a time, a `string` `ElementType` decoding as JSON on a line and arriving as `data`
    on an SSE frame; an SSE element, a union of event shapes among them, reads the frame's fields
    under `FrameMembers` and the frame's `data` otherwise; an `sse` reader ends a line at a CR, an
    LF and a CRLF, skips a comment line and yields nothing for a frame with no `data` line; a
    `json_lines` reader ends a line at an LF alone, so `a\rb` is one frame, `[DONE]\r\n` matches a
    `[DONE]` `Terminator` and a blank line yields nothing; over HTTP a stream whose `Initial` is set
    reads its first frame as an element, sends the initial request's members as the binding places
    them and gives the initial response's members as declared headers; a stream method gives a
    caller in another unit the declared headers of the response it reads, typed, before its first
    frame, against a server holding that frame back until they are read, those of the
    `OtherResponses` entry whose content streams where `Return` declares others, each collection of
    one Kotlin `Flow` given its own response's, a Kotlin caller leaving `onHeaders` out building,
    and a Swift caller, whom `tailMetricsStream(onHeaders:)` has pass a block, given them, and a
    response's first declared header adds a field and changes no signature; a stream under a binding
    other than HTTP draws no `unframed-stream`; a media type only a compiler option names gets the
    one stream method, as `bytes`, with that warning, and a `text/event-stream` content with no
    `Content.Stream`, as the compiler's policy turned off leaves one, is read whole; a primary
    `Default` that streams is `bidi` beside a `Send`; a `bytes` side lowers as a file, and a
    request's file body is a byte source whatever its `Type`; an upload whose source gives an empty
    chunk between two others arrives whole, the next call on its connection answered; and each
    operation of the golden spec that streams gets a `StreamPlan` ([streams](../plan/streams.md),
    [streaming](../operations/streaming.md), [request shaping](../refine/requests.md)).
25. **T-25 · Emit-layer rules** — one check per rule of the [emit rules](../emit/rules.md). A
    template's context type holds no pointer, map, function or method, by reflection. A golden whose
    enum value, description and example hold `{{ .X }}`, a `$x`, an `@x` within a line, a `*/` and a
    `/*` with none after it, in prose and in a code span, compiles and gives each back verbatim, a
    value as the program reads it and a description as the target's documentation renders it. Each
    function map is held to a literal list, and the lint refuses `call`. One worker and many give
    identical artifacts, and so do two runs under different `LC_ALL`, over a fixture whose sort
    order a collation would change. `ConfiguredTarget.Generate` refuses an output breaking a rule
    over its paths, its headers or its findings as a breach of the contract, an error that is
    `emitters.ErrContract`, names the target and draws no diagnostic, at any threshold and under any
    triage rule, with a zero `TargetOutput`. `TestGenerate_RefusesABreachOfAPathRule` refuses
    artifacts out of path order; two on one path, and two whose paths fold alike; a path that is a
    directory of another, `a` beside `a/b`, and by the fold whichever of the two sorts first, `A`
    beside `a/b`, `A/b` beside `a`, `A.go/x` beside `a.go` and `Models` beside `models/x.go`; two
    that spell one directory two ways, `Models/a.go` beside `models/b.go` and beside
    `models/sub/b.go`; a decomposed `é` directory beside a composed `é`, a file or a directory; one
    that is, in upper case, the manifest's own, the write journal's or the temporary file's both are
    written through, or lies under any of them; one holding `.morphic.tmp` in a segment, at the root
    and below it, as a file and as a directory, in any letter case; at a directory, as the rules
    hold for every segment, a segment of 86 three-byte characters, 258 bytes, where one of 85 is
    admitted, one holding an unassigned code point or a noncharacter, where a private-use one is
    admitted, and one of 31 marks in a row, where 30 is admitted, and 85 conjoining vowels, of class
    zero, are; each Windows device name the rule lists, `conin$` and `com¹` among them, before a
    first dot in two letter cases, before the first of two (`aux.v1.go`) and before spaces and a dot
    (`nul .txt`); each character Windows refuses, U+001F among them; a trailing dot or space, where
    a space inside a segment is admitted; a file's name of 256 bytes, where one of 255 is admitted,
    as a directory's is; each path `manifest.ValidatePath` refuses by its spelling, an empty one,
    `.`, an absolute one, one holding `\`, and one holding an empty, `.` or `..` segment (`a//b`,
    `a/`, `a/./b`, `..`, `../a`), each of which also holds a segment `pathfold.ValidateSegment`
    refuses, so its breach names either rule; and a file and a directory not UTF-8 beside one
    spelled with U+FFFD, which the fold joins them with, as not UTF-8, so the tree folds only what
    `pathfold.ValidateSegment` admitted. `TestGenerate_AdmitsWhatThePathRulesAllow` admits each row
    above said to be admitted. `TestValidatePath_Refuses` and `TestValidatePath_Admits` hold
    `manifest.ValidatePath` itself, `nul` and `C:/a` admitted on every host, and
    `TestValidatePath_AgreesWithIsLocalOnThisHost` holds it to `filepath.IsLocal` on the host the
    gate runs on, over their rows that are clean, are not `.` and hold neither `\` nor a reserved
    name. `TestHasMarker_ReadsThePlacementsLine` holds `HeaderPlacement.HasMarker` to its line:
    `first_line` with the marker on line 2, and `second_line` with it on line 1, on line 3 or on a
    file of one line, are not marked; a marker ending at byte 1024 is found and one running past it
    is not; a header near the file's start behind a byte-order mark or ending in `\r\n` is marked;
    and `none`, the empty placement and `top` are never marked.
    `TestGenerate_RefusesABreachOfTheHeader` refuses a line that lacks the marker within the first
    1020 bytes, `MaxHeaderBytes` less the 4 bytes a byte-order mark and a `\r` a checkout may add
    take, where `Header` places it, a marker ending at byte 1021 on either line among them, and a
    placement outside `first_line`, `second_line` and `none`, the empty one and `top` among them;
    `TestGenerate_AdmitsAMarkedHeader` admits `first_line` on a Go file and on a file of one line
    with no newline, `second_line` after a shebang and after an XML declaration, a marker ending at
    byte 1020 on either line, and `none` on a JSON file; and
    `TestGenerate_AdmitsOnlyAMarkerACheckoutKeepsMarked` holds the latest-ending marker
    `ConfiguredTarget.Generate` admits on each line to `HasMarker` once a byte-order mark is put
    before it and each `\n` made `\r\n`. `TestGenerate_RefusesABreachOfTheFindings` refuses a code
    of another format, or naming two segments, an empty one, an upper-case letter or one beginning
    with `-`, a severity the IR does not declare, a provenance or a `Related` entry at a source past
    the table, or at source 0 of a document holding none, and a message that is not UTF-8;
    `no-artifacts` beside an artifact, and with no artifact at info beside an error, at error, or at
    a severity of a thousand bytes, which `irverify.VerifyDiagnostics` names, since what is said is
    judged only of severities it admitted; and no artifact with nothing said, or with only a warning
    another namespace codes `no-artifacts`, `emitters/ident/no-artifacts`.
    `TestGenerate_AdmitsWhatTheFindingsAllow` admits no artifact beside an error alone or the
    `no-artifacts` warning alone, a finding naming no source or source 0, a code relayed from
    `emitters/ident/`, and beside an artifact `emitters/go/no-artifacts-x` and
    `emitters/ident/no-artifacts`, since the code saying nothing was written is matched whole.
    `TestGenerate_ReadsTheSourceTableBeforeTheTargetRuns` refuses a finding naming a source the
    target appended to the document, or naming as its writer one the target rewrote as an overlay,
    since the findings are read against the table as it stood before the target ran.
    `TestGenerate_NamesOneBreachOfMany` holds an output breaking a rule at each of 64 artifacts and
    64 findings to one breach, naming the target once on one line, within the bound a breach's
    quotes set, and the same on a second run. `TestCheckPaths_FoldsEachSegmentOnce` holds the path
    checks to handing the fold each segment once, exactly the segments' bytes at n, 2n and 4n
    artifacts three directories deep and at depths d, 2d and 4d, and
    `TestFold_FoldsEachSegmentApart` holds a path's fold to its segments' folds joined by `/`, so
    comparing paths a segment at a time compares them whole.
    `TestGenerate_RefusesItsCallersMistake`, `TestGenerate_ReturnsTheContextsErrorUnjudged`,
    `TestGenerate_RefusesAPanic` and `TestGenerate_ReturnsACopy` hold what [the checked
    calls](../contract/emitter.md#the-checked-calls) say of a caller's mistake, the context, a panic
    and the copy. A template that fails the formatter draws a located error and no artifact, and a
    build with and without `-trimpath` give identical artifacts. A `Scope` matching nothing and a
    document with nothing to emit each draw `no-artifacts`. A path reaching a sibling that shares
    the root's prefix does so through `..`, the breach above, and a symlink in the tree that leaves
    the root is refused by the writer.
26. **T-26 · Response headers** — an operation whose response declares headers of each kind, under
    each shape, gets a `WithResponse` method beside a plain method whose signature the headers do
    not change, and adding a first header or a further one, to an operation an envelope or a second
    response with no body already gives the method among them, is additive in the surface differ
    ([surface verification](../surface-verification.md)). A field is found whatever the case its
    name arrives in; a header that is absent, or whose value does not parse, leaves its field unset
    and the body returned, with `RawHeader` holding what arrived, the `Content-Encoding` and
    `Content-Length` of a response sent gzipped among them, whose body decodes all the same but on
    Multiplatform; a request asks for `gzip` where its body is decoded whole and for `identity`
    beside a `Range`, for a `HEAD`, a stream and a file, but in TypeScript where `fetch` asks itself
    and on Multiplatform, which asks for `identity` alone; and a paginated operation's own method
    has one, as its pager has not ([headers](../plan/responses.md#headers), [return
    shapes](../operations/returns.md)).
27. **T-27 · Other responses** — on every target, an operation declaring a second response of the
    primary's type returns it as the primary, in the nullable form where only that response's type
    is nullable; one with no body, and a `304`, give the nullable return and no error, with
    `WithResponse` stating the status, and a pager and a stream end at one with no error; a header
    only such a response declares is a field of `WithResponse`'s `Headers`; one of another type, and
    a body beside a `void` primary, reach the caller as `OtherResponse` with its typed `Body`,
    `Headers` and raw bytes, a body that does not decode as `BodyErr` and one past the bound stopped
    there, and neither fault, error class nor retry answers it. An exact `200` is primary over a
    `2XX` written first; an exact `202` takes precedence over a `default` catch-all; a `4XX` beside
    a primary `Default` is a failure; a `201` the document does not list reads as `Return`, beside a
    `default` catch-all too; a `200` whose body does not decode, an unlisted `204` under a JSON
    `value` and a frame that does not decode reach the caller as `OtherResponse` with `BodyErr`, and
    nothing retries them, while a `200` cut short within its body is a transport's failure, sent
    again where the operation is idempotent, and a `500` so cut is its failure; a `HEAD` reads no
    body; a poller's start reads each response by its `LongRunningPlan`; an RPC operation's one
    response is its primary, leaving `OtherResponses` empty; and no golden operation's declared
    status is left to no entry ([which entry answers](../plan/responses.md#which-entry-answers),
    [return shapes](../operations/returns.md)).
28. **T-28 · Unresolved schemes** — on every target, an operation whose only option names a scheme of
    kind `unresolved` sends what the caller's `Authenticator` writes, and with none configured is
    refused unsent, the error naming the scheme, from a call, a pager's first page and a stream's
    open. An option beside it is taken in priority order, an option ANDing it with a declared scheme
    needs both, and the service's credentials are never sent in its place
    ([auth](../operations/auth.md#unresolved-schemes)).
29. **T-29 · Inclusive unions** — on every target, an `anyOf` over two open models that one value
    fits decodes that value into both and re-encodes it as an equal JSON value; a member the two
    write at different values is an encode error, as is a member the open variant declares that a
    caller sets beside a closed one that cannot hold it, while one no variant names, held by a
    free-form object beside them, goes back out as it came, a member changed on a model beside such
    an object goes out changed, and a union with neither set refuses to encode. A member the API
    adds to a closed variant, which no other names, leaves the value in that variant, of a `oneOf`
    of two closed models one of which lists every member of the other, inside a list, under a
    variant that is a union, and beside an open variant of an `anyOf`, which holds it still, and so
    does one added to a closed model two members below an open variant; of two closed variants only
    their constraints tell apart it leaves the value in the one whose constraints it meets; one
    another variant declares leaves it there too where a `type` both list says the value is not that
    variant's, makes it unrecognized where that variant would read it but for a value no enum or
    union of it lists, and moves it where that variant admits it; a value of a variant, open or
    closed, holding an enum value or a nested union's value the document does not list, or a nested
    model missing a member it requires, at any depth, is unrecognized where a sibling would admit it
    and drop a member the variant names, but for one the variant lists a single value for, and is
    never read as that sibling, while one holding a `null` at an optional member that admits none is
    read as the variant, the member absent; of two variants of a `oneOf` admitting a value, the one
    that drops a member the other names is never read, and where each drops one of the other's
    neither is; a value holding `use: sig` is read as the variant that declares no `use`, though a
    sibling lists `enc` alone for it; any other value an open variant alone admits is read as it
    whatever closed variant is listed first; a value holding the members two closed variants each
    require, each as many of the other's, is unrecognized in an `anyOf` as in a `oneOf`; in Go, a
    struct of a caller's holding an inclusive union, a closed one of a number, a string and a model
    with a list, and a tagged one that leaves the tag optional reads back equal to what it wrote,
    through `encoding/json` too, with one text however often it is written, under
    `json.StringifyNumbers`, `RejectUnknownMembers`, a marshaler and an unmarshaler of its own for a
    time and one that buffers a model, each element of a list of such unions keeping its own value,
    two of them their fallbacks; and two closed variants each requiring a member of its own that
    neither declares are told apart by it, as a free-form object requiring one is from a closed
    model without it. A `string` variant beside a `datetime_offset` one re-encodes a timestamp as
    the text it arrived as. A value one set variant holds within its bounds validates though
    another's bound fails, where the target checks a constraint, and a member one variant marks
    `Secret` is redacted in the union's rendering though the other declares it plainly. A union of
    two models that both hold a list of the union decodes a value nested 64 deep, each position once
    per type, and does so under a caller's own json/v2 options, which stop at the union, or a
    caller's own `Json`, whose settings keep applying inside the variants; two elements of a list,
    each an inclusive union reached through a closed one at the same place, each decode to their own
    value. An `anyOf` the plan proves disjoint, by JSON kind, by enum values and by a member one
    model requires and the other cannot hold, lowers as a closed sum and decodes each value into the
    one variant admitting it, by trying each where the ladder tells none apart or names one that
    does not admit it, while a closed model with a catch-all governing that member separates
    nothing, nor does a `ClientOptional` member, a member compared under any name but its JSON one,
    or, where the union is read, a `writeOnly` member or one an open model declares at another type
    only `writeOnly`; an `any` primitive (`{}`) shares a kind with every variant, and `Inclusive` is
    the same in either order the unions are planned. An `anyOf` of `string` and `integer` that a
    query parameter carries is inclusive, and a mock reads `since=-10` into both. A union of two
    models a required member separates, sent in a merge-patch body and read in a response, is
    inclusive in its patch shape and a closed sum where it is read, and adding the `PATCH` operation
    changes no other declaration; sent as that body's list, its elements keep the member and it
    stays closed. A required member no shape holds (`Visibility.None`) is required of no value, and
    of two tuple variants, one with two required positions and one with one and no `Rest`, each
    admits only its own length. A `null` that two nullable variants admit, one of them a nullable
    reference to an enum with no member, or a variant that is such a union does, is held by the
    reference, as a nullable one's is. A value no variant admits takes the fallback on an open union
    and is a coded error on a closed one
    ([unions](../refine/unions.md#a-value-several-variants-admit),
    [plan.Type](../plan/types.md#variants-that-can-share-a-value)).
30. **T-30 · Visibility projections** — on every target, a model holding a model, a union, a list
    and a map of models with a `readOnly` and a `writeOnly` member each, sent in a `POST`, a `PUT`
    and a `PATCH` body and read in a response, gets a declaration per shape for every type holding a
    projected one: `readOnly` members absent from each request shape and `writeOnly` ones from the
    response, a `PUT` body holding what `create` or `update` makes visible, and the `PATCH` body's
    members optional at every depth but inside the list, whose elements keep their required members.
    `ParameterVisibility` and `ReturnTypeVisibility` replace the default filter, a webhook's request
    takes `read`, two shapes whose projections coincide take one answer, and a model no operation
    reaches holds its required `readOnly` and `writeOnly` members and requires neither
    ([plan.Type](../plan/types.md#a-shape-reaches-what-it-holds)).
31. **T-31 · Plan identity** — one document under one policy builds plans of one `Digest` across
    processes and runs, a plan golden holding it across builds, and the policy round-trips through
    JSON unchanged; changing any policy field or the document outside `sources` and `diagnostics`
    changes the `Digest`, and changing only those, as reformatting the spec does, does not. A plan
    one build cached answers no other build. A configuration that leaves a field out reads the
    default of the version it states, and one stating no version, or none at all, is refused; a
    primary rule outside the vocabulary or listed twice draws `emitters/plan/policy-invalid` and is
    planned as if left out; and the zero `Policy` returns `void` from every operation
    ([the plan's digest](../plan/overview.md#the-plans-digest),
    [plan policy](../plan/policy.md#the-policy-is-data)).
32. **T-32 · Envelopes** — on every target, under an envelope matched by `Members`, one matched by
    `Bases`, a body whose type is a listed base among those it matches, and one with a nil `Value`:
    a method returns the member at `Value`, at the end of a nested path too, in the target's
    nullable form where a member on the path is optional or nullable, and the body whole under a nil
    `Value`, its flag still read. Its `WithResponse` method returns the envelope whole and typed,
    nullable where a `204` beside it has none and the target's top type where a `200` and a `202`
    are wrapped in two envelope types, and an operation returning no enveloped response keeps
    `Response`. Another 2xx whose member at `Value` differs from the primary's only in being
    optional is returned as the primary is, in the nullable form, and one of another type reaches an
    `OtherResponse` holding the member at `Value`. A flag of `0.0` succeeds where `Succeeds` lists
    `0`. A success whose flag holds a value `Succeeds` does not list is a failure with no fault or
    kind, retried by its response alone and holding that response's headers; its body decodes as the
    first of `Failures` its flag admits, JSend's `error` beside a `fail` among them, as untyped JSON
    where none does, and into `BodyErr` where it does not decode, and an error entry whose flag
    admits only `true` is never tried. A flag absent or null is a success. A paginated operation's
    own method returns the member at `Value` as any other's does, a page its pager walks and a
    poller's monitor are read whole, and the flag of each is still read. A body naming only some of
    the members, a failure body and a webhook's response are read as they would be with no envelope,
    an operation one envelope's `Except` lists is read by the next envelope that matches it, and the
    default policy unwraps nothing. An envelope with no `Name`, a shared one or one holding a comma,
    neither `Bases` nor `Members`, neither `Value` nor `Flag`, or only one of `Flag` and `Succeeds`
    draws `emitters/plan/policy-invalid` and matches nothing; a body whose flag admits no value
    `Succeeds` lists, a string `success` under a boolean `Succeeds` among them, is read by the next
    envelope that matches it, or as with none, drawing `emitters/plan/envelope-flag-mismatch` once
    and only then; one no body matches draws `emitters/plan/envelope-unused`, and an `Except` or
    `Bases` entry naming nothing `emitters/unmatched-key`. Each field a match sets is marked
    `Inferred` as `envelope:` and the envelope's `Name`; the docs emitter shows the member at
    `Value` of a response's example as what the method returns, and the mock sends the envelope
    whole; and the surface differ reports a body that gains the last name `Members` lists as a break
    ([envelopes](../plan/responses.md#envelopes), [plan policy](../plan/policy.md#envelopes),
    [return shapes](../operations/returns.md)).
33. **T-33 · Embedded policy and hints** — a mapping reading a key on the document, on a path item,
    on an operation and on a parameter configures the document, each of that path item's operations,
    that operation and that parameter's hint, a `hint` key at an OpenAPI document's root configures
    its one service, and one reading an `out_of_scope` entry reads it as a `vendor_extension` one; a
    path item's key read under its own spelling with `FromOtherObject` set, a mapping naming the operation's
    spelling alone reading none of it and none of a responses object's key; an operation's own key
    takes precedence over its path item's for one leaf, and for a status their retry lists both
    name, a key mapped to `["retry"]` and one to `["retry", "maxAttempts"]` meeting at that leaf
    alone, two keys of one node whose values for a leaf are equal setting it with no report, to the
    value of the key whose spelling sorts first, a list in two orders among them, a status list,
    `Events`, `ForbiddenOptionKeys`, `AgentEnvVars`, `ClientParams` and `AlsoMount` each, and two other keys setting
    one leaf set it from neither, an operation's conflicting keys leaving its path item's key to set
    it and a path item's conflicting keys its operation's own key or the layer's document-wide
    value, under every order of the keys and of the mapping's entries; a key on a node it cannot
    configure, a tag's key the document holds, a value of the wrong shape or outside its field's
    vocabulary or range, a duration written as a bare number, which is read in no unit, a group
    named by words rather than its ID, a conflict, as a warning, and a key the document holds under
    a reason the reader refuses, as an error, are each reported under their codes, `Read` returning
    the layer these rules give under either, the entry staying in `Unmodeled` and an operation's key
    whose value is invalid, or which the reader refuses, leaving its path item's to set the field;
    and the default mapping, which is empty, reads nothing ([embedded
    policy](../contract/embedded-policy.md)).
34. **T-34 · Client settings** — on every target, a service hint naming a path parameter makes it a
    client setting, which every operation declaring it in that wire form sends unless the call gives
    its own; a call with neither is refused unsent; an operation declaring it at another wire form
    keeps it as an input and is reported once; a header setting fills a header two operations spell
    in different letter case; a hint naming a parameter no operation declares is reported, as is one
    at a location a setting cannot fill, such as `body`; a `host` label setting fills the host; no
    parameter becomes a setting unless a hint names it, and the plan reports every candidate in one
    info, the most used first ([client settings](../operations/client.md#client-settings)).
35. **T-35 · Effects** — a declared `Idempotency` of each kind takes precedence over the binding, a
    `GET` with none is safe and idempotent, a `PUT` and a `DELETE` idempotent, a `POST` neither, a
    `QUERY` safe and idempotent, a method `additionalOperations` declares as the method registry
    records it and one the registry does not list neither, a GraphQL `query` safe and idempotent and
    a `mutation` neither, each derived one marked `Inferred`; turning `ProtocolEffects` off leaves
    every undeclared operation neither; and on every target a request that got no response is sent
    again for an idempotent operation and never for a `POST`, under the default
    `Retry.RetryOnUncertain`
    ([effects](../plan/policy.md#an-operations-effects-come-from-its-binding)).
36. **T-36 · Open enums and overlapping oneOfs** — on every target, a closed enum a response carries
    decodes a value it does not list and re-encodes it as it came, its constants naming only the
    listed members, one only requests carry is open the same, turning `OpenEnums` off restores
    strict decoding, one with no members stays closed under either setting and refuses every value,
    a flags one refusing 0 too, an optional member of it decoding only where it is absent, or `null`
    as any optional member reads one, and refuses to encode every value a target can hand it, so
    that Go fails to encode a struct requiring one left at its zero value and leaves out an optional
    one unset, an anonymous one every reference reaches as nullable declares no type and is `Null`
    on Go, `null` in TypeScript and `Nothing?` on Kotlin at each use, a required member of it
    writing `null` and refusing `"x"` and an optional one decoding where absent and left out unset,
    one declaring a `FallbackMember` reads an unlisted value as that member, and an open `Flags`
    enum keeps a bit no member names in its flags form; an enum declared open has `AllowsUnknown`
    set wherever it is used, with no `Inferred` mark. On a non-flags enum carrying
    `Enum.Constraints`, members returning `ir.MatchInvalid` under `ir.ValueChecker.CheckConstraints`
    are dropped from generated constants while members returning `ir.MatchUnknown` are kept; a
    closed non-flags enum whose every listed member is refused keeps `plan.Type.AllowsUnknown` false
    under `OpenEnums` and lowers as an enum with no members; an open one with every listed member
    refused stays open and holds unlisted values to `Constraints`; where `Enum.FallbackMember` names
    a refused member, `plan` treats the enum as having no effective fallback so `OpenEnums` governs
    `plan.Type.AllowsUnknown` and refine omits fallback substitution with a warning naming the
    dropped member; and a `Flags` enum keeps every listed bit constant and validates the combined
    bitmask against `Enum.Constraints` where the target checks a constraint. An open enum over
    `bool` declares no type on any target, each use is the target's boolean and reads and writes a
    value the document does not list, and the documentation of each use names those it does, while a
    closed one is declared as any closed enum is. A `oneOf` of two string variants only their
    `pattern`s tell apart decodes each value into the variant whose pattern it meets, whether or not
    the target checks a constraint a caller asks of it, in either declaration order; a value both
    admit and meet decodes into the first, and under `StrictExclusive` is a coded error, as is one
    both admit and neither meets ([plan
    policy](../plan/policy.md#an-enum-keeps-a-value-it-does-not-list),
    [enums](../refine/enums.md#a-member-the-enums-bounds-refuse),
    [unions](../refine/unions.md#variant-identity-and-recognition)).
37. **T-37 · Retries and redirects** — on every target, against the behavior server (T-14) and with
    each wait timed as T-13 times one, under the default policy: a 429 and a 503 are sent again for
    a `POST`; a 500, a 502, a 504 and a request that got no response are sent again for a `PUT` and
    never for a `POST`; a request whose body was a stream is not sent again after a 503, and in Go a
    caller that then rewinds its file and sends it again sends it whole, each of 300 times; an
    upload whose source gives nothing more fails once its server closes the connection unanswered,
    over plain HTTP and TLS, and, but on Kotlin/JVM and on Multiplatform's JS and Wasm, which hand
    over no response while they send and where `Timeout.Idle` ends such an upload, after an interim
    response too and with an answer that comes first returned; an upload from a source its caller
    gives that outlasts `Timeout.Request` completes; where the target's transport speaks HTTP/2, an
    upload ends once its server resets the stream, and a cancel and `Timeout.Idle` each end one
    whose server has answered and takes no more of it; an upload to a host that never answers a TLS
    handshake ends at a `Timeout.Request` of 500 ms, and in Go 50 such leave no goroutine once the
    transport's own bound has passed; in Go and Kotlin/JVM a file that grows while it is sent
    arrives at the length it had and its call succeeds, and in Go the writer of a pipe a refused
    upload read from, an `io.Pipe`'s or a command's `StdoutPipe`, is unblocked; a call whose
    `Authenticator` fails with the runtime's `ErrNotFound` does not answer it; in Kotlin/JVM a call
    made with each thread of the common pool held returns its response, as do 80 made from
    `Dispatchers.IO` in a `runBlocking` that each upload an `InputStream` or call `writeTo`, and 16
    at once whose `Authenticator`s each block on a call of the SDK's in one, and on both Kotlin
    targets an `Authenticator`'s own `withTimeout` passing is a `TransportException`; a
    `Retry-After` is waited for up to the `Max` of the backoff that applies, `Throttled`'s after a
    429 no error case marks and `Backoff`'s after a 503, one past it returns the response, one
    shorter than the wait the backoff drew waits that, a `Retry-After: 0` under a `Jitter` of 1
    waiting the wait drawn and not the schedule's, and one that is no count of seconds and no date
    is read as absent. Under a `MaxAttempts` of 5 and a `Jitter` of 0, a call failing 503, 503, 429,
    429 waits 500ms, 1s, 4s and 8s, the step being the attempt's number. A stream held open with no
    byte for `Timeout.Idle` fails its reader with a timeout, which in Go `errors.Is` matches to
    neither `context.Canceled` nor `context.DeadlineExceeded`, and one sent a comment line within it
    reads on, a writer whose bytes the server stops taking fails the same way, and neither is ended
    by `Timeout.Request`; a walk refuses the fetch past `Pagination.MaxPages` and a poller the poll
    past `Polling.MaxPolls`, each failing by naming its member, the poller pollable again. A 307 and
    a 308 each send the method and body again, a 303 a `GET` and to a `HEAD` a `HEAD`, a 301 and a
    302 to a `DELETE` the `DELETE`, while a 302 the operation declares, a 301 and a 302 to a `POST`,
    a 307 whose body was a stream, a redirect from `https` to `http` and the redirect past
    `Redirects.Max` are returned as the response; a redirect to another origin carries none of the
    client's credentials, and one to `/é` in UTF-8 is requested as `/%C3%A9` ([runtime
    policy](../contract/runtime-policy.md#the-canonical-vocabulary)). A call failing every attempt
    is sent `MaxAttempts` times and no more, but where a target's own transport sends one again over
    a connection that closes unanswered, a request answered 421 in TypeScript, a `GET` or a `HEAD`
    in Kotlin/JVM, and either, an `OPTIONS` or a `TRACE` in Go on a connection an earlier call left
    open where a `POST` carrying an `Idempotency-Key` is sent once, and any request there over an
    HTTP/2 stream refused unread; 150 calls made at once to one server over TLS, each answered after
    150 ms, each return their response, a `POST`'s among them, on a server that allows 100 streams
    on a connection; a call its caller cancels, in Go through its context, in TypeScript through its
    signal and in Kotlin through its job, before the head, within the body, while a body is being
    written, its source giving bytes and giving none, and in a wait between attempts, and one a
    deadline of the caller's own ends, in Go under a context cancelled with a cause that is another
    call's failure too, each ends at once, in Go within the 100 ms a source's `Read` is waited for,
    as the language has it, `context.Canceled` or `context.DeadlineExceeded` under `errors.Is`, the
    signal's `reason`, and a `CancellationException`, or null from the caller's `withTimeoutOrNull`,
    and as no timeout of the runtime's, in Kotlin/JVM with each thread of `Dispatchers.Default` held
    in a `runBlocking` around a call as on a free one, and on each target that closes one with an
    upload's source whose `close` blocks, such as a server request's `Body` in Go, is sent again by
    nothing, starts no further read of the source of a body it was writing, and, where a request was
    open, closes its connection, or over HTTP/2 its stream, but on Java 11 to a server that has sent
    no byte of an answer, which a cancelled `GET` or `HEAD` may reach twice there; under
    `RetryOnUncertain` `always` a `POST`'s 500 is sent again and under `never` a `PUT`'s is not; a
    `Retry-After` written as an HTTP date is waited for as the seconds it names would be, and with
    `RetryAfter` false the backoff's wait alone is; a response whose headers arrive past
    `Timeout.Request`, after a redirect or not, fails with a timeout at that bound; a client whose
    `Timeout.RequestEnvVar` variable holds a duration in range gives it to each operation whose own
    entry sets no `Request`, and one holding none is refused, naming the variable and not its value;
    a pager waits `AutoPageDelay` before each page after the first, and a poller each wait of
    `Polling.Backoff` before each poll, or a poll's `Retry-After` where it is longer; a key the
    runtime generates goes on each attempt of one call and differs between calls, a caller's own
    goes as given, under `unsafe` a `POST` declaring no token gets one in `Header`, while one
    declaring a header parameter of that name sends what its caller gave it, once, and no key where
    the caller gave none, and under `never` none goes; the `User-Agent` is the template's expansion
    with the caller's application as one more product and then the product of each `AgentEnvVars`
    variable set, in their names' byte order whichever the list names first, an application name
    that is no token refusing the client, a client under `AppInfo` false having no setting for an
    application and sending none, and `Telemetry.ClientHeader`, set, carries the same; a hook is
    handed only the kinds `Logging.Events` lists, and an empty list leaves the client no hook to
    take; an event carries the value of the `Telemetry.RequestIDHeader` header; a
    `RequestGuard.ForbiddenOptionKeys` naming a key is reported on each first target as a setting it
    cannot apply; and each member a caller sets when it runs ([runtime
    policy](../contract/runtime-policy.md#what-a-layer-writes)), set on a client, changes what every
    operation does, one an operation's own layer sets included, set on a client `WithOptions`
    derives changes that client's calls alone, as a transport given there does, and outside its
    range, or as a duration of 1500µs, refuses the client; on Multiplatform a Swift caller naming no
    member of the runtime's `Duration` but `ofMilliseconds`, `parse` and `toMilliseconds` sets each
    duration and backoff, the client reading 60000 ms for a `requestTimeout` parsed from `PT60S`,
    reads an event's `wait` as the wait made, and catches, as a `RefusedException` naming the
    setting, the refusal of `P1M` and of `PT0.0015S` at `build()` and of a `maxPages` of 0 at
    `withOptions`, which a setter over `kotlin.time.Duration` or a `build()` with no `@Throws`
    fails.
38. **T-38 · Enums over every value type** — on every target, an enum of each primitive a
    `ValueType` can name, `bool`, `integer`, `number`, `decimal`, `date`, `uuid` and `bytes` among
    them, closed and open, but an open one over `bool`, which declares no constant (T-36), encodes
    each member with no `WireName` as its value type's JSON kind and decodes it back to the constant
    of the first member holding its value, a number spelled with trailing zeros included and a
    `string` enum repeating a value among them, and two members holding one value under two
    `WireName`s write the first's and read either as it, while two `uuid` members differing only in
    case decode to two, and a member sent in a query parameter and read from a response header
    travels as its wire form's text. Where the target's constants cannot hold the type, the member's
    value is reachable as the row's type, and a `datetime_offset` member the row's codec refuses,
    such as a leap second, fails only where its value is read. An `integer` member past the default
    row's range draws `emitters/<target>/unrepresentable-enum-member` and leaves the enum's form as
    it would be without it, and every member is written as a value JSON compares equal to the wire
    form of the first member holding its value ([a member on the
    wire](../refine/enums.md#a-member-on-the-wire)).
39. **T-39 · Shipped names** — on every target, a generation whose operation collides with nothing,
    then a revision adding one that collides with it and whose ID sorts before it, so that rule 2
    alone would hand the newcomer the name, regenerated against the first generation's manifest,
    keeps the first symbol unchanged and gives the newcomer a suffix; the first generation is
    byte-identical in both declaration orders; a renamed `operationId` renames its symbol, and a
    renamed path variable keeps it, a suffix included, and so do the symbols derived from it; an ID
    that now names another entity, its correlation key differing, is not pinned; an entity with no
    key is never pinned, and a removed and an added one are not matched; a prior manifest of another
    `CorrelationVersion` pins nothing; an operation moved into a group whose client shipped its name takes a
    suffix there, in the root unit as under a split by group, the incumbent's symbol unchanged; a
    suffix that would make a name the scope reserves, as two groups rendering `com` would on Kotlin,
    is passed over; a type added in a name differing from a shipped one's in letter case alone, its
    ID sorting first, leaves the incumbent's name as it shipped and on Kotlin takes a suffix; two
    types that shipped as Kotlin's `Result_` and `Result_2` keep them beside a third `Result` added
    with an ID sorting before both, which is `Result_3`; names whose words differ only at a break
    letter case cannot mark, properties `v1.2` beside `v12`, `a-日本` beside `a日本`, `count-ℤ` beside
    `countℤ` and `a-ß` beside `aß`, an enum's members `1.0` and `10`, and on Go the constants of
    `V1`'s member `2` and `V`'s `12`, render apart with no suffix, a letter beside a digit taking no
    `_`, as a schema `10_gbps_to_100_gbps` renders `Type10GbpsTo100Gbps`, and on Multiplatform the
    entries of `1.0` and `10` export to Swift as `value1_0` and `value10`, while of `V12` and `v12`,
    one name, the second takes its suffix after `_` (Go's `V12_2`); names of different words that
    render alike, `iOSVersion` beside `IOSVersion` under a convention reading spellings, `user_id`
    beside `user_i_d` under an acronym `ID`, `ıd` beside `id`, a property `1000` beside one spelled
    `field_1000`, on Go a decomposed `café` beside a property spelled `cafeu0301`, two names with no
    words, `=` beside `==`, and in a scope compared folded two that render apart, types `Straße` and
    `Strasse` on Kotlin, each draw one `emitters/ident/collision` on a target that gives one a
    suffix, naming both and what each was given, two of one neutral name drawing none; members are
    named rank by rank, each rank's own names before any suffix, the source's before a hint's and,
    of each, those neither inferred nor suffixed first, whatever order they arrive in, so a type
    `UserCreate` keeps its name beside the declaration a type `User`'s create shape takes, whose key
    sorts first and which is `UserCreate2`, as does an anonymous type hinted so, an operation
    `get2` keeps `Get2` beside two named `get`, `Get` and `Get3`, a property spelled `field_1000`
    keeps `Field1000` beside a property `1000`, `user_i_d` keeps `UserID` beside `user_id` under an
    acronym `ID`, both declared or both hints, and a declared type keeps its name beside an
    anonymous type whose hint repeats it, whose ID sorts first, under an acronym that cases both
    too; an anonymous type is named by its owner path, so in either declaration order an operation
    added, with inline bodies or using components two operations use already, a member added and a
    status added above the lowest rename no type, where no name they bring collides with one there
    ([what an edit renames](../../ir/derived-facts.md#owner-paths));
    a thousand names rendering alike in one scope resolve in work that grows as their count does,
    the search for a suffix never starting again from `2`; and on Multiplatform a type added in
    another unit, its ID sorting first, leaves an incumbent's Objective-C name as it shipped
    ([collisions](../refine/naming.md#collisions-and-the-names-a-generation-shipped),
    [breaks](../refine/naming.md#a-break-letter-case-cannot-mark-takes-an-underscore)).
40. **T-40 · Manifest and integration** — a first generation writes every file and its manifest and
    reports `engine/manifest-absent`, into a root that does not exist yet too, and prunes nothing
    but what a write journal records and a file of the generation's at a path colliding with a
    generated one; a regeneration whose inputs all match writes nothing and leaves every
    modification time; a file the generation drops is pruned by its digest, a marked one and one
    that can hold no comment alike, with each directory that leaves empty; an untracked file at a
    generated path is rewritten where it carries the marker and is `engine/artifact-would-overwrite`
    where it does not, nothing written; with the manifest deleted a file this generation drops
    stays; a file renamed in letter case alone is pruned and written, its content changed or not,
    and is `engine/artifact-would-overwrite` where its owner edited the file at the old path, on a
    volume that ignores case and one that does not, and where that rename was interrupted and the
    next generation drops the file or renames it again, a file both paths resolve to is pruned once
    and none is reported edited; an untracked file at a colliding path of a generated one, by its
    name or by a directory it passes through, `readme.md` where a generation adds
    `README.md` and `Models/user.go` where it generates `models/user.go`, is pruned and the
    generated path written where its digest is up to date or it carries the marker, its bytes
    changed or not, and is `engine/artifact-would-overwrite` where its bytes are its owner's, alike
    on both volumes, as an edited file under its marker is where the volume resolves the tracked
    path to it, while an edited file at the generated path beside an empty directory at a colliding
    one is kept; a file and a directory trade places both ways, a directory left empty in the way
    removed, and a file that stays in a write's way, its owner's or an edited one, an untracked
    empty subdirectory under a directory a write replaces, or an edited tracked path whose folded
    path is a directory prefix of a generated path or vice versa (`Models` beside `models/user.go`,
    `Models/user.go` beside `models`), on a volume that ignores case and one that does not, is
    `engine/artifact-would-overwrite` before any write; one changeset refuses every path something
    of its owner's is in the way of, and none for a directory that only what other findings name
    keeps, so once its owner has moved everything a changeset names, the next refuses no generated
    path that one did not; a directory at a colliding path of a directory a generated path passes
    through, an up-to-date file's too, is the same error unless the run's prunes and directory
    removals remove it first, and so is a file there, `Models` beside `models/user.go`, on either
    volume, one named by a canonically equivalent name being the path's own on a volume that joins
    the two and a colliding one on a volume that does not; a directory at an orphaned tracked path
    that collides with a generated one, `Setup.kt/notes.txt` beside `SetUp.kt`, is the same error
    where it holds anything; an empty directory at an orphaned tracked path, or at a colliding path
    of a generated or tracked one or of a directory one of them passes through, is removed with each
    directory above it that leaves empty; a symlink at a generated path or above one is the same
    error, and one at or above an orphaned tracked path is kept and reported `engine/file-edited`,
    nothing written or pruned through it, though `os.Root` follows a symlink above the path to a
    file whose digest the manifest records; a file at the manifest's path that is no manifest, or at
    the write journal's that is no write journal, or a directory or a symlink at either path or at
    the temporary path both are written through, is `engine/invalid-manifest` with nothing written,
    and a file at that temporary path makes a regeneration that otherwise changes nothing remove
    that temporary file first and write its write journal; a write interrupted between its temporary
    file and the rename leaves that file at `.morphic.tmp` beside its destination, and the next run
    removes it before its first write, whether or not it writes that destination, never keeping its
    bytes as its owner's, counting it pruned or reporting it, one the manifest's or the journal's
    own write left being removed first before the next write journal is written; anything else its
    owner holds at `.morphic.tmp` where the run writes a file beside it, and a file there where the
    run records a path beside it, `.Morphic.Tmp` among them on a volume that ignores case, is
    `engine/artifact-would-overwrite` naming it before any write, while a run that changes nothing
    minds none of them and one writing no file beside a directory or a symlink there leaves it; no
    history of runs interrupted anywhere, their paths changing, with its owner saving, deleting and
    linking between and within them, at that name as elsewhere, a manifest deleted among them, and a
    power loss keeping or rolling back each change no sync made durable, loses what its owner saved,
    but a file saved there beside a path an interrupted run's write journal records, or lets a
    record land before what it records is durable, and none takes back what a finished run did; a
    root holding another target's manifest, or its write journal alone, is
    `engine/manifest-target-mismatch`, and nothing there is pruned; two targets whose roots are one
    directory, or one inside the other, by the path fold or through a symlink, are refused before
    any target runs; of two targets one of which would overwrite a file, neither is written, in
    either order they are named, and at the `none` threshold, or under a triage rule overriding the
    code's severity to one below the threshold, the other is written and that root left as it was,
    as the root of a target reporting an error and no artifact is, where one reporting a warning and
    none has its files pruned; a root changed between its changeset and its writes, a file edited or
    a second changeset applied, is refused with nothing written, and a file or an empty directory
    added under a directory a write replaces is refused when that write meets it and left there, the
    next run finding it in the write's way; a root planning found absent is made only once its
    writes are applied, and a refused run leaves none; a write interrupted after any single
    operation on the disk, a temporary file made, a file removed, a directory removed, the lower of
    two that one pruned file leaves empty among them, a directory made, the leftover temporary file
    of the manifest's or the journal's own write removed, or a file written, recovers over any root
    when the same generation or a later one runs next, itself interrupted at any operation and run
    again, the tree then an uninterrupted run's, with no empty directory the root did not hold, no
    temporary file, no write journal and no file reported as edited or in the way, and the run after
    it doing nothing, a run interrupted before its write journal landed being one that never ran but
    for the temporary file the next run removes; so does a first generation over untracked marked
    files, interrupted before it replaced them, a run interrupted before it replaced an empty
    directory with a file whose path the next generation drops, and a run interrupted once it
    replaced a directory `a/b` with a file `a/b`, whose next run removes nothing above the orphaned
    `a/b/x.go`; an orphaned path below a file such an interruption leaves removes nothing; a write
    journal records no new digest at a path kept as user-edited, so a save of exactly those bytes
    after an interrupted run stays its owner's; a spec reformatted, one drawing a warning among
    them, is the same generation; a generated file edited outside its regions is reported
    `engine/file-edited` and neither overwritten nor pruned, by the next generation too, an entity a
    rename moves out of it written in its new place and its regions left in the kept file, written
    once, while one edited only inside a region, or checked out with other line endings, is not an
    edit; a region follows its entity into the file a rename moves it to, one the declaration
    enclosed still inside it, and one whose entity is gone is reported and its file kept; a scoped
    run's manifest keeps every entry it left out; the staleness check lists no entity a correlation
    key carried across a renamed path variable; a file written once is never written again, even
    after its user deletes it, nor reported when its user edits it, and one marked
    `@morphic:ignore-file` is never written, pruned or reported; a hint's key, a runtime-policy key,
    an envelope's `Except` entry and a `Remount` group naming nothing in the document each draw
    `emitters/unmatched-key` once, naming the entity of the same correlation key, and no other
    diagnostic; a README's text outside its blocks and its frozen blocks survive byte for byte, an
    edit outside its blocks draws nothing and one inside an unfrozen block is replaced and draws a
    warning, a block new to the generation lands beside its neighbours in the generated order, the
    first of them included, a block whose ID holds `-->` keeps its markers whole, one frozen before
    its entity's path variable is renamed gains no twin, and its table of contents lists the user's
    headings; and a manifest of an older `SchemaVersion` is migrated, one of a newer, or a write
    journal of a newer, refused as `engine/unsupported-manifest-version` with nothing written
    ([write / integrate](../write-integrate.md)).
41. **T-41 · Docs** — the docs emitter renders every answer the plan lists, `Return`, `OtherResponses` and
    `Errors` with the service's `CommonErrors` among them, the `Default` once wherever the plan
    places it, and every content, the primary response and the chosen content first; a table for
    each projection a type's `plan.Type.Shapes` gives it, marking the members it requires, a
    write-only property in no read shape's, a model created by one operation and patched by another
    given a table for each, a model whose members and those of the models it holds carry no
    visibility marker one table for every shape, a patch's apart only where it or a model it holds
    requires a member or gives one a default, a patch table showing no default, and a type no shape
    reaches one unprojected table anchored by its model alone; each `plan.Type.UndeclaredRequired`
    name a row with no anchor, required save in a patch table, each member anchored once, where the
    model declaring it is rendered and in the first of its tables that holds it, each table anchored
    too, once for each shape it shows, through the page's ID-keyed resolution so a member named
    `create` beside a create table keeps its own anchor, two tables on one page never sharing one
    and the collision check reading anchors within a page, and a patch body linking to its patch
    table, a member no table of its declaring model holds anchored in the first table of a model
    whose flattening holds it, an inherited one linked there and an anonymous model composed in
    place no table of its own; a model narrowing a union a table for each entry of its
    `plan.Type.Composed` in each shape, each holding its variant's members beside the model's as the
    entry's flattening takes them, so `rulesets_ResponseRule`'s tables mark required the five
    members it requires and its union's variants do not, each naming the variants its
    `SelectedVariants` lists and the tags routing to it and anchored from the model, that
    `SelectedVariants` and its shape, a value of it redacted at each member the `Redacted` of an
    entry admitting it lists, an inclusive one at those of every entry admitting it, and whole where
    a variant its `SelectedVariants` lists is sensitive, a union of unions a table for each entry it
    expands to, each member anchored once, one the model declares in the first table holding it and
    one a variant declares where that variant is rendered, an anonymous union only the model's
    composition reaches giving its anonymous variants no table of their own and naming them
    unlinked, a model `plan.Type.AllowsUnknown` marks documented as holding variants the document
    does not list, a model adding nothing to its union showing that union and no table, and one the
    plan composes no entry for listing its own members beside its union, linked; each example
    through the shape it is shown in, a write-only member in no response's; a placeholder for every
    redacted value, on pages, in agent documents and in samples, a sample's written by its SDK
    target; and raw HTML in a description rendered through the allowlist on pages and in agent
    documents alike, a `<p>` and a `<code>` as themselves, a `<br/>` as a line break, the
    description's inline raw HTML and HTML blocks read by an HTML tokenizer against its own stack,
    never in raw-text mode, so `<p>Use the <title> field</p>` and `<p>a <title/> <b>b</b></p>` keep
    their paragraph, a self-closing `<p/>` read as its start tag, every listed tag written from its
    name, a description's `<table>`, nested or not, rendered as text, and each page, parsed as a
    browser parses it, keeping its own elements, cells and rows around every description of a fixed
    hostile corpus, text decoded and written escaped, a `<p>`-led description among them, an element
    left open closed at its end and an end tag it never opened, such as `</td>`, rendered as text,
    `<key>` keeping its place, `<ul><li>a<li>b</ul>` closing the first item implicitly, an end tag
    matching an element below the top closing it and those above it, `<ul><li><p>a<li>b</ul>` two
    items, a listed tag's unlisted attribute such as `target` dropped, a GitHub-style table kept as
    preformatted text, a refused `a` its text and a refused `img` its `alt`, else its tag as text,
    as the golden spec's `<img src="cid:logo">` is, an `&#106;avascript:` destination refused once
    decoded and an image's `mailto:` source refused, and a `<td>` or `<li>` with no parent on the
    description's stack rendered as text so a description in a cell adds no cell to the page's
    table, `Example.Description` and `ExternalDoc.Description` read as CommonMark like `Docs.Description`,
    and an attribute outside the list, a comment and a placeholder such as `<key>` as text, a
    summary escaped as text; a link from spec text written only under `http`, `https` or `mailto`
    or, in a description, as a relative path resolved against the configured base, a relative URL in
    a field of its own rendered as text with the warning, and a `javascript:` destination, a
    fragment alone and a relative path with no base each rendered as the link's text with the
    warning `emitters/docs/link-unwritten`, in a description's links and images, `ExternalDocs` and
    every other URL the document gives alike, and a `TermsOfService` that is text rendered as text.
    Every channel, message, auth scheme, an `unresolved` one included, and declared type but a
    primitive has a page, and so does an anonymous model, union or enum more than one reference
    reaches through anonymous containers, so no table is rendered in two places and a type spelled
    where it is used takes no anchor; a decorator has no page, table or anchor of its own, renders
    and links as its `Alias` and folds its annotations onto the position, so a 3.0 decorator and the
    3.1 `$ref` render alike; a recursive type is linked by its ID and never inlined, and an entity
    left without a route is the error `emitters/docs/route-missing`, every service and group routed,
    a property no model declares, a header's or a resource's, a row of its holder with no anchor and
    no diagnostic, and so is a write-only member of a model only responses reach, which no table
    holds. Two slugs colliding in one template's scope are told apart as identifiers are, also when
    they differ only by letter case, and two entities resolving to one URL, agent documents among
    them, are the error `emitters/docs/route-collision` naming both, also when the URL templates are
    changed; every link, one to a page no entity owns among them, and every `Docs.Refs` span
    resolves through the route plan, a span inside raw HTML, a link, an `a` the description opened
    or a code span, and one naming a type no route reaches, rendering as its text with no
    `route-missing`; a version switcher, listing only the labels `Routes` keys in
    `Document.Versions` order, links one entity across snapshots, a model's page and never one of
    its tables, the page holding an anonymous model's table where a version gives it no page, from
    the tables `RoutePlanner` returns, marks the run's `Snapshot` current, and an entity a version
    lacks to that version's page saying so; two snapshots' pages of one entity lie under their
    labels' directories, neither run overwriting or pruning the other's, all of them one generation
    whose manifest holds each run's under its label, a dropped label's and a renamed slug's files
    pruned, the `""` snapshot written at the root and a label that is no single path segment
    `engine/snapshot-label-invalid`, `.` and `..` among them, labels `v1`, `V1` and `V1-2`, in that
    order, writing under `v1`, `V1-2` and `V1-2-2`, labels `v1-2`, `v1` and `V1` under `v1-2`, `v1`
    and `V1-3`, and `Straße` and `STRASSE` under `Straße` and `STRASSE-2`, the switcher showing `V1`
    and linking `V1-2`, and a document of `V1` alone under `V1`, a label that is a Windows device
    name before a first dot, one holding a character Windows refuses, as a `:` is, or ending in a
    dot or a space, and two of 255 bytes that fold alike, the second's directory passing the limit,
    each drawing `engine/snapshot-label-invalid` before any target runs, naming the label and the
    rule it breaks, a label with `#` or `%` percent-encoded in links, a target that is not
    cross-version named for its artifacts on a sliced document writing the one snapshot T-69 says,
    run for samples alone on each other, and the last label's run taking a prior's `""` entry when
    the document gains versions; only the run of the last label `Routes` keys writes the site-scope
    `llms.txt`, at the output root, one routed under a label's directory refused as a collision,
    neither pruned nor taken for an edit when another label becomes last, the generation's manifest
    a `Generations`, and the `""` snapshot's run writes one index for its site and version; a target
    that becomes cross-version reads its prior `Manifest` as the `""` entry and one that stops being
    so reads the entry holding the spanning files; a run whose context is done after `RoutePlanner`
    returns fails; and a target is cross-version exactly where its generator implements
    `RoutePlanner`, no flag saying so. A CLI's help keeps a placeholder, a comment and a link's URL
    as text, keeps line feeds and tabs and drops every other control character. A body narrowing a
    union gives the flags of each of its entries, those of two entries excluding each other, and
    never echoes one whose member an entry's `Redacted` lists. A nested group's route joins its
    groups' slugs. Agent documents and `llms.txt`, at site, service, version and target scope, share
    the pages' URLs, escape spec text, write each description back out within its item, an unclosed
    fence closed there and a reference definition reaching no other, mark an operation safe or
    idempotent from `plan.Operation.Effects`, and warn of destruction only where the `Destructive`
    hint is set. The docs target decodes the `Extra` members it defines strictly, reporting a wrong
    shape as `emitters/docs/extra-invalid` and coercing nothing, and shows a code sample the
    document declares as authored beside the SDK targets' samples, a language that is no single word
    left off its fence. A code fence in an agent document is longer than any backtick run it holds.
    A sample comes from each SDK target, for each operation its callers call, in each language its
    callers write, Kotlin and Swift from a Multiplatform one, a missing one
    `emitters/<target>/sample-unrendered`, a target run under a `Scope` still returning one for
    every operation, and a target whose generation writes nothing still returns its samples; a
    sample's values are the `Input` of its operation's first success scenario, declared or else
    assembled, one ending in no `Error`, a bodiless one among them; a run made for samples alone
    reports what any run of its target reports; an operation the API starts, a webhook, a callback
    or a message the client receives, has no sample and no diagnostic; a docs target run alone shows
    the samples of the targets its options name, which the engine runs for it with the configuration
    and prior manifest each would run with, writing none of their artifacts the run does not name
    and running one the run does name once on each snapshot, with its artifacts on the one T-69
    says, one with no configuration refused; an operation with no success scenario has no sample,
    drawing no diagnostic where `Assemble` off chose that and `sample-unrendered` where a required
    input held no example; a named target the registry lacks, without `WritesSamples` or that reads
    samples itself, its generator implementing `SampleConsumer`, is `engine/sample-target-invalid`;
    and a docs generation whose samples, routes or snapshot label
    changed, its own inputs unchanged, is a new generation ([docs and mocks](../docs-and-mock.md)).
42. **T-42 · One set of examples** — a declared example is used everywhere and labelled authored,
    one holding only an `ExternalURL` shown as a link and held by no set, and one its type and
    constraints refuse, visibility set aside, is `emitters/plan/example-refused` and left out
    everywhere, an open enum admitting a value it does not list, a query parameter's string example
    `a,b` of a list under `style: form, explode: false` the list of `a` and `b` where it lists
    strings and refused where it lists integers, and its number example `8` the list of `8` where it
    lists integers and refused under a `minItems` of two; shown through a shape, through
    `plan.ProjectExample` alone, an example drops the members the shape does not hold, none of a
    free-form object's, and fills each it requires and lacks from that member's set, marked
    `Inferred`, and fills nothing with `Assemble` off, so a response-form example serves a create
    shape and a patch body's may leave out a required member, one it cannot complete, or a
    `StrictOneOf` union's value two variants admit once shown in the shape, giving way to the set's
    next, a union value several variants admit refused by `Build` where the union's `StrictOneOf` is
    set and elsewhere shown by `ProjectExample` through all of them, a key the catch-all admits
    kept, an `UndeclaredRequired` name filled from its catch-all's set and a filled example labelled
    generated; a property or a parameter declaring none and adding no constraint takes its type's
    set, an enum member its own value, an operation declaring no success scenario, where every
    required input's set holds a value, one assembled, each value shown through the shape its
    operation sends it in, from its required parameters' sets, its optional parameters' declared
    ones, its body's, required or not, and its return content's, after those it declares, always
    `Inferred`, its `Input` a `ScenarioInput` keyed by `ParameterID` with the body in `Body`, save
    on an operation binding a parameter into its body, where those parameters state it and `Body` is
    nil, and none with `Assemble` off, a position whose type is a decorator its own examples, else
    the nearest decorator's, else, adding no constraint, its `Alias`'s set, a message's, keyed by
    its ID, its own declared examples, else those of its payload's contents paired with its headers'
    set, that pairing `Inferred` and off with `Assemble`, and a content's or a variant's set, read
    through its one plan function alone, which reports nothing since `Build` reports each refused
    example once, is its own declared examples, else its type's, which the docs, the samples and the
    mock read a body's examples from. A model narrowing a union is checked and shown as that union
    over its `plan.Type.Composed` entries, a value no entry admits refused and one shown through
    each entry admitting it, filled from what that entry requires in the shape, and a model adding
    nothing to its union as that union. Where none applies, the value synthesized is valid against
    its constraints and its type's validation-only constructs, as `browser-rendering`'s body holding
    `url` or `html` and never both, a value failing them left out and reported and a declared one
    refused, marked `Inferred`, identical across regenerations and in both declaration orders,
    seeded from its ID where no correlation key identifies it, a choice on a recurrence or past
    `ExamplePolicy.MaxDepth` taking the first variant or member from which a value ends, so a
    required recursive union ends, and the same in the docs, the samples, an SDK's tests and the
    mock. A synthesized model holds for each member the first value, of its own set and then of the
    sets of the declarations its flattening overrides, that every declaration of it admits, else its
    own set's first, so a member a later conjunct redeclares as a plain string keeps the value an
    earlier one pins and a failure schema's `success: false` is taken over the success shape's
    `true`, a model narrowing a union a value of one of its entries, chosen as a variant is and the
    same in both declaration orders, so `rulesets_ResponseRule` has one carrying the tag routing to
    its variant, and a model adding nothing to its union its union's set where it adds no constraint
    to it, else a value of one of the union's variants, and a list its set's values in turn,
    distinct where `uniqueItems` or a map's keys require it, a `uniqueItems` list left below its
    minimum unsynthesizable, a declared one whole and a synthesized one cut to the depth the bound
    leaves, so an optional recursive member ends and a required `Nullable` one ends with `null`; the
    bounds cut only optional members and the entries of a list or map past the larger of `MaxItems`
    and its minimum, or past its minimum deeper than `ExamplePolicy.MaxDepth` or on a recurrence of
    its type, so a model requiring a list of itself and a recursion through no model, as
    `cws_JSONValue`'s, end, so a required member nested deeper than `ExamplePolicy.MaxDepth` and a
    `minItems` or `minProperties` above `MaxItems` are met; one the synthesizer cannot make valid, a
    required cycle among them, or holding more than `plan.MaxExampleValues` values is
    `emitters/plan/example-unsynthesized` and left out; with `Synthesize` and `Assemble` off, no
    entry of `Plan.Examples` is `Inferred`, and with `Synthesize` off a response content left with
    none is `emitters/mock/example-missing`, never a body it invents; and a negative bound is
    `emitters/plan/policy-invalid` ([one set of examples](../docs-and-mock.md#one-set-of-examples)).
43. **T-43 · Redaction** — on every target, a value redacted through `Property.Secret`, through
    `Parameter.Secret` and a response header's `Secret`, through a sensitive component and a type
    whose `Base` reaches one, through a list's sensitive element and a map's sensitive key and
    value, through a union's sensitive variant, and through a member a later conjunct redeclares
    without `Secret`, shows as `[REDACTED]` in every string form of each type holding it, held by
    value or by reference, a union's and its variant wrapper's among them, and in Go shows nowhere
    under any verb and flag `fmt` takes, `%d`, `%s`, `%w` through `Sprintf`, `Errorf` and
    `log.Printf`, and `%p` of a value among them, of one held directly, by pointer, in an exported
    and an unexported field of the test's own type, in a slice and in a map, and of a failure
    holding one, which a member held as a plain field or through a pointer fails, nor in either
    `log/slog` handler's output for a failure or an `OtherResponse` holding one, by value and by
    pointer; and it shows as the marker in a sensitive type's own form where the target declares
    one, an enum's and a model's among them, in the form of a response whose body's own type is
    sensitive, of one whose body is the member a property marked `Secret` holds in an envelope and,
    in Go, of an envelope's failure no declared error admits, its body holding a value at a position
    the envelope redacts, in that of each wrapper of the runtime's a member is held in, or there, as
    in Kotlin's `Optional`, nothing of the value at all, in every logging event, one a structured
    logger writes as JSON included, and in every error message, a transport failure's that quotes a
    redacted path segment or query value included, a collection as the marker alone and a map whose
    values alone are redacted with its keys shown, and two models holding equal secrets are equal to
    a comparison by content, `reflect.DeepEqual` among them, and two holding different ones are not;
    and it goes out and comes back on the wire byte for byte, an optional one left unset absent from
    the request and one set to its zero value written, and in Go a redacted field of each form an
    optional position takes, an `Opt`, an `OptNil`, a map, a slice and a pointer left nil, a nil
    pointer to a type declaring `IsZero` on its value and one declaring it on its pointer among
    them, and a number under implicit presence, written and left out exactly as a plain field of its
    type and tag is, never panicking; a member one variant of an inclusive union marks and another
    does not is the marker in a log of it and shows in no other form of it, in Go under no verb and
    flag, one a pointer has no form for among them, and held in an unexported field, where the other
    states the position as a member no `json` tag can name, as a tuple's against a list's element
    and within an `any`, and the fallback of a union whose variant holds a redacted position shows
    none of what it holds; a raw body holding one is never logged or printed
    ([redaction](../refine/redaction.md)).
44. **T-44 · Stability** — an operation's own tier, its nearest group's when it states none, and
    none when no group states one, each resolved once in `plan.Operation.Stability`; an `alpha` and
    a `beta` operation's documentation names its tier and what it means on every target, an unstated
    one names none and no badge reads it as `stable`, and each target's opt-in requirement is held
    where it has one, on each method the operation lowers to, its `WithResponse` method among them
    ([stability](../operations/stability.md)).
45. **T-45 · Page walks** — on every target, a paginated operation's own method is the one it has
    with its pagination turned off, the same in its signature and in what it returns, one page, its
    documentation alone naming the pager; its pager sends nothing until it is read and gives the
    walk's items and its pages, a page's total and continuation readable; and a pager ends at the
    first page meeting each condition `PagePlan.Stop` lists, alone and together, `short` against the
    limit the call sent, `total` against both totals and `no_more` at a page whose flag is false,
    null or absent though it hands back a cursor; a condition the page gives nothing to read for
    ends nothing; and whatever `Stop` lists, the walk ends at a page giving no continuation under
    each strategy reading one, `link_header` among them, and at a page holding no items under
    `offset` or `page`; under an empty `Stop` a repeat on a page holding no items ends it too, a
    link resolving to its own page's URL, an empty one and one spelt with other letter case in its
    host or its percent-encoding among them, and a cursor or token page handing back the value its
    request sent, while a repeat on a page holding items, and every repeat under a listed condition,
    is followed, the pager reading all 6 items of a server whose constant cursor names state it
    holds, 3 pages and an empty one, under an empty `Stop` and under `[empty]`, and failing at
    `Pagination.MaxPages` against one handing back the cursor it was sent beside the same items,
    under an empty `Stop` and under `[no_next]`, and ending after three pages holding `0 1 0 1 0 1`
    against one doing so beside the items 0 and 1 and a total of 6 under `[total]`; an empty cursor
    under a `Stop` without `no_next` is sent back; a string offset and limit are sent as decimal
    text, a `number` one as a JSON number, a total of `2.5`, of `"ten"` or below 0 ends nothing, one
    a JSON number spells `1e2` or `100.0` is 100, a total past every target's integer is compared
    whole, and a next offset past an `int32` input's range fails the walk naming it, unsent; each
    next request is the last with the cursor or token read at `CursorIn`, the offset plus the items
    read, or the number plus one, the first counted from a declared default, unmarked, else
    `plan.Policy.FirstPage`, marked under `Page.FirstPage` in `plan.Operation.Inferred`, a declared
    minimum of 0 beside a default of 1 starting at 1, and a string input sent the number's decimal
    text, and with that null an operation whose input declares no default has no pager and draws
    `emitters/plan/first-page-unknown`; and a link is a `GET` of it, on a `POST` operation too,
    resolved against its page's URL, `?cursor=2` against `/v1/things?limit=5` being
    `/v1/things?cursor=2`, sending no body and each header input again, carrying credentials to
    another origin only as a redirect would
    ([pagination](../operations/pagination.md#what-a-pager-sends-next), [plan
    policy](../plan/policy.md#a-page-walks-first-page)). A pager that ends on a repeat under a
    listed condition or on a page holding items, follows one on a page holding none under an empty
    `Stop`, takes an empty cursor as none without `no_next`, reads a total of `1e2` as none, wraps a
    number, or counts from a minimum, fails it.
46. **T-46 · A model composing a union** — on every target, a model composing a discriminated union
    by `$ref` beside a property of its own decodes a payload of each variant into the variant
    composed over it, the model's property beside the variant's members, and encodes it back byte
    for byte, each tag and the default routing as they do where the same union is written beside the
    model's `allOf` and the compiler distributes it; so do an undiscriminated union as a `Base`, a
    union one of whose variants is a union, a union a subtype composes as a `Mixin`, under its
    base's discriminator, and a union the model reaches through a model it composes. A variant's
    `readOnly` member is in no create or patch shape of the model's, and each variant composed there
    requires what its entry's `RequiredProperties` lists, redacts what its entry's `Redacted` lists
    and marks deprecated each member its entry's `Deprecated` holds, a variant over a free-form
    object keeping every member where the model adds a required name alone, while a model composing
    a union of one free-form variant, as `type: object` beside an inline `anyOf: [{type: object},
    {type: string}]` lowers, declares its own members and no variant, so each of
    `rulesets_ResponseRule`'s variants requires the five members the model requires beside those its
    union's variant does, and a member only one of the union's variants redacts is redacted in the
    variant composed over it alone. Adding a variant to the union renames no variant composed there
    and no union nesting entries, each keyed by the model and its `SelectedVariants`, or the start
    of `SelectedVariants` its entries share. Read by a client under `OpenUnions`, such a model keeps
    a variant its union does not list, and one whose variant holds the model compiles, the union
    breaking the cycle. Every target declares one variant for each entry of the model's
    `plan.Type.Composed`, each a shape `ir.NarrowedShapes` lists ([the shapes of a model narrowing a
    union](../../ir/models.md#the-shapes-of-a-model-narrowing-a-union)), and no other, entries
    sharing the start of their `SelectedVariants` nested as a union of them, and a model composing
    its union through an alias scalar, as a 3.1 `$ref` beside a `description` hoists, narrows it as
    one naming the union does. An entry requiring a member that the model and a variant it is over
    pin to finite sets sharing no value is left out: `Item: {allOf: [Leaf, Node]}` over a `Node` of
    `Group` and `Leaf`, each pinning `kind`, declares the one variant over `Leaf`, still as a union,
    routes the tag `group` to no variant and has no table, flag or example over `Group`; an entry is
    kept where the member the two pin apart is one its `RequiredProperties` does not list; a model
    every entry of which is such keeps them all, each member as its flattening takes it; and a
    variant that pins a member both ways itself keeps its entry under a model pinning it as the
    variant's later declaration does, `SelfBody: {allOf: [Env, Failure]}` keeping its entry over
    `ErrBody: {allOf: [OkB, Failure]}`, since neither side reads a declaration its own flattening
    overrides. A model its union lists is that variant, a model the union's sum holds. A model
    adding nothing to its union aliases it, and one narrowing two unions, one whose union has a
    variant composing it or reaches itself through its variants, one over a key-tagged, enveloped or
    index-tagged union, and one whose entries, with what their walks read, would pass
    `plan.MaxComposedSize`, among them one holding few members over a long composition and one over
    unions nested deep, each beside one leaf, which `Build` reports as
    `emitters/plan/composed-limit`, each draw a diagnostic and degrade
    ([inheritance](../refine/models.md#inheritance)).
47. **T-47 · Values as text** — on every target, under T-12's interception, a value of each
    primitive sent in a path, a query, a header, a cookie, a form field and a `text/plain` body is
    the text [values as text](../refine/text.md) gives it: a `float64` 1 as `1` and 10²¹ in plain
    notation, a `float32` `0.1` as `0.1`, a `float64` 2⁻⁴⁴ as `0.00000000000005684341886080802` on
    each JDK the target supports, a `decimal` `0.10` as `0.1`, a `datetime_offset` at a whole minute
    with its seconds, at a zero offset with `Z` and at `+02:00` in a query as `%2B02%3A00`, a `uuid`
    given in upper case as lower case, `bytes` as padded base64 percent-encoded in a path and as it
    is in a header, a space as `%20`, a query parameter named `a<b` as `a%3Cb`, a `,` in a member of
    an unexploded query list as `%2C`, a `form` list in a cookie whose `Explode` is unset as an
    exploded one, `p=a; p=b`, an unexploded `cookie`-style list as `p=a,b`, `a/b?c#d` and `a//b` in
    a path under `AllowReserved` as `a/b%3Fc%23d` and `a//b`, a map's entries and a `Prefix` map's
    fields in their keys' order, the map's entry, and a `form`-exploded map's, giving way to a field
    another binding writes, a query map under the empty `Prefix` as a parameter per entry named by
    its key alone, a string under `ContentType` `application/json` with its quotes, a `text/plain`
    body as its UTF-8 octets with no byte-order mark, and an `enum class` entry as its wire form,
    never its `toString()`. A header parameter named `Host`, `Content-Length`, `Transfer-Encoding`,
    `Trailer`, `Expect`, `Upgrade`, `Keep-Alive`, `Connection`, `User-Agent` or `Accept-Encoding`
    arrives as its caller gave it, or its operation draws `emitters/<target>/unsupported-header` and
    its method takes none, and none is dropped with nothing said; an upload stating its length
    arrives with that `Content-Length`, and one whose source holds more, pausing at that length or
    not, or fewer, or any where 0 is stated, fails. A file part arrives with the file name and the
    media type its caller gave it, and with the member's name and the type its encoding lists where
    it gave none, a name holding a `"`, a `\` or a line break failing the call, and a part that is
    no file carries its declared type and no file name. An optional query input holding null or an
    empty list is sent as an absent one, a null member of a list is left out, and a path parameter
    or a `host` label holding null or an empty string, a path parameter holding `..`, or `/` alone
    under `AllowReserved`, an `event_t` of `1.5` in `{event_t}.{event_n}`, a required query list
    holding no member, a header holding a CR LF, a `\u0001`, an `é` or a trailing space, a header
    list holding an empty string, a header `Prefix` map holding keys `A` and `a`, a header parameter
    named `X Foo`, a cookie parameter named `a[b]`, a `form`-exploded cookie object's member and a
    cookie map's key named `a[b]`, a header `Prefix` map's key `a b`, a `cookie`-style cookie
    holding `a; b=c`, `a"b`, `a\b`, `a b` or `é`, or a list holding `a,b`, a multipart part named
    `a"b`, `a\b` or `a\u0001b`, or by a catch-all's key `a"b`, a `text/plain` request whose media
    type names `charset=iso-8859-1`, a NaN, a year past 9999, an offset with seconds and a `decimal`
    `1E+999999999` each fail before anything is sent, as a NaN, a year past 9999 and an offset with
    seconds in a body do. The mock server reads each such request back to the values sent, a header
    `Prefix` map's keys in lower case, as an SDK reads an inbound request's parameters, and either
    reads a query's `a+b` as `a b`, a scalar's `page=1&page=2` as a text that does not parse, a
    `page=` as no `page` where `AllowEmptyValue` is set, and an `any` path parameter's `abc` as the
    JSON string `"abc"`. A response header of each primitive reads `+00:00`, a fraction of each
    length, one finer than its type's precision cut to it, an upper-case `uuid`, a list sent on two
    lines and one holding an empty element without it, a `Set-Cookie` list of two lines whose values
    hold commas as two elements, a header whose `Prefix` is set holding a field another header reads
    too, keyed in lower case, a `string` header sent as `no-cache, no-store` keeps its space, a
    `text/plain` body reads `42` after a byte-order mark and does not decode under
    `charset=iso-8859-1`, and a leap second leaves its field unset with `RawHeader` holding the text
    (T-26) ([the type table](../contract/type-table.md#what-a-built-in-row-writes)).
48. **T-48 · A value no style arranges** — on every target, under T-12's interception, a query
    parameter whose list holds objects, one whose list holds lists, one whose list holds a union of
    objects, a `form` object holding an object, exploded and not, a `deepObject` parameter with a
    list member, a `spaceDelimited` parameter of one string, a `pipeDelimited` list that explodes, a
    cookie of a list of objects, and a form field and a multipart part of an object that declare no
    encoding are each a list of pairs of strings in the SDK; a header list of objects, a path
    parameter of a list of objects, a `host` label of an object and a `text/plain` request body of
    an object are each a string; and each is reported as `emitters/plan/unarranged-value` and marked
    in `ParamBind.AsText`, `ResponsePlan.Text` or `plan.Operation.RequestText`, where no other
    position is. The pairs `deep[a][b]` and `x` of an input `deep`, `ids[]` and `1` and `ids[]` and
    `2` of `ids`, `a` and `1` and `b[c]` and `2` of an exploded object declaring members `a` and
    `b`, and `search` and `[{"field":"value","op":"in","value":["evil.com","bad.org"]}]` of `search`
    are sent as parameters in that order, each name percent-encoded as a parameter's name is and
    each value as a string's text is, whatever the binding's `Style` and `Explode`, and as fields of
    a form body and parts of a multipart one, a part's name as it is, `name="deep[a][b]"`, none with
    a `Content-Type` of its own; a cookie input sends a pair named `filters.0.key` as it is and
    fails before anything is sent for one named `filters[0][key]`; the string is sent as its
    header's value, in its segment, in its label and as the body's UTF-8 octets. A pair with an
    empty name, `filter` for `filters`, one naming another parameter of the operation, `name.exact`
    for `name` where the query declares both, `k` for `y` where exploded objects `x` and `y` each
    declare `k`, `filter.x.y` for `filter` where the query declares inputs `filter` and `filter.x`,
    `deep[a]` for an input exploding an object whose member is `deep` beside a `deepObject`
    parameter `deep`, and a required input holding no pair each fail before anything is sent, while
    an input exploding a map of lists sends `k1[x]` and `zz`, and `filter` sends `filter.xy` beside
    `filter.x`. Exploded objects `a` declaring `k` and `b` declaring a required `a` draw no
    diagnostic and send `k=1&a=2`; an arranged exploded object declaring a member `a` beside an
    input named `a`, two exploded objects each declaring `k`, two exploded maps `m1` and `m2`, and a
    `deepObject` map `d` beside an input `d[x]` each draw one `emitters/plan/name-owned-twice` at
    the query naming the binding the name goes to, `a`, the object of the smaller wire name, `m1`
    and `d[x]`, and the other's member or entry under it is left out, no call failing. A multipart
    part of a string that declares no encoding is its text with no `Content-Type` of its own, one of
    a list of strings a part for each element, and one of a list of strings declaring `text/plain`,
    or of objects declaring `application/json`, a list too, a part of that type for each element; a
    `deepObject` object of leaves whose `Explode` is false or unset is arranged, sent as
    `color%5BR%5D=100&color%5BG%5D=200`. The mock server and an inbound request's reader give back
    each input's pairs, in order, `search` and `searchBranches` sharing one query each their own,
    and the string sent, for the values `a&b=c`, `a+b c`, `100%`, `é` and an empty string too, a
    pair named for a declared parameter left to that parameter and one no input owns to none; they
    give `a` to the input named `a` and never to the exploded object declaring a member `a`,
    `deep[a]` to the `deepObject` `deep`, and, beside an arranged exploded map `m`, `filter[a]` to
    `filter` alone and an undeclared `zz` to `m` alone. A model whose `metadata` is an object, sent
    by one operation as multipart with no encoding and by another as `application/json`, gives the
    first's request type the content's fields, `metadata` as pairs, and the second the model's
    declaration as its body, `metadata` typed, and adding either operation changes no declaration of
    the other; a multipart model of leaves gives its request type its fields too, so a caller in
    another unit setting `file` and `title` builds before and after the model gains an optional
    `metadata` object, and an optional multipart body of a model requiring `file` sends no body
    where no field is set and fails before anything is sent where `title` alone is; an inbound
    operation declaring the model as multipart and as `application/json` reads a multipart request
    into the content's fields, `metadata` as pairs, and a JSON one into the model's own field, each
    leaving the other's unset; a form body's catch-all of objects is one list of pairs, marked in
    `CatchAll`; a multipart response holding such a part is `raw`, its `Text.Content` set; and a
    `string
    | list of string` part under `RepeatsPerArrayItem` holding the string is one part, and a form field of it
    under `style: form, explode: false` holding `a` and `b` one field `u=a,b`. A `text/plain`
    response declaring an object, and a response header of a list of objects, each return their text
    as a string, the mock answers the first with no body and a warning
    `emitters/mock/example-missing`, and an inbound operation declaring a `text/plain` request
    content of an object beside an `application/json` one reports the content and reads a request
    sent as `text/plain` as the string it held. The same parameter declaring `content` as
    `application/json` is typed as its list and sends that JSON text, a `string | list of string`
    parameter keeps both arrangements, an `any` parameter holding a list fails before anything is
    sent, a `text/plain` content of an object beside an `application/json` one the ranking chooses
    draws no diagnostic, and a declared example of such a parameter is refused as
    `emitters/plan/example-refused`, none being synthesized in its place ([values as
    text](../refine/text.md#a-value-no-style-arranges), [request
    shaping](../refine/requests.md#the-body)). An owner chosen by the shortest extension or by a
    member's name before an input's own, an arranged exploded object owning its own name, a name two
    bindings own drawing no warning, a member's value under one failing a call or a required member
    left out so failing its call or its reader, a reader taking a name its binding does not own, a
    member typed as pairs in a model's declaration, and a form body held whole until a member no
    style arranges appears each fail it.
49. **T-49 · A date in a header** — on every target, a response header declared `datetime_offset`
    with no encoding reads `2023-10-21T07:28:00Z`, `Sun, 06 Nov 1994 08:49:37 GMT`, `Sunday,
    06-Nov-94 08:49:37 GMT`, `Sun Nov  6 08:49:37 1994` and `Wed Nov 16 08:49:37 1994` each as its
    instant at a zero offset, reads `Wed, 21 Oct 2023 07:28:00 GMT`, whose day name is not its
    date's, and leaves its field unset with `RawHeader` holding the text for `Wed, 21 Oct 2023
    07:28:60 GMT`, `Wed, 31 Feb 2023 07:28:00 GMT`, `sun, 06 nov 1994 08:49:37 gmt`, a date ending
    `UTC` and a day name alone (T-26). The row's reader, given 2026-11-12T00:00:00Z as its clock,
    reads `Thursday, 12-Nov-76 00:00:00 GMT` as 2076 and the same date one second later as 1976;
    given 2028-02-29T12:00:00Z, `Wednesday, 01-Mar-78 00:00:00 GMT` as 1978 and `Monday, 28-Feb-78
    18:00:00 GMT` as 2078; given 2099-06-01T00:00:00Z, `Thursday, 01-Jan-05 00:00:00 GMT` as
    2105; and given 2060-01-01T00:00:00Z, `Tuesday, 29-Feb-00 00:00:00 GMT` as no date, its year
    2100 holding no 29 February. A header list of such dates sent as `Sun, 06 Nov 1994 08:49:37 GMT,
    Sunday, 06-Nov-94 08:49:37 GMT, Sun Nov  6 08:49:37 1994, 1994-11-06T08:49:37Z`, on one line and
    on four, reads as four elements, and one holding an empty element reads without it. An object
    header of a `datetime_offset` member `when` and `string` members `day` and `Sun`, `when` holding
    `Sun, 06 Nov 1994 08:49:37 GMT` and `day` and `Sun` each `Sun`, reads each member as sent,
    exploded and not. The mock server reads a request header the same way, a `datetime_offset`
    header an SDK or the mock writes is RFC 3339 text, the declared example `Wed, 21 Oct 2023
    07:28:00 GMT` of such a header is `emitters/plan/example-refused`, and a `date`, a `time` and a
    `datetime` header read no HTTP-date ([values as text](../refine/text.md#reading-a-text)).
50. **T-50 · A path pattern** — on every target, under T-12's interception, a path parameter whose
    binding's `PathPattern` is `**` sends `shelves/s1/books/b2` with its slashes, `a:b%41?c` as
    `a%3Ab%2541%3Fc`, `a b/é` as `a%20b/%C3%A9` and `a//b` as written, and one whose pattern is
    `shelves/*/books/*` sends `shelves/s1/books/b2` and `x/s1/y/b2` with their slashes,
    `shelves/a:b%41?c/books/é` as `shelves/a%3Ab%2541%3Fc/books/%C3%A9` and `shelves//books/b2` as
    written, and fails before anything is sent for `shelves/s1`, `shelves/s1/books/b2/x` and `a//b`,
    none of four segments, each with `AllowReserved` set or unset, and each failing before anything
    is sent for `a/../b`, `shelves/../books/b2` and `///`, which have the count, a null and an empty
    string; one whose pattern is `*` sends `a/b` as `a%2Fb` with `AllowReserved` unset and as `a/b`
    with it set, as a binding with no pattern does. One whose pattern is `**` in the template
    `/prefix/{label}/suffix` sends `foo/suffix/bar` as written, and the mock reads
    `/prefix/foo/suffix/bar/suffix` back to it; the mock reads `/v1/shelves/s1/books/authors/a/x`,
    sent in `/v1/{parent=shelves/*}/books/{name=authors/*/x}`, back to `shelves/s1` and
    `authors/a/x`, and `shelves/books` and `authors/books/x`, sent there with `AllowReserved` set on
    both, back to themselves; and `p` and `q/x/r` under `AllowReserved` in `/{a}/x/{b}` fail before
    anything is sent. The mock server reads each text back as sent, and reads a path another client
    sent as `a%2Fb/c` or as `a%2fb/c` as that text, its triple kept. Each such binding draws an info
    `emitters/<target>/unchecked-constraint`, and none drops its escaping with the check ([values as
    text](../refine/text.md#escaping)). A target sending a value of another count of segments under
    a pattern holding no `**`, or reading such a pattern as a longest run under `AllowReserved`,
    fails it.
51. **T-51 · A row keyed by an encoding** — each target's built-in table has, at every options
    version, a row for every key the type table lists for an encoding. On every target, `bytes` `fb
    ff` under `base64url` is written `-_8=` in a body and in a header and `-_8%3D` in a path, and
    reads back from `-_8=` and from `-_8`, while `+/8=`, `-_9=`, whose pad bits are not zero, and
    `-_8=` broken by a line feed after its second character do not parse; a `datetime_offset` under
    `http-date` at `2020-02-29T23:59:59.999+02:00` is written `Sat, 29 Feb 2020 21:59:59 GMT` in a
    header and as a body's string, reads back at a zero offset, reads `Sunday, 06-Nov-94 08:49:37
    GMT` and `Sun Nov  6 08:49:37 1994` as `1994-11-06T08:49:37Z`, and at
    `9999-12-31T23:59:59-01:00` fails before anything is sent; `base64`, `rfc3339` and `iso8601`
    write what their primitives' rows do; and a property whose own `Encoding` is `base64url`, typed
    by a scalar declaring `base64`, writes `fb ff` as `-_8=`. A `string` under `base64` whose
    `WireType` is `string` writes `hi` as `aGk=` and reads it back, and refuses `/w==`, whose octet
    is no UTF-8, where one with no `WireType` sends `aGk=` as given. A `bytes` scalar under an
    encoding no row names whose `WireType` is `string`, and a `datetime_offset` under one with no
    `WireType`, are each a string in the SDK that is sent as given, with a warning
    `emitters/<target>/unmapped-encoding`; a `datetime_offset` under `unixTimestamp` whose
    `WireType` is `int64`, `integer`, `number` or `string` is that type; and a `string` under
    `email` stays a string with an info ([the type
    table](../contract/type-table.md#a-row-keyed-by-an-encoding)).
52. **T-52 · The path fold** — the fold joins each pair of a table holding what APFS makes one path,
    `Setup` and `SetUp`, `ſetup` and `setup`, a Kelvin sign and `K`, `σς` and `σσ`, `Straße` and
    `Strasse`, an `é` composed and decomposed, `q` with U+0323 then U+0307 and with the two
    reversed, a Cherokee letter in each case, and `b` with a dot below after 29, 30, 31 and 100
    acute accents and before them; and on a case-insensitive APFS volume, the sweeps the rule names,
    every spelling of each assigned character but a private-use one behind an `a`, names of one to
    four characters and names of 28 to 31 marks in a row each beside its swaps of two neighbouring
    marks, each written to one empty directory, leave no two names of one file in two folds, where
    the same sweeps under a fold decomposing each character alone, under `cases.Fold` with no
    upper-casing before it, under a fold of ASCII letters alone and under `norm.NFD` alone each do.
    The other direction is held too: the names of two files that the fold joins in those sweeps
    equal a golden list, `aı` and `ai` among them, and the fold keeps apart each pair of a second
    table, `ℌx` and `hx`, `café` and `cafe`, `नाम` and `नम`, `x` U+200D `y` and `xy`, and two marks
    of one class swapped at the 31st mark in a row, so a fold joining more, by a compatibility
    decomposition, by dropping marks, by dropping a format character or by ordering marks of one
    class, fails as one joining less does; and the fold of every character the tables hold equals a
    golden, which a Go release moving them may extend and must not otherwise change ([the path
    fold](../emit/rules.md)). The gate's runners have no APFS volume, so the sweeps run on macOS
    whenever a golden here is rewritten, recording which of their names APFS made one file and which
    code points behind an `a` it refused, and on every host the fold of those names is held to that
    record and to the golden list, and `pathfold.ValidateSegment` to refusing those code points and no
    other.
53. **T-53 · Names past the length cap** — a fixture naming a type, a union and its variant, a
    group, an operation and a property at the cap, a byte past it and far past it, in ASCII and in
    characters of two, three and four bytes, the operation in the client of the group at the cap
    once as each shape a method lowers to, a plain one with and without its `WithResponse` method, a
    pager's and a streamed one, and a type, a union's variant and an operation at the cap that meet
    a reserved name or each other (`…Kt`, two variants folding alike, two operations folding alike
    that end in a digit), generates code that compiles on every target: each identifier of a role
    written into a path within the cap but for its escape and its suffix, a shortened one keeping
    its leading words and its hash word, the hash cased and set off as a word is, a name written as
    a path segment, a Go package's, a Go file's and a Kotlin unit's, keeping its first 102 bytes and
    the hash's eight digits, each once any character is written by its name, so 30 Cyrillic letters,
    150 bytes so written, are 110, and each drawing one `emitters/<target>/name-shortened`, two that
    share their first 110 bytes apart, among them two names with no words (twelve and thirteen `_`),
    two types named from hints and one long type's create and patch declarations, the property's
    name whole, and no segment of a path the build writes past 255 bytes, every class file kotlinc
    writes among them, each counted as if every name at the cap it holds had taken the 8 bytes the
    naming steps may add, so a variant's serializer is at most 255 bytes and a class written for a
    method's body adds at most 12 after the method's name, none of them named for an inline function
    ([naming](../refine/naming.md#a-name-too-long-for-a-path-is-shortened)).
54. **T-54 · Names past ASCII** — a fixture naming a type, a property, a parameter, an operation, an
    enum member and a group with a decomposed `café`, with `नाम`, with a letter Kotlin 2.4.0's lexer
    does not know, U+0870 and past the BMP U+10570, with a digit it does not know, `a𐵀`, with a mark
    past the BMP, U+11046 after a letter, with `ɤx`, whose capital it does not know, with a name
    whose first word and one whose second begins with U+0301, and with names whose first letter Go
    does not export once cased, `名前`, `ʰx`, `ßx`, `ᾳx` and past the BMP `𐀀x`, and a type `UserKt`
    spelled with a Kelvin sign beside `User` and its alias, which folds as a name ending in `Kt` and
    on Kotlin is `UserKt_` with the sign kept, generates code that compiles on every target: on Go
    each character a role cannot hold written by its name once the identifier is cased, its `u` in
    lower case and its hex four digits at least (`Cafeu0301`, `Field_u0301x`, `u11046`), a group
    beginning with U+0301 and `x` led before writing by name (`pkgu0301x`), and every import path in
    ASCII; on Kotlin each such identifier in backticks with the spec's characters (a
    type `Ɤx`, a property of `field_`, U+0301 and `x`), a collision's suffix inside them, built for
    the JVM, JS, Wasm and a framework, under the serialization plugin, every KDoc link to one
    resolving, and every module published to a Maven repository; and the casing of every code
    point, read from the case tables of the Unicode version the options version names, a letter
    upper-cased by them and every other character, U+0345 among them, left as it is, equal to a
    golden held to that version, so a Go release moving its Unicode tables renames nothing, the
    tables equal to the building release's own for every code point where it holds that version and
    no newer than the Unicode of the release `go.mod` requires. A
    caller in another unit, a Go package or a Kotlin
    module, and a Java caller, sets and reads each property and calls each operation by its rendered
    name; a name holding U+2E2F links into a Multiplatform framework whose header clang compiles,
    and a Swift file importing the framework reaches each class, property and entry by the Swift
    name the target chose, past ASCII its Objective-C name, as `ProbeA日本` for a class `A日本` in a
    framework `Probe` and `ProbeA日本Builder` for the builder it nests, or an explicit name in ASCII
    where it takes one, as enum entries `A_日本` and `A日本` are `a_u65e5u672c` and `a日本` in both
    declaration orders, and each method whose name or a parameter's is past ASCII, an ASCII
    `fetch(id:名前:)` and a `listBy(id:名前:)` among them, by the name read from the built module, its
    selector the target's
    ([characters](../refine/naming.md#a-character-a-target-cannot-write-is-written-by-its-name),
    [leading
    words](../refine/naming.md#an-identifier-its-role-cannot-begin-with-takes-a-leading-word),
    [Swift](../targets/kotlin/swift.md)).
55. **T-55 · References resolve** — a fixture holding, in the root and in a group's unit, a union
    whose variants are named after the types they wrap, one in another unit among them, after a
    class Kotlin imports by default (`List`) and after the union itself; an open union beside a
    model named `Unknown`; models named `Builder` and `Companion` that another model's properties
    hold; a model whose properties are named after the first segment of each package its file names,
    the root's and `kotlin`'s among them; on Go a spec type beside a runtime type of its name; two
    units declaring one name and a file naming both; an operation named after each function its
    client's code calls and after each member of a lambda's receiver it writes (`emit`), a parameter
    named `it`, an enum entry, a property and a model named after what each file names (`size`,
    `serializer`), and on Kotlin a declaration its file imports under an alias named in a KDoc link,
    generates code that compiles on every target. A consumer in another module and package, and on
    Multiplatform a Swift caller, builds each wrapper from the type it wraps and each model from the
    types its properties name, each variant decodes as its wrapped type, and the client's calls
    against the [behavior server](behavior-server.md) do what the same fixture's do with each such
    name changed to one nothing else takes. No Kotlin file writes a reference qualified by its
    package, the rendered docs show each declaration's own name where its file imports it under an
    alias and open its page, and adding a variant, a model and a property renames no declaration the
    manifest records. On Go, a model whose fields and methods are named after each package its file
    imports compiles, and a file that writes `error` and imports, through a type-table row, a
    package named `error`, which no unit can be, imports it as `error2`
    ([Kotlin](../targets/kotlin/naming.md#imports), [Go](../targets/go/naming.md#imports)).
56. **T-56 · The tag a variant's value carries** — on every target, a discriminated union whose
    variants leave the tag a plain string encodes a variant built with that member unset, or set to
    another variant's tag, with the one tag routing to it, and decodes the result as that variant; a
    variant two tags route to writes the one its value holds, writes a value holding no tag as it is
    where its shape does not require the member, and refuses with a coded error one holding another
    tag, or none where the shape requires it; a payload holding no tag decodes as `Default`'s
    variant where the union has one, else as the variant that alone takes it among those whose shape
    does not require one, and where several do as the first that owns no tag, a base's own shape
    among them, or else as none; a tag no route names decodes as no base's own shape a decode-only
    route names; a variant pinning its tag as a number is routed by that number's value, a payload
    spelling it `10016.0` or `1.0016e4` decoding at a closed union as `10016` does and one carrying
    it as the string `"10016"` failing in that variant; of two routes spelling one number, `1` and
    `1.0`, a payload's `1.0` takes the second and its `1e0` the first, of `1.00` and `1e0` a
    payload's `10e-1` takes `1.00`, and of `-0` and `0` its `0.0` takes `-0`; a variant that is a
    union carries the outer union's tag in the object its value is, added where that object has no
    such member; and a variant that owns no tag, one whose member pins another value than the name
    routing to it among them, decodes by recognition, before `Default`, in a union declaring a
    `Default` too, where a value no such variant admits decodes as `Default`, and refuses to encode
    a value carrying another variant's tag, as `Default`'s variant refuses one another variant
    owning no tag admits; a payload carrying a tag `DecodeOnlyRoutes` alone holds decodes as the
    variant it routes to, after `Mapping` and before recognition, and no encoder writes that tag,
    nor, through a base whose `Mapping` keys a subtype under another tag, the subtype's
    `DiscriminatorValue`; and a payload under the tag a base, or a union, routes to a base that
    reads the same member and does not route it decodes as that base's own shape and goes back out
    as it came, one of that base's subtypes held there refusing to encode, while under a tag routed
    to a base that reads another member it decodes as the subtype that member's tag names; and a
    `null` for a union tagged in its own object, one of whose variants admits null, is read at the
    reference and sent back. Every example the plan synthesizes for a variant, and every member
    `plan.ProjectExample` fills, carries one of that variant's own tags and decodes as the variant
    it was made from, one whose member's set lists another variant's tag first among them, and a
    declared example that the variant its tag routes to does not admit is
    `emitters/plan/example-refused`
    ([unions](../refine/unions.md#the-tag-a-variants-value-carries)).
57. **T-57 · What a mock accepts** — the mock accepts every example the plan holds for a request,
    shown in the shape its operation sends, and refuses a body narrowing a discriminated union that
    lacks a member the entry its tag routes to requires, breaks a constraint of a declaration that
    entry takes or of one it overrides, a member redeclared with no bound over a declaration
    bounding its length refusing a value past the bound in a model narrowing no union too, or
    carries a tag routing to no entry, the model's own members admitting all of them. It refuses, in
    a request, an enum value and a variant the document does not list whatever
    `plan.Type.AllowsUnknown` says, and a member a closed model does not declare whatever
    `plan.Policy.OpenModels` says, and accepts one where the IR declares the type open; and it tries
    each entry of a body narrowing an untagged union at most once ([what a mock
    accepts](../docs-and-mock.md#what-a-mock-accepts)).
58. **T-58 · A declaration no operation moves** — adding to a fixture an operation that returns an
    enum, a union, a polymorphic base and a model narrowing a union until then only sent, and
    removing the one operation returning others, changes no declaration on any target: each has
    `AllowsUnknown` set before and after, marked `Inferred`. On Multiplatform an open enum, a flags
    enum, the runtime's `Bytes` and its `Decimal` each reach the Swift export as a class a Swift
    caller names, constructs and compares with `==`, an enum's with a constant for each member, with
    which that caller builds a request and reads a value the SDK kept, a sensitive enum printing
    `[REDACTED]` there; a Swift call passing a string or a number where one is asked does not
    compile; and on both Kotlin targets each encodes as its wire form, never as an object holding
    it, as the key of an SDK model's map too, and decodes back equal ([plan
    policy](../plan/policy.md#type-direction), [Swift](../targets/kotlin/swift.md#no-value-class)).
59. **T-59 · What a patch relaxes** — on every target, in the docs and in a mock, a `PATCH` body
    sent as `application/json` requires each member its schema requires, a request without one not
    compiling, or on Go sending the member's zero value, and a mock refusing one arriving without
    it; the same type sent as `application/merge-patch+json`, spelled in any letter case and with a
    parameter, is a patch shape whose members are optional and whose `Inferred` marks `Patch`, the
    members of a model it holds relaxed and a list's elements not; a binding whose
    `PatchImplicitOptionality` points at `true` relaxes an `application/json` body unmarked, and one
    pointing at `false` relaxes no merge patch; an operation offering both contents sends the merge
    patch, a request built without the members the `application/json` schema requires going out
    under that media type and accepted by the mock, with `RequestContent` marked `Inferred`, and
    sends `application/json`, requiring them, where the ranking names that media type by itself, the
    policy is off, or the binding's `PatchImplicitOptionality` points at `true` or at `false`,
    either of which chooses nothing; turning `plan.Policy.MergePatch` off removes the patch shape
    and its mark; in a merge patch a member whose reference admits null sends `null`, nothing and a
    value as three requests, a map and a catch-all whose value admits null send `{"k": null}` for an
    entry and read it back, a null marked `Inferred` as one declared, and a member or a value
    admitting none has no form that sends `null`, on Go and on both Kotlin targets; and a `POST`
    sent as a merge patch relaxes nothing ([plan.Type](../plan/types.md#what-a-patch-relaxes), [one
    choice](../plan/responses.md#one-choice)).
60. **T-60 · The declaration a shape takes** — a model with a `readOnly` and a `writeOnly` member,
    read by one operation and written by a `POST`, a `PUT`, a `PATCH` and a merge patch, is declared
    as `User`, `UserCreate`, `UserCreateUpdate`, `UserUpdate` and `UserUpdatePatch` on every target,
    in the docs' tables and in the manifest's keys, and a union and a model holding it are declared
    under the same words; a model no member of which carries a visibility is declared once, under
    its own name, with an alias of that declaration for each shape that writes it, which each
    signature names, and giving one member a `readOnly` marker turns those aliases into declarations
    under the names and keys they had, a caller's program in another module that builds each request
    by its shape's name compiling before and after on Go and on Kotlin, a union and a polymorphic
    base among what it builds, whose variant or subtype it names in Go by the shape's wrapper,
    factory and interface and in Kotlin by the factory an alias reaches, the Swift export showing no
    alias; a tuple holding the model is declared under the shape's words, and an enum, a literal and
    an external type a shape reaches are declared once where the target declares one, under their
    own names, and a scalar, a free-form object and a decorator not at all; a Kotlin unit holding
    types `UserKt` and `UserCreateKt` beside `User` and its alias declares them `UserKt_` and
    `UserCreateKt_` and builds on the JVM and as a framework whose header names no class for the
    alias's file, and two units each holding a literal `Kind` give each constant, in both orders of
    the units' packages, the Swift name the target chose, `Kind.shared.VALUE` and the other's under
    its object's suffix, no file holding the spec's declarations declaring a function or a property
    at its top level; a model only a `PUT` writes, with a `readOnly` member, is `UserCreateUpdate`
    with no `User` beside it, and adding a `POST`, then an operation returning it, renames no
    declaration and regenerates the earlier ones byte for byte; a custom lifecycle
    `<class>:<member>` gives its class's words and then its member's; a filter an operation names
    for its view is named as a method's is; a component the source calls `UserCreate` keeps that
    name in either declaration order and the shape takes a suffix, while one added after a
    generation shipped the shape's `UserCreate` takes the suffix itself; two custom lifecycles whose
    words join alike, `Foo:BarBaz` and `FooBar:Baz`, give two declarations told apart by a suffix;
    two lifecycles whose keys would join alike, one holding a `,`, key apart; and the `create` shape
    of a property `x`'s type keys apart from the type of a property `x#create` beside it
    ([plan.Type](../plan/types.md#the-declaration-a-shape-takes)).
61. **T-61 · Integers by value** — on every target, a member of each integer kind, bare, optional,
    nullable, in a list, as a map's value, in an enum over the kind and in a union's variant,
    decoded by the client and by a caller's own decoder call, handed the client's options where the
    target reads through options, reads `1`, `1.0`, `1e0`, `10e-1` and `1E+2` as their values and
    `-0` and `-0.0` as zero, an unsigned kind among them; as a map's key and as a catch-all's beside
    a declared member alike, reads the names `"1"`, `"1.0"` and `"1e0"` as 1, writes `"1"`, refuses
    the name `"1.5"` and refuses an object holding two of them, through the client and a caller's
    own decoder call, a boolean, an enum over a number, one over a string and a date each written
    and read as a key by their text; refuses `1.5`, `15e-1`, `1e-400`, the string `"1"` where a
    value is expected, the first value past each kind's range in plain digits and in exponent form,
    and a negative number into an unsigned kind; reads each kind's least and greatest value and
    9007199254740993, in plain digits and in exponent form, to that exact value, which no reader
    passing through a float does, and `0e99999999999999999999` as zero; refuses `1e1000000000` and
    reads a literal a megabyte long that names 1, each within a time bound a literal's expansion
    would pass; writes plain digits; reads a parameter's and a header's text by the same table, in
    an SDK and in a mock; and leaves a caller's own decoder for an integer type its precedence at
    any depth, but in Go below a union whose variants recognition tells apart ([type
    table](../contract/type-table.md#an-integer-row-reads-a-number-by-its-value)).
62. **T-62 · Bytes compare by content** — on both Kotlin targets and from a Swift caller, two values
    decoded from the same `bytes` text are equal and hash alike as themselves, as a model's member,
    as a list's element, as a map's value and key and as a union's variant, and a model holding each
    equals its twin and finds it in a set; changing the array a value was built from, or the one it
    hands out, changes neither the value nor its hash; and a `bytes` member still writes and reads
    its row's base64 ([Kotlin](../targets/kotlin/types.md#bytes)).
63. **T-63 · Nesting** — on every target, through the client, a response body, an error's body and a
    stream's frame nested one level past `Nesting.MaxDepth`, at its default and at a value a
    configuration sets for one operation, through a recursive model's member, its list and its map,
    through an `any` position, through a union read as the target's JSON value, a union whose
    variant is a union, an inclusive union and a model with a catch-all, and through a model of 199
    members and one of 200, each reach the caller as a body that does not decode, the status and the
    bytes kept, on a thread with the smallest stack its target names, 256 KB on the JVM and 512 KB
    on Kotlin/Native, and never as a crash or a stack overflow, and in a JVM just started, whose
    first body is nested to the limit over a number, a boolean and a model, each in a process of its
    own, the next body holding one decodes; a body at the limit decodes through each, and the value
    then encodes, prints, hashes and compares on that thread, or on one of 512 KB on the JVM for
    what prints, hashes and compares a model of 199 or 200 members or a union whose variant is a
    union, a list or a map of itself, and validates there where the target checks a constraint,
    Kotlin/Native working on the calling thread where the depth times its type's cost and 32 KB fit
    in what that thread has left, and on a thread it starts otherwise, from a 64 KB thread, from a
    caller that leaves 60 KB of its own stack at every depth from 1 to the limit, where a runtime
    reading the thread's size in place of what is left ends the process at 14 levels in a debug
    build, and from the main thread, where a hash of a value two levels deep of a 200-member type
    starts none, a decode failing on a started thread reaching the caller as that failure; on JS and
    on Wasm under node, where nothing is read and no thread started, a body at the limit decodes
    through each and its value encodes, prints, hashes and compares, and a JS decode that overflows
    below a caller deep in its own stack reaches it as a body that does not decode, the next call
    decoding; a body holding one value more than `Nesting.MaxValues` is refused the same way and one
    holding that many decodes, a member's name counting none; an opening bracket inside a string
    counts for nothing, a string ending in an escaped backslash among them, the value after it
    nested past the limit still refused; a value a caller builds past the limit is refused by the
    client's encoder, nothing sent, and prints, hashes and compares without recursing into it, and
    validates so where the target checks a constraint, on Kotlin/Native on a 64 KB stack; a value a
    caller builds that holds one child twice at each of 60 levels is refused by the encoder once it
    has written `Nesting.MaxValues` values, an `any` member's JSON value built so among them, prints
    in Go to the limits and then `...`, through a model and through an inclusive and a closed union
    alike, and in Kotlin prints its class, depth and count alone, hashes as its depth, equals only
    itself and fails `validate()`, each within a time bound no walk of 2^60 values meets, which a
    hash or a check reading the depth alone fails; a value past either limit fails Kotlin's
    `validate()` with a failure whose `nesting` is true, read from a Swift caller too, one held in
    an inclusive union's set field beside a field that passes among them, in either order of the
    fields, a constraint's failure answering `false`; a value failing 1,001 checks reports 1,000 and
    that there were more, and one failing 1,000 beside an inclusive union whose passing field drops
    the others' failures says nothing more; in Go a value holding itself through a slice, a map, a
    tuple's rest, an inclusive union and a closed one is refused by the encoder, under a caller's
    plain `json.Marshal` too, and printed to the limit and no further under every `fmt` verb that
    asks its type a method, its type in another package than the one holding it, one holding itself
    through a pointer alone being refused alike and printed as an address, a value two variants of
    an inclusive union each hold a list of encodes at 31 levels in time in proportion to its size,
    and no generated field carries a `validate` tag, which a reflection validator would follow past
    it; a Kotlin model built from a list its caller then changes keeps its members and its hash, and
    one holding members the API names `jsonDepth` and `jsonValues` writes and reads them as any,
    where neither is written for one that has none under a caller's `Json { encodeDefaults = true }`
    nor read from a body holding both; and a `Nesting.MaxDepth` a target cannot hold to, one above
    64 on Multiplatform, is reported and none is read to another depth
    ([models](../refine/models.md#how-deep-a-value-nests)).
64. **T-64 · The runtime's surface** — on every target, a caller's program built outside the SDK, as
    another Go module, another npm package, another Gradle build and a Swift file against the
    framework, compiles while it uses the client, a sub-client's method, the failure value, a stream
    and an event, and fails to compile for each declaration generated code alone calls that it
    names: a helper, an operation's settings type and, but in TypeScript, what a sub-client is built
    from. In Go the failure is the import of a package under `internal/`; no struct of
    `internal/state` has an exported field, no package outside `internal/` exports a function that
    builds a sub-client, and each call made through a sub-client or a stream written as its zero
    value returns an error, a pager's at its first page. Read from the packages' types, the method
    set of each exported type holds no method a package under `internal/` declares, which a state
    struct embedding a type breaks; no two exported types declared over a struct of `internal/state`
    convert to each other, which two sub-clients declared over one struct break; no exported
    signature names an internal type; each field of such a struct but its blank marker is a
    function; and no package outside `internal/` exports an operation's row of the settings. In
    Kotlin the failure is the missing opt-in, in a caller's file and in a generated file with its
    opt-in removed; Java cannot resolve a marked function; and the framework's header holds no
    marked declaration. No class file of that caller's program, which calls each inline function a
    caller can name and holds a model, a union, an open enum, a closed one, `Bytes`, an `Optional`
    and, its type left to the compiler, a model's list of timestamps and its map of `any` in a
    `@Serializable` class of its own, names a declaration the unfiltered dump lists and the filtered
    one does not, as it would with an `inline` function declared in a file that opts in or an alias
    of a marked declaration, and no caller-facing class has a marked supertype; each declaration
    that program names, a failure's `body` and `headers` and each codec among them, is in the
    filtered dump, which a function `inline` with a `reified` parameter and a codec that is
    `internal` alone are not; and that class, compiled against one generation, writes the same JSON
    against a next one whose enum lists its members in another order. The surface each target's
    extractor reads, `apidiff`'s over the packages outside `internal/` and the ABI dumps written
    with the marker excluded, holds none of them, is unchanged when a helper's signature, a settings
    type or a state struct changes, and changes when a field or a method of a caller-facing type
    does. A Gradle build asking for two modules of one Kotlin SDK at different versions resolves
    every module to the newer and runs, as does a Maven build importing the SDK's platform and
    naming no version, and of two SDKs in one program, each split on Kotlin, whose distribution
    Gradle builds, each failure matches its own SDK's failure value and not the other's ([the
    runtime's unit](../refine/output-units.md#the-runtimes-unit),
    [Go](../targets/go/overview.md#what-a-caller-reaches-of-the-runtime),
    [Kotlin](../targets/kotlin/overview.md#what-a-caller-reaches-of-the-runtime)).
65. **T-65 · Credentials** — on every target, against the behavior server (T-14), a client whose
    credential is a value the test can search for, configured in turn for an `api_key` in a header,
    in the query and in a cookie, for `http_basic` and `http_bearer`, and through an `Authenticator`
    writing a header, a query parameter and a cookie no document names, over a base URL holding a
    user, a password, a path segment and a query of that value, and over a server whose host holds a
    variable taking it. Across a call that returns, one a status fails with a `Set-Cookie` of the
    value, one redirected to a `Location` holding it in its path and its query, one retried, one
    timed out, one whose connection is refused, one whose TLS handshake is, one whose credential a
    header cannot carry, one whose body fails to decode at a member and at a map key holding the
    value, one whose `Authenticator` fails quoting it, one redirected to a `Location` that does not
    parse and a request a receiver refuses, the value is found in no event, no failure, no response
    a method returned, and no client, sub-client, stream, poller, receiver or, in Go, receiver's
    configuration, a receiver given the same value for its `api_key`, its basic and its bearer
    scheme: not in any form the target's printing, logging and encoders read of one held by
    reference, by value or in a field of the test's own type, exported or not, each `fmt` verb, `%O`
    and `%p` among them, both `log/slog` handlers, `encoding/json` and `encoding/json/v2` in Go, and
    `toString`, Gson and Jackson in Kotlin, not in an event encoded as JSON, nor in what a Kotlin
    event's `copy` and each `componentN` hand on, and not in the messages of a failure's chain,
    which holds no error or exception of a library's on any target, a call past `Timeout.Request`
    and a stream past `Timeout.Idle` among the failures, and lists 32 links of a library's chain of
    18 nested `errors.Join(e, e)`, `e` one error wrapping another, in Go and of two exceptions each
    the other's cause in Kotlin, while Go's refused one still matches `syscall.ECONNREFUSED` under
    `errors.Is` and Kotlin's chain on the JVM holds a frame of the library's. On Multiplatform a
    Swift caller catches the refused connection, the body that does not decode, the call past
    `Timeout.Request`, a client `build()` refuses and one `withOptions` does, and a receiver's body
    that does not decode, each an `NSError` holding an `SdkException`, where a `@Throws` naming the
    failures' classes and not their root ends its process. Each event's `URL` is the URL as shown,
    and one a response supplied shows what was requested: the behavior server records the host and
    the headers each request arrives with, and a redirect's `URL` is the origin its next request
    arrived at and the marker, for a `Location` to another host written in upper case with `:443`,
    shown in lower case with no port, to a host holding `_`, which Kotlin/JVM's own transport
    refuses and a caller's sends, to the request's host at port 8443 and at `:0443` under the server
    whose host holds the variable, showing the request's `{name}`, as a `?`-relative and a
    `/`-relative one do, and to that host with a final `.`, which Kotlin/JVM's own transport refuses
    over TLS, and to another holding the variable's value, shown as they are; one whose host is 256
    bytes, 8 KB or an IPv6 address with a zone shows the marker alone and is requested still, the
    last but where the target's URL library refuses it, as JavaScript's does, and the redirect is
    returned as the response; one whose scheme is `ftp` or that holds a user is returned as the
    response; no such `URL` is longer than 280 bytes; and no request arriving at another origin
    holds a credential, the base URL's user or password or the first request's query, after each of
    those and after a next link of `//host/x` and of ` https://host/x`, a space before it, whichever
    origin the target's library resolves it to, which a target showing a response's text, comparing
    hosts and not ports, or resolving against the request's whole URL fails; a server variable is
    `{name}`, a base URL's path the marker, and what a redacted parameter expanded to in the path
    the marker; an `end` event's `Cause` is the name of the type the library raised, no wrapper of a
    future or of the call around it, which on Kotlin/JVM tells a refused connection from a reset
    one; a hook is handed the context its caller gave the method for a call's first event and what
    it returned for each later one, a span it adds at the first `attempt` reaching a `Transport`
    wrapper on every attempt, of two overlapping calls each its own, which a hook handed the
    caller's context alone fails, a Go hook returning nil, and a TypeScript or Kotlin one that
    throws, leaves the call in the context it was handed and its result as it was, and the events of
    two overlapping calls are told apart by `Call`, one made through a sub-client and one through a
    client `WithOptions` derives among them, which a count each derived client keeps fails; an
    `Authenticator` writing a query parameter the request already holds sends it once, and is handed
    the method, the query, the headers the builder wrote, an idempotency key found by its own name
    among them, and the body's bytes, and signs them; a `UserAgent.AgentEnvVars` variable holding
    the value adds `agent/<name>` and sends the value in no request; a `RequestID` longer than 128
    bytes or holding a line break is empty; a parameter in the slot of a scheme its operation's
    options name is no input of the request type, and the slot goes out once; one in the slot of a
    scheme they do not name, and a header parameter named `Authorization` under no scheme, print as
    `[REDACTED]` in their request type; a value of a type a scheme names as its `Credentials` prints
    as the marker; and the test fails when the event is built after the auth step, which it is run
    once to show ([auth](../operations/auth.md#where-a-credential-can-be-read), [what an event
    holds](../contract/runtime-policy.md#what-an-event-holds),
    [redaction](../refine/redaction.md#a-redacted-value),
    [libraries](../refine/redaction.md#nothing-a-library-wrote-is-shown)).
66. **T-66 · The mock's streams** — on every target, each method of an operation offering a value
    beside a stream, and of one whose stream a `Condition` selects, run against the mock, gets the
    content it asks for, by `Accept` and by the condition's input whatever `Accept` says, a range of
    `q=0` excluding a content and `text/*` ranking above `*/*`; each framing, with an `Element` and
    without, a terminal variant and a `Terminator`, alone and together, reaches the caller frame for
    frame in that order and ends with the body, a value holding a line feed arriving whole and one
    holding a carriage return with a line feed in its place under `sse`, and a line starting with a
    space keeping it, an element whose `event` holds a line feed not sent, and as its lines under
    `json_lines`, split at an LF alone, a lone CR kept, an `sse` element with no `data` arriving as
    an event, a declared body text ending mid-line keeping its last frame apart from the
    `Terminator`, a declared example giving the frames it holds and none giving `MaxItems`
    synthesized ones, or with `Synthesize` off those its set declares and
    `emitters/mock/example-missing` where it declares none, a synthesized terminal variant never
    before the last, and an `Initial` message on an HTTP binding writing and reading no frame; a
    side the client writes is read to its end or its `Terminator`, a frame after the `Terminator`
    and one failing validation refused, a body past `MaxRequestBytes` refused as too large and never
    as a frame that does not decode, one whose `RequiresLength` is set refused (411) with no length,
    and then answered as `Return` reads; in a `bidi` exchange a caller that writes first, one that
    reads to the end before ending its side and one that alternates each read the mock's side whole,
    the same bytes on 20 runs, with a side of 3 frames and of 8 MiB, and with a frame failing
    validation, over HTTP/1.1 and, where the target's transport speaks it, over HTTP/2 through the
    mock's TLS listener, the test asserting the version its transport negotiated, and where the
    target's transport delivers no response while its request is open the first caller alone runs;
    an exchange in which no byte moves for `IdleTimeout` is ended, over HTTP/2 beside a walk on its
    connection, which other requests keep using; a gRPC method with an HTTP transcoding is routed
    through the transcoding, and an operation with no HTTP binding draws the warning
    `emitters/mock/unsupported-binding`; a connection holding no request, whole or part, is closed
    after `IdleTimeout`; and one request gets the same bytes on every run. A mock holding a stream
    open, writing `data:` with no space, splitting a `json_lines` text at a lone CR, ending a `bidi`
    response over HTTP/2 only once the client's side ends, returning over HTTP/1.1 before it has,
    validating a `bidi` frame, answering one in lockstep, or bounding idleness per connection, which
    leaves a stalled stream open beside a walk, fails it ([what the mock
    streams](../docs-and-mock.md#what-the-mock-streams), [the mock's
    options](../docs-and-mock.md#the-mocks-options)).
67. **T-67 · The mock's page walks** — on every target, under each strategy and each set of `Stop`
    conditions, with no limit and limits of 0, 1, 2 and a billion, a continuation member optional,
    nullable and required, and `FirstPage` 0 and 1, a pager run against the mock reads each item of
    the walk once, in order, in at most one request more than the walk holds items, and one more
    again where it ends on a refusal, and ends, a limit of 0 included; under a continuation, a link
    among them, that is required and not nullable it ends on a refusal where no listed condition
    ends it first, as `short` does where a limit is sent, the operation drawing
    `emitters/mock/page-walk-refused`, `[total]` among them, unless `Stop` is empty, where the end
    page's repeat ends it, or lists `empty`, where it ends on the page past the last item, or
    `no_next` over a type admitting the empty value; a walk begun at the second page with the
    continuation the mock wrote reads each item from there once and ends as one begun at the first
    does, on a refusal only where the operation draws that warning, `[empty, total]` ending on the
    end page; a continuation the mock did not mint is refused, a page number below `FirstPage` that
    the input admits, an offset below 0 or holding a fraction, an offset past the end and page
    4611686018427387905 at a size of 4 get an empty page, a limit of a billion one page of the walk,
    and one request the same page whatever came before it; with `Synthesize` off a walk's items and
    continuations are values the document declares, and one declared cursor value gives a walk of
    two pages of `n` items where the walk's end is not minted; a pager's `GET` of a link a `POST`
    operation wrote, its limit in the body, gets its page at that limit and the same `TotalPages`;
    and a caller whose filter is spelt `q=a%20b&z=1&a=2` reads each item once at a limit of a
    billion under an empty `Stop`. A mock whose last page keeps a continuation, that repeats one on
    a page holding items, or repeats one or writes an empty link where `Stop` lists a condition
    other than `no_next`, that leaves a required continuation out of a page `total` ends the walk on
    or writes there a value naming no page, ignores an offset, counts pages from another first page,
    refuses a number below it that the input admits, computes a position in a fixed-width integer,
    ends a page short before the last, sizes a page by a limit of 0, names no size in a link's
    value, or writes its last link rebuilt from the query it parsed fails it ([a page walk on the
    mock](../docs-and-mock.md#a-page-walk-on-the-mock)).
68. **T-68 · Bindings a target covers** — a plan binding of each `OperationBindings` field carries
    that field's `Protocol` and its binding by reference, a message binding's `Unmodeled` reached
    through it, a GraphQL and an OTP one as the IR types it and not as `RawConfig`, an RPC binding
    of every `System` `rpc` with the system in `RPC.System`; `All` holds the RPC binding, then the
    HTTP bindings in their order, then the message, GraphQL and OTP ones, whatever order the source
    declared them in; a `ParamBind` carries its binding's `ParamPath`, a transcoding's `{book.name}`
    sending that member of its parameter and one naming none the whole parameter; an operation bound
    as a gRPC method and two HTTP transcodings of it lowers through the first transcoding on a
    target listing `http` alone, its path parameters in that template's order and its server stream
    framed by its content, the mock routing that one transcoding, and through gRPC on one listing
    `rpc` with `grpc`, with `http` or without, its stream framed as gRPC; on a target listing both,
    every method of a service two of whose four methods are transcoded lowers through gRPC, and an
    operation with no RPC binding through HTTP; a method returning a message whose first transcoding
    is a `HEAD` sets `NoBody` on that binding alone, and returns no value on a target listing `http`
    alone and the message on one lowering it through gRPC; a JSON-RPC method on a target listing
    `rpc` with `grpc` alone draws `emitters/<target>/unsupported-binding` and generates no method;
    the registry refuses `rpc` without `RPCSystems`, `RPCSystems` without `rpc`, and a protocol
    outside the vocabulary ([bindings](../plan/bindings.md),
    [capabilities](../contract/registry.md#capabilities)).
69. **T-69 · One snapshot for a target that is not cross-version** — on a document sliced into three
    versions, the Go, TypeScript, Kotlin and mock-server targets each write the snapshot
    `RunOptions.Version` names at the output root, its `Snapshot` that label, the first and the last
    alike; a run naming none is `engine/target-unversioned` before any run, its message naming the
    three labels, and writes nothing, while a docs run naming one of them for samples alone is not
    refused; an SDK and its mock server in one run read one version; a label the document lacks is
    `engine/snapshot-unknown` before any run; a run naming a version on a document stating none
    writes its one snapshot and reports `engine/version-unused`, and with the setting unchanged
    writes that label's snapshot once the document states it, each entity both hold under its name;
    a label holding a `:`, `2024-01-01T00:00Z`, generates in a run of these targets alone and is
    `engine/snapshot-label-invalid` once the run includes a target writing a directory per label;
    each such target is run on the other snapshots for its samples alone, writing nothing there, and
    the docs head each sample with its page's snapshot's label, on the written snapshot's pages and
    the others' alike, and with none on a document stating no versions; and a regeneration moving
    the label keeps the name of every entity both snapshots hold and prunes the files of one only
    the first held ([contract
    rules](../contract/emitter.md#contract-rules-the-type-system-and-tests-enforce),
    [samples](../docs-and-mock.md#samples-come-from-the-sdk-emitters)).
70. **T-70 · Deprecations** — on every target, a deprecated operation, type, property, parameter,
    enum member and union variant each carry the target's mark on every declaration they lower to,
    each method of an operation, each shape of a model and a builder's setter among them, and a
    deprecated scalar, open enum over `bool` and free-form object on each field and parameter it
    types, a model's member a later conjunct redeclares without `deprecated` marked as its earlier
    declaration is, a positional path parameter its text in its method's documentation, a member a
    caller sets unmarked while building its holder its text in the holder's, and one setting no
    field the shared sentence; its text holds the message escaped, each replacement as it renders
    after a collision renamed it, linked within its unit and from another, and the removal; a
    replacement with no declaration is named as text, never as a link that resolves to nothing, and
    a deprecated one is named and not followed, two naming each other included; on Go, `go/doc`
    parses each link and gopls reports each use from another package that selects a declaration, a
    deprecation stating nothing and one whose message holds a blank line included, while a field
    keyed in a composite literal there draws no gopls report and a staticcheck `SA1019` one, and its
    struct's doc comment names it with its text and leaves the struct unmarked; on Kotlin, a file in
    another module using each deprecated declaration as the samples do, its members included, a
    request type's and a model's optional member set through the builder among them, compiles with a
    deprecation warning at each, an enum entry's and a required member's passed to the factory
    excepted, whose text its enum's and its class's KDoc holds, and with each `ReplaceWith` applied
    as an IDE applies it, the call replaced by the expression with the arguments for the parameters
    and the imports added, compiles with none, while a replacement of another signature or result
    type, a type's, an enum member's, a second replacement and one on another client get none; and a
    Swift caller of the Multiplatform framework is shown the message at each function, property and
    initializer, a builder's setter among them, and the header holds a deprecated class's text and,
    in its enum's documentation, a deprecated entry's ([deprecations](../refine/deprecation.md)).
71. **T-71 · Operations the API sends** — on every target, a webhook and a callback get no client
    method and one receiver for their service, with a parse method each; a request of each content
    the operation declares, carrying a valid API key or basic or bearer credentials, parses into the
    `read` projection, while a wrong method, an undeclared content type, a wrong key, a body past
    the bound, a failing check, and a scheme the receiver cannot compare with no check configured
    are each refused, a refused check a verification failure apart from a decode failure, and each
    other refusal naming what it refused; of a 64 MiB body sent to a bound of 1,024 bytes no more
    than 1,025 are read or held, by Go's parse method and by a JVM server reading to the Kotlin
    receiver's `maxBodyBytes`, a body of exactly the bound parses, and a parse method refuses a body
    past its own operation's bound where another operation's is larger; an `api_key` in a header, a
    query parameter and a cookie, and basic and bearer credentials, are each refused, a request
    carrying none among them, by a receiver given no value for that scheme and no check; an
    operation declaring no security, and an alternative of no scheme, are refused by a receiver
    given neither a check nor the unauthenticated setting and parse with either; for an operation
    stating two alternatives, basic credentials and `mutual_tls`, a receiver given the credentials
    and a check verifying the certificate passes right credentials over a connection presenting no
    certificate with the check not called, passes wrong ones with a certificate, the check told that
    operation and `mutual_tls`, and refuses wrong ones with none; of two schemes in one alternative
    both must hold; for an operation requiring one scheme with two sets of scopes, `[{oauth2:
    [read], api_key}, {oauth2: [admin]}]`, a check comparing a token's scopes with those it is told
    passes a `read` token with the key, refuses it without and passes an `admin` token without,
    asked once for each scheme use it takes the place of and told that use's alternative and scopes,
    which a check asked once for the scheme fails; a check taking the place of a scheme the receiver
    was given no value for is told that scheme, and one for an operation declaring no security is
    told none; a Go check changing the `Scopes` it is handed leaves what the next check is told
    unchanged; the check reads the body's bytes as they arrived, so an HMAC over them verifies, and
    the request's target and, over TLS, the client certificate, so a `mutual_tls` check and a query
    key verify; a query input no style arranges is read as the pairs its binding owns, in the order
    sent, and no pair another parameter owns; on Go, the receiver's unit also declares a client
    whose schemes are named for each of the config's fields, `verify` among them, and builds, a
    caller in another package building both; each declared response writes its status, headers and
    body with no envelope, a range's refusing a status outside it and a `Default`'s one another
    response declares, none of them a `CommonErrors` entry; a Swift caller builds a receiver, reads
    its `maxBodyBytes`, passes a check that is told the scheme, its alternative and its scopes, and
    catches a refusal; the mock server sends a callback once, after its answer, to the URL its
    expression resolves to, follows no redirect and gives up past `SendTimeout`, never dials an
    address outside `SendTo`, a name resolving outside it included, nor sends through a proxy
    `HTTP_PROXY` names on loopback, and with 200 requests naming one loopback URL has no more than
    `MaxSends` sends in flight, and sends a webhook only through its control route, which the API's
    listener does not answer; and the docs give each a page naming its event or its declaring
    operation and expression, with no sample ([operations the API sends](../operations/inbound.md)).
72. **T-72 · What a target cannot lower** — a document holding a construct a target degrades draws
    that construct's code from `Generate`; a run of two targets that fails on one's code, at a
    threshold or by a triage rule, writes neither's files, in either order the targets finish, and
    one lowering the code's severity writes both; and each target's support table, each matrix row's
    witnesses with the codes the target draws on each at the `none` threshold, equals its committed
    copy, a witness added or a degrade removed failing until the copy is regenerated
    ([verification](../verification.md#what-a-target-cannot-lower)).
73. **T-73 · The build check** — every golden output of every target builds and lints under its
    declared checks on the gate's host, where the tests it generates pass too, its samples compiled
    among its test sources and never run; a planted compile error inside a method of a client is
    reported at the operation whose declaration holds it, through `Artifact.Spans`, with a kept
    region restored above it or inside it as without, and likewise in a file a second run finds as
    generated and does not write, one on an import line, in a file its owner edited, kept at a path
    the generation holds or at one it dropped, or in one a merge adapter wrote at its file, and a
    message with no position at the target; the same error is reported once, the checks after the
    failing one not run; a toolchain missing, older than its minimum or newer than its maximum, a
    module a type-table row in use names absent or below the row's `MinVersion`, a pseudo-version
    earlier than it among them, and a `Setup` check that fails, each skip the checks depending on it
    under `check-skipped`, never reading as a pass; a check running past its `Timeout` is ended with
    the processes it started and has failed; a failing check leaves the written files in place, and
    one reported under `check-failed` fails the run at the default threshold; and a run that does
    not ask for the check, or that failed before it, starts no process, and a run that goes on
    starts none in a root whose changeset drew an error
    ([verification](../verification.md#the-output-builds)).
74. **T-74 · The manifest checked** — an operation with neither an entry nor a diagnostic, an entry
    naming no entity of the document, a declaration written under an `Origin` with no entry, a
    shape's declaration among them, an entry naming no declaration, and two entries of one scope
    sharing a symbol are each `manifest-mismatch`, while an entry a scoped run kept for an entity
    outside its scope and a Multiplatform declaration's Objective-C entry are none; a planted rename
    that skips the manifest and a kept region shadowing a generated symbol are each
    `symbol-unresolved`; a symbol generated code alone calls and a record in a file its owner edited
    draw neither; and a target with no extractor, and a Kotlin target in a run that did not ask for
    the build check, each have the resolution check skipped and said to be
    ([verification](../verification.md#the-manifest-says-what-the-output-holds)).
75. **T-75 · Severity and levels** — each row of both seeded tables, on every target; an enum
    gaining a member read in a response is structurally additive on Go, and behaviorally breaking
    only where the enum is closed and declares no fallback member, or is held by a recognized
    variant at any depth, one of a tagged union whose tag its shape leaves optional among them, as a
    union so held gaining a variant is; a response member added is behaviorally breaking for a model
    whose typed catch-all its value does not fit, for one `plan.Type.Closed` marks, and for a
    recognized variant, or a model one holds at any depth, where another such variant of the union
    names the member at that position, or where the union is exclusive, the model declared closed
    and another such variant can share a value with the one holding it, as an open `Team` naming
    each member a closed `User` has takes a `User` gaining one, and for no other; a run naming no
    prior revision of the spec, and one whose prior revision does not compile, each report no
    behavioral record under `engine/no-prior-revision`; for each fixture pair of generated Go
    packages differing by one change, Go's structural verdict is breaking exactly where apidiff
    reports an incompatible change, a model and a `Params` struct gaining a list member each
    additive among them, the one divergence Go's overview lists aside, a method added to a client's
    interface; a parameter renamed is breaking on Kotlin and none on Go; on Kotlin an operation's
    return of another type or made nullable, a member made nullable and a list's element changed are
    each breaking, and a shape's alias is in what the extractor reads, an operation turned `alpha`
    is breaking, and so is a model whose codec moves from the plugin's to a generated one; and a
    regeneration's level follows the rule: major, minor, a deprecation on Go and on Kotlin among the
    minors, a patch where a file was written, pruned or its digest moved with no record, none where
    no file changed, `level-unknown` for a target with no extractor, a behavioral record raising
    none of them, and none on a first generation; and no generated file but one written once states
    an SDK's version, a Kotlin build whose `version` is set publishing every module and its platform
    at it ([surface verification](../surface-verification.md#the-level-a-regeneration-reports)).
76. **T-76 · A choice among parameters** — on every target, a request setting one variant's
    parameters validates, one setting two variants' fails naming the choice, and one setting none
    fails only where the choice is required, each where the target checks a constraint ([choices
    among parameters](../../ir/operations.md#choices-among-parameters)).
77. **T-77 · Configuration** — `options.Decode` refuses an unknown member, a repeated one, a missing
    version, a version past the last and a `null` at a string, a map, a list and a nested member,
    and admits one at a pointer; it fills what a configuration leaves unset from its stated
    version's defaults, a map merged key by key, and at a version behind the current one reports
    each unset setting and each map entry whose default moved, under the code it is given, sorted
    by path and alike on two runs. `options.DecodeLayer` refuses a `null` at a pointer too, and at a
    member held as raw JSON, whose nested `null` it keeps.
    `options.Canonical` sorts members at every depth and keeps `9007199254740993` exact, and two
    options structs declaring their fields in two orders give one digest. `Registry.Configure`
    refuses as a breach each thing [the checked calls](../contract/emitter.md#the-checked-calls)
    list, a `Canonical` holding whitespace, members out of order or a name twice among them, and a
    finding breaking two duties for either, but one at a severity of a thousand bytes for the rule
    `irverify.VerifyDiagnostics` names, since the upgrade report's check reads only severities it
    admitted, and admits an info coded `emitters/go/no-artifacts-x`, since the code saying nothing
    was written is matched whole. As the caller's mistake it refuses a nil registry, an unknown key
    and a configuration that is not one valid JSON object, a name twice or invalid UTF-8 among them,
    and an unknown key beside such a configuration as unknown, since the error refusing it names the
    key; it hands the target a copy of `raw` of its own, returns findings the target can no longer
    change, and wraps a target's own refusal with its key, an error it wraps reachable too, with no
    `ConfiguredTarget`, though a finding and a configuration returned beside it each break the
    contract. A refusal carrying `ErrUnknownTarget` or `ErrContract` it refuses as a breach that
    quotes it, bounded, and matches neither it nor `ErrUnknownTarget`, as it does one whose `Is`
    panics as a sentinel is sought, one carrying a sentinel whose `Error` panics as it is quoted and
    one whose `Unwrap` returns itself, alone or in a list, or that wraps more than 1,024 others. A
    breach wrapping a panic whose error's `Is` panics matches `ErrContract` without calling it.
    `TargetKey.Validate`, and so `Register` and `project.Validate`, refuses an empty key, `a//b`,
    `-go`, `go/-x`, an upper-case letter and a first segment naming each kernel package, and
    admits `go`, `kotlin-jvm` and `mock/go`.
    `project.Decode` refuses a file stating no version, an unknown member, an empty `output`, absent
    options or options that are no object, two roots one inside the other by the fold, `sdk/nul`
    and `C:\sdk\go`, admits `{}` as a target's options, which that target's `Configure` then
    refuses, and resolves `./sdk/go`, `a/..`, `..` and `../../sdk/go` against the file's
    directory. A run whose target's options `Configure` refuses fails before its spec is read.
    `engine/target-experimental` and `engine/target-sunset`, naming the successor, are each
    reported once in a run over three snapshots ([target options](../contract/options.md), [the
    project](../contract/project.md), [the registry](../contract/registry.md)).
78. **T-78 · Every node is data** — read through `internal/decls`, every field of every node kind of
    each target AST has a type that is data: a basic type, an IR stable ID, `ir.Provenance`, a
    struct or a pointer to one, a slice, array or map of data, or one of the AST's own sum
    interfaces; a planted `func` field, a `chan`, an `any` and a pointer to an `ir` entity each fail
    it, and a walk of the AST each golden is printed from reaches no node twice ([the target
    AST](../refine/target-ast.md#every-node-is-data)). The verifier passes each of those ASTs and
    refuses a planted route with no tag, an encoder's route only a decoder may take, a wire name the
    IR does not hold and a reference to no declaration, and a printed body writing a name its kind
    does not state fails ([the verifier](../refine/target-ast.md#ast-verification)).
79. **T-79 · The printer reads the AST alone** — each target's printer entry point takes the AST
    and returns what it prints, and the printer's package, apart from the runtime templates', is
    ruled in `internal/archtest` with none of `emitters/plan`, `ir/irfacts`, `emitters/options`,
    `emitters/runtimepolicy` and `emitters/hints` allowed; a planted import of any of them into it fails
    ([printing](../emit/printing.md#the-printer-reads-the-ast-alone)).
80. **T-80 · Constraint checks a caller runs** — on every target, a request holding a value its
    schema's bound refuses is sent as built, a response holding one is returned, and the caller's
    own check of the value it built names the member and the bound; a bounded path parameter's bound
    is in its method's documentation; and a target that does not check yet reports it once, as
    `emitters/<target>/unsupported-constraints` ([when a check
    runs](../refine/constraints.md#check-timing)).
81. **T-81 · Undeclared members** — on every target, a response holding a member a closed model does
    not declare decodes, in that model and in one it holds, with the member dropped and every other
    kept, and a request built from the value carries the declared members alone; with
    `plan.Policy.OpenModels` off the same response is refused, its failure naming the type and never
    the member, whose name is the body's
    ([redaction](../refine/redaction.md#nothing-a-library-wrote-is-shown)), while a closed model in
    an open one still refuses and an open one in a closed one still drops; the plan marks the
    opening `Inferred` while the policy is on and not while it is off; a closed model with
    `Patterns` alone keeps a member none matches under either setting; a free-form object hands back
    every member it was sent and sends every one it is given, before and after another schema
    composes it, with a `required` naming members it does not declare, as a form body and as an
    exploded query parameter; and in Go a caller's struct embedding a model that declares no codec
    decodes the model's members and its own ([unknown members](../refine/models.md#unknown-members),
    [plan policy](../plan/policy.md#undeclared-members-of-a-closed-model)).

## TypeScript's form of these tests

In the place of the clauses these tests state of a decoder or an encoder:

| Test | In TypeScript |
|---|---|
| T-2 | each wire shape's type admits its values, and `switch`, `in` or `typeof` narrows it as [unions](../targets/typescript/unions.md) says; no serializer exists |
| T-3 | the four states are four types with no wrapper, and each state a server can send is the value it arrived as |
| T-22, T-36 | a value no variant or member lists arrives as it came and may be sent back, whatever the policy says, with `UnlistedVariant` or `Unlisted` in the type where it is open and not where it is closed, but for an enum of one member, which is its literal, an open one over `bool`, which is `boolean`, a flags one, which is `number`, and one the document declares open, which any string, or any number over a numeric kind, satisfies; no `Default` and no `FallbackMember` is substituted; of two variants only their `pattern`s tell apart none is chosen, the value being typed by both, and `StrictExclusive` on is reported as `emitters/typescript/setting-not-applied`; an `any` keeps each integer exact, while a fraction has a double's precision and integer-like names come first |
| T-23, T-27, T-65 | a body that is no JSON, or is past a nesting limit, does not decode; one that is JSON of another shape than its type is returned as it came, and no member is found to be at fault; a failure's `body` is `unknown`, read by no typed accessor; and a parameter in a credential's slot, or of a type a scheme names, is a member of a plain object, which prints what it holds, while the URL as shown, an event and a failure show the marker |
| T-32 | as written, the flag read from the body and a success whose flag is not among `Succeeds` a failure, whose `body` is `unknown`; the member at `Value` is taken out as it came |
| T-29 | a value several variants admit is the one object it arrived as, so nothing of it is written twice, merged or refused |
| T-30 | a member a shape a caller writes leaves out, but the tags and the names [its rule](../targets/typescript/models.md#a-shape-per-lifecycle) leaves out, is declared `?: never`, so a value holding it does not compile |
| T-37 | as written, with `Timeout.Request` and `Timeout.Idle` no longer than 5m, a configured one past it reported as `emitters/typescript/setting-not-applied` and a client's refused |
| T-38 | an enum is a union of its members' wire forms, each a literal of the value type's JSON kind and written once, and a value is the wire form that arrived, compared by `===`; a date's or a UUID's is its text, and no other form of it is offered; an integer a `number` cannot hold is a `bigint` literal, so no member is reported |
| T-43 | what the SDK writes, an event, a hook's argument and a failure in each of its forms, shows no redacted value; a value of a body is the caller's own object and shows what it holds, which each redacted member's documentation says |
| T-45 | as written, but that an offset past an `int32` input's range is sent, exact, a `number` holding it |
| T-46 | a payload of each variant, and a literal a caller writes in each shape, fits the model's type and narrows to the entry composed over that variant, the model's own members beside; no codec encodes or decodes one ([a model narrowing a union](../targets/typescript/unions.md#a-model-narrowing-a-union)) |
| T-47, T-51 | a date, a time, a UUID, bytes and a string under an encoding are strings, each the text its wire form is, sent as the caller wrote it, percent-encoded and quoted as their position asks, a file part's media type as its `Blob` holds it, in lower case, and none is normalized or refused for what it spells; numbers, lists, maps and every refusal about a position's characters hold as written |
| T-49 | a header's date is the text that arrived |
| T-55 | the fixture compiles, and a consumer builds each variant, as a literal or by the type `Extract` takes from its union, and each model from the types its properties name; nothing wraps a variant |
| T-56 | the type asks the caller for the variant's tag, and a literal without it, or with another variant's, does not compile, a variant with no tag of its own whose member lists the others' among them, but where a variant with no tag of its own admits it, its member a plain string or number, or optional and the value without one; a variant that is a list takes a list, and each listed tag narrows to its variant in a union, one a variant of which declares no tag among them, in a union nested in it, in a model composing either and in a base one of whose subtypes is a base; a value carrying a tag `DecodeOnlyRoutes` alone holds reaches `default`; a value is sent as given; of two tags that spell one number, each `case` narrows to both variants, and a tag of another JSON kind than its member's reaches `default` |
| T-60 | a shape's alias compiles before and after it becomes a type of its own, as on Go and Kotlin; a union names no factory and no wrapper, a tuple and a literal are written in place, and an external type is the caller's own |
| T-61 | each spelling reads as its value, exact, a `number` or a `bigint` by [the rule](../targets/typescript/types.md#integers), through the client and through the runtime's `parse`; a fraction, a value out of a kind's range and a string are handed on, `1e-400` reads as 0, a number past a double's range is refused, and two names spelling one key are two members |
| T-63 | as written for the client, with `Nesting.MaxDepth` no higher than 2,000; a value of a body has no printed form, hash or comparison of the SDK's |
| T-75 | as written, but that a structural verdict is additive for each change [its list](../targets/typescript/overview.md#merging-and-surface-extraction) names, none where the shared table gives none, and breaking for every other, with a fixture for each entry and each change the document calls breaking, a caller's program compiled over both; that, nothing being refused, what the table says of a target that decodes breaks nothing here; and that, where it is read, an enum's second member, but of one over `bool` or declared open, and a member of an enum or a union a configuration closes are each a break, a caller's `switch` meeting a value its type says cannot arrive |
| T-81 | an undeclared member is kept and goes back out with the object, absent from the type, and `OpenModels` off is reported as `emitters/typescript/setting-not-applied`; a free-form object admits any member |

Each clause here is a test, and a target added later whose values are the JSON itself takes the same
ones.
