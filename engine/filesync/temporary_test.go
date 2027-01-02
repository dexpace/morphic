// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// The parts a plan gives a directory: it writes a file there, finds the one
// there up to date, prunes the one there, or neither generates nor tracks a
// path there.
const (
	partWritten   = "a file written there"
	partRecorded  = "a file recorded there and not written"
	partPruned    = "the file there pruned"
	partUntouched = "no path there"
)

// What a plan does with what is at a directory's temporary name.
const (
	dueNothing = "nothing is there"
	duePruned  = "pruned, a leftover"
	dueLeft    = "left as it is"
	dueRefused = "refused, the owner's"
)

// atTemporaryName is one row of the table a plan reconciles a temporary name
// by: what is there, whether the write journal records a path beside it, and
// what is due by the part the plan gives the directory.
type atTemporaryName struct {
	put func(memory *fakeMemoryVolume, directory string)
	// stored is the name of what put makes, and joined holds the row to a
	// volume that joins names, as only one resolves the temporary name to it.
	name, stored string
	due          map[string]string
	pending      bool
	joined       bool
}

func temporaryNameTable() []atTemporaryName {
	const otherCase = ".Morphic.Tmp"
	file := func(stored string) func(*fakeMemoryVolume, string) {
		return func(memory *fakeMemoryVolume, directory string) { memory.put(join(directory, stored), "half a wri") }
	}
	emptyDirectory := func(memory *fakeMemoryVolume, directory string) {
		memory.directory(join(directory, manifest.TemporaryName))
	}
	symlink := func(memory *fakeMemoryVolume, directory string) {
		memory.symlink(join(directory, manifest.TemporaryName))
	}
	nothing := map[string]string{partWritten: dueNothing, partRecorded: dueNothing, partPruned: dueNothing, partUntouched: dueNothing}
	refused := map[string]string{partWritten: dueRefused, partRecorded: dueRefused, partPruned: dueRefused, partUntouched: dueLeft}
	whereWritten := map[string]string{partWritten: dueRefused, partRecorded: dueLeft, partPruned: dueLeft, partUntouched: dueLeft}
	leftover := map[string]string{partWritten: duePruned, partRecorded: duePruned, partPruned: duePruned}
	return []atTemporaryName{
		{name: "nothing", put: func(*fakeMemoryVolume, string) {}, due: nothing},
		{name: "nothing, beside a pending path", put: func(*fakeMemoryVolume, string) {}, pending: true, due: nothing},
		{name: "a file", put: file(manifest.TemporaryName), stored: manifest.TemporaryName, due: refused},
		{name: "a file, beside a pending path", put: file(manifest.TemporaryName), stored: manifest.TemporaryName, pending: true, due: leftover},
		{name: "a file in another case", put: file(otherCase), stored: otherCase, joined: true, due: refused},
		{name: "a file in another case, beside a pending path", put: file(otherCase), stored: otherCase, pending: true, joined: true, due: refused},
		{name: "a directory", put: emptyDirectory, stored: manifest.TemporaryName, due: whereWritten},
		{name: "a directory, beside a pending path", put: emptyDirectory, stored: manifest.TemporaryName, pending: true, due: whereWritten},
		{name: "a symlink", put: symlink, stored: manifest.TemporaryName, due: whereWritten},
		{name: "a symlink, beside a pending path", put: symlink, stored: manifest.TemporaryName, pending: true, due: whereWritten},
	}
}

// rootWithPart returns a root and a generation giving directory the part, a
// file written elsewhere so the plan is never one that changes nothing.
func rootWithPart(t *testing.T, joins bool, directory, part string, pending bool) (*fakeMemoryVolume, map[string]string) {
	t.Helper()
	memory := newFakeMemoryVolume(joins)
	path, one := join(directory, "a.go"), marked("1")
	tracked, held := map[string]string{path: one}, map[string]string{"elsewhere/x.go": "1"}
	switch part {
	case partWritten:
		held[path] = "2"
	case partRecorded:
		held[path] = "1"
	case partUntouched:
		tracked = map[string]string{}
		memory.put(path, "mine")
	default:
		require.Equal(t, partPruned, part)
	}
	rootTracking(tracked, tracked)(t, memory)
	if pending {
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{path: {one}}))
	}
	return memory, held
}

