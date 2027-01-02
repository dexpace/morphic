// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// historiesEach returns how many histories each modelled volume is held to.
func historiesEach() int {
	if *full {
		return 30_000
	}
	return 600
}

// What the histories of each volume are drawn to reach, each at least once.
const (
	reachedCut              = "a run cut"
	reachedCutWhileRecorded = "a run cut with its write journal landed"
	reachedLeftover         = "a file a cut run left at a temporary name pruned"
	reachedRefusal          = "a plan refused"
	reachedTemporaryRefusal = "a plan refused for what its owner holds at a temporary name"
	reachedLoss             = "a power loss that took something back"
	reachedStop             = "a run stopped by what its owner did since its plan"
	reachedSymlink          = "a plan refused for a symlink at another name"
)

// TestInterrupted_EveryRandomHistoryRecovers draws histories the sweep's
// scenarios do not hold: runs of generations whose paths change, each cut after
// some operation or none, in a root whose owner saves, deletes and symlinks
// between and within them, at the temporary name as often as elsewhere, and
// whose power is lost now and then. No run may lose what its owner saved or act
// on a record a power loss could take back. One run to its end leaves its
// files, none beside an entry it collides with, its owner's and its manifest,
// which no power loss undoes.
func TestInterrupted_EveryRandomHistoryRecovers(t *testing.T) {
	t.Parallel()
	for index, kind := range sweepVolumes {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			reached := map[string]int{}
			for seed := range historiesEach() {
				history := newRandomHistory(t, reached, kind.joins, kind.takesNewName, rand.New(rand.NewPCG(uint64(seed), uint64(index)))) //#nosec G404 -- a seeded draw a failure repeats
				history.play()
				if t.Failed() {
					t.Fatalf("seed %d:\n%s", seed, strings.Join(history.events, "\n"))
				}
			}
			for _, what := range []string{
				reachedCut, reachedCutWhileRecorded, reachedLeftover, reachedRefusal, reachedTemporaryRefusal, reachedLoss,
				reachedStop, reachedSymlink,
			} {
				t.Logf("%s: %d times", what, reached[what])
				assert.Positive(t, reached[what], "no history reached %s", what)
			}
		})
	}
}

// randomHistory is one root and what has happened to it.
type randomHistory struct {
	testingT *testing.T
	random   *rand.Rand
	volume   *fakePowerVolume
	// saved holds what its owner saved and has not deleted, by stored path, and
	// directories each directory a save made, which its owner may leave empty.
	saved       map[string]memoryEntry
	directories map[string]bool
	// untracked holds what stood when its owner deleted a manifest, which no run
	// need remove since.
	untracked   map[string]bool
	generations []emitters.TargetOutput
	events      []string
	// reached counts what the histories of one volume reached, by its name above.
	reached map[string]int
	saves   int
}

func newRandomHistory(t *testing.T, reached map[string]int, joins, takesNewName bool, random *rand.Rand) *randomHistory {
	t.Helper()
	memory := newFakeMemoryVolume(joins)
	memory.takesNewName = takesNewName
	history := &randomHistory{testingT: t, reached: reached, random: random, volume: newFakePowerVolume(t, memory),
		saved: map[string]memoryEntry{}, directories: map[string]bool{}, untracked: map[string]bool{}}
	for range 3 {
		history.generations = append(history.generations, history.drawGeneration())
	}
	return history
}

// drawPath returns a path of up to three segments that fold alike as often as
// not.
func (h *randomHistory) drawPath() string {
	names := []string{"a", "A", "b", "B", "caf\u00e9", "cafe\u0301"}
	segments := make([]string, 1+h.random.IntN(3))
	for index := range segments {
		segments[index] = names[h.random.IntN(len(names))]
	}
	return strings.Join(segments, "/")
}

