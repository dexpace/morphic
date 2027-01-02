# Naming and casing

Identifier rendering is owned **exclusively** by refine. What every target shares of it is package
`emitters/ident`: functions over data a target states. The package holds the rules two targets
must agree on, where a word ends, how a break is marked, which of two names takes a suffix, and
holds no target's choices. A target states its choices as data: for each role a convention and
what the role cannot begin with or hold, for each scope a comparison and the names it reserves, and
its tables. The tables — the acronyms, the character names and the leading words below — are
heuristics whose every change renames identifiers, so each is a default of the target's options
version, under the entries a configuration gives it, merged key by key ([target
options](../contract/options.md#three-kinds-of-versioned-data)). They are not an `Input`
field, for the reason the type table is not: each is one target's
([type table](../contract/type-table.md)).

```go
package ident

// CaseTables holds the simple upper-case mapping and the categories of one Unicode version.
type CaseTables struct{ /* built by UnicodeCaseTables; the zero CaseTables is no tables */ }

func UnicodeCaseTables(unicodeVersion string) (CaseTables, error) // "17.0.0" alone
func (tables CaseTables) ToUpper(character rune) rune
func (tables CaseTables) Is(category Category, character rune) bool

type Category uint8 // UpperCaseLetter (Lu) | Letter (L) | Digit (Nd) | Mark (M)

// RuneSet is the characters of some categories and of some ranges.
type RuneSet struct{ /* built by NewRuneSet, its ranges sorted and merged */ }
type RuneRange struct{ First, Last rune } // inclusive

func NewRuneSet(categories []Category, ranges []RuneRange) (RuneSet, error)
func (set RuneSet) Contains(tables CaseTables, character rune) bool

// CharacterNames maps a character sequence to its words, as one lower_snake string.
type CharacterNames map[string]string

func CharacterNamesVersion1() CharacterNames // the table below

// Tables are what rendering reads beside the words: the acronyms, the character names and the
// case tables, checked once.
type Tables struct{ /* built by NewTables */ }

func NewTables(acronyms map[string]string, characterNames CharacterNames, caseTables CaseTables) (Tables, error)

type Word struct {
    Canonical string // one word of Naming.Canonical: the boundaries, never re-derived
    Source    string // that word as Naming.Source spells it, letter case kept; "" when it has none
}

// Name is what a target renders an entity's identifiers from.
type Name struct {
    Neutral  string      // Canonical, else Hint, else Source, an owner path's joined: what
                         // tells two names apart
    Inferred ir.Inferred // "character-names" where the words are its characters' names
    Words    []Word
    FromHint bool        // the words are the IR's hint or an owner path, a name no source declared
}

// FromIR is the one reading of a Naming every target uses.
func FromIR(name ir.Naming, tables Tables) (Name, error)

// FromOwnerPath is the name of an anonymous type, given by its owner path (below).
func FromOwnerPath(path []ir.Naming, tables Tables) (Name, error)

// Extended adds the words a declaration adds to its type's name (ProjectedShape.NameSuffix).
func (name Name) Extended(words []string) (Name, error)

// Convention is how a role cases and joins a name's words.
type Convention struct {
    Separator          string   // "" or "_"
    First, Rest        WordCase // Lower | Upper | Capital: the first word's case, and every other's
    PreserveSourceCase bool     // read a word's source spelling for its letter case
}

// Role is the data a target states for one identifier role: a type, a field, a method, a
// constant, a parameter. A package's name is a path segment (RenderPathSegment, below).
type Role struct {
    Convention    Convention
    LeadingWord   string    // the word before an identifier that would begin with what Start
                            // refuses (below)
    Unwritable    RuneSet   // what an identifier of the role cannot hold as it is (below)
    MaxPathBytes  ByteLimit // the bytes of UTF-8 a name written into a path may take; the zero
                            // ByteLimit is a role written into no path
    Start         StartRule // NoDigitOrMark | UpperCaseLetterOnly
    WrittenByName bool      // write each such character by its name; else keep it, for the
                            // target to quote
}

func (role Role) Validate(tables Tables) error
func NewByteLimit(bytes int) (ByteLimit, error) // 16 at least: one character written by its name, "_" and a hash

// Rendered is a name rendered for a role.
type Rendered struct {
    Identifier   string      // bare: never quoted
    Unshortened  string      // the identifier as written before the byte limit; Resolve leaves it
    Inferred     ir.Inferred // leading-word, acronyms, character-names, shortened, in order
    NeedsQuoting bool        // it keeps a character Role.Unwritable holds
    Suffixed     bool        // Resolve gave Identifier a collision suffix
}

// Render composes the name's words under the role's convention, after prefix where it is not
// "": an owner's identifier the role composes the name after, as Go's enum constant begins with
// its enum's name. A non-empty prefix takes the first position, so every word takes Rest and the
// break between the prefix and the first word follows the same rules as any other. It then leads,
// writes by name and shortens, in that order, and reads last whether the identifier it returns
// holds a character the role cannot.
func Render(prefix string, name Name, role Role, tables Tables) (Rendered, error)

// PathRole is the data a target states for a name it writes as a path segment.
type PathRole struct {
    LeadingWord string    // "" leads nothing, as Go's file names take none
    MaxBytes    ByteLimit
}

func (role PathRole) Validate(tables Tables) error

// RenderPathSegment renders a name as a path segment names it (below). NeedsQuoting is always false.
func RenderPathSegment(name Name, role PathRole, tables Tables) (Rendered, error)

// ReservedPolicy is how a scope handles a rendered name that it reserves.
type ReservedPolicy uint8 // EscapeUnderscore | SuffixNumeric

// Scope is one scope's rules as data: how its names compare, Exact or Folded, the names it
// reserves, and what a reserved name takes.
type Scope struct{ /* built by NewScope, so its reserved names are held as it compares them */ }

func NewScope(comparison Comparison, reserved []string, policy ReservedPolicy) (Scope, error)
func (scope Scope) IsReserved(name string) bool

// Member is one name to resolve in a scope.
type Member struct {
    ID       string   // the entity's ID, or the key of a symbol derived from one
    Rendered Rendered // its identifier, bare; its Inferred and Suffixed order it (below)
    Name     Name     // its Neutral tells a collision; FromHint and Inferred order it (below)
    Rank     int      // members are named by rank, then as rule 2 says (below)
}

// Collision is a member that took a suffix because it met another of a different neutral name.
type Collision struct {
    RenamedSymbol, ExistingSymbol string
    Renamed, Existing              Member
}

// Resolve names every member of one scope. symbols holds each member's Rendered with Identifier
// its symbol, which a member of a second scope takes; collisions is sorted by the renamed member's ID.
func Resolve(scope Scope, tables Tables, members []Member) (symbols map[string]Rendered, collisions []Collision, err error)

const CodeCollision = "emitters/ident/collision"

// CollisionDiagnostic is the warning a target reports for a collision.
func CollisionDiagnostic(collision Collision, at, existing ir.Provenance) ir.Diagnostic
```

- **Everything a target states is data.** A role, a convention, a scope and a table are values, so
  two targets differ by what they hand the package and never by a function it calls back. A naming
  function frozen in the shared layer, which no target could swap, is the failure the evidence
  records ([reference learnings](../../reference-learnings.md)), and a `Policy` interface each
  target implemented, which was here before, left the rules two targets must agree on to code
  each wrote.
- **Nothing is accepted in silence, and a configuration's mistake is found before generating.** A
  target checks what it states once, in its `Configure` ([target options](../contract/options.md)):
  `NewTables` refuses an acronym whose key is not one word in the IR's neutral form, or whose entry
  does more than respell its word's letter case (`ID` for `id`, `iOS` for `ios` and `IDs` for `ids`
  pass; `I D` and `ident` for `id` do not), a character-name key that is empty, not valid UTF-8 or
  holds a word character (no name taking characters' names holds one), a character-name entry that
  is not words in the neutral form, as a hint is (`less_than` passes; `less than` and `LessThan` do
  not), and the zero `CaseTables`; `Role.Validate` refuses a convention that leaves a break between
  two words unmarked, one joining them with `""` whose `Rest` is not `Capital` or whose `First` is
  `Upper` (`ABC` and `Def` make `ABCDef`), a case, separator or start rule outside its vocabulary, a
  `LeadingWord` that is not one word in the neutral form or, cased as the role's first word, fails
  `Start`, a role whose `First` is `Lower` beside a `Start` of `UpperCaseLetterOnly`, which no
  leading word could satisfy, one writing by name an upper-case letter under `UpperCaseLetterOnly`,
  which would begin an identifier with `u`, a role whose `Unwritable` holds `_` or an ASCII digit,
  which an escape and a suffix write after it renders, whatever it does with such a character, and
  one writing by name whose `Unwritable` holds `u` or an ASCII hex letter, which a character's name
  and a hash write; `PathRole.Validate` a non-empty leading word that is not one such word or that,
  folded, begins with a digit or a mark; `NewRuneSet` a category outside the four or a range outside
  Unicode or ending before it starts; `NewByteLimit` a byte limit under 16; and `NewScope` a
  comparison or a policy outside the two each has, or an empty reserved name. `Render` and
  `RenderPathSegment` check their role again, and refuse a name they cannot render: no words, a word
  holding a character that is no word character or that lower-casing changes, a spelling holding a
  character that is no word character or that is no spelling of its word, or a non-empty `prefix`
  that is no UTF-8, holds a character that is neither a word character nor `_`, or fails the role's
  `Start`, being an identifier its owner's role rendered, which takes no leading word. `FromIR`
  refuses a `Naming` with no channel, or a `Source` holding a word character with no words beside
  it, which the grammar would have derived. `Resolve` refuses a list it cannot name: an empty ID or
  one ID twice, found before an empty rendered name or neutral name, so a list with two faults draws
  one error whatever order its members arrive in. The leading word is checked as it is written, so
  version 1's `field` passes as Go's `Field`.
- **The case tables are data too.** `CaseTables` holds the upper-case mapping and the categories of
  one Unicode version, read from data in the package and never from the `unicode` package of the Go
  release that builds Morphic ([below](#a-character-a-target-cannot-write-is-written-by-its-name)),
  and a `RuneSet` is categories and ranges. Letter case is the letters': `Render` upper-cases a
  character only where the tables put it in `Letter`, so U+0345, the one mark Unicode upper-cases
  (to `Ι`), stays a mark, and a word beginning with it takes a leading word as one beginning with
  any mark does (below). `RenderPathSegment` reads a name after the path fold, which makes U+0345
  the letter `ι`, so U+0345 and `x` take no leading word and are the segment `ιx` is, `u03b9x`. A
  version's tables may be no newer than the Unicode of the Go release `go.mod` requires, since the
  path fold reads that release's tables ([emit rules](../emit/rules.md)) and folds a capital a newer
  Unicode added apart from its letter: holding a newer version raises that floor
  ([T-54](../testing/mandatory-tests.md)). A `ByteLimit` is built from a byte count of 16 or more,
  the room one character written by its name, an underscore and a hash take.
- **A target calls `Resolve` once per scope**, in its own order, which is how Go settles the names
  its files give their imports between two passes ([the refine layer](pipeline.md)) and how
  Multiplatform resolves the Objective-C namespace as a second scope: a member of the second scope
  takes the `Rendered` the first returned for it, so a name the first gave a suffix is ordered as
  one (rule 2, below).

The `Ident` on every AST node starts as the neutral `Naming.Canonical` word sequence, or an
anonymous type's [owner path](#anonymous-type-names) — a *word sequence, not an identifier*.
`Canonical` holds those words as one lower_snake string, and
`ident.FromIR` splits them on `_`, the one separator its grammar admits
([naming](../../ir/naming.md)), for `Render` to compose each beside its source spelling (below).
`RenderCasing` is the only step that cases it; because the IR stores the pre-split neutral words,
there is no lossy runtime re-splitting of a cased string (oagen's `splitWords` counterexample).
`EscapeReservedWords` runs after casing and **never touches `WireName`/`WireID`** — struct tags are
built from the wire channel, so wire correctness never depends on the rendered identifier
([T-4](../testing/mandatory-tests.md)). Collisions are resolved deterministically by
`ident.Resolve`, which keys each member by its IR ID, and against the names the prior generation
shipped, so adding one endpoint never renames an existing method (the oagen collision-cascade
counterexample; INV3; [collisions](#collisions-and-the-names-a-generation-shipped)). Those a target
may meet, neutral names one scope shares and, in a scope a first target joins or folds, names whose
words differ only where they break, the `names` pass reports to the document's author
([naming](../../ir/naming.md#names-one-scope-shares)), and resolving them stays here. An anonymous
type is named by its owner path ([anonymous type names](#anonymous-type-names)). Per-service
presentation renames (`Service.Renames`) change how a shape is presented in a service without
changing its `TypeID` or its own `Naming`. Enum members are keyed by `EnumMember.ID`, which is
derived from the value a member holds, so two members whose names render alike are two entries to
disambiguate, and reordering members of distinct values renames none.

## Anonymous type names

A target that declares an anonymous type names it by its [owner
path](../../ir/derived-facts.md#owner-paths), `irfacts.Index.OwnerPath`. The enum a component
`Zone`'s member `plan` holds is `ZonePlan`, and a body written inline in the response of `getZone` is
`GetZoneResponse`. `ident.FromOwnerPath` reads each of the path's names as `FromIR` reads one, and
joins their words. It marks the name as a hint's (`Name.FromHint`), since the source declares no such
name, and the [collision rules](#collisions-and-the-names-a-generation-shipped) order it as one. A
type with no owner path, which no declaration holds, is named from its `Hint` by `FromIR`.

A target always takes the whole path. Taking only as much as tells two types apart was weighed: its
names are shorter, and a type added elsewhere lengthens one that stood alone, so an edit would
rename types it does not touch. The hint alone, the rule before this one, gave 21,448 of the golden
spec's 29,549 models, enums and unions a numeric suffix, and an operation added to it, a `GET` of
`/accounts/{account_id}/aaa_brand_new` with its body inline, renamed 8,447 of them, where owner
paths give 52 a suffix and the operation renames none (spec @490dda2e, compiled by morphic
@3afbe988, each name its words joined in PascalCase and resolved by `Resolve` in one scope). A path
is as long as its type is deep, 12 names at most on that spec, so naming every type of a chain of
anonymous types costs the square of its length.

A schema's `title` is its compiler's hint ([`title-names`](../../cli.md#inference-and-naming)), so
it names a type only where a hint does: at a union's branch, and where the type's path is its own
hint or it has none. A word is never made singular, `errors_item` staying so, as that is a heuristic
of one language.

An operation's method, a response and a union's variant keep the names they have. A name a target
derives from two others, as Go names a union's wrapper by the union and its variant, has the words of
the variant's own type where that type is anonymous, so the wrapper needs a word of its own. Kotlin
nests its wrapper, and only the Objective-C export of Multiplatform joins the two names
([Swift](../targets/kotlin/swift.md)). No word is chosen yet: it is the first target with unions to
settle (GitHub #2653).

The owner path's words are no heuristic a target's options hold: every target shares them, and a
change to one renames symbols in each, as a change to the [word
grammar](../../ir/naming.md#the-word-grammar) does. The `TestOwnerPath` tests of `ir/irfacts` hold
them, those of each position in a golden file. No version records such a change: no document holds
them, so `IRVersion` does not, and no target has shipped a name yet. The first that does settles
where it is recorded.

## Collisions, and the names a generation shipped

Names that render alike in one scope collide, and `ident.Resolve` tells them apart. Keying by ID
and
being deterministic are both needed and neither is enough: no rule reading only the current document
can tell which of two colliding operations shipped first, so any such rule can rename the incumbent
when a newcomer joins. A renamer that renames every member of a collision from its own identity is
deterministic and order-independent, and still renames `get` to `zonesGetZone` the day
`zonesGetZoneSettings` joins its group, a breaking SDK change. Only the prior generation knows the
incumbent, so the prior manifest ([write /
integrate](../write-integrate.md#what-the-manifest-records)) is an input to the rule. An entity's
prior entry is the one under its ID or, where its ID is new, the one entity entry recording its
correlation key under an ID the document no longer has, where exactly one does and no other new
entity has that key, since a guess between two entries could hand one entity another's name. A
symbol derived from an entity takes the entry derived the same way from its entity's, since it
records the entity's key, so matching it by key alone would find the entity's entry beside its
own. An entity with no correlation key, or whose
entry has none, has no prior entry, so rule 2 names it as on a first generation and nothing that
follows an entity by its prior entry follows it: its ID alone is what #678 shows can name another
entity, and two keyless entities would otherwise be taken for one. Taking two revisions' entities
for one because their keys agree is inferred, not declared, so the engine takes an option turning it
off (INV6). Every generation is then named as a first one, and the engine reports that once as a
warning where a prior manifest is given, since names it shipped may change. A prior manifest whose
`CorrelationVersion` is not the running build's `irfacts.CorrelationVersion` is read the same way, its keys
coming from another derivation and agreeing with none ([correlation
keys](../../ir/derived-facts.md#correlation-keys)).

1. **A shipped name keeps its symbol.** An entity or symbol whose prior entry has the same
   correlation key, scope and `BaseSymbol` takes the entry's `Symbol` again, a suffix it was given
   included, unless the scope now reserves it. Two such symbols were apart in that scope in the
   prior generation and stay apart. The scope, not the unit, is what is compared: by default every
   group's client is in the root unit, so an operation moved to another group would otherwise keep
   `get` beside the `get` that group's client already shipped.
2. **Every other member, rank by rank**, ranks ascending, each rank in two passes: the first gives
   each member its rendered name, escaped where its scope escapes a reserved name ([reserved
   names](reserved-names.md)), where nothing in the scope holds it and the scope does not reserve
   it, and only then the second gives each other member that name with the lowest numeric suffix,
   `2` up, that nothing holds and the scope does not reserve: a suffix can make a reserved name, as
   `com2` is a Windows device name the units of Go and Kotlin and the entries of TypeScript reserve
   ([Go](../targets/go/naming.md#reserved-names),
   [TypeScript](../targets/typescript/naming.md#reserved-names),
   [Kotlin](../targets/kotlin/naming.md#reserved-names)). Each pass reads the rank's members the
   source declared before those named from a hint (`Name.FromHint`) and, of each, those whose
   identifier is neither inferred nor suffixed before the others, one a leading word begins, an
   acronym cased, its characters' names give or its cap cut (`Name.Inferred`, `Rendered.Inferred`),
   or one an earlier scope suffixed (`Rendered.Suffixed`), and then by ID, whatever order the
   members arrive in. So a member keeps a name nothing else of its rank renders, and the source's
   own spelling keeps its name against a heuristic's: of IDs `a: Get`, `b: Get` and `c: Get2`, one
   pass in ID order would give the duplicate `b` the name `Get2`, reading as the operation named
   `get2`, and that operation, which met nothing, `Get2_2`; two passes give `Get`, `Get3` and
   `Get2`. A property `1000`, `Field1000` by its leading word, likewise yields to one spelled
   `field_1000`, though digits sort before letters, and an anonymous type, whose ID sorts before
   every declared type's, to the component its hint repeats: on the golden spec ID order alone gave
   9 declared types a suffix so, `components/schemas/rulesets_Rule` becoming `RulesetsRule2` beside
   a request body's anonymous `RulesetsRule` (spec @bc71a698, morphic @314609900). A declared name a
   heuristic shaped is the source's still, and yields to no hint: with a hint ordered among the
   inferred, adding the acronym `url` renamed the golden spec's component
   `url-normalization_UrlNormalization` to `URLNormalizationURLNormalization2`, the anonymous body
   of a response of that name taking its own (spec @5b7e5e40, morphic @dafb5a08). The suffix follows
   `_` after a name ending in a digit or a mark, in every scope, since the grammar reads a digit
   after either as the same word and `Resolve` reads no role, as a camel or Pascal role sets two
   digit words apart ([a break letter case cannot
   mark](#a-break-letter-case-cannot-mark-takes-an-underscore)), so a second `V12` is `V12_2` and a
   second `café` spelled with U+0301 `café_2`, and what a digit and a mark are the tables say, never
   the building release. A member's rank is its target's to give. The declaration a visibility shape
   adds to a type ranks after every type's own in its scope
   ([plan.Type](../plan/types.md#the-declaration-a-shape-takes)), as does one a target derives, a
   base's own shape, a variant a model is composed over, a client, a request type or a headers type,
   so among the names this rule gives, one the plan derives never takes one the source gives, though
   its key sorts first: a rank's names depend on no member of a later rank. A shape's name rule 1
   keeps is kept like any other, against a source name added since. On a later revision a new member
   of a rank can still move a name of it: a suffixed one (`b`'s `Get2` to `Get3` when `get2` is
   added), and the name of a member the source did not declare or a heuristic shaped (an anonymous
   type's `RulesetsRule` to `RulesetsRule2` when the component it repeats is added), where one pass
   would move only the newcomer; keeping a shipped name is rule 1's, which comes first.

`Resolve` is rule 2 until the manifest holds entities: the name a generation shipped reaches it as
a member's `Shipped`, a plain value the target fills from the prior manifest, which joins `Member`
with them (M4), so `ident` never reads a manifest and rule 1 arrives with no change to a caller.

The lowest suffix is found without searching from `2` for each member. `Resolve` keeps, for each
name as its scope compares it and the separator its suffix takes, the next suffix to try, and gives
the symbols the search would: the names a scope holds only grow while it is resolved, so a suffix
once found held, reserved or taken stays so. Names sharing one name by the thousand are real input.
`k` members sharing a name make `k(k-1)/2` probes searched from `2` and `k-1` with the counter,
which over the golden spec's 30,773 model, enum, union and scalar types, taken as one scope by their
neutral names, the largest group 3,432 types, is 10,263,929 probes against 20,797 (spec @68d5d773,
morphic @9be567bdb). That counts an anonymous type by its hint. By its [owner
path](#anonymous-type-names) the largest group is 8 models, enums or unions (spec @490dda2e,
compiled by morphic @3afbe988), and a document can still name thousands alike, as by components whose
names differ in punctuation alone:

```bash
morphic compile openapi.json -o ir.json   # exits 1 on the spec's errors and still writes
jq -c '[.types[] | select(.kind=="model" or .kind=="enum" or .kind=="union" or .kind=="scalar")
        | (.name.canonical // .name.hint // "")] | group_by(.) | map(length)
       | {types: add, largest: max, from_2: (map(. * (. - 1) / 2) | add),
          counter: (map(. - 1) | add)}' ir.json
```

In a scope whose names a target writes as paths, a directory's, a file's or a JVM class file's, two
names that fold alike collide too. A file system that ignores case, as macOS's and Windows' do by
default, makes them one path: on macOS, Kotlin 2.4.0 wrote classes `Setup` and `SetUp` of one
package to a single `p/Setup.class`, and the program then failed to load it (`NoClassDefFoundError:
p/Setup (wrong name: p/SetUp)`), as it did classes `Straße` and `Strasse` (`wrong name: p/Strasse`).
Such a scope compares names case-folded, by the fold the engine compares artifact paths by ([the
path fold](../emit/rules.md)), in both rules: a name held, shipped or reserved there meets every
name that folds as it does, and a suffix is chosen against them so, while a name that folds as a
reserved one takes the escape, as one equal to it does ([reserved names](reserved-names.md)). This
holds for a reserved name that is no path too, such as a name Kotlin imports by default, since one
comparison per scope is the simpler rule and errs toward an escaped name rather than a lost file. A
target compares each scope one way whatever the spec says, so two symbols rule 1 keeps were apart
under the comparison they shipped under. The units' scope is one ([output units](output-units.md)),
and each target names its others ([Go](../targets/go/naming.md#file-names),
[TypeScript](../targets/typescript/naming.md#files-and-entries),
[Kotlin](../targets/kotlin/naming.md#reserved-names), [docs](../docs-and-mock.md#routes-and-links)).
A target that can write two such names to one path, as Go writes two declarations to one file,
compares that scope's names as they are. The engine's refusal of two paths that fold alike is the
backstop rather than the rule, since a refusal would fail a run on a valid spec. Such a pair draws
`pass/name-collision` where the `names` pass compares words joined, and elsewhere only where the two
share their neutral words ([naming](../../ir/naming.md#names-one-scope-shares)).

A target renders more than a name's words, so two names whose words differ can still render alike in
one scope: an acronym or a source spelling upper-cases more of a word than its first character ([the
source spelling](#the-source-spelling-for-letter-case-only)), upper-casing gives two letters one
capital, as it does `ı` and `i` and each of the 22 letters Go 1.27.3 upper-cases to another's
capital, and a leading word or a character's name adds words (below). The `names` pass compares
words, so it reports such a pair only where it compares them joined. `Resolve` returns, as a
`Collision` carrying both members and the symbol each was given, each name it gives a suffix in the
second pass because another holds its rendered identifier, or in a scope compared folded one that
folds as it does, as `Strasse` does beside `Straße`, where the two names' neutral names differ, or,
for two with no words, their spellings do. The target reports each as a warning
`emitters/ident/collision` (`ident.CollisionDiagnostic`, placed at the member and naming the other
as related), naming both entities, the identifier each rendered to and the one each was given, so a
scope of `n` names draws fewer than `n` ([T-39](../testing/mandatory-tests.md)). The code is the
shared package's, which a target relays
([codes](../contract/emitter.md#the-codes-a-target-reports)). So a target keeps names of different
words apart or says where it did not, under every table a configuration gives it. In a scope the
pass compares joined, both can report one pair: the pass's warning says the two may meet on some
target, and this one that they met on this target, and which took the suffix.

A name a target resolves in a second scope is an entry of its own, keyed as a symbol derived from
the entity is ([write / integrate](../write-integrate.md)): on Multiplatform, a declaration's
Objective-C name, resolved in the namespace every unit shares ([Swift](../targets/kotlin/swift.md)),
which Swift callers depend on as Kotlin callers depend on its Kotlin name.

Only the choice is pinned, never the name: an entity whose own rendered name changed, as a renamed
`operationId` does, gets a new `BaseSymbol`, so rule 1 does not hold for it and it is named afresh.
An ID alone pins nothing, since an ID built from an array index can name another entity in the next
revision (#678): the correlation key must agree too. On a first generation, or one run without its
prior manifest, rule 2 decides alone; its order is independent of declaration order, so the
two-order oracle holds it. What the promise rests on is stated with it: a name stays only while its
entity's correlation key survives the revision, under its ID or in place of it. An ID derived from a
pointer changes when the pointer does ([across revisions](../../ir/identity.md#across-revisions)),
and the key carries it across where the key's own source holds, as an operation's route does when a
path variable is renamed ([correlation keys](../../ir/derived-facts.md#correlation-keys)).

The prior manifest is an input like any other, so a generation is still a pure function of its
inputs ([contract rules](../contract/emitter.md#contract-rules-the-type-system-and-tests-enforce)).

## A name is rendered bare and quoted last

`Render` and `Resolve` hold every identifier bare. A target whose language quotes a name, as
Kotlin's backticks do around a hard keyword or a character its lexer refuses, quotes as its last
step, after collisions are resolved: `Rendered.NeedsQuoting` says which names hold such a
character, and no symbol `Resolve` returns holds a quote. So a reserved name's escape and a
collision's suffix land inside the quotes, a second `café` spelled with U+0301 being
`` `café_2` `` and never `` `café`_2 ``, and two names are compared as the language compares them,
without the quotes that are no part of either.

## The source spelling, for letter case only

`Render` composes each canonical word beside the spelling the source gave it.
[naming](../../ir/naming.md) derives `Canonical` from `Source` by one grammar, which lives in `ir`
(`ir.CanonicalWords`), and `irverify` holds every `Naming` that has a `Source` to it
(`ir/naming-not-derived`). `ident.FromIR` takes the spellings from that same grammar. `ir` has one
reading of a name into its words as written, and `CanonicalWords` is their lowercased join;
`ir.SourceWords`, its sibling, returns those words, so each spelling aligns with its canonical word
and no emitter carries a second copy of the grammar. A name with no `Source` — one built from a hint
— has no spellings, and neither has a `Naming` the grammar does not derive, which `FromIR` leaves
unspelled rather than guess, and `Render` refuses a spelling that holds a character that is no word
character or that is no spelling of its word (`ir.HasCanonicalWords` of the two, which passes over
what separates words), so a `Name` a target builds itself writes nothing its words do not hold. A
convention may read a spelling (`PreserveSourceCase`) to recover the letter case of a word whose
boundaries the canonical form already fixes: `iOSVersion` is `i_os_version` and `HTTPServer2FA` is
`http_server_2_fa`, and the spellings `i`, `OS`, `Version` and `HTTP`, `Server`, `2`, `FA` let such
a role render `IOSVersion` and `HTTPServer2FA`, where casing the words gives `IOsVersion` and
`HttpServer2Fa` and an acronym table would have to capitalize `os` and `fa` in every name. It never
reads one to find a boundary — the words are fixed before any spelling is read — so the rule against
re-splitting a cased string holds. Ignoring the spellings is conforming, and the acronym table
applies either way. The table and a spelling are read in a `Capital` position alone: there a word
the table holds is written as its entry says, whatever its spelling, one it lacks as the source
spells it, its first character upper-cased, where the convention reads spellings, and any other
cased. A `Lower` or an `Upper` position gives the canonical word that case and reads neither, so a
camel role's first word stays lower: `id_token` under an acronym `ID` is `idToken`. A word an
acronym's entry writes is a heuristic's, the table being a default of the target's options version,
so the node it names carries `Inferred` provenance, `acronyms` (INV6), and its name yields in rule 2
to one the source spells ([collisions](#collisions-and-the-names-a-generation-shipped)).

An acronym or a spelling can make two names meet: `iOSVersion` and `IOSVersion`, of words
`i_os_version` and `ios_version`, both render `IOSVersion` once their spellings are read, and
`user_id` under an acronym `ID` renders `UserID`, as `user_i_d` does with none. `Resolve` tells
such a pair apart and the target reports it
([collisions](#collisions-and-the-names-a-generation-shipped)).
Reading a spelling or an acronym only where the identifier, read back by the grammar, gives the
name's words, or writing `_` where it would not, keeps every pair apart unreported, at a cost real
names show: of the 106,743 names with words that the golden spec's source spells in its declared
types and its lists of properties, members, parameters, operations and groups, 70 more having a
source and no words, 6,292 read back as other words once spelled, such as `Secondary DNS (ACL)`'s
`SecondaryDNSACL` and `SSL/TLS Mode Recommendation`'s `SSLTLSModeRecommendation`, while no two names
of one of those lists render alike either way (spec @bc6fad24, morphic @fa253fe19). A name is
spelled here as a Pascal role composes it: each word of `Canonical` as `Source` writes it, its first
character upper-cased, with `_` before a word letter case cannot mark
([below](#a-break-letter-case-cannot-mark-takes-an-underscore)), and it reads back as other words
where `ir.CanonicalWords` of that identifier is not its `Canonical`; with no `_` written, 6,650 do.
Either rule would rewrite one spelled name in seventeen, or with no `_` written one in sixteen, to
part pairs the spec does not hold. Writing `_` only in a name that met another, `UserI_D` beside
`UserID`, was not taken either: a shipped name keeps its symbol
([collisions](#collisions-and-the-names-a-generation-shipped)), so only a newcomer could take it,
and only where the newcomer is the one misread, which leaves the number for every other pair.
Comparing names in the `names` pass as an acronym table and spellings render them was not taken
either, since a configuration replaces the table and the pass serves every target.

## A name with no words takes its characters' names

A `Source` with no word character in it — an enum value `>=`, an `operationId` `***`, a property
`<` — has neither `Canonical` nor `Hint` ([naming](../../ir/naming.md)), and still needs an
identifier, wherever it is written. `ident.FromIR` names it: from each position, the longest
sequence the character-name table holds becomes that entry's words, and at a position where no
entry matches, as at `<` in a table holding only `<=`, the character becomes one word, `u` and its
code point in lowercase hex, four digits at least (`u2192` for `→`, `u00a7` for `§`), a byte that is
no UTF-8 read as U+FFFD (`ufffd`). The words have no source spelling, so they are cased as a hint's
are, and the node they name carries `Inferred` provenance, `character-names` (INV6), which `FromIR`
sets on the `Name` and `Render` carries into the identifier's. The words read nothing but the
name, as `EnumMember.ID` reads nothing but the value, so reordering an enum renames none of its
members. Two names that meet — `=` and `==` are both `equal` — are `Resolve`'s, like any other
collision.

The table is one of the naming tables, so a configuration may replace any entry of it, and a
target's is a default of its options version ([target options](../contract/options.md)). The first
targets share version 1's, in which a sequence is named by what it means where it has one meaning,
and each other character by its own name:

```text
<=  less_than_or_equal      >=  greater_than_or_equal   !=  not_equal       ==  equal
<   less_than               >   greater_than            =   equal           !   exclamation_mark
*   asterisk                +   plus                    -   minus           /   slash
\   backslash               %   percent                 &   ampersand       |   pipe
^   caret                   ~   tilde                   @   at              #   hash
$   dollar                  ?   question_mark           .   period          ,   comma
:   colon                   ;   semicolon               _   underscore      '   apostrophe
"   quotation_mark          `   backtick                (   left_parenthesis
)   right_parenthesis       [   left_bracket            ]   right_bracket
{   left_brace              }   right_brace             U+0020   space
```

## A character a target cannot write is written by its name

The word grammar keeps a combining mark in the word of the letter it follows, and takes every letter
and decimal digit Go's Unicode tables hold ([the word
grammar](../../ir/naming.md#the-word-grammar)), and no first target can write each of them in an
identifier as it is. Measured over every one past ASCII, the 145,620 letters, 2,543 marks and 760
digits of Unicode 17.0.0:

- **Go** 1.27.3 takes every letter, and every decimal digit after the first character, and no mark:
  `go/token.IsIdentifier` refuses each of the 2,543 marks, and a field `Café` spelled with U+0301
  COMBINING ACUTE ACCENT fails `go build` (`invalid character U+0301 '́' in identifier`). An import
  path takes no character past ASCII (`malformed import path "goexp/名前": invalid char '名'`), so a
  package, whose name its unit's import path ends in, takes none.
- **TypeScript** takes a mark after the first character. Its 5.0.4, the oldest its declarations are
  read by, refuses 20,030 letters, 288 marks and 140 digits, and 6.0.3 fewer of each
  ([characters](../targets/typescript/naming.md#characters)).
- **Kotlin** 2.4.0's lexer takes no mark either, and of the letters and digits only those of an
  older Unicode: it refuses 20,029 letters, such as U+0870 ARABIC LETTER ALEF WITH ATTACHED FATHA,
  past the BMP U+10570 VITHKUQI CAPITAL LETTER A, and U+A7CB LATIN CAPITAL LETTER RAMS HORN, the
  capital of a `ɤ` it takes, and 140 digits, such as U+10D40 GARAY DIGIT ZERO. In backticks it takes
  each of them, first in a name or later: kotlinc built a property named for every one in both
  places, and a class, a property, a parameter, a method, an enum entry and a nested class so named
  built and ran on the JVM, JS and Wasm, and on the JVM under the serialization plugin, from a
  caller in another module and from Java, their class files named as they are
  (`नाम$$serializer.class`).
- **On Multiplatform** an exported name reaches Objective-C and Swift too, and Kotlin/Native 2.4.0
  writes one in backticks to the framework's header as it is: Swift imported a property named for
  each character the lexer refuses. After an identifier's first character, clang 17.0.0 and Swift
  6.2.3 refuse U+2E2F VERTICAL TILDE alone, and as its first U+2E2F and 225 marks (U+0300 to U+036F,
  U+1DC0 to U+1DFF, U+20D0 to U+20F0, U+FE20 to U+FE2F). A framework whose header holds either
  builds no module, so a Swift file using none of its names fails as well (`could not build
  Objective-C module 'Probe'`).

`RenderCasing` settles an identifier before any character is written another way. `Render` reads
the grammar's words beside their spellings and the tables, the role's convention composes the
identifier, and the leading word and the underscore below are decided on that identifier, which
still holds the name's own characters. Only then does `Render` act on a character the role cannot
hold as it is — before the length cap ([below](#a-name-too-long-for-a-path-is-shortened)), so
it changes nothing those read — by rewriting it on Go or keeping it on Kotlin, where quoting waits
until collisions are resolved ([above](#a-name-is-rendered-bare-and-quoted-last)).
`Rendered.NeedsQuoting` is read last, off the identifier `Render` returns, since the cap can drop
every such character with the words it cuts:

- **Go** sets `Role.WrittenByName` and writes each such character where it lies in its word, as
  the character-name table writes a character it does not hold: `u`, in lower case wherever it
  falls, and its code point in lowercase hex, four digits at least (`u0301`, `u10570`). A decomposed
  `café` is the field `Cafeu0301`, `नाम`, whose `ा` is U+093E DEVANAGARI VOWEL SIGN AA,
  `Field_नu093eम` (below), a property of U+0301 and `x`, whose word begins with the mark,
  `Field_u0301x`, and a group `名前` the package `u540du524d`. The node carries `Inferred` provenance,
  `character-names`, as a name with no words does.
- **Kotlin** leaves `Role.WrittenByName` false so `Render` keeps every character bare and shortens
  under the bare identifier, which sets `Rendered.NeedsQuoting` where one such character is left;
  after `ResolveCollisions`, the target wraps the final symbol in backticks: a property
  `` `café` ``, a class `` `नाम` ``, and for a type `ɤx`, cased `Ɤx`, `` `Ɤx` ``. Backticks are no
  part of a name, in a class file or in the header, so the node is marked nothing, a caller writes
  them where its own compiler needs them, and quoting last puts a reserved name's underscore and a
  collision's suffix inside them, since neither adds such a character nor removes one. A KDoc link
  writes them too, around each such segment: Dokka 2.3.0 linked ``[`नाम`.`café`]`` and left `[नाम]`
  plain text. What backticks cannot hold is ASCII punctuation, a backtick and a line break (kotlinc
  refused `.`, `;`, `[`, `]`, `/`, `<`, `>`, `:` and `\` on the JVM and a further thirteen on
  Native), none of which an identifier holds: a word is letters, marks and digits, and a name with
  none is named in ASCII (above). A Java caller writes such a name where its JDK's tables hold each
  character, as javac 25 did `नाम` and the decomposed `café`; Java 25's lack 4,709 of the code
  points above. A unit's name, a package segment and a module's directory too, is rendered as the
  target's naming document says ([Kotlin](../targets/kotlin/naming.md#reserved-names)).

Which characters a role cannot hold as they are is a table of the target's options version, read
from its toolchain and no configuration's to replace: on Go a toolchain that learns a mark would
otherwise rename every identifier holding it, and on Kotlin a later table moves only where backticks
are written ([target options](../contract/options.md)). The letter case `Render` gives a
letter, and the categories the tests below read, are tables of that version as well, Unicode
17.0.0's in
version 1, which Go's language floor reads identifiers by
([Go](../targets/go/overview.md#the-language-floor)), and never the `unicode` package's of the Go
release that builds Morphic: `unicode.ToUpper` differs between Go 1.26.3 and Go 1.27.3 at 55 code
points, `ɤ` among them, whose capital the later alone knows, so a type `ɤx` would otherwise be
renamed by the toolchain a release was built with. On Multiplatform a declaration whose exported
name would hold U+2E2F keeps its Kotlin name, which a JVM caller shares, and takes an explicit
Objective-C name instead, in ASCII, each character past it written as Go writes one
([Swift](../targets/kotlin/swift.md)); none begins with a mark, since a name that would takes a
leading word (below). A name that meets another so, as a Go property `cafeu0301` meets the
decomposed `café`, is `Resolve`'s, and reported
([collisions](#collisions-and-the-names-a-generation-shipped)). T-54 holds every class above.

Composing a decomposed letter with its mark (Unicode NFC) was not taken: it gives `café` its `é`,
leaves every mark with no composed form, as most Indic vowel signs have none, and makes a decomposed
and a composed spelling, which the IR holds as two names, render alike; whether a name composes is
the word grammar's question. Dropping a mark misspells the word and makes `नाम` meet `नम`. Go has no
form that holds a mark, so it alone writes a character by its name. Writing Kotlin's so as well,
`नu093eम`, was not taken: backticks keep the spec's name on every platform the target builds for,
and Swift reads it from the header as it reads any name past ASCII. Nor is a name Kotlin writes into
a path composed for the path's sake. The JDK lists a macOS directory's names composed, so with
Kotlin 2.4.0 a class `Doǵ` spelled with U+0301, compiled to a directory, was an unresolved reference
to a module compiled against that directory, and to one compiled against a jar the JDK's `jar` made
from it, whose entries were composed. kotlinc writing the jar itself, and Gradle 9.8.2's `jar` task,
kept the entries as the class is named, and both resolved, and those are how a generated build hands
a module to another and publishes one, so no user of an SDK meets the failure. Composing would give
a type a spelling its own properties, which are no path, do not share.

## An identifier its role cannot begin with takes a leading word

Canonical words may begin with a digit — a property `1000`, a schema `10_gbps_to_100_gbps`, an enum
value `10002` — and no first target accepts an identifier that does. Go takes one only from a
letter, and exports one only from an upper-case letter, so `1000` cannot be a field at all; Kotlin
takes one only in backticks, where no Java caller can write it (javac 25 refused `E.10002`) and the
Objective-C export a Multiplatform SDK reaches iOS through renames it, a property `1000` to `_1000`.
A word may begin with a combining mark too, which Go, javac and, for the 225 above, clang and Swift
refuse as an identifier's first character. Upper-casing a name's first letter often gives no
upper-case letter either: a letter of no case, as every Han, Kana, Hangul, Arabic and Hebrew letter
is, a modifier letter, a lower-case letter with no upper-case form, such as `ß`, and a Greek letter
with ypogegrammeni, whose upper-case form is titlecase (`ᾳ` is `ᾼ`). With Go 1.27.3, a second
package read none of the fields `名前`, `ʰx`, `ßx`, `ᾼx` and, past the BMP, `𐀀x` (`cannot refer to
unexported field 名前`), and read `Ꭰx`, `𝐀x` and `ℤx`, which begin with upper-case letters.

Where the identifier a role composes would begin with a character the role cannot begin with,
`RenderCasing` puts the role's leading word before its words, as their first word and cased so, and
the node it names carries `Inferred` provenance, `leading-word` (INV6). That is a digit or a mark in
every role, and on Go, in a role it exports, a type, a field, a method or a constant, any character
but an upper-case letter (category `Lu`). The test reads the identifier once cased and before any
character is written by its name
([above](#a-character-a-target-cannot-write-is-written-by-its-name)), so a word beginning with a
mark takes the word on every target, where Go's would else begin with the `u` of the mark's name.
The test reads the composed identifier, not the name: a Go enum constant begins with its enum's name
([Go enums](../targets/go/types.md#enums)), so `Code` and `1000` make `Code1000` and need no word,
where a Kotlin entry is the member's name alone and takes one. A prefix never takes the word: it is
an identifier its owner's role already rendered, and `Render` refuses one that fails the role's
`Start` (above), so a composed identifier begins either with a prefix that passes or with the name's
own words. A hint is held to the same test. A parameter and a package, which Go leaves unexported,
and every Kotlin role, which takes `名前` as it is, take a word before a digit or a mark alone.
Leaving such a Go name unexported was not taken, since a caller outside its package could neither
set nor read it, nor was writing Kotlin's in backticks as it is, a name javac cannot write and
the Objective-C export renames or, before a mark, cannot write.

The words are a naming table too, one per role, and like the character names a default of the
target's options version ([target options](../contract/options.md)). Version 1's are `type` for a
type, `field` for a field, `call` for a method, `value` for a constant, `arg` for a parameter and
`pkg` for a package, so the examples render `Field1000`, `Type10GbpsTo100Gbps` and Kotlin's
`VALUE_10002`, and `名前` is Go's field `Field_名前`, a word beginning with a letter of no case taking
`_` before it ([a break](#a-break-letter-case-cannot-mark-takes-an-underscore)). A word that makes
one name meet another — `Field1000` beside a property spelled `field_1000` — is `Resolve`'s, like
any collision, and reported. T-19 holds the digit test and T-54 the mark's and Go's export.

## A break letter case cannot mark takes an underscore

Camel and Pascal case mark where a word begins by upper-casing its first character, as every role of
the first targets does but a package's and a TypeScript file's and entry's, whose words join with no
separator, and a Kotlin constant's, which writes `_` between every two (`VALUE_10002`). Upper-casing
leaves some characters as they are — a digit, a mark, a letter of no case such as `日`, one already
upper-case such as `ℤ`, or a lower-case one with no upper-case form such as `ß` — so a word
beginning with one is not marked. `v_1_2` and `v_12` would both be Go's field `V12`, and an enum
`Version`'s members `1_0` and `10` both its constant `Version10`, though their words differ, and
words are what the `names` pass compares ([names one scope
shares](../../ir/naming.md#names-one-scope-shares)).

Where a word after the first, as its position writes it, an acronym's entry or a spelling included,
begins with the character its neutral word begins with, the break is unmarked, and `Render` writes
`_` before it, unless of the last character written before the break and the first of the word one
is a letter and the other a digit: the grammar breaks wherever those meet ([the word
grammar](../../ir/naming.md#the-word-grammar)), so no word of the IR holds one beside the other and
nothing need set them apart. Reading the word as written, an acronym `iOS` marks no break, so
`user_ios` is `User_iOS` beside `useri_os`'s `UseriOS`, while a spelling's `OS` marks one. A word
the package mints is the exception to the grammar's reading: a character's name, `u2192` for `→`,
reads back as `u` and `2192`, so `→` and a property spelled `u2192` both render `U2192`, which
`Resolve` tells apart and the target reports. The pairs above render `V1_2` beside `V12` and
`Version1_0` beside `Version10`, `a_日本` and `a日本` render `A_日本` and `A日本`, and
`Type10GbpsTo100Gbps`, `HttpServer2Fa` and `Field1000` take none. The rule reads the words the role
composes, as the leading word's test does, so a Go constant writes one where its enum's name meets
its member's: `V1`'s member `2` is `V1_2`, apart from `V`'s `12`. The underscore adds no word and
reads nothing but the words, so it marks nothing `Inferred`. A path named from the identifier takes
the underscore with it, as Kotlin's class file `V1_2.class` does, while Go names a declaration's
file from its words joined ([Go](../targets/go/naming.md#file-names)): a type `V1_386` is declared
in `v1386.go`, which Go builds on every platform, where `v1_386.go` would build on `386` alone.

So two names whose words differ only where they break render apart in a camel or Pascal role whose
words are each cased by their first character alone, and the pass's exact comparison answers for
them. An acronym or a spelling that upper-cases more of a word can still make two meet, which
the target reports ([collisions](#collisions-and-the-names-a-generation-shipped)), and a package,
which joins every word, drops this break with the rest, a pair the pass reports where it compares
words joined ([names one scope shares](../../ir/naming.md#names-one-scope-shares)). A Multiplatform
SDK's Objective-C export writes a Kotlin constant's Swift name in camel case, dropping each `_`, so
a constant whose words hold such a break takes an explicit one, its words cased as a camel role
cases them: `VALUE_1_0` is `value1_0` in Swift, beside `VALUE_10`'s `value10`, and `A_日本`, whose
explicit name is written in ASCII, `a_u65e5u672c`, beside `A日本`'s `a日本`
([Swift](../targets/kotlin/swift.md)).

Leaving the break unmarked was not taken, though it keeps the camel names Go and Kotlin write
without an underscore. The two names would collide, and `Resolve` would tell them apart by ID
order: `1.0`, whose ID sorts first, would take `Version10` and `10` a suffix, `Version10_2`, each
constant reading as another value, which no warning of the pass could set right. Go's standard
library writes the underscore between two digit words itself (`sha512.Sum512_256`), and golint's
naming rule, which revive's `var-naming` keeps, accepts it there while reporting one between two
letters (`A_日本`, measured with golangci-lint 2.14.0). Kotlin's conventions write a camel name with
none, so on Kotlin this departs from them; kotlinc 2.4.0 compiles the names, writing `V1_2.class`
beside `V12.class`. The golden spec's unmarked breaks all fall between two digits, as in
`zones_tls_1_2_only` and a SAML `2_0` (`cloudflare/api-schemas` @ `bc6fad24`, morphic @ `ea70eba7`).
Writing `_` before every word with no upper case, `Type_10GbpsTo_100Gbps`, was not taken either: it
marks breaks no name could have joined.

## A name too long for a path is shortened

A spec name has no length limit, and a name becomes a path segment, or part of one, wherever a
target writes it as one: a Go package's directory, a Kotlin class's file, which joins a nested
class's name to its outer's by `$` (`Payment$Card.class`), and the classes kotlinc writes beside
them, such as the continuation of each `suspend` method, named for the method (`Client$getA$1.class`
with Kotlin 2.4.0). No segment past 255 bytes is one every file system writes ([emit
rules](../emit/rules.md)). So `RenderCasing` holds each identifier of a role a target writes into a
path, as its naming document names them ([Kotlin](../targets/kotlin/naming.md#reserved-names)), to a
cap, the role's `MaxPathBytes`, 110 bytes of UTF-8 in version 1, a default of the target's options
version as the naming tables are; Go has no such role, its package being a path name (below). A
longer identifier keeps the most whole words that fit beside one more, the first eight hex digits of
the SHA-256 of the identifier whole, the first word counted with any prefix or leading word before
it, and a first word too long alone cut at the end of one of its characters, a character written by
its name kept whole or not at all; and the node carries `Inferred` provenance, `shortened` (INV6),
with a warning `emitters/<target>/name-shortened` naming the entity and both names, the shortened
one and `Rendered.Unshortened`. The hash is a word like any other, cased by the role's convention
and set off by `_` where a break needs one, as after a name ending in a digit, the break read on the
last character kept as it was composed. The shortened name reads nothing but the name, so it moves
only with it, and two names that keep the same words still differ in their last.

The cap measures the identifier as it is written, backticks aside, so shortening is the last change
`Render` makes: it composes, leads, writes a character by its name where the role does, and only
then shortens. A character's name is longer than the character, so an identifier shortened before
it was written so could pass its cap. The hash reads that identifier whole, as it would be written
unshortened, rather than `Naming.Canonical`, which a name with no words and a type named from a
hint lack, and which holds no word a role or the plan adds: `____________` and `_____________`,
twelve and thirteen `Underscore`s, would hash nothing and meet, and a long type's `Create` and
`UpdatePatch` declarations ([plan.Type](../plan/types.md#the-declaration-a-shape-takes)) their
type's words alone. T-53 holds it.

A name a target writes as a path segment apart from any identifier, as Go names a package's
directory and a declaration's file, TypeScript an entry and a group's file, and Kotlin a unit
([Go](../targets/go/naming.md#file-names),
[TypeScript](../targets/typescript/naming.md#files-and-entries),
[Kotlin](../targets/kotlin/naming.md#reserved-names)), is `ident.RenderPathSegment`'s, one rendering
for every target, under a `PathRole`: the words joined with no separator and folded by the path
fold; a name that would then begin with a digit or a mark (read from `CaseTables` before any
character is written by its name, as `Render` checks `Start`) led by its role's folded word where
the target gives one, as Go gives a package `pkg` and a file none; and then each character outside
`a`–`z` and `0`–`9` written as `u` and its code point in lowercase hex, four digits at least. So a
group beginning with U+0301 and `x` is the package `pkgu0301x`, and `名前` is `u540du524d`. Past a
non-zero cap it keeps its first bytes, the cap less eight, and the first eight hex digits of the
SHA-256 of the whole. It is cut by bytes and not at a word, since a name joined and folded shows no
word to keep, and it takes the cap itself because writing by name lengthens it: 30 Cyrillic letters
are 150 bytes so written. It lists what it inferred as `Render` does, the name's own
`character-names` included, and returns the name before the cap as `Unshortened`, so a target
reports `name-shortened` without deriving either again.

The cap leaves room for two names joined, what the naming steps add to each after the cap and what
the Kotlin toolchain adds to both. The naming steps add at most 8 bytes to a name, an `_`, the
escape's or the one before a suffix, and a collision's suffix of up to seven digits, which only ten
million names rendering alike in one scope pass. So two names at the cap, joined by `$` and ending
`.class`, make at most 243 bytes and leave 12. The serialization plugin's
`Payment$Card$$serializer.class` takes all 12, and a class kotlinc writes for a method's body has
them after the method's name, as in `<client>$<method>$1.class`. Measured with kotlinc 2.4.0 and the
kotlinx.coroutines it ships, each name 110 bytes and `_1234567`: the serializer wrote at 255 bytes;
a plain method with and without its `WithResponse`, a paged and a streamed one, each handing its
lambdas to the runtime, wrote `$1`, `$2` and, for a lambda inside another, `$1$1`, 247 bytes at
most; and six lambdas nested wrote at 255 where a seventh failed (`error while writing`). Three
other names kotlinc gives a class failed to write there: one for a local of ten bytes holding a
lambda (`$requestAnd$1`), one for a `when` over another file's enum inside a lambda
(`$1$WhenMappings`) and one it copies from an inline function's lambda (`$$inlined$map$1`). The last
grows with the function's name, so no cap leaves it room: a method's body hands each lambda to a
function that is not inline, as the runtime's pager and stream are and as `flow` is, and only the
runtime's unit, whose names are its own, calls an inline function that writes a class. The cap stays
at 110, the shapes above taking 4 of the 12 bytes, and no name the golden spec declares reaches it:
the longest name its `Canonical` or `Hint` gives is 99 bytes as words joined, 106 with the
`WithResponse` a method may add (spec @bc6fad24, morphic @fa253fe19). An owner path is longer: of
the spec's 24,360 anonymous models, enums and unions 44 pass the cap, the longest at 127 bytes, and
are shortened as any name is, and the longest union and variant joined by `$` is 123 bytes before
that, a wrapper being named for its variant and not for the type it wraps
([Kotlin](../targets/kotlin/unions.md)) (spec @490dda2e, compiled by morphic @3afbe988). Any other
class the target's own code makes kotlinc name past those 12 bytes is held by T-53, which lowers the
cap in the options version adding it.

Refusing the run was not taken: a valid spec would generate nothing, where shortening costs only the
readability of a name no reader takes in whole. Nor was a cap on the segment rather than the name,
since a nested name's room would read its outer's length, so renaming a union would shorten its
variants, and an outer near the limit would leave its variants none. Nor was cutting with no hash:
two names that keep the same leading words would meet, and `Resolve` would part them by ID order,
giving each a name that reads as the other's.
