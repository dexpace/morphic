// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// The redeclaration-conflict helpers carry defensive guards for states a
// well-formed lowered document never reaches: a reference into no interned type,
// a base-less opaque scalar, and a cyclic base chain. These exercise those
// guards directly.

func TestKindOf_DanglingTargetIsNotResolved(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(nil)
	_, ok := judge(stubbed).kindOf(ir.TypeRef{Target: "type/missing"})
	assert.False(t, ok, "a target absent from the registry resolves to no primitive")
}

func TestKindOf_BaselessScalarIsNotResolved(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/opaque": &ir.Scalar{ID: "type/opaque"},
	})
	_, ok := judge(stubbed).kindOf(ir.TypeRef{Target: "type/opaque"})
	assert.False(t, ok, "a base-less opaque scalar has no underlying primitive")
}

func TestKindOf_CyclicBaseChainTerminates(t *testing.T) {
	t.Parallel()
	// A scalar whose Base points back at itself: the bounded walk must terminate
	// and report no primitive rather than spin.
	self := ir.TypeRef{Target: "type/cycle"}
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/cycle": &ir.Scalar{ID: "type/cycle", Base: &self},
	})
	_, ok := judge(stubbed).kindOf(self)
	assert.False(t, ok, "a cyclic base chain terminates without resolving")
}

// TestKindOf_ReadsTheFirstEncodingThatEncodes pins the encoding a kind walk
// reads a primitive under: the nearest alias's whose Encoding names a scheme
// (ir.Encoding.Encodes), so one stating only a media type, which says what the
// value holds and not how it is written, leaves a farther alias's format in
// force, and the chain reads as the held format alone.
func TestKindOf_ReadsTheFirstEncodingThatEncodes(t *testing.T) {
	t.Parallel()
	str := ir.TypeRef{Target: "type/primitive/string"}
	formatted := ir.TypeRef{Target: "type/formatted"}
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/formatted":        &ir.Scalar{ID: "type/formatted", Base: &str, Encoding: &ir.Encoding{Name: "time"}},
		"type/media":            &ir.Scalar{ID: "type/media", Base: &formatted, Encoding: &ir.Encoding{MediaType: "text/plain"}},
	})
	for _, id := range []ir.TypeID{"type/formatted", "type/media"} {
		kind, ok := judge(stubbed).kindOf(ir.TypeRef{Target: id})
		require.True(t, ok, "%s", id)
		assert.Empty(t, cmp.Diff(valueKind{primitive: ir.PrimitiveString, format: "time"}, kind, cmp.AllowUnexported(valueKind{})), "%s (-want +got)", id)
	}
}

func TestClassify_AnUnresolvableTargetIsUnrelated(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/model": &ir.Model{ID: "type/model"},
	})
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ir.TypeRef{Target: "type/model"}, ir.TypeRef{Target: "type/missing"}),
		"an unresolvable target is not judged disjoint from anything")
}

// TestClassify_MapAndModelAreOneObjectKind pins that a map and a model are no
// differing kinds: both are objects, so a redeclaration naming one beside the
// other is satisfiable. Kinds that are different shapes are disjoint, a map
// against a list included.
func TestClassify_MapAndModelAreOneObjectKind(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/map":   &ir.Map{ID: "type/map"},
		"type/model": declaring("type/model"),
		"type/list":  &ir.List{ID: "type/list"},
	})
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ref("type/map"), ref("type/model")), "map against model")
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ref("type/model"), ref("type/map")), "model against map")
	assert.Equal(t, relDisjoint, judge(stubbed).relate(ref("type/map"), ref("type/list")), "map against list")
	assert.Equal(t, relDisjoint, judge(stubbed).relate(ref("type/list"), ref("type/model")), "list against model")
}

