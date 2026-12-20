// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/internal/ctxtest"
)

// plannedOver plans held over v, failing t on a Go error.
func plannedOver(t *testing.T, v *memoryVolume, held map[string]string) artifacts.Planned {
	t.Helper()
	plan, _, err := artifacts.PlanOn(context.Background(), v.opener(), root, generation(held), inputs)
	require.NoError(t, err)
	return plan
}

// applyOn applies plan over v.
func applyOn(ctx context.Context, v *memoryVolume, plan artifacts.Planned) error {
	return artifacts.ApplyOn(ctx, v.opener(), refuseToCreate, plan)
}

// busyRoot is a root whose next plan takes every step: a pending manifest's
// temporary file left, a file to prune two deep, a dropped path holding an
// empty directory, an empty directory at a path the generation writes, and a
// write into a directory not made yet.
func busyRoot(t *testing.T) *memoryVolume {
	t.Helper()
	v := newMemoryVolume(false)
	v.put(manifest.FileName, manifestOf(t, map[string]string{
		"old/deep/gone.go": marked("0"), "kept.go": marked("0"), "dropped/x.go": marked("0"),
	}))
	v.put(manifest.PendingTemporaryName, `{"sche`)
	v.put("old/deep/gone.go", marked("0"))
	v.put("kept.go", marked("0"))
	v.directory("dropped/x.go")
	v.directory("docs")
	return v
}

// busyGeneration is what busyRoot's plan writes.
func busyGeneration() map[string]string {
	return map[string]string{"kept.go": "1", "docs": "2", "new/deeper/a.go": "3"}
}

func TestApply_CarriesOutEveryStep(t *testing.T) {
	t.Parallel()
	v := busyRoot(t)
	require.NoError(t, applyOn(context.Background(), v, plannedOver(t, v, busyGeneration())))

	want := map[string]string{
		manifest.FileName: "", "kept.go": marked("1"), "docs": marked("2"), "new": "", "new/deeper": "",
		"new/deeper/a.go": marked("3"),
	}
	got := map[string]string{}
	for actual, entry := range v.entries {
		got[actual] = string(entry.content)
		if actual == manifest.FileName {
			got[actual] = ""
		}
	}
	assert.Equal(t, want, got, "pruned and removed what the plan drops, wrote what it holds, left no record")
	assert.Equal(t, digestOf(marked("3")), manifestFiles(t, v.entries[manifest.FileName].content)["new/deeper/a.go"])

	again := plannedOver(t, v, busyGeneration())
	assert.True(t, artifacts.Describe(again).Nothing, "the run after it does nothing")
	v.operations = 0
	require.NoError(t, applyOn(context.Background(), v, again))
	assert.Zero(t, v.operations, "a plan that changes nothing does nothing")
}

func TestApply_RefusesWhatOnlyPlanBuilds(t *testing.T) {
	t.Parallel()
	v := newMemoryVolume(false)
	plan := plannedOver(t, v, map[string]string{"a.go": "1"})

	require.ErrorContains(t, artifacts.ApplyOn(nilContext(), v.opener(), refuseToCreate, plan), "nil context")
	require.ErrorContains(t, applyOn(context.Background(), v, artifacts.Planned{}), "zero Planned")
	done, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, applyOn(done, v, plan), context.Canceled)
	assert.Zero(t, v.operations)
}

// nilContext returns a nil context, which a caller must not hand Apply.
func nilContext() context.Context { return nil }

func TestApply_DoesNothingForARefusedPlan(t *testing.T) {
	t.Parallel()
	v := newMemoryVolume(false).put("a.go", "mine")
	plan, findings, err := artifacts.PlanOn(context.Background(), v.opener(), root, generation(map[string]string{"a.go": "1"}), inputs)
	require.NoError(t, err)
	require.Equal(t, []string{artifacts.CodeFirstGeneration, artifacts.CodeArtifactWouldOverwrite + " a.go"}, placed(findings))
	require.NoError(t, applyOn(context.Background(), v, plan))
	assert.Zero(t, v.operations)
	assert.Equal(t, "mine", string(v.entries["a.go"].content))
}

