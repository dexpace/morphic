// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestBuild_FlattensAModelAcrossItsComposition holds each field read off the
// flattening to one model that composes a base, a mixin and a list, requires a
// deprecated mixed-in member and an undeclared name, and redeclares two
// members of its base, stating none of what the base says of them: one
// required and deprecated there, one secret; plus an empty model whose
// Flattened stays nil.
func TestBuild_FlattensAModelAcrossItsComposition(t *testing.T) {
	t.Parallel()
	useUID := &ir.Deprecation{Message: "use uid"}
	useSummary := &ir.Deprecation{Message: "use summary"}
	base := irtest.ModelOf("type/base", func(model *ir.Model) {
		model.Properties = []ir.Property{
			property(model.ID, "id", func(member *ir.Property) { member.Required, member.Deprecation = true, useUID }),
			property(model.ID, "token", func(member *ir.Property) { member.Secret = true }),
		}
	})
	mixin := irtest.ModelOf("type/mixin", func(model *ir.Model) {
		model.Properties = []ir.Property{
			property(model.ID, "note", func(member *ir.Property) { member.Deprecation = useSummary }),
		}
	})
	widget := irtest.ModelOf("type/widget", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: base.ID}
		model.Mixins = irtest.RefsTo(mixin.ID, "type/tags")
		model.Properties = []ir.Property{
			property(model.ID, "name", func(member *ir.Property) { member.Required = true }),
			property(model.ID, "id", nil),
			property(model.ID, "token", nil),
		}
		model.Requires = []string{"note", "extra"}
	})
	empty := irtest.ModelOf("type/empty", nil)
	tags := &ir.List{ID: "type/tags", ElementType: ir.TypeRef{Target: "type/string"}}
	doc := irtest.DocOf(base, mixin, widget, empty, tags, &ir.Primitive{
		ID: "type/string", PrimitiveKind: ir.PrimitiveString,
	})

	built := build(t, doc, plan.Policy{})

	want := plan.TypePlan{
		Flattened:   []ir.PropertyID{"type/widget/id", "type/widget/token", "type/mixin/note", "type/widget/name"},
		Required:    []ir.PropertyID{"type/widget/id", "type/mixin/note", "type/widget/name"},
		Undeclared:  []string{"extra"},
		Redacted:    []ir.PropertyID{"type/widget/token"},
		Deprecated:  map[ir.PropertyID]*ir.Deprecation{"type/widget/id": useUID, "type/mixin/note": useSummary},
		Unflattened: []ir.TypeID{"type/tags"},
	}
	assert.Empty(t, cmp.Diff(want, built.Types[widget.ID]), "(-want +got)")
	assert.Same(t, useUID, built.Types[widget.ID].Deprecated["type/widget/id"],
		"the plan points into the document and copies none of it")
	assert.Same(t, useSummary, built.Types[widget.ID].Deprecated["type/mixin/note"],
		"the plan points into the document and copies none of it")
	assert.Empty(t, cmp.Diff(plan.TypePlan{
		Flattened:  []ir.PropertyID{"type/mixin/note"},
		Deprecated: map[ir.PropertyID]*ir.Deprecation{"type/mixin/note": useSummary},
	}, built.Types[mixin.ID]), "(-want +got)")
	assert.Empty(t, cmp.Diff(plan.TypePlan{}, built.Types[empty.ID]),
		"an empty model leaves Flattened nil (-want +got)")
	assert.Empty(t, cmp.Diff(plan.TypePlan{}, built.Types[tags.ID]), "a list composes no member (-want +got)")
}

