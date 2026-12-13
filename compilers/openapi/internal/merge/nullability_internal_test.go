// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestIntersectNull_TheMarkerFollowsTheBit pins what the intersection does with
// TypeRef.Inferred. The declared reading admits null only where both sides
// declare it, so the result's null rests on a heuristic wherever either side's
// did: it carries every marker either names, once each, and none once it admits
// no null, where a marker would qualify nothing.
func TestIntersectNull_TheMarkerFollowsTheBit(t *testing.T) {
	t.Parallel()
	newRef := func(nullable bool, inferred ir.Inferred) ir.TypeRef {
		return ir.TypeRef{Target: "type/str", Nullable: nullable, Inferred: inferred}
	}
	cases := []struct {
		name           string
		dst, src, want ir.TypeRef
	}{
		{"declared on both sides", newRef(true, ""), newRef(true, ""), newRef(true, "")},
		{"inferred on the redeclaration", newRef(true, ""), newRef(true, "h"), newRef(true, "h")},
		{"inferred on the first", newRef(true, "h"), newRef(true, ""), newRef(true, "h")},
		{"one marker on both", newRef(true, "h"), newRef(true, "h"), newRef(true, "h")},
		{"two markers, the first's first", newRef(true, "a,b"), newRef(true, "b,c"), newRef(true, "a,b,c")},
		{"a side admitting none drops the marker", newRef(true, "h"), newRef(false, ""), newRef(false, "")},
		{"so does the other order", newRef(false, ""), newRef(true, "h"), newRef(false, "")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, intersectNull(tc.dst, tc.src))
		})
	}
}

