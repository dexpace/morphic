// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/internal/costtest"
)

// TestResolve_CostIsLinearInMembersSharingAName holds the keys Resolve computes
// for n, 2n and 4n members rendering one compared key to linear growth, each
// member one key for its name and the duplicates one for the suffix the
// counter gives them: a search for a suffix from 2 each time computes
// n(n-1)/2 more, and a counter kept per spelling rather than per key one more
// for each spelling after the first.
func TestResolve_CostIsLinearInMembersSharingAName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		comparison naming.Comparison
		spellings  []string
	}{
		{"exact", naming.Exact, []string{"Response"}},
		{"folded", naming.Folded, []string{"Response"}},
		{"folded, two spellings of one key", naming.Folded, []string{"Response", "RESPONSE"}},
	} {
		scope, err := naming.NewScope(tc.comparison, nil)
		require.NoError(t, err)
		const n = 100
		sizes := [3]int{n, 2 * n, 4 * n}
		var counts [3]int
		for i, size := range sizes {
			members := make([]naming.Member, size)
			for j := range members {
				members[j] = naming.Member{ID: fmt.Sprintf("type/%04d", j), Name: naming.Name{Neutral: "response"},
					Rendered: naming.Rendered{Identifier: tc.spellings[j%len(tc.spellings)]}}
			}
			_, _, err = naming.Resolve(naming.CountingScope(scope, &counts[i]), tablesOf(t), members)
			require.NoError(t, err)
			assert.Equal(t, 2*size-1, counts[i], "%s: a key per name and one per suffix", tc.name)
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "keys computed")
	}
}
