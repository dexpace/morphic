// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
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
	return ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})
}

// idOf returns the member id the model id declares.
func idOf(t *testing.T, reg ir.TypeRegistry, id ir.TypeID) ir.Property {
	t.Helper()
	model := openapitest.RequireKind[*ir.Model](t, reg[id], id)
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
		if related.Role == ir.RelatedAffectedNode {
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
				if diagnostic.Code == diag.ConflictingRedeclaration {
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
			out.Min = new(ir.DecimalLiteral(minimum))
		}
		if maximum != "" {
			out.Max = new(ir.DecimalLiteral(maximum))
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

// TestSettleCompositionCycle_ALongCycleFoldsAsAModelsFoldPastTheBound pins a
// cycle of 250 models alternating a rising minimum and a falling maximum: the
// cycle folds as a model's fold does, judging the first maxFoldDeclarations
// written and reporting once, at the first left unjudged, so every model takes
// the member those first ones intersect to, {62, 937}, and each past-bound
// declaration is kept verbatim only on its owning model (O(n) total entries).
func TestSettleCompositionCycle_ALongCycleFoldsAsAModelsFoldPastTheBound(t *testing.T) {
	t.Parallel()
	const n = 250
	members := make([]cycleMember, n)
	for i := range members {
		bounds := &ir.Constraints{Max: new(ir.DecimalLiteral(fmt.Sprint(1000 - i)))}
		if i%2 == 0 {
			bounds = &ir.Constraints{Min: new(ir.DecimalLiteral(fmt.Sprint(i)))}
		}
		members[i] = cycleMember{fmt.Sprintf("C%03d", i), fmt.Sprintf("C%03d", (i+1)%n), "type/primitive/integer", bounds}
	}
	reg := cycleRegistry()

	diags, _ := settleCycle(reg, cycleOf(reg, members...))

	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.BudgetExceeded, diags[0].Code)
	assert.Equal(t, jsontext.Pointer(fmt.Sprintf("/C%03d/properties/id", maxFoldDeclarations)), diags[0].Provenance.Pointer)
	assert.Len(t, decidedBy(diags[0]), n, "the report decides every model's member")
	want := &ir.Constraints{Min: new(ir.DecimalLiteral("62")), Max: new(ir.DecimalLiteral("937"))}
	totalKept := 0
	var short []string
	for i, member := range members {
		property := idOf(t, reg, ir.TypeID("type/"+member.name))
		wantKept := 0
		if i >= maxFoldDeclarations {
			wantKept = 1
		}
		totalKept += len(property.Unmodeled)
		if !sameBounds(want, property.Constraints) || len(property.Unmodeled) != wantKept {
			short = append(short, fmt.Sprintf("%s %v..%v keeping %d (want %d)", member.name, property.Constraints.Min,
				property.Constraints.Max, len(property.Unmodeled), wantKept))
		}
	}
	assert.Empty(t, short, "the models holding another member")
	assert.Equal(t, n-maxFoldDeclarations, totalKept, "total kept entries across the cycle stay linear in n")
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
		ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})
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
		minted := openapitest.RequireKind[*ir.Enum](t, reg[tc.minted], "%s is minted, an enum", tc.minted)
		var values []string
		for _, member := range minted.Members {
			values = append(values, member.Value.String)
		}
		assert.Equal(t, tc.values, values, "%s", tc.minted)
	}
}

// modelRing builds a ring of models in reg named names, each declaring id as a
// model of its own, type/m/<name>, and returns their declarations.
func modelRing(reg ir.TypeRegistry, names ...string) []*ModelPropertyDeclarations {
	members := make([]cycleMember, len(names))
	for i, name := range names {
		id := ir.TypeID("type/m/" + name)
		reg[id] = &ir.Model{ID: id, Properties: []ir.Property{declared(name, "type/primitive/string", "/m/"+name+"/properties/"+name)}}
		members[i] = cycleMember{name: name, next: names[(i+1)%len(names)], target: id}
	}
	return cycleOf(reg, members...)
}

