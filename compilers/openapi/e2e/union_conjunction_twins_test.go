// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// policies are the nullable-inference policy on and off, by name.
var policies = map[string]openapi.Options{
	"on":  {},
	"off": {NullableInference: openapi.NullableInference{Disabled: true}},
}

// stringOrNull is a string admitting null as version spells it.
func stringOrNull(version string) string {
	if version == "3.0.3" {
		return "type: string, nullable: true"
	}
	return "type: [string, 'null']"
}

// TestUnionBesideBody_OneLiveBranchIsThePosition holds that a union beside a
// string body, one branch of which alone lives, lowers to that branch
// conjoined with the string, not a Union of one variant, in every spelling, at
// 3.0 and 3.1, under either policy where the body admits null: a format is its
// primitive, a branch writing a bound its own node beneath the body's bound,
// its format one whose value is the text, and a $ref the node it names. The union is kept once, as degraded_lowering,
// with the one warning naming its dead branch.
func TestUnionBesideBody_OneLiveBranchIsThePosition(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		rows := openapitest.Rows(map[string][2]string{
			"Format":  {"type: string", "oneOf: [{type: integer}, {format: uuid}]"},
			"Bounded": {"type: string, maxLength: 9", "oneOf: [{type: integer}, {format: email, minLength: 2}]"},
			"Ref":     {"type: string", "anyOf: [{type: boolean}, {$ref: '#/components/schemas/S'}]"},
			"Null":    {stringOrNull(version), "oneOf: [{type: integer}, {format: uuid}]"},
		})
		for policy, options := range policies {
			t.Run(version+"/"+policy, func(t *testing.T) {
				t.Parallel()
				readings := compileSpellingRowsWith(t, options, version, []string{"S: {type: string, description: s}"}, rows)
				openapitest.RequireRowsAlike(t, readings, rows, "Flat")
				for row, base := range map[string]string{"Format": "uuid", "Ref": "component S", "Null": "uuid"} {
					view := readings[false][row]["Flat"]["component"].View
					require.Equal(t, ir.KindScalar, view.Kind, "%s is its one live branch's node, no Union", row)
					require.NotNil(t, view.Base, row)
					assert.Equal(t, base, view.Base.Ref, row)
					assert.Len(t, view.Kept, 1, "%s keeps its union once", row)
					assert.Equal(t, row == "Null", view.Nullable, "%s admits null as its body does", row)
				}
				bounded := readings[false]["Bounded"]["Flat"]["component"].View
				require.Equal(t, ir.KindScalar, bounded.Kind)
				assert.JSONEq(t, `{"maxLength":9,"uniqueItems":false}`, bounded.Constraints, "the body's bound is the position's")
				require.NotNil(t, bounded.Base)
				assert.JSONEq(t, `{"minLength":2,"uniqueItems":false}`, bounded.Base.Constraints, "the branch's is its own node's")
				for _, row := range rows {
					findings := readings[false][row.Name]["Flat"]["component"].Findings
					assert.Contains(t, findings, "warning "+diag.UnsatisfiableSchema, "%s names its dead branch", row.Name)
				}
			})
		}
	}
}

// nullBranch is a branch admitting null alone as version spells it.
func nullBranch(version string) string {
	if version == "3.0.3" {
		return "type: object, enum: [null], nullable: true"
	}
	return "type: 'null'"
}

