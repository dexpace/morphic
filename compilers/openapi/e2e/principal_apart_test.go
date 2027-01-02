// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// apartCase is a schema whose inline allOf principal and position may both
// keep a keyword, at the type id its position lowers to: what the node holds
// under each plain key, under the principal's entry key where one is kept,
// and the pointer the principal's report is drawn at, "" for none.
type apartCase struct {
	name, schema string
	id           ir.TypeID
	plain        map[string]string
	entryKey     string
	entry        map[string]any
	reportedAt   jsontext.Pointer
}

// apartCases write a keyword both an inline principal and its position keep.
var apartCases = []apartCase{
	{"one keyword", "X1: {allOf: [{type: string, minimum: 1}], minimum: 2}", componentID("X1"),
		map[string]string{"minimum": "2"}, "openapi:allOf/0", map[string]any{"minimum": 1.0}, "/components/schemas/X1/allOf/0"},
	// A number as text holds its bounds verbatim, and the two conjuncts
	// intersect, so the node keeps the value they intersect in alone.
	{"a number as text", "X2: {allOf: [{type: string, format: double, minimum: 1}], minimum: 2}", componentID("X2"),
		map[string]string{"minimum": "2"}, "", nil, ""},
	{"two keywords", "X3: {allOf: [{type: string, minimum: 1, maximum: 5}], minimum: 2, maximum: 6}", componentID("X3"),
		map[string]string{"minimum": "2", "maximum": "6"}, "openapi:allOf/0", map[string]any{"minimum": 1.0, "maximum": 5.0},
		"/components/schemas/X3/allOf/0"},
	{"one of two keywords", "X4: {allOf: [{type: string, minimum: 1, maximum: 5}], minimum: 2}", componentID("X4"),
		map[string]string{"minimum": "2", "maximum": "5"}, "openapi:allOf/0", map[string]any{"minimum": 1.0}, "/components/schemas/X4/allOf/0"},
	{"another entry after", "X5: {allOf: [{type: string, minimum: 1}, {description: d}], minimum: 2}", componentID("X5"),
		map[string]string{"minimum": "2"}, "openapi:allOf/0", map[string]any{"minimum": 1.0}, "/components/schemas/X5/allOf/0"},
	{"another entry before", "X6: {allOf: [{description: d}, {type: string, minimum: 1}], minimum: 2}", componentID("X6"),
		map[string]string{"minimum": "2"}, "openapi:allOf/1", map[string]any{"minimum": 1.0}, "/components/schemas/X6/allOf/1"},
	{"a list", "X7: {allOf: [{type: array, items: {type: string}, minLength: 1}], minLength: 2}", componentID("X7"),
		map[string]string{"minLength": "2"}, "openapi:allOf/0", map[string]any{"minLength": 1.0}, "/components/schemas/X7/allOf/0"},
	{"alike", "X8: {allOf: [{type: string, minimum: 2}], minimum: 2}", componentID("X8"),
		map[string]string{"minimum": "2"}, "", nil, ""},
	{"a $ref principal", "X9: {allOf: [{$ref: '#/components/schemas/S'}], minimum: 2}", componentID("X9"),
		map[string]string{"minimum": "2"}, "", nil, ""},
	{"a property", "P: {type: object, properties: {p: {allOf: [{type: string, minimum: 1}], minimum: 2}}}",
		"type/anonymous/components/schemas/P/properties/p", map[string]string{"minimum": "2"}, "openapi:allOf/0",
		map[string]any{"minimum": 1.0}, "/components/schemas/P/properties/p/allOf/0"},
	{"an array's items", "I: {type: array, items: {allOf: [{type: string, minimum: 1}], minimum: 2}}",
		"type/anonymous/components/schemas/I/items", map[string]string{"minimum": "2"}, "openapi:allOf/0",
		map[string]any{"minimum": 1.0}, "/components/schemas/I/items/allOf/0"},
	// A draft's exclusive flag written false equals the keyword left out, so
	// the principal's false is no value colliding with the position's true.
	{"a draft's exclusive flag", "D: {$id: 'https://example.com/d', $schema: " + draft04 +
		", allOf: [{type: string, minimum: 1, exclusiveMinimum: false}], minimum: 2, exclusiveMinimum: true}", componentID("D"),
		map[string]string{"minimum": "2", "exclusiveMinimum": "true"}, "openapi:allOf/0",
		map[string]any{"minimum": 1.0}, "/components/schemas/D/allOf/0"},
}

