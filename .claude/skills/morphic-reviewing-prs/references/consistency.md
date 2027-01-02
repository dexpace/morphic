# Consistency

The angle that holds the change to the ways the codebase already has, its idioms, vocabulary and
meanings, so a reader who knows one part reads the next without relearning. It loads
`morphic-checking-style`, whose departures say where this repository differs from the guide, and
`morphic-designing-code`, whose table names the code to copy. Consistency is `CLAUDE.md`'s last
tiebreaker: matching the code around it never defends what is unclear or wrong there.

1. For each construct the change writes (an error, a diagnostic, an option, a walk, a limit's
   charge, a test, a doc comment), find how the nearest code writes the same thing, in its package
   first, and hold the change to that idiom (`references/consistency.md#match-the-codebase`).
2. Hold each name to the one its package, `docs/ir`, `docs/compilers` and `docs/emitters` give the
   same concept (a second name is a finding; where theirs is no domain term, the change takes the
   domain's, renames the documents' with it and files the code it leaves alone, by
   `.claude/skills/morphic-designing-code/references/design-rules.md#domain-terminology`),
   and to its near-synonyms and the names bound to the same function type in every package, written
   out or named (`references/consistency.md#one-shape-one-name`,
   `references/consistency.md#list-a-named-types-bindings`). Hold each rule a change
   writes into `docs/ir`, `docs/compilers` or `docs/emitters` to every statement of the same rule
   elsewhere under `docs/`, found by the construct's vocabulary
   (`git grep -n -F -e '<construct>' -- docs/`); a disagreement is an `issue:`.
3. Hold each meaning to the codebase's: what nil, empty and absent say, what a severity does to a
   run, which tag a field takes, how an ID is derived.
4. Sweep every name the change renames or deletes (`references/consistency.md#renamed-names-leave-no-trace`,
   `references/consistency.md#pattern-rename-rewrites-prose`).
5. For each skill rule the change adds, moves or rewords, read its heading, and a key the change
   writes, against its Rule's scope and find what routes a reader to it, and hold each `SKILL.md` topic line the change
   shortens to every rule its file holds
   (`.claude/skills/morphic-curating-skills/references/rule-format.md#heading-matches-the-rule`,
   `.claude/skills/morphic-curating-skills/references/rule-format.md#each-rule-is-routed`).

The matrix is each construct and name the change writes, with the example it was held to, and each
skill rule it adds, moves or rewords, with what routes to it.

## Match the form and the meaning the codebase gives a construct
`match-the-codebase`

- **Rule.** For each name and construct the change writes, find the codebase's own, in its package
  first, and match both its form (the grammar its neighbours' names take, such as an adjective or
  predicate for a bool and a verb for a mutator) and its meaning, as the form alone misleads. A
  neighbour's name that is no domain term is not matched
  (`.claude/skills/morphic-designing-code/references/design-rules.md#term-an-engineer-would-use`).
  A departure better by `CLAUDE.md`'s style order is argued in the PR, and the sites still written
  the old way are filed.
- **Why.** Names first chosen for #562 broke the grammar their neighbours set, among them a bool
  field named as a verb where the package's bools are adjectives or predicates (#562).
- **Probe.** For each new name, grep the package's names of the same kind and compare their form.

## Give one shape one name across packages, and a recurring function type a named type
`one-shape-one-name`

- **Rule.** For each function type a change writes, list the names the module binds it to, and
  read each name the change declares against its near-synonyms in every package
  (`references/consistency.md#list-a-shapes-names`). One shape under several names is a finding,
  unless its sites mean different things
  (`.claude/skills/morphic-designing-code/references/design-rules.md#share-only-what-means-the-same`):
  the shape takes one name, and a function type written out at several sites takes a named type.
  Existing sites the change does not need are filed, not renamed in it.
