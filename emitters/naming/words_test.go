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

// tablesOf returns Unicode 17.0.0's tables with version 1's character names
// and no acronyms.
func tablesOf(t *testing.T) naming.Tables {
	t.Helper()
	tables, err := naming.NewTables(nil, naming.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	return tables
}

// spelled returns a word beside its spelling.
func spelled(canonical, source string) naming.Word {
	return naming.Word{Canonical: canonical, Source: source}
}

// unspelled returns words with no spelling.
func unspelled(canonicals ...string) []naming.Word {
	words := make([]naming.Word, len(canonicals))
	for i, canonical := range canonicals {
		words[i] = naming.Word{Canonical: canonical}
	}
	return words
}

func TestNameOf_AlignsEachSpellingWithItsWord(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name   string
		naming ir.Naming
		want   naming.Name
	}{
		{"an acronym inside a camel name", ir.NamingFor("iOSVersion"),
			naming.Name{Words: []naming.Word{spelled("i", "i"), spelled("os", "OS"), spelled("version", "Version")}, Neutral: "i_os_version"}},
		{"a digit and an acronym tail", ir.NamingFor("HTTPServer2FA"),
			naming.Name{Words: []naming.Word{spelled("http", "HTTP"), spelled("server", "Server"), spelled("2", "2"), spelled("fa", "FA")}, Neutral: "http_server_2_fa"}},
		{"a Kelvin sign, which lower-cases to k", ir.NamingFor("\u212Aelvin"),
			naming.Name{Words: []naming.Word{spelled("kelvin", "\u212Aelvin")}, Neutral: "kelvin"}},
		{"separators", ir.NamingFor("user-id.v2"),
			naming.Name{Words: []naming.Word{spelled("user", "user"), spelled("id", "id"), spelled("v", "v"), spelled("2", "2")}, Neutral: "user_id_v_2"}},
		{"a hint", ir.Naming{Hint: "connection_domain"},
			naming.Name{Words: unspelled("connection", "domain"), Neutral: "connection_domain", FromHint: true}},
		{"a canonical the source does not derive", ir.Naming{Source: "X", Canonical: "not_derived"},
			naming.Name{Words: unspelled("not", "derived"), Neutral: "not_derived"}},
		{"as many words as the source, which does not derive them", ir.Naming{Source: "FooBar", Canonical: "baz_qux"},
			naming.Name{Words: unspelled("baz", "qux"), Neutral: "baz_qux"}},
		{"a canonical and a hint", ir.Naming{Canonical: "user", Hint: "other"},
			naming.Name{Words: unspelled("user"), Neutral: "user"}},
		{"a malformed canonical, split as it is", ir.Naming{Canonical: "a__b"},
			naming.Name{Words: unspelled("a", "", "b"), Neutral: "a__b"}},
	} {
		got, err := naming.NameOf(tc.naming, tables)
		require.NoError(t, err, tc.name)
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tc.name, diff)
		}
	}
}

func TestNameOf_NamesANameWithNoWordsByItsCharacters(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		source string
		want   []string
	}{
		{">=", []string{"greater", "than", "or", "equal"}},
		{"=>", []string{"equal", "greater", "than"}},
		{"<=>", []string{"less", "than", "or", "equal", "greater", "than"}},
		{"***", []string{"asterisk", "asterisk", "asterisk"}},
		{"→", []string{"u2192"}},
		{"§", []string{"u00a7"}},
		{"\U0001F600", []string{"u1f600"}},
		{"\xff", []string{"ufffd"}},
		{"\u200B", []string{"u200b"}},
		{" ", []string{"space"}},
		{"_", []string{"underscore"}},
	} {
		got, err := naming.NameOf(ir.Naming{Source: tc.source}, tables)
		require.NoError(t, err, "%q", tc.source)
		want := naming.Name{Words: unspelled(tc.want...), Neutral: tc.source, Inferred: naming.InferredCharacterNames}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%q (-want +got):\n%s", tc.source, diff)
		}
	}
}

func TestNameOf_TakesTheLongestEntryAndNamesTheRest(t *testing.T) {
	t.Parallel()
	tables, err := naming.NewTables(nil, naming.CharacterNames{
		"<=": "less_than_or_equal", "<=>": "spaceship", "==": "equal",
	}, caseTables(t))
	require.NoError(t, err)
	for _, tc := range []struct {
		source string
		want   []string
	}{
		{"<=>", []string{"spaceship"}},
		{"<=<", []string{"less", "than", "or", "equal", "u003c"}},
		{"<", []string{"u003c"}},
		{"<>", []string{"u003c", "u003e"}},
		{"===", []string{"equal", "u003d"}},
	} {
		got, nameErr := naming.NameOf(ir.Naming{Source: tc.source}, tables)
		require.NoError(t, nameErr, "%q", tc.source)
		assert.Equal(t, unspelled(tc.want...), got.Words, "%q", tc.source)
	}
}

