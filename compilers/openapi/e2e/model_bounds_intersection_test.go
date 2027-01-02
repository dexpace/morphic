// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

// modelBoundsSchemas is GitHub #2043's reproduction with a mixin beside it:
// Obj requires two members, B composes it under at most five and Empty under
// at most one, Both composes it beside a model capping one, and Flat is B
// written flat.
var modelBoundsSchemas = []string{
	"Obj: {type: object, properties: {a: {type: string}}, minProperties: 2}",
	"Cap: {type: object, properties: {c: {type: string}}, maxProperties: 1}",
	"Flat: {type: object, properties: {a: {type: string}, b: {type: string}}, minProperties: 2}",
	"B: {allOf: [{$ref: '#/components/schemas/Obj'}, {type: object, properties: {b: {type: string}}, maxProperties: 5}]}",
	"Empty: {allOf: [{$ref: '#/components/schemas/Obj'}, {type: object, properties: {c: {type: string}}, maxProperties: 1}]}",
	"Both: {allOf: [{$ref: '#/components/schemas/Obj'}, {$ref: '#/components/schemas/Cap'}]}",
	"Direct: {type: object, properties: {a: {type: string}}, minProperties: 3, maxProperties: 1}",
	"Holder: {type: object, properties: {" +
		"own: {$ref: '#/components/schemas/Obj', default: {a: x}}, " +
		"viaBase: {$ref: '#/components/schemas/B', default: {b: x}}, " +
		"viaBaseWithin: {$ref: '#/components/schemas/B', default: {a: x, b: y}}, " +
		"flat: {$ref: '#/components/schemas/Flat', default: {a: x}}}}",
}

// TestModelBounds_ValidateIntersectsTheBoundsOfWhatAModelComposes holds
// passes.Validate to an instance meeting the bounds of every model it composes
// along Base and Mixins: a composition whose joined bounds cross admits no
// object, as a model writing them crossed does, and a default under the
// composed minimum lies outside the bounds, as under its flat twin's, in either
// order of the components.
func TestModelBounds_ValidateIntersectsTheBoundsOfWhatAModelComposes(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/"
	inBothOrders(t, modelBoundsSchemas, func(t *testing.T, schemas []string) {
		doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		found, err := passes.Validate(t.Context(), doc)
		require.NoError(t, err)
		requireErrorsAndWarnings(t, found, []wantFinding{
			{code: "pass/unsatisfiable-bounds", pointer: at + "Direct", contains: []string{"at least 3 members and at most 1"}},
			{code: "pass/unsatisfiable-bounds", pointer: at + "Empty", contains: []string{"at least 2 members and at most 1"}},
			{code: "pass/unsatisfiable-bounds", pointer: at + "Both", contains: []string{"at least 2 members and at most 1"}},
			{code: "pass/invalid-default-value", pointer: at + "Holder/properties/own", contains: []string{"outside the bounds"}},
			{code: "pass/invalid-default-value", pointer: at + "Holder/properties/viaBase", contains: []string{"outside the bounds"}},
			{code: "pass/invalid-default-value", pointer: at + "Holder/properties/flat", contains: []string{"outside the bounds"}},
		})
	})
}

// TestModelBounds_EachModelStatesItsOwn holds the compiler to writing each
// model's own bounds: a reader intersects them, so a model composing another
// holds only those its own schema writes, and the one it composes keeps its
// own.
func TestModelBounds_EachModelStatesItsOwn(t *testing.T) {
	t.Parallel()
	doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "", modelBoundsSchemas...))
	for name, want := range map[string]*ir.Constraints{
		"Obj":   {MinProperties: new(int64(2))},
		"Cap":   {MaxProperties: new(int64(1))},
		"B":     {MaxProperties: new(int64(5))},
		"Empty": {MaxProperties: new(int64(1))},
		"Both":  nil,
	} {
		assert.Equal(t, want, requireModelOf(t, doc, name).Constraints, name)
	}
}