// TestNullAdmission_ReadsVariantsAndDirectNullLiterals pins null admission
// across direct Nullable bits, top types, null literals, inclusive/exclusive
// unions, key-tagged unions, explicit-vs-heuristic dominance, maxJudgeDepth,
// and maxVariantReads.
func TestNullAdmission_ReadsVariantsAndDirectNullLiterals(t *testing.T) {
	t.Parallel()
	str := ir.TypeRef{Target: "type/primitive/string"}
	nullableStr := ir.TypeRef{Target: "type/primitive/string", Nullable: true}
	inferredNullStr := ir.TypeRef{Target: "type/primitive/string", Nullable: true, Inferred: "h"}
	inferredNullStr2 := ir.TypeRef{Target: "type/primitive/string", Nullable: true, Inferred: "w"}
	intRef := ir.TypeRef{Target: "type/primitive/integer"}
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string":  &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
		"type/primitive/any":     &ir.Primitive{ID: "type/primitive/any", PrimitiveKind: ir.PrimitiveAny},
		"type/null-lit":          &ir.Literal{ID: "type/null-lit", Value: ir.Value{Kind: ir.ValueNull}},
		"type/inclusive-one": &ir.Union{ID: "type/inclusive-one", Closed: true,
			Variants: []ir.Variant{{Type: str}, {Type: nullableStr}}},
		"type/inclusive-inferred": &ir.Union{ID: "type/inclusive-inferred", Closed: true,
			Variants: []ir.Variant{{Type: inferredNullStr}, {Type: inferredNullStr2}}},
		"type/inclusive-mixed": &ir.Union{ID: "type/inclusive-mixed", Closed: true,
			Variants: []ir.Variant{{Type: inferredNullStr}, {Type: nullableStr}}},
		"type/inclusive-lit": &ir.Union{ID: "type/inclusive-lit", Closed: true,
			Variants: []ir.Variant{{Type: str}, {Type: ref("type/null-lit")}}},
		"type/exclusive-one": &ir.Union{ID: "type/exclusive-one", Closed: true, Exclusive: true,
			Variants: []ir.Variant{{Type: intRef}, {Type: nullableStr}}},
		"type/exclusive-two": &ir.Union{ID: "type/exclusive-two", Closed: true, Exclusive: true,
			Variants: []ir.Variant{{Type: nullableStr}, {Type: ref("type/null-lit")}}},
		"type/key-tagged": &ir.Union{ID: "type/key-tagged", Closed: true, WireTagged: true,
			Variants: []ir.Variant{{Name: ir.Naming{Source: "a"}, Type: nullableStr}}},
		"type/discriminated": &ir.Union{ID: "type/discriminated", Closed: true, WireTagged: true,
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
			Variants:      []ir.Variant{{Type: nullableStr}}},
		"type/non-null-union": &ir.Union{ID: "type/non-null-union", Closed: true,
			Variants: []ir.Variant{{Type: str}, {Type: intRef}}},
	}
	// Exact boundary for maxVariantReads (64 vs 65 variants, nullable at end).
	for _, count := range []int{maxVariantReads, maxVariantReads + 1} {
		variants := make([]ir.Variant, count)
		for i := range count - 1 {
			variants[i] = ir.Variant{Type: str}
		}
		variants[count-1] = ir.Variant{Type: nullableStr}
		reg[ir.TypeID(fmt.Sprintf("type/wide-%d", count))] = &ir.Union{
			ID: ir.TypeID(fmt.Sprintf("type/wide-%d", count)), Closed: true, Variants: variants,
		}
	}
	// Exact boundary for maxJudgeDepth (nested unions at depth 8 vs 9).
	prev := ir.TypeID("type/null-lit")
	for level := 1; level <= maxJudgeDepth+1; level++ {
		id := ir.TypeID(fmt.Sprintf("type/deep-%d", level))
		reg[id] = &ir.Union{ID: id, Closed: true, Variants: []ir.Variant{{Type: ref(prev)}}}
		prev = id
	}

	reader := testRegistryReader(stubResolve(reg), &stubWalk{reg: reg})
	for _, tc := range []struct {
		name     string
		ref      ir.TypeRef
		admits   bool
		inferred ir.Inferred
	}{
		{"bare string refuses null", str, false, ""},
		{"nullable string admits null", nullableStr, true, ""},
		{"missing target refuses null", ref("type/missing"), false, ""},
		{"null literal admits null", ref("type/null-lit"), true, ""},
		{"top type admits null un-inferred despite heuristic bit", ir.TypeRef{Target: "type/primitive/any", Nullable: true, Inferred: "h"}, true, ""},
		{"inclusive union with nullable variant", ref("type/inclusive-one"), true, ""},
		{"inclusive union with two inferred nullable variants intersects markers", ref("type/inclusive-inferred"), true, "h,w"},
		{"inclusive union explicit null dominates inferred null", ref("type/inclusive-mixed"), true, ""},
		{"inclusive union with null literal variant", ref("type/inclusive-lit"), true, ""},
		{"exclusive union with one nullable variant admits null", ref("type/exclusive-one"), true, ""},
		{"exclusive union with two nullable variants refuses null", ref("type/exclusive-two"), false, ""},
		{"key-tagged union refuses null", ref("type/key-tagged"), false, ""},
		{"discriminated union with nullable variant admits null", ref("type/discriminated"), true, ""},
		{"non-null union refuses null", ref("type/non-null-union"), false, ""},
		{"explicit ref.Nullable dominates heuristic union target", ir.TypeRef{Target: "type/inclusive-inferred", Nullable: true}, true, ""},
		{"heuristic ref.Nullable intersects with heuristic union target", ir.TypeRef{Target: "type/inclusive-inferred", Nullable: true, Inferred: "x"}, true, "x,h,w"},
		{"wide union at exact maxVariantReads admits null", ref(ir.TypeID(fmt.Sprintf("type/wide-%d", maxVariantReads))), true, ""},
		{"wide union past maxVariantReads stops before nullable variant", ref(ir.TypeID(fmt.Sprintf("type/wide-%d", maxVariantReads+1))), false, ""},
		{"nested union at exact maxJudgeDepth admits null", ref(ir.TypeID(fmt.Sprintf("type/deep-%d", maxJudgeDepth))), true, ""},
		{"nested union past maxJudgeDepth stops", ref(ir.TypeID(fmt.Sprintf("type/deep-%d", maxJudgeDepth+1))), false, ""},
	} {
		admits, inferred := reader.nullAdmission(tc.ref, 0)
		assert.Equal(t, tc.admits, admits, tc.name)
		assert.Equal(t, tc.inferred, inferred, tc.name)
	}
}

