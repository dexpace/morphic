// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// TestView_ReadsEveryEndThroughOneCombination pins the view's three readings of
// a chain whose aliases one combination reads: a stop no alias names reads as
// none, so the chain is read to its end; two aliases whose patterns no one
// value states leave the alias representing itself; and an alias over an opaque
// scalar, which names no kind, reads as that scalar holding the bounds both
// say.
func TestView_ReadsEveryEndThroughOneCombination(t *testing.T) {
	t.Parallel()
	reg := viewRegistry()
	reg["type/L-pattern-a"] = &ir.Scalar{ID: "type/L-pattern-a", Base: &ir.TypeRef{Target: "type/L"}, Constraints: &ir.Constraints{Pattern: "^a"}}
	reg["type/L-pattern-b"] = &ir.Scalar{ID: "type/L-pattern-b", Base: &ir.TypeRef{Target: "type/L-pattern-a"}, Constraints: &ir.Constraints{Pattern: "^b"}}
	reg["type/O"] = &ir.Scalar{ID: "type/O", Constraints: &ir.Constraints{MaxLength: new(int64(3))}}
	reg["type/O-min"] = &ir.Scalar{ID: "type/O-min", Base: &ir.TypeRef{Target: "type/O"}, Constraints: &ir.Constraints{MinLength: new(int64(1))}}
	registry := testRegistryReader(stubResolve(reg), nil)

	list := openapitest.RequireKind[*ir.List](t, registry.view(reg["type/L-max-docs"], "type/E"),
		"a stop the chain does not name reads as no stop")
	assert.Equal(t, &ir.Constraints{MinItems: new(int64(2)), MaxItems: new(int64(3))}, list.Constraints)
	assert.Same(t, reg["type/L-pattern-b"], registry.view(reg["type/L-pattern-b"], ""), "patterns no one value states")
	opaque := openapitest.RequireKind[*ir.Scalar](t, registry.view(reg["type/O-min"], ""),
		"an alias of an opaque scalar reads as the scalar")
	assert.Equal(t, ir.TypeID("type/O"), opaque.ID)
	assert.Nil(t, opaque.Base, "which names no kind")
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(3))}, opaque.Constraints)
}

// TestBoundsBeside_ReadsEveryAliasOfTheChain pins where a union read through
// aliases holds bounds of its own applying to a kind: on the union, on the
// alias judged, or on an alias further down, nowhere for a chain of aliases
// saying none, and nowhere for one whose bounds bind another kind.
func TestBoundsBeside_ReadsEveryAliasOfTheChain(t *testing.T) {
	t.Parallel()
	maxItems := &ir.Constraints{MaxItems: new(int64(3))}
	reg := ir.TypeRegistry{
		"type/U":          &ir.Union{ID: "type/U"},
		"type/UB":         &ir.Union{ID: "type/UB", Constraints: maxItems},
		"type/UU":         &ir.Union{ID: "type/UU", Constraints: &ir.Constraints{UniqueItems: true}},
		"type/U-max":      &ir.Scalar{ID: "type/U-max", Base: &ir.TypeRef{Target: "type/U"}, Constraints: maxItems},
		"type/U-bare":     &ir.Scalar{ID: "type/U-bare", Base: &ir.TypeRef{Target: "type/U"}},
		"type/U-over-max": &ir.Scalar{ID: "type/U-over-max", Base: &ir.TypeRef{Target: "type/U-max"}},
		"type/UB-bare":    &ir.Scalar{ID: "type/UB-bare", Base: &ir.TypeRef{Target: "type/UB"}},
	}
	stubbed, _ := stubMerger(reg)
	for id, want := range map[ir.TypeID]bool{
		"type/U": false, "type/UB": true, "type/UU": true, "type/U-max": true, "type/U-bare": false, "type/U-over-max": true,
		"type/UB-bare": true,
	} {
		assert.Equal(t, want, boundsBeside(stubbed.registryReader(), reg[id], typeformat.InstanceArray), "%s against an array", id)
		assert.False(t, boundsBeside(stubbed.registryReader(), reg[id], typeformat.InstanceString|typeformat.InstanceInteger),
			"%s against text or an integer", id)
	}
}

