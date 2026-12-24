// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/internal/costtest"
)

// TestDecodeLayer_CostOfARefusalIsLinearInUnsortedLevels holds the bytes a
// refused layer allocates to linear growth as it nests n, 2n and 4n objects
// deep, each writing its members out of order: finding the fault to name by
// writing each object's text again at every level above it grows with the
// square. jsontext's Canonicalize does so in a buffer it keeps, which no count
// of bytes sees, and orders names otherwise, which
// TestDecodeLayer_RefusesTheFirstFaultInByteOrderOfName does. Not parallel: the
// count is the process's.
func TestDecodeLayer_CostOfARefusalIsLinearInUnsortedLevels(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, depth := range sizes {
		raw := []byte(`{"f":` + strings.Repeat(`{"b":"`+strings.Repeat("x", 64)+`","a":`, depth) + "null" + strings.Repeat("}", depth) + "}")
		counts[i] = costtest.FewestBytesAllocated(func() {
			_, err := options.DecodeLayer(member[any]{}, raw)
			require.ErrorIs(t, err, options.ErrNullMember)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
