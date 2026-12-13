// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// nullTypeEquivalent is the twin of conjuncts admitting null alone together, at
// a component and at a property, in a document of version 3.1.
const nullTypeEquivalent = `    S: {type: 'null'}
    H: {type: object, properties: {p: {type: 'null'}}}
`

// TestNullIntersection_ConjunctsSharingOnlyNullLowerAsTheirTwin holds conjuncts
// whose types share null alone, each spelling in every order, at a component
// and at a property: no Model composes and no report says they share no value,
// the IR is the one `{type: 'null'}` lowers to, and nothing is reported, as for
// the twin (docs/compilers/openapi.md#allof-refinement).
func TestNullIntersection_ConjunctsSharingOnlyNullLowerAsTheirTwin(t *testing.T) {
	t.Parallel()
	equivalent, equivalentDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", nullTypeEquivalent))
	for name, testCase := range map[string]struct{ version, schema string }{
		"3.1 entries":          {"3.1.0", "{allOf: [{type: [string, 'null']}, {type: [integer, 'null']}]}"},
		"3.1 entries reversed": {"3.1.0", "{allOf: [{type: [integer, 'null']}, {type: [string, 'null']}]}"},
		"3.0 entries":          {"3.0.3", "{allOf: [{type: string, nullable: true}, {type: integer, nullable: true}]}"},
		"3.0 entries reversed": {"3.0.3", "{allOf: [{type: integer, nullable: true}, {type: string, nullable: true}]}"},
		"beside":               {"3.1.0", "{type: [string, 'null'], allOf: [{type: [integer, 'null']}]}"},
		"beside after":         {"3.1.0", "{allOf: [{type: [integer, 'null']}], type: [string, 'null']}"},
		"three entries":        {"3.1.0", "{allOf: [{type: [string, 'null']}, {type: [integer, 'null', boolean]}, {type: [boolean, 'null']}]}"},
		"a null entry":         {"3.1.0", "{allOf: [{type: [string, 'null']}, {type: 'null'}]}"},
		"a null entry first":   {"3.1.0", "{allOf: [{type: 'null'}, {type: [string, 'null']}]}"},
		"a null entry beside":  {"3.1.0", "{type: [string, 'null'], allOf: [{type: 'null'}]}"},
		"a null type beside":   {"3.1.0", "{type: 'null', allOf: [{type: [string, 'null']}]}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer(testCase.version,
				"    S: "+testCase.schema+"\n    H: {type: object, properties: {p: "+testCase.schema+"}}\n"))
			assert.Empty(t, cmp.Diff(equivalent.Types, doc.Types), "the IR of the twin (-want +got)")
			assert.Equal(t, equivalentDiags, diags, "the twin's reports, which are none")
		})
	}
}

// TestNullIntersection_ARefSharingOnlyNullIsKept holds a $ref beside an entry,
// the two sharing null alone: the position is the null type, and the $ref, a
// use of no target there, is kept with the one info saying why, in either
// order.
func TestNullIntersection_ARefSharingOnlyNullIsKept(t *testing.T) {
	t.Parallel()
	for _, schema := range []string{
		"{allOf: [{$ref: '#/components/schemas/NS'}, {type: [integer, 'null']}]}",
		"{allOf: [{type: [integer, 'null']}, {$ref: '#/components/schemas/NS'}]}",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    NS: {type: [string, 'null']}\n    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		if !assert.True(t, ok, "%s: got %T", schema, typeByName(doc, "S")) {
			continue
		}
		assert.Equal(t, ir.PrimitiveAny, enum.ValueType, schema)
		assert.Equal(t, []string{"openapi:$ref"}, unmodeledKeys(enum.Unmodeled), schema)
		infos := 0
		for _, diagnostic := range diags {
			assert.NotEqual(t, ir.SeverityWarning, diagnostic.Severity, "%s: %s", schema, diagnostic.Message)
			if diagnostic.Code == diag.DegradedConstruct {
				infos++
				assert.Contains(t, diagnostic.Message, "admit null alone together", schema)
			}
		}
		assert.Equal(t, 1, infos, schema)
	}
}

// TestNullIntersection_A30NullEntryLowersAsItsTwin holds the 3.0 spelling of a
// conjunct admitting null alone, `enum: [null]` with `nullable: true`, beside
// a nullable string, in either order: the position is the Enum its twin is,
// typed by no conjunct (docs/compilers/openapi.md#null-alone).
func TestNullIntersection_A30NullEntryLowersAsItsTwin(t *testing.T) {
	t.Parallel()
	const null = "{enum: [null], nullable: true}"
	equivalent, _ := parseFull(t, openapitest.ComponentSpecVer("3.0.3", "    S: "+null+"\n"))
	want, ok := typeByName(equivalent, "S").(*ir.Enum)
	if !assert.True(t, ok, "got %T", typeByName(equivalent, "S")) {
		return
	}
	for _, schema := range []string{
		"{allOf: [{type: string, nullable: true}, " + null + "]}",
		"{allOf: [" + null + ", {type: string, nullable: true}]}",
	} {
		doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.0.3", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		if assert.True(t, ok, "%s: got %T", schema, typeByName(doc, "S")) {
			assert.Empty(t, cmp.Diff(want, enum), "%s (-want +got)", schema)
		}
	}
}
