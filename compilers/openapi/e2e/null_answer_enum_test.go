// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// repeatedNullSpec writes a null repeated in an enum: alone, beside a member,
// in a union of literals, at a property, on an allOf entry, at 3.0's
// nullable, and beside a type excluding null; and a repeated member as a
// control.
const repeatedNullSpec = `    E: {enum: [null, null]}
    F: {enum: [a, null, null]}
    Literals: {enum: [a, 1, null, null]}
    Entry: {allOf: [{enum: [b, null, null]}]}
    Excl: {type: string, enum: [a, null, null]}
    Same: {enum: [a, a]}
    Holder: {type: object, properties: {r: {enum: [null, null]}}}
`

// TestNullAnswer_ARepeatedNullIsReportedAsWhatHoldsIt pins GitHub #1903: a
// null repeated in an enum is reported as the reference admitting null once,
// not as an occurrence kept, at every position and at 3.0; where a keyword
// excludes null only the drop is reported; a repeated member is still kept.
func TestNullAnswer_ARepeatedNullIsReportedAsWhatHoldsIt(t *testing.T) {
	t.Parallel()
	_, diags := parseVerified(t, openapitest.ComponentSpec(repeatedNullSpec))
	_, diags30 := parseVerified(t, openapitest.ComponentSpecVer("3.0.3",
		"    N: {type: string, nullable: true, enum: [a, null, null]}\n"))
	for _, tc := range []struct {
		findings []ir.Diagnostic
		pointer  string
	}{
		{diags, "/components/schemas/E/enum/1"}, {diags, "/components/schemas/F/enum/2"},
		{diags, "/components/schemas/Literals/enum/3"}, {diags, "/components/schemas/Entry/allOf/0/enum/2"},
		{diags, "/components/schemas/Holder/properties/r/enum/1"}, {diags30, "/components/schemas/N/enum/2"},
	} {
		message := openapitest.DiagMessageAt(t, tc.findings, diag.DuplicateEnumValue, ir.SeverityWarning, tc.pointer)
		assert.Contains(t, message, "admits null once", tc.pointer)
		assert.NotContains(t, message, "kept", tc.pointer)
	}
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DuplicateEnumValue, "/components/schemas/Excl/enum/2"),
		"a null the type excludes is reported dropped alone")
	for _, pointer := range []string{"/components/schemas/Excl/enum/1", "/components/schemas/Excl/enum/2"} {
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, pointer), "%s is dropped", pointer)
	}
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DuplicateEnumValue, ir.SeverityWarning,
		"/components/schemas/Same/enum/1"), "every occurrence is kept", "a repeated member is kept")
}
