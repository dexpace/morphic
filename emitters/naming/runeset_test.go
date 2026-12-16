// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
)

func TestRuneSet_Holds(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	lowerLatin, err := naming.NewRuneSet(nil, []naming.RuneRange{{First: 'a', Last: 'z'}})
	require.NoError(t, err)
	both, err := naming.NewRuneSet([]naming.Category{naming.Digit}, []naming.RuneRange{{First: 'a', Last: 'z'}})
	require.NoError(t, err)
	for _, tc := range []struct {
		name      string
		set       naming.RuneSet
		tables    naming.CaseTables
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
		{"the zero set", naming.RuneSet{}, tables, 'a', false},
		{"a category under the zero tables", marks(t), naming.CaseTables{}, '\u0301', false},
		{"a range under the zero tables", lowerLatin, naming.CaseTables{}, 'q', true},
	} {
		assert.Equal(t, tc.want, tc.set.Holds(tc.tables, tc.character), tc.name)
	}
}

func TestNewRuneSet_Refuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		categories []naming.Category
		ranges     []naming.RuneRange
	}{
		{"the zero category", []naming.Category{0}, nil},
		{"a category past the four", []naming.Category{naming.Mark + 1}, nil},
		{"a known category beside an unknown one", []naming.Category{naming.Mark, 99}, nil},
		{"a range ending before it starts", nil, []naming.RuneRange{{First: 'z', Last: 'a'}}},
		{"a range starting below Unicode", nil, []naming.RuneRange{{First: -1, Last: 'a'}}},
		{"a range ending past Unicode", nil, []naming.RuneRange{{First: 'a', Last: unicode.MaxRune + 1}}},
		{"a range starting past Unicode", nil, []naming.RuneRange{{First: unicode.MaxRune + 1, Last: unicode.MaxRune + 2}}},
	} {
		set, err := naming.NewRuneSet(tc.categories, tc.ranges)
		require.ErrorIs(t, err, naming.ErrRole, tc.name)
		assert.False(t, set.Holds(caseTables(t), 'a'), "%s: a refusal returns the zero set", tc.name)
	}
}

func TestNewRuneSet_TakesUnicodesFirstAndLastCodePoints(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	set, err := naming.NewRuneSet(nil, []naming.RuneRange{{First: 0, Last: 0}, {First: unicode.MaxRune, Last: unicode.MaxRune}})
	require.NoError(t, err)
	assert.True(t, set.Holds(tables, 0), "U+0000")
	assert.True(t, set.Holds(tables, unicode.MaxRune), "U+10FFFF")
	assert.False(t, set.Holds(tables, 1))
}

func TestNewRuneSet_SortsAndMergesItsRanges(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	ranges := []naming.RuneRange{
		{First: 'm', Last: 'p'}, {First: 'a', Last: 'c'}, {First: 'b', Last: 'f'}, {First: 'g', Last: 'h'},
		{First: 'n', Last: 'n'}, {First: 'x', Last: 'x'}, {First: 'j', Last: 'k'},
	}
	given := slices.Clone(ranges)
	set, err := naming.NewRuneSet(nil, ranges)
	require.NoError(t, err)
	var held []rune
	for character := rune('a'); character <= 'z'; character++ {
		if set.Holds(tables, character) {
			held = append(held, character)
		}
	}
	assert.Equal(t, []rune("abcdefghjkmnopx"), held, "unsorted, overlapping, touching and one-apart ranges")
	assert.Equal(t, given, ranges, "the caller's ranges are left as they were")
	_, merged := naming.RuneSetParts(set)
	assert.Equal(t, []naming.RuneRange{{First: 'a', Last: 'h'}, {First: 'j', Last: 'k'}, {First: 'm', Last: 'p'}, {First: 'x', Last: 'x'}}, merged,
		"overlapping and touching ranges merged, which Holds' answers do not show, and a range a character apart from another kept apart")

	nested, err := naming.NewRuneSet(nil, []naming.RuneRange{{First: 'b', Last: 'c'}, {First: 'a', Last: 'z'}})
	require.NoError(t, err)
	for _, character := range "abcxyz" {
		assert.True(t, nested.Holds(tables, character), "%c: a range inside another, which a search of the two apart misses", character)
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
	var spans []naming.RuneRange
	for first := 'a'; first <= 'g'; first++ {
		for last := first; last <= 'g'; last++ {
			spans = append(spans, naming.RuneRange{First: first, Last: last})
		}
	}
	const mostReported = 10
	var disagreements []string
	for _, left := range spans {
		if len(disagreements) >= mostReported {
			break
		}
		for _, right := range spans {
			if len(disagreements) >= mostReported {
				break
			}
			set, err := naming.NewRuneSet(nil, []naming.RuneRange{left, right})
			require.NoError(t, err)
			pair := rangesText([]naming.RuneRange{left}) + " and " + rangesText([]naming.RuneRange{right})
			var cover []naming.RuneRange
			for character := 'a' - 1; character <= 'h'; character++ {
				named := (left.First <= character && character <= left.Last) || (right.First <= character && character <= right.Last)
				if set.Holds(tables, character) != named {
					disagreements = append(disagreements, fmt.Sprintf("%s: Holds answers %t for %U", pair, !named, character))
				}
				switch last := len(cover) - 1; {
				case !named:
				case last >= 0 && cover[last].Last == character-1:
					cover[last].Last = character
				default:
					cover = append(cover, naming.RuneRange{First: character, Last: character})
				}
			}
			if _, stored := naming.RuneSetParts(set); !slices.Equal(stored, cover) {
				disagreements = append(disagreements, fmt.Sprintf("%s: stored %s, the smallest cover %s", pair, rangesText(stored), rangesText(cover)))
			}
		}
	}
	assert.Empty(t, strings.Join(disagreements[:min(len(disagreements), mostReported)], "\n"),
		"pairs of ranges a set answers or stores otherwise than their smallest cover")
}

// rangesText returns ranges as U+xxxx..U+xxxx text, one after another.
func rangesText(ranges []naming.RuneRange) string {
	spelled := make([]string, 0, len(ranges))
	for _, span := range ranges {
		spelled = append(spelled, fmt.Sprintf("%U..%U", span.First, span.Last))
	}
	return strings.Join(spelled, " ")
}

// TestNewRuneSet_KeepsEachCategoryOnce holds the set to its categories sorted,
// each once, which Holds answers alike without but reads one by one.
func TestNewRuneSet_KeepsEachCategoryOnce(t *testing.T) {
	t.Parallel()
	set, err := naming.NewRuneSet([]naming.Category{naming.Mark, naming.Letter, naming.Mark}, nil)
	require.NoError(t, err)
	categories, _ := naming.RuneSetParts(set)
	assert.Equal(t, []naming.Category{naming.Letter, naming.Mark}, categories)
}

func TestNewRuneSet_KeepsNoArgument(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	categories := []naming.Category{naming.Digit}
	ranges := []naming.RuneRange{{First: 'a', Last: 'c'}}
	set, err := naming.NewRuneSet(categories, ranges)
	require.NoError(t, err)
	categories[0] = naming.Mark
	ranges[0] = naming.RuneRange{First: 'x', Last: 'z'}
	assert.True(t, set.Holds(tables, '7'), "a digit, though the caller's category is now Mark")
	assert.True(t, set.Holds(tables, 'b'), "b, though the caller's range is now x..z")
	assert.False(t, set.Holds(tables, 'y'))
}
