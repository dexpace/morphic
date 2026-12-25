// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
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

// TestDecodeLayer_CostOfALargeRawDefaultIsAFewCopies holds the bytes allocated
// for a default of n, 2n and 4n bytes of raw JSON to linear growth and to a few
// times its size: a copy looking at raw JSON a byte at a time is linear too, at
// hundreds of bytes for each. Not parallel: the count is the process's.
func TestDecodeLayer_CostOfALargeRawDefaultIsAFewCopies(t *testing.T) {
	costtest.UseOneProcessor(t)
	const n = 1 << 16
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		defaults := member[jsontext.Value]{F: jsontext.Value(`"` + strings.Repeat("x", size) + `"`)}
		counts[i] = costtest.FewestBytesAllocated(func() {
			_, err := options.DecodeLayer(defaults, []byte(`{}`))
			require.NoError(t, err)
		})
		assert.Less(t, counts[i], uint64(16*size), "bytes allocated to copy %d", size)
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
