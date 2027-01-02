// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"go/types"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// wired is a property named id on the wire as wire.
func wired(id ir.PropertyID, wire string) ir.Property { return ir.Property{ID: id, WireName: wire} }

// mandatory is wired, Required.
func mandatory(id ir.PropertyID, wire string) ir.Property {
	property := wired(id, wire)
	property.Required = true
	return property
}

// owning builds the model id declaring properties, shaped further by mutate.
func owning(id ir.TypeID, mutate func(*ir.Model), properties ...ir.Property) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) {
		model.Properties = properties
		if mutate != nil {
			mutate(model)
		}
	})
}

// based sets a model's Base to target.
func based(target ir.TypeID) func(*ir.Model) {
	return func(model *ir.Model) { model.Base = &ir.TypeRef{Target: target} }
}

// mixing sets a model's Mixins to targets.
func mixing(targets ...ir.TypeID) func(*ir.Model) {
	return func(model *ir.Model) { model.Mixins = irtest.RefsTo(targets...) }
}

// TestFlattenedProperties_ReadsEveryCompositionField holds the flattening to
// following each field of ir.Model that holds a TypeRef, read off its
// declaration: those fields are Base, Implements and Mixins, and a model
// naming one parent through each reads all three. A field added beside them is
// an entry FlattenedProperties, ExposedProperties, Supertypes and the irfacts
// indexes must read too, or is none: the failure asks which.
func TestFlattenedProperties_ReadsEveryCompositionField(t *testing.T) {
	t.Parallel()
	model, err := irDecls(t).Named("Model")
	require.NoError(t, err)
	st, ok := model.Underlying().(*types.Struct)
	require.True(t, ok, "ir.Model is a struct")
	var refs []string
	for field := range st.Fields() {
		if holdsTypeRef(field.Type()) {
			refs = append(refs, field.Name())
		}
	}
	require.Equal(t, []string{"Base", "Implements", "Mixins"}, refs,
		"a Model field holding a TypeRef is a composition entry every composition walk reads, or it is not one")

	doc := irtest.DocOf(
		owning("m", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "b"}
			model.Implements = irtest.RefsTo("i")
			model.Mixins = irtest.RefsTo("x")
		}),
		owning("b", nil, wired("b.p", "b")),
		owning("i", nil, wired("i.p", "i")),
		owning("x", nil, wired("x.p", "x")),
	)
	assert.Equal(t, []string{"b.p@b", "i.p@i", "x.p@x"}, flatLines(ir.FlattenedProperties(doc.Types, "m")),
		"the flattening follows each of the three")
}

// holdsTypeRef reports whether typ is ir.TypeRef, a pointer to one or a slice
// of them.
func holdsTypeRef(typ types.Type) bool {
	switch u := typ.(type) {
	case *types.Pointer:
		typ = u.Elem()
	case *types.Slice:
		typ = u.Elem()
	default:
		// A TypeRef held directly, or a type holding none.
	}
	named, ok := types.Unalias(typ).(*types.Named)
	return ok && named.Obj().Name() == "TypeRef" && named.Obj().Pkg().Path() == "github.com/dexpace/morphic/ir"
}

func TestFlattenedProperties_LayoutOrder(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		owning("m", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "b"}
			model.Implements = irtest.RefsTo("i")
			model.Mixins = irtest.RefsTo("x", "y")
		}, wired("m.1", "m1"), wired("m.2", "m2")),
		owning("b", based("bb"), wired("b.1", "b1")),
		owning("bb", nil, wired("bb.1", "bb1")),
		owning("i", nil, wired("i.1", "i1")),
		owning("x", nil, wired("x.1", "x1")),
		owning("y", nil, wired("y.1", "y1")),
	)
	assert.Equal(t, []string{"bb.1@bb", "b.1@b", "i.1@i", "x.1@x", "y.1@y", "m.1@m", "m.2@m"},
		flatLines(ir.FlattenedProperties(doc.Types, "m")),
		"what a model composes comes first, depth first, Base then Implements then Mixins, its own last")
}

