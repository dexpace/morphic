// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// hoisted returns node hoisted at the nth declaration declsOf gives.
func hoisted[T ir.TypeDef](count int, node T) T {
	common := node.Common()
	common.Anonymous, common.Provenance = true, ptrAt(declaredAt(count))
	return node
}

// TestFold_TwoUnionsAlikeIntersectTheirBoundsWhereTheirVariantsAreOne pins the
// union pair the fold intersects: untagged, of one exclusiveness, variants the
// same type in any order, each holding a bound the other lacks, intersect in a
// union holding both; a tagged one, or one whose variants differ, does not.
func TestFold_TwoUnionsAlikeIntersectTheirBoundsWhereTheirVariantsAreOne(t *testing.T) {
	t.Parallel()
	union := func(id ir.TypeID, count int, constraints *ir.Constraints, variants ...ir.PrimitiveKind) *ir.Union {
		node := &ir.Union{ID: id, Exclusive: true, Closed: true, Constraints: constraints}
		for _, kind := range variants {
			node.Variants = append(node.Variants, ir.Variant{Type: primitiveRef(kind)})
		}
		return hoisted(count, node)
	}
	minLength, maxLength := &ir.Constraints{MinLength: new(int64(2))}, &ir.Constraints{MaxLength: new(int64(8))}
	reg := narrowingRegistry()
	reg["type/u-min"] = union("type/u-min", 0, minLength, ir.PrimitiveString, ir.PrimitiveInteger)
	reg["type/u-max"] = union("type/u-max", 1, maxLength, ir.PrimitiveInteger, ir.PrimitiveString)
	reg["type/u-other"] = union("type/u-other", 1, maxLength, ir.PrimitiveBool, ir.PrimitiveString)
	tagged := union("type/u-tagged", 1, maxLength, ir.PrimitiveInteger, ir.PrimitiveString)
	tagged.WireTagged = true
	reg["type/u-tagged"] = tagged
	stubbed, recorded := stubMerger(reg)

	got := stubbed.fold(declsOf("type/u-min", "type/u-max"))

	intersected := openapitest.RequireKind[*ir.Union](t, reg[got.Type.Target], "the intersection is a union")
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(8))}, intersected.Constraints)
	assert.Empty(t, *recorded)
	for _, other := range []ir.TypeID{"type/u-other", "type/u-tagged"} {
		assert.NotEqual(t, relSame, judge(stubbed).relate(ref("type/u-min"), ref(other)), "%s is no copy", other)
	}
}

// TestTypeJudge_NullAloneIsJudgedByWhatTheOtherAdmits pins a declaration
// admitting null alone against another, in both orders: within one admitting
// null, disjoint from one refusing it, and unrelated where the checker cannot
// tell.
func TestTypeJudge_NullAloneIsJudgedByWhatTheOtherAdmits(t *testing.T) {
	t.Parallel()
	reg := narrowingRegistry()
	reg["type/null"] = &ir.Enum{ID: "type/null", ValueType: ir.PrimitiveAny, Closed: true}
	reg["type/opaque"] = &ir.Scalar{ID: "type/opaque"}
	stubbed, _ := stubMerger(reg)
	nullOnly := ir.TypeRef{Target: "type/null", Nullable: true}
	nullableText := ir.TypeRef{Target: primitiveRef(ir.PrimitiveString).Target, Nullable: true}
	for _, tc := range []struct {
		name  string
		other ir.TypeRef
		want  relation
	}{
		{"a string admitting null", nullableText, relFirstNarrower},
		{"a string refusing it", primitiveRef(ir.PrimitiveString), relDisjoint},
		{"a type the reader cannot read", ref("type/opaque"), relUnrelated},
	} {
		assert.Equal(t, tc.want, judge(stubbed).relate(nullOnly, tc.other), tc.name)
		assert.Equal(t, tc.want.flipped(), judge(stubbed).relate(tc.other, nullOnly), "%s, swapped", tc.name)
	}
}

