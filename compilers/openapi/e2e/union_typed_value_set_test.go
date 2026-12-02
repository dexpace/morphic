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
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// typedSetSpellings writes the value set set beside the union union in the
// spellings a value set and a union of typed branches have: flat beside a
// string type, bare, beside an allOf of a $ref to a string, and on an entry of
// that allOf. They are spellings of a body, a string written three ways, where
// openapitest.Spellings writes one body in many places, and each is held to the
// result its row says, not to the first, so they stay apart from it.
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
func typedSetRows(cases map[string][2]string) []openapitest.Row {
	rows := make([]openapitest.Row, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, openapitest.Row{Name: name, Spellings: typedSetSpellings(cases[name][0], cases[name][1])})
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
			openapitest.RequireRowsAlike(t, readings, rows, "")
			for _, row := range rows {
				want := stringMembers("a", "b")
				if row.Name == "OneOfByBounds" {
					want = stringMembers("a", "bb")
				}
				for spelling := range row.Spellings {
					for _, position := range []string{"component", "property"} {
						at := readings[false][row.Name][spelling][position]
						label := fmt.Sprintf("%s %s at the %s", row.Name, spelling, position)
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

// TestUnionBesideValueSet_ABranchSayingMoreThanTheSetIsKept holds that a
// union every member of the enum beside it satisfies is kept where a branch
// writes what the set does not say, a note, an example or an extension, in
// every spelling at 3.0 and 3.1: the position is the enum as written, keeping
// the union once and not the enum, and no member is reported.
func TestUnionBesideValueSet_ABranchSayingMoreThanTheSetIsKept(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		example := "example: zz"
		if version == "3.1.0" {
			example = "examples: [zz]"
		}
		rows := typedSetRows(map[string][2]string{
			"Description": {"enum: [a, b]", "oneOf: [{type: string, description: d}, {type: integer}]"},
			"Extension":   {"enum: [a, b]", "anyOf: [{type: string}, {type: integer, x-bar: 2}]"},
			"Example":     {"enum: [a, b]", "oneOf: [{type: string, " + example + "}, {type: integer}]"},
		})
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "")
			diags := compileTypedSetRows(t, version, rows)
			for _, row := range rows {
				keyword := "openapi:oneOf"
				if row.Name == "Extension" {
					keyword = "openapi:anyOf"
				}
				for spelling := range row.Spellings {
					at := readings[false][row.Name][spelling]["component"]
					label := row.Name + " " + spelling + " at " + version
					require.Equal(t, ir.KindEnum, at.View.Kind, label)
					assert.Equal(t, stringMembers("a", "b"), at.View.Members, label)
					assert.Contains(t, at.View.Kept, keyword, label)
					assert.NotContains(t, at.View.Kept, "openapi:enum", label)
					assert.Empty(t, setReportsBeneath(diags, "/components/schemas/"+row.Name+"_"+spelling), label)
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
	openapitest.RequireRowsAlike(t, readings, rows, "")
	for _, row := range rows {
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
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
// is kept as validation_only, holding the members refused, and the union as
// the rule keeps one beside a body that is no object, and the refused member
// draws one warning at the position, none where it is written. A oneOf
// refuses a member two of its branches admit, which its anyOf twin admits.
func TestUnionBesideValueSet_TypedBranchesRefusingSomeMembersNarrowTheEnum(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set, union string
		members    []string
		kept       ir.UnmodeledReason
		refused    string
	}{
		"NoBranch":    {"enum: [a, b]", "oneOf: [{enum: [a]}, {type: integer}]", stringMembers("a"), ir.ReasonDegradedLowering, `"b"`},
		"NoBranchAny": {"enum: [a, b]", "anyOf: [{enum: [a]}, {type: integer}]", stringMembers("a"), ir.ReasonDegradedLowering, `"b"`},
		"TwoBranches": {"enum: [a, b]", "oneOf: [{type: string}, {enum: [a]}]", stringMembers("b"), ir.ReasonDegradedLowering, `"a"`},
		"Bounds": {"enum: [a, bb, ccc]", "oneOf: [{type: string, maxLength: 1}, {type: string, minLength: 3}]",
			stringMembers("a", "ccc"), ir.ReasonValidationOnly, `"bb"`},
	}
	rows := make([]openapitest.Row, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, openapitest.Row{Name: name, Spellings: typedSetSpellings(cases[name].set, cases[name].union)})
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "")
			diags := compileTypedSetRows(t, version, rows)
			for _, row := range rows {
				expected := cases[row.Name]
				keyword, _, _ := strings.Cut(expected.union, ":")
				for spelling := range row.Spellings {
					for position, prefix := range map[string]string{
						"component": "/components/schemas/" + row.Name + "_" + spelling,
						"property":  "/components/schemas/Props/properties/" + row.Name + "_" + spelling,
					} {
						at := readings[false][row.Name][spelling][position]
						label := fmt.Sprintf("%s %s at the %s", row.Name, spelling, position)
						require.Equal(t, ir.KindEnum, at.View.Kind, label)
						assert.Equal(t, expected.members, at.View.Members, label)
						assert.Equal(t, expected.kept, at.View.Kept["openapi:"+keyword], label)
						assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:enum"], label)
						requireOneReportNaming(t, diags, prefix, label, "the "+keyword+" beside it", expected.refused)
					}
				}
			}
		})
	}
}

// TestUnionBesideValueSet_AMemberTheReaderCannotJudgeLeavesTheUnion holds
// that a union beside an enum refusing no member, some of which the value
// reader cannot judge against it, by a pattern outside the subset it reads, a
// format, a branch writing a
// keyword it does not read, a $ref beside a keyword, or one whose kinds the
// kind-inference policy read, lowers as it does with no judgment, in every
// spelling: no member is dropped or reported, and the node holds or keeps
// both the union and the enum, an Enum holding every member.
func TestUnionBesideValueSet_AMemberTheReaderCannotJudgeLeavesTheUnion(t *testing.T) {
	t.Parallel()
	rows := typedSetRows(map[string][2]string{
		"Pattern":  {"enum: [a, b]", "oneOf: [{pattern: '^(?=a)'}, {type: integer}]"},
		"Unread":   {"enum: [a, b]", "oneOf: [{type: string, not: {const: b}}, {type: integer}]"},
		"Inferred": {"enum: [a, b]", "oneOf: [{properties: {p: {type: string}}}, {type: string}]"},
		"Format":   {"enum: [a, b]", "anyOf: [{type: string, format: uuid}, {type: integer}]"},
		"Sibling":  {"enum: [a, b]", "anyOf: [{$ref: '#/components/schemas/Int', maxLength: 1}, {type: string, maxLength: 0}]"},
	})
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", []string{"T: {type: string}", "Int: {type: integer}"}, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "")
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows {
		keyword := "openapi:oneOf"
		if row.Name == "Format" || row.Name == "Sibling" {
			keyword = "openapi:anyOf"
		}
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
			_, unionKept := at.View.Kept[keyword]
			_, enumKept := at.View.Kept["openapi:enum"]
			assert.True(t, unionKept || at.View.Kind == ir.KindUnion, "%s holds or keeps the union", label)
			assert.True(t, enumKept || at.View.Kind == ir.KindEnum, "%s holds or keeps the enum", label)
			if at.View.Kind == ir.KindEnum {
				assert.Equal(t, stringMembers("a", "b"), at.View.Members, label)
			}
			for _, member := range []string{"/enum/0", "/enum/1"} {
				assert.Zero(t, unsatisfiableAt(diags,
					"/components/schemas/"+row.Name+"_"+spelling+typedSetEntry(spelling)+member), "%s %s", label, member)
			}
		}
	}
}

// TestUnionBesideValueSet_EachBranchIsCountedThreeWays holds that a member is
// judged branch by branch, each saying yes, no or unknown, in every spelling
// at 3.0 and 3.1: a oneOf refuses a member two branches admit or every one
// refuses, and admits one exactly one admits beside no unknown; an anyOf
// admits a member one admits and refuses one every one refuses. A member left
// unknown stays in the Enum, and the refused one draws one warning at the
// position.
func TestUnionBesideValueSet_EachBranchIsCountedThreeWays(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set, union string
		members    []string
		refused    []string
	}{
		"OneOfTwiceBesideUnknown": {"enum: [ab, abcd]", "oneOf: [{maxLength: 3}, {maxLength: 4}, {pattern: '^(?=a)'}]",
			stringMembers("abcd"), []string{`"ab"`}},
		"OneOfNoneOrOnce": {"enum: [abcd, abcde, abcdef]", "oneOf: [{maxLength: 3}, {maxLength: 4}, {minLength: 6, pattern: '^a'}]",
			stringMembers("abcd", "abcdef"), []string{`"abcde"`}},
		"AnyOf": {"enum: [a, ab, abc]", "anyOf: [{maxLength: 1}, {minLength: 3, pattern: '^a'}]",
			stringMembers("a", "abc"), []string{`"ab"`}},
	}
	rows := make([]openapitest.Row, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, openapitest.Row{Name: name, Spellings: typedSetSpellings(cases[name].set, cases[name].union)})
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "")
			diags := compileTypedSetRows(t, version, rows)
			for _, row := range rows {
				expected := cases[row.Name]
				for spelling := range row.Spellings {
					at := readings[false][row.Name][spelling]["component"]
					prefix := "/components/schemas/" + row.Name + "_" + spelling
					label := row.Name + " " + spelling + " at " + version
					require.Equal(t, ir.KindEnum, at.View.Kind, label)
					assert.Equal(t, expected.members, at.View.Members, label)
					assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:enum"], label)
					keyword, _, _ := strings.Cut(expected.union, ":")
					requireOneReportNaming(t, diags, prefix, label, "the "+keyword+" beside it", expected.refused...)
				}
			}
		})
	}
}

