// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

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
	"github.com/dexpace/morphic/engine/artifacts"
)

// outcome is what a plan decides, read off its description and findings.
type outcome struct {
	Writes, Prunes, Dropped, Kept, Findings []string
	Nothing                                 bool
}

// outcomeOf returns what a plan decided.
func outcomeOf(described artifacts.Description, findings []string) outcome {
	return outcome{
		Writes: writtenPaths(described), Prunes: described.Prunes, Dropped: described.Dropped,
		Kept: described.Edited, Findings: findings, Nothing: described.NoOp,
	}
}

// scenario is a root, a generation, and what planning decides there on each
// kind of volume: want, or joined on a volume joining names that fold alike
// where that differs.
type scenario struct {
	root   func(t *testing.T, memory *fakeMemoryVolume)
	held   emitters.Generation
	joined *outcome
	name   string
	want   outcome
}

const (
	firstGeneration = artifacts.CodeFirstGeneration
	fileEdited      = artifacts.CodeFileEdited + " "
	wouldOverwrite  = artifacts.CodeArtifactWouldOverwrite + " "
)

// editedUnderItsMarker is a generated file its owner added a line to, its
// generated-by line kept.
const editedUnderItsMarker = "// " + emitters.GeneratedMarker + "\n1\n// mine\n"

// rootListing returns a root setup writing the manifest listing files, and each
// file of onDisk.
func rootListing(files, onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		memory.put(manifest.FileName, manifestOf(t, files))
		for listedPath, content := range onDisk {
			memory.put(listedPath, content)
		}
	}
}

// rootHolding returns a root setup writing each file of onDisk and nothing else.
func rootHolding(onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(_ *testing.T, memory *fakeMemoryVolume) {
		for listedPath, content := range onDisk {
			memory.put(listedPath, content)
		}
	}
}

