// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// cycleMember is one model of a composition cycle: its name, the model its
// Base composes, and its own declaration of id.
type cycleMember struct {
	name, next string
	target     ir.TypeID
	bounds     *ir.Constraints
}

// cycleOf builds each member in reg as compose does, composing next as its
// allOf entry 0 and declaring id at /<name>/properties/id, and returns their
// declarations in the order given.
func cycleOf(reg ir.TypeRegistry, members ...cycleMember) []*ModelPropertyDeclarations {
	out := make([]*ModelPropertyDeclarations, 0, len(members))
	for _, member := range members {
		id := ir.TypeID("type/" + member.name)
		model := &ir.Model{ID: id, Base: &ir.TypeRef{Target: ir.TypeID("type/" + member.next)}, Provenance: ptrAt(jsontext.Pointer("/" + member.name))}
		reg[id] = model
		idx := NewModelPropertyDeclarations(model)
		idx.Compose(model.Base.Target, jsontext.Pointer("/"+member.name+"/allOf/0"))
		property := declared("id", member.target, "/"+member.name+"/properties/id")
		property.Constraints = member.bounds
		idx.MergeProperty(property, written(`{"own":true}`), "")
		out = append(out, idx)
	}
	return out
}

// pastTheBound returns members, a ring, beside members redeclaring id as the
// one written last does, to one more than a fold judges, so the ring folds as
// a chain of pairwise folds (foldChain) whose added steps change nothing.
func pastTheBound(members ...cycleMember) []cycleMember {
	last := slices.MaxFunc(members, func(a, b cycleMember) int { return strings.Compare(a.name, b.name) })
	first := slices.MinFunc(members, func(a, b cycleMember) int { return strings.Compare(a.name, b.name) })
	out := slices.Clone(members)
	fillers := maxFoldDeclarations + 1 - len(members)
	for i := range out {
		if out[i].name == last.name {
			out[i].next = "Z00"
		}
	}
	for i := range fillers {
		next := fmt.Sprintf("Z%02d", i+1)
		if i == fillers-1 {
			next = first.name
		}
		out = append(out, cycleMember{name: fmt.Sprintf("Z%02d", i), next: next, target: last.target, bounds: last.bounds})
	}
	return out
}

// cycleRegistry holds the primitives a cycle's members declare id as.
func cycleRegistry() ir.TypeRegistry {
	return ir.TypeRegistry{
		"type/primitive/string":  &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
	}
}

// settleCycle settles members as one component through a stub Merger over
// reg, every name shared, and returns what it reports and its tables.
func settleCycle(reg ir.TypeRegistry, members []*ModelPropertyDeclarations) ([]ir.Diagnostic, map[ir.TypeID]RedeclaredWireNameTable) {
	stubbed, _ := stubMerger(reg)
	return SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})
}

// idOf returns the member id the model id declares.
func idOf(t *testing.T, reg ir.TypeRegistry, id ir.TypeID) ir.Property {
	t.Helper()
	model, ok := reg[id].(*ir.Model)
	require.True(t, ok, "%s is a model", id)
	for _, property := range model.Properties {
		if property.WireName == "id" {
			return property
		}
	}
	require.Failf(t, "no member", "%s declares no id", id)
	return ir.Property{}
}

// decidedBy returns the nodes a report names as decided.
func decidedBy(diagnostic ir.Diagnostic) []string {
	var out []string
	for _, related := range diagnostic.Related {
		if related.Role == ir.RelatedDecided {
			out = append(out, related.Provenance.Node)
		}
	}
	return out
}

// TestSettleCompositionCycle_EveryMemberTakesTheLastDeclarationsType pins a
// two-model cycle redeclaring id apart: one fold over both declarations, both
// models taking the type of the one written last, whichever order the members
// are handed in and whichever model declares it, and one report, naming each
// model's member as decided.
func TestSettleCompositionCycle_EveryMemberTakesTheLastDeclarationsType(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		first, second ir.TypeID // what A and B declare id as
	}{
		"A an integer, B a string": {"type/primitive/integer", "type/primitive/string"},
		"A a string, B an integer": {"type/primitive/string", "type/primitive/integer"},
	} {
		for _, swap := range []bool{false, true} {
			reg := cycleRegistry()
			members := cycleOf(reg, cycleMember{name: "A", next: "B", target: tc.first}, cycleMember{name: "B", next: "A", target: tc.second})
			if swap {
				slices.Reverse(members)
			}
			at := fmt.Sprintf("%s, handed in reversed %v", name, swap)

			diags, tables := settleCycle(reg, members)

			a, b := idOf(t, reg, "type/A"), idOf(t, reg, "type/B")
			assert.Equal(t, tc.second, a.Type.Target, "%s: A takes B's, written last", at)
			assert.Equal(t, tc.second, b.Type.Target, "%s: B keeps its own", at)
			var conflicts []ir.Diagnostic
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.ConflictingRedecl {
					conflicts = append(conflicts, diagnostic)
				}
			}
			require.Len(t, conflicts, 1, "%s: said once: %+v", at, diags)
			assert.ElementsMatch(t, []string{string(a.ID), string(b.ID)}, decidedBy(conflicts[0]), at)
			assert.Contains(t, tables, ir.TypeID("type/A"), at)
			assert.Contains(t, tables, ir.TypeID("type/B"), at)
		}
	}
}

