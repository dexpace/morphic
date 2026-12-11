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

// TestKeywordScope_EveryKeywordOfEveryDialectHasOne pins that the scope table
// classes every keyword a row defines, or defines later, so no keyword of any
// dialect takes a scope by being missed; that each keyword moving with a group
// names its anchors, each a keyword of the same row scoped to any conjunct
// where no dependent is written beside it; and that a keyword of any other
// scope names none.
func TestKeywordScope_EveryKeywordOfEveryDialectHasOne(t *testing.T) {
	t.Parallel()
	classes := []KeywordScope{KeywordScopeAnyConjunct, KeywordScopeWithGroup, KeywordScopeOwnObject, KeywordScopeConjunct}
	rows := everySchemaRow(t)
	read := 0
	for row, schemaRules := range rows {
		inRow := map[string]bool{}
		for _, name := range rowKeywords(schemaRules) {
			inRow[name] = true
		}
		for name := range inRow {
			read++
			scope := schemaRules.KeywordScopeOf(name)
			assert.Contains(t, classes, scope, "%s classes %s", row, name)
			anchors := schemaRules.GroupAnchorKeywords(name)
			if scope != KeywordScopeWithGroup {
				assert.Empty(t, anchors, "%s: %s moves with no group", row, name)
				continue
			}
			assert.NotEmpty(t, anchors, "%s: %s names the anchors it moves with", row, name)
			for _, anchor := range anchors {
				assert.True(t, inRow[anchor], "%s: %s's anchor %s is a keyword of the same row", row, name, anchor)
				assert.Equal(t, KeywordScopeAnyConjunct, schemaRules.KeywordScopeOf(anchor), "%s: %s anchors a group", row, anchor)
			}
		}
	}
	require.NotEmpty(t, rows, "read no row")
	require.NotZero(t, read, "read no keyword")
}

// TestKeywordScope_EveryScopeHoldsAKeyword pins the other direction: each
// scope the package declares, read off its constants rather than a list here,
// is the scope of a keyword some row defines, so no class is one no keyword
// lands in.
func TestKeywordScope_EveryScopeHoldsAKeyword(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/specrules")
	require.NoError(t, err)
	named, err := pkg.Named("KeywordScope")
	require.NoError(t, err)

	held := map[KeywordScope]bool{}
	for _, schemaRules := range everySchemaRow(t) {
		for _, name := range rowKeywords(schemaRules) {
			held[schemaRules.KeywordScopeOf(name)] = true
		}
	}
	declared := 0
	for declaredConst := range pkg.Objects[*types.Const]() {
		if !types.Identical(declaredConst.Type(), named) {
			continue
		}
		declared++
		rawValue, exact := constant.Uint64Val(declaredConst.Val())
		require.True(t, exact, declaredConst.Name())
		assert.True(t, held[KeywordScope(rawValue)], "no keyword of any row is scoped as %s", declaredConst.Name())
	}
	require.Greater(t, declared, 1, "read no scope")
}

