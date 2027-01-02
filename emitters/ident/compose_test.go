// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/ir"
)

// The conventions the tests compose under.
var (
	pascal        = ident.Convention{First: ident.Capital, Rest: ident.Capital}
	spelledPascal = ident.Convention{First: ident.Capital, Rest: ident.Capital, PreserveSourceCase: true}
	camel         = ident.Convention{First: ident.Lower, Rest: ident.Capital}
	upperSnake    = ident.Convention{Separator: "_", First: ident.Upper, Rest: ident.Upper}
	snake         = ident.Convention{Separator: "_", First: ident.Lower, Rest: ident.Lower}
)

// wordsOf returns the words FromIR reads in a source name, each spelled.
func wordsOf(t *testing.T, source string) []ident.Word {
	t.Helper()
	name, err := ident.FromIR(ir.NamingFor(source), tablesOf(t))
	require.NoError(t, err)
	return name.Words
}

// tablesWithAcronyms returns Unicode 17.0.0's tables with acronyms.
func tablesWithAcronyms(t *testing.T, acronyms map[string]string) ident.Tables {
	t.Helper()
	tables, err := ident.NewTables(acronyms, nil, caseTables(t))
	require.NoError(t, err)
	return tables
}

// composeRow is one name composed under a convention.
type composeRow struct {
	name       string
	prefix     string
	words      []ident.Word
	convention ident.Convention
	tables     ident.Tables
	want       string
}

// checkCompose holds each row to its identifier.
func checkCompose(t *testing.T, rows []composeRow) {
	t.Helper()
	for _, row := range rows {
		assert.Equal(t, row.want, ident.Compose(row.prefix, row.words, row.convention, row.tables), row.name)
	}
}

func TestCompose_PascalAndCamel(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"spelled Pascal, an acronym inside", "", wordsOf(t, "iOSVersion"), spelledPascal, tables, "IOSVersion"},
		{"spelled Pascal, an acronym tail and a digit", "", wordsOf(t, "HTTPServer2FA"), spelledPascal, tables, "HTTPServer2FA"},
		{"unspelled Pascal", "", wordsOf(t, "iOSVersion"), pascal, tables, "IOsVersion"},
		{"unspelled Pascal, a digit", "", wordsOf(t, "HTTPServer2FA"), pascal, tables, "HttpServer2Fa"},
		{"camel", "", unspelled("user", "id"), camel, tables, "userId"},
		{"camel keeps a spelled first word lower", "", wordsOf(t, "IDToken"), ident.Convention{First: ident.Lower, Rest: ident.Capital, PreserveSourceCase: true}, tables, "idToken"},
		{"an acronym", "", unspelled("user", "id"), pascal, tablesWithAcronyms(t, map[string]string{"id": "ID"}), "UserID"},
		{"camel's first word reads no acronym", "", unspelled("id", "token"), camel, tablesWithAcronyms(t, map[string]string{"id": "ID"}), "idToken"},
	})
}

func TestCompose_JoinedAndUpper(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"upper snake", "", unspelled("value", "10002"), upperSnake, tables, "VALUE_10002"},
		{"upper reads no acronym", "", unspelled("user", "id"), upperSnake, tablesWithAcronyms(t, map[string]string{"id": "iD"}), "USER_ID"},
		{"upper reads no spelling", "", wordsOf(t, "iOSVersion"), ident.Convention{Separator: "_", First: ident.Upper, Rest: ident.Upper, PreserveSourceCase: true}, tables, "I_OS_VERSION"},
		{"upper leaves ß, which has no simple upper case", "", unspelled("straße"), upperSnake, tables, "STRAßE"},
		{"snake", "", unspelled("user", "id"), snake, tables, "user_id"},
		{"a joined convention writes no second underscore", "", unspelled("v", "1", "2"), snake, tables, "v_1_2"},
		{"a joined convention after a prefix", "VALUE", unspelled("1"), upperSnake, tables, "VALUE_1"},
	})
}

