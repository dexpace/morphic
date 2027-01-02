// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
)

// outcome is what a plan decides, read off its description and findings.
type outcome struct {
	Writes, Prunes, DroppedDirectories, Kept, Findings []string
	Nothing                                            bool
}

// outcomeOf returns what a plan decided.
func outcomeOf(described filesync.Description, findings []string) outcome {
	return outcome{
		Writes: writtenPaths(described), Prunes: described.Prunes, DroppedDirectories: described.DroppedDirectories,
		Kept: described.Edited, Findings: findings, Nothing: described.NoOp,
	}
}

// scenario is a root, a generation, and what planning decides there on each
// kind of volume: want, or joined on a volume joining names that fold alike
// where that differs.
type scenario struct {
	root   func(t *testing.T, memory *fakeMemoryVolume)
	held   emitters.TargetOutput
	joined *outcome
	name   string
	want   outcome
}

const (
	firstGeneration = filesync.CodeManifestAbsent
	fileEdited      = filesync.CodeFileEdited + " "
	wouldOverwrite  = filesync.CodeArtifactWouldOverwrite + " "
)

// editedUnderItsMarker is a generated file its owner added a line to, its
// generated-by line kept.
const editedUnderItsMarker = "// " + emitters.GeneratedMarker + "\n1\n// mine\n"

// rootTracking returns a root setup writing a manifest recording files, and
// each file of onDisk.
func rootTracking(files, onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		memory.put(manifest.FileName, manifestOf(t, files))
		for filePath, content := range onDisk {
			memory.put(filePath, content)
		}
	}
}

// rootHolding returns a root setup writing each file of onDisk and nothing else.
func rootHolding(onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(_ *testing.T, memory *fakeMemoryVolume) {
		for filePath, content := range onDisk {
			memory.put(filePath, content)
		}
	}
}

// movedInputs returns a root setup writing each file of onDisk and a manifest
// listing them as they are, recorded from inputs other than the plan's.
func movedInputs(onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		recorded := manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Target: string(testTarget), OptionsVersion: 1,
			Inputs: manifest.Inputs{DocumentDigest: "an older document", PlanDigest: inputs.PlanDigest, MorphicBuild: inputs.MorphicBuild, ConfigDigest: inputs.ConfigDigest}}
		for _, trackedPath := range slices.Sorted(maps.Keys(onDisk)) {
			recorded.Files = append(recorded.Files, manifest.File{Path: trackedPath, Digest: manifest.Digest([]byte(onDisk[trackedPath]))})
			memory.put(trackedPath, onDisk[trackedPath])
		}
		raw, err := manifest.Encode(recorded)
		require.NoError(t, err)
		memory.put(manifest.FileName, string(raw))
	}
}

