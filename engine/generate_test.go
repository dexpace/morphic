// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/engine/emit"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
)

// generated records the keys of the targets a run generated, in order.
type generated struct {
	keys []emitters.TargetKey
}

// fake returns a stable fake keyed key whose generation records itself in
// the recorder, writes nothing and says so.
func (recorder *generated) fake(key emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{Key: key, Generate: func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
		recorder.keys = append(recorder.keys, key)
		return emitters.EmitterOutput{Diagnostics: []ir.Diagnostic{nothingWritten(key)}}
	}}
}

// nothingWritten is the warning a fake keyed key reports, having written
// nothing.
func nothingWritten(key emitters.TargetKey) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityWarning, "emitters/"+string(key)+"/no-artifacts", "nothing written",
		ir.Provenance{Source: ir.NoSource})
}

// generatingEngine builds an engine registering fakes as its targets.
func generatingEngine(t *testing.T, fakes ...emittertest.Fake) *engine.Engine {
	t.Helper()
	targets := make([]emitters.Emitter, 0, len(fakes))
	for _, fake := range fakes {
		targets = append(targets, fake.Emitter())
	}
	runner, err := engine.New(engine.WithEmitters(targets...))
	require.NoError(t, err)
	return runner
}

// projectOf returns a project under version 1's policy configuring each of
// keys, with the options {} and a root of its own in a directory of the
// test's, so no run reads a root another left behind.
func projectOf(t *testing.T, keys ...emitters.TargetKey) *project.Project {
	t.Helper()
	return projectUnder(t, t.TempDir(), keys...)
}

// behind is an upgrade report's finding coded code.
func behind(code string) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityInfo, code, "a default moved", ir.Provenance{Source: ir.NoSource})
}

func TestNew_RegistersTheEmittersItIsGiven(t *testing.T) {
	t.Parallel()
	assert.Empty(t, engine.Emitters(), "no target is built yet")

	_, err := engine.New(engine.WithEmitters(emittertest.Fake{Key: "a"}.Emitter(), nil))
	require.ErrorContains(t, err, "register emitter 1")

	_, err = engine.New(engine.WithEmitters(emittertest.Fake{Key: "a"}.Emitter(), emittertest.Fake{Key: "a"}.Emitter()))
	require.ErrorContains(t, err, "register emitter 1")

	targets := []emitters.Emitter{emittertest.Fake{Key: "a"}.Emitter()}
	option := engine.WithEmitters(targets...)
	targets[0] = nil
	_, err = engine.New(option)
	require.NoError(t, err, "the list is copied")
}

// TestEmitters_EachSunsetTargetsSuccessorIsBuiltIn holds each built-in target
// being retired to a successor the engine also builds in, read through the
// registry, so a run's warning never names a target no one can run. No
// target is built in yet, so the check is held to lists of fakes too: it
// finds the successor missing beside the sunset target alone.
func TestEmitters_EachSunsetTargetsSuccessorIsBuiltIn(t *testing.T) {
	t.Parallel()
	assert.Empty(t, sunsetWithoutSuccessor(t, engine.Emitters()))

	sunset := emittertest.Fake{Key: "old", Capabilities: emitters.Capabilities{
		Lifecycle: emitters.LifecycleSunset, Successor: "new",
	}}
	retired := emittertest.Fake{Key: "gone", Capabilities: emitters.Capabilities{Lifecycle: emitters.LifecycleSunset}}
	assert.Equal(t, []string{"old: new"}, sunsetWithoutSuccessor(t, []emitters.Emitter{sunset.Emitter(), retired.Emitter()}))
	assert.Empty(t, sunsetWithoutSuccessor(t, []emitters.Emitter{sunset.Emitter(), emittertest.Fake{Key: "new"}.Emitter()}))
}

// sunsetWithoutSuccessor registers targets and returns, as "key: successor",
// each sunset target whose successor the registry does not hold, a target
// retired with none passed over.
func sunsetWithoutSuccessor(t *testing.T, targets []emitters.Emitter) []string {
	t.Helper()
	registry := emitters.NewRegistry()
	for _, target := range targets {
		require.NoError(t, registry.Register(target))
	}
	var missing []string
	for _, key := range registry.Targets() {
		capabilities, ok := registry.Capabilities(key)
		require.True(t, ok, "%s is registered", key)
		if capabilities.Lifecycle != emitters.LifecycleSunset || capabilities.Successor == "" {
			continue
		}
		if _, built := registry.Capabilities(capabilities.Successor); !built {
			missing = append(missing, string(key)+": "+string(capabilities.Successor))
		}
	}
	return missing
}

