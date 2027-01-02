// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// generatedFile is what each writing fake writes at its one path.
const generatedFile = "// " + emitters.GeneratedMarker + ". DO NOT EDIT.\npackage sdk\n"

// writing returns a stable fake keyed key generating one file, sdk.go.
func writing(key emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{Key: key, Generate: func(context.Context, emitters.Input) emitters.Output {
		return emitters.Output{Artifacts: []emitters.Artifact{
			{Path: "sdk.go", Content: []byte(generatedFile), Header: emitters.HeaderFirstLine},
		}}
	}}
}

// projectUnder returns a project under version 1's policy configuring each of
// keys with the options {} and a root of its own under directory, not yet made.
func projectUnder(t *testing.T, directory string, keys ...emitters.TargetKey) *project.Config {
	t.Helper()
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	configured := &project.Config{PlanPolicy: policy, Targets: map[emitters.TargetKey]project.Target{}}
	for _, key := range keys {
		configured.Targets[key] = project.Target{Output: filepath.Join(directory, string(key)), Options: jsontext.Value(`{}`)}
	}
	return configured
}

// runWriting runs an empty document through an engine registering a writing
// fake for each key, every one named, under options as given beside them.
func runWriting(t *testing.T, configured *project.Config, options engine.RunOptions, keys ...emitters.TargetKey) *engine.Result {
	t.Helper()
	fakes := make([]emittertest.Fake, 0, len(keys))
	for _, key := range keys {
		fakes = append(fakes, writing(key))
	}
	options.Project, options.Targets = configured, keys
	result, err := generatingEngine(t, fakes...).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, options)
	require.NoError(t, err)
	return result
}

func TestRun_PlansEveryTargetsWritesBeforeAnyIsMade(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	result := runWriting(t, projectUnder(t, directory, "a", "b"), engine.RunOptions{}, "b", "a")
	assert.False(t, result.Failed)
	require.Len(t, result.Changesets, 2, "one plan for each generation")

	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	assert.Empty(t, entries, "planning wrote nothing: no root was made")
}

// TestRun_WritesEachRootAtTheRootItChecked holds the root a plan writes under
// to the root the run held apart from the others, the output cleaned, as
// project.Validate compares it, over each rule filepath.Clean applies and a
// ".." behind a link, with the directory there standing or not: b's root, as
// the disk would read a link before a "..", is beside a's. A link leading b
// into a's root refuses the run.
func TestRun_WritesEachRootAtTheRootItChecked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, spelled string
		refused       bool
	}{
		{name: "a separator after", spelled: "/sdk/"},
		{name: "two separators", spelled: "//sdk"},
		{name: "a dot", spelled: "/./sdk"},
		{name: "a dot dot after a link", spelled: "/link/../sdk"},
		{name: "a dot dot after a directory under a link", spelled: "/link/x/../../sdk"},
		{name: "a link into a's root, a separator after", spelled: "/into/", refused: true},
		{name: "a link into a's root, a dot dot after", spelled: "/into/x/..", refused: true},
	} {
		for _, standing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, the directory standing %v", tc.name, standing), func(t *testing.T) {
				t.Parallel()
				directory := t.TempDir()
				require.NoError(t, os.MkdirAll(filepath.Join(directory, "b", "inner", "x"), 0o755))
				require.NoError(t, os.MkdirAll(filepath.Join(directory, "b", "sdk", "go"), 0o755))
				require.NoError(t, os.Symlink(filepath.Join(directory, "b", "inner"), filepath.Join(directory, "link")))
				require.NoError(t, os.Symlink(filepath.Join(directory, "b", "sdk", "go"), filepath.Join(directory, "into")))
				if standing {
					require.NoError(t, os.MkdirAll(filepath.Join(directory, "sdk"), 0o755))
				}
				configured := projectUnder(t, directory)
				configured.Targets["a"] = project.Target{Output: filepath.Join(directory, "b", "sdk", "go"), Options: jsontext.Value(`{}`)}
				configured.Targets["b"] = project.Target{Output: directory + tc.spelled, Options: jsontext.Value(`{}`)}
				fakes := []emittertest.Fake{writing("a"), writing("b")}
				options := engine.RunOptions{Project: configured, Targets: []emitters.TargetKey{"a", "b"}, FailOn: engine.FailOnNone}

				result, err := generatingEngine(t, fakes...).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, options)
				if tc.refused {
					require.ErrorIs(t, err, project.ErrOverlappingRoots)
					return
				}
				require.NoError(t, err)
				require.Len(t, result.Changesets, 2)
				assert.Equal(t, filepath.Clean(directory+tc.spelled), result.Changesets[1].Root(), "the root checked is the root written")
				require.NoError(t, filesync.Apply(t.Context(), result.Changesets[1]))
				assert.FileExists(t, filepath.Join(directory, "sdk", "sdk.go"))
				assert.NoFileExists(t, filepath.Join(directory, "b", "sdk", "sdk.go"), "nothing lands above a's root")
			})
		}
	}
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
	directory := t.TempDir()
	owned := ownerFileAt(t, filepath.Join(directory, "b"))

	result := runWriting(t, projectUnder(t, directory, "a", "b"), engine.RunOptions{}, "a", "b")
	assert.True(t, result.Failed, "an owner's file at a path the generation holds is an error")
	assert.Nil(t, result.Changesets, "a failed run hands its caller nothing to write")
	require.Len(t, result.TargetOutputs, 2, "every target generated before the verdict")
	assert.Equal(t, filesync.CodeArtifactWouldOverwrite, result.Diagnostics[len(result.Diagnostics)-1].Code)

	_, err := os.Stat(filepath.Join(directory, "a"))
	require.ErrorIs(t, err, os.ErrNotExist, "no root was written before another's plan failed")
	kept, err := os.ReadFile(owned)
	require.NoError(t, err)
	assert.Equal(t, "package mine\n", string(kept))
}

