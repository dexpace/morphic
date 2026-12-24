// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project_test

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfold"
)

// directory is where the tests' project files lie: absolute, and never the
// working directory, so a root resolved against that is told apart.
const directory = "/projects/acme/config"

// withTargets returns a project file stating version 1 and plan version 1,
// whose targets member is targets, raw JSON.
func withTargets(targets string) []byte {
	return []byte(`{"version":1,"plan":{"version":1},"targets":` + targets + `}`)
}

func defaultPolicy(t *testing.T) plan.Policy {
	t.Helper()
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	return policy
}

func TestDecode_ReadsAProject(t *testing.T) {
	t.Parallel()
	got, report, err := project.Decode([]byte(`{
		"version": 1,
		"plan": {"version": 1, "openEnums": false},
		"targets": {
			"go": {"output": "sdk/go", "options": {"version": 1}},
			"mock/go": {"output": "/abs/../mock", "options": {}}
		}
	}`), directory)
	require.NoError(t, err)
	assert.Empty(t, report, "every configuration states its last version")
	policy := defaultPolicy(t)
	policy.OpenEnums = false
	want := project.Project{Plan: policy, Targets: map[emitters.TargetKey]project.Target{
		"go":      {Output: "/projects/acme/config/sdk/go", Options: jsontext.Value(`{"version":1}`)},
		"mock/go": {Output: "/mock", Options: jsontext.Value(`{}`)},
	}}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
}

