// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// widenedSpellings writes K, the keywords stating a null, beside one $ref to T
// in each spelling of one conjunction: flat, beside an allOf of the $ref, on an
// entry beside it, and on an entry beside the $ref itself.
func widenedSpellings(keywords string) map[string]string {
	return map[string]string{
		"flat":            "{" + refTo("T") + ", " + keywords + "}",
		"beside an allOf": "{allOf: [" + capRef("T") + "], " + keywords + "}",
		"on an entry":     "{allOf: [" + capRef("T") + ", {" + keywords + "}]}",
		"under the $ref":  "{" + refTo("T") + ", allOf: [{" + keywords + "}]}",
	}
}

// widenedHolder writes, at version, the object T and Holder, whose properties
// are the spellings by name.
func widenedHolder(version string, spellings map[string]string) string {
	var b strings.Builder
	b.WriteString("    T: {type: object, properties: {a: {type: string}}}\n" +
		"    U: {type: object, properties: {u: {type: string}}}\n    Holder:\n      type: object\n      properties:\n")
	for name, spelling := range spellings {
		b.WriteString("        " + strings.ReplaceAll(name, " ", "_") + ": " + spelling + "\n")
	}
	return openapitest.ComponentSpecVer(version, b.String())
}

// widenedNulls compiles spellings at version, policy on, and returns what
// each property's reference says of null, by spelling.
func widenedNulls(t *testing.T, version string, spellings map[string]string) (map[string]refNull, []ir.Diagnostic) {
	t.Helper()
	doc, diags := compileNullableVerified(t, widenedHolder(version, spellings), false)
	out := map[string]refNull{}
	properties := holderProperties(t, doc)
	for name := range spellings {
		property, ok := properties[strings.ReplaceAll(name, " ", "_")]
		require.True(t, ok, name)
		out[name] = nullOf(property.Type)
	}
	return out, diags
}

// TestNullVerdict_ThePolicyWidensAReferenceAlikeInEverySpelling pins GitHub
// #2109's decision: the nullable-inference policy widens the one reference of
// a conjunction to "or null" where `nullable: true` or a value keyword admitting
// null states it, whichever object of the conjunction writes it, so the four
// spellings of one conjunction lower alike, notes, extensions, use-bound
// keywords and bounds beside it stopping nothing, each null read in reported.
// What states the null is said by the reference, kept nowhere.
func TestNullVerdict_ThePolicyWidensAReferenceAlikeInEverySpelling(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ version, keywords string }{
		{"3.1.0", "type: [object, 'null']"},
		{"3.1.0", "type: [object, 'null'], description: d, x-e: 1, readOnly: true, minProperties: 1"},
		{"3.0.3", "type: object, nullable: true"},
		{"3.1.0", "type: 'null'"},
		{"3.1.0", "const: null"},
		{"3.1.0", "enum: [null]"},
	} {
		t.Run(tc.version+" "+tc.keywords, func(t *testing.T) {
			t.Parallel()
			spellings := widenedSpellings(tc.keywords)
			doc, diags := compileNullableVerified(t, widenedHolder(tc.version, spellings), false)
			properties := holderProperties(t, doc)
			for spelling := range spellings {
				property, ok := properties[strings.ReplaceAll(spelling, " ", "_")]
				require.True(t, ok, spelling)
				assert.Equal(t, inferredNull, nullOf(property.Type), spelling)
				assert.Empty(t, property.Unmodeled, "%s: the reference says the null", spelling)
			}
			assert.Len(t, openapitest.PointersOf(diags, diag.InferredNullable), len(spellings), "one info per spelling read in")
		})
	}
}

// TestNullVerdict_AValueKeywordOfNullAloneBesideAReferenceIsTheNullableReference
// pins the idiom in each of its spellings: `type: 'null'`, `const: null` and
// `enum: [null]` beside a $ref, flat or beside an allOf of it, are each the
// nullable reference to its target, marked inferred, the keyword consumed.
func TestNullVerdict_AValueKeywordOfNullAloneBesideAReferenceIsTheNullableReference(t *testing.T) {
	t.Parallel()
	spellings := map[string]string{}
	for _, keyword := range []string{"type: 'null'", "const: null", "enum: [null]"} {
		name := strings.TrimSuffix(strings.Fields(keyword)[0], ":")
		spellings["flat "+name] = "{" + refTo("T") + ", " + keyword + "}"
		spellings["beside an allOf "+name] = "{allOf: [" + capRef("T") + "], " + keyword + "}"
	}
	doc, diags := compileNullableVerified(t, widenedHolder("3.1.0", spellings), false)
	properties := holderProperties(t, doc)
	for name := range spellings {
		property := properties[strings.ReplaceAll(name, " ", "_")]
		assert.Equal(t, inferred(componentID("T")), property.Type, "%s is the nullable reference to T", name)
		assert.Empty(t, property.Unmodeled, "%s: the keyword is consumed", name)
	}
	assert.False(t, openapitest.HasDiag(diags, diag.UnsatisfiableSchema), "the idiom is satisfiable under the policy")
	assert.Len(t, openapitest.PointersOf(diags, diag.InferredNullable), len(spellings), "one info per spelling read in")
}

