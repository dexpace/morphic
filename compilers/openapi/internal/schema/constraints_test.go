// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestCoDeclaredBound_BothKeywordsReachTheCarriersConstraints pins the two
// carriers this package owns for a 2020-12 side that declares both of its bound
// keywords. The two keywords are independent and both apply, and ir.Constraints
// has a field for each, so both reach the constraints the carrier holds and
// neither is kept beside them.
//
// The rows are pairs that swap which of the two is the tighter while leaving the
// same magnitudes on the side. One bound slot answered both rows of a pair
// identically, which is what made a revision that moved only the looser keyword
// read as no change at all (GitHub #425).
func TestCoDeclaredBound_BothKeywordsReachTheCarriersConstraints(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Alias: {type: integer, minimum: 10, exclusiveMinimum: 0}\n"+
			"    Tight: {type: integer, minimum: 0, exclusiveMinimum: 10}\n"+
			"    Holder:\n      type: object\n      properties:\n"+
			"        low: {type: integer, maximum: 100, exclusiveMaximum: 5}\n"+
			"        high: {type: integer, maximum: 5, exclusiveMaximum: 100}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	tests := []struct {
		name     string
		unmod    ir.Unmodeled
		bound    *ir.Constraints
		read     func(*ir.Constraints) (incl, excl *ir.BigVal)
		wantIncl *ir.BigVal
		wantExcl *ir.BigVal
	}{
		{
			name:  "alias node where the minimum is the tighter",
			unmod: typeByName(doc, "Alias").Common().Unmodeled,
			bound: typeByName(doc, "Alias").(*ir.Scalar).Constraints,
			read:  minSide, wantIncl: new(ir.BigVal("10")), wantExcl: new(ir.BigVal("0")),
		},
		{
			name:  "alias node where the exclusive minimum is the tighter",
			unmod: typeByName(doc, "Tight").Common().Unmodeled,
			bound: typeByName(doc, "Tight").(*ir.Scalar).Constraints,
			read:  minSide, wantIncl: new(ir.BigVal("0")), wantExcl: new(ir.BigVal("10")),
		},
		{
			name:  "property where the exclusive maximum is the tighter",
			unmod: propertyOf(t, doc, "Holder", "low").Unmodeled,
			bound: propertyOf(t, doc, "Holder", "low").Constraints,
			read:  maxSide, wantIncl: new(ir.BigVal("100")), wantExcl: new(ir.BigVal("5")),
		},
		{
			name:  "property where the maximum is the tighter",
			unmod: propertyOf(t, doc, "Holder", "high").Unmodeled,
			bound: propertyOf(t, doc, "Holder", "high").Constraints,
			read:  maxSide, wantIncl: new(ir.BigVal("5")), wantExcl: new(ir.BigVal("100")),
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			require.NotNil(t, testCase.bound, "both bounds reach ir.Constraints")
			incl, excl := testCase.read(testCase.bound)
			assert.Equal(t, testCase.wantIncl, incl, "the inclusive keyword as written")
			assert.Equal(t, testCase.wantExcl, excl, "the exclusive keyword as written, beside it")
			assert.Empty(t, testCase.unmod, "with a field apiece there is nothing left to keep")
		})
	}
}

// TestExclusiveModifier_WithNoBoundIsKeptOnTheCarrierThatReadIt pins the one
// bound keyword that still reaches no field, at the two carriers this package
// owns. A 3.0 exclusiveMinimum is a modifier of the minimum beside it, so one
// written without a minimum modifies nothing — draft-4 forbids that schema, and
// the loader hands the keyword here unchecked. Dropping it would lose a declared
// keyword silently, so it is kept verbatim beside the constraints it did not
// reach.
func TestExclusiveModifier_WithNoBoundIsKeptOnTheCarrierThatReadIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3",
		"    Alias: {type: integer, exclusiveMinimum: true}\n"+
			"    Holder:\n      type: object\n      properties:\n"+
			"        low: {type: integer, exclusiveMaximum: true}\n"))

	tests := []struct {
		name     string
		unmod    ir.Unmodeled
		wantKept string
		at       string
		carrier  string
	}{
		{
			name:     "alias node",
			unmod:    typeByName(doc, "Alias").Common().Unmodeled,
			wantKept: "openapi:exclusiveMinimum",
			at:       "/components/schemas/Alias/exclusiveMinimum",
			carrier:  "/components/schemas/Alias",
		},
		{
			name:     "property",
			unmod:    propertyOf(t, doc, "Holder", "low").Unmodeled,
			wantKept: "openapi:exclusiveMaximum",
			at:       "/components/schemas/Holder/properties/low/exclusiveMaximum",
			carrier:  "/components/schemas/Holder/properties/low",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			entry, ok := testCase.unmod[testCase.wantKept]
			require.True(t, ok, "%s is kept on the carrier that read it; got %v", testCase.wantKept, testCase.unmod)
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			assert.JSONEq(t, "true", string(entry.Value))
			assert.Equal(t, jsontext.Pointer(testCase.at), entry.Provenance.Pointer, "located at the keyword itself")
			assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, testCase.carrier), 1,
				"and reported once, at the schema that read it: %+v", diags)
		})
	}
}

// TestCoDeclaredBound_ASingleKeywordKeepsNothing is the other half of
// TestCoDeclaredBound_BothKeywordsReachTheCarriersConstraints: a side writing
// one keyword has it in a field, so an entry restating it
// would give one bound two homes and make the two source shapes indistinguishable
// in the opposite direction.
func TestCoDeclaredBound_ASingleKeywordKeepsNothing(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Alias: {type: integer, minimum: 10}\n"+
			"    Holder: {type: object, properties: {low: {type: integer, exclusiveMinimum: 0}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	assert.Empty(t, typeByName(doc, "Alias").Common().Unmodeled)
	assert.Empty(t, propertyOf(t, doc, "Holder", "low").Unmodeled)
}

// minSide and maxSide read one side's pair of bounds off a Constraints, so one
// table can drive both sides through the same assertion.
func minSide(constraints *ir.Constraints) (incl, excl *ir.BigVal) {
	return constraints.Min, constraints.ExclusiveMin
}

func maxSide(constraints *ir.Constraints) (incl, excl *ir.BigVal) {
	return constraints.Max, constraints.ExclusiveMax
}

