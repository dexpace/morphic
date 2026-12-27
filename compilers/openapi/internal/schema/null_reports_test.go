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
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// TestNullableInference_WhyNamesTheUnionOrEntryTheNullIsBeside pins the
// reason a `nullable: true` read in gives (docs/compilers/openapi.md#nullable):
// beside a union none of whose branches admits null, the union by its
// keyword, never an allOf the schema does not write; and on an allOf entry
// whose own keywords admit null, the conjunct beside it that excludes null.
func TestNullableInference_WhyNamesTheUnionOrEntryTheNullIsBeside(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ p, at, why string }{
		{"{type: string, nullable: true, anyOf: [{type: string, minLength: 1}]}", "/nullable", "anyOf admits null in none"},
		{"{type: string, nullable: true, oneOf: [{type: string, minLength: 1}]}", "/nullable", "oneOf admits null in none"},
		{"{type: string, allOf: [{nullable: true, enum: [a, null]}]}", "/allOf/0/nullable", "another conjunct of this allOf excludes null"},
	} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.0.3", testCase.p, ""), false)
		assert.True(t, holderP(t, doc).Nullable, testCase.p)
		assert.NotEmpty(t, holderP(t, doc).Inferred, testCase.p)
		message := openapitest.DiagMessageAt(t, diags, diag.InferredNullable, ir.SeverityInfo, "/components/schemas/Holder/properties/p"+testCase.at)
		assert.Contains(t, message, testCase.why, testCase.p)
		if testCase.at == "/nullable" {
			assert.NotContains(t, message, "allOf", testCase.p)
		}
	}
}

// TestNullAlone_ALiftedBranchKeepsTheMembersItsTypeExcludes pins a union
// branch of a type of null alone beside an enum listing null and another
// value (docs/compilers/openapi.md#null-alone): the type decides, so the
// branch is the union's null, lifted onto the reference, and kept whole under
// its entry key at the union's position as degraded, the member it excludes
// reported where it is written, and the target keeping nothing of it.
func TestNullAlone_ALiftedBranchKeepsTheMembersItsTypeExcludes(t *testing.T) {
	t.Parallel()
	doc, diags := compileNullable(t, openapitest.HolderSpec("3.1.0", "{$ref: '#/components/schemas/P'}",
		"    X: {type: object, properties: {a: {type: string}}}\n"+
			"    P: {oneOf: [{$ref: '#/components/schemas/X'}, {type: 'null', enum: [null, a]}]}\n"), false)
	assert.True(t, holderP(t, doc).Nullable)
	alias, ok := typeByName(doc, "P").(*ir.Scalar)
	require.True(t, ok, "P collapses to its $ref")
	kept, ok := alias.Unmodeled["openapi:oneOf/1"]
	require.True(t, ok, "%+v", alias.Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
	assert.Contains(t, string(kept.Value), `"a"`)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/P/oneOf/1/enum/1"))
	assert.Empty(t, typeByName(doc, "X").Common().Unmodeled)
}

// TestNullAlone_AMemberNoValueHoldsIsNamedByItsText pins the report of an enum
// member beside a type of null alone that converts to no value: it names the
// member as written, and the enum, which no JSON holds, is reported as kept in
// no form at all.
func TestNullAlone_AMemberNoValueHoldsIsNamedByItsText(t *testing.T) {
	t.Parallel()
	_, diags := compileNullable(t, openapitest.ComponentSpec("    E: {type: 'null', enum: [null, .nan]}\n"), false)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/E/enum/1"),
		`enum member ".nan" is no value of the declared type null`)
	assert.True(t, openapitest.HasDiag(diags, diag.UnpreservableConstruct), "the enum no JSON holds: %+v", diags)
}

// TestNullAnswer_AnEmptyEnumBesideAReferenceSaysNoNullAlone pins that
// `enum: []` beside a $ref states no null of the idiom, a `nullable: true`
// beside it or not: it admits no value, so the position is the closed empty
// Enum keeping the $ref. Alone it admits no null; the nullable widens the
// reference, which the policy reports.
func TestNullAnswer_AnEmptyEnumBesideAReferenceSaysNoNullAlone(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		beside   string
		nullable bool
	}{{"enum: []", false}, {"nullable: true, enum: []", true}} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.1.0", "{$ref: '#/components/schemas/X', "+testCase.beside+"}",
			"    X: {type: object, properties: {a: {type: string}}}\n"), false)
		ref := holderP(t, doc)
		assert.Equal(t, testCase.nullable, ref.Nullable, testCase.beside)
		enum, ok := doc.Types[ref.Target].(*ir.Enum)
		require.True(t, ok, "%s: %T", testCase.beside, doc.Types[ref.Target])
		assert.Empty(t, enum.Members, testCase.beside)
		assert.Equal(t, testCase.nullable, len(withCode(diags, diag.InferredNullable)) == 1, testCase.beside)
	}
}

