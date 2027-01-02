// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstraintKeyword_AppliesToTheKindsOfItsTable pins which values each keyword
// bounds, the arms no conflict reaches among them, since a length or a count
// intersects any other: a conflicting one would cap only a value of its own
// kind. Every keyword has a row, and a value no constant names has none.
func TestConstraintKeyword_AppliesToTheKindsOfItsTable(t *testing.T) {
	t.Parallel()
	numbers := []ValueKind{ValueNumber, ValueInfinity, ValueNegativeInfinity, ValueNaN}
	text := []ValueKind{ValueString, ValueSymbol, ValueBytes}
	want := map[ConstraintKeyword][]ValueKind{
		ConstraintKeywordMin:                numbers,
		ConstraintKeywordExclusiveMin:       numbers,
		ConstraintKeywordMax:                numbers,
		ConstraintKeywordExclusiveMax:       numbers,
		ConstraintKeywordMultipleOf:         numbers,
		ConstraintKeywordPrecision:          numbers,
		ConstraintKeywordScale:              numbers,
		ConstraintKeywordMinLength:          text,
		ConstraintKeywordMaxLength:          text,
		ConstraintKeywordPattern:            text,
		ConstraintKeywordPatternMessage:     text,
		ConstraintKeywordMinItems:           {ValueList},
		ConstraintKeywordMaxItems:           {ValueList},
		ConstraintKeywordMinProperties:      {ValueObject},
		ConstraintKeywordMaxProperties:      {ValueObject},
		ConstraintKeywordPatternMessage + 1: nil,
	}
	for keyword := range ConstraintKeywords() {
		assert.Contains(t, want, keyword, "the test lists %s", keyword)
	}
	for keyword, kinds := range want {
		for _, kind := range []ValueKind{ValueNumber, ValueInfinity, ValueNegativeInfinity, ValueNaN, ValueString, ValueSymbol,
			ValueBytes, ValueList, ValueObject, ValueNull, ValueBool, ValueReference, ValueConstructor, ValueKind("unheard-of")} {
			assert.Equal(t, slices.Contains(kinds, kind), keyword.AppliesTo(kind), "keyword %d on %s", keyword, kind)
		}
	}
}