// drawGeneration returns a generation of up to four paths the contract admits.
func (h *randomHistory) drawGeneration() emitters.TargetOutput {
	generation := emitters.TargetOutput{Target: testTarget, Configuration: emitters.Configuration{Version: 1, Canonical: "{}"}}
	for range h.random.IntN(5) {
		artifact := emitters.Artifact{Path: h.drawPath(), Content: []byte(strconv.Itoa(h.random.IntN(3))), Header: emitters.HeaderNone}
		if h.random.IntN(2) == 0 {
			artifact.Content, artifact.Header = []byte(marked(string(artifact.Content))), emitters.HeaderFirstLine
		}
		grown := append(slices.Clone(generation.Artifacts), artifact)
		slices.SortFunc(grown, func(a, b emitters.Artifact) int { return strings.Compare(a.Path, b.Path) })
		if emitters.ValidateArtifacts(grown) == nil {
			generation.Artifacts = grown
		}
	}
	return sayingWhyEmpty(generation)
}

// play runs the history: its owner's acts and runs in turn, its owner mostly
// moving away what a refused one names, then a generation run to its end.
func (h *randomHistory) play() {
	for range 2 + h.random.IntN(6) {
		if h.random.IntN(2) == 0 {
			h.ownerActs()
		}
		ownerActs := func() bool { return false }
		if h.random.IntN(4) == 0 {
			ownerActs = func() bool { h.ownerActs(); return true }
		}
		planned, findings := h.run(h.generations[h.random.IntN(len(h.generations))], 1+h.random.IntN(24), ownerActs)
		if planned.Blocked() && h.random.IntN(4) > 0 {
			h.ownerMovesAway(findings)
		}
		if h.random.IntN(3) == 0 {
			h.losePower()
		}
	}
	h.finish(h.generations[h.random.IntN(len(h.generations))])
}

// losePower takes back some of what no sync made durable, none of what its
// owner saved.
func (h *randomHistory) losePower() {
	before := h.volume.key()
	h.volume.losePower(func() bool { return h.random.IntN(2) == 0 })
	if h.volume.key() != before {
		h.reached[reachedLoss]++
	}
	h.events = append(h.events, "the power is lost, leaving "+strings.Join(slices.Sorted(maps.Keys(h.volume.entries)), " "))
}

// ownerMovesAway has the owner delete what each finding that refuses a plan
// names.
func (h *randomHistory) ownerMovesAway(findings []ir.Diagnostic) {
	for _, finding := range findings {
		if finding.Severity != ir.SeverityError {
			continue
		}
		if stored, err := h.volume.resolve(blockingPathOf(h.testingT, finding)); err == nil {
			h.ownerDeletes(stored)
		}
	}
}

// ownerActs has the owner save or symlink something, or delete a file or, now
// and then, a manifest.
func (h *randomHistory) ownerActs() {
	if h.random.IntN(8) == 0 {
		h.ownerDeletesARecord([]string{manifest.FileName, manifest.PendingName}[h.random.IntN(2)])
		return
	}
	at := h.drawPath()
	if h.random.IntN(2) == 0 {
		at = join(parentOf(at), []string{manifest.TemporaryName, manifest.TemporaryName, ".Morphic.Tmp"}[h.random.IntN(3)])
	}
	stored, err := h.volume.resolve(at)
	switch {
	case err == nil && h.random.IntN(3) == 0:
		h.ownerDeletes(stored)
	case err == nil && h.volume.entries[stored].mode != 0, err != nil && !h.directoryCanBeMade(at):
		// A directory or a symlink is there, or a file where a directory must go.
	default:
		h.ownerSaves(at)
	}
}

// directoryCanBeMade reports whether nothing but directories is above at.
func (h *randomHistory) directoryCanBeMade(at string) bool {
	for directory := parentOf(at); directory != ""; directory = parentOf(directory) {
		if stored, err := h.volume.resolve(directory); err == nil && !h.volume.entries[stored].mode.IsDir() {
			return false
		}
	}
	return true
}