// TestBuild_ClassifiesAUnionsWireShape holds each union's wire shape,
// DiscrimFacts and TypePlan.Strict under Policy.StrictExclusive: enabling it
// sets Strict and marks it in TypePlan.Inferred at the union's provenance with
// the plan's heuristic in place of any the union carried, and turning it off
// removes both Strict and the mark (docs/emitters/plan/policy.md).
func TestBuild_ClassifiesAUnionsWireShape(t *testing.T) {
	t.Parallel()
	require.True(t, ir.Inferred("strict-exclusive").IsCanonical())
	discriminator := &ir.Discriminator{PropertyName: "kind"}
	// routed is what the plan reads off discriminator over no variant.
	routed := &plan.DiscrimFacts{Locator: plan.DiscrimPropertyName, WireKey: "kind"}
	provenance := ir.Provenance{
		Source:    1,
		Pointer:   "/components/schemas/Union",
		Position:  ir.Position{Line: 7, Column: 3},
		WrittenBy: 2,
		Node:      "type/union",
		Inferred:  "compiler-heuristic",
	}
	marked := provenance
	marked.Inferred = "strict-exclusive"
	tests := []struct {
		name        string
		union       ir.Union
		want        plan.UnionShape
		wantDiscrim *plan.DiscrimFacts
		wantStrict  bool
	}{
		{"exactly one variant holds a value", ir.Union{Exclusive: true}, plan.UnionOneOf, nil, true},
		{"one or more variants hold a value", ir.Union{}, plan.UnionAnyOf, nil, false},
		{"a tag the discriminator locates", ir.Union{WireTagged: true, Discriminator: discriminator},
			plan.UnionDiscriminated, routed, false},
		{"a tag on an exclusive union", ir.Union{WireTagged: true, Exclusive: true, Discriminator: discriminator},
			plan.UnionDiscriminated, routed, false},
		{"the one key of an object", ir.Union{WireTagged: true}, plan.UnionKeyTagged, nil, false},
		{"an exclusive union tagged by its key", ir.Union{WireTagged: true, Exclusive: true},
			plan.UnionKeyTagged, nil, false},
		{"a discriminator on a payload naming no variant", ir.Union{Discriminator: discriminator},
			plan.UnionAnyOf, nil, false},
		{"a discriminator on an exclusive payload naming no variant",
			ir.Union{Exclusive: true, Discriminator: discriminator}, plan.UnionOneOf, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			union := tc.union
			union.ID = "type/union"
			union.Closed = true
			union.Provenance = provenance
			doc := irtest.DocOf(&union)

			lenient := build(t, doc, plan.Policy{}).Types[union.ID]
			assert.Empty(t, cmp.Diff(plan.TypePlan{Union: tc.want, Discrim: tc.wantDiscrim}, lenient),
				"with StrictExclusive off no union is strict or marked inferred (-want +got)")

			wantStrictPlan := plan.TypePlan{Union: tc.want, Discrim: tc.wantDiscrim, Strict: tc.wantStrict}
			if tc.wantStrict {
				wantStrictPlan.Inferred = map[string]ir.Provenance{"Strict": marked}
			}
			strict := build(t, doc, plan.Policy{StrictExclusive: true}).Types[union.ID]
			assert.Empty(t, cmp.Diff(wantStrictPlan, strict), "(-want +got)")
		})
	}
}

// TestBuild_EveryKindHasAPlan is the dispatch's switch-completeness test
// (T-1): derives says what Build reads off each kind, and a kind ir declares
// that it does not list fails here until the dispatch and this table say what
// the plan derives of it. The zero union and enum are open, Closed being
// false, and the zero scalar is opaque, its Base being nil.
func TestBuild_EveryKindHasAPlan(t *testing.T) {
	t.Parallel()
	derives := map[ir.TypeKind]plan.TypePlan{
		ir.KindPrimitive: {},
		ir.KindScalar:    {Scalar: &plan.ScalarChain{}},
		ir.KindModel:     {Flattened: []ir.PropertyID{"type/model/id"}},
		ir.KindUnion:     {Union: plan.UnionAnyOf, Open: true},
		ir.KindEnum:      {Open: true},
		ir.KindList:      {},
		ir.KindMap:       {},
		ir.KindTuple:     {},
		ir.KindLiteral:   {},
		ir.KindExternal:  {},
		ir.KindAny:       {},
	}
	pkg, err := decls.Load("github.com/dexpace/morphic/ir")
	require.NoError(t, err)
	kinds, err := pkg.StringConsts("TypeKind")
	require.NoError(t, err)
	require.Len(t, kinds, len(derives), "derives lists a kind ir does not declare, or misses one it does")

	for _, declared := range kinds {
		typeKind := ir.TypeKind(declared.Value)
		t.Run(declared.Value, func(t *testing.T) {
			t.Parallel()
			want, listed := derives[typeKind]
			require.True(t, listed, "derives does not say what the plan reads off a %s", typeKind)
			typeDef, ok := ir.NewTypeDef(typeKind)
			require.True(t, ok)
			typeDef.Common().ID = ir.TypeID("type/" + declared.Value)
			if model, isModel := typeDef.(*ir.Model); isModel {
				model.Properties = []ir.Property{property(model.ID, "id", nil)}
			}

			built := build(t, irtest.DocOf(typeDef), plan.Policy{})

			got, planned := built.Types[typeDef.Common().ID]
			require.True(t, planned, "every registry type has an entry")
			assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
		})
	}
}

