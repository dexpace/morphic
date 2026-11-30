// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// typedSetSpellings writes the value set set beside the union union in the
// spellings a value set and a union of typed branches have: flat beside a
// string type, bare, beside an allOf of a $ref to a string, and on an entry of
// that allOf.
func typedSetSpellings(set, union string) map[string]string {
	return map[string]string{
		"Flat":   "{type: string, " + set + ", " + union + "}",
		"Bare":   "{" + set + ", " + union + "}",
		"Beside": "{allOf: [{$ref: '#/components/schemas/T'}], " + set + ", " + union + "}",
		"Entry":  "{allOf: [{$ref: '#/components/schemas/T'}, {" + set + ", " + union + "}]}",
	}
}

// typedSetEntry is the pointer below a spelling of typedSetSpellings at which
// its value set and its union are written.
func typedSetEntry(spelling string) string {
	if spelling == "Entry" {
		return "/allOf/1"
	}
	return ""
}

// typedSetRows writes each named value set and union in every spelling
// typedSetSpellings gives.
func typedSetRows(cases map[string][2]string) []spellingRow {
	rows := make([]spellingRow, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, spellingRow{name, typedSetSpellings(cases[name][0], cases[name][1])})
	}
	return rows
}

// stringMembers is each of values as an Enum member's string value prints.
func stringMembers(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, fmt.Sprint(ir.Value{Kind: ir.ValueString, String: v}))
	}
	return out
}

// TestUnionBesideValueSet_TypedBranchesEveryMemberSatisfiesSayNothing holds
// that a oneOf or an anyOf of typed branches beside an enum, every member of
// which satisfies it, says nothing, in every spelling, at 3.0 and 3.1, at a
// component and at a property: the position is the enum as written, and the
// union is neither kept nor reported, nor are its branches no member is.
// Under an anyOf, a member two branches admit satisfies it.
func TestUnionBesideValueSet_TypedBranchesEveryMemberSatisfiesSayNothing(t *testing.T) {
	t.Parallel()
	rows := typedSetRows(map[string][2]string{
		"OneOf":         {"enum: [a, b]", "oneOf: [{type: string}, {type: integer}]"},
		"AnyOf":         {"enum: [a, b]", "anyOf: [{type: string}, {type: integer}]"},
		"AnyOfTwice":    {"enum: [a, b]", "anyOf: [{type: string}, {enum: [a, c]}]"},
		"OneOfByBounds": {"enum: [a, bb]", "oneOf: [{maxLength: 1, type: string}, {minLength: 2, type: string}]"},
	})
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			requireOrderFree(t, readings, rows)
			for _, row := range rows {
				want := stringMembers("a", "b")
				if row.name == "OneOfByBounds" {
					want = stringMembers("a", "bb")
				}
				for spelling := range row.spellings {
					for _, position := range []string{"component", "property"} {
						at := readings[false][row.name][spelling][position]
						label := fmt.Sprintf("%s %s at the %s", row.name, spelling, position)
						require.Equal(t, ir.KindEnum, at.View.Kind, label)
						assert.Equal(t, want, at.View.Members, label)
						assert.NotContains(t, at.View.Kept, "openapi:oneOf", label)
						assert.NotContains(t, at.View.Kept, "openapi:anyOf", label)
						assert.NotContains(t, at.View.Kept, "openapi:enum", label)
						assert.NotContains(t, at.Findings, "warning "+diag.UnsatisfiableSchema, label)
					}
				}
			}
		})
	}
}