// TestReconcile_ReconcilesWhatIsAtATemporaryName holds a plan, and the run that
// carries it out, to the table of what can be at the name a write goes through:
// a file an interrupted run left is pruned before the first write, counted
// nowhere and reported by nothing; what its owner holds where the run writes,
// and a file where the run's write journal records a path, refuses the plan,
// naming it; anything else is left as it is.
func TestReconcile_ReconcilesWhatIsAtATemporaryName(t *testing.T) {
	t.Parallel()
	for _, row := range temporaryNameTable() {
		for _, kind := range volumes {
			for part, due := range row.due {
				if row.pending && part == partUntouched {
					// A path a write journal records is one the plan records.
					continue
				}
				if row.joined && !kind.joins {
					due = dueLeft
				}
				for _, directory := range []string{"", "lib", "lib/deep"} {
					t.Run(row.name+"/"+part+"/"+kind.name+"/in "+storedName(directory), func(t *testing.T) {
						t.Parallel()
						memory, held := rootWithPart(t, kind.joins, directory, part, row.pending)
						row.put(memory, directory)
						assertTemporaryNameDue(t, memory, held, join(directory, row.stored), due)
					})
				}
			}
		}
	}
}

// assertTemporaryNameDue plans held over memory, carries the plan out, and
// holds both to due, what a plan does with what is at stored.
func assertTemporaryNameDue(t *testing.T, memory *fakeMemoryVolume, held map[string]string, stored, due string) {
	t.Helper()
	before, existed := memory.entries[stored]
	planned, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(held), inputs)
	require.NoError(t, err)
	described := filesync.Describe(planned)
	if due == dueRefused {
		require.Len(t, findings, 1)
		assert.Equal(t, []string{wouldOverwrite + stored}, placed(findings))
		assert.True(t, planned.Blocked())
		assert.Empty(t, described.Writes)
		return
	}
	assert.Empty(t, findings)
	assert.Equal(t, due == duePruned, slices.Contains(described.Prunes, stored))
	assert.NotContains(t, planned.PrunePaths(), stored, "no file of the SDK")
	assert.NotContains(t, planned.PreservedPaths(), stored)

	require.NoError(t, applyOn(t.Context(), memory, planned))
	after, stands := memory.entries[stored]
	assert.Equal(t, existed && due == dueLeft, stands)
	if stands {
		assert.Equal(t, entryText(before), entryText(after))
		assert.Equal(t, before.mode, after.mode)
	}
	again, findings := reconcileOn(t, memory, generationHolding(held))
	assert.True(t, again.NoOp, "the run after it does nothing")
	assert.Empty(t, findings)
}

// TestReconcile_LeavesATemporaryNameWhereItChangesNothing holds a plan that
// finds its root up to date to minding nothing at a temporary name: it writes
// no file through one and no write journal that would have the next run take a
// file there for a leftover.
func TestReconcile_LeavesATemporaryNameWhereItChangesNothing(t *testing.T) {
	t.Parallel()
	one := marked("1")
	for name, put := range map[string]func(memory *fakeMemoryVolume, at string){
		"a file":      func(memory *fakeMemoryVolume, at string) { memory.put(at, "mine") },
		"a directory": func(memory *fakeMemoryVolume, at string) { memory.directory(at) },
		"a symlink":   func(memory *fakeMemoryVolume, at string) { memory.symlink(at) },
	} {
		for _, kind := range volumes {
			t.Run(name+"/"+kind.name, func(t *testing.T) {
				t.Parallel()
				memory := newFakeMemoryVolume(kind.joins)
				rootTracking(map[string]string{"a.go": one, "lib/b.go": one}, map[string]string{"a.go": one, "lib/b.go": one})(t, memory)
				put(memory, manifest.TemporaryName)
				put(memory, "lib/"+manifest.TemporaryName)
				described, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1", "lib/b.go": "1"}))
				assert.True(t, described.NoOp)
				assert.Empty(t, findings)

				memory.put(manifest.FileName, manifestOf(t, nil))
				_, findings = reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1", "lib/b.go": "1"}))
				if name == "a file" {
					assert.Equal(t, []string{wouldOverwrite + manifest.TemporaryName, wouldOverwrite + "lib/" + manifest.TemporaryName}, placed(findings),
						"a run that records its files again minds it")
				} else {
					assert.Empty(t, findings, "a run writing no file beside it leaves it")
				}
			})
		}
	}
}

// TestReconcile_NamesWhatIsAtATemporaryName holds the finding a temporary name in
// use draws to naming what is there as it is stored, once however many files of
// its directory are written, beside each other thing that refuses the plan.
func TestReconcile_NamesWhatIsAtATemporaryName(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(true).put("lib/.Morphic.Tmp", "mine").put("z.go", "mine")
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"lib/a.go": "1", "lib/b.go": "1", "z.go": "1"}))
	require.Equal(t, []string{firstGeneration, wouldOverwrite + "lib/.Morphic.Tmp", wouldOverwrite + "z.go"}, placed(findings))
	assert.Equal(t, `a run needs the name "lib/.Morphic.Tmp" under the output root "/sdk" for a temporary file, and its owner holds it, `+
		`so nothing is written to the root; move or remove it to let the target write there`, findings[1].Message)
	assert.Equal(t, ir.SeverityError, findings[1].Severity)
	assert.Equal(t, ir.NoSource, findings[1].Provenance.Source)

	one := marked("1")
	memory = newFakeMemoryVolume(false).put("lib/"+manifest.TemporaryName, "mine").put("Models/x.txt", "mine")
	rootTracking(map[string]string{"lib/b.go": one, "models/a.go": one}, map[string]string{"lib/b.go": one, "models/a.go": one})(t, memory)
	_, findings = reconcileOn(t, memory, generationHolding(map[string]string{"lib/b.go": "1", "models/a.go": "1"}))
	assert.Equal(t, []string{wouldOverwrite + "models/a.go"}, placed(findings), "a run that changes nothing once its owner moves Models needs no name")
}

