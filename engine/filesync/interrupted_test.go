// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// sweepVolumes are the model's three volumes: one joining no names, as ext4
// does, and two joining names that fold alike, as APFS does, one keeping a
// replaced file's old name and one taking the new.
var sweepVolumes = []struct {
	name                string
	joins, takesNewName bool
}{
	{name: "joins none"},
	{name: "joins names, keeps the old", joins: true},
	{name: "joins names, takes the new", joins: true, takesNewName: true},
}

// full asks the sweeps for every sequence, as make test-crash-recovery does: two runs
// deep on the modelled volumes, and one deep on the disk. Without it the
// gate's run sweeps the modelled volumes one run deep alone.
var full = flag.Bool("full", false, "sweep two runs deep and on the disk, as make test-crash-recovery does")

// sweepDepth returns how many runs deep each sequence goes before it is
// finished: two with -full, else one.
func sweepDepth() int {
	if *full {
		return 2
	}
	return 1
}

// TestInterrupted_EveryCutPointRecovers runs every sequence of up to sweepDepth
// runs over each scenario of the model on GitHub #2247 and each root it
// derives, on each modelled volume, each run cut after any single operation
// or not at all, then finished by each generation and run once more. Each
// ends in the tree the uninterrupted runs leave, with what
// docs/emitters/write-integrate.md says an uninterrupted run leaves, and the
// run after it doing nothing. A run cut before its write journal landed is
// held to the history without it.
func TestInterrupted_EveryCutPointRecovers(t *testing.T) {
	t.Parallel()
	encoded := encodeModelManifests(t)
	for _, kind := range sweepVolumes {
		for _, swept := range modelScenarios() {
			t.Run(kind.name+"/"+swept.name, func(t *testing.T) {
				t.Parallel()
				var sequences, cuts int
				for _, modelled := range rootsOf(swept.generations, encoded) {
					runs := &sweepRuns{cache: make(map[string]sweepRun)}
					held, cut := sweepRoot(t, sweep{joins: kind.joins, takesNewName: kind.takesNewName,
						generations: swept.generations, root: modelled}, runs, sweepDepth())
					sequences, cuts = sequences+held, cuts+cut
				}
				require.Positive(t, cuts, "no run was cut")
				t.Logf("%d sequences, %d runs cut", sequences, cuts)
			})
		}
	}
}

// sweep is one root of one scenario on one kind of volume.
type sweep struct {
	generations         [3]modelGeneration
	root                modelRoot
	joins, takesNewName bool
}

// sweptState is a tree a sequence leaves, beside the tree the same
// generations leave uninterrupted, and how many sequences reach the pair.
type sweptState struct {
	volume, oracle *fakeMemoryVolume
	history        string
	count          int
}

// sweepRoot runs the sequences of one root, depth runs deep, each run made
// by runs, failing t for each wrong one, and returns how many it held and how
// many runs it cut.
func sweepRoot(t *testing.T, at sweep, runs sweepRunner, depth int) (sequences, cuts int) {
	t.Helper()
	root0 := at.newVolume()
	for _, entry := range at.root.files {
		modelPut(root0, entry)
	}
	for index, held := range at.generations {
		alone := runs.run(t, root0, index, held)
		reportEach(t, at, "uninterrupted "+held.label, idealEnd(alone.tree, held, alone.plan, root0, alone.status))
	}
	level := map[string]sweptState{statePair(root0, root0): {volume: root0, oracle: root0, count: 1}}
	for range depth {
		var cut int
		level, cut = at.nextLevel(t, runs, level)
		cuts += cut
	}
	return at.finish(t, runs, level, root0), cuts
}

// sweepRunner makes the uninterrupted run of a generation from a tree.
type sweepRunner interface {
	run(t *testing.T, start *fakeMemoryVolume, index int, held modelGeneration) sweepRun
}

// sweepRun is an uninterrupted run from one tree: how it ended, its plan, the
// tree it left, and the tree each of its operations left, which is the tree
// a run cut after that operation leaves.
type sweepRun struct {
	tree   *fakeMemoryVolume
	status string
	plan   modelPlan
	points []cutPoint
}

