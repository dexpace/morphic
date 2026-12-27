// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// redeclared lowers a model declaring field v as a and as b, and returns the
// field, the document and what it reported.
func redeclared(t *testing.T, a, b string) (ir.Property, *ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags := schema.LowerSpec(t, nonBareSpec("", a, b))
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("T")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 1)
	return model.Properties[0], doc, diags
}

// TestAllOf_ABoundTakesItsTightestValueInEitherOrder pins a field typed by a
// shared primitive, where a bound sits on the property. Each pair is declared
// looser first as well as tighter first, since the first declaration's bound used
// to be kept: a fixture declaring only the tighter first passes on that code.
func TestAllOf_ABoundTakesItsTightestValueInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name            string
		looser, tighter string
		want            *ir.Constraints
	}{
		{
			"maxLength", "{type: string, maxLength: 20}", "{type: string, maxLength: 10}",
			&ir.Constraints{MaxLength: new(int64(10))},
		},
		{
			"minLength", "{type: string, minLength: 1}", "{type: string, minLength: 5}",
			&ir.Constraints{MinLength: new(int64(5))},
		},
		{
			"minimum", "{type: number, minimum: 1}", "{type: number, minimum: 5.5}",
			&ir.Constraints{Min: new(ir.DecimalLiteral("5.5"))},
		},
		{
			"maximum", "{type: number, maximum: 1e3}", "{type: number, maximum: 999}",
			&ir.Constraints{Max: new(ir.DecimalLiteral("999"))},
		},
		{
			"an exclusive bound, under its own keyword", "{type: number, exclusiveMinimum: 10}", "{type: number, exclusiveMinimum: 20}",
			&ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("20"))},
		},
		{
			// A magnitude no rational holds still has to be ordered: a bound
			// waved through at that scale would keep the first declaration's.
			"a minimum too large for a rational", "{type: number, minimum: 1e1000001}", "{type: number, minimum: 2e1000001}",
			&ir.Constraints{Min: new(ir.DecimalLiteral("2e1000001"))},
		},
		{
			// A step whose numerator passes the 1,024 digits a step intersection reads
			// intersects no other, so the scale no rational holds is below one.
			"a step too fine for a rational", "{type: number, multipleOf: 1e-1000002}", "{type: number, multipleOf: 1e-1000001}",
			&ir.Constraints{MultipleOf: new(ir.DecimalLiteral("1e-1000001"))},
		},
		{
			"multipleOf, one dividing the other", "{type: number, multipleOf: 0.5}", "{type: number, multipleOf: 2}",
			&ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))},
		},
		{
			"multipleOf, neither dividing", "{type: number, multipleOf: 4}", "{type: number, multipleOf: 6}",
			&ir.Constraints{MultipleOf: new(ir.DecimalLiteral("12"))},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range [][2]string{{testCase.looser, testCase.tighter}, {testCase.tighter, testCase.looser}} {
				property, _, diags := redeclared(t, order[0], order[1])

				assert.Equal(t, testCase.want, property.Constraints)
				assert.Empty(t, diags, "a bound the field implies is no disagreement")
				assert.Empty(t, property.Unmodeled, "and nothing of it is lost")
			}
		})
	}
}