// TestBuild_OpensWhatThePolicyOpens holds Open and TypePlan.Inferred on every
// kind OpenUnions and OpenEnums read (T-22, T-36): what the IR declares open
// is open unmarked under any policy, each switch opens and marks only its own
// kinds, turning a switch off removes both Open and its mark, and neither
// opens what a request alone carries, an enum declaring a fallback or one with
// no member.
func TestBuild_OpensWhatThePolicyOpens(t *testing.T) {
	t.Parallel()
	require.True(t, ir.Inferred("open-unions").IsCanonical())
	require.True(t, ir.Inferred("open-enums").IsCanonical())
	policies := [...]plan.Policy{{}, {OpenUnions: true}, {OpenEnums: true}, {OpenUnions: true, OpenEnums: true}}
	provenance := ir.Provenance{
		Source:    1,
		Pointer:   "/components/schemas/Subject",
		Position:  ir.Position{Line: 9, Column: 5},
		WrittenBy: 2,
		Node:      "type/subject",
		Inferred:  "compiler-heuristic",
	}
	member := []ir.EnumMember{{
		ID:    "enum-member/subject/small",
		Name:  ir.NamingFor("small"),
		Value: ir.Value{Kind: ir.ValueString, String: "small"},
	}}
	tests := []struct {
		name      string
		typeDef   ir.TypeDef
		heuristic ir.Inferred // heuristic that marks Open when opened by policy; "" when never inferred
		// want is Open under each of policies, in order.
		want [len(policies)]bool
	}{
		{"a closed union", &ir.Union{Closed: true}, "open-unions", [...]bool{false, true, false, true}},
		{"an open union", &ir.Union{}, "", [...]bool{true, true, true, true}},
		{"a closed union only a request carries", &ir.Union{Closed: true, InputOnly: true},
			"", [...]bool{false, false, false, false}},
		{"an open union only a request carries", &ir.Union{InputOnly: true}, "", [...]bool{true, true, true, true}},
		{"a model holding a discriminator", irtest.ModelOf("", func(model *ir.Model) {
			model.Discriminator = &ir.Discriminator{PropertyName: "kind"}
		}), "open-unions", [...]bool{false, true, false, true}},
		{"an abstract model", irtest.ModelOf("", func(model *ir.Model) { model.Abstract = true }),
			"open-unions", [...]bool{false, true, false, true}},
		{"an abstract base only a request carries", irtest.ModelOf("", func(model *ir.Model) {
			model.Abstract, model.InputOnly = true, true
		}), "", [...]bool{false, false, false, false}},
		{"a discriminated base only a request carries", irtest.ModelOf("", func(model *ir.Model) {
			model.InputOnly = true
			model.Discriminator = &ir.Discriminator{PropertyName: "kind"}
		}), "", [...]bool{false, false, false, false}},
		{"a model that is no base", irtest.ModelOf("", nil), "", [...]bool{false, false, false, false}},
		{"a closed enum", &ir.Enum{Closed: true, Members: member}, "open-enums", [...]bool{false, false, true, true}},
		{"an open enum", &ir.Enum{Members: member}, "", [...]bool{true, true, true, true}},
		{"a closed enum declaring a fallback", &ir.Enum{Closed: true, Members: member, FallbackMember: "small"},
			"", [...]bool{false, false, false, false}},
		{"a closed enum with no member", &ir.Enum{Closed: true}, "", [...]bool{false, false, false, false}},
		{"a closed flags enum with no member", &ir.Enum{Closed: true, Flags: true},
			"", [...]bool{false, false, false, false}},
		{"an open enum with no member", &ir.Enum{}, "", [...]bool{true, true, true, true}},
		{"a scalar", irtest.ScalarOf("", "type/string"), "", [...]bool{false, false, false, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.typeDef.Common().ID = "type/subject"
			tc.typeDef.Common().Provenance = provenance
			doc := irtest.DocOf(tc.typeDef, &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})

			for i, policy := range policies {
				got := build(t, doc, policy).Types["type/subject"]
				assert.Equal(t, tc.want[i], got.Open, "Open under %+v", policy)
				var wantInferred map[string]ir.Provenance
				if tc.want[i] && tc.heuristic != "" {
					marked := provenance
					marked.Inferred = tc.heuristic
					wantInferred = map[string]ir.Provenance{"Open": marked}
				}
				assert.Empty(t, cmp.Diff(wantInferred, got.Inferred), "Inferred under %+v (-want +got)", policy)
			}
		})
	}

	// Both Open and Strict appear together in Inferred on a closed one_of union,
	// while an open one_of union records Strict alone.
	closedOneOf := &ir.Union{ID: "type/closed-oneof", Exclusive: true, Closed: true}
	closedOneOf.Provenance = provenance
	openOneOf := &ir.Union{ID: "type/open-oneof", Exclusive: true}
	openOneOf.Provenance = provenance
	both := build(t, irtest.DocOf(closedOneOf, openOneOf), plan.Policy{OpenUnions: true, StrictExclusive: true})
	markedOpen, markedStrict := provenance, provenance
	markedOpen.Inferred, markedStrict.Inferred = "open-unions", "strict-exclusive"
	assert.Empty(t, cmp.Diff(map[string]ir.Provenance{"Open": markedOpen, "Strict": markedStrict},
		both.Types[closedOneOf.ID].Inferred), "closed one_of records both marks (-want +got)")
	assert.Empty(t, cmp.Diff(map[string]ir.Provenance{"Strict": markedStrict},
		both.Types[openOneOf.ID].Inferred), "declared open one_of marks Strict alone (-want +got)")
}

