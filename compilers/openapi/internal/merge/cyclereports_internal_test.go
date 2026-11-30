// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// reportsByPlace returns each report's message by where it sits, failing on
// two at one place.
func reportsByPlace(t *testing.T, diags []ir.Diagnostic) map[string]string {
	t.Helper()
	out := make(map[string]string, len(diags))
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		require.NotContains(t, out, at, "one report at %s", at)
		out[at] = diagnostic.Message
	}
	return out
}

// cycleMemberOrders returns members in every order.
func cycleMemberOrders(members []cycleMember) [][]cycleMember {
	if len(members) <= 1 {
		return [][]cycleMember{members}
	}
	var out [][]cycleMember
	for i := range members {
		rest := slices.Concat(members[:i], members[i+1:])
		for _, order := range cycleMemberOrders(rest) {
			out = append(out, slices.Concat([]cycleMember{members[i]}, order))
		}
	}
	return out
}

// TestSettleCompositionCycle_ALossIsSaidAgainstWhatTheFieldKeeps pins a ring
// past the bound of one fold, folding as a chain, each of whose later
// declarations beats what an earlier step kept, handed over in every order:
// each bound lost is reported where its declaration is written, against the
// value the field keeps, naming the declaration giving it, and so is each type
// lost, naming the declaration whose type the chain kept.
func TestSettleCompositionCycle_ALossIsSaidAgainstWhatTheFieldKeeps(t *testing.T) {
	t.Parallel()
	pattern := func(text string) *ir.Constraints { return &ir.Constraints{Pattern: text} }
	disagree := func(detail, kept, lost string) string {
		return `declarations of field "id" disagree: ` + detail + "; kept what the declaration at /" + kept +
			"/properties/id says over the one at /" + lost + "/properties/id, which is kept verbatim under Unmodeled"
	}
	for name, tc := range map[string]struct {
		members []cycleMember
		want    map[string]string
	}{
		"three patterns": {
			members: []cycleMember{
				{name: "A", next: "B", target: "type/primitive/string", bounds: pattern("^a")},
				{name: "B", next: "C", target: "type/primitive/string", bounds: pattern("^b")},
				{name: "C", next: "A", target: "type/primitive/string", bounds: pattern("^c")},
			},
			want: map[string]string{
				"/A/properties/id": disagree(`conflicting pattern ("^c" and "^a")`, "C", "A"),
				"/B/properties/id": disagree(`conflicting pattern ("^c" and "^b")`, "C", "B"),
			},
		},
		"three kinds": {
			members: []cycleMember{
				{name: "A", next: "B", target: "type/primitive/string"},
				{name: "B", next: "C", target: "type/primitive/integer"},
				{name: "C", next: "A", target: "type/primitive/bool"},
			},
			want: map[string]string{
				"/A/properties/id": disagree("incompatible types type/primitive/bool and type/primitive/string", "C", "A"),
				"/B/properties/id": disagree("incompatible types type/primitive/bool and type/primitive/integer", "C", "B"),
			},
		},
	} {
		for _, order := range cycleMemberOrders(tc.members) {
			reg := cycleRegistry()
			reg["type/primitive/bool"] = &ir.Primitive{ID: "type/primitive/bool", PrimitiveKind: ir.PrimitiveBool}

			diags, _ := settleCycle(reg, cycleOf(reg, pastTheBound(order...)...))

			assert.Equal(t, tc.want, reportsByPlace(t, diags), "%s: %v", name, order)
		}
	}
}

// metRing is a ring redeclaring id as a string, an integer, a boolean and a
// number, the number last written.
func metRing() []cycleMember {
	return []cycleMember{
		{name: "A", next: "B", target: "type/primitive/string"},
		{name: "B", next: "C", target: "type/primitive/integer"},
		{name: "C", next: "D", target: "type/primitive/bool"},
		{name: "D", next: "A", target: "type/primitive/number"},
	}
}

// metRegistry is cycleRegistry with the boolean and the number metRing
// declares.
func metRegistry() ir.TypeRegistry {
	reg := cycleRegistry()
	reg["type/primitive/bool"] = &ir.Primitive{ID: "type/primitive/bool", PrimitiveKind: ir.PrimitiveBool}
	reg["type/primitive/number"] = &ir.Primitive{ID: "type/primitive/number", PrimitiveKind: ir.PrimitiveNumber}
	return reg
}

// TestSettleCompositionCycle_ADeclarationTheFieldMeetsIsMetNotLost pins
// metRing, handed over in every order, folding as one flat fold does: the
// integer meets the number, so the field is an integer, the number is met and
// not lost, and the string and the boolean are lost to the integer, each
// reported there and kept verbatim.
func TestSettleCompositionCycle_ADeclarationTheFieldMeetsIsMetNotLost(t *testing.T) {
	t.Parallel()
	disagree := func(detail, lost string) string {
		return `declarations of field "id" disagree: ` + detail + "; kept what the declaration at /B/properties/id says over the one at /" +
			lost + "/properties/id, which is kept verbatim under Unmodeled"
	}
	for _, order := range cycleMemberOrders(metRing()) {
		reg := metRegistry()

		diags, _ := settleCycle(reg, cycleOf(reg, order...))

		assert.Equal(t, map[string]string{
			"/A/properties/id": disagree("incompatible types type/primitive/integer and type/primitive/string", "A"),
			"/C/properties/id": disagree("incompatible types type/primitive/integer and type/primitive/bool", "C"),
		}, reportsByPlace(t, diags), "%v", order)
		property := idOf(t, reg, "type/D")
		assert.Equal(t, ir.TypeID("type/primitive/integer"), property.Type.Target, "%v", order)
		assert.ElementsMatch(t, []string{
			losingDeclarationKey + "/A/properties/id", losingDeclarationKey + "/C/properties/id",
		}, slices.Collect(maps.Keys(property.Unmodeled)), "%v", order)
	}
}

// TestSettleCompositionCycle_PastTheBoundAMetLossIsSaidAsItsStepSaidIt pins
// metRing past the bound of one fold, folding as a chain: the integer, which a
// step lost to the boolean, meets the number the chain keeps, so a fold of the
// two reports nothing of it, and its report stands as the step made it,
// beside the others said against the number.
func TestSettleCompositionCycle_PastTheBoundAMetLossIsSaidAsItsStepSaidIt(t *testing.T) {
	t.Parallel()
	reg := metRegistry()

	diags, _ := settleCycle(reg, cycleOf(reg, pastTheBound(metRing()...)...))

	disagree := func(detail, kept, lost string) string {
		return `declarations of field "id" disagree: ` + detail + "; kept what the declaration at /" + kept +
			"/properties/id says over the one at /" + lost + "/properties/id, which is kept verbatim under Unmodeled"
	}
	assert.Equal(t, map[string]string{
		"/A/properties/id": disagree("incompatible types type/primitive/number and type/primitive/string", "D", "A"),
		"/B/properties/id": disagree("incompatible types type/primitive/bool and type/primitive/integer", "C", "B"),
		"/C/properties/id": disagree("incompatible types type/primitive/number and type/primitive/bool", "D", "C"),
	}, reportsByPlace(t, diags))
	assert.Equal(t, ir.TypeID("type/primitive/number"), idOf(t, reg, "type/A").Type.Target)
}