// TestAllOf_ANodesBoundsReachTheFieldInEitherOrder pins a field whose type's own
// node holds its bounds: a list, a map, a tuple, and a string of an unknown
// format. A bound one declaration adds reaches the field's type, on the declared
// node where one says it all and on a node of its own where each adds a bound.
func TestAllOf_ANodesBoundsReachTheFieldInEitherOrder(t *testing.T) {
	t.Parallel()
	list := func(extra string) string { return "{type: array, items: {type: string}" + extra + "}" }
	mapOf := func(extra string) string { return "{type: object, additionalProperties: {type: string}" + extra + "}" }
	tuple := func(extra string) string { return "{type: array, prefixItems: [{type: string}]" + extra + "}" }
	custom := func(extra string) string { return "{type: string, format: x-custom" + extra + "}" }
	lo, hi := new(int64(1)), new(int64(5))
	for _, testCase := range []struct {
		name   string
		a, b   string
		want   *ir.Constraints
		minted bool
	}{
		{name: "a list adding a bound", a: list(""), b: list(", maxItems: 5"), want: &ir.Constraints{MaxItems: hi}},
		{name: "a list tightening a bound", a: list(", maxItems: 9"), b: list(", maxItems: 5"), want: &ir.Constraints{MaxItems: hi}},
		{name: "two lists each adding a bound", a: list(", minItems: 1"), b: list(", maxItems: 5"), want: &ir.Constraints{MinItems: lo, MaxItems: hi}, minted: true},
		{name: "two maps each adding a bound", a: mapOf(", minProperties: 1"), b: mapOf(", maxProperties: 5"), want: &ir.Constraints{MinProperties: lo, MaxProperties: hi}, minted: true},
		{name: "two tuples each adding a bound", a: tuple(", minItems: 1"), b: tuple(", maxItems: 5"), want: &ir.Constraints{MinItems: lo, MaxItems: hi}, minted: true},
		{name: "a scalar adding a bound", a: custom(""), b: custom(", maxLength: 5"), want: &ir.Constraints{MaxLength: hi}},
		{name: "two scalars each adding a bound", a: custom(", minLength: 1"), b: custom(", maxLength: 5"), want: &ir.Constraints{MinLength: lo, MaxLength: hi}, minted: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, order := range [][2]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
				property, doc, diags := redeclared(t, order[0], order[1])

				typeDef, ok := doc.Types[property.Type.Target]
				require.True(t, ok, "the field's type is in the document")
				assert.Equal(t, testCase.want, openapitest.NodeConstraints(t, typeDef))
				assert.Contains(t, string(property.Type.Target), map[bool]string{true: "type/composed/", false: "type/anonymous/"}[testCase.minted])
				assert.Empty(t, diags)
				assert.Empty(t, property.Unmodeled)
			}
		})
	}
}

// TestAllOf_ANodeHoldingMoreThanBoundsIsAdoptedInEitherOrder pins nodes alike
// in their members whose declarations differ in bounds and in a fact a node
// holds beside them, a deprecation or XML hints (GitHub #1042). Neither node
// says all the other does, so the field takes a node built of both, holding
// every bound and the fact whichever declaration writes it, with nothing kept
// or reported. Two that give one fact differently say what no node holds at
// once, so the field takes the later's and the earlier is reported and kept.
func TestAllOf_ANodeHoldingMoreThanBoundsIsAdoptedInEitherOrder(t *testing.T) {
	t.Parallel()
	list := func(extra string) string { return "{type: array, items: {type: string}" + extra + "}" }
	mapOf := func(extra string) string { return "{type: object, additionalProperties: {type: string}" + extra + "}" }
	tuple := func(extra string) string { return "{type: array, prefixItems: [{type: string}]" + extra + "}" }
	custom := func(extra string) string { return "{type: string, format: x-custom" + extra + "}" }
	for _, testCase := range []struct{ name, a, b string }{
		{"two lists meeting, one deprecated", list(", minItems: 1, deprecated: true"), list(", maxItems: 5")},
		{"two lists meeting, one with XML hints", list(", minItems: 1, xml: {wrapped: true}"), list(", maxItems: 5")},
		{"a narrower list and a broader one deprecated", list(", minItems: 1, maxItems: 5"), list(", minItems: 1, deprecated: true")},
		{"two maps meeting, one deprecated", mapOf(", minProperties: 1, deprecated: true"), mapOf(", maxProperties: 5")},
		{"two tuples meeting, one deprecated", tuple(", minItems: 1, deprecated: true"), tuple(", maxItems: 5")},
		{"two scalars meeting, one deprecated", custom(", minLength: 1, deprecated: true"), custom(", maxLength: 5")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			built := make([]ir.TypeDef, 0, 2)
			for _, order := range [][2]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
				property, doc, diags := redeclared(t, order[0], order[1])

				assert.Equal(t, ir.TypeID("type/composed/components/schemas/T/allOf/properties/v"), property.Type.Target)
				assert.Empty(t, property.Unmodeled)
				assert.Empty(t, diags)
				node := doc.Types[property.Type.Target]
				assert.True(t, node.Common().Deprecation != nil || node.Common().XML != nil, "the fact is held")
				built = append(built, node)
			}
			assert.Empty(t, cmp.Diff(built[0], built[1], cmpopts.IgnoreFields(ir.TypeCommon{}, "Name")),
				"the node does not depend on entry order")
		})
	}

	irProperty, _, diags := redeclared(t, list(", minItems: 1, description: one"), list(", maxItems: 5, description: other"))
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/T/allOf/1/properties/v"), irProperty.Type.Target)
	assert.Contains(t, irProperty.Unmodeled, "openapi:conflicting-redeclaration/components/schemas/T/allOf/0/properties/v")
	require.Len(t, diags, 1)
	assert.Equal(t, diag.DegradedConstruct, diags[0].Code)
}