// TestBuild_FiltersEnumConstraintsBeforeOpening holds OpenEnums to filtering a
// non-flags enum's members and FallbackMember through
// ir.ValueAdmissionReader.ConstraintsAdmit (docs/emitters/plan/policy.md,
// docs/emitters/refine/enums.md): dropping only ir.AdmitsNo, keeping
// ir.AdmitsUnknown, finding the member FallbackMember names by its wire name
// whatever its value's kind, leaving Flags enums unfiltered, and leaving open
// enums open unmarked even when Constraints refuse every listed member. A
// FallbackMember naming no member keeps the enum closed, so each kind's row
// names a refused member, which only a match makes ineffective; the bytes
// row's text holds + and /, which URL base64 spells otherwise. Each row also
// runs with its members reversed, so a count stopping at the fallback fails.
func TestBuild_FiltersEnumConstraintsBeforeOpening(t *testing.T) {
	t.Parallel()
	maxThree := int64(3)
	minThree := ir.BigVal("3")
	maxTen := ir.BigVal("10")
	strMember := func(value string) ir.EnumMember {
		return ir.EnumMember{ID: ir.EnumMemberID("enum-member/subject/" + value), Name: ir.NamingFor(value),
			Value: ir.Value{Kind: ir.ValueString, String: value}}
	}
	numMember := func(value string) ir.EnumMember {
		return ir.EnumMember{ID: ir.EnumMemberID("enum-member/subject/" + value), Name: ir.NamingFor(value),
			Value: ir.Value{Kind: ir.ValueNumber, Number: ir.BigVal(value)}}
	}
	provenance := ir.Provenance{Source: 1, Pointer: "/components/schemas/Status"}
	markedOpen := provenance
	markedOpen.Inferred = "open-enums"

	tests := []struct {
		name     string
		enum     ir.Enum
		wantOpen bool
		inferred bool
	}{
		{
			name: "some members survive",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:     []ir.EnumMember{strMember("ok"), strMember("toolong")},
				Constraints: &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "every member refused stays closed",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:     []ir.EnumMember{strMember("four"), strMember("five5")},
				Constraints: &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: false,
		},
		{
			name: "every member refused by a pattern stays closed",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:     []ir.EnumMember{strMember("xx"), strMember("yy")},
				Constraints: &ir.Constraints{Pattern: "^z"},
			},
			wantOpen: false,
		},
		{
			name: "a FallbackMember a pattern refuses is ineffective",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:        []ir.EnumMember{strMember("za"), strMember("yy")},
				FallbackMember: "yy",
				Constraints:    &ir.Constraints{Pattern: "^z"},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "AdmitsUnknown member survives",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:     []ir.EnumMember{strMember("ok")},
				Constraints: &ir.Constraints{Pattern: "^(?=ok)"},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "refused FallbackMember is ineffective so OpenEnums opens it",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:        []ir.EnumMember{strMember("ok"), strMember("toolong")},
				FallbackMember: "toolong",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "surviving string FallbackMember keeps it closed",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members:        []ir.EnumMember{strMember("ok"), strMember("toolong")},
				FallbackMember: "ok",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: false,
		},
		{
			name: "refused FallbackMember named by its WireName is ineffective",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members: []ir.EnumMember{
					strMember("ok"),
					{ID: "enum-member/subject/toolong", WireName: "UNK", Value: ir.Value{Kind: ir.ValueString, String: "toolong"}},
				},
				FallbackMember: "UNK",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "refused number FallbackMember is ineffective",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveInt32,
				Members:        []ir.EnumMember{numMember("5"), numMember("15")},
				FallbackMember: "15",
				Constraints:    &ir.Constraints{Max: &maxTen},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "bool FallbackMember survives beside a refused string of its text",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveAny,
				Members: []ir.EnumMember{
					{ID: "enum-member/subject/bool-true", Value: ir.Value{Kind: ir.ValueBool, Bool: true}},
					strMember("true"),
				},
				FallbackMember: "true",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: false,
		},
		{
			name: "refused bytes FallbackMember is ineffective",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveBytes,
				Members: []ir.EnumMember{
					{ID: "enum-member/subject/ab", Value: ir.Value{Kind: ir.ValueBytes, Bytes: []byte("ab")}},
					{
						ID:    "enum-member/subject/fbfffe00",
						Value: ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0xfb, 0xff, 0xfe, 0x00}},
					},
				},
				FallbackMember: "+//+AA==",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "unmatched FallbackMember with null member keeps it closed",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveAny,
				Members: []ir.EnumMember{
					{ID: "enum-member/subject/null", Value: ir.Value{Kind: ir.ValueNull}},
				},
				FallbackMember: "MISSING",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: false,
		},
		{
			name: "Flags enum skips individual member filtering",
			enum: ir.Enum{
				Closed: true, Flags: true, ValueType: ir.PrimitiveInt32,
				Members:     []ir.EnumMember{numMember("1"), numMember("2")},
				Constraints: &ir.Constraints{Min: &minThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "Flags enum with FallbackMember and Constraints stays closed",
			enum: ir.Enum{
				Closed: true, Flags: true, ValueType: ir.PrimitiveInt32,
				Members:        []ir.EnumMember{numMember("1"), numMember("2")},
				FallbackMember: "1",
				Constraints:    &ir.Constraints{Min: &minThree},
			},
			wantOpen: false,
		},
		{
			name: "refused symbol FallbackMember is ineffective",
			enum: ir.Enum{
				Closed: true, ValueType: ir.PrimitiveString,
				Members: []ir.EnumMember{
					strMember("ok"),
					{ID: "enum-member/subject/toolong", Value: ir.Value{Kind: ir.ValueSymbol, String: "toolong"}},
				},
				FallbackMember: "toolong",
				Constraints:    &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: true,
		},
		{
			name: "open enum whose every listed member is refused stays open unmarked",
			enum: ir.Enum{
				Closed: false, ValueType: ir.PrimitiveString,
				Members:     []ir.EnumMember{strMember("four")},
				Constraints: &ir.Constraints{MaxLength: &maxThree},
			},
			wantOpen: true, inferred: false,
		},
	}
	for _, tc := range tests {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, members reversed %t", tc.name, reversed), func(t *testing.T) {
				t.Parallel()
				enum := tc.enum
				enum.ID = "type/subject"
				enum.Provenance = provenance
				enum.Members = slices.Clone(tc.enum.Members)
				if reversed {
					slices.Reverse(enum.Members)
				}
				doc := irtest.DocOf(&enum)

				got := build(t, doc, plan.Policy{OpenEnums: true}).Types[enum.ID]
				assert.Equal(t, tc.wantOpen, got.Open)
				var wantInferred map[string]ir.Provenance
				if tc.inferred {
					wantInferred = map[string]ir.Provenance{"Open": markedOpen}
				}
				assert.Empty(t, cmp.Diff(wantInferred, got.Inferred), "(-want +got)")
			})
		}
	}

	// Two constrained closed enums in one document are each judged on their own
	// members.
	first := &ir.Enum{
		ID: "type/first", Closed: true, ValueType: ir.PrimitiveString,
		Members: []ir.EnumMember{strMember("ok")}, Constraints: &ir.Constraints{MaxLength: &maxThree},
	}
	second := &ir.Enum{
		ID: "type/second", Closed: true, ValueType: ir.PrimitiveString,
		Members: []ir.EnumMember{strMember("four")}, Constraints: &ir.Constraints{MaxLength: &maxThree},
	}
	shared := build(t, irtest.DocOf(first, second), plan.Policy{OpenEnums: true})
	assert.True(t, shared.Types[first.ID].Open)
	assert.False(t, shared.Types[second.ID].Open)
}

