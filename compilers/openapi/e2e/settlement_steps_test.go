// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// stepOrders is every order of three distinct multipleOf steps whose least
// common multiple, 60, none of them writes.
var stepOrders = [][3]string{{"4", "6", "10"}, {"4", "10", "6"}, {"6", "4", "10"}, {"6", "10", "4"}, {"10", "4", "6"}, {"10", "6", "4"}}

// threeStepsEachWay writes steps three ways: in one schema, beside its allOf
// entries; as three declarations of one field; and as two alias chains of one
// integer, I2 over I1 and J1, whose views the fold intersects.
func threeStepsEachWay(steps [3]string) string {
	a, b, c := steps[0], steps[1], steps[2]
	return componentsSpec(fmt.Sprintf(`    Flat: {type: integer, multipleOf: %[1]s, allOf: [{multipleOf: %[2]s}, {multipleOf: %[3]s}]}
    Fold:
      allOf:
        - {type: object, properties: {n: {type: integer, multipleOf: %[1]s}}}
        - {type: object, properties: {n: {type: integer, multipleOf: %[2]s}}}
        - {type: object, properties: {n: {type: integer, multipleOf: %[3]s}}}
    I0: {type: integer}
    I1: {$ref: '#/components/schemas/I0', multipleOf: %[1]s}
    I2: {$ref: '#/components/schemas/I1', multipleOf: %[2]s}
    J1: {$ref: '#/components/schemas/I0', multipleOf: %[3]s}
    Chain:
      allOf:
        - {type: object, properties: {n: {$ref: '#/components/schemas/I2'}}}
        - {type: object, properties: {n: {$ref: '#/components/schemas/J1'}}}
`, a, b, c))
}

// stepOf returns the multipleOf a constraint set holds, "" for none.
func stepOf(constraints *ir.Constraints) string {
	if constraints == nil || constraints.MultipleOf == nil {
		return ""
	}
	return string(*constraints.MultipleOf)
}

// TestSteps_ThreeStepsIntersectAlikeInEveryOrder pins the one intersection the
// schema, the fold and the view intersect through: three distinct steps
// intersect to 60 in each of their six orders, written in one schema, as three
// declarations of a field, or along two alias chains the fold reads the views
// of.
func TestSteps_ThreeStepsIntersectAlikeInEveryOrder(t *testing.T) {
	t.Parallel()
	for _, steps := range stepOrders {
		doc, diags := parseVerified(t, threeStepsEachWay(steps))

		assertNoErrorDiags(t, diags)
		flat := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "Flat"), "%v: Flat lowers to a scalar", steps)
		assert.Equal(t, "60", stepOf(flat.Constraints), "%v: in one schema", steps)
		assert.Equal(t, "60", stepOf(requireProperty(t, requireModelOf(t, doc, "Fold"), "n").Constraints), "%v: as three declarations", steps)
		chained := requireProperty(t, requireModelOf(t, doc, "Chain"), "n")
		minted := openapitest.RequireKind[*ir.Scalar](t, doc.Types[chained.Type.Target],
			"%v: the fold of two chains is a scalar", steps)
		assert.Equal(t, "60", stepOf(minted.Constraints), "%v: along two chains", steps)
	}
}

// stepPair writes steps x and y in one schema beside its allOf entry, and as
// two models' declarations of a field another model composes both of.
func stepPair(x, y string) string {
	return componentsSpec(fmt.Sprintf(`    Flat: {type: number, multipleOf: %[1]s, allOf: [{multipleOf: %[2]s}]}
    A: {type: object, properties: {n: {type: number, multipleOf: %[1]s}}}
    B: {type: object, properties: {n: {type: number, multipleOf: %[2]s}}}
    AB: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}
`, x, y))
}

