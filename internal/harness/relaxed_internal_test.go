// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// relaxedFixture is a document of nodes marked kind-inference, an object, a
// list and a union of both, an unmarked object, and nodes naming them at every
// value position and by a composition: a model's member and catch-all, a
// list's element, a map's value, a tuple's positions and rest, a union's
// variant, through an alias, and a member naming no node.
func relaxedFixture() *ir.Document {
	marked := ir.Provenance{Inferred: kindInference}
	ref := func(id ir.TypeID) ir.TypeRef { return ir.TypeRef{Target: id} }
	nodes := []ir.TypeDef{
		&ir.Model{ID: "type/Obj", Provenance: marked},
		&ir.List{ID: "type/Arr", Provenance: marked, ElementType: ref("type/primitive/string")},
		&ir.Union{ID: "type/Both", Provenance: marked, Variants: []ir.Variant{{Type: ref("type/Obj")}, {Type: ref("type/Arr")}}},
		&ir.Model{ID: "type/Plain"},
		&ir.Scalar{ID: "type/AliasObj", Base: new(ref("type/Obj"))},
		&ir.Model{ID: "type/Holder", Base: new(ref("type/Obj")), Properties: []ir.Property{
			{ID: "property/m", WireName: "m", Type: ref("type/AliasObj")},
			{ID: "property/p", WireName: "p", Type: ref("type/Plain")},
			{ID: "property/gone", WireName: "gone", Type: ref("type/Gone")},
		}, AdditionalProperties: &ir.AdditionalProperties{Value: new(ref("type/Arr")),
			Patterns: []ir.PatternProperties{{Pattern: "^x", Value: ref("type/Both")}}}},
		&ir.List{ID: "type/ListOf", ElementType: ref("type/Obj")},
		&ir.MapT{ID: "type/MapOf", Value: ref("type/Arr")},
		&ir.Tuple{ID: "type/TupleOf", ElementTypes: []ir.TypeRef{ref("type/Obj")}, Rest: new(ref("type/Arr"))},
		&ir.Union{ID: "type/Either", Variants: []ir.Variant{{Type: ref("type/Obj")}, {Type: ref("type/Plain")}}},
	}
	doc := &ir.Document{Types: ir.TypeRegistry{}}
	for _, node := range nodes {
		doc.Types[node.Common().ID] = node
	}
	return doc
}

// TestRelaxedKinds_ReadsEveryValuePositionThroughItsKinds pins the copy the
// instance oracle judges a default in: each value position naming a marked
// node, past an alias, names a union of that reference and of the kinds the
// node is not, null admitted, and a composition's part, an unmarked node and a
// dangling reference stay as written, the source document untouched.
func TestRelaxedKinds_ReadsEveryValuePositionThroughItsKinds(t *testing.T) {
	t.Parallel()
	doc := relaxedFixture()
	relaxed, ok := relaxedKinds(doc)
	require.True(t, ok)

	wrapped := func(id ir.TypeID) ir.TypeID { return relaxedPrefix + id }
	holder, ok := relaxed.Types["type/Holder"].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/Obj"), holder.Base.Target, "a part is no value")
	assert.Equal(t, []ir.TypeID{wrapped("type/AliasObj"), "type/Plain", "type/Gone"},
		[]ir.TypeID{holder.Properties[0].Type.Target, holder.Properties[1].Type.Target, holder.Properties[2].Type.Target})
	assert.Equal(t, wrapped("type/Arr"), holder.AdditionalProperties.Value.Target)
	assert.Equal(t, wrapped("type/Both"), holder.AdditionalProperties.Patterns[0].Value.Target)
	assert.Equal(t, wrapped("type/Obj"), relaxed.Types["type/ListOf"].(*ir.List).ElementType.Target)
	assert.Equal(t, wrapped("type/Arr"), relaxed.Types["type/MapOf"].(*ir.MapT).Value.Target)
	tuple := relaxed.Types["type/TupleOf"].(*ir.Tuple)
	assert.Equal(t, []ir.TypeID{wrapped("type/Obj"), wrapped("type/Arr")}, []ir.TypeID{tuple.ElementTypes[0].Target, tuple.Rest.Target})
	either := relaxed.Types["type/Either"].(*ir.Union)
	assert.Equal(t, []ir.TypeID{wrapped("type/Obj"), "type/Plain"}, []ir.TypeID{either.Variants[0].Type.Target, either.Variants[1].Type.Target})

	for target, others := range map[ir.TypeID][]ir.TypeID{
		"type/AliasObj": {"type/primitive/string", "type/primitive/number", "type/primitive/bool", relaxedPrefix + "list"},
		"type/Arr":      {"type/primitive/string", "type/primitive/number", "type/primitive/bool", relaxedPrefix + "object"},
		"type/Both":     {"type/primitive/string", "type/primitive/number", "type/primitive/bool"},
	} {
		union, ok := relaxed.Types[wrapped(target)].(*ir.Union)
		require.True(t, ok, target)
		assert.False(t, union.Exclusive, target)
		want := append([]ir.TypeID{target}, others...)
		got := make([]ir.TypeID, len(union.Variants))
		for i, variant := range union.Variants {
			got[i] = variant.Type.Target
			assert.Equal(t, i == 1, variant.Type.Nullable, "%s: null is admitted once", target)
		}
		assert.Equal(t, want, got, target)
	}
	for _, added := range []ir.TypeID{"type/primitive/string", "type/primitive/any", relaxedPrefix + "object", relaxedPrefix + "list"} {
		assert.Contains(t, relaxed.Types, added)
	}
	assert.Equal(t, ir.TypeID("type/AliasObj"), doc.Types["type/Holder"].(*ir.Model).Properties[0].Type.Target, "the source is untouched")
	assert.NotContains(t, doc.Types, wrapped("type/Obj"))
}

// TestRefusedPastKinds_ExcusesNothingItCannotJudge pins the two answers that
// excuse nothing: a document holding no marked node, and a run cut short.
func TestRefusedPastKinds_ExcusesNothingItCannotJudge(t *testing.T) {
	t.Parallel()
	want := map[string]bool{"property/m": true}
	assert.Equal(t, want, refusedPastKinds(t.Context(), &ir.Document{Types: ir.TypeRegistry{}}, []string{"property/m"}))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	assert.Equal(t, want, refusedPastKinds(cancelled, relaxedFixture(), []string{"property/m"}))
}