// movedInputs returns a root setup writing each file of onDisk and a manifest
// listing them as they are, recorded from inputs other than the plan's.
func movedInputs(onDisk map[string]string) func(*testing.T, *fakeMemoryVolume) {
	return func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		listed := manifest.Manifest{Schema: manifest.Schema, Target: string(testTarget), Options: 1,
			Inputs: manifest.Inputs{Doc: "an older document", Plan: inputs.Plan, Emitter: inputs.Emitter, Config: inputs.Config}}
		for _, listedPath := range slices.Sorted(maps.Keys(onDisk)) {
			listed.Files = append(listed.Files, manifest.File{Path: listedPath, Digest: manifest.Digest([]byte(onDisk[listedPath]))})
			memory.put(listedPath, onDisk[listedPath])
		}
		raw, err := manifest.Encode(listed)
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
		{name: "a regeneration that changes nothing does nothing",
			root: rootListing(map[string]string{"a.go": one, "b/c.go": one}, map[string]string{"a.go": one, "b/c.go": one}),
			held: generationHolding(map[string]string{"a.go": "1", "b/c.go": "1"}), want: outcome{Nothing: true}},
		{name: "a file whose digest is known is written",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one}),
			held: generationHolding(map[string]string{"a.go": "2"}), want: outcome{Writes: []string{"a.go"}}},
		{name: "a dropped file is pruned by its digest, marked or not",
			root: rootListing(map[string]string{"a.go": one, "b.json": "{}"}, map[string]string{"a.go": one, "b.json": "{}"}),
			held: generationHolding(nil), want: outcome{Prunes: []string{"a.go", "b.json"}}},
		{name: "a held file its owner edited is kept",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": "mine"}),
			held: generationHolding(map[string]string{"a.go": "2"}),
			want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a held file its owner edited under its marker is kept",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": editedUnderItsMarker}),
			held: generationHolding(map[string]string{"a.go": "2"}),
			want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a dropped file its owner edited is kept",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": "mine"}),
			held: generationHolding(nil), want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a dropped file its owner edited under its marker is kept",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": editedUnderItsMarker}),
			held: generationHolding(nil), want: outcome{Kept: []string{"a.go"}, Findings: []string{fileEdited + "a.go"}, Nothing: true}},
		{name: "a generated file its owner deleted is written again", root: rootListing(map[string]string{"a.go": one}, nil),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{Writes: []string{"a.go"}}},
		{name: "a pending manifest beside an unchanged root is work",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}))
			},
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}},
		{name: "a checkout's line endings are no edit",
			root: rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": "\ufeff// " + emitters.GeneratedMarker + "\r\n1\r\n"}),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{Nothing: true}},
		{name: "a pending manifest's digests are the generation's",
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
		{name: "a kept edited listed file whose fold leads a held path refuses it",
			root: rootListing(map[string]string{"Models": one}, map[string]string{"Models": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{fileEdited + "Models", wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a held path a kept edited listed file's fold passes through refuses it",
			root: rootListing(map[string]string{"Models/user.go": one}, map[string]string{"Models/user.go": "mine"}),
			held: generationHolding(map[string]string{"models": "1"}),
			want: outcome{Findings: []string{fileEdited + "Models/user.go", wouldOverwrite + "models"}, Nothing: true}},
		{name: "a marked file no manifest lists is written", root: rootHolding(map[string]string{"a.go": marked("0")}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Writes: []string{"a.go"}, Findings: []string{firstGeneration}}},
		{name: "a marked file no manifest lists is written where its marker ends at the last byte read",
			root: rootHolding(map[string]string{"a.go": markedAtTheHeadsEnd(0) + "\n0"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Writes: []string{"a.go"}, Findings: []string{firstGeneration}}},
		{name: "a file no manifest lists is refused where its marker ends a byte past what is read",
			root: rootHolding(map[string]string{"a.go": markedAtTheHeadsEnd(1) + "\n0"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.go"}, Nothing: true}},
		{name: "a marked file no manifest lists is refused where the artifact holds no marker",
			root: rootHolding(map[string]string{"a.json": marked("0")}), held: generationHolding(map[string]string{"a.json": "{}"}, "a.json"),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.json"}, Nothing: true}},
		{name: "a file that can hold no comment is written and pruned by its digest",
			root: rootListing(map[string]string{"a.json": "{}", "b.json": "[]"}, map[string]string{"a.json": "{}", "b.json": "[]"}),
			held: generationHolding(map[string]string{"a.json": "{\"a\": 1}"}, "a.json"),
			want: outcome{Writes: []string{"a.json"}, Prunes: []string{"b.json"}}},
		{name: "an unmarked file no manifest lists is refused", root: rootHolding(map[string]string{"a.go": "mine"}),
			held: generationHolding(map[string]string{"a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a.go"}, Nothing: true}},
		{name: "a link under a directory at a held path refuses the write",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.link("d/l") }, held: generationHolding(map[string]string{"d": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "d"}, Nothing: true}},
		{name: "a link beside a pruned file refuses a write where their directory stands",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"m/a.go": one}, map[string]string{"m/a.go": one})(t, memory)
				memory.link("m/l")
			},
			held: generationHolding(map[string]string{"m": "1"}), want: outcome{Findings: []string{wouldOverwrite + "m"}, Nothing: true}},
		{name: "a marked file under a listed spelling is the owner's",
			root: rootListing(map[string]string{"\u00e9": one}, map[string]string{"\u00e9": marked("2"), "e\u0301": marked("3")}),
			held: generationHolding(map[string]string{"\u00e9": "4"}),
			want: outcome{Findings: []string{wouldOverwrite + "\u00e9"}, Nothing: true}},
		{name: "a file renamed in letter case is pruned and written",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a file renamed in letter case alone is pruned and written",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one}),
			held: generationHolding(map[string]string{"SetUp.kt": "1"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a file renamed in letter case that already holds the new bytes is pruned and written",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": marked("2")}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}}},
		{name: "a rename over an owner's edit of the old spelling is refused",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a rename over an owner's edit of the old spelling under its marker is refused",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": editedUnderItsMarker}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a rename over a link at the old spelling is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"Setup.kt": one}, nil)(t, memory)
				memory.link("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "paths whose segments join alike are not spellings of one",
			root: rootListing(map[string]string{"ab/c": one}, map[string]string{"ab/c": "mine"}),
			held: generationHolding(map[string]string{"a/bc": "1"}),
			want: outcome{Writes: []string{"a/bc"}, Kept: []string{"ab/c"}, Findings: []string{fileEdited + "ab/c"}}},
		{name: "a file becomes a directory",
			root: rootListing(map[string]string{"docs": one}, map[string]string{"docs": one}),
			held: generationHolding(map[string]string{"docs/index": "2"}),
			want: outcome{Writes: []string{"docs/index"}, Prunes: []string{"docs"}}},
		{name: "a directory becomes a file",
			root: rootListing(map[string]string{"docs/index": one}, map[string]string{"docs/index": one}),
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Writes: []string{"docs"}, Prunes: []string{"docs/index"}}},
		{name: "an owner's file under a directory a write replaces is refused",
			root: rootListing(map[string]string{"docs/index": one}, map[string]string{"docs/index": one, "docs/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "docs"}, Nothing: true}},
		{name: "an owner's file where a write needs a directory is refused", root: rootHolding(map[string]string{"a": "mine"}),
			held: generationHolding(map[string]string{"a/b": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "a/b"}, Nothing: true}},
		{name: "an owner's empty subdirectory under a directory a write replaces is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"docs/index": one}, map[string]string{"docs/index": one})(t, memory)
				memory.directory("docs/sub")
			},
			held: generationHolding(map[string]string{"docs": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "docs"}, Nothing: true}},
		{name: "an empty directory at a write's path is no obstacle",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.directory("docs") },
			held: generationHolding(map[string]string{"docs": "1"}),
			want: outcome{Writes: []string{"docs"}, Findings: []string{firstGeneration}}},
		{name: "a dropped path the disk no longer holds is dropped",
			root: rootListing(map[string]string{"a.go": one, "gone/b.go": one}, map[string]string{"a.go": one}),
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{Dropped: []string{"gone/b.go"}}},
		{name: "a dropped path under a file is dropped",
			root: rootListing(map[string]string{"docs/index": one}, map[string]string{"docs": "mine"}),
			held: generationHolding(nil), want: outcome{Dropped: []string{"docs/index"}}},
		{name: "a tree of directories becomes a file",
			root: rootListing(map[string]string{"docs/a/b.go": one}, map[string]string{"docs/a/b.go": one}),
			held: generationHolding(map[string]string{"docs": "1"}),
			want: outcome{Writes: []string{"docs"}, Prunes: []string{"docs/a/b.go"}}},
		{name: "a file where the directories of a dropped path stand empty",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a/b/x.go": one}, nil)(t, memory)
				memory.directory("a/b")
			},
			held: generationHolding(map[string]string{"a": "1"}), want: outcome{Writes: []string{"a"}, Dropped: []string{"a/b/x.go"}}},
		{name: "a file where the directories of a dropped path stand empty, the lowest gone",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a/b/c/x.go": one}, nil)(t, memory)
				memory.directory("a/b")
			},
			held: generationHolding(map[string]string{"a": "1"}), want: outcome{Writes: []string{"a"}, Dropped: []string{"a/b/c/x.go"}}},
		{name: "an empty directory at a dropped listed path is dropped",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a.go": one}, nil)(t, memory)
				memory.directory("a.go")
			},
			held: generationHolding(nil), want: outcome{Dropped: []string{"a.go"}}},
	}
}

func spellingScenarios() []scenario {
	one := marked("1")
	composed, decomposed := "caf\u00e9/a.go", "cafe\u0301/a.go"
	composedName, decomposedName := "m/caf\u00e9.go", "m/cafe\u0301.go"
	return []scenario{
		{name: "an owner's directory under another spelling of a directory is refused",
			root: rootHolding(map[string]string{"Models/x.txt": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "an owner's file under another spelling of a directory is refused",
			root: rootHolding(map[string]string{"Models": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "an owner's directory under another spelling of an unchanged file's directory is refused",
			root: rootListing(map[string]string{"models/a.go": one}, map[string]string{"models/a.go": one, "Models/x.txt": "mine"}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "models/a.go"}, Nothing: true}},
		{name: "a directory under another spelling the prunes empty is no obstacle",
			root: rootListing(map[string]string{"Models/a.go": one}, map[string]string{"Models/a.go": one}),
			held: generationHolding(map[string]string{"models/a.go": "1"}),
			want: outcome{Writes: []string{"models/a.go"}, Prunes: []string{"Models/a.go"}}},
		{name: "a file of the generation's under another spelling nothing lists is written again",
			root: rootHolding(map[string]string{"Readme.md": one}), held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Writes: []string{"README.md"}, Prunes: []string{"Readme.md"}, Findings: []string{firstGeneration}}},
		{name: "an owner's file under another spelling nothing lists is refused",
			root: rootHolding(map[string]string{"readme.md": "mine"}), held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "README.md"}, Nothing: true}},
		{name: "an empty directory under another spelling is removed",
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.directory("B.GO") }, held: generationHolding(map[string]string{"b.go": "1"}),
			want: outcome{Writes: []string{"b.go"}, Dropped: []string{"B.GO"}, Findings: []string{firstGeneration}}},
		{name: "a directory holding anything at a dropped listed spelling is refused",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "a directory holding anything at a dropped listed spelling is refused beside a fresh held file",
			root: rootListing(map[string]string{"Setup.kt": one}, map[string]string{"SetUp.kt": one, "Setup.kt/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"SetUp.kt": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "SetUp.kt"}, Nothing: true}},
		{name: "an empty directory at a dropped listed spelling is removed beside a fresh held file",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"Setup.kt": one}, map[string]string{"SetUp.kt": one})(t, memory)
				memory.directory("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "1"}), want: outcome{Dropped: []string{"Setup.kt"}}},
		{name: "an owner's edit beside an empty directory at a colliding path is kept",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"models/user.go": one}, map[string]string{"models/user.go": "mine"})(t, memory)
				memory.directory("models/User.go")
			},
			held: generationHolding(map[string]string{"models/user.go": "1"}),
			want: outcome{Kept: []string{"models/user.go"}, Dropped: []string{"models/User.go"}, Findings: []string{fileEdited + "models/user.go"}}},
		{name: "an owner's edit beside a directory holding anything at a colliding path is refused",
			root: rootListing(map[string]string{"user.go": one}, map[string]string{"user.go": "mine", "User.go/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"user.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "user.go", fileEdited + "user.go"}, Nothing: true}},
		{name: "an owner's edit beside a generated file at a colliding path is refused",
			root: rootListing(map[string]string{"user.go": one, "User.go": one}, map[string]string{"user.go": "mine", "User.go": one}),
			held: generationHolding(map[string]string{"user.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "user.go"}, Nothing: true}},
		{name: "a file both listed spellings name is pruned once",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"SetUp.kt": {marked("2")}}))
			},
			held: generationHolding(nil), want: outcome{Prunes: []string{"Setup.kt"}, Dropped: []string{"SetUp.kt"}},
			joined: &outcome{Prunes: []string{"SetUp.kt"}, Dropped: []string{"Setup.kt"}}},
		{name: "a file under one of two listed spellings is pruned and the held one written",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"Setup.kt": one}, map[string]string{"Setup.kt": one})(t, memory)
				memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"SETUP.kt": {marked("2")}}))
			},
			held:   generationHolding(map[string]string{"SetUp.kt": "3"}),
			want:   outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"Setup.kt"}, Dropped: []string{"SETUP.kt"}},
			joined: &outcome{Writes: []string{"SetUp.kt"}, Prunes: []string{"SETUP.kt"}, Dropped: []string{"Setup.kt"}}},
		{name: "an owner's directory under another spelling of a held path is refused",
			root: rootHolding(map[string]string{"B.GO/x": "mine"}), held: generationHolding(map[string]string{"b.go": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "b.go"}, Nothing: true}},
		{name: "an owner's directory under another spelling of a held path is refused beside a listed file",
			root: rootListing(map[string]string{"foo": one}, map[string]string{"foo": one, "FOO/mine.txt": "mine"}),
			held: generationHolding(map[string]string{"Foo": "2"}),
			want: outcome{Findings: []string{wouldOverwrite + "Foo"}, Nothing: true}},
		{name: "an owner's directory under another spelling of a held path is refused beside a marked file",
			root: rootHolding(map[string]string{"Readme.md": one, "README.MD/notes.txt": "mine"}),
			held: generationHolding(map[string]string{"README.md": "1"}),
			want: outcome{Findings: []string{firstGeneration, wouldOverwrite + "README.md"}, Nothing: true}},
		{name: "a link above a listed spelling of a held path is refused",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a/x.go": one}, nil)(t, memory)
				memory.link("a")
			},
			held: generationHolding(map[string]string{"A/x.go": "1"}),
			want: outcome{Findings: []string{wouldOverwrite + "A/x.go"}, Nothing: true}},
		{name: "an empty directory at a dropped listed spelling is no obstacle",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"Setup.kt": one}, nil)(t, memory)
				memory.directory("Setup.kt")
			},
			held: generationHolding(map[string]string{"SetUp.kt": "2"}),
			want: outcome{Writes: []string{"SetUp.kt"}, Dropped: []string{"Setup.kt"}}},
		{name: "another normalization is the same name only where the volume answers with it",
			root:   rootListing(map[string]string{composed: one}, map[string]string{decomposed: one}),
			held:   generationHolding(map[string]string{composed: "1"}),
			want:   outcome{Writes: []string{composed}, Prunes: []string{decomposed}},
			joined: &outcome{Nothing: true}},
		{name: "a file in another normalization below a directory is the same name only where the volume answers with it",
			root:   rootListing(map[string]string{composedName: one}, map[string]string{decomposedName: one}),
			held:   generationHolding(map[string]string{composedName: "1"}),
			want:   outcome{Writes: []string{composedName}, Prunes: []string{decomposedName}},
			joined: &outcome{Nothing: true}},
		{name: "an owner's edit in another normalization below a directory is kept only where the volume answers with it",
			root:   rootListing(map[string]string{composedName: one}, map[string]string{decomposedName: "mine"}),
			held:   generationHolding(map[string]string{composedName: "2"}),
			want:   outcome{Findings: []string{wouldOverwrite + composedName}, Nothing: true},
			joined: &outcome{Kept: []string{composedName}, Findings: []string{fileEdited + composedName}, Nothing: true}},
	}
}

