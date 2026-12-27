// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// scalarChains returns the Scalar of every type built plans, by type.
func scalarChains(built *plan.Plan) map[ir.TypeID]*plan.ScalarChain {
	chains := map[ir.TypeID]*plan.ScalarChain{}
	for id, typePlan := range built.Types {
		chains[id] = typePlan.Scalar
	}
	return chains
}

// scalarChain returns the Scalar built plans for id, requiring one.
func scalarChain(t *testing.T, built *plan.Plan, id ir.TypeID) *plan.ScalarChain {
	t.Helper()
	require.NotNil(t, built, "a plan was built")
	chain := built.Types[id].Scalar
	require.NotNil(t, chain, "%s is planned as a scalar", id)
	return chain
}

// TestBuild_WalksAScalarChainToItsRoot plans, in one registry, a scalar of
// every way its Base chain ends, and types that are no scalar.
func TestBuild_WalksAScalarChainToItsRoot(t *testing.T) {
	t.Parallel()
	modelNote := irtest.ModelOf("type/model-note", func(m *ir.Model) {
		m.Anonymous = true
		m.Base = &ir.TypeRef{Target: "type/enum"}
	})
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		irtest.ScalarOf("type/plain", "type/string"),
		irtest.ScalarOf("type/twice", "type/plain"),
		irtest.ScalarOf("type/thrice", "type/twice"),
		irtest.ModelOf("type/model", nil),
		&ir.Enum{ID: "type/enum", ValueType: ir.PrimitiveString, Closed: true},
		&ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/string"},
			Constraints: &ir.Constraints{MaxItems: new(int64(3))}},
		&ir.Union{ID: "type/union", Closed: true},
		irtest.ScalarOf("type/over-model", "type/model"),
		irtest.ScalarOf("type/over-enum", "type/enum"),
		irtest.ScalarOf("type/over-list", "type/list"),
		irtest.ScalarOf("type/over-union", "type/union"),
		decorator("type/note", "type/string"),
		irtest.ScalarOf("type/over-note", "type/note"),
		modelNote,
		irtest.ScalarOf("type/over-model-note", modelNote.ID),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/over-opaque", "type/opaque"),
		irtest.ScalarOf("type/dangling", "type/missing"),
		irtest.ScalarOf("type/over-nil-scalar", "type/nil-scalar"),
		irtest.ScalarOf("type/over-untyped", "type/untyped"),
		irtest.ScalarOf("type/loop-a", "type/loop-b"),
		irtest.ScalarOf("type/loop-b", "type/loop-a"),
		irtest.ScalarOf("type/ring-a", "type/ring-b"),
		irtest.ScalarOf("type/ring-b", "type/ring-c"),
		irtest.ScalarOf("type/ring-c", "type/ring-a"),
	)
	doc.Types["type/nil-scalar"] = (*ir.Scalar)(nil)
	doc.Types["type/untyped"] = nil

	built := build(t, doc, plan.Policy{})

	rootedAt := func(root ir.TypeID) *plan.ScalarChain { return &plan.ScalarChain{Root: root} }
	want := map[ir.TypeID]*plan.ScalarChain{
		"type/string": nil, "type/model": nil, "type/enum": nil, "type/list": nil, "type/union": nil,
		"type/model-note": nil, "type/nil-scalar": nil, "type/untyped": nil,
		"type/plain":           rootedAt("type/string"),
		"type/twice":           rootedAt("type/string"),
		"type/thrice":          rootedAt("type/string"),
		"type/over-model":      rootedAt("type/model"),
		"type/over-enum":       rootedAt("type/enum"),
		"type/over-list":       rootedAt("type/list"),
		"type/over-union":      rootedAt("type/union"),
		"type/note":            rootedAt("type/string"),
		"type/over-note":       rootedAt("type/string"),
		"type/over-model-note": rootedAt(modelNote.ID),
		"type/opaque":          rootedAt(""),
		"type/over-opaque":     rootedAt(""),
		"type/dangling":        rootedAt(""),
		"type/over-nil-scalar": rootedAt(""),
		"type/over-untyped":    rootedAt(""),
		"type/loop-a":          rootedAt(""),
		"type/loop-b":          rootedAt(""),
		"type/ring-a":          rootedAt(""),
		"type/ring-b":          rootedAt(""),
		"type/ring-c":          rootedAt(""),
	}
	assert.Empty(t, cmp.Diff(want, scalarChains(built)), "(-want +got)")
}

