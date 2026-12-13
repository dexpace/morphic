// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// typeIDReflect is the reflect.Type of ir.TypeID.
var typeIDReflect = reflect.TypeFor[ir.TypeID]()

// nameReflects are the reflect.Types of the positions holding a TypeID that is
// no edge: ir.DocRef and ir.EntityRef name a type rather than use it.
var nameReflects = map[reflect.Type]bool{reflect.TypeFor[ir.DocRef](): true, reflect.TypeFor[ir.EntityRef](): true}

// newFilled returns a TypeDef of kind with every field filled.
func newFilled(t *testing.T, kind ir.TypeKind) ir.TypeDef {
	t.Helper()
	typeDef, ok := ir.NewTypeDef(kind)
	require.True(t, ok, "no concrete type for kind %q", kind)
	irtest.Fill(t, typeDef)
	return typeDef
}

// reflectedEdges is the oracle: every non-empty TypeID the reflection walk
// reaches from td except td's own ID and a DocRef's or an EntityRef's, in the
// order it reaches them, with the path of each.
func reflectedEdges(typeDef ir.TypeDef) (ids []ir.TypeID, paths []string) {
	ir.WalkValues(typeDef, "<root>", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		if nameReflects[value.Type()] {
			return false
		}
		path := at.String()
		if value.Kind() == reflect.String && value.Type() == typeIDReflect && value.String() != "" && path != "<root>.ID" {
			ids = append(ids, ir.TypeID(value.String()))
			paths = append(paths, path)
		}
		return true
	}))
	return ids, paths
}

// edgeDiff compares the IDs TypeEdges yields for td with the oracle, ID for ID
// and in order, and returns "" or a line naming the first disagreement and the
// walk path it concerns.
func edgeDiff(typeDef ir.TypeDef) string {
	want, paths := reflectedEdges(typeDef)
	got := slices.Collect(ir.TypeEdges(typeDef))
	if slices.Equal(want, got) {
		return ""
	}
	i := 0
	for i < len(want) && i < len(got) && want[i] == got[i] {
		i++
	}
	switch {
	case i == len(got):
		return fmt.Sprintf("%s: edge %d missing: the walk reaches %q at %s", typeDef.Kind(), i, want[i], paths[i])
	case i == len(want):
		return fmt.Sprintf("%s: edge %d extra: TypeEdges yields %q, the walk reaches nothing more", typeDef.Kind(), i, got[i])
	default:
		return fmt.Sprintf("%s: edge %d is %q, but the walk reaches %q there, at %s", typeDef.Kind(), i, got[i], want[i], paths[i])
	}
}

func TestTypeEdges_EveryKindHasAnArm(t *testing.T) {
	t.Parallel()
	for _, typeKind := range allKinds {
		t.Run(string(typeKind), func(t *testing.T) {
			t.Parallel()
			typeDef := newFilled(t, typeKind)
			assert.Empty(t, edgeDiff(typeDef))
			assert.NotEmpty(t, slices.Collect(ir.TypeEdges(typeDef)), "a filled %s yields at least its common edges", typeKind)
		})
	}
}

// corpusTypeDefs decodes every golden document under the OpenAPI corpora and
// returns their type definitions.
func corpusTypeDefs(t *testing.T) []ir.TypeDef {
	t.Helper()
	var files []string
	for _, glob := range []string{
		"../testdata/golden/openapi/*.golden.json",
		"../testdata/conformance/openapi/*.golden.json",
	} {
		matches, err := filepath.Glob(glob)
		require.NoError(t, err)
		require.NotEmpty(t, matches, "glob %s matched no file", glob)
		files = append(files, matches...)
	}
	defs := make([]ir.TypeDef, 0, len(files))
	for _, file := range files {
		doc, err := irtest.ReadGolden(file)
		require.NoError(t, err)
		for _, typeDef := range doc.Types {
			defs = append(defs, typeDef)
		}
	}
	return defs
}

func TestTypeEdges_MatchesTheReflectionWalk(t *testing.T) {
	t.Parallel()
	total := 0
	for _, typeDef := range corpusTypeDefs(t) {
		assert.Empty(t, edgeDiff(typeDef), "type %s", typeDef.Common().ID)
		total += len(slices.Collect(ir.TypeEdges(typeDef)))
	}
	require.Positive(t, total, "the corpus must exercise at least one edge")
}

// TestTypeEdges_ADocRefIsNoEdge pins that prose naming a type leaves the graph
// as it was: a model whose description names itself or a sibling holds neither,
// so nothing that reads edges may call it recursive or the sibling reachable.
func TestTypeEdges_ADocRefIsNoEdge(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/m", Docs: ir.Docs{Description: "see Self and Other", Refs: []ir.DocRef{
		{StartByte: 4, EndByte: 8, Type: "type/m"},
		{StartByte: 13, EndByte: 18, Type: "type/other"},
	}}}
	assert.Empty(t, slices.Collect(ir.TypeEdges(model)))
}