func TestConstraints_ExclusiveBoolean30(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.0.3", `    S:
      type: object
      properties:
        n:
          type: integer
          minimum: 5
          exclusiveMinimum: true
          maximum: 10
          exclusiveMaximum: true
`)
	// The library models exclusiveMinimum/Maximum as numbers and flags the valid
	// 3.0 boolean form with a type-mismatch; because those keywords are Morphic's
	// to own, load suppresses that false positive, so a valid 3.0 boolean exclusive
	// bound lowers cleanly with the flag set and no error diagnostic.
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	constraints := propertyConstraints(t, doc, "S", "n")
	// The modifier is a spelling of the exclusive bound, so the literal it
	// modified lands in the exclusive field and the inclusive one is left empty
	// — the same constraints the 2020-12 spelling of "x > 5, x < 10" produces.
	assert.Nil(t, constraints.Min, "the modified minimum does not also stay inclusive")
	assert.Nil(t, constraints.Max)
	require.NotNil(t, constraints.ExclusiveMin)
	require.NotNil(t, constraints.ExclusiveMax)
	assert.Equal(t, ir.BigVal("5"), *constraints.ExclusiveMin)
	assert.Equal(t, ir.BigVal("10"), *constraints.ExclusiveMax)
}

func TestConstraints_ExclusiveNumeric31(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        n:
          type: number
          exclusiveMinimum: 1.5
          exclusiveMaximum: 9.5
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	constraints := propertyConstraints(t, doc, "S", "n")
	assert.Nil(t, constraints.Min)
	assert.Nil(t, constraints.Max)
	require.NotNil(t, constraints.ExclusiveMin)
	require.NotNil(t, constraints.ExclusiveMax)
	assert.Equal(t, ir.BigVal("1.5"), *constraints.ExclusiveMin)
	assert.Equal(t, ir.BigVal("9.5"), *constraints.ExclusiveMax)
}

func TestConstraints_MalformedNumericLiterals(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        a: {type: number, minimum: .inf}
        b: {type: number, exclusiveMinimum: .inf}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	var count int
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.NumericPrecision {
			count++
			assert.Equal(t, ir.SeverityError, diagnostic.Severity)
		}
	}
	assert.GreaterOrEqual(t, count, 2, "both malformed literals error")
}

func TestConstraints_NumericPrecisionSurvives(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        ratio:
          type: number
          minimum: 0.30000000000000004
          maximum: 9007199254740993
          multipleOf: 0.1
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	constraints := model.Properties[0].Constraints
	require.NotNil(t, constraints)
	// Exact decimal strings — a float64 path would corrupt all three.
	assert.Equal(t, ir.BigVal("0.30000000000000004"), *constraints.Min)
	assert.Equal(t, ir.BigVal("9007199254740993"), *constraints.Max)
	assert.Equal(t, ir.BigVal("0.1"), *constraints.MultipleOf)
}

func TestConstraints_LosslessNumericLiterals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		literal string
		want    ir.BigVal
	}{
		{"beyond float64 range", "1.8e308", "1.8e308"},
		{"far beyond float64 range", "1e400", "1e400"},
		{"past a binary float's range", "1e2000000000", "1e2000000000"},
		{"at the edge of the exponent range", "1e999999999999999999", "1e999999999999999999"},
		{"leading dot spelling", ".5", "0.5"},
		{"trailing dot spelling", "5.", "5"},
		{"huge integer beyond int64", "123456789012345678901234567890", "123456789012345678901234567890"},
		{"high-precision decimal", "0.12345678901234567890123456789", "0.12345678901234567890123456789"},
		{"exponential notation", "6.022e23", "6.022e23"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n        n: {type: number, minimum: " + testCase.literal + "}\n")
			doc, diags := schema.LowerSpec(t, spec)
			// A valid number, however spelled, is accepted with no error: the
			// library's float64/JSON complaint is not surfaced.
			openapitest.RequireNoErrorDiags(t, diags)
			constraints := propertyConstraints(t, doc, "S", "n")
			require.NotNil(t, constraints.Min)
			assert.Equal(t, testCase.want, *constraints.Min)
		})
	}
}

// TestConstraints_ABoundPastTheExponentRangeIsRefused pins the far side of the
// range the rows above reach the edge of: a bound whose leading digit carries a
// power of ten past ir.MaxDecimalExp is reported once, as the numeric-precision
// error every unreadable bound draws, and is dropped rather than recorded.
func TestConstraints_ABoundPastTheExponentRangeIsRefused(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n        n: {type: number, minimum: 1e1000000000000000000}\n")
	doc, diags := schema.LowerSpec(t, spec)

	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.NumericPrecision, ir.SeverityError),
		"one numeric-precision error, got: %+v", diags)
	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 1)
	if constraints := model.Properties[0].Constraints; constraints != nil {
		assert.Nil(t, constraints.Min, "a refused bound is dropped, not recorded")
	}
}

// TestConstraints_HoistedSubSchemaBadBoundSingleError pins that a malformed bound
// on a component-property sub-schema reached by a $ref is reported exactly once,
// even though the sub-schema's constraints are read from two positions (the owning
// property and the $ref hoist).
//
// What holds it is identity de-duplication in compile.Diags. Both reads stamp
// this same pointer, so the two diagnostics agree in severity, code, message and
// provenance, and the second is dropped as a repeat. Removing that dedup is what
// reddens this test — it then reports the identical error twice.
func TestConstraints_HoistedSubSchemaBadBoundSingleError(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    Foo:\n      type: object\n      properties:\n        bar: {type: number, minimum: hello}\n" +
		"    User:\n      type: object\n      properties:\n        b: {$ref: '#/components/schemas/Foo/properties/bar'}\n")
	_, diags := schema.LowerSpec(t, spec)
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.NumericPrecision, ir.SeverityError),
		"one error for the shared bad bound, got: %+v", diags)
}

// TestConstraints_ExclusiveWrongDialectForm pins that an exclusiveMinimum/Maximum
// written in the wrong form for the document's dialect is reported as a single
// error, not silently accepted as a degenerate constraint: a boolean under the
// 2020-12 dialect (3.1/3.2) and a number under 3.0.
func TestConstraints_ExclusiveWrongDialectForm(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, version, value string
	}{
		{"boolean under 3.1", "3.1.0", "true"},
		{"boolean under 3.2", "3.2.0", "false"},
		{"number under 3.0", "3.0.3", "5"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer(testCase.version,
				"    S:\n      type: object\n      properties:\n        n: {type: number, exclusiveMinimum: "+testCase.value+"}\n")
			doc, diags := schema.LowerSpec(t, spec)
			require.NotNil(t, doc)
			assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.ExclusiveBoundForm, ir.SeverityError),
				"one dialect-form error, got: %+v", diags)
			// The degenerate bound is dropped, not recorded.
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok)
			for _, property := range model.Properties {
				if property.WireName == "n" && property.Constraints != nil {
					assert.Nil(t, property.Constraints.ExclusiveMin, "wrong-form exclusive bound is not set")
				}
			}
		})
	}
}

func TestConstraints_TypeWrongBoundYieldsSingleError(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n        n: {type: number, minimum: hello}\n")
	_, diags := schema.LowerSpec(t, spec)
	// Exactly one diagnostic: Morphic's error with the schema's own provenance.
	// The library emits two redundant float64 type-mismatch findings on the same
	// keyword; load suppresses both because Morphic owns numeric-bound keywords.
	require.Len(t, diags, 1, "one diagnostic for a type-wrong bound, got: %+v", diags)
	assert.Equal(t, diag.NumericPrecision, diags[0].Code)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.NotEmpty(t, diags[0].Provenance.Pointer)
}

func TestConstraints_NonNumericMinimumErrors(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n        n: {type: number, minimum: hello}\n")
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	// A genuinely non-numeric bound is never dropped silently: Morphic owns the
	// keyword and reports it as an error with the property's exact provenance.
	var reported bool
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.NumericPrecision {
			reported = true
			assert.Equal(t, ir.SeverityError, diagnostic.Severity)
		}
	}
	assert.True(t, reported, "a non-numeric minimum yields an error diagnostic")
}

// propertyConstraints returns the constraints of a named model's property.
func propertyConstraints(t *testing.T, doc *ir.Document, model, wire string) *ir.Constraints {
	t.Helper()
	irModel, ok := typeByName(doc, model).(*ir.Model)
	require.True(t, ok)
	for _, property := range irModel.Properties {
		if property.WireName == wire {
			require.NotNil(t, property.Constraints, "property %s has constraints", wire)
			return property.Constraints
		}
	}
	t.Fatalf("property %s not found", wire)
	return nil
}

// TestComponentConstraints_DiagnosticProvenance covers the diagnostic-stamping
// loop: a scalar component whose numeric bound is not a valid number surfaces a
// numeric-precision error stamped with the component's own pointer.
func TestComponentConstraints_DiagnosticProvenance(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    BadN: {type: number, minimum: hello}\n")
	_, diags := schema.LowerSpec(t, spec)
	var found bool
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.NumericPrecision {
			found = true
			assert.NotEmpty(t, diagnostic.Provenance.Pointer, "component numeric diagnostic carries its pointer")
			assert.Equal(t, ir.SeverityError, diagnostic.Severity, "a non-numeric bound is an error")
		}
	}
	assert.True(t, found, "a non-numeric component bound is reported")
}

// boundedRef and boundedNullable are the two spellings of a position that
// lowers to a reference, each writing all three collection bounds.
const (
	boundedRef      = "{$ref: '#/components/schemas/Tags', minItems: 1, maxItems: 3, uniqueItems: true}"
	boundedNullable = "{oneOf: [{$ref: '#/components/schemas/Tags'}, {type: 'null'}], " +
		"minItems: 1, maxItems: 3, uniqueItems: true}"
	tagsSchema = "    Tags: {type: array, items: {type: string}}\n"
)

// allBounds is what boundedRef and boundedNullable state.
func allBounds() *ir.Constraints {
	return &ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(3)), UniqueItems: true}
}

// TestCollectionBound_BesideAReferenceReachesTheAlias pins
// docs/compilers/openapi.md#constraints at every position that hoists an alias
// over a reference: the bounds land on it, none is also kept, and none is
// reported as having no home.
func TestCollectionBound_BesideAReferenceReachesTheAlias(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, schema string
		at           ir.TypeID
		pointer      string
	}{
		{"component", boundedRef, componentID("S"), "/components/schemas/S"},
		{"nullable component", boundedNullable, componentID("S"), "/components/schemas/S"},
		{"items", "{type: array, items: " + boundedRef + "}",
			"type/anonymous/components/schemas/S/items", "/components/schemas/S/items"},
		{"nullable items", "{type: array, items: " + boundedNullable + "}",
			"type/anonymous/components/schemas/S/items", "/components/schemas/S/items"},
		{"prefixItems", "{type: array, prefixItems: [" + boundedRef + "]}",
			"type/anonymous/components/schemas/S/prefixItems/0", "/components/schemas/S/prefixItems/0"},
		{"additionalProperties", "{type: object, additionalProperties: " + boundedRef + "}",
			"type/anonymous/components/schemas/S/additionalProperties", "/components/schemas/S/additionalProperties"},
		{"union branch", "{oneOf: [" + boundedRef + ", {type: string}]}",
			"type/anonymous/components/schemas/S/oneOf/0", "/components/schemas/S/oneOf/0"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+"    S: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			alias, ok := doc.Types[testCase.at].(*ir.Scalar)
			require.True(t, ok, "the position owns an alias: %#v", doc.Types[testCase.at])
			assert.Equal(t, allBounds(), alias.Constraints)
			assert.Empty(t, alias.Unmodeled, "a bound the alias holds is not also kept")
			assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, testCase.pointer),
				"a bound the alias holds is not reported as homeless: %+v", diags)
		})
	}
}

// TestCollectionBound_BesideAReferenceReachesTheCarrier pins the same rule at a
// property, which hoists no alias, for both spellings of a reference.
func TestCollectionBound_BesideAReferenceReachesTheCarrier(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
		"    Holder:\n      type: object\n      properties:\n"+
		"        ref: "+boundedRef+"\n"+
		"        nullable: "+boundedNullable+"\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	for _, wire := range []string{"ref", "nullable"} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.Equal(t, allBounds(), property.Constraints, wire)
		assert.Empty(t, property.Unmodeled, "%s: a bound the carrier holds is not also kept", wire)
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct,
			"/components/schemas/Holder/properties/"+wire), "%s: %+v", wire, diags)
	}
}

// TestCollectionBound_ARefinementReachesWhatThePositionOwns pins an allOf
// refining a $ref, which lowers to a reference as a $ref site does: a bound
// beside the allOf reaches the alias or the carrier, and so does one on its
// entry, as a value bound there does (GitHub #1312).
func TestCollectionBound_ARefinementReachesWhatThePositionOwns(t *testing.T) {
	t.Parallel()
	const refined = "{allOf: [{$ref: '#/components/schemas/Tags'}], minItems: 1, maxItems: 3, uniqueItems: true}"
	const onEntry = "{allOf: [{$ref: '#/components/schemas/Tags'}, {minItems: 1, maxItems: 3, uniqueItems: true}]}"
	doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+"    S: "+refined+"\n    B: "+onEntry+"\n"+
		"    Holder:\n      type: object\n      properties:\n        f: "+refined+"\n        onBranch: "+onEntry+"\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, withCode(diags, diag.DegradedConstruct))

	for _, name := range []string{"S", "B"} {
		alias, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "got %T", typeByName(doc, name))
		assert.Equal(t, allBounds(), alias.Constraints, name)
		assert.Empty(t, alias.Unmodeled, name)
	}
	for _, wire := range []string{"f", "onBranch"} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.Equal(t, allBounds(), property.Constraints, wire)
		assert.Empty(t, property.Unmodeled, "%s: a bound the carrier holds is not also kept", wire)
	}
}

// TestCollectionBound_OnAnEntryLandsAsItsFlatSpelling holds a bound on an
// inline entry to the same bound written with what decides the position: a
// type beside the allOf, an inline principal, a tuple or a type list. Each lands
// where that one does, on the node or the carrier, and nothing is kept.
func TestCollectionBound_OnAnEntryLandsAsItsFlatSpelling(t *testing.T) {
	t.Parallel()
	const items = "items: {type: string}"
	for name, testCase := range map[string]struct{ flat, entry string }{
		"a type beside": {"{type: array, " + items + ", maxItems: 2}", "{type: array, " + items + ", allOf: [{maxItems: 2}]}"},
		"an inline principal": {"{allOf: [{type: array, " + items + "}], maxItems: 2}",
			"{allOf: [{type: array, " + items + "}, {maxItems: 2}]}"},
		"a tuple": {"{type: array, prefixItems: [{type: string}], maxItems: 2}",
			"{type: array, prefixItems: [{type: string}], allOf: [{maxItems: 2}]}"},
		"a type list": {"{type: [array, string], " + items + ", maxItems: 2}",
			"{type: [array, string], " + items + ", allOf: [{maxItems: 2}]}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
				"    Holder:\n      type: object\n      properties:\n        flat: "+testCase.flat+"\n        branch: "+testCase.entry+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, withCode(diags, diag.DegradedConstruct))
			want := &ir.Constraints{MaxItems: new(int64(2))}
			flat, entry := statedBounds(t, doc, "flat"), statedBounds(t, doc, "branch")
			assert.Equal(t, flat, entry)
			assert.Contains(t, []*ir.Constraints{flat.carrier, flat.node}, want)
			assert.Empty(t, propertyOf(t, doc, "Holder", "branch").Unmodeled)
			assert.Empty(t, doc.Types[propertyOf(t, doc, "Holder", "branch").Type.Target].Common().Unmodeled)
		})
	}
}

// bounds is what a position states of its collection: on its carrier, and on
// the collection node it lowered to, a type list's List variant included.
type bounds struct {
	carrier, node *ir.Constraints
}

// statedBounds reads the bounds Holder's property wire states.
func statedBounds(t *testing.T, doc *ir.Document, wire string) bounds {
	t.Helper()
	property := propertyOf(t, doc, "Holder", wire)
	out := bounds{carrier: property.Constraints}
	typeDef := doc.Types[property.Type.Target]
	if union, ok := typeDef.(*ir.Union); ok {
		require.NotEmpty(t, union.Variants)
		typeDef = doc.Types[union.Variants[0].Type.Target]
	}
	switch n := typeDef.(type) {
	case *ir.List:
		out.node = n.Constraints
		return out
	case *ir.Tuple:
		out.node = n.Constraints
		return out
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.Enum, *ir.MapT, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	t.Fatalf("%s lowered to %T", wire, typeDef)
	return out
}

// TestCollectionBound_OnAnEntryIntersectsInEveryOrder pins that the conjuncts
// writing one collection bound agree by intersecting, as value bounds do: the
// tightest count lands, and a uniqueItems any of them writes holds.
func TestCollectionBound_OnAnEntryIntersectsInEveryOrder(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/Tags'}"
	a, b := "{minItems: 1, maxItems: 5}", "{minItems: 3, maxItems: 4, uniqueItems: true}"
	want := &ir.Constraints{MinItems: new(int64(3)), MaxItems: new(int64(4)), UniqueItems: true}
	for _, written := range []string{
		"{allOf: [" + ref + ", " + a + ", " + b + "]}",
		"{allOf: [" + ref + ", " + b + ", " + a + "]}",
		"{allOf: [" + ref + ", " + a + "], minItems: 3, maxItems: 4, uniqueItems: true}",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
			"    Holder:\n      type: object\n      properties:\n        f: "+written+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		property := propertyOf(t, doc, "Holder", "f")
		assert.Equal(t, want, property.Constraints, written)
		assert.Empty(t, property.Unmodeled, written)
	}
}

// TestCollectionBound_OnAnEntryWithNoFieldStaysWithItsEntry pins the bounds an
// entry keeps under their own keys, reported at the entry: one ir.Constraints
// cannot state, and one where the position has no collection to bound, as it
// is kept beside the type, so the carrier holds none of it. A false
// uniqueItems is no such bound: it says nothing
// (TestCollectionBound_AFalseUniqueItemsSaysNothing).
func TestCollectionBound_OnAnEntryWithNoFieldStaysWithItsEntry(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/Tags'}"
	const noHome = " written on this inline entry"
	for name, testCase := range map[string]struct {
		written, entry, key, report string
		held                        *ir.Constraints
	}{
		"a count past int64": {"{allOf: [" + ref + ", {minItems: 99999999999999999999}]}", "allOf/1", "minItems",
			"past what a 64-bit integer holds", nil},
		"a string": {"{type: string, allOf: [{minItems: 1}]}", "allOf/0", "minItems", "no home for minItems" + noHome, nil},
		"an object": {"{allOf: [{properties: {a: {type: string}}}, {minItems: 1}]}", "allOf/1", "minItems",
			"no home for minItems" + noHome, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
				"    Holder:\n      type: object\n      properties:\n        f: "+testCase.written+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			property := propertyOf(t, doc, "Holder", "f")
			assert.Equal(t, testCase.held, property.Constraints)
			kept := property.Unmodeled
			if model, composed := doc.Types[property.Type.Target].(*ir.Model); composed {
				assert.Nil(t, model.Constraints)
				kept = model.Unmodeled
			}
			assert.Equal(t, []string{"openapi:" + testCase.key}, unmodeledKeys(kept))
			at := "/components/schemas/Holder/properties/f/" + testCase.entry
			assert.Equal(t, jsontext.Pointer(at+"/"+testCase.key), kept["openapi:"+testCase.key].Provenance.Pointer)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), testCase.report)
		})
	}
}

// TestCollectionBound_BesideAnExpandedDynamicRefReachesWhatThePositionOwns pins
// the third position that lowers to a reference. What it keeps unread turns on
// what the reader filled, as a $ref site's does, so a bound the reader cannot
// state is kept verbatim and reported rather than read as a false 0, and a
// false uniqueItems, which equals the keyword left out, is kept nowhere.
func TestCollectionBound_BesideAnExpandedDynamicRefReachesWhatThePositionOwns(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(`    Node:
      $dynamicAnchor: node
      type: array
      items: {type: string}
    Holder:
      type: object
      properties:
        carried: {$dynamicRef: '#node', maxItems: 3}
        unread: {$dynamicRef: '#node', maxItems: 1e400, uniqueItems: false}
    Element: {type: array, items: {$dynamicRef: '#node', maxItems: 4}}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	carried := propertyOf(t, doc, "Holder", "carried")
	assert.Equal(t, &ir.Constraints{MaxItems: new(int64(3))}, carried.Constraints)
	assert.Empty(t, carried.Unmodeled, "a bound the carrier holds is not also kept")
	unread := propertyOf(t, doc, "Holder", "unread")
	assert.Nil(t, unread.Constraints)
	assert.Equal(t, []string{"openapi:maxItems"}, unmodeledKeys(unread.Unmodeled))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Holder/properties/unread"))
	alias, ok := doc.Types["type/anonymous/components/schemas/Element/items"].(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MaxItems: new(int64(4))}, alias.Constraints)
	assert.Empty(t, alias.Unmodeled, "a bound the alias holds is not also kept")
}