// TestUnionBesideValueSet_TypedBranchesRefusingEveryMemberLeaveNoValue holds
// that a union of typed branches refusing every member of the enum beside it
// narrows the position to the closed Enum with no member, in every spelling,
// at 3.0 and 3.1, at a component and at a property: the enum is kept as
// validation_only, holding every member, the union as the rule keeps one
// beside a body that is no object, and one warning at the position names each
// member and the union, none drawn where a member is written. A oneOf refuses
// members two of its branches admit.
func TestUnionBesideValueSet_TypedBranchesRefusingEveryMemberLeaveNoValue(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set, union string
		kept       ir.UnmodeledReason
		named      []string
	}{
		"NoBranch":    {"enum: [a, b]", "oneOf: [{enum: [c]}, {type: integer}]", ir.ReasonDegradedLowering, []string{`"a"`, `"b"`}},
		"NoBranchAny": {"enum: [a, b]", "anyOf: [{enum: [c]}, {type: integer}]", ir.ReasonDegradedLowering, []string{`"a"`, `"b"`}},
		"TwoBranches": {"enum: [a, b]", "oneOf: [{type: string}, {maxLength: 3}]", ir.ReasonValidationOnly, []string{`"a"`, `"b"`}},
		"Bounds": {"enum: [aaaa, bbbb]", "anyOf: [{type: string, maxLength: 3}, {type: integer}]", ir.ReasonDegradedLowering,
			[]string{`"aaaa"`, `"bbbb"`}},
	}
	rows := make([]openapitest.Row, 0, len(cases))
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		rows = append(rows, openapitest.Row{Name: name, Spellings: typedSetSpellings(cases[name].set, cases[name].union)})
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, []string{"T: {type: string}"}, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "")
			diags := compileTypedSetRows(t, version, rows)
			for _, row := range rows {
				expected := cases[row.Name]
				keyword, _, _ := strings.Cut(expected.union, ":")
				for spelling := range row.Spellings {
					for position, prefix := range map[string]string{
						"component": "/components/schemas/" + row.Name + "_" + spelling,
						"property":  "/components/schemas/Props/properties/" + row.Name + "_" + spelling,
					} {
						at := readings[false][row.Name][spelling][position]
						label := fmt.Sprintf("%s %s at the %s", row.Name, spelling, position)
						require.Equal(t, ir.KindEnum, at.View.Kind, label)
						assert.Empty(t, at.View.Members, label)
						assert.True(t, at.View.Closed, label)
						assert.Equal(t, expected.kept, at.View.Kept["openapi:"+keyword], label)
						assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:enum"], label)
						requireOneReportNaming(t, diags, prefix, label, "the "+keyword+" beside it", expected.named...)
					}
				}
			}
		})
	}
}