func tableScenarios() []scenario {
	one := marked("1")
	return []scenario{
		{name: "a first generation writes every file", root: rootHolding(nil),
			held: generationHolding(map[string]string{"a.go": "1", "b/c.go": "1"}),
			want: outcome{Writes: []string{"a.go", "b/c.go"}, Findings: []string{firstGeneration}}},
		{name: "a first generation of no file writes its manifest", root: rootHolding(nil),
			held: generationHolding(nil), want: outcome{Findings: []string{firstGeneration}}},
		{name: "a regeneration that changes nothing does nothing",
			root: rootTracking(map[string]string{"a.go": one, "b/c.go": one}, map[string]string{"a.go": one, "b/c.go": one}),
			held: generationHolding(map[string]string{"a.go": "1", "b/c.go": "1"}), want: outcome{Nothing: true}},
		{name: "a file whose digest is known is written",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": one}),
			held: generationHolding(map[string]string{"a.go": "2"}), want: outcome{Writes: []string{"a.go"}}},
		{name: "a dropped file is pruned by its digest, marked or not",
			root: rootTracking(map[string]string{"a.go": one, "b.json": "{}"}, map[string]string{"a.go": one, "b.json": "{}"}),
			held: generationHolding(nil), want: outcome{Prunes: []string{"a.go", "b.json"}}},
		{name: "a generated file its owner edited is kept",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": "mine"}),
			held: generationHolding(map[string]string{"a.go": "2"}),
			want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a generated file its owner edited under its marker is kept",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": editedUnderItsMarker}),
			held: generationHolding(map[string]string{"a.go": "2"}),
			want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a dropped file its owner edited is kept",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": "mine"}),
			held: generationHolding(nil), want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a dropped file its owner edited under its marker is kept",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": editedUnderItsMarker}),
			held: generationHolding(nil), want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a generated file its owner deleted is written again", root: rootTracking(map[string]string{"a.go": one}, nil),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{Writes: []string{"a.go"}}},
		{name: "a write journal beside an unchanged root is work",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}))
			},
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}},
		{name: "a checkout's line endings are no edit",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": "\ufeff// " + emitters.GeneratedMarker + "\r\n1\r\n"}),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{Nothing: true}},
		{name: "a write journal's digests are the generation's",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {marked("0")}})).put("a.go", marked("0"))
			},
			held: generationHolding(nil), want: outcome{Prunes: []string{"a.go"}, Findings: []string{firstGeneration}}},
		{name: "with the manifest deleted a file the generation drops stays",
			root: rootHolding(map[string]string{"a.go": one}), held: generationHolding(map[string]string{"b.go": "1"}),
			want: outcome{Writes: []string{"b.go"}, Findings: []string{firstGeneration}}},
		{name: "a run whose inputs alone moved rewrites its manifest", root: movedInputs(map[string]string{"a.go": one}),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}},
		{name: "a kept edited tracked file whose fold leads a generated path refuses it",
			root: rootTracking(map[string]string{"Models": one}, map[string]string{"Models": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{fileEdited + "Models", wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a generated path a kept edited tracked file's fold passes through refuses it",
			root: rootTracking(map[string]string{"Models/user.go": one}, map[string]string{"Models/user.go": "mine"}),
			held: generationHolding(map[string]string{"models": "1"}),
			want: outcome{Findings: []string{fileEdited + "Models/user.go", wouldOverwrite + "models"}, Nothing: true}},
		{name: "a marked untracked file is written", root: rootHolding(map[string]string{"a.go": marked("0")}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Writes: []string{"a.go"}, Findings: []string{firstGeneration}}},
		{name: "a marked untracked file is written where its marker ends at the last byte read",
			root: rootHolding(map[string]string{"a.go": markedAtTheHeadsEnd(0) + "\n0"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Writes: []string{"a.go"}, Findings: []string{firstGeneration}}},
		{name: "an untracked file is refused where its marker ends a byte past what is read",
			root: rootHolding(map[string]string{"a.go": markedAtTheHeadsEnd(1) + "\n0"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.go"}, Nothing: true}},
		{name: "a marked untracked file is refused where the artifact holds no marker",
			root: rootHolding(map[string]string{"a.json": marked("0")}), held: generationHolding(map[string]string{"a.json": "{}"}, "a.json"),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.json"}, Nothing: true}},
		{name: "a file that can hold no comment is written and pruned by its digest",
			root: rootTracking(map[string]string{"a.json": "{}", "b.json": "[]"}, map[string]string{"a.json": "{}", "b.json": "[]"}),
			held: generationHolding(map[string]string{"a.json": `{"a": 1}`}, "a.json"),
			want: outcome{Writes: []string{"a.json"}, Prunes: []string{"b.json"}}},
		{name: "an unmarked untracked file is refused", root: rootHolding(map[string]string{"a.go": "mine"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.go"}, Nothing: true}},
		{name: "a symlink under a directory at a generated path refuses the write",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.symlink("d/l") }, held: generationHolding(map[string]string{"d": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "d"}, Nothing: true}},
		{name: "a symlink beside a pruned file refuses a write where their directory stands",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"m/a.go": one}, map[string]string{"m/a.go": one})(t, memory)
				memory.symlink("m/l")
			},
			held: generationHolding(map[string]string{"m": "1"}), want: outcome{Findings: []string{wouldOverwrite + "m"}, Nothing: true}},
		{name: "a marked file under a name canonically equivalent to a tracked one is the owner's",
			root: rootTracking(map[string]string{"\u00e9": one}, map[string]string{"\u00e9": marked("2"), "e\u0301": marked("3")}),
			held: generationHolding(map[string]string{"\u00e9": "4"}),
			want: outcome{Findings: []string{wouldOverwrite + "\u00e9"}, Nothing: true}},
		{name: "a file renamed in letter case is pruned and written",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a file renamed in letter case alone is pruned and written",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one}),
			held: generationHolding(map[string]string{"SetUp.kt": "1"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a file renamed in letter case that already holds the new bytes is pruned and written",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": marked("2")}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a rename over an owner's edit of the old name is refused",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a rename over an owner's edit of the old name under its marker is refused",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": editedUnderItsMarker}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a rename over a symlink at the old name is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"Setup.kt": one}, nil)(t, memory)
				memory.symlink("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "paths whose segments join alike do not collide",
			root: rootTracking(map[string]string{"ab/c": one}, map[string]string{"ab/c": "mine"}),
			held: generationHolding(map[string]string{"a/bc": "1"}),
			want: outcome{Writes: []string{"a/bc"}, Kept: []string{"ab/c"}, Findings: []string{fileEdited + "ab/c"}}},
		{name: "a file becomes a directory",
			root: rootTracking(map[string]string{"docs": one}, map[string]string{"docs": one}),
			held: generationHolding(map[string]string{"docs/index": "2"}),
			want: outcome{Writes: []string{"docs/index"}, Prunes: []string{"docs"}}},
		{name: "a directory becomes a file",
			root: rootTracking(map[string]string{"docs/index": one}, map[string]string{"docs/index": one}),
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Writes: []string{"docs"}, Prunes: []string{"docs/index"}}},
		{name: "an owner's file under a directory a write replaces is refused",
			root: rootTracking(map[string]string{"docs/index": one}, map[string]string{"docs/index": one, "docs/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "docs"}, Nothing: true}},
		{name: "an owner's file where a write needs a directory is refused", root: rootHolding(map[string]string{"a": "mine"}),
			held: generationHolding(map[string]string{"a/b": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a/b"}, Nothing: true}},
		{name: "an owner's empty subdirectory under a directory a write replaces is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"docs/index": one}, map[string]string{"docs/index": one})(t, memory)
				memory.directory("docs/sub")
			},
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "docs"}, Nothing: true}},
		{name: "an empty directory at a write's path is no obstacle",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.directory("docs") },
			held: generationHolding(map[string]string{"docs": "1"}),
			want: outcome{Writes: []string{"docs"}, Findings: []string{firstGeneration}}},
		{name: "a dropped path the disk no longer holds is dropped",
			root: rootTracking(map[string]string{"a.go": one, "gone/b.go": one}, map[string]string{"a.go": one}),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}},
		{name: "a dropped path under a file is dropped",
			root: rootTracking(map[string]string{"docs/index": one}, map[string]string{"docs": "mine"}),
			held: generationHolding(nil), want: outcome{}},
		{name: "a tree of directories becomes a file",
			root: rootTracking(map[string]string{"docs/a/b.go": one}, map[string]string{"docs/a/b.go": one}),
			held: generationHolding(map[string]string{"docs": "1"}),
			want: outcome{Writes: []string{"docs"}, Prunes: []string{"docs/a/b.go"}}},
		{name: "a file where the directories of a dropped path stand empty",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"a/b/x.go": one}, nil)(t, memory)
				memory.directory("a/b")
			},
			held: generationHolding(map[string]string{"a": "1"}), want: outcome{Writes: []string{"a"}, DroppedDirectories: []string{"a/b"}}},
		{name: "a file where the directories of a dropped path stand empty, the lowest gone",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"a/b/c/x.go": one}, nil)(t, memory)
				memory.directory("a/b")
			},
			held: generationHolding(map[string]string{"a": "1"}), want: outcome{Writes: []string{"a"}, DroppedDirectories: []string{"a/b"}}},
		{name: "a directory a dropped path was in stays where it holds anything",
			root: rootTracking(map[string]string{"lib/gone.go": one}, map[string]string{"lib/mine.txt": "mine"}),
			held: generationHolding(nil), want: outcome{DroppedDirectories: []string{"lib"}}},
		{name: "each directory dropped paths were in is named once, in byte order",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"new.go": one, "z/gone.go": one, "z/deep/gone.go": one, "m/gone.go": one}, map[string]string{"new.go": one})(t, memory)
				memory.directory("z")
				memory.directory("m")
				memory.directory("NEW.GO")
			},
			held: generationHolding(map[string]string{"new.go": "1"}), want: outcome{DroppedDirectories: []string{"NEW.GO", "m", "z"}}},
		{name: "an empty directory at an orphaned path is dropped",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"a.go": one}, nil)(t, memory)
				memory.directory("a.go")
			},
			held: generationHolding(nil), want: outcome{DroppedDirectories: []string{"a.go"}}},
	}
}