// sweepRuns runs each generation from each tree once, as every run is
// deterministic: one cut after an operation stops where the uninterrupted
// run stood after it.
type sweepRuns struct {
	cache map[string]sweepRun
}

// run returns the uninterrupted run of held, the index-th generation, from
// start. Nothing it returns may be written.
func (r *sweepRuns) run(t *testing.T, start *fakeMemoryVolume, index int, held modelGeneration) sweepRun {
	t.Helper()
	key := start.key() + "\x00" + strconv.Itoa(index)
	if ran, ok := r.cache[key]; ok {
		return ran
	}
	memory := start.clone()
	memory.recording = true
	status, planned := runModel(t, memory, held, 0)
	ran := sweepRun{tree: memory, status: status, plan: planned, points: memory.recorded}
	memory.recording, memory.recorded = false, nil
	r.cache[key] = ran
	return ran
}

// operationsMissing returns a finding where a finished run left fewer trees than
// its plan takes operations, which has a sweep cut it at fewer places than it
// can be cut: each file is a temporary file and a rename, the manifest or the
// journal among them, each prune a removal, and so is the write journal's.
func operationsMissing(ran sweepRun) []string {
	const records = 2 // the write journal and the manifest
	least := 2*(len(ran.plan.Writes)+records) + len(ran.plan.Prunes) + 1
	if ran.status != statusDone || ran.plan.NoOp || len(ran.points) >= least {
		return nil
	}
	return []string{fmt.Sprintf("a run left %d trees to cut it at, where its plan takes %d operations or more", len(ran.points), least)}
}

// nextLevel runs each generation over each state of level, cut after each
// operation and not at all, and returns the states they leave and how many
// runs were cut.
func (at sweep) nextLevel(t *testing.T, runs sweepRunner, level map[string]sweptState) (next map[string]sweptState, cuts int) {
	t.Helper()
	next = make(map[string]sweptState)
	add := func(tree, oracle *fakeMemoryVolume, history string, count int) {
		pair := statePair(tree, oracle)
		if seen, ok := next[pair]; ok {
			seen.count += count
			next[pair] = seen
			return
		}
		next[pair] = sweptState{volume: tree, oracle: oracle, history: history, count: count}
	}
	for _, key := range slices.Sorted(maps.Keys(level)) {
		state := level[key]
		for index, held := range at.generations {
			ran, oracle := runs.run(t, state.volume, index, held), runs.run(t, state.oracle, index, held)
			cuts += len(ran.points)
			history := state.history + "(" + held.label
			reportEach(t, at, history+")", operationsMissing(ran))
			if (len(ran.plan.Edited) > 0 && len(oracle.plan.Edited) == 0) || (ran.plan.refused && !oracle.plan.refused) {
				reportEach(t, at, history+")", []string{"a run reports what the uninterrupted one does not"})
			}
			add(ran.tree, oracle.tree, history+")", state.count)
			for cut, point := range ran.points {
				expectedTree := oracle.tree
				if !point.pendingLanded {
					expectedTree = state.oracle
				}
				add(point.tree, expectedTree, fmt.Sprintf("%s cut %d)", history, cut+1), state.count)
			}
		}
	}
	return next, cuts
}

