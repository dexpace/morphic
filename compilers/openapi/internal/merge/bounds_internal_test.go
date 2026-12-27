// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// inOrders calls check with decls in every order. The declarations keep their
// own pointers, so a result that depends on where one sits fails an order.
func inOrders(t *testing.T, decls []declaration, check func(t *testing.T, ordered []declaration)) {
	t.Helper()
	for _, order := range permutations(len(decls)) {
		ordered := make([]declaration, 0, len(decls))
		for _, i := range order {
			ordered = append(ordered, decls[i])
		}
		check(t, ordered)
	}
}

// propertyBounds is one declaration of a string field per constraint set, each
// at a pointer of its own, whose source fails the test if it is kept.
func propertyBounds(t *testing.T, sets ...*ir.Constraints) []declaration {
	t.Helper()
	decls := make([]declaration, len(sets))
	for i, constraints := range sets {
		decls[i] = nthDecl(i, primitiveRef(ir.PrimitiveString).Target)
		decls[i].property.Constraints = constraints
		decls[i].source = unread(t)
	}
	return decls
}

// TestFold_ABoundTakesItsTightestValueInEveryOrder pins the intersection of a
// keyword several declarations set. The field takes the value holding them all,
// and the others say nothing it does not, so nothing is reported or kept (the
// declarations' sources fail the test if rendered). Three declarations fold in
// every order, with the loosest and tightest in every position: a fold reading
// pairs in order would answer differently for some of them.
func TestFold_ABoundTakesItsTightestValueInEveryOrder(t *testing.T) {
	t.Parallel()
	big := func(v string) *ir.DecimalLiteral { return new(ir.DecimalLiteral(v)) }
	count := func(count int64) *int64 { return new(count) }
	for _, tc := range []struct {
		name string
		sets [3]*ir.Constraints
		want *ir.Constraints
	}{
		{"minimum", [3]*ir.Constraints{{Min: big("1")}, {Min: big("5")}, {Min: big("3")}}, &ir.Constraints{Min: big("5")}},
		{"exclusiveMinimum", [3]*ir.Constraints{{ExclusiveMin: big("1")}, {ExclusiveMin: big("5")}, {ExclusiveMin: big("3")}}, &ir.Constraints{ExclusiveMin: big("5")}},
		{"maximum", [3]*ir.Constraints{{Max: big("9")}, {Max: big("2")}, {Max: big("5")}}, &ir.Constraints{Max: big("2")}},
		{"exclusiveMaximum", [3]*ir.Constraints{{ExclusiveMax: big("9")}, {ExclusiveMax: big("2")}, {ExclusiveMax: big("5")}}, &ir.Constraints{ExclusiveMax: big("2")}},
		{"minLength", [3]*ir.Constraints{{MinLength: count(1)}, {MinLength: count(5)}, {MinLength: count(3)}}, &ir.Constraints{MinLength: count(5)}},
		{"maxLength", [3]*ir.Constraints{{MaxLength: count(9)}, {MaxLength: count(2)}, {MaxLength: count(5)}}, &ir.Constraints{MaxLength: count(2)}},
		{"minItems", [3]*ir.Constraints{{MinItems: count(1)}, {MinItems: count(5)}, {MinItems: count(3)}}, &ir.Constraints{MinItems: count(5)}},
		{"maxItems", [3]*ir.Constraints{{MaxItems: count(9)}, {MaxItems: count(2)}, {MaxItems: count(5)}}, &ir.Constraints{MaxItems: count(2)}},
		{"minProperties", [3]*ir.Constraints{{MinProperties: count(1)}, {MinProperties: count(5)}, {MinProperties: count(3)}}, &ir.Constraints{MinProperties: count(5)}},
		{"maxProperties", [3]*ir.Constraints{{MaxProperties: count(9)}, {MaxProperties: count(2)}, {MaxProperties: count(5)}}, &ir.Constraints{MaxProperties: count(2)}},
		{"multipleOf, each a multiple of the last", [3]*ir.Constraints{{MultipleOf: big("2")}, {MultipleOf: big("12")}, {MultipleOf: big("4")}}, &ir.Constraints{MultipleOf: big("12")}},
		{"multipleOf, no two dividing", [3]*ir.Constraints{{MultipleOf: big("4")}, {MultipleOf: big("6")}, {MultipleOf: big("10")}}, &ir.Constraints{MultipleOf: big("60")}},
		{"uniqueItems", [3]*ir.Constraints{{}, {UniqueItems: true}, {}}, &ir.Constraints{UniqueItems: true}},
		{"a bound beside its exclusive form", [3]*ir.Constraints{{Min: big("1")}, {ExclusiveMin: big("5")}, {Min: big("3")}}, &ir.Constraints{Min: big("3"), ExclusiveMin: big("5")}},
		{"one keyword from each", [3]*ir.Constraints{{MinLength: count(1)}, {MaxLength: count(5)}, {Pattern: "^a$"}}, &ir.Constraints{MinLength: count(1), MaxLength: count(5), Pattern: "^a$"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inOrders(t, propertyBounds(t, tc.sets[:]...), func(t *testing.T, ordered []declaration) {
				t.Helper()
				stubbed, recorded := stubMerger(narrowingRegistry())
				got := stubbed.fold(ordered)

				assert.Equal(t, tc.want, got.Constraints)
				assert.Empty(t, *recorded, "a bound the field implies is no disagreement")
				assert.Empty(t, got.Unmodeled, "and nothing of it is passed over")
			})
		})
	}
}

