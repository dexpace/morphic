// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// TestReconcile_RefusesARootHoldingNoManifestOfItsTarget holds each manifest
// and write journal a root holds that is not this target's, or not one at all,
// to its error finding, and to a plan holding nothing.
func TestReconcile_RefusesARootHoldingNoManifestOfItsTarget(t *testing.T) {
	t.Parallel()
	foreign := func(t *testing.T) string {
		t.Helper()
		raw, err := manifest.Encode(manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Target: "kotlin", OptionsVersion: 1, Inputs: inputs})
		require.NoError(t, err)
		return string(raw)
	}
	longName := `{"schemaVersion": 1, "` + strings.Repeat("x", 1<<20) + `": 1}`
	for _, tc := range []struct {
		root func(t *testing.T, memory *fakeMemoryVolume)
		name string
		want []string
	}{
		{name: "another target's manifest", want: []string{filesync.CodeManifestTargetMismatch + " " + manifest.FileName},
			root: func(t *testing.T, memory *fakeMemoryVolume) { t.Helper(); memory.put(manifest.FileName, foreign(t)) }},
		{name: "another target's write journal alone", want: []string{filesync.CodeManifestTargetMismatch + " " + manifest.PendingName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put(manifest.PendingName, `{"schemaVersion":1,"target":"kotlin"}`)
			}},
		{name: "a newer manifest and a newer write journal",
			want: []string{filesync.CodeManifestUnsupportedVersion + " " + manifest.FileName, filesync.CodeManifestUnsupportedVersion + " " + manifest.PendingName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put(manifest.FileName, `{"schemaVersion":2,"whatever":true}`).put(manifest.PendingName, `{"schemaVersion":9}`)
			}},
		{name: "bytes that are no manifest", want: []string{filesync.CodeManifestInvalid + " " + manifest.FileName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.put(manifest.FileName, "not json") }},
		{name: "a directory at the manifest's name and a symlink at the write journal's",
			want: []string{filesync.CodeManifestInvalid + " " + manifest.FileName, filesync.CodeManifestInvalid + " " + manifest.PendingName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.directory(manifest.FileName)
				memory.symlink(manifest.PendingName)
			}},
		{name: "a directory at the write journal's temporary name",
			want: []string{filesync.CodeManifestInvalid + " " + manifest.PendingTemporaryName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.directory(manifest.PendingTemporaryName) }},
		{name: "a symlink at the write journal's temporary name",
			want: []string{filesync.CodeManifestInvalid + " " + manifest.PendingTemporaryName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.symlink(manifest.PendingTemporaryName) }},
		{name: "a manifest past the bound", want: []string{filesync.CodeManifestInvalid + " " + manifest.FileName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put(manifest.FileName, strings.Repeat(" ", filesync.MaxManifestBytes)+"{}")
			}},
		{name: "a manifest whose error is a megabyte long", want: []string{filesync.CodeManifestInvalid + " " + manifest.FileName},
			root: func(_ *testing.T, memory *fakeMemoryVolume) { memory.put(manifest.FileName, longName) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			tc.root(t, memory)
			memory.put("a.go", "mine")
			described, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1"}))
			assert.Equal(t, tc.want, placed(findings))
			for _, finding := range findings {
				assert.Equal(t, ir.SeverityError, finding.Severity)
				assert.Equal(t, ir.NoSource, finding.Provenance.Source)
				assert.Less(t, len(finding.Message), 5<<10, "the message is quoted on one bounded line")
			}
			assert.True(t, described.NoOp)
			assert.Empty(t, described.Writes)
			assert.Nil(t, described.Manifest)
		})
	}
}

