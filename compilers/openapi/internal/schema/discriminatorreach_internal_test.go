// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// TestComposesDiscriminator_ReadsWhatTheRefEntriesReach pins its answers: a
// schema whose $ref entries reach a discriminator at any depth composes one,
// through a chain or at once, one reaching none composes none, a discriminator
// of its own counts for nothing, and a composition cycle answers true, leaving
// the question to the walk it guards. Each schema is asked in both orders.
func TestComposesDiscriminator_ReadsWhatTheRefEntriesReach(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Base: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k}}
    Mid: {allOf: [{$ref: '#/components/schemas/Base'}]}
    Leaf: {allOf: [{$ref: '#/components/schemas/Plain'}, {$ref: '#/components/schemas/Mid'}]}
    Plain: {type: object, properties: {p: {type: string}}}
    Above: {allOf: [{$ref: '#/components/schemas/Plain'}]}
    Own: {allOf: [{$ref: '#/components/schemas/Plain'}], discriminator: {propertyName: p}}
    LoopA: {allOf: [{$ref: '#/components/schemas/LoopB'}]}
    LoopB: {allOf: [{$ref: '#/components/schemas/LoopA'}]}
`)
	want := map[string]bool{"Base": false, "Mid": true, "Leaf": true, "Plain": false, "Above": false, "Own": false, "LoopA": true, "LoopB": true}
	names := []string{"Base", "Mid", "Leaf", "Plain", "Above", "Own", "LoopA", "LoopB"}
	for _, reversed := range []bool{false, true} {
		lowerer, _ := LoweredFor(t, spec)
		schemas := map[string]*statement.Schema{}
		for name, st := range lowerer.Schemas() {
			schemas[name] = st.Schema
		}
		for i := range names {
			name := names[i]
			if reversed {
				name = names[len(names)-1-i]
			}
			require.Contains(t, schemas, name)
			assert.Equal(t, want[name], composesDiscriminator(lowerer.Ctx, schemas[name]), "%s, reversed %v", name, reversed)
		}
	}
}

// TestDiscriminatorReach_ReadsGrowLinearlyWhereNoLevelComposesADiscriminator
// pins GitHub #1993's hierarchy, each level composing the one below and a
// fresh part, with no discriminator anywhere: the schemas the run's walks for
// discriminators read grow linearly with the levels, each read once, where
// walking each level's ancestry read every level below it.
func TestDiscriminatorReach_ReadsGrowLinearlyWhereNoLevelComposesADiscriminator(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range []int{50, 100, 200} {
		lowerer, diags := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", freshPartEachLevel(n)))
		lowerer.Diags.AppendAll(LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
		lowerer.Document(t)
		openapitest.RequireNoErrorDiags(t, append(diags, lowerer.Diags.List()...))
		reads[k] = discriminatorReachStore(lowerer.Ctx).reads
		require.GreaterOrEqual(t, reads[k], n, "at %d levels every level is read", n)
	}
	assert.LessOrEqual(t, float64(reads[2]-reads[1]), 2.5*float64(reads[1]-reads[0]), "reads at 50, 100, 200 levels: %v", reads)
}
