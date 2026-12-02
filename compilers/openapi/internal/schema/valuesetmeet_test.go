// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"strings"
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
// those one branch alone holds, 2 and 2.0 one; a member a bound or a pattern
// refuses left out and reported, one only an unread pattern bounds kept; an
// entry's bounds held too. Two kinds make the Union of
// literals, minted apart from their branches, and null is the reference's. A
// member converting to no value leaves the union; a body refusing every member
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
    PatternUnread: {type: string, pattern: '^(?=a)', anyOf: [{enum: [ab]}, {enum: [b]}]}
    Mixed: {maxLength: 3, anyOf: [{enum: [a]}, {enum: [1]}]}
    Null: {type: [string, 'null'], anyOf: [{enum: [a]}, {enum: [null]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string][]string{
		"Any": {"a", "b", "c", "d", "e"}, "One": {"1", "3"}, "Refused": {"a"}, "Entry": {"1", "2"}, "Pattern": {"ab"}, "PatternUnread": {"ab", "b"},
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
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Pattern/anyOf/1/enum/0"))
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

// TestValueSetUnion_AnIdentifierOnABranchSaysNothing holds a union of value
// sets, beside an enum or beside a body stating none, under a oneOf and an
// anyOf, to lowering alike whether or not a branch writes an anchor, an
// identifier or a comment beside its value set: none of them says anything
// of a value, so the branch is a value set still.
func TestValueSetUnion_AnIdentifierOnABranchSaysNothing(t *testing.T) {
	t.Parallel()
	for _, keyword := range []string{"oneOf", "anyOf"} {
		for _, body := range []string{"type: string, enum: [a, b, c]", "type: string, maxLength: 1"} {
			for _, beside := range []string{"$anchor: first", "$id: 'https://example.com/first'", "$comment: first"} {
				src := "    Plain: {" + body + ", " + keyword + ": [{const: a}, {enum: [b, cc]}]}\n" +
					"    Marked: {" + body + ", " + keyword + ": [{const: a, " + beside + "}, {enum: [b, cc]}]}\n"
				doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", src))
				label := keyword + " beside " + body + " with " + beside
				assert.Equal(t, valueSetView(typeByName(doc, "Plain")), valueSetView(typeByName(doc, "Marked")), label)
				assert.Equal(t, findingsBeneath(diags, "/components/schemas/Plain"), findingsBeneath(diags, "/components/schemas/Marked"), label)
			}
		}
	}
}

// valueSetView is what a reader of node, a value set's, is given: its kind,
// its members' values, its bounds and the reason of each key it keeps.
func valueSetView(node ir.TypeDef) map[string]any {
	view := map[string]any{"kind": node.Kind()}
	kept := map[string]ir.UnmodeledReason{}
	for key, entry := range node.Common().Unmodeled {
		kept[key] = entry.Reason
	}
	view["kept"] = kept
	if enum, isEnum := node.(*ir.Enum); isEnum {
		members := make([]ir.Value, 0, len(enum.Members))
		for _, member := range enum.Members {
			members = append(members, member.Value)
		}
		view["members"], view["bounds"] = members, enum.Constraints
	}
	return view
}

// findingsBeneath lists the severity and code of each of diags at pointer or beneath
// it, beneath it written relative to pointer, in order.
func findingsBeneath(diags []ir.Diagnostic, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if rest, beneath := strings.CutPrefix(at, pointer); beneath && (rest == "" || strings.HasPrefix(rest, "/")) {
			out = append(out, string(diagnostic.Severity)+" "+diagnostic.Code+" "+rest)
		}
	}
	slices.Sort(out)
	return out
}