// TestRun_RefusesAGenerationBeforeTheSpecIsRead holds each refusal of the
// run's preparation to a run whose spec does not exist: an error about the
// generation shows it was refused before the spec was read.
func TestRun_RefusesAGenerationBeforeTheSpecIsRead(t *testing.T) {
	t.Parallel()
	errRefused := errors.New("the target refuses its options")
	refusing := emittertest.Fake{Key: "refusing", Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
		return emitters.Configuration{}, nil, errRefused
	}}
	pointed := behind(project.CodeProjectBehind)
	pointed.Provenance.Pointer = "/version"
	namedNode := behind(project.CodeProjectBehind)
	namedNode.Provenance.Node = "operation/listPets"
	withRelated := behind(plan.CodePolicyBehind)
	withRelated.Related = []ir.Related{
		{Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: ir.NoSource, Node: "operation/listPets"}},
	}
	shared := projectOf(t, "a")
	shared.Targets["b"] = project.Target{Output: filepath.Join(shared.Targets["a"].Output, "b"), Options: jsontext.Value(`{}`)}
	relative := projectOf(t, "a")
	relative.Targets["a"] = project.Target{Output: "sdk/a", Options: jsontext.Value(`{}`)}
	linked := linkedDirectory(t)
	inside, aliased := projectUnder(t, linked, "a", "refusing"), projectUnder(t, linked, "a")
	inside.Targets["b"] = project.Target{Output: filepath.Join(linked, "link", "b"), Options: jsontext.Value(`{}`)}
	aliased.Targets["a"] = project.Target{Output: filepath.Join(linked, "a", "sdk", "go"), Options: jsontext.Value(`{}`)}
	aliased.Targets["b"] = project.Target{
		Output: filepath.Join(linked, "link", "sdk") + string(filepath.Separator), Options: jsontext.Value(`{}`),
	}
	unmade := unmadeLink(t)
	outerFirst, innerFirst, isTheLink := projectUnder(t, unmade), projectUnder(t, unmade), projectUnder(t, unmade)
	outerFirst.Targets["a"] = project.Target{Output: filepath.Join(unmade, "sdk"), Options: jsontext.Value(`{}`)}
	outerFirst.Targets["b"] = project.Target{Output: filepath.Join(unmade, "link", "b"), Options: jsontext.Value(`{}`)}
	innerFirst.Targets["a"] = project.Target{Output: filepath.Join(unmade, "link", "a"), Options: jsontext.Value(`{}`)}
	innerFirst.Targets["b"] = project.Target{Output: filepath.Join(unmade, "sdk"), Options: jsontext.Value(`{}`)}
	isTheLink.Targets["a"] = project.Target{Output: filepath.Join(unmade, "sdk"), Options: jsontext.Value(`{}`)}
	isTheLink.Targets["b"] = project.Target{Output: filepath.Join(unmade, "link"), Options: jsontext.Value(`{}`)}
	for _, tc := range []struct {
		name     string
		options  engine.RunOptions
		want     error
		contains string
		// excludes is what the error must not say: a fault in how the roots
		// are written is no link's.
		excludes string
	}{
		{name: "targets beside no project", options: engine.RunOptions{Targets: []emitters.TargetKey{"a"}},
			want: engine.ErrTargetsWithoutProject},
		{name: "a report beside no project",
			options:  engine.RunOptions{ProjectDiagnostics: []ir.Diagnostic{behind(project.CodeProjectBehind)}},
			contains: "ProjectDiagnostics beside no Project"},
		{name: "a report of another code",
			options:  engine.RunOptions{Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{behind("x/y")}},
			contains: "no upgrade report's code"},
		{name: "a report naming a node",
			options:  engine.RunOptions{Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{namedNode}},
			contains: "names node"},
		{name: "a report carrying related entries",
			options:  engine.RunOptions{Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{withRelated}},
			contains: "related entries"},
		{name: "a report breaking the IR's rules",
			options:  engine.RunOptions{Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{pointed}},
			contains: "project diagnostics"},
		{name: "a project naming no target, sharing a root", options: engine.RunOptions{Project: shared},
			want: project.ErrOverlappingRoots},
		{name: "a project naming targets, sharing a root",
			options: engine.RunOptions{Project: shared, Targets: []emitters.TargetKey{"a"}}, want: project.ErrOverlappingRoots,
			excludes: "symlinks"},
		{name: "a project naming targets, a root relative",
			options:  engine.RunOptions{Project: relative, Targets: []emitters.TargetKey{"a"}},
			contains: "not an absolute path", excludes: "symlinks"},
		{name: "roots one inside the other through a link, before a target refuses its options",
			options:  engine.RunOptions{Project: inside, Targets: []emitters.TargetKey{"a", "b", "refusing"}},
			want:     project.ErrOverlappingRoots,
			contains: "the output roots, read through the symlinks they pass through"},
		{name: "roots not made yet, one inside the other through a link, one written with a trailing separator",
			want:    project.ErrOverlappingRoots,
			options: engine.RunOptions{Project: aliased, Targets: []emitters.TargetKey{"b"}}},
		{name: "a key named twice beside a project validation refuses",
			options:  engine.RunOptions{Project: relative, Targets: []emitters.TargetKey{"a", "a"}},
			contains: "not an absolute path", excludes: "named twice"},
		{name: "a key named twice beside roots one inside the other through a link",
			options: engine.RunOptions{Project: inside, Targets: []emitters.TargetKey{"a", "b", "a"}},
			want:    project.ErrOverlappingRoots, excludes: "named twice"},
		{name: "a key named twice",
			options:  engine.RunOptions{Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"a", "a"}},
			contains: `"a" is named twice`},
		{name: "roots not made yet, the outer one keyed first, the inner reached through a link to it",
			options: engine.RunOptions{Project: outerFirst, Targets: []emitters.TargetKey{"a", "b"}}, want: project.ErrOverlappingRoots,
			contains: "the output roots, read through the symlinks they pass through"},
		{name: "roots not made yet, the inner one keyed first, reached through a link to the outer",
			options: engine.RunOptions{Project: innerFirst, Targets: []emitters.TargetKey{"a", "b"}}, want: project.ErrOverlappingRoots,
			contains: "the output roots, read through the symlinks they pass through"},
		{name: "a root that is a link to a directory not made yet inside another root",
			options: engine.RunOptions{Project: isTheLink, Targets: []emitters.TargetKey{"b"}}, want: project.ErrOverlappingRoots,
			contains: "the output roots, read through the symlinks they pass through"},
		{name: "a key no target is registered under",
			options: engine.RunOptions{Project: projectOf(t, "a", "z"), Targets: []emitters.TargetKey{"z"}},
			want:    emitters.ErrUnknownTarget},
		{name: "a key the project does not configure",
			options: engine.RunOptions{Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"b"}},
			want:    emit.ErrUnconfiguredTarget},
		{name: "options a target refuses",
			options: engine.RunOptions{Project: projectOf(t, "refusing"), Targets: []emitters.TargetKey{"refusing"}},
			want:    errRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var recorded generated
			runner := generatingEngine(t, recorded.fake("a"), recorded.fake("b"), refusing)
			result, err := runner.Run(t.Context(), filepath.Join(t.TempDir(), "absent.yaml"), tc.options)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
			if tc.excludes != "" {
				assert.NotContains(t, err.Error(), tc.excludes)
			}
			assert.NotContains(t, err.Error(), "absent.yaml", "refused before the spec is read")
			assert.Nil(t, result)
			assert.Empty(t, recorded.keys)
		})
	}
}