// TestUnionBesideValueSet_TypedBranchesRefusingTheConstLeaveNoValue holds the
// same of a const, at 3.1, which defines it: the position is the closed Enum
// with no member, keeping the const as validation_only, and one warning at the
// position names the const's value and the union, none drawn at the const.
func TestUnionBesideValueSet_TypedBranchesRefusingTheConstLeaveNoValue(t *testing.T) {
	t.Parallel()
	cases := map[string][2]string{
		"OneOf": {"const: a", "oneOf: [{type: string, minLength: 2}, {type: integer}]"},
		"AnyOf": {"const: a", "anyOf: [{type: string, minLength: 2}, {type: integer}]"},
	}
	rows := typedSetRows(cases)
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", []string{"T: {type: string}"}, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "")
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows {
		keyword, _, _ := strings.Cut(cases[row.Name][1], ":")
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
			require.Equal(t, ir.KindEnum, at.View.Kind, label)
			assert.Empty(t, at.View.Members, label)
			assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:const"], label)
			assert.Equal(t, ir.ReasonDegradedLowering, at.View.Kept["openapi:"+keyword], label)
			prefix := "/components/schemas/" + row.Name + "_" + spelling
			requireOneReportNaming(t, diags, prefix, label, "the "+keyword+" beside it", `"a"`)
		}
	}
}

