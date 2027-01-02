// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
)

// madeUpTables are case tables in which x is a decimal digit and no letter,
// which no Unicode version holds, so a rule asking the unicode package of the
// building release in place of the tables answers otherwise.
const madeUpTables = `Lu 0041..005A
L 0041..005A
L 0061..0077
L 0079..007A
Nd 0030..0039
Nd 0078..0078
M 0300..036F
upper 0061..0077 -32
upper 0079..007A -32
`

// TestRules_ReadTheTablesTheyAreGiven holds each rule that asks what a
// character is to the tables, never to the building release
// (docs/emitters/refine/naming.md): the break, the start rule, a path name's
// leading word and a suffix's separator.
func TestRules_ReadTheTablesTheyAreGiven(t *testing.T) {
	t.Parallel()
	madeUpCaseTables, err := ident.ParseCaseTables("made up", madeUpTables)
	require.NoError(t, err)
	tables, err := ident.NewTables(nil, nil, madeUpCaseTables)
	require.NoError(t, err)

	assert.Equal(t, "Vx", ident.Compose("", unspelled("v", "x"), pascal, tables), "a letter beside the digit x takes no _")
	assert.Equal(t, "x_1", ident.Compose("", unspelled("x", "1"), pascal, tables), "two digits take _, x left as it is")

	role := ident.Role{Convention: pascal, LeadingWord: "type", Start: ident.NoDigitOrMark}
	got, err := ident.Render("", nameOf("x"), role, tables)
	require.NoError(t, err)
	assert.Equal(t, "Typex", got.Identifier, "a name beginning with the digit x takes the leading word")

	path, err := ident.RenderPathSegment(nameOf("x"), ident.PathRole{LeadingWord: "pkg"}, tables)
	require.NoError(t, err)
	assert.Equal(t, "pkgx", path.Identifier, "a path name beginning with the digit x takes the leading word")

	scope, err := ident.NewScope(ident.Exact, nil, ident.EscapeUnderscore)
	require.NoError(t, err)
	symbols, _, err := ident.Resolve(scope, tables, []ident.Member{member("a", "Ax", "ax"), member("b", "Ax", "ax")})
	require.NoError(t, err)
	assert.Equal(t, "Ax_2", symbols["b"].Identifier, "a suffix after the digit x takes _")
}