// chainOver builds the document of the scalar type/near over type/far over a
// string, each stating the constraints given.
func chainOver(near, far *ir.Constraints) *ir.Document {
	nearScalar := irtest.ScalarOf("type/near", "type/far")
	nearScalar.Constraints = near
	farScalar := irtest.ScalarOf("type/far", "type/string")
	farScalar.Constraints = far
	return irtest.DocOf(nearScalar, farScalar, &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
}

// TestBuild_IntersectsAScalarChainsConstraints intersects the constraints of
// a scalar and its base, each bound tighter on one side, and holds the
// intersection to one entry keeping the tighter by ir.Decimal, the nearer's
// text on a tie, and passing over a bound that does not parse. A message goes
// with the pattern beside it, so one with no pattern describes none other.
func TestBuild_IntersectsAScalarChainsConstraints(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		near, far ir.Constraints
		want      ir.Constraints
	}{
		{"a floor tighter at the scalar", ir.Constraints{Min: new(ir.DecimalLiteral("5"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("3"))}, ir.Constraints{Min: new(ir.DecimalLiteral("5"))}},
		{"a floor tighter at the base", ir.Constraints{Min: new(ir.DecimalLiteral("3"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("5"))}, ir.Constraints{Min: new(ir.DecimalLiteral("5"))}},
		{"an exclusive floor tighter at the scalar", ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))},
			ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("3"))}, ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))}},
		{"an exclusive floor tighter at the base", ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("3"))},
			ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))}, ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("5"))}},
		{"a ceiling tighter at the scalar", ir.Constraints{Max: new(ir.DecimalLiteral("3"))},
			ir.Constraints{Max: new(ir.DecimalLiteral("5"))}, ir.Constraints{Max: new(ir.DecimalLiteral("3"))}},
		{"a ceiling tighter at the base", ir.Constraints{Max: new(ir.DecimalLiteral("5"))},
			ir.Constraints{Max: new(ir.DecimalLiteral("3"))}, ir.Constraints{Max: new(ir.DecimalLiteral("3"))}},
		{"an exclusive ceiling tighter at the scalar", ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("3"))},
			ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("5"))}, ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("3"))}},
		{"an exclusive ceiling tighter at the base", ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("5"))},
			ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("3"))}, ir.Constraints{ExclusiveMax: new(ir.DecimalLiteral("3"))}},
		{"an inclusive and an exclusive floor from two levels", ir.Constraints{Min: new(ir.DecimalLiteral("1"))},
			ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("0"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("1")), ExclusiveMin: new(ir.DecimalLiteral("0"))}},
		{"nine against ten", ir.Constraints{Min: new(ir.DecimalLiteral("9"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("10"))}, ir.Constraints{Min: new(ir.DecimalLiteral("10"))}},
		{"two negative fractions", ir.Constraints{Min: new(ir.DecimalLiteral("-0.5"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("-0.25"))}, ir.Constraints{Min: new(ir.DecimalLiteral("-0.25"))}},
		{"two values past a float's range", ir.Constraints{Min: new(ir.DecimalLiteral("1e1000001"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("2e1000001"))}, ir.Constraints{Min: new(ir.DecimalLiteral("2e1000001"))}},
		{"two values a float holds as one", ir.Constraints{Max: new(ir.DecimalLiteral("0.10000000000000000000001"))},
			ir.Constraints{Max: new(ir.DecimalLiteral("0.1"))}, ir.Constraints{Max: new(ir.DecimalLiteral("0.1"))}},
		{"a tie written two ways", ir.Constraints{Min: new(ir.DecimalLiteral("1.0")), Max: new(ir.DecimalLiteral("2"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("1")), Max: new(ir.DecimalLiteral("2.0"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("1.0")), Max: new(ir.DecimalLiteral("2"))}},
		{"a floor at the scalar that does not parse", ir.Constraints{Min: new(ir.DecimalLiteral("five"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("3"))}, ir.Constraints{Min: new(ir.DecimalLiteral("3"))}},
		{"a ceiling at the scalar that does not parse", ir.Constraints{Max: new(ir.DecimalLiteral("five"))},
			ir.Constraints{Max: new(ir.DecimalLiteral("3"))}, ir.Constraints{Max: new(ir.DecimalLiteral("3"))}},
		{"a floor at the scalar that does not parse over a negative one", ir.Constraints{Min: new(ir.DecimalLiteral("five"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("-3"))}, ir.Constraints{Min: new(ir.DecimalLiteral("-3"))}},
		{"a bound at the base that does not parse", ir.Constraints{Max: new(ir.DecimalLiteral("3"))},
			ir.Constraints{Max: new(ir.DecimalLiteral("five"))}, ir.Constraints{Max: new(ir.DecimalLiteral("3"))}},
		{"bounds at both that do not parse", ir.Constraints{Min: new(ir.DecimalLiteral("five"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("six"))}, ir.Constraints{Min: new(ir.DecimalLiteral("five"))}},
		{"counts tighter at the scalar", ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)),
		}, ir.Constraints{
			MinLength: new(int64(2)), MaxLength: new(int64(9)), MinItems: new(int64(2)), MaxItems: new(int64(9)),
			MinProperties: new(int64(2)), MaxProperties: new(int64(9)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)),
		}},
		{"counts tighter at the base", ir.Constraints{
			MinLength: new(int64(2)), MaxLength: new(int64(9)), MinItems: new(int64(2)), MaxItems: new(int64(9)),
			MinProperties: new(int64(2)), MaxProperties: new(int64(9)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)),
		}},
		{"a count at one level only", ir.Constraints{MinLength: new(int64(1))}, ir.Constraints{MaxLength: new(int64(5))},
			ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(5))}},
		{"unique items at the base only", ir.Constraints{MinItems: new(int64(1))}, ir.Constraints{UniqueItems: true},
			ir.Constraints{MinItems: new(int64(1)), UniqueItems: true}},
		{"unique items at the scalar only", ir.Constraints{UniqueItems: true}, ir.Constraints{MinItems: new(int64(1))},
			ir.Constraints{MinItems: new(int64(1)), UniqueItems: true}},
		{"one modulus written two ways", ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))},
			ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2.0"))}, ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))}},
		{"a modulus at the scalar only", ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("0"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("0")), MultipleOf: new(ir.DecimalLiteral("3"))}},
		{"a modulus at the base only", ir.Constraints{Min: new(ir.DecimalLiteral("0"))},
			ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))},
			ir.Constraints{Min: new(ir.DecimalLiteral("0")), MultipleOf: new(ir.DecimalLiteral("3"))}},
		{"a modulus at the scalar that does not parse", ir.Constraints{MultipleOf: new(ir.DecimalLiteral("two"))},
			ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))}, ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))}},
		{"a modulus at the base that does not parse", ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))},
			ir.Constraints{MultipleOf: new(ir.DecimalLiteral("two"))}, ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))}},
		{"moduli at both that do not parse", ir.Constraints{MultipleOf: new(ir.DecimalLiteral("two"))},
			ir.Constraints{MultipleOf: new(ir.DecimalLiteral("three"))}, ir.Constraints{MultipleOf: new(ir.DecimalLiteral("two"))}},
		{"one pattern at both", ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"},
			ir.Constraints{Pattern: "^a", PatternMessage: "begins with a"},
			ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"}},
		{"one pattern at both, the message at the base only", ir.Constraints{Pattern: "^a"},
			ir.Constraints{Pattern: "^a", PatternMessage: "begins with a"},
			ir.Constraints{Pattern: "^a", PatternMessage: "begins with a"}},
		{"a pattern at the scalar only", ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"},
			ir.Constraints{MinLength: new(int64(1))},
			ir.Constraints{MinLength: new(int64(1)), Pattern: "^a", PatternMessage: "starts with a"}},
		{"a pattern at the base only", ir.Constraints{MinLength: new(int64(1))},
			ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"},
			ir.Constraints{MinLength: new(int64(1)), Pattern: "^a", PatternMessage: "starts with a"}},
		{"a message with no pattern at either", ir.Constraints{MinLength: new(int64(1))},
			ir.Constraints{PatternMessage: "a note"},
			ir.Constraints{MinLength: new(int64(1)), PatternMessage: "a note"}},
		{"a message with no pattern at both", ir.Constraints{PatternMessage: "a note"},
			ir.Constraints{PatternMessage: "another note"}, ir.Constraints{PatternMessage: "a note"}},
		{"a message with no pattern over a pattern", ir.Constraints{PatternMessage: "a note"},
			ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"},
			ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"}},
		{"a pattern over a message with no pattern", ir.Constraints{Pattern: "^a"},
			ir.Constraints{PatternMessage: "a note"}, ir.Constraints{Pattern: "^a"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			near, far := tc.near, tc.far
			doc := chainOver(&near, &far)

			built := build(t, doc, plan.Policy{})

			got := scalarChain(t, built, "type/near")
			want := &plan.ScalarChain{Constraints: []*ir.Constraints{&tc.want}, Root: "type/string"}
			assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
			base := scalarChain(t, built, "type/far").Constraints
			require.Len(t, base, 1)
			assert.Same(t, &far, base[0], "the base states its constraints alone")
		})
	}
}

