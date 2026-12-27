// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// boundViolations returns the violations of ir/constraint-type-mismatch in doc.
func boundViolations(doc *ir.Document) []irverify.Violation {
	var found []irverify.Violation
	for _, violation := range irverify.Verify(doc) {
		if violation.Code == "ir/constraint-type-mismatch" {
			found = append(found, violation)
		}
	}
	return found
}

// TestVerify_AScalarOrUnionHoldingAnyBoundIsNotChecked holds that the check
// stops at structural nodes: a scalar's bounds turn on its encoding and a
// union's on its variants, so the compiler's placement holds those and the
// verifier draws no violation for them.
func TestVerify_AScalarOrUnionHoldingAnyBoundIsNotChecked(t *testing.T) {
	t.Parallel()
	count, lower := new(int64(1)), ir.DecimalLiteral("1")
	base := ir.TypeRef{Target: "type/x/Leaf"}
	doc := stamped(closedDoc(
		&ir.Scalar{ID: "type/x/S", Base: &base, Constraints: &ir.Constraints{MinLength: count, Min: &lower, MinProperties: count}},
		&ir.Union{ID: "type/x/U", Variants: []ir.Variant{{Type: base}}, Constraints: &ir.Constraints{MinLength: count, Min: &lower}},
	))
	assert.Empty(t, boundViolations(doc))
}

// TestVerify_ABoundOnANodeWhoseKindCannotTakeItIsAViolation holds that a model
// holding a string bound, a list holding a property count, a map holding a
// numeric bound, a tuple holding a pattern and an enum of strings holding a
// numeric bound or an item count each draw one violation at the node, and that
// the bounds each of those kinds takes draw none.
func TestVerify_ABoundOnANodeWhoseKindCannotTakeItIsAViolation(t *testing.T) {
	t.Parallel()
	count, lower := new(int64(1)), ir.DecimalLiteral("1")
	stringType := ir.TypeRef{Target: "type/x/Leaf"}
	for _, tc := range []struct {
		name    string
		typeDef ir.TypeDef
		bad     bool
	}{
		{"a model's string bound", &ir.Model{Constraints: &ir.Constraints{MinLength: count}}, true},
		{"a model's pattern", &ir.Model{Constraints: &ir.Constraints{Pattern: "a"}}, true},
		{"a model's item count", &ir.Model{Constraints: &ir.Constraints{MaxItems: count}}, true},
		{"a model's property counts", &ir.Model{Constraints: &ir.Constraints{MinProperties: count, MaxProperties: count}}, false},
		{"a list's property count", &ir.List{ElementType: stringType, Constraints: &ir.Constraints{MinProperties: count}}, true},
		{"a list's string bound", &ir.List{ElementType: stringType, Constraints: &ir.Constraints{MaxLength: count}}, true},
		{"a list's item bounds", &ir.List{ElementType: stringType, Constraints: &ir.Constraints{
			MinItems: count, MaxItems: count, UniqueItems: true,
		}}, false},
		{"a map's numeric bound", &ir.Map{Value: stringType, Constraints: &ir.Constraints{Min: &lower}}, true},
		{"a map's item count", &ir.Map{Value: stringType, Constraints: &ir.Constraints{MinItems: count}}, true},
		{"a map's property counts", &ir.Map{Value: stringType, Constraints: &ir.Constraints{MinProperties: count, MaxProperties: count}}, false},
		{"a tuple's pattern", &ir.Tuple{ElementTypes: []ir.TypeRef{stringType}, Constraints: &ir.Constraints{Pattern: "a"}}, true},
		{"a tuple's item bounds", &ir.Tuple{ElementTypes: []ir.TypeRef{stringType}, Constraints: &ir.Constraints{
			MinItems: count, MaxItems: count, UniqueItems: true,
		}}, false},
		{"a string enum's numeric bound", &ir.Enum{ValueType: ir.PrimitiveString, Constraints: &ir.Constraints{Max: &lower}}, true},
		{"a string enum's item count", &ir.Enum{ValueType: ir.PrimitiveString, Constraints: &ir.Constraints{MaxItems: count}}, true},
		{"a string enum's text bounds", &ir.Enum{ValueType: ir.PrimitiveString, Constraints: &ir.Constraints{
			MinLength: count, MaxLength: count, Pattern: "a",
		}}, false},
		{"an integer enum's text bound", &ir.Enum{ValueType: ir.PrimitiveInt64, Constraints: &ir.Constraints{MaxLength: count}}, true},
		{"an integer enum's numeric bounds", &ir.Enum{ValueType: ir.PrimitiveInt64, Constraints: &ir.Constraints{
			Min: &lower, Max: &lower, MultipleOf: &lower,
		}}, false},
		{"a boolean enum's empty bounds", &ir.Enum{ValueType: ir.PrimitiveBool, Constraints: &ir.Constraints{}}, false},
		{"a bytes enum's length bounds", &ir.Enum{ValueType: ir.PrimitiveBytes, Constraints: &ir.Constraints{
			MinLength: count, MaxLength: count,
		}}, false},
		{"a bytes enum's numeric bound", &ir.Enum{ValueType: ir.PrimitiveBytes, Constraints: &ir.Constraints{Min: &lower}}, true},
		{"an any enum's text and numeric bounds", &ir.Enum{ValueType: ir.PrimitiveAny, Constraints: &ir.Constraints{
			MinLength: count, MaxLength: count, Pattern: "a", Min: &lower, Max: &lower, MultipleOf: &lower,
		}}, false},
		{"an any enum's item count", &ir.Enum{ValueType: ir.PrimitiveAny, Constraints: &ir.Constraints{MinItems: count}}, true},
		{"an any enum's unique items", &ir.Enum{ValueType: ir.PrimitiveAny, Constraints: &ir.Constraints{UniqueItems: true}}, true},
		{"an any enum's property count", &ir.Enum{ValueType: ir.PrimitiveAny, Constraints: &ir.Constraints{MaxProperties: count}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			typeDef := tc.typeDef
			typeDef.Common().ID = "type/x/N"
			got := boundViolations(stamped(closedDoc(typeDef)))
			if !tc.bad {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Path, "type/x/N", "the violation is at the node")
		})
	}
}

// TestVerify_FormattedTextAndBoolEnumsRejectTextBounds holds that bool and the
// seven formatted text primitives admit no text bounds on an Enum, because
// length and pattern restrict wire text rather than their logical values.
func TestVerify_FormattedTextAndBoolEnumsRejectTextBounds(t *testing.T) {
	t.Parallel()
	limit := new(int64(10))
	valueTypes := []ir.PrimitiveKind{
		ir.PrimitiveBool,
		ir.PrimitiveDate,
		ir.PrimitiveTime,
		ir.PrimitiveDatetime,
		ir.PrimitiveDatetimeOffset,
		ir.PrimitiveDuration,
		ir.PrimitiveURL,
		ir.PrimitiveUUID,
	}
	bounds := []struct {
		name        string
		constraints *ir.Constraints
	}{
		{"maxLength", &ir.Constraints{MaxLength: limit}},
		{"pattern", &ir.Constraints{Pattern: "^[a-z]+$"}},
	}
	for _, valueType := range valueTypes {
		for _, bound := range bounds {
			t.Run(string(valueType)+"/"+bound.name, func(t *testing.T) {
				t.Parallel()
				enum := &ir.Enum{ID: "type/x/E", ValueType: valueType, Constraints: bound.constraints}
				got := boundViolations(stamped(closedDoc(enum)))
				require.Len(t, got, 1)
				assert.Equal(t, "types[type/x/E].Constraints", got[0].Path)
			})
		}
	}
}
