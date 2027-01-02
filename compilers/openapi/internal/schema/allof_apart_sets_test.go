// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// keptNaming counts the entries of kept holding what keyword writes: under its
// own key, or inside an entry kept whole.
func keptNaming(kept ir.Unmodeled, keyword string) int {
	n := 0
	for key, entry := range kept {
		switch {
		case key == "openapi:"+keyword:
			n++
		case strings.HasPrefix(key, "openapi:allOf/") && strings.Contains(string(entry.Value), `"`+keyword+`"`):
			n++
		}
	}
	return n
}

// TestAllOf_AConstAndAnEnumSharingNoMemberAreTheClosedEmptyEnumInEverySpelling
// holds a const and an enum of integers sharing no member to the closed empty
// Enum of integers, keeping each set once, whether both are written on the
// position, the enum on an entry, or each on an entry of its own: the flat
// spelling lowers as the allOf spellings do, each drawing one warning.
func TestAllOf_AConstAndAnEnumSharingNoMemberAreTheClosedEmptyEnumInEverySpelling(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"flat":            "{type: integer, const: 1, enum: [2]}",
		"enum on entry":   "{type: integer, const: 1, allOf: [{enum: [2]}]}",
		"both on entries": "{allOf: [{type: integer, const: 1}, {enum: [2]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			enum, ok := typeByName(doc, "S").(*ir.Enum)
			require.True(t, ok, "the closed empty enum: got %T", typeByName(doc, "S"))
			assert.Empty(t, enum.Members)
			assert.True(t, enum.Closed)
			assert.Equal(t, ir.PrimitiveInteger, enum.ValueType)
			assert.Equal(t, 1, keptNaming(enum.Unmodeled, "const"), "the const is kept once: %v", enum.Unmodeled)
			assert.Equal(t, 1, keptNaming(enum.Unmodeled, "enum"), "the enum is kept once: %v", enum.Unmodeled)
			assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/S"), 1, "%+v", diags)
		})
	}
}

// TestAllOf_ListAndObjectValueSetsSharingNoMemberAreTheBottom holds value sets
// of lists or of objects sharing no member, which no Enum types: the bottom
// kinds sharing none give, a closed Model with no member keeping every set,
// with one warning at the position, beside the allOf or on entries alike.
func TestAllOf_ListAndObjectValueSetsSharingNoMemberAreTheBottom(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"two list sets":            "{allOf: [{enum: [[1]]}, {enum: [[2]]}]}",
		"two object sets":          "{allOf: [{enum: [{a: 1}]}, {enum: [{b: 2}]}]}",
		"an object set beside":     "{enum: [{a: 1}], allOf: [{enum: [{b: 2}]}]}",
		"two object consts":        "{allOf: [{const: {a: 1}}, {const: {b: 2}}]}",
		"a list const and an enum": "{allOf: [{const: [1]}, {enum: [[2]]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok, "the bottom: got %T", typeByName(doc, "S"))
			assert.Empty(t, model.Properties)
			assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode)
			assert.Equal(t, strings.Count(schema, "enum:")+strings.Count(schema, "const:"),
				keptNaming(model.Unmodeled, "enum")+keptNaming(model.Unmodeled, "const"), "every set is kept: %v", model.Unmodeled)
			assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/S"), 1, "%+v", diags)
		})
	}
}

// TestAllOf_MixedValueSetsSharingNoMemberAreTheBottom holds value sets each
// holding a string and a number and sharing no member, which no one value type
// holds: the bottom, a closed Model with no member keeping every set, with one
// warning at the position, the sets written inline or on $ref entries, a type
// list or a bound beside them.
func TestAllOf_MixedValueSetsSharingNoMemberAreTheBottom(t *testing.T) {
	t.Parallel()
	const (
		refE = "{$ref: '#/components/schemas/E'}"
		refF = "{$ref: '#/components/schemas/F'}"
	)
	refSets := []string{`"#/components/schemas/E"`, `"#/components/schemas/F"`}
	for name, testCase := range map[string]struct {
		schema string
		sets   []string // what each set is kept as, inside the JSON of the entry keeping it
	}{
		"two refs":       {"{allOf: [" + refE + ", " + refF + "]}", refSets},
		"a type beside":  {"{type: [string, number], allOf: [" + refE + ", " + refF + "]}", refSets},
		"a bound beside": {"{allOf: [" + refE + ", " + refF + ", {maxLength: 2}]}", refSets},
		"inline":         {"{allOf: [{enum: [a, 1]}, {enum: [b, 2]}]}", []string{`["a",1]`, `["b",2]`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
				"    E: {enum: [a, 1]}\n    F: {enum: [b, 2]}\n    S: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok, "the bottom: got %T", typeByName(doc, "S"))
			assert.Empty(t, model.Properties)
			assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode)
			for _, set := range testCase.sets {
				n := 0
				for _, entry := range model.Unmodeled {
					if strings.Contains(string(entry.Value), set) {
						n++
					}
				}
				assert.Equal(t, 1, n, "%s is kept once: %v", set, model.Unmodeled)
			}
			assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/S"), 1, "%+v", diags)
		})
	}
}

// TestDynamicRef_OneNamingNothingIsKeptUnderItsOwnKeyword holds a $dynamicRef
// that resolves to no schema, beside the position's keywords or on an allOf
// entry: the position lowers as without it, keeping it verbatim under
// openapi:$dynamicRef, the keyword written, never under openapi:$ref, beside
// its one unresolved-reference error. A $recursiveRef no schema answers is kept
// under openapi:$recursiveRef alike.
func TestDynamicRef_OneNamingNothingIsKeptUnderItsOwnKeyword(t *testing.T) {
	t.Parallel()
	const draft201909 = "$schema: 'https://json-schema.org/draft/2019-09/schema', "
	for name, testCase := range map[string]struct{ schema, keyword, value string }{
		"a pointer beside a bound":     {"{$dynamicRef: '#/components/schemas/Ghost', minLength: 2}", "$dynamicRef", "#/components/schemas/Ghost"},
		"a pointer on an entry":        {"{allOf: [{$dynamicRef: '#/components/schemas/Ghost'}], minLength: 2}", "$dynamicRef", "#/components/schemas/Ghost"},
		"a pointer beside an object":   {"{allOf: [{$dynamicRef: '#/components/schemas/Ghost'}, {type: object, properties: {b: {type: string}}}]}", "$dynamicRef", "#/components/schemas/Ghost"},
		"an anchor beside a type":      {"{$dynamicRef: '#nowhere', type: string, minLength: 2}", "$dynamicRef", "#nowhere"},
		"a recursive root":             {"{" + draft201909 + "$recursiveRef: '#', minLength: 2}", "$recursiveRef", "#"},
		"a recursive root on an entry": {"{" + draft201909 + "allOf: [{$recursiveRef: '#'}], minLength: 2}", "$recursiveRef", "#"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+testCase.schema+"\n"))
			kept := typeByName(doc, "S").Common().Unmodeled
			require.Contains(t, kept, "openapi:"+testCase.keyword, "%v", kept)
			assert.Equal(t, ir.ReasonDegradedLowering, kept["openapi:"+testCase.keyword].Reason)
			assert.JSONEq(t, `"`+testCase.value+`"`, string(kept["openapi:"+testCase.keyword].Value))
			assert.NotContains(t, kept, "openapi:$ref", "the keyword written is kept, not another")
			if testCase.keyword == "$dynamicRef" {
				assert.Len(t, withCode(diags, diag.UnresolvedRef), 1, "%+v", diags)
			}
		})
	}
}