// pointerFields returns each non-nil pointer field of constraints.
func pointerFields(constraints *ir.Constraints) map[string]uintptr {
	fields := map[string]uintptr{}
	value := reflect.ValueOf(constraints).Elem()
	for i := range value.NumField() {
		field := value.Field(i)
		if field.Kind() == reflect.Pointer && !field.IsNil() {
			fields[value.Type().Field(i).Name] = field.Pointer()
		}
	}
	return fields
}

// TestBuild_OwnsOnlyTheConstraintsItIntersects holds where a chain's constraints
// live: the document's own where one scalar states them, at either level, and
// structs of the plan's own, aliasing no field of the document and leaving it
// as it was, where two do.
func TestBuild_OwnsOnlyTheConstraintsItIntersects(t *testing.T) {
	t.Parallel()
	stated := &ir.Constraints{MinLength: new(int64(1)), MultipleOf: new(ir.DecimalLiteral("2")), Pattern: "^a"}

	atScalar := scalarChain(t, build(t, chainOver(stated, nil), plan.Policy{}), "type/near").Constraints
	require.Len(t, atScalar, 1, "one scalar states one entry")
	assert.Same(t, stated, atScalar[0], "the scalar's own")
	atBase := scalarChain(t, build(t, chainOver(nil, stated), plan.Policy{}), "type/near").Constraints
	require.Len(t, atBase, 1, "one scalar states one entry")
	assert.Same(t, stated, atBase[0], "the base's own")
	assert.Nil(t, scalarChain(t, build(t, chainOver(nil, nil), plan.Policy{}), "type/near").Constraints,
		"no scalar states any")

	var near, far ir.Constraints
	irtest.Fill(t, &near)
	irtest.Fill(t, &far)
	near.Pattern, near.MultipleOf = "^near", new(ir.DecimalLiteral("2"))
	far.Pattern, far.MultipleOf = "^far", new(ir.DecimalLiteral("3"))
	doc := chainOver(&near, &far)
	before := irtest.MarshalJSON(t, doc)

	intersected := scalarChain(t, build(t, doc, plan.Policy{}), "type/near").Constraints

	require.Len(t, intersected, 3, "the intersected bounds, then the base's pattern and modulus")
	documents := map[uintptr]string{}
	for name, address := range pointerFields(&near) {
		documents[address] = "the scalar's " + name
	}
	for name, address := range pointerFields(&far) {
		documents[address] = "the base's " + name
	}
	assert.Len(t, pointerFields(intersected[0]), len(pointerFields(&near)), "every pointer field both set is set")
	for i, entry := range intersected {
		assert.NotSame(t, &near, entry)
		assert.NotSame(t, &far, entry)
		for name, address := range pointerFields(entry) {
			assert.NotContains(t, documents, address, "entry %d's %s points at a document field", i, name)
		}
	}
	assert.Equal(t, before, irtest.MarshalJSON(t, doc))

	unparsedNear := ir.Constraints{MultipleOf: new(ir.DecimalLiteral("two"))}
	unparsedFar := ir.Constraints{MultipleOf: new(ir.DecimalLiteral("three"))}
	unparsed := scalarChain(t, build(t, chainOver(&unparsedNear, &unparsedFar), plan.Policy{}), "type/near").Constraints
	require.Len(t, unparsed, 1, "no modulus parses, so the nearest is kept alone")
	assert.NotSame(t, unparsedNear.MultipleOf, unparsed[0].MultipleOf, "a modulus no scalar's parses is copied too")
}