// TestNullVerdict_WithThePolicyOffANullAloneBesideAReferenceIsWhatItWrites pins
// the idiom with the policy off, where it is no reading and each form falls
// under the rule of what it writes, T admitting no null: a const or enum of
// null is the closed Enum with no member keeping the $ref, behind a reference
// that is not nullable, and a type of null alone is a closed Model with no
// member keeping each conjunct; each draws one unsatisfiable-schema warning.
func TestNullVerdict_WithThePolicyOffANullAloneBesideAReferenceIsWhatItWrites(t *testing.T) {
	t.Parallel()
	spellings := map[string]string{
		"const": "{" + refTo("T") + ", const: null}",
		"enum":  "{" + refTo("T") + ", enum: [null]}",
		"type":  "{" + refTo("T") + ", type: 'null'}",
	}
	doc, diags := compileNullableVerified(t, widenedHolder("3.1.0", spellings), true)
	properties := holderProperties(t, doc)
	for _, name := range []string{"const", "enum"} {
		typeRef := properties[name].Type
		assert.False(t, typeRef.Nullable, name)
		enum, ok := doc.Types[typeRef.Target].(*ir.Enum)
		require.True(t, ok, "%s lowers to an Enum", name)
		assert.True(t, enum.Closed, name)
		assert.Empty(t, enum.Members, name)
		assert.Contains(t, enum.Unmodeled, "openapi:$ref", name)
	}
	typed := properties["type"].Type
	assert.False(t, typed.Nullable)
	model, ok := doc.Types[typed.Target].(*ir.Model)
	require.True(t, ok, "a type of null beside an object is the bottom Model")
	assert.NotEqual(t, componentID("T"), typed.Target)
	assert.Empty(t, model.Properties)
	assert.Nil(t, model.Base)
	for _, name := range []string{"const", "enum", "type"} {
		pointer := jsontext.Pointer("/components/schemas/Holder/properties/" + name)
		count := 0
		for _, finding := range byCode(diags, diag.UnsatisfiableSchema) {
			if strings.HasPrefix(string(finding.Provenance.Pointer), string(pointer)) {
				count++
			}
		}
		assert.Equal(t, 1, count, "%s draws one finding", name)
	}
	assert.Empty(t, openapitest.PointersOf(diags, diag.InferredNullable))
}

// TestNullVerdict_ThePolicyWidensNothingBesideAUnionOrStructure pins where the
// policy does not widen, the null then conjoined as JSON Schema conjoins it:
// beside a union, which conjoins (GitHub #2109's two spellings among them,
// alike), beside a conjunct writing properties, the position's own among
// them, and where the conjunction holds two references. None is reported as
// read in.
func TestNullVerdict_ThePolicyWidensNothingBesideAUnionOrStructure(t *testing.T) {
	t.Parallel()
	const union = "anyOf: [{type: object, properties: {y: {type: string}}}, {type: 'null'}]"
	const pair = "oneOf: [{type: object, properties: {x: {type: string}}}, {type: 'null'}], anyOf: [{type: object}, {type: 'null'}]"
	spellings := map[string]string{
		"union flat":                     "{" + refTo("T") + ", " + union + "}",
		"union beside an allOf":          "{allOf: [" + capRef("T") + "], " + union + "}",
		"pair flat":                      "{" + refTo("T") + ", " + pair + "}",
		"pair beside an allOf":           "{allOf: [" + capRef("T") + "], " + pair + "}",
		"type beside a union":            "{" + refTo("T") + ", type: [object, 'null'], oneOf: [{required: [a]}, {required: [b]}]}",
		"type beside properties":         "{allOf: [" + capRef("T") + ", {properties: {z: {type: string}}}], type: [object, 'null']}",
		"two references":                 "{allOf: [" + capRef("T") + ", " + capRef("U") + "], type: [object, 'null']}",
		"type beside its own properties": "{" + refTo("T") + ", type: [object, 'null'], properties: {z: {type: string}}}",
	}
	nulls, diags := widenedNulls(t, "3.1.0", spellings)
	for spelling, null := range nulls {
		assert.Equal(t, refNull{}, null, spelling)
	}
	assert.Empty(t, openapitest.PointersOf(diags, diag.InferredNullable), "nothing is read in")
}

// TestNullVerdict_ANullableBesideAReferenceAndAUnionIsNotWidened pins that, at
// 3.0, `nullable: true` beside a $ref and a union none of whose branches admits
// null widens nothing: the union is a conjunct rejecting null, so the
// reference admits none, under either policy, and no null is read in.
func TestNullVerdict_ANullableBesideAReferenceAndAUnionIsNotWidened(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{type: object, required: [a]}, {type: object, required: [b]}]"
	spellings := map[string]string{
		"flat":            "{" + refTo("T") + ", nullable: true, " + union + "}",
		"beside an allOf": "{allOf: [" + capRef("T") + "], nullable: true, " + union + "}",
	}
	for _, off := range []bool{false, true} {
		doc, diags := compileNullableVerified(t, widenedHolder("3.0.3", spellings), off)
		properties := holderProperties(t, doc)
		for name := range spellings {
			assert.Equal(t, refNull{}, nullOf(properties[strings.ReplaceAll(name, " ", "_")].Type), "policy off %t: %s", off, name)
		}
		assert.Empty(t, openapitest.PointersOf(diags, diag.InferredNullable), "policy off %t: nothing is read in", off)
	}
}
