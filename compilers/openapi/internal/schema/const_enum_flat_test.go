// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestConstEnum_AFlatPairSharingNoMemberOfNoEnumTypeIsTheBottom holds a const
// and an enum written flat that share no member and no Enum types: lists,
// objects, or two value types. The position is the closed Model with no member
// a false schema lowers to, keeping each keyword under its own key, with one
// warning at the position naming that shape, and no degraded-construct report.
func TestConstEnum_AFlatPairSharingNoMemberOfNoEnumTypeIsTheBottom(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		kept   []string
	}{
		"lists":           {"{type: array, const: [1], enum: [[2]]}", []string{"openapi:const", "openapi:enum", "openapi:type"}},
		"objects":         {"{type: object, const: {a: 1}, enum: [{a: 2}]}", []string{"openapi:const", "openapi:enum", "openapi:type"}},
		"two value types": {"{const: 2, enum: [a]}", []string{"openapi:const", "openapi:enum"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok, "the bottom: got %T", typeByName(doc, "S"))
			assert.Empty(t, model.Properties)
			assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode)
			assert.Equal(t, testCase.kept, unmodeledKeys(model.Unmodeled))
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/S"),
				"it lowered as the closed model with no member a false schema lowers to")
			assert.False(t, openapitest.HasDiag(diags, diag.DegradedConstruct), "%+v", diags)
		})
	}
}

// TestConstEnum_AFlatPairSharingAMemberIsTheConst holds a const whose value
// the enum beside it holds: the two share it, so the position is the const,
// keeping the enum it passed over with the report saying so.
func TestConstEnum_AFlatPairSharingAMemberIsTheConst(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, const: a, enum: [a, b]}\n"))

	assert.Empty(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
	literal, ok := typeByName(doc, "S").(*ir.Literal)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Equal(t, "a", literal.Value.String)
	assert.Equal(t, []string{"openapi:enum"}, unmodeledKeys(literal.Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S"),
		"it lowered as the const, with enum kept verbatim under Unmodeled")
}

// TestConstEnum_AFlatPairTheTypeExcludesIsTheConst holds a const and an enum
// sharing no member, neither of the declared type: the type excludes them, so
// the position is the const, keeping the enum and the type, the const drawing
// its own finding that no instance matches it.
func TestConstEnum_AFlatPairTheTypeExcludesIsTheConst(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, const: 2, enum: [1]}\n"))

	literal, ok := typeByName(doc, "S").(*ir.Literal)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Equal(t, "2", literal.Value.Number.String())
	assert.Equal(t, []string{"openapi:enum", "openapi:type"}, unmodeledKeys(literal.Unmodeled))
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/S/const"}, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
	assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/S"), 2, "what it keeps and what it passed over")
}

// TestConstEnum_AFlatPairNoReadingConvertsLowersAsAtTheBase holds a const and
// an enum written flat, one holding a value no JSON holds: no reading compares
// the two, so each lowers as it did before the sets were compared, the const
// over an enum it cannot keep, the enum kept beside a const it cannot convert.
func TestConstEnum_AFlatPairNoReadingConvertsLowersAsAtTheBase(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Const: {const: a, enum: [.nan]}\n    Enum: {const: .nan, enum: [a]}\n"))

	literal, ok := typeByName(doc, "Const").(*ir.Literal)
	require.True(t, ok, "got %T", typeByName(doc, "Const"))
	assert.Equal(t, "a", literal.Value.String)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, "/components/schemas/Const/enum"), "%+v", diags)
	unconverted := typeByName(doc, "Enum")
	require.NotNil(t, unconverted)
	assert.Equal(t, ir.KindAny, unconverted.Kind(), "the top type")
	assert.Equal(t, []string{"openapi:enum"}, unmodeledKeys(unconverted.Common().Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityWarning, "/components/schemas/Enum"),
		"unconvertible value lowered as the top type")
	assert.Empty(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
}

