// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
)

// TestConjunctIndex_EntryNamesOnlyAListedEntry pins Entry's comma-ok form: an
// index among the allOf's entries names that entry, the first among them,
// and neither the keywords beside the allOf nor an entry the flattened
// entries do not list names one.
func TestConjunctIndex_EntryNamesOnlyAListedEntry(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		place  annotation.ConjunctIndex
		want   int
		listed bool
	}{
		"the first entry":     {place: annotation.EntryConjunct(0), want: 0, listed: true},
		"a later entry":       {place: annotation.EntryConjunct(3), want: 3, listed: true},
		"beside the allOf":    {place: annotation.BesideAllOf},
		"an entry not listed": {place: annotation.UnlistedEntry},
		"zero value":          {place: annotation.ConjunctIndex(0)},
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
	assert.Equal(t, annotation.UnlistedEntry, annotation.ConjunctIndex(0), "the zero ConjunctIndex is UnlistedEntry")
	assert.NotEqual(t, annotation.BesideAllOf, annotation.UnlistedEntry, "the keywords beside the allOf and an unlisted entry are told apart")
}