// TestReconcile_RefusesWhatItsCallerMustNotHandIt holds Reconcile to refusing a
// nil or done context, a relative or uncleaned root, a generation naming no
// target and inputs with an empty field, before it reads anything.
func TestReconcile_RefusesWhatItsCallerMustNotHandIt(t *testing.T) {
	t.Parallel()
	done, cancel := context.WithCancel(t.Context())
	cancel()
	contexts := map[string]context.Context{"nil": nil, "done": done, "": t.Context()}
	held := generationHolding(map[string]string{"a.go": "1"})
	for _, tc := range []struct {
		held     emitters.TargetOutput
		inputs   manifest.Inputs
		name     string
		context  string
		root     string
		contains string
	}{
		{name: "nil context", context: "nil", root: testRoot, held: held, inputs: inputs, contains: "nil context"},
		{name: "done context", context: "done", root: testRoot, held: held, inputs: inputs, contains: "canceled"},
		{name: "relative root", root: "sdk", held: held, inputs: inputs, contains: "not absolute"},
		{name: "root with parent segment", root: "/a/../sdk", held: held, inputs: inputs, contains: "not clean"},
		{name: "root with trailing slash", root: "/sdk/", held: held, inputs: inputs, contains: "not clean"},
		{name: "root with dot segment", root: "/a/./sdk", held: held, inputs: inputs, contains: "not clean"},
		{name: "root with repeated slash", root: "/a//sdk", held: held, inputs: inputs, contains: "not clean"},
		{name: "no target", root: testRoot, held: emitters.TargetOutput{}, inputs: inputs, contains: `plan "" under "/sdk": target key: segment "" is empty`},
		{name: "no document digest", root: testRoot, held: held,
			inputs: manifest.Inputs{PlanDigest: "p", MorphicBuild: "e", ConfigDigest: "c"}, contains: "inputs.documentDigest is empty"},
		{name: "no plan digest", root: testRoot, held: held,
			inputs: manifest.Inputs{DocumentDigest: "d", MorphicBuild: "e", ConfigDigest: "c"}, contains: "inputs.planDigest is empty"},
		{name: "no emitter", root: testRoot, held: held,
			inputs: manifest.Inputs{DocumentDigest: "d", PlanDigest: "p", ConfigDigest: "c"}, contains: "inputs.morphicBuild is empty"},
		{name: "no configuration digest", root: testRoot, held: held,
			inputs: manifest.Inputs{DocumentDigest: "d", PlanDigest: "p", MorphicBuild: "e"}, contains: "inputs.configDigest is empty"},
		{name: "two artifacts at one path", root: testRoot, inputs: inputs, held: handBuilt(
			emitters.Artifact{Path: "a.go", Content: []byte("one"), Header: emitters.HeaderNone},
			emitters.Artifact{Path: "a.go", Content: []byte("two"), Header: emitters.HeaderNone},
		), contains: "already there"},
		{name: "an artifact beneath another", root: testRoot, inputs: inputs, held: handBuilt(
			emitters.Artifact{Path: "a", Content: []byte("one"), Header: emitters.HeaderNone},
			emitters.Artifact{Path: "a/b.go", Content: []byte("two"), Header: emitters.HeaderNone},
		), contains: "where a directory must pass"},
		{name: "no artifact and no reason", root: testRoot, inputs: inputs, held: handBuilt(), contains: "no artifact was written, and neither"},
		{name: "a header not where it says", root: testRoot, inputs: inputs, held: handBuilt(
			emitters.Artifact{Path: "a.go", Content: []byte("no marker"), Header: emitters.HeaderFirstLine},
		), contains: "a.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			_, findings, err := filesync.ReconcileOn(contexts[tc.context], memory.opener(), tc.root, tc.held, tc.inputs)
			require.ErrorContains(t, err, tc.contains)
			assert.Nil(t, findings)
			assert.Empty(t, memory.calls, "nothing was read")
		})
	}
	t.Run("oversized input with control characters is not echoed", func(t *testing.T) {
		t.Parallel()
		memory := newFakeMemoryVolume(false)
		noisy := strings.Repeat("A", 200) + "\x1b[2J\ninjected"
		_, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, manifest.Inputs{
			DocumentDigest: noisy, MorphicBuild: "e", ConfigDigest: "c",
		})
		require.EqualError(t, err, `plan "go" under "/sdk": inputs.planDigest is empty`)
		assert.NotContains(t, err.Error(), "AAAA")
		assert.NotContains(t, err.Error(), "\x1b")
		assert.NotContains(t, err.Error(), "\n")
		assert.NotContains(t, err.Error(), "injected")
		assert.Nil(t, findings)
		assert.Empty(t, memory.calls, "nothing was read")
	})
}

