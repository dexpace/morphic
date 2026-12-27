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

// TestScalar_ABoundBesideANumberAsTextPrincipalIsKeptAsItsOwn pins the value
// bounds written beside an allOf whose inline principal carries a number as
// text: each kept on the Scalar under unimplemented, as one written beside the
// principal's own keywords is, and a keyword no bound, a count of items,
// kept as any keyword beside a refinement is, degraded_lowering.
func TestScalar_ABoundBesideANumberAsTextPrincipalIsKeptAsItsOwn(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    B: {allOf: [{type: string, format: double}], minimum: 31, pattern: '^[0-9]+$', minItems: 2}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	sc, ok := typeByName(doc, "B").(*ir.Scalar)
	require.True(t, ok, "the principal's Scalar sits at the position")
	assert.Nil(t, sc.Constraints)
	for keyword, want := range map[string]ir.UnmodeledReason{
		"openapi:minimum": ir.ReasonUnimplemented, "openapi:pattern": ir.ReasonUnimplemented, "openapi:minItems": ir.ReasonDegradedLowering,
	} {
		entry, kept := sc.Unmodeled[keyword]
		if assert.True(t, kept, "%s is kept", keyword) {
			assert.Equal(t, want, entry.Reason, keyword)
		}
	}
}

// TestScalar_ConjunctsWritingATextVariantsBoundIntersect pins the value bounds
// a type list's variant carrying a number as text takes of the list and the
// conjuncts beside it: the conjuncts of a bound intersect, and the variant
// keeps the writing of the value they intersect in, the list's or a conjunct's;
// conjuncts intersecting in no value one of them writes, two steps, keep that value;
// conjuncts intersecting in none, two patterns, are kept on the Union as entries,
// the variant keeping none. A 3.1 numeric exclusive bound intersects apart from
// its plain twin, and a draft-04 bound with its boolean modifier.
func TestScalar_ConjunctsWritingATextVariantsBoundIntersect(t *testing.T) {
	t.Parallel()
	const list = "{type: [string, boolean], format: int64"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Composed: {allOf: ["+list+"}, {minimum: 31}, {minimum: 40}]}\n"+
		"    List: {allOf: ["+list+", minimum: 40}, {minimum: 31}]}\n"+
		"    Exclusive: {allOf: ["+list+"}, {minimum: 5, exclusiveMinimum: 31}, {exclusiveMinimum: 40}]}\n"+
		"    Draft: {$schema: 'http://json-schema.org/draft-04/schema#', allOf: ["+list+
		"}, {minimum: 31}, {minimum: 40}]}\n"+
		"    Steps: {allOf: ["+list+"}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
		"    Patterns: {allOf: ["+list+"}, {pattern: a}, {pattern: b}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]map[string]string{
		"Composed":  {"openapi:minimum": "40"},
		"List":      {"openapi:minimum": "40"},
		"Exclusive": {"openapi:minimum": "5", "openapi:exclusiveMinimum": "40"},
		"Draft":     {"openapi:minimum": "40"},
		"Steps":     {"openapi:multipleOf": "6"},
		"Patterns":  {},
	} {
		variant, ok := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+name+"/type/0")].(*ir.Scalar)
		require.True(t, ok, name)
		got := map[string]string{}
		for key, entry := range variant.Unmodeled {
			got[key] = string(entry.Value)
		}
		assert.Equal(t, want, got, "%s: the variant keeps the value its conjuncts intersect in", name)
		union := typeByName(doc, name)
		require.NotNil(t, union, name)
		var entries []string
		for key := range union.Common().Unmodeled {
			if strings.HasPrefix(key, "openapi:allOf/") {
				entries = append(entries, key)
			}
		}
		if len(want) == 0 {
			assert.Len(t, entries, 2, "%s: the conjuncts stay on the Union", name)
		} else {
			assert.Empty(t, entries, "%s: no conjunct stays on the Union", name)
		}
	}
}