// TestCollectionBound_BesideARefIn30IsReadAsIn31 pins the dialect the rule
// docs/compilers/openapi.md#ref-use-site reads alike: the bound lands the same
// way, under the warning that says OpenAPI 3.0 ignores it.
func TestCollectionBound_BesideARefIn30IsReadAsIn31(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", tagsSchema+
		"    Holder:\n      type: object\n      properties:\n"+
		"        f: {$ref: '#/components/schemas/Tags', minItems: 1}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	assert.Equal(t, &ir.Constraints{MinItems: new(int64(1))}, propertyOf(t, doc, "Holder", "f").Constraints)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.LaterVersionConstruct, "/components/schemas/Holder/properties/f/minItems"))
}

// TestCollectionBound_ARedeclaredFieldFoldsIt pins the merge over a bound the
// carrier holds (docs/compilers/openapi.md#allof-redeclared-property): as a
// value bound does, it takes the intersection of the declarations, the larger
// minItems and the smaller maxItems in either order, and is not also kept.
func TestCollectionBound_ARedeclaredFieldFoldsIt(t *testing.T) {
	t.Parallel()
	ref := "{$ref: '#/components/schemas/Tags', "
	for _, testCase := range []struct {
		name, a, b string
		want       *ir.Constraints
	}{
		{"agreeing", ref + "minItems: 1}", ref + "minItems: 1}", &ir.Constraints{MinItems: new(int64(1))}},
		{"each its own", ref + "minItems: 1}", ref + "maxItems: 2}",
			&ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(2))}},
		{"the larger minItems second", ref + "minItems: 1}", ref + "minItems: 2}", &ir.Constraints{MinItems: new(int64(2))}},
		{"the larger minItems first", ref + "minItems: 2}", ref + "minItems: 1}", &ir.Constraints{MinItems: new(int64(2))}},
		{"the smaller maxItems", ref + "maxItems: 5}", ref + "maxItems: 3}", &ir.Constraints{MaxItems: new(int64(3))}},
		{"uniqueItems from either", ref + "minItems: 1}", ref + "uniqueItems: true}",
			&ir.Constraints{MinItems: new(int64(1)), UniqueItems: true}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := settledSpec(t, tagsSchema, testCase.a, testCase.b)

			property := propertyOf(t, doc, "T", "v")
			assert.Equal(t, testCase.want, property.Constraints)
			assert.Empty(t, property.Unmodeled, "the fold reads the typed field")
			assert.Empty(t, diags)
		})
	}
}