func TestFlattenedProperties_Override(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		doc  *ir.Document
		want []string
	}{
		{
			name: "an own declaration overrides an inherited one in its place",
			doc: irtest.DocOf(
				owning("m", based("b"), wired("m.name", "name")),
				owning("b", nil, wired("b.id", "id"), wired("b.name", "name"), wired("b.at", "at")),
			),
			want: []string{"b.id@b", "m.name@m < b.name@b", "b.at@b"},
		},
		{
			name: "a nearer ancestor overrides a farther one",
			doc: irtest.DocOf(
				owning("m", based("b")),
				owning("b", based("a"), wired("b.x", "x")),
				owning("a", nil, wired("a.x", "x")),
			),
			want: []string{"b.x@b < a.x@a"},
		},
		{
			name: "a later entry naming an ancestor of an earlier one overrides nothing",
			doc: irtest.DocOf(
				owning("m", mixing("b", "a")),
				owning("b", based("a"), wired("b.x", "x")),
				owning("a", nil, wired("a.x", "x")),
			),
			want: []string{"b.x@b < a.x@a"},
		},
		{
			name: "a mixin composing the base overrides the base",
			doc: irtest.DocOf(
				owning("m", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "a"}; model.Mixins = irtest.RefsTo("b") }),
				owning("b", based("a"), wired("b.x", "x")),
				owning("a", nil, wired("a.x", "x")),
			),
			want: []string{"b.x@b < a.x@a"},
		},
		{
			name: "of two unrelated declarations the later conjunct wins",
			doc: irtest.DocOf(
				owning("m", func(model *ir.Model) {
					model.Base = &ir.TypeRef{Target: "a"}
					model.Implements = irtest.RefsTo("i")
					model.Mixins = irtest.RefsTo("b", "c")
				}),
				owning("a", nil, wired("a.x", "x")),
				owning("i", nil, wired("i.x", "x")),
				owning("b", nil, wired("b.x", "x")),
				owning("c", nil, wired("c.x", "x")),
			),
			want: []string{"c.x@c < a.x@a < i.x@i < b.x@b"},
		},
		{
			name: "a mixin overrides what the base inherits from farther up",
			doc: irtest.DocOf(
				owning("m", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "a"}; model.Mixins = irtest.RefsTo("b") }),
				owning("a", based("z"), wired("a.x", "x")),
				owning("z", nil, wired("z.x", "x"), wired("z.y", "y")),
				owning("b", nil, wired("b.y", "y")),
			),
			want: []string{"a.x@a < z.x@z", "b.y@b < z.y@z"},
		},
		{
			name: "a wire name is the source name where no WireName is set",
			doc: irtest.DocOf(
				owning("m", based("b"), ir.Property{ID: "m.id", Name: ir.Naming{Source: "id"}}),
				owning("b", nil, wired("b.id", "id"), ir.Property{ID: "b.ident", Name: ir.Naming{Source: "id"}, WireName: "ident"}),
			),
			want: []string{"m.id@m < b.id@b", "b.ident@b"},
		},
		{
			name: "a per-format name or an alias neither joins members nor splits one",
			doc: irtest.DocOf(
				owning("m", based("b"),
					ir.Property{ID: "m.x", WireName: "x", WireNameByFormat: map[string]string{"application/xml": "Ex"}},
					wired("m.y", "y")),
				owning("b", nil, ir.Property{
					ID: "b.x", WireName: "x", Name: ir.Naming{Aliases: []string{"y"}},
					WireNameByFormat: map[string]string{"application/xml": "X"},
				}),
			),
			want: []string{"m.x@m < b.x@b", "m.y@m"},
		},
		{
			name: "the empty wire name is a name like any other",
			doc: irtest.DocOf(
				owning("m", based("b"), wired("m.empty", "")),
				owning("b", nil, wired("b.empty", "")),
			),
			want: []string{"m.empty@m < b.empty@b"},
		},
		{
			name: "own declarations sharing a wire name are one member",
			doc:  irtest.DocOf(owning("m", nil, wired("m.a", "x"), wired("m.b", "y"), wired("m.c", "x"))),
			want: []string{"m.c@m < m.a@m", "m.b@m"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, flatLines(ir.FlattenedProperties(tc.doc.Types, "m")))
		})
	}
}

func TestFlattenedProperties_APropertySeveralModelsDeclareIsOneDeclaration(t *testing.T) {
	t.Parallel()
	shared := wired("property/shared", "x")
	doc := irtest.DocOf(
		owning("m", mixing("a", "b", "c")),
		owning("a", nil, shared),
		owning("b", nil, wired("b.x", "x")),
		owning("c", nil, shared),
		owning("n", mixing("a", "c"), shared),
		owning("o", mixing("a", "c", "b")),
	)
	assert.Equal(t, []string{"property/shared@c < b.x@b"}, flatLines(ir.FlattenedProperties(doc.Types, "m")),
		"the declaration read last takes the member, and one it shares an ID with is not overridden by it")
	assert.Equal(t, []string{"property/shared@n"}, flatLines(ir.FlattenedProperties(doc.Types, "n")),
		"three readings of one property are one declaration")
	assert.Equal(t, []string{"b.x@b < property/shared@a"}, flatLines(ir.FlattenedProperties(doc.Types, "o")),
		"an overridden declaration read twice is listed once, at its first reading")
}

