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

// countingWalk is a stubWalk counting what a fold asks of it, and the nodes
// it mints.
type countingWalk struct {
	*stubWalk
	asked int
}

func (w *countingWalk) Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID {
	w.asked++
	return w.stubWalk.Mint(pointer, node, brought, assembled)
}

func (w *countingWalk) Stage(pointer jsontext.Pointer, node ir.TypeDef, assembled []jsontext.Pointer) ir.TypeID {
	w.asked++
	return w.stubWalk.Stage(pointer, node, assembled)
}

func (w *countingWalk) Interned(at ir.Provenance) bool {
	w.asked++
	return w.stubWalk.Interned(at)
}

func (w *countingWalk) IsComposedOf(id, target ir.TypeID) bool {
	w.asked++
	return w.stubWalk.IsComposedOf(id, target)
}

func (w *countingWalk) Alike(a, b ir.Provenance) bool {
	w.asked++
	return w.stubWalk.Alike(a, b)
}

func (w *countingWalk) AdmitsAlike(a, b ir.TypeID) bool {
	w.asked++
	return w.stubWalk.AdmitsAlike(a, b)
}

func (w *countingWalk) AnnotationsCarried(kept, other ir.TypeID) (alike, carried bool) {
	w.asked++
	return w.stubWalk.AnnotationsCarried(kept, other)
}

func (w *countingWalk) Admits(at ir.Provenance, kind JSONInstanceKind) (admits KindAdmission, exact bool) {
	w.asked++
	return w.stubWalk.Admits(at, kind)
}

// composedNodes returns the IDs reg holds in the composed namespace a fold
// mints in.
func composedNodes(reg ir.TypeRegistry) []string {
	var out []string
	for id := range reg {
		if strings.HasPrefix(string(id), "type/composed/") {
			out = append(out, string(id))
		}
	}
	return out
}

// TestSettleCompositionCycle_EachStepMintsAWorkingValue pins a ring past the
// bound of one fold whose first steps meet two enums apart, as cyc3enum writes
// them: each step's enum is a working value, so the walk registers one node,
// the last step's, at the least member's key, every model takes it, holding
// the values all three meet to, and nothing is reported, whether the Merger
// reads the run's readings of its chains or none.
func TestSettleCompositionCycle_EachStepMintsAWorkingValue(t *testing.T) {
	t.Parallel()
	for _, runReadings := range []bool{true, false} {
		reg := cycleRegistry()
		enum := func(id ir.TypeID, values ...string) ir.TypeID {
			members := make([]ir.EnumMember, len(values))
			for i, value := range values {
				members[i] = ir.EnumMember{Value: stringValue(value)}
			}
			reg[id] = &ir.Enum{ID: id, ValueType: ir.PrimitiveString, Members: members}
			return id
		}
		members := cycleOf(reg, pastTheBound(
			cycleMember{name: "A", next: "B", target: enum("type/enum/A", "a", "b", "c", "d")},
			cycleMember{name: "B", next: "C", target: enum("type/enum/B", "b", "c", "d", "e")},
			cycleMember{name: "C", next: "A", target: enum("type/enum/C", "c", "d", "e", "f")})...)
		stubbed, _ := stubMerger(reg)
		if !runReadings {
			stubbed.AliasChainIndex, stubbed.AliasChainReadings = nil, nil
		}

		diags, _ := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		assert.Empty(t, diags, "run's readings %t", runReadings)
		assert.Equal(t, 1, stubbed.walk.minted, "run's readings %t: the last step's node alone is registered", runReadings)
		minted := composedAt("/A/allOf/properties/id")
		assert.Equal(t, []string{string(minted)}, composedNodes(reg), "run's readings %t", runReadings)
		for _, id := range []ir.TypeID{"type/A", "type/B", "type/C"} {
			assert.Equal(t, minted, idOf(t, reg, id).Type.Target, "run's readings %t: %s", runReadings, id)
		}
		enumNode, ok := reg[minted].(*ir.Enum)
		require.True(t, ok, "run's readings %t: %s is an enum", runReadings, minted)
		values := make([]string, 0, len(enumNode.Members))
		for _, member := range enumNode.Members {
			values = append(values, member.Value.String)
		}
		assert.Equal(t, []string{"c", "d"}, values, "run's readings %t", runReadings)
	}
}

