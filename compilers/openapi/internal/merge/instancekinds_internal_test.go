// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// kept is an entry kept verbatim under Unmodeled holding value, as a node keeps
// a keyword its kind takes no home for.
func kept(value string) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(value)}
}

// TestInstanceKinds_ReadEachKindOnce pins the one conversion between merge's
// kinds and the applies-to reading's, and what a primitive's values are.
func TestInstanceKinds_ReadEachKindOnce(t *testing.T) {
	t.Parallel()
	for kind, want := range map[JSONInstanceType]typeformat.JSONInstanceKinds{
		InstanceString: typeformat.InstanceString, InstanceInteger: typeformat.InstanceInteger,
		InstanceNumber: typeformat.InstanceInteger | typeformat.InstanceFraction, InstanceBoolean: typeformat.InstanceBoolean,
		InstanceArray: typeformat.InstanceArray, InstanceObject: typeformat.InstanceObject, InstanceNull: typeformat.InstanceNull,
	} {
		assert.Equal(t, want, instanceKindsOf(kind), "%d", kind)
	}
	for primitiveKind, want := range map[ir.PrimitiveKind]typeformat.JSONInstanceKinds{
		ir.PrimitiveAny: typeformat.EveryInstanceKind, ir.PrimitiveUUID: typeformat.InstanceString,
		ir.PrimitiveInt32: typeformat.InstanceInteger, ir.PrimitiveFloat64: typeformat.InstanceInteger | typeformat.InstanceFraction,
	} {
		assert.Equal(t, want, primitiveKinds(primitiveKind), "%s", primitiveKind)
	}
}

// TestBoundKinds_ReadsEachBoundByItsKeyword pins the kinds a node's bounds
// apply to: none for no bounds, each bound the kinds its keyword binds
// (ir.ConstraintKeyword.AppliesTo), a precision and a scale a number's and a
// pattern's message a string's among them, and uniqueItems an array's.
func TestBoundKinds_ReadsEachBoundByItsKeyword(t *testing.T) {
	t.Parallel()
	number := ir.DecimalLiteral("1")
	for _, tc := range []struct {
		name        string
		constraints *ir.Constraints
		want        typeformat.JSONInstanceKinds
	}{
		{"no bounds", nil, 0},
		{"no bound set", &ir.Constraints{}, 0},
		{"a length", &ir.Constraints{MaxLength: new(int64(3))}, typeformat.InstanceString},
		{"a minimum and an item count", &ir.Constraints{Min: &number, MinItems: new(int64(1))},
			typeformat.InstanceInteger | typeformat.InstanceFraction | typeformat.InstanceArray},
		{"distinct items", &ir.Constraints{UniqueItems: true}, typeformat.InstanceArray},
		{"a property count", &ir.Constraints{MaxProperties: new(int64(1))}, typeformat.InstanceObject},
		{"a precision and a scale", &ir.Constraints{Precision: new(int64(2)), Scale: new(int64(1))},
			typeformat.InstanceInteger | typeformat.InstanceFraction},
		{"a pattern's message", &ir.Constraints{PatternMessage: "digits"}, typeformat.InstanceString},
	} {
		assert.Equal(t, tc.want, boundKinds(tc.constraints), tc.name)
	}
}

// TestTypeKinds_ReadsWhatAValueOfATypeIs pins the kinds a type's values are:
// those of the kind it ends in, an object for a model, an array for a list, a
// literal's own, and every kind for a union or a literal no JSON instance
// spells.
func TestTypeKinds_ReadsWhatAValueOfATypeIs(t *testing.T) {
	t.Parallel()
	reg := narrowingRegistry()
	reg["type/model"] = &ir.Model{ID: "type/model"}
	reg["type/list"] = &ir.List{ID: "type/list", ElementType: primitiveRef(ir.PrimitiveString)}
	reg["type/union"] = &ir.Union{ID: "type/union"}
	reg["type/text"] = &ir.Literal{ID: "type/text", Value: stringValue("a")}
	reg["type/symbol"] = &ir.Literal{ID: "type/symbol", Value: ir.Value{Kind: ir.ValueSymbol}}
	stubbed, _ := stubMerger(reg)
	for id, want := range map[ir.TypeID]typeformat.JSONInstanceKinds{
		primitiveRef(ir.PrimitiveUUID).Target: typeformat.InstanceString, "type/model": typeformat.InstanceObject,
		"type/list": typeformat.InstanceArray, "type/union": typeformat.EveryInstanceKind, "type/text": typeformat.InstanceString,
		"type/symbol": typeformat.EveryInstanceKind,
	} {
		assert.Equal(t, want, judge(stubbed).typeKinds(ref(id), reg[id]), "%s", id)
	}
}