// faultRoot returns a root that makes planning call every method of its volume:
// the manifest, the write journal and its temporary file, a file held, one
// dropped and two at colliding paths of a generated path, one of which a
// tracked path resolves to, and one named as a temporary file but for case.
func faultRoot(t *testing.T, joins bool) *fakeMemoryVolume {
	t.Helper()
	memory := newFakeMemoryVolume(joins)
	rootTracking(map[string]string{"models/a.go": marked("1"), "Readme.md": marked("1")},
		map[string]string{"models/a.go": marked("1"), "Readme.md": marked("1"), "Models/b.go": marked("0"), "Docs/x.go": marked("0")})(t, memory)
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{"models/a.go": {marked("1")}}))
	memory.put(manifest.PendingTemporaryName, "{").put("Docs/.Morphic.Tmp", "mine")
	return memory
}

// TestReconcile_ReportsEachFailureOfTheDisk fails each call planning makes of its
// volume in turn, every call of every method a plan over faultRoot makes,
// and holds each to a Go error wrapping the failure, with no plan, and every
// file it opened closed.
func TestReconcile_ReportsEachFailureOfTheDisk(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"models/a.go": "2", "README.md": "1", "docs/x.go": "1"})
	for _, kind := range volumes {
		clean := faultRoot(t, kind.joins)
		_, _, err := filesync.ReconcileOn(t.Context(), clean.opener(), testRoot, held, inputs)
		require.NoError(t, err)
		assert.Equal(t, clean.calls["Open"], clean.calls["FileClose"], "%s: each file opened is closed", kind.name)
		for _, method := range []string{"Lstat", "ReadDir", "Open", "Read", "FileClose", "Close"} {
			require.Positive(t, clean.calls[method], "%s: planning calls %s", kind.name, method)
			for call := 1; call <= clean.calls[method]; call++ {
				memory := faultRoot(t, kind.joins)
				memory.fail[method] = call
				planned, findings, planErr := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
				require.ErrorIs(t, planErr, errInjected, "%s: %s call %d", kind.name, method, call)
				assert.Contains(t, planErr.Error(), testRoot)
				if method != "Open" {
					assert.Equal(t, memory.calls["Open"], memory.calls["FileClose"], "%s: %s call %d", kind.name, method, call)
				}
				assert.Nil(t, findings)
				assert.Equal(t, filesync.Description{Observed: map[string]filesync.Observation{}}, filesync.Describe(planned))
			}
		}
	}
}

// TestReconcile_ReportsFileNameOnCloseError holds close-only errors from both a
// regular file (digestOf) and a manifest file (readBounded) to naming the file
// read while preserving errors.Is on the underlying close failure.
func TestReconcile_ReportsFileNameOnCloseError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		setup func(t *testing.T, memory *fakeMemoryVolume)
		name  string
		want  string
	}{
		{
			name: "regular file",
			setup: func(_ *testing.T, memory *fakeMemoryVolume) {
				memory.put("a.go", marked("1"))
			},
			want: `read "a.go":`,
		},
		{
			name: "manifest file",
			setup: func(t *testing.T, memory *fakeMemoryVolume) {
				t.Helper()
				memory.put(manifest.FileName, manifestOf(t, map[string]string{"a.go": marked("1")}))
				memory.put("a.go", marked("1"))
			},
			want: fmt.Sprintf("read %q:", manifest.FileName),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			tc.setup(t, memory)
			memory.fail["FileClose"] = 1
			_, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "2"}), inputs)
			require.ErrorIs(t, err, errInjected)
			assert.ErrorContains(t, err, tc.want)
			assert.Nil(t, findings)
			assert.Equal(t, 1, memory.calls["FileClose"])
		})
	}
}

// TestReconcile_StopsWhenItsContextIsDone cancels the context at each check
// planning makes of it, and holds each to context.Canceled and no plan.
func TestReconcile_StopsWhenItsContextIsDone(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"models/a.go": "2", "README.md": "1"})
	counted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 20}
	_, _, err := filesync.ReconcileOn(counted, faultRoot(t, true).opener(), testRoot, held, inputs)
	require.NoError(t, err)
	require.Greater(t, counted.Calls, 2)
	for left := range counted.Calls {
		cancelled := &ctxtest.Countdown{Context: t.Context(), Left: left}
		_, findings, planErr := filesync.ReconcileOn(cancelled, faultRoot(t, true).opener(), testRoot, held, inputs)
		require.ErrorIs(t, planErr, context.Canceled, "cancelled after %d checks", left)
		assert.True(t, strings.HasPrefix(planErr.Error(), `plan "go" under "/sdk": `), "cancelled after %d checks: %v", left, planErr)
		assert.Nil(t, findings)
	}
}