// closingRangeCycle builds a ring of n models in reg, each declaring id as an
// alias of integer, those at an even place raising a minimum to it and the
// rest lowering a maximum to 10n less it, so no step's two types hold one
// another and each step of the cycle's fold mints their meet.
func closingRangeCycle(reg ir.TypeRegistry, n int) []*ModelPropertyDeclarations {
	return closingRangeCycleOver(reg, n, 0)
}

// closingRangeCycleOver is closingRangeCycle with each member's alias over
// the far end of one chain of links aliases over integer, which each step's
// meet reads.
func closingRangeCycleOver(reg ir.TypeRegistry, n, links int) []*ModelPropertyDeclarations {
	base := ir.TypeID("type/primitive/integer")
	for i := range links {
		link := ir.TypeID(fmt.Sprintf("type/link/%d", i))
		reg[link], base = &ir.Scalar{ID: link, Base: &ir.TypeRef{Target: base}}, link
	}
	members := make([]cycleMember, n)
	for i := range members {
		alias := ir.TypeID(fmt.Sprintf("type/bound/%d", i))
		bounds := &ir.Constraints{Max: new(ir.BigVal(fmt.Sprint(10*n - i)))}
		if i%2 == 0 {
			bounds = &ir.Constraints{Min: new(ir.BigVal(fmt.Sprint(i)))}
		}
		reg[alias] = &ir.Scalar{ID: alias, Base: &ir.TypeRef{Target: base}, Constraints: bounds}
		members[i] = cycleMember{name: fmt.Sprintf("C%04d", i), next: fmt.Sprintf("C%04d", (i+1)%n), target: alias}
	}
	return cycleOf(reg, members...)
}

// TestSettleCompositionCycle_ALongCycleMintingAtEachStepGrowsLinearly pins
// the cost of a cycle every step of whose fold mints: at 250, 500 and 1,000
// models, what the folds ask of the walk and read of the registry grows
// linearly, the walk registers one node, and every model takes it.
func TestSettleCompositionCycle_ALongCycleMintingAtEachStepGrowsLinearly(t *testing.T) {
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
		stubbed.Walk = walk

		diags, _ := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		require.Empty(t, diags, "%d models", n)
		minted := composedAt("/C0000/allOf/properties/id")
		require.Equal(t, []string{string(minted)}, composedNodes(reg), "%d models", n)
		require.Equal(t, 1, stubbed.walk.minted, "%d models", n)
		node, ok := reg[minted].(*ir.Scalar)
		require.True(t, ok, "%d models: %s is a scalar", n, minted)
		want := &ir.Constraints{Min: new(ir.BigVal(fmt.Sprint(n - 2))), Max: new(ir.BigVal(fmt.Sprint(9*n + 1)))}
		assert.True(t, sameBounds(want, node.Constraints), "%d models: %+v", n, node.Constraints)
		for _, member := range members {
			require.Equal(t, minted, idOf(t, reg, member.m.ID).Type.Target, "%d models: %s", n, member.m.ID)
		}
		counts[i] = walk.asked + reads
	}
	assertMarginalGrowth(t, counts, "what a minting cycle of 250, 500 and 1,000 models asks and reads")
}

// TestSettleCompositionCycle_ALongCycleOverALongChainGrowsLinearly pins the
// steps of a cycle's fold reading the run's readings of a registered chain:
// 250, 500 and 1,000 models whose aliases sit at the far end of a chain as
// long, each step meeting two of them, read the registry in lookups growing
// linearly in both, the chain read once for the run rather than at each
// step's every question.
func TestSettleCompositionCycle_ALongCycleOverALongChainGrowsLinearly(t *testing.T) {
	t.Parallel()
	var counts [3]int
	for i, n := range []int{250, 500, 1000} {
		reg := cycleRegistry()
		members := closingRangeCycleOver(reg, n, n)
		reads := 0
		stubbed, _ := stubMergerOver(reg, func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, ok := reg[id]
			return typeDef, ok
		})

		diags, _ := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		require.Empty(t, diags, "%d models", n)
		minted := composedAt("/C0000/allOf/properties/id")
		node, ok := reg[minted].(*ir.Scalar)
		require.True(t, ok, "%d models: %s is a scalar", n, minted)
		require.NotNil(t, node.Base, "%d models", n)
		assert.Equal(t, ir.TypeID(fmt.Sprintf("type/link/%d", n-1)), node.Base.Target, "%d models: an alias of the chain's far end", n)
		want := &ir.Constraints{Min: new(ir.BigVal(fmt.Sprint(n - 2))), Max: new(ir.BigVal(fmt.Sprint(9*n + 1)))}
		assert.True(t, sameBounds(want, node.Constraints), "%d models: %+v", n, node.Constraints)
		counts[i] = reads
	}
	assertMarginalGrowth(t, counts, "lookups of a minting cycle of 250, 500 and 1,000 models over a chain as long")
}

