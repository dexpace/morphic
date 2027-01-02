// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
)

// unicode17Digest is the SHA-256 of what Unicode 17.0.0's case tables hold, as
// ident.CaseTablesText writes it. A version's tables never change, so this moves
// only with a mistake.
const unicode17Digest = "41566eaba8e127b811224d08161afa9bc7461328f0f5c67f0b660ae0c8f27863"

// caseTables returns Unicode 17.0.0's case tables.
func caseTables(t *testing.T) ident.CaseTables {
	t.Helper()
	tables, err := ident.UnicodeCaseTables("17.0.0")
	require.NoError(t, err)
	return tables
}

func TestUnicodeCaseTables_HoldUnicode17WhateverTheToolchain(t *testing.T) {
	t.Parallel()
	digest := sha256.Sum256([]byte(ident.CaseTablesText(caseTables(t))))
	assert.Equal(t, unicode17Digest, hex.EncodeToString(digest[:]),
		"Unicode 17.0.0's case tables changed; a newer Unicode is a version of its own")
}

// TestUnicodeCaseTables_RangesAscendApart holds each property's ranges to the
// order a lookup searches them by.
func TestUnicodeCaseTables_RangesAscendApart(t *testing.T) {
	t.Parallel()
	for property, ranges := range ident.CaseTablesRanges(caseTables(t)) {
		require.NotEmpty(t, ranges, property)
		last := rune(-1)
		for _, span := range ranges {
			assert.Less(t, last, span.First, "%s: %U..%U is not after the range before it", property, span.First, span.Last)
			assert.LessOrEqual(t, span.First, span.Last, "%s: %U..%U ends before it starts", property, span.First, span.Last)
			last = span.Last
		}
	}
}

func TestUnicodeCaseTables_PinTheCharactersTheDocumentsMeasure(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	for _, tc := range []struct {
		name      string
		character rune
		upper     rune
		in        []ident.Category
		notIn     []ident.Category
	}{
		{"ɤ gained its capital in Unicode 16", 'ɤ', '\uA7CB', []ident.Category{ident.Letter}, []ident.Category{ident.UpperCaseLetter}},
		{"ß has no simple upper case", 'ß', 'ß', []ident.Category{ident.Letter}, []ident.Category{ident.UpperCaseLetter}},
		{"ı upper-cases to I", 'ı', 'I', []ident.Category{ident.Letter}, nil},
		{"\u1FB3 upper-cases to a titlecase letter", '\u1FB3', '\u1FBC', []ident.Category{ident.Letter}, nil},
		{"\u1FBC is no upper-case letter", '\u1FBC', '\u1FBC', []ident.Category{ident.Letter}, []ident.Category{ident.UpperCaseLetter}},
		{"U+0301 is a mark", '\u0301', '\u0301', []ident.Category{ident.Mark}, []ident.Category{ident.Letter, ident.Digit}},
		{"U+0345 is the mark Unicode upper-cases", '\u0345', '\u0399', []ident.Category{ident.Mark}, []ident.Category{ident.Letter}},
		{"٣ is a digit", '٣', '٣', []ident.Category{ident.Digit}, []ident.Category{ident.Letter}},
		{"U+10D40 is a digit", '\U00010D40', '\U00010D40', []ident.Category{ident.Digit}, nil},
		{"日 is a letter no mapping moves", '日', '日', []ident.Category{ident.Letter}, []ident.Category{ident.UpperCaseLetter}},
		{"ℤ is an upper-case letter", 'ℤ', 'ℤ', []ident.Category{ident.UpperCaseLetter, ident.Letter}, nil},
		{"a", 'a', 'A', []ident.Category{ident.Letter}, []ident.Category{ident.UpperCaseLetter, ident.Digit, ident.Mark}},
	} {
		assert.Equal(t, tc.upper, tables.ToUpper(tc.character), "%s: upper case", tc.name)
		for _, category := range tc.in {
			assert.True(t, tables.Is(category, tc.character), "%s: in category %d", tc.name, category)
		}
		for _, category := range tc.notIn {
			assert.False(t, tables.Is(category, tc.character), "%s: not in category %d", tc.name, category)
		}
	}
}