// Every DecimalLiteral bound rests on one magnitude comparison, driven here over two
// values that differ, mostly at a magnitude math/big will not build as a rational
// at all. The larger and the smaller are asserted in both orders, so a comparison
// that only took the first would be caught.
//
// Every literal is built through ir.NewDecimalLiteral, the only way a bound reaches these
// helpers, so no row holds a pair that could not arrive.
func TestLargerAndSmallerNumber_OrderMagnitudesAtAnyScale(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		a, b            string
		larger, smaller string
	}{
		{name: "one exponent apart", a: "1e1000001", b: "1e1000002", larger: "1e1000002", smaller: "1e1000001"},
		{name: "one leading digit apart", a: "1e1000001", b: "2e1000001", larger: "2e1000001", smaller: "1e1000001"},
		{name: "a sign apart", a: "1e1000001", b: "-1e1000001", larger: "1e1000001", smaller: "-1e1000001"},
		{name: "too small for a rational", a: "1e-1000001", b: "2e-1000001", larger: "2e-1000001", smaller: "1e-1000001"},
		{name: "in a rational's own range", a: "3", b: "20", larger: "20", smaller: "3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := ir.NewDecimalLiteral(tc.a)
			require.NoError(t, err, "%q is a literal a schema may write", tc.a)
			b, err := ir.NewDecimalLiteral(tc.b)
			require.NoError(t, err, "%q is a literal a schema may write", tc.b)

			for _, pair := range [][2]ir.DecimalLiteral{{a, b}, {b, a}} {
				require.True(t, IntersectsWithoutDisagreement(&ir.Constraints{Min: &pair[0]}, &ir.Constraints{Min: &pair[1]}), "%s and %s have an order", pair[0], pair[1])
				larger := Constraints(&ir.Constraints{Min: &pair[0]}, &ir.Constraints{Min: &pair[1]}).Min
				assert.Equal(t, ir.DecimalLiteral(tc.larger), *larger, "larger of %s and %s", pair[0], pair[1])

				smaller := Constraints(&ir.Constraints{Max: &pair[0]}, &ir.Constraints{Max: &pair[1]}).Max
				assert.Equal(t, ir.DecimalLiteral(tc.smaller), *smaller, "smaller of %s and %s", pair[0], pair[1])
			}
		})
	}
}

// TestLargerAndSmallerNumber_KeepTheFirstSpellingOfOneNumber pins that one number
// written twice intersects to the first spelling, as a default written twice does: no
// magnitude is decided by which came first.
func TestLargerAndSmallerNumber_KeepTheFirstSpellingOfOneNumber(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]ir.DecimalLiteral{{"10", "1e1"}, {"1e1", "10"}} {
		lower := Constraints(&ir.Constraints{Min: &pair[0]}, &ir.Constraints{Min: &pair[1]})
		assert.Equal(t, pair[0], *lower.Min)
		upper := Constraints(&ir.Constraints{Max: &pair[0]}, &ir.Constraints{Max: &pair[1]})
		assert.Equal(t, pair[0], *upper.Max)
	}
}

func TestIsStructural_DistinguishesCompositeFromOpaque(t *testing.T) {
	t.Parallel()
	assert.True(t, isStructural(&ir.Model{ID: "type/model"}), "model is a structural type")
	assert.True(t, isStructural(&ir.List{ID: "type/list"}), "list is a structural type")
	assert.False(t, isStructural(&ir.Scalar{ID: "type/opaque"}), "base-less opaque scalar is not structural")
	assert.False(t, isStructural(&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString}), "primitive is not structural")
}

func TestClassify_OpaqueScalarVsPrimitiveIsUnrelated(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/opaque": &ir.Scalar{ID: "type/opaque"},
		"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
	})

	assert.Equal(t, relUnrelated, judge(stubbed).relate(ir.TypeRef{Target: "type/opaque"}, ir.TypeRef{Target: "type/string"}),
		"opaque scalar vs primitive is not flagged (never guess)")
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ir.TypeRef{Target: "type/string"}, ir.TypeRef{Target: "type/opaque"}),
		"primitive vs opaque scalar is not flagged (never guess)")
}

func TestClassify_StructuralVsPrimitiveIsDisjoint(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(map[ir.TypeID]ir.TypeDef{
		"type/model":  &ir.Model{ID: "type/model"},
		"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
	})

	assert.Equal(t, relDisjoint, judge(stubbed).relate(ir.TypeRef{Target: "type/model"}, ir.TypeRef{Target: "type/string"}),
		"model vs primitive is a provable conflict")
	assert.Equal(t, relDisjoint, judge(stubbed).relate(ir.TypeRef{Target: "type/string"}, ir.TypeRef{Target: "type/model"}),
		"primitive vs model is a provable conflict")
}

// The tests below reach constraintsConflict and Constraints for keywords
// no OpenAPI spec can drive them through. ir.Constraints is one struct
// shared by every user of the type (properties and lists alike), and the
// OpenAPI compiler does not yet populate Precision, Scale, PatternMessage, or
// the list-owned MinItems/MaxItems/UniqueItems trio from any wire keyword —
// so no YAML spec can drive a redeclaration through those fields. The merge
// and conflict logic must still be correct for them.