func TestBuild_ANilEntryPlansAsTheZeroTypePlan(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/untyped": nil,
		"type/model":   (*ir.Model)(nil),
		"type/union":   (*ir.Union)(nil),
		"type/enum":    (*ir.Enum)(nil),
		"type/scalar":  (*ir.Scalar)(nil),
	}}

	built := build(t, doc, plan.Policy{OpenUnions: true, OpenEnums: true, StrictExclusive: true})

	want := map[ir.TypeID]plan.TypePlan{
		"type/untyped": {}, "type/model": {}, "type/union": {}, "type/enum": {}, "type/scalar": {},
	}
	assert.Empty(t, cmp.Diff(want, built.Types), "(-want +got)")
}

// TestBuild_ReadsSensitiveAlongTheBaseChain holds Build's TypePlan.Sensitive to
// ir.SensitivityReader across direct, chained, non-Base and cyclic shapes, and
// confirms a member of a sensitive type is redacted without marking the model
// holding it sensitive.
func TestBuild_ReadsSensitiveAlongTheBaseChain(t *testing.T) {
	t.Parallel()
	secret := irtest.ScalarOf("type/secret", "type/string")
	secret.Sensitive = true
	list := &ir.List{ID: "type/list", Sensitive: true, ElementType: ir.TypeRef{Target: "type/string"}}
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		secret,
		list,
		irtest.ScalarOf("type/over-secret", secret.ID),
		irtest.ScalarOf("type/twice-over-secret", "type/over-secret"),
		irtest.ModelOf("type/over-sensitive-list", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: list.ID} }),
		irtest.ScalarOf("type/plain", "type/string"),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/dangling", "type/missing"),
		irtest.ScalarOf("type/loop-a", "type/loop-b"),
		irtest.ScalarOf("type/loop-b", "type/loop-a"),
		irtest.ModelOf("type/mixes-sensitive-list", func(model *ir.Model) { model.Mixins = irtest.RefsTo(list.ID) }),
		irtest.ModelOf("type/implements-secret", func(model *ir.Model) { model.Implements = irtest.RefsTo(secret.ID) }),
		irtest.ModelOf("type/holds-secret", func(model *ir.Model) {
			model.Properties = []ir.Property{property(model.ID, "key", func(member *ir.Property) { member.Type.Target = secret.ID })}
		}),
	)

	built := build(t, doc, plan.Policy{})

	want := map[ir.TypeID]bool{
		"type/string":               false,
		"type/secret":               true,
		"type/list":                 true,
		"type/over-secret":          true,
		"type/twice-over-secret":    true,
		"type/over-sensitive-list":  true,
		"type/plain":                false,
		"type/opaque":               false,
		"type/dangling":             false,
		"type/loop-a":               false,
		"type/loop-b":               false,
		"type/mixes-sensitive-list": false,
		"type/implements-secret":    false,
		"type/holds-secret":         false,
	}
	got := map[ir.TypeID]bool{}
	for id, typePlan := range built.Types {
		got[id] = typePlan.Sensitive
	}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
	assert.Equal(t, []ir.PropertyID{"type/holds-secret/key"}, built.Types["type/holds-secret"].Redacted,
		"a member of a sensitive type is redacted, and the model holding it is not sensitive for that")
}