func TestBuildIdentity_NamesMorphicsVersionAndTheGoRelease(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		info *debug.BuildInfo
		want string
	}{
		"no build information": {nil, "devel " + runtime.Version()},
		"a release": {&debug.BuildInfo{GoVersion: "go1.99.0",
			Main: debug.Module{Path: "github.com/dexpace/morphic", Version: "v1.2.3"}}, "v1.2.3 go1.99.0"},
		"no Go release named": {&debug.BuildInfo{Main: debug.Module{Path: "github.com/dexpace/morphic", Version: "v1.2.3"}},
			"v1.2.3 " + runtime.Version()},
		"an embedder's build": {&debug.BuildInfo{GoVersion: "go1.99.0", Main: debug.Module{Path: "example.com/app", Version: "v9.9.9"},
			Deps: []*debug.Module{{Path: "github.com/dexpace/morphic", Version: "v0.4.0"}}}, "v0.4.0 go1.99.0"},
	} {
		assert.Equal(t, tc.want, engine.BuildIdentity(tc.info), name)
	}
}

func TestRun_FailsWhereARootCannotBeRead(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(directory, "b"), []byte("a file, not a root"), 0o644))
	configured := projectUnder(t, directory, "a", "b")

	result, err := generatingEngine(t, writing("a"), writing("b")).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion},
		engine.RunOptions{Project: configured, Targets: []emitters.TargetKey{"a", "b"}})
	require.ErrorContains(t, err, `engine: plan "b" under `)
	assert.Nil(t, result)
}

// TestRun_StopsWhileItPlansItsWrites stops a run at each check of its context
// in turn and holds every stop, those that come while a root is planned among
// them, to the context's error and no result: a stop is never outrun by the
// planning, which lists and digests what a root holds.
func TestRun_StopsWhileItPlansItsWrites(t *testing.T) {
	t.Parallel()
	configured := projectOf(t, "a", "b")
	run := func(ctx context.Context) (*engine.Result, error) {
		return generatingEngine(t, writing("a"), writing("b")).RunDocument(ctx, &ir.Document{IRVersion: ir.IRVersion},
			engine.RunOptions{Project: configured, Targets: []emitters.TargetKey{"a", "b"}})
	}
	counted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	result, err := run(counted)
	require.NoError(t, err)
	require.NotNil(t, result)

	planning := map[string]bool{}
	for left := range counted.Calls {
		result, err = run(&ctxtest.Countdown{Context: t.Context(), Left: left})
		require.ErrorIs(t, err, context.Canceled, "stopped at check %d", left)
		assert.Nil(t, result, "stopped at check %d", left)
		for _, key := range []string{"a", "b"} {
			planning[key] = planning[key] || strings.HasPrefix(err.Error(), `engine: plan "`+key+`" under `)
		}
	}
	assert.Equal(t, map[string]bool{"a": true, "b": true}, planning, "a stop came while each root was planned")
}

// TestRun_WritesNoRootWhereALaterOneCannotBeMade holds a run one of whose
// targets writes under a dangling symlink to failing before the first
// root in key order is planned to be written, in whichever place the symlink is.
func TestRun_WritesNoRootWhereALaterOneCannotBeMade(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	require.NoError(t, os.Symlink("notyet", filepath.Join(directory, "link")))
	for _, output := range []string{"link", filepath.Join("link", "b")} {
		configured := projectUnder(t, directory, "a", "b")
		configured.Targets["b"] = project.Target{Output: filepath.Join(directory, output), Options: jsontext.Value(`{}`)}
		result, err := generatingEngine(t, writing("a"), writing("b")).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion},
			engine.RunOptions{Project: configured, Targets: []emitters.TargetKey{"a", "b"}})
		require.ErrorContains(t, err, "a dangling symlink blocks the output root")
		assert.Nil(t, result)
		assert.NoDirExists(t, filepath.Join(directory, "a"))
	}
}