// TestUnionBesideBody_ALoneNullBranchLiftsOntoTheObject holds that a union of
// null branches alone beside an object keeping null out lowers, in every
// spelling and at 3.0 and 3.1, with the nullable-inference policy on, to the
// object's Model behind a reference admitting null that the policy marks, its
// members staying members, the union said and the branch's info at it, with no
// warning; what a branch writes beside its null, and a union passed over, are
// kept on the Model. With the policy off the null branch is dead: the Model
// keeps the union, and the schema draws the warning that no instance
// satisfies it.
func TestUnionBesideBody_ALoneNullBranchLiftsOntoTheObject(t *testing.T) {
	t.Parallel()
	const object = "type: object, properties: {a: {type: string}}"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		null := nullBranch(version)
		rows := openapitest.Rows(map[string][2]string{
			"Lone":       {object, "oneOf: [{" + null + "}]"},
			"Described":  {object, "oneOf: [{" + null + ", description: none}]"},
			"PassedOver": {object, "oneOf: [{" + null + "}], anyOf: [{" + null + "}, {type: object, required: [a]}]"},
		})
		for policy, options := range policies {
			t.Run(version+"/"+policy, func(t *testing.T) {
				t.Parallel()
				readings := compileSpellingRowsWith(t, options, version, nil, rows)
				openapitest.RequireRowsAlike(t, readings, rows, "Flat")
				for _, row := range []string{"Lone", "Described", "PassedOver"} {
					flat := readings[false][row]["Flat"]["component"]
					require.Equal(t, ir.KindModel, flat.View.Kind, "%s is its object", row)
					assert.Equal(t, []string{"a"}, flat.View.Properties, "%s: its members stay members", row)
					if policy == "off" {
						assert.False(t, flat.View.Nullable, row)
						assert.Equal(t, ir.ReasonDegradedLowering, flat.View.Kept["openapi:oneOf"], "%s keeps its union", row)
						assert.Contains(t, flat.Findings, "warning "+diag.UnsatisfiableSchema, row)
						continue
					}
					assert.True(t, flat.View.Nullable, "%s admits the lifted null", row)
					assert.NotContains(t, flat.View.Kept, "openapi:oneOf", "%s: the lifted union is said", row)
					assert.Contains(t, flat.Findings, "info "+diag.InferredNullable, row)
					assert.NotContains(t, flat.Findings, "warning "+diag.UnsatisfiableSchema, row)
				}
				if policy == "on" {
					described := readings[false]["Described"]["Flat"]["component"].View
					assert.Equal(t, ir.ReasonNoIRHome, described.Kept["openapi:oneOf/0"], "the branch's description is kept")
					passed := readings[false]["PassedOver"]["Flat"]["component"].View
					assert.Contains(t, passed.Kept, "openapi:anyOf", "the union passed over is kept")
				}
			})
		}
	}
}

// TestUnionBesideBody_ATypeListBranchIsSplitByKind holds that a branch listing
// several types beside a body split by kind is distributed over its kinds in
// every spelling, at 3.1 and 3.2, where a type list is written, and under
// either policy: its variant is a Union of one node per type, the object's a
// model composing the body's object keywords, a string's holding the body's
// string bounds over the branch's own string node, which keeps what the
// branch writes of strings, and a null listed is the variant's. No string the
// source admits is left without a variant admitting it.
func TestUnionBesideBody_ATypeListBranchIsSplitByKind(t *testing.T) {
	t.Parallel()
	const body = "properties: {a: {type: string}}, minLength: 3"
	rows := openapitest.Rows(map[string][2]string{
		"ObjectString": {body, "oneOf: [{type: [object, string]}, {type: integer}]"},
		"OwnBound":     {body, "oneOf: [{type: [string, integer], maxLength: 5, description: d}, {type: object}]"},
		"Null":         {body, "oneOf: [{type: [object, string, 'null']}, {type: integer}]"},
	})
	for _, version := range []string{"3.1.0", "3.2.0"} {
		for policy, options := range policies {
			t.Run(version+"/"+policy, func(t *testing.T) {
				t.Parallel()
				readings := compileSpellingRowsWith(t, options, version, nil, rows)
				openapitest.RequireRowsAlike(t, readings, rows, "Flat")
				for _, row := range []string{"ObjectString", "Null"} {
					union := readings[false][row]["Flat"]["component"].View
					require.Equal(t, ir.KindUnion, union.Kind, row)
					require.Len(t, union.Variants, 2, row)
					assert.Equal(t, "integer", union.Variants[1].Ref, row)
					listed := union.Variants[0]
					assert.Equal(t, row == "Null", listed.Nullable, "%s: the listed null is the variant's", row)
					require.Equal(t, ir.KindUnion, listed.Kind, "%s: the list is split by its kinds", row)
					require.Len(t, listed.Variants, 2, row)
					assert.Equal(t, ir.KindModel, listed.Variants[0].Kind, row)
					assert.Equal(t, []string{"a"}, listed.Variants[0].Properties, "%s: the object composes the body's members", row)
					assert.Equal(t, ir.KindScalar, listed.Variants[1].Kind, row)
					assert.JSONEq(t, `{"minLength":3,"uniqueItems":false}`, listed.Variants[1].Constraints, "%s: the string holds the body's bound", row)
					assert.Empty(t, union.Kept, "%s keeps nothing: every keyword has its kind", row)
				}
				own := readings[false]["OwnBound"]["Flat"]["component"].View.Variants[0]
				require.Equal(t, ir.KindUnion, own.Kind)
				require.Len(t, own.Variants, 2)
				assert.Equal(t, "integer", own.Variants[1].Ref)
				require.NotNil(t, own.Variants[0].Base, "the string variant is over the branch's own string")
				assert.JSONEq(t, `{"maxLength":5,"uniqueItems":false}`, own.Variants[0].Base.Constraints, "the branch's own bound is kept")
			})
		}
	}
}