// linkedDirectory returns a directory holding a directory a and link, a
// symbolic link to it.
func linkedDirectory(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(directory, "a"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(directory, "a"), filepath.Join(directory, "link")))
	return directory
}

// unmadeLink returns a directory holding link, a symbolic link to sdk/inner
// beneath it, which does not stand: a link a run reads before any write.
func unmadeLink(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(directory, "sdk", "inner"), filepath.Join(directory, "link")))
	return directory
}

// TestResolveSymlinks_ReadsARootThroughEachSymlink holds a root resolved top
// down through each symlink it passes through, including dangling symlinks,
// and taken as written from the first segment that does not exist, a file in
// the way, or a symlink past MaxSymlinks.
func TestResolveSymlinks_ReadsARootThroughEachSymlink(t *testing.T) {
	t.Parallel()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	at := func(segments ...string) string { return filepath.Join(append([]string{directory}, segments...)...) }
	link := func(target string, name ...string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(at(name...)), 0o755))
		require.NoError(t, os.Symlink(target, at(name...)))
	}
	require.NoError(t, os.MkdirAll(at("real"), 0o755))
	require.NoError(t, os.WriteFile(at("file"), nil, 0o644))
	link(at("real"), "standing")
	link(at("sdk", "inner"), "unmade")
	link(filepath.Join("..", "real"), "sub", "up")
	link("loop-b", "loop-a")
	link("loop-a", "loop-b")
	for hop := 1; hop <= engine.MaxSymlinks; hop++ {
		link(fmt.Sprintf("chain-%d", hop+1), fmt.Sprintf("chain-%d", hop))
	}
	link(at("sdk"), fmt.Sprintf("chain-%d", engine.MaxSymlinks+1))
	for _, tc := range []struct {
		name, root, want string
	}{
		{"the file system's root", string(filepath.Separator), string(filepath.Separator)},
		{"below a directory that does not stand", "/morphic-engine-test-absent/a/b", "/morphic-engine-test-absent/a/b"},
		{"through a link to a standing directory", at("standing", "x"), at("real", "x")},
		{"through a link to a directory not made yet", at("unmade", "x"), at("sdk", "inner", "x")},
		{"a root that is a link to a directory not made yet", at("unmade"), at("sdk", "inner")},
		{"through a relative link climbing out of its directory", at("sub", "up", "x"), at("real", "x")},
		{"through a file in the way", at("file", "x"), at("file", "x")},
		{"through as many links as the bound, to the last", at("chain-2", "x"), at("sdk", "x")},
		{"through one link more than the bound", at("chain-1", "x"), at(fmt.Sprintf("chain-%d", engine.MaxSymlinks+1), "x")},
		{"through a loop of links, which ends at the bound", at("loop-a", "x"), at("loop-a", "x")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, engine.ResolveSymlinks(tc.root))
		})
	}
}