// TestAgainstOtherInstance_ReadsAChainOnceAKind pins the structure judgment
// through an alias: the run's memos and a judgment naming none answer alike, a
// second judgment of one kind reads the chain's answers already settled, and an
// alias whose source admits no string leaves the structure disjoint from one.
func TestAgainstOtherInstance_ReadsAChainOnceAKind(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{
		"type/obj":   &ir.Model{ID: "type/obj", Provenance: ptrAt("/untyped/obj")},
		"type/alias": &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/obj"}, Provenance: ptrAt("/untyped/alias")},
		"type/typed": &ir.Scalar{ID: "type/typed", Base: &ir.TypeRef{Target: "type/obj"}, Provenance: ptrAt("/typed")},
	}
	stubbed, _ := stubMerger(reg)
	withMemos := stubbed.judgeAt(nil, nil)
	for name, judgment := range map[string]typeComparator{"the run's memos": withMemos, "memos of its own": judge(stubbed)} {
		for range 2 {
			assert.Equal(t, relSecondNarrower, judgment.againstOtherInstance(reg["type/alias"], nil, 1, InstanceString, true), name)
		}
		assert.Equal(t, relDisjoint, judgment.againstOtherInstance(reg["type/typed"], nil, 1, InstanceString, true), name)
	}
}

// TestSettleCompositionCycle_ReadsWhatPartsOutsideItBring pins what a cycle's
// members read beyond their own declarations, A composing B and O1, B composing
// A and O2: a name a member declares and a part brings folds across both, the
// member declaring it keeping its own identity and the other taking one in the
// composed namespace, required where it requires the name; a name only parts
// bring apart folds once, reported once; and a name one declaration gives,
// carried or a member's own, is in every member's table.
func TestSettleCompositionCycle_ReadsWhatPartsOutsideItBring(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	model := func(id ir.TypeID, at string, properties ...ir.Property) *ir.Model {
		reg[id] = &ir.Model{ID: id, Provenance: ptrAt(jsontext.Pointer(at)), Properties: properties}
		return reg[id].(*ir.Model)
	}
	o1 := model("type/O1", "/O1", declared("id", "type/primitive/string", "/O1/properties/id"),
		declared("tag", "type/primitive/string", "/O1/properties/tag"))
	o2 := model("type/O2", "/O2", declared("tag", "type/primitive/integer", "/O2/properties/tag"),
		declared("note", "type/primitive/string", "/O2/properties/note"))
	a, b := model("type/A", "/A"), model("type/B", "/B")
	a.Base, a.Mixins = &ir.TypeRef{Target: b.ID}, []ir.TypeRef{{Target: o1.ID}}
	b.Base, b.Mixins, b.RequiredProperties = &ir.TypeRef{Target: a.ID}, []ir.TypeRef{{Target: o2.ID}}, []string{"id"}
	aFields, bFields := NewModelPropertyDeclarations(a), NewModelPropertyDeclarations(b)
	aFields.Compose(b.ID, "/A/allOf/0")
	aFields.Compose(o1.ID, "/A/allOf/1")
	aFields.MergeProperty(declared("id", "type/primitive/string", "/A/properties/id"), written(`{"own":true}`), "")
	bFields.Compose(a.ID, "/B/allOf/0")
	bFields.Compose(o2.ID, "/B/allOf/1")
	bFields.MergeProperty(declared("solo", "type/primitive/string", "/B/properties/solo"), written(`{"own":true}`), "")
	tables := map[ir.TypeID]RedeclaredWireNameTable{}
	for _, part := range []*ir.Model{o1, o2} {
		tables[part.ID] = RedeclaredWireNameTable{}
		for i := range part.Properties {
			tables[part.ID][part.Properties[i].WireName] = DeclaredAt(ir.PropertyDecl{Owner: part.ID, Property: &part.Properties[i]})
		}
	}
	stubbed, _ := stubMerger(reg)

	diags, settled := ReconcileCompositionCycle(context.Background(), []*ModelPropertyDeclarations{bFields, aFields}, stubbed.Merger, tables,
		map[string]bool{"id": true, "tag": true, "note": true, "solo": true})

	assert.Equal(t, ir.PropertyID("property/A/properties/id"), idOf(t, reg, a.ID).ID, "A keeps its own declaration's identity")
	bID := idOf(t, reg, b.ID)
	assert.Equal(t, mintedProperty("/B/allOf/properties/id"), bID.ID, "B, declaring none, takes one in the composed namespace")
	assert.True(t, bID.Required, "required, as B requires it")
	assert.Empty(t, b.RequiredProperties, "which the name leaves")
	require.Len(t, diags, 1, "%+v", diags)
	assert.ElementsMatch(t, []string{string(mintedProperty("/A/allOf/properties/tag")), string(mintedProperty("/B/allOf/properties/tag"))},
		decidedBy(diags[0]), "the parts' tags fold once, deciding each member's")
	for _, member := range []ir.TypeID{a.ID, b.ID} {
		assert.Equal(t, o2.ID, settled[member]["note"].Owner, "%s: a name one part brings", member)
		assert.Equal(t, b.ID, settled[member]["solo"].Owner, "%s: a name one member declares", member)
	}
}

