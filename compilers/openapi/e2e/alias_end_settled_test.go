// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestAliasBaseRewritten_AModelAnAliasNamesSettlesItsMembersUnreported holds
// the alias a lone allOf of a model admitting null lowers to, composed beside
// a schema redeclaring that model's member: the member settles, which no
// reading of the alias's chain takes, so no alias is reported rewritten,
// whatever the composer is named, and the redeclaration is reported once,
// naming the type the member settled to, minted at the fold's key, whose
// source no read places, so nothing shows it shares a string or none.
func TestAliasBaseRewritten_AModelAnAliasNamesSettlesItsMembersUnreported(t *testing.T) {
	t.Parallel()
	for _, composer := range []string{"Alpha", "Zulu"} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Root:
      type: [object, "null"]
      properties: {children: {type: array, items: {type: string}}}
    Zed:
      type: [object, "null"]
      allOf: [{$ref: '#/components/schemas/Root'}]
      properties: {children: {type: array, maxItems: 3}}
    Wrap: {allOf: [{$ref: '#/components/schemas/Zed'}]}
    `+composer+`:
      allOf:
        - $ref: '#/components/schemas/Wrap'
        - {type: object, properties: {children: {type: string}}}
`))

		assert.NotContains(t, codesOf(diags), compile.AliasBaseRewritten, composer)
		openapitest.RequireNoErrorDiags(t, diags)
		alias, isAlias := typeByName(doc, "Wrap").(*ir.Scalar)
		require.True(t, isAlias, "%s: the lone allOf lowers to an alias: %T", composer, typeByName(doc, "Wrap"))
		require.NotNil(t, alias.Base, composer)
		assert.Equal(t, componentID("Zed"), alias.Base.Target, composer)
		var redeclared []string
		for _, diagnostic := range diags {
			if strings.Contains(diagnostic.Message, "declarations of field") {
				redeclared = append(redeclared, diagnostic.Code+": "+diagnostic.Message)
			}
		}
		require.Len(t, redeclared, 1, "%s: %+v", composer, diags)
		assert.Contains(t, redeclared[0], diag.DegradedConstruct+": declarations of field \"children\" give types type/primitive/string and "+
			"type/composed/components/schemas/Zed/allOf/properties/children that the merge cannot show to share a value or to share none", composer)
	}
}
