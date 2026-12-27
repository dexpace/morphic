// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/ir"
)

// nameOf returns a name of unspelled words, its neutral name their join.
func nameOf(canonicals ...string) ident.Name {
	neutral := ""
	for i, canonical := range canonicals {
		if i > 0 {
			neutral += "_"
		}
		neutral += canonical
	}
	return ident.Name{Words: unspelled(canonicals...), Neutral: neutral}
}

// renderRow is one name rendered for a role.
type renderRow struct {
	name   string
	prefix string
	from   ident.Name
	role   ident.Role
	want   ident.Rendered
}

// checkRender holds each row to what it renders.
func checkRender(t *testing.T, tables ident.Tables, rows []renderRow) {
	t.Helper()
	for _, row := range rows {
		got, err := ident.Render(row.prefix, row.from, row.role, tables)
		require.NoError(t, err, row.name)
		if diff := cmp.Diff(row.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", row.name, diff)
		}
	}
}

// plain is what Render returns for an identifier nothing shaped.
func plain(identifier string) ident.Rendered {
	return ident.Rendered{Identifier: identifier, Unshortened: identifier}
}

// shaped is what Render returns for an identifier its heuristics shaped.
func shaped(identifier string, inferred ir.Inferred) ident.Rendered {
	return ident.Rendered{Identifier: identifier, Unshortened: identifier, Inferred: inferred}
}

func TestRender_LeadsWhatItsRoleCannotBeginWith(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	constant := ident.Role{Convention: upperSnake, LeadingWord: "value", Start: ident.NoDigitOrMark}
	checkRender(t, tables, []renderRow{
		{"a digit under UpperCaseLetterOnly", "", nameOf("1000"), goField(t), shaped("Field1000", ident.InferredLeadingWord)},
		{"a letter of no case", "", nameOf("名前"), goField(t), shaped("Field_名前", ident.InferredLeadingWord)},
		{"a letter with no upper case", "", nameOf("ßx"), goField(t), shaped("Field_ßx", ident.InferredLeadingWord)},
		{"a titlecase capital, which marks its break", "", nameOf("\u1FB3x"), goField(t), shaped("Field\u1FBCx", ident.InferredLeadingWord)},
		{"a digit under NoDigitOrMark", "", nameOf("10002"), constant, shaped("VALUE_10002", ident.InferredLeadingWord)},
		{"a letter under NoDigitOrMark", "", nameOf("user"), kotlinProperty(t), plain("user")},
		{"a letter of no case under NoDigitOrMark", "", nameOf("名前"), kotlinProperty(t), plain("名前")},
		{"a prefix takes no leading word", "Code", nameOf("1000"), goField(t), plain("Code1000")},
		{"an upper-case letter", "", nameOf("user"), goField(t), plain("User")},
		{"a first word cased at First, which its Rest would not admit", "", nameOf("user", "name"),
			ident.Role{Convention: ident.Convention{Separator: "_", First: ident.Capital, Rest: ident.Lower}, LeadingWord: "field",
				Start: ident.UpperCaseLetterOnly}, plain("User_name")},
		{"U+0345 is no letter to upper-case", "", nameOf("\u0345x"), kotlinProperty(t), ident.Rendered{
			Identifier: "field_\u0345x", Unshortened: "field_\u0345x", Inferred: ident.InferredLeadingWord, NeedsQuoting: true}},
	})
}

func TestRender_WritesByNameWhereItsRoleSaysSo(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	byName := ident.InferredCharacterNames
	checkRender(t, tables, []renderRow{
		{"a decomposed café", "", nameOf("cafe\u0301"), goField(t), shaped("Cafeu0301", byName)},
		{"a word beginning with a mark", "", nameOf("\u0301x"), goField(t), shaped("Field_u0301x", ident.InferredLeadingWord+","+byName)},
		{"a mark past the BMP", "", nameOf("a\U00011046"), goField(t), shaped("Au11046", byName)},
		{"U+0345 after a leading word", "", nameOf("\u0345x"), goField(t), shaped("Field_u0345x", ident.InferredLeadingWord+","+byName)},
		{"a mark in the second word", "", nameOf("user", "cafe\u0301"), goField(t), shaped("UserCafeu0301", byName)},
		{"a mark whose code point holds a hex letter", "", nameOf("x\u030a"), goField(t), shaped("Xu030a", byName)},
	})
}