func TestFlattenedProperties_Required(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		doc        *ir.Document
		want       []string
		undeclared []string
	}{
		{
			name: "a member is required where its declaration says so",
			doc:  irtest.DocOf(owning("m", nil, mandatory("m.a", "a"), wired("m.b", "b"))),
			want: []string{"m.a@m required", "m.b@m"},
		},
		{
			name: "a requirement an overridden declaration states still holds",
			doc: irtest.DocOf(
				owning("m", based("b"), wired("m.id", "id")),
				owning("b", nil, mandatory("b.id", "id")),
			),
			want: []string{"m.id@m < b.id@b required"},
		},
		{
			name: "a RequiredProperties names an inherited member, or a sibling's",
			doc: irtest.DocOf(
				owning("m", func(model *ir.Model) {
					model.Mixins = irtest.RefsTo("a", "b")
					model.RequiredProperties = []string{"a"}
				}),
				owning("a", func(model *ir.Model) { model.RequiredProperties = []string{"b"} }, wired("a.a", "a")),
				owning("b", nil, wired("b.b", "b"), wired("b.c", "c")),
			),
			want: []string{"a.a@a required", "b.b@b required", "b.c@b"},
		},
		{
			name: "a RequiredProperties naming no member is undeclared, once, in layout order",
			doc: irtest.DocOf(
				owning("m", func(model *ir.Model) {
					model.Base = &ir.TypeRef{Target: "b"}
					model.RequiredProperties = []string{"z", "y", "k"}
				}),
				owning("b", func(model *ir.Model) { model.RequiredProperties = []string{"y", "k", "y"} }, wired("b.k", "k")),
			),
			want:       []string{"b.k@b required"},
			undeclared: []string{"y", "z"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			flattening := ir.FlattenedProperties(tc.doc.Types, "m")
			assert.Equal(t, tc.want, flatLines(flattening))
			assert.Equal(t, tc.undeclared, flattening.Undeclared)
		})
	}
}

// typed is wired, of the type target.
func typed(id ir.PropertyID, wire string, target ir.TypeID) ir.Property {
	property := wired(id, wire)
	property.Type = ir.TypeRef{Target: target}
	return property
}

// redacted is wired, Secret.
func redacted(id ir.PropertyID, wire string) ir.Property {
	property := wired(id, wire)
	property.Secret = true
	return property
}

// sensitiveScalar is a Sensitive string scalar.
func sensitiveScalar(id ir.TypeID) *ir.Scalar {
	scalar := irtest.ScalarOf(id, "type/primitive/string")
	scalar.Sensitive = true
	return scalar
}

func TestFlattenedProperties_Secret(t *testing.T) {
	t.Parallel()
	var typedNil *ir.Model
	cases := []struct {
		name string
		doc  *ir.Document
		want []string
	}{
		{
			name: "a redaction an overridden declaration asks for still holds",
			doc: irtest.DocOf(
				owning("m", based("b"), wired("m.id", "id")),
				owning("b", nil, redacted("b.id", "id")),
			),
			want: []string{"m.id@m < b.id@b secret"},
		},
		{
			name: "a declaration whose type is sensitive asks for redaction",
			doc: irtest.DocOf(
				owning("m", mixing("a", "b")),
				owning("a", nil, typed("a.tok", "tok", "pw")),
				owning("b", nil, typed("b.tok", "tok", "type/primitive/string")),
				sensitiveScalar("pw"),
			),
			want: []string{"b.tok@b < a.tok@a secret"},
		},
		{
			name: "sensitivity is shared by every type whose Base reaches it, however often it is asked",
			doc: irtest.DocOf(
				owning("m", nil, typed("m.s", "s", "s2"), typed("m.t", "t", "s1"), typed("m.sub", "sub", "sub")),
				irtest.ScalarOf("s2", "s1"), irtest.ScalarOf("s1", "s0"), sensitiveScalar("s0"),
				owning("sub", based("sup")), irtest.ModelOf("sup", func(model *ir.Model) { model.Sensitive = true }),
			),
			want: []string{"m.s@m secret", "m.t@m secret", "m.sub@m secret"},
		},
		{
			name: "a type nothing sensitive reaches, or the registry lacks, asks for none, however often it is asked",
			doc: irtest.DocOf(
				owning("m", nil, typed("m.c", "c", "c1"), typed("m.d", "d", "c2"), typed("m.l", "l", "list"),
					typed("m.gone", "gone", "missing"), typed("m.nil", "nil", "nil")),
				irtest.ScalarOf("c1", "c2"), irtest.ScalarOf("c2", "c1"),
				&ir.List{ID: "list", ElementType: ir.TypeRef{Target: "pw"}},
				sensitiveScalar("pw"),
			),
			want: []string{"m.c@m", "m.d@m", "m.l@m", "m.gone@m", "m.nil@m"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.doc.Types["nil"] = typedNil
			assert.Equal(t, tc.want, flatLines(ir.FlattenedProperties(tc.doc.Types, "m")))
		})
	}
}

