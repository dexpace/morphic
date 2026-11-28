// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/jsontext"
	"reflect"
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

// codeScalarBoundUnjoined is the finding a MultipleOf or Pattern the plan
// cannot join draws.
const codeScalarBoundUnjoined = "emitters/plan/scalar-bound-unjoined"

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
	assert.Empty(t, cmp.Diff(want, scalarChains(built)))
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

// TestBuild_MergesAScalarChainsConstraints joins the constraints of a scalar
// and its base, each bound tighter on one side, and holds the join to keeping
// the tighter by ir.Decimal, the nearer's text on a tie, and passing over a
// bound that does not parse, finding nothing to report.
func TestBuild_MergesAScalarChainsConstraints(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		near, far ir.Constraints
		want      ir.Constraints
	}{
		{"a floor tighter at the scalar", ir.Constraints{Min: new(ir.BigVal("5"))},
			ir.Constraints{Min: new(ir.BigVal("3"))}, ir.Constraints{Min: new(ir.BigVal("5"))}},
		{"a floor tighter at the base", ir.Constraints{Min: new(ir.BigVal("3"))},
			ir.Constraints{Min: new(ir.BigVal("5"))}, ir.Constraints{Min: new(ir.BigVal("5"))}},
		{"an exclusive floor tighter at the scalar", ir.Constraints{ExclusiveMin: new(ir.BigVal("5"))},
			ir.Constraints{ExclusiveMin: new(ir.BigVal("3"))}, ir.Constraints{ExclusiveMin: new(ir.BigVal("5"))}},
		{"an exclusive floor tighter at the base", ir.Constraints{ExclusiveMin: new(ir.BigVal("3"))},
			ir.Constraints{ExclusiveMin: new(ir.BigVal("5"))}, ir.Constraints{ExclusiveMin: new(ir.BigVal("5"))}},
		{"a ceiling tighter at the scalar", ir.Constraints{Max: new(ir.BigVal("3"))},
			ir.Constraints{Max: new(ir.BigVal("5"))}, ir.Constraints{Max: new(ir.BigVal("3"))}},
		{"a ceiling tighter at the base", ir.Constraints{Max: new(ir.BigVal("5"))},
			ir.Constraints{Max: new(ir.BigVal("3"))}, ir.Constraints{Max: new(ir.BigVal("3"))}},
		{"an exclusive ceiling tighter at the scalar", ir.Constraints{ExclusiveMax: new(ir.BigVal("3"))},
			ir.Constraints{ExclusiveMax: new(ir.BigVal("5"))}, ir.Constraints{ExclusiveMax: new(ir.BigVal("3"))}},
		{"an exclusive ceiling tighter at the base", ir.Constraints{ExclusiveMax: new(ir.BigVal("5"))},
			ir.Constraints{ExclusiveMax: new(ir.BigVal("3"))}, ir.Constraints{ExclusiveMax: new(ir.BigVal("3"))}},
		{"an inclusive and an exclusive floor from two levels", ir.Constraints{Min: new(ir.BigVal("1"))},
			ir.Constraints{ExclusiveMin: new(ir.BigVal("0"))},
			ir.Constraints{Min: new(ir.BigVal("1")), ExclusiveMin: new(ir.BigVal("0"))}},
		{"nine against ten", ir.Constraints{Min: new(ir.BigVal("9"))},
			ir.Constraints{Min: new(ir.BigVal("10"))}, ir.Constraints{Min: new(ir.BigVal("10"))}},
		{"two negative fractions", ir.Constraints{Min: new(ir.BigVal("-0.5"))},
			ir.Constraints{Min: new(ir.BigVal("-0.25"))}, ir.Constraints{Min: new(ir.BigVal("-0.25"))}},
		{"two values past a float's range", ir.Constraints{Min: new(ir.BigVal("1e1000001"))},
			ir.Constraints{Min: new(ir.BigVal("2e1000001"))}, ir.Constraints{Min: new(ir.BigVal("2e1000001"))}},
		{"two values a float holds as one", ir.Constraints{Max: new(ir.BigVal("0.10000000000000000000001"))},
			ir.Constraints{Max: new(ir.BigVal("0.1"))}, ir.Constraints{Max: new(ir.BigVal("0.1"))}},
		{"a tie written two ways", ir.Constraints{Min: new(ir.BigVal("1.0")), Max: new(ir.BigVal("2"))},
			ir.Constraints{Min: new(ir.BigVal("1")), Max: new(ir.BigVal("2.0"))},
			ir.Constraints{Min: new(ir.BigVal("1.0")), Max: new(ir.BigVal("2"))}},
		{"a floor at the scalar that does not parse", ir.Constraints{Min: new(ir.BigVal("five"))},
			ir.Constraints{Min: new(ir.BigVal("3"))}, ir.Constraints{Min: new(ir.BigVal("3"))}},
		{"a ceiling at the scalar that does not parse", ir.Constraints{Max: new(ir.BigVal("five"))},
			ir.Constraints{Max: new(ir.BigVal("3"))}, ir.Constraints{Max: new(ir.BigVal("3"))}},
		{"a floor at the scalar that does not parse over a negative one", ir.Constraints{Min: new(ir.BigVal("five"))},
			ir.Constraints{Min: new(ir.BigVal("-3"))}, ir.Constraints{Min: new(ir.BigVal("-3"))}},
		{"a bound at the base that does not parse", ir.Constraints{Max: new(ir.BigVal("3"))},
			ir.Constraints{Max: new(ir.BigVal("five"))}, ir.Constraints{Max: new(ir.BigVal("3"))}},
		{"bounds at both that do not parse", ir.Constraints{Min: new(ir.BigVal("five"))},
			ir.Constraints{Min: new(ir.BigVal("six"))}, ir.Constraints{Min: new(ir.BigVal("five"))}},
		{"counts tighter at the scalar", ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)), Precision: new(int64(8)), Scale: new(int64(2)),
		}, ir.Constraints{
			MinLength: new(int64(2)), MaxLength: new(int64(9)), MinItems: new(int64(2)), MaxItems: new(int64(9)),
			MinProperties: new(int64(2)), MaxProperties: new(int64(9)), Precision: new(int64(9)), Scale: new(int64(3)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)), Precision: new(int64(8)), Scale: new(int64(2)),
		}},
		{"counts tighter at the base", ir.Constraints{
			MinLength: new(int64(2)), MaxLength: new(int64(9)), MinItems: new(int64(2)), MaxItems: new(int64(9)),
			MinProperties: new(int64(2)), MaxProperties: new(int64(9)), Precision: new(int64(9)), Scale: new(int64(3)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)), Precision: new(int64(8)), Scale: new(int64(2)),
		}, ir.Constraints{
			MinLength: new(int64(4)), MaxLength: new(int64(8)), MinItems: new(int64(4)), MaxItems: new(int64(8)),
			MinProperties: new(int64(4)), MaxProperties: new(int64(8)), Precision: new(int64(8)), Scale: new(int64(2)),
		}},
		{"a count at one level only", ir.Constraints{MinLength: new(int64(1))}, ir.Constraints{MaxLength: new(int64(5))},
			ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(5))}},
		{"unique items at the base only", ir.Constraints{MinItems: new(int64(1))}, ir.Constraints{UniqueItems: true},
			ir.Constraints{MinItems: new(int64(1)), UniqueItems: true}},
		{"one modulus written two ways", ir.Constraints{MultipleOf: new(ir.BigVal("2"))},
			ir.Constraints{MultipleOf: new(ir.BigVal("2.0"))}, ir.Constraints{MultipleOf: new(ir.BigVal("2"))}},
		{"a modulus at the scalar only", ir.Constraints{MultipleOf: new(ir.BigVal("3"))},
			ir.Constraints{Min: new(ir.BigVal("0"))},
			ir.Constraints{Min: new(ir.BigVal("0")), MultipleOf: new(ir.BigVal("3"))}},
		{"a modulus at the base only", ir.Constraints{Min: new(ir.BigVal("0"))},
			ir.Constraints{MultipleOf: new(ir.BigVal("3"))},
			ir.Constraints{Min: new(ir.BigVal("0")), MultipleOf: new(ir.BigVal("3"))}},
		{"a modulus at the scalar that does not parse", ir.Constraints{MultipleOf: new(ir.BigVal("two"))},
			ir.Constraints{MultipleOf: new(ir.BigVal("3"))}, ir.Constraints{MultipleOf: new(ir.BigVal("3"))}},
		{"a modulus at the base that does not parse", ir.Constraints{MultipleOf: new(ir.BigVal("3"))},
			ir.Constraints{MultipleOf: new(ir.BigVal("two"))}, ir.Constraints{MultipleOf: new(ir.BigVal("3"))}},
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			near, far := tt.near, tt.far
			doc := chainOver(&near, &far)

			built := build(t, doc, plan.Policy{})

			got := scalarChain(t, built, "type/near")
			assert.Empty(t, cmp.Diff(&plan.ScalarChain{Constraints: &tt.want, Root: "type/string"}, got))
			assert.Same(t, &far, scalarChain(t, built, "type/far").Constraints, "the base states its constraints alone")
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

