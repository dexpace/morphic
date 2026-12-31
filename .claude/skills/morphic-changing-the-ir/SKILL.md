---
name: morphic-changing-the-ir
description: Use when changing anything under ir/ or pass/ (types, codecs, walks, irfacts, irverify, the passes), docs/ir or docs/emitters, the IRVersion constant, or a lowering that starts or stops filling an IR field or writes it a new value.
---

# Changing the IR

The IR is the ABI (`CLAUDE.md`, invariant 1). `docs/ir/README.md` maps what is normative for its
shapes, `CLAUDE.md` their Go representation, and architecture §2.5 how a change lands.

## Before writing it

1. Find the recorded decision: `docs/ir/boundaries.md#deliberate-exclusions`,
   `docs/ir/open-questions.md`, and the tracker, closed issues included
   (`gh issue list --state all --limit 1000 --search "<field or type>"`).
2. Name each `CLAUDE.md` invariant the change touches, and check the shape against every format
   `docs/ir-spec-matrix.md` covers, not only OpenAPI.
3. Name the job a consumer does with the shape and the fact about real input it rests on, and
   count that fact (`references/ir-lessons.md#measure-the-premise`).
4. Weigh designs differing in that fact, one outside the issue's framing
   (`references/ir-lessons.md#weigh-the-framing`), prototyping each emitter mechanism against its
   layer's requirements
   (`references/designing-emitters.md#prototype-against-every-requirement`), and write each loser's
   reason in `docs/ir` beside the winner.
5. Name the check that will hold it: an `irverify` rule, a codec test, a lint rule, or, for a rule
   in `docs/emitters`, a `T-<n>` in `docs/emitters/testing/mandatory-tests.md` the rule cites.
6. Name fields, kinds, values and codes by
   `.claude/skills/morphic-designing-code/references/design-rules.md#every-name-is-a-domain-term`.

Passes: architecture §2.2.

## What changes with it

- **Version.** Bump `IRVersion` as `docs/ir/ir-version.md` says. `TestIRVersion_PinsTheEncodedShape`
  and `TestIRVersion_HistoryRecordsEachGeneration` catch a shape change, and
  `TestIRVersion_PinsTheNames` a moved name: a canonical word sequence or a hint that an emitter
  renders an SDK identifier from (`docs/ir/ir-version.md`, "A change to a name moves it too").
  Renaming a Go declaration moves neither. A change of meaning with no change of shape, such as a
  lowering that starts filling a member, or a hint moved at a position
  `testdata/golden/openapi/hint_positions.yaml` does not write, is the bump no test sees: make it,
  with the row's `meaning`. `git diff origin/main... -- testdata | grep -E '^-\s*"(canonical|hint)"'`
  lists the names a branch moved. The bump's history entry lists each ID form and diagnostic code
  the change moves (`references/ir-lessons.md#entry-lists-moved-ids-and-codes`). A diagnostic shape
  change can also move `engine/report`'s `SchemaVersion`
  (`references/ir-lessons.md#report-schema-version`).
- **Other PRs.** After each merge moving a version, check no version repeats
  (`references/ir-lessons.md#version-collisions`).
- **Mentions.** A position only mentioning a type needs more than classifying
  (`references/ir-lessons.md#mention-is-no-use`).
- **Hand lists.** A new field, ID class or sum kind meets classification tests in `ir`, `ir/irverify`
  and `exhaustive` (`.golangci.yml`), listed in `references/ir-lessons.md`; a new field, each
  emitter document naming its struct
  (`references/designing-emitters.md#new-field-across-emitter-documents`).
- **Goldens.** A new namespace in a compiler's `Namespaces` rewrites every golden's `idSpaces`
  (`references/ir-lessons.md#new-id-namespace`).
- **Values.** A lowering writing a value a field never held, one a consumer switches on, or
  withdrawing one, changes no shape: bump for its meaning
  (`references/ir-lessons.md#widened-field-values`).
  A field naming another node bumps nothing (`references/ir-lessons.md#verdict-on-another-node`); a
  node changing kind at its ID bumps (`references/ir-lessons.md#kind-change-at-an-id-bumps`).
- **Old wording.** Amending a rule sweeps the sentences that stated it, code blocks included
  (`.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-prose-a-meaning-change-falsifies`).
- **Breaking.** A version bump's title takes `!`, and its commit and PR bodies say what an older
  consumer sees (`docs/ir/ir-version.md`, `morphic-shipping-prs`).

## References

- `references/ir-lessons.md`: version bumps, hand lists, namespaces, invariants, field
  values/predicates, flattened members, premises.
- `references/designing-emitters.md`: emitter design rules.
- `references/verifier-and-codecs.md`: what the verifier, text predicates and codecs reach and
  reject.
