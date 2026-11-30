// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestUnion_APassedOverUnionSharingNoKindWithTheBodyKeepsBoth holds a oneOf
// and an anyOf whose union passed over shares no kind with the body to the
// Model the body gives, keeping both, and one warning that its conjuncts share
// no value: beside a body writing no allOf, which names its own type and both
// unions, every branch of the elected one being dead, beside an allOf, which
// the composition's report names, and on two of its entries. A oneOf of null
// alone, whose null the passed-over union keeps out, is dead too, kept and
// named as admitting null.
func TestUnion_APassedOverUnionSharingNoKindWithTheBodyKeepsBoth(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    T: {type: object, properties: {a: {type: string}}}
    Flat:
      type: object
      properties: {a: {type: string}}
      oneOf: [{type: string}, {type: integer}]
      anyOf: [{type: string}, {type: integer}]
    Beside:
      allOf: [{$ref: '#/components/schemas/T'}]
      oneOf: [{type: object, properties: {b: {type: string}}}]
      anyOf: [{type: string}, {type: integer}]
    NulBeside:
      allOf: [{$ref: '#/components/schemas/T'}]
      oneOf: [{type: 'null'}]
      anyOf: [{type: object}]
    TwoEntries:
      allOf:
        - {$ref: '#/components/schemas/T'}
        - {oneOf: [{type: object, properties: {b: {type: string}}}, {type: string}]}
        - {anyOf: [{type: string}, {type: integer}], allOf: [{required: [a]}]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	require.NotNil(t, doc)
	for name, want := range map[string]struct {
		words  string
		reason ir.UnmodeledReason
	}{
		"Flat": {"share no value (type: object, oneOf: string or integer, anyOf: string or integer), so no instance " +
			"satisfies this schema, which its body alone", ir.ReasonDegradedLowering},
		"Beside":    {"share no value (oneOf: object, anyOf: string or integer, allOf/0: object)", ir.ReasonDegradedLowering},
		"NulBeside": {"share no value (oneOf: null, anyOf: object, allOf/0: object)", ir.ReasonDegradedLowering},
		"TwoEntries": {"none of the 2 branches of the oneOf on allOf/1 admits a value the rest of the allOf admits " +
			"(allOf/1/oneOf/0: object, allOf/1/oneOf/1: string)", ir.ReasonDegradedLowering},
	} {
		var warned []string
		for _, diagnostic := range diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name) {
			if diagnostic.Severity == ir.SeverityWarning {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], want.words, name)
		model, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)].(*ir.Model)
		require.True(t, ok, "%s is the Model its body gives", name)
		for _, key := range []string{"openapi:oneOf", "openapi:anyOf"} {
			assert.Equal(t, want.reason, model.Unmodeled[key].Reason, "%s keeps %s", name, key)
		}
	}
}

// TestAllOf_ANullReadPastItsBudgetIsDecidedByEachConjunct holds the report of
// conjuncts sharing no value, where the read of null passes the walk's budget,
// to each conjunct read on its own: the keywords beside the allOf keep null
// out by their own `type`, whatever the union of more strings than the walk
// reads admits, so the schema is reported.
func TestAllOf_ANullReadPastItsBudgetIsDecidedByEachConjunct(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("    S: {type: string}\n    T:\n      anyOf:\n")
	for range 300 {
		b.WriteString("        - {$ref: '#/components/schemas/S'}\n")
	}
	b.WriteString("    P: {type: object, properties: {u: {type: string}}, allOf: [{$ref: '#/components/schemas/T'}]}\n")
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", b.String()))
	var warned []string
	for _, diagnostic := range diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/P") {
		if diagnostic.Severity == ir.SeverityWarning {
			warned = append(warned, diagnostic.Message)
		}
	}
	require.Len(t, warned, 1)
	assert.Contains(t, warned[0], "share no value (type: object, allOf/0: string)")
}