func TestDecode_AdmitsAProjectOfNoTargets(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"version":1,"plan":{"version":1}}`, string(withTargets(`{}`))} {
		got, report, err := project.Decode([]byte(raw), directory)
		require.NoError(t, err, raw)
		assert.Empty(t, report)
		assert.Empty(t, got.Targets, raw)
		assert.Equal(t, defaultPolicy(t), got.Plan, raw)
	}
}

// TestDecode_ResolvesARelativeOutputAgainstTheFilesDirectory holds each
// spelling docs/emitters/contract/project.md resolves: segments read between
// slashes and cleaned, the leading .. kept, and the whole . the directory.
func TestDecode_ResolvesARelativeOutputAgainstTheFilesDirectory(t *testing.T) {
	t.Parallel()
	for output, want := range map[string]string{
		"./sdk/go":     "/projects/acme/config/sdk/go",
		"sdk/go/":      "/projects/acme/config/sdk/go",
		"sdk//go":      "/projects/acme/config/sdk/go",
		"a/../out":     "/projects/acme/config/out",
		".":            "/projects/acme/config",
		"./":           "/projects/acme/config",
		"a/..":         "/projects/acme/config",
		"..":           "/projects/acme",
		"../sdk/go":    "/projects/acme/sdk/go",
		"../../sdk/go": "/projects/sdk/go",
		"../../../..":  "/",
		"/x/../y/":     "/y",
	} {
		t.Run(output, func(t *testing.T) {
			t.Parallel()
			got, _, err := project.Decode(withTargets(`{"go":{"output":"`+output+`","options":{}}}`), directory)
			require.NoError(t, err)
			assert.Equal(t, want, got.Targets["go"].Output)
		})
	}
}

// TestDecode_RefusesOneOfTwoFaultyTargetsInEitherOrder holds a project file
// with two faulty targets to one refusal whichever is written first, for a
// fault its own shape shows and one a target's rules do.
func TestDecode_RefusesOneOfTwoFaultyTargetsInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, faults := range [][2]string{
		{`{"output":"a","options":{},"bogus":1}`, `{"output":"b","options":{},"other":1}`},
		{`{"output":"","options":{}}`, `{"output":"b"}`},
	} {
		first, second := `"a":`+faults[0], `"b":`+faults[1]
		_, _, err := project.Decode(withTargets(`{`+first+`,`+second+`}`), "/work")
		require.Error(t, err)
		_, _, reversed := project.Decode(withTargets(`{`+second+`,`+first+`}`), "/work")
		assert.EqualError(t, reversed, err.Error())
	}
}

func TestDecode_RefusesWhatIsNoProject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		raw      []byte
		want     error
		contains string
	}{
		{name: "no version", raw: []byte(`{"plan":{"version":1}}`), want: options.ErrInvalidVersion},
		{name: "a version past the last", raw: []byte(`{"version":2,"plan":{"version":1}}`), want: options.ErrNewerVersion},
		{name: "an unknown member", raw: []byte(`{"version":1,"plan":{"version":1},"output":"x"}`)},
		{name: "a member in another case", raw: []byte(`{"version":1,"Plan":{"version":1}}`)},
		{name: "no plan", raw: []byte(`{"version":1}`), contains: `no "plan" member, so no policy anyone chose; write "plan": {"version": 1}`},
		{name: "a null plan", raw: []byte(`{"version":1,"plan":null}`), want: options.ErrNullMember},
		{name: "a plan stating no version", raw: []byte(`{"version":1,"plan":{}}`), want: options.ErrInvalidVersion},
		{name: "a plan member it does not know", raw: []byte(`{"version":1,"plan":{"version":1,"x":1}}`),
			contains: "plan:"},
		{name: "null targets", raw: withTargets(`null`), want: options.ErrNullMember},
		{name: "an empty output", raw: withTargets(`{"go":{"output":"","options":{}}}`), contains: "empty"},
		{name: "no output", raw: withTargets(`{"go":{"options":{}}}`), contains: "empty"},
		{name: "a null output", raw: withTargets(`{"go":{"output":null,"options":{}}}`), want: options.ErrNullMember},
		{name: "absent options", raw: withTargets(`{"go":{"output":"sdk"}}`), contains: `"options" is absent`},
		{name: "null options", raw: withTargets(`{"go":{"output":"sdk","options":null}}`), want: options.ErrNullMember},
		{name: "options of a number", raw: withTargets(`{"go":{"output":"sdk","options":1}}`), contains: "no JSON object"},
		{name: "options of a list", raw: withTargets(`{"go":{"output":"sdk","options":[]}}`), contains: "no JSON object"},
		{name: "an unknown target member", raw: withTargets(`{"go":{"output":"sdk","options":{},"x":1}}`)},
		{name: "a Windows device", raw: withTargets(`{"go":{"output":"sdk/nul","options":{}}}`), want: pathfold.ErrNotPortable},
		{name: "a Windows path", raw: withTargets(`{"go":{"output":"C:\\sdk\\go","options":{}}}`),
			want: pathfold.ErrNotPortable},
		{name: "a segment ending in a dot", raw: withTargets(`{"go":{"output":"../sdk./go","options":{}}}`),
			want: pathfold.ErrNotPortable},
		{name: "a key no target may hold", raw: withTargets(`{"Go":{"output":"sdk","options":{}}}`), contains: "target key"},
		{name: "two roots in one", raw: withTargets(`{"go":{"output":"out","options":{}},"ts":{"output":"out","options":{}}}`),
			want: project.ErrOverlappingRoots},
		{name: "two roots alike by the fold",
			raw:  withTargets(`{"go":{"output":"Out","options":{}},"ts":{"output":"out","options":{}}}`),
			want: project.ErrOverlappingRoots},
		{name: "a root inside another",
			raw:  withTargets(`{"go":{"output":"out","options":{}},"ts":{"output":"out/go","options":{}}}`),
			want: project.ErrOverlappingRoots},
		{name: "a root inside another by the fold",
			raw:  withTargets(`{"go":{"output":"Out","options":{}},"ts":{"output":"out/go","options":{}}}`),
			want: project.ErrOverlappingRoots},
		{name: "a root cleaned to another",
			raw:  withTargets(`{"go":{"output":"a/../out","options":{}},"ts":{"output":"out","options":{}}}`),
			want: project.ErrOverlappingRoots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, report, err := project.Decode(tc.raw, directory)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
			assert.Empty(t, report)
			assert.Empty(t, cmp.Diff(project.Project{}, got), "(-want +got)")
		})
	}
}

// TestDecode_RefusesTheLeastKeyFirst holds Decode's refusal to one on every
// run: of two targets each refused, the lesser key is named.
func TestDecode_RefusesTheLeastKeyFirst(t *testing.T) {
	t.Parallel()
	raw := withTargets(`{"zz":{"output":"","options":{}},"mm":{"output":"x","options":1},"aa":{"output":"","options":{}}}`)
	for range 16 {
		_, _, err := project.Decode(raw, directory)
		require.ErrorContains(t, err, `target "aa"`)
	}
}

func TestDecode_RefusesADirectoryThatIsNotAbsolute(t *testing.T) {
	t.Parallel()
	for _, relative := range []string{"", "projects/acme", "./acme", "."} {
		_, _, err := project.Decode(withTargets(`{}`), relative)
		require.ErrorContains(t, err, "not an absolute path", "%q", relative)
	}
}

// TestDecode_ReportsNothingAtTheLastVersions holds a project and a policy at
// their last versions to an empty report. The project's report leads the
// plan's, which a test can show only once either has a second version.
func TestDecode_ReportsNothingAtTheLastVersions(t *testing.T) {
	t.Parallel()
	_, report, err := project.Decode(withTargets(`{}`), directory)
	require.NoError(t, err)
	assert.Empty(t, report)
	require.NoError(t, project.CheckUpgradeReport(report))
}

// validProject returns a project of two targets Validate admits.
func validProject() project.Project {
	return project.Project{Targets: map[emitters.TargetKey]project.Target{
		"go": {Output: "/out/go", Options: jsontext.Value(`{}`)},
		"ts": {Output: "/out/ts", Options: jsontext.Value(`{"version":1}`)},
	}}
}

func TestValidate_AdmitsAProjectEveryRunCanUse(t *testing.T) {
	t.Parallel()
	require.NoError(t, project.Validate(project.Project{}), "a project of no targets")
	require.NoError(t, project.Validate(validProject()))

	besides := validProject()
	besides.Targets["go"] = project.Target{Output: "/out", Options: jsontext.Value(`{}`)}
	besides.Targets["ts"] = project.Target{Output: "/output", Options: jsontext.Value(`{}`)}
	require.NoError(t, project.Validate(besides), "/out and /output share a prefix of bytes and no segment")

	for _, key := range []emitters.TargetKey{"go", "kotlin-jvm", "mock/go"} {
		keyed := project.Project{Targets: map[emitters.TargetKey]project.Target{
			key: {Output: "/out", Options: jsontext.Value(`{}`)},
		}}
		require.NoError(t, project.Validate(keyed), key)
	}
}

func TestValidate_RefusesWhatNoRunCanUse(t *testing.T) {
	t.Parallel()
	withTarget := func(key emitters.TargetKey, target project.Target) project.Project {
		valid := validProject()
		valid.Targets[key] = target
		return valid
	}
	object := jsontext.Value(`{}`)
	for _, tc := range []struct {
		name     string
		project  project.Project
		want     error
		contains string
	}{
		{name: "an empty key", project: withTarget("", project.Target{Output: "/k", Options: object}), contains: "target key"},
		{name: "an empty segment", project: withTarget("a//b", project.Target{Output: "/k", Options: object}), contains: "target key"},
		{name: "a leading dash", project: withTarget("-go", project.Target{Output: "/k", Options: object}), contains: "target key"},
		{name: "a segment's leading dash", project: withTarget("go/-x", project.Target{Output: "/k", Options: object}),
			contains: "target key"},
		{name: "an upper-case letter", project: withTarget("Go", project.Target{Output: "/k", Options: object}),
			contains: "target key"},
		{name: "a kernel package", project: withTarget("plan", project.Target{Output: "/k", Options: object}),
			contains: "kernel package"},
		{name: "a kernel package first", project: withTarget("manifest/go", project.Target{Output: "/k", Options: object}),
			contains: "kernel package"},
		{name: "an empty output", project: withTarget("zz", project.Target{Options: object}), contains: "not an absolute path"},
		{name: "a relative output", project: withTarget("zz", project.Target{Output: "out/zz", Options: object}),
			contains: "not an absolute path"},
		{name: "no options", project: withTarget("zz", project.Target{Output: "/zz"}), contains: "no JSON object"},
		{name: "options of a list", project: withTarget("zz", project.Target{Output: "/zz", Options: jsontext.Value(`[]`)}),
			contains: "no JSON object"},
		{name: "options naming a member twice",
			project:  withTarget("zz", project.Target{Output: "/zz", Options: jsontext.Value(`{"a":1,"a":2}`)}),
			contains: "no JSON object"},
		{name: "options not UTF-8",
			project:  withTarget("zz", project.Target{Output: "/zz", Options: jsontext.Value("{\"\xff\":1}")}),
			contains: "no JSON object"},
		{name: "one root", project: withTarget("zz", project.Target{Output: "/out/go", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "one root by the fold", project: withTarget("zz", project.Target{Output: "/OUT/Go", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "a root inside another", project: withTarget("zz", project.Target{Output: "/out/ts/inner", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "a root holding another by the fold", project: withTarget("zz", project.Target{Output: "/OUT", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "a root inside another by the fold",
			project: withTarget("zz", project.Target{Output: "/out/TS/inner", Options: object}), want: project.ErrOverlappingRoots},
		{name: "a root holding another", project: withTarget("zz", project.Target{Output: "/out", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "the file system's root", project: withTarget("zz", project.Target{Output: "/", Options: object}),
			want: project.ErrOverlappingRoots},
		{name: "a root uncleaned", project: withTarget("zz", project.Target{Output: "/out/./go/", Options: object}),
			want: project.ErrOverlappingRoots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := project.Validate(tc.project)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
		})
	}
}

// TestValidate_RefusesTheLeastPairOfKeysFirst holds the refusal to one on
// every run: among targets sharing a root, whether nested or equal among
// other targets, the two least keys are named.
func TestValidate_RefusesTheLeastPairOfKeysFirst(t *testing.T) {
	t.Parallel()
	t.Run("nested roots", func(t *testing.T) {
		t.Parallel()
		shared := project.Project{Targets: map[emitters.TargetKey]project.Target{
			"c": {Output: "/out", Options: jsontext.Value(`{}`)},
			"b": {Output: "/out/b", Options: jsontext.Value(`{}`)},
			"a": {Output: "/out/a", Options: jsontext.Value(`{}`)},
		}}
		for range 16 {
			err := project.Validate(shared)
			require.ErrorIs(t, err, project.ErrOverlappingRoots)
			assert.ErrorContains(t, err, `targets "a" and "c"`)
		}
	})
	t.Run("equal roots among many targets", func(t *testing.T) {
		t.Parallel()
		object := jsontext.Value(`{}`)
		targets := make(map[emitters.TargetKey]project.Target, 21)
		for index := range 8 {
			targets[emitters.TargetKey(fmt.Sprintf("a%02d", index))] = project.Target{
				Output: fmt.Sprintf("/z%02d", index), Options: object,
			}
			targets[emitters.TargetKey(fmt.Sprintf("c%02d", index))] = project.Target{
				Output: fmt.Sprintf("/a%02d", index), Options: object,
			}
		}
		for index := range 5 {
			targets[emitters.TargetKey(fmt.Sprintf("b%02d", index))] = project.Target{
				Output: "/m", Options: object,
			}
		}
		shared := project.Project{Targets: targets}
		for range 16 {
			err := project.Validate(shared)
			require.ErrorIs(t, err, project.ErrOverlappingRoots)
			assert.ErrorContains(t, err, `targets "b00" and "b01"`)
		}
	})
}

// TestValidate_QuotesAnOutputBounded holds an output past the bound to its
// last characters, which tell it from another root of the project.
func TestValidate_QuotesAnOutputBounded(t *testing.T) {
	t.Parallel()
	err := project.Validate(project.Project{Targets: map[emitters.TargetKey]project.Target{
		"go": {Output: strings.Repeat("x", 4096) + "/go", Options: jsontext.Value(`{}`)},
	}})
	require.ErrorContains(t, err, strconv.Quote("…"+strings.Repeat("x", 60)+"/go"))
	assert.NotContains(t, err.Error(), strings.Repeat("x", 61), "an output is quoted at most 64 characters long")

	err = project.Validate(project.Project{Targets: map[emitters.TargetKey]project.Target{
		"go": {Output: strings.Repeat("x", 4096) + "/go\xff", Options: jsontext.Value(`{}`)},
	}})
	assert.ErrorContains(t, err, `/go\xff"`, "a byte that is no UTF-8 stays itself")
}