func TestApply_RefusesARootChangedSinceItsPlan(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(v *memoryVolume){
		"a file rewritten":                                func(v *memoryVolume) { v.put("kept.go", "mine") },
		"a file where none stood":                         func(v *memoryVolume) { v.put("new/deeper/a.go", "mine") },
		"a file above a held path":                        func(v *memoryVolume) { v.put("new", "mine") },
		"the manifest rewritten":                          func(v *memoryVolume) { v.put(manifest.FileName, manifestOf(t, nil)) },
		"a pending manifest written":                      func(v *memoryVolume) { v.put(manifest.PendingName, pendingOf(t, nil)) },
		"the temporary file gone":                         func(v *memoryVolume) { delete(v.entries, manifest.PendingTemporaryName) },
		"a directory where a file stood":                  func(v *memoryVolume) { delete(v.entries, "kept.go"); v.directory("kept.go") },
		"a file where a directory stood":                  func(v *memoryVolume) { delete(v.entries, "docs"); v.put("docs", "mine") },
		"a link where a dropped path goes":                func(v *memoryVolume) { delete(v.entries, "dropped/x.go"); v.link("dropped/x.go") },
		"a file under another spelling of a held path":    func(v *memoryVolume) { v.put("Kept.go", "mine") },
		"a directory under another spelling of a new one": func(v *memoryVolume) { v.directory("New") },
		"a file under another spelling of a dropped path": func(v *memoryVolume) { v.put("Dropped/x.go", "mine") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := busyRoot(t)
			plan := plannedOver(t, v, busyGeneration())
			change(v)
			before := v.key()
			err := applyOn(context.Background(), v, plan)
			require.ErrorIs(t, err, artifacts.ErrRootMoved)
			assert.Equal(t, before, v.key(), "step 1 writes nothing")
		})
	}
}

// TestApply_RefusesASpellingGoneSinceItsPlan holds step 1 to what stood under
// another spelling of a directory a held path passes through when planning
// read the root, which no decision reads as a path: an empty directory the
// plan removes, gone by the time it is applied.
func TestApply_RefusesASpellingGoneSinceItsPlan(t *testing.T) {
	t.Parallel()
	v := busyRoot(t)
	v.directory("New")
	plan := plannedOver(t, v, busyGeneration())
	require.Contains(t, artifacts.Describe(plan).Dropped, "New", "the plan removes the empty directory")
	delete(v.entries, "New")

	err := applyOn(context.Background(), v, plan)
	require.ErrorIs(t, err, artifacts.ErrRootMoved)
	assert.ErrorContains(t, err, `what stands at "New", a spelling of a path the plan judged, changed since`)
	assert.Zero(t, v.operations, "step 1 writes nothing")
}

func TestApply_RefusesContentChangedSinceItsPlan(t *testing.T) {
	t.Parallel()
	v := newMemoryVolume(false)
	held := generation(map[string]string{"a.go": "1"})
	plan, _, err := artifacts.PlanOn(context.Background(), v.opener(), root, held, inputs)
	require.NoError(t, err)
	held.Artifacts[0].Content[len(held.Artifacts[0].Content)-1] = '2'

	err = applyOn(context.Background(), v, plan)
	require.ErrorContains(t, err, `the content of "a.go" changed since its write was planned`)
	require.NotErrorIs(t, err, artifacts.ErrRootMoved)
	assert.Zero(t, v.operations)
}

func TestApply_RefusesWhatStandsInAWritesWayByThen(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		between func(v *memoryVolume)
		after   func(v *memoryVolume)
		want    error
	}{
		"a file put in an empty directory at the path": {
			between: func(v *memoryVolume) { v.put("docs/mine.txt", "mine") }, want: artifacts.ErrRootMoved,
		},
		"directories deeper than a walk reads": {
			between: func(v *memoryVolume) { v.directory("docs/" + strings.Repeat("d/", artifacts.MaxWalkDepth+1)) },
			want:    artifacts.ErrPastBounds,
		},
		"a file where a directory goes, put once the pending manifest lands": {
			after: func(v *memoryVolume) {
				if _, err := v.resolve(manifest.PendingName); err == nil {
					if _, err := v.resolve("new"); err != nil {
						v.put("new", "mine")
					}
				}
			},
			want: artifacts.ErrRootMoved,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := busyRoot(t)
			plan := plannedOver(t, v, busyGeneration())
			if tc.between != nil {
				tc.between(v)
			}
			v.afterOperation = tc.after
			require.ErrorIs(t, applyOn(context.Background(), v, plan), tc.want)
			v.afterOperation = nil
		})
	}
}

