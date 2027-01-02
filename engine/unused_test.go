// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"go/constant"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/generation"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
)

// TestRun_NamesARuleUnusedOnlyWhereAllThatReportsItsCodeRan holds each kind of
// run to the rules it names unused, of one that no finding matches for each
// kind of code: a run leaves out a code only what it did not run reports,
// since the rule may match on a run that does.
func TestRun_NamesARuleUnusedOnlyWhereAllThatReportsItsCodeRan(t *testing.T) {
	t.Parallel()
	compile := []string{"openapi/no-such-code", "ir/no-such-code", engine.CodeUnrecognizedFormat, engine.CodeNoCompilerForFormat}
	generationCodes := []string{project.CodeConfigOutdated, generation.CodeTargetSunset, filesync.CodeFileEdited, "engine/no-such-code",
		plan.CodePolicyOutdated, "emitters/ident/collision", "emitters/no-such-target/code", "emitters/a/nested/code",
		"emitters/a", "emitters/hidden"}
	targets := []string{"emitters/a/unmet", "emitters/b/unmet", "emitters/hidden/unmet", "emitters/elsewhere/unmet", "emitters/stops/unmet"}
	rules := rulesOf(slices.Concat(compile, generationCodes, targets)...)
	spec, compiled := writeSpec(t, testspec.OpenAPI31Ping), &ir.Document{IRVersion: ir.IRVersion}
	for _, tc := range []struct {
		name string
		// spec is the file the run compiles, or document the one it is handed.
		spec     string
		document *ir.Document
		// configured are the targets the project configures, no project where
		// none is, and named those the run names. "hidden" is a hidden target,
		// "stops" one whose generation an error stops before it holds an
		// artifact, and "elsewhere" one no engine here registers.
		configured, named []emitters.TargetKey
		// rootOfA holds the files under a's root before the run, by path.
		rootOfA map[string]string
		// failOn is the threshold the run is judged at.
		failOn engine.FailThreshold
		want   []string
	}{
		{name: "a compile", spec: spec, want: compile},
		{name: "a compile beside a project", spec: spec, configured: []emitters.TargetKey{"a", "b"}, want: compile},
		{name: "the passes over a document", document: compiled, want: compile},
		{name: "a compile that failed the run before its targets", document: errorDocument(),
			configured: []emitters.TargetKey{"a", "b"}, named: []emitters.TargetKey{"a", "b"}, want: compile},
		{name: "a spec lowering to no document", spec: writeSpec(t, "no API spec"),
			configured: []emitters.TargetKey{"a"}, named: []emitters.TargetKey{"a"}},
		{name: "every target the project configures", spec: spec,
			configured: []emitters.TargetKey{"a", "b"}, named: []emitters.TargetKey{"a", "b"},
			want: slices.Concat(compile, generationCodes, []string{"emitters/a/unmet", "emitters/b/unmet", "emitters/elsewhere/unmet"})},
		{name: "every target, over a document", document: compiled,
			configured: []emitters.TargetKey{"a", "hidden"}, named: []emitters.TargetKey{"hidden", "a"},
			want: slices.Concat(compile, generationCodes, []string{"emitters/a/unmet", "emitters/hidden/unmet", "emitters/elsewhere/unmet"})},
		{name: "a hidden target, the one the project configures", spec: spec,
			configured: []emitters.TargetKey{"hidden"}, named: []emitters.TargetKey{"hidden"},
			want: slices.Concat(compile, generationCodes, []string{"emitters/hidden/unmet", "emitters/elsewhere/unmet"})},
		{name: "some of the targets the project configures", spec: spec,
			configured: []emitters.TargetKey{"a", "b", "hidden"}, named: []emitters.TargetKey{"a"},
			want: slices.Concat(compile, []string{"emitters/a/unmet"})},
		{name: "every target but one no engine here registers", spec: spec,
			configured: []emitters.TargetKey{"a", "elsewhere"}, named: []emitters.TargetKey{"a"},
			want: slices.Concat(compile, []string{"emitters/a/unmet"})},
		{name: "a target an error stopped, which no root was read for", spec: spec, failOn: engine.FailOnNone,
			configured: []emitters.TargetKey{"stops"}, named: []emitters.TargetKey{"stops"}, want: compile},
		{name: "a target beside one an error stopped", spec: spec, failOn: engine.FailOnNone,
			configured: []emitters.TargetKey{"a", "stops"}, named: []emitters.TargetKey{"a", "stops"},
			want: slices.Concat(compile, []string{"emitters/a/unmet"})},
		{name: "a root whose manifest cannot be read, beside one that is planned", spec: spec,
			rootOfA:    map[string]string{manifest.FileName: "{"},
			configured: []emitters.TargetKey{"a", "b"}, named: []emitters.TargetKey{"a", "b"},
			want: slices.Concat(compile, []string{"emitters/b/unmet"})},
		{name: "a root holding a user's file in a write's way", spec: spec, failOn: engine.FailOnNone,
			rootOfA:    map[string]string{"sdk.go": "package mine\n"},
			configured: []emitters.TargetKey{"a"}, named: []emitters.TargetKey{"a"}, want: compile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hidden := writing("hidden")
			hidden.Capabilities.Lifecycle = emitters.LifecycleHidden
			stops := emittertest.Fake{Key: "stops", Generate: func(context.Context, emitters.Input) emitters.Output {
				return emitters.Output{Diagnostics: []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityError,
					"emitters/stops/broken", "the formatter failed", ir.Provenance{Source: ir.NoSource})}}
			}}
			runner := generatingEngine(t, writing("a"), writing("b"), hidden, stops)
			options := engine.RunOptions{Triage: rules, Targets: tc.named, FailOn: tc.failOn}
			if len(tc.configured) > 0 {
				options.Project = projectOf(t, tc.configured...)
			}
			for name, content := range tc.rootOfA {
				root := options.Project.Targets["a"].Output
				require.NoError(t, os.MkdirAll(root, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0o644))
			}
			run := func() (*engine.Result, error) { return runner.Run(t.Context(), tc.spec, options) }
			if tc.document != nil {
				run = func() (*engine.Result, error) { return runner.RunDocument(t.Context(), tc.document, options) }
			}

			result, err := run()
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.want, ruledCodes(result.UnusedRules), cmpopts.EquateEmpty()), "(-want +got)")
		})
	}
}