// TestNullableInference_AnEntryWritingPropertiesWidensTheAllOf pins that a
// `nullable: true` on any object of a conjunction holding no reference, an
// allOf entry writing properties among them, admits null for the whole of it,
// as the flat twin writing them in one object does, reported once at the
// keyword and kept nowhere.
func TestNullableInference_AnEntryWritingPropertiesWidensTheAllOf(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]string{
		"on an entry": "{type: object, allOf: [{nullable: true, properties: {x: {type: string}}}], oneOf: [{type: object, required: [x]}]}",
		"flat":        "{type: object, nullable: true, properties: {x: {type: string}}, oneOf: [{type: object, required: [x]}]}",
	} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.0.3", p, ""), false)
		ref := holderP(t, doc)
		assert.True(t, ref.Nullable, name)
		assert.NotEmpty(t, ref.Inferred, name)
		assert.NotContains(t, doc.Types[ref.Target].Common().Unmodeled, "openapi:nullable", name)
		assert.Len(t, withCode(diags, diag.InferredNullable), 1, name)
	}
}

// TestNullableInference_ANullableBesideAReferenceItWidensNothingIsReported pins
// the warning at a `nullable: true` the policy widens nothing by, beside a $ref
// and a union, structure, a second reference or a conjunct excluding null, an
// enum beside it in its own object among them, which it does not override: it
// admits no null there, and the warning names each conjunct keeping null out,
// by its path from the position, and the reference left without one; beside a
// reference the policy widens, and beside one admitting null, it says nothing
// of the kind.
func TestNullableInference_ANullableBesideAReferenceItWidensNothingIsReported(t *testing.T) {
	t.Parallel()
	const rest = "    X: {type: object, properties: {a: {type: string}}}\n    Y: {type: object}\n    N: {type: [object, 'null']}\n" +
		"    S: {type: string}\n"
	// An entry nested past the flattening depth is named by the allOf the
	// last conjunct read whole writes.
	deep := "{type: object}"
	for range schemaast.MaxFlattenDepth + 1 {
		deep = "{allOf: [" + deep + "]}"
	}
	capped := "allOf/1" + strings.Repeat("/allOf/0", schemaast.MaxFlattenDepth) + "/allOf"
	const own, entry = "a reference to this schema", "a reference to the schema writing this allOf"
	for _, testCase := range []struct {
		p, at, excluded, holder string
	}{
		{"{$ref: '#/components/schemas/X', nullable: true, oneOf: [{required: [a]}, {required: [b]}]}", "/nullable",
			"$ref (#/components/schemas/X) excludes", own},
		{"{$ref: '#/components/schemas/X', nullable: true, oneOf: [{type: string}, {type: integer}]}", "/nullable",
			"oneOf and $ref (#/components/schemas/X) exclude", own},
		{"{$ref: '#/components/schemas/X', nullable: true, properties: {b: {type: string}}}", "/nullable",
			"$ref (#/components/schemas/X) excludes", own},
		{"{allOf: [{$ref: '#/components/schemas/X'}, {$ref: '#/components/schemas/Y'}], nullable: true}", "/nullable",
			"allOf/0/$ref (#/components/schemas/X) and allOf/1/$ref (#/components/schemas/Y) exclude", own},
		{"{allOf: [{$ref: '#/components/schemas/X'}, {type: object}], nullable: true}", "/nullable",
			"allOf/0/$ref (#/components/schemas/X) and allOf/1/type exclude", own},
		{"{allOf: [{$ref: '#/components/schemas/X'}, {nullable: true, properties: {b: {}}}]}", "/allOf/1/nullable",
			"allOf/0/$ref (#/components/schemas/X) excludes", entry},
		{"{allOf: [{$ref: '#/components/schemas/X'}, {nullable: true, properties: {b: {}}}], type: object}", "/allOf/1/nullable",
			"type and allOf/0/$ref (#/components/schemas/X) exclude", entry},
		{"{$ref: '#/components/schemas/S', nullable: true, enum: [a]}", "/nullable",
			"enum and $ref (#/components/schemas/S) exclude", own},
		{"{$ref: '#/components/schemas/S', nullable: true, const: a, properties: {b: {}}}", "/nullable",
			"const and $ref (#/components/schemas/S) exclude", own},
		{"{allOf: [{$ref: '#/components/schemas/S'}, {nullable: true}], enum: [a]}", "/allOf/1/nullable",
			"enum and allOf/0/$ref (#/components/schemas/S) exclude", entry},
		{"{allOf: [{$ref: '#/components/schemas/X'}, " + deep + "], nullable: true}", "/nullable",
			"allOf/0/$ref (#/components/schemas/X) and " + capped + " exclude", own},
		{"{$ref: '#/components/schemas/X', nullable: true}", "/nullable", "", ""},
		{"{$ref: '#/components/schemas/N', nullable: true, properties: {b: {type: string}}}", "/nullable", "", ""},
	} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.1.0", testCase.p, rest), false)
		at := "/components/schemas/Holder/properties/p" + testCase.at
		assert.Equal(t, testCase.excluded != "", openapitest.HasDiagCodeAt(diags, diag.NullableNotApplied, at), testCase.p)
		if testCase.excluded != "" {
			assert.False(t, holderP(t, doc).Nullable, testCase.p)
			assert.Equal(t, "nullable: true makes nothing nullable here: "+testCase.excluded+" null, so "+testCase.holder+
				" is not nullable; the nullable-inference policy widens only a $ref written alone; "+
				"kept verbatim under Unmodeled — write type: [..., \"null\"] or anyOf with {type: \"null\"} instead",
				openapitest.DiagMessageAt(t, diags, diag.NullableNotApplied, ir.SeverityWarning, at), testCase.p)
			assert.True(t, unwidenedNullableKept(doc, at), "3.1 unwidened nullable stays in Unmodeled: %s", testCase.p)
		}
		_, offDiags := compileNullable(t, openapitest.HolderSpec("3.1.0", testCase.p, rest), true)
		assert.Empty(t, withCode(offDiags, diag.NullableNotApplied), "policy off: %s", testCase.p)
	}
	_, diags30 := compileNullable(t, openapitest.HolderSpec("3.0.3",
		"{allOf: [{$ref: '#/components/schemas/X'}, {type: object}], nullable: true}",
		"    X: {type: object, properties: {a: {type: string}}}\n"), false)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags30, diag.NullableNotApplied, ir.SeverityWarning,
		"/components/schemas/Holder/properties/p/nullable"), "make the referenced schema nullable instead")
}

