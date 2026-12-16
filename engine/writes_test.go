// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
)

// generatedFile is what each writing fake writes at its one path.
const generatedFile = "// " + emitters.GeneratedMarker + ". DO NOT EDIT.\npackage sdk\n"

// writing returns a stable fake keyed key generating one file, sdk.go.
func writing(key emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{Key: key, Generate: func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
		return emitters.EmitterOutput{Artifacts: []emitters.Artifact{
			{Path: "sdk.go", Content: []byte(generatedFile), Header: emitters.HeaderFirstLine},
		}}
	}}
}

// projectUnder returns a project under version 1's policy configuring each of
// keys with the options {} and a root of its own under dir, not yet made.
func projectUnder(t *testing.T, dir string, keys ...emitters.TargetKey) *project.Project {
	t.Helper()
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	configured := &project.Project{Plan: policy, Targets: map[emitters.TargetKey]project.Target{}}
	for _, key := range keys {
		configured.Targets[key] = project.Target{Output: filepath.Join(dir, string(key)), Options: jsontext.Value(`{}`)}
	}
	return configured
}

// runWriting runs an empty document through an engine registering a writing
// fake for each key, every one named, under opts as given beside them.
func runWriting(t *testing.T, configured *project.Project, opts engine.RunOptions, keys ...emitters.TargetKey) *engine.Result {
	t.Helper()
	fakes := make([]emittertest.Fake, 0, len(keys))
	for _, key := range keys {
		fakes = append(fakes, writing(key))
	}
	opts.Project, opts.Targets = configured, keys
	res, err := generatingEngine(t, fakes...).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, opts)
	require.NoError(t, err)
	return res
}

func TestRun_PlansEveryTargetsWritesBeforeAnyIsMade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res := runWriting(t, projectUnder(t, dir, "a", "b"), engine.RunOptions{}, "b", "a")
	assert.False(t, res.Failed)
	require.Len(t, res.Writes, 2, "one plan for each generation")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "planning wrote nothing: no root was made")
}

// ownerFileAt writes a file no generation made at root's sdk.go, the path a
// writing fake generates.
func ownerFileAt(t *testing.T, root string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(root, 0o755))
	path := filepath.Join(root, "sdk.go")
	require.NoError(t, os.WriteFile(path, []byte("package mine\n"), 0o644))
	return path
}

func TestRun_KeepsNoWritesForAFailedRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	owned := ownerFileAt(t, filepath.Join(dir, "b"))

	res := runWriting(t, projectUnder(t, dir, "a", "b"), engine.RunOptions{}, "a", "b")
	assert.True(t, res.Failed, "an owner's file at a path the generation holds is an error")
	assert.Nil(t, res.Writes, "a failed run hands its caller nothing to write")
	require.Len(t, res.Generations, 2, "every target generated before the verdict")
	assert.Equal(t, artifacts.CodeArtifactWouldOverwrite, res.Diagnostics[len(res.Diagnostics)-1].Code)

	_, err := os.Stat(filepath.Join(dir, "a"))
	require.ErrorIs(t, err, os.ErrNotExist, "no root was written before another's plan failed")
	kept, err := os.ReadFile(owned)
	require.NoError(t, err)
	assert.Equal(t, "package mine\n", string(kept))
}

// TestRun_KeepsTheWritesWhereARuleRatesAPlansErrorBelowTheThreshold holds D34
// to a planning error a triage rule rates below the threshold: the run passes,
// and its write plans are kept, the failing one holding nothing.
func TestRun_KeepsTheWritesWhereARuleRatesAPlansErrorBelowTheThreshold(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ownerFileAt(t, filepath.Join(dir, "b"))

	res := runWriting(t, projectUnder(t, dir, "a", "b"), engine.RunOptions{Triage: []triage.Rule{{
		Code: artifacts.CodeArtifactWouldOverwrite, Severity: ir.SeverityWarning, Reason: "the owner's file stays",
	}}}, "a", "b")
	assert.False(t, res.Failed)
	require.Len(t, res.Writes, 2)
}

func TestBuildIdentity_NamesMorphicsVersionAndTheGoRelease(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		info *debug.BuildInfo
		want string
	}{
		"no build information": {nil, "devel " + runtime.Version()},
		"a release": {&debug.BuildInfo{GoVersion: "go1.27.5",
			Main: debug.Module{Path: "github.com/dexpace/morphic", Version: "v1.2.3"}}, "v1.2.3 go1.27.5"},
		"no Go release named": {&debug.BuildInfo{Main: debug.Module{Path: "github.com/dexpace/morphic", Version: "v1.2.3"}},
			"v1.2.3 " + runtime.Version()},
		"an embedder's build": {&debug.BuildInfo{GoVersion: "go1.27.5", Main: debug.Module{Path: "example.com/app", Version: "v9.9.9"},
			Deps: []*debug.Module{{Path: "github.com/dexpace/morphic", Version: "v0.4.0"}}}, "v0.4.0 go1.27.5"},
	} {
		assert.Equal(t, tc.want, engine.BuildIdentity(tc.info), name)
	}
}

func TestRun_FailsWhereARootCannotBeRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b"), []byte("a file, not a root"), 0o644))
	configured := projectUnder(t, dir, "a", "b")

	res, err := generatingEngine(t, writing("a"), writing("b")).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion},
		engine.RunOptions{Project: configured, Targets: []emitters.TargetKey{"a", "b"}})
	require.ErrorContains(t, err, `plan the writes of target "b"`)
	assert.Nil(t, res)
}
