// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestConstraints_KeywordTextSpellsEachKeyword pins KeywordText over every
// keyword: a number as written, a count in decimal and a text as it is, "" from
// an empty or a nil set, and whether the keyword holds a text either way. A
// value no constant names is set by none and holds no text.
func TestConstraints_KeywordTextSpellsEachKeyword(t *testing.T) {
	t.Parallel()
	type text struct {
		written string
		isText  bool
	}
	want := map[ir.ConstraintKeyword]text{
		ir.ConstraintKeywordMin:                {"1", false},
		ir.ConstraintKeywordExclusiveMin:       {"0", false},
		ir.ConstraintKeywordMax:                {"100", false},
		ir.ConstraintKeywordExclusiveMax:       {"101", false},
		ir.ConstraintKeywordMultipleOf:         {"5", false},
		ir.ConstraintKeywordPrecision:          {"10", false},
		ir.ConstraintKeywordScale:              {"2", false},
		ir.ConstraintKeywordMinLength:          {"1", false},
		ir.ConstraintKeywordMaxLength:          {"255", false},
		ir.ConstraintKeywordMinItems:           {"1", false},
		ir.ConstraintKeywordMaxItems:           {"10", false},
		ir.ConstraintKeywordMinProperties:      {"1", false},
		ir.ConstraintKeywordMaxProperties:      {"20", false},
		ir.ConstraintKeywordPattern:            {"^[a-z]+$", true},
		ir.ConstraintKeywordPatternMessage:     {"lowercase letters only", true},
		ir.ConstraintKeywordPatternMessage + 1: {"", false},
	}
	keywords := append(slices.Collect(ir.ConstraintKeywords()), ir.ConstraintKeywordPatternMessage+1)
	for _, keyword := range keywords {
		expected, ok := want[keyword]
		require.True(t, ok, "keyword %s has a row", keyword)
		written, isText := populatedConstraints().KeywordText(keyword)
		assert.Empty(t, cmp.Diff(expected, text{written, isText}, cmp.AllowUnexported(text{})), "%s (-want +got)", keyword)
		for _, unset := range []*ir.Constraints{{}, nil} {
			written, isText := unset.KeywordText(keyword)
			assert.Empty(t, cmp.Diff(text{"", expected.isText}, text{written, isText}, cmp.AllowUnexported(text{})),
				"%s unset in %v (-want +got)", keyword, unset)
		}
	}
}