func TestConstraintsConflict_PatternMessageConflictReported(t *testing.T) {
	t.Parallel()
	a := &ir.Constraints{PatternMessage: "must be alphanumeric"}
	b := &ir.Constraints{PatternMessage: "must match the legacy format"}
	_, detail, ok := constraintsConflict(a, b)
	require.True(t, ok, "differing patternMessage is a conflict")
	assert.Contains(t, detail, "patternMessage")
	assert.Contains(t, detail, "must be alphanumeric")
	assert.Contains(t, detail, "must match the legacy format")
}

func TestConstraintsConflict_UniqueItemsNeverConflicts(t *testing.T) {
	t.Parallel()
	// UniqueItems is a bare bool: false cannot be distinguished from "not set",
	// so a differing UniqueItems must never be reported as a conflict in
	// either direction.
	cases := []struct {
		name string
		a, b bool
	}{
		{"true vs false", true, false},
		{"false vs true", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, ok := constraintsConflict(&ir.Constraints{UniqueItems: tc.a}, &ir.Constraints{UniqueItems: tc.b})
			assert.False(t, ok, "differing uniqueItems must not be reported as a conflict")
		})
	}
}

func TestConstraints_UniqueItemsIntersectsToTrue(t *testing.T) {
	t.Parallel()
	// allOf is an intersection: a collection satisfying both entries must be
	// unique whenever either entry requires it, so the merge always adopts
	// true and never downgrades true back to false.
	dst := Constraints(&ir.Constraints{UniqueItems: false}, &ir.Constraints{UniqueItems: true})
	require.NotNil(t, dst)
	assert.True(t, dst.UniqueItems, "dst adopts true from src")

	dst = Constraints(&ir.Constraints{UniqueItems: true}, &ir.Constraints{UniqueItems: false})
	require.NotNil(t, dst)
	assert.True(t, dst.UniqueItems, "dst is never downgraded from true to false")
}

func TestConstraints_AdoptsEveryUnsetKeyword(t *testing.T) {
	t.Parallel()
	// Every keyword ir.Constraints carries: dst leaves each one unset, so the
	// merge must adopt all of them from src, not just the ones exercised by
	// the spec-driven table tests in the compiler package, writing neither.
	five, ten := int64(5), int64(10)
	minVal, maxVal, multipleOf := ir.DecimalLiteral("1"), ir.DecimalLiteral("9"), ir.DecimalLiteral("2")
	exclMin, exclMax := ir.DecimalLiteral("0"), ir.DecimalLiteral("10")
	src := &ir.Constraints{
		Min: &minVal, ExclusiveMin: &exclMin,
		Max: &maxVal, ExclusiveMax: &exclMax,
		MultipleOf:     &multipleOf,
		Precision:      &ten,
		Scale:          &five,
		MinLength:      &five,
		MaxLength:      &ten,
		Pattern:        "^a$",
		PatternMessage: "must start with a",
		MinItems:       &five,
		MaxItems:       &ten,
		UniqueItems:    true,
		MinProperties:  &five,
		MaxProperties:  &ten,
	}
	merged := Constraints(&ir.Constraints{}, src)
	require.NotNil(t, merged)
	assert.Equal(t, src, merged, "every keyword is adopted")
	assert.NotSame(t, src.Min, merged.Min, "an intersection shares no pointer with what it intersects")
}

func TestConstraints_ABoundTakesItsTighterValue(t *testing.T) {
	t.Parallel()
	// Under allOf every bound holds, so each keyword both sides set takes the
	// value admitting fewer, whichever side wrote it. Both orders are taken
	// into one, so a merge keeping one side would fail one of them.
	loose := &ir.Constraints{
		Min: new(ir.DecimalLiteral("1")), ExclusiveMin: new(ir.DecimalLiteral("2")), Max: new(ir.DecimalLiteral("9")), ExclusiveMax: new(ir.DecimalLiteral("8")),
		MinLength: new(int64(3)), MaxLength: new(int64(7)), MinItems: new(int64(3)), MaxItems: new(int64(7)),
		MinProperties: new(int64(3)), MaxProperties: new(int64(7)), MultipleOf: new(ir.DecimalLiteral("2")),
	}
	tight := &ir.Constraints{
		Min: new(ir.DecimalLiteral("4")), ExclusiveMin: new(ir.DecimalLiteral("5")), Max: new(ir.DecimalLiteral("6")), ExclusiveMax: new(ir.DecimalLiteral("5.5")),
		MinLength: new(int64(4)), MaxLength: new(int64(6)), MinItems: new(int64(4)), MaxItems: new(int64(6)),
		MinProperties: new(int64(4)), MaxProperties: new(int64(6)), MultipleOf: new(ir.DecimalLiteral("6")),
	}
	for name, pair := range map[string][2]*ir.Constraints{"looser first": {loose, tight}, "tighter first": {tight, loose}} {
		first := *pair[0]
		assert.Equal(t, tight, Constraints(&first, pair[1]), name)
	}
}