// TestFold_ValueSetsSharingNullAloneIntersectAtNull pins two enums sharing no
// member, both admitting null: they intersect in a closed enum of no member behind a
// nullable reference, keeping the set each declaration the model holds alone
// gives verbatim, with one info each, and one another model brings not at all;
// a source that will not render is reported. Two kinds sharing no value but
// null stay disjoint.
func TestFold_ValueSetsSharingNullAloneIntersectAtNull(t *testing.T) {
	t.Parallel()
	enum := func(id ir.TypeID, count int, values ...string) *ir.Enum {
		node := &ir.Enum{ID: id, ValueType: ir.PrimitiveString, Closed: true}
		for _, v := range values {
			node.Members = append(node.Members, ir.EnumMember{ID: ir.EnumMemberID(string(id) + "/" + v), Value: stringValue(v)})
		}
		return hoisted(count, node)
	}
	reg := narrowingRegistry()
	reg["type/ab"], reg["type/cd"], reg["type/ef"] = enum("type/ab", 0, "a", "b"), enum("type/cd", 1, "c", "d"), enum("type/ef", 2, "e", "f")
	stubbed, recorded := stubMerger(reg)
	decls := declsOf("type/ab", "type/cd", "type/ef")
	for i := range decls {
		decls[i].property.Type.Nullable = true
	}
	decls[1].source = nil
	decls[2].via = &composedEntry{target: "type/other", at: "/other"}

	got := stubbed.fold(decls)

	assert.Equal(t, composedAt(foldKey), got.Type.Target)
	assert.True(t, got.Type.Nullable)
	intersected := openapitest.RequireKind[*ir.Enum](t, reg[got.Type.Target])
	assert.Empty(t, intersected.Members)
	assert.Contains(t, intersected.Unmodeled, "openapi:allOf/0/properties/data", "the set the model holds alone is kept")
	assert.NotContains(t, intersected.Unmodeled, "openapi:allOf/2/properties/data", "a set another model brings stays there")
	codes := map[string]int{}
	for _, diagnostic := range *recorded {
		codes[diagnostic.Code]++
	}
	assert.Equal(t, map[string]int{diag.DegradedConstruct: 2, diag.UnpreservableConstruct: 1}, codes)

	text, integer := ir.TypeRef{Target: primitiveRef(ir.PrimitiveString).Target, Nullable: true}, ir.TypeRef{Target: primitiveRef(ir.PrimitiveInteger).Target, Nullable: true}
	assert.Equal(t, relDisjoint, judge(stubbed).relate(text, integer), "two kinds sharing null alone stay disjoint")
}

// TestFold_ACopyTheModelHoldsAloneGivesItsNotes pins copies differing in what
// says nothing of their values: one the model holds alone giving examples
// otherwise than the node the field takes is reported and kept, naming as chosen
// the first copy agreeing with the node, and the field names the copy written
// first. A copy another model brings stays there, so it gives the node nothing.
func TestFold_ACopyTheModelHoldsAloneGivesItsNotes(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	example := func(v string) []ir.Example { return []ir.Example{{Value: new(stringValue(v))}} }
	for name, nodes := range map[string][3]*ir.Scalar{
		"examples": {{ID: "type/s0", Base: &text, Examples: example("a")}, {ID: "type/s1", Base: &text, Examples: example("b")},
			{ID: "type/s2", Base: &text, Examples: example("a")}},
	} {
		for _, order := range [][3]int{{0, 1, 2}, {2, 1, 0}} {
			reg := narrowingRegistry()
			targets := make([]ir.TypeID, 3)
			for at, i := range order {
				node := *nodes[i]
				reg[node.ID], targets[at] = hoisted(at, &node), node.ID
			}
			stubbed, recorded := stubMerger(reg)

			got := stubbed.fold(declsOf(targets...))

			assert.Equal(t, targets[0], got.Type.Target, name)
			require.Len(t, *recorded, 1, name)
			assert.Equal(t, declaredAt(1), (*recorded)[0].Provenance.Pointer, name)
			assert.Equal(t, []ir.Related{{Role: ir.RelatedPrevailing, Provenance: ptrAt(declaredAt(0))}}, (*recorded)[0].Related,
				"%s: the first written agreeing with the node is named kept", name)
			assert.Contains(t, got.Unmodeled, passedOverDeclarationKey+string(declaredAt(1)), name)
		}
	}
}