// TestFold_UnionWithNullVariantIntersectsNullability pins end-to-end null
// intersection: a union admitting null via a variant narrows to a nullable
// target when paired with a nullable declaration, drops null when paired with a
// non-nullable declaration, and never falsely narrows a non-nullable target in
// unionWithin.
func TestFold_UnionWithNullVariantIntersectsNullability(t *testing.T) {
	t.Parallel()
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string":  &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
		"type/primitive/int32":   &ir.Primitive{ID: "type/primitive/int32", PrimitiveKind: ir.PrimitiveInt32},
		"type/primitive/int64":   &ir.Primitive{ID: "type/primitive/int64", PrimitiveKind: ir.PrimitiveInt64},
		"type/str-or-int-or-null": &ir.Union{
			ID: "type/str-or-int-or-null", Closed: true,
			Variants: []ir.Variant{
				{Type: ir.TypeRef{Target: "type/primitive/string", Nullable: true}},
				{Type: ir.TypeRef{Target: "type/primitive/integer"}},
			},
		},
		"type/ints-and-null": &ir.Union{
			ID: "type/ints-and-null", Closed: true,
			Variants: []ir.Variant{
				{Type: ir.TypeRef{Target: "type/primitive/int32", Nullable: true}},
				{Type: ir.TypeRef{Target: "type/primitive/int64"}},
			},
		},
	}

	// Closed union {int32|null, int64} must NOT narrow non-nullable integer
	// (unionWithin guard), because choosing the union cannot strip null from
	// its int32? variant; against nullable integer?, every variant fits.
	judgment := testJudge(stubResolve(reg), atRoot(&stubWalk{reg: reg}))
	assert.Equal(t, relUnrelated, judgment.relate(ref("type/ints-and-null"), ref("type/primitive/integer")),
		"a union admitting null via a variant must not narrow non-nullable integer")
	assert.Equal(t, firstTypeIsNarrower, judgment.relate(ref("type/ints-and-null"), ir.TypeRef{Target: "type/primitive/integer", Nullable: true}),
		"when both admit null, the union's every variant is within nullable integer")

	// Folding {string|null, int} with nullable string -> nullable string (both orders).
	for _, reversed := range []bool{false, true} {
		stubbed, recorded := stubMerger(reg)
		dUnion := declaration{property: ir.Property{WireName: "v", Type: ref("type/str-or-int-or-null"), Provenance: ptrAt("/a")}, source: unread(t)}
		dNullStr := declaration{property: ir.Property{WireName: "v", Type: ir.TypeRef{Target: "type/primitive/string", Nullable: true}, Provenance: ptrAt("/b")}, source: unread(t)}
		decls := []declaration{dUnion, dNullStr}
		if reversed {
			decls = []declaration{dNullStr, dUnion}
		}
		got := stubbed.fold(decls)
		assert.Equal(t, ir.TypeRef{Target: "type/primitive/string", Nullable: true}, got.Type, "reversed %t", reversed)
		assert.Empty(t, *recorded, "reversed %t", reversed)
	}

	// Folding {string|null, int} with non-nullable string -> non-nullable string.
	stubbed, recorded := stubMerger(reg)
	dUnion := declaration{property: ir.Property{WireName: "v", Type: ref("type/str-or-int-or-null"), Provenance: ptrAt("/a")}, source: unread(t)}
	dStr := declaration{property: ir.Property{WireName: "v", Type: ref("type/primitive/string"), Provenance: ptrAt("/b")}, source: unread(t)}
	got := stubbed.fold([]declaration{dUnion, dStr})
	assert.Equal(t, ir.TypeRef{Target: "type/primitive/string", Nullable: false}, got.Type)
	assert.Empty(t, *recorded)
}