// TestSettleCompositionCycle_FoldsInTheOrderTheDeclarationsAreWritten pins the
// chain's order where the members' IDs and places disagree: A, written at /Z,
// and B, written at /Y, redeclare id apart, so B's integer is written first and
// A's string last, and both take the string, whichever ID sorts first.
func TestSettleCompositionCycle_FoldsInTheOrderTheDeclarationsAreWritten(t *testing.T) {
	t.Parallel()
	reg := cycleRegistry()
	member := func(id ir.TypeID, at string, next ir.TypeID, target ir.TypeID) *ModelPropertyDeclarations {
		model := &ir.Model{ID: id, Base: &ir.TypeRef{Target: next}, Provenance: ptrAt(jsontext.Pointer(at))}
		reg[id] = model
		fields := NewModelPropertyDeclarations(model)
		fields.Compose(next, jsontext.Pointer(at+"/allOf/0"))
		fields.MergeProperty(declared("id", target, at+"/properties/id"), written(`{"own":true}`), "")
		return fields
	}
	a := member("type/A", "/Z", "type/B", "type/primitive/string")
	b := member("type/B", "/Y", "type/A", "type/primitive/integer")

	settleCycle(reg, []*ModelPropertyDeclarations{a, b})

	for _, id := range []ir.TypeID{"type/A", "type/B"} {
		assert.Equal(t, ir.TypeID("type/primitive/string"), idOf(t, reg, id).Type.Target, "%s takes the one written last", id)
	}
}

// TestAgainstOtherInstance_ReadsAModelEndAsItIsWhenAsked pins what the
// run's memos hold of a model a chain ends on: nothing a settlement may
// rewrite. After a first judgment through the alias, a settlement keeping an
// entry on the model leaves it saying more than a structure, and one moving
// its provenance under a site admitting no string leaves it disjoint; each
// later judgment sees it.
func TestAgainstOtherInstance_ReadsAModelEndAsItIsWhenAsked(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/obj", Provenance: ptrAt("/untyped/obj")}
	reg := ir.TypeRegistry{
		"type/obj":   model,
		"type/alias": &ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/obj"}, Provenance: ptrAt("/untyped/alias")},
	}
	stubbed, _ := stubMerger(reg)
	judgment := stubbed.judgeAt(nil, nil)
	assert.Equal(t, relSecondNarrower, judgment.againstOtherInstance(reg["type/alias"], nil, 1, InstanceString, true))

	model.Unmodeled = ir.Unmodeled{"x-kept": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`1`)}}
	assert.Equal(t, relOverlap, judgment.againstOtherInstance(reg["type/alias"], nil, 1, InstanceString, true), "an entry kept since")

	model.Provenance = ptrAt("/typed/obj")
	assert.Equal(t, relDisjoint, judgment.againstOtherInstance(reg["type/alias"], nil, 1, InstanceString, true), "a site moved since")
}

