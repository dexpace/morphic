# Target options

A target's options are a typed Go struct of its own, decoded by its `Configure` into the generator
that runs under them ([the contract](emitter.md#a-target-is-configured-once)). The engine
configures every target a run needs before any of them generates, so a mistake in a configuration
is reported before anything is generated rather than discovered in the output. `raw` is the
target's configuration as one JSON object, which the engine reads from the project's configuration
([the project](project.md)). No options value crosses the contract: a generator reads what its own
`Configure` decoded.

Every versioned configuration is decoded by one function, in `emitters/options`: a target's
options, the project's configuration and the plan's policy ([plan
policy](../plan/policy.md#the-policy-is-data)). A configuration differs from another in its type
and its versions, which are data, and never in how `Decode` reads a version, a default or a
`null`. A runtime-policy layer, a hint layer and a user's type table state no version of their
own, and `DecodeLayer` reads each by the same strict rules, over the defaults its caller hands it,
refusing every `null` it decodes because a layer leaves out any member it does not set: a
runtime-policy layer's are those of the version the project's configuration states, and a hint
layer and a type table have none ([delivery](runtime-policy.md#delivery), [shaping
hints](shaping-hints.md), [type table](type-table.md)). It keeps a `null` inside a member held as
raw JSON, as a hint's `Extra` members are, for whatever decodes that member.

```go
package options

// Schema is a configuration's versions. Versions[i] is version i+1, and it holds one at least.
type Schema[T any] struct{ Versions []Version[T] }

type Version[T any] struct {
    Defaults T                                               // this version's defaults, in the
                                                             // current shape
    Migrate  func(members map[string]jsontext.Value) error   // the shape change from the version
                                                             // before, on the raw members; nil = none
}

// Decode reads raw, a JSON object stating "version", and returns the value in the current shape,
// the version it stated, and the upgrade report under upgradeCode.
func Decode[T any](schema Schema[T], raw []byte, upgradeCode string) (value T, version int, diagnostics []ir.Diagnostic, err error)

// DecodeLayer reads raw, a JSON object stating no version, over a copy of defaults, by Decode's
// rules but that it refuses every null it decodes. One inside a member held as raw JSON it keeps,
// for what decodes that member.
func DecodeLayer[T any](defaults T, raw []byte) (T, error)

// Canonical returns value in the one form a configuration is digested in (below).
func Canonical[T any](value T) (string, error)
```

- **Strict.** An unknown key, one in another case among them, a repeated key, a missing required
  field and an invalid value are an error, as a compiler's unknown setting is (architecture.md
  §2.1): a setting silently ignored leaves its author believing they configured something. A
  required field is the target's own to check, in `Configure`, since no type states which are. A
  fault is a Go error, the invocation's, and no diagnostic, worded for whoever wrote the
  configuration: the place by its JSON pointer, what is wrong there and the kind of value wanted.
  Malformed JSON, invalid UTF-8 and repeated keys are syntactic faults refused before decoding at
  the first invalid token read (wire order). For a valid JSON object (unique UTF-8 member names)
  with several decoding faults — unknown members, wrong types or disallowed nulls — it refuses the
  same one, the first in byte order of member name at every depth, whatever order its members are
  written in. A member held as raw JSON keeps its members' order and its numbers as the
  configuration writes them.
- **Versioned.** A configuration states the options `version` it was written against. One that
  states none is refused, and so is an absent configuration, because the version decides which
  defaults apply and that must not be guessed. A version newer than the target knows is refused: it
  was written for a later Morphic. Versions run from 1 with no gap.
- **`null` is a value only where a setting has none.** A member written `null`, at any depth, is
  refused unless its setting's type holds a value for none, a pointer in Go, as the plan's
  `FirstPage` does, where `null` turns the guess off ([plan
  policy](../plan/policy.md#a-page-walks-first-page)). Anywhere else, decoding one over a default
  would zero the default in silence (json/v2 in Go 1.27.3 reads `{"name": null}` over a default
  `name` as the empty string, and `{"rows": null}` as no table), and a configuration that means
  "the default" leaves the member out. The member's own type decides, read by the codec as it
  decodes, so no second reading of a configuration's names can disagree with the first. The
  pointer exception is `Decode`'s alone: a member a rule of its own decodes is refused what that
  rule refuses, and the type table's, a runtime-policy layer's and a hint layer's each refuse every
  `null`, a type-table row's `dependency` and a hint's `remount` among them
  ([type table](type-table.md), [delivery](runtime-policy.md#delivery), [shaping
  hints](shaping-hints.md)). A member held as raw JSON is refused where it is written `null`
  itself; a `null` inside it is kept, since the codec decodes nothing there and the type of
  whatever decodes the member decides.
- **Defaults belong to a version.** A target declares each optional setting's default per version,
  and `Decode` fills what a configuration leaves unset with the defaults of the version it states:
  it decodes over a copy of that version's `Defaults`, a map merged key by key and a struct member
  by member. A change that would alter what existing configurations generate is a new version whose
  defaults differ, so an existing configuration keeps generating what it did until its owner moves
  it. New configurations start at the current version. `Defaults` is a value and not a function, so
  of a schema only `Migrate`, which is logic by nature, is code.
- **Migrations change the shape, never a default.** A setting renamed, retyped or removed between
  versions has one pure migration per version step, applied in order to the raw configuration, so
  `Generate` sees only the current shape. A migration writes no default: those come from the stated
  version, so no migration can carry the wrong ones forward.
- **The upgrade report.** Decoding a configuration behind the current version reports, as info
  diagnostics (`ir.SeverityInfo`, `ir.NoSource`, since decoding reads no IR document) under
  `upgradeCode`, which a target gives as `emitters/<target>/outdated-options-version`, each setting
  it leaves unset whose default differs between its version and the current one, under the name the
  current shape gives it, so an owner sees what moving changes. The report is the difference of two
  decodes of one configuration: the migrated members over the stated version's `Defaults`, which is
  the value `Decode` returns, and again over the current version's. Both are encoded, and the two
  encodings are walked together with the migrated members, by these rules:
  - **A setting the configuration writes is never reported.** A place it writes a scalar, a list or
    a `null` at is set whole, with everything beneath it. One it writes an object at is set as far
    as that object's own members say, so a struct or a map written in part is reported for the rest.
  - **A struct is compared member by member.** Each encoding leaves out a struct's member at its
    zero, whatever its tag (`json.OmitZeroStructFields`), so a member one encoding alone holds
    differs, and a struct one version leaves whole at its zero draws nothing for the members the
    other leaves at theirs.
  - **An entry of a map, or what a pointer points to, that one version alone holds** is reported by
    each member it holds that is not at its zero, or once, as `{}` or its value, where it holds none:
    so each default entry added, changed or removed is reported, as `typemap.Diff` does for a type
    table.
  - **Anything else is compared whole**: a scalar, a list, and an object where the other version
    holds a value of another kind. A struct's member left a nil list or map differs from an empty
    one, but under `omitempty`, which writes neither. In a map, in a list or behind a pointer the two
    are written alike, and are alike.
  - **Raw JSON is compared as it stands**, an object member by member with its zeros, the order of an
    object's members aside.
  - **A type's `IsZero` says what its zero is as a struct's member**, or as what one points to, so two
    values it calls zero are alike there, and a struct holding nothing else is reported as `{}` where
    the other version leaves it at its zero. In a map or a list each is written, and they are
    compared.
  - **A type that encodes itself is compared as what it writes.** A member its encoder writes at its
    zero is reported where the other version leaves the type at its zero. One written as a scalar
    that a configuration sets in part, through an object, is reported whole, each version's value
    with that part in it.

  Each finding names the place's JSON pointer, past 64 characters quoted by its last 63 after an
  ellipsis, and what each version holds there. A default past 64 characters is quoted by at most 64,
  an ellipsis at each cut end among them, around the first place the two differ at, so no two that
  differ read alike. A version whose encoding holds nothing is reported as what that tells, "no
  default, or a false, zero or empty one". Naming which would take the codec's rules of struct
  layout, tags and custom encoders a second time, beside the codec, which alone reads the types here.
  The walk reads each encoding once and carries no more of a pointer to the members beneath it than
  a message quotes, so its cost grows with what the encodings hold, not with how deep they hold it.
  The report is sorted by pointer, compared segment by segment, each unescaped segment by its bytes:
  each setting's path in the current shape, a map's entries by key, so it reads alike on every run
  (INV7) though Go ranges over a map in no fixed order. A configuration at the current version
  reports nothing and is decoded once, and a value that does not encode is an error, never a report
  with a hole. The manifest ([write / integrate](../write-integrate.md)) records the stated version,
  `Configuration.Version`.
- **One canonical form.** `Configuration.Canonical` ([the
  contract](emitter.md#a-target-is-configured-once)) is the decoded value as `Canonical` writes it:
  RFC 8785's form with each integer's digits kept as written, which is the bytes
  `jsontext.Value.Canonicalize(jsontext.CanonicalizeRawInts(false))` accepts without an error and
  leaves unchanged — members sorted by name, no whitespace, each string in its shortest escaping,
  and `-0` written `0` — since it refuses invalid UTF-8 and a name twice. RFC 8785 alone writes
  every number as a double, and `Canonicalize` wrote `9007199254740993` as `9007199254740992` (Go
  1.27.3), so two configurations would digest alike. The IR's encoding, `json.Deterministic`, keeps
  a struct's members in the order Go declares them, which nothing reading the bytes alone can
  confirm. This form can be confirmed from the bytes: `Registry.Configure` refuses a `Canonical`
  that call refuses or would change, and a target reordering its options struct moves no digest.

T-77 holds these rules.

## Three kinds of versioned data

What an options version fixes is of three kinds, and `Defaults` holds only the first:

- **Settings**, and tables whose entries are independent of one another, are in `Defaults`. A naming
  table is one: an acronym a configuration adds joins the built-in ones, and one it respells
  replaces that entry ([naming](../refine/naming.md)). Merging key by key is the right rule for
  them.
- **A table whose entries are replaced whole** is never in `Defaults`. Decoded over defaults, a
  user's type-table row stating a `Type` alone kept the built-in row's `Codec` and `Imports`
  (json/v2, Go 1.27.3), a type beside another type's import. So the configuration holds the user's
  entries alone, and the target merges them over the stated version's built-in table by that
  table's own rule, as `typemap.Merge` replaces a row whole ([type table](type-table.md)). The
  upgrade report for such a table is the table's too: `typemap.Diff` lists the built-in rows that
  differ between the stated version and the current one and that the user's table does not
  replace.
- **A table no configuration replaces** is not in the options type at all: the reserved names, the
  characters an identifier cannot hold, the case tables, a limit. A target reads each from its own
  table of the stated version.

A golden test per version pins all three: it decodes a configuration that states only that
version, and holds every default it fills and every fixed table the version reads, so a default or
a table changed in place fails a test rather than reaching existing SDKs.

## What a target's options hold

Per-target heuristics live here too, beside the target's other choices, rather than in the plan: the
type-table rows that give an unbounded number a width ([type table](type-table.md)), and the naming
tables ([naming](../refine/naming.md)) — the acronyms, the character names that give words to a name
with none, the leading words an identifier takes that would begin with what its role cannot, and the
length cap on a name a path holds. Which characters an identifier cannot hold is a table of the
options version as well, but one the target's toolchain fixes, so no configuration replaces it, and
so are the letter case and the character categories casing reads, a named Unicode version's and
never those of the Go release that builds Morphic. The path fold, which names are compared by too,
is `pathfold`'s and reads the building release's tables, which fold every assigned character alike
([emit rules](../emit/rules.md)). The target-AST nodes a default shapes carry `Inferred` provenance
([target AST](../refine/target-ast.md)), as INV6 requires. How a failure reaches its caller is a
setting here as well ([failures](../operations/errors.md#how-a-failure-reaches-its-caller)).

## The options every SDK target has

Each SDK target decodes these beside its own, under one key and one meaning, so an owner of three
SDKs writes a choice alike in each. A target's own are in its overview
([Go](../targets/go/overview.md#options), [TypeScript](../targets/typescript/overview.md#options),
[Kotlin](../targets/kotlin/overview.md#options)).

| Key | Holds | Default |
|---|---|---|
| `version` | the options version ([above](#target-options)) | required |
| `splitByGroup` | whether each top-level group is a unit ([output units](../refine/output-units.md)) | `false` |
| `partition` | a source document's path to the unit its types go to ([output units](../refine/output-units.md)) | none |
| `types` | the user's rows of the [type table](type-table.md) | none |
| `acronyms` | a word to its spelling, over the version's own ([naming](../refine/naming.md)) | the version's |
| `characterNames` | a character to the words that name it, over the version's own ([naming](../refine/naming.md)) | the version's |
| `leadingWords` | a role to the word a name takes that could not begin an identifier of it ([naming](../refine/naming.md)) | the version's |
| `nameLengthLimit` | the bytes a name a path holds may take ([naming](../refine/naming.md#a-name-too-long-for-a-path-is-shortened)) | the version's |

The parameter-passing shape ([request shaping](../refine/requests.md)) is a target's choice as well
and has no key: each target builds one, and a key comes with a second.
