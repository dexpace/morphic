# Write / integrate

Regenerating into a directory its owner also writes in has two halves, and they land apart.

The **file-level** half lands with the first write, since a second generation into a directory is
only correct if the files the first wrote and this one does not are removed, and removing a file
needs the list of what was written: [one output root per target](#one-output-root-per-target), a
manifest of the files a generation wrote, [a file reconciled by its
digest](#a-file-is-reconciled-by-its-digest), and [every write planned before the run's
verdict](#every-write-is-planned-before-the-verdict).

The **entity-level** half is post-milestone (architecture.md §2.3; M4 of the [milestone
plan](milestones.md)): the entity → symbol map, the names a generation shipped, regions, merging,
blocks and staleness. The contract is designed so it bolts on with **no IR change** (INV9). The
`Artifact` fields returned from `Generate` and the manifest's entities are the seams; the
`Origin`-tagged AST makes the entities a byproduct of the emit walk.

- **Generation manifest keyed by IR stable IDs.** Records what the generation was built from,
  a **sorted** file list (deterministic diffs), and an **entity → generated-symbol map keyed by
  `TypeID`/`OperationID`/`PropertyID`** — assembled from the `Origin` on every emitted node. This is
  the biggest win of stable-ID keying: a rename of anything an ID is not built from is "same ID, new
  symbol" — a lookup, not oagen's structural rename-inference machinery — and one of what it is
  built from is carried by the correlation key each entry records where the key's own source holds,
  as an operation's route does when a path variable is renamed. A path or a component renamed
  changes its key too ([correlation keys](../ir/derived-facts.md#correlation-keys)), and nothing
  derived carries it ([open question 5](../ir/open-questions.md)): what was keyed by its old ID
  matches nothing, which the generation reports ([a key that matches
  nothing](#a-key-that-matches-nothing)). A symbol derived from an entity keys under it, as
  `User.ID#create` does ([`User`](targets/go/models.md#user-in-go)), a shape's declaration under its
  lifecycles and its patch ([plan.Type](plan/types.md#the-declaration-a-shape-takes)), a union's
  wrappers, fallback and inclusive fields among them. An ID keeps its source's text, a `#` included,
  so every key writes its entity's ID with `%` and `#` percent-encoded and a derivation follows the
  one `#` left: the `create` shape of a property `x`'s type keys apart from the type of a property
  `x#create` beside it, where the two joined as written were one key. So no two symbols share a key
  (T-60). Write/integrate and surface verification (architecture.md §2.3) both rest on it.
- **A digest gates pruning.** The writer deletes a file only where the manifest, or a write journal
  an interrupted run left, tracks its path and its bytes match a recorded digest
  ([below](#a-file-is-reconciled-by-its-digest)), so it **never deletes a user-owned or user-edited
  file**. First adoption (no manifest, and no write journal) prunes nothing, writes a baseline,
  emits a notice. The generated-by line a target writes ([the
  contract](contract/emitter.md#the-generated-by-line)) tells a reader the file is generated, and
  gates one thing: overwriting an untracked file.
- **Ignore regions & additive-only merge.** Two provenance markers — whole-file
  (`@morphic:ignore-file`) and region (`@morphic:keep <name>`/`:end`,
  [below](#regions-follow-their-entity)) — with append-only merge. The structural merge is
  **language-parameterised** by an adapter the target supplies
  ([capabilities](contract/registry.md#a-capability-an-interface-shows);
  [Go](targets/go/overview.md#merging-and-surface-extraction),
  [TypeScript](targets/typescript/overview.md#merging-and-surface-extraction),
  [Kotlin](targets/kotlin/overview.md#merging-and-surface-extraction)). No adapter ⇒ skip, never
  clobber. A file renamed in letter case alone needs no temporary name: its old path is pruned
  before its new one is written ([below](#every-write-is-planned-before-the-verdict)).
- **Staleness check.** `(prior-manifest entities − current entities) ∩ files-on-disk` surfaces
  dead code additive writers cannot prune — cheap because both manifests are ID-keyed and the prior
  IR/plan snapshot is serializable (INV7). A prior entity counts as current where its entry is a
  current entity's prior entry ([the names a generation
  shipped](refine/naming.md#collisions-and-the-names-a-generation-shipped)), so an operation whose
  path variable was renamed is not listed as dead though its old ID is gone.

## One output root per target

Each target a project configures has an output root of its own ([the
project](contract/project.md)), and every path of its generation is under it. A run is refused,
before any target runs, where two targets' roots are the same directory or one contains the other,
compared segment by segment under the path fold ([emit rules](emit/rules.md)), so `out` beside `Out`
and `out` beside `out/go` are each refused, and once more after resolving symlinks along each root
(including dangling symlinks), so a symlink leading one root into another is refused too, before
either root exists. A root that is a dangling symlink, or lies under one, is a Go error when its
writes are planned, as a root under a file is: no write can make a directory at the symlink's own
name, so the run would fail there once the roots before it were written. So is a root that is no
directory, which is refused before it is opened, since opening a FIFO waits for a writer. A root
shared by two targets would make each one's files untracked files blocking the other, and each one's
manifest collide with the other's.

## What the manifest records

A manifest holds the choices a later generation must honor and cannot recompute from the spec: the
names it shipped, the behavior it pinned, the files a user now owns. So it records more than hashes.
The engine composes it, since it alone knows what was written, and keeps it at the target's output
root as `morphic.manifest.json`:

```go
package manifest

type Manifest struct {
    SchemaVersion      int              // this format's version; an older one is migrated forward
    Target             string           // the emitter's TargetKey
    OptionsVersion     int              // Configuration.Version, the behavior pinned for this SDK
                                        // (contract/options.md)
    Inputs             Inputs           // what the generation was built from
    Files              []File           // every file of the SDK, sorted by path, written by this run
                                        // or kept from the prior manifest (below)
    Entities           map[string]Entry // every entity the SDK declares and each symbol derived from
                                        // one, keyed by EntityID (contract/emitter.md)
    CorrelationVersion int              // irfacts.CorrelationVersion, the derivation of every
                                        // CorrelationKey here (ir/derived-facts.md#correlation-keys)
    Regions            []Region         // the hand-written regions found, sorted by entity, then name
}

// Generations is a cross-version target's manifest, in the place any target's lies: each run's
// Manifest by the label of its snapshot, "" for an unsliced document (contract/emitter.md).
type Generations struct {
    SchemaVersion int                 // as Manifest.SchemaVersion, this format's version
    Snapshots     map[string]Manifest // the last label's holds the files spanning versions
}

type Inputs struct {
    DocumentDigest string         // the document's digest, which Plan.Digest hashes
                                  // (plan/overview.md)
    PlanDigest    string          // Plan.Digest
    MorphicBuild  string          // the Morphic version and the Go release that built it, from
                                  // its build information
    ConfigDigest  string          // SHA-256 of the decoded options (Configuration.Canonical),
                                  // resolved policy and resolved hints, each as options.Canonical
                                  // writes it (contract/options.md)
    ContextDigest string          // SHA-256 of the snapshot label, samples and routes the engine
                                  // handed the run beside its document (contract/emitter.md), as
                                  // options.Canonical writes them; "" = none
}

type File struct {
    Path         string
    Digest       string           // SHA-256 over the bytes written, normalized (below), as
                                  // "sha256:" and its lowercase hex
    Origins      []string         // entity IDs, as Artifact.Origins lists them
    SkipIfExists bool             // its Artifact's SkipIfExists: written by the first generation
                                  // that finds it absent, the user's thereafter
}

type Entry struct {
    CorrelationKey string         // the entity's correlation key, which ir/irfacts derives
    Scope          string         // the scope its name was resolved in, as its target names the
                                  // scopes it resolves (refine/reserved-names.md)
    BaseSymbol     string         // its rendered name before a collision was resolved
    Symbol         string         // the name the generation gave it (refine/naming.md)
    Kind           string         // the target-AST node kind it was declared as
    File           string         // the path it was written to
}
```

- **What the first write records.** `SchemaVersion`, `Target`, `OptionsVersion`, `Inputs` and
  `Files`, a file's `Path` and `Digest`, are written from the first generation on. `Entities`,
  `CorrelationVersion`, `Regions`, a file's `Origins` and `SkipIfExists`, `Inputs.ContextDigest` and
  `Generations` each join with the code that fills and reads it: the entities and regions with M4,
  `SkipIfExists` with the first scaffolding file, and `ContextDigest` and `Generations` with the
  docs target. `Inputs.ConfigDigest` digests the decoded options alone until policy and hints are
  resolved. A manifest is decoded strictly, so each member that joins is a new `SchemaVersion`,
  whose migration from the one before adds nothing: an older Morphic meeting it refuses the manifest
  as newer, where it would otherwise refuse a member it does not know and say nothing of why.
- **The document, not the spec text.** `Inputs.DocumentDigest` is the IR's digest, canonical JSON
  with `sources` and `diagnostics` left out. Reformatting a spec, or moving it to another path,
  changes the spec's bytes and where its reports point, and leaves the rest of the IR whole, so it
  is no new generation.
- **A file as written.** `Digest` covers the bytes after formatting, each keep region's text left
  out and its markers kept, with one leading UTF-8 byte-order mark stripped, every carriage return
  in a run that ends at a `\n` dropped, and trailing `\n` then dropped, so an edit inside a region,
  a run of the formatter the generator ran and a checkout that converts line endings, once or again,
  are not mistaken for an edit. A carriage return no `\n` ends the run of, and a second byte-order
  mark, are content: no checkout adds or removes either, and a file taken for unedited is
  overwritten. Every later release compares a recorded digest, so this reading changes only with
  `SchemaVersion`. A tracked file whose bytes on disk, normalized alike, match neither a digest
  recorded for it nor what this run generates was edited outside its regions. The writer leaves it
  as it is, neither overwriting nor pruning it, reports it as a warning `engine/file-edited`, since
  nothing is lost, and keeps an entry for it in the new manifest
  ([below](#a-file-is-reconciled-by-its-digest)), so the next generation reports it again. An entity a
  rename moves out of it is written in its new place as any other, since its callers name it there,
  and its regions stay in the kept file, which still holds them, rather than being written twice. A
  file marked `@morphic:ignore-file` is its user's whole, as a file written once is, so it is never
  written, pruned or checked for an edit, and a file integrated as blocks is checked by its blocks
  alone ([below](#a-document-the-user-writes-around)).
- **Nothing to do.** A file whose bytes on disk are what this run generated is not written, and
  where no file is written or pruned, no directory is removed, no write journal exists, no file
  exists at the temporary path the manifest and the journal are written through, and the manifest
  the run would write is the one the root holds, its `OptionsVersion` and every `Inputs` field
  included, nothing is written, so a regeneration that changes nothing touches nothing and leaves
  every modification time. A file written once or marked `@morphic:ignore-file` is set aside.
  `MorphicBuild` is a version, not the hash of the executable the plan and IR caches key on, since a
  team's machines share the manifest and must agree on what it holds, and it holds the Go release
  beside Morphic's, since its `go/format` shapes Go's output ([emit rules](emit/rules.md)). The run
  generates whatever the manifest says: what is compared is what it generated, so a change being
  developed, whose version names no one tree, is never skipped.
- **A scoped run.** A run under a `Scope` writes what the scope selects, removes and prunes nothing
  outside it, a README block among them, and keeps the prior manifest's entry of every entity, file
  and region it leaves out, so its manifest is the whole SDK's: the next run's names, staleness
  check and no-op test read what was shipped, not what one run wrote.
- **One generation across snapshots.** A cross-version target is run on every version snapshot as
  one generation, each run under its label's directory ([the
  contract](contract/emitter.md#contract-rules-the-type-system-and-tests-enforce)). Its manifest is
  a `Generations`, which holds each snapshot run's `Manifest` under that snapshot's label; each
  run's `Prior` is its own label's, and the writer reads a path across all of them, so a file no run
  returns any longer, a dropped label's directory among them, is pruned as any other, and one that
  moves from one label's run to another's, as a file spanning versions does when another label
  becomes last, is neither pruned nor taken for a user's edit. Its manifest is a `Generations` even
  for an unsliced document, whose one label is `""`, and where a prior holds no entry for the last
  label, as when a document gains, loses or renames versions, that run takes the prior's entry
  holding the files spanning versions, the one entry listing a path outside its own label's
  directory, else its `""` one, so the names the site last shipped carry over. A prior is read as a
  `Generations` where it holds `Snapshots`, a field no `Manifest` has, else as a `Manifest`, which a
  target that becomes cross-version reads as its `""` entry and one that stops being so reads as the
  entry holding the spanning files.
- **Behavior.** `OptionsVersion` is the version whose defaults this SDK keeps until its owner moves
  it ([target options](contract/options.md)). No refine step's version is recorded: what a
  regeneration changed is read off the digests, the surface and `Inputs`
  ([verification](verification.md#what-a-regeneration-changed)).
- **Checked.** A manifest is held to the output it describes, its coverage exactly and its symbols
  against the built tree ([verification](verification.md#the-manifest-says-what-the-output-holds)).
- **Written once.** A file a target generates for the user to own, such as a test to fill in, is an
  artifact with `SkipIfExists` ([the contract](contract/emitter.md)), recorded as `SkipIfExists`: written by
  the first generation that finds it absent and never again, so one its user deleted stays deleted,
  never pruned, and never checked for an edit, since editing it is what it is for. It is matched to
  a later generation through its origins, each followed to the entity whose prior entry
  ([collisions](refine/naming.md#collisions-and-the-names-a-generation-shipped)) it is, so an entity
  renamed while its key holds, as a `Rename` hint renames one, is not written a second time under
  its new name.
- **Its own version.** Unlike the IR, a manifest holds choices that cannot be recomputed, so an
  older `SchemaVersion` is never refused: each version step has a migration, applied in order. That
  holds from the first release that writes a manifest. No release or built-in target has written one
  yet, so until then a member is renamed under version 1, and a manifest an earlier build of this
  repository wrote is refused as no manifest. A
  manifest from a newer Morphic is refused as an error `engine/unsupported-manifest-version` and
  nothing is written, since its fields cannot be read and a generation run without them would rename
  what was shipped. A manifest whose `Target` is another target's is an error
  `engine/manifest-target-mismatch`, and nothing is written: the root belongs to another target. A
  manifest whose bytes are no manifest of any `SchemaVersion`, or a directory or a symlink at its
  path, is an error `engine/invalid-manifest` naming the path and quoting why on one bounded line
  (`panicguard.FormatOneLine`), and nothing is written, since what it held cannot be read and a
  generation run without it would treat the root as a first one. The finding says what to do: put
  back the manifest the last run wrote, or copy out each file edited under the root and move away
  what is there. Without it, what no readable write journal beside it tracks is untracked, its
  user's edits indistinguishable from the generation's own bytes: a file carrying the marker is
  rewritten at a generated path and pruned at a colliding one, one that carries none refuses the
  root where the run generates other bytes, and one at a path no generated path collides with stays.
  A read the disk fails is a Go error, as any I/O is. Planning reads at most 64 MiB of the
  manifest and of the write journal, and one holding more is `engine/invalid-manifest` saying so. A
  file's entry is its path and 121 bytes, so the bound holds about 500,000 files of 11-byte paths
  and 435,000 of 33-byte ones. Decoding and reconciling a path costs its own bytes however deep it
  is, since a path is walked by its segments down the listings of the directories it passes through,
  and a prefix's fold is a slice of its path's, neither a string of its own. The manifest and the
  write journal are read together, so what they cost is their sum: planning a manifest and a write
  journal of 8 MiB each, no path in both, allocated 85 to 112 times their bytes where each path was
  a file on disk and 33 to 47 where none was, and over a third less where both recorded the same
  ones (33-byte paths of 2 to 17 segments, 3293eb1e, go1.27.5, linux/amd64). So two at the bound,
  their files there, cost up to about 15 GB. A directory or a symlink at
  `.morphic.manifest.pending.json.tmp`, the temporary path the manifest and the write journal are
  both written through, is `engine/invalid-manifest` too, since those writes would meet it after the
  verdict; a file there, which an interrupted run left after creating that file, is work in
  progress, so the next run removes it first before writing its write journal. A write journal
  states its `SchemaVersion` and `Target` as the manifest does
  ([below](#every-write-is-planned-before-the-verdict)) and is refused by each rule the same way, so
  a root where another target's first generation was interrupted is refused, and none of that
  target's files is pruned.

## A file is reconciled by its digest

Before a run writes, the engine reads the output root and reconciles every generated path and every
tracked path. A path is *tracked* where the manifest, or a write journal an interrupted run left
([below](#every-write-is-planned-before-the-verdict)), records it. *Recorded* is every digest either
records for the path, and *up to date* means the file on disk matches this generation's artifact
digest there. A tracked path is *orphaned* where the generation does not hold it. Two names are
*canonically equivalent* where their canonical decompositions are equal, as `é` in NFC and in NFD
is, which reads the two names alone: whether the volume resolves one to the other is asked of it.
Two paths *collide* where they are two strings whose folds are equal ([emit rules](emit/rules.md)),
and a *colliding path* of a path is any that collides with it, tracked or only on disk. One on disk
alone, canonically equivalent to the path and what the volume resolves it to, is no other path but
the path's own; a tracked one collides whatever the volume does, since another volume would hold the
two as two files. A *symlink* stands in these rules for a device, a socket and a FIFO too. A run
*recovers* what an interrupted one left where it ends in the tree an uninterrupted run leaves.

| On disk at the path | In the generation | Not in the generation |
|---|---|---|
| does not exist | write | drop the entry |
| a file that is up to date | no-op | — |
| a file with a recorded digest | write | prune |
| a file of any other digest, tracked | keep, `engine/file-edited` | keep, `engine/file-edited` |
| a file of any other digest, untracked, marker present | write | — |
| a file of any other digest, untracked, no marker | `engine/artifact-would-overwrite` | — |
| an empty directory | write | remove it, and drop the entry |
| a non-empty directory | write if prunes and directory removals leave it empty or gone, else `engine/artifact-would-overwrite` | drop the entry |
| a file where the path needs a directory | write if that file is pruned, else `engine/artifact-would-overwrite` | drop the entry |
| a symlink, at the path or at an ancestor directory | `engine/artifact-would-overwrite` | keep, `engine/file-edited` |

A path that is neither generated nor tracked is user-owned, inspected only if it collides with a
generated or tracked path (below). Planning reads every path reconciliation depends on segment by
segment, each segment from its parent directory's listing: each generated path, each tracked path,
the temporary path in each directory that holds one of either
([below](#every-write-is-planned-before-the-verdict)), and each ancestor directory removed on prune.
Each is read within bounds: a directory listing more than 1,048,576 entries, or a generated or
tracked path of more than 1,024 segments, exceeds limits and returns a Go error naming it, and no
walk under a directory descends deeper either. `os.Root.Lstat` and `os.Root.Remove` follow a symlink
in the middle of a path, so `Lstat` of `models/b/x.go` where `models` is a symlink to `util` inside
the root reports `util/b/x.go`, and only the listing of the root reveals the symlink, at a generated
path and at an orphaned path alike. So a symlink is treated as itself and as user-owned, since no
generation creates one: nothing is written or pruned through it. `os.Root` refuses a symlink that
leaves the root ([emit rules](emit/rules.md)) and follows one that stays inside it, so a write
through `models`, a symlink to `util`, would land in `util/` while the manifest tracked `models/`,
and a prune there would remove a file the symlink's target holds. An edited file's manifest entry
keeps the digest the manifest recorded for it, or, where only a write journal tracks the path,
the least of the digests it records, so the path stays tracked and the next generation reconciles it
the same way.

- **The digest decides, with or without a marker.** A file belongs to the generation where its bytes
  match a recorded digest, and is user-owned where they do not. So a file that can hold no comment,
  a JSON file whose `Header` is `none`, is rewritten and pruned like any other, and a file carrying
  the generated-by line that the user then edited is kept. Gating a prune on the line alone, as the
  generators this design was drawn from do ([reference learnings](../reference-learnings.md)), fails
  both ways: it can never prune a file with no comment syntax, and it prunes a marked file even
  after user edits.
- **The marker gates one thing: an untracked file.** A first generation into a tree an older
  generation wrote, or one whose manifest was deleted, encounters files it has no digest for. One
  carrying the marker where its artifact's `Header` places it ([the
  contract](contract/emitter.md#the-generated-by-line)) is rewritten; any other is an error
  `engine/artifact-would-overwrite`, and nothing is written. Planning reads at most
  `emitters.MaxHeaderBytes` of such a file, which may be of any size, for its marker, and calls
  `HeaderPlacement.HasMarker`; it digests every file it reconciles as the bytes stream
  (`manifest.Digester`), so a file of any size is reconciled without buffering it. The checked call
  holds each artifact's marker to that predicate 4 bytes inside the bound, leaving room for a BOM
  and the `\r` a checkout may add before it ([the
  contract](contract/emitter.md#the-generated-by-line)), so a generated file a checkout gave a BOM
  or `\r\n` line endings is still recognized as marked. With the manifest gone, a file an earlier
  generation wrote and this one drops stays, since nothing tracks it.
- **A first generation says so.** A root holding no manifest is a first generation, and the run
  reports an info `engine/manifest-absent`. Nothing is pruned there except what a write journal
  tracks (left by an interrupted first generation) and a generated file at a colliding path (below).
- **Colliding paths are reconciled together on every volume.** A fold group contains the generated
  or tracked paths that fold to the same key, plus any on-disk entries under a colliding path of a
  generated path read from each ancestor directory listing, but for the entry whose name is
  canonically equivalent to the requested one and to which the volume resolves it, which is that
  path's own (below). Where an orphaned tracked path folds to the same key as a generated path
  (`Setup.kt` renamed to `SetUp.kt`), a case-insensitive volume resolves the new path to the old
  file, and an interrupted run leaves both paths tracked; an untracked colliding path (`Setup.kt`
  after manifest deletion, or a user-owned `readme.md` where a generation adds `README.md`) is the
  file such a volume resolves the generated path to. Therefore digests recorded for one tracked path
  apply across its fold group, whether the generation contains one of them or none, and a file that
  several paths resolve to is pruned once. Where the generation contains a path in the group, a file
  at any colliding path belongs to the generation if its digest is up to date or recorded, or if it
  carries the marker and is untracked. Where any colliding path holds another file, or a directory
  that prunes and empty-directory removals leave in place, it is user-owned and the write draws
  `engine/artifact-would-overwrite` on every volume: on a case-insensitive volume the write would
  replace the file or hit the directory, and on a case-sensitive volume it would replace the file at
  the new path, or leave two colliding names side by side that a case-insensitive volume cannot
  hold. Otherwise, if a colliding path holds a file, it is pruned and the generated path is written
  regardless of whether the generated path already resolves to matching bytes, so a generated file
  under an old case variant of its name or ancestor directory is rewritten under the generation's
  path, and a file its owner edited at the generated path refuses that write as one at a colliding
  path does; if none holds a file, the generated path is reconciled by the table, so an edited file
  beside an empty directory at a colliding path is kept with `engine/file-edited`. Where the
  generation contains none of the group's paths, each tracked path is reconciled by the table, so an
  edited file is kept under each tracked path that resolves to it: on a case-insensitive volume a
  user-edited file named by two tracked paths reports `engine/file-edited` for each and keeps both
  entries, whereas a case-sensitive volume keeps one entry and drops the other.
- **A blocking file or directory is refused before the verdict.** Any file that stays (user-owned or
  edited), an untracked subdirectory (even empty) under a directory a write needs as a file, or a
  file that stays where a write needs a directory draws `engine/artifact-would-overwrite`. A
  directory left empty at a write's path — already empty on disk or emptied by the run's prunes and
  directory removals — is removed. The same holds across letter case for tracked paths on every
  volume: where an edited tracked path's folded path is a directory prefix of a generated path
  (`Models` beside `models/user.go`), or a generated path's folded path is a directory prefix of an
  edited tracked path (`models` beside `Models/user.go`), that generated path draws
  `engine/artifact-would-overwrite` on case-sensitive and case-insensitive volumes alike. So no run
  writes a generated path beside an entry that collides with it, or with a directory it passes
  through, which a case-insensitive volume cannot hold. That is said of generated paths alone: on a
  case-sensitive volume two edited files at colliding tracked paths keep both their entries, and a
  user-owned `Morphic.Manifest.json` stays beside the manifest.
- **One run names what to move.** A generated path draws one finding, for the first thing found in
  its own way, and the rest is reconciled as if its owner had moved that away. So a refused path
  hides no other: a user-owned `client.go` and a user-owned file `internal` where `internal/http.go`
  goes are reported together, and so are two paths one entry is in the way of, each naming it. But a
  directory is in no path's way where all that would keep it is what other findings name, a
  temporary name's among them: where `Models/user.go` is the one thing `Models` would keep, it is
  reported at `models/user.go`, and `models/order.go` is not refused for `Models`. Once its owner
  has moved each thing named, a run can still refuse one of those paths for a second thing in its
  way, or, where it had nothing to do and a move left an empty directory for it to remove, a
  temporary name it now needs ([below](#every-write-is-planned-before-the-verdict)), and nothing
  else.
- **Ancestor directories keep the case the generation gives them.** A directory or file at a
  colliding path of an ancestor directory a generated path passes through (`Models` for `models`)
  draws `engine/artifact-would-overwrite` unless prunes and directory removals remove it: a pruned
  file, a directory holding only pruned files (including generated files under that colliding path),
  or only empty directories being removed, at any depth. Under a directory left in place, a write on
  a case-insensitive volume would land under the old case and the manifest would track a path
  another volume lacks; beside a file, a case-insensitive volume hits it where the directory must go
  and a case-sensitive volume would hold two colliding names. Planning lists every ancestor
  directory of every generated path, including up-to-date files, so this holds whether or not the
  run writes there. An entry whose name is canonically equivalent to the requested segment (NFD for
  NFC `é`) is the path's own where the volume resolves the path to it (`os.SameFile` holds), as APFS
  does; on a volume that tells the two apart, as ext4 does, it is a colliding path and reconciled as
  one, since leaving it would create a collision on a volume that joins them.
- **An emptied directory does not outlive its files.** A prune removes each ancestor directory it
  leaves empty. An empty directory at an orphaned tracked path is removed: an interrupted run
  stopped before replacing one with a file leaves it behind where an uninterrupted run would have
  written the file a later generation prunes. So is an empty directory at a colliding path of a
  generated or tracked path, or of an ancestor directory, which a case-insensitive volume would
  resolve that path to. An orphaned tracked path where no file exists has empty ancestor directories
  removed too. Each removal walks upward, skips directories already gone, and stops at the first
  non-empty directory or non-directory (such as a file in a directory's place), so a run interrupted
  between a prune and removing its ancestor directory finishes on the next run. `os.Root.Remove`
  removes both files and empty directories, so each is checked with `os.Root.Lstat` first: a run
  interrupted after replacing directory `a/b` with file `a/b` would otherwise lose that file during
  ancestor cleanup for orphaned `a/b/x.go`.

`engine/file-edited` is a warning, since nothing is lost, and `engine/artifact-would-overwrite` is an
error. Each is a diagnostic about the output root, which the engine reports and a threshold or triage
rule evaluates like any other. Whatever either makes of an error, the root it was found in is not
written: its `Changeset` is a no-op ([below](#every-write-is-planned-before-the-verdict)).

## Every write is planned before the verdict

The engine splits writing in two. *Planning* reads a target's output root, reconciles every write
and prune of its generation into a `Changeset`, and writes nothing. *Applying* executes a
`Changeset` and decides nothing. Every target's `Changeset` is built before the run's single verdict
(architecture.md §4), and its diagnostics join the run's, so everything that can fail a run is found
before anything is written, and a failed run writes nothing: of two targets where one would
overwrite a file, neither is written regardless of flag order. Flag order decides nothing else
either: a run's targets have their diagnostics reported and their changesets built and applied in
byte order of their keys.

Planning reads a generation's artifacts, what it was built from (`Inputs`) and its output root,
never the target, its AST or its printer, since `engine/filesync` knows nothing of how a
generation was made ([package layout](packages.md)). So files a renderer outside Morphic printed
would be planned and applied by these same rules, under the same manifest ([the
README](README.md#a-renderer-outside-morphic)).

A `Changeset` that draws an error holds no writes and no prunes, so applying it is a no-op whatever
the verdict. Where the `none` threshold or a triage rule lets such a run continue, the other
targets' roots are written and that one is left untouched: no override overwrites a user-owned file,
or writes into a root holding another target's manifest or a newer Morphic's. The `Changeset` of a
generation that reports an error and holds no artifact is a no-op too, its root unread: emission
stopped ([emit rules](emit/rules.md)), which says nothing of what the SDK holds, so a run let
continue would otherwise prune every file of it. A generation of no artifact that reports a warning
in its place has nothing to emit, and its files are pruned as any dropped file is. One that reports
neither breaks the contract, which planning holds a generation to as the checked call does, since
its caller may have built it (`emitters.ValidateTargetOutput`). A generation that
reports an error beside some artifacts is planned as it is, a file it lacks pruned as a dropped one:
nothing ties a finding to the file it kept from being emitted, and leaving the root of every
generation that reports an error would keep an SDK whose owner lowered one's severity from ever
being written.

Applying a `Changeset`, in order:

1. **The root is verified again.** The plan records what it observed at every path reconciliation
   depended on, including the manifest, the write journal and the temporary path in each directory
   it records a path in (a digest or absence), plus every entry under a colliding path of a planned
   path or its ancestor directories. If any observation no longer matches, or a colliding entry
   appeared or disappeared, the root changed: another run wrote there, or the user saved a file.
   Nothing is written, and `Apply` fails with `ErrRootChanged` naming the root and saying to run
   again, which plans it as it is now. A root planning found absent is created only once this step
   confirms it is still absent, so a refused run leaves no directory behind.
2. **A write journal is written**, `morphic.manifest.pending.json`, through a temporary file of
   the fixed name `.morphic.manifest.pending.json.tmp`, removing any file left there by an
   interrupted run first as its own operation. It holds the `SchemaVersion` and `Target` the
   manifest will state and, for each path, every recorded digest for the generation: those in the
   manifest and any earlier write journal, the digest read at an untracked file the plan overwrites
   or prunes (a marked file or colliding path), and the new digest where the plan writes the path or
   finds it up to date (never at a user-edited path kept as is). At a path the plan writes or finds
   up to date, an earlier write journal's digest is kept only if it is the manifest's or the one
   read there: no other can remain once what planning read there is synced, which this step does
   first. Recording the read digest makes its path tracked: without it, a run interrupted before
   that file's write or prune would leave it with an unknown digest at a tracked path (reported as
   user-edited) or at a colliding path a later generation that drops the path would never revisit.
3. **Prunes come before writes.** Each file the plan prunes — including each temporary file an
   interrupted write left ([below](#every-write-is-planned-before-the-verdict)) — is removed in byte
   order of path, each followed by removing empty ancestor directories; then, in byte order, the
   directory at each dropped entry (an empty directory, or an orphaned tracked path with no file),
   or the deepest one above it where nothing is there, is removed where it is empty, with any
   ancestors that leaves empty. Planning names those directories: a path nothing is at can name a
   thousand, and looking each up would cost the square of its depth. A path a write needs may be
   occupied by a file a prune removes: the old case variant of a renamed file, or a file where a
   directory must go. Writing first on a case-insensitive volume would let the subsequent prune
   delete the new file, or land the file under an old-cased empty directory left by an interrupted
   run.
4. **Each file is replaced atomically**, in byte order of path, after removing the empty directory
   at its path, if one is there, and creating any needed ancestor directories shallow first, each
   removal and directory creation as its own operation: written to `.morphic.tmp` beside it
   (`O_EXCL`), then renamed over the destination under a root opened at the file's directory
   (`os.Root.OpenRoot`) ([emit rules](emit/rules.md)). Files are written one at a time, so one name
   in each directory is enough, and it is the same in every run, so the run after an interrupted one
   knows the file it left. `renameio`, used by other engine writes, picks a random name (v2.0.2),
   which no later run would know, so `atomicfile.ReplaceInRoot` manages the temporary file directly.
   A directory at a write's path that holds anything by then, even an empty directory, is left as it
   is, and the run stops there with `ErrRootChanged`, as an interrupted one does; the next plan
   reports it as blocking the write.
5. **The manifest is written last**, through the write journal's temporary path, whose own rename
   freed it in step 2, and then the write journal is removed.

The write journal is synced before what it records is performed, and the manifest before the
journal is removed. Where an interrupted run left a write
journal, each directory planning read is synced before the new one lands, a colliding one among
them: the interrupted run changed what stands there and may have synced none of it, planning read
it, and a file found up to date is recorded and not written again. Anything else in a directory's
place, a symlink among them, is not synced, nor is a directory gone by then, whose removal is a
change in the one above it. The root is synced once the write journal lands, before step 3; each
directory dirtied by steps 3 and 4 that still exists is synced before the manifest is written; and
the root is synced again before the write journal is removed, and once more after, so no power
loss brings the journal back, by which the next run would take a `.morphic.tmp` its owner saved
since for a leftover. Each file's own bytes are synced before its rename (step 4). Thus a power loss
can roll back renames and removals of steps 3 and 4, but not the write journal once any of them
occurs, nor any of them once the manifest records it. The tree a power loss leaves is none an
interrupted run leaves, since it can keep a later operation and roll back an earlier one. That it
recovers rests on the write journal recording every digest at every path the run touches, and on
the order of these syncs. T-40's sweeps build no such tree, as each run they interrupt stops after
an operation, every one before it kept; its random histories do, each change no sync made durable
kept or rolled back on its own. A volume that does not support directory sync (`EINVAL`, `ENOTSUP`)
proceeds without it.

- **An interrupted write recovers.** A run killed once it has begun to write leaves the write
  journal, which tracks every digest the generation may have written and that of each untracked
  file it set out to replace or prune; planning reads it alongside the manifest. So the next run
  recognizes a half-written tree as belonging to the generation, finishes it, cleans up leftovers,
  and reports no file as user-edited regardless of how many runs were interrupted. Nor does a
  write journal grow across repeated interruptions while the generation's paths stay fixed: at a
  rewritten path it keeps only the manifest digest, the observed digest, and the new digest. A plan
  whose manifest or write journal exceeds the 64 MiB planning limit fails with a Go error before
  any write.
- **A root interrupted while its paths change can outgrow the bound.** A write journal also
  carries every path from an earlier write journal that this run does not rewrite, whether or not
  anything exists there, since they tell the next run what an interruption left to remove, the
  temporary file beside one of them included. Repeatedly interrupted runs that each introduce new
  paths grow it until the next run exceeds 64 MiB and refuses the root (#2623). Removing the write
  journal by hand unblocks it, and leaves the next run no record of what the interrupted runs
  wrote, so each file edited under the root is copied out first: a file they added that carries the
  marker is rewritten where this run generates other bytes, and pruned at a path that collides with
  a generated one, its user's edits since with it and no finding. What they wrote at a path the
  manifest tracks, where this run generates other bytes or none, is reported `engine/file-edited`
  and kept; an unmarked file they added refuses the root where this run generates other bytes there,
  and so does a `.morphic.tmp` they left beside a file this run writes or records. Each finding
  names its file, and deleting those nobody edited lets the run after write what it generates. A
  file they added at a path this run does not generate stays, since nothing tracks it.
- **Known limitations.** Re-verifying the root narrows the window between `Reconcile` and `Apply`
  without closing it: a file saved between that check and its write is overwritten, so concurrent
  runs into one root are not supported. Nor does it re-check whether an empty directory being
  removed has been populated in the meantime: `Remove` refuses non-empty directories, leaving it in
  place for the next plan. Nor does `Apply` re-stat ancestor directories more than once per run, so
  a symlink swapped in for an already-checked ancestor directory during `Apply` is not caught until
  the next plan (`os.Root` still refuses symlinks escaping the root). Nor can planning prevent a
  FIFO swapped in before `Open` from blocking past cancellation; any non-regular file that opens
  without blocking is refused. And the guarantee that a failed run writes nothing covers what
  planning can detect: an `ErrRootChanged` or disk I/O error during `Apply` can occur after an
  earlier target's root was written, and the interrupted root recovers on the next run. Likewise,
  build checks run on the written tree and leave files in place on failure
  ([verification](verification.md#the-output-builds)). Finally, an interrupted rename between two
  colliding paths (case or normalization) does not recover automatically over a concurrent user
  edit: while both paths remain tracked in the write journal, a file its user edited at the
  path the generation does not hold draws `engine/artifact-would-overwrite`
  ([above](#a-file-is-reconciled-by-its-digest)), leaving the interrupted tree and write journal
  until the user edit is reverted or moved. So does one at the path it holds, on a volume that
  resolves both paths to one file, and on one that tells them apart while the file at the other
  path still waits to be pruned; once that is gone, the edited file is kept with
  `engine/file-edited` and the run finishes. Nor is a file its owner saves as `.morphic.tmp` told
  from an interrupted write's while an interrupted run waits to be finished, in a directory of a
  path its write journal records: nothing on disk tells the two apart, so the next run prunes it.
  A run interrupted between removing its write journal and syncing that removal is one that waits
  so, once a power loss brings the journal back.
- **One temporary path in each directory.** A file is written through `.morphic.tmp` in its own
  directory, a name no generated path and no path in the manifest or the write journal holds in any
  segment, by the fold ([emit rules](emit/rules.md)), so no write meets a file or a directory of the
  generation's there. What planning finds at that path decides by what it is and whether an
  interrupted run could have left it. A temporary file is made only in a directory of a path the
  write journal records, and only once that journal is durable, and each later write journal keeps
  the path until a run finishes. So a regular file stored under that name, in a directory of a path
  the write journal on disk records, is one an interrupted write left, whatever its bytes: it is
  pruned in step 3, its directory with it where that leaves it empty, and it is counted among no
  pruned files and reported by no finding. Anything else there is its owner's:

  | At `.morphic.tmp` in a directory | The plan writes a file there | It records a path there and writes none |
  |---|---|---|
  | a file an interrupted write left | prune it, then write | prune it |
  | any other file | `engine/artifact-would-overwrite` | `engine/artifact-would-overwrite` |
  | a directory, a symlink or a device | `engine/artifact-would-overwrite` | leave it |

  The finding names the path as it is stored, before the verdict, as any blocking file is. A file is
  refused where the plan writes none beside it too, because the plan's write journal records a
  path beside it: were the run interrupted, the next one would take the file for a leftover. A plan
  that changes nothing writes no write journal and minds nothing there, and none looks for the
  name in a directory its write journal records no path in. The volume is asked what the path
  resolves to, so where it ignores case a file `.Morphic.Tmp` is one of those rows, and never a
  leftover, since no write stores that name; where it does not, nothing is at the path.
- **A leftover of the manifest's or the journal's own write recovers.** A file at
  `.morphic.manifest.pending.json.tmp` is removed before writing the next write journal.
- **A path below a file is nothing to remove.** A filesystem reports a path traversing a regular
  file as `ENOTDIR` rather than `ENOENT`: a run interrupted after replacing a directory with a file
  leaves older tracked paths beneath it. Applying treats both `ENOENT` and `ENOTDIR` as absent, so
  pruning or ancestor cleanup beneath a file skips missing paths and stops at the file.
- **So is a path the volume cannot hold.** A manifest moved from a volume that takes longer names, or
  edited by hand, can record a path with a segment longer than this one takes, or holding a NUL.
  Planning finds no such entry in a listing, and a lookup of the name fails with `ENAMETOOLONG` or
  `EINVAL`, which planning and applying both read as absent, so its entry is dropped like any other
  path where nothing exists.

The rules were modelled before they were written: planning and applying, over a volume that joins
names that fold alike, a composed and a decomposed letter among them, keeping a replaced file's old
name or taking the new one, and one that joins none, each run interrupted after every single
operation on the disk, the making of a temporary file among them, then rerun with the same
generation and with a later one, interrupted again, and finished. Every sequence ended in the tree
an uninterrupted run leaves, with no write journal, no temporary file, no empty directory the
root did not hold, no file reported as edited, no two names that fold alike where the run wrote one,
and no generated path stored under another name than the manifest's, over every root the model
builds, a run interrupted before its write journal landed being held to the history without it.
Each rule taken out failed sequences of its own: prunes before writes, a write journal that keeps
every earlier path and every earlier digest a file can still match, planning that reads the write
journal, colliding paths reconciled together, an untracked colliding path read off the disk, the
digest read at an untracked file the plan overwrites or prunes, an empty directory at an orphaned
tracked path removed, the empty directories above an orphaned tracked path with no file removed,
passing over a directory already gone, a removal going up that stops at a file, a directory at an
orphaned colliding path read, a file at a colliding path of a directory, a canonically equivalent
name the path's own only where the volume resolves the path to it, and a user-owned empty
subdirectory refused. The orders steps 3 and 4 fix, taken another way, failed none. Two rules change
a verdict and not a tree, which probes beside the model show: an empty directory at a colliding path
is removed where it would else refuse the write on every volume, and, on a case-sensitive volume, a
user-owned directory at a colliding path of an up-to-date file's directory is refused before a write
passes through it, so the verdict does not turn on whether a file's bytes changed. Recording no new
digest at a path kept as user-edited needs a save the sequences do not make, which a trace beside
the model shows: with that digest recorded, a run interrupted once its write journal is written,
and the user then saving exactly those bytes, the next generation replaces a save an uninterrupted
run keeps. With a user's save or deletion between two runs, each interrupted anywhere, the saved
bytes remained, no other file was reported, and every finished run recovered, but where this
document says otherwise: a saved file two tracked paths resolve to keeps both entries on a volume
that joins them, and an interrupted rename is refused over the save (above). Symlinks and an
unreadable manifest are not modelled. T-40 holds the rules, the interrupted runs among them. The
model wrote each file through a numbered name its write journal recorded, where every write now
goes through one name in its directory, which T-40's interrupted runs and random histories hold in
its place. The model is on #2247, in the comment that brings the one its body holds to these rules,
and the user's saves in the comment after it.

## Where generation runs

Morphic is not built for Windows, generation included. The atomic replace an IR document is written
through (`morphic compile -o`), in the package a generation's writer imports too, does not build
there (`GOOS=windows go build ./cmd/morphic` fails in `engine/internal/atomicfile`, morphic
@cfb366317), and the rules above were measured on APFS and modelled over volumes that join names
that fold alike, keeping a replaced file's old name or taking the new one, and one that joins none,
never on NTFS. What a run writes is meant to be portable all the same: every segment of a path it
writes is one Windows takes, and no two paths fold alike ([emit rules](emit/rules.md)), though that
the fold joins every pair NTFS does is assumed there and not measured, and nothing bounds a path's
whole length.

## Regions follow their entity

A `@morphic:keep <name>` region belongs to an entity: the one whose declaration encloses it, or, at
a file's top level, the one whose declaration it follows, else the file's first origin, whose
declaration it precedes. The manifest records each as a `Region`, keyed by that entity's ID, its
correlation key and the region's name, with the region's text and where it lay against the
declaration. A second region of one name in one entity is a warning, and the two stay where they
are, their file kept, since the key cannot tell which goes where. So a region follows its entity, to
the one whose prior entry is the region's ([the names a generation
shipped](refine/naming.md#collisions-and-the-names-a-generation-shipped)): when a rename moves the
entity to another file, the next generation writes the region where it lay against the entity's
declaration there, at the end of the declaration's body when the declaration enclosed it, so a
member a user added stays a member, and before or after the declaration otherwise. The old file,
emptied of generated symbols, is pruned as any other, unless its user edited it outside its regions:
then it is kept, and the regions stay in it ([above](#what-the-manifest-records)).

```go
type Region struct {
    Entity         string        // the entity ID it belongs to
    CorrelationKey string        // that entity's correlation key
    Name           string        // the name its marker gives it, unique within the entity
    Position       string        // where it lay against the entity's declaration: "inside" its
                                 // body, or "before" or "after" it at the file's top level
    File           string        // where it was found
    Text           string        // what it held, markers excluded
}
```

A region whose entity no longer exists is a warning, and kept: its file is not pruned while it holds
one, and the staleness check lists it. Merging stays additive. A mode that rewrote generated code a
user edited would take ordinary three-way merge semantics, the prior generation as the base and
conflicts written with the markers merge tools read, never a merge of its own invention.

## A key that matches nothing

Every ID an input names can outlive its entity: a hint's key in any layer, the group its `Remount`
or a `Mount` names, and a per-target naming or compat overlay's key ([shaping
hints](contract/shaping-hints.md)); a runtime-policy layer's operation key
([layers](contract/runtime-policy.md#layers-and-operations)); and an envelope's `Except` and `Bases`
entries ([envelopes](plan/policy.md#envelopes)). A spec change that removes or renames the entity
leaves the ID matching nothing, and ignoring it would drop the user's customization in silence.

So the engine, which alone holds every input and the prior manifest, matches each such ID against
the document before any stage reads it, those of the inputs every emitter shares once for the run
and an emitter's own once for that emitter. Each that matches nothing is a warning
`emitters/unmatched-key`, not an error, since one configuration may serve several documents: it
fails a run only at a threshold the caller sets to count warnings (architecture.md §4). It names the
input, the ID and, where the prior manifest records a key for that ID and exactly one entity has it,
that entity, as the likely new home. A stage reading such an ID passes over it, since it configures
nothing, so each is reported once, by the one reader that can name where it went. A hint's
`ParamKey`, which names a parameter by its wire identity rather than an ID, is reported so too, with
no new home to name ([client settings](operations/client.md#client-settings)). A prior manifest's
entry for a removed entity is not such an ID: the staleness check reports it.

## A document the user writes around

A README is mostly hand-written, with generated sections: installation, authentication, an
example per feature, a table of contents. A keep region protects hand-written islands in generated
code; a README is the reverse, so it is integrated as blocks. The docs emitter
([docs and mocks](docs-and-mock.md)) returns each generated section as a block with a stable ID,
between `<!-- morphic:block <id> -->` and `<!-- morphic:block:end -->`, in an artifact whose
`Integration.Blocks` is set. The ID is written percent-encoded as a URI path segment is (RFC 3986
§3.3), since one built from an IR ID can hold a space or `-->`, either of which would break the
marker. The engine's integrate step then rewrites only those blocks in the file on disk:

- a block found there is replaced by the new one of its ID, and everything outside the markers is
  kept byte for byte;
- a block marked `<!-- morphic:block <id> frozen -->` is the user's, and kept as it is;
- a block built from an entity's ID follows the entity as [a region
  does](#regions-follow-their-entity): after a rename the entity's new block takes its old one's
  place, and one frozen before it is the entity's block, no second block added beside it;
- a block new to this generation goes after the nearest block before it in the generated order
  that the file holds, else before the nearest one after it, else at the end, so a section first in
  the generated order is not written last;
- a block the generation no longer has is removed, unless frozen, and reported as an info;
- the table of contents is a block of its own, rebuilt last from the headings of the merged file,
  so it lists the user's sections too.

A file integrated as blocks is the user's around them, so it carries no generated header and is
never pruned, and its `Digest` covers its unfrozen blocks alone, an edit elsewhere being no edit. An
edit inside an unfrozen block is replaced as the block is, since freezing is how a user keeps one,
and where those blocks no longer match the digest the file is reported as a warning, so the edit is
not lost unseen.

A file that exists with no markers yet, such as a README written before the SDK was generated,
takes the generated blocks after its own text, and where no file exists the whole artifact is
written.