// TestRun_StopsBeforeItConfiguresATarget stops a run at each check of its
// context before its target is configured, as a signal would, and holds it to
// configuring none: it checks before it resolves each root the project
// configures, named or not, and once more after the last, so a stop does not
// wait for a wide project's every root.
func TestRun_StopsBeforeItConfiguresATarget(t *testing.T) {
	t.Parallel()
	options := engine.RunOptions{Project: projectOf(t, "a", "b", "c", "d"), Targets: []emitters.TargetKey{"a"}}
	stoppedAt := func(left int) (checks int, configured bool, err error) {
		counted := &ctxtest.Countdown{Context: t.Context(), Left: left}
		target := emittertest.Fake{Key: "a", Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
			checks, configured = counted.Calls, true
			return emitters.Configuration{Version: 1, Canonical: "{}"}, nil, nil
		}}
		_, err = generatingEngine(t, target).RunDocument(counted, &ir.Document{IRVersion: ir.IRVersion}, options)
		return checks, configured, err
	}
	checks, configured, _ := stoppedAt(1 << 30)
	require.True(t, configured, "a run nothing stops configures its target")
	require.Greater(t, checks, len(options.Project.Targets), "a check at each root, and one after")
	for left := range checks {
		_, configured, err := stoppedAt(left)
		require.ErrorIs(t, err, context.Canceled, "stopped at check %d", left)
		assert.ErrorContains(t, err, "engine: stop before the targets are configured", "stopped at check %d", left)
		assert.False(t, configured, "stopped at check %d", left)
	}
}

