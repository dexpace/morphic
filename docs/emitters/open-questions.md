# Open questions (tracked for implementation)

1. **Plan-fact vs refine-fact boundary.** Settled in [plan fact or refine
   fact](plan/plan-or-refine.md), before the plan layer is built, since three first targets test it
   from M3a. It moved the parameter-passing shape out of the plan and removed the fields that copied
   what the IR states.
2. **Target-AST granularity.** Settled in [the target
   AST](refine/target-ast.md#one-node-per-declaration-and-a-record-for-each-body): one node per
   declaration, and a function's body a record of the decisions it writes out, which the printer
   renders. Method *bodies* that are pure boilerplate (the pager's fetch loop, the retry loop) stay
   in the runtime. Which kinds of body a target has is the target's.
3. **A target's own content preference.** The `json > form > multipart > binary` default is a shared
   plan helper (resolves [open question 3](../ir/open-questions.md)), and [one
   choice](plan/responses.md#one-choice) settles how it breaks a tie, but a target that wants a
   different primary needs a clean override path that does not fork the plan. Leaning: an override
   on `plan.Policy`, since the choice is document-neutral.
4. **Protocol-view neutrality.** The `BindingView` and target-AST `MethodKind` must be designed
   against the full binding matrix (HTTP/RPC/message/GraphQL/OTP) from day one, or they ossify
   around HTTP the way Kiota's model did. The first targets' traces are HTTP-heavy; the
   RPC/messaging targets are the real test. Revisit when the second-protocol emitter lands (tracks
   [open question 6](../ir/open-questions.md)).
5. **Manifest granularity for merge.** Whether the entity→symbol map keys at property level (not just
   type/op level) to support field-level additive merge, or leaves sub-type merge to the
   merge adapter. Decide when write/integrate (M4) is built.
6. **Surface behavioral channel scope.** The channel's question and its first rules are set
   ([surface verification](surface-verification.md#severity-seeded)). Which changes beyond them
   (e.g. a `Retryable` flip, an idempotency change, a tightened constraint) it reports, and at which
   verdict, is decided when surface verification (M4) is built against real cross-revision diffs.

7. **Behavior server distribution.** The server T-14 runs against is Go in this repository, and
   two of the first targets are tested in another language. Here that is settled: a gate run builds
   the server from the revision it checked out, so the server and its workflows are of one revision,
   and each target's suite starts it as a child process and reads its address from what it prints.
   How an SDK's owner would run it outside this repository, as a released binary or a container
   image, is still open.
8. **Kotlin Multiplatform's unit size.** The [size check](refine/output-units.md#the-size-check)
   needs a default limit on a Gradle module's declarations for each target. Go's and Kotlin/JVM's
   are set from measured builds ([scale](targets/kotlin/scale.md#a-modules-declarations)).
   Multiplatform's is set by the Kotlin/Native framework build when that target is built, and moves
   only with an options version, as every default does ([target options](contract/options.md)).
9. **What checks a constraint in Go.** When a check runs is settled ([when a check
   runs](refine/constraints.md#when-a-check-runs)), and Go ships none until its form is. One form is
   a `Validate` method on every model, ordinary code a caller can read, which no longer has a method
   on every model to carry its walk's limits through. The other is one function of the runtime that
   reads bounds each type carries, and adds no method. Three measurements over the golden spec
   settle it: what each adds to a build, that a program importing one operation links in no other
   type's checks, and that the walk ends on a value holding itself.
