// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/ir"
)

// TestReconcile_RecordsWhatTheRootHoldsOnceApplied holds the manifest a plan
// records to the generation's target, options version and inputs, each path
// written or up to date at its new digest, and a kept path at the digest the
// manifest recorded, or, where only a write journal records it, the least it
// records.
func TestReconcile_RecordsWhatTheRootHoldsOnceApplied(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"kept.go": marked("1"), "current.go": marked("1"), "changed.go": marked("1")},
		map[string]string{"kept.go": "mine", "current.go": marked("1"), "changed.go": marked("1"), "pending.go": "theirs"})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"pending.go": {marked("9"), marked("8")}}))
	described, _ := reconcileOn(t, memory, generationHolding(map[string]string{"current.go": "1", "changed.go": "2", "new.go": "1", "kept.go": "2"}))

	recorded, err := manifest.Decode(described.Manifest)
	require.NoError(t, err)
	assert.Equal(t, string(testTarget), recorded.Target)
	assert.Equal(t, 1, recorded.OptionsVersion)
	assert.Equal(t, inputs, recorded.Inputs)
	assert.Equal(t, map[string]string{
		"kept.go":    digestOf(marked("1")),
		"current.go": digestOf(marked("1")),
		"changed.go": digestOf(marked("2")),
		"new.go":     digestOf(marked("1")),
		"pending.go": min(digestOf(marked("9")), digestOf(marked("8"))),
	}, manifestFiles(t, described.Manifest))
	assert.Equal(t, []string{"kept.go", "pending.go"}, described.Edited)
}

// TestReconcile_KeepsTheManifestsDigestAtAnEditedPath holds an edited path the
// manifest and the write journal track to the digest the manifest records,
// though the journal records a lesser and a greater: it is what a finished run
// wrote there, which the owner may bring back.
func TestReconcile_KeepsTheManifestsDigestAtAnEditedPath(t *testing.T) {
	t.Parallel()
	contents := []string{marked("1"), marked("2"), marked("3")}
	slices.SortFunc(contents, func(a, b string) int { return strings.Compare(digestOf(a), digestOf(b)) })
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"a.go": contents[1]}, map[string]string{"a.go": "mine"})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {contents[0], contents[2]}}))
	for _, held := range []map[string]string{nil, {"a.go": "4"}} {
		described, _ := reconcileOn(t, memory, generationHolding(held))
		assert.Equal(t, map[string]string{"a.go": digestOf(contents[1])}, manifestFiles(t, described.Manifest))
	}
}

// TestReconcile_RecordsEveryDigestKnownToBeTheGenerations holds the write journal
// a plan records to every digest the manifest or the journal records, the one
// read at a file the plan overwrites or prunes, which an earlier write journal
// alone may record or none, and the new one where it writes the path or finds
// it up to date, never at a path kept as its owner's. At a path it writes, an
// earlier write journal's digest no file there holds is forgotten, the
// directories above it synced first.
func TestReconcile_RecordsEveryDigestKnownToBeTheGenerations(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"a.go": marked("1"), "cut.go": marked("1"), "kept.go": marked("1")},
		map[string]string{"a.go": marked("1"), "cut.go": marked("0"), "kept.go": "mine", "marked.go": marked("0"), "Other.go": marked("7")})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{
		"a.go": {marked("0")}, "cut.go": {marked("0")}, "b.go": {marked("5")},
	}))
	described, _ := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "2", "cut.go": "2", "kept.go": "2", "marked.go": "1", "other.go": "1"}))

	pending, err := manifest.DecodeJournal(described.Pending)
	require.NoError(t, err)
	want := map[string][]string{
		"a.go":      sortedDigests(marked("1"), marked("2")),
		"cut.go":    sortedDigests(marked("0"), marked("1"), marked("2")),
		"b.go":      sortedDigests(marked("5")),
		"kept.go":   sortedDigests(marked("1")),
		"marked.go": sortedDigests(marked("0"), marked("1")),
		"Other.go":  sortedDigests(marked("7")),
		"other.go":  sortedDigests(marked("1")),
	}
	assert.Equal(t, want, pending.FileDigests)
	assert.Equal(t, string(testTarget), pending.Target)
	assert.Equal(t, []string{"."}, described.SyncBeforePending)
}

func sortedDigests(contents ...string) []string {
	digests := make([]string, 0, len(contents))
	for _, content := range contents {
		digests = append(digests, digestOf(content))
	}
	slices.Sort(digests)
	return digests
}

