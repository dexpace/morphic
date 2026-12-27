// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// TestOneOf_ADeadBranchIsKeptWithoutAnExtensionNoJSONHolds pins a branch no
// instance of the body satisfies, writing an extension whose value converts to
// no JSON: the extension alone is dropped, with its own warning at the branch,
// the union keeps and reports the branch as without it, and a valid document
// draws no error.
func TestOneOf_ADeadBranchIsKeptWithoutAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpec(`    A: {type: object, properties: {a: {type: string}}}
    Combo:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: '#/components/schemas/A'}, {type: string`+unconvertibleExtension+`}]
`), unconvertibleExtension, "/components/schemas/Combo/oneOf/1")

	union, ok := typeByName(doc, "Combo").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 1)
	require.Contains(t, union.Unmodeled, "openapi:oneOf/1", "the dead branch is kept")
	assert.JSONEq(t, `{"type":"string"}`, string(union.Unmodeled["openapi:oneOf/1"].Value))
}

// TestOneOf_ADeadBranchIsReadAgainstItsEntrysOwnType pins the rest a branch of
// a union written on an allOf entry is read against: the entry's own type stays
// in it, its union left out (restOfConjunction), so beside `type: object` on
// that entry a branch admitting no object is dead, and the warning says so.
func TestOneOf_ADeadBranchIsReadAgainstItsEntrysOwnType(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    S: {allOf: [{type: object, oneOf: [{type: string}, {$ref: '#/components/schemas/A'}]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "S").(*ir.Union)
	require.True(t, ok, "%T", typeByName(doc, "S"))
	assert.Len(t, union.Variants, 1, "the string branch is no variant")
	reports := diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/S")
	require.Len(t, reports, 1, "%+v", diags)
	assert.Contains(t, reports[0].Message, "(allOf/0/oneOf/0: string)")
}

// TestOneOf_ADeadBranchIsReadForTheNullTheBodyAdmits pins a branch admitting
// no object beside a body that may admit null: it lives where it admits null
// too, and is dead where it does not. Beside a body writing `nullable: true`
// where its dialect defines no such keyword, the nullable-inference policy
// reads the body as one that may admit null, so the branch admitting null
// lives, and with the policy off the body excludes null, so it is dead.
func TestOneOf_ADeadBranchIsReadForTheNullTheBodyAdmits(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    Typed:
      type: [object, 'null']
      oneOf: [{$ref: '#/components/schemas/A'}, {type: string}, {type: [string, 'null']}]
    Flagged:
      type: object
      nullable: true
      oneOf: [{$ref: '#/components/schemas/A'}, {type: [string, 'null']}]
`)
	for _, off := range []bool{false, true} {
		doc, diags := schema.LowerSpecWith(t, spec, schemactx.Policy{NullableInference: schemactx.NullableInference{Disabled: off}})
		openapitest.RequireNoErrorDiags(t, diags)

		typed, ok := typeByName(doc, "Typed").(*ir.Union)
		require.True(t, ok)
		assert.Len(t, typed.Variants, 2, "the string or null lives beside a body admitting null, policy off %t", off)
		assert.Equal(t, []string{"openapi:oneOf/1"}, slices.Sorted(maps.Keys(typed.Unmodeled)), "the string alone is dead, policy off %t", off)

		flagged, ok := typeByName(doc, "Flagged").(*ir.Union)
		require.True(t, ok)
		want := map[bool]int{false: 2, true: 1}[off]
		assert.Len(t, flagged.Variants, want, "policy off %t", off)
		assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/Flagged"), 2-want,
			"a warning where the branch is dead, policy off %t", off)
	}
}
