# Morphic as a Go library

The pipeline the [`morphic` command](cli.md) runs is available as a Go package. `engine.New` builds
the default engine: every built-in compiler, the default IR passes and the built-in targets.
`engine.WithCompilers`, `engine.WithPasses` and `engine.WithEmitters` replace those sets, so an
embedder can run a pass or target of its own, composed with `engine.Passes` (the default list in
order) or `engine.Emitters`; a pass changes a document through an `ir.Editor`. `Run` reads the
spec, no further than a compiler would read it, asks the registered compilers which one recognizes
it, compiles, and runs the passes in order, each over the document the one before it returned.

```go
eng, err := engine.New()
if err != nil {
    return err
}

res, err := eng.Run(ctx, "openapi.yaml", engine.RunOptions{
    CompilerOptions: map[string]string{"grouping": "path-prefix"},
})
if err != nil {
    return err // misuse, I/O or a broken contract; problems in the spec arrive as diagnostics
}

// The CLI's own rendering, one finding per line, each one no rule accepted.
r := report.Report{Sources: res.Sources, Findings: res.Findings, UnusedRules: res.UnusedRules}
if err := report.WriteText(os.Stderr, r, report.TextOptions{}); err != nil {
    return err
}
if res.Failed {
    return errors.New("the spec has problems") // no document, or a diagnostic at FailOn
}

// Canonical, deterministic bytes, replacing the file atomically as `-o` does.
return output.ReplaceDocument(ctx, "api.ir.json", res.Document, output.Compact)
```

## Inputs

`RunSpec` compiles a spec held in memory, such as an edited buffer, as the file at its path, and
reads every other document from disk as `Run` does. `RunSources` compiles sources already in memory:
the first is the spec, every source is a document its references or its settings may name by its
`Path`, and nothing else is read, so a spec split across files compiles without a file written.
`RunDocument` runs the passes over a document already compiled, such as one decoded from a file,
and then judges and generates targets as `Run` does.

## Output

`engine/report` renders the findings and `--explain` (`report.Explain`) exactly as the CLI prints
them, and `engine/output` writes a document as the CLI does: to a stream whole or not at all, or to
a file replaced atomically. Both take the run's context, and a write it cancels leaves no partial
document behind.

## Options

Options go in either as text through `RunOptions.CompilerOptions`, the CLI's `--compiler-option`
vocabulary, or as a typed value such as an `openapi.Options` through `RunOptions.FormatOptions`; set
one or the other, not both.

`RunOptions.DisablePasses` turns passes off by name (`engine.ValidatePass` names the `validate`
pass), and a name no pass carries fails the run with `engine.ErrUnknownPass`.

The structural duties only `irverify` checks are left to the harness, unless `RunOptions.Verify` is
set: it holds each stage's document to them, and the findings each stage reports, and each pass to
leaving its input alone, and fails the run with an `*engine.VerifyError` listing what broke.

`engine.WithCache` answers a run from an earlier one with the same inputs, skipping detection, the
compile and the passes; `cache.NewDir` is a store on disk and `cache.BuildID` names the running
build. A cache that fails reports on `Result.CacheErr` and never fails the run
([Architecture](architecture.md) §2.6).

## Errors and the verdict

A Go error from `Run` means misuse, I/O or a stage breaking its contract. Everything wrong with the
spec itself, including a spec no compiler can lower, is a diagnostic in the result, with a nil
`Document` when nothing could be lowered.

A compiler breaking its contract, say by returning a document whose source table does not describe
the spec, or by panicking, fails the run with an error wrapping `compilers.ErrContract`; a pass
doing so fails it with one wrapping `passes.ErrContract`; and a target doing so fails it with one
wrapping `emitters.ErrContract`. A panic arrives as a `*panicguard.PanicError` in the chain, which
keeps the value and the stack beside the one-line message. A stage that ignores `ctx` holds `Run`
until it returns, and the run then fails with the context's error, whatever the stage returned.

`Result.Failed` is the engine's verdict, the one the CLI's exit status reads: a run fails when it
lowered no document, or when a finding no rule accepted is rated at `RunOptions.FailOn` or above,
which is `error` unless set to `warning`, `info` or `none`. A failed run still carries its document
and every diagnostic.

## Triage