// TestStagedMints_ReadsAStagedNodesCompositionFromItsOwnEdges pins what a step
// of a cycle's fold asks of whether one type composes another: a staged model
// reads its own edges, each staged part in turn, once even where they compose
// one another, and asks the walk of a registered part, as the walk reads a
// node a fold minted; a type no step staged is the walk's alone.
func TestStagedMints_ReadsAStagedNodesCompositionFromItsOwnEdges(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{
		"type/R": &ir.Model{ID: "type/R", Base: &ir.TypeRef{Target: "type/X"}},
		"type/X": &ir.Model{ID: "type/X"},
		"type/T": &ir.Model{ID: "type/T"},
	}
	staged := &stagedMints{FieldDeclarationContext: &stubWalk{reg: reg}, registered: stubResolve(reg), nodes: map[ir.TypeID]stagedMint{
		"type/First":  {node: &ir.Model{ID: "type/First", Base: &ir.TypeRef{Target: "type/Second"}, Mixins: []ir.TypeRef{{Target: "type/R"}}}},
		"type/Second": {node: &ir.Model{ID: "type/Second", Base: &ir.TypeRef{Target: "type/T"}, Mixins: []ir.TypeRef{{Target: "type/First"}}}},
	}}

	for _, tc := range []struct {
		id, target ir.TypeID
		want       bool
	}{
		{"type/First", "type/Second", true},
		{"type/First", "type/T", true},
		{"type/First", "type/X", true},
		{"type/First", "type/Y", false},
		{"type/R", "type/X", true},
		{"type/R", "type/First", false},
	} {
		assert.Equal(t, tc.want, staged.IsComposedOf(tc.id, tc.target), "%s of %s", tc.id, tc.target)
	}
	held, ok := staged.lookup("type/Second")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/Second"), held.Common().ID, "a staged node is read before the registry")
	held, ok = staged.lookup("type/T")
	require.True(t, ok)
	assert.Same(t, reg["type/T"], held, "a node no step staged is the registry's")
}

// misplacingWalk registers a node under another ID than it stages it at.
type misplacingWalk struct {
	*stubWalk
}

func (w misplacingWalk) Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID {
	return w.stubWalk.Mint(pointer+"/elsewhere", node, brought, assembled)
}

// TestSettleCompositionCycle_ANodeRegisteredApartFromItsStageIsAnError pins
// the check on the commit of a chain of folds: a walk registering the last
// step's node under another ID than it staged it at, which would leave every
// member naming a node the registry lacks, is an internal error at the key.
func TestSettleCompositionCycle_ANodeRegisteredApartFromItsStageIsAnError(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	members := closingRangeCycle(reg, maxFoldDeclarations+1)
	stubbed, _ := stubMerger(reg)
	stubbed.Walk = misplacingWalk{stubWalk: stubbed.walk}

	diags, _ := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

	require.Len(t, diags, 1)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, jsontext.Pointer("/C0000/allOf/properties/id"), diags[0].Provenance.Pointer)
	assert.Contains(t, diags[0].Message, string(composedAt("/C0000/allOf/properties/id")))
}

// modelRing builds a ring of the named models in reg, in the order given,
// each declaring id as a model of a member of its own, named for it, past the
// bound of one fold (pastTheBound).
func modelRing(reg ir.TypeRegistry, names ...string) []*ModelPropertyDeclarations {
	members := make([]cycleMember, len(names))
	for i, name := range names {
		id := ir.TypeID("type/m/" + name)
		reg[id] = &ir.Model{ID: id, Properties: []ir.Property{declared(name, "type/primitive/string", "/m/"+name+"/properties/"+name)}}
		members[i] = cycleMember{name: name, next: names[(i+1)%len(names)], target: id}
	}
	return cycleOf(reg, pastTheBound(members...)...)
}

