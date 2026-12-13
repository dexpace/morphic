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
	"github.com/dexpace/morphic/ir"
)

// emptyPrincipalCase is an allOf whose one entry is `enum: []`, which the
// position lowers from, beside another entry writing what that principal does
// not say: the keyword kept, the value it holds, and what reports it.
type emptyPrincipalCase struct {
	other, keyword, value, code string
}

// emptyPrincipalCases are the other entries the empty principal says nothing
// of: a const of a list, a number or an object, a second enum, and a union.
var emptyPrincipalCases = map[string]emptyPrincipalCase{
	"a list const":       {"{const: [1]}", "const", "[1]", diag.DegradedConstruct},
	"a number const":     {"{const: 1}", "const", "1", diag.DegradedConstruct},
	"an object const":    {"{const: {a: 1}}", "const", `{"a":1}`, diag.DegradedConstruct},
	"a second enum":      {"{enum: [1]}", "enum", "[1]", diag.DegradedConstruct},
	"an enum of lists":   {"{enum: [[1]]}", "enum", "[[1]]", diag.DegradedConstruct},
	"an anyOf":           {"{anyOf: [{type: string}, {type: integer}]}", "anyOf", `[{"type":"string"},{"type":"integer"}]`, diag.ValidationOnlyKeyword},
	"a one-branch oneOf": {"{oneOf: [{type: string}]}", "oneOf", `[{"type":"string"}]`, diag.ValidationOnlyKeyword},
}

// keptHolding returns the keys of kept whose value is value, or holds it under
// keyword inside an entry kept whole.
func keptHolding(kept ir.Unmodeled, keyword, value string) []string {
	var keys []string
	for key, entry := range kept {
		if string(entry.Value) == value || strings.Contains(string(entry.Value), `"`+keyword+`":`+value) {
			keys = append(keys, key)
		}
	}
	return keys
}

// TestAllOf_AnEmptyPrincipalSaysNoValueSetOrUnionBesideIt holds an allOf whose
// principal, an empty enum, admits no value beside an entry writing a value set
// or a union: the principal says none of it, so the position is the closed
// empty Enum, keeping what the other entry writes once, as written, with the
// report that it is kept where that entry is written, but for a value set,
// which shares no member with the empty one and is reported by no entry, in
// both entry orders.
func TestAllOf_AnEmptyPrincipalSaysNoValueSetOrUnionBesideIt(t *testing.T) {
	t.Parallel()
	for name, testCase := range emptyPrincipalCases {
		for _, empty := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/empty-at-%d", name, empty), func(t *testing.T) {
				t.Parallel()
				entries := "{enum: []}, " + testCase.other
				if empty == 1 {
					entries = testCase.other + ", {enum: []}"
				}
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: ["+entries+"]}\n"))
				openapitest.RequireNoErrorDiags(t, diags)
				enum, ok := typeByName(doc, "S").(*ir.Enum)
				require.True(t, ok, "the empty principal: got %T", typeByName(doc, "S"))
				assert.Empty(t, enum.Members)
				assert.True(t, enum.Closed)
				assert.Len(t, keptHolding(enum.Unmodeled, testCase.keyword, testCase.value), 1, "kept once, as written: %v", enum.Unmodeled)
				other := fmt.Sprintf("/components/schemas/S/allOf/%d", 1-empty)
				if testCase.keyword == "enum" || testCase.keyword == "const" {
					assert.Empty(t, diagsAtPointer(diags, testCase.code, other), "a value set sharing no member is reported by no entry")
				} else {
					assert.Contains(t, openapitest.DiagMessageAt(t, diags, testCase.code, ir.SeverityInfo, other), "kept verbatim under Unmodeled")
				}
				assert.Equal(t, []ir.Severity{ir.SeverityWarning},
					severitiesAt(diags, diag.EmptyEnum, fmt.Sprintf("/components/schemas/S/allOf/%d", empty)), "the empty enum's own warning")
			})
		}
	}
}

// severitiesAt returns the severity of each of diags carrying code at pointer.
func severitiesAt(diags []ir.Diagnostic, code, pointer string) []ir.Severity {
	var out []ir.Severity
	for _, diagnostic := range diags {
		if diagnostic.Code == code && string(diagnostic.Provenance.Pointer) == pointer {
			out = append(out, diagnostic.Severity)
		}
	}
	return out
}

// TestAllOf_ASetBesideTheAllOfOverAnEmptyPrincipalIsKept holds an enum beside
// an allOf whose principal, an empty enum, lies within it: the empty enum is
// the one fact, so the position is the closed empty Enum the set's values
// type, keeping the set once, as written, and the empty enum's warning is the
// one report, in both entry orders (docs/compilers/openapi.md#enum-const).
func TestAllOf_ASetBesideTheAllOfOverAnEmptyPrincipalIsKept(t *testing.T) {
	t.Parallel()
	for _, entries := range []string{"{enum: []}, {description: d}", "{description: d}, {enum: []}"} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: ["+entries+"], enum: [1]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		enum, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", entries, typeByName(doc, "S"))
		assert.Empty(t, enum.Members, entries)
		assert.Equal(t, ir.PrimitiveNumber, enum.ValueType, entries)
		assert.Equal(t, []string{"openapi:enum"}, unmodeledKeys(enum.Unmodeled), "%s: kept once, as written", entries)
		require.Len(t, diags, 1, "%s: %+v", entries, diags)
		assert.Equal(t, diag.EmptyEnum, diags[0].Code, entries)
	}
}
