// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// idiomReachSpec writes a value keyword of null beside one $ref and a `false`
// conjunct, two conjuncts intersecting in null alone with neither saying null
// alone, and a type of null beside a dynamic reference to an integer.
const idiomReachSpec = `    T: {type: integer}
    NM: {$dynamicAnchor: nm, type: integer}
    False: {$ref: '#/components/schemas/T', type: 'null', allOf: [false]}
    Shared: {allOf: [{type: [string, 'null']}, {type: [integer, 'null']}]}
    Dynamic: {$dynamicRef: '#nm', type: 'null'}
`

// TestNullAnswer_ReadsEachConjunctAndExpansion holds the idiom to the answer's
// widening at each conjunct it reads: a `false` conjunct beside the $ref
// leaves no idiom, the position admitting nothing; conjuncts intersecting in null
// with neither saying null alone admit that null; and a type of null beside a
// dynamic reference is the nullable reference to its expansion with the
// policy on, and with it off narrows the expansion, which is not expanded.
func TestNullAnswer_ReadsEachConjunctAndExpansion(t *testing.T) {
	t.Parallel()
	for _, off := range []bool{false, true} {
		doc, diags := compileNullable(t, openapitest.ComponentSpecVer("3.1.0", idiomReachSpec), off)
		require.NotNil(t, typeByName(doc, "False"), off)
		_, isScalar := typeByName(doc, "False").(*ir.Scalar)
		assert.False(t, isScalar, "policy off %t: a false conjunct leaves no idiom", off)
		require.NotNil(t, typeByName(doc, "Shared"), off)
		dynamic := typeByName(doc, "Dynamic")
		if off {
			enum, ok := dynamic.(*ir.Enum)
			require.True(t, ok, "policy off: the null narrows the expansion; got %T", dynamic)
			assert.Contains(t, enum.Unmodeled, "openapi:$dynamicRef")
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Dynamic/$dynamicRef"),
				"narrowing it to null")
			continue
		}
		alias, ok := dynamic.(*ir.Scalar)
		require.True(t, ok, "policy on: the idiom expands; got %T", dynamic)
		assert.Equal(t, inferred(componentID("NM")), *alias.Base)
	}
}
