// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// numberTextPrincipals carry a number as text: a string of a numeric format,
// alone and as a type list's variant.
var numberTextPrincipals = []string{"type: string, format: double", "type: [string, boolean], format: int64"}

// textBounds are the value bounds a number carried as text holds none of,
// each a printf format of its value, unique to the schema writing it.
var textBounds = map[string]string{
	"minimum": "minimum: %d", "maximum": "maximum: %d", "exclusiveMinimum": "exclusiveMinimum: %d",
	"exclusiveMaximum": "exclusiveMaximum: %d", "multipleOf": "multipleOf: %d", "minLength": "minLength: %d",
	"maxLength": "maxLength: %d", "pattern": "pattern: '^c%d$'", "minProperties": "minProperties: %d",
	"maxProperties": "maxProperties: %d",
}

// textSpellings write a bound beside a principal: beside its allOf, on
// another entry after it and before it, on its own entry, and flat.
var textSpellings = map[string]func(p, b string) string{
	"beside":      func(p, b string) string { return "{allOf: [{" + p + "}], " + b + "}" },
	"entry":       func(p, b string) string { return "{allOf: [{" + p + "}, {" + b + "}]}" },
	"entry first": func(p, b string) string { return "{allOf: [{" + b + "}, {" + p + "}]}" },
	"own":         func(p, b string) string { return "{allOf: [{" + p + ", " + b + "}, {description: d}]}" },
	"flat":        func(p, b string) string { return "{" + p + ", " + b + "}" },
}

// textCell is one schema of the grid and the bound it writes.
type textCell struct {
	component, keyword, value, spelling string
	principal                           int
	property                            bool
}

// TestNumberText_ABoundBesideAPrincipalIsKeptAsFlat pins each value bound
// written beside an allOf principal carrying a number as text, on another entry
// in either order or on the principal's own entry, at a component and a
// property, in both declaration orders: kept once, under unimplemented with the
// number-as-text info, on the node the flat spelling keeps it on, a type list's
// text variant wherever one conjunct alone writes it, as its node reads the
// list's conjuncts (docs/compilers/openapi.md#string-formats).
func TestNumberText_ABoundBesideAPrincipalIsKeptAsFlat(t *testing.T) {
	t.Parallel()
	n := len(numberTextPrincipals) * len(textBounds) * len(textSpellings) * 2
	cells, lines := make([]textCell, 0, n), make([]string, 0, n)
	for i, p := range numberTextPrincipals {
		for _, keyword := range slices.Sorted(maps.Keys(textBounds)) {
			for _, spelling := range slices.Sorted(maps.Keys(textSpellings)) {
				for _, property := range []bool{false, true} {
					value := len(cells) + 3
					name := fmt.Sprintf("T%d%s%s%t", i, keyword, strings.ReplaceAll(spelling, " ", ""), property)
					schema := textSpellings[spelling](p, fmt.Sprintf(textBounds[keyword], value))
					if property {
						schema = "{type: object, properties: {p: " + schema + "}}"
					}
					cells = append(cells, textCell{component: name, keyword: keyword, value: fmt.Sprint(value),
						spelling: spelling, principal: i, property: property})
					lines = append(lines, "    "+name+": "+schema)
				}
			}
		}
	}
	reversed := slices.Clone(lines)
	slices.Reverse(reversed)
	forward, backward := textBoundsKept(t, lines, cells), textBoundsKept(t, reversed, cells)
	for _, cell := range cells {
		if cell.spelling == "flat" {
			continue
		}
		name := fmt.Sprintf("%s %s %s%s", numberTextPrincipals[cell.principal], cell.keyword, cell.spelling,
			map[bool]string{true: " at a property"}[cell.property])
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := forward[cell.component]
			assert.Equal(t, got, backward[cell.component], "the declaration order decides nothing")
			flat := forward[strings.Replace(cell.component, strings.ReplaceAll(cell.spelling, " ", ""), "flat", 1)]
			require.Len(t, flat.kept, 1, "the flat spelling keeps it once")
			assert.True(t, flat.reported, "and reports it under openapi/unmodeled-construct")
			assert.Equal(t, flat, got, "kept and reported as the flat spelling is")
		})
	}
}

// keptText is where a cell's bound is kept, by the node holding it below the
// cell and its reason, and whether the number-as-text info names it.
type keptText struct {
	kept     []string
	reported bool
}

