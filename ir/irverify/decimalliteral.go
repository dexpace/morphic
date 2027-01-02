// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"errors"
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var (
	decimalLiteralType    = reflect.TypeFor[ir.DecimalLiteral]()
	decimalLiteralPtrType = reflect.TypeFor[*ir.DecimalLiteral]()
	decimalLiteralFilter  = ir.WalkFilter{Types: []reflect.Type{decimalLiteralPtrType, decimalLiteralType}}
)

// checkDecimalLiterals asserts every numeric literal reads back as a JSON number, in
// the canonical form ir.NewDecimalLiteral produces.
//
// ir.DecimalLiteral is a defined string type, so ir.DecimalLiteral(raw) skips ir.NewDecimalLiteral, and
// a decoded document never meets the constructor (GitHub #282). A round trip
// cannot catch it: a string is carried faithfully.
//
// The three codes name different repairs: a value the constructor rejects is not
// a number; one it refuses for its magnitude is past what a DecimalLiteral holds; one it
// rewrites is spelled a way JSON does not admit. The walk reaches the literals,
// so a new numeric field is covered at once.
func checkDecimalLiterals(*ir.Document) walkCheck {
	var vs []Violation
	return walkCheck{
		filter: &decimalLiteralFilter,
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			switch value.Type() {
			case decimalLiteralPtrType:
				// A bound carried by pointer is present because something set it,
				// so an empty literal there is a defect rather than an absence.
				// Reading it here rather than descending is what tells the two
				// apart.
				if !value.IsNil() {
					vs = appendDecimalLiteral(vs, value.Elem().String(), at)
				}
				return false
			case decimalLiteralType:
				// Value.Number is not a pointer and is the zero string on every
				// Value that is not a number — most of the values a document
				// holds — so an empty one here says the field is unused, not
				// that it is broken. That reading holds only beside a
				// non-number Value: an empty Number on one whose Kind is number
				// is checkValues' to report (ir/value-missing-payload), not this
				// check's.
				if literal := value.String(); literal != "" {
					vs = appendDecimalLiteral(vs, literal, at)
				}
				return false
			default:
				return true
			}
		},
		report: reporting(&vs),
	}
}

// appendDecimalLiteral reports the three ways one literal can break ir.DecimalLiteral's contract.
// The literal is quoted because the values worth reporting are the ones that do
// not look like numbers, the empty string among them.
func appendDecimalLiteral(vs []Violation, literal string, at ir.WalkPath) []Violation {
	canonical, err := ir.NewDecimalLiteral(literal)
	if errors.Is(err, ir.ErrExponentRange) {
		return append(vs, Violation{
			Code: "ir/decimal-literal-out-of-range",
			Message: "numeric value " + strconv.Quote(literal) + " is a decimal literal whose leading digit " +
				"carries a power of ten past the ±" + strconv.FormatInt(ir.MaxDecimalExp, 10) + " a DecimalLiteral holds",
			Path: at.String(),
		})
	}
	if err != nil {
		return append(vs, Violation{
			Code: "ir/decimal-literal-not-numeric",
			Message: "numeric value " + strconv.Quote(literal) +
				" is not a decimal literal, so it does not read back as a JSON number",
			Path: at.String(),
		})
	}
	if string(canonical) == literal {
		return vs
	}
	return append(vs, Violation{
		Code: "ir/decimal-literal-not-canonical",
		Message: "numeric value " + strconv.Quote(literal) + " is not the JSON form " +
			strconv.Quote(string(canonical)) + " ir.NewDecimalLiteral produces for it",
		Path: at.String(),
	})
}
