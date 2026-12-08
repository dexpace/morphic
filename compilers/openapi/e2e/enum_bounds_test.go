// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// enumBoundsHolder is GitHub #2004's reproduction with a component and a
// numeric enum beside it: an open, a mixed and a closed enum writing a length,
// each at a property, and the same closed enum as a component.
var enumBoundsHolder = []string{
	"Holder: {type: object, properties: {" +
		"open: {type: string, enum: [a, bb], x-extensible-enum: [a, bb], maxLength: 8}, " +
		"mixed: {enum: [a, 1], x-extensible-enum: true, maxLength: 8}, " +
		"closed: {type: string, enum: [a, bb], maxLength: 8}, " +
		"pattern: {type: string, enum: [a, ab], pattern: '^a'}, " +
		"number: {type: integer, enum: [1, 2], minimum: 1, maximum: 5}}}",
	"Top: {type: string, enum: [a, bb], minLength: 1, maxLength: 8}",
}

// TestEnumBounds_AnEnumHoldsTheBoundsOfItsValueKind holds GitHub #2004's
// reproduction to one reading: an Enum's Constraints hold the bounds of its
// value kind its schema writes, closed or open, and the Union of literals a
// mixed enum lowers to holds them in its own Constraints, so none is kept or
// reported, and no carrier holds a copy, its position owning the node, in
// either order of the components.
func TestEnumBounds_AnEnumHoldsTheBoundsOfItsValueKind(t *testing.T) {
	t.Parallel()
	maxEight := &ir.Constraints{MaxLength: new(int64(8))}
	want := map[string]*ir.Constraints{
		"Holder/properties/open":    maxEight,
		"Holder/properties/closed":  maxEight,
		"Holder/properties/mixed":   maxEight,
		"Holder/properties/pattern": {Pattern: "^a"},
		"Holder/properties/number":  {Min: new(ir.BigVal("1")), Max: new(ir.BigVal("5"))},
		"Top":                       {MinLength: new(int64(1)), MaxLength: new(int64(8))},
	}
	inBothOrders(t, enumBoundsHolder, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		requireErrorsAndWarnings(t, diags, nil)
		for at, bounds := range want {
			id := ir.TypeID("type/anonymous/components/schemas/" + at)
			if at == "Top" {
				id = componentID(at)
			}
			node := kindNode(t, doc, id)
			assert.Equal(t, bounds, heldBoundsOf(node), "%s holds its bounds", at)
			for _, key := range []string{"openapi:maxLength", "openapi:minLength", "openapi:pattern", "openapi:minimum", "openapi:maximum"} {
				assert.NotContains(t, node.Common().Unmodeled, key, "%s keeps no bound", at)
			}
			assert.Empty(t, boundInfosAt(diags, "/components/schemas/"+at), "%s reports no kept bound", at)
		}
		holder := requireModelOf(t, doc, "Holder")
		for _, property := range holder.Properties {
			assert.Nil(t, property.Constraints, "the carrier %s holds no copy", property.WireName)
		}
	})
}

// TestEnumBounds_ABoundOfAnotherKindIsKeptAsAtTheBase holds the other half: a
// bound no value of the enum's kind is subject to stays kept degraded_lowering
// with one info, since a closed enum's members say nothing of it, and a carrier
// that owns no node, a $ref beside a bound, holds it as a use does.
func TestEnumBounds_ABoundOfAnotherKindIsKeptAsAtTheBase(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"Items: {type: string, enum: [a, bb], maxItems: 3}",
		"Unique: {type: string, enum: [revoke], uniqueItems: true}",
		"Length: {type: integer, enum: [1, 2], maxLength: 5}",
		"Mixed: {enum: [a, 1], minProperties: 1}",
		"Comp: {type: string, enum: [a, bb]}",
		"Use: {type: object, properties: {p: {$ref: '#/components/schemas/Comp', maxLength: 4}}}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		requireErrorsAndWarnings(t, diags, nil)
		for name, key := range map[string]string{
			"Items": "openapi:maxItems", "Unique": "openapi:uniqueItems", "Length": "openapi:maxLength", "Mixed": "openapi:minProperties",
		} {
			node := kindNode(t, doc, componentID(name))
			assert.Nil(t, heldBoundsOf(node), "%s holds no bound of another kind", name)
			assert.Equal(t, ir.ReasonDegradedLowering, node.Common().Unmodeled[key].Reason, "%s keeps %s", name, key)
			assert.Len(t, boundInfosAt(diags, "/components/schemas/"+name), 1, "%s reports it once", name)
		}
		assert.Nil(t, heldBoundsOf(kindNode(t, doc, componentID("Comp"))))
		property, ok := propertyByWire(requireModelOf(t, doc, "Use"), "p")
		require.True(t, ok)
		assert.Equal(t, &ir.Constraints{MaxLength: new(int64(4))}, property.Constraints, "a use's carrier holds what it writes")
	})
}