// TestUnionBesideValueSet_AMixedSetIsJudgedMemberByMember holds that the
// members of an enum of several value types are judged against a oneOf or an
// anyOf of typed branches beside it, in every placement openapitest.Spellings
// gives the enum and the union, each held to the flat one: the position is
// the Union of the literals of those it does not refuse, a member the reader
// cannot judge among them, or, where it refuses every one, the untyped closed
// Enum with no member; either way one warning at the position names the
// refused members. The enum and the union are kept.
func TestUnionBesideValueSet_AMixedSetIsJudgedMemberByMember(t *testing.T) {
	t.Parallel()
	stringAndOne := []string{fmt.Sprint(ir.Value{Kind: ir.ValueString, String: "a"}), fmt.Sprint(ir.Value{Kind: ir.ValueNumber, Number: "1"})}
	cases := map[string]struct {
		set, branches string
		kept          []string
		refused       []string
	}{
		"OneRefused":   {"enum: [a, 1, true]", "[{type: string}, {type: integer}]", stringAndOne, []string{"true"}},
		"EveryRefused": {"enum: [a, 1]", "[{type: string, minLength: 2}, {type: integer, minimum: 5}]", nil, []string{`"a"`, "1"}},
		"Unknown":      {"enum: [a, 1, true]", "[{type: string, pattern: '^(?=a)'}, {type: integer}]", stringAndOne, []string{"true"}},
	}
	written := map[string][2]string{}
	for name, row := range cases {
		for _, keyword := range []string{"oneOf", "anyOf"} {
			written[name+"_"+keyword] = [2]string{row.set, keyword + ": " + row.branches}
		}
	}
	rows := openapitest.Rows(written)
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", nil, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows {
		name, keyword, _ := strings.Cut(row.Name, "_")
		expected := cases[name]
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
			assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:enum"], label)
			assert.Contains(t, at.View.Kept, "openapi:"+keyword, label)
			if expected.kept == nil {
				require.Equal(t, ir.KindEnum, at.View.Kind, label)
				assert.Empty(t, at.View.Members, label)
				assert.True(t, at.View.Closed, label)
				assert.Equal(t, ir.PrimitiveAny, at.View.ValueType, label)
			} else {
				require.Equal(t, ir.KindUnion, at.View.Kind, label)
				assert.Equal(t, expected.kept, variantMembers(at.View), label)
			}
			requireOneReportNaming(t, diags, "/components/schemas/"+row.Name+"_"+spelling, label, "the "+keyword+" beside it",
				expected.refused...)
		}
	}
}

