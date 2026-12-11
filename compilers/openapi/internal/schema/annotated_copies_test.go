// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// annotatedApart is what the fold says of a declaration it keeps for its
// type's annotations alone.
const annotatedApart = "that admit the same values but are annotated apart"

// TestFold_ACopyAnnotatedApartLosesNothing pins the fold of a member whose
// declarations admit the same values but say different docs, in every order
// of the entries: the field's type, docs and kept text say every annotation a
// declaration wrote, each copy the field's type does not carry is reported
// once, and the field takes one type whatever the order. Two components are
// one type too, the one written first, a component carrying all a copy says
// is no loss, and docs written beside a reference fold by the field's own
// rule.
func TestFold_ACopyAnnotatedApartLosesNothing(t *testing.T) {
	t.Parallel()
	components := "    Host: {type: string, format: hostname, description: one}\n" +
		"    Other: {type: string, format: hostname, description: two}\n" +
		"    Obj: {type: object, properties: {x: {type: string, description: one}}}\n" +
		"    Side: {type: object, properties: {y: {type: string}}}\n" +
		"    Alias: {$ref: '#/components/schemas/Host', description: aliased}\n"
	for name, testCase := range map[string]struct {
		declarations []string
		said         []string
		reports      int
		oneType      bool
	}{
		"two inline copies": {[]string{"{type: string, format: hostname, description: one}",
			"{type: string, format: hostname, description: two}"}, []string{"one", "two"}, 1, false},
		"a component and an inline copy": {[]string{"{$ref: '#/components/schemas/Host'}",
			"{type: string, format: hostname, description: two}"}, []string{"one", "two"}, 1, true},
		"two components": {[]string{"{$ref: '#/components/schemas/Host'}", "{$ref: '#/components/schemas/Other'}"},
			[]string{"one", "two"}, 1, true},
		"titles apart": {[]string{"{type: string, format: hostname, title: one}",
			"{type: string, format: hostname, title: two}"}, []string{"one", "two"}, 1, false},
		"a deprecation and a description": {[]string{"{type: string, format: hostname, deprecated: true}",
			"{type: string, format: hostname, description: two}"}, []string{"deprecat", "two"}, 1, false},
		"examples apart": {[]string{"{type: string, format: hostname, examples: [exone]}",
			"{type: string, format: hostname, examples: [extwo]}"}, []string{"exone", "extwo"}, 1, false},
		"extensions apart": {[]string{"{type: string, format: hostname, x-note: one}",
			"{type: string, format: hostname, x-note: two}"}, []string{"one", "two"}, 0, false},
		"a member's description": {[]string{"{type: object, properties: {x: {type: string, description: one}}}",
			"{type: object, properties: {x: {type: string, description: two}}}"}, []string{"one", "two"}, 1, false},
		"an item's description": {[]string{"{type: array, items: {type: string, format: hostname, description: one}}",
			"{type: array, items: {type: string, format: hostname, description: two}}"}, []string{"one", "two"}, 1, false},
		"a copy beside a composition": {[]string{"{$ref: '#/components/schemas/Obj'}",
			"{type: object, properties: {x: {type: string, description: two}}}", "{$ref: '#/components/schemas/Side'}"},
			[]string{"one", "two"}, 1, true},
		"a copy of a part the field does not win by": {[]string{"{$ref: '#/components/schemas/Obj'}",
			"{type: object, properties: {x: {type: string, description: two}}}", "{$ref: '#/components/schemas/Side'}",
			"{type: object, properties: {y: {type: string}}}"}, []string{"one", "two"}, 1, true},
		"a component carrying the copy": {[]string{"{$ref: '#/components/schemas/Host'}",
			"{type: string, format: hostname}"}, []string{"one"}, 0, true},
		"an alias whose chain carries the copy": {[]string{"{$ref: '#/components/schemas/Alias'}",
			"{type: string, format: hostname, description: one}"}, []string{"one", "aliased"}, 0, true},
		"an alias whose chain does not": {[]string{"{$ref: '#/components/schemas/Alias'}",
			"{type: string, format: hostname, description: two}"}, []string{"one", "two", "aliased"}, 1, true},
		"docs on a bare type": {[]string{"{type: string, title: one}", "{type: string, title: two}"},
			[]string{"one", "two"}, 0, true},
		"docs beside a reference": {[]string{"{allOf: [{$ref: '#/components/schemas/Host'}], description: two}",
			"{allOf: [{$ref: '#/components/schemas/Host'}], description: three}"}, []string{"one", "two", "three"}, 0, true},
	} {
		var targets []ir.TypeID
		for _, order := range permutations(len(testCase.declarations)) {
			var entries strings.Builder
			for _, at := range order {
				entries.WriteString("        - {type: object, properties: {p: " + testCase.declarations[at] + "}}\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", components+"    M:\n      allOf:\n"+entries.String()))

			model, isModel := typeByName(doc, "M").(*ir.Model)
			require.True(t, isModel, "%s %v", name, order)
			at := slices.IndexFunc(model.Properties, func(property ir.Property) bool { return property.WireName == "p" })
			require.GreaterOrEqual(t, at, 0, "%s %v: M declares p", name, order)
			said := fieldText(t, doc, model.Properties[at])
			for _, text := range testCase.said {
				assert.Contains(t, said, text, "%s %v", name, order)
			}
			reported := 0
			for _, diagnostic := range diags {
				if strings.Contains(diagnostic.Message, annotatedApart) {
					reported++
				}
			}
			assert.Equal(t, testCase.reports, reported, "%s %v", name, order)
			targets = append(targets, model.Properties[at].Type.Target)
		}
		if testCase.oneType {
			assert.Len(t, slices.Compact(targets), 1, "%s: one type in every order: %v", name, targets)
		}
	}
}

