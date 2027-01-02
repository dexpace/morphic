// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
)

func TestRuneSet_Contains(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	lowerLatin, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 'a', Last: 'z'}})
	require.NoError(t, err)
	both, err := ident.NewRuneSet([]ident.Category{ident.Digit}, []ident.RuneRange{{First: 'a', Last: 'z'}})
	require.NoError(t, err)
	for _, tc := range []struct {
		name      string
		set       ident.RuneSet
		tables    ident.CaseTables
		character rune
		want      bool
	}{
		{"a mark in {Mark}", marks(t), tables, '\u0301', true},
		{"a letter in {Mark}", marks(t), tables, 'a', false},
		{"a range's first", lowerLatin, tables, 'a', true},
		{"a range's last", lowerLatin, tables, 'z', true},
		{"before a range", lowerLatin, tables, '`', false},
		{"after a range", lowerLatin, tables, '{', false},
		{"a category of a set holding both", both, tables, '٣', true},
		{"a range of a set holding both", both, tables, 'q', true},
		{"neither of a set holding both", both, tables, 'Q', false},
		{"the zero set", ident.RuneSet{}, tables, 'a', false},
		{"a category under the zero tables", marks(t), ident.CaseTables{}, '\u0301', false},
		{"a range under the zero tables", lowerLatin, ident.CaseTables{}, 'q', true},
	} {
		assert.Equal(t, tc.want, tc.set.Contains(tc.tables, tc.character), tc.name)
	}
}

func TestNewRuneSet_Refuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		categories []ident.Category
		ranges     []ident.RuneRange
	}{
		{"the zero category", []ident.Category{0}, nil},
		{"a category past the four", []ident.Category{ident.Mark + 1}, nil},
		{"a known category beside an unknown one", []ident.Category{ident.Mark, 99}, nil},
		{"a range ending before it starts", nil, []ident.RuneRange{{First: 'z', Last: 'a'}}},
		{"a range starting below Unicode", nil, []ident.RuneRange{{First: -1, Last: 'a'}}},
		{"a range ending past Unicode", nil, []ident.RuneRange{{First: 'a', Last: unicode.MaxRune + 1}}},
		{"a range starting past Unicode", nil, []ident.RuneRange{{First: unicode.MaxRune + 1, Last: unicode.MaxRune + 2}}},
	} {
		set, err := ident.NewRuneSet(tc.categories, tc.ranges)
		require.ErrorIs(t, err, ident.ErrInvalidRole, tc.name)
		assert.False(t, set.Contains(caseTables(t), 'a'), "%s: a refusal returns the zero set", tc.name)
	}
}

func TestNewRuneSet_TakesUnicodesFirstAndLastCodePoints(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	set, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 0, Last: 0}, {First: unicode.MaxRune, Last: unicode.MaxRune}})
	require.NoError(t, err)
	assert.True(t, set.Contains(tables, 0), "U+0000")
	assert.True(t, set.Contains(tables, unicode.MaxRune), "U+10FFFF")
	assert.False(t, set.Contains(tables, 1))
}

func TestNewRuneSet_SortsAndMergesItsRanges(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	ranges := []ident.RuneRange{
		{First: 'm', Last: 'p'}, {First: 'a', Last: 'c'}, {First: 'b', Last: 'f'}, {First: 'g', Last: 'h'},
		{First: 'n', Last: 'n'}, {First: 'x', Last: 'x'}, {First: 'j', Last: 'k'},
	}
	given := slices.Clone(ranges)
	set, err := ident.NewRuneSet(nil, ranges)
	require.NoError(t, err)
	var held []rune
	for character := rune('a'); character <= 'z'; character++ {
		if set.Contains(tables, character) {
			held = append(held, character)
		}
	}
	assert.Equal(t, []rune("abcdefghjkmnopx"), held, "unsorted, overlapping, touching and one-apart ranges")
	assert.Equal(t, given, ranges, "the caller's ranges are left as they were")
	_, merged := ident.RuneSetParts(set)
	assert.Equal(t, []ident.RuneRange{{First: 'a', Last: 'h'}, {First: 'j', Last: 'k'}, {First: 'm', Last: 'p'}, {First: 'x', Last: 'x'}}, merged,
		"overlapping and touching ranges merged, which Holds' answers do not show, and a range a character apart from another kept apart")

	nested, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 'b', Last: 'c'}, {First: 'a', Last: 'z'}})
	require.NoError(t, err)
	for _, character := range "abcxyz" {
		assert.True(t, nested.Contains(tables, character), "%c: a range inside another, which a search of the two apart misses", character)
	}
}

