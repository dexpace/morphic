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

func TestNewTables_TakesAcronymsThatRespellALettersCase(t *testing.T) {
	t.Parallel()
	_, err := ident.NewTables(map[string]string{
		"id": "ID", "ios": "iOS", "ids": "IDs", "url": "url", "kelvin": "Kelvin", "ß": "ß", "ı": "I",
	}, nil, caseTables(t))
	assert.NoError(t, err)
}

func TestNewTables_Refuses(t *testing.T) {
	t.Parallel()
	tables := caseTables(t)
	for _, tc := range []struct {
		name           string
		acronyms       map[string]string
		characterNames ident.CharacterNames
		caseTables     ident.CaseTables
	}{
		{"the zero case tables", nil, nil, ident.CaseTables{}},
		{"an empty acronym", map[string]string{"": ""}, nil, tables},
		{"an acronym of two words", map[string]string{"a_b": "A_B"}, nil, tables},
		{"an acronym the grammar splits", map[string]string{"ipv4": "IPv4"}, nil, tables},
		{"a cased acronym", map[string]string{"Id": "ID"}, nil, tables},
		{"an acronym writing a space", map[string]string{"id": "I D"}, nil, tables},
		{"an acronym writing a hyphen", map[string]string{"id": "I-"}, nil, tables},
		{"an acronym writing other letters", map[string]string{"id": "ix"}, nil, tables},
		{"an acronym writing nothing", map[string]string{"id": ""}, nil, tables},
		{"an acronym writing more", map[string]string{"id": "IDS"}, nil, tables},
		{"an acronym writing a capital that is no simple upper case", map[string]string{"ß": "\u1E9E"}, nil, tables},
		{"an acronym upper-casing a mark, whose case is no letter's", map[string]string{"\u0345": "\u0399"}, nil, tables},
		{"an acronym rewriting a digit", map[string]string{"1": "x"}, nil, tables},
		{"an empty character sequence", nil, ident.CharacterNames{"": "nothing"}, tables},
		{"a character sequence that is no UTF-8", nil, ident.CharacterNames{"\xff": "invalid"}, tables},
		{"a character sequence holding a word character", nil, ident.CharacterNames{"a=": "a_equal"}, tables},
		{"a character name of nothing", nil, ident.CharacterNames{"=": ""}, tables},
		{"a character name with a space", nil, ident.CharacterNames{"=": "is equal"}, tables},
		{"a cased character name", nil, ident.CharacterNames{"=": "Equal"}, tables},
		{"a character name the grammar splits", nil, ident.CharacterNames{"=": "ipv4"}, tables},
		{"a character name with an empty word", nil, ident.CharacterNames{"=": "is__equal"}, tables},
		{"a character name beginning with _", nil, ident.CharacterNames{"=": "_equal"}, tables},
	} {
		_, err := ident.NewTables(tc.acronyms, tc.characterNames, tc.caseTables)
		assert.ErrorIs(t, err, ident.ErrInvalidTables, tc.name)
	}
}

func TestNewTables_RefusesTheSameEntryEveryRun(t *testing.T) {
	t.Parallel()
	acronyms := map[string]string{"zz": "Z Z", "aa": "A A", "mm": "M M"}
	characterNames := ident.CharacterNames{"~": "Tilde", "!": "Bang", "?": "Query"}
	for range 20 {
		_, err := ident.NewTables(acronyms, nil, caseTables(t))
		require.ErrorContains(t, err, `acronym "aa"`)
		_, err = ident.NewTables(nil, characterNames, caseTables(t))
		require.ErrorContains(t, err, `character name "!"`)
	}
}

func TestNewTables_KeepsNoArgument(t *testing.T) {
	t.Parallel()
	characterNames := ident.CharacterNames{"=": "equal"}
	tables, err := ident.NewTables(nil, characterNames, caseTables(t))
	require.NoError(t, err)
	characterNames["="] = "other"
	characterNames["<"] = "less_than"
	name, err := ident.FromIR(ir.Naming{Source: "=<"}, tables)
	require.NoError(t, err)
	assert.Equal(t, unspelled("equal", "u003c"), name.Words, "the caller's map changed after NewTables")
}