// refBodyShared are the components the $ref-body rows name: the body's
// scalar, a uuid and a patterned string a branch names, and the allOf of the
// body and each branch, whose lowering each variant is.
var refBodyShared = []string{
	"B: {type: string, maxLength: 40}",
	"U: {type: string, format: uuid}",
	"C: {type: string, pattern: '^c'}",
	"TwinUuid: {allOf: [{$ref: '#/components/schemas/B'}, {format: uuid}]}",
	"TwinFoo: {allOf: [{$ref: '#/components/schemas/B'}, {format: foo}]}",
	"TwinU: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/U'}]}",
	"TwinC: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C'}]}",
	"TwinDate: {allOf: [{$ref: '#/components/schemas/B'}, {format: date}]}",
	"TwinTypedUuid: {allOf: [{$ref: '#/components/schemas/B'}, {type: string}, {format: uuid}]}",
	"TwinTypedShort: {allOf: [{$ref: '#/components/schemas/B'}, {type: string}, {minLength: 2}]}",
	"TwinDescribedC: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C', description: c}]}",
	"TwinBoundedU: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/U', maxLength: 3}]}",
}

// refBodyTwins names, for each $ref-body row, the twin of each of its
// branches: the allOf of the body and that branch, written as a component.
var refBodyTwins = map[string][]string{
	"Formats": {"TwinUuid", "TwinFoo"}, "Refs": {"TwinU", "TwinC"}, "Bounded": {"TwinUuid", "TwinDate"},
	"Typed": {"TwinTypedUuid", "TwinTypedShort"}, "RefSiblings": {"TwinDescribedC", "TwinBoundedU"},
}

// sameNode holds got, a variant's view, to want, the view of the node its
// allOf twin lowers to, in all but where each stands.
func sameNode(t *testing.T, want, got bodyView, label string) {
	t.Helper()
	want.Space, got.Space, want.Nullable, got.Nullable = "", "", false, false
	assert.Equal(t, want, got, "%s lowers as its allOf twin", label)
}