// TestSettleCompositionCycle_ARingOfModelsComposesEveryDeclaration pins a
// ring past the bound of one fold each member of which redeclares id as a
// model of its own: a later step
// composing an earlier step's model takes its parts in its place, so the
// ring's one model composes every member's model, in the order they are
// written and each once, whatever order the members are handed in, and
// nothing is reported.
func TestSettleCompositionCycle_ARingOfModelsComposesEveryDeclaration(t *testing.T) {
	t.Parallel()
	for name, names := range map[string][]string{
		"three": {"A", "B", "C"}, "three rotated": {"C", "A", "B"}, "four": {"D", "B", "A", "C"},
	} {
		reg := cycleRegistry()
		members := modelRing(reg, names...)
		stubbed, _ := stubMerger(reg)

		diags, _ := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

		assert.Empty(t, diags, name)
		assert.Equal(t, 1, stubbed.walk.minted, "%s: the last step's model alone is registered", name)
		minted := composedAt("/A/allOf/properties/id")
		model, ok := reg[minted].(*ir.Model)
		require.True(t, ok, "%s: %s is a model", name, minted)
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

// TestStagedMints_ANodeHoldingTheOneItReplacesIsAnError pins the guard on a
// step's working value: a node staged at an ID whose earlier node it holds as
// a part loses that node, which no other ID can hold, so the commit reports
// an internal error at it rather than writing a model composing itself.
func TestStagedMints_ANodeHoldingTheOneItReplacesIsAnError(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	stubbed, _ := stubMerger(reg)
	staged := &stagedMints{FieldDeclarationContext: stubbed.walk, nodes: map[ir.TypeID]stagedMint{}, registered: stubResolve(reg),
		heldAsPart: map[ir.TypeID]bool{}, registeredAt: map[ir.TypeID]bool{}, parts: map[ir.TypeID][]composedPart{}}
	first := staged.Mint("/A/allOf/properties/id", &ir.Model{Mixins: []ir.TypeRef{{Target: "type/primitive/string"}}}, nil, nil)
	second := staged.Mint("/A/allOf/properties/id", &ir.Model{Mixins: []ir.TypeRef{{Target: first}}}, nil, nil)
	require.Equal(t, first, second)

	diags := staged.commit(stubbed.Merger, ir.Property{WireName: "id", Type: ir.TypeRef{Target: second}})

	require.Len(t, diags, 1)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "holds as a part the node an earlier step staged at "+string(first))
}

// TestSettleCompositionCycle_ARingKeepsWhatItsChainLosesVerbatim pins a ring
// past the bound of one fold redeclaring id as a string, an integer and a
// boolean: the chain's first fold keeps A's declaration, and the second,
// losing what the first folded, keeps B's, as a flat fold keeps each it loses,
// every member holding both.
func TestSettleCompositionCycle_ARingKeepsWhatItsChainLosesVerbatim(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	reg["type/primitive/bool"] = &ir.Primitive{ID: "type/primitive/bool", PrimitiveKind: ir.PrimitiveBool}
	members := cycleOf(reg, pastTheBound(
		cycleMember{name: "A", next: "B", target: "type/primitive/string"},
		cycleMember{name: "B", next: "C", target: "type/primitive/integer"},
		cycleMember{name: "C", next: "A", target: "type/primitive/bool"})...)

	diags, _ := settleCycle(reg, members)

	require.Len(t, diags, 2)
	for _, diagnostic := range diags {
		assert.Contains(t, diagnostic.Message, "and the second is kept verbatim under Unmodeled")
	}
	for _, id := range []ir.TypeID{"type/A", "type/B", "type/C"} {
		property := idOf(t, reg, id)
		assert.Equal(t, ir.TypeID("type/primitive/bool"), property.Type.Target, "%s", id)
		var kept []string
		for _, entry := range property.Unmodeled {
			kept = append(kept, string(entry.Provenance.Pointer))
		}
		slices.Sort(kept)
		assert.Equal(t, []string{"/A/properties/id", "/B/properties/id"}, kept, "%s", id)
	}
}

// TestRegistry_ReadsAStagedStartThroughTheStagedLookup pins the kind a step
// of a cycle's fold reads of a type it staged: a staged enum's value type, and
// a staged alias's chain walked to its first registered type, whose walk the
// run's readings answer, the staged alias's encoding read as a registered
// alias's is, so the two read alike; a staged scalar with no base, or naming
// itself, ends in no kind.
func TestRegistry_ReadsAStagedStartThroughTheStagedLookup(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	reg["type/link"] = &ir.Scalar{ID: "type/link", Base: &ir.TypeRef{Target: "type/primitive/integer"}}
	encoded := &ir.Encoding{Name: "int-text", WireType: &ir.TypeRef{Target: "type/primitive/string"}}
	reg["type/registered"] = &ir.Scalar{ID: "type/registered", Base: &ir.TypeRef{Target: "type/link"}, Encoding: encoded}
	stubbed, _ := stubMerger(reg)
	staged := &stagedMints{FieldDeclarationContext: stubbed.walk, registered: stubResolve(reg), nodes: map[ir.TypeID]stagedMint{
		"type/staged/enum":  {node: &ir.Enum{ID: "type/staged/enum", ValueType: ir.PrimitiveString}},
		"type/staged/alias": {node: &ir.Scalar{ID: "type/staged/alias", Base: &ir.TypeRef{Target: "type/link"}, Encoding: encoded}},
		"type/staged/bare":  {node: &ir.Scalar{ID: "type/staged/bare"}},
		"type/staged/loop":  {node: &ir.Scalar{ID: "type/staged/loop", Base: &ir.TypeRef{Target: "type/staged/loop"}}},
	}}
	step := stubbed.Merger
	step.staged = staged
	registryValue := step.registry()

	kind, ok := registryValue.kindOf(ir.TypeRef{Target: "type/staged/enum"})
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveString, kind.primitive)
	stagedKind, ok := registryValue.kindOf(ir.TypeRef{Target: "type/staged/alias"})
	require.True(t, ok)
	registeredKind, ok := registryValue.kindOf(ir.TypeRef{Target: "type/registered"})
	require.True(t, ok)
	assert.Equal(t, registeredKind, stagedKind, "a staged alias reads as its registered twin")
	for _, id := range []ir.TypeID{"type/staged/bare", "type/staged/loop"} {
		_, ok = registryValue.kindOf(ir.TypeRef{Target: id})
		assert.False(t, ok, "%s ends in no kind", id)
	}
}