// textBoundsKept compiles the schemas lines declares, in their order, and
// returns where each cell's bound is kept.
func textBoundsKept(t *testing.T, lines []string, cells []textCell) map[string]keptText {
	t.Helper()
	doc, diags := parseFull(t, openapitest.ComponentSpec(strings.Join(lines, "\n")+"\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	sites := unmodeledSites(doc)
	out := make(map[string]keptText, len(cells))
	for _, cell := range cells {
		var keptTextValue keptText
		want := cell.value
		if cell.keyword == "pattern" {
			want = `"^c` + cell.value + `$"`
		}
		for _, site := range sites {
			if site.key == "openapi:"+cell.keyword && string(site.entry.Value) == want {
				keptTextValue.kept = append(keptTextValue.kept, strings.ReplaceAll(site.path, cell.component, "X")+" "+string(site.entry.Reason))
			}
		}
		for _, diagnostic := range diags {
			if diagnostic.Code == diag.UnmodeledConstruct && strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"+cell.component+"/") &&
				strings.HasPrefix(diagnostic.Message, cell.keyword+" bounds no number written as text") {
				keptTextValue.reported = true
			}
		}
		out[cell.component] = keptTextValue
	}
	return out
}

// TestNumberText_TwoConjunctsOfABoundIntersect pins a bound two conjuncts write
// apart from the principal carrying a number as text, beside the allOf and on
// an entry, on two entries, on the principal and an entry, on a type list's own
// entry and the position, and on a position's own string and its entry: the
// conjuncts intersect as any bound's do, and the node keeps the value they
// intersect in once, the writing it replaces nowhere.
func TestNumberText_TwoConjunctsOfABoundIntersect(t *testing.T) {
	t.Parallel()
	const text = "type: string, format: double"
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    E: {allOf: [{"+text+", minimum: 11}, {minimum: 12}]}\n"+
			"    T: {allOf: [{"+text+"}, {minimum: 21}, {minimum: 22}]}\n"+
			"    B: {allOf: [{"+text+"}, {minimum: 31}], minimum: 32}\n"+
			"    L: {allOf: [{type: [string, boolean], format: int64, minimum: 41}], minimum: 42}\n"+
			"    O: {"+text+", minimum: 51, allOf: [{minimum: 52}]}\n"+
			"    M: {allOf: [{"+text+", maximum: 69}, {maximum: 61}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	sites := unmodeledSites(doc)
	for want, times := range map[string]int{
		"11": 0, "12": 1, "21": 0, "22": 1, "31": 0, "32": 1, "41": 0, "42": 1, "51": 0, "52": 1, "69": 0, "61": 1,
	} {
		var held int
		for _, site := range sites {
			if strings.Contains(string(site.entry.Value), "imum\":"+want) || string(site.entry.Value) == want {
				held++
			}
		}
		assert.Equal(t, times, held, "the bound %s is kept %d times", want, times)
	}
	for _, name := range []string{"E", "T", "B", "O", "M"} {
		for _, diagnostic := range diags {
			if strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"+name+"/") {
				assert.NotContains(t, diagnostic.Message, "keeps otherwise", "%s: no writer is kept apart", name)
			}
		}
	}
}

// TestNumberText_TwoConjunctsIntersectingInAValueNoneWritesKeepIt pins two
// steps on a number as text, whose common multiple neither writes: the node
// keeps that multiple, its report naming it, on a string principal, a
// position's own string and a type list's variant; and two patterns, which
// intersect in no value, kept on their entries with the report that the
// conjuncts disagree.
func TestNumberText_TwoConjunctsIntersectingInAValueNoneWritesKeepIt(t *testing.T) {
	t.Parallel()
	const text = "type: string, format: double"
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    S: {allOf: [{"+text+"}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
			"    O: {"+text+", multipleOf: 2, allOf: [{multipleOf: 3}]}\n"+
			"    L: {allOf: [{type: [string, boolean], format: int64}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
			"    P: {allOf: [{"+text+"}, {pattern: a}, {pattern: b}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, node := range map[string]ir.TypeID{
		"S": componentID("S"), "O": componentID("O"), "L": "type/anonymous/components/schemas/L/type/0",
	} {
		td := openapitest.RequireEntry(t, doc.Types, node, name)
		kept := td.Common().Unmodeled
		assert.Equal(t, "6", string(openapitest.RequireEntry(t, kept, "openapi:multipleOf").Value), "%s keeps the multiple", name)
		assert.Equal(t, ir.ReasonUnimplemented, kept["openapi:multipleOf"].Reason, name)
		assert.Len(t, kept, 1, "%s keeps no conjunct apart", name)
		message := openapitest.DiagMessageAt(t, diags, diag.UnmodeledConstruct, ir.SeverityInfo, string(kept["openapi:multipleOf"].Provenance.Pointer))
		assert.Contains(t, message, "intersect in 6", name)
	}
	pattern := typeByName(doc, "P")
	require.NotNil(t, pattern)
	assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:allOf/1": ir.ReasonUnimplemented, "openapi:allOf/2": ir.ReasonUnimplemented}, keptOn(pattern))
	for _, at := range []string{"/components/schemas/P/allOf/1", "/components/schemas/P/allOf/2"} {
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), "disagree", at)
	}
}
