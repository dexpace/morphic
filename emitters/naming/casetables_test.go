// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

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

	"github.com/dexpace/morphic/emitters/naming"
)

// unicode17Digest is the SHA-256 of Unicode 17.0.0's case-table text. A
// version's text never changes, so this moves only with a mistake.
const unicode17Digest = "57b980d5ceb244b6e3adadc3bf2054a467bc7016df51c44d5bb3a6164410e4c8"

// caseTables returns Unicode 17.0.0's case tables.
func caseTables(t *testing.T) naming.CaseTables {
	t.Helper()
	tables, err := naming.UnicodeCaseTables("17.0.0")
	require.NoError(t, err)
	return tables
}

func TestUnicodeCaseTables_HoldUnicode17WhateverTheToolchain(t *testing.T) {
	t.Parallel()
	digest := sha256.Sum256([]byte(naming.Unicode17))
	assert.Equal(t, unicode17Digest, hex.EncodeToString(digest[:]),
		"Unicode 17.0.0's case-table text changed; a newer Unicode is a version of its own")
}

func TestUnicodeCaseTables_PinTheCharactersTheDocumentsMeasure(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	for _, tc := range []struct {
		name      string
		character rune
		upper     rune
		in        []naming.Category
		notIn     []naming.Category
	}{
		{"ɤ gained its capital in Unicode 16", 'ɤ', '\uA7CB', []naming.Category{naming.Letter}, []naming.Category{naming.UpperCaseLetter}},
		{"ß has no simple upper case", 'ß', 'ß', []naming.Category{naming.Letter}, []naming.Category{naming.UpperCaseLetter}},
		{"ı upper-cases to I", 'ı', 'I', []naming.Category{naming.Letter}, nil},
		{"\u1FB3 upper-cases to a titlecase letter", '\u1FB3', '\u1FBC', []naming.Category{naming.Letter}, nil},
		{"\u1FBC is no upper-case letter", '\u1FBC', '\u1FBC', []naming.Category{naming.Letter}, []naming.Category{naming.UpperCaseLetter}},
		{"U+0301 is a mark", '\u0301', '\u0301', []naming.Category{naming.Mark}, []naming.Category{naming.Letter, naming.Digit}},
		{"U+0345 is the mark Unicode upper-cases", '\u0345', '\u0399', []naming.Category{naming.Mark}, []naming.Category{naming.Letter}},
		{"٣ is a digit", '٣', '٣', []naming.Category{naming.Digit}, []naming.Category{naming.Letter}},
		{"U+10D40 is a digit", '\U00010D40', '\U00010D40', []naming.Category{naming.Digit}, nil},
		{"日 is a letter no mapping moves", '日', '日', []naming.Category{naming.Letter}, []naming.Category{naming.UpperCaseLetter}},
		{"ℤ is an upper-case letter", 'ℤ', 'ℤ', []naming.Category{naming.UpperCaseLetter, naming.Letter}, nil},
		{"a", 'a', 'A', []naming.Category{naming.Letter}, []naming.Category{naming.UpperCaseLetter, naming.Digit, naming.Mark}},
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
// how the text's digest was earned.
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
			{"upper-case letter", tables.Is(naming.UpperCaseLetter, character), unicode.IsUpper(character)},
			{"letter", tables.Is(naming.Letter, character), unicode.IsLetter(character)},
			{"digit", tables.Is(naming.Digit, character), unicode.IsDigit(character)},
			{"mark", tables.Is(naming.Mark, character), unicode.IsMark(character)},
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
		tables, err := naming.UnicodeCaseTables(version)
		require.ErrorIs(t, err, naming.ErrTables, "version %q", version)
		assert.False(t, tables.Is(naming.Letter, 'a'), "version %q: a refusal returns the zero tables", version)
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
				_, err := naming.UnicodeCaseTables(version)
				assert.ErrorIs(t, err, naming.ErrTables, "Unicode %s is newer than the toolchain's %s", version, unicode.Version)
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
	for _, category := range []naming.Category{0, naming.Mark + 1, 99} {
		for _, character := range []rune{'A', 'a', '1', '\u0301'} {
			assert.False(t, tables.Is(category, character), "category %d, %U", category, character)
		}
	}
	var zero naming.CaseTables
	for _, category := range []naming.Category{naming.UpperCaseLetter, naming.Letter, naming.Digit, naming.Mark} {
		assert.False(t, zero.Is(category, 'A'), "the zero tables, category %d", category)
		assert.False(t, zero.Is(category, '1'), "the zero tables, category %d", category)
	}
	assert.Equal(t, 'a', zero.ToUpper('a'), "the zero tables map a character to itself")
}

// smallTables is a case-table text holding each property once.
const smallTables = `# a comment

Lu 0041..005A
L 0041..005A
L 0061..007A
Nd 0030..0039
M 0300..036F
upper 0061..007A -32
`

func TestParseCaseTables_ReadsEachProperty(t *testing.T) {
	t.Parallel()
	tables, err := naming.ParseCaseTables("test", smallTables)
	require.NoError(t, err)
	assert.Equal(t, 'Q', tables.ToUpper('q'))
	assert.Equal(t, 'Q', tables.ToUpper('Q'))
	assert.Equal(t, 'é', tables.ToUpper('é'), "a character no range holds maps to itself")
	assert.True(t, tables.Is(naming.UpperCaseLetter, 'Z'))
	assert.False(t, tables.Is(naming.UpperCaseLetter, 'z'))
	assert.True(t, tables.Is(naming.Letter, 'z'))
	assert.False(t, tables.Is(naming.Letter, '_'), "between the two letter ranges")
	assert.True(t, tables.Is(naming.Digit, '7'))
	assert.True(t, tables.Is(naming.Mark, '\u0301'))
	assert.False(t, tables.Is(naming.Mark, 'Ͱ'))
}

func TestParseCaseTables_ReadsUnicodesFirstAndLastCodePoints(t *testing.T) {
	t.Parallel()
	const text = "Lu 0041..005A\nL 0041..005A\nNd 0000..0000\nNd 0030..0039\nM 0300..036F\nM 10FFFF..10FFFF\n" +
		"upper 0001..0001 -1\nupper 0061..007A -32\nupper 10FFFE..10FFFE 1\n"
	tables, err := naming.ParseCaseTables("test", text)
	require.NoError(t, err)
	assert.True(t, tables.Is(naming.Digit, 0), "U+0000, the first code point")
	assert.True(t, tables.Is(naming.Mark, unicode.MaxRune), "U+10FFFF, the last, in six digits")
	assert.Equal(t, rune(0), tables.ToUpper(1), "an offset onto the first code point")
	assert.Equal(t, rune(unicode.MaxRune), tables.ToUpper(unicode.MaxRune-1), "an offset onto the last")
}

func TestParseCaseTables_RefusesDamagedData(t *testing.T) {
	t.Parallel()
	const valid = "Lu 0041..005A\nL 0041..005A\nNd 0030..0039\nM 0300..036F\nupper 0061..007A -32\n"
	for _, tc := range []struct {
		name string
		text string
		line string // the line the refusal names; "" for one naming the text
	}{
		{"no range", "Lu 0041\n" + valid, "line 1"},
		{"a field too many", "Lu 0041..005A 0\n" + valid, "line 1"},
		{"two spaces", "Lu  0041..005A\n" + valid, "line 1"},
		{"a tab", "Lu\t0041..005A\n" + valid, "line 1"},
		{"an unknown property", "Xx 0041..005A\n" + valid, "line 1"},
		{"three digits", "Lu 041..05A\n" + valid, "line 1"},
		{"seven digits", "Lu 0000041..005A\n" + valid, "line 1"},
		{"lower-case hexadecimal", "Lu 0041..005a\n" + valid, "line 1"},
		{"past Unicode", "Lu 110000..110000\n" + valid, "line 1"},
		{"a range ending before it starts", "Lu 005A..0041\n" + valid, "line 1"},
		{"ranges out of order", valid + "Lu 0030..0031\n", "line 6"},
		{"ranges overlapping", valid + "Lu 005A..005B\n", "line 6"},
		{"an upper line with no offset", valid + "upper 00E0..00F6\n", "line 6"},
		{"an upper line with a field too many", valid + "upper 00E0..00F6 -32 0\n", "line 6"},
		{"an upper offset of zero", valid + "upper 00E0..00F6 0\n", "line 6"},
		{"an upper offset that is no number", valid + "upper 00E0..00F6 x\n", "line 6"},
		{"an upper range with no range", valid + "upper 00E0 -32\n", "line 6"},
		{"an upper offset below Unicode", valid + "upper 00E0..00F6 -300\n", "line 6"},
		{"an upper offset past Unicode", valid + "upper 10FFF0..10FFFF 100\n", "line 6"},
		{"an upper offset taking the first end below Unicode", valid + "upper 00E0..00F6 -230\n", "line 6"},
		{"an upper offset taking the last end past Unicode", valid + "upper 10FFF0..10FFFF 5\n", "line 6"},
		{"an upper offset past 32 bits, which a wider one wraps into Unicode", valid + "upper 00E0..00F6 4294967297\n", "line 6"},
		{"upper ranges sharing a code point", valid + "upper 007A..007B 1\n", "line 6"},
		{"upper ranges out of order", valid + "upper 0041..0042 32\n", "line 6"},
		{"no Lu line", strings.Replace(valid, "Lu 0041..005A\n", "", 1), ""},
		{"no L line", strings.Replace(valid, "L 0041..005A\n", "", 1), ""},
		{"no Nd line", strings.Replace(valid, "Nd 0030..0039\n", "", 1), ""},
		{"no M line", strings.Replace(valid, "M 0300..036F\n", "", 1), ""},
		{"no upper line", strings.Replace(valid, "upper 0061..007A -32\n", "", 1), ""},
	} {
		tables, err := naming.ParseCaseTables("test", tc.text)
		require.ErrorIs(t, err, naming.ErrTables, tc.name)
		if tc.line != "" {
			assert.ErrorContains(t, err, tc.line+":", tc.name)
		}
		assert.False(t, tables.Is(naming.UpperCaseLetter, 'A'), "%s: a refusal returns the zero tables", tc.name)
	}
	_, err := naming.ParseCaseTables("test", valid)
	require.NoError(t, err, "the text every row damages is valid")
}
