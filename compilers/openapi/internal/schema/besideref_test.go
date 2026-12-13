// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestBesideRef_ContentBesideAnotherEncodingIsKeptAsAFormatIs holds the content
// vocabulary beside a $ref to a string carrying an Encoding of another name to
// the use of the reference keeping it, degraded, with one report at the
// position worded as a kept format's: the node is a Scalar, so no report says
// it holds no Encoding (docs/compilers/openapi.md#content-vocabulary).
func TestBesideRef_ContentBesideAnotherEncodingIsKeptAsAFormatIs(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    SX: {type: string, format: x-other}\n"+
		"    Use: {$ref: '#/components/schemas/SX', contentEncoding: base64, contentMediaType: text/plain}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	use, ok := typeByName(doc, "Use").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, use.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/SX"), use.Base.Target)
	assert.Nil(t, use.Encoding)
	for _, key := range []string{"openapi:contentEncoding", "openapi:contentMediaType"} {
		entry, kept := use.Unmodeled[key]
		require.True(t, kept, key)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, key)
	}
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Use")
	assert.Contains(t, message, "no home for contentEncoding, contentMediaType declared beside it")
	assert.NotContains(t, message, "no Encoding field")
}

// TestBesideRef_ARestrictionOfANumberCarriesTheFormatAlone holds a format
// selecting no primitive beside a $ref to an integer, which takes no content,
// to a Scalar over the reference whose Encoding names the format alone.
func TestBesideRef_ARestrictionOfANumberCarriesTheFormatAlone(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    I: {type: integer}\n"+
		"    Use: {$ref: '#/components/schemas/I', format: uuid}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	use, ok := typeByName(doc, "Use").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, use.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/I"), use.Base.Target)
	assert.Equal(t, &ir.Encoding{Name: "uuid"}, use.Encoding)
	assert.Empty(t, use.Unmodeled)
}

// TestBesideRef_AChainPastItsBoundIsReportedAtThePosition holds a format beside
// a $ref whose chain lands on more than maxScalarChainNodes schemas to one
// openapi/budget-exceeded error at each position writing one, in the allOf
// spelling and beside the $ref, where the format is not read against the
// chain's scalar; a position whose chain lands on one fewer reads it, the
// reference restricted, with no report (docs/compilers/openapi.md#allof-refinement).
func TestBesideRef_AChainPastItsBoundIsReportedAtThePosition(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1024, schema.MaxScalarChainLinks, "docs/compilers/openapi.md#allof-refinement says so")
	var builder strings.Builder
	builder.WriteString("    Use: {allOf: [{$ref: '#/components/schemas/C0'}, {format: x-fmt}]}\n")
	builder.WriteString("    Beside: {$ref: '#/components/schemas/C0', format: x-fmt}\n")
	builder.WriteString("    Within: {allOf: [{$ref: '#/components/schemas/C1'}, {format: x-fmt}]}\n")
	for i := range schema.MaxScalarChainLinks {
		fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}]}\n", i, i+1)
	}
	fmt.Fprintf(&builder, "    C%d: {type: string}\n", schema.MaxScalarChainLinks)
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", builder.String()))
	assert.Equal(t, []string{"/components/schemas/Beside", "/components/schemas/Use"},
		pointerStrings(openapitest.PointersOf(diags, diag.BudgetExceeded)), "one report at each position past the bound")
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.BudgetExceeded {
			assert.Equal(t, ir.SeverityError, diagnostic.Severity)
			assert.Contains(t, diagnostic.Message, "more than 1024 schemas")
		}
	}
	within, ok := typeByName(doc, "Within").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "Within"))
	require.NotNil(t, within.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/C1"), within.Base.Target, "within the bound the reference is restricted")
	assert.Equal(t, &ir.Encoding{Name: "x-fmt"}, within.Encoding)
	use, ok := typeByName(doc, "Use").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "Use"))
	if use.Base != nil {
		assert.NotEqual(t, ir.TypeID("type/openapi/components/schemas/C0"), use.Base.Target, "past it the reference is not restricted")
	}
}

// TestBesideRef_AContentEncodingBesideATextRootIsTheEncodedString holds a
// contentEncoding beside a $ref to a scalar rooted at a value read from the
// text to its flat twin's reading: the string is that encoding's text, so the
// position is a Scalar over string under the encoding, the $ref kept as a
// passed-over conjunct with one info saying so; without a contentEncoding the
// vocabulary restricts the reference, as the twin keeps the primitive
// (docs/compilers/openapi.md#content-vocabulary).
func TestBesideRef_AContentEncodingBesideATextRootIsTheEncodedString(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    T: {type: string, format: date-time}\n"+
		"    Use: {$ref: '#/components/schemas/T', contentEncoding: base64, contentMediaType: text/plain}\n"+
		"    Media: {$ref: '#/components/schemas/T', contentMediaType: text/plain}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	use, ok := typeByName(doc, "Use").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, use.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), use.Base.Target, "the encoding's text")
	assert.Equal(t, &ir.Encoding{Name: "base64", MediaType: "text/plain"}, use.Encoding)
	require.Len(t, use.Unmodeled, 1)
	assert.Equal(t, ir.ReasonDegradedLowering, use.Unmodeled["openapi:$ref"].Reason, "the passed-over $ref is kept")
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Use")
	assert.Contains(t, message, "that encoding's text")
	media, ok := typeByName(doc, "Media").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, media.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/T"), media.Base.Target, "a restriction of the reference")
	assert.Equal(t, &ir.Encoding{MediaType: "text/plain"}, media.Encoding)
	assert.Empty(t, media.Unmodeled)
}

// TestBesideRef_ContentIsReadAcrossConjunctsAndTheTargetChain pins the
// Encoding the content vocabulary beside a $ref builds as its flat twin's: a
// contentEncoding chosen over a target read from the text takes the media
// type and content schema its target writes, the content schema the node the
// target's own lowering names; a restriction of a string takes the media type
// another conjunct or the target writes; and an entry's contentEncoding beside
// a target carrying another encoding is kept as a kept format is.
func TestBesideRef_ContentIsReadAcrossConjunctsAndTheTargetChain(t *testing.T) {
	t.Parallel()
	const ref = "$ref: '#/components/schemas/"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    S: {type: string}\n    SX: {type: string, format: x-other}\n"+
		"    SM: {type: string, contentMediaType: text/plain}\n"+
		"    DTS: {type: string, format: date-time, contentMediaType: application/json, contentSchema: {type: object}}\n"+
		"    Chosen: {"+ref+"DTS', contentEncoding: base64}\n"+
		"    Split: {allOf: [{"+ref+"S'}, {contentMediaType: text/plain}, {contentEncoding: base64}]}\n"+
		"    Restricted: {"+ref+"SM', contentEncoding: base64}\n"+
		"    Kept: {allOf: [{"+ref+"SX'}, {contentEncoding: base64}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]*ir.Encoding{
		"Chosen":     {Name: "base64", MediaType: "application/json", Schema: &ir.TypeRef{Target: "type/anonymous/components/schemas/DTS/contentSchema"}},
		"Split":      {Name: "base64", MediaType: "text/plain"},
		"Restricted": {Name: "base64", MediaType: "text/plain"},
	} {
		use, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, name)
		assert.Equal(t, want, use.Encoding, name)
	}
	kept, ok := typeByName(doc, "Kept").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Unmodeled["openapi:contentEncoding"].Reason)
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Kept/allOf/1")
	assert.Contains(t, message, "no home for contentEncoding")
	assert.NotContains(t, message, "no Encoding field")
}