// decorator builds the anonymous scalar id over base, which says nothing its
// base does not.
func decorator(id, base ir.TypeID) *ir.Scalar {
	scalar := irtest.ScalarOf(id, base)
	scalar.Anonymous = true
	scalar.Docs.Description = "a note beside the reference"
	return scalar
}

// TestBuild_ResolvesADecoratorToItsChainsEnd plans, in one registry, a
// decorator of every way a chain ends, and the types that are none.
func TestBuild_ResolvesADecoratorToItsChainsEnd(t *testing.T) {
	t.Parallel()
	modelDecorator := irtest.ModelOf("type/model-decorator", func(model *ir.Model) {
		model.Anonymous = true
		model.Base = &ir.TypeRef{Target: "type/status"}
	})
	named := irtest.ScalarOf("type/named-alias", "type/status")
	doc := irtest.DocOf(
		&ir.Enum{ID: "type/status", ValueType: ir.PrimitiveString, Closed: true},
		decorator("type/once", "type/status"),
		decorator("type/twice", "type/once"),
		decorator("type/thrice", "type/twice"),
		modelDecorator,
		named,
		decorator("type/over-named", named.ID),
		decorator("type/dangling", "type/missing"),
		decorator("type/over-typed-nil", "type/typed-nil"),
		decorator("type/self", "type/self"),
		decorator("type/loop-a", "type/loop-b"),
		decorator("type/loop-b", "type/loop-a"),
		decorator("type/into-loop", "type/loop-a"),
	)
	doc.Types["type/typed-nil"] = (*ir.Scalar)(nil)

	built := build(t, doc, plan.Policy{})

	want := map[ir.TypeID]ir.TypeID{
		"type/status":          "",
		"type/once":            "type/status",
		"type/twice":           "type/status",
		"type/thrice":          "type/status",
		"type/model-decorator": "type/status",
		"type/named-alias":     "",
		"type/over-named":      "type/named-alias",
		"type/dangling":        "",
		"type/over-typed-nil":  "",
		"type/typed-nil":       "",
		"type/self":            "",
		"type/loop-a":          "",
		"type/loop-b":          "",
		"type/into-loop":       "",
	}
	got := map[ir.TypeID]ir.TypeID{}
	for id, typePlan := range built.Types {
		got[id] = typePlan.Alias
	}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
}

// buildBytes returns the fewest bytes plan.Build allocates planning doc under
// policy across three runs after one warm-up call.
func buildBytes(t *testing.T, doc *ir.Document, policy plan.Policy) float64 {
	t.Helper()

	_, diagnostics := plan.Build(doc, nil, policy)
	require.Empty(t, diagnostics)

	minBytes := math.Inf(1)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, diagnostics = plan.Build(doc, nil, policy)
		runtime.ReadMemStats(&after)
		require.Empty(t, diagnostics)
		minBytes = min(minBytes, float64(after.TotalAlloc-before.TotalAlloc))
	}
	return minBytes
}

// buildBytesAround averages buildBytes, of the document and policy makeInput
// returns for each size, across four sizes spread evenly across one doubling
// from baseSize so map and slice doubling steps cancel out.
func buildBytesAround(t *testing.T, baseSize int, makeInput func(size int) (*ir.Document, plan.Policy),
	check func(t *testing.T, size int, built *plan.Plan),
) float64 {
	t.Helper()
	const spread = 4
	var total float64
	for step := range spread {
		size := int(math.Round(float64(baseSize) * math.Exp2(float64(step)/spread)))
		doc, policy := makeInput(size)
		check(t, size, build(t, doc, policy))
		total += buildBytes(t, doc, policy) / spread
	}
	return total
}