func TestCheckReport_AdmitsOnlyTheUpgradeReports(t *testing.T) {
	t.Parallel()
	behind := func(code string) ir.Diagnostic {
		return ir.NewDiagnostic(ir.SeverityInfo, code, "moved", ir.Provenance{Source: ir.NoSource})
	}
	emptyRelated := behind(project.CodeProjectBehind)
	emptyRelated.Related = make([]ir.Related, 0, 2)
	require.NoError(t, project.CheckUpgradeReport(nil))
	require.NoError(t, project.CheckUpgradeReport([]ir.Diagnostic{
		behind(project.CodeProjectBehind), behind(plan.CodePolicyBehind), emptyRelated,
	}))

	warning := behind(plan.CodePolicyBehind)
	warning.Severity = ir.SeverityWarning
	sourced := behind(project.CodeProjectBehind)
	sourced.Provenance.Source = 0
	namedNode := behind(project.CodeProjectBehind)
	namedNode.Provenance.Node = "operation/listPets"
	longNode := behind(plan.CodePolicyBehind)
	longNode.Provenance.Node = strings.Repeat("x", 100) + "/tail"
	withRelated := behind(plan.CodePolicyBehind)
	withRelated.Related = []ir.Related{
		{Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: ir.NoSource, Node: "operation/listPets"}},
	}
	for _, tc := range []struct {
		name     string
		finding  ir.Diagnostic
		contains string
	}{
		{name: "another code", finding: behind("engine/other"), contains: "no upgrade report's code"},
		{name: "a target's", finding: behind("emitters/go/options-behind"), contains: "no upgrade report's code"},
		{name: "a warning", finding: warning, contains: "not info"},
		{name: "a named source", finding: sourced, contains: "not ir.NoSource"},
		{name: "a named node", finding: namedNode, contains: `names node "operation/listPets", where a project report reads no document`},
		{name: "a long node quoted by its tail", finding: longNode, contains: strconv.Quote("…" + strings.Repeat("x", 58) + "/tail")},
		{name: "related entries", finding: withRelated, contains: "carries 1 related entries, where a project report names no place in a document"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := project.CheckUpgradeReport([]ir.Diagnostic{behind(project.CodeProjectBehind), tc.finding})
			require.ErrorContains(t, err, "finding 1")
			assert.ErrorContains(t, err, tc.contains)
		})
	}
}