// TestSettleCompositionCycle_ARingOfModelsComposesEveryDeclaration pins a
// ring each member of which redeclares id as a model of its own: the cycle's
// one fold mints one model composing every member's model, in the order they
// are written, whatever order the members are handed in, and nothing is
// reported.
func TestSettleCompositionCycle_ARingOfModelsComposesEveryDeclaration(t *testing.T) {
	t.Parallel()
	for name, names := range map[string][]string{
		"three": {"A", "B", "C"}, "three rotated": {"C", "A", "B"}, "four": {"D", "B", "A", "C"},
	} {
		reg := cycleRegistry()
		members := modelRing(reg, names...)
		stubbed, _ := stubMerger(reg)

		diags, _ := ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		assert.Empty(t, diags, name)
		assert.Equal(t, 1, stubbed.walk.minted, "%s: one model is registered", name)
		minted := composedAt("/A/allOf/properties/id")
		model := openapitest.RequireKind[*ir.Model](t, reg[minted], "%s: %s is a model", name, minted)
		written := slices.Sorted(slices.Values(names))
		want := make([]ir.TypeID, len(written))
		for i, member := range written {
			want[i] = ir.TypeID("type/m/" + member)
		}
		assert.Equal(t, want, ir.ComposedOf(model), "%s: every declaration, as written", name)
		for _, member := range names {
			assert.Equal(t, minted, idOf(t, reg, ir.TypeID("type/"+member)).Type.Target, "%s: %s", name, member)
		}
	}
}

// countingWalk is a stubWalk counting what a fold asks of it.
type countingWalk struct {
	*stubWalk
	asked int
}

func (w *countingWalk) SynthesizeType(pointer jsontext.Pointer, node ir.TypeDef, partPointers, assembled []jsontext.Pointer) ir.TypeID {
	w.asked++
	return w.stubWalk.SynthesizeType(pointer, node, partPointers, assembled)
}

func (w *countingWalk) Interned(at ir.Provenance) bool {
	w.asked++
	return w.stubWalk.Interned(at)
}

func (w *countingWalk) IsComposedOf(id, target ir.TypeID) bool {
	w.asked++
	return w.stubWalk.IsComposedOf(id, target)
}

func (w *countingWalk) DeclarationsEquivalent(a, b ir.Provenance) bool {
	w.asked++
	return w.stubWalk.DeclarationsEquivalent(a, b)
}

func (w *countingWalk) TypesEquivalent(a, b ir.TypeID) bool {
	w.asked++
	return w.stubWalk.TypesEquivalent(a, b)
}

func (w *countingWalk) CompareTypeAnnotations(kept, other ir.TypeID) AnnotationCarriage {
	w.asked++
	return w.stubWalk.CompareTypeAnnotations(kept, other)
}

func (w *countingWalk) InstanceTypeAcceptance(at ir.Provenance, kind JSONInstanceType) (admits TypeAcceptance, exact bool) {
	w.asked++
	return w.stubWalk.InstanceTypeAcceptance(at, kind)
}

// closingRangeCycle builds a ring of n models in reg, each declaring id as an
// alias of integer, those at an even place raising a minimum to it and the
// rest lowering a maximum to 10n less it, so no two types hold one another and
// the fold mints their intersect.
func closingRangeCycle(reg ir.TypeRegistry, count int) []*ModelPropertyDeclarations {
	members := make([]cycleMember, count)
	for i := range members {
		alias := ir.TypeID(fmt.Sprintf("type/bound/%d", i))
		bounds := &ir.Constraints{Max: new(ir.DecimalLiteral(fmt.Sprint(10*count - i)))}
		if i%2 == 0 {
			bounds = &ir.Constraints{Min: new(ir.DecimalLiteral(fmt.Sprint(i)))}
		}
		reg[alias] = &ir.Scalar{ID: alias, Base: &ir.TypeRef{Target: "type/primitive/integer"}, Constraints: bounds}
		members[i] = cycleMember{name: fmt.Sprintf("C%04d", i), next: fmt.Sprintf("C%04d", (i+1)%count), target: alias}
	}
	return cycleOf(reg, members...)
}

