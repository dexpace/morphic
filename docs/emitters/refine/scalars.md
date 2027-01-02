# Containers, scalars, external types

- **Containers**: `List`/`Map`/`Tuple` are real IR nodes with IDs, so `List<Map<K,List<T>>>`
  composes cleanly; constrained lists and maps keep their bounds; `List.Encoding` (packed/expanded)
  reaches the serializer; a nil `Map.Key` is a string key, and any other is its value as text ([a
  map's key](../contract/type-table.md#a-maps-key-is-text)); tuples take a positional form whose
  positions past `Constraints.MinItems` are optional and whose `Rest`, when present, trails them,
  and an encoder refuses a position set past one left unset, which the wire cannot tell apart.
- **Scalars**: the plan walks `Base` transitively once (`plan.Type.Scalar`), holding the chain's
  `Constraints` as one intersection and merging its `Encoding` ([a scalar's
  chain](../plan/types.md#a-scalars-chain)), so the SDK, its docs and its mock read one chain;
  `ResolveScalarChains` lowers each use by what it found, checking every entry of the intersection,
  the root typed by the type table ([type table](../contract/type-table.md)).
  Nil-base scalars (GraphQL custom) go to the opaque-scalar strategy (a Go newtype), never a
  fabricated chain.
- **A scalar declares nothing.** Each use of a named scalar, or of an anonymous one, is typed by its
  chain's root, as a use of the root itself is: a component `ZoneID` over a string is a string
  wherever it is used. So is a named alias over the conjunct deciding an `allOf` no object satisfies
  ([models](../../ir/models.md#an-allof-no-object-satisfies)), and a `Model` whose `Base` is no
  model ([lowering table](lowering-table.md)). What the scalar states goes with each use: the
  constraints of its chain are checked there, as a member's own are ([constraints](constraints.md)),
  its encoding picks the row of the [type table](../contract/type-table.md), a sensitive one redacts
  the position ([redaction](redaction.md)), and its name and description are part of the
  documentation of what uses it. A use's own reference says whether it admits null, a `Base`'s
  `Nullable` along the chain saying nothing of the use ([aliases](../../ir/scalars.md#aliases)), but
  a chain ending at the top type, which admits every value.

  A type of its own, `type ZoneID string` in Go and a class in Kotlin, serves its callers badly. A
  spec that names one identifier twice, as a document stitched from several does, gives two types
  for one value, and an SDK whose own results do not fit its own parameters: the golden spec types
  the required parameter `account_id` 87 ways across 2,895 operations, and one component types an
  account's ID, a zone's and a DNS record's alike, so the types caught few mistakes and refused
  ordinary calls (spec @5b7e5e40, morphic @dafb5a08). A revision that renames the component, or
  replaces an inline `string` with a `$ref` to one, also broke callers with no change on the wire.
  An alias of the root's type refuses nothing, and gives callers a second name to write, which
  breaks them when the component goes. A spec that names one scalar for each entity loses a check
  here; a hint asking for a declared type would be additive, and no target has one.

  A nil-base scalar is outside this rule: it has no root to be typed by, so it declares its opaque
  type (above), or in TypeScript is `unknown` at each use. An enum is outside it too, one that is
  open over `bool` aside ([enums](enums.md)): it declares a type of its own, and on Go and Kotlin
  that type's codec, writing each member's wire form and comparing a value with the members as JSON
  does ([enums](enums.md#a-member-on-the-wire)).
- **External** ([containers](../../ir/containers.md)): `External{Identity, Package, MinVersion}`
  becomes the type its type-table row names for `Identity`
  ([type table](../contract/type-table.md)), imported with the row's `Imports` and required at its
  `Dependency` — imported, not generated. `Package` and
  `MinVersion` name what the source format imports, which a built-in row may follow; they cannot
  name a target's type, so a row is what maps an identity. An identity with no row (`erlang:pid`,
  `erlang:fun`) gets the passthrough/opaque strategy and a `warning` diagnostic, never an `any` that
  reports nothing.