// TestEnumBounds_TheGoldenModeTwinHoldsItsLength pins the golden spec's one
// enum whose bound of its kind moves: a string enum written with no type and a
// maxLength holds the length in its Constraints, so pass names the member the
// length refuses, while its two string enums writing a count keep it, as at
// the base.
func TestEnumBounds_TheGoldenModeTwinHoldsItsLength(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
		"firewall_components-schemas-mode: {description: The action to apply to a matched request., example: js_challenge, "+
			"enum: [block, challenge, js_challenge, managed_challenge], maxLength: 12}",
		"traffic_exclusions: {type: array, items: {enum: [security_events], maxItems: 1, type: string}}",
		"waitingroom_enabled_origin_commands: {type: array, items: {enum: [revoke], type: string, uniqueItems: true}, default: []}",
	))
	requireErrorsAndWarnings(t, diags, nil)
	mode, ok := kindNode(t, doc, componentID("firewall_components-schemas-mode")).(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveString, mode.ValueType)
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(12))}, mode.Constraints)
	assert.NotContains(t, mode.Unmodeled, "openapi:maxLength")
	found, err := pass.Validate(t.Context(), doc)
	require.NoError(t, err)
	requireErrorsAndWarnings(t, found, []wantFinding{{code: "pass/enum-member-outside-bounds",
		pointer: "/components/schemas/firewall_components-schemas-mode", contains: []string{`"managed_challenge" by its maxLength`}}})
	for name, key := range map[string]string{
		"traffic_exclusions/items": "openapi:maxItems", "waitingroom_enabled_origin_commands/items": "openapi:uniqueItems",
	} {
		enum, ok := kindNode(t, doc, ir.TypeID("type/anonymous/components/schemas/"+name)).(*ir.Enum)
		require.True(t, ok, name)
		assert.Nil(t, enum.Constraints, name)
		assert.Equal(t, ir.ReasonDegradedLowering, enum.Unmodeled[key].Reason, name)
	}
}

// TestEnumBounds_ValidateReadsAnEnumsBounds holds pass.Validate to the bounds
// an enum holds: an enum, closed or open, whose bounds cross admits no value;
// a default an open enum does not list is judged against its bounds, refused
// only past them; and a closed enum still refuses one it does not list.
func TestEnumBounds_ValidateReadsAnEnumsBounds(t *testing.T) {
	t.Parallel()
	doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "",
		"Open: {type: string, enum: [a, bb], x-extensible-enum: [a, bb], maxLength: 4}",
		"Bare: {type: string, enum: [a, bb], x-extensible-enum: [a, bb]}",
		"Closed: {type: string, enum: [a, bb], maxLength: 4}",
		"Number: {type: integer, enum: [1, 2], x-extensible-enum: [1, 2], maximum: 5}",
		"OpenCrossed: {type: string, enum: [a, bb], x-extensible-enum: [a, bb], minLength: 3, maxLength: 1}",
		"ClosedCrossed: {type: string, enum: [a, bb], minLength: 3, maxLength: 1}",
		"Holder: {type: object, properties: {"+
			"listed: {$ref: '#/components/schemas/Open', default: bb}, "+
			"within: {$ref: '#/components/schemas/Open', default: ccc}, "+
			"beyond: {$ref: '#/components/schemas/Open', default: ccccc}, "+
			"bare: {$ref: '#/components/schemas/Bare', default: anything}, "+
			"closedOut: {$ref: '#/components/schemas/Closed', default: ccc}, "+
			"numberWithin: {$ref: '#/components/schemas/Number', default: 3}, "+
			"numberBeyond: {$ref: '#/components/schemas/Number', default: 9}}}",
	))
	found, err := pass.Validate(t.Context(), doc)
	require.NoError(t, err)
	const at = "/components/schemas/"
	requireErrorsAndWarnings(t, found, []wantFinding{
		{code: "pass/bounds-admit-no-value", pointer: at + "OpenCrossed", contains: []string{"at least 3 characters and at most 1"}},
		{code: "pass/bounds-admit-no-value", pointer: at + "ClosedCrossed", contains: []string{"at least 3 characters and at most 1"}},
		{code: "pass/default-outside-type", pointer: at + "Holder/properties/beyond", contains: []string{"outside the bounds"}},
		{code: "pass/default-outside-type", pointer: at + "Holder/properties/numberBeyond", contains: []string{"outside the bounds"}},
		{code: "pass/default-outside-type", pointer: at + "Holder/properties/closedOut", contains: []string{"not a member"}},
	})
}

