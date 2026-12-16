// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir"
)

// pathRole returns a path role leading with leadingWord, capped at limit bytes
// where limit is not zero.
func pathRole(t *testing.T, leadingWord string, limit int) naming.PathRole {
	t.Helper()
	role := naming.PathRole{LeadingWord: leadingWord}
	if limit != 0 {
		role.Cap = capAt(t, limit)
	}
	return role
}

func TestPathName(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name string
		from naming.Name
		want naming.Rendered
	}{
		{"words joined", nameOf("user", "accounts"), plain("useraccounts")},
		{"spelled words, read as their neutral form", naming.Name{Words: wordsOf(t, "UserAccounts"), Neutral: "user_accounts"}, plain("useraccounts")},
		{"a fold", nameOf("straße"), plain("strasse")},
		{"letters past ASCII", nameOf("日本"), shaped("u65e5u672c", naming.InferredCharacterNames)},
		{"a decomposed café", nameOf("cafe\u0301"), shaped("cafeu0301", naming.InferredCharacterNames)},
		{"a break letter case marks", nameOf("set", "up"), plain("setup")},
		{"one word", nameOf("setup"), plain("setup")},
		{"a digraph letter, which folds to itself", nameOf("ǆx"), shaped("u01c6x", naming.InferredCharacterNames)},
		{"the first and last of a-z and 0-9, kept", nameOf("az", "09"), plain("az09")},
		{"marks across a word's end, in canonical order", nameOf("a\u0301", "\u0316"),
			shaped("au0316u0301", naming.InferredCharacterNames)},
	} {
		got, err := naming.PathName(tc.from, pathRole(t, "", 0), tables)
		require.NoError(t, err, tc.name)
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tc.name, diff)
		}
	}
}

func TestPathName_LeadsADigitOrAMark(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name    string
		leading string
		from    naming.Name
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
		got, err := naming.PathName(tc.from, pathRole(t, tc.leading, 0), tables)
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.want, got.Identifier, tc.name)
		assert.Equal(t, tc.led, strings.HasPrefix(string(got.Inferred), string(naming.InferredLeadingWord)), tc.name)
	}
}

func TestPathName_ListsWhatItInferred(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	equal, err := naming.NameOf(ir.Naming{Source: "="}, tables)
	require.NoError(t, err)
	digitFirst, err := naming.NewTables(nil, naming.CharacterNames{"+": "1_up"}, caseTables(t))
	require.NoError(t, err)
	oneUp, err := naming.NameOf(ir.Naming{Source: "+"}, digitFirst)
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		from naming.Name
		role naming.PathRole
		want ir.Inferred
	}{
		{"nothing", nameOf("user"), pathRole(t, "pkg", 110), ""},
		{"a leading word", nameOf("2fa"), pathRole(t, "pkg", 110), naming.InferredLeadingWord},
		{"characters written by name", nameOf("日本"), pathRole(t, "pkg", 110), naming.InferredCharacterNames},
		{"a cut", nameOf(strings.Repeat("a", 111)), pathRole(t, "pkg", 110), naming.InferredShortened},
		{"the name's own character names", equal, pathRole(t, "pkg", 110), naming.InferredCharacterNames},
		{"the name's own character names, led", oneUp, pathRole(t, "pkg", 110),
			naming.InferredLeadingWord + "," + naming.InferredCharacterNames},
		{"all three in order", nameOf("2" + strings.Repeat("ж", 30)), pathRole(t, "pkg", 110),
			naming.InferredLeadingWord + "," + naming.InferredCharacterNames + "," + naming.InferredShortened},
	} {
		got, pathNameErr := naming.PathName(tc.from, tc.role, tables)
		require.NoError(t, pathNameErr, tc.name)
		assert.Equal(t, tc.want, got.Inferred, tc.name)
		assert.False(t, got.HoldsUnwritable, tc.name)
	}
}

func TestPathName_HoldsItsCap(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	cyrillic := strings.Repeat("а", 30)
	got, err := naming.PathName(nameOf(cyrillic), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	written := strings.Repeat("u0430", 30)
	assert.Equal(t, written, got.Unshortened, "30 Cyrillic letters are 150 bytes written by name")
	assert.Equal(t, written[:102]+hashOf(written), got.Identifier, "the first 102 bytes and eight hex digits")
	assert.Len(t, got.Identifier, 110)

	sharing, err := naming.PathName(nameOf(strings.Repeat("а", 29)+"b"), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	assert.Equal(t, got.Identifier[:102], sharing.Identifier[:102], "the two share their first 102 bytes")
	assert.NotEqual(t, got.Identifier, sharing.Identifier, "and differ in their hash")

	atTheCap, err := naming.PathName(nameOf(strings.Repeat("a", 110)), pathRole(t, "", 110), tables)
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("a", 110), atTheCap.Identifier, "a name of 110 bytes is kept")

	uncapped, err := naming.PathName(nameOf(cyrillic), pathRole(t, "", 0), tables)
	require.NoError(t, err)
	assert.Equal(t, written, uncapped.Identifier, "the zero cap keeps any length")
}

func TestPathRole_ValidateRefuses(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, leading := range []string{"Pkg", "my_pkg", "pkg2", "2", "\u0301x", "p k"} {
		assert.ErrorIs(t, naming.PathRole{LeadingWord: leading}.Validate(tables), naming.ErrRole, "leading word %q", leading)
		_, err := naming.PathName(nameOf("user"), naming.PathRole{LeadingWord: leading}, tables)
		assert.ErrorIs(t, err, naming.ErrRole, "PathName, leading word %q", leading)
	}
	assert.ErrorIs(t, naming.PathRole{}.Validate(naming.Tables{}), naming.ErrTables, "the zero tables")
	assert.NoError(t, naming.PathRole{}.Validate(tables), "no leading word")
	assert.NoError(t, naming.PathRole{LeadingWord: "\u0345x"}.Validate(tables), "U+0345 folds to a letter")
	_, err := naming.PathName(naming.Name{Neutral: "user"}, naming.PathRole{}, tables)
	assert.ErrorIs(t, err, naming.ErrName, "no words")
}