// TestCollectionBound_RedeclaredListsAreJudgedByTheirElementsBounds pins what
// an element alias's bound now gives the fold: two lists alike in all but it
// are judged by it, the narrower winning in either order, and two that
// intersect overlap, keeping the first and reporting the other.
func TestCollectionBound_RedeclaredListsAreJudgedByTheirElementsBounds(t *testing.T) {
	t.Parallel()
	list := func(bound string) string {
		return "{type: array, items: {$ref: '#/components/schemas/Tags', " + bound + "}}"
	}
	for _, testCase := range []struct {
		name, a, b string
		kept       ir.TypeID
	}{
		{"the narrower second", list("maxItems: 5"), list("maxItems: 3"), "type/anonymous/components/schemas/T/allOf/1/properties/v"},
		{"the narrower first", list("maxItems: 3"), list("maxItems: 5"), "type/anonymous/components/schemas/T/allOf/0/properties/v"},
		{"meeting", list("minItems: 1"), list("maxItems: 3"), "type/composed/components/schemas/T/allOf/properties/v"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := settledSpec(t, tagsSchema, testCase.a, testCase.b)
			openapitest.RequireNoErrorDiags(t, diags)

			property := propertyOf(t, doc, "T", "v")
			assert.Equal(t, testCase.kept, property.Type.Target)
			assert.Empty(t, property.Unmodeled)
			assert.Empty(t, diags)
		})
	}
	doc, _ := settledSpec(t, tagsSchema, list("minItems: 1"), list("maxItems: 3"))
	irList, ok := doc.Types["type/composed/components/schemas/T/allOf/properties/v"].(*ir.List)
	require.True(t, ok, "two lists whose elements intersect sit on a list built of both")
	element, ok := doc.Types[irList.ElementType.Target].(*ir.Scalar)
	require.True(t, ok, "whose element is built of both elements")
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(3))}, element.Constraints)
}