// TestFold_ACopyKeepingAUseBoundKeywordApartKeepsItUnderItsDeclaration pins
// copies the model holds alone keeping a use-bound keyword apart: the field
// takes a node minted at the fold's key keeping each declaration's under its
// own key, with one info at each, in either order, and keeps no declaration
// verbatim.
func TestFold_ACopyKeepingAUseBoundKeywordApartKeepsItUnderItsDeclaration(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	for _, values := range [][3]string{{"true", "false", "false"}, {"false", "false", "true"}} {
		reg := narrowingRegistry()
		targets := make([]ir.TypeID, 3)
		want := ir.Unmodeled{}
		for n, value := range values {
			targets[n] = ir.TypeID("type/s" + strconv.Itoa(n))
			reg[targets[n]] = hoisted(n, &ir.Scalar{ID: targets[n], Base: &text,
				Unmodeled: ir.Unmodeled{"openapi:readOnly": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(value)}}})
			want["openapi:allOf/"+strconv.Itoa(n)+"/properties/data"] = ir.UnmodeledEntry{Reason: ir.ReasonDegradedLowering,
				Value: ir.RawValue(`{"readOnly":` + value + `}`), Provenance: ptrAt(declaredAt(n))}
		}
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(declsOf(targets...))

		assert.Equal(t, composedAt(foldKey), got.Type.Target, "%v", values)
		node := openapitest.RequireKind[*ir.Scalar](t, reg[got.Type.Target], "%v", values)
		assert.Equal(t, want, node.Unmodeled, "%v", values)
		assert.Len(t, *recorded, 3, "%v: one info at each declaration", values)
		assert.Empty(t, got.Unmodeled, "%v", values)
	}
}

// TestFold_AValueAnotherDeclarationsKeptEntryRefusesIsNotTaken pins a bound
// kept verbatim on a declaration: a default another declaration writes that
// it refuses is not taken, and one it admits is.
func TestFold_AValueAnotherDeclarationsKeptEntryRefusesIsNotTaken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value ir.Value
		taken bool
	}{{stringValue("abc"), true}, {stringValue("abcd"), false}} {
		stubbed, _ := stubMerger(narrowingRegistry())
		decls := declsOf(primitiveRef(ir.PrimitiveString).Target, primitiveRef(ir.PrimitiveString).Target)
		decls[0].property.Unmodeled = ir.Unmodeled{"openapi:maxLength": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue("3")}}
		decls[1].property.Default = &tc.value

		got := stubbed.fold(decls)

		assert.Equal(t, tc.taken, got.Default != nil, "%v", tc.value)
	}
}

// TestTypeJudge_ModelsComposingOneSetOfPartsAreCopies pins a model's Mixins
// read as a set: two models listing one set in different orders are copies,
// and two listing different sets, or sets of different sizes, are not.
func TestTypeJudge_ModelsComposingOneSetOfPartsAreCopies(t *testing.T) {
	t.Parallel()
	model := func(id ir.TypeID, count int, mixins ...ir.TypeID) *ir.Model {
		node := &ir.Model{ID: id}
		for _, mixin := range mixins {
			node.Mixins = append(node.Mixins, ref(mixin))
		}
		return hoisted(count, node)
	}
	reg := judgeRegistry()
	part := func(id ir.TypeID, member string) *ir.Model {
		return &ir.Model{ID: id, Properties: []ir.Property{{WireName: member, Type: primitiveRef(ir.PrimitiveString)}}}
	}
	reg["type/P"], reg["type/Q"], reg["type/R"] = part("type/P", "p"), part("type/Q", "q"), part("type/R", "r")
	reg["type/PQ"], reg["type/QP"] = model("type/PQ", 0, "type/P", "type/Q"), model("type/QP", 1, "type/Q", "type/P")
	reg["type/PR"], reg["type/P1"] = model("type/PR", 1, "type/P", "type/R"), model("type/P1", 1, "type/P")
	stubbed, _ := stubMerger(reg)
	assert.Equal(t, relSame, judge(stubbed).relate(ref("type/PQ"), ref("type/QP")))
	assert.NotEqual(t, relSame, judge(stubbed).relate(ref("type/PQ"), ref("type/PR")))
	assert.NotEqual(t, relSame, judge(stubbed).relate(ref("type/PQ"), ref("type/P1")))
}

