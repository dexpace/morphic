# Type and package size

How a type stays under the method cap, a package splits by phase and a struct lays out its fields.
`references/design-rules.md#functional-core` says when a type or a package splits.
`scripts/declarations.py` reads each declaration through Go's parser, so a wrapped signature counts.

## Count a same-package function or method reading a type's fields toward its cap
`function-or-method-over-a-type-counts`

- **Rule.** A function in a type's package, or another type's method there, taking the type or its
  pointer and reading its fields counts toward its method cap, as it could be a method; another
  package's, as each lowering over `schemactx.Context`, counts for none. A promoted field's read counts
  for the outer type, and marks a function that could take the part.
  `references/type-size.md#leave-a-type-by-a-counted-narrower-input` sheds one; #2377 would check
  the count in `internal/archtest`.
- **Why.** `reftable`'s `binder` held 20 methods and 15 functions over it (#2365). A first-parameter
  count is evaded by reordering parameters (#2377); a line-based one, missing wrapped signatures and
  other types' methods, listed 18 of 38 functions taking `nodePlacement` at #2354's `77dde745d`
  (#2473).
- **Probe.** `python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py method-cap <dir> <Type>`
  ends with the rule's count, a floor whose gaps the script's docstring lists.

## Shed a function from a type by giving it the narrower input it reads, and count that input
`leave-a-type-by-a-counted-narrower-input`

- **Rule.** A type over the cap sheds a function by giving it the narrower input it reads, not by
  making a method a function over the same type. A narrower input made a type counts too: one
  starting within five of the cap took the problem along. A few-field value many functions take is
  a parameter object in a package of its own, as `schemactx.Context` is, or its functions split by phase
  (`references/type-size.md#split-a-package-by-phase`).
- **Why.** #2081 moved `admission`'s methods to `schemactx.Context`; `binder`'s 20 methods beside 15
  functions read as convention (#2365); #2354's splits bore `placedPosition` and `writtenAllOf`
  at 16, the probe counting the old types alone (#2475).
- **Probe.** `method-cap` (`references/type-size.md#function-or-method-over-a-type-counts`) at
  `-r origin/main` and in the tree: the old type's count falls, each new type's is under 15.

## Split a type by narrowing arguments, never by rebuilding the whole from its part
`split-narrows-never-rebuilds`

- **Rule.** A split handing functions an embedded part narrows each argument. Where code holding
  only the part calls a function still taking the whole, that function is narrowed too, or the code
  keeps the whole: a literal `whole{part: p}` leaves every other field zero, and an assignment to a
  selected part leaves them stale, both building and vetting clean. No linter `.golangci.yml`
  enables reports a literal leaving fields out.
- **Why.** On #2354, `nodePlacement{placedPosition: ...}` passed `go build` and `go vet` while
  dropping the `homes` its callee read; the suite failed at that site, and passed at another where
  no test reached the field read (#2476).
- **Probe.** This lists each rebuild a change adds, each justified or removed:
  `git diff origin/main...HEAD -U0 -- '*.go' | grep -nE '^\+.*<Whole>\{([[:space:]]*$|<part>:)|^\+.*\.<part> = '`.

## Probe a grown package's phases, and split one past 300 free functions
`split-a-package-by-phase`

- **Rule.** A package past 300 free functions splits by phase: read, build, keep and report
  (#2408 splits `schema`). Probe each grown package, marking phases by a parameter (`schema`'s
  builds take `*compilerkit.TypeInterner`, its reads `*schemaast.NormalizedSchema` without it); a listed file mixes
  phases where something besides its build calls a read.
  `TestRegistryFreeFiles_NameNoRegistry` holds its listed `schema` files free of `compilerkit.TypeInterner`;
  a cross-package measure waits for a proxy omitting a build's reads of its own source.
- **Why.** `schema` reached 755 free functions, 21 of its 55 files mixing phases, under the method
  cap (#2398). A probe reading `func` lines missed wrapped signatures (#2496), and its
  `git ls-files` exclusion listed test files: 2,952 free functions where 1,281 are (#2537).
- **Probe.** This prints the free functions, then each mixed file:
  `python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py phases <dir> '<build>' '<read>'`.

## Order a new or grown production struct's fields to `fieldalignment`'s optimal size
`fields-in-optimal-size-order`

- **Rule.** A production struct a change adds or grows orders its fields to `fieldalignment`'s
  optimal size, `ir` structs included, over a document's order: goldens move with JSON v2's member
  order, the shape pin and `IRVersion` do not. Reorder by hand, each field with its comment, which
  `-fix` deletes. #2300 would add the lint.
- **Why.** #1388 packed `ir.HTTPBinding`, a revert to `docs/ir`'s order undone at the maintainer's
  request, moving 50 goldens; `-fix` stripped a planted struct's field comments (#2468).
- **Probe.** Over each touched package,
  `go run golang.org/x/tools/go/analysis/passes/fieldalignment/cmd/fieldalignment ./<package> 2>&1 | grep 'optimal size' | grep -v '_test.go'`
  names none the change adds or grows, and
  `git diff origin/main...HEAD -U0 -- '*.go' | awk 'match($0,"//.*"){n[substr($0,RSTART)]+=(/^-/)-(/^[+]/)} END{for(c in n)if(n[c]>0)print c}'`
  prints no field comment, though it misses one left at another field or also added elsewhere.