// TestFold_ABoundLeavesTheDeclarationsItFoldsAlone pins that a fold reads the
// constraints it intersects: a declaration's are shared with whatever else holds it,
// so one tightened in place would change a field the fold never saw.
func TestFold_ABoundLeavesTheDeclarationsItFoldsAlone(t *testing.T) {
	t.Parallel()
	loose, tight := &ir.Constraints{MaxLength: new(int64(9))}, &ir.Constraints{MaxLength: new(int64(2))}
	stubbed, _ := stubMerger(narrowingRegistry())

	got := stubbed.fold(propertyBounds(t, loose, tight))

	require.NotNil(t, got.Constraints)
	assert.Equal(t, int64(2), *got.Constraints.MaxLength)
	assert.Equal(t, int64(9), *loose.MaxLength, "the declaration read is as it was written")
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(9))}, loose)
}

// TestBoundsRelation_JudgesWhichSaysAllTheOtherDoes pins the answer on two nodes
// alike but for their bounds, an answer the fold rests on: narrower is adopted
// silently, so a pair called narrower that is not would lose a bound with no
// report. Each row reads in both directions.
func TestBoundsRelation_JudgesWhichSaysAllTheOtherDoes(t *testing.T) {
	t.Parallel()
	big := func(v string) *ir.DecimalLiteral { return new(ir.DecimalLiteral(v)) }
	count := func(count int64) *int64 { return new(count) }
	for _, tc := range []struct {
		name string
		a, b *ir.Constraints
		want relation
	}{
		{"neither says anything", nil, nil, relSame},
		{"nothing against an empty set", nil, &ir.Constraints{}, relSame},
		{"one bound against none", &ir.Constraints{MaxItems: count(5)}, nil, firstTypeIsNarrower},
		{"a tighter upper bound", &ir.Constraints{MaxItems: count(5)}, &ir.Constraints{MaxItems: count(9)}, firstTypeIsNarrower},
		{"a tighter lower bound", &ir.Constraints{MinItems: count(5)}, &ir.Constraints{MinItems: count(1)}, firstTypeIsNarrower},
		{"one number spelled two ways", &ir.Constraints{Min: big("10")}, &ir.Constraints{Min: big("1e1")}, relSame},
		{"a step that is a multiple of the other", &ir.Constraints{MultipleOf: big("6")}, &ir.Constraints{MultipleOf: big("2")}, firstTypeIsNarrower},
		{"two steps neither divides", &ir.Constraints{MultipleOf: big("4")}, &ir.Constraints{MultipleOf: big("6")}, relIntersect},
		{"uniqueItems against none", &ir.Constraints{UniqueItems: true}, nil, firstTypeIsNarrower},
		{"each adds a bound", &ir.Constraints{MinItems: count(1)}, &ir.Constraints{MaxItems: count(5)}, relIntersect},
		{"one tighter on each keyword", &ir.Constraints{MinItems: count(2), MaxItems: count(9)}, &ir.Constraints{MinItems: count(1), MaxItems: count(5)}, relIntersect},
		{"a bound beside an exclusive one", &ir.Constraints{Min: big("5")}, &ir.Constraints{ExclusiveMin: big("5")}, relIntersect},
		{"one more keyword and the same bound", &ir.Constraints{Pattern: "^a$", MaxItems: count(5)}, &ir.Constraints{MaxItems: count(5)}, firstTypeIsNarrower},
		{"one pattern against none", &ir.Constraints{Pattern: "^a$"}, nil, firstTypeIsNarrower},
		{"two patterns", &ir.Constraints{Pattern: "^a$"}, &ir.Constraints{Pattern: "^b$"}, relIntersect},
		{"two precisions", &ir.Constraints{Precision: count(4)}, &ir.Constraints{Precision: count(5)}, relIntersect},
		{"a tighter bound against another pattern", &ir.Constraints{Pattern: "^a$", MaxLength: count(1)}, &ir.Constraints{Pattern: "^b$", MaxLength: count(9)}, relIntersect},
		{"two literals with no order", &ir.Constraints{Min: big("nan")}, &ir.Constraints{Min: big("other")}, relIntersect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, boundsRelation(tc.a, tc.b))
			assert.Equal(t, tc.want.flipped(), boundsRelation(tc.b, tc.a), "from the other side")
		})
	}
}

// TestSameBounds_NothingSaysNothingOnEitherSide pins the states that mean no bound
// was written, on both sides, since a node may hold nil or an empty set, and a
// bound on either side tells them from it.
func TestSameBounds_NothingSaysNothingOnEitherSide(t *testing.T) {
	t.Parallel()
	bound := &ir.Constraints{MaxItems: new(int64(5))}

	assert.True(t, sameBounds(nil, nil))
	assert.True(t, sameBounds(nil, &ir.Constraints{}))
	assert.True(t, sameBounds(&ir.Constraints{}, nil))
	assert.False(t, sameBounds(nil, bound))
	assert.False(t, sameBounds(bound, nil))
	assert.False(t, sameBounds(&ir.Constraints{UniqueItems: true}, nil))
}

// TestBoundsBeyond_KeepsWhatTheOtherDoesNotStateAtThatValue pins what counts as a
// bound another declaration carried: not one a declaration states itself at the
// value the field keeps, whichever keyword it is, and a looser value it states
// does not excuse it.
func TestBoundsBeyond_KeepsWhatTheOtherDoesNotStateAtThatValue(t *testing.T) {
	t.Parallel()
	own := &ir.Constraints{MaxLength: new(int64(3)), Pattern: "^a$", UniqueItems: true, Min: new(ir.DecimalLiteral("1"))}
	field := &ir.Constraints{MaxLength: new(int64(3)), Pattern: "^b$", UniqueItems: true, Min: new(ir.DecimalLiteral("1.0")), MinLength: new(int64(2))}
	want := &ir.Constraints{Pattern: "^b$", MinLength: new(int64(2))}

	assert.Equal(t, want, boundsBeyond(field, own))
	assert.Equal(t, int64(3), *field.MaxLength, "neither set is written to")
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(9)), UniqueItems: true},
		boundsBeyond(&ir.Constraints{MaxLength: new(int64(9)), UniqueItems: true}, &ir.Constraints{MaxLength: new(int64(10))}))
}

