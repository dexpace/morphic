// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package generation_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/generation"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

// configureLog records the keys whose Configure ran, in the order they ran.
type configureLog struct {
	keys []emitters.TargetKey
}

// fake returns a stable fake keyed key whose Configure records itself in log
// and reports nothing.
func (log *configureLog) fake(key emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{Key: key, Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
		log.keys = append(log.keys, key)
		return emitters.Configuration{Version: 1, Canonical: "{}"}, nil, nil
	}}
}

// registryOf registers each fake, failing t where one is refused.
func registryOf(t *testing.T, fakes ...emittertest.Fake) *emitters.Registry {
	t.Helper()
	registry := emitters.NewRegistry()
	for _, fake := range fakes {
		require.NoError(t, registry.Register(fake.Emitter()))
	}
	return registry
}

// projectOf returns a project under version 1's policy configuring each key
// with the options {}, each at an output root of its own.
func projectOf(t *testing.T, keys ...emitters.TargetKey) project.Config {
	t.Helper()
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	configured := project.Config{PlanPolicy: policy, Targets: map[emitters.TargetKey]project.Target{}}
	for _, key := range keys {
		configured.Targets[key] = project.Target{Output: "/out/" + string(key), Options: jsontext.Value(`{}`)}
	}
	return configured
}

func TestConfigure_BindsEachTargetInByteOrderOfKey(t *testing.T) {
	t.Parallel()
	var log configureLog
	registry := registryOf(t, log.fake("b"), log.fake("a"), log.fake("c"))
	configured, err := generation.Configure(t.Context(), registry, projectOf(t, "a", "b", "c"), []emitters.TargetKey{"b", "a"})
	require.NoError(t, err)
	assert.Equal(t, []emitters.TargetKey{"a", "b"}, log.keys, "configured in byte order, and only the targets named")
	assert.Empty(t, configured.Diagnostics(), "stable targets reporting nothing")
	assert.Equal(t, projectOf(t).PlanPolicy, configured.Policy(), "the project's policy")
}

// errRefused is a target's own refusal of its options.
var errRefused = errors.New("the options name no version")

// TestConfigure_RefusesInItsOrder holds each refusal Configure states
// (GitHub #2138) and its rank: a row breaking several rules draws the first
// that applies, and the configure log shows no target was configured before
// a key was refused.
func TestConfigure_RefusesInItsOrder(t *testing.T) {
	t.Parallel()
	shared := func(t *testing.T, keys ...emitters.TargetKey) project.Config {
		configured := projectOf(t, keys...)
		configured.Targets["zz-shared"] = project.Target{Output: "/out", Options: jsontext.Value(`{}`)}
		return configured
	}
	refusing := emittertest.Fake{Key: "refuses", Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
		return emitters.Configuration{}, nil, errRefused
	}}
	for _, tc := range []struct {
		name     string
		project  func(t *testing.T) project.Config
		targets  []emitters.TargetKey
		want     error
		contains string
	}{
		{name: "an empty list", project: func(t *testing.T) project.Config { return shared(t, "a") },
			targets: nil, want: generation.ErrNoTargets},
		{name: "a key named twice", project: func(t *testing.T) project.Config { return shared(t, "a") },
			targets: []emitters.TargetKey{"zz", "b", "a", "b", "zz"}, contains: `"b" is named twice`},
		{name: "the first repeat in the order given", project: func(t *testing.T) project.Config { return shared(t, "a") },
			targets: []emitters.TargetKey{"zz", "b", "zz", "b"}, contains: `"zz" is named twice`},
		{name: "a project Validate refuses", project: func(t *testing.T) project.Config { return shared(t, "a") },
			targets: []emitters.TargetKey{"zz", "a"}, want: project.ErrOverlappingRoots},
		{name: "an unknown key before an unconfigured one",
			project: func(t *testing.T) project.Config { return projectOf(t, "a") },
			targets: []emitters.TargetKey{"c-unconfigured", "b-unknown", "a"}, want: emitters.ErrUnknownTarget,
			contains: `"b-unknown"`},
		{name: "an unconfigured key before an unknown one",
			project: func(t *testing.T) project.Config { return projectOf(t, "a") },
			targets: []emitters.TargetKey{"c-unknown", "b-unconfigured", "a"}, want: generation.ErrUnconfiguredTarget,
			contains: "b-unconfigured"},
		{name: "a configuration a target refuses",
			project: func(t *testing.T) project.Config { return projectOf(t, "a", "refuses") },
			targets: []emitters.TargetKey{"refuses", "a"}, want: errRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var log configureLog
			registry := registryOf(t, log.fake("a"), log.fake("b-unconfigured"), log.fake("c-unconfigured"), refusing)
			configured, err := generation.Configure(t.Context(), registry, tc.project(t), tc.targets)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.ErrorContains(t, err, tc.contains)
			assert.Empty(t, configured.Diagnostics())
			if !errors.Is(err, errRefused) {
				assert.Empty(t, log.keys, "no target is configured while any key named is refused")
				return
			}
			_, _, direct := registry.Configure("refuses", []byte(`{}`))
			require.Error(t, direct)
			assert.Equal(t, direct.Error(), err.Error(), "the registry's error, as it is")
		})
	}
}