// TestTypeJudge_AKeptKeywordOfAnotherKindSaysNothing pins the reading of what two
// nodes keep: a keyword applying to none of the other's kinds, or a use-bound
// one, decides nothing, so two strings keeping minimums apart, or two lists
// keeping lengths apart, are one type, while two strings keeping patterns apart
// are not, nor two opaque scalars, whose kinds nothing reads.
func TestTypeJudge_AKeptKeywordOfAnotherKindSaysNothing(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	scalar := func(id ir.TypeID, count int, key, value string) *ir.Scalar {
		return hoisted(count, &ir.Scalar{ID: id, Base: &text, Unmodeled: ir.Unmodeled{key: kept(value)}})
	}
	list := func(id ir.TypeID, count int, value string) *ir.List {
		return hoisted(count, &ir.List{ID: id, ElementType: text, Unmodeled: ir.Unmodeled{"openapi:maxLength": kept(value)}})
	}
	reg := narrowingRegistry()
	reg["type/min1"], reg["type/min2"] = scalar("type/min1", 0, "openapi:minimum", "1"), scalar("type/min2", 1, "openapi:minimum", "2")
	reg["type/len1"], reg["type/len2"] = scalar("type/len1", 0, "openapi:pattern", `"a"`), scalar("type/len2", 1, "openapi:pattern", `"b"`)
	reg["type/ro"], reg["type/wo"] = scalar("type/ro", 0, "openapi:readOnly", "true"), scalar("type/wo", 1, "openapi:readOnly", "false")
	reg["type/list1"], reg["type/list2"] = list("type/list1", 0, "1"), list("type/list2", 1, "2")
	reg["type/opaque1"] = hoisted(0, &ir.Scalar{ID: "type/opaque1", Unmodeled: ir.Unmodeled{"openapi:minimum": kept("1")}})
	reg["type/opaque2"] = hoisted(1, &ir.Scalar{ID: "type/opaque2", Unmodeled: ir.Unmodeled{"openapi:minimum": kept("2")}})
	stubbed, _ := stubMerger(reg)
	for _, tc := range []struct {
		name string
		a, b ir.TypeID
		want relation
	}{
		{"two strings keeping minimums apart", "type/min1", "type/min2", relSame},
		{"two strings keeping readOnly apart", "type/ro", "type/wo", relSame},
		{"two lists keeping lengths apart", "type/list1", "type/list2", relSame},
		{"two strings keeping patterns apart", "type/len1", "type/len2", relOverlap},
		{"two opaque scalars keeping minimums apart", "type/opaque1", "type/opaque2", relUnrelated},
	} {
		judgeAt := stubbed.judgeAt(sitesAt(declaredAt(0)), sitesAt(declaredAt(1)))
		assert.Equal(t, tc.want, judgeAt.relate(ref(tc.a), ref(tc.b)), tc.name)
		judgeAt = stubbed.judgeAt(sitesAt(declaredAt(1)), sitesAt(declaredAt(0)))
		assert.Equal(t, tc.want.flipped(), judgeAt.relate(ref(tc.b), ref(tc.a)), "%s, swapped", tc.name)
	}
}

