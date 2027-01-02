// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// TestCompile_AThreeModelCycleIntersectsItsEnumsInEveryOrder holds a ring of
// three models each redeclaring id as an enum, written in each of the six
// orders. The cycle's fold mints at the least member's key, so each order
// compiles with no error, every model takes the enum all three intersect to,
// every harness oracle passes, the order-invariance one evaluating it, and the
// six documents are one.
func TestCompile_AThreeModelCycleIntersectsItsEnumsInEveryOrder(t *testing.T) {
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
		at := slices.IndexFunc(result.OracleResults, func(oracleResult harness.OracleResult) bool { return oracleResult.Oracle == harness.OracleOrder })
		require.GreaterOrEqual(t, at, 0, "%v", order)
		assert.True(t, result.OracleResults[at].Evaluated(), "%v: the order oracle evaluates: %s", order, result.OracleResults[at].SkipReason)

		doc, diags := parseFull(t, spec)
		openapitest.RequireNoErrorDiags(t, diags)
		assert.NotContains(t, codesOf(diags), compilerkit.RegistryRefused, "%v", order)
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
// whose members each redeclare id as an object, written in every order: each
// order compiles with no error, every harness oracle passes, the
// order-invariance one evaluating it, the documents are one, and the model at
// each key composes every member's declaration there, as written, at every
// depth.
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
	at := slices.IndexFunc(result.OracleResults, func(oracleResult harness.OracleResult) bool { return oracleResult.Oracle == harness.OracleOrder })
	require.GreaterOrEqual(t, at, 0, "%v", order)
	assert.True(t, result.OracleResults[at].Evaluated(), "%v: the order oracle evaluates: %s", order, result.OracleResults[at].SkipReason)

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

// TestCompile_ARingKeepsEveryLosingDeclarationVerbatim holds rings whose
// members redeclare id as types no one value holds, scalars and objects among
// them, written in every order: each member's own declaration the fold does not
// carry is kept verbatim on every member's id and reported once, as a flat fold
// keeps and reports each it loses, and no report says a member's declaration
// stays declared on its model. A declaration the field intersects, as the
// integer intersects the number, is not passed over.
func TestCompile_ARingKeepsEveryLosingDeclarationVerbatim(t *testing.T) {
	t.Parallel()
	object := func(name string) string { return "{type: object, properties: {" + name + ": {type: string}}}" }
	for name, tc := range map[string]struct {
		declarations map[string]string
		passedOver   []string
	}{
		"three kinds":        {map[string]string{"A": "{type: string}", "B": "{type: integer}", "C": "{type: boolean}"}, []string{"A", "B"}},
		"four kinds":         {map[string]string{"A": "{type: string}", "B": "{type: integer}", "C": "{type: boolean}", "D": "{type: number}"}, []string{"A", "C"}},
		"three with objects": {map[string]string{"A": object("a"), "B": "{type: string}", "C": object("c")}, []string{"A", "B"}},
		"four with objects":  {map[string]string{"A": object("a"), "B": "{type: string}", "C": object("c"), "D": "{type: integer}"}, []string{"A", "B", "C"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			schemas := ringOf(tc.declarations)
			for _, order := range everyOrder(len(schemas)) {
				var written strings.Builder
				for _, at := range order {
					written.WriteString(schemas[at])
				}
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
				openapitest.RequireNoErrorDiags(t, diags)
				want := make([]string, len(tc.passedOver))
				for i, passedOver := range tc.passedOver {
					want[i] = "/components/schemas/" + passedOver + "/properties/id"
				}
				for member := range tc.declarations {
					model, isModel := typeByName(doc, member).(*ir.Model)
					require.True(t, isModel, "%v: %s", order, member)
					require.Len(t, model.Properties, 1, "%v: %s", order, member)
					var kept []string
					for key, entry := range model.Properties[0].Unmodeled {
						assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, "%v: %s keeps %s", order, member, key)
						kept = append(kept, string(entry.Provenance.Pointer))
					}
					slices.Sort(kept)
					assert.Equal(t, want, kept, "%v: %s keeps every passed-over declaration verbatim", order, member)
				}
				for _, diagnostic := range diags {
					assert.NotContains(t, diagnostic.Message, "stays declared on its model", "%v: %s", order, diagnostic.Code)
				}
				var reported []string
				for _, diagnostic := range diags {
					if diagnostic.Code == "openapi/conflicting-redeclaration" || diagnostic.Code == "openapi/degraded-construct" {
						assert.Contains(t, diagnostic.Message, " is kept verbatim under Unmodeled", "%v", order)
						reported = append(reported, string(diagnostic.Provenance.Pointer))
					}
				}
				slices.Sort(reported)
				assert.Equal(t, want, reported, "%v: one report at each passed-over declaration", order)
			}
		})
	}
}