// TestAllOf_ADefaultABoundOnThePropertyRefusesIsKeptInEitherOrder pins a default
// against a bound on the property, which lowers as the same bound on a node does:
// not adopted, reported, and the declaration kept, whether another declaration
// wrote the bound or the one giving the default did.
func TestAllOf_ADefaultABoundOnThePropertyRefusesIsKeptInEitherOrder(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct{ valued, other string }{
		"another's bound": {"{type: string, default: hello}", "{type: string, maxLength: 3}"},
		"its own bound":   {"{type: string, maxLength: 3, default: hello}", "{type: string}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, order := range []struct{ a, b, kept string }{
				{testCase.valued, testCase.other, "/components/schemas/T/allOf/0/properties/v"},
				{testCase.other, testCase.valued, "/components/schemas/T/allOf/1/properties/v"},
			} {
				property, _, diags := redeclared(t, order.a, order.b)

				assert.Nil(t, property.Default)
				assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, property.Constraints)
				assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+order.kept)
				require.Len(t, diags, 1)
				assert.Equal(t, diag.DegradedConstruct, diags[0].Code)
				assert.Equal(t, order.kept, string(diags[0].Provenance.Pointer))
			}
		})
	}
}

// TestAllOf_AFoldedDeclarationLeavesNoRecordOfItself pins what a field keeps of a
// declaration folded into it (docs/compilers/openapi.md#allof-redeclared-property):
// its values and nothing naming where they came from. A keyword on the second
// entry compiles to the field it does on the first, and the field's provenance
// names the first either way.
func TestAllOf_AFoldedDeclarationLeavesNoRecordOfItself(t *testing.T) {
	t.Parallel()
	bare, bounded := "{type: string}", "{type: string, maxLength: 5, default: a}"

	onSecond, _, diags := redeclared(t, bare, bounded)
	onFirst, _, _ := redeclared(t, bounded, bare)

	assert.Empty(t, diags)
	assert.Equal(t, onFirst, onSecond)
	assert.Equal(t, "/components/schemas/T/allOf/0/properties/v", string(onSecond.Provenance.Pointer))
	assert.Empty(t, onSecond.Unmodeled, "nothing was lost, so nothing is kept")
}

