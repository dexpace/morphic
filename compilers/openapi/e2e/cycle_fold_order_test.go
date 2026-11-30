// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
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

// everyOrder returns every order of n items, each a permutation of 0 to n-1.
func everyOrder(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, shorter := range everyOrder(n - 1) {
		for at := range n {
			order := slices.Insert(slices.Clone(shorter), at, n-1)
			out = append(out, order)
		}
	}
	return out
}

// ringOf is a ring of the named components, each composing the next and
// redeclaring id as its own declaration, which is the name.
func ringOf(declarations map[string]string) []string {
	names := slices.Sorted(maps.Keys(declarations))
	schemas := make([]string, len(names))
	for i, name := range names {
		next := names[(i+1)%len(names)]
		schemas[i] = "    " + name + ": {allOf: [{$ref: '#/components/schemas/" + next + "'}], properties: {id: " + declarations[name] + "}}\n"
	}
	return schemas
}

// TestCompile_ARingOfObjectsComposesEveryDeclarationInEveryOrder holds rings
// whose members each redeclare id as an object, written in every order: a
// later step of the cycle's fold composing an earlier step's model takes its
// parts in its place, at every depth, so each order compiles with no error,
// every harness oracle passes, the order-invariance one asking, the documents
// are one, and the model at each key composes every member's declaration
// there, as written.
func TestCompile_ARingOfObjectsComposesEveryDeclarationInEveryOrder(t *testing.T) {
	t.Parallel()
	object := func(name string) string { return "{type: object, properties: {" + name + ": {type: string}}}" }
	minted := "type/composed/components/schemas/A/allOf/properties/id"
	for name, tc := range map[string]struct {
		declarations map[string]string
		composes     map[string][]string
	}{
		"three objects": {
			declarations: map[string]string{"A": object("a"), "B": object("b"), "C": object("c")},
			composes:     map[string][]string{minted: {"A/properties/id", "B/properties/id", "C/properties/id"}},
		},
		"four objects": {
			declarations: map[string]string{"A": object("a"), "B": object("b"), "C": object("c"), "D": object("d")},
			composes:     map[string][]string{minted: {"A/properties/id", "B/properties/id", "C/properties/id", "D/properties/id"}},
		},
		"objects a level down": {
			declarations: map[string]string{
				"A": "{type: object, properties: {sub: " + object("a") + "}}", "B": "{type: object, properties: {sub: " + object("b") + "}}",
				"C": "{type: object, properties: {sub: " + object("c") + "}}",
			},
			composes: map[string][]string{
				minted:                                 {"A/properties/id", "B/properties/id", "C/properties/id"},
				minted + "/allOf/allOf/properties/sub": {"A/properties/id/properties/sub", "B/properties/id/properties/sub", "C/properties/id/properties/sub"},
			},
		},
		"objects listed": {
			declarations: map[string]string{
				"A": "{type: array, items: " + object("a") + "}", "B": "{type: array, items: " + object("b") + "}", "C": "{type: array, items: " + object("c") + "}",
			},
			composes: map[string][]string{minted + "/items": {"A/properties/id/items", "B/properties/id/items", "C/properties/id/items"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			schemas := ringOf(tc.declarations)
			var types []string
			for _, order := range everyOrder(len(schemas)) {
				var written strings.Builder
				for _, at := range order {
					written.WriteString(schemas[at])
				}
				spec := openapitest.ComponentSpecVer("3.1.0", written.String())
				types = append(types, compiledRing(t, spec, order, tc.composes))
			}
			assert.Len(t, slices.Compact(types), 1, "every order compiles to one registry")
		})
	}
}

// compiledRing compiles spec, a ring written in order, holds it to every
// harness oracle and to no error, holds each model composes names to the
// declarations it lists, and returns its registry encoded.
func compiledRing(t *testing.T, spec string, order []int, composes map[string][]string) string {
	t.Helper()
	result := harness.Check(t.Context(), "spec.yaml", []byte(spec))
	require.Equal(t, harness.OutcomeOK, result.Outcome, "%v: %s", order, result.Detail)
	at := slices.IndexFunc(result.Verdicts, func(verdict harness.Verdict) bool { return verdict.Oracle == harness.OracleOrder })
	require.GreaterOrEqual(t, at, 0, "%v", order)
	assert.True(t, result.Verdicts[at].Asked(), "%v: the order oracle asks: %s", order, result.Verdicts[at].Declined)

	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	for id, parts := range composes {
		model, isModel := doc.Types[ir.TypeID(id)].(*ir.Model)
		require.True(t, isModel, "%v: %s is a model", order, id)
		var got []string
		for _, part := range ir.ComposedOf(model) {
			got = append(got, strings.TrimPrefix(string(part), "type/anonymous/components/schemas/"))
		}
		assert.Equal(t, parts, got, "%v: %s composes every declaration, as written", order, id)
	}
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	return string(raw)
}
