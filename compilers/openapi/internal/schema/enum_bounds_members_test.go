// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// enumBoundsReading is what a spelling of an enum beside bounds lowers to: the
// members its Enum keeps, whether it holds bounds, and where below the
// position each unsatisfiable-schema warning sits, "" at the position.
type enumBoundsReading struct {
	Members []string
	Bounds  bool
	Reports []string
}

// TestEnum_BoundsRefusingEveryMemberDrawOneReport pins
// docs/compilers/openapi.md#enum-const for an enum beside bounds of its kind,
// in every placement openapitest.Spellings gives the enum and the bound, each
// held to the flat one in either order of the components: the Enum keeps its
// members and holds the bounds as written, and where the bounds refuse every
// member it lists one openapi/unsatisfiable-schema warning sits at the
// position. A bound refusing some members only, a pattern refusing every
// member, which ir does not evaluate, and bounds admitting no value of the
// members' kind, which pass reports as their cause, draw none of it.
func TestEnum_BoundsRefusingEveryMemberDrawOneReport(t *testing.T) {
	t.Parallel()
	rows := []openapitest.Row{
		{Name: "OneRefused", Spellings: openapitest.Spellings("type: string, enum: [a, abcd]", "maxLength: 3")},
		{Name: "EveryRefused", Spellings: openapitest.Spellings("type: string, enum: [abcd, abcde]", "maxLength: 3")},
		{Name: "EveryNumber", Spellings: openapitest.Spellings("type: number, enum: [1.5, 2.5]", "multipleOf: 1")},
		{Name: "Pattern", Spellings: openapitest.Spellings("type: string, enum: [b, bb]", "pattern: '^(?!b)'")},
		{Name: "CrossedLengths", Spellings: openapitest.Spellings("type: string, enum: [abcd, abcde]", "maxLength: 3", "minLength: 5")},
		{Name: "CrossedRange", Spellings: openapitest.Spellings("type: integer, enum: [1, 9]", "minimum: 5", "exclusiveMaximum: 5")},
	}
	readings := readEnumBoundsRows(t, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for name, want := range map[string]enumBoundsReading{
		"OneRefused":     {Members: []string{"a", "abcd"}, Bounds: true},
		"EveryRefused":   {Members: []string{"abcd", "abcde"}, Bounds: true, Reports: []string{""}},
		"EveryNumber":    {Members: []string{"1.5", "2.5"}, Bounds: true, Reports: []string{""}},
		"Pattern":        {Members: []string{"b", "bb"}, Bounds: true},
		"CrossedLengths": {Members: []string{"abcd", "abcde"}, Bounds: true},
		"CrossedRange":   {Members: []string{"1", "9"}, Bounds: true},
	} {
		assert.Equal(t, want, readings[false][name]["Flat"]["component"], "%s: one report, at the position, where every member is refused", name)
	}
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+
		"{type: string, maxLength: 3, allOf: [{enum: [abcd, a]}, {enum: [abcd, b]}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/E"}, unsatisfiableWarnings(diags), "what meeting sets share, refused")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/E"),
		"the enum and the bounds this schema writes share no value, each member lying outside the bounds")
	assert.Equal(t, []string{"abcd"}, enumBoundsOf(t, doc, "E").Members)

	doc, diags = schema.LowerSpec(t, openapitest.ComponentSpec("    E: {type: string, enum: [], maxLength: 3}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, unsatisfiableWarnings(diags), "an empty enum is the empty-enum report's alone")
	assert.IsType(t, &ir.Enum{}, doc.Types[componentID("E")])
}

// readEnumBoundsRows lowers every spelling of rows as a component, in each
// order of the components, and reads each as enumBoundsReading at the
// position "component".
func readEnumBoundsRows(t *testing.T, rows []openapitest.Row) openapitest.Readings[enumBoundsReading] {
	t.Helper()
	var schemas []string
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
			schemas = append(schemas, "    "+row.Name+"_"+spelling+": "+row.Spellings[spelling]+"\n")
		}
	}
	out := openapitest.Readings[enumBoundsReading]{}
	for _, reversed := range []bool{false, true} {
		ordered := slices.Clone(schemas)
		if reversed {
			slices.Reverse(ordered)
		}
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(strings.Join(ordered, "")))
		openapitest.RequireNoErrorDiags(t, diags)
		out[reversed] = map[string]map[string]map[string]enumBoundsReading{}
		for _, row := range rows {
			out[reversed][row.Name] = map[string]map[string]enumBoundsReading{}
			for spelling := range row.Spellings {
				name := row.Name + "_" + spelling
				reading := enumBoundsOf(t, doc, name)
				component := "/components/schemas/" + name
				for _, at := range unsatisfiableWarnings(diags) {
					if rel, beneath := strings.CutPrefix(string(at), component); beneath && (rel == "" || strings.HasPrefix(rel, "/")) {
						reading.Reports = append(reading.Reports, rel)
					}
				}
				out[reversed][row.Name][spelling] = map[string]enumBoundsReading{"component": reading}
			}
		}
	}
	return out
}

// enumBoundsOf reads the component name of doc, an Enum, as
// enumBoundsReading: its members' values as written and whether it holds
// bounds.
func enumBoundsOf(t *testing.T, doc *ir.Document, name string) enumBoundsReading {
	t.Helper()
	enum, isEnum := doc.Types[componentID(name)].(*ir.Enum)
	require.True(t, isEnum, "%s: got %T", name, doc.Types[componentID(name)])
	var reading enumBoundsReading
	for _, enumMember := range enum.Members {
		reading.Members = append(reading.Members, enumMember.Value.String+string(enumMember.Value.Number))
	}
	reading.Bounds = enum.Constraints != nil
	return reading
}
