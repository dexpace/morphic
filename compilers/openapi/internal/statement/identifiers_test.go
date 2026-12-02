// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package statement_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSchema_WritesOnlyIdentifierAndMetaKeywords pins the predicate an
// unreported applicator is read by
// (docs/compilers/openapi.md#shape-applicator): a schema writing only
// identifier and meta keywords, in each dialect's spelling of them, or none at
// all, admits every instance and states nothing a kind is inferred from, while
// a note, an extension, an unevaluated keyword or any other keyword beside them
// states something.
func TestSchema_WritesOnlyIdentifierAndMetaKeywords(t *testing.T) {
	t.Parallel()
	const (
		draft04   = "http://json-schema.org/draft-04/schema#"
		draft07   = "http://json-schema.org/draft-07/schema#"
		draft2019 = "https://json-schema.org/draft/2019-09/schema"
	)
	for _, tc := range []struct {
		named, schema string
		only          bool
	}{
		{"", "{}", true},
		{"", "{$comment: c}", true},
		{"", "{$anchor: a, $defs: {D: {type: string}}}", true},
		{"", "{$id: 'https://example.com/a', $schema: 'https://json-schema.org/draft/2020-12/schema'}", true},
		{"", "{$dynamicAnchor: m, $comment: c}", true},
		{draft04, "{id: 'https://example.com/a'}", true},
		{draft07, "{definitions: {D: {type: string}}, $comment: c}", true},
		{draft2019, "{$recursiveAnchor: true}", true},
		{"", "{description: d}", false},
		{"", "{title: t, $comment: c}", false},
		{"", "{x-a: 1}", false},
		{"", "{unevaluatedProperties: false}", false},
		{"", "{unevaluatedItems: false, $comment: c}", false},
		{"", "{type: string, $comment: c}", false},
		{"", "{items: {}, $anchor: a}", false},
	} {
		src := document("3.1.0", "A: "+tc.schema)
		if tc.named != "" {
			src = "jsonSchemaDialect: '" + tc.named + "'\n" + src
		}
		table, loweringContext := tableOver(t, src, rulesAt(t, "3.1.0", tc.named))
		schemaStatement := table.At(component(loweringContext, "A"))
		require.NotNil(t, schemaStatement, tc.schema)
		assert.Equal(t, tc.only, schemaStatement.WritesOnlyIdentifierAndMetaKeywords(), "%s %s", tc.named, tc.schema)
	}
}
