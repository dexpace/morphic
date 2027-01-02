# Rules the emit layer holds to

The [template guards](templates.md#two-guards-on-the-boilerplate-templates) say what a template may
contain. These rules hold for the emit layer as a whole, the printer and the engine's write
included, because each is easy to lose once code exists and none shows in a single run's output.
T-25 gives each a test.

A rule over the paths a target returns is one only a bug in the target can break, so it is a duty
of the contract and no finding. The checked call, `ConfiguredTarget.Generate`, refuses an output
that breaks one, with a Go error wrapping `emitters.ErrContract` that names the target, the artifact
and its path, the segment where the rule is over one, and the rule ([the
contract](../contract/emitter.md#the-checked-calls)). It draws no diagnostic: a diagnostic is a
finding about the user's document, which a threshold or a triage rule may let pass, and no document
causes two artifacts on one path. Codes `engine/duplicate-artifact-path`,
`engine/artifact-path-unportable` and `engine/artifact-outside-root` were here before, and under
them a run at the `none` threshold, or one whose triage rule lowered a code's severity, would have
written the tree the rule exists to prevent.

- **No mutable model.** A template receives a value built for it: scalars, and lists and structs of
  scalars, with no pointer, map, function or method anywhere in it. `text/template` calls a method
  of its data, and one with a pointer receiver writes through it, so read-only has to be the value's
  shape rather than a convention. A render can therefore change neither the IR, the plan, the target
  AST nor another artifact.
- **No re-rendering.** Rendered output is never parsed as a template again, so a value from the
  document that looks like template syntax comes out verbatim. The printer escapes a value for what
  it writes into, since a target's own syntax re-reads text as a template does: a Kotlin `$` in a
  string would interpolate, a `*/` in a description would end a KDoc comment, and a `/*`, as a
  description of paths may hold, would open one inside it that nothing closes, since Kotlin's
  comments nest. Kotlin writes the two `&#42;/` and `/&#42;`, which a KDoc renders as the document
  has them, and TypeScript the first as `*\/` and an `@` after white space as `\@`, since JSDoc
  opens a tag at one there, within a line too, and at no other, a code span's `user@example.com`
  among them: from 5.4.5 on, 10 of the golden spec's descriptions and summaries, some 28,000
  distinct texts, lost what followed one, `(e.g., @cf/google/…` among them (spec @490dda2e).
  Markdown undoes neither escape in a code span or block, so the printer writes one holding such a
  character as HTML, `<code>` or `<pre>`, each character Markdown or HTML would read there an
  entity: the golden spec has a `/*` in such a span where it gives the URIs an application allows,
  and an `@` in another.
- **Hermetic functions.** A template function reads its arguments and nothing else: no environment,
  clock, network or filesystem. The function map is a literal list, and the lint refuses `call`,
  which would run any function a value held.
- **Deterministic scheduling.** Emission may run in parallel, with bounded workers, over a queue
  built in the plan's key order, each result stored at its place in that queue, so the order work
  finishes in changes nothing. A target returns its artifacts sorted by `Path`, which the checked
  call holds.
- **Locale-independent ordering.** Every sort compares bytes, which for UTF-8 is code-point order,
  as Go's `slices.Sort` on strings does. Nothing imports a collation, and `LC_ALL` changes no
  output.
- **One artifact per path.** Two artifacts of a target that share a path are a breach. Paths are
  compared by the path fold below, since a file system that ignores case keeps only one of `Foo.go`
  and `foo.go`. The refusal is a backstop: a target holds the names it writes as paths apart by the
  same fold, or writes two that fold alike to one path
  ([collisions](../refine/naming.md#collisions-and-the-names-a-generation-shipped)), so two spec
  names that fold alike never reach it.
- **No path is a directory of another.** A file cannot sit where a directory must, so an
  artifact `a` beside one at `a/b` is a breach, and by the fold so is `Models` beside
  `models/x.go`, which a file system that ignores case makes the same pair.
- **One spelling per directory.** Of the directories the paths pass through, any two that fold
  alike are spelled alike, so `Models/a.go` beside `models/b.go` is a breach, as it is beside
  `models/sub/b.go`. A file system that ignores case keeps both files under the spelling written
  first, where the manifest records the other, and one that does not holds two directories no other
  volume can. A directory on disk that folds as one a generated path passes through, and is spelled
  otherwise, is the writer's to reconcile
  ([write / integrate](../write-integrate.md#a-file-is-reconciled-by-its-digest)).
- **No path is the manifest's own.** The engine keeps the generation's manifest at the output root,
  as `morphic.manifest.json`, and while it writes, `morphic.manifest.pending.json` beside it, each
  written through `.morphic.manifest.pending.json.tmp` ([write
  / integrate](../write-integrate.md#every-write-is-planned-before-the-verdict)). An artifact at any
  of the three paths, or under one as a directory, compared by the fold, is a breach: the manifest's
  own writes would meet it, after the run's verdict. A manifest or write journal recording such a
  path is refused as it is decoded, by the same comparison. A recorded path is held to no other
  segment rule than this and the next: a write journal records what was on disk at a path that
  collides with a generated one, which may be longer than a segment the engine writes, and a
  manifest a build with newer Unicode tables wrote may record a character this build's tables leave
  unassigned, which `ValidateSegment` would refuse. No valid document leads a target there: a snapshot
  label takes a directory other than any of the three names ([contract
  rules](../contract/emitter.md#contract-rules-the-type-system-and-tests-enforce)), and the docs
  route plan refuses a page routed there as its own finding
  ([docs](../docs-and-mock.md#routes-and-links)).
- **No path holds the temporary file's name.** The engine writes each file through `.morphic.tmp`
  (`manifest.TemporaryName`), a temporary file in the file's own directory ([write /
  integrate](../write-integrate.md#every-write-is-planned-before-the-verdict)). An artifact path any
  segment of which folds to that name, its file's or a directory's, at any depth, is a breach: a
  write into the same directory would meet it, after the run's verdict. A manifest or write
  journal recording such a path is refused as it is decoded, by the same comparison. No valid
  document leads a target there: a snapshot label takes a directory other than it, as it does the
  manifest's names, and the docs route plan refuses a page routed there.
- **The path fold.** Two paths are one where their folds are equal, and a string's fold
  (`pathfold.Fold`, the one implementation the engine, the contract, naming and the manifest compare
  by) is its canonical decomposition (NFD) with each character upper-cased by its simple mapping,
  then folded by `golang.org/x/text/cases.Fold`, Unicode's full case folding. It is to join every
  pair a file system Morphic writes to makes one path, and each step is there for a measurement, on
  APFS (macOS 26.5.2, Go 1.27.4, `golang.org/x/text` 0.44.0, Unicode 17.0.0), of every spelling of
  each assigned character but a private-use one (the character, its NFC, NFD, NFKC, NFKD, full
  upper, lower and title, and folded forms) behind an `a`, 173,237 names that APFS made 158,204
  files, and of the spellings of 40,000 names of one to four characters a seeded generator draws
  from the 15,446 that case folding, composition or mark order acts on (each name, its NFC, NFD,
  full upper, lower and folded forms, its marks reversed and each character decomposed alone),
  93,823 names, which it made 38,588. The fold parted no two names APFS made one file in either,
  while joining one pair it kept apart, `aı` and `ai`, which costs a name a suffix where folding
  less would lose a file. Decomposing the whole name comes first because APFS joins a composed `é`
  with a decomposed one, and two marks in either order: decomposing each character alone, which
  reorders no marks, split the names of one file 1,293 times in the second, as it parts `q` with
  U+0323 and U+0307 from the two reversed. Upper-casing comes before folding because `cases.Fold`
  alone, Unicode's canonical caseless match over these tables, split them 86 times in the first and
  1,252 in the second, each Cherokee letter against its other case among them, as that function maps
  each to the other; Go's own tables upper-case both alike first. A final NFD, as the canonical
  caseless match ends with, changed no answer in either, so it is not taken, and a fold of ASCII
  letters alone split them 14,694 and 55,123 times. The decomposition is the whole one: `norm.NFD`
  writes Unicode's stream-safe form, ordering no mark across the U+034F it inserts after 30
  characters in a row that it counts as non-starters, every combining mark among them, while APFS
  orders a run of 31, the longest it writes. So the fold decomposes a name `norm.NFD` cuts a
  character at a time and orders each run of marks by combining class; over a third sweep, 1,000
  seeded draws of 28 to 31 marks in a row behind a starter, each beside itself with each two
  neighbouring marks swapped, 29,462 names, which APFS made 11,324 files, it parted none APFS made
  one file and joined none it kept apart, where `norm.NFD` alone parted 164, each at 31.
  `strings.EqualFold` parts `Straße` from `Strasse` and a composed `é` from a decomposed one, which
  APFS makes one path (#1729). That the fold joins every pair NTFS makes one path is an assumption,
  not a measurement: NTFS compares names through an upper-case table each volume stores, which no
  run here read, and the same sweeps on an NTFS volume would settle it. A file system that tells
  case apart joins fewer. Unicode's stability policies keep the case folding and decomposition of a
  string of assigned characters across its versions, so a toolchain moving Unicode refolds only a
  name holding a character the older one left unassigned. So the fold reads the tables Morphic is
  built with, Go's `unicode` and those `golang.org/x/text` picks for the Go release, where casing
  reads a named version's ([target options](../contract/options.md)): each of the 149,249 characters
  the tables of Go 1.26.3 hold, Unicode 15.0.0's, each assigned but private use, which folds to
  itself, the surrogates, which no UTF-8 name holds, and NUL and `/`, which no file name holds,
  folds alike built with it and with Go 1.27.3, which holds Unicode 17.0.0, though `unicode.ToUpper`
  differs between them at 55 code points, and a character the older left unassigned was no letter to
  the word grammar either, so a name holding one changes its words with the release whatever the
  fold reads. T-52 holds it.
- **A segment every file system writes.** Each segment of an artifact's path, a snapshot label's
  directory among them, is one `pathfold.ValidateSegment` admits. It is not empty, is valid UTF-8,
  which APFS refuses a name without, and is at most 255 bytes, the least any file system takes: ext4
  documents 255 bytes, and APFS, as NTFS documents, 255 UTF-16 units, which on macOS 26.5.2 took 255
  `日`, 765 bytes, and refused 256 `a`. No segment is a Windows device name up to its first dot,
  trailing spaces dropped, in any letter case: `con`, `prn`, `aux`, `nul`, `conin$`, `conout$`, or
  `com` or `lpt` followed by a digit or by `¹`, `²` or `³`, which covers what Windows documents and
  what Go refuses, so `aux.v1.go` and `nul .txt` are each one. `go build` builds a module holding
  `aux.go`, but `golang.org/x/mod` 0.42.0 refused to zip it (`malformed file path "aux.go": "aux"
  disallowed as path element component on Windows`), and a module the proxy cannot zip is one no
  caller downloads. No segment holds a character Windows refuses in a name, `<`, `>`, `:`, `"`, `/`,
  `\`, `|`, `?`, `*` or one below U+0020, or ends in `.` or a space. No segment holds a code point
  the tables Morphic is built with leave unassigned (general category `Cn`, the noncharacters among
  them), or more than 30 combining marks in a row, a mark being a character of non-zero canonical
  combining class and the count taken in the canonical decomposition, so a letter composed with a
  mark adds one. APFS (macOS 26.5.2) refused each of the 814,730 unassigned code points behind an
  `a` and wrote every other from U+0080, and refused 32 marks in a row where it wrote 31, so the
  rule refuses one length APFS writes; a run of characters of class zero it wrote at every length a
  segment holds, 85 conjoining vowels (U+1161) among them, and the rule admits it. It reads the
  building release's tables, as the fold does: a character newer than the tables of the system
  written to is admitted and fails there at its write, and one newer than Morphic's is refused until
  a release holds it. A path breaking one is a breach. This is a backstop as well: each target
  renders the names it writes as paths so that no spec name reaches it, and a snapshot label, which
  the engine takes as the document writes it, is held to these rules before any run that writes it
  as a directory, where breaking one is a finding about the document,
  `engine/snapshot-label-invalid` ([contract
  rules](../contract/emitter.md#contract-rules-the-type-system-and-tests-enforce),
  [naming](../refine/naming.md#a-name-too-long-for-a-path-is-shortened),
  [Go](../targets/go/naming.md#file-names),
  [TypeScript](../targets/typescript/naming.md#files-and-entries),
  [Kotlin](../targets/kotlin/naming.md#reserved-names),
  [docs](../docs-and-mock.md#routes-and-links)). A file's own name is held to the same 255 bytes as
  a directory's, since the temporary file it is written through takes nothing from its name (above).
  T-25 holds it.
- **Formatter failures.** A formatter that fails is the located, hard diagnostic of the [format
  pass](templates.md#two-guards-on-the-boilerplate-templates), and its artifact is not written:
  `Format` has no path that returns its input. No artifact reads the build that made it — a
  timestamp, a VCS stamp, an absolute path — so a build's flags change no byte. What a build can
  change is `go/format`, which is compiled into Morphic and which a Go release may revise, so moving
  the toolchain a release is built with is a change to the output, which T-6's goldens show.
  Kotlin's formatter and TypeScript's run outside `Generate`, and each target's printer lays out
  what its formatter checks ([Kotlin](../targets/kotlin/overview.md#formatting),
  [TypeScript](../targets/typescript/overview.md#formatting)).
- **Nothing written, something said.** A target that returns no artifact reports why, as an error
  diagnostic where an error prevented emission (such as a formatter failure above) or as a warning
  `emitters/<target>/no-artifacts` naming the cause, such as a `Scope` that matches nothing or a
  document with no type or operation, so an empty directory never reads as success. The code says
  the output carrying it holds no artifact, so it never stands beside one, and it is a warning,
  since where an error stopped emission the error says why. The checked call holds to this each
  output a target returns, one snapshot's for a cross-version target, which is run once on each:
  beside an artifact, a finding coded `emitters/<target>/no-artifacts` is a breach; with no
  artifact, each finding so coded must be a warning, and the output must carry an error diagnostic
  or that warning, or it is a breach. An error with no artifact says nothing of what the SDK holds,
  so where a threshold or a triage rule lets that run go on, the target's root is left as it was,
  while the warning with none is a generation of no file, whose root is emptied of the files the
  last one wrote; an error beside some artifacts leaves them written and the files missing pruned
  ([write / integrate](../write-integrate.md#every-write-is-planned-before-the-verdict)).
  Configuring writes nothing and is no generation, so `Registry.Configure` refuses the code
  outright, at any severity, as a breach ([the contract](../contract/emitter.md#the-checked-calls)).
- **Contained writes.** Every `Path` is one `manifest.ValidatePath` admits, or the generation is a
  breach and nothing of the run is written. Its rule is lexical: it reads the string alone, so its
  verdict is the same on every host. The path is forward-slashed, holding no `\`; clean, which
  `path.Clean` leaves as it is; local, neither starting with `/` nor being `..` or starting with
  `../`; and names a file, not being `.`. Together these leave no segment empty, `.` or `..`. Clean
  is required because `a//b` and `a/./b` are each a second spelling of `a/b` that the fold, which
  compares strings, does not join with it. The same call holds the manifest's own names (above), and
  `manifest.Decode` holds every path a manifest records to it, so a generation writes no path its
  next run's manifest refuses to read. `filepath.IsLocal`, which this rule once named, reads the
  host's syntax: over a clean path other than `.` holding no `\` it agrees with this rule on Linux
  and macOS, and on Windows it also refuses `nul` and `C:/a`, which no generation writes, since
  `pathfold.ValidateSegment` refuses a device name and a `:` in a segment (above). The engine then reads
  and writes through an `os.Root` opened at the target's output root, which refuses what only the
  disk shows: a symlink in the tree that leaves it. A string prefix is no check, as `out-evil`
  starts with `out`, and a lexical check alone passes the symlink.
