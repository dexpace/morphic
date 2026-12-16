// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir"
)

// nameOf returns a name of unspelled words, its neutral name their join.
func nameOf(canonicals ...string) naming.Name {
	neutral := ""
	for i, canonical := range canonicals {
		if i > 0 {
			neutral += "_"
		}
		neutral += canonical
	}
	return naming.Name{Words: unspelled(canonicals...), Neutral: neutral}
}

// renderRow is one name rendered for a role.
type renderRow struct {
	name   string
	prefix string
	from   naming.Name
	role   naming.Role
	want   naming.Rendered
}

// checkRender holds each row to what it renders.
func checkRender(t *testing.T, tables naming.Tables, rows []renderRow) {
	t.Helper()
	for _, row := range rows {
		got, err := naming.Render(row.prefix, row.from, row.role, tables)
		require.NoError(t, err, row.name)
		if diff := cmp.Diff(row.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", row.name, diff)
		}
	}
}

// plain is what Render returns for an identifier nothing shaped.
func plain(identifier string) naming.Rendered {
	return naming.Rendered{Identifier: identifier, Unshortened: identifier}
}

// shaped is what Render returns for an identifier its heuristics shaped.
func shaped(identifier string, inferred ir.Inferred) naming.Rendered {
	return naming.Rendered{Identifier: identifier, Unshortened: identifier, Inferred: inferred}
}

func TestRender_LeadsWhatItsRoleCannotBeginWith(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	constant := naming.Role{Convention: upperSnake, LeadingWord: "value", Start: naming.NoDigitOrMark}
	checkRender(t, tables, []renderRow{
		{"a digit under UpperCaseLetterOnly", "", nameOf("1000"), goField(t), shaped("Field1000", naming.InferredLeadingWord)},
		{"a letter of no case", "", nameOf("名前"), goField(t), shaped("Field_名前", naming.InferredLeadingWord)},
		{"a letter with no upper case", "", nameOf("ßx"), goField(t), shaped("Field_ßx", naming.InferredLeadingWord)},
		{"a titlecase capital, which marks its break", "", nameOf("\u1FB3x"), goField(t), shaped("Field\u1FBCx", naming.InferredLeadingWord)},
		{"a digit under NoDigitOrMark", "", nameOf("10002"), constant, shaped("VALUE_10002", naming.InferredLeadingWord)},
		{"a letter under NoDigitOrMark", "", nameOf("user"), kotlinProperty(t), plain("user")},
		{"a letter of no case under NoDigitOrMark", "", nameOf("名前"), kotlinProperty(t), plain("名前")},
		{"a prefix takes no leading word", "Code", nameOf("1000"), goField(t), plain("Code1000")},
		{"an upper-case letter", "", nameOf("user"), goField(t), plain("User")},
		{"a first word cased at First, which its Rest would not admit", "", nameOf("user", "name"),
			naming.Role{Convention: naming.Convention{Join: "_", First: naming.Capital, Rest: naming.Lower}, LeadingWord: "field",
				Start: naming.UpperCaseLetterOnly}, plain("User_name")},
		{"U+0345 is no letter to upper-case", "", nameOf("\u0345x"), kotlinProperty(t), naming.Rendered{
			Identifier: "field_\u0345x", Unshortened: "field_\u0345x", Inferred: naming.InferredLeadingWord, HoldsUnwritable: true}},
	})
}

func TestRender_WritesByNameWhereItsRoleSaysSo(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	byName := naming.InferredCharacterNames
	checkRender(t, tables, []renderRow{
		{"a decomposed café", "", nameOf("cafe\u0301"), goField(t), shaped("Cafeu0301", byName)},
		{"a word beginning with a mark", "", nameOf("\u0301x"), goField(t), shaped("Field_u0301x", naming.InferredLeadingWord+","+byName)},
		{"a mark past the BMP", "", nameOf("a\U00011046"), goField(t), shaped("Au11046", byName)},
		{"U+0345 after a leading word", "", nameOf("\u0345x"), goField(t), shaped("Field_u0345x", naming.InferredLeadingWord+","+byName)},
		{"a mark in the second word", "", nameOf("user", "cafe\u0301"), goField(t), shaped("UserCafeu0301", byName)},
		{"a mark whose code point holds a hex letter", "", nameOf("x\u030a"), goField(t), shaped("Xu030a", byName)},
	})
}