// stubDoneOnceReconciled is a context that is done only on the second ask from
// Changeset.reconcile, which runs once reconciliation has run: every read and
// the check after decodeReservedFiles found the context live, so a plan
// reconciliation took long over is stopped by that ask alone.
type stubDoneOnceReconciled struct {
	reconcileChecks int
}

func (*stubDoneOnceReconciled) Deadline() (time.Time, bool) { return time.Time{}, false }

func (*stubDoneOnceReconciled) Done() <-chan struct{} { return nil }

func (*stubDoneOnceReconciled) Value(any) any { return nil }

func (s *stubDoneOnceReconciled) Err() error {
	if programCounter, _, _, ok := runtime.Caller(1); ok && strings.HasSuffix(runtime.FuncForPC(programCounter).Name(), ".Changeset.reconcile") {
		s.reconcileChecks++
		if s.reconcileChecks == 2 {
			return context.Canceled
		}
	}
	return nil
}

func TestReconcile_StopsAtACancelMetWhileReconciling(t *testing.T) {
	t.Parallel()
	held := generationHolding(map[string]string{"models/a.go": "2", "README.md": "1"})
	memory := faultRoot(t, true)
	_, findings, err := filesync.ReconcileOn(&stubDoneOnceReconciled{}, memory.opener(), testRoot, held, inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, findings)
	assert.Positive(t, memory.calls["ReadDir"], "readTree ran before the check after reconciling stopped the plan")
}

// stubAnswersElsewhere is a memory volume whose answer to a name it does not
// list is no entry its listing holds, as a root changing while it is read
// answers.
type stubAnswersElsewhere struct{ *fakeMemoryVolume }

func (stubAnswersElsewhere) SameFile(fs.FileInfo, fs.FileInfo) bool { return false }

func TestReconcile_RefusesAnAnswerItsListingDoesNotHold(t *testing.T) {
	t.Parallel()
	memory := newFakeMemoryVolume(true).put("Models/a.go", marked("1"))
	open := func(string) (filesync.Volume, error) { return stubAnswersElsewhere{memory}, nil }
	_, _, err := filesync.ReconcileOn(t.Context(), open, testRoot, generationHolding(map[string]string{"models/a.go": "1"}), inputs)
	require.ErrorContains(t, err, "does not list")
}

// TestReconcile_RefusesAGenerationItCannotRecord holds a generation the contract
// would have refused, two paths folding alike, a path no manifest may record,
// a configuration of no version or in no canonical form and a key no registry
// holds, to a Go error.
func TestReconcile_RefusesAGenerationItCannotRecord(t *testing.T) {
	t.Parallel()
	unversioned, uncanonical, misnamed := generationHolding(map[string]string{"a.go": "1"}), generationHolding(map[string]string{"a.go": "1"}), generationHolding(map[string]string{"a.go": "1"})
	unversioned.Configuration.Version, uncanonical.Configuration.Canonical, misnamed.Target = 0, "{ }", "../x"
	for _, tc := range []struct {
		held     emitters.TargetOutput
		name     string
		contains string
	}{
		{name: "two paths folding alike", held: generationHolding(map[string]string{"a.go": "1", "A.go": "1"}), contains: "already there"},
		{name: "a path above the root", held: generationHolding(map[string]string{"../a.go": "1"}), contains: "climbs above"},
		{name: "no options version", held: unversioned, contains: "configuration version 0 is below 1"},
		{name: "options in no canonical form", held: uncanonical, contains: "differs from its canonical form"},
		{name: "a target key no registry holds", held: misnamed, contains: `plan "../x" under "/sdk": target key: segment ".." holds "."`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			_, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, tc.held, inputs)
			require.ErrorContains(t, err, tc.contains)
			assert.Empty(t, memory.calls, "refused before anything is read")
		})
	}
}

