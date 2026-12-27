// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// TestTwinKeyword_SpellsADraftsKeywordAs2020Does pins CanonicalKeyword: each
// keyword a draft spells otherwise is 2020-12's twin in a schema whose dialect
// defines it, and itself in one that does not, as is every other keyword.
func TestTwinKeyword_SpellsADraftsKeywordAs2020Does(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec(
		"    D4: {$schema: 'http://json-schema.org/draft-04/schema#'}\n"+
			"    D7: {$schema: 'http://json-schema.org/draft-07/schema#'}\n"+
			"    D19: {$schema: 'https://json-schema.org/draft/2019-09/schema'}\n"+
			"    D20: {$schema: 'https://json-schema.org/draft/2020-12/schema'}\n"))
	for _, testCase := range []struct{ schema, key, want string }{
		{"D4", "id", "$id"}, {"D7", "id", "id"}, {"D20", "id", "id"},
		{"D7", "definitions", "$defs"}, {"D19", "definitions", "definitions"},
		{"D4", "dependencies", "dependentSchemas"}, {"D19", "dependencies", "dependencies"},
		{"D19", "$recursiveAnchor", "$dynamicAnchor"}, {"D7", "$recursiveAnchor", "$recursiveAnchor"},
		{"D4", "type", "type"},
	} {
		assert.Equal(t, testCase.want, CanonicalKeyword(lowerer.Ctx, StatedIn(lowerer, componentSchema(t, lowerer, testCase.schema)), testCase.key), "%s in %s", testCase.key, testCase.schema)
	}
}