// TestAllOf_RefBooleanSetsSharingNoMemberAreTheClosedEmptyEnumOfBooleans holds
// two $ref entries whose targets are boolean value sets sharing no member: the
// closed empty Enum of booleans, keeping each $ref.
func TestAllOf_RefBooleanSetsSharingNoMemberAreTheClosedEmptyEnumOfBooleans(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    BA: {enum: [true]}
    BB: {enum: [false]}
    S: {allOf: [{$ref: '#/components/schemas/BA'}, {$ref: '#/components/schemas/BB'}]}
`))

	openapitest.RequireNoErrorDiags(t, diags)
	enum, ok := typeByName(doc, "S").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Empty(t, enum.Members)
	assert.True(t, enum.Closed)
	assert.Equal(t, ir.PrimitiveBool, enum.ValueType)
	assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(enum.Unmodeled))
}

// TestAllOf_ATypeExcludingTheOneMemberSetsShareIsNamedInTheReport holds two
// value sets sharing one member that the type beside the allOf excludes: no
// value is left, so the position is a use of the type, keeping each set, and
// the report says it lowered as that type.
func TestAllOf_ATypeExcludingTheOneMemberSetsShareIsNamedInTheReport(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string, allOf: [{enum: [1, a]}, {enum: [1, b]}]}\n"))

	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	require.NotNil(t, scalar.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), scalar.Base.Target)
	assert.Equal(t, []string{"openapi:allOf/0", "openapi:allOf/1"}, unmodeledKeys(scalar.Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/S"),
		"; lowered as the string its type names — ")
}

// TestAllOf_AnEntryNotAnObjectBesideARefSharingNullIsTheNull holds an entry
// declaring a string beside a $ref to an object, the two sharing the null each
// admits and nothing else: the position is the null type, as `{type: 'null'}`
// is, keeping the $ref and the bound with an info each, and no report says
// the conjuncts share no value (docs/compilers/openapi.md#allof-refinement).
func TestAllOf_AnEntryNotAnObjectBesideARefSharingNullIsTheNull(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    O: {type: [object, 'null'], properties: {a: {type: string}}}
    S: {allOf: [{$ref: '#/components/schemas/O'}, {type: [string, 'null'], maxLength: 2}]}
`))

	enum, ok := typeByName(doc, "S").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Empty(t, enum.Members)
	assert.ElementsMatch(t, []string{"openapi:$ref", "openapi:maxLength"}, unmodeledKeys(enum.Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S/allOf/0"),
		"admit null alone together")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S/allOf/1"),
		"no home for maxLength")
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning))
}

// TestAllOf_AnEntryNotAnObjectBesideAModelAndAUnionIsWarnedByKeyword holds the
// same entries beside a union, whose rules weigh the null the conjuncts share:
// the model composes the target, and the entry's keywords, kept apart, draw
// the warning that the entry is no object.
func TestAllOf_AnEntryNotAnObjectBesideAModelAndAUnionIsWarnedByKeyword(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    O: {type: [object, 'null'], properties: {a: {type: string}}}
    S:
      allOf: [{$ref: '#/components/schemas/O'}, {type: [string, 'null'], maxLength: 2}]
      anyOf: [{required: [a]}, {required: [b]}]
`))

	_, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/S/allOf/1"),
		"declares a type that is not an object, which the composed model asserts it is; type, maxLength, written on it, are kept verbatim")
}

// diagSites is diags as severity, code and pointer, sorted, without the
// reports the nullable-inference policy draws where it reads a null.
func diagSites(diags []ir.Diagnostic) []string {
	var out []string
	for _, diagnostic := range diags {
		if diagnostic.Code != diag.InferredNullable {
			out = append(out, string(diagnostic.Severity)+" "+diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
		}
	}
	slices.Sort(out)
	return out
}

// TestNullable_AUnionBesideAPolicyNullPairLeavesThatNullAlone holds a union
// whose branches declare shape, beside an unread value set and an allOf whose
// conjuncts share only the null the nullable-inference policy reads on each:
// the policy reads that null for the whole conjunction, and no branch shares
// a value with the rest, so the position admits that null alone, the closed
// empty Enum keeping the union, its dead branches reported at the union and
// the position not, where its twin admitting the null in its own dialect
// keeps the null out and lowers as its value set.
func TestNullable_AUnionBesideAPolicyNullPairLeavesThatNullAlone(t *testing.T) {
	t.Parallel()
	const rest = "], enum: [.nan, null], oneOf: [{type: object, properties: {a: {type: string}}}, " +
		"{type: object, properties: {b: {type: string}}}]}\n"
	policy, policyDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    S: {allOf: [{type: string, nullable: true}, {type: integer, nullable: true}"+rest))
	equivalentDoc, equivalentDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    S: {allOf: [{type: [string, 'null']}, {type: [integer, 'null']}"+rest))

	enum, ok := typeByName(policy, "S").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(policy, "S"))
	assert.True(t, enum.Closed)
	assert.Empty(t, enum.Members)
	assert.Equal(t, []string{"openapi:oneOf"}, unmodeledKeys(enum.Unmodeled))
	assert.Equal(t, []string{"info " + diag.DegradedConstruct + " /components/schemas/S",
		"warning " + diag.UnsatisfiableSchema + " /components/schemas/S/oneOf"}, diagSites(policyDiags),
		"the dead branches are reported at the union, the position admitting the policy's null")
	equivalent, ok := typeByName(equivalentDoc, "S").(*ir.Union)
	require.True(t, ok, "the twin is its value set; got %T", typeByName(equivalentDoc, "S"))
	assert.Contains(t, diagSites(equivalentDiags), "warning "+diag.UnsatisfiableSchema+" /components/schemas/S/enum/1", "the twin keeps its null member out")
	assert.NotEmpty(t, equivalent.Variants)
}