// TestSettleCompositionCycle_AThreeModelCycleSettlesToItsFixpoint pins the
// fixpoint where the base settled one model short: A, B and C composing one
// another in a ring, declaring a minimum of 1, a maximum of 9 and a minimum of 3,
// each take {3, 9} under both namings, with nothing reported.
func TestSettleCompositionCycle_AThreeModelCycleSettlesToItsFixpoint(t *testing.T) {
	t.Parallel()
	integer := ir.TypeID("type/primitive/integer")
	bound := func(minimum, maximum string) *ir.Constraints {
		out := &ir.Constraints{}
		if minimum != "" {
			out.Min = new(ir.BigVal(minimum))
		}
		if maximum != "" {
			out.Max = new(ir.BigVal(maximum))
		}
		return out
	}
	for name, members := range map[string][]cycleMember{
		"named A, B, C": {
			{"A", "B", integer, bound("1", "")}, {"B", "C", integer, bound("", "9")}, {"C", "A", integer, bound("3", "")},
		},
		"rotated": {
			{"B", "C", integer, bound("1", "")}, {"C", "A", integer, bound("", "9")}, {"A", "B", integer, bound("3", "")},
		},
	} {
		reg := cycleRegistry()

		diags, _ := settleCycle(reg, cycleOf(reg, members...))

		assert.Empty(t, diags, name)
		for _, id := range []ir.TypeID{"type/A", "type/B", "type/C"} {
			got := idOf(t, reg, id).Constraints
			require.NotNil(t, got, "%s: %s", name, id)
			assert.True(t, sameBounds(bound("3", "9"), got), "%s: %s holds %+v", name, id, got)
		}
	}
}

// TestSettleCompositionCycle_ALongCycleGivesOneMemberOnEveryModel pins a
// cycle of 250 models alternating a rising minimum and a falling maximum:
// every model takes the one member all of them meet to, {248, 751}.
func TestSettleCompositionCycle_ALongCycleGivesOneMemberOnEveryModel(t *testing.T) {
	t.Parallel()
	const n = 250
	members := make([]cycleMember, n)
	for i := range members {
		bounds := &ir.Constraints{Max: new(ir.BigVal(fmt.Sprint(1000 - i)))}
		if i%2 == 0 {
			bounds = &ir.Constraints{Min: new(ir.BigVal(fmt.Sprint(i)))}
		}
		members[i] = cycleMember{fmt.Sprintf("C%03d", i), fmt.Sprintf("C%03d", (i+1)%n), "type/primitive/integer", bounds}
	}
	reg := cycleRegistry()

	diags, _ := settleCycle(reg, cycleOf(reg, members...))

	assert.Empty(t, diags)
	want := &ir.Constraints{Min: new(ir.BigVal("248")), Max: new(ir.BigVal("751"))}
	var short []string
	for _, member := range members {
		if got := idOf(t, reg, ir.TypeID("type/"+member.name)).Constraints; !sameBounds(want, got) {
			short = append(short, fmt.Sprintf("%s %v..%v", member.name, got.Min, got.Max))
		}
	}
	assert.Empty(t, short, "the models holding another member")
}

// TestSettleCompositionCycle_MintsAtItsLeastMembersBroughtForm pins where a
// cycle's fold mints a node: at <least member>/allOf/properties/<name>, so two
// cycles folding one name, each settled as its own component, mint two nodes,
// each member of a cycle taking its own cycle's.
func TestSettleCompositionCycle_MintsAtItsLeastMembersBroughtForm(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	enum := func(id ir.TypeID, values ...string) ir.TypeID {
		members := make([]ir.EnumMember, len(values))
		for i, value := range values {
			members[i] = ir.EnumMember{Value: stringValue(value)}
		}
		reg[id] = &ir.Enum{ID: id, ValueType: ir.PrimitiveString, Members: members}
		return id
	}
	first := cycleOf(reg,
		cycleMember{name: "B", next: "A", target: enum("type/enum/B", "b", "c", "d")},
		cycleMember{name: "A", next: "B", target: enum("type/enum/A", "a", "b", "c")})
	second := cycleOf(reg,
		cycleMember{name: "D", next: "C", target: enum("type/enum/D", "y", "z", "w")},
		cycleMember{name: "C", next: "D", target: enum("type/enum/C", "x", "y", "z")})
	stubbed, _ := stubMerger(reg)
	for _, members := range [][]*ModelPropertyDeclarations{first, second} {
		SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})
	}

	for _, tc := range []struct {
		models []ir.TypeID
		minted ir.TypeID
		values []string
	}{
		{[]ir.TypeID{"type/A", "type/B"}, composedAt("/A/allOf/properties/id"), []string{"b", "c"}},
		{[]ir.TypeID{"type/C", "type/D"}, composedAt("/C/allOf/properties/id"), []string{"y", "z"}},
	} {
		for _, id := range tc.models {
			assert.Equal(t, tc.minted, idOf(t, reg, id).Type.Target, "%s", id)
		}
		minted, ok := reg[tc.minted].(*ir.Enum)
		require.True(t, ok, "%s is minted, an enum", tc.minted)
		var values []string
		for _, member := range minted.Members {
			values = append(values, member.Value.String)
		}
		assert.Equal(t, tc.values, values, "%s", tc.minted)
	}
}
