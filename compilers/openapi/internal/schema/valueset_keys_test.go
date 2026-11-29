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

// TestAllOf_DisjointValueSetsTakeTheirWritersKeys holds value sets sharing no
// member, one beside the allOf and one on its entry, to the keys the node's
// settlement gives their writers: a set that alone writes its keyword takes
// the plain key, wherever it is written, and the entry's set takes its entry
// key where the position writes the same keyword.
func TestAllOf_DisjointValueSetsTakeTheirWritersKeys(t *testing.T) {
	t.Parallel()
	for schema, want := range map[string]map[string]string{
		"{enum: [], allOf: [{const: [1]}]}":                  {"openapi:enum": `[]`, "openapi:const": `[1]`},
		"{const: [1], allOf: [{enum: []}]}":                  {"openapi:const": `[1]`, "openapi:enum": `[]`},
		"{enum: [a, b], allOf: [{const: c}]}":                {"openapi:enum": `["a","b"]`, "openapi:const": `"c"`},
		"{const: c, allOf: [{enum: [a, b]}]}":                {"openapi:const": `"c"`, "openapi:enum": `["a","b"]`},
		"{allOf: [{enum: []}, {description: d}], enum: [1]}": {"openapi:enum": `[1]`, "openapi:allOf/0": `{"enum":[]}`},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: the closed empty enum: got %T", schema, typeByName(doc, "S"))
		assert.ElementsMatch(t, keysOf(want), unmodeledKeys(enum.Unmodeled), "%s: the keys kept", schema)
		for key, value := range want {
			require.Contains(t, enum.Unmodeled, key, schema)
			assert.JSONEq(t, value, string(enum.Unmodeled[key].Value), "%s: %s", schema, key)
		}
		for _, diagnostic := range diags {
			assert.NotContains(t, diagnostic.Message, "only one can be the value", "%s: no set is reported as passed over", schema)
		}
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, severitiesAt(diags, diag.UnsatisfiableSchema, "/components/schemas/S"), schema)
	}
}

// keysOf returns the keys of m.
func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	return out
}