// TestStagedMints_AStagedIDTheRegistryHoldsIsAnError pins the assertion the
// run's readings rest on in a cycle's steps: no registered chain passes
// through a staged type, so a step staging a node at an ID the registry holds
// is an internal error at the commit.
func TestStagedMints_AStagedIDTheRegistryHoldsIsAnError(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	stubbed, _ := stubMerger(reg)
	id := composedAt("/A/allOf/properties/id")
	reg[id] = &ir.Enum{ID: id}
	staged := &stagedMints{FieldDeclarationContext: stubbed.walk, nodes: map[ir.TypeID]stagedMint{}, registered: stubResolve(reg),
		heldAsPart: map[ir.TypeID]bool{}, registeredAt: map[ir.TypeID]bool{}, parts: map[ir.TypeID][]composedPart{}}
	minted := staged.Mint("/A/allOf/properties/id", &ir.Enum{ValueType: ir.PrimitiveString}, nil, nil)
	require.Equal(t, id, minted)

	diags := staged.commit(stubbed.Merger, ir.Property{WireName: "id", Type: ir.TypeRef{Target: minted}})

	require.Len(t, diags, 1)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Contains(t, diags[0].Message, "which the registry holds")
}

// TestWrittenParts_OrdersAsWrittenAndTakesEachOnce pins the parts a model a
// cycle's fold composes takes in a staged model's place: ordered as their
// declarations are written whatever order they arrive in, a part reached twice
// once, where first written.
func TestWrittenParts_OrdersAsWrittenAndTakesEachOnce(t *testing.T) {
	t.Parallel()
	part := func(target ir.TypeID, at jsontext.Pointer) composedPart {
		return composedPart{target: target, place: ptrAt(at), brought: at}
	}
	got := writtenParts([]composedPart{
		part("type/C", "/C/properties/id"), part("type/A", "/A/properties/id"), part("type/B", "/B/properties/id"),
		part("type/A", "/D/properties/id"),
	})

	targets := make([]ir.TypeID, len(got))
	for i, part := range got {
		targets[i] = part.target
	}
	assert.Equal(t, []ir.TypeID{"type/A", "type/B", "type/C"}, targets)
	assert.Equal(t, jsontext.Pointer("/A/properties/id"), got[0].brought, "the first written of a part reached twice")
}