// TestRun_RecordsWhatEachGenerationWasBuiltFrom holds a written manifest to
// the inputs the engine composes (manifest.Inputs), byte for byte: the
// document's digest, the plan's digest, the build and the options' digest.
func TestRun_RecordsWhatEachGenerationWasBuiltFrom(t *testing.T) {
	t.Parallel()
	const identity = "v1.2.3 go1.99.0"
	directory := t.TempDir()
	runner, err := engine.New(engine.WithEmitters(writing("a").Emitter()))
	require.NoError(t, err)
	engine.SetBuildIdentity(runner, identity)
	result, err := runner.RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion},
		engine.RunOptions{Project: projectUnder(t, directory, "a"), Targets: []emitters.TargetKey{"a"}})
	require.NoError(t, err)
	require.Len(t, result.Changesets, 1)
	require.NoError(t, filesync.Apply(t.Context(), result.Changesets[0]))

	digest, err := plan.DocumentDigest(result.Document)
	require.NoError(t, err)
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	built, _ := plan.Build(result.Document, irfacts.New(result.Document), policy)
	options := sha256.Sum256([]byte("{}"))
	want, err := manifest.Encode(manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion, Target: "a", OptionsVersion: 1,
		Inputs: manifest.Inputs{DocumentDigest: digest, PlanDigest: built.Digest, MorphicBuild: identity, ConfigDigest: hex.EncodeToString(options[:])},
		Files:  []manifest.File{{Path: "sdk.go", Digest: manifest.Digest([]byte(generatedFile))}},
	})
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(directory, "a", manifest.FileName))
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

// TestRun_WritesTheOtherRootsWhereAnErrorIsOverriddenBelowTheThreshold holds a
// planning error overridden below the threshold to the roots it leaves: applied,
// the passing plan writes its root and the plan that drew the error leaves its
// root as it was.
func TestRun_WritesTheOtherRootsWhereAnErrorIsOverriddenBelowTheThreshold(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	owned := ownerFileAt(t, filepath.Join(directory, "b"))
	for name, options := range map[string]engine.RunOptions{
		"the none threshold": {FailOn: engine.FailOnNone},
		"a rule overriding the code below the threshold": {Triage: []triage.Rule{{
			Code: filesync.CodeArtifactWouldOverwrite, Severity: ir.SeverityWarning, Reason: "the owner's file stays",
		}}},
	} {
		root := t.TempDir()
		configured := projectUnder(t, root, "a")
		configured.Targets["b"] = project.Target{Output: filepath.Dir(owned), Options: jsontext.Value(`{}`)}
		result := runWriting(t, configured, options, "a", "b")
		require.False(t, result.Failed, name)
		require.Len(t, result.Changesets, 2, name)
		for _, planned := range result.Changesets {
			require.NoError(t, filesync.Apply(t.Context(), planned), name)
		}
		written, err := os.ReadFile(filepath.Join(root, "a", "sdk.go"))
		require.NoError(t, err, name)
		assert.Equal(t, generatedFile, string(written), name)
		kept, err := os.ReadFile(owned)
		require.NoError(t, err, name)
		assert.Equal(t, "package mine\n", string(kept), name)
		_, err = os.Stat(filepath.Join(filepath.Dir(owned), manifest.FileName))
		assert.ErrorIs(t, err, os.ErrNotExist, "%s: the refused root gains no manifest", name)
	}
}

// tinyAsJSON is testspec.OpenAPI31Ping written as JSON, one key order changed.
const tinyAsJSON = `{"paths": {"/ping": {"get": {"responses": {"200": {"description": "ok"}}, "operationId": "ping"}}},
 "info": {"version": "1", "title": "Tiny"}, "openapi": "3.1.0"}`

// TestRun_DigestsASpecAlikeHoweverAndWhereverItIsWritten holds the document
// digest a manifest records to the spec's meaning: one spec written as YAML
// in one directory and as JSON in another compiles to documents digesting
// alike, so a spec reformatted or moved is the same generation.
func TestRun_DigestsASpecAlikeHoweverAndWhereverItIsWritten(t *testing.T) {
	t.Parallel()
	runner, err := engine.New()
	require.NoError(t, err)
	asYAML, err := runner.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping), engine.RunOptions{})
	require.NoError(t, err)
	asJSON, err := runner.Run(t.Context(), writeNamed(t, "moved.json", tinyAsJSON), engine.RunOptions{})
	require.NoError(t, err)
	require.NotEqual(t, asYAML.Sources, asJSON.Sources, "two files, read from two places")

	fromYAML, err := plan.DocumentDigest(asYAML.Document)
	require.NoError(t, err)
	fromJSON, err := plan.DocumentDigest(asJSON.Document)
	require.NoError(t, err)
	assert.Equal(t, fromYAML, fromJSON)
}
