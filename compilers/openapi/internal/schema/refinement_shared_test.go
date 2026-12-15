// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestRefinementUndecided_ValueSetsIntersectAsAFlatEnumOfWhatTheyShare holds
// the one reading of value sets of an allOf choosing no entry: an instance
// satisfies every set only as a member of each, so the position lowers as a
// flat enum of the members they share that every other conjunct's kinds leave,
// every set kept, and is the top type with the warning that they share no value
// where none is left, in either order of the entries. Sets sharing no member at
// all are the closed empty Enum of their value type, each set kept.
func TestRefinementUndecided_ValueSetsIntersectAsAFlatEnumOfWhatTheyShare(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		entries []string
		want    []ir.Value
		top     bool
	}{
		"a shared flag":             {[]string{"{enum: [true, a]}", "{enum: [true, b]}"}, []ir.Value{{Kind: ir.ValueBool, Bool: true}}, false},
		"a kind beside leaves":      {[]string{"{enum: [1, true, x]}", "{enum: [1, true, y]}", "{type: [integer, string]}"}, []ir.Value{{Kind: ir.ValueNumber, Number: "1"}}, false},
		"a kind beside leaves none": {[]string{"{enum: [1, true, x]}", "{enum: [1, true, y]}", "{type: string}"}, nil, true},
		"an overlap":                {[]string{"{enum: [a, b]}", "{enum: [b, c]}"}, []ir.Value{{Kind: ir.ValueString, String: "b"}}, false},
		"fractions":                 {[]string{"{enum: [1.5, 2.5]}", "{enum: [2.5, 3.5]}"}, []ir.Value{{Kind: ir.ValueNumber, Number: "2.5"}}, false},
		"an integer among flags":    {[]string{"{enum: [1, true, x]}", "{enum: [1, false, y]}"}, []ir.Value{{Kind: ir.ValueNumber, Number: "1"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, entries := range [][]string{testCase.entries, reversedEntries(testCase.entries)} {
				schema := "{allOf: ["
				for i, e := range entries {
					if i > 0 {
						schema += ", "
					}
					schema += e
				}
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"]}\n"))
				openapitest.RequireNoErrorDiags(t, diags)
				if testCase.top {
					scalar, ok := typeByName(doc, "S").(*ir.Scalar)
					require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
					require.NotNil(t, scalar.Base, schema)
					assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveAny), scalar.Base.Target, schema)
					assert.Len(t, disjointReports(diags), 1, schema)
					continue
				}
				enum, ok := typeByName(doc, "S").(*ir.Enum)
				require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
				got := make([]ir.Value, 0, len(enum.Members))
				for _, member := range enum.Members {
					got = append(got, member.Value)
				}
				assert.Equal(t, testCase.want, got, schema)
				assert.Empty(t, disjointReports(diags), schema)
				for i, e := range entries {
					if strings.Contains(e, "enum") {
						assert.Contains(t, unmodeledKeys(enum.Unmodeled), "openapi:allOf/"+strconv.Itoa(i), "%s: every set is kept", schema)
					}
				}
			}
		})
	}
	for _, schema := range []string{"{allOf: [{enum: [a, b]}, {enum: [c, d]}]}", "{allOf: [{enum: [c, d]}, {enum: [a, b]}]}"} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", schema, typeByName(doc, "S"))
		assert.Empty(t, enum.Members, schema)
		assert.Equal(t, ir.PrimitiveString, enum.ValueType, schema)
		assert.Subset(t, unmodeledKeys(enum.Unmodeled), []string{"openapi:allOf/0", "openapi:allOf/1"}, schema)
		assert.Len(t, disjointReports(diags), 1, schema)
	}
}

// reversedEntries returns entries in the other order.
func reversedEntries(entries []string) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[len(entries)-1-i] = e
	}
	return out
}