// TestReconcile_HoldsAPathToTheWalksDepth plans a file where a chain of
// directories a prune empties stands, its tracked path as deep as a walk reads
// and one segment past it, and a generated path past it: no walk goes deeper
// than a path, and a path past the bound is refused before any read.
func TestReconcile_HoldsAPathToTheWalksDepth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		segments int
		refused  bool
	}{{segments: filesync.MaxWalkDepth}, {segments: filesync.MaxWalkDepth + 1, refused: true}} {
		t.Run(fmt.Sprint(tc.segments), func(t *testing.T) {
			t.Parallel()
			deep := strings.Repeat("d/", tc.segments-1) + "x.go"
			memory := newFakeMemoryVolume(false)
			rootTracking(map[string]string{deep: marked("1")}, map[string]string{deep: marked("1")})(t, memory)
			planned, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"d": "1"}), inputs)
			if tc.refused {
				require.ErrorIs(t, err, filesync.ErrPastBounds)
				assert.Equal(t, 0, memory.calls["ReadDir"], "refused before any listing is read")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"d"}, writtenPaths(filesync.Describe(planned)))
		})
	}

	held := generationHolding(map[string]string{strings.Repeat("h/", filesync.MaxWalkDepth) + "x.go": "1"})
	_, _, err := filesync.ReconcileOn(t.Context(), newFakeMemoryVolume(false).opener(), testRoot, held, inputs)
	require.ErrorIs(t, err, filesync.ErrPastBounds, "a generated path past the bound")
}

// TestReconcile_RefusesARecordPlanningCouldNotReadBack holds a plan whose
// manifest, or whose write journal, recording what the root's two do together,
// would pass the bytes planning reads of one to a Go error past planning's
// bounds, with nothing to write, so no run leaves a root the next cannot plan.
func TestReconcile_RefusesARecordPlanningCouldNotReadBack(t *testing.T) {
	t.Parallel()
	long := inputs
	long.DocumentDigest = strings.Repeat("d", filesync.MaxManifestBytes)
	planned, findings, err := filesync.ReconcileOn(t.Context(), newFakeMemoryVolume(false).opener(), testRoot,
		generationHolding(map[string]string{"a.go": "1"}), long)
	require.ErrorIs(t, err, filesync.ErrPastBounds)
	assert.ErrorContains(t, err, `plan "go" under "/sdk": morphic.manifest.json would hold `)
	assert.Nil(t, findings)
	assert.Empty(t, filesync.Describe(planned).Writes)

	half := func(name string) string { return strings.Repeat(name, filesync.MaxManifestBytes/2) }
	memory := newFakeMemoryVolume(false).put(manifest.FileName, manifestOf(t, map[string]string{half("a"): "1"}))
	memory.put(manifest.PendingName, pendingOf(t, map[string][]string{half("b"): {"1"}}))
	_, _, err = filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.ErrorIs(t, err, filesync.ErrPastBounds)
	assert.ErrorContains(t, err, `plan "go" under "/sdk": morphic.manifest.pending.json would hold `)
}

// TestReconcile_NamesTheFirstOfThePathsPastTheWalksDepth holds the path a plan is
// refused for to the first in byte order of those too deep, on every run.
func TestReconcile_NamesTheFirstOfThePathsPastTheWalksDepth(t *testing.T) {
	t.Parallel()
	tracked := make(map[string]string)
	for _, name := range []string{"a", "b", "c", "d"} {
		tracked[strings.Repeat("d/", filesync.MaxWalkDepth)+name] = marked("1")
	}
	memory := newFakeMemoryVolume(false)
	rootTracking(tracked, nil)(t, memory)
	for range 32 {
		_, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(nil), inputs)
		require.ErrorContains(t, err, `/d/a" is 1025 segments deep`)
	}
}