// TestFold_ACopyAnnotatedApartInAHeldTypeIsReportedOnce pins the one report of
// a copy whose type admits what the field's does but is annotated apart in a
// type it holds, an item or the list itself, or a member, in every order of the
// entries: each copy the field does not take is reported once, where it is
// written, the report naming the annotations held apart, where the fold's
// intersection and its keeping of the copy each reported it.
func TestFold_ACopyAnnotatedApartInAHeldTypeIsReportedOnce(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		declarations []string
		held         string
	}{
		"items described apart": {[]string{"{type: array, items: {type: string, description: a}}",
			"{type: array, items: {type: string, description: b}}", "{type: array, items: {type: string, description: c}}"},
			"in the docs of a type it holds"},
		"lists described apart": {[]string{"{type: array, items: {type: string}, description: a}",
			"{type: array, items: {type: string}, description: b}"}, "in the docs of a type it holds"},
		"members described apart": {[]string{"{type: object, properties: {m: {type: string, description: a}}}",
			"{type: object, properties: {m: {type: string, description: b}}}"}, "annotated apart"},
		"items titled apart": {[]string{"{type: array, items: {type: string, title: a}}",
			"{type: array, items: {type: string, title: b}}"}, "in the docs of a type it holds"},
	} {
		for _, order := range permutations(len(testCase.declarations)) {
			var entries strings.Builder
			for _, at := range order {
				entries.WriteString("        - {properties: {x: " + testCase.declarations[at] + "}}\n")
			}
			_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    M:\n      allOf:\n"+entries.String()))

			reported := map[string]int{}
			for _, diagnostic := range diags {
				reported[string(diagnostic.Provenance.Pointer)]++
				assert.Contains(t, diagnostic.Message, annotatedApart, "%s %v", name, order)
				assert.Contains(t, diagnostic.Message, testCase.held, "%s %v", name, order)
			}
			assert.Len(t, reported, len(testCase.declarations)-1, "%s %v: each copy not taken: %v", name, order, reported)
			for at, count := range reported {
				assert.Equal(t, 1, count, "%s %v: one report at %s", name, order, at)
			}
		}
	}
}

// fieldText is what property says, its type and the nodes that type names at
// any depth, and the nodes what it keeps verbatim names, encoded and joined,
// so a test reads whether a text the source wrote reached the field.
func fieldText(t *testing.T, doc *ir.Document, property ir.Property) string {
	t.Helper()
	raw, err := json.Marshal(property, json.Deterministic(true))
	require.NoError(t, err)
	out := []string{string(raw)}
	seen := map[ir.TypeID]bool{}
	for queue := []ir.TypeID{property.Type.Target}; len(queue) > 0 && len(seen) < 256; queue = queue[1:] {
		typeDef, held := doc.Types[queue[0]]
		if seen[queue[0]] || !held {
			continue
		}
		seen[queue[0]] = true
		raw, err := json.Marshal(typeDef, json.Deterministic(true))
		require.NoError(t, err)
		out = append(out, string(raw))
		queue = append(queue, slices.Collect(ir.TypeEdges(typeDef))...)
	}
	for _, entry := range property.Unmodeled {
		for _, target := range entry.Targets {
			raw, err := json.Marshal(doc.Types[target], json.Deterministic(true))
			require.NoError(t, err)
			out = append(out, string(raw))
		}
	}
	return strings.Join(out, "\n")
}