func TestCompose_MarksABreakLetterCaseCannot(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"two digit words", "", unspelled("v", "1", "2"), pascal, tables, "V1_2"},
		{"one digit word", "", unspelled("v", "12"), pascal, tables, "V12"},
		{"a letter of no case after a digit", "", unspelled("v", "1", "日本"), pascal, tables, "V1日本"},
		{"a letter of no case", "", unspelled("a", "日本"), pascal, tables, "A_日本"},
		{"one word holding it", "", unspelled("a日本"), pascal, tables, "A日本"},
		{"letters beside digits", "", unspelled("type", "10", "gbps", "to", "100", "gbps"), pascal, tables, "Type10GbpsTo100Gbps"},
		{"a letter with no upper case", "", unspelled("a", "ß"), pascal, tables, "A_ß"},
		{"an upper-case letter", "", unspelled("count", "ℤ"), pascal, tables, "Count_ℤ"},
		{"a prefix ending in a digit", "V1", unspelled("2"), pascal, tables, "V1_2"},
		{"a prefix ending in a letter", "V", unspelled("12"), pascal, tables, "V12"},
		{"a prefix before a number", "Code", unspelled("1000"), pascal, tables, "Code1000"},
		{"a mark alone", "", unspelled("x", "\u0301", "1"), pascal, tables, "X_\u0301_1"},
		{"a mark beside a digit", "", unspelled("x", "\u03011"), pascal, tables, "X_\u03011"},
		{"a digit after a mark", "", unspelled("x", "1\u0301", "2"), pascal, tables, "X1\u0301_2"},
		{"a digit word after a mark", "", unspelled("cafe\u0301", "2"), pascal, tables, "Cafe\u0301_2"},
		{"camel", "", unspelled("v", "1", "2"), camel, tables, "v1_2"},
	})
}

func TestCompose_ReadsTheBreakOnTheWordAsWritten(t *testing.T) {
	t.Parallel()
	ios := tablesWithAcronyms(t, map[string]string{"ios": "iOS"})
	identity := tablesWithAcronyms(t, map[string]string{"id": "id"})
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"an acronym that leaves the first letter lower", "", unspelled("user", "ios"), spelledPascal, ios, "User_iOS"},
		{"the spelling an acronym could meet", "", wordsOf(t, "useriOS"), spelledPascal, ios, "UseriOS"},
		{"an acronym writing the word as it is", "", unspelled("user", "id"), pascal, identity, "User_id"},
		{"one word an acronym could meet", "", unspelled("userid"), pascal, identity, "Userid"},
		{"a spelling's capital marks a break", "", wordsOf(t, "aẞx"), spelledPascal, tables, "Aẞx"},
		{"the same words unspelled", "", wordsOf(t, "aẞx"), pascal, tables, "A_ßx"},
	})
}

func TestCompose_ReadsAnAcronymBeforeASpelling(t *testing.T) {
	t.Parallel()
	words := []ident.Word{spelled("i", "i"), spelled("os", "Os"), spelled("version", "Version")}
	checkCompose(t, []composeRow{
		{"an acronym over a spelling", "", words, spelledPascal, tablesWithAcronyms(t, map[string]string{"os": "OS"}), "IOSVersion"},
		{"a spelling with no acronym", "", wordsOf(t, "iOSVersion"), spelledPascal, tablesOf(t), "IOSVersion"},
		{"neither", "", wordsOf(t, "iOSVersion"), pascal, tablesOf(t), "IOsVersion"},
		{"an acronym under a convention reading no spelling", "", words, pascal, tablesWithAcronyms(t, map[string]string{"os": "OS"}), "IOSVersion"},
	})
}

func TestCompose_TreatsAPrefixAsTheFirstWord(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"camel after a prefix", "user", unspelled("id"), camel, tables, "userId"},
		{"Pascal after a prefix", "Version", unspelled("1", "0"), pascal, tables, "Version1_0"},
	})
}

func TestCompose_CasesLettersAlone(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	checkCompose(t, []composeRow{
		{"Upper leaves U+0345, a mark", "", unspelled("\u0345x"), upperSnake, tables, "\u0345X"},
		{"Capital leaves U+0345 first", "", unspelled("a", "\u0345x"), pascal, tables, "A_\u0345x"},
		{"U+0345 alone between words", "", unspelled("x", "\u0345", "1"), pascal, tables, "X_\u0345_1"},
		{"U+0345 beside a digit", "", unspelled("x", "\u03451"), pascal, tables, "X_\u03451"},
		{"a prefix ending in U+0345", "X_\u0345", unspelled("1"), pascal, tables, "X_\u0345_1"},
		{"a word beginning with U+0345 after a prefix", "X", unspelled("\u03451"), pascal, tables, "X_\u03451"},
	})
}

func TestCompose_WritesACaseOutsideTheVocabularyAsItsNeutralWord(t *testing.T) {
	t.Parallel()
	outside := ident.Convention{Separator: "_", First: 0, Rest: 99}
	assert.Equal(t, "user_id", ident.Compose("", unspelled("user", "id"), outside, tablesOf(t)))
}