// TestUnionBesideValueSet_AConstSatisfyingTheUnionSaysNothing holds the same
// of a const, at 3.1, which defines it: the position is its Literal, keeping
// nothing.
func TestUnionBesideValueSet_AConstSatisfyingTheUnionSaysNothing(t *testing.T) {
	t.Parallel()
	rows := typedSetRows(map[string][2]string{
		"OneOf": {"const: a", "oneOf: [{type: string}, {type: integer}]"},
		"AnyOf": {"const: a", "anyOf: [{type: string}, {const: a}]"},
	})
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", []string{"T: {type: string}"}, rows)
	requireOrderFree(t, readings, rows)
	for _, row := range rows {
		for spelling := range row.spellings {
			at := readings[false][row.name][spelling]["component"]
			label := row.name + " " + spelling
			require.Equal(t, ir.KindLiteral, at.View.Kind, label)
			assert.NotContains(t, at.View.Kept, "openapi:oneOf", label)
			assert.NotContains(t, at.View.Kept, "openapi:anyOf", label)
			assert.NotContains(t, at.Findings, "warning "+diag.UnsatisfiableSchema, label)
		}
	}
}

// TestUnionBesideValueSet_TypedBranchesRefusingSomeMembersNarrowTheEnum holds
// that a union of typed branches some members of the enum beside it satisfy
// and others do not narrows the position to the Enum of those that do, in
// every spelling, at 3.0 and 3.1, at a component and at a property: the enum
// is kept, as degraded_lowering, and the union as the rule keeps one beside a
// body that is no object, and each refused member draws one warning where it
// is written. A oneOf refuses a member two of its branches admit, which its
// anyOf twin admits.
func TestUnionBesideValueSet_TypedBranchesRefusingSomeMembersNarrowTheEnum(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set, union string
		members    []string
		kept       ir.UnmodeledReason
		refused    string
	}{
		"NoBranch":    {"enum: [a, b]", "oneOf: [{enum: [a]}, {type: integer}]", stringMembers("a"), ir.ReasonDegradedLowering, "/enum/1"},
		"NoBranchAny": {"enum: [a, b]", "anyOf: [{enum: [a]}, {type: integer}]", stringMembers("a"), ir.ReasonDegradedLowering, "/enum/1"},
		"TwoBranches": {"enum: [a, b]", "oneOf: [{type: string}, {enum: [a]}]", stringMembers("b"), ir.ReasonDegradedLowering, "/enum/0"},
		"Bounds": {"enum: [a, bb, ccc]", "oneOf: [{type: string, maxLength: 1}, {type: string, minLength: 3}]",
			stringMembers("a", "ccc"), ir.ReasonValidationOnly, "/enum/1"},
	}
	rows := make([]spellingRow, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, spellingRow{name, typedSetSpellings(cases[name].set, cases[name].union)})
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			requireOrderFree(t, readings, rows)
			diags := compileTypedSetRows(t, version, rows)
			for _, row := range rows {
				expected := cases[row.name]
				keyword, _, _ := strings.Cut(expected.union, ":")
				for spelling := range row.spellings {
					for position, prefix := range map[string]string{
						"component": "/components/schemas/" + row.name + "_" + spelling,
						"property":  "/components/schemas/Props/properties/" + row.name + "_" + spelling,
					} {
						at := readings[false][row.name][spelling][position]
						label := fmt.Sprintf("%s %s at the %s", row.name, spelling, position)
						require.Equal(t, ir.KindEnum, at.View.Kind, label)
						assert.Equal(t, expected.members, at.View.Members, label)
						assert.Equal(t, expected.kept, at.View.Kept["openapi:"+keyword], label)
						assert.Equal(t, ir.ReasonDegradedLowering, at.View.Kept["openapi:enum"], label)
						assert.Equal(t, 1, warningsAt(diags, diag.UnsatisfiableSchema, prefix+typedSetEntry(spelling)+expected.refused),
							"%s refuses %s", label, expected.refused)
					}
				}
			}
		})
	}
}