// TestBuild_OwnsNothingACycleMeetsTwice plans a cycle of two scalars, one of
// them stating constraints and an encoding, and holds both chains to the
// document's own: a walk around the cycle reads that scalar again, and
// meeting one scalar twice is one stating them.
func TestBuild_OwnsNothingACycleMeetsTwice(t *testing.T) {
	t.Parallel()
	for _, stating := range []ir.TypeID{"type/loop-a", "type/loop-b"} {
		t.Run(string(stating), func(t *testing.T) {
			t.Parallel()
			constraints := &ir.Constraints{MinLength: new(int64(1)), Pattern: "^a"}
			encoding := &ir.Encoding{Name: "base64"}
			doc := irtest.DocOf(irtest.ScalarOf("type/loop-a", "type/loop-b"), irtest.ScalarOf("type/loop-b", "type/loop-a"))
			declared, ok := doc.Types[stating].(*ir.Scalar)
			require.True(t, ok)
			declared.Constraints, declared.Encoding = constraints, encoding

			built := build(t, doc, plan.Policy{})

			for _, id := range []ir.TypeID{"type/loop-a", "type/loop-b"} {
				chain := scalarChain(t, built, id)
				require.Len(t, chain.Constraints, 1, "the chain of %s", id)
				assert.Same(t, constraints, chain.Constraints[0], "the chain of %s", id)
				assert.Same(t, encoding, chain.Encoding, "the chain of %s", id)
			}
		})
	}
}

