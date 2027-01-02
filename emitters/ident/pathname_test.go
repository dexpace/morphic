// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/ir"
)

// pathRole returns a path role leading with leadingWord, capped at limit bytes
// where limit is not zero.
func pathRole(t *testing.T, leadingWord string, limit int) ident.PathRole {
	t.Helper()
	role := ident.PathRole{LeadingWord: leadingWord}
	if limit != 0 {
		role.MaxBytes = byteLimitOf(t, limit)
	}
	return role
}

func TestRenderPathSegment(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name string
		from ident.Name
		want ident.Rendered
	}{
		{"words joined", nameOf("user", "accounts"), plain("useraccounts")},
		{"spelled words, read as their neutral form", ident.Name{Words: wordsOf(t, "UserAccounts"), Neutral: "user_accounts"}, plain("useraccounts")},
		{"a fold", nameOf("straße"), plain("strasse")},
		{"letters past ASCII", nameOf("日本"), shaped("u65e5u672c", ident.InferredCharacterNames)},
		{"a decomposed café", nameOf("cafe\u0301"), shaped("cafeu0301", ident.InferredCharacterNames)},
		{"a break letter case marks", nameOf("set", "up"), plain("setup")},
		{"one word", nameOf("setup"), plain("setup")},
		{"a digraph letter, which folds to itself", nameOf("ǆx"), shaped("u01c6x", ident.InferredCharacterNames)},
		{"the first and last of a-z and 0-9, kept", nameOf("az", "09"), plain("az09")},
		{"marks across a word's end, in canonical order", nameOf("a\u0301", "\u0316"),
			shaped("au0316u0301", ident.InferredCharacterNames)},
	} {
		got, err := ident.RenderPathSegment(tc.from, pathRole(t, "", 0), tables)
		require.NoError(t, err, tc.name)
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tc.name, diff)
		}
	}
}

func TestRenderPathSegment_LeadsADigitOrAMark(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name    string
		leading string
		from    ident.Name
		want    string
		led     bool
	}{
		{"a digit", "pkg", nameOf("2", "fa"), "pkg2fa", true},
		{"a mark", "pkg", nameOf("\u0301x"), "pkgu0301x", true},
		{"a digit past ASCII", "pkg", nameOf("٣x"), "pkgu0663x", true},
		{"U+0345, which the fold makes a letter", "pkg", nameOf("\u0345x"), "u03b9x", false},
		{"a letter", "pkg", nameOf("user"), "user", false},
		{"a letter written by its name", "pkg", nameOf("日本"), "u65e5u672c", false},
		{"no leading word", "", nameOf("2", "fa"), "2fa", false},
		{"a leading word folded", "straße", nameOf("2"), "strasse2", true},
	} {
		got, err := ident.RenderPathSegment(tc.from, pathRole(t, tc.leading, 0), tables)
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.want, got.Identifier, tc.name)
		assert.Equal(t, tc.led, strings.HasPrefix(string(got.Inferred), string(ident.InferredLeadingWord)), tc.name)
	}
}

func TestRenderPathSegment_ListsWhatItInferred(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	equal, err := ident.FromIR(ir.Naming{Source: "="}, tables)
	require.NoError(t, err)
	digitFirst, err := ident.NewTables(nil, ident.CharacterNames{"+": "1_up"}, caseTables(t))
	require.NoError(t, err)
	oneUp, err := ident.FromIR(ir.Naming{Source: "+"}, digitFirst)
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		from ident.Name
		role ident.PathRole
		want ir.Inferred
	}{
		{"nothing", nameOf("user"), pathRole(t, "pkg", 110), ""},
		{"a leading word", nameOf("2fa"), pathRole(t, "pkg", 110), ident.InferredLeadingWord},
		{"characters written by name", nameOf("日本"), pathRole(t, "pkg", 110), ident.InferredCharacterNames},
		{"a cut", nameOf(strings.Repeat("a", 111)), pathRole(t, "pkg", 110), ident.InferredShortened},
		{"the name's own character names", equal, pathRole(t, "pkg", 110), ident.InferredCharacterNames},
		{"the name's own character names, led", oneUp, pathRole(t, "pkg", 110),
			ident.InferredLeadingWord + "," + ident.InferredCharacterNames},
		{"all three in order", nameOf("2" + strings.Repeat("ж", 30)), pathRole(t, "pkg", 110),
			ident.InferredLeadingWord + "," + ident.InferredCharacterNames + "," + ident.InferredShortened},
	} {
		got, pathNameErr := ident.RenderPathSegment(tc.from, tc.role, tables)
		require.NoError(t, pathNameErr, tc.name)
		assert.Equal(t, tc.want, got.Inferred, tc.name)
		assert.False(t, got.NeedsQuoting, tc.name)
	}
}

func TestRenderPathSegment_HoldsItsByteLimit(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	cyrillic := strings.Repeat("а", 30)
	got, err := ident.RenderPathSegment(nameOf(cyrillic), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	written := strings.Repeat("u0430", 30)
	assert.Equal(t, written, got.Unshortened, "30 Cyrillic letters are 150 bytes written by name")
	assert.Equal(t, written[:102]+hashOf(written), got.Identifier, "the first 102 bytes and eight hex digits")
	assert.Len(t, got.Identifier, 110)

	sharing, err := ident.RenderPathSegment(nameOf(strings.Repeat("а", 29)+"b"), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	assert.Equal(t, got.Identifier[:102], sharing.Identifier[:102], "the two share their first 102 bytes")
	assert.NotEqual(t, got.Identifier, sharing.Identifier, "and differ in their hash")

	atTheCap, err := ident.RenderPathSegment(nameOf(strings.Repeat("a", 110)), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("a", 110), atTheCap.Identifier, "a name of 110 bytes is kept")

	uncapped, err := ident.RenderPathSegment(nameOf(cyrillic), pathRole(t, "", 0), tables)
	require.NoError(t, err)
	assert.Equal(t, written, uncapped.Identifier, "the zero cap keeps any length")
}

func TestPathRole_ValidateRefuses(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, leading := range []string{"Pkg", "my_pkg", "pkg2", "2", "\u0301x", "p k"} {
		assert.ErrorIs(t, ident.PathRole{LeadingWord: leading}.Validate(tables), ident.ErrInvalidRole, "leading word %q", leading)
		_, err := ident.RenderPathSegment(nameOf("user"), ident.PathRole{LeadingWord: leading}, tables)
		assert.ErrorIs(t, err, ident.ErrInvalidRole, "RenderPathSegment, leading word %q", leading)
	}
	assert.ErrorIs(t, ident.PathRole{}.Validate(ident.Tables{}), ident.ErrInvalidTables, "the zero tables")
	assert.NoError(t, ident.PathRole{}.Validate(tables), "no leading word")
	assert.NoError(t, ident.PathRole{LeadingWord: "\u0345x"}.Validate(tables), "U+0345 folds to a letter")
	_, err := ident.RenderPathSegment(ident.Name{Neutral: "user"}, ident.PathRole{}, tables)
	assert.ErrorIs(t, err, ident.ErrUnrenderableName, "no words")
}