// TestUnionBesideBody_ARefBodyConjoinsEachBranchAsItsAllOf holds that a union
// beside a body holding one $ref to a scalar is a Union of the branches, each
// lowered as the allOf of the body and the branch lowers, in every spelling,
// at 3.0 and 3.1: a recognized format the primitive it elects with the $ref
// kept, an unrecognized one restricting the target, a $ref branch, one
// writing beside its $ref too, the one of the two $refs the election keeps,
// and a type beside the body's $ref in each variant. The target's bounds stay
// its own; the Union keeps the body's length, which binds no uuid's text.
func TestUnionBesideBody_ARefBodyConjoinsEachBranchAsItsAllOf(t *testing.T) {
	t.Parallel()
	const body = "$ref: '#/components/schemas/B'"
	rows := openapitest.Rows(map[string][2]string{
		"Formats":     {body, "oneOf: [{format: uuid}, {format: foo}]"},
		"Refs":        {body, "anyOf: [{$ref: '#/components/schemas/U'}, {$ref: '#/components/schemas/C'}]"},
		"Bounded":     {body + ", maxLength: 5", "oneOf: [{format: uuid}, {format: date}]"},
		"Typed":       {body + ", type: string", "anyOf: [{format: uuid}, {minLength: 2}]"},
		"RefSiblings": {body, "oneOf: [{$ref: '#/components/schemas/C', description: c}, {$ref: '#/components/schemas/U', maxLength: 3}]"},
	})
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, refBodyShared, rows)
			forgiveLaterVersion(t, version, readings, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
			doc := compileRefTwins(t, version)
			for row, names := range refBodyTwins {
				union := readings[false][row]["Flat"]["component"].View
				require.Equal(t, ir.KindUnion, union.Kind, row)
				require.Len(t, union.Variants, len(names), row)
				assert.Empty(t, union.Constraints, "%s: the target's bounds stay its own, the body's bind no variant's value", row)
				if row == "Bounded" {
					assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:maxLength": ir.ReasonNoIRHome}, union.Kept, "%s: the Union keeps the body's length", row)
				} else {
					assert.Empty(t, union.Kept, "%s: each variant conjoins the body", row)
				}
				for i, name := range names {
					sameNode(t, viewOfComponent(doc, name, ""), union.Variants[i], row+" "+name)
				}
			}
		})
	}
}

// TestUnionBesideBody_ARefBodyConjoinsWhereverItsConjunctsNest holds that a
// union beside a body holding one $ref to a scalar lowers as written flat
// wherever the body's conjuncts stand, at 3.0 and 3.1: on the one entry
// writing the $ref, a type, a note and a bound beside the union, with the
// bound in an allOf of the union's own entry, and with the $ref there.
func TestUnionBesideBody_ARefBodyConjoinsWhereverItsConjunctsNest(t *testing.T) {
	t.Parallel()
	const ref, union = "$ref: '#/components/schemas/B'", "oneOf: [{format: uuid}, {format: date}]"
	rows := []openapitest.Row{{Name: "Nested", Spellings: map[string]string{
		"Flat":         "{" + ref + ", type: string, description: d, " + union + ", maxLength: 5}",
		"OneEntry":     "{allOf: [{" + ref + ", type: string, description: d, " + union + ", maxLength: 5}]}",
		"BoundInEntry": "{allOf: [{" + ref + "}, {type: string, description: d, " + union + ", allOf: [{maxLength: 5}]}]}",
		"RefInEntry":   "{allOf: [{type: string, description: d, " + union + ", allOf: [{" + ref + "}]}], maxLength: 5}",
	}}}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, refBodyShared, rows)
			forgiveLaterVersion(t, version, readings, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
			union := readings[false]["Nested"]["Flat"]["component"].View
			require.Equal(t, ir.KindUnion, union.Kind)
			assert.Len(t, union.Variants, 2)
		})
	}
}

// compileRefTwins compiles refBodyShared at version.
func compileRefTwins(t *testing.T, version string) *ir.Document {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{
		{Path: "twins.yaml", Data: []byte(admissionSpec(version, "", refBodyShared...))},
	}, compilers.Options{})
	require.NoError(t, err)
	requireVerifies(t, doc, diags)
	return doc
}

