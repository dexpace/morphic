// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// freshPartEachLevel is n levels, each A(i) composing A(i-1) and a part X(i)
// of its own that redeclares x with a maximum of its own, A0 declaring x a
// number: each level's fold meets a declaration no level below it brings.
func freshPartEachLevel(n int) string {
	var b strings.Builder
	b.WriteString("    A0: {type: object, properties: {x: {type: number}}}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    X%d: {type: object, properties: {x: {type: number, maximum: %d}}}\n", i, 100000-i)
		fmt.Fprintf(&b, "    A%d: {allOf: [{$ref: '#/components/schemas/A%d'}, {$ref: '#/components/schemas/X%d'}]}\n", i, i-1, i)
	}
	return b.String()
}

// TestMembers_ReadsGrowLinearlyWhereEachLevelBringsAFreshPart pins the
// settlement's reads where telling one part's declaration from another's
// asks what each composes: answered from the settlement's reach index, the reads
// grow linearly with the levels, where walking each candidate's composition
// until it met the others read 2n², and the top level holds every level's
// maximum met.
func TestMembers_ReadsGrowLinearlyWhereEachLevelBringsAFreshPart(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range []int{100, 200, 400} {
		doc, diags, spent := settledUnder(t, freshPartEachLevel(n), budget.Unbounded())
		openapitest.RequireNoErrorDiags(t, diags)
		top, ok := doc.Types[ir.TypeID(fmt.Sprintf("type/openapi/components/schemas/A%d", n-1))].(*ir.Model)
		require.True(t, ok)
		var held *ir.Constraints
		for _, property := range top.Properties {
			if property.WireName == "x" {
				held = property.Constraints
			}
		}
		require.NotNil(t, held, "at %d levels the top level folds x", n)
		require.NotNil(t, held.Max)
		assert.Equal(t, ir.BigVal(fmt.Sprint(100000-(n-1))), *held.Max, "at %d levels: every level's maximum met", n)
		reads[k] = spent
	}
	assert.LessOrEqual(t, float64(reads[2]-reads[1]), 2.5*float64(reads[1]-reads[0]), "reads at 100, 200, 400 levels: %v", reads)
}

// TestRunAliasChainIndex_IsOneIndexPerRun pins the run's alias index: one
// index for every reader of one run, built over the registry the settlement
// receives and reading it as it stands, and another for another run.
func TestRunAliasChainIndex_IsOneIndexPerRun(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", "    A: {type: string}\n")
	first, _ := LoweredFor(t, spec)
	second, _ := LoweredFor(t, spec)
	reg := ir.TypeRegistry{
		"type/a": &ir.Scalar{ID: "type/a", Base: &ir.TypeRef{Target: "type/b"}},
		"type/b": &ir.Model{ID: "type/b"},
	}

	index := RunAliasChainIndex(first.Ctx, reg)

	require.NotNil(t, index)
	assert.Same(t, index, RunAliasChainIndex(first.Ctx, reg), "one index per run")
	assert.NotSame(t, index, RunAliasChainIndex(second.Ctx, reg), "another run's")
	end, nullable, cyclic := index.ChainEnd("type/a")
	assert.Equal(t, ir.TypeID("type/b"), end)
	assert.False(t, nullable)
	assert.False(t, cyclic)
}
