// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// TestCompile_AThreeModelCycleMeetsItsEnumsInEveryOrder holds a ring of three
// models each redeclaring id as an enum, written in each of the six orders.
// Every step of the cycle's fold mints at the least member's key, and only
// the last is registered, so each order compiles with no error, every model
// takes the enum all three meet to, every harness oracle passes, the
// order-invariance one asking, and the six documents are one.
func TestCompile_AThreeModelCycleMeetsItsEnumsInEveryOrder(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"    A: {allOf: [{$ref: '#/components/schemas/B'}], properties: {id: {type: string, enum: [a, b, c, d]}}}\n",
		"    B: {allOf: [{$ref: '#/components/schemas/C'}], properties: {id: {type: string, enum: [b, c, d, e]}}}\n",
		"    C: {allOf: [{$ref: '#/components/schemas/A'}], properties: {id: {type: string, enum: [c, d, e, f]}}}\n",
	}
	minted := ir.TypeID("type/composed/components/schemas/A/allOf/properties/id")
	orders := [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	types := make([]string, 0, len(orders))
	for _, order := range orders {
		spec := openapitest.ComponentSpecVer("3.1.0", schemas[order[0]]+schemas[order[1]]+schemas[order[2]])

		result := harness.Check(t.Context(), "spec.yaml", []byte(spec))
		require.Equal(t, harness.OutcomeOK, result.Outcome, "%v: %s", order, result.Detail)
		at := slices.IndexFunc(result.Verdicts, func(verdict harness.Verdict) bool { return verdict.Oracle == harness.OracleOrder })
		require.GreaterOrEqual(t, at, 0, "%v", order)
		assert.True(t, result.Verdicts[at].Asked(), "%v: the order oracle asks: %s", order, result.Verdicts[at].Declined)

		doc, diags := parseFull(t, spec)
		openapitest.RequireNoErrorDiags(t, diags)
		assert.NotContains(t, codesOf(diags), compile.RegistryRefused, "%v", order)
		for _, name := range []string{"A", "B", "C"} {
			model, isModel := typeByName(doc, name).(*ir.Model)
			require.True(t, isModel, "%v: %s", order, name)
			require.Len(t, model.Properties, 1, "%v: %s", order, name)
			assert.Equal(t, minted, model.Properties[0].Type.Target, "%v: %s", order, name)
		}
		enum, isEnum := doc.Types[minted].(*ir.Enum)
		require.True(t, isEnum, "%v: %s", order, minted)
		values := make([]string, 0, len(enum.Members))
		for _, member := range enum.Members {
			values = append(values, member.Value.String)
		}
		assert.Equal(t, []string{"c", "d"}, values, "%v", order)
		raw, err := json.Marshal(doc.Types, json.Deterministic(true))
		require.NoError(t, err)
		types = append(types, string(raw))
	}
	assert.Len(t, slices.Compact(types), 1, "the six orders compile to one registry")
}
