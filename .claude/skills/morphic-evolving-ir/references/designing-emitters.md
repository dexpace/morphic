# Designing emitters

What a design in `docs/emitters` meets that its own text does not say: the inputs each rule reads,
the order its steps run in, the requirements of the layer a mechanism lives in, and the documents a
new IR field reaches.

## Check a design rule against every input it reads and its document's sibling sections
`design-rule-over-its-document`

- **Rule.** When an IR or emitter design states a rule, placement argument or step order, list
  its inputs from their declarations: each field of every IR type it reads, every `TypeKind` and
  enumeration value those fields reach, each kind's `docs/ir` page, and each sibling section of
  its document, cited, not restated
  (`.claude/skills/morphic-verifying-changes/references/derive-never-maintain.md#single-source-no-restatement`).
  Say whether each changes the answer, compiling a minimal spec for one the golden spec lacks.
  Check a step order by `references/designing-emitters.md#step-order-both-ways`.
- **Why.** A placement covered one per-target table and not its twin, an import step preceded the
  steps renaming what it imports (#1019), and #1329's rules missed fields, enumeration values,
  kind documents and restated sections (#1402).
- **Probe.** `go doc -all ./ir <Type>` and
  `awk '/^\040{0,3}(\140{3}|~{3})/{c=!c}!c&&/^#/{print FNR": "$0}' <document>`; an input
  with no stated effect is unchecked.

## Check a step order against what later steps change and declare
`step-order-both-ways`

- **Rule.** Check a step order both ways: what each step reads that a later one changes, and what
  each adds to that a later one declares. A step adding to a declaration runs after the step
  declaring it. Also take
  `references/designing-emitters.md#step-table-names-what-a-rule-changes` and
  `references/designing-emitters.md#derived-fact-after-its-input`.
- **Why.** An import step preceded the steps renaming what it imports (#1019). At #1340's
  `4cb221a80`, `docs/emitters/refine/steps.md` placed `LowerRedaction` before
  `BuildRequestShaping`, whose request types it gives a redacting form, and `MarkStability` before
  the steps declaring the methods it marks; reading only what each step reads passed both (#1630).
- **Probe.** List the order with
  `awk -F'|' '/^\| \140/{print NR": "$2}' docs/emitters/refine/steps.md`, and beside each step
  what it reads and adds to, against the steps after it, as the ordering paragraph of
  `docs/emitters/refine/pipeline.md` argues each placement.

## Name what a rule changes in every refine step table
`step-table-names-what-a-rule-changes`

- **Rule.** A rule in `docs/emitters` that changes what a refine step produces or reads names it in
  that step's row of `docs/emitters/refine/steps.md` and in each target's step table under
  `docs/emitters/targets`.
- **Why.** #1740 added per-variant `RequiredProperties` and `Redacted` to `plan.Type.Composed`, updating
  `LowerModels` and `ProjectVisibilityShapes` while leaving `LowerOptionality` and `LowerRedaction`
  reading the type's own `RequiredProperties` and `Redacted` alone (#1720).
- **Probe.** For each field the change adds to a plan type,
  `git grep -n '<field>' -- docs/emitters/refine/steps.md docs/emitters/targets` names every step
  row that reads it.

## Check every derived fact's producer and consumer against the step order
`derived-fact-after-its-input`

- **Rule.** A rule deriving a fact some step reads (a file, a unit, an import) from a fact another
  step settles (an identifier) names both steps and checks the pair against
  `docs/emitters/refine/steps.md`'s order.
- **Why.** #1738 at `01f5c2b28` derived a Go file name from a declaration's identifier while
  `ComputeImports` ran before `RenderCasing`, failing with `time redeclared in this block`; #1740
  left `LowerOptionality` and `LowerRedaction` reading stale fields (#1754).
- **Probe.** `git grep -nE 'ComputeImports|RenderCasing|ResolveCollisions|PlaceDeclarations' -- docs/emitters`
  beside each derived fact the change states.

## Prototype a specified mechanism against every requirement on its layer
`prototype-against-every-requirement`

- **Rule.** Prototype a mechanism a design document specifies on the target's own library, against
  every requirement the emitter documents put on the layer it runs in, not only the property it is
  for, and name each requirement's result in the document.
- **Why.** Three decode mechanisms in turn passed a prototype of their cost and failed a sibling
  document's requirement: builders could not reach a variant in another output unit, a second
  `json.WithUnmarshalers` replaced a caller's own, and Kotlin `@Contextual` fields threw under a
  caller's own `Json` (#1329); a `must|never|only` grep missed #1340's "every error message"
  (#1631).
- **Probe.** With `<layer>` each entry of `ls docs/emitters` the mechanism runs in,
  `grep -rnwE 'must|never|only|every|each|all|always' docs/emitters/README.md docs/emitters/contract docs/emitters/testing docs/emitters/<layer> docs/emitters/targets/<target>`
  lists the candidate requirements; each that bears on the mechanism has a prototype run, or is
  unmet.

## Shape a declaration from what an additive change leaves alone
`declaration-reads-its-definition`

- **Rule.** A plan fact that shapes a declaration, such as a closed sum against a struct of
  pointers, reads what adding a member, a variant or an operation leaves as it was, such as the
  type's value type and row, never one member's value or the operations reaching it. Where it
  must read a fact such a change moves, the document names that fact and the break it causes the
  declaration's callers.
- **Why.** A fix to #1329's member rule read which way a union travels, so a new operation would
  flip its form; an enum lowered as text once a member passed `int64` would turn
  `type Code int64` into `type Code string` (#1334).
- **Probe.** Add a member, a variant and an operation to a fixture: the declaration's form holds,
  or the document names its break.

## Read every emitter document naming a struct that gains a field
`new-field-across-emitter-documents`

- **Rule.** When an `ir` struct gains a field, read each document under `docs/emitters` naming the
  struct, in prose or code, its plan, refine, target, surface-verification and mandatory-test
  documents among them, and state in each how it handles the field or ignores it. A rule
  that changes updates or adds its `T-<n>` in `docs/emitters/testing/mandatory-tests.md`. A
  `TypeID` position also takes `references/ir-lessons.md#reference-lists-in-documents`.
- **Why.** #2354 added `Enum.Constraints` and `Discriminator.DecodeOnlyRoutes`, and ten documents
  across those layers disagreed through its `87338c76` and `dbb5aa18` (#2506).
- **Probe.** `git grep -l -i -w -E '<struct>' -- docs/emitters`, the struct spelt by
  `references/designing-emitters.md#struct-as-documents-spell-it`, lists them. At `be54d0d3^`, for
  `enums?` and `discriminators?`, it lists 41, the ten among them; the Go names (`git grep -l -w`)
  miss `docs/emitters/surface-verification.md`, `docs/emitters/testing/mandatory-tests.md` and
  both targets' `types.md`.

## Search documents for a struct as they spell it, not as Go names it
`struct-as-documents-spell-it`

- **Rule.** A search of `docs/emitters` for an `ir` struct matches it as prose writes it,
  ignoring case and whole words only: the words of its Go name joined by an optional space or
  hyphen, and the last word in both numbers, `s?` after a singular, `(y|ies)` for one ending in
  `y`, and a plural name's singular beside it, as `constraints?` for `Constraints`.
- **Why.** Reviewing #2543, `httpbindings\?` missed the documents writing "HTTP binding", and
  `propertys?` those writing "properties", and `constraintss?` those writing "constraint" (#2543).
- **Probe.** At `3146099`, `git grep -l -i -w -E 'http[ -]?bindings?' -- docs/emitters` lists 16
  documents where `httpbindings?` lists 10, `propert(y|ies)` 36 where `propertys?` lists 32, and
  `constraints?` 30 where `constraintss?` lists 25.
