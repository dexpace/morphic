// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project_test

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/pathfold"
)

// directory is where the tests' project files lie: absolute, and never the
// working directory, so a root resolved against that is told apart.
const directory = "/projects/acme/config"

// withTargets returns a project file stating the last version of the project's
// configuration and of its plan's, whose targets member is targets, raw JSON.
func withTargets(targets string) []byte {
	return fmt.Appendf(nil, `{"version":%d,"planPolicy":{"version":%d},"targets":%s}`,
		project.ProjectVersions(), lastPolicyVersion(), targets)
}

// lastPolicyVersion returns the last version of the plan's policy: the one
// before the first DefaultPolicy refuses, since only plan's own tests can
// count them.
func lastPolicyVersion() int {
	var last int
	for {
		if _, err := plan.DefaultPolicy(last + 1); err != nil {
			return last
		}
		last++
	}
}

// defaultPolicy returns the defaults of the policy's last version.
func defaultPolicy(t *testing.T) plan.Policy {
	t.Helper()
	policy, err := plan.DefaultPolicy(lastPolicyVersion())
	require.NoError(t, err)
	return policy
}

func TestDecode_ReadsAProject(t *testing.T) {
	t.Parallel()
	policy := defaultPolicy(t)
	policy.OpenEnums = !policy.OpenEnums
	got, report, err := project.Decode(fmt.Appendf(nil, `{
		"version": %d,
		"planPolicy": {"version": %d, "openEnums": %t},
		"targets": {
			"go": {"output": "sdk/go", "options": {"version": 1}},
			"mock/go": {"output": "/abs/../mock", "options": {}}
		}
	}`, project.ProjectVersions(), lastPolicyVersion(), policy.OpenEnums), directory)
	require.NoError(t, err)
	assert.Empty(t, report, "every configuration states its last version")
	want := project.Config{PlanPolicy: policy, Targets: map[emitters.TargetKey]project.Target{
		"go":      {Output: "/projects/acme/config/sdk/go", Options: jsontext.Value(`{"version":1}`)},
		"mock/go": {Output: "/mock", Options: jsontext.Value(`{}`)},
	}}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
}

func TestDecode_AdmitsAProjectOfNoTargets(t *testing.T) {
	t.Parallel()
	written := withTargets(`{}`)
	absent := bytes.Replace(written, []byte(`,"targets":{}`), nil, 1)
	require.Less(t, len(absent), len(written))
	for _, raw := range [][]byte{absent, written} {
		got, report, err := project.Decode(raw, directory)
		require.NoError(t, err, "%s", raw)
		assert.Empty(t, report, "%s", raw)
		assert.Empty(t, got.Targets, "%s", raw)
		assert.Equal(t, defaultPolicy(t), got.PlanPolicy, "%s", raw)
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
		{name: "no version", raw: []byte(`{"planPolicy":{"version":1}}`), want: options.ErrInvalidVersion},
		{name: "a version past the last", raw: fmt.Appendf(nil, `{"version":%d,"planPolicy":{"version":1}}`, project.ProjectVersions()+1),
			want: options.ErrNewerVersion},
		{name: "an unknown member", raw: []byte(`{"version":1,"planPolicy":{"version":1},"output":"x"}`)},
		{name: "a member in another case", raw: []byte(`{"version":1,"PlanPolicy":{"version":1}}`)},
		{name: "no planPolicy", raw: []byte(`{"version":1}`), contains: `no "planPolicy" member, so no policy anyone chose; write "planPolicy": {"version": 1}`},
		{name: "a null planPolicy", raw: []byte(`{"version":1,"planPolicy":null}`), want: options.ErrNullMember},
		{name: "a planPolicy stating no version", raw: []byte(`{"version":1,"planPolicy":{}}`), want: options.ErrInvalidVersion},
		{name: "a planPolicy member it does not know", raw: []byte(`{"version":1,"planPolicy":{"version":1,"x":1}}`),
			contains: "planPolicy:"},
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
			assert.Empty(t, cmp.Diff(project.Config{}, got), "(-want +got)")
		})
	}
}

// TestDecode_RefusesTheLeastKeyFirst holds Decode's refusal to one on every
// run: of two targets each refused, the lesser key is named.
func TestDecode_RefusesTheLeastKeyFirst(t *testing.T) {
	t.Parallel()
	raw := withTargets(`{"zz":{"output":"","options":{}},"mm":{"output":"x","options":1},"aa":{"output":"","options":{}}}`)
	for range 128 {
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
	require.NoError(t, project.ValidateUpgradeReport(report))
}