// TestCollectionBound_ADefaultIsJudgedAgainstTheAliasHoldingIt pins the merge's
// admission reading what the alias now carries: a default the element's bound
// refuses is not taken, and one it admits is.
func TestCollectionBound_ADefaultIsJudgedAgainstTheAliasHoldingIt(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, bound string
		taken       bool
	}{{"refused", "maxItems: 1", false}, {"admitted", "maxItems: 2", true}} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := settledSpec(t, tagsSchema,
				"{type: array, items: {$ref: '#/components/schemas/Tags', "+testCase.bound+"}}",
				"{type: array, items: {$ref: '#/components/schemas/Tags'}, default: [[a, b]]}")
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Equal(t, testCase.taken, propertyOf(t, doc, "T", "v").Default != nil)
		})
	}
}

// TestCollectionBound_BesideAValueBoundReachesOneConstraints pins the
// combination: a position writing both kinds holds both, on one ir.Constraints,
// where the schema it names declares no type and so excludes neither.
func TestCollectionBound_BesideAValueBoundReachesOneConstraints(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Base: {description: declares no type}\n"+
			"    S: {$ref: '#/components/schemas/Base', minItems: 1, maxLength: 9}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	alias, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(1)), MaxLength: new(int64(9))}, alias.Constraints)
}

// TestCollectionBound_ALiteralReadExactlyReachesConstraints pins the spellings
// of a count the parser's model reads as the number they state. A floor of 0
// equals the keyword left out, so it says nothing beside the $ref and the
// alias holds no bound.
func TestCollectionBound_ALiteralReadExactlyReachesConstraints(t *testing.T) {
	t.Parallel()
	for literal, want := range map[string]*int64{
		"0": nil, "1.0": new(int64(1)), "1e3": new(int64(1000)), "1e18": new(int64(1e18)), "0x10": new(int64(16)),
		"0o17": new(int64(15)), "9223372036854775807": new(int64(9223372036854775807)),
	} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
				"    S: {$ref: '#/components/schemas/Tags', minItems: "+literal+"}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			alias, ok := typeByName(doc, "S").(*ir.Scalar)
			require.True(t, ok)
			var held *ir.Constraints
			if want != nil {
				held = &ir.Constraints{MinItems: want}
			}
			assert.Equal(t, held, alias.Constraints)
			assert.Empty(t, alias.Unmodeled)
		})
	}
}

// TestCollectionBound_ASpellingOfYAMLReachesConstraints pins the raw-node half of
// the read against the model's: an alias and a merge key state the bound as a
// plain literal does, so neither is left verbatim.
func TestCollectionBound_ASpellingOfYAMLReachesConstraints(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
		"    Anchored: {type: array, items: {type: string}, minItems: &n 2}\n"+
		"    Holder:\n      type: object\n      properties:\n"+
		"        alias: {$ref: '#/components/schemas/Tags', minItems: *n}\n"+
		"        merged: {<<: {minItems: 2}, $ref: '#/components/schemas/Tags'}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	for _, wire := range []string{"alias", "merged"} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.Equal(t, &ir.Constraints{MinItems: new(int64(2))}, property.Constraints, wire)
		assert.Empty(t, property.Unmodeled, wire)
	}
}