// TestAgainstOtherInstance_ReadsWhatAChainShows pins what a structure through
// an alias shares with another instance's type by what the chain shows: an
// alias admitting none of it below one admitting every one, or a chain ending
// on a literal, leaves the two disjoint; a structure admitting some, a chain
// naming a type the registry lacks, or one ending on a node no source read
// judges, shows nothing; and two structures of different instance types neither of which
// shows a shared value or none are undecided, while one showing either
// decides.
func TestAgainstOtherInstance_ReadsWhatAChainShows(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{
		"type/obj":              &ir.Model{ID: "type/obj", Provenance: ptrAt("/untyped/obj")},
		"type/some-obj":         &ir.Model{ID: "type/some-obj", Provenance: ptrAt("/some/obj")},
		"type/lit":              &ir.Literal{ID: "type/lit", Value: number("1")},
		"type/typed":            &ir.Scalar{ID: "type/typed", Base: &ir.TypeRef{Target: "type/obj"}, Provenance: ptrAt("/typed")},
		"type/outer":            &ir.Scalar{ID: "type/outer", Base: &ir.TypeRef{Target: "type/typed"}, Provenance: ptrAt("/untyped/outer")},
		"type/over-some":        &ir.Scalar{ID: "type/over-some", Base: &ir.TypeRef{Target: "type/some-obj"}, Provenance: ptrAt("/untyped/over-some")},
		"type/over-lit":         &ir.Scalar{ID: "type/over-lit", Base: &ir.TypeRef{Target: "type/lit"}, Provenance: ptrAt("/untyped/over-lit")},
		"type/over-absent":      &ir.Scalar{ID: "type/over-absent", Base: &ir.TypeRef{Target: "type/absent"}, Provenance: ptrAt("/untyped/over-absent")},
		"type/over-text":        &ir.Scalar{ID: "type/over-text", Base: &ir.TypeRef{Target: "type/primitive/string"}, Provenance: ptrAt("/untyped/over-text")},
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
	}
	stubbed, _ := stubMerger(reg)
	for alias, want := range map[ir.TypeID]relation{
		"type/outer":       relDisjoint,
		"type/over-some":   relUndecided,
		"type/over-lit":    relDisjoint,
		"type/over-absent": relUndecided,
		"type/over-text":   relUndecided,
	} {
		assert.Equal(t, want, stubbed.judgeAt(nil, nil).againstOtherInstance(reg[alias], nil, 1, InstanceString, true), alias)
	}
	assert.Equal(t, relUndecided, acrossInstances(relUndecided, relUndecided))
	assert.Equal(t, relDisjoint, acrossInstances(relDisjoint, relDisjoint))
	assert.Equal(t, relOverlap, acrossInstances(relUndecided, relSecondNarrower))
}

// TestKindOf_ReadsAnEnumEndAsItIsWhenAsked pins the kind walk's memo: it
// holds where a chain ends, and the enum it ends on is read when asked, so a
// value type set after a first walk is the one a later walk reads.
func TestKindOf_ReadsAnEnumEndAsItIsWhenAsked(t *testing.T) {
	t.Parallel()
	enum := &ir.Enum{ID: "type/E", ValueType: ir.PrimitiveString}
	reg := ir.TypeRegistry{
		"type/E":       enum,
		"type/E-alias": &ir.Scalar{ID: "type/E-alias", Base: &ir.TypeRef{Target: "type/E"}},
	}
	stubbed, _ := stubMerger(reg)
	registry := stubbed.registryReader()
	kind, ok := registry.kindOf(ir.TypeRef{Target: "type/E-alias"})
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveString, kind.primitive)

	enum.ValueType = ir.PrimitiveInteger
	kind, ok = registry.kindOf(ir.TypeRef{Target: "type/E-alias"})
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveInteger, kind.primitive, "the value type set since")
}
