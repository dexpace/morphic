# Models in Go

## Optionality

Go tells two states apart with `nil`, so one of the four states has a wrapper, and a second takes
one over a type `nil` cannot serve ([the shared
rule](../../refine/models.md#optionality--nullability--presence-inv8)):

| State | Go | Unset | Set to its empty value |
|---|---|---|---|
| required, non-null | `T` | – | `""`, `0`, `[]` |
| required, nullable | `*T`, a list's `*[]E` among them | `null` | `""`, `0`, `[]` |
| optional, non-null, a list or a map | `[]E`, `map[K]V`, tagged `omitzero` | absent | `[]`, `{}` |
| optional, non-null, a type that may declare `IsZero` | `runtime.Opt[T]`, tagged `omitzero` | absent | its zero |
| optional, non-null, anything else | `*T`, tagged `omitzero` | absent | `""`, `0` |
| optional, nullable | `runtime.OptNil[T]`, tagged `omitzero` | absent | `""`, `0`, `[]`, and `null` apart |

Each reads back as it was written (Go 1.27.5). A caller sets a pointer in place, `Email:
new("ada@example.com")`, and reads one as any Go code does. `OptNil` holds its value unexported,
with `runtime.Some(v)` and `runtime.NullOf[T]()` to build one and `Get`, `IsNull` and `IsZero` to
read it, since a zero one is absent and Go has no third `nil`.

**A type declaring `IsZero` is never optional through a pointer.** `omitzero` asks that method
through the pointer, so a `*time.Time` a caller set to the zero time, and a pointer to a mapped
decimal set to 0, were each left out of the request with nothing said. `runtime.Opt[T]`, built by
`runtime.OptOf(v)`, answers `IsZero` for whether it was set, and wrote both and read them back equal
(Go 1.27.5). Both wrappers declare `Equal`, since go-cmp refuses a struct with an unexported field
and no such method (`cannot handle unexported field`), which asks `T`'s own `Equal` where it has
one, as `time.Time` does of one instant in two zones, and compares by content otherwise, and hold
the blank field that refuses `==` ([nesting](#nesting)). `Opt` holds a `datetime_offset`, whose row
is `time.Time`, and every type only a user's row names, since a target cannot read what that type
declares. No other type of the runtime's declares `IsZero` but `OptNil` and `Secret`, and a redacted
optional member holds the form itself (below). On the golden spec 598 of the members so typed are
timestamps (spec @490dda2e).

**An `any` holds its own null.** A reference to the top type admits null whatever its bit ([the
shared rule](../../refine/models.md#optionality--nullability--presence-inv8)), and a
`jsontext.Value` tells the three states apart itself: nil is absent, and `null` is the text.

A box for every optional or nullable member, whatever its type, was weighed. It has every caller
unwrap a value two states could hold in a pointer: 20,862 of the golden spec's 57,419
declared members are optional and never null, and 1,991 need the third state (spec @5b7e5e40,
morphic @dafb5a08). What the pointers give up, which the SDK's documentation says:

- a server sending `null` for an optional member whose schema admits none decodes as absent;
- a required nullable member left unset is sent as `null`, with no sign the caller forgot it;
- a required member a server leaves out, or sends as `null` where its schema admits none, reads as
  its type's zero, but for a `null` where the type's own reader refuses it, as a closed enum's and a
  closed union's do, and an integer's under the client's readers, and but for an open union, whose
  fallback holds it;
- copying a struct shares what its pointers hold.

`omitempty` never keeps a presence state. json/v2 defines it by the encoded JSON, dropping a member
that would encode as `null`, `""`, `{}` or `[]`, so a set and empty value would turn into an absent
one, the conflation that reports nothing the shared rule forbids. `omitzero` is defined by the Go
value, and asks the type's `IsZero` where it has one. Protobuf's `explicit` presence takes the
optional form above, and `implicit` a plain field tagged `omitzero,omitempty`, both options since
each alone misses a zero: `omitempty` keeps `0` and `false`, and `omitzero` keeps an empty non-nil
list or map.

## `User` in Go

The IR and the plan are in [plan.Type](../../plan/types.md#a-model-with-lifecycle-visibility).

```go
type User struct {
	_        [0]func()               `json:"-"` // refuses == (nesting, below)
	ID       *string                 `json:"id,omitzero"`
	Name     string                  `json:"name"`
	Email    *string                 `json:"email,omitzero"`
}

type UserCreate struct {
	_        [0]func()               `json:"-"`
	Name     string                  `json:"name"`
	Email    *string                 `json:"email,omitzero"`
	Password runtime.Secret[*string] `json:"password,omitzero"`
}

func (u UserCreate) LogValue() slog.Value { return state.RedactedLog(u) }
```

- **refine.** `ProjectVisibilityShapes` gives the read shape and the create shape a struct each,
  `password` being in the second alone. `LowerOptionality` types each member by the table above.
  `RenderCasing` turns `["email"]` into `Email`, and the tag takes its name from `WireName`, never
  from the identifier. `password` is `Secret`, so a `runtime.Secret` holds it ([a redacted
  member](#a-redacted-member)).
- **emit.** Printer folds the two structs, prints through `go/format`. File `user.go` ([file
  names](naming.md#file-names)) in the root unit ([output units](../../refine/output-units.md)).
  Manifest records `User.ID → "User"` and `User.ID#create → "UserCreate"`, the shape's key ([the
  declaration a shape takes](../../plan/types.md#the-declaration-a-shape-takes)).

## Model methods

Most models have none: the struct's tags say all json/v2 needs. A method is there only where the
plain struct is wrong, and the codec pair has three conditions. A tuple's positional struct and a
[union's](unions.md) take the first three rows by the same conditions:

| Method | On a model |
|---|---|
| `LogValue` | holding a redacted position, itself or below it ([a redacted member](#a-redacted-member)) |
| `Format` | that can hold itself through a list, a map or a closed union ([nesting](#nesting)) |
| `String`, `GoString`, `Format`, `LogValue` | whose type is sensitive, in place of the two above: each shows `[REDACTED]`, as [a sensitive enum's](types.md#enums) does |
| `MarshalJSONTo`, `UnmarshalJSONFrom` | whose catch-all has a `Key`, that is `Positional`, or with a member whose wire name no tag can state |
| `UnmarshalJSONFrom` | any, where `plan.Policy.OpenModels` is off |

**A codec on every model loses a caller's data.** Go promotes an embedded type's methods, so a
caller's `struct { User; Extra string }` would decode through `User`'s decoder, which knows nothing
of `Extra`: it stayed empty, with no error. Embedding a response's type to add a field is ordinary
Go. With no codec the same struct read and wrote both (Go 1.27.5). A model that needs one keeps that
cost, and its documentation says so. `LogValue` and `Format` are promoted alike, so a caller's
struct embedding a model that declares one logs or prints the model's members and not its own, which
the documentation of each says too. A model gains `LogValue` where a type below it gains a secret.

- **A catch-all** is the struct's one embedded fallback, a field `AdditionalProperties` of type
  `map[string]T` tagged `json:",embed"`, which receives the undeclared members. One whose `Key` is
  set is a `map[K]T`, `K` the key's Go type, tagged `json:"-"`, since json/v2 embeds only a map with
  string keys: the model's codec pair receives the undeclared members in an embedded `map[string]T`
  of its own and reads each name as [a map's key](../../contract/type-table.md#a-maps-key-is-text)
  is read, refusing two names that read as one key, and writes each key's text back. Holding the
  names as sent, in a `map[string]T`, was the alternative, and keeps `"1"` and `"1.0"` apart where
  Kotlin reads one key. T-61 holds it.
- **A positional model** is an array on the wire ([T-4](../../testing/mandatory-tests.md)), and
  json/v2 writes a struct as an object whatever its tags say, so the pair writes the members in
  their order and reads them by index, refusing to write one set after an optional one left unset,
  which would be read at the wrong index. A tuple's positional struct declares the pair for the same
  reason.
- **A wire name no tag can state** is one that is empty or holds a comma, a backslash, a quote of
  either kind or a backtick. json/v2 1.27.5 wrote a member tagged `json:"a,b"` under `a`, and
  refused the whole struct over `json:"a'b"`. The pair writes and reads that model's members by
  their names, each of which the field's `wire` tag holds too, for [the renderer](#rendering). A
  member named `-` needs no pair: alone in a tag the name drops its field, and beside an option,
  `json:"-,case:strict"`, it is the name.
- **With `OpenModels` off**, a model `plan.Type.Closed` marks decodes its members under
  `json.RejectUnknownMembers(true)`. A json/v2 option reaches every value below the call that sets
  it, so an open model a closed one holds has to turn it off again, and every model pins the option
  for itself ([the shared rule](../../refine/models.md#unknown-members)).

A document that gives a model its first secret adds `LogValue` to it, and the member's own type
changes in the same generation, which is the break a caller sees.

## A redacted member

Each redacted position holds its value as a `runtime.Secret[T]`, `T` being what it lowers to
otherwise: a member, a sensitive list element or map value, a variant wrapper's `Value`, a request
type's or a headers type's field, and the `Body` of a [response](returns.md#what-a-response-prints)
or a failure, where its type is sensitive or the envelope's member it is read from is redacted. A
map with sensitive keys is held whole. An argument passed by position and a value a method returns
bare are held by nothing of the SDK's, so each is its plain type.

```go
type Secret[T any] struct {                // unexported, so only the runtime reads it
	_     [0]func()                        // refuses ==, which compares the pointers alone
	value **T
}

func SecretOf[T any](v T) Secret[T]        // what a caller builds one from
func (s Secret[T]) Value() T               // the value; T's zero for a zero Secret
```

**No `fmt` verb shows it.** `fmt` asks a value's methods under some verbs and never below an
unexported field, where it prints the fields by reflection. It follows a pointer to a list, a struct
or a map once, and prints a pointer to a pointer as an address. Rendered under every letter as a
verb, with each flag and with none, the value showed in none of 2,184 renderings: of a model held
directly, by pointer, in a list, in a map, in an unexported field of a caller's struct and embedded
in one, and of a `Secret` alone (Go 1.27.5). A plain field with the methods on its holder shows it
wherever `fmt` asks none, and one pointer shows it too.

`SecretOf` gives the zero `Secret` for `T`'s zero value, so one read as `null` or `""` equals one
never set, as two plain fields would. `Secret` declares the redacting forms, the codec pair, which
writes and reads what `T` does, `Equal`, and `IsZero`, which answers what `omitzero` does for a
field of type `T` holding the value, asking a nil pointer or interface nothing. So a redacted field
is left out exactly where a plain field of its type and tag is.

**Two models holding equal secrets are equal** to `reflect.DeepEqual`, which follows both pointers,
and to go-cmp, which asks `Equal`. A function hides a value as well, but Go finds no
two functions equal, a value and itself among them, so every test assertion on
a model holding one failed. What the pointers give up: a library that prints by reflection and
follows every pointer, as a test assertion's printed difference can, shows the value.

**A log.** `log/slog`'s JSON handler writes a value as JSON, which is the wire form, and asks a
`LogValuer` only of the value it is handed. So a model with a redacted position below it declares
`LogValue`, one line calling the runtime, which returns the model [rendered](#rendering). The
members stay apart, so a log can be queried by them:

```json
"user":{"name":"Ada","email":"","password":"[REDACTED]"}
```

A `[]User`, or a caller's struct holding a `User`, handed to that handler is written by reflection
and shows the wire form, as [the shared rule](../../refine/redaction.md#a-redacted-value) says of
any encoder. The text handler showed it in none of the three. `Opt` and `OptNil` declare `LogValue`
whatever they hold, since a caller hands one to a logger as it does any member, and without it the
handler wrote the secret of the model an `OptNil` held. An unset optional member is a nil pointer,
which `log/slog` writes as the text of a recovered panic (`LogValue panicked`). A method on the
pointer would answer it, and leave a model held by value with none.

The costs are a caller's: it writes `runtime.SecretOf(new("…"))` and reads `.Value()`, and a member
a document starts or stops marking changes type. T-43 holds this section.

## A shape that is an alias

A shape whose projection coincides with the read one
([plan.Type](../../plan/types.md#the-declaration-a-shape-takes)) is `type UserCreate = User`, in the
file of `User`, and each signature names the alias: `go doc` shows `func Create(b shared.UserCreate)
string`. A caller in another module that built `shared.UserCreate{Name: "Ada"}` compiled before and
after `UserCreate` became a struct of its own, where one that built a `shared.User` for the same
call stopped with `cannot use … as shared.UserCreate value` (Go 1.27.3).

A union's alias, and a polymorphic base's, which Go declares as it does a union
([unions](unions.md)), brings every name the type declares in its unit: `type PaymentCreate =
Payment`, `type PaymentCreateVariant = PaymentVariant`, an alias for each wrapper, the fallback's
among them, `type PaymentCreateCard = PaymentCard`, for a base the alias of its own shape, `type
PetBaseCreate = PetBase`, and a function for each factory, `func NewPaymentCreateCard(v CardCreate)
PaymentCreate`, which calls the type's own. A caller that built `sdk.PaymentCreate{Value:
sdk.PaymentCreateCard{Value: sdk.CardCreate{…}}}`, called a factory and switched over a
`sdk.PaymentCreateVariant`, one variant's type in another unit, compiled before and after the three
became declarations of their own. With the struct aliased alone, the same caller had only
`sdk.PaymentCard` to write and stopped at the split (`PaymentCard does not implement
PaymentCreateVariant`), and a caller building a `PetCreate` from `sdk.PetCreateDog` and
`sdk.NewPetCreateDog` compiled across the split of a base `Pet` and its subtype `Dog`. An inclusive
union's alias is its struct's alone, its variants being fields. T-60 holds this section.

## Rendering

**One renderer of the runtime's writes both a log and a print**, and it walks the value, not its
JSON text. A struct the SDK declares, which opens with the blank field [below](#nesting), is written
field by field, whatever codec it declares: each under its member's wire name, which its `json` tag
gives, or a tag of the runtime's, `wire:"a,b"`, where no `json` tag can; under the field's own where
it has neither, as of a request type; and a catch-all's entries beside them, one with a `Key` under
its keys' text. A positional model and a tuple, which the blank field's own `wire:"[]"` marks, are
written as a list, and `wire:"|"` marks an inclusive union's struct. A list and a map are written
entry by entry, as is a JSON text, an `any`'s or a fallback's, and an `Opt`, an `OptNil`, a closed
union and its wrapper as what they hold. A `Secret` is the marker, and so is a value whose type is
sensitive. An inclusive union's set variants are walked together, matched by those names and places,
one held [in a `Secret`](unions.md#an-inclusive-union) as the others are, so a position any of them
marks is the marker, whether another holds it as a member, a list's element or within an `any`, and
a value two of them share is walked once. Any other value is what its codec writes, or its type's
name where it has none, as a file's reader has. The walk counts its levels and its values, and
writes `...` for one past either limit.

Rendering through the wire codecs was built first and lost. An encoder hands its writer nothing
until it flushes, so a value holding itself through a list reached json/v2's own limit and printed
its type's name; a union's codec refuses a marker where its variant holds a number; and a request
holding a reader has no wire form at all. Walked, a value holding itself through a list, a closed
union and an inclusive one each printed 64 levels, a number one variant marks and another does not
was the marker, and one holding a child twice at each of 60 levels stopped at a count of 100,000 in
29 ms (Go 1.27.5). The renderer sits in `internal/state`, which both the runtime's own types and
generated code may import ([the
runtime](overview.md#what-a-caller-reaches-of-the-runtime)). T-43 and T-63 hold it.

## Nesting

json/v2 refuses a value nested past 10,000 levels, decoding and encoding (`jsontext: exceeded max
depth`), and no option moves that bound, which is where the range of [the
limit](../../refine/models.md#how-deep-a-value-nests) ends. Below it the runtime counts for itself:
before it decodes a text it scans the bytes once, counting the objects and arrays open outside a
string and the values, and refuses one nested past `MaxDepth` or holding more than `MaxValues` as a
body that does not decode. It encodes through a writer that scans the same way as the bytes arrive,
so an encode ends at the first byte past either limit, with an error and nothing sent: a value
sharing each child at 60 levels, 2^60 values as JSON, was refused in 0.4 s at the default. The depth
scan took 1.6 ms on a 1.1 MB body that json/v2 decoded in 6.7 ms, and a value at json/v2's bound
decoded in 3 ms on a goroutine's stack, which grows as it needs (Go 1.27.3, darwin/arm64). A count
kept in each model's codec would miss an `any` position, which json/v2 decodes with no code of the
SDK's.

A caller can build a value that holds itself, through a pointer, a list or a map. Encoding refuses
it (`encountered a cycle`). Printing must not follow it: `fmt` prints a pointer it meets below the
value it was handed as an address, but follows a list or a map into itself until Go ends the process
(`goroutine stack exceeds 1000000000-byte limit`), which no `recover` stops.

**A codec that encodes apart carries the limits itself.** A closed union's writes a variant straight
to the caller's encoder, whose depth and cycle check hold through it, but where the tag has to go
into an object encoded first, and an inclusive union's merge encodes each variant apart
([unions](unions.md)). An encoder begun so starts at depth 0, knows of no cycle around it and hands
its writer nothing until it flushes: a value holding itself ended the process under a caller's plain
`json.Marshal`, and one two variants each hold a list of doubled in time at each level. So the
outermost such codec registers one marshaler for every union its value can reach that encodes apart,
joined after those the options hold, as its decoder registers an unmarshaler
([unions](unions.md#an-inclusive-union)). Before it encodes a value it adds the depth reached
outside to the encoder's own, and refuses one past `MaxDepth`; it refuses a text past `MaxValues`;
and it keeps the text of each inclusive union it has written, by its variants' pointers, one with no
variant set being written each time. Built so, the same value was refused at the 65th level, one
nested 31 unions deep in two variants each encoded at once, and one holding a child twice at each of
30 levels was refused at a count of 100,000 in 15 ms (Go 1.27.5).

So a model, a tuple's positional struct or a union that can hold itself through a list, a map or a
closed union, which one value may reach twice at each level, and no other, declares
`Format(fmt.State, rune)`, one line calling the runtime, which writes the value
[rendered](#rendering). With no `Format`, such a value ended the process (Go 1.27.5). `fmt` asks no
method under a verb it reports as bad, `%w` outside `Errorf` among them, nor of a value in an
unexported field, and there follows such a value until the process ends, under `%v` too. `Opt` and
`OptNil` hold their value in one, so each declares `Format` as such a model does, and a caller's own
struct may still hold such a value so; a decoded value is a tree, so only a value its caller built
to hold itself meets it.

Go's `==` compares a pointer by identity, and is not defined over a list or a map. So no struct a
caller holds is comparable, from its first generation: a model's, a tuple's positional struct, an
operation's `<Operation>Params`, a response's headers type, a receiver's response type and a union's
each open with a blank field `[0]func()` tagged `json:"-"`, which holds nothing and which `==` and a
map's key refuse. Untagged, it would be the one field of a model with no member, as a closed one or
a create shape can be, and json/v2 refuses such a struct both ways, and with it each value holding
one (`Go struct has no exported fields`, Go 1.27.5). A union's interface and its wrappers are the
exception: `==` over two values of the interface compiles, and ends in a panic where they hold a
model, as over any Go interface, and a wrapper compares as its variant does. A struct that was
comparable stops being so when it gains a list or a map, the commonest change an API makes, and a
caller's `==` then fails to build, a break for a member added. Measured with Go 1.27.3 and x/exp
`a52e3aef5920`: a struct of one string gaining a `[]string` member was reported incompatible by
`apidiff` (`old is comparable, new is not`), and compatible with the field in place, as a `Params`
struct gaining a list parameter was; the field left that struct's size as it was, raising only the
alignment of one narrower than a pointer, and `reflect.DeepEqual` as it answers; and it refuses a
literal written without field names, whose callers a member added would break as well.

T-63 holds these.

## Recursive references

Go holds a struct field by value, so a cycle of struct fields is an invalid recursive type. A slice,
a map, a pointer and an interface each break a cycle, so a list, a map, a union and a polymorphic
base — the last two a struct holding a sealed interface, or a pointer per variant where the union is
inclusive ([unions](unions.md)) — already do, but that what a list or a map whose cycle holds
nothing else declares is open (#2675); a model, a tuple's positional struct and `OptNil` hold their
contents by value, and do not. So a reference is held through a pointer when it lies on a cycle of
references Go holds by value, read after `Base` and `Mixins` are flattened into the declarations
they land in. The [shared refine helper](../../refine/models.md#recursive-references) finds those
cycles. An optional or a nullable reference is `*T` already ([optionality](#optionality)); a
required, non-null one becomes `*T`, which is sent as `null` where a caller leaves it nil; and an
optional nullable one is `OptNil[*T]`.

Go breaks every reference on such a cycle rather than the fewest that would do. The fewest depend
on the whole graph — one type added elsewhere can change which reference is picked — and each pick
that moves changes a field's type for every caller. Nor does it break every by-value reference whose
two ends merely share a component: a cycle that passes through a list, a map or a union already
compiles, and a pointer on it would ask every caller to check for nil where nothing requires it.
A required, non-null reference is a pointer exactly when a by-value cycle passes through it, which
only a change to that cycle moves. T-20 holds the rule.
