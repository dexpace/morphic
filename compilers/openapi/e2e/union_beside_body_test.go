// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// unionBodies are the bodies a union is written beside, by version: an object,
// a string with and without a bound, a string or null, an array, an object or
// null, an object or a string, a $ref to an object, and notes alone.
func unionBodies(version string) map[string]string {
	bodies := map[string]string{
		"obj": "type: object, properties: {a: {type: string}}", "str": "type: string",
		"strB": "type: string, maxLength: 9", "strN": "type: [string, 'null']",
		"arr": "type: array, items: {type: string}", "objN": "type: [object, 'null'], properties: {a: {type: string}}",
		"objS": "type: [object, string]", "ref": "$ref: '#/components/schemas/O'", "notes": "description: d",
	}
	if version == "3.0.3" {
		bodies["strN"] = "type: string, nullable: true"
		bodies["objN"] = "type: object, nullable: true, properties: {a: {type: string}}"
		delete(bodies, "objS")
	}
	return bodies
}

// besideUnions are the unions written beside each body, by version: one
// restating a string, formats alone, a string or an object, two objects, two
// narrowings, null alone, an object or null, and a oneOf with an anyOf.
func besideUnions(version string) map[string]string {
	null := "{type: 'null'}"
	if version == "3.0.3" {
		null = "{type: object, enum: [null], nullable: true}"
	}
	return map[string]string{
		"restate": "oneOf: [{type: string}]", "formats": "oneOf: [{format: uuid}, {format: email}]",
		"strObj": "oneOf: [{type: string}, {$ref: '#/components/schemas/A'}]",
		"objs":   "oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]",
		"narrow": "oneOf: [{required: [a]}, {required: [b]}]", "null1": "oneOf: [" + null + "]",
		"refNull": "oneOf: [{$ref: '#/components/schemas/A'}, " + null + "]",
		"pair":    "oneOf: [{type: string}, {type: integer}], anyOf: [{type: integer}, {type: boolean}]",
	}
}

// besideShared are the components the bodies and unions above name.
var besideShared = []string{
	"A: {type: object, properties: {x: {type: string}}}",
	"B: {type: object, properties: {y: {type: string}}}",
	"O: {type: object, properties: {a: {type: string}}}",
}

// TestUnionBesideBody_EverySpellingLowersAlike holds that a union, or a oneOf
// with an anyOf, beside each body above lowers to one result in every
// spelling: flat, beside an allOf of the body, on an entry after or before
// it, one allOf deeper, split or one beside the allOf; at a component and a
// property, in either component order, at 3.0, 3.1 and 3.2. A 3.0 $ref's
// siblings read as at 3.1, the flat spelling alone warning of a later
// version. The nullable-inference policy is off: where it widens a $ref
// beside a union is its own question (GitHub #2109), which the rows below
// read with it on.
func TestUnionBesideBody_EverySpellingLowersAlike(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			bodies, unions := unionBodies(version), besideUnions(version)
			cases := map[string][2]string{}
			for body := range bodies {
				for union := range unions {
					cases[body+"_"+union] = [2]string{bodies[body], unions[union]}
				}
			}
			rows := openapitest.Rows(cases)
			off := openapi.Options{NullableInference: openapi.NullableInference{Disabled: true}}
			readings := compileSpellingRowsWith(t, off, version, besideShared, rows)
			forgiveLaterVersion(t, version, readings, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Flat")
		})
	}
}

// requireOneUnsatisfiable holds the findings beneath schema to one
// openapi/unsatisfiable-schema, drawn at union, the pointer of the union
// keyword, whose message names each of names.
func requireOneUnsatisfiable(t *testing.T, diags []ir.Diagnostic, schema, union string, names ...string) {
	t.Helper()
	messages := messagesBeneath(diags, diag.UnsatisfiableSchema, schema)
	require.Len(t, messages, 1, "one report that no instance satisfies %s", schema)
	assert.Equal(t, 1, unsatisfiableAt(diags, union), "the report is at the union keyword")
	for _, name := range names {
		assert.Contains(t, messages[0], name, "the report at %s names %s", union, name)
	}
}

