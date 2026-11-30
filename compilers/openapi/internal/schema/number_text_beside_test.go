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
// text: each kept on the Scalar under no_ir_home, as one written beside the
// principal's own keywords is, and a keyword no bound, a count of items,
// kept as any keyword beside a refinement is, degraded_lowering.
func TestScalar_ABoundBesideANumberAsTextPrincipalIsKeptAsItsOwn(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    B: {allOf: [{type: string, format: double}], minimum: 31, pattern: '^[0-9]+$', minItems: 2}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	sc, ok := typeByName(doc, "B").(*ir.Scalar)
	require.True(t, ok, "the principal's Scalar stands at the position")
	assert.Nil(t, sc.Constraints)
	for keyword, want := range map[string]ir.UnmodeledReason{
		"openapi:minimum": ir.ReasonNoIRHome, "openapi:pattern": ir.ReasonNoIRHome, "openapi:minItems": ir.ReasonDegradedLowering,
	} {
		entry, kept := sc.Unmodeled[keyword]
		if assert.True(t, kept, "%s is kept", keyword) {
			assert.Equal(t, want, entry.Reason, keyword)
		}
	}
}

// TestScalar_WritersOfATextVariantsBoundMeet pins the value bounds a type
// list's variant carrying a number as text takes of the list and the conjuncts
// beside it: the writers of a bound meet, and the variant keeps the writing of
// the value they meet in, the list's or a conjunct's; writers meeting in no
// value one of them writes, two steps, keep that value; writers meeting in
// none, two patterns, are kept on the Union as entries, the variant keeping
// none. A 3.1 numeric exclusive
// bound meets apart from its plain twin, and a draft-04 bound with its
// boolean modifier.
func TestScalar_WritersOfATextVariantsBoundMeet(t *testing.T) {
	t.Parallel()
	const list = "{type: [string, boolean], format: int64"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Voice: {allOf: ["+list+"}, {minimum: 31}, {minimum: 40}]}\n"+
		"    List: {allOf: ["+list+", minimum: 40}, {minimum: 31}]}\n"+
		"    Exclusive: {allOf: ["+list+"}, {minimum: 5, exclusiveMinimum: 31}, {exclusiveMinimum: 40}]}\n"+
		"    Draft: {$schema: 'http://json-schema.org/draft-04/schema#', allOf: ["+list+
		"}, {minimum: 31}, {minimum: 40}]}\n"+
		"    Steps: {allOf: ["+list+"}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
		"    Patterns: {allOf: ["+list+"}, {pattern: a}, {pattern: b}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]map[string]string{
		"Voice":     {"openapi:minimum": "40"},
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
		assert.Equal(t, want, got, "%s: the variant keeps the value its writers meet in", name)
		union := typeByName(doc, name)
		require.NotNil(t, union, name)
		var entries []string
		for key := range union.Common().Unmodeled {
			if strings.HasPrefix(key, "openapi:allOf/") {
				entries = append(entries, key)
			}
		}
		if len(want) == 0 {
			assert.Len(t, entries, 2, "%s: the writers stay on the Union", name)
		} else {
			assert.Empty(t, entries, "%s: no writer stays on the Union", name)
		}
	}
}

// TestScalar_StepsOnANumberAsTextKeepTheirCommonMultiple pins two steps on a
// Scalar carrying a number as text, an inline principal's and a position's
// own, whose common multiple neither writes: the Scalar keeps that multiple
// under its own key, no_ir_home, its report naming it, and no writer apart.
func TestScalar_StepsOnANumberAsTextKeepTheirCommonMultiple(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Principal: {allOf: [{type: string, format: int64}, {multipleOf: 2}, {multipleOf: 3}]}\n"+
		"    Own: {type: string, format: int64, multipleOf: 2, allOf: [{multipleOf: 3}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Principal", "Own"} {
		sc, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, name)
		require.Len(t, sc.Unmodeled, 1, "%s keeps no writer apart", name)
		entry, kept := sc.Unmodeled["openapi:multipleOf"]
		require.True(t, kept, name)
		assert.Equal(t, "6", string(entry.Value), name)
		assert.Equal(t, ir.ReasonNoIRHome, entry.Reason, name)
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, string(entry.Provenance.Pointer))
		assert.Contains(t, message, "meet in 6", name)
	}
}