// TestCompile_ARingSaysEachLossAgainstWhatItsFieldKeeps holds rings each of
// whose later declarations are chosen over an earlier one, written in every
// order. Each passed-over declaration is reported once, where it is written,
// naming the declaration whose say the field keeps and that say, as a flat fold
// of the same declarations reports it: no report names a declaration a later
// one passed over. Where two enums intersect in a node the fold mints, the
// report names the last, whose type the field keeps.
func TestCompile_ARingSaysEachLossAgainstWhatItsFieldKeeps(t *testing.T) {
	t.Parallel()
	at := func(name string) string { return "/components/schemas/" + name + "/properties/id" }
	disagree := func(detail, chosen, passedOver string) string {
		return ": " + at(chosen) + " and " + at(passedOver) + " disagree: " + detail + "; chose what " + at(chosen) + " says; " + at(passedOver) + " is kept " +
			"verbatim under Unmodeled"
	}
	described := func(chosen, passedOver string) string {
		return ": " + at(chosen) + " and " + at(passedOver) + " give its description differently; chose the one " + at(chosen) + " gives; " + at(passedOver) + " is " +
			"kept verbatim under Unmodeled"
	}
	for name, tc := range map[string]struct {
		declarations map[string]string
		want         map[string]string
	}{
		"three kinds": {
			declarations: map[string]string{"A": "{type: string}", "B": "{type: integer}", "C": "{type: boolean}"},
			want: map[string]string{
				at("A"): disagree("incompatible types bool and string", "C", "A"),
				at("B"): disagree("incompatible types bool and integer", "C", "B"),
			},
		},
		"four kinds": {
			declarations: map[string]string{
				"A": "{type: string}", "B": "{type: integer}", "C": "{type: boolean}", "D": "{type: array, items: {type: string}}",
			},
			want: map[string]string{
				at("A"): disagree("incompatible types a list and string", "D", "A"),
				at("B"): disagree("incompatible types a list and integer", "D", "B"),
				at("C"): disagree("incompatible types a list and bool", "D", "C"),
			},
		},
		"three kinds, two enums meeting": {
			declarations: map[string]string{
				"A": "{type: integer}", "B": "{type: string, enum: [b, c]}", "C": "{type: string, enum: [c, d]}",
			},
			want: map[string]string{
				at("A"): disagree("incompatible types an enum and integer", "C", "A"),
			},
		},
		"three patterns": {
			declarations: map[string]string{
				"A": "{type: string, pattern: '^a'}", "B": "{type: string, pattern: '^b'}", "C": "{type: string, pattern: '^c'}",
			},
			want: map[string]string{
				at("A"): disagree(`conflicting pattern ("^c" and "^a")`, "C", "A"),
				at("B"): disagree(`conflicting pattern ("^c" and "^b")`, "C", "B"),
			},
		},
		"four descriptions": {
			declarations: map[string]string{
				"A": "{type: string, description: a}", "B": "{type: string, description: b}",
				"C": "{type: string, description: c}", "D": "{type: string, description: d}",
			},
			want: map[string]string{at("A"): described("D", "A"), at("B"): described("D", "B"), at("C"): described("D", "C")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			schemas := ringOf(tc.declarations)
			members := slices.Sorted(maps.Keys(tc.declarations))
			for i, member := range members {
				members[i] = "/components/schemas/" + member
			}
			summary := strings.Join(members[:len(members)-1], ", ") + " and " + members[len(members)-1]
			if len(members) > 3 {
				summary = fmt.Sprintf("%s and %d more", strings.Join(members[:3], ", "), len(members)-3)
			}
			once := `field "id" of ` + summary
			want := make(map[string]string, len(tc.want))
			for pointer, message := range tc.want {
				want[pointer] = once + message
			}
			for _, order := range everyOrder(len(schemas)) {
				var written strings.Builder
				for _, at := range order {
					written.WriteString(schemas[at])
				}
				_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
				openapitest.RequireNoErrorDiags(t, diags)
				got := map[string]string{}
				for _, diagnostic := range diags {
					if diagnostic.Code == "openapi/conflicting-redeclaration" || diagnostic.Code == "openapi/degraded-construct" {
						assert.NotContains(t, got, string(diagnostic.Provenance.Pointer), "%v: one report at each loss", order)
						got[string(diagnostic.Provenance.Pointer)] = diagnostic.Message
					}
				}
				assert.Equal(t, want, got, "%v", order)
			}
		})
	}
}
