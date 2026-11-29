// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/internal/harness/openapicases"
)

// TestCases_GroupAnchorsAreTheReachTables holds the schema cases' own group
// list to the rule table's reach: at each version the cases are written at,
// every keyword the Schema Object defines there that moves with a group is
// listed with the anchors the table names for it, those the Schema Object
// defines there, and the list names no other keyword. A split the cases write
// then never parts a keyword from its anchor by the table's own reading.
func TestCases_GroupAnchorsAreTheReachTables(t *testing.T) {
	t.Parallel()
	schema, ok := specrules.Table().Object(specrules.Schema)
	require.True(t, ok)
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		minor, ok := specrules.ParseMinor(version)
		require.True(t, ok, version)
		schemaRules, unread := specrules.Table().SchemaRules(version, "")
		require.False(t, unread, version)
		defined := map[string]bool{}
		for _, field := range schema.Fields {
			if field.Defined.Holds(minor) {
				defined[field.Name] = true
			}
		}
		want := map[string][]string{}
		for name := range defined {
			if schemaRules.KeywordReachOf(name) != specrules.KeywordReachWithGroup {
				continue
			}
			anchors := slices.DeleteFunc(slices.Clone(schemaRules.GroupAnchorKeywords(name)), func(anchor string) bool {
				return !defined[anchor]
			})
			if len(anchors) > 0 {
				want[name] = slices.Sorted(slices.Values(anchors))
			}
		}
		got := map[string][]string{}
		for name, anchors := range openapicases.GroupAnchorKeywords(version) {
			got[name] = slices.Sorted(slices.Values(anchors))
		}
		require.NotEmpty(t, want, "%s: the table moves some keyword with a group", version)
		assert.Equal(t, want, got, "%s: the cases' group list is the table's", version)
	}
}
