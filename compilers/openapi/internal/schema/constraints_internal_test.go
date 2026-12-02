// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/references"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// TestConstraintsOf_NonSchemaInputs covers a nil and a boolean schema, plus a
// well-formed reference besides: none of the three leaves a body with
// constraint keywords on it, so ConstraintsOf reports none either way.
func TestConstraintsOf_NonSchemaInputs(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	for _, schema := range []*statement.Schema{
		nil,
		Standalone(oas3.NewJSONSchemaFromBool(true)).Schema,
		Standalone(oas3.NewJSONSchemaFromReference("#/components/schemas/Other")).Schema,
	} {
		var kept ir.Unmodeled
		cons, diags := ConstraintsOf(lowerer.Ctx, &kept, schema, nil, "/p", everyKindButNull)
		assert.Nil(t, cons)
		assert.Empty(t, diags)
		assert.Empty(t, kept)
	}
}

// TestReferenceConstraintsOf_NilSchema pins that a position with no schema reads
// as ConstraintsOf reads it, holding nothing.
func TestReferenceConstraintsOf_NilSchema(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	var kept ir.Unmodeled
	cons, diags := referenceConstraintsOf(lowerer.Ctx, &kept, nil, nil, ir.TypeRef{}, "/p")
	assert.Nil(t, cons)
	assert.Empty(t, diags)
	assert.Empty(t, kept)
}

// TestReferenceHolds_NoCollectionBoundIsHeld pins the switch's default, which
// no reader of a reference's collection bounds reaches: a keyword that is no
// collection bound.
func TestReferenceHolds_NoCollectionBoundIsHeld(t *testing.T) {
	t.Parallel()
	assert.False(t, referenceHolds(StandaloneSchema(&oas3.Schema{}), "pattern"))
}

// TestConstraintsOf_EmptyRefSchema covers a $ref pointer that is present but
// empty: annotation.At reads it as a declaration, since its reference's text is
// empty, so ConstraintsOf meets a body that carries only Ref and finds no
// constraint keywords. The parser never emits this shape, so it is built by
// hand.
func TestConstraintsOf_EmptyRefSchema(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	jsonSchema := oas3.NewJSONSchemaFromSchema[oas3.Referenceable](&oas3.Schema{Ref: new(references.Reference(""))})
	var kept ir.Unmodeled
	cons, diags := ConstraintsOf(lowerer.Ctx, &kept, Standalone(jsonSchema).Schema, nil, "/p", everyKindButNull)
	assert.Nil(t, cons)
	assert.Empty(t, diags)
	assert.Empty(t, kept)
}

// TestStampConstraintDiags_RelocatesEveryDiagnosticToTheReadingPointer pins what
// makes two reads of one sub-schema dedup rather than report twice: the
// diagnostics a constraint read produces are located at the position that read
// it, not at the position that declared it.
func TestStampConstraintDiags_RelocatesEveryDiagnosticToTheReadingPointer(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	in := []ir.Diagnostic{
		{Code: diag.DegradedConstruct, Provenance: ir.Provenance{Pointer: "/elsewhere"}},
		{Code: diag.NumericPrecision, Provenance: ir.Provenance{Source: 9, Pointer: "/other"}},
	}

	got := stampConstraintDiags(lowerer.Ctx, in, "/components/schemas/S")

	require.Len(t, got, 2)
	for _, diagnostic := range got {
		assert.Equal(t, ir.Provenance{Source: 0, Pointer: "/components/schemas/S"}, diagnostic.Provenance,
			"every diagnostic is relocated, not just the first")
	}
	assert.Equal(t, diag.NumericPrecision, got[1].Code, "only the provenance changes")
}

// TestCompareCounts_OrdersLiteralsExactly pins compareCounts on spellings of
// one value and on powers of ten past what an ir.Decimal holds, where reading
// either through a float64 or an int64 would tie or wrap, a carry crossing such
// a power's digits among them, and on an exponent no count is written with,
// read as 0.
func TestCompareCounts_OrdersLiteralsExactly(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		a, b string
		want int
	}{
		{"99999999999999999999", "88888888888888888888", 1},
		{"100000000000000000000", "1e20", 0},
		{"1E20", "0.0001e24", 0},
		{"+00012.30e19", "123e18", 0},
		{"100000000000000000001", "1e20", 1},
		{"1e1000000000000000000", "2e1000000000000000000", -1},
		{"1e99999999999999999999", "9e1000000000000000000", 1},
		{"1e400", "99999999999999999999", 1},
		{"1e1000000000000000000", "10e999999999999999999", 0},
		{"1e1000000000000000000", "1000e999999999999999998", -1},
		{"1e1000000000000000000", "0.001e1000000000000000003", 0},
		{"0.0001e1000000000000000003", "1e999999999999999999", 0},
		{"123e1000000000000000000", "0.00124e1000000000000000005", -1},
		{"1e10000000000000000000", "9e9999999999999999999", 1},
		{"1ex", "1", 0},
		{"1e-10000000000000000000", "1", 0},
		{"1e-1000000000000000000", "1", 0},
	} {
		assert.Equal(t, testCase.want, compareCounts(testCase.a, testCase.b), "%s against %s", testCase.a, testCase.b)
		assert.Equal(t, -testCase.want, compareCounts(testCase.b, testCase.a), "%s against %s", testCase.b, testCase.a)
	}
}