// deprecatedBy is wired, deprecated with its own ID as the message.
func deprecatedBy(id ir.PropertyID, wire string) ir.Property {
	property := wired(id, wire)
	property.Deprecation = &ir.Deprecation{Message: string(id)}
	return property
}

func TestFlattenedProperties_Deprecation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		doc  *ir.Document
		want []string
	}{
		{
			name: "a deprecation an overridden declaration states still holds",
			doc: irtest.DocOf(
				owning("m", mixing("m1", "m2")),
				owning("m1", nil, deprecatedBy("m1.f", "f")), owning("m2", nil, wired("m2.f", "f")),
			),
			want: []string{"m2.f@m2 < m1.f@m1 deprecated m1.f"},
		},
		{
			name: "the taken declaration's own deprecation is the one carried",
			doc: irtest.DocOf(
				owning("m", based("b"), deprecatedBy("m.f", "f")), owning("b", nil, deprecatedBy("b.f", "f")),
			),
			want: []string{"m.f@m < b.f@b deprecated m.f"},
		},
		{
			name: "else the last declaration read to state one",
			doc: irtest.DocOf(
				owning("m", mixing("a", "b", "c")),
				owning("a", nil, deprecatedBy("a.f", "f")), owning("b", nil, deprecatedBy("b.f", "f")),
				owning("c", nil, wired("c.f", "f")),
			),
			want: []string{"c.f@c < a.f@a < b.f@b deprecated b.f"},
		},
		{
			name: "no declaration stating one deprecates nothing",
			doc:  irtest.DocOf(owning("m", based("b"), wired("m.f", "f")), owning("b", nil, wired("b.f", "f"))),
			want: []string{"m.f@m < b.f@b"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, flatLines(ir.FlattenedProperties(tc.doc.Types, "m")))
		})
	}
}

func TestFlattenedProperties_ReadsThroughAliasScalars(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ScalarOf("root", "m"),
		owning("m", based("alias1"), wired("m.a", "a")),
		irtest.ScalarOf("alias1", "alias2"),
		irtest.ScalarOf("alias2", "b"),
		owning("b", mixing("alias2"), wired("b.a", "a"), wired("b.b", "b")),
	)
	flattening := ir.FlattenedProperties(doc.Types, "root")
	assert.Equal(t, []string{"m.a@m < b.a@b", "b.b@b"}, flatLines(flattening),
		"a root, a Base and a Mixin naming an alias scalar each read the model it names")
	assert.Empty(t, flattening.Unflattened, "an alias read a second time still names its model")
}

func TestFlattenedProperties_Unflattened(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		owning("m", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "uuid"}
			model.Implements = []ir.TypeRef{{}, {Target: "u"}}
			model.Mixins = irtest.RefsTo("x", "enum", "ghost", "nil", "cycle1", "holey", "uuid", "e2")
		}, wired("m.a", "a")),
		irtest.ScalarOf("uuid", "string"),
		&ir.Primitive{ID: "string", PrimitiveKind: ir.PrimitiveString},
		&ir.Union{ID: "u"},
		owning("x", mixing("deep"), wired("x.a", "a")),
		&ir.Map{ID: "deep"},
		&ir.Enum{ID: "enum"},
		irtest.ScalarOf("cycle1", "cycle2"),
		irtest.ScalarOf("cycle2", "cycle1"),
		&ir.Scalar{ID: "holey", Base: &ir.TypeRef{}},
		irtest.ScalarOf("e2", "enum"),
	)
	doc.Types["nil"] = (*ir.Model)(nil)
	flattening := ir.FlattenedProperties(doc.Types, "m")
	assert.Equal(t, []ir.TypeID{"uuid", "u", "deep", "enum", "ghost", "nil", "cycle1", "holey", "e2"}, flattening.Unflattened,
		"each entry naming no model is listed as written, once, as the walk reads it, however deep")
	assert.Equal(t, []string{"m.a@m < x.a@x"}, flatLines(flattening), "and the models beside them are flattened")
	assert.Empty(t, flattening.Undeclared)
}

