// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// crossedCompositionCycles reports each cycle of models composing one another
// along Base and Mixins whose intersected member counts (ir.Flattening's
// MemberCountBounds) admit no object, once, as an openapi/unsatisfiable-schema
// warning at the member written first (provenance.ComparePointers): every
// member meets the one intersection, so no member tells it as a model
// composing a crossed one does (docs/compilers/openapi.md#additional-properties).
func crossedCompositionCycles(types ir.TypeRegistry) []ir.Diagnostic {
	var composing []ir.TypeID
	for id, td := range types {
		if model, isModel := td.(*ir.Model); isModel && model != nil && len(ir.ComposedOf(model)) > 0 {
			composing = append(composing, id)
		}
	}
	slices.Sort(composing)
	var out []ir.Diagnostic
	for _, component := range irfacts.CompositionStronglyConnectedComponents(types, composing) {
		if len(component) < 2 && !slices.Contains(ir.ComposedOf(types[component[0]]), component[0]) {
			continue
		}
		intersected := ir.FlattenedProperties(types, component[0]).MemberCountBounds
		if intersected == nil || intersected.MinProperties == nil || intersected.MaxProperties == nil ||
			*intersected.MinProperties <= *intersected.MaxProperties {
			continue
		}
		first := slices.MinFunc(component, func(a, b ir.TypeID) int {
			at, bt := types[a].Common().Provenance, types[b].Common().Provenance
			return cmp.Or(cmp.Compare(at.Source, bt.Source), provenance.ComparePointers(at.Pointer, bt.Pointer))
		})
		out = append(out, ir.Diagnostic{Severity: ir.SeverityWarning, Code: diag.UnsatisfiableSchema,
			Message: fmt.Sprintf("this model composes itself, alone or through other models, and the intersected member counts "+
				"of that cycle admit no object: none has at least %d members and at most %d", *intersected.MinProperties,
				*intersected.MaxProperties),
			Provenance: types[first].Common().Provenance})
	}
	return out
}
