// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// countedModel is a model of the ID id, composing base where it is set, of
// the member counts minimum and maximum, nil leaving one unset.
func countedModel(id ir.TypeID, base ir.TypeID, minimum, maximum *int64) *ir.Model {
	model := &ir.Model{ID: id, Provenance: provAt(string(id))}
	if base != "" {
		model.Base = &ir.TypeRef{Target: base}
	}
	if minimum != nil || maximum != nil {
		model.Constraints = &ir.Constraints{MinProperties: minimum, MaxProperties: maximum}
	}
	return model
}

// TestValidate_AModelsCountsAreIntersectedAcrossItsComposition holds
// pass.Validate to the member counts an instance of a model meets, those of
// every model it composes along Base and Mixins (ir.PropertyCountBounds): a
// model whose intersection crosses admits no object, told by the first model
// whose intersection does, so one composing it, directly or through an alias,
// draws nothing, one composing what names no model tells its own, and a
// default is judged against the intersection, the second default of one model
// read off the intersection already read.
func TestValidate_AModelsCountsAreIntersectedAcrossItsComposition(t *testing.T) {
	t.Parallel()
	one, two := new(int64(1)), new(int64(2))
	doc := modelOf(
		property("property/a/own", ir.TypeRef{Target: "type/obj"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
		property("property/a/via", ir.TypeRef{Target: "type/sub"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
		property("property/a/again", ir.TypeRef{Target: "type/sub"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
	)
	both := countedModel("type/both", "type/obj", nil, nil)
	both.Mixins = []ir.TypeRef{{Target: "type/cap"}}
	for _, td := range []ir.TypeDef{
		countedModel("type/obj", "", two, nil),
		countedModel("type/cap", "", nil, one),
		countedModel("type/sub", "type/obj", nil, nil),
		both,
		countedModel("type/deeper", "type/both", nil, nil),
		&ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/both"}, Provenance: provAt("type/alias")},
		countedModel("type/aliased", "type/alias", nil, nil),
		countedModel("type/over-a-scalar", ir.PrimitiveTypeID(ir.PrimitiveString), two, one),
	} {
		doc.Types[td.Common().ID] = td
	}

	assert.ElementsMatch(t, []finding{
		{"type/both", "bounds admit no object: none has at least 2 members and at most 1"},
		{"type/over-a-scalar", "bounds admit no object: none has at least 2 members and at most 1"},
	}, found(t, doc, boundsCode), "a part naming no model leaves the model to tell its own")
	assert.Equal(t, []finding{
		{"property/a/own", "default lies outside the bounds declared for it"},
		{"property/a/via", "default lies outside the bounds declared for it"},
		{"property/a/again", "default lies outside the bounds declared for it"},
	}, found(t, doc, defaultCode))
}

