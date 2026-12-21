// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/internal/costtest"
)

// TestDecode_ReportCostIsLinearInTheDepth holds the bytes decoding a
// configuration one version behind allocates, its member nested n, 2n and 4n
// objects deep, to linear growth: a report reading each object's subtree again
// at each level grows with the square. Not parallel: the count is the
// process's.
func TestDecode_ReportCostIsLinearInTheDepth(t *testing.T) {
	costtest.UseOneProcessor(t)
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{Raw: jsontext.Value(`{"a":0}`)}},
		{Defaults: ordered{Raw: jsontext.Value(`{"a":1}`)}},
	}}
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, depth := range sizes {
		nested := strings.Repeat(`{"a":`, depth) + "1" + strings.Repeat("}", depth)
		raw := []byte(`{"version":1,"rows":{"k":"v"},"raw":` + nested + `}`)
		_, _, report, err := options.Decode(schema, raw, behindCode)
		require.NoError(t, err)
		require.Empty(t, report, "the configuration sets what moved")
		counts[i] = costtest.FewestBytesAllocated(func() { _, _, _, _ = options.Decode(schema, raw, behindCode) })
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}

// TestDecode_ReportCostIsLinearInWidthAndDepthTogether holds the bytes
// decoding a configuration one version behind allocates to linear growth as
// its raw member nests n, 2n and 4n objects deep with a leaf at every level
// and as many leaves again at the bottom: a report spelling each leaf's
// pointer whole grows with their product. Not parallel: the count is the
// process's.
func TestDecode_ReportCostIsLinearInWidthAndDepthTogether(t *testing.T) {
	costtest.UseOneProcessor(t)
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{Raw: jsontext.Value(`{"a":0}`)}},
		{Defaults: ordered{Raw: jsontext.Value(`{"a":1}`)}},
	}}
	const n = 128
	sizes := [3]int{n, 2 * n, 4 * n}
	var counts [3]uint64
	for i, size := range sizes {
		var nested strings.Builder
		for range size {
			nested.WriteString(`{"leaf":1,"a":`)
		}
		nested.WriteString("{")
		for leaf := range size {
			if leaf > 0 {
				nested.WriteString(",")
			}
			nested.WriteString(`"l` + strconv.Itoa(leaf) + `":1`)
		}
		nested.WriteString("}" + strings.Repeat("}", size))
		raw := []byte(`{"version":1,"rows":{"k":"v"},"raw":` + nested.String() + `}`)
		_, _, report, err := options.Decode(schema, raw, behindCode)
		require.NoError(t, err)
		require.Empty(t, report, "the configuration sets what moved")
		counts[i] = costtest.FewestBytesAllocated(func() { _, _, _, _ = options.Decode(schema, raw, behindCode) })
	}
	costtest.AssertMarginalGrowth(t, sizes, counts, "bytes allocated")
}
