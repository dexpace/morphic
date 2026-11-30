// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestOneOf_TheWarningOfADeadBranchSaysWhereTheUnionIs holds the one warning
// a schema with a dead branch draws to what is true of it: null alone
// satisfies a body admitting it beside a union taking it, which warns of
// nothing; a oneOf whose two null branches both take it refuses it; beside a
// body keeping null out, the nullable-inference policy lifts a null branch's
// null, leaving null alone, its dead branches named at the union; a union on
// an allOf entry is judged against the rest of the allOf, and draws this
// warning only where the one of conjuncts sharing no value is silent.
func TestOneOf_TheWarningOfADeadBranchSaysWhereTheUnionIs(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    Null:
      type: [object, 'null']
      oneOf: [{type: 'null'}, {type: integer}]
    Forbids:
      type: object
      properties: {p: {type: string}}
      oneOf: [{type: 'null'}, {type: integer}]
    AnyNulls:
      type: [object, 'null']
      properties: {p: {type: string}}
      anyOf: [{type: 'null'}, {type: integer}, {type: 'null'}]
    OneNulls:
      type: [object, 'null']
      properties: {p: {type: string}}
      oneOf: [{type: 'null'}, {type: integer}, {type: 'null'}]
    Entry:
      allOf: [{type: object}, {oneOf: [{$ref: '#/components/schemas/A'}, {type: boolean}]}]
    ON: {type: [object, 'null'], properties: {a: {type: string}}}
    Str: {type: string}
    EntryNull:
      allOf: [{$ref: '#/components/schemas/ON'}, {anyOf: [{$ref: '#/components/schemas/Str'}, {type: boolean}]}]
    EntryNullBranch:
      allOf: [{$ref: '#/components/schemas/ON'}, {oneOf: [{type: 'null'}, {$ref: '#/components/schemas/Str'}]}]
    EntryNoNull:
      allOf: [{$ref: '#/components/schemas/A'}, {oneOf: [{type: 'null'}, {$ref: '#/components/schemas/Str'}]}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	require.NotNil(t, doc)
	for _, name := range []string{"Null", "AnyNulls", "EntryNullBranch"} {
		// Null alone satisfies the schema: the closed empty Enum behind a
		// nullable reference, which warns of nothing.
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s admits null alone", name)
		assert.Empty(t, enum.Members, name)
		for _, diagnostic := range diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name) {
			assert.NotEqual(t, ir.SeverityWarning, diagnostic.Severity, "%s: %s", name, diagnostic.Message)
		}
	}
	for name, union := range map[string]string{"Forbids": "/oneOf", "EntryNoNull": "/allOf/1/oneOf"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s is null alone; got %T", name, typeByName(doc, name))
		assert.Empty(t, enum.Members, name)
		assert.Empty(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), name)
		warned := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name+union)
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0].Message, "1 of the 2 branches of this oneOf shares no value with the rest of the schema", name)
	}
	for name, want := range map[string]string{
		"OneNulls": "null matches more than one of them, which a oneOf refuses, so no instance satisfies this schema",
		"Entry": "1 of the 2 branches of the oneOf on allOf/1 admits no value the rest of the allOf admits " +
			"(allOf/1/oneOf/1: boolean), so no instance satisfies it",
		"EntryNull": "the conjuncts of this allOf share no value (allOf/0: object, allOf/1: string or boolean)",
	} {
		reports := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name)
		var warned []string
		for _, diagnostic := range reports {
			if diagnostic.Severity == ir.SeverityWarning {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], want, name)
	}
}
