// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// cycleModel is a model at pointer, composing base, of the member counts
// minimum and maximum, nil leaving one unset.
func cycleModel(id ir.TypeID, pointer jsontext.Pointer, base ir.TypeID, minimum, maximum *int64) *ir.Model {
	model := &ir.Model{ID: id, Provenance: ir.Provenance{Pointer: pointer}}
	if base != "" {
		model.Base = &ir.TypeRef{Target: base}
	}
	if minimum != nil || maximum != nil {
		model.Constraints = &ir.Constraints{MinProperties: minimum, MaxProperties: maximum}
	}
	return model
}

// TestCrossedCompositionCycles_ReportsEachCycleOnceAtItsFirstMember pins the
// one report of a cycle of models composing one another whose intersected
// member counts admit no object: at the member written first, whatever its ID,
// for a cycle of two and a model composing itself, and none for a cycle
// admitting an object, one whose intersected minimum equals its maximum among
// them, one writing no count, or a model composing a crossed one.
func TestCrossedCompositionCycles_ReportsEachCycleOnceAtItsFirstMember(t *testing.T) {
	t.Parallel()
	one, two, three := new(int64(1)), new(int64(2)), new(int64(3))
	types := ir.TypeRegistry{}
	for _, model := range []*ir.Model{
		cycleModel("type/x/a", "/components/schemas/Z", "type/x/b", three, nil),
		cycleModel("type/x/b", "/components/schemas/Y", "type/x/a", nil, one),
		cycleModel("type/x/self", "/components/schemas/Self", "type/x/self", three, one),
		cycleModel("type/x/c", "/components/schemas/C", "type/x/d", one, three),
		cycleModel("type/x/d", "/components/schemas/D", "type/x/c", nil, nil),
		cycleModel("type/x/g", "/components/schemas/G", "type/x/h", two, nil),
		cycleModel("type/x/h", "/components/schemas/H", "type/x/g", nil, two),
		cycleModel("type/x/e", "/components/schemas/E", "type/x/f", nil, nil),
		cycleModel("type/x/f", "/components/schemas/F", "type/x/e", nil, nil),
		cycleModel("type/x/outside", "/components/schemas/Outside", "type/x/self", nil, nil),
	} {
		types[model.ID] = model
	}

	const crossedCycle = "this model composes itself, alone or through other models, and the intersected member counts of " +
		"that cycle admit no object: none has at least 3 members and at most 1"
	got := map[jsontext.Pointer]string{}
	for _, diagnostic := range crossedCompositionCycles(types) {
		assert.Equal(t, diag.UnsatisfiableSchema, diagnostic.Code)
		assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
		got[diagnostic.Provenance.Pointer] = diagnostic.Message
	}
	assert.Equal(t, map[jsontext.Pointer]string{
		"/components/schemas/Y":    crossedCycle,
		"/components/schemas/Self": crossedCycle,
	}, got)
}
