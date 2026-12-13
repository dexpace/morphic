// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestSameMeaning_ReferencesOfTwoDialectsReadAlikeWhereTheyMeanAlike pins
// the fold's DeclarationsAdmitAlike read as what each declaration admits: two declarations of
// a member, one in a 3.0 document and one in a 3.1 document, whose not writes
// one $ref to each document's own X, keep one entry with no fold report where
// the two X admit exactly the same values, and report the entries given apart
// where the X differ in a bound or a value set. The declaration brought from
// another model stays declared there.
func TestSameMeaning_ReferencesOfTwoDialectsReadAlikeWhereTheyMeanAlike(t *testing.T) {
	t.Parallel()
	document := func(version, x string) string {
		return "openapi: " + version + "\ninfo: {title: o, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
			"    X: " + x + "\n    S:\n      type: object\n      properties:\n        a: {type: string, not: {$ref: '#/components/schemas/X'}}\n"
	}
	root := "openapi: 3.1.0\ninfo: {title: m, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    M:\n      allOf:\n" +
		"        - $ref: 'old.yaml#/components/schemas/S'\n        - $ref: 'new.yaml#/components/schemas/S'\n"
	for name, testCase := range map[string]struct {
		oldX, newX string
		alike      bool
	}{
		"meaning alike":    {"{type: string, maxLength: 3}", "{type: string, maxLength: 3}", true},
		"bounds apart":     {"{type: string, maxLength: 3}", "{type: string, maxLength: 5}", false},
		"value sets alike": {"{type: string, enum: [bad]}", "{type: string, enum: [bad]}", true},
		"value sets apart": {"{type: string, enum: [bad]}", "{type: string, enum: [worse]}", false},
	} {
		doc, diags, _ := compileFiles(t, map[string]string{"old.yaml": document("3.0.3", testCase.oldX), "new.yaml": document("3.1.0", testCase.newX)},
			root, openapi.Options{AllowExternalRefs: true})

		model, isModel := typeByName(doc, "M").(*ir.Model)
		require.True(t, isModel, name)
		at := slices.IndexFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "a" })
		require.GreaterOrEqual(t, at, 0, "%s: M declares a", name)
		var kept []string
		for key := range model.Properties[at].Unmodeled {
			kept = append(kept, key)
		}
		assert.Equal(t, []string{"openapi:not"}, kept, "%s: one entry", name)
		reported := 0
		for _, diagnostic := range diags {
			if strings.Contains(diagnostic.Message, "give its openapi:not differently") {
				reported++
			}
		}
		assert.Equal(t, !testCase.alike, reported == 1, "%s: the entries reported as given apart: %d", name, reported)
	}
}

// TestSameMeaning_AnAliasAndACopyOfItsModelFoldAlikeInEveryOrder pins the
// fold of a member three entries declare as a model, an alias of it adding
// nothing and an inline copy of it, in each of the six orders: the alias,
// read as its chain's end, admits what the copy does, so the three are one
// type, the fold takes the alias in every order, and nothing is lost or
// reported.
func TestSameMeaning_AnAliasAndACopyOfItsModelFoldAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	declarations := []string{"{$ref: '#/components/schemas/Obj'}", "{$ref: '#/components/schemas/Alias'}",
		"{type: object, properties: {x: {type: string}}}"}
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		var entries strings.Builder
		for _, at := range order {
			entries.WriteString("        - {type: object, properties: {p: " + declarations[at] + "}}\n")
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Obj: {type: object, properties: {x: {type: string}}}\n"+
			"    Alias: {$ref: '#/components/schemas/Obj'}\n    M:\n      allOf:\n"+entries.String()))

		model, isModel := typeByName(doc, "M").(*ir.Model)
		require.True(t, isModel, "%v", order)
		at := slices.IndexFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "p" })
		require.GreaterOrEqual(t, at, 0, "%v: M declares p", order)
		assert.Equal(t, componentID("Alias"), model.Properties[at].Type.Target, "%v", order)
		assert.Empty(t, model.Properties[at].Unmodeled, "%v: nothing kept", order)
		for _, diagnostic := range diags {
			assert.NotContains(t, string(diagnostic.Provenance.Pointer), "/components/schemas/M/allOf", "%v: %s", order, diagnostic.Message)
		}
	}
}

// TestSameMeaning_TextKeptVerbatimReadsAsWritten pins a fold of a member two
// entries declare with a not that differs only inside a member spelt as one
// the IR's encoding names: the source wrote each, so the two do not admit
// alike, and both texts are in the document, in either order.
func TestSameMeaning_TextKeptVerbatimReadsAsWritten(t *testing.T) {
	t.Parallel()
	for _, member := range []string{"id", "name", "docs", "provenance"} {
		declarations := []string{"{type: object, not: {properties: {" + member + ": {const: 1}}}}",
			"{type: object, not: {properties: {" + member + ": {const: 2}}}}"}
		for _, order := range [][]int{{0, 1}, {1, 0}} {
			var entries strings.Builder
			for _, at := range order {
				entries.WriteString("        - {type: object, properties: {p: " + declarations[at] + "}}\n")
			}
			doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    M:\n      allOf:\n"+entries.String()))

			kept := keptText(doc)
			for _, constant := range []string{`"const":1`, `"const":2`} {
				assert.Contains(t, kept, constant, "%s %v", member, order)
			}
		}
	}
}

// keptText is every value doc's types and their properties keep verbatim
// under Unmodeled, joined.
func keptText(doc *ir.Document) string {
	var out strings.Builder
	write := func(unmodeled ir.Unmodeled) {
		for _, entry := range unmodeled {
			out.Write(entry.Value)
		}
	}
	for _, typeDef := range doc.Types {
		write(typeDef.Common().Unmodeled)
		if model, isModel := typeDef.(*ir.Model); isModel {
			for _, property := range model.Properties {
				write(property.Unmodeled)
			}
		}
	}
	return out.String()
}