// boundedNodeKinds builds a hoisted node of each kind that holds bounds,
// written at the nth declaration, holding constraints and a detail a mint must
// carry over.
func boundedNodeKinds() map[string]func(n int, constraints *ir.Constraints) ir.TypeDef {
	i32 := primitiveRef(ir.PrimitiveInt32)
	site := func(count int) ir.TypeCommon {
		return ir.TypeCommon{
			ID: ir.TypeID(fmt.Sprintf("type/node/%d", count)), Anonymous: true, Provenance: ptrAt(declaredAt(count)),
			Docs: ir.Docs{Description: "detail"},
		}
	}
	return map[string]func(n int, constraints *ir.Constraints) ir.TypeDef{
		"a scalar": func(count int, constraints *ir.Constraints) ir.TypeDef {
			return &ir.Scalar{TypeCommon: site(count), Base: &i32, Encoding: &ir.Encoding{Name: "x"}, Constraints: constraints}
		},
		"a list": func(count int, constraints *ir.Constraints) ir.TypeDef {
			return &ir.List{TypeCommon: site(count), ElementType: i32, Constraints: constraints}
		},
		"a map": func(count int, constraints *ir.Constraints) ir.TypeDef {
			return &ir.Map{TypeCommon: site(count), Value: i32, Constraints: constraints}
		},
		"a tuple": func(count int, constraints *ir.Constraints) ir.TypeDef {
			return &ir.Tuple{TypeCommon: site(count), ElementTypes: []ir.TypeRef{i32}, Constraints: constraints}
		},
	}
}

// nodeDecls registers one node per constraint set, built by node, in reg and
// returns a declaration of each, whose source fails the test if it is kept.
func nodeDecls(t *testing.T, reg map[ir.TypeID]ir.TypeDef, node func(int, *ir.Constraints) ir.TypeDef, sets ...*ir.Constraints) []declaration {
	t.Helper()
	decls := make([]declaration, len(sets))
	for i, constraints := range sets {
		typeDef := node(i, constraints)
		reg[typeDef.Common().ID] = typeDef
		decls[i] = nthDecl(i, typeDef.Common().ID)
		decls[i].source = unread(t)
	}
	return decls
}

// TestFold_NodesThatIntersectSitOnAMintedNode pins what a field takes where each
// of two nodes adds a bound the other lacks: no declared node holds both, so
// the merge mints one. It holds both bounds in either order, keeps the detail
// the two share, names the field, and leaves the declared nodes as they were
// written. Neither declaration passed over anything, so nothing is reported or
// kept.
func TestFold_NodesThatIntersectSitOnAMintedNode(t *testing.T) {
	t.Parallel()
	lower, upper := &ir.Constraints{MinItems: new(int64(1))}, &ir.Constraints{MaxItems: new(int64(5))}
	want := &ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(5))}
	for kind, node := range boundedNodeKinds() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			reg := narrowingRegistry()
			inOrders(t, nodeDecls(t, reg, node, lower, upper), func(t *testing.T, ordered []declaration) {
				t.Helper()
				stubbed, recorded := stubMerger(reg)

				got := stubbed.fold(ordered)

				require.Equal(t, composedAt(foldKey), got.Type.Target, "the node takes the composed key no order moves")
				minted := reg[got.Type.Target]
				assert.Equal(t, node(0, nil).Kind(), minted.Kind())
				assert.Equal(t, want, boundsOf(minted))
				assert.Equal(t, "detail", minted.Common().Docs.Description, "what the two share stays")
				assert.Equal(t, lower, boundsOf(reg["type/node/0"]), "the declared node is as it was written")
				assert.Equal(t, upper, boundsOf(reg["type/node/1"]), "and so is the other")
				assert.Empty(t, *recorded)
				assert.Empty(t, got.Unmodeled)
			})
		})
	}
}

// TestFold_TheBoundsOfEveryDeclarationIntersectInEveryOrder pins the set fold over
// nodes. A chosen declaration picked by how many declarations it holds can be
// any of those that intersect, so what the minted node holds must not follow
// which: a chain folding pairs would keep the third declaration's bound or lose
// it by its position.
func TestFold_TheBoundsOfEveryDeclarationIntersectInEveryOrder(t *testing.T) {
	t.Parallel()
	one, two, five := new(int64(1)), new(int64(2)), new(int64(5))
	for _, tc := range []struct {
		name string
		sets []*ir.Constraints
		want *ir.Constraints
	}{
		{"one bound tightening another", []*ir.Constraints{{MinItems: one}, {MaxItems: five}, {MinItems: two}}, &ir.Constraints{MinItems: two, MaxItems: five}},
		{"a bare node beside two that intersect", []*ir.Constraints{nil, {MinItems: one}, {MaxItems: five}}, &ir.Constraints{MinItems: one, MaxItems: five}},
		{"three that each add one", []*ir.Constraints{{MinItems: one}, {MaxItems: five}, {UniqueItems: true}}, &ir.Constraints{MinItems: one, MaxItems: five, UniqueItems: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			node := boundedNodeKinds()["a list"]
			reg := narrowingRegistry()
			inOrders(t, nodeDecls(t, reg, node, tc.sets...), func(t *testing.T, ordered []declaration) {
				t.Helper()
				stubbed, recorded := stubMerger(reg)
				got := stubbed.fold(ordered)

				assert.Equal(t, tc.want, boundsOf(reg[got.Type.Target]))
				assert.Empty(t, *recorded)
				assert.Empty(t, got.Unmodeled)
			})
		})
	}
}