// TestUnionBesideBody_AUnionOfValueSetsIsTheEnumTheBodyAdmits holds that a
// union whose branches are all value sets, beside a body, is one value-set
// conjunct in every spelling, at 3.0 and 3.1: the Enum of an anyOf's members,
// or of those one branch of a oneOf alone holds, JSON equality making 2 and
// 2.0 one, that the body admits, typed by them, holding the body's bounds. A
// member the body refuses is dropped and reported; a pattern the value reader
// does not read leaves the member in, the bound kept. The union is kept once, as validation logic but beside a branch
// holding no member, which degrades it.
func TestUnionBesideBody_AUnionOfValueSetsIsTheEnumTheBodyAdmits(t *testing.T) {
	t.Parallel()
	rows := openapitest.Rows(map[string][2]string{
		"AnyOfStrings":  {"type: string", "anyOf: [{enum: [a, b]}, {enum: [b, c]}]"},
		"OneOfStrings":  {"type: string", "oneOf: [{enum: [a, b]}, {enum: [b]}]"},
		"Numbers":       {"type: number", "oneOf: [{enum: [1, 2]}, {enum: [2.0, 3]}]"},
		"Refused":       {"type: string, maxLength: 1", "oneOf: [{enum: [a]}, {enum: [bb]}]"},
		"Bounded":       {"type: number, minimum: 2", "anyOf: [{const: 1}, {enum: [2, 3]}]"},
		"Pattern":       {"type: string, pattern: '^a'", "anyOf: [{enum: [ab]}, {enum: [b]}]"},
		"PatternUnread": {"type: string, pattern: '^(?=a)'", "anyOf: [{enum: [ab]}, {enum: [b]}]"},
	})
	text := func(values ...string) []string {
		out := make([]string, 0, len(values))
		for _, v := range values {
			out = append(out, fmt.Sprint(ir.Value{Kind: ir.ValueString, String: v}))
		}
		return out
	}
	numbers := func(values ...string) []string {
		out := make([]string, 0, len(values))
		for _, v := range values {
			out = append(out, fmt.Sprint(ir.Value{Kind: ir.ValueNumber, Number: ir.BigVal(v)}))
		}
		return out
	}
	want := map[string]struct {
		members     []string
		constraints string
		kept        ir.UnmodeledReason
		refused     bool
	}{
		"AnyOfStrings":  {text("a", "b", "c"), "", ir.ReasonValidationOnly, false},
		"OneOfStrings":  {text("a"), "", ir.ReasonDegradedLowering, false},
		"Numbers":       {numbers("1", "3"), "", ir.ReasonValidationOnly, false},
		"Refused":       {text("a"), `{"maxLength":1,"uniqueItems":false}`, ir.ReasonDegradedLowering, true},
		"Bounded":       {numbers("2", "3"), `{"min":"2","uniqueItems":false}`, ir.ReasonDegradedLowering, true},
		"Pattern":       {text("ab"), `{"pattern":"^a","uniqueItems":false}`, ir.ReasonDegradedLowering, true},
		"PatternUnread": {text("ab", "b"), `{"pattern":"^(?=a)","uniqueItems":false}`, ir.ReasonValidationOnly, false},
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			readings := compileSpellingRowsWith(t, openapi.Options{}, version, nil, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
			for row, expected := range want {
				flat := readings[false][row]["Flat"]["component"]
				require.Equal(t, ir.KindEnum, flat.View.Kind, row)
				assert.Equal(t, expected.members, flat.View.Members, row)
				if expected.constraints != "" {
					assert.JSONEq(t, expected.constraints, flat.View.Constraints, row)
				}
				require.Len(t, flat.View.Kept, 1, "%s keeps the union once", row)
				for _, reason := range flat.View.Kept {
					assert.Equal(t, expected.kept, reason, row)
				}
				assert.Equal(t, expected.refused, slices.Contains(flat.Findings, "warning "+diag.UnsatisfiableSchema),
					"%s reports a refused member", row)
			}
		})
	}
}

