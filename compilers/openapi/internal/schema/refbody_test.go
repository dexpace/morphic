// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestUnionBeside_ARefBodyConjoinsEachBranchAsItsAllOf holds each variant of a
// union beside a body that is one $ref to a string to what the allOf of that
// $ref and its branch lowers to: a format electing a narrower primitive is
// that primitive keeping the $ref, an unrecognized format restricts the target
// carrying its Encoding, a bound alone restricts it, and of a $ref branch and
// the body's, the one the election keeps is the base and the other is kept;
// a branch writing beside its $ref is its own node. Beside a type or a bound
// the body is no one $ref.
func TestUnionBeside_ARefBodyConjoinsEachBranchAsItsAllOf(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {type: string, maxLength: 40}
    U: {type: string, format: uuid}
    C: {type: string, pattern: '^c'}
    P:
      allOf: [{$ref: '#/components/schemas/B'}]
      oneOf:
        - {format: uuid, minLength: 2}
        - {format: foo}
        - {format: date, minLength: 1}
        - {$ref: '#/components/schemas/U'}
        - {$ref: '#/components/schemas/C'}
        - {$ref: '#/components/schemas/C', description: c}
        - {format: byte}
        - {contentEncoding: base64}
        - {contentMediaType: application/json}
        - {format: email, contentEncoding: base64}
    Typed: {allOf: [{$ref: '#/components/schemas/B'}], type: string, oneOf: [{format: uuid}, {format: date}]}
    Bounded: {allOf: [{$ref: '#/components/schemas/B'}, {maxLength: 9}], oneOf: [{format: uuid}, {format: date}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "P").(*ir.Union)
	require.True(t, ok, "P is a Union of its conjoined branches; got %T", typeByName(doc, "P"))
	require.Len(t, union.Variants, 10)
	assert.Nil(t, union.Constraints, "B's bound stays B's")
	variant := func(i int) *ir.Scalar {
		t.Helper()
		node, isScalar := doc.Types[union.Variants[i].Type.Target].(*ir.Scalar)
		require.True(t, isScalar, "variant %d; got %T", i, doc.Types[union.Variants[i].Type.Target])
		return node
	}
	elected := variant(0)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveUUID), elected.Base.Target)
	assert.Equal(t, ir.ReasonDegradedLowering, elected.Unmodeled["openapi:$ref"].Reason, "the $ref is kept")
	assert.Equal(t, int64(2), *elected.Constraints.MinLength)
	restricted := variant(1)
	assert.Equal(t, componentID("B"), restricted.Base.Target)
	require.NotNil(t, restricted.Encoding)
	assert.Equal(t, "foo", restricted.Encoding.Name)
	pairs := map[int][2]ir.TypeID{3: {componentID("U"), ""}, 4: {componentID("B"), ""}}
	for i, want := range pairs {
		node := variant(i)
		assert.Equal(t, want[0], node.Base.Target, "variant %d is based on the $ref the election keeps", i)
		assert.Equal(t, ir.ReasonDegradedLowering, node.Unmodeled["openapi:$ref"].Reason, "variant %d keeps the other", i)
	}
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/P/oneOf/5"), union.Variants[5].Type.Target,
		"a branch writing beside its $ref is its own node")
	encoded := variant(6)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveBytes), encoded.Base.Target, "byte elects bytes, carried as a string")
	require.NotNil(t, encoded.Encoding)
	assert.NotNil(t, encoded.Encoding.WireType)
	for i := 7; i < 10; i++ {
		assert.Equal(t, componentID("B"), variant(i).Base.Target, "variant %d restricts the target", i)
	}
	for _, name := range []string{"Typed", "Bounded"} {
		_, isUnion := typeByName(doc, name).(*ir.Union)
		assert.False(t, isUnion, "%s's body is no one $ref", name)
	}
}
