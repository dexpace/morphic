// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// referenceTextSchemas write a length, a pattern or a numeric bound beside a
// reference to a number carried as text and to an instant: beside the $ref,
// beside an allOf over it, on an inline entry of one, and at a property, where
// also beside an inline uuid on another entry, the type on one entry and the
// format on another.
var referenceTextSchemas = []string{
	"N: {type: string, format: int64}",
	"I: {type: string, format: date-time}",
	"Beside: {allOf: [{$ref: '#/components/schemas/N'}], minLength: 2}",
	"Ref: {$ref: '#/components/schemas/N', minimum: 5, maxLength: 9}",
	"Entry: {allOf: [{$ref: '#/components/schemas/N'}, {minLength: 2}]}",
	"EntryMin: {allOf: [{$ref: '#/components/schemas/N'}, {minimum: 5}]}",
	"RefI: {$ref: '#/components/schemas/I', maxLength: 9, minimum: 1}",
	"EntryI: {allOf: [{$ref: '#/components/schemas/I'}, {maxLength: 9}]}",
	"Loose: {format: date-time}",
	"ByLoose: {$ref: '#/components/schemas/Loose', maxLength: 9}",
	"Holder: {type: object, properties: {viaEntry: {allOf: [{$ref: '#/components/schemas/N'}, {minLength: 2}]}, " +
		"viaRef: {$ref: '#/components/schemas/I', maxLength: 9}, " +
		"viaPrincipal: {allOf: [{type: string, format: uuid}, {maxLength: 9}]}, " +
		"viaKind: {allOf: [{type: string}, {format: uuid, maxLength: 9}]}}}",
}

// TestTextBounds_AReferenceToTextOfAnotherKindKeepsItsBounds holds a bound
// written beside a reference whose referent's value is text of another kind
// to what the referent keeps flat, and one beside a format no type selects
// to the top type's Constraints: the alias or the carrier keeps a length,
// a pattern and, beside a number carried as text, a numeric bound verbatim
// with no IR home and one info at it, holds none, and a numeric bound beside
// an instant applies to none of its kinds, degraded as at the base. It holds
// in both declaration orders, the referent built before its use or after.
func TestTextBounds_AReferenceToTextOfAnotherKindKeepsItsBounds(t *testing.T) {
	t.Parallel()
	inBothOrders(t, referenceTextSchemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		for name, kept := range map[string][]string{
			"Beside": {"openapi:minLength"}, "Ref": {"openapi:maxLength", "openapi:minimum"},
			"Entry": {"openapi:minLength"}, "EntryMin": {"openapi:minimum"},
			"RefI": {"openapi:maxLength"}, "EntryI": {"openapi:maxLength"},
		} {
			node := doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)]
			require.NotNil(t, node, name)
			assert.Nil(t, heldConstraints(node), "%s holds no bound of the text", name)
			assert.Equal(t, kept, keptNoHome(node.Common().Unmodeled), "%s keeps", name)
			assert.Equal(t, len(kept), infosAt(diags, diag.UnmodeledConstruct, "/components/schemas/"+name, ""), "%s reports each once", name)
		}
		byLoose := openapitest.RequireKind[*ir.Scalar](t, doc.Types["type/openapi/components/schemas/ByLoose"])
		assert.Equal(t, []string{"maxLength"}, heldMembers(t, byLoose.Constraints), "a format beside no type selects nothing: the top type's text")
		refI := openapitest.RequireKind[*ir.Scalar](t, doc.Types["type/openapi/components/schemas/RefI"])
		assert.Equal(t, ir.ReasonDegradedLowering, refI.Unmodeled["openapi:minimum"].Reason, "a bound of no kind an instant takes, as at the base")
		for wire, keyword := range map[string]string{
			"viaEntry": "openapi:minLength", "viaRef": "openapi:maxLength",
			"viaPrincipal": "openapi:maxLength", "viaKind": "openapi:maxLength",
		} {
			property := componentMemberOf(t, doc, "Holder", wire)
			assert.Nil(t, property.Constraints, wire)
			assert.Equal(t, []string{keyword}, keptNoHome(property.Unmodeled), wire)
			requireNoNodeAt(t, doc, "/components/schemas/Holder/properties/"+wire)
		}
	})
}

// TestTextBounds_AnEnumOrATypeListOfAnotherKindsTextKeepsIt holds an Enum
// whose ValueType is a uuid to keeping a length of its members' text verbatim,
// the uuid written flat, on another conjunct or beside an allOf over the enum,
// where an Enum of strings holds it; and a type list's date variant to keeping
// one written beside the list on a Scalar hoisted for it, the Union keeping
// none.
func TestTextBounds_AnEnumOrATypeListOfAnotherKindsTextKeepsIt(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
		"EU: {type: string, format: uuid, enum: ['123e4567-e89b-12d3-a456-426614174000'], maxLength: 36}",
		"EV: {allOf: [{type: string, format: uuid, enum: ['123e4567-e89b-12d3-a456-426614174000']}, {maxLength: 36}]}",
		"EC: {allOf: [{type: string, format: uuid}, {enum: ['123e4567-e89b-12d3-a456-426614174000']}, {maxLength: 36}]}",
		"EB: {allOf: [{type: string, format: uuid, enum: ['123e4567-e89b-12d3-a456-426614174000']}], maxLength: 36}",
		"EP: {allOf: [{type: string, format: uuid, enum: ['123e4567-e89b-12d3-a456-426614174000'], minLength: 1}], maxLength: 36}",
		"ES: {type: string, enum: [a, b], maxLength: 3}",
		"TL: {type: [string, integer], format: date, maxLength: 5}"))
	for name, kept := range map[string]bool{"EU": true, "EV": true, "EC": true, "EB": true, "ES": false} {
		enum := openapitest.RequireKind[*ir.Enum](t, doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)], name)
		if !kept {
			require.NotNil(t, enum.Constraints, name)
			assert.NotNil(t, enum.Constraints.MaxLength, "%s holds the length of its strings", name)
			continue
		}
		assert.Equal(t, ir.PrimitiveUUID, enum.ValueType, name)
		assert.Nil(t, enum.Constraints, name)
		assert.Equal(t, []string{"openapi:maxLength"}, keptNoHome(enum.Unmodeled), name)
		assert.Equal(t, 1, infosAt(diags, diag.UnmodeledConstruct, "/components/schemas/"+name, ""), name)
	}
	both := openapitest.RequireKind[*ir.Enum](t, doc.Types["type/openapi/components/schemas/EP"])
	assert.Equal(t, []string{"openapi:maxLength", "openapi:minLength"}, keptNoHome(both.Unmodeled), "the position's and the principal's")
	assert.Equal(t, 2, infosAt(diags, diag.UnmodeledConstruct, "/components/schemas/EP", ""))
	union := openapitest.RequireKind[*ir.Union](t, doc.Types["type/openapi/components/schemas/TL"])
	assert.Empty(t, union.Unmodeled)
	require.Len(t, union.Variants, 2)
	variant := openapitest.RequireKind[*ir.Scalar](t, doc.Types[union.Variants[0].Type.Target],
		"the date variant is hoisted to keep the length")
	assert.Nil(t, variant.Constraints)
	assert.Equal(t, []string{"openapi:maxLength"}, keptNoHome(variant.Unmodeled))
}
