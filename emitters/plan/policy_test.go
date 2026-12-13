// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
)

// TestPolicy_RoundTripsThroughJSON holds a policy to being data (T-31): it
// decodes back to the value it encoded from.
func TestPolicy_RoundTripsThroughJSON(t *testing.T) {
	t.Parallel()
	for _, policy := range []plan.Policy{{}, {StrictExclusive: true}} {
		raw, err := json.Marshal(policy, ir.CanonicalOptions())
		require.NoError(t, err)
		var decoded plan.Policy
		require.NoError(t, json.Unmarshal(raw, &decoded))
		assert.Equal(t, policy, decoded, "%s", raw)
	}
}
