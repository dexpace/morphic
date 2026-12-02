// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestAllOf_AnEntryLoweringAsItsValueSetIsReadAsBesideTheAllOf holds the
// report of an allOf whose inline entry writes a value set its keywords leave
// no kind, which the position lowers as: the entry's type, its set and each
// union it writes are each a conjunct, as beside the allOf, so a set saying
// where it is written that it holds no value draws no report. A const and an
// enum of two value types on one entry are the bottom, named as admitting no
// value. An empty enum on an entry is elected as beside the allOf, drawing
// only its own warning.
func TestAllOf_AnEntryLoweringAsItsValueSetIsReadAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, s, want string
	}{
		{"a const outside its type", `{allOf: [` + refString + `, {type: integer, const: z}]}`,
			`allOf/0: string, allOf/1/type: integer, allOf/1/const: "z")`},
		{"a const beside a union of another kind",
			`{allOf: [{$ref: '#/components/schemas/U'}, {const: 1, oneOf: [{type: string}, {type: boolean}]}]}`,
			"allOf/1/const: 1, allOf/1/oneOf: string or boolean)"},
		{"a const and an enum of two kinds", `{allOf: [{$ref: '#/components/schemas/U'}, {const: 1, enum: [a]}]}`,
			"allOf/1: no value)"},
		{"an empty enum, elected as beside the allOf", `{allOf: [` + refString + `, {enum: []}]}`, ""},
	} {
		doc, diags := parseFull(t, disjointSpec(testCase.s, ""))
		require.NotNil(t, doc, testCase.name)
		reports := disjointReports(diags)
		if testCase.want == "" {
			assert.Empty(t, reports, testCase.name)
			continue
		}
		require.Len(t, reports, 1, "%s: %+v", testCase.name, diags)
		assert.Contains(t, reports[0].Message, testCase.want, testCase.name)
		assert.Equal(t, ir.SeverityWarning, reports[0].Severity, testCase.name)
	}
}