// TestReconcile_HoldsEachWritesBytes holds a write to the artifact's own bytes,
// shared rather than copied, and their digest.
func TestReconcile_HoldsEachWritesBytes(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"a.go": "1"})
	described, _ := reconcileOn(t, newFakeMemoryVolume(false), held)
	require.Len(t, described.Writes, 1)
	written := described.Writes[0]
	assert.Same(t, &held.Artifacts[0].Content[0], &written.Content[0])
	assert.Equal(t, digestOf(marked("1")), written.Digest)
}

// TestReconcile_RecordsWhatStoodAtEachPathItRead holds a plan to recording what
// it read at each path a decision turned on, the reserved names and the
// temporary name in each directory it records a path in among them, as nothing,
// a file and its digest, a directory or a file above.
func TestReconcile_RecordsWhatStoodAtEachPathItRead(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"gone.go": marked("1"), "x/y.go": marked("1")}, map[string]string{"a.go": marked("0"), "x": "mine"})(t, memory)
	memory.directory("d")
	described, _ := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1", "b.go": "1", "d": "1"}))
	raw := manifestOf(t, map[string]string{"gone.go": marked("1"), "x/y.go": marked("1")})
	assert.Equal(t, map[string]filesync.Observation{
		manifest.FileName:             {Kind: "file", Digest: digestOf(raw)},
		manifest.PendingName:          {Kind: "none"},
		manifest.PendingTemporaryName: {Kind: "none"},
		"a.go":                        {Kind: "file", Digest: digestOf(marked("0"))},
		"b.go":                        {Kind: "none"},
		"d":                           {Kind: "directory"},
		"gone.go":                     {Kind: "none"},
		"x/y.go":                      {Kind: "file above"},
		manifest.TemporaryName:        {Kind: "none"},
		"x/" + manifest.TemporaryName: {Kind: "file above"},
	}, described.Observed)
}

// TestReconcile_OrdersItsFindingsByPathThenCode holds a plan's findings to byte
// order of the path each names, the root first, then of code: a generated path
// kept as its owner's edit is refused too where an owner's file stands in a
// colliding directory.
func TestReconcile_OrdersItsFindingsByPathThenCode(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false).put("z.go", "mine").put("b.go", "mine").put("a.go", "mine").put("m.go", "edited")
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"m.go": {marked("1")}, "b.go": {marked("1")}}))
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"z.go": "1", "a.go": "1", "b.go": "1"}))
	assert.Equal(t, []string{
		filesync.CodeManifestAbsent,
		wouldOverwrite + "a.go",
		fileEdited + "b.go",
		fileEdited + "m.go",
		wouldOverwrite + "z.go",
	}, placed(findings))

	memory = newFakeMemoryVolume(false).put("Models/x", "mine").put("models/a.go", "edited")
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"models/a.go": {marked("1")}}))
	_, findings = reconcileOn(t, memory, generationHolding(map[string]string{"models/a.go": "1"}))
	assert.Equal(t, []string{
		filesync.CodeManifestAbsent,
		wouldOverwrite + "models/a.go",
		fileEdited + "models/a.go",
	}, placed(findings))
}

// TestSameManifest_ReadsEveryField holds the comparison deciding that a plan
// leaves the manifest as it was to every field Manifest declares: a field it
// left unread would let a run whose manifest differs there alone do nothing.
func TestSameManifest_ReadsEveryField(t *testing.T) {
	t.Parallel()
	filled := manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Target: "go", OptionsVersion: 1,
		Inputs: manifest.Inputs{DocumentDigest: "d", PlanDigest: "p", MorphicBuild: "e", ConfigDigest: "c"},
		Files:  []manifest.File{{Path: "a.go", Digest: "sha256:00"}}}
	value := reflect.ValueOf(filled)
	for index := range value.NumField() {
		name := value.Type().Field(index).Name
		require.False(t, value.Field(index).IsZero(), "fill %s, a field this test does not set", name)
		changed := filled
		reflect.ValueOf(&changed).Elem().Field(index).SetZero()
		assert.False(t, filesync.SameManifest(filled, changed), "two manifests differing in %s compare the same", name)
	}
	assert.True(t, filesync.SameManifest(filled, filled))
}

// TestReconcile_SaysAnEditedFileIsKept holds engine/file-edited to naming the
// file and the root and saying what becomes of it.
func TestReconcile_SaysAnEditedFileIsKept(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false)
	rootTracking(map[string]string{"lib/a.go": marked("1")}, map[string]string{"lib/a.go": "mine"})(t, memory)
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"lib/a.go": "2"}))
	require.Len(t, findings, 1)
	assert.Equal(t, `"lib/a.go" under the output root "/sdk" was edited by its owner, so it is kept as it is, neither written nor pruned`, findings[0].Message)
}