// TestReconcile_TakesALeftoverOnlyBesideAPathTheWriteJournalRecords holds a
// file at the temporary name in a directory the manifest alone records a path
// in to its owner, whatever a write journal records elsewhere: the interrupted
// run wrote nothing there, so the plan is refused, naming the file and reading
// none of it, where the one it could have left beside a.go is read and pruned.
func TestReconcile_TakesALeftoverOnlyBesideAPathTheWriteJournalRecords(t *testing.T) {
	t.Parallel()
	const saved = "lib/" + manifest.TemporaryName
	one := marked("1")
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		rootTracking(map[string]string{"a.go": one, "lib/b.go": one}, map[string]string{"a.go": one, "lib/b.go": one})(t, memory)
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"a.go": {one}}))
		memory.put(manifest.TemporaryName, "half a wri").put(saved, "mine")
		var opened []string
		recording := &stubHookedVolume{fakeMemoryVolume: memory, before: func(method, name string) {
			if method == "Open" && filepath.Base(name) == manifest.TemporaryName {
				opened = append(opened, name)
			}
		}}
		planned, findings, err := filesync.ReconcileOn(t.Context(), recording.opener(), testRoot, generationHolding(map[string]string{"a.go": "2", "lib/b.go": "1"}), inputs)
		require.NoError(t, err, kind.name)
		assert.Equal(t, []string{wouldOverwrite + saved}, placed(findings), kind.name)
		assert.Equal(t, []string{manifest.TemporaryName}, opened, "%s: its owner's file is not read", kind.name)
		require.NoError(t, applyOn(t.Context(), memory, planned), kind.name)
		assert.Equal(t, "mine", string(memory.entries[saved].content), kind.name)
	}
}

// TestReconcile_NamesATemporaryNameTwoPathsReachOnce holds the one file at the
// temporary name of a directory a rename reaches under two names, on a volume
// that joins them, to one finding, and to none for the directory it alone keeps.
func TestReconcile_NamesATemporaryNameTwoPathsReachOnce(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(true).put("Lib/"+manifest.TemporaryName, "mine")
	rootTracking(map[string]string{"Lib/a.go": one}, map[string]string{"Lib/a.go": one})(t, memory)
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"lib/a.go": "2"}))
	assert.Equal(t, []string{wouldOverwrite + "Lib/" + manifest.TemporaryName}, placed(findings))
}

// TestReconcile_NeedsNoTemporaryNameForACollidingDirectoryAlone holds a root up
// to date but for its owner's directory at a colliding path to the finding for
// that directory alone: nothing tracks it, so the plan drops nothing there, and
// a run that changes nothing once its owner moves it needs no temporary name.
func TestReconcile_NeedsNoTemporaryNameForACollidingDirectoryAlone(t *testing.T) {
	t.Parallel()
	one := marked("1")
	memory := newFakeMemoryVolume(false).put("A.go/notes.txt", "mine").put(manifest.TemporaryName, "mine")
	rootTracking(map[string]string{"a.go": one}, map[string]string{"a.go": one})(t, memory)
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1"}))
	assert.Equal(t, []string{wouldOverwrite + "a.go"}, placed(findings))
}

// TestApply_MindsATemporaryNameBesideACollidingFileItPrunes holds the directory
// of an untracked file at a colliding path, which the plan prunes and its pending
// manifest records, to the rule of every directory that manifest records a path
// in: a file its owner saves at the temporary name there is refused by name, and
// one saved between the plan and its run changes the root, where a cut run would
// have the next one prune it for a leftover.
func TestApply_MindsATemporaryNameBesideACollidingFileItPrunes(t *testing.T) {
	t.Parallel()
	const saved = "Models/" + manifest.TemporaryName
	held := map[string]string{"models/user.go": "1"}
	memory := newFakeMemoryVolume(false).put("Models/user.go", marked("0"))
	plan := plannedOver(t, memory, held)
	require.Equal(t, []string{"Models/user.go"}, plan.PrunePaths())
	assert.Equal(t, filesync.Observation{Kind: "none"}, filesync.Describe(plan).Observed[saved])

	memory.put(saved, "mine")
	require.ErrorIs(t, applyOn(t.Context(), memory, plan), filesync.ErrRootChanged)
	assert.Zero(t, memory.operations)
	_, findings := reconcileOn(t, memory, generationHolding(held))
	assert.Equal(t, []string{firstGeneration, wouldOverwrite + saved}, placed(findings))
}