// TestFold_ADroppedDeclarationsBoundsStayOffAMintedNode pins whose bounds a
// mint reads: only the declarations intersecting the chosen declaration. A list
// of strings beside lists of int32 loses its type, and its bound went with it,
// since it describes the shape passed over.
func TestFold_ADroppedDeclarationsBoundsStayOffAMintedNode(t *testing.T) {
	t.Parallel()
	reg := narrowingRegistry()
	i32 := primitiveRef(ir.PrimitiveInt32)
	decls := nodeDecls(t, reg, func(count int, constraints *ir.Constraints) ir.TypeDef {
		return &ir.List{ID: ir.TypeID(fmt.Sprintf("type/lists/%d", count)), Anonymous: true, Provenance: ptrAt(declaredAt(count)), ElementType: i32, Constraints: constraints}
	}, &ir.Constraints{MinItems: new(int64(1))}, &ir.Constraints{MaxItems: new(int64(5))})
	reg["type/strings"] = &ir.List{ID: "type/strings", Anonymous: true, Provenance: ptrAt(declaredAt(2)), ElementType: primitiveRef(ir.PrimitiveString),
		Constraints: &ir.Constraints{MaxItems: new(int64(2))}}
	dropped := nthDecl(2, "type/strings")
	inOrders(t, append(decls, dropped), func(t *testing.T, ordered []declaration) {
		t.Helper()
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(ordered)

		assert.Equal(t, &ir.Constraints{MinItems: new(int64(1)), MaxItems: new(int64(5))}, boundsOf(reg[got.Type.Target]))
		assert.Contains(t, got.Unmodeled, passedOverDeclarationKey+string(declaredAt(2)))
		require.Len(t, *recorded, 1, "only the dropped declaration is reported")
		assert.Equal(t, declaredAt(2), (*recorded)[0].Provenance.Pointer)
	})
}

// TestFold_ANodeHoldingEveryBoundIsNotMinted pins that a declared node holding
// what they all say is the field's type, whichever declaration wrote it: minting
// beside it would lose nothing and add a node the source never wrote.
func TestFold_ANodeHoldingEveryBoundIsNotMinted(t *testing.T) {
	t.Parallel()
	one, five, nine := new(int64(1)), new(int64(5)), new(int64(9))
	for _, tc := range []struct {
		name string
		sets []*ir.Constraints
		want ir.TypeID
	}{
		{"a bound against a bare node", []*ir.Constraints{nil, {MaxItems: five}}, "type/node/1"},
		{"a tighter bound", []*ir.Constraints{{MaxItems: nine}, {MaxItems: five}}, "type/node/1"},
		{"a node holding what two others add", []*ir.Constraints{{MinItems: one}, {MaxItems: five}, {MinItems: one, MaxItems: five}}, "type/node/2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reg := narrowingRegistry()
			decls := nodeDecls(t, reg, boundedNodeKinds()["a list"], tc.sets...)
			nodes := len(reg)
			inOrders(t, decls, func(t *testing.T, ordered []declaration) {
				t.Helper()
				stubbed, recorded := stubMerger(reg)
				got := stubbed.fold(ordered)

				assert.Equal(t, tc.want, got.Type.Target)
				assert.Len(t, reg, nodes, "nothing is minted")
				assert.Empty(t, *recorded)
				assert.Empty(t, got.Unmodeled)
			})
		})
	}
}

// TestFold_NodesDifferingInAKeywordNoOneValueStatesKeepTheChosenDeclaration pins two nodes
// that cannot intersect on one keyword. The later's pattern is chosen and the
// other's declaration is reported and kept, as on a property, and one warning
// represents a keyword a Scalar's position writes on both its node and its
// property.
func TestFold_NodesDifferingInAKeywordNoOneValueStatesKeepTheChosenDeclaration(t *testing.T) {
	t.Parallel()
	node := boundedNodeKinds()["a scalar"]
	mirrored := func(t *testing.T, reg map[ir.TypeID]ir.TypeDef, sets ...*ir.Constraints) []declaration {
		t.Helper()
		decls := nodeDecls(t, reg, node, sets...)
		for i := range decls {
			decls[i].property.Constraints = sets[i]
			decls[i].source = written(`{"kept":true}`)
		}
		return decls
	}

	t.Run("only the pattern differs", func(t *testing.T) {
		t.Parallel()
		reg := narrowingRegistry()
		decls := mirrored(t, reg, &ir.Constraints{Pattern: "^a$"}, &ir.Constraints{Pattern: "^b$"})
		nodes := len(reg)
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(decls)

		assert.Equal(t, decls[1].property.Type.Target, got.Type.Target, "the later is chosen")
		assert.Len(t, reg, nodes, "and nothing is minted for it")
		require.Len(t, *recorded, 1, "the keyword is reported once")
		assert.Equal(t, diag.ConflictingRedecl, (*recorded)[0].Code)
		assert.Contains(t, got.Unmodeled, passedOverDeclarationKey+string(declaredAt(0)))
	})

	t.Run("one more declaration sets it on the property alone", func(t *testing.T) {
		t.Parallel()
		reg := narrowingRegistry()
		nodes := mirrored(t, reg, &ir.Constraints{Pattern: "^a$"}, &ir.Constraints{Pattern: "^b$"})
		bare := nthDecl(2, primitiveRef(ir.PrimitiveInt32).Target)
		bare.property.Constraints = &ir.Constraints{Pattern: "^b$"}
		stubbed, recorded := stubMerger(reg)

		stubbed.fold([]declaration{nodes[0], nodes[1], bare})

		require.Len(t, *recorded, 1, "the node and the property each draw the one disagreement, whoever each took it from")
		assert.Equal(t, declaredAt(0), (*recorded)[0].Provenance.Pointer)
	})

	t.Run("a bound intersects beside it", func(t *testing.T) {
		t.Parallel()
		reg := narrowingRegistry()
		decls := mirrored(t, reg,
			&ir.Constraints{Pattern: "^a$", MaxLength: new(int64(9))},
			&ir.Constraints{Pattern: "^b$", MaxLength: new(int64(3))})
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(decls)

		assert.Equal(t, &ir.Constraints{Pattern: "^b$", MaxLength: new(int64(3))}, boundsOf(reg[got.Type.Target]))
		assert.Equal(t, &ir.Constraints{Pattern: "^b$", MaxLength: new(int64(3))}, got.Constraints)
		require.Len(t, *recorded, 1, "the keyword is reported once")
		assert.Contains(t, got.Unmodeled, passedOverDeclarationKey+string(declaredAt(0)))
	})
}

