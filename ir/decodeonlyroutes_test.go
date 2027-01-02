// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestDiscriminator_DecodeOnlyRoutesOmittedWhereNilOrEmpty pins that nil and
// empty mean the same, no route a decoder reads beyond Mapping, and encode
// alike: the field is left out.
func TestDiscriminator_DecodeOnlyRoutesOmittedWhereNilOrEmpty(t *testing.T) {
	t.Parallel()
	for name, routes := range map[string]map[string]ir.TypeID{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := assertDeterministicMarshal(t, ir.Discriminator{DecodeOnlyRoutes: routes})
			assert.Equal(t, `{"isInferred":false}`, got)
		})
	}
}

// TestDiscriminator_DecodeOnlyRoutesDeterministic pins Class C for the field:
// it marshals with its keys in sorted order on every run, beside Mapping.
func TestDiscriminator_DecodeOnlyRoutesDeterministic(t *testing.T) {
	t.Parallel()
	discriminator := ir.Discriminator{
		Mapping:          map[string]ir.TypeID{"m": "type/M"},
		DecodeOnlyRoutes: map[string]ir.TypeID{"Z": "type/Z", "M": "type/M2", "A": "type/A", "Q": "type/Q"},
	}

	got := assertDeterministicMarshal(t, discriminator)

	assert.Contains(t, got, `"decodeOnlyRoutes":{"A":"type/A","M":"type/M2","Q":"type/Q","Z":"type/Z"}`)
}

// TestTypeEdges_DiscriminatorDecodeOnlyRoutesAreEdges holds a decode-only
// route's target to the edges a mapping's is, a reference a consumer must
// follow: yielded in sorted key order, after Mapping's and before Default.
func TestTypeEdges_DiscriminatorDecodeOnlyRoutesAreEdges(t *testing.T) {
	t.Parallel()
	alone := &ir.Union{Discriminator: &ir.Discriminator{
		DecodeOnlyRoutes: map[string]ir.TypeID{"b": "type/b", "a": "type/a", "c": "type/c"},
	}}
	assert.Equal(t, []ir.TypeID{"type/a", "type/b", "type/c"}, slices.Collect(ir.TypeEdges(alone)))

	beside := &ir.Model{Discriminator: &ir.Discriminator{
		Mapping:          map[string]ir.TypeID{"y": "type/y", "x": "type/x"},
		DecodeOnlyRoutes: map[string]ir.TypeID{"Z": "type/z", "W": "type/w"},
		Default:          "type/default",
	}}
	assert.Equal(t, []ir.TypeID{"type/x", "type/y", "type/w", "type/z", "type/default"},
		slices.Collect(ir.TypeEdges(beside)))
}

// TestTypeEdges_AnEmptyDecodeOnlyRouteIsNoEdge holds that a route naming no
// type yields none, as an empty mapping target does.
func TestTypeEdges_AnEmptyDecodeOnlyRouteIsNoEdge(t *testing.T) {
	t.Parallel()
	model := &ir.Model{Discriminator: &ir.Discriminator{DecodeOnlyRoutes: map[string]ir.TypeID{"x": ""}}}
	assert.Empty(t, slices.Collect(ir.TypeEdges(model)))
}