- **Why.** `func(ir.TypeID) (ir.TypeDef, bool)` was written out 25 times in production, bound as
  `node` and `resolve` and declared as `Node`, `resolve` and `Type`. Later work added five more
  names for it, each new only in its own package, and every check stayed green (#2396).
- **Probe.** `references/consistency.md#list-a-shapes-names`'s commands, over the change's function
  types and names.

## List a function type's names and a name's near-synonyms
`list-a-shapes-names`

- **Rule.** Rank the function types written out most:
  `git grep -h -o -E 'func\([^()]*\) (\([^()]*\)|[][*A-Za-z0-9_.]+)' -- '*.go' ':!*_test.go' | grep -v -E 'func\(([a-z_][A-Za-z0-9_]*, )*[a-z_][A-Za-z0-9_]* [^,)]' | sort | uniq -c | sort -rn | head`.
  With `p` and `r` matching one's parameters and results, list its names (`return` marks a
  returned closure, `func` a passed literal):
  `git grep -h -o -E "[A-Za-z_][A-Za-z0-9_]*(( +| *[:=]+ *)func\(([a-z][A-Za-z0-9_]* )?|\([a-z][A-Za-z0-9_]* )$p\) $r" -- '*.go' | grep -o -E '^[A-Za-z_][A-Za-z0-9_]*' | sort | uniq -c`.
  A name's near-synonyms are functions taking those parameters, named from its family
  (`lookup|resolve|find|node|registered|get`, `read|reading|reader`, `keep|kept|keeper`):
  `git grep -n -i -E '^func (\([^)]*\) )?[A-Za-z]*(<family>)' -- '*.go'`.
- **Why.** These found the type lookup's 25 production spellings and names across packages
  (#2396).
- **Probe.** At `9cd5f6b7`, with `p='(ir\.)?TypeID'` and `r='\((ir\.)?TypeDef, bool\)'`, the
  second prints `node`, `Node`, `resolve`, `return` and `Type`.

## List the names a named function type is bound under
`list-a-named-types-bindings`

- **Rule.** A function type given a named type, as `ir.TypeLookup`, escapes
  `references/consistency.md#list-a-shapes-names`, whose commands match `func(` written out. With
  `T` the named type, list the parameters, fields and variables bound to it (`return` marks a
  returned value):
  `git grep -h -w "$T" -- '*.go' ':!*_test.go' | grep -v -E '^[[:space:]]*//' | grep -o -E "(^[[:space:]]+|[(,] *)[a-z][A-Za-z0-9_]* [].*[]*([A-Za-z0-9_]+\.)?$T\b" | grep -o -E '[a-z][A-Za-z0-9_]* [^ ]+$' | cut -d ' ' -f 1 | sort | uniq -c`.
  More than one name is a finding by `references/consistency.md#one-shape-one-name`.
- **Why.** At #2354's `4155fde8e`, the bindings of `ir.TypeLookup` split across `lookup`, `node`
  and `resolve`, which `references/consistency.md#list-a-shapes-names` could not list (#2490).
- **Probe.** At `3146099`, `T=verifier` prints `verifier` and `verify`, and `T=TypeLookup` prints
  `lookup` alone.

## Sweep every renamed or deleted name from the code, not from memory
`renamed-names-leave-no-trace`

- **Rule.** Build the rename map from the code with git's word diff,
  `git diff --word-diff --word-diff-regex='[A-Za-z_][A-Za-z0-9_]*' "${main:?}"...HEAD -- '*.go'`,
  which prints a renamed identifier as `[-old-]{+new+}` and a deleted one as `[-old-]`, fields,
  methods and locals included, where `^-(func|type) ` lists only deleted declarations. Run
  `git grep -nw` for each old name across comments, documents and `Test<Old>_` names; search single
  English words (`None`, `Site`) per directory where they no longer name an identifier. Also apply
  `references/consistency.md#pattern-rename-rewrites-prose`.
- **Why.** #1725 left `groupFor` in untouched `callbacks.go` (#1727); #2130 (`0cf8e899e`) left
  `Elems` across 85 lines in 49 files and 22 test names while `^-(func|type) ` matched nothing
  (#2146).
- **Probe.** After `git fetch origin refs/pull/2130/head`, the word diff from `a22fdf935^` to
  `0cf8e899e` prints `[-Elems-]{+ElementTypes+}`, and
  `git grep -nw 'Elems' 0cf8e899e -- ir/types.go` hits four comment lines.

## Check pattern renames in comments and wording sweeps in identifiers
`pattern-rename-rewrites-prose`

- **Rule.** For a rename applied by pattern, map each changed comment line back through the reverse
  rename: a line that no longer reads as before is prose the rename rewrote, especially for
  English-word identifiers (`at`, `doc`, `place`). A wording sweep also greps the identifier
  spelling (`git grep -niE 'referent ?has'`), not prose alone.
- **Why.** #1665's pattern rename of `at` to `place` rewrote three comment lines ("ended place,",
  fixed in `bf2d65eca`), and a case-sensitive prose sweep for "referent has" missed a test named
  with `ReferentHasIt` (#2146).
- **Probe.** Reverse-map changed comment lines of a pattern rename, and run
  `git grep -niE '<word1> ?<word2>'` for wording sweeps.