// TestBoundsHeldAt_DecidesValueCollectionAndNumberText pins that boundsHeldAt
// decides once which value, collection, and number-as-text bounds a position's
// own node holds, and which node keywords its builder reads off a flattened
// entry: a string's format and content vocabulary, a number as text's format,
// an array's `items` group. collectionBoundsIntersectedWithFlattenedEntries
// honors homes.collection directly.
func TestBoundsHeldAt_DecidesValueCollectionAndNumberText(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})

	str := StandaloneSchema(&oas3.Schema{Type: oas3.NewTypeFromString(oas3.SchemaTypeString)})
	assert.Equal(t, boundHomes{value: kindString, format: true, content: true}, boundsHeldAt(lowerer.Ctx, str, "/components/schemas/Str"))

	arr := StandaloneSchema(&oas3.Schema{Type: oas3.NewTypeFromString(oas3.SchemaTypeArray)})
	assert.Equal(t, boundHomes{collection: true, elements: true}, boundsHeldAt(lowerer.Ctx, arr, "/components/schemas/Arr"))

	numText := StandaloneSchema(&oas3.Schema{
		Type:   oas3.NewTypeFromString(oas3.SchemaTypeString),
		Format: new("int64"),
	})
	assert.Equal(t, boundHomes{otherText: keySetOf(valueConstraintKeywords...), root: rootTextOfNumber, format: true},
		boundsHeldAt(lowerer.Ctx, numText, "/components/schemas/NumText"))

	instant := StandaloneSchema(&oas3.Schema{
		Type:   oas3.NewTypeFromString(oas3.SchemaTypeString),
		Format: new("date-time"),
	})
	assert.Equal(t, boundHomes{otherText: keySetOf("maxLength", "minLength", "pattern"), root: rootTextOfValue, format: true, content: true},
		boundsHeldAt(lowerer.Ctx, instant, "/components/schemas/Instant"), "an instant's text holds no length or pattern of its own")

	jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader("{minItems: 2}"), jsonSchema)
	require.NoError(t, err)
	require.Empty(t, valErrs)
	entry := []annotation.FlattenedAllOfEntry{{Node: StandaloneSchema(jsonSchema.GetSchema()), At: "/components/schemas/Arr/allOf/0"}}
	assert.Nil(t, collectionBoundsIntersectedWithFlattenedEntries(nil, entry, boundHomes{}))
	got := collectionBoundsIntersectedWithFlattenedEntries(nil, entry, boundHomes{collection: true})
	require.NotNil(t, got)
	assert.Equal(t, new(int64(2)), got.MinItems)
}

// TestIntersectTextBounds_ConjunctsIntersectingInNoValueGiveNone holds the
// reading of a text variant's bounds to the fold's: two flattened entries
// writing patterns no one value holds intersect in none, so the variant takes
// neither, and a bound one flattened entry writes alone it takes from that
// flattened entry.
func TestIntersectTextBounds_ConjunctsIntersectingInNoValueGiveNone(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    L: {type: [string, boolean], format: int64}\n"+
		"    A: {pattern: a, minLength: 2}\n"+
		"    B: {pattern: b}\n"))
	flattenedEntries := []annotation.FlattenedAllOfEntry{
		{Node: StatedIn(lowerer, componentSchema(t, lowerer, "A"))},
		{Node: StatedIn(lowerer, componentSchema(t, lowerer, "B"))},
	}
	got := intersectTextBounds(lowerer.Ctx, StatedIn(lowerer, componentSchema(t, lowerer, "L")), flattenedEntries, rootTextOfNumber.ownKept())
	assert.Equal(t, keyBit("minLength"), got.intersected)
	assert.Equal(t, map[string]int{"minLength": 0}, got.kept)
}

// TestBoundValue_SpellsTheValueABoundStatesInItsOneField pins the value an
// intersected bound no conjunct writes is kept as: a number or a count its
// field holds, and none where its field is unset, where the pair's other field
// is set beside it, as a 3.0 bound intersected with its exclusive modifier, or
// for a pattern, which intersects only one written alike.
func TestBoundValue_SpellsTheValueABoundStatesInItsOneField(t *testing.T) {
	t.Parallel()
	six, four := ir.BigVal("6"), ir.BigVal("4")
	three := int64(3)
	for _, testCase := range []struct {
		keyword string
		cons    ir.Constraints
		want    string
	}{
		{"minimum", ir.Constraints{Min: &six}, "6"},
		{"minimum", ir.Constraints{Min: &six, ExclusiveMin: &four}, ""},
		{"exclusiveMinimum", ir.Constraints{ExclusiveMin: &six}, "6"},
		{"maximum", ir.Constraints{Max: &six}, "6"},
		{"exclusiveMaximum", ir.Constraints{ExclusiveMax: &six}, "6"},
		{"multipleOf", ir.Constraints{MultipleOf: &six}, "6"},
		{"multipleOf", ir.Constraints{}, ""},
		{"minLength", ir.Constraints{MinLength: &three}, "3"},
		{"maxLength", ir.Constraints{MaxLength: &three}, "3"},
		{"minProperties", ir.Constraints{MinProperties: &three}, "3"},
		{"maxProperties", ir.Constraints{MaxProperties: &three}, "3"},
		{"maxProperties", ir.Constraints{}, ""},
		{"pattern", ir.Constraints{Pattern: "a"}, ""},
	} {
		got, ok := boundValue(testCase.keyword, testCase.cons)
		assert.Equal(t, testCase.want != "", ok, "%s %+v", testCase.keyword, testCase.cons)
		assert.Equal(t, testCase.want, string(got), "%s %+v", testCase.keyword, testCase.cons)
	}
}