func TestFlattenedProperties_NoModelHasAnEmptyShape(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		irtest.ScalarOf("opaque", ""),
		irtest.ScalarOf("toEnum", "enum"),
		&ir.Enum{ID: "enum"},
		irtest.ScalarOf("loop", "loop"),
		&ir.Primitive{ID: "string", PrimitiveKind: ir.PrimitiveString},
	)
	doc.Types["nil"] = (*ir.Model)(nil)
	for _, root := range []ir.TypeID{"missing", "", "opaque", "toEnum", "enum", "loop", "string", "nil"} {
		assert.Equal(t, ir.FlattenedModel{}, ir.FlattenedProperties(doc.Types, root), "root %q", root)
	}
	assert.Equal(t, ir.FlattenedModel{}, ir.FlattenedProperties(nil, "m"), "no registry declares nothing")
	assert.Equal(t, ir.FlattenedModel{}, ir.FlattenedProperties(irtest.DocOf(owning("m", nil)).Types, "m"),
		"a model declaring nothing and composing nothing has no member")
}

func TestFlattenedProperties_CyclicCompositionIsReadToItsFixpoint(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		owning("a", based("b"), wired("a.p", "p")),
		owning("b", mixing("alias"), wired("b.q", "q"), wired("b.p", "p")),
		irtest.ScalarOf("alias", "a"),
		owning("self", based("self"), wired("self.s", "s")),
	)
	assert.Equal(t, []string{"b.q@b", "a.p@a < b.p@b"}, flatLines(ir.FlattenedProperties(doc.Types, "a")),
		"each model of the cycle holds the other's members, read in the order the walk finished them")
	assert.Equal(t, []string{"b.p@b < a.p@a", "b.q@b"}, flatLines(ir.FlattenedProperties(doc.Types, "b")))
	assert.Equal(t, []string{"self.s@self"}, flatLines(ir.FlattenedProperties(doc.Types, "self")),
		"a model composing itself reads itself once")
}

// TestFlattenedProperties_ACycleIsReadAfterWhatItComposes holds a model on a
// cycle through the root to overriding a model the cycle composes. The walk
// meets c before x, and c's entry back to the root is one it is already on, so
// c finishes first; read in finishing order, x would override c, though c
// composes x through the root and x composes nothing. The cycle may be longer
// than one entry: in s's, a reaches the root only through b, and waits for it
// as b does.
func TestFlattenedProperties_ACycleIsReadAfterWhatItComposes(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		owning("r", func(model *ir.Model) { model.Implements = irtest.RefsTo("c"); model.Mixins = irtest.RefsTo("x") }),
		owning("c", based("r"), wired("c.k", "k")),
		owning("x", nil, wired("x.k", "k"), wired("x.j", "j")),
		owning("s", func(model *ir.Model) { model.Implements = irtest.RefsTo("a"); model.Mixins = irtest.RefsTo("x") }),
		owning("a", based("b"), wired("a.j", "j")),
		owning("b", based("s"), wired("b.k", "k")),
	)
	assert.Equal(t, []string{"c.k@c < x.k@x", "x.j@x"}, flatLines(ir.FlattenedProperties(doc.Types, "r")))
	assert.Equal(t, []string{"b.k@b < x.k@x", "a.j@a < x.j@x"}, flatLines(ir.FlattenedProperties(doc.Types, "s")))
}

// TestFlattenedProperties_AModelReadEarlierHoldsNothingBack holds a model an
// entry names after the walk has read it to being skipped: it composes no
// model still on the walk's way, so the model naming it is read when it
// finishes, before the conjuncts after it.
func TestFlattenedProperties_AModelReadEarlierHoldsNothingBack(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		owning("r", mixing("a", "b", "c")),
		owning("a", nil, wired("a.j", "j")),
		owning("b", based("a"), wired("b.k", "k")),
		owning("c", nil, wired("c.k", "k")),
	)
	assert.Equal(t, []string{"a.j@a", "c.k@c < b.k@b"}, flatLines(ir.FlattenedProperties(doc.Types, "r")),
		"b is read before c, so the later conjunct's declaration wins")
}