// TestKeywordScope_ClassesEachKeywordAsItsDialectReadsIt pins the classes a
// keyword takes by the dialect reading it: 3.0's items, a draft's items and a
// numeric exclusive bound are scoped to any conjunct, while 2020-12's items, a draft's
// additionalItems, a boolean exclusive bound and 3.0's nullable move with
// their anchors; the identifiers, the unevaluated keywords and a key no
// dialect defines are their object's own; the references and the applicators
// are conjuncts; and an extension is scoped to any conjunct.
func TestKeywordScope_ClassesEachKeywordAsItsDialectReadsIt(t *testing.T) {
	t.Parallel()
	const (
		draft04   = "http://json-schema.org/draft-04/schema#"
		draft07   = "http://json-schema.org/draft-07/schema#"
		draft2019 = "https://json-schema.org/draft/2019-09/schema"
	)
	for _, tc := range []struct {
		version, dialect, keyword string
		scope                     KeywordScope
		anchors                   []string
	}{
		{"3.0.3", "", "items", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "nullable", KeywordScopeWithGroup, []string{"type"}},
		{"3.0.3", "", "exclusiveMaximum", KeywordScopeWithGroup, []string{"maximum"}},
		{"3.0.3", "", "exclusiveMinimum", KeywordScopeWithGroup, []string{"minimum"}},
		{"3.0.3", "", "additionalProperties", KeywordScopeWithGroup, []string{"properties", "patternProperties"}},
		{"3.0.3", "", "type", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "discriminator", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "example", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "xml", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "not", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "$ref", KeywordScopeConjunct, nil},
		{"3.0.3", "", "allOf", KeywordScopeConjunct, nil},
		{"3.0.3", "", "x-a", KeywordScopeAnyConjunct, nil},
		{"3.0.3", "", "unknownKeyword", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "unknownKeyword", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "items", KeywordScopeWithGroup, []string{"prefixItems"}},
		{"3.1.0", "", "prefixItems", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "exclusiveMaximum", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "additionalProperties", KeywordScopeWithGroup, []string{"properties", "patternProperties"}},
		{"3.1.0", "", "minContains", KeywordScopeWithGroup, []string{"contains"}},
		{"3.1.0", "", "maxContains", KeywordScopeWithGroup, []string{"contains"}},
		{"3.1.0", "", "then", KeywordScopeWithGroup, []string{"if"}},
		{"3.1.0", "", "else", KeywordScopeWithGroup, []string{"if"}},
		{"3.1.0", "", "contentSchema", KeywordScopeWithGroup, []string{"contentMediaType"}},
		{"3.1.0", "", "contentEncoding", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "format", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "dependentSchemas", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "propertyNames", KeywordScopeAnyConjunct, nil},
		{"3.1.0", "", "$comment", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "$defs", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "$id", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "$dynamicAnchor", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "unevaluatedProperties", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "unevaluatedItems", KeywordScopeOwnObject, nil},
		{"3.1.0", "", "$dynamicRef", KeywordScopeConjunct, nil},
		{"3.1.0", "", "oneOf", KeywordScopeConjunct, nil},
		{"3.1.0", "", "anyOf", KeywordScopeConjunct, nil},
		{"3.1.0", draft04, "exclusiveMaximum", KeywordScopeWithGroup, []string{"maximum"}},
		{"3.1.0", draft04, "additionalItems", KeywordScopeWithGroup, []string{"items"}},
		{"3.1.0", draft04, "items", KeywordScopeAnyConjunct, nil},
		{"3.1.0", draft04, "id", KeywordScopeOwnObject, nil},
		{"3.1.0", draft04, "definitions", KeywordScopeOwnObject, nil},
		{"3.1.0", draft04, "dependencies", KeywordScopeAnyConjunct, nil},
		{"3.1.0", draft07, "exclusiveMaximum", KeywordScopeAnyConjunct, nil},
		{"3.1.0", draft07, "additionalItems", KeywordScopeWithGroup, []string{"items"}},
		{"3.1.0", draft2019, "items", KeywordScopeAnyConjunct, nil},
		{"3.1.0", draft2019, "$recursiveRef", KeywordScopeConjunct, nil},
		{"3.1.0", draft2019, "$recursiveAnchor", KeywordScopeOwnObject, nil},
	} {
		schemaRules, unread := Table().SchemaRules(tc.version, tc.dialect)
		require.False(t, unread, "%s %s", tc.version, tc.dialect)
		assert.Equal(t, tc.scope, schemaRules.KeywordScopeOf(tc.keyword), "%s %s: %s", tc.version, tc.dialect, tc.keyword)
		assert.ElementsMatch(t, tc.anchors, schemaRules.GroupAnchorKeywords(tc.keyword), "%s %s: %s", tc.version, tc.dialect, tc.keyword)
	}
}
