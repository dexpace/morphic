// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/ir"
)

// repeated returns a name of word count times.
func repeated(word string, count int) ident.Name {
	return nameOf(slices.Repeat([]string{word}, count)...)
}

// cappedType is a role as Kotlin's class states it: Pascal, no digit or mark
// first, written into a path, capped at limit bytes.
func cappedType(t *testing.T, limit int) ident.Role {
	t.Helper()
	return ident.Role{Convention: pascal, LeadingWord: "type", Start: ident.NoDigitOrMark, MaxPathBytes: byteLimitOf(t, limit)}
}

// hashOf returns the first eight hex digits of the SHA-256 of identifier.
func hashOf(identifier string) string {
	digest := sha256.Sum256([]byte(identifier))
	return hex.EncodeToString(digest[:])[:8]
}

func TestRender_ShortensPastItsByteLimit(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	underscores := func(count int) string { return strings.Repeat("Underscore", count) }
	longWord := func(length int) string { return "a" + strings.Repeat("a", length-1) }
	typeRole := cappedType(t, 110)
	valueRole := ident.Role{Convention: upperSnake, LeadingWord: "value", Start: ident.NoDigitOrMark}
	shortened := ident.InferredShortened
	for _, tc := range []struct {
		name        string
		from        ident.Name
		role        ident.Role
		limit       int
		identifier  string
		unshortened string
		inferred    ir.Inferred
	}{
		{"eleven words, 110 bytes, kept whole", repeated("underscore", 11), typeRole, 110, underscores(11), "", ""},
		{"twelve words", repeated("underscore", 12), typeRole, 110, underscores(10) + "31af8d5d", underscores(12), shortened},
		{"thirteen words", repeated("underscore", 13), typeRole, 110, underscores(10) + "32943a6d", underscores(13), shortened},
		{"a hash beginning with a letter, cased as a word is", repeated("alpha", 26), typeRole, 110,
			strings.Repeat("Alpha", 20) + "F9cf387b", strings.Repeat("Alpha", 26), shortened},
		{"a hash beginning with a digit, after a digit", nameOf("type", "1", longWord(106)), typeRole, 110,
			"Type1_3db62210", "Type1A" + longWord(105), shortened},
		{"a hash beginning with a letter, after a digit", nameOf("type", "1", longWord(108)), typeRole, 110,
			"Type1Fc99b01a", "Type1A" + longWord(107), shortened},
		{"a second word filling the room exactly", nameOf("abcde", "fghijkl", "mnopqrstu"), typeRole, 20,
			"AbcdeFghijkl223f68e7", "AbcdeFghijklMnopqrstu", shortened},
		{"words kept past one written by name", nameOf("cafe\u0301", "ab", "cd", "efghijklmnop"), goField(t), 24,
			"Cafeu0301AbCdDcb29adf", "Cafeu0301AbCdEfghijklmnop",
			ir.JoinInferred(ident.InferredCharacterNames, shortened)},
		{"a hash set off as the convention joins", repeated("abc", 6), valueRole, 20,
			"ABC_ABC_ABC_0F15A0CA", "ABC_ABC_ABC_ABC_ABC_ABC", shortened},
	} {
		role := tc.role
		role.MaxPathBytes = byteLimitOf(t, tc.limit)
		got, err := ident.Render("", tc.from, role, tables)
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.identifier, got.Identifier, tc.name)
		assert.LessOrEqual(t, len(got.Identifier), tc.limit, tc.name)
		if tc.unshortened == "" {
			assert.Equal(t, tc.identifier, got.Unshortened, "%s: kept whole", tc.name)
			assert.Empty(t, got.Inferred, tc.name)
			continue
		}
		assert.Equal(t, tc.unshortened, got.Unshortened, tc.name)
		assert.Equal(t, tc.inferred, got.Inferred, tc.name)
		assert.True(t, strings.HasSuffix(strings.ToLower(got.Identifier), hashOf(tc.unshortened)),
			"%s: the hash of the identifier whole", tc.name)
	}
}

func TestRender_CasesTheHashAsItsRestPosition(t *testing.T) {
	t.Parallel()
	role := kotlinProperty(t)
	role.MaxPathBytes = byteLimitOf(t, 110)
	got, err := ident.Render("", repeated("alpha", 23), role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "alpha"+strings.Repeat("Alpha", 19)+"A9fa5cac", got.Identifier, "camel: the hash at Rest, Capital")
}

func TestRender_ShortensNothingUnderTheZeroByteLimit(t *testing.T) {
	t.Parallel()
	role := cappedType(t, 110)
	role.MaxPathBytes = ident.ByteLimit{}
	got, err := ident.Render("", repeated("alpha", 60), role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("Alpha", 60), got.Identifier)
	assert.Empty(t, got.Inferred)
}