func TestFlattenedProperties_PointsIntoTheRegistry(t *testing.T) {
	t.Parallel()
	b := owning("b", nil, deprecatedBy("b.x", "x"), wired("b.y", "y"))
	model := owning("m", based("b"), wired("m.x", "x"))
	flattening := ir.FlattenedProperties(irtest.DocOf(model, b).Types, "m")
	require.Len(t, flattening.Properties, 2)
	assert.Same(t, &model.Properties[0], flattening.Properties[0].Property, "the member takes the declaration itself, not a copy")
	require.Len(t, flattening.Properties[0].Overridden, 1)
	assert.Same(t, &b.Properties[0], flattening.Properties[0].Overridden[0].Property)
	assert.Same(t, b.Properties[0].Deprecation, flattening.Properties[0].Deprecation, "and the deprecation it carries")
	assert.Same(t, &b.Properties[1], flattening.Properties[1].Property)
}

// TestFlattenedProperties_WorkGrowsLinearly holds the steps one walk takes
// (FlattenSteps) to linear growth around three sizes on four shapes: an alias
// chain every entry names, and a Base chain, ending at a Sensitive type or
// back at its head, that every declaration's type heads, which a walk reading
// the chain per entry or declaration makes quadratic; and a lattice, which a
// walk entering a model again per path makes exponential.
func TestFlattenedProperties_WorkGrowsLinearly(t *testing.T) {
	t.Parallel()
	shapes := map[string]func(n int) (ir.TypeRegistry, ir.TypeID){
		// n entries each naming the head of one alias chain n long.
		"a chain of aliases named by every entry": func(count int) (ir.TypeRegistry, ir.TypeID) {
			doc := irtest.DocOf(owning("end", nil, wired("end.p", "p")))
			for i := range count {
				doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
			}
			doc.Types[scalarAt(count)] = irtest.ScalarOf(scalarAt(count), "end")
			heads := make([]ir.TypeID, count)
			for i := range heads {
				heads[i] = scalarAt(0)
			}
			doc.Types["m"] = owning("m", mixing(heads...))
			return doc.Types, "m"
		},
		// n declarations each typed at the head of one scalar chain n long,
		// ending at a Sensitive scalar.
		"a chain to a sensitive type every declaration's type heads": func(count int) (ir.TypeRegistry, ir.TypeID) {
			return redactionChain(count, sensitiveScalar(scalarAt(count)))
		},
		// The same, the chain's end leading back to its head.
		"a cycle of scalars every declaration's type enters": func(count int) (ir.TypeRegistry, ir.TypeID) {
			return redactionChain(count, irtest.ScalarOf(scalarAt(count), scalarAt(0)))
		},
		// n levels of two models, each composing both of the level below.
		"a lattice every path of which reaches the bottom": func(count int) (ir.TypeRegistry, ir.TypeID) {
			doc := irtest.DocOf()
			level := func(i int, side string) ir.TypeID { return ir.TypeID(fmt.Sprintf("l%04d%s", i, side)) }
			for i := range count {
				for _, side := range []string{"a", "b"} {
					doc.Types[level(i, side)] = owning(level(i, side), mixing(level(i+1, "a"), level(i+1, "b")),
						wired(ir.PropertyID(level(i, side)), "x"))
				}
			}
			doc.Types[level(count, "a")] = owning(level(count, "a"), nil)
			doc.Types[level(count, "b")] = owning(level(count, "b"), nil)
			return doc.Types, level(0, "a")
		},
	}
	for name, build := range shapes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var steps [3]int
			for k, n := range []int{100, 200, 400} {
				types, root := build(n)
				steps[k] = ir.FlattenSteps(types, root)
			}
			assert.LessOrEqual(t, steps[2]-steps[1], 2*(steps[1]-steps[0])+8,
				"steps around 100, 200, 400 grow linearly: %v", steps)
		})
	}
}

// TestFlattenedProperties_StepsCountEachTypeARedactionReads holds FlattenSteps
// to the walk a redaction takes, which TestFlattenedProperties_WorkGrowsLinearly
// sees only through it: a declaration typed at the head of ten scalars costs
// ten steps more than one typed at a type the registry lacks.
func TestFlattenedProperties_StepsCountEachTypeARedactionReads(t *testing.T) {
	t.Parallel()
	steps := func(target ir.TypeID) int {
		doc := irtest.DocOf(owning("m", nil, typed("m.p", "p", target)))
		for i := range 10 {
			doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
		}
		return ir.FlattenSteps(doc.Types, "m")
	}

	assert.Equal(t, steps("missing")+10, steps(scalarAt(0)), "each scalar a redaction reads through is a step")
}