// TestCollectionBound_AReferenceKeepsWhatConstraintsCannotState pins the
// keeping of unread keywords to what the reader filled, at an alias and at a
// carrier alike. The parser's model reads a count past int64 as another number,
// so calling it homed would write a false bound over the verbatim one.
func TestCollectionBound_AReferenceKeepsWhatConstraintsCannotState(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, keywords string
		kept           []string
		held           *ir.Constraints
	}{
		{"integer past int64", "minItems: 99999999999999999999", []string{"openapi:minItems"}, nil},
		{"one past int64", "minItems: 9223372036854775808", []string{"openapi:minItems"}, nil},
		{"exponent past int64", "minItems: 1e19", []string{"openapi:minItems"}, nil},
		{"float past float64", "maxItems: 1e400", []string{"openapi:maxItems"}, nil},
		{"only the unreadable one", "minItems: 1, maxItems: 1e400", []string{"openapi:maxItems"},
			&ir.Constraints{MinItems: new(int64(1))}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			written := "{$ref: '#/components/schemas/Tags', " + testCase.keywords + "}"
			doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
				"    S: "+written+"\n    Holder:\n      type: object\n      properties:\n        f: "+written+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			alias, ok := typeByName(doc, "S").(*ir.Scalar)
			require.True(t, ok)
			assert.Equal(t, testCase.held, alias.Constraints)
			assert.Equal(t, testCase.kept, unmodeledKeys(alias.Unmodeled))
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S"))

			property := propertyOf(t, doc, "Holder", "f")
			assert.Equal(t, testCase.held, property.Constraints)
			assert.Equal(t, testCase.kept, unmodeledKeys(property.Unmodeled))
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Holder/properties/f"))
		})
	}
}

// TestCollectionBound_AReferenceHoldsWhereItsTypesAdmitAnArray pins what the
// alias or carrier of a position lowered to a reference holds of the
// collection bounds it writes, and what it keeps verbatim. An expanded
// $dynamicRef, a collapsed union, a $ref principal and a $ref beside a bound
// hold them where the types they admit include an array, whether or not an
// allOf principal builds the position; a collapsed union over an object keeps
// them.
func TestCollectionBound_AReferenceHoldsWhereItsTypesAdmitAnArray(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    L: {type: array, items: {type: string}}\n"+
			"    O: {type: object}\n"+
			"    E1: {$dynamicRef: '#/components/schemas/L', maxItems: 3, uniqueItems: true}\n"+
			"    E2: {oneOf: [{$ref: '#/components/schemas/L'}, {type: 'null'}], maxItems: 2, uniqueItems: true}\n"+
			"    E3: {allOf: [{$ref: '#/components/schemas/L'}], maxItems: 2, uniqueItems: true}\n"+
			"    E4: {oneOf: [{$ref: '#/components/schemas/O'}, {type: 'null'}], maxItems: 2}\n"+
			"    E5: {$ref: '#/components/schemas/L', maxItems: 2, minimum: 1}\n"+
			"    E6: {type: object, properties: {p: {oneOf: [{$ref: '#/components/schemas/L'}, {type: 'null'}], minItems: 1}}}\n"+
			"    E7: {type: array, items: {oneOf: [{$ref: '#/components/schemas/L'}, {type: 'null'}], maxItems: 4}}\n"+
			"    E8: {allOf: [{$ref: '#/components/schemas/L'}, {maxItems: 3}], minItems: 1}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	type bounds func() (*ir.Constraints, ir.Unmodeled)
	alias := func(id ir.TypeID) bounds {
		return func() (*ir.Constraints, ir.Unmodeled) {
			scalar, ok := doc.Types[id].(*ir.Scalar)
			require.True(t, ok, "%s is an alias", id)
			return scalar.Constraints, scalar.Unmodeled
		}
	}
	carrier := func() (*ir.Constraints, ir.Unmodeled) {
		property := propertyOf(t, doc, "E6", "p")
		return property.Constraints, property.Unmodeled
	}
	const component = "type/openapi/components/schemas/"
	for _, testCase := range []struct {
		name string
		read bounds
		held *ir.Constraints
		kept []string
	}{
		{"an expanded $dynamicRef", alias(component + "E1"), &ir.Constraints{MaxItems: new(int64(3)), UniqueItems: true}, nil},
		{"a collapsed union", alias(component + "E2"), &ir.Constraints{MaxItems: new(int64(2)), UniqueItems: true}, nil},
		{"a $ref principal", alias(component + "E3"), &ir.Constraints{MaxItems: new(int64(2)), UniqueItems: true}, nil},
		{"a collapsed union over an object", alias(component + "E4"), nil, []string{"openapi:maxItems"}},
		{"a $ref beside a bound", alias(component + "E5"), &ir.Constraints{MaxItems: new(int64(2))}, []string{"openapi:minimum"}},
		{"a collapsed union a property carries", carrier, &ir.Constraints{MinItems: new(int64(1))}, nil},
		{"a collapsed union as items", alias("type/anonymous/components/schemas/E7/items"), &ir.Constraints{MaxItems: new(int64(4))}, nil},
		{"a $ref principal beside a bound", alias(component + "E8"), &ir.Constraints{MaxItems: new(int64(3)), MinItems: new(int64(1))}, nil},
	} {
		held, unmodeled := testCase.read()
		assert.Equal(t, testCase.held, held, testCase.name)
		assert.Equal(t, testCase.kept, unmodeledKeys(unmodeled), testCase.name)
	}
}

// TestCollectionBound_DecidesWhetherAnAliasDecorates pins ir.Decorated to the
// line the keeping of unread keywords draws: a bound the alias holds says
// something of the value, and a description says nothing of it. A false
// uniqueItems hoists no alias at all (TestCollectionBound_AFalseUniqueItemsSaysNothing).
func TestCollectionBound_DecidesWhetherAnAliasDecorates(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		keyword   string
		decorates bool
	}{{"minItems: 1", false}, {"uniqueItems: true", false}, {"description: d", true}} {
		t.Run(testCase.keyword, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
				"    S: {type: array, items: {$ref: '#/components/schemas/Tags', "+testCase.keyword+"}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			alias := doc.Types["type/anonymous/components/schemas/S/items"]
			require.NotNil(t, alias)
			_, decorates := ir.Decorated(alias)
			assert.Equal(t, testCase.decorates, decorates)
		})
	}
}

