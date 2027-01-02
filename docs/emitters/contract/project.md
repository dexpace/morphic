# The project configuration

A run that generates needs, for each target, its options and where its files go, and for all of
them the policy the plan is built under. Flags cannot carry that: options are structured and each
target's own, and the engine needs the configuration of a target the run does not name, as a docs
target's sample targets are ([docs and
mocks](../docs-and-mock.md#samples-come-from-the-sdk-emitters)). So a run reads them from one
document, the project configuration, which its caller names.

```json
{
  "version": 1,
  "planPolicy": { "version": 1 },
  "targets": {
    "go": { "output": "sdk/go", "options": { "version": 1, "module": "example.com/sdk" } }
  }
}
```

```go
package project

type Config struct {
    PlanPolicy plan.Policy                   // what the plan is built under (../plan/policy.md)
    Targets    map[emitters.TargetKey]Target // each target the project configures
}

type Target struct {
    Output  string         // the target's output root, absolute
    Options jsontext.Value // the target's own configuration, undecoded (options.md)
}

// Decode reads a project configuration. directory is the absolute path a relative output is
// resolved against.
func Decode(raw []byte, directory string) (Config, []ir.Diagnostic, error)

// Validate holds a project config to what every run needs of one, however it was built.
func Validate(config Config) error
```

- **Named, never discovered.** The command that generates takes the file's path, and nothing
  searches a working directory or its parents for one. A run that found its configuration by where
  it was started would generate two trees from one command line, started in two directories. A
  relative `output` is resolved against `directory`, the directory holding the file, for the same
  reason, and never against the working directory; `Decode` refuses a `directory` that is empty or
  relative (not `filepath.IsAbs`). The engine reads the file, as it reads every file a run names, so
  a second driver needs nothing from the command: `engine.ReadProject(ctx, path)` reads at most 16
  MiB of a regular file, never a URL, and hands `Decode` the directory the file lies in, placed as a
  spec is (`docloader.ResolveFileLocation`): absolute, that directory's symlinks resolved, and a
  project that is a symlink read beside the symlink.
- **Strict and versioned.** The file is decoded as every configuration is ([target
  options](options.md)): it states its `version`, an unknown or repeated member and a misplaced
  `null` are refused, and what it leaves unset takes the defaults of the version it states. Its
  members are named in lower camel case. A fault is a Go error, the invocation's, reported before
  the spec is read.
- **`planPolicy` is the plan's policy**, a configuration of its own that states its own version
  ([plan policy](../plan/policy.md)), which `plan.DecodePolicy` reads. It is required, so no
  project plans under defaults nobody chose.
- **Version 1 is not released.** Until the first release that reads a project, a member is renamed
  under version 1, with no migration.
- **What `Decode` reports** is the upgrade report alone ([target options](options.md)): an info
  `engine/outdated-project-version` for each setting the project leaves unset whose default a later
  version of the project's configuration moved, and `emitters/plan/outdated-policy-version` for each
  such setting of the plan's policy. They are diagnostics of the run that generates from the
  project: its caller hands them to it, and the run reports and evaluates them with the rest, as it
  does the upgrade report a target's `Configure` returns, so a threshold and a triage rule read all
  three alike. The plan's report follows the project's own. The caller hands them to the run as
  `RunOptions.ProjectDiagnostics`, beside `RunOptions.Project`, and the run refuses them beside no
  project and unless `project.ValidateUpgradeReport` admits them: an info naming no source, no node
  and no related entries, under one of the two codes.
- **A target is its output root and its options.** Both are required: an empty `output` is refused,
  and so is an `options` that is absent or no JSON object. It is kept undecoded here, since only the
  target knows its shape: a run decodes the options of the targets it runs, and reports their
  faults, so `{}`, an object stating no version, is the target's to refuse.
- **Each target has an output root of its own** ([write /
  integrate](../write-integrate.md#one-output-root-per-target)). Two targets whose roots are one
  directory, or one inside the other, compared segment by segment under the path fold once each is
  cleaned, are refused: `out` twice, `Out` beside `out`, `out` beside `out/go`, `a/../out` beside
  `out`, and a filesystem root beside any path beneath it. An output written absolute
  (`filepath.IsAbs`) is cleaned as given. An output written relative is read with `/` between its
  segments and cleaned, and each segment it then names, the `..` segments that lead it, however
  many, and a `.` that is all of it aside, is one every file system writes (`pathfold.ValidateSegment`,
  [emit rules](../emit/rules.md)), before resolving it against `directory`, so a project checked out
  on another system names the same roots: `./sdk/go`, `sdk/go/` and `a/../out` are `sdk/go`,
  `sdk/go` and `out`; `.`, `./` and `a/..` are the directory holding the file; `../sdk/go` is a root
  beside that directory, `../../sdk/go` one beside its parent and `..` that parent itself; and
  `sdk/nul` and `C:\sdk\go` are refused. Each `..` that leads and a `.` that is the whole cleaned
  output are path syntax and no name, and refusing either would send a project kept in a directory
  of its own, or in the root it generates, to an absolute output, which no second checkout shares. A
  run naming targets, which reads the disk, writes each root cleaned, as compared here, and holds
  the roots to the same rule once more before the spec is read, each resolved through every symlink
  it passes through, a dangling one included, up to 40 symlinks, as many as a lookup follows on
  Linux: a root a symlink leads into another is refused as one written inside it, before either root
  exists.
- **One rule for a file and for Go.** A caller using the engine as a library builds the same
  `Config` value in Go. `Validate` is what every project config must hold, and both `Decode` and the
  engine call it: `Targets` may be empty; every key of `Targets` passes `TargetKey.Validate`, its
  characters and its first segment ([the registry](registry.md#the-registry)), so no project names
  a key the registry could never hold; every target's `Output` is non-empty and absolute
  (`filepath.IsAbs`), and its `Options` a JSON object; and no two targets' cleaned `Output` roots
  are one directory or one inside the other under the path fold. `PlanPolicy` is not
  refused here, since a `Policy` built in Go is checked by `plan.Build`, which reports its faults
  as diagnostics ([plan policy](../plan/policy.md#the-policy-is-data)). T-77 holds these rules.

A run names the targets it generates, each of which the project must configure, and a run naming
none generates nothing: it is the compile it was, and neither its project nor the project's report
joins its result. Its project is still validated, and the report still held, since a caller's
malformed input is refused rather than ignored. A target the project configures and the run does
not name is not run, but for a target another names for its samples.

The project's own policy and hint layers, the mapping that reads a document's embedded policy
([embedded policy](embedded-policy.md)), and each target's policy and hint layers
([layers](runtime-policy.md#layers-and-operations)) are members of this document too. Each joins
it with the code that resolves it, at M3c.

Per-run flags naming each target's options were the alternative. They cannot state a structure,
they would repeat on every invocation what a project decides once, and a docs run would have to
be told the options of every SDK it shows.