// TestSettleCompositionCycle_ALongCycleCostsOneFoldPastTheBound pins the cost
// of a cycle past one fold's bound: at 250, 500 and 1,000 models, what the
// fold asks of the walk and reads of the registry stays constant, total kept
// Unmodeled entries stay linear in n (one per past-bound model), the walk
// registers one node, every model takes it, and the one report is the cut.
func TestSettleCompositionCycle_ALongCycleCostsOneFoldPastTheBound(t *testing.T) {
	t.Parallel()
	var counts [3]int
	for i, n := range []int{250, 500, 1000} {
		reg := cycleRegistry()
		members := closingRangeCycle(reg, n)
		reads := 0
		stubbed, _ := stubMergerOver(reg, func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, ok := reg[id]
			return typeDef, ok
		})
		walk := &countingWalk{stubWalk: stubbed.walk}
		stubbed.Context = walk

		diags, _ := ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		require.Len(t, diags, 1, "%d models: %+v", n, diags)
		require.Equal(t, diag.BudgetExceeded, diags[0].Code, "%d models", n)
		minted := composedAt("/C0000/allOf/properties/id")
		require.Equal(t, 1, stubbed.walk.minted, "%d models", n)
		node := openapitest.RequireKind[*ir.Scalar](t, reg[minted], "%d models: %s is a scalar", n, minted)
		want := &ir.Constraints{Min: new(ir.DecimalLiteral("62")), Max: new(ir.DecimalLiteral(fmt.Sprint(10*n - 63)))}
		assert.True(t, sameBounds(want, node.Constraints), "%d models: %+v", n, node.Constraints)
		totalKept := 0
		for _, member := range members {
			prop := idOf(t, reg, member.model.ID)
			require.Equal(t, minted, prop.Type.Target, "%d models: %s", n, member.model.ID)
			totalKept += len(prop.Unmodeled)
		}
		assert.Equal(t, n-maxFoldDeclarations, totalKept, "%d models: linear kept entries", n)
		counts[i] = walk.asked + reads
	}
	assert.Equal(t, [3]int{counts[0], counts[0], counts[0]}, counts, "what a cycle of 250, 500 and 1,000 models asks and reads")
}

// TestSettleCompositionCycle_APartBringingAMembersDeclarationIsAnError pins
// the component's boundary: a part outside it composes no member, since one
// that did would be in it, so a part's table naming a member's own
// declaration is an internal error, and that declaration is not carried again
// beside the member's own.
func TestSettleCompositionCycle_APartBringingAMembersDeclarationIsAnError(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	members := cycleOf(reg,
		cycleMember{name: "A", next: "B", target: "type/primitive/string"},
		cycleMember{name: "B", next: "A", target: "type/primitive/string"})
	reg["type/O"] = &ir.Model{ID: "type/O"}
	a := reg["type/A"].(*ir.Model)
	a.Mixins = append(a.Mixins, ir.TypeRef{Target: "type/O"})
	members[0].Compose("type/O", "/A/allOf/1")
	bID := reg["type/B"].(*ir.Model)
	tables := map[ir.TypeID]RedeclaredWireNameTable{
		"type/O": {"id": DeclaredAt(ir.PropertyDecl{Owner: "type/B", Property: &bID.Properties[0]})},
	}
	stubbed, _ := stubMerger(reg)

	diags, _ := ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, tables, map[string]bool{"id": true})

	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Equal(t, jsontext.Pointer("/A/allOf/1"), diags[0].Provenance.Pointer)
	assert.Contains(t, diags[0].Message, `brings "id" as type/B declares it`)
}

// TestSettleCompositionCycle_ATableNamesOnlySharedNames pins the tables a cycle
// settles: a name one member alone declares is in every member's table only
// where another model declares it too, as a member's own names are only where
// shared.
func TestSettleCompositionCycle_ATableNamesOnlySharedNames(t *testing.T) {
	t.Parallel()
	for _, shared := range []bool{true, false} {
		reg := cycleRegistry()
		members := cycleOf(reg,
			cycleMember{name: "A", next: "B", target: "type/primitive/string"},
			cycleMember{name: "B", next: "A", target: "type/primitive/string"})
		members[0].MergeProperty(declared("solo", "type/primitive/string", "/A/properties/solo"), written(`{"own":true}`), "")
		stubbed, _ := stubMerger(reg)

		_, tables := ReconcileCompositionCycle(context.Background(), members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{},
			map[string]bool{"id": true, "solo": shared})

		_, named := tables["type/B"]["solo"]
		assert.Equal(t, shared, named, "solo shared %t", shared)
	}
}