// TestFold_AValueIsHeldToEveryBoundAtItsPosition pins which bounds judge a
// value a declaration wrote: every one at its position, whether another
// declaration carried it or the declaration states it itself, and a value one
// refuses stays off the field, reported and kept at the declaration, in both
// orders. Both declarations have the field's type, and a value is refused only
// on a definite no: a pattern in the subset ir reads refuses a value it misses
// wherever it is written, and one outside it refuses none.
func TestFold_AValueIsHeldToEveryBoundAtItsPosition(t *testing.T) {
	t.Parallel()
	big := func(v string) *ir.DecimalLiteral { return new(ir.DecimalLiteral(v)) }
	count := func(count int64) *int64 { return new(count) }
	hello := stringValue("hello")
	for _, tc := range []struct {
		name         string
		kind         ir.PrimitiveKind
		own, another *ir.Constraints
		value        ir.Value
		taken        bool
	}{
		{name: "a string past another's maxLength", kind: ir.PrimitiveString, another: &ir.Constraints{MaxLength: count(3)}, value: hello},
		{name: "a string within another's maxLength", kind: ir.PrimitiveString, another: &ir.Constraints{MaxLength: count(5)}, value: hello, taken: true},
		{name: "a string below another's minLength", kind: ir.PrimitiveString, another: &ir.Constraints{MinLength: count(6)}, value: hello},
		{name: "a string past a bound tighter than its own", kind: ir.PrimitiveString, own: &ir.Constraints{MaxLength: count(9)}, another: &ir.Constraints{MaxLength: count(3)}, value: hello},
		{name: "a string past its own bound alone", kind: ir.PrimitiveString, own: &ir.Constraints{MaxLength: count(3)}, value: hello},
		{name: "a string past its own bound, which another restates", kind: ir.PrimitiveString, own: &ir.Constraints{MaxLength: count(3)}, another: &ir.Constraints{MaxLength: count(3)}, value: hello},
		{name: "a string past its own bound, another's being looser", kind: ir.PrimitiveString, own: &ir.Constraints{MaxLength: count(3)}, another: &ir.Constraints{MaxLength: count(9)}, value: hello},
		{name: "a string within its own bound", kind: ir.PrimitiveString, own: &ir.Constraints{MaxLength: count(5)}, value: hello, taken: true},
		{name: "a number past its own maximum", kind: ir.PrimitiveNumber, own: &ir.Constraints{Max: big("5")}, value: number("9")},
		{name: "a string under another's pattern it matches", kind: ir.PrimitiveString, another: &ir.Constraints{Pattern: "^h"}, value: hello, taken: true},
		{name: "a string under another's pattern it misses", kind: ir.PrimitiveString, another: &ir.Constraints{Pattern: "^x"}, value: hello},
		{name: "a string under another's pattern ir does not read", kind: ir.PrimitiveString, another: &ir.Constraints{Pattern: "^(?=h)"}, value: hello, taken: true},
		{name: "a string under its own pattern it misses", kind: ir.PrimitiveString, own: &ir.Constraints{Pattern: "^x"}, value: hello},
		{name: "a string under its own pattern ir does not read", kind: ir.PrimitiveString, own: &ir.Constraints{Pattern: "^(?=x)"}, value: hello, taken: true},
		{name: "a number below another's minimum", kind: ir.PrimitiveNumber, another: &ir.Constraints{Min: big("5")}, value: number("1")},
		{name: "a number within another's minimum", kind: ir.PrimitiveNumber, another: &ir.Constraints{Min: big("5")}, value: number("9"), taken: true},
		{name: "a number at another's exclusive bound", kind: ir.PrimitiveNumber, another: &ir.Constraints{ExclusiveMax: big("5")}, value: number("5")},
		{name: "a number off the step the two make", kind: ir.PrimitiveNumber, own: &ir.Constraints{MultipleOf: big("4")}, another: &ir.Constraints{MultipleOf: big("6")}, value: number("8")},
		{name: "a number on the step the two make", kind: ir.PrimitiveNumber, own: &ir.Constraints{MultipleOf: big("4")}, another: &ir.Constraints{MultipleOf: big("6")}, value: number("24"), taken: true},
		{name: "a bound for another kind of value", kind: ir.PrimitiveNumber, another: &ir.Constraints{MaxLength: count(1)}, value: number("123"), taken: true},
		{name: "a list repeating under another's uniqueItems", kind: ir.PrimitiveAny, another: &ir.Constraints{UniqueItems: true}, value: ir.Value{Kind: ir.ValueList, List: []ir.Value{hello, hello}}},
		{name: "a list repeating under its own uniqueItems", kind: ir.PrimitiveAny, own: &ir.Constraints{UniqueItems: true}, another: &ir.Constraints{UniqueItems: true}, value: ir.Value{Kind: ir.ValueList, List: []ir.Value{hello, hello}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const source = `{"written":"value"}`
			with, other := nthDecl(0, primitiveRef(tc.kind).Target), nthDecl(1, primitiveRef(tc.kind).Target)
			with.property.Constraints, with.property.Default, with.source = tc.own, &tc.value, written(source)
			other.property.Constraints = tc.another
			for _, order := range [][]declaration{{with, other}, {other, with}} {
				stubbed, recorded := stubMerger(narrowingRegistry())

				got := stubbed.fold(order)

				if tc.taken {
					assert.Equal(t, &tc.value, got.Default)
					assert.Empty(t, *recorded)
					assert.Empty(t, got.Unmodeled)
					continue
				}
				assert.Nil(t, got.Default, "the field does not take it")
				require.Len(t, *recorded, 1)
				assert.Equal(t, diag.DegradedConstruct, (*recorded)[0].Code)
				assert.Equal(t, with.property.Provenance.Pointer, (*recorded)[0].Provenance.Pointer)
				assert.Equal(t, ir.RawValue(source), got.Unmodeled[passedOverDeclarationKey+string(declaredAt(0))].Value)
			}
		})
	}
}

