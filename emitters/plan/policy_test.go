// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestPolicy_RoundTripsThroughJSON holds a policy to being data (T-31): it
// decodes back to the value it encoded from.
func TestPolicy_RoundTripsThroughJSON(t *testing.T) {
	t.Parallel()
	for _, policy := range singleSwitchPolicies() {
		raw, err := json.Marshal(policy, ir.CanonicalOptions())
		require.NoError(t, err)
		var decoded plan.Policy
		require.NoError(t, json.Unmarshal(raw, &decoded))
		assert.Equal(t, policy, decoded, "%s", raw)
	}
}

// TestDecodePolicy_PinsEachVersion holds each version's defaults to a golden
// of their own (docs/emitters/contract/options.md): a configuration stating
// only its version decodes to them, so a default changed in place, rather than
// in a new version, fails here. -update rewrites the goldens.
func TestDecodePolicy_PinsEachVersion(t *testing.T) {
	t.Parallel()
	require.Positive(t, plan.PolicyVersions())
	for version := 1; version <= plan.PolicyVersions(); version++ {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			t.Parallel()
			policy, stated, _, err := plan.DecodePolicy(fmt.Appendf(nil, `{"version":%d}`, version))
			require.NoError(t, err)
			assert.Equal(t, version, stated)

			defaults, err := plan.DefaultPolicy(version)
			require.NoError(t, err)
			assert.Equal(t, defaults, policy, "DefaultPolicy is what a configuration stating only its version decodes to")

			raw, err := json.Marshal(policy, json.Deterministic(true), jsontext.WithIndent("  "))
			require.NoError(t, err)
			irtest.CompareBytes(t, filepath.Join("testdata", "policy", fmt.Sprintf("v%d.json", version)), append(raw, '\n'))
		})
	}
}

func TestDefaultPolicy_VersionOneHoldsTheDocumentedDefaults(t *testing.T) {
	t.Parallel()
	got, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	assert.Equal(t, plan.Policy{OpenUnions: true, OpenEnums: true, ProtocolEffects: true}, got,
		"docs/emitters/plan/policy.md turns each heuristic on but StrictExclusive")
	assert.NotEqual(t, plan.Policy{}, got, "the zero policy is not the default")
}

func TestDefaultPolicy_RefusesAVersionItDoesNotHold(t *testing.T) {
	t.Parallel()
	for _, version := range []int{0, -1} {
		got, err := plan.DefaultPolicy(version)
		require.ErrorContains(t, err, "versions run from 1")
		assert.NotErrorIs(t, err, options.ErrNewerVersion)
		assert.Equal(t, plan.Policy{}, got)
	}
	got, err := plan.DefaultPolicy(plan.PolicyVersions() + 1)
	require.ErrorIs(t, err, options.ErrNewerVersion)
	assert.Equal(t, plan.Policy{}, got)
}

// TestDecodePolicy_ReadsAConfigurationOverItsVersionsDefaults holds a
// configuration stating the last version to that version's defaults with the
// members it states in their place, and one stating a later version, no
// version or a member the policy lacks to its refusal. It reads the last
// version from the schema, so a version added there fails its own golden alone.
func TestDecodePolicy_ReadsAConfigurationOverItsVersionsDefaults(t *testing.T) {
	t.Parallel()
	last := plan.PolicyVersions()
	want, err := plan.DefaultPolicy(last)
	require.NoError(t, err)
	want.OpenEnums, want.StrictExclusive = !want.OpenEnums, !want.StrictExclusive
	got, stated, report, err := plan.DecodePolicy(fmt.Appendf(nil, `{"version":%d,"openEnums":%t,"strictExclusive":%t}`,
		last, want.OpenEnums, want.StrictExclusive))
	require.NoError(t, err)
	assert.Equal(t, last, stated)
	assert.Empty(t, report)
	assert.Equal(t, want, got)

	for raw, refusal := range map[string]error{
		`{}`:                                  options.ErrInvalidVersion,
		`{"openUnions":true}`:                 options.ErrInvalidVersion,
		fmt.Sprintf(`{"version":%d}`, last+1): options.ErrNewerVersion,
		`{"version":1,"openEnums":null}`:      options.ErrNullMember,
		`{"version":1,"firstPage":1}`:         json.ErrUnknownName,
		`{"version":1,"OpenEnums":false}`:     json.ErrUnknownName,
	} {
		got, stated, report, err = plan.DecodePolicy([]byte(raw))
		require.ErrorIs(t, err, refusal, raw)
		assert.Zero(t, stated, raw)
		assert.Empty(t, report, raw)
		assert.Equal(t, plan.Policy{}, got, raw)
	}
}
