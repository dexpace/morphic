// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKeywordBinds_NamesTheKindEachKeywordBounds pins which value each keyword
// bounds, the arms no conflict reaches among them, since a length or a count
// meets any other: a conflicting one would cap only a value of its own kind.
func TestKeywordBinds_NamesTheKindEachKeywordBounds(t *testing.T) {
	t.Parallel()
	for keyword, kinds := range map[ConstraintKeyword][]ValueKind{
		ConstraintKeywordMin:                {ValueNumber},
		ConstraintKeywordPrecision:          {ValueNumber},
		ConstraintKeywordMinLength:          {ValueString, ValueBytes},
		ConstraintKeywordMaxLength:          {ValueString, ValueBytes},
		ConstraintKeywordPattern:            {ValueString},
		ConstraintKeywordPatternMessage:     {ValueString},
		ConstraintKeywordMinItems:           {ValueList},
		ConstraintKeywordMaxItems:           {ValueList},
		ConstraintKeywordMinProperties:      {ValueObject},
		ConstraintKeywordMaxProperties:      {ValueObject},
		ConstraintKeywordPatternMessage + 1: nil,
	} {
		for _, kind := range []ValueKind{ValueNumber, ValueString, ValueBytes, ValueList, ValueObject, ValueNull} {
			want := false
			for _, binds := range kinds {
				want = want || binds == kind
			}
			assert.Equal(t, want, keywordBinds(keyword, kind), "keyword %d on %s", keyword, kind)
		}
	}
}

// TestNumericOrder_OrdersNoValueBesideANumberAnInfinityOrNaN pins numericOrder's
// answers: a number by its decimal, each infinity past every limit on its side,
// and NaN, any other kind and a kind no Value holds ordered against none.
func TestNumericOrder_OrdersNoValueBesideANumberAnInfinityOrNaN(t *testing.T) {
	t.Parallel()
	two, err := ParseDecimal("2")
	require.NoError(t, err)
	three, err := ParseDecimal("3")
	require.NoError(t, err)
	for _, tc := range []struct {
		kind    ValueKind
		order   int
		ordered bool
	}{
		{ValueNumber, -1, true}, {ValueInfinity, 1, true}, {ValueNegativeInfinity, -1, true},
		{ValueNaN, 0, false}, {ValueString, 0, false}, {ValueKind("unheard-of"), 0, false},
	} {
		order, ordered := numericOrder(tc.kind, two, three)
		assert.Equal(t, tc.order, order, "%s", tc.kind)
		assert.Equal(t, tc.ordered, ordered, "%s", tc.kind)
	}
}