// TestReconcile_ReportsAListingPastItsBound holds a listing the volume refuses as
// past its bound to a Go error wrapping ErrPastBounds.
func TestReconcile_ReportsAListingPastItsBound(t *testing.T) {
	t.Parallel()
	_, _, err := filesync.ReconcileOn(t.Context(), func(string) (filesync.Volume, error) {
		return stubPastBounds{newFakeMemoryVolume(false)}, nil
	}, testRoot, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.ErrorIs(t, err, filesync.ErrPastBounds)
	assert.Contains(t, err.Error(), fmt.Sprint(filesync.MaxListedEntries))
}

// stubPastBounds is a memory volume holding more than any bound in each
// directory.
type stubPastBounds struct{ *fakeMemoryVolume }

func (stubPastBounds) ReadDir(_ context.Context, name string, limit int) ([]fs.DirEntry, error) {
	return nil, fmt.Errorf("%q holds more than %d entries: %w", name, limit, filesync.ErrPastBounds)
}

// TestReconcile_LeavesTheRootOfAGenerationAnErrorStoppedShort holds a
// generation that reports an error and holds no artifact to leaving its root as
// it was, unread: under a threshold or a triage rule that lets the run go on, a
// plan of nothing would prune the whole SDK, though an error stopping emission
// says nothing of what the SDK holds. One that reports a warning in its place
// empties the root, and one that holds an artifact beside its error is planned
// as any other.
func TestReconcile_LeavesTheRootOfAGenerationAnErrorStoppedShort(t *testing.T) {
	t.Parallel()
	tracked := map[string]string{"a.go": marked("1"), "models/b.go": marked("1")}
	failing := func(files map[string]string) emitters.TargetOutput {
		held := generationHolding(files)
		held.Diagnostics = []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError, "emitters/go/x", "the formatter failed", ir.Provenance{Source: ir.NoSource})}
		return held
	}
	for _, tc := range []struct {
		name           string
		held           emitters.TargetOutput
		refused        bool
		writes, prunes []string
	}{
		{name: "an error and no artifact", held: failing(nil), refused: true},
		{name: "a warning and no artifact", held: generationHolding(nil), prunes: []string{"a.go", "models/b.go"}},
		{name: "an error beside an artifact", held: failing(map[string]string{"a.go": "2"}),
			writes: []string{"a.go"}, prunes: []string{"models/b.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			memory := newFakeMemoryVolume(false)
			rootTracking(tracked, tracked)(t, memory)
			before := memory.key()
			planned, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, tc.held, inputs)
			require.NoError(t, err)
			assert.Empty(t, findings, "the target's own finding says why")
			assert.Equal(t, tc.refused, planned.Blocked())
			assert.ElementsMatch(t, tc.writes, planned.WritePaths())
			assert.ElementsMatch(t, tc.prunes, planned.PrunePaths())
			assert.Equal(t, testRoot, planned.Root())
			assert.Equal(t, testTarget, planned.Target())
			require.NoError(t, applyOn(t.Context(), memory, planned))
			assert.Equal(t, tc.refused, memory.key() == before, "the root is left as it was")
			if tc.refused {
				assert.Empty(t, memory.calls, "nothing was read")
			}
		})
	}
}

// errOpen is what an opener failing to open the root returns.
var errOpen = errors.New("open root: permission denied")

func TestReconcile_ReportsARootItCannotOpen(t *testing.T) {
	t.Parallel()
	_, _, err := filesync.ReconcileOn(t.Context(), func(string) (filesync.Volume, error) { return nil, errOpen },
		testRoot, generationHolding(nil), inputs)
	require.ErrorIs(t, err, errOpen)
}

func TestReconcile_ReadsARootNotYetMadeAsEmpty(t *testing.T) {
	t.Parallel()
	planned, findings, err := filesync.ReconcileOn(t.Context(), func(string) (filesync.Volume, error) {
		return nil, &fs.PathError{Op: "openat", Path: testRoot, Err: fs.ErrNotExist}
	}, testRoot, generationHolding(map[string]string{"a/b.go": "1"}), inputs)
	require.NoError(t, err)
	described := filesync.Describe(planned)
	assert.False(t, described.RootExists)
	assert.Equal(t, []string{"a/b.go"}, writtenPaths(described))
	assert.Equal(t, []string{filesync.CodeManifestAbsent}, placed(findings))
	assert.Equal(t, filesync.Observation{Kind: "none"}, described.Observed[manifest.FileName])
}

// TestReconcile_ReadsAManifestUpToItsBound holds the 64 MiB a plan reads of a
// manifest at its edge: one of exactly that size is read, and one a byte
// longer refused as holding more.
func TestReconcile_ReadsAManifestUpToItsBound(t *testing.T) {
	t.Parallel()
	encoded := strings.TrimRight(manifestOf(t, map[string]string{"a.go": marked("1")}), "\n")
	padded := encoded[:len(encoded)-1] + strings.Repeat(" ", filesync.MaxManifestBytes-len(encoded)) + "}"
	require.Len(t, padded, filesync.MaxManifestBytes)
	for _, tc := range []struct {
		raw     string
		refused bool
	}{{raw: padded}, {raw: padded + " ", refused: true}} {
		memory := newFakeMemoryVolume(false).put(manifest.FileName, tc.raw).put("a.go", marked("1"))
		described, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1"}))
		if !tc.refused {
			assert.Empty(t, findings, "a manifest of exactly the bound is read")
			assert.Empty(t, described.Writes)
			continue
		}
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "it holds more than 64 MiB")
	}
}

