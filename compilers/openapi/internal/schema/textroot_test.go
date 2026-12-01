// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestTextRoot_ANumericBoundBesideANumberAsTextIsKeptWhereNoNumberTakesIt pins
// a numeric bound beside a reference to a number carried as text: the alias
// keeps it verbatim with the length beside it, as the referent written flat
// does, while a union holding a number carried as a JSON number beside such
// a branch holds it, that number taking it, and keeps only the length.
func TestTextRoot_ANumericBoundBesideANumberAsTextIsKeptWhereNoNumberTakesIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    N: {type: string, format: int64}\n"+
		"    ByRef: {$ref: '#/components/schemas/N', minimum: 5, maxLength: 9}\n"+
		"    Either: {anyOf: [{$ref: '#/components/schemas/N'}, {type: integer}], minimum: 5, maxLength: 9}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	byRef, ok := typeByName(doc, "ByRef").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, byRef.Constraints)
	for _, key := range []string{"openapi:minimum", "openapi:maxLength"} {
		assert.Equal(t, ir.ReasonNoIRHome, byRef.Unmodeled[key].Reason, key)
	}
	either, ok := typeByName(doc, "Either").(*ir.Union)
	require.True(t, ok)
	require.NotNil(t, either.Constraints)
	assert.Equal(t, new(ir.BigVal("5")), either.Constraints.Min, "the integer takes the minimum")
	assert.Nil(t, either.Constraints.MaxLength)
	assert.Equal(t, ir.ReasonNoIRHome, either.Unmodeled["openapi:maxLength"].Reason, "no branch's text is a string's")
	assert.NotContains(t, either.Unmodeled, "openapi:minimum")
}

// TestTextRoot_APrincipalWritingABoundOtherwiseKeepsItUnderItsEntry pins an
// enum or a union principal whose members are text of another kind writing a
// length the position beside its allOf writes too: the position's takes the
// plain key, the principal's, written otherwise, its entry key, and written
// alike the two are one writing, kept once.
func TestTextRoot_APrincipalWritingABoundOtherwiseKeepsItUnderItsEntry(t *testing.T) {
	t.Parallel()
	const uuid = "['123e4567-e89b-12d3-a456-426614174000']"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Apart: {allOf: [{type: string, format: uuid, enum: "+uuid+", maxLength: 36}], maxLength: 40}\n"+
		"    Alike: {allOf: [{type: string, format: uuid, enum: "+uuid+", maxLength: 36}], maxLength: 36}\n"+
		"    Union: {allOf: [{anyOf: [{type: string, format: date-time}, {type: integer}], maxLength: 5}], maxLength: 9}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	kept := func(name string) map[string]string {
		out := map[string]string{}
		for key, entry := range typeByName(doc, name).Common().Unmodeled {
			out[key] = string(entry.Value) + " " + string(entry.Reason)
		}
		return out
	}
	assert.Equal(t, map[string]string{"openapi:maxLength": "40 no_ir_home", "openapi:allOf/0/maxLength": "36 no_ir_home"}, kept("Apart"))
	assert.Equal(t, map[string]string{"openapi:maxLength": "36 no_ir_home"}, kept("Alike"))
	assert.Equal(t, map[string]string{"openapi:maxLength": "9 no_ir_home", "openapi:allOf/0/maxLength": "5 no_ir_home"}, kept("Union"))
}