func TestConfigure_RefusesANilContextAndANilRegistry(t *testing.T) {
	t.Parallel()
	var noContext context.Context
	_, err := generation.Configure(noContext, registryOf(t), projectOf(t, "a"), []emitters.TargetKey{"a"})
	require.ErrorContains(t, err, "nil context")
	_, err = generation.Configure(t.Context(), nil, projectOf(t, "a"), []emitters.TargetKey{"a"})
	require.ErrorContains(t, err, "nil registry")
}

// TestConfigure_StopsBetweenTwoTargets cancels the run inside each target's
// Configure in turn, and holds the targets after it to staying unconfigured: a
// target's Configure is code the engine does not own and reads no context, so
// the stop is taken before the next.
func TestConfigure_StopsBetweenTwoTargets(t *testing.T) {
	t.Parallel()
	keys := []emitters.TargetKey{"a", "b", "c"}
	for index, stopping := range keys[:2] {
		t.Run(string(stopping), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			var log configureLog
			fakes := make([]emittertest.Fake, 0, len(keys))
			for _, key := range keys {
				fake := log.fake(key)
				configure := fake.Configure
				fake.Configure = func(raw []byte) (emitters.Configuration, []ir.Diagnostic, error) {
					if key == stopping {
						cancel()
					}
					return configure(raw)
				}
				fakes = append(fakes, fake)
			}

			configured, err := generation.Configure(ctx, registryOf(t, fakes...), projectOf(t, keys...), keys)
			require.ErrorIs(t, err, context.Canceled)
			assert.EqualError(t, err, fmt.Sprintf("generation: configure: stop before target %q: context canceled", keys[index+1]))
			assert.Equal(t, keys[:index+1], log.keys, "no target after the stop is configured")
			assert.Empty(t, cmp.Diff(generation.ConfiguredTargets{}.Diagnostics(), configured.Diagnostics()), "(-want +got)")
		})
	}
}

func TestConfigure_ListsTheTargetsACallerMayName(t *testing.T) {
	t.Parallel()
	var log configureLog
	hidden := log.fake("hidden")
	hidden.Capabilities.Lifecycle = emitters.LifecycleHidden
	registry := registryOf(t, log.fake("go"), hidden, log.fake("kotlin"))

	_, err := generation.Configure(t.Context(), registry, projectOf(t, "go"), []emitters.TargetKey{"gp"})
	require.ErrorIs(t, err, emitters.ErrUnknownTarget)
	assert.EqualError(t, err, `generation: configure: target "gp" (the targets are "go", "kotlin"): target is not registered`,
		"a hidden target is left out of every listing")

	_, err = generation.Configure(t.Context(), emitters.NewRegistry(), projectOf(t, "go"), []emitters.TargetKey{"go"})
	require.ErrorIs(t, err, emitters.ErrUnknownTarget)
	assert.EqualError(t, err, `generation: configure: target "go" (this build offers no target): target is not registered`)

	configured, err := generation.Configure(t.Context(), registry, projectOf(t, "hidden"), []emitters.TargetKey{"hidden"})
	require.NoError(t, err, "a hidden target runs when named")
	assert.Len(t, configured.Diagnostics(), 1)
}