// TestApply_PassesOverWhatAnOwnerDidBetweenItsOperations holds the removals
// going up to the tree as it stands: a directory an owner removed is passed
// over, and a file standing where a directory was ends the walk.
func TestApply_PassesOverWhatAnOwnerDidBetweenItsOperations(t *testing.T) {
	t.Parallel()
	v := busyRoot(t)
	v.directory("dropped/x.go/sub")
	plan := plannedOver(t, v, busyGeneration())
	v.afterOperation = func(v *memoryVolume) {
		if _, err := v.resolve("old/deep/gone.go"); err != nil {
			delete(v.entries, "old/deep")
			v.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(context.Background(), v, plan))
	_, err := v.resolve("old")
	require.ErrorIs(t, err, fs.ErrNotExist, "the walk passed over a directory already gone")
	_, err = v.resolve("dropped/x.go/sub")
	require.NoError(t, err, "a directory holding something stays")

	w := busyRoot(t)
	plan = plannedOver(t, w, busyGeneration())
	w.afterOperation = func(w *memoryVolume) {
		if _, err := w.resolve("old/deep/gone.go"); err != nil {
			delete(w.entries, "old/deep")
			w.put("old/deep", "mine")
			w.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(context.Background(), w, plan))
	assert.Equal(t, "mine", string(w.entries["old/deep"].content), "a file standing where a directory was ends the walk")

	saved := busyRoot(t)
	plan = plannedOver(t, saved, busyGeneration())
	saved.afterOperation = func(saved *memoryVolume) {
		if saved.pendingLanded {
			delete(saved.entries, "dropped/x.go")
			saved.put("dropped/x.go", "mine")
			saved.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(context.Background(), saved, plan))
	assert.Equal(t, "mine", string(saved.entries["dropped/x.go"].content), "a file saved at a dropped path is no directory to remove")

	deleted := busyRoot(t)
	plan = plannedOver(t, deleted, busyGeneration())
	deleted.afterOperation = func(deleted *memoryVolume) {
		if deleted.pendingLanded {
			delete(deleted.entries, "old/deep/gone.go")
			deleted.afterOperation = nil
		}
	}
	require.NoError(t, applyOn(context.Background(), deleted, plan), "a file its owner removed is no prune left")
	_, err = deleted.resolve("old")
	require.ErrorIs(t, err, fs.ErrNotExist, "the directories above it are removed all the same")
}

// TestApply_FailsAtEachCallTheVolumeFails injects a failure at each call of
// each method applying makes, and holds each to an error naming it, the tree
// healing on the next run.
func TestApply_FailsAtEachCallTheVolumeFails(t *testing.T) {
	t.Parallel()
	counted := busyRoot(t)
	plan := plannedOver(t, counted, busyGeneration())
	counted.calls = map[string]int{}
	require.NoError(t, applyOn(context.Background(), counted, plan))
	for method, calls := range counted.calls {
		for call := 1; call <= calls; call++ {
			v := busyRoot(t)
			plan := plannedOver(t, v, busyGeneration())
			v.calls, v.fail = map[string]int{}, map[string]int{method: call}
			err := applyOn(context.Background(), v, plan)
			require.ErrorIs(t, err, errInjected, "%s call %d", method, call)
			v.fail = map[string]int{}
			require.NoError(t, applyOn(context.Background(), v, plannedOver(t, v, busyGeneration())), "%s call %d heals", method, call)
		}
	}
}

func TestApply_StopsAtACancelAtEveryCheck(t *testing.T) {
	t.Parallel()
	for left := 0; ; left++ {
		v := busyRoot(t)
		plan := plannedOver(t, v, busyGeneration())
		ctx := &ctxtest.Countdown{Context: context.Background(), Left: left}
		err := applyOn(ctx, v, plan)
		if !ctx.Refused() {
			require.NoError(t, err)
			require.Positive(t, left)
			return
		}
		require.ErrorIs(t, err, context.Canceled, "a cancel at check %d", left)
		require.NoError(t, applyOn(context.Background(), v, plannedOver(t, v, busyGeneration())), "a cancel at check %d heals", left)
	}
}

func TestApply_CreatesARootPlanFoundAbsent(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "out", "sdk")
	held := generation(map[string]string{"a/b.go": "1"})
	plan, findings, err := artifacts.Plan(context.Background(), outputRoot, held, inputs)
	require.NoError(t, err)
	require.Equal(t, []string{artifacts.CodeFirstGeneration}, placed(findings))
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist, "planning writes nothing")

	require.NoError(t, artifacts.Apply(context.Background(), plan))
	written, err := os.ReadFile(filepath.Join(outputRoot, "a", "b.go"))
	require.NoError(t, err)
	assert.Equal(t, marked("1"), string(written))
	_, err = os.Stat(filepath.Join(outputRoot, manifest.PendingName))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestApply_RefusesARootThatAppearedOrWent(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "sdk")
	held := generation(map[string]string{"a.go": "1"})
	absent, _, err := artifacts.Plan(context.Background(), outputRoot, held, inputs)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(outputRoot, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, "a.go"), []byte("mine"), 0o600))
	require.ErrorIs(t, artifacts.Apply(context.Background(), absent), artifacts.ErrRootMoved)

	standing, _, err := artifacts.Plan(context.Background(), outputRoot, generation(map[string]string{"b.go": "1"}), inputs)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(outputRoot))
	require.ErrorIs(t, artifacts.Apply(context.Background(), standing), artifacts.ErrRootMoved)
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist, "a refused Apply leaves no directory behind")
}