// variantMembers is the value of each Literal the Union view holds, in order.
func variantMembers(view bodyView) []string {
	var out []string
	for _, variant := range view.Variants {
		out = append(out, variant.Members...)
	}
	return out
}

// setReportsBeneath is the unsatisfiable-schema warnings at or beneath
// pointer that report members of a value set a union refuses.
func setReportsBeneath(diags []ir.Diagnostic, pointer string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Code == diag.UnsatisfiableSchema && (at == pointer || strings.HasPrefix(at, pointer+"/")) &&
			strings.Contains(diagnostic.Message, "value set") {
			out = append(out, diagnostic)
		}
	}
	return out
}

// requireOneReportNaming holds the reports of a value set's refused members
// at or beneath pointer to one, at pointer itself, whose message names union,
// the union refusing the set, and each of members, however the spelling
// placed the set and the union.
func requireOneReportNaming(t *testing.T, diags []ir.Diagnostic, pointer, label, union string, members ...string) {
	t.Helper()
	reports := setReportsBeneath(diags, pointer)
	require.Len(t, reports, 1, "%s draws one report", label)
	assert.Equal(t, pointer, string(reports[0].Provenance.Pointer), "%s reports at the position", label)
	assert.Contains(t, reports[0].Message, union, label)
	for _, member := range members {
		assert.Contains(t, reports[0].Message, member+" satisfies", label)
	}
}

// referencedUnion and referencedAnyOf are unions the rows of
// TestUnionBesideValueSet_AUnionARefNamesNarrowsAlike name by $ref.
const (
	referencedUnion = "U: {oneOf: [{type: integer}, {type: number}]}"
	referencedAnyOf = "V: {anyOf: [{type: string, minLength: 2}, {type: boolean}]}"
)

// TestUnionBesideValueSet_AUnionARefNamesNarrowsAlike holds that a value set
// is judged against a union a $ref it is conjoined with names, beside it at
// 3.1 or as an allOf entry, as against one written beside it, which the twin
// row writes in every placement openapitest.Spellings gives, held to the flat
// one: the position is the Enum of the members not refused, or, refused
// whole, the closed Enum with no member; either way one warning at the
// position names the refused members, and each refusing union where several
// refuse. Rows writing a $ref are written by hand.
func TestUnionBesideValueSet_AUnionARefNamesNarrowsAlike(t *testing.T) {
	t.Parallel()
	refU, refV := "{$ref: '#/components/schemas/U'}", "{$ref: '#/components/schemas/V'}"
	twin := openapitest.Row{Name: "Twin", Spellings: openapitest.Spellings("enum: [1, 1.5]", "oneOf: [{type: integer}, {type: number}]")}
	rows := []openapitest.Row{
		twin,
		{Name: "TwinRef", Spellings: map[string]string{
			"Ref":   "{$ref: '#/components/schemas/U', enum: [1, 1.5]}",
			"AllOf": "{enum: [1, 1.5], allOf: [" + refU + "]}",
		}},
		{Name: "Whole", Spellings: map[string]string{
			"Ref":   "{$ref: '#/components/schemas/U', enum: [1, 2]}",
			"AllOf": "{enum: [1, 2], allOf: [" + refU + "]}",
		}},
		{Name: "Both", Spellings: map[string]string{
			"AllOf": "{enum: [a, bb], oneOf: [{type: string, maxLength: 1}, {type: integer}], allOf: [" + refV + "]}",
		}},
	}
	shared := []string{referencedUnion, referencedAnyOf}
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows[:1], "Flat")
	openapitest.RequireRowsAlike(t, readings, rows[1:], "")
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows[:2] {
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
			require.Equal(t, ir.KindEnum, at.View.Kind, label)
			assert.Equal(t, []string{fmt.Sprint(ir.Value{Kind: ir.ValueNumber, Number: "1.5"})}, at.View.Members, label)
			assert.Equal(t, ir.ReasonValidationOnly, at.View.Kept["openapi:enum"], label)
			requireOneReportNaming(t, diags, "/components/schemas/"+row.Name+"_"+spelling, label, "the oneOf", "1")
		}
	}
	for spelling := range rows[2].Spellings {
		at := readings[false]["Whole"][spelling]["component"]
		require.Equal(t, ir.KindEnum, at.View.Kind, spelling)
		assert.Empty(t, at.View.Members, spelling)
		assert.Contains(t, at.View.Kept, "openapi:$ref", spelling)
		requireOneReportNaming(t, diags, "/components/schemas/Whole_"+spelling, spelling, "the oneOf a $ref it is conjoined with names", "1", "2")
	}
	at := readings[false]["Both"]["AllOf"]["component"]
	require.Equal(t, ir.KindEnum, at.View.Kind)
	assert.Empty(t, at.View.Members)
	requireOneReportNaming(t, diags, "/components/schemas/Both_AllOf", "Both", "every union", `"a"`, `"bb"`)
	message := setReportsBeneath(diags, "/components/schemas/Both_AllOf")[0].Message
	assert.Contains(t, message, `"a" satisfies none of the branches of the anyOf a $ref it is conjoined with names`)
	assert.Contains(t, message, `"bb" satisfies none of the branches of the oneOf beside it`)
}