// unwidenedNullableKept reports whether any node or property in doc carries
// openapi:nullable (out_of_scope) whose provenance pointer is at or its parent.
func unwidenedNullableKept(doc *ir.Document, at string) bool {
	check := func(unmodeled ir.Unmodeled) bool {
		entry, ok := unmodeled["openapi:nullable"]
		return ok && entry.Reason == ir.ReasonOutOfScope && string(entry.Value) == "true" && string(entry.Provenance.Pointer) == at
	}
	for _, typeDef := range doc.Types {
		if check(typeDef.Common().Unmodeled) {
			return true
		}
		if model, ok := typeDef.(*ir.Model); ok {
			for _, prop := range model.Properties {
				if check(prop.Unmodeled) {
					return true
				}
			}
		}
	}
	return false
}

// TestNullAnswer_WithThePolicyOffAValueSetOfNullBesideAReferenceDrawsOneReport
// pins the one report a value set of null alone draws with the policy off
// beside a $ref whose target admits no null: the conjuncts' sharing no value,
// at the schema, and none at the const or the member; an enum some of whose
// members are left draws its finding at the null, and a type beside the const
// excluding null draws its finding at the const.
func TestNullAnswer_WithThePolicyOffAValueSetOfNullBesideAReferenceDrawsOneReport(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ p, at string }{
		{"{$ref: '#/components/schemas/X', const: null}", ""},
		{"{$ref: '#/components/schemas/X', enum: [null]}", ""},
		{"{$ref: '#/components/schemas/S', enum: [a, null]}", "/enum/1"},
		{"{type: string, const: null}", "/const"},
	} {
		_, diags := compileNullable(t, openapitest.HolderSpec("3.1.0", testCase.p,
			"    X: {type: object, properties: {a: {type: string}}}\n    S: {type: string}\n"), true)
		warnings := withCode(diags, diag.UnsatisfiableSchema)
		require.Len(t, warnings, 1, "%s: %+v", testCase.p, warnings)
		assert.Equal(t, "/components/schemas/Holder/properties/p"+testCase.at, string(warnings[0].Provenance.Pointer), testCase.p)
	}
}

// TestNullableInference_OneOfAndAnyOfSharingAnInferredNullAreNotApart pins the
// report of a oneOf and an anyOf sharing only a null the nullable-inference
// policy reads in: under the policy they share it, so the union reading leaves
// the position that null alone, the one report naming the oneOf's dead string
// branch at its keyword, as every null-alone outcome names its dead branches,
// none the position, and the reference admits it, marked inferred; with the
// policy off they share nothing, and the report at the position remains.
func TestNullableInference_OneOfAndAnyOfSharingAnInferredNullAreNotApart(t *testing.T) {
	t.Parallel()
	src := openapitest.HolderSpec("3.1.0", "{$ref: '#/components/schemas/P1'}",
		"    P1: {oneOf: [{type: object, nullable: true, enum: [null]}, {type: string}], anyOf: [{type: 'null'}, {type: integer}]}\n")
	on, onDiags := compileNullable(t, src, false)
	assert.Equal(t, inferred(componentID("P1")), holderP(t, on))
	enum, ok := typeByName(on, "P1").(*ir.Enum)
	require.True(t, ok, "the pair leaves the policy's null alone; got %T", typeByName(on, "P1"))
	assert.Empty(t, enum.Members)
	reported := withCode(diagsUnder(onDiags, "/components/schemas/P1"), diag.UnsatisfiableSchema)
	require.Len(t, reported, 1)
	assert.Equal(t, "/components/schemas/P1/oneOf", string(reported[0].Provenance.Pointer))
	assert.Contains(t, reported[0].Message, "(oneOf/1: string)")
	off, offDiags := compileNullable(t, src, true)
	assert.False(t, holderP(t, off).Nullable)
	assert.True(t, openapitest.HasDiagCodeAt(offDiags, diag.UnsatisfiableSchema, "/components/schemas/P1"))
}