// TestBuild_HoldsEveryPatternAndModulusOfAChain plans a chain of three
// scalars in all six orders, two stating one modulus written two ways and the
// third a multiple of it, two one pattern, the message at one of them, and
// holds the head's constraints to an intersection of every pattern and modulus,
// nearest first, each once, finding nothing to report.
func TestBuild_HoldsEveryPatternAndModulusOfAChain(t *testing.T) {
	t.Parallel()
	stated := map[string]ir.Constraints{
		"a": {Pattern: "^a", MultipleOf: new(ir.DecimalLiteral("2"))},
		"b": {Pattern: "^b", PatternMessage: "starts with b", MultipleOf: new(ir.DecimalLiteral("2.0")), MinLength: new(int64(1))},
		"c": {Pattern: "^a", PatternMessage: "starts with a", MultipleOf: new(ir.DecimalLiteral("4"))},
	}
	head := func(modulus, pattern, message string) *ir.Constraints {
		return &ir.Constraints{MinLength: new(int64(1)), MultipleOf: new(ir.DecimalLiteral(modulus)), Pattern: pattern, PatternMessage: message}
	}
	modulus := func(value string) *ir.Constraints { return &ir.Constraints{MultipleOf: new(ir.DecimalLiteral(value))} }
	pattern := func(text, message string) *ir.Constraints {
		return &ir.Constraints{Pattern: text, PatternMessage: message}
	}
	tests := []struct {
		order string
		want  []*ir.Constraints
	}{
		{"abc", []*ir.Constraints{head("2", "^a", "starts with a"), pattern("^b", "starts with b"), modulus("4")}},
		{"acb", []*ir.Constraints{head("2", "^a", "starts with a"), modulus("4"), pattern("^b", "starts with b")}},
		{"bac", []*ir.Constraints{head("2.0", "^b", "starts with b"), pattern("^a", "starts with a"), modulus("4")}},
		{"bca", []*ir.Constraints{head("2.0", "^b", "starts with b"), modulus("4"), pattern("^a", "starts with a")}},
		{"cab", []*ir.Constraints{head("4", "^a", "starts with a"), modulus("2"), pattern("^b", "starts with b")}},
		{"cba", []*ir.Constraints{head("4", "^a", "starts with a"), modulus("2.0"), pattern("^b", "starts with b")}},
	}
	for _, tc := range tests {
		t.Run(tc.order, func(t *testing.T) {
			t.Parallel()
			doc := irtest.DocOf(&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
			base := ir.TypeID("type/string")
			for _, name := range slices.Backward(strings.Split(tc.order, "")) {
				declared := irtest.ScalarOf(ir.TypeID("type/"+name), base)
				declared.Constraints = new(stated[name])
				doc.Types[declared.ID] = declared
				base = declared.ID
			}

			built, diags := plan.Build(doc, irfacts.New(doc), plan.Policy{})

			assert.Empty(t, diags)
			got := scalarChain(t, built, base).Constraints
			assert.Empty(t, cmp.Diff(tc.want, got), "(-want +got)")
			var patterns []string
			var moduli []ir.Decimal
			for _, entry := range got {
				if entry.Pattern != "" {
					patterns = append(patterns, entry.Pattern)
				}
				if entry.MultipleOf != nil {
					value, err := entry.MultipleOf.Decimal()
					require.NoError(t, err)
					moduli = append(moduli, value)
				}
			}
			assert.ElementsMatch(t, []string{"^a", "^b"}, patterns, "every pattern once")
			require.Len(t, moduli, 2, "every modulus once")
			assert.NotEqual(t, moduli[0], moduli[1], "every modulus once")
		})
	}
}

// keywordValues sets each keyword of ir.Constraints to a lower and a higher
// value, by keyword, and nil for PatternMessage, which goes with its Pattern.
func keywordValues() map[ir.ConstraintKeyword][]ir.Constraints {
	return map[ir.ConstraintKeyword][]ir.Constraints{
		ir.ConstraintKeywordMin:            {{Min: new(ir.DecimalLiteral("2"))}, {Min: new(ir.DecimalLiteral("3"))}},
		ir.ConstraintKeywordExclusiveMin:   {{ExclusiveMin: new(ir.DecimalLiteral("2"))}, {ExclusiveMin: new(ir.DecimalLiteral("3"))}},
		ir.ConstraintKeywordMax:            {{Max: new(ir.DecimalLiteral("2"))}, {Max: new(ir.DecimalLiteral("3"))}},
		ir.ConstraintKeywordExclusiveMax:   {{ExclusiveMax: new(ir.DecimalLiteral("2"))}, {ExclusiveMax: new(ir.DecimalLiteral("3"))}},
		ir.ConstraintKeywordMultipleOf:     {{MultipleOf: new(ir.DecimalLiteral("2"))}, {MultipleOf: new(ir.DecimalLiteral("4"))}},
		ir.ConstraintKeywordPrecision:      {{Precision: new(int64(8))}, {Precision: new(int64(10))}},
		ir.ConstraintKeywordScale:          {{Scale: new(int64(2))}, {Scale: new(int64(3))}},
		ir.ConstraintKeywordMinLength:      {{MinLength: new(int64(2))}, {MinLength: new(int64(3))}},
		ir.ConstraintKeywordMaxLength:      {{MaxLength: new(int64(2))}, {MaxLength: new(int64(3))}},
		ir.ConstraintKeywordMinItems:       {{MinItems: new(int64(2))}, {MinItems: new(int64(3))}},
		ir.ConstraintKeywordMaxItems:       {{MaxItems: new(int64(2))}, {MaxItems: new(int64(3))}},
		ir.ConstraintKeywordMinProperties:  {{MinProperties: new(int64(2))}, {MinProperties: new(int64(3))}},
		ir.ConstraintKeywordMaxProperties:  {{MaxProperties: new(int64(2))}, {MaxProperties: new(int64(3))}},
		ir.ConstraintKeywordPattern:        {{Pattern: "^a"}, {Pattern: "^b"}},
		ir.ConstraintKeywordPatternMessage: nil,
	}
}

// TestBuild_IntersectsEachKeywordAsTheIRDoes plans a scalar over a base
// stating one keyword at two values, either way round, for every keyword
// ir.ConstraintKeywords yields, and holds the chain to ir.ConstraintIntersection:
// the one value it agrees on, or, where no one value states both, each value,
// the nearer first. Moduli are kept apart and compared for equality alone
// (docs/emitters/plan/types.md#a-scalars-chain), so each modulus is kept, and
// PatternMessage goes with its Pattern, as TestBuild_IntersectsAScalarChainsConstraints
// holds.
func TestBuild_IntersectsEachKeywordAsTheIRDoes(t *testing.T) {
	t.Parallel()
	values := keywordValues()
	for keyword := range ir.ConstraintKeywords() {
		pair, listed := values[keyword]
		require.True(t, listed, "%s has values to intersect", keyword)
		if pair == nil {
			continue
		}
		for _, order := range [][2]int{{0, 1}, {1, 0}} {
			near, far := pair[order[0]], pair[order[1]]
			intersection := ir.ConstraintIntersectionOf(&near).Intersect(ir.ConstraintIntersectionOf(&far))
			nearText, _ := near.KeywordText(keyword)
			farText, _ := far.KeywordText(keyword)
			want := []string{nearText, farText}
			if !slices.Contains(intersection.ConflictingKeywords(), keyword) && keyword != ir.ConstraintKeywordMultipleOf {
				agreed, _ := intersection.ConsistentConstraints().KeywordText(keyword)
				want = []string{agreed}
			}

			chain := scalarChain(t, build(t, chainOver(&near, &far), plan.Policy{}), "type/near")

			var got []string
			for _, entry := range chain.Constraints {
				if entry.SetsKeyword(keyword) {
					text, _ := entry.KeywordText(keyword)
					got = append(got, text)
				}
			}
			assert.Equal(t, want, got, "%s, %s over %s", keyword, nearText, farText)
		}
	}
}

// TestBuild_KeepsAPrecisionAndAScaleOfOneCountApart plans a scalar stating
// one of Precision and Scale over a base stating the other at the same count,
// either way round, and holds the chain to both: one keyword's value is never
// another's.
func TestBuild_KeepsAPrecisionAndAScaleOfOneCountApart(t *testing.T) {
	t.Parallel()
	precision, scale := ir.Constraints{Precision: new(int64(2))}, ir.Constraints{Scale: new(int64(2))}
	want := []*ir.Constraints{{Precision: new(int64(2)), Scale: new(int64(2))}}
	for _, pair := range [][2]ir.Constraints{{precision, scale}, {scale, precision}} {
		near, far := pair[0], pair[1]

		chain := scalarChain(t, build(t, chainOver(&near, &far), plan.Policy{}), "type/near")

		assert.Empty(t, cmp.Diff(want, chain.Constraints), "(-want +got)")
	}
}

// encodedChain builds the document of the scalar type/near over type/far
// over a list, each declaring the encoding given, and the list its own.
func encodedChain(near, far *ir.Encoding) *ir.Document {
	nearScalar := irtest.ScalarOf("type/near", "type/far")
	nearScalar.Encoding = near
	farScalar := irtest.ScalarOf("type/far", "type/list")
	farScalar.Encoding = far
	return irtest.DocOf(nearScalar, farScalar,
		&ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/string"}, Encoding: &ir.Encoding{Name: "packed"}},
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
}

// TestBuild_MergesAScalarChainsEncodings holds a chain's Encoding to those
// its scalars declare merged field by field, each field the nearest's to set
// it, and never to its root's: the document's own where one scalar declares
// one, and a struct of the plan's own where two do.
func TestBuild_MergesAScalarChainsEncodings(t *testing.T) {
	t.Parallel()
	text := &ir.TypeRef{Target: "type/string"}
	decoded := &ir.TypeRef{Target: "type/decoded"}
	own := &ir.Encoding{Name: "uuid"}
	based := &ir.Encoding{Name: "base64", WireType: text}
	tests := []struct {
		name      string
		near, far *ir.Encoding
		want      *ir.Encoding
		// stated is the document's encoding the chain holds, nil where it
		// holds one of the plan's own or none.
		stated *ir.Encoding
	}{
		{"the scalar's alone", own, nil, own, own},
		{"the base's alone", nil, based, based, based},
		{"none over a list's", nil, nil, nil, nil},
		{"a name over a name", own, based, &ir.Encoding{Name: "uuid", WireType: text}, nil},
		{"a media type over a name and a wire type", &ir.Encoding{MediaType: "image/png"}, based,
			&ir.Encoding{Name: "base64", WireType: text, MediaType: "image/png"}, nil},
		{"a wire type over a schema", &ir.Encoding{WireType: text}, &ir.Encoding{MediaType: "application/json", Schema: decoded},
			&ir.Encoding{WireType: text, MediaType: "application/json", Schema: decoded}, nil},
		{"every field at both", &ir.Encoding{Name: "a", WireType: text, MediaType: "text/a", Schema: decoded},
			&ir.Encoding{Name: "b", WireType: decoded, MediaType: "text/b", Schema: text},
			&ir.Encoding{Name: "a", WireType: text, MediaType: "text/a", Schema: decoded}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := scalarChain(t, build(t, encodedChain(tc.near, tc.far), plan.Policy{}), "type/near")

			assert.Equal(t, ir.TypeID("type/list"), got.Root)
			assert.Empty(t, cmp.Diff(tc.want, got.Encoding), "(-want +got)")
			if tc.stated != nil {
				assert.Same(t, tc.stated, got.Encoding, "the document's own")
			}
			if tc.near != nil && tc.far != nil {
				assert.NotSame(t, tc.near, got.Encoding)
				assert.NotSame(t, tc.far, got.Encoding)
			}
		})
	}
}

// TestBuild_OwnsOnlyTheEncodingsItMerges merges an encoding over one setting
// every field, and holds the merge to a struct of the plan's own, aliasing no
// field of the document and leaving it as it was.
func TestBuild_OwnsOnlyTheEncodingsItMerges(t *testing.T) {
	t.Parallel()
	var near, far ir.Encoding
	irtest.Fill(t, &near)
	irtest.Fill(t, &far)
	near.Name, near.Schema = "near", nil
	far.Name, far.MediaType = "far", "text/far"
	far.WireType.Target, far.Schema.Target = "type/far-wire", "type/far-schema"
	doc := encodedChain(&near, &far)
	before := irtest.MarshalJSON(t, doc)

	merged := scalarChain(t, build(t, doc, plan.Policy{}), "type/near").Encoding

	require.NotNil(t, merged)
	want := &ir.Encoding{Name: "near", WireType: near.WireType, MediaType: "text/far", Schema: far.Schema}
	assert.Empty(t, cmp.Diff(want, merged), "each field the nearest's to set it (-want +got)")
	for _, document := range []*ir.Encoding{&near, &far} {
		assert.NotSame(t, document, merged)
		assert.NotSame(t, document.WireType, merged.WireType)
		assert.NotSame(t, document.Schema, merged.Schema)
	}
	assert.Equal(t, before, irtest.MarshalJSON(t, doc))
}

// TestBuild_ReadsTwoScalarsSharingAStructAsOne plans x over y over z over a
// string, x and y sharing one Constraints and one Encoding, and holds the
// chains of x and y to that struct intersected with z's, of the plan's own: two
// scalars stating one struct are one statement, and z's is a second. Without
// z, the chain of x is the shared struct itself.
func TestBuild_ReadsTwoScalarsSharingAStructAsOne(t *testing.T) {
	t.Parallel()
	shared := &ir.Constraints{Pattern: "^a"}
	encoding := &ir.Encoding{Name: "base64"}
	x := irtest.ScalarOf("type/x", "type/y")
	y := irtest.ScalarOf("type/y", "type/z")
	x.Constraints, x.Encoding = shared, encoding
	y.Constraints, y.Encoding = shared, encoding
	z := irtest.ScalarOf("type/z", "type/string")
	z.Constraints, z.Encoding = &ir.Constraints{Pattern: "^b"}, &ir.Encoding{MediaType: "text/plain"}
	doc := irtest.DocOf(x, y, z, &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})

	built := build(t, doc, plan.Policy{})

	want := &plan.ScalarChain{
		Encoding:    &ir.Encoding{Name: "base64", MediaType: "text/plain"},
		Root:        "type/string",
		Constraints: []*ir.Constraints{{Pattern: "^a"}, {Pattern: "^b"}},
	}
	for _, id := range []ir.TypeID{"type/x", "type/y"} {
		chain := scalarChain(t, built, id)
		assert.Empty(t, cmp.Diff(want, chain), "the chain of %s (-want +got)", id)
		assert.NotSame(t, encoding, chain.Encoding, "the chain of %s", id)
		require.NotEmpty(t, chain.Constraints, "the chain of %s", id)
		assert.NotSame(t, shared, chain.Constraints[0], "the chain of %s", id)
	}

	y.Base = &ir.TypeRef{Target: "type/string"}
	delete(doc.Types, z.ID)
	alone := scalarChain(t, build(t, doc, plan.Policy{}), "type/x")
	assert.Same(t, encoding, alone.Encoding, "one struct is the document's own")
	require.Len(t, alone.Constraints, 1, "one struct is one entry")
	assert.Same(t, shared, alone.Constraints[0], "one struct is the document's own")
}

// TestBuild_PlansADecoratorScalarsChainBesideItsAlias holds the two walks of
// one decorator scalar apart: its Alias ends at the first type that is no
// decorator, a named scalar, and its Scalar at the first that is no scalar.
func TestBuild_PlansADecoratorScalarsChainBesideItsAlias(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(
		decorator("type/note", "type/named"),
		irtest.ScalarOf("type/named", "type/string"),
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
	)

	got := build(t, doc, plan.Policy{}).Types["type/note"]

	assert.Equal(t, ir.TypeID("type/named"), got.Alias)
	assert.Empty(t, cmp.Diff(&plan.ScalarChain{Root: "type/string"}, got.Scalar), "(-want +got)")
}