// underZeroPolicy returns makeDoc's document for each size under the zero
// policy.
func underZeroPolicy(makeDoc func(size int) *ir.Document) func(size int) (*ir.Document, plan.Policy) {
	return func(size int) (*ir.Document, plan.Policy) { return makeDoc(size), plan.Policy{} }
}

// TestBuild_SharedChainsCostLinearBytes holds plan.Build to linear byte growth
// across three shared-chain shapes — sensitivity, alias-flattening and
// decorator — pinning that typePlans reuses its shared readers across types.
// It does not run in parallel because MemStats is process-wide.
func TestBuild_SharedChainsCostLinearBytes(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	chainID := func(prefix string, index int) ir.TypeID {
		return ir.TypeID(fmt.Sprintf("type/%s%04d", prefix, index))
	}
	shapes := []struct {
		name    string
		makeDoc func(size int) *ir.Document
		check   func(t *testing.T, size int, built *plan.Plan)
	}{
		{
			name: "sensitivity chain",
			makeDoc: func(size int) *ir.Document {
				secret := irtest.ScalarOf("type/secret", "")
				secret.Sensitive = true
				doc := irtest.DocOf(secret)
				for index := range size {
					next := ir.TypeID("type/secret")
					if index+1 < size {
						next = chainID("s", index+1)
					}
					doc.Types[chainID("s", index)] = irtest.ScalarOf(chainID("s", index), next)
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, size+1)
				require.True(t, built.Types[chainID("s", 0)].Sensitive)
			},
		},
		{
			name: "alias chain across models",
			makeDoc: func(size int) *ir.Document {
				base := irtest.ModelOf("type/base", func(model *ir.Model) {
					model.Properties = []ir.Property{property(model.ID, "id", nil)}
				})
				doc := irtest.DocOf(base)
				for index := range size {
					next := base.ID
					if index+1 < size {
						next = chainID("a", index+1)
					}
					doc.Types[chainID("a", index)] = irtest.ScalarOf(chainID("a", index), next)
				}
				head := chainID("a", 0)
				for index := range size {
					modelID := chainID("m", index)
					doc.Types[modelID] = irtest.ModelOf(modelID, func(model *ir.Model) {
						model.Base = &ir.TypeRef{Target: head}
					})
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, 2*size+1)
				require.Equal(t, []ir.PropertyID{"type/base/id"}, built.Types[chainID("m", 0)].Flattened)
			},
		},
		{
			name: "decorator chain",
			makeDoc: func(size int) *ir.Document {
				doc := irtest.DocOf(&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
				for index := range size {
					next := ir.TypeID("type/string")
					if index+1 < size {
						next = chainID("d", index+1)
					}
					doc.Types[chainID("d", index)] = decorator(chainID("d", index), next)
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, size+1)
				require.Equal(t, ir.TypeID("type/string"), built.Types[chainID("d", 0)].Alias)
			},
		},
	}

	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			sizes := [3]int{64, 128, 256}
			var bytes [3]float64
			for index, baseSize := range sizes {
				bytes[index] = buildBytesAround(t, baseSize, underZeroPolicy(shape.makeDoc), shape.check)
			}
			costtest.AssertMarginalGrowth(t, sizes, bytes, "bytes")
		})
	}
}

// fallbackKind is one kind of member value an enum's bounds can refuse, for
// TestBuild_FindsTheFallbackByItsWireName.
type fallbackKind struct {
	name      string
	valueType ir.PrimitiveKind
	refused   ir.Value
	kept      ir.Value
	bounds    *ir.Constraints
	// text is refused's wire text, and respelled another text naming it by
	// value; "" where none does.
	text, respelled string
}

// fallbackSpelling is one way a FallbackMember can spell a member, and whether
// it names that member, for TestBuild_FindsTheFallbackByItsWireName.
type fallbackSpelling struct {
	label, fallback string
	names           bool
}