// finish runs each generation over each state of level and over its oracle,
// once and then again, and holds the two alike; it returns how many sequences
// it held.
func (at sweep) finish(t *testing.T, runs sweepRunner, level map[string]sweptState, root0 *fakeMemoryVolume) int {
	t.Helper()
	var sequences int
	for _, key := range slices.Sorted(maps.Keys(level)) {
		state := level[key]
		require.Equal(t, [2]bool{at.joins, at.takesNewName}, [2]bool{state.volume.joins, state.volume.takesNewName}, "a tree of another kind of volume")
		for index, held := range at.generations {
			sequences += state.count
			finished, oracle := runs.run(t, state.volume, index, held), runs.run(t, state.oracle, index, held)
			where := state.history + " then " + held.label
			if finished.status != oracle.status {
				reportEach(t, at, where, []string{fmt.Sprintf("the last run is %s, the uninterrupted one %s", finished.status, oracle.status)})
				continue
			}
			if finished.status != statusDone {
				continue
			}
			var wrong []string
			if !slices.Equal(finished.plan.Edited, oracle.plan.Edited) {
				wrong = append(wrong, fmt.Sprintf("reported edited %v, uninterrupted %v", finished.plan.Edited, oracle.plan.Edited))
			}
			if !maps.Equal(at.sameTree(finished.tree), at.sameTree(oracle.tree)) {
				wrong = append(wrong, "the tree is not the uninterrupted one's: "+treeDifference(finished.tree, oracle.tree))
			}
			wrong = append(wrong, idealEnd(finished.tree, held, finished.plan, root0, finished.status)...)
			wrong = append(wrong, unheldLost(finished.tree, root0, at.generations)...)
			if again := runs.run(t, finished.tree, index, held); again.status != statusDone || len(again.points) > 0 {
				wrong = append(wrong, "the run after it did something: "+again.status)
			}
			reportEach(t, at, where, wrong)
		}
	}
	return sequences
}

// newVolume returns an empty root of the sweep's kind.
func (at sweep) newVolume() *fakeMemoryVolume {
	memory := newFakeMemoryVolume(at.joins)
	memory.takesNewName = at.takesNewName
	return memory
}

// sameTree returns the tree as its volume tells names apart: on one joining
// names, each path decomposed.
func (at sweep) sameTree(memory *fakeMemoryVolume) map[string]string {
	tree := make(map[string]string, len(memory.entries))
	for actual, entry := range memory.entries {
		if at.joins {
			actual = pathfold.Decompose(actual)
		}
		tree[actual] = entryText(entry)
	}
	return tree
}

// reportEach fails t once for each wrong thing a sequence shows.
func reportEach(t *testing.T, at sweep, where string, wrong []string) {
	t.Helper()
	for _, finding := range wrong {
		t.Errorf("root %q, %s: %s", at.root.name, where, finding)
	}
}

// The statuses of a modelled run.
const (
	statusDone    = "done"
	statusCut     = "cut"
	statusRefused = "refused"
	statusMoved   = "moved"
	statusFailed  = "failed"
)

// modelPlan is what the sweep reads of a plan.
type modelPlan struct {
	filesync.Description

	refused bool
}

// runModel plans held over memory and applies the plan, cut after the cut-th
// operation where cut is past 0, and returns how it ended.
func runModel(t *testing.T, memory *fakeMemoryVolume, held modelGeneration, cut int) (string, modelPlan) {
	t.Helper()
	memory.operations, memory.cut, memory.pendingLanded = 0, cut, false
	generation, given := held.generationOf()
	planned, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generation, given)
	require.NoError(t, err)
	read := modelPlan{Description: filesync.Describe(planned)}
	read.refused = slices.ContainsFunc(findings, func(finding ir.Diagnostic) bool { return finding.Severity == ir.SeverityError })
	if read.refused {
		return statusRefused, read
	}
	err = filesync.ApplyOn(t.Context(), memory.opener(), refuseToCreate, planned)
	memory.cut = 0
	switch {
	case err == nil:
		return statusDone, read
	case errors.Is(err, errCut):
		return statusCut, read
	case errors.Is(err, filesync.ErrRootChanged):
		return statusMoved, read
	default:
		return statusFailed + ": " + err.Error(), read
	}
}

// refuseToCreate is the creator of a modelled root, which always stands.
func refuseToCreate(string) error { return errors.New("a modelled root always stands") }