`RunOptions.Triage` takes the [triage](cli.md#triage) rules, as `triage.Rule` values or read from a
file by `engine.ReadTriage`; a rule `triage.NewRuleset` refuses fails the run with an error wrapping
`triage.ErrInvalidRule` before the spec is read. `Result.Diagnostics` holds the run's findings as
their stages reported them — `Result.Document.Diagnostics` keeps the compile and pass findings,
which lead it, while a generating run appends its own findings to `Result.Diagnostics` alone — and
`Result.Findings` holds the same findings as rated, index for index, each with the rule it met;
`Result.UnusedRules` lists the rules that matched none, where the run ran everything that reports
their code ([the CLI's rule](cli.md#triage)): a run naming no target lists none of a code only
generating reports, and a target counts as one that did not run where an error reported for it left
nothing planned under its root (`WritePlan.Refused`). The rules are applied once the run is in hand,
so a cached run is rated by the rules of the run it answers. `report.WriteText` renders the findings
as the CLI's text does, and `report.WriteJSON` as its JSON report.

## Generating

A run generates SDKs where it names targets: `RunOptions.Targets` lists the keys of the targets to
run, `RunOptions.Project` is the [project configuration](emitters/contract/project.md) holding each
one's output root and options, and the plan's policy, and `RunOptions.ProjectDiagnostics` is the report
that came with it. `engine.ReadProject` reads a project file, as `ReadTriage` reads a triage file:
no further than 16 MiB, a regular file and never a URL, a relative output resolved against the
directory holding the file, its symlinks resolved, and returns the project and its upgrade report,
which go into the run as they are. A project built in Go starts its policy from `plan.DefaultPolicy`
rather than transcribing it.

```go
proj, projectReport, err := engine.ReadProject(ctx, "morphic.json")
if err != nil {
    return err // a file that cannot be read, or a project project.Decode refuses
}

eng, err := engine.New(engine.WithEmitters(myTarget))
if err != nil {
    return err
}

res, err := eng.Run(ctx, "openapi.yaml", engine.RunOptions{
    Targets:            []emitters.TargetKey{"go"},
    Project:            &proj,
    ProjectDiagnostics: projectReport,
})
if err != nil {
    return err // misuse, I/O, a target the registry lacks or a configuration it refuses
}
if res.Failed {
    return errors.New("the run failed") // and nothing was planned to be written
}

// One plan per target, in byte order of key; each writes its own root.
for _, planned := range res.WritePlans {
    if err := artifacts.Apply(ctx, planned); err != nil {
        return err
    }
}
```

Every target is configured before the spec is read, so a fault in the invocation costs no compile.
`Targets` without a `Project` fails the run with `engine.ErrTargetsWithoutProject`, and each of
these fails it too, the first that applies: `ProjectDiagnostics` without a `Project`; a finding in
`ProjectDiagnostics` that `project.CheckUpgradeReport` does not admit, or that breaks the IR's rules
for findings, a `*engine.VerifyError`; a project `project.Validate` refuses; output roots that overlap
once each is resolved through symlinks, including dangling symlinks, up to 40,
`project.ErrOverlappingRoots`; a key named twice; then, key by key in byte order, a key no registered
target has, with an error wrapping `emitters.ErrUnknownTarget` that lists the targets a caller may
name, or one the project does not configure, `emit.ErrUnconfiguredTarget`; and only once every key
passed, a configuration its target refuses. So no target is configured while a key is wrong. A run
naming no target is the compile it was, though its `Project` is still validated and its
`ProjectDiagnostics` still held to the upgrade reports `project.Decode` returns
(`project.CheckUpgradeReport`) and the IR's rules for findings, since a caller's malformed input is
refused rather than ignored.

A run generates only where the findings its passes leave have not failed it: the document's findings
are judged first, and a run they fail is the compile it was, holding nothing of the project or the
targets. A run they pass builds the plan once, hands every target the same document, facts and plan,
generates each in byte order of key, and plans each target's writes against its output root, reading
the root and writing nothing. Its findings are then, in this order: the document's;
`ProjectDiagnostics`; each target's lifecycle warning (`engine/target-experimental`,
`engine/target-sunset`) and upgrade report, in key order; the plan's; each generation's, in key
order; and each write plan's, in key order. One verdict over all of them sets `Result.Failed`, so a
lifecycle warning or a planning finding fails a run only at a threshold that rates it, and only once
every target has generated and every root has been read. `Result.Diagnostics` and `Result.Findings`
hold the whole list, index for index; `Result.Document.Diagnostics` keeps only what the compile and
the passes reported, which lead it, so a document saved and run again through `RunDocument` carries
no earlier run's target or write findings as its own.

`Result.Generations` holds each target's generation, in key order, whenever the compile passed its
verdict, even when the post-generation verdict then fails the run. `Result.WritePlans` holds one
`artifacts.WritePlan` per generation, in the same order, only when the final verdict passed, and is
nil on any failed run, so nothing a failed run planned can be written. A write plan is data and
holds nothing open: `WritePlan.Root`, `WritePlan.Target`, and `WritePlan.Writes`, `WritePlan.Prunes`
and `WritePlan.Edited`, the paths of each kind in byte order, a temporary file an interrupted write
left not among `Prunes`, are what the CLI's summary reads, with `WritePlan.Refused`, which
tells a root left as it was because of an error from one already up to date, as neither plan writes
or prunes. A plan that drew an error, such as a file in the root the target did not write and would
overwrite, holds no write at all, so under the `none` threshold, or a triage rule rating that code
below the threshold, the other roots are written and that one is left untouched. Project,
target-lifecycle, configure-upgrade and write-plan findings carry `ir.NoSource` and name no node, so
a triage rule can rate them by code but accept none; plan and target-generation findings that name a
spec pointer or an IR node can be accepted like any other.

`artifacts.Apply` carries a write plan out and decides nothing: what it writes and prunes is what
`Plan` reconciled. It verifies every recorded path again first and fails with
`artifacts.ErrRootChanged`, before writing anything, where the root changed since it was planned; it
then records what it is about to do, prunes, writes each file atomically and records the result last.
A change it encounters later, such as a directory filled at a write's path, stops it with
`ErrRootChanged` as an interruption does, and a write that is interrupted, by a signal, a crash or a
full disk, recovers on the next run that writes that root ([write /
integrate](emitters/write-integrate.md#every-write-is-planned-before-the-verdict)). A caller decides
whether and when to write; the CLI's `generate` is one such caller.

`engine.Emitters` returns the built-in targets, none until the first lands, and
`engine.WithEmitters` replaces them, as `WithCompilers` replaces the compilers; `New` registers
each, and a target the registry refuses is an error naming its position. A cache keeps the compile
alone: a run it answers still configures, generates and plans its writes.