// TestUnionBesideValueSet_AMemberTheReaderCannotJudgeLeavesTheUnion holds
// that a union beside an enum some member of which the value reader cannot
// judge against it, by a pattern, a format, a branch writing a keyword it does
// not read, a $ref beside a keyword, or one whose kinds the kind-inference
// policy read, lowers as it does with no judgment, in every spelling: no
// member is dropped or reported, and the node holds or keeps both the union
// and the enum, an Enum holding every member. So does a union no member
// satisfies.
func TestUnionBesideValueSet_AMemberTheReaderCannotJudgeLeavesTheUnion(t *testing.T) {
	t.Parallel()
	rows := typedSetRows(map[string][2]string{
		"Pattern":  {"enum: [a, b]", "oneOf: [{pattern: '^a'}, {type: integer}]"},
		"Unread":   {"enum: [a, b]", "oneOf: [{type: string, not: {const: b}}, {type: integer}]"},
		"Inferred": {"enum: [a, b]", "oneOf: [{properties: {p: {type: string}}}, {type: string}]"},
		"Format":   {"enum: [a, b]", "anyOf: [{type: string, format: uuid}, {type: integer}]"},
		"Sibling":  {"enum: [a, b]", "anyOf: [{$ref: '#/components/schemas/Int', maxLength: 1}, {type: string, maxLength: 0}]"},
		"NoMember": {"enum: [a, b]", "oneOf: [{enum: [c]}, {type: integer}]"},
	})
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", []string{"T: {type: string}", "Int: {type: integer}"}, rows)
	requireOrderFree(t, readings, rows)
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows {
		keyword := "openapi:oneOf"
		if row.name == "Format" || row.name == "Sibling" {
			keyword = "openapi:anyOf"
		}
		for spelling := range row.spellings {
			at := readings[false][row.name][spelling]["component"]
			label := row.name + " " + spelling
			_, unionKept := at.View.Kept[keyword]
			_, enumKept := at.View.Kept["openapi:enum"]
			assert.True(t, unionKept || at.View.Kind == ir.KindUnion, "%s holds or keeps the union", label)
			assert.True(t, enumKept || at.View.Kind == ir.KindEnum, "%s holds or keeps the enum", label)
			if at.View.Kind == ir.KindEnum {
				assert.Equal(t, stringMembers("a", "b"), at.View.Members, label)
			}
			for _, member := range []string{"/enum/0", "/enum/1"} {
				assert.Zero(t, warningsAt(diags, diag.UnsatisfiableSchema,
					"/components/schemas/"+row.name+"_"+spelling+typedSetEntry(spelling)+member), "%s %s", label, member)
			}
		}
	}
}

// requireOrderFree holds every spelling of rows at each position to read
// alike with the components declared in either order.
func requireOrderFree(t *testing.T, readings map[bool]map[string]map[string]map[string]spelledPosition, rows []spellingRow) {
	t.Helper()
	for _, row := range rows {
		for spelling := range row.spellings {
			for _, position := range []string{"component", "property"} {
				assert.Equal(t, readings[false][row.name][spelling][position], readings[true][row.name][spelling][position],
					"%s %s at the %s, components reversed", row.name, spelling, position)
			}
		}
	}
}

// compileTypedSetRows compiles rows at version beside a string T, as
// compileSpellingRowsWith writes them, and returns the diagnostics.
func compileTypedSetRows(t *testing.T, version string, rows []spellingRow) []ir.Diagnostic {
	t.Helper()
	schemas := []string{"T: {type: string}", "Int: {type: integer}"}
	var properties []string
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.spellings)) {
			schemas = append(schemas, row.name+"_"+spelling+": "+row.spellings[spelling])
			properties = append(properties, row.name+"_"+spelling+": "+row.spellings[spelling])
		}
	}
	schemas = append(schemas, "Props: {type: object, properties: {"+strings.Join(properties, ", ")+"}}")
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{
		{Path: "typed.yaml", Data: []byte(admissionSpec(version, "", schemas...))},
	}, compilers.Options{})
	require.NoError(t, err)
	requireVerifies(t, doc, diags)
	return diags
}

// warningsAt is how many warnings of code lie exactly at pointer.
func warningsAt(diags []ir.Diagnostic, code, pointer string) int {
	count := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == code && diagnostic.Severity == ir.SeverityWarning && string(diagnostic.Provenance.Pointer) == pointer {
			count++
		}
	}
	return count
}