func temporaryScenarios() []scenario {
	one := marked("1")
	recorded := func(t *testing.T, memory *fakeMemoryVolume) {
		t.Helper()
		rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one, ".a.go0": "half a wri"})(t, memory)
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one, marked("2")}}, ".a.go0"))
	}
	return []scenario{
		{name: "a file at a recorded temporary name the generation drops is pruned", root: recorded,
			held: generationHolding(map[string]string{"a.go": "2"}),
			want: outcome{Writes: []string{"a.go"}, Prunes: []string{".a.go0"}}},
		{name: "a file at a recorded temporary name the generation holds is written", root: recorded,
			held: generationHolding(map[string]string{"a.go": "2", ".a.go0": "3"}),
			want: outcome{Writes: []string{".a.go0", "a.go"}}},
		{name: "a file at a recorded temporary name the generation holds in another letter case is pruned", root: recorded,
			held: generationHolding(map[string]string{"a.go": "2", ".A.go0": "3"}),
			want: outcome{Writes: []string{".A.go0", "a.go"}, Prunes: []string{".a.go0"}}},
		{name: "a file at the pending manifest's temporary name is work",
			root: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				rootListing(map[string]string{"a.go": one}, map[string]string{"a.go": one, manifest.PendingTemporaryName: "{\"sche"})(t, memory)
			},
			held: generationHolding(map[string]string{"a.go": "1"}), want: outcome{}},
	}
}