// TestPrincipalApart_AKeywordThePrincipalAndThePositionKeepHoldsBoth pins a
// keyword an inline allOf principal and its position both keep verbatim, written
// otherwise, in both declaration orders: the plain key holds the position's,
// as the flat spelling's does, and the principal's is kept on the same node
// under its entry's key, holding those keywords alone, with one report at the
// entry. Written alike, or beside a $ref principal, whose target is its own
// node, it is kept once (docs/compilers/openapi.md#allof-inline-residue).
func TestPrincipalApart_AKeywordThePrincipalAndThePositionKeepHoldsBoth(t *testing.T) {
	t.Parallel()
	lines := make([]string, 0, 1+len(apartCases))
	lines = append(lines, "    S: {type: string, minimum: 1}")
	for _, tc := range apartCases {
		lines = append(lines, "    "+tc.schema)
	}
	reversed := slices.Clone(lines)
	slices.Reverse(reversed)
	for _, order := range [][]string{lines, reversed} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(strings.Join(order, "\n")+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		for _, tc := range apartCases {
			t.Run(tc.name, func(t *testing.T) {
				td := openapitest.RequireEntry(t, doc.Types, tc.id, "%s is a node", tc.id)
				held := td.Common().Unmodeled
				for key, want := range tc.plain {
					assert.Equal(t, want, string(openapitest.RequireEntry(t, held, "openapi:"+key).Value), "the plain key holds the position's %s", key)
				}
				var entries []string
				for key := range held {
					if strings.HasPrefix(key, "openapi:allOf/") {
						entries = append(entries, key)
					}
				}
				if tc.entryKey == "" {
					assert.Empty(t, entries, "nothing is kept under an entry")
				} else {
					assert.Equal(t, []string{tc.entryKey}, entries)
					var got map[string]any
					require.NoError(t, json.Unmarshal(held[tc.entryKey].Value, &got))
					assert.Equal(t, tc.entry, got, "the entry's key holds the principal's colliding keywords alone")
					assert.Equal(t, tc.reportedAt, held[tc.entryKey].Provenance.Pointer, "kept where the principal writes it")
				}
				var said []string
				for _, diagnostic := range diags {
					if diagnostic.Code != diag.DegradedConstruct || diagnostic.Provenance.Pointer != tc.reportedAt {
						continue
					}
					if strings.Contains(diagnostic.Message, "otherwise than this inline entry") {
						said = append(said, diagnostic.Message)
					}
					if _, listed, ok := strings.Cut(diagnostic.Message, "which has no home for "); ok {
						for key := range tc.entry {
							assert.NotContains(t, strings.Fields(strings.ReplaceAll(listed, ",", "")), key,
								"the principal's %s draws no second report", key)
						}
					}
				}
				want := 0
				if tc.reportedAt != "" {
					want = 1
				}
				assert.Len(t, said, want, "one report at the entry")
			})
		}
	}
}

// TestPrincipalApart_AnExclusiveFlagSettlesWithItsBound pins a boolean
// exclusive flag, at 3.0 and under draft 4, which modifies the bound beside
// it: the principal's true is kept with its own bound, apart from the outer
// bound, so the plain keys read alone state the position's inclusive bound,
// and the position's false says nothing, beside a principal or alone. Under
// which entry key the pair is kept is not pinned here.
func TestPrincipalApart_AnExclusiveFlagSettlesWithItsBound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, version, dialect, bound, flag string }{
		{"3.0 minimum", "3.0.3", "", "minimum", "exclusiveMinimum"},
		{"3.0 maximum", "3.0.3", "", "maximum", "exclusiveMaximum"},
		{"draft-04 minimum", "3.1.0", "http://json-schema.org/draft-04/schema#", "minimum", "exclusiveMinimum"},
		{"draft-04 maximum", "3.1.0", "http://json-schema.org/draft-04/schema#", "maximum", "exclusiveMaximum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, inDialect(admissionSpec(tc.version, "",
				"D: {allOf: [{type: string, "+tc.bound+": 1, "+tc.flag+": true}], "+tc.bound+": 2, "+tc.flag+": false}",
				"L: {type: string, "+tc.bound+": 2, "+tc.flag+": false}",
			), tc.dialect))
			openapitest.RequireNoErrorDiags(t, diags)
			held := typeByName(doc, "D").Common().Unmodeled
			assert.Equal(t, "2", string(openapitest.RequireEntry(t, held, "openapi:"+tc.bound).Value), "the plain key holds the outer bound")
			assert.NotContains(t, held, "openapi:"+tc.flag, "no flag beside the outer bound: the plain keys mean the inclusive 2")
			pairs := 0
			for key, entry := range held {
				var whole map[string]any
				if key == "openapi:"+tc.bound || json.Unmarshal(entry.Value, &whole) != nil {
					continue
				}
				assert.NotEqual(t, false, whole[tc.flag], "%s holds no false", key)
				if whole[tc.flag] == true {
					assert.Equal(t, 1.0, whole[tc.bound], "%s keeps the true with its own bound", key)
					pairs++
				}
			}
			assert.Equal(t, 1, pairs, "the principal's pair is kept once, whole: %v", held)
			lone := typeByName(doc, "L").Common().Unmodeled
			assert.NotContains(t, lone, "openapi:"+tc.flag, "a lone false says nothing")
			assert.Equal(t, "2", string(openapitest.RequireEntry(t, lone, "openapi:"+tc.bound).Value))
		})
	}
}