// TestBuild_OwnsOnlyTheConstraintsItMerges holds where a chain's constraints
// live: the document's own where one scalar states them, at either level, and
// a struct of the plan's own, aliasing no field of the document and leaving
// it as it was, where two do.
func TestBuild_OwnsOnlyTheConstraintsItMerges(t *testing.T) {
	t.Parallel()
	stated := &ir.Constraints{MinLength: new(int64(1))}

	atScalar := build(t, chainOver(stated, nil), plan.Policy{})
	assert.Same(t, stated, scalarChain(t, atScalar, "type/near").Constraints, "the scalar's own")
	atBase := build(t, chainOver(nil, stated), plan.Policy{})
	assert.Same(t, stated, scalarChain(t, atBase, "type/near").Constraints, "the base's own")
	assert.Nil(t, scalarChain(t, build(t, chainOver(nil, nil), plan.Policy{}), "type/near").Constraints,
		"no scalar states any")

	var near, far ir.Constraints
	irtest.Fill(t, &near)
	irtest.Fill(t, &far)
	doc := chainOver(&near, &far)
	before := irtest.Encoded(t, doc)

	merged := scalarChain(t, build(t, doc, plan.Policy{}), "type/near").Constraints

	require.NotNil(t, merged)
	assert.NotSame(t, &near, merged)
	assert.NotSame(t, &far, merged)
	documents := map[uintptr]string{}
	for name, address := range pointerFields(&near) {
		documents[address] = "the scalar's " + name
	}
	for name, address := range pointerFields(&far) {
		documents[address] = "the base's " + name
	}
	fields := pointerFields(merged)
	assert.Len(t, fields, len(pointerFields(&near)), "every pointer field both set is set")
	for name, address := range fields {
		assert.NotContains(t, documents, address, "the merged %s points at a document field", name)
	}
	assert.Equal(t, before, irtest.Encoded(t, doc))
}

