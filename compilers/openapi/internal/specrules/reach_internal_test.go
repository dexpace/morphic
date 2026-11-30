// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"go/constant"
	"go/types"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// rowKeywords returns every keyword schemaRules defines or defines later.
func rowKeywords(schemaRules SchemaRules) []string {
	return slices.Concat(slices.Collect(maps.Keys(schemaRules.rows.fields)), slices.Collect(maps.Keys(schemaRules.rows.later)))
}

// TestKeywordReach_EveryKeywordOfEveryDialectHasOne pins that the reach table
// classes every keyword a row defines, or defines later, so no keyword of any
// dialect takes a reach by being missed; that each keyword moving with a group
// names its anchors, each a keyword of the same row that reaches any conjunct
// where no dependent stands beside it; and that a keyword of any other reach
// names none.
func TestKeywordReach_EveryKeywordOfEveryDialectHasOne(t *testing.T) {
	t.Parallel()
	classes := []KeywordReach{KeywordReachAnyConjunct, KeywordReachWithGroup, KeywordReachOwnObject, KeywordReachConjunct}
	rows := everySchemaRow(t)
	read := 0
	for row, schemaRules := range rows {
		inRow := map[string]bool{}
		for _, name := range rowKeywords(schemaRules) {
			inRow[name] = true
		}
		for name := range inRow {
			read++
			reach := schemaRules.KeywordReachOf(name)
			assert.Contains(t, classes, reach, "%s classes %s", row, name)
			anchors := schemaRules.GroupAnchorKeywords(name)
			if reach != KeywordReachWithGroup {
				assert.Empty(t, anchors, "%s: %s moves with no group", row, name)
				continue
			}
			assert.NotEmpty(t, anchors, "%s: %s names the anchors it moves with", row, name)
			for _, anchor := range anchors {
				assert.True(t, inRow[anchor], "%s: %s's anchor %s is a keyword of the same row", row, name, anchor)
				assert.Equal(t, KeywordReachAnyConjunct, schemaRules.KeywordReachOf(anchor), "%s: %s anchors a group", row, anchor)
			}
		}
	}
	require.NotEmpty(t, rows, "read no row")
	require.NotZero(t, read, "read no keyword")
}

// TestKeywordReach_EveryReachHoldsAKeyword pins the other direction: each
// reach the package declares, read off its constants rather than a list here,
// is the reach of a keyword some row defines, so no class is one no keyword
// lands in.
func TestKeywordReach_EveryReachHoldsAKeyword(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/specrules")
	require.NoError(t, err)
	named, err := pkg.Named("KeywordReach")
	require.NoError(t, err)

	held := map[KeywordReach]bool{}
	for _, schemaRules := range everySchemaRow(t) {
		for _, name := range rowKeywords(schemaRules) {
			held[schemaRules.KeywordReachOf(name)] = true
		}
	}
	declared := 0
	for c := range pkg.Objects[*types.Const]() {
		if !types.Identical(c.Type(), named) {
			continue
		}
		declared++
		v, exact := constant.Uint64Val(c.Val())
		require.True(t, exact, c.Name())
		assert.True(t, held[KeywordReach(v)], "no keyword of any row reaches as %s", c.Name())
	}
	require.Greater(t, declared, 1, "read no reach")
}