// TestFold_AnExampleIsHeldToTheBoundsOthersBringAsAWhole pins that the examples of
// a declaration are judged together, as a default is judged alone, so one a bound
// refuses keeps the list off the field.
func TestFold_AnExampleIsHeldToTheBoundsOthersBringAsAWhole(t *testing.T) {
	t.Parallel()
	fits, past := stringValue("abc"), stringValue("hello")
	withExamples, bound := nthDecl(0, primitiveRef(ir.PrimitiveString).Target), nthDecl(1, primitiveRef(ir.PrimitiveString).Target)
	withExamples.property.Examples = []ir.Example{{Value: &fits}, {Value: &past}}
	bound.property.Constraints = &ir.Constraints{MaxLength: new(int64(3))}
	stubbed, recorded := stubMerger(narrowingRegistry())

	got := stubbed.fold([]declaration{withExamples, bound})

	assert.Empty(t, got.Examples)
	require.Len(t, *recorded, 1)
	assert.Contains(t, (*recorded)[0].Message, "refuses the examples")
}

// TestFold_ANodesBoundsJudgeAValueWrittenAgainstItsOwnKind pins what a declaration
// of a node alike the field's answers for. Its type is the field's but for bounds,
// so an encoding the value admission reader cannot read refuses nothing it wrote;
// a bound another declaration carried to the node does, whether the field took a
// declared node or a minted one.
func TestFold_ANodesBoundsJudgeAValueWrittenAgainstItsOwnKind(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	node := func(count int, constraints *ir.Constraints) ir.TypeDef {
		scalar, isScalar := boundedNodeKinds()["a scalar"](count, constraints).(*ir.Scalar)
		require.True(t, isScalar)
		scalar.Base = &text
		return scalar
	}
	short, long := stringValue("abc"), stringValue("abcdefgh")
	maxFive := &ir.Constraints{MaxLength: new(int64(5))}
	for _, tc := range []struct {
		name  string
		own   *ir.Constraints
		value ir.Value
		taken bool
	}{
		{"on a declared node, within its bound", nil, short, true},
		{"on a declared node, past its bound", nil, long, false},
		{"on a minted node, within both bounds", &ir.Constraints{MinLength: new(int64(1))}, short, true},
		{"on a minted node, past the other's bound", &ir.Constraints{MinLength: new(int64(1))}, long, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reg := narrowingRegistry()
			decls := nodeDecls(t, reg, node, tc.own, maxFive)
			decls[0].property.Default, decls[0].source = &tc.value, written(`{"written":"value"}`)
			inOrders(t, decls, func(t *testing.T, ordered []declaration) {
				t.Helper()
				stubbed, recorded := stubMerger(reg)

				got := stubbed.fold(ordered)

				if tc.taken {
					assert.Equal(t, &tc.value, got.Default)
					assert.Empty(t, *recorded)
					return
				}
				assert.Nil(t, got.Default)
				require.Len(t, *recorded, 1)
				assert.Equal(t, diag.DegradedConstruct, (*recorded)[0].Code)
			})
		})
	}
}

// TestFold_AValueOfABroaderMemberIsJudgedByTheField pins where "the field's type
// but for bounds" stops. A list of integers is no such type beside a list of
// int32, which is narrower by its element, so what it wrote is judged by the field
// and not left to its declaration.
func TestFold_AValueOfABroaderMemberIsJudgedByTheField(t *testing.T) {
	t.Parallel()
	fraction := ir.Value{Kind: ir.ValueList, List: []ir.Value{number("1.5")}}
	broad, narrow := nthDecl(0, "type/list-int"), nthDecl(1, "type/list-i32")
	broad.property.Default = &fraction
	stubbed, recorded := stubMerger(judgeRegistry())

	got := stubbed.fold([]declaration{broad, narrow})

	assert.Equal(t, ir.TypeID("type/list-i32"), got.Type.Target)
	assert.Nil(t, got.Default)
	require.Len(t, *recorded, 1)
	assert.Equal(t, diag.DegradedConstruct, (*recorded)[0].Code)
}

// TestTypeJudge_ATupleOfTuplesCostsItsWidthNotItsWidthToTheDepth pins the bound on
// the one node with a member per position. Each level's positions name one tuple
// of the next, so a judgment reading them all would read width^depth nodes from
// a document as small as width times depth, as $refs to a sibling position write.
// A tuple another type holds is not compared, so this reads a handful.
func TestTypeJudge_ATupleOfTuplesCostsItsWidthNotItsWidthToTheDepth(t *testing.T) {
	t.Parallel()
	const width, depth = 4, maxJudgeDepth
	reg := map[ir.TypeID]ir.TypeDef{}
	for _, side := range []string{"a", "b"} {
		for level := range depth {
			next := ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/%s/%d", side, level+1))}
			id := ir.TypeID(fmt.Sprintf("type/%s/%d", side, level))
			reg[id] = &ir.Tuple{ID: id, Anonymous: true, Provenance: ptrAt(jsontext.Pointer("/" + side)), ElementTypes: slices.Repeat([]ir.TypeRef{next}, width)}
		}
		leaf := ir.TypeID(fmt.Sprintf("type/%s/%d", side, depth))
		reg[leaf] = &ir.Primitive{ID: leaf, PrimitiveKind: ir.PrimitiveString}
	}
	reads := 0
	judgment := testJudge(
		func(id ir.TypeID) (ir.TypeDef, bool) {
			reads++
			typeDef, ok := reg[id]
			return typeDef, ok
		},
		declarationSites{written: [2][]ir.Provenance{sitesAt("/a"), sitesAt("/b")}, walk: &stubWalk{}},
	)

	rel := judgment.relate(ref("type/a/0"), ref("type/b/0"))

	assert.Equal(t, relUnrelated, rel, "a tuple holding tuples is compared by no position")
	assert.LessOrEqual(t, reads, 2*width*depth, "the reads grow with the document, not with its width to the depth")
}

