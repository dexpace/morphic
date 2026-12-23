// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"go/constant"
	"go/types"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// TestRun_NamesUnusedEveryRuleOfACodeTheCompileReports derives its rules from
// the exported Code constants the packages declare: on a generate run its
// compile stopped, a rule of each code an engine package declares, but one
// that generates, is named unused, and none of a code a generating package
// declares, which no finding of that run could have met.
func TestRun_NamesUnusedEveryRuleOfACodeTheCompileReports(t *testing.T) {
	t.Parallel()
	engineGenerating := []string{"github.com/dexpace/morphic/engine/artifacts", "github.com/dexpace/morphic/engine/emit",
		"github.com/dexpace/morphic/engine/project"}
	compile := declaredCodes(t, slices.DeleteFunc(withProductionFiles(t, "github.com/dexpace/morphic/engine/..."),
		func(path string) bool { return slices.Contains(engineGenerating, path) })...)
	generating := declaredCodes(t, slices.Concat(engineGenerating,
		withProductionFiles(t, "github.com/dexpace/morphic/emitters/..."))...)
	require.NotEmpty(t, compile)
	require.NotEmpty(t, generating)
	codes := slices.Concat(compile, generating)
	rules := make([]triage.Rule, 0, len(codes))
	for _, code := range codes {
		rules = append(rules, triage.Rule{Code: code, Severity: ir.SeverityInfo, Reason: "a code no finding has"})
	}
	var recorded generated

	result, err := generatingEngine(t, recorded.fake("a")).RunDocument(t.Context(), errorDocument(), engine.RunOptions{
		Project: projectOf(t, "a"), Targets: []emitters.TargetKey{"a"}, Triage: rules,
	})
	require.NoError(t, err)
	require.True(t, result.Failed, "the compile stops generation")
	named := make([]string, 0, len(result.UnusedRules))
	for _, rule := range result.UnusedRules {
		named = append(named, rule.Code)
	}
	assert.Equal(t, compile, named)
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
	pkgs, err := decls.LoadEach(patterns...)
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