func TestRender_KeepsTheCharacterWhereItsRoleDoesNot(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkRender(t, tables, []renderRow{
		{"a decomposed café", "", nameOf("cafe\u0301"), kotlinProperty(t), naming.Rendered{
			Identifier: "cafe\u0301", Unshortened: "cafe\u0301", HoldsUnwritable: true}},
		{"a word beginning with a mark", "", nameOf("\u0301x"), kotlinProperty(t), naming.Rendered{
			Identifier: "field_\u0301x", Unshortened: "field_\u0301x", Inferred: naming.InferredLeadingWord, HoldsUnwritable: true}},
	})
}

func TestRender_CarriesTheNamesOwnMark(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	equal, err := naming.NameOf(ir.Naming{Source: "="}, tables)
	require.NoError(t, err)
	checkRender(t, tables, []renderRow{
		{"a name its characters name", "", equal, goField(t), shaped("Equal", naming.InferredCharacterNames)},
		{"one led as well", "", naming.Name{Words: unspelled("1", "equal"), Neutral: "1", Inferred: naming.InferredCharacterNames},
			goField(t), shaped("Field1Equal", naming.InferredLeadingWord+","+naming.InferredCharacterNames)},
	})

	shouted, err := naming.NewTables(map[string]string{"equal": "EQUAL"}, naming.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	shoutedEqual, err := naming.NameOf(ir.Naming{Source: "="}, shouted)
	require.NoError(t, err)
	checkRender(t, shouted, []renderRow{
		{"one an acronym wrote as well", "", shoutedEqual, goField(t),
			shaped("EQUAL", naming.InferredAcronyms+","+naming.InferredCharacterNames)},
	})
}

func TestRender_ReadsTheAcronymsTheTablesWereBuiltWith(t *testing.T) {
	t.Parallel()
	acronyms := map[string]string{"id": "ID"}
	tables := tablesWithAcronyms(t, acronyms)
	acronyms["id"] = "Id"
	acronyms["user"] = "USER"
	got, err := naming.Render("", nameOf("user", "id"), goField(t), tables)
	require.NoError(t, err)
	assert.Equal(t, "UserID", got.Identifier, "the caller's acronyms changed after NewTables")
}

func TestRender_TakesAPrefixAnEscapeOrABreakWrote(t *testing.T) {
	t.Parallel()
	got, err := naming.Render("Result_", nameOf("ok"), goField(t), tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "Result_Ok", got.Identifier)
}

func TestRender_MarksAWordAnAcronymWrote(t *testing.T) {
	t.Parallel()
	tables := tablesWithAcronyms(t, map[string]string{"id": "ID"})
	checkRender(t, tables, []renderRow{
		{"an acronym", "", nameOf("user", "id"), goField(t), shaped("UserID", naming.InferredAcronyms)},
		{"an acronym first", "", nameOf("id", "token"), goField(t), shaped("IDToken", naming.InferredAcronyms)},
		{"an acronym between two words", "", nameOf("user", "id", "token"), goField(t), shaped("UserIDToken", naming.InferredAcronyms)},
		{"an acronym after a leading word", "", nameOf("1", "id"), goField(t), shaped("Field1ID", naming.InferredLeadingWord+","+naming.InferredAcronyms)},
		{"no word the table holds", "", nameOf("user"), goField(t), plain("User")},
		{"a position reading no acronym", "", nameOf("id", "token"), kotlinProperty(t), plain("idToken")},
		{"an Upper position, which reads no acronym", "", nameOf("user", "id"),
			naming.Role{Convention: upperSnake, LeadingWord: "value", Start: naming.NoDigitOrMark}, plain("USER_ID")},
	})
}

func TestRender_LeadsByTheWordAsItsConventionSpellsIt(t *testing.T) {
	t.Parallel()
	role := goField(t)
	role.Convention = spelledPascal
	got, err := naming.Render("", naming.Name{Words: wordsOf(t, "\u1E9Ex"), Neutral: "\u1E9Ex"}, role, tablesOf(t))
	require.NoError(t, err)
	assert.Equal(t, "\u1E9Ex", got.Identifier, "a spelled capital ẞ begins an exported identifier, though ß has no simple upper case")
}

func TestRender_RefusesAPrefixItsRoleCannotBeginWith(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name   string
		prefix string
		role   naming.Role
	}{
		{"a lower-case prefix under UpperCaseLetterOnly", "code", goField(t)},
		{"a digit under NoDigitOrMark", "1x", kotlinProperty(t)},
		{"a mark under NoDigitOrMark", "\u0301x", kotlinProperty(t)},
		{"a prefix that is no UTF-8", "X\xff", goField(t)},
		{"a prefix holding a space", "Code 1", goField(t)},
		{"a prefix holding a hyphen", "Code-", goField(t)},
		{"a prefix holding a zero-width space", "X\u200b", goField(t)},
	} {
		_, err := naming.Render(tc.prefix, nameOf("user"), tc.role, tables)
		assert.ErrorIs(t, err, naming.ErrName, tc.name)
	}
}