// unjoined is a finding the plan draws at the scalar at: it keeps that
// scalar's keyword and drops the value further on.
type unjoined struct {
	at                     ir.TypeID
	keyword, kept, dropped string
}

// TestBuild_ReportsAScalarBoundItCannotJoin plans chains whose MultipleOf or
// Pattern differ along them, each finding drawn once, at the scalar that
// drops a value, in type-ID order.
func TestBuild_ReportsAScalarBoundItCannotJoin(t *testing.T) {
	t.Parallel()
	scalar := func(id, base ir.TypeID, constraints *ir.Constraints) *ir.Scalar {
		declared := irtest.ScalarOf(id, base)
		declared.Constraints = constraints
		declared.Provenance = ir.Provenance{
			Source: 1, Pointer: jsontext.Pointer("/components/schemas/" + strings.TrimPrefix(string(id), "type/")),
		}
		return declared
	}
	tests := []struct {
		name      string
		scalars   []*ir.Scalar
		want      map[ir.TypeID]*ir.Constraints
		wantFound []unjoined
	}{
		{
			"two patterns",
			[]*ir.Scalar{
				scalar("type/a", "type/b", &ir.Constraints{Pattern: "^a", PatternMessage: "starts with a"}),
				scalar("type/b", "type/string", &ir.Constraints{Pattern: "^b", PatternMessage: "starts with b"}),
			},
			map[ir.TypeID]*ir.Constraints{"type/a": {Pattern: "^a", PatternMessage: "starts with a"}},
			[]unjoined{{"type/a", "pattern", "^a", "^b"}},
		},
		{
			"two moduli",
			[]*ir.Scalar{
				scalar("type/a", "type/b", &ir.Constraints{MultipleOf: new(ir.BigVal("2"))}),
				scalar("type/b", "type/string", &ir.Constraints{MultipleOf: new(ir.BigVal("3"))}),
			},
			map[ir.TypeID]*ir.Constraints{"type/a": {MultipleOf: new(ir.BigVal("2"))}},
			[]unjoined{{"type/a", "multipleOf", "2", "3"}},
		},
		{
			"one pattern and one modulus at both",
			[]*ir.Scalar{
				scalar("type/a", "type/b", &ir.Constraints{Pattern: "^a", MultipleOf: new(ir.BigVal("2"))}),
				scalar("type/b", "type/string", &ir.Constraints{Pattern: "^a", MultipleOf: new(ir.BigVal("2.00"))}),
			},
			map[ir.TypeID]*ir.Constraints{"type/a": {Pattern: "^a", MultipleOf: new(ir.BigVal("2"))}},
			nil,
		},
		{
			"a conflict past the head of three",
			[]*ir.Scalar{
				scalar("type/a", "type/b", &ir.Constraints{MinLength: new(int64(1))}),
				scalar("type/b", "type/c", &ir.Constraints{Pattern: "^b"}),
				scalar("type/c", "type/string", &ir.Constraints{Pattern: "^c"}),
			},
			map[ir.TypeID]*ir.Constraints{
				"type/a": {MinLength: new(int64(1)), Pattern: "^b"},
				"type/b": {Pattern: "^b"},
			},
			[]unjoined{{"type/b", "pattern", "^b", "^c"}},
		},
		{
			"a conflict at each of three",
			[]*ir.Scalar{
				scalar("type/c", "type/b", &ir.Constraints{Pattern: "^c"}),
				scalar("type/b", "type/a", &ir.Constraints{Pattern: "^b"}),
				scalar("type/a", "type/string", &ir.Constraints{Pattern: "^a"}),
			},
			map[ir.TypeID]*ir.Constraints{"type/c": {Pattern: "^c"}, "type/b": {Pattern: "^b"}},
			[]unjoined{{"type/b", "pattern", "^b", "^a"}, {"type/c", "pattern", "^c", "^b"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := irtest.DocOf(&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
			for _, declared := range tt.scalars {
				doc.Types[declared.ID] = declared
			}

			built, diags := plan.Build(doc, irfacts.New(doc), plan.Policy{})

			for id, want := range tt.want {
				assert.Empty(t, cmp.Diff(want, scalarChain(t, built, id).Constraints), "the constraints of %s", id)
			}
			require.Len(t, diags, len(tt.wantFound))
			for i, diag := range diags {
				found := tt.wantFound[i]
				declared, ok := doc.Types[found.at].(*ir.Scalar)
				require.True(t, ok)
				assert.Equal(t, codeScalarBoundUnjoined, diag.Code)
				assert.Equal(t, ir.SeverityWarning, diag.Severity)
				assert.Equal(t, declared.Provenance, diag.Provenance, "finding %d is at %s", i, found.at)
				assert.Contains(t, diag.Message, "the scalar "+string(found.at)+" states the "+found.keyword+
					` "`+found.kept+`"`)
				assert.Contains(t, diag.Message, `drops "`+found.dropped+`"`)
			}
		})
	}
}

// TestBuild_TakesTheEncodingNearestAScalar holds a chain's Encoding to the
// first a scalar on it declares, from the scalar itself, and never to its
// root's.
func TestBuild_TakesTheEncodingNearestAScalar(t *testing.T) {
	t.Parallel()
	own := &ir.Encoding{Name: "uuid"}
	based := &ir.Encoding{Name: "base64"}
	packed := &ir.Encoding{Name: "packed"}
	tests := []struct {
		name      string
		near, far *ir.Encoding
		want      *ir.Encoding
	}{
		{"the scalar's over its base's", own, based, own},
		{"the base's under none", nil, based, based},
		{"none over a list's", nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			nearScalar := irtest.ScalarOf("type/near", "type/far")
			nearScalar.Encoding = tt.near
			farScalar := irtest.ScalarOf("type/far", "type/list")
			farScalar.Encoding = tt.far
			doc := irtest.DocOf(nearScalar, farScalar,
				&ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/string"}, Encoding: packed},
				&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})

			got := scalarChain(t, build(t, doc, plan.Policy{}), "type/near")

			assert.Equal(t, ir.TypeID("type/list"), got.Root)
			assert.Same(t, tt.want, got.Encoding)
		})
	}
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
	assert.Empty(t, cmp.Diff(&plan.ScalarChain{Root: "type/string"}, got.Scalar))
}
