// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_PastTheFlatteningDepthOnlyTheWrapperFolds pins a wrapper reading a
// declaration nested just past the depth the position enclosing it flattens
// to. Past that depth the position's kinds are cut, so it is the top type
// keeping its allOf whole and folds nothing: the wrapper is the one fold of
// the declaration, and nothing is refused, as one level shallower, where both
// read it and share the node.
func TestAllOf_PastTheFlatteningDepthOnlyTheWrapperFolds(t *testing.T) {
	t.Parallel()
	spec := func(depth int) string {
		entry := "{type: object, properties: {data: {$ref: '#/components/schemas/C'}}}"
		for range depth {
			entry = "{allOf: [" + entry + "]}"
		}
		return openapitest.ComponentSpec(fmt.Sprintf(`    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    C: {type: object, properties: {c: {type: string}}}
    P: {type: object, properties: {p: {$ref: '#/components/schemas/Outer/allOf/0'}}}
    Outer:
      allOf:
        - allOf:
            - {type: object, properties: {data: {$ref: '#/components/schemas/A'}}}
            - {type: object, properties: {data: {$ref: '#/components/schemas/B'}}}
            - %s
`, entry))
	}
	refused := func(diags []ir.Diagnostic) int {
		n := 0
		for _, diagnostic := range diags {
			if diagnostic.Code == compilerkit.RegistryRefused {
				n++
			}
		}
		return n
	}
	for _, tc := range []struct {
		name  string
		depth int
		want  int
	}{
		{"within the depth of both", schemaast.MaxFlattenDepth - 1, 0},
		{"past the position's depth, within the wrapper's", schemaast.MaxFlattenDepth, 0},
	} {
		doc, diags := parseFull(t, spec(tc.depth))
		assert.Equal(t, tc.want, refused(diags), tc.name)
		if tc.depth == schemaast.MaxFlattenDepth {
			outer := requireComponentScalar(t, doc, "Outer", ir.PrimitiveTypeID(ir.PrimitiveAny))
			assert.Contains(t, outer.Unmodeled, "openapi:allOf", "the position keeps its allOf whole")
		}
	}
}