// rulesOf returns a rule overriding each of codes to info.
func rulesOf(codes ...string) []triage.Rule {
	rules := make([]triage.Rule, 0, len(codes))
	for _, code := range codes {
		rules = append(rules, triage.Rule{Code: code, Severity: ir.SeverityInfo, Reason: "a code a test rules on"})
	}
	return rules
}

// ruledCodes returns the code of each of rules.
func ruledCodes(rules []triage.Rule) []string {
	codes := make([]string, 0, len(rules))
	for _, rule := range rules {
		codes = append(codes, rule.Code)
	}
	return codes
}

// TestRun_NamesUnusedEveryRuleOfACodeTheCompileReports derives its rules from
// the exported Code constants the packages declare: on a generate run its
// compile stopped, a rule of each code an engine package declares, but one
// that generates, is named unused, and none of a code a generating package
// declares, which no finding of that run could have met; and on one that ran
// every target, a rule of each is, but those of the findings it reports.
func TestRun_NamesUnusedEveryRuleOfACodeTheCompileReports(t *testing.T) {
	t.Parallel()
	engineGenerating := []string{"github.com/dexpace/morphic/engine/filesync", "github.com/dexpace/morphic/engine/generation",
		"github.com/dexpace/morphic/engine/project"}
	compile := declaredCodes(t, slices.DeleteFunc(withProductionFiles(t, "github.com/dexpace/morphic/engine/..."),
		func(path string) bool { return slices.Contains(engineGenerating, path) })...)
	generating := declaredCodes(t, slices.Concat(engineGenerating,
		withProductionFiles(t, "github.com/dexpace/morphic/emitters/..."))...)
	require.NotEmpty(t, compile)
	require.NotEmpty(t, generating)
	codes := slices.Concat(compile, generating)
	options := engine.RunOptions{Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"a"}, Triage: rulesOf(codes...)}
	var recorded generated

	result, err := generatingEngine(t, recorded.fake("a")).RunDocument(t.Context(), errorDocument(), options)
	require.NoError(t, err)
	require.True(t, result.Failed, "the compile stops generation")
	assert.Equal(t, compile, ruledCodes(result.UnusedRules))

	result, err = generatingEngine(t, recorded.fake("a")).RunDocument(t.Context(), &ir.Document{IRVersion: ir.IRVersion}, options)
	require.NoError(t, err)
	require.Len(t, result.TargetOutputs, 1)
	unmet := slices.DeleteFunc(slices.Clone(codes), func(code string) bool {
		return slices.ContainsFunc(result.Diagnostics, func(finding ir.Diagnostic) bool { return finding.Code == code })
	})
	require.Less(t, len(compile), len(unmet), "some code of generation met no finding")
	assert.Equal(t, unmet, ruledCodes(result.UnusedRules))
}

// withProductionFiles returns the import path of each package pattern names
// that holds a production Go file, which decls reads; a package of tests
// alone declares no code a run reports. It lists through go list, as decls
// loads, with no GOPACKAGESDRIVER the environment names.
func withProductionFiles(t *testing.T, pattern string) []string {
	t.Helper()
	config := &packages.Config{Mode: packages.NeedName | packages.NeedFiles, Env: append(os.Environ(), "GOPACKAGESDRIVER=off")}
	pkgs, err := packages.Load(config, pattern)
	require.NoError(t, err)
	var paths []string
	for _, pkg := range pkgs {
		if len(pkg.GoFiles) > 0 {
			paths = append(paths, pkg.PkgPath)
		}
	}
	require.NotEmpty(t, paths)
	return paths
}

// declaredCodes returns, in name order within each package, the value of each
// exported string constant named Code… the packages patterns name declare.
func declaredCodes(t *testing.T, patterns ...string) []string {
	t.Helper()
	pkgs, err := decls.LoadIsolated(patterns...)
	require.NoError(t, err)
	var codes []string
	for _, pkg := range pkgs {
		for declaredConstant := range pkg.Objects[*types.Const]() {
			if declaredConstant.Exported() && strings.HasPrefix(declaredConstant.Name(), "Code") && declaredConstant.Val().Kind() == constant.String {
				codes = append(codes, constant.StringVal(declaredConstant.Val()))
			}
		}
	}
	return codes
}
