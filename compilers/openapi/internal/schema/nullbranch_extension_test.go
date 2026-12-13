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

// keptNullBranchAt is where keptNullBranchSpec writes its null branch.
const keptNullBranchAt = "/components/schemas/Holder/properties/p/oneOf/1"

// keptNullBranchSpec is a property whose oneOf is a $ref to an object and the null
// branch given, which the reference's nullability holds.
func keptNullBranchSpec(branch string) string {
	return openapitest.ComponentSpecVer("3.1.0", `    X: {type: object}
    Holder:
      type: object
      properties:
        p: {oneOf: [{$ref: '#/components/schemas/X'}, `+branch+`]}
`)
}

// TestNullBranch_AKeptBranchDropsOnlyAnExtensionNoJSONHolds pins a null branch
// the position stores, writing an extension whose value converts to no JSON: the
// extension alone is left out, with the extension reader's one warning where it
// is written, on the branch or nested in it, and the branch is kept without it,
// or not at all where nothing else of it is kept. A valid document draws no
// error, and nothing reports the extension was kept.
func TestNullBranch_AKeptBranchDropsOnlyAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		branch, warnedAt, kept string
	}{
		"beside a note": {`{type: "null", description: d, x-t: .nan}`, keptNullBranchAt, `{"description":"d","type":"null"}`},
		"alone":         {`{type: "null", x-t: .nan}`, keptNullBranchAt, ""},
		"nested in a keyword": {`{type: "null", description: d, x-m: 1, not: {x-t: .nan}}`, keptNullBranchAt + "/not",
			`{"description":"d","not":{},"type":"null","x-m":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, keptNullBranchSpec(testCase.branch))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, testCase.warnedAt),
				`extension "x-t" could not be serialized`)
			var dropped int
			for _, diagnostic := range diags {
				if strings.Contains(diagnostic.Message, "could not be serialized") {
					dropped++
				}
			}
			assert.Equal(t, 1, dropped, "one warning: %+v", diags)
			property := propertyOf(t, doc, "Holder", "p")
			kept, held := property.Unmodeled["openapi:oneOf/1"]
			if testCase.kept == "" {
				assert.False(t, held, "nothing of the branch is kept: %v", property.Unmodeled)
			} else {
				require.True(t, held, "the branch is kept: %v", property.Unmodeled)
				assert.JSONEq(t, testCase.kept, string(kept.Value))
			}
			for _, keptMessage := range openapitest.MessagesSayingKept(diags) {
				assert.NotContains(t, keptMessage, "x-t", "nothing reports the extension was kept")
			}
		})
	}
}

// TestNullBranch_AKeptBranchWhoseKeywordNoJSONHoldsIsRefused pins the fallback
// of a kept null branch writing a value no JSON holds that is no extension: the
// branch reaches the IR in no form, refused once where it is written, and the
// property keeps nothing of it.
func TestNullBranch_AKeptBranchWhoseKeywordNoJSONHoldsIsRefused(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, keptNullBranchSpec(`{type: "null", description: d, default: .nan}`))

	got := codesAt(diags, keptNullBranchAt)
	require.Len(t, got, 1, "%+v", diags)
	assert.Equal(t, diag.UnpreservableConstruct, got[0].Code)
	assert.Equal(t, ir.SeverityError, got[0].Severity)
	assert.NotContains(t, propertyOf(t, doc, "Holder", "p").Unmodeled, "openapi:oneOf/1")
}
