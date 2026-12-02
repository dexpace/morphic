// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
)

// settledModels declares a chain C0 to Cn and n models, each discriminated
// beside a union of validation-only branches it keeps verbatim, whose mapping
// names the chain's deepest link, GitHub #1008's shape: every model's
// settlement asks whether that link is a subtype of it, of the whole chain.
func settledModels(n int) string {
	var builder strings.Builder
	builder.WriteString("    C0: {type: object, properties: {kind: {type: string}}}\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}], type: object}\n", i, i-1)
	}
	for k := range n {
		fmt.Fprintf(&builder, "    M%d: {type: object, properties: {name: {type: string}}, "+
			"discriminator: {propertyName: kind, mapping: {x: '#/components/schemas/C%d'}}, "+
			"oneOf: [{required: [kind]}, {required: [x]}]}\n", k, n)
	}
	return openapitest.ComponentSpec(builder.String())
}

// TestDiscriminatorSettlement_BuildsOneIndexARun pins GitHub #1008: every
// model discriminator is judged by one settlement asking one document index
// for the run, however many models it settles, so no settlement walks the
// hierarchy afresh.
func TestDiscriminatorSettlement_BuildsOneIndexARun(t *testing.T) {
	t.Parallel()
	for _, n := range []int{8, 64} {
		_, diags, built := schema.LowerSpecCountingDiscriminatorFacts(t, settledModels(n))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, 1, built, "%d models settle against one index", n)
	}
}

// TestDiscriminatorValue_ClimbsAHierarchyLinearly pins that each schema's
// discriminated ancestors are read once a run, so the climb's steps over a
// chain, and over one whose every link composes the two above it, grow by
// about a doubling per doubling of the levels. The sizes are the smallest
// showing the growth; a climb per schema costs a pass per level.
func TestDiscriminatorValue_ClimbsAHierarchyLinearly(t *testing.T) {
	t.Parallel()
	for _, shape := range []struct {
		name  string
		build func(levels int) string
	}{
		{"a chain", func(levels int) string { return openapitest.ComponentSpec(deepHierarchy(levels, false)) }},
		{"a chain of two parents", twoParentHierarchy},
	} {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			steps := func(levels int) int {
				_, diags, counted := schema.LowerSpecCountingAncestorSteps(t, shape.build(levels))
				openapitest.RequireNoErrorDiags(t, diags)
				return counted
			}
			a, b, c := steps(250), steps(500), steps(1000)
			require.Less(t, a, b)
			assert.LessOrEqual(t, float64(c-b), 2.2*float64(b-a), "steps at 250, 500, 1000: %d, %d, %d", a, b, c)
		})
	}
}

// twoParentHierarchy declares Pet, discriminated, and links C1 to Cn, each
// composing the two before it.
func twoParentHierarchy(levels int) string {
	var builder strings.Builder
	builder.WriteString("    Pet: {type: object, required: [kind], properties: {kind: {type: string}}, discriminator: {propertyName: kind}}\n")
	builder.WriteString("    C1: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n")
	for i := 2; i <= levels; i++ {
		older := "Pet"
		if i > 2 {
			older = fmt.Sprintf("C%d", i-2)
		}
		fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}, {$ref: '#/components/schemas/%s'}]}\n", i, i-1, older)
	}
	return openapitest.ComponentSpec(builder.String())
}