// idealEnd returns what an uninterrupted run leaves that the document says
// it does not, read off the tree itself.
func idealEnd(memory *fakeMemoryVolume, held modelGeneration, planned modelPlan, root0 *fakeMemoryVolume, status string) []string {
	if status != statusDone {
		return nil
	}
	var wrong []string
	if _, err := memory.resolve(manifest.PendingName); err == nil {
		wrong = append(wrong, "a write journal left")
	}
	for _, actual := range slices.Sorted(maps.Keys(memory.entries)) {
		entry := memory.entries[actual]
		_, inRoot := root0.entries[actual]
		switch {
		case strings.HasPrefix(path.Base(actual), ".") && !inRoot:
			wrong = append(wrong, "a temporary file left "+actual)
		case entry.mode.IsDir() && len(memory.entriesIn(actual)) == 0 && !inRoot:
			wrong = append(wrong, "an empty directory left "+actual)
		}
	}
	for _, actual := range slices.Sorted(maps.Keys(root0.entries)) {
		if now := memory.entries[actual]; strings.Contains(entryText(root0.entries[actual]), "mine") && entryText(now) != entryText(root0.entries[actual]) {
			wrong = append(wrong, "an owner's file lost "+actual)
		}
	}
	wrong = append(wrong, notAsGenerated(memory, held, planned)...)
	return append(wrong, foldingAlike(memory, root0)...)
}

// notAsGenerated returns each generated path not standing as the generation
// holds it, and each path the manifest records that is neither held nor edited.
func notAsGenerated(memory *fakeMemoryVolume, held modelGeneration, planned modelPlan) []string {
	var wrong []string
	heldPaths := map[string]bool{}
	for _, entry := range held.files {
		heldPaths[entry.path] = true
		if slices.Contains(planned.Edited, entry.path) {
			continue
		}
		actual, err := memory.resolve(entry.path)
		switch {
		case err != nil || memory.entries[actual].mode.IsDir() || string(memory.entries[actual].content) != entry.content:
			wrong = append(wrong, entry.path+" is not what the generation holds")
		case actual != entry.path && (!memory.joins || pathfold.Decompose(actual) != pathfold.Decompose(entry.path)):
			wrong = append(wrong, "the manifest records a name the disk lacks: "+entry.path)
		}
	}
	for recordedPath := range recordedIn(memory.entries[manifest.FileName].content) {
		if !heldPaths[recordedPath] && !slices.Contains(planned.Edited, recordedPath) {
			wrong = append(wrong, "the manifest records "+recordedPath+", which is neither held nor kept")
		}
	}
	return wrong
}

// foldingAlike returns each directory holding two names that fold alike, one
// of them the run's: a pair the root held is its owner's.
func foldingAlike(memory *fakeMemoryVolume, root0 *fakeMemoryVolume) []string {
	directories := map[string]bool{"": true}
	for actual := range memory.entries {
		directories[parentOf(actual)] = true
	}
	var wrong []string
	for _, directory := range slices.Sorted(maps.Keys(directories)) {
		counts, made := map[string]int{}, map[string]bool{}
		for _, entryPath := range memory.entriesIn(directory) {
			folded := modelFold(path.Base(entryPath))
			counts[folded]++
			if _, inRoot := root0.entries[entryPath]; !inRoot {
				made[folded] = true
			}
		}
		for folded, count := range counts {
			if count > 1 && made[folded] {
				wrong = append(wrong, fmt.Sprintf("two names fold alike under %q", directory))
			}
		}
	}
	return wrong
}

// unheldLost returns each file of the root at a path no generation holds, in
// nor one that collides with it, and no manifest of the root records, that does
// not stand as it stood: never read, so never touched.
func unheldLost(memory *fakeMemoryVolume, root0 *fakeMemoryVolume, generations [3]modelGeneration) []string {
	held := map[string]bool{}
	for _, generated := range generations {
		for _, entry := range generated.files {
			held[modelFold(entry.path)] = true
		}
	}
	recorded := map[string]bool{}
	for _, name := range []string{manifest.FileName, manifest.PendingName} {
		for recordedPath := range recordedIn(root0.entries[name].content) {
			recorded[modelFold(recordedPath)] = true
		}
	}
	var wrong []string
	for _, actual := range slices.Sorted(maps.Keys(root0.entries)) {
		entry := root0.entries[actual]
		reserved := actual == manifest.FileName || actual == manifest.PendingName || actual == manifest.PendingTemporaryName
		if entry.mode.IsDir() || reserved || held[modelFold(actual)] || recorded[modelFold(actual)] {
			continue
		}
		if now, stands := memory.entries[actual]; !stands || entryText(now) != entryText(entry) {
			wrong = append(wrong, "an untracked file nobody holds is gone: "+actual)
		}
	}
	return wrong
}

