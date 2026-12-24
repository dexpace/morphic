// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project_test

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine/project"
)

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
		for range 128 {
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
		for range 128 {
			err := project.Validate(shared)
			require.ErrorIs(t, err, project.ErrOverlappingRoots)
			assert.ErrorContains(t, err, `targets "b00" and "b01"`)
		}
	})
}

// TestValidate_FindsRootsThatSortApartAsStrings holds roots one inside another
// to a refusal where a third sorts between them as a string: "-" sorts before
// "/", so /sdk-x comes between /sdk and /sdk/go, which its segments do not.
func TestValidate_FindsRootsThatSortApartAsStrings(t *testing.T) {
	t.Parallel()
	object := jsontext.Value(`{}`)
	err := project.Validate(project.Project{Targets: map[emitters.TargetKey]project.Target{
		"a": {Output: "/sdk", Options: object},
		"b": {Output: "/sdk-x", Options: object},
		"c": {Output: "/sdk/go", Options: object},
	}})
	require.ErrorIs(t, err, project.ErrOverlappingRoots)
	assert.ErrorContains(t, err, `targets "a" and "c"`)
}

// TestValidate_QuotesAKeyBounded holds a key, however long and however valid,
// to its first 64 characters in each refusal that names it.
func TestValidate_QuotesAKeyBounded(t *testing.T) {
	t.Parallel()
	long, object := emitters.TargetKey(strings.Repeat("k", 4096)), jsontext.Value(`{}`)
	quoted := strconv.Quote(strings.Repeat("k", 64))
	for name, tc := range map[string]struct {
		targets  map[emitters.TargetKey]project.Target
		contains string
	}{
		"a key breaking the rule": {map[emitters.TargetKey]project.Target{long + "K": {Output: "/out", Options: object}},
			"target key " + quoted},
		"a target's fault": {map[emitters.TargetKey]project.Target{long: {Output: "out", Options: object}},
			"target " + quoted + ": output"},
		"two roots overlapping": {map[emitters.TargetKey]project.Target{
			long: {Output: "/out", Options: object}, long + "k": {Output: "/out/go", Options: object},
		}, "targets " + quoted + " and " + quoted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := project.Validate(project.Project{Targets: tc.targets})
			require.ErrorContains(t, err, tc.contains)
			assert.Less(t, len(err.Error()), 1024, "no key is quoted whole")
		})
	}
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