// fallbackKinds returns every kind of member value an enum's bounds can
// refuse. A bool or null member no bound refuses, so a fallback naming it
// stays effective whatever it is spelled, and it has no row.
func fallbackKinds() []fallbackKind {
	maxLength, maxNumber := int64(3), ir.BigVal("10")
	byLength := &ir.Constraints{MaxLength: &maxLength}
	return []fallbackKind{
		{"string", ir.PrimitiveString, ir.Value{Kind: ir.ValueString, String: "toolong"},
			ir.Value{Kind: ir.ValueString, String: "ok"}, byLength, "toolong", ""},
		{"symbol", ir.PrimitiveString, ir.Value{Kind: ir.ValueSymbol, String: "toolong"},
			ir.Value{Kind: ir.ValueSymbol, String: "ok"}, byLength, "toolong", ""},
		{"number", ir.PrimitiveNumber, ir.Value{Kind: ir.ValueNumber, Number: "15"},
			ir.Value{Kind: ir.ValueNumber, Number: "5"}, &ir.Constraints{Max: &maxNumber}, "15", "15.0"},
		{"bytes", ir.PrimitiveBytes, ir.Value{Kind: ir.ValueBytes, Bytes: []byte{0xfb, 0xff, 0xfe, 0x00}},
			ir.Value{Kind: ir.ValueBytes, Bytes: []byte("ab")}, byLength, "+//+AA==", ""},
	}
}

// TestBuild_FindsTheFallbackByItsWireName sweeps how a FallbackMember can
// spell the member its enum's bounds refuse: over each kind fallbackKinds
// gives, the member with and without a WireName, and both orders of the
// members. A spelling naming it, as ir.EnumMemberNamed reads one, leaves no
// effective fallback, so OpenEnums opens the enum; any other leaves one
// naming no member, which keeps it closed (GitHub #2527).
func TestBuild_FindsTheFallbackByItsWireName(t *testing.T) {
	t.Parallel()
	for _, kind := range fallbackKinds() {
		for _, wireName := range []string{"", "UNK"} {
			wireForm := kind.text
			if wireName != "" {
				wireForm = wireName
			}
			spellings := []fallbackSpelling{
				{"its wire name", wireForm, true},
				{"its value's text", kind.text, wireName == ""},
				{"its source name", "refused_member", false},
				{"another name", "missing", false},
			}
			if kind.respelled != "" {
				spellings = append(spellings,
					fallbackSpelling{"its value respelled", kind.respelled, wireName == ""},
					fallbackSpelling{"its value signed, as JSON writes no number", "+" + kind.text, false})
			}
			otherCase := strings.ToUpper(wireForm)
			if otherCase == wireForm {
				otherCase = strings.ToLower(wireForm)
			}
			if otherCase != wireForm {
				spellings = append(spellings, fallbackSpelling{"its wire name in another case", otherCase, false})
			}
			for _, spelling := range spellings {
				for _, reversed := range []bool{false, true} {
					name := fmt.Sprintf("%s, WireName %q, %s, members reversed %t", kind.name, wireName, spelling.label, reversed)
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						members := []ir.EnumMember{
							{ID: "enum-member/subject/refused", Name: ir.NamingFor("refused_member"), WireName: wireName,
								Value: kind.refused},
							{ID: "enum-member/subject/kept", Name: ir.NamingFor("kept_member"), Value: kind.kept},
						}
						if reversed {
							slices.Reverse(members)
						}
						enum := &ir.Enum{ID: "type/subject", Closed: true, ValueType: kind.valueType, Members: members,
							FallbackMember: spelling.fallback, Constraints: kind.bounds}

						got := build(t, irtest.DocOf(enum), plan.Policy{OpenEnums: true}).Types[enum.ID]

						assert.Equal(t, spelling.names, got.Open, "fallback %q", spelling.fallback)
					})
				}
			}
		}
	}
}

// TestBuild_JudgesEveryEnumThroughOnePatternBudget pins that one admission
// reader judges each enum of a document in type-ID order, through one pattern
// compile budget: once the enums before it spend that, an enum's pattern goes
// unjudged, its member survives and OpenEnums opens it, where judged alone it
// stays closed (GitHub #2526).
func TestBuild_JudgesEveryEnumThroughOnePatternBudget(t *testing.T) {
	t.Parallel()
	const enums = 60
	enumOf := func(i int) *ir.Enum {
		return &ir.Enum{
			ID: ir.TypeID(fmt.Sprintf("type/enum%02d", i)), Closed: true, ValueType: ir.PrimitiveString,
			Members:     []ir.EnumMember{{ID: "enum-member/x", Value: ir.Value{Kind: ir.ValueString, String: "x"}}},
			Constraints: &ir.Constraints{Pattern: fmt.Sprintf("^%02d[a-z]{1000}$", i)},
		}
	}
	doc := &ir.Document{Types: ir.TypeRegistry{}}
	for i := range enums {
		doc.Types[enumOf(i).ID] = enumOf(i)
	}
	policy := plan.Policy{OpenEnums: true}

	built := build(t, doc, policy)
	alone := build(t, irtest.DocOf(enumOf(enums-1)), policy)

	assert.False(t, built.Types[enumOf(0).ID].Open, "the first enum's pattern is judged and refuses its member")
	assert.True(t, built.Types[enumOf(enums-1).ID].Open, "the last enum's pattern goes unjudged")
	assert.False(t, alone.Types[enumOf(enums-1).ID].Open, "judged alone, the last enum's pattern refuses its member")
}