func TestRender_CutsAFirstWordTooLongAtACharactersEnd(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	long := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name   string
		prefix string
		from   ident.Name
		role   ident.Role
		kept   string
	}{
		{"one long word", "", nameOf(long), cappedType(t, 16), "Aaaaaaaa"},
		{"a prefix before it", "Prefixed", nameOf(long), cappedType(t, 16), "Prefixed"},
		{"a prefix longer than the room", "PrefixedLonger", nameOf(long), cappedType(t, 16), "Prefixed"},
		{"a leading word before it", "", nameOf("1" + long), cappedType(t, 16), "Type1"},
	} {
		got, err := ident.Render(tc.prefix, tc.from, tc.role, tables)
		require.NoError(t, err, tc.name)
		assert.LessOrEqual(t, len(got.Identifier), 16, tc.name)
		assert.True(t, strings.HasPrefix(got.Identifier, tc.kept), "%s: %q keeps %q", tc.name, got.Identifier, tc.kept)
		assert.Equal(t, hashOf(got.Unshortened), strings.ToLower(got.Identifier[len(got.Identifier)-8:]), tc.name)
	}
}

func TestRender_KeepsACharacterWrittenByItsNameWholeOrDropsIt(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 16)
	got, err := ident.Render("", nameOf("x"+strings.Repeat("\u0301", 10)), role, tablesOf(t))
	require.NoError(t, err)
	kept := strings.TrimSuffix(strings.TrimSuffix(got.Identifier, got.Identifier[len(got.Identifier)-8:]), "_")
	assert.Equal(t, "Xu0301", kept, "%q keeps whole names", got.Identifier)
	assert.Equal(t, hashOf(got.Unshortened), strings.ToLower(got.Identifier[len(got.Identifier)-8:]),
		"the hash of the identifier as written, its marks by name")
	assert.Equal(t, ident.InferredCharacterNames+","+ident.InferredShortened, got.Inferred)
}

func TestRender_SetsTheHashOffAfterTheCharacterAsComposed(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 20)
	got, err := ident.Render("", nameOf("x\u030a", strings.Repeat("a", 20)), role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "Xu030a_9b546a4b", got.Identifier,
		"a mark, written ending in a hex letter, before a hash beginning with a digit takes _")
}

func TestRender_MeasuresTheByteLimitOnTheIdentifierAsWritten(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 20)
	got, err := ident.Render("", nameOf("x"+strings.Repeat("\u0301", 6)), role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "X"+strings.Repeat("u0301", 6), got.Unshortened, "13 bytes composed, 31 written")
	assert.LessOrEqual(t, len(got.Identifier), 20, "%q", got.Identifier)
	assert.Equal(t, ident.InferredCharacterNames+","+ident.InferredShortened, got.Inferred)
}

func TestRender_HoldsEachByteLimitUnderAnyPrefix(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	role := goField(t)
	for limit := 16; limit <= 40; limit++ {
		role.MaxPathBytes = byteLimitOf(t, limit)
		for _, prefix := range []string{"", "X", "X1", "Prefix" + strings.Repeat("Long", 10)} {
			for _, from := range []ident.Name{
				nameOf(strings.Repeat("\u0301", 30)), nameOf("1", strings.Repeat("9", 50)), repeated("ab", 30),
				nameOf("a", "abc", "1234", strings.Repeat("y", 20)),
			} {
				got, err := ident.Render(prefix, from, role, tables)
				require.NoError(t, err)
				assert.LessOrEqual(t, len(got.Identifier), limit, "cap %d, prefix %q: %q", limit, prefix, got.Identifier)
			}
		}
	}
}

func TestRender_ReadsNeedsQuotingOffWhatItReturns(t *testing.T) {
	t.Parallel()
	role := kotlinProperty(t)
	role.Convention = pascal
	role.MaxPathBytes = byteLimitOf(t, 110)
	from := nameOf(append(slices.Repeat([]string{"alpha"}, 30), "x\u0301")...)
	got, err := ident.Render("", from, role, tablesOf(t))
	require.NoError(t, err)
	assert.False(t, got.NeedsQuoting, "the cap dropped the only mark, %q", got.Identifier)
	assert.True(t, strings.HasSuffix(got.Unshortened, "X\u0301"), "the identifier before the cap held it")
}

func TestRender_ListsWhatItInferredInOrder(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 16)
	from := ident.Name{Words: unspelled("1", "\u0301"+strings.Repeat("x", 30)), Neutral: "1", Inferred: ident.InferredCharacterNames}
	got, err := ident.Render("", from, role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, ident.InferredLeadingWord+","+ident.InferredCharacterNames+","+ident.InferredShortened, got.Inferred)
}
