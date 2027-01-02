# Constraints and validation

`LowerConstraints` reads `Constraints` on properties, parameters, scalars, models, maps, lists,
tuples and unions ([constraints](../../ir/constraints.md)), a union's bounds checking a value of the
kind each applies to whichever variant holds it
([unions](../../ir/unions.md#bounds-beside-a-union)). A value is held to the bounds of its carrier
and of every node along the reference the carrier names, each written once: a carrier holds a bound
only where its use owns no node, so a field over a model or a map finds its counts on that node
([annotations](../../ir/annotations.md#one-structural-home-per-declaration)). A model's counts are
the intersection of those of every model and map its composition brings, `ir.PropertyCountBounds`,
which `plan.Type` reads ([the flattening](../../ir/models.md#the-flattening)): a model's own
`Constraints` hold only what its schema writes, so a check reading them alone misses a mixin's
bound. An enum's bounds are its `Constraints` ([enums](../../ir/enums.md#bounds)). It *builds the
structure* of a type's check, which bounds apply to which of its members, as typed AST. Each target
has one validator, and its form is the target's: a method the type declares, a function generated
beside it, or one function of the runtime reading bounds the type carries. Each walks a value within
[the nesting limits](models.md#how-deep-a-value-nests), which a value holding itself would otherwise
pass. No field carries another library's metadata, a `validate:"…"` struct tag or a registration: a
validator following such tags is a second walker no limit bounds, and one ended the process on a Go
value holding itself (go-playground/validator v10.30.2, Go 1.27.3). Validation is therefore neither
pure boilerplate (the checks depend on the spec) nor free-form template logic: refine decides the
set of checks, and the individual check primitives (`checkMinLength`, `checkMultipleOf` on
`big.Rat`) are runtime helpers, by the line between [structure and
boilerplate](../emit/templates.md). Numeric bounds flow through `DecimalLiteral`, **never float64**,
so any constraint intersection the plan or a refiner performs (a scalar chain's bounds, `allOf`
bounds) compares them by `ir.Decimal`, never by a float or a rational, which cannot build
`1e1000001`. A `Pattern` a target's regex engine cannot honor is dropped with a `warning`
diagnostic, never silently mistranslated, and a constraint on a type only a user's type-table row
knows is left to the server with an info diagnostic ([type table](../contract/type-table.md)).

`LowerConstraints` also reads `Operation.ParamChoices` into the request type's check: one
check per choice, failing where the fields set belong to no single variant, or to none where the
choice is `Required`, and naming the choice and its variants
([choices among parameters](../../ir/operations.md#choices-among-parameters)).

## Check timing

The checks are the caller's to run. Each target gives a caller a way to check a value it built, a
request's type and each type it holds, and the SDK runs none of them itself but where a union's
decoder chooses by them (below):

- **A response is never checked.** It is what the server sent, and refusing it leaves the caller
  with nothing: a bound the document states wrongly would turn a call that worked into a failure.
- **A request is sent as the caller built it.** The server decides what it takes, and a document
  states a bound the server does not hold as often as the reverse. A client that refused first would
  leave its caller no way to make a call the server accepts.

A path parameter passed as an argument has no check: no value a caller builds holds it, since a
request type holds only the other inputs ([request shaping](requests.md)), and 1,233 of the golden
spec's operations that bound one have no request type at all (spec @490dda2e). Its method's
documentation states the bound, and the server holds it.

A target ships its checks whole or not at all. Were they only on the types whose schemas state a
bound, an API relaxing its last one would take away a declaration callers use. A first slice leaves
them out and says so once, as `emitters/<target>/unsupported-constraints` (M3a,
[milestones](../milestones.md)), since adding them later breaks no caller.

**A union's decoder is the one place the SDK runs a check.** Where several variants of a `oneOf`
admit a value and name as much of it, their constraints say which one holds it
([recognition](unions.md#variant-identity-and-recognition)), so the decoder asks them of each of
those, whether or not the target has checks a caller can run yet. The golden spec's
`zones_setting_value` lists two string variants only their bounds tell apart (spec @490dda2e). T-80
holds this section, and T-29 and T-36 the decoder's checks.