// TestTypeJudge_ACopyKeepingWhatAnotherDoesNotIsNoCopy pins two nodes alike but
// for what they keep that says nothing: one type, neither a copy giving way to
// the other, so a node declared elsewhere does not win over one hoisted at its
// declaration; kept alike, the one declared elsewhere wins.
func TestTypeJudge_ACopyKeepingWhatAnotherDoesNotIsNoCopy(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	reg := narrowingRegistry()
	reg["type/component"] = &ir.Scalar{ID: "type/component", Base: &text, Unmodeled: ir.Unmodeled{"openapi:minimum": kept("1")}}
	reg["type/apart"] = hoisted(1, &ir.Scalar{ID: "type/apart", Base: &text, Unmodeled: ir.Unmodeled{"openapi:minimum": kept("2")}})
	reg["type/copy"] = hoisted(1, &ir.Scalar{ID: "type/copy", Base: &text, Unmodeled: ir.Unmodeled{"openapi:minimum": kept("1")}})
	stubbed, _ := stubMerger(reg)
	judgeAt := stubbed.judgeAt(sitesAt(declaredAt(0)), sitesAt(declaredAt(1)))

	assert.Equal(t, relSame, judgeAt.relate(ref("type/component"), ref("type/apart")))
	assert.Equal(t, relFirstNarrower, judgeAt.relate(ref("type/component"), ref("type/copy")))
}

// TestFormatIntersectionKind_IntersectsAKindAFormatApplyingToItNarrows pins where an alias
// of the top type keeping a format intersects a bare kind: the format applies to the
// kind and the format table pairs the two, and the alias keeps nothing else
// that applies to it, no encoding and no bound, over the top type itself.
func TestFormatIntersectionKind_IntersectsAKindAFormatApplyingToItNarrows(t *testing.T) {
	t.Parallel()
	top, text := primitiveRef(ir.PrimitiveAny), primitiveRef(ir.PrimitiveString)
	alias := func(base ir.TypeRef, format string, more ir.Unmodeled) *ir.Scalar {
		unmodeled := ir.Unmodeled{"openapi:format": kept(format)}
		maps.Copy(unmodeled, more)
		return &ir.Scalar{ID: "type/alias", Base: &base, Unmodeled: unmodeled}
	}
	stubbed, _ := stubMerger(narrowingRegistry())
	for _, tc := range []struct {
		name    string
		typeDef ir.TypeDef
		kind    ir.PrimitiveKind
		want    ir.PrimitiveKind
	}{
		{"a text format beside a string", alias(top, `"uuid"`, nil), ir.PrimitiveString, ir.PrimitiveUUID},
		{"a width beside an integer", alias(top, `"int32"`, nil), ir.PrimitiveInteger, ir.PrimitiveInt32},
		{"a width beside a number", alias(top, `"double"`, nil), ir.PrimitiveNumber, ir.PrimitiveFloat64},
		{"a numeric bound kept beside", alias(top, `"uuid"`, ir.Unmodeled{"openapi:minimum": kept("1")}), ir.PrimitiveString, ir.PrimitiveUUID},
		{"a text format beside an integer", alias(top, `"uuid"`, nil), ir.PrimitiveInteger, ""},
		{"a width beside a string, no row", alias(top, `"int32"`, nil), ir.PrimitiveString, ""},
		{"a format no row lists", alias(top, `"email"`, nil), ir.PrimitiveString, ""},
		{"a format that is no text", alias(top, `7`, nil), ir.PrimitiveString, ""},
		{"a not kept beside", alias(top, `"uuid"`, ir.Unmodeled{"openapi:not": kept(`{}`)}), ir.PrimitiveString, ""},
		{"a bool", alias(top, `"uuid"`, nil), ir.PrimitiveBool, ""},
		{"over a string", alias(text, `"uuid"`, nil), ir.PrimitiveString, ""},
		{"over a type the registry lacks", alias(ref("type/missing"), `"uuid"`, nil), ir.PrimitiveString, ""},
		{"no format", &ir.Scalar{ID: "type/alias", Base: &top}, ir.PrimitiveString, ""},
		{"bounded", &ir.Scalar{ID: "type/alias", Base: &top, Constraints: &ir.Constraints{MaxLength: new(int64(1))}}, ir.PrimitiveString, ""},
		{"encoded", &ir.Scalar{ID: "type/alias", Base: &top, Encoding: &ir.Encoding{Name: "uuid"}}, ir.PrimitiveString, ""},
		{"no alias", &ir.Scalar{ID: "type/alias"}, ir.PrimitiveString, ""},
		{"no scalar", &ir.Model{ID: "type/alias"}, ir.PrimitiveString, ""},
	} {
		intersected, ok := formatIntersectionKind(stubbed.resolve, tc.typeDef, tc.kind)
		assert.Equal(t, tc.want, intersected, tc.name)
		assert.Equal(t, tc.want != "", ok, tc.name)
	}
}