// errCreate is what a failing creator returns.
var errCreate = errors.New("the root cannot be made")

func TestApply_ReportsARootItCannotMakeOrOpen(t *testing.T) {
	t.Parallel()
	outputRoot := filepath.Join(t.TempDir(), "sdk")
	plan, _, err := artifacts.Plan(context.Background(), outputRoot, generation(map[string]string{"a.go": "1"}), inputs)
	require.NoError(t, err)

	err = artifacts.ApplyOn(context.Background(), artifacts.OpenRoot, func(string) error { return errCreate }, plan)
	require.ErrorIs(t, err, errCreate)

	errOpen := errors.New("the root cannot be opened")
	err = artifacts.ApplyOn(context.Background(), func(string) (artifacts.Volume, error) { return nil, errOpen }, artifacts.CreateRoot, plan)
	require.ErrorIs(t, err, errOpen)

	cancelling := &ctxtest.Countdown{Context: context.Background(), Left: 1}
	err = artifacts.ApplyOn(cancelling, artifacts.OpenRoot, artifacts.CreateRoot, plan)
	require.ErrorIs(t, err, context.Canceled, "the root's creation is one operation, asked before")
	_, err = os.Stat(outputRoot)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// TestApply_PassesOverAFileAboveADroppedPath holds a listed path the
// generation drops, under a file a run cut short left where its directory
// was, to no removal: a volume reports a path below a file as no directory,
// which is nothing standing there.
func TestApply_PassesOverAFileAboveADroppedPath(t *testing.T) {
	t.Parallel()
	listing := func(t *testing.T) string {
		t.Helper()
		return manifestOf(t, map[string]string{"a/b/c.go": marked("1")})
	}
	held := map[string]string{"x.go": "1"}

	v := newMemoryVolume(false).put(manifest.FileName, listing(t)).put("a", marked("2"))
	described, _ := planOn(t, v, generation(held))
	require.Equal(t, []string{"a/b/c.go"}, described.Dropped)
	require.NoError(t, applyOn(context.Background(), v, plannedOver(t, v, held)))
	assert.Equal(t, marked("2"), string(v.entries["a"].content), "the file above is no directory to remove")

	outputRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, manifest.FileName), []byte(listing(t)), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(outputRoot, "a"), []byte(marked("2")), 0o600))
	plan, _, err := artifacts.Plan(context.Background(), outputRoot, generation(held), inputs)
	require.NoError(t, err)
	require.NoError(t, artifacts.Apply(context.Background(), plan))
	written, err := os.ReadFile(filepath.Join(outputRoot, "x.go"))
	require.NoError(t, err)
	assert.Equal(t, marked("1"), string(written))
}

// TestApply_RemovesEveryEmptyDirectoryAtAWritesPath holds a directory at a
// write's path, empty directories an owner made in it after the plan among
// what it holds, to being removed deepest first before the write.
func TestApply_RemovesEveryEmptyDirectoryAtAWritesPath(t *testing.T) {
	t.Parallel()
	v := busyRoot(t)
	plan := plannedOver(t, v, busyGeneration())
	v.directory("docs/b/inner")
	v.directory("docs/a")
	require.NoError(t, applyOn(context.Background(), v, plan))
	assert.Equal(t, marked("2"), string(v.entries["docs"].content))
}
