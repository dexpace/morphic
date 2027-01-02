# Verifying a generation

The mandatory tests pin bytes and behavior ([mandatory tests](testing/mandatory-tests.md)), and a
golden that does not compile is a golden nonetheless. This document says how a generation itself is
checked: what its target could not lower, what it changed since the last one, whether its output
builds, and whether its manifest says what the output holds. Each finding is a coded diagnostic,
and the engine decides which of them fail the run (INV5, architecture.md §4).

## What a target cannot lower

A construct a target cannot lower draws a diagnostic of a code of its own from `Generate`, never a
fallback that reports nothing (T-7, [what M3 lowers](milestones.md#what-m3-lowers)): a binding
(`emitters/<target>/unsupported-binding`), a constraint its runtime cannot check
(`unchecked-constraint`), an enum member its constants cannot hold (`unrepresentable-enum-member`),
an encoding its type table has no row for (`unmapped-encoding`). `Generate` writes nothing, so the
engine holds every such finding before a file exists. It triages each target's findings as it does
any stage's, takes one verdict once every target of the run has reported, one run for its samples
alone among them, and writes no target's artifacts where the run has failed, as it checks every
target's paths before the first write ([emit rules](emit/rules.md)). So the verdict reads no order
the targets finished in, a caller who wants no SDK that degrades a construct fails the run on that
construct's code, and one who tolerates it overrides the code's severity, everywhere or at one place
(architecture.md §4).

A target declaring up front the rows of the [capability matrix](../ir-spec-matrix.md) it honors,
for the engine to compare with the rows a document exercises before `Generate` runs, was weighed
and not taken:

- **A row is not what a target declines.** A row is a capability of a source format, and a target
  declines one construct: one pattern its regular expressions cannot check, one member past its
  row's range, one binding's system. Two constructs a target may well decline, a cookie parameter
  and a list of files in a multipart body, have no row, and one IR fact can sit under two: an
  OpenAPI `allOf` beside properties, which witnesses the `intersection` row, lowers to
  `Model.Mixins`, the fact the `mixins` row names.
- **What a target honors is not constant.** An enum member a row cannot hold is lowered once a
  configuration maps its kind ([a member on the wire](refine/enums.md#a-member-on-the-wire)), and
  an encoding once the type table gains its row, while `Capabilities` is constant for the target
  ([the registry](contract/registry.md)). A list of rows would be a second statement of what the
  codes above already say at the construct, and the two could disagree.
- **A code per row would triage the row, not the construct.** A triage rule names a code, so a
  caller suppressing one pattern a target cannot check would suppress, with the `constraints` row,
  every constraint it declines.
- **Nothing is gained before a write.** `Generate` is pure, so "before generation" and "before a
  file is written" differ only by the time `Generate` takes.

**A target's support table is derived, not declared.** Each format's conformance corpus names the
specs that witness every matrix row its format can express
(`testdata/conformance/<format>/matrix.md`), so running a target over a row's witnesses says what
it does with that row. The table lists, for each row, each witness and the codes the target draws
on it, or none. A witness is run at the `none` threshold, so one whose spec reports an error still
reaches the target, and a spec witnessing several rows is listed under each: which of its codes is
which row's is for a reader to judge, as whether a spec witnesses a row is. A test generates that
table for each target and holds a committed copy to it, as the census holds
`testdata/unwitnessed.golden.txt`, so what a target is documented to support is what it does
(T-72). A row no committed spec witnesses has no entry, which is the scope the first emitters lower
([what M3 lowers](milestones.md#what-m3-lowers)).

## What a regeneration changed

A generator changes between releases, and a user regenerating needs to know whether their SDK
changed, what the change does to its callers, and why it happened. The engine already holds the
answer to each:

- **Whether** is the manifest's file digests ([what the manifest
  records](write-integrate.md#what-the-manifest-records)). A release of Morphic that changes nothing
  an SDK uses changes none of its files, so that SDK has not changed, whatever else moved.
- **What it does to callers** is the surface's change records and the level they give
  ([surface verification](surface-verification.md#the-level-a-regeneration-reports)).
- **Why** is which of the manifest's `Inputs` moved: `DocumentDigest`, the API itself; `PlanDigest`,
  where `DocumentDigest` held, the plan's policy; `ConfigDigest`, the owner's configuration;
  `ContextDigest`, what other runs handed this one; `MorphicBuild`, Morphic, whose release notes
  cover the two versions the manifests name; and beside them `OptionsVersion`, the defaults the
  owner moved to ([target options](contract/options.md)).

A version on each refine step and boilerplate template, recorded by the manifest for the steps a
generation used, so that release notes could name the steps that moved, was weighed and not taken:

- **Nothing would hold it.** A version bumped by hand names no change its author forgot to bump for,
  which is why the plan carries a digest and no revision ([the plan's
  digest](plan/overview.md#the-plans-digest)). T-10's trace lists step names, so a step whose
  output changes at an unmoved version fails no test that names the version.
- **It would not narrow.** `refine.RunSteps` runs every step of a target's list on every document
  ([the refiner contract](refine/pipeline.md)), and templates render into every SDK, so the steps
  an SDK used are its target's whole list. The file digests already narrow a change to the SDKs it
  reaches.
- **Steps are not all that shapes a file.** The plan, the derived facts, the printer and the
  formatter each change bytes and are no step's, so the steps that moved would not account for what
  changed.

## The output builds

`Generate` performs no I/O, so building what it returned is an engine stage of its own, the build
check. It runs after the writes are applied, in the output root as they left it, and only where the
caller asks for it. It cannot sit inside `Run` behind a run option: `Run` writes nothing, and
returns `Result.Changesets`, which the caller carries out through `filesync.Apply` ([the
library](../library.md#generating)). So it is either a call the caller makes after `Apply` or a
stage `Apply` ends with, and which is open until the check is built (#2260). Each target declares
how its output is checked, in `Capabilities.BuildChecks`:

```go
type BuildChecks struct {
    Toolchains []Toolchain   // what the checks need installed
    Checks     []Check       // run in order, in the output root
}

type Toolchain struct {
    Name    string           // "go", "java", "gradle"
    Probe   []string         // the version probe, such as ["go", "version"]
    Version string           // a pattern capturing the version from the probe's output
    Minimum string           // the oldest version the generated code builds with
    Maximum string           // the newest, "" where none is known
    Install string           // guidance shown when it is missing or out of range
}

type Check struct {
    Name    string           // "resolve", "build", "lint", "test"
    Command []string         // such as ["go", "vet", "./..."]
    Needs   []string         // the toolchains it runs on
    Setup   bool             // fetches what the others need, as resolving dependencies does
    Timeout time.Duration    // required; the engine ends the check at it
}
```

- **A formatter is no check of these.** A target whose printer lays out code by another tool's rules
  holds its goldens to that tool in the gate
  ([TypeScript](targets/typescript/overview.md#formatting),
  [Kotlin](targets/kotlin/overview.md#formatting)). Declared here, it would fail a file its owner
  edited.
- **What a generation adds.** `Capabilities` is constant for a target, and some checks are not:
  which modules a type table's rows in use name, and what fetching them takes, is known once a
  generation reads its configuration and the document. So `Output.BuildChecks` carries those, a
  module as a `Toolchain` whose `Probe` asks for its version, and the engine probes both lists and
  runs the generation's checks ahead of the target's. Every check, the target's too, needs each
  toolchain the generation adds, since a build without a module a row names fails for the owner's
  file and not for the output. A generation that needs none leaves it empty
  ([Go](targets/go/overview.md#the-files-and-the-build-check)).
- **The tree as it landed.** The check builds what the user builds: the generation merged with their
  regions, their own files and the files written once ([write / integrate](write-integrate.md)),
  where it lies, since an SDK written into a live repository can be a package of a module, or a
  project of a Gradle build, that only resolves there. Building the bare generation in a directory
  of its own would pass an SDK a kept region breaks and fail one whose build is its parent's, and a
  copy of the merged tree resolves no better than the bare one. So a failing check does not undo the
  write: whatever its finding's severity, the files stay for their owner to read. It runs whenever a
  run that has not failed asks for it, in the root of each target whose changeset drew no error, one
  whose changeset held nothing to write among them, since the tree holds its owner's edits too. A
  root whose changeset drew an error was not written, whatever let the run go on ([write /
  integrate](write-integrate.md#every-write-is-planned-before-the-verdict)), and is not built: it
  does not hold this generation.
- **Asked for, never the default.** The check starts the target's toolchain on code generated from
  the spec, a build script and tests among it, with the caller's privileges, environment and
  network, which resolving dependencies needs. A spec is untrusted input
  ([security policy](../../SECURITY.md)), so it runs where a caller would run the SDK's own build
  anyway, and nowhere a caller did not ask.
- **Bounded.** A check that reaches its `Timeout` is ended with every process it started, and has
  failed. A probe is bounded alike, by one limit the engine names. The engine keeps no more of what
  a check prints than a size it names, and says in the finding when it cut it.
- **What passes.** A check passes where its command exits zero, and what a passing check printed
  is not read, a compiler's warnings among it. Checks run in order and the first to fail ends its
  target's, so one compile error is not reported by the build, the lint and the tests in turn.
- **A check that could not run is not one that passed.** A probe's `Version` is an RE2 pattern over
  what the probe prints on either stream, its first group compared with `Minimum` and `Maximum` part
  by part as dotted numbers, a leading `v` aside and a bound with fewer parts admitting any value of
  the rest, and then, where the numbers agree, by what follows a hyphen as Semantic Versioning
  orders pre-releases, which orders Go's pseudo-versions too, a `+` and what follows it aside, as in
  `v4.0.0+incompatible`. A toolchain missing or outside its range is reported with its install
  guidance as a warning `emitters/<target>/check-skipped`, and every check needing it is skipped and
  named there. A `Setup` check that fails, as resolving dependencies does with no network, is
  reported under the same code, and the checks after it are skipped: what it could not fetch says
  nothing of the output.
- **A failure maps to its entity.** A target declaring checks implements `CheckOutputParser` ([the
  contract](contract/emitter.md)), a pure function from what a failed check printed to its messages,
  since one build prints its compiler's lines and its build tool's and only the target knows either
  form. A tool names a file its own way, by an absolute path or one from a package's directory, so
  the function is handed the output root and the paths the generation holds, whether this run wrote
  the file there or left it, with each path it dropped where the run kept an edited file ([write /
  integrate](write-integrate.md#a-file-is-reconciled-by-its-digest)), and gives each message the one it
  lies in. The engine maps the message's line through `Artifact.Spans` to the innermost declaration
  holding it, and reports an error `emitters/<target>/check-failed` carrying that entity's
  provenance. A file's `Origins` would not do: they list every entity of the file, which for one of
  Go's units is every model in it. A message on a line no span holds, a package clause or an
  import, or in a file with none, as the runtime's are, is reported at the file, and one with no
  position, or a failing check that printed no message, at the target, naming the check. Such a
  finding names no source, and its message the file or the target.
- **Spans are of the file as written.** A span counts the lines of `Artifact.Content`, which a
  target that formats in `Generate` returns formatted. They hold for a file this run wrote from that
  content, and for one it found up to date and so left ([write /
  integrate](write-integrate.md#a-file-is-reconciled-by-its-digest)). Of what a digest sets aside,
  converted line endings, a byte-order mark and trailing newlines move no line and a region's text
  does, so the writer shifts each span past the regions the file holds above it and lengthens one a
  region lies inside, since it alone knows them. Any other file keeps no span, so a message there is
  reported at the file: one its owner edited and the writer left ([what the manifest
  records](write-integrate.md#what-the-manifest-records)), at a path the generation holds or one it
  dropped, one written once or marked `@morphic:ignore-file`, and one a merge adapter wrote, whose
  lines are its own.
- **Samples are built by the same checks.** A target that returns samples
  ([docs and mocks](docs-and-mock.md#samples-come-from-the-sdk-emitters)) returns, among its test
  artifacts, a file holding each sample of the snapshot it writes, its `Code` as returned inside
  what the language needs around it to compile. It is compiled and never run, since a sample calls
  the API. So a sample the docs show is one that builds against the SDK it documents. Two kinds are
  not built: a sample in a language the host's toolchains do not build, as a Multiplatform target's
  Swift is off macOS, which is skipped and said to be, and a sample of another snapshot, whose
  calls the written SDK may not hold.
- **CI runs the check over every golden output** on the gate's host, so a golden that does not
  build fails the change that produced it (T-73). The gate's runners hold no Apple toolchain, so
  there a Multiplatform golden's framework and Swift samples are skipped and said to be. They are
  built on macOS when a golden of that target is rewritten, and nothing in the gate holds that
  build.

The findings here and below are the engine's, reported under the target's namespace since the
output and the manifest are the target's. The check lands with the first targets (M3a), since from
then a golden either builds or fails the gate ([milestones](milestones.md)).

## The manifest says what the output holds

A manifest that is incomplete, or that names a symbol the built output lacks, is worse than none:
write/integrate, surface verification and every consumer mapping operations to SDK calls trust it.
It is built from `Origin` rather than inferred from source ([write /
integrate](write-integrate.md)), so it is checked exactly, with no tolerance, each miss an error
diagnostic:

- **Coverage** (`emitters/<target>/manifest-mismatch`), over the entries the run wrote, those it
  kept from the prior manifest being the staleness check's
  ([write / integrate](write-integrate.md)). Every operation the run's scope selects has an entry,
  or a diagnostic of the target's at that operation saying why it has none. Every entry names an
  entity of the document, by the ID before its key's derivation. Every declaration the printer wrote
  under an `Origin`, which `Artifact.Spans` lists by its manifest key, a derived one's derivation
  included, has the entry of that key naming its file, and every entry names such a declaration, an
  entry of a second scope, as a Multiplatform declaration's Objective-C name is
  ([naming](refine/naming.md#collisions-and-the-names-a-generation-shipped)), the declaration its
  entity's first entry names. No two entries of one `Scope` share a `Symbol`. Which types take a
  declaration is each target's lowering, an alias collapsed, a container lowered in place, a model
  declared once per shape, so no count of the document's types is expected: a type something
  references and nothing declares fails the build check, which the gate runs over every golden.
- **Resolution** (`emitters/<target>/symbol-unresolved`). The target's extractor reads the tree the
  writer left ([surface verification](surface-verification.md)), and every record of the
  generation's own `Surface` must be among what it reads, under the symbol the manifest gives its
  entity. It is that machinery's smallest use, and finds what coverage cannot: a collision rename
  that never reached the manifest, a kept region shadowing a generated symbol. Three things are
  not checked here. A symbol the surface leaves out, one generated code alone calls, is held by
  the build. A record declared in a file the writer left as its owner edited it is passed over,
  the edit being reported already. And a target with no extractor
  ([capabilities](contract/registry.md#a-capability-an-interface-shows)), or one whose extractor
  reads what its build writes, as Kotlin's reads the ABI dumps, in a run that did not ask for the
  build check, has the check skipped and said to be.

Both land with the manifest's entities (M4), and T-74 holds them.