// TestTypeJudge_ATuplesPositionsCompareOnlyAtAFieldsOwnDepth pins the two sides of
// that bound: a field's own tuples relate by their positions, and the same pair
// held by a list does not.
func TestTypeJudge_ATuplesPositionsCompareOnlyAtAFieldsOwnDepth(t *testing.T) {
	t.Parallel()
	reg := judgeRegistry()
	reg["type/held-min"] = &ir.List{ID: "type/held-min", ElementType: ref("type/tuple-min")}
	reg["type/held-bare"] = &ir.List{ID: "type/held-bare", ElementType: ref("type/tuple")}
	judgment := testJudge(stubResolve(reg), atRoot(&stubWalk{}))

	assert.Equal(t, firstTypeIsNarrower, judgment.relate(ref("type/tuple-min"), ref("type/tuple")), "as a field's own type")
	assert.Equal(t, relUnrelated, judgment.relate(ref("type/held-min"), ref("type/held-bare")), "as what a list holds")
}

// TestFold_AValueOnAListInAnotherDocumentIsJudgedAsItsOwn pins whose copies a
// list's hoisted elements are. Copying is judged against where each declaration
// was written, its document included, so the elements of two lists written in
// another document are one element, and a default on one is its declaration's.
func TestFold_AValueOnAListInAnotherDocumentIsJudgedAsItsOwn(t *testing.T) {
	t.Parallel()
	const elsewhere = 1
	at := func(count int) ir.Provenance { return ir.Provenance{Source: elsewhere, Pointer: declaredAt(count)} }
	element := func(id string, count int) *ir.Scalar {
		provenance := at(count)
		provenance.Pointer += "/items"
		return &ir.Scalar{ID: ir.TypeID(id), Anonymous: true, Provenance: provenance, Base: new(primitiveRef(ir.PrimitiveString)), Encoding: &ir.Encoding{Name: "x"}}
	}
	reg := narrowingRegistry()
	reg["type/e0"], reg["type/e1"] = element("type/e0", 0), element("type/e1", 1)
	reg["type/l0"] = &ir.List{ID: "type/l0", Anonymous: true, Provenance: at(0), ElementType: ref("type/e0")}
	reg["type/l1"] = &ir.List{ID: "type/l1", Anonymous: true, Provenance: at(1), ElementType: ref("type/e1"), Constraints: &ir.Constraints{MaxItems: new(int64(5))}}
	value := ir.Value{Kind: ir.ValueList, List: []ir.Value{stringValue("a")}}
	first, second := nthDecl(0, "type/l0"), nthDecl(1, "type/l1")
	first.property.Provenance, second.property.Provenance = at(0), at(1)
	first.property.Default = &value
	stubbed, recorded := stubMerger(reg)

	got := stubbed.fold([]declaration{first, second})

	assert.Equal(t, &value, got.Default)
	assert.Empty(t, *recorded)
}

// TestFold_ATypeTheRegistryDoesNotHoldHoldsNoBounds pins the guard behind a
// dangling reference: it says nothing of its bounds, and the value admission
// reader cannot judge a value written against it, so the field adopts the value,
// as it does one the reader cannot judge on any type the fold keeps.
func TestFold_ATypeTheRegistryDoesNotHoldHoldsNoBounds(t *testing.T) {
	t.Parallel()
	value := stringValue("hello")
	first, second := nthDecl(0, "type/absent"), nthDecl(1, "type/absent")
	first.property.Default = &value
	stubbed, recorded := stubMerger(narrowingRegistry())

	got := stubbed.fold([]declaration{first, second})

	assert.Equal(t, &value, got.Default)
	assert.Equal(t, ir.TypeID("type/absent"), got.Type.Target)
	assert.Empty(t, *recorded)
}

// TestWithBounds_ReadsOnlyTheKindsThatHoldThem pins the pair a mint rests on: a
// kind boundsOf does not read has no copy to make, so a caller holding a model
// reads no bounds off it and gets it back unchanged.
func TestWithBounds_ReadsOnlyTheKindsThatHoldThem(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/m", Constraints: &ir.Constraints{MinProperties: new(int64(1))}}

	assert.Nil(t, boundsOf(model))
	assert.Same(t, model, withBounds(model, &ir.Constraints{}))
}

