// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// alikeEnum is an enum of a and b written at pointer, anonymous where hoisted
// inline, with a note of its own, which says nothing of its values.
func alikeEnum(id ir.TypeID, pointer jsontext.Pointer, anonymous bool, note string) *ir.Enum {
	return &ir.Enum{ID: id, Anonymous: anonymous, Provenance: ptrAt(pointer), Docs: ir.Docs{Description: note},
		ValueType: ir.PrimitiveString, Closed: true,
		Members: []ir.EnumMember{{ID: ir.EnumMemberID(id + "/a"), Value: stringValue("a")}, {ID: ir.EnumMemberID(id + "/b"), Value: stringValue("b")}}}
}

// TestAlikeClasses_NameTheLeastComponentOfEachClass pins the classes a run
// keeps: nodes alike join one class whatever their notes, its representative
// the component written first, or the node written first where the class
// holds no component, and a node alike to none, a primitive, a node a fold
// minted and a model composing another, which a settlement may yet change,
// stand for themselves.
func TestAlikeClasses_NameTheLeastComponentOfEachClass(t *testing.T) {
	t.Parallel()
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/openapi/C":        alikeEnum("type/openapi/C", "/components/schemas/C", false, "c"),
		"type/openapi/A":        alikeEnum("type/openapi/A", "/components/schemas/A", false, "a"),
		"type/openapi/B":        alikeEnum("type/openapi/B", "/components/schemas/B", false, ""),
		"type/anonymous/A/x":    alikeEnum("type/anonymous/A/x", "/components/schemas/A0/properties/x", true, ""),
		"type/anonymous/Z/y":    alikeEnum("type/anonymous/Z/y", "/components/schemas/Z/properties/y", true, ""),
		"type/composed/M/x":     alikeEnum("type/composed/M/x", "/components/schemas/M/allOf/properties/x", true, ""),
		"type/anonymous/T/a":    &ir.List{ID: "type/anonymous/T/a", Anonymous: true, Provenance: ptrAt("/T/a"), ElementType: primitiveRef(ir.PrimitiveString)},
		"type/anonymous/S/b":    &ir.List{ID: "type/anonymous/S/b", Anonymous: true, Provenance: ptrAt("/S/b"), ElementType: primitiveRef(ir.PrimitiveString)},
		"type/openapi/Lone":     &ir.List{ID: "type/openapi/Lone", Provenance: ptrAt("/components/schemas/Lone"), ElementType: primitiveRef(ir.PrimitiveInteger)},
		"type/openapi/Base":     &ir.Model{ID: "type/openapi/Base", Provenance: ptrAt("/components/schemas/Base")},
		"type/openapi/Sub":      &ir.Model{ID: "type/openapi/Sub", Provenance: ptrAt("/components/schemas/Sub"), Base: new(ref("type/openapi/Base"))},
		"type/openapi/Sub2":     &ir.Model{ID: "type/openapi/Sub2", Provenance: ptrAt("/components/schemas/Sub2"), Base: new(ref("type/openapi/Base"))},
	}
	reg["type/primitive/integer"] = &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger}
	stubbed, _ := stubMerger(reg)
	classes := NewAlikeClasses(stubbed.Merger)

	for id, want := range map[ir.TypeID]ir.TypeID{
		"type/openapi/A": "type/openapi/A", "type/openapi/B": "type/openapi/A", "type/openapi/C": "type/openapi/A",
		"type/anonymous/A/x": "type/openapi/A", "type/anonymous/Z/y": "type/openapi/A",
		"type/anonymous/T/a": "type/anonymous/S/b", "type/anonymous/S/b": "type/anonymous/S/b",
		"type/composed/M/x": "type/composed/M/x", "type/openapi/Lone": "type/openapi/Lone",
		"type/primitive/string": "type/primitive/string", "type/openapi/Sub": "type/openapi/Sub",
		"type/openapi/Unknown": "type/openapi/Unknown",
	} {
		assert.Equal(t, want, classes.Representative(id), "%s", id)
	}
	assert.Equal(t, ir.TypeID("type/openapi/B"), (*AlikeClasses)(nil).Representative("type/openapi/B"), "no classes name each node itself")
}

// TestAlikeClasses_JudgePastTheirBudgetNoFurther pins maxAlikeConfirmations'
// role: a bucket judged past its budget leaves the nodes it did not judge
// classes of their own.
func TestAlikeClasses_JudgePastTheirBudgetNoFurther(t *testing.T) {
	t.Parallel()
	reg := map[ir.TypeID]ir.TypeDef{}
	bucket := make([]ir.TypeID, 3)
	for i := range bucket {
		id := ir.TypeID(fmt.Sprintf("type/openapi/E%d", i))
		reg[id], bucket[i] = alikeEnum(id, jsontext.Pointer(fmt.Sprintf("/components/schemas/E%d", i)), false, ""), id
	}
	stubbed, _ := stubMerger(reg)
	picking := classPicking{g: stubbed.Merger, classOf: map[ir.TypeID]int{}}

	spent := picking.join(stubbed.judgeAt(nil, nil), bucket, 1)

	assert.Equal(t, 1, spent)
	assert.Equal(t, [][]ir.TypeID{{"type/openapi/E0", "type/openapi/E1"}}, picking.classes, "past the budget, E2 joins no class")
}

