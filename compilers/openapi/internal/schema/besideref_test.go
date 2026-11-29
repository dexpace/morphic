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
// a $ref whose chain lands on more than maxScalarChainLinks schemas to one
// openapi/budget-exceeded error at each position writing one, in the allOf
// spelling and beside the $ref, where the format is not read against the
// chain's scalar; a position whose chain lands on one fewer reads it, the
// reference restricted, with no report (docs/compilers/openapi.md#allof-refinement).
func TestBesideRef_AChainPastItsBoundIsReportedAtThePosition(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1024, schema.MaxScalarChainLinks, "docs/compilers/openapi.md#allof-refinement says so")
	var b strings.Builder
	b.WriteString("    Use: {allOf: [{$ref: '#/components/schemas/C0'}, {format: x-fmt}]}\n")
	b.WriteString("    Beside: {$ref: '#/components/schemas/C0', format: x-fmt}\n")
	b.WriteString("    Within: {allOf: [{$ref: '#/components/schemas/C1'}, {format: x-fmt}]}\n")
	for i := range schema.MaxScalarChainLinks {
		fmt.Fprintf(&b, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}]}\n", i, i+1)
	}
	fmt.Fprintf(&b, "    C%d: {type: string}\n", schema.MaxScalarChainLinks)
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", b.String()))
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
