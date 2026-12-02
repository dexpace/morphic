// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestEnum_BoundsRefusingEveryMemberDrawOneReport pins
// docs/compilers/openapi.md#enum-const for an enum beside bounds of its kind:
// the Enum keeps its members and holds the bounds as written, and where the
// bounds refuse every member it lists, written flat, on an allOf entry or
// beside the allOf, or left of sets that meet, one
// openapi/unsatisfiable-schema warning sits at the position. A bound refusing
// some members only, a pattern refusing every member, which ir does not
// evaluate, and an empty enum draw none of it.
func TestEnum_BoundsRefusingEveryMemberDrawOneReport(t *testing.T) {
	t.Parallel()
	const at = jsontext.Pointer("/components/schemas/E")
	for _, tc := range []struct {
		name, schema string
		members      []string // the members the Enum keeps, nil for no check
		reported     bool
	}{
		{"one member refused", `{type: string, enum: [a, abcd], maxLength: 3}`, []string{"a", "abcd"}, false},
		{"every member refused", `{type: string, enum: [abcd, abcde], maxLength: 3}`, []string{"abcd", "abcde"}, true},
		{"every number refused", `{type: number, enum: [1.5, 2.5], multipleOf: 1}`, nil, true},
		{"a pattern ir does not evaluate", `{type: string, enum: [b, bb], pattern: '^(?!b)'}`, []string{"b", "bb"}, false},
		{"every member refused on an entry", `{allOf: [{maxLength: 3}, {type: string, enum: [abcd, abcde]}]}`, []string{"abcd", "abcde"}, true},
		{"every member refused beside the allOf", `{type: string, enum: [abcd, abcde], allOf: [{maxLength: 3}]}`, []string{"abcd", "abcde"}, true},
		{"one member refused on an entry", `{allOf: [{maxLength: 3}, {type: string, enum: [a, abcd]}]}`, []string{"a", "abcd"}, false},
		{"what meeting sets share refused", `{type: string, maxLength: 3, allOf: [{enum: [abcd, a]}, {enum: [abcd, b]}]}`, []string{"abcd"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+tc.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			var want []jsontext.Pointer
			if tc.reported {
				want = []jsontext.Pointer{at}
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, string(at)),
					"the enum and the bounds this schema writes share no value, each member lying outside the bounds")
			}
			assert.Equal(t, want, unsatisfiableWarnings(diags), "one report, at the position, where every member is refused")

			enum, isEnum := doc.Types[componentID("E")].(*ir.Enum)
			require.True(t, isEnum, "got %T", doc.Types[componentID("E")])
			require.NotNil(t, enum.Constraints, "the enum holds its bounds")
			if tc.members != nil {
				var kept []string
				for _, enumMember := range enum.Members {
					kept = append(kept, enumMember.Value.String)
				}
				assert.Equal(t, tc.members, kept, "the members stay as written")
			}
		})
	}

	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: {type: string, enum: [], maxLength: 3}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, unsatisfiableWarnings(diags), "an empty enum is the empty-enum report's alone")
	assert.IsType(t, &ir.Enum{}, doc.Types[componentID("E")])
}