// TestRun_GeneratesWhereNoLinkJoinsTwoRoots holds the roots apart as the disk
// holds them: a root reached through a link into a directory of its own, and
// one under a directory that does not stand, which no link leads into.
func TestRun_GeneratesWhereNoLinkJoinsTwoRoots(t *testing.T) {
	t.Parallel()
	linked := linkedDirectory(t)
	configured := projectUnder(t, linked, "b")
	configured.Targets["a"] = project.Target{Output: filepath.Join(linked, "link", "sdk"), Options: jsontext.Value(`{}`)}
	configured.Targets["c"] = project.Target{Output: "/morphic-engine-test-absent/c", Options: jsontext.Value(`{}`)}
	var recorded generated
	runner := generatingEngine(t, recorded.fake("a"), recorded.fake("b"), recorded.fake("c"))

	result, err := runner.RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, engine.RunOptions{
		Project: configured, Targets: []emitters.TargetKey{"a", "b", "c"}, FailOn: engine.FailOnNone,
	})
	require.NoError(t, err)
	assert.Equal(t, []emitters.TargetKey{"a", "b", "c"}, recorded.keys)
	assert.Len(t, result.WritePlans, 3)
}

func TestRun_GeneratesTheTargetsItNamesInKeyOrder(t *testing.T) {
	t.Parallel()
	var recorded generated
	experimental := recorded.fake("c")
	experimental.Capabilities.Lifecycle = emitters.LifecycleExperimental
	runner := generatingEngine(t, recorded.fake("b"), recorded.fake("a"), experimental)
	report := []ir.Diagnostic{behind(project.CodeProjectBehind), behind(plan.CodePolicyBehind)}
	compiled, err := runner.Run(t.Context(), writeSpec(t, testspec.Tiny), engine.RunOptions{})
	require.NoError(t, err)

	result, err := runner.Run(t.Context(), writeSpec(t, testspec.Tiny), engine.RunOptions{
		Project: projectOf(t, "a", "b", "c", "d"), ProjectDiagnostics: report, Targets: []emitters.TargetKey{"c", "b", "a"},
	})
	require.NoError(t, err)
	assert.False(t, result.Failed)
	assert.Equal(t, []emitters.TargetKey{"a", "b", "c"}, recorded.keys, "one after another, in byte order of key")
	require.Len(t, result.Generations, 3)
	for index, key := range []emitters.TargetKey{"a", "b", "c"} {
		assert.Equal(t, key, result.Generations[index].Target)
	}

	codes := make([]string, 0, len(result.Diagnostics))
	for _, finding := range result.Diagnostics[len(compiled.Diagnostics):] {
		codes = append(codes, finding.Code)
	}
	assert.Equal(t, []string{
		project.CodeProjectBehind, plan.CodePolicyBehind, emit.CodeTargetExperimental,
		"emitters/a/no-artifacts", "emitters/b/no-artifacts", "emitters/c/no-artifacts",
		artifacts.CodeFirstGeneration, artifacts.CodeFirstGeneration, artifacts.CodeFirstGeneration,
	}, codes, "the document's, the project's, the configure findings', each generation's, then each write plan's")
	assert.Empty(t, cmp.Diff(compiled.Diagnostics, result.Diagnostics[:len(compiled.Diagnostics)], cmpopts.EquateEmpty()), "(-want +got)")
	assert.Empty(t, cmp.Diff(compiled.Diagnostics, result.Document.Diagnostics),
		"the document keeps the findings its stages reported, and gains none the run adds (-want +got)")
	require.Len(t, result.Findings, len(result.Diagnostics), "every finding is rated")
}

// errorDocument returns a compiled document holding one error, which fails a
// run at the default threshold.
func errorDocument() *ir.Document {
	return &ir.Document{IRVersion: ir.IRVersion, Diagnostics: []ir.Diagnostic{
		ir.NewDiagnostic(ir.SeverityError, "test/broken", "the compile went wrong", ir.Provenance{Source: ir.NoSource}),
	}}
}