func TestRender_KeepsTheCharacterWhereItsRoleDoesNot(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkRender(t, tables, []renderRow{
		{"a decomposed café", "", nameOf("cafe\u0301"), kotlinProperty(t), ident.Rendered{
			Identifier: "cafe\u0301", Unshortened: "cafe\u0301", NeedsQuoting: true}},
		{"a word beginning with a mark", "", nameOf("\u0301x"), kotlinProperty(t), ident.Rendered{
			Identifier: "field_\u0301x", Unshortened: "field_\u0301x", Inferred: ident.InferredLeadingWord, NeedsQuoting: true}},
	})
}

func TestRender_CarriesTheNamesOwnMark(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	equal, err := ident.FromIR(ir.Naming{Source: "="}, tables)
	require.NoError(t, err)
	checkRender(t, tables, []renderRow{
		{"a name its characters name", "", equal, goField(t), shaped("Equal", ident.InferredCharacterNames)},
		{"one led as well", "", ident.Name{Words: unspelled("1", "equal"), Neutral: "1", Inferred: ident.InferredCharacterNames},
			goField(t), shaped("Field1Equal", ident.InferredLeadingWord+","+ident.InferredCharacterNames)},
	})

	shouted, err := ident.NewTables(map[string]string{"equal": "EQUAL"}, ident.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	shoutedEqual, err := ident.FromIR(ir.Naming{Source: "="}, shouted)
	require.NoError(t, err)
	checkRender(t, shouted, []renderRow{
		{"one an acronym wrote as well", "", shoutedEqual, goField(t),
			shaped("EQUAL", ident.InferredAcronyms+","+ident.InferredCharacterNames)},
	})
}

func TestRender_ReadsTheAcronymsTheTablesWereBuiltWith(t *testing.T) {
	t.Parallel()
	acronyms := map[string]string{"id": "ID"}
	tables := tablesWithAcronyms(t, acronyms)
	acronyms["id"] = "Id"
	acronyms["user"] = "USER"
	got, err := ident.Render("", nameOf("user", "id"), goField(t), tables)
	require.NoError(t, err)
	assert.Equal(t, "UserID", got.Identifier, "the caller's acronyms changed after NewTables")
}

func TestRender_TakesAPrefixAnEscapeOrABreakWrote(t *testing.T) {
	t.Parallel()
	got, err := ident.Render("Result_", nameOf("ok"), goField(t), tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "Result_Ok", got.Identifier)
}

func TestRender_MarksAWordAnAcronymWrote(t *testing.T) {
	t.Parallel()
	tables := tablesWithAcronyms(t, map[string]string{"id": "ID"})
	checkRender(t, tables, []renderRow{
		{"an acronym", "", nameOf("user", "id"), goField(t), shaped("UserID", ident.InferredAcronyms)},
		{"an acronym first", "", nameOf("id", "token"), goField(t), shaped("IDToken", ident.InferredAcronyms)},
		{"an acronym between two words", "", nameOf("user", "id", "token"), goField(t), shaped("UserIDToken", ident.InferredAcronyms)},
		{"an acronym after a leading word", "", nameOf("1", "id"), goField(t), shaped("Field1ID", ident.InferredLeadingWord+","+ident.InferredAcronyms)},
		{"no word the table holds", "", nameOf("user"), goField(t), plain("User")},
		{"a position reading no acronym", "", nameOf("id", "token"), kotlinProperty(t), plain("idToken")},
		{"an Upper position, which reads no acronym", "", nameOf("user", "id"),
			ident.Role{Convention: upperSnake, LeadingWord: "value", Start: ident.NoDigitOrMark}, plain("USER_ID")},
	})
}

func TestRender_LeadsByTheWordAsItsConventionSpellsIt(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.Convention = spelledPascal
	got, err := ident.Render("", ident.Name{Words: wordsOf(t, "\u1E9Ex"), Neutral: "\u1E9Ex"}, role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "\u1E9Ex", got.Identifier, "a spelled capital ẞ begins an exported identifier, though ß has no simple upper case")
}

func TestRender_RefusesAPrefixItsRoleCannotBeginWith(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name   string
		prefix string
		role   ident.Role
	}{
		{"a lower-case prefix under UpperCaseLetterOnly", "code", goField(t)},
		{"a digit under NoDigitOrMark", "1x", kotlinProperty(t)},
		{"a mark under NoDigitOrMark", "\u0301x", kotlinProperty(t)},
		{"a prefix that is no UTF-8", "X\xff", goField(t)},
		{"a prefix holding a space", "Code 1", goField(t)},
		{"a prefix holding a hyphen", "Code-", goField(t)},
		{"a prefix holding a zero-width space", "X\u200b", goField(t)},
	} {
		_, err := ident.Render(tc.prefix, nameOf("user"), tc.role, tables)
		assert.ErrorIs(t, err, ident.ErrUnrenderableName, tc.name)
	}
}