// TestSteps_TwoLongStepsOneTwiceTheOtherIntersectToTheLarger pins the
// intersection's bound at each step's numerator: two 600-digit steps, one twice
// the other, intersect to the larger in one schema and in a fold, with nothing
// reported or kept, where a bound on the digits between them refused the pair.
func TestSteps_TwoLongStepsOneTwiceTheOtherIntersectToTheLarger(t *testing.T) {
	t.Parallel()
	ones, twos := strings.Repeat("1", 600), strings.Repeat("2", 600)
	doc, diags := parseVerified(t, stepPair(ones, twos))

	assert.Zero(t, countCode(diags, "openapi/degraded-construct", "/components/schemas/Flat/allOf/0"))
	assert.Zero(t, countCode(diags, "openapi/conflicting-redeclaration", "/components/schemas/A/properties/n"))
	flat := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "Flat"))
	assert.Equal(t, twos, stepOf(flat.Constraints))
	assert.Empty(t, flat.Unmodeled, "no entry is kept")
	assert.Equal(t, twos, stepOf(requireProperty(t, requireModelOf(t, doc, "AB"), "n").Constraints))
}

// TestSteps_AStepWhoseNumeratorPassesTheBoundIsRefused pins the refusal the
// numerator bound adds: 1e2000 beside 3e2000, whose numerators pass 1,024
// digits, is refused in one schema, the entry kept and reported, and in a fold,
// which reports the conflict and keeps the last declaration's step, where a
// bound on the digits written intersected them to 3e2000.
func TestSteps_AStepWhoseNumeratorPassesTheBoundIsRefused(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, stepPair("1e2000", "3e2000"))

	assert.Equal(t, 1, countCode(diags, "openapi/degraded-construct", "/components/schemas/Flat/allOf/0"))
	assert.Equal(t, 1, countCode(diags, "openapi/conflicting-redeclaration", "/components/schemas/A/properties/n"))
	flat := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "Flat"))
	assert.Equal(t, "1e2000", stepOf(flat.Constraints), "the schema's own step")
	assert.Contains(t, flat.Unmodeled, "openapi:allOf/0", "the entry it cannot intersect, kept")
	assert.Equal(t, "3e2000", stepOf(requireProperty(t, requireModelOf(t, doc, "AB"), "n").Constraints), "the last declaration's step")
}

// TestSteps_AConflictingPatternLeavesTheLengthsJudged pins the pass's settle
// over an intersection: two patterns no one value holds conflict, and the
// lengths beside them are still judged, so a minimum of 5 under a maximum of 2
// draws pass/unsatisfiable-bounds with the patterns apart and alike.
func TestSteps_AConflictingPatternLeavesTheLengthsJudged(t *testing.T) {
	t.Parallel()
	_, diags := parseVerified(t, componentsSpec(`    A: {type: string, pattern: '^a', maxLength: 2}
    B: {allOf: [{$ref: '#/components/schemas/A'}], pattern: '^b', minLength: 5}
    C: {allOf: [{$ref: '#/components/schemas/A'}], minLength: 5}
`))

	for _, name := range []string{"B", "C"} {
		assert.Equal(t, 1, countCode(diags, "pass/unsatisfiable-bounds", "/components/schemas/"+name), name)
	}
}

// defaultUnderAStep is a field declared a multiple of 7 in one entry and given
// value as its default in another.
func defaultUnderAStep(value string) string {
	return componentsSpec(fmt.Sprintf(`    M:
      allOf:
        - {type: object, properties: {n: {type: integer, multipleOf: 7}}}
        - {type: object, properties: {n: {type: integer, default: %s}}}
`, value))
}

// TestSteps_ADefaultPastTheJudgmentsBoundIsAdoptedUnjudged pins the
// multiple-of judgment's bound in the fold: under a step of 7, a default of
// 1,023 digits, 1,024 between them, is judged, a multiple adopted and one off
// the step refused, while one of 1,024 digits, which the judgment reads no
// further, is adopted unjudged, since what it cannot read refuses nothing.
func TestSteps_ADefaultPastTheJudgmentsBoundIsAdoptedUnjudged(t *testing.T) {
	t.Parallel()
	for value, adopted := range map[string]bool{
		strings.Repeat("7", 1023):       true,
		strings.Repeat("7", 1022) + "8": false,
		strings.Repeat("7", 1023) + "8": true,
	} {
		doc, diags := parseVerified(t, defaultUnderAStep(value))

		assertNoErrorDiags(t, diags)
		field := requireProperty(t, requireModelOf(t, doc, "M"), "n")
		if !adopted {
			assert.Nil(t, field.Default, "%d digits: not adopted", len(value))
			continue
		}
		require.NotNil(t, field.Default, "%d digits: adopted", len(value))
		assert.Equal(t, ir.DecimalLiteral(value), field.Default.Number)
	}
}
