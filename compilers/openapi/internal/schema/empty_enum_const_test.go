// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// emptyBeside is a spelling of `enum: []` beside another value set: where its
// one finding stands below the schema, and the key and value the other set
// is kept under.
type emptyBeside struct{ at, key, kept string }

// TestEmptyEnum_BesideASetIsTheClosedEmptyEnumOfItsValues holds `enum: []`
// beside `const: a` or `enum: [a]`, flat, on two entries, and one beside the
// allOf and the other on its entry, each in both orders: the empty enum lies
// within the other set, so the position is the closed empty Enum its values
// type, the node `{type: string, enum: []}` lowers to, keeping the other set
// verbatim under its writer's key, and the one finding is the empty enum's,
// where it is written (docs/compilers/openapi.md#enum-const).
func TestEmptyEnum_BesideASetIsTheClosedEmptyEnumOfItsValues(t *testing.T) {
	t.Parallel()
	twin, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, enum: []}\n"))
	want, ok := typeByName(twin, "S").(*ir.Enum)
	require.True(t, ok)
	for schema, tc := range map[string]emptyBeside{
		"{enum: [], const: a}":                              {"", "openapi:const", `"a"`},
		"{const: a, enum: []}":                              {"", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {const: a}]}":                 {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{const: a}, {enum: []}]}":                 {"/allOf/1", "openapi:const", `"a"`},
		"{const: a, allOf: [{enum: []}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}], const: a}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{enum: [], allOf: [{const: a}]}":                   {"", "openapi:const", `"a"`},
		"{allOf: [{const: a}], enum: []}":                   {"", "openapi:const", `"a"`},
		"{allOf: [{enum: [], const: a}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{const: a, enum: []}]}":                   {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {const: a}], description: d}": {"/allOf/0", "openapi:const", `"a"`},
		"{allOf: [{enum: []}, {enum: [a]}]}":                {"/allOf/0", "openapi:allOf/1", `{"enum": ["a"]}`},
		"{allOf: [{enum: [a]}, {enum: []}]}":                {"/allOf/1", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{enum: [], allOf: [{enum: [a]}]}":                  {"", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{allOf: [{enum: [a]}], enum: []}":                  {"", "openapi:allOf/0", `{"enum": ["a"]}`},
		"{enum: [a], allOf: [{enum: []}]}":                  {"/allOf/0", "openapi:enum", `["a"]`},
		"{allOf: [{enum: []}], enum: [a]}":                  {"/allOf/0", "openapi:enum", `["a"]`},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		assert.Empty(t, cmp.Diff(want, enum, cmpopts.IgnoreFields(ir.TypeCommon{}, "Docs", "Unmodeled")), schema)
		require.Equal(t, []string{tc.key}, unmodeledKeys(enum.Unmodeled), schema)
		assert.JSONEq(t, tc.kept, string(enum.Unmodeled[tc.key].Value), schema)
		require.Len(t, diags, 1, "%s: %+v", schema, diags)
		assert.Equal(t, diag.EmptyEnum, diags[0].Code, schema)
		assert.Equal(t, "/components/schemas/S"+tc.at, string(diags[0].Provenance.Pointer), schema)
	}
}

// TestEmptyEnum_BesideAConstTypedByNoPrimitiveIsTheTopType holds `enum: []`
// beside a const a primitive types and one none does, flat and beside the
// allOf: the closed empty Enum is typed as a Literal of the value is, the top
// type for a list or an object, and keeps the const as written.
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
		assert.Equal(t, []string{"openapi:const"}, unmodeledKeys(enum.Unmodeled), schema)
		assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.EmptyEnum, ir.SeverityWarning), schema)
		assert.Len(t, diags, 1, "%s: %+v", schema, diags)
	}
}

// TestEmptyEnum_BesideSetsSharingNoneOrATargetsSetStaysApart holds `enum: []`
// beside sets that share no member among themselves, and beside a set a $ref's
// target states: the empty enum is no one fact there, so every set is kept,
// the empty one included, under the warning that the conjuncts share no value.
func TestEmptyEnum_BesideSetsSharingNoneOrATargetsSetStaysApart(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    SE: {type: string, enum: [a, b]}
    Apart: {allOf: [{enum: []}, {enum: [a]}, {enum: [b]}]}
    Target: {allOf: [{enum: []}, {$ref: '#/components/schemas/SE'}]}
`))
	for name, kept := range map[string][]string{
		"Apart":  {"openapi:allOf/0", "openapi:allOf/1", "openapi:allOf/2"},
		"Target": {"openapi:$ref", "openapi:enum"},
	} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Empty(t, enum.Members, name)
		assert.ElementsMatch(t, kept, unmodeledKeys(enum.Unmodeled), name)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, severitiesAt(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), name)
	}
}