// TestIntersectConstraints_NamesWhatGivesTheValueIntersected pins which sets a conflict
// names as giving the value it parts from: those giving the step every set
// intersects in, though a set intersected after the conflict moved it, a step
// that one is a multiple of giving another, or, where none gives it alone, as 6
// follows from 2 and 3, every set but the passed-over one stating multipleOf,
// in any order.
func TestIntersectConstraints_NamesWhatGivesTheValueIntersected(t *testing.T) {
	t.Parallel()
	// fine's steps intersect a common step another fine one has none with, and
	// longest, whose numerator passes the 1,024 digits a step intersect reads,
	// intersects none.
	fine, longest := "1."+strings.Repeat("0", 598), "1"+strings.Repeat("0", 1024)+"1"
	step := func(value string) *ir.Constraints {
		multipleOf := ir.DecimalLiteral(value)
		return &ir.Constraints{MultipleOf: &multipleOf}
	}
	type heard struct {
		passedOver, chosen int
		agreeing           []int
	}
	for name, tc := range map[string]struct {
		sets []*ir.Constraints
		want []heard
	}{
		"the set giving the step intersected": {sets: []*ir.Constraints{step("1e-599"), step(fine + "3"), step(fine + "1")},
			want: []heard{{passedOver: 1, chosen: 2, agreeing: []int{2}}}},
		"the same, reversed": {sets: []*ir.Constraints{step(fine + "1"), step(fine + "3"), step("1e-599")},
			want: []heard{{passedOver: 0, chosen: 1, agreeing: []int{1}}}},
		"none giving it alone": {sets: []*ir.Constraints{step(longest), nil, step("2"), step("3")},
			want: []heard{{passedOver: 0, chosen: 3, agreeing: []int{2, 3}}}},
		"a step intersected after the conflict": {sets: []*ir.Constraints{step("5"), step(longest), step("2")},
			want: []heard{{passedOver: 1, chosen: 2, agreeing: []int{0, 2}}}},
		"the same, reversed, meeting the other first": {sets: []*ir.Constraints{step("2"), step(longest), step("5")},
			want: []heard{{passedOver: 1, chosen: 2, agreeing: []int{0, 2}}}},
	} {
		var got []heard
		intersectConstraints(tc.sets, func(i, j declarationIndex) bool { return i < j }, func(passedOver, chosen declarationIndex, _, _ string, agrees declarationPredicate) {
			said := heard{passedOver: int(passedOver), chosen: int(chosen)}
			for j := range declarationIndex(len(tc.sets)) {
				if agrees(j) {
					said.agreeing = append(said.agreeing, int(j))
				}
			}
			got = append(got, said)
		})
		assert.Empty(t, cmp.Diff(tc.want, got, cmp.AllowUnexported(heard{})), "%s (-want +got)", name)
	}
}

// TestIntersectConstraints_SpellsAValueAsTheFirstWrittenGivingIt pins the spelling
// a value two sets spell differently takes: the first written's, whatever
// their order, and for two steps of one number too long to intersect as steps,
// with no conflict.
func TestIntersectConstraints_SpellsAValueAsTheFirstWrittenGivingIt(t *testing.T) {
	t.Parallel()
	long := "1" + strings.Repeat("3", 512)
	for name, tc := range map[string]struct {
		sets []*ir.Constraints
		read func(*ir.Constraints) *ir.DecimalLiteral
	}{
		"a bound": {sets: []*ir.Constraints{{Min: new(ir.DecimalLiteral("1.50"))}, {Min: new(ir.DecimalLiteral("1.5"))}},
			read: func(constraints *ir.Constraints) *ir.DecimalLiteral { return constraints.Min }},
		"a long step": {sets: []*ir.Constraints{{MultipleOf: new(ir.DecimalLiteral(long + ".0"))}, {MultipleOf: new(ir.DecimalLiteral(long))}},
			read: func(constraints *ir.Constraints) *ir.DecimalLiteral { return constraints.MultipleOf }},
	} {
		for _, writtenFirst := range []int{0, 1} {
			before := func(i, j declarationIndex) bool { return int(i) == writtenFirst && int(j) != writtenFirst }
			conflicts := 0

			intersected := intersectConstraints(tc.sets, before, func(declarationIndex, declarationIndex, string, string, declarationPredicate) { conflicts++ })

			require.NotNil(t, intersected, name)
			assert.Equal(t, *tc.read(tc.sets[writtenFirst]), *tc.read(intersected), "%s, set %d written first", name, writtenFirst)
			assert.Zero(t, conflicts, name)
		}
	}
}

// TestIntersectionValueGivers_NeverNamesThePassedOverSet pins that a conflict names no set
// as giving the intersected value that is the one passed over for it, though
// that set gives the value too.
func TestIntersectionValueGivers_NeverNamesThePassedOverSet(t *testing.T) {
	t.Parallel()
	step := &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))}
	sets := []*ir.Constraints{step, step}
	by, agrees := intersectionValueGivers(sets, ir.ConstraintKeywordMultipleOf, step, 0, 1)

	assert.Equal(t, declarationIndex(1), by)
	assert.False(t, agrees(0), "the passed-over set")
	assert.True(t, agrees(1))
}

// TestIntersectConstraints_SaysTheDifferenceFromTheIntersection pins the difference a
// conflict says: from the step every set intersects in, whatever their order. A
// step intersected after the conflict only makes that step a multiple of the
// one intersected before, which the passed-over step intersects no more than
// that one, as 5 intersected with 1.25 stays 5.
func TestIntersectConstraints_SaysTheDifferenceFromTheIntersection(t *testing.T) {
	t.Parallel()
	step := func(value string) *ir.Constraints {
		multipleOf := ir.DecimalLiteral(value)
		return &ir.Constraints{MultipleOf: &multipleOf}
	}
	// longest's numerator passes the 1,024 digits a step intersect reads, so it
	// intersects no other step, and conflicts with every value intersected
	// after it too.
	longest := "1" + strings.Repeat("0", 1024) + "7"
	for name, tc := range map[string]struct {
		sets        []*ir.Constraints
		want        string
		intersected ir.DecimalLiteral
	}{
		"the step every set intersects in": {sets: []*ir.Constraints{step("5"), step(longest), step("2")},
			want: "conflicting multipleOf (10 and " + longest + ")", intersected: "10"},
		"the same, reversed": {sets: []*ir.Constraints{step("2"), step(longest), step("5")},
			want: "conflicting multipleOf (10 and " + longest + ")", intersected: "10"},
		"a step intersected after the conflict that no shortening lets it intersect": {sets: []*ir.Constraints{step("5"), step(longest), step("1.25")},
			want: "conflicting multipleOf (5 and " + longest + ")", intersected: "5"},
	} {
		var said []string
		intersected := intersectConstraints(tc.sets, func(i, j declarationIndex) bool { return i < j }, func(_, _ declarationIndex, _, detail string, _ declarationPredicate) {
			said = append(said, detail)
		})

		assert.Equal(t, []string{tc.want}, said, name)
		require.NotNil(t, intersected, name)
		assert.Equal(t, tc.intersected, *intersected.MultipleOf, name)
	}
}
