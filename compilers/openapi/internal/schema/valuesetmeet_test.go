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

// TestValueSetUnion_BesideABodyIsTheEnumTheBodyAdmits holds a union of value
// sets beside a body stating none to the Enum of its members the body admits:
// an anyOf's every branch's, consts and nested unions among them, a oneOf's
// those one branch alone holds, 2 and 2.0 one; the value reader refusing a
// member a bound excludes, reported where written, and leaving one a pattern
// bounds; an entry's bounds held too. Two kinds make the Union of literals,
// minted apart from their branches, and null is the reference's. A member
// converting to no value leaves the union; a body refusing every member
// leaves the empty Enum.
func TestValueSetUnion_BesideABodyIsTheEnumTheBodyAdmits(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Any: {type: string, anyOf: [{enum: [a, b]}, {const: c}, {oneOf: [{const: d}], anyOf: [{const: e}]}]}
    EntryBound: {allOf: [{maxLength: 1}], anyOf: [{enum: [a]}, {enum: [bb]}]}
    None: {type: string, maxLength: 0, anyOf: [{enum: [a]}]}
    Tagged: {type: string, anyOf: [{enum: [a, !acme x]}, {enum: [b]}]}
    One: {type: number, oneOf: [{enum: [1, 2]}, {enum: [2.0, 3]}]}
    Refused: {type: string, maxLength: 1, oneOf: [{enum: [a]}, {enum: [bb]}]}
    Entry: {allOf: [{type: integer, maximum: 2}], anyOf: [{enum: [1, 3]}, {enum: [2]}]}
    Pattern: {type: string, pattern: '^a', anyOf: [{enum: [ab]}, {enum: [b]}]}
    Mixed: {maxLength: 3, anyOf: [{enum: [a]}, {enum: [1]}]}
    Null: {type: [string, 'null'], anyOf: [{enum: [a]}, {enum: [null]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string][]string{
		"Any": {"a", "b", "c", "d", "e"}, "One": {"1", "3"}, "Refused": {"a"}, "Entry": {"1", "2"}, "Pattern": {"ab", "b"},
		"EntryBound": {"a"}, "None": nil, "Null": {"a"},
	} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s is the Enum of its members; got %T", name, typeByName(doc, name))
		var got []string
		for _, member := range enum.Members {
			got = append(got, member.Value.String+string(member.Value.Number))
		}
		assert.Equal(t, want, got, name)
		assert.Len(t, enum.Unmodeled, 1, "%s keeps the union once", name)
	}
	entry := typeByName(doc, "Entry").(*ir.Enum)
	require.NotNil(t, entry.Constraints)
	assert.Equal(t, ir.BigVal("2"), *entry.Constraints.Max, "the entry's bound is the Enum's")
	assert.Equal(t, ir.ReasonDegradedLowering, typeByName(doc, "Refused").Common().Unmodeled["openapi:oneOf"].Reason)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Refused/oneOf/1/enum/0"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Entry/anyOf/0/enum/1"))
	mixed, ok := typeByName(doc, "Mixed").(*ir.Union)
	require.True(t, ok, "members of two kinds are a Union of literals; got %T", typeByName(doc, "Mixed"))
	require.Len(t, mixed.Variants, 2)
	for i, at := range []string{"/components/schemas/Mixed/anyOf/0/enum/0", "/components/schemas/Mixed/anyOf/1/enum/0"} {
		assert.Equal(t, ir.TypeID("type/composed"+at), mixed.Variants[i].Type.Target, "the Literal is minted apart from its branch")
	}
	assert.Equal(t, ir.ReasonValidationOnly, mixed.Unmodeled["openapi:anyOf"].Reason)
	_, isEnum := typeByName(doc, "Tagged").(*ir.Enum)
	assert.False(t, isEnum, "a member converting to no value leaves the union as it was")
}

// TestValueSetUnion_ANullMemberIsTheFlatEnumsNull holds a null member of a
// union of value sets beside a body to the null a flat enum listing it gives:
// the reference admits it, the policy lifting no branch for it, so no
// inferred-nullable finding is drawn. Members left null alone admit null
// alone, as a union of null branches does.
func TestValueSetUnion_ANullMemberIsTheFlatEnumsNull(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Listed: {maxLength: 3, anyOf: [{enum: [a]}, {enum: [1, null]}]}
    Alone: {type: ['null'], oneOf: [{enum: [null]}]}
    Holder: {type: object, properties: {listed: {$ref: '#/components/schemas/Listed'}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, 1)
	assert.True(t, holder.Properties[0].Type.Nullable, "the null member is the reference's")
	assert.False(t, openapitest.HasDiag(diags, diag.InferredNullable), "no branch is lifted for the null")
	alone, ok := typeByName(doc, "Alone").(*ir.Enum)
	require.True(t, ok, "null alone is the closed empty Enum; got %T", typeByName(doc, "Alone"))
	assert.Empty(t, alone.Members)
	assert.Equal(t, ir.ReasonDegradedLowering, alone.Unmodeled["openapi:oneOf"].Reason, "kept as a union of null branches keeps it")
}