// TestUnicodeCaseTables_AgreeWithGoWhereGoHoldsTheSameVersion sweeps every code
// point against the unicode package where it holds Unicode 17.0.0, which is
// how the tables' digest was earned.
func TestUnicodeCaseTables_AgreeWithGoWhereGoHoldsTheSameVersion(t *testing.T) {
	t.Parallel()
	if unicode.Version != "17.0.0" {
		t.Skipf("the unicode package holds Unicode %s, the tables Unicode 17.0.0", unicode.Version)
	}
	tables := caseTables(t)
	const mostReported = 10
	var disagreements []string
	for character := rune(0); character <= unicode.MaxRune && len(disagreements) < mostReported; character++ {
		for _, answer := range []struct {
			question string
			tables   bool
			golang   bool
		}{
			{"upper case", tables.ToUpper(character) == unicode.ToUpper(character), true},
			{"upper-case letter", tables.Is(ident.UpperCaseLetter, character), unicode.IsUpper(character)},
			{"letter", tables.Is(ident.Letter, character), unicode.IsLetter(character)},
			{"digit", tables.Is(ident.Digit, character), unicode.IsDigit(character)},
			{"mark", tables.Is(ident.Mark, character), unicode.IsMark(character)},
		} {
			if answer.tables != answer.golang {
				disagreements = append(disagreements, fmt.Sprintf("%U: %s", character, answer.question))
			}
		}
	}
	assert.Empty(t, strings.Join(disagreements[:min(len(disagreements), mostReported)], "\n"),
		"the tables disagree with the unicode package")
}

func TestUnicodeCaseTables_RefuseAVersionTheyDoNotHold(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"", "17.0", "17.0.0 ", "16.0.0", "18.0.0", "v17.0.0"} {
		tables, err := ident.UnicodeCaseTables(version)
		require.ErrorIs(t, err, ident.ErrInvalidTables, "version %q", version)
		assert.False(t, tables.Is(ident.Letter, 'a'), "version %q: a refusal returns the zero tables", version)
	}
}

// TestUnicodeCaseTables_HoldNoVersionNewerThanTheToolchain asks for every
// version of a grid above the building release's Unicode, each read as three
// integers, and requires a refusal of each: the path fold reads that release's
// tables, so holding a newer Unicode raises the floor go.mod states. It reads
// the running toolchain's Unicode, not go.mod's, which agree under the gate:
// CI runs the toolchain go.mod names.
func TestUnicodeCaseTables_HoldNoVersionNewerThanTheToolchain(t *testing.T) {
	t.Parallel()
	toolchain := versionNumbers(t, unicode.Version)
	const majorsPast, mostMinor, mostPatch = 10, 20, 5
	for major := toolchain[0]; major <= toolchain[0]+majorsPast; major++ {
		for minor := range mostMinor + 1 {
			for patch := range mostPatch + 1 {
				candidate := [3]int{major, minor, patch}
				if !versionAfter(candidate, toolchain) {
					continue
				}
				version := fmt.Sprintf("%d.%d.%d", major, minor, patch)
				_, err := ident.UnicodeCaseTables(version)
				assert.ErrorIs(t, err, ident.ErrInvalidTables, "Unicode %s is newer than the toolchain's %s", version, unicode.Version)
			}
		}
	}
}

// versionNumbers reads a Unicode version as its three integers.
func versionNumbers(t *testing.T, version string) [3]int {
	t.Helper()
	parts := strings.Split(version, ".")
	require.Len(t, parts, 3, "version %q", version)
	var numbers [3]int
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		require.NoError(t, err, "version %q", version)
		numbers[i] = number
	}
	return numbers
}

// versionAfter reports whether candidate is a later version than base.
func versionAfter(candidate, base [3]int) bool {
	for i := range candidate {
		if candidate[i] != base[i] {
			return candidate[i] > base[i]
		}
	}
	return false
}

func TestCaseTables_NoRuneIsOfACategoryTheyDoNotKnow(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	for _, category := range []ident.Category{0, ident.Mark + 1, 99} {
		for _, character := range []rune{'A', 'a', '1', '\u0301'} {
			assert.False(t, tables.Is(category, character), "category %d, %U", category, character)
		}
	}
	var zero ident.CaseTables
	for _, category := range []ident.Category{ident.UpperCaseLetter, ident.Letter, ident.Digit, ident.Mark} {
		assert.False(t, zero.Is(category, 'A'), "the zero tables, category %d", category)
		assert.False(t, zero.Is(category, '1'), "the zero tables, category %d", category)
	}
	assert.Equal(t, 'a', zero.ToUpper('a'), "the zero tables map a character to itself")
}