// TestAllOf_ACountNoFieldStatesIsKeptInEitherOrder pins GitHub #1050 under
// allOf, in both orders: a count past int64 on a redeclared field, or on an
// inline entry, states no bound, so the field and the schema take the counts
// the other conjunct states, and it is kept verbatim with one info where it is
// written.
func TestAllOf_ACountNoFieldStatesIsKeptInEitherOrder(t *testing.T) {
	t.Parallel()
	const past, five = "{type: string, maxLength: 99999999999999999999}", "{type: string, maxLength: 5}"
	for i, order := range [][2]string{{past, five}, {five, past}} {
		property, _, diags := redeclared(t, order[0], order[1])
		assert.Equal(t, &ir.Constraints{MaxLength: new(int64(5))}, property.Constraints, "%v", order)
		assert.Equal(t, []string{"openapi:maxLength"}, unmodeledKeys(property.Unmodeled), "%v", order)
		require.Len(t, diags, 1, "%v", order)
		assert.Equal(t, jsontext.Pointer(fmt.Sprintf("/components/schemas/T/allOf/%d/properties/v", i)),
			diags[0].Provenance.Pointer, "%v", order)
	}

	const entry, other = "{type: string, maxLength: 99999999999999999999}", "{type: string, minLength: 2}"
	for i, order := range [][2]string{{entry, other}, {other, entry}} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    T: {allOf: ["+order[0]+", "+order[1]+"]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		scalar, ok := doc.Types[componentID("T")].(*ir.Scalar)
		require.True(t, ok, "%v", order)
		assert.Equal(t, &ir.Constraints{MinLength: new(int64(2))}, scalar.Constraints, "%v", order)
		assert.Equal(t, []string{"openapi:maxLength"}, unmodeledKeys(scalar.Unmodeled), "%v", order)
		require.Len(t, diags, 1, "%v", order)
		assert.Equal(t, jsontext.Pointer(fmt.Sprintf("/components/schemas/T/allOf/%d", i)), diags[0].Provenance.Pointer, "%v", order)
	}
}

// TestAllOf_TheBindingCountIsKeptInEveryOrder pins counts no field states that
// several conjuncts of one position give, on its entries or beside its allOf:
// the one binding the rest is kept, the smallest maximum and the largest
// minimum compared exactly, with one info where it was written, in every order.
// want is the kept entry's JSON.
func TestAllOf_TheBindingCountIsKeptInEveryOrder(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, typ, keyword string
		counts             []string
		want               string
	}{
		{"two maxima", "string", "maxLength", []string{"99999999999999999999", "88888888888888888888"}, "88888888888888888888"},
		{"two minima", "object", "minProperties", []string{"88888888888888888888", "99999999999999999999"}, "99999999999999999999"},
		{"three minima", "string", "minLength", []string{"99999999999999999999", "88888888888888888888", "77777777777777777777"},
			"99999999999999999999"},
	} {
		for _, order := range permutations(len(testCase.counts)) {
			entries := make([]string, len(order))
			for k, i := range order {
				entries[k] = "{" + testCase.keyword + ": " + testCase.counts[i] + "}"
			}
			for _, beside := range []bool{false, true} {
				spec := "    T: {type: " + testCase.typ + ", allOf: [" + strings.Join(entries, ", ") + "]}\n"
				if beside {
					spec = "    T: {type: " + testCase.typ + ", " + entries[0][1:len(entries[0])-1] + ", allOf: [" +
						strings.Join(entries[1:], ", ") + "]}\n"
				}
				doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(spec))
				openapitest.RequireNoErrorDiags(t, diags)
				um := typeByName(doc, "T").Common().Unmodeled
				require.Equal(t, []string{"openapi:" + testCase.keyword}, unmodeledKeys(um), "%s %v %v", testCase.name, order, beside)
				assert.Equal(t, testCase.want, string(um["openapi:"+testCase.keyword].Value), "%s %v %v", testCase.name, order, beside)
				assert.Len(t, diags, 1, "%s %v %v: one report", testCase.name, order, beside)
			}
		}
	}
}