// TestFlattenedProperties_StepsCountEachAliasAnEntryReadsOnce holds
// FlattenSteps to a step for each alias scalar an entry is read through, each
// once a walk: a Base at the head of n aliases costs n steps more than one
// naming the end, and a second entry naming the head again costs what one
// naming the end does, past the 64 hops a walk once read.
func TestFlattenedProperties_StepsCountEachAliasAnEntryReadsOnce(t *testing.T) {
	t.Parallel()
	steps := func(count int, entries ...ir.TypeID) int {
		doc := irtest.DocOf(owning("end", nil, wired("end.p", "p")), owning("m", mixing(entries...)))
		for i := range count {
			doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
		}
		doc.Types[scalarAt(count)] = irtest.ScalarOf(scalarAt(count), "end")
		return ir.FlattenSteps(doc.Types, "m")
	}
	for _, n := range []int{0, 1, 5, 70} {
		assert.Equal(t, steps(n, "end")+n+1, steps(n, scalarAt(0)), "%d aliases above the last: each a step", n)
		assert.Equal(t, steps(n, scalarAt(0), "end"), steps(n, scalarAt(0), scalarAt(0)), "%d: a chain read twice costs it once", n)
	}
}

// scalarAt is the ID of the i-th scalar of a chain.
func scalarAt(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("s%04d", i)) }

// redactionChain returns the registry and root of a model declaring n
// properties, each typed at the head of a chain of n scalars leading to end.
func redactionChain(count int, end *ir.Scalar) (ir.TypeRegistry, ir.TypeID) {
	doc := irtest.DocOf(end)
	for i := range count {
		doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
	}

	properties := make([]ir.Property, count)
	for i := range properties {
		properties[i] = typed(ir.PropertyID(fmt.Sprintf("p%04d", i)), fmt.Sprintf("w%04d", i), scalarAt(0))
	}
	doc.Types["m"] = owning("m", nil, properties...)

	return doc.Types, "m"
}

// sharedBaseAliasChain returns a registry holding a base model declaring "a",
// a chain of size+1 alias scalars ending at it, and size models whose Base
// names the chain's head, along with those models' IDs.
func sharedBaseAliasChain(size int) (ir.TypeRegistry, []ir.TypeID) {
	doc := irtest.DocOf(owning("base", nil, wired("base.a", "a")))
	for i := range size {
		doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
	}
	doc.Types[scalarAt(size)] = irtest.ScalarOf(scalarAt(size), "base")
	roots := make([]ir.TypeID, size)
	for i := range size {
		modelID := ir.TypeID(fmt.Sprintf("model-%04d", i))
		roots[i] = modelID
		doc.Types[modelID] = owning(modelID, based(scalarAt(0)))
	}
	return doc.Types, roots
}

// TestFlattenedView_AgreesWithFlattenedProperties holds a shared
// FlattenedView to returning the exact flattening FlattenedProperties
// computes for every root of every composition shape, regardless of root order,
// plus nil-registry and zero-value safety.
func TestFlattenedView_AgreesWithFlattenedProperties(t *testing.T) {
	t.Parallel()
	for name, row := range memberRows() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			roots := []ir.TypeID{"", "missing"}
			for id := range row.types {
				roots = append(roots, id)
			}
			slices.Sort(roots)
			backward := slices.Clone(roots)
			slices.Reverse(backward)

			for _, order := range [][]ir.TypeID{roots, backward} {
				reader := ir.NewFlattenedView(row.types)
				for _, root := range order {
					want := ir.FlattenedProperties(row.types, root)
					got := reader.Flatten(root)
					assert.Empty(t, cmp.Diff(want, got), "root %q (-want +got)", root)
				}
			}
		})
	}
	t.Run("properties typed through a sensitive scalar chain", func(t *testing.T) {
		t.Parallel()
		types := irtest.DocOf(
			sensitiveScalar("type/secret"),
			irtest.ScalarOf("type/alias", "type/secret"),
			&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
			owning("type/model", nil,
				typed("type/model.secret", "secret", "type/alias"),
				typed("type/model.plain", "plain", "type/string"),
			),
		).Types
		reader := ir.NewFlattenedView(types)
		got := reader.Flatten("type/model")
		want := ir.FlattenedProperties(types, "type/model")
		assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
		require.Len(t, got.Properties, 2)
		assert.True(t, got.Properties[0].Secret, "property typed through sensitive scalar chain is redacted")
		assert.False(t, got.Properties[1].Secret, "plain property is not redacted")
	})
	assert.Empty(t, cmp.Diff(ir.FlattenedModel{}, ir.NewFlattenedView(nil).Flatten("type/anything")),
		"a nil registry flattens to an empty shape (-want +got)")
	var zero ir.FlattenedView
	assert.Empty(t, cmp.Diff(ir.FlattenedModel{}, zero.Flatten("type/anything")),
		"a zero reader flattens to an empty shape (-want +got)")
}

