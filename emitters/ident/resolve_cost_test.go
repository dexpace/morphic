// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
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
		comparison ident.Comparison
		spellings  []string
	}{
		{"exact", ident.Exact, []string{"Response"}},
		{"folded", ident.Folded, []string{"Response"}},
		{"folded, two spellings of one key", ident.Folded, []string{"Response", "RESPONSE"}},
	} {
		scope, err := ident.NewScope(tc.comparison, nil, ident.EscapeUnderscore)
		require.NoError(t, err)
		const n = 100
		sizes := [3]int{n, 2 * n, 4 * n}
		var counts [3]int
		for i, size := range sizes {
			members := make([]ident.Member, size)
			for j := range members {
				members[j] = ident.Member{ID: fmt.Sprintf("type/%04d", j), Name: ident.Name{Neutral: "response"},
					Rendered: ident.Rendered{Identifier: tc.spellings[j%len(tc.spellings)]}}
			}
			_, _, err = ident.Resolve(ident.CountingScope(scope, &counts[i]), tablesOf(t), members)
			require.NoError(t, err)
			assert.Equal(t, 2*size-1, counts[i], "%s: a key per name and one per suffix", tc.name)
		}
		costtest.AssertMarginalGrowth(t, sizes, counts, "keys computed")
	}
}