func TestRender_RefusesWordsItCannotRender(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name string
		from ident.Name
	}{
		{"no words", ident.Name{Neutral: "user"}},
		{"an empty word", nameOf("user", "")},
		{"a word holding a space", nameOf("a b")},
		{"a word holding a separator", nameOf("a.b")},
		{"a word holding an underscore", ident.Name{Words: []ident.Word{{Canonical: "a_b"}}, Neutral: "a_b"}},
		{"a cased word", nameOf("Foo")},
		{"a zero-width space", nameOf("\u200b")},
		{"a spelling of another word", ident.Name{Words: []ident.Word{spelled("foo", "Bar")}, Neutral: "foo"}},
		{"a spelling of two words", ident.Name{Words: []ident.Word{spelled("foo", "FooBar")}, Neutral: "foo"}},
		{"a spelling holding an underscore", ident.Name{Words: []ident.Word{spelled("id", "id_")}, Neutral: "id"}},
		{"a spelling holding a space", ident.Name{Words: []ident.Word{spelled("id", " id")}, Neutral: "id"}},
		{"a spelling that is no UTF-8", ident.Name{Words: []ident.Word{spelled("id", "id\xff")}, Neutral: "id"}},
	} {
		_, err := ident.Render("", tc.from, goField(t), tables)
		assert.ErrorIs(t, err, ident.ErrUnrenderableName, tc.name)
	}
	_, err := ident.Render("", nameOf("user"), ident.Role{}, tables)
	assert.ErrorIs(t, err, ident.ErrInvalidRole, "the zero role")
	_, err = ident.Render("", nameOf("user"), goField(t), ident.Tables{})
	assert.ErrorIs(t, err, ident.ErrInvalidTables, "the zero tables")
}

// TestWriteByName_KeepsOneEndPerWord holds writeByName to as many word ends as
// compose gave it, each where its word ends once a mark is written by name.
// Shorten never reads past the last word's end, so no rendered answer shows an
// end too many.
func TestWriteByName_KeepsOneEndPerWord(t *testing.T) {
	t.Parallel()
	composedEnds, writtenEnds := ident.WordEndsWrittenByName(unspelled("cafe\u0301", "x"), goField(t), tablesOf(t))
	assert.Equal(t, []int{6, 7}, composedEnds, "Cafe and its combining acute, then X")
	assert.Equal(t, []int{9, 10}, writtenEnds, "Cafe, the mark written as u0301, then X")
}