func TestRender_RefusesWordsItCannotRender(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name string
		from naming.Name
	}{
		{"no words", naming.Name{Neutral: "user"}},
		{"an empty word", nameOf("user", "")},
		{"a word holding a space", nameOf("a b")},
		{"a word holding a separator", nameOf("a.b")},
		{"a word holding an underscore", naming.Name{Words: []naming.Word{{Canonical: "a_b"}}, Neutral: "a_b"}},
		{"a cased word", nameOf("Foo")},
		{"a zero-width space", nameOf("\u200b")},
		{"a spelling of another word", naming.Name{Words: []naming.Word{spelled("foo", "Bar")}, Neutral: "foo"}},
		{"a spelling of two words", naming.Name{Words: []naming.Word{spelled("foo", "FooBar")}, Neutral: "foo"}},
		{"a spelling holding an underscore", naming.Name{Words: []naming.Word{spelled("id", "id_")}, Neutral: "id"}},
		{"a spelling holding a space", naming.Name{Words: []naming.Word{spelled("id", " id")}, Neutral: "id"}},
		{"a spelling that is no UTF-8", naming.Name{Words: []naming.Word{spelled("id", "id\xff")}, Neutral: "id"}},
	} {
		_, err := naming.Render("", tc.from, goField(t), tables)
		assert.ErrorIs(t, err, naming.ErrName, tc.name)
	}
	_, err := naming.Render("", nameOf("user"), naming.Role{}, tables)
	assert.ErrorIs(t, err, naming.ErrRole, "the zero role")
	_, err = naming.Render("", nameOf("user"), goField(t), naming.Tables{})
	assert.ErrorIs(t, err, naming.ErrTables, "the zero tables")
}

// TestWriteByName_KeepsOneEndPerWord holds writeByName to as many word ends as
// compose gave it, each where its word ends once a mark is written by name.
// Shorten never reads past the last word's end, so no rendered answer shows an
// end too many.
func TestWriteByName_KeepsOneEndPerWord(t *testing.T) {
	t.Parallel()
	composedEnds, writtenEnds := naming.WordEndsWrittenByName(unspelled("cafe\u0301", "x"), goField(t), tablesOf(t))
	assert.Equal(t, []int{6, 7}, composedEnds, "Cafe and its combining acute, then X")
	assert.Equal(t, []int{9, 10}, writtenEnds, "Cafe, the mark written as u0301, then X")
}
