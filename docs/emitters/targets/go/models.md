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
and no such method (`cannot handle unexported field`), and hold the blank field that refuses `==`
([nesting](#nesting)). `Opt` holds a `datetime_offset`, whose row is `time.Time`, and every type
only a user's row names, since a target cannot read what that type declares. No other type of the
runtime's declares `IsZero` but `OptNil` and `Secret`, and a redacted optional member holds the form
itself (below). On the golden spec 598 of the members so typed are timestamps.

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
  its type's zero, but for a `null` where the type's own reader refuses it, as an integer's, an
  enum's and a union's do;
- copying a struct shares what its pointers hold.

`omitempty` never keeps a presence state. json/v2 defines it by the encoded JSON, dropping a member
that would encode as `null`, `""`, `{}` or `[]`, so a set and empty value would turn into an absent
one, the conflation that reports nothing the shared rule forbids. `omitzero` is defined by the Go
value, and asks the type's `IsZero` where it has one. Protobuf's `explicit` presence is a pointer,
and `implicit` a plain field tagged `omitzero,omitempty`, both options since each alone misses a
zero: `omitempty` keeps `0` and `false`, and `omitzero` keeps an empty non-nil list or map.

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

// internalruntime is the import of <root>/internal/runtime.
func (u UserCreate) LogValue() slog.Value { return internalruntime.RedactedLog(u) }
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

## The methods a model has

Most models have none: the struct's tags say all json/v2 needs. A method is there only where the
plain struct is wrong, and the codec pair has three conditions:

| Method | On a model |
|---|---|
| `LogValue` | holding a redacted position, itself or below it ([a redacted member](#a-redacted-member)) |
| `Format` | that can hold itself through a list or a map ([nesting](#nesting)) |
| `MarshalJSONTo`, `UnmarshalJSONFrom` | whose catch-all has a `Key`, that is `Positional`, or with a member whose wire name no tag can state |
| `UnmarshalJSONFrom` | any, where `plan.Policy.OpenModels` is off |

**A codec on every model loses a caller's data.** Go promotes an embedded type's methods, so a
caller's `struct { User; Extra string }` would decode through `User`'s decoder, which knows nothing
of `Extra`: it stayed empty, with no error. Embedding a response's type to add a field is ordinary
Go. With no codec the same struct read and wrote both (Go 1.27.5). A model that needs one keeps that
cost, and its documentation says so.

- **A catch-all** (`AdditionalProperties`) is the struct's one embedded fallback, a `map[string]T`
  tagged `json:",embed"`, which receives the undeclared members. One whose `Key` is set is a
  `map[K]T`, `K` the key's Go type, tagged `json:"-"`, since json/v2 embeds only a map with string
  keys: the model's codec pair receives the undeclared members in an embedded `map[string]T` of its
  own and reads each name as [a map's key](../../contract/type-table.md#a-maps-key-is-text) is read,
  refusing two names that read as one key, and writes each key's text back. Holding the names as
  sent, in a `map[string]T`, was the alternative, and keeps `"1"` and `"1.0"` apart where Kotlin
  reads one key. T-61 holds it.
- **A positional model** is an array on the wire ([T-4](../../testing/mandatory-tests.md)), and
  json/v2 writes a struct as an object whatever its tags say, so the pair writes the members in
  their order and reads them by index, refusing to write one set after an optional one left unset,
  which would be read at the wrong index. A tuple's positional struct declares the pair for the same
  reason.
- **A wire name no tag can state** is one that is empty or holds a comma, a backslash, a quote of
  either kind or a backtick. json/v2 1.27.5 wrote a member tagged `json:"a,b"` under `a`, and
  refused the whole struct over `json:"a'b"`. The pair writes and reads that model's members by
  their names. A member named `-` needs no pair: alone in a tag the name drops its field, and beside
  an option, `json:"-,case:strict"`, it is the name.
- **With `OpenModels` off**, a model `plan.Type.Closed` marks decodes its members under
  `json.RejectUnknownMembers(true)`. A json/v2 option reaches every value below the call that sets
  it, so an open model a closed one holds has to turn it off again, and every model pins the option
  for itself ([the shared rule](../../refine/models.md#unknown-members)).

A document that gives a model its first secret adds `LogValue` to it, and the member's own type
changes in the same generation, which is the break a caller sees.

## A redacted member

Each redacted position holds its value as a `runtime.Secret[T]`, `T` being what it lowers to
otherwise: a member, a sensitive list element or map value, a variant wrapper's `Value`, a request
type's or a headers type's field. A map with sensitive keys is held whole.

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

`Secret` declares the redacting forms, the codec pair, which writes and reads what `T` does,
`Equal`, and `IsZero`, which answers what `omitzero` does for a field of type `T` holding the value,
asking a nil pointer or interface nothing. So a redacted field is left out exactly where a plain
field of its type and tag is.

**Two models holding equal secrets are equal** to `reflect.DeepEqual`, which follows both pointers,
and to go-cmp, which asks `Equal`. A function hides a value as well, but Go finds no
two functions equal, a value and itself among them, so every test assertion on
a model holding one failed. What the pointers give up: a library that prints by reflection and
follows every pointer, as a test assertion's printed difference can, shows the value.

**A log.** `log/slog`'s JSON handler writes a value as JSON, which is the wire form, and asks a
`LogValuer` only of the value it is handed. So a model with a redacted position below it declares
`LogValue`, one line calling the runtime, which returns the model's JSON with each `Secret` written
as the marker. Where an inclusive union's variants write one position differently, one marking it
and one not, the marker is what is written, and never the text both could read back. A value that
does not encode, as a request holding a file's reader does not, logs as its type's name. The members
stay apart, so a log can be queried by them:

```json
"user":{"name":"Ada","email":"","password":"[REDACTED]"}
```

A `[]User`, or a caller's struct holding a `User`, handed to that handler is written by reflection
and shows the wire form, as [the shared rule](../../refine/redaction.md#a-redacted-value) says of
any encoder. The text handler showed it in none of the three.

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
among them, `type PaymentCreateCard = PaymentCard`, and a function for each factory, `func
NewPaymentCreateCard(v CardCreate) PaymentCreate`, which calls the type's own. A caller that built
`sdk.PaymentCreate{Value: sdk.PaymentCreateCard{Value: sdk.CardCreate{…}}}`, called a factory and
switched over a `sdk.PaymentCreateVariant`, one variant's type in another unit, compiled before and
after the three became declarations of their own. With the struct aliased alone, the same caller had
only `sdk.PaymentCard` to write and stopped at the split (`PaymentCard does not implement
PaymentCreateVariant`), and a caller building a `PetCreate` from `sdk.PetCreateDog` and
`sdk.NewPetCreateDog` compiled across the split of a base `Pet` and its subtype `Dog`. An inclusive
union's alias is its struct's alone, its variants being fields. T-60 holds this section.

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
(`goroutine stack exceeds 1000000000-byte limit`), which no `recover` stops. **A union's codec
carries both limits.** It encodes a variant apart, and an encoder of its own starts at depth 0 and
hands its writer nothing until the variant is whole: a value holding itself through a union ended
the process, under a caller's plain `json.Marshal` too, and one two variants each hold a list of
doubled in time at each level. So the outermost union of an encode registers one marshaler for every
union and polymorphic base its value can reach, as its decoder registers an unmarshaler
([unions](unions.md#an-inclusive-union)). It carries the depth the nested encoding starts at,
encodes through a writer held to the limits, and keeps the text of each union it has written, by the
variants it holds. Built so, the same value was refused at the 65th level, one nested 31 unions deep
in two variants each encoded at once, and one holding a child twice at each of 30 levels was refused
in 15 ms (Go 1.27.5).

So a model that can hold itself through a list or a map, and no other, declares `Format(fmt.State,
rune)`, one line calling the runtime. It writes the value's JSON, each `Secret` as the marker, or
the type's name alone where the value does not encode, as one holding a file's reader or a union
with no variant set does not, through the writer that holds an encode to its limits, and `...` where
either was met. Measured so, a value holding itself through a list and one through a map each
printed 64 levels and stopped under six verbs, and one holding a child twice at each of 60 levels
ended as soon. With no `Format`, the first two ended the process (Go 1.27.5). `fmt` asks no method
under a verb it reports as bad, `%w` outside `Errorf` among them, nor of a value in an unexported
field, and there follows such a value until the process ends, under `%v` too. `Opt` and `OptNil`
hold their value in one, so each declares `Format` as such a model does, and a caller's own struct
may still hold such a value so; a decoded value is a tree, so only a value its caller built to hold
itself meets it.

Go's `==` compares a pointer by identity, and is not defined over a list or a map. So no struct a
caller holds is comparable, from its first generation: a model's, a tuple's positional struct, an
operation's `<Operation>Params`, a response's headers type and a union's each open with a blank
field `[0]func()` tagged `json:"-"`, which holds nothing and which `==` and a map's key refuse.
Untagged, it would be the one field of a model with no member, as a closed one or a create shape can
be, and json/v2 refuses such a struct both ways, and with it each value holding one (`Go struct has
no exported fields`, Go 1.27.5). A struct that was comparable stops being so when it gains a list or
a map, the commonest change an API makes, and a caller's `==` then fails to build, a break for a
member added. Measured with Go 1.27.3 and x/exp `a52e3aef5920`: a struct of one string gaining a
`[]string` member was reported incompatible by `apidiff` (`old is comparable, new is not`), and
compatible with the field in place, as a `Params` struct gaining a list parameter was; the field
left that struct's size as it was, raising only the alignment of one narrower than a pointer, and
`reflect.DeepEqual` as it answers; and it refuses a literal written without field names, whose
callers a member added would break as well.

T-63 holds these.

## Recursive references

Go holds a struct field by value, so a cycle of struct fields is an invalid recursive type. A slice,
a map, a pointer and an interface each break a cycle, so a list, a map, a union and a polymorphic
base — the last two a struct holding a sealed interface, or a pointer per variant where the union is
inclusive ([unions](unions.md)) — already do; a model, a tuple's positional struct and `OptNil` hold
their contents by value, and do not. So a reference is held through a pointer when it lies on a
cycle of references Go holds by value, read after `Base` and `Mixins` are flattened into the
declarations they land in. The [shared refine helper](../../refine/models.md#recursive-references)
finds those cycles. An optional or a nullable reference is `*T` already
([optionality](#optionality)); a required, non-null one becomes `*T`, which is sent as `null` where
a caller leaves it nil; and an optional nullable one is `OptNil[*T]`.

Go breaks every reference on such a cycle rather than the fewest that would do. The fewest depend
on the whole graph — one type added elsewhere can change which reference is picked — and each pick
that moves changes a field's type for every caller. Nor does it break every by-value reference whose
two ends merely share a component: a cycle that passes through a list, a map or a union already
compiles, and a pointer on it would ask every caller to check for nil where nothing requires it.
A required, non-null reference is a pointer exactly when a by-value cycle passes through it, which
only a change to that cycle moves. T-20 holds the rule.
