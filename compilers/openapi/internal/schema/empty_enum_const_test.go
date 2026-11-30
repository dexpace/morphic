// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestEmptyEnum_BesideAConstIsTheClosedEmptyEnumOfItsValue holds `enum: []`
// beside `const: a`, flat, on two entries, and one beside the allOf and the
// other on its entry, each in both orders: the empty enum lies within the
// const, so the position is the closed empty Enum the const's value types, the
// IR `{type: string, enum: []}` lowers to, keeping and reporting nothing of the
// const, and the one finding is the empty enum's, where it is written
// (docs/compilers/openapi.md#enum-const).
func TestEmptyEnum_BesideAConstIsTheClosedEmptyEnumOfItsValue(t *testing.T) {
	t.Parallel()
	twin, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, enum: []}\n"))
	for schema, at := range map[string]string{
		"{enum: [], const: a}":                              "",
		"{const: a, enum: []}":                              "",
		"{allOf: [{enum: []}, {const: a}]}":                 "/allOf/0",
		"{allOf: [{const: a}, {enum: []}]}":                 "/allOf/1",
		"{const: a, allOf: [{enum: []}]}":                   "/allOf/0",
		"{allOf: [{enum: []}], const: a}":                   "/allOf/0",
		"{enum: [], allOf: [{const: a}]}":                   "",
		"{allOf: [{const: a}], enum: []}":                   "",
		"{allOf: [{enum: [], const: a}]}":                   "/allOf/0",
		"{allOf: [{const: a, enum: []}]}":                   "/allOf/0",
		"{allOf: [{enum: []}, {const: a}], description: d}": "/allOf/0",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		want, ok := typeByName(twin, "S").(*ir.Enum)
		require.True(t, ok)
		got := *enum
		got.Docs = want.Docs
		assert.Empty(t, cmp.Diff(want, &got), schema)
		require.Len(t, diags, 1, "%s: %+v", schema, diags)
		assert.Equal(t, diag.EmptyEnum, diags[0].Code, schema)
		assert.Equal(t, "/components/schemas/S"+at, string(diags[0].Provenance.Pointer), schema)
	}
}

// TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType holds `enum: []`
// beside a const a primitive types and one none does, flat and beside the
// allOf: the closed empty Enum is typed as a Literal of the value is, the top
// type for a list, and keeps nothing of the const.
func TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType(t *testing.T) {
	t.Parallel()
	for schema, want := range map[string]ir.PrimitiveKind{
		"{enum: [], const: 1}":                   ir.PrimitiveNumber,
		"{allOf: [{enum: []}, {const: 1}]}":      ir.PrimitiveNumber,
		"{enum: [], const: true}":                ir.PrimitiveBool,
		"{enum: [], allOf: [{const: true}]}":     ir.PrimitiveBool,
		"{enum: [], const: [1]}":                 ir.PrimitiveAny,
		"{enum: [], allOf: [{const: [1]}]}":      ir.PrimitiveAny,
		"{const: [1], allOf: [{enum: []}]}":      ir.PrimitiveAny,
		"{allOf: [{const: {a: 1}}, {enum: []}]}": ir.PrimitiveAny,
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		assert.Equal(t, want, enum.ValueType, schema)
		assert.Empty(t, enum.Members, schema)
		assert.Empty(t, enum.Unmodeled, schema)
		assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.EmptyEnum, ir.SeverityWarning), schema)
		assert.Len(t, diags, 1, "%s: %+v", schema, diags)
	}
}