// TestScalar_StepsOnANumberAsTextKeepTheirCommonMultiple pins two steps on a
// Scalar carrying a number as text, an inline principal's and a position's
// own, whose common multiple neither writes: the Scalar keeps that multiple
// under its own key, unimplemented, its report naming it, and no conjunct apart.
func TestScalar_StepsOnANumberAsTextKeepTheirCommonMultiple(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Principal: {allOf: [{type: string, format: int64}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
		"    Own: {type: string, format: int64, multipleOf: 2, allOf: [{multipleOf: 3}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Principal", "Own"} {
		sc, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, name)
		require.Len(t, sc.Unmodeled, 1, "%s keeps no conjunct apart", name)
		entry, kept := sc.Unmodeled["openapi:multipleOf"]
		require.True(t, kept, name)
		assert.Equal(t, "6", string(entry.Value), name)
		assert.Equal(t, ir.ReasonUnimplemented, entry.Reason, name)
		message := openapitest.DiagMessageAt(t, diags, diag.UnmodeledConstruct, ir.SeverityInfo, string(entry.Provenance.Pointer))
		assert.Contains(t, message, "intersect in 6", name)
	}
}

// TestScalar_StepsPastAWholePrincipalKeepEachConjunct pins two steps on a
// number as text intersecting in a multiple neither writes, beside an inline
// principal its conjuncts keep whole: the multiple, added as a pending keep on
// the principal, is held whole with it, so no conjunct's step is dropped. The
// principal's stays in its whole entry, the position's is kept under its own
// key, and each entry's under its entry key with the report that another
// conjunct writes it otherwise.
func TestScalar_StepsPastAWholePrincipalKeepEachConjunct(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Beside: {allOf: [{type: string, format: int64, multipleOf: 2, x-k: 1}], multipleOf: 3, x-k: 2}\n"+
		"    Entries: {allOf: [{type: string, format: int64, x-k: 1}, {multipleOf: 2}, {multipleOf: 3}], x-k: 2}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	held := func(name string) map[string]string {
		out := map[string]string{}
		for key, entry := range typeByName(doc, name).Common().Unmodeled {
			out[key] = string(entry.Value)
		}
		return out
	}
	beside := held("Beside")
	assert.JSONEq(t, `{"type":"string","format":"int64","multipleOf":2,"x-k":1}`, beside["openapi:allOf/0"], "the principal's in its whole entry")
	assert.Equal(t, "3", beside["openapi:multipleOf"], "the position's under its own key")
	entries := held("Entries")
	assert.JSONEq(t, `{"multipleOf":2}`, entries["openapi:allOf/1"])
	assert.JSONEq(t, `{"multipleOf":3}`, entries["openapi:allOf/2"])
	for _, at := range []string{"/components/schemas/Entries/allOf/1", "/components/schemas/Entries/allOf/2"} {
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), "keeps otherwise", at)
	}
}

// TestScalar_AContentEncodingOnAnotherConjunctLeavesNoNumberAsText pins a
// number written as text whose contentEncoding another conjunct writes: the
// string is that encoding's text, so the Scalar is over string under the
// encoding, holding a length as a string's bound, the format kept where it is
// written and the contentEncoding nowhere else, as written flat. Where the
// contentEncoding names the number's own encoding the text stays the number.
func TestScalar_AContentEncodingOnAnotherConjunctLeavesNoNumberAsText(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Encoded: {allOf: [{type: string, format: int64, maxLength: 3}, {contentEncoding: base64}]}\n"+
		"    Restated: {allOf: [{type: string, format: int64, maxLength: 3}, {contentEncoding: string}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	encoded, ok := typeByName(doc, "Encoded").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, encoded.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), encoded.Base.Target)
	assert.Equal(t, &ir.Encoding{Name: "base64"}, encoded.Encoding)
	require.NotNil(t, encoded.Constraints)
	assert.Equal(t, new(int64(3)), encoded.Constraints.MaxLength, "a length bounds the text")
	require.Len(t, encoded.Unmodeled, 1)
	assert.Equal(t, ir.ReasonUnimplemented, encoded.Unmodeled["openapi:format"].Reason)
	assert.Equal(t, "/components/schemas/Encoded/allOf/0/format", string(encoded.Unmodeled["openapi:format"].Provenance.Pointer))
	restated, ok := typeByName(doc, "Restated").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, restated.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInt64), restated.Base.Target, "the text stays the number")
	assert.Nil(t, restated.Constraints, "a number as text holds no length")
}