// TestReconcile_NamesWhatStandsAtAReservedName holds the refusal of a reserved
// name to saying what is there: another target's manifest, and what each needs, or
// a newer Morphic's, neither of which its owner is told to move away; a directory;
// or anything else but a file, a symlink or a device, as neither a regular file
// nor a directory.
func TestReconcile_NamesWhatStandsAtAReservedName(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		root  func(memory *fakeMemoryVolume)
		says  string
		whole bool
	}{
		"another target's write journal": {root: func(memory *fakeMemoryVolume) {
			memory.put(manifest.PendingName, `{"schemaVersion":1,"target":"kotlin"}`)
		},
			says: `"morphic.manifest.pending.json" under the output root "/sdk" is target "kotlin"'s, not "go"'s, and each target needs an output root of its own`, whole: true},
		"a newer Morphic's manifest": {root: func(memory *fakeMemoryVolume) { memory.put(manifest.FileName, `{"schemaVersion":2,"target":"go"}`) },
			says: `"morphic.manifest.json" under the output root "/sdk" was written by a newer Morphic, of a manifest schema past 1`, whole: true},
		"a newer Morphic's write journal": {root: func(memory *fakeMemoryVolume) {
			memory.put(manifest.PendingName, `{"schemaVersion":2,"target":"go"}`)
		},
			says: `"morphic.manifest.pending.json" under the output root "/sdk" was written by a newer Morphic, of a write journal schema past 1`, whole: true},
		"a file that is no manifest":      {root: func(memory *fakeMemoryVolume) { memory.put(manifest.FileName, `{}`) }, says: "is no manifest: decode manifest: "},
		"a file that is no write journal": {root: func(memory *fakeMemoryVolume) { memory.put(manifest.PendingName, `{}`) }, says: "is no write journal: decode write journal: "},
		"a directory":                     {root: func(memory *fakeMemoryVolume) { memory.directory(manifest.FileName) }, says: "it is a directory"},
		"a symlink":                       {root: func(memory *fakeMemoryVolume) { memory.symlink(manifest.PendingName) }, says: "it is neither a regular file nor a directory"},
	} {
		memory := newFakeMemoryVolume(false)
		tc.root(memory)
		_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1"}))
		require.Len(t, findings, 1, name)
		if tc.whole {
			assert.Equal(t, tc.says+", so nothing is written to the root", findings[0].Message, name)
		}
		assert.Contains(t, findings[0].Message, tc.says, name)
	}
}

// The remedies for something unreadable at a reserved name.
const (
	manifestRemedy = "put back the manifest the last run wrote, or, with none to put back, copy out each file edited under this root and then " +
		"move this away: the next run can rewrite or remove such a file, as nothing tells it from the target's own"
	pendingRemedy = "unless a run is writing there now, copy out each file edited under this root and then " +
		"move this away: the next run can rewrite or remove such a file, as nothing tells it from the target's own"
	temporaryRemedy = "move it away: a run writes its manifest and its write journal through that name"
)

// TestReconcile_SaysWhatToDoAboutAnUnreadableManifest holds the refusal of what
// cannot be read at a reserved name, whatever it is, to saying what to do about
// it.
func TestReconcile_SaysWhatToDoAboutAnUnreadableManifest(t *testing.T) {
	t.Parallel()
	for reserved, remedy := range map[string]string{
		manifest.FileName: manifestRemedy, manifest.PendingName: pendingRemedy, manifest.PendingTemporaryName: temporaryRemedy,
	} {
		for what, put := range map[string]func(memory *fakeMemoryVolume){
			"no JSON":     func(memory *fakeMemoryVolume) { memory.put(reserved, `{"sche`) },
			"a directory": func(memory *fakeMemoryVolume) { memory.directory(reserved) },
			"a symlink":   func(memory *fakeMemoryVolume) { memory.symlink(reserved) },
		} {
			if reserved == manifest.PendingTemporaryName && what == "no JSON" {
				continue // A file there is what an interrupted write left, and draws nothing.
			}
			memory := newFakeMemoryVolume(false)
			put(memory)
			_, findings := reconcileOn(t, memory, generationHolding(map[string]string{"a.go": "1"}))
			require.Equal(t, []string{filesync.CodeManifestInvalid + " " + reserved}, placed(findings))
			assert.Truef(t, strings.HasSuffix(findings[0].Message, ", so nothing is written to the root; "+remedy), "%s: %s", what, findings[0].Message)
		}
	}
}