// TestReconcile_AsksForATemporaryNameInACollidingDirectory holds a file its owner
// keeps under another case of the temporary name, beside a colliding file the
// plan prunes, to the refusal of one stored as the name where that directory
// joins the two: a volume can fold names in some directories alone, as ext4 does,
// so one that tells Models from models may join them within Models.
func TestReconcile_AsksForATemporaryNameInACollidingDirectory(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(true).put("models/x.go", marked("1")).put("Models/user.go", marked("0")).put("Models/.Morphic.Tmp", "mine")
	_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"models/x.go": "1", "models/user.go": "1"}))
	assert.Contains(t, placed(findings), wouldOverwrite+"Models/.Morphic.Tmp")
}

// TestReconcile_WritesWhereADirectoryBecomesAFileThroughItsLeftover holds a
// directory whose last write was interrupted, and which the generation now
// writes as a file, to holding nothing its write would meet.
func TestReconcile_WritesWhereADirectoryBecomesAFileThroughItsLeftover(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins).put("docs/"+manifest.TemporaryName, "half a wri")
		memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"docs/index": {marked("1")}}))
		plan := plannedOver(t, memory, map[string]string{"docs": "2"})
		require.False(t, plan.Blocked(), kind.name)
		require.NoError(t, applyOn(t.Context(), memory, plan), kind.name)
		assert.Equal(t, marked("2"), string(memory.entries["docs"].content), kind.name)
		assert.Len(t, memory.entries, 2, "%s: the file and the manifest", kind.name)
	}
}

// TestApply_OnDiskWritesTheLongestNameAPathMayHold writes a file named by as many
// bytes as a segment may hold on a real disk, which the temporary file's name,
// fixed, leaves room for whatever the file's is.
func TestApply_OnDiskWritesTheLongestNameAPathMayHold(t *testing.T) {
	t.Parallel()
	directory, longest := t.TempDir(), "lib/"+strings.Repeat("n", pathfold.MaxSegmentBytes)
	planned, _, err := filesync.Reconcile(t.Context(), directory, generationHolding(map[string]string{longest: "1"}), inputs)
	require.NoError(t, err)
	require.NoError(t, filesync.Apply(t.Context(), planned))
	content, err := os.ReadFile(filepath.Join(directory, longest))
	require.NoError(t, err)
	assert.Equal(t, marked("1"), string(content))
}

// TestApply_WritesBesideNamesLikeATemporaryFiles holds a generation whose files
// and directories are named as a file's own temporary one could be, by a dot, a
// number or an extension, to being written whole: every write goes through the
// one name none of them may hold.
func TestApply_WritesBesideNamesLikeATemporaryFiles(t *testing.T) {
	t.Parallel()
	held := map[string]string{"env": "1", ".env": "1", ".env0/x.go": "1", ".env1": "1", ".morphic.tmp0": "1", "x.morphic.tmp/a": "1"}
	directory := t.TempDir()
	planned, _, err := filesync.Reconcile(t.Context(), directory, generationHolding(held), inputs)
	require.NoError(t, err)
	require.NoError(t, filesync.Apply(t.Context(), planned))
	for path, content := range held {
		written, readErr := os.ReadFile(filepath.Join(directory, path))
		require.NoError(t, readErr)
		assert.Equal(t, marked(content), string(written), path)
	}
}

// TestReconcile_KeepsAFileItsOwnerSavedAfterAnInterruptedRun holds a file its
// owner saves once a run was cut to staying theirs, at a path that run never
// wrote, though a later generation holds it: only what stands under the
// temporary name itself is an interrupted write's.
func TestReconcile_KeepsAFileItsOwnerSavedAfterAnInterruptedRun(t *testing.T) {
	t.Parallel()
	for _, kind := range volumes {
		memory := newFakeMemoryVolume(kind.joins)
		plan := plannedOver(t, memory, map[string]string{"a": "1"})
		memory.cut = 3
		require.ErrorIs(t, applyOn(t.Context(), memory, plan), errCut, kind.name)
		memory.cut = 0
		require.Contains(t, memory.entries, manifest.TemporaryName, "%s: the cut run left its temporary file", kind.name)
		memory.put(".A0", "mine")
		_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a": "1", ".A0": "1"}))
		assert.Equal(t, []string{firstGeneration, wouldOverwrite + ".A0"}, placed(findings), kind.name)
	}
}
