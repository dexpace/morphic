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

// TestAllOf_EntriesWritingAKeyDifferentlyKeepItEachUnderItsEntryKey holds two
// inline entries writing one unknown key two ways, neither standing around the
// other: no writer takes the plain key, so each keeps it under its own entry
// key, and the report says the entries write it differently, not that the
// keywords beside the allOf do, since nothing is written beside it.
func TestAllOf_EntriesWritingAKeyDifferentlyKeepItEachUnderItsEntryKey(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: [{type: string, foo: 1}, {foo: 2}]}\n"))

	kept := typeByName(doc, "S").Common().Unmodeled
	assert.NotContains(t, kept, "openapi:foo", "no writer takes the plain key")
	for key, value := range map[string]string{"openapi:allOf/0": `{"foo":1}`, "openapi:allOf/1": `{"foo":2}`} {
		require.Contains(t, kept, key)
		assert.JSONEq(t, value, string(kept[key].Value), key)
	}
	message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S/allOf/0")
	assert.Regexp(t, `writes? foo differently`, message)
	assert.NotContains(t, message, "beside this allOf", "nothing is written beside the allOf")
}
