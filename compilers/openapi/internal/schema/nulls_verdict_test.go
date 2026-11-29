// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestNullableInference_WhyNamesTheUnionOrEntryTheNullIsBeside pins the
// reason a `nullable: true` read in gives (docs/compilers/openapi.md#nullable):
// beside a union none of whose branches admits null, the union by its
// keyword, never an allOf the schema does not write; and on an allOf entry
// whose own keywords admit null, the conjunct beside it that excludes null.
func TestNullableInference_WhyNamesTheUnionOrEntryTheNullIsBeside(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ p, at, why string }{
		{"{type: string, nullable: true, anyOf: [{type: string, minLength: 1}]}", "/nullable", "anyOf admits null in none"},
		{"{type: string, nullable: true, oneOf: [{type: string, minLength: 1}]}", "/nullable", "oneOf admits null in none"},
		{"{type: string, allOf: [{nullable: true, enum: [a, null]}]}", "/allOf/0/nullable", "another conjunct of this allOf excludes null"},
	} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.0.3", tc.p, ""), false)
		assert.True(t, holderP(t, doc).Nullable, tc.p)
		assert.NotEmpty(t, holderP(t, doc).Inferred, tc.p)
		message := openapitest.DiagMessageAt(t, diags, diag.InferredNullable, ir.SeverityInfo, "/components/schemas/Holder/properties/p"+tc.at)
		assert.Contains(t, message, tc.why, tc.p)
		if tc.at == "/nullable" {
			assert.NotContains(t, message, "allOf", tc.p)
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

// TestNullIdiom_AnEmptyEnumBesideAReferenceSaysNoNullAlone pins that
// `enum: []` beside a $ref states no null of the idiom, a `nullable: true`
// beside it or not: it admits no value, so the position is the closed empty
// Enum keeping the $ref. Alone it admits no null; the nullable widens the
// reference, which the policy reports.
func TestNullIdiom_AnEmptyEnumBesideAReferenceSaysNoNullAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		beside   string
		nullable bool
	}{{"enum: []", false}, {"nullable: true, enum: []", true}} {
		doc, diags := compileNullable(t, openapitest.HolderSpec("3.1.0", "{$ref: '#/components/schemas/X', "+tc.beside+"}",
			"    X: {type: object, properties: {a: {type: string}}}\n"), false)
		ref := holderP(t, doc)
		assert.Equal(t, tc.nullable, ref.Nullable, tc.beside)
		enum, ok := doc.Types[ref.Target].(*ir.Enum)
		require.True(t, ok, "%s: %T", tc.beside, doc.Types[ref.Target])
		assert.Empty(t, enum.Members, tc.beside)
		assert.Equal(t, tc.nullable, len(withCode(diags, diag.InferredNullable)) == 1, tc.beside)
	}
}

// TestNullableInference_AnEntryWritingPropertiesWidensNoAllOf pins that an
// allOf entry writing properties beside its `nullable: true` speaks for no
// conjunction but its own: its keywords admitting null, nothing is read in for
// the schema holding it, which another conjunct leaves without null.
func TestNullableInference_AnEntryWritingPropertiesWidensNoAllOf(t *testing.T) {
	t.Parallel()
	doc, diags := compileNullable(t, openapitest.HolderSpec("3.0.3",
		"{type: string, allOf: [{nullable: true, enum: [a, null], properties: {x: {type: string}}}]}", ""), false)
	assert.False(t, holderP(t, doc).Nullable)
	assert.Empty(t, withCode(diags, diag.InferredNullable))
}

// TestUnionPair_SharingANullThePolicyReadsIsNotApart pins the report of a
// oneOf and an anyOf sharing only a null the nullable-inference policy reads
// in: under the policy they share it, so no report says they share no value,
// and the reference admits it, marked inferred; with the policy off they share
// nothing, and the report stands.
func TestUnionPair_SharingANullThePolicyReadsIsNotApart(t *testing.T) {
	t.Parallel()
	src := openapitest.HolderSpec("3.1.0", "{$ref: '#/components/schemas/P1'}",
		"    P1: {oneOf: [{type: object, nullable: true, enum: [null]}, {type: string}], anyOf: [{type: 'null'}, {type: integer}]}\n")
	on, onDiags := compileNullable(t, src, false)
	assert.Equal(t, inferred(componentID("P1")), holderP(t, on))
	assert.False(t, openapitest.HasDiagCodeAt(onDiags, diag.UnsatisfiableSchema, "/components/schemas/P1"))
	off, offDiags := compileNullable(t, src, true)
	assert.False(t, holderP(t, off).Nullable)
	assert.True(t, openapitest.HasDiagCodeAt(offDiags, diag.UnsatisfiableSchema, "/components/schemas/P1"))
}
