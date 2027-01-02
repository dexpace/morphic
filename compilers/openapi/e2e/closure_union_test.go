// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// closureUnion is a oneOf of two inline branches, each declaring the member it
// requires.
const closureUnion = "oneOf: [{properties: {x: {type: string}}, required: [x]}, " +
	"{properties: {y: {type: string}}, required: [y]}]"

// TestEntryClosure_AClosureRefusingEveryBranchsMemberLeavesTheRest holds that
// an entry's additionalProperties refusing the member each inline branch of a
// union beside it requires leaves every branch dead: the union is no choice
// among shapes, so the position is the closed model the rest of the
// conjunction gives, keeping the union as degraded_lowering, with one
// unsatisfiable-schema finding at the schema, beside the allOf's union and on
// an entry's, in both orders of the entries (GitHub #2047).
func TestEntryClosure_AClosureRefusingEveryBranchsMemberLeavesTheRest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, schema string }{
		{"beside", "{allOf: [" + closureRef + ", {additionalProperties: false}], " + closureUnion + "}"},
		{"beside-reversed", "{allOf: [{additionalProperties: false}, " + closureRef + "], " + closureUnion + "}"},
		{"another-entry", "{allOf: [{" + closureUnion + "}, {additionalProperties: false}]}"},
		{"another-entry-reversed", "{allOf: [{additionalProperties: false}, {" + closureUnion + "}]}"},
		{"the-closing-entry", "{allOf: [{type: object, additionalProperties: false, " + closureUnion + "}, " + closureRef + "]}"},
	} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, version), func(t *testing.T) {
				t.Parallel()
				doc, diags := compileAnnotationSpec(t, "union", conjunctionSpec(version, tc.schema, closureUser))
				for _, at := range conjunctionPositions {
					model := closureModelAt(t, doc, at)
					assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, "closed at %s", at)
					kept := map[string]ir.UnmodeledReason{}
					for key, entry := range model.Unmodeled {
						kept[relocatedKey(key)] = entry.Reason
					}
					assert.Equal(t, ir.ReasonDegradedLowering, kept["openapi:oneOf"], "the union kept at %s", at)
					assert.Equal(t, 1, countCode(diags, diag.UnsatisfiableSchema, string(at)), "one finding at %s", at)
					assert.Equal(t, 1, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, string(at)), "and no other at %s", at)
				}
			})
		}
	}
}