// behind returns the upgrade report a fake keyed key's Configure returns.
func behind(key emitters.TargetKey) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityInfo, "emitters/"+string(key)+"/outdated-options-version", "moved",
		ir.Provenance{Source: ir.NoSource})
}

// reporting returns a fake keyed key, of lifecycle and successor, whose
// Configure reports behind(key).
func reporting(key emitters.TargetKey, lifecycle emitters.Lifecycle, successor emitters.TargetKey) emittertest.Fake {
	return emittertest.Fake{
		Key:          key,
		Capabilities: emitters.Capabilities{Lifecycle: lifecycle, Successor: successor},
		Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
			return emitters.Configuration{Version: 1, Canonical: "{}"}, []ir.Diagnostic{behind(key)}, nil
		},
	}
}

// warning returns the lifecycle warning code reports with message.
func warning(code, message string) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityWarning, code, message, ir.Provenance{Source: ir.NoSource})
}

func TestConfigure_ReportsEachTargetsLifecycleThenItsUpgradeReport(t *testing.T) {
	t.Parallel()
	registry := registryOf(t,
		reporting("u-sunset", emitters.LifecycleSunset, ""),
		reporting("t-sunset", emitters.LifecycleSunset, "s-stable"),
		reporting("s-stable", emitters.LifecycleStable, ""),
		reporting("h-hidden", emitters.LifecycleHidden, ""),
		reporting("e-experimental", emitters.LifecycleExperimental, ""),
	)
	keys := []emitters.TargetKey{"u-sunset", "t-sunset", "s-stable", "h-hidden", "e-experimental"}
	configured, err := generation.Configure(t.Context(), registry, projectOf(t, keys...), keys)
	require.NoError(t, err)

	want := []ir.Diagnostic{
		warning(generation.CodeTargetExperimental, `target "e-experimental" is experimental: its output may change in any release`),
		behind("e-experimental"),
		warning(generation.CodeTargetExperimental, `target "h-hidden" is hidden: its output may change in any release`),
		behind("h-hidden"),
		behind("s-stable"),
		warning(generation.CodeTargetSunset, `target "t-sunset" is being retired; generate its successor "s-stable" instead`),
		behind("t-sunset"),
		warning(generation.CodeTargetSunset, `target "u-sunset" is being retired`),
		behind("u-sunset"),
	}
	assert.Empty(t, cmp.Diff(want, configured.Diagnostics()), "(-want +got)")

	returned := configured.Diagnostics()
	returned[0].Code = "written"
	assert.Empty(t, cmp.Diff(want, configured.Diagnostics()), "Diagnostics returns a copy (-want +got)")
}

// TestConfigure_QuotesACallersKeyBounded holds the keys a caller names, and
// no registry has validated, to quotes at most 64 characters long.
func TestConfigure_QuotesACallersKeyBounded(t *testing.T) {
	t.Parallel()
	long := emitters.TargetKey(strings.Repeat("k", 4096))
	var log configureLog
	registry := registryOf(t, log.fake("a"))
	for _, targets := range [][]emitters.TargetKey{{long, long}, {"a", long}} {
		_, err := generation.Configure(t.Context(), registry, projectOf(t, "a"), targets)
		require.Error(t, err)
		assert.Contains(t, err.Error(), strconv.Quote(string(long[:64])))
		assert.NotContains(t, err.Error(), string(long[:65]))
	}
}

// TestConfigure_ListsARegisteredKeyWhole holds the targets an unknown key's
// refusal lists to their whole keys: each is registered, so valid.
func TestConfigure_ListsARegisteredKeyWhole(t *testing.T) {
	t.Parallel()
	registered := emitters.TargetKey(strings.Repeat("k", 70))
	var log configureLog
	registry := registryOf(t, log.fake(registered))
	_, err := generation.Configure(t.Context(), registry, projectOf(t, "x"), []emitters.TargetKey{"x"})
	require.ErrorIs(t, err, emitters.ErrUnknownTarget)
	assert.Contains(t, err.Error(), strconv.Quote(string(registered)))
}