// TestUnionBesideValueSet_ARefusalIsReportedOnceAtThePosition holds that the
// members a union refuses draw one warning, at the position, however the
// value set and the union are written: in every placement openapitest.Spellings
// gives a set split over two enums both writing the refused member, either
// order among them, and the union behind a $ref, written by hand. No warning
// sits where a member is written, so where one sits turns on no order.
func TestUnionBesideValueSet_ARefusalIsReportedOnceAtThePosition(t *testing.T) {
	t.Parallel()
	split := openapitest.Except(openapitest.Spellings("oneOf: [{type: integer}, {type: number}]", "enum: [1, 1.5]", "enum: [1, 1.5, 2]"),
		"two enums written together are one mapping writing a key twice, which no document holds",
		"Flat", "Entry", "UnionEntry", "OneEntry", "Beside", "EntryRev", "Deep", "DeepTwice", "OneEntryUnionEntry", "EntryPartsRev",
		"FlatPartsRev")
	besideMixed := "the set the election takes is kept where it is written, beside the allOf or on an entry, and the two " +
		"placements writing one enum beside it write a different one there, so each is held to itself"
	rows := []openapitest.Row{
		{Name: "Once", Spellings: openapitest.Except(split, besideMixed, "Mixed", "MixedRev")},
		{Name: "OnceBeside", Spellings: maps.Collect(func(yield func(string, string) bool) {
			for _, name := range []string{"Mixed", "MixedRev"} {
				if !yield(name, split[name]) {
					return
				}
			}
		})},
		{Name: "OnceRef", Spellings: map[string]string{
			"Ref": "{allOf: [{$ref: '#/components/schemas/U'}, {enum: [1, 1.5]}, {enum: [1, 1.5, 2]}]}",
		}},
	}
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", []string{referencedUnion}, rows)
	openapitest.RequireRowsAlike(t, readings, rows[:1], "Split")
	openapitest.RequireRowsAlike(t, readings, rows[1:], "")
	diags := compileTypedSetRows(t, "3.1.0", rows)
	for _, row := range rows {
		for spelling := range row.Spellings {
			at := readings[false][row.Name][spelling]["component"]
			label := row.Name + " " + spelling
			require.Equal(t, ir.KindEnum, at.View.Kind, label)
			assert.Equal(t, []string{fmt.Sprint(ir.Value{Kind: ir.ValueNumber, Number: "1.5"})}, at.View.Members, label)
			requireOneReportNaming(t, diags, "/components/schemas/"+row.Name+"_"+spelling, label, "the oneOf", "1")
		}
	}
}

// compileTypedSetRows compiles rows at version beside a string T, as
// compileSpellingRowsWith writes them, and returns the diagnostics.
func compileTypedSetRows(t *testing.T, version string, rows []openapitest.Row) []ir.Diagnostic {
	t.Helper()
	schemas := []string{"T: {type: string}", "Int: {type: integer}", referencedUnion, referencedAnyOf}
	var properties []string
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
			schemas = append(schemas, row.Name+"_"+spelling+": "+row.Spellings[spelling])
			properties = append(properties, row.Name+"_"+spelling+": "+row.Spellings[spelling])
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