func TestConstraints_AKeywordWithNoOrderKeepsTheFirst(t *testing.T) {
	t.Parallel()
	a := &ir.Constraints{Pattern: "^a$", PatternMessage: "a", Precision: new(int64(4)), Scale: new(int64(2))}
	b := &ir.Constraints{Pattern: "^b$", PatternMessage: "b", Precision: new(int64(9)), Scale: new(int64(1))}
	merged := *a
	assert.Equal(t, a, Constraints(&merged, b))
}

func TestConstraints_APairWithNoIntersectionKeepsTheFirst(t *testing.T) {
	t.Parallel()
	// A pair no one value states is reported by constraintsConflict, and the
	// field keeps the first of it: a failed intersect writes nothing, since what it
	// returns is no value.
	a := &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3")), Min: new(ir.DecimalLiteral("1"))}
	b := &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("nan")), Min: new(ir.DecimalLiteral("nan"))}
	merged := *a
	assert.Equal(t, a, Constraints(&merged, b))
}

func TestConstraints_NilOperands(t *testing.T) {
	t.Parallel()
	// A nil dst adopts src wholesale; a nil src leaves dst untouched; both nil
	// stays nil.
	full := &ir.Constraints{Pattern: "^a$"}
	assert.Same(t, full, Constraints(nil, full), "nil dst adopts src wholesale")
	assert.Same(t, full, Constraints(full, nil), "nil src leaves dst untouched")
	assert.Nil(t, Constraints(nil, nil))
}

func TestConstraintsConflict_DeterministicKeywordOrder(t *testing.T) {
	t.Parallel()
	// precision is checked before pattern in constraintsConflict's fixed order,
	// so when both conflict at once the reported keyword is always precision,
	// never pattern.
	a := &ir.Constraints{Precision: new(int64(2)), Pattern: "^a$"}
	b := &ir.Constraints{Precision: new(int64(3)), Pattern: "^b$"}
	_, detail, ok := constraintsConflict(a, b)
	require.True(t, ok)
	assert.Contains(t, detail, "precision", "the earlier-checked keyword is reported")
	assert.NotContains(t, detail, "pattern", "the later-checked keyword is not also reported")
}

// TestClassify_ALiteralOverlapsWhatHoldsValues pins that a literal against a
// type with a primitive kind no held format narrows is an overlap, never
// reported as nothing, while a literal against another of a different value, or
// a scalar literal against a structure, conflicts, and a dangling target is
// reported as nothing.
func TestClassify_ALiteralOverlapsWhatHoldsValues(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(judgeRegistry())

	assert.Equal(t, relDisjoint, judge(stubbed).relate(ref("type/lit-a"), ref("type/lit-x")))
	assert.Equal(t, relOverlap, judge(stubbed).relate(ref("type/lit-1"), ref("type/enum-int")))
	assert.Equal(t, relOverlap, judge(stubbed).relate(ref("type/scalar-str"), ref("type/lit-a")))
	assert.Equal(t, relDisjoint, judge(stubbed).relate(ref("type/lit-a"), ref("type/model")))
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ref("type/absent"), ref("type/primitive/string")))
	assert.Equal(t, relUnrelated, judge(stubbed).relate(ref("type/primitive/string"), ref("type/absent")))
}

// TestIntersectsWithoutDisagreement_ANoOrderPairDisagrees pins what
// IntersectsWithoutDisagreement asks of constraintsConflict: two ordered bounds
// always intersect, and two values of a keyword with no order intersect only
// where they are one.
func TestIntersectsWithoutDisagreement_ANoOrderPairDisagrees(t *testing.T) {
	t.Parallel()
	assert.True(t, IntersectsWithoutDisagreement(&ir.Constraints{MaxLength: new(int64(3))}, &ir.Constraints{MaxLength: new(int64(5))}))
	assert.True(t, IntersectsWithoutDisagreement(&ir.Constraints{Pattern: "a"}, &ir.Constraints{Pattern: "a"}))
	assert.False(t, IntersectsWithoutDisagreement(&ir.Constraints{Pattern: "a"}, &ir.Constraints{Pattern: "b"}))
	assert.True(t, IntersectsWithoutDisagreement(nil, &ir.Constraints{Pattern: "b"}), "nothing conflicts with nothing")
}