func TestRun_GeneratesNothingWhereTheCompileFailsTheRun(t *testing.T) {
	t.Parallel()
	var recorded generated
	experimental := recorded.fake("a")
	experimental.Capabilities.Lifecycle = emitters.LifecycleExperimental
	runner := generatingEngine(t, experimental)

	result, err := runner.RunDocument(t.Context(), errorDocument(), engine.RunOptions{
		Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{behind(project.CodeProjectBehind)},
		Targets: []emitters.TargetKey{"a"},
		Triage: []triage.Rule{
			{Code: "emitters/a/no-artifacts", Severity: ir.SeverityInfo, Reason: "the fake writes nothing"},
			{Code: project.CodeProjectBehind, Severity: ir.SeverityWarning, Reason: "the project is behind"},
			{Code: "test/never-reported", Severity: ir.SeverityInfo, Reason: "a compile's code no finding has"},
			{Code: engine.CodeNoCompilerForFormat, Severity: ir.SeverityWarning, Reason: "the engine's code of a compile"},
		},
	})
	require.NoError(t, err)
	assert.True(t, result.Failed)
	assert.Empty(t, recorded.keys, "no target generates")
	assert.Nil(t, result.Generations)
	assert.Empty(t, cmp.Diff(errorDocument().Diagnostics, result.Diagnostics),
		"the compile it was: no project report and no lifecycle warning (-want +got)")
	assert.Equal(t, []triage.Rule{
		{Code: "test/never-reported", Severity: ir.SeverityInfo, Reason: "a compile's code no finding has"},
		{Code: engine.CodeNoCompilerForFormat, Severity: ir.SeverityWarning, Reason: "the engine's code of a compile"},
	}, result.UnusedRules, "a rule only generating could meet is not shown unused; one the compile could meet is")
}

// TestRun_GatesAtTheRunsOwnThresholdAndRules holds the gate to the verdict the
// run is judged at: a compile's error fails it at the default threshold, as
// TestRun_GeneratesNothingWhereTheCompileFailsTheRun shows, and generates under
// the none threshold or a rule rating its code below the threshold.
func TestRun_GatesAtTheRunsOwnThresholdAndRules(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]engine.RunOptions{
		"the none threshold": {FailOn: engine.FailOnNone},
		"a rule rating the error below the threshold": {Triage: []triage.Rule{
			{Code: "test/broken", Severity: ir.SeverityWarning, Reason: "the compile's error is known"},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var recorded generated
			options.Project, options.Targets = projectOf(t, "a"), []emitters.TargetKey{"a"}
			result, err := generatingEngine(t, recorded.fake("a")).RunDocument(t.Context(), errorDocument(), options)
			require.NoError(t, err)
			assert.False(t, result.Failed)
			assert.Equal(t, []emitters.TargetKey{"a"}, recorded.keys)
			require.Len(t, result.Generations, 1)
		})
	}
}

// TestRun_KeepsTheProjectsReportItWasHanded holds the run to the report it
// checked: a caller writing the slice or the spare capacity of a finding's
// empty Related slice while the run configures or generates changes nothing
// the run reports or judges.
func TestRun_KeepsTheProjectsReportItWasHanded(t *testing.T) {
	t.Parallel()
	first := behind(project.CodeProjectBehind)
	first.Related = make([]ir.Related, 0, 4)
	second := behind(plan.CodePolicyBehind)
	second.Related = make([]ir.Related, 0, 4)
	firstBacking := first.Related[:1]
	secondBacking := second.Related[:1]
	report := []ir.Diagnostic{first, second}
	poison := ir.Related{Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: ir.NoSource, Node: "type/mutated"}}
	rewriting := emittertest.Fake{
		Key: "a",
		Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
			firstBacking[0] = poison
			report[0] = ir.NewDiagnostic(ir.SeverityError, "x/unchecked", "written during configure", ir.Provenance{Source: ir.NoSource})
			return emitters.Configuration{Version: 1, Canonical: "{}"}, nil, nil
		},
		Generate: func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
			secondBacking[0] = poison
			report[1] = ir.NewDiagnostic(ir.SeverityError, "x/unchecked", "written during generate", ir.Provenance{Source: ir.NoSource})
			return emitters.EmitterOutput{Diagnostics: []ir.Diagnostic{nothingWritten("a")}}
		},
	}
	result, err := generatingEngine(t, rewriting).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion},
		engine.RunOptions{Project: projectOf(t, "a"), ProjectDiagnostics: report, Targets: []emitters.TargetKey{"a"}})
	require.NoError(t, err)
	assert.False(t, result.Failed, "a finding nothing checked fails no run")
	for _, code := range []string{project.CodeProjectBehind, plan.CodePolicyBehind} {
		index := slices.IndexFunc(result.Diagnostics, func(finding ir.Diagnostic) bool {
			return finding.Code == code
		})
		require.NotEqual(t, -1, index, "the report as it was checked is reported (%s)", code)
		got := result.Diagnostics[index]
		assert.Empty(t, cmp.Diff(behind(code), got), "(-want +got)")
		assert.Zero(t, cap(got.Related), "zero capacity guarantees no backing-array aliasing (%s)", code)
	}
}