func TestTypeEdges_SelfReferenceStillCounts(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "self", Base: &ir.TypeRef{Target: "self"}}
	assert.Equal(t, []ir.TypeID{"self"}, slices.Collect(ir.TypeEdges(model)))
	assert.Empty(t, edgeDiff(model))
}

// TestTypeEdges_SharedPointerIsFollowedFromEachField pins that TypeEdges and its
// oracle agree on a shared pointer: both read the tree the document's JSON
// encodes, one edge per field.
func TestTypeEdges_SharedPointerIsFollowedFromEachField(t *testing.T) {
	t.Parallel()
	value := &ir.Value{Kind: ir.ValueRefKind, Ref: &ir.ValueRef{Type: "type/shared"}}
	model := &ir.Model{Properties: []ir.Property{{Default: value}, {Default: value}}}
	assert.Equal(t, []ir.TypeID{"type/shared", "type/shared"}, slices.Collect(ir.TypeEdges(model)))
	assert.Empty(t, edgeDiff(model), "the reflection walk reaches the shared value from each field too")
}

func TestTypeEdges_StopsWhenTheConsumerBreaks(t *testing.T) {
	t.Parallel()
	for _, typeKind := range allKinds {
		t.Run(string(typeKind), func(t *testing.T) {
			t.Parallel()
			typeDef := newFilled(t, typeKind)
			full := slices.Collect(ir.TypeEdges(typeDef))
			for n := 1; n <= len(full); n++ {
				var got []ir.TypeID
				stopped := false
				ir.TypeEdges(typeDef)(func(id ir.TypeID) bool {
					require.False(t, stopped, "yield called again after it returned false")
					got = append(got, id)
					stopped = len(got) == n
					return !stopped
				})
				require.Equal(t, full[:n], got, "stopping after %d edges", n)
			}
		})
	}
}

func TestTypeEdges_NilYieldsNothing(t *testing.T) {
	t.Parallel()
	var nilModel *ir.Model
	var nilAny *ir.Any
	assert.Empty(t, slices.Collect(ir.TypeEdges(nil)))
	assert.Empty(t, slices.Collect(ir.TypeEdges(nilModel)))
	assert.Empty(t, slices.Collect(ir.TypeEdges(nilAny)))
}

func TestTypeEdges_NeverYieldsAnEmptyTarget(t *testing.T) {
	t.Parallel()
	model := &ir.Model{
		Base:       &ir.TypeRef{},
		Implements: []ir.TypeRef{{}},
		Properties: []ir.Property{{Default: &ir.Value{Ref: &ir.ValueRef{}, Constructor: &ir.ConstructorValue{}}}},
		Discriminator: &ir.Discriminator{
			Mapping: map[string]ir.TypeID{"x": ""},
		},
	}
	assert.Empty(t, slices.Collect(ir.TypeEdges(model)))
}

func TestTypeEdges_DiscriminatorMappingInSortedOrder(t *testing.T) {
	t.Parallel()
	union := &ir.Union{Discriminator: &ir.Discriminator{
		Mapping: map[string]ir.TypeID{"b": "type/b", "a": "type/a", "c": "type/c"},
		Default: "type/default",
	}}
	assert.Equal(t, []ir.TypeID{"type/a", "type/b", "type/c", "type/default"}, slices.Collect(ir.TypeEdges(union)))
}

// nestingArms wraps a value one level deeper through each way a Value holds
// another.
var nestingArms = map[string]func(ir.Value) ir.Value{
	"list": func(value ir.Value) ir.Value { return ir.Value{Kind: ir.ValueList, List: []ir.Value{value}} },
	"object": func(value ir.Value) ir.Value {
		return ir.Value{Kind: ir.ValueObject, Object: []ir.Field{{Name: "k", Value: value}}}
	},
	"ctor": func(value ir.Value) ir.Value {
		return ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{Args: []ir.Value{value}}}
	},
}

// nestedLiteral returns a literal whose value reaches a ref to "type/deep"
// through levels nested values.
func nestedLiteral(wrap func(ir.Value) ir.Value, levels int) *ir.Literal {
	value := ir.Value{Kind: ir.ValueRefKind, Ref: &ir.ValueRef{Type: "type/deep"}}
	for range levels {
		value = wrap(value)
	}
	return &ir.Literal{Value: value}
}

func TestTypeEdges_ValueNestingStopsPastTheBound(t *testing.T) {
	t.Parallel()
	for arm, wrap := range nestingArms {
		t.Run(arm, func(t *testing.T) {
			t.Parallel()
			at := nestedLiteral(wrap, ir.MaxWalkDepth)
			assert.Equal(t, []ir.TypeID{"type/deep"}, slices.Collect(ir.TypeEdges(at)), "a value at the bound is entered")
			past := nestedLiteral(wrap, ir.MaxWalkDepth+1)
			assert.Empty(t, slices.Collect(ir.TypeEdges(past)), "a value past the bound is not")
		})
	}
}