// TestPrincipalApart_AParameterSchemaHoldsBoth pins the rule at a parameter's
// schema, whose node represents the parameter.
func TestPrincipalApart_AParameterSchemaHoldsBoth(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths:\n  /a:\n    get:\n"+
		"      parameters:\n        - {name: q, in: query, schema: {allOf: [{type: string, minimum: 1}], minimum: 2}}\n"+
		"      responses: {'204': {description: ok}}\n")
	openapitest.RequireNoErrorDiags(t, diags)
	held := doc.Types["type/anonymous/paths/~1a/get/parameters/0/schema"].Common().Unmodeled
	assert.Equal(t, "2", string(openapitest.RequireEntry(t, held, "openapi:minimum").Value))
	assert.JSONEq(t, `{"minimum":1}`, string(openapitest.RequireEntry(t, held, "openapi:allOf/0").Value))
}

// TestPrincipalApart_AReportNamesTheEntryWhereACarrierKeepsIt pins the report
// of a principal's keyword kept under its entry's key where the position owns
// no node: the parameter keeps it beneath its schema's scope, so the report
// names the entry's path, which that key ends in, and no key the parameter
// lacks. The keyword is one no dialect defines, which folds nowhere, so the
// node's pending keeps settle the two conjuncts' values; a keyword that folds
// is compared by its conjuncts.
func TestPrincipalApart_AReportNamesTheEntryWhereACarrierKeepsIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths:\n  /a:\n    get:\n"+
		"      parameters:\n        - {name: q, in: query, schema: {allOf: [{type: integer, foo: a}], foo: b}}\n"+
		"      responses: {'204': {description: ok}}\n")
	openapitest.RequireNoErrorDiags(t, diags)
	raw, err := json.Marshal(doc, json.Deterministic(true))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"openapi:schema/allOf/0":`)
	assert.NotContains(t, string(raw), `"openapi:allOf/0":`)
	var said []string
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == "/paths/~1a/get/parameters/0/schema/allOf/0" {
			said = append(said, diagnostic.Message)
		}
	}
	require.Len(t, said, 1)
	assert.Contains(t, said[0], "under the key naming it, allOf/0,")
	assert.NotContains(t, said[0], "openapi:allOf/0")
}

// TestPrincipalApart_AKeptDiscriminatorResolvesItsMapping pins a principal's
// discriminator kept under its entry's key, apart from the position's or held
// in the whole entry, in both declaration orders: its mapping is resolved as a
// discriminator kept unread is, so a value naming no schema draws its one
// error at the mapping entry (docs/compilers/openapi.md#allof-inline-residue).
func TestPrincipalApart_AKeptDiscriminatorResolvesItsMapping(t *testing.T) {
	t.Parallel()
	lines := []string{
		"    Apart: {allOf: [{type: string, discriminator: {propertyName: a, mapping: {x: '#/components/schemas/Nope'}}}], " +
			"discriminator: {propertyName: b}}",
		"    Held: {allOf: [{type: string, x-k: 1, discriminator: {propertyName: a, mapping: {x: '#/components/schemas/Nope'}}}], " +
			"x-k: 2}",
	}
	reversed := slices.Clone(lines)
	slices.Reverse(reversed)
	for _, order := range [][]string{lines, reversed} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(strings.Join(order, "\n")+"\n"))
		for _, name := range []string{"Apart", "Held"} {
			held := doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)].Common().Unmodeled
			assert.Contains(t, string(openapitest.RequireEntry(t, held, "openapi:allOf/0").Value), "#/components/schemas/Nope", name)
			at := jsontext.Pointer("/components/schemas/" + name + "/allOf/0/discriminator/mapping/x")
			errs := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
				return diagnostic.Code != diag.UnresolvedRef || diagnostic.Provenance.Pointer != at
			})
			assert.Len(t, errs, 1, "%s: the mapping naming no schema is reported once at %s", name, at)
		}
	}
}