// TestFlattenedView_WorkGrowsLinearlyAcrossModels holds repeated Flatten
// calls across models in one registry to linear step growth at n, 2n and 4n on
// shapes that are quadratic when each model walks sensitivity or alias chains
// from scratch.
func TestFlattenedView_WorkGrowsLinearlyAcrossModels(t *testing.T) {
	t.Parallel()
	shapes := map[string]struct {
		build func(size int) (ir.TypeRegistry, []ir.TypeID)
		check func(t *testing.T, flattening ir.FlattenedModel)
	}{
		"models whose properties head one sensitivity chain": {
			build: func(size int) (ir.TypeRegistry, []ir.TypeID) {
				doc := irtest.DocOf(sensitiveScalar(scalarAt(size)))
				for i := range size {
					doc.Types[scalarAt(i)] = irtest.ScalarOf(scalarAt(i), scalarAt(i+1))
				}
				roots := make([]ir.TypeID, size)
				for i := range size {
					modelID := ir.TypeID(fmt.Sprintf("model-%04d", i))
					roots[i] = modelID
					doc.Types[modelID] = owning(modelID, nil,
						typed(ir.PropertyID(fmt.Sprintf("%s.p", modelID)), "p", scalarAt(0)))
				}
				return doc.Types, roots
			},
			check: func(t *testing.T, flattening ir.FlattenedModel) {
				t.Helper()
				require.Len(t, flattening.Properties, 1)
				require.True(t, flattening.Properties[0].Secret)
			},
		},
		"models whose Base heads one alias chain": {
			build: sharedBaseAliasChain,
			check: func(t *testing.T, flattening ir.FlattenedModel) {
				t.Helper()
				require.Len(t, flattening.Properties, 1)
				require.Equal(t, ir.PropertyID("base.a"), flattening.Properties[0].Property.ID)
			},
		},
	}
	for name, shape := range shapes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sizes := [3]int{100, 200, 400}
			var steps [3]int
			for index, size := range sizes {
				types, roots := shape.build(size)
				reader := ir.NewFlattenedView(types)
				for _, root := range roots {
					shape.check(t, reader.Flatten(root))
				}
				steps[index] = reader.Steps()
			}
			costtest.AssertMarginalGrowth(t, sizes, steps, "steps")
		})
	}
}

// ExampleFlattenedProperties lays out an error response composing a success
// envelope and, after it, a failure schema, as an emitter laying out a struct
// reads it: the failure's success overrides the envelope's and stays required,
// the envelope's result is required by the failure's RequiredProperties, and a name no
// member declares is left to the catch-all.
func ExampleFlattenedProperties() {
	reg := ir.TypeRegistry{
		"type/envelope": &ir.Model{ID: "type/envelope", Properties: []ir.Property{
			{ID: "property/envelope/success", WireName: "success", Type: ir.TypeRef{Target: "type/true"}, Required: true},
			{ID: "property/envelope/result", WireName: "result", Type: ir.TypeRef{Target: "type/page"}},
		}},
		"type/failure": &ir.Model{ID: "type/failure", RequiredProperties: []string{"result", "code"}, Properties: []ir.Property{
			{ID: "property/failure/success", WireName: "success", Type: ir.TypeRef{Target: "type/false"}},
			{ID: "property/failure/errors", WireName: "errors", Type: ir.TypeRef{Target: "type/errors"}},
		}},
		"type/response": &ir.Model{ID: "type/response", Mixins: []ir.TypeRef{{Target: "type/envelope"}, {Target: "type/failure"}}},
	}

	flattening := ir.FlattenedProperties(reg, "type/response")
	for _, fp := range flattening.Properties {
		fmt.Printf("%s: %s from %s, required %t, overriding %d\n",
			fp.Property.EffectiveWireName(), fp.Property.Type.Target, fp.Owner, fp.Required, len(fp.Overridden))
	}
	fmt.Println("undeclared:", flattening.Undeclared)
	// Output:
	// success: type/false from type/failure, required true, overriding 1
	// result: type/page from type/envelope, required true, overriding 0
	// errors: type/errors from type/failure, required false, overriding 0
	// undeclared: [code]
}
