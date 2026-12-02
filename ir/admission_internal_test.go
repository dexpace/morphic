// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKeywordBinds_NamesTheKindEachKeywordBounds pins which value each keyword
// bounds, the arms no conflict reaches among them, since a length or a count
// meets any other: a conflicting one would cap only a value of its own kind.
func TestKeywordBinds_NamesTheKindEachKeywordBounds(t *testing.T) {
	t.Parallel()
	for keyword, kinds := range map[ConstraintKeyword][]ValueKind{
		ConstraintKeywordMin:                {ValueNumber},
		ConstraintKeywordPrecision:          {ValueNumber},
		ConstraintKeywordMinLength:          {ValueString, ValueBytes},
		ConstraintKeywordMaxLength:          {ValueString, ValueBytes},
		ConstraintKeywordPattern:            {ValueString},
		ConstraintKeywordPatternMessage:     {ValueString},
		ConstraintKeywordMinItems:           {ValueList},
		ConstraintKeywordMaxItems:           {ValueList},
		ConstraintKeywordMinProperties:      {ValueObject},
		ConstraintKeywordMaxProperties:      {ValueObject},
		ConstraintKeywordPatternMessage + 1: nil,
	} {
		for _, kind := range []ValueKind{ValueNumber, ValueString, ValueBytes, ValueList, ValueObject, ValueNull} {
			want := false
			for _, binds := range kinds {
				want = want || binds == kind
			}
			assert.Equal(t, want, keywordBinds(keyword, kind), "keyword %d on %s", keyword, kind)
		}
	}
}

// TestNumericOrder_OrdersNoValueBesideANumberAnInfinityOrNaN pins numericOrder's
// answers: a number by its decimal, each infinity past every limit on its side,
// and NaN, any other kind and a kind no Value holds ordered against none.
func TestNumericOrder_OrdersNoValueBesideANumberAnInfinityOrNaN(t *testing.T) {
	t.Parallel()
	two, err := ParseDecimal("2")
	require.NoError(t, err)
	three, err := ParseDecimal("3")
	require.NoError(t, err)
	for _, tc := range []struct {
		kind    ValueKind
		order   int
		ordered bool
	}{
		{ValueNumber, -1, true}, {ValueInfinity, 1, true}, {ValueNegativeInfinity, -1, true},
		{ValueNaN, 0, false}, {ValueString, 0, false}, {ValueKind("unheard-of"), 0, false},
	} {
		order, ordered := numericOrder(tc.kind, two, three)
		assert.Equal(t, tc.order, order, "%s", tc.kind)
		assert.Equal(t, tc.ordered, ordered, "%s", tc.kind)
	}
}

// membersByScan is the comparison of value with each member in turn that
// enumMembers replaces, kept as the oracle it is held to.
func membersByScan(members []EnumMember, value *Value, depth int) verdict {
	member := refused()
	for i := range members {
		switch sameValueVerdict(&members[i].Value, value, depth).admission {
		case AdmitsYes:
			return admitted()
		case AdmitsUnknown:
			member = undecided()
		case AdmitsNo:
		}
	}
	return member
}

// nestedList is a list holding one number levels lists down: the number at
// levels nesting.
func nestedList(levels int) Value {
	value := Value{Kind: ValueNumber, Number: "1"}
	for range levels {
		value = Value{Kind: ValueList, List: []Value{value}}
	}
	return value
}

// TestEnumMembers_AnswerAsEachMemberComparedInTurn holds a lookup among an
// enum's members to the comparison with each that it replaces, over every set
// of at most three of a pool of values of each kind, a kind no Value holds,
// numbers spelled alike and apart and lists nested to either side of
// maxAdmitsDepth among them, each judged at depths either side of it.
func TestEnumMembers_AnswerAsEachMemberComparedInTurn(t *testing.T) {
	t.Parallel()
	pool := []Value{
		{Kind: ValueNull}, {Kind: ValueBool, Bool: true}, {Kind: ValueBool}, {Kind: ValueString, String: "1"},
		{Kind: ValueNumber, Number: "1"}, {Kind: ValueNumber, Number: "1.0"}, {Kind: ValueNumber, Number: "2"},
		{Kind: ValueNumber, Number: "1p4"}, {Kind: ValueList}, nestedList(1), nestedList(2),
		nestedList(maxAdmitsDepth - 1), nestedList(maxAdmitsDepth + 1),
		{Kind: ValueObject, Object: []Field{{Name: "a", Value: Value{Kind: ValueNumber, Number: "1e0"}}}},
		{Kind: ValueList, List: []Value{{Kind: ValueBytes, Bytes: []byte("b")}}},
		{Kind: ValueBytes, Bytes: []byte("1")}, {Kind: ValueSymbol, String: "1"}, {Kind: ValueInfinity}, {Kind: ValueNaN},
		{Kind: ValueKind("unheard-of")},
	}
	var sets [][]EnumMember
	for i := -1; i < len(pool); i++ {
		for j := i; j < len(pool); j++ {
			for k := j; k < len(pool); k++ {
				var set []EnumMember
				for _, at := range []int{i, j, k} {
					if at >= 0 {
						set = append(set, EnumMember{Value: pool[at]})
					}
				}
				sets = append(sets, set)
			}
		}
	}
	compared := 0
	for _, set := range sets {
		members := readEnumMembers(set)
		for v := range pool {
			for _, depth := range []int{0, 1, 2, maxAdmitsDepth - 1, maxAdmitsDepth, maxAdmitsDepth + 1} {
				want := membersByScan(set, &pool[v], depth)
				if got := members.judge(&pool[v], depth); got != want {
					t.Fatalf("members %v, value %v at depth %d: lookup %v, scan %v", set, pool[v], depth, got.admission, want.admission)
				}
				compared++
			}
		}
	}
	require.Positive(t, compared)
}

// TestLacksOwnRequired_AnswersAsTheFlatteningRequires holds a model composing
// nothing, its members read alone, to its flattening's required members, over
// objects holding each member and none: a property each declaration requires,
// one redeclared and required by one declaration of it, and names Requires
// lists, declared and not.
func TestLacksOwnRequired_AnswersAsTheFlatteningRequires(t *testing.T) {
	t.Parallel()
	property := func(wire string, required bool) Property {
		return Property{ID: PropertyID("property/m/" + wire), WireName: wire, Required: required,
			Type: TypeRef{Target: PrimitiveTypeID(PrimitiveString)}}
	}
	holding := func(names ...string) Value {
		object := Value{Kind: ValueObject}
		for _, name := range names {
			object.Object = append(object.Object, Field{Name: name, Value: Value{Kind: ValueNull}})
		}
		return object
	}
	objects := []Value{holding(), holding("a"), holding("b"), holding("z"), holding("a", "z")}
	for _, model := range []*Model{
		{ID: "type/m"},
		{ID: "type/m", Properties: []Property{property("a", true), property("b", false)}},
		{ID: "type/m", Properties: []Property{property("a", false), property("a", true)}},
		{ID: "type/m", Properties: []Property{property("a", false)}, Requires: []string{"a", "z"}},
	} {
		types := TypeRegistry{model.ID: model}
		reader := NewValueAdmissionReader(types.Lookup, NewAliasChainIndex(types.Lookup), nil)
		required := reader.modelFactsOf(model.ID).required
		for i := range objects {
			want := requiredVerdict(required, &objectMembers{value: &objects[i]}).admission == AdmitsNo
			assert.Equal(t, want, lacksOwnRequired(model, &objectMembers{value: &objects[i]}), "%+v over %+v", model, objects[i])
		}
	}
}
