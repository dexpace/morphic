// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestKeeping_AValueNoJSONHoldsIsRefusedWhereItIsWritten holds the keepings of
// a construct no field holds to the pairing GitHub #144 asks for, with a value
// no JSON holds under a key no dialect defines, since an extension's is left
// out instead: the construct is refused where it is written, and of the claims
// its twin without that value draws, the one for the construct alone is
// missing.
func TestKeeping_AValueNoJSONHoldsIsRefusedWhereItIsWritten(t *testing.T) {
	t.Parallel()
	const bad = ", foo: " + unpreservableValue
	for name, testCase := range map[string]struct{ spec, bad, at string }{
		"a union kept beside the one lowered": {openapitest.ComponentSpec(
			"    S: {oneOf: [{type: string}, {type: integer}], anyOf: [{type: number" + bad + "}]}\n"), bad, "/components/schemas/S/anyOf"},
		"a branch the variant model does not compose": {openapitest.ComponentSpec(
			"    A: {type: object, properties: {a: {type: string}}}\n" +
				"    Combo: {type: object, properties: {kind: {type: string}}, " +
				"oneOf: [{$ref: '#/components/schemas/A'}, {anyOf: [{type: object}, {type: string}]" + bad + "}]}\n"),
			bad, "/components/schemas/Combo/oneOf/1"},
		"a discriminator kept whole beside its union": {openapitest.ComponentSpec(cat + dog +
			"    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" +
			"          properties: {name: {type: string}}\n" +
			"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}" + bad + "}\n" +
			"          oneOf: [{required: [kind]}, {required: [x]}]\n"), bad, anonymousPetPointer + "/discriminator"},
		"an entry's union": {openapitest.ComponentSpecVer("3.1.0", "    T: {type: string}\n"+
			"    S: {allOf: [{$ref: '#/components/schemas/T'}, {enum: [a, b], oneOf: [{type: string, pattern: '^a'"+bad+"}, {type: integer}]}]}\n"),
			bad, "/components/schemas/S/allOf/1/oneOf"},
		"a discriminator beside a union's own": {openapitest.ComponentSpecVer("3.1.0",
			"    Tag: {allOf: [{oneOf: [{type: string}, {type: integer}], discriminator: {propertyName: a}}], "+
				"discriminator: {propertyName: b, mapping: {x: "+unpreservableValue+"}}}\n"),
			", mapping: {x: " + unpreservableValue + "}", "/components/schemas/Tag/discriminator"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, 1, strings.Count(testCase.spec, testCase.bad), "the value is written once")
			_, diags := parseFull(t, testCase.spec)
			_, equivalentDiags := parseFull(t, strings.ReplaceAll(testCase.spec, testCase.bad, ""))

			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, testCase.at), "refused where written: %+v", diags)
			keptMessages, twinKeptMessages := openapitest.MessagesSayingKept(diags), openapitest.MessagesSayingKept(equivalentDiags)
			for _, keptMessage := range keptMessages {
				assert.Contains(t, twinKeptMessages, keptMessage, "what is reported kept is reported kept of the twin too")
			}
			assert.Len(t, keptMessages, len(twinKeptMessages)-1, "the twin's kept report for the construct is the one not drawn: %v", twinKeptMessages)
		})
	}
}

// TestKeeping_ABooleanFlagIsKeptWithItsBound holds the text bounds an inline
// principal carrying a number as text keeps, at 3.0, beside a bound the
// position writes otherwise: a boolean exclusive flag is one writing with its
// bound, intersecting the position's in no one value, so kept with it under the
// entry's key, though the position writes no flag. A flag no JSON holds is
// refused where written, its bound intersecting the position's, as bounds the
// position and another entry write do; a plain string keeps those apart,
// reported as written by both.
func TestKeeping_ABooleanFlagIsKeptWithItsBound(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3",
		"    S: {allOf: [{type: string, format: int64, minimum: 1, exclusiveMinimum: true, maximum: 9, exclusiveMaximum: true}], minimum: 2, maximum: 10}\n"+
			"    N: {allOf: [{type: string, format: int64, minimum: 1, exclusiveMinimum: "+unpreservableValue+"}], minimum: 2}\n"+
			"    T: {allOf: [{type: string, format: int64, minimum: 1, maximum: 9}, {maximum: 8}], minimum: 2}\n"+
			"    P: {allOf: [{type: string, minimum: 1, maximum: 9}, {maximum: 8}], minimum: 2}\n"))
	assert.Equal(t, map[string]string{
		"openapi:allOf/0": `{"exclusiveMaximum":true,"exclusiveMinimum":true,"maximum":9,"minimum":1} [unimplemented]`,
		"openapi:minimum": "2 [unimplemented]",
		"openapi:maximum": "10 [unimplemented]",
	}, keptOn(t, doc, "S"))
	assert.Equal(t, map[string]string{"openapi:minimum": "2 [unimplemented]"}, keptOn(t, doc, "N"))
	assert.Equal(t, map[string]string{"openapi:minimum": "2 [unimplemented]", "openapi:maximum": "8 [unimplemented]"}, keptOn(t, doc, "T"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, "/components/schemas/N/allOf/0/exclusiveMinimum"))
	apart := reportsAt(diags, "/components/schemas/S/allOf/0")
	require.Len(t, apart, 1)
	assert.Contains(t, apart[0], "the keywords beside this allOf write exclusiveMaximum, exclusiveMinimum, maximum, minimum otherwise")
	assert.NotContains(t, apart[0], "other entries", "the allOf has no other entry")
	assert.Empty(t, reportsAt(diags, "/components/schemas/T/allOf/0"), "the conjuncts intersect, so nothing is kept apart")
	both := reportsAt(diags, "/components/schemas/P/allOf/0")
	require.Len(t, both, 1)
	assert.Contains(t, both[0], "the keywords beside this allOf and its other entries write maximum, minimum otherwise")
}

// TestKeeping_AnEnumAConstPassesOverIsKeptAsWrittenAlone holds an enum an
// inline entry writes beside its const, which its own choice passes over: an
// entry no principal is keeps it as the same schema written alone does, under
// its plain key with that one report, whatever the value set beside it says;
// and the position's own enum beside a value set principal writing its const
// is kept as it writes it, the principal's apart.
func TestKeeping_AnEnumAConstPassesOverIsKeptAsWrittenAlone(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Alone: {type: string, const: a, enum: [a, b]}\n"+
			"    Entry: {allOf: [{type: string}, {const: a, enum: [a, b]}], const: a}\n"+
			"    Beside: {allOf: [{enum: [a, b], const: a}], enum: [a, b]}\n"))
	alone := reportsAt(diags, "/components/schemas/Alone")
	require.Len(t, alone, 1)
	assert.Equal(t, map[string]string{"openapi:enum": `["a","b"] [degraded_lowering]`}, keptOn(t, doc, "Entry"))
	assert.Equal(t, alone, reportsAt(diags, "/components/schemas/Entry/allOf/1"), "reported as written alone")
	assert.Equal(t, map[string]string{"openapi:enum": `["a","b"] [degraded_lowering]`}, keptOn(t, doc, "Beside"))
	assert.Equal(t, alone, reportsAt(diags, "/components/schemas/Beside"), "the position's enum is reported as written alone")
	assert.True(t, slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Provenance.Pointer == "/components/schemas/Beside/allOf/0" && diagnostic.Message == alone[0]
	}), "and so is the principal's, which its own choice passes over")
}
