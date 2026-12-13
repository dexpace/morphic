// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_AnEntrysUnionIsReportedAsItsBesideSpellingIs holds a union an
// entry keeps to the words the same union written beside the allOf draws: one
// finding naming it with the entry's other keywords the node has no home for,
// whatever the principal, and the co-declared wording only where the entry is
// the value set the position lowers to, as that set and union beside the allOf
// are co-declared. Each union refuses a member of the value set beside it, so
// it says something and is kept.
func TestAllOf_AnEntrysUnionIsReportedAsItsBesideSpellingIs(t *testing.T) {
	t.Parallel()
	const types = `    Arr: {type: array, items: {type: string}}
    Str: {type: string}
`
	for schema, want := range map[string]string{
		"{allOf: [{$ref: '#/components/schemas/Arr'}, {items: {type: integer}, oneOf: [{type: array, maxItems: 5}, {type: boolean}]}]}": "has no home for items, oneOf written on this inline entry",
		"{allOf: [{$ref: '#/components/schemas/Arr'}, {oneOf: [{type: array, maxItems: 5}, {type: boolean}]}]}":                         "has no home for oneOf written on this inline entry",
		"{allOf: [{type: string, enum: [a, bb]}, {oneOf: [{type: string, maxLength: 1}, {type: boolean}]}]}":                            "has no home for oneOf written on this inline entry",
		"{allOf: [{$ref: '#/components/schemas/Str'}, {enum: [a, b], oneOf: [{enum: [a]}, {type: integer}]}]}":                          "oneOf/anyOf co-declared with structural keywords",
	} {
		_, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", types+"    S: "+schema+"\n"))
		var messages []string
		for _, diagnostic := range diags {
			if diagnostic.Code == diag.DegradedConstruct && diagnostic.Severity == ir.SeverityInfo && diagnostic.Provenance.Pointer == "/components/schemas/S/allOf/1" {
				messages = append(messages, diagnostic.Message)
			}
		}
		if assert.Len(t, messages, 1, "%s: the entry draws one finding: %v", schema, messages) {
			assert.Contains(t, messages[0], want, schema)
		}
	}
}