// TestAlikeClasses_BuildInStepsLinearInTheirNodes pins the cost of building
// the classes: a registry of n alike enums is judged n-1 times, each node
// joining the first class, never against every other node.
func TestAlikeClasses_BuildInStepsLinearInTheirNodes(t *testing.T) {
	t.Parallel()
	for _, n := range []int{100, 200, 400} {
		reg := map[ir.TypeID]ir.TypeDef{}
		for i := range n {
			id := ir.TypeID(fmt.Sprintf("type/openapi/E%04d", i))
			reg[id] = alikeEnum(id, jsontext.Pointer(fmt.Sprintf("/components/schemas/E%04d", i)), false, "")
		}
		stubbed, _ := stubMerger(reg)

		classes, judged := alikeClassesOf(stubbed.Merger)

		assert.Equal(t, n-1, judged, "at %d nodes", n)
		assert.Equal(t, ir.TypeID("type/openapi/E0000"), classes.Representative(ir.TypeID(fmt.Sprintf("type/openapi/E%04d", n-1))))
	}
}

// TestAlikeClasses_ReadEveryKindThroughTheClassesItNames pins the classes over
// every kind a node takes and what a key reads: literals, aliases, maps,
// tuples, unions and models alike join, a model naming a list picks, of two
// lists alike, the one naming its class's representative, two models naming
// one of them join, its class read as itself while it is picked, two copies
// an allOf's entries write pick by what they say, never by their entry, and a
// node naming one the registry does not hold, one no class takes or one nested
// past the key's depth keys as what names it alike.
func TestAlikeClasses_ReadEveryKindThroughTheClassesItNames(t *testing.T) {
	t.Parallel()
	text, integer := primitiveRef(ir.PrimitiveString), primitiveRef(ir.PrimitiveInteger)
	at := func(pointer string, anonymous bool) ir.TypeCommon {
		return ir.TypeCommon{Anonymous: anonymous, Provenance: ptrAt(jsontext.Pointer(pointer))}
	}
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string":  &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
	}
	add := func(id ir.TypeID, typeCommon ir.TypeCommon, td ir.TypeDef) {
		*td.Common() = typeCommon
		td.Common().ID = id
		reg[id] = td
	}
	for _, name := range []string{"1", "2"} {
		add(ir.TypeID("type/lit"+name), at("/lit"+name, false), &ir.Literal{Value: stringValue("a")})
		add(ir.TypeID("type/alias"+name), at("/alias"+name, false), &ir.Scalar{Base: &text})
		add(ir.TypeID("type/map"+name), at("/map"+name, false), &ir.MapT{Value: text})
		add(ir.TypeID("type/keyed"+name), at("/keyed"+name, false), &ir.MapT{Key: &text, Value: text})
		add(ir.TypeID("type/tuple"+name), at("/tuple"+name, false), &ir.Tuple{ElementTypes: []ir.TypeRef{text}, Rest: &integer})
		add(ir.TypeID("type/union"+name), at("/union"+name, false), &ir.Union{Variants: []ir.Variant{{Type: text}, {Type: integer}}})
		add(ir.TypeID("type/self"+name), at("/self"+name, false), &ir.Model{Properties: []ir.Property{{WireName: "s", Type: ir.TypeRef{Target: "type/self1"}}}})
		add(ir.TypeID("type/gone"+name), at("/gone"+name, false), &ir.List{ElementType: ir.TypeRef{Target: "type/none"}})
		add(ir.TypeID("type/composing"+name), at("/composing"+name, false), &ir.Model{Base: &text})
		add(ir.TypeID("type/ofComposing"+name), at("/ofComposing"+name, false),
			&ir.List{ElementType: ir.TypeRef{Target: "type/composing1"}})
		deep := text
		for level := range alikeKeyDepth + 2 {
			id := ir.TypeID(fmt.Sprintf("type/deep%s/%d", name, level))
			add(id, at(fmt.Sprintf("/deep%s/%d", name, level), true), &ir.List{ElementType: deep})
			deep = ir.TypeRef{Target: id}
		}
		add(ir.TypeID("type/anonymous/List"+name), at("/components/schemas/Owner"+name+"/properties/p", true), &ir.List{ElementType: text})
		add(ir.TypeID("type/owner"+name), at("/components/schemas/Owner"+name, false),
			&ir.Model{Properties: []ir.Property{{WireName: "p", Type: ir.TypeRef{Target: ir.TypeID("type/anonymous/List" + name)}}}})
	}
	add("type/a-comp", at("/components/schemas/Z", false), &ir.List{ElementType: text})
	for entry, note := range []string{"b", "a"} {
		id := ir.TypeID(fmt.Sprintf("type/copies/%d", entry))
		add(id, at(fmt.Sprintf("/components/schemas/T/allOf/%d/properties/p", entry), true),
			&ir.Enum{ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{Value: stringValue("x")}}})
		reg[id].Common().Docs.Description = note
	}
	stubbed, _ := stubMerger(reg)
	classes := NewAlikeClasses(stubbed.Merger)

	for id, want := range map[ir.TypeID]ir.TypeID{
		"type/lit2": "type/lit1", "type/alias2": "type/alias1", "type/map2": "type/map1", "type/keyed2": "type/keyed1",
		"type/tuple2": "type/tuple1", "type/union2": "type/union1", "type/self2": "type/self1",
		"type/gone2": "type/gone1", "type/ofComposing2": "type/ofComposing1", "type/owner2": "type/owner1",
		"type/anonymous/List1": "type/a-comp", "type/composing2": "type/composing2",
		"type/copies/0": "type/copies/1", "type/copies/1": "type/copies/1",
	} {
		assert.Equal(t, want, classes.Representative(id), "%s", id)
	}
}