// TestRun_GatesOnTheDocumentsFindingsAlone holds the gate to the findings the
// compile and the passes leave: a lifecycle warning fails a run judged at
// warning only after every target has generated.
func TestRun_GatesOnTheDocumentsFindingsAlone(t *testing.T) {
	t.Parallel()
	var recorded generated
	experimental := recorded.fake("a")
	experimental.Capabilities.Lifecycle = emitters.LifecycleExperimental
	runner := generatingEngine(t, experimental)

	result, err := runner.RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, engine.RunOptions{
		FailOn: engine.FailOnWarning, Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"a"},
		Triage: []triage.Rule{{Code: "emitters/a/no-artifacts", Severity: ir.SeverityInfo, Reason: "the fake writes nothing"}},
	})
	require.NoError(t, err)
	assert.Equal(t, []emitters.TargetKey{"a"}, recorded.keys, "the target generated before its warning was judged")
	assert.True(t, result.Failed, "the lifecycle warning fails the run at warning")
	require.Len(t, result.Generations, 1)
	assert.True(t, slices.ContainsFunc(result.Diagnostics, func(finding ir.Diagnostic) bool {
		return finding.Code == emit.CodeTargetExperimental
	}), "the lifecycle warning is reported")
	assert.Empty(t, result.UnusedRules, "the rule rating the generation's code matched")
}

func TestRun_NamingNoTargetIsTheCompileItWas(t *testing.T) {
	t.Parallel()
	var recorded generated
	runner := generatingEngine(t, recorded.fake("a"))
	spec := writeSpec(t, testspec.Tiny)
	plain, err := runner.Run(t.Context(), spec, engine.RunOptions{})
	require.NoError(t, err)

	result, err := runner.Run(t.Context(), spec, engine.RunOptions{
		Project: projectOf(t, "a"), ProjectDiagnostics: []ir.Diagnostic{behind(project.CodeProjectBehind)},
	})
	require.NoError(t, err)
	assert.Empty(t, recorded.keys)
	assert.Empty(t, cmp.Diff(plain, result, sameRun), "neither the project nor its report joins the result (-plain +got)")
}

func TestRun_EveryEntryPointGenerates(t *testing.T) {
	t.Parallel()
	options := engine.RunOptions{Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"a"}}
	spec := writeSpec(t, testspec.Tiny)
	runs := map[string]func(runner *engine.Engine) (*engine.Result, error){
		"Run": func(runner *engine.Engine) (*engine.Result, error) { return runner.Run(t.Context(), spec, options) },
		"RunSpec": func(runner *engine.Engine) (*engine.Result, error) {
			return runner.RunSpec(t.Context(), compilers.Source{Path: spec, Data: []byte(testspec.Tiny)}, options)
		},
		"RunSources": func(runner *engine.Engine) (*engine.Result, error) {
			return runner.RunSources(t.Context(), []compilers.Source{{Path: spec, Data: []byte(testspec.Tiny)}}, options)
		},
		"RunDocument": func(runner *engine.Engine) (*engine.Result, error) {
			return runner.RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, options)
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var recorded generated
			result, err := run(generatingEngine(t, recorded.fake("a")))
			require.NoError(t, err)
			assert.Equal(t, []emitters.TargetKey{"a"}, recorded.keys)
			require.Len(t, result.Generations, 1)
		})
	}
}

func TestRun_FailsWithTheGenerationsError(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	stopping := emittertest.Fake{Key: "a", Generate: func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
		cancel()
		return emitters.EmitterOutput{Diagnostics: []ir.Diagnostic{nothingWritten("a")}}
	}}
	runner := generatingEngine(t, stopping, emittertest.Fake{Key: "b"})
	result, err := runner.RunDocument(ctx, &ir.Document{IRVersion: ir.IRVersion},
		engine.RunOptions{Project: projectOf(t, "a", "b"), Targets: []emitters.TargetKey{"a", "b"}})
	require.ErrorIs(t, err, context.Canceled, "a run stopped between two targets")
	assert.ErrorContains(t, err, "engine: generate")
	assert.Nil(t, result)
}