// ownerSaves puts a file at the path at, or, where nothing is there, a symlink or
// a directory now and then.
func (h *randomHistory) ownerSaves(at string) {
	h.saves++
	entry := memoryEntry{content: fmt.Appendf(nil, "saved %d", h.saves)}
	_, err := h.volume.resolve(at)
	if err != nil {
		entry.mode = []fs.FileMode{0, 0, fs.ModeSymlink, fs.ModeDir}[h.random.IntN(4)]
	}
	modelPut(h.volume.fakeMemoryVolume, modelFile{path: at, content: string(entry.content)})
	stored, err := h.volume.resolve(at)
	require.NoError(h.testingT, err)
	h.volume.entries[stored] = entry
	for directory := stored; directory != ""; directory = parentOf(directory) {
		h.directories[directory] = true
		h.volume.keep(directory)
	}
	delete(h.saved, stored)
	if h.canBeALeftover(stored) {
		// Nothing tells a file saved there while an interrupted run waits to be
		// finished from the run's own (write-integrate.md, "Known limitations").
		h.events = append(h.events, "its owner saves "+stored+", taken for a leftover")
		return
	}
	h.events = append(h.events, fmt.Sprintf("its owner saves %s, mode %v", stored, entry.mode))
	if !entry.mode.IsDir() {
		h.saved[stored] = entry
	}
}

// canBeALeftover reports whether stored is a file at the temporary name in a
// directory of a path a write journal records: the one there, or the one a
// power loss brings back, a run cut before it synced its removal.
func (h *randomHistory) canBeALeftover(stored string) bool {
	if path.Base(stored) != manifest.TemporaryName || h.volume.entries[stored].mode != 0 {
		return false
	}
	records := recordedIn(h.volume.entries[manifest.PendingName].content)
	maps.Copy(records, recordedIn(h.volume.synced[manifest.PendingName].content))
	for recorded := range records {
		if directory, err := h.volume.parentOf(recorded); err == nil && directory == parentOf(stored) {
			return true
		}
	}
	return false
}

// ownerDeletes removes the entry at stored and everything beneath it, but not
// what the engine keeps at the root.
func (h *randomHistory) ownerDeletes(stored string) {
	h.events = append(h.events, "its owner deletes "+stored)
	h.volume.forget(stored)
	for actual := range h.volume.entries {
		if actual == stored || strings.HasPrefix(actual, stored+"/") {
			delete(h.volume.entries, actual)
			delete(h.volume.unsynced, actual)
			delete(h.saved, actual)
		}
	}
	for directory := parentOf(stored); directory != ""; directory = parentOf(directory) {
		h.directories[directory] = true
	}
}

// ownerDeletesARecord removes the manifest or the journal, so nothing it alone
// tracked is known for the generation's any longer. It is a person's act, long
// after the disk has settled: a write journal removed at once would leave the
// next run no record of what a cut one left unsynced.
func (h *randomHistory) ownerDeletesARecord(name string) {
	h.volume.settle()
	for stored := range h.volume.entries {
		h.untracked[stored] = true
	}
	h.ownerDeletes(name)
}

// run plans generation and applies it, cut after the cut-th operation where cut
// is past 0, its owner acting in between where ownerActs does and says so, holds
// what its owner saved to standing, and returns the plan and what it found.
func (h *randomHistory) run(generation emitters.TargetOutput, cut int, ownerActs func() bool) (filesync.Changeset, []ir.Diagnostic) {
	planned, findings, err := filesync.ReconcileOn(h.testingT.Context(), h.volume.opener(), testRoot, generation, inputs)
	require.NoError(h.testingT, err)
	h.countRefusals(findings)
	acted := ownerActs()
	left := h.leftoversPruned(planned)
	h.volume.cut, h.volume.operations, h.volume.pendingLanded = cut, 0, false
	err = filesync.ApplyOn(h.testingT.Context(), h.volume.opener(), refuseToCreate, planned)
	h.volume.cut = 0
	ended := "finished"
	switch {
	case planned.Blocked():
		ended = "refused"
	case errors.Is(err, errCut):
		ended = "cut"
		h.reached[reachedCut]++
		if h.volume.pendingLanded {
			h.reached[reachedCutWhileRecorded]++
		}
	case acted && errors.Is(err, filesync.ErrRootChanged):
		ended = "stopped, the root changed"
		h.reached[reachedStop]++
	case err != nil:
		ended = "failed"
		h.testingT.Errorf("the run failed: %v", err)
	default:
		h.reached[reachedLeftover] += left
	}
	h.events = append(h.events, fmt.Sprintf("a run of %s: %s after %d operations, finding %v", generationText(generation), ended, h.volume.operations, placed(findings)))
	for stored, entry := range h.saved {
		if now, stands := h.volume.entries[stored]; !stands || entryText(now) != entryText(entry) || now.mode != entry.mode {
			h.testingT.Errorf("what its owner saved at %s is gone", stored)
		}
	}
	return planned, findings
}