// TestEnumBounds_ValidateReadsAUnionOfLiteralsBounds holds pass.Validate to
// the bounds the union of literals a mixed enum lowers to holds, as its text
// twin's enum holds them: a default past the length draws
// pass/default-outside-type at a property naming either, written beside the
// $ref, on the component or inline, while a default within it, and a number,
// which no length judges, draw nothing. Each text twin's enum lists a member
// its length refuses, which draws pass/enum-member-outside-bounds.
func TestEnumBounds_ValidateReadsAUnionOfLiteralsBounds(t *testing.T) {
	t.Parallel()
	doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "",
		"Mixed: {enum: [ab, abc, 1], maxLength: 2}",
		"Text: {type: string, enum: [ab, abc], maxLength: 2}",
		"MixedDefaulted: {enum: [ab, abc, 1], maxLength: 2, default: abc}",
		"TextDefaulted: {type: string, enum: [ab, abc], maxLength: 2, default: abc}",
		"Holder: {type: object, properties: {"+
			"mixedPast: {$ref: '#/components/schemas/Mixed', default: abc}, "+
			"textPast: {$ref: '#/components/schemas/Text', default: abc}, "+
			"mixedWithin: {$ref: '#/components/schemas/Mixed', default: ab}, "+
			"mixedNumber: {$ref: '#/components/schemas/Mixed', default: 1}, "+
			"inlinePast: {enum: [ab, abc, 1], maxLength: 2, default: abc}, "+
			"inlineNumber: {enum: [ab, abc, 1], maxLength: 2, default: 1}, "+
			"mixedDefaulted: {$ref: '#/components/schemas/MixedDefaulted'}, "+
			"textDefaulted: {$ref: '#/components/schemas/TextDefaulted'}}}",
	))
	_, isUnion := doc.Types["type/openapi/components/schemas/Mixed"].(*ir.Union)
	require.True(t, isUnion, "the mixed enum lowers to a union of literals")
	found, err := pass.Validate(t.Context(), doc)
	require.NoError(t, err)
	const at = "/components/schemas/Holder/properties/"
	requireErrorsAndWarnings(t, found, []wantFinding{
		{code: "pass/enum-member-outside-bounds", pointer: "/components/schemas/Text", contains: []string{`"abc" by its maxLength`}},
		{code: "pass/enum-member-outside-bounds", pointer: "/components/schemas/TextDefaulted", contains: []string{`"abc" by its maxLength`}},
		{code: "pass/default-outside-type", pointer: at + "mixedPast"},
		{code: "pass/default-outside-type", pointer: at + "textPast", contains: []string{"outside the bounds"}},
		{code: "pass/default-outside-type", pointer: at + "inlinePast"},
		{code: "pass/default-outside-type", pointer: at + "mixedDefaulted"},
		{code: "pass/default-outside-type", pointer: at + "textDefaulted", contains: []string{"outside the bounds"}},
	})
}

// heldBoundsOf returns the Constraints node holds, for a kind that has the
// field, and nil for any other.
func heldBoundsOf(node ir.TypeDef) *ir.Constraints {
	switch typed := node.(type) {
	case *ir.Enum:
		return typed.Constraints
	case *ir.Union:
		return typed.Constraints
	case *ir.Scalar:
		return typed.Constraints
	case *ir.Primitive, *ir.Model, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil
}

// boundInfosAt returns the infos at pointer saying a position had no home for
// a keyword beside it.
func boundInfosAt(diags []ir.Diagnostic, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityInfo && diagnostic.Code == diag.DegradedConstruct &&
			string(diagnostic.Provenance.Pointer) == pointer && strings.Contains(diagnostic.Message, "no home for") {
			out = append(out, diagnostic.Message)
		}
	}
	return out
}