// editedRoot returns a root two generations were written to, the second cut once
// it wrote two files more where cut is set, and what its owner has edited since:
// a file each generation wrote, one the next renames in letter case, each kept
// under its marker, and one that can hold none.
func editedRoot(t *testing.T, cut bool) (memory *fakeMemoryVolume, edited map[string]string) {
	t.Helper()
	memory = newFakeMemoryVolume(false).put("notes.txt", "mine")
	first := map[string]string{"dropped.go": "1", "edited.go": "1", "same.go": "1", "Setup.kt": "1", "plain.json": "1"}
	planned, _, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(first, "plain.json"), inputs)
	require.NoError(t, err)
	require.NoError(t, applyOn(t.Context(), memory, planned))
	first["added.go"], first["added-edited.go"] = "1", "1"
	planned, _, err = filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, generationHolding(first, "plain.json"), inputs)
	require.NoError(t, err)
	if cut {
		// The write journal and each file is a temporary file and a rename.
		memory.operations, memory.cut = 0, 6
		require.ErrorIs(t, applyOn(t.Context(), memory, planned), errCut)
		memory.cut = 0
	} else {
		require.NoError(t, applyOn(t.Context(), memory, planned))
	}
	edited = map[string]string{
		"edited.go": editedUnderItsMarker, "Setup.kt": editedUnderItsMarker, "added-edited.go": editedUnderItsMarker, "plain.json": "mine",
	}
	for editedPath, content := range edited {
		require.Contains(t, memory.entries, editedPath)
		memory.put(editedPath, content)
	}
	return memory, edited
}

// TestApply_RewritesAnEditOnlyWhereARemedySaysItCan follows each remedy over a
// root holding every kind of file its owner can have edited, moving away what
// the next run then names, and holds that run to losing no edit unnamed but where
// the remedy has it copied out first, and to losing one there.
func TestApply_RewritesAnEditOnlyWhereARemedySaysItCan(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		reserved string
		cut      bool
		putBack  bool
		lost     []string
	}{
		"the manifest moved away":                        {reserved: manifest.FileName, lost: []string{"Setup.kt", "added-edited.go", "edited.go"}},
		"the manifest put back":                          {reserved: manifest.FileName, putBack: true},
		"the manifest moved away beside a write journal": {reserved: manifest.FileName, cut: true},
		"the write journal moved away beside a manifest": {reserved: manifest.PendingName, cut: true, lost: []string{"added-edited.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			memory, edited := editedRoot(t, tc.cut)
			lastWritten := memory.entries[tc.reserved]
			held := generationHolding(map[string]string{
				"edited.go": "3", "same.go": "3", "SetUp.kt": "3", "plain.json": "3", "added.go": "3", "added-edited.go": "3",
			}, "plain.json")
			memory.put(tc.reserved, `{"sche`)
			_, findings := reconcileOn(t, memory, held)
			require.Equal(t, []string{filesync.CodeManifestInvalid + " " + tc.reserved}, placed(findings))

			delete(memory.entries, tc.reserved)
			if tc.putBack {
				memory.entries[tc.reserved] = lastWritten
			}
			planned, findings, err := filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
			require.NoError(t, err)
			for _, finding := range findings {
				if finding.Severity == ir.SeverityError {
					named := blockingPathOf(t, finding)
					delete(memory.entries, named)
					delete(edited, named)
				}
			}
			if planned.Blocked() {
				planned, _, err = filesync.ReconcileOn(t.Context(), memory.opener(), testRoot, held, inputs)
				require.NoError(t, err)
			}
			require.False(t, planned.Blocked())
			require.NoError(t, applyOn(t.Context(), memory, planned))
			var lost []string
			for editedPath, content := range edited {
				if string(memory.entries[editedPath].content) != content {
					lost = append(lost, editedPath)
				}
			}
			slices.Sort(lost)
			assert.Equal(t, tc.lost, lost)
			assert.Equal(t, "mine", string(memory.entries["notes.txt"].content))
		})
	}
}

// handBuilt returns a generation built by hand rather than by
// ConfiguredTarget.Generate,
// holding artifacts as given.
func handBuilt(held ...emitters.Artifact) emitters.TargetOutput {
	return emitters.TargetOutput{Target: "go", Configuration: emitters.Configuration{Version: 1, Canonical: "{}"},
		Artifacts: held}
}