// countRefusals counts a plan findings refuse, and what its owner saved in its way:
// a symlink, and anything at a temporary name. A cut run's file there is taken for
// its owner's too, once its owner deletes the write journal.
func (h *randomHistory) countRefusals(findings []ir.Diagnostic) {
	refused := h.refusals(findings)
	if len(refused) == 0 {
		return
	}
	h.reached[reachedRefusal]++
	for _, blocking := range refused {
		entry, isSaved := h.saved[blocking]
		switch {
		case !isSaved:
		case strings.EqualFold(path.Base(blocking), manifest.TemporaryName):
			h.reached[reachedTemporaryRefusal]++
		case entry.mode == fs.ModeSymlink:
			h.reached[reachedSymlink]++
		}
	}
}

// leftoversPruned returns how many files planned prunes at a temporary name that a
// cut run made, not its owner.
func (h *randomHistory) leftoversPruned(planned filesync.Changeset) int {
	var left int
	for _, pruned := range filesync.Describe(planned).Prunes {
		stored, err := h.volume.resolve(pruned)
		if path.Base(pruned) == manifest.TemporaryName && err == nil && !strings.HasPrefix(string(h.volume.entries[stored].content), "saved ") {
			left++
		}
	}
	return left
}

// finish runs generation until it is not refused, its owner moving away each
// thing a finding names, then holds the root to what a finished run leaves.
func (h *randomHistory) finish(generation emitters.TargetOutput) {
	const maxRefusals = 32
	untouched := func() bool { return false }
	planned, findings := h.run(generation, 0, untouched)
	for range maxRefusals {
		if !planned.Blocked() {
			break
		}
		before := h.refusals(findings)
		h.assertEachRefusalStandsAlone(generation, before)
		h.ownerMovesAway(findings)
		planned, findings = h.run(generation, 0, untouched)
		for refused := range h.refusals(findings) {
			// A move can leave an empty directory at a colliding path, which gives a
			// run that had nothing to do a removal, and so a temporary name to need.
			if _, wasRefused := before[refused]; !wasRefused && !strings.EqualFold(path.Base(refused), manifest.TemporaryName) {
				h.testingT.Errorf("%s is refused only once its owner moved what the plan before it named", refused)
			}
		}
	}
	if planned.Blocked() {
		h.testingT.Errorf("refused still, once its owner moved what was named: %v", placed(findings))
		return
	}
	h.assertFinished(generation, planned)
}

// refusals returns what stands in the way of each path findings refuse, by its
// stored path.
func (h *randomHistory) refusals(findings []ir.Diagnostic) map[string]string {
	refused := map[string]string{}
	for _, finding := range findings {
		if finding.Severity != ir.SeverityError {
			continue
		}
		blocking, err := h.volume.resolve(blockingPathOf(h.testingT, finding))
		require.NoError(h.testingT, err)
		refused[strings.TrimPrefix(placed([]ir.Diagnostic{finding})[0], wouldOverwrite)] = blocking
	}
	return refused
}

// assertEachRefusalStandsAlone holds one refused path, drawn at random, to what is
// in its way still refusing a path where the owner moves away all the other
// findings name, but for what holds it: a finding that goes with another's tells
// the owner nothing more to move. The path refused then can be another, whose
// second thing in its way is in this one's directory.
func (h *randomHistory) assertEachRefusalStandsAlone(generation emitters.TargetOutput, refused map[string]string) {
	paths := slices.Sorted(maps.Keys(refused))
	chosen := paths[h.random.IntN(len(paths))]
	left := h.volume.clone()
	for _, moved := range refused {
		if moved == refused[chosen] || strings.HasPrefix(refused[chosen], moved+"/") {
			continue
		}
		maps.DeleteFunc(left.entries, func(stored string, _ memoryEntry) bool {
			return stored == moved || strings.HasPrefix(stored, moved+"/")
		})
	}
	_, findings := reconcileOn(h.testingT, left, generation)
	if !slices.ContainsFunc(findings, func(finding ir.Diagnostic) bool {
		return finding.Severity == ir.SeverityError && strings.HasPrefix(blockingPathOf(h.testingT, finding)+"/", refused[chosen]+"/")
	}) {
		h.testingT.Errorf("%s is refused only for what another finding names: %v", chosen, refused)
	}
}

