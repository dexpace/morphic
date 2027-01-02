# API diff and changelog

**Status: proposal.** Nothing here is built. It was checked against morphic @48a55734, and every
number below names the revisions it was measured on.

Morphic is to compare two revisions of one API description, say which changes break a client, and
render the result as a changelog. OpenAPI comes first and every other source format follows. This
document settles what the comparison reads, how it works, and what it is tested against.

## Recommendation

**Compare the IR documents the two revisions compile to. Read the source only to print a line
number.** Three reasons decide it. The first two are [measured](#measurements). The third rests on
the IR's design, as no second compiler exists yet to test it:

1. **A comparison of source syntax reports refactoring as breakage.** Over 13 days of the golden
   spec, oasdiff gives 185 warnings, of which 6 are real. Its remedy, `--flatten-allof`, refuses the
   golden spec.
2. **The IR already has the two properties a comparison needs.** One meaning spelled two ways
   compiles to one IR, and a changed keyword changes the IR. Case oracles hold both today.
3. **A second format costs a second engine on the source, and a few rules on the IR.** A source
   comparison is written against one format's syntax tree. The IR's operations, types and bindings
   are designed as the same nodes for all eight formats ([source formats](#source-formats)).

The recommendation has four conditions. Without them an IR comparison is wrong in ways a source
comparison is not:

- it pairs types by position, not by ID alone ([type pairs](#type-pairs));
- it compares a normal form of each position, since the IR keeps some spellings apart
  ([normal form](#normal-form));
- it gives no verdict where a revision compiled with an error
  ([error diagnostics](#error-diagnostics));
- it reports a construct the IR keeps in `Unmodeled` as changed with an unknown effect, and never
  leaves it out ([unmodeled constructs](#unmodeled-constructs)).

## Measurements

The IR side is a throwaway prototype of about 1,500 lines that implements the
[comparison model](#comparison-model). Revisions: golden spec @0253f747 (18 December), @36fc89c7
(20 November) and @490dda2e (31 December), oasdiff @4f805935, openapi-changes @0bced19c, all on one
4-core container.

### False positives

| Golden spec to @490dda2e | oasdiff `changelog` | openapi-changes | IR prototype |
|---|---|---|---|
| 13 days, from @0253f747 | 709 entries, 185 warnings, 0 errors | 1,523 changes, 342 breaking | 99 contract changes, 2 breaking |
| 41 days, from @36fc89c7 | 5,952 entries, 741 warnings, 720 errors | not run | 2,692 contract changes, 547 breaking |

The prototype's counts leave out changed documentation, names and vendor extensions, which it
records apart: 521 records over the 13 days and 20,513 over the 41. One record is one changed
declaration with every operation using it, where oasdiff writes an entry per operation, so the
totals are not comparable one to one. The verdicts are, and a third program judged them: it reads
the two raw specs, merges `allOf` by JSON Schema's rule, and uses neither tool.

| oasdiff's warnings over the 13 days | Count | What the raw specs say |
|---|---|---|
| a required response member removed, or a response's type changed | 94 | the whole response schema is the same in both revisions |
| an `allOf` branch removed | 80 | at the top level, 62 keep the same members and required set and 18 lose one optional member |
| a member's type changed from `string` to `any` | 5 | still a `string`: its `$ref` moved into an `allOf` to take a description |
| a union variant added in a response, a header parameter removed | 6 | real, and the prototype's 2 breaking records |

Of its 399 entries saying a required response member was added or removed, 396 name a member that is
present and required in both revisions. Over the 41 days it is 1,240 of the 1,291 that program could
judge. The prototype reports all 54 entries it found true.

### False negatives

oasdiff publishes what it does not check (`oasdiff checks changelog coverage --patterns`), and the
gaps are where a contract stops being a schema: callbacks, a parameter's `style`, `explode`,
`allowReserved` and `content`, multipart encoding, the inside of `itemSchema`, and most of a
response header's schema. Each is a typed field of the IR, or a type compared as any other is.

In the other direction, oasdiff reports errors on these operations over the 41 days, and the
prototype reports each as breaking for the same change: 284 losing a way to authenticate, 37 gaining
a `maxLength` on a parameter, 28 removed, 27 gaining a `minimum` on a parameter, 3 losing a response
media type, and 2 losing a request's enum value.

### Labelled pairs

54 pairs of small specs: 19 rewrites that keep the contract, 25 breaking edits, 10 compatible ones.

| Correct answers | Same contract (19) | Breaking (25) | Compatible (10) |
|---|---|---|---|
| oasdiff | 9 | 17 | 9 |
| oasdiff `--flatten-allof --auto-upgrade` | 14 | 17 | 10 |
| openapi-changes | 3 | 22 | 10 |
| IR prototype, first run | 16 | 23 | 9 |
| IR prototype, after its fixes | 19 | 25 | 10 |

This is no benchmark. The labels are this document's author's, several breaking edits were taken
from oasdiff's published gaps, and the prototype was corrected on these same pairs. It shows that
the IR holds what each answer needs: every one of the first run's errors was in the prototype, the
script scoring it or one pair's label, and none was a fact the IR lacked.

### Properties of the IR

`go run ./cmd/morphic-harness -cases core` evaluates 35,622 cases for the spelling oracle and 23,121
for the presence oracle, and both report nothing. The nightly cases outside the core have known
findings, each a line of `internal/harness/openapicases/testdata/full` with an open issue.

### Cost

| 13 days of the golden spec | Time | Peak memory |
|---|---|---|
| oasdiff | 13.6 s | 2.3 GB |
| openapi-changes | 8.4 s | 2.8 GB |
| prototype, both compiles at once | 26.6 s | 7.6 GB |
| prototype, one compile after the other | 40.9 s | 4.2 GB |
| of which the comparison itself | 2.2 s | |
| one compile, cold, then answered by `--cache-dir` | 20.0 s, then 1.5 s | 4.6 GB, then 0.5 GB |

Compiling is the cost, and the [IR cache](architecture.md#26-ir-cache) removes it for a revision
seen before, which the older one usually is. Two comparisons at once, four compiles, ran out of the
machine's 15 GB, so the engine runs a comparison's two compiles one after the other.

## Alternatives

| Basis | For | Against |
|---|---|---|
| The source model of each format, as oasdiff and openapi-changes do | exact lines; no compile to wait for | the false positives above; one engine per format; no comparison across formats |
| The source as a plain tree with a rule per path, as AsyncAPI's diff does | smallest to build; any format | knows no reference, composition or direction |
| The IR's JSON, member by member | no rule to write | an ID through a position names another entity once the position moves: 39 anonymous types over the 41 days, 26 of them through an array index |
| **The IR as a typed graph** | one engine for all formats; a refactoring compiles to the same contract | needs the four conditions; a line number needs a lookup |
| The generated SDK's surface | answers what breaks a caller's code | another question, already designed as [surface verification](emitters/surface-verification.md) |

The formats whose tools began with a compiled model made this choice from the start: Smithy's
differ compares two `Model`s, buf compares two compiled descriptor images, and GraphQL Inspector two
built `GraphQLSchema`s. OpenAPI's tools compare syntax because OpenAPI has no compiled model. The
IR is one.

oasdiff is moving the same way from the other end. It has added `allOf` merging, a version upgrade,
six ordered steps for matching subschemas, and recognizers for a type wrapped in `oneOf` or made
nullable. Each rebuilds part of what a compile to the IR does, behind a flag or as a special case.

## Comparison model

`Compare` takes two IR documents and returns the changes between them. It is a pure function, and no
step of it reads a source format.

### Operation pairs

Operations pair by their [correlation key](ir/derived-facts.md#correlation-keys): method and route
with the variables' names left out. An operation with no partner was added or removed.

In each pair, a parameter matches by where it travels and its wire name, a path variable by its
position in the route, a content by its media type, and a response by its status range.

### Type pairs

Two types are compared when a matched position names one in each revision. The comparison starts at
the operation pairs and follows both type graphs together. Each pair of types is compared once, and
a pair met again is taken as already compared, which is how structural subtyping of recursive types
is decided (Amadio and Cardelli) and what ends it on a cycle.

This finds a renamed component without guessing. The response of `GET /zones` named `A` and now
names `B`, so `A` and `B` are compared, whatever they are called. Over the 41 days:

| Type pairs found by position | Count |
|---|---|
| the two types' correlation keys agree | 34,903 |
| the keys differ: a component renamed, what lies beneath it, or a position given another type | 936 |
| a type has no key, mostly beneath an untagged union | 1,847 |

It is no return of the similarity tier that [open question 5](ir/open-questions.md) decides against.
That tier guessed from resemblance. This one reads that two matched holders name them.

A pair is a relation and not a mapping: 41 of 37,630 types pair with more than one, as where a
shared type was split. The pairs are bounded by a limit, since their worst case is the product of
the two registries. Past it the comparison says it was cut and gives no verdict.

Named types no operation reaches are compared by key, as a declaration added or removed.

### Union variants

Variants pair by the first of these that matches one on each side: a discriminator's tag or a wire
name, the same type name, the same structure, then the same kind in written order. What is left
over was added or removed.

### Normal form

Two documents can state one contract with different nodes. The comparison reads each position
through these equivalences. The prototype's first run lacked those for a bound, a default and an
open model, and each lack gave a wrong answer on a labelled pair:

| Position | Read as |
|---|---|
| a bound on a property or parameter, and one on the `Scalar` it names | their intersection (`ir.ConstraintIntersection`), over the alias chain's target |
| a `Primitive`, and a `Scalar` over it that adds nothing | the `Primitive` |
| a model's own members, and those it composes | its flattening (`ir.FlattenedProperties`) |
| a `Literal`, and an `Enum` of one member | the set of values |
| `Explode` absent, and the style's default written out | the default |
| no catch-all, and one of any type on an open model | an open model |
| operation security absent, and the service's repeated on it | the effective requirement |

A bound both revisions split alike between the use and the type is compared at each place, so a
change to a shared type stays one change.

### Change record

```go
// Change is one fact that differs between two revisions of an API.
type Change struct {
    Code     Code     // closed set: "max-length-changed", "property-added"
    Category Category // contract, name, documentation, vendor_extension
    Old, New *Site    // what changed in each revision; nil where it does not exist
    Uses     []Use    // each operation it affects
}

// Site is a changed entity in one revision.
type Site struct {
    Entity     ir.EntityRef
    Member     string        // what of the entity changed, such as a wire name
    Value      *ir.Value     // the fact's value there
    Provenance ir.Provenance // the pointer a renderer cites
}

// Use is a change as one operation is affected by it.
type Use struct {
    OldOperation, NewOperation ir.OperationID
    Direction                  Direction // request or response
    Effect                     Effect
}
```

One record per changed declaration, listing its uses, keeps a shared type readable. A record is not
an `ir.Diagnostic`, whose provenance indexes one document's sources where a change has two.

The code names the fact alone. Direction and effect are fields, so `max-length-changed` is one code
where oasdiff has 25 rule IDs for the same keyword.

### Effect

The effect says how the set of values accepted at a position moved: `unchanged`, `narrowed`,
`widened`, `incomparable` (some gained, some lost), or `unknown`. A bound, an enum, a type, a
nullability and a union's variants give theirs by comparing the two sets.

The effect at a use is not always the effect at the declaration. Properties, lists, maps and `allOf`
pass it on. Two positions do not:

- **`anyOf`** can absorb it. A value added to one variant changes nothing where another variant of
  the older revision already accepts it.
- **`oneOf`** accepts a value exactly one variant accepts, so narrowing a variant can widen the
  union. Where the variants are not told apart by a tag or by kind, the effect is `unknown`.

A member's effect follows from whether the model accepts names it does not declare:

| Member | Open model | Closed model |
|---|---|---|
| required, added | narrowed | incomparable |
| optional, added | unchanged | widened |
| required, removed | widened | incomparable |
| optional, removed | unchanged, and reported | narrowed |
| made required | narrowed | narrowed |
| made optional | widened | widened |

One case departs from the table. A member or parameter removed from a request, where the model is
open, is `unknown`: clients still send it, and no description says what the API does with a name it
does not declare.

A `readOnly` member has response uses only and a `writeOnly` one request uses only. A webhook or a
callback swaps the two, as [usage](ir/derived-facts.md#usage) does.

### Verdict

One rule decides, and it is variance: a client writes requests and reads responses.

| Effect | Request | Response |
|---|---|---|
| narrowed | breaking | none |
| widened | none | breaking |
| incomparable | breaking | breaking |
| unknown | unknown | unknown |
| unchanged | none | none |

It agrees with the rules already in use: of the 611 oasdiff rules that state a direction and narrow
or widen, 590 have exactly this severity. Here the rule is written once, and the exceptions are
the member table above and each protocol's own ([source formats](#source-formats)).

A verdict maps to the severities the CLI already has: breaking is an error, unknown a warning, none
an info.

An operation, a success status, a media type and a way to authenticate are each judged as a set of
their own: one removed is breaking, one added is none. A failure status is none either way.

Removing an operation or member whose `Deprecation.RemovalDate` has passed is none. The date to
compare with is an option, since a stage reads no clock, and without one the removal is breaking.

## Error diagnostics

A compile that reports an error still returns a document, with a weaker node where the error is. An
unresolved `$ref` becomes `any`. Compared as it stands, a typo in the new revision reads as the
breaking change `Pet → any`, which the prototype did report.

So a comparison refuses a revision with an error finding and prints the finding instead. A released
revision cannot be corrected, so a [triage](cli.md#triage) rule can lower the error, and the
positions it covers then have the effect `unknown`.

## Unmodeled constructs

`Unmodeled` holds what the IR does not type, each entry with a reason. A changed entry is always a
record:

| Reason | Category | Effect |
|---|---|---|
| `validation_only`, `degraded_lowering`, `unimplemented` | contract | unknown |
| `vendor_extension` | vendor_extension | unchanged |
| `out_of_scope` | contract | unknown |

Extensions are most of a real diff, 18,682 of the 23,205 records over the 41 days, so a renderer
counts them by key and lists them on request.

A difference a policy inferred, such as a kind read off a keyword, is compared like any other and
marked `Inferred`. Both revisions compile with one build and one set of options, so an inferred fact
that differs always has a source edit behind it.

## Packages

| Package | Layer | Holds | Imports |
|---|---|---|---|
| `ir/irdiff` | 0 | `Compare`, the pairs, the normal form, `Change` | `ir`, `ir/irfacts` |
| `compatibility` | 1 | the verdict rule, the member table, each protocol's rules | `ir`, `ir/irdiff` |
| `engine` | 3 | `Engine.Diff`: two runs, one after the other, through the cache, then the comparison, triage and the run's verdict | as today |
| `engine/changelog` | 3 | the text, JSON and Markdown renderings | `ir`, `ir/irdiff`, `compatibility`, `engine/triage` |
| `cmd/morphic` | 4 | the commands | as today |

`ir/irdiff` states facts and never a verdict, so a second policy reads the same changes. There is
one already: surface verification's behavioral channel, which asks whether a deployed SDK keeps
working.

## Commands

```bash
morphic diff old.yaml new.yaml                                  # findings and exit code, for CI
morphic diff old.yaml new.yaml --format json                    # every record, versioned
morphic changelog old.yaml new.yaml                             # Markdown release notes
```

Both take the compile's flags and apply them to both revisions. `--fail-on` and the exit codes mean
what they mean for `compile`.

The changelog groups by operation group, breaking changes first. It writes a shared change once with
the operations it affects, and heads the section with the two `Document.Version` values.

An accepted break is a triage rule naming the code, the pointer, the old and new values, and a
reason. Naming the values keeps a rule from covering the next change at the same place. Once the
compared baseline moves, the rule matches nothing and is listed as unused, which is the decay
[architecture](architecture.md#4-diagnostics--provenance) chose over an expiry date.

## Source formats

A new format brings its compiler, and the comparison works on it. What differs is the wire identity
of a member and what a client selects, which are rules of `compatibility` keyed by the operation's
binding:

| Protocol | Rule | IR fact it reads |
|---|---|---|
| HTTP and JSON | a member is its wire name | `Property.WireName` |
| Protobuf | a field is its number, so a rename is compatible in binary and breaks JSON | `Property.WireID` |
| GraphQL | a client names the fields it reads, so removing even a nullable one breaks | `OperationBindings.GraphQL` |
| AsyncAPI | direction follows the message and not the method | `MessageBinding.Direction` |
| Erlang/OTP | a message is its tag | `OTPBinding.RequestTag` |

Two uses come with it that a comparison of one format's source cannot offer:

- **Across formats.** An API moved from OpenAPI to TypeSpec is compared by what both compile to.
- **Across versions in one document.** A format stating versions gives one document per version
  through the planned `version-slice` pass, and any two can be compared.

## Recorded decisions

| Record | What this design does with it |
|---|---|
| A comparison rests on the correlation key and never on an ID alone ([identity](ir/identity.md#across-revisions)) | followed for operations and for what no position reaches; types pair by position, which carries 2,783 pairs no key does |
| No similarity match ([open question 5](ir/open-questions.md)) | followed |
| Both revisions are compiled by one build, and a stored IR is no baseline ([consumers](ir/consumers.md#what-to-pin)) | followed: the baseline is a source |
| Whether a change breaks is policy ([prior art](prior-art.md)) | followed: `irdiff` states no verdict |
| The behavioral channel compares two documents ([surface verification](emitters/surface-verification.md)) | that comparison is `ir/irdiff`, and a target's severity reads its changes beside plan facts |
| Responses, error cases, contents and variants have no ID and no provenance (#2444, open) | needed first: a changed status or media type is otherwise located at its operation |

On acceptance, surface verification, the identity document, the architecture's package layout and
the CLI reference each change to say so, in the pull request that builds the part they describe.

## Tests

Each is a property of `Compare`, so a corpus tests it with no expected output to write:

| Oracle | Holds |
|---|---|
| identity | a document compared with itself has no change |
| inverse | the changes from A to B, reversed, are those from B to A, a set's effect inverted; it found two wrong rules in the prototype |
| order | a document compared with one of permuted declarations has no change |
| spelling | the two documents of each spelling case have no contract change |
| presence | the two documents of each presence case have at least one |
| effect | a JSON Schema validator judges the suite's instances under both schemas, and one that only the older accepts refutes `unchanged` and `widened` |
| member coverage | every member `internal/jsonshape` lists for `ir.Document` has a code or a stated reason for none, so a field added to the IR cannot go uncompared unseen |

The effect oracle matters most. It is the one check whose answer comes from outside Morphic.

## Slices

Each is reviewed before the next is built on it.

1. **#2444**, or its provenance half: a location for statuses, media types and variants.
2. **`ir/irdiff` for operations**: pairs, parameters, bindings, credentials, and the identity,
   inverse, order and member coverage oracles.
3. **`ir/irdiff` for types**: type pairs, the normal form, effects, and the spelling, presence and
   effect oracles.
4. **`compatibility`, `Engine.Diff` and `morphic diff`**, in text and JSON. This is the first
   release worth using in CI.
5. **`morphic changelog`**, and accepted breaks.
6. **Lines and Git revisions**: a pointer resolved to a line in the source, and a revision read from
   a Git tree with the files it references.

The behavioral channel reads `ir/irdiff` when surface verification is built (#2265).

## Limits

- A spec Morphic refuses cannot be compared, as with any tool that resolves references.
- What a policy infers can hide an edit. Stating `type: object` on a schema whose kind was already
  inferred compiles to the same type, and only `Provenance.Inferred` differs, which the comparison
  does not read. Compiling with `kind-inference=false` shows the edit.
- Two patterns are compared as text, so a changed one is `incomparable`.
- A server's URL is reported with an unknown effect: the IR says it moved, not whether the old one
  still answers.

## Lessons from oasdiff

Worth taking:

- **A published coverage map.** Every possible edit has a status and a reason. The member coverage
  oracle is that, derived from the IR's shape instead of 15,255 paths.
- **One finding for a shared schema.** Its documentation counts 164,769 properties reaching one
  schema from a single body of one public API.
- **A comment on an uncertain finding.** Each says what the tool could not tell.
- **A stable fingerprint per change**, which carries a review decision from one commit to the next.
  The JSON report needs one.
- **A deprecation honoured before removal.** The IR types the facts it needs, `Deprecation` and
  `Stability`.

Worth avoiding:

- **A rule per keyword, position and direction**: 826 rule IDs in the `checks changelog` listing.
- **Semantics behind flags.** `--flatten-allof`, `--auto-upgrade` and `--match-inline-refs` each
  decide whether the answer is right, and a user has to know to ask.
- **A hosted review page as the reading experience.** The changelog is a file.
