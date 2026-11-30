// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
