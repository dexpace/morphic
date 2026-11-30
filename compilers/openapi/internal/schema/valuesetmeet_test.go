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
// those one branch alone holds, JSON equality making 2 and 2.0 one; the
// value reader refusing a member a bound excludes, reported where written,
// and leaving one a pattern bounds; bounds an entry writes held too. A member
// of another kind than the rest, null, or one converting to no value leaves
// the union as it was; a body refusing every member leaves the empty Enum.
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
		"EntryBound": {"a"}, "None": nil,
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
	for _, name := range []string{"Mixed", "Null", "Tagged"} {
		_, isEnum := typeByName(doc, name).(*ir.Enum)
		assert.False(t, isEnum, "%s holds what no one Enum does", name)
	}
}