// TestIntersectionAnswer_CapsAValueEachConflictingKeywordBinds pins that a
// conflicting pattern or scale, which no one value holds, leaves unknown a valid answer
// for every kind of value it bounds, a symbol and bytes beside a string, and
// leaves a value of another kind admitted.
func TestIntersectionAnswer_CapsAValueEachConflictingKeywordBinds(t *testing.T) {
	t.Parallel()
	patterns := ConstraintIntersectionOf(&Constraints{Pattern: "^a"}).Intersect(ConstraintIntersectionOf(&Constraints{Pattern: "^b"}))
	scales := ConstraintIntersectionOf(&Constraints{Scale: new(int64(2))}).Intersect(ConstraintIntersectionOf(&Constraints{Scale: new(int64(3))}))
	require.NotZero(t, patterns.disagreeing)
	require.NotZero(t, scales.disagreeing)
	for _, tc := range []struct {
		name   string
		bounds ConstraintIntersection
		value  Value
		want   MatchResult
	}{
		{"a pattern, a string", patterns, Value{Kind: ValueString}, MatchUnknown},
		{"a pattern, a symbol", patterns, Value{Kind: ValueSymbol}, MatchUnknown},
		{"a pattern, bytes", patterns, Value{Kind: ValueBytes}, MatchUnknown},
		{"a pattern, a number", patterns, Value{Kind: ValueNumber, Number: "1"}, MatchValid},
		{"a scale, a number", scales, Value{Kind: ValueNumber, Number: "1"}, MatchUnknown},
		{"a scale, a symbol", scales, Value{Kind: ValueSymbol}, MatchValid},
	} {
		assert.Equal(t, tc.want, intersectionAnswer(tc.bounds, &tc.value, 0, nil, nil).admission, tc.name)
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
func membersByScan(members []EnumMember, value *Value, depth int) admissionAnswer {
	member := refused()
	for i := range members {
		switch sameValueAnswer(&members[i].Value, value, depth, nil).admission {
		case MatchValid:
			return admitted()
		case MatchUnknown:
			member = undecided()
		case MatchInvalid:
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
		{Kind: ValueObject, Object: []ObjectField{{Name: "a", Value: Value{Kind: ValueNumber, Number: "1e0"}}}},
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
				if got := members.judge(&pool[v], depth, nil); got != want {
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
// one redeclared and required by one declaration of it, and names RequiredProperties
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
			object.Object = append(object.Object, ObjectField{Name: name, Value: Value{Kind: ValueNull}})
		}
		return object
	}
	objects := []Value{holding(), holding("a"), holding("b"), holding("z"), holding("a", "z")}
	for _, model := range []*Model{
		{ID: "type/m"},
		{ID: "type/m", Properties: []Property{property("a", true), property("b", false)}},
		{ID: "type/m", Properties: []Property{property("a", false), property("a", true)}},
		{ID: "type/m", Properties: []Property{property("a", false)}, RequiredProperties: []string{"a", "z"}},
	} {
		types := TypeRegistry{model.ID: model}
		reader := NewValueChecker(types.Lookup, NewAliasChainIndex(types.Lookup), nil, nil)
		required := reader.modelFlatteningFactsOf(model.ID).required
		for i := range objects {
			want := requiredAnswer(required, &objectMembers{value: &objects[i]}, nil).admission == MatchInvalid
			assert.Equal(t, want, lacksOwnRequired(model, &objectMembers{value: &objects[i]}), "%+v over %+v", model, objects[i])
		}
	}
}

// TestPatternCache_CachesOverBudgetPatternAsScanned pins that a supported
// pattern whose expanded size exceeds remaining compile budget is recorded as
// patternScanned so subsequent lookups skip scanPattern.
func TestPatternCache_CachesOverBudgetPatternAsScanned(t *testing.T) {
	t.Parallel()
	cache := NewPatternCache(100)
	pattern := "a{1000}"
	assert.Equal(t, MatchUnknown, cache.Match(pattern, "b"))
	assert.Equal(t, 100, cache.BudgetLeft())
	recorded, cached := cache.matchers[pattern]
	require.True(t, cached, "over-budget supported pattern is cached")
	assert.Equal(t, patternScanned, recorded.state, "cached state is patternScanned")
	assert.Equal(t, 1006, recorded.size, "cached expanded size matches scanPattern")
	assert.Equal(t, MatchUnknown, cache.Match(pattern, "b"), "repeated lookup hits scanned cache")
	assert.Equal(t, 100, cache.BudgetLeft())
}

// TestPatternCache_BoundsCachedMatchersAndReserveBudget pins that PatternCache.store
// caps map growth at maxCachedMatchers while still upgrading existing entries,
// and that ReserveBudget stops at zero budget, scan budget, and maxCachedMatchers.
func TestPatternCache_BoundsCachedMatchersAndReserveBudget(t *testing.T) {
	t.Parallel()
	// Zero compile budget ReserveBudget is an immediate no-op with nil matchers map.
	zeroCache := NewPatternCache(0)
	bigInputs := make([]string, 5000)
	filler := make([]byte, 4090)
	for i := range filler {
		filler[i] = 'a'
	}
	suffix := string(filler)
	for i := range bigInputs {
		bigInputs[i] = string(rune('a'+i%26)) + string(rune('a'+(i/26)%26)) + string(rune('a'+(i/676)%26)) + suffix
	}
	zeroCache.ReserveBudget(bigInputs)
	assert.Nil(t, zeroCache.matchers, "zero-budget ReserveBudget allocates no matchers map")

	// Default budget ReserveBudget over 5000 x ~4KB patterns stops once scan budget
	// or compile budget runs out, keeping map size strictly bounded.
	defaultCache := NewPatternCache(DefaultPatternCompileBudget)
	defaultCache.ReserveBudget(bigInputs)
	assert.LessOrEqual(t, len(defaultCache.matchers), 65, "ReserveBudget caps scanned 4KB entries by budget")
	assert.Zero(t, defaultCache.BudgetLeft(), "ReserveBudget closes remaining budget when stopping early")

	// Exact compile-budget exhaustion mid-loop stops cleanly.
	exactCache := NewPatternCache(4)
	exactCache.ReserveBudget([]string{"^a", "^b", "^c"})
	assert.Zero(t, exactCache.BudgetLeft())
	assert.Len(t, exactCache.matchers, 2, "ReserveBudget stops once compile budget reaches zero")

	// Distinct short patterns past maxCachedMatchers stop at the cache cap,
	// while an already-reserved entry can still upgrade to patternCompiled.
	shortInputs := make([]string, maxCachedMatchers+64)
	for i := range shortInputs {
		shortInputs[i] = string([]byte{'^', byte('a' + i%26), byte('a' + (i/26)%26), byte('a' + (i/676)%26)})
	}
	capCache := NewPatternCache(DefaultPatternCompileBudget)
	capCache.ReserveBudget(shortInputs)
	assert.Len(t, capCache.matchers, maxCachedMatchers, "ReserveBudget caps matchers at maxCachedMatchers")
	assert.Zero(t, capCache.BudgetLeft(), "ReserveBudget zeroes budget when hitting maxCachedMatchers")
	assert.Equal(t, MatchValid, capCache.Match("^aaa", "aaa"), "reserved entry upgrades to compiled at full cache")
	assert.Equal(t, patternCompiled, capCache.matchers["^aaa"].state, "existing entry updated in place at cap")

	// store refuses new keys once len(matchers) >= maxCachedMatchers even with
	// compile budget remaining (e.g. non-BMP patternScanned entries).
	scanCache := NewPatternCache(DefaultPatternCompileBudget)
	for i := range maxCachedMatchers + 10 {
		pattern := string([]byte{'^', byte('a' + i%26), byte('a' + (i/26)%26), byte('a' + (i/676)%26)})
		assert.Equal(t, MatchUnknown, scanCache.Match(pattern, "\U0001f600"))
	}
	assert.Len(t, scanCache.matchers, maxCachedMatchers, "store caps matchers map at maxCachedMatchers")
}

// TestValueChecker_CapsMemberDeclarationCache pins that
// ValueChecker.memberDeclarations never grows past
// maxMemberDeclarationCache while continuing to judge properties accurately.
func TestValueChecker_CapsMemberDeclarationCache(t *testing.T) {
	t.Parallel()
	const propCount = maxMemberDeclarationCache + 20
	properties := make([]Property, propCount)
	for i := range propCount {
		name := string([]byte{'p', byte('a' + i%26), byte('a' + (i/26)%26), byte('a' + (i/676)%26)})
		properties[i] = Property{
			ID:       PropertyID("property/m/" + name),
			WireName: name,
			Type:     TypeRef{Target: PrimitiveTypeID(PrimitiveString)},
		}
	}
	types := TypeRegistry{
		PrimitiveTypeID(PrimitiveString): &Primitive{ID: PrimitiveTypeID(PrimitiveString), PrimitiveKind: PrimitiveString},
		"type/m":                         &Model{ID: "type/m", Properties: properties},
	}
	reader := NewValueChecker(types.Lookup, NewAliasChainIndex(types.Lookup), nil, nil)
	for i := range propCount {
		name := properties[i].WireName
		admission, _, ok := reader.Check(TypeRef{Target: "type/m"}, nil,
			Value{Kind: ValueObject, Object: []ObjectField{{Name: name, Value: Value{Kind: ValueString, String: "ok"}}}}, 100)
		require.True(t, ok)
		require.Equal(t, MatchValid, admission)
	}
	assert.Len(t, reader.memberDeclarations, maxMemberDeclarationCache, "memberDeclarations capped at maxMemberDeclarationCache")
	// Past cap, lookups still refuse mismatched property types accurately.
	last := properties[propCount-1].WireName
	admission, _, ok := reader.Check(TypeRef{Target: "type/m"}, nil,
		Value{Kind: ValueObject, Object: []ObjectField{{Name: last, Value: Value{Kind: ValueNumber, Number: "1"}}}}, 100)
	require.True(t, ok)
	assert.Equal(t, MatchInvalid, admission, "uncached property past cap still refuses invalid value")
}