// recordedIn returns the paths an encoded manifest or write journal records,
// whatever its schema or target.
func recordedIn(raw []byte) map[string]bool {
	var read struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
		FileDigests map[string][]string `json:"fileDigests"`
	}
	recorded := map[string]bool{}
	if json.Unmarshal(raw, &read) != nil {
		return recorded
	}
	for _, entry := range read.Files {
		recorded[entry.Path] = true
	}
	for recordedPath := range read.FileDigests {
		recorded[recordedPath] = true
	}
	return recorded
}

// modelPut puts entry into memory as the planning model does: each directory
// resolved on the way, made where none stands under its name.
func modelPut(memory *fakeMemoryVolume, entry modelFile) {
	var directory string
	segments := strings.Split(entry.path, "/")
	for _, segment := range segments[:len(segments)-1] {
		actual, ok := memory.child(directory, segment)
		if !ok {
			actual = join(directory, segment)
			memory.entries[actual] = memoryEntry{mode: fs.ModeDir}
		}
		directory = actual
	}
	name := segments[len(segments)-1]
	actual, ok := memory.child(directory, name)
	if !ok {
		actual = join(directory, name)
	}
	if entry.directory {
		memory.entries[actual] = memoryEntry{mode: fs.ModeDir}
		return
	}
	memory.entries[actual] = memoryEntry{content: []byte(entry.content)}
}

// entryText names an entry's content, or a directory.
func entryText(entry memoryEntry) string {
	if entry.mode.IsDir() {
		return "\x00directory"
	}
	return string(entry.content)
}

// statePair keys a tree beside its oracle.
func statePair(memory, oracle *fakeMemoryVolume) string {
	return memory.key() + "\x00\x00" + oracle.key()
}

// treeDifference names the entries two trees hold apart.
func treeDifference(one, other *fakeMemoryVolume) string {
	var differ []string
	for actual, entry := range one.entries {
		if theirs, ok := other.entries[actual]; !ok || entryText(theirs) != entryText(entry) {
			differ = append(differ, "+"+actual)
		}
	}
	for actual := range other.entries {
		if _, ok := one.entries[actual]; !ok {
			differ = append(differ, "-"+actual)
		}
	}
	slices.Sort(differ)
	return strings.Join(differ, " ")
}

// encodeModelManifests encodes the manifests and write journals the model's
// roots hold.
func encodeModelManifests(t *testing.T) encodings {
	t.Helper()
	encode := func(recorded manifest.Manifest) string {
		raw, err := manifest.Encode(recorded)
		require.NoError(t, err)
		return string(raw)
	}
	encodeJournal := func(journal manifest.WriteJournal) string {
		raw, err := manifest.EncodeJournal(journal)
		require.NoError(t, err)
		return string(raw)
	}
	modelInputs := func(label string) manifest.Inputs {
		return manifest.Inputs{DocumentDigest: label, PlanDigest: "plan", MorphicBuild: "emitter", ConfigDigest: "config"}
	}
	nine := digestOf(marked("9"))
	return encodings{
		foreignPending: encodeJournal(manifest.WriteJournal{SchemaVersion: manifest.SchemaVersion, Target: "kotlin",
			FileDigests: map[string][]string{"k/a.kt": {digestOf(marked("k"))}}}),
		foreignManifest: encode(manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Target: "kotlin", OptionsVersion: 1, Inputs: modelInputs("k"),
			Files: []manifest.File{{Path: "k/a.kt", Digest: digestOf(marked("k"))}}}),
		ownPending: encodeJournal(manifest.WriteJournal{SchemaVersion: manifest.SchemaVersion, Target: string(testTarget),
			FileDigests: map[string][]string{"p/q/left.go": {nine}, "p/r/gone.go": {nine}}}),
		newer: `{"schemaVersion":2,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"n","planDigest":"plan","morphicBuild":"emitter","configDigest":"config"}}`,
		recording: func(recordedPath string) string {
			return encode(manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Target: string(testTarget), OptionsVersion: 1, Inputs: modelInputs("0"),
				Files: []manifest.File{{Path: recordedPath, Digest: digestOf(marked("0"))}}})
		},
	}
}