func TestPlan_JudgesEachPathByTheRules(t *testing.T) {
	t.Parallel()
	for _, tc := range append(append(tableScenarios(), spellingScenarios()...), temporaryScenarios()...) {
		for _, kind := range volumes {
			t.Run(tc.name+"/"+kind.name, func(t *testing.T) {
				t.Parallel()
				memory := newFakeMemoryVolume(kind.joins)
				tc.root(t, memory)
				described, findings := planOn(t, memory, tc.held)
				want := tc.want
				if kind.joins && tc.joined != nil {
					want = *tc.joined
				}
				got := outcomeOf(described, placed(findings))
				if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("outcome (-want +got):\n%s", diff)
				}
			})
		}
	}
}

// TestPlan_DecidesAlikeOnEveryRun plans one root again and again, on each
// kind of volume, and holds every plan and its findings to the first, so no
// decision turns on the order Go ranges over a map in. Four listed spellings
// of one file, on a volume joining names, decide which spelling is pruned.
func TestPlan_DecidesAlikeOnEveryRun(t *testing.T) {
	t.Parallel()
	one := marked("1")
	held := generationHolding(map[string]string{"SetUp.kt": "2", "README.md": "1", "docs/x.go": "1", "b.go": "1"})
	root := func(joins bool) *fakeMemoryVolume {
		memory := newFakeMemoryVolume(joins)
		rootListing(map[string]string{"Setup.kt": one, "setup.kt": one, "Readme.md": one},
			map[string]string{"Setup.kt": one, "Readme.md": one, "Docs/x.go": marked("0"), "B.GO": one})(t, memory)
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"SETUP.kt": {one}, "sETUP.kt": {one}}))
		return memory
	}
	for _, kind := range volumes {
		first, firstFindings := planOn(t, root(kind.joins), held)
		for run := range 128 {
			again, findings := planOn(t, root(kind.joins), held)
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

// TestPlan_ReadsInOneOrderOnEveryRun holds what a plan reads of a root to one
// order on every run, on each kind of volume, so of two faults the disk holds
// every run reports the same one: many directories, and many listed spellings
// of one name asked of the volume, each a map's keys.
func TestPlan_ReadsInOneOrderOnEveryRun(t *testing.T) {
	t.Parallel()
	listed, onDisk := map[string]string{}, map[string]string{"zZzZ.go": marked("1")}
	for number := range 8 {
		listed[fmt.Sprintf("d%d/a.go", number)], onDisk[fmt.Sprintf("d%d/a.go", number)] = marked("1"), marked("1")
	}
	for _, spelled := range []string{"zzzz.go", "Zzzz.go", "zZzz.go", "zzZz.go", "zzzZ.go", "ZZZZ.go"} {
		listed[spelled] = marked("1")
	}
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		rootListing(listed, onDisk)(t, memory)
		readsOf := func() []string {
			var reads []string
			open := func(string) (artifacts.Volume, error) {
				return spyReadVolume{fakeMemoryVolume: memory, reads: &reads}, nil
			}
			_, _, err := artifacts.PlanOn(context.Background(), open, testRoot, generationHolding(nil), inputs)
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

// TestPlan_PicksEachTemporaryNameFreeOfTheOthers holds a write's temporary
// name to folding unlike every name its directory lists and every one the
// plan has picked there: a write of a and of a1, beside .a0 to .a9, write
// through .a10 and .a11, never one name twice.
func TestPlan_PicksEachTemporaryNameFreeOfTheOthers(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		for number := range 10 {
			memory.put(fmt.Sprintf(".a%d", number), "mine")
		}
		described, _ := planOn(t, memory, generationHolding(map[string]string{"a": "1", "a1": "1"}))
		temporaries := map[string]string{}
		for _, write := range described.Writes {
			temporaries[write.Path] = write.Temporary
		}
		assert.Equal(t, map[string]string{"a": ".a10", "a1": ".a11"}, temporaries, kind.name)
	}
}

// TestPlan_QuotesALongRootByItsTail holds a message naming a root past the
// bound to the root's tail, which tells two roots of one project apart where
// their heads agree: a finding's and an error's alike.
func TestPlan_QuotesALongRootByItsTail(t *testing.T) {
	t.Parallel()
	long := "/" + strings.Repeat("é", 100) + "/sdk/typescript"
	tail := `"…` + strings.Repeat("é", 48) + `/sdk/typescript"`
	memory := newFakeMemoryVolume(false).put("a.go", "mine")

	plan, findings, err := artifacts.PlanOn(context.Background(), memory.opener(), long, generationHolding(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "the output root "+tail+" holds no manifest, so target \"go\" generates there for the first time",
		findings[0].Message)

	memory.put("b.go", "mine")
	err = artifacts.ApplyOn(context.Background(), memory.opener(), refuseToCreate, plan)
	require.ErrorIs(t, err, artifacts.ErrRootChanged)
	assert.ErrorContains(t, err, `apply "go" under `+tail+": ")

	_, findings, err = artifacts.PlanOn(context.Background(), memory.opener(), long+"/\xff", generationHolding(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.NotEmpty(t, findings)
	assert.Contains(t, findings[0].Message, `/sdk/typescript/\xff"`, "a byte that is no UTF-8 stays itself")
}