// TestKeywordReach_ClassesEachKeywordAsItsDialectReadsIt pins the classes a
// keyword takes by the dialect reading it: 3.0's items, a draft's items and a
// numeric exclusive bound reach any conjunct, while 2020-12's items, a draft's
// additionalItems, a boolean exclusive bound and 3.0's nullable move with
// their anchors; the identifiers, the unevaluated keywords and a key no
// dialect defines are their object's own; the references and the applicators
// are conjuncts; and an extension reaches any conjunct.
func TestKeywordReach_ClassesEachKeywordAsItsDialectReadsIt(t *testing.T) {
	t.Parallel()
	const (
		draft04   = "http://json-schema.org/draft-04/schema#"
		draft07   = "http://json-schema.org/draft-07/schema#"
		draft2019 = "https://json-schema.org/draft/2019-09/schema"
	)
	for _, tc := range []struct {
		version, dialect, keyword string
		reach                     KeywordReach
		anchors                   []string
	}{
		{"3.0.3", "", "items", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "nullable", KeywordReachWithGroup, []string{"type"}},
		{"3.0.3", "", "exclusiveMaximum", KeywordReachWithGroup, []string{"maximum"}},
		{"3.0.3", "", "exclusiveMinimum", KeywordReachWithGroup, []string{"minimum"}},
		{"3.0.3", "", "additionalProperties", KeywordReachWithGroup, []string{"properties", "patternProperties"}},
		{"3.0.3", "", "type", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "discriminator", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "example", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "xml", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "not", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "$ref", KeywordReachConjunct, nil},
		{"3.0.3", "", "allOf", KeywordReachConjunct, nil},
		{"3.0.3", "", "x-a", KeywordReachAnyConjunct, nil},
		{"3.0.3", "", "unknownKeyword", KeywordReachOwnObject, nil},
		{"3.1.0", "", "unknownKeyword", KeywordReachOwnObject, nil},
		{"3.1.0", "", "items", KeywordReachWithGroup, []string{"prefixItems"}},
		{"3.1.0", "", "prefixItems", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "exclusiveMaximum", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "additionalProperties", KeywordReachWithGroup, []string{"properties", "patternProperties"}},
		{"3.1.0", "", "minContains", KeywordReachWithGroup, []string{"contains"}},
		{"3.1.0", "", "maxContains", KeywordReachWithGroup, []string{"contains"}},
		{"3.1.0", "", "then", KeywordReachWithGroup, []string{"if"}},
		{"3.1.0", "", "else", KeywordReachWithGroup, []string{"if"}},
		{"3.1.0", "", "contentSchema", KeywordReachWithGroup, []string{"contentMediaType"}},
		{"3.1.0", "", "contentEncoding", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "format", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "dependentSchemas", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "propertyNames", KeywordReachAnyConjunct, nil},
		{"3.1.0", "", "$comment", KeywordReachOwnObject, nil},
		{"3.1.0", "", "$defs", KeywordReachOwnObject, nil},
		{"3.1.0", "", "$id", KeywordReachOwnObject, nil},
		{"3.1.0", "", "$dynamicAnchor", KeywordReachOwnObject, nil},
		{"3.1.0", "", "unevaluatedProperties", KeywordReachOwnObject, nil},
		{"3.1.0", "", "unevaluatedItems", KeywordReachOwnObject, nil},
		{"3.1.0", "", "$dynamicRef", KeywordReachConjunct, nil},
		{"3.1.0", "", "oneOf", KeywordReachConjunct, nil},
		{"3.1.0", "", "anyOf", KeywordReachConjunct, nil},
		{"3.1.0", draft04, "exclusiveMaximum", KeywordReachWithGroup, []string{"maximum"}},
		{"3.1.0", draft04, "additionalItems", KeywordReachWithGroup, []string{"items"}},
		{"3.1.0", draft04, "items", KeywordReachAnyConjunct, nil},
		{"3.1.0", draft04, "id", KeywordReachOwnObject, nil},
		{"3.1.0", draft04, "definitions", KeywordReachOwnObject, nil},
		{"3.1.0", draft04, "dependencies", KeywordReachAnyConjunct, nil},
		{"3.1.0", draft07, "exclusiveMaximum", KeywordReachAnyConjunct, nil},
		{"3.1.0", draft07, "additionalItems", KeywordReachWithGroup, []string{"items"}},
		{"3.1.0", draft2019, "items", KeywordReachAnyConjunct, nil},
		{"3.1.0", draft2019, "$recursiveRef", KeywordReachConjunct, nil},
		{"3.1.0", draft2019, "$recursiveAnchor", KeywordReachOwnObject, nil},
	} {
		schemaRules, unread := Table().SchemaRules(tc.version, tc.dialect)
		require.False(t, unread, "%s %s", tc.version, tc.dialect)
		assert.Equal(t, tc.reach, schemaRules.KeywordReachOf(tc.keyword), "%s %s: %s", tc.version, tc.dialect, tc.keyword)
		assert.ElementsMatch(t, tc.anchors, schemaRules.GroupAnchorKeywords(tc.keyword), "%s %s: %s", tc.version, tc.dialect, tc.keyword)
	}
}