// TestCollectionBound_AFalseUniqueItemsSaysNothing pins a uniqueItems written
// false, which equals the keyword left out (Validation 2020-12 §6.4.3): beside
// a $ref, on an entry beside one and at a list's element it is kept nowhere and
// reported nowhere, so each position lowers as the same schema without it does.
func TestCollectionBound_AFalseUniqueItemsSaysNothing(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/Tags'"
	doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
		"    S: "+ref+", uniqueItems: false}\n"+
		"    L: {type: array, items: "+ref+", uniqueItems: false}}\n"+
		"    Holder:\n      type: object\n      properties:\n"+
		"        beside: "+ref+", uniqueItems: false}\n"+
		"        entry: {allOf: ["+ref+"}, {minItems: 1, uniqueItems: false}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	alias, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, alias.Constraints)
	assert.Empty(t, alias.Unmodeled)
	list, ok := typeByName(doc, "L").(*ir.List)
	require.True(t, ok)
	assert.Equal(t, ir.TypeRef{Target: componentID("Tags")}, list.ElementType, "no alias is hoisted for the element")
	beside := propertyOf(t, doc, "Holder", "beside")
	assert.Equal(t, ir.TypeRef{Target: componentID("Tags")}, beside.Type)
	assert.Nil(t, beside.Constraints)
	assert.Empty(t, beside.Unmodeled)
	entry := propertyOf(t, doc, "Holder", "entry")
	assert.Equal(t, ir.TypeRef{Target: componentID("Tags")}, entry.Type)
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(1))}, entry.Constraints)
	assert.Empty(t, entry.Unmodeled)
	assert.Empty(t, withCode(diags, diag.DegradedConstruct), "nothing is kept, so nothing is reported")
}

// TestCollectionBound_ACarrierLeavesItToTheNodeItsPositionOwns pins one home per
// declaration: a position that lowered to a collection node holds its bounds
// there, so the carrier restates none.
func TestCollectionBound_ACarrierLeavesItToTheNodeItsPositionOwns(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Holder:\n      type: object\n      properties:\n"+
			"        list: {type: array, items: {type: string}, minItems: 1}\n"+
			"        tuple: {type: array, prefixItems: [{type: string}], maxItems: 3}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	list, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/list"].(*ir.List)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(1))}, list.Constraints)
	assert.Nil(t, propertyOf(t, doc, "Holder", "list").Constraints)

	tuple, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/tuple"].(*ir.Tuple)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MaxItems: new(int64(3))}, tuple.Constraints)
	assert.Nil(t, propertyOf(t, doc, "Holder", "tuple").Constraints)
}

// nodeConstraints returns the Constraints of a node kind with the field, and nil
// for one without.
func nodeConstraints(typeDef ir.TypeDef) *ir.Constraints {
	switch n := typeDef.(type) {
	case *ir.Scalar:
		return n.Constraints
	case *ir.Model:
		return n.Constraints
	case *ir.MapT:
		return n.Constraints
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil
}

// TestCollectionBound_ANodeOfAnotherShapeKeepsItVerbatim pins the positions the
// reference rule does not reach (docs/compilers/openapi.md#shape-applicator): a
// node the position lowered to that holds no collection takes no bound in its
// Constraints, and neither does the carrier beside it.
func TestCollectionBound_ANodeOfAnotherShapeKeepsItVerbatim(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, schema string
		kind         ir.TypeKind
	}{
		{"object", "{type: object, properties: {f: {type: string}}, minItems: 1}", ir.KindModel},
		{"map", "{type: object, additionalProperties: {type: string}, minItems: 1}", ir.KindMap},
		{"string", "{type: string, minItems: 1}", ir.KindScalar},
		{"formatted string", "{type: string, format: date, minItems: 1}", ir.KindScalar},
		{"no type", "{minItems: 1}", ir.KindScalar},
		{"enum", "{enum: [a, b], minItems: 1}", ir.KindEnum},
		{"null-only union", "{oneOf: [{type: 'null'}], minItems: 1}", ir.KindEnum},
		{"type of null", "{type: 'null', minItems: 1}", ir.KindEnum},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(
				"    S: "+testCase.schema+"\n    Holder:\n      type: object\n      properties:\n        f: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			for _, typeDef := range []ir.TypeDef{typeByName(doc, "S"), doc.Types["type/anonymous/components/schemas/Holder/properties/f"]} {
				require.NotNil(t, typeDef)
				assert.Equal(t, testCase.kind, typeDef.Kind())
				assert.Contains(t, typeDef.Common().Unmodeled, "openapi:minItems")
				assert.Nil(t, nodeConstraints(typeDef), "the node holds no bound it also keeps")
			}
			assert.Nil(t, propertyOf(t, doc, "Holder", "f").Constraints)
		})
	}
}

// TestCollectionBound_ARefNamingThePositionIsOrderInvariant pins the alias a
// $ref hoists at a property's pointer. It is a node of its own, so it holds the
// bound as the property does, whichever declaration lowered first, and the
// property is not left reading it as its own node.
func TestCollectionBound_ARefNamingThePositionIsOrderInvariant(t *testing.T) {
	t.Parallel()
	holder := "    Holder:\n      type: object\n      properties:\n        beside: " + boundedRef + "\n"
	named := "    Named: {$ref: '#/components/schemas/Holder/properties/beside'}\n"
	docs := make([]*ir.Document, 0, 2)
	for _, schemas := range []string{tagsSchema + holder + named, named + holder + tagsSchema} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(schemas))
		openapitest.RequireNoErrorDiags(t, diags)

		assert.Equal(t, allBounds(), propertyOf(t, doc, "Holder", "beside").Constraints)
		alias, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/beside"].(*ir.Scalar)
		require.True(t, ok, "the $ref hoists an alias at the property's pointer")
		assert.Equal(t, allBounds(), alias.Constraints)
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...))
}

// TestConstraints_ACountNoFieldStatesIsKeptVerbatim pins GitHub #1050 at every
// node and carrier a count reaches: a non-negative integer past what an int64
// holds, which the parser's model reads as another number, reaches no
// Constraints field and is kept verbatim under openapi:<keyword>, with one info
// at the position, beside any count the field states. One at the int64 bound is
// stated.
func TestConstraints_ACountNoFieldStatesIsKeptVerbatim(t *testing.T) {
	t.Parallel()
	const past = "99999999999999999999"
	for _, testCase := range []struct {
		name, schema, keyword string
		held                  *ir.Constraints
	}{
		{"a scalar's maxLength", "{type: string, minLength: 1, maxLength: " + past + "}", "maxLength",
			&ir.Constraints{MinLength: new(int64(1))}},
		{"a scalar's minLength past a float64", "{type: string, format: x-f, minLength: 1e400}", "minLength", nil},
		{"a model's minProperties", "{type: object, properties: {a: {type: string}}, minProperties: " + past + "}",
			"minProperties", nil},
		{"a map's maxProperties", "{type: object, additionalProperties: {type: string}, maxProperties: " + past + "}",
			"maxProperties", nil},
		{"a list's minItems", "{type: array, items: {type: string}, minItems: " + past + "}", "minItems", nil},
		{"a tuple's maxItems", "{type: array, prefixItems: [{type: string}], maxItems: 1e400}", "maxItems", nil},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    S: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			typeDef := typeByName(doc, "S")
			assert.Equal(t, []string{"openapi:" + testCase.keyword}, unmodeledKeys(typeDef.Common().Unmodeled))
			assert.Equal(t, testCase.held, heldBounds(typeDef))
			require.Len(t, diags, 1, "%+v", diags)
			assert.Equal(t, ir.SeverityInfo, diags[0].Severity)
			assert.Equal(t, jsontext.Pointer("/components/schemas/S"), diags[0].Provenance.Pointer)
			assert.Equal(t, testCase.keyword+" is past what a 64-bit integer holds, so no Constraints field states it; "+
				"kept verbatim under Unmodeled", diags[0].Message, "the node holds the keyword, so it is no homeless one")
		})
	}

	doc, diags := parseFull(t, openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n"+
		"        n: {type: string, maxLength: "+past+"}\n        max: {type: string, maxLength: 9223372036854775807}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	property := propertyOf(t, doc, "S", "n")
	assert.Nil(t, property.Constraints, "a carrier states none")
	assert.Equal(t, []string{"openapi:maxLength"}, unmodeledKeys(property.Unmodeled), "and keeps it")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S/properties/n"))
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(9223372036854775807))}, propertyOf(t, doc, "S", "max").Constraints,
		"a count at the int64 bound is stated")
	assert.Len(t, diags, 1)

	_, diags = parseFull(t, openapitest.ComponentSpec("    L: {type: array, items: {type: string}, maxLength: "+past+"}\n"))
	require.Len(t, diags, 1, "%+v", diags)
	assert.Contains(t, diags[0].Message, "has no home for maxLength", "a node holding no such count says so, whatever its size")
}