// TestUnionBesideBody_AUnionDeclaringNoShapeIsKeptByAScalarBody holds that a
// union whose branches restate, bound or pattern a string or an array body,
// in every spelling, is the body's node keeping the union as validation logic,
// with one validation-only finding and no warning, at a property as at a
// component: the property is not the union's home (GitHub #2108).
func TestUnionBesideBody_AUnionDeclaringNoShapeIsKeptByAScalarBody(t *testing.T) {
	t.Parallel()
	rows := openapitest.Rows(map[string][2]string{
		"Restate":  {"type: string", "oneOf: [{type: string}]"},
		"Bounds":   {"type: string", "oneOf: [{maxLength: 3}, {minLength: 10}]"},
		"Patterns": {"type: string", "anyOf: [{pattern: '^a'}, {pattern: '^b'}]"},
		"Array":    {"type: array, items: {type: string}", "oneOf: [{minItems: 1}, {maxItems: 3}]"},
	})
	readings := compileSpellingRows(t, nil, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for row, kind := range map[string]ir.TypeKind{
		"Restate": ir.KindScalar, "Bounds": ir.KindScalar, "Patterns": ir.KindScalar, "Array": ir.KindList,
	} {
		flat := readings[false][row]["Flat"]["component"]
		assert.Equal(t, kind, flat.View.Kind, row)
		keyword := "openapi:oneOf"
		if row == "Patterns" {
			keyword = "openapi:anyOf"
		}
		assert.Equal(t, map[string]ir.UnmodeledReason{keyword: ir.ReasonValidationOnly}, flat.View.Kept, row)
		assert.Equal(t, []string{"info " + diag.ValidationOnlyKeyword}, flat.Findings, row)
		for spelling := range openapitest.RowNamed(t, rows, row).Spellings {
			property := readings[false][row][spelling]["property"].View
			assert.Equal(t, kind, property.Kind, "%s %s: the body's node stands at the property", row, spelling)
			assert.Equal(t, ir.ReasonValidationOnly, property.Kept[keyword], "%s %s: and keeps the union", row, spelling)
			assert.Empty(t, property.PropertyKept, "%s %s: the property is no home for it", row, spelling)
		}
	}
}

// TestUnionBesideBody_ADeadBranchBesideAScalarBodyIsReported holds that a
// branch sharing no kind with a string or an array body is dead in every
// spelling: the body's node keeps the whole union once as degraded_lowering,
// with one report at the union keyword naming each dead branch. The first two
// are the golden spec's: a flat oneOf of a string, a number and a boolean
// beside a string, and an anyOf of the same on an entry before a bounded
// string (GitHub #2108, #2089).
func TestUnionBesideBody_ADeadBranchBesideAScalarBodyIsReported(t *testing.T) {
	t.Parallel()
	scalarBranches := "[{type: string}, {type: number}, {type: boolean}]"
	rows := openapitest.Rows(map[string][2]string{
		"Value":  {"description: v, type: string, example: x", "oneOf: " + scalarBranches},
		"Needle": {"maxLength: 1000, type: string", "anyOf: " + scalarBranches},
		"Array":  {"type: array, items: {type: string}", "oneOf: [{minItems: 1}, {type: string}]"},
	})
	readings := compileSpellingRows(t, nil, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for row, want := range map[string]struct {
		kind    ir.TypeKind
		keyword string
		dead    []string
	}{
		"Value":  {ir.KindScalar, "openapi:oneOf", []string{"oneOf/1", "oneOf/2"}},
		"Needle": {ir.KindScalar, "openapi:anyOf", []string{"anyOf/1", "anyOf/2"}},
		"Array":  {ir.KindList, "openapi:oneOf", []string{"oneOf/1"}},
	} {
		flat := readings[false][row]["Flat"]["component"]
		assert.Equal(t, want.kind, flat.View.Kind, row)
		assert.Equal(t, map[string]ir.UnmodeledReason{want.keyword: ir.ReasonDegradedLowering}, flat.View.Kept, row)
		assert.Contains(t, flat.Findings, "warning "+diag.UnsatisfiableSchema, row)
	}
	unions := map[string]string{"Flat": "", "EntryRev": "/allOf/0"}
	for spelling, entry := range unions {
		for row, keyword := range map[string]string{"Value": "oneOf", "Needle": "anyOf"} {
			doc, diags := compileAnnotationSpec(t, "dead", admissionSpec("3.1.0", "", row+": "+openapitest.RowNamed(t, rows, row).Spellings[spelling]))
			require.NotNil(t, doc)
			schema := "/components/schemas/" + row
			requireOneUnsatisfiable(t, diags, schema, schema+entry+"/"+keyword, keyword+"/1", keyword+"/2")
		}
	}
}

// TestUnionBesideBody_ABranchDeclaringShapeBesideAStringMakesAUnion holds that
// live branches of which one writes a format or a $ref beside a string body
// make a Union of the branches conjoined with the body, alike in every
// spelling: formats alone as with the type written, the golden spec's
// references to strings and to formatted strings, and two encodings; the
// body's length, which binds no uuid's or date's text, is kept on the Union
// (GitHub #2108).
func TestUnionBesideBody_ABranchDeclaringShapeBesideAStringMakesAUnion(t *testing.T) {
	t.Parallel()
	shared := []string{
		"C1: {type: string, description: one}", "C2: {type: string, description: two}",
		"V4: {type: string, format: ipv4}", "V6: {type: string, format: ipv6}",
	}
	rows := openapitest.Rows(map[string][2]string{
		"Formats":      {"type: string", "oneOf: [{format: uuid}, {format: date}]"},
		"TypedFormats": {"type: string", "oneOf: [{type: string, format: uuid}, {type: string, format: date}]"},
		"Bounded":      {"type: string, maxLength: 9", "oneOf: [{format: uuid}, {format: date}]"},
		"Codes":        {"type: string", "anyOf: [{$ref: '#/components/schemas/C1'}, {$ref: '#/components/schemas/C2'}]"},
		"Addresses":    {"type: string", "anyOf: [{$ref: '#/components/schemas/V4'}, {$ref: '#/components/schemas/V6'}]"},
		"Encodings":    {"type: string", "anyOf: [{format: ipv4}, {format: ipv6}]"},
	})
	readings := compileSpellingRows(t, shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	view := func(row string) bodyView { return readings[false][row]["Flat"]["component"].View }
	for _, row := range []string{"Formats", "TypedFormats", "Bounded", "Codes", "Addresses", "Encodings"} {
		assert.Equal(t, ir.KindUnion, view(row).Kind, row)
		assert.Len(t, view(row).Variants, 2, row)
	}
	assert.Equal(t, view("TypedFormats").Variants, view("Formats").Variants, "a format alone is its flat twin")
	assert.Empty(t, view("Bounded").Constraints, "the body's length binds no variant's value")
	assert.Equal(t, ir.ReasonNoIRHome, view("Bounded").Kept["openapi:maxLength"], "the Union keeps the body's length")
	assert.Equal(t, []string{"component C1", "component C2"}, refsOf(view("Codes").Variants))
	assert.Equal(t, []string{"component V4", "component V6"}, refsOf(view("Addresses").Variants))
	encodings := make([]string, 0, len(view("Encodings").Variants))
	for _, variant := range view("Encodings").Variants {
		encodings = append(encodings, variant.Encoding)
	}
	assert.Equal(t, []string{"ipv4", "ipv6"}, encodings)
}

// refsOf lists what each of views names.
func refsOf(views []bodyView) []string {
	out := make([]string, 0, len(views))
	for _, view := range views {
		out = append(out, view.Ref)
	}
	return out
}

// TestUnionBesideBody_EveryBranchDeadLowersAsTheRest holds that a union no
// branch of which shares a kind with a string body lowers, in every spelling,
// as the body, keeping the union as degraded_lowering, with the one report at
// the schema that its conjuncts share no value.
func TestUnionBesideBody_EveryBranchDeadLowersAsTheRest(t *testing.T) {
	t.Parallel()
	rows := openapitest.Rows(map[string][2]string{
		"Scalars": {"type: string", "oneOf: [{type: integer}, {type: boolean}]"},
		"Objects": {"type: string", "anyOf: [{$ref: '#/components/schemas/A'}, {type: object}]"},
	})
	readings := compileSpellingRows(t, besideShared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range []string{"Scalars", "Objects"} {
		flat := readings[false][row]["Flat"]["component"]
		assert.Equal(t, ir.KindScalar, flat.View.Kind, row)
		require.NotNil(t, flat.View.Base, row)
		assert.Equal(t, "string", flat.View.Base.Ref, row)
		assert.Len(t, flat.View.Kept, 1, row)
		for _, reason := range flat.View.Kept {
			assert.Equal(t, ir.ReasonDegradedLowering, reason, row)
		}
	}
	for _, row := range rows {
		for spelling, schema := range row.Spellings {
			_, diags := compileAnnotationSpec(t, "dead", admissionSpec("3.1.0", "", append(slices.Clone(besideShared), "P: "+schema)...))
			messages := messagesBeneath(diags, diag.UnsatisfiableSchema, "/components/schemas/P")
			require.Len(t, messages, 1, "%s %s", row.Name, spelling)
			assert.Equal(t, 1, unsatisfiableAt(diags, "/components/schemas/P"),
				"%s %s: the report is at the schema", row.Name, spelling)
		}
	}
}

// unsatisfiableAt is how many unsatisfiable-schema findings are drawn at
// pointer itself.
func unsatisfiableAt(diags []ir.Diagnostic, pointer string) int {
	count := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnsatisfiableSchema && string(diagnostic.Provenance.Pointer) == pointer {
			count++
		}
	}
	return count
}

// TestUnionBesideBody_TwoUnionsAreReadTogether holds that a oneOf and an anyOf
// conjoin wherever each is written: the elected union's branch sharing no kind
// with the other is dead, and where only null survives the position is the
// closed empty Enum behind a nullable reference (GitHub #2115), and one
// written beside an allOf whose entry writes the other lowers as the two on
// one schema, whichever is beside the allOf (GitHub #2110).
func TestUnionBesideBody_TwoUnionsAreReadTogether(t *testing.T) {
	t.Parallel()
	shared := []string{
		"T: {type: object, properties: {a: {type: string}}}",
		"TN: {type: [object, 'null'], properties: {a: {type: string}}}",
	}
	rows := openapitest.Rows(map[string][2]string{
		"V":         {"", "oneOf: [{type: string}, {type: integer}], anyOf: [{type: integer}, {type: boolean}]"},
		"NullAlone": {"", "oneOf: [{type: string}, {type: 'null'}], anyOf: [{type: integer}, {type: 'null'}]"},
		"Beside": {"$ref: '#/components/schemas/TN'",
			"oneOf: [{type: object, properties: {x: {type: string}}}, {type: 'null'}], anyOf: [{type: string}, {type: 'null'}]"},
		"Mixed": {"type: object, properties: {a: {type: string}}",
			"oneOf: [{required: [a]}], anyOf: [{properties: {x: {type: string}}}, {properties: {y: {type: string}}}]"},
	})
	readings := compileSpellingRows(t, shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")

	v := readings[false]["V"]["Flat"]["component"]
	assert.Equal(t, ir.KindUnion, v.View.Kind)
	assert.Equal(t, []string{"integer"}, refsOf(v.View.Variants), "integers alone are admitted")
	assert.Equal(t, map[string]ir.UnmodeledReason{
		"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:anyOf": ir.ReasonDegradedLowering,
	}, v.View.Kept, "the union holding a dead branch and the one passed over, each kept once")
	_, diags := compileAnnotationSpec(t, "pair", admissionSpec("3.1.0", "", "V: "+openapitest.RowNamed(t, rows, "V").Spellings["Flat"]))
	requireOneUnsatisfiable(t, diags, "/components/schemas/V", "/components/schemas/V/oneOf", "oneOf/0")
	for _, row := range []string{"NullAlone", "Beside"} {
		flat := readings[false][row]["Flat"]["component"]
		assert.Equal(t, ir.KindEnum, flat.View.Kind, row)
		assert.Empty(t, flat.View.Members, row)
		assert.True(t, flat.View.Closed, row)
		assert.True(t, flat.View.Nullable, "%s: the reference admits null", row)
		assert.Equal(t, ir.ReasonDegradedLowering, flat.View.Kept["openapi:oneOf"], row)
		assert.Equal(t, ir.ReasonDegradedLowering, flat.View.Kept["openapi:anyOf"], row)
	}
}

// TestUnionBesideBody_NullAloneIsTheClosedEmptyEnum holds that a union
// sharing null alone with a type list holding an object, or with a null type,
// is in every spelling the closed empty Enum behind a nullable reference,
// keeping the union as degraded_lowering with one degraded-construct info
// (GitHub #2111, #2106).
func TestUnionBesideBody_NullAloneIsTheClosedEmptyEnum(t *testing.T) {
	t.Parallel()
	shared := []string{"Null: {type: 'null'}"}
	objectOrNull := "type: [object, 'null'], properties: {a: {type: string}}"
	rows := openapitest.Rows(map[string][2]string{
		"ListNull":     {objectOrNull, "anyOf: [{type: 'null'}]"},
		"ListRefNull":  {objectOrNull, "oneOf: [{$ref: '#/components/schemas/Null'}]"},
		"ListShared":   {objectOrNull, "anyOf: [{type: string}, {type: 'null'}]"},
		"TypedNull":    {"type: ['null']", "oneOf: [{type: 'null'}]"},
		"TypedEnum":    {"type: ['null']", "oneOf: [{enum: [null]}]"},
		"TypedRefNull": {"type: ['null']", "oneOf: [{$ref: '#/components/schemas/Null'}]"},
	})
	readings := compileSpellingRows(t, shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range rows {
		flat := readings[false][row.Name]["Flat"]["component"]
		assert.Equal(t, ir.KindEnum, flat.View.Kind, row.Name)
		assert.Empty(t, flat.View.Members, row.Name)
		assert.True(t, flat.View.Closed, row.Name)
		assert.True(t, flat.View.Nullable, "%s: the reference admits null", row.Name)
		keyword := "openapi:oneOf"
		if strings.Contains(row.Spellings["Flat"], "anyOf") {
			keyword = "openapi:anyOf"
		}
		assert.Equal(t, ir.ReasonDegradedLowering, flat.View.Kept[keyword], row.Name)
		assert.Contains(t, flat.Findings, "info "+diag.DegradedConstruct, row.Name)
		assert.NotContains(t, flat.Findings, "info "+diag.ValidationOnlyKeyword, row.Name)
	}
}

// TestUnionBesideBody_ADiscriminatorStandsWithItsUnion holds that a union
// alone on an allOf entry, its discriminator written beside it, beside the
// allOf or on another entry, lowers as the union written with it at the
// schema: a Union of the branches routed by the discriminator, with a null
// branch the nullable reference to the other, and so with a oneOf and an
// anyOf, the discriminator on either (GitHub #2104).
func TestUnionBesideBody_ADiscriminatorStandsWithItsUnion(t *testing.T) {
	t.Parallel()
	shared := []string{
		"X: {type: object, properties: {id: {type: string}}}",
		"Y: {type: object, properties: {id: {type: string}}}",
	}
	const disc = "discriminator: {propertyName: id}"
	refs := "oneOf: [{$ref: '#/components/schemas/X'}, {$ref: '#/components/schemas/Y'}]"
	withNull := "oneOf: [{$ref: '#/components/schemas/X'}, {type: 'null'}]"
	const required = "anyOf: [{required: [id]}]"
	rows := []openapitest.Row{
		{Name: "Refs", Spellings: openapitest.Spellings(refs, disc)},
		{Name: "WithNull", Spellings: openapitest.Except(openapitest.Spellings(withNull, disc),
			"a discriminator on an entry beside a union with a null branch is kept apart from the union, as beside a distributing allOf",
			"UnionEntry")},
		{Name: "Pair", Spellings: pairWithDiscriminator(refs, required, disc)},
	}
	readings := compileSpellingRows(t, shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range []string{"Refs", "Pair"} {
		flat := readings[false][row]["Flat"]["component"].View
		assert.Equal(t, ir.KindUnion, flat.Kind, row)
		assert.Equal(t, []string{"component X", "component Y"}, refsOf(flat.Variants), row)
		assert.Equal(t, "id", flat.Discriminator, row)
	}
}

// pairWithDiscriminator writes the elected union, the one passed over and a
// discriminator in every placement Spellings gives three parts, and on the
// entry of the one or the other, which no placement of parts alone names: a
// discriminator joins the union it routes on whichever entry holds it.
func pairWithDiscriminator(elected, passed, discriminator string) map[string]string {
	spellings := openapitest.Spellings("", elected, passed, discriminator)
	spellings["OnPassed"] = "{allOf: [{" + elected + "}, {" + passed + ", " + discriminator + "}]}"
	spellings["OnElected"] = "{allOf: [{" + elected + ", " + discriminator + "}, {" + passed + "}]}"
	return spellings
}

// TestUnionBesideBody_NotesBesideAUnionAreNoBody holds that an allOf of notes
// alone, or of nothing, beside a union or holding it is no body to distribute:
// each spelling lowers as the union with the notes written beside it (GitHub
// #2105). A $ref to a schema stating nothing is no body either, but nothing
// reads it, so it is kept verbatim, with its one info, beside that lowering.
func TestUnionBesideBody_NotesBesideAUnionAreNoBody(t *testing.T) {
	t.Parallel()
	shared := []string{
		"X: {type: object, properties: {id: {type: string}}}",
		"A: {type: object, properties: {x: {type: string}}}",
		"B: {type: object, properties: {y: {type: integer}}}",
		"E: {}",
	}
	nullable := "oneOf: [{$ref: '#/components/schemas/X'}, {type: 'null'}]"
	pair := "oneOf: [{type: string}], anyOf: [{type: integer}]"
	objects := "oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]"
	const ref = "$ref: '#/components/schemas/E'"
	rows := []openapitest.Row{
		{Name: "Nullable", Spellings: openapitest.Spellings(nullable, "description: d")},
		{Name: "Pair", Spellings: openapitest.Spellings("description: d", openapitest.SplitKeywords(pair)...)},
		{Name: "PairEmpty", Spellings: alsoSpelt(openapitest.Spellings("{}", openapitest.SplitKeywords(pair)...),
			"Ref", only(openapitest.Spellings(ref, openapitest.SplitKeywords(pair)...), "Beside"))},
		{Name: "Typed", Spellings: alsoSpelt(openapitest.Spellings("type: object", objects),
			"UnionFirst", only(openapitest.Spellings(objects, "type: object"), "UnionEntry"))},
	}
	readings := compileSpellingRows(t, shared, rows)
	forgiveKeptRef(t, readings, rows, ref)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range []string{"Pair", "PairEmpty"} {
		assert.Contains(t, readings[false][row]["Flat"]["component"].Findings, "warning "+diag.UnsatisfiableSchema,
			"%s: the pair shares no value", row)
	}
}

// TestUnionBesideBody_ATypeListOnAnEntryIsReadAsBesideTheUnion holds that a
// type list holding an object and null, beside a union or on an entry beside
// it, is read alike: no variant keeps the list (GitHub #2112).
func TestUnionBesideBody_ATypeListOnAnEntryIsReadAsBesideTheUnion(t *testing.T) {
	t.Parallel()
	shared := []string{"Null: {type: 'null'}"}
	rows := openapitest.Rows(map[string][2]string{
		"Members": {"type: [object, 'null'], properties: {a: {type: string}}",
			"oneOf: [{type: object, properties: {x: {type: string}}}]"},
		"Pair": {"type: [object, 'null']", "oneOf: [{type: object}], anyOf: [{type: object, properties: {p: " +
			"{type: string}}}, {$ref: '#/components/schemas/Null'}]"},
	})
	readings := compileSpellingRows(t, shared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range []string{"Members", "Pair"} {
		for _, variant := range readings[false][row]["Flat"]["component"].View.Variants {
			assert.NotContains(t, variant.Kept, "openapi:type", "%s: no variant keeps the list", row)
		}
	}
}

// TestUnionBesideBody_ADeadBranchIsReadAgainstAnyRest holds that a branch
// sharing no kind with a rest admitting an object and a string is dead, as
// beside a rest of objects alone: no variant, the branch kept under its own
// key, one report at the schema, as a body holding an object keeps a dead
// branch; that a string or null beside an object or null leaves null alone;
// and that two unions sharing no value are reported (GitHub #2089).
func TestUnionBesideBody_ADeadBranchIsReadAgainstAnyRest(t *testing.T) {
	t.Parallel()
	rows := openapitest.Rows(map[string][2]string{
		"ObjectOrString": {"type: [object, string]", "oneOf: [{$ref: '#/components/schemas/A'}, {type: boolean}]"},
		"StringOrNull":   {"type: [string, 'null']", "oneOf: [{$ref: '#/components/schemas/A'}, {type: 'null'}]"},
	})
	readings := compileSpellingRows(t, besideShared, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	objectOrString := readings[false]["ObjectOrString"]["Flat"]["component"]
	assert.Equal(t, ir.KindUnion, objectOrString.View.Kind)
	assert.Len(t, objectOrString.View.Variants, 1, "the boolean branch is no variant")
	assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf/1": ir.ReasonDegradedLowering}, objectOrString.View.Kept,
		"the dead branch is kept under its own key")
	assert.Equal(t, []string{"warning " + diag.UnsatisfiableSchema}, notInfos(objectOrString.Findings))
	_, flatDiags := compileAnnotationSpec(t, "rest", admissionSpec("3.1.0", "", append(slices.Clone(besideShared),
		"P: "+openapitest.RowNamed(t, rows, "ObjectOrString").Spellings["Flat"])...))
	requireOneUnsatisfiable(t, flatDiags, "/components/schemas/P", "/components/schemas/P", "oneOf/1")
	stringOrNull := readings[false]["StringOrNull"]["Flat"]["component"]
	assert.Equal(t, ir.KindEnum, stringOrNull.View.Kind, "null alone is admitted")
	assert.True(t, stringOrNull.View.Nullable)

	_, diags := compileAnnotationSpec(t, "two", admissionSpec("3.1.0", "",
		"Two: {allOf: [{oneOf: [{type: string}, {type: integer}]}, {oneOf: [{type: boolean}, {type: 'null'}]}]}"))
	assert.Equal(t, 1, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/Two"),
		"two unions sharing no value draw one report")
}

// TestUnionBesideBody_ADeadBranchBesideObjectsAndStringsIsNamedSo holds a
// boolean branch beside a rest admitting an object or a string, the union on
// an entry, beside an allOf and flat, to no variant, kept, with one warning
// whose words say what the rest admits, never objects alone, as beside an
// object; and two unions sharing no value to one warning (GitHub #2089).
func TestUnionBesideBody_ADeadBranchBesideObjectsAndStringsIsNamedSo(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{$ref: '#/components/schemas/A'}, {type: boolean}]"
	doc, diags := compileAnnotationSpec(t, "rest", admissionSpec("3.1.0", "",
		"A: {type: object, properties: {a: {type: string}}}",
		"ObjEntry: {allOf: [{type: object}, {"+union+"}]}",
		"OSEntry: {allOf: [{type: [object, string]}, {"+union+"}]}",
		"OSBeside: {allOf: [{type: [object, string]}], "+union+"}",
		"OSFlat: {type: [object, string], "+union+"}",
		"ObjFlat: {type: object, "+union+"}",
		"Two: {allOf: [{oneOf: [{type: string}, {type: integer}]}, {oneOf: [{type: boolean}, {type: 'null'}]}]}"))
	for _, name := range []string{"ObjEntry", "OSEntry", "OSBeside", "OSFlat", "ObjFlat"} {
		union, ok := kindNode(t, doc, componentID(name)).(*ir.Union)
		require.True(t, ok, name)
		assert.Len(t, union.Variants, 1, "%s: the boolean branch is no variant", name)
		assert.Contains(t, union.Unmodeled, "openapi:oneOf/1", name)
		messages := messagesBeneath(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name)
		require.Len(t, messages, 1, name)
		assert.Contains(t, messages[0], "boolean", name)
		if strings.HasPrefix(name, "OS") {
			assert.NotContains(t, messages[0], "objects alone", "%s: the rest admits a string too", name)
		}
	}
	for _, name := range []string{"OSBeside", "OSFlat"} {
		assert.Contains(t, messagesBeneath(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name)[0], "object or string", name)
	}
	assert.Contains(t, messagesBeneath(diags, diag.UnsatisfiableSchema, "/components/schemas/ObjFlat")[0], "admits objects alone")
	assert.Equal(t, 1, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/Two"),
		"two unions sharing no value draw one report")
}

// notInfos is the findings of findings that are not infos.
func notInfos(findings []string) []string {
	return slices.DeleteFunc(slices.Clone(findings), isInfo)
}

// TestUnionBesideBody_AnEntryKeepsWhatItCannotHoldOnceOnTheUnion holds that a
// keyword the IR has no home for, written beside a union on an allOf entry, is
// kept once on the Union as beside the allOf, no variant copying it (GitHub
// #2054).
func TestUnionBesideBody_AnEntryKeepsWhatItCannotHoldOnceOnTheUnion(t *testing.T) {
	t.Parallel()
	shared := []string{
		"T: {type: object, properties: {a: {type: string}}}",
		"M: {$dynamicAnchor: m, type: object, properties: {m: {type: string}}}",
	}
	union := "oneOf: [{type: object, properties: {b: {type: string}}}, {type: object, properties: {c: {type: string}}}]"
	for keyword, written := range map[string]string{
		"$vocabulary": "$vocabulary: {'https://json-schema.org/draft/2020-12/vocab/core': true}",
		"$dynamicRef": "$dynamicRef: '#m'",
	} {
		t.Run(keyword, func(t *testing.T) {
			t.Parallel()
			rows := []openapitest.Row{{Name: "Kept", Spellings: openapitest.Spellings("$ref: '#/components/schemas/T'", written, union)}}
			readings := compileSpellingRows(t, shared, rows)
			openapitest.RequireRowsAlike(t, readings, rows, "Beside")
			entry := readings[false]["Kept"]["Entry"]["component"].View
			assert.Equal(t, ir.KindUnion, entry.Kind)
			assert.Contains(t, entry.Kept, "openapi:"+keyword, "the Union keeps the keyword")
			for i, variant := range entry.Variants {
				assert.Empty(t, variant.Kept, "variant %d keeps nothing", i)
			}
		})
	}
}

// TestUnionBesideBody_ResourceKeywordsInABranchDeclareNoShape holds that a
// branch narrowing an object body and writing $schema, $vocabulary or an $id
// with no relative reference beneath it declares no shape, as one writing an
// $anchor: the body's Model keeps the union as validation logic, with one
// validation-only finding; an $id over a relative reference does declare
// shape (GitHub #1859).
func TestUnionBesideBody_ResourceKeywordsInABranchDeclareNoShape(t *testing.T) {
	t.Parallel()
	body := "type: object, properties: {a: {type: string}, b: {type: string}}"
	branch := func(keyword string) string { return "oneOf: [{required: [a], " + keyword + "}, {required: [b]}]" }
	rows := openapitest.Rows(map[string][2]string{
		"Anchor":     {body, branch("$anchor: first")},
		"Schema":     {body, branch("$schema: 'https://json-schema.org/draft/2020-12/schema'")},
		"Vocabulary": {body, branch("$vocabulary: {'https://json-schema.org/draft/2020-12/vocab/core': true}")},
		"Identifier": {body, branch("$id: 'https://example.com/first.json'")},
	})
	readings := compileSpellingRows(t, nil, rows)
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	for _, row := range rows {
		flat := readings[false][row.Name]["Flat"]["component"]
		assert.Equal(t, ir.KindModel, flat.View.Kind, row.Name)
		assert.Equal(t, ir.ReasonValidationOnly, flat.View.Kept["openapi:oneOf"], row.Name)
		assert.Equal(t, []string{"info " + diag.ValidationOnlyKeyword}, flat.Findings, row.Name)
	}

	doc, _ := compileAnnotationSpec(t, "relative", admissionSpec("3.1.0", "",
		"Target: {$id: 'https://example.com/target.json', type: object, properties: {t: {type: string}}}",
		"S: {"+body+", oneOf: [{required: [a], $id: 'https://example.com/first.json', properties: {a: {$ref: 'target.json'}}}, {required: [b]}]}"))
	assert.Equal(t, ir.KindUnion, kindNode(t, doc, componentID("S")).Kind(), "an $id over a relative reference declares shape")
}