// TestFold_AFormatIntersectsTheKindItNarrows pins a field declared as a string and
// as a schema writing a format alone: the two intersect at the format's primitive in
// either order, registered for the fold, with nothing reported; where the
// format's schema says more, the field takes a node over that primitive holding
// it.
func TestFold_AFormatIntersectsTheKindItNarrows(t *testing.T) {
	t.Parallel()
	top := primitiveRef(ir.PrimitiveAny)
	for _, docs := range []ir.Docs{{}, {Description: "an identifier"}} {
		for _, swapped := range []bool{false, true} {
			reg := narrowingRegistry()
			delete(reg, primitiveRef(ir.PrimitiveUUID).Target)
			at := 1
			if swapped {
				at = 0
			}
			reg["type/format"] = hoisted(at, &ir.Scalar{ID: "type/format", Base: &top, Docs: docs,
				Unmodeled: ir.Unmodeled{"openapi:format": kept(`"uuid"`)}})
			targets := []ir.TypeID{primitiveRef(ir.PrimitiveString).Target, "type/format"}
			if swapped {
				targets[0], targets[1] = targets[1], targets[0]
			}
			stubbed, recorded := stubMerger(reg)

			got := stubbed.fold(declsOf(targets...))

			assert.Empty(t, *recorded, "%q, swapped %v", docs.Description, swapped)
			require.Contains(t, reg, primitiveRef(ir.PrimitiveUUID).Target, "the primitive is registered")
			if docs.Description == "" {
				assert.Equal(t, primitiveRef(ir.PrimitiveUUID).Target, got.Type.Target, "swapped %v", swapped)
				continue
			}
			intersected := openapitest.RequireKind[*ir.Scalar](t, reg[got.Type.Target], "swapped %v", swapped)
			assert.Equal(t, composedAt(foldKey), intersected.ID)
			assert.Equal(t, &ir.TypeRef{Target: primitiveRef(ir.PrimitiveUUID).Target}, intersected.Base)
			assert.Equal(t, docs, intersected.Docs)
			assert.Empty(t, intersected.Unmodeled, "the format is held by the primitive")
		}
	}
}

// TestFormatIntersection_BuildsNoNodeWhereNoFormatIntersects pins the build's guard: an
// alias and a bare kind intersecting at no format's primitive build nothing.
func TestFormatIntersection_BuildsNoNodeWhereNoFormatIntersects(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	stubbed, _ := stubMerger(narrowingRegistry())
	b := builder{reports: &foldReports{merger: &stubbed.Merger}}

	built, ok := b.formatIntersection(&ir.Scalar{ID: "type/alias", Base: &text}, &ir.Primitive{PrimitiveKind: ir.PrimitiveString})

	assert.False(t, ok)
	assert.Nil(t, built)
}

// TestTypeJudge_TwoUnionsAlikeAreCopies pins two untagged unions alike in
// variants and bounds, documented apart: copies, one type where both are
// hoisted at their declarations, and the one declared elsewhere narrower than
// a copy hoisted at its declaration.
func TestTypeJudge_TwoUnionsAlikeAreCopies(t *testing.T) {
	t.Parallel()
	union := func(id ir.TypeID) *ir.Union {
		return &ir.Union{ID: id, Closed: true, Constraints: &ir.Constraints{MaxLength: new(int64(3))},
			Variants: []ir.Variant{{Type: primitiveRef(ir.PrimitiveString)}, {Type: primitiveRef(ir.PrimitiveInteger)}}}
	}
	reg := narrowingRegistry()
	reg["type/u0"], reg["type/u1"], reg["type/component"] = hoisted(0, union("type/u0")), hoisted(1, union("type/u1")), union("type/component")
	reg["type/u1"].Common().Docs.Description = "documented apart"
	stubbed, _ := stubMerger(reg)
	judgeAt := stubbed.judgeAt(sitesAt(declaredAt(0)), sitesAt(declaredAt(1)))

	assert.Equal(t, relSame, judgeAt.relate(ref("type/u0"), ref("type/u1")))
	assert.Equal(t, relFirstNarrower, judgeAt.relate(ref("type/component"), ref("type/u1")))
}