// TestTypeJudge_RelatesCopiesAndTheirKin pins pairs a judgment reaches past
// the copy rule's first reading: two hoisted lists whose elements are copies at
// two nodes, and two hoisted unions alike, are one type; two scalars alike but
// for a deprecation are unrelated; two object literals of one value, one
// keeping what validates it, overlap; and a literal of a held format lies
// within a scalar of it whose pattern it matches, and is undecided against one
// whose pattern the checker cannot read.
func TestTypeJudge_RelatesCopiesAndTheirKin(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	reg := judgeRegistry()
	reg["type/e0"] = hoisted(0, &ir.Scalar{ID: "type/e0", Base: &text, Constraints: &ir.Constraints{MaxLength: new(int64(3))}})
	reg["type/e1"] = hoisted(1, &ir.Scalar{ID: "type/e1", Base: &text, Constraints: &ir.Constraints{MaxLength: new(int64(3))}})
	reg["type/l0"] = hoisted(0, &ir.List{ID: "type/l0", ElementType: ref("type/e0")})
	reg["type/l1"] = hoisted(1, &ir.List{ID: "type/l1", ElementType: ref("type/e1")})
	reg["type/u0"] = hoisted(0, &ir.Union{ID: "type/u0", Closed: true, Variants: []ir.Variant{{Type: text}}})
	reg["type/u1"] = hoisted(1, &ir.Union{ID: "type/u1", Closed: true, Variants: []ir.Variant{{Type: text}}})
	reg["type/s-plain"] = &ir.Scalar{ID: "type/s-plain", Base: &text}
	reg["type/s-deprecated"] = &ir.Scalar{ID: "type/s-deprecated", Base: &text, Deprecation: &ir.Deprecation{}}
	object := ir.Value{Kind: ir.ValueObject, Object: []ir.ObjectField{{Name: "a", Value: stringValue("x")}}}
	reg["type/o0"] = &ir.Literal{ID: "type/o0", Value: object}
	reg["type/o1"] = &ir.Literal{ID: "type/o1", Value: object,
		Unmodeled: ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{}`)}}}
	reg["type/lit-noon"] = &ir.Literal{ID: "type/lit-noon", Value: stringValue("12:00:00Z")}
	timePatterned := *reg["type/scalar-time"].(*ir.Scalar)
	timePatterned.ID, timePatterned.Constraints = "type/scalar-time-patterned", &ir.Constraints{Pattern: "^1"}
	reg["type/scalar-time-patterned"] = &timePatterned
	timeUnread := timePatterned
	timeUnread.ID, timeUnread.Constraints = "type/scalar-time-unread", &ir.Constraints{Pattern: "^(?=1)"}
	reg["type/scalar-time-unread"] = &timeUnread
	stubbed, _ := stubMerger(reg)
	sites := declarationSites{walk: stubbed.walk, written: [2][]ir.Provenance{{ptrAt(declaredAt(0))}, {ptrAt(declaredAt(1))}}}
	copies := testJudge(stubbed.resolve, sites)
	assert.Equal(t, relSame, copies.relate(ref("type/l0"), ref("type/l1")), "lists of element copies")
	assert.Equal(t, relSame, copies.relate(ref("type/u0"), ref("type/u1")), "unions alike")
	assert.Equal(t, relUnrelated, judge(stubbed).scalars(reg["type/s-plain"].(*ir.Scalar), reg["type/s-deprecated"].(*ir.Scalar)))
	assert.Equal(t, relOverlap, judge(stubbed).relate(ref("type/o0"), ref("type/o1")), "object literals")
	assert.Equal(t, relFirstNarrower, judge(stubbed).relate(ref("type/lit-noon"), ref("type/scalar-time-patterned")), "a pattern matched")
	assert.Equal(t, relUndecided, judge(stubbed).relate(ref("type/lit-noon"), ref("type/scalar-time-unread")), "a pattern unread")
}

// TestFold_ACopyAnotherModelBringsGivesNothing pins a copy another model's
// declaration brings, differing in its notes: it stays on that model, so the
// field names the least copy and nothing is reported or kept.
func TestFold_ACopyAnotherModelBringsGivesNothing(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	reg := narrowingRegistry()
	reg["type/s0"] = hoisted(0, &ir.Scalar{ID: "type/s0", Base: &text})
	reg["type/s1"] = hoisted(1, &ir.Scalar{ID: "type/s1", Base: &text, Docs: ir.Docs{Description: "d"}})
	stubbed, recorded := stubMerger(reg)
	decls := declsOf("type/s0", "type/s1")
	decls[1].via, decls[1].typeAt = &composedEntry{target: "type/other", at: "/other"}, []ir.Provenance{ptrAt(declaredAt(1))}

	got := stubbed.fold(decls)

	assert.Equal(t, ir.TypeID("type/s0"), got.Type.Target)
	assert.Empty(t, *recorded)
}