// flatEnumRows are the unions of value sets beside a body whose members span
// two kinds or hold null, under a oneOf and an anyOf, each a body, a union and
// the members a flat enum beside that body lists for them, in every spelling
// (conjunctionSpellings), and each one's flat twin, a row of its own.
func flatEnumRows(version string) (rows, twins []openapitest.Row) {
	null := stringOrNull(version)
	cases := map[string][3]string{
		"MixedOneOf": {"maxLength: 3", "oneOf: [{enum: [a]}, {enum: [1]}]", "[a, 1]"},
		"MixedAnyOf": {"maxLength: 3", "anyOf: [{enum: [a, 1]}, {enum: [b, 1]}]", "[a, 1, b]"},
		"NullOneOf":  {null, "oneOf: [{enum: [a]}, {enum: [null]}]", "[a, null]"},
		"NullAnyOf":  {null, "anyOf: [{enum: [a, null]}, {enum: [b]}]", "[a, null, b]"},
		"BothOneOf":  {"maxLength: 3", "oneOf: [{enum: [a, null]}, {enum: [1]}]", "[a, null, 1]"},
		"BothAnyOf":  {"maxLength: 3", "anyOf: [{enum: [a]}, {enum: [1, null]}]", "[a, 1, null]"},
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		written := cases[name]
		rows = append(rows, openapitest.Row{Name: name, Spellings: openapitest.Spellings(written[0], openapitest.SplitKeywords(written[1])...)})
		twins = append(twins, openapitest.Row{Name: "Twin" + name, Spellings: map[string]string{"Flat": "{" + written[0] + ", enum: " + written[2] + "}"}})
	}
	return rows, twins
}

// asFlatTwin is view as its flat twin's is compared: the union it keeps aside,
// and each variant's namespace, a Literal minted for a union's member where an
// enum's own is hoisted.
func asFlatTwin(view bodyView) bodyView {
	view.Kept = nil
	view.Variants = slices.Clone(view.Variants)
	for i := range view.Variants {
		view.Variants[i].Space = ""
	}
	return view
}

// withInfo is findings, as findingsBeneath lists them, with info among them
// once.
func withInfo(findings []string, info string) []string {
	infos := []string{info}
	var others []string
	for _, finding := range findings {
		if strings.HasPrefix(finding, "info ") {
			infos = append(infos, finding)
			continue
		}
		others = append(others, finding)
	}
	slices.Sort(infos)
	return slices.Concat(slices.Compact(infos), others)
}

// TestUnionBesideBody_AUnionOfValueSetsLowersAsItsFlatEnum holds that a union
// whose branches are all value sets, beside a body, lowers as the flat enum of
// the members the body admits lowers, in every spelling, at 3.0 and 3.1 under
// either policy, members spanning a string and a number or holding null:
// two kinds make the Union of literals a mixed enum does, and a null is the
// reference's as beside an enum listing it. The union is kept once, as
// validation logic, the findings alike.
func TestUnionBesideBody_AUnionOfValueSetsLowersAsItsFlatEnum(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		rows, twins := flatEnumRows(version)
		for policy, options := range policies {
			t.Run(version+"/"+policy, func(t *testing.T) {
				t.Parallel()
				readings := compileSpellingRowsWith(t, options, version, nil, slices.Concat(rows, twins))
				openapitest.RequireRowsAlike(t, readings, rows, "Flat")
				for _, row := range rows {
					for _, position := range []string{"component", "property"} {
						got := readings[false][row.Name]["Flat"][position]
						want := readings[false]["Twin"+row.Name]["Flat"][position]
						if diff := cmp.Diff(asFlatTwin(want.View), asFlatTwin(got.View)); diff != "" {
							t.Errorf("%s at the %s lowers as its flat enum (-twin +union):\n%s", row.Name, position, diff)
						}
						kept := "anyOf"
						if strings.HasSuffix(row.Name, "OneOf") {
							kept = "oneOf"
						}
						assert.Equal(t, withInfo(want.Findings, "info "+diag.ValidationOnlyKeyword), got.Findings,
							"%s at the %s draws its flat enum's findings and the kept union's", row.Name, position)
						assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:" + kept: ir.ReasonValidationOnly}, got.View.Kept,
							"%s keeps its union once", row.Name)
					}
				}
			})
		}
	}
}
