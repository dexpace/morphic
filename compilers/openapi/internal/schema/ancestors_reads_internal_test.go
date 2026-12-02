// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// TestAncestors_StepsGrowLinearlyWhereNoLevelComposesADiscriminator pins
// GitHub #1993's hierarchy, each level composing the one below and a fresh
// part, with no discriminator anywhere: the composition edges the run's one
// climb to discriminated ancestors follows grow linearly with the levels,
// each followed once, where walking each level's ancestry followed every edge
// below it.
func TestAncestors_StepsGrowLinearlyWhereNoLevelComposesADiscriminator(t *testing.T) {
	t.Parallel()
	var steps [3]int
	for k, n := range []int{50, 100, 200} {
		lowerer, diags := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", freshPartEachLevel(n)))
		lowerer.Diags.AppendAll(LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
		lowerer.Document(t)
		openapitest.RequireNoErrorDiags(t, append(diags, lowerer.Diags.List()...))
		steps[k] = *ancestorStepCount(lowerer.Ctx)
		require.GreaterOrEqual(t, steps[k], n-1, "at %d levels every level's edges are followed", n)
	}
	assert.LessOrEqual(t, float64(steps[2]-steps[1]), 2.5*float64(steps[1]-steps[0]), "steps at 50, 100, 200 levels: %v", steps)
}
