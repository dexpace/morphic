// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// numericValue is a number-kinded ir.Value carrying the literal as written.
func numericValue(literal string) ir.Value {
	return ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral(literal)}
}

// decimalLiteralCarriers builds one document per field in the IR that carries a
// ir.DecimalLiteral, each holding literal at that field and nothing else out of place.
// The issue's own warning is that a check can be written and still not reach a
// carrier, so each is planted and asserted separately rather than all at once.
func decimalLiteralCarriers(literal string) map[string]*ir.Document {
	prov := ir.Provenance{Source: ir.NoSource}
	scalar := func(constraints *ir.Constraints) *ir.Document {
		return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/S": &ir.Scalar{
			ID:          "type/x/S",
			Name:        named("s"),
			Provenance:  prov,
			Constraints: constraints,
		}}}
	}
	valued := func(value ir.Value) *ir.Document {
		return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/L": &ir.Literal{
			ID:         "type/x/L",
			Name:       named("l"),
			Provenance: prov,
			Value:      value,
		}}}
	}
	property := func(property ir.Property) *ir.Document {
		return &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/M": &ir.Model{
			ID:         "type/x/M",
			Name:       named("m"),
			Provenance: prov,
			Properties: []ir.Property{property},
		}}}
	}
	irProperty := ir.Property{ID: "property/x/M/f", Name: named("f"), Provenance: prov}
	irProperty.Type = ir.TypeRef{Target: "type/x/M"}

	withDefault, withBound := irProperty, irProperty
	def := numericValue(literal)
	withDefault.Default = &def
	withBound.Constraints = &ir.Constraints{Max: new(ir.DecimalLiteral(literal))}

	return map[string]*ir.Document{
		"document.Types[type/x/S].Constraints.Min":               scalar(&ir.Constraints{Min: new(ir.DecimalLiteral(literal))}),
		"document.Types[type/x/S].Constraints.Max":               scalar(&ir.Constraints{Max: new(ir.DecimalLiteral(literal))}),
		"document.Types[type/x/S].Constraints.MultipleOf":        scalar(&ir.Constraints{MultipleOf: new(ir.DecimalLiteral(literal))}),
		"document.Types[type/x/L].Value.Number":                  valued(numericValue(literal)),
		"document.Types[type/x/M].Properties[0].Default.Number":  property(withDefault),
		"document.Types[type/x/M].Properties[0].Constraints.Max": property(withBound),
	}
}

// assertDecimalLiteralCode plants literal at every ir.DecimalLiteral carrier in turn and asserts
// each document yields exactly the one violation, at that carrier's path.
func assertDecimalLiteralCode(t *testing.T, literal, code string) {
	t.Helper()
	for path, doc := range decimalLiteralCarriers(literal) {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			got := verifyDeclared(doc)
			require.Len(t, got, 1, "the document is sound apart from the literal")
			assert.Equal(t, code, got[0].Code)
			assert.Equal(t, path, got[0].Path)
			assert.Contains(t, got[0].Message, literal)
		})
	}
}

// TestVerify_NonNumericDecimalLiteralIsAViolation drives the half ir.NewDecimalLiteral rejects
// outright. ir.DecimalLiteral is a defined string type with no UnmarshalJSONFrom, so
// every one of these reaches a document either by conversion or by a JSON
// decode that meets no constructor.
func TestVerify_NonNumericDecimalLiteralIsAViolation(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"abc", "1.2.3", "0x1f", "NaN", "1e", "1 ; DROP TABLE"} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			assertDecimalLiteralCode(t, literal, "ir/decimal-literal-not-numeric")
		})
	}
}

// TestVerify_OutOfRangeDecimalLiteralIsAViolation drives the third refusal: a literal
// that is a well-formed decimal whose leading digit carries a power of ten past
// what a DecimalLiteral holds. It is reported under a code of its own, since calling it
// "not a decimal literal" would be false of text that is one.
func TestVerify_OutOfRangeDecimalLiteralIsAViolation(t *testing.T) {
	t.Parallel()
	assertDecimalLiteralCode(t, "1e1000000000000000000", "ir/decimal-literal-out-of-range")
}

// TestVerify_NonCanonicalDecimalLiteralIsAViolation drives the half ir.NewDecimalLiteral
// accepts and rewrites. Each of these is a number, and none of them is one JSON
// admits, so a consumer splicing the text into JSON or into generated source
// emits something that will not parse.
func TestVerify_NonCanonicalDecimalLiteralIsAViolation(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"+5", "007", ".5", "5.", "00.5"} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			assertDecimalLiteralCode(t, literal, "ir/decimal-literal-not-canonical")
		})
	}
}

// TestVerify_CanonicalDecimalLiteralIsClean is the report-nothing half: a check that
// cannot stay quiet reports every document that carries a number. The values
// span what DecimalLiteral exists to carry — a magnitude and a precision no float64
// holds, an exponent, and a signed zero — so the rule cannot be passing them by
// narrowing what a number is.
func TestVerify_CanonicalDecimalLiteralIsClean(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{
		"1", "-0", "0.5", "1e10", "1E-30", "9007199254740993",
		"123456789012345678901234567890.123456789",
		// Past a binary float's range and at the edge of a DecimalLiteral's own.
		"1e2000000000", "1e999999999999999999",
	} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			for path, doc := range decimalLiteralCarriers(literal) {
				assert.Empty(t, verifyDeclared(doc), "%s", path)
			}
		})
	}
}

// TestVerify_UnusedNumberIsNotABound pins the one distinction the walk has to
// draw. Value.Number is not a pointer and is the zero string on every Value
// that is not a number — most of the values a document holds — so an empty one
// there says the field is unused. A bound is carried by pointer and is present
// because something set it, so an empty one there is a bound that constrains
// nothing.
func TestVerify_UnusedNumberIsNotABound(t *testing.T) {
	t.Parallel()
	prov := ir.Provenance{Source: ir.NoSource}
	unused := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/L": &ir.Literal{
		ID:         "type/x/L",
		Name:       named("l"),
		Provenance: prov,
		Value:      ir.Value{Kind: ir.ValueString, String: "not a number"},
	}}}
	assert.Empty(t, verifyDeclared(unused), "a non-numeric Value carries no literal to check")

	empty := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/S": &ir.Scalar{
		ID:          "type/x/S",
		Name:        named("s"),
		Provenance:  prov,
		Constraints: &ir.Constraints{Min: new(ir.DecimalLiteral(""))},
	}}}
	got := verifyDeclared(empty)
	require.Len(t, got, 1)
	assert.Equal(t, "ir/decimal-literal-not-numeric", got[0].Code)
	assert.Equal(t, "document.Types[type/x/S].Constraints.Min", got[0].Path)
}

// TestVerify_AbsentBoundIsClean holds the other side of that distinction: a nil
// bound is the ordinary case — most constraints set none — and reading one as a
// literal would report every document in the corpus.
func TestVerify_AbsentBoundIsClean(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{IRVersion: ir.IRVersion, Types: ir.TypeRegistry{"type/x/S": &ir.Scalar{
		ID:          "type/x/S",
		Name:        named("s"),
		Provenance:  ir.Provenance{Source: ir.NoSource},
		Constraints: &ir.Constraints{Pattern: "^[a-z]+$"},
	}}}
	assert.Empty(t, verifyDeclared(doc))
}
