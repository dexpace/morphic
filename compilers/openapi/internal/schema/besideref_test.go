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