// TestConstraints_ACountPastTheDecimalRangeIsRefused pins a count past what a
// BigVal holds: no Value holds it, so it is refused as any number past that
// range kept verbatim is (docs/compilers/openapi.md#verbatim-preservation),
// reaching no field and no entry, with an error where it is written.
func TestConstraints_ACountPastTheDecimalRangeIsRefused(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    S: {type: string, format: x-f, maxLength: 1e1000000000000000000}\n"))
	typeDef := typeByName(doc, "S")
	assert.Empty(t, typeDef.Common().Unmodeled, "no entry holds it")
	assert.Nil(t, heldBounds(typeDef), "no field states it")
	require.NotEmpty(t, diags)
	for _, diagnostic := range diags {
		assert.Equal(t, ir.SeverityError, diagnostic.Severity, "%+v", diagnostic)
		assert.Equal(t, diag.UnpreservableConstruct, diagnostic.Code, "%+v", diagnostic)
	}
	assert.Equal(t, jsontext.Pointer("/components/schemas/S/maxLength"), diags[0].Provenance.Pointer, "at the count")
}

// TestConstraints_ACountTheLoadPhaseRefusesReachesNoField pins a count literal
// that is no non-negative integer, which the parser's model reads as another
// number, as none, or as the negative number it is: it reaches no Constraints
// field, and the load phase's report is its one, at a node, a carrier and a
// reference alike, a model and a map among the nodes, whose keeping of unread
// keywords would otherwise find the bound unread.
func TestConstraints_ACountTheLoadPhaseRefusesReachesNoField(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"2.5", `"3"`, "-1"} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(tagsSchema+
			"    S: {type: string, maxLength: "+literal+"}\n"+
			"    L: {type: array, items: {type: string}, maxItems: "+literal+"}\n"+
			"    R: {$ref: '#/components/schemas/Tags', maxItems: "+literal+"}\n"+
			"    O: {type: object, properties: {a: {type: string}}, maxProperties: "+literal+"}\n"+
			"    M: {type: object, additionalProperties: {type: string}, minProperties: "+literal+"}\n"))
		for _, name := range []string{"S", "L", "R", "O", "M"} {
			typeDef := typeByName(doc, name)
			assert.Empty(t, typeDef.Common().Unmodeled, "%s %s", literal, name)
			if constraints := heldBounds(typeDef); constraints != nil {
				assert.Nil(t, constraints.MaxLength, "%s %s", literal, name)
				assert.Nil(t, constraints.MaxItems, "%s %s", literal, name)
			}
		}
		assert.Len(t, diags, 5, "%s: one report each, the load phase's: %+v", literal, diags)
		assert.Equal(t, 5, openapitest.CountDiagsAt(diags, "openapi/validation/validation-type-mismatch", ir.SeverityError), literal)
	}
}

// heldBounds returns the Constraints typeDef holds, nil for a kind with none.
func heldBounds(typeDef ir.TypeDef) *ir.Constraints {
	switch n := typeDef.(type) {
	case *ir.Scalar:
		return n.Constraints
	case *ir.Model:
		return n.Constraints
	case *ir.MapT:
		return n.Constraints
	case *ir.List:
		return n.Constraints
	case *ir.Tuple:
		return n.Constraints
	case *ir.Union:
		return n.Constraints
	case *ir.Enum:
		return n.Constraints
	case *ir.Primitive, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil
}

// TestConstraints_ACountAVariantKeepsIsKeptOnce pins a count no field states
// beside a type array: kept where the variant whose type reads it keeps it, and
// not again on the union, with one report where the count is written (GitHub
// #1888), and on the union alone where no listed type reads it.
func TestConstraints_ACountAVariantKeepsIsKeptOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Obj: {type: [object, string], properties: {a: {type: string}}, maxLength: 99999999999999999999}\n"+
			"    Bare: {type: [string, integer], maxLength: 99999999999999999999}\n"+
			"    None: {type: [integer, boolean], maxLength: 99999999999999999999}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, at := range map[string]string{"Obj": "type/1", "Bare": "type/0"} {
		assert.Empty(t, typeByName(doc, name).Common().Unmodeled, "the union keeps nothing a variant kept")
		variant := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+name+"/"+at)]
		require.NotNil(t, variant, name)
		assert.Equal(t, []string{"openapi:maxLength"}, unmodeledKeys(variant.Common().Unmodeled), name)
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/"+name), "%s: reported where it is written", name)
	}
	assert.Equal(t, []string{"openapi:maxLength"}, unmodeledKeys(typeByName(doc, "None").Common().Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		"/components/schemas/None"), "which has no home for maxLength")
	assert.Len(t, diags, 3, "%+v", diags)
}

// TestConstraints_AModifierBoundingNothingIsReportedOnce pins the keeping of
// unread keywords to what the reader of a node's bounds kept: a 3.0 exclusive
// modifier with no bound beside it, on a node whose Constraints it leaves
// empty, is kept and warned of by that reader, and not kept again and reported
// as having no home. A schema that is an object by its properties takes no
// numeric bound and reads none: it is kept unread, with its info and no
// warning, as it keeps one beside any type that takes none
// (TestConstraints_AModifierATypeCannotTakeIsKeptUnread).
func TestConstraints_AModifierBoundingNothingIsReportedOnce(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3",
		"    M: {properties: {a: {type: string}}, exclusiveMinimum: true}\n"+
			"    S: {type: number, format: x-f, exclusiveMinimum: true}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, severity := range map[string]ir.Severity{"M": ir.SeverityInfo, "S": ir.SeverityWarning} {
		assert.Equal(t, []string{"openapi:exclusiveMinimum"}, unmodeledKeys(typeByName(doc, name).Common().Unmodeled), name)
		assert.NotEmpty(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, severity, "/components/schemas/"+name), name)
	}
	require.Len(t, diags, 2, "one report each: %+v", diags)
}
