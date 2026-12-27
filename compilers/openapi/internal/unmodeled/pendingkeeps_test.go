// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
)

// TestConjunctIndex_EntryNamesOnlyAListedEntry pins Entry's comma-ok form: an
// index among the allOf's entries names that entry, the first among them,
// and neither the keywords beside the allOf nor an entry the flattened
// entries do not list names one.
func TestConjunctIndex_EntryNamesOnlyAListedEntry(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		place  unmodeled.ConjunctIndex
		want   int
		listed bool
	}{
		"the first entry":     {place: unmodeled.EntryConjunct(0), want: 0, listed: true},
		"a later entry":       {place: unmodeled.EntryConjunct(3), want: 3, listed: true},
		"beside the allOf":    {place: unmodeled.BesideAllOf},
		"an entry not listed": {place: unmodeled.UnlistedEntry},
		"zero value":          {place: unmodeled.ConjunctIndex(0)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			index, listed := tc.place.Entry()
			assert.Equal(t, tc.listed, listed)
			if tc.listed {
				assert.Equal(t, tc.want, index)
			}
		})
	}
	assert.Equal(t, unmodeled.UnlistedEntry, unmodeled.ConjunctIndex(0), "the zero ConjunctIndex is UnlistedEntry")
	assert.NotEqual(t, unmodeled.BesideAllOf, unmodeled.UnlistedEntry, "the keywords beside the allOf and an unlisted entry are told apart")
}