// blockingPathOf returns the last path a finding names under the root it
// names: what its owner holds in a write's way.
func blockingPathOf(t *testing.T, finding ir.Diagnostic) string {
	t.Helper()
	var named []string
	for rest := finding.Message; ; {
		start := strings.IndexByte(rest, '"')
		if start < 0 {
			break
		}
		quoted, err := strconv.QuotedPrefix(rest[start:])
		require.NoError(t, err)
		text, err := strconv.Unquote(quoted)
		require.NoError(t, err)
		if text != testRoot {
			named = append(named, text)
		}
		rest = rest[start+len(quoted):]
	}
	require.NotEmpty(t, named, finding.Message)
	return named[len(named)-1]
}

// assertFinished holds the root a finished run of generation leaves to its
// files, what its owner saved, the manifest, and the directories above them.
func (h *randomHistory) assertFinished(generation emitters.TargetOutput, planned filesync.Changeset) {
	generated := map[string]bool{}
	for _, artifact := range generation.Artifacts {
		stored, err := h.volume.resolve(artifact.Path)
		if slices.Contains(planned.PreservedPaths(), artifact.Path) {
			continue
		}
		if err != nil || string(h.volume.entries[stored].content) != string(artifact.Content) || pathfold.Decompose(stored) != pathfold.Decompose(artifact.Path) {
			h.testingT.Errorf("%s is not what the generation holds", artifact.Path)
		}
		generated[stored] = true
		h.assertNothingCollides(stored)
	}
	for _, stored := range slices.Sorted(maps.Keys(h.volume.entries)) {
		_, isSaved := h.saved[stored]
		isEmpty := h.volume.entries[stored].mode.IsDir() && len(h.volume.entriesIn(stored)) == 0
		switch {
		case stored == manifest.FileName, generated[stored], isSaved, h.directories[stored], h.untracked[stored]:
		case !h.volume.entries[stored].mode.IsDir(), isEmpty:
			h.testingT.Errorf("%s is left", stored)
		}
	}
	untouched := func() bool { return false }
	wrote := h.volume.operations > 0
	switch {
	case h.volume.hasSettled():
	case wrote:
		h.testingT.Errorf("a power loss could take back what a finished run did")
	default:
		// A run cut between removing a reserved file and syncing that leaves a
		// root up to date, which no run writes again, so the file may return.
		h.losePower()
		h.run(generation, 0, untouched)
	}
	before := h.volume.key()
	if again, findings := h.run(generation, 0, untouched); !filesync.Describe(again).NoOp || h.volume.key() != before {
		h.testingT.Errorf("the run after it did something: %v", placed(findings))
	}
}

// assertNothingCollides holds the entry at stored, and each directory above it,
// to being the one entry of its directory that folds as it does.
func (h *randomHistory) assertNothingCollides(stored string) {
	for at := stored; at != ""; at = parentOf(at) {
		for _, beside := range h.volume.entriesIn(parentOf(at)) {
			if beside != at && modelFold(path.Base(beside)) == modelFold(path.Base(at)) {
				h.testingT.Errorf("%s is left beside %s", beside, at)
			}
		}
	}
}

// generationText names a generation's paths and contents.
func generationText(generation emitters.TargetOutput) string {
	if len(generation.Artifacts) == 0 {
		return "no file"
	}
	files := make([]string, 0, len(generation.Artifacts))
	for _, artifact := range generation.Artifacts {
		files = append(files, artifact.Path+"="+strconv.Quote(string(artifact.Content)))
	}
	return strings.Join(files, " ")
}