// TestNewRuneSet_StoresEachPairOfRangesAsTheirSmallestCover builds a set of
// each pair of ranges within a to g, in either order, and holds what it stores
// to the fewest sorted ranges covering the characters the pair names, derived
// from those characters, so every distance between two ranges is held at once:
// one inside the other, overlapping, sharing an end, touching, a character
// apart and further.
func TestNewRuneSet_StoresEachPairOfRangesAsTheirSmallestCover(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	var spans []ident.RuneRange
	for first := 'a'; first <= 'g'; first++ {
		for last := first; last <= 'g'; last++ {
			spans = append(spans, ident.RuneRange{First: first, Last: last})
		}
	}
	const mostReported = 10
	var disagreements []string
	for _, left := range spans {
		for _, right := range spans {
			if len(disagreements) >= mostReported {
				break
			}
			set, err := ident.NewRuneSet(nil, []ident.RuneRange{left, right})
			require.NoError(t, err)
			pair := rangesText([]ident.RuneRange{left}) + " and " + rangesText([]ident.RuneRange{right})
			var cover []ident.RuneRange
			for character := 'a' - 1; character <= 'h'; character++ {
				named := (left.First <= character && character <= left.Last) || (right.First <= character && character <= right.Last)
				if set.Contains(tables, character) != named {
					disagreements = append(disagreements, fmt.Sprintf("%s: Holds answers %t for %U", pair, !named, character))
				}
				switch last := len(cover) - 1; {
				case !named:
				case last >= 0 && cover[last].Last == character-1:
					cover[last].Last = character
				default:
					cover = append(cover, ident.RuneRange{First: character, Last: character})
				}
			}
			if _, stored := ident.RuneSetParts(set); !slices.Equal(stored, cover) {
				disagreements = append(disagreements, fmt.Sprintf("%s: stored %s, the smallest cover %s", pair, rangesText(stored), rangesText(cover)))
			}
		}
	}
	assert.Empty(t, strings.Join(disagreements[:min(len(disagreements), mostReported)], "\n"),
		"pairs of ranges a set answers or stores otherwise than their smallest cover")
}

// rangesText returns ranges as U+xxxx..U+xxxx text, one after another.
func rangesText(ranges []ident.RuneRange) string {
	texts := make([]string, 0, len(ranges))
	for _, span := range ranges {
		texts = append(texts, fmt.Sprintf("%U..%U", span.First, span.Last))
	}
	return strings.Join(texts, " ")
}

// TestNewRuneSet_KeepsEachCategoryOnce holds the set to its categories sorted,
// each once, which Holds answers alike without but reads one by one.
func TestNewRuneSet_KeepsEachCategoryOnce(t *testing.T) {
	t.Parallel()
	set, err := ident.NewRuneSet([]ident.Category{ident.Mark, ident.Letter, ident.Mark}, nil)
	require.NoError(t, err)
	categories, _ := ident.RuneSetParts(set)
	assert.Equal(t, []ident.Category{ident.Letter, ident.Mark}, categories)
}

func TestNewRuneSet_KeepsNoArgument(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	categories := []ident.Category{ident.Digit}
	ranges := []ident.RuneRange{{First: 'a', Last: 'c'}}
	set, err := ident.NewRuneSet(categories, ranges)
	require.NoError(t, err)
	categories[0] = ident.Mark
	ranges[0] = ident.RuneRange{First: 'x', Last: 'z'}
	assert.True(t, set.Contains(tables, '7'), "a digit, though the caller's category is now Mark")
	assert.True(t, set.Contains(tables, 'b'), "b, though the caller's range is now x..z")
	assert.False(t, set.Contains(tables, 'y'))
}