// TestStagedMints_ARestagedIDForgetsItsParts pins what a step composing a
// staged model takes in its place: the parts the model staged at that ID now
// composes, none where a later step staged another node there.
func TestStagedMints_ARestagedIDForgetsItsParts(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	stubbed, _ := stubMerger(reg)
	staged := &stagedMints{FieldDeclarationContext: stubbed.walk, nodes: map[ir.TypeID]stagedMint{}, registered: stubResolve(reg),
		heldAsPart: map[ir.TypeID]bool{}, registeredAt: map[ir.TypeID]bool{}, parts: map[ir.TypeID][]composedPart{}}
	id := staged.Mint("/A/allOf/properties/id", &ir.Model{Mixins: []ir.TypeRef{{Target: "type/m/A"}}}, nil, nil)
	staged.holdParts(id, []composedPart{{target: "type/m/A"}})
	held, ok := staged.partsOf(id)
	require.True(t, ok)
	require.Len(t, held, 1)

	staged.Mint("/A/allOf/properties/id", &ir.Enum{ValueType: ir.PrimitiveString}, nil, nil)

	_, ok = staged.partsOf(id)
	assert.False(t, ok, "the enum staged since composes nothing")
}

// TestSettleCompositionCycle_ANodeNoLaterFoldKeepsIsNeverRegistered pins the
// commit of a chain of folds: a ring past the bound of one fold meeting two
// enums, whose node the first step stages, then an integer no value of which
// they hold, which the last step keeps, registers no node, as nothing the
// member reaches was staged.
func TestSettleCompositionCycle_ANodeNoLaterFoldKeepsIsNeverRegistered(t *testing.T) {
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
	members := cycleOf(reg, pastTheBound(
		cycleMember{name: "A", next: "B", target: enum("type/enum/A", "a", "b", "c")},
		cycleMember{name: "B", next: "C", target: enum("type/enum/B", "b", "c", "d")},
		cycleMember{name: "C", next: "A", target: "type/primitive/integer"})...)
	stubbed, _ := stubMerger(reg)

	SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})

	assert.Equal(t, ir.TypeID("type/primitive/integer"), idOf(t, reg, "type/A").Type.Target)
	assert.Empty(t, composedNodes(reg), "the enum the first step staged is registered nowhere")
	assert.Zero(t, stubbed.walk.minted)
}

// TestSettleCompositionCycle_APartBringingAMembersDeclarationIsAnError pins
// the component's boundary: a part outside it composes no member, since one
// that did would be in it, so a part's table naming a member's own
// declaration is an internal error, and that declaration is not brought again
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

	diags, _ := SettleCompositionCycle(members, stubbed.Merger, tables, map[string]bool{"id": true})

	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Equal(t, jsontext.Pointer("/A/allOf/1"), diags[0].Provenance.Pointer)
	assert.Contains(t, diags[0].Message, `brings "id" as type/B declares it`)
}

// TestSettleCompositionCycle_ATableNamesOnlySharedNames pins the tables a
// cycle settles: a name one member alone declares stands in every member's
// table only where another model declares it too, as a member's own names
// stand only where shared.
func TestSettleCompositionCycle_ATableNamesOnlySharedNames(t *testing.T) {
	t.Parallel()
	for _, shared := range []bool{true, false} {
		reg := cycleRegistry()
		members := cycleOf(reg,
			cycleMember{name: "A", next: "B", target: "type/primitive/string"},
			cycleMember{name: "B", next: "A", target: "type/primitive/string"})
		members[0].MergeProperty(declared("solo", "type/primitive/string", "/A/properties/solo"), written(`{"own":true}`), "")
		stubbed, _ := stubMerger(reg)

		_, tables := SettleCompositionCycle(members, stubbed.Merger, map[ir.TypeID]RedeclaredWireNameTable{},
			map[string]bool{"id": true, "solo": shared})

		_, named := tables["type/B"]["solo"]
		assert.Equal(t, shared, named, "solo shared %t", shared)
	}
}