// TestTypeEdges_OnlyTruncatesWhereTheWalkAlreadyHas holds the reason TypeEdges
// can stop silently: every level of a value costs the reflection walk at least
// two steps against TypeEdges' one, so a value deep enough to cut TypeEdges has
// already cut WalkValues, whose truncation pass.Validate reports.
func TestTypeEdges_OnlyTruncatesWhereTheWalkAlreadyHas(t *testing.T) {
	t.Parallel()
	for arm, wrap := range nestingArms {
		t.Run(arm, func(t *testing.T) {
			t.Parallel()
			lit := nestedLiteral(wrap, ir.MaxWalkDepth+1)
			require.Empty(t, slices.Collect(ir.TypeEdges(lit)), "the value is past TypeEdges' bound")
			assert.True(t, ir.WalkValues(lit, "<root>", ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return true })),
				"WalkValues must have truncated on it too")
		})
	}
}

func TestTypeEdges_ArgumentWithoutValueFromYieldsItsType(t *testing.T) {
	t.Parallel()
	model := &ir.Model{Properties: []ir.Property{{
		Args: []ir.Parameter{{Type: ir.TypeRef{Target: "type/arg"}}},
	}}}
	assert.Equal(t, []ir.TypeID{"type/arg"}, slices.Collect(ir.TypeEdges(model)))
}

// edgeLiteral returns a literal holding value, and the edges TypeEdges yields
// from it.
func edgeLiteral(value ir.Value) []ir.TypeID {
	return slices.Collect(ir.TypeEdges(&ir.Literal{Value: value}))
}

// TestTypeEdges_ASelfContainingValueIsFollowedOnce holds TypeEdges to ending on a
// value that contains itself, for each of the three ways a value can: a
// constructor that is its own argument, a list that is its own element, an
// object that is its own member. Without the guard each is followed to the
// bound, yielding the edge beside the cycle once per level; with it, once.
func TestTypeEdges_ASelfContainingValueIsFollowedOnce(t *testing.T) {
	t.Parallel()
	leaf := ir.Value{Kind: ir.ValueRefKind, Ref: &ir.ValueRef{Type: "type/leaf"}}

	constructor := &ir.ConstructorValue{Scalar: "type/scalar"}
	constructor.Args = []ir.Value{leaf, {Kind: ir.ValueConstructor, Constructor: constructor}}

	list := []ir.Value{leaf, {}}
	list[1] = ir.Value{Kind: ir.ValueList, List: list}

	object := []ir.Field{{Name: "a", Value: leaf}, {}}
	object[1].Value = ir.Value{Kind: ir.ValueObject, Object: object}

	for _, tt := range []struct {
		name string
		v    ir.Value
		want []ir.TypeID
	}{
		{"a constructor", ir.Value{Kind: ir.ValueConstructor, Constructor: constructor}, []ir.TypeID{"type/scalar", "type/leaf"}},
		{"a list", ir.Value{Kind: ir.ValueList, List: list}, []ir.TypeID{"type/leaf"}},
		{"an object", ir.Value{Kind: ir.ValueObject, Object: object}, []ir.TypeID{"type/leaf"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, edgeLiteral(tt.v))
		})
	}
}

// TestTypeEdges_SharingWithoutACycleIsFollowedFromEachPlace is the other side:
// a constructor, a list or an object met twice, never from inside itself, is
// followed both times, as is a prefix of a list or an object from inside it.
func TestTypeEdges_SharingWithoutACycleIsFollowedFromEachPlace(t *testing.T) {
	t.Parallel()
	leaf := ir.Value{Kind: ir.ValueRefKind, Ref: &ir.ValueRef{Type: "type/leaf"}}
	twice := func(value ir.Value) ir.Value {
		return ir.Value{Kind: ir.ValueList, List: []ir.Value{value, value}}
	}

	constructor := ir.Value{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{Scalar: "type/scalar"}}
	list := ir.Value{Kind: ir.ValueList, List: []ir.Value{leaf}}
	object := ir.Value{Kind: ir.ValueObject, Object: []ir.Field{{Name: "a", Value: leaf}}}

	prefix := []ir.Value{leaf, {}}
	prefix[1] = ir.Value{Kind: ir.ValueList, List: prefix[:1]}
	members := []ir.Field{{Name: "a", Value: leaf}, {Name: "b"}}
	members[1].Value = ir.Value{Kind: ir.ValueObject, Object: members[:1]}

	assert.Equal(t, []ir.TypeID{"type/scalar", "type/scalar"}, edgeLiteral(twice(constructor)))
	assert.Equal(t, []ir.TypeID{"type/leaf", "type/leaf"}, edgeLiteral(twice(list)))
	assert.Equal(t, []ir.TypeID{"type/leaf", "type/leaf"}, edgeLiteral(twice(object)))
	assert.Equal(t, []ir.TypeID{"type/leaf", "type/leaf"}, edgeLiteral(ir.Value{Kind: ir.ValueList, List: prefix}))
	assert.Equal(t, []ir.TypeID{"type/leaf", "type/leaf"}, edgeLiteral(ir.Value{Kind: ir.ValueObject, Object: members}))
}