// TestReconcile_NamesWhatStandsInAWritesWay holds each engine/artifact-would-
// overwrite to naming the entry its owner holds where it stands at a colliding
// path of the generated path, or of a directory the generated path passes
// through, since a volume telling names apart shows nothing at the generated
// path itself, and to saying where the two names print alike; and to the
// generated path alone where that is where it stands.
func TestReconcile_NamesWhatStandsInAWritesWay(t *testing.T) {
	t.Parallel()
	const decomposed = "cafe\u0301"
	for _, tc := range []struct {
		name, held, onDisk, inTheWay string
		// edited marks the generated path as a tracked file its owner edited.
		edited bool
	}{
		{"a file at a colliding path", "README.md", "readme.md", "readme.md", false},
		{"a directory at a colliding path of one passed through", "models/user.go", "Models/x.txt", "Models", false},
		{"a directory in another normalization", "caf\u00e9/x.go", decomposed + "/notes.txt", decomposed, false},
		{"a file in another normalization, two deep", "m/caf\u00e9/x.go", "m/" + decomposed, "m/" + decomposed, false},
		{"a file at the generated path in another normalization", "caf\u00e9", decomposed, decomposed, false},
		{"a file where a directory goes", "docs/index", "docs", "docs", false},
		{"a file in another case and normalization", "caf\u00e9", "Cafe\u0301", "Cafe\u0301", false},
		{"a directory at a colliding path, beside an edited file", "user.go", "User.go/x.txt", "User.go", true},
		{"a file at the generated path", "a.go", "a.go", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			memory.put(tc.onDisk, "mine")
			if tc.edited {
				memory.put(tc.held, "edited").put(manifest.PendingName, pendingOf(t, map[string][]string{tc.held: {marked("1")}}))
			}
			_, findings := reconcileOn(t, memory, generationHolding(map[string]string{tc.held: "1"}))
			findings = slices.DeleteFunc(findings, func(finding ir.Diagnostic) bool { return finding.Severity != ir.SeverityError })
			require.Len(t, findings, 1)
			want := "writing " + strconv.Quote(tc.held) + ` under the output root "/sdk" would overwrite or pass through `
			if tc.inTheWay == "" {
				want += "what its owner holds there"
			} else {
				want += strconv.Quote(tc.inTheWay)
				if strings.HasSuffix(tc.inTheWay, decomposed) {
					want += ", the same name in another Unicode normalization"
				}
				want += ", which its owner holds there"
			}
			want += ", so nothing is written to the root; move or remove it to let the target write there"
			assert.Equal(t, filesync.CodeArtifactWouldOverwrite, findings[0].Code)
			assert.Equal(t, want, findings[0].Message)
		})
	}
}

// TestReconcile_NamesTheFirstThingInAWritesWay holds a write two directories
// block, one at its path and one at a colliding path, to one finding, naming
// what is at the path itself.
func TestReconcile_NamesTheFirstThingInAWritesWay(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(false).put("user.go/x.txt", "mine").put("User.go/x.txt", "mine")
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"user.go": "1"}))
	require.Equal(t, []string{filesync.CodeManifestAbsent, wouldOverwrite + "user.go"}, placed(findings))
	assert.Contains(t, findings[1].Message, "would overwrite or pass through what its owner holds there")
}

// TestReconcile_TellsApartTheLongPathsItReports holds two edited files whose
// paths share a head past 64 characters to two engine/file-edited findings
// each naming its own file: a finding has no place but its message, and a
// quote keeping a long path's head makes the two one.
func TestReconcile_TellsApartTheLongPathsItReports(t *testing.T) {
	t.Parallel()
	head := "src/main/kotlin/com/example/acme/sdk/models/generated/AccountSettings"
	tracked := map[string]string{head + "Request.kt": marked("1"), head + "Response.kt": marked("1")}
	memory := newFakeMemoryVolume(false)
	rootTracking(tracked, map[string]string{head + "Request.kt": "edited", head + "Response.kt": "edited"})(t, memory)
	_, findings := reconcileOn(t, memory, generationHolding(nil))
	require.Len(t, findings, 2)
	for index, file := range []string{"Request.kt", "Response.kt"} {
		assert.Equal(t, filesync.CodeFileEdited, findings[index].Code)
		assert.Contains(t, findings[index].Message, file+`" under the output root`)
	}
	assert.NotEqual(t, findings[0].Message, findings[1].Message)
}