func collidingScenarios() []scenario {
	one := marked("1")
	composed, decomposed := "caf\u00e9/a.go", "cafe\u0301/a.go"
	composedName, decomposedName := "m/caf\u00e9.go", "m/cafe\u0301.go"
	return []scenario{
		{name: "an owner's directory at a colliding path of a directory is refused",
			root: rootHolding(map[string]string{"Models/x.txt": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "an owner's file at a colliding path of a directory is refused",
			root: rootHolding(map[string]string{"Models": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "an owner's directory at a colliding path of an unchanged file's directory is refused",
			root: rootTracking(map[string]string{"models/a.go": one}, map[string]string{"models/a.go": one, "Models/x.txt": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a directory at a colliding path the prunes empty is no obstacle",
			root: rootTracking(map[string]string{"Models/a.go": one}, map[string]string{"Models/a.go": one}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Writes: []string{"models/a.go"}, Prunes: []string{"Models/a.go"}}},
		{name: "an owner's directory at a colliding path two directories up is refused",
			root: rootHolding(map[string]string{"Models/x.txt": "mine"}),
			held: generationHolding(map[string]string{"models/deep/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/deep/a.go"}, Nothing: true}},
		{name: "a file of the generation's in a colliding directory nothing tracks is written again",
			root: rootHolding(map[string]string{"Models/a.go": one}), held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Writes: []string{"models/a.go"}, Prunes: []string{"Models/a.go"}, Findings: []string{firstGeneration}}},
		{name: "an owner's edit under its marker is refused where the volume resolves the tracked path to it",
			root:   rootTracking(map[string]string{"a.go": one}, map[string]string{"A.go": editedUnderItsMarker}),
			held:   generationHolding(map[string]string{"a.go": "2"}),
			want:   outcome{Writes: []string{"a.go"}, Prunes: []string{"A.go"}},
			joined: &outcome{Findings: []string{wouldOverwrite + "a.go"}, Nothing: true}},
		{name: "each path is refused for what is in its own way, in one plan",
			root: rootHolding(map[string]string{"client.go": "mine", "internal": "mine", "Models/x.txt": "mine", manifest.TemporaryName: "mine"}),
			held: generationHolding(map[string]string{"client.go": "1", "internal/http.go": "1", "models/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + manifest.TemporaryName,
				wouldOverwrite + "client.go", wouldOverwrite + "internal/http.go", wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a symlink in a path's way is reported beside the temporary name its write needs",
			root: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put("lib/"+manifest.TemporaryName, "mine")
				memory.symlink("lib/a.go")
			},
			held: generationHolding(map[string]string{"lib/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "lib/" + manifest.TemporaryName, wouldOverwrite + "lib/a.go"}, Nothing: true}},
		{name: "a path refused for one of its colliding files prunes the others, which refuse no path",
			root: rootHolding(map[string]string{"Models/A.go": "mine", "Models/a.go": marked("0")}),
			held: generationHolding(map[string]string{"models/a.go": "1", "models/b.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a second file in a refused path's way is in the way of what it alone blocks",
			root: rootHolding(map[string]string{"Models/A.go": "mine", "Models/a.go": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1", "models/b.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go", wouldOverwrite + "models/b.go"}, Nothing: true}},
		{name: "a directory refused at one path is not refused above another it alone keeps",
			root: rootHolding(map[string]string{"Models/a/mine.txt": "mine"}),
			held: generationHolding(map[string]string{"models/a": "1", "models/b": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a"}, Nothing: true}},
		{name: "an owner's edit beside another colliding file of its owner is reported with it",
			root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": "mine", "A.go": "mine"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "a.go", fileEdited + "a.go"}, Nothing: true}},
		{name: "a refused path is reported and not what its file keeps from being written",
			root: rootTracking(map[string]string{"Models/a.go": one, "Models/b.go": one}, map[string]string{"Models/a.go": "mine", "Models/b.go": one}),
			held: generationHolding(map[string]string{"models/a.go": "1", "models/b.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a file of the generation's at a colliding path nothing tracks is written again",
			root: rootHolding(map[string]string{"Readme.md": one}), held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Writes: []string{"README.md"}, Prunes: []string{"Readme.md"}, Findings: []string{firstGeneration}}},
		{name: "an owner's file at a colliding path nothing tracks is refused",
			root: rootHolding(map[string]string{"readme.md": "mine"}), held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "README.md"}, Nothing: true}},
		{name: "an empty directory at a colliding path is removed",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.directory("B.GO") }, held: generationHolding(map[string]string{"b.go": "1"}),
			want: outcome{Writes: []string{"b.go"}, DroppedDirectories: []string{"B.GO"}, Findings: []string{firstGeneration}}},
		{name: "a directory holding anything at an orphaned colliding path is refused",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a directory holding anything at an orphaned colliding path is refused beside an up-to-date generated file",
			root: rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"SetUp.kt": one, "Setup.kt/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "an empty directory at an orphaned colliding path is removed beside an up-to-date generated file",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"SetUp.kt": one})(t, memory)
				memory.directory("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "1"}), want: outcome{DroppedDirectories: []string{"Setup.kt"}}},
		{name: "an owner's edit beside an empty directory at a colliding path is kept",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"models/user.go": one}, map[string]string{"models/user.go": "mine"})(t, memory)
				memory.directory("models/User.go")
			},
			held: generationHolding(map[string]string{"models/user.go": "1"}),
			want: outcome{Kept: []string{"models/user.go"}, DroppedDirectories: []string{"models/User.go"}, Findings: []string{fileEdited + "models/user.go"}}},
		{name: "an owner's edit beside a directory holding anything at a colliding path is refused",
			root: rootTracking(map[string]string{"user.go": one}, map[string]string{"user.go": "mine", "User.go/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"user.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "user.go", fileEdited + "user.go"}, Nothing: true}},
		{name: "an owner's edit beside a generated file at a colliding path is refused",
			root: rootTracking(map[string]string{"user.go": one, "User.go": one}, map[string]string{"user.go": "mine", "User.go": one}),
			held: generationHolding(map[string]string{"user.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "user.go"}, Nothing: true}},
		{name: "a file both tracked paths name is pruned once",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"SetUp.kt": {marked("2")}}))
			},
			held: generationHolding(nil), want: outcome{Prunes: []string{"Setup.kt"}},
			joined: &outcome{Prunes: []string{"SetUp.kt"}}},
		{name: "a file at one of two orphaned colliding paths is pruned and the generated one written",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"SETUP.kt": {marked("2")}}))
			},
			held:   generationHolding(map[string]string{"SetUp.kt": "3"}),
			want:   outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}},
			joined: &outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"SETUP.kt"}}},
		{name: "an owner's edit at the new path of an interrupted rename is kept where the volume tells the two apart",
			root:   interruptedRename("SetUp.kt"),
			held:   generationHolding(map[string]string{"SetUp.kt": "3"}),
			want:   outcome{Kept: []string{"SetUp.kt"}, Findings: []string{fileEdited + "SetUp.kt"}},
			joined: &outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "an owner's file at the new path of a rename interrupted before its prune is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				interruptedRename("SetUp.kt")(t, memory)
				memory.put("Setup.kt", one)
			},
			held: generationHolding(map[string]string{"SetUp.kt": "3"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "one entry in the way of two paths is named at each",
			root: rootHolding(map[string]string{"internal": "mine"}),
			held: generationHolding(map[string]string{"internal/a.go": "1", "internal/b.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "internal/a.go", wouldOverwrite + "internal/b.go"}, Nothing: true}},
		{name: "an owner's edit at the old path of an interrupted rename is refused",
			root: interruptedRename("Setup.kt"), held: generationHolding(map[string]string{"SetUp.kt": "3"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a path tracked in another normalization collides though the volume resolves both to one file",
			root: rootTracking(map[string]string{decomposedName: one}, map[string]string{composedName: one}),
			held: generationHolding(map[string]string{composedName: "1"}),
			want: outcome{DroppedDirectories: []string{"m"}}, joined: &outcome{Writes: []string{composedName}, Prunes: []string{decomposedName}}},
		{name: "an owner's directory at a colliding path of a generated path is refused",
			root: rootHolding(map[string]string{"B.GO/x": "mine"}), held: generationHolding(map[string]string{"b.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "b.go"}, Nothing: true}},
		{name: "an owner's directory at a colliding path of a generated path is refused beside a tracked file",
			root: rootTracking(map[string]string{"foo": one}, map[string]string{"foo": one, "FOO/mine.txt": "mine"}),
			held: generationHolding(map[string]string{"Foo": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "Foo"}, Nothing: true}},
		{name: "an owner's directory at a colliding path of a generated path is refused beside a marked file",
			root: rootHolding(map[string]string{"Readme.md": one, "README.MD/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "README.md"}, Nothing: true}},
		{name: "a symlink above an orphaned path colliding with a generated one is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"a/x.go": one}, nil)(t, memory)
				memory.symlink("a")
			},
			held: generationHolding(map[string]string{"A/x.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "A/x.go"}, Nothing: true}},
		{name: "an empty directory at an orphaned colliding path is no obstacle",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootTracking(map[string]string{"Setup.kt": one}, nil)(t, memory)
				memory.directory("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, DroppedDirectories: []string{"Setup.kt"}}},
		{name: "another normalization is the same name only where the volume answers with it",
			root:   rootTracking(map[string]string{composed: one}, map[string]string{decomposed: one}),
			held:   generationHolding(map[string]string{composed: "1"}),
			want:   outcome{Writes: []string{composed}, Prunes: []string{decomposed}},
			joined: &outcome{Nothing: true}},
		{name: "a file in another normalization below a directory is the same name only where the volume answers with it",
			root:   rootTracking(map[string]string{composedName: one}, map[string]string{decomposedName: one}),
			held:   generationHolding(map[string]string{composedName: "1"}),
			want:   outcome{Writes: []string{composedName}, Prunes: []string{decomposedName}},
			joined: &outcome{Nothing: true}},
		{name: "an owner's edit in another normalization below a directory is kept only where the volume answers with it",
			root:   rootTracking(map[string]string{composedName: one}, map[string]string{decomposedName: "mine"}),
			held:   generationHolding(map[string]string{composedName: "2"}),
			want:   outcome{Findings: []string{wouldOverwrite + composedName}, Nothing: true},
			joined: &outcome{Kept: []string{composedName}, Findings: []string{fileEdited + composedName}, Nothing: true}},
	}
}

// interruptedRename returns a root setup for a run cut while it renamed Setup.kt
// to SetUp.kt, both recorded, and its owner's file at edited since.
func interruptedRename(edited string) func(*testing.T, *fakeMemoryVolume) {
	return func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		rootTracking(map[string]string{"Setup.kt": marked("1")}, map[string]string{edited: "mine"})(t, memory)
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"Setup.kt": {marked("1")}, "SetUp.kt": {marked("2")}}))
	}
}

// pendingTemporaryScenario is a root up to date but for a file at the pending
// manifest's temporary name, which the next run removes.
func pendingTemporaryScenario() scenario {
	one := marked("1")
	return scenario{name: "a file at the write journal's temporary name is work",
		root: rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": one, manifest.PendingTemporaryName: `{"sche`}),
		held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}}
}

// assertRecordsWhatStands holds the manifest a plan writes to each path of its
// generation and each tracked file kept as edited, every other path a manifest
// tracked dropped from it.
func assertRecordsWhatStands(t *testing.T, held emitters.TargetOutput, described filesync.Description) {
	t.Helper()
	standing := map[string]bool{}
	for _, artifact := range held.Artifacts {
		standing[artifact.Path] = true
	}
	for _, editedPath := range described.Edited {
		standing[editedPath] = true
	}
	assert.Equal(t, slices.Sorted(maps.Keys(standing)), slices.Sorted(maps.Keys(manifestFiles(t, described.Manifest))))
}

func TestReconcile_ReconcilesEachPathByTheRules(t *testing.T) {
	t.Parallel()
	for _, tc := range append(append(tableScenarios(), collidingScenarios()...), pendingTemporaryScenario()) {
		for _, kind := range volumes {
			t.Run(tc.name+"/"+kind.name, func(t *testing.T) {
				t.Parallel()
				memory := newFakeMemoryVolume(kind.joins)
				tc.root(t, memory)
				described, findings := reconcileOn(t, memory, tc.held)
				want := tc.want
				if kind.joins && tc.joined != nil {
					want = *tc.joined
				}
				got := outcomeOf(described, placed(findings))
				if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("outcome (-want +got):\n%s", diff)
				}
				if !want.Nothing {
					assertRecordsWhatStands(t, tc.held, described)
				}
			})
		}
	}
}

// TestReconcile_DecidesAlikeOnEveryRun plans one root again and again, on each
// kind of volume, and holds every plan and its findings to the first, so no
// decision turns on the order Go ranges over a map in. Colliding tracked paths
// of one file, on a volume joining names, decide which is pruned, and so do those
// of one directory, for what an interrupted write left in it.
func TestReconcile_DecidesAlikeOnEveryRun(t *testing.T) {
	t.Parallel()
	one := marked("1")
	held := generationHolding(map[string]string{"SetUp.kt": "2", "README.md": "1", "docs/x.go": "1", "b.go": "1"})
	root := func(joins bool) *fakeMemoryVolume {
		memory := newFakeMemoryVolume(joins)
		rootTracking(map[string]string{"Setup.kt": one, "setup.kt": one, "Readme.md": one},
			map[string]string{"Setup.kt": one, "Readme.md": one, "Docs/x.go": marked("0"), "B.GO": one})(t, memory)
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{
			"SETUP.kt": {one}, "sETUP.kt": {one}, "lib/a.go": {one}, "Lib/b.go": {one}, "LIB/c.go": {one},
		}))
		memory.put("lib/"+manifest.TemporaryName, "half a wri")
		return memory
	}
	for _, kind := range volumes {
		first, firstFindings := reconcileOn(t, root(kind.joins), held)
		for run := range 128 {
			again, findings := reconcileOn(t, root(kind.joins), held)
			if diff := cmp.Diff(first, again); diff != "" {
				t.Fatalf("%s: run %d planned otherwise (-first +again):\n%s", kind.name, run, diff)
			}
			if diff := cmp.Diff(firstFindings, findings); diff != "" {
				t.Fatalf("%s: run %d found otherwise (-first +again):\n%s", kind.name, run, diff)
			}
		}
	}
}

// spyReadVolume is a memory volume recording each read made of it, in order.
type spyReadVolume struct {
	*fakeMemoryVolume

	reads *[]string
}

func (v spyReadVolume) Lstat(name string) (fs.FileInfo, error) {
	*v.reads = append(*v.reads, "describe "+name)
	return v.fakeMemoryVolume.Lstat(name)
}

func (v spyReadVolume) ReadDir(ctx context.Context, name string, limit int) ([]fs.DirEntry, error) {
	*v.reads = append(*v.reads, "list "+name)
	return v.fakeMemoryVolume.ReadDir(ctx, name, limit)
}

func (v spyReadVolume) Open(name string) (io.ReadCloser, error) {
	*v.reads = append(*v.reads, "open "+name)
	return v.fakeMemoryVolume.Open(name)
}

// TestReconcile_ReadsInOneOrderOnEveryRun holds what a plan reads of a root to
// one order on every run, on each kind of volume, so of two faults the disk
// holds every run reports the same one: many directories, and many tracked
// paths that collide, asked of the volume, each a map's keys.
func TestReconcile_ReadsInOneOrderOnEveryRun(t *testing.T) {
	t.Parallel()
	tracked, onDisk := map[string]string{}, map[string]string{"zZzZ.go": marked("1")}
	for number := range 8 {
		tracked[fmt.Sprintf("d%d/a.go", number)], onDisk[fmt.Sprintf("d%d/a.go", number)] = marked("1"), marked("1")
	}
	for _, colliding := range []string{"zzzz.go", "Zzzz.go", "zZzz.go", "zzZz.go", "zzzZ.go", "ZZZZ.go"} {
		tracked[colliding] = marked("1")
	}
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		rootTracking(tracked, onDisk)(t, memory)
		readsOf := func() []string {
			var reads []string
			open := func(string) (filesync.Volume, error) {
				return spyReadVolume{fakeMemoryVolume: memory, reads: &reads}, nil
			}
			_, _, err := filesync.ReconcileOn(t.Context(), open, testRoot, generationHolding(nil), inputs)
			require.NoError(t, err)
			return reads
		}
		first := readsOf()
		require.Contains(t, first, "describe ZZZZ.go", kind.name)
		for range 32 {
			require.Equal(t, first, readsOf(), kind.name)
		}
	}
}

// TestReconcile_QuotesALongRootByItsTail holds a message naming a root past the
// bound to the root's tail, which tells two roots of one project apart where
// their heads agree: a finding's and an error's alike.
func TestReconcile_QuotesALongRootByItsTail(t *testing.T) {
	t.Parallel()
	long := "/" + strings.Repeat("é", 100) + "/sdk/typescript"
	tail := `"…` + strings.Repeat("é", 48) + `/sdk/typescript"`
	memory := newFakeMemoryVolume(false).put("a.go", "mine")

	plan, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), long, generationHolding(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "the output root "+tail+` holds no manifest, so target "go" generates there for the first time`,
		findings[0].Message)

	memory.put("b.go", "mine")
	err = filesync.ApplyOn(t.Context(), memory.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, filesync.ErrRootChanged)
	assert.ErrorContains(t, err, `apply "go" under `+tail+": ")

	_, findings, err = filesync.ReconcileOn(t.Context(), memory.opener(), long+"/\xff", generationHolding(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.NotEmpty(t, findings)
	assert.Contains(t, findings[0].Message, `/sdk/typescript/\xff"`, "a byte that is no UTF-8 stays itself")
}
