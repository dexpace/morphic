// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestWithoutAllOfIndexText_DropsEachEntryIndex pins the text a class's
// representative is ordered by: each allOf entry's index dropped wherever an
// ID or a pointer in it writes one, and nothing else.
func TestWithoutAllOfIndexText_DropsEachEntryIndex(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`"type/anonymous/T/allOf/0/properties/p"`: `"type/anonymous/T/allOf/properties/p"`,
		`/T/allOf/12/allOf/3/q`:                   `/T/allOf/allOf/q`,
		`/T/allOf/properties/q`:                   `/T/allOf/properties/q`,
		`no entry`:                                `no entry`,
	} {
		assert.Equal(t, want, withoutAllOfIndexText(in), in)
	}
}