func TestNameOf_Refuses(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, tc := range []struct {
		name    string
		naming  ir.Naming
		message string
	}{
		{"no name at all", ir.Naming{}, "naming holds no name"},
		{"aliases alone", ir.Naming{Aliases: []string{"a"}}, "naming holds no name"},
		{"a source holding words with none beside it", ir.Naming{Source: "abc"}, `source "abc" holds words`},
		{"a source holding a word among other characters", ir.Naming{Source: "<a>"}, `source "<a>" holds words`},
	} {
		_, err := naming.NameOf(tc.naming, tables)
		assert.ErrorIs(t, err, naming.ErrName, tc.name)
		assert.ErrorContains(t, err, tc.message, tc.name)
	}
	_, err := naming.NameOf(ir.NamingFor("user"), naming.Tables{})
	assert.ErrorIs(t, err, naming.ErrTables, "the zero tables")
}

func TestNameOfOwnerPath_MultipleNames(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		path []ir.Naming
		want naming.Name
	}{
		"declared names and a hint": {
			path: []ir.Naming{ir.NamingFor("DNSZone"), ir.NamingFor("planTier"), {Hint: "item"}},
			want: naming.Name{
				Words: []naming.Word{spelled("dns", "DNS"), spelled("zone", "Zone"), spelled("plan", "plan"), spelled("tier", "Tier"),
					{Canonical: "item"}},
				Neutral: "dns_zone_plan_tier_item", FromHint: true,
			},
		},
		"a name given by its characters, first": {
			path: []ir.Naming{{Source: "<"}, {Source: ">"}, ir.NamingFor("Filter")},
			want: naming.Name{
				Words:   []naming.Word{{Canonical: "less"}, {Canonical: "than"}, {Canonical: "greater"}, {Canonical: "than"}, spelled("filter", "Filter")},
				Neutral: "<_>_filter", FromHint: true, Inferred: naming.InferredCharacterNames,
			},
		},
		"a name given by its characters, last": {
			path: []ir.Naming{{Hint: "item"}, {Source: "<"}},
			want: naming.Name{
				Words:   []naming.Word{{Canonical: "item"}, {Canonical: "less"}, {Canonical: "than"}},
				Neutral: "item_<", FromHint: true, Inferred: naming.InferredCharacterNames,
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := naming.NameOfOwnerPath(tc.path, tablesOf(t))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestNameOfOwnerPath_InvalidPath(t *testing.T) {
	t.Parallel()
	_, err := naming.NameOfOwnerPath(nil, tablesOf(t))
	assert.ErrorIs(t, err, naming.ErrName, "an empty path")
	_, err = naming.NameOfOwnerPath([]ir.Naming{ir.NamingFor("Zone"), {}}, tablesOf(t))
	assert.ErrorIs(t, err, naming.ErrName, "a step of no name")
	assert.ErrorContains(t, err, "name 1 of an owner path")
	_, err = naming.NameOfOwnerPath([]ir.Naming{ir.NamingFor("Zone")}, naming.Tables{})
	assert.ErrorIs(t, err, naming.ErrTables)
}

func TestName_Extended(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	user, err := naming.NameOf(ir.NamingFor("User"), tables)
	require.NoError(t, err)
	created, err := user.Extended([]string{"create"})
	require.NoError(t, err)
	assert.Equal(t, naming.Name{Words: []naming.Word{spelled("user", "User"), {Canonical: "create"}}, Neutral: "user_create"}, created)

	hinted, err := naming.NameOf(ir.Naming{Hint: "connection_domain"}, tables)
	require.NoError(t, err)
	patched, err := hinted.Extended([]string{"update", "patch"})
	require.NoError(t, err)
	assert.Equal(t, naming.Name{Words: unspelled("connection", "domain", "update", "patch"), Neutral: "connection_domain_update_patch", FromHint: true}, patched)

	named, err := naming.NameOf(ir.Naming{Source: "*"}, tables)
	require.NoError(t, err)
	extended, err := named.Extended([]string{"create"})
	require.NoError(t, err)
	assert.Equal(t, naming.InferredCharacterNames, extended.Inferred, "a character-named name stays marked")
}

func TestName_ExtendedSharesNoWords(t *testing.T) {
	t.Parallel()
	roomy := naming.Name{Words: append(make([]naming.Word, 0, 4), naming.Word{Canonical: "user"}), Neutral: "user"}
	first, err := roomy.Extended([]string{"create"})
	require.NoError(t, err)
	second, err := roomy.Extended([]string{"update"})
	require.NoError(t, err)
	assert.Equal(t, unspelled("user", "create"), first.Words, "a second extension leaves the first's words")
	assert.Equal(t, unspelled("user", "update"), second.Words)
	assert.Equal(t, unspelled("user"), roomy.Words)
}

func TestName_ExtendedRefuses(t *testing.T) {
	t.Parallel()
	user := naming.Name{Words: unspelled("user"), Neutral: "user"}
	for _, tc := range []struct {
		name  string
		from  naming.Name
		words []string
	}{
		{"the zero name", naming.Name{}, []string{"create"}},
		{"a name with no neutral name", naming.Name{Words: unspelled("user")}, []string{"create"}},
		{"a name with no words", naming.Name{Neutral: "user"}, []string{"create"}},
		{"no words", user, nil},
		{"an empty word", user, []string{""}},
		{"two words in one", user, []string{"update_patch"}},
		{"a cased word", user, []string{"Create"}},
		{"words the grammar splits", user, []string{"ipv4"}},
		{"a word after a good one", user, []string{"create", "a b"}},
	} {
		_, err := tc.from.Extended(tc.words)
		assert.ErrorIs(t, err, naming.ErrName, tc.name)
	}
}