// TestAllOf_TheBindingCountPastTheDecimalRangeIsRefusedInEveryOrder pins two
// maxima past what a DecimalLiteral holds, on entries or beside the allOf: the binding
// one is refused as any number past that range kept verbatim is
// (docs/compilers/openapi.md#verbatim-preservation), with one error where it is
// written and no entry, in every order.
func TestAllOf_TheBindingCountPastTheDecimalRangeIsRefusedInEveryOrder(t *testing.T) {
	t.Parallel()
	counts := []string{"2e1000000000000000000", "1e1000000000000000000"}
	for _, order := range permutations(len(counts)) {
		entries := make([]string, len(order))
		for k, i := range order {
			entries[k] = "{maxLength: " + counts[i] + "}"
		}
		binding := slices.Index(order, 1)
		for _, beside := range []bool{false, true} {
			spec := "    T: {type: string, allOf: [" + strings.Join(entries, ", ") + "]}\n"
			at := fmt.Sprintf("/components/schemas/T/allOf/%d", binding)
			if beside {
				spec = "    T: {type: string, " + entries[0][1:len(entries[0])-1] + ", allOf: [" +
					strings.Join(entries[1:], ", ") + "]}\n"
				at = "/components/schemas/T"
				if binding > 0 {
					at = fmt.Sprintf("/components/schemas/T/allOf/%d", binding-1)
				}
			}
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(spec))
			assert.Empty(t, typeByName(doc, "T").Common().Unmodeled, "%v %v", order, beside)
			require.Len(t, diags, 1, "%v %v: one report", order, beside)
			assert.Equal(t, ir.SeverityError, diags[0].Severity, "%v %v", order, beside)
			assert.Equal(t, diag.UnpreservableConstruct, diags[0].Code, "%v %v", order, beside)
			assert.Equal(t, jsontext.Pointer(at+"/maxLength"), diags[0].Provenance.Pointer, "%v %v: at the count", order, beside)
		}
	}
}

// permutations returns every order of 0..n-1.
func permutations(n int) [][]int {
	if n == 1 {
		return [][]int{{0}}
	}
	var out [][]int
	for _, rest := range permutations(n - 1) {
		for at := range n {
			order := slices.Insert(slices.Clone(rest), at, n-1)
			out = append(out, order)
		}
	}
	return out
}

// TestAllOf_AnEntryBoundTheTypeCannotTakeStaysWithIt pins a value bound on an
// inline entry of a composition whose schema declares a type the bound does
// not apply to: the composed Model reads none of it, so the bound is kept under
// its own key, reported at its entry, as the same bound beside the allOf is
// kept, and one the type takes folds onto the Model.
func TestAllOf_AnEntryBoundTheTypeCannotTakeStaysWithIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    M: {type: object, properties: {a: {type: string}}, allOf: [{minLength: 1}, {minProperties: 1}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "M").(*ir.Model)
	require.True(t, ok, "got %T", typeByName(doc, "M"))
	assert.Equal(t, &ir.Constraints{MinProperties: new(int64(1))}, model.Constraints)
	assert.Equal(t, []string{"openapi:minLength"}, unmodeledKeys(model.Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		"/components/schemas/M/allOf/0"), "minLength")
	assert.Len(t, diags, 1, "%+v", diags)
}

// TestAllOf_ABoundBesideACompositionIsReadByItsType pins a value bound beside
// an allOf that composes, and beside a union distributed over its branches,
// whose schema declares a type the bound does not apply to: neither the Model
// nor a variant reads it, and the position's own node keeps it, reported, while
// one the type takes lands on each.
func TestAllOf_ABoundBesideACompositionIsReadByItsType(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    A: {type: object, properties: {a: {type: string}}}\n"+
			"    B: {type: object, properties: {b: {type: string}}}\n"+
			"    Comp: {type: object, allOf: [{$ref: '#/components/schemas/A'}], minLength: 1, minProperties: 1}\n"+
			"    Dist: {type: object, properties: {k: {type: string}}, minLength: 1, minProperties: 1,\n"+
			"      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	held := &ir.Constraints{MinProperties: new(int64(1))}
	comp, ok := typeByName(doc, "Comp").(*ir.Model)
	require.True(t, ok, "got %T", typeByName(doc, "Comp"))
	assert.Equal(t, held, comp.Constraints)
	dist, ok := typeByName(doc, "Dist").(*ir.Union)
	require.True(t, ok, "got %T", typeByName(doc, "Dist"))
	for _, variant := range dist.Variants {
		model, isModel := doc.Types[variant.Type.Target].(*ir.Model)
		require.True(t, isModel, "got %T", doc.Types[variant.Type.Target])
		assert.Equal(t, held, model.Constraints)
	}
	for name, typeDef := range map[string]ir.TypeDef{"Comp": comp, "Dist": dist} {
		assert.Equal(t, []string{"openapi:minLength"}, unmodeledKeys(typeDef.Common().Unmodeled), name)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
			"/components/schemas/"+name), "no home for minLength", name)
	}
}
